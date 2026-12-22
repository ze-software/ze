// Design: docs/architecture/behavior/peer-lifecycle.md -- independent incoming BFD lifecycle.
// Related: rfc4271_incoming_listener_test.go -- actual TCP listener and outgoing control.
// RFC: standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt -- Sections 8.3.1 and 8.3.5.
package reactor

import (
	"bytes"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// readNextKeepalive reads up to the next KEEPALIVE. An Established session can
// send UPDATEs first, such as End-of-RIB.
func readNextKeepalive(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		packet, err := core4271ReadMessage(conn)
		if err != nil {
			t.Fatal(err)
		}
		kind := msgtype.MessageType(packet[message.HeaderLen-1])
		if kind == msgtype.TypeKEEPALIVE {
			return
		}
		if kind != msgtype.TypeUPDATE {
			t.Fatalf("message type %d, want a KEEPALIVE: %x", kind, packet)
		}
	}
}

// TestIncomingCandidateSendsPeriodicKeepalives keeps an incoming connection
// private in OpenConfirm, beside an outgoing session that waits for its OPEN.
// The hold time is 9 s, so a KEEPALIVE is due every 2.25 s to 3 s.
//
// VALIDATES: the private connection sends a periodic KEEPALIVE, and sends the
// next one after it is adopted. Both hold for a plain peer, and for one whose
// KEEPALIVE Ze holds for a 4 s BFD hold-down.
// PREVENTS: a KeepaliveTimer that starts only at adoption, or stops there.
func TestIncomingCandidateSendsPeriodicKeepalives(t *testing.T) {
	for _, holdDown := range []bool{false, true} {
		name := "plain"
		if holdDown {
			name = "bfd-hold-down"
		}
		t.Run(name, func(t *testing.T) {
			r, peer, original, outgoing, timerClock := incomingListenerPeer(t, true, time.Minute, func(peer *Peer) {
				if holdDown {
					peer.settings.BFD = &BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: 4000}
					peer.settings.Capabilities = []capability.Capability{&capability.BFDStrictMode{}}
				}
			})
			delayOpenAwait(t, original.holdsOpen)
			timerClock.Add(time.Minute)
			delayOpenReadType(t, outgoing, 1)
			delayOpenAwait(t, func() bool { return original.State() == fsm.StateOpenSent })
			incoming := incomingListenerDial(t, r)
			var candidate *incomingCandidate
			delayOpenAwait(t, func() bool {
				peer.mu.RLock()
				defer peer.mu.RUnlock()
				var ok bool
				candidate, ok = peer.pending.(*incomingCandidate)
				return ok && candidate.session.holdsOpen()
			})
			session := candidate.session
			// The hold, keepalive and hold-down timers all start after this.
			session.timers.SetClock(timerClock)
			var bfdUp atomic.Bool
			if holdDown {
				session.setBFDStateReader(func() (api.State, time.Time, bool) {
					if bfdUp.Load() {
						return api.StateUp, time.Time{}, true
					}
					return api.StateDown, time.Time{}, true
				})
			}

			body := openBodyWithBFDStrict(9)
			body[1], body[2] = 0xfd, 0xe9 // Configured remote AS 65001.
			frame := append(bytes.Repeat([]byte{0xff}, 16), 0, byte(19+len(body)), 1)
			if _, err := incoming.Write(append(frame, body...)); err != nil {
				t.Fatal(err)
			}
			delayOpenReadType(t, incoming, 1)
			if holdDown {
				delayOpenAwait(t, func() bool { return session.fsm.BfdSubState() != fsm.SubStateNone })
				bfdUp.Store(true)
				peer.deliverBFDEvent(fsm.EventBfdUp)
			}
			delayOpenReadType(t, incoming, 4)
			delayOpenAwait(t, func() bool { return session.State() == fsm.StateOpenConfirm })
			if holdDown {
				delayOpenWrite(t, incoming, &message.Keepalive{})
				delayOpenAwait(t, session.timers.IsBfdHoldDownTimerRunning)
			}
			delayOpenNoBytes(t, incoming)

			timerClock.Add(3 * time.Second)
			readNextKeepalive(t, incoming)
			if peer.currentSession() != original {
				t.Fatal("the connection must still be private for this KEEPALIVE")
			}

			if holdDown {
				timerClock.Add(time.Second) // The end of the hold-down.
			} else {
				delayOpenWrite(t, incoming, &message.Keepalive{})
			}
			delayOpenAwait(t, func() bool {
				return peer.currentSession() == session && session.State() == fsm.StateEstablished
			})
			timerClock.Add(3 * time.Second)
			readNextKeepalive(t, incoming)
		})
	}
}

// TestIncomingCandidateBFDReleaseKeepsOriginalSession proves the actual
// incoming listener's private FSM receives BFD release, then transfers its
// existing socket/reader to the selected epoch without a second OPEN.
func TestIncomingCandidateBFDReleaseKeepsOriginalSession(t *testing.T) {
	r, peer, original, outgoing, timerClock := incomingListenerPeer(t, true, time.Minute, func(peer *Peer) {
		peer.settings.BFD = &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}
		peer.settings.Capabilities = []capability.Capability{&capability.BFDStrictMode{}}
	})
	delayOpenAwait(t, original.holdsOpen)
	timerClock.Add(time.Minute)
	delayOpenReadType(t, outgoing, 1)
	delayOpenAwait(t, func() bool { return original.State() == fsm.StateOpenSent })
	incoming := incomingListenerDial(t, r)
	var candidate *incomingCandidate
	delayOpenAwait(t, func() bool {
		peer.mu.RLock()
		defer peer.mu.RUnlock()
		var ok bool
		candidate, ok = peer.pending.(*incomingCandidate)
		return ok && candidate.session.holdsOpen()
	})
	reader := candidate.session.bufReader
	body := openBodyWithBFDStrict(9)
	body[1], body[2] = 0xfd, 0xe9 // Configured remote AS 65001.
	frame := append(bytes.Repeat([]byte{0xff}, 16), 0, byte(19+len(body)), 1)
	if _, err := incoming.Write(append(frame, body...)); err != nil {
		t.Fatal(err)
	}
	delayOpenReadType(t, incoming, 1)
	delayOpenAwait(t, func() bool { return candidate.session.fsm.BfdSubState() != fsm.SubStateNone })
	if peer.currentSession() != original {
		t.Fatal("BFD-pending candidate replaced the useful OpenSent incumbent")
	}
	delayOpenNoBytes(t, incoming)
	peer.deliverBFDEvent(fsm.EventBfdUp)
	delayOpenReadType(t, incoming, 4)
	delayOpenWrite(t, incoming, &message.Keepalive{})
	delayOpenAwait(t, func() bool {
		return peer.currentSession() == candidate.session && candidate.session.State() == fsm.StateEstablished
	})
	if candidate.session.bufReader != reader {
		t.Fatal("promotion replaced the incoming buffered reader")
	}
	if got := peer.Stats().OpensSent; got != 2 {
		t.Fatalf("promotion emitted a duplicate local OPEN: total=%d, want original plus candidate", got)
	}
	if candidate.session.fsm.BfdSubState() != fsm.SubStateNone {
		t.Fatal("promoted candidate retained its BFD pending sub-state")
	}
}
