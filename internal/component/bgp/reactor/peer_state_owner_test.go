// Design: docs/architecture/core-design.md -- BGP reactor, whose session the peer's state speaks for
// Related: peer.go -- setConnectingOf, teardownOf
// Related: forward_pool.go -- teardownPeerAfterForwardPanic
package reactor

import (
	"bufio"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/family"
)

// reconnectingConn runs reconnect when it is closed, so the peer's run loop has
// moved on before the teardown that closed the connection returns.
type reconnectingConn struct {
	recordingConn
	once      sync.Once
	reconnect func()
}

func (c *reconnectingConn) Close() error {
	c.once.Do(c.reconnect)
	return nil
}

// newTeardownPeer is an Established peer whose session runs onClose when its
// connection closes.
func newTeardownPeer(t *testing.T, onClose func(*Peer)) (*Peer, *Session) {
	t.Helper()
	peer, _ := newEstablishedRecordingPeer(t, "192.0.2.2", family.IPv4Unicast)
	t.Cleanup(peer.health.stop)
	session := peer.currentSession()
	conn := &reconnectingConn{reconnect: func() { onClose(peer) }}
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
	session.mu.Unlock()
	return peer, session
}

// VALIDATES: a teardown that returns after the peer's next session established
// leaves that session's state alone: the peer stays Established and one
// connection was lost. With no next session the peer is Connecting. Both the
// peer-level teardown and the one that names its session are driven.
// PREVENTS: a live session read as down for the rest of its life, because the
// teardown of the session before it wrote Connecting last.
func TestTeardownLeavesTheStateOfTheNextSession(t *testing.T) {
	teardowns := map[string]func(*testing.T, *Peer, *Session){
		"whichever session": func(t *testing.T, peer *Peer, _ *Session) {
			t.Helper()
			require.NoError(t, peer.Teardown(message.NotifyCeaseAdminReset, ""))
		},
		"the named session": func(_ *testing.T, peer *Peer, ended *Session) {
			peer.restartForBinding(ended, []string{"monitor"}, "test restart")
		},
	}
	for name, teardown := range teardowns {
		t.Run(name+" replaced", func(t *testing.T) {
			var next *Session
			peer, ended := newTeardownPeer(t, func(peer *Peer) {
				// What the run loop publishes, in its order: the leave of the
				// ended session, the next session, then its Established.
				peer.setState(PeerStateConnecting)
				next, _ = newSendRefreshBoundSession(t, peer, testSendRefreshSessionID+1)
				peer.mu.Lock()
				peer.setSessionLocked(next)
				peer.mu.Unlock()
				peer.establishedSession.Store(next)
				peer.setState(PeerStateEstablished)
			})

			teardown(t, peer, ended)

			require.NotNil(t, next, "the teardown never closed the connection")
			require.Same(t, next, peer.currentSession())
			require.Equal(t, PeerStateEstablished, peer.State())
			require.Equal(t, uint32(1), peer.health.FlapCount(), "only the ended session was lost")
		})
		t.Run(name+" not replaced", func(t *testing.T) {
			peer, ended := newTeardownPeer(t, func(*Peer) {})

			teardown(t, peer, ended)

			require.Same(t, ended, peer.currentSession())
			require.Equal(t, PeerStateConnecting, peer.State())
		})
	}
}

// VALIDATES: the state the forward worker writes after a panic, and what is
// derived from it, change under one hold of the lock that publishes the peer's
// next session. The test holds the health record, the last thing to change, so
// the worker stops between the new state and the end of its write.
// PREVENTS: a next session published, and established, between the two. The
// worker's Connecting would then be what the state gauge and the health record
// keep for a session that is up.
func TestForwardPanicTeardownWritesStateUnderTheSessionLock(t *testing.T) {
	peer, session := newTeardownPeer(t, func(*Peer) {})

	peer.health.mu.Lock()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		teardownPeerAfterForwardPanic([]fwdItem{{peer: peer, session: session}})
	}()

	deadline := time.Now().Add(signalBound)
	for peer.State() == PeerStateEstablished && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	written := peer.State()
	publishable := peer.mu.TryLock()
	if publishable {
		peer.mu.Unlock()
	}
	peer.health.mu.Unlock()
	awaitSignal(t, ended, "the teardown never returned")

	require.Equal(t, PeerStateConnecting, written, "the worker never wrote the state")
	require.False(t, publishable, "a next session could be published before the state write of the ended one finished")
}
