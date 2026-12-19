// Related: peer_removal.go — removalLocked and completeRemovals, the one producer under test
package reactor

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// removalDown is one state event a removal path emitted.
type removalDown struct {
	peer   plugin.PeerInfo
	state  rpc.SessionState
	reason string
}

// removalRecorder stands in for the event dispatcher behind Reactor.removalEvents.
// Safe for concurrent use: the idle cleanup emits from a timer callback.
type removalRecorder struct {
	mu    sync.Mutex
	downs []removalDown
}

func (rec *removalRecorder) OnPeerStateChange(peer *plugin.PeerInfo, state rpc.SessionState, reason string) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.downs = append(rec.downs, removalDown{peer: *peer, state: state, reason: reason})
}

func (rec *removalRecorder) CapturePeerStateChange(peer *plugin.PeerInfo, state rpc.SessionState, reason string) func() {
	snapshot := *peer
	return func() { rec.OnPeerStateChange(&snapshot, state, reason) }
}

func (rec *removalRecorder) seen() []removalDown {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]removalDown(nil), rec.downs...)
}

// recordRemovals puts a recorder where the reactor emits its removal downs.
func recordRemovals(r *Reactor) *removalRecorder {
	rec := &removalRecorder{}
	r.removalEvents = rec
	return rec
}

// requireOneRemovalDown checks that exactly one down with reason removed was
// emitted, for peer, under the identity it had, and with a generation the
// removal issued: above the one the peer held before (before). The Cease may
// advance the peer's generation again, so the one it holds after is no answer.
func requireOneRemovalDown(t *testing.T, rec *removalRecorder, peer *Peer, name, group string, before uint64) {
	t.Helper()
	downs := rec.seen()
	require.Len(t, downs, 1, "the removal must emit exactly one down")
	down := downs[0]
	assert.Equal(t, rpc.SessionStateDown, down.state)
	assert.Equal(t, rpc.ReasonPeerRemoved, down.reason, "the down must name the removal, which is what frees a learned role")
	assert.Equal(t, peer.Settings().Address, down.peer.Address)
	assert.Equal(t, name, down.peer.Name)
	assert.Equal(t, group, down.peer.GroupName)
	assert.Greater(t, down.peer.SessionGeneration, before,
		"the down must carry a generation the removal issued, above every OPEN the removed peer validated")
}

// TestRemovePeerEmitsRemovalDown checks `delete bgp peer`.
//
// VALIDATES: RemovePeer emits one down with reason removed and a fresh
// generation, for the removed peer's address, name and group.
// PREVENTS: the API removal and the other removal paths drifting apart.
func TestRemovePeerEmitsRemovalDown(t *testing.T) {
	r := newRemovalTestReactor()
	rec := recordRemovals(r)
	addr := netip.MustParseAddr("192.0.2.20")
	settings := NewPeerSettings(addr, 65000, 65001, 0x01010101)
	settings.Name = "peer-api"
	settings.GroupName = "edge"
	peer := NewPeer(settings)
	peer.SetReactor(r)
	r.peers[peerKeyFromAddrPort(addr, DefaultBGPPort)] = peer
	before := peer.forwardGeneration.Load()

	require.NoError(t, r.RemovePeer(addr))

	requireOneRemovalDown(t, rec, peer, "peer-api", "edge", before)
}

// TestDynamicGroupRemovalEmitsRemovalDown checks a reload that drops the group
// a dynamic member was accepted from (planDynamicGroupsLocked, removeDynamicPeer).
//
// VALIDATES: the member's removal emits one down with reason removed and a
// fresh generation, under the member's generated name and group.
// PREVENTS: the member's learned role staying in bgp-role, which frees a role
// only on that down, after the member is gone.
func TestDynamicGroupRemovalEmitsRemovalDown(t *testing.T) {
	addr := netip.MustParseAddr("185.1.69.44")
	r, member := newDynamicReloadReactor(t, dynamicReloadGroup(t), addr, nil)
	rec := recordRemovals(r)
	settings := member.Settings()
	require.True(t, settings.IsDynamic)
	before := member.forwardGeneration.Load()

	require.NoError(t, (&reactorAPIAdapter{r: r}).reconcileDynamicGroupsJournaled(
		[]*DynamicGroupConfig{}, "test", &testJournal{}))

	_, exists := r.findPeerByAddr(addr)
	require.False(t, exists, "the member must be gone with its group")
	requireOneRemovalDown(t, rec, member, settings.Name, settings.GroupName, before)
}

// TestDynamicIdleCleanupEmitsRemovalDown checks the timer that removes a
// dynamic member that did not reconnect (scheduleDynamicPeerCleanup).
//
// VALIDATES: the idle removal emits one down with reason removed and a fresh
// generation, under the member's generated name and group.
// PREVENTS: a member whose OPEN validated, and whose session then failed,
// leaving its learned role behind when the timer removes it.
func TestDynamicIdleCleanupEmitsRemovalDown(t *testing.T) {
	addr := netip.MustParseAddr("185.1.69.45")
	r, member := newDynamicReloadReactor(t, dynamicReloadGroup(t), addr, nil)
	rec := recordRemovals(r)
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	member.state.Store(int32(PeerStateStopped))
	settings := member.Settings()
	before := member.forwardGeneration.Load()

	r.scheduleDynamicPeerCleanup(member)
	fake.Add(24 * time.Hour)

	_, exists := r.findPeerByAddr(addr)
	require.False(t, exists, "the idle member must be removed")
	requireOneRemovalDown(t, rec, member, settings.Name, settings.GroupName, before)
}

// idleTimeout is the connect-retry of the group idleMember builds.
const idleTimeout = 120 * time.Second

// idleMember is a dynamic member whose session ended, on a fake clock. No idle
// time runs yet.
func idleMember(t *testing.T, address string) (*Reactor, *Peer, *sim.FakeClock) {
	t.Helper()
	group := dynamicReloadGroup(t)
	group.Settings.ConnectRetry = idleTimeout
	r, member := newDynamicReloadReactor(t, group, netip.MustParseAddr(address), nil)
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	member.state.Store(int32(PeerStatePassive))
	return r, member, fake
}

func memberPresent(r *Reactor, member *Peer) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	current, exists := r.findPeerByAddr(member.Settings().Address)
	return exists && current == member
}

// TestDynamicIdleTimeCountsFromTheLastSession ends a second session of a member
// 110 seconds after the first one, with an idle timeout of 120 seconds.
//
// VALIDATES: the member stays for the whole timeout after the second session,
// is then removed with one down, and one timer runs at a time.
// PREVENTS: the timer of the first session removing the member 10 seconds after
// its last session ended, with the paths Graceful Restart retains.
// MUTATION: startIdleTimerLocked keeps the timer that already runs.
func TestDynamicIdleTimeCountsFromTheLastSession(t *testing.T) {
	r, member, fake := idleMember(t, "185.1.69.47")
	rec := recordRemovals(r)
	settings := member.Settings()
	before := member.forwardGeneration.Load()

	r.scheduleDynamicPeerCleanup(member)
	fake.Add(110 * time.Second)
	secondEnd := fake.Now()
	r.scheduleDynamicPeerCleanup(member)
	deadline, running := fake.NextTimer()
	require.True(t, running)
	assert.Equal(t, secondEnd.Add(idleTimeout), deadline, "the timer of the first session still runs")

	fake.Add(idleTimeout - time.Second)
	require.True(t, memberPresent(r, member), "the member left before its idle time was over")
	require.Empty(t, rec.seen())
	fake.Add(time.Second)
	require.False(t, memberPresent(r, member), "the idle member must be removed")
	requireOneRemovalDown(t, rec, member, settings.Name, settings.GroupName, before)
}

// TestDynamicIdleTimerThatLostTheRaceRemovesNothing runs the callback of a
// timer that fired before a later session ended, and got r.mu after it: Stop
// cannot recall such a callback.
//
// VALIDATES: the callback changes nothing and the later timer stays. A removal by
// another path leaves no timer, and the down of a removed member starts none.
// PREVENTS: a member removed at the end of a session by the timer of an earlier
// one, when both meet at r.mu.
// MUTATION: removeIdleDynamicPeer does not compare the timer that fired.
func TestDynamicIdleTimerThatLostTheRaceRemovesNothing(t *testing.T) {
	r, member, _ := idleMember(t, "185.1.69.48")
	r.scheduleDynamicPeerCleanup(member)
	fired := member.idleTimer
	r.scheduleDynamicPeerCleanup(member)
	later := member.idleTimer
	require.NotSame(t, fired, later)

	r.removeIdleDynamicPeer(member, fired)
	require.True(t, memberPresent(r, member), "the replaced timer removed the member")
	require.Same(t, later, member.idleTimer)

	r.mu.Lock()
	removal := r.removeDynamicPeer(member, message.NotifyCeasePeerDeconfigured)
	r.mu.Unlock()
	r.completeRemovals(removal)
	assert.Nil(t, member.idleTimer, "the removed member left a timer")
	r.scheduleDynamicPeerCleanup(member)
	assert.Nil(t, member.idleTimer, "the down of a removed member started a timer")
}

// TestDynamicIdleTimeoutSparesAConnection lets the idle time end while the
// neighbor has a connection to the member and no session is Established.
//
// VALIDATES: the member keeps the connection, and its idle time starts again, so
// it is still removed when that connection leads nowhere.
// PREVENTS: a Cease in the middle of an OPEN exchange, and a member that stays
// for good because an exchange that fails schedules no cleanup.
// MUTATION: removeIdleDynamicPeer does not ask holdsConnection.
func TestDynamicIdleTimeoutSparesAConnection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		connect func(t *testing.T, member *Peer)
		leave   func(member *Peer)
	}{
		{"session in its OPEN exchange", func(t *testing.T, member *Peer) {
			t.Helper()
			_, local := collisionProofTCPPair(t)
			session := NewSession(member.Settings())
			// As connectionEstablished installs a connection.
			session.writeMu.Lock()
			session.mu.Lock()
			session.conn = local
			session.transport.Store(connectedTransport(local))
			session.mu.Unlock()
			session.writeMu.Unlock()
			member.mu.Lock()
			member.session = session
			member.mu.Unlock()
		}, func(member *Peer) {
			member.mu.Lock()
			member.session = nil
			member.mu.Unlock()
		}},
		{"connection waiting for the next session", func(t *testing.T, member *Peer) {
			t.Helper()
			_, local := collisionProofTCPPair(t)
			require.Equal(t, inboundKept, member.setInboundConnection(local))
		}, func(member *Peer) {
			member.takeInboundConnection()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, member, fake := idleMember(t, "185.1.69.49")
			r.scheduleDynamicPeerCleanup(member)
			tc.connect(t, member)

			fake.Add(idleTimeout)
			require.True(t, memberPresent(r, member), "the member was removed under its connection")

			tc.leave(member)
			fake.Add(idleTimeout)
			require.False(t, memberPresent(r, member), "the idle time did not start again")
		})
	}
}

// TestMemberThatNeverEstablishedIsRemoved creates a member whose neighbor
// connected and went no further.
//
// VALIDATES: the member is removed at the end of its idle time, and its place
// under max-peers is free again.
// PREVENTS: addresses of a listen range that only open a TCP connection filling
// max-peers for good, so that no real member can connect.
// MUTATION: createDynamicPeer starts no idle time.
func TestMemberThatNeverEstablishedIsRemoved(t *testing.T) {
	group := dynamicReloadGroup(t)
	group.Settings.ConnectRetry = idleTimeout
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.dynamicGroups = []*DynamicGroupConfig{group}
	fake := sim.NewFakeClock(time.Now())
	r.SetClock(fake)
	r.mu.Lock()
	member, err := r.createDynamicPeer(group, netip.MustParseAddr("185.1.69.50"))
	r.mu.Unlock()
	require.NoError(t, err)

	fake.Add(idleTimeout - time.Second)
	require.True(t, memberPresent(r, member), "the member left before its idle time was over")
	require.Equal(t, int32(1), group.ActivePeers.Load())
	fake.Add(time.Second)
	assert.False(t, memberPresent(r, member), "the member that never established is still there")
	assert.Zero(t, group.ActivePeers.Load(), "its place under max-peers is still taken")
}

// TestReloadRemoveEmitsRemovalDown checks a reload whose configuration drops a
// configured peer (reconcilePeersJournaled, its remove step).
//
// VALIDATES: the dropped peer's removal emits one down with reason removed and
// a fresh generation, under its name and group.
// PREVENTS: the reload's removal telling the plugins less than `delete bgp
// peer` does.
func TestReloadRemoveEmitsRemovalDown(t *testing.T) {
	r := New(&Config{})
	rec := recordRemovals(r)
	adapter := &reactorAPIAdapter{r: r}
	dropped := NewPeerSettings(mustParseAddr("192.0.2.21"), 65000, 65001, 0)
	dropped.Name = "peerD"
	dropped.GroupName = "edge"
	require.NoError(t, r.AddPeer(dropped))
	peer := r.peers[dropped.PeerKey()]
	require.NotNil(t, peer)
	before := peer.forwardGeneration.Load()

	require.NoError(t, adapter.reconcilePeersJournaled(nil, Globals{}, dynamicGroupsNotRead, "test", &testJournal{}))

	requireOneRemovalDown(t, rec, peer, "peerD", "edge", before)
}

// TestReloadReplacedDynamicMemberEmitsRemovalDown checks a reload that
// replaces a dynamic member with a configured peer at its address.
//
// VALIDATES: the member's removal emits one down with reason removed and a
// fresh generation, under the member's own name and group.
// PREVENTS: the member's learned role staying in bgp-role under a name key no
// peer will ever use again: the prune keeps a member's key while its group
// stays dynamic, so this down is the only thing that frees it.
func TestReloadReplacedDynamicMemberEmitsRemovalDown(t *testing.T) {
	addr := netip.MustParseAddr("185.1.69.46")
	configured := NewPeerSettings(addr, 65000, 65010, 0x01020304)
	configured.Connection = ConnectionPassive
	configured.Name = "ix-peer-3"
	r, member := newDynamicReloadReactor(t, dynamicReloadGroup(t), addr, []*PeerSettings{configured})
	rec := recordRemovals(r)
	settings := member.Settings()
	require.True(t, settings.IsDynamic)
	before := member.forwardGeneration.Load()

	require.NoError(t, (&reactorAPIAdapter{r: r}).Reload())

	requireOneRemovalDown(t, rec, member, settings.Name, settings.GroupName, before)
}

// TestReloadAddUndoEmitsRemovalDown checks the undo of a reload's add.
//
// VALIDATES: the forward add emits no removal down, and rolling it back emits
// one with reason removed and a fresh generation for the added peer.
// PREVENTS: a learned role an OPEN stored for the added peer surviving the
// rollback: the prune runs only at config-committed, and a rollback never
// commits.
func TestReloadAddUndoEmitsRemovalDown(t *testing.T) {
	r := New(&Config{})
	rec := recordRemovals(r)
	adapter := &reactorAPIAdapter{r: r}
	added := NewPeerSettings(mustParseAddr("192.0.2.22"), 65000, 65003, 0)
	added.Name = "peerE"
	added.GroupName = "core"

	j := &testJournal{}
	require.NoError(t, adapter.reconcilePeersJournaled([]*PeerSettings{added}, Globals{}, dynamicGroupsNotRead, "test", j))
	require.Empty(t, rec.seen(), "an add emits no removal down")
	peer := r.peers[added.PeerKey()]
	require.NotNil(t, peer)
	before := peer.forwardGeneration.Load()

	j.rollback()

	requireOneRemovalDown(t, rec, peer, "peerE", "core", before)
}
