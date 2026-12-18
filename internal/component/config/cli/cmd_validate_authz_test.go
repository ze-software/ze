// Design: docs/guide/authorization.md -- what validation reports about a profile entry
// Related: cmd_validate.go -- runValidation, which turns the refusal into a finding

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestValidationNamesTheRefusedAuthorizationEntry asks what a program that reads
// the findings of `show config validation <file> | json` learns about a profile
// entry no command can be compared with.
//
// VALIDATES: one error finding under a code of its own, with the problem, the
// reason and the correction each in its field.
// PREVENTS: the finding config-validator-unavailable, which says that the check
// could not run, with no correction beside it.
// MUTATION: return uncomparableEntry without the config.CodedError around it in
// validateAuthorizationProfile; the code and the fields change.
func TestValidationNamesTheRefusedAuthorizationEntry(t *testing.T) {
	result := runValidation(`system { authorization { profile noc { edit {
		default-action allow;
		entry 10 { action deny; match "^request (peer"; regex true; }
	} } } }`, "test.conf")

	require.False(t, result.Valid)
	findings := diagsBySeverity(result.Diagnostics, diagnostic.SeverityError)
	require.Len(t, findings, 1)
	finding := findings[0]
	assert.Equal(t, diagnostic.CodeConfigAuthzProfile, finding.Code)
	assert.Equal(t, `authorization profile "noc", edit entry 10: "^request (peer" is not a regular expression Ze can read (missing closing ))`, finding.Message)
	assert.Equal(t, "no command can be compared with it, so the entry cannot decide anything; Ze names one such entry at a time", finding.Help)
	assert.Equal(t, `set system authorization profile noc edit entry 10 match "<a regular expression>"`, finding.Fix)
}
