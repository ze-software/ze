package cos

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

// sessionTransactionWord is one JSON word of the shape l2tp-auth-radius sends
// (coa_transaction.go callCoAOwner).
const sessionTransactionWord = `{"operation":"commit","token":"0123456789abcdef"}`

// VALIDATES: request class-of-service session has its node in the registered
// YANG command tree (ze-cos-cmd.yang), hidden, under the wire method its proxy
// serves, the proxy forwarding to the plugin command equal to the node path,
// with the one leaf its handler reads, transaction.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node, which since the leftover-word refusal refuses every
// word typed after it.
func TestSessionCommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(sessionCommand))
	require.NotNil(t, node, "the registered command schema has no %s node", sessionCommand)
	assert.Equal(t, wireSessionCommand, node.WireMethod)
	assert.Equal(t, wireSessionCommand, sessionCommandRPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, sessionCommand, sessionCommandRPC().PluginCommand, "the proxy forwards to the plugin's command")
	require.Len(t, node.ArgDefs, 1, "the command takes one argument")
	assert.True(t, node.Hidden, "the node carries ze:hidden, the command's only hidden flag")
}

// VALIDATES: the words l2tp-auth-radius hands request class-of-service session
// through dispatch-command-args (the keyword transaction and one JSON word)
// pass the model judgment every plugin command meets before its process is
// asked (command.ValidateModelArgs, which ForwardToPlugin runs through
// modelJudgedArgs), unchanged and in order, while a word after the JSON word,
// or a JSON word without its keyword, is refused with an operator error.
// PREVENTS: the RADIUS CoA class-of-service transaction refused as leftover
// words, as it was while the command had no node, and a stray word reaching
// executeSessionTransaction.
func TestSessionCommandWordsJudgedByModel(t *testing.T) {
	sent := []string{leafTransaction, sessionTransactionWord}
	validated, err := command.ValidateModelArgs(sessionCommand, sent, nil)
	require.NoError(t, err)
	assert.Equal(t, sent, validated.Tokens(), "the plugin is sent the keyword and the JSON word as given")
	value, found := validated.Keyed(leafTransaction)
	require.True(t, found, "the JSON word is bound to the transaction leaf")
	assert.Equal(t, sessionTransactionWord, value)

	for _, words := range [][]string{
		{leafTransaction, sessionTransactionWord, "extra"},
		{sessionTransactionWord},
	} {
		_, err := command.ValidateModelArgs(sessionCommand, words, nil)
		_, isRefusal := errors.AsType[*opererr.Error](err)
		assert.True(t, isRefusal, "%q: want an operator refusal, got %v", words, err)
	}
}
