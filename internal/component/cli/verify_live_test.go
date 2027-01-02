// Design: docs/architecture/config/transaction-protocol.md -- CLI live verify-only and origin plumbing tests
// Related: verify_live.go -- FormatVerifyWarning and FormatVerifyWarnings
// Related: model_commands_commit.go -- cmdCommitVerify and commit reload origin

package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCommitVerifyCallsLiveVerifyOnly verifies that SSH `commit verify` invokes
// the live verify hook after static validation and renders structured warnings
// without mutating committed config.
//
// VALIDATES: AC-8 -- commit verify runs static validation and live verify-only
// and formats code, severity, subject, message, and fix without applying state.
// PREVENTS: commit verify silently skipping live plugin risk checks.
func TestCommitVerifyCallsLiveVerifyOnly(t *testing.T) {
	f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
	alice := f.model(t, "alice")
	alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))

	before := f.active(t)
	var called bool
	var gotOrigin sourceaccess.CommitOrigin
	var gotCandidate string
	alice.editor.SetLiveVerifyHook(func(_ context.Context, origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		called = true
		gotOrigin = origin
		gotCandidate = candidate
		return []rpc.VerifyWarning{
			{
				Code:     "bgp-mgmt-path",
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  "peer peer1",
				Message:  "peer carries the route to 198.51.100.7",
				Fix:      "commit confirmed 120",
			},
		}, nil
	})

	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "2.2.2.2"))
	res, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitVerify})
	require.NoError(t, err)
	assert.True(t, called)
	assert.Equal(t, sourceaccess.SurfaceSSH, gotOrigin.Surface)
	assert.False(t, gotOrigin.Confirmed)
	assert.False(t, gotOrigin.Force)
	assert.Contains(t, gotCandidate, "2.2.2.2")
	assert.Contains(t, res.statusMessage, "nothing was applied")
	assert.Contains(t, res.statusMessage, "1 warning(s)")
	assert.Contains(t, res.output, "[risk] bgp-mgmt-path peer peer1")
	assert.Contains(t, res.output, "peer carries the route to 198.51.100.7")
	assert.Contains(t, res.output, "fix: commit confirmed 120")
	assert.Equal(t, before, f.active(t), "commit verify must not mutate active config")
}

// TestSurfaceCommitOriginPlumbing verifies that Confirmed and Force plumb into
// the daemon reload origin hook for SSH session commits.
//
// VALIDATES: AC-9 -- SSH commit origin carries Confirmed and Force distinctly.
// PREVENTS: Force or Confirmed being dropped before reaching TxCoordinator.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
	var origins []sourceaccess.CommitOrigin
	alice := f.model(t, "alice")
	alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))
	alice.editor.SetReloadWithOriginNotifier(func(origin sourceaccess.CommitOrigin) error {
		origins = append(origins, origin)
		return storage.PromoteCandidate(f.store, f.configPath)
	})

	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "2.2.2.2"))
	_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow, Force: true})
	require.NoError(t, err)
	require.Len(t, origins, 1)
	assert.Equal(t, sourceaccess.SurfaceSSH, origins[0].Surface)
	assert.False(t, origins[0].Confirmed)
	assert.True(t, origins[0].Force)

	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "3.3.3.3"))
	_, err = alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: 120})
	require.NoError(t, err)
	require.Len(t, origins, 2)
	assert.True(t, origins[1].Confirmed)
	assert.False(t, origins[1].Force)
}

// TestForceDoesNotBypassCheckCommitLockout verifies that Force never overrides
// direct management ACL lockout checks in sourceaccess.CheckCommitLockout.
//
// VALIDATES: AC-5 -- direct ACL/VRF lockouts remain hard-gated on Confirmed.
// PREVENTS: commit now force bypassing CheckCommitLockout.
func TestForceDoesNotBypassCheckCommitLockout(t *testing.T) {
	f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
	alice := f.model(t, "alice")
	alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))
	before := f.active(t)

	require.NoError(t, alice.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))
	_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow, Force: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "198.51.100.7")
	assert.Contains(t, err.Error(), "commit confirmed")
	assert.Equal(t, before, f.active(t))
}
