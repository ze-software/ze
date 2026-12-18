// Design: docs/architecture/testing/smoke-run.md -- plugins run concurrently, the two modes of one plugin in turn
package testsmoke

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/runner"
)

// VALIDATES: a smoke run holds exactly the worker count of plugins at once, runs
// every plugin in both modes, never runs one plugin's two modes together, and
// reports in selection order with the prechecked results in their place.
// PREVENTS: a run that is serial again, a case dropped by the pool, and two
// daemons of one plugin contending for its fixed ports.
// METHOD: a stand-in case waits until the pool is full once, so a serial run
// cannot pass: it ends at the context deadline with no case released.
func TestSmokeRunsPluginsConcurrentlyAndModesInTurn(t *testing.T) {
	const workers = 3
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	names := []string{"a", "b", "skipped", "c", "d", "e"}
	prechecked := make([]precheckedPlugin, 0, len(names))
	for _, name := range names {
		item := precheckedPlugin{entry: PluginEntry{Name: name}, runnable: true}
		if name == "skipped" {
			item.runnable = false
			item.preResult = &CaseResult{Plugin: name, ProcessMode: ProcessModeInternal, Status: CaseSkipped}
		}
		prechecked = append(prechecked, item)
	}

	var mu sync.Mutex
	active, activeMax := map[string]int{}, 0
	full := make(chan struct{})
	run := func(caseCtx context.Context, spec CaseSpec) CaseResult {
		mu.Lock()
		active[spec.Plugin.Name]++
		if active[spec.Plugin.Name] > 1 {
			t.Errorf("plugin %s ran in two modes at once", spec.Plugin.Name)
		}
		if len(active) > activeMax {
			activeMax = len(active)
			if activeMax == workers {
				close(full)
			}
		}
		mu.Unlock()
		select {
		case <-full:
		case <-caseCtx.Done():
			t.Errorf("%s (%s) never saw %d plugins running at once", spec.Plugin.Name, spec.ProcessMode, workers)
		}
		mu.Lock()
		delete(active, spec.Plugin.Name)
		mu.Unlock()
		return CaseResult{Plugin: spec.Plugin.Name, ProcessMode: spec.ProcessMode, Status: CasePassed}
	}

	var got []string
	for _, result := range runPluginCases(ctx, prechecked, workers, run) {
		got = append(got, result.Plugin+" "+result.ProcessMode)
	}
	var want []string
	for _, name := range names {
		want = append(want, name+" "+ProcessModeInternal)
		if name != "skipped" {
			want = append(want, name+" "+ProcessModeExternal)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the run reported\n  %q\nwant\n  %q", got, want)
	}
	if activeMax != workers {
		t.Errorf("%d plugins ran at once, want %d", activeMax, workers)
	}
}

// VALIDATES: a concurrent run widens a case's bounds and tells its processes so,
// and a run of one plugin keeps every authored value.
// PREVENTS: a case killed at a budget measured on an idle host, and a named
// single-plugin run that reports a real slowdown three times later.
func TestSmokeHeadroomFollowsTheWorkerCount(t *testing.T) {
	if got := caseWorkers(1); got != 1 {
		t.Errorf("one plugin takes %d workers, want 1", got)
	}
	if got := caseWorkers(1000); got != runner.DefaultParallelConcurrent {
		t.Errorf("a full run takes %d workers, want the runner's %d", got, runner.DefaultParallelConcurrent)
	}

	serial := CaseOptions{Headroom: caseHeadroom(1)}
	if got := serial.widen(30 * time.Second); got != 30*time.Second {
		t.Errorf("a serial run widens 30s to %s", got)
	}
	if got := concurrencyEnv(&serial, 30*time.Second); len(got) != 0 {
		t.Errorf("a serial run tells its processes %q", got)
	}

	concurrent := CaseOptions{Headroom: caseHeadroom(2)}
	if got := concurrent.widen(30 * time.Second); got != 90*time.Second {
		t.Errorf("a concurrent run widens 30s to %s, want 1m30s", got)
	}
	want := []string{"ze_test_parallel_factor=3", "ze_plugin_stage_timeout=1m12s"}
	if got := concurrencyEnv(&concurrent, 30*time.Second); !slices.Equal(got, want) {
		t.Errorf("a concurrent run tells its processes %q, want %q", got, want)
	}
}
