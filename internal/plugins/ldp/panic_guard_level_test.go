// Design: docs/architecture/ldp/mpls-ldp.md -- panic containment at the session and discovery tasks
// Related: panic_guard.go -- ldpPanics, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package ldp

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// TestLDPGuardFollowsLevel proves the LDP guard's panic line obeys
// `request log level ldp <level>` once the registration's
// ConfigureEngineLogger hook has installed the plugin's logger, and still does
// after the hook installs it again, as each start of the plugin in one process
// does.
// METHOD: the boundary is built first, before any logger is installed. The
// real hook then runs twice. With the level set to disabled, a contained
// session panic must leave no line in the daemon's log ring; with the level
// set to error, the next one must leave exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard built from slogutil.Logger("ldp"): each call registers a
// new level for the subsystem, so the guard and the plugin's logger each held
// a level of their own, and the runtime command reached only the one
// registered last.
func TestLDPGuardFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(pluginName)
	if !ok {
		t.Fatalf("%s is not registered", pluginName)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", pluginName)
	}
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		slogutil.RestoreLevel(pluginName)
	})

	_ = ldpPanics()
	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(pluginName)
	hooks.ConfigureEngineLogger(pluginName)

	const silenced = "ldp guard level test: level disabled"
	if err := slogutil.SetLevel(pluginName, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containSessionPanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level ldp disabled did not reach the ldp guard: its panic line was logged %d times", n)
	}

	const reported = "ldp guard level test: level error"
	if err := slogutil.SetLevel(pluginName, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containSessionPanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the ldp guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containSessionPanic panics with value inside the session task, whose
// boundary contains it, as a session's read loop defers it.
func containSessionPanic(value string) {
	defer ldpPanics().session.Contain(func() taskguard.Context {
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
