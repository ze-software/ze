package importobserve

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/pkg/ze"
)

type stubEventBus struct {
	ze.EventBus
}

// VALIDATES: AC-4 — importobserve.Session carries NetworkInstance cleanly so
// overlapping peer IP 192.0.2.2 in default ("") and VRF "red" arrive as
// distinct sessions through Subscribe/Receiver.
// PREVENTS: pre-import route observations from losing network-instance identity
// when two VRFs share a peer IP address.
func TestSessionCarriesNetworkInstance(t *testing.T) {
	bus := &stubEventBus{}
	var got []Session
	stop, err := Subscribe(bus, func(msg Message) {
		got = append(got, msg.Session)
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	t.Cleanup(stop)

	rx := Receiver(bus)
	if rx == nil {
		t.Fatal("Receiver returned nil")
	}
	addr := netip.MustParseAddr("192.0.2.2")
	rx(Message{Session: Session{Address: addr, Name: "ce-def", Owner: 1, Connection: 10}, Kind: Opened})
	rx(Message{Session: Session{NetworkInstance: "red", Address: addr, Name: "ce-red", Owner: 2, Connection: 20}, Kind: Opened})

	if len(got) != 2 {
		t.Fatalf("received %d sessions, want 2", len(got))
	}
	if got[0].NetworkInstance != "" || got[1].NetworkInstance != "red" {
		t.Fatalf("received instances [%q, %q], want [\"\", \"red\"]", got[0].NetworkInstance, got[1].NetworkInstance)
	}
	if got[0] == got[1] {
		t.Fatal("default and red sessions compared equal")
	}
}
