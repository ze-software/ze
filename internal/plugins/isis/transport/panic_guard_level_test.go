// Design: docs/architecture/isis/isis-3-l2-transport.md -- panic containment in the receive tasks
// Related: panic_guard.go -- receivePanics, the boundary under test
// Related: transport.go -- SetLogger, which the plugin's ConfigureEngineLogger hook calls

package transport

import (
	"testing"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// subsystemISIS is the log subsystem the IS-IS plugin's logger, and so this
// package's, is registered under.
const subsystemISIS = "isis"

// TestISISReceiveGuardFollowsLevel proves the circuits' receive panic line
// obeys `request log level isis <level>` once the plugin has installed its
// logger with SetLogger, and still does after it installs a new one, as each
// start of the plugin in one process does.
// METHOD: the boundary is built first, before any logger is installed. Then
// SetLogger(slogutil.Logger("isis")) runs twice, which is what the IS-IS
// registration's ConfigureEngineLogger hook does for the transport at each
// start (the hook itself lives in the plugin package, which imports this one).
// With the level set to disabled, a contained socket-read panic must leave no
// line in the daemon's log ring; with the level set to error, the next one
// must leave exactly one.
// VALIDATES: the guard writes through the logger installed last, at the level
// slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard built once over logger(): it kept the discard logger, or
// the logger of the start that built it, and each slogutil.Logger("isis")
// call registers a new level for the subsystem, so the guard sat on a level
// the runtime command never reached.
func TestISISReceiveGuardFollowsLevel(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := logger()
	t.Cleanup(func() {
		SetLogger(previous)
		slogutil.RestoreLevel(subsystemISIS)
	})

	_ = receivePanics()
	SetLogger(slogutil.Logger(subsystemISIS))
	SetLogger(slogutil.Logger(subsystemISIS))

	const silenced = "isis receive guard level test: level disabled"
	if err := slogutil.SetLevel(subsystemISIS, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReadPanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level isis disabled did not reach the receive guard: its panic line was logged %d times", n)
	}

	const reported = "isis receive guard level test: level error"
	if err := slogutil.SetLevel(subsystemISIS, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReadPanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the receive guard logged its panic line %d times, want 1: it does not write through the transport's logger", n)
	}
}

// containReadPanic panics with value inside the socket-read task, whose
// boundary contains it, as linuxCircuit.readLoop defers it.
func containReadPanic(value string) {
	defer receivePanics().read.Contain(func() taskguard.Context {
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
