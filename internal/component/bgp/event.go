// Design: docs/architecture/plugin/rib-storage-design.md — BGP event parsing
// RFC: standards/rfc/short/rfc4271.md — Section 4.2, the BGP Identifier carried as remote.router-id
// RFC: standards/rfc/short/rfc6286.md — Section 2.2, a BGP Identifier is never zero
// Related: route.go — Route struct used by event consumers
// Related: format.go — route command formatting
// Related: nlri.go — NLRI value parsing
package bgp

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var eventLogger = slogutil.LazyLoggerWithDesc("bgp.event", "BGP EventBus message parsing")

// KnownFields are the standard Event fields that are not family operations.
// Note: "direction" is inside message wrapper, not at root level.
var KnownFields = map[string]bool{
	"type": true, "msg-id": true, "message": true,
	"source-policy-epoch":   true,
	"source-receipt":        true,
	"peer-owner":            true,
	"selected-destination":  true,
	"ordinary-replay-owned": true,
	"rib-from-disable":      true,
	"rib-to-disable":        true,
	"update-send-denied":    true,
	"rs-client":             true,
	"is-ibgp":               true,
	"rr-client":             true,
	"destination-session":   true,
	"peer":                  true, "state": true, "origin": true, "as-path": true,
	"med": true, "local-preference": true, "communities": true,
	"large-communities": true, "extended-communities": true, "aigp": true,
	"serial": true, "command": true, "args": true, "afi": true, "safi": true,
	"raw": true, // format=full includes raw bytes
	// Pool storage raw fields (format=full).
	"raw-attributes": true, "raw-nlri": true, "raw-withdrawn": true,
	// ze-bgp JSON wrapper keys.
	"bgp": true, "rib": true,
	// ze-bgp JSON nested keys (event data nested under event type).
	"attributes": true, "nlri": true, "action": true, "attr": true,
	// ze-bgp JSON event type keys (events nested under their type name). borr
	// and eorr are the RFC 7313 route refresh markers, which bgpevents does not name.
	bgpevents.EventUpdate: true, bgpevents.EventNotification: true,
	bgpevents.EventOpen: true, bgpevents.EventKeepalive: true,
	bgpevents.EventRefresh: true, "borr": true, "eorr": true,
	bgpevents.EventNegotiated: true,
}

// ParseEvent parses a JSON event from ze.
// Handles ze-bgp JSON format, where the event kind is in message.type, the peer
// sits beside it, and the body is nested under the kind's own key:
//
//	{"type":"bgp","bgp":{"message":{"type":"update"},"peer":{...},"update":{"attr":{...},"nlri":{...}}}}
//	{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{...},"state":"up"}}
//
// A top-level "type" is accepted in place of message.type, and family
// operations (ipv4/unicast, ipv6/unicast, ...) are extracted from dynamic keys.
func ParseEvent(data []byte) (*Event, error) {
	// First check if this is ze-bgp JSON format (has "bgp" or "rib" wrapper).
	var wrapper struct {
		rpc.EventEnvelope
		Type string          `json:"type"`
		BGP  json.RawMessage `json:"bgp"`
		RIB  json.RawMessage `json:"rib"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return nil, err
	}
	var receipt bgptypes.UpdateReceipt
	enveloped := wrapper.Namespace == bgpevents.Namespace &&
		(wrapper.Event == bgpevents.EventUpdate || wrapper.Event == bgpevents.EventUpdateFiltered || wrapper.Event == bgpevents.EventUpdatePrePolicyOut)
	if enveloped {
		decoded, err := bgptypes.ParseUpdateReceipt(wrapper.Metadata)
		if err != nil {
			return nil, err
		}
		receipt = decoded
		data = wrapper.Payload
		wrapper.Type = ""
		wrapper.BGP = nil
		wrapper.RIB = nil
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return nil, fmt.Errorf("BGP UPDATE envelope JSON payload: %w", err)
		}
	}

	// If ze-bgp JSON format, parse the nested payload.
	var payloadData []byte
	// enumeration: exempt (these are the type words of the ze-bgp JSON event envelope, not plugin names)
	switch wrapper.Type {
	case "bgp":
		if len(wrapper.BGP) > 0 {
			payloadData = wrapper.BGP
		}
	case "rib":
		if len(wrapper.RIB) > 0 {
			payloadData = wrapper.RIB
		}
	}

	// Use nested payload or original data.
	if payloadData == nil {
		payloadData = data
	}

	// ze-bgp JSON: peer is at bgp level, event data nested under event type key.
	var bgpPayload struct {
		Type    string          `json:"type"`
		Peer    json.RawMessage `json:"peer"`
		Message *MessageInfo    `json:"message"`
	}
	_ = json.Unmarshal(payloadData, &bgpPayload)

	// Determine event type: use message.type for ze-bgp JSON format if top-level type is missing.
	// jsonKey stays a string for rawPayload map lookup; eventKind is the typed value.
	jsonKey := bgpPayload.Type
	if jsonKey == "" && bgpPayload.Message != nil && bgpPayload.Message.Type != rpc.EventKindUnspecified {
		jsonKey = bgpPayload.Message.Type.String()
		// For "sent", "update-filtered", and "update-pre-policy-out" types, the nested data is under "update".
		if bgpPayload.Message.Type == rpc.EventKindSent || bgpPayload.Message.Type == rpc.EventKindUpdateFiltered || bgpPayload.Message.Type == rpc.EventKindUpdatePrePolicyOut {
			jsonKey = "update"
		}
	}

	// Start with the full bgp payload to get peer.
	var event Event
	if err := json.Unmarshal(payloadData, &event); err != nil {
		return nil, err
	}

	// For non-state events, merge in the nested event data.
	if jsonKey != "" && jsonKey != "state" {
		var rawPayload map[string]json.RawMessage
		if err := json.Unmarshal(payloadData, &rawPayload); err == nil {
			// Extract raw wire bytes BEFORE narrowing payloadData.
			// The "raw" key (format=full) is at the bgp level, sibling of "update".
			// After narrowing, payloadData points inside "update" where "raw" doesn't exist.
			if rawData, ok := rawPayload["raw"]; ok {
				parseRawFields(&event, rawData)
			}
			if metaData, ok := rawPayload["route-meta"]; ok {
				parseRouteMetaUint64(&event, metaData)
			}
			if nestedData, ok := rawPayload[jsonKey]; ok && len(nestedData) > 0 {
				// Only use nested data if it's an object (starts with '{'), not a string.
				if len(nestedData) > 0 && nestedData[0] == '{' {
					// Merge nested data into event (this adds attr, nlri, message, etc.).
					_ = json.Unmarshal(nestedData, &event)
					payloadData = nestedData
				}
			}
		}
	}

	// Preserve the event type parsed from the outer envelope.
	if bgpPayload.Message != nil && (bgpPayload.Message.Type == rpc.EventKindUpdateFiltered || bgpPayload.Message.Type == rpc.EventKindUpdatePrePolicyOut) {
		event.Type = bgpPayload.Message.Type.String()
		event.TypeKind = bgpPayload.Message.Type
	} else if jsonKey != "" {
		event.Type = jsonKey
		var ek rpc.EventKind
		_ = ek.UnmarshalText([]byte(jsonKey))
		event.TypeKind = ek
	}
	if receipt.FilterStep != "" {
		event.FilterStep = receipt.FilterStep
	}
	// Preserve peer from bgp level.
	if len(bgpPayload.Peer) > 0 {
		event.Peer = bgpPayload.Peer
	}
	// Preserve message info.
	if bgpPayload.Message != nil {
		event.Message = bgpPayload.Message
	}
	if enveloped {
		kind := event.GetEventType()
		if kind != rpc.EventKindUpdate && kind != rpc.EventKindUpdateFiltered && kind != rpc.EventKindUpdatePrePolicyOut {
			if kind != rpc.EventKindSent {
				return nil, fmt.Errorf("BGP UPDATE envelope carries a non-UPDATE payload")
			}
		}
		if err := receipt.Validate(event.GetPeerAddress(), event.PeerOwner, event.GetMsgID(), event.SourcePolicyEpoch, event.SourceReceipt); err != nil {
			return nil, err
		}
	}

	// Parse raw JSON to extract family operations and ze-bgp JSON nested structures.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payloadData, &raw); err != nil {
		return &event, nil //nolint:nilerr // Return event without family ops if parsing fails
	}

	// ze-bgp JSON: path attributes nested under "attr".
	//
	// "attr" is the key every writer in this repository produces
	// (internal/component/bgp/format: appendFilterResultJSON and
	// appendParsedUpdateJSONDirect both open the update body with `"attr":{`),
	// so it is read first. "attributes" is the spelling this parser was
	// written for, and it stays accepted for a producer that emits it: no
	// writer here emits both, so the second call sets what the first left
	// alone rather than overriding it.
	if attrsData, ok := raw["attr"]; ok {
		parseAttributes(&event, attrsData)
	}
	if attrsData, ok := raw["attributes"]; ok {
		parseAttributes(&event, attrsData)
	}

	// ze-bgp JSON: NLRIs nested under "nlri" key.
	if nlriData, ok := raw["nlri"]; ok {
		parseFamilyOps(&event, nlriData)
	}

	// ze-bgp JSON: raw bytes nested under "raw" key (format=full).
	if rawData, ok := raw["raw"]; ok {
		parseRawFields(&event, rawData)
	}
	if metaData, ok := raw["route-meta"]; ok {
		parseRouteMetaUint64(&event, metaData)
	}

	// Legacy format: Look for family keys at root level (format: "afi/safi").
	parseFamilyOps(&event, payloadData)

	return &event, nil
}

// parseAttributes extracts path attributes from the "attr" JSON object (the
// key ze writes) or from an "attributes" object carrying the same fields.
func parseAttributes(event *Event, attrsData json.RawMessage) {
	var attrs struct {
		Origin              string   `json:"origin,omitempty"`
		ASPath              []uint32 `json:"as-path,omitempty"`
		MED                 *uint32  `json:"med,omitempty"`
		LocalPreference     *uint32  `json:"local-preference,omitempty"`
		Communities         []string `json:"communities,omitempty"`
		LargeCommunities    []string `json:"large-communities,omitempty"`
		ExtendedCommunities []string `json:"extended-communities,omitempty"`
		AIGP                *uint64  `json:"aigp,omitempty"`
	}
	if err := json.Unmarshal(attrsData, &attrs); err == nil {
		if attrs.Origin != "" {
			event.Origin = attrs.Origin
		}
		if len(attrs.ASPath) > 0 {
			event.ASPath = attrs.ASPath
		}
		if attrs.MED != nil {
			event.MED = attrs.MED
		}
		if attrs.LocalPreference != nil {
			event.LocalPreference = attrs.LocalPreference
		}
		if len(attrs.Communities) > 0 {
			event.Communities = attrs.Communities
		}
		if len(attrs.LargeCommunities) > 0 {
			event.LargeCommunities = attrs.LargeCommunities
		}
		if len(attrs.ExtendedCommunities) > 0 {
			event.ExtendedCommunities = attrs.ExtendedCommunities
		}
		if attrs.AIGP != nil {
			event.AIGP = attrs.AIGP
		}
	}
}

// parseRawFields extracts raw wire bytes from the "raw" JSON key (format=full).
// Per-family maps use string keys on the wire (registered "afi/safi" names) and
// are converted to family.Family keys here. Unknown families are dropped and
// aggregated into a single debug log per field -- same convention as
// gr.handleEOR and rs.parseTextUpdateFamilies, minus the per-key spam.
func parseRawFields(event *Event, rawData json.RawMessage) {
	var rawFields struct {
		Attributes string            `json:"attributes,omitempty"`
		Update     string            `json:"update,omitempty"`
		NLRI       map[string]string `json:"nlri,omitempty"`
		Withdrawn  map[string]string `json:"withdrawn,omitempty"`
		AddPath    map[string]bool   `json:"add-path,omitempty"` // RFC 7911: per-family ADD-PATH flags
		// Pointers keep presence: an absent member and a false or empty one
		// mean different things (appendPrePolicyJSON).
		PrePolicyRail       *string         `json:"pre-policy-rail"`
		PrePolicyASN4       *bool           `json:"pre-policy-asn4"`
		PrePolicyAttributes *string         `json:"pre-policy-attributes"`
		PrePolicyMPNextHop  *string         `json:"pre-policy-mp-next-hop"`
		ReplayTransition    string          `json:"replay-transition,omitempty"`
		ReplayPriorReceipt  json.RawMessage `json:"replay-prior-receipt,omitempty"`
		UndrainedAttributes string          `json:"undrained-attributes,omitempty"`
	}
	if err := json.Unmarshal(rawData, &rawFields); err == nil {
		// A sent event whose input does not decode still stores its route: the
		// entry records no input, never a guessed one, and the consumer that
		// stores it reports why (Event.PrePolicyErr).
		event.PrePolicy, event.PrePolicyErr = DecodePrePolicyFields(rawFields.PrePolicyRail, rawFields.PrePolicyASN4,
			rawFields.PrePolicyAttributes, rawFields.PrePolicyMPNextHop)
		if rawFields.ReplayTransition == bgptypes.ReplayTransitionPolicyWithdrawn ||
			rawFields.ReplayTransition == bgptypes.ReplayTransitionPolicyRestored {
			event.ReplayTransition = rawFields.ReplayTransition
			if prior, ok := parseLosslessJSONUint64(rawFields.ReplayPriorReceipt); ok {
				event.ReplayPriorReceipt = prior
			}
		}
		if rawFields.UndrainedAttributes != "" {
			event.UndrainedAttributes = rawFields.UndrainedAttributes
			if b, err := hex.DecodeString(rawFields.UndrainedAttributes); err == nil {
				event.UndrainedAttributeBytes = b
			}
		}
		if rawFields.Attributes != "" {
			event.RawAttributes = rawFields.Attributes
			if b, err := hex.DecodeString(rawFields.Attributes); err == nil {
				event.RawAttributeBytes = b
			}
		}
		if rawFields.Update != "" {
			event.RawUpdate = rawFields.Update
			if b, err := hex.DecodeString(rawFields.Update); err == nil {
				event.RawUpdateBytes = b
			}
		}
		if len(rawFields.NLRI) > 0 {
			event.RawNLRI = convertRawFamilyMap(rawFields.NLRI, "raw-nlri")
			event.RawNLRIBytes = decodeHexFamilyMap(event.RawNLRI)
		}
		if len(rawFields.Withdrawn) > 0 {
			event.RawWithdrawn = convertRawFamilyMap(rawFields.Withdrawn, "raw-withdrawn")
			event.RawWithdrawnBytes = decodeHexFamilyMap(event.RawWithdrawn)
		}
		if len(rawFields.AddPath) > 0 {
			event.AddPath = convertRawFamilyMap(rawFields.AddPath, "add-path")
		}
	}
}

// DecodePrePolicyFields answers the export input the four pre-policy members
// carry, on the sent event (raw.pre-policy-*) and on a replay request's
// metadata alike: one validation serves both readers. A nil member is an
// absent one, and no member at all is the zero input with no error. A rail and
// a width are both required: either one alone, an unknown rail, undecodable
// hex, or an MP next-hop field that disagrees with its own length octet is an
// error, and the answer is then the zero input, never a guessed one.
func DecodePrePolicyFields(rail *string, asn4 *bool, attributes, mpNextHop *string) (wireu.PrePolicyInput, error) {
	if rail == nil && asn4 == nil && attributes == nil && mpNextHop == nil {
		return wireu.PrePolicyInput{}, nil
	}
	refuse := func(why string) (wireu.PrePolicyInput, error) {
		return wireu.PrePolicyInput{}, errors.New(why)
	}
	if rail == nil {
		return refuse("pre-policy-asn4 or another pre-policy member came without pre-policy-rail")
	}
	if asn4 == nil {
		return refuse("pre-policy-rail came without pre-policy-asn4")
	}
	parsed, ok := wireu.ParsePrePolicyRail(*rail)
	if !ok {
		return refuse("unknown pre-policy-rail " + *rail)
	}
	input := wireu.PrePolicyInput{Rail: parsed, ASN4: *asn4}
	if attributes != nil {
		decoded, err := hex.DecodeString(*attributes)
		if err != nil {
			return refuse("pre-policy-attributes is not hex")
		}
		input.AttributesDistinct = true
		// A present empty string is the empty input block: keep it non-nil, as
		// NewPrePolicyInput does, so both transports answer the same value.
		input.Attributes = append(make([]byte, 0, len(decoded)), decoded...)
	}
	if mpNextHop != nil {
		decoded, err := hex.DecodeString(*mpNextHop)
		if err != nil {
			return refuse("pre-policy-mp-next-hop is not hex")
		}
		// AFI(2) SAFI(1) NH-Len(1) then exactly NH-Len next-hop octets.
		if len(decoded) < 4 {
			return refuse("pre-policy-mp-next-hop is shorter than its header")
		}
		if len(decoded) != 4+int(decoded[3]) {
			return refuse("pre-policy-mp-next-hop length does not match its length octet")
		}
		input.MPNextHop = decoded
	}
	return input, nil
}

// parseRouteMetaUint64 decodes engine-written uint64 members of route-meta
// losslessly without passing through float64 (which rounds 9007199254740993
// to 9007199254740992).
func parseRouteMetaUint64(event *Event, metaData json.RawMessage) {
	var fields struct {
		SourceMessageID json.RawMessage `json:"source-message-id"`
	}
	if err := json.Unmarshal(metaData, &fields); err != nil {
		return
	}
	if id, ok := parseLosslessJSONUint64(fields.SourceMessageID); ok {
		event.SourceMessageID = id
	}
}

// parseLosslessJSONUint64 parses a raw JSON unsigned integer token into uint64
// with full 64-bit precision. Quoted strings, negative numbers, floats, and
// overflowing values return 0, false.
func parseLosslessJSONUint64(raw json.RawMessage) (uint64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return 0, false
	}
	if trimmed == "null" {
		return 0, false
	}
	val, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0, false
	}
	return val, true
}

// decodeHexFamilyMap decodes all hex strings in a family map to bytes.
// Invalid hex entries are silently skipped.
func decodeHexFamilyMap(in map[family.Family]string) map[family.Family][]byte {
	if len(in) == 0 {
		return nil
	}
	out := make(map[family.Family][]byte, len(in))
	for fam, hexStr := range in {
		if b, err := hex.DecodeString(hexStr); err == nil {
			out[fam] = b
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// convertRawFamilyMap converts a JSON-decoded "afi/safi" -> value map to a
// family.Family-keyed map. Unregistered families are dropped and aggregated
// into a single debug log per call (one log regardless of how many keys
// were skipped). field names the source map for the log only.
func convertRawFamilyMap[V any](in map[string]V, field string) map[family.Family]V {
	if len(in) == 0 {
		return nil
	}
	out := make(map[family.Family]V, len(in))
	var dropped []string
	for k, v := range in {
		fam, ok := family.LookupFamily(k)
		if !ok {
			dropped = append(dropped, k)
			continue
		}
		out[fam] = v
	}
	if len(dropped) > 0 {
		eventLogger().Debug("dropped unregistered families", "field", field, "count", len(dropped), "keys", dropped)
	}
	return out
}

// parseFamilyOps extracts family operations from JSON data into the event.
// Dynamic keys with the shape "afi/safi" are resolved via family.LookupFamily;
// unregistered families are dropped and aggregated into a single debug log.
func parseFamilyOps(event *Event, data []byte) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return
	}

	var dropped []string
	for key, val := range raw {
		if KnownFields[key] {
			continue
		}
		// Family keys contain "/" (e.g., "ipv4/unicast", "ipv6/unicast").
		if !strings.Contains(key, "/") {
			continue
		}

		fam, ok := family.LookupFamily(key)
		if !ok {
			dropped = append(dropped, key)
			continue
		}

		// Parse as array of FamilyOperation.
		var ops []FamilyOperation
		if err := json.Unmarshal(val, &ops); err != nil {
			continue // Skip if not valid operation array
		}

		if event.FamilyOps == nil {
			event.FamilyOps = make(map[family.Family][]FamilyOperation)
		}
		event.FamilyOps[fam] = ops
	}

	if len(dropped) > 0 {
		eventLogger().Debug("dropped unregistered families", "field", "nlri", "count", len(dropped), "keys", dropped)
	}
}

// Event represents a JSON event from ze.
// Handles both sent events (flat format) and received events (nested format).
// Event is single-owner: each instance is consumed by one goroutine.
// Lazy accessors (GetRawAttributesHex, GetRawNLRIHex, GetRawUpdateBytes) cache
// derived values by mutating fields. Do not share an Event across goroutines.
type Event struct {
	// Sent events use top-level type (string: may carry non-BGP event types like "cache", "request").
	Type              string        `json:"type"`
	TypeKind          rpc.EventKind `json:"-"`
	MsgID             uint64        `json:"msg-id"`
	SourcePolicyEpoch uint64        `json:"source-policy-epoch"`
	SourceReceipt     uint64        `json:"source-receipt"`
	FilterStep        string        `json:"filter-step,omitempty"`
	PeerOwner         uint64        `json:"peer-owner"`
	ConnectionID      uint64        `json:"connection-id,string,omitempty"`

	// Received events use message wrapper (includes type, id, direction).
	Message *MessageInfo `json:"message,omitempty"`

	// Peer info - uses RawMessage to handle both flat and nested formats.
	Peer json.RawMessage `json:"peer"`

	// State and captured refresh delivery fields.
	State               string `json:"state,omitempty"`
	InitialReplay       uint64 `json:"initial-replay,string,omitempty"`
	AttachedAfter       uint64 `json:"attached-after,string,omitempty"` // On an up with rpc.ReasonAttached: the last UPDATE the session carried before this process was fed.
	DestinationSession  uint64 `json:"destination-session,string,omitempty"`
	SelectedDestination bool   `json:"selected-destination,omitempty"`
	OrdinaryReplayOwned bool   `json:"ordinary-replay-owned,omitempty"`
	RIBFromDisable      bool   `json:"rib-from-disable,omitempty"`
	RIBToDisable        bool   `json:"rib-to-disable,omitempty"`
	// UpdateSendDenied is a captured per-recipient UP denial advisory. Its
	// absence grants no output authority; writers still enforce current grants.
	UpdateSendDenied bool `json:"update-send-denied,omitempty"`
	// Session scope flags for forwarders (Q-5, AC-19).
	RSClient bool `json:"rs-client,omitempty"`
	IsIBGP   bool `json:"is-ibgp,omitempty"`
	RRClient bool `json:"rr-client,omitempty"`
	// SessionGeneration names, on a down state event, the session the down
	// ended (reactor Peer.forwardGeneration); a departure echoes it as
	// recovery-generation. Zero on every other event.
	SessionGeneration uint64 `json:"session-generation,string,omitempty"`
	// Reason qualifies a state event: why a session went down, or
	// rpc.ReasonAttached on an up that attached this process to a session
	// already up.
	Reason string `json:"reason,omitempty"`

	// UnheldRoles names the exclusive roles this plugin was told are claimed
	// that no other process taking delivery of this event holds. The engine
	// states it per event because a claim is daemon-wide while delivery is
	// per-peer (pluginserver.Server.UnheldRoles). A plugin that stood its own
	// default behavior down for one of these roles runs that behavior for this
	// event: for this peer, nothing else will.
	UnheldRoles []string `json:"unheld-roles,omitempty"`

	// UPDATE fields - new command-style format.
	// Family operations are parsed from raw JSON (dynamic keys like "ipv4/unicast").
	// Format: {"ipv4/unicast": [{"next-hop": "...", "action": "add", "nlri": [...]}]}.
	// Keys are typed family.Family -- the JSON "afi/safi" string is resolved via
	// family.LookupFamily at parse time and unregistered families are dropped.
	FamilyOps map[family.Family][]FamilyOperation `json:"-"` // Populated by ParseEvent

	// Path attributes at top level.
	Origin              string   `json:"origin,omitempty"`
	ASPath              []uint32 `json:"as-path,omitempty"`
	MED                 *uint32  `json:"med,omitempty"`
	LocalPreference     *uint32  `json:"local-preference,omitempty"`
	Communities         []string `json:"communities,omitempty"`
	LargeCommunities    []string `json:"large-communities,omitempty"`
	ExtendedCommunities []string `json:"extended-communities,omitempty"`
	AIGP                *uint64  `json:"aigp,omitempty"`

	// Request fields.
	Serial  string   `json:"serial,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`

	// Route refresh fields (RFC 7313). JSON text form uses the registered
	// AFI/SAFI names (e.g. "ipv4"/"unicast") via family.AFI/SAFI TextMarshaler.
	AFI  family.AFI  `json:"afi,omitempty"`
	SAFI family.SAFI `json:"safi,omitempty"`
	// RouteRefresh is, on a negotiated event, what the session negotiated: "absent",
	// "normal" or "enhanced" (format.DecodedNegotiated). Empty on every other event.
	RouteRefresh string `json:"route-refresh,omitempty"`

	// Pool storage raw fields (format=full only).
	// Hex-encoded wire bytes for pool-based storage. The per-family maps use
	// typed family.Family keys; ParseEvent resolves JSON "afi/safi" strings via
	// family.LookupFamily and drops entries whose family is not registered.
	RawAttributes string                   `json:"raw-attributes,omitempty"` // Path attributes (without MP_REACH/UNREACH)
	RawUpdate     string                   `json:"-"`                        // Hex-encoded headerless BGP UPDATE body (raw.update)
	RawNLRI       map[family.Family]string `json:"-"`                        // family -> hex bytes; populated by ParseEvent
	RawWithdrawn  map[family.Family]string `json:"-"`                        // family -> hex bytes; populated by ParseEvent

	// Decoded byte caches: set directly by structured producers to skip the
	// hex encode/decode round-trip. Accessors return these when present,
	// falling back to hex decoding the string fields for JSON-sourced events.
	RawAttributeBytes       []byte                   `json:"-"`
	RawUpdateBytes          []byte                   `json:"-"`
	RawNLRIBytes            map[family.Family][]byte `json:"-"`
	RawWithdrawnBytes       map[family.Family][]byte `json:"-"`
	UndrainedAttributes     string                   `json:"-"` // Hex-encoded undrained egress path attributes U (sent events only)
	UndrainedAttributeBytes []byte                   `json:"-"` // Decoded undrained egress path attributes U (sent events only)

	// RFC 7911: ADD-PATH per-family flags from negotiated capabilities (format=full only).
	// When true for a family, NLRI wire bytes include 4-byte path-ID prefix.
	AddPath map[family.Family]bool `json:"-"` // Populated by parseRawFields from raw.add-path

	// PrePolicy is a sent announcement's export input (format=full only),
	// decoded by parseRawFields from raw.pre-policy-*. The zero value records
	// no input; an event whose pre-policy members do not decode carries none.
	PrePolicy wireu.PrePolicyInput `json:"-"`
	// PrePolicyErr says why the event's pre-policy members did not decode, and
	// is nil when they did or when there were none. PrePolicy is then the zero
	// input, and the RIB that stores the event's routes logs this error: a
	// refresh of those routes is refused.
	PrePolicyErr error `json:"-"`

	// ReplayTransition and ReplayPriorReceipt are writer-owned settlement
	// feedback decoded from raw.replay-transition and raw.replay-prior-receipt
	// on format=full sent events. Separate from caller RouteMeta.
	ReplayTransition   string `json:"-"`
	ReplayPriorReceipt uint64 `json:"-"`

	// SourceMessageID is the received revision decoded losslessly as uint64
	// from route-meta.source-message-id, avoiding float64 rounding above 2^53.
	SourceMessageID uint64 `json:"-"`

	// RouteMeta carries route-level metadata through events (e.g., "src-role" for OTC filtering).
	// Set from ReceivedUpdate.Meta on sent events; stored on Route.Meta in ribOut.
	RouteMeta map[string]any `json:"route-meta,omitempty"`
}

// FamilyOperation represents a single add or del operation for a family.
// RFC 7911: nlri items may have path-id when ADD-PATH is negotiated.
type FamilyOperation struct {
	NextHop string             `json:"next-hop,omitempty"` // Only for "add" operations
	Action  routeaction.Action `json:"action"`
	NLRIs   []any              `json:"nlri"` // Strings or {"prefix":"...", "path-id":N}
}

// MessageInfo contains message wrapper for received events.
type MessageInfo struct {
	Type      rpc.EventKind        `json:"type"`
	ID        uint64               `json:"id,omitempty"`
	Direction rpc.MessageDirection `json:"direction,omitempty"`
}

// GetEventType returns unified event type.
// For received events, uses message.type. For sent events, uses cached TypeKind
// (populated by ParseEvent), falling back to parsing Type on first call.
func (e *Event) GetEventType() rpc.EventKind {
	if e.Message != nil && e.Message.Type != rpc.EventKindUnspecified {
		return e.Message.Type
	}
	if e.TypeKind == rpc.EventKindUnspecified && e.Type != "" {
		_ = e.TypeKind.UnmarshalText([]byte(e.Type))
	}
	return e.TypeKind
}

// GetMsgID returns message ID from either format.
func (e *Event) GetMsgID() uint64 {
	if e.Message != nil && e.Message.ID > 0 {
		return e.Message.ID
	}
	return e.MsgID
}

// GetDirection returns the direction from message wrapper.
func (e *Event) GetDirection() string {
	if e.Message != nil {
		return e.Message.Direction.String()
	}
	return ""
}

// PeerRemoteInfo holds the remote peer identity (YANG: container remote).
type PeerRemoteInfo struct {
	Address string `json:"address,omitempty"`
	AS      uint32 `json:"as"`
	// RouterID is the PEER's BGP Identifier, as its OPEN carried it, in the
	// dotted-quad spelling RFC 4271 Section 4.2 gives a 32-bit identifier.
	// It sits in the remote container beside the address and the AS because it
	// is a third fact about the same peer, and because the top-level
	// `router-id` key of this object already names THIS speaker's identifier
	// (appendPeerJSON, format/text.go). Absent when the OPEN has not been read.
	RouterID string `json:"router-id,omitempty"`
}

// PeerLocalInfo holds local peer identity (YANG: container local).
type PeerLocalInfo struct {
	Address string `json:"address,omitempty"`
	AS      uint32 `json:"as,omitempty"`
}

// PeerInfoJSON is the YANG-aligned peer format for all events.
// Both local and remote are always present with address + as.
type PeerInfoJSON struct {
	Name   string         `json:"name,omitempty"`
	Group  string         `json:"group,omitempty"`
	Remote PeerRemoteInfo `json:"remote"`
	Local  *PeerLocalInfo `json:"local,omitempty"`
	State  string         `json:"state,omitempty"`
}

// GetPeerAddress extracts the peer address from remote.address.
func (e *Event) GetPeerAddress() string {
	if len(e.Peer) == 0 {
		return ""
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err == nil && info.Remote.Address != "" {
		return info.Remote.Address
	}

	return ""
}

// GetPeerASN extracts the remote peer ASN (YANG: remote.as). The member is
// absent while a dynamic peer's AS is not yet negotiated (format.appendPeerJSON),
// so an event with no peer object, or a peer object with no remote.as, answers
// the unknown rpc.RemoteAS. A peer object the decoder cannot read is an error:
// the event is malformed, which is a different answer from "not yet known".
func (e *Event) GetPeerASN() (rpc.RemoteAS, error) {
	if len(e.Peer) == 0 {
		return rpc.RemoteAS{}, nil
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err != nil {
		return rpc.RemoteAS{}, fmt.Errorf("event peer object unreadable: %w", err)
	}
	return rpc.RemoteASOf(info.Remote.AS), nil
}

// GetPeerRouterID extracts the peer's BGP Identifier (YANG: remote.router-id)
// as the 32-bit unsigned integer RFC 4271 Section 4.2 defines it to be. The
// dotted quad is the spelling on the wire of this contract, so it is parsed
// here, at the boundary, and every caller inside ze reads the number.
//
// Zero means "this event states no identifier", which is what RFC 4271
// Section 9.1.2.2 step f) needs to know: a peer whose OPEN has not been read
// has no identifier to compare, and it does not have the address 0.0.0.0.
// RFC 6286 Section 2.2 forbids a real identifier of zero, so no peer loses a
// comparison to this. A value that does not parse as an IPv4 address is
// reported the same way rather than as a number invented from part of it.
func (e *Event) GetPeerRouterID() uint32 {
	if len(e.Peer) == 0 {
		return 0
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err != nil || info.Remote.RouterID == "" {
		return 0
	}

	addr, err := netip.ParseAddr(info.Remote.RouterID)
	if err != nil || !addr.Is4() {
		report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "peer router ID",
			"A BGP event carried an invalid router ID, so Ze could not report the peer identifier.", "ze show errors", time.Minute)
		eventLogger().Warn("peer router-id not an IPv4 address", "code", diagnostic.CodeDoctorInternalDefect, "router-id", info.Remote.RouterID)
		return 0
	}
	octets := addr.As4()
	return uint32(octets[0])<<24 | uint32(octets[1])<<16 | uint32(octets[2])<<8 | uint32(octets[3])
}

// GetPeerName extracts the peer name (YANG: name leaf).
func (e *Event) GetPeerName() string {
	if len(e.Peer) == 0 {
		return ""
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err == nil {
		return info.Name
	}

	return ""
}

// GetPeerGroup extracts the peer's group name (YANG: group leaf).
//
// It is empty for a standalone peer, and it is the one identity a session
// created from a dynamic group shares with the operator's config document: such
// a session's address is written nowhere in it.
func (e *Event) GetPeerGroup() string {
	if len(e.Peer) == 0 {
		return ""
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err == nil {
		return info.Group
	}

	return ""
}

// GetPeerState extracts peer state from the peer object or top-level State field.
func (e *Event) GetPeerState() string {
	if e.State != "" {
		return e.State
	}

	if len(e.Peer) == 0 {
		return ""
	}

	var info PeerInfoJSON
	if err := json.Unmarshal(e.Peer, &info); err == nil && info.State != "" {
		return info.State
	}

	return ""
}

// GetRawAttributesHex returns the hex-encoded raw attributes string.
// If only the byte field is set (structured producer), encodes lazily.
func (e *Event) GetRawAttributesHex() string {
	if e.RawAttributes != "" {
		return e.RawAttributes
	}
	if len(e.RawAttributeBytes) > 0 {
		e.RawAttributes = hex.EncodeToString(e.RawAttributeBytes)
		return e.RawAttributes
	}
	return ""
}

// GetRawUpdateBytes returns the decoded headerless BGP UPDATE body bytes from
// raw.update (format=full). If only RawUpdate hex is set, it decodes and caches
// the bytes lazily. Returns nil when absent or not valid hex.
func (e *Event) GetRawUpdateBytes() []byte {
	if len(e.RawUpdateBytes) > 0 {
		return e.RawUpdateBytes
	}
	if e.RawUpdate == "" {
		return nil
	}
	b, err := hex.DecodeString(e.RawUpdate)
	if err != nil {
		return nil
	}
	e.RawUpdateBytes = b
	return b
}

// GetRawNLRIHex returns the hex-encoded NLRI string for a specific family.
// If only the byte field is set (structured producer), encodes lazily.
func (e *Event) GetRawNLRIHex(fam family.Family) string {
	if e.RawNLRI != nil {
		if s, ok := e.RawNLRI[fam]; ok {
			return s
		}
	}
	if e.RawNLRIBytes != nil {
		if b, ok := e.RawNLRIBytes[fam]; ok {
			s := hex.EncodeToString(b)
			if e.RawNLRI == nil {
				e.RawNLRI = make(map[family.Family]string, 1)
			}
			e.RawNLRI[fam] = s
			return s
		}
	}
	return ""
}

// GetRawAttributesBytes answers the raw path-attribute bytes: the cached bytes
// a structured producer set, otherwise the hex string decoded. An event with
// no raw attributes answers nil and no error. Hex that does not decode is an
// error, never an empty block: a caller that read nil there would store or
// judge the route as one with no attributes.
func (e *Event) GetRawAttributesBytes() ([]byte, error) {
	if e.RawAttributeBytes != nil {
		return e.RawAttributeBytes, nil
	}
	if e.RawAttributes == "" {
		return nil, nil
	}
	b, err := hex.DecodeString(e.RawAttributes)
	if err != nil {
		return nil, fmt.Errorf("raw attributes are not hex: %w", err)
	}
	return b, nil
}

// GetUndrainedAttributesBytes answers the undrained egress attribute bytes U
// carried on a sent event rewritten by BGP stop drain. Returns (nil, nil) when
// absent (undrained write or received event).
func (e *Event) GetUndrainedAttributesBytes() ([]byte, error) {
	if e.UndrainedAttributeBytes != nil {
		return e.UndrainedAttributeBytes, nil
	}
	if e.UndrainedAttributes == "" {
		return nil, nil
	}
	b, err := hex.DecodeString(e.UndrainedAttributes)
	if err != nil {
		return nil, fmt.Errorf("undrained attributes are not hex: %w", err)
	}
	return b, nil
}

// GetRawNLRIBytes answers the NLRI wire bytes of one family: the cached bytes
// a structured producer set, otherwise the hex string decoded. An event that
// carries no raw NLRI of fam answers nil and no error. Hex that does not
// decode is an error naming the family, never an empty list.
func (e *Event) GetRawNLRIBytes(fam family.Family) ([]byte, error) {
	if b, ok := e.RawNLRIBytes[fam]; ok {
		return b, nil
	}
	return decodeRawFamily(e.RawNLRI, fam, "nlri")
}

// GetRawWithdrawnBytes answers the withdrawn wire bytes of one family, as
// GetRawNLRIBytes answers the NLRI.
func (e *Event) GetRawWithdrawnBytes(fam family.Family) ([]byte, error) {
	if b, ok := e.RawWithdrawnBytes[fam]; ok {
		return b, nil
	}
	return decodeRawFamily(e.RawWithdrawn, fam, "withdrawn")
}

// decodeRawFamily decodes the hex of fam in one raw per-family map; field
// names the map in the error.
func decodeRawFamily(raw map[family.Family]string, fam family.Family, field string) ([]byte, error) {
	hexStr, ok := raw[fam]
	// refuse-by-default: guards FamilyOps -- an event with no raw bytes of a family carries its routes as parsed operations, which the caller reads instead
	if !ok {
		return nil, nil
	}
	b, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("raw %s of %s is not hex: %w", field, fam, err)
	}
	return b, nil
}

// RawNLRIFamilies returns the set of families with raw NLRI data,
// merged from both byte and string maps.
func (e *Event) RawNLRIFamilies() []family.Family {
	if len(e.RawNLRIBytes) == 0 && len(e.RawNLRI) == 0 {
		return nil
	}
	var buf [4]family.Family
	fams := buf[:0]
	for fam := range e.RawNLRIBytes {
		fams = append(fams, fam)
	}
	for fam := range e.RawNLRI {
		if _, ok := e.RawNLRIBytes[fam]; !ok {
			fams = append(fams, fam)
		}
	}
	return fams
}

// RawWithdrawnFamilies returns the set of families with raw withdrawn data,
// merged from both byte and string maps.
func (e *Event) RawWithdrawnFamilies() []family.Family {
	if len(e.RawWithdrawnBytes) == 0 && len(e.RawWithdrawn) == 0 {
		return nil
	}
	var buf [4]family.Family
	fams := buf[:0]
	for fam := range e.RawWithdrawnBytes {
		fams = append(fams, fam)
	}
	for fam := range e.RawWithdrawn {
		if _, ok := e.RawWithdrawnBytes[fam]; !ok {
			fams = append(fams, fam)
		}
	}
	return fams
}
