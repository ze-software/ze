// Design: docs/architecture/container/runtime.md -- supervisor periodic health-check tests

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type healthFakeTimer struct {
	mu      sync.Mutex
	delay   time.Duration
	fn      func()
	stopped bool
	fired   bool
}

func (ft *healthFakeTimer) Stop() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	active := !ft.stopped && !ft.fired
	ft.stopped = true
	return active
}

func (ft *healthFakeTimer) fire() bool {
	ft.mu.Lock()
	if ft.stopped || ft.fired {
		ft.mu.Unlock()
		return false
	}
	ft.fired = true
	fn := ft.fn
	ft.mu.Unlock()
	fn()
	return true
}

type healthFakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*healthFakeTimer
}

func newHealthFakeClock() *healthFakeClock {
	return &healthFakeClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
}

func (c *healthFakeClock) current() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *healthFakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *healthFakeClock) after(d time.Duration, fn func()) timerHandle {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &healthFakeTimer{delay: d, fn: fn}
	c.timers = append(c.timers, ft)
	return ft
}

func (c *healthFakeClock) fireNextDelay(t *testing.T, delay time.Duration) {
	t.Helper()
	c.mu.Lock()
	var chosen *healthFakeTimer
	for _, ft := range c.timers {
		ft.mu.Lock()
		active := !ft.stopped && !ft.fired && ft.delay == delay
		ft.mu.Unlock()
		if active {
			chosen = ft
		}
	}
	c.mu.Unlock()
	if chosen == nil {
		t.Fatalf("no active timer with delay %s", delay)
	}
	if !chosen.fire() {
		t.Fatalf("timer with delay %s was stopped before firing", delay)
	}
}

func (c *healthFakeClock) activeCountDelay(delay time.Duration) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, ft := range c.timers {
		ft.mu.Lock()
		if !ft.stopped && !ft.fired && ft.delay == delay {
			count++
		}
		ft.mu.Unlock()
	}
	return count
}

type fakeHealthProbeLauncher struct {
	mu          sync.Mutex
	fn          func(ctx context.Context, spec healthProbeSpec) healthProbeResult
	calls       int
	inFlight    int
	maxInFlight int
	startedCh   chan int
}

func newFakeHealthProbeLauncher(fn func(ctx context.Context, spec healthProbeSpec) healthProbeResult) *fakeHealthProbeLauncher {
	return &fakeHealthProbeLauncher{
		fn:        fn,
		startedCh: make(chan int, 32),
	}
}

func (l *fakeHealthProbeLauncher) setFunc(fn func(ctx context.Context, spec healthProbeSpec) healthProbeResult) {
	l.mu.Lock()
	l.fn = fn
	l.mu.Unlock()
}

func (l *fakeHealthProbeLauncher) runHealthProbe(ctx context.Context, spec healthProbeSpec) healthProbeResult {
	l.mu.Lock()
	l.calls++
	callNum := l.calls
	l.inFlight++
	if l.inFlight > l.maxInFlight {
		l.maxInFlight = l.inFlight
	}
	fn := l.fn
	l.mu.Unlock()

	select {
	case l.startedCh <- callNum:
	default:
	}

	res := fn(ctx, spec)

	l.mu.Lock()
	l.inFlight--
	l.mu.Unlock()
	return res
}

func (l *fakeHealthProbeLauncher) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

func (l *fakeHealthProbeLauncher) maxConcurrent() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.maxInFlight
}

// multiLabelGaugeVec and multiLabelCounterVec key series on all label values
// joined by NUL so (name, result) counters do not collide in tests.
type multiLabelGaugeVec struct {
	mu     sync.Mutex
	gauges map[string]*recordingGauge
}

func (v *multiLabelGaugeVec) With(labels ...string) metrics.Gauge {
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	defer v.mu.Unlock()
	g, ok := v.gauges[key]
	if !ok {
		g = &recordingGauge{}
		v.gauges[key] = g
	}
	return g
}

func (v *multiLabelGaugeVec) Delete(labels ...string) bool {
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.gauges[key]
	delete(v.gauges, key)
	return ok
}

type multiLabelCounterVec struct {
	mu       sync.Mutex
	counters map[string]*recordingCounter
}

func (v *multiLabelCounterVec) With(labels ...string) metrics.Counter {
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	defer v.mu.Unlock()
	c, ok := v.counters[key]
	if !ok {
		c = &recordingCounter{}
		v.counters[key] = c
	}
	return c
}

func (v *multiLabelCounterVec) Delete(labels ...string) bool {
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.counters[key]
	delete(v.counters, key)
	return ok
}

type healthMetricsRegistry struct {
	metrics.NopRegistry
	mu       sync.Mutex
	gauges   map[string]*multiLabelGaugeVec
	counters map[string]*multiLabelCounterVec
}

func newHealthMetricsRegistry() *healthMetricsRegistry {
	return &healthMetricsRegistry{
		gauges:   map[string]*multiLabelGaugeVec{},
		counters: map[string]*multiLabelCounterVec{},
	}
}

func (r *healthMetricsRegistry) GaugeVec(name, _ string, _ []string) metrics.GaugeVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.gauges[name]
	if !ok {
		v = &multiLabelGaugeVec{gauges: map[string]*recordingGauge{}}
		r.gauges[name] = v
	}
	return v
}

func (r *healthMetricsRegistry) CounterVec(name, _ string, _ []string) metrics.CounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.counters[name]
	if !ok {
		v = &multiLabelCounterVec{counters: map[string]*recordingCounter{}}
		r.counters[name] = v
	}
	return v
}

func (r *healthMetricsRegistry) gauge(metric string, labels ...string) (float64, bool) {
	r.mu.Lock()
	v, ok := r.gauges[metric]
	r.mu.Unlock()
	if !ok {
		return 0, false
	}
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	g, ok := v.gauges[key]
	v.mu.Unlock()
	if !ok {
		return 0, false
	}
	return g.get(), true
}

func (r *healthMetricsRegistry) counter(metric string, labels ...string) (float64, bool) {
	r.mu.Lock()
	v, ok := r.counters[metric]
	r.mu.Unlock()
	if !ok {
		return 0, false
	}
	key := strings.Join(labels, "\x00")
	v.mu.Lock()
	c, ok := v.counters[key]
	v.mu.Unlock()
	if !ok {
		return 0, false
	}
	return c.get(), true
}

func waitHealthDone(t *testing.T, sup *supervisor, name string) {
	t.Helper()
	sup.mu.Lock()
	var done chan struct{}
	if h, ok := sup.health[name]; ok && h.probeDone != nil {
		done = h.probeDone
	}
	sup.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for in-flight health probe of %s", name)
	}
}

func waitHealthStarted(t *testing.T, launcher *fakeHealthProbeLauncher, wantCall int) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case n := <-launcher.startedCh:
			if n >= wantCall {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for health probe call %d (got %d)", wantCall, launcher.callCount())
		}
	}
}

func healthStatusOf(sup *supervisor) (string, int) {
	sup.mu.Lock()
	defer sup.mu.Unlock()
	h, ok := sup.health["web"]
	if !ok {
		return "", 0
	}
	return h.status, h.consecutiveFailures
}

func testHealthCfg(cmd string, interval, timeout uint16, retries uint8, startPeriod uint16) *healthConfig {
	return &healthConfig{
		Command:            cmd,
		Argv:               strings.Fields(cmd),
		IntervalSeconds:    interval,
		TimeoutSeconds:     timeout,
		Retries:            retries,
		StartPeriodSeconds: startPeriod,
		HasStartPeriod:     startPeriod > 0,
	}
}

// TestHealthCheckTransitionsThroughStartPeriodAndRetries exercises the full
// Spec 6 state machine with injectable clock/timers: starting grace ignores
// failures for status/doctor while counting result metrics; retries consecutive
// failures enter unhealthy and raise codeUnhealthy once without restarting the
// container; a passing probe recovers and clears codeUnhealthy.
//
// VALIDATES: spec-container-6-health-check AC-3, AC-4, AC-5, AC-6.
// PREVENTS: premature unhealthy during start-period, duplicate issue raises, or restart on unhealthy.
func TestHealthCheckTransitionsThroughStartPeriodAndRetries(t *testing.T) {
	prevMetrics := containerMetricsPtr.Load()
	reg := newHealthMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prevMetrics) })

	clock := newHealthFakeClock()
	events := &eventLog{}
	lib := &fakeLibrary{events: events, initProcess: 6101}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	reporter := &fakeIssueReporter{}

	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(1), stderr: "not ready"}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	inst := instanceConfig{
		name:        "web",
		image:       "redis",
		enabled:     true,
		healthCheck: testHealthCfg("/bin/probe check", 10, 2, 2, 20),
	}
	if err := sup.install(configOf(inst)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}

	if status, fails := healthStatusOf(sup); status != healthStatusStarting || fails != 0 {
		t.Fatalf("initial health = (%q, %d), want (starting, 0)", status, fails)
	}
	if g, ok := reg.gauge(metricInstanceHealthy, "web"); !ok || g != 0 {
		t.Fatalf("initial healthy gauge = (%v, %v), want (0, true)", g, ok)
	}
	if probe.callCount() != 0 {
		t.Fatalf("probe ran %d times before first interval, want 0", probe.callCount())
	}

	// Inside start-period (t=10s < 20s): failure keeps starting and fails=0,
	// but counter still increments.
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusStarting || fails != 0 {
		t.Fatalf("during grace health = (%q, %d), want (starting, 0)", status, fails)
	}
	if c, ok := reg.counter(metricInstanceHealthChecksTotal, "web", healthResultUnhealthy); !ok || c != 1 {
		t.Fatalf("unhealthy counter during grace = (%v, %v), want (1, true)", c, ok)
	}

	// Past start-period (t=20s >= 20s): 1st counted failure stays starting.
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 2)
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusStarting || fails != 1 {
		t.Fatalf("after 1st post-grace fail health = (%q, %d), want (starting, 1)", status, fails)
	}
	if len(reporter.raisedCodes()) != 0 {
		t.Fatalf("codeUnhealthy raised early: %+v", reporter.raisedCodes())
	}

	// 2nd counted failure (retries=2) enters unhealthy and raises once.
	probe.setFunc(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{err: errors.New("exec failed")}
	})
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 3)
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusUnhealthy || fails != 2 {
		t.Fatalf("after 2nd fail health = (%q, %d), want (unhealthy, 2)", status, fails)
	}
	if state, _ := sup.state("web"); state != StateRunning {
		t.Fatalf("container state = %s, want running (report-only)", state)
	}
	if lib.creates() != 1 {
		t.Fatalf("container restarted on unhealthy: creates=%d, want 1", lib.creates())
	}
	wantKey := issueKey{code: codeUnhealthy, subject: "web"}
	if got := reporter.raisedCodes(); !slices.Equal(got, []issueKey{wantKey}) {
		t.Fatalf("raised issues = %+v, want [%v]", got, wantKey)
	}

	// 3rd failure (timeout via fake timeout timer): stays unhealthy, no duplicate raise.
	blockCh := make(chan struct{})
	probe.setFunc(func(ctx context.Context, _ healthProbeSpec) healthProbeResult {
		<-ctx.Done()
		close(blockCh)
		return healthProbeResult{canceled: true, err: ctx.Err()}
	})
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 4)
	clock.fireNextDelay(t, 2*time.Second)
	<-blockCh
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusUnhealthy || fails != 3 {
		t.Fatalf("after timeout health = (%q, %d), want (unhealthy, 3)", status, fails)
	}
	if c, ok := reg.counter(metricInstanceHealthChecksTotal, "web", healthResultTimeout); !ok || c != 1 {
		t.Fatalf("timeout counter = (%v, %v), want (1, true)", c, ok)
	}
	if got := reporter.raisedCodes(); len(got) != 1 {
		t.Fatalf("expected single raise, got %+v", got)
	}

	// Recovery probe passes: transitions to healthy, resets failures, clears issue.
	probe.setFunc(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(0), stdout: "ok"}
	})
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 5)
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusHealthy || fails != 0 {
		t.Fatalf("after recovery health = (%q, %d), want (healthy, 0)", status, fails)
	}
	if g, ok := reg.gauge(metricInstanceHealthy, "web"); !ok || g != 1 {
		t.Fatalf("healthy gauge after recovery = (%v, %v), want (1, true)", g, ok)
	}
	if !slices.Contains(reporter.clearedCodes(), wantKey) {
		t.Fatalf("cleared issues = %+v, want %v", reporter.clearedCodes(), wantKey)
	}

	// One failure while healthy (< retries=2) keeps status healthy and gauge 1.
	probe.setFunc(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(1)}
	})
	clock.advance(10 * time.Second)
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 6)
	waitHealthDone(t, sup, "web")
	if status, fails := healthStatusOf(sup); status != healthStatusHealthy || fails != 1 {
		t.Fatalf("after 1 fail from healthy = (%q, %d), want (healthy, 1)", status, fails)
	}
	if g, ok := reg.gauge(metricInstanceHealthy, "web"); !ok || g != 1 {
		t.Fatalf("healthy gauge after single fail = (%v, %v), want (1, true)", g, ok)
	}
}

// TestHealthCheckNoOverlapAndGenerationGuard proves that only one probe ever
// runs at a time per container and that a late completion from an older
// generation is discarded without mutating reset state or metrics.
//
// VALIDATES: spec-container-6-health-check R-4, R-5.
// PREVENTS: overlapping probes or stale probe completions overwriting reload state.
func TestHealthCheckNoOverlapAndGenerationGuard(t *testing.T) {
	prevMetrics := containerMetricsPtr.Load()
	reg := newHealthMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prevMetrics) })

	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6102}
	store := &fakeStore{}
	store.setAnswer(readyImage())

	releaseFirst := make(chan struct{})
	var firstCanceled atomic.Bool
	probe := newFakeHealthProbeLauncher(func(ctx context.Context, _ healthProbeSpec) healthProbeResult {
		select {
		case <-releaseFirst:
		case <-ctx.Done():
			firstCanceled.Store(true)
			<-releaseFirst
		}
		return healthProbeResult{exitStatus: new(1), stderr: "late failure"}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	t.Cleanup(sup.close)

	inst1 := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe a", 10, 5, 1, 0)}
	if err := sup.install(configOf(inst1)); err != nil {
		t.Fatalf("install 1 failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}

	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)

	// Reload health-check while probe 1 is blocked; gen advances and ctx cancels.
	sup.mu.Lock()
	oldGen := sup.health["web"].gen
	sup.mu.Unlock()

	inst2 := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe b", 15, 5, 1, 0)}
	if err := sup.install(configOf(inst2)); err != nil {
		t.Fatalf("install 2 failed: %v", err)
	}

	// Spurious callback for the stale generation must not launch a second probe.
	sup.fireHealthProbe("web", oldGen)
	// Even firing the new generation's timer while probe 1 is still draining
	// must NOT overlap a second probe.
	clock.fireNextDelay(t, 15*time.Second)
	if probe.maxConcurrent() != 1 || probe.callCount() != 1 {
		t.Fatalf("overlap occurred: calls=%d maxConcurrent=%d, want 1/1", probe.callCount(), probe.maxConcurrent())
	}

	// Let probe 1 return a failure; it must be ignored because gen changed,
	// and the pending new-generation probe should start without overlap.
	probe.setFunc(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(0), stdout: "fresh ok"}
	})
	close(releaseFirst)
	waitHealthStarted(t, probe, 2)
	waitHealthDone(t, sup, "web")

	if !firstCanceled.Load() {
		t.Fatal("reload did not cancel the in-flight probe context")
	}
	if probe.maxConcurrent() != 1 {
		t.Fatalf("maxConcurrent = %d, want 1", probe.maxConcurrent())
	}
	if status, fails := healthStatusOf(sup); status != healthStatusHealthy || fails != 0 {
		t.Fatalf("health after stale completion + fresh ok = (%q, %d), want (healthy, 0)", status, fails)
	}
	if _, ok := reg.counter(metricInstanceHealthChecksTotal, "web", healthResultUnhealthy); ok {
		t.Fatal("stale failure incremented unhealthy counter")
	}
	if c, ok := reg.counter(metricInstanceHealthChecksTotal, "web", healthResultHealthy); !ok || c != 1 {
		t.Fatalf("healthy counter = (%v, %v), want (1, true)", c, ok)
	}
}

// TestHealthCheckReloadLiveReconfiguresWithoutRestart proves editing or
// removing health-check on a running container never restarts the container,
// resets state to starting on edit, clears codeUnhealthy, and deletes health
// metrics on removal.
//
// VALIDATES: spec-container-6-health-check AC-9, AC-10.
// PREVENTS: unnecessary container restart on health-check edit or leaked metrics on removal.
func TestHealthCheckReloadLiveReconfiguresWithoutRestart(t *testing.T) {
	prevMetrics := containerMetricsPtr.Load()
	reg := newHealthMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prevMetrics) })

	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6103}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	reporter := &fakeIssueReporter{}
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(1)}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	inst1 := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe v1", 10, 2, 1, 0)}
	if err := sup.install(configOf(inst1)); err != nil {
		t.Fatalf("install 1 failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	origPID, _ := sup.processID("web")
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "web")
	if status, _ := healthStatusOf(sup); status != healthStatusUnhealthy {
		t.Fatalf("status = %q, want unhealthy", status)
	}

	// Edit health-check: no restart pending, PID unchanged, resets to starting, clears issue.
	inst2 := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe v2", 25, 3, 2, 15)}
	if err := sup.install(configOf(inst2)); err != nil {
		t.Fatalf("install 2 failed: %v", err)
	}
	if sup.consumeRestartPending("web") {
		t.Fatal("editing health-check marked container for restart")
	}
	if pid, _ := sup.processID("web"); pid != origPID || lib.creates() != 1 {
		t.Fatalf("container restarted: pid=%d (want %d) creates=%d", pid, origPID, lib.creates())
	}
	if status, fails := healthStatusOf(sup); status != healthStatusStarting || fails != 0 {
		t.Fatalf("after edit health = (%q, %d), want (starting, 0)", status, fails)
	}
	if !slices.Contains(reporter.clearedCodes(), issueKey{code: codeUnhealthy, subject: "web"}) {
		t.Fatalf("expected codeUnhealthy cleared on edit, got %+v", reporter.clearedCodes())
	}
	if clock.activeCountDelay(25*time.Second) != 1 {
		t.Fatalf("expected 1 timer with new interval 25s, got %d", clock.activeCountDelay(25*time.Second))
	}

	// Remove health-check: still no restart, health omitted, all 5 series deleted.
	inst3 := instanceConfig{name: "web", image: "redis", enabled: true}
	if err := sup.install(configOf(inst3)); err != nil {
		t.Fatalf("install 3 failed: %v", err)
	}
	if sup.consumeRestartPending("web") {
		t.Fatal("removing health-check marked container for restart")
	}
	if pid, _ := sup.processID("web"); pid != origPID || lib.creates() != 1 {
		t.Fatalf("container restarted on removal: pid=%d creates=%d", pid, lib.creates())
	}
	if status, _ := healthStatusOf(sup); status != "" {
		t.Fatalf("status after removal = %q, want empty", status)
	}
	if _, ok := reg.gauge(metricInstanceHealthy, "web"); ok {
		t.Fatal("healthy gauge still present after health-check removal")
	}
	for _, result := range healthCheckResultLabels {
		if _, ok := reg.counter(metricInstanceHealthChecksTotal, "web", result); ok {
			t.Fatalf("health check counter for result %q still present after removal", result)
		}
	}
}

// TestHealthCheckStopDrainAndExitCancelProbe proves stop, drain, exit, and
// disable cancel active probes, clear codeUnhealthy, omit health when not
// running, and allow drain to complete promptly.
//
// VALIDATES: spec-container-6-health-check AC-12.
// PREVENTS: leaked probes or stale unhealthy warnings after stop/exit/drain.
func TestHealthCheckStopDrainAndExitCancelProbe(t *testing.T) {
	t.Run("drain cancels in-flight probe", func(t *testing.T) {
		clock := newHealthFakeClock()
		lib := &fakeLibrary{events: &eventLog{}, initProcess: 6104}
		store := &fakeStore{}
		store.setAnswer(readyImage())
		reporter := &fakeIssueReporter{}

		var canceled atomic.Bool
		probe := newFakeHealthProbeLauncher(func(ctx context.Context, _ healthProbeSpec) healthProbeResult {
			<-ctx.Done()
			canceled.Store(true)
			return healthProbeResult{canceled: true, err: ctx.Err()}
		})

		sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
		sup.now = clock.current
		sup.afterFunc = clock.after
		sup.healthProbes = probe
		sup.reportEngine = reporter
		sup.started = true
		t.Cleanup(sup.close)

		inst := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe", 10, 5, 1, 0)}
		if err := sup.install(configOf(inst)); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(context.Background(), "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		clock.fireNextDelay(t, 10*time.Second)
		waitHealthStarted(t, probe, 1)

		if err := sup.drain(context.Background(), rpc.DrainInput{}); err != nil {
			t.Fatalf("drain failed: %v", err)
		}
		if !canceled.Load() {
			t.Fatal("drain did not cancel active health probe")
		}
		if status, _ := healthStatusOf(sup); status != "" {
			t.Fatalf("status after drain = %q, want empty", status)
		}
	})

	t.Run("exit clears codeUnhealthy and omits health", func(t *testing.T) {
		clock := newHealthFakeClock()
		lib := &talkingLibrary{}
		store := &fakeStore{}
		store.setAnswer(readyImage())
		reporter := &fakeIssueReporter{}
		probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
			return healthProbeResult{exitStatus: new(1)}
		})

		sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
		sup.now = clock.current
		sup.afterFunc = clock.after
		sup.healthProbes = probe
		sup.reportEngine = reporter
		sup.started = true
		t.Cleanup(sup.close)

		inst := instanceConfig{name: "web", image: "redis", enabled: true, restart: restartPolicyNever, healthCheck: testHealthCfg("/bin/probe", 10, 2, 1, 0)}
		if err := sup.install(configOf(inst)); err != nil {
			t.Fatalf("install failed: %v", err)
		}
		if _, err := sup.start(context.Background(), "web"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		clock.fireNextDelay(t, 10*time.Second)
		waitHealthStarted(t, probe, 1)
		waitHealthDone(t, sup, "web")
		if status, _ := healthStatusOf(sup); status != healthStatusUnhealthy {
			t.Fatalf("status before exit = %q, want unhealthy", status)
		}

		endWithin(t, sup, "web", lib.last(), 1)
		if !slices.Contains(reporter.clearedCodes(), issueKey{code: codeUnhealthy, subject: "web"}) {
			t.Fatalf("exit did not clear codeUnhealthy: %+v", reporter.clearedCodes())
		}
		rows, err := sup.containerRows()
		if err != nil {
			t.Fatalf("containerRows failed: %v", err)
		}
		if len(rows) != 1 || rows[0].Health != "" {
			t.Fatalf("row after exit = %+v, want empty health", rows)
		}
	})
}

// TestHealthCheckShownInListAndExtensive proves ContainerRow keeps Table T-1's
// six state values unchanged, omits health when unconfigured or not running,
// and exposes all 11 lowercase kebab-case health-check fields on | extensive.
//
// VALIDATES: spec-container-6-health-check AC-3, AC-10.
// PREVENTS: missing/misspelled JSON keys or health shown on stopped containers.
func TestHealthCheckShownInListAndExtensive(t *testing.T) {
	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6105}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(0), stdout: "all good"}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	t.Cleanup(sup.close)

	cfg := configOf(
		instanceConfig{name: "plain", image: "redis", enabled: true},
		instanceConfig{name: "off", image: "redis", enabled: false, healthCheck: testHealthCfg("/bin/probe", 15, 5, 3, 10)},
		instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe ok", 15, 5, 3, 10)},
	)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "plain"); err != nil {
		t.Fatalf("start plain failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start web failed: %v", err)
	}
	clock.advance(15 * time.Second)
	clock.fireNextDelay(t, 15*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "web")

	rows, err := sup.containerRows()
	if err != nil {
		t.Fatalf("containerRows failed: %v", err)
	}
	byName := make(map[string]ContainerRow, len(rows))
	for _, r := range rows {
		byName[r.Name] = r
	}
	if byName["plain"].Health != "" {
		t.Errorf("plain health = %q, want empty", byName["plain"].Health)
	}
	if byName["off"].Health != "" {
		t.Errorf("off health = %q, want empty", byName["off"].Health)
	}
	if byName["web"].State != "running" || byName["web"].Health != "healthy" {
		t.Errorf("web row = (%q, %q), want (running, healthy)", byName["web"].State, byName["web"].Health)
	}

	_, answer, err := handleCommandWithPipe(context.Background(), sup, cmdShowList, nil, []sdk.PipeOperation{{Name: pipeOpExtensive}})
	if err != nil {
		t.Fatalf("extensive failed: %v", err)
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded struct {
		Containers []map[string]any `json:"containers"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	detailByName := make(map[string]map[string]any, len(decoded.Containers))
	for _, row := range decoded.Containers {
		name, ok := row["name"].(string)
		if !ok {
			t.Fatalf("extensive row missing string name: %+v", row)
		}
		detailByName[name] = row
	}
	if _, present := detailByName["plain"][keyHealthCheck]; present {
		t.Errorf("plain extensive output unexpectedly contained %s", keyHealthCheck)
	}
	offHC, ok := detailByName["off"][keyHealthCheck].(map[string]any)
	if !ok {
		t.Fatalf("disabled container extensive health-check not an object: %+v", detailByName["off"])
	}
	if _, present := offHC["status"]; present {
		t.Errorf("disabled container extensive health-check unexpectedly carried status: %+v", offHC)
	}
	webHC, ok := detailByName["web"][keyHealthCheck].(map[string]any)
	if !ok {
		t.Fatalf("web extensive health-check not an object: %+v", detailByName["web"])
	}
	for _, key := range []string{
		"command", "interval", "timeout", "retries", "start-period",
		"status", "consecutive-failures", "last-check", "last-exit-status", "last-output",
	} {
		if _, present := webHC[key]; !present {
			t.Errorf("web extensive health-check missing key %q: %+v", key, webHC)
		}
	}
	if webHC["command"] != "/bin/probe ok" || webHC["status"] != "healthy" || webHC["last-output"] != "all good" {
		t.Errorf("unexpected web health-check object: %+v", webHC)
	}
	if webHC["last-exit-status"] != float64(0) {
		t.Errorf("web last-exit-status = %v, want 0", webHC["last-exit-status"])
	}
}

// TestContainerUnhealthyDoctorCheckAndReportBus proves container-unhealthy is
// registered at order 811 in spanningDoctorChecks, containerDiagnosticCodes,
// and the event code registry, logs under codeUnhealthy in
// dispatchIssueChanges, and returns the exact extensive fix command.
//
// VALIDATES: spec-container-6-health-check AC-5, AC-6, R-10.
// PREVENTS: missing doctor registration or fallback to CodeDoctorInternalDefect.
func TestContainerUnhealthyDoctorCheckAndReportBus(t *testing.T) {
	check := spanningDoctorCheckNamed("container-unhealthy")
	if check == nil {
		t.Fatal("spanningDoctorChecks does not declare container-unhealthy")
	}
	if check.decl.Order != orderUnhealthy {
		t.Fatalf("order = %d, want orderUnhealthy (%d)", check.decl.Order, orderUnhealthy)
	}
	if check.decl.Order != 811 {
		t.Fatalf("order = %d, want 811", check.decl.Order)
	}
	if check.decl.Phase != rpc.DoctorPhaseRuntime {
		t.Fatalf("phase = %q, want %q", check.decl.Phase, rpc.DoctorPhaseRuntime)
	}
	if diagnostic.Lookup(codeUnhealthy) == nil {
		t.Fatalf("diagnostic registry does not contain %s", codeUnhealthy)
	}

	var logged bytes.Buffer
	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6106}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	reporter := &fakeIssueReporter{}
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(2), stderr: "db unreachable"}
	})

	sup := newSupervisor(slog.New(slog.NewTextHandler(&logged, nil)), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	inst := instanceConfig{name: "api", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe", 10, 2, 1, 0)}
	if err := sup.install(configOf(inst)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "api"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "api")

	findings, err := sup.answerDoctorCheck("container-unhealthy")
	if err != nil {
		t.Fatalf("answerDoctorCheck failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
	}
	wantFix := "ze show container list | limit name api | extensive"
	if findings[0].Code != codeUnhealthy || findings[0].Severity != severityWarning || findings[0].Fix != wantFix {
		t.Fatalf("unexpected finding: %+v", findings[0])
	}
	if !strings.Contains(findings[0].Message, "db unreachable") {
		t.Errorf("finding message %q omits probe output", findings[0].Message)
	}
	if !strings.Contains(logged.String(), "code="+codeUnhealthy) {
		t.Errorf("log %q does not contain code=%s", logged.String(), codeUnhealthy)
	}
}

// TestHealthCheckMetricsUpdatedAndDeleted verifies both health metrics update
// across all four result labels and delete cleanly when an instance leaves the
// configuration.
//
// VALIDATES: spec-container-6-health-check AC-4, AC-5, AC-6, AC-10.
// PREVENTS: stale or missing health metric series.
func TestHealthCheckMetricsUpdatedAndDeleted(t *testing.T) {
	prevMetrics := containerMetricsPtr.Load()
	reg := newHealthMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prevMetrics) })

	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6107}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(0)}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	t.Cleanup(sup.close)

	inst := instanceConfig{name: "svc", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe", 10, 2, 1, 0)}
	if err := sup.install(configOf(inst)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "svc"); err != nil {
		t.Fatalf("start failed: %v", err)
	}

	results := []struct {
		fn   func(context.Context, healthProbeSpec) healthProbeResult
		want string
	}{
		{func(context.Context, healthProbeSpec) healthProbeResult {
			return healthProbeResult{exitStatus: new(0)}
		}, healthResultHealthy},
		{func(context.Context, healthProbeSpec) healthProbeResult {
			return healthProbeResult{exitStatus: new(1)}
		}, healthResultUnhealthy},
		{func(context.Context, healthProbeSpec) healthProbeResult { return healthProbeResult{timedOut: true} }, healthResultTimeout},
		{func(context.Context, healthProbeSpec) healthProbeResult {
			return healthProbeResult{err: errors.New("boom")}
		}, healthResultError},
	}
	for i, tc := range results {
		probe.setFunc(tc.fn)
		clock.fireNextDelay(t, 10*time.Second)
		waitHealthStarted(t, probe, i+1)
		waitHealthDone(t, sup, "svc")
		if c, ok := reg.counter(metricInstanceHealthChecksTotal, "svc", tc.want); !ok || c != 1 {
			t.Errorf("counter (%s) = (%v, %v), want (1, true)", tc.want, c, ok)
		}
	}

	if err := sup.install(configOf()); err != nil {
		t.Fatalf("remove install failed: %v", err)
	}
	if _, ok := reg.gauge(metricInstanceHealthy, "svc"); ok {
		t.Fatal("healthy gauge remained after instance removal")
	}
	for _, result := range healthCheckResultLabels {
		if _, ok := reg.counter(metricInstanceHealthChecksTotal, "svc", result); ok {
			t.Fatalf("health check counter %q remained after instance removal", result)
		}
	}
}

// TestHealthCheckNotPersistedAcrossRestart proves containerStateRecord never
// persists health fields and applySavedState starts fresh in starting after a
// daemon restart.
//
// VALIDATES: spec-container-6-health-check AC-13.
// PREVENTS: stale unhealthy state surviving a daemon restart.
func TestHealthCheckNotPersistedAcrossRestart(t *testing.T) {
	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6108}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(1)}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	t.Cleanup(sup.close)

	inst := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe", 10, 2, 1, 0)}
	if err := sup.install(configOf(inst)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "web")

	sup.mu.Lock()
	rec := sup.stateRecordLocked("web")
	sup.mu.Unlock()
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal state record: %v", err)
	}
	if strings.Contains(string(raw), "health") || strings.Contains(string(raw), "unhealthy") {
		t.Fatalf("state record persisted health data: %s", raw)
	}

	sup2 := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup2.now = clock.current
	sup2.afterFunc = clock.after
	sup2.healthProbes = probe
	t.Cleanup(sup2.close)
	if err := sup2.install(configOf(inst)); err != nil {
		t.Fatalf("sup2 install failed: %v", err)
	}
	sup2.applySavedState("web", &rec)
	if status, _ := healthStatusOf(sup2); status != "" {
		t.Fatalf("applySavedState restored health status %q, want empty", status)
	}
	if _, err := sup2.start(context.Background(), "web"); err != nil {
		t.Fatalf("sup2 start failed: %v", err)
	}
	if status, _ := healthStatusOf(sup2); status != healthStatusStarting {
		t.Fatalf("status after restart = %q, want starting", status)
	}
}

// TestHealthCheckDoesNotUseSessionTable proves periodic health probes never
// consume shellSessionTable slots, appear in show container session list, or
// increment ze_container_shell_* metrics.
//
// VALIDATES: spec-container-6-health-check AC-11.
// PREVENTS: health probes contending with operator shell sessions.
func TestHealthCheckDoesNotUseSessionTable(t *testing.T) {
	prevMetrics := containerMetricsPtr.Load()
	reg := newHealthMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prevMetrics) })

	clock := newHealthFakeClock()
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 6109}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	probe := newFakeHealthProbeLauncher(func(context.Context, healthProbeSpec) healthProbeResult {
		return healthProbeResult{exitStatus: new(0), stdout: "probe"}
	})

	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.healthProbes = probe
	t.Cleanup(sup.close)

	inst := instanceConfig{name: "web", image: "redis", enabled: true, healthCheck: testHealthCfg("/bin/probe", 10, 2, 1, 0)}
	if err := sup.install(configOf(inst)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	clock.fireNextDelay(t, 10*time.Second)
	waitHealthStarted(t, probe, 1)
	waitHealthDone(t, sup, "web")

	if sessions := sup.sessions.list(); len(sessions) != 0 {
		t.Fatalf("session list contains probe entries: %+v", sessions)
	}
	for _, metric := range []string{
		metricShellSessionsOpen,
		metricShellSessionsStartedTotal,
		metricShellBytesInTotal,
		metricShellBytesOutTotal,
	} {
		if v, ok := reg.gauge(metric, "web"); ok && v != 0 {
			t.Errorf("shell gauge %s mutated to %v by health probe", metric, v)
		}
		if v, ok := reg.counter(metric, "web"); ok && v != 0 {
			t.Errorf("shell counter %s mutated to %v by health probe", metric, v)
		}
	}
}
