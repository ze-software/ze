// Design: docs/architecture/api/process-protocol.md -- Stage 1 pipe declarations, replaces-answer.
// Related: startup.go -- validatePipeDecls, registerPluginPipes.

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginPipeDeclReplacesAnswer asks whether a plugin's operation marked
// replaces-answer reaches the partition, and whether the mark is refused at
// Stage 1 where it cannot hold.
// Method: a plugin declares two own-named views, one carrying replaces-answer,
// through the strict decoder, validatePipeDecls and registerPluginPipes; the
// registered filter is read back and a line typing the marked view after
// `| status` is partitioned. An alias, a generic override and `| limit`
// carrying the mark are each refused.
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view" step 5.
// PREVENTS: the mark dropped on the way from the wire to the registry, so a
// plugin's second view reaches its handler after `| status`.
func TestPluginPipeDeclReplacesAnswer(t *testing.T) {
	const owner = "pipe-replaces-answer"
	const path = "show pipe replaces answer"
	t.Cleanup(func() {
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginAliases(owner)
	})

	raw := []byte(`{"protocol-version":1,"commands":[{"name":"` + path + `"}],` +
		`"pipes":[{"command":"` + path + `","name":"statistics","argument":"none","replaces-answer":true},` +
		`{"command":"` + path + `","name":"status","argument":"none"}]}`)
	input, err := rpc.DecodeDeclaration(owner, raw)
	require.NoError(t, err, "the strict decoder knows replaces-answer")
	require.Len(t, input.Pipes, 2)
	assert.True(t, input.Pipes[0].ReplacesAnswer)

	require.NoError(t, stage1.ValidatePipeDecls(input.Pipes, input.Commands))
	require.NoError(t, stage1PipeAliasVerdict(owner, input.Commands, input.Pipes))
	require.NoError(t, registerPluginPipes(owner, input.Pipes, input.Commands))

	registered := command.PipeFiltersForCommand(path)
	require.Len(t, registered, 2)
	byName := map[string]command.PipeFilter{}
	for _, filter := range registered {
		byName[filter.Name] = filter
	}
	assert.True(t, byName["statistics"].ReplacesAnswer, "the mark reached the registry")
	assert.False(t, byName["status"].ReplacesAnswer)

	line, err := command.ReadDispatchLine(path + " | status | statistics")
	require.NoError(t, err)
	refusal := line.ResidualRefusal()
	require.Error(t, refusal, "a second view of the command's own name is refused")
	assert.Contains(t, refusal.Error(), "fix: "+path+" | statistics")

	commands := []rpc.CommandDecl{{Name: path}}
	t.Run("an alias carrying the mark is refused", func(t *testing.T) {
		pipes := []rpc.PipeDecl{{Command: path, Name: "brief", Expansion: "table", ReplacesAnswer: true}}
		err := stage1.ValidatePipeDecls(pipes, commands)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "replaces-answer")
	})
	for _, refused := range []rpc.PipeDecl{
		{Command: path, Name: "summary", Argument: "none", ReplacesAnswer: true},
		{Command: path, Name: "limit", Argument: "text", Keys: []string{"peer"}, ReplacesAnswer: true},
	} {
		t.Run(refused.Name+" carrying the mark is refused", func(t *testing.T) {
			refusedOwner := owner + "-" + refused.Name
			// A path of its own, not below path: the registry answers a
			// command by its longest registered prefix, so a path below the
			// one registered above would read that declaration back.
			refusedPath := "show pipe refused mark " + refused.Name
			t.Cleanup(func() { command.UnregisterPluginPipeFilters(refusedOwner) })
			refused.Command = refusedPath
			pipes := []rpc.PipeDecl{refused}
			refusedCommands := []rpc.CommandDecl{{Name: refusedPath}}
			require.NoError(t, stage1.ValidatePipeDecls(pipes, refusedCommands))
			err := registerPluginPipes(refusedOwner, pipes, refusedCommands)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "replaces")
			assert.Nil(t, command.PipeFiltersForCommand(refusedPath), "a refused declaration left nothing behind")
		})
	}
}
