// Design: docs/guide/authentication.md -- the management-listener exposure rule, MCP's inputs
// Related: cmd_validate.go -- the MCP refusals `ze config validate` reports

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// mcpBearerNoTLSConfig authenticates MCP with a shared secret on a routable
// address but names no TLS: the daemon refuses to boot on it, because the
// secret would cross the network in clear text.
const mcpBearerNoTLSConfig = `environment {
	mcp {
		enabled true
		bind-remote true
		auth-mode secret
		secret s3cret-token
		server main {
			ip 192.0.2.1
			port 8443
		}
	}
}`

// mcpBearerTLSConfig is the same listener with both TLS files named.
const mcpBearerTLSConfig = `environment {
	mcp {
		enabled true
		bind-remote true
		auth-mode secret
		secret s3cret-token
		tls {
			cert /etc/ze/mcp.pem
			key /etc/ze/mcp.key
		}
		server main {
			ip 192.0.2.1
			port 8443
		}
	}
}`

// TestValidateFlagsMcpBearerWithoutTLS drives the TLS half of the MCP rule
// from the `ze config validate` entry point.
//
// VALIDATES: `ze config validate` refuses a remote secret MCP listener without
// TLS with exactly the problem, why and fix of config.MCPExposure, the
// declaration the boot guard and `ze doctor` read; the same listener with both
// TLS files passes the exposure check.
// PREVENTS: validate, doctor and boot wording or deciding the MCP exposure
// differently.
func TestValidateFlagsMcpBearerWithoutTLS(t *testing.T) {
	want := config.MCPExposure([]string{"192.0.2.1:8443"}, true, false).Refusals()
	require.Len(t, want, 1)

	result := runValidation(mcpBearerNoTLSConfig, "test.conf")
	assert.False(t, result.Valid, "a remote secret MCP listener without TLS must make the config invalid")
	var got []diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == "config-mcp-invalid" {
			got = append(got, result.Diagnostics[i])
		}
	}
	require.Len(t, got, 1, "one exposure, one finding: %+v", result.Diagnostics)
	assert.Equal(t, want[0].Problem(), got[0].Message)
	assert.Equal(t, want[0].Why(), got[0].Help)
	assert.Equal(t, config.MCPTLSFix, got[0].Fix)
	assert.Equal(t, diagnostic.SeverityError, got[0].Severity)

	assert.NotContains(t, validationCodes(t, mcpBearerTLSConfig), "config-mcp-invalid",
		"a shared secret with both TLS files secures a remote MCP listener")
}

// mcpNoCredentialConfig enables MCP on loopback and names no credential.
const mcpNoCredentialConfig = `environment { mcp { enabled true; server main { ip 127.0.0.1; port 9718; } } }`

// VALIDATES: `ze config validate` run outside the daemon refuses an enabled MCP
// block with no credential, says that it cannot see --mcp-secret and where the
// secret has to be, and does not offer the flag as the fix. With ze.mcp.secret
// set, the same block is valid.
// PREVENTS: a refusal whose fix leaves the next run of the same check refused.
func TestValidateMCPWithoutCredentialSaysItCannotSeeTheFlag(t *testing.T) {
	orig := env.Get("ze.mcp.secret")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.mcp.secret", orig)) })

	require.NoError(t, env.Set("ze.mcp.secret", ""))
	result := runValidation(mcpNoCredentialConfig, "test.conf")
	assert.False(t, result.Valid)
	var found []diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Severity == diagnostic.SeverityError {
			found = append(found, result.Diagnostics[i])
		}
	}
	require.Len(t, found, 1, "the missing credential is the one error: %+v", result.Diagnostics)
	finding := found[0]
	assert.Equal(t, "config-mcp-invalid", finding.Code)
	assert.Contains(t, finding.Message, `"127.0.0.1:9718" without authentication`)
	assert.Contains(t, finding.Help, "this check cannot see --mcp-secret, "+
		"so the secret has to be in the configuration or in ZE_MCP_SECRET")
	assert.Contains(t, finding.Fix, "set environment mcp secret <secret>")
	assert.Contains(t, finding.Fix, "ZE_MCP_SECRET=<secret>")
	assert.NotContains(t, finding.Fix, "--mcp-secret")

	require.NoError(t, env.Set("ze.mcp.secret", "env-secret"))
	result = runValidation(mcpNoCredentialConfig, "test.conf")
	assert.True(t, result.Valid, "%+v", result.Diagnostics)
}

// VALIDATES: `ze config validate` run outside the daemon warns about a REST
// listener with no token and no user, says that it cannot see a stored user, and
// leaves the configuration valid. A token ends the warning.
// PREVENTS: silence about an API that ze leaves down at start.
func TestValidateWarnsAboutAPIWithoutCredential(t *testing.T) {
	orig := env.Get("ze.api-server.token")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.api-server.token", orig)) })
	require.NoError(t, env.Set("ze.api-server.token", ""))

	const open = `environment { api-server { rest { enabled true; server main { ip 127.0.0.1; port 8081; } } } }`
	result := runValidation(open, "test.conf")
	assert.True(t, result.Valid, "%+v", result.Diagnostics)
	var found []diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == diagnostic.CodeConfigAPICredential {
			found = append(found, result.Diagnostics[i])
		}
	}
	require.Len(t, found, 1, "%+v", result.Diagnostics)
	assert.Equal(t, diagnostic.SeverityWarning, found[0].Severity)
	assert.Contains(t, found[0].Help, "this check cannot see a user stored by ze init")

	const token = `environment { api-server { token a-token; rest { enabled true; server main { ip 127.0.0.1; port 8081; } } } }`
	assert.NotContains(t, validationCodes(t, token), diagnostic.CodeConfigAPICredential)
}

// VALIDATES: AC-30 -- YANG validation refuses the removed MCP auth-mode values
// (`none`, `bearer`, `bearer-list`) and `token` leaves under `environment mcp` and
// `environment mcp identity` with no backward-compatibility alias.
// PREVENTS: an alias or leftover YANG definition silently accepting old names.
func TestValidateRefusesRemovedMCPTokenAndBearerNames(t *testing.T) {
	cases := []struct {
		name string
		conf string
	}{
		{
			name: "auth-mode none refused",
			conf: `environment {
	mcp {
		enabled true;
		auth-mode none;
	}
}`,
		},
		{
			name: "gnmi auth-mode none refused",
			conf: `environment {
	gnmi {
		enabled true;
		auth-mode none;
		server main { ip 127.0.0.1; port 9339; }
	}
}`,
		},
		{
			name: "auth-mode bearer refused",
			conf: `environment {
	mcp {
		enabled true;
		auth-mode bearer;
		secret s3cret;
	}
}`,
		},
		{
			name: "auth-mode bearer-list refused",
			conf: `environment {
	mcp {
		enabled true;
		auth-mode bearer-list;
		identity alice { secret s3cret; }
	}
}`,
		},
		{
			name: "mcp token leaf refused",
			conf: `environment {
	mcp {
		enabled true;
		auth-mode secret;
		token s3cret;
	}
}`,
		},
		{
			name: "mcp identity token leaf refused",
			conf: `environment {
	mcp {
		enabled true;
		auth-mode secret-list;
		identity alice { token s3cret; }
	}
}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runValidation(tc.conf, "test.conf")
			assert.False(t, result.Valid, "removed name must be refused by YANG validation")
			require.NotEmpty(t, result.Diagnostics)
		})
	}
}
