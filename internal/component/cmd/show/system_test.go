package show

import (
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/core/ipc/yang" // Register ze-system-cmd.yang, the module that once served `system subsystem list`, so its refusal is judged against the live model.
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestHandleShowSystemMemory asserts that the handler returns the expected
// kebab-case keys and that `alloc` is a positive integer (the test process
// has allocated memory by this point).
//
// VALIDATES: AC-2 of spec-op-1-easy-wins.md -- `show system memory` reply
//
//	contains runtime MemStats fields with kebab-case keys.
func TestHandleShowSystemMemory(t *testing.T) {
	resp, err := handleShowSystemMemory(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", resp.Data)
	}
	for _, key := range []string{
		"alloc", "total-alloc", "sys",
		"heap-alloc", "heap-sys", "heap-in-use", "heap-objects",
		"stack-in-use", "num-gc", "gc-cpu-pct",
	} {
		if _, present := data[key]; !present {
			t.Errorf("missing key %q in response", key)
		}
	}
	v, ok := data["alloc"].(uint64)
	if !ok {
		t.Fatalf("alloc has wrong type: %T", data["alloc"])
	}
	if v == 0 {
		t.Error("expected non-zero alloc in a running process")
	}
}

// TestHandleShowSystemCPU asserts num-cpu, num-goroutines, max-procs are
// all positive integers and go-version is non-empty.
//
// VALIDATES: AC-3 of spec-op-1-easy-wins.md.
func TestHandleShowSystemCPU(t *testing.T) {
	resp, err := handleShowSystemCPU(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", resp.Data)
	}
	for _, key := range []string{"num-cpu", "num-goroutines", "max-procs"} {
		raw, present := data[key]
		if !present {
			t.Errorf("missing key %q", key)
			continue
		}
		v, ok := raw.(int)
		if !ok {
			t.Errorf("%s has wrong type: %T", key, raw)
			continue
		}
		if v <= 0 {
			t.Errorf("%s should be > 0, got %d", key, v)
		}
	}
	gv, ok := data["go-version"].(string)
	if !ok {
		t.Fatalf("go-version has wrong type: %T", data["go-version"])
	}
	if gv == "" {
		t.Error("go-version should be non-empty")
	}
}

// TestHandleShowSystemDate asserts `time` parses as RFC3339 and is close
// to the wall clock (within one second) at call time.
//
// VALIDATES: AC-4 of spec-op-1-easy-wins.md.
func TestHandleShowSystemDate(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	registry.SetNTPSyncProvider(func(registry.CommandQuery) (map[string]any, *opererr.Error) { return nil, nil })
	before := time.Now()
	resp, err := handleShowSystemDate(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	after := time.Now()
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", resp.Data)
	}
	ts, ok := data["time"].(string)
	if !ok {
		t.Fatalf("time missing or wrong type: %v", data["time"])
	}
	parsed, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatalf("time not RFC3339: %v", err)
	}
	if parsed.Before(before.Truncate(time.Second)) || parsed.After(after.Add(time.Second)) {
		t.Errorf("time %v outside [%v, %v]", parsed, before, after)
	}
	if _, ok := data["unix"].(int64); !ok {
		t.Errorf("unix field missing or wrong type: %T", data["unix"])
	}
	if _, ok := data["timezone"].(string); !ok {
		t.Errorf("timezone field missing or wrong type: %T", data["timezone"])
	}
}

func setShowProcessExternalForTest(t *testing.T, proc *process.Process, pid int) {
	t.Helper()

	extField := reflect.ValueOf(proc).Elem().FieldByName("isExternal")
	require.True(t, extField.IsValid(), "process.isExternal field must exist")
	ext := (*atomic.Bool)(unsafe.Pointer(extField.UnsafeAddr())) //nolint:gosec // G103: test-only field wiring matching runtime_inspect_test.go
	ext.Store(true)

	if pid > 0 {
		require.LessOrEqual(t, pid, math.MaxInt32)
		pidField := reflect.ValueOf(proc).Elem().FieldByName("pid")
		require.True(t, pidField.IsValid(), "process.pid field must exist")
		p := (*atomic.Int32)(unsafe.Pointer(pidField.UnsafeAddr())) //nolint:gosec // G103: test-only field wiring matching runtime_inspect_test.go
		p.Store(int32(pid))                                         //nolint:gosec // G115: checked above
	}
}

func indexSubsystemRowsByName(t *testing.T, resp *plugin.Response) (map[string]map[string]any, int) {
	t.Helper()
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map, got %T", resp.Data)

	count, ok := data["count"].(int)
	require.True(t, ok, "expected int count, got %T", data["count"])

	rows, ok := data["subsystems"].([]map[string]any)
	require.True(t, ok, "expected []map[string]any subsystems, got %T", data["subsystems"])

	byName := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		name, _ := row["name"].(string)
		byName[name] = row
	}
	return byName, count
}

// TestShowSystemSubsystemListIsTheOnlySubsystemList verifies that
// `show system subsystem list` returns the subsystem rows of the shared
// builder, including process-mode and pid, and that the retired noun-first
// `system subsystem list` is refused rather than served as a second spelling.
//
// VALIDATES: spec-plugin-smoke-run AC-20 -- dispatching `show system subsystem
// list` returns rows matching pluginserver.SystemSubsystemListResponse;
// spec-cli-command-rationalization-families Choice C-1(a) -- `system subsystem
// list` is refused.
// PREVENTS: the show route diverging from the shared builder on row shape or
// process-mode/pid fields, and the retired route coming back as a duplicate.
func TestShowSystemSubsystemListIsTheOnlySubsystemList(t *testing.T) {
	const forkedPID = 51515

	srv, err := pluginserver.NewServer(nil, nil)
	require.NoError(t, err)

	pm := process.NewProcessManager(nil)

	intProc := process.NewProcess(plugin.PluginConfig{Name: "in-daemon-sub", Internal: true})
	intProc.SetRunning(true)
	intProc.SetStage(plugin.StageRunning)
	require.NoError(t, pm.Add(intProc.Name(), intProc))

	extProc := process.NewProcess(plugin.PluginConfig{Name: "forked-sub"})
	setShowProcessExternalForTest(t, extProc, forkedPID)
	extProc.SetRunning(true)
	extProc.SetStage(plugin.StageRunning)
	require.NoError(t, pm.Add(extProc.Name(), extProc))

	srv.SetProcessManagerForTest(pm)
	ctx := &plugindispatch.CommandContext{Server: srv}

	showResp, err := srv.Dispatcher().Dispatch(ctx, "show system subsystem list")
	require.NoError(t, err)
	directResp := pluginserver.SystemSubsystemListResponse(ctx)
	// The noun-first path was retired for the verb-first one (Choice C-1(a)):
	// it is refused, never served as a second spelling of the same answer.
	_, sysErr := srv.Dispatcher().Dispatch(ctx, "system subsystem list")
	require.Error(t, sysErr, "the retired system subsystem list path must be refused")

	showRows, showCount := indexSubsystemRowsByName(t, showResp)
	directRows, directCount := indexSubsystemRowsByName(t, directResp)

	assert.Equal(t, 2, showCount)
	assert.Equal(t, directCount, showCount)
	assert.Equal(t, directRows, showRows)

	assert.Equal(t, "internal", showRows["in-daemon-sub"]["process-mode"])
	_, hasInPID := showRows["in-daemon-sub"]["pid"]
	assert.False(t, hasInPID, "in-daemon row must omit pid")

	assert.Equal(t, "external", showRows["forked-sub"]["process-mode"])
	assert.Equal(t, forkedPID, showRows["forked-sub"]["pid"])
}
