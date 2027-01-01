// Design: docs/architecture/bgp/structural-forwarding.md -- the one time budget of a peer-up replay
// Related: replay_read.go -- the budget and the end of a failed read, under test
// Related: ../rr/replay_budget_test.go -- the same questions to the route reflector
package rs

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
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
	replayRigCut  = uint64(42)
	replayRigGate = "request bgp adj-rib-in eligibility"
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
	ingested uint64 // 0 stands for the cut
	refusal  error
	silent   bool
}

// replayRig is a route server with one source, one client and one FlowSpec rule,
// whose engine and receive store are scripted. It MUST be built and used inside a
// synctest bubble, so that every wait and every deadline is on the fake clock.
type replayRig struct {
	rs       *routeServer
	target   workerKey
	member   rpc.StoredRoute // in the inventory, so no eligibility is asked
	cold     rpc.StoredRoute // not in the inventory, so the store is asked about it
	start    time.Time
	events   []replayRigEvent
	requests [][]string
	pages    []replayRigPage
	sources  []ribevents.ReplaySource
	question func(ctx context.Context) (covered bool, err error)
	eligible func(ctx context.Context) (json.RawMessage, error)
	onRule   func() // runs once, while the engine still has the FlowSpec rule in hand
}

func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	rig := &replayRig{target: rsFixtureKey("192.0.2.9", 19, 109)}
	client, host := net.Pipe()
	bridge := rpc.NewDirectBridge()
	plugin := sdk.NewWithConn("rs-replay-budget", rpc.NewBridgedConn(client, bridge))
	t.Cleanup(func() {
		require.NoError(t, plugin.Close())
		require.NoError(t, host.Close())
	})
	bridge.SetDispatchNative(func(ctx context.Context, method string, value any) (any, bool, error) {
		if method == rpc.MethodDispatchCommand {
			rig.note("ready")
		}
		return rsFixtureNativeOperation(ctx, method, value)
	})
	bridge.SetDispatchCommandArgs(rig.dispatch)
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		what := "page"
		if input.Routes[0].Family != family.IPv4Unicast.String() {
			what = "rule"
		}
		rig.note(what)
		if what == "rule" {
			if during := rig.onRule; during != nil {
				rig.onRule = nil
				during()
			}
		}
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodUpdateRoute {
			return nil, errors.New("unexpected engine RPC " + method)
		}
		rig.note("eor")
		return json.RawMessage(`{"announced":0,"withdrawn":0}`), nil
	})
	bridge.SetReady()

	flow := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	source := rsFixtureKey("192.0.2.1", 11, 101)
	rs := &routeServer{plugin: plugin, receiveGate: replayRigGate, peers: map[workerKey]*PeerState{
		source: {Address: "192.0.2.1", Up: true, RSClient: true, StateSeen: true, adoptionOpen: true},
		rig.target: {Address: "192.0.2.9", Up: true, RSClient: true, StateSeen: true, DestinationSession: 209,
			InitialReplay: replayRigCut + 1, ForwardFrom: replayRigCut, ReplayGen: 1, Families: map[family.Family]bool{flow: true}},
	}}
	rig.rs = rs
	rig.member = rsFixtureRetainedRoute(t, rs, source)
	// The fixture leaves its source down. An ended source admits no lease, and the
	// store is asked neither about its progress nor about its cold routes.
	rs.peers[source].Up = true
	rig.cold = rig.member
	rig.cold.NLRI = []byte{0x18, 0x0a, 0x00, 0x01}
	rig.cold.Attr = []byte{0x40, 0x01, 0x01, 0x00}
	rig.sources = []ribevents.ReplaySource{{Address: source.address, PeerOwner: source.owner, ConnectionID: source.connectionID, MessageID: replayRigCut}}

	rule := ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.1"), PeerOwner: 11, ConnectionID: 101, Family: flow, NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	path := ribevents.FlowSpecPath{MsgID: replayRigCut, SourceReceipt: rig.member.SourceReceipt, SourcePolicyEpoch: rig.member.SourcePolicyEpoch,
		Attributes: []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11, 0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == rule && id == path.MsgID },
		func(route ribevents.ValidationRoute) bool { return route == rule },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) { return path, route == rule },
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{rule} })
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
	rsFixtureCurrentFlowSpec(t, rs, source, path.SourceReceipt, path.SourcePolicyEpoch, path.MsgID, flow, "0501180a0000")
	return rig
}

func (rig *replayRig) note(what string) {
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
		return answer(rig.eligible(ctx))
	}
	if isSourceQuestion(args) {
		covered, err := rig.question(ctx)
		if err != nil {
			return nil, err
		}
		return answer(json.Marshal(ribevents.ReplaySourceProgress{Covered: &covered}))
	}
	rig.requests = append(rig.requests, args)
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
	ingested := page.ingested
	if ingested == 0 {
		ingested = replayRigCut
	}
	last := uint64(0)
	if len(page.routes) > 0 {
		last = uint64(len(rig.requests))
	}
	return answer(json.Marshal(ribevents.ReplayPage{Routes: page.routes, LastIndex: last, More: page.more, IngestedMsgID: &ingested}))
}

// replay runs the whole peer-up replay of the client and returns its failure.
func (rig *replayRig) replay(t *testing.T) error {
	t.Helper()
	rig.start = time.Now()
	client := rig.rs.peers[rig.target]
	if rig.question != nil {
		client.replaySources = rig.sources
	}
	ctx := context.WithValue(t.Context(), replayTargetKey{}, rsFixtureTarget("192.0.2.9", 19, 209))
	done := make(chan struct{})
	client.replayDone = done // handleStateUp shuts this gate before it starts the run
	rig.rs.replayForPeer(ctx, rig.target, 1, replayRigCut, client.InitialReplay, done)
	return rig.failure()
}

// failure reads what the client is owed. A repeat that its timer started writes it at
// the same time.
func (rig *replayRig) failure() error {
	rig.rs.mu.RLock()
	defer rig.rs.mu.RUnlock()
	return rig.rs.peers[rig.target].replayFailure
}

func (rig *replayRig) sent() []string {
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
// that take 50 seconds each reach the client, with a budget of two minutes for
// each, and the End-of-RIB request and the report follow the last one. Every page
// is asked for with the cut, so routes that change meanwhile add none.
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
		require.NoError(t, rig.replay(t))
		require.Equal(t, []string{"page", "page", "page", "page", "page", "page", "rule", "eor", "ready"}, rig.sent())
		require.GreaterOrEqual(t, rig.at(t, "ready"), pages*50*time.Second)
		for _, request := range rig.requests {
			require.Len(t, request, 3)
			require.Equal(t, "42", request[2], "each page is bounded by the cut")
		}
	})
}

// VALIDATES: the wait for the sources and the first page share one budget of two
// minutes, and each later page has one from the page before it. A replay that
// runs out of it sends the FlowSpec rules, asks for no End-of-RIB and does not
// report.
// PREVENTS: a report for a replay that missed stored routes, and an owner that
// still sends them after the replay fence fell.
func TestReplayOutOfTimeDoesNotReport(t *testing.T) {
	complete := []string{"page", "rule", "eor", "ready"}
	for _, test := range []struct {
		name     string
		caughtUp time.Duration
		pages    []time.Duration
		want     []string
		gaveUp   time.Duration
	}{
		{name: "sources at 110 seconds, first page at 119", caughtUp: 110 * time.Second, pages: []time.Duration{119 * time.Second}, want: complete},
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
				failure := rig.replay(t)
				require.Equal(t, test.want, rig.sent())
				if test.gaveUp == 0 {
					require.NoError(t, failure)
					return
				}
				require.ErrorIs(t, failure, context.DeadlineExceeded)
				require.Equal(t, test.gaveUp, rig.at(t, "rule").Round(time.Second), "the replay gives up when its budget runs out")
			})
		})
	}
}

// VALIDATES: every read of the receive store that is refused, cannot be read or is
// not answered fails the replay. The client keeps the pages that were written and
// is sent the FlowSpec rules. The owner asks for no End-of-RIB, does not report,
// and keeps the replay owed.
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
	}{
		{name: "question refused", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.question = func(context.Context) (bool, error) { return false, refused }
		}},
		{name: "question not answered", want: []string{"rule"}, setup: func(rig *replayRig) {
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
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, ingested: replayRigCut - 1}}
			for range 1000 {
				rig.pages = append(rig.pages, replayRigPage{ingested: replayRigCut - 1})
			}
		}},
		{name: "eligibility refused", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(context.Context) (json.RawMessage, error) { return nil, refused }
		}},
		{name: "eligibility not answered", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(ctx context.Context) (json.RawMessage, error) { return nil, never(ctx) }
		}},
		{name: "eligibility pending until the end", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"pending":true}`), nil }
		}},
		{name: "eligibility answer unreadable", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"answers":[]}`), nil }
		}},
		{name: "eligibility command not told", want: []string{"rule"}, setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.rs.receiveGate = ""
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				test.setup(rig)
				require.Error(t, rig.replay(t), "the replay stays owed")
				require.Equal(t, test.want, rig.sent())
			})
		})
	}
}

// VALIDATES: a receive store that is absent at the first call of the replay is no
// failure. The client gets the FlowSpec rules, the End-of-RIB request and the
// report at once, for each refusal the engine writes for a store that is not
// configured or is stopped, at the question about the sources and at the page.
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
					require.NoError(t, rig.replay(t), "an absent store owes no replay")
					require.Equal(t, []string{"rule", "eor", "ready"}, rig.sent())
					require.Zero(t, rig.at(t, "ready"), "nothing is waited for")
				})
			})
		}
	}
}

// VALIDATES: a page of which the route server hands no route to the engine does
// not start the budget again. The first page is written at once, the second is
// rejected route by route at second 60, the third is never answered, and the
// replay gives up at second 120.
// PREVENTS: a budget that outlasts the replay fence, whose timer did not hear of
// the rejected page.
func TestRejectedPageDoesNotStartTheBudgetAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.pages = []replayRigPage{
			{routes: []rpc.StoredRoute{rig.member}, more: true},
			{at: 60 * time.Second, routes: []rpc.StoredRoute{rig.cold}, more: true},
			{silent: true},
		}
		rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"answers":[false]}`), nil }
		require.ErrorIs(t, rig.replay(t), context.DeadlineExceeded)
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
		require.NoError(t, rig.replay(t))
		require.Equal(t, []string{"page", "page", "rule", "eor", "ready"}, rig.sent())
	})
}

// VALIDATES: a route that the client was already sent in this session is no
// progress. A replay that fails at its second page and is repeated sends neither
// the first page nor the FlowSpec rule again, however often it is repeated. When
// the store answers at last, the rest of the table goes out, the rules once more,
// and the replay is reported.
// PREVENTS: a replay fence that never falls, because each repeat of a replay that
// cannot succeed starts its 150 seconds again.
func TestRepeatedReplaySendsNoRouteTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		refused := replayRigPage{refusal: errors.New("the receive store refused")}
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, refused}
		require.ErrorContains(t, rig.replay(t), "the receive store refused")
		require.Equal(t, []string{"page", "rule"}, rig.sent())
		for range 3 {
			rig.pages = []replayRigPage{refused}
			require.ErrorContains(t, repeatOwedReplays(t, rig.rs), "the receive store refused")
		}
		require.Equal(t, []string{"page", "rule"}, rig.sent(), "a repeat that fails again sends nothing again")
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
		require.NoError(t, repeatOwedReplays(t, rig.rs))
		require.Equal(t, []string{"page", "rule", "page", "rule", "eor", "ready"}, rig.sent())
		for _, request := range rig.requests[1:5] {
			require.Equal(t, "1", request[1], "a repeat goes on after the page that was written")
		}
	})
}

// VALIDATES: a repeat that finds no store at its first call reports only when the
// session was sent no stored route. After a written page the rest of the table went
// with the store: the repeat asks for no End-of-RIB, does not report, leaves nothing
// owed and raises an error that names the client. A page whose every route the
// route server left out is no written page.
// PREVENTS: a client with a part of a table that is told it holds the whole one,
// because a repeat does not know what the run before it had sent.
// Method: a first run that fails, then the store's commands released, then
// repeatOwedReplays, and once more to see that nothing is owed.
func TestRepeatWithoutTheStoreReportsOnlyAnUntouchedSession(t *testing.T) {
	refused := errors.New("the receive store refused")
	released := errors.New(`the command "` + ribevents.ReplayRoutesCommand + `" is not available: plugin "bgp-adj-rib-in" serves it and is not running (stopped, failed, or still starting)`)
	for _, test := range []struct {
		name  string
		first func(rig *replayRig) []replayRigPage
		asks  bool // the repeat asks about the sources before it asks for a page
		want  []string
		lost  bool
	}{
		{name: "page written, absent at the page", want: []string{"page", "rule"}, lost: true,
			first: func(rig *replayRig) []replayRigPage {
				return []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {refusal: refused}}
			}},
		{name: "page written, absent at the question", asks: true, want: []string{"page", "rule"}, lost: true,
			first: func(rig *replayRig) []replayRigPage {
				return []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {refusal: refused}}
			}},
		{name: "no page", want: []string{"rule", "rule", "eor", "ready"},
			first: func(*replayRig) []replayRigPage { return []replayRigPage{{refusal: refused}} }},
		{name: "every route of the page left out", want: []string{"rule", "rule", "eor", "ready"},
			first: func(rig *replayRig) []replayRigPage {
				return []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}, more: true}, {refusal: refused}}
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				published, queue := startRSDoctorQueue(t, rig.rs)
				rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"answers":[false]}`), nil }
				rig.pages = test.first(rig)
				require.ErrorIs(t, rig.replay(t), refused)

				client := rig.rs.peers[rig.target]
				if test.asks {
					client.replaySources = rig.sources
					rig.question = func(context.Context) (bool, error) { return false, released }
				}
				rig.pages = []replayRigPage{{refusal: released}}
				require.NoError(t, repeatOwedReplays(t, rig.rs))
				require.Equal(t, test.want, rig.sent())
				require.NoError(t, rig.failure(), "nothing is left that a repeat could send")

				require.NoError(t, repeatOwedReplays(t, rig.rs))
				require.Equal(t, test.want, rig.sent(), "no repeat is owed")

				queue.Flush()
				told := false
				for _, issue := range published.snapshot() {
					if issue.Subject == client.Address {
						told = told || strings.Contains(issue.Message, "nothing is sent again")
					}
				}
				require.Equal(t, test.lost, told, "an error event says that the client keeps a part of the table")
			})
		})
	}
}

// VALIDATES: a client has one replay at a time. A settlement that comes while a
// failed run still sends the FlowSpec rules starts no second run, and the replay
// stays owed. The next settlement repeats it, from after the written page.
// PREVENTS: two runs that send the same pages to one client at once, the second one
// from the start of the table.
// Method: the engine's side of the rule write calls repeatOwedReplays.
func TestRepeatWaitsForTheRunThatStillSends(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}, more: true}, {refusal: errors.New("the receive store refused")}}
		during := 0
		rig.onRule = func() {
			during++
			require.NoError(t, repeatOwedReplays(t, rig.rs))
		}
		require.ErrorContains(t, rig.replay(t), "the receive store refused")
		require.Equal(t, 1, during, "the settlement came while the rule was written")
		require.Equal(t, []string{"page", "rule"}, rig.sent())
		require.Len(t, rig.requests, 2, "no second run asked the store")

		require.NoError(t, repeatOwedReplays(t, rig.rs))
		require.Equal(t, "1", rig.requests[2][1], "the repeat goes on after the written page")
		require.Equal(t, []string{"page", "rule", "rule", "eor", "ready"}, rig.sent())
	})
}

// VALIDATES: each client whose replay could not read the store has an error event
// of its own, also when two fail within one report window. A repeat that fails again
// raises none.
// PREVENTS: a second client that misses stored routes and leaves no event, and a
// store that keeps refusing filling the event list.
func TestEachClientWithAFailedReadHasItsEvent(t *testing.T) {
	rs := newTestRouteServer(t)
	published, queue := startRSDoctorQueue(t, rs)
	rs.dispatchCommandHook = func(string, []string, string) (string, json.RawMessage, error) {
		return statusError, nil, errors.New("the receive store refused")
	}
	clients := map[string]workerKey{
		"192.0.2.8": rsFixtureKey("192.0.2.8", 18, 108),
		"192.0.2.9": rsFixtureKey("192.0.2.9", 19, 109),
	}
	for address, client := range clients {
		rs.peers[client] = &PeerState{Address: address, Up: true, RSClient: true, StateSeen: true, DestinationSession: 200 + client.owner,
			ForwardFrom: replayRigCut, InitialReplay: replayRigCut + 1, ReplayGen: 1, Families: map[family.Family]bool{family.IPv4Unicast: true}}
		ctx := context.WithValue(t.Context(), replayTargetKey{}, rsFixtureTarget(address, client.owner, 200+client.owner))
		rs.replayForPeer(ctx, client, 1, replayRigCut, replayRigCut+1, make(chan struct{}))
	}
	named := func() map[string]int {
		queue.Flush()
		events := map[string]int{}
		for _, issue := range published.snapshot() {
			require.Equal(t, lifecycleDoctorCode, issue.Code)
			require.Equal(t, rpc.ReportError, issue.Severity)
			require.Contains(t, issue.Message, "the receive store refused")
			require.Contains(t, issue.Message, "misses stored routes")
			events[issue.Subject]++
		}
		return events
	}
	want := map[string]int{"192.0.2.8": 1, "192.0.2.9": 1}
	require.Equal(t, want, named())
	require.ErrorContains(t, repeatOwedReplays(t, rs), "the receive store refused")
	require.Equal(t, want, named(), "a repeat that fails again is the same problem")
}
