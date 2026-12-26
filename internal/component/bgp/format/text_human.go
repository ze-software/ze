// Design: docs/architecture/api/json-format.md — human-readable text rendering
// Overview: text.go — message format dispatch

package format

import (
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bufpool"
	"github.com/ze-software/ze/internal/core/family"

	bgpfilter "github.com/ze-software/ze/internal/component/bgp/filter"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// appendFilterResultText appends FilterResult as text to buf.
// Uses AnnouncedByFamily()/WithdrawnByFamily() for RFC 4760-correct next-hop per family.
// ctx provides ADD-PATH state per family.
func appendFilterResultText(buf []byte, peer *plugin.PeerInfo, result bgpfilter.FilterResult, msgID, sourcePolicyEpoch, sourceReceipt uint64, direction rpc.MessageDirection, ctx *bgpctx.EncodingContext) []byte {
	// Uniform header: peer <ip> remote as <asn> <direction> update <id>
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = direction.AppendTo(buf)
	buf = append(buf, " update "...)
	buf = strconv.AppendUint(buf, msgID, 10)
	buf = appendSourcePolicyEpochText(buf, sourcePolicyEpoch)
	buf = appendSourceReceiptText(buf, sourceReceipt)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)

	announced := result.AnnouncedByFamily(ctx)
	withdrawn := result.WithdrawnByFamily(ctx)

	if len(announced) == 0 && len(withdrawn) == 0 {
		// Empty UPDATE (End-of-RIB marker or attribute-only): minimal text line
		buf = append(buf, '\n')
		return buf
	}

	// Attributes (shared across all families)
	buf = appendAttributesText(buf, result)

	// Announced routes: next <nh> nlri <fam> add <nlri>[,<nlri>]...
	for i := range announced {
		fam := &announced[i]
		if fam.SplitErr != nil {
			buf = appendTextNLRIError(buf, peer, fam, false)
			continue
		}
		buf = append(buf, ' ')
		buf = append(buf, textparse.ShortNext...)
		buf = append(buf, ' ')
		buf = fam.NextHop.AppendTo(buf)
		buf = appendTextFamilyNLRIs(buf, fam.Family, fam.NLRIs, false)
	}

	// Withdrawn routes: nlri <fam> del <nlri>[,<nlri>]...
	for i := range withdrawn {
		fam := &withdrawn[i]
		if fam.SplitErr != nil {
			buf = appendTextNLRIError(buf, peer, fam, true)
			continue
		}
		buf = appendTextFamilyNLRIs(buf, fam.Family, fam.NLRIs, true)
	}

	buf = append(buf, '\n')
	return buf
}

// appendTextNLRIError emits a top-level <nlri-error> section for an announced
// or withdrawn NLRI field whose wire bytes failed to split into routes, and
// logs a warning under CodeDoctorBGPTextNLRIUnsplittable.
//
// Grammar (docs/architecture/api/text-format.md):
//
//	["next" <address>] "nlri-error" <family> <action> <reason-token> "raw" <hex>
//
// Announced errors carry "next <address>" only when fam.NextHop is valid.
func appendTextNLRIError(buf []byte, peer *plugin.PeerInfo, fam *bgpfilter.FamilyNLRI, withdraw bool) []byte {
	action := textparse.KWAdd
	if withdraw {
		action = textparse.KWDel
	}
	formatLogger().Warn("BGP text event NLRI field did not split",
		"code", CodeDoctorBGPTextNLRIUnsplittable,
		"fix", fixTextNLRIUnsplittable,
		"peer", peer.Address,
		"family", fam.Family,
		"action", action,
		"error", fam.SplitErr,
	)

	if !withdraw && fam.NextHop.IsValid() {
		buf = append(buf, ' ')
		buf = append(buf, textparse.ShortNext...)
		buf = append(buf, ' ')
		buf = fam.NextHop.AppendTo(buf)
	}
	buf = append(buf, ' ')
	buf = append(buf, textparse.KWNLRIError...)
	buf = append(buf, ' ')
	buf = fam.Family.AppendTo(buf)
	buf = append(buf, ' ')
	buf = append(buf, action...)
	buf = append(buf, ' ')
	buf = appendTextNLRIErrorReason(buf, fam.SplitErr)
	buf = append(buf, ' ')
	buf = append(buf, textparse.KWRaw...)
	buf = append(buf, ' ')
	if len(fam.Raw) > 0 {
		buf = hex.AppendEncode(buf, fam.Raw)
	} else {
		buf = append(buf, '-')
	}
	return buf
}

// appendTextNLRIErrorReason maps a split error to a single non-whitespace
// lowercase token that never collides with a top-level text grammar keyword.
func appendTextNLRIErrorReason(buf []byte, err error) []byte {
	switch {
	case errors.Is(err, nlri.ErrPathIDTruncated):
		return append(buf, "truncated-path-id"...)
	case errors.Is(err, nlri.ErrShortRead):
		return append(buf, "truncated-prefix"...)
	case errors.Is(err, nlri.ErrInvalidPrefix):
		return append(buf, "invalid-prefix-length"...)
	case errors.Is(err, nlri.ErrInvalidAddress):
		return append(buf, "invalid-address"...)
	case errors.Is(err, nlrisplit.ErrUnsupported):
		return append(buf, "unsupported-family"...)
	}

	const fallbackReason = "split-error"
	if err == nil {
		return append(buf, fallbackReason...)
	}

	start := len(buf)
	msg := err.Error()
	pendingDash := false
	for i := range len(msg) {
		c := msg[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			if pendingDash && len(buf) > start {
				buf = append(buf, '-')
			}
			pendingDash = false
			buf = append(buf, c)
		} else if len(buf) > start {
			pendingDash = true
		}
	}
	if len(buf) == start {
		return append(buf[:start], fallbackReason...)
	}
	if textparse.IsTopLevelKeyword(string(buf[start:])) {
		return append(buf[:start], fallbackReason...)
	}
	return buf
}

// Text encoding can run concurrently for multiple process subscribers. This
// fixed maximum scratch pool owns no route and all callers MUST return a loan.
var nativeTextScratch = bufpool.New(1, message.ExtMsgLen, "bgp-native-text")

// appendTextFamilyNLRIs keeps compact plain INET output while giving every
// ADD-PATH or opaque route a separate existing section. NLRI presence comes
// from HasPathID, never from a nonzero identifier test.
func appendTextFamilyNLRIs(buf []byte, fam family.Family, entries []nlri.NLRI, withdraw bool) []byte {
	compact := len(entries) > 0
	for _, entry := range entries {
		if _, inet := entry.(*nlri.INET); !inet {
			compact = false
			break
		}
		if nlri.HasPathID(entry) {
			compact = false
			break
		}
	}
	operation := " add "
	if withdraw {
		operation = " del "
	}
	if compact {
		buf = append(buf, " nlri "...)
		buf = fam.AppendTo(buf)
		buf = append(buf, operation...)
		return appendNLRIList(buf, entries)
	}
	for _, entry := range entries {
		buf = append(buf, " nlri "...)
		buf = fam.AppendTo(buf)
		if nlri.HasPathID(entry) {
			buf = append(buf, " info "...)
			buf = strconv.AppendUint(buf, uint64(entry.PathID()), 10)
		}
		buf = append(buf, operation...)
		if inet, ok := entry.(*nlri.INET); ok {
			buf = inet.AppendString(buf)
			continue
		}
		buf = append(buf, "raw "...)
		buf = appendTextNativeNLRI(buf, entry)
	}
	return buf
}

// appendTextNativeNLRI uses the public payload-only WriteTo contract. In
// particular WireNLRI.Bytes includes ADD-PATH while WriteTo strips it, so the
// identity is never guessed by slicing an arbitrary carrier's Bytes result.
func appendTextNativeNLRI(buf []byte, entry nlri.NLRI) []byte {
	scratch := nativeTextScratch.Get()
	defer nativeTextScratch.Put(scratch)
	written := entry.WriteTo(scratch, 0)
	return hex.AppendEncode(buf, scratch[:written])
}

// appendNLRIList appends NLRIs in compact format.
// INET NLRIs use comma-separated CIDRs: prefix <a>,<b>.
// Only plain INET lists use this compact form; captured native sections use appendTextFamilyNLRIs.
// Uses AppendString/AppendKey for INET NLRIs to avoid per-NLRI string allocations.
func appendNLRIList(buf []byte, nlris []nlri.NLRI) []byte {
	if len(nlris) == 0 {
		return buf
	}

	// Check if first NLRI is INET (supports zero-alloc append methods).
	firstINET, useComma := nlris[0].(*nlri.INET)

	if useComma {
		buf = firstINET.AppendString(buf)
	} else {
		buf = append(buf, nlris[0].String()...)
	}
	for _, n := range nlris[1:] {
		if useComma {
			buf = append(buf, ',')
			if inet, ok := n.(*nlri.INET); ok {
				buf = inet.AppendKey(buf)
			} else {
				buf = append(buf, n.String()...)
			}
		} else {
			buf = append(buf, ' ')
			buf = append(buf, n.String()...)
		}
	}
	return buf
}

// appendAttributesText appends attributes from FilterResult for text output.
// Only outputs what's in result.Attributes (lazy parsing - filter controls what's parsed).
func appendAttributesText(buf []byte, result bgpfilter.FilterResult) []byte {
	for code, attr := range result.Attributes {
		buf = append(buf, ' ')
		buf = appendAttributeText(buf, code, attr)
	}
	return buf
}

// appendAttributeText appends a single attribute for text output.
//
// Every AS number here is asplain, and the bgp/as-notation leaf does NOT reach
// this function. This is the text form of the plugin process protocol
// (docs/architecture/api/process-protocol.md), which a plugin parses. Its
// spelling of an AS number is a contract rather than a preference.
// Attributes with short forms use named keys; the remaining named and unknown
// codes use "attr-N" with a hex value.
// Short forms: next (next-hop), path (as-path), pref (local-preference),
// s-com (community), l-com (large-community), x-com (extended-community).
func appendAttributeText(buf []byte, code attribute.AttributeCode, attr attribute.Attribute) []byte {
	attr = attribute.Unwrap(attr)
	switch code {
	case attribute.AttrOrigin:
		switch o := attr.(type) {
		case *attribute.Origin:
			buf = append(buf, textparse.KWOrigin...)
			buf = append(buf, ' ')
			buf = appendLower(buf, o.String())
		case attribute.Origin:
			buf = append(buf, textparse.KWOrigin...)
			buf = append(buf, ' ')
			buf = appendLower(buf, o.String())
		}
		return buf
	case attribute.AttrASPath:
		if ap, ok := attr.(*attribute.ASPath); ok {
			buf = append(buf, textparse.ShortPath...)
			buf = append(buf, ' ')
			first := true
			for _, seg := range ap.Segments {
				for _, asn := range seg.ASNs {
					if !first {
						buf = append(buf, ',')
					}
					buf = strconv.AppendUint(buf, uint64(asn), 10)
					first = false
				}
			}
		}
		return buf
	case attribute.AttrNextHop:
		if nh, ok := attr.(*attribute.NextHop); ok {
			buf = append(buf, textparse.ShortNext...)
			buf = append(buf, ' ')
			buf = nh.Addr.AppendTo(buf)
		}
		return buf
	case attribute.AttrMED:
		switch m := attr.(type) {
		case *attribute.MED:
			buf = append(buf, textparse.KWMED...)
			buf = append(buf, ' ')
			buf = strconv.AppendUint(buf, uint64(uint32(*m)), 10)
		case attribute.MED:
			buf = append(buf, textparse.KWMED...)
			buf = append(buf, ' ')
			buf = strconv.AppendUint(buf, uint64(uint32(m)), 10)
		}
		return buf
	case attribute.AttrLocalPref:
		switch lp := attr.(type) {
		case *attribute.LocalPref:
			buf = append(buf, textparse.ShortPref...)
			buf = append(buf, ' ')
			buf = strconv.AppendUint(buf, uint64(uint32(*lp)), 10)
		case attribute.LocalPref:
			buf = append(buf, textparse.ShortPref...)
			buf = append(buf, ' ')
			buf = strconv.AppendUint(buf, uint64(uint32(lp)), 10)
		}
		return buf
	// The three community parsers return VALUE types (ParseCommunities,
	// ParseLargeCommunities and ParseExtendedCommunities in
	// internal/core/bgp/attribute/community.go), so these assertions ask for
	// the value. A pointer assertion matches nothing the receive path produces
	// and drops the attribute into the "attr-N hex" fallback below.
	case attribute.AttrCommunity:
		if c, ok := attr.(attribute.Communities); ok {
			buf = append(buf, textparse.ShortSCom...)
			buf = append(buf, ' ')
			for i, comm := range c {
				if i > 0 {
					buf = append(buf, ',')
				}
				buf = append(buf, comm.String()...)
			}
		}
		return buf
	case attribute.AttrLargeCommunity:
		if lc, ok := attr.(attribute.LargeCommunities); ok {
			buf = append(buf, textparse.ShortLCom...)
			buf = append(buf, ' ')
			for i, comm := range lc {
				if i > 0 {
					buf = append(buf, ',')
				}
				buf = append(buf, comm.String()...)
			}
		}
		return buf
	case attribute.AttrExtCommunity:
		if ec, ok := attr.(attribute.ExtendedCommunities); ok {
			buf = append(buf, textparse.ShortXCom...)
			buf = append(buf, ' ')
			for i, comm := range ec {
				if i > 0 {
					buf = append(buf, ',')
				}
				buf = hex.AppendEncode(buf, comm[:])
			}
		}
		return buf
	case attribute.AttrAtomicAggregate, attribute.AttrAggregator, attribute.AttrOriginatorID,
		attribute.AttrClusterList, attribute.AttrMPReachNLRI, attribute.AttrMPUnreachNLRI,
		attribute.AttrAS4Path, attribute.AttrAS4Aggregator, attribute.AttrTunnelEncap,
		attribute.AttrIPv6ExtCommunity, attribute.AttrAIGP, attribute.AttrPrefixSID,
		attribute.AttrTombstone, attribute.AttrTrafficEngineering, attribute.AttrSet:
		// These named attributes use the generic representation below.
	default:
		// Attribute codes are an open wire set; retain unknown attributes below.
	}
	// Generic attribute representation: "attr-N hex".
	// attr.Len() bounds hex output to RFC 4271 extended max (65535 bytes of
	// attribute value, 131070 hex chars). Stack scratch sized for the common
	// case; pathological inputs spill via append growth.
	var scratch [512]byte
	raw := scratch[:0]
	if n := attr.Len(); n > cap(raw) {
		raw = make([]byte, n)
	} else {
		raw = scratch[:n]
	}
	attr.WriteTo(raw, 0)
	buf = append(buf, "attr-"...)
	buf = strconv.AppendUint(buf, uint64(code), 10)
	buf = append(buf, ' ')
	buf = hex.AppendEncode(buf, raw)
	return buf
}

// appendStateChangeText appends a peer state change text line to buf,
// terminated by '\n'.
// Format: peer <ip> remote as <asn> state <state> [reason <reason>] [initial-replay <receipt>]
// [session-generation <n>].
func appendStateChangeText(buf []byte, peer *plugin.PeerInfo, state rpc.SessionState, reason string) []byte {
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, " state "...)
	buf = state.AppendTo(buf)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	if reason != "" {
		buf = append(buf, " reason "...)
		buf = append(buf, reason...)
	}
	buf = appendCloseNotificationText(buf, peer.CloseNotification)
	if peer.InitialReplay != 0 {
		buf = append(buf, " initial-replay "...)
		buf = strconv.AppendUint(buf, peer.InitialReplay, 10)
	}
	if peer.DestinationSession != 0 {
		buf = append(buf, " destination-session "...)
		buf = strconv.AppendUint(buf, peer.DestinationSession, 10)
	}
	if peer.SelectedDestination {
		buf = append(buf, " selected-destination true"...)
	}
	if peer.OrdinaryReplayOwned {
		buf = append(buf, " ordinary-replay-owned true"...)
	}
	if peer.RIBFromDisable {
		buf = append(buf, " rib-from-disable true"...)
	}
	if peer.RIBToDisable {
		buf = append(buf, " rib-to-disable true"...)
	}
	if peer.SessionGeneration != 0 {
		buf = append(buf, " session-generation "...)
		buf = strconv.AppendUint(buf, peer.SessionGeneration, 10)
	}
	if peer.UpdateSendDenied {
		buf = append(buf, " update-send-denied true"...)
	}
	if peer.RSClient {
		buf = append(buf, " rs-client true"...)
	}
	if peer.IsIBGP {
		buf = append(buf, " is-ibgp true"...)
	}
	if peer.RouteReflectorClient {
		buf = append(buf, " rr-client true"...)
	}
	buf = append(buf, '\n')
	return buf
}

// appendLower appends s to buf lowercased (ASCII only).
// Origin names are RFC-defined tokens (IGP/EGP/INCOMPLETE) -- strings.ToLower
// would allocate; this stays on the stack.
func appendLower(buf []byte, s string) []byte {
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf = append(buf, c)
	}
	return buf
}
