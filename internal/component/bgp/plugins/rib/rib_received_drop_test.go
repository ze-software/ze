package rib

import (
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a received UPDATE the structured intake cannot store is counted
// under its reason and reported by the runtime doctor check, with its fix.
// PREVENTS: the silent returns in handleReceivedStructured that dropped an
// UPDATE with no log line and no doctor finding.
func TestReceivedUpdateDropIsCountedAndReported(t *testing.T) {
	r := newTestRIBManager(t)
	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerAddress: "192.0.2.1", PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000,
	})
	if got := r.receivedDrops.count[receivedDropNoWireUpdate].Load(); got != 1 {
		t.Fatalf("an UPDATE event with no parsed message counted %d drops, want 1", got)
	}
	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerAddress: "192.0.2.1", LocalAS: 65000,
	})
	if got := r.receivedDrops.count[receivedDropNoPeerAS].Load(); got != 1 {
		t.Fatalf("an UPDATE event with no negotiated peer AS counted %d drops, want 1", got)
	}

	findings, err := r.doctorCheck(receivedDropDoctorName)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 {
		t.Fatalf("doctor check returned %d findings, want one per reason (2): %+v", len(findings), findings)
	}
	for _, finding := range findings {
		if finding.Code != codeDoctorBGPReceivedUpdateDropped {
			t.Fatalf("finding code %q, want %q", finding.Code, codeDoctorBGPReceivedUpdateDropped)
		}
		if finding.Fix != receivedDropFix {
			t.Fatalf("finding fix %q, want %q", finding.Fix, receivedDropFix)
		}
	}
}

// VALIDATES: the drop WARN is due on the first drop of a reason and again only
// after receivedDropLogInterval, while every drop is counted.
// PREVENTS: one WARN line per UPDATE when a drop repeats, and an Unspecified
// reason being recorded.
func TestReceivedDropWarnIsRateLimited(t *testing.T) {
	var drops receivedDrops
	start := time.Unix(1_000_000, 0)
	if !drops.note(receivedDropAttributes, start) {
		t.Fatal("the first drop of a reason did not log")
	}
	if drops.note(receivedDropAttributes, start.Add(time.Second)) {
		t.Fatal("a second drop inside the interval logged again")
	}
	if !drops.note(receivedDropAttributes, start.Add(receivedDropLogInterval+time.Second)) {
		t.Fatal("a drop after the interval did not log")
	}
	if got := drops.count[receivedDropAttributes].Load(); got != 3 {
		t.Fatalf("counted %d drops, want 3", got)
	}
	if drops.note(receivedDropUnspecified, start) {
		t.Fatal("an Unspecified reason logged")
	}
	if got := drops.count[receivedDropUnspecified].Load(); got != 0 {
		t.Fatalf("an Unspecified reason was counted %d times", got)
	}
}
