// Design: docs/architecture/bfd.md -- one session per neighbor, whatever asks for it
// Related: local_address_test.go -- the rules these bound, and the U, D, P1 and P2 of the names below
//
// VALIDATES: the bounds of a session shared over several local addresses: how
// long a neighbor that moved goes unheard, how often a refused address is put
// in words, what one tick leaves in the first-packet index, and what the panic
// guard may read of the session.
// PREVENTS: a dropped first packet keeping the session Up, an error text built
// for every packet, a removed session left in the index, and a read of the
// client-owned address list without the lock that guards it.
// Method: an unstarted Loop over a recording transport and a stepped clock.
package engine

import (
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
)

// TestNeighborThatMovedIsHeardAfterADetectionTime is the exit of the rule that
// drops a first packet while Up. The neighbor restarted, so its discriminator
// is new, and it now sends to P1. Its packets are dropped, they do not extend
// the Detection Time of the session they were dropped for, and once that has
// passed the same packet starts the handshake.
func TestNeighborThatMovedIsHeardAfterADetectionTime(t *testing.T) {
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewLoop(&captureTransport{}, clk)
	ensure(t, l, onSharedLink(""))
	ensure(t, l, onSharedLink(pinnedLocal))
	m := onlyEntry(t, l).machine
	l.handleInbound(firstPacketFrom(peerMyDiscr, derivedLocal))
	l.handleInbound(inboundControlState(netip.MustParseAddr(derivedPeer), netip.MustParseAddr(derivedLocal),
		derivedDevice, m.LocalDiscriminator(), packet.StateInit))
	if got := m.State(); got != packet.StateUp {
		t.Fatalf("setup: state = %v, want Up", got)
	}
	detect := m.DetectionInterval()
	if detect <= 0 {
		t.Fatalf("setup: DetectionInterval = %v, want > 0", detect)
	}
	deadline := clk.now.Add(detect)

	clk.now = deadline.Add(-time.Nanosecond)
	l.handleInbound(firstPacketFrom(otherRemoteDiscr, pinnedLocal))
	l.tick()
	if got := m.State(); got != packet.StateUp {
		t.Fatalf("state one nanosecond before the Detection Time ends = %v, want Up", got)
	}

	clk.now = deadline
	l.tick()
	if got := m.State(); got != packet.StateDown {
		t.Fatalf("state once the Detection Time ended = %v, want Down: the dropped packet extended it", got)
	}

	l.handleInbound(firstPacketFrom(otherRemoteDiscr, pinnedLocal))
	if got := m.State(); got != packet.StateInit {
		t.Errorf("state after the moved neighbor's packet = %v, want Init", got)
	}
	if got := m.RemoteDiscriminator(); got != otherRemoteDiscr {
		t.Errorf("RemoteDiscriminator = %#x, want the moved neighbor's %#x", got, otherRemoteDiscr)
	}
}

// wordedRefusal counts how often its text is read.
type wordedRefusal struct{ reads *int }

func (w wordedRefusal) Error() string {
	*w.reads++
	return "the host does not hold the address"
}

// wordedTransport refuses a packet from the local address refused, and counts
// the reads of the refusal's text.
type wordedTransport struct {
	captureTransport
	refused netip.Addr
	reads   int
}

func (w *wordedTransport) Send(out transport.Outbound) error {
	if out.Local == w.refused {
		return wordedRefusal{reads: &w.reads}
	}
	return w.captureTransport.Send(out)
}

// TestRefusedAddressIsPutInWordsOnlyForTheLoggedRefusal: P1 stays refused while
// the session sends from D, the lasting state of a VRRP backup. The text of the
// refusal is built for the packet that is logged and for none of those inside
// the Warn window after it.
func TestRefusedAddressIsPutInWordsOnlyForTheLoggedRefusal(t *testing.T) {
	saved := engineLog
	engineLog = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	t.Cleanup(func() { engineLog = saved })
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	tr := &wordedTransport{refused: netip.MustParseAddr(pinnedLocal)}
	l := NewLoop(tr, clk)
	l.SetIssueReporter(&fakeReporter{})
	ensure(t, l, onSharedLink(""))
	ensure(t, l, onSharedLink(pinnedLocal))

	sentFrom(t, l, &tr.captureTransport)
	logged := tr.reads
	if logged == 0 {
		t.Fatal("the first refusal was logged without its text")
	}
	for range 5 {
		sentFrom(t, l, &tr.captureTransport)
	}
	if tr.reads != logged {
		t.Errorf("text read %d times for five refusals inside the Warn window, want 0", tr.reads-logged)
	}
	clk.now = clk.now.Add(sendWarnInterval)
	sentFrom(t, l, &tr.captureTransport)
	if tr.reads == logged {
		t.Error("the first refusal after the Warn window was logged without its text")
	}
}

// TestSessionsRemovedInOneTickLeaveTheFirstPacketIndex: the tick that ends the
// Detection Time of two released sessions rebuilds the index without either.
func TestSessionsRemovedInOneTickLeaveTheFirstPacketIndex(t *testing.T) {
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewLoop(&captureTransport{}, clk)
	first, second := ensure(t, l, onSharedLink(pinnedLocal)), ensure(t, l, onSharedLink(pinnedLocal2))
	l.handleInbound(firstPacketFrom(peerMyDiscr, pinnedLocal))
	l.handleInbound(firstPacketFrom(otherRemoteDiscr, pinnedLocal2))
	release(t, l, first)
	release(t, l, second)
	if len(l.entries) != 2 || len(l.byKey) != 2 {
		t.Fatalf("setup: %d sessions and %d first-packet indexes kept, want 2 and 2", len(l.entries), len(l.byKey))
	}

	clk.now = clk.now.Add(time.Hour)
	l.tick()
	if len(l.entries) != 0 || len(l.byKey) != 0 {
		t.Errorf("%d sessions and %d first-packet indexes left, want none", len(l.entries), len(l.byKey))
	}
}

// TestContainedPanicNamesTheSessionByItsFixedKey: the guard runs without l.mu,
// so it names the session by the key it was created with, D, and not by P1, the
// address it sends from, which a client's goroutine can rewrite at that moment.
func TestContainedPanicNamesTheSessionByItsFixedKey(t *testing.T) {
	l := addressLoop(&captureTransport{})
	ensure(t, l, onSharedLink(""))
	ensure(t, l, onSharedLink(pinnedLocal))
	entry := onlyEntry(t, l)
	if got := entry.localInUse(); got != netip.MustParseAddr(pinnedLocal) {
		t.Fatalf("setup: the session sends from %v, want %s", got, pinnedLocal)
	}
	l.serving = entry
	if unit := l.describeExpress().Unit; !strings.Contains(unit, "local "+derivedLocal+",") {
		t.Errorf("unit = %q, want it to name the key's local %s", unit, derivedLocal)
	}
}
