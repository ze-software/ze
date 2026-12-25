// Design: docs/architecture/behavior/peer-lifecycle.md -- which session a dynamic member's AS belongs to
// Related: dynamic_peer_as.go -- openingSettings, peerASOn, dropDepartedAS
// Related: candidate_router_id_test.go -- a candidate prepared before and after the AS is published
// Related: dynamic_startup_session_up_test.go -- dynamicStartupCallback, readBGPFrame

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The local AS is the one newTestDynamicGroup gives a group.
const (
	departingAS   uint16 = 65003
	arrivingAS    uint16 = 65004
	asChangeLocal uint16 = 65000
)

var asChangeAddr = netip.MustParseAddr("127.0.0.1")

// asChangeLab is a running reactor that accepts on 127.0.0.1, and the sessions
// its neighbor at that address establishes, read from the peer-up event.
type asChangeLab struct {
	r        *Reactor
	endpoint string
	up       chan *plugin.PeerInfo
}

// newASChangeLab starts a borrow-mode reactor, with the named plugins running,
// for the population add installs on the given listen port.
func newASChangeLab(t *testing.T, add func(r *Reactor, listenPort uint16), plugins ...string) *asChangeLab {
	t.Helper()
	listenPort := freePort(t)
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r, plugins...)
	r.SetPluginServer(srv)
	add(r, uint16(listenPort))
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	lab := &asChangeLab{r: r, endpoint: startWindowEndpoint(listenPort), up: make(chan *plugin.PeerInfo, 4)}
	r.AddPeerLifecycleCallback(&dynamicStartupCallback{established: lab.up})
	startBorrowedPeers(t, r, srv)
	return lab
}

// asChangeGroup is a listen range over 127.0.0.0/8 whose import chain names one
// filter per member AS, prefix before it.
func asChangeGroup(t *testing.T, listenPort uint16, prefix string) *DynamicGroupConfig {
	t.Helper()
	group := newTestDynamicGroup("ix", []string{"127.0.0.0/8"}, 10)
	group.Settings.Connection = ConnectionPassive
	group.Settings.LocalAddress = asChangeAddr
	group.Settings.LocalPort = listenPort
	group.Settings.ImportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: prefix + "-$remote_as"}}, routepolicy.FinalAccept)
	return group
}

func dynamicASChangeLab(t *testing.T, plugins ...string) *asChangeLab {
	t.Helper()
	return newASChangeLab(t, func(r *Reactor, listenPort uint16) {
		r.SetDynamicGroups([]*DynamicGroupConfig{asChangeGroup(t, listenPort, "in")})
	}, plugins...)
}

// open connects and sends the OPEN of a neighbor in as. It returns after ze's
// OPEN, so the next frame is ze's verdict.
func (lab *asChangeLab) open(t *testing.T, as uint16) net.Conn {
	t.Helper()
	conn := dialStartWindow(t, lab.endpoint)
	delayOpenWrite(t, conn, &message.Open{Version: 4, MyAS: as, HoldTime: 90, BGPIdentifier: 0x0a000001})
	require.Equal(t, msgtype.TypeOPEN, readBGPFrame(t, conn))
	return conn
}

// establish brings a session of as up and returns its connection, its peer and
// its session. The peer-up event names the AS.
func (lab *asChangeLab) establish(t *testing.T, as uint16) (net.Conn, *Peer, *Session) {
	t.Helper()
	conn := lab.open(t, as)
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn), "the OPEN of AS %d was not accepted", as)
	delayOpenWrite(t, conn, &message.Keepalive{})
	select {
	case info := <-lab.up:
		named, known := info.PeerAS.ASN()
		require.True(t, known)
		require.Equal(t, uint32(as), named, "the peer-up event names another AS")
	case <-time.After(startWindowBound):
		require.FailNow(t, "the session never established", "AS %d", as)
	}
	peer := peerAt(t, lab.r, asChangeAddr.String())
	session := peer.currentSession()
	require.NotNil(t, session)
	return conn, peer, session
}

// end closes conn and waits until peer gave session up. The peer stays.
func (lab *asChangeLab) end(t *testing.T, conn net.Conn, peer *Peer, session *Session) {
	t.Helper()
	require.NoError(t, conn.Close())
	lowEventually(t, func() bool { return peer.currentSession() != session }, "end of the session")
	require.Same(t, peer, peerAt(t, lab.r, asChangeAddr.String()), "the member left with its session")
}

func importRefs(peer *Peer) []string {
	var names []string
	for _, ref := range peer.ImportPolicy().Filters() {
		names = append(names, ref.Name)
	}
	return names
}

// TestDynamicMemberReturnsWithAnotherAS ends the session of a listen-range
// member and connects from the same address with an OPEN of another AS.
//
// VALIDATES: spec-irr-policy-per-session AC-41: the second
// session establishes, and the member's AS, iBGP or eBGP verdict, forward facts
// and resolved import chain are those of the second AS. The export watermark
// rises, so a route sent to the first AS is judged again before it is replayed.
// PREVENTS: NOTIFICATION 2/2 "configured-as=65003" for an AS no configuration
// names, until the idle cleanup removes the member.
// MUTATION: openingSettings returns the snapshot without clearing PeerAS.
func TestDynamicMemberReturnsWithAnotherAS(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second uint16
	}{
		{"external to external", departingAS, arrivingAS},
		{"internal to external", asChangeLocal, arrivingAS},
		{"external to internal", departingAS, asChangeLocal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := dynamicASChangeLab(t)
			conn, peer, session := lab.establish(t, tc.first)
			require.Equal(t, uint32(tc.first), peer.PeerAS())
			watermark := peer.exportPolicyFrom.Load()
			lab.end(t, conn, peer, session)

			_, again, _ := lab.establish(t, tc.second)
			require.Same(t, peer, again, "the member object carries the next session")
			as := uint32(tc.second)
			internal := tc.second == asChangeLocal
			assert.Equal(t, as, peer.PeerAS())
			assert.Equal(t, as, peer.peerASLockFree())
			assert.Equal(t, internal, peer.IsIBGP())
			assert.Equal(t, []string{"in-" + rpc.RemoteASOf(as).String()}, importRefs(peer))
			facts := peer.forwardFacts()
			require.NotNil(t, facts)
			assert.Equal(t, as, facts.peerAS)
			assert.Equal(t, !internal, facts.isEBGP)
			assert.Greater(t, peer.exportPolicyFrom.Load(), watermark)
		})
	}
}

// TestMemberASIsKnownWhenEstablishedIsPublished reads the member at the moment
// its state becomes Established, on the return of its address with another AS.
//
// VALIDATES: the AS and the chain resolved for it are the new session's before
// Established is published, so enterEstablished names the processes of an iBGP
// member's initial update from its real AS.
// PREVENTS: bgp-rr, whose scope is iBGP sessions, left out of the replay fence of
// a member, so that a live change overtakes the replay of an older route.
// MUTATION: the Established arm of runOnce resolves the settings after
// enterEstablished.
func TestMemberASIsKnownWhenEstablishedIsPublished(t *testing.T) {
	lab := dynamicASChangeLab(t)
	conn, peer, session := lab.establish(t, departingAS)
	lab.end(t, conn, peer, session)

	type standing struct {
		as      uint32
		imports []string
	}
	published := make(chan standing, 1)
	peer.SetCallback(func(_, to PeerState) {
		if to != PeerStateEstablished {
			return
		}
		published <- standing{as: peer.PeerAS(), imports: importRefs(peer)}
	})
	lab.establish(t, asChangeLocal)
	assert.Equal(t, standing{as: uint32(asChangeLocal), imports: []string{"in-65000"}}, <-published)
}

// TestSecondASRefusedWhileFirstSessionIsUp connects with another AS from the
// address of a member whose session is Established.
//
// VALIDATES: the AS learned by a session that is up still judges a second
// connection: NOTIFICATION 2/2, and the first session and its AS stay.
// PREVENTS: forgetting the learned AS while its session runs.
// MUTATION: openingSettings clears PeerAS for an Established session too.
func TestSecondASRefusedWhileFirstSessionIsUp(t *testing.T) {
	lab := dynamicASChangeLab(t)
	_, peer, session := lab.establish(t, departingAS)

	second := lab.open(t, arrivingAS)
	notification := delayOpenReadType(t, second, byte(msgtype.TypeNOTIFICATION))
	// RFC 4271 Section 6.2: "If the Autonomous System field of the OPEN message is unacceptable, then the Error Subcode MUST be set to Bad Peer AS."
	require.Equal(t, []byte{byte(message.NotifyOpenMessage), message.NotifyOpenBadPeerAS}, notification[19:21])

	assert.Same(t, session, peer.currentSession())
	assert.Equal(t, fsm.StateEstablished, session.State())
	assert.Equal(t, uint32(departingAS), peer.PeerAS())
}

// TestStaticPeerStillRefusesAnotherAS ends the session of a configured peer and
// connects from its address with another AS.
//
// VALIDATES: the configured AS judges every OPEN, after a session as before one.
// PREVENTS: the dynamic rule reaching a peer whose AS the configuration states.
// MUTATION: openingSettings clears PeerAS whatever peerASConnection says.
func TestStaticPeerStillRefusesAnotherAS(t *testing.T) {
	lab := newASChangeLab(t, func(r *Reactor, listenPort uint16) {
		settings := NewPeerSettings(asChangeAddr, uint32(asChangeLocal), uint32(departingAS), 0x01020304)
		settings.Name = "edge"
		settings.Connection = ConnectionPassive
		settings.LocalAddress = asChangeAddr
		settings.LocalPort = listenPort
		require.NoError(t, r.AddPeer(settings))
	})
	conn, peer, session := lab.establish(t, departingAS)
	lab.end(t, conn, peer, session)

	notification := delayOpenReadType(t, lab.open(t, arrivingAS), byte(msgtype.TypeNOTIFICATION))
	require.Equal(t, []byte{byte(message.NotifyOpenMessage), message.NotifyOpenBadPeerAS}, notification[19:21])
	assert.Equal(t, uint32(departingAS), peer.PeerAS())
}

// TestReloadBetweenTwoASesOfAMember changes the group's import chain after the
// first session ended and before another AS connects.
//
// VALIDATES: between the sessions the new chain is resolved for the AS whose
// paths Graceful Restart can still retain, and the next session resolves the
// new chain for its own AS.
// PREVENTS: an unresolved `$remote_as` judging retained paths, and the second
// session running the chain the reload resolved for the first AS.
// MUTATION: writeDynamicTemplateLocked leaves dynImportPolicy as it was.
func TestReloadBetweenTwoASesOfAMember(t *testing.T) {
	lab := dynamicASChangeLab(t)
	conn, peer, session := lab.establish(t, departingAS)
	lab.end(t, conn, peer, session)

	reloadDynamicGroups(t, lab.r, asChangeGroup(t, peer.Settings().LocalPort, "next"))
	require.Equal(t, []string{"next-65003"}, importRefs(peer))

	_, again, _ := lab.establish(t, arrivingAS)
	require.Same(t, peer, again)
	assert.Equal(t, []string{"next-65004"}, importRefs(peer))
}

// departedPurge is one purge bgp-rib received: the peer it named, and the AS
// and state the member had at that moment.
type departedPurge struct {
	args  []string
	as    uint32
	state PeerState
}

// departedRIB is a RIB fixture that holds the purge command. It records each
// purge and refuses the first refusals of them.
type departedRIB struct {
	mu       sync.Mutex
	peer     *Peer
	refusals int
	purges   []departedPurge
}

func (rib *departedRIB) purge(args []string) (string, any, error) {
	rib.mu.Lock()
	defer rib.mu.Unlock()
	rib.purges = append(rib.purges, departedPurge{args: args, as: rib.peer.PeerAS(), state: rib.peer.State()})
	if len(rib.purges) <= rib.refusals {
		return rpc.StatusError, nil, errors.New("a destination refused the withdrawal")
	}
	return rpc.StatusDone, map[string]any{"purged": 1}, nil
}

func (rib *departedRIB) watch(peer *Peer) {
	rib.mu.Lock()
	defer rib.mu.Unlock()
	rib.peer = peer
}

func (rib *departedRIB) seen() []departedPurge {
	rib.mu.Lock()
	defer rib.mu.Unlock()
	return append([]departedPurge(nil), rib.purges...)
}

// departedRIBLab runs a lab whose purge command rib answers, with the first
// session of departingAS established and ended.
func departedRIBLab(t *testing.T, name string, rib *departedRIB) (*asChangeLab, *Peer) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "RIB fixture that holds the paths of a departed peer",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnExecuteCommand(func(_, _ string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
				return rib.purge(args)
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: retainedPurgeCommand}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	lab := dynamicASChangeLab(t, name)
	process := lab.r.api.ProcessManager().Get(keytest.Default(name))
	require.NotNil(t, process)
	require.NotNil(t, process.Bridge())
	lowEventually(t, process.Bridge().HasExecuteCommand, "purge-stale callback published")

	conn, peer, session := lab.establish(t, departingAS)
	rib.watch(peer)
	lab.end(t, conn, peer, session)
	return lab, peer
}

// TestDepartedPathsPurgedBeforeAnotherASEstablishes returns to a member whose
// paths bgp-rib can still retain, with the same AS and with another one.
//
// VALIDATES: RFC 4724 Section 4.2. The same AS keeps the retained paths, which
// its routing updates replace. Another AS has them purged once, while the
// member is not Established and still carries the AS they came from.
// PREVENTS: the paths of one AS judged, selected and forwarded as routes of
// another one until its End-of-RIB; and a restart of the same peer losing them.
// MUTATION: dropDepartedAS returns before runRetainedPurge (second case), or
// ignores that departed equals arrived (first case).
func TestDepartedPathsPurgedBeforeAnotherASEstablishes(t *testing.T) {
	t.Run("same AS", func(t *testing.T) {
		rib := &departedRIB{}
		lab, peer := departedRIBLab(t, "departed-rib-same", rib)
		_, again, _ := lab.establish(t, departingAS)
		require.Same(t, peer, again)
		assert.Empty(t, rib.seen(), "a peer that came back keeps its retained paths")
		assert.Equal(t, uint32(departingAS), peer.PeerAS())
		assert.Equal(t, []string{"in-65003"}, importRefs(peer))
	})
	t.Run("another AS", func(t *testing.T) {
		rib := &departedRIB{}
		lab, peer := departedRIBLab(t, "departed-rib-other", rib)
		_, again, _ := lab.establish(t, arrivingAS)
		require.Same(t, peer, again)
		purges := rib.seen()
		require.Len(t, purges, 1)
		assert.Equal(t, []string{asChangeAddr.String()}, purges[0].args)
		assert.Equal(t, uint32(departingAS), purges[0].as, "the member still carries the AS of the paths")
		assert.NotEqual(t, PeerStateEstablished, purges[0].state)
		assert.Equal(t, uint32(arrivingAS), peer.PeerAS())
	})
}

// TestRefusedPurgeClosesTheSessionOfAnotherAS has bgp-rib refuse the purge the
// first time another AS connects.
//
// VALIDATES: the session is closed, the member keeps the AS of the paths that
// can remain, and the next connection of that AS, whose purge succeeds,
// establishes.
// PREVENTS: a failed purge read as done, which hands the paths to the new AS.
// MUTATION: the Established arm of runOnce ignores the refusal.
func TestRefusedPurgeClosesTheSessionOfAnotherAS(t *testing.T) {
	rib := &departedRIB{refusals: 1}
	lab, peer := departedRIBLab(t, "departed-rib-refusing", rib)

	conn := lab.open(t, arrivingAS)
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	refused := peer.currentSession()
	require.NotNil(t, refused)
	delayOpenWrite(t, conn, &message.Keepalive{})
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(startWindowBound)))
	_, err := conn.Read(make([]byte, 1))
	require.Error(t, err)
	require.NotErrorIs(t, err, os.ErrDeadlineExceeded, "the session stayed open")
	assert.Equal(t, uint32(departingAS), peer.PeerAS())
	lowEventually(t, func() bool { return peer.currentSession() != refused }, "end of the refused session")

	lab.establish(t, arrivingAS)
	assert.Len(t, rib.seen(), 2)
	assert.Equal(t, uint32(arrivingAS), peer.PeerAS())
}

// TestRefusedPurgeRaisesOneEvent has bgp-rib refuse the purge when another AS
// connects.
//
// VALIDATES: AC-41: one doctor-bgp-departed-paths-kept event names the peer's
// address and the fix of that refusal.
// PREVENTS: a session Ze closes by itself with nothing that tells the operator why.
// MUTATION: reportDepartedPathsKept raises no event.
func TestRefusedPurgeRaisesOneEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	lab, peer := departedRIBLab(t, "departed-rib-reporting", &departedRIB{refusals: 1})

	conn := lab.open(t, arrivingAS)
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	refused := peer.currentSession()
	require.NotNil(t, refused)
	delayOpenWrite(t, conn, &message.Keepalive{})
	lowEventually(t, func() bool { return peer.currentSession() != refused }, "end of the refused session")

	events := slices.DeleteFunc(report.Errors(0), func(issue report.Issue) bool {
		return issue.Code != codeDoctorBGPDepartedPathsKept
	})
	require.Len(t, events, 1)
	assert.Equal(t, asChangeAddr.String(), events[0].Subject)
	assert.Equal(t, exampleShowErrors, events[0].Fix)
	assert.Contains(t, events[0].Message, "a destination refused the withdrawal")
}

// TestDepartedASPublishesTheGraphOnlyWhenItHeldIt returns to a member with another
// AS, when the published delivery graph never held the first one, and when it did.
//
// VALIDATES: docs/architecture/api/architecture.md, Design decisions: the role
// graph is compiled once for one node set. The graph stays the same one while the
// node of the member is the same, and another one, without the departed AS, is
// published when its node held the facts of that AS.
// PREVENTS: one compile of the whole graph for each AS change on an exchange, and
// a member of one AS whose node says iBGP because of the AS before it.
// MUTATION: republishDepartedNode publishes always, or never.
func TestDepartedASPublishesTheGraphOnlyWhenItHeldIt(t *testing.T) {
	nodeOf := func(r *Reactor, peer *Peer) pluginserver.DeliveryPeer {
		r.mu.RLock()
		defer r.mu.RUnlock()
		return r.publishedDeliveryPeerLocked(peer)
	}
	t.Run("never held", func(t *testing.T) {
		lab := dynamicASChangeLab(t)
		conn, peer, session := lab.establish(t, departingAS)
		lab.end(t, conn, peer, session)
		published := lab.r.api.DeliveryGraph()
		node := nodeOf(lab.r, peer)
		require.True(t, published.HoldsNode(&node), "precondition: the graph holds the member")

		lab.establish(t, arrivingAS)
		assert.Same(t, published, lab.r.api.DeliveryGraph(), "the graph was compiled again for the same nodes")
	})
	t.Run("held", func(t *testing.T) {
		lab := dynamicASChangeLab(t)
		conn, peer, session := lab.establish(t, asChangeLocal)
		// Any peer change publishes the whole graph, this session's facts included.
		lab.r.mu.Lock()
		lab.r.publishDeliveryGraphLocked()
		lab.r.mu.Unlock()
		published := lab.r.api.DeliveryGraph()
		node := nodeOf(lab.r, peer)
		require.Equal(t, sessionTypeIBGP, node.SessionFacts["session-type"])
		require.True(t, published.HoldsNode(&node), "precondition: the graph holds the facts of the first AS")
		lab.end(t, conn, peer, session)

		lab.establish(t, arrivingAS)
		current := lab.r.api.DeliveryGraph()
		assert.NotSame(t, published, current)
		node = nodeOf(lab.r, peer)
		assert.Equal(t, "ebgp", node.SessionFacts["session-type"])
		assert.True(t, current.HoldsNode(&node), "the graph still holds the departed AS")
	})
}

// TestLearnedASBelongsToItsSession reads the settings an OPEN is judged by, and
// the AS an event names, around the end of the session that learned it.
//
// VALIDATES: while the session is Established both answer its AS. From the
// moment its FSM left Established, with the Peer still holding the session, an
// OPEN is judged by the template; an event of another session names no AS, and
// the settings keep it for the retained paths.
// PREVENTS: a connection accepted while the old session goes down judged by its
// AS, and the OPEN of one AS reported under the AS before it.
// MUTATION: openingSettings compares the connection alone; peerASOn returns
// settings.PeerAS for every session.
func TestLearnedASBelongsToItsSession(t *testing.T) {
	settings := NewPeerSettings(asChangeAddr, 65000, 0, 0x01010101)
	settings.Connection = ConnectionPassive
	settings.IsDynamic = true
	peer := NewPeer(settings)
	incumbent, remote := candidateRouterIDSession(t, peer, 0x02020202)
	peer.mu.Lock()
	peer.session = incumbent
	peer.mu.Unlock()
	require.Zero(t, peer.openingSettings().PeerAS, "nothing is learned before Established")
	delayOpenWrite(t, remote, &message.Keepalive{})
	require.NoError(t, incumbent.ReadAndProcess())
	peer.resolveDynamicPeerSettings(incumbent)
	next := peer.newSession()
	t.Cleanup(next.stopSessionTimers)

	assert.Equal(t, uint32(65001), peer.openingSettings().PeerAS)
	assert.Equal(t, uint32(65001), peer.peerASOn(incumbent))
	assert.Zero(t, peer.peerASOn(next))

	incumbent.logFSMEvent(fsm.EventTCPConnectionFails)
	require.NotEqual(t, fsm.StateEstablished, incumbent.State())
	require.Same(t, incumbent, peer.currentSession())
	assert.Zero(t, peer.openingSettings().PeerAS)
	assert.Equal(t, uint32(65001), peer.PeerAS())
	assert.Equal(t, uint32(65001), peer.peerASOn(incumbent))
	assert.Equal(t, uint32(65001), peer.peerASOn(nil))
}

// TestMigrationGroupKeepsItsPeerAcrossItsTwoASes moves a member of an RFC 7705
// group from the global AS to the migration AS.
//
// VALIDATES: RFC 7705 Section 4.2 describes one iBGP peer under two AS numbers,
// so the change purges nothing and forgets nothing.
// PREVENTS: a peer that finishes its renumbering losing its retained paths.
// MUTATION: dropDepartedAS does not read MigrationAS.
func TestMigrationGroupKeepsItsPeerAcrossItsTwoASes(t *testing.T) {
	settings := NewPeerSettings(asChangeAddr, 65000, 0, 0x01010101)
	settings.IsDynamic = true
	settings.MigrationAS = 65100
	peer := NewPeer(settings)
	first := NewSession(settings)
	first.mu.Lock()
	first.peerOpen = &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 0x02020202}
	first.mu.Unlock()
	peer.resolveDynamicPeerSettings(first)
	require.Equal(t, uint32(65000), peer.PeerAS())

	second := NewSession(settings)
	second.negotiatedPeerAS.Store(65100)
	require.Nil(t, peer.dropDepartedAS(second))
	assert.Equal(t, uint32(65000), peer.PeerAS(), "the establishment that follows publishes the new AS")
	assert.Equal(t, uint32(65000), peer.peerASOn(first))
}
