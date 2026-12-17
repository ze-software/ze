// Design: docs/architecture/api/commands.md -- a grouping that leads only to hidden commands is offered nowhere.
package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// providerGroupingTree builds `show` with a visible command (`rib`), a
// grouping that holds only a hidden command (`gizmo rib`, the shape of a
// protocol provider's grouping), a grouping whose
// hidden command sits one grouping deeper (`deep inner rib`), a grouping that
// holds a hidden and a visible command (`gadget`), and a command whose only
// child is hidden (`widget`, itself a command). No node is named by the code
// under test: concealment is read from the tree alone.
func providerGroupingTree() *Node {
	hiddenRib := func() *Node {
		return &Node{Name: "rib", Hidden: true, WireMethod: "ze-test:provider-rib", ShortHelp: "hidden provider command"}
	}
	return &Node{Children: map[string]*Node{
		"show": {Name: "show", ShortHelp: "Read-only commands", Children: map[string]*Node{
			"rib": {Name: "rib", WireMethod: "ze-test:show-rib", ShortHelp: "The system RIB"},
			"gizmo": {Name: "gizmo", ShortHelp: "Provider of show rib", Children: map[string]*Node{
				"rib": hiddenRib(),
			}},
			"deep": {Name: "deep", Children: map[string]*Node{
				"inner": {Name: "inner", Children: map[string]*Node{"rib": hiddenRib()}},
			}},
			"gadget": {Name: "gadget", ShortHelp: "Gadget state", Children: map[string]*Node{
				"rib":    hiddenRib(),
				"status": {Name: "status", WireMethod: "ze-test:gadget-status", ShortHelp: "Gadget status"},
			}},
			"widget": {Name: "widget", WireMethod: "ze-test:widget", ShortHelp: "Widget state", Children: map[string]*Node{
				"rib": hiddenRib(),
			}},
		}},
	}}
}

// TestHelpLeavesOutAGroupingOfHiddenCommands proves help lists no grouping
// every child of which is hidden, at any depth, and keeps every other node.
//
// VALIDATES: `show` lists `rib`, `gadget` and `widget`, and neither `gizmo`
// nor `deep`, whose only commands are hidden; `gadget` lists `status` alone;
// the help of `gizmo` lists nothing; a command whose only child is hidden is
// still listed, because it is a command itself (spec-show-rib-9-static-connected
// AC-5: a provider's grouping is no command an operator can type).
// PREVENTS: help offering a provider's grouping, a word the dispatcher refuses
// as an unknown command, because only its hidden child carries ze:hidden.
func TestHelpLeavesOutAGroupingOfHiddenCommands(t *testing.T) {
	root := providerGroupingTree()

	assert.Equal(t, []string{"gadget", "rib", "widget"}, SubcommandNames(root.Children["show"]))
	assert.Equal(t, []string{"status"}, SubcommandNames(FindNode(root, []string{"show", "gadget"})))
	assert.Empty(t, HelpEntries(root, []string{"show", "gizmo"}), "the help of a grouping of hidden commands lists nothing")
	assert.Empty(t, HelpEntries(root, []string{"show", "deep"}), "the help of a grouping of hidden commands lists nothing")
	assert.Equal(t, "subcommands: gadget, rib, widget", describeChildren(root.Children["show"]),
		"a summary of children names no grouping of hidden commands")
}

// TestTabLeavesOutAGroupingOfHiddenCommands proves completion offers no
// grouping every child of which is hidden, and offers nothing below one.
//
// VALIDATES: Tab after `show ` offers `gadget`, `rib` and `widget`, never
// `gizmo` or `deep`; Tab after `show gizmo ` and `show deep ` offers nothing,
// and Explain does not answer for them; Tab after `show gadget ` offers
// `status` alone (spec-show-rib-9-static-connected AC-5).
// PREVENTS: Tab completing a provider's grouping, a word the dispatcher
// refuses as an unknown command.
func TestTabLeavesOutAGroupingOfHiddenCommands(t *testing.T) {
	completer := NewTreeCompleter(providerGroupingTree())

	assert.Equal(t, []string{"gadget", "rib", "widget"}, suggestionTexts(completer.Complete("show ")))
	assert.Empty(t, completer.Complete("show gi"), "Tab completed a grouping of hidden commands")
	assert.Empty(t, completer.Complete("show gizmo "), "Tab offered below a grouping of hidden commands")
	assert.Empty(t, completer.Complete("show deep "), "Tab offered below a grouping of hidden commands")
	assert.Equal(t, []string{"status"}, suggestionTexts(completer.Complete("show gadget ")))

	_, found := completer.Explain("show gizmo")
	assert.False(t, found, "Explain answered for a grouping of hidden commands")
}

// TestConcealedReadsTheTreeOnly proves the judgment a grouping gets: hidden
// itself, or no command of its own with every child concealed.
//
// VALIDATES: a grouping with no children, a command, a node that completes
// dynamic children and a registered completion-only command are not
// concealed by hidden children; a grouping whose children are all hidden is.
// PREVENTS: an empty grouping or a typeable node disappearing from help and
// Tab because of how its children are marked.
func TestConcealedReadsTheTreeOnly(t *testing.T) {
	hidden := map[string]*Node{"x": {Name: "x", Hidden: true}}

	require.True(t, (&Node{Name: "g", Children: hidden}).concealed(), "a grouping of hidden children")
	require.True(t, (&Node{Name: "h", Hidden: true}).concealed(), "a hidden node")
	require.False(t, (&Node{Name: "e"}).concealed(), "a grouping with no children")
	require.False(t, (&Node{Name: "c", WireMethod: "ze-test:c", Children: hidden}).concealed(), "a command")
	require.False(t, (&Node{Name: "d", Children: hidden, DynamicChildren: func() []Suggestion { return nil }}).concealed(),
		"a node that completes dynamic children")
	require.False(t, (&Node{Name: "r", Children: hidden, completionCommand: true}).concealed(),
		"a registered completion-only command")
}
