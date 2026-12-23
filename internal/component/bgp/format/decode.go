// Design: docs/architecture/api/json-format.md — message formatting

package format

import (
	"encoding/hex"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// DecodedCapability holds structured capability data for API formatting.
// Used by both text and JSON encoders. Opaque values contain lowercase payload
// hex only, without the capability code and length octets.
type DecodedCapability struct {
	Code  uint8  // Capability code (e.g., 1 for multiprotocol)
	Name  string // Capability name (e.g., "multiprotocol")
	Value string // Capability value (e.g., "ipv4/unicast"), empty if none
}

// DecodedOpen holds parsed OPEN message contents for API formatting.
type DecodedOpen struct {
	Version      uint8
	ASN          uint32 // 4-byte ASN (uses ASN4 capability if present)
	HoldTime     uint16
	RouterID     string              // Dotted-decimal format
	Capabilities []DecodedCapability // Structured capability data
}

// DecodeOpen parses raw OPEN message bytes into API-friendly struct.
// Returns zero-value DecodedOpen on invalid input (never panics).
func DecodeOpen(body []byte) DecodedOpen {
	open, err := message.UnpackOpen(body)
	if err != nil {
		return DecodedOpen{}
	}

	// RFC 9072 Section 2: the parameters carry two-octet lengths when the
	// OPEN used the extended envelope, and only UnpackOpen knows it did.
	caps, asn4 := parseCapabilitiesFromOptParams(open.OptionalParams, open.ExtendedParams)

	// Determine ASN: prefer ASN4 from capability, then Open.ASN4, then MyAS
	asn := uint32(open.MyAS)
	if asn4 > 0 {
		asn = asn4
	} else if open.ASN4 > 0 {
		asn = open.ASN4
	}

	return DecodedOpen{
		Version:      open.Version,
		ASN:          asn,
		HoldTime:     open.HoldTime,
		RouterID:     open.RouterID(),
		Capabilities: caps,
	}
}

// parseCapabilitiesFromOptParams extracts capabilities from OPEN optional parameters.
// RFC 5492 Section 4: Optional Parameter Type 2 contains capabilities.
// Returns structured capabilities and ASN4 value (0 if not present).
//
// extended is the OPEN's RFC 9072 framing (message.Open.ExtendedParams). The
// framing is read by capability.WalkOptionalParams, the one reader of it: a
// one-octet loop of its own here read every parameter of an extended OPEN as
// length 0 or garbage, so such an OPEN's event listed no capability at all.
//
// The reader is lenient, as an event formatter is: the reactor refused a
// malformed received OPEN with a NOTIFICATION before any event was built, so a
// parameter of another type or a capability TLV that does not parse is skipped,
// and a parameter that runs past the end stops the walk with the capabilities
// read before it kept.
func parseCapabilitiesFromOptParams(optParams []byte, extended bool) ([]DecodedCapability, uint32) {
	var caps []DecodedCapability
	var asn4 uint32
	// RFC 9072 Section 2
	//nolint:errcheck // a short read keeps what was read before it, as documented above.
	capability.WalkOptionalParams(optParams, extended, func(paramType uint8, value []byte) error {
		// Type 2 = Capabilities Optional Parameter (RFC 3392/5492)
		if paramType != 2 {
			return nil
		}
		parsed, err := capability.Parse(value)
		if err != nil {
			return nil //nolint:nilerr // a capability TLV that does not parse is skipped, as documented above.
		}
		for _, cap := range parsed {
			caps = append(caps, formatCapability(cap)...)
			// Extract ASN4 if present
			if asn4Cap, ok := cap.(*capability.ASN4); ok {
				asn4 = asn4Cap.ASN
			}
		}
		return nil
	})

	return caps, asn4
}

// formatCapability returns structured capability data.
// Most capabilities return a single entry, but AddPath/ExtendedNextHop return one per family.
// The post-switch fallback path covers unknown / plugin-decoded capabilities.
// Opaque Value strings contain only the payload, not the capability TLV header.
func formatCapability(cap capability.Capability) []DecodedCapability {
	code := uint8(cap.Code())
	var sb [64]byte
	switch c := cap.(type) {
	case *capability.Multiprotocol:
		out := family.Family{AFI: c.AFI, SAFI: c.SAFI}.AppendTo(sb[:0])
		return []DecodedCapability{{Code: code, Name: "multiprotocol", Value: string(out)}}
	case *capability.ASN4:
		out := strconv.AppendUint(sb[:0], uint64(c.ASN), 10)
		return []DecodedCapability{{Code: code, Name: "asn4", Value: string(out)}}
	case *capability.ExtendedMessage:
		return []DecodedCapability{{Code: code, Name: "extended-message"}}
	case *capability.AddPath:
		// Return one entry per family
		var results []DecodedCapability
		for _, f := range c.Families {
			mode := f.Mode.Label()
			if mode == "" {
				continue // Skip none/unknown mode (no valid RFC 7911 direction)
			}
			out := family.Family{AFI: f.AFI, SAFI: f.SAFI}.AppendTo(sb[:0])
			out = append(out, ' ')
			out = append(out, mode...)
			results = append(results, DecodedCapability{
				Code:  code,
				Name:  "addpath",
				Value: string(out),
			})
		}
		return results
	case *capability.ExtendedNextHop:
		// The tuples the peer sent, a SAFI above 255 included: it names no
		// family, and "safi-N" shows it as sent.
		tuples := c.Tuples()
		// A capability that lists no family is still one the peer sent, so it
		// is one entry with no value, as PathsLimit's is.
		if len(tuples) == 0 {
			return []DecodedCapability{{Code: code, Name: "extended-nexthop"}}
		}
		// Return one entry per tuple
		var results []DecodedCapability
		for _, tuple := range tuples {
			out := tuple.AppendNLRIFamily(sb[:0])
			out = append(out, ' ')
			out = tuple.NextHopAFI.AppendTo(out)
			results = append(results, DecodedCapability{
				Code:  code,
				Name:  "extended-nexthop",
				Value: string(out),
			})
		}
		return results
	case *capability.PathsLimit:
		if len(c.Entries) == 0 {
			return []DecodedCapability{{Code: code, Name: "paths-limit"}}
		}
		var results []DecodedCapability
		for _, e := range c.Entries {
			out := family.Family{AFI: e.AFI, SAFI: e.SAFI}.AppendTo(sb[:0])
			out = append(out, ' ')
			out = strconv.AppendUint(out, uint64(e.Limit), 10)
			results = append(results, DecodedCapability{
				Code:  code,
				Name:  "paths-limit",
				Value: string(out),
			})
		}
		return results
	}
	// Unknown / plugin-decoded capability.
	buf := make([]byte, cap.Len())
	cap.WriteTo(buf, 0)
	name := append(sb[:0], "unknown-"...)
	name = strconv.AppendUint(name, uint64(code), 10)
	return []DecodedCapability{{Code: code, Name: string(name), Value: hex.EncodeToString(buf[2:])}}
}

// DecodedNotification holds parsed NOTIFICATION message contents for API formatting.
type DecodedNotification struct {
	ErrorCode        uint8
	ErrorSubcode     uint8
	ErrorCodeName    string
	ErrorSubcodeName string
	ShutdownMessage  string // For Cease/Admin Shutdown or Admin Reset
	Data             []byte // Raw data field
}

// DecodeNotification parses raw NOTIFICATION message bytes into API-friendly struct.
// Returns zero-value DecodedNotification on invalid input (never panics).
func DecodeNotification(body []byte) DecodedNotification {
	notify, err := message.UnpackNotification(body)
	if err != nil {
		return DecodedNotification{}
	}

	decoded := DecodedNotification{
		ErrorCode:        uint8(notify.ErrorCode),
		ErrorSubcode:     notify.ErrorSubcode,
		ErrorCodeName:    notify.ErrorCode.String(),
		ErrorSubcodeName: notificationSubcodeString(notify.ErrorCode, notify.ErrorSubcode),
		Data:             notify.Data,
	}

	// Extract shutdown message if applicable
	if msg, err := notify.ShutdownMessage(); err == nil {
		decoded.ShutdownMessage = msg
	}

	return decoded
}

// subcodeUnspecific is the string for unspecific/unspecified subcodes.
const subcodeUnspecific = "Unspecific"

// notificationSubcodeString returns human-readable subcode name.
// Unmapped error codes fall through to the Subcode(N) fallback.
func notificationSubcodeString(code message.NotifyErrorCode, subcode uint8) string {
	switch code {
	case message.NotifyCease:
		return message.CeaseSubcodeString(subcode)
	case message.NotifyOpenMessage:
		return openSubcodeString(subcode)
	case message.NotifyUpdateMessage:
		return updateSubcodeString(subcode)
	case message.NotifyMessageHeader:
		return headerSubcodeString(subcode)
	case message.NotifyFSMError:
		return fsmSubcodeString(subcode)
	case message.NotifyHoldTimerExpired, message.NotifyRouteRefresh, message.NotifySendHoldTimerExpired:
		// These named errors use the generic subcode representation below.
	default:
		// Notification codes are an open wire set; preserve unknown subcodes below.
	}
	if subcode == 0 {
		return subcodeUnspecific
	}
	return subcodeFallback(subcode)
}

// subcodeFallback formats "Subcode(N)" without fmt reflection.
func subcodeFallback(subcode uint8) string {
	var sb [16]byte
	out := append(sb[:0], "Subcode("...)
	out = strconv.AppendUint(out, uint64(subcode), 10)
	out = append(out, ')')
	return string(out)
}

func openSubcodeString(subcode uint8) string {
	switch subcode {
	case 0:
		return subcodeUnspecific
	case message.NotifyOpenUnsupportedVersion:
		return "Unsupported Version Number"
	case message.NotifyOpenBadPeerAS:
		return "Bad Peer AS"
	case message.NotifyOpenBadBGPID:
		return "Bad BGP Identifier"
	case message.NotifyOpenUnsupportedOptParam:
		return "Unsupported Optional Parameter"
	case message.NotifyOpenUnacceptableHoldTime:
		return "Unacceptable Hold Time"
	case message.NotifyOpenUnsupportedCapability:
		return "Unsupported Capability"
	case message.NotifyOpenRoleMismatch:
		return "Role Mismatch"
	}
	return subcodeFallback(subcode)
}

func updateSubcodeString(subcode uint8) string {
	switch subcode {
	case 0:
		return subcodeUnspecific
	case message.NotifyUpdateMalformedAttr:
		return "Malformed Attribute List"
	case message.NotifyUpdateUnrecognizedAttr:
		return "Unrecognized Well-known Attribute"
	case message.NotifyUpdateMissingAttr:
		return "Missing Well-known Attribute"
	case message.NotifyUpdateAttrFlags:
		return "Attribute Flags Error"
	case message.NotifyUpdateAttrLength:
		return "Attribute Length Error"
	case message.NotifyUpdateInvalidOrigin:
		return "Invalid ORIGIN Attribute"
	case message.NotifyUpdateInvalidNextHop:
		return "Invalid NEXT_HOP Attribute"
	case message.NotifyUpdateOptionalAttr:
		return "Optional Attribute Error"
	case message.NotifyUpdateInvalidNetwork:
		return "Invalid Network Field"
	case message.NotifyUpdateMalformedASPath:
		return "Malformed AS_PATH"
	}
	return subcodeFallback(subcode)
}

func headerSubcodeString(subcode uint8) string {
	switch subcode {
	case 0:
		return subcodeUnspecific
	case message.NotifyHeaderConnectionNotSync:
		return "Connection Not Synchronized"
	case message.NotifyHeaderBadLength:
		return "Bad Message Length"
	case message.NotifyHeaderBadType:
		return "Bad Message Type"
	}
	return subcodeFallback(subcode)
}

func fsmSubcodeString(subcode uint8) string {
	switch subcode {
	case message.NotifyFSMUnspecified:
		return "Unspecified Error"
	case message.NotifyFSMUnexpectedOpenSent:
		return "Receive Unexpected Message in OpenSent State"
	case message.NotifyFSMUnexpectedOpenConfirm:
		return "Receive Unexpected Message in OpenConfirm State"
	case message.NotifyFSMUnexpectedEstablished:
		return "Receive Unexpected Message in Established State"
	}
	return subcodeFallback(subcode)
}

// DecodedRouteRefresh holds parsed ROUTE-REFRESH message data.
// RFC 2918 (base) and RFC 7313 (Enhanced Route Refresh with subtypes).
type DecodedRouteRefresh struct {
	AFI         uint16        // Address Family Identifier (raw wire value)
	SAFI        uint8         // Subsequent AFI (raw wire value)
	Subtype     uint8         // RFC 7313: 0=Normal, 1=BoRR, 2=EoRR
	SubtypeName string        // "refresh", "borr", or "eorr"
	Family      family.Family // Typed family; use String()/AppendTo for human output, AFI/SAFI for structured
}

// DecodeRouteRefresh parses raw ROUTE-REFRESH message bytes.
// Returns zero-value DecodedRouteRefresh on invalid input (never panics).
// RFC 7313 Section 3.2: Message Subtype field values.
func DecodeRouteRefresh(body []byte) DecodedRouteRefresh {
	rr, err := message.UnpackRouteRefresh(body)
	if err != nil {
		return DecodedRouteRefresh{}
	}

	subtypeName := refreshSubtypeName(uint8(rr.Subtype))

	return DecodedRouteRefresh{
		AFI:         uint16(rr.AFI),
		SAFI:        uint8(rr.SAFI),
		Subtype:     uint8(rr.Subtype),
		SubtypeName: subtypeName,
		Family:      family.Family{AFI: rr.AFI, SAFI: rr.SAFI},
	}
}

// refreshSubtypeName maps ROUTE-REFRESH subtype to name, with "unknown(N)" fallback.
func refreshSubtypeName(subtype uint8) string {
	switch message.RouteRefreshSubtype(subtype) {
	case message.RouteRefreshNormal:
		return "refresh"
	case message.RouteRefreshBoRR:
		return "borr"
	case message.RouteRefreshEoRR:
		return "eorr"
	default:
		// Refresh subtypes are an open wire set; preserve the numeric fallback below.
	}
	var sb [16]byte
	out := append(sb[:0], "unknown("...)
	out = strconv.AppendUint(out, uint64(subtype), 10)
	out = append(out, ')')
	return string(out)
}

// DecodedGracefulRestart holds the peer's advertised Graceful Restart capability
// fields for API/plugin event consumers (RFC 4724 Section 3).
type DecodedGracefulRestart struct {
	RestartState bool
	RestartTime  uint16
}

// DecodedFQDN holds the peer's advertised FQDN capability (code 73) for API formatting.
// draft-walton-bgp-hostname-capability Section 4: display-only metadata.
type DecodedFQDN struct {
	Hostname   string
	DomainName string
}

// DecodedNegotiated holds negotiated capabilities for API formatting.
// Sent after OPEN exchange to inform plugins of negotiated capabilities.
type DecodedNegotiated struct {
	// MessageSize is the send limit (4096 or 65535 if the peer advertised support).
	MessageSize int
	// HoldTime is negotiated hold time in seconds.
	HoldTime uint16
	// ASN4 is true if 4-byte ASN capability negotiated.
	ASN4 bool
	// RouteRefresh indicates route-refresh support: "absent", "normal", or "enhanced".
	RouteRefresh string
	// Families is list of negotiated address families (e.g., ["ipv4/unicast"]).
	Families []string
	// AddPathSend is list of families where ADD-PATH send is negotiated.
	AddPathSend []string
	// AddPathReceive is list of families where ADD-PATH receive is negotiated.
	AddPathReceive []string
	// ExtendedNextHop maps family to nexthop AFI (e.g., {"ipv4/unicast": "ipv6"}).
	ExtendedNextHop map[string]string
	// PathsLimitSend maps family to path count limit from remote (constrains our send).
	PathsLimitSend map[string]uint16
	// PathsLimitRecv maps family to path count limit from us (constrains peer's send).
	PathsLimitRecv map[string]uint16
	// GracefulRestart is non-nil when the peer advertised the RFC 4724 Graceful Restart Capability.
	GracefulRestart *DecodedGracefulRestart
	// FQDN is non-nil when the peer advertised a valid, non-empty code 73 FQDN capability.
	FQDN *DecodedFQDN
}

// NegotiatedToDecoded converts capability.Negotiated to DecodedNegotiated.
func NegotiatedToDecoded(neg *capability.Negotiated) DecodedNegotiated {
	if neg == nil {
		return DecodedNegotiated{}
	}

	// RFC 8654 Section 4: "A BGP speaker MAY send BGP Extended Messages to a peer
	// only if the BGP Extended Message Capability was received from that peer."
	msgSize := 4096
	if neg.ExtendedMessageSend {
		msgSize = 65535
	}

	// Determine route-refresh capability
	refresh := "absent"
	if neg.EnhancedRouteRefresh {
		refresh = "enhanced"
	} else if neg.RouteRefresh {
		refresh = "normal"
	}

	// Convert families
	families := neg.Families()
	familyStrs := make([]string, 0, len(families))
	for _, f := range families {
		familyStrs = append(familyStrs, f.String())
	}

	// Convert ADD-PATH (separate send/receive)
	var addPathSend, addPathRecv []string
	for _, f := range families {
		mode := neg.AddPathMode(f)
		famStr := f.String()
		if mode == capability.AddPathSend || mode == capability.AddPathBoth {
			addPathSend = append(addPathSend, famStr)
		}
		if mode == capability.AddPathReceive || mode == capability.AddPathBoth {
			addPathRecv = append(addPathRecv, famStr)
		}
	}

	// Convert Extended Next Hop
	var extNH map[string]string
	for _, f := range families {
		nhAFI := neg.ExtendedNextHopAFI(f)
		if nhAFI != 0 {
			if extNH == nil {
				extNH = make(map[string]string)
			}
			extNH[f.String()] = nhAFI.String()
		}
	}

	// Convert PATHS-LIMIT (direction-aware)
	var plSend, plRecv map[string]uint16
	if neg.Encoding != nil {
		for f, limit := range neg.Encoding.PathsLimitSend {
			if plSend == nil {
				plSend = make(map[string]uint16)
			}
			plSend[f.String()] = limit
		}
		for f, limit := range neg.Encoding.PathsLimitRecv {
			if plRecv == nil {
				plRecv = make(map[string]uint16)
			}
			plRecv[f.String()] = limit
		}
	}

	var gr *DecodedGracefulRestart
	if neg.GracefulRestart != nil {
		gr = &DecodedGracefulRestart{
			RestartState: neg.GracefulRestart.RestartState,
			RestartTime:  neg.GracefulRestart.RestartTime,
		}
	}

	var fqdn *DecodedFQDN
	if neg.PeerFQDN != nil && (neg.PeerFQDN.Hostname != "" || neg.PeerFQDN.DomainName != "") {
		fqdn = &DecodedFQDN{
			Hostname:   neg.PeerFQDN.Hostname,
			DomainName: neg.PeerFQDN.DomainName,
		}
	}

	return DecodedNegotiated{
		MessageSize:     msgSize,
		HoldTime:        neg.HoldTime,
		ASN4:            neg.ASN4,
		RouteRefresh:    refresh,
		Families:        familyStrs,
		AddPathSend:     addPathSend,
		AddPathReceive:  addPathRecv,
		ExtendedNextHop: extNH,
		PathsLimitSend:  plSend,
		PathsLimitRecv:  plRecv,
		GracefulRestart: gr,
		FQDN:            fqdn,
	}
}
