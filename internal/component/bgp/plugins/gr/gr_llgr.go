// Design: docs/architecture/core-design.md — LLGR capability decode and format
// RFC: standards/rfc/short/rfc9494.md — Long-Lived Graceful Restart
// Overview: gr.go — GR plugin entry point, event dispatch, and capability storage
// Related: gr_state.go — GR state machine (extended for LLGR in spec-llgr-2)

package gr

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrFamily represents an AFI/SAFI entry in the LLGR capability.
// RFC 9494 Section 3: each tuple is 7 bytes: AFI(2) + SAFI(1) + Flags(1) + LLST(3).
type llgrFamily struct {
	AFI          uint16 `json:"afi"`
	SAFI         uint8  `json:"safi"`
	ForwardState bool   `json:"forward-state"`
	LLST         uint32 `json:"long-lived-stale-time"`
}

// llgrResult represents a decoded LLGR capability.
type llgrResult struct {
	Name     string       `json:"name"`
	Families []llgrFamily `json:"families,omitempty"`
}

// llgrPeerCap holds LLGR capability data extracted from a peer's OPEN message.
// Used by the state machine to determine LLST per family.
type llgrPeerCap struct {
	connectionID uint64 // immutable OPEN physical connection
	Families     []llgrCapFamily
}

// llgrCapFamily represents one AFI/SAFI entry in a peer's LLGR capability.
type llgrCapFamily struct {
	Family       family.Family // typed AFI/SAFI identity
	ForwardState bool          // F-bit: peer preserved forwarding state during LLGR
	LLST         uint32        // Long-Lived Stale Time in seconds (0-16777215)
}

// decodeLLGR decodes LLGR capability wire bytes.
// RFC 9494 Section 3: Wire format is a sequence of 7-byte tuples:
//   - AFI (2 bytes) + SAFI (1 byte) + Flags (1 byte) + LLST (3 bytes)
//
// Unlike GR capability (code 64), there is no global header.
// Partial tuples (<7 bytes remaining) are silently ignored.
func decodeLLGR(data []byte) (*llgrResult, error) {
	// RFC 9494 Section 3: capability value is a sequence of 7-byte tuples.
	// A non-empty value that is not a multiple of 7 has trailing garbage,
	// but we still parse complete tuples and ignore the remainder.
	if len(data) > 0 && len(data) < 7 {
		return nil, fmt.Errorf("LLGR capability too short: need at least 7 bytes per tuple, got %d", len(data))
	}

	result := &llgrResult{
		Name: "long-lived-graceful-restart",
	}

	// RFC 9494 Section 3: parse 7-byte AFI/SAFI tuples
	remaining := data
	for len(remaining) >= 7 {
		afi := (uint16(remaining[0]) << 8) | uint16(remaining[1])
		safi := remaining[2]
		flags := remaining[3]
		// RFC 9494 Section 3: LLST is 24-bit unsigned integer (3 bytes big-endian)
		llst := (uint32(remaining[4]) << 16) | (uint32(remaining[5]) << 8) | uint32(remaining[6])

		result.Families = append(result.Families, llgrFamily{
			AFI:          afi,
			SAFI:         safi,
			ForwardState: (flags & 0x80) != 0, // F-bit is bit 0 (high bit of flags byte)
			LLST:         llst,
		})
		remaining = remaining[7:]
	}

	return result, nil
}

// llgrResultToPeerCap converts a decoded LLGR wire result to the state machine's
// capability representation, packing AFI/SAFI numbers into family.Family.
func llgrResultToPeerCap(r *llgrResult) *llgrPeerCap {
	peerCap := &llgrPeerCap{
		Families: make([]llgrCapFamily, 0, len(r.Families)),
	}
	for _, f := range r.Families {
		peerCap.Families = append(peerCap.Families, llgrCapFamily{
			Family:       family.Family{AFI: family.AFI(f.AFI), SAFI: family.SAFI(f.SAFI)},
			ForwardState: f.ForwardState,
			LLST:         f.LLST,
		})
	}
	return peerCap
}

// formatLLGRText formats LLGR capability as human-readable text.
func formatLLGRText(r *llgrResult) string {
	var sb textbuf.Buffer
	sb.Str("long-lived-graceful-restart")
	for _, f := range r.Families {
		fmt.Fprintf(&sb, " afi=%d/safi=%d llst=%d", f.AFI, f.SAFI, f.LLST) //nolint:errcheck // buffer output
		if f.ForwardState {
			sb.Str("(F)")
		}
	}
	return sb.String()
}

// llgrStaleTimeMax is the largest value the 24-bit Long-Lived Stale Time field
// holds (RFC 9494 Section 3.1).
const llgrStaleTimeMax = 16777215

// llgrFamilyMax bounds the code-71 tuple list to a single RFC 5492 capability
// TLV: each tuple is 7 octets and Capability Length is 1 octet (max 255), so at
// most 36 tuples (252 octets) fit without truncating the length byte.
const llgrFamilyMax = 36

// parseLLGRCapValue extracts LLGR capability hex from a capability map's
// "graceful-restart" -> "long-lived" -> "family" list. Returns "" when no
// per-family LLGR entry is configured.
//
// RFC 9494 Section 3.1: "If the LLGR capability is advertised, the Graceful
// Restart capability [RFC4724] MUST also be advertised; see Section 4.1."
// Reading from capMap["graceful-restart"] structurally guarantees code 71 is
// never declared without code 64.
//
// RFC 9494 Section 5: "Implementations MUST NOT enable these procedures by
// default. They MUST require affirmative configuration per AFI/SAFI in order
// to enable them." Only families explicitly listed under long-lived > family
// are encoded into code 71, each with its own Long-Lived Stale Time.
func parseLLGRCapValue(capMap map[string]any, peerAddr string) string {
	return parseLLGRCapValueWithOmissions(capMap, peerAddr, true, nil)
}

func parseLLGRCapValueWithOmissions(capMap map[string]any, peerAddr string, logWarnings bool, onOmission func(grCapabilityOmission)) string {
	if capMap == nil {
		return ""
	}
	grData, ok := capMap[grConfigName].(map[string]any)
	// refuse-by-default: guards extractLLGRCapabilities -- absent graceful-restart container declares no code 71
	if !ok {
		return ""
	}
	longData, ok := grData[grLongLivedNode].(map[string]any)
	// refuse-by-default: guards extractLLGRCapabilities -- absent long-lived container means LLGR is off for this peer
	if !ok {
		return ""
	}

	entries := configvalue.ListEntries(longData[grFamilyNode])
	if len(entries) == 0 {
		return ""
	}

	var buf []byte
	tuples := 0
	for _, entry := range entries {
		if tuples == llgrFamilyMax {
			if logWarnings {
				logger().Warn("graceful-restart long-lived family list truncated at the RFC 5492 capability length maximum",
					"code", codeDoctorBGPGRCapability, "peer", peerAddr, "maximum", llgrFamilyMax, "configured", len(entries))
			}
			if onOmission != nil {
				var reasonBuf textbuf.Buffer
				onOmission(grCapabilityOmission{
					peer:   peerAddr,
					phase:  grLongLivedNode,
					family: entry.Key,
					reason: reasonBuf.Str("exceeds RFC 5492 maximum of ").Int(llgrFamilyMax).Str(" families (").Int(int64(len(entries))).Str(" configured)").String(),
				})
			}
			break
		}
		f, ok := family.LookupFamily(entry.Key)
		if !ok {
			if logWarnings {
				logger().Warn("graceful-restart long-lived skips an unknown address family",
					"code", codeDoctorBGPGRCapability, "peer", peerAddr, "family", entry.Key)
			}
			if onOmission != nil {
				onOmission(grCapabilityOmission{
					peer:   peerAddr,
					phase:  grLongLivedNode,
					family: entry.Key,
					reason: grOmissionReasonUnknownFamily,
				})
			}
			continue
		}
		if !nlrisplit.Supported(f) {
			if logWarnings {
				logger().Warn("graceful-restart long-lived omits an address family the RIB cannot store",
					"code", codeDoctorBGPGRCapability, "peer", peerAddr, "family", entry.Key)
			}
			if onOmission != nil {
				onOmission(grCapabilityOmission{
					peer:   peerAddr,
					phase:  grLongLivedNode,
					family: entry.Key,
					reason: grOmissionReasonNotStorable,
				})
			}
			continue
		}

		llstVal, ok := configvalue.Int(entry.Fields[grStaleTimeLeaf])
		if !ok {
			if logWarnings {
				logger().Warn("graceful-restart long-lived skips family with non-integer stale-time",
					"code", codeDoctorBGPGRCapability, "peer", peerAddr, "family", entry.Key)
			}
			continue
		}
		if llstVal < 0 {
			if logWarnings {
				logger().Warn("graceful-restart long-lived skips family with negative stale-time",
					"code", codeDoctorBGPGRCapability, "peer", peerAddr, "family", entry.Key, "value", llstVal)
			}
			continue
		}

		// RFC 9494 Section 3.1: Long-Lived Stale Time is a 24-bit field (max 16777215).
		var llst uint32
		if llstVal > llgrStaleTimeMax {
			if logWarnings {
				logger().Warn("graceful-restart long-lived stale-time exceeds 24-bit max, clamping",
					"code", diagnostic.CodeDoctorInternalDefect, "peer", peerAddr, "family", entry.Key, "value", llstVal)
			}
			llst = llgrStaleTimeMax
		} else {
			llst = uint32(llstVal)
		}

		// RFC 9494 Section 3.1: each tuple is 7 bytes:
		// AFI (2 bytes) + SAFI (1 byte) + Flags (1 byte: F-bit=1, reserved=0) + LLST (3 bytes).
		buf = append(buf,
			byte(f.AFI>>8), byte(f.AFI),
			byte(f.SAFI),
			0x80, // F-bit set (forwarding state preserved); bits 1-7 MUST be zero
			byte(llst>>16), byte(llst>>8), byte(llst),
		)
		tuples++
	}

	if len(buf) == 0 {
		return ""
	}

	return hex.EncodeToString(buf)
}

// llgrCapCode is the Long-Lived Graceful Restart capability code (RFC 9494).
const llgrCapCode = 71

// extractLLGRCapabilities extracts LLGR capability declarations from BGP config.
// Returns CapabilityDecl entries for code 71 (one per peer whose effective
// graceful-restart container configures at least one long-lived family).
//
// Uses grCapabilityFor so peer/group precedence matches extractGRCapabilities
// and refuseUncarriedGRFamilies: a peer's graceful-restart container replaces
// its group's container rather than merging with it.
func extractLLGRCapabilities(jsonStr string) []sdk.CapabilityDecl {
	return extractLLGRCapabilitiesWithOmissions(jsonStr, true, nil)
}

func extractLLGRCapabilitiesWithOmissions(jsonStr string, logWarnings bool, onOmission func(grCapabilityOmission)) []sdk.CapabilityDecl {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	if !ok {
		return nil
	}

	var caps []sdk.CapabilityDecl

	configjson.ForEachPeer(bgpSubtree, func(peerAddr string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		capValue := parseLLGRCapValueWithOmissions(grCapabilityFor(peerMap, groupMap), peerAddr, logWarnings, onOmission)
		if capValue == "" {
			return
		}

		caps = append(caps, sdk.CapabilityDecl{
			Code:     llgrCapCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  capValue,
			Peers:    []string{configjson.CapabilitySelector(peerAddr, origin)},
		})
		if logWarnings {
			logger().Debug("llgr capability", "peer", peerAddr)
		}
	})

	return caps
}

// familyIgnoreMismatch is the sibling key of the session family list that is
// not an address family. parseFamiliesFromTree
// (internal/component/bgp/reactor/config.go) skips it by name, and so does
// this walk: a family named after it does not exist.
const familyIgnoreMismatch = "ignore-mismatch"

// familyModeDisable is the "mode" value that takes a family out of the
// session. ze-bgp-conf.yang says of it: "disable does not advertise it".
const familyModeDisable = "disable"

// collectPeerFamilies returns the address families the peer's SESSION carries,
// which is the set the reactor negotiates for it.
//
// It answers the same question as parseFamiliesFromTree
// (internal/component/bgp/reactor/config.go) and MUST answer it the same way,
// because a family named in a Graceful Restart capability but absent from the
// session promises a peer that Ze preserves routes the session cannot carry
// (RFC 4724 Section 3). Two readers of one list is already one too many; they
// disagreeing is the defect this shape exists to prevent.
//
// So two rules come from that reader rather than from this package. A group's
// families are MERGED into the peer's rather than replaced by them, because
// deepMergeAt (internal/component/bgp/config/resolve.go) merges the resolved
// tree key by key and the reactor negotiates every key of the result. And an
// entry whose mode is "disable" is dropped, because the reactor skips it and
// the session therefore never negotiates that family.
//
// The mode is read from the peer's entry first and from the group's only when
// the peer's states none, which is what the deep merge produces for that leaf.
//
// A peer that configures no family at all carries the implicit family, and
// that name comes from capability.FamilyImplicit rather than from a literal
// here: Negotiate substitutes exactly that family for a side advertising no
// Multiprotocol capability, so a second spelling of it would be a second
// declaration of one fact.
func collectPeerFamilies(peerMap, groupMap map[string]any) []string {
	peerEntries := sessionFamilyEntries(peerMap)
	groupEntries := sessionFamilyEntries(groupMap)

	named := make(map[string]struct{}, len(peerEntries)+len(groupEntries))
	for key := range groupEntries {
		named[key] = struct{}{}
	}
	for key := range peerEntries {
		named[key] = struct{}{}
	}

	families := make([]string, 0, len(named))
	for key := range named {
		if key == familyIgnoreMismatch {
			continue
		}
		mode := familyEntryMode(peerEntries[key])
		if mode == "" {
			mode = familyEntryMode(groupEntries[key])
		}
		if mode == familyModeDisable {
			continue
		}
		families = append(families, key)
	}
	if len(families) == 0 {
		return []string{capability.FamilyImplicit.String()}
	}
	// Sorted so one configuration always produces one tuple order, in both
	// the code-64 and the code-71 capability.
	slices.Sort(families)
	return families
}

// sessionFamilyEntries returns the raw session family list of a peer or group
// config map, keyed by family name.
//
// The list sits under "session", beside "capability"
// (/bgp/peer/session/family, ze-bgp-conf.yang), which is the same level
// configjson.GetCapability reads from. "family" is a YANG list keyed by
// "name", and a list is lowered to a map from key to entry body
// ((*Tree).toMap, internal/component/config/tree.go), so the names are the
// keys.
//
// The map is returned rather than a name slice because the entry BODY carries
// the "mode" leaf that decides whether the session has the family at all, and
// configvalue.ListEntries cannot be used here: it drops an entry whose body is
// not a map, and `ipv4/unicast disable;` is written exactly that way.
func sessionFamilyEntries(m map[string]any) map[string]any {
	session, ok := m["session"].(map[string]any)
	// refuse-by-default: guards collectPeerFamilies -- peer without a session block carries no explicit family entries
	if !ok {
		return nil
	}
	entries, ok := session["family"].(map[string]any)
	// refuse-by-default: guards collectPeerFamilies -- session without a family list falls back to the implicit family
	if !ok {
		return nil
	}
	return entries
}

// familyEntryMode reads the "mode" of one session family entry, which the
// operator can write as the entry's own value or as a leaf inside its body.
// An entry that states no mode answers "", which is not the same as "enable":
// the caller needs the difference to let a peer's silence fall through to its
// group.
func familyEntryMode(entry any) string {
	switch v := entry.(type) {
	case string:
		return v
	case map[string]any:
		mode, _ := v["mode"].(string)
		return mode
	}
	return ""
}

// decodeLLGRMode handles "decode capability 71 <hex>" in decode mode.
func decodeLLGRMode(format, hexData string, writeJSON func([]byte) error, writeText func(string) error, writeUnknown func() error) error {
	data, err := hex.DecodeString(hexData)
	if err != nil {
		return writeUnknown()
	}

	result, decErr := decodeLLGR(data)
	if decErr != nil {
		return writeUnknown()
	}

	if format == decodeFormatText {
		return writeText(formatLLGRText(result))
	}
	jsonBytes, jsonErr := json.Marshal(result)
	if jsonErr != nil {
		return writeUnknown()
	}
	return writeJSON(jsonBytes)
}

// runCLIDecodeLLGR decodes LLGR capability hex from CLI arguments.
func runCLIDecodeLLGR(hexData string, textOutput bool, stdout, stderr io.Writer) int {
	return runCLIDecodeCap(hexData, textOutput, decodeLLGR, formatLLGRText, stdout, stderr)
}
