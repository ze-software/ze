// Design: docs/architecture/api/commands.md -- command-owned keyed | limit pipe filter helpers
// Related: op_pipe.go -- unheldNameRefusal, the refusal of a name the owner does not hold

package show

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/redact"
)

// VALIDATES: the refusal of a `| limit name` value the owner does not hold
// echoes the typed value masked, so a password hash typed as a name is
// answered as <redacted>, while an ordinary unknown name is still quoted back
// as typed, beside the held names and the fix.
// PREVENTS: a secret typed into a keyed pipe reaching the operator error, the
// log line that carries it, or the stderr of `ze cli -c`
// (test/plugin/pipe-chain-accounting-masks-secret.ci rejects any such line).
func TestUnheldNameRefusalMasksSecret(t *testing.T) {
	const secret = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
	require.True(t, redact.IsPasswordHash(secret), "the fixture value is not a password hash")

	held := []string{"ze_up", "go_goroutines"}
	refusal := unheldNameRefusal(cmdShowMetrics, limitKeyName, secret, held, false)
	require.NotNil(t, refusal, "an unheld name was answered")
	require.Equal(t, plugin.StatusError, refusal.Status)
	require.NotContains(t, refusal.Error, "UlwuiuH82Unfsq", "the refusal echoes the secret")
	require.Contains(t, refusal.Error, `show metrics holds no name "`+redact.Placeholder+`"`)
	require.Contains(t, refusal.Error, "fix: show metrics | limit name go_goroutines")

	plain := unheldNameRefusal(cmdShowMetrics, limitKeyName, "nosuchmetric", held, false)
	require.NotNil(t, plain, "an unheld name was answered")
	require.Contains(t, plain.Error, `show metrics holds no name "nosuchmetric"`)

	require.Nil(t, unheldNameRefusal(cmdShowMetrics, limitKeyName, "ze_up", held, false),
		"a held name was refused")
}
