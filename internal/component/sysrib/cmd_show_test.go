package sysrib

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: every command the system RIB declares at Stage 1 (show rib, show
// rib rpf, show rib nexthop) has its node in the registered YANG command tree
// (ze-sysrib-cmd.yang), under the wire method of the proxy that forwards it,
// the proxy's plugin command is the node's path, show rib and show rib nexthop
// declare no leaf, and show rib rpf declares exactly its two mandatory
// leaves, family then address.
// PREVENTS: a system RIB command living only in the plugin's Stage 1
// declaration, an RPC with no YANG node, which since the leftover-word refusal
// refuses every word typed after it, a proxy whose plugin command is not its
// node path, or show rib rpf taking words other than the two its handler reads.
func TestSysribShowCommandsAreInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)

	leaves := map[string][]string{
		cmdShowRIB:        nil,
		cmdShowRIBRPF:     {rpfLeafFamily, rpfLeafAddress},
		cmdShowRIBNexthop: nil,
	}
	proxied := make([]string, 0, len(showCommandRPCs()))
	for _, rpc := range showCommandRPCs() {
		node := command.FindNode(tree, strings.Fields(rpc.PluginCommand))
		require.NotNil(t, node, "the registered command schema has no %s node", rpc.PluginCommand)
		assert.Equal(t, rpc.WireMethod, node.WireMethod, "the proxy of %s serves its node's wire method", rpc.PluginCommand)
		want, known := leaves[rpc.PluginCommand]
		require.True(t, known, "the proxy of %s serves a command this test does not know", rpc.PluginCommand)
		var declared []string
		for _, def := range node.ArgDefs {
			declared = append(declared, def.Name())
			assert.True(t, def.Mandatory(), "%s leaf %s is mandatory", rpc.PluginCommand, def.Name())
		}
		assert.Equal(t, want, declared, "the leaves %s declares", rpc.PluginCommand)
		proxied = append(proxied, rpc.PluginCommand)
	}

	declared := make([]string, 0, len(commandDecls()))
	for _, decl := range commandDecls() {
		declared = append(declared, decl.Name)
	}
	slices.Sort(proxied)
	slices.Sort(declared)
	assert.Equal(t, declared, proxied, "every command the system RIB serves has a proxy and a node, and no other")
}

// VALIDATES: the model judgment every plugin command meets before its process
// is asked (command.ValidateModelArgs, which ForwardToPlugin runs) accepts each
// system RIB show command that declares no leaf alone, and refuses any word
// typed after show rib or show rib nexthop, which the model judges with no
// default selector recorded, with an operator error whose problem quotes the
// line and whose fix carries no refused word.
// PREVENTS: a stray word after one of those commands reaching a handler that
// reads none.
func TestSysribShowCommandsRefuseAStrayWord(t *testing.T) {
	for _, path := range []string{cmdShowRIB, cmdShowRIBNexthop} {
		validated, err := command.ValidateModelArgs(path, nil, nil)
		require.NoError(t, err, "%s alone", path)
		assert.Empty(t, validated.Tokens(), "%s alone is accepted", path)
	}

	for _, path := range []string{cmdShowRIB, cmdShowRIBNexthop} {
		for _, tc := range []struct {
			words []string
			named string
		}{
			{[]string{"bogus"}, "the word bogus"},
			{[]string{"bogus", "extra"}, "the words bogus extra"},
		} {
			words := tc.words
			_, err := command.ValidateModelArgs(path, words, nil)
			refusal, isRefusal := errors.AsType[*opererr.Error](err)
			require.True(t, isRefusal, "%s %q: want an operator refusal, got %v", path, words, err)
			typed := path + " " + strings.Join(words, " ")
			assert.Equal(t, `"`+typed+`" holds `+tc.named+`, which `+path+` does not take`, refusal.Problem(), "problem of %s %q", path, words)
			assert.NotContains(t, refusal.Fix(), words[0], "fix of %s %q copies no refused word", path, words)
		}
	}
}

// VALIDATES: the typed route for `show rib`, whose node declares no leaf:
// with the system RIB's Stage 1 declarations recorded, one prefix typed after
// the command is rewritten by the dispatcher into the `| limit exact` key of
// its default selector, and a second word is refused with an operator error
// whose fix is the pipe form of the selector's first choice, `| limit
// longest-match`, with its kind's example.
// PREVENTS: the YANG node of `show rib` taking the prefix as an argument, the
// leftover-word refusal refusing the one word the command's default selector
// takes, or the two-word refusal fixing the line with another key's form.
func TestShowRIBPrefixWordRewrittenToExact(t *testing.T) {
	registerSysRIBDeclarations(t)

	line, err := command.CanonicalLine(cmdShowRIB + " 10.0.0.0/24")
	require.NoError(t, err)
	assert.Equal(t, cmdShowRIB+" | limit exact 10.0.0.0/24", line)

	input := cmdShowRIB + " 10.0.0.0/24 extra"
	_, err = command.CanonicalLine(input)
	refusal, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "%q: want an operator refusal, got %v", input, err)
	assert.Equal(t, cmdShowRIB+" | limit longest-match 192.0.2.1", refusal.Fix(), "the fix of %q is the first choice's pipe form", input)
	assert.NotContains(t, refusal.Fix(), "extra", "the fix of %q copies no refused word", input)
}
