// Design: docs/architecture/behavior/peer-lifecycle.md -- an idle dynamic member whose paths are retained stays
// Related: dynamic_peer_retained.go -- retainsPaths, reportRetentionUnanswered
// Related: dynamic_peer_idle.go -- removeIdleDynamicPeer
// Related: dynamic_peer_as_test.go -- asChangeLab, asChangeGroup
// Related: llgr_down_writer_test.go -- the same plugins beside two static peers

package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// endIdleTime waits for the idle time of member, which has no session, and ends
// it as its timer does. It returns the timer it ended.
func (lab *asChangeLab) endIdleTime(t *testing.T, member *Peer) *dynamicIdleTimer {
	t.Helper()
	lowEventually(t, func() bool { return idleTimerOf(lab.r, member) != nil }, "idle time after the session")
	fired := idleTimerOf(lab.r, member)
	lab.r.removeIdleDynamicPeer(member, fired)
	return fired
}

// requireStaysIdle checks that member outlived the idle time of fired, and that
// another one runs.
func (lab *asChangeLab) requireStaysIdle(t *testing.T, member *Peer, fired *dynamicIdleTimer) {
	t.Helper()
	require.True(t, memberPresent(lab.r, member), "the member was removed")
	next := idleTimerOf(lab.r, member)
	require.NotNil(t, next, "no idle time runs, so the member stays for good")
	require.NotSame(t, fired, next)
}

// retainingLab runs the real bgp-rib and bgp-gr beside a listen-range group whose
// local OPEN states Graceful Restart and a Long-Lived Stale Time for ipv4/unicast.
func retainingLab(t *testing.T) (*asChangeLab, *pluginserver.Server, *DynamicGroupConfig) {
	t.Helper()
	listenPort := freePort(t)
	group := asChangeGroup(t, uint16(listenPort), "in")
	accept, err := filterapi.NewPolicy(nil, routepolicy.FinalAccept)
	require.NoError(t, err)
	group.Settings.ImportPolicy = accept
	restart, err := capability.Parse([]byte{64, 6, 0, 120, 0, 1, 1, 0x80, 71, 7, 0, 1, 1, 0x80, 0, 14, 16})
	require.NoError(t, err)
	group.Settings.Capabilities = append([]capability.Capability{
		&capability.ASN4{ASN: uint32(asChangeLocal)},
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
	}, restart...)
	for name, receive := range map[string]string{
		"bgp-gr":         "open state eor",
		"bgp-rib":        "update state refresh",
		"bgp-rs":         "update-received state open-received",
		"bgp-adj-rib-in": "update-received state",
	} {
		addTestPeerBusGrant(group.Settings, testPeerEndpointGrant{Name: name, Receive: strings.Fields(receive)})
	}

	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := flowForwardPluginServer(t, r,
		plugin.PluginConfig{Name: routepolicy.PluginName, Internal: true, Encoder: "json"},
		plugin.PluginConfig{Name: "bgp-gr", Internal: true, Encoder: "json"})
	r.SetPluginServer(srv)
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	lab := &asChangeLab{r: r, endpoint: startWindowEndpoint(listenPort), up: make(chan *plugin.PeerInfo, 4)}
	r.AddPeerLifecycleCallback(&dynamicStartupCallback{established: lab.up})
	startBorrowedPeers(t, r, srv)
	return lab, srv, group
}

// connectRestartingNeighbor adds restart to the OPEN and waits for Established.
func (lab *asChangeLab) connectRestartingNeighbor(t *testing.T, restart []byte) net.Conn {
	t.Helper()
	conn := dialStartWindow(t, lab.endpoint)
	delayOpenWrite(t, conn, &message.Open{
		Version: 4, MyAS: departingAS, HoldTime: 90, BGPIdentifier: 0x0a000001,
		OptionalParams: append([]byte{
			2, 6, 65, 4, 0, 0, 0xfd, 0xeb, // ASN4: 65003.
			2, 6, 1, 4, 0, 1, 0, 1, // IPv4 unicast.
		}, restart...),
	})
	require.Equal(t, msgtype.TypeOPEN, readBGPFrame(t, conn))
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	delayOpenWrite(t, conn, &message.Keepalive{})
	select {
	case <-lab.up:
	case <-time.After(startWindowBound):
		require.FailNow(t, "the session never established")
	}
	return conn
}

// loseRestartingNeighbor has the neighbor announce 10.0.3.0/24 and close TCP
// with no NOTIFICATION once stored answers that route. It returns the member.
func (lab *asChangeLab) loseRestartingNeighbor(t *testing.T, stored func() []llgrWriterRoute, restart []byte) *Peer {
	t.Helper()
	conn := lab.connectRestartingNeighbor(t, restart)
	member := peerAt(t, lab.r, asChangeAddr.String())
	delayOpenWrite(t, conn, &message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP.
			0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xeb, // AS_PATH: 65003.
			0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP.
		},
		NLRI: []byte{24, 10, 0, 3},
	})
	lowEventually(t, func() bool { return len(stored()) == 1 }, "the received route")
	require.NoError(t, conn.Close())
	return member
}

// requireMemberLLGRDeadline checks the RIB's own record of the LLGR mark.
// Attaching LLGR_STALE alone can set stale level 2 even if the mark fails.
// retention is the time from the loss of the session to the expiry.
// The status view reports times to whole seconds.
func requireMemberLLGRDeadline(t *testing.T, srv *pluginserver.Server, retention time.Duration) {
	t.Helper()
	command := "show rib bgp | received | limit peer " + asChangeAddr.String() + " | status"
	lowEventually(t, func() bool {
		var status struct {
			Peers []struct {
				StaleAt   time.Time `json:"stale-at"`
				ExpiresAt time.Time `json:"expires-at"`
			} `json:"gr-state"`
		}
		require.NoError(t, json.Unmarshal(fixtureRIBCommand(t, srv, command), &status))
		if len(status.Peers) != 1 {
			return false
		}
		peer := status.Peers[0]
		period := peer.ExpiresAt.Sub(peer.StaleAt)
		return period >= retention-time.Second && period <= retention
	}, "the RIB to record the member's LLGR deadline")
}

// TestRetainedMemberOutlivesItsIdleTime ends the idle time of a member whose
// neighbor lost TCP, in its Restart Time and in its LLGR period, through the real
// bgp-gr and bgp-rib.
//
// VALIDATES: RFC 9494 Section 4.2: "After the session goes down, and before the
// session is re-established, the stale routes for an AFI/SAFI MUST be retained."
// The member stays with its stale path and keeps its place under max-peers. It is
// removed at the first idle time that ends after the retention did.
// PREVENTS: a connect-retry shorter than the Restart Time, or any LLGR period,
// ending a retention early.
// MUTATION: removeIdleDynamicPeer removes a member whose paths are retained.
func TestRetainedMemberOutlivesItsIdleTime(t *testing.T) {
	for _, tc := range []struct {
		name    string
		restart byte
		level   uint8
	}{
		{"in the Restart Time", 120, 1},
		{"in the LLGR period after the Restart Time", 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab, srv, group := retainingLab(t)
			stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", asChangeAddr.String()) }
			member := lab.loseRestartingNeighbor(t, stored, []byte{
				2, 8, 64, 6, 0, tc.restart, 0, 1, 1, 0x80,
				2, 9, 71, 7, 0, 1, 1, 0x80, 0, 0, 60, // LLST: 60 seconds.
			})
			staleAt := func() bool {
				rows := stored()
				return len(rows) == 1 && rows[0].Attributes.StaleLevel == tc.level
			}
			lowEventually(t, staleAt, "the stale route")
			if tc.level == 2 {
				requireMemberLLGRDeadline(t, srv, time.Duration(tc.restart)*time.Second+60*time.Second)
			}
			for range 2 {
				fired := lab.endIdleTime(t, member)
				lab.requireStaysIdle(t, member, fired)
				require.True(t, staleAt(), "the idle time ended the retention")
			}
			require.Equal(t, int32(1), group.ActivePeers.Load())

			_, cause := lab.r.runRetainedPurge(member)
			require.NoError(t, cause)
			require.Empty(t, stored(), "precondition: the retention ended")
			lab.endIdleTime(t, member)
			assert.False(t, memberPresent(lab.r, member), "the member outlived its retention")
			assert.Zero(t, group.ActivePeers.Load())
		})
	}
}

// TestLLGRExpiryLetsTheMemberGo checks the first idle time with a real
// LLGR route and the first one after its family timer runs out.
//
// VALIDATES: RFC 9494 Section 4.2, a zero Restart Time takes the route directly
// into LLGR. The member stays while the route is stale and then frees its place.
// PREVENTS: removing the member before LLST expiry or holding it forever.
// MUTATION: return true for a zero count in retainsPaths.
func TestLLGRExpiryLetsTheMemberGo(t *testing.T) {
	lab, srv, group := retainingLab(t)
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", asChangeAddr.String()) }
	member := lab.loseRestartingNeighbor(t, stored, []byte{
		2, 8, 64, 6, 0, 0, 0, 1, 1, 0x80,
		2, 9, 71, 7, 0, 1, 1, 0x80, 0, 0, 2,
	})
	fired := lab.endIdleTime(t, member)
	lab.requireStaysIdle(t, member, fired)
	rows := stored()
	require.Len(t, rows, 1)
	require.Equal(t, uint8(2), rows[0].Attributes.StaleLevel)
	requireMemberLLGRDeadline(t, srv, 2*time.Second)
	lowEventually(t, func() bool { return len(stored()) == 0 }, "LLST expiry")
	lab.endIdleTime(t, member)
	require.False(t, memberPresent(lab.r, member))
	require.Zero(t, group.ActivePeers.Load())
}

// TestNotificationDuringLLGRLetsTheMemberGo re-establishes with both forwarding
// bits set and sends a NOTIFICATION before End-of-RIB.
//
// VALIDATES: RFC 4724 Section 4, normal BGP procedures resume. The stale path
// survives the reconnect but neither it nor its member survives the next idle time.
// PREVENTS: the old LLGR cycle keeping a place under max-peers after a Cease.
// MUTATION: retain a member with no stale paths.
func TestNotificationDuringLLGRLetsTheMemberGo(t *testing.T) {
	lab, srv, group := retainingLab(t)
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", asChangeAddr.String()) }
	restart := []byte{
		2, 8, 64, 6, 0, 0, 0, 1, 1, 0x80,
		2, 9, 71, 7, 0, 1, 1, 0x80, 0, 0, 60,
	}
	member := lab.loseRestartingNeighbor(t, stored, restart)
	fired := lab.endIdleTime(t, member)
	lab.requireStaysIdle(t, member, fired)
	requireMemberLLGRDeadline(t, srv, 60*time.Second)
	conn := lab.connectRestartingNeighbor(t, restart)
	rows := stored()
	require.Len(t, rows, 1)
	require.Equal(t, uint8(2), rows[0].Attributes.StaleLevel)
	delayOpenWrite(t, conn, &message.Notification{ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseAdminShutdown})
	lowEventually(t, func() bool { return len(stored()) == 0 }, "the NOTIFICATION to end retention")
	require.NoError(t, conn.Close())
	lab.endIdleTime(t, member)
	require.False(t, memberPresent(lab.r, member))
	require.Zero(t, group.ActivePeers.Load())
}

// TestRetentionThatRanOutLetsTheMemberGo loses a neighbor with a Restart Time of
// two seconds and no Long-Lived Graceful Restart, and ends no retention itself:
// the timer of the real bgp-gr does.
//
// VALIDATES: RFC 4724 Section 4.2: "If the session does not get re-established
// within the "Restart Time" that the peer advertised previously, the Receiving
// Speaker MUST delete all the stale routes from the peer that it is retaining."
// bgp-rib then says that nothing is retained, with the member still there, and
// the next idle time removes the member and frees its place.
// PREVENTS: keeping a member after its last retained route is gone.
// MUTATION: return true for a zero count in retainsPaths.
func TestRetentionThatRanOutLetsTheMemberGo(t *testing.T) {
	lab, srv, group := retainingLab(t)
	var verdict atomic.Pointer[retention.Verdict]
	stopVerdicts := lab.r.api.Subscribe(retention.Namespace, retention.EventType, func(payload any) {
		if v, ok := payload.(*retention.Verdict); ok && v.PeerAddress == asChangeAddr.String() {
			verdict.Store(v)
		}
	})
	t.Cleanup(stopVerdicts)
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", asChangeAddr.String()) }
	member := lab.loseRestartingNeighbor(t, stored, []byte{2, 8, 64, 6, 0, 2, 0, 1, 1, 0x80})

	// bgp-gr sends its verdict after it marked the routes stale, so nothing
	// retained from here on means that the retention ended.
	lowEventually(t, func() bool { return verdict.Load() != nil }, "the verdict of bgp-gr on the lost session")
	require.Equal(t, []string{family.IPv4Unicast.String()}, verdict.Load().Families, "precondition: the route is retained")
	lowEventually(t, func() bool {
		retained, err := lab.r.retainsPaths(member)
		require.NoError(t, err)
		return !retained
	}, "the end of the Restart Time")
	require.Empty(t, stored(), "the stale route outlived the Restart Time")
	require.True(t, memberPresent(lab.r, member), "precondition: no idle time ended yet")
	require.Equal(t, int32(1), group.ActivePeers.Load())

	lab.endIdleTime(t, member)
	assert.False(t, memberPresent(lab.r, member), "the member outlived its retention")
	assert.Zero(t, group.ActivePeers.Load())
}

// answeringRIB is a RIB fixture that answers the retention question. It records
// the words of each one: its arguments, then any pipe operation. The purge command
// is recorded too, with the word purge in front. answer MUST be set before the
// first question.
type answeringRIB struct {
	mu     sync.Mutex
	asked  []string
	answer func() (any, error)
}

func (rib *answeringRIB) query(args []string, pipe []sdk.PipeOperation) (string, any, error) {
	words := slices.Clone(args)
	for _, operation := range pipe {
		words = append(words, "|", operation.Name)
		words = append(words, operation.Args...)
	}
	rib.mu.Lock()
	rib.asked = append(rib.asked, strings.Join(words, " "))
	rib.mu.Unlock()
	data, err := rib.answer()
	if err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, data, nil
}

func (rib *answeringRIB) questions() []string {
	rib.mu.Lock()
	defer rib.mu.Unlock()
	return slices.Clone(rib.asked)
}

// registerAnsweringRIB registers rib as a plugin that holds the retention question
// and the purge. It restores the registry when the test ends.
func registerAnsweringRIB(t *testing.T, name string, rib *answeringRIB) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "RIB fixture that answers what it retains",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnExecuteCommand(func(_, command string, args []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
				if command == retainedPurgeCommand {
					args = append([]string{"purge"}, args...)
				}
				return rib.query(args, pipe)
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Commands: []sdk.CommandDecl{{Name: ribevents.QueryRetainedCommand}, {Name: retainedPurgeCommand}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
}

// answeringRIBLab runs a lab whose retention question rib answers, with one
// session of departingAS established and ended.
func answeringRIBLab(t *testing.T, name string, rib *answeringRIB) (*asChangeLab, *Peer) {
	t.Helper()
	registerAnsweringRIB(t, name, rib)
	lab := dynamicASChangeLab(t, name)
	process := lab.r.api.ProcessManager().Get(name)
	require.NotNil(t, process)
	require.NotNil(t, process.Bridge())
	lowEventually(t, process.Bridge().HasExecuteCommand, "query callback published")

	conn, member, session := lab.establish(t, departingAS)
	lab.end(t, conn, member, session)
	return lab, member
}

// TestIdleTimeAsksTheRIBAboutTheMember ends the idle time of a member while
// bgp-rib answers each thing it can say about the member's paths.
//
// VALIDATES: a stale path keeps the member, an empty cycle does not. One
// question names this member alone.
// PREVENTS: treating a cycle as a retained route, or building a row per route.
// MUTATION: return true for a zero count in retainsPaths.
func TestIdleTimeAsksTheRIBAboutTheMember(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer map[string]any
		stays  bool
	}{
		{"stale", map[string]any{"stale-routes": 1}, true},
		{"cycle", map[string]any{"stale-routes": 0, "graceful-restart": true}, false},
		{"nothing", map[string]any{"stale-routes": 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rib := &answeringRIB{answer: func() (any, error) { return tc.answer, nil }}
			lab, member := answeringRIBLab(t, "answering-rib-"+tc.name, rib)
			fired := lab.endIdleTime(t, member)
			require.Equal(t, []string{"127.0.0.1"}, rib.questions())
			if tc.stays {
				lab.requireStaysIdle(t, member, fired)
				return
			}
			require.False(t, memberPresent(lab.r, member))
		})
	}
}

// TestRetentionCommandsNameALinkLocalPeerWithItsZone purges the retained paths of
// a peer at a link-local address, then asks what is retained of it.
//
// VALIDATES: both commands pass the dispatcher's judgment of their arguments, and
// bgp-rib receives the address with its zone. A member of a listen range over
// link-local addresses keeps the zone of its connection.
// PREVENTS: the purge refused by the grammar, so each session of another AS at that
// address is closed (spec-irr-policy-per-session AC-41).
// MUTATION: the peer leaf of purge-retained has the type zt:ip-address.
func TestRetentionCommandsNameALinkLocalPeerWithItsZone(t *testing.T) {
	const name = "scoped-answering-rib"
	rib := &answeringRIB{answer: func() (any, error) {
		return map[string]any{"stale-routes": 0}, nil
	}}
	registerAnsweringRIB(t, name, rib)
	r := New(&Config{ListenAddr: "127.0.0.1:0", LocalAS: 65001})
	process := policyFinalPluginServer(t, r, name).ProcessManager().Get(name)
	require.NotNil(t, process)
	require.NotNil(t, process.Bridge())
	lowEventually(t, process.Bridge().HasExecuteCommand, "query callback published")
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("fe80::2%sp"), 65001, 65002, 0x01020301))

	_, cause := r.runRetainedPurge(peer)
	require.NoError(t, cause)
	retained, err := r.retainsPaths(peer)
	require.NoError(t, err)
	require.False(t, retained)
	require.Equal(t, []string{"purge fe80::2%sp", "fe80::2%sp"}, rib.questions())
}

// retentionUnansweredEvents lists the events raised for peerAddr because bgp-rib
// did not say what it retains.
func retentionUnansweredEvents(peerAddr string) []report.Issue {
	return slices.DeleteFunc(report.Errors(0), func(issue report.Issue) bool {
		return issue.Code != codeDoctorBGPRetentionUnanswered || issue.Subject != peerAddr
	})
}

// TestUnansweredRetentionKeepsTheMember ends two idle times of a member while
// bgp-rib refuses the question, answers it with something else, or omits the count.
//
// VALIDATES: the member stays both times, and one event says so, with the command
// that shows what bgp-rib retains.
// PREVENTS: a failure read as "not retained", which drops paths RFC 9494 Section
// 4.2 says to retain, and an event for each idle time.
// MUTATION: removeIdleDynamicPeer ignores the error of retainsPaths, or
// retainsPaths reads an absent count as 0.
func TestUnansweredRetentionKeepsTheMember(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer func() (any, error)
	}{
		{"refused", func() (any, error) { return nil, errors.New("the RIB is stopping") }},
		{"other-answer", func() (any, error) { return map[string]any{"running": true}, nil }},
		{"no-count", func() (any, error) { return map[string]any{"graceful-restart": false}, nil }},
		{"null-count", func() (any, error) { return map[string]any{"stale-routes": nil}, nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			lab, member := answeringRIBLab(t, "unanswering-rib-"+tc.name, &answeringRIB{answer: tc.answer})
			for range 2 {
				fired := lab.endIdleTime(t, member)
				lab.requireStaysIdle(t, member, fired)
			}
			events := retentionUnansweredEvents("127.0.0.1")
			require.Len(t, events, 1)
			assert.Equal(t, "ze show rib bgp | received | limit peer 127.0.0.1 | status", events[0].Fix)
		})
	}
}

// TestSessionDuringTheRetentionQuestionKeepsTheMember brings a session up while
// the end of the idle time waits for bgp-rib, which then says that nothing is
// retained.
//
// VALIDATES: the question holds no lock an establishment needs, and the member
// and its session stay: the answer is about a member that had no session.
// PREVENTS: a neighbor that came back losing its new session to an old question.
// MUTATION: removeIdleDynamicPeer does not look at the member again after the
// answer.
func TestSessionDuringTheRetentionQuestionKeepsTheMember(t *testing.T) {
	asked, release := make(chan struct{}), make(chan struct{})
	letGo := sync.OnceFunc(func() { close(release) })
	defer letGo()
	lab, member := answeringRIBLab(t, "waiting-rib", &answeringRIB{answer: func() (any, error) {
		close(asked)
		<-release
		return map[string]any{"stale-routes": 0}, nil
	}})
	lowEventually(t, func() bool { return idleTimerOf(lab.r, member) != nil }, "idle time after the session")
	fired := idleTimerOf(lab.r, member)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		lab.r.removeIdleDynamicPeer(member, fired)
	}()
	select {
	case <-asked:
	case <-time.After(startWindowBound):
		require.FailNow(t, "bgp-rib was never asked")
	}

	_, again, session := lab.establish(t, departingAS)
	letGo()
	select {
	case <-ended:
	case <-time.After(startWindowBound):
		require.FailNow(t, "the idle time never ended")
	}
	require.Same(t, member, again)
	require.True(t, memberPresent(lab.r, member), "the old question removed the member")
	assert.Same(t, session, member.currentSession())
	assert.Equal(t, fsm.StateEstablished, session.State())
	assert.Nil(t, idleTimerOf(lab.r, member), "an idle timer runs beside the Established session")
}

// TestIdleMemberLeavesWithNoRIB ends the idle time of a member on a daemon whose
// plugin server runs no RIB.
//
// VALIDATES: the member is removed: no process can retain its paths.
// PREVENTS: an absent bgp-rib read as no answer, which keeps every idle member and
// fills the group to max-peers.
// MUTATION: retainsPaths answers true when no process holds the command.
func TestIdleMemberLeavesWithNoRIB(t *testing.T) {
	lab := dynamicASChangeLab(t)
	require.Nil(t, lab.r.api.Dispatcher().Registry().Lookup(ribevents.QueryRetainedCommand), "precondition: no RIB runs")
	conn, member, session := lab.establish(t, departingAS)
	lab.end(t, conn, member, session)
	lab.endIdleTime(t, member)
	require.False(t, memberPresent(lab.r, member))
}

// TestStoppingReactorRemovesNoIdleMember ends an idle time after the reactor began
// to stop.
//
// VALIDATES: the member is left to the stop, and no idle time starts again.
// PREVENTS: a timer that asks a stopping plugin server and starts again for as
// long as the process lives.
// MUTATION: idleTimeEndedLocked does not read Reactor.stopping.
func TestStoppingReactorRemovesNoIdleMember(t *testing.T) {
	r, member, fake := idleMember(t, "185.1.69.66")
	rec := recordRemovals(r)
	r.scheduleDynamicPeerCleanup(member)
	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()

	fake.Add(idleTimeout)
	require.True(t, memberPresent(r, member))
	require.Empty(t, rec.seen())
	_, running := fake.NextTimer()
	require.False(t, running, "another idle time runs")
}

// TestStoppedConfiguredRIBKeepsTheMember ends the idle time of a member when no
// RIB process has registered the query command, comparing a daemon whose
// configuration runs bgp-rib (stopped or restarting) with one that runs none.
//
// VALIDATES: a configured bgp-rib that is stopped (ErrConfiguredPluginNotRunning)
// keeps the idle dynamic member, re-arms its idle timer, and raises
// doctor-bgp-retention-unanswered with the plugin restart fix; an unconfigured
// RIB (ErrUnknownCommand alone) removes the member with no error raised.
// PREVENTS: a stopping or restarting bgp-rib misread as absent, which deletes
// the member and drops paths RFC 9494 Section 4.2 says to retain.
// MUTATION: retainsPaths short-circuits on a nil registry lookup or ignores
// ErrConfiguredPluginNotRunning.
func TestStoppedConfiguredRIBKeepsTheMember(t *testing.T) {
	require.True(t, registry.Has("bgp-rib"), "precondition: bgp-rib is compiled into the registry")
	for _, tc := range []struct {
		name    string
		configs []plugin.PluginConfig
		stays   bool
		fix     string
	}{
		{
			name:    "configured-stopped",
			configs: []plugin.PluginConfig{{Name: "bgp-rib", Internal: true}},
			stays:   true,
			fix:     "ze request plugin restart bgp-rib",
		},
		{
			name:    "unconfigured",
			configs: nil,
			stays:   false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			r, member, fake := idleMember(t, "185.1.69.67")
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reactorAPIAdapter{r: r})
			require.NoError(t, err)
			srv.SetProcessManagerForTest(process.NewProcessManager(tc.configs))
			r.SetPluginServer(srv)
			require.Nil(t, srv.Dispatcher().Registry().Lookup(ribevents.QueryRetainedCommand),
				"precondition: no running process holds the query command")

			r.scheduleDynamicPeerCleanup(member)
			fired := idleTimerOf(r, member)
			require.NotNil(t, fired)

			fake.Add(idleTimeout)
			if !tc.stays {
				require.False(t, memberPresent(r, member), "an unconfigured RIB must let the idle member go")
				assert.Empty(t, retentionUnansweredEvents(member.peerAddrLabel()))
				return
			}
			require.True(t, memberPresent(r, member), "a stopped configured bgp-rib must keep the idle member")
			next := idleTimerOf(r, member)
			require.NotNil(t, next, "the idle timer must be re-armed")
			require.NotSame(t, fired, next)
			events := retentionUnansweredEvents(member.peerAddrLabel())
			require.Len(t, events, 1)
			assert.Equal(t, tc.fix, events[0].Fix)
		})
	}
}

// TestReactorStopCancelsInFlightRetentionQuery blocks bgp-rib while
// removeIdleDynamicPeer waits on retainsPaths, then stops the reactor.
//
// VALIDATES: Reactor.Stop cancels r.ctx, which cancels retainsPaths's
// RequestContext so removeIdleDynamicPeer returns promptly instead of waiting
// for the command timeout, without removing the member or raising an error.
// PREVENTS: retainsPaths using context.Background and hanging past reactor stop.
// MUTATION: retainsPaths passes context.Background() instead of r.ctx.
func TestReactorStopCancelsInFlightRetentionQuery(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	asked, release := make(chan struct{}), make(chan struct{})
	letGo := sync.OnceFunc(func() { close(release) })
	defer letGo()
	lab, member := answeringRIBLab(t, "canceling-rib", &answeringRIB{answer: func() (any, error) {
		close(asked)
		<-release
		return map[string]any{"stale-routes": 0}, nil
	}})
	lowEventually(t, func() bool { return idleTimerOf(lab.r, member) != nil }, "idle time after the session")
	fired := idleTimerOf(lab.r, member)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		lab.r.removeIdleDynamicPeer(member, fired)
	}()
	select {
	case <-asked:
	case <-time.After(startWindowBound):
		require.FailNow(t, "bgp-rib was never asked")
	}

	stopAndWait(t, lab.r)
	select {
	case <-ended:
	case <-time.After(startWindowBound):
		require.FailNow(t, "retainsPaths did not cancel on Reactor.Stop")
	}
	assert.True(t, memberPresent(lab.r, member))
	assert.Nil(t, idleTimerOf(lab.r, member), "Reactor.Stop must leave no idle timer running")
	assert.Empty(t, retentionUnansweredEvents(member.peerAddrLabel()))
}
