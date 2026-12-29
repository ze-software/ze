// Design: docs/architecture/plugin/rib-storage-design.md -- the receive store of a network instance that left the configuration
// Related: instance_removal_test.go -- the same removal without the plugin's callbacks
// Related: rib.go -- runAdjRIBInPlugin, which registers dropRemovedInstances

package adj_rib_in

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// gatesToldIn answers the validation gates the plugin announced, by instance.
func gatesToldIn(t *testing.T, engine *pluginengine.Engine) map[string][]bool {
	t.Helper()
	told := map[string][]bool{}
	for _, call := range engine.RPCs() {
		if call.Method != rpc.MethodEmitEvent {
			continue
		}
		var input rpc.EmitEventInput
		require.NoError(t, json.Unmarshal(call.Params, &input))
		if input.EventType != ribevents.EventValidationGate {
			continue
		}
		var state ribevents.ValidationGateState
		require.NoError(t, json.Unmarshal([]byte(input.Event), &state))
		told[input.NetworkInstance] = append(told[input.NetworkInstance], state.Enabled)
	}
	return told
}

// VALIDATES: the plugin drops the store of a removed instance at the last step
// of the commit, not before, and tells the default instance and red that nothing
// validates any more.
// PREVENTS: dropRemovedInstances correct and never called.
// Method: the plugin's entry point, on both transports of the SDK.
//
// MUTATION: remove the OnConfigCommitted registration in runAdjRIBInPlugin.
func TestCommitOfARemovedInstanceClosesTheGate(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			previous := rpc.GetBatchValidator()
			t.Cleanup(func() {
				rpc.RegisterBatchValidator(previous)
				ribevents.RegisterValidationLookup(nil, nil)
			})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			engine := pluginengine.Start(t, transport, runAdjRIBInPlugin)
			_, err := engine.ExecuteInInstance(ctx, "red", gateEnable, nil)
			require.NoError(t, err)
			before := gatesToldIn(t, engine)
			require.Equal(t, []bool{true}, before["red"])

			for _, step := range []struct {
				method string
				params any
			}{
				{"ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`}}}},
				{"ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: instanceRootBGP, NetworkInstance: "red", Removed: `{}`}}}},
			} {
				_, err = engine.Callback(ctx, step.method, step.params)
				require.NoError(t, err, step.method)
			}
			require.Equal(t, before, gatesToldIn(t, engine), "the commit can still roll back")

			_, err = engine.Callback(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": "remove-red"})
			require.NoError(t, err)
			after := gatesToldIn(t, engine)
			assert.Equal(t, []bool{true, false}, after["red"])
			assert.Equal(t, append(before[""], false), after[""])
		})
	}
}
