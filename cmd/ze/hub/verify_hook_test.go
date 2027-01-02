// Design: docs/architecture/config/transaction-protocol.md -- hub verify/reload hook tests
// Related: verify_hook.go -- newReloadWithOriginFunc, newWebLiveVerifyHook, newAPILiveVerifyHook

package hub

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestVerifyHookAdaptersHandleNilAndPreserveOrigin verifies hub hook adapters
// return nil for nil inputs and preserve CommitOrigin across web and API seams.
//
// VALIDATES: AC-8, AC-9 -- hub verify/reload hook adapters preserve origin
// and degrade cleanly when nil.
// PREVENTS: nil-pointer panics in standalone/web-only mode or dropped origins.
func TestVerifyHookAdaptersHandleNilAndPreserveOrigin(t *testing.T) {
	assert.Nil(t, newReloadWithOriginFunc(nil))
	assert.Nil(t, newWebLiveVerifyHook(nil))
	assert.Nil(t, newAPILiveVerifyHook(nil))
	assert.Nil(t, newLiveVerifyHook(nil, "", nil, nil, nil, pki.LocalCASource{}))

	var gotOrigin sourceaccess.CommitOrigin
	base := func(_ context.Context, origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		gotOrigin = origin
		assert.Equal(t, "cand", candidate)
		return []rpc.VerifyWarning{{Code: "w1", Severity: rpc.VerifyWarningSeverityRisk, Message: "m1"}}, nil
	}
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceWeb, "alice", "198.51.100.7:1234", false, true).WithForce(true)
	webWarnings, err := newWebLiveVerifyHook(base)(origin, "cand")
	require.NoError(t, err)
	require.Len(t, webWarnings, 1)
	assert.True(t, gotOrigin.Force)
	assert.Equal(t, sourceaccess.SurfaceWeb, gotOrigin.Surface)

	apiOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "alice", "198.51.100.8:5678", true, false)
	apiWarnings, err := newAPILiveVerifyHook(base)(apiOrigin, "prev", "cand")
	require.NoError(t, err)
	require.Len(t, apiWarnings, 1)
	assert.True(t, gotOrigin.Confirmed)
	assert.Equal(t, sourceaccess.SurfaceREST, gotOrigin.Surface)
}
