// Design: docs/architecture/wire/nlri-flowspec.md — FlowSpec NLRI wire codec
// RFC: standards/rfc/short/rfc5575.md
// Detail: types_prefix.go — prefix component (Type 1-2) struct, constructors, parsing
// Detail: types_numeric.go — numeric/bitmask component (Types 3-13) struct, constructors, parsing
// Detail: types_vpn.go — FlowSpec VPN wrapper (SAFI 134) struct, methods, parsing
//
// Package flowspec implements the FlowSpec NLRI wire types and codec. The
// FlowSpec plugin (internal/component/bgp/plugins/nlri/flowspec) registers the
// families and owns config and text parsing; the RIB and the FlowSpec firewall
// read the codec here. This package registers nothing.
// RFC 8955: Dissemination of Flow Specification Rules (IPv4 FlowSpec)
// RFC 8956: Dissemination of Flow Specification Rules for IPv6
package flowspec

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// Type aliases for nlri types used by FlowSpec.
// This allows the flowspec package to be self-contained while reusing nlri definitions.
type (
	Family             = family.Family
	AFI                = family.AFI
	SAFI               = family.SAFI
	RouteDistinguisher = nlri.RouteDistinguisher
)

// Re-export type from nlri for RouteDistinguisher.
type RDType = nlri.RDType

// Re-export constants from nlri for local use.
const (
	AFIIPv4         = family.AFIIPv4
	AFIIPv6         = family.AFIIPv6
	SAFIFlowSpec    = family.SAFIFlowSpec
	SAFIFlowSpecVPN = family.SAFIFlowSpecVPN
	RDType0         = nlri.RDType0
	RDType1         = nlri.RDType1
	RDType2         = nlri.RDType2
)

// ParseRouteDistinguisher parses an 8-byte Route Distinguisher.
var ParseRouteDistinguisher = nlri.ParseRouteDistinguisher

// FlowSpec errors.
var (
	ErrFlowSpecTruncated       = errors.New("flowspec: truncated data")
	ErrFlowSpecInvalidType     = errors.New("flowspec: invalid component type")
	ErrFlowSpecInvalidOperator = errors.New("flowspec: invalid operator")
	ErrFlowSpecDuplicateType   = errors.New("flowspec: duplicate component type")
	ErrFlowSpecTypeOrder       = errors.New("flowspec: component type out of order")
)

// FlowComponentType identifies a FlowSpec component.
// RFC 8955 Section 4.2.2 defines the component types for IPv4 FlowSpec.
// RFC 8956 extends this for IPv6 (component type 13 - Flow Label).
type FlowComponentType uint8

// FlowSpec component types per RFC 8955 Section 4.2.2.
// Each component type defines a matching criterion for traffic classification.
// Components MUST follow strict type ordering by increasing numerical order
// (RFC 8955 Section 4.2).
const (
	FlowDestPrefix   FlowComponentType = 1  // Type 1: Destination Prefix (RFC 8955 Section 4.2.2.1)
	FlowSourcePrefix FlowComponentType = 2  // Type 2: Source Prefix (RFC 8955 Section 4.2.2.2)
	FlowIPProtocol   FlowComponentType = 3  // Type 3: IP Protocol (RFC 8955 Section 4.2.2.3)
	FlowPort         FlowComponentType = 4  // Type 4: Port (src or dst) (RFC 8955 Section 4.2.2.4)
	FlowDestPort     FlowComponentType = 5  // Type 5: Destination Port (RFC 8955 Section 4.2.2.5)
	FlowSourcePort   FlowComponentType = 6  // Type 6: Source Port (RFC 8955 Section 4.2.2.6)
	FlowICMPType     FlowComponentType = 7  // Type 7: ICMP Type (RFC 8955 Section 4.2.2.7)
	FlowICMPCode     FlowComponentType = 8  // Type 8: ICMP Code (RFC 8955 Section 4.2.2.8)
	FlowTCPFlags     FlowComponentType = 9  // Type 9: TCP Flags (RFC 8955 Section 4.2.2.9)
	FlowPacketLength FlowComponentType = 10 // Type 10: Packet Length (RFC 8955 Section 4.2.2.10)
	FlowDSCP         FlowComponentType = 11 // Type 11: DSCP (RFC 8955 Section 4.2.2.11)
	FlowFragment     FlowComponentType = 12 // Type 12: Fragment (RFC 8955 Section 4.2.2.12)
	FlowFlowLabel    FlowComponentType = 13 // Type 13: Flow Label - IPv6 only (RFC 8956)
)

// String returns the command-style component type name.
// These names match the API input syntax for round-trip compatibility.
func (t FlowComponentType) String() string {
	switch t {
	// A prefix component names its own family, so prefixComponent.String()
	// answers for these two and this method never has to guess. The type code
	// alone cannot tell an RFC 8955 prefix from an RFC 8956 one.
	case FlowDestPrefix:
		return KwDestinationIPv4
	case FlowSourcePrefix:
		return KwSourceIPv4
	case FlowIPProtocol:
		return KwProtocol
	case FlowPort:
		return KwPort
	case FlowDestPort:
		return KwDestPort
	case FlowSourcePort:
		return KwSourcePort
	case FlowICMPType:
		return KwICMPType
	case FlowICMPCode:
		return KwICMPCode
	case FlowTCPFlags:
		return KwTCPFlags
	case FlowPacketLength:
		return KwPacketLength
	case FlowDSCP:
		return KwDSCP
	case FlowFragment:
		return KwFragment
	case FlowFlowLabel:
		return KwFlowLabel
	default: // Wire and component-interface codes form an open set.
		var b textbuf.Buffer
		return b.Reset().Str("type(").Uint8(uint8(t)).Str(")").String()
	}
}

// FlowOperator represents the numeric operator byte in FlowSpec.
// RFC 8955 Section 4.2.1.1 defines the Numeric Operator (numeric_op) format:
//
//	  0   1   2   3   4   5   6   7
//	+---+---+---+---+---+---+---+---+
//	| e | a |  len  | 0 |lt |gt |eq |
//	+---+---+---+---+---+---+---+---+
//
// e (bit 0): end-of-list - set in the last {op, value} pair
// a (bit 1): AND bit - if unset, OR with previous; if set, AND with previous
// len (bits 2-3): value length as (1 << len): 1, 2, 4, or 8 octets
// bit 4: reserved, MUST be 0
// lt (bit 5): less-than comparison.
// gt (bit 6): greater-than comparison.
// eq (bit 7): equality comparison.
type FlowOperator byte

// Numeric operator flags per RFC 8955 Section 4.2.1.1.
// The lt, gt, eq bits can be combined per RFC 8955 Table 1:
//
//	lt=0 gt=0 eq=0: false (never matches)
//	lt=0 gt=0 eq=1: == (equal)
//	lt=0 gt=1 eq=0: > (greater than)
//	lt=0 gt=1 eq=1: >= (greater than or equal)
//	lt=1 gt=0 eq=0: < (less than)
//	lt=1 gt=0 eq=1: <= (less than or equal)
//	lt=1 gt=1 eq=0: != (not equal)
//	lt=1 gt=1 eq=1: true (always matches)
const (
	FlowOpEnd     FlowOperator = 0x80 // Bit 0: End of list marker
	FlowOpAnd     FlowOperator = 0x40 // Bit 1: AND with previous (vs OR)
	FlowOpLenMask FlowOperator = 0x30 // Bits 2-3: Length field (1<<len bytes)
	FlowOpLess    FlowOperator = 0x04 // Bit 5: Less than
	FlowOpGreater FlowOperator = 0x02 // Bit 6: Greater than
	FlowOpEqual   FlowOperator = 0x01 // Bit 7: Equal
	FlowOpNotEq   FlowOperator = 0x06 // LT | GT = Not equal (RFC 8955 Table 1)
)

// Bitmask operator flags per RFC 8955 Section 4.2.1.2.
// Used for TCP flags (Type 9) and Fragment (Type 12) components.
//
//	Byte format: [e][a][len][0][0][not][m]
//	- e, a, len: same as numeric operator (bits 0-3)
//	- not (bit 5): logical negation of operation
//	- m (bit 6): Match bit - exact match vs any-bit-set
//
// Match semantics:
//   - m=0: (data AND value) != 0 (any bit set)
//   - m=1: (data AND value) == value (exact match)
//   - not=1: logical negation of the above
const (
	FlowOpNot   FlowOperator = 0x02 // Bit 5: NOT operator (negate result)
	FlowOpMatch FlowOperator = 0x01 // Bit 6: Match operator (exact match vs any-bit-set)
)

// FlowMatch represents a single {operator, value} pair in a numeric component.
// RFC 8955 Section 4.2.1.1 defines the encoding as operator byte followed by value.
// Multiple FlowMatch entries form a logical expression evaluated left-to-right,
// where the AND operator has higher priority than OR.
type FlowMatch struct {
	Op    FlowOperator // Comparison operator bits (GT, LT, EQ combinations)
	And   bool         // AND with previous match (vs OR) - RFC 8955 Section 4.2.1.1 'a' bit
	Value uint64       // The value to match against packet field
}

// Fragment bitmask flags for FlowFragment component (Type 12).
// RFC 8955 Section 4.2.2.12 defines the fragment bitmask operand:
//
//	  0   1   2   3   4   5   6   7
//	+---+---+---+---+---+---+---+---+
//	| 0 | 0 | 0 | 0 |LF |FF |IsF|DF |
//	+---+---+---+---+---+---+---+---+
//
// DF (bit 0): Don't Fragment - match if IP Header Flags Bit-1 (DF) is 1.
// IsF (bit 1): Is a Fragment - match if Fragment Offset is not 0.
// FF (bit 2): First Fragment - match if Fragment Offset is 0 AND MF is 1.
// LF (bit 3): Last Fragment - match if Fragment Offset is not 0 AND MF is 0.
const (
	FlowFragDontFragment  FlowFragmentFlag = 0x01 // DF: Don't Fragment flag set
	FlowFragIsFragment    FlowFragmentFlag = 0x02 // IsF: Is a fragment (offset != 0)
	FlowFragFirstFragment FlowFragmentFlag = 0x04 // FF: First fragment (offset=0, MF=1)
	FlowFragLastFragment  FlowFragmentFlag = 0x08 // LF: Last fragment (offset!=0, MF=0)
)

// FlowFragmentFlag represents fragment matching flags per RFC 8955 Section 4.2.2.12.
type FlowFragmentFlag byte

// FlowComponent is the interface for FlowSpec components.
// Each component represents a matching criterion as defined in RFC 8955 Section 4.2.2.
type FlowComponent interface {
	Type() FlowComponentType
	Bytes() []byte
	// Len returns the wire-format length in bytes.
	Len() int
	// WriteTo writes the component to buf at offset, returning bytes written.
	WriteTo(buf []byte, off int) int
	String() string
}

// FlowSpec represents a FlowSpec NLRI per RFC 8955 Section 4.
// A FlowSpec is an n-tuple of matching criteria encoded as BGP NLRI.
// The NLRI format is defined in RFC 8955 Figure 1:
//
//	+-------------------------------+
//	|    length (0xnn or 0xfnnn)    |
//	+-------------------------------+
//	|    NLRI value   (variable)    |
//	+-------------------------------+
//
// AFI=1, SAFI=133 for IPv4 FlowSpec (RFC 8955 Section 4).
// AFI=2, SAFI=133 for IPv6 FlowSpec (RFC 8956).
type FlowSpec struct {
	family     Family
	components []FlowComponent
}

// NewFlowSpec creates a new FlowSpec NLRI.
func NewFlowSpec(fam Family) *FlowSpec {
	return &FlowSpec{
		family:     fam,
		components: make([]FlowComponent, 0, 4),
	}
}

// Family returns the address family.
func (f *FlowSpec) Family() Family {
	return f.family
}

// Components returns the FlowSpec components.
func (f *FlowSpec) Components() []FlowComponent {
	return f.components
}

// AddComponent adds a component to the FlowSpec. It returns an error when the
// component cannot stand beside the components already present.
//
// RFC 8955 Section 4.2: "A given component type MAY (exactly once) be present in
// the Flow Specification." A FlowSpec therefore holds at most one component of
// each type. A second component of a type already present is MERGED into that
// component rather than appended: two Type 4 components on the wire are malformed,
// while one Type 4 component whose operator list joins both groups states the same
// match and is what a peer accepts.
//
// Only a numeric or bitmask component (Types 3-13) carries an operator list. A
// second prefix component (Type 1 or 2) has no list to join, so it is refused
// rather than silently replacing or duplicating the prefix already present.
func (f *FlowSpec) AddComponent(c FlowComponent) error {
	if c == nil {
		return ErrFlowSpecInvalidType
	}
	if c.Type() == FlowFlowLabel {
		if f.family.AFI != AFIIPv6 {
			return ErrFlowSpecInvalidType
		}
	}
	if prefix, ok := c.(*prefixComponent); ok {
		if err := prefix.validate(f.family.AFI); err != nil {
			return err
		}
	}
	present := f.componentOfType(c.Type())
	if present == nil {
		f.components = append(f.components, c)
		return nil
	}

	target, ok := present.(*numericComponent)
	if !ok {
		return fmt.Errorf("%w: %s", ErrFlowSpecDuplicateType, c.Type())
	}
	source, ok := c.(*numericComponent)
	if !ok {
		return fmt.Errorf("%w: %s", ErrFlowSpecDuplicateType, c.Type())
	}

	target.mergeMatches(source)
	return nil
}

// componentOfType returns the component of type t already held, or nil when the
// type is absent. AddComponent keeps at most one component per type, so the first
// hit is the only one.
func (f *FlowSpec) componentOfType(t FlowComponentType) FlowComponent {
	for _, c := range f.components {
		if c.Type() == t {
			return c
		}
	}
	return nil
}

// ComponentBytes returns the wire-format encoding of components without length prefix.
// This is used for FlowSpec VPN where the VPN wrapper provides its own length.
// Components are sorted by type per RFC 8955 Section 4.2:
// "Components MUST follow strict type ordering by increasing numerical order.".
func (f *FlowSpec) ComponentBytes() []byte {
	data := make([]byte, f.componentLen())
	f.writeComponentsSorted(data, 0)
	return data
}

// Bytes returns the wire-format encoding (with length prefix).
// RFC 8955 Section 4.1 defines the length encoding:
// - If length < 240 (0xf0): single octet length.
// - If length >= 240: 2-octet extended length with high nibble 0xf.
//
// Example from RFC 8955: 239 -> 0xef (1 octet), 240 -> 0xf0f0 (2 octets).
func (f *FlowSpec) Bytes() []byte {
	buf := make([]byte, f.Len())
	f.WriteTo(buf, 0)
	return buf
}

// Len returns the length in bytes.
func (f *FlowSpec) Len() int {
	dataLen := f.componentLen()
	if dataLen < 240 {
		return 1 + dataLen
	}
	return 2 + dataLen
}

// PathID returns 0: a FlowSpec holds the NLRI alone, with no Path Identifier.
func (f *FlowSpec) PathID() uint32 {
	return 0
}

// HasAddPath returns false.
func (f *FlowSpec) HasAddPath() bool {
	return false
}

// SupportsAddPath returns false: this Go type carries no Path Identifier.
// RFC 8955 does not mention ADD-PATH and RFC 7911 excludes no family, so on a
// session that negotiated it for the family the sender MUST frame the
// identifier around this value, because WriteNLRI writes none for it.
func (f *FlowSpec) SupportsAddPath() bool {
	return false
}

// String returns command-style representation for API round-trip compatibility.
// Format: flow <component>+ where each component is "<type> <values>".
func (f *FlowSpec) String() string {
	if len(f.components) == 0 {
		return "flow"
	}
	parts := make([]string, len(f.components))
	for i, c := range f.components {
		parts[i] = c.String()
	}
	return "flow " + textbuf.Join(parts, " ")
}

// componentString returns just the components without the "flow" prefix.
// Used by FlowSpecVPN to embed components after the RD.
func (f *FlowSpec) componentString() string {
	if len(f.components) == 0 {
		return ""
	}
	parts := make([]string, len(f.components))
	for i, c := range f.components {
		parts[i] = c.String()
	}
	return textbuf.Join(parts, " ")
}

// ParseFlowSpec parses a FlowSpec from wire format per RFC 8955 Section 4.
// The NLRI consists of a length field followed by component data.
// ValidateFlowSpec refuses exactly what this refuses, without decoding.
func ParseFlowSpec(fam Family, data []byte) (*FlowSpec, error) {
	value, err := flowSpecValue(data)
	if err != nil {
		return nil, err
	}

	fs := NewFlowSpec(fam)
	if err := fs.parseComponents(value, fam); err != nil {
		return nil, err
	}

	return fs, nil
}

// flowSpecValue reads the length field that opens one FlowSpec NLRI and
// returns the value it frames. It allocates nothing.
//
// RFC 8955 Section 4.1: "If the NLRI length is smaller than 240 (0xf0 hex)
// octets, the length field can be encoded as a single octet." and "Otherwise,
// it is encoded as an extended-length 2-octet value in which the most
// significant nibble has the hex value 0xf."
func flowSpecValue(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, ErrFlowSpecTruncated
	}

	nlriLen := int(data[0])
	offset := 1
	if nlriLen >= 240 {
		// Extended length: high nibble is 0xf, extract 12-bit length
		if len(data) < 2 {
			return nil, ErrFlowSpecTruncated
		}
		nlriLen = int(data[0]&0x0F)<<8 | int(data[1])
		offset = 2
	}

	if len(data) < offset+nlriLen {
		return nil, ErrFlowSpecTruncated
	}
	return data[offset : offset+nlriLen], nil
}

// parseComponents parses the component list of an NLRI value into f.
//
// RFC 8955 Section 4.2: "An NLRI value not encoded as specified here ... is
// considered malformed and error handling according to Section 10 is
// performed." Section 10 defers to RFC 7606, and every error from this walk is
// that malformation. The receive path refuses it before this decode runs: the
// FlowSpec plugin's NLRI syntax rule walks the same checks through
// validateComponents and answers session reset (RFC 7606 Section 3 (j)), so a
// peer's UPDATE never reaches this parser with a malformed NLRI. A caller that
// parses bytes from elsewhere (a config, an API) gets the error back.
//
// The walk is bounded by len(data): every component consumes at least its type
// octet, so parseFlowComponent always shortens the remainder.
func (f *FlowSpec) parseComponents(data []byte, fam Family) error {
	previous := FlowComponentType(0)

	for len(data) > 0 {
		comp, rest, err := parseFlowComponent(data, fam)
		if err != nil {
			return err
		}
		if err := checkComponentOrder(previous, comp.Type()); err != nil {
			return err
		}

		previous = comp.Type()
		f.components = append(f.components, comp)
		data = rest
	}

	return nil
}

// checkComponentOrder refuses a component type that does not follow previous
// in strictly increasing order. It allocates only to report a refusal.
//
// RFC 8955 Section 4.2: "A specific packet is considered to match the Flow
// Specification when it matches the intersection (AND) of all the components
// present in the Flow Specification.  Components MUST follow strict type
// ordering by increasing numerical order.  A given component type MAY (exactly
// once) be present in the Flow Specification.  If present, it MUST precede any
// component of higher numeric type value."
//
// Strictly increasing types make one comparison against the previous type enough:
// an equal type is a repeat, and a lower type is out of order.
func checkComponentOrder(previous, current FlowComponentType) error {
	if current == previous {
		return fmt.Errorf("%w: %s", ErrFlowSpecDuplicateType, current)
	}
	if current < previous {
		return fmt.Errorf("%w: %s after %s", ErrFlowSpecTypeOrder, current, previous)
	}
	return nil
}

// componentClass names which parameter encoding a component type uses.
type componentClass uint8

const (
	componentClassUnspecified componentClass = iota // no encoding: the type is refused
	componentClassPrefix                            // Types 1-2: length and prefix
	componentClassNumeric                           // Types 3-13: {operator, value} list
)

// classifyComponent names the parameter encoding of the component that opens
// data. It is the single list of the component types Ze reads: parseFlowComponent
// decodes by it and validateComponents walks by it.
//
// RFC 8955 Section 4.2.2: "The encoding of each of the components begins
// with a type field (1 octet) followed by a variable length parameter.".
func classifyComponent(data []byte, fam Family) (FlowComponentType, componentClass, error) {
	if len(data) == 0 {
		return 0, componentClassUnspecified, ErrFlowSpecTruncated
	}

	compType := FlowComponentType(data[0])
	if compType == FlowFlowLabel {
		if fam.AFI != AFIIPv6 {
			return compType, componentClassUnspecified, ErrFlowSpecInvalidType
		}
	}

	switch compType {
	case FlowDestPrefix, FlowSourcePrefix:
		// Type 1-2: Prefix components (RFC 8955 Section 4.2.2.1-2)
		return compType, componentClassPrefix, nil
	case FlowIPProtocol, FlowPort, FlowDestPort, FlowSourcePort,
		FlowICMPType, FlowICMPCode, FlowTCPFlags, FlowPacketLength,
		FlowDSCP, FlowFragment, FlowFlowLabel:
		// Type 3-13: Numeric/bitmask components (RFC 8955 Section 4.2.2.3-12)
		return compType, componentClassNumeric, nil
	default: // The wire component registry is open; unknown codes remain rejected.
		// RFC 8955 Section 4.2: unknown component type is malformed NLRI
		return compType, componentClassUnspecified, ErrFlowSpecInvalidType
	}
}

// parseFlowComponent parses a single FlowSpec component.
func parseFlowComponent(data []byte, fam Family) (FlowComponent, []byte, error) {
	compType, class, err := classifyComponent(data, fam)
	if err != nil {
		return nil, nil, err
	}

	switch class {
	case componentClassPrefix:
		return parsePrefixComponent(compType, data[1:], fam)
	case componentClassNumeric:
		return parseNumericComponent(compType, data[1:], fam.AFI)
	case componentClassUnspecified:
		return nil, nil, ErrFlowSpecInvalidType
	}
	panic("BUG: classifyComponent returned an unnamed component class")
}

// componentLen returns total length of all components in wire format.
func (f *FlowSpec) componentLen() int {
	n := 0
	for _, c := range f.components {
		n += c.Len()
	}
	return n
}

// writeComponentsSorted writes components in type order (RFC 8955 requirement).
// Returns bytes written. Uses iteration over type IDs to avoid allocation.
//
// AddComponent and parseComponents both keep at most one component of each type,
// so this walk emits each type exactly once, which is what RFC 8955 Section 4.2
// requires of the list it produces.
func (f *FlowSpec) writeComponentsSorted(buf []byte, off int) int {
	pos := off
	// RFC 8955 Section 4.2: Components MUST follow strict type ordering
	// Iterate type IDs 1-13 to write in sorted order without allocating
	for typeID := FlowComponentType(1); typeID <= FlowFlowLabel; typeID++ {
		component := f.componentOfType(typeID)
		if component == nil {
			continue
		}
		if numeric, ok := component.(*numericComponent); ok {
			pos += numeric.writeToAFI(buf, pos, f.family.AFI)
		} else {
			pos += component.WriteTo(buf, pos)
		}
	}
	return pos - off
}

// WriteTo writes the FlowSpec NLRI directly to buf at offset (zero-alloc).
// RFC 8955 Section 4.1: Length encoding + sorted components.
func (f *FlowSpec) WriteTo(buf []byte, off int) int {
	pos := off

	// Calculate component data length
	dataLen := f.componentLen()

	// Write NLRI length prefix per RFC 8955 Section 4.1
	if dataLen < 240 {
		buf[pos] = byte(dataLen)
		pos++
	} else {
		// Extended length: 0xfnnn format
		buf[pos] = 0xF0 | byte(dataLen>>8)
		buf[pos+1] = byte(dataLen)
		pos += 2
	}

	// Write components in sorted order
	pos += f.writeComponentsSorted(buf, pos)

	return pos - off
}
