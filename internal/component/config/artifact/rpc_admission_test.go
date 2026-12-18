// Design: docs/architecture/web-interface.md -- closed private artifact command inputs.
package artifact_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestArtifactRPCRefusesUnclaimedTokensBeforeAdmission drives the actual
// dispatcher with undeclared tails and observes the sole owner's files and
// transfers. An ordinary begin/abort remains the accepted-input control.
func TestArtifactRPCRefusesUnclaimedTokensBeforeAdmission(t *testing.T) {
	fixture := newPolicyHTTP(t, nil, false)
	caller := plugin.CallerIdentity{Username: "bob"}
	const begin = "request config artifact upload begin name private.zefs total 1"
	for _, tail := range []string{"account alice", "unclaimed value", "unused"} {
		_, err := fixture.dispatch(t.Context(), caller, begin+" "+tail)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "refusal is not an operator error: %v", err)
		require.Contains(t, refusal.Problem(), tail+", which request config artifact upload begin does not take")
		require.Equal(t, begin, refusal.Fix(), "the fix must be the line without the refused words")
		state := fixture.owner.FixtureState()
		require.Empty(t, state.Workspaces)
		require.Zero(t, state.Bytes)
		require.Zero(t, state.Uploads)
		require.Zero(t, state.Sources)
		require.Zero(t, state.Views)
		require.Empty(t, state.Root, "refused arguments must not allocate private files")
	}
	response, err := fixture.dispatch(t.Context(), caller, begin)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	data, ok := response.Data.(plugin.Map)
	require.True(t, ok)
	transfer, ok := data["transfer"].(string)
	require.True(t, ok)
	require.Len(t, transfer, 64)
	require.Equal(t, 1, fixture.owner.FixtureState().Uploads)
	response, err = fixture.dispatch(t.Context(), caller, "request config artifact upload abort transfer "+transfer)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	require.Zero(t, fixture.owner.FixtureState().Uploads)
}
