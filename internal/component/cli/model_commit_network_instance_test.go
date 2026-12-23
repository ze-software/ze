// Design: docs/architecture/cli/command-namespacing.md -- a named network instance at the editor's commit
// Related: validator.go -- sectionErrors, the gate under test

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestCommitAcceptsNetworkInstance proves the editor's commit writes a correct
// named network instance on Linux.
//
// VALIDATES: spec-vrf-3-linux-instances AC-10 at the editor: `commit verify`
// calls the candidate valid and `commit now` writes the instance to the
// committed file, in file mode and session mode.
// PREVENTS: an editor that still refuses every named instance.
// MUTATION: return an error at the end of validateNetworkInstanceTree
// (internal/plugins/networkinstance), and both commands refuse.
func TestCommitAcceptsNetworkInstance(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	for _, mode := range []struct{ name, user string }{
		{"file mode", ""},
		{"session mode", "alice"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			model, store, configPath := newCommitGrammarModel(t, mode.user)
			for _, line := range []string{
				"set interface backend kernel", // only Linux has a default backend
				"set network instance red table 1001",
			} {
				_, err := model.dispatchCommand(line)
				require.NoError(t, err, line)
			}

			result, err := model.dispatchCommand("commit verify")
			require.NoError(t, err)
			assert.Contains(t, result.statusMessage, "valid", result.output)

			result, err = model.dispatchCommand("commit now")
			require.NoError(t, err)
			assert.NotContains(t, result.statusMessage, "blocked", result.output)
			committed, err := store.ReadFile(configPath)
			require.NoError(t, err)
			assert.Contains(t, string(committed), "1001", "commit now did not write the instance")
		})
	}
}

// TestCommitRefusesNetworkInstance proves the editor's commit refuses a named
// network instance that Ze cannot run here.
//
// VALIDATES: spec-vrf-1-config-delivery AC-1 and spec-vrf-3-linux-instances
// AC-10 at the editor: `commit verify` reports an instance with a reserved name
// for the name and a correct one on a system that is not Linux for the system,
// each with its reason and its fix, and `commit now` leaves the committed file
// without it, in file mode and session mode.
// PREVENTS: an operator committing an instance the daemon refuses at its next
// load.
// MUTATION: remove the systemRefusal call of validateNetworkInstanceTree, and
// the correct instance is committed.
//
// Method: drive the two commit subcommands through dispatchCommand over a
// candidate holding the instance, then read the committed file.
func TestCommitRefusesNetworkInstance(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("darwin"))
	for _, mode := range []struct{ name, user string }{
		{"file mode", ""},
		{"session mode", "alice"},
	} {
		for _, tc := range []struct {
			name, instance, problem, why, fix string
		}{
			{
				"correct instance on another system", "red",
				"network instance red: network instances need Linux",
				"this host runs on darwin",
				"run ze config validate on the Linux router this config is for, or delete network instance red",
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
