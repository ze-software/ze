// Design: docs/architecture/ospf/ospf-4-component-config.md -- panic containment in the engine
// Related: panic_guard.go -- enginePanics, the boundary under test
// Related: register.go -- ConfigureEngineLogger, the hook that installs the plugin's logger

package ospf

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

// TestOSPFEngineGuardFollowsLevel proves the engine guard's panic line obeys
// `request log level ospf <level>` once the registration's
// ConfigureEngineLogger hook has installed the plugin's logger, and still does
// after the hook installs it again, as each start of the plugin in one process
// does (functional tests start it several times).
// METHOD: the boundary is built first, before any logger is installed. The
// real hook then runs twice. With the level set to disabled, a contained
// receive panic must leave no line in the daemon's log ring; with the level
// set to error, the next one must leave exactly one.
// VALIDATES: the guard writes through the logger the hook installed last, at
// the level slogutil.SetLevel sets for the subsystem.
// PREVENTS: a guard built once over logger(): it kept the discard logger, or
// the logger of the start that built it, and each slogutil.Logger("ospf")
// call registers a new level for the subsystem, so the guard sat on a level
// the runtime command never reached.
func TestOSPFEngineGuardFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(Namespace)
	if !ok {
		t.Fatalf("%s is not registered", Namespace)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", Namespace)
	}
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		transport.SetLogger(slogutil.DiscardLogger())
		ospfv3transport.SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(Namespace)
	})

	_ = enginePanics()
	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(Namespace)
	hooks.ConfigureEngineLogger(Namespace)

	const silenced = "ospf engine guard level test: level disabled"
	if err := slogutil.SetLevel(Namespace, "disabled"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containEngineReceivePanic(silenced)
	if n := loggedPanicLines(t, silenced); n != 0 {
		t.Errorf("request log level ospf disabled did not reach the engine guard: its panic line was logged %d times", n)
	}

	const reported = "ospf engine guard level test: level error"
	if err := slogutil.SetLevel(Namespace, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	containEngineReceivePanic(reported)
	if n := loggedPanicLines(t, reported); n != 1 {
		t.Errorf("at level error the engine guard logged its panic line %d times, want 1: it does not write through the plugin's logger", n)
	}
}

// containEngineReceivePanic panics with value inside the receive task, whose
// boundary contains it, as receivePackets defers it.
func containEngineReceivePanic(value string) {
	defer enginePanics().receive.Contain(func() taskguard.Context {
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
