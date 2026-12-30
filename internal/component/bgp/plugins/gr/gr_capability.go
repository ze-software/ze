// Design: docs/guide/graceful-restart.md — the Graceful Restart capability Ze sends
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9494.md
// Related: gr.go — plugin event loop, GR capability decode, CLI decode
// Related: gr_llgr.go — the LLGR capability (code 71) Ze sends beside this one
// Related: gr_statement.go — a statement written as a word
//
// This file builds the RFC 4724 Graceful Restart capability (code 64) that Ze
// puts in every OPEN for a peer configured with a "graceful-restart" container.
// The reactor takes the payload verbatim (Peer.getPluginCapabilities,
// internal/component/bgp/reactor/peer.go), with one edit: restartFlagsFor
// (internal/component/bgp/reactor/peer_gr_flags.go) sets two kinds of bit. It
// sets the Restart State bit when BGP ran with graceful restart on this
// database before, until the session with the peer is Established once. No
// time limits it (Reactor.owesRestartState). It sets the Forwarding State bit
// of a family when the forwarding plane kept Ze's routes across a planned
// restart whose window is still open (Reactor.forwardingStateKept). A
// Forwarding State bit that is already set here, by forwarding-state-always
// (gr_forwarding_always.go), stays set.

package gr

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// grConfigName is the name the Graceful Restart capability carries in Ze:
// the YANG container under a peer's `session capability`, and the Name of
// the decoded capability.
const grConfigName = "graceful-restart"

// grCapCode is the BGP capability code for Graceful Restart.
// RFC 4724 Section 3: "Capability code: 64".
const grCapCode = 64

// parseGRInstanceBGPSection unwraps a `network/instance/*/bgp` config section
// into its canonical network instance name and bgp subtree map. An empty `{}`
// section signals removal (present == false).
func parseGRInstanceBGPSection(section sdk.ConfigSection) (instance string, bgpSubtree map[string]any, present bool, err error) {
	inst := normalizeGRInstance(section.NetworkInstance)
	if inst == "" {
		return "", nil, false, fmt.Errorf("bgp-gr: %s section missing network instance name", instanceRootBGP)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
		return "", nil, false, errGRInvalidBGPConfigJSON
	}
	if len(root) == 0 {
		return inst, nil, false, nil
	}
	netMap, ok := root[ni.ConfigRoot].(map[string]any)
	if !ok {
		return "", nil, false, errGRInvalidBGPConfigJSON
	}
	instList, ok := netMap[ni.InstanceListKey].(map[string]any)
	if !ok {
		return "", nil, false, errGRInvalidBGPConfigJSON
	}
	instMap, ok := instList[inst].(map[string]any)
	if !ok {
		return inst, nil, false, nil
	}
	bgpMap, ok := instMap[configRootBGP].(map[string]any)
	if !ok {
		return inst, nil, false, nil
	}
	return inst, bgpMap, true, nil
}

// settingsByInstance reads the per-peer settings one delivery holds over running,
// by normalized network instance. An instance the delivery does not name keeps its
// settings, and one delivered with no bgp block loses them. read answers the
// settings of one bgp subtree. running is not changed.
func settingsByInstance[S ~map[configjson.PeerConfigKey]V, V any](running map[string]S, sections []sdk.ConfigSection, read func(bgpSubtree map[string]any) (S, error)) (map[string]S, error) {
	next := make(map[string]S, len(running))
	maps.Copy(next, running)
	for _, section := range sections {
		var instance string
		var bgpSubtree map[string]any
		switch section.Root {
		case configRootBGP:
			// JSON that cannot be read states no setting here: the capability
			// extractor refuses the same section with the cause.
			bgpSubtree, _ = configjson.ParseBGPSubtree(section.Data)
		case instanceRootBGP:
			var err error
			instance, bgpSubtree, _, err = parseGRInstanceBGPSection(section)
			if err != nil {
				return nil, err
			}
		default:
			continue // a root this plugin did not ask for holds no peer
		}
		peers, err := read(bgpSubtree)
		if err != nil {
			return nil, fmt.Errorf("bgp-gr: %s%w", instanceErrorPrefix(instance), err)
		}
		delete(next, instance)
		if len(peers) > 0 {
			next[instance] = peers
		}
	}
	return next, nil
}

// grCapabilities computes gr's declaration from both the default bgp root and
// every network/instance/*/bgp root, stamping each declaration with its
// NetworkInstance. runGRPlugin registers gp.capabilityExtractor(); the tests
// drive grCapabilities through the SDK's CandidateCapabilities.
var grCapabilities sdk.CapabilityExtractor = func(sections []sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
	var caps []sdk.CapabilityDecl
	for _, s := range sections {
		switch s.Root {
		case configRootBGP:
			// RFC 9494: LLGR capability (code 71) declared alongside GR (code 64)
			caps = append(caps, extractGRCapabilities(s.Data)...)
			caps = append(caps, extractLLGRCapabilities(s.Data)...)
		case instanceRootBGP:
			inst, bgpSubtree, present, err := parseGRInstanceBGPSection(s)
			if err != nil {
				return sdk.CapabilityDeclaration{}, err
			}
			if !present {
				continue
			}
			if bgpSubtree == nil {
				continue
			}
			grCaps := extractGRCapabilitiesFromSubtree(inst, bgpSubtree, true, nil)
			llgrCaps := extractLLGRCapabilitiesFromSubtree(inst, bgpSubtree, true, nil)
			caps = append(caps, grCaps...)
			caps = append(caps, llgrCaps...)
		}
	}
	return sdk.CapabilityDeclaration{Capabilities: caps}, nil
}

// grRestartTimeDefault is the Restart Time Ze advertises when the
// "restart-time" leaf is absent. It matches the YANG default.
const grRestartTimeDefault = 120

// grRestartTimeMax is the largest value the 12-bit Restart Time field holds.
// RFC 4724 Section 3: "Restart Time in seconds (12 bits)".
const grRestartTimeMax = 4095

// grFamilyTupleLen is the wire length of one <AFI, SAFI, Flags for address
// family> tuple: 2 octets of AFI, 1 of SAFI, 1 of flags.
const grFamilyTupleLen = 4

// grFamilyMax bounds the tuple list.
// RFC 4724 Section 3: "Capability value: Consists of the "Restart Flags"
// field, "Restart Time" field, and 0 to 63 of the tuples <AFI, SAFI, Flags for
// address family>".
const grFamilyMax = 63

// grForwardStateClear is the "Flags for Address Family" octet of a family that
// is not under forwarding-state-always: every bit zero, which is the whole octet
// a cold start sends. For a family under that setting the octet is
// grForwardStateSet from the start (forwardStateFlags).
//
// RFC 4724 Section 4.1: "Unless allowed via configuration, the "Forwarding
// State" bit for an address family in the capability can be set only if the
// forwarding state has indeed been preserved for that address family during
// the restart." parseGRCapValue runs when the configuration is loaded, which
// is before any restart is known, so it cannot make that claim HERE. It is
// made later, by the same route the Restart State bit takes: restartFlagsFor
// (internal/component/bgp/reactor/peer_gr_flags.go) sets both on the way to
// the OPEN, from what the start learned of the last run and from the
// forwarding plane's own answer. Leaving this octet clear is therefore the
// starting point rather than the final word. A cold start goes through that
// edit too: no planned restart is open then, so forwardingStateKept answers
// no for every family and the octet stays clear.
//
// RFC 4724 Section 3 covers the rest of the octet: "The remaining bits are
// reserved and MUST be set to zero by the sender and ignored by the receiver".
const grForwardStateClear = 0x00

// grForwardStateSet is the same octet with the Forwarding State bit alone. It is
// the most significant bit in code 64 (RFC 4724 Section 3) and in code 71 (RFC
// 9494 Section 3.1).
const grForwardStateSet = 0x80

// grShortLivedNode and grLongLivedNode are the two symmetric phase containers
// under "graceful-restart": short-lived governs code 64 (RFC 4724) and
// long-lived governs code 71 (RFC 9494). Both hold a keyed "family" list.
const (
	grShortLivedNode  = "short-lived"
	grLongLivedNode   = "long-lived"
	grFamilyNode      = "family"
	grRestartTimeLeaf = "restart-time"
	grStaleTimeLeaf   = "stale-time"

	grOmissionReasonUnknownFamily = "unknown address family in this process's family index"
	grOmissionReasonNotStorable   = "address family cannot be stored by bgp-rib"
)

// parseGRCapValue extracts a GR capability hex value from a capability map's
// "graceful-restart" entry. Returns "" if no GR config is present.
//
// sessionFamilies are the address families the session carries, in the form
// configjson.SessionFamilies returns. When the "short-lived" container is absent,
// code 64 carries Restart Time 0 and zero family tuples, which RFC 4724
// Section 3 reads as a Receiving Speaker preserving nothing of its own and
// RFC 9494 Section 4.1 uses to skip the conventional GR phase when long-lived
// is configured. When "short-lived" is present, every session family becomes a
// tuple unless its "family" list narrows the set. A family the RIB plugin
// cannot store is left out with a warning, and when none is left the
// capability is still sent with no tuple, so Receiving Speaker procedures and
// End-of-RIB still apply.
//
// Caller MUST run refuseUncarriedGRFamilies over the same document first. That
// walk is where an uncarried family under short-lived or long-lived is refused,
// and it is the reason this function needs no error return.
//
// RFC 4724 Section 3: "When a sender of this capability does not include any
// <AFI, SAFI> in the capability, it means that the sender is not capable of
// preserving its forwarding state during BGP restart, but supports procedures
// for the Receiving Speaker (as defined in Section 4.2 of this document). In
// that case, the value of the "Restart Time" field advertised by the sender is
// irrelevant".
func parseGRCapValue(capMap map[string]any, peerAddr string, sessionFamilies []string) string {
	return parseGRCapValueWithOmissions(capMap, peerAddr, sessionFamilies, true, nil)
}

func parseGRCapValueWithOmissions(capMap map[string]any, peerAddr string, sessionFamilies []string, logWarnings bool, onOmission func(grCapabilityOmission)) string {
	return parseGRCapValueWithOmissionsInInstance("", capMap, peerAddr, sessionFamilies, logWarnings, onOmission)
}

func parseGRCapValueWithOmissionsInInstance(instance string, capMap map[string]any, peerAddr string, sessionFamilies []string, logWarnings bool, onOmission func(grCapabilityOmission)) string {
	if capMap == nil {
		return ""
	}
	grData, ok := capMap[grConfigName].(map[string]any)
	if !ok {
		return ""
	}

	shortData, hasShort := grData[grShortLivedNode].(map[string]any)
	if !hasShort {
		// RFC 4724 Section 3: "When a sender of this capability does not
		// include any <AFI, SAFI> in the capability, it means that the sender
		// is not capable of preserving its forwarding state during BGP
		// restart, but supports procedures for the Receiving Speaker (as
		// defined in Section 4.2 of this document)."
		// RFC 9494 Section 4.1: "if support for conventional Graceful Restart
		// is not desired for the session, the conventional GR phase can be
		// skipped by omitting all AFIs/SAFIs from the GR Capability,
		// advertising a Restart Time of zero, or both."
		return "0000"
	}

	families := grAdvertisedFamilies(shortData, sessionFamilies)
	always := forwardingAlwaysOf(grData)

	restartTime := uint16(grRestartTimeDefault)
	if rtVal, exists := shortData[grRestartTimeLeaf]; exists {
		if parsed, ok := configvalue.Int(rtVal); ok && parsed >= 0 {
			if parsed > grRestartTimeMax {
				if logWarnings {
					logger().Warn("graceful-restart short-lived restart-time exceeds 12-bit max, clamping",
						"code", diagnostic.CodeDoctorInternalDefect, "network-instance", instance, "peer", peerAddr, "value", parsed)
				}
				restartTime = grRestartTimeMax
			} else {
				restartTime = uint16(parsed)
			}
		}
	}

	// RFC 4724 Section 3: Restart Flags (4 bits) then Restart Time (12 bits).
	// The flags nibble stays zero here: the Restart State bit is a fact of a
	// restart, which the configuration does not know (grForwardStateClear).
	value := make([]byte, 0, 2+len(families)*grFamilyTupleLen)
	value = append(value, byte(restartTime>>8), byte(restartTime))

	tuples := 0
	for _, name := range families {
		if tuples == grFamilyMax {
			if logWarnings {
				logger().Warn("graceful-restart family list truncated at the RFC 4724 maximum",
					"code", codeDoctorBGPGRCapability, "network-instance", instance, "peer", peerAddr, "maximum", grFamilyMax, "configured", len(families))
			}
			if onOmission != nil {
				var reasonBuf textbuf.Buffer
				onOmission(grCapabilityOmission{
					networkInstance: instance,
					peer:            peerAddr,
					phase:           grShortLivedNode,
					family:          name,
					reason:          reasonBuf.Str("exceeds RFC 4724 maximum of ").Int(grFamilyMax).Str(" families (").Int(int64(len(families))).Str(" configured)").String(),
				})
			}
			break
		}
		fam, ok := family.LookupFamily(name)
		if !ok {
			if logWarnings {
				logger().Warn("graceful-restart skips an address family the family index does not know",
					"code", codeDoctorBGPGRCapability, "network-instance", instance, "peer", peerAddr, "family", name)
			}
			if onOmission != nil {
				onOmission(grCapabilityOmission{
					networkInstance: instance,
					peer:            peerAddr,
					phase:           grShortLivedNode,
					family:          name,
					reason:          grOmissionReasonUnknownFamily,
				})
			}
			continue
		}
		if !nlrisplit.Supported(fam) {
			if logWarnings {
				logger().Warn("graceful-restart omits an address family the RIB cannot store",
					"code", codeDoctorBGPGRCapability, "network-instance", instance, "peer", peerAddr, "family", name)
			}
			if onOmission != nil {
				onOmission(grCapabilityOmission{
					networkInstance: instance,
					peer:            peerAddr,
					phase:           grShortLivedNode,
					family:          name,
					reason:          grOmissionReasonNotStorable,
				})
			}
			continue
		}
		// RFC 4724 Section 3: "The AFI and SAFI, taken in combination,
		// indicate that Graceful Restart is supported for routes that are
		// advertised with the same AFI and SAFI."
		value = append(value,
			byte(fam.AFI>>8), byte(fam.AFI),
			byte(fam.SAFI),
			forwardStateFlags(always, name),
		)
		tuples++
	}

	return hex.EncodeToString(value)
}

// grAdvertisedFamilies answers which address families the code-64 capability
// names when the short-lived container is present. When its "family" list is
// absent, every family the session carries is advertised; when present, only
// the listed keys (sorted by configvalue.ListEntries) are advertised.
//
// This governs code 64 alone. parseLLGRCapValue (gr_llgr.go) reads the sibling
// "long-lived" container instead, so code 64 and code 71 family memberships
// stay independent (RFC 9494 Section 4.1, Section 4.2).
func grAdvertisedFamilies(shortData map[string]any, sessionFamilies []string) []string {
	raw, exists := shortData[grFamilyNode]
	if !exists {
		return sessionFamilies
	}
	entries := configvalue.ListEntries(raw)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Key)
	}
	return names
}

// refuseUncarriedGRSections runs the graceful-restart family check, the
// forwarding-state-always check and the advertise-llgr-stale check over every bgp
// and network/instance/*/bgp section of one delivery. It is the whole of what this
// plugin refuses, and the offline validate, config-verify and Stage 2 all call it
// so that they answer alike (register.go; parseGRRuntimeConfigOver).
func refuseUncarriedGRSections(sections []sdk.ConfigSection) error {
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			if err := refuseUncarriedGRFamilies(section.Data); err != nil {
				return err
			}
			bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				continue // the capability extractor refuses JSON that cannot be read
			}
			if err := refuseUnofferedForwardingAlways("", bgpSubtree); err != nil {
				return err
			}
			if err := refuseExternalAdvertiseStale("", bgpSubtree); err != nil {
				return err
			}
		case instanceRootBGP:
			inst, bgpSubtree, present, err := parseGRInstanceBGPSection(section)
			if err != nil {
				return err
			}
			if !present {
				continue
			}
			if bgpSubtree == nil {
				continue
			}
			if err := refuseUncarriedGRFamiliesSubtree(inst, bgpSubtree); err != nil {
				return err
			}
			if err := refuseUnofferedForwardingAlways(inst, bgpSubtree); err != nil {
				return err
			}
			if err := refuseExternalAdvertiseStale(inst, bgpSubtree); err != nil {
				return err
			}
		}
	}
	return nil
}

func refuseUncarriedGRFamilies(jsonStr string) error {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	if !ok {
		return nil
	}
	return refuseUncarriedGRFamiliesSubtree("", bgpSubtree)
}

func refuseUncarriedGRFamiliesSubtree(instance string, bgpSubtree map[string]any) error {
	var refusal error
	configjson.ForEachPeer(bgpSubtree, func(peerAddr string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		if refusal != nil {
			return
		}
		sessionFamilies := configjson.SessionFamilies(peerMap, groupMap)
		if err := refusePeerGRFamilies(grCapabilityFor(peerMap, groupMap), peerAddr, sessionFamilies); err != nil {
			if instance != "" {
				refusal = fmt.Errorf("network instance %s: %w", instance, err)
				return
			}
			refusal = err
		}
	})
	return refusal
}

// grCapabilityFor answers which "graceful-restart" container governs one
// peer: its own when it writes one, and its group's otherwise.
//
// A container on the peer REPLACES the container on the group rather than
// adding to it (ze-graceful-restart.yang), so exactly one of the two decides
// what the peer advertises. This function is the only statement of that
// precedence, and both the guard and the builder take it from here. They read
// it separately until 2026-09-20, and the guard read BOTH containers: a group
// list a peer overrode was refused on that peer's behalf although no OPEN
// would ever carry it, and FatalOnConfigError made the refusal stop ze.
//
// A statement written as a word is read here too (readGRStatements), so every
// caller sees a block, or none when the statement turns the capability off.
func grCapabilityFor(peerMap, groupMap map[string]any) map[string]any {
	if capMap := configjson.GetCapability(peerMap); capMap[grConfigName] != nil {
		return readGRStatements(capMap)
	}
	if groupMap == nil {
		return nil
	}
	return readGRStatements(configjson.GetCapability(groupMap))
}

// refusePeerGRFamilies checks both the "short-lived family" list and the
// "long-lived family" list of one capability map against the families the
// session carries, and checks end-of-rib-wait and each long-lived entry's stale-time
// and max-stale-time.
func refusePeerGRFamilies(capMap map[string]any, peerAddr string, sessionFamilies []string) error {
	statement, exists := capMap[grConfigName]
	// refuse-by-default: guards refuseUncarriedGRFamiliesSubtree -- a peer with no graceful-restart container has no GR families to check
	if !exists {
		return nil
	}
	grData, ok := statement.(map[string]any)
	if !ok {
		return refuseGRWord(peerAddr, grConfigName, statement, "enable, disable, require or refuse")
	}
	if _, err := endOfRIBWaitOf(grData); err != nil {
		return fmt.Errorf("peer %s: graceful-restart %w: set %s to a value in %d..%d seconds",
			peerAddr, err, endOfRIBWaitLeaf, endOfRIBWaitMin, endOfRIBWaitMax)
	}
	if err := refusePeerPhaseFamilies(grData, grShortLivedNode, peerAddr, sessionFamilies, false); err != nil {
		return err
	}
	return refusePeerPhaseFamilies(grData, grLongLivedNode, peerAddr, sessionFamilies, true)
}

// refusePeerPhaseFamilies checks one phase container ("short-lived" or
// "long-lived") under graceful-restart: every listed family must be carried by
// the session, and when requireStaleTime is true (long-lived), each entry must
// carry a valid stale-time in 0..16777215, and a max-stale-time in the same range
// or none.
func refusePeerPhaseFamilies(grData map[string]any, phase, peerAddr string, sessionFamilies []string, requireStaleTime bool) error {
	phaseRaw, exists := grData[phase]
	// refuse-by-default: guards refusePeerGRFamilies -- absent phase container means the operator left that phase unconfigured
	if !exists {
		return nil
	}
	phaseData, ok := phaseRaw.(map[string]any)
	if !ok {
		return refuseGRWord(peerAddr, grConfigName+" "+phase, phaseRaw, "enable or disable")
	}
	famRaw, exists := phaseData[grFamilyNode]
	// refuse-by-default: guards refusePeerGRFamilies -- absent family list means default (short-lived) or off (long-lived)
	if !exists {
		return nil
	}
	if _, isMap := famRaw.(map[string]any); !isMap {
		return fmt.Errorf("peer %s: graceful-restart %s family arrived as %T, and the config lowering writes a list as a map",
			peerAddr, phase, famRaw)
	}
	for _, entry := range configvalue.ListEntries(famRaw) {
		if !slices.Contains(sessionFamilies, entry.Key) {
			return fmt.Errorf(
				"peer %s: graceful-restart %s family names %q, and the peer carries %s: "+
					"add %q to the peer's family list, or remove it from graceful-restart %s family",
				peerAddr, phase, entry.Key, strings.Join(sessionFamilies, ", "), entry.Key, phase)
		}
		if !requireStaleTime {
			continue
		}
		llst, valid := configvalue.Int(entry.Fields[grStaleTimeLeaf])
		if !valid {
			return fmt.Errorf(
				"peer %s: graceful-restart %s family %q requires stale-time in 0..%d: "+
					"set stale-time to a value in 0..%d seconds",
				peerAddr, phase, entry.Key, llgrStaleTimeMax, llgrStaleTimeMax)
		}
		if llst < 0 {
			return fmt.Errorf(
				"peer %s: graceful-restart %s family %q stale-time %d is negative: "+
					"set stale-time to a value in 0..%d seconds",
				peerAddr, phase, entry.Key, llst, llgrStaleTimeMax)
		}
		if llst > llgrStaleTimeMax {
			return fmt.Errorf(
				"peer %s: graceful-restart %s family %q stale-time %d exceeds 24-bit max %d: "+
					"set stale-time to a value in 0..%d seconds",
				peerAddr, phase, entry.Key, llst, llgrStaleTimeMax, llgrStaleTimeMax)
		}
		if _, err := maxStaleTimeOf(entry.Fields); err != nil {
			return fmt.Errorf(
				"peer %s: graceful-restart %s family %q %w: "+
					"set max-stale-time to a value in 0..%d seconds",
				peerAddr, phase, entry.Key, err, llgrStaleTimeMax)
		}
	}
	return nil
}

// extractGRCapabilities parses bgp config JSON and returns per-peer GR capabilities.
// Handles both standalone peers (bgp.peer) and grouped peers (bgp.group.<name>.peer).
//
// Caller MUST run refuseUncarriedGRFamilies over the same section first, so
// that every "graceful-restart family" name this walk reads is one the peer
// carries.
func extractGRCapabilities(jsonStr string) []sdk.CapabilityDecl {
	caps, _ := extractGRCapabilitiesWithOmissions(jsonStr, true, nil, nil)
	return caps
}

func extractGRCapabilitiesWithOmissions(jsonStr string, logWarnings bool, onOmission func(grCapabilityOmission), onInvalidJSON func()) ([]sdk.CapabilityDecl, bool) {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	// refuse-by-default: guards grCapabilities -- a config section without a bgp subtree declares no GR capabilities
	if !ok {
		if onInvalidJSON != nil {
			onInvalidJSON()
		} else if logWarnings {
			logger().Warn("invalid JSON in bgp config",
				"code", diagnostic.CodeDoctorInternalDefect,
				"fix", fixShowErrors)
		}
		return nil, false
	}
	return extractGRCapabilitiesFromSubtree("", bgpSubtree, logWarnings, onOmission), true
}

func extractGRCapabilitiesFromSubtree(instance string, bgpSubtree map[string]any, logWarnings bool, onOmission func(grCapabilityOmission)) []sdk.CapabilityDecl {
	var caps []sdk.CapabilityDecl

	configjson.ForEachPeer(bgpSubtree, func(peerAddr string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		families := configjson.SessionFamilies(peerMap, groupMap)
		capValue := parseGRCapValueWithOmissionsInInstance(instance, grCapabilityFor(peerMap, groupMap), peerAddr, families, logWarnings, onOmission)
		if capValue == "" {
			return
		}

		caps = append(caps, sdk.CapabilityDecl{
			Code:            grCapCode,
			Encoding:        sdk.CapEncodingHex,
			Payload:         capValue,
			Peers:           []string{configjson.CapabilitySelector(peerAddr, origin)},
			NetworkInstance: instance,
		})
		if logWarnings {
			logger().Debug("gr capability", "network-instance", instance, "peer", peerAddr)
		}
	})

	return caps
}

// capabilityExtractor returns the SDK capability extractor bound to gp so an
// invalid BGP config JSON section raises doctor-internal-defect through
// gp.issues in addition to logging, across both bgp and network/instance/*/bgp.
func (gp *grPlugin) capabilityExtractor() sdk.CapabilityExtractor {
	return func(sections []sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
		var caps []sdk.CapabilityDecl
		for _, s := range sections {
			switch s.Root {
			case configRootBGP:
				grCaps, ok := extractGRCapabilitiesWithOmissions(s.Data, true, nil, func() {
					gp.reportInternalDefect("bgp-config-json", "invalid JSON in bgp config section while building GR capabilities", nil)
				})
				if !ok {
					return sdk.CapabilityDeclaration{}, errGRInvalidBGPConfigJSON
				}
				caps = append(caps, grCaps...)
				caps = append(caps, extractLLGRCapabilities(s.Data)...)
			case instanceRootBGP:
				inst, bgpSubtree, present, err := parseGRInstanceBGPSection(s)
				if err != nil {
					gp.reportInternalDefect("bgp-config-json/"+s.NetworkInstance, "invalid JSON in network instance bgp config section while building GR capabilities", err)
					return sdk.CapabilityDeclaration{}, err
				}
				if !present {
					continue
				}
				if bgpSubtree == nil {
					continue
				}
				caps = append(caps, extractGRCapabilitiesFromSubtree(inst, bgpSubtree, true, nil)...)
				caps = append(caps, extractLLGRCapabilitiesFromSubtree(inst, bgpSubtree, true, nil)...)
			}
		}
		return sdk.CapabilityDeclaration{Capabilities: caps}, nil
	}
}

// collectGRCapabilityOmissions walks one bgp config JSON section without
// emitting duplicate warnings and returns every configured short-lived or
// long-lived GR family that this running process omits from codes 64 and 71.
func collectGRCapabilityOmissions(jsonStr string) []grCapabilityOmission {
	var omissions []grCapabilityOmission
	record := func(o grCapabilityOmission) {
		omissions = append(omissions, o)
	}
	extractGRCapabilitiesWithOmissions(jsonStr, false, record, nil)
	extractLLGRCapabilitiesWithOmissions(jsonStr, false, record)
	return omissions
}

func collectGRCapabilityOmissionsFromSubtree(instance string, bgpSubtree map[string]any) []grCapabilityOmission {
	var omissions []grCapabilityOmission
	record := func(o grCapabilityOmission) {
		omissions = append(omissions, o)
	}
	extractGRCapabilitiesFromSubtree(instance, bgpSubtree, false, record)
	extractLLGRCapabilitiesFromSubtree(instance, bgpSubtree, false, record)
	return omissions
}
