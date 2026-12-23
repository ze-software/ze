// Design: docs/guide/authentication.md -- the finding for a REST or gRPC server with no credential
// Related: answer.go -- answerLocal, the `ze doctor` entry point
// Related: json_route_test.go -- runDoctorJSON

package doctor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/api/grpc/yang" // environment api-server grpc
	_ "github.com/ze-software/ze/internal/component/api/rest/yang" // environment api-server rest
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// apiCredentialFindings answers what `ze doctor config <file>` reports about the
// API credential of content.
func apiCredentialFindings(t *testing.T, content string) []diagnostic.Diagnostic {
	t.Helper()
	out, _ := runDoctorJSON(t, "config", writeTestConfig(t, content))
	var result diagnostic.DoctorResult
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	var found []diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == diagnostic.CodeConfigAPICredential {
			found = append(found, result.Diagnostics[i])
		}
	}
	return found
}

// VALIDATES: `ze doctor` reports a REST or a gRPC listener with no token and no
// user once, under config-api-credential. Outside the daemon it is a warning whose
// fix leaves out `ze init`. In a daemon that stores no user it is an error with
// the fix of the boot guard. A token ends the finding.
// PREVENTS: doctor answering "ready" with no word about an API that ze leaves down
// at start.
//
// MUTATION: remove the ValidateAPICredential call from config.ValidateSemantics.
func TestDoctorReportsAnAPIWithoutCredential(t *testing.T) {
	pinPlainLinux(t)
	original := env.Get("ze.api-server.token")
	t.Cleanup(func() { require.NoError(t, env.Set("ze.api-server.token", original)) })
	require.NoError(t, env.Set("ze.api-server.token", ""))

	for _, transport := range []string{"rest", "grpc"} {
		t.Run(transport, func(t *testing.T) {
			listener := transport + ` { enabled true; server main { ip 127.0.0.1; port 18081; } }`
			open := `environment { api-server { ` + listener + ` } }`

			found := apiCredentialFindings(t, open)
			require.Len(t, found, 1)
			assert.Equal(t, diagnostic.SeverityWarning, found[0].Severity)
			assert.Contains(t, found[0].Message, "127.0.0.1:18081")
			assert.Equal(t, "set environment api-server token <token>, "+
				"or run this check and ze with ZE_API_SERVER_TOKEN=<token>", found[0].Fix)

			assert.Empty(t, apiCredentialFindings(t, `environment { api-server { token a-token; `+listener+` } }`))

			// The two records a daemon makes at boot turn this process into one.
			t.Cleanup(config.SetDaemonMCPSecret(""))
			t.Cleanup(config.SetDaemonStoredUser(false))
			found = apiCredentialFindings(t, open)
			require.Len(t, found, 1)
			assert.Equal(t, diagnostic.SeverityError, found[0].Severity)
			assert.Equal(t, `refusing to start API on listener "127.0.0.1:18081" without authentication`, found[0].Message)
			assert.Equal(t, config.APICredentialFix, found[0].Fix)
		})
	}
}
