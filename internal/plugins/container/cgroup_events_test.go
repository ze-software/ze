// Design: docs/architecture/container/runtime.md -- cgroup v2 memory and pids limit event detection

package container

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
)

type recordingCounter struct {
	mu    sync.Mutex
	value float64
}

func (c *recordingCounter) Inc()          { c.Add(1) }
func (c *recordingCounter) Add(v float64) { c.mu.Lock(); c.value += v; c.mu.Unlock() }
func (c *recordingCounter) get() float64  { c.mu.Lock(); defer c.mu.Unlock(); return c.value }

type recordingCounterVec struct {
	mu       sync.Mutex
	counters map[string]*recordingCounter
}

func (v *recordingCounterVec) With(labels ...string) metrics.Counter {
	key := ""
	if len(labels) > 0 {
		key = labels[0]
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	c, ok := v.counters[key]
	if !ok {
		c = &recordingCounter{}
		v.counters[key] = c
	}
	return c
}

func (v *recordingCounterVec) Delete(labels ...string) bool {
	if len(labels) == 0 {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.counters[labels[0]]
	delete(v.counters, labels[0])
	return ok
}

type recordingRegistry struct {
	metrics.NopRegistry
	mu   sync.Mutex
	vecs map[string]*recordingCounterVec
}

func (r *recordingRegistry) CounterVec(name, _ string, _ []string) metrics.CounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.vecs[name]
	if !ok {
		v = &recordingCounterVec{counters: map[string]*recordingCounter{}}
		r.vecs[name] = v
	}
	return v
}

func (r *recordingRegistry) counterValue(metric, label string) float64 {
	r.mu.Lock()
	v, ok := r.vecs[metric]
	r.mu.Unlock()
	if !ok {
		return 0
	}
	v.mu.Lock()
	c, ok := v.counters[label]
	v.mu.Unlock()
	if !ok {
		return 0
	}
	return c.get()
}

// TestParseCgroupEventKey validates cgroup v2 *.events key parsing for valid
// counters, absent keys, and malformed values.
func TestParseCgroupEventKey(t *testing.T) {
	const sample = "low 0\nhigh 2\nmax 5\noom 3\noom_kill 2\noom_group_kill 0\n"
	got, found, err := parseCgroupEventKey(sample, "oom_kill")
	if err != nil || !found || got != 2 {
		t.Fatalf("oom_kill = (%d, %v, %v), want (2, true, nil)", got, found, err)
	}
	got, found, err = parseCgroupEventKey(sample, "max")
	if err != nil || !found || got != 5 {
		t.Fatalf("max = (%d, %v, %v), want (5, true, nil)", got, found, err)
	}
	if _, found, err := parseCgroupEventKey(sample, "absent"); err != nil || found {
		t.Fatalf("absent = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if _, found, err := parseCgroupEventKey("oom_kill nope\n", "oom_kill"); err == nil || !found {
		t.Fatalf("malformed oom_kill = (found=%v, err=%v), want (true, non-nil err)", found, err)
	}
}

// TestReadCgroupEventsFromDirectory verifies reading memory.events and
// pids.events from a directory and refusing missing or malformed files.
func TestReadCgroupEventsFromDirectory(t *testing.T) {
	dir := t.TempDir()
	memFile := filepath.Join(dir, cgroupMemoryEventsFile)
	pidsFile := filepath.Join(dir, cgroupPidsEventsFile)

	if _, err := readCgroupEvents(dir); err == nil {
		t.Fatal("missing event files did not return an error")
	}
	if err := os.WriteFile(memFile, []byte("low 0\noom_kill 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidsFile, []byte("max 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, err := readCgroupEvents(dir)
	if err != nil {
		t.Fatalf("readCgroupEvents failed: %v", err)
	}
	if ev.oomKills != 4 || ev.pidsMaxHit != 7 {
		t.Fatalf("got %+v, want {oomKills:4 pidsMaxHit:7}", ev)
	}
	if err := os.WriteFile(memFile, []byte("low 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCgroupEvents(dir); err == nil {
		t.Fatal("memory.events missing oom_kill did not return an error")
	}
}

// TestSupervisorRecordsOOMAndPidsEventsAndCountsOOMKills proves:
//   - live doctor queries detect pids.events max and memory.events oom_kill
//     while the container is still running,
//   - ze_container_instance_oom_kills_total counts deltas without double-counting,
//   - exit sampling in watch() captures an additional OOM kill before destroy.
func TestSupervisorRecordsOOMAndPidsEventsAndCountsOOMKills(t *testing.T) {
	prev := containerMetricsPtr.Load()
	t.Cleanup(func() { containerMetricsPtr.Store(prev) })
	reg := &recordingRegistry{vecs: map[string]*recordingCounterVec{}}
	bindMetrics(reg)

	events := &eventLog{}
	library := &fakeLibrary{events: events, initProcess: 4242}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), library, storeFactoryOf(store), nil)
	if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start failed: %v", err)
	}

	// No events yet: both checks return empty and counter is zero.
	if findings, err := sup.answerDoctorCheck("container-process-limit"); err != nil || len(findings) != 0 {
		t.Fatalf("unexpected pids findings before event: %v %v", findings, err)
	}
	if findings, err := sup.answerDoctorCheck("container-out-of-memory"); err != nil || len(findings) != 0 {
		t.Fatalf("unexpected oom findings before event: %v %v", findings, err)
	}

	// Process limit hit and 2 OOM kills while still running.
	library.setEvents(cgroupEvents{oomKills: 2, pidsMaxHit: 3}, nil)
	pidsFindings, err := sup.answerDoctorCheck("container-process-limit")
	if err != nil || len(pidsFindings) != 1 || pidsFindings[0].Code != codeProcessLimit {
		t.Fatalf("pids findings = %v, err = %v; want one %s", pidsFindings, err, codeProcessLimit)
	}
	oomFindings, err := sup.answerDoctorCheck("container-out-of-memory")
	if err != nil || len(oomFindings) != 1 || oomFindings[0].Code != codeOutOfMemory {
		t.Fatalf("oom findings = %v, err = %v; want one %s", oomFindings, err, codeOutOfMemory)
	}
	if got := reg.counterValue(metricOOMKillsTotal, "web"); got != 2 {
		t.Fatalf("oom counter = %v, want 2", got)
	}

	// Re-querying with unchanged counters must not double-count.
	if _, err := sup.answerDoctorCheck("container-out-of-memory"); err != nil {
		t.Fatalf("second oom doctor check failed: %v", err)
	}
	if got := reg.counterValue(metricOOMKillsTotal, "web"); got != 2 {
		t.Fatalf("oom counter after repeat query = %v, want 2", got)
	}

	// One more OOM kill occurs right before exit; watch() adds only the delta (+1).
	library.setEvents(cgroupEvents{oomKills: 3, pidsMaxHit: 3}, nil)
	if err := sup.stop(context.Background(), "web"); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if got := reg.counterValue(metricOOMKillsTotal, "web"); got != 3 {
		t.Fatalf("oom counter after exit = %v, want 3", got)
	}
}
