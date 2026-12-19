// Design: docs/architecture/core-design.md -- the lock order of a session: the write path, then s.mu
// Related: session.go -- the lock hierarchy of Session, setSendCtxID
// Related: session_connection.go -- connectionEstablished
// Related: session_negotiate.go -- publishNegotiation
// Related: dynamic_peer_idle.go -- holdsConnection, which runs under the reactor lock

package reactor

import (
	"bufio"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// lockOrderBound is how long a goroutine that nothing blocks may take. A test
// that passes it reports a deadlock instead of hanging the package.
const lockOrderBound = 5 * time.Second

// lockOrderSession is a started session with both OPENs, ready to negotiate or
// to take a connection.
func lockOrderSession(t *testing.T) *Session {
	t.Helper()
	session := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))
	require.NoError(t, session.Start())
	require.NoError(t, session.prepareOpen())
	session.mu.Lock()
	session.peerOpen = &message.Open{Version: 4, MyAS: 65002, HoldTime: 90, BGPIdentifier: 0x02020202}
	session.mu.Unlock()
	return session
}

// requireSessionLocksFree checks that nothing holds the write path or s.mu.
func requireSessionLocksFree(t *testing.T, session *Session) {
	t.Helper()
	require.True(t, session.writeMu.TryLock(), "the write path is still held")
	session.writeMu.Unlock()
	require.True(t, session.mu.TryLock(), "s.mu is still held")
	session.mu.Unlock()
}

// TestWaitForTheWritePathHoldsNoSessionLock starts each function that publishes
// under both locks while a writer holds the write path.
//
// VALIDATES: the lock hierarchy of Session. Each waits for the writer, s.mu is
// free meanwhile, and each then finishes and leaves both locks free.
// PREVENTS: a reader of s.mu that holds r.mu waiting on a writer whose callback
// wants r.mu.
// MUTATION: setSendCtxID, publishNegotiation or connectionEstablished takes s.mu
// before s.writeMu.
func TestWaitForTheWritePathHoldsNoSessionLock(t *testing.T) {
	for _, tc := range []struct {
		name    string
		publish func(*Session) error
	}{
		{"send context", func(s *Session) error {
			s.setSendCtxID(7)
			return nil
		}},
		{"negotiation", func(s *Session) error {
			s.negotiateWith(nil, nil)
			return nil
		}},
		{"connection", func(s *Session) error {
			return s.connectionEstablished(&recordingConn{})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				session := lockOrderSession(t)
				session.writeMu.Lock()
				published := make(chan error, 1)
				go func() { published <- tc.publish(session) }()
				synctest.Wait()
				waits := len(published) == 0
				free := session.mu.TryLock()
				if free {
					session.mu.Unlock()
				}
				session.writeMu.Unlock()
				require.NoError(t, <-published)
				require.True(t, waits, "the publication did not wait for the writer")
				require.True(t, free, "the publication holds s.mu while it waits for the write path")
				requireSessionLocksFree(t, session)
				session.stopSessionTimers()
				session.closeConn()
			})
		})
	}
}

// TestTeardownWaitsForTheWriterWithNoSessionLock tears a connected session down
// while another goroutine writes to it.
//
// VALIDATES: spec-irr-policy-per-session AC-51: the teardown waits for the writer,
// s.mu is free meanwhile, so a holder of r.mu that asks about the session gets its
// answer, and the teardown then sends its Cease and leaves both locks free.
// PREVENTS: a reactor lock held for as long as a peer that takes no data keeps its
// writer busy.
// MUTATION: teardownSession sends the NOTIFICATION with s.mu held.
func TestTeardownWaitsForTheWriterWithNoSessionLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		session := lockOrderSession(t)
		conn := &recordingConn{}
		require.NoError(t, session.connectionEstablished(conn))
		conn.reset()
		session.writeMu.Lock()
		ended := make(chan error, 1)
		go func() { ended <- session.Teardown(message.NotifyCeaseAdminShutdown, "") }()
		synctest.Wait()
		waits := len(ended) == 0
		free := session.mu.TryLock()
		if free {
			session.mu.Unlock()
		}
		session.writeMu.Unlock()
		require.NoError(t, <-ended)
		require.True(t, waits, "the teardown did not wait for the writer")
		require.True(t, free, "the teardown holds s.mu while it waits for the write path")
		requireSessionLocksFree(t, session)
		frames := closeFrames(t, conn.written())
		require.Len(t, frames, 1)
		require.Equal(t, msgtype.TypeNOTIFICATION, msgtype.MessageType(frames[0][18]))
		session.stopSessionTimers()
	})
}

// TestSealedSessionRefusesAConnectionThatWaited seals a session while a
// connection waits for the write path to be installed.
//
// VALIDATES: the seal is read in the hold of s.mu that would publish the
// connection, after the wait, and the refusal gives both locks back.
// PREVENTS: a connection installed on a torn down session, and a refusal that
// leaves the write path held for every later writer.
// MUTATION: the refusal of connectionEstablished releases s.mu alone.
func TestSealedSessionRefusesAConnectionThatWaited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		session := lockOrderSession(t)
		session.writeMu.Lock()
		established := make(chan error, 1)
		go func() { established <- session.connectionEstablished(&recordingConn{}) }()
		synctest.Wait()
		session.seal()
		session.writeMu.Unlock()
		require.ErrorIs(t, <-established, ErrSessionTearingDown)
		requireSessionLocksFree(t, session)
		require.Nil(t, session.Conn())
		session.stopSessionTimers()
	})
}

// TestIdleCheckTakesNoSessionLock asks whether a member has a connection while
// another goroutine holds s.mu.
//
// VALIDATES: holdsConnection, which runs under r.mu, answers without s.mu.
// PREVENTS: every peer of the reactor waiting on one session's lock.
// MUTATION: holdsConnection asks Session.Conn.
func TestIdleCheckTakesNoSessionLock(t *testing.T) {
	_, member, _ := idleMember(t, "185.1.69.61")
	session := NewSession(member.Settings())
	session.transport.Store(connectedTransport(&recordingConn{}))
	member.mu.Lock()
	member.session = session
	member.mu.Unlock()

	session.mu.Lock()
	defer session.mu.Unlock()
	answer := make(chan bool, 1)
	go func() { answer <- member.holdsConnection() }()
	select {
	case holds := <-answer:
		require.True(t, holds)
	case <-time.After(lockOrderBound):
		t.Fatal("holdsConnection waits for s.mu")
	}
}

// pollBriefly waits until reached answers true, and gives up after a short
// time. It gives a goroutine the time to take the lock a defect would hold.
func pollBriefly(reached func() bool) {
	limit := time.NewTimer(200 * time.Millisecond)
	defer limit.Stop()
	for !reached() {
		pause := time.NewTimer(time.Millisecond)
		select {
		case <-limit.C:
			pause.Stop()
			return
		case <-pause.C:
		}
	}
}

// TestWriterCallbackWantingTheReactorLockFinishes builds the cycle of three
// goroutines: a writer whose sent callback wants r.mu, a publication of the send
// context that waits for that writer, and a holder of r.mu that asks about the
// session.
//
// VALIDATES: all three finish, for the end of an idle time and for a reload plan.
// PREVENTS: a daemon whose reactor lock is never released again, reached when a
// dynamic member establishes while a reload runs.
// MUTATION: setSendCtxID takes s.mu before s.writeMu. The reload plan then waits
// for s.mu for good. The idle time asks for no s.mu, so its case needs
// holdsConnection broken too (TestIdleCheckTakesNoSessionLock).
func TestWriterCallbackWantingTheReactorLockFinishes(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold func(t *testing.T, r *Reactor, member *Peer) func()
	}{
		{"end of an idle time", func(_ *testing.T, r *Reactor, member *Peer) func() {
			r.scheduleDynamicPeerCleanup(member)
			fired := member.idleTimer
			return func() { r.removeIdleDynamicPeer(member, fired) }
		}},
		{"reload plan", func(t *testing.T, r *Reactor, _ *Peer) func() {
			t.Helper()
			next := dynamicReloadGroup(t)
			next.Settings.ReceiveHoldTime = 30 * time.Second
			return func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				if _, _, err := r.planDynamicGroupsLocked([]*DynamicGroupConfig{next}, "test", false); err != nil {
					t.Errorf("the reload plan was refused: %v", err)
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, member, _ := idleMember(t, "185.1.69.62")
			session := NewSession(member.Settings())
			conn := &recordingConn{}
			session.wireWriter = &observedBGPWriter{writer: conn, session: session}
			session.bufWriter = bufio.NewWriter(session.wireWriter)
			session.conn = conn
			session.transport.Store(connectedTransport(conn))
			entered, proceed := make(chan struct{}), make(chan struct{})
			peers := make(chan int, 1)
			session.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte,
				_ *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection,
				_ BufHandle, _ map[string]any, _ string, _ uint64,
			) bool {
				close(entered)
				<-proceed
				r.mu.RLock()
				defer r.mu.RUnlock()
				peers <- len(r.peers)
				return false
			}
			member.mu.Lock()
			member.session = session
			member.mu.Unlock()
			hold := tc.hold(t, r, member)

			written := make(chan error, 1)
			go func() { written <- session.writeMessageWithin(conn, message.NewKeepalive(), time.Second) }()
			select {
			case <-entered:
			case <-time.After(lockOrderBound):
				t.Fatal("the writer never reached its sent callback")
			}

			published := make(chan struct{})
			go func() {
				defer close(published)
				session.setSendCtxID(7)
			}()
			pollBriefly(func() bool {
				if !session.mu.TryRLock() {
					return true
				}
				session.mu.RUnlock()
				return false
			})

			held := make(chan struct{})
			go func() {
				defer close(held)
				hold()
			}()
			pollBriefly(func() bool {
				select {
				case <-held:
					return true
				default:
				}
				if !r.mu.TryRLock() {
					return true
				}
				r.mu.RUnlock()
				return false
			})
			close(proceed)

			bound := time.After(lockOrderBound)
			select {
			case <-held:
			case <-bound:
				t.Fatal("deadlock: the holder of r.mu waits for the session")
			}
			select {
			case err := <-written:
				require.NoError(t, err)
			case <-bound:
				t.Fatal("deadlock: the writer's callback waits for r.mu")
			}
			select {
			case <-published:
			case <-bound:
				t.Fatal("deadlock: the publication waits for the write path")
			}
			require.Equal(t, 1, <-peers)
		})
	}
}
