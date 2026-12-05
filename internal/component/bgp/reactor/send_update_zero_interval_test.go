// Design: docs/architecture/behavior/fsm-established.md -- outbound UPDATE timing.
// Related: delay_open_test.go -- real Peer.run, socket and timer-clock fixture.
// Related: peer_send.go -- Peer.SendUpdate, the entry point this file drives.
// Related: session_write.go -- SendUpdate and the destination writer.
//
// Ze applies no route-advertisement interval: its value is zero, and nothing
// between Peer.SendUpdate, Session.SendUpdate and sendUpdateCounted waits on a
// clock before the frame is written and flushed. RFC 4271 Section 10 only
// suggests 30 seconds for EBGP and says an implementation "MAY allow the other
// timers to be configurable", so zero is Ze's contract, not an RFC
// requirement, and this file carries no RFC tag. The proposal
// plan/proposals/spec-bgp-mrai-pacing.md keeps it: its decision table records
// the optional positive interval as "Not adopted; default remains zero", and
// its proposed AC-1 preserves today's output at zero. This file covers the
// Peer.SendUpdate rail alone; the other writers are owed by the proposal's
// TestMRAIZeroPreservesAllWriterRails.

package reactor

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/test/sim"
)

// mraiPeer uses an actual Peer lifecycle and TCP handshake. Zero hold time
// isolates UPDATE delivery from keepalive, hold and SendHold expirations. The
// fake clock is installed and never advanced, so any write that waited on
// protocol time would never reach the socket. The Peer owns and joins the
// session through startDelayOpenPeer's cleanup.
func mraiPeer(t *testing.T) (*Peer, net.Conn) {
	t.Helper()
	clock := sim.NewFakeClock(time.Now())
	peer, session, far, _ := startDelayOpenPeer(t, false, 0, func(p *Peer) {
		p.SetClock(clock)
		p.settings.ReceiveHoldTime = 0
		acceptingPolicies(t, p.settings)
	})
	// startDelayOpenPeer replaces the protocol-timer clock before the dial.
	// Reunite it with the session's clock before negotiating or sending routes.
	session.timers.SetClock(clock)
	remote := delayOpenRemote(0x02020202)
	remote.HoldTime = 0
	// RFC 4271 Sections 4.2 and 8.2.2: establish through real wire messages.
	delayOpenWrite(t, far, remote)
	delayOpenReadType(t, far, 4)
	delayOpenWrite(t, far, message.NewKeepalive())
	delayOpenAwait(t, func() bool {
		return session.State() == fsm.StateEstablished &&
			peer.State() == PeerStateEstablished && !peer.pendingSync()
	})
	return peer, far
}

func mraiAnnouncement(nextHop byte) *message.Update {
	return &message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN IGP.
			0x40, 2, 4, 2, 1, 0xfd, 0xe8, // AS_SEQUENCE 65000 (two-octet session).
			0x40, 3, 4, 192, 0, 2, nextHop,
		},
		NLRI: []byte{24, 203, 0, 113},
	}
}

// mraiReadRoute skips only the initial empty IPv4 End-of-RIB. Every
// other packet is an assertion: a NOTIFICATION cannot masquerade as no route.
// The five-second wall-time window bounds observation, not simulated protocol
// time.
func mraiReadRoute(t *testing.T, far net.Conn) ([]byte, bool) {
	t.Helper()
	require.NoError(t, far.SetReadDeadline(time.Now().Add(5*time.Second)))
	defer func() { require.NoError(t, far.SetReadDeadline(time.Time{})) }()
	for range 4 {
		packet, err := core4271ReadMessage(far)
		if err != nil {
			if timeout, ok := errors.AsType[net.Error](err); ok {
				if timeout.Timeout() {
					return nil, false
				}
			}
			t.Fatalf("UPDATE wire observation failed: %v", err)
		}
		require.Equal(t, byte(2), packet[18], "the observation must stay on an Established UPDATE stream")
		if len(packet) == 23 {
			require.Equal(t, []byte{0, 0, 0, 0}, packet[19:], "only an empty End-of-RIB may be skipped")
			continue
		}
		return packet, true
	}
	t.Fatal("unexpected repeated End-of-RIB packets")
	return nil, false
}

func mraiRequireRoute(t *testing.T, far net.Conn, update *message.Update) {
	t.Helper()
	packet, ok := mraiReadRoute(t, far)
	require.True(t, ok, "the selected route must reach the real destination socket")
	require.Equal(t, message.PackTo(update, nil), packet)
}

// VALIDATES: with Ze's zero route-advertisement interval, every UPDATE handed
// to Peer.SendUpdate reaches the real destination socket byte-exact and in
// send order, with no fake-clock advance: the first route to 203.0.113.0/24,
// two replacement routes for it and its withdrawal. Each frame equals
// message.PackTo of the sent UPDATE; only the empty IPv4 End-of-RIB is
// skipped, and a NOTIFICATION, any other packet or a read error fails.
// PREVENTS: an interval gate, coalescing or cancellation on this rail holding
// back, merging or dropping an UPDATE to a common destination.
func TestSendUpdateZeroIntervalDeliversEachUpdateExact(t *testing.T) {
	peer, far := mraiPeer(t)
	first := mraiAnnouncement(11)
	require.NoError(t, peer.SendUpdate(first))
	mraiRequireRoute(t, far, first)

	// Sent back to back with no read between them, as the removed pacing
	// probes drove them, so a writer that held, merged or canceled pending
	// work for the destination would miss or reorder a frame below.
	replacement := mraiAnnouncement(12)
	latest := mraiAnnouncement(13)
	withdrawal := &message.Update{WithdrawnRoutes: []byte{24, 203, 0, 113}}
	sent := []*message.Update{replacement, latest, withdrawal}
	for _, update := range sent {
		require.NoError(t, peer.SendUpdate(update))
	}
	for _, update := range sent {
		mraiRequireRoute(t, far, update)
	}
}
