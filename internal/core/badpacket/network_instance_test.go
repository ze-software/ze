package badpacket

import (
	"encoding/json"
	"strings"
	"testing"
)

// VALIDATES: AC-4 — PacketRecord omits network-instance in JSON for default
// (both "" and "default") and retains network-instance for named VRFs ("red")
// even for overlapping peer 192.0.2.2.
// PREVENTS: bad-packet ring records from losing VRF attribution or altering
// default-instance JSON output.
func TestPacketRecordNetworkInstance(t *testing.T) {
	defaultRing.reset()
	t.Cleanup(defaultRing.reset)

	Record("bgp", "192.0.2.2", "UPDATE", "treat-as-withdraw", "default malformed", []byte{0x01})
	RecordInInstance("default", "bgp", "192.0.2.2", "UPDATE", "treat-as-withdraw", "default explicit", []byte{0x02})
	RecordInInstance("red", "bgp", "192.0.2.2", "UPDATE", "treat-as-withdraw", "red malformed", []byte{0x03})

	snaps := Snapshot(0, "bgp")
	if len(snaps) != 3 {
		t.Fatalf("len(Snapshot) = %d, want 3", len(snaps))
	}

	// Newest-first: red, default explicit, default implicit.
	redRec := snaps[0]
	defExplicit := snaps[1]
	defImplicit := snaps[2]

	if redRec.NetworkInstance != "red" {
		t.Errorf("redRec.NetworkInstance = %q, want red", redRec.NetworkInstance)
	}
	if defExplicit.NetworkInstance != "" {
		t.Errorf("defExplicit.NetworkInstance = %q, want empty", defExplicit.NetworkInstance)
	}
	if defImplicit.NetworkInstance != "" {
		t.Errorf("defImplicit.NetworkInstance = %q, want empty", defImplicit.NetworkInstance)
	}

	redJSON, err := json.Marshal(redRec)
	if err != nil {
		t.Fatalf("marshal red record: %v", err)
	}
	if !strings.Contains(string(redJSON), `"network-instance":"red"`) {
		t.Errorf("red JSON missing network-instance=red: %s", redJSON)
	}

	defJSON, err := json.Marshal(defImplicit)
	if err != nil {
		t.Fatalf("marshal default record: %v", err)
	}
	if strings.Contains(string(defJSON), `"network-instance"`) {
		t.Errorf("default JSON must omit network-instance: %s", defJSON)
	}
}
