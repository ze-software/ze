// Design: docs/architecture/config/yang-config-design.md -- local validation without daemon forwarding

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: AC-5 -- judgeConfigWithLocal with local=true bypasses
// askDaemonValidation and validates using this process's schema and local
// declare mode for external plugins.
// PREVENTS: a staged release binary forwarding validation to the running old
// daemon over SSH and checking against the old release's schema.
func TestValidateLocalSkipsDaemonAsk(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	run, marker := declaringPlugin(t, monitorSchemaDecl())
	recorder := &askRecorder{
		verdict: daemonVerdict{body: daemonBody(t, true), address: "127.0.0.1:2222"},
	}

	result := judgeConfigWithLocal(
		monitorConfig(run, routeSection),
		"ze.conf",
		"",
		recorder.ask,
		config.LocalFileValidationContext(),
		true,
	)

	require.Equal(t, 0, recorder.calls, "--local must not ask the running daemon over SSH")
	require.True(t, result.Valid, "local declare-mode validation failed:\n%s", messagesOf(result, diagnostic.SeverityError))
	assert.Equal(t, []string{"acme"}, result.Queried)
	requireNotStarted(t, marker)
}
