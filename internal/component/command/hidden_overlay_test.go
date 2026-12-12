// Design: docs/architecture/api/commands.md -- hidden tree projections.
package command

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHiddenCommandOverlayRetainsAncestorVisibility overlays a plugin entry
// on its node below a hidden grouping, and merges the same entry into a tree
// that lacks the node, and compares what discovery shows.
//
// VALIDATES: the overlay copies the node below a hidden grouping, keeping the
// node's own help and writing none of the entry's, without making it
// discoverable, and MergeCommandPaths gives a node it creates below a hidden
// grouping that grouping's visibility.
// PREVENTS: a registry entry's help text surfacing a hidden command in
// completion or help, or replacing the text its node declares (spec
// cli-command-rationalization-families AC-102).
func TestHiddenCommandOverlayRetainsAncestorVisibility(t *testing.T) {
	base := &Node{Children: map[string]*Node{
		"public": {Name: "public", Description: "Public command."},
		"secret": {Name: "secret", Hidden: true, Children: map[string]*Node{
			"child": {
				Name: "child", Hidden: true, WireMethod: "ze-test:secret-child",
				ShortHelp: "Secret child", Description: "Secret command.",
			},
		}},
	}}
	entries := []CommandEntry{{Name: "secret child", ShortHelp: "Entry summary", Description: "Entry explanation."}}
	overlay := OverlayCommandPaths(base, entries)
	copied := FindNode(overlay, []string{"secret", "child"})
	require.NotSame(t, base.Children["secret"].Children["child"], copied, "the overlay must answer a copy of the node")
	require.Equal(t, "Secret child", copied.ShortHelp, "the copy keeps the node's summary, never the entry's")
	require.Equal(t, "Secret command.", copied.Description, "the copy keeps the node's explanation, never the entry's")
	require.Empty(t, NewTreeCompleter(overlay).Complete("secret "))
	_, found := NewTreeCompleter(overlay).Explain("secret child")
	require.False(t, found)
	require.True(t, HiddenAtPath(overlay, []string{"secret", "child"}))
	require.True(t, HiddenAtPath(base, []string{"secret", "not-in-schema"}))
	require.False(t, HiddenAtPath(base, []string{"public", "dynamic"}))
	require.Equal(t, "Secret command.", base.Children["secret"].Children["child"].Description, "overlay must leave the schema unchanged")
	require.Equal(t, "Secret child", base.Children["secret"].Children["child"].ShortHelp, "overlay must leave the schema unchanged")

	schemaless := &Node{Children: map[string]*Node{
		"public": {Name: "public", Description: "Public command."},
		"secret": {Name: "secret", Hidden: true, Children: make(map[string]*Node)},
	}}
	MergeCommandPaths(schemaless, entries)
	require.True(t, FindNode(schemaless, []string{"secret", "child"}).Hidden)
	require.Empty(t, SubcommandNames(schemaless.Children["secret"]))
	require.Equal(t, []string{"public"}, SubcommandNames(schemaless))
}

// TestMergeYANGNodesRetainsHiddenMetadata exercises the projection used by
// standalone verb completion for existing RPC nodes and schema-only nodes.
func TestMergeYANGNodesRetainsHiddenMetadata(t *testing.T) {
	schema := &Node{Children: map[string]*Node{
		"existing": {Name: "existing", Hidden: true},
		"added":    {Name: "added", Hidden: true},
		"public":   {Name: "public"},
	}}
	tree := BuildTree([]RPCInfo{{CLICommand: "existing"}}, false)
	MergeYANGNodes(tree, schema)
	require.True(t, tree.Children["existing"].Hidden)
	require.True(t, tree.Children["added"].Hidden)
	require.Equal(t, []string{"public"}, SubcommandNames(tree))
	for _, suggestion := range NewTreeCompleter(tree).Complete("") {
		require.Equal(t, "public", suggestion.Text)
	}
}
