// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- a leftover that another VPP source hides
// Related: routesource.go -- readLeftovers, sweepHiddenRoutes, sweepHiddenChunk
// Related: hidden_leftover_deployment_integration_linux_test.go -- the same case on a live VPP
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibvpp

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/ip"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
)

const (
	hidingConnected = 5  // the source of VPP's interface routes
	hidingLearned   = 31 // lcp-rt-dynamic, behind the source of Ze

	hiddenKept = "203.0.113.0/24" // announced again
)

var (
	hiddenListed  = staleKey(0, "10.1.0.0/24")                   // Ze's alone, so VPP lists it
	hiddenGone    = staleKey(0, "198.51.100.0/24")               // Ze's, and connected
	hiddenBlue    = staleKey(testInstanceOne, "198.51.100.0/24") // the same in an instance
	hiddenWanted  = staleKey(0, hiddenKept)                      // Ze's, and typed by hand in Linux
	hiddenForeign = staleKey(0, "192.0.2.0/24")                  // connected alone
	hiddenBehind  = staleKey(0, "10.9.0.0/24")                   // learned by Linux alone
)

// hidingVPP is a VPP that keeps one route for each source of a prefix. As a live
// VPP v26.06 does (TestVPPDriftDeployment), it lists a prefix once, under the source
// that forwards it: the one with the lowest priority, and the one registered first
// between two equal ones.
type hidingVPP struct {
	*testChannel
	// absent is VPP's answer to the removal of a route that it does not hold, nil
	// for success.
	absent error
	// onRemove, when not nil, is called before each removal.
	onRemove func()

	mu   sync.Mutex
	held map[ipRouteKey]map[uint8]bool
}

// newHidingVPP is a VPP that forwards on after a run of Ze which left hiddenListed,
// hiddenGone, hiddenBlue and hiddenWanted.
func newHidingVPP() *hidingVPP {
	v := &hidingVPP{
		testChannel: &testChannel{
			ipTables: []ip.IPTable{{TableID: 0}, {TableID: testInstanceOne}},
			fibSources: []fib.FibSource{
				{ID: hidingConnected, Priority: 0x03, Name: "interface"},
				{ID: fibSourceAPI, Priority: 0x80, Name: "API"},
				{ID: lcpStaticSourceID, Priority: 0x10, Name: linuxStaticSourceName},
				{ID: hidingLearned, Priority: 0x11, Name: "lcp-rt-dynamic"},
				{ID: testRouteSourceID, Priority: fibSourcePriority, Name: fibSourceName},
			},
		},
		held: make(map[ipRouteKey]map[uint8]bool),
	}
	v.put(hiddenListed, testRouteSourceID)
	v.put(hiddenGone, testRouteSourceID, hidingConnected)
	v.put(hiddenBlue, testRouteSourceID, hidingConnected)
	v.put(hiddenWanted, testRouteSourceID, lcpStaticSourceID)
	v.put(hiddenForeign, hidingConnected)
	v.put(hiddenBehind, hidingLearned)
	return v
}

func (v *hidingVPP) put(key ipRouteKey, sources ...uint8) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.held[key] == nil {
		v.held[key] = make(map[uint8]bool)
	}
	for _, source := range sources {
		v.held[key][source] = true
	}
}

// drop removes the route of source for key, and reports whether VPP held it.
func (v *hidingVPP) drop(key ipRouteKey, source uint8) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	found := v.held[key][source]
	delete(v.held[key], source)
	return found
}

// holds reports whether VPP has a route of Ze's source for key.
func (v *hidingVPP) holds(key ipRouteKey) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.held[key][testRouteSourceID]
}

// forwardsBy answers the source that forwards key, zero for none.
func (v *hidingVPP) forwardsBy(key ipRouteKey) uint8 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.bestLocked(key)
}

func (v *hidingVPP) bestLocked(key ipRouteKey) uint8 {
	var best *fib.FibSource
	for i := range v.fibSources {
		source := &v.fibSources[i]
		if !v.held[key][source.ID] {
			continue
		}
		if best == nil || source.Priority < best.Priority {
			best = source
		}
	}
	if best == nil {
		return 0
	}
	return best.ID
}

func (v *hidingVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if _, ok := msg.(*ip.IPRouteV2Dump); ok {
		v.mu.Lock()
		v.ipDump = nil
		for key := range v.held {
			if best := v.bestLocked(key); best != 0 {
				v.ipDump = append(v.ipDump, vppRoute(key.table, key.prefix.String(), best))
			}
		}
		v.mu.Unlock()
	}
	return v.testChannel.SendMultiRequest(msg)
}

func (v *hidingVPP) SendRequest(msg api.Message) api.RequestCtx {
	req, ok := msg.(*ip.IPRouteAddDelV2)
	if !ok {
		return v.testChannel.SendRequest(msg)
	}
	if !req.IsAdd && v.onRemove != nil {
		v.onRemove()
	}
	reply := v.testChannel.SendRequest(msg)
	prefix, err := fromVPPPrefix(req.Route.Prefix)
	if err != nil {
		return failedRequest{err: err}
	}
	if v.silent[prefix] {
		return reply
	}
	key := ipRouteKey{table: req.Route.TableID, prefix: prefix}
	if req.IsAdd {
		v.put(key, req.Route.Src)
		return reply
	}
	if _, refused := v.delRetval[prefix]; refused {
		return reply
	}
	if !v.drop(key, req.Route.Src) && v.absent != nil {
		return failedRequest{err: v.absent}
	}
	return reply
}

type failedRequest struct{ err error }

func (r failedRequest) ReceiveReply(api.Message) error { return r.err }

// openOn is the writer fib-vpp opens on v.
func (v *hidingVPP) openOn(t *testing.T, marks *adoptedMarks) *fibVPP {
	t.Helper()
	f, err := openFibVPPWriterOnWithMarks(newWriterChannel(v, stillConnected), 0, nil, nil, nil, marks)
	require.NoError(t, err)
	return f
}

// startHiddenSweepRun runs a writer on v while BGP waits for neighbors in
// sweepInstance alone. The caller MUST be in a synctest bubble.
func startHiddenSweepRun(t *testing.T, v *hidingVPP, batched bool) *sweepRun {
	t.Helper()
	instances, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: sweepInstance, TableID: testInstanceOne},
	})
	require.NoError(t, err)
	previousInstances, previousBus := networkinstance.GetRegistry(), eventBusPtr.Load()
	networkinstance.SetRegistry(instances)
	r := &sweepRun{t: t, ch: v.testChannel, bus: &syncBus{}}
	setFibVPPEventBus(r.bus)
	ribevents.ClearSelectionDeferred()
	ribevents.NoteSelectionDeferredInInstance(sweepInstance, sweepBound)
	sysribevents.ReplayRequest.Subscribe(r.bus, func(request *replay.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked = append(r.asked, request.ReplayID)
	})
	r.f = v.openOn(t, nil)
	if batched {
		r.f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 256, intervalMs: maxBatchIntervalMs}))
	}
	r.from = len(r.ch.requests)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		synctest.Wait()
		ribevents.ClearSelectionDeferredInInstance(sweepInstance)
		networkinstance.SetRegistry(previousInstances)
		eventBusPtr.Store(previousBus)
	})
	go r.f.run(ctx, false)
	synctest.Wait()
	return r
}

// VALIDATES: a route of a previous run that a connected network hides is gone from
// VPP before the network is, and no route of another owner goes with it.
// Method: run a writer on a VPP that lists each prefix under its best source, announce
// one hidden prefix again, let the sweep of each instance come, then take the other
// routes away and read what VPP forwards by.
//
// PREVENTS: VPP forwarding by a route of a previous run, weeks after the restart,
// when the operator removes an address.
// RFC requirement: RFC4724-4.1-6 positive -- a route of a previous run that VPP hides behind a route of another source is removed when its network instance is swept, so VPP does not forward by it once the other route goes.
// RFC requirement: RFC4724-4.1-6 negative -- a route of a previous run that VPP hides behind a route of another source is not removed when its prefix is announced again before the sweep, or while route selection in its network instance has not completed.
func TestVPPHiddenLeftoverGoesWithItsInstance(t *testing.T) {
	eachLoop(t, func(t *testing.T, batched bool) {
		v := newHidingVPP()
		r := startHiddenSweepRun(t, v, batched)
		require.Equal(t, uint8(hidingConnected), v.forwardsBy(hiddenGone), "the fixture hides the leftover")
		require.Equal(t, uint8(lcpStaticSourceID), v.forwardsBy(hiddenWanted), "the fixture hides the leftover")

		r.answer(r.lastRequest())
		r.f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, hiddenKept)))
		r.pass(labelSweepDelay - time.Second)
		r.requireRemoved("one second before the sweep delay")
		r.pass(2 * time.Second)
		// hiddenForeign is asked for too, because VPP does not say that Ze has no route there.
		r.requireRemoved("the sweep delay passed", hiddenListed, hiddenGone, hiddenForeign)
		assert.True(t, v.holds(hiddenBlue), "BGP still waits in blue")
		for key, owner := range map[ipRouteKey]uint8{
			hiddenGone: hidingConnected, hiddenForeign: hidingConnected, hiddenBlue: hidingConnected,
			hiddenWanted: lcpStaticSourceID, hiddenBehind: hidingLearned,
		} {
			assert.Equal(t, owner, v.forwardsBy(key), "%s: the route of the other source stays", key.prefix)
		}

		r.completeSelection(sweepInstance)
		r.answer(r.lastRequest())
		r.requireRemoved("blue completed", hiddenListed, hiddenGone, hiddenForeign, hiddenBlue)

		v.drop(hiddenGone, hidingConnected)
		v.drop(hiddenBlue, hidingConnected)
		v.drop(hiddenWanted, lcpStaticSourceID)
		assert.Zero(t, v.forwardsBy(hiddenGone), "VPP forwards by the leftover")
		assert.Zero(t, v.forwardsBy(hiddenBlue), "VPP forwards by the leftover")
		assert.Equal(t, uint8(testRouteSourceID), v.forwardsBy(hiddenWanted), "the route announced again is gone")
		assert.Empty(t, staleRouteDoctorFindings(r.f, nil))
	})
}

// VALIDATES: the marks a writer makes as it opens cover what VPP does not list, and
// say which of them are known to be leftovers.
// Method: open a writer on a VPP that hides three of its four leftovers, install two
// of the prefixes, read the marks.
//
// PREVENTS: a leftover that nobody knows of, and a connected prefix reported as one.
// RFC requirement: RFC4724-4.1-2 positive -- when fib-vpp opens its writer it marks each route of a previous run that VPP lists, and each prefix that VPP forwards by a source which can hide such a route.
// RFC requirement: RFC4724-4.1-2 negative -- a prefix that fib-vpp installs in this run loses its mark, whether VPP listed the old route or another source hid it.
func TestVPPMarksTheLeftoversAnotherSourceHides(t *testing.T) {
	v := newHidingVPP()
	f := v.openOn(t, nil)
	assert.Equal(t, map[ipRouteKey]struct{}{hiddenListed: {}}, f.routes.stale, "the leftovers VPP lists")
	assert.Equal(t, []ipRouteKey{hiddenForeign, hiddenGone, hiddenWanted, hiddenBlue}, f.routes.hiddenKeys(everyTable),
		"a source behind Ze's hides nothing")
	for _, key := range f.routes.hiddenKeys(everyTable) {
		assert.False(t, f.routes.leftover(key), "%s is not known to be a leftover", key.prefix)
	}

	f.processEvent(makeBatch(mainRoute(routeaction.Add, hiddenListed.prefix.String()), mainRoute(routeaction.Add, hiddenKept)))
	assert.Empty(t, f.routes.stale)
	assert.Equal(t, []ipRouteKey{hiddenForeign, hiddenGone, hiddenBlue}, f.routes.hiddenKeys(everyTable))
}

// VALIDATES: a prefix Ze never had gives no finding, whatever VPP answers to its
// removal there. A removal VPP did not carry out is reported once, as unknown, and
// stops no other removal.
// Method: sweep with each answer, and read the doctor check.
//
// PREVENTS: an error for each address of the router, and silence where a leftover can stay.
func TestVPPHiddenRemovalAnswers(t *testing.T) {
	prefix := hiddenForeign.prefix
	for name, tc := range map[string]struct {
		arrange func(v *hidingVPP)
		cause   string // of the one finding, empty for none
	}{
		"success":       {func(*hidingVPP) {}, ""},
		"no such route": {func(v *hidingVPP) { v.absent = api.NO_SUCH_ENTRY }, ""},
		"no such table": {func(v *hidingVPP) { v.absent = api.NO_SUCH_FIB }, ""},
		"refused":       {func(v *hidingVPP) { v.delRetval = map[netip.Prefix]int32{prefix: int32(api.INVALID_VALUE)} }, "retval="},
		"unanswered":    {func(v *hidingVPP) { v.silent = map[netip.Prefix]bool{prefix: true} }, "timeout"},
	} {
		t.Run(name, func(t *testing.T) {
			v := newHidingVPP()
			f := v.openOn(t, nil)
			tc.arrange(v)
			f.sweepStaleRoutes()

			for _, key := range []ipRouteKey{hiddenListed, hiddenGone, hiddenBlue, hiddenWanted} {
				assert.False(t, v.holds(key), "%s table %d", key.prefix, key.table)
			}
			assert.Equal(t, uint8(hidingConnected), v.forwardsBy(hiddenForeign))
			assert.False(t, f.routes.leftover(hiddenForeign))
			findings := staleRouteDoctorFindings(f, nil)
			if tc.cause == "" {
				assert.Empty(t, findings)
				assert.Empty(t, f.routes.hiddenKeys(everyTable))
				return
			}
			require.Len(t, findings, 1)
			assert.Equal(t, codeStaleRoute, findings[0].Code)
			assert.Contains(t, findings[0].Message, "cannot tell")
			assert.Contains(t, findings[0].Message, tc.cause)
			assert.NotContains(t, findings[0].Message, prefix.String(), "nobody knows of a leftover there")

			v.delRetval, v.silent = nil, nil
			f.processEvent(makeBatch(mainRoute(routeaction.Add, prefix.String())))
			assert.Empty(t, staleRouteDoctorFindings(f, nil), "the prefix is this run's once it is installed")
		})
	}
}

// VALIDATES: a VPP that does not list its routes leaves nothing marked, hidden or
// not, and the doctor check says so.
// PREVENTS: a sweep on the part of a dump that arrived.
func TestVPPHiddenMarksNeedAWholeDump(t *testing.T) {
	v := newHidingVPP()
	v.ipDumpErr = errors.New("VPP API timeout")
	f := v.openOn(t, nil)
	before := len(v.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(v.testChannel, before))
	findings := staleRouteDoctorFindings(f, nil)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "VPP API timeout")
}

// VALIDATES: a writer that adopts VPP before the first one swept removes the hidden
// leftovers too, without a dump, and does not take them for known ones.
// PREVENTS: a connection lost in the first seconds after a restart keeping them for ever.
func TestVPPAdoptedWriterSweepsHiddenLeftovers(t *testing.T) {
	v := newHidingVPP()
	marks := v.openOn(t, nil).snapshotAdoptedMarks()
	assert.Equal(t, []ipRouteKey{hiddenListed}, marks.ipKeys)
	before := len(v.requests)
	adopted := v.openOn(t, &marks)
	adopted.sweepStaleRoutes()
	for _, m := range v.requests[before:] {
		_, dump := m.(*ip.IPRouteV2Dump)
		assert.False(t, dump, "an adopting writer stops no forwarding")
	}
	for _, key := range []ipRouteKey{hiddenListed, hiddenGone, hiddenBlue, hiddenWanted} {
		assert.False(t, v.holds(key), "%s table %d", key.prefix, key.table)
	}
}

// VALIDATES: a route that arrives while the sweep removes many hidden leftovers is
// installed between two chunks, and the sweep then leaves it.
// Method: hide one route more than a chunk holds, and announce the last one while the
// first is removed. The sweep sends it under the writer's lock, so a sweep that kept
// the lock would never end.
//
// PREVENTS: route programming that waits for the whole sweep when Linux copies a full
// table into VPP, and a sweep that removes what was just installed.
func TestVPPHiddenSweepLetsRoutesThrough(t *testing.T) {
	v := newHidingVPP()
	clear(v.held)
	keyOf := func(i int) ipRouteKey {
		return ipRouteKey{prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i >> 8), byte(i)}), 32)}
	}
	for i := range hiddenSweepChunk + 1 {
		v.put(keyOf(i), testRouteSourceID, lcpStaticSourceID)
	}
	f := v.openOn(t, nil)
	f.batcher = newRouteBatcher(newAtomicBatchConfig(defaultBatchConfig()))
	arrived := false
	v.onRemove = func() {
		if arrived {
			return
		}
		arrived = true
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, keyOf(hiddenSweepChunk).prefix.String())))
	}
	before := len(v.requests)
	f.sweepStaleRoutes()
	assert.Len(t, routeDeletes(v.testChannel, before), hiddenSweepChunk)
	assert.True(t, v.holds(keyOf(hiddenSweepChunk)))
	assert.False(t, v.holds(keyOf(0)))
}
