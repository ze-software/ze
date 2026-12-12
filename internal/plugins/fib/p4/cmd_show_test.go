package fibp4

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

// VALIDATES: `show fib p4` has its node in the registered YANG command tree
// (ze-fib-p4-cmd.yang), under the wire method its proxy serves, with no leaf,
// and the proxy forwards to the command fib-p4 declares at Stage 1, which is
// the node's path.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node, which since the leftover-word refusal refuses every
// word typed after it, or a plugin command spelled other than its node path.
func TestShowFIBP4CommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdShowP4))
	require.NotNil(t, node, "the registered command schema has no %s node", cmdShowP4)
	assert.Equal(t, wireShowP4, node.WireMethod)
	assert.Equal(t, wireShowP4, showP4RPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, cmdShowP4, showP4RPC().PluginCommand, "the proxy forwards to the node's path")
	assert.Empty(t, node.ArgDefs, "show fib p4 takes no argument")

	decls := commandDecls()
	require.Len(t, decls, 1, "fib-p4 declares one command")
	assert.Equal(t, cmdShowP4, decls[0].Name, "the command fib-p4 serves is the node's path")
}

// VALIDATES: the model judgment every plugin command meets before its process
// is asked (command.ValidateModelArgs, which ForwardToPlugin runs) accepts
// `show fib p4` alone and refuses any word typed after it with an operator
// error whose problem quotes the line and whose fix carries no refused word.
// PREVENTS: a stray word after `show fib p4` reaching the handler, which
// reads none.
func TestShowFIBP4StrayWordRefused(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdShowP4, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "show fib p4 alone is accepted")

	for _, tc := range []struct {
		words []string
		named string
	}{
		{[]string{"bogus"}, "the word bogus"},
		{[]string{"10.0.0.0/8"}, "the word 10.0.0.0/8"},
		{[]string{"bogus", "extra"}, "the words bogus extra"},
	} {
		words := tc.words
		_, err := command.ValidateModelArgs(cmdShowP4, words, nil)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", words, err)
		typed := cmdShowP4 + " " + strings.Join(words, " ")
		assert.Equal(t, `"`+typed+`" holds `+tc.named+`, which `+cmdShowP4+` does not take`, refusal.Problem(), "problem of %q", words)
		assert.NotEmpty(t, refusal.Why(), "why of %q", words)
		assert.True(t, strings.HasPrefix(refusal.Fix(), cmdShowP4), "fix of %q starts at the command: %q", words, refusal.Fix())
		assert.NotContains(t, refusal.Fix(), words[0], "fix of %q copies no refused word", words)
	}
}
