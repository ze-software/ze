//go:build ze_web || ze_ssh

// Design: docs/architecture/api/commands.md -- plugin command completion
// Overview: service_web.go -- web service that builds the completer
// Related: session_factory.go -- the SSH counterpart (buildSessionModelFactory)
package hub

import (
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
)

// pluginAwareCommandCompleter serves operational completions from an immutable
// YANG command tree, which holds every command, plugin commands included: each
// is the path of a ze:command node, and the node carries the command's two help
// texts and its ze:hidden, so the tree alone answers both (spec
// cli-command-rationalization-families AC-99, AC-102). For each request the
// request-owned argument producers hang on a copy of that tree
// (WithArgCompletion): the tree is long-lived and shared, so nothing is written
// into it. SSH uses the same completer with a session-bound query.
type pluginAwareCommandCompleter struct {
	base      *command.Node                     // YANG tree; never mutated
	arguments func(*command.Node) *command.Node // Request-owned argument hints.
}

// newPluginAwareCommandCompleter wraps the YANG tree, less the streaming-only
// commands the surface does not offer.
func newPluginAwareCommandCompleter(tree *command.Node, arguments func(*command.Node) *command.Node, surface command.Surface) *pluginAwareCommandCompleter {
	tree = command.WithoutCommandPaths(tree, streamingPathsOff(surface))
	return &pluginAwareCommandCompleter{base: tree, arguments: arguments}
}

// Complete satisfies zeweb.CommandCompleter (cli.Completion is a type alias of
// contract.Completion). The tokens and their help are the YANG tree's.
func (c *pluginAwareCommandCompleter) Complete(input string) []cli.Completion {
	return c.completer().Complete(input)
}

func (c *pluginAwareCommandCompleter) CompleteChecked(input string) ([]cli.Completion, error) {
	return c.completer().CompleteChecked(input)
}

func (c *pluginAwareCommandCompleter) CompleteCheckedResult(input string) (cli.CompletionResult, error) {
	return c.completer().CompleteCheckedResult(input)
}

func (c *pluginAwareCommandCompleter) CompleteTypingResult(input string) (cli.CompletionResult, error) {
	return c.completer().CompleteTypingResult(input)
}

func (c *pluginAwareCommandCompleter) GhostText(input string) string {
	return c.completer().GhostText(input)
}

// Explain reads the explanation the command's node declares.
func (c *pluginAwareCommandCompleter) Explain(input string) (string, bool) {
	return c.completer().Explain(input)
}

func (c *pluginAwareCommandCompleter) completer() *cli.CommandCompleter {
	tree := c.base
	if c.arguments != nil {
		tree = c.arguments(tree)
	}
	return cli.NewCommandCompleter(tree)
}
