// Design: docs/architecture/wire/nlri-flowspec.md — FlowSpec VPN (SAFI 134)
// RFC: standards/rfc/short/rfc5575.md
// Overview: types.go — core FlowSpec types, constants, and interface
// Related: types_prefix.go — prefix component implementations
// Related: types_numeric.go — numeric/bitmask component implementations

package flowspec

// ============================================================================
// FlowSpec VPN (RFC 8955 Section 8, SAFI 134)
// ============================================================================

// FlowSpecVPN wraps FlowSpec with a Route Distinguisher for VPN use.
// RFC 8955 Section 8 defines the VPNv4 Flow Specification (AFI=1, SAFI=134).
// The NLRI format per RFC 8955 Figure 7:
//
//	+--------------------------------+
//	| length (0xnn or 0xfnnn)        |
//	+--------------------------------+
//	| Route Distinguisher (8 octets) |
//	+--------------------------------+
//	|    NLRI value  (variable)      |
//	+--------------------------------+
type FlowSpecVPN struct {
	rd       RouteDistinguisher
	flowSpec *FlowSpec
}

// NewFlowSpecVPN creates a new FlowSpec VPN NLRI (SAFI 134).
// RFC 8955 Section 8: "This document defines an additional BGP NLRI type
// (AFI=1, SAFI=134) value, which can be used to propagate Flow Specification
// in a BGP/MPLS VPN environment.".
func NewFlowSpecVPN(fam Family, rd RouteDistinguisher) *FlowSpecVPN {
	// Convert SAFI to FlowSpecVPN if needed
	fsFamily := fam
	if fam.SAFI == SAFIFlowSpecVPN {
		fsFamily = Family{AFI: fam.AFI, SAFI: SAFIFlowSpec}
	}
	return &FlowSpecVPN{
		rd:       rd,
		flowSpec: NewFlowSpec(fsFamily),
	}
}

// Family returns the address family (with SAFI 134).
func (f *FlowSpecVPN) Family() Family {
	return Family{AFI: f.flowSpec.family.AFI, SAFI: SAFIFlowSpecVPN}
}

// RD returns the Route Distinguisher.
func (f *FlowSpecVPN) RD() RouteDistinguisher {
	return f.rd
}

// FlowSpec returns the underlying FlowSpec.
func (f *FlowSpecVPN) FlowSpec() *FlowSpec {
	return f.flowSpec
}

// AddComponent adds a component to the wrapped FlowSpec. It returns an error when
// the component cannot stand beside the components already present. See
// FlowSpec.AddComponent for the RFC 8955 Section 4.2 rule it enforces.
func (f *FlowSpecVPN) AddComponent(c FlowComponent) error {
	return f.flowSpec.AddComponent(c)
}

// Components returns the FlowSpec components.
func (f *FlowSpecVPN) Components() []FlowComponent {
	return f.flowSpec.Components()
}

// Bytes returns the wire-format encoding per RFC 8955 Section 8.
// Format: Length (1-2 bytes) + RD (8 bytes) + FlowSpec components.
// RFC 8955 Section 8: "The NLRI length field shall include both the
// 8 octets of the Route Distinguisher as well as the subsequent
// Flow Specification NLRI value.".
func (f *FlowSpecVPN) Bytes() []byte {
	buf := make([]byte, f.Len())
	f.WriteTo(buf, 0)
	return buf
}

// Len returns the length in bytes.
func (f *FlowSpecVPN) Len() int {
	payloadLen := 8 + f.flowSpec.componentLen()
	if payloadLen < 240 {
		return 1 + payloadLen
	}
	return 2 + payloadLen
}

// PathID returns 0: a FlowSpecVPN holds the NLRI alone, with no Path Identifier.
func (f *FlowSpecVPN) PathID() uint32 {
	return 0
}

// HasAddPath returns false.
func (f *FlowSpecVPN) HasAddPath() bool {
	return false
}

// SupportsAddPath returns false: this Go type carries no Path Identifier.
// RFC 8955 does not mention ADD-PATH and RFC 7911 excludes no family, so on a
// session that negotiated it for the family the sender MUST frame the
// identifier around this value, because WriteNLRI writes none for it.
func (f *FlowSpecVPN) SupportsAddPath() bool {
	return false
}

// String returns command-style format for API round-trip compatibility.
// Format: flow-vpn rd <rd> <components>.
func (f *FlowSpecVPN) String() string {
	compStr := f.flowSpec.componentString()
	if compStr == "" {
		return "flow-vpn rd " + f.rd.String()
	}
	return "flow-vpn rd " + f.rd.String() + " " + compStr
}

// ParseFlowSpecVPN parses a FlowSpec VPN from wire format per RFC 8955 Section 8.
// The NLRI consists of length + Route Distinguisher (8 octets) + FlowSpec components.
func ParseFlowSpecVPN(fam Family, data []byte) (*FlowSpecVPN, error) {
	value, err := flowSpecValue(data)
	if err != nil {
		return nil, err
	}

	// Need at least 8 bytes for RD per RFC 8955 Section 8
	if len(value) < 8 {
		return nil, ErrFlowSpecTruncated
	}

	// Parse Route Distinguisher (RFC 4364)
	rd, err := ParseRouteDistinguisher(value[:8])
	if err != nil {
		return nil, err
	}

	// Parse FlowSpec components (remaining data after RD)
	fsFamily := Family{AFI: fam.AFI, SAFI: SAFIFlowSpec}
	fs := NewFlowSpec(fsFamily)

	if err := fs.parseComponents(value[8:], fsFamily); err != nil {
		return nil, err
	}

	return &FlowSpecVPN{
		rd:       rd,
		flowSpec: fs,
	}, nil
}

// WriteTo writes the FlowSpecVPN NLRI directly to buf at offset (zero-alloc).
// RFC 8955 Section 8: Length + RD (8 bytes) + sorted components.
func (f *FlowSpecVPN) WriteTo(buf []byte, off int) int {
	pos := off

	// Calculate payload length: RD (8) + components
	compLen := f.flowSpec.componentLen()
	payloadLen := 8 + compLen

	// Write NLRI length prefix per RFC 8955 Section 4.1
	if payloadLen < 240 {
		buf[pos] = byte(payloadLen)
		pos++
	} else {
		buf[pos] = 0xF0 | byte(payloadLen>>8)
		buf[pos+1] = byte(payloadLen)
		pos += 2
	}

	// Write Route Distinguisher (8 bytes)
	pos += f.rd.WriteTo(buf, pos)

	// Write components in sorted order
	pos += f.flowSpec.writeComponentsSorted(buf, pos)

	return pos - off
}
