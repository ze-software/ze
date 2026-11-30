package wireu

import (
	"bytes"
	"errors"
	"testing"
)

// Attribute fixtures: ORIGIN IGP, AS_PATH [65000] (four-octet), NEXT_HOP
// 10.0.0.1, and an MP_REACH_NLRI for IPv6 unicast with the given next hop.
var (
	inputOrigin  = []byte{0x40, 0x01, 0x01, 0x00}
	inputASPath  = []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8}
	sentASPath   = []byte{0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0xfd, 0xe8}
	inputNextHop = []byte{0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01}
)

func join(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

// mpReach builds an MP_REACH_NLRI for IPv6 unicast carrying nextHop and one
// /32 NLRI, with the extended-length flag when extended is true.
func mpReach(nextHop []byte, extended bool) []byte {
	value := []byte{0x00, 0x02, 0x01, byte(len(nextHop))}
	value = append(value, nextHop...)
	value = append(value, 0x00, 0x20, 0x20, 0x01, 0x0d, 0xb8)
	if extended {
		return append([]byte{0x90, 0x0e, 0x00, byte(len(value))}, value...)
	}
	return append([]byte{0x80, 0x0e, byte(len(value))}, value...)
}

// TestNewPrePolicyInputClassifiesTheInput checks each shape a writer can hand
// the sent callback.
//
// VALIDATES: AC-3 -- equal non-MP input shares the sent block (no bytes kept),
// a distinct input and an empty one are kept with their presence, the width is
// kept whatever its value, and the MP next-hop field keeps every next-hop
// octet, a zero-length one included, independently of attribute equality.
// PREVENTS: a refresh judging the sent bytes as if they were the input, or
// losing a link-local next hop or an empty input block.
func TestNewPrePolicyInputClassifiesTheInput(t *testing.T) {
	global := bytes.Repeat([]byte{0x20}, 16)
	linkLocal := append(bytes.Clone(global), bytes.Repeat([]byte{0xfe}, 16)...)
	tests := []struct {
		name         string
		input, sent  []byte
		asn4         bool
		wantDistinct bool
		wantAttrs    []byte
		wantMP       []byte
	}{
		{name: "equal non-MP input shares the sent block",
			input: join(inputOrigin, inputASPath, inputNextHop), sent: join(inputOrigin, inputASPath, inputNextHop)},
		{name: "two-octet width is kept as false", asn4: false,
			input: join(inputOrigin, inputNextHop), sent: join(inputOrigin, inputNextHop)},
		{name: "a prepend makes the input distinct", asn4: true, wantDistinct: true,
			input: join(inputOrigin, inputASPath, inputNextHop), sent: join(inputOrigin, sentASPath, inputNextHop),
			wantAttrs: join(inputOrigin, inputASPath, inputNextHop)},
		{name: "an empty input beside a nonempty sent block is kept as empty", wantDistinct: true,
			input: nil, sent: join(inputOrigin), wantAttrs: []byte{}},
		{name: "MP attributes are left out of the comparison and of the kept input", asn4: true,
			input: join(inputOrigin, mpReach(global, false)), sent: join(mpReach(global, false), inputOrigin),
			wantMP: append([]byte{0x00, 0x02, 0x01, 0x10}, global...)},
		{name: "a global and link-local next hop is kept whole under the extended length", asn4: true,
			input: join(inputOrigin, mpReach(linkLocal, true)), sent: join(inputOrigin),
			wantMP: append([]byte{0x00, 0x02, 0x01, 0x20}, linkLocal...)},
		{name: "a zero-length next hop is present as its four-octet header", asn4: true,
			input: join(mpReach(nil, false), inputOrigin), sent: join(inputOrigin),
			wantMP: []byte{0x00, 0x02, 0x01, 0x00}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewPrePolicyInput(PrePolicyRailForward, tt.asn4, tt.input, tt.sent)
			if err != nil {
				t.Fatalf("NewPrePolicyInput: %v", err)
			}
			if got.Rail != PrePolicyRailForward || got.ASN4 != tt.asn4 {
				t.Fatalf("rail %v asn4 %v, want forward %v", got.Rail, got.ASN4, tt.asn4)
			}
			if got.AttributesDistinct != tt.wantDistinct {
				t.Fatalf("distinct = %v, want %v", got.AttributesDistinct, tt.wantDistinct)
			}
			if !tt.wantDistinct && got.Attributes != nil {
				t.Fatalf("a shared input kept bytes % x", got.Attributes)
			}
			if tt.wantDistinct && (got.Attributes == nil || !bytes.Equal(got.Attributes, tt.wantAttrs)) {
				t.Fatalf("attributes = % x (nil %v), want % x", got.Attributes, got.Attributes == nil, tt.wantAttrs)
			}
			if !bytes.Equal(got.MPNextHop, tt.wantMP) || (tt.wantMP == nil) != (got.MPNextHop == nil) {
				t.Fatalf("mp next hop = % x, want % x", got.MPNextHop, tt.wantMP)
			}
		})
	}
}

// TestNewPrePolicyInputOwnsItsBytes overwrites the writer's buffer after the
// call, as a later write on the same session does.
//
// VALIDATES: A-1 -- the input never aliases the borrowed section.
// PREVENTS: a refresh replaying whatever the session wrote next.
func TestNewPrePolicyInputOwnsItsBytes(t *testing.T) {
	writerBuffer := join(inputOrigin, inputASPath, mpReach(bytes.Repeat([]byte{0x20}, 16), false))
	got, err := NewPrePolicyInput(PrePolicyRailAnnounce, true, writerBuffer, join(inputOrigin))
	if err != nil {
		t.Fatal(err)
	}
	wantAttrs, wantMP := bytes.Clone(got.Attributes), bytes.Clone(got.MPNextHop)
	for i := range writerBuffer {
		writerBuffer[i] = 0xff
	}
	if !bytes.Equal(got.Attributes, wantAttrs) || !bytes.Equal(got.MPNextHop, wantMP) {
		t.Fatalf("input changed with the writer buffer: % x / % x", got.Attributes, got.MPNextHop)
	}
}

// TestNewPrePolicyInputRefusesMalformedSections checks the refusals.
//
// VALIDATES: an input or sent section that does not walk, and a truncated MP
// next hop, record no input instead of a guessed one.
// PREVENTS: a refresh replaying bytes nobody checked.
func TestNewPrePolicyInputRefusesMalformedSections(t *testing.T) {
	truncatedMP := []byte{0x80, 0x0e, 0x05, 0x00, 0x02, 0x01, 0x10, 0x20}
	for name, sections := range map[string][2][]byte{
		"truncated input header":   {{0x40, 0x01}, nil},
		"input value past the end": {{0x40, 0x01, 0x05, 0x00}, nil},
		"sent value past the end":  {join(inputOrigin), {0x40, 0x01, 0x05}},
		"truncated MP next hop":    {join(inputOrigin, truncatedMP), join(inputOrigin)},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := NewPrePolicyInput(PrePolicyRailAnnounce, true, sections[0], sections[1])
			if !errors.Is(err, ErrPrePolicyAttributes) {
				t.Fatalf("err = %v, want ErrPrePolicyAttributes", err)
			}
			if got.Recorded() {
				t.Fatalf("a refused input was recorded: %+v", got)
			}
		})
	}
}

// TestPrePolicyRailNames checks the wire names both ways.
//
// VALIDATES: "announce" and "forward" round-trip; the zero rail has no wire
// name a parser accepts.
// PREVENTS: an event naming a producer the reader would guess.
func TestPrePolicyRailNames(t *testing.T) {
	for _, rail := range []PrePolicyRail{PrePolicyRailAnnounce, PrePolicyRailForward} {
		parsed, ok := ParsePrePolicyRail(rail.String())
		if !ok || parsed != rail {
			t.Fatalf("%v did not round-trip: %v %v", rail, parsed, ok)
		}
	}
	if _, ok := ParsePrePolicyRail(PrePolicyRailUnspecified.String()); ok {
		t.Fatal("the zero rail parsed")
	}
}
