// Design: docs/guide/authentication.md -- the management listeners that need a credential, at an editor commit
// Related: validator.go -- credentialErrors

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/api/rest/yang" // environment api-server rest
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/mcp/yang" // environment mcp
	"github.com/ze-software/ze/internal/core/env"
)

// credentialIssues answers the errors and the warnings of an editor commit of
// candidate that hold text, under vctx. The full check and the commit check
// (ValidateTransition) must answer alike.
func credentialIssues(t *testing.T, vctx config.ValidationContext, candidate, text string) (errs, warns []string) {
	t.Helper()
	validator, err := NewConfigValidator()
	require.NoError(t, err)
	validator.SetValidationContext(vctx)

	matching := func(issues []ConfigValidationError) []string {
		var found []string
		for i := range issues {
			if strings.Contains(issues[i].Message, text) {
				found = append(found, issues[i].Message)
			}
		}
		return found
	}
	full := validator.Validate(candidate)
	commit := validator.ValidateTransition("", candidate)
	assert.Equal(t, matching(full.Errors), matching(commit.Errors))
	assert.Equal(t, matching(full.Warnings), matching(commit.Warnings))
	return matching(commit.Errors), matching(commit.Warnings)
}

// clearCredentialEnv empties the two environment credentials for the test.
func clearCredentialEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"ze.mcp.secret", "ze.api-server.token"} {
		orig := env.Get(key)
		t.Cleanup(func() { require.NoError(t, env.Set(key, orig)) })
		require.NoError(t, env.Set(key, ""))
	}
}

// VALIDATES: an editor commit that enables MCP with no secret is refused, with
// the fix, by a daemon that holds none, and accepted by one started with
// --mcp-token.
// PREVENTS: an SSH or console commit that leaves MCP down at the next start.
func TestEditorCommitJudgesTheMCPCredential(t *testing.T) {
	clearCredentialEnv(t)
	const candidate = `environment { mcp { enabled true; server main { ip 127.0.0.1; port 9718; } } }`
	const refused = `refusing to start MCP on listener "127.0.0.1:9718" without authentication`

	t.Cleanup(config.SetDaemonMCPSecret(""))
	errs, _ := credentialIssues(t, config.DaemonValidationContext(true), candidate, refused)
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "fix: "+config.MCPAuthFix)

	t.Cleanup(config.SetDaemonMCPSecret("flag-secret"))
	errs, warns := credentialIssues(t, config.DaemonValidationContext(true), candidate, "MCP")
	assert.Empty(t, errs)
	assert.Empty(t, warns)
}

// VALIDATES: an editor commit that enables REST with no token and no user is
// refused by a daemon that stores no user, accepted by one that stores a user,
// and accepted with no warning when the editor works on a file outside the daemon,
// where the check cannot see a user stored by `ze init`.
// PREVENTS: an SSH or console commit that leaves REST down at the next start, and
// an offline commit that needs `commit force` on a router that has such a user.
func TestEditorCommitJudgesTheAPICredential(t *testing.T) {
	clearCredentialEnv(t)
	const candidate = `environment { api-server { rest { enabled true; server main { ip 127.0.0.1; port 8081; } } } }`

	t.Cleanup(config.SetDaemonStoredUser(false))
	errs, _ := credentialIssues(t, config.DaemonValidationContext(true), candidate, "refusing to start API")
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "fix: "+config.APICredentialFix)

	t.Cleanup(config.SetDaemonStoredUser(true))
	errs, warns := credentialIssues(t, config.DaemonValidationContext(true), candidate, "API")
	assert.Empty(t, errs)
	assert.Empty(t, warns)

	errs, warns = credentialIssues(t, config.LocalFileValidationContext(), candidate, "API")
	assert.Empty(t, errs)
	assert.Empty(t, warns)
}
