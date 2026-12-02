// Design: docs/architecture/wire/nlri.md — MUP NLRI wire encoding from route commands
// RFC: standards/rfc/short/draft-ietf-bess-mup-safi.md — MUP SAFI wire format
// Related: config.go — MUP config route parser (uses EncodeNLRIHex)

package mup

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errRouteTypeRequiresValue  = errors.New("route-type requires value")
	errRdRequiresValue         = errors.New("rd requires value")
	errPrefixRequiresValue     = errors.New("prefix requires value")
	errAddressRequiresValue    = errors.New("address requires value")
	errTeidRequiresValue       = errors.New("teid requires value")
	errQfiRequiresValue        = errors.New("qfi requires value")
	errEndpointRequiresValue   = errors.New("endpoint requires value")
	errSourceRequiresValue     = errors.New("source requires value")
	errIpv6RequiresValue       = errors.New("ipv6 requires value")
	errRouteTypeRequiredForMup = errors.New("route-type required for MUP")
	errMissingMupCommand       = errors.New("missing MUP command")
	errMupIsdRequiresPrefix    = errors.New("MUP ISD requires prefix")
	errMupDsdRequiresAddress   = errors.New("MUP DSD requires address")
	errMupT1stRequiresPrefix   = errors.New("MUP T1ST requires prefix")
	errMupT1stRequiresTEID     = errors.New("MUP T1ST requires teid: the TEID is a mandatory 4-octet field, so add `teid <1-4294967295>`")
	errMupT1stTEIDZero         = errors.New("MUP T1ST teid 0 is malformed (draft-ietf-bess-mup-safi Section 3.1.3.1): use a value from 1 to 4294967295")
	errMupT1stRequiresEndpoint = errors.New("MUP T1ST requires endpoint: the Endpoint Address is mandatory, so add `endpoint <IPv4 or IPv6 address>`")
	errMupT2stRequiresAddress  = errors.New("MUP T2ST requires address")
	errTeidValue               = errors.New("teid value is not a 32-bit unsigned integer")
	errTeidBits                = errors.New("teid bit length is not an integer from 0 to 32")
)

// mupParsed holds parsed route-type fields and computed data size.
// Populated by parse*Fields, consumed by write*Data. No allocation.
type mupParsed struct {
	prefix   netip.Prefix
	addr     netip.Addr
	ep       netip.Addr
	src      netip.Addr
	teid     uint32
	teidBits int
	qfi      uint8
	dataSize int
}

// EncodeNLRIHex encodes MUP NLRI from CLI-style args and returns uppercase hex.
// Args format: ["route-type", "mup-isd", "rd", "100:100", "prefix", "10.0.0.0/24"]
// For T1ST: ["route-type", "mup-t1st", "rd", "...", "prefix", "...", "teid", "12345", "qfi", "1", "endpoint", "1.2.3.4"]
// For T2ST: ["route-type", "mup-t2st", "rd", "...", "address", "1.2.3.4", "teid", "1234/32"]
// The "ipv6" arg controls AFI selection: ["ipv6", "true"] means AFI=IPv6.
// This implements the InProcessNLRIEncoder signature for the plugin registry.
func EncodeNLRIHex(family string, args []string) (string, error) {
	isIPv6 := strings.HasPrefix(family, "ipv6/")

	// Parse CLI-style args into MUPRouteSpec fields
	spec := bgptypes.MUPRouteSpec{IsIPv6: isIPv6}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case kwRouteType:
			i++
			if i >= len(args) {
				return "", errRouteTypeRequiresValue
			}
			spec.RouteType = args[i]
		case "rd":
			i++
			if i >= len(args) {
				return "", errRdRequiresValue
			}
			spec.RD = args[i]
		case "prefix":
			i++
			if i >= len(args) {
				return "", errPrefixRequiresValue
			}
			spec.Prefix = args[i]
		case "address":
			i++
			if i >= len(args) {
				return "", errAddressRequiresValue
			}
			spec.Address = args[i]
		case "teid":
			i++
			if i >= len(args) {
				return "", errTeidRequiresValue
			}
			spec.TEID = args[i]
		case "qfi":
			i++
			if i >= len(args) {
				return "", errQfiRequiresValue
			}
			v, err := strconv.ParseUint(args[i], 10, 8)
			if err != nil {
				return "", fmt.Errorf("invalid qfi: %w", err)
			}
			spec.QFI = uint8(v) //nolint:gosec // validated by ParseUint with bitSize 8
		case "endpoint":
			i++
			if i >= len(args) {
				return "", errEndpointRequiresValue
			}
			spec.Endpoint = args[i]
		case "source":
			i++
			if i >= len(args) {
				return "", errSourceRequiresValue
			}
			spec.Source = args[i]
		case "ipv6":
			i++
			if i >= len(args) {
				return "", errIpv6RequiresValue
			}
			spec.IsIPv6 = args[i] == "true"
		default:
			return "", fmt.Errorf("unknown MUP keyword: %s", args[i])
		}
	}

	if spec.RouteType == "" {
		return "", errRouteTypeRequiredForMup
	}

	// MUP NLRIs are small (max ~68 bytes for T1ST with IPv6).
	var buf [128]byte
	n, err := writeMUPNLRI(buf[:], 0, spec)
	if err != nil {
		return "", err
	}

	return textbuf.StringHexUpper(buf[:n]), nil
}

// EncodeRoute encodes a MUP route command into UPDATE body bytes and NLRI bytes.
// This implements the InProcessRouteEncoder signature for the plugin registry.
func EncodeRoute(routeCmd, family string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error) {
	isIPv6 := strings.HasPrefix(family, "ipv6/")
	ub := message.GetUpdateBuilder(localAS, isIBGP, asn4, addPath)
	defer message.PutUpdateBuilder(ub)

	// Parse route command
	args := strings.Fields(routeCmd)
	if len(args) < 1 {
		return nil, nil, errMissingMupCommand
	}

	// Parse using API parser
	parsed, err := route.ParseMUPArgs(args, isIPv6)
	if err != nil {
		return nil, nil, fmt.Errorf("parse error: %w", err)
	}

	// Build MUP NLRI — small (max ~68 bytes), stack array is sufficient.
	var buf [128]byte
	n, err := writeMUPNLRI(buf[:], 0, parsed)
	if err != nil {
		return nil, nil, fmt.Errorf("build NLRI: %w", err)
	}

	// Own copy for the return value.
	nlriBytes := make([]byte, n)
	copy(nlriBytes, buf[:n])

	// Parse next-hop
	var nextHop netip.Addr
	if parsed.NextHop != "" {
		nextHop, err = netip.ParseAddr(parsed.NextHop)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid next-hop: %w", err)
		}
	}

	// Build UPDATE via the generic plugin builder. MUP is AFI 1/2, SAFI 85.
	// No NEXT_HOP (code 3): the next hop rides in MP_REACH_NLRI alone.
	// RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other than the
	// one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP
	// attribute."
	afi := uint16(1)
	if isIPv6 {
		afi = 2
	}
	// RFC 7911 Section 3. The route command names no path, so the Path
	// Identifier is 0, as `ze bgp encode -i` gives a unicast route
	// (cli/encode.go encodeUnicastRoute).
	nlriBytes = message.PluginNLRI(nlriBytes, 0, addPath)
	params := message.PluginParams{
		AFI:          afi,
		SAFI:         85,
		IsIPv6:       isIPv6,
		NLRI:         nlriBytes,
		NextHop:      nextHop,
		MapV4NextHop: true,
	}
	update := ub.BuildPlugin(params)
	if update == nil {
		return nil, nil, message.ErrUnicastNextHopUnusable
	}
	updateBody := message.PackTo(update, nil)

	return updateBody, nlriBytes, nil
}

// writeMUPNLRI writes the complete MUP NLRI into buf at off.
// Returns (bytes written, route type code, error).
// No allocation — writes into caller-provided buffer.
func writeMUPNLRI(buf []byte, off int, spec bgptypes.MUPRouteSpec) (int, error) {
	routeType, err := parseMUPRouteType(spec.RouteType)
	if err != nil {
		return 0, err
	}

	// Parse RD.
	var rd RouteDistinguisher
	rdSize := 0
	if spec.RD != "" {
		parsed, rdErr := ParseRDString(spec.RD)
		if rdErr != nil {
			return 0, fmt.Errorf("invalid RD %q: %w", spec.RD, rdErr)
		}
		rd = parsed
		rdSize = 8
	}

	// Parse route-type fields and compute data size.
	var fields mupParsed
	switch routeType {
	case MUPISD:
		fields, err = parseISDFields(spec)
	case MUPDSD:
		fields, err = parseDSDFields(spec)
	case MUPT1ST:
		fields, err = parseT1STFields(spec)
	case MUPT2ST:
		fields, err = parseT2STFields(spec)
	default:
		panic("BUG: invalid parsed MUP route type")
	}
	if err != nil {
		return 0, err
	}

	// Write MUP header: arch(1) + routeType(2) + dataLength(1).
	pos := off
	buf[pos] = byte(MUPArch3GPP5G)
	binary.BigEndian.PutUint16(buf[pos+1:], uint16(routeType))
	buf[pos+3] = byte(rdSize + fields.dataSize) //nolint:gosec // max ~64, fits byte
	pos += 4

	// Write RD.
	if rdSize > 0 {
		pos += rd.WriteTo(buf, pos)
	}

	// Write route-type data.
	switch routeType {
	case MUPISD:
		pos += writeISDData(buf, pos, fields)
	case MUPDSD:
		pos += writeDSDData(buf, pos, fields)
	case MUPT1ST:
		pos += writeT1STData(buf, pos, fields)
	case MUPT2ST:
		pos += writeT2STData(buf, pos, fields)
	default:
		panic("BUG: invalid parsed MUP route type")
	}

	return pos - off, nil
}

// parseMUPRouteType converts route type string to MUPRouteType.
func parseMUPRouteType(s string) (MUPRouteType, error) {
	switch s {
	case route.MUPRouteTypeISD:
		return MUPISD, nil
	case route.MUPRouteTypeDSD:
		return MUPDSD, nil
	case route.MUPRouteTypeT1ST:
		return MUPT1ST, nil
	case route.MUPRouteTypeT2ST:
		return MUPT2ST, nil
	}
	return 0, fmt.Errorf("unknown MUP route type: %s", s)
}

// --- Parse functions: validate inputs, compute sizes, no allocation ---

// parseISDFields validates and computes size for ISD route type.
func parseISDFields(spec bgptypes.MUPRouteSpec) (mupParsed, error) {
	if spec.Prefix == "" {
		return mupParsed{}, errMupIsdRequiresPrefix
	}
	prefix, err := netip.ParsePrefix(spec.Prefix)
	if err != nil {
		return mupParsed{}, fmt.Errorf("invalid ISD prefix %q: %w", spec.Prefix, err)
	}
	return mupParsed{prefix: prefix, dataSize: MUPPrefixLen(prefix)}, nil
}

// parseDSDFields validates and computes size for DSD route type.
func parseDSDFields(spec bgptypes.MUPRouteSpec) (mupParsed, error) {
	if spec.Address == "" {
		return mupParsed{}, errMupDsdRequiresAddress
	}
	addr, err := netip.ParseAddr(spec.Address)
	if err != nil {
		return mupParsed{}, fmt.Errorf("invalid DSD address %q: %w", spec.Address, err)
	}
	return mupParsed{addr: addr, dataSize: addrByteLen(addr)}, nil
}

// parseT1STFields validates and computes size for T1ST route type.
func parseT1STFields(spec bgptypes.MUPRouteSpec) (mupParsed, error) {
	if spec.Prefix == "" {
		return mupParsed{}, errMupT1stRequiresPrefix
	}
	prefix, err := netip.ParsePrefix(spec.Prefix)
	if err != nil {
		return mupParsed{}, fmt.Errorf("invalid T1ST prefix %q: %w", spec.Prefix, err)
	}

	var f mupParsed
	f.prefix = prefix
	f.qfi = spec.QFI

	if spec.Endpoint != "" {
		f.ep, err = netip.ParseAddr(spec.Endpoint)
		if err != nil {
			return mupParsed{}, fmt.Errorf("invalid T1ST endpoint %q: %w", spec.Endpoint, err)
		}
	}
	if spec.Source != "" {
		f.src, err = netip.ParseAddr(spec.Source)
		if err != nil {
			return mupParsed{}, fmt.Errorf("invalid T1ST source %q: %w", spec.Source, err)
		}
	}

	f.teid, f.teidBits, err = parseTEIDWithBits(spec.TEID)
	if err != nil {
		return mupParsed{}, err
	}
	// A T1ST Ze originates must be one its own ParseMUP accepts, or a Ze
	// receiver treats it as withdrawn. The three refusals below are the
	// mandatory fields a route without `teid` or `endpoint` would leave out.
	//
	// draft-ietf-bess-mup-safi Section 3.1.3.1: "The TEID has a fixed length of
	// 4 octets.  The TEID value of 0 is considered as an invalid and a malformed
	// TEID."
	if f.teidBits == 0 {
		return mupParsed{}, errMupT1stRequiresTEID
	}
	if f.teid == 0 {
		return mupParsed{}, errMupT1stTEIDZero
	}
	// draft-ietf-bess-mup-safi Section 3.1.3.1: "Endpoint Address field contains
	// of an IPv4 address, then the value of the Endpoint Address Length field is
	// 32.  If the Endpoint Address field contains of an IPv6 Address, then the
	// value of the Endpoint Address Length field is 128.  Any other value is
	// considered as an invalid and a malformed Endpoint Address."
	if !f.ep.IsValid() {
		return mupParsed{}, errMupT1stRequiresEndpoint
	}

	// Compute data size: prefix + TEID(4) + QFI(1) + endpoint + source.
	size := MUPPrefixLen(prefix)
	size += 4
	size++                        // QFI
	size += 1 + addrByteLen(f.ep) // length byte + address
	size++                        // Source Address Length, 0 when no source is carried
	if f.src.IsValid() {
		size += addrByteLen(f.src)
	}
	f.dataSize = size

	return f, nil
}

// parseT2STFields validates and computes size for T2ST route type.
func parseT2STFields(spec bgptypes.MUPRouteSpec) (mupParsed, error) {
	if spec.Address == "" {
		return mupParsed{}, errMupT2stRequiresAddress
	}
	ep, err := netip.ParseAddr(spec.Address)
	if err != nil {
		return mupParsed{}, fmt.Errorf("invalid T2ST endpoint %q: %w", spec.Address, err)
	}
	teid, bits, err := parseTEIDWithBits(spec.TEID)
	if err != nil {
		return mupParsed{}, err
	}
	return mupParsed{
		ep:       ep,
		teid:     teid,
		teidBits: bits,
		dataSize: 1 + addrByteLen(ep) + tEIDFieldLen(bits),
	}, nil
}

// --- Write functions: write into caller-provided buffer, no allocation ---

// writeISDData writes ISD route-type data into buf at off. Returns bytes written.
func writeISDData(buf []byte, off int, f mupParsed) int {
	WriteMUPPrefix(buf, off, f.prefix)
	return MUPPrefixLen(f.prefix)
}

// writeDSDData writes DSD route-type data into buf at off. Returns bytes written.
func writeDSDData(buf []byte, off int, f mupParsed) int {
	return writeAddr(buf, off, f.addr)
}

// writeT1STData writes T1ST route-type data into buf at off. Returns bytes written.
func writeT1STData(buf []byte, off int, f mupParsed) int {
	pos := off

	WriteMUPPrefix(buf, pos, f.prefix)
	pos += MUPPrefixLen(f.prefix)

	// parseT1STFields refuses a T1ST with no TEID or no endpoint, so both
	// mandatory fields are always written.
	binary.BigEndian.PutUint32(buf[pos:], f.teid)
	pos += 4

	buf[pos] = f.qfi
	pos++

	epLen := addrByteLen(f.ep)
	buf[pos] = byte(epLen * 8) //nolint:gosec // epLen is 4 or 16
	pos++
	pos += writeAddr(buf, pos, f.ep)

	// draft-ietf-bess-mup-safi Section 3.1.3.1: "Source Address Length is 0
	// bytes then the Source address is not carried within the NLRI." The
	// length octet itself is mandatory: the TLV rule counts the remaining
	// octets from "the offset of the end of the Source Address".
	if !f.src.IsValid() {
		buf[pos] = 0
		pos++
		return pos - off
	}
	srcLen := addrByteLen(f.src)
	buf[pos] = byte(srcLen * 8) //nolint:gosec // srcLen is 4 or 16
	pos++
	pos += writeAddr(buf, pos, f.src)

	return pos - off
}

// writeT2STData writes T2ST route-type data into buf at off. Returns bytes written.
func writeT2STData(buf []byte, off int, f mupParsed) int {
	pos := off
	epLen := addrByteLen(f.ep)
	buf[pos] = byte(epLen*8 + f.teidBits) //nolint:gosec // epLen is 4 or 16, bits <= 32
	pos++
	pos += writeAddr(buf, pos, f.ep)
	writeTEIDWithBits(buf, pos, f.teid, f.teidBits)
	pos += tEIDFieldLen(f.teidBits)
	return pos - off
}

// parseTEIDWithBits parses a TEID string "value/bits" into numeric TEID and bit length.
// If no bit specifier, defaults to 32 bits. Empty string returns (0, 0, nil).
//
// A value or a bit length that does not parse is refused, never read as zero or as the
// 32-bit default, so an operator typo cannot change the route ze advertises.
func parseTEIDWithBits(s string) (uint32, int, error) {
	if s == "" {
		return 0, 0, nil
	}
	valueText, bitsText, hasBits := strings.Cut(s, "/")
	v, err := strconv.ParseUint(valueText, 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %q", errTeidValue, s)
	}
	if !hasBits {
		return uint32(v), 32, nil //nolint:gosec // validated by ParseUint with bitSize 32
	}
	bits, err := strconv.Atoi(bitsText)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %q", errTeidBits, s)
	}
	// draft-ietf-bess-mup-safi Section 3.1.4.1: "The maximum length of TEID is 4 octets."
	// and "The Endpoint Length MUST NOT extend beyond the TEID field." The T2ST Endpoint
	// Length is the address bits plus these bits, so a bit length past 32 would make the
	// Endpoint Length extend beyond the TEID field.
	if bits < 0 {
		return 0, 0, fmt.Errorf("%w: %q", errTeidBits, s)
	}
	if bits > 32 {
		return 0, 0, fmt.Errorf("%w: %q", errTeidBits, s)
	}
	return uint32(v), bits, nil //nolint:gosec // validated by ParseUint with bitSize 32
}

// writeTEIDWithBits writes TEID with the specified bit length into buf at off.
func writeTEIDWithBits(buf []byte, off int, teid uint32, bits int) {
	if bits <= 0 {
		return
	}
	byteLen := (bits + 7) / 8
	for i := range byteLen {
		shift := (byteLen - 1 - i) * 8
		buf[off+i] = byte(teid >> shift) //nolint:gosec // shift is bounded by byteLen
	}
}
