package mrt

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: `request mrt dump-rib` has its node in the registered YANG
// command tree (ze-mrt-cmd.yang), under the wire method its proxy serves,
// with no leaf, and the proxy forwards to the command the mrt plugin declares
// at Stage 1, which is the node's path.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node, which since the leftover-word refusal refuses every
// word typed after it, or a plugin command spelled other than its node path.
func TestDumpRIBCommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdDumpRIB))
	require.NotNil(t, node, "the registered command schema has no %s node", cmdDumpRIB)
	assert.Equal(t, wireDumpRIB, node.WireMethod)
	assert.Equal(t, wireDumpRIB, dumpRIBRPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, cmdDumpRIB, dumpRIBRPC().PluginCommand, "the proxy forwards to the node's path")
	assert.Empty(t, node.ArgDefs, "request mrt dump-rib takes no argument")

	decls := commandDecls()
	require.Len(t, decls, 1, "the mrt plugin declares one command")
	assert.Equal(t, cmdDumpRIB, decls[0].Name, "the command the mrt plugin serves is the node's path")
}

// VALIDATES: the model judgment every plugin command meets before its process
// is asked (command.ValidateModelArgs, which ForwardToPlugin runs) accepts
// `request mrt dump-rib` alone and refuses any word typed after it with an
// operator error whose problem quotes the line and whose fix carries no
// refused word.
// PREVENTS: a stray word after `request mrt dump-rib` reaching the handler,
// which reads none, so a file name typed after it would be dropped in silence.
func TestDumpRIBStrayWordRefused(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdDumpRIB, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "request mrt dump-rib alone is accepted")

	for _, tc := range []struct {
		words []string
		named string
	}{
		{[]string{"bogus"}, "the word bogus"},
		{[]string{"/tmp/rib.mrt"}, "the word /tmp/rib.mrt"},
		{[]string{"bogus", "extra"}, "the words bogus extra"},
	} {
		words := tc.words
		_, err := command.ValidateModelArgs(cmdDumpRIB, words, nil)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", words, err)
		typed := cmdDumpRIB + " " + strings.Join(words, " ")
		assert.Equal(t, `"`+typed+`" holds `+tc.named+`, which `+cmdDumpRIB+` does not take`, refusal.Problem(), "problem of %q", words)
		assert.NotEmpty(t, refusal.Why(), "why of %q", words)
		assert.True(t, strings.HasPrefix(refusal.Fix(), cmdDumpRIB), "fix of %q starts at the command: %q", words, refusal.Fix())
		assert.NotContains(t, refusal.Fix(), words[0], "fix of %q copies no refused word", words)
	}
}
