package command

import "testing"

// TestOverlayCommandPathsLeavesBaseUntouched checks the per-request overlay
// WithArgCompletion reads: the answer copies the node an entry names, the
// copy carries the node's own help and wire method and none of the entry's
// texts, an empty help field of the node stays empty, and the base keeps
// exactly its own nodes and help.
//
// VALIDATES: OverlayCommandPaths writes no help on the copy it answers: the
// node is the one declaration of a command's help (spec
// cli-command-rationalization-families AC-102).
// PREVENTS: a registry entry's text replacing or filling the help a node
// declares, and two requests racing on one map of the shared tree.
func TestOverlayCommandPathsLeavesBaseUntouched(t *testing.T) {
	base := &Node{Children: map[string]*Node{
		"show": {Name: "show", Children: map[string]*Node{
			"version": {Name: "version", ShortHelp: "builtin help", WireMethod: "ze-system:version"},
			"zz": {Name: "zz", Children: map[string]*Node{"plugin": {
				Name: "plugin", WireMethod: "ze-zz:plugin",
				ShortHelp: "node help", Description: "node explanation",
			}}},
		}},
	}}

	got := OverlayCommandPaths(base, []CommandEntry{
		{Name: "show zz plugin", ShortHelp: "entry help", Description: "entry explanation"},
		{Name: "show version", ShortHelp: "entry must not win", Description: "entry explanation"},
	})

	leaf := got.Children["show"].Children["zz"].Children["plugin"]
	if leaf == base.Children["show"].Children["zz"].Children["plugin"] {
		t.Error("the overlay answered the base tree's show zz plugin, want a copy")
	}
	if leaf.ShortHelp != "node help" || leaf.Description != "node explanation" || leaf.WireMethod != "ze-zz:plugin" {
		t.Errorf("show zz plugin = %q / %q %q, want the node's two texts and wire method, never the entry's",
			leaf.ShortHelp, leaf.Description, leaf.WireMethod)
	}
	version := got.Children["show"].Children["version"]
	if version.ShortHelp != "builtin help" || version.WireMethod != "ze-system:version" {
		t.Errorf("show version = %q %q, want the node's help and wire method kept", version.ShortHelp, version.WireMethod)
	}
	if version.Description != "" {
		t.Errorf("show version description = %q, want the node's empty field left empty, not filled from the entry", version.Description)
	}

	if h := base.Children["show"].Children["zz"].Children["plugin"].ShortHelp; h != "node help" {
		t.Errorf("the overlay changed the base tree's show zz plugin summary to %q", h)
	}
	if d := base.Children["show"].Children["version"].Description; d != "" {
		t.Errorf("the overlay wrote %q into the base tree's show version", d)
	}
	if len(base.Children["show"].Children) != 2 {
		t.Errorf("base show has %d children, want its 2", len(base.Children["show"].Children))
	}
}

// TestOverlayCommandPathsAddsNoNode checks that an entry whose path the base
// does not hold adds nothing: not the path, not an intermediate node.
//
// VALIDATES: every registered command is the path of a ze:command node
// (refuseNodelessCommands at Stage 1), so the overlay copies nodes and never
// creates one.
// PREVENTS: a path a surface removed from its base (WithoutCommandPaths, a
// streaming-only command on a one-shot surface) coming back as a node with no
// wire method when its registry entry is overlaid, and a nil base answering a
// tree of the entries alone.
func TestOverlayCommandPathsAddsNoNode(t *testing.T) {
	base := &Node{Children: map[string]*Node{
		"monitor": {Name: "monitor", Children: map[string]*Node{
			"stream": {Name: "stream", WireMethod: "ze-test:stream"},
		}},
	}}
	removed := WithoutCommandPaths(base, []string{"monitor stream"})
	if FindNode(removed, []string{"monitor", "stream"}) != nil {
		t.Fatal("WithoutCommandPaths kept monitor stream")
	}

	got := OverlayCommandPaths(removed, []CommandEntry{
		{Name: "monitor stream", ShortHelp: "a streaming-only command"},
		{Name: "show absent command", ShortHelp: "no node holds this"},
	})
	if FindNode(got, []string{"monitor", "stream"}) != nil {
		t.Error("the overlay added back monitor stream, which the surface removed")
	}
	if _, added := got.Children["show"]; added {
		t.Error("the overlay created show for an entry the base holds no node for")
	}

	if alone := OverlayCommandPaths(nil, []CommandEntry{{Name: "a b"}}); len(alone.Children) != 0 {
		t.Errorf("a nil base answered %d nodes, want none", len(alone.Children))
	}
}
