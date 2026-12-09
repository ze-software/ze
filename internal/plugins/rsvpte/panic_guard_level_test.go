// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- panic containment at the signaling and receive tasks
// Related: panic_guard.go -- rsvpPanics, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package rsvpte

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// TestRSVPTEGuardFollowsLevel proves the RSVP-TE guard's panic line obeys
// `request log level rsvp.te <level>`, the subsystem the engine gives the
// plugin, once the registration's ConfigureEngineLogger hook has installed the
// plugin's logger, and still does after the hook installs it again, as each
// start of the plugin in one process does.
// METHOD: the boundary is built first, before any logger is installed. The
// real hook then runs twice, under the name the in-process runner passes. With
// the level set to disabled, a contained receive panic must leave no line in
// the daemon's log ring; with the level set to error, the next one must leave
// exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the plugin's subsystem.
// PREVENTS: a guard built from slogutil.Logger("rsvp-te"): it logged under a
// subsystem of that raw name, beside the plugin's own rsvp.te, so the runtime
// command for the plugin never reached it.
func TestRSVPTEGuardFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(Namespace)
	if !ok {
		t.Fatalf("%s is not registered", Namespace)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", Namespace)
	}
	subsystem := plugin.CanonicalSubsystemName(Namespace)
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		slogutil.RestoreLevel(subsystem)
	})

	_ = rsvpPanics()
	hooks.ConfigureEngineLogger(subsystem)
	hooks.ConfigureEngineLogger(subsystem)

	const silenced = "rsvp-te guard level test: level disabled"
	if err := slogutil.SetLevel(subsystem, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReceivePanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level %s disabled did not reach the rsvp-te guard: its panic line was logged %d times", subsystem, n)
	}

	const reported = "rsvp-te guard level test: level error"
	if err := slogutil.SetLevel(subsystem, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containReceivePanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the rsvp-te guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containReceivePanic panics with value inside the receive task, whose
// boundary contains it, as rawTransport.readLoop defers it.
func containReceivePanic(value string) {
	defer rsvpPanics().receive.Contain(func() taskguard.Context {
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
