//go:build ze_web

package hub

import (
	"testing"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
)

func hasCompletion(comps []cli.Completion, text string) bool {
	for _, s := range comps {
		if s.Text == text {
			return true
		}
	}
	return false
}

// completionHelp answers the summary of the completion whose text is text,
// and whether one was offered.
func completionHelp(comps []cli.Completion, text string) (string, bool) {
	for _, s := range comps {
		if s.Text == text {
			return s.ShortHelp, true
		}
	}
	return "", false
}

// TestPluginAwareCommandCompleterIsLive verifies the web completer reads the
// CURRENT registry on every request, in the state every daemon holds: the
// YANG tree holds the plugin command's node whether or not its plugin runs, so
// the command is offered throughout, and the summary its plugin declared fills
// the node's empty summary while the plugin is registered and is gone once it
// exits -- without rebuilding the completer.
//
// VALIDATES: completion offers a plugin command from its node, and reads its
// registered help per request (command.OverlayCommandPaths).
// PREVENTS: a stale snapshot that keeps a departed plugin's text, and a
// registry entry adding a token the YANG tree does not hold.
func TestPluginAwareCommandCompleterIsLive(t *testing.T) {
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"myplugin": {Name: "myplugin", Children: map[string]*command.Node{
				"thing": {Name: "thing", WireMethod: "ze-myplugin:thing"},
			}},
		}},
	}}
	var live []command.CommandEntry
	c := newPluginAwareCommandCompleter(tree, func() []command.CommandEntry { return live }, nil, command.SurfaceWebCompletion)

	// Nothing registered yet: the node is offered, with no summary.
	if help, offered := completionHelp(c.Complete("show myplugin "), "thing"); !offered || help != "" {
		t.Fatalf("before registration: thing offered=%v help=%q, want offered with no help", offered, help)
	}

	// Register: the summary appears on the next request, no rebuild, and an
	// entry the tree holds no node for adds no token.
	live = []command.CommandEntry{
		{Name: "show myplugin thing", ShortHelp: "plugin cmd"},
		{Name: "show myplugin ghost", ShortHelp: "no node"},
	}
	comps := c.Complete("show myplugin ")
	if help, offered := completionHelp(comps, "thing"); !offered || help != "plugin cmd" {
		t.Fatalf("after registration: thing offered=%v help=%q, want the plugin's summary", offered, help)
	}
	if hasCompletion(comps, "ghost") {
		t.Errorf("an entry with no node was offered: %v", comps)
	}

	// Unregister (plugin exited): the node stays, its plugin's text goes.
	live = nil
	if help, offered := completionHelp(c.Complete("show myplugin "), "thing"); !offered || help != "" {
		t.Errorf("after exit: thing offered=%v help=%q, want offered with no help", offered, help)
	}
	if got := tree.Children["show"].Children["myplugin"].Children["thing"].ShortHelp; got != "" {
		t.Errorf("the completer wrote %q into the shared tree", got)
	}
}

// TestPluginAwareCommandCompleterYANGWins verifies the immutable YANG tree is
// never shadowed by a plugin entry that names the same token, preserving builtin
// precedence at the completion layer.
//
// VALIDATES: AC-5 -- YANG-backed commands keep their description/behavior.
// PREVENTS: a plugin entry overwriting a builtin's help text in completion.
func TestPluginAwareCommandCompleterYANGWins(t *testing.T) {
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"status": {Name: "status", ShortHelp: "YANG status"},
		}},
	}}
	c := newPluginAwareCommandCompleter(tree, func() []command.CommandEntry {
		return []command.CommandEntry{{Name: "show status", ShortHelp: "PLUGIN"}}
	}, nil, command.SurfaceWebCompletion)

	comps := c.Complete("show ")
	var count int
	for _, s := range comps {
		if s.Text == "status" {
			count++
			if s.ShortHelp != "YANG status" {
				t.Errorf("YANG description overridden by plugin: %q", s.ShortHelp)
			}
		}
	}
	if count != 1 {
		t.Errorf("expected exactly one 'status' completion (deduped), got %d", count)
	}
}
