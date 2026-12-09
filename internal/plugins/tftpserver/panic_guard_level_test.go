// Design: docs/architecture/provisioning/tftp-server.md -- panic containment in the request and transfer tasks
// Related: panic_guard.go -- tftpGuard, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package tftpserver

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// subsystemTFTP is the plugin's registration name and the log subsystem the
// in-process runner hands its ConfigureEngineLogger hook
// (CanonicalSubsystemName leaves a name with no hyphen unchanged).
const subsystemTFTP = "tftpserver"

// TestTFTPGuardFollowsLevel proves the TFTP guard's panic line obeys
// `request log level tftpserver <level>` once the registration's
// ConfigureEngineLogger hook has installed the plugin's logger, and still does
// after the hook installs it again, as each start of the plugin in one process
// does.
// METHOD: the guard exists from package init, before any logger is installed.
// The real hook then runs twice. With the level set to disabled, a contained
// request panic must leave no line in the daemon's log ring; with the level
// set to error, the next one must leave exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard built from slogutil.Logger("tftpserver") at package init:
// the hook's own slogutil.Logger call registers a new level for the
// subsystem, so the guard sat on a level the runtime command never reached.
func TestTFTPGuardFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(subsystemTFTP)
	if !ok {
		t.Fatalf("%s is not registered", subsystemTFTP)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", subsystemTFTP)
	}
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := loggerPtr.Load()
	t.Cleanup(func() {
		loggerPtr.Store(previous)
		slogutil.RestoreLevel(subsystemTFTP)
	})

	hooks.ConfigureEngineLogger(subsystemTFTP)
	hooks.ConfigureEngineLogger(subsystemTFTP)

	const silenced = "tftp guard level test: level disabled"
	if err := slogutil.SetLevel(subsystemTFTP, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containRequestPanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level tftpserver disabled did not reach the tftp guard: its panic line was logged %d times", n)
	}

	const reported = "tftp guard level test: level error"
	if err := slogutil.SetLevel(subsystemTFTP, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containRequestPanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the tftp guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containRequestPanic panics with value inside the request task, whose
// boundary contains it, as serveRequests defers it.
func containRequestPanic(value string) {
	defer requestTask.Contain(func() taskguard.Context {
		return taskguard.Context{Unit: "level test"}
	}, nil)
	panic(value)
}

// loggedPanicLines counts the lines in the daemon's log ring that report a
// contained panic whose value is panicText.
func loggedPanicLines(t *testing.T, panicText string) int {
	t.Helper()
	count := 0
	for _, entry := range slogutil.GlobalLogRing().Recent(0) {
		attrs, err := entry.Attributes()
		if err != nil {
			t.Fatalf("decode log entry attributes: %v", err)
		}
		if attrs["panic"] == panicText {
			count++
		}
	}
	return count
}
