package process

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
)

// activeWarning reports whether the bus holds the active warning (source,
// code, subject).
func activeWarning(source, code, subject string) bool {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source == source && w.Code == code && w.Subject == subject {
			return true
		}
	}
	return false
}

// TestStoppedRecordRaisesAndClears proves a stop record is what the plugins
// health row reads: RecordStopped raises doctor-plugin-stopped with the
// restart command as its fix, ClearStopped (a start that reached running) and
// RemoveProcess (a removal by config) each clear the record and the warning.
func TestStoppedRecordRaisesAndClears(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	pm := NewProcessManager([]plugin.PluginConfig{{Name: "p1", Internal: true}})
	if err := pm.RecordStop(keytest.Default("p1"), PluginStop{Cause: StopPolicyExit, Policy: "ignore", ExitStatus: ExitedWith("exit code 3")}); err != nil {
		t.Error(err)
	}

	stop, down := pm.StopOf(keytest.Default("p1"))
	if !down {
		t.Fatal("Stopped(p1) = not down after RecordStopped")
	}
	if stop.Time.IsZero() {
		t.Error("stop record carries no time")
	}
	if !activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, "p1") {
		t.Fatal("RecordStopped raised no doctor-plugin-stopped warning")
	}
	var fix string
	for _, w := range report.Warnings() {
		if w.Code == diagnostic.CodeDoctorPluginStopped {
			fix = w.Fix
			for _, want := range []string{"p1", "ignore", "exit code 3"} {
				if !strings.Contains(w.Message, want) {
					t.Errorf("warning %q does not name %q", w.Message, want)
				}
			}
		}
	}
	if fix != RestartCommand("p1") {
		t.Errorf("warning fix = %q, want %q", fix, RestartCommand("p1"))
	}

	if err := pm.ClearStop(keytest.Default("p1")); err != nil {
		t.Error(err)
	}
	if _, down := pm.StopOf(keytest.Default("p1")); down {
		t.Error("Stopped(p1) still down after ClearStopped")
	}
	if activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, "p1") {
		t.Error("ClearStopped left the doctor-plugin-stopped warning")
	}

	if err := pm.RecordStop(keytest.Default("p1"), PluginStop{Cause: StopHandshakeFailed, Detail: "stage 2 timed out"}); err != nil {
		t.Error(err)
	}
	if err := pm.Remove(keytest.Default("p1")); err != nil {
		t.Error(err)
	}
	if _, down := pm.StopOf(keytest.Default("p1")); down {
		t.Error("a removed plugin is still recorded down")
	}
	if activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, "p1") {
		t.Error("RemoveProcess left the doctor-plugin-stopped warning of a removed plugin")
	}
}

// TestPluginExitClearsItsOwnWarnings proves a warning a plugin raised itself
// (report-issue raises under the plugin's name as source) does not outlive
// the plugin: the crash report clears the plugin's own source and raises
// doctor-plugin-crashed with the exit status and the policy, while another
// source's warning about the same plugin stays.
func TestPluginExitClearsItsOwnWarnings(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	report.RaiseWarning("p1", diagnostic.CodeDoctorInternalDefect, "state", "plugin-raised warning")
	report.RaiseWarning("other", diagnostic.CodeDoctorInternalDefect, "p1", "someone else's warning")

	pm := NewProcessManager([]plugin.PluginConfig{{Name: "p1", Internal: true}})
	if err := pm.RecordCrash(keytest.Default("p1"), ExitedWith("exit code 2"), "ignore"); err != nil {
		t.Error(err)
	}

	if activeWarning("p1", diagnostic.CodeDoctorInternalDefect, "state") {
		t.Error("the plugin's own warning outlived its process")
	}
	if !activeWarning("other", diagnostic.CodeDoctorInternalDefect, "p1") {
		t.Error("ReportCrash cleared a warning another source raised")
	}
	var crashed *report.Issue
	errs := report.Errors(0)
	for i := range errs {
		if errs[i].Code == diagnostic.CodeDoctorPluginCrashed && errs[i].Subject == "p1" {
			crashed = &errs[i]
		}
	}
	if crashed == nil {
		t.Fatal("no doctor-plugin-crashed event")
	}
	for _, want := range []string{"exit code 2", "ignore"} {
		if !strings.Contains(crashed.Message, want) {
			t.Errorf("crash event %q does not name %q", crashed.Message, want)
		}
	}
	if crashed.Fix != "ze show errors" {
		t.Errorf("crash event fix = %q, want ze show errors", crashed.Fix)
	}
}

// TestExitRecordFirstStatusStands proves the exit record keeps the status of
// the exit that ended the process, and that a wait with no exit recorded
// answers no status rather than an empty one.
func TestExitRecordFirstStatusStands(t *testing.T) {
	var r exitRecord
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, ok := r.wait(ctx); ok {
		t.Fatal("wait answered a status before any was recorded")
	}

	r.record("exit code 1")
	r.record("a panic in the plugin; its crash record names the cause")
	status, ok := r.wait(context.Background())
	if !ok {
		t.Fatal("wait answered no status after record")
	}
	if status != "exit code 1" {
		t.Errorf("status = %q, want the first recorded exit code 1", status)
	}
}

// TestClearStoppedForRunningKeepsANewerRecord proves which generation's
// arrival at running clears the stop record: the one that holds the manager's
// slot for a plugin the respawn limit has not disabled, and no other.
//
// VALIDATES: ClearStoppedForRunning clears the record and the bus warning for
// the live generation, and keeps both when the respawn limit disabled the
// plugin, when another generation holds the slot, and when none does.
// PREVENTS: a supervisor that starts late erasing StopRespawnLimit, the record
// the next restart's refusal wrote while that generation still held the slot
// (TestRefusedRestartPreservesDisableAndRespawnCounters, red under load), or
// a newer failure's record.
func TestClearStoppedForRunningKeepsANewerRecord(t *testing.T) {
	const name = "p1"
	limit := PluginStop{Cause: StopRespawnLimit, Detail: "it was started too often"}

	setup := func(t *testing.T) (*ProcessManager, *Process) {
		t.Helper()
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		cfg := plugin.PluginConfig{Name: name, Internal: true}
		pm := NewProcessManager([]plugin.PluginConfig{cfg})
		proc := NewProcess(cfg)
		if err := pm.Add(keytest.Default(name), proc); err != nil {
			t.Fatalf("AddProcess: %v", err)
		}
		return pm, proc
	}
	assertKept := func(t *testing.T, pm *ProcessManager, want PluginStop) {
		t.Helper()
		stop, down := pm.StopOf(keytest.Default(name))
		if !down {
			t.Fatal("the stop record was erased")
		}
		if stop.Cause != want.Cause || stop.Detail != want.Detail {
			t.Fatalf("stop record = %+v, want cause %v detail %q", stop, want.Cause, want.Detail)
		}
		if !activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, name) {
			t.Fatal("the doctor-plugin-stopped warning was cleared with the record kept")
		}
	}

	t.Run("the live generation clears it", func(t *testing.T) {
		pm, proc := setup(t)
		if err := pm.RecordStop(keytest.Default(name), PluginStop{Cause: StopHandshakeFailed, Detail: "stage 2 timed out"}); err != nil {
			t.Error(err)
		}

		pm.ClearStoppedForRunning(proc)

		if _, down := pm.StopOf(keytest.Default(name)); down {
			t.Fatal("the generation that reached running left its plugin recorded down")
		}
		if activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, name) {
			t.Fatal("the generation that reached running left the doctor-plugin-stopped warning")
		}
	})

	t.Run("a plugin the respawn limit disabled stays recorded", func(t *testing.T) {
		pm, proc := setup(t)
		// What Respawn does at the limit: the refused generation's
		// predecessor keeps the slot, the plugin is disabled, and the
		// record is written, all under one hold of pm.mu.
		pm.mu.Lock()
		pm.disabled[testKey(name)] = true
		pm.recordStoppedLocked(testKey(name), limit)
		pm.mu.Unlock()

		pm.ClearStoppedForRunning(proc)

		assertKept(t, pm, limit)
	})

	t.Run("a superseded generation clears nothing", func(t *testing.T) {
		pm, old := setup(t)
		if err := pm.Add(keytest.Default(name), NewProcess(plugin.PluginConfig{Name: name, Internal: true})); err != nil {
			t.Fatalf("AddProcess of the replacement: %v", err)
		}
		failed := PluginStop{Cause: StopRestartFailed, Detail: "the replacement failed"}
		if err := pm.RecordStop(keytest.Default(name), failed); err != nil {
			t.Error(err)
		}

		pm.ClearStoppedForRunning(old)

		assertKept(t, pm, failed)
	})

	t.Run("a generation taken out of its slot clears nothing", func(t *testing.T) {
		pm, old := setup(t)
		if err := pm.Remove(keytest.Default(name)); err != nil {
			t.Error(err)
		}
		failed := PluginStop{Cause: StopHandshakeFailed, Detail: "the next start failed"}
		if err := pm.RecordStop(keytest.Default(name), failed); err != nil {
			t.Error(err)
		}

		pm.ClearStoppedForRunning(old)

		assertKept(t, pm, failed)
	})
}
