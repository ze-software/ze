// Design: docs/architecture/config/syntax.md -- what validation reports about a refused network instance
// Related: cmd_validate.go -- runValidation, which turns the refusal into a finding

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// correctInstanceConfig declares a correct network instance with a member. It
// names the backend, because only Linux has a default one.
const correctInstanceConfig = `interface { backend kernel; dummy d0 { } } network { instance red { table 1001; interface [ d0 ]; } }`

// TestValidationOfACorrectNetworkInstance validates one correct instance as a
// Linux host and as another host judge it.
//
// VALIDATES: AC-10 at `ze config validate`: Linux reports no error. Another
// system reports one error, under a code the registry marks a host verdict, and
// its fix sends the operator to the router the config is for.
// PREVENTS: an instance still refused on the router, and a Mac that calls the
// config of a Linux router wrong.
// MUTATION: return an error at the end of validateNetworkInstanceTree, and Linux
// reports it. Wrap the system refusal in refusedInstance, and the code differs.
func TestValidationOfACorrectNetworkInstance(t *testing.T) {
	// The kernel of this machine is not the subject.
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.ResetForTest()

	t.Run("linux", func(t *testing.T) {
		t.Cleanup(config.SetSchemaOSForTest("linux"))
		result := runValidation(correctInstanceConfig, "test.conf")
		assert.Empty(t, diagsBySeverity(result.Diagnostics, diagnostic.SeverityError))
		assert.True(t, result.Valid)
	})
	t.Run("darwin", func(t *testing.T) {
		t.Cleanup(config.SetSchemaOSForTest("darwin"))
		result := runValidation(correctInstanceConfig, "test.conf")
		require.False(t, result.Valid)
		refusals := diagsBySeverity(result.Diagnostics, diagnostic.SeverityError)
		require.Len(t, refusals, 1)
		assert.Equal(t, diagnostic.CodeConfigHostBackend, refusals[0].Code)
		assert.Equal(t, "network instance red: network instances need Linux", refusals[0].Message)
		assert.Contains(t, refusals[0].Help, "this host runs on darwin")
		assert.Equal(t, "run ze config validate on the Linux router this config is for, or delete network instance red", refusals[0].Fix)
		meta := diagnostic.Lookup(refusals[0].Code)
		require.NotNil(t, meta)
		assert.True(t, meta.HostVerdict)
	})
}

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
