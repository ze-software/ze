// Design: docs/guide/authentication.md -- which credential the REST and gRPC API checks
// Related: api_credential.go -- ValidateAPICredential, SetDaemonStoredUser
// Related: mcp_target.go -- MCPListenConfig.SettingsRefusal

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// apiCredentialTree enables one transport of environment.api-server on loopback,
// with token when it is not empty.
func apiCredentialTree(transport, token string) *Tree {
	tree := NewTree()
	block := tree.GetOrCreateContainer("environment").GetOrCreateContainer("api-server")
	if token != "" {
		block.Set("token", token)
	}
	listener := block.GetOrCreateContainer(transport)
	listener.Set("enabled", "true")
	server := NewTree()
	server.Set("ip", loopbackIP)
	server.Set("port", "8081")
	listener.AddListEntry("server", "main", server)
	return tree
}

// setAPITokenEnv sets ze.api-server.token for the rest of the test and restores it.
func setAPITokenEnv(t *testing.T, token string) {
	t.Helper()
	orig := env.Get("ze.api-server.token")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.api-server.token", orig)) })
	require.NoError(t, env.Set("ze.api-server.token", token))
}

// VALIDATES: an enabled REST or gRPC listener with no token and no user is an
// error in a daemon that stores no user, nothing in one that stores a user, and a
// warning, which says what it cannot see, in a check outside the daemon and in a
// daemon context that recorded no answer.
// PREVENTS: a commit that leaves the API down at the next start, and an offline
// check refusing a router whose user comes from `ze init`.
func TestValidateAPICredentialByTarget(t *testing.T) {
	setAPITokenEnv(t, "")
	daemon := DaemonValidationContext(true)
	for _, transport := range []string{"rest", "grpc"} {
		t.Run(transport, func(t *testing.T) {
			tree := apiCredentialTree(transport, "")
			for name, vctx := range map[string]ValidationContext{
				"detached": DetachedValidationContext(), "local file": LocalFileValidationContext(), "daemon, no record": daemon,
			} {
				found := ValidateAPICredential(tree, vctx)
				require.Len(t, found, 1, name)
				assert.Equal(t, diagnostic.CodeConfigAPICredential, found[0].Code, name)
				assert.Equal(t, diagnostic.SeverityWarning, found[0].Severity, name)
				assert.Contains(t, found[0].Message, "127.0.0.1:8081", name)
				assert.Contains(t, found[0].Help, "this check cannot see a user stored by ze init", name)
				assert.NotContains(t, found[0].Fix, "ze init", "a user made there leaves this warning standing")
			}

			t.Cleanup(SetDaemonStoredUser(false))
			found := ValidateAPICredential(tree, daemon)
			require.Len(t, found, 1)
			assert.Equal(t, diagnostic.SeverityError, found[0].Severity)
			assert.Equal(t, `refusing to start API on listener "127.0.0.1:8081" without authentication`, found[0].Message)
			assert.Equal(t, APICredentialFix, found[0].Fix)
			require.Len(t, ValidateAPICredential(tree, DetachedValidationContext()), 1,
				"a check outside the daemon does not read its record")

			t.Cleanup(SetDaemonStoredUser(true))
			assert.Empty(t, ValidateAPICredential(tree, daemon), "a stored user is a credential")
		})
	}
}

// VALIDATES: a configured token, ze.api-server.token and a configured user each
// count as the credential, in and outside the daemon, and a configuration that
// enables no transport has nothing to judge.
// PREVENTS: a refusal of a configuration whose API does start.
func TestValidateAPICredentialCountsEachSource(t *testing.T) {
	setAPITokenEnv(t, "")
	t.Cleanup(SetDaemonStoredUser(false))
	contexts := []ValidationContext{DaemonValidationContext(true), DetachedValidationContext()}

	withUser := apiCredentialTree("rest", "")
	withUser.GetOrCreateContainer("system").GetOrCreateContainer("authentication").AddListEntry("user", "alice", NewTree())
	disabled := apiCredentialTree("rest", "")
	disabled.GetContainer("environment").GetContainer("api-server").GetContainer("rest").Set("enabled", "false")

	for _, vctx := range contexts {
		assert.NotEmpty(t, ValidateAPICredential(apiCredentialTree("rest", ""), vctx), "the control has no credential")
		assert.Empty(t, ValidateAPICredential(apiCredentialTree("rest", "a-token"), vctx))
		assert.Empty(t, ValidateAPICredential(withUser, vctx))
		assert.Empty(t, ValidateAPICredential(disabled, vctx))
		assert.Empty(t, ValidateAPICredential(NewTree(), vctx))
	}
	setAPITokenEnv(t, "env-token")
	for _, vctx := range contexts {
		assert.Empty(t, ValidateAPICredential(apiCredentialTree("rest", ""), vctx))
	}
}

// VALIDATES: auth-mode secret with no secret, and bind-remote with no mode, each
// give the command that adds a secret. The daemon's answer names --mcp-secret, and
// the offline one says that it cannot see the flag and does not offer it.
// PREVENTS: a refusal with no command, and offline advice that leaves the same
// refusal standing.
func TestMCPSettingsRefusalNamesTheCommand(t *testing.T) {
	setMCPSecretEnv(t, "")
	t.Cleanup(SetDaemonMCPSecret(""))
	for name, cfg := range map[string]MCPListenConfig{
		"auth-mode=secret requires secret": {AuthMode: mcpAuthSecret},
		"bind-remote requires auth-mode":   {BindRemote: true},
	} {
		refusal, ok := errors.AsType[*opererr.Error](cfg.SettingsRefusal(DaemonValidationContext(true)))
		require.True(t, ok, name)
		assert.Contains(t, refusal.Problem(), name)
		assert.Equal(t, MCPAuthFix, refusal.Fix(), name)
		assert.Contains(t, refusal.Fix(), "--mcp-secret", name)

		refusal, ok = errors.AsType[*opererr.Error](cfg.SettingsRefusal(DetachedValidationContext()))
		require.True(t, ok, name)
		assert.Contains(t, refusal.Why(), "this check cannot see --mcp-secret", name)
		assert.Equal(t, mcpOfflineAuthFix, refusal.Fix(), name)
	}
}
