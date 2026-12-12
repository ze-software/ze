// Design: docs/architecture/hub-architecture.md -- hub CLI entry point
// Related: engine_start_failure.go -- the mark ze start reads when Engine.Start fails

package hub

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEngineStartFailureFindsThePluginFailureUnwrapped
// VALIDATES: a plugin startup failure that Engine.Start returned through the
// engine's and the plugin manager's wraps is found by its mark, and the mark
// holds the plugin server's error itself, which `ze start` prints after
// "error: " with its problem, why and fix intact (printPluginStartupFailure).
// PREVENTS: "error starting engine: start plugins: plugin startup: " in front
// of a refusal the operator acts on, a path of internal calls that names
// nothing to fix (test/plugin/filter-wire-external-fields-refused.ci).
func TestEngineStartFailureFindsThePluginFailureUnwrapped(t *testing.T) {
	refusal := errors.New("plugin pyset failed during startup at stage Registration: " +
		"sets prefix; ze does not start with a config whose filter chain names a filter its plugin refuses: " +
		"correct the chain reference in the config, then start ze again")
	// Engine.Start and Manager.StartAll wrap the runner's answer this way.
	wrapped := fmt.Errorf("start plugins: %w", fmt.Errorf("plugin startup: %w", pluginStartupFailure{err: refusal}))

	pluginFailure, ok := errors.AsType[pluginStartupFailure](wrapped)
	require.True(t, ok, "the mark must survive the engine's and the manager's wraps")
	require.Same(t, refusal, pluginFailure.err, "the printed error must be the server's own, with no prefix")
	require.Equal(t, refusal.Error(), pluginFailure.Error())
	require.ErrorIs(t, wrapped, refusal, "the mark must keep the server's error in the chain for errors.Is callers")
}

// TestEngineStartFailureLeavesAnyOtherFailureUnmarked
// VALIDATES: a failure Engine.Start returned that is not the plugin server's
// own startup answer (a subsystem, the manager's lifetime) carries no mark, so
// `ze start` prints it with its stage prefix ("error starting engine: ").
// PREVENTS: dropping the only context an unmarked error carries.
func TestEngineStartFailureLeavesAnyOtherFailureUnmarked(t *testing.T) {
	cause := fmt.Errorf("start subsystem l2tp: %w", errors.New("listener in use"))

	_, ok := errors.AsType[pluginStartupFailure](cause)
	require.False(t, ok, "a failure the plugin server did not answer must keep its stage")
}
