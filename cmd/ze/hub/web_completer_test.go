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

// TestPluginAwareCommandCompleterReadsTheNode verifies the completer answers a
// plugin command's summary, explanation and hidden flag from the node of its
// path in the YANG tree alone: the tree holds every plugin command's node
// whether or not its plugin runs, and no registry entry is read (spec
// cli-command-rationalization-families AC-99, AC-102).
//
// VALIDATES: completion offers a plugin command with its node's ze:help,
// Explain answers its node's description, and a node carrying ze:hidden is not
// offered.
// PREVENTS: a second source of help text beside the node, and the terminal
// offering a command its node hides.
func TestPluginAwareCommandCompleterReadsTheNode(t *testing.T) {
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"myplugin": {Name: "myplugin", Children: map[string]*command.Node{
				"thing": {
					Name: "thing", WireMethod: "ze-myplugin:thing",
					ShortHelp: "Show the thing.", Description: "One row for each thing.",
				},
				"secret": {
					Name: "secret", WireMethod: "ze-myplugin:secret",
					ShortHelp: "Show the secret.", Hidden: true,
				},
			}},
		}},
	}}
	c := newPluginAwareCommandCompleter(tree, nil, command.SurfaceWebCompletion)

	comps := c.Complete("show myplugin ")
	if help, offered := completionHelp(comps, "thing"); !offered || help != "Show the thing." {
		t.Fatalf("thing offered=%v help=%q, want offered with its node's summary", offered, help)
	}
	if hasCompletion(comps, "secret") {
		t.Errorf("a node carrying ze:hidden was offered: %v", comps)
	}
	text, found := c.Explain("show myplugin thing")
	if !found || text != "One row for each thing." {
		t.Errorf("Explain = %q, %v, want the node's description", text, found)
	}
}
