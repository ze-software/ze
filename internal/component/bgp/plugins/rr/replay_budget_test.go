// Design: docs/architecture/bgp/structural-forwarding.md -- the one time budget of a peer-up replay
// Related: replay_run.go -- the run of one replay, under test
// Related: ../rs/replay_budget_test.go -- the same questions to the route server
package rr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	replayRigPosition = uint64(82)
	replayRigGate     = "request bgp adj-rib-in eligibility"
)

// replayRigEvent is one thing the client was sent, or the report, with the time
// since the client came up.
type replayRigEvent struct {
	what string
	at   time.Duration
}

// replayRigPage scripts one answer of the store. at is the time since the client
// came up at which it answers. silent never answers, so the caller's own limit
// ends the call.
type replayRigPage struct {
	at       time.Duration
	routes   []rpc.StoredRoute
	more     bool
	position uint64 // 0 stands for replayRigPosition
	refusal  error
	silent   bool
}

// replayRig is a reflector with one source, one client and one FlowSpec rule,
// whose engine and receive store are scripted. It MUST be built and used inside a
// synctest bubble, so that every wait and every deadline is on the fake clock.
type replayRig struct {
	rr       *routeReflector
	bridge   *rpc.DirectBridge // a test that sends live UPDATEs sets ForwardCached on it
	source   peerIdentity
	client   peerIdentity
	member   rpc.StoredRoute // in the inventory: 10.0.0.0/24
	cold     rpc.StoredRoute // not in the inventory: 10.0.1.0/24
	start    time.Time
	eventMu  sync.Mutex // guards events: a test reads them while a replay waits
	events   []replayRigEvent
	relayed  []string          // the NLRI of each unicast route the client was sent
	changeMu sync.Mutex        // guards the fields down to slow: the lanes of two clients relay at once
	changed  []uint64          // the owner of each client that was sent a validation change
	changes  []rpc.StoredRoute // the route of each entry of changed
	refusing bool              // the engine refuses each validation change
	refused  []time.Duration   // when it refused one, since start
	slow     map[uint64]time.Duration
	// final answers the End-of-RIB request ("eor") and the report ("ready") when set.
	// A nil answer without an error stands for the usual one.
	final    func(ctx context.Context, step string) (json.RawMessage, error)
	rejected bool                   // the verdict on member is "not eligible"
	issues   []rpc.ReportIssueInput // each one reportStoredReplay raised
	requests [][]string
	pages    []replayRigPage
	store    func(args []string) ribevents.ReplayPage // answers in place of pages when set
	question func(ctx context.Context) (covered bool, err error)
	eligible func(ctx context.Context) (json.RawMessage, error) // the verdict on every route but member
}

func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	flow, err := family.RegisterFamily(family.AFIIPv4, family.SAFIFlowSpec, "ipv4", "flow")
	require.NoError(t, err)
	rig := &replayRig{source: rrOriginalFixture(t, "192.0.2.1", 701, 41), client: rrOriginalFixture(t, "192.0.2.2", 702, 42)}
	pluginEnd, engineEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	rig.bridge = bridge
	plugin := sdk.NewWithConn("rr-replay-budget", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() {
		require.NoError(t, plugin.Close())
		require.NoError(t, engineEnd.Close())
	})
	bridge.SetDispatchCommandArgs(rig.dispatch)
	bridge.SetRelayStoredRoute(func(ctx context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		if input.Routes[0].Family == flow.String() {
			rig.note("rule")
			return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
		}
		if input.Routes[0].ValidationChange {
			// Like the engine, a relay to a slow client ends when its limit does.
			rig.changeMu.Lock()
			wait := rig.slow[input.DestinationOwner]
			rig.changeMu.Unlock()
			if wait > 0 {
				select {
				case <-time.After(wait):
				case <-ctx.Done():
					return rpc.CompletedCachedWrite(input.DeadlineMS, ctx.Err()), nil
				}
			}
			rig.changeMu.Lock()
			defer rig.changeMu.Unlock()
			if rig.refusing {
				rig.refused = append(rig.refused, time.Since(rig.start))
				return rpc.CompletedCachedWrite(input.DeadlineMS, errors.New("the engine refused the change")), nil
			}
			rig.changes = append(rig.changes, input.Routes[0])
			rig.changed = append(rig.changed, input.DestinationOwner)
			return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
		}
		rig.note("page")
		for i := range input.Routes {
			rig.relayed = append(rig.relayed, hex.EncodeToString(input.Routes[i].NLRI))
		}
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method == rpc.MethodReportIssue {
			var issue rpc.ReportIssueInput
			if err := json.Unmarshal(params, &issue); err != nil {
				return nil, err
			}
			rig.issues = append(rig.issues, issue)
		}
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method == rpc.MethodUpdateRoute {
			rig.note("eor")
			if rig.final != nil {
				if answer, err := rig.final(ctx, "eor"); answer != nil || err != nil {
					return answer, err
				}
			}
			return json.RawMessage(`{"result":{"announced":0,"withdrawn":0}}`), nil
		}
		if method == rpc.MethodReleaseCached {
			return json.RawMessage(`{}`), nil
		}
		if method != rpc.MethodDispatchCommand {
			return nil, errors.New("unexpected engine RPC " + method)
		}
		var input rpc.DispatchCommandInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		rig.note("ready")
		if rig.final != nil {
			if answer, err := rig.final(ctx, "ready"); answer != nil || err != nil {
				return answer, err
			}
		}
		return json.Marshal(rpc.DispatchCommandOutput{Status: statusDone, DestinationOwner: input.DestinationOwner, DestinationSession: input.DestinationSession, DeadlineMS: input.DeadlineMS})
	})
	bridge.SetReady()

	rule := ribevents.ValidationRoute{Peer: rig.source.address, PeerOwner: 701, ConnectionID: 41, Family: flow, NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	path := ribevents.FlowSpecPath{MsgID: 42, SourceReceipt: 70, SourcePolicyEpoch: 5,
		Attributes: []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11, 0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == rule && id == path.MsgID },
		func(route ribevents.ValidationRoute) bool { return route == rule },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) { return path, route == rule },
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{rule} },
		func(route ribevents.ValidationRoute, _ uint64) (bool, error) { return route == rule, nil })
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })

	rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rig.rr = rr
	rrFixtureStart(t, rr, rig.source, 70, 7, 141)
	rrFixtureStart(t, rr, rig.client, 0, 7, 142)
	client := rr.peers[rig.client]
	client.ReplayGen = 1
	client.awaitingSessionReady = true // as a peer-up that owes a report leaves it
	client.Families = map[family.Family]bool{flow: true}
	rig.member = rig.row(t, rig.source, 0, 80)
	rig.cold = rig.member
	rig.cold.NLRI = []byte{0x18, 0x0a, 0x00, 0x01}
	rig.cold.MsgID = 81
	return rig
}

// row returns the route 10.0.<octet>.0/24 of source as the store holds it, and
// puts it in the reflector's own inventory.
func (rig *replayRig) row(t *testing.T, source peerIdentity, octet int, msgID uint64) rpc.StoredRoute {
	t.Helper()
	route := rpc.StoredRoute{SourcePeer: source.address.String(), SourceOwner: source.owner, SourceConnectionID: source.connection,
		SourceReceipt: rig.rr.peers[source].SourceReceipt, SourcePolicyEpoch: 5, MsgID: msgID, Family: "ipv4/unicast",
		NLRI: []byte{0x18, 0x0a, 0x00, byte(octet)}, NLRIFraming: rpc.NLRIFramingPrefixOnly, InitialUpdate: true}
	rrFixtureInventory(t, rig.rr, source, route)
	return route
}

func (rig *replayRig) note(what string) {
	rig.eventMu.Lock()
	defer rig.eventMu.Unlock()
	rig.events = append(rig.events, replayRigEvent{what: what, at: time.Since(rig.start)})
}

// dispatch is the engine's side of a store command. Like the engine, it ends a
// call when the caller's limit does.
func (rig *replayRig) dispatch(ctx context.Context, command string, args []string, _ string) (*rpc.DispatchCommandOutput, error) {
	answer := func(data json.RawMessage, err error) (*rpc.DispatchCommandOutput, error) {
		if err != nil {
			return nil, err
		}
		return &rpc.DispatchCommandOutput{Status: statusDone, Data: data}, nil
	}
	if command == replayRigGate {
		var request ribevents.EligibilityRequest
		if err := json.Unmarshal([]byte(args[0]), &request); err != nil {
			return nil, err
		}
		if request.Queries[0].Route.Prefix == netip.MustParsePrefix("10.0.0.0/24") {
			if rig.rejected {
				return answer(json.RawMessage(`{"answers":[false]}`), nil)
			}
			return answer(json.RawMessage(`{"answers":[true]}`), nil)
		}
		return answer(rig.eligible(ctx))
	}
	if command == ribevents.ReplayPathCommand {
		return answer(json.Marshal(ribevents.ReplayPage{Routes: []rpc.StoredRoute{rig.member}}))
	}
	if slices.Contains(args, ribevents.ReplaySourceProgressArgument) {
		covered, err := rig.question(ctx)
		if err != nil {
			return nil, err
		}
		return answer(json.Marshal(ribevents.ReplaySourceProgress{Covered: &covered}))
	}
	rig.requests = append(rig.requests, args)
	if rig.store != nil {
		return answer(json.Marshal(rig.store(args)))
	}
	page := replayRigPage{}
	if len(rig.pages) > 0 {
		page, rig.pages = rig.pages[0], rig.pages[1:]
	}
	if page.silent {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if wait := page.at - time.Since(rig.start); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if page.refusal != nil {
		return nil, page.refusal
	}
	position := page.position
	if position == 0 {
		position = replayRigPosition
	}
	last := uint64(0)
	if len(page.routes) > 0 {
		last = uint64(len(rig.requests))
	}
	return answer(json.Marshal(ribevents.ReplayPage{Routes: page.routes, LastIndex: last, More: page.more, IngestedMsgID: &position}))
}

func (rig *replayRig) target() peerTarget {
	return peerTarget{identity: rig.client, session: 142, generation: 1}
}

// replay runs the whole peer-up replay of the client.
func (rig *replayRig) replay(t *testing.T) {
	t.Helper()
	rig.start = time.Now()
	if rig.question != nil {
		rig.rr.peers[rig.source].processedMsgID = 80
	}
	rig.rr.captureReplaySources(rig.target())
	rig.rr.replayForPeer(t.Context(), rig.target(), 17, make(chan struct{}))
}

// settle runs one settlement that has a second for all its work.
func (rig *replayRig) settle(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return rig.rr.settleEvents(ctx)
}

// repeat runs the owed repeat to its end: a settlement starts it.
func (rig *replayRig) repeat(t *testing.T) {
	t.Helper()
	require.NoError(t, rig.settle(t))
	require.NoError(t, rig.rr.settleReplays(t.Context()))
}

func (rig *replayRig) sent() []string {
	rig.eventMu.Lock()
	defer rig.eventMu.Unlock()
	sent := make([]string, 0, len(rig.events))
	for _, event := range rig.events {
		sent = append(sent, event.what)
	}
	return sent
}

func (rig *replayRig) at(t *testing.T, what string) time.Duration {
	t.Helper()
	for _, event := range rig.events {
		if event.what == what {
			return event.at
		}
	}
	require.Failf(t, "the client was not sent it", "%s is not in %v", what, rig.events)
	return 0
}

// caughtUpAfter answers the question about the sources: behind until after has
// passed, covered from then on.
func (rig *replayRig) caughtUpAfter(after time.Duration) func(context.Context) (bool, error) {
	return func(context.Context) (bool, error) { return time.Since(rig.start) >= after, nil }
}

// VALIDATES: a replay that makes progress has no limit on its length. Six pages
// that take 50 seconds each reach the client, and the End-of-RIB request and the
// report follow the last one.
// PREVENTS: a replay that is ended two minutes after the client came up and then
// reported as complete.
func TestSlowReplayIsNotCutShort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		const pages = 6
		for i := range pages {
			rig.pages = append(rig.pages, replayRigPage{at: time.Duration(i+1) * 50 * time.Second,
				routes: []rpc.StoredRoute{rig.member}, more: i < pages-1})
		}
		rig.replay(t)
		require.Equal(t, []string{"page", "page", "page", "page", "page", "page", "rule", "eor", "ready"}, rig.sent())
		require.GreaterOrEqual(t, rig.at(t, "ready"), pages*50*time.Second)
		require.Nil(t, rig.rr.peers[rig.client].replayDebt)
	})
}

// VALIDATES: the wait for the sources and the first page share one budget of two
// minutes, and each later page has one from the page before it. A replay that
// runs out of it sends the FlowSpec rules, asks for no End-of-RIB and does not
// report.
// PREVENTS: a report for a replay that missed stored routes, and an owner that
// still sends them after the replay fence fell.
func TestReplayOutOfTimeDoesNotReport(t *testing.T) {
	for _, test := range []struct {
		name     string
		caughtUp time.Duration
		pages    []time.Duration
		want     []string
		gaveUp   time.Duration
	}{
		{name: "sources at 110 seconds, first page at 119", caughtUp: 110 * time.Second, pages: []time.Duration{119 * time.Second},
			want: []string{"page", "rule", "eor", "ready"}},
		{name: "sources at 110 seconds, first page at 121", caughtUp: 110 * time.Second, pages: []time.Duration{121 * time.Second},
			want: []string{"rule"}, gaveUp: 120 * time.Second},
		{name: "sources never", caughtUp: time.Hour, want: []string{"rule"}, gaveUp: 120 * time.Second},
		{name: "second page 119 seconds after the first", pages: []time.Duration{10 * time.Second, 129 * time.Second},
			want: []string{"page", "page", "rule", "eor", "ready"}},
		{name: "second page 121 seconds after the first", pages: []time.Duration{10 * time.Second, 131 * time.Second},
			want: []string{"page", "rule"}, gaveUp: 130 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				rig.question = rig.caughtUpAfter(test.caughtUp)
				for i, at := range test.pages {
					rig.pages = append(rig.pages, replayRigPage{at: at, routes: []rpc.StoredRoute{rig.member}, more: i < len(test.pages)-1})
				}
				rig.replay(t)
				require.Equal(t, test.want, rig.sent())
				if test.gaveUp != 0 {
					require.Equal(t, test.gaveUp, rig.at(t, "rule").Round(time.Second), "the replay gives up when its budget runs out")
				}
			})
		})
	}
}

// VALIDATES: every read of the receive store that is refused, cannot be read or is
// not answered fails the replay. The client keeps the pages that were written and
// is sent the FlowSpec rules. The owner asks for no End-of-RIB and does not
// report. It owes a repeat after a failed question or eligibility read, and none
// after a page it could not read or an eligibility command it was not told of.
// PREVENTS: a client told that it holds the whole table after a read of it failed.
func TestFailedReadDoesNotReport(t *testing.T) {
	refused := errors.New("the receive store refused")
	stopped := errors.New(`the command "` + ribevents.ReplayRoutesCommand + `" was not run: plugin "bgp-adj-rib-in" serves it and is not running`)
	released := errors.New(`the command "` + ribevents.ReplayRoutesCommand + `" is not available: plugin "bgp-adj-rib-in" serves it and is not running (stopped, failed, or still starting)`)
	never := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	for _, test := range []struct {
		name  string
		setup func(rig *replayRig)
		want  []string
		owed  bool
	}{
		{name: "question refused", want: []string{"rule"}, owed: true, setup: func(rig *replayRig) {
			rig.question = func(context.Context) (bool, error) { return false, refused }
		}},
		{name: "question not answered", want: []string{"rule"}, owed: true, setup: func(rig *replayRig) {
			rig.question = func(ctx context.Context) (bool, error) { return false, never(ctx) }
		}},
		{name: "store process stopped, commands still registered", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{refusal: stopped}}
		}},
		{name: "second page refused", want: []string{"page", "rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {refusal: refused}}
		}},
		{name: "second page not answered", want: []string{"page", "rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {silent: true}}
		}},
		{name: "store gone after the first page", want: []string{"page", "rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {refusal: released}}
		}},
		{name: "store gone after the question", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.question = rig.caughtUpAfter(0)
			rig.pages = []replayRigPage{{refusal: released}}
		}},
		{name: "store never reaches the cut", want: []string{"page", "rule"}, setup: func(rig *replayRig) {
			rig.rr.lastProcessedMsgID = replayRigPosition + 1
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
		}},
		{name: "eligibility refused", want: []string{"rule"}, owed: true, setup: func(rig *replayRig) {
			rig.rr.receiveGate = replayRigGate
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(context.Context) (json.RawMessage, error) { return nil, refused }
		}},
		{name: "eligibility not answered", want: []string{"rule"}, owed: true, setup: func(rig *replayRig) {
			rig.rr.receiveGate = replayRigGate
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(ctx context.Context) (json.RawMessage, error) { return nil, never(ctx) }
		}},
		{name: "eligibility pending until the end", want: []string{"rule"}, owed: true, setup: func(rig *replayRig) {
			rig.rr.receiveGate = replayRigGate
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"pending":true}`), nil }
		}},
		{name: "eligibility command not told, later pages still go out", want: []string{"page", "rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}, more: true}, {routes: []rpc.StoredRoute{rig.member}}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				test.setup(rig)
				rig.replay(t)
				require.Equal(t, test.want, rig.sent())
				client := rig.rr.peers[rig.client]
				require.Equal(t, test.owed, client.replayDebt != nil, "a repeat is owed")
				rows, err := rig.rr.replayDoctorCheck(replayDoctorName)
				require.NoError(t, err)
				require.NotEmpty(t, rows, "the failure is readable with ze show doctor")
			})
		})
	}
}

// VALIDATES: a receive store that is absent at the first call of the replay is no
// failure. The client gets the FlowSpec rules, the End-of-RIB request and the
// report at once, for each refusal the engine writes for a store that is not
// configured or is stopped, at the question about the sources and, with no live
// source, at the first page.
// PREVENTS: a client without a store that waits for the limit of the replay fence.
func TestAbsentStoreStillReports(t *testing.T) {
	const unserved = `the command "` + ribevents.ReplayRoutesCommand + `" is not available: `
	for _, refusal := range []struct{ name, text string }{
		{name: "no such plugin", text: unserved + "no running plugin serves it"},
		{name: "not configured", text: unserved + `plugin "bgp-adj-rib-in" serves it, and no bus endpoint of the configuration runs that plugin`},
		{name: "stopped", text: unserved + `plugin "bgp-adj-rib-in" serves it and is not running (stopped, failed, or still starting)`},
	} {
		for _, first := range []string{"question", "page"} {
			t.Run(refusal.name+"/"+first, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					rig := newReplayRig(t)
					if first == "question" {
						rig.question = func(context.Context) (bool, error) { return false, errors.New(refusal.text) }
					}
					rig.pages = []replayRigPage{{refusal: errors.New(refusal.text)}}
					rig.replay(t)
					require.Equal(t, []string{"rule", "eor", "ready"}, rig.sent())
					require.Zero(t, rig.at(t, "ready"), "nothing is waited for")
					client := rig.rr.peers[rig.client]
					require.Nil(t, client.replayDebt, "an absent store owes no replay")
					require.ErrorIs(t, client.optionalReplayErr, ribevents.ErrReplayStoreAbsent)
				})
			})
		}
	}
}

// VALIDATES: a page of which the reflector hands no route to the engine does not
// start the budget again. The first page is written at once, the second is
// rejected route by route at second 60, the third is never answered, and the
// replay gives up at second 120.
// PREVENTS: a budget that outlasts the replay fence, whose timer did not hear of
// the rejected page.
func TestRejectedPageDoesNotStartTheBudgetAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.rr.receiveGate = replayRigGate
		rig.pages = []replayRigPage{
			{routes: []rpc.StoredRoute{rig.member}, more: true},
			{at: 60 * time.Second, routes: []rpc.StoredRoute{rig.cold}, more: true},
			{silent: true},
		}
		rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"answers":[false]}`), nil }
		rig.replay(t)
		require.Equal(t, []string{"page", "rule"}, rig.sent())
		require.Equal(t, 120*time.Second, rig.at(t, "rule").Round(time.Second))
	})
}

// VALIDATES: a page that a receive store inside the daemon needs 40 seconds for
// reaches the client, and the replay is reported. A store in another process
// answers nothing else while it builds a page, so the engine can stop it for an
// event it did not take. That case is "store gone after the first page" above.
// PREVENTS: a slow page counted as a failed one.
func TestFortySecondPageOfAStoreInsideTheDaemonArrives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.pages = []replayRigPage{
			{routes: []rpc.StoredRoute{rig.member}, more: true},
			{at: 40 * time.Second, routes: []rpc.StoredRoute{rig.member}},
		}
		rig.replay(t)
		require.Equal(t, []string{"page", "page", "rule", "eor", "ready"}, rig.sent())
	})
}

// replayRigStore is a receive store that answers one route for each page, in the
// order it took them in, and honors the cut of a request.
type replayRigStore struct {
	rows     []rpc.StoredRoute
	position *uint64
	read     func() // runs before each page is built
}

func (s *replayRigStore) page(args []string) ribevents.ReplayPage {
	s.read()
	cursor, err := strconv.Atoi(args[1])
	if err != nil {
		panic("BUG: the reflector sent an unreadable cursor " + args[1])
	}
	covered := func(rpc.StoredRoute) bool { return true }
	if len(args) > 2 {
		cut, err := strconv.ParseUint(args[2], 10, 64)
		if err != nil {
			panic("BUG: the reflector sent an unreadable cut " + args[2])
		}
		covered = func(row rpc.StoredRoute) bool { return row.MsgID <= cut }
	}
	page := ribevents.ReplayPage{IngestedMsgID: s.position}
	for i := cursor; i < len(s.rows); i++ {
		if !covered(s.rows[i]) {
			continue
		}
		if page.Routes != nil {
			page.More = true
			break
		}
		page.Routes = []rpc.StoredRoute{s.rows[i]}
		page.LastIndex = uint64(i + 1)
	}
	return page
}

// VALIDATES: the replay ends at its cut. The cut is the higher of the position the
// store had reached at the first page and the last UPDATE the reflector had
// processed when the client came up, and the reflector reads on until the store
// reached it. So routes that change without a pause add nothing to the replay. The
// route of a source that ended while the store was behind is sent, and so is an
// UPDATE that reached the store late with a lower number. A store that reports no
// position gets no cut.
// PREVENTS: a replay with no certain end, and a retained route on neither path.
func TestReflectorReplayEndsAtItsCut(t *testing.T) {
	position := func(value uint64) *uint64 { return &value }

	t.Run("routes keep changing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			store := &replayRigStore{position: position(82)}
			for i := range 3 {
				store.rows = append(store.rows, rig.row(t, rig.source, i, uint64(80+i)))
			}
			store.read = func() {
				next := len(store.rows)
				store.rows = append(store.rows, rig.row(t, rig.source, next, uint64(80+next)))
				if next > 3 { // the first page still answers from position 82
					store.position = position(uint64(80 + next))
				}
			}
			rig.store = store.page
			rig.replay(t)
			require.Equal(t, []string{"180a0000", "180a0001", "180a0002"}, rig.relayed, "routes from before the reflector ran, and none after the cut")
			require.Equal(t, "ready", rig.sent()[len(rig.sent())-1])
			require.Len(t, rig.requests[0], 2, "the first page says the position")
			for _, request := range rig.requests[1:] {
				require.Len(t, request, 3)
				require.Equal(t, "82", request[2])
			}
		})
	})

	t.Run("a source ended while the store is behind", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			ended := rrOriginalFixture(t, "192.0.2.3", 703, 43)
			rrFixtureStart(t, rig.rr, ended, 73, 7, 143)
			retained := rig.row(t, ended, 9, 90)
			late := rig.row(t, rig.source, 8, 81)
			rig.rr.peers[ended].processedMsgID = 90
			rig.rr.lastProcessedMsgID = 90
			rig.rr.peers[ended].Up = false
			rig.rr.peers[ended].DownSeen = true
			store := &replayRigStore{rows: []rpc.StoredRoute{rig.member}, position: position(82)}
			store.read = func() {
				if time.Since(rig.start) < time.Second {
					return
				}
				if len(store.rows) == 1 {
					store.rows = append(store.rows, late, retained)
					store.position = position(90)
				}
			}
			rig.store = store.page
			rig.replay(t)
			require.Equal(t, []string{"180a0000", "180a0008", "180a0009"}, rig.relayed)
			require.Equal(t, "ready", rig.sent()[len(rig.sent())-1])
			require.GreaterOrEqual(t, rig.at(t, "ready"), time.Second, "the reflector waited for the store")
		})
	})

	t.Run("a store without a position", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			rig.rr.lastProcessedMsgID = 90
			store := &replayRigStore{read: func() {}, rows: []rpc.StoredRoute{rig.member, rig.row(t, rig.source, 1, 95)}}
			rig.store = store.page
			rig.replay(t)
			require.Equal(t, []string{"180a0000", "180a0001"}, rig.relayed)
			require.Equal(t, "ready", rig.sent()[len(rig.sent())-1])
			for _, request := range rig.requests {
				require.Len(t, request, 2, "there is no cut to send")
			}
		})
	})
}

// VALIDATES: the last UPDATE that the reflector processed is captured when the
// client comes up, also when its source ended since.
// PREVENTS: a cut that leaves out the last UPDATE of an ended source.
func TestClientTakesTheLastProcessedUpdateAsItsFloor(t *testing.T) {
	rig := newReplayRig(t)
	ended := rrOriginalFixture(t, "192.0.2.3", 703, 43)
	rrFixtureStart(t, rig.rr, ended, 73, 7, 143)
	// Nobody may be sent the UPDATE, so its forward has nothing to do.
	rig.rr.peers[rig.source].UpdateSendDenied = true
	rig.rr.peers[rig.client].UpdateSendDenied = true
	t.Log("reflected:", rig.rr.reflectText("192.0.2.3", 703, 43, 73, 90, 5, ""))
	rig.rr.peers[ended].Up = false
	rig.rr.captureReplaySources(rig.target())
	require.Equal(t, uint64(90), rig.rr.peers[rig.client].replayFloor)
	require.Empty(t, rig.rr.peers[rig.client].replaySources, "an ended source is not waited for")
}

// VALIDATES: a route that the client was already sent in this session is no
// progress. A replay that fails at its second page and is repeated sends neither
// the first page nor the FlowSpec rule again, however often it is repeated. When
// the store answers at last, the rest of the table goes out and the replay is
// reported.
// PREVENTS: a replay fence that never falls, because each repeat of a replay that
// cannot succeed starts its 150 seconds again.
func TestRepeatedReplaySendsNoRouteTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.rr.receiveGate = replayRigGate
		allowed := false
		rig.eligible = func(context.Context) (json.RawMessage, error) {
			if allowed {
				return json.RawMessage(`{"answers":[true]}`), nil
			}
			return nil, errors.New("the receive store refused")
		}
		position := replayRigPosition
		store := &replayRigStore{read: func() {}, position: &position, rows: []rpc.StoredRoute{rig.member, rig.cold}}
		rig.store = store.page
		rig.replay(t)
		require.Equal(t, []string{"page", "rule"}, rig.sent())
		for range 3 {
			rig.repeat(t)
			debt := rig.rr.peers[rig.client].replayDebt
			require.NotNil(t, debt)
			require.ErrorContains(t, debt.cause, "the receive store refused")
		}
		require.Equal(t, []string{"page", "rule"}, rig.sent(), "a repeat that fails again sends nothing again")
		allowed = true
		rig.repeat(t)
		require.Equal(t, []string{"page", "rule", "page", "eor", "ready"}, rig.sent())
		require.Equal(t, []string{"180a0000", "180a0001"}, rig.relayed)
		require.Nil(t, rig.rr.peers[rig.client].replayDebt)
	})
}

// VALIDATES: the reflector answers the offer of a current route "unresolved"
// while a replay toward that client runs, and offers the route after the replay
// failed, although it never reported.
// PREVENTS: a failed replay that refuses every held-route renewal for the rest of
// the session.
func TestFailedReplayStillAnswersOffers(t *testing.T) {
	rr, _, destID, route := newRRTestOfferFixture(t)
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	plugin := sdk.NewWithConn("rr-failed-replay-offer", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() {
		require.NoError(t, plugin.Close())
		require.NoError(t, engineEnd.Close())
	})
	rrFixtureLease(bridge)
	bridge.SetReady()
	rr.plugin = plugin
	rr.peers[destID].awaitingSessionReady = true
	offer := func() rpc.CurrentExportOfferStatus {
		out, err := rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, []byte{24, 198, 51, 100}))
		require.NoError(t, err)
		return out.Status
	}
	during := rpc.CurrentExportOfferStatus(0)
	rr.dispatchCommandHook = func(_ context.Context, command string, _ []string) (string, json.RawMessage, error) {
		if command == ribevents.ReplayPathCommand {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		during = offer()
		return "", nil, errors.New("the receive store refused the page")
	}
	rr.replayForPeer(t.Context(), peerTarget{identity: destID, session: 502, generation: 1}, 17, make(chan struct{}))
	require.Equal(t, rpc.CurrentExportOfferUnresolved, during, "the replay still runs")
	require.False(t, rr.peers[destID].awaitingSessionReady, "a run that ended leaves no lane for the live changes, although it was not reported")
	require.Equal(t, rpc.CurrentExportOfferOffered, offer())
}
