// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec config parser
// Related: algorithm_support.go -- which algorithms this build implements
// RFC: standards/rfc/short/rfc7296.md -- shared-secret encoding (Section 2.15), lifetimes (Section 2.8)
// RFC: standards/rfc/short/rfc4301.md -- the SPD management interface and its ordering (Section 4.4.1)

package ipsec

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errIPsecESPNoProposals  = errors.New("ipsec: esp-group has no proposals")
	errIPsecIKENoProposals  = errors.New("ipsec: ike-group has no proposals")
	errIPsecAuthModeMissing = errors.New("ipsec: authentication mode is required")
	errIPsecNameInvalid     = errors.New("ipsec: name contains invalid characters (allowed: alphanumeric, dash, underscore, dot)")
	errIPsecNameTooLong     = errors.New("ipsec: name exceeds 255 characters")
)

const (
	defaultESPLifetime uint32 = 3600
	defaultIKELifetime uint32 = 28800
	defaultDPDInterval uint16 = 30
	defaultDPDTimeout  uint16 = 120

	maxLifetime    uint32 = 86400
	minLifeBytes   uint64 = 65536
	minLifePackets uint64 = 100
	maxDPDValue    uint16 = 3600
	maxProposalNum uint16 = 65535
	maxNameLen            = 255

	// MaxProposalsPerGroup bounds how many proposals one group can offer. The
	// Proposal Num field of RFC 7296 Section 3.3.1 is one octet. An offer numbers
	// its proposals one upward, so 255 is the last number a conforming offer can
	// carry. A larger group has no exact encoding. Ze refuses it here, rather than
	// wrap the number on the wire (ai/rules/protocol.md).
	MaxProposalsPerGroup = 255
)

func validateName(name string) error {
	if name == "" {
		return errIPsecNameInvalid
	}
	if len(name) > maxNameLen {
		return errIPsecNameTooLong
	}
	for _, c := range name {
		if !isNameChar(c) {
			return errIPsecNameInvalid
		}
	}
	return nil
}

func isNameChar(c rune) bool {
	return (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') ||
		c == '-' || c == '_' || c == '.'
}

// EmptyConfig is the configuration of a box with no ipsec block: no groups, no
// peers, and a bypass catch-all. Every parser that answers "nothing configured"
// MUST answer this value, never an IPsecConfig literal, because the SPAction zero
// value is PROTECT and installUnmatched refuses it (a literal left an empty
// delivery failing the apply).
//
// Bypass, not the YANG default discard: the `unmatched` leaf lives inside `vpn
// ipsec`, and a box without that block has configured no IPsec boundary at all. The
// engine still runs there when only `pki` is configured, and a discard catch-all
// would drop every packet of a router that asked for no IPsec. Bypass reproduces
// what the kernel does with no entry.
func EmptyConfig() *IPsecConfig {
	return &IPsecConfig{
		ESPGroups: make(map[string]ESPGroup),
		IKEGroups: make(map[string]IKEGroup),
		Peers:     make(map[string]SiteToSitePeer),
		Unmatched: dataplane.SPActionBypass,
		// No `vpn ipsec` block is no SPD boundary, so there is nothing an application
		// could override and no guard to attach.
		ApplicationOverride: ApplicationOverrideAllow,
	}
}

// parseApplicationOverride reads whether a user or application may override the
// SPD with a per-socket policy.
//
// RFC 4301 Section 4.4.1: "However, the system administrator MUST be able to specify
// whether or not a user or application can override (default) system policies."
// An absent leaf is the YANG default, deny, written here explicitly rather than left
// to the zero value, which names no choice.
func parseApplicationOverride(t *config.Tree) (ApplicationOverride, error) {
	v, ok := t.Get("application-override")
	if !ok {
		return ApplicationOverrideDeny, nil
	}
	// The words are the ones applicationOverrideNames declares, read back from it so
	// the parser and the renderer cannot spell a value two ways.
	switch v {
	case ApplicationOverrideDeny.String():
		return ApplicationOverrideDeny, nil
	case ApplicationOverrideAllow.String():
		return ApplicationOverrideAllow, nil
	}
	return ApplicationOverrideUnspecified, fmt.Errorf("ipsec application-override %q: want deny or allow", v)
}

// parseUnmatched reads the disposition of the SPD catch-all entry.
//
// An absent leaf is the YANG default, discard, written here explicitly rather than
// left to the SPAction zero value: that zero is PROTECT, and a catch-all PROTECT
// would hand every unmatched packet to a transform that does not exist.
func parseUnmatched(t *config.Tree) (dataplane.SPAction, error) {
	v, ok := t.Get("unmatched")
	if !ok {
		// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry
		// that matches anything that is otherwise unmatched, and discards it."
		return dataplane.SPActionDiscard, nil
	}
	switch v {
	case "discard":
		// RFC 4301 Section 5: "If no policy is found in the SPD that matches a
		// packet (for either inbound or outbound traffic), the packet MUST be
		// discarded."
		return dataplane.SPActionDiscard, nil
	case "bypass":
		return dataplane.SPActionBypass, nil
	}
	return 0, fmt.Errorf("ipsec unmatched %q: want discard or bypass", v)
}

// ParseIPsecConfig extracts IPsec configuration from a complete config tree,
// resolving policy address-group references against the tree's policy section.
// Returns an empty config if no vpn { ipsec {} } block is present.
func ParseIPsecConfig(tree *config.Tree) (*IPsecConfig, error) {
	return ParseIPsecConfigWithGroups(tree, config.PolicyLookup(tree))
}

// ParseIPsecConfigWithGroups extracts IPsec configuration from tree using the
// explicitly delivered policygroup.Lookup. Section-based callers MUST pass the
// lookup built from their delivered policy section so a missing delivery fails
// closed on any @group reference.
func ParseIPsecConfigWithGroups(tree *config.Tree, groups policygroup.Lookup) (*IPsecConfig, error) {
	if tree == nil {
		return EmptyConfig(), nil
	}

	vpnRoot := tree.GetContainer("vpn")
	if vpnRoot == nil {
		return EmptyConfig(), nil
	}

	ipsecRoot := vpnRoot.GetContainer("ipsec")
	if ipsecRoot == nil {
		return EmptyConfig(), nil
	}

	cfg := &IPsecConfig{
		ESPGroups: make(map[string]ESPGroup),
		IKEGroups: make(map[string]IKEGroup),
		Peers:     make(map[string]SiteToSitePeer),
	}

	unmatched, err := parseUnmatched(ipsecRoot)
	if err != nil {
		return nil, err
	}
	cfg.Unmatched = unmatched
	_, written := ipsecRoot.Get("unmatched")
	cfg.UnmatchedByDefault = !written

	// RFC 4301 Section 4.4.1, the administrator's override control.
	override, err := parseApplicationOverride(ipsecRoot)
	if err != nil {
		return nil, err
	}
	cfg.ApplicationOverride = override

	if v, ok := ipsecRoot.Get("interface"); ok {
		cfg.Interface = v
	}

	// RFC 7296 Section 2.6: how many half-open IKE SAs the responder tolerates before
	// it challenges an inbound initiation with a COOKIE. Absent means the YANG default
	// of zero, which challenges every initiation.
	if v, ok := ipsecRoot.Get("cookie-threshold"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("ipsec cookie-threshold %q: %w", v, err)
		}
		cfg.CookieThreshold = uint32(n)
	}

	// RFC 4301 Section 7.4 needs a management interface for the DISCARD disposition,
	// and Section 4.4.1 needs one for BYPASS. Parsed before the peers because an
	// operator entry outranks a peer entry by default, so a reader meets the
	// higher-precedence half of the database first (spd_policy.go).
	policies, err := parseSPDPolicies(ipsecRoot, groups)
	if err != nil {
		return nil, err
	}
	cfg.Policies = policies

	for _, entry := range ipsecRoot.GetListOrdered("esp-group") {
		g, err := parseESPGroup(entry.Key, entry.Value)
		if err != nil {
			return nil, err
		}
		cfg.ESPGroups[entry.Key] = g
	}

	for _, entry := range ipsecRoot.GetListOrdered("ike-group") {
		g, err := parseIKEGroup(entry.Key, entry.Value)
		if err != nil {
			return nil, err
		}
		cfg.IKEGroups[entry.Key] = g
	}

	if stsRoot := ipsecRoot.GetContainer("site-to-site"); stsRoot != nil {
		for _, entry := range stsRoot.GetListOrdered("peer") {
			p, err := parseSiteToSitePeerWithGroups(entry.Key, entry.Value, groups)
			if err != nil {
				return nil, err
			}
			cfg.Peers[entry.Key] = p
		}
	}

	if raRoot := ipsecRoot.GetContainer("remote-access"); raRoot != nil {
		ra, err := parseRemoteAccessWithGroups(raRoot, groups)
		if err != nil {
			return nil, err
		}
		cfg.RemoteAccess = &ra
	}

	return cfg, nil
}

func parseESPGroup(name string, t *config.Tree) (ESPGroup, error) {
	if err := validateName(name); err != nil {
		return ESPGroup{}, fmt.Errorf("ipsec esp-group %q: %w", name, err)
	}

	g := ESPGroup{
		Name:     name,
		Lifetime: defaultESPLifetime,
		PFS:      PFSEnable,
	}

	if v, ok := t.Get("lifetime"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return g, fmt.Errorf("ipsec esp-group %q lifetime: %w", name, err)
		}
		if n > uint64(maxLifetime) {
			return g, fmt.Errorf("ipsec esp-group %q lifetime: %d exceeds maximum %d", name, n, maxLifetime)
		}
		g.Lifetime = uint32(n)
	}

	// RFC 4301 Section 4.4.2.1
	if v, ok := t.Get("life-bytes"); ok {
		n, err := parseESPVolumeLimit(name, "life-bytes", v, minLifeBytes)
		if err != nil {
			return g, err
		}
		g.LifeBytes = n
	}

	// RFC 4301 Section 4.4.2.1
	if v, ok := t.Get("life-packets"); ok {
		n, err := parseESPVolumeLimit(name, "life-packets", v, minLifePackets)
		if err != nil {
			return g, err
		}
		g.LifePackets = n
	}

	if v, ok := t.Get("pfs"); ok {
		pfs, valid := parsePFSMode(v)
		if !valid {
			return g, fmt.Errorf("ipsec esp-group %q pfs: unsupported value %q", name, v)
		}
		g.PFS = pfs
	}

	proposals := t.GetListOrdered("proposal")
	if len(proposals) == 0 {
		return g, fmt.Errorf("ipsec esp-group %q: %w", name, errIPsecESPNoProposals)
	}
	if len(proposals) > MaxProposalsPerGroup {
		return g, fmt.Errorf("ipsec esp-group %q: %d proposals exceeds the limit of %d (RFC 7296 Section 3.3.1 gives Proposal Num one octet)",
			name, len(proposals), MaxProposalsPerGroup)
	}

	for _, entry := range proposals {
		p, err := parseESPProposal(name, entry.Key, entry.Value)
		if err != nil {
			return g, err
		}
		g.Proposals = append(g.Proposals, p)
	}

	sort.Slice(g.Proposals, func(i, j int) bool {
		return g.Proposals[i].Number < g.Proposals[j].Number
	})

	return g, nil
}

// parseESPVolumeLimit parses an ESP group's life-bytes or life-packets leaf as uint64
// and enforces its non-zero minimum ceiling. Zero disables the respective limit.
//
// RFC 4301 Section 4.4.2.1: "A compliant implementation MUST support both types of
// lifetimes, and MUST support a simultaneous use of both."
func parseESPVolumeLimit(groupName, leaf, raw string, minVal uint64) (uint64, error) {
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ipsec esp-group %q %s %q: invalid value (valid: 0 or %d..%d): %w",
			groupName, leaf, raw, minVal, uint64(math.MaxUint64), err)
	}
	if n == 0 {
		return 0, nil
	}
	if n < minVal {
		return 0, fmt.Errorf("ipsec esp-group %q %s: %d is below minimum %d (valid: 0 or %d..%d)",
			groupName, leaf, n, minVal, minVal, uint64(math.MaxUint64))
	}
	return n, nil
}

func parseESPProposal(groupName, numStr string, t *config.Tree) (ESPProposal, error) {
	num, err := strconv.ParseUint(numStr, 10, 16)
	if err != nil || num == 0 || num > uint64(maxProposalNum) {
		return ESPProposal{}, fmt.Errorf("ipsec esp-group %q proposal %q: invalid number (1-%d)",
			groupName, numStr, maxProposalNum)
	}

	p := ESPProposal{Number: uint16(num)}

	encStr, ok := t.Get("encryption")
	if !ok {
		return p, fmt.Errorf("ipsec esp-group %q proposal %d: encryption is required", groupName, num)
	}
	enc, valid := ParseEncryptionAlgo(encStr)
	if !valid {
		return p, fmt.Errorf("ipsec esp-group %q proposal %d: unsupported encryption algorithm %q",
			groupName, num, encStr)
	}
	if !EncryptionImplementedESP(enc) {
		return p, fmt.Errorf("ipsec esp-group %q proposal %d: encryption algorithm %q is not implemented by this build for ESP (implemented: %s)",
			groupName, num, encStr, strings.Join(SupportedESPEncryptionNames(), ", "))
	}
	p.Encryption = enc

	hashStr, hasHash := t.Get("hash")
	switch {
	case hasHash && enc.IsAEAD():
		// RFC 7296 Section 3.3: an AEAD cipher carries its own integrity, so the ESP
		// proposal offers the integrity transform NONE and a hash names nothing. ESP has
		// no PRF transform either, so the hash is not read as one. Ze once accepted the
		// spelling and derived integrity keys from it. That moved the responder
		// encryption key past the offset the peer reads (ai/rules/protocol.md).
		return p, fmt.Errorf("ipsec esp-group %q proposal %d: hash %q is not allowed beside the AEAD encryption algorithm %q; remove the hash",
			groupName, num, hashStr, encStr)
	case hasHash:
		h, valid := parseHashAlgo(hashStr)
		if !valid {
			return p, fmt.Errorf("ipsec esp-group %q proposal %d: unsupported hash algorithm %q",
				groupName, num, hashStr)
		}
		if !HashImplementedESP(h) {
			return p, fmt.Errorf("ipsec esp-group %q proposal %d: hash algorithm %q is not implemented by this build for ESP (implemented: %s)",
				groupName, num, hashStr, strings.Join(crypto.SupportedESPIntegrityNames(), ", "))
		}
		p.Hash = h
	case !enc.IsAEAD():
		// RFC 7296 Section 3.3: non-AEAD ciphers require a separate integrity algorithm.
		return p, fmt.Errorf("ipsec esp-group %q proposal %d: hash is required for non-AEAD encryption %q",
			groupName, num, encStr)
	}

	return p, nil
}

func parseIKEGroup(name string, t *config.Tree) (IKEGroup, error) {
	if err := validateName(name); err != nil {
		return IKEGroup{}, fmt.Errorf("ipsec ike-group %q: %w", name, err)
	}

	g := IKEGroup{
		Name:        name,
		KeyExchange: KeyExchangeIKEv2,
		Lifetime:    defaultIKELifetime,
		CloseAction: CloseActionNone,
		DPD: DPDConfig{
			Action:   DPDActionHold,
			Interval: defaultDPDInterval,
			Timeout:  defaultDPDTimeout,
		},
	}

	if v, ok := t.Get("key-exchange"); ok {
		ke, valid := parseKeyExchange(v)
		if !valid {
			return g, fmt.Errorf("ipsec ike-group %q key-exchange: unsupported value %q", name, v)
		}
		g.KeyExchange = ke
	}

	if v, ok := t.Get("lifetime"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return g, fmt.Errorf("ipsec ike-group %q lifetime: %w", name, err)
		}
		if n > uint64(maxLifetime) {
			return g, fmt.Errorf("ipsec ike-group %q lifetime: %d exceeds maximum %d", name, n, maxLifetime)
		}
		g.Lifetime = uint32(n)
	}

	if v, ok := t.Get("close-action"); ok {
		ca, valid := parseCloseAction(v)
		if !valid {
			return g, fmt.Errorf("ipsec ike-group %q close-action: unsupported value %q", name, v)
		}
		g.CloseAction = ca
	}

	if dpdTree := t.GetContainer("dead-peer-detection"); dpdTree != nil {
		dpd, err := parseDPD(name, dpdTree)
		if err != nil {
			return g, err
		}
		g.DPD = dpd
	}

	proposals := t.GetListOrdered("proposal")
	if len(proposals) == 0 {
		return g, fmt.Errorf("ipsec ike-group %q: %w", name, errIPsecIKENoProposals)
	}
	if len(proposals) > MaxProposalsPerGroup {
		return g, fmt.Errorf("ipsec ike-group %q: %d proposals exceeds the limit of %d (RFC 7296 Section 3.3.1 gives Proposal Num one octet)",
			name, len(proposals), MaxProposalsPerGroup)
	}

	for _, entry := range proposals {
		p, err := parseIKEProposal(name, entry.Key, entry.Value)
		if err != nil {
			return g, err
		}
		g.Proposals = append(g.Proposals, p)
	}

	sort.Slice(g.Proposals, func(i, j int) bool {
		return g.Proposals[i].Number < g.Proposals[j].Number
	})

	return g, nil
}

func parseDPD(groupName string, t *config.Tree) (DPDConfig, error) {
	dpd := DPDConfig{
		Action:   DPDActionHold,
		Interval: defaultDPDInterval,
		Timeout:  defaultDPDTimeout,
	}

	if v, ok := t.Get("action"); ok {
		a, valid := parseDPDAction(v)
		if !valid {
			return dpd, fmt.Errorf("ipsec ike-group %q dead-peer-detection action: unsupported value %q",
				groupName, v)
		}
		dpd.Action = a
	}

	if v, ok := t.Get("interval"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return dpd, fmt.Errorf("ipsec ike-group %q dead-peer-detection interval: %w", groupName, err)
		}
		if n == 0 || n > uint64(maxDPDValue) {
			return dpd, fmt.Errorf("ipsec ike-group %q dead-peer-detection interval: %d out of range 1-%d",
				groupName, n, maxDPDValue)
		}
		dpd.Interval = uint16(n)
	}

	if v, ok := t.Get("timeout"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return dpd, fmt.Errorf("ipsec ike-group %q dead-peer-detection timeout: %w", groupName, err)
		}
		if n == 0 || n > uint64(maxDPDValue) {
			return dpd, fmt.Errorf("ipsec ike-group %q dead-peer-detection timeout: %d out of range 1-%d",
				groupName, n, maxDPDValue)
		}
		dpd.Timeout = uint16(n)
	}

	return dpd, nil
}

func parseIKEProposal(groupName, numStr string, t *config.Tree) (IKEProposal, error) {
	num, err := strconv.ParseUint(numStr, 10, 16)
	if err != nil || num == 0 || num > uint64(maxProposalNum) {
		return IKEProposal{}, fmt.Errorf("ipsec ike-group %q proposal %q: invalid number (1-%d)",
			groupName, numStr, maxProposalNum)
	}

	p := IKEProposal{Number: uint16(num)}

	encStr, ok := t.Get("encryption")
	if !ok {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: encryption is required", groupName, num)
	}
	enc, valid := ParseEncryptionAlgo(encStr)
	if !valid {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: unsupported encryption algorithm %q",
			groupName, num, encStr)
	}
	if !EncryptionImplemented(enc) {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: encryption algorithm %q is not implemented by this build for the IKE SA (implemented: %s)",
			groupName, num, encStr, strings.Join(SupportedEncryptionNames(), ", "))
	}
	p.Encryption = enc

	// An IKE proposal reads its hash as the PRF, which RFC 7296 Section 3.3.3 makes a
	// mandatory transform for every cipher. The hash is therefore required beside an
	// AEAD cipher here, where an ESP proposal refuses it.
	hashStr, ok := t.Get("hash")
	if !ok {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: hash is required", groupName, num)
	}
	h, valid := parseHashAlgo(hashStr)
	if !valid {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: unsupported hash algorithm %q",
			groupName, num, hashStr)
	}
	if !HashImplemented(h) {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: hash algorithm %q is not implemented by this build (implemented: %s)",
			groupName, num, hashStr, strings.Join(supportedHashNames(), ", "))
	}
	p.Hash = h

	dhStr, ok := t.Get("dh-group")
	if !ok {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: dh-group is required", groupName, num)
	}
	dh, err := strconv.ParseUint(dhStr, 10, 8)
	if err != nil {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d dh-group: %w", groupName, num, err)
	}
	g := DHGroup(dh)
	if !ValidDHGroup(g) {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: unsupported DH group %d (valid: 1-31)",
			groupName, num, dh)
	}
	if !DHGroupImplemented(g) {
		return p, fmt.Errorf("ipsec ike-group %q proposal %d: DH group %d is not implemented by this build (implemented: %s)",
			groupName, num, dh, joinDHGroupIDs(SupportedDHGroupIDs()))
	}
	p.DHGroup = g

	return p, nil
}

func parseSiteToSitePeer(name string, t *config.Tree) (SiteToSitePeer, error) {
	return parseSiteToSitePeerWithGroups(name, t, policygroup.FromSection(map[string]any{}))
}

func parseSiteToSitePeerWithGroups(name string, t *config.Tree, groups policygroup.Lookup) (SiteToSitePeer, error) {
	if err := validateName(name); err != nil {
		return SiteToSitePeer{}, fmt.Errorf("ipsec peer %q: %w", name, err)
	}

	peer := SiteToSitePeer{
		Name:           name,
		ConnectionType: ConnectionInitiate,
		Mode:           dataplane.ModeTunnel,
		// An absent leaf resolves to the rank every peer took before the SPD became
		// orderable (RFC 4301 Section 4.4.1), so an unordered config installs what it
		// installed before. It is resolved HERE rather than left at zero, because zero
		// is not a rank (spdRankMin, validate.go) and ValidatePolicyOrder refuses it.
		PolicyPriority: dataplane.PriorityChildSA,
	}

	if v, ok := t.Get("mode"); ok {
		mode, valid := parseChildMode(v)
		if !valid {
			return peer, fmt.Errorf("ipsec peer %q mode: unsupported value %q (valid: tunnel, transport)", name, v)
		}
		peer.Mode = mode
	}
	if v, ok := t.Get("transport-required"); ok {
		peer.TransportRequired = v == "true"
	}
	// RFC 4301 Section 8.1: the DF treatment is configurable for each SA.
	dfBit, dfPresent := t.Get("df-bit")
	df, err := parseDFBit(name, dfBit, dfPresent)
	if err != nil {
		return peer, err
	}
	peer.DFBit = df
	// RFC 4301 Section 5.1.2.1 note 5: the outer DSCP is mapped for the domain entered.
	dscpMap, dscpPresent := t.Get("dscp-map")
	dscp, err := parseDSCPMap(name, dscpMap, dscpPresent)
	if err != nil {
		return peer, err
	}
	peer.OuterDSCP = dscp
	if v, ok := t.Get("nat-traversal"); ok {
		switch v {
		case "allow":
		case "prohibit":
			peer.ProhibitNAT = true
		default:
			return peer, fmt.Errorf("ipsec peer %q nat-traversal: unsupported value %q (valid: allow, prohibit)", name, v)
		}
	}

	// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order the
	// entries to express a desired access control policy."
	if v, ok := t.Get("policy-priority"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return peer, fmt.Errorf("ipsec peer %q policy-priority: %q is not a number: %w", name, v, err)
		}
		peer.PolicyPriority = uint32(n)
	}

	// RFC 4301 Section 6.2: "However, not all contexts may require such checks, so it
	// is also necessary to allow a local administrator to configure an implementation
	// to NOT perform such checks."
	if v, ok := t.Get("icmp-error-check"); ok {
		switch v {
		case "true":
		case "false":
			peer.SkipICMPErrorCheck = true
		default:
			return peer, fmt.Errorf("ipsec peer %q icmp-error-check: unsupported value %q (valid: true, false)", name, v)
		}
	}

	if v, ok := t.Get("ike-group"); ok {
		peer.IKEGroup = v
	}
	if v, ok := t.Get("esp-group"); ok {
		peer.ESPGroup = v
	}

	if v, ok := t.Get("virtual-ip-pool"); ok {
		peer.VirtualIP = &VirtualIPBinding{Pool: v}
	}

	if v, ok := t.Get("connection-type"); ok {
		ct, valid := parseConnectionType(v)
		if !valid {
			return peer, fmt.Errorf("ipsec peer %q connection-type: unsupported value %q", name, v)
		}
		peer.ConnectionType = ct
	}

	selectors, err := parseTrafficSelectors(name, t, groups)
	if err != nil {
		return peer, err
	}
	peer.TrafficSelectors = selectors

	if v, ok := t.Get("remote-address"); ok {
		peer.RemoteAddress = v
	}
	if v, ok := t.Get("local-address"); ok {
		// The leaf accepts an IP address literal or auto. An unspecified address
		// (0.0.0.0, ::, ::0, ::ffff:0:0) stays SourceUnstated so ze start can hold
		// just that peer while the entry check refuses it at validate/commit/reload.
		// The word listener is refused here because IPsec uses one local-address leaf
		// for both listening and dialing.
		src, err := network.ParseSourceAddress(v)
		switch {
		case errors.Is(err, network.ErrUnspecifiedSource):
			peer.LocalAddressKind = network.SourceUnstated
			peer.LocalAddress = ""
		case err != nil || src.IsListener():
			return peer, localAddressFormError(name, v)
		case src.IsAuto():
			peer.SetLocalSource(src)
		case src.IsAddr():
			if err := network.CheckSourceFamily(src, peer.RemoteAddress); err != nil {
				// Leave unstated so ze start holds only this peer; the entry check
				// refuses the family mismatch at validate, commit, and reload.
				peer.LocalAddressKind = network.SourceUnstated
				peer.LocalAddress = ""
				break
			}
			// Preserve the operator's literal spelling while recording SourceAddr.
			peer.LocalAddressKind = network.SourceAddr
			peer.LocalAddress = v
		}
	} else if peer.ConnectionType == ConnectionRespond {
		// Absent on a respond peer means the same as auto, so adding auto later
		// produces an equal peer and keeps running SAs up.
		peer.SetLocalSource(network.SourceAddressAuto())
	}

	if authTree := t.GetContainer("authentication"); authTree != nil {
		auth, err := parseAuthConfigWithGroups(name, authTree, groups)
		if err != nil {
			return peer, err
		}
		peer.Auth = auth
	}

	if vtiTree := t.GetContainer("vti"); vtiTree != nil {
		if v, ok := vtiTree.Get("bind"); ok {
			peer.VTIBind = v
		}
	}

	return peer, nil
}

// ValidateLocalAddressValue checks that text is an IP address literal or "auto".
// Unspecified addresses (0.0.0.0, ::, ::0, ::ffff:0:0), "listener", interface names,
// hostnames, empty text, and keywords such as "any" are refused.
func ValidateLocalAddressValue(text string) error {
	src, err := network.ParseSourceAddress(text)
	if err != nil {
		if errors.Is(err, network.ErrUnstatedSource) {
			return fmt.Errorf("%w: local-address is not set; expected an IP address or auto", network.ErrUnstatedSource)
		}
		if errors.Is(err, network.ErrUnspecifiedSource) {
			var tb textbuf.Buffer
			tb.Str("local-address ").Str(text).Str(" means any address; use auto or an explicit address of this router")
			return fmt.Errorf("%w: %s", network.ErrUnspecifiedSource, tb.String())
		}
		var tb textbuf.Buffer
		tb.Str("local-address ").Str(strconv.Quote(text)).Str(" is not an IP address or auto")
		return errors.New(tb.String())
	}
	if src.IsListener() {
		var tb textbuf.Buffer
		tb.Str("local-address ").Str(strconv.Quote(text)).Str(" is not an IP address or auto")
		return errors.New(tb.String())
	}
	return nil
}

func localAddressFormError(name, value string) error {
	var tb textbuf.Buffer
	tb.Str("ipsec peer ").Str(strconv.Quote(name)).Str(" local-address ").Str(strconv.Quote(value)).
		Str(" is not an IP address or auto: set it to an IP address or auto with: ").
		Str("set vpn ipsec site-to-site peer ").Str(name).Str(" local-address auto").
		Str(", or bind the interface whose address auto follows with: set vpn ipsec interface <name>")
	return errors.New(tb.String())
}

func parseRemoteAccessWithGroups(t *config.Tree, groups policygroup.Lookup) (RemoteAccessConfig, error) {
	ra := RemoteAccessConfig{
		Pools: make(map[string]VirtualIPPool),
		Users: make(map[string]EAPUser),
	}

	if v, ok := t.Get("ike-group"); ok {
		ra.IKEGroup = v
	}
	if v, ok := t.Get("esp-group"); ok {
		ra.ESPGroup = v
	}

	if authTree := t.GetContainer("authentication"); authTree != nil {
		auth, err := parseAuthConfigWithGroups("remote-access", authTree, groups)
		if err != nil {
			return ra, err
		}
		ra.Auth = auth
	}

	for _, entry := range t.GetListOrdered("pool") {
		pool, err := parseVirtualIPPool(entry.Key, entry.Value)
		if err != nil {
			return ra, err
		}
		ra.Pools[entry.Key] = pool
	}

	for _, entry := range t.GetListOrdered("eap-user") {
		user, err := parseEAPUser(entry.Key, entry.Value, ra.Auth.Mode)
		if err != nil {
			return ra, err
		}
		ra.Users[entry.Key] = user
	}

	return ra, nil
}

func parseVirtualIPPool(name string, t *config.Tree) (VirtualIPPool, error) {
	if err := validateName(name); err != nil {
		return VirtualIPPool{}, fmt.Errorf("ipsec pool %q: %w", name, err)
	}

	pool := VirtualIPPool{Name: name}

	if v, ok := t.Get("range"); ok {
		pool.Range = v
	}
	if v, ok := t.Get("range6"); ok {
		pool.Range6 = v
	}

	pool.DNS = t.GetSlice("dns")

	if v, ok := t.Get("domain"); ok {
		pool.Domain = v
	}

	return pool, nil
}

func parseEAPUser(name string, t *config.Tree, authMode AuthMode) (EAPUser, error) {
	if err := validateName(name); err != nil {
		return EAPUser{}, fmt.Errorf("ipsec eap-user %q: %w", name, err)
	}

	user := EAPUser{Name: name}

	// IsEAPPasswordMode (validate.go) is the one declaration of which modes read
	// the password leaf, so this file names no method.
	switch {
	case IsEAPPasswordMode(authMode):
		if v, ok := t.Get("password"); ok {
			if secret.IsEncoded(v) {
				decoded, err := secret.Decode(v)
				if err != nil {
					return user, fmt.Errorf("ipsec eap-user %q password decode: %w", name, err)
				}
				user.Password = decoded
			} else {
				user.Password = v
			}
		}
	case authMode == AuthEAPTLS:
		if v, ok := t.Get("certificate"); ok {
			user.Certificate = v
		}
	}

	return user, nil
}

// parsePreSharedSecret reads the shared secret the management interface supplies and
// returns the octets the PRF will consume. RFC 7296 Section 2.15 puts three obligations
// on this one function. It accepts ASCII strings of at least 64 octets. It adds no null
// terminator. And it "MUST also accept a hex encoding of the shared secret"
// (rfc/full/rfc7296.txt:2876-2881).
//
// The encoding is chosen by an EXPLICIT leaf and is NEVER guessed from the value. An
// ASCII secret of "abcdef0123456789" is valid printable ASCII and also a valid hex
// string. An implementation that autodetected would silently reinterpret a deployed
// operator's secret as eight binary octets. It would break authentication that works
// today. The at-rest obfuscation beside it uses the same discipline: secret.IsEncoded
// tests for the reserved "$9$" marker rather than sniffing the value.
//
// Order matters. The "$9$" wrapper is unwrapped FIRST, so an operator can store a hex
// secret obfuscated at rest and both mechanisms compose.
//
// The MAY at rfc/full/rfc7296.txt:2879-2881 ("MAY accept other encodings") is deliberately
// not implemented.
func parsePreSharedSecret(peerName string, t *config.Tree) (string, error) {
	v, ok := t.Get("pre-shared-secret")
	if !ok {
		return "", nil
	}
	if secret.IsEncoded(v) {
		decoded, err := secret.Decode(v)
		if err != nil {
			return "", fmt.Errorf("ipsec peer %q pre-shared-secret decode: %w", peerName, err)
		}
		v = decoded
	}

	encoding, ok := t.Get("pre-shared-secret-encoding")
	if !ok || encoding == "ascii" {
		return v, nil
	}
	if encoding != "hex" {
		return "", fmt.Errorf(
			"ipsec peer %q pre-shared-secret-encoding: unsupported value %q (valid: ascii, hex)",
			peerName, encoding)
	}

	// Fail closed on a malformed value: never fall back to treating it as ASCII. A
	// silent fallback would turn a typo in a hex secret into a working-looking config
	// that authenticates against nothing. The operator would then debug the peer
	// (ai/rules/protocol.md).
	raw, err := hex.DecodeString(v)
	if err != nil {
		return "", fmt.Errorf(
			"ipsec peer %q pre-shared-secret: pre-shared-secret-encoding is hex and the value is not "+
				"valid hex (%w); supply an even number of hexadecimal digits, or set "+
				"pre-shared-secret-encoding to ascii", peerName, err)
	}
	return string(raw), nil
}

func parseAuthConfig(peerName string, t *config.Tree) (AuthConfig, error) {
	return parseAuthConfigWithGroups(peerName, t, policygroup.FromSection(map[string]any{}))
}

func parseAuthConfigWithGroups(peerName string, t *config.Tree, groups policygroup.Lookup) (AuthConfig, error) {
	var auth AuthConfig

	modeStr, ok := t.Get("mode")
	if !ok {
		return auth, fmt.Errorf("ipsec peer %q: %w", peerName, errIPsecAuthModeMissing)
	}
	mode, valid := ParseAuthMode(modeStr)
	if !valid {
		return auth, fmt.Errorf("ipsec peer %q authentication mode: unsupported value %q", peerName, modeStr)
	}
	auth.Mode = mode

	if v, ok := t.Get("local-id"); ok {
		auth.LocalID = v
	}
	if v, ok := t.Get("remote-id"); ok {
		auth.RemoteID = v
	}
	if err := parseIdentityPolicy(peerName, t, &auth); err != nil {
		return auth, err
	}
	if err := parseCertificatePolicy(peerName, t, &auth, groups); err != nil {
		return auth, err
	}
	if err := parseSessionResumption(peerName, t, &auth); err != nil {
		return auth, err
	}
	if err := parseCertificateStatusRequest(peerName, t, &auth); err != nil {
		return auth, err
	}

	// A pre-shared-secret peer and an EAP password mode read the same leaf,
	// because the password IS the shared secret in both. IsEAPPasswordMode
	// (validate.go) is the one declaration of which EAP modes carry one.
	if mode == AuthPreSharedSecret || IsEAPPasswordMode(mode) {
		psk, err := parsePreSharedSecret(peerName, t)
		if err != nil {
			return auth, err
		}
		auth.PSK = psk
	}
	// RFC 7296 Section 2.16 requires the responder to authenticate itself with a
	// public-key signature, whichever EAP method runs. Every EAP mode therefore
	// needs the certificate and the trust anchor, and x509 needs them for its own
	// signature. ValidatePKIRefs (validate.go) demands them from the same pair of
	// answers.
	if mode == AuthX509 || IsEAPMode(mode) {
		readCertificateRefs(t, &auth)
	}

	// Read in every mode, so ValidateIntermediateRefs can refuse the list on a
	// peer whose mode never reads it, rather than accepting a config that does
	// nothing.
	if names := t.GetSlice("intermediate-certificate"); len(names) > 0 {
		auth.Additions = &AuthAdditions{IntermediateCertificates: &CertificateRefs{Names: names}}
	}

	// Read in every mode, so ValidateEAPTLSIdentities can refuse the leaves on a
	// peer whose mode or connection-type never reads them.
	parseEAPTLSIdentityPolicy(t, &auth)

	// Read after every first-round leaf, because each round takes the peer's
	// certificate-count. ValidateSecondRounds refuses a second round on an EAP
	// peer, so it is parsed in every mode for that refusal to see it.
	if err := parseSecondRound(peerName, t, &auth); err != nil {
		return auth, err
	}

	return auth, nil
}

// readCertificateRefs reads the two PKI store names an auth config points at.
//
// Each one is written either as a leaf of the authentication container or as a
// leaf of the x509 container inside it. The flat leaf wins, and the container is
// read only for a name the flat leaf left empty.
func readCertificateRefs(t *config.Tree, auth *AuthConfig) {
	if v, ok := t.Get("ca-certificate"); ok {
		auth.CACertificate = v
	}
	if v, ok := t.Get("certificate"); ok {
		auth.Certificate = v
	}

	x509Tree := t.GetContainer("x509")
	if x509Tree == nil {
		return
	}
	if auth.CACertificate == "" {
		if v, ok := x509Tree.Get("ca-certificate"); ok {
			auth.CACertificate = v
		}
	}
	if auth.Certificate == "" {
		if v, ok := x509Tree.Get("certificate"); ok {
			auth.Certificate = v
		}
	}
}
