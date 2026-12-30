// Design: docs/contributing/running-commands.md -- "When another session cleans the cache under you", the age floor
// Related: cachetrim_floor_test.go -- the 90 minutes the floor never exceeds

package scratch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/job"
	"github.com/ze-software/ze/internal/le/procscan"
)

// TestCacheFloorFollowsTheOldestRunningBuild proves how old an entry must be
// before a cleaner may remove it.
//
// VALIDATES: 65 minutes with no build; 65 minutes before the oldest build
// started, a job slot's holder, a guest and a container included; never more
// than 90 minutes; and 90 minutes, with the reason, when the scope, the
// process table, the registry or a start time cannot be read. This run's own
// pids and other programs do not count.
// PREVENTS: an entry a running build may still open being removed, and a
// failed reading passing for "no build runs".
func TestCacheFloorFollowsTheOldestRunningBuild(t *testing.T) {
	now := trimNow
	process := func(pid int, age time.Duration, argv ...string) procscan.Process {
		return procscan.Process{PID: pid, StartedAt: now.Add(-age), Argv: argv}
	}
	unmeasured := procscan.Process{PID: 9, Argv: []string{"go", "vet"}}
	const minute = time.Minute
	for _, tc := range []struct {
		name      string
		scope     procscan.ProcessScope
		processes []procscan.Process
		holders   []job.Holder
		scanErr   error
		holderErr error
		measured  time.Time
		exited    bool
		lookupErr error
		want      time.Duration
		workDir   time.Duration
		why       string
	}{
		{name: "no build", processes: []procscan.Process{process(5, 9*time.Hour, "vim", "go.mod")}, want: 65 * minute, workDir: 30 * minute, why: "no build"},
		{name: "the oldest of two builds", processes: []procscan.Process{process(6, 3*minute, "go", "build"), process(7, 10*minute, "go", "test")}, want: 75 * minute, workDir: 40 * minute, why: "pid 7"},
		{name: "this run", processes: []procscan.Process{{PID: 1, StartedAt: now.Add(-20 * minute), Argv: []string{"go", "run"}}}, want: 65 * minute, workDir: 30 * minute, why: "no build"},
		{name: "a job slot", processes: []procscan.Process{process(8, 5*minute, "/bin/le", "job", "run")}, holders: []job.Holder{{PID: 8, Label: "lint"}}, want: 70 * minute, workDir: 35 * minute, why: "le job lint"},
		{name: "a guest", processes: []procscan.Process{process(8, 5*minute, "/usr/bin/qemu-system-aarch64")}, want: 70 * minute, workDir: 35 * minute, why: "pid 8"},
		{name: "a container", processes: []procscan.Process{process(8, 5*minute, "docker", "run")}, want: 70 * minute, workDir: 35 * minute, why: "pid 8"},
		{name: "a long build", processes: []procscan.Process{process(7, 5*time.Hour, "go", "test")}, want: 90 * minute, workDir: 2 * time.Hour, why: "pid 7"},
		{name: "a start measured on demand", processes: []procscan.Process{unmeasured}, measured: now.Add(-minute), want: 66 * minute, workDir: 31 * minute, why: "pid 9"},
		{name: "a start nobody can measure", processes: []procscan.Process{unmeasured}, want: 90 * minute, workDir: 2 * time.Hour, why: "could not be measured"},
		{name: "a build that exited since the scan", processes: []procscan.Process{unmeasured, process(7, 2*minute, "go", "test")}, exited: true, want: 67 * minute, workDir: 32 * minute, why: "pid 7"},
		{name: "a build nobody can look up", processes: []procscan.Process{unmeasured}, lookupErr: errors.New("ps failed"), want: 90 * minute, workDir: 2 * time.Hour, why: "could not be measured"},
		{name: "no process table", scanErr: errors.New("ps failed"), want: 90 * minute, workDir: 2 * time.Hour, why: "ps failed"},
		{name: "no registry", holderErr: errors.New("mode 000"), want: 90 * minute, workDir: 2 * time.Hour, why: "mode 000"},
		{name: "a guest looking at its host", scope: procscan.ProcessScopeIsolated, want: 90 * minute, workDir: 2 * time.Hour, why: "not visible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := tc.scope
			if scope == procscan.ProcessScopeUnspecified {
				scope = procscan.ProcessScopeHost
			}
			got := cacheFloorNow("/checkout", now, floorReader{
				scope:     func(string) procscan.ScopeAnswer { return procscan.ScopeAnswer{Scope: scope} },
				scan:      func() ([]procscan.Process, error) { return tc.processes, tc.scanErr },
				holders:   func(string) ([]job.Holder, error) { return tc.holders, tc.holderErr },
				startedAt: func(int) time.Time { return tc.measured },
				lookup: func(pid int) (procscan.Process, bool, error) {
					return procscan.Process{PID: pid}, !tc.exited && tc.lookupErr == nil, tc.lookupErr
				},
				self: []int{1},
			})
			if got.age != tc.want {
				t.Errorf("floor = %v, want %v", got.age, tc.want)
			}
			if got.workDir != tc.workDir {
				t.Errorf("work directory floor = %v, want %v", got.workDir, tc.workDir)
			}
			if !strings.Contains(got.why, tc.why) {
				t.Errorf("why = %q, want it to say %q", got.why, tc.why)
			}
		})
	}
}

// TestTrimKeepsAnEntryUsedAfterTheWalk proves the trim reads an entry's mtime
// again before it removes it.
//
// VALIDATES: an entry old at the walk and refreshed before its turn stays,
// while its neighbor, as old, goes.
// PREVENTS: a build that starts during a trim losing an entry it just looked up.
func TestTrimKeepsAnEntryUsedAfterTheWalk(t *testing.T) {
	_, targets := checkoutOnly(t)
	cache := targets[0].path
	first := seedEntry(t, cache, "a0gone-a", 5*time.Hour)
	used := seedEntry(t, cache, "b0used-a", 4*time.Hour)
	pass := testPass(cacheEntryAgeFloor)
	pass.remove = func(path string, directory bool) error {
		// The walk is over: a build uses the second entry now.
		if err := os.Chtimes(used, trimNow, trimNow); err != nil {
			t.Fatal(err)
		}
		return removeCacheEntry(path, directory)
	}

	trimCaches(t.Context(), targets, budgetsOf(0, 1<<40, 1<<40), pass)

	if exists(t, first) {
		t.Error("the entry nobody used was kept under a budget of zero")
	}
	if !exists(t, used) {
		t.Error("the entry a build used after the walk was removed")
	}
}

// TestTrimRemovesAWorkDirNoRunningBuildCanOwn proves the temp rows remove what
// a killed go command left once every running build is younger than it.
//
// VALIDATES: with a work directory floor of 30 minutes, a go-build directory
// 40 minutes old goes from each row, while one 10 minutes old, and one 40
// minutes old that a running process names, both stay.
// PREVENTS: gigabytes of dead work directories held for two hours on a full
// disk, and a live build losing its own.
func TestTrimRemovesAWorkDirNoRunningBuildCanOwn(t *testing.T) {
	now := time.Now()
	for _, shared := range []bool{false, true} {
		base := t.TempDir()
		dead := agedDir(t, filepath.Join(base, "go-build111"), now, 40*time.Minute)
		building := agedDir(t, filepath.Join(base, "go-build222"), now, 10*time.Minute)
		named := agedDir(t, filepath.Join(base, "go-build333"), now, 40*time.Minute)
		var removed []string
		row := StoreTrim{Name: goTempStore, Path: base}
		trimTempEntries(t.Context(), &row, &livenessPass{
			now: now, scope: hostScope(), workDirAge: 30 * time.Minute, remove: recordingRemove(t, &removed),
			processes: []procscan.Process{{PID: 5, Argv: []string{filepath.Join(named, "b001", "x.test")}}},
		}, shared)
		if exists(t, dead) {
			t.Errorf("shared %v: the directory no running build can own was kept", shared)
		}
		if !exists(t, building) {
			t.Errorf("shared %v: a directory younger than the floor was removed", shared)
		}
		if !exists(t, named) {
			t.Errorf("shared %v: a directory a running process names was removed", shared)
		}
	}
}
