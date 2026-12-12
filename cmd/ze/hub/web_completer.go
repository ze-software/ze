//go:build ze_web || ze_ssh

// Design: docs/architecture/api/commands.md -- plugin command completion injection
// Overview: service_web.go -- web service that builds the completer
// Related: session_factory.go -- the SSH counterpart (buildSessionModelFactory)
package hub

import (
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
)

// pluginAwareCommandCompleter serves operational completions from an immutable
// YANG command tree, which holds every command, plugin commands included (each
// is the path of a ze:command node). For each request it reads a throwaway
// copy of that tree (command.OverlayCommandPaths): the help each registered
// plugin command declared fills its node where the node declares none, and the
// request-owned argument producers hang on the copy. The tree is long-lived
// and shared, so neither is written into it: that would race with other
// readers and keep a departed plugin's text. A plugin that registers after the
// tree is built (every external plugin declares at Stage 1) has its texts on
// the next request. The copy is a handful of nodes and completion runs at
// human-typing frequency, so the per-request cost is negligible. SSH uses the
// same completer with a session-bound query.
type pluginAwareCommandCompleter struct {
	base      *command.Node                     // YANG tree; never mutated
	entries   func() []command.CommandEntry     // live, non-Hidden plugin commands
	arguments func(*command.Node) *command.Node // Request-owned argument hints.
}

// newPluginAwareCommandCompleter wraps the YANG tree and a live plugin-command
// source. entries must be non-nil.
func newPluginAwareCommandCompleter(tree *command.Node, entries func() []command.CommandEntry, arguments func(*command.Node) *command.Node, surface command.Surface) *pluginAwareCommandCompleter {
	tree = command.WithoutCommandPaths(tree, streamingPathsOff(surface))
	return &pluginAwareCommandCompleter{base: tree, entries: entries, arguments: arguments}
}

// Complete satisfies zeweb.CommandCompleter (cli.Completion is a type alias of
// contract.Completion). The tokens are the YANG tree's; a plugin entry adds
// none, and its help never replaces the help a node declares.
func (c *pluginAwareCommandCompleter) Complete(input string) []cli.Completion {
	return c.completer().Complete(input)
}

func (c *pluginAwareCommandCompleter) CompleteChecked(input string) ([]cli.Completion, error) {
	return c.completer().CompleteChecked(input)
}

func (c *pluginAwareCommandCompleter) GhostText(input string) string {
	return c.completer().GhostText(input)
}

// Explain reads the same per-request copy as Complete: a node's own
// explanation wins, and a departed plugin's Stage 1 explanation is gone on the
// next request.
func (c *pluginAwareCommandCompleter) Explain(input string) (string, bool) {
	return c.completer().Explain(input)
}

func (c *pluginAwareCommandCompleter) completer() *cli.CommandCompleter {
	tree := command.OverlayCommandPaths(c.base, c.entries())
	if c.arguments != nil {
		tree = c.arguments(tree)
	}
	return cli.NewCommandCompleter(tree)
}
