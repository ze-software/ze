// Design: docs/architecture/web-interface.md -- web live verify-only and origin plumbing tests
// Related: editor_commit_window.go -- verifyCommitFrom and runCommitFrom

package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCommitVerifyCallsLiveVerifyOnly verifies that Web `commit verify` invokes
// the live verify hook after static validation and renders structured warnings
// without mutating committed config.
//
// VALIDATES: AC-8 -- web commit verify calls live verify-only and formats
// code, severity, subject, message, and fix without applying state.
// PREVENTS: web commit verify ignoring daemon plugin risk warnings.
func TestCommitVerifyCallsLiveVerifyOnly(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	us.editor.SetPreCommitValidate(func(string) error { return nil })

	before, err := mgr.committedConfig()
	require.NoError(t, err)

	var called bool
	var gotOrigin sourceaccess.CommitOrigin
	mgr.SetLiveVerifyHook(func(origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		called = true
		gotOrigin = origin
		assert.Contains(t, candidate, "2.2.2.2")
		return []rpc.VerifyWarning{
			{
				Code:     "static-mgmt-path",
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  "198.51.100.0/24",
				Message:  "static route carries web session",
				Fix:      "commit confirmed 120",
			},
		}, nil
	})

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "2.2.2.2"))
	ans, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitVerify}, nil, "198.51.100.7:54000", "10.255.0.1:443", "")
	require.NoError(t, err)
	assert.True(t, called)
	assert.True(t, ans.hasWarnings)
	assert.False(t, ans.applied)
	assert.Equal(t, sourceaccess.SurfaceWeb, gotOrigin.Surface)
	assert.Equal(t, "198.51.100.7", gotOrigin.RemoteAddr.String())
	assert.Equal(t, "10.255.0.1", gotOrigin.LocalAddr.String())
	assert.Contains(t, ans.message, "[risk] static-mgmt-path 198.51.100.0/24")
	assert.Contains(t, ans.message, "fix: commit confirmed 120")

	after, err := mgr.committedConfig()
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "web commit verify must not mutate committed config")
}

// TestSurfaceCommitOriginPlumbing verifies Web commit origin passes Force and
// Confirmed distinctly into SetCommitOriginHook.
//
// VALIDATES: AC-9 -- web commits propagate Confirmed and Force into origin.
// PREVENTS: web editor dropping Force or Confirmed before daemon reload.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	var origins []sourceaccess.CommitOrigin
	mgr.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
		origins = append(origins, origin)
		return nil
	})

	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "2.2.2.2"))
	ans, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitNow, Force: true}, nil, "198.51.100.7:54000", "10.255.0.1:443", "")
	require.NoError(t, err)
	assert.True(t, ans.applied)
	require.Len(t, origins, 1)
	assert.Equal(t, sourceaccess.SurfaceWeb, origins[0].Surface)
	assert.False(t, origins[0].Confirmed)
	assert.True(t, origins[0].Force)
}

// TestForceDoesNotBypassCheckCommitLockout verifies Force never overrides
// direct management ACL lockout checks on Web commits.
//
// VALIDATES: AC-5 -- direct ACL/VRF lockouts stay hard-gated on Confirmed.
// PREVENTS: web commit now force bypassing CheckCommitLockout.
func TestForceDoesNotBypassCheckCommitLockout(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", "192.0.2.1"))
	_, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitNow, Force: true}, nil, "198.51.100.7:54000", "10.255.0.1:443", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "198.51.100.7")
	assert.Contains(t, err.Error(), "commit confirmed")
}
