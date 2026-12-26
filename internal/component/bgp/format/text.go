// Design: docs/architecture/api/json-format.md — non-UPDATE message formatting
// Related: text_update.go — UPDATE-path formatters that reuse peer/JSON helpers
// Related: text_human.go — appendStateChangeText (text StateChange)
// Related: text_json.go — appendStateChangeJSON (JSON StateChange)
// Related: ../textparse/keywords.go — shared keyword constants and alias resolution
//
// Non-UPDATE message text serialization. All formatters append into a
// caller-provided []byte. No fmt.Sprintf, no strings.Builder, no
// strings.Join, no strings.Replacer; see `.claude/rules/buffer-first.md`.

package format

import (
	"encoding/hex"
	"strconv"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// IsJSONSafe reports whether s contains no bytes that require JSON escaping
// (no backslash, no double quote, no control chars < 0x20). Call once at a
// config boundary (peer creation, group creation) so the hot-path formatter
// can use appendJSONSafeString without per-byte dispatch.
func IsJSONSafe(s string) bool {
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == '"' || s[i] == '\\' {
			return false
		}
	}
	return true
}

// appendJSONSafeString appends s to buf without JSON escaping. The caller
// must guarantee that s contains no bytes requiring escaping (validated via
// IsJSONSafe at a prior boundary, or from a bounded enum like direction).
// Produces corrupt JSON if the precondition is violated.
func appendJSONSafeString(buf []byte, s string) []byte {
	return append(buf, s...)
}

func appendRouterID(buf []byte, rid uint32) []byte {
	buf = strconv.AppendUint(buf, uint64(rid>>24&0xFF), 10)
	buf = append(buf, '.')
	buf = strconv.AppendUint(buf, uint64(rid>>16&0xFF), 10)
	buf = append(buf, '.')
	buf = strconv.AppendUint(buf, uint64(rid>>8&0xFF), 10)
	buf = append(buf, '.')
	buf = strconv.AppendUint(buf, uint64(rid&0xFF), 10)
	return buf
}

// appendJSONString appends s to buf wrapped in JSON string escaping rules.
// Escapes: \ " and control characters (0x00-0x1F). Byte-identical output
// to the legacy JSON-escape path (writeJSONEscapedString + jsonSafeReplacer
// test corpus (empty, ASCII, control chars, embedded quotes/backslashes,
// multi-byte UTF-8 sequences).
func appendJSONString(buf []byte, s string) []byte {
	const hexDigits = "0123456789abcdef"
	for i := range len(s) {
		c := s[i]
		switch c {
		case '\\':
			buf = append(buf, '\\', '\\')
			continue
		case '"':
			buf = append(buf, '\\', '"')
			continue
		case '\n':
			buf = append(buf, '\\', 'n')
			continue
		case '\r':
			buf = append(buf, '\\', 'r')
			continue
		case '\t':
			buf = append(buf, '\\', 't')
			continue
		}
		if c < 0x20 {
			buf = append(buf, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0x0F])
			continue
		}
		buf = append(buf, c)
	}
	return buf
}

// AppendJSONQuoted appends s to buf as one JSON string, quotes included, with
// the escaping appendJSONString applies. The policy view writes a session
// fact (a peer or group name) into the filter-update fields object with it.
func AppendJSONQuoted(buf []byte, s string) []byte {
	buf = append(buf, '"')
	buf = appendJSONString(buf, s)
	return append(buf, '"')
}

// appendReplacingByte appends s to buf replacing every occurrence of `from`
// with `to`. Intended for token-sanitizing user-visible strings (e.g.,
// NOTIFICATION error names "Administrative Shutdown" → "Administrative-Shutdown").
// Byte-identical to strings.ReplaceAll(s, string(from), string(to)) for
// ASCII inputs.
func appendReplacingByte(buf []byte, s string, from, to byte) []byte {
	for i := range len(s) {
		c := s[i]
		if c == from {
			buf = append(buf, to)
		} else {
			buf = append(buf, c)
		}
	}
	return buf
}

const defaultNetworkInstance = "default"

// appendNetworkInstanceText appends ` network-instance <vrf>` after the fixed
// text header for non-default instances. Default instances append nothing.
func appendNetworkInstanceText(buf []byte, networkInstance string) []byte {
	if networkInstance == "" {
		return buf
	}
	if networkInstance == defaultNetworkInstance {
		return buf
	}
	buf = append(buf, " network-instance "...)
	return append(buf, networkInstance...)
}

// appendPeerJSON appends the peer JSON object (no leading comma) to buf.
// Key order is alphabetical (matching json.Marshal output from peerMap).
// Both local and remote blocks are always present with an address. Each carries
// its as, except remote while a dynamic peer's AS is not yet negotiated.
func appendPeerJSON(buf []byte, peer *plugin.PeerInfo) []byte {
	buf = append(buf, `"peer":{`...)
	if peer.GroupName != "" {
		buf = append(buf, `"group":"`...)
		buf = appendJSONSafeString(buf, peer.GroupName)
		buf = append(buf, `",`...)
	}
	buf = append(buf, `"local":{"address":"`...)
	if peer.LocalAddress.IsValid() {
		buf = peer.LocalAddress.AppendTo(buf)
	}
	buf = append(buf, `","as":`...)
	buf = strconv.AppendUint(buf, uint64(peer.LocalAS), 10)
	buf = append(buf, '}')
	buf = append(buf, `,"name":"`...)
	buf = appendJSONSafeString(buf, peer.Name)
	buf = append(buf, '"')
	// The top-level router-id is THIS speaker's identifier for the session.
	// The peer's own goes in the remote block below, beside the peer's address
	// and AS, so the two are never read for each other.
	if peer.RouterID != 0 {
		buf = append(buf, `,"router-id":"`...)
		buf = appendRouterID(buf, peer.RouterID)
		buf = append(buf, '"')
	}
	buf = append(buf, `,"remote":{"address":"`...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, '"')
	// A dynamic peer's AS is not known before its OPEN is negotiated, and
	// the member is then absent rather than 0 (rpc.RemoteAS).
	if asn, known := peer.PeerAS.ASN(); known {
		buf = append(buf, `,"as":`...)
		buf = strconv.AppendUint(buf, uint64(asn), 10)
	}
	// RFC 4271 Section 9.1.2.2 step f) compares the PEER's BGP Identifier, and
	// this key is the only way it crosses to a plugin that reads JSON events
	// (bgp.PeerRemoteInfo.RouterID, rib.updatePeerMetadata). Omitted before the
	// peer's OPEN is read, which RFC 6286 Section 2.2 makes unambiguous: a real
	// identifier is never zero, so absence never hides one.
	if peer.RemoteRouterID != 0 {
		buf = append(buf, `,"router-id":"`...)
		buf = appendRouterID(buf, peer.RemoteRouterID)
		buf = append(buf, '"')
	}
	buf = append(buf, `}}`...)
	if peer.NetworkInstance != "" && peer.NetworkInstance != defaultNetworkInstance {
		buf = append(buf, `,"network-instance":"`...)
		buf = appendJSONString(buf, peer.NetworkInstance)
		buf = append(buf, '"')
	}
	if peer.PeerOwner != 0 {
		buf = append(buf, `,"peer-owner":`...)
		buf = strconv.AppendUint(buf, peer.PeerOwner, 10)
	}
	if peer.ConnectionID != 0 {
		buf = append(buf, `,"connection-id":"`...)
		buf = strconv.AppendUint(buf, peer.ConnectionID, 10)
		buf = append(buf, '"')
	}
	return buf
}

// AppendOpen appends an OPEN message text line to buf, terminated by '\n'.
// Format: peer <ip> remote as <asn> <direction> open <msg-id> asn <open-asn> router-id <id> hold-time <t> [cap <code> <name> <value>]* .
//
// `remote as` is the peer's AS, as in every other text event, and `unknown`
// before a dynamic peer's AS is negotiated. `asn` is the OPEN's own My
// Autonomous System: the sender's, so Ze's own AS on a sent OPEN.
func AppendOpen(buf []byte, peer *plugin.PeerInfo, open DecodedOpen, direction rpc.MessageDirection, msgID uint64) []byte {
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = direction.AppendTo(buf)
	buf = append(buf, " open "...)
	buf = strconv.AppendUint(buf, msgID, 10)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	buf = append(buf, " asn "...)
	buf = strconv.AppendUint(buf, uint64(open.ASN), 10)
	buf = append(buf, " router-id "...)
	buf = append(buf, open.RouterID...)
	buf = append(buf, " hold-time "...)
	buf = strconv.AppendUint(buf, uint64(open.HoldTime), 10)
	for _, cap := range open.Capabilities {
		buf = append(buf, " cap "...)
		buf = strconv.AppendUint(buf, uint64(cap.Code), 10)
		buf = append(buf, ' ')
		buf = append(buf, cap.Name...)
		if cap.Value != "" {
			buf = append(buf, ' ')
			buf = append(buf, cap.Value...)
		}
	}
	buf = append(buf, '\n')
	return buf
}

// AppendNotification appends a NOTIFICATION message text line to buf, terminated by '\n'.
// Format: peer <ip> remote as <asn> <direction> notification <msg-id> code <n> subcode <n> code-name <name> subcode-name <name> data <hex> .
// Names are hyphenated for single-word parsing (e.g., "Administrative-Shutdown").
func AppendNotification(buf []byte, peer *plugin.PeerInfo, notify DecodedNotification, direction rpc.MessageDirection, msgID uint64) []byte {
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = direction.AppendTo(buf)
	buf = append(buf, " notification "...)
	buf = strconv.AppendUint(buf, msgID, 10)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	buf = append(buf, " code "...)
	buf = strconv.AppendUint(buf, uint64(notify.ErrorCode), 10)
	buf = append(buf, " subcode "...)
	buf = strconv.AppendUint(buf, uint64(notify.ErrorSubcode), 10)
	buf = append(buf, " code-name "...)
	buf = appendReplacingByte(buf, notify.ErrorCodeName, ' ', '-')
	buf = append(buf, " subcode-name "...)
	buf = appendReplacingByte(buf, notify.ErrorSubcodeName, ' ', '-')
	buf = append(buf, " data "...)
	if len(notify.Data) > 0 {
		buf = hex.AppendEncode(buf, notify.Data)
	}
	buf = append(buf, '\n')
	return buf
}

// AppendKeepalive appends a KEEPALIVE message text line to buf, terminated by '\n'.
// Format: peer <ip> remote as <asn> <direction> keepalive <msg-id> .
func AppendKeepalive(buf []byte, peer *plugin.PeerInfo, direction rpc.MessageDirection, msgID uint64) []byte {
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = direction.AppendTo(buf)
	buf = append(buf, " keepalive "...)
	buf = strconv.AppendUint(buf, msgID, 10)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	buf = append(buf, '\n')
	return buf
}

// AppendRouteRefresh appends a ROUTE-REFRESH message text line to buf, terminated by '\n'.
// RFC 7313: type token is "refresh" (subtype 0), "borr" (subtype 1), or "eorr" (subtype 2).
// Format: peer <ip> remote as <asn> <direction> <type> <msg-id> family <family> .
func AppendRouteRefresh(buf []byte, peer *plugin.PeerInfo, decoded DecodedRouteRefresh, direction rpc.MessageDirection, msgID uint64) []byte {
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = direction.AppendTo(buf)
	buf = append(buf, ' ')
	buf = append(buf, decoded.SubtypeName...)
	buf = append(buf, ' ')
	buf = strconv.AppendUint(buf, msgID, 10)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	if peer.DestinationSession != 0 {
		buf = append(buf, " destination-session "...)
		buf = strconv.AppendUint(buf, peer.DestinationSession, 10)
	}
	if peer.SelectedDestination {
		buf = append(buf, " selected-destination true"...)
	}
	if peer.RIBFromDisable {
		buf = append(buf, " rib-from-disable true"...)
	}
	buf = append(buf, " family "...)
	buf = decoded.Family.AppendTo(buf)
	buf = append(buf, '\n')
	return buf
}

// AppendStateChange appends a peer state change event to buf.
// State events are separate from BGP protocol messages.
// State is SessionStateUp or SessionStateDown.
// reason is the close reason (empty for "up"): "tcp-failure", "notification", etc.
//
// unheldRoles names the exclusive roles no process taking delivery of this event
// holds (pluginserver.Server.UnheldRoles). It reaches a JSON consumer, which is
// every plugin the SDK parses events for. Text consumers parse their own lines:
// they receive the captured initial-replay receipt but not unheldRoles, so they
// cannot act on an exclusive-role retraction through this form.
func AppendStateChange(buf []byte, peer *plugin.PeerInfo, state rpc.SessionState, reason string, unheldRoles []string, encoding string) []byte {
	if encoding == plugin.EncodingJSON {
		return appendStateChangeJSON(buf, peer, state, reason, unheldRoles)
	}
	return appendStateChangeText(buf, peer, state, reason)
}

// AppendEOR appends an End-of-RIB marker event to buf.
// RFC 4724 Section 2: EOR signals that initial routing information exchange is complete.
// family is the address family (e.g., "ipv4/unicast", "ipv6/unicast").
func AppendEOR(buf []byte, peer *plugin.PeerInfo, family, encoding string) []byte {
	if encoding == plugin.EncodingJSON {
		buf = append(buf, `{"type":"bgp","bgp":{"message":{"type":"eor"},`...)
		buf = appendPeerJSON(buf, peer)
		buf = append(buf, `,"eor":{"family":"`...)
		buf = append(buf, family...)
		buf = append(buf, `"}}}`...)
		buf = append(buf, '\n')
		return buf
	}
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, " eor "...)
	buf = append(buf, family...)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	buf = append(buf, '\n')
	return buf
}

// AppendCongestion appends a forward-path congestion event to buf.
// eventType is "congested" or "resumed".
func AppendCongestion(buf []byte, peer *plugin.PeerInfo, eventType, encoding string) []byte {
	if encoding == plugin.EncodingJSON {
		buf = append(buf, `{"type":"bgp","bgp":{"message":{"type":"`...)
		buf = append(buf, eventType...)
		buf = append(buf, `"},`...)
		buf = appendPeerJSON(buf, peer)
		buf = append(buf, `}}`...)
		buf = append(buf, '\n')
		return buf
	}
	buf = append(buf, "peer "...)
	buf = peer.Address.AppendTo(buf)
	buf = append(buf, " remote as "...)
	buf = appendRemoteASText(buf, peer.PeerAS)
	buf = append(buf, ' ')
	buf = append(buf, eventType...)
	buf = appendNetworkInstanceText(buf, peer.NetworkInstance)
	buf = appendPeerOwnerText(buf, peer.PeerOwner)
	buf = appendConnectionIDText(buf, peer.ConnectionID)
	buf = append(buf, '\n')
	return buf
}
