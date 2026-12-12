package rs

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

// VALIDATES: `show bgp rs` has its node in the registered YANG command tree
// (ze-rs-cmd.yang), under the wire method its proxy serves, with no leaf, and
// the proxy forwards to the command bgp-rs declares at Stage 1, which is the
// node's path.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node, or a plugin command spelled other than its node path.
func TestShowBGPRSCommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdShowBGPRS))
	require.NotNil(t, node, "the registered command schema has no %s node", cmdShowBGPRS)
	assert.Equal(t, wireShowBGPRS, node.WireMethod)
	assert.Equal(t, wireShowBGPRS, showBGPRSRPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, cmdShowBGPRS, showBGPRSRPC().PluginCommand, "the proxy forwards to the node's path")
	assert.Empty(t, node.ArgDefs, "show bgp rs takes no argument: its one word is its default selector's value")

	decls := commandDecls()
	require.Len(t, decls, 1, "bgp-rs declares one command")
	assert.Equal(t, cmdShowBGPRS, decls[0].Name, "the command bgp-rs serves is the node's path")
}

// VALIDATES: the model judgment every plugin command meets before its process
// is asked (command.ValidateModelArgs, which ForwardToPlugin runs), with the
// bgp-rs Stage 1 declarations recorded: `show bgp rs` alone is accepted, one
// peer typed after it becomes its default selector's `| limit peer`
// operation and is never left as an argument, and a second word is refused
// with an operator error whose fix names the pipe form and copies no refused
// word. Without the declarations, a word typed after it is refused too.
// PREVENTS: a stray word after `show bgp rs` reaching the handler, which reads
// none, or the one peer word the default selector takes refused as leftover.
func TestShowBGPRSWordsJudgedByModel(t *testing.T) {
	_, err := command.ValidateModelArgs(cmdShowBGPRS, []string{"bogus", "extra"}, nil)
	_, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "two words with no declaration recorded: want an operator refusal, got %v", err)

	registerRSPipesForTest(t)

	validated, err := command.ValidateModelArgs(cmdShowBGPRS, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "show bgp rs alone is accepted")

	validated, err = command.ValidateModelArgs(cmdShowBGPRS, []string{"192.0.2.1"}, nil)
	require.NoError(t, err)
	assert.Empty(t, validated.Tokens(), "the peer word is no argument of the handler")
	operations := validated.PipeOperations()
	require.Len(t, operations, 1, "the peer word becomes one operation")
	assert.Equal(t, pipeOpLimit, operations[0].Name)
	assert.Contains(t, operations[0].Args, "192.0.2.1", "the operation carries the peer")

	_, err = command.ValidateModelArgs(cmdShowBGPRS, []string{"192.0.2.1", "extra"}, nil)
	refusal, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "two words: want an operator refusal, got %v", err)
	assert.Contains(t, refusal.Fix(), "| limit peer", "the fix names the pipe form")
	assert.NotContains(t, refusal.Fix(), "extra", "the fix copies no refused word")
}
