// Design: docs/architecture/api/architecture.md -- API config session verify-only and Force lockout tests
// Related: config_session.go -- ConfigSessionManager.Verify and SetCommitOriginHook

package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCommitVerifyCallsLiveVerifyOnly verifies ConfigSessionManager.Verify runs
// static validation and live verify-only without closing or saving the session.
//
// VALIDATES: AC-8 -- API verify returns warnings and leaves session open.
// PREVENTS: verify closing or committing an API config session.
func TestCommitVerifyCallsLiveVerifyOnly(t *testing.T) {
	ed := newFakeEditor()
	mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return ed, nil })
	var gotOrigin sourceaccess.CommitOrigin
	mgr.SetVerifyHook(func(origin sourceaccess.CommitOrigin, _, _ string) ([]rpc.VerifyWarning, error) {
		gotOrigin = origin
		return []rpc.VerifyWarning{
			{
				Code:     "fw-mgmt-rule",
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  "term block-ssh",
				Message:  "rule matches management port 22",
				Fix:      "commit confirmed 120",
			},
		}, nil
	})

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "admin", "198.51.100.7:40000", false, false)
	res, err := mgr.Verify(&ConfigVerifyRequest{Username: "admin", SessionID: id, Origin: origin})
	require.NoError(t, err)
	assert.True(t, res.Valid)
	require.Len(t, res.Warnings, 1)
	assert.Equal(t, "fw-mgmt-rule", res.Warnings[0].Code)
	assert.Equal(t, sourceaccess.SurfaceREST, gotOrigin.Surface)
	assert.False(t, ed.saved, "verify must not save")
	assert.Empty(t, ed.stagedContent, "verify must not stage")

	// Session must remain open for a follow-up diff or commit.
	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	require.NoError(t, err)
}

// TestForceDoesNotBypassCheckCommitLockout verifies Force on an API commit
// origin never overrides direct ACL/VRF lockout checks in CheckCommitLockout.
//
// VALIDATES: AC-5 -- Force stays distinct from Confirmed in API sessions.
// PREVENTS: Force disabling sourceaccess.CheckCommitLockout.
func TestForceDoesNotBypassCheckCommitLockout(t *testing.T) {
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "admin", "198.51.100.7:40000", false, false).WithForce(true)
	candidate := map[string]any{
		"environment": map[string]any{
			"api-server": map[string]any{
				"rest": map[string]any{
					"allow-from": []string{"192.0.2.1"},
				},
			},
		},
	}
	err := sourceaccess.CheckCommitLockout(origin, nil, candidate)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "198.51.100.7")
	assert.Contains(t, err.Error(), "commit confirmed")
}
