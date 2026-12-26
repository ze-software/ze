// Design: docs/architecture/l2tp/subscriber-session-model.md -- registered command original-owner mutation
//go:build linux

package l2tp_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp"
	_ "github.com/ze-software/ze/internal/component/l2tp/cmd"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // shipped schema/RPC composition for the daemon server
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// captureLineDispatcher publishes subsystem and answers what the daemon's
// dispatcher answers for a line: a response, or its own refusal of the line.
func captureLineDispatcher(t *testing.T, subsystem *l2tp.Subsystem) func(string) (*plugin.Response, error) {
	t.Helper()
	l2tp.PublishService(subsystem)
	t.Cleanup(func() { l2tp.PublishService(nil) })
	server, err := pluginserver.NewServer(nil, nil)
	require.NoError(t, err)
	dispatcher := server.Dispatcher()
	return func(line string) (*plugin.Response, error) {
		return dispatcher.Dispatch(&plugindispatch.CommandContext{RequestContext: t.Context(), Sender: plugin.OperatorSender()}, line)
	}
}

// captureActionDispatcher is captureLineDispatcher for a line that reaches the
// handler, which answers it.
func captureActionDispatcher(t *testing.T, subsystem *l2tp.Subsystem) func(string) *plugin.Response {
	t.Helper()
	dispatch := captureLineDispatcher(t, subsystem)
	return func(line string) *plugin.Response {
		answer, err := dispatch(line)
		require.NoError(t, err)
		require.NotNil(t, answer)
		return answer
	}
}

// requireCaptureRefusal dispatches line and requires its refusal. refusal is
// the text the dispatcher refuses a malformed value with before any handler
// runs; empty means the line reaches the handler, which answers an error.
func requireCaptureRefusal(t *testing.T, subsystem *l2tp.Subsystem, line, refusal string) {
	t.Helper()
	if refusal == "" {
		answer := captureActionDispatcher(t, subsystem)(line)
		require.Equal(t, plugin.StatusError, answer.Status)
		return
	}
	_, err := captureLineDispatcher(t, subsystem)(line)
	require.ErrorContains(t, err, refusal)
}

func TestCapturedSessionRegisteredCommandConfirmsCleanupAndRefusesOldBirth(t *testing.T) {
	subsystem, original, admit, observe := l2tp.SessionCaptureDispatchFixtureForTest(t)
	dispatch := captureActionDispatcher(t, subsystem)
	line := fmt.Sprintf("clear l2tp session id 7 expected-id %s", original.Birth.String())
	answer := dispatch(line)
	require.Equal(t, plugin.StatusDone, answer.Status, answer.Error)
	resources, deletes, closes := observe()
	require.Zero(t, resources, "registered command success must confirm its original native cleanup")
	require.Equal(t, 1, deletes)
	require.Equal(t, 3, closes)
	replacement := admit()
	require.NotEqual(t, original.Birth, replacement.Birth)
	answer = dispatch(line)
	require.Equal(t, plugin.StatusError, answer.Status, "the old browser guard cannot clear the reused row")
	resources, deletes, closes = observe()
	require.Equal(t, 1, resources)
	require.Equal(t, 1, deletes)
	require.Equal(t, 3, closes)
	answer = dispatch(fmt.Sprintf("clear l2tp session id 7 expected-id %s", replacement.Birth.String()))
	require.Equal(t, plugin.StatusDone, answer.Status, answer.Error)
	resources, deletes, closes = observe()
	require.Zero(t, resources)
	require.Equal(t, 2, deletes)
	require.Equal(t, 6, closes)
	admit()
	answer = dispatch("clear l2tp session id 7")
	require.Equal(t, plugin.StatusDone, answer.Status, "interactive guard remains optional: %s", answer.Error)
	resources, deletes, closes = observe()
	require.Zero(t, resources)
	require.Equal(t, 3, deletes)
	require.Equal(t, 9, closes)
}

func TestCapturedSessionRegisteredCommandRefusesMalformedBirthBeforeMutation(t *testing.T) {
	for _, tc := range []struct{ input, refusal string }{
		{"invalid", `expected-id: "invalid" is outside the accepted length (7 characters)`},
		// Well formed for the model, so the handler refuses the zero reference.
		{"l2tp-00000000000000000000000000000000", ""},
		{"L2TP-00000000000000000000000000000001", `expected-id: "L2TP-00000000000000000000000000000001" is not in the accepted format`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			subsystem, _, _, observe := l2tp.SessionCaptureDispatchFixtureForTest(t)
			requireCaptureRefusal(t, subsystem, "clear l2tp session id 7 expected-id "+tc.input, tc.refusal)
			resources, deletes, closes := observe()
			require.Equal(t, 1, resources)
			require.Zero(t, deletes)
			require.Zero(t, closes)
		})
	}
}
