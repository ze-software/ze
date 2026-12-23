//go:build ze_mcp && ze_rest && ze_grpc

// Design: docs/guide/authentication.md -- what a running daemon counts as a credential at commit
// Related: main.go -- runYANGConfig records --mcp-token and the stored user
// Related: api.go -- configValidationHook, the commit check of the REST and gRPC sessions
// Related: config_validation_mcp_test.go -- the same check over records the test makes itself

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/zefs"
)

// commitVerdictsAfterBoot boots a daemon on config through runYANGConfig, asks its
// commit check about each candidate while it runs, stops it with `request
// shutdown`, and answers the verdicts in order. The credentials of the environment
// are empty, so only the store, the flag and the candidate can hold one.
//
// The registry holds one service, which asks the questions, so no MCP listener
// opens and the test needs no port.
func commitVerdictsAfterBoot(t *testing.T, store storage.Storage, config, mcpToken string, candidates ...string) []error {
	t.Helper()
	t.Chdir(t.TempDir())
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	withCleanRegistry(t)
	stopRestartCause.Store(nil)
	rebootRequested.Store(false)
	t.Cleanup(func() {
		resetServicesNotStarted()
		stopRestartCause.Store(nil)
		rebootRequested.Store(false)
	})
	for key, value := range map[string]string{"ze.config.dir": t.TempDir(), "ze.mcp.secret": ""} {
		original := env.Get(key)
		t.Cleanup(func() { require.NoError(t, env.Set(key, original)) })
		require.NoError(t, env.Set(key, value))
	}

	var verdicts []error
	registerService("commit-check", func(deps *serviceDeps) (Service, error) {
		check := configValidationHook("test.conf")
		for _, candidate := range candidates {
			verdicts = append(verdicts, check(config, candidate))
		}
		response, err := deps.Dispatch(t.Context(),
			plugin.CallerIdentity{Username: "admin", Authorizer: authz.StoreAuthorizer{
				Store: daemonRestartSurfacePolicy(),
			}}, "request shutdown")
		require.NoError(t, err)
		require.NotNil(t, response)
		require.Equal(t, plugin.StatusDone, response.Status)
		response.TransportComplete()
		return &cleanupResultService{name: "commit-check", calls: new([]string)}, nil
	}, nil)

	var exit int
	stderr := captureHubStderr(t, func() {
		exit = runYANGConfig(store, "-", []byte(config), nil, 0, -1, false, false, "", false, "", mcpToken, false, nil)
	})
	require.Zero(t, exit, "the daemon must boot and stop cleanly: %s", stderr)
	require.Len(t, verdicts, len(candidates), "the boot must reach the commit check: %s", stderr)
	return verdicts
}

// VALIDATES: a daemon started with --mcp-token accepts a commit of the
// configuration it runs, which enables MCP and names no secret. One started
// without the flag refuses that commit, with the fix that adds a secret.
// PREVENTS: a boot that does not record the flag, so that the daemon refuses every
// commit of its own configuration.
//
// Method: each case first records the opposite answer, so the verdict can only
// come from what the boot recorded.
//
// MUTATION: remove the SetDaemonMCPSecret call from runYANGConfig.
func TestBootRecordsTheMCPTokenForTheCommitCheck(t *testing.T) {
	const running = `environment { mcp { enabled true; server main { ip 127.0.0.1; port 9718; } } }`

	t.Run("started with the flag", func(t *testing.T) {
		t.Cleanup(zeconfig.SetDaemonMCPSecret(""))
		verdicts := commitVerdictsAfterBoot(t, newTestStore(t), running, "flag-secret", running)
		assert.NoError(t, verdicts[0])
	})
	t.Run("started without the flag", func(t *testing.T) {
		t.Cleanup(zeconfig.SetDaemonMCPSecret("earlier-secret"))
		verdicts := commitVerdictsAfterBoot(t, newTestStore(t), running, "", running)
		require.Error(t, verdicts[0])
		assert.Contains(t, verdicts[0].Error(), `refusing to start MCP on listener "127.0.0.1:9718" without authentication`)
		assert.Contains(t, verdicts[0].Error(), zeconfig.MCPAuthFix)
	})
}

// VALIDATES: a daemon whose store holds no user refuses a commit that enables REST
// or gRPC with no token and no user, with the fix that adds a credential. One
// whose store holds the user `ze init` writes accepts both commits.
// PREVENTS: a boot that does not record the stored user, so that the daemon only
// warns and the commit leaves the API down at the next start.
//
// Method: each case first records the opposite answer, so the verdict can only
// come from what the boot recorded.
//
// MUTATION: remove the SetDaemonStoredUser call from runYANGConfig.
func TestBootRecordsTheStoredUserForTheCommitCheck(t *testing.T) {
	const running = `environment { }`
	const rest = `environment { api-server { rest { enabled true; server main { ip 127.0.0.1; port 8081; } } } }`
	const grpc = `environment { api-server { grpc { enabled true; server main { ip 127.0.0.1; port 50051; } } } }`

	t.Run("no stored user", func(t *testing.T) {
		t.Cleanup(zeconfig.SetDaemonStoredUser(true))
		verdicts := commitVerdictsAfterBoot(t, newTestStore(t), running, "", rest, grpc)
		for i, listener := range []string{"127.0.0.1:8081", "127.0.0.1:50051"} {
			require.Error(t, verdicts[i], listener)
			assert.Contains(t, verdicts[i].Error(), `refusing to start API on listener "`+listener+`" without authentication`)
			assert.Contains(t, verdicts[i].Error(), zeconfig.APICredentialFix)
		}
	})
	t.Run("stored user", func(t *testing.T) {
		t.Cleanup(zeconfig.SetDaemonStoredUser(false))
		hash, err := bcrypt.GenerateFromPassword([]byte("stored-pass"), bcrypt.MinCost)
		require.NoError(t, err)
		store := newTestStore(t)
		require.NoError(t, store.WriteFile(zefs.KeyLocalAdminUsername.Pattern, []byte("admin"), 0))
		require.NoError(t, store.WriteFile(zefs.KeyLocalAdminPassword.Pattern, hash, 0))
		verdicts := commitVerdictsAfterBoot(t, store, running, "", rest, grpc)
		assert.NoError(t, verdicts[0], "rest")
		assert.NoError(t, verdicts[1], "grpc")
	})
}
