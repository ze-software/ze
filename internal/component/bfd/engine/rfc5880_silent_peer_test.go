// Design: docs/architecture/bfd.md -- the sequence number of a silent peer
// Related: loop.go -- tick calls Machine.ForgetSilentPeer
// Related: rfc5880_xmit_auth_seq_test.go -- xmitSeqPeer, the signed packet of the peer
//
// VALIDATES: RFC 5880 Section 6.8.1 -- "This variable MUST be set to zero after
// no packets have been received on this session for at least twice the Detection
// Time." The packets go through Loop.handleInbound and the time through
// Loop.tick, for the four authentication types that have a Sequence Number, on
// a single-hop and on a multi-hop session.
// PREVENTS: a peer that restarts its numbers, or counts on over a cut path,
// being dropped for the life of the session; a window that opens while the peer
// is still heard; and packets that Ze drops holding the window shut.
package engine

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/auth"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/session"
	"github.com/ze-software/ze/internal/component/bfd/transport"
)

// silentFarAhead is a distance far outside the window of 3 * Detect Mult.
const silentFarAhead = 1_000_000

// silentPeer is one authenticated session on a stepped clock, and the peer that
// the test plays. The loop is never started: the test calls tick itself.
type silentPeer struct {
	loop    *Loop
	clk     *steppedClock
	key     api.Key
	signer  auth.Signer
	machine *session.Machine
}

// eachCountingSession runs body once for each authentication type that has a
// Sequence Number, on a single-hop and on a multi-hop session.
func eachCountingSession(t *testing.T, body func(*testing.T, *silentPeer)) {
	t.Helper()
	for _, kind := range []struct {
		name     string
		authType uint8
	}{
		{"keyed-md5", packet.AuthTypeKeyedMD5},
		{"meticulous-keyed-md5", packet.AuthTypeMeticulousKeyedMD5},
		{"keyed-sha1", packet.AuthTypeKeyedSHA1},
		{"meticulous-keyed-sha1", packet.AuthTypeMeticulousKeyedSHA1},
	} {
		for _, mode := range []api.HopMode{api.SingleHop, api.MultiHop} {
			t.Run(kind.name+"/"+mode.String(), func(t *testing.T) {
				body(t, newSilentPeer(t, kind.authType, mode))
			})
		}
	}
}

func newSilentPeer(t *testing.T, authType uint8, mode api.HopMode) *silentPeer {
	t.Helper()
	meticulous := authType == packet.AuthTypeMeticulousKeyedMD5 || authType == packet.AuthTypeMeticulousKeyedSHA1
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewLoop(&captureTransport{}, clk)
	req := reqFor(addrB, addrA)
	req.Mode = mode
	if mode == api.MultiHop {
		req.Interface = ""
	}
	req.Auth = &api.AuthSettings{Type: authType, KeyID: 5, Secret: rfc5880Secret, Meticulous: meticulous}
	if _, err := l.EnsureSession(req); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	signer, err := auth.NewSigner(auth.Settings{Type: authType, KeyID: 5, Secret: rfc5880Secret, Meticulous: meticulous})
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return &silentPeer{loop: l, clk: clk, key: req.Key(), signer: signer, machine: machineFor(t, l, req.Key())}
}

// packet builds one packet of the peer, signed with seq.
func (p *silentPeer) packet(state packet.State, seq uint32) transport.Inbound {
	in := xmitSeqPeer(p.key, p.signer, state, p.machine.LocalDiscriminator(), seq, false)
	in.Mode = p.key.Mode
	return in
}

// send delivers one authentic packet of the peer.
func (p *silentPeer) send(state packet.State, seq uint32) {
	p.loop.handleInbound(p.packet(state, seq))
}

// sendForged delivers a packet whose digest is wrong.
func (p *silentPeer) sendForged(state packet.State, seq uint32) {
	in := p.packet(state, seq)
	in.Bytes[len(in.Bytes)-1] ^= 0xFF
	p.loop.handleInbound(in)
}

// tickAt moves the clock to at and runs one timer pass.
func (p *silentPeer) tickAt(at time.Time) {
	p.clk.now = at
	p.loop.tick()
}

// bringUp runs the handshake with seq and seq+1, and requires Up.
func (p *silentPeer) bringUp(t *testing.T, seq uint32) {
	t.Helper()
	p.send(packet.StateDown, seq)
	p.requireState(t, packet.StateInit, "after the Down packet of the peer")
	p.send(packet.StateInit, seq+1)
	p.requireState(t, packet.StateUp, "after the Init packet of the peer")
}

func (p *silentPeer) requireState(t *testing.T, want packet.State, when string) {
	t.Helper()
	if got := p.machine.State(); got != want {
		t.Fatalf("%s: session state %v, want %v", when, got, want)
	}
}

// RFC requirement: RFC5880-6.8.1-13 positive -- a session with each of the four
// authentication types that count, single-hop and multi-hop, is Up and then
// accepts no packet. The tick at exactly twice the Detection Time after the last
// packet makes the session accept an authentic packet whose Sequence Number is
// 1,000,000 ahead of the first one, and the handshake that follows takes it to
// Up. A peer that starts again at Sequence Number 1 comes back the same way.
//
// MUTATION: remove the ForgetSilentPeer call in Loop.tick, or the Forget call
// in Machine.ForgetSilentPeer, and the first packet after the silence is
// dropped, so the session stays Down.
func TestAuthSeqKnownEndsAfterSilence(t *testing.T) {
	for _, resumed := range []struct {
		name string
		seq  uint32
	}{
		{"counts on", 5_000 + silentFarAhead},
		{"starts again", 1},
	} {
		t.Run(resumed.name, func(t *testing.T) {
			eachCountingSession(t, func(t *testing.T, p *silentPeer) {
				p.bringUp(t, 5_000)
				p.tickAt(p.machine.LastReceived().Add(2 * p.machine.DetectionInterval()))
				p.requireState(t, packet.StateDown, "after the silence")
				p.bringUp(t, resumed.seq)
			})
		})
	}
}

// RFC requirement: RFC5880-6.8.1-13 negative -- the number is kept while the
// silence is shorter than twice the Detection Time. After a tick one nanosecond
// before that moment, a session with each of the four authentication types that
// count, single-hop and multi-hop, still drops an authentic packet whose
// Sequence Number is 1,000,000 ahead of the last one, and it still accepts the
// next number.
//
// MUTATION: remove the "2 *" in Machine.ForgetSilentPeer, or its early return,
// and the packet outside the window is accepted.
func TestAuthSeqKnownHoldsBeforeTwoDetectionTimes(t *testing.T) {
	eachCountingSession(t, func(t *testing.T, p *silentPeer) {
		p.bringUp(t, 5_000)
		p.tickAt(p.machine.LastReceived().Add(2*p.machine.DetectionInterval() - time.Nanosecond))
		p.requireState(t, packet.StateDown, "after the silence")

		p.send(packet.StateDown, 5_001+silentFarAhead)
		p.requireState(t, packet.StateDown, "after a packet outside the window")
		p.send(packet.StateDown, 5_002)
		p.requireState(t, packet.StateInit, "after a packet inside the window")
	})
}

// RFC requirement: RFC5880-6.8.1-13 positive -- a packet that Ze drops is not a
// packet received on the session. Authentic packets outside the window and
// packets with a wrong digest arrive at every tenth of the Detection Time, until
// the tick at twice the Detection Time after the last accepted packet, on a
// session with each of the four authentication types that count, single-hop and
// multi-hop. That tick still makes the session accept the next authentic packet,
// whose Sequence Number is outside the old window.
//
// MUTATION: write m.lastRxTime at the start of Machine.Verify, or remove the
// Forget call in Machine.ForgetSilentPeer, and the test fails.
func TestDroppedPacketsDoNotHoldTheWindow(t *testing.T) {
	eachCountingSession(t, func(t *testing.T, p *silentPeer) {
		p.bringUp(t, 5_000)
		heardAt := p.machine.LastReceived()
		step := p.machine.DetectionInterval() / 10
		far := uint32(5_001 + silentFarAhead)
		for i := 1; i < 20; i++ {
			p.tickAt(heardAt.Add(time.Duration(i) * step))
			p.send(packet.StateDown, far)
			p.sendForged(packet.StateDown, 5_002)
			far++
			if got := p.machine.LastReceived(); !got.Equal(heardAt) {
				t.Fatalf("a dropped packet at step %d counted as heard: last received %v, want %v", i, got, heardAt)
			}
		}
		p.requireState(t, packet.StateDown, "after the dropped packets")

		p.tickAt(heardAt.Add(20 * step))
		p.bringUp(t, far)
	})
}

// TestForgedPacketAfterSilenceHoldsOneTick covers what is left to a forger once
// the number is forgotten: its packet sets the number before its digest is
// checked (RFC 5880 Section 6.7.3), so an authentic packet outside that window
// is dropped, and the next tick opens the window again.
//
// MUTATION: make Machine.ForgetSilentPeer act once for each silence instead of
// at every tick, and the session stays Down.
func TestForgedPacketAfterSilenceHoldsOneTick(t *testing.T) {
	eachCountingSession(t, func(t *testing.T, p *silentPeer) {
		p.bringUp(t, 5_000)
		end := p.machine.LastReceived().Add(2 * p.machine.DetectionInterval())
		p.tickAt(end)

		p.sendForged(packet.StateDown, 9_000_000)
		p.send(packet.StateDown, 5_002)
		p.requireState(t, packet.StateDown, "after a forged packet set the number")

		p.tickAt(end.Add(PollInterval))
		p.bringUp(t, 5_002)
	})
}

// TestForgedFirstPacketOnNewSession covers a session that never accepted a
// packet: its silence starts when the session was created.
//
// MUTATION: remove the createdAt branch of Machine.ForgetSilentPeer, and the
// number is cleared one nanosecond too soon; return early on a zero lastRxTime
// instead, and the session never goes Up.
func TestForgedFirstPacketOnNewSession(t *testing.T) {
	eachCountingSession(t, func(t *testing.T, p *silentPeer) {
		end := p.clk.now.Add(2 * p.machine.DetectionInterval())
		p.sendForged(packet.StateDown, 9_000_000)

		p.tickAt(end.Add(-time.Nanosecond))
		p.send(packet.StateDown, 5_000)
		p.requireState(t, packet.StateDown, "before twice the Detection Time")

		p.tickAt(end)
		p.bringUp(t, 5_000)
	})
}

// TestForgetSilentPeerAllocatesNothing holds the rule of the express loop: a
// tick allocates nothing for a session, silent or heard.
//
// MUTATION: allocate in Machine.ForgetSilentPeer.
func TestForgetSilentPeerAllocatesNothing(t *testing.T) {
	p := newSilentPeer(t, packet.AuthTypeMeticulousKeyedSHA1, api.SingleHop)
	p.bringUp(t, 5_000)
	heard := p.clk.now
	silent := heard.Add(2 * p.machine.DetectionInterval())
	if got := testing.AllocsPerRun(100, func() {
		p.machine.ForgetSilentPeer(heard)
		p.machine.ForgetSilentPeer(silent)
	}); got != 0 {
		t.Fatalf("ForgetSilentPeer allocates %v times, want 0", got)
	}
}
