// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- config parsing for IKE engine
package engine

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// YANG config roots this engine claims. configRootVPN carries the IPsec peers
// and proposals; configRootPKI carries the certificates and keys they cite.
const (
	configRootVPN = "vpn"
	configRootPKI = "pki"
)

// policyLookupFromSections extracts the delivered policy section from one
// transaction's sections. An absent policy section yields an undelivered lookup
// so any @group reference fails closed, while an empty policy section ("", "{}",
// or {"policy":{}}) yields an empty delivered lookup.
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, s := range sections {
		if s.Root != policy.RootName {
			continue
		}
		if strings.TrimSpace(s.Data) == "" {
			return policygroup.FromSection(map[string]any{}), nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("ike: invalid policy config JSON: %w", err)
		}
		section := configvalue.Section(policy.RootName, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		return policygroup.FromSection(section), nil
	}
	return policygroup.Lookup{}, nil
}

// parseIPsecSections finds the "vpn" config section and parses the IPsec config
// against the delivered "policy" section (in either order). Also loads the "pki"
// section into the global PKI store if present.
func parseIPsecSections(sections []sdk.ConfigSection) (*ipsec.IPsecConfig, error) {
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return nil, err
	}
	for _, s := range sections {
		if s.Root == configRootPKI {
			if err := loadPKIFromJSON(s.Data); err != nil {
				return nil, err
			}
		}
	}

	for _, s := range sections {
		if s.Root != configRootVPN {
			continue
		}
		return parseIPsecFromJSONWithGroups(s.Data, groups)
	}
	return ipsec.EmptyConfig(), nil
}

func loadPKIFromJSON(data string) error {
	cfg, err := pki.ParseJSON(data)
	if err != nil {
		return err
	}
	return pki.Load(cfg)
}

// parseVPNSections parses the "vpn" section against the delivered "policy"
// section (in either order). Unlike parseIPsecSections it has no side effects,
// so it is safe on a verify path.
func parseVPNSections(sections []sdk.ConfigSection) (*ipsec.IPsecConfig, error) {
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return nil, err
	}
	for _, s := range sections {
		if s.Root != configRootVPN {
			continue
		}
		return parseIPsecFromJSONWithGroups(s.Data, groups)
	}
	return ipsec.EmptyConfig(), nil
}

// candidatePKI parses the "pki" section of a candidate delivery into a lookup
// set, without installing it. An absent section yields an empty set. A name the
// set does not hold never reaches the validators: every PKI name leaf carries a
// ze:reference (ze-ipsec-conf.yang), refused at commit before this verify.
func candidatePKI(sections []sdk.ConfigSection) (*candidatePKISet, error) {
	for _, s := range sections {
		if s.Root != configRootPKI {
			continue
		}
		parsed, err := pki.ParseJSON(s.Data)
		if err != nil {
			return nil, err
		}
		return &candidatePKISet{cfg: parsed}, nil
	}
	return &candidatePKISet{cfg: &pki.PKIConfig{
		CACerts:      make(map[string]*pki.CACertEntry),
		Certificates: make(map[string]*pki.CertificateEntry),
	}}, nil
}

// candidatePKISet answers the IPsec validators' certificate lookups from a
// candidate pki section that was parsed and never installed. Its methods are
// handed to the validators as method values. It is read-only after
// candidatePKI builds it, so it is safe for concurrent use.
type candidatePKISet struct {
	cfg *pki.PKIConfig
}

func (c *candidatePKISet) certCN(name string) string {
	entry := c.cfg.Certificates[name]
	if entry == nil {
		return ""
	}
	if entry.Certificate == nil {
		return ""
	}
	return entry.Certificate.Subject.CommonName
}

// certChainLen is the count ze would put on the wire: the device certificate
// plus its intermediates, which is exactly what localCertChain assembles.
func (c *candidatePKISet) certChainLen(name string) int {
	entry := c.cfg.Certificates[name]
	// refuse-by-default: guards validateIPsecSections -- its ValidateCertificateChains step: an undefined name never arrives, since ze:reference "pki-certificate" refused it at commit, and 0 passes every limit
	if entry == nil {
		return 0
	}
	return 1 + len(entry.RawIntermediates)
}

// caCert answers the parsed certificate of a pki ca entry, or nil when the
// entry holds none or the candidate section carries no entry of that name (a
// name ze:reference "pki-ca" refused at commit, so it never arrives).
func (c *candidatePKISet) caCert(name string) *x509.Certificate {
	entry := c.cfg.CACerts[name]
	if entry == nil {
		return nil
	}
	return entry.Certificate
}

// validateIPsecSections parses the delivered config sections and runs the
// site-to-site cross-reference checks: the certificate and ca-certificate each
// peer's mode needs (including the RFC 5216 Section 5.3 trust-anchor
// requirement for EAP-TLS peers), the x509 local-id binding to the certificate
// CN, the certificate chain bound, the intermediate CA flags, the
// remote-access pool and user credentials, and a peer's icmp-error-check against
// the operator's SPD entries (verifyICMPOverlap). The ike-group and esp-group names
// are YANG leafrefs, and every PKI name leaf carries a ze:reference
// ("pki-certificate" or "pki-ca"), so config validation refuses a dangling name
// before this runs, at every commit door (config.LoadConfig), and no Go check
// repeats it.
//
// It deliberately does NOT check the interface binding either: interface
// existence is a HOST fact, so ValidateInterfaceRef is driven from the ike
// plugin's ze doctor check (engine/doctor.go) instead. Verifying it here would
// reject a config-first deployment that names an interface the same commit
// creates, and this plugin's ConfigRoots do not carry the interfaces section.
//
// This is the plugin's OnConfigVerify body. Before it existed, none of the
// IPsecConfig validators had a non-test caller anywhere in the repo, so a config
// naming a missing certificate, or an EAP-TLS peer with no CA, was accepted and only failed later, at session setup, or not at all.
//
// It is SIDE-EFFECT FREE, which the InProcessConfigVerifier contract requires
// (internal/component/plugin/registry/registry.go) and which correctness requires
// independently: certificate contents (CN, chain, CA flag) are read from the
// CANDIDATE pki section, parsed into a throwaway lookup set, never by installing it. Verifying
// against the live store would both judge the new config by the old PKI and, via
// pki.Load, leave a rejected config's certificates installed in a running daemon.
func validateIPsecSections(sections []sdk.ConfigSection) error {
	cfg, err := parseVPNSections(sections)
	if err != nil {
		return err
	}
	// Offline validation (`ze config validate`, where no dataplane is loaded yet)
	// and cross-backend reload switches (where the candidate targets a different
	// backend than the one currently loaded) enforce the target backend's static
	// capabilities registered in dataplane.
	dp, dpName := dataplane.GetNamed()
	wantName := ikeDataplaneNameFor(cfg)
	if dp == nil {
		if err := verifyStaticBackendCapabilities(wantName, cfg); err != nil {
			return err
		}
	} else if wantName != dpName {
		if err := verifyStaticBackendCapabilities(wantName, cfg); err != nil {
			return err
		}
	}
	candidate, err := candidatePKI(sections)
	if err != nil {
		return err
	}
	// RFC 4739 Section 2.1. Before ValidatePKIRefs, so a second round on an EAP
	// peer is refused for what it is rather than for the EAP peer's missing
	// certificate.
	if err := cfg.ValidateSecondRounds(candidate.certCN); err != nil {
		return err
	}
	if err := cfg.ValidatePKIRefs(candidate.certCN); err != nil {
		return err
	}
	if err := cfg.ValidateCertificateChains(candidate.certChainLen); err != nil {
		return err
	}
	if err := cfg.ValidateIntermediateRefs(candidate.caCert); err != nil {
		return err
	}
	if err := cfg.ValidateEAPTLSIdentities(); err != nil {
		return err
	}
	if err := cfg.ValidateIdentities(); err != nil {
		return err
	}
	if err := cfg.ValidatePolicyOrder(); err != nil {
		return err
	}
	// RFC 4301 Section 8.1: a DF treatment no dataplane can apply is refused here.
	if err := cfg.ValidateOuterHeader(); err != nil {
		return err
	}
	// The operator's own SPD entries take the same rank range as a peer's
	// rank, plus the selector rules no negotiation can enforce for them: nothing
	// narrows an operator entry, so config verify is the only gate it passes
	// (spd_policy.go, ValidateSPDPolicies).
	if err := cfg.ValidateSPDPolicies(); err != nil {
		return err
	}
	// ai/rules/protocol.md: a traffic selector the dataplane cannot program
	// byte for byte is refused HERE, at ze config verify and ze config commit, never
	// approximated at negotiation time. The peer's own proposal never reaches this
	// function, so ts_narrow.go applies the same predicate to attacker-controlled
	// selectors.
	if err := cfg.ValidateTrafficSelectors(); err != nil {
		return err
	}
	if err := validateTransportOnePair(cfg); err != nil {
		return err
	}
	if err := validateSelectorCombinations(cfg); err != nil {
		return err
	}
	if err := cfg.ValidateRemoteAccess(); err != nil {
		return err
	}
	if err := cfg.ValidateVirtualIPPoolBindings(); err != nil {
		return err
	}
	// RFC 4301 Section 4.4.1: two entries a packet can match both of, operator entries
	// or an operator entry and a peer, must not share an order, and neither two operator
	// entries nor an operator entry and a peer may install one selector twice
	// (verifySPDOrder, spd_order.go). After the
	// entries and the selectors passed their own checks, so the overlap is judged on
	// selectors the dataplane can program.
	if err := verifySPDOrder(cfg); err != nil {
		return err
	}
	// RFC 4301 Section 6.2: a peer's icmp-error-check beside a bypass entry that would
	// carry an ICMP error in clear, or beside an inbound discard entry that matches ICMP,
	// is refused here, after the entries and selectors passed their own checks, because
	// Linux overrides either entry for that peer's Child SAs (verifyICMPOverlap,
	// icmp_overlap.go). It is an operator error naming both entries and the fix.
	return verifyICMPOverlap(cfg)
}

// validateTransportOnePair refuses a transport-mode peer configured with more than one
// traffic-selector entry.
//
// A transport-mode inbound XFRM state holds ONE selector (inboundStateSelector, child.go;
// Linux limitation LL-XFRM-STATE-ONE-SELECTOR, docs/architecture/linux-limitations.md),
// so a transport-mode Child SA carries exactly one selector pair (oneTransportPair,
// errTSTransportPairs, ts_narrow.go). A selector wide enough for several pairs would break
// RFC 4301 Section 5.2: "If an IPsec system receives an inbound packet on an SA and the
// packet's header fields are not consistent with the selectors for the SA, it MUST discard
// the packet." Without this refusal the list commits, the responder answers with the first
// pair and the initiator deletes the SA at negotiation time, so the operator meets the
// problem as a tunnel that never comes up instead of at ze config verify.
func validateTransportOnePair(cfg *ipsec.IPsecConfig) error {
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		peer := cfg.Peers[name]
		if peer.Mode != dataplane.ModeTransport || len(peer.TrafficSelectors) <= 1 {
			continue
		}
		return fmt.Errorf("%w: peer %q sets mode transport with %d traffic-selector entries, but a transport-mode SA holds exactly one selector pair; "+
			"RFC 4301 Section 5.2 makes the SA discard traffic outside its one selector, so the extra entries could never be carried; "+
			"keep one traffic-selector entry on this peer, or set mode tunnel",
			ipsec.ErrTrafficSelectorPolicy, name, len(peer.TrafficSelectors))
	}
	return nil
}

// validateSelectorCombinations refuses a peer whose traffic-selector list one TSi and
// one TSr payload cannot state exactly.
//
// RFC 7296 Section 3.13: "a packet matches a given TSi/TSr if it matches at least one of
// the individual selectors in TSi, and at least one of the individual selectors in TSr."
// The proposal therefore offers every combination of a local entry with a remote entry,
// and the list (A, C), (B, D) would offer A-D and B-C as well. The same section names the
// outcome: such a policy "cannot be negotiated as a single Child SA pair". Ze negotiates
// one Child SA per peer, so the list is refused here, at ze config verify and commit,
// rather than proposed wider than the operator wrote (pairsToWire, ts_narrow.go).
func validateSelectorCombinations(cfg *ipsec.IPsecConfig) error {
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		missing, ok := missingCombination(policyPairs(cfg.Peers[name], true))
		if !ok {
			continue
		}
		return fmt.Errorf("%w: peer %q traffic-selectors name local %s and remote %s in different entries but never together; "+
			"RFC 7296 Section 3.13 makes a Child SA carry every combination of its local and remote selectors, so the peer would be offered traffic this list does not allow; "+
			"add a traffic-selector entry for local %s remote %s with the same protocol and ports, or remove the entry that brings in the extra prefix",
			ipsec.ErrTrafficSelectorPolicy, name, missing.I.Net, missing.R.Net, missing.I.Net, missing.R.Net)
	}
	return nil
}

// parseIPsecFromJSON parses the JSON config section data into IPsecConfig with
// no delivered policy section (literal-only callers).
func parseIPsecFromJSON(data string) (*ipsec.IPsecConfig, error) {
	return parseIPsecFromJSONWithGroups(data, policygroup.Lookup{})
}

// parseIPsecFromJSONWithGroups parses the JSON config section data into
// IPsecConfig using the explicitly delivered policy address-group lookup.
func parseIPsecFromJSONWithGroups(data string, groups policygroup.Lookup) (*ipsec.IPsecConfig, error) {
	if strings.TrimSpace(data) == "" {
		return ipsec.EmptyConfig(), nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, err
	}
	tree, err := config.TreeFromPluginMap(raw)
	if err != nil {
		return nil, err
	}
	return ipsec.ParseIPsecConfigWithGroups(tree, groups)
}

// validateIPsecConfigTree is the scoped original-tree validator registered
// under "vpn/ipsec". It defers shared member, reference, and group-definition
// errors to the whole-tree reference walk so LoadConfigForStart excludes broken
// policy/address-group[*] definitions first and preserves ExcludedBlock.LeftOut
// cause propagation, and enforces IPsec's consumer-specific invariants once
// static group resolution succeeds.
func validateIPsecConfigTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	vpnRoot := tree.GetContainer(configRootVPN)
	if vpnRoot == nil {
		return nil
	}
	if vpnRoot.IsInactive() {
		return nil
	}
	ipsecRoot := vpnRoot.GetContainer("ipsec")
	if ipsecRoot == nil {
		return nil
	}
	if ipsecRoot.IsInactive() {
		return nil
	}
	lookup := policy.LookupFromPolicyTree(tree.GetContainer(policy.RootName))
	// refuse-by-default: guards ipsec.ParseIPsecConfigWithGroups -- shared member, reference, and definition errors belong to referenceFailures so startup excludes broken policy/address-group[*] definitions first and preserves ExcludedBlock.LeftOut cause propagation.
	if ipsecDefersToReferenceWalk(ipsecRoot, lookup) {
		return nil
	}
	cfg, err := ipsec.ParseIPsecConfigWithGroups(tree, lookup)
	// refuse-by-default: guards config.RegisterScopedTreeValidator -- unrelated schema/enum errors under vpn/ipsec are left to YANG schema validation and InProcessConfigVerifier so canonical messages stay intact.
	if err != nil {
		if errors.Is(err, ipsec.ErrPolicyGroupResolve) {
			return err
		}
		if errors.Is(err, ipsec.ErrSPDPolicy) {
			return err
		}
		if errors.Is(err, ipsec.ErrTrafficSelectorPolicy) {
			return err
		}
		return nil
	}
	if err := cfg.ValidateSPDPolicies(); err != nil {
		return err
	}
	if err := cfg.ValidateTrafficSelectors(); err != nil {
		return err
	}
	if err := validateTransportOnePair(cfg); err != nil {
		return err
	}
	return validateSelectorCombinations(cfg)
}

// ipsecDefersToReferenceWalk reports whether any active IPsec address-group
// leaf (certificate-url-allow, SPD policy prefixes, or peer traffic-selector
// prefixes) carries a shared member, reference, or definition error that the
// whole-tree reference walk owns.
const configLeafPrefix = "prefix"

func ipsecDefersToReferenceWalk(ipsecRoot *config.Tree, lookup policygroup.Lookup) bool {
	var tb textbuf.Buffer
	for _, entry := range ipsecRoot.GetListOrdered("policy") {
		if entry.Value == nil {
			continue
		}
		if entry.Value.IsInactive() {
			continue
		}
		for _, side := range [2]string{spdSideLocal, spdSideRemote} {
			sub := entry.Value.GetContainer(side)
			if sub == nil {
				continue
			}
			if sub.IsInactive() {
				continue
			}
			v, ok := sub.Get(configLeafPrefix)
			if !ok {
				continue
			}
			leaf := tb.Reset().Str("vpn ipsec policy ").Str(entry.Key).Byte(' ').Str(side).Str(" prefix").String()
			if policy.DeferAddressValidationToReferenceWalk(leaf, []string{v}, lookup, false) {
				return true
			}
		}
	}
	stsRoot := ipsecRoot.GetContainer("site-to-site")
	if stsRoot == nil {
		return false
	}
	if stsRoot.IsInactive() {
		return false
	}
	for _, peer := range stsRoot.GetListOrdered("peer") {
		if peer.Value == nil {
			continue
		}
		if peer.Value.IsInactive() {
			continue
		}
		if auth := peer.Value.GetContainer("authentication"); auth != nil && !auth.IsInactive() {
			if members := config.SourceAccessMembers(auth, "certificate-url-allow"); members != nil {
				leaf := tb.Reset().Str("vpn ipsec site-to-site peer ").Str(peer.Key).
					Str(" authentication certificate-url-allow").String()
				if policy.DeferAddressValidationToReferenceWalk(leaf, members, lookup, false) {
					return true
				}
			}
		}
		for _, ts := range peer.Value.GetListOrdered("traffic-selector") {
			if ts.Value == nil {
				continue
			}
			if ts.Value.IsInactive() {
				continue
			}
			for _, side := range [2]string{spdSideLocal, spdSideRemote} {
				sub := ts.Value.GetContainer(side)
				if sub == nil {
					continue
				}
				if sub.IsInactive() {
					continue
				}
				v, ok := sub.Get(configLeafPrefix)
				if !ok {
					continue
				}
				leaf := tb.Reset().Str("vpn ipsec site-to-site peer ").Str(peer.Key).
					Str(" traffic-selector ").Str(ts.Key).Byte(' ').Str(side).Str(" prefix").String()
				if policy.DeferAddressValidationToReferenceWalk(leaf, []string{v}, lookup, false) {
					return true
				}
			}
		}
	}
	return false
}
