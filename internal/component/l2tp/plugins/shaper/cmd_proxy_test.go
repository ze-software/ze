package l2tpshaper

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

// rateTransactionWord is one JSON word of the shape l2tp-auth-radius sends
// (coa_transaction.go callCoAOwner): compact, and one argument however it is
// spelled.
const rateTransactionWord = `{"operation":"rollback","token":"0123456789abcdef"}`

// VALIDATES: show l2tp shaper and request l2tp shaper rate have their nodes in
// the registered YANG command tree (ze-l2tp-shaper-cmd.yang), under the wire
// methods their proxies serve, each proxy forwarding to the plugin command
// equal to its node path; show l2tp shaper declares no leaf and request l2tp
// shaper rate declares the one leaf its handler reads, transaction.
// PREVENTS: either command living only in the plugin's Stage 1 declaration,
// an RPC with no YANG node, which since the leftover-word refusal refuses
// every word typed after it.
func TestShaperCommandsAreInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)

	wires := map[string]string{cmdShowShaper: wireShowShaper, rateCommand: wireRateCommand}
	for _, rpc := range commandRPCs() {
		path := rpc.PluginCommand
		node := command.FindNode(tree, strings.Fields(path))
		require.NotNil(t, node, "the registered command schema has no %s node", path)
		assert.Equal(t, wires[path], node.WireMethod, "wire method of %s", path)
		assert.Equal(t, wires[path], rpc.WireMethod, "the proxy of %s serves its node's wire method", path)
	}

	show := command.FindNode(tree, strings.Fields(cmdShowShaper))
	require.NotNil(t, show)
	assert.Empty(t, show.ArgDefs, "show l2tp shaper takes no argument")

	rate := command.FindNode(tree, strings.Fields(rateCommand))
	require.NotNil(t, rate)
	require.Len(t, rate.ArgDefs, 1, "request l2tp shaper rate takes one argument")
	assert.True(t, rate.Hidden, "the node of request l2tp shaper rate carries ze:hidden, its only hidden flag")
}

// VALIDATES: the words l2tp-auth-radius hands request l2tp shaper rate through
// dispatch-command-args (the keyword transaction and one JSON word) pass the
// model judgment every plugin command meets before its process is asked
// (command.ValidateModelArgs, which ForwardToPlugin runs through
// modelJudgedArgs), unchanged and in order; a word after the JSON word, a JSON
// word without its keyword, and any word after show l2tp shaper are refused
// with an operator error, before the plugin runs.
// PREVENTS: the RADIUS CoA rate transaction refused as leftover words, as it
// was while the command had no node, and a stray word reaching rateOperation.
func TestShaperCommandWordsJudgedByModel(t *testing.T) {
	sent := []string{leafTransaction, rateTransactionWord}
	validated, err := command.ValidateModelArgs(rateCommand, sent, nil)
	require.NoError(t, err)
	assert.Equal(t, sent, validated.Tokens(), "the plugin is sent the keyword and the JSON word as given")
	value, found := validated.Keyed(leafTransaction)
	require.True(t, found, "the JSON word is bound to the transaction leaf")
	assert.Equal(t, rateTransactionWord, value)

	refused := map[string][]string{
		rateCommand + " with a stray word": {leafTransaction, rateTransactionWord, "extra"},
		rateCommand + " without keyword":   {rateTransactionWord},
		cmdShowShaper + " with a word":     {"bogus"},
	}
	for name, words := range refused {
		path := rateCommand
		if strings.HasPrefix(name, cmdShowShaper) {
			path = cmdShowShaper
		}
		_, err := command.ValidateModelArgs(path, words, nil)
		_, isRefusal := errors.AsType[*opererr.Error](err)
		assert.True(t, isRefusal, "%s: want an operator refusal, got %v", name, err)
	}

	validated, err = command.ValidateModelArgs(cmdShowShaper, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "show l2tp shaper alone is accepted")
}
