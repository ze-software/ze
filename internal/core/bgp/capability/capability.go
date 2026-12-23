// Design: docs/architecture/wire/capabilities.md — capability negotiation
// RFC: standards/rfc/short/rfc5492.md — BGP capability advertisement
//
// Package capability implements BGP capabilities (RFC 5492).
//
// RFC 5492 Section 4 defines the Capabilities Optional Parameter format:
//
//	+------------------------------+
//	| Capability Code (1 octet)    |
//	+------------------------------+
//	| Capability Length (1 octet)  |
//	+------------------------------+
//	| Capability Value (variable)  |
//	~                              ~
//	+------------------------------+
//
// This package parses and encodes individual capability TLVs.
package capability

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Errors.
var (
	ErrShortRead            = errors.New("capability: short read")
	ErrInvalidLength        = errors.New("capability: invalid length")
	ErrUnsupportedParameter = errors.New("capability: unsupported optional parameter")
)

type parseErrorWithData struct {
	err  error
	data []byte
}

func (e *parseErrorWithData) Error() string { return e.err.Error() }

func (e *parseErrorWithData) Unwrap() error { return e.err }

// ErrorData returns the offending capability TLV carried by a parse error.
func ErrorData(err error) []byte {
	var withData *parseErrorWithData
	if !errors.As(err, &withData) {
		return nil
	}
	return append([]byte(nil), withData.data...)
}

// Code represents a BGP capability code.
//
// RFC 5492 Section 4: Capability Code is a one-octet unsigned binary integer
// that unambiguously identifies individual capabilities.
//
// RFC 5492 Section 6: Capability Code values 1-63 are assigned via IETF Review,
// values 64-127 via First Come First Served, values 128-255 for Private Use.
type Code uint8

// Capability codes per IANA BGP Capability Codes registry.
//
// RFC 5492 Section 6: IANA maintains the registry for Capability Code values.
// Capability Code value 0 is reserved.
const (
	CodeMultiprotocol        Code = 1  // RFC 4760 Section 8
	CodeRouteRefresh         Code = 2  // RFC 2918 Section 2
	CodeExtendedNextHop      Code = 5  // RFC 8950
	CodeExtendedMessage      Code = 6  // RFC 8654 Section 3
	CodeRole                 Code = 9  // RFC 9234 Section 4.1
	CodeGracefulRestart      Code = 64 // RFC 4724 Section 3
	CodeASN4                 Code = 65 // RFC 6793 Section 3
	CodeAddPath              Code = 69 // RFC 7911 Section 4
	CodeEnhancedRouteRefresh Code = 70 // RFC 7313 Section 3.1
	CodeFQDN                 Code = 73 // draft-walton-bgp-hostname-capability
	CodeBFDStrictMode        Code = 74 // draft-ietf-idr-bgp-bfd-strict-mode Section 5
	CodePathsLimit           Code = 76 // draft-abraitis-idr-addpath-paths-limit
	CodeLinkLocalNextHop     Code = 77 // draft-ietf-idr-linklocal-capability Section 2
)

// codeSoftwareVersion names an unsupported capability; core parsing and display
// retain its Unknown representation.
const codeSoftwareVersion Code = 75

// String returns human-readable capability code name.
func (c Code) String() string {
	switch c {
	case CodeMultiprotocol:
		return "Multiprotocol(1)"
	case CodeRouteRefresh:
		return "Route Refresh(2)"
	case CodeExtendedNextHop:
		return "Extended Next Hop(5)"
	case CodeExtendedMessage:
		return "Extended Message(6)"
	case CodeRole:
		return "Role(9)"
	case CodeGracefulRestart:
		return "Graceful Restart(64)"
	case CodeASN4:
		return "ASN4(65)"
	case CodeAddPath:
		return "ADD-PATH(69)"
	case CodeEnhancedRouteRefresh:
		return "Enhanced Route Refresh(70)"
	case CodeFQDN:
		return "FQDN(73)"
	case CodeBFDStrictMode:
		return "BFD Strict-Mode(74)"
	case CodePathsLimit:
		return "PATHS-LIMIT(76)"
	case CodeLinkLocalNextHop:
		return "Link-Local Next Hop(77)"
	case codeSoftwareVersion:
		return "Unknown(75)"
	default:
		// Capability codes are an open wire set; retain unknown numeric identities.
		return textbuf.StrIntStr("Unknown(", int64(c), ")")
	}
}

// Capability is the interface implemented by all BGP capabilities.
//
// RFC 5492 Section 4: Each capability is encoded as a TLV (Type-Length-Value).
type Capability interface {
	Code() Code
	Len() int
	WriteTo(buf []byte, off int) int
}

// AFI is an alias for family.AFI for backward compatibility.
// RFC 4760 Section 3: Address Family Identifier (AFI) is a 16-bit value.
type AFI = family.AFI

// Address Family Identifiers per IANA Address Family Numbers registry.
const (
	AFIIPv4  AFI = 1     // RFC 4760
	AFIIPv6  AFI = 2     // RFC 4760
	AFIL2VPN AFI = 25    // RFC 4761
	AFIBGPLS AFI = 16388 // RFC 7752
)

// SAFI is an alias for family.SAFI for backward compatibility.
// RFC 4760 Section 6: SAFI is an 8-bit value.
type SAFI = family.SAFI

// Subsequent Address Family Identifiers per IANA SAFI registry.
const (
	SAFIUnicast     SAFI = 1   // RFC 4760 Section 6
	SAFIMulticast   SAFI = 2   // RFC 4760 Section 6
	SAFIMPLSLabel   SAFI = 4   // RFC 8277 (labeled unicast)
	SAFIMcastVPN    SAFI = 5   // RFC 6514 (multicast VPN)
	SAFIVPLS        SAFI = 65  // RFC 4761 (VPLS)
	SAFIEVPN        SAFI = 70  // RFC 7432
	SAFIBGPLS       SAFI = 71  // RFC 7752 (BGP-LS)
	SAFIBGPLSVPN    SAFI = 72  // RFC 7752 (BGP-LS VPN)
	SAFIMPLS        SAFI = 128 // RFC 4364 (MPLS-labeled VPN, aka mpls-vpn)
	SAFIVPN         SAFI = 128 // RFC 4364 (alias for SAFIMPLS)
	SAFIFlowSpec    SAFI = 133 // RFC 8955
	SAFIFlowSpecVPN SAFI = 134 // RFC 8955 (FlowSpec VPN)
)

// Family is an alias for family.Family for backward compatibility.
// RFC 4760 Section 8: The <AFI, SAFI> tuple identifies the address family.
type Family = family.Family

// FamilyImplicit is the address family a session carries when a speaker
// advertises no Multiprotocol capability at all.
//
// RFC 4271 Section 4.3 carries Withdrawn Routes and NLRI in the UPDATE
// itself, so IPv4 unicast needs no capability to be exchanged. Negotiate
// substitutes this family for a side that advertised none, and every other
// reader of "what does an unconfigured session carry" MUST take it from here
// rather than spell the name again.
var FamilyImplicit = Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}

// Parse parses capability TLVs from optional parameters.
//
// RFC 5492 Section 4: The Capabilities Optional Parameter contains one or more
// triples <Capability Code, Capability Length, Capability Value>.
//
// RFC 5492 Section 4: A BGP speaker MUST be prepared to accept multiple
// instances of a capability with the same Capability Code.
func Parse(data []byte) ([]Capability, error) {
	if len(data) == 0 {
		return nil, nil
	}

	var caps []Capability
	offset := 0

	for offset < len(data) {
		tlvStart := offset
		if offset+2 > len(data) {
			return nil, ErrShortRead
		}

		code := Code(data[offset])    //nolint:gosec // Bounds checked above
		length := int(data[offset+1]) //nolint:gosec // Bounds checked above
		offset += 2

		// RFC 5492 Section 4: Capability Value is variable-length
		if offset+length > len(data) {
			return nil, &parseErrorWithData{err: ErrShortRead, data: append([]byte(nil), data[tlvStart:]...)}
		}

		capData := data[offset : offset+length]
		offset += length

		cap, err := parseCapability(code, capData)
		if err != nil {
			return nil, &parseErrorWithData{err: err, data: append([]byte(nil), data[tlvStart:offset]...)}
		}
		caps = append(caps, cap)
	}

	return caps, nil
}

// parseCapability parses a single capability by code.
//
// RFC 5492 Section 3: If a BGP speaker receives from its peer a capability
// that it does not itself support or recognize, it MUST ignore that capability.
func parseCapability(code Code, data []byte) (Capability, error) {
	switch code {
	case CodeMultiprotocol:
		return parseMultiprotocol(data)
	case CodeASN4:
		return parseASN4(data)
	case CodeRouteRefresh:
		return parseZeroLengthCapability(code, data, &RouteRefresh{})
	case CodeExtendedMessage:
		return parseZeroLengthCapability(code, data, &ExtendedMessage{})
	case CodeEnhancedRouteRefresh:
		return parseZeroLengthCapability(code, data, &EnhancedRouteRefresh{})
	case CodeBFDStrictMode:
		return parseZeroLengthCapability(code, data, &BFDStrictMode{})
	case CodeExtendedNextHop:
		return parseExtendedNextHop(data)
	case CodeAddPath:
		return parseAddPath(data)
	case CodeGracefulRestart:
		return parseGracefulRestart(data)
	case CodeFQDN:
		return parseFQDN(data)
	case CodePathsLimit:
		return parsePathsLimit(data)
	case CodeLinkLocalNextHop:
		return parseZeroLengthCapability(code, data, &LinkLocalNextHop{})
	case CodeRole, codeSoftwareVersion:
		// These named codes have no core decoder; preserve their opaque values.
		return &Unknown{code: code, Data: append([]byte{}, data...)}, nil
	default:
		// Capability codes are an open wire set.
		// RFC 5492 Section 3: "If a BGP speaker receives from its peer a capability
		// that it does not itself support or recognize, it MUST ignore that capability."
		// Preserve raw data for debugging/logging purposes.
		return &Unknown{code: code, Data: append([]byte{}, data...)}, nil
	}
}

func parseZeroLengthCapability(code Code, data []byte, cap Capability) (Capability, error) {
	// RFC 2918 Section 2, RFC 8654 Section 3, RFC 7313 Section 3.1 and
	// draft-ietf-idr-bgp-bfd-strict-mode Section 5 define these known
	// capabilities with Capability Length 0. Unknown capabilities remain
	// ignorable, but malformed known capability TLVs do not.
	if len(data) != 0 {
		return nil, fmt.Errorf("%w for %s: got %d, want 0", ErrInvalidLength, code, len(data))
	}
	return cap, nil
}

// Unknown represents a capability this package does not act on: one it has no
// decoder for, or one instance of a known code whose RFC says to ignore it
// (IsIgnored).
//
// RFC 5492 Section 3: Unrecognized capabilities are ignored but preserved
// for debugging/forwarding purposes.
type Unknown struct {
	code Code
	Data []byte

	// ignored marks an instance of a code this package does know. Its octets
	// are kept for display, and it counts as absent everywhere else.
	ignored bool
}

// IsIgnored reports whether c is an instance of a capability this package
// knows, received with a value its RFC tells the receiver to treat as not
// understood. Such an instance is not an advertisement of its code. A caller
// that asks what the peer advertised MUST skip it, and a caller that shows what
// the peer sent MUST NOT.
//
// A code with no decoder in this package answers false: a plugin may own it, so
// the core cannot say it was not understood.
func IsIgnored(c Capability) bool {
	unknown, ok := c.(*Unknown)
	return ok && unknown.ignored
}

func (u *Unknown) Code() Code { return u.code }

func (u *Unknown) Len() int { return 2 + len(u.Data) }

func (u *Unknown) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, u.code, len(u.Data))
	copy(buf[off+2:], u.Data)
	return u.Len()
}

// writeCapabilityTo writes a capability TLV header into buf at offset.
// Returns 2 (the header size). Caller writes value bytes after.
func writeCapabilityTo(buf []byte, off int, code Code, valueLen int) {
	buf[off] = byte(code)
	buf[off+1] = byte(valueLen) //nolint:gosec // Capability values are always <256 bytes
}

// Multiprotocol represents Multiprotocol Extensions capability (RFC 4760).
//
// RFC 4760 Section 8: The Capability Value field is defined as:
//
//	+-------+-------+-------+-------+
//	|      AFI      | Res.  | SAFI  |
//	+-------+-------+-------+-------+
//
// The Capability Code is 1 and Capability Length is 4.
type Multiprotocol struct {
	AFI  AFI
	SAFI SAFI
}

func (m *Multiprotocol) Code() Code { return CodeMultiprotocol }

func (m *Multiprotocol) Len() int { return 6 } // 2 header + 4 value

func (m *Multiprotocol) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeMultiprotocol, 4)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(m.AFI))
	buf[off+4] = 0 // RFC 4760 Section 8: Reserved
	buf[off+5] = byte(m.SAFI)
	return 6
}

// parseMultiprotocol parses a Multiprotocol Extensions capability.
//
// RFC 4760 Section 8: Capability Length is 4 bytes.
func parseMultiprotocol(data []byte) (*Multiprotocol, error) {
	if len(data) < 4 {
		return nil, ErrShortRead
	}
	if len(data) != 4 {
		return nil, ErrInvalidLength
	}
	return &Multiprotocol{
		AFI:  AFI(binary.BigEndian.Uint16(data[0:2])),
		SAFI: SAFI(data[3]), // RFC 4760 Section 8: Reserved byte at offset 2 is ignored
	}, nil
}

// ASN4 represents 4-Byte AS Number capability (RFC 6793).
//
// RFC 6793 Section 3: The capability code is 65 and length is 4.
// The Capability Value field contains the 4-octet AS number of the speaker.
//
// RFC 6793 Section 4.1: When a NEW BGP speaker processes an OPEN message
// from another NEW BGP speaker, it MUST use the AS number encoded in this
// capability in lieu of the "My Autonomous System" field of the OPEN message.
type ASN4 struct {
	ASN uint32
}

func (a *ASN4) Code() Code { return CodeASN4 }

func (a *ASN4) Len() int { return 6 } // 2 header + 4 value

func (a *ASN4) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeASN4, 4)
	binary.BigEndian.PutUint32(buf[off+2:], a.ASN)
	return 6
}

// parseASN4 parses a 4-Byte AS Number capability.
//
// RFC 6793 Section 3: Capability Length is 4 bytes.
func parseASN4(data []byte) (*ASN4, error) {
	if len(data) < 4 {
		return nil, ErrShortRead
	}
	if len(data) != 4 {
		return nil, ErrInvalidLength
	}
	return &ASN4{
		ASN: binary.BigEndian.Uint32(data),
	}, nil
}

// RouteRefresh represents Route Refresh capability (RFC 2918).
//
// RFC 2918 Section 2: Capability code 2 with Capability length 0.
// By advertising this capability, a BGP speaker conveys that it can
// receive and properly handle ROUTE-REFRESH messages.
type RouteRefresh struct{}

func (r *RouteRefresh) Code() Code { return CodeRouteRefresh }

func (r *RouteRefresh) Len() int { return 2 } // 2 header + 0 value

func (r *RouteRefresh) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeRouteRefresh, 0)
	return 2
}

// ExtendedMessage represents Extended Message capability (RFC 8654).
//
// RFC 8654 Section 3: Capability Code 6 with Capability Length 0.
// Allows BGP messages up to 65,535 octets (except OPEN and KEEPALIVE).
type ExtendedMessage struct{}

func (e *ExtendedMessage) Code() Code { return CodeExtendedMessage }

func (e *ExtendedMessage) Len() int { return 2 } // 2 header + 0 value

func (e *ExtendedMessage) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeExtendedMessage, 0)
	return 2
}

// EnhancedRouteRefresh represents Enhanced Route Refresh capability (RFC 7313).
//
// RFC 7313 Section 3.1: Capability Code 70 with Capability Length 0.
// Enables BoRR/EoRR markers for route refresh demarcation.
type EnhancedRouteRefresh struct{}

func (e *EnhancedRouteRefresh) Code() Code { return CodeEnhancedRouteRefresh }

func (e *EnhancedRouteRefresh) Len() int { return 2 } // 2 header + 0 value

func (e *EnhancedRouteRefresh) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeEnhancedRouteRefresh, 0)
	return 2
}

// BFDStrictMode represents the BFD Strict-Mode capability
// (draft-ietf-idr-bgp-bfd-strict-mode Section 5).
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 5: "Capability code: 74"
// and "Capability length: 0 octets".
//
// Advertising it says this speaker runs the strict-mode procedures of
// Section 8: the BGP session does not advance to OpenConfirm until the
// associated BFD session reaches the Up state. The peer that also
// advertises it makes the BfdStrictNegotiated session attribute TRUE
// (Section 6), and only then does either speaker wait.
type BFDStrictMode struct{}

func (b *BFDStrictMode) Code() Code { return CodeBFDStrictMode }

func (b *BFDStrictMode) Len() int { return 2 } // 2 header + 0 value

func (b *BFDStrictMode) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeBFDStrictMode, 0)
	return 2
}

// LinkLocalNextHop represents the Link-Local Next Hop capability
// (draft-ietf-idr-linklocal-capability Section 2).
//
// draft-ietf-idr-linklocal-capability Section 2: "The Link-Local Next Hop
// capability is a new BGP capability. Its Capability code is 77 and its
// Capability Length is 0."
//
// Advertising it says this speaker is willing to send and to receive an
// MP_REACH_NLRI Next Hop field holding one IPv6 Link-Local address in 16 octets.
// Section 2 scopes every procedure of Sections 3 to 6 to a session on which both
// speakers advertised it: "In this document, all procedures described are
// applicable only when the capability described herein has been successfully
// advertised by both BGP speakers; i.e., negotiated. When the capability has not
// been negotiated, the procedures in this document do not apply."
//
// The local side of that advertisement is declared by the llnh plugin
// (extractLLNHCapabilities, internal/component/bgp/plugins/llnh/llnh.go) for a
// peer whose config asks for it. Both OPENs are parsed back through
// parseCapability before Negotiate reads them (handleOpen,
// internal/component/bgp/reactor/session_handlers.go), so a capability this
// package types is seen as this type on both sides.
type LinkLocalNextHop struct{}

func (l *LinkLocalNextHop) Code() Code { return CodeLinkLocalNextHop }

func (l *LinkLocalNextHop) Len() int { return 2 } // 2 header + 0 value

func (l *LinkLocalNextHop) WriteTo(buf []byte, off int) int {
	writeCapabilityTo(buf, off, CodeLinkLocalNextHop, 0)
	return 2
}

// AddPathMode indicates send/receive capability for ADD-PATH.
//
// RFC 7911 Section 4: The Send/Receive field indicates whether the sender is
// able to receive (1), send (2), or both (3) multiple paths for the <AFI, SAFI>.
type AddPathMode uint8

// RFC 7911 Section 4: Send/Receive field values.
const (
	AddPathNone    AddPathMode = 0 // Not valid per RFC 7911
	AddPathReceive AddPathMode = 1 // RFC 7911: able to receive multiple paths
	AddPathSend    AddPathMode = 2 // RFC 7911: able to send multiple paths
	AddPathBoth    AddPathMode = 3 // RFC 7911: able to both send and receive
)

// Label returns the lowercase RFC 7911 ADD-PATH direction for display and JSON
// ("receive", "send", "send-receive"), or "" for AddPathNone and any unknown
// value so callers can skip it. ADD-PATH None is not a valid negotiated mode
// (RFC 7911), so it has no label. This is the single source of truth shared by
// the RS capability view and the format/decode capability display. It is
// deliberately not String(): an empty Stringer result would corrupt fmt/debug
// output for AddPathNone.
func (m AddPathMode) Label() string {
	switch m {
	case AddPathReceive:
		return "receive"
	case AddPathSend:
		return "send"
	case AddPathBoth:
		return "send-receive"
	case AddPathNone:
		return ""
	default: // ADD-PATH modes come from an open wire field; unknown modes have no label.
		return ""
	}
}

// defined reports whether m is a value RFC 7911 Section 4 gives a meaning: 1, 2
// or 3.
func (m AddPathMode) defined() bool {
	return m >= AddPathReceive && m <= AddPathBoth
}

// AddPathFamily describes ADD-PATH support for one AFI/SAFI.
//
// RFC 7911 Section 4: Each tuple is 4 octets: AFI (2) + SAFI (1) + Send/Receive (1).
type AddPathFamily struct {
	AFI  AFI
	SAFI SAFI
	Mode AddPathMode
}

// AddPath represents ADD-PATH capability (RFC 7911).
//
// RFC 7911 Section 4: Capability Code 69, variable length.
// The Capability Value consists of one or more <AFI, SAFI, Send/Receive> tuples.
type AddPath struct {
	Families []AddPathFamily
}

func (a *AddPath) Code() Code { return CodeAddPath }

func (a *AddPath) Len() int { return 2 + len(a.Families)*4 }

func (a *AddPath) WriteTo(buf []byte, off int) int {
	dataLen := len(a.Families) * 4
	writeCapabilityTo(buf, off, CodeAddPath, dataLen)
	for i, f := range a.Families {
		o := off + 2 + i*4
		binary.BigEndian.PutUint16(buf[o:], uint16(f.AFI))
		buf[o+2] = byte(f.SAFI)
		buf[o+3] = byte(f.Mode)
	}
	return 2 + dataLen
}

// parseAddPath parses an ADD-PATH capability.
//
// RFC 7911 Section 4: Capability value length must be a multiple of 4.
// Each tuple is <AFI(2), SAFI(1), Send/Receive(1)> where Send/Receive
// values are: 1 (Receive), 2 (Send), 3 (Both).
// RFC 7911 Section 4: "If any other value is received, then the capability
// SHOULD be treated as not understood and ignored [RFC5492]."
//
// The sentence names the capability and not the tuple, so one bad value makes
// the whole instance an ignored one (IsIgnored), its valid tuples included. The
// received octets are kept. Another instance in the same OPEN is judged on its
// own value.
func parseAddPath(data []byte) (Capability, error) {
	if len(data)%4 != 0 {
		return nil, ErrShortRead
	}
	for offset := 3; offset < len(data); offset += 4 {
		if !AddPathMode(data[offset]).defined() {
			return &Unknown{code: CodeAddPath, Data: append([]byte{}, data...), ignored: true}, nil
		}
	}

	families := make([]AddPathFamily, len(data)/4)
	for i := range families {
		offset := i * 4
		families[i] = AddPathFamily{
			AFI:  AFI(binary.BigEndian.Uint16(data[offset:])),
			SAFI: SAFI(data[offset+2]),
			Mode: AddPathMode(data[offset+3]),
		}
	}
	return &AddPath{Families: families}, nil
}

// GracefulRestartFamily describes GR support for one AFI/SAFI.
//
// RFC 4724 Section 3: Each <AFI, SAFI, Flags> tuple is 4 octets.
// The Forwarding State (F) bit indicates forwarding state was preserved.
type GracefulRestartFamily struct {
	AFI             AFI
	SAFI            SAFI
	ForwardingState bool // RFC 4724: Forwarding State (F) bit
}

// GracefulRestart represents Graceful Restart capability (RFC 4724).
//
// RFC 4724 Section 3: Capability Code 64, variable length.
// First 2 octets contain Restart Flags (4 bits) and Restart Time (12 bits).
// Followed by zero or more <AFI, SAFI, Flags> tuples (4 octets each).
//
//	+--------------------------------------------------+
//	| Restart Flags (4 bits) | Restart Time (12 bits) |
//	+--------------------------------------------------+
//	| AFI (16 bits)          | SAFI (8 bits)          |
//	+--------------------------------------------------+
//	| Flags for AFI/SAFI (8 bits)                      |
//	+--------------------------------------------------+
type GracefulRestart struct {
	RestartState bool   // RFC 4724: Restart State (R) bit - speaker is restarting
	RestartTime  uint16 // RFC 4724: Restart Time in seconds (12 bits, max 4095)
	Families     []GracefulRestartFamily
}

func (g *GracefulRestart) Code() Code { return CodeGracefulRestart }

func (g *GracefulRestart) Len() int { return 2 + 2 + len(g.Families)*4 }

func (g *GracefulRestart) WriteTo(buf []byte, off int) int {
	dataLen := 2 + len(g.Families)*4
	writeCapabilityTo(buf, off, CodeGracefulRestart, dataLen)

	val := g.RestartTime & 0x0FFF
	if g.RestartState {
		val |= 0x8000
	}
	binary.BigEndian.PutUint16(buf[off+2:], val)

	for i, f := range g.Families {
		o := off + 4 + i*4
		binary.BigEndian.PutUint16(buf[o:], uint16(f.AFI))
		buf[o+2] = byte(f.SAFI)
		if f.ForwardingState {
			buf[o+3] = 0x80
		} else {
			buf[o+3] = 0
		}
	}
	return 2 + dataLen
}

// parseGracefulRestart parses a Graceful Restart capability.
//
// RFC 4724 Section 3: Minimum length is 2 bytes (flags + restart time).
func parseGracefulRestart(data []byte) (*GracefulRestart, error) {
	if len(data) < 2 {
		return nil, ErrShortRead
	}

	// RFC 4724 Section 3: Parse restart flags and time
	flags := binary.BigEndian.Uint16(data[0:2])
	gr := &GracefulRestart{
		RestartState: (flags & 0x8000) != 0, // R bit
		RestartTime:  flags & 0x0FFF,        // 12-bit restart time
	}

	// RFC 4724 Section 3: Parse AFI/SAFI entries (4 bytes each)
	remaining := data[2:]
	if len(remaining)%4 != 0 {
		return nil, ErrShortRead
	}

	gr.Families = make([]GracefulRestartFamily, len(remaining)/4)
	for i := range gr.Families {
		offset := i * 4
		gr.Families[i] = GracefulRestartFamily{
			AFI:             AFI(binary.BigEndian.Uint16(remaining[offset:])),
			SAFI:            SAFI(remaining[offset+2]),
			ForwardingState: (remaining[offset+3] & 0x80) != 0, // F bit
		}
	}

	return gr, nil
}

// ExtendedNextHopFamily describes extended next-hop support for one AFI/SAFI.
//
// RFC 8950 Section 4: Each tuple is 6 octets encoding the NLRI AFI/SAFI
// and the Next Hop AFI that can be used for that NLRI type.
type ExtendedNextHopFamily struct {
	NLRIAFI    AFI  // AFI of NLRI
	NLRISAFI   SAFI // SAFI of NLRI (encoded as 16-bit per RFC 8950)
	NextHopAFI AFI  // AFI of next-hop (typically IPv6 for IPv4 NLRI)
}

// extendedNextHopTupleLen is the size of one <NLRI AFI, NLRI SAFI, Nexthop AFI>
// triple: three fields of 2 octets.
const extendedNextHopTupleLen = 6

// ExtendedNextHopTuple is one triple as the capability carries it. The NLRI SAFI
// has 2 octets there and 1 octet in every other place BGP names a family, so a
// received value can be one that no Family holds. Code that shows a received
// capability reads this type. Code that acts on a family reads
// ExtendedNextHopFamily.
type ExtendedNextHopTuple struct {
	NLRIAFI    AFI
	NLRISAFI   uint16
	NextHopAFI AFI
}

// namesFamily reports whether the NLRI SAFI fits the one octet a Family has for
// it.
func (t ExtendedNextHopTuple) namesFamily() bool { return t.NLRISAFI <= math.MaxUint8 }

// AppendNLRIFamily appends the name of the NLRI half to buf. A SAFI above 255 is
// written in full as "safi-N", the spelling of any SAFI with no registered name,
// so the tuple is never shown as the family its low octet would name.
func (t ExtendedNextHopTuple) AppendNLRIFamily(buf []byte) []byte {
	if t.namesFamily() {
		return Family{AFI: t.NLRIAFI, SAFI: SAFI(t.NLRISAFI)}.AppendTo(buf) //nolint:gosec // namesFamily bounds it to one octet
	}
	buf = t.NLRIAFI.AppendTo(buf)
	buf = append(buf, "/safi-"...)
	return strconv.AppendUint(buf, uint64(t.NLRISAFI), 10)
}

// DecodeExtendedNextHopTuples reads every triple of a Capability Value, in the
// order received. A Value that ends inside a triple returns ErrShortRead.
//
// RFC 8950 Section 4: "The Capability Value field has the following format:"
// followed by a list of triples of three 2-octet fields.
func DecodeExtendedNextHopTuples(value []byte) ([]ExtendedNextHopTuple, error) {
	if len(value)%extendedNextHopTupleLen != 0 {
		return nil, ErrShortRead
	}
	tuples := make([]ExtendedNextHopTuple, len(value)/extendedNextHopTupleLen)
	for i := range tuples {
		offset := i * extendedNextHopTupleLen
		tuples[i] = ExtendedNextHopTuple{
			NLRIAFI:    AFI(binary.BigEndian.Uint16(value[offset:])),
			NLRISAFI:   binary.BigEndian.Uint16(value[offset+2:]),
			NextHopAFI: AFI(binary.BigEndian.Uint16(value[offset+4:])),
		}
	}
	return tuples, nil
}

// ExtendedNextHop represents Extended Next Hop capability (RFC 8950).
//
// RFC 8950 Section 4: Capability Code 5, variable length.
// This capability allows advertising IPv4 NLRI with IPv6 next-hops,
// enabling IPv4 routing over IPv6-only infrastructure.
//
// Each tuple encodes: NLRI AFI (2) + NLRI SAFI (2) + Next Hop AFI (2) = 6 octets.
// Note: SAFI is encoded as 16 bits here, unlike RFC 4760 where it is 8 bits.
type ExtendedNextHop struct {
	// Families holds every tuple that names a family.
	Families []ExtendedNextHopFamily

	// received holds every tuple of a parsed capability, in wire order. It is
	// set only when one of them names no family (SAFI above 255), because
	// Families then lacks that tuple. Len, WriteTo and Tuples read it first:
	// RFC 5492 Section 5 returns a peer's capability in a NOTIFICATION as the
	// peer encoded it.
	received []ExtendedNextHopTuple
}

func (e *ExtendedNextHop) Code() Code { return CodeExtendedNextHop }

// tupleCount is the number of tuples the Capability Value holds.
func (e *ExtendedNextHop) tupleCount() int {
	if e.received != nil {
		return len(e.received)
	}
	return len(e.Families)
}

// tupleAt returns tuple i of the Capability Value, for i below tupleCount.
func (e *ExtendedNextHop) tupleAt(i int) ExtendedNextHopTuple {
	if e.received != nil {
		return e.received[i]
	}
	f := e.Families[i]
	return ExtendedNextHopTuple{NLRIAFI: f.NLRIAFI, NLRISAFI: uint16(f.NLRISAFI), NextHopAFI: f.NextHopAFI}
}

// Tuples returns every tuple of the capability in wire order, the ones that name
// no family included. It is for display: a caller that decides what the peer
// supports reads Families.
func (e *ExtendedNextHop) Tuples() []ExtendedNextHopTuple {
	tuples := make([]ExtendedNextHopTuple, e.tupleCount())
	for i := range tuples {
		tuples[i] = e.tupleAt(i)
	}
	return tuples
}

func (e *ExtendedNextHop) Len() int { return 2 + e.tupleCount()*extendedNextHopTupleLen }

// WriteTo writes the capability TLV.
//
// RFC 8950 Section 4: "The Capability Length field is set to a variable value
// that is the length of the Capability Value field (which follows)."
func (e *ExtendedNextHop) WriteTo(buf []byte, off int) int {
	count := e.tupleCount()
	dataLen := count * extendedNextHopTupleLen
	writeCapabilityTo(buf, off, CodeExtendedNextHop, dataLen)
	for i := range count {
		t := e.tupleAt(i)
		o := off + 2 + i*extendedNextHopTupleLen
		binary.BigEndian.PutUint16(buf[o:], uint16(t.NLRIAFI))
		binary.BigEndian.PutUint16(buf[o+2:], t.NLRISAFI)
		binary.BigEndian.PutUint16(buf[o+4:], uint16(t.NextHopAFI))
	}
	return 2 + dataLen
}

// parseExtendedNextHop parses an Extended Next Hop capability.
//
// RFC 8950 Section 4: "each triple <NLRI AFI, NLRI SAFI, Nexthop AFI> indicates
// that the NLRI of <NLRI AFI / NLRI SAFI> may be advertised with a next-hop
// address belonging to the network-layer protocol of Nexthop AFI."
//
// A triple whose NLRI SAFI is above 255 names no family MP_REACH_NLRI can carry.
// It is left out of Families and is not an error, so the triples beside it
// still count and the session stays up.
func parseExtendedNextHop(data []byte) (*ExtendedNextHop, error) {
	tuples, err := DecodeExtendedNextHopTuples(data)
	if err != nil {
		return nil, err
	}

	families := make([]ExtendedNextHopFamily, 0, len(tuples))
	for _, t := range tuples {
		if !t.namesFamily() {
			continue
		}
		families = append(families, ExtendedNextHopFamily{
			NLRIAFI:    t.NLRIAFI,
			NLRISAFI:   SAFI(t.NLRISAFI), //nolint:gosec // namesFamily bounds it to one octet
			NextHopAFI: t.NextHopAFI,
		})
	}
	if len(families) == len(tuples) {
		return &ExtendedNextHop{Families: families}, nil
	}
	return &ExtendedNextHop{Families: families, received: tuples}, nil
}

// FQDN represents the FQDN capability, code 73.
//
// The document is draft-walton-bgp-hostname-capability, which IANA names as the
// reference for capability code 73. It is NOT RFC 8516, which this file cited
// until 2026-08-30: RFC 8516 is the CoAP "Too Many Requests" response code and
// says nothing about BGP. The scoped config keys this type emits below have
// always spelled the draft, so the two disagreed inside one file.
// This capability advertises the fully qualified domain name (hostname
// and domain name) of the BGP speaker.
//
// Format: Hostname Length (1) + Hostname (variable) + Domain Length (1) + Domain (variable).
type FQDN struct {
	Hostname   string
	DomainName string
}

func (f *FQDN) Code() Code { return CodeFQDN }

func (f *FQDN) Len() int {
	return 2 + 1 + min(len(f.Hostname), 255) + 1 + min(len(f.DomainName), 255)
}

func (f *FQDN) WriteTo(buf []byte, off int) int {
	hostLen := min(len(f.Hostname), 255)
	domainLen := min(len(f.DomainName), 255)
	dataLen := 1 + hostLen + 1 + domainLen
	writeCapabilityTo(buf, off, CodeFQDN, dataLen)
	buf[off+2] = byte(hostLen)
	copy(buf[off+3:], f.Hostname[:hostLen])
	buf[off+3+hostLen] = byte(domainLen)
	copy(buf[off+4+hostLen:], f.DomainName[:domainLen])
	return 2 + dataLen
}

// parseFQDN parses an FQDN capability.
//
// The minimum length is 2 bytes, the two length fields with both values empty.
func parseFQDN(data []byte) (*FQDN, error) {
	if len(data) < 2 {
		return nil, ErrShortRead
	}

	hostLen := int(data[0])
	if len(data) < 1+hostLen+1 {
		return nil, ErrShortRead
	}

	hostname := string(data[1 : 1+hostLen])

	domainLen := int(data[1+hostLen])
	if len(data) < 2+hostLen+domainLen {
		return nil, ErrShortRead
	}
	if len(data) != 2+hostLen+domainLen {
		return nil, ErrInvalidLength
	}

	domainName := string(data[2+hostLen : 2+hostLen+domainLen])

	return &FQDN{
		Hostname:   hostname,
		DomainName: domainName,
	}, nil
}

// PathsLimitEntry describes path count limit for one AFI/SAFI.
//
// draft-abraitis-idr-addpath-paths-limit-04 Section 3: Each entry is 5 octets:
//
//	Offset  0       2      3       5
//	        +-------+------+-------+
//	        |  AFI  | SAFI | Limit |
//	        +-------+------+-------+
type PathsLimitEntry struct {
	AFI   AFI
	SAFI  SAFI
	Limit uint16
}

// PathsLimit represents PATHS-LIMIT capability (draft-abraitis-idr-addpath-paths-limit).
//
// draft-abraitis-idr-addpath-paths-limit Section 3: Capability Code 76, variable length.
// The receiver advertises the maximum number of paths it wants to receive per prefix,
// per address family. Only meaningful when ADD-PATH is also negotiated.
type PathsLimit struct {
	Entries []PathsLimitEntry
}

func (p *PathsLimit) Code() Code { return CodePathsLimit }

// Len includes the header for an empty capability, which communicates no limits
// (draft-abraitis-idr-addpath-paths-limit-04 Section 3).
func (p *PathsLimit) Len() int {
	return 2 + len(p.Entries)*5
}

func (p *PathsLimit) WriteTo(buf []byte, off int) int {
	dataLen := len(p.Entries) * 5
	writeCapabilityTo(buf, off, CodePathsLimit, dataLen)
	for i, e := range p.Entries {
		o := off + 2 + i*5
		binary.BigEndian.PutUint16(buf[o:], uint16(e.AFI))
		buf[o+2] = byte(e.SAFI)
		binary.BigEndian.PutUint16(buf[o+3:], e.Limit)
	}
	return 2 + dataLen
}

// parsePathsLimit parses a PATHS-LIMIT capability.
//
// draft-abraitis-idr-addpath-paths-limit Section 3: Capability value length
// must be a multiple of 5. Each entry is <AFI(2), SAFI(1), Max Paths(2)>.
// Entries with limit 0 are skipped. Duplicate AFI/SAFI: first entry wins.
func parsePathsLimit(data []byte) (*PathsLimit, error) {
	if len(data)%5 != 0 {
		return nil, ErrShortRead
	}

	seen := make(map[Family]bool)
	entries := make([]PathsLimitEntry, 0, len(data)/5)
	for i := 0; i+5 <= len(data); i += 5 {
		afi := AFI(binary.BigEndian.Uint16(data[i:]))
		safi := SAFI(data[i+2])
		limit := binary.BigEndian.Uint16(data[i+3:])

		f := Family{AFI: afi, SAFI: safi}
		if seen[f] {
			continue
		}
		seen[f] = true

		// draft-abraitis-idr-addpath-paths-limit-04 Section 3:
		// "If the received Paths Limit is zero (0), the tuple SHOULD be ignored."
		// It remains the first tuple, so later duplicates cannot replace it.
		if limit == 0 {
			continue
		}

		entries = append(entries, PathsLimitEntry{
			AFI:   afi,
			SAFI:  safi,
			Limit: limit,
		})
	}
	return &PathsLimit{Entries: entries}, nil
}
