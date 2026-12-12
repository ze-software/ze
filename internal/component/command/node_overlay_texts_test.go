// Design: docs/architecture/api/commands.md -- Plugin Command Completion: the node is the one source of a command's help.

package command

import "testing"

// TestOverlayCommandPathsCopiesTheNodeTexts: the copy OverlayCommandPaths
// answers carries the base node's own two texts, whatever texts the entry
// carries, and the base is unchanged.
//
// VALIDATES: spec cli-command-rationalization-families AC-102, the overlay
// fills no help.
// PREVENTS: a text from a second source (the registry, a plugin's Stage 1
// entry) appearing on a node whose own field is empty.
func TestOverlayCommandPathsCopiesTheNodeTexts(t *testing.T) {
	base := &Node{Children: map[string]*Node{
		"show": {Name: "show", Children: map[string]*Node{
			"widget": {Name: "widget", WireMethod: "ze-widget:show", ShortHelp: "Show the widget."},
		}},
	}}
	got := OverlayCommandPaths(base, []CommandEntry{
		{Name: "show widget", ShortHelp: "entry summary", Description: "entry explanation"},
	})

	copied := FindNode(got, []string{"show", "widget"})
	if copied == nil {
		t.Fatal("the copy holds no node for show widget")
	}
	if copied == base.Children["show"].Children["widget"] {
		t.Error("the node on the entry's path was shared, not copied")
	}
	if copied.ShortHelp != "Show the widget." {
		t.Errorf("copy summary = %q, want the node's own", copied.ShortHelp)
	}
	if copied.Description != "" {
		t.Errorf("copy explanation = %q, want the node's own, which is empty", copied.Description)
	}
	original := base.Children["show"].Children["widget"]
	if original.ShortHelp != "Show the widget." || original.Description != "" {
		t.Errorf("base node changed to %q / %q", original.ShortHelp, original.Description)
	}
}
