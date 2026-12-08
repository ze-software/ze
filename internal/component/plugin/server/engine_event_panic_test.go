// Design: docs/architecture/diagnostics/crash-capture.md -- recovered-panic crash capture for engine event handlers
// Related: engine_event.go -- engineEventSubscribers.invokeHandler

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestEngineEventHandlerPanicWritesCrashRecord verifies that a panic recovered
// by engineEventSubscribers.invokeHandler logs the stack alongside
// diagnostic.CodeDoctorPluginPanic, records the doctor panic entry, isolates
// sibling handlers, and writes a recovered-panic crash record in ze.crash.dir.
//
// VALIDATES: AC-17 -- invokeHandler logs stack and writes a recovered-panic crash record.
// PREVENTS: panicking engine event subscribers leaving no stack trace or crash file.
func TestEngineEventHandlerPanicWritesCrashRecord(t *testing.T) {
	const panicValue = "engine-event-handler-sentinel"

	crashDir := t.TempDir()
	t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

	subs := newEngineEventSubscribers()
	ns := nsID("config")
	et := etID("committed")

	secondCalled := false
	subs.register(ns, et, func(any) {
		panic(panicValue)
	})
	subs.register(ns, et, func(any) {
		secondCalled = true
	})

	subs.dispatch(ns, et, "payload")

	assert.True(t, secondCalled, "sibling subscriber must still fire after another handler panics")

	recorded := subs.handlerPanics()
	require.Len(t, recorded, 1)
	assert.Contains(t, recorded[0].Panic, panicValue)

	crashes := crashlog.ListCrashes()
	require.Len(t, crashes, 1)
	assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

	body := crashlog.ReadCrash(crashes[0].Name)
	assert.Contains(t, body, panicValue)
	assert.Contains(t, body, "=== Stack Trace ===")
	assert.Contains(t, body, "invokeHandler")
	assert.Contains(t, body, "plugin server engine-event")

	entries, err := slogutil.GlobalLogRing().Snapshot(32, "err", "")
	require.NoError(t, err)
	foundLog := false
	for i := range entries {
		if entries[i].Message != "engine event handler panicked" {
			continue
		}
		attrs, attrErr := entries[i].Attributes()
		require.NoError(t, attrErr)
		if attrs["panic"] != panicValue {
			continue
		}
		assert.Equal(t, diagnostic.CodeDoctorPluginPanic, attrs["code"])
		stackStr, ok := attrs["stack"].(string)
		require.True(t, ok, "log entry must include stack string attribute")
		assert.Contains(t, stackStr, "invokeHandler")
		foundLog = true
		break
	}
	assert.True(t, foundLog, "expected ERROR log entry carrying panic value, code, and stack")
}
