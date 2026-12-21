// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample constants and parser

package sampling

import "testing"

// VALIDATES: PSAMPLE_ATTR_OIFINDEX, attribute 1 in two octets, is the egress
// interface, with the ingress one beside it or without it.
// PREVENTS: a sample taken as the packet left read as one that arrived.
func TestParsePsampleMessageEgressInterface(t *testing.T) {
	egress := appendNLA(nil, 1, uint16ToBytes(0x0304))
	for _, tt := range []struct {
		name        string
		message     []byte
		wantIngress uint32
	}{
		{name: "sent by the host", message: egress},
		{name: "forwarded", message: appendNLA(append([]byte{}, egress...), 0, uint16ToBytes(0x0102)), wantIngress: 0x0102},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pkt, err := parsePsampleMessage(tt.message)
			if err != nil {
				t.Fatal(err)
			}
			if pkt.EgressIfIndex != 0x0304 {
				t.Errorf("EgressIfIndex = %#x, want 0x304", pkt.EgressIfIndex)
			}
			if pkt.IfIndex != tt.wantIngress {
				t.Errorf("IfIndex = %#x, want %#x", pkt.IfIndex, tt.wantIngress)
			}
		})
	}
	if pkt, err := parsePsampleMessage(appendNLA(nil, 1, make([]byte, 3))); err == nil {
		t.Errorf("an egress ifindex of 3 octets parsed as %d, want an error", pkt.EgressIfIndex)
	}
}
