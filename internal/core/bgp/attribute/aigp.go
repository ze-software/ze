// Design: docs/architecture/wire/attributes.md - path attribute encoding
// RFC: standards/rfc/short/rfc7311.md - AIGP attribute (Accumulated IGP Metric)

package attribute

import (
	"encoding/binary"
	"strconv"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

// AIGP TLV type codes (RFC 7311 Section 3).
const (
	aigpTLVTypeMetric = 1
	aigpTLVHeaderLen  = 3  // type (1) + length (2)
	aigpTLVMetricLen  = 11 // header (3) + metric (8)
)

// AIGPTLV represents a single TLV within an AIGP attribute.
type AIGPTLV struct {
	Type uint8
	Data []byte // for type 1: 8-byte big-endian metric; for unknown types: opaque
}

// AIGP represents the AIGP path attribute (RFC 7311).
//
// RFC 7311 Section 3: "The AIGP attribute is an optional, non-transitive BGP
// path attribute.  The attribute type code for the AIGP attribute is 26." It
// carries the accumulated IGP metric as a sequence of TLVs. Only TLV type 1
// (AIGP metric) is defined; unknown types are preserved.
type AIGP struct {
	TLVs []AIGPTLV
}

func (a *AIGP) Code() AttributeCode { return AttrAIGP }

// Flags returns the optional, NON-transitive flag pair, which is what makes the
// attribute readable by a conformant peer.
//
// RFC 7311 Section 3.2: "If a BGP path attribute is received that has the AIGP
// attribute codepoint but also has the transitive bit set, the attribute MUST be
// considered to be a malformed AIGP attribute and MUST be discarded as specified
// in this section." Ze emitted 0xC0 here until 2026-09-05, so every conformant
// receiver discarded the AIGP attribute Ze sent.
func (a *AIGP) Flags() AttributeFlags { return FlagOptional }

// Len returns the total value length (sum of all TLV lengths).
func (a *AIGP) Len() int {
	n := 0
	for i := range a.TLVs {
		n += aigpTLVHeaderLen + len(a.TLVs[i].Data)
	}
	return n
}

// WriteTo writes the AIGP TLVs into buf at offset.
// RFC 7311 Section 3: each TLV is type(1) + length(2) + value(variable).
func (a *AIGP) WriteTo(buf []byte, off int) int {
	start := off
	for i := range a.TLVs {
		tlv := &a.TLVs[i]
		totalLen := aigpTLVHeaderLen + len(tlv.Data)
		buf[off] = tlv.Type
		binary.BigEndian.PutUint16(buf[off+1:], uint16(totalLen)) //nolint:gosec // bounded by BGP attr max
		off += aigpTLVHeaderLen
		off += copy(buf[off:], tlv.Data)
	}
	return off - start
}

// WriteToWithContext writes AIGP TLVs (context-independent).
func (a *AIGP) WriteToWithContext(buf []byte, off int, _, _ *bgpctx.EncodingContext) int {
	return a.WriteTo(buf, off)
}

// CheckedWriteTo validates capacity before writing.
func (a *AIGP) CheckedWriteTo(buf []byte, off int) (int, error) {
	needed := a.Len()
	if len(buf) < off+needed {
		return 0, wire.ErrBufferTooSmall
	}
	return a.WriteTo(buf, off), nil
}

// Metric returns the AIGP metric value from the first type-1 TLV.
// Returns 0, false if no metric TLV is present.
func (a *AIGP) Metric() (uint64, bool) {
	for i := range a.TLVs {
		if a.TLVs[i].Type == aigpTLVTypeMetric && len(a.TLVs[i].Data) == 8 {
			return binary.BigEndian.Uint64(a.TLVs[i].Data), true
		}
	}
	return 0, false
}

// AIGPMetricOffset validates the TLV sequence and locates its first metric.
// RFC 7311 Section 3: Type is at byte 0, inclusive Length at bytes 1..2,
// and the eight-octet metric of Type 1 at bytes 3..10.
// Section 3.2: "an AIGP attribute MUST NOT be considered to be malformed
// because it contains more than one TLV of a given type or because it
// contains TLVs of unknown types."
// The returned offset is -1 when the valid attribute has no metric TLV.
func AIGPMetricOffset(data []byte) (int, error) {
	if len(data) == 0 {
		return -1, ErrShortData
	}
	metricOffset := -1
	for off := 0; off < len(data); {
		if len(data)-off < aigpTLVHeaderLen {
			return -1, ErrMalformedValue
		}
		length := int(binary.BigEndian.Uint16(data[off+1:]))
		if length < aigpTLVHeaderLen {
			return -1, ErrMalformedValue
		}
		if length > len(data)-off {
			return -1, ErrMalformedValue
		}
		if data[off] == aigpTLVTypeMetric {
			if length != aigpTLVMetricLen {
				return -1, ErrMalformedValue
			}
			if metricOffset < 0 {
				metricOffset = off + aigpTLVHeaderLen
			}
		}
		off += length
	}
	return metricOffset, nil
}

// ParseAIGP parses an AIGP attribute from wire bytes.
// RFC 7311 Section 3: sequence of TLVs, each with type(1) + length(2) + value.
// Type 1 TLV must have length 11. Unknown types are preserved as opaque.
func ParseAIGP(data []byte) (*AIGP, error) {
	if _, err := AIGPMetricOffset(data); err != nil {
		return nil, err
	}

	var tlvs []AIGPTLV
	off := 0
	for off < len(data) {

		tlvType := data[off]
		tlvLen := int(binary.BigEndian.Uint16(data[off+1:]))

		valueLen := tlvLen - aigpTLVHeaderLen

		valueData := make([]byte, valueLen)
		copy(valueData, data[off+aigpTLVHeaderLen:off+tlvLen])

		tlvs = append(tlvs, AIGPTLV{
			Type: tlvType,
			Data: valueData,
		})

		off += tlvLen
	}

	return &AIGP{TLVs: tlvs}, nil
}

// NewAIGPMetric creates an AIGP attribute with a single type-1 metric TLV.
func NewAIGPMetric(metric uint64) *AIGP {
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, metric)
	return &AIGP{
		TLVs: []AIGPTLV{{Type: aigpTLVTypeMetric, Data: data}},
	}
}

// AIGPWireLen is the wire length of a single AIGP metric TLV value (no attr header).
const AIGPWireLen = aigpTLVMetricLen // 11 bytes: type(1) + length(2) + metric(8)

// WriteAIGPMetric writes a single AIGP metric TLV into buf at off.
// Returns 11 (aigpTLVMetricLen).
func WriteAIGPMetric(buf []byte, off int, metric uint64) int {
	buf[off] = aigpTLVTypeMetric
	binary.BigEndian.PutUint16(buf[off+1:], aigpTLVMetricLen)
	binary.BigEndian.PutUint64(buf[off+3:], metric)
	return aigpTLVMetricLen
}

// AppendText appends "aigp <metric>" to buf.
// If the attribute has no metric TLV, returns buf unchanged.
func (a *AIGP) AppendText(buf []byte) []byte {
	metric, ok := a.Metric()
	if !ok {
		return buf
	}
	buf = append(buf, "aigp "...)
	buf = strconv.AppendUint(buf, metric, 10)
	return buf
}
