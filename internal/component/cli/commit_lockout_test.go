// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard CLI tests
// Related: editor_commit.go -- pre-commit lockout check on session commits
// Related: model_commands_commit.go -- CommitOrigin plumbing on CLI Model

// Tests for the management commit lockout guard (AC-19, Decision 5) across the
// interactive CLI Model and session Editor.
//
// VALIDATES: AC-19 -- plain remote commits (including commit now force) that
// would refuse the committing session's peer address via direct allow-from /
// deny-from or via a policy address-group edit are refused before persistence;
// confirmed commits accept; verified local console commits accept without a
// remote address; and remote commits with missing or malformed transport
// identity require confirmation when changing management source access while
// still allowing unrelated changes.
package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/ssh/yang"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const testLockoutGroupConfig = `policy {
	address-group ops {
		cidr [ 198.51.100.0/24 ];
	}
}
environment {
	ssh {
		allow-from [ @ops ];
	}
}
` + testValidBGPConfigSimplePeer

func newLockoutWindowFixture(t *testing.T, initialConfig string) *windowFixture {
	t.Helper()
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(initialConfig), 0o600))
	f := &windowFixture{store: newTestTreeStore(t, configPath), configPath: configPath}
	revert := func(rollback []byte) error {
		if _, err := storage.WriteCandidateVersion(f.store, configPath, rollback, time.Now()); err != nil {
			return err
		}
		return storage.PromoteCandidate(f.store, configPath)
	}
	f.recorder = &memoryRecorder{}
	f.window = confirm.NewWindow(revert, f.recorder)
	t.Cleanup(f.window.Stop)
	return f
}

// VALIDATES: AC-19 -- a plain SSH commit (and commit now force) whose candidate
// would refuse the committing peer address directly or via policy address-group
// is refused with an opererr naming address, surface, why, and fix, leaving
// the active config unchanged.
// PREVENTS: plain or forced remote commits locking out the operator's SSH session.
func TestCommitRefusesOwnSource(t *testing.T) {
	t.Run("direct allow-from refuses plain and force commit", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
		alice := f.model(t, "alice")
		alice.SetAuditRecorder(nil, audit.SSH, "alice", "198.51.100.7:54321")
		before := f.active(t)

		require.NoError(t, alice.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))

		// Plain commit now is refused.
		_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "ssh")
		assert.Contains(t, err.Error(), "this session could not reconnect")
		assert.Contains(t, err.Error(), "commit confirmed")
		assert.Equal(t, before, f.active(t), "refused plain commit must not persist changes")

		// commit now force is NOT a confirmed commit and must still refuse.
		_, err = alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow, Force: true})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "commit confirmed")
		assert.Equal(t, before, f.active(t), "commit now force must not bypass lockout guard")
	})

	t.Run("group-only edit excluding own source refuses plain commit", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testLockoutGroupConfig)
		alice := f.model(t, "alice")
		alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))
		before := f.active(t)

		require.NoError(t, alice.editor.DeleteByPath([]string{"policy", "address-group", "ops", "cidr", "198.51.100.0/24"}))
		require.NoError(t, alice.editor.SetValue([]string{"policy", "address-group", "ops"}, "cidr", "192.0.2.0/24"))

		_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "ssh")
		assert.Contains(t, err.Error(), "commit confirmed")
		assert.Equal(t, before, f.active(t), "refused group-only edit must not persist changes")
	})
}

// VALIDATES: AC-19 -- a confirmed commit (commit confirmed <seconds>) over SSH
// accepts a candidate that would refuse the committing peer address (both direct
// and group-only edits) because automatic rollback protects the operator.
// PREVENTS: lockout guard blocking intentional access-list cutovers under
// confirmed commit.
func TestConfirmedCommitAcceptsOwnSource(t *testing.T) {
	t.Run("direct allow-from accepted on confirmed commit", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
		alice := f.model(t, "alice")
		alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))

		require.NoError(t, alice.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))

		result, err := alice.cmdCommitRequest(confirmedRequest(60, false))
		require.NoError(t, err)
		assert.Contains(t, result.statusMessage, "Confirm within 60s")
		assert.Contains(t, f.active(t), "192.0.2.1")
	})

	t.Run("group-only edit accepted on confirmed commit", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testLockoutGroupConfig)
		alice := f.model(t, "alice")
		alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))

		require.NoError(t, alice.editor.DeleteByPath([]string{"policy", "address-group", "ops", "cidr", "198.51.100.0/24"}))
		require.NoError(t, alice.editor.SetValue([]string{"policy", "address-group", "ops"}, "cidr", "192.0.2.0/24"))

		result, err := alice.cmdCommitRequest(confirmedRequest(60, false))
		require.NoError(t, err)
		assert.Contains(t, result.statusMessage, "Confirm within 60s")
		assert.Contains(t, f.active(t), "192.0.2.0/24")
	})
}

// VALIDATES: AC-19 -- a positively verified local console commit (no network
// socket) may restrict SSH source access freely without a remote address or
// confirmed commit.
// PREVENTS: local console or offline recovery being blocked by remote lockout rules.
func TestVerifiedLocalConsoleMayCommitWithoutRemoteAddress(t *testing.T) {
	f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
	console := f.model(t, "root")
	console.SetCommitOrigin(sourceaccess.LocalCommitOrigin())

	require.NoError(t, console.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))

	result, err := console.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	assert.Contains(t, result.statusMessage, "Session committed:")
	assert.Contains(t, f.active(t), "192.0.2.1")
}

// VALIDATES: AC-19 -- a remote commit whose transport identity is missing or
// malformed refuses plain management source-access edits, accepts them under
// commit confirmed, and still permits unrelated edits on plain commit.
// PREVENTS: empty or malformed remote peer addresses bypassing the lockout guard.
func TestRemoteCommitMissingIdentityRequiresConfirmation(t *testing.T) {
	t.Run("SSH missing identity allows unrelated plain commit", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
		alice := f.model(t, "alice")
		alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "", false, true))

		require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		result, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
		require.NoError(t, err)
		assert.Contains(t, result.statusMessage, "Session committed:")
		assert.Contains(t, f.active(t), "9.9.9.9")
	})

	t.Run("SSH malformed identity refuses SSH access edit on plain commit and accepts confirmed", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
		alice := f.model(t, "alice")
		alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "not-an-ip", false, true))
		before := f.active(t)

		require.NoError(t, alice.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))
		_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ssh")
		assert.Contains(t, err.Error(), "commit confirmed")
		assert.Equal(t, before, f.active(t))

		confirmedResult, err := alice.cmdCommitRequest(confirmedRequest(60, false))
		require.NoError(t, err)
		assert.Contains(t, confirmedResult.statusMessage, "Confirm within 60s")
		assert.Contains(t, f.active(t), "192.0.2.1")
	})

	t.Run("unknown surface missing identity refuses any management access change", func(t *testing.T) {
		f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
		alice := f.model(t, "alice")
		// Zero CommitOrigin: unknown surface, no RemoteAddr, not LocalVerified.
		alice.SetCommitOrigin(sourceaccess.CommitOrigin{SupportsConfirm: true})
		before := f.active(t)

		require.NoError(t, alice.editor.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))
		_, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ssh")
		assert.Contains(t, err.Error(), "commit confirmed")
		assert.Equal(t, before, f.active(t))
	})
}
