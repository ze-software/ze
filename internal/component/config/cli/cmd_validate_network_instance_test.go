// Design: docs/architecture/config/syntax.md -- what validation reports about a refused network instance
// Related: cmd_validate.go -- runValidation, which turns the refusal into a finding

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestValidationNamesTheRefusedNetworkInstance asks what a program that reads
// the findings of `show config validation <file> | json` learns about a network
// instance Ze refuses.
//
// VALIDATES: one finding under a code of its own, with the problem, the reason
// and the correction each in its field, and a code `ze show diagnostic` holds.
// PREVENTS: the finding config-validator-unavailable, which says that the check
// could not run, with the three texts joined in its message.
// MUTATION: return the refusal without refusedInstance around it in
// validateNetworkInstanceTree; the code and the fields change.
func TestValidationNamesTheRefusedNetworkInstance(t *testing.T) {
	const code = "config-network-instance"
	require.NotNil(t, diagnostic.Lookup(code), "ze show diagnostic must explain the code")

	for _, tc := range []struct {
		name, config, problem, why, fix string
	}{
		{
			name:    "a correct instance",
			config:  `network { instance red { table 1001; } }`,
			problem: "network instance red: named network instances are not supported in this version of Ze",
			why:     "this version of Ze supports only the default network instance",
			fix:     "delete network instance red",
		},
		{
			name:    "a reserved name",
			config:  `network { instance all { table 1001; } }`,
			problem: `network instance "all": the name is reserved`,
			why:     "all stands for every network instance in a command",
			fix:     "delete network instance all",
		},
		{
			name:    "the name of an interface",
			config:  `interface { dummy red { } } network { instance red { table 1001; } }`,
			problem: "network instance red: an interface has the same name",
			why:     "interface dummy red creates device red, and the network instance needs a device of that name",
			fix:     "delete network instance red",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runValidation(tc.config, "test.conf")

			require.False(t, result.Valid)
			var refusals []diagnostic.Diagnostic
			for _, finding := range diagsBySeverity(result.Diagnostics, diagnostic.SeverityError) {
				assert.NotEqual(t, "config-validator-unavailable", finding.Code, finding.Message)
				if finding.Code == code {
					refusals = append(refusals, finding)
				}
			}
			require.Len(t, refusals, 1)
			assert.Equal(t, tc.problem, refusals[0].Message)
			assert.Equal(t, tc.why, refusals[0].Help)
			assert.Equal(t, tc.fix, refusals[0].Fix)
		})
	}
}
