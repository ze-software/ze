package l2tppool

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

// VALIDATES: `show l2tp pool` has its node in the registered YANG command
// tree (ze-l2tp-pool-cmd.yang), under the wire method its proxy serves, with
// no leaf, and the proxy forwards to the command l2tp-pool declares at Stage
// 1, which is the node's path.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node, which since the leftover-word refusal refuses every
// word typed after it, or a plugin command spelled other than its node path.
func TestShowPoolCommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdShowPool))
	require.NotNil(t, node, "the registered command schema has no %s node", cmdShowPool)
	assert.Equal(t, wireShowPool, node.WireMethod)
	assert.Equal(t, wireShowPool, showPoolRPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, cmdShowPool, showPoolRPC().PluginCommand, "the proxy forwards to the node's path")
	assert.Empty(t, node.ArgDefs, "show l2tp pool takes no argument")

	decls := commandDecls()
	require.Len(t, decls, 1, "l2tp-pool declares one command")
	assert.Equal(t, cmdShowPool, decls[0].Name, "the command l2tp-pool serves is the node's path")
}

// VALIDATES: the model judgment every plugin command meets before its process
// is asked (command.ValidateModelArgs, which ForwardToPlugin runs) accepts
// `show l2tp pool` alone and refuses any word typed after it with an operator
// error whose problem quotes the line and whose fix carries no refused word.
// PREVENTS: a stray word after `show l2tp pool`, such as a pool name the
// command does not select by, reaching the handler, which reads none.
func TestShowPoolStrayWordRefused(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdShowPool, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "show l2tp pool alone is accepted")

	for _, tc := range []struct {
		words []string
		named string
	}{
		{[]string{"bogus"}, "the word bogus"},
		{[]string{"192.0.2.0/24"}, "the word 192.0.2.0/24"},
		{[]string{"bogus", "extra"}, "the words bogus extra"},
	} {
		words := tc.words
		_, err := command.ValidateModelArgs(cmdShowPool, words, nil)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", words, err)
		typed := cmdShowPool + " " + strings.Join(words, " ")
		assert.Equal(t, `"`+typed+`" holds `+tc.named+`, which `+cmdShowPool+` does not take`, refusal.Problem(), "problem of %q", words)
		assert.NotEmpty(t, refusal.Why(), "why of %q", words)
		assert.True(t, strings.HasPrefix(refusal.Fix(), cmdShowPool), "fix of %q starts at the command: %q", words, refusal.Fix())
		assert.NotContains(t, refusal.Fix(), words[0], "fix of %q copies no refused word", words)
	}
}
