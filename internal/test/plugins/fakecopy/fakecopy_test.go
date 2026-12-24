// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered

package fakecopy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// section answers the section that ze delivers for the block fakecopy.
func section(data string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: Name, Data: data}}
}

func requireAnswer(t *testing.T, c *wordCopy, word string) {
	t.Helper()
	status, answer, err := c.execute("", "show fakecopy", nil, "", nil)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	require.Equal(t, map[string]any{"network-instance": "default", "word": word}, answer)
}

// VALIDATES: the plugin answers the instance and the word of the configuration
// that it runs, after a start, a commit, and a commit that is taken back.
// PREVENTS: a functional test that reads the word and learns nothing about the
// configuration that the process holds.
// MUTATION: in rollback, remove `c.word = c.previous`, and the word after the
// commit that is taken back stays "two". In apply, remove
// `c.word = *c.verified`, and the word after the commit stays "one".
func TestCopyAnswersTheWordOfItsBlock(t *testing.T) {
	c := &wordCopy{block: Name}
	require.NoError(t, c.configure(section(`{"fakecopy":{"word":"one"}}`)))
	requireAnswer(t, c, "one")

	require.NoError(t, c.verify(section(`{"fakecopy":{"word":"two"}}`)))
	requireAnswer(t, c, "one")
	require.NoError(t, c.apply(nil))
	requireAnswer(t, c, "two")
	require.NoError(t, c.rollback("tx-1"))
	requireAnswer(t, c, "one")

	// A commit that has no section of this block leaves the word.
	require.NoError(t, c.verify(nil))
	require.NoError(t, c.apply(nil))
	requireAnswer(t, c, "one")

	// A block with no word, and a block that is gone, have the empty word.
	for _, data := range []string{`{"fakecopy":{}}`, `{}`} {
		require.NoError(t, c.configure(section(`{"fakecopy":{"word":"one"}}`)))
		require.NoError(t, c.verify(section(data)))
		require.NoError(t, c.apply(nil))
		requireAnswer(t, c, "")
	}
}

// VALIDATES: the default copy refuses a block of another network instance, a
// block of another shape, and a command that it does not have.
// PREVENTS: the word of `red` taken as the word of the default instance.
// MUTATION: in wordOf, remove the refusal of a section with a NetworkInstance,
// and the first case is accepted.
func TestCopyRefusesWhatItDoesNotServe(t *testing.T) {
	c := &wordCopy{block: Name}
	red := []sdk.ConfigSection{{
		Root: "network/instance/*/fakecopy", NetworkInstance: "red",
		Data: `{"network":{"instance":{"red":{"fakecopy":{"word":"two"}}}}}`,
	}}
	require.ErrorIs(t, c.configure(red), errOtherInstance)
	require.ErrorIs(t, c.verify(red), errOtherInstance)
	require.ErrorIs(t, c.configure(section(`{"fakecopy":"one"}`)), errBadBlock)
	require.ErrorIs(t, c.configure(section(`{"fakecopy":{"word":1}}`)), errBadBlock)

	_, _, err := c.execute("", "show other", nil, "", nil)
	require.ErrorIs(t, err, errUnknownCommand)
}

// VALIDATES: the program of its own declares a block, a command and two YANG
// modules under its own name.
// PREVENTS: a program that collides with the compiled-in fakecopy of the same
// ze, which owns the block and the modules of that name.
// MUTATION: in ProgramDeclaration, call Declaration(Name), and the block and
// the command are those of the compiled-in plugin.
func TestProgramDeclaresItsOwnName(t *testing.T) {
	declaration := ProgramDeclaration("guard")
	require.Equal(t, []string{"guard"}, declaration.WantsConfig)
	require.Len(t, declaration.Commands, 1)
	require.Equal(t, "show guard", declaration.Commands[0].Name)
	require.Len(t, declaration.Schemas, 2)
	for i, module := range []string{"guard-conf", "guard-cmd"} {
		schema := declaration.Schemas[i]
		require.Equal(t, module, schema.Module)
		require.True(t, strings.HasPrefix(schema.YANGText, "module "+module+" {"), schema.YANGText)
		require.Contains(t, schema.YANGText, `namespace "`+schema.Namespace+`";`)
		require.NotContains(t, schema.YANGText, namePlaceholder)
	}
}
