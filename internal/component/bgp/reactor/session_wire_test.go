// Design: docs/architecture/mrt.md — observation independent of semantic delivery.
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
)

// notifyWireMessage injects a complete wire message with fixture-supplied
// metadata into the same observer dispatch used by a live session.
func (r *Reactor) notifyWireMessage(peer *plugin.PeerInfo, wire []byte, sent bool) {
	r.observeWire(peer.Address, peer.LocalAddress, wire, sent, func() *plugin.PeerInfo { return peer })
}

type idleWireCallback struct {
	active bool
	peer   *plugin.PeerInfo
}

func (c *idleWireCallback) WantsBGPMessage() bool { return c.active }

func (c *idleWireCallback) OnBGPMessage(peer any, _ uint8, _ bool, _ []byte) {
	c.peer, _ = peer.(*plugin.PeerInfo)
}

// TestWireObservationIdleCallback validates zero allocations for inactive
// callbacks, independent capture, and observation after activation.
func TestWireObservationIdleCallback(t *testing.T) {
	c := sim.NewFakeClock(time.Unix(1, 0))
	r := &Reactor{capture: newBGPCaptureRing(c)}
	raw := newBGPRawCaptureRing(c)
	r.rawCapture.Store(raw)
	callback := &idleWireCallback{}
	r.AddMessageCallback(callback)

	epoch := &plugin.PeerInfo{
		Address:      netip.MustParseAddr("192.0.2.1"),
		LocalAddress: netip.MustParseAddr("192.0.2.2"),
	}
	endpoints := &sessionTransport{local: netip.MustParseAddr("192.0.2.3"), localPort: 179}
	wire := [19]byte{18: byte(msgtype.TypeKEEPALIVE)}

	allocs := testing.AllocsPerRun(100, func() {
		r.dispatchObservedWire(epoch, wire[:], 0, false, endpoints)
	})
	if allocs != 0 {
		t.Fatalf("idle callback caused %g allocations per message, want 0", allocs)
	}
	if callback.peer != nil {
		t.Fatal("idle callback received a message")
	}
	if entries := r.capture.Snapshot(1, epoch.Address); len(entries) != 1 {
		t.Fatalf("flight recorder captured %d messages, want 1", len(entries))
	}
	captured := raw.Snapshot(1)
	if len(captured) != 1 {
		t.Fatalf("raw recorder captured %d messages, want 1", len(captured))
	}
	if captured[0].PeerAddr != epoch.Address || captured[0].LocalAddr != endpoints.local {
		t.Fatalf("raw capture has wrong endpoints: %v", captured[0])
	}

	callback.active = true
	r.dispatchObservedWire(epoch, wire[:], 0, false, endpoints)
	if callback.peer == nil {
		t.Fatal("active callback received no message")
	}
	if callback.peer.LocalAddress != endpoints.local || callback.peer.LocalPort != 179 {
		t.Fatalf("active callback received wrong transport endpoint: %v", callback.peer)
	}
}
