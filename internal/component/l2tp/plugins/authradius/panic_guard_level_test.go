// Design: docs/guide/l2tp.md -- panic containment in the login and accounting tasks
// Related: panic_guard.go -- authGuard, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package l2tpauthradius

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// TestRADIUSAuthGuardFollowsLevel proves the login and accounting guard's
// panic line obeys `request log level l2tp.auth.radius <level>` once the
// registration's ConfigureEngineLogger hook has installed the plugin's logger,
// and still does after the hook installs it again, as each start of the
// plugin in one process does.
// METHOD: the guard exists from package init, before any logger is installed.
// The real hook then runs twice, under the name the in-process runner passes.
// With the level set to disabled, a contained login panic must leave no line
// in the daemon's log ring; with the level set to error, the next one must
// leave exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard built from slogutil.Logger("l2tp.auth.radius") at package
// init: the hook's own slogutil.Logger call registers a new level for the
// subsystem, so the guard sat on a level the runtime command never reached.
func TestRADIUSAuthGuardFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(Name)
	if !ok {
		t.Fatalf("%s is not registered", Name)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", Name)
	}
	subsystem := plugin.CanonicalSubsystemName(Name)
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		slogutil.RestoreLevel(subsystem)
	})

	hooks.ConfigureEngineLogger(subsystem)
	hooks.ConfigureEngineLogger(subsystem)

	const silenced = "radius-auth guard level test: level disabled"
	if err := slogutil.SetLevel(subsystem, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containAuthRequestPanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level %s disabled did not reach the radius-auth guard: its panic line was logged %d times", subsystem, n)
	}

	const reported = "radius-auth guard level test: level error"
	if err := slogutil.SetLevel(subsystem, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containAuthRequestPanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the radius-auth guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containAuthRequestPanic panics with value inside the login task, whose
// boundary contains it, as a login's handling defers it.
func containAuthRequestPanic(value string) {
	defer authRequestTask.Contain(func() taskguard.Context {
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
