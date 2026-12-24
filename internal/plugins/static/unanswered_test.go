// Design: docs/architecture/static-routes.md -- a data plane that does not answer
// Related: unanswered.go -- the code under test
// Related: backend_vpp_linux_test.go -- the same behavior through the GoVPP backend

package static

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// muteBackend stands in for VPP. While mute is true it leaves each request
// unanswered, as the VPP backend reports it. asked counts the requests, each of
// which costs a real caller one whole reply timeout.
type muteBackend struct {
	mute    bool
	asked   int
	applied []staticRoute
	removed []staticRoute
}

func (b *muteBackend) answer() error {
	b.asked++
	if b.mute {
		return fmt.Errorf("%w: %w", errBackendReplyTimeout, errors.New("no reply received"))
	}
	return nil
}

func (b *muteBackend) applyRoute(r staticRoute) error {
	if err := b.answer(); err != nil {
		return err
	}
	b.applied = append(b.applied, r)
	return nil
}

func (b *muteBackend) removeRoute(r staticRoute) error {
	if err := b.answer(); err != nil {
		return err
	}
	b.removed = append(b.removed, r)
	return nil
}

func (b *muteBackend) listRoutes() ([]installedStaticRoute, error) { return nil, nil }
func (b *muteBackend) close() error                                { return nil }

// warningRecorder is the daemon's side of the report queue. active holds the
// warnings that are raised and not cleared. Safe for concurrent use.
type warningRecorder struct {
	mu     sync.Mutex
	active map[string]sdk.Issue
	calls  int
}

func (p *warningRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if issue.Severity == rpc.ReportWarning {
		p.active[issue.Code] = issue
	}
	return nil
}

func (p *warningRecorder) ClearIssue(_ context.Context, code, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	delete(p.active, code)
	return nil
}

// reportRig gives rm a report queue whose other end the test reads.
type reportRig struct {
	recorder *warningRecorder
	queue    *issuequeue.Queue
}

func newReportRig(t *testing.T, rm *routeManager) *reportRig {
	t.Helper()
	recorder := &warningRecorder{active: make(map[string]sdk.Issue)}
	queue := issuequeue.Start(recorder)
	t.Cleanup(queue.Stop)
	rm.setIssueQueue(queue)
	return &reportRig{recorder: recorder, queue: queue}
}

// timeoutWarning returns the active warning about VPP answers, once every
// report queued so far reached the recorder.
func (r *reportRig) timeoutWarning() (sdk.Issue, bool) {
	r.queue.Flush()
	r.recorder.mu.Lock()
	defer r.recorder.mu.Unlock()
	issue, active := r.recorder.active[doctorCodeVPPTimeout]
	return issue, active
}

func (r *reportRig) reports() int {
	r.queue.Flush()
	r.recorder.mu.Lock()
	defer r.recorder.mu.Unlock()
	return r.recorder.calls
}

// countingRegistry keeps the count of the one counter static registers.
type countingRegistry struct {
	metrics.NopRegistry
	name  string
	count float64
}

func (r *countingRegistry) Counter(name, _ string) metrics.Counter {
	r.name = name
	return r
}

func (r *countingRegistry) Inc()          { r.count++ }
func (r *countingRegistry) Add(v float64) { r.count += v }

// countTimeouts installs a registry for the test and puts the old one back.
func countTimeouts(t *testing.T) *countingRegistry {
	t.Helper()
	previous := staticMetricsPtr.Load()
	t.Cleanup(func() { staticMetricsPtr.Store(previous) })
	reg := &countingRegistry{}
	SetMetricsRegistry(reg)
	if reg.name != "ze_static_vpp_reply_timeouts_total" {
		t.Fatalf("static registered the counter %q", reg.name)
	}
	return reg
}

// lnsRoute is a route in the routing table lns, which the data plane backend
// programs.
func lnsRoute(prefix string) staticRoute {
	r := namedTableFwd(prefix, "192.0.2.1")
	r.TableName = "lns"
	return r
}

func skippedReasons(rm *routeManager) map[string]string {
	reasons := make(map[string]string)
	for _, sk := range rm.skippedRoutes() {
		reasons[sk.route.Prefix.String()] = sk.reason
	}
	return reasons
}

// VALIDATES: with 100 named-table routes and a silent VPP, one apply sends one
// request and no more, returns nil, keeps the main-table route, records all 100
// routes as skipped with a reason that says VPP did not answer, counts one
// timeout and raises one warning. The next apply with a healthy VPP programs all
// 100 routes and clears the skips and the warning.
// PREVENTS: a commit that holds the route manager's lock for 100 reply
// timeouts, 1000 seconds by default, and a warning that outlives the problem.
func TestStaticStopsAskingASilentVPP(t *testing.T) {
	const named = 100
	timeouts := countTimeouts(t)
	backend := &muteBackend{mute: true}
	rm := newRouteManager(backend)
	loc := locrib.NewRIB()
	rm.setLocRIB(loc, nil)
	reports := newReportRig(t, rm)

	routes := make([]staticRoute, 0, named+1)
	for i := range named {
		routes = append(routes, lnsRoute(netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24).String()))
	}
	main := fwd("10.20.0.0/24", "192.0.2.2")
	routes = append(routes, main)

	if err := rm.applyRoutes(routes); err != nil {
		t.Fatalf("applyRoutes = %v, want nil: a silent VPP does not fail the commit", err)
	}
	if backend.asked != 1 {
		t.Fatalf("the apply sent %d requests to a silent VPP, want 1", backend.asked)
	}
	if _, ok := loc.Best(familyOf(main.Prefix), main.Prefix); !ok {
		t.Error("the main-table route is not in the Loc-RIB")
	}
	reasons := skippedReasons(rm)
	if len(reasons) != named {
		t.Fatalf("%d routes are skipped, want %d", len(reasons), named)
	}
	unanswered := 0
	for prefix, reason := range reasons {
		if !strings.HasPrefix(reason, "VPP did not answer") {
			t.Errorf("skip reason of %s = %q, want it to say that VPP did not answer", prefix, reason)
		}
		if strings.HasPrefix(reason, errBackendReplyTimeout.Error()) {
			unanswered++
		}
	}
	if unanswered != 1 {
		t.Errorf("%d routes say VPP left their own request unanswered, want 1", unanswered)
	}
	if timeouts.count != 1 {
		t.Errorf("timeout counter = %v, want 1", timeouts.count)
	}
	issue, active := reports.timeoutWarning()
	if !active {
		t.Fatalf("no active warning %s", doctorCodeVPPTimeout)
	}
	if !strings.Contains(issue.Message, "10.0.0.0/24 in table lns") {
		t.Errorf("warning %q does not name the first route and its table", issue.Message)
	}
	if !strings.Contains(issue.Message, "and 95 more") {
		t.Errorf("warning %q does not count the routes it leaves out", issue.Message)
	}
	if issue.Fix != reinstallFix {
		t.Errorf("fix = %q, want %q", issue.Fix, reinstallFix)
	}

	backend.mute = false
	if err := rm.applyRoutes(routes); err != nil {
		t.Fatalf("applyRoutes with a healthy VPP: %v", err)
	}
	if len(backend.applied) != named {
		t.Errorf("VPP received %d routes, want %d", len(backend.applied), named)
	}
	if left := skippedReasons(rm); len(left) != 0 {
		t.Errorf("still skipped with a healthy VPP: %v", left)
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after VPP took every route")
	}
	if timeouts.count != 1 {
		t.Errorf("timeout counter = %v after a healthy apply, want it to stay 1", timeouts.count)
	}
}

// VALIDATES: a route VPP did not confirm, and that then leaves the
// configuration, is removed from VPP. That holds for a route that was never
// confirmed as installed, and for one whose removal was not answered.
// PREVENTS: VPP forwarding for a route the operator deleted, with nothing left
// in Ze that knows about it.
func TestStaticRemovesARouteVPPDidNotConfirm(t *testing.T) {
	const prefix = "10.0.0.0/24"
	for _, tc := range []struct {
		name string
		// setup leaves the route out of VPP's confirmed set.
		setup func(t *testing.T, rm *routeManager, backend *muteBackend)
	}{
		{"the add was not answered", func(t *testing.T, rm *routeManager, backend *muteBackend) {
			t.Helper()
			backend.mute = true
			if err := rm.applyRoutes([]staticRoute{lnsRoute(prefix)}); err != nil {
				t.Fatalf("applyRoutes: %v", err)
			}
		}},
		{"the removal was not answered", func(t *testing.T, rm *routeManager, backend *muteBackend) {
			t.Helper()
			if err := rm.applyRoutes([]staticRoute{lnsRoute(prefix)}); err != nil {
				t.Fatalf("applyRoutes: %v", err)
			}
			backend.mute = true
			if err := rm.applyRoutes(nil); err != nil {
				t.Fatalf("applyRoutes(nil): %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &muteBackend{}
			rm := newRouteManager(backend)
			reports := newReportRig(t, rm)
			tc.setup(t, rm, backend)
			if _, active := reports.timeoutWarning(); !active {
				t.Fatalf("no active warning %s while VPP is silent", doctorCodeVPPTimeout)
			}
			if len(backend.removed) != 0 {
				t.Fatalf("setup removed %d routes, want 0", len(backend.removed))
			}

			backend.mute = false
			if err := rm.applyRoutes(nil); err != nil {
				t.Fatalf("applyRoutes(nil): %v", err)
			}
			if len(backend.removed) != 1 {
				t.Fatalf("VPP received %d removals, want 1", len(backend.removed))
			}
			if got := backend.removed[0].Prefix.String(); got != prefix {
				t.Errorf("removed %s, want %s", got, prefix)
			}
			if _, active := reports.timeoutWarning(); active {
				t.Error("the warning is still active after VPP confirmed the removal")
			}
		})
	}
}

// VALIDATES: when BFD takes a next hop out and VPP does not answer, the next
// apply sends the route again although its configuration did not change.
// PREVENTS: VPP sending traffic to a dead next hop for good, because the diff
// saw an unchanged route.
func TestStaticSendsAgainAfterAnUnansweredBFDChange(t *testing.T) {
	backend := &muteBackend{}
	rm := newRouteManager(backend)
	reports := newReportRig(t, rm)
	svc := &stopTestBFDService{}
	rm.setBFD(svc)

	route := lnsRoute("10.0.0.0/24")
	route.NextHops = []nextHop{
		{Address: netip.MustParseAddr("192.0.2.1"), Weight: 1, BFDProfile: "fast"},
		{Address: netip.MustParseAddr("192.0.2.2"), Weight: 1},
	}
	if err := rm.applyRoutes([]staticRoute{route}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}
	rm.mu.Lock()
	backend.mute = true
	rm.mu.Unlock()
	handle := svc.handles[0]
	handle.ch <- bfdapi.StateChange{Key: handle.key, State: bfdapi.StateDown, When: time.Now()}
	key := routeKey{table: route.Table, prefix: route.Prefix}
	awaitNextHop(t, rm, key, "inactive after BFD Down", func(n nhState) bool { return !n.active })
	if _, active := reports.timeoutWarning(); !active {
		t.Errorf("no active warning %s", doctorCodeVPPTimeout)
	}

	rm.mu.Lock()
	backend.mute = false
	rm.mu.Unlock()
	if err := rm.applyRoutes([]staticRoute{route}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}
	rm.mu.Lock()
	sent := len(backend.applied)
	rm.mu.Unlock()
	if sent != 2 {
		t.Fatalf("VPP received the route %d times, want 2", sent)
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after VPP took the route")
	}
	rm.shutdown()
}

// VALIDATES: the plugin stop sends one request to a silent VPP, whatever the
// number of routes, and a VPP reconnect sends the skipped routes again and
// clears the warning.
// PREVENTS: a stop that takes one reply timeout for each route, and a reconnect
// that leaves the warning active.
func TestStaticStopAndReconnectWithASilentVPP(t *testing.T) {
	backend := &muteBackend{mute: true}
	rm := newRouteManager(nil)
	rm.setBackendOpener(func(string) (routeBackend, error) { return backend, nil })
	reports := newReportRig(t, rm)
	routes := []staticRoute{lnsRoute("10.0.0.0/24"), lnsRoute("10.0.1.0/24"), lnsRoute("10.0.2.0/24")}
	if err := rm.applyRoutesForDataPlane(routes, dataPlaneVPP); err != nil {
		t.Fatalf("applyRoutesForDataPlane: %v", err)
	}

	backend.mute = false
	rm.reinstallAfterVPPRestart()
	if len(backend.applied) != len(routes) {
		t.Fatalf("the reconnect sent %d routes, want %d", len(backend.applied), len(routes))
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after the reconnect")
	}

	backend.mute = true
	backend.asked = 0
	rm.shutdown()
	if backend.asked != 1 {
		t.Errorf("the stop sent %d requests to a silent VPP, want 1", backend.asked)
	}
}

// VALIDATES: the code of the warning is described and is an event code, without
// which the daemon refuses the raise of a plugin.
// PREVENTS: a warning that never reaches show warnings.
func TestStaticVPPTimeoutCodeIsRegistered(t *testing.T) {
	if diagnostic.Lookup(doctorCodeVPPTimeout) == nil {
		t.Errorf("%s has no description", doctorCodeVPPTimeout)
	}
	if !slices.Contains(diagnostic.EventCodes(), doctorCodeVPPTimeout) {
		t.Errorf("%s is not an event code", doctorCodeVPPTimeout)
	}
}

// VALIDATES: `show rib static | skipped` answers the route VPP did not answer
// for, with the reason.
// PREVENTS: a skip the operator cannot see.
func TestShowRIBStaticSaysVPPDidNotAnswer(t *testing.T) {
	rm := newRouteManager(&muteBackend{mute: true})
	if err := rm.applyRoutes([]staticRoute{lnsRoute("10.0.0.0/24")}); err != nil {
		t.Fatalf("applyRoutes: %v", err)
	}
	rows := rm.ribRows(&ribrows.Query{})
	if len(rows) != 1 {
		t.Fatalf("show rib static answers %d rows, want 1", len(rows))
	}
	if !rowSkipped(&rows[0]) {
		t.Error("the row is not marked skipped")
	}
	if got := rows[0].Attributes.SkipReason; !strings.HasPrefix(got, errBackendReplyTimeout.Error()) {
		t.Errorf("skip-reason = %q, want it to say that VPP did not answer", got)
	}
}
