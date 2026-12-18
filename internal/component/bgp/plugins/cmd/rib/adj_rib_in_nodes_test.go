// Design: docs/architecture/api/commands.md -- every RPC a plugin answers has a YANG node
// Related: rib.go -- positionalCommands, the proxies of the bgp-adj-rib-in commands that read no word

package rib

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

// Paths of the bgp-adj-rib-in commands whose handler reads no word, as the
// plugin registers them and its senders dispatch them: bgp-rpki sends
// disable-validation (rpki_reload.go), bgp-rr and bgp-rs send claim-replay
// (rr.go, server_handlers.go), and the bgp provider of show rib (forwardRibRoutes) forwards the three query
// commands (forwardRibRoutes).
const (
	pathDisableValidation = "request bgp adj-rib-in disable-validation"
	pathClaimReplay       = "request bgp adj-rib-in claim-replay"
)

// argumentlessAdjRIBInCommands answers each bgp-adj-rib-in command whose
// handler reads no word, and whether it is plugin-to-plugin plumbing, which
// its node hides with ze:hidden.
func argumentlessAdjRIBInCommands() map[string]bool {
	return map[string]bool{
		pathDisableValidation:     false,
		pathClaimReplay:           true,
		cmdAdjRIBInQueryRoutes:    true,
		cmdAdjRIBInQueryPrePolicy: true,
		cmdAdjRIBInQueryStatus:    true,
	}
}

// TestArgumentlessAdjRIBInCommandsHaveNodes proves that each bgp-adj-rib-in
// command whose handler reads no word has its node in the registered YANG
// command tree (ze-rib-cmd.yang), under the wire method of the proxy that
// forwards it, whose plugin command is the node's path; that the node
// declares no leaf; and that it is hidden exactly when the command is
// plugin-to-plugin plumbing. The node is the one source of that flag: the
// plugin's Stage 1 declaration carries none.
//
// VALIDATES: request bgp adj-rib-in disable-validation, claim-replay,
// query-routes, query-pre-policy and query-status each have a node and a
// proxy.
// PREVENTS: a command bgp-adj-rib-in answers living only in the plugin's
// Stage 1 declaration, an RPC with no YANG node, whose plugin-originated
// dispatch the dispatcher cannot judge against a node; a plumbing command
// shown in operator help.
func TestArgumentlessAdjRIBInCommandsHaveNodes(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)

	for path, hidden := range argumentlessAdjRIBInCommands() {
		positional := positionalOf(t, path)
		assert.True(t, positional.adjRIBIn, "%s is answered by bgp-adj-rib-in", path)
		assert.Empty(t, positional.leaves, "%s hands the plugin no word", path)

		node := command.FindNode(tree, strings.Fields(path))
		require.NotNil(t, node, "the registered command schema has no %s node", path)
		assert.Equal(t, positional.wireMethod, node.WireMethod, "the proxy of %s serves its node's wire method", path)
		assert.Empty(t, node.ArgDefs, "%s takes no argument", path)
		assert.Equal(t, hidden, node.Hidden, "%s is hidden exactly when it is plugin-to-plugin plumbing", path)
	}
}

// TestArgumentlessAdjRIBInCommandsRefuseAStrayWord proves that each of those
// commands, judged as the dispatcher judges the words a sender hands it
// (command.ValidateModelArgs, which ForwardToPlugin runs), accepts the line
// with no word, the proxy then handing the plugin no word, and refuses any
// word typed after it with the leftover refusal, whose fix is the command
// alone.
//
// VALIDATES: the lines bgp-rpki, bgp-rr, bgp-rs and the bgp provider of show rib send
// (no word) still pass, and a stray word is refused before the plugin runs.
// PREVENTS: a word after one of those commands reaching a handler that reads
// none.
func TestArgumentlessAdjRIBInCommandsRefuseAStrayWord(t *testing.T) {
	const stray = "zzstray"
	for path := range argumentlessAdjRIBInCommands() {
		args, err := judgePositional(t, path, nil)
		require.NoError(t, err, "%s alone", path)
		assert.Empty(t, args, "%s alone hands the plugin no word", path)

		_, err = command.ValidateModelArgs(path, []string{stray}, nil)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "%s %s: want an operator refusal, got %v", path, stray, err)
		assert.Equal(t, `"`+path+` `+stray+`" holds the word `+stray+", which "+path+" does not take", refusal.Problem(), "problem of %s", path)
		assert.Equal(t, path, refusal.Fix(), "the fix of %s is the command alone", path)
	}
}
