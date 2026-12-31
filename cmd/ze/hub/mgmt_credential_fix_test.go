//go:build ze_rest

// Design: docs/guide/authentication.md -- the fix each refused management listener carries
// Related: mgmt_guard.go -- reportMgmtRefusals, withRestart, mcpUnservable
// Related: mgmt_auth_reload.go -- mcpAuthReloader
// Related: listener_migrate.go -- checkServiceExposure

package hub

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// restartStep is the end of every fix for a listener that a systemd ze left down.
const restartStep = ", then restart ze: sudo systemctl restart ze"

// VALIDATES: the report of a listener the boot guard refused, on the terminal and
// in the record `ze doctor` reads, ends its fix with the restart command. An
// inconsistent MCP block with a fix of its own does too, and one without keeps
// its cause.
// PREVENTS: an operator setting the credential and waiting for a listener that
// only a restart opens.
func TestRefusedMgmtListenerFixEndsWithTheRestart(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)

	_, down := filterMgmtListener(mgmtListener{
		service: "API", addrs: []string{"127.0.0.1:8081"}, remedy: zeconfig.APICredentialFix,
	})
	require.Len(t, down, 1)
	var console bytes.Buffer
	reportMgmtRefusals(slog.New(slog.DiscardHandler), &console, down)

	want := zeconfig.APICredentialFix + restartStep
	recorded := servicesNotStartedSnapshot()
	require.Len(t, recorded, 1)
	assert.Equal(t, want, recorded[0].problem.Fix())
	assert.Contains(t, console.String(), "fix: "+want)

	noMode := zeconfig.MCPListenConfig{BindRemote: true}.Validate()
	require.Error(t, noMode)
	assert.Equal(t, zeconfig.MCPAuthFix+restartStep, mcpUnservable("test.conf", noMode).Fix())

	noServer := zeconfig.MCPListenConfig{AuthMode: "oauth"}.Validate()
	require.Error(t, noServer)
	assert.ErrorIs(t, mcpUnservable("test.conf", noServer), noServer)
}

// VALIDATES: a reload that would move a listener with no login off loopback is
// refused with a fix for that service.
// PREVENTS: a refusal that names the address and not what to do about it.
func TestCheckServiceExposureOffLoopbackNamesAFix(t *testing.T) {
	for name, fix := range map[string]string{
		svcWeb:  "set environment web server <name> ip 127.0.0.1",
		svcMCP:  zeconfig.MCPAuthFix,
		svcREST: zeconfig.APICredentialFix,
		svcGRPC: zeconfig.APICredentialFix,
	} {
		refusal, ok := opererrOf(checkServiceExposure(name, defaultEndpoints([]string{"192.0.2.1:8080"}), false, true))
		require.True(t, ok, name)
		assert.Equal(t, name+` listener "192.0.2.1:8080" cannot serve a non-loopback address without authentication`,
			refusal.Problem())
		assert.Equal(t, fix, refusal.Fix(), name)
	}
}

// opererrOf answers err as the operator error it is.
func opererrOf(err error) (*opererr.Error, bool) {
	return errors.AsType[*opererr.Error](err)
}

// VALIDATES: a reload that takes the last credential from a running MCP server
// says that MCP would have none, and gives the command that keeps the one it
// runs with. A secret from --mcp-token still counts, so the same edit is no
// change there.
// PREVENTS: the advice to restart ze, which would leave MCP down.
func TestMCPReloadThatRemovesTheLastCredentialKeepsIt(t *testing.T) {
	secret := zeconfig.MCPListenConfig{AuthMode: "secret", Secret: "running-secret"}
	list := zeconfig.MCPListenConfig{
		AuthMode: "secret-list", Identities: []zeconfig.MCPIdentity{{Name: "alice", Secret: "alice-secret"}},
	}
	oauth := zeconfig.MCPListenConfig{
		AuthMode: "oauth", OAuth: zeconfig.MCPOAuthConfig{AuthorizationServer: "https://as.example"},
	}
	for _, tc := range []struct {
		name string
		boot zeconfig.MCPListenConfig
		mode string
		fix  string
	}{
		{"mode and secret removed", secret, "", "set environment mcp secret <secret>"},
		{"secret removed", secret, "secret", "set environment mcp secret <secret>"},
		{"last identity removed", list, "secret-list", "set environment mcp identity <name> secret <secret>"},
		{"authorization server removed", oauth, "oauth", "set environment mcp oauth authorization-server <url>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := mcpAuthReloader(&mgmtAuthInputs{mcpConfigBase: tc.boot})(mcpSettingsTree(tc.mode))
			refusal, ok := opererrOf(err)
			require.True(t, ok, "%v", err)
			assert.Contains(t, refusal.Problem(), "leaves MCP without a credential")
			assert.Contains(t, refusal.Fix(), tc.fix)
			assert.NotContains(t, err.Error(), "restart ze")
			assert.NotContains(t, err.Error(), "running-secret", "a refusal never prints a secret")
			assert.NotContains(t, err.Error(), "alice-secret", "a refusal never prints a secret")
		})
	}

	_, _, err := mcpAuthReloader(&mgmtAuthInputs{mcpConfigBase: secret, mcpTokenBase: "flag-secret"})(mcpSettingsTree("secret"))
	assert.NoError(t, err, "the flag is the credential, with or without the configured secret")
}

// VALIDATES: a reload that removes the auth-mode and the credential of a running
// MCP server prints the two exact commands that keep the mode it runs with, for
// each of the three modes.
// PREVENTS: an oauth or secret-list server told to set a shared secret, which
// would change how its clients log in.
//
// MUTATION: remove the mcpAuthOAuth case from MCPListenConfig.KeepCredentialFix.
func TestMCPReloadKeepCredentialFixNamesTheRunningMode(t *testing.T) {
	for mode, tc := range map[string]struct {
		boot zeconfig.MCPListenConfig
		fix  string
	}{
		"secret": {
			boot: zeconfig.MCPListenConfig{Secret: "running-secret"},
			fix: "keep the secret MCP checks now: set environment mcp auth-mode secret and " +
				"set environment mcp secret <secret>",
		},
		"secret-list": {
			boot: zeconfig.MCPListenConfig{Identities: []zeconfig.MCPIdentity{{Name: "alice", Secret: "alice-secret"}}},
			fix: "keep an identity: set environment mcp auth-mode secret-list and " +
				"set environment mcp identity <name> secret <secret>",
		},
		"oauth": {
			boot: zeconfig.MCPListenConfig{OAuth: zeconfig.MCPOAuthConfig{
				AuthorizationServer: "https://login.example/", Audience: "https://router.example/mcp",
			}},
			fix: "keep the authorization server: set environment mcp auth-mode oauth and " +
				"set environment mcp oauth authorization-server <url> and " +
				"set environment mcp oauth audience <url> and " +
				"set environment mcp oauth source-address auto",
		},
	} {
		t.Run(mode, func(t *testing.T) {
			tc.boot.AuthMode = mode
			_, _, err := mcpAuthReloader(&mgmtAuthInputs{mcpConfigBase: tc.boot})(mcpSettingsTree(""))
			refusal, ok := opererrOf(err)
			require.True(t, ok, "%v", err)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}

// VALIDATES: the commit check of the running daemon refuses a configuration that
// enables REST with no token and no user when the daemon stores no user, and
// accepts it when the daemon stores one.
// PREVENTS: a commit that leaves REST down at the next start, and a router whose
// only user comes from `ze init` refusing its own configuration.
func TestConfigValidationHookReadsTheStoredUser(t *testing.T) {
	const base = `interface { backend kernel; }`
	const candidate = base + "\n" + `environment { api-server { rest { enabled true; server main { ip 127.0.0.1; port 8081; } } } }`
	clearAPIEnv(t)
	token := env.Get("ze.api-server.token")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.api-server.token", token)) })
	require.NoError(t, env.Set("ze.api-server.token", ""))

	restore := zeconfig.SetDaemonStoredUser(false)
	t.Cleanup(restore)
	err := configValidationHook("test.conf")(base, candidate)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `refusing to start API on listener "127.0.0.1:8081" without authentication`)
	assert.Contains(t, err.Error(), zeconfig.APICredentialFix)

	zeconfig.SetDaemonStoredUser(true)
	assert.NoError(t, configValidationHook("test.conf")(base, candidate))
}
