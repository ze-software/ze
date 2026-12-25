//go:build ze_mcp

// Design: docs/guide/authentication.md -- the management-listener exposure rule, MCP's credential at commit
// Related: api.go -- configValidationHook, the commit check of the REST and gRPC sessions
// Related: main.go -- runYANGConfig records --mcp-token before it builds the commit checks

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: a commit of a configuration that enables MCP and names no secret is
// judged with the credential the daemon runs with. It is accepted when the daemon
// was started with --mcp-token or with ze.mcp.secret, and refused, with the fix
// that adds one, when the daemon holds none. auth-mode secret with no secret
// follows the same rule.
// PREVENTS: a daemon started with --mcp-token refusing every commit of the
// configuration it runs, and a commit that enables MCP with no credential at all
// being accepted.
func TestConfigValidationHookReadsTheDaemonMCPSecret(t *testing.T) {
	const blank = `environment { mcp { enabled true; server main { ip 127.0.0.1; port 9718; } } }`
	const mode = `environment { mcp { enabled true; auth-mode secret; server main { ip 127.0.0.1; port 9718; } } }`
	const base = `interface { backend kernel; }`
	orig := env.Get("ze.mcp.secret")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.mcp.secret", orig)) })

	tests := []struct {
		name      string
		flag      string
		env       string
		candidate string
		refused   string
	}{
		{"flag, no mode", "flag-secret", "", blank, ""},
		{"flag, mode secret", "flag-secret", "", mode, ""},
		{"environment, no mode", "", "env-secret", blank, ""},
		{"environment, mode secret", "", "env-secret", mode, ""},
		{"no credential, no mode", "", "", blank, zeconfig.MCPAuthFix},
		{"no credential, mode secret", "", "", mode, "auth-mode=secret requires secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, env.Set("ze.mcp.secret", tt.env))
			t.Cleanup(zeconfig.SetDaemonMCPSecret(tt.flag))
			err := configValidationHook("test.conf")(base, base+"\n"+tt.candidate)
			if tt.refused == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.refused)
			assert.NotContains(t, err.Error(), "cannot see --mcp-secret", "the daemon knows its own flag")
		})
	}
}
