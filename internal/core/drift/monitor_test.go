// Design: docs/architecture/diagnostics/production-diagnostics.md -- background dataplane drift monitor
// Related: monitor.go -- the worker these tests drive through a manual clock

package drift

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// awaitLimit bounds a wait for the worker goroutine. It is reached only when
// the awaited event never comes.
const awaitLimit = 10 * time.Second

// manualClock hands each timer the worker arms to the test, which fires it. An
// armed timer is also the fence of the sweep before it: the worker arms the
// next one only when that sweep has published.
type manualClock struct {
	clock.RealClock
	mu    sync.Mutex
	now   time.Time
	armed chan *manualTimer
}

type manualTimer struct {
	interval time.Duration
	c        chan time.Time
	stopped  atomic.Bool
}

func (t *manualTimer) Stop() bool               { return !t.stopped.Swap(true) }
func (t *manualTimer) Reset(time.Duration) bool { panic("BUG: the monitor arms a new timer") }
func (t *manualTimer) C() <-chan time.Time      { return t.c }

func newManualClock() *manualClock {
	return &manualClock{now: time.Unix(1_800_000_000, 0), armed: make(chan *manualTimer, 16)}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) NewTimer(d time.Duration) clock.Timer {
	timer := &manualTimer{interval: d, c: make(chan time.Time, 1)}
	c.armed <- timer
	return timer
}

// await answers the next timer the worker arms, and requires its interval.
func (c *manualClock) await(t *testing.T, want time.Duration) *manualTimer {
	t.Helper()
	select {
	case timer := <-c.armed:
		if timer.interval != want {
			t.Fatalf("worker armed %v, want %v", timer.interval, want)
		}
		return timer
	case <-time.After(awaitLimit):
		t.Fatalf("worker armed no timer, want one of %v", want)
		return nil
	}
}

// fire moves the clock to the deadline of timer and delivers it.
func (c *manualClock) fire(timer *manualTimer) {
	c.mu.Lock()
	c.now = c.now.Add(timer.interval)
	now := c.now
	c.mu.Unlock()
	timer.c <- now
}

// sweep fires timer, waits until the sweep has published, and answers the next
// timer.
func (c *manualClock) sweep(t *testing.T, timer *manualTimer) *manualTimer {
	t.Helper()
	c.fire(timer)
	return c.await(t, timer.interval)
}

// startInterval is the sweep interval of a monitor startMonitor answers.
const startInterval = 300 * time.Second

// startMonitor answers a monitor that runs on a manual clock with its first
// timer, and a registry the monitor publishes to.
func startMonitor(t *testing.T) (*monitorState, *manualClock, *manualTimer, *metrics.PrometheusRegistry) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	clk := newManualClock()
	m := newMonitor(clk)
	reg := metrics.NewPrometheusRegistry()
	m.setMetricsRegistry(reg)
	m.setInterval(startInterval)
	m.start()
	t.Cleanup(m.stop)
	timer := clk.await(t, startInterval)
	// setInterval left a wake-up. The worker can arm its first timer before it takes
	// that one, so a test that counts wake-ups waits until it is gone.
	deadline := time.After(awaitLimit)
	for len(m.wake) != 0 {
		select {
		case <-deadline:
			t.Fatal("the worker did not take the wake-up of its first interval")
		default:
			runtime.Gosched()
		}
	}
	return m, clk, timer, reg
}

// registerAnswer registers subsystem with a checker that answers the stored
// report.
func registerAnswer(t *testing.T, subsystem string) (answer *atomic.Pointer[Report], unregister func()) {
	t.Helper()
	answer = new(atomic.Pointer[Report])
	answer.Store(&Report{Status: StatusClean})
	unregister = Register(subsystem, func(context.Context) Report { return *answer.Load() })
	t.Cleanup(unregister)
	return answer, unregister
}

func driftWarnings() []report.Issue {
	return slices.DeleteFunc(report.Warnings(), func(issue report.Issue) bool { return issue.Source != reportSource })
}

func requireWarningCount(t *testing.T, want int, when string) {
	t.Helper()
	if got := driftWarnings(); len(got) != want {
		t.Fatalf("%s: drift warnings = %+v, want %d", when, got, want)
	}
}

func scrape(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	return rec.Body.String()
}

func requireSeries(t *testing.T, reg *metrics.PrometheusRegistry, when string, lines ...string) {
	t.Helper()
	body := scrape(t, reg)
	for _, line := range lines {
		if !strings.Contains(body, line+"\n") {
			t.Fatalf("%s: scrape has no line %q:\n%s", when, line, body)
		}
	}
}

func requireNoSeries(t *testing.T, reg *metrics.PrometheusRegistry, when, series string) {
	t.Helper()
	if body := scrape(t, reg); strings.Contains(body, series) {
		t.Fatalf("%s: scrape still has %q:\n%s", when, series, body)
	}
}

// VALIDATES: AC-1, AC-2 -- a subsystem that goes clean, drifted, unavailable,
// error, clean raises one warning, keeps it while nobody can read the
// dataplane, and clears it on clean; the differences keep their value, and the
// state says unavailable or unreadable, for a sweep that measured nothing; each
// sweep counts one check by result.
// PREVENTS: a false 0 or a false clean over an unreadable dataplane, and a failed
// read clearing a real warning. Red when sweep publishes 0 or clean, or clears,
// for StatusUnavailable or StatusError.
func TestDriftMonitorTransitionsAndNoFalseZero(t *testing.T) {
	answer, _ := registerAnswer(t, "mon-fib")
	_, clk, timer, reg := startMonitor(t)
	findings := differencesSeries("mon-fib")

	requireState(t, reg, "before the first sweep", "mon-fib", "not-checked")

	timer = clk.sweep(t, timer)
	requireState(t, reg, "clean", "mon-fib", "clean")
	requireSeries(t, reg, "clean", findings+" 0")
	requireWarningCount(t, 0, "clean")

	answer.Store(&Report{Status: StatusDrifted, Checked: 9, Drifted: 3})
	timer = clk.sweep(t, timer)
	requireState(t, reg, "drifted", "mon-fib", "drifted")
	requireSeries(t, reg, "drifted", findings+" 3")
	requireWarningCount(t, 1, "drifted")
	first := driftWarnings()[0]
	if first.Code != CodeDoctorDataplaneDrift || first.Subject != "mon-fib" || first.Fix != "ze show system drift" {
		t.Fatalf("warning = %+v, want code %s, subject mon-fib, fix ze show system drift", first, CodeDoctorDataplaneDrift)
	}

	// The number of checked objects moves on a live router and is no change of
	// the drift, so the warning is not written again.
	answer.Store(&Report{Status: StatusDrifted, Checked: 10, Drifted: 3})
	timer = clk.sweep(t, timer)
	if same := driftWarnings()[0]; !same.Updated.Equal(first.Updated) {
		t.Fatalf("unchanged drift refreshed the warning at %v, first raised at %v", same.Updated, first.Updated)
	}

	answer.Store(&Report{Status: StatusDrifted, Checked: 10, Drifted: 5})
	timer = clk.sweep(t, timer)
	requireWarningCount(t, 1, "drifted more")
	if changed := driftWarnings()[0]; !strings.Contains(changed.Message, "5 finding(s)") {
		t.Fatalf("warning message = %q, want the new count 5", changed.Message)
	}

	for _, unread := range []struct {
		status Status
		state  string
	}{
		{StatusUnavailable, "unavailable"},
		{StatusError, "unreadable"},
	} {
		when := string(unread.status)
		answer.Store(&Report{Status: unread.status})
		timer = clk.sweep(t, timer)
		requireState(t, reg, when, "mon-fib", unread.state)
		requireSeries(t, reg, when, findings+" 5")
		requireWarningCount(t, 1, when)
	}

	answer.Store(&Report{Status: StatusClean})
	clk.sweep(t, timer)
	requireState(t, reg, "clean again", "mon-fib", "clean")
	requireSeries(t, reg, "clean again", findings+" 0")
	requireChecks(t, reg, "clean again", "mon-fib", "2", "3", "1", "1")
	requireWarningCount(t, 0, "clean again")
}

// VALIDATES: AC-1 -- a drifted report that counts nothing still publishes a
// gauge above zero.
// PREVENTS: a plugin that sets the status alone showing as 0 findings. Red when
// findingCount answers r.Drifted.
func TestDriftMonitorUncountedDriftIsNotZero(t *testing.T) {
	answer, _ := registerAnswer(t, "mon-uncounted")
	_, clk, timer, reg := startMonitor(t)

	answer.Store(&Report{Status: StatusDrifted})
	clk.sweep(t, timer)
	requireState(t, reg, "uncounted drift", "mon-uncounted", "drifted")
	requireSeries(t, reg, "uncounted drift", differencesSeries("mon-uncounted")+" 1")
}

// VALIDATES: AC-2 -- a subsystem that is undeclared for less than ten minutes
// keeps its warning and its number, with the state unreadable; past ten minutes
// the warning and every series go; a subsystem that comes back in between starts
// the count again.
// PREVENTS: a plugin restart clearing a real warning or looking clean, and a
// removed plugin leaving either for ever. Red when expireAbsent or follow clears
// at once, or never.
func TestDriftMonitorAbsentSubsystem(t *testing.T) {
	answer, unregister := registerAnswer(t, "mon-absent")
	_, clk, timer, reg := startMonitor(t)
	drifted := &Report{Status: StatusDrifted, Drifted: 2}

	answer.Store(drifted)
	timer = clk.sweep(t, timer)
	requireWarningCount(t, 1, "drifted")

	unregister()
	timer = clk.sweep(t, timer) // absent since now
	requireState(t, reg, "absent", "mon-absent", "unreadable")
	requireSeries(t, reg, "absent", differencesSeries("mon-absent")+" 2")
	timer = clk.sweep(t, timer) // absent for 300 s
	requireWarningCount(t, 1, "absent for 300 s")

	back, unregisterAgain := registerAnswer(t, "mon-absent")
	back.Store(&Report{Status: StatusUnavailable})
	timer = clk.sweep(t, timer)
	requireState(t, reg, "came back", "mon-absent", "unavailable")
	unregisterAgain()
	timer = clk.sweep(t, timer) // absent since now, again
	timer = clk.sweep(t, timer) // absent for 300 s
	requireWarningCount(t, 1, "absent for 300 s after it came back")

	clk.sweep(t, timer) // absent for 600 s
	requireWarningCount(t, 0, "absent for 600 s")
	requireNoSeries(t, reg, "absent for 600 s", `"mon-absent"`)
}

// VALIDATES: a plugin cannot choose a metric label: an unknown status counts as
// unreadable, and a report under a name nobody declared is not published.
// PREVENTS: metric series and warnings growing with the text a plugin sends.
// Red when sweep uses r.Status, or skips the check of the declared names.
func TestDriftMonitorBoundsPluginText(t *testing.T) {
	t.Cleanup(RegisterRemoteLister(func() []string { return []string{"mon-remote"} }))
	t.Cleanup(RegisterRemoteCollector(func(context.Context, string) []Report {
		return []Report{
			{Subsystem: "mon-remote", Status: "sideways"},
			{Subsystem: "mon-invented", Status: StatusDrifted, Drifted: 1},
		}
	}))
	_, clk, timer, reg := startMonitor(t)

	clk.sweep(t, timer)
	requireState(t, reg, "unknown status", "mon-remote", "unreadable")
	requireChecks(t, reg, "unknown status", "mon-remote", "0", "0", "0", "1")
	requireNoSeries(t, reg, "unknown status", "sideways")
	requireNoSeries(t, reg, "undeclared name", "mon-invented")
	requireWarningCount(t, 0, "undeclared name")
}

// VALIDATES: AC-6 -- a new interval replaces the running wait, the same interval
// leaves it alone, zero stops the sweeps and withdraws the warning and the
// numbers, with the state not-configured, and a later interval starts them again
// from 0.
// PREVENTS: an unrelated reload restarting the wait, and a warning or a number
// that nothing can correct once sweeps are off. Red when setInterval always wakes
// the worker, withdraw is not called, or the numbers stay with sweeps off.
func TestDriftMonitorIntervalChanges(t *testing.T) {
	answer, _ := registerAnswer(t, "mon-interval")
	m, clk, timer, reg := startMonitor(t)

	m.setInterval(300 * time.Second)
	if len(m.wake) != 0 {
		t.Fatal("the interval already set woke the worker")
	}

	m.setInterval(60 * time.Second)
	replaced := clk.await(t, 60*time.Second)
	if !timer.stopped.Load() {
		t.Fatal("the wait of the old interval still runs")
	}

	answer.Store(&Report{Status: StatusDrifted, Drifted: 1})
	replaced = clk.sweep(t, replaced)
	requireWarningCount(t, 1, "drifted")
	requireState(t, reg, "drifted", "mon-interval", "drifted")
	requireSeries(t, reg, "drifted", differencesSeries("mon-interval")+" 1")
	requireChecks(t, reg, "drifted", "mon-interval", "0", "1", "0", "0")

	// The worker reads the newest interval alone, so the test waits until it
	// has seen zero: that is when it stops the timer, after it withdrew the
	// numbers and before it withdraws the warning. The next armed timer then
	// shows that the withdrawal of the warning is complete.
	m.setInterval(0)
	deadline := time.After(awaitLimit)
	for !replaced.stopped.Load() {
		select {
		case <-deadline:
			t.Fatal("interval 0 did not stop the running wait")
		default:
		}
	}
	requireState(t, reg, "sweeps off", "mon-interval", "not-configured")
	requireNoNumbers(t, reg, "sweeps off", "mon-interval")

	m.setInterval(120 * time.Second)
	timer = clk.await(t, 120*time.Second)
	requireWarningCount(t, 0, "sweeps off and on")
	requireState(t, reg, "sweeps off and on", "mon-interval", "not-checked")
	requireSeries(t, reg, "sweeps off and on", differencesSeries("mon-interval")+" 0")
	requireChecks(t, reg, "sweeps off and on", "mon-interval", "0", "0", "0", "0")

	clk.sweep(t, timer)
	requireWarningCount(t, 1, "sweeps on again")
	requireSeries(t, reg, "sweeps on again", differencesSeries("mon-interval")+" 1")
}

// VALIDATES: Interval tells "nobody set it" from "set to zero".
// PREVENTS: a hub that forgot SetInterval reading as an operator who turned the
// sweeps off. Red when currentInterval answers true for intervalUnset.
func TestDriftMonitorIntervalUnsetIsNotZero(t *testing.T) {
	m := newMonitor(newManualClock())
	if got, set := m.currentInterval(); set {
		t.Fatalf("a new monitor answers interval %v as set", got)
	}
	m.setInterval(0)
	if got, set := m.currentInterval(); !set || got != 0 {
		t.Fatalf("after setInterval(0): %v, %v, want 0, true", got, set)
	}
}

// VALIDATES: the next sweep publishes to the registry installed last, and a nil
// registry stops the publication while warnings continue.
// PREVENTS: series written to a registry nobody serves. Red when the monitor
// keeps the handles of its first registry.
func TestDriftMonitorRegistryReplaced(t *testing.T) {
	answer, _ := registerAnswer(t, "mon-registry")
	m, clk, timer, _ := startMonitor(t)
	timer = clk.sweep(t, timer)

	second := metrics.NewPrometheusRegistry()
	m.setMetricsRegistry(second)
	answer.Store(&Report{Status: StatusDrifted, Drifted: 4})
	timer = clk.sweep(t, timer)
	requireSeries(t, second, "second registry", differencesSeries("mon-registry")+" 4")
	requireChecks(t, second, "second registry", "mon-registry", "0", "1", "0", "0")

	m.setMetricsRegistry(nil)
	answer.Store(&Report{Status: StatusDrifted, Drifted: 6})
	clk.sweep(t, timer)
	requireSeries(t, second, "no registry", differencesSeries("mon-registry")+" 4")
	requireChecks(t, second, "no registry", "mon-registry", "0", "1", "0", "0")
	if got := driftWarnings(); len(got) != 1 || !strings.Contains(got[0].Message, "6 finding(s)") {
		t.Fatalf("warnings without a registry = %+v, want one with 6 findings", got)
	}
}

// VALIDATES: stop cancels a sweep in flight, waits for it, and the sweep
// publishes nothing.
// PREVENTS: a shutdown that hangs on a slow plugin, or a warning made from a
// canceled read. Red when sweep runs on its own context, or publishes without
// reading ctx.Err.
func TestDriftMonitorStopCancelsSweep(t *testing.T) {
	entered := make(chan struct{})
	t.Cleanup(Register("mon-slow", func(ctx context.Context) Report {
		close(entered)
		<-ctx.Done()
		return Report{Status: StatusDrifted, Drifted: 1}
	}))
	m, clk, timer, reg := startMonitor(t)

	clk.fire(timer)
	select {
	case <-entered:
	case <-time.After(awaitLimit):
		t.Fatal("the sweep never called the checker")
	}
	began := time.Now()
	m.stop()
	// Well below CheckTimeout, which ends the check of a sweep that stop did not cancel.
	if took := time.Since(began); took >= 5*time.Second {
		t.Fatalf("stop took %v, so it waited for the check timeout and did not cancel", took)
	}
	requireWarningCount(t, 0, "stopped sweep")
	// The series are there since the start, and hold what they held before a check.
	requireState(t, reg, "stopped sweep", "mon-slow", "not-checked")
	requireSeries(t, reg, "stopped sweep", differencesSeries("mon-slow")+" 0")
	requireChecks(t, reg, "stopped sweep", "mon-slow", "0", "0", "0", "0")
}

// VALIDATES: start, stop, setInterval and setMetricsRegistry are safe together
// and idempotent, and stop joins the worker.
// PREVENTS: a data race or a second worker. Run with -race: the last read of the
// worker's map is a race unless stop joined it. Red when start ignores
// m.cancel, or stop does not wait on done.
func TestDriftMonitorLifecycleRace(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	registerAnswer(t, "mon-race")
	m := newMonitor(clock.RealClock{})

	var wg sync.WaitGroup
	for worker := range 4 {
		wg.Go(func() {
			for round := range 50 {
				m.start()
				m.start()
				m.setInterval(time.Duration((worker+round)%3) * time.Microsecond)
				m.setMetricsRegistry(metrics.NewPrometheusRegistry())
				m.setMetricsRegistry(nil)
				m.stop()
				m.stop()
			}
		})
	}
	wg.Wait()
	m.stop()

	if m.cancel != nil {
		t.Fatal("the monitor still holds a worker after the last stop")
	}
	if len(m.warned) != 0 {
		t.Fatalf("a clean subsystem left warnings: %v", m.warned)
	}
}

// VALIDATES: the code of the monitor's warnings is described and is a declared
// event code, as the doctor-coverage gate requires.
// PREVENTS: a raise that ze show diagnostic cannot describe. Red when
// register.go drops RegisterEventCode.
func TestDriftEventCodeRegistered(t *testing.T) {
	if !slices.Contains(diagnostic.EventCodes(), CodeDoctorDataplaneDrift) {
		t.Fatalf("event codes do not hold %s", CodeDoctorDataplaneDrift)
	}
	// RegisterEventCode refuses a code without metadata, so this proves
	// diagnostic.Register too.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorDataplaneDrift}); err != nil {
		t.Fatalf("the code has no metadata: %v", err)
	}
}

// VALIDATES: SetInterval(0) cancels an in-flight sweep immediately, suppresses
// its findings/metrics, and transitions declared dataplanes to not-configured.
// PREVENTS: a long sweep (such as VPP) finishing after drift-interval 0 and
// flashing stale warnings/metrics for the window before withdraw runs.
func TestDriftMonitorSetIntervalZeroCancelsInFlightSweep(t *testing.T) {
	entered := make(chan struct{})
	canceled := make(chan struct{})
	t.Cleanup(Register("mon-cancel-zero", func(ctx context.Context) Report {
		close(entered)
		<-ctx.Done()
		close(canceled)
		return Report{Status: StatusDrifted, Drifted: 1}
	}))
	m, clk, timer, reg := startMonitor(t)

	clk.fire(timer)
	select {
	case <-entered:
	case <-time.After(awaitLimit):
		t.Fatal("the sweep never called the checker")
	}

	began := time.Now()
	m.setInterval(0)
	select {
	case <-canceled:
	case <-time.After(awaitLimit):
		t.Fatal("SetInterval(0) did not cancel the in-flight sweep")
	}
	if took := time.Since(began); took >= 5*time.Second {
		t.Fatalf("SetInterval(0) took %v to cancel the sweep", took)
	}

	awaitOnlyState(t, reg, "mon-cancel-zero", "not-configured")
	requireNoNumbers(t, reg, "interval 0", "mon-cancel-zero")
	requireWarningCount(t, 0, "interval 0 after canceled sweep")
}

// VALIDATES: a subsystem declared while CheckAll is in progress is accepted
// by the completing sweep rather than dropped until the next interval.
// PREVENTS: sweep reusing pre-CheckAll readDataplaneNames and discarding live findings.
func TestDriftMonitorSweepAcceptsSubsystemAddedDuringCheckAll(t *testing.T) {
	const late = "mon-late"
	plugins := newPluginSide(t, Report{Status: StatusClean})
	plugins.set([]string{"mon-base"}, []string{"mon-base"})

	var collectorMu sync.Mutex
	t.Cleanup(RegisterRemoteCollector(func(context.Context, string) []Report {
		collectorMu.Lock()
		defer collectorMu.Unlock()
		plugins.set([]string{"mon-base", late}, []string{"mon-base", late})
		return []Report{
			{Subsystem: "mon-base", Status: StatusClean},
			{Subsystem: late, Status: StatusDrifted, Checked: 1, Drifted: 1},
		}
	}))

	_, clk, timer, reg := startMonitor(t)
	timer = clk.sweep(t, timer)
	_ = timer

	requireState(t, reg, "late subsystem added during CheckAll", late, "drifted")
	requireSeries(t, reg, "late subsystem added during CheckAll", differencesSeries(late)+" 1")
	requireChecks(t, reg, "late subsystem added during CheckAll", late, "0", "1", "0", "0")
	requireWarningCount(t, 1, "late subsystem drifted")
}

type spyRegistry struct {
	*metrics.PrometheusRegistry
	mu        sync.Mutex
	stateSets []string
}

type spyGaugeVec struct {
	metrics.GaugeVec
	reg    *spyRegistry
	metric string
}

type spyGauge struct {
	metrics.Gauge
	reg    *spyRegistry
	metric string
	labels []string
}

func (r *spyRegistry) GaugeVec(name, help string, labelNames []string) metrics.GaugeVec {
	return &spyGaugeVec{
		GaugeVec: r.PrometheusRegistry.GaugeVec(name, help, labelNames),
		reg:      r,
		metric:   name,
	}
}

func (v *spyGaugeVec) With(labelValues ...string) metrics.Gauge {
	return &spyGauge{
		Gauge:  v.GaugeVec.With(labelValues...),
		reg:    v.reg,
		metric: v.metric,
		labels: slices.Clone(labelValues),
	}
}

func (g *spyGauge) Set(val float64) {
	if g.metric == "ze_dataplane_state" && val == 1 && len(g.labels) == 3 {
		g.reg.mu.Lock()
		g.reg.stateSets = append(g.reg.stateSets, g.labels[0]+"="+g.labels[2])
		g.reg.mu.Unlock()
	}
	g.Gauge.Set(val)
}

// VALIDATES: a configured subsystem removed while CheckAll runs is deleted cleanly
// at the end of the sweep and never transitions through state="unreadable".
// PREVENTS: spurious unreadable state flashes when a plugin is deconfigured mid-sweep.
func TestDriftMonitorSweepDoesNotFlashUnreadableForRemovedSubsystem(t *testing.T) {
	const stay = "mon-stay"
	const gone = "mon-gone"

	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	plugins := newPluginSide(t, Report{Status: StatusClean})
	plugins.set([]string{stay, gone}, []string{stay, gone})

	t.Cleanup(RegisterRemoteCollector(func(context.Context, string) []Report {
		plugins.set([]string{stay}, []string{stay})
		return []Report{{Subsystem: stay, Status: StatusClean}}
	}))

	clk := newManualClock()
	m := newMonitor(clk)
	spy := &spyRegistry{PrometheusRegistry: metrics.NewPrometheusRegistry()}
	m.setMetricsRegistry(spy)
	m.setInterval(startInterval)
	m.start()
	t.Cleanup(m.stop)
	timer := clk.await(t, startInterval)
	awaitCondition(t, "initial series present", func() bool {
		body := scrape(t, spy.PrometheusRegistry)
		return strings.Contains(body, stateSeries(gone, "not-checked")+" 1\n")
	})

	timer = clk.sweep(t, timer)
	_ = timer

	requireNoSeries(t, spy.PrometheusRegistry, "removed subsystem gone", `"`+gone+`"`)
	spy.mu.Lock()
	sets := slices.Clone(spy.stateSets)
	spy.mu.Unlock()
	if slices.Contains(sets, gone+"=unreadable") {
		t.Fatalf("removed subsystem flashed unreadable: state transitions = %v", sets)
	}
}

// VALIDATES: a subsystem that first appears after CheckAll snapshots (not in
// before, present in after, absent from reports) remains not-checked rather
// than being marked unreadable.
func TestDriftMonitorSweepKeepsNotCheckedForUnqueriedNewSubsystem(t *testing.T) {
	const stay = "mon-stay-2"
	const addedAfter = "mon-added-after"

	plugins := newPluginSide(t, Report{Status: StatusClean})
	plugins.set([]string{stay}, []string{stay})

	t.Cleanup(RegisterRemoteCollector(func(context.Context, string) []Report {
		plugins.set([]string{stay, addedAfter}, []string{stay, addedAfter})
		return []Report{{Subsystem: stay, Status: StatusClean}}
	}))

	_, clk, timer, reg := startMonitor(t)
	timer = clk.sweep(t, timer)
	_ = timer

	requireState(t, reg, "unqueried new subsystem stays not-checked", addedAfter, "not-checked")
}
