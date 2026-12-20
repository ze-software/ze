// Design: docs/architecture/behavior/peer-lifecycle.md -- when an idle dynamic member is removed
// Related: dynamic_peer_idle.go -- stopIdleTime, restartIdleTime, holdsConnection
// Related: peer_removal_test.go -- idleMember, the idle time with no session
// Related: dynamic_peer_as_test.go -- asChangeLab, departedRIBLab

package reactor

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

// idleTimerOf reads the idle timer of peer under the lock that guards it.
func idleTimerOf(r *Reactor, peer *Peer) *dynamicIdleTimer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return peer.idleTimer
}

// establishPastCreation brings the first session of a member up. It returns the
// idle timer the member got at its creation, which ran until Established.
func (lab *asChangeLab) establishPastCreation(t *testing.T) (net.Conn, *Peer, *Session, *dynamicIdleTimer) {
	t.Helper()
	conn := lab.open(t, departingAS)
	member := peerAt(t, lab.r, asChangeAddr.String())
	creation := idleTimerOf(lab.r, member)
	require.NotNil(t, creation, "the member has no idle time before its session is Established")
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	delayOpenWrite(t, conn, &message.Keepalive{})
	select {
	case <-lab.up:
	case <-time.After(startWindowBound):
		require.FailNow(t, "the session never established")
	}
	session := member.currentSession()
	require.NotNil(t, session)
	return conn, member, session, creation
}

// TestEstablishedMemberHasNoIdleTime lets the idle time a member got at its
// creation end while its first session is Established.
//
// VALIDATES: the member and its session stay, no idle timer runs beside an
// Established session, and the end of the session starts a new one.
// PREVENTS: the creation timer running on under the session, to fire at its end.
// MUTATION: the Established arm of runOnce does not stop the idle time.
func TestEstablishedMemberHasNoIdleTime(t *testing.T) {
	lab := dynamicASChangeLab(t)
	conn, member, session, creation := lab.establishPastCreation(t)
	assert.Nil(t, idleTimerOf(lab.r, member), "an idle timer runs beside the Established session")

	lab.r.removeIdleDynamicPeer(member, creation)
	require.True(t, memberPresent(lab.r, member))
	assert.Same(t, session, member.currentSession())
	assert.Equal(t, fsm.StateEstablished, session.State())

	lab.end(t, conn, member, session)
	lowEventually(t, func() bool { return idleTimerOf(lab.r, member) != nil }, "idle time after the session")
	assert.NotSame(t, creation, idleTimerOf(lab.r, member))
}

// TestIdleTimeDoesNotEndDuringTheDown fires the idle timer a member got at its
// creation while the observers are told that its session is down.
//
// VALIDATES: the member stays through its own down, so the paths Graceful
// Restart retains in that down stay with it.
// PREVENTS: a neighbor that restarts losing its retained paths because its
// session ended just before the member's first idle time did.
// MUTATION: the Established arm of runOnce does not stop the idle time.
func TestIdleTimeDoesNotEndDuringTheDown(t *testing.T) {
	lab := dynamicASChangeLab(t)
	conn, member, _, creation := lab.establishPastCreation(t)
	fired := make(chan bool, 1)
	lab.r.addPeerObserver(&mockLifecycleObserver{closedFunc: func(*Peer, string) {
		// On its own goroutine, as a timer runs it: a removal can wait for the
		// session whose down this is.
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			lab.r.removeIdleDynamicPeer(member, creation)
		}()
		select {
		case <-ended:
		case <-time.After(startWindowBound):
		}
		fired <- memberPresent(lab.r, member)
	}})

	require.NoError(t, conn.Close())
	select {
	case present := <-fired:
		require.True(t, present, "the old idle timer removed the member during its down")
	case <-time.After(2 * startWindowBound):
		require.FailNow(t, "the observers never heard the down")
	}
}

// sessionDroppedEvents counts the session-dropped events raised for peerAddr.
func sessionDroppedEvents(peerAddr string) int {
	count := 0
	issues := report.Errors(0)
	for index := range issues {
		if issues[index].Code != codeDoctorBGPSessionDropped {
			continue
		}
		if issues[index].Subject == peerAddr {
			count++
		}
	}
	return count
}

// watchStates feeds a process the state events of the lab's member from here on,
// and returns what it receives.
func (lab *asChangeLab) watchStates(t *testing.T) *stateLog {
	t.Helper()
	const monitor = "state-monitor"
	server := lab.r.api
	setupDeliveryGraphTestServer(t, server, monitor)
	log := &stateLog{}
	go answerStateEvents(t.Context(), newStateSubscriber(t, server, monitor), log, nil)
	lab.r.mu.Lock()
	lab.r.publishDeliveryGraphLocked()
	lab.r.mu.Unlock()
	require.Contains(t, recv(server.DeliveryGraph(), bgpevents.EventState, events.DirUnspecified, asChangeAddr.String()), monitor,
		"precondition: the member feeds the process")
	return log
}

// TestRefusedSessionIsNotAnnouncedDown has bgp-rib refuse the purge when another
// AS connects, so the session ends before any observer heard it up.
//
// VALIDATES: no observer hears a down for that session and no session-dropped
// event is raised beside the refusal's own. A state subscriber, which heard the
// session negotiate, hears one down of it, with negotiated-only. The member's idle
// time starts again. The next session, announced up, is announced down once, and
// that down has no negotiated-only.
// PREVENTS: warnings about a session nobody saw, and a member with no idle time.
// MUTATION: the refusal does not set sessionLeave.refused; runOnce does not
// defer restartIdleTime.
func TestRefusedSessionIsNotAnnouncedDown(t *testing.T) {
	rib := &departedRIB{refusals: 1}
	lab, member := departedRIBLab(t, "departed-rib-unannounced", rib)
	lowEventually(t, func() bool { return idleTimerOf(lab.r, member) != nil }, "idle time after the first session")
	before := idleTimerOf(lab.r, member)
	dropped := sessionDroppedEvents(member.peerAddrLabel())
	observer := &mockLifecycleObserver{}
	lab.r.addPeerObserver(observer)
	states := lab.watchStates(t)

	conn := lab.open(t, arrivingAS)
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	refused := member.currentSession()
	require.NotNil(t, refused)
	delayOpenWrite(t, conn, &message.Keepalive{})
	lowEventually(t, func() bool { return member.currentSession() != refused }, "end of the refused session")
	lowEventually(t, func() bool {
		current := idleTimerOf(lab.r, member)
		return current != nil && current != before
	}, "idle time after the refused session")
	require.Len(t, rib.seen(), 1, "precondition: the purge was asked for and refused")
	assert.Zero(t, observer.establishedCount())
	assert.Zero(t, observer.closedCount(), "a down for a session no observer heard up")
	assert.Equal(t, dropped, sessionDroppedEvents(member.peerAddrLabel()))
	assert.Equal(t, []heardState{{"down", true}}, heardStates(t, states))

	next, again, session := lab.establish(t, arrivingAS)
	require.Same(t, member, again)
	lab.end(t, next, member, session)
	assert.Equal(t, 1, observer.establishedCount())
	assert.Equal(t, 1, observer.closedCount())
	assert.Equal(t, []heardState{{"down", true}, {"up", false}, {"down", false}}, heardStates(t, states))
}

// TestConnectionOnItsWayIntoASessionKeepsTheMember lets the idle time end while
// a session is taking the neighbor's connection: it left the inbound slot, or
// the reactor handed it over, and the session has not installed it.
//
// VALIDATES: the member stays, and the session takes the connection.
// PREVENTS: a member removed under a neighbor that has just connected.
// MUTATION: consumeInbound or acceptConnection does not raise inboundAccepts.
func TestConnectionOnItsWayIntoASessionKeepsTheMember(t *testing.T) {
	for _, tc := range []struct {
		name string
		take func(t *testing.T, member *Peer, session *Session, conn net.Conn) func() error
	}{
		{"from the inbound slot", func(t *testing.T, member *Peer, session *Session, conn net.Conn) func() error {
			t.Helper()
			require.Equal(t, inboundKept, member.setInboundConnection(conn))
			return func() error {
				_, _, err := member.consumeInbound(session)
				return err
			}
		}},
		{"from the reactor", func(_ *testing.T, member *Peer, _ *Session, conn net.Conn) func() error {
			return func() error { return member.acceptConnection(conn) }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, member, fake := idleMember(t, "185.1.69.63")
			session := NewSession(member.Settings())
			member.mu.Lock()
			member.session = session
			member.mu.Unlock()
			_, local := collisionProofTCPPair(t)
			take := tc.take(t, member, session, local)
			r.scheduleDynamicPeerCleanup(member)

			// The session waits for its write path before it installs the connection.
			release := holdWritePath(session)
			defer release()
			taken := make(chan error, 1)
			go func() { taken <- take() }()
			lowEventually(t, func() bool {
				if !session.openMu.TryLock() {
					return true
				}
				session.unlockOpen()
				return false
			}, "the session taking the connection")

			fake.Add(idleTimeout)
			require.True(t, memberPresent(r, member), "the member was removed under a connection it was taking")

			release()
			require.NoError(t, <-taken)
			require.NotNil(t, session.Conn())
			assert.True(t, member.holdsConnection())
			assert.Zero(t, member.inboundAccepts.Load())
			session.stopSessionTimers()
			session.closeConn()
			assert.False(t, member.holdsConnection())
		})
	}
}

// TestUndecidedConnectionKeepsTheMember lets the idle time end while the only
// connection of the neighbor waits for its OPEN, the session it collided with
// having ended.
//
// VALIDATES: the member stays while that connection is undecided, and is removed
// when it led nowhere.
// PREVENTS: a member removed under the connection that replaces its session.
// MUTATION: holdsConnection does not read Peer.pending.
func TestUndecidedConnectionKeepsTheMember(t *testing.T) {
	r, member, fake := idleMember(t, "185.1.69.64")
	r.scheduleDynamicPeerCleanup(member)
	_, local := collisionProofTCPPair(t)
	require.NoError(t, member.setPendingConnection(local))

	fake.Add(idleTimeout)
	require.True(t, memberPresent(r, member), "the member was removed under its connection")

	member.clearPendingConnection()
	fake.Add(idleTimeout)
	require.False(t, memberPresent(r, member), "the idle time did not start again")
}

// TestRolledBackReplacementLeavesTheMemberToItsGroup reconciles a configuration
// that names the address of a dynamic member, then rolls the commit back.
//
// VALIDATES: the rollback adds no peer at the address, the replacement has ended,
// and the place under max-peers is free: the neighbor's next connection creates
// a member from the group, with no AS, the unresolved chain and an idle time. A
// load that reads the dynamic groups and one that does not both do so.
// PREVENTS: a member rebuilt from its settings, whose learned AS then counts as
// configured and refuses every other AS, with no idle time to remove it.
// MUTATION: the undo adds a dynamic member too; the removal of a dynamic member
// does not go through removeDynamicPeer.
func TestRolledBackReplacementLeavesTheMemberToItsGroup(t *testing.T) {
	for _, tc := range []struct {
		name string
		load func(*DynamicGroupConfig) dynamicGroupsLoad
	}{
		{"groups read", func(group *DynamicGroupConfig) dynamicGroupsLoad {
			return dynamicGroupsReadAs([]*DynamicGroupConfig{group})
		}},
		{"groups not read", func(*DynamicGroupConfig) dynamicGroupsLoad { return dynamicGroupsNotRead }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := netip.MustParseAddr("185.1.69.65")
			group := dynamicReloadGroup(t)
			group.MaxPeers = 1
			r, member := newDynamicReloadReactor(t, group, addr, nil)
			learned := NewSession(member.Settings())
			learned.mu.Lock()
			learned.peerOpen = &message.Open{Version: 4, MyAS: 65010, HoldTime: 90, BGPIdentifier: 0x02020202}
			learned.mu.Unlock()
			member.resolveDynamicPeerSettings(learned)
			require.Equal(t, uint32(65010), member.PeerAS())

			configured := NewPeerSettings(addr, 65000, 65010, 0x01020304)
			configured.Connection = ConnectionPassive
			configured.Name = "ix-peer"
			journal := &testJournal{}
			require.NoError(t, (&reactorAPIAdapter{r: r}).reconcilePeersJournaled(
				[]*PeerSettings{configured}, Globals{}, tc.load(group), "test", journal))
			require.False(t, peerAt(t, r, addr.String()).Settings().IsDynamic, "precondition: the configured peer took the address")
			require.Zero(t, group.ActivePeers.Load(), "the replaced member still counts under max-peers")

			require.Empty(t, journal.Rollback())
			r.mu.RLock()
			_, exists := r.findPeerByAddr(addr)
			r.mu.RUnlock()
			require.False(t, exists, "the rollback rebuilt the member")
			require.Zero(t, group.ActivePeers.Load())
			require.False(t, r.peerBeingReplaced(addr), "a connection would wait for a peer nobody adds")

			next := r.tryCreateDynamicPeer(addr)
			require.NotNil(t, next, "the group admits no member at the address")
			assert.NotSame(t, member, next)
			assert.True(t, next.Settings().IsDynamic)
			assert.Zero(t, next.PeerAS())
			assert.Equal(t, []string{"policy:in-$remote_as"}, importRefs(next))
			assert.NotNil(t, idleTimerOf(r, next))
			assert.Equal(t, int32(1), group.ActivePeers.Load())
		})
	}
}

// TestReactorStopStopsDynamicIdleTimers starts a reactor on a fake clock,
// admits a dynamic member with an active idle timer, and stops the reactor.
//
// VALIDATES: Reactor.Stop stops active dynamic idle timers under r.mu so none
// leak on the clock or fire after stop or a subsequent restart.
// PREVENTS: idle timers outliving Reactor.Stop and removing a member later.
// MUTATION: signalStop does not call peer.stopIdleTimerLocked.
func TestReactorStopStopsDynamicIdleTimers(t *testing.T) {
	group := dynamicReloadGroup(t)
	group.Settings.ConnectRetry = idleTimeout
	r := New(&Config{ListenAddr: "", Standalone: true})
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	rec := recordRemovals(r)
	require.NoError(t, r.StartWithContext(context.Background()))

	member := r.tryCreateDynamicPeer(netip.MustParseAddr("185.1.69.67"))
	require.NotNil(t, member)
	armed := idleTimerOf(r, member)
	require.NotNil(t, armed, "precondition: dynamic member has an active idle timer")
	_, running := fake.NextTimer()
	require.True(t, running, "precondition: idle timer is armed on the reactor clock")

	stopAndWait(t, r)
	assert.Nil(t, idleTimerOf(r, member), "Reactor.Stop must clear peer.idleTimer")
	_, running = fake.NextTimer()
	assert.False(t, running, "Reactor.Stop must stop the underlying idle timer")

	// Simulate a subsequent restart clearing r.stopping: neither advancing the
	// clock nor a stale callback from the pre-stop timer may remove member.
	r.mu.Lock()
	r.stopping = false
	r.mu.Unlock()
	fake.Add(idleTimeout)
	r.removeIdleDynamicPeer(member, armed)
	require.True(t, memberPresent(r, member), "a pre-stop idle timer must not remove the member")
	assert.Empty(t, rec.seen())
}

// TestFailedStartStopsDynamicIdleTimers builds a dynamic member on a fake
// clock, as a connection its listener accepted in the startup window would,
// fails the start on an occupied listen address, and lets the idle time pass.
//
// VALIDATES: abortStartup stops the idle timer of every member under r.mu, so
// none outlives the start it tore down.
// PREVENTS: an idle timer firing one connect-retry after a failed start and
// removing the member from a reactor that no longer runs.
// MUTATION: abortStartup does not call peer.stopIdleTimerLocked.
func TestFailedStartStopsDynamicIdleTimers(t *testing.T) {
	busy, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { busy.Close() }) //nolint:errcheck // test cleanup

	group := dynamicReloadGroup(t)
	group.Settings.ConnectRetry = idleTimeout
	r := New(&Config{ListenAddr: busy.Addr().String(), Standalone: true})
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	rec := recordRemovals(r)

	member := r.tryCreateDynamicPeer(netip.MustParseAddr("185.1.69.68"))
	require.NotNil(t, member)
	require.NotNil(t, idleTimerOf(r, member), "precondition: dynamic member has an active idle timer")

	require.Error(t, r.StartWithContext(t.Context()), "precondition: the occupied listen address fails the start")

	assert.Nil(t, idleTimerOf(r, member), "abortStartup must stop and clear peer.idleTimer")
	fake.Add(idleTimeout)
	assert.True(t, memberPresent(r, member), "an idle timer fired on the reactor the failed start tore down")
	assert.Empty(t, rec.seen(), "a failed start removes no member")
}

// TestInboundHandoffInvalidatesFiringIdleTimer matches an inbound connection to
// an existing idle dynamic member, then runs a concurrently firing
// removeIdleDynamicPeer callback from the timer that was armed before handoff.
//
// VALIDATES: matching an existing idle dynamic member re-arms peer.idleTimer
// under r.mu so a stale timer firing before acceptConnection does nothing, an
// Established member without an idle timer gains none on a colliding match, and
// acceptConnection with a nil session returns ErrNotConnected without leaking
// inboundAccepts.
// PREVENTS: an idle timer removing a dynamic member in the window between
// peerForConnection and acceptConnection.
// MUTATION: tryCreateDynamicPeerEligible does not re-arm peer.idleTimer when an
// existing dynamic member matches.
func TestInboundHandoffInvalidatesFiringIdleTimer(t *testing.T) {
	_, local := collisionProofTCPPair(t)
	localTCP, ok := local.LocalAddr().(*net.TCPAddr)
	require.True(t, ok)

	group := dynamicReloadGroup(t)
	group.Settings.ConnectRetry = idleTimeout
	group.Settings.LocalPort = uint16(localTCP.Port)
	addr := netip.MustParseAddr("185.1.69.68")
	r, member := newDynamicReloadReactor(t, group, addr, nil)
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	member.state.Store(int32(PeerStatePassive))
	rec := recordRemovals(r)

	// Control: acceptConnection with nil session fails cleanly without leaving
	// inboundAccepts raised.
	require.ErrorIs(t, member.acceptConnection(local), ErrNotConnected)
	assert.Zero(t, member.inboundAccepts.Load())

	r.scheduleDynamicPeerCleanup(member)
	fired := idleTimerOf(r, member)
	require.NotNil(t, fired)

	matched, _ := r.peerForConnection(local, addr)
	require.Same(t, member, matched)
	rearmed := idleTimerOf(r, member)
	require.NotNil(t, rearmed)
	require.NotSame(t, fired, rearmed, "inbound match must replace the previously armed idle timer")

	r.removeIdleDynamicPeer(member, fired)
	require.True(t, memberPresent(r, member), "stale idle timer removed the member during inbound handoff")
	assert.Empty(t, rec.seen())

	// An Established member has no idle timer; a colliding inbound match must
	// not arm one.
	r.stopIdleTime(member)
	require.Nil(t, idleTimerOf(r, member))
	matched, _ = r.peerForConnection(local, addr)
	require.Same(t, member, matched)
	assert.Nil(t, idleTimerOf(r, member), "inbound match on an Established member must not arm an idle timer")

	// When re-armed for an unestablished handoff, the fresh timer still cleans
	// up the member after idleTimeout.
	r.scheduleDynamicPeerCleanup(member)
	matched, _ = r.peerForConnection(local, addr)
	require.Same(t, member, matched)
	fake.Add(idleTimeout)
	require.False(t, memberPresent(r, member), "the re-armed idle timer did not clean up an unestablished member")
	require.Len(t, rec.seen(), 1)
}
