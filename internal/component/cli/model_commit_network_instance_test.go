// Design: docs/architecture/cli/command-namespacing.md -- a named network instance at the editor's commit
// Related: validator.go -- sectionErrors, the gate under test

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommitRefusesNetworkInstance proves the editor's commit refuses a named
// network instance.
//
// VALIDATES: spec-vrf-1-config-delivery AC-1 and AC-2 at the editor: `commit
// verify` reports an instance with a reserved name for the name and a correct
// one as unsupported, each with its reason and its fix, and `commit now` leaves
// the committed file without it, in file mode and session mode.
// PREVENTS: an operator committing an instance the daemon refuses at its next
// load.
//
// Method: drive the two commit subcommands through dispatchCommand over a
// candidate holding the instance, then read the committed file.
func TestCommitRefusesNetworkInstance(t *testing.T) {
	for _, mode := range []struct{ name, user string }{
		{"file mode", ""},
		{"session mode", "alice"},
	} {
		for _, tc := range []struct {
			name, instance, problem, why, fix string
		}{
			{
				"correct instance", "red",
				"network instance red: named network instances are not supported in this version of Ze",
				"this version of Ze supports only the default network instance",
				"delete network instance red",
			},
			{
				"reserved name", "all",
				`network instance "all": the name is reserved`,
				"all stands for every network instance in a command",
				"delete network instance all",
			},
		} {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				model, store, configPath := newCommitGrammarModel(t, mode.user)
				_, err := model.dispatchCommand("set network instance " + tc.instance + " table 1001")
				require.NoError(t, err)

				result, err := model.dispatchCommand("commit verify")
				require.NoError(t, err)
				assert.Contains(t, result.output, tc.problem)
				assert.Contains(t, result.output, tc.why)
				assert.Contains(t, result.output, tc.fix)
				assert.Contains(t, result.statusMessage, "nothing was applied")

				result, err = model.dispatchCommand("commit now")
				require.NoError(t, err, "a blocked commit is reported as status")
				assert.Contains(t, result.statusMessage, "commit blocked")
				committed, err := store.ReadFile(configPath)
				require.NoError(t, err)
				assert.NotContains(t, string(committed), "1001", "a refused commit wrote a config the daemon refuses")
			})
		}
	}
}
