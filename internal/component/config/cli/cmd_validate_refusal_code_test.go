// Design: docs/architecture/config/yang-config-design.md -- what validation reports about a refused configuration
// Related: cmd_validate.go -- runValidation, which gives a refusal its code

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestValidationSaysARegisteredCheckRefused asks which code a program reads
// when a registered check refuses the config and gives no code of its own: the
// L2TP listener refuses port 0, which the YANG type admits.
//
// VALIDATES: the finding has the code of a check that ran and refused, which
// `ze show diagnostic` explains, and its message names the server at fault.
// PREVENTS: the code config-validator-unavailable, which tells the operator that
// the check could not run.
// MUTATION: drop the ErrCustomValidation case in runValidation; the code changes.
func TestValidationSaysARegisteredCheckRefused(t *testing.T) {
	result := runValidation(`l2tp { enabled true; } environment { l2tp { server main { ip 127.0.0.1; port 0; } } }`, "test.conf")

	require.False(t, result.Valid)
	findings := diagsBySeverity(result.Diagnostics, diagnostic.SeverityError)
	require.NotEmpty(t, findings)
	assert.Equal(t, diagnostic.CodeConfigPluginVerify, findings[0].Code)
	assert.Contains(t, findings[0].Message, `l2tp server "main"`)
	for i := range findings {
		assert.NotEqual(t, "config-validator-unavailable", findings[i].Code, findings[i].Message)
	}
	require.NotNil(t, diagnostic.Lookup(findings[0].Code), "ze show diagnostic must explain the code")
}
