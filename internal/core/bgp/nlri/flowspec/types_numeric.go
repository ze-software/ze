// Design: docs/architecture/wire/nlri-flowspec.md — FlowSpec numeric/bitmask components
// RFC: standards/rfc/short/rfc5575.md
// Overview: types.go — core FlowSpec types, constants, and interface
// Related: types_prefix.go — prefix component implementations
// Related: types_vpn.go — FlowSpec VPN wrapper

package flowspec

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Numeric components (Types 3-12)
// RFC 8955 Section 4.2.2.3-12 defines numeric component types.
// These use the numeric_op operator format from Section 4.2.1.1.

type numericComponent struct {
	compType FlowComponentType
	matches  []FlowMatch
	wireData []byte // received operator bytes, retained for RFC 8955 binary precedence
}

func (c *numericComponent) Type() FlowComponentType { return c.compType }

// Matches returns the match conditions.
func (c *numericComponent) Matches() []FlowMatch { return c.matches }

// mergeMatches joins other's operator list onto c as a new OR group.
//
// RFC 8955 Section 4.2 allows one component of each type, so an OR of AND groups
// is ONE component whose operator list holds every group, not one component per
// group. Section 4.2.1.1 gives the AND bit of a group's leading operator no
// meaning ("In the first operator octet of a sequence, it MUST be encoded as
// unset"), so the first appended match starts a new OR group and its AND bit is
// cleared. The end-of-list bit is derived at encode time from the list length, so
// the merged list carries exactly one.
func (c *numericComponent) mergeMatches(other *numericComponent) {
	if len(other.matches) == 0 {
		return
	}

	joined := len(c.matches)
	c.wireData = nil
	c.matches = append(c.matches, other.matches...)
	c.matches[joined].And = false
}

// Values returns just the match values as a plain slice.
func (c *numericComponent) Values() []uint64 {
	vals := make([]uint64, len(c.matches))
	for i, m := range c.matches {
		vals[i] = m.Value
	}
	return vals
}

// Bytes returns the wire encoding per RFC 8955 Section 4.2.1.1.
// Format: <type (1 octet), [numeric_op, value]+>.
func (c *numericComponent) Bytes() []byte {
	data := make([]byte, c.Len())
	c.WriteTo(data, 0)
	return data
}

// String returns command-style format: "<type> <op><value>...".
// For bitmask types (TCP flags, Fragment), uses named flags instead of numbers.
// Example: "destination-port =80 =443" (80 OR 443), "destination-port
// >8080&<8088" (an AND range), "tcp-flags syn&ack" (SYN set AND ACK set) or
// "tcp-flags syn+ack" (one operand of two bits).
func (c *numericComponent) String() string {
	// Handle bitmask types specially
	if c.compType == FlowTCPFlags || c.compType == FlowFragment {
		return c.bitmaskString()
	}
	return c.numericString()
}

// numericString formats numeric components with operators.
// A term whose AND bit is set is joined to the one before it by "&", and the
// others follow a space, so `>=1024&<=65535 =80` reads (>=1024 AND <=65535) OR
// =80: the update text grammar reads it back to the same terms.
//
// Special case: protocol component uses a custom parser that accepts plain numeric
// values without operator prefix, so we output "protocol 6" not "protocol =6".
func (c *numericComponent) numericString() string {
	var b textbuf.Buffer
	b.Reset().Str(c.compType.String())
	for i, m := range c.matches {
		if m.And && i > 0 {
			b.Byte('&')
		} else {
			b.Byte(' ')
		}
		if c.compType != FlowIPProtocol {
			// Render only comparison bits after masking the operator framing flags.
			//exhaustive:ignore
			switch m.Op &^ (FlowOpEnd | FlowOpAnd | FlowOpLenMask) {
			case FlowOpGreater:
				b.Byte('>')
			case FlowOpLess:
				b.Byte('<')
			case FlowOpEqual:
				b.Byte('=')
			case FlowOpNotEq:
				b.Str("!=")
			case FlowOpGreater | FlowOpEqual:
				b.Str(">=")
			case FlowOpLess | FlowOpEqual:
				b.Str("<=")
			default:
				b.Byte('=')
			}
		}
		b.Uint(m.Value)
	}
	return b.String()
}

// bitmaskString formats TCP flags and Fragment components with named flags.
func (c *numericComponent) bitmaskString() string {
	var b textbuf.Buffer
	b.Reset().Str(c.compType.String())
	for i, m := range c.matches {
		b.Byte(' ')
		if m.And && i > 0 {
			b.Byte('&')
		}
		if m.Op&FlowOpNot != 0 {
			b.Byte('!')
		}
		if m.Op&FlowOpMatch != 0 {
			b.Byte('=')
		}
		if c.compType == FlowTCPFlags {
			b.Str(tcpFlagsToString(uint8(m.Value))) //nolint:gosec // TCP flags are 8-bit
		} else {
			b.Str(fragmentFlagsToString(FlowFragmentFlag(m.Value)))
		}
	}
	return b.String()
}

// bitmaskToString names every bit set in flags, lowest bit first, using the
// canonical name table the decoder also renders with. The order is the bit
// order, so the output is deterministic. It returns "0" when no bit is set.
//
// The eight bits are a fixed set, so the loop is bounded at eight iterations.
func bitmaskToString(flags uint8, names map[uint8]string) string {
	set := make([]string, 0, 8)
	for bit := uint8(0x01); ; bit <<= 1 {
		if flags&bit != 0 {
			if name, known := names[bit]; known {
				set = append(set, name)
			}
		}
		if bit == 0x80 {
			break
		}
	}
	if len(set) == 0 {
		return "0"
	}
	// "+" joins the bits of one operand; "&" would read back as AND-joined terms.
	return textbuf.Join(set, "+")
}

// tcpFlagsToString converts TCP flags byte to named flags.
// RFC 8955 Section 4.2.2.9: TCP flags are in order FIN, SYN, RST, PSH, ACK, URG, ECE, CWR.
func tcpFlagsToString(flags uint8) string {
	return bitmaskToString(flags, TCPFlagValueToNames)
}

// fragmentFlagsToString converts fragment flags to named flags.
// RFC 8955 Section 4.2.2.12: Fragment bitmask operand.
func fragmentFlagsToString(flags FlowFragmentFlag) string {
	return bitmaskToString(uint8(flags), FragmentFlagValueToNames)
}

// Len returns the wire-format length in bytes.
func (c *numericComponent) Len() int {
	if c.compType == FlowFragment {
		return 1 + 2*len(c.matches)
	}
	n := 1 // type byte
	for _, m := range c.matches {
		_, valueLen := operandWidth(c.compType, m.Value)
		n += 1 + int(valueLen) // operator byte, then the value
	}
	return n
}

// operandWidth returns the numeric_op len code and the value octets for one
// operand, the single width decision Len and writeToAFI share so the length
// they report and the bytes they write cannot disagree.
//
// Every other component takes the shortest width the value fits.
func operandWidth(compType FlowComponentType, value uint64) (lenCode, valueLen byte) {
	// RFC 8956 Section 3.7: "Type 13 component values SHOULD be encoded as
	// 4-octet quantities (numeric_op len=10)." A Flow Label is 20 bits, so
	// four octets always hold it.
	if compType == FlowFlowLabel && value <= 0xFFFFFFFF {
		return 2, 4
	}
	switch {
	case value <= 0xFF:
		return 0, 1
	case value <= 0xFFFF:
		return 1, 2
	case value <= 0xFFFFFFFF:
		return 2, 4
	default:
		return 3, 8
	}
}

// WriteTo writes the component directly to buf at offset.
// Returns bytes written.
func (c *numericComponent) WriteTo(buf []byte, off int) int {
	return c.writeToAFI(buf, off, AFIIPv4)
}

// writeToAFI applies the enclosing NLRI's fragment semantics without changing
// a component that may also be shared by another address family's rule.
func (c *numericComponent) writeToAFI(buf []byte, off int, afi AFI) int {
	pos := off
	buf[pos] = byte(c.compType)
	pos++

	for i, m := range c.matches {
		if c.compType == FlowFragment {
			// Both families require one octet. Remove reserved bits before
			// choosing its width, including IPv6's absent Don't Fragment bit.
			m.Value &= fragmentMask(afi)
		}
		lenCode, valueLen := operandWidth(c.compType, m.Value)

		// Build operator byte
		op := lenCode << 4
		// RFC 8955 Section 4.2.1.1: the first AND bit MUST be unset.
		if i > 0 && m.And {
			op |= byte(FlowOpAnd)
		}
		if i == len(c.matches)-1 {
			op |= byte(FlowOpEnd)
		}
		// RFC 8955 Sections 4.2.1.1-2: reserved bits MUST be zero on encoding.
		mask := FlowOperator(0x07)
		if c.compType == FlowTCPFlags || c.compType == FlowFragment {
			mask = 0x03
		}
		op |= byte(m.Op & mask)

		buf[pos] = op
		pos++

		// Encode value
		switch valueLen {
		case 1:
			buf[pos] = byte(m.Value)
			pos++
		case 2:
			buf[pos] = byte(m.Value >> 8)
			buf[pos+1] = byte(m.Value)
			pos += 2
		case 4:
			binary.BigEndian.PutUint32(buf[pos:], uint32(m.Value)) //nolint:gosec // Flowspec value size validated
			pos += 4
		case 8:
			binary.BigEndian.PutUint64(buf[pos:], m.Value)
			pos += 8
		}
	}

	return pos - off
}

func fragmentMask(afi AFI) uint64 {
	if afi == AFIIPv6 {
		// RFC 8956 Section 3.6: LF=8, FF=4, IsF=2; all other bits reserved.
		return 0x0e
	}
	return 0x0f
}

// CheckedWriteTo validates capacity before writing.
func (c *numericComponent) CheckedWriteTo(buf []byte, off int) (int, error) {
	needed := c.Len()
	if len(buf) < off+needed {
		return 0, wire.ErrBufferTooSmall
	}
	return c.WriteTo(buf, off), nil
}

// parseNumericComponent parses a numeric-type component (Types 3-12).
// RFC 8955 Section 4.2.1.1 defines the numeric operator format.
// The component consists of a list of {operator, value} pairs.
// Encoding: <type (1 octet), [numeric_op, value]+>.
//
// numericComponentEnd judges the list first, so the decode loop below reads
// only pairs it has already admitted.
func parseNumericComponent(t FlowComponentType, data []byte, afi AFI) (FlowComponent, []byte, error) {
	end, err := numericComponentEnd(t, data)
	if err != nil {
		return nil, nil, err
	}

	var matches []FlowMatch
	offset := 0

	for offset < end {
		op := FlowOperator(data[offset])
		offset++
		valueLen := numericValueOctets(op)

		// Read value in network byte order (big-endian)
		var value uint64
		for i := range valueLen {
			value = value<<8 | uint64(data[offset+i])
		}

		// RFC 8955 Sections 4.2.1.1-2: reserved bits MUST be ignored.
		mask := FlowOperator(0x07)
		if t == FlowTCPFlags || t == FlowFragment {
			mask = 0x03
		}
		compOp := op & mask
		if t == FlowFragment {
			// RFC 8955 Section 4.2.2.12 and RFC 8956 Section 3.6.
			value &= fragmentMask(afi)
		}

		matches = append(matches, FlowMatch{
			Op:    compOp,
			And:   len(matches) > 0 && op&FlowOpAnd != 0,
			Value: value,
		})
		offset += valueLen
	}

	return &numericComponent{compType: t, matches: matches, wireData: append([]byte(nil), data[:end]...)}, data[end:], nil
}

// numericValueOctets returns the value width an operator octet announces.
// RFC 8955 Section 4.2.1.1: "The length of the value field for this operator
// given as (1 << len).  This encodes 1 (len=00), 2 (len=01), 4 (len=10), and 8
// (len=11) octets."
func numericValueOctets(op FlowOperator) int {
	lenCode := (op & FlowOpLenMask) >> 4
	return 1 << lenCode
}

// numericComponentEnd checks the {operator, value} list of one numeric or
// bitmask component and returns the octets it occupies, through the pair that
// carries the end-of-list bit. It is the single statement of what such a list
// must hold: parseNumericComponent decodes what it admits, and
// validateComponents walks past it without decoding. It allocates nothing.
//
// The walk is bounded by len(data): every pair consumes its operator octet.
func numericComponentEnd(t FlowComponentType, data []byte) (int, error) {
	if len(data) == 0 {
		return 0, ErrFlowSpecTruncated
	}

	offset := 0
	for offset < len(data) {
		op := FlowOperator(data[offset])
		offset++

		valueLen := numericValueOctets(op)
		if (t == FlowTCPFlags && valueLen > 2) ||
			((t == FlowDSCP || t == FlowFragment) && valueLen != 1) {
			return 0, ErrFlowSpecTruncated
		}

		if offset+valueLen > len(data) {
			return 0, ErrFlowSpecTruncated
		}
		offset += valueLen

		// Check for end of list (RFC 8955: 'e' bit set in last pair)
		if op&FlowOpEnd != 0 {
			return offset, nil
		}
	}

	// A component without its terminating EOL bit is incomplete.
	return 0, ErrFlowSpecTruncated
}

// ============================================================================
// Component constructors
// ============================================================================

// NewFlowNumericComponent creates a numeric component with explicit matches.
// This is the general constructor for any numeric component type (3-12).
func NewFlowNumericComponent(compType FlowComponentType, matches []FlowMatch) FlowComponent {
	return &numericComponent{compType: compType, matches: matches}
}

// Helper to convert simple values to FlowMatch with equality operator.
//
//nolint:unused // Prepared for FlowSpec config parsing (not yet implemented)
func valuesToMatches(values []uint64, op FlowOperator) []FlowMatch {
	matches := make([]FlowMatch, len(values))
	for i, v := range values {
		matches[i] = FlowMatch{Op: op, Value: v}
	}
	return matches
}

// NewFlowIPProtocolComponent creates an IP protocol component (Type 3).
// RFC 8955 Section 4.2.2.3: Matches the IP protocol value octet.
// Values SHOULD be encoded as single octet (len=00).
func NewFlowIPProtocolComponent(protocols ...uint8) FlowComponent {
	matches := make([]FlowMatch, len(protocols))
	for i, p := range protocols {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(p)}
	}
	return &numericComponent{compType: FlowIPProtocol, matches: matches}
}

// NewFlowPortComponent creates a port component (Type 4).
// RFC 8955 Section 4.2.2.4: Matches source OR destination TCP/UDP ports.
// Values SHOULD be encoded as 1- or 2-octet quantities.
func NewFlowPortComponent(ports ...uint16) FlowComponent {
	matches := make([]FlowMatch, len(ports))
	for i, p := range ports {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(p)}
	}
	return &numericComponent{compType: FlowPort, matches: matches}
}

// NewFlowDestPortComponent creates a destination port component (Type 5).
// RFC 8955 Section 4.2.2.5: Matches the destination port of TCP/UDP.
// Values SHOULD be encoded as 1- or 2-octet quantities.
func NewFlowDestPortComponent(ports ...uint16) FlowComponent {
	matches := make([]FlowMatch, len(ports))
	for i, p := range ports {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(p)}
	}
	return &numericComponent{compType: FlowDestPort, matches: matches}
}

// NewFlowSourcePortComponent creates a source port component (Type 6).
// RFC 8955 Section 4.2.2.6: Matches the source port of TCP/UDP.
// Values SHOULD be encoded as 1- or 2-octet quantities.
func NewFlowSourcePortComponent(ports ...uint16) FlowComponent {
	matches := make([]FlowMatch, len(ports))
	for i, p := range ports {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(p)}
	}
	return &numericComponent{compType: FlowSourcePort, matches: matches}
}

// NewFlowICMPTypeComponent creates an ICMP type component (Type 7).
// RFC 8955 Section 4.2.2.7: Matches the type field of an ICMP packet.
// Values SHOULD be encoded as single octet (len=00).
// Only ICMP packets (IP protocol=1) can match when this component is present.
func NewFlowICMPTypeComponent(types ...uint8) FlowComponent {
	matches := make([]FlowMatch, len(types))
	for i, t := range types {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(t)}
	}
	return &numericComponent{compType: FlowICMPType, matches: matches}
}

// NewFlowICMPCodeComponent creates an ICMP code component (Type 8).
// RFC 8955 Section 4.2.2.8: Matches the code field of an ICMP packet.
// Values SHOULD be encoded as single octet (len=00).
// Only ICMP packets (IP protocol=1) can match when this component is present.
func NewFlowICMPCodeComponent(codes ...uint8) FlowComponent {
	matches := make([]FlowMatch, len(codes))
	for i, c := range codes {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(c)}
	}
	return &numericComponent{compType: FlowICMPCode, matches: matches}
}

// NewFlowTCPFlagsMatchComponent creates a TCP flags component with explicit matches.
// Allows specifying bitmask operator bits (NOT, Match) per RFC 8955 Section 4.2.1.2.
func NewFlowTCPFlagsMatchComponent(matchList []FlowMatch) FlowComponent {
	return &numericComponent{compType: FlowTCPFlags, matches: matchList}
}

// NewFlowDSCPComponent creates a DSCP component (Type 11).
// RFC 8955 Section 4.2.2.11: Matches the 6-bit DSCP field.
// Values MUST be encoded as single octet (len=00).
// The six least significant bits contain the DSCP value.
func NewFlowDSCPComponent(values ...uint8) FlowComponent {
	matches := make([]FlowMatch, len(values))
	for i, v := range values {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(v)}
	}
	return &numericComponent{compType: FlowDSCP, matches: matches}
}

// NewFlowFragmentComponent creates a fragment component (Type 12).
// RFC 8955 Section 4.2.2.12: Uses bitmask_op operator.
// Bitmask MUST be encoded as single octet (len=00).
// See FlowFragmentFlag constants for valid bitmask values.
func NewFlowFragmentComponent(flags ...FlowFragmentFlag) FlowComponent {
	matches := make([]FlowMatch, len(flags))
	for i, f := range flags {
		matches[i] = FlowMatch{Op: 0, Value: uint64(f)} // bitmask_op, not numeric_op
	}
	return &numericComponent{compType: FlowFragment, matches: matches}
}

// NewFlowFragmentMatchComponent creates a fragment component with explicit matches.
// Allows specifying bitmask operator bits (NOT, Match) per RFC 8955 Section 4.2.1.2.
func NewFlowFragmentMatchComponent(matchList []FlowMatch) FlowComponent {
	return &numericComponent{compType: FlowFragment, matches: matchList}
}

// NewFlowFlowLabelComponent creates a flow-label component (Type 13, IPv6 only).
// RFC 8956 defines this component for IPv6 FlowSpec.
// Flow-label is a 20-bit field encoded as uint32.
func NewFlowFlowLabelComponent(labels ...uint32) FlowComponent {
	matches := make([]FlowMatch, len(labels))
	for i, v := range labels {
		matches[i] = FlowMatch{Op: FlowOpEqual, Value: uint64(v)}
	}
	return &numericComponent{compType: FlowFlowLabel, matches: matches}
}
