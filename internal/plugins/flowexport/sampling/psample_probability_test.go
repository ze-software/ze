// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample constants and parser

package sampling

import (
	"math"
	"testing"
)

// VALIDATES: a rate that PSAMPLE_ATTR_SAMPLE_PROBABILITY marks as a probability
// becomes the nearest 1-in-N rate, wherever the flag stands in the message, and
// the same number without the flag stays what it is.
// PREVENTS: a packet Open vSwitch samples with certainty counted as four billion.
func TestParsePsampleMessageProbability(t *testing.T) {
	flag := appendNLA(nil, 16, nil) // PSAMPLE_ATTR_SAMPLE_PROBABILITY
	for _, tt := range []struct {
		name        string
		probability uint32
		want        uint32
	}{
		{name: "certain", probability: math.MaxUint32, want: 1},
		{name: "half", probability: math.MaxUint32 / 2, want: 2},
		{name: "one in 1000", probability: math.MaxUint32 / 1000, want: 1000},
		{name: "smallest", probability: 1, want: math.MaxUint32},
		{name: "none, which Read refuses", probability: 0, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rate := appendNLA(nil, 5, uint32ToBytes(tt.probability)) // PSAMPLE_ATTR_SAMPLE_RATE
			for _, message := range [][]byte{
				append(append([]byte{}, rate...), flag...),
				append(append([]byte{}, flag...), rate...),
			} {
				pkt, err := parsePsampleMessage(message)
				if err != nil {
					t.Fatal(err)
				}
				if pkt.Rate != tt.want {
					t.Errorf("rate = %d, want %d", pkt.Rate, tt.want)
				}
			}
			pkt, err := parsePsampleMessage(rate)
			if err != nil {
				t.Fatal(err)
			}
			if pkt.Rate != tt.probability {
				t.Errorf("rate without the flag = %d, want %d", pkt.Rate, tt.probability)
			}
		})
	}
}

// VALIDATES: the group, the sequence and the protocol are read from the numbers
// and widths Linux writes.
// PREVENTS: drops counted from another attribute, and an IP version read from one.
func TestParsePsampleMessageGroupSequenceAndProtocol(t *testing.T) {
	buf := appendNLA(nil, 3, uint32ToBytes(9))      // PSAMPLE_ATTR_SAMPLE_GROUP
	buf = appendNLA(buf, 4, uint32ToBytes(77))      // PSAMPLE_ATTR_GROUP_SEQ
	buf = appendNLA(buf, 14, uint16ToBytes(0x86dd)) // PSAMPLE_ATTR_PROTO
	pkt, err := parsePsampleMessage(buf)
	if err != nil {
		t.Fatal(err)
	}
	if pkt.Group != 9 {
		t.Errorf("Group = %d, want 9", pkt.Group)
	}
	if pkt.GroupSeq != 77 {
		t.Errorf("GroupSeq = %d, want 77", pkt.GroupSeq)
	}
	if pkt.Protocol != 0x86dd {
		t.Errorf("Protocol = %#x, want 0x86dd", pkt.Protocol)
	}
}
