// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- Commit-time rejection matrix

package trafficvpp

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/traffic"
)

// VALIDATES: a rate or ceil that a VPP policer cannot hold is refused at commit,
// and the largest one it can hold is accepted.
// PREVENTS: a commit that passes and then fails when it is applied.
func TestVerifyRefusesARateVPPCannotHold(t *testing.T) {
	for _, tt := range []struct {
		name    string
		qdisc   traffic.QdiscType
		rate    uint64
		ceil    uint64
		refused bool
	}{
		{name: "largest rate", qdisc: traffic.QdiscTBF, rate: maxBpsForKbpsFit},
		{name: "rate above it", qdisc: traffic.QdiscTBF, rate: maxBpsForKbpsFit + 1, refused: true},
		{name: "ceil above it", qdisc: traffic.QdiscHTB, rate: 1_000_000, ceil: maxBpsForKbpsFit + 1, refused: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := Verify(map[string]traffic.InterfaceQoS{"eth0": {Qdisc: traffic.Qdisc{
				Type:    tt.qdisc,
				Classes: []traffic.TrafficClass{{Name: "c1", Rate: tt.rate, Ceil: tt.ceil}},
			}}})
			if !tt.refused {
				if err != nil {
					t.Fatalf("Verify: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Verify accepted a rate that does not fit a VPP policer")
			}
			if !strings.Contains(err.Error(), "bps a VPP policer can hold") {
				t.Errorf("error does not name the limit: %v", err)
			}
		})
	}
}
