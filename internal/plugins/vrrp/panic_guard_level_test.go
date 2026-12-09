// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- panic containment in the receive and advertisement tasks
// Related: panic_guard.go -- advertPanics, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package vrrp

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
)

// TestVRRPAdvertisementGuardFollowsLevel proves the advertisement dispatcher's
// panic line obeys `request log level vrrp <level>` once the registration's
// ConfigureEngineLogger hook has installed the plugin's logger, and still does
// after the hook installs it again, as each start of the plugin in one process
// does.
// METHOD: the boundary is built first, before any logger is installed. The
// real hook then runs twice. With the level set to disabled, a contained
// advertisement panic must leave no line in the daemon's log ring; with the
// level set to error, the next one must leave exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard that keeps a logger of its own: one built from
// slogutil.Logger("vrrp") at package init, or the discard logger or an earlier
// start's logger kept by a guard built once. Each slogutil.Logger call
// registers a new level for the subsystem, so the guard sat on a level the
// runtime command never reached.
func TestVRRPAdvertisementGuardFollowsLevel(t *testing.T) {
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
		transport.SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(pluginName)
	})

	_ = advertPanics()
	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(pluginName)
	hooks.ConfigureEngineLogger(pluginName)

	const silenced = "vrrp advertisement guard level test: level disabled"
	if err := slogutil.SetLevel(pluginName, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containAdvertisementPanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level vrrp disabled did not reach the advertisement guard: its panic line was logged %d times", n)
	}

	const reported = "vrrp advertisement guard level test: level error"
	if err := slogutil.SetLevel(pluginName, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containAdvertisementPanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the advertisement guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containAdvertisementPanic panics with value inside the advertisement task,
// whose boundary contains it, as serveAdvertisements defers it.
func containAdvertisementPanic(value string) {
	defer advertPanics().advertisement.Contain(func() taskguard.Context {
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
