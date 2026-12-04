//go:build linux

// Design: docs/architecture/core-design.md -- nftables expression lowering
// Related: lower_linux.go -- lowerPortMatch, portRangeSetElements

package firewallnft

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// portElement is one expected interval element of an anonymous port set.
type portElement struct {
	port uint16
	end  bool
}

// VALIDATES: a port list becomes half-open interval elements: each range
// opens at its first port and closes one past its last, and a range ending at
// port 65535 opens with no closing element, so it runs to the top of the
// key space.
// PREVENTS: a list ending at 65535 closing at Hi+1, which wraps to port 0 and
// hands the kernel an interval [60000, 0) instead of [60000, 65535].
// MUTATION: closing every range at r.Hi+1, with no top-of-space test in
// portRangeSetElements, turns the "range ending at 65535" and "single port
// 65535" cases red.
func TestPortRangeSetElements(t *testing.T) {
	tests := []struct {
		name   string
		ranges []firewall.PortRange
		want   []portElement
	}{
		{
			"ports and a range below the top",
			[]firewall.PortRange{{Lo: 22, Hi: 22}, {Lo: 80, Hi: 90}},
			[]portElement{{22, false}, {23, true}, {80, false}, {91, true}},
		},
		{
			"range ending at 65535",
			[]firewall.PortRange{{Lo: 22, Hi: 22}, {Lo: 60000, Hi: 65535}},
			[]portElement{{22, false}, {23, true}, {60000, false}},
		},
		{
			"single port 65535",
			[]firewall.PortRange{{Lo: 22, Hi: 22}, {Lo: 65535, Hi: 65535}},
			[]portElement{{22, false}, {23, true}, {65535, false}},
		},
		{
			"range ending at 65534 still closes",
			[]firewall.PortRange{{Lo: 22, Hi: 22}, {Lo: 60000, Hi: 65534}},
			[]portElement{{22, false}, {23, true}, {60000, false}, {65535, true}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := portRangeSetElements(tt.ranges)
			if len(got) != len(tt.want) {
				t.Fatalf("elements = %d, want %d: %+v", len(got), len(tt.want), got)
			}
			for i, w := range tt.want {
				if len(got[i].Key) != 2 {
					t.Fatalf("element %d key is %d bytes, want 2", i, len(got[i].Key))
				}
				if port := binary.BigEndian.Uint16(got[i].Key); port != w.port {
					t.Errorf("element %d key = port %d, want %d", i, port, w.port)
				}
				if got[i].IntervalEnd != w.end {
					t.Errorf("element %d (port %d) IntervalEnd = %t, want %t", i, w.port, got[i].IntervalEnd, w.end)
				}
			}
		})
	}
}
