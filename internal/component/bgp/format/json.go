// Design: docs/architecture/api/json-format.md — message formatting

package format

import (
	"encoding/hex"
	"encoding/json"
	"strconv"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ze-bgp JSON member names. These are the keys an external consumer parses, so
// a change here changes the published format.
//
// jsonKeyState is the member that carries "up", "down" or "connected". It is
// not msgTypeState, which is the VALUE of jsonKeyType that marks an event as a
// state change. The two spell one word for two positions in the object.
const (
	jsonKeyMessage = "message"
	jsonKeyType    = "type"
	jsonKeyPeer    = "peer"
	jsonKeyState   = "state"

	msgTypeState = "state"
)

// JSONEncoder produces ze-bgp JSON output.
// Format follows docs/architecture/api/ipc_protocol.md v2.0.
//
// ze-bgp JSON wraps all events:
//
//	{"type":"bgp","bgp":{"message":{"type":"update"},"peer":{...},"attr":{...},"nlri":{...}}}
//	{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{...},"state":"up"}}
//
// The "type" field at top level indicates the payload key (always "bgp").
// Event type is in bgp.message.type, peer is at bgp level, event data at bgp level.
type JSONEncoder struct{}

// NewJSONEncoder creates a new JSON encoder.
// The version parameter is retained for API compatibility but no longer used.
func NewJSONEncoder(_ string) *JSONEncoder {
	return &JSONEncoder{}
}

// peerMap builds the "peer" JSON object from PeerInfo.
// Both local and remote are always present with an address. Each carries its
// as, except remote while a dynamic peer's AS is not yet negotiated.
func peerMap(peer *plugin.PeerInfo) map[string]any {
	localAddr := ""
	if peer.LocalAddress.IsValid() {
		localAddr = peer.LocalAddrStr()
	}
	remote := map[string]any{"address": peer.AddrStr()}
	// Absent, not 0, while a dynamic peer's AS is not yet negotiated
	// (rpc.RemoteAS), as appendPeerJSON writes it.
	if asn, known := peer.PeerAS.ASN(); known {
		remote["as"] = asn
	}
	m := map[string]any{
		"name":   peer.Name,
		"local":  map[string]any{"address": localAddr, "as": peer.LocalAS},
		"remote": remote,
	}
	// The same two identifiers appendPeerJSON writes, for the same reasons: this
	// speaker's at the top, the peer's in the remote block. Until 2026-10-22 this
	// map carried neither, so an OPEN, NOTIFICATION, KEEPALIVE or ROUTE-REFRESH
	// event named no router-id while an UPDATE of the same session did, and the
	// ExaBGP bridge wrote a line without the `router-id` ExaBGP writes on every
	// one (TestOldResponses50).
	if peer.RouterID != 0 {
		m["router-id"] = string(appendRouterID(nil, peer.RouterID))
	}
	if peer.RemoteRouterID != 0 {
		remote["router-id"] = string(appendRouterID(nil, peer.RemoteRouterID))
	}
	if peer.GroupName != "" {
		m["group"] = peer.GroupName
	}
	return m
}

// message creates the BGP payload for an event.
// Returns the outer bgp payload and inner event payload.
// ze-bgp JSON Format: {"message":{"type":"<msgType>"},"peer":{...},"<msgType>":{...}}.
// Type is in message object, peer is at bgp level, event-specific data in inner map.
func (e *JSONEncoder) message(peer *plugin.PeerInfo, msgType string) (outer, inner map[string]any) {
	inner = make(map[string]any)
	outer = map[string]any{
		jsonKeyMessage: map[string]any{
			jsonKeyType: msgType,
		},
		jsonKeyPeer: peerMap(peer),
		msgType:     inner,
	}
	if peer.NetworkInstance != "" && peer.NetworkInstance != defaultNetworkInstance {
		outer["network-instance"] = peer.NetworkInstance
	}
	if peer.PeerOwner != 0 {
		outer["peer-owner"] = peer.PeerOwner
	}
	if peer.ConnectionID != 0 {
		outer["connection-id"] = strconv.FormatUint(peer.ConnectionID, 10)
	}
	return outer, inner
}

// setMessageID sets the id field in the message metadata if msgID > 0.
// Creates the "message" object if it doesn't exist.
func setMessageID(payload map[string]any, msgID uint64) {
	if msgID > 0 {
		msg := getOrCreateMessage(payload)
		msg["id"] = msgID
	}
}

// setMessageDirection sets the direction field in the message metadata.
// Creates the "message" object if it doesn't exist.
// Accepts typed rpc.MessageDirection; calls .String() once for the map value.
func setMessageDirection(payload map[string]any, direction rpc.MessageDirection) {
	if direction != rpc.DirectionUnspecified {
		msg := getOrCreateMessage(payload)
		msg["direction"] = direction.String()
	}
}

// getOrCreateMessage returns the "message" object from the payload,
// creating it if it doesn't exist.
func getOrCreateMessage(payload map[string]any) map[string]any {
	if existing, ok := payload[jsonKeyMessage].(map[string]any); ok {
		return existing
	}
	msg := make(map[string]any)
	payload[jsonKeyMessage] = msg
	return msg
}

// StateUp returns JSON for a peer state "up" event.
// ze-bgp JSON: {"message":{"type":"state"},"peer":{...},"state":"up"}.
func (e *JSONEncoder) StateUp(peer *plugin.PeerInfo) string {
	payload := map[string]any{
		jsonKeyMessage: map[string]any{
			jsonKeyType: msgTypeState,
		},
		jsonKeyPeer:  peerMap(peer),
		jsonKeyState: "up",
	}
	if peer.NetworkInstance != "" && peer.NetworkInstance != defaultNetworkInstance {
		payload["network-instance"] = peer.NetworkInstance
	}
	return e.marshal(payload)
}

// StateDown returns JSON for a peer state "down" event.
// ze-bgp JSON: {"message":{"type":"state"},"peer":{...},"state":"down","reason":"..."}.
func (e *JSONEncoder) StateDown(peer *plugin.PeerInfo, reason string) string {
	payload := map[string]any{
		jsonKeyMessage: map[string]any{
			jsonKeyType: msgTypeState,
		},
		jsonKeyPeer:  peerMap(peer),
		jsonKeyState: "down",
		"reason":     reason,
	}
	if peer.NetworkInstance != "" && peer.NetworkInstance != defaultNetworkInstance {
		payload["network-instance"] = peer.NetworkInstance
	}
	return e.marshal(payload)
}

// EOR returns JSON for an End-of-RIB marker.
// EOR is an empty UPDATE message for a specific family.
func (e *JSONEncoder) EOR(peer *plugin.PeerInfo, family string) string {
	outer, inner := e.message(peer, "update")
	inner["eor"] = map[string]any{
		"afi":  family,
		"safi": bgptypes.SAFINameUnicast,
	}
	return e.marshal(outer)
}

// Notification returns JSON for a NOTIFICATION message.
// Fields in inner payload: code, subcode, data, code-name, subcode-name.
func (e *JSONEncoder) Notification(peer *plugin.PeerInfo, notify DecodedNotification, direction rpc.MessageDirection, msgID uint64) string {
	return e.marshal(e.notificationPayload(peer, notify, direction, msgID))
}

// notificationPayload is the payload Notification marshals, which Message extends for a `full`
// subscriber.
func (e *JSONEncoder) notificationPayload(peer *plugin.PeerInfo, notify DecodedNotification, direction rpc.MessageDirection, msgID uint64) map[string]any {
	outer, inner := e.message(peer, "notification")
	setMessageDirection(outer, direction)
	setMessageID(outer, msgID)

	// Always include code, subcode, data fields
	inner["code"] = notify.ErrorCode
	inner["subcode"] = notify.ErrorSubcode

	inner["data"] = string(hex.AppendEncode(nil, notify.Data))

	// Human-readable names (hyphenated per cli.md)
	if notify.ErrorCodeName != "" {
		inner["code-name"] = notify.ErrorCodeName
	}
	if notify.ErrorSubcodeName != "" {
		inner["subcode-name"] = notify.ErrorSubcodeName
	}

	return outer
}

// Open returns JSON for an OPEN message.
// Fields in inner payload: asn, router-id, timer { hold-time }, capabilities.
func (e *JSONEncoder) Open(peer *plugin.PeerInfo, open DecodedOpen, direction rpc.MessageDirection, msgID uint64) string {
	return e.marshal(e.openPayload(peer, open, direction, msgID))
}

// openPayload is the payload Open marshals, which Message extends for a `full`
// subscriber.
func (e *JSONEncoder) openPayload(peer *plugin.PeerInfo, open DecodedOpen, direction rpc.MessageDirection, msgID uint64) map[string]any {
	outer, inner := e.message(peer, "open")
	setMessageDirection(outer, direction)
	setMessageID(outer, msgID)

	// Convert capabilities to structured JSON format
	caps := make([]map[string]any, 0, len(open.Capabilities))
	for _, cap := range open.Capabilities {
		capObj := map[string]any{
			"code": cap.Code,
			"name": cap.Name,
		}
		if cap.Value != "" {
			capObj["value"] = cap.Value
		}
		caps = append(caps, capObj)
	}

	// Fields in inner payload (hyphenated per cli.md)
	inner["asn"] = open.ASN
	inner["router-id"] = open.RouterID
	inner["timer"] = map[string]any{"hold-time": open.HoldTime}
	inner["capabilities"] = caps

	return outer
}

// Keepalive returns JSON for a KEEPALIVE message.
func (e *JSONEncoder) Keepalive(peer *plugin.PeerInfo, direction rpc.MessageDirection, msgID uint64) string {
	return e.marshal(e.keepalivePayload(peer, direction, msgID))
}

// keepalivePayload is the payload Keepalive marshals, which Message extends for a `full`
// subscriber.
func (e *JSONEncoder) keepalivePayload(peer *plugin.PeerInfo, direction rpc.MessageDirection, msgID uint64) map[string]any {
	outer, _ := e.message(peer, "keepalive")
	setMessageDirection(outer, direction)
	setMessageID(outer, msgID)
	return outer
}

// RouteRefresh returns JSON for a ROUTE-REFRESH message.
// RFC 7313: Type is "refresh" (subtype 0), "borr" (subtype 1), or "eorr" (subtype 2).
func (e *JSONEncoder) RouteRefresh(peer *plugin.PeerInfo, decoded DecodedRouteRefresh, direction rpc.MessageDirection, msgID uint64) string {
	return e.marshal(e.routeRefreshPayload(peer, decoded, direction, msgID))
}

// routeRefreshPayload is the payload RouteRefresh marshals, which Message extends for a `full`
// subscriber.
func (e *JSONEncoder) routeRefreshPayload(peer *plugin.PeerInfo, decoded DecodedRouteRefresh, direction rpc.MessageDirection, msgID uint64) map[string]any {
	// Use subtype name as event type for proper dispatch
	outer, inner := e.message(peer, decoded.SubtypeName)
	setMessageDirection(outer, direction)
	setMessageID(outer, msgID)

	// AFI / SAFI emitted as their registered names via the typed String()
	// methods (fallback to "afi-N" / "safi-N" for unregistered values).
	inner["afi"] = decoded.Family.AFI.String()
	inner["safi"] = decoded.Family.SAFI.String()
	if peer.DestinationSession != 0 {
		outer["destination-session"] = strconv.FormatUint(peer.DestinationSession, 10)
	}
	if peer.SelectedDestination {
		outer["selected-destination"] = true
	}
	if peer.RIBFromDisable {
		outer["rib-from-disable"] = true
	}
	return outer
}

// Negotiated returns JSON for negotiated capabilities after OPEN exchange.
// Fields in inner payload: timer { hold-time }, asn4, families, add-path.
func (e *JSONEncoder) Negotiated(peer *plugin.PeerInfo, neg DecodedNegotiated) string {
	outer, inner := e.message(peer, "negotiated")

	// Fields in inner payload (hyphenated per cli.md)
	inner["timer"] = map[string]any{"hold-time": neg.HoldTime}
	inner["asn4"] = neg.ASN4
	inner["families"] = neg.Families
	// The send limit, the route refresh kind and the extended next hops were
	// decoded and never written until 2026-10-22, so the ExaBGP bridge could
	// not state them in the `negotiated` block ExaBGP writes on every UPDATE
	// line (src/exabgp/reactor/api/response/json.py, _negotiated).
	inner["message-size"] = neg.MessageSize
	inner["route-refresh"] = neg.RouteRefresh
	if len(neg.ExtendedNextHop) > 0 {
		inner["extended-next-hop"] = neg.ExtendedNextHop
	}

	// ADD-PATH: separate send/receive lists
	if len(neg.AddPathSend) > 0 || len(neg.AddPathReceive) > 0 {
		addPath := map[string]any{}
		if len(neg.AddPathSend) > 0 {
			addPath["send"] = neg.AddPathSend
		}
		if len(neg.AddPathReceive) > 0 {
			addPath["receive"] = neg.AddPathReceive
		}
		inner["add-path"] = addPath
	}

	// PATHS-LIMIT: direction-aware family->limit maps
	if len(neg.PathsLimitSend) > 0 || len(neg.PathsLimitRecv) > 0 {
		pathsLimit := map[string]any{}
		if len(neg.PathsLimitSend) > 0 {
			pathsLimit["send"] = neg.PathsLimitSend
		}
		if len(neg.PathsLimitRecv) > 0 {
			pathsLimit["receive"] = neg.PathsLimitRecv
		}
		inner["paths-limit"] = pathsLimit
	}

	if neg.GracefulRestart != nil {
		inner["graceful-restart"] = map[string]any{
			"restart-state": neg.GracefulRestart.RestartState,
			"restart-time":  neg.GracefulRestart.RestartTime,
		}
	}

	if neg.FQDN != nil {
		fqdn := map[string]any{}
		if neg.FQDN.Hostname != "" {
			fqdn["hostname"] = neg.FQDN.Hostname
		}
		if neg.FQDN.DomainName != "" {
			fqdn["domain"] = neg.FQDN.DomainName
		}
		if len(fqdn) > 0 {
			inner["fqdn"] = fqdn
		}
	}

	return e.marshal(outer)
}

// marshal wraps the payload in ze-bgp JSON format and converts to JSON string.
// Output: {"type":"bgp","bgp":{...payload...}}.
func (e *JSONEncoder) marshal(payload map[string]any) string {
	outer := map[string]any{
		jsonKeyType: "bgp",
		"bgp":       payload,
	}
	data, err := json.Marshal(outer)
	if err != nil {
		// Should never happen with our controlled input
		return `{"type":"bgp","bgp":{"error":"json marshal failed"}}`
	}
	return string(data)
}
