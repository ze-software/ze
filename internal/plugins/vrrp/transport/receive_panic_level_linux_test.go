// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- panic containment in the receive and advertisement tasks
// Related: panic_guard.go -- receiveGuard, the boundary under test
// Related: transport.go -- SetLogger, which the plugin's ConfigureEngineLogger hook calls

package transport

import (
	"testing"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// subsystemVRRP is the log subsystem the VRRP plugin's logger, and so this
// package's, is registered under.
const subsystemVRRP = "vrrp"

// TestVRRPReceiveGuardFollowsLevel proves the socket readers' panic line obeys
// `request log level vrrp <level>` once the plugin has installed its logger
// with SetLogger, and still does after it installs a new one, as each start of
// the plugin in one process does.
// METHOD: the boundary is built first, before any logger is installed. Then
// SetLogger(slogutil.Logger("vrrp")) runs twice, which is what the VRRP
// registration's ConfigureEngineLogger hook does for the transport at each
// start (the hook itself lives in the plugin package, which imports this one).
// With the level set to disabled, a contained receive panic must leave no line
// in the daemon's log ring; with the level set to error, the next one must
// leave exactly one.
// VALIDATES: the guard writes through the logger installed last, at the level
// slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard that keeps a logger of its own: one built from
// slogutil.Logger("vrrp") at package init, or the discard logger or an earlier
// start's logger kept by a guard built once. Each slogutil.Logger call
// registers a new level for the subsystem, so the guard sat on a level the
// runtime command never reached.
func TestVRRPReceiveGuardFollowsLevel(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	t.Cleanup(func() {
		SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(subsystemVRRP)
	})

	_ = receiveGuard()
	SetLogger(slogutil.Logger(subsystemVRRP))
	SetLogger(slogutil.Logger(subsystemVRRP))

	const silenced = "vrrp receive guard level test: level disabled"
	if err := slogutil.SetLevel(subsystemVRRP, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReceivePanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level vrrp disabled did not reach the receive guard: its panic line was logged %d times", n)
	}

	const reported = "vrrp receive guard level test: level error"
	if err := slogutil.SetLevel(subsystemVRRP, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReceivePanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the receive guard logged its panic line %d times, want 1: it does not write through the transport's logger", n)
	}
}

// containReceivePanic panics with value inside the receive task, whose boundary
// contains it, as linuxInstance.receive defers it.
func containReceivePanic(value string) {
	defer receiveGuard().Task(taskReceive, receiveRestart).Contain(func() taskguard.Context {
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
