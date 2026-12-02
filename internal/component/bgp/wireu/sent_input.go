// Design: docs/architecture/plugin/rib-storage-design.md -- the export input a sent advertisement retains
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: wire_update.go -- SentOrigin, the writer's borrowed receipt that names the input
package wireu

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// PrePolicyRail names the export producer that judged a sent announcement, so a
// re-advertisement runs the same producer over the same input once.
type PrePolicyRail uint8

const (
	// PrePolicyRailUnspecified is a write that recorded no export input. A
	// re-advertisement MUST NOT pick a producer for it: no input is no input.
	PrePolicyRailUnspecified PrePolicyRail = iota
	// PrePolicyRailAnnounce is a locally originated route, judged by the
	// originate export gate.
	PrePolicyRailAnnounce
	// PrePolicyRailForward is a received route, judged by the per-destination
	// forwarding transformation.
	PrePolicyRailForward
)

const (
	prePolicyRailAnnounceName = "announce"
	prePolicyRailForwardName  = "forward"
)

// String answers the rail's wire name, and "unspecified" for the zero rail.
func (r PrePolicyRail) String() string {
	switch r {
	case PrePolicyRailAnnounce:
		return prePolicyRailAnnounceName
	case PrePolicyRailForward:
		return prePolicyRailForwardName
	case PrePolicyRailUnspecified:
		return "unspecified"
	}
	// The rail set is closed; only a Ze defect builds another value.
	return "unknown"
}

// ParsePrePolicyRail answers the rail a wire name names, and false for any
// other name, the zero rail's included: an event never carries "unspecified".
func ParsePrePolicyRail(name string) (PrePolicyRail, bool) {
	switch name {
	case prePolicyRailAnnounceName:
		return PrePolicyRailAnnounce, true
	case prePolicyRailForwardName:
		return PrePolicyRailForward, true
	}
	return PrePolicyRailUnspecified, false
}

// PrePolicyInput is the export input of one sent announcement: what export
// policy read before it ran, so a refresh evaluates current policy over it once
// instead of over the bytes the first run produced.
//
// The zero value records no input (Rail is PrePolicyRailUnspecified). Every
// byte slice is owned by the value: it never aliases a writer buffer.
type PrePolicyInput struct {
	Rail PrePolicyRail
	// ASN4 is the AS_PATH width of the input attributes, recorded whatever its
	// value, false included.
	ASN4 bool
	// AttributesDistinct is false when the input path attributes, MP_REACH_NLRI
	// and MP_UNREACH_NLRI excluded, equal the sent ones: the sent block is the
	// input and Attributes is nil. True means Attributes holds the input, and an
	// empty Attributes then means the input block was empty.
	AttributesDistinct bool
	Attributes         []byte
	// MPNextHop is the input MP_REACH_NLRI's AFI (2 octets), SAFI (1),
	// next-hop length (1) and every next-hop octet, with no reserved octet and
	// no NLRI. It is nil for an input with no MP_REACH_NLRI (a legacy section),
	// and four octets long for a declared length of zero.
	MPNextHop []byte
}

// Recorded reports whether the writer recorded an export input.
func (p PrePolicyInput) Recorded() bool {
	return p.Rail != PrePolicyRailUnspecified
}

// ErrPrePolicyAttributes is answered for an attribute section whose framing
// cannot be walked, or whose MP_REACH_NLRI next hop is truncated.
var ErrPrePolicyAttributes = errors.New("export input attributes are malformed")

const (
	attrFlagExtendedLength = 0x10
	attrCodeMPReach        = 14
	attrCodeMPUnreach      = 15
	mpReachNextHopOffset   = 4 // AFI(2) SAFI(1) NH-Len(1)
)

// NewPrePolicyInput builds the owned input of a sent announcement from the
// writer's borrowed input path-attribute section and the final sent one. Both
// sections are read and never retained. It refuses a section it cannot walk:
// a caller that records the input anyway would replay bytes it never checked.
//
//	MP_REACH_NLRI value (RFC 4760 Section 3):
//	+---------------------------------------------------------+
//	| AFI (2) | SAFI (1) | NH-Len (1) | Next Hop (NH-Len) | ... |
//	+---------------------------------------------------------+
//	MPNextHop keeps the first 4+NH-Len octets; Reserved (1) and NLRI follow.
func NewPrePolicyInput(rail PrePolicyRail, asn4 bool, input, sent []byte) (PrePolicyInput, error) {
	result := PrePolicyInput{Rail: rail, ASN4: asn4}
	same, inputOctets, err := sameNonMPAttributes(input, sent)
	if err != nil {
		return PrePolicyInput{}, err
	}
	mpNextHop, err := mpReachNextHopField(input)
	if err != nil {
		return PrePolicyInput{}, err
	}
	if mpNextHop != nil {
		result.MPNextHop = append(make([]byte, 0, len(mpNextHop)), mpNextHop...)
	}
	if same {
		return result, nil
	}
	result.AttributesDistinct = true
	// buffer-architecture.md "When a copy is deliberate": the input outlives
	// the writer's buffer, so the distinct non-MP spans are copied once here.
	result.Attributes = make([]byte, 0, inputOctets)
	walk := attributeSpans{data: input}
	for span, ok := walk.nextNonMP(); ok; span, ok = walk.nextNonMP() {
		result.Attributes = append(result.Attributes, span...)
	}
	return result, nil
}

// attributeSpans walks a path-attribute section one whole attribute (header
// and value) at a time. It is bounded by the section length.
type attributeSpans struct {
	data      []byte
	offset    int
	malformed bool
}

func (w *attributeSpans) next() (span []byte, code byte, ok bool) {
	if w.offset >= len(w.data) {
		return nil, 0, false
	}
	start := w.offset
	if start+3 > len(w.data) {
		w.malformed = true
		return nil, 0, false
	}
	flags := w.data[start]
	code = w.data[start+1]
	length := int(w.data[start+2])
	header := 3
	if flags&attrFlagExtendedLength != 0 {
		if start+4 > len(w.data) {
			w.malformed = true
			return nil, 0, false
		}
		length = int(binary.BigEndian.Uint16(w.data[start+2:]))
		header = 4
	}
	end := start + header + length
	if end > len(w.data) {
		w.malformed = true
		return nil, 0, false
	}
	w.offset = end
	return w.data[start:end], code, true
}

// nextNonMP answers the next attribute that is neither MP_REACH_NLRI nor
// MP_UNREACH_NLRI.
func (w *attributeSpans) nextNonMP() (span []byte, ok bool) {
	for span, code, ok := w.next(); ok; span, code, ok = w.next() {
		if code != attrCodeMPReach && code != attrCodeMPUnreach {
			return span, true
		}
	}
	return nil, false
}

// sameNonMPAttributes compares the ordered non-MP attribute spans of input and
// sent without building either block, and answers the octet count of input's
// non-MP spans.
func sameNonMPAttributes(input, sent []byte) (same bool, inputOctets int, err error) {
	in := attributeSpans{data: input}
	out := attributeSpans{data: sent}
	same = true
	// Bounded by the two sections: every pass consumes an attribute of one of
	// them, and the walk ends when both are exhausted. The longer side is still
	// walked to the end, so its framing is checked too.
	for {
		inSpan, inOK := in.nextNonMP()
		outSpan, outOK := out.nextNonMP()
		if !inOK && !outOK {
			break
		}
		if inOK {
			inputOctets += len(inSpan)
		}
		if inOK != outOK {
			same = false
			continue
		}
		if !bytes.Equal(inSpan, outSpan) {
			same = false
		}
	}
	if in.malformed {
		return false, 0, ErrPrePolicyAttributes
	}
	if out.malformed {
		return false, 0, ErrPrePolicyAttributes
	}
	return same, inputOctets, nil
}

// mpReachNextHopField answers the AFI, SAFI, length and next-hop octets of the
// section's MP_REACH_NLRI, nil when the section has none.
func mpReachNextHopField(section []byte) ([]byte, error) {
	walk := attributeSpans{data: section}
	for span, code, ok := walk.next(); ok; span, code, ok = walk.next() {
		if code != attrCodeMPReach {
			continue
		}
		header := 3
		if span[0]&attrFlagExtendedLength != 0 {
			header = 4
		}
		value := span[header:]
		if len(value) < mpReachNextHopOffset {
			return nil, ErrPrePolicyAttributes
		}
		end := mpReachNextHopOffset + int(value[3])
		if end > len(value) {
			return nil, ErrPrePolicyAttributes
		}
		return value[:end], nil
	}
	if walk.malformed {
		return nil, ErrPrePolicyAttributes
	}
	return nil, nil
}
