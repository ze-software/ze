// Design: docs/architecture/hub-architecture.md -- Management commit lockout guard for daemon data RPCs
// Related: data_rpc.go -- checkDaemonConfigLockout and commandCommitOrigin

package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	_ "github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/ssh/yang"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	lockoutRPCBaseConfig = "environment {\n\tssh {\n\t\tallow-from [ 198.51.100.0/24 ];\n\t}\n}\n"
	lockoutRPCDenyConfig = "environment {\n\tssh {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n"
	lockoutRPCSafeConfig = "environment {\n\tssh {\n\t\tallow-from [ 198.51.100.7 ];\n\t}\n}\n"
)

// VALIDATES: AC-19 -- update data config from an SSH peer refuses a config that
// would lock out that SSH peer before staging or reloading, while allowing a
// config that still admits the peer and allowing verified local console imports.
// PREVENTS: remote command bridges (ze data import / update data config)
// bypassing the management commit lockout guard.
func TestUpdateDataConfigRefusesOwnSSHSource(t *testing.T) {
	var store storage.Storage
	var configPath string
	reloaded := false
	store, configPath = dataRPCStore(t, func(context.Context) error {
		reloaded = true
		return storage.PromoteCandidate(store, configPath)
	})
	_, err := storage.RestoreConfig(store, configPath, []byte(lockoutRPCBaseConfig))
	require.NoError(t, err)

	sshCtx := &plugindispatch.CommandContext{
		RequestContext: t.Context(),
		Surface:        audit.SSH,
		RemoteAddr:     "198.51.100.7:54321",
	}

	// Self-locking config is refused before staging or reload.
	resp, err := handleDataConfigUpdate(sshCtx, configArgs(t, importOwnName, lockoutRPCDenyConfig))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "198.51.100.7")
	assert.Contains(t, resp.Error, "ssh")
	assert.Contains(t, resp.Error, "from an SSH or web session")
	assert.False(t, reloaded, "refused import must not stage or reload")
	requireActive(t, store, configPath, lockoutRPCBaseConfig)

	// Safe config including the SSH peer succeeds.
	resp, err = handleDataConfigUpdate(sshCtx, configArgs(t, importOwnName, lockoutRPCSafeConfig))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusDone, resp.Status)
	assert.True(t, reloaded)
	requireActive(t, store, configPath, lockoutRPCSafeConfig)

	// Verified local console can still import any config.
	localCtx := &plugindispatch.CommandContext{
		RequestContext: sourceaccess.WithCommitOrigin(t.Context(), sourceaccess.LocalCommitOrigin()),
	}
	resp, err = handleDataConfigUpdate(localCtx, configArgs(t, importOwnName, lockoutRPCDenyConfig))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusDone, resp.Status)
	requireActive(t, store, configPath, lockoutRPCDenyConfig)
}

// VALIDATES: AC-19 -- request data config rollback refuses rolling back to a
// revision that would lock out the committing SSH peer before staging or reload.
// PREVENTS: indexed rollback bypassing the management commit lockout guard.
func TestRollbackDaemonConfigRefusesOwnSSHSource(t *testing.T) {
	var store storage.Storage
	var configPath string
	reloaded := false
	store, configPath = dataRPCStore(t, func(context.Context) error {
		reloaded = true
		return storage.PromoteCandidate(store, configPath)
	})
	// Revision 1 is dataRPCStore's active config; historical revision 2 locks out 198.51.100.7.
	require.NoError(t, store.WriteVersion(configPath, []byte(lockoutRPCDenyConfig), time.Now().Add(-time.Hour)))

	target := dataRPC.Load()
	require.NotNil(t, target)

	sshCtx := &plugindispatch.CommandContext{
		RequestContext: t.Context(),
		Surface:        audit.SSH,
		RemoteAddr:     "198.51.100.7:54321",
	}
	resp := rollbackDaemonConfig(sshCtx, target, importOwnName, 2)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "198.51.100.7")
	assert.Contains(t, resp.Error, "ssh")
	assert.False(t, reloaded, "refused rollback must not reload")
	requireActive(t, store, configPath, importActiveText)
}

// VALIDATES: AC-19 -- an unparseable candidate or running configuration on a
// remote daemon config import, rollback, or restore fails closed with an
// opererr rather than bypassing the management lockout check.
// PREVENTS: malformed config text slipping past checkDaemonConfigLockout.
func TestDaemonConfigLockoutFailsClosedOnUnparseableConfig(t *testing.T) {
	t.Run("unparseable candidate from SSH peer is refused before reload", func(t *testing.T) {
		var store storage.Storage
		var configPath string
		reloaded := false
		store, configPath = dataRPCStore(t, func(context.Context) error {
			reloaded = true
			return storage.PromoteCandidate(store, configPath)
		})
		_, err := storage.RestoreConfig(store, configPath, []byte(lockoutRPCBaseConfig))
		require.NoError(t, err)

		sshCtx := &plugindispatch.CommandContext{
			RequestContext: t.Context(),
			Surface:        audit.SSH,
			RemoteAddr:     "198.51.100.7:54321",
		}
		resp, err := handleDataConfigUpdate(sshCtx, configArgs(t, importOwnName, "environment { ssh {"))
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, resp.Status)
		assert.True(t, strings.HasPrefix(resp.Error, "update data config: "+importOwnName+" was not imported\n"),
			"the refusal must open with what was not imported: %s", resp.Error)
		assert.Contains(t, resp.Error, "could not be parsed")
		// commit confirmed parses the config too, so it is no fix for a config
		// that does not parse.
		assert.Equal(t, "fix: ze config validate <file>", lastLine(resp.Error))
		assert.False(t, reloaded, "unparseable candidate must fail closed before staging or reload")
		requireActive(t, store, configPath, lockoutRPCBaseConfig)
	})

	t.Run("unparseable stored revision names the rollback it refuses", func(t *testing.T) {
		var store storage.Storage
		var configPath string
		reloaded := false
		store, configPath = dataRPCStore(t, func(context.Context) error {
			reloaded = true
			return storage.PromoteCandidate(store, configPath)
		})
		require.NoError(t, store.WriteVersion(configPath, []byte("environment { ssh {"), time.Now().Add(-time.Hour)))

		sshCtx := &plugindispatch.CommandContext{
			RequestContext: t.Context(),
			Surface:        audit.SSH,
			RemoteAddr:     "198.51.100.7:54321",
		}
		resp := rollbackDaemonConfig(sshCtx, dataRPC.Load(), importOwnName, 2)
		require.Equal(t, zePlugin.StatusError, resp.Status)
		assert.True(t, strings.HasPrefix(resp.Error, "request data config rollback: "+importOwnName+" was not rolled back\n"), resp.Error)
		assert.Contains(t, resp.Error, "could not be parsed")
		assert.Equal(t, "fix: show config history "+importOwnName, lastLine(resp.Error))
		assert.False(t, reloaded, "unparseable revision must not reload")
		requireActive(t, store, configPath, importActiveText)
	})

	t.Run("unparseable running config with missing remote identity is refused", func(t *testing.T) {
		var store storage.Storage
		var configPath string
		reloaded := false
		store, configPath = dataRPCStore(t, func(context.Context) error {
			reloaded = true
			return storage.PromoteCandidate(store, configPath)
		})
		const brokenRunning = "environment { ssh {"
		_, err := storage.RestoreConfig(store, configPath, []byte(brokenRunning))
		require.NoError(t, err)

		sshNoAddr := &plugindispatch.CommandContext{
			RequestContext: t.Context(),
			Surface:        audit.SSH,
			RemoteAddr:     "",
		}
		// Unrelated candidate would be allowed if previous parse failure fell back to nil.
		resp, err := handleDataConfigUpdate(sshNoAddr, configArgs(t, importOwnName, "bgp {\n\trouter-id 10.0.0.1;\n}\n"))
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, importOwnName+" was not imported")
		assert.Contains(t, resp.Error, "cannot read the running configuration")
		assert.Contains(t, resp.Error, "could not be parsed")
		assert.Contains(t, resp.Error, "ze config validate")
		assert.Contains(t, resp.Error, "commit confirmed")
		assert.False(t, reloaded, "unparseable running config with missing remote identity must fail closed")
		requireActive(t, store, configPath, brokenRunning)
	})
}

// VALIDATES: a managed device refuses own-config daemon import and rollback
// with storage.ErrConfigFrozen before the lockout guard parses candidate text.
// PREVENTS: a managed hub or managed client returning a lockout parse error
// instead of "this device is managed by a hub" / "fix: request fleet disable".
func TestManagedDeviceFreezePrecedesLockoutCheck(t *testing.T) {
	var store storage.Storage
	var configPath string
	reloaded := false
	store, configPath = dataRPCStore(t, func(context.Context) error {
		reloaded = true
		return storage.PromoteCandidate(store, configPath)
	})
	require.NoError(t, store.WriteVersion(configPath, []byte("unparseable historical revision {"), time.Now().Add(-time.Hour)))
	require.NoError(t, store.WriteKey(zefs.KeyInstanceManaged.Pattern, []byte("true")))

	target := dataRPC.Load()
	require.NotNil(t, target)
	target.Store = storage.BindConfigSource(store, configPath, storage.ConfigSourceStored)

	sshCtx := &plugindispatch.CommandContext{
		RequestContext: t.Context(),
		Surface:        audit.SSH,
		RemoteAddr:     "198.51.100.7:54321",
	}

	resp, err := handleDataConfigUpdate(sshCtx, configArgs(t, importOwnName, "the hub's own configuration, edited"))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "this device is managed by a hub")
	assert.Equal(t, "fix: request fleet disable", lastLine(resp.Error))
	assert.False(t, reloaded, "frozen import must not reload")

	rollbackResp := rollbackDaemonConfig(sshCtx, target, importOwnName, 2)
	require.Equal(t, zePlugin.StatusError, rollbackResp.Status)
	assert.Contains(t, rollbackResp.Error, "this device is managed by a hub")
	assert.Equal(t, "fix: request fleet disable", lastLine(rollbackResp.Error))
	assert.False(t, reloaded, "frozen rollback must not reload")
}

// VALIDATES: during rescue, update data config runs the rescue gate inside
// confirm.WriteOutside before freeze and lockout checks, returning the rescue
// refusal instead of a lockout refusal for a self-locking replacement.
// PREVENTS: importDaemonConfig reporting a lockout error while Ze runs an
// earlier configuration (matching rollbackDaemonConfig).
func TestUpdateDataConfigRescuePrecedesLockout(t *testing.T) {
	var store storage.Storage
	var configPath string
	reloaded := false
	store, configPath = dataRPCStore(t, func(context.Context) error {
		reloaded = true
		return storage.PromoteCandidate(store, configPath)
	})
	_, err := storage.RestoreConfig(store, configPath, []byte(lockoutRPCBaseConfig))
	require.NoError(t, err)

	window := confirm.NewWindow(func([]byte) error { return nil }, confirmNopRecorder{})
	t.Cleanup(window.Stop)
	rescueErr := opererr.New("the configuration was not changed: Ze runs an earlier configuration", "refused startup text", "ze signal reload")
	window.SetRescueGate(func(confirm.WriteKind) error { return rescueErr })

	target := dataRPC.Load()
	require.NotNil(t, target)
	target.Window = func() *confirm.Window { return window }

	sshCtx := &plugindispatch.CommandContext{
		RequestContext: t.Context(),
		Surface:        audit.SSH,
		RemoteAddr:     "198.51.100.7:54321",
	}

	resp, err := handleDataConfigUpdate(sshCtx, configArgs(t, importOwnName, lockoutRPCDenyConfig))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "earlier configuration")
	assert.NotContains(t, resp.Error, "198.51.100.7")
	assert.False(t, reloaded, "rescued import must not reload")
}
