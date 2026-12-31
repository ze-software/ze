// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- when the stale routes of each network instance go
// Related: fibvpp.go -- run, runSweepOnly, runBatchLoop, settleRoutes
// Related: ../../../component/sysrib/stalesweep/schedule.go -- Schedule, which times the sweeps
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibvpp

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/mpls"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/component/sysrib/stalesweep"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
)

const (
	sweepKept     = "198.51.100.0/24"
	sweepGone     = "203.0.113.0/24"
	sweepInstance = "blue"
	// sweepBound is the wait for neighbors that BGP tells the FIB writers of.
	sweepBound = 120 * time.Second
)

// sweepRun is one writer that runs over a VPP which kept sweepKept, sweepGone
// and the label 100 of a previous run. It lives in a synctest bubble, so its
// time moves only in pass.
type sweepRun struct {
	t   *testing.T
	ch  *testChannel
	bus *syncBus
	f   *fibVPP
	// from is where the requests of the running writer start in ch.
	from int

	mu    sync.Mutex
	asked []uint64
}

// eachLoop runs body in a synctest bubble once for each loop of the writer.
func eachLoop(t *testing.T, body func(t *testing.T, batched bool)) {
	t.Helper()
	for name, batched := range map[string]bool{"batched": true, "unbatched": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { body(t, batched) })
		})
	}
}

// startSweepRun runs a writer to the point where it waits. marks is nil for a
// writer that reads VPP, else what the retired writer hands to an adopting one.
// noted is the wait BGP recorded for an instance before the writer started.
func startSweepRun(t *testing.T, batched bool, marks *adoptedMarks, noted map[string]time.Duration) *sweepRun {
	t.Helper()
	instances, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: sweepInstance, TableID: testInstanceOne},
	})
	require.NoError(t, err)
	previousInstances := networkinstance.GetRegistry()
	networkinstance.SetRegistry(instances)
	previousBus := eventBusPtr.Load()
	r := &sweepRun{t: t, bus: &syncBus{}}
	setFibVPPEventBus(r.bus)
	clearNotes := func() {
		ribevents.ClearSelectionDeferred()
		ribevents.ClearSelectionDeferredInInstance(sweepInstance)
	}
	clearNotes()
	for instance, wait := range noted {
		ribevents.NoteSelectionDeferredInInstance(instance, wait)
	}
	sysribevents.ReplayRequest.Subscribe(r.bus, func(request *replay.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked = append(r.asked, request.ReplayID)
	})

	r.ch = &testChannel{
		fibSourceAddID: testRouteSourceID,
		ipTables:       []ip.IPTable{{TableID: 0}, {TableID: testInstanceOne}},
		mplsDump:       bothPositions(100),
		ipDump: []ip.IPRouteV2{
			vppRoute(0, sweepKept, testRouteSourceID),
			vppRoute(0, sweepGone, testRouteSourceID),
			vppRoute(testInstanceOne, sweepGone, testRouteSourceID),
		},
	}
	r.f, err = openFibVPPWriterOnWithMarks(newWriterChannel(r.ch, stillConnected), 0, nil, nil, nil, marks)
	require.NoError(t, err)
	if batched {
		// The interval is longer than the sweep delay, so a queued route is in
		// VPP before a sweep only when the sweep drains the queue first.
		r.f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 256, intervalMs: maxBatchIntervalMs}))
	}
	r.from = len(r.ch.requests)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		synctest.Wait()
		clearNotes()
		networkinstance.SetRegistry(previousInstances)
		eventBusPtr.Store(previousBus)
	})
	go r.f.run(ctx, false)
	synctest.Wait()
	require.Equal(t, []uint64{r.f.sysribReplayToken}, r.requests(), "the writer asks for a replay as it starts")
	return r
}

// pass moves the fake clock, and returns once the writer waits again.
func (r *sweepRun) pass(d time.Duration) {
	r.t.Helper()
	// The clock alone wakes the writer, so the lock it records its requests under
	// orders what the test read before it.
	r.f.mu.Lock()
	_ = r.f.replayOver // only the order matters
	r.f.mu.Unlock()
	time.Sleep(d)
	synctest.Wait()
}

// requests lists the token of each replay request, in order.
func (r *sweepRun) requests() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// lastRequest answers the token of the newest replay request.
func (r *sweepRun) lastRequest() uint64 {
	r.t.Helper()
	asked := r.requests()
	require.NotEmpty(r.t, asked)
	return asked[len(asked)-1]
}

func (r *sweepRun) answer(token uint64) {
	r.t.Helper()
	_, err := sysribevents.ReplayComplete.Emit(r.bus, &replay.Request{ReplayID: token})
	require.NoError(r.t, err)
	synctest.Wait()
}

func (r *sweepRun) deferSelection(instance string) {
	r.t.Helper()
	_, err := ribevents.SelectionDeferred.Emit(r.bus,
		&ribevents.SelectionDeferredEvent{NetworkInstance: instance, MaxDelay: sweepBound})
	require.NoError(r.t, err)
	synctest.Wait()
}

func (r *sweepRun) completeSelection(instance string) {
	r.t.Helper()
	ribevents.ClearSelectionDeferredInInstance(instance)
	_, err := ribevents.SelectionComplete.Emit(r.bus, &ribevents.SelectionCompleteEvent{NetworkInstance: instance})
	require.NoError(r.t, err)
	synctest.Wait()
}

// refresh passes sweepKept of the main table on, as the system RIB does.
func (r *sweepRun) refresh() {
	r.t.Helper()
	r.f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, sweepKept)))
	synctest.Wait()
}

// routeChanges counts the requests that add, replace or remove an IP route.
func (r *sweepRun) routeChanges() int {
	changes := 0
	for _, message := range r.ch.requests[r.from:] {
		if _, ok := message.(*ip.IPRouteAddDelV2); ok {
			changes++
		}
	}
	return changes
}

// requireRemoved fails unless the writer removed exactly these routes so far,
// each once.
func (r *sweepRun) requireRemoved(when string, want ...ipRouteKey) {
	r.t.Helper()
	require.ElementsMatch(r.t, want, routeDeletesMatching(r.ch, r.from), when)
}

var (
	sweepKeptMain = staleKey(0, sweepKept)
	sweepGoneMain = staleKey(0, sweepGone)
	sweepGoneBlue = staleKey(testInstanceOne, sweepGone)
)

// VALIDATES: a restart of Ze costs no traffic for a BGP route that is learned again
// late, when VPP kept forwarding by it.
// Method: note BGP's wait, let the 30 seconds of the sweep delay pass, complete
// the selection, refresh one of two routes, then answer the replay request. The
// refreshed route is still in the queue of the batched loop at the answer.
//
// PREVENTS: the timer that removed every route VPP kept 30 seconds after the
// start, while BGP still waited for its neighbors.
// RFC requirement: RFC4724-4.1-1 positive -- the IP routes a previous run of Ze left in VPP are not removed while BGP defers its route selection, past the 30 seconds of the sweep delay.
// RFC requirement: RFC4724-4.1-3 positive -- while BGP defers its route selection, fib-vpp sends VPP no request that adds, changes or removes an IP route, so VPP forwards by a stale route as it did before the restart.
// RFC requirement: RFC4724-4.1-6 positive -- a stale route in VPP that no protocol refreshed is removed once the system RIB answers the replay fib-vpp asked for after route selection completed.
// RFC requirement: RFC4724-4.1-6 negative -- a stale route in VPP that is refreshed after route selection completed, and before that answer, is not removed.
func TestVPPStaleRouteOutlivesTheSelectionDeferral(t *testing.T) {
	eachLoop(t, func(t *testing.T, batched bool) {
		r := startSweepRun(t, batched, nil, map[string]time.Duration{"": sweepBound, sweepInstance: sweepBound})
		r.answer(r.lastRequest())
		r.pass(labelSweepDelay + time.Second)
		require.Zero(t, r.routeChanges(), "BGP defers its selection, and VPP is told of an IP route")

		r.completeSelection("")
		r.requireRemoved("the selected routes were not passed on yet")
		require.Len(t, r.requests(), 2, "the end of the selection asks for one replay")
		require.NotEqual(t, r.f.sysribReplayToken, r.lastRequest(), "an answer to the first request must not count")

		r.refresh()
		r.requireRemoved("the system RIB did not answer yet")
		r.answer(r.lastRequest())
		r.requireRemoved("the system RIB answered", sweepGoneMain)
	})
}

// VALIDATES: a stale route does not stay for ever when BGP or the system RIB never
// says that it is done.
// Method: defer with no completion, then complete with no answer.
//
// PREVENTS: a VPP that forwards by the routes of a previous run without end.
// RFC requirement: RFC4724-4.1-6 positive -- the stale routes in VPP are removed at the bound BGP gave and the sweep delay when route selection never completes, and five minutes after route selection completed when the system RIB never answers.
func TestVPPStaleSweepIsBounded(t *testing.T) {
	t.Run("no completion", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := startSweepRun(t, batched, nil, nil)
			r.answer(r.lastRequest())
			r.deferSelection("")
			r.deferSelection(sweepInstance)
			r.pass(sweepBound + labelSweepDelay - time.Second)
			r.requireRemoved("one second before the bound")
			r.pass(2 * time.Second)
			r.requireRemoved("the bound passed", sweepKeptMain, sweepGoneMain, sweepGoneBlue)
		})
	})

	t.Run("no answer", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := startSweepRun(t, batched, nil, nil)
			r.answer(r.lastRequest())
			r.deferSelection("")
			r.deferSelection(sweepInstance)
			r.completeSelection("")
			token := r.lastRequest()
			r.completeSelection(sweepInstance)
			r.pass(stalesweep.ReplayWait - time.Second)
			r.requireRemoved("one second before the bound")
			// Blue completed after the request was sent, so it waits for the
			// next one, which the missing answer holds back.
			want := slices.Repeat([]uint64{token}, int(stalesweep.ReplayWait/stalesweep.ReplayRetry))
			assert.Equal(t, want, r.requests()[1:], "one request runs, asked again every 30 seconds")
			r.pass(2 * time.Second)
			r.requireRemoved("the bound passed", sweepKeptMain, sweepGoneMain, sweepGoneBlue)
		})
	})
}

// VALIDATES: an instance that waits for nothing is swept at the sweep delay, and one
// that BGP still waits in keeps its routes and the labels of the router.
// Method: note a wait for blue alone, let the sweep delay pass, complete blue.
//
// PREVENTS: one slow neighbor in a VRF holding the stale routes of the router, a
// VRF that loses its routes with those of the default instance, and a label that
// goes while it still carries traffic into an instance that waits.
// RFC requirement: RFC4724-4.1-6 negative -- the stale routes in VPP of a network instance whose route selection has not completed stay when the routes of the default instance are removed.
// RFC requirement: RFC4724-4.1-6 positive -- when route selection completes in a network instance, its stale routes in VPP are removed.
func TestVPPSweepsEachInstanceAlone(t *testing.T) {
	eachLoop(t, func(t *testing.T, batched bool) {
		r := startSweepRun(t, batched, nil, map[string]time.Duration{sweepInstance: sweepBound})
		windowOver := func() bool {
			r.f.mu.RLock()
			defer r.f.mu.RUnlock()
			return r.f.replayOver
		}
		r.answer(r.lastRequest())
		r.pass(labelSweepDelay - time.Second)
		r.requireRemoved("one second before the sweep delay")
		r.pass(2 * time.Second)
		r.requireRemoved("the sweep delay passed", sweepKeptMain, sweepGoneMain)
		assert.Empty(t, labelDeletes(r.ch, r.from), "blue still waits")
		assert.False(t, windowOver(), "blue still waits")

		r.completeSelection(sweepInstance)
		r.answer(r.lastRequest())
		r.requireRemoved("blue completed", sweepKeptMain, sweepGoneMain, sweepGoneBlue)
		assert.ElementsMatch(t, []labelPosition{{inLabel: 100, eos: 1}, {inLabel: 100, eos: 0}}, labelDeletes(r.ch, r.from))
		assert.True(t, windowOver())
	})
}

// VALIDATES: a writer that adopts a VPP which lost only its connection keeps the
// routes until the system RIB passed all of them on, and reads nothing from VPP.
// Method: hand the marks of the retired writer over, and answer the replay
// early, late, never, and while BGP defers.
//
// PREVENTS: a large table that takes longer than 30 seconds to replay losing the
// routes not passed on yet, and a dump that stops VPP's forwarding while it runs.
func TestVPPAdoptedSweepWaitsForItsReplay(t *testing.T) {
	adopt := func(t *testing.T, batched bool, noted map[string]time.Duration) *sweepRun {
		t.Helper()
		r := startSweepRun(t, batched, &adoptedMarks{ipKeys: []ipRouteKey{sweepKeptMain, sweepGoneMain}}, noted)
		for _, message := range r.ch.requests {
			if _, dump := message.(*ip.IPRouteV2Dump); dump {
				t.Fatal("the adopting writer sent ip_route_v2_dump")
			}
			if _, dump := message.(*mpls.MplsRouteDump); dump {
				t.Fatal("the adopting writer sent mpls_route_dump")
			}
		}
		return r
	}

	t.Run("answered early", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := adopt(t, batched, nil)
			r.refresh()
			r.answer(r.lastRequest())
			r.pass(labelSweepDelay - time.Second)
			r.requireRemoved("one second before the sweep delay")
			r.pass(2 * time.Second)
			r.requireRemoved("the sweep delay passed", sweepGoneMain)
		})
	})

	t.Run("answered late", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := adopt(t, batched, nil)
			r.pass(2*labelSweepDelay + time.Second)
			r.requireRemoved("the system RIB did not answer yet")
			r.refresh()
			r.answer(r.lastRequest())
			r.requireRemoved("the system RIB answered", sweepGoneMain)
		})
	})

	t.Run("never answered", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := adopt(t, batched, nil)
			r.pass(stalesweep.ReplayWait - time.Second)
			r.requireRemoved("one second before the bound")
			r.pass(2 * time.Second)
			r.requireRemoved("the bound passed", sweepKeptMain, sweepGoneMain)
		})
	})

	t.Run("while BGP defers", func(t *testing.T) {
		eachLoop(t, func(t *testing.T, batched bool) {
			r := adopt(t, batched, map[string]time.Duration{"": sweepBound})
			r.answer(r.lastRequest())
			r.pass(labelSweepDelay + time.Second)
			r.requireRemoved("BGP still waits for its neighbors")
			r.completeSelection("")
			r.refresh()
			r.answer(r.lastRequest())
			r.requireRemoved("the system RIB answered", sweepGoneMain)
		})
	})
}

// VALIDATES: a writer that BGP told nothing removes no route before the system RIB
// answered its first request, five minutes at most. The request is asked again until
// it is answered, also after the last sweep, and not while its answer arrives.
// Method: note no wait of BGP, answer nothing past the sweep delay, let a part of a
// replay come, let the five minutes pass, answer.
//
// PREVENTS: a writer that replaces another after BGP selected its routes removing
// one it was not told of yet, a recovery that never ends because the retry stopped
// with the sweeps, and a second replay of a large table while the first one runs.
func TestVPPFirstReplayIsAskedUntilAnswered(t *testing.T) {
	eachLoop(t, func(t *testing.T, batched bool) {
		r := startSweepRun(t, batched, nil, nil)
		token := r.lastRequest()
		r.pass(stalesweep.ReplayRetry + time.Second)
		r.requireRemoved("the sweep delay passed, and the system RIB did not answer")
		require.Equal(t, []uint64{token, token}, r.requests())

		r.f.enqueueEvent(&incomingBatch{ReplayID: replay.Broadcast})
		r.pass(stalesweep.ReplayRetry)
		require.Len(t, r.requests(), 2, "a replay is arriving")
		r.pass(stalesweep.ReplayRetry)
		require.Equal(t, []uint64{token, token, token}, r.requests())

		r.pass(stalesweep.ReplayWait - 3*stalesweep.ReplayRetry - 2*time.Second)
		r.requireRemoved("one second before the bound")
		r.pass(2 * time.Second)
		r.requireRemoved("the bound passed", sweepKeptMain, sweepGoneMain, sweepGoneBlue)
		asked := len(r.requests())
		r.pass(stalesweep.ReplayRetry)
		require.Len(t, r.requests(), asked+1, "the request is sent again after the last sweep")
		pending, _ := r.f.recoveryPending()
		require.True(t, pending, "the replay is not answered")

		r.answer(token)
		pending, detail := r.f.recoveryPending()
		require.False(t, pending, detail)
		r.pass(3 * stalesweep.ReplayRetry)
		require.Len(t, r.requests(), asked+1, "an answered request is not sent again")
	})
}

// VALIDATES: fib-vpp starts after the plugin that publishes the network
// instances and after bgp-rib, and declares no dependency on either.
// PREVENTS: a sweep that starts before the instances are published and removes
// the routes of every VRF with those of the default instance.
func TestFibVPPStartsAfterTheNetworkInstances(t *testing.T) {
	reg := registry.Lookup("fib-vpp")
	require.NotNil(t, reg)
	for _, name := range []string{"bgp-rib", "network-instance"} {
		assert.Contains(t, reg.StartAfter, name)
		assert.NotContains(t, reg.Dependencies, name)
		assert.NotContains(t, reg.OptionalDependencies, name)
	}
}

// TestVPPLeftoverOfAFormerTableGoesWithTheDefaultInstance leaves a route in the
// VPP table that `fib vpp table-id` named before.
//
// PREVENTS: a leftover of a table that no instance has staying for ever.
func TestVPPLeftoverOfAFormerTableGoesWithTheDefaultInstance(t *testing.T) {
	ch := &testChannel{ipTables: bothFamilies(), ipDump: []ip.IPRouteV2{
		vppRoute(0, sweepGone, testRouteSourceID),
		vppRoute(5, sweepGone, testRouteSourceID),
	}}
	f := newStaleRouteWriter(ch)
	f.srv6TableID, f.ipTableID = 5, 5
	var tables []uint32
	f.sweepInstanceRoutes(func(routeTable uint32) bool {
		tables = append(tables, routeTable)
		return routeTable != testMainTable
	})
	assert.ElementsMatch(t, []uint32{0, testMainTable}, tables, "the main table is named by its route table")
	assert.Contains(t, f.routes.stale, ipRouteKey{table: 5, prefix: netip.MustParsePrefix(sweepGone)},
		"a route of another sweep stays marked")
	assert.NotContains(t, f.routes.stale, ipRouteKey{table: 0, prefix: netip.MustParsePrefix(sweepGone)})
}
