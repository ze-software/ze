// Design: docs/architecture/behavior/peer-lifecycle.md -- a connection that arrives while its peer is being replaced
// Related: peer_replacement.go -- beginPeerReplacement, awaitPeerReplacement, endPeerReplacement
// Related: peer_inbound_held_test.go -- a connection the replaced peer already held
// Related: peer_replacement_password_test.go -- a commit that changes the TCP-MD5 password of the peer
// Related: inbound_refusal_diagnostic_test.go -- what a refused connection tells the operator

package reactor

import (
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const replacementTestPeer = "10.0.0.1"

// replacementTestWait bounds every wait for a state. It is reached only when
// the state never comes, which is the defect.
const replacementTestWait = 5 * time.Second

// replacementTestConn is a connection from the replaced peer's address. It
// records Close, so a test reads whether the reactor reset the neighbor, and
// every octet the reactor writes, which a net.Pipe would hold until a reader
// takes it.
//
// local is the address of Ze that the neighbor connected to. A test that does
// not set it gets the address of the pipe, which is no TCP address.
type replacementTestConn struct {
	net.Conn
	local  netip.AddrPort
	remote netip.AddrPort
	closed atomic.Bool
	wrote  syncBuffer
}

func (c *replacementTestConn) LocalAddr() net.Addr {
	if c.local.IsValid() {
		return net.TCPAddrFromAddrPort(c.local)
	}
	return c.Conn.LocalAddr()
}

func (c *replacementTestConn) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(c.remote) }

func (c *replacementTestConn) Write(p []byte) (int, error) { return c.wrote.Write(p) }

func (c *replacementTestConn) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}

func newReplacementTestConn(t *testing.T, remote string) *replacementTestConn {
	t.Helper()
	near, far := net.Pipe()
	t.Cleanup(func() { require.NoError(t, far.Close()) })
	return &replacementTestConn{Conn: near, remote: netip.MustParseAddrPort(remote)}
}

// removalProbe runs during in the removal down of a replacement: after the old
// peer left the reactor and before the new one is added.
type removalProbe struct{ during func() }

func (p removalProbe) CapturePeerStateChange(*plugin.PeerInfo, rpc.SessionState, string) func() {
	return p.during
}

func setRemovalProbe(r *Reactor, during func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removalEvents = removalProbe{during: during}
}

// waitingInbound reads the arrival number of the connection that waits for the
// peer at replacementTestPeer, or zero when none waits.
func waitingInbound(r *Reactor) uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	replacement := r.replacementForLocked(netip.MustParseAddr(replacementTestPeer))
	if replacement == nil {
		return 0
	}
	return replacement.newest
}

// routeTestConn hands conn to the reactor the way a listener does, on a
// goroutine of its own. The channel is closed when the reactor is done with it.
func routeTestConn(r *Reactor, conn net.Conn) <-chan struct{} {
	routed := make(chan struct{})
	go func() {
		defer close(routed)
		r.handleConnection(conn)
	}()
	return routed
}

// requireHeldOrClosed returns once conn waits for the replaced peer, or once the
// reactor closed it, which is the defect the caller then reports.
func requireHeldOrClosed(t *testing.T, r *Reactor, conn *replacementTestConn) {
	t.Helper()
	require.Eventually(t, func() bool {
		if conn.closed.Load() {
			return true
		}
		return waitingInbound(r) != 0
	}, replacementTestWait, time.Millisecond, "the connection was neither held nor closed")
}

func requireRouted(t *testing.T, routed <-chan struct{}) {
	t.Helper()
	select {
	case <-routed:
	case <-time.After(replacementTestWait):
		require.FailNow(t, "the connection still waits, and nothing is left to wait for")
	}
}

// requireHolds checks that peer holds conn, open, in the slot its run loop
// takes it from, and closes it.
func requireHolds(t *testing.T, peer *Peer, conn *replacementTestConn) {
	t.Helper()
	require.False(t, conn.closed.Load(), "the reactor reset a configured neighbor while it replaced the peer")
	arrival, isSocket := peer.takeInboundConnection().(*incomingSocket)
	require.True(t, isSocket, "the peer holds no connection")
	require.Same(t, conn, arrival.conn, "the peer holds another connection")
	require.Empty(t, conn.wrote.String(), "the reactor wrote to a connection that no session has")
	require.NoError(t, conn.Close())
}

// requireRejected checks that the reactor wrote Cease, Connection Rejected
// (RFC 4486 Section 4) on conn, nothing else, and closed it.
func requireRejected(t *testing.T, conn *replacementTestConn) {
	t.Helper()
	require.True(t, conn.closed.Load(), "the refused connection was left open")
	require.Equal(t, message.PackTo(&message.Notification{
		ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseConnectionRejected,
	}, nil), []byte(conn.wrote.String()), "the neighbor was not told Cease, Connection Rejected")
}

// rebuildWithProbe starts a borrow-mode reactor whose one peer is held by the
// start barrier, then rebuilds the running configuration so that the peer is
// replaced. during runs between the removal and the addition.
func rebuildWithProbe(t *testing.T, during func(r *Reactor)) *Reactor {
	t.Helper()
	var changed atomic.Bool
	base := testTreeReload(t)
	reload := func(tree map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		peers, globals, groups, err := base(tree)
		if err != nil {
			return peers, globals, groups, err
		}
		if changed.Load() {
			for _, ps := range peers {
				ps.ReceiveHoldTime = 30 * time.Second
			}
		}
		return peers, globals, groups, nil
	}
	r, _ := heldTestReactor(t, reload, map[string]testPeer{
		"peer1": {remoteIP: replacementTestPeer, remoteAS: "65002", localAS: "65001", holdTime: "90"},
	})
	t.Cleanup(func() { stopAndWait(t, r) })

	before := peerAt(t, r, replacementTestPeer)
	ran := false
	setRemovalProbe(r, func() {
		ran = true
		during(r)
	})

	changed.Store(true)
	require.NoError(t, r.RebuildRunningPeers())
	require.True(t, ran, "nothing ran between the removal and the addition, so this test proves nothing")
	require.NotSame(t, before, peerAt(t, r, replacementTestPeer), "the rebuild must replace the peer")
	return r
}

// peerReplacer replaces the one configured peer of r by next, under j.
type peerReplacer struct {
	name  string
	apply func(r *Reactor, next *PeerSettings, j configJournal) error
}

// peerReplacers are the two ways a commit replaces a peer.
func peerReplacers() []peerReplacer {
	return []peerReplacer{
		{name: "reconcile", apply: func(r *Reactor, next *PeerSettings, j configJournal) error {
			return (&reactorAPIAdapter{r: r}).reconcilePeersJournaled([]*PeerSettings{next}, Globals{}, dynamicGroupsNotRead, "test", j)
		}},
		{name: "modify-peer", apply: func(r *Reactor, next *PeerSettings, j configJournal) error {
			r.SetReloadFunc(func(string) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
				return []*PeerSettings{next}, Globals{}, nil, nil
			})
			r.config.ConfigPath = "replacement.conf"
			op := rpc.ConfigOperation{Type: configop.ModifyPeer, Params: rpc.ConfigOperationParams{Peer: next.Name}}
			_, err := r.ApplyConfigOperation(&op, j)
			return err
		}},
	}
}

// coveredTestReactor returns a reactor with one configured peer at
// replacementTestPeer and a dynamic group whose range covers that address.
func coveredTestReactor(t *testing.T) (*Reactor, *PeerSettings) {
	t.Helper()
	return coveredTestReactorWithPassword(t, "")
}

// coveredTestReactorWithPassword is coveredTestReactor for a peer whose
// TCP-MD5 password is password.
func coveredTestReactorWithPassword(t *testing.T, password string) (*Reactor, *PeerSettings) {
	t.Helper()
	r := New(&Config{})
	// A test may build a member of the group below, and the reactor never runs.
	endIdleTimesAtCleanup(t, r)
	settings := NewPeerSettings(netip.MustParseAddr(replacementTestPeer), 65001, 65002, 0x01020301)
	settings.Name = "edge"
	settings.MD5Key = password
	settings.Connection = ConnectionBoth
	r.SetDynamicGroups([]*DynamicGroupConfig{newTestDynamicGroup("ix", []string{"10.0.0.0/24"}, 100)})
	require.NoError(t, r.AddPeer(settings))
	return r, settings
}

// TestInboundDuringPeerReplacementReachesTheNewPeer checks that a connection
// from a configured neighbor is held, not reset, when it arrives while a
// reconcile has removed the neighbor's old peer and not yet added the new one.
//
// Method: the removal down runs in exactly that gap. From there the test hands
// the reactor a connection the way a listener does, on a goroutine of its own,
// and lets the rebuild go on once the connection waits, or once the reactor
// closed it, which is the defect. The new peer MUST then hold that same
// connection, open, in the slot its run loop takes it from.
//
// VALIDATES: routeInbound waits for the replacement of a configured peer.
// PREVENTS: a neighbor that dials while Ze starts being reset with no log
// line, and, when it dials only once, never getting a session.
func TestInboundDuringPeerReplacementReachesTheNewPeer(t *testing.T) {
	conn := newReplacementTestConn(t, replacementTestPeer+":50000")
	var routed <-chan struct{}
	r := rebuildWithProbe(t, func(r *Reactor) {
		routed = routeTestConn(r, conn)
		requireHeldOrClosed(t, r, conn)
	})
	requireRouted(t, routed)
	requireHolds(t, peerAt(t, r, replacementTestPeer), conn)
}

// TestReplacedPeerKeepsItsAddress checks both ways a commit replaces a peer,
// and a change that gives the new peer another key.
//
// Method: in the gap, a connection from the neighbor MUST wait, and the dynamic
// group whose range covers the neighbor MUST create no member at its address.
// After the commit the new configured peer holds the connection. The control at
// the end removes the peer for good: the same group then does create a member,
// so the refusal in the gap came from the replacement.
//
// VALIDATES: reconcilePeersJournaled and replacePeerForOperation mark the
// address, and tryCreateDynamicPeerEligible reads the mark.
// PREVENTS: a dynamic member taking the address, so that the commit fails with
// ErrPeerExists; and a changed remote port leaving the neighbor unmarked.
func TestReplacedPeerKeepsItsAddress(t *testing.T) {
	changes := []struct {
		name   string
		change func(next *PeerSettings)
	}{
		{name: "hold time", change: func(next *PeerSettings) { next.ReceiveHoldTime = 30 * time.Second }},
		{name: "remote port", change: func(next *PeerSettings) { next.Port = 1800 }},
	}
	for _, replacer := range peerReplacers() {
		for _, change := range changes {
			t.Run(replacer.name+"/"+change.name, func(t *testing.T) {
				r, settings := coveredTestReactor(t)
				address := settings.Address
				conn := newReplacementTestConn(t, replacementTestPeer+":50000")
				var routed <-chan struct{}
				setRemovalProbe(r, func() {
					routed = routeTestConn(r, conn)
					requireHeldOrClosed(t, r, conn)
					require.Nil(t, r.tryCreateDynamicPeer(address), "a dynamic member took the address of a configured peer")
				})

				next := *settings
				change.change(&next)
				require.NoError(t, replacer.apply(r, &next, &testJournal{}))
				require.NotNil(t, routed, "nothing ran between the removal and the addition, so this test proves nothing")
				requireRouted(t, routed)
				peer := peerAt(t, r, replacementTestPeer)
				require.False(t, peer.Settings().IsDynamic)
				requireHolds(t, peer, conn)

				setRemovalProbe(r, func() {})
				require.NoError(t, r.RemovePeer(address))
				require.NotNil(t, r.tryCreateDynamicPeer(address), "control: the group must cover the address")
			})
		}
	}
}

// errTestAddRefused stands for the failure of the addition.
var errTestAddRefused = errors.New("the addition was refused")

// addRefusingJournal refuses the first step recorded once refuse is set, with
// no rollback of its own: the caller rolls back, as the configuration
// transaction does.
type addRefusingJournal struct {
	testJournal
	refuse bool
}

func (j *addRefusingJournal) Record(apply, undo func() error) error {
	if j.refuse {
		return errTestAddRefused
	}
	return j.testJournal.Record(apply, undo)
}

// TestFailedReplacementKeepsTheAddressUntilTheRollback checks a commit whose
// addition fails.
//
// Method: a connection waits in the gap, then the addition is refused. Between
// that failure and the rollback the connection MUST still wait, and the group
// that covers the address MUST create no member. The rollback then puts the old
// peer back, and that peer holds the connection.
//
// VALIDATES: the undo of the removal, and nothing before it, ends the mark.
// PREVENTS: a waiting connection creating a dynamic member at the address, so
// that the rollback is refused with ErrPeerExists and the peer is lost.
func TestFailedReplacementKeepsTheAddressUntilTheRollback(t *testing.T) {
	for _, replacer := range peerReplacers() {
		t.Run(replacer.name, func(t *testing.T) {
			r, settings := coveredTestReactor(t)
			conn := newReplacementTestConn(t, replacementTestPeer+":50000")
			journal := &addRefusingJournal{}
			var routed <-chan struct{}
			setRemovalProbe(r, func() {
				journal.refuse = true
				routed = routeTestConn(r, conn)
				requireHeldOrClosed(t, r, conn)
			})

			next := *settings
			next.ReceiveHoldTime = 30 * time.Second
			require.ErrorIs(t, replacer.apply(r, &next, journal), errTestAddRefused)
			require.True(t, r.peerBeingReplaced(settings.Address), "the failed commit gave the address away before its rollback")
			require.Nil(t, r.tryCreateDynamicPeer(settings.Address), "a dynamic member took the address before the rollback")

			require.Empty(t, journal.Rollback(), "the rollback could not put the old peer back")
			requireRouted(t, routed)
			require.False(t, r.peerBeingReplaced(settings.Address), "the rollback left the address marked")
			peer := peerAt(t, r, replacementTestPeer)
			require.Equal(t, settings.ReceiveHoldTime, peer.Settings().ReceiveHoldTime)
			requireHolds(t, peer, conn)
		})
	}
}

// TestRolledBackReplacementKeepsTheAddress checks the rollback of a replacement
// that succeeded, as when a later step of the same commit fails.
//
// Method: the rollback removes the new peer and puts the old one back, and the
// removal down runs between the two. There the address MUST be marked, and it
// MUST NOT be once the rollback is over, or the neighbor would wait for ever.
//
// VALIDATES: the undo of the addition marks the address, and the undo of the
// removal ends the mark.
// PREVENTS: a rollback resetting the neighbor, or losing the peer to a dynamic
// member.
func TestRolledBackReplacementKeepsTheAddress(t *testing.T) {
	for _, replacer := range peerReplacers() {
		t.Run(replacer.name, func(t *testing.T) {
			r, settings := coveredTestReactor(t)
			journal := &testJournal{}
			next := *settings
			next.ReceiveHoldTime = 30 * time.Second
			require.NoError(t, replacer.apply(r, &next, journal))
			require.False(t, r.peerBeingReplaced(settings.Address), "the commit left the address marked")

			ran := false
			setRemovalProbe(r, func() {
				ran = true
				require.True(t, r.peerBeingReplaced(settings.Address), "the rollback gave the address away")
				require.Nil(t, r.tryCreateDynamicPeer(settings.Address), "a dynamic member took the address during the rollback")
			})
			require.Empty(t, journal.Rollback())
			require.True(t, ran, "the rollback removed nothing, so this test proves nothing")
			require.False(t, r.peerBeingReplaced(settings.Address), "the rollback left the address marked")
			require.Equal(t, settings.ReceiveHoldTime, peerAt(t, r, replacementTestPeer).Settings().ReceiveHoldTime)
		})
	}
}

// TestLaterInboundTakesThePlaceOfAnEarlierOne checks a neighbor that gives up
// on its first connection and opens another while its peer is being replaced.
//
// Method: both connections arrive in the gap, one after the other. The first
// MUST be told Cease, Connection Rejected and closed as soon as the second
// waits, before the replacement ends, and the new peer MUST hold the second.
//
// VALIDATES: joinPeerReplacement keeps the newest connection alone.
// PREVENTS: the two racing for the new peer's slot, so that the dead one can
// displace the live one.
func TestLaterInboundTakesThePlaceOfAnEarlierOne(t *testing.T) {
	first := newReplacementTestConn(t, replacementTestPeer+":50000")
	second := newReplacementTestConn(t, replacementTestPeer+":50001")
	var firstRouted, secondRouted <-chan struct{}
	r := rebuildWithProbe(t, func(r *Reactor) {
		firstRouted = routeTestConn(r, first)
		require.Eventually(t, func() bool { return waitingInbound(r) != 0 },
			replacementTestWait, time.Millisecond, "the first connection does not wait")
		earlier := waitingInbound(r)
		secondRouted = routeTestConn(r, second)
		require.Eventually(t, func() bool { return waitingInbound(r) > earlier },
			replacementTestWait, time.Millisecond, "the second connection does not wait")
		require.Eventually(t, first.closed.Load, replacementTestWait, time.Millisecond,
			"the earlier connection still waits beside the later one")
	})
	requireRouted(t, firstRouted)
	requireRouted(t, secondRouted)
	requireRejected(t, first)
	requireHolds(t, peerAt(t, r, replacementTestPeer), second)
}

// TestEarlierInboundYieldsToALaterOne checks the two orders the goroutines of
// two connections can join in, whatever order they arrived in.
//
// VALIDATES: the arrival number decides which connection waits, and an ended
// replacement holds none.
// PREVENTS: an earlier connection that was scheduled late taking the place of
// the live one.
func TestEarlierInboundYieldsToALaterOne(t *testing.T) {
	r, settings := coveredTestReactor(t)
	leaving := peerAt(t, r, replacementTestPeer)
	key := settings.PeerKey()
	require.True(t, r.beginPeerReplacement(key))
	require.False(t, r.beginPeerReplacement(key), "the second caller began nothing and must end nothing")

	later, waits := r.joinPeerReplacement(settings.Address, 2)
	require.True(t, waits)
	type answer struct {
		leaving *Peer
		outcome inboundOutcome
	}
	earlier := make(chan answer, 1)
	go func() {
		peer, outcome := r.awaitPeerReplacement(settings.Address, 1)
		earlier <- answer{leaving: peer, outcome: outcome}
	}()
	select {
	case got := <-earlier:
		require.Equal(t, inboundRefusedSuperseded, got.outcome)
		require.Same(t, leaving, got.leaving, "the refusal names no peer")
	case <-time.After(replacementTestWait):
		require.FailNow(t, "the earlier connection waits beside the later one")
	}
	select {
	case <-later.superseded:
		require.FailNow(t, "the earlier connection took the place of the later one")
	default:
	}

	r.endPeerReplacement(key)
	select {
	case <-later.done:
	default:
		require.FailNow(t, "the replacement ended and the connection still waits")
	}
	_, waits = r.joinPeerReplacement(settings.Address, 3)
	require.False(t, waits, "an ended replacement still holds connections")
}

// TestInboundOfferedToALeavingPeerReachesTheNewPeer checks the accept that
// looked the old peer up just before the reconcile removed it.
//
// Method: routeInbound is given the leaving peer by the first lookup and its
// replacement by the second, as the map would answer. The replacement MUST hold
// the connection, open.
//
// VALIDATES: setInboundConnection answers inboundPeerLeft for a stopping peer
// and closes nothing, and routeInbound looks again.
// PREVENTS: the old peer closing a connection its replacement would answer.
func TestInboundOfferedToALeavingPeerReachesTheNewPeer(t *testing.T) {
	r, settings := coveredTestReactor(t)
	replacement := peerAt(t, r, replacementTestPeer)
	leaving := NewPeer(settings)
	leaving.stopping.Store(true)
	conn := newReplacementTestConn(t, replacementTestPeer+":50000")

	lookups := 0
	r.routeInbound(conn, r.inboundArrivals.Add(1), settings.Address, func() (*Peer, connectionCallback, inboundOutcome) {
		lookups++
		if lookups == 1 {
			return leaving, nil, inboundKept
		}
		return replacement, nil, inboundKept
	})
	require.Nil(t, leaving.takeInboundConnection(), "a leaving peer stored the connection")
	requireHolds(t, replacement, conn)
	require.Equal(t, 2, lookups)
}

// TestUnconfiguredInboundDoesNotWaitForAReplacement checks that only the
// replaced neighbor waits: another address is closed at once.
//
// VALIDATES: awaitPeerReplacement matches the neighbor's own address.
// PREVENTS: any host holding a connection open for as long as a commit takes.
func TestUnconfiguredInboundDoesNotWaitForAReplacement(t *testing.T) {
	conn := newReplacementTestConn(t, "10.0.0.9:50000")
	var routed <-chan struct{}
	rebuildWithProbe(t, func(r *Reactor) {
		routed = routeTestConn(r, conn)
		require.Eventually(t, conn.closed.Load, replacementTestWait, time.Millisecond,
			"a connection no peer is configured for was kept")
	})
	requireRouted(t, routed)
}

// TestStopEndsTheWaitOfAnInboundConnection checks a reactor that stops while a
// connection waits for a replacement that never ends.
//
// VALIDATES: awaitPeerReplacement ends with the reactor, and the connection is
// closed with no line, because the stop is already logged.
// PREVENTS: a stop leaving a goroutine and a socket behind.
func TestStopEndsTheWaitOfAnInboundConnection(t *testing.T) {
	// Before the reactor starts, so that no goroutine of it reads the logger
	// while the test swaps it.
	log := captureReactorLog(t)
	r, _ := heldTestReactor(t, testTreeReload(t), map[string]testPeer{
		"peer1": {remoteIP: replacementTestPeer, remoteAS: "65002", localAS: "65001", holdTime: "90"},
	})
	key := peerAt(t, r, replacementTestPeer).Settings().PeerKey()
	require.True(t, r.beginPeerReplacement(key))
	require.NoError(t, r.RemovePeer(key.Addr()))

	conn := newReplacementTestConn(t, replacementTestPeer+":50000")
	routed := routeTestConn(r, conn)
	require.Eventually(t, func() bool { return waitingInbound(r) != 0 },
		replacementTestWait, time.Millisecond, "the connection does not wait")

	stopAndWait(t, r)
	requireRouted(t, routed)
	require.True(t, conn.closed.Load(), "the stop left the connection open")
	require.NotContains(t, log.String(), codeInboundRefused)
}

// TestReclaimInboundWhenASessionWasPublished checks the connection that was
// offered to a peer with no session and stored after the run loop published
// one and emptied the slot.
//
// VALIDATES: reclaimInbound gives the connection back exactly when the peer's
// session is another one than the session it was offered to.
// PREVENTS: a connection staying in a slot that nothing reads any more.
func TestReclaimInboundWhenASessionWasPublished(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr(replacementTestPeer), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionBoth
	peer := NewPeer(settings)
	conn := newReplacementTestConn(t, replacementTestPeer+":50000")

	require.Equal(t, inboundKept, peer.setInboundConnection(conn))
	require.False(t, peer.reclaimInbound(conn, nil), "the next runOnce still takes this connection")

	session := NewSession(settings)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	require.False(t, peer.reclaimInbound(conn, session), "the session that refused it ends first")
	require.True(t, peer.reclaimInbound(conn, nil), "the connection was left in a slot nothing reads")
	require.Nil(t, peer.takeInboundConnection())
	require.NoError(t, conn.Close())
}
