// Design: docs/architecture/api/process-protocol.md -- Stage 1 pipe key validation and strict decoding.
// Related: startup.go -- validatePipeDecls, validatePipeKeys, registerPluginPipes.

package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginPipeDeclKeysValidation verifies Stage 1 PipeDecl.Keys validation
// and registration: valid 1-key and 16-key declarations register PipeFilter.Keys
// for Tab completion and keyed pipe enforcement, while out-of-bounds, malformed,
// duplicate, non-text, and alias Keys declarations are refused.
//
// VALIDATES: spec-show-bgp-structured-tree AC-11, R-9.
// PREVENTS: plugin-declared keyed pipes losing Tab completion or validation, or
// malformed untrusted Stage 1 keys bypassing bounds and token checks.
func TestPluginPipeDeclKeysValidation(t *testing.T) {
	t.Run("valid 1-key limit enables completion and pipe validation", func(t *testing.T) {
		const owner = "pipe-keys-valid-one"
		const path = "show pipe keys valid one"
		t.Cleanup(func() {
			command.UnregisterPluginPipeFilters(owner)
			command.UnregisterPluginAliases(owner)
		})

		commands := []rpc.CommandDecl{{Name: path}}
		pipes := []rpc.PipeDecl{{
			Command:     path,
			Name:        "limit",
			Description: "Narrow rows by peer.",
			Argument:    "text",
			Keys:        []string{"peer"},
		}}

		require.NoError(t, stage1.ValidatePipeDecls(pipes, commands))
		require.NoError(t, stage1PipeAliasVerdict(owner, commands, pipes))
		require.NoError(t, registerPluginPipes(owner, pipes, commands))

		assert.Equal(t, []command.PipeFilter{{
			Name:        "limit",
			Description: "Narrow rows by peer.",
			Argument:    command.ArgText,
			Keys:        []string{"peer"},
		}}, command.PipeFiltersForCommand(path))

		// Tab completion after `| limit ` offers the declared key.
		completer := command.NewTreeCompleter(nil)
		suggestions := completer.Complete(path + " | limit ")
		require.Len(t, suggestions, 1)
		assert.Equal(t, "peer", suggestions[0].Text)
		assert.Equal(t, command.SuggestionValue, suggestions[0].Type)

		// Keyed pipe partition accepts declared key and rejects unknown/incomplete forms.
		validLine, err := command.ReadDispatchLine(path + " | limit peer edge1")
		require.NoError(t, err)
		assert.Nil(t, validLine.ResidualRefusal())
		assert.Equal(t, []command.PipeOperation{{Name: "limit", Args: []string{"peer", "edge1"}}},
			validLine.DeclaredOperations())

		badKeyLine, err := command.ReadDispatchLine(path + " | limit bogus edge1")
		require.NoError(t, err)
		require.NotNil(t, badKeyLine.ResidualRefusal())
		assert.Contains(t, badKeyLine.ResidualRefusal().Error(), "does not accept key")

		missingValLine, err := command.ReadDispatchLine(path + " | limit peer")
		require.NoError(t, err)
		require.NotNil(t, missingValLine.ResidualRefusal())
		assert.Contains(t, missingValLine.ResidualRefusal().Error(), "requires a value")
	})

	t.Run("valid 16-key boundary including 64-byte key", func(t *testing.T) {
		const owner = "pipe-keys-valid-sixteen"
		const path = "show pipe keys valid sixteen"
		t.Cleanup(func() {
			command.UnregisterPluginPipeFilters(owner)
			command.UnregisterPluginAliases(owner)
		})

		keys := make([]string, 0, stage1.MaxPipeKeys)
		for i := range stage1.MaxPipeKeys - 1 {
			keys = append(keys, fmt.Sprintf("key-%02d", i+1))
		}
		keys = append(keys, strings.Repeat("a", stage1.MaxPipeKeyLen))

		commands := []rpc.CommandDecl{{Name: path}}
		pipes := []rpc.PipeDecl{{
			Command:     path,
			Name:        "limit",
			Description: "Narrow rows by key.",
			Argument:    "text",
			Keys:        keys,
		}}

		require.NoError(t, stage1.ValidatePipeDecls(pipes, commands))
		require.NoError(t, stage1PipeAliasVerdict(owner, commands, pipes))
		require.NoError(t, registerPluginPipes(owner, pipes, commands))

		registered := command.PipeFiltersForCommand(path)
		require.Len(t, registered, 1)
		assert.Equal(t, keys, registered[0].Keys)
	})

	tooManyKeys := make([]string, stage1.MaxPipeKeys+1)
	for i := range tooManyKeys {
		tooManyKeys[i] = fmt.Sprintf("key-%02d", i+1)
	}

	const path = "show pipe keys invalid"
	commands := []rpc.CommandDecl{{Name: path}}
	cases := []struct {
		name string
		decl rpc.PipeDecl
		want string
	}{
		{
			name: "17 keys exceeds max",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: tooManyKeys},
			want: "max 16",
		},
		{
			name: "empty key",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{""}},
			want: "invalid key",
		},
		{
			name: "65-byte key",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{strings.Repeat("a", stage1.MaxPipeKeyLen+1)}},
			want: "invalid key",
		},
		{
			name: "uppercase key",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"Peer"}},
			want: "invalid key",
		},
		{
			name: "underscore invalid char",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"peer_name"}},
			want: "invalid key",
		},
		{
			name: "leading digit",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"1peer"}},
			want: "invalid key",
		},
		{
			name: "leading hyphen",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"-peer"}},
			want: "invalid key",
		},
		{
			name: "control character",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"peer\tname"}},
			want: "invalid key",
		},
		{
			name: "duplicate key",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "text", Keys: []string{"peer", "prefix", "peer"}},
			want: "duplicate key",
		},
		{
			name: "argument none with keys",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "none", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
		{
			name: "argument optional with keys",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "optional", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
		{
			name: "argument count with keys",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "count", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
		{
			name: "argument fields with keys",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "fields", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
		{
			name: "argument path with keys",
			decl: rpc.PipeDecl{Command: path, Name: "limit", Argument: "path", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
		{
			name: "alias with keys",
			decl: rpc.PipeDecl{Command: path, Name: "peers", Expansion: "select peers", Keys: []string{"peer"}},
			want: `argument "text"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := stage1.ValidatePipeDecls([]rpc.PipeDecl{tc.decl}, commands)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.decl.Name)
			assert.Contains(t, err.Error(), tc.want)

			judgeErr := stage1PipeAliasVerdict("pipe-keys-judge", commands, []rpc.PipeDecl{tc.decl})
			require.Error(t, judgeErr)
			assert.Contains(t, judgeErr.Error(), tc.want)
		})
	}
}

// stage1PipeAliasVerdict returns the JudgeDeclaration verdict error for the
// pipe-aliases Stage 1 check.
func stage1PipeAliasVerdict(name string, commands []rpc.CommandDecl, pipes []rpc.PipeDecl) error {
	judgement := stage1.JudgeDeclaration(name, &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        commands,
		Pipes:           pipes,
	})
	for _, verdict := range judgement.Verdicts {
		if verdict.Check == "pipe-aliases" {
			return verdict.Err
		}
	}
	return fmt.Errorf("pipe-aliases check absent from JudgeDeclaration verdicts")
}

// TestStage1RefusesRemovedIdentityKey confirms that the strict Stage 1 JSON
// decoder refuses any command entry carrying "identity-key".
//
// VALIDATES: spec-show-bgp-structured-tree AC-K5, Known Limitation line 717.
// PREVENTS: Stage 1 silently accepting a command entry with the removed
// identity-key member.
func TestStage1RefusesRemovedIdentityKey(t *testing.T) {
	raw := []byte(`{"protocol-version":1,"commands":[{"name":"show test","shape":"map","identity-key":"address"}]}`)
	_, err := rpc.DecodeDeclaration("identity-key-probe", raw)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "identity-key")
	assert.Contains(t, err.Error(), "key ze does not know")
}
