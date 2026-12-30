// Design: docs/architecture/core-design.md -- the retained routes a post-commit export pass judges
// Related: policy_reload_relay.go -- policyReloadWalk, the walk under test
// Related: policy_reload.go -- replayNonSelectedRoutes, the pass that reads the pages

package reactor

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	endedReloadStore  = "policy-reload-store"
	endedReloadFirst  = "policy-reload-a"
	endedReloadSecond = "policy-reload-b"

	endedReloadLiveOne = "198.18.1.0/24"
	endedReloadKept    = "198.18.2.0/24"
	endedReloadOther   = "198.18.3.0/24"
	endedReloadLiveTwo = "198.18.4.0/24"
)

var endedReloadFlow = family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}

type endedReloadSource struct {
	peer    *Peer
	session *Session
}

// endedReloadFixture is one destination served by replaying processes, a store
// that answers their pages, and sources a test can end. The processes run, so
// the leases belong to the owner tokens the reload itself asks for.
type endedReloadFixture struct {
	t        *testing.T
	r        *Reactor
	dst      *Peer
	session  *Session
	conn     *recordingConn
	instance string
	live     endedReloadSource
	kept     endedReloadSource
	other    endedReloadSource

	mu      sync.Mutex
	pages   [][]rpc.StoredRoute
	calls   []string // "<command>@<instance>" of every request the store answered
	denied  map[string]bool
	onJudge map[string]func() // run once, when the export filter is asked about the prefix
	onPage  func(page int)
	leftOut string // The source that every page names as left out (leaveOut).
}

func newEndedReloadFixture(t *testing.T, instance string, owners ...string) *endedReloadFixture {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	r, _, dst, conn, _ := newSyncOrderRail(t)
	f := &endedReloadFixture{t: t, r: r, dst: dst, session: dst.currentSession(), conn: conn, instance: instance,
		denied: make(map[string]bool), onJudge: make(map[string]func())}
	dst.testInitialSync().sendingInitialRoutes.Store(0)
	f.session.initialReplay.Store(71)
	dst.establishedSession.Store(f.session)
	negotiateForwardTestFamilies(dst, family.IPv4Unicast, endedReloadFlow)
	dst.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	grants := make([]testPeerEndpointGrant, 0, len(owners))
	for _, owner := range owners {
		grants = append(grants, operatorGrant(owner, "state", "update"))
	}
	dst.settings.Bus = testBusBlockForGrants(grants...)
	r.filterTransportSeam = &answerTransport{reads: []string{"prefix"}, answer: f.judge}
	r.orderedEgressSteps = []orderedEgressStep{{name: policyChainStepName}}

	f.live = f.source("192.0.2.71", 65071)
	f.kept = f.source("192.0.2.72", 65072)
	f.other = f.source("192.0.2.73", 65073)
	dst.refreshForwardFacts()
	if instance != "" {
		t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
			return []command.NetworkInstance{{Name: instance, TableID: 1001}}
		}))
		moveToRenewInstance(t, r, dst, f.live.peer, f.kept.peer, f.other.peer)
	}

	for _, owner := range owners {
		f.register(owner, func(*sdk.Plugin) *sdk.Registration {
			return &sdk.Registration{Claims: []string{"bgp-peer-up-replay"},
				Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls()}
		}, "bgp-peer-up-replay")
	}
	f.register(endedReloadStore, func(p *sdk.Plugin) *sdk.Registration {
		p.OnExecuteInstanceCommand(f.execute)
		return &sdk.Registration{Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			Commands: []sdk.CommandDecl{
				{Name: ribevents.ReplayRoutesCommand, Instance: true},
				{Name: ribevents.ReconcileExportLocalCommand, Instance: true},
				{Name: recoveryCommandName},
			}}
	})
	server := policyFinalPluginServer(t, r, append([]string{endedReloadStore}, owners...)...)
	store := server.ProcessManager().Get(endedReloadStore)
	require.NotNil(t, store)
	require.NotNil(t, store.Bridge())
	lowEventually(t, store.Bridge().HasExecuteCommand, "the store publishes its command callback")
	return f
}

func (f *endedReloadFixture) register(name string, declare func(*sdk.Plugin) *sdk.Registration, claims ...string) {
	f.t.Helper()
	require.NoError(f.t, registry.Register(registry.Registration{
		Name: name, Description: "Export policy reload of an ended source", Claims: claims,
		Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			if err := p.Run(context.Background(), declare(p)); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
}

func (f *endedReloadFixture) source(address string, peerAS uint32) endedReloadSource {
	f.t.Helper()
	peer := NewPeer(&PeerSettings{Address: netip.MustParseAddr(address), Port: 179, LocalAS: 65000, PeerAS: peerAS})
	acceptingPolicies(f.t, peer.settings)
	session := sourceSessionFixture(f.t, peer)
	require.NoError(f.t, session.captureSourceReceipt(peer, &sourceReceipts))
	f.t.Cleanup(session.closeSourceReceipt)
	peer.reactor = f.r
	f.r.mu.Lock()
	f.r.peers[peer.settings.PeerKey()] = peer
	f.r.mu.Unlock()
	return endedReloadSource{peer: peer, session: session}
}

// execute answers the store's commands: one page for each cursor.
func (f *endedReloadFixture) execute(instance sdk.CommandInstance, _, name string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, name+"@"+instance.Name)
	onPage := f.onPage
	pages, leftOut := f.pages, f.leftOut
	f.mu.Unlock()
	if name != ribevents.ReplayRoutesCommand {
		return rpc.StatusDone, map[string]int{"replayed": 0}, nil
	}
	if len(args) < 2 {
		return "", nil, errors.New("the replay names no cursor")
	}
	// A family-scoped walk resumes at "<page>:1", a plain one at "<page>".
	cursor, _, _ := strings.Cut(args[1], ":")
	page, err := strconv.Atoi(cursor)
	if err != nil {
		return "", nil, err
	}
	if onPage != nil {
		onPage(page)
	}
	answer := ribevents.ReplayPage{Routes: []rpc.StoredRoute{}, Undecided: leftOut}
	if page < len(pages) {
		answer.Routes, answer.More = pages[page], page+1 < len(pages)
	}
	if len(args) == 4 && args[2] == ribevents.ReplayFamilyArgument {
		answer.Family, answer.LastCursor = args[3], strconv.Itoa(page+1)+":1"
	} else if page < len(pages) {
		answer.LastIndex = uint64(page) + 1 //nolint:gosec // a page index of a handful
	}
	return rpc.StatusDone, answer, nil
}

func (f *endedReloadFixture) judge(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
	var hook func()
	f.mu.Lock()
	for prefix, run := range f.onJudge {
		if answerFieldsContain(input, prefix) {
			hook = run
			delete(f.onJudge, prefix)
			break
		}
	}
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for prefix, denied := range f.denied {
		if denied && answerFieldsContain(input, prefix) {
			return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
		}
	}
	return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
}

func (f *endedReloadFixture) deny(prefixes ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.denied)
	for _, prefix := range prefixes {
		f.denied[prefix] = true
	}
}

func (f *endedReloadFixture) whenJudged(prefix string, run func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onJudge[prefix] = run
}

// serve sets the pages the store answers. Every route has its own message, so
// no two of them share one relayed UPDATE.
func (f *endedReloadFixture) serve(pages ...[]rpc.StoredRoute) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uint64(100)
	for _, page := range pages {
		for i := range page {
			id++
			page[i].MsgID = id
		}
	}
	f.pages = pages
}

// leaveOut has every page say that it leaves out source, whose import policy is being
// changed. Empty ends that. It takes no route off a page: serve does.
func (f *endedReloadFixture) leaveOut(source string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.leftOut = source
}

func (f *endedReloadFixture) route(source endedReloadSource, prefix string) rpc.StoredRoute {
	parsed := netip.MustParsePrefix(prefix)
	octets := parsed.Addr().As4()
	settings := source.peer.settings
	return rpc.StoredRoute{SourcePeer: source.peer.addrString, SourceOwner: source.peer.sourceOwner,
		SourceReceipt: source.session.sourceReceiptID(), SourceConnectionID: source.session.connectionID,
		SourcePolicyEpoch: source.peer.sourcePolicyEpoch.Load(),
		Family:            family.IPv4Unicast.String(), NLRIFraming: rpc.NLRIFramingPrefixOnly,
		NLRIHex:    hex.EncodeToString([]byte{24, octets[0], octets[1], octets[2]}),
		AttrHex:    hex.EncodeToString(synthesizedNextHopAttrs(settings.Address, settings.PeerAS)),
		NextHopHex: hex.EncodeToString(settings.Address.AsSlice())}
}

// page is the page most cases read: two retained routes between live ones.
func (f *endedReloadFixture) page() []rpc.StoredRoute {
	return []rpc.StoredRoute{f.route(f.live, endedReloadLiveOne), f.route(f.kept, endedReloadKept),
		f.route(f.other, endedReloadOther), f.route(f.live, endedReloadLiveTwo)}
}

// retain has the process named owner retain source, as a route server does when
// the source's session ends under graceful restart.
func (f *endedReloadFixture) retain(source endedReloadSource, owner string) plugin.SelectedOwner {
	f.t.Helper()
	process := f.r.api.ProcessManager().Get(owner)
	require.NotNil(f.t, process)
	token, err := process.SelectedOwner()
	require.NoError(f.t, err)
	receipt := source.session.sourceReceiptID()
	lease, err := sourceReceipts.acquire(receipt, token)
	require.NoError(f.t, err)
	require.NoError(f.t, lease.retain())
	f.t.Cleanup(func() { require.NoError(f.t, sourceReceipts.revokeOwner(context.Background(), token)) })
	return token
}

func (f *endedReloadFixture) end(sources ...endedReloadSource) {
	for _, source := range sources {
		source.peer.state.Store(int32(PeerStateStopped))
		source.session.closeSourceReceipt()
	}
}

// purge ends owner's lease on source at once. It does not wait for a write the
// lease has admitted, because the caller can be inside that write.
func (f *endedReloadFixture) purge(source endedReloadSource, owner plugin.SelectedOwner) {
	released, cancel := context.WithCancel(context.Background())
	cancel()
	err := sourceReceipts.releaseOwned(released, source.session.sourceReceiptID(), owner)
	if err != nil && !errors.Is(err, context.Canceled) {
		f.t.Errorf("release the lease: %v", err)
	}
}

func (f *endedReloadFixture) context() context.Context {
	ctx, cancel := context.WithTimeout(f.t.Context(), 30*time.Second)
	f.t.Cleanup(cancel)
	return ctx
}

// sentSince reads the prefixes announced and withdrawn on the wire after offset.
func (f *endedReloadFixture) sentSince(offset int) (announced, withdrawn []string) {
	f.t.Helper()
	for _, body := range updateBodies(f.t, f.conn.written()[offset:]) {
		for _, prefix := range updateBodyAnnouncedPrefixes(f.t, body) {
			announced = append(announced, prefix.String())
		}
		for _, prefix := range updateBodyWithdrawnPrefixes(f.t, body) {
			withdrawn = append(withdrawn, prefix.String())
		}
	}
	return announced, withdrawn
}

// reload runs one pass toward the destination and reads what it sent.
func (f *endedReloadFixture) reload(ctx context.Context) (announced, withdrawn []string, err error) {
	f.t.Helper()
	offset := len(f.conn.written())
	err = f.dst.replayNonSelectedRoutes(ctx, f.session, false)
	require.NoError(f.t, f.r.fwdPool.barrierPeer(f.context(), f.dst.Settings().PeerKey()))
	announced, withdrawn = f.sentSince(offset)
	f.requireInstance(ribevents.ReplayRoutesCommand)
	return announced, withdrawn, err
}

// requireInstance checks that name was asked for, in the destination's instance only.
func (f *endedReloadFixture) requireInstance(name string) {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := 0
	for _, call := range f.calls {
		requested, instance, _ := strings.Cut(call, "@")
		if requested != name {
			continue
		}
		asked++
		require.Equal(f.t, f.instance, instance, "%s ran in another network instance", name)
	}
	require.NotZero(f.t, asked, "%s was never asked for", name)
}

// endedReloadClock runs hook once, at the first reading of the clock while a
// bound reload rebuilds a route: after its source was looked up, before the
// request is staged.
type endedReloadClock struct {
	clock.RealClock
	fired atomic.Bool
	hook  func()
}

func (c *endedReloadClock) Now() time.Time {
	var callers [48]uintptr
	frames := runtime.CallersFrames(callers[:runtime.Callers(1, callers[:])])
	building, bound := false, false
	for {
		frame, more := frames.Next()
		building = building || strings.HasSuffix(frame.Function, ".buildRelayUpdateWithScratch")
		bound = bound || strings.HasSuffix(frame.Function, ".relayRetainedRun")
		if !more {
			break
		}
	}
	if building && bound && c.fired.CompareAndSwap(false, true) {
		c.hook()
	}
	return c.RealClock.Now()
}

// TestPolicyReplayRelaysEndedSourceUnderLease reloads the export policy of a
// destination that a route server or reflector serves, while some sources of
// the stored routes have no session any more.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18 (h) and
// A-15: the pass judges the routes the replaying process retains, leaves out
// those it does not, judges every live route, and runs in the destination's
// network instance.
// PREVENTS: one route of an ended source ending the pass, a retained route kept
// on a neighbor the new policy denies it to, and a pass toward a neighbor in a
// VRF that reads and relays in the default instance.
func TestPolicyReplayRelaysEndedSourceUnderLease(t *testing.T) {
	liveOnly := []string{endedReloadLiveOne, endedReloadLiveTwo}
	all := []string{endedReloadLiveOne, endedReloadKept, endedReloadOther, endedReloadLiveTwo}
	for _, in := range []struct{ name, instance string }{{"default instance", ""}, {"named instance", renewStaleInstance}} {
		run := func(name string, test func(*testing.T)) { t.Run(in.name+"/"+name, test) }

		run("a retained route is judged", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)

			f.deny(endedReloadOther)
			announced, withdrawn, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadKept, endedReloadLiveTwo}, announced)
			require.Empty(t, withdrawn, "the denied route was never sent")

			f.deny()
			announced, withdrawn, err = f.reload(f.context())
			require.NoError(t, err)
			require.Equal(t, []string{endedReloadOther}, announced, "a route never sent before is sent once it is permitted, and nothing else")
			require.Empty(t, withdrawn)

			announced, withdrawn, err = f.reload(f.context())
			require.NoError(t, err)
			require.Empty(t, announced, "an unchanged route writes nothing")
			require.Empty(t, withdrawn)

			f.deny(endedReloadKept)
			announced, withdrawn, err = f.reload(f.context())
			require.NoError(t, err)
			require.Empty(t, announced)
			require.Equal(t, []string{endedReloadKept}, withdrawn, "a route the policy now denies is withdrawn")
		})

		run("a route without a lease is left out", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.serve([]rpc.StoredRoute{f.route(f.live, endedReloadLiveOne), f.route(f.kept, endedReloadKept)},
				[]rpc.StoredRoute{f.route(f.other, endedReloadOther), f.route(f.live, endedReloadLiveTwo)})
			// kept has its receipt released. other still delivers its last events.
			f.end(f.kept)
			f.other.peer.state.Store(int32(PeerStateStopped))
			announced, withdrawn, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, liveOnly, announced)
			require.Empty(t, withdrawn)
		})

		run("a source ends while its live run is relayed", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.whenJudged(endedReloadLiveOne, func() { f.end(f.kept, f.other) })
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadOther, endedReloadLiveTwo}, announced)
		})

		run("the lease ends before the source is looked up", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			owner := f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)
			// Both are in one run, so the second is looked up after the first was judged.
			f.whenJudged(endedReloadKept, func() { f.purge(f.other, owner) })
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadKept, endedReloadLiveTwo}, announced,
				"the route relayed before the refusal is not written twice")
		})

		run("the lease ends before the request is staged", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			owner := f.retain(f.kept, endedReloadFirst)
			f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)
			ticker := &endedReloadClock{hook: func() { f.purge(f.kept, owner) }}
			f.r.clock = ticker
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.True(t, ticker.fired.Load(), "the lease never ended between the lookup and the stage")
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadOther, endedReloadLiveTwo}, announced)
		})

		run("the lease ends before the write", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			owner := f.retain(f.kept, endedReloadFirst)
			f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)
			f.whenJudged(endedReloadKept, func() { f.purge(f.kept, owner) })
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, []string{endedReloadLiveOne, endedReloadOther, endedReloadLiveTwo}, announced)
		})

		run("a purge between two pages", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			owner := f.retain(f.kept, endedReloadFirst)
			f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept), f.route(f.live, endedReloadLiveOne)},
				[]rpc.StoredRoute{f.route(f.kept, endedReloadOther), f.route(f.live, endedReloadLiveTwo)})
			f.end(f.kept)
			f.onPage = func(page int) {
				if page == 1 {
					f.purge(f.kept, owner)
				}
			}
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, []string{endedReloadKept, endedReloadLiveOne, endedReloadLiveTwo}, announced)
		})

		run("the end of the destination session is a failure", func(t *testing.T) {
			for _, loss := range []struct {
				name string
				lose func(*endedReloadFixture)
			}{
				{"torn down", func(f *endedReloadFixture) { f.session.tearingDown.Store(true) }},
				{"replaced", func(f *endedReloadFixture) {
					f.dst.mu.Lock()
					f.dst.session = NewSession(f.dst.settings)
					f.dst.mu.Unlock()
				}},
			} {
				t.Run(loss.name, func(t *testing.T) {
					f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
					f.retain(f.kept, endedReloadFirst)
					f.serve(f.page())
					f.end(f.kept, f.other)
					f.whenJudged(endedReloadKept, func() { loss.lose(f) })
					announced, _, err := f.reload(f.context())
					require.ErrorIs(t, err, errRecoveryDestinationClosed)
					require.NotContains(t, announced, endedReloadLiveTwo, "the walk ends with the session")
				})
			}
		})

		run("the deadline of the pass is a failure", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			f.whenJudged(endedReloadKept, func() { <-ctx.Done() })
			announced, _, err := f.reload(ctx)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.NotContains(t, announced, endedReloadLiveTwo, "the walk ends with the pass")
		})

		run("any other refusal is a failure", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			page := f.page()
			page[1].SourcePolicyEpoch++
			f.serve(page)
			f.end(f.kept, f.other)
			announced, _, err := f.reload(f.context())
			require.ErrorIs(t, err, errAdjOutPolicy)
			require.NotContains(t, announced, endedReloadKept)

			f.serve(f.page())
			_, _, err = f.reload(t.Context())
			require.ErrorIs(t, err, errPolicyReloadNoDeadline, "a retained route needs a pass with a deadline")
		})

		run("the second owner holds the lease", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst, endedReloadSecond)
			require.Equal(t, []plugin.Sender{plugin.SenderOf(endedReloadFirst), plugin.SenderOf(endedReloadSecond)},
				f.dst.policyReplayOwnersInInstance(in.instance))
			f.retain(f.kept, endedReloadSecond)
			f.retain(f.other, endedReloadSecond)
			f.serve(f.page())
			f.end(f.kept, f.other)
			announced, _, err := f.reload(f.context())
			require.NoError(t, err)
			require.ElementsMatch(t, all, announced, "each route leaves once, whichever owner relays it")
		})

		run("a second commit while the pass runs", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			f.retain(f.other, endedReloadFirst)
			f.serve(f.page())
			f.end(f.kept, f.other)
			// The first pass has judged the retained route when the second
			// commit denies it.
			f.whenJudged(endedReloadLiveTwo, func() {
				f.deny(endedReloadKept)
				f.r.enqueueExportReconcile(f.dst)
			})
			startTestExportReconcileWorker(t, f.r)
			f.r.enqueueExportReconcile(f.dst)
			lowEventually(t, func() bool {
				_, withdrawn := f.sentSince(0)
				return len(withdrawn) != 0
			}, "the second pass withdraws the route the second commit denies")
			announced, withdrawn := f.sentSince(0)
			require.ElementsMatch(t, all, announced)
			require.Equal(t, []string{endedReloadKept}, withdrawn)
		})

		run("the FlowSpec walk and the local rows", func(t *testing.T) {
			f := newEndedReloadFixture(t, in.instance, endedReloadFirst)
			f.retain(f.kept, endedReloadFirst)
			rule := func(source endedReloadSource, instance, raw string) ribevents.ValidationRoute {
				return ribevents.ValidationRoute{NetworkInstance: instance, Peer: source.peer.settings.Address,
					PeerOwner: source.peer.sourceOwner, ConnectionID: source.session.connectionID,
					Family: endedReloadFlow, NLRI: string(mustHex(t, raw))}
			}
			elsewhere := "blue"
			attributes := mustHex(t, "4001010040020602010000fdeac010088006000046160000")
			sources := make(map[uint64]endedReloadSource)
			for _, source := range []endedReloadSource{f.live, f.kept, f.other} {
				sources[source.peer.sourceOwner] = source
			}
			// A rule whose source ended without a lease stands before the live one.
			rules := []ribevents.ValidationRoute{rule(f.kept, in.instance, "050118c00002"), rule(f.other, in.instance, "050118c00003"),
				rule(f.live, elsewhere, "050118c00004"), rule(f.live, in.instance, "050118c00005")}
			var mu sync.Mutex
			var gate []string
			ribevents.RegisterFlowSpecLookup(
				func(route ribevents.ValidationRoute, _ uint64) bool {
					mu.Lock()
					defer mu.Unlock()
					gate = append(gate, route.NetworkInstance)
					return route.NetworkInstance == in.instance
				},
				func(ribevents.ValidationRoute) bool { return true },
				func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
					if route.NetworkInstance != in.instance {
						t.Errorf("the walk read rule %x of network instance %q", route.NLRI, route.NetworkInstance)
					}
					source := sources[route.PeerOwner]
					return ribevents.FlowSpecPath{Attributes: attributes, MsgID: 300,
						SourcePolicyEpoch: source.peer.sourcePolicyEpoch.Load(), SourceReceipt: source.session.sourceReceiptID()}, true
				},
				func() []ribevents.ValidationRoute { return rules })
			t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
			f.end(f.kept, f.other)

			offset := len(f.conn.written())
			f.r.reconcilePeerExportPolicy(f.context(), f.dst, f.session)
			require.NoError(t, f.r.fwdPool.barrierPeer(f.context(), f.dst.Settings().PeerKey()))
			var sent []string
			for _, body := range updateBodies(t, f.conn.written()[offset:]) {
				update, err := message.UnpackUpdate(body)
				require.NoError(t, err)
				_, _, reach, found := attribute.AttrFind(update.PathAttributes, attribute.AttrMPReachNLRI)
				require.True(t, found, "the pass announces FlowSpec rules only")
				sent = append(sent, hex.EncodeToString(reach[5:]))
			}
			require.ElementsMatch(t, []string{"050118c00002", "050118c00005"}, sent,
				"the retained rule and the live one behind it")
			mu.Lock()
			asked := append([]string(nil), gate...)
			mu.Unlock()
			require.NotEmpty(t, asked)
			for _, instance := range asked {
				require.Equal(t, in.instance, instance, "the FlowSpec gate was asked in another network instance")
			}
			f.requireInstance(ribevents.ReplayRoutesCommand)
			f.requireInstance(ribevents.ReconcileExportLocalCommand)
		})
	}
}

// TestRelayWaitsForBufferUnderRetainedLease asks for a read buffer on behalf of
// a stored route whose source session has ended. The pool always holds a buffer
// here, so what is checked is who may wait for one, and never a wait itself.
//
// VALIDATES: the wait for a read buffer admits a bound relay of a retained
// source while its lease lasts, and refuses it once the lease ended. It refuses
// an unbound relay of that source.
// PREVENTS: a retained route refused at the buffer wait because its session ended.
func TestRelayWaitsForBufferUnderRetainedLease(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	api, owner := f.target.api, f.target.owner
	lease, err := sourceReceipts.acquire(f.route.SourceReceipt, owner)
	require.NoError(t, err)
	require.NoError(t, lease.retain())
	source, err := api.originalRelayFactsInInstance("", f.source.settings.Address, &f.route, f.sender)
	require.NoError(t, err)
	f.source.state.Store(int32(PeerStateStopped))
	f.session.closeSourceReceipt()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	targets := []*Peer{f.target.peer}
	bound := &boundForwardRequest{ctx: ctx, sender: f.sender, owner: owner}
	require.NoError(t, api.awaitRelayReadBuf(ctx, targets, &source, bound, false))
	require.ErrorIs(t, api.awaitRelayReadBuf(ctx, targets, &source, nil, false), errRelayNoSource, "an unbound relay has no lease")
	require.NoError(t, sourceReceipts.releaseOwned(ctx, f.route.SourceReceipt, owner))
	require.ErrorIs(t, api.awaitRelayReadBuf(ctx, targets, &source, bound, false), errRelayNoSource)
}
