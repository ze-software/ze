// Design: docs/architecture/static-routes.md -- a data plane that does not answer
// Related: unanswered.go -- the code under test
// Related: backend_vpp_linux_test.go -- the same behavior through the GoVPP backend

package static

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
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
// which costs a real caller one whole reply timeout. While lost is true the
// connection to VPP is gone, so each request fails at once.
type muteBackend struct {
	mute    bool
	lost    bool
	asked   int
	applied []staticRoute
	removed []staticRoute
}

func (b *muteBackend) answer() error {
	b.asked++
	if b.lost {
		return fmt.Errorf("%w: %w", errBackendLost, errors.New("not connected to VPP"))
	}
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
	skipped := rm.skippedRoutes()
	for i := range skipped {
		reasons[skipped[i].route.Prefix.String()] = skipped[i].reason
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
		{"the connection was gone at the removal", func(t *testing.T, rm *routeManager, backend *muteBackend) {
			t.Helper()
			if err := rm.applyRoutes([]staticRoute{lnsRoute(prefix)}); err != nil {
				t.Fatalf("applyRoutes: %v", err)
			}
			backend.lost = true
			if err := rm.applyRoutes(nil); err != nil {
				t.Fatalf("applyRoutes(nil): %v", err)
			}
		}},
		{"the connection went after an add that was not answered", func(t *testing.T, rm *routeManager, backend *muteBackend) {
			t.Helper()
			backend.mute = true
			if err := rm.applyRoutes([]staticRoute{lnsRoute(prefix)}); err != nil {
				t.Fatalf("applyRoutes: %v", err)
			}
			backend.lost = true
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

			backend.mute, backend.lost = false, false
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
		{Address: netip.MustParseAddr("192.0.2.1"), Weight: 1, BFDEnabled: true, BFDProfile: "fast"},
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

// openOnVPP returns a route manager whose named tables are in the VPP that
// backend stands in for, with routes applied. svc is nil without BFD.
func openOnVPP(t *testing.T, backend *muteBackend, svc bfdapi.Service, routes ...staticRoute) *routeManager {
	t.Helper()
	rm := newRouteManager(nil)
	rm.setBackendOpener(func(string) (routeBackend, error) { return backend, nil })
	if svc != nil {
		rm.setBFD(svc)
	}
	if err := rm.applyRoutesForDataPlane(routes, dataPlaneVPP); err != nil {
		t.Fatalf("applyRoutesForDataPlane: %v", err)
	}
	return rm
}

// setMute changes whether VPP answers while the BFD watchers run.
func setMute(rm *routeManager, backend *muteBackend, mute bool) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	backend.mute = mute
}

// lastNextHops returns the next hops of the last route VPP took.
func lastNextHops(t *testing.T, rm *routeManager, backend *muteBackend) []string {
	t.Helper()
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if len(backend.applied) == 0 {
		t.Fatal("VPP took no route")
	}
	var hops []string
	for _, hop := range backend.applied[len(backend.applied)-1].NextHops {
		hops = append(hops, hop.Address.String())
	}
	return hops
}

// VALIDATES: AC-17. BFD holds one of two next hops down and VPP does not
// confirm the change. Neither a commit of the same configuration nor a VPP
// reconnect brings that next hop back, also when VPP stays silent for one of
// them. The BFD session stays the same one, and its Up brings the next hop back.
// PREVENTS: traffic sent to a next hop that BFD reports down, because Ze sent
// the route again as if it were new.
func TestStaticResendKeepsHeldNextHopOut(t *testing.T) {
	const held, healthy = "192.0.2.1", "192.0.2.2"
	route := lnsRoute("10.0.0.0/24")
	route.NextHops = []nextHop{
		{Address: netip.MustParseAddr(held), Weight: 1, BFDEnabled: true, BFDProfile: "fast"},
		{Address: netip.MustParseAddr(healthy), Weight: 1},
	}
	key := routeKey{table: route.Table, prefix: route.Prefix}

	for name, resend := range map[string]func(rm *routeManager) error{
		"commit": func(rm *routeManager) error {
			return rm.applyRoutesForDataPlane([]staticRoute{route}, dataPlaneVPP)
		},
		"reconnect": func(rm *routeManager) error {
			rm.reinstallAfterVPPRestart()
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &muteBackend{}
			svc := &stopTestBFDService{}
			rm := openOnVPP(t, backend, svc, route)
			defer rm.shutdown()

			setMute(rm, backend, true)
			handle := svc.handles[0]
			handle.ch <- bfdapi.StateChange{Key: handle.key, State: bfdapi.StateDown, When: time.Now()}
			awaitNextHop(t, rm, key, "inactive after BFD Down", func(n nhState) bool { return !n.active })
			if got := skippedReasons(rm)[route.Prefix.String()]; !strings.HasPrefix(got, errBackendReplyTimeout.Error()) {
				t.Errorf("skip reason after the BFD change = %q, want that VPP did not answer", got)
			}

			if err := resend(rm); err != nil {
				t.Fatalf("resend to a silent VPP: %v", err)
			}
			setMute(rm, backend, false)
			if err := resend(rm); err != nil {
				t.Fatalf("resend to a healthy VPP: %v", err)
			}
			if got := lastNextHops(t, rm, backend); !slices.Equal(got, []string{healthy}) {
				t.Errorf("VPP took the route with next hops %v, want only %s: BFD holds %s down", got, healthy, held)
			}
			if len(svc.handles) != 1 {
				t.Fatalf("static asked BFD for %d sessions, want 1", len(svc.handles))
			}
			if left := skippedReasons(rm); len(left) != 0 {
				t.Errorf("still skipped after VPP took the route: %v", left)
			}

			handle.ch <- bfdapi.StateChange{Key: handle.key, State: bfdapi.StateUp, When: time.Now()}
			awaitNextHop(t, rm, key, "active after BFD Up", func(n nhState) bool { return n.active })
			if got := lastNextHops(t, rm, backend); !slices.Equal(got, []string{held, healthy}) {
				t.Errorf("after BFD Up VPP took next hops %v, want both", got)
			}
		})
	}
}

// VALIDATES: VPP reconnects without a restart and leaves the route unanswered,
// so Ze does not know if VPP has it. When BFD then takes out the only next hop,
// static withdraws the route from VPP.
// PREVENTS: VPP forwarding to a dead next hop until the next commit, because
// static thinks that nothing is installed.
func TestStaticBFDDownWithdrawsARouteVPPDidNotConfirm(t *testing.T) {
	route := lnsRoute("10.0.0.0/24")
	route.NextHops[0].BFDEnabled = true
	route.NextHops[0].BFDProfile = "fast"
	key := routeKey{table: route.Table, prefix: route.Prefix}
	backend := &muteBackend{}
	svc := &stopTestBFDService{}
	rm := openOnVPP(t, backend, svc, route)
	defer rm.shutdown()
	reports := newReportRig(t, rm)

	setMute(rm, backend, true)
	rm.reinstallAfterVPPRestart()
	setMute(rm, backend, false)
	rm.mu.Lock()
	kept := rm.routes[key] != nil
	rm.mu.Unlock()
	if !kept {
		t.Fatal("the reconnect dropped the state of a route VPP did not confirm")
	}
	handle := svc.handles[0]
	handle.ch <- bfdapi.StateChange{Key: handle.key, State: bfdapi.StateDown, When: time.Now()}
	awaitNextHop(t, rm, key, "inactive after BFD Down", func(n nhState) bool { return !n.active })

	rm.mu.Lock()
	removed := len(backend.removed)
	rm.mu.Unlock()
	if removed != 1 {
		t.Errorf("VPP received %d removals, want 1", removed)
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after VPP confirmed the removal")
	}
}

// VALIDATES: after a reconnect to a silent VPP, the one route static asked for
// says that VPP did not answer, the others say that Ze did not send them, and
// each has one row in show rib static. The next reconnect sends each route once.
// PREVENTS: a list of skipped routes in which none is the one VPP was asked
// for, because a second attempt replaced its reason.
func TestStaticReconnectKeepsTheReasonOfTheRouteAsked(t *testing.T) {
	routes := []staticRoute{lnsRoute("10.0.0.0/24"), lnsRoute("10.0.1.0/24"), lnsRoute("10.0.2.0/24")}
	backend := &muteBackend{}
	rm := openOnVPP(t, backend, nil, routes...)
	reports := newReportRig(t, rm)

	backend.mute = true
	backend.asked = 0
	rm.reinstallAfterVPPRestart()
	if backend.asked != 1 {
		t.Errorf("the reconnect sent %d requests to a silent VPP, want 1", backend.asked)
	}
	unanswered, notAsked := 0, 0
	for _, reason := range skippedReasons(rm) {
		if strings.HasPrefix(reason, errBackendReplyTimeout.Error()) {
			unanswered++
		}
		if reason == errBackendNotAsked.Error() {
			notAsked++
		}
	}
	if unanswered != 1 {
		t.Errorf("%d routes say that VPP did not answer for them, want 1", unanswered)
	}
	if notAsked != 2 {
		t.Errorf("%d routes say that Ze did not send them, want 2", notAsked)
	}
	rows := rm.ribRows(&ribrows.Query{})
	if len(rows) != len(routes) {
		t.Errorf("show rib static answers %d rows, want one for each of %d routes", len(rows), len(routes))
	}
	for i := range rows {
		if !rowSkipped(&rows[i]) {
			t.Errorf("the row of %s is not marked skipped", rows[i].Prefix)
		}
		if rows[i].Selected {
			t.Errorf("the row of %s is selected, and VPP did not confirm it", rows[i].Prefix)
		}
	}

	backend.mute = false
	backend.asked = 0
	rm.reinstallAfterVPPRestart()
	if backend.asked != len(routes) {
		t.Errorf("the healthy reconnect sent %d requests, want %d", backend.asked, len(routes))
	}
	if left := skippedReasons(rm); len(left) != 0 {
		t.Errorf("still skipped: %v", left)
	}
	if _, active := reports.timeoutWarning(); active {
		t.Error("the warning is still active after VPP took every route")
	}
}

// VALIDATES: the log says that VPP confirmed the routes when it did. When the
// interface backend changes first, the warning goes away and the log does not
// say so. Each case sends the daemon one raise and one clear.
// PREVENTS: a log line that tells the operator VPP is clean while it can still
// have the routes.
func TestStaticLogsAConfirmationOnlyWhenVPPConfirmed(t *testing.T) {
	const confirmed = "VPP confirmed every static route"
	routes := []staticRoute{lnsRoute("10.0.0.0/24")}
	for _, tc := range []struct {
		name      string
		dataPlane string
		want      bool
	}{
		{"VPP takes the route", dataPlaneVPP, true},
		{"the interface backend changes", dataPlaneKernel, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sink bytes.Buffer
			previous := logger()
			t.Cleanup(func() { setLogger(previous) })
			setLogger(slog.New(slog.NewTextHandler(&sink, nil)))

			vpp := &muteBackend{mute: true}
			rm := newRouteManager(nil)
			rm.setBackendOpener(func(plane string) (routeBackend, error) {
				if plane == dataPlaneVPP {
					return vpp, nil
				}
				return &muteBackend{}, nil
			})
			reports := newReportRig(t, rm)
			if err := rm.applyRoutesForDataPlane(routes, dataPlaneVPP); err != nil {
				t.Fatalf("applyRoutesForDataPlane: %v", err)
			}
			if _, active := reports.timeoutWarning(); !active {
				t.Fatalf("no active warning %s while VPP is silent", doctorCodeVPPTimeout)
			}

			vpp.mute = !tc.want
			if err := rm.applyRoutesForDataPlane(routes, tc.dataPlane); err != nil {
				t.Fatalf("applyRoutesForDataPlane: %v", err)
			}
			if _, active := reports.timeoutWarning(); active {
				t.Error("the warning is still active")
			}
			if got := reports.reports(); got != 2 {
				t.Errorf("%d reports reached the daemon, want a raise and a clear", got)
			}
			if got := strings.Contains(sink.String(), confirmed); got != tc.want {
				t.Errorf("the log says %q: %v, want %v; log:\n%s", confirmed, got, tc.want, sink.String())
			}
		})
	}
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
