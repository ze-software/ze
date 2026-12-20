// Design: docs/architecture/container/runtime.md -- Prometheus state metrics for containers

package container

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
)

type recordingGauge struct {
	mu    sync.Mutex
	value float64
}

func (g *recordingGauge) Set(v float64) { g.mu.Lock(); g.value = v; g.mu.Unlock() }
func (g *recordingGauge) Inc()          { g.Add(1) }
func (g *recordingGauge) Dec()          { g.Add(-1) }
func (g *recordingGauge) Add(v float64) { g.mu.Lock(); g.value += v; g.mu.Unlock() }
func (g *recordingGauge) get() float64  { g.mu.Lock(); defer g.mu.Unlock(); return g.value }

type recordingGaugeVec struct {
	mu     sync.Mutex
	gauges map[string]*recordingGauge
}

func (v *recordingGaugeVec) With(labels ...string) metrics.Gauge {
	key := ""
	if len(labels) > 0 {
		key = labels[0]
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	g, ok := v.gauges[key]
	if !ok {
		g = &recordingGauge{}
		v.gauges[key] = g
	}
	return g
}

func (v *recordingGaugeVec) Delete(labels ...string) bool {
	if len(labels) == 0 {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.gauges[labels[0]]
	delete(v.gauges, labels[0])
	return ok
}

type stateMetricsRegistry struct {
	metrics.NopRegistry
	mu       sync.Mutex
	gauges   map[string]*recordingGaugeVec
	counters map[string]*recordingCounterVec
}

func newStateMetricsRegistry() *stateMetricsRegistry {
	return &stateMetricsRegistry{
		gauges:   map[string]*recordingGaugeVec{},
		counters: map[string]*recordingCounterVec{},
	}
}

func (r *stateMetricsRegistry) GaugeVec(name, _ string, _ []string) metrics.GaugeVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.gauges[name]
	if !ok {
		v = &recordingGaugeVec{gauges: map[string]*recordingGauge{}}
		r.gauges[name] = v
	}
	return v
}

func (r *stateMetricsRegistry) CounterVec(name, _ string, _ []string) metrics.CounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.counters[name]
	if !ok {
		v = &recordingCounterVec{counters: map[string]*recordingCounter{}}
		r.counters[name] = v
	}
	return v
}

func (r *stateMetricsRegistry) gauge(metric, label string) (float64, bool) {
	r.mu.Lock()
	v, ok := r.gauges[metric]
	r.mu.Unlock()
	if !ok {
		return 0, false
	}
	v.mu.Lock()
	g, ok := v.gauges[label]
	v.mu.Unlock()
	if !ok {
		return 0, false
	}
	return g.get(), true
}

func (r *stateMetricsRegistry) counter(metric, label string) (float64, bool) {
	r.mu.Lock()
	v, ok := r.counters[metric]
	r.mu.Unlock()
	if !ok {
		return 0, false
	}
	v.mu.Lock()
	c, ok := v.counters[label]
	v.mu.Unlock()
	if !ok {
		return 0, false
	}
	return c.get(), true
}

// TestMetricsFollowState validates spec-container-4-operator-surface Table M-1:
// ze_container_instances tracks all six states (explicitly setting unused
// states to 0), ze_container_instance_running is 1 while running and 0
// otherwise, ze_container_instance_restarts_total increments once per automatic
// restart, ze_container_instance_last_exit_status records both exit codes and
// 128+signal values, and removed instances drop their label series.
func TestMetricsFollowState(t *testing.T) {
	prev := containerMetricsPtr.Load()
	reg := newStateMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prev) })

	clock := newFakeClock()
	lib := &talkingLibrary{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	t.Cleanup(sup.close)

	cfg := configOf(
		instanceConfig{name: "web", image: "redis:7", enabled: true, restart: restartPolicyOnFailure},
		instanceConfig{name: "waiter", image: "nginx:1", enabled: true, restart: restartPolicyOnFailure},
		instanceConfig{name: "off", image: "busybox:1", enabled: false, restart: restartPolicyNever},
	)
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	ctx := context.Background()
	if _, err := sup.start(ctx, "web"); err != nil {
		t.Fatalf("start web failed: %v", err)
	}
	store.setAnswer(Absent{Reference: "docker.io/library/nginx:1", Reason: AbsentNeverFetched})
	if _, err := sup.start(ctx, "waiter"); err != nil {
		t.Fatalf("start waiter failed: %v", err)
	}

	wantCounts := map[string]float64{
		"running":       1,
		"waiting-image": 1,
		"restarting":    0,
		"stopped":       0,
		"disabled":      1,
		"failed":        0,
	}
	for state, want := range wantCounts {
		got, present := reg.gauge(metricInstances, state)
		if !present {
			t.Errorf("%s{state=%q} was not explicitly set", metricInstances, state)
			continue
		}
		if got != want {
			t.Errorf("%s{state=%q} = %v, want %v", metricInstances, state, got, want)
		}
	}

	if got, ok := reg.gauge(metricInstanceRunning, "web"); !ok || got != 1 {
		t.Errorf("%s{name=web} = (%v, %v), want (1, true)", metricInstanceRunning, got, ok)
	}
	if got, ok := reg.gauge(metricInstanceRunning, "waiter"); !ok || got != 0 {
		t.Errorf("%s{name=waiter} = (%v, %v), want (0, true)", metricInstanceRunning, got, ok)
	}
	if _, ok := reg.gauge(metricInstanceLastExitStatus, "web"); ok {
		t.Errorf("%s{name=web} should be absent before any exit", metricInstanceLastExitStatus)
	}

	// Exit with code 3 under on-failure: restarts_total becomes 1, last_exit_status is 3.
	clock.advance(2 * time.Second)
	endWithin(t, sup, "web", lib.last(), 3)
	if got, ok := reg.gauge(metricInstanceRunning, "web"); !ok || got != 0 {
		t.Errorf("%s{name=web} after exit = (%v, %v), want (0, true)", metricInstanceRunning, got, ok)
	}
	if got, ok := reg.gauge(metricInstances, "restarting"); !ok || got != 1 {
		t.Errorf("%s{state=restarting} = (%v, %v), want (1, true)", metricInstances, got, ok)
	}
	if got, ok := reg.counter(metricInstanceRestartsTotal, "web"); !ok || got != 1 {
		t.Errorf("%s{name=web} = (%v, %v), want (1, true)", metricInstanceRestartsTotal, got, ok)
	}
	if got, ok := reg.gauge(metricInstanceLastExitStatus, "web"); !ok || got != 3 {
		t.Errorf("%s{name=web} = (%v, %v), want (3, true)", metricInstanceLastExitStatus, got, ok)
	}

	// Restart and exit with signal kill encoding (128 + 9 = 137).
	store.setAnswer(readyImage())
	if _, err := sup.start(ctx, "web"); err != nil {
		t.Fatalf("second start web failed: %v", err)
	}
	clock.advance(2 * time.Second)
	endWithin(t, sup, "web", lib.last(), 137)
	if got, ok := reg.counter(metricInstanceRestartsTotal, "web"); !ok || got != 2 {
		t.Errorf("%s{name=web} after 2nd exit = (%v, %v), want (2, true)", metricInstanceRestartsTotal, got, ok)
	}
	if got, ok := reg.gauge(metricInstanceLastExitStatus, "web"); !ok || got != 137 {
		t.Errorf("%s{name=web} after signal = (%v, %v), want (137, true)", metricInstanceLastExitStatus, got, ok)
	}

	// Removing web deletes its per-instance series.
	remaining := configOf(
		instanceConfig{name: "waiter", image: "nginx:1", enabled: true, restart: restartPolicyOnFailure},
		instanceConfig{name: "off", image: "busybox:1", enabled: false, restart: restartPolicyNever},
	)
	if err := sup.install(remaining); err != nil {
		t.Fatalf("remove install failed: %v", err)
	}
	if _, ok := reg.gauge(metricInstanceRunning, "web"); ok {
		t.Errorf("%s{name=web} still present after removal", metricInstanceRunning)
	}
	if _, ok := reg.counter(metricInstanceRestartsTotal, "web"); ok {
		t.Errorf("%s{name=web} still present after removal", metricInstanceRestartsTotal)
	}
	if _, ok := reg.gauge(metricInstanceLastExitStatus, "web"); ok {
		t.Errorf("%s{name=web} still present after removal", metricInstanceLastExitStatus)
	}
}
