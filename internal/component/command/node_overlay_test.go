package command

import "testing"

// TestOverlayCommandPathsLeavesBaseUntouched checks the per-request overlay
// every daemon command tree reads: the answer copies the node an entry names
// and fills only the help fields that node leaves empty, the node's own help
// and wire method are kept, and the base keeps exactly its own nodes and help.
//
// VALIDATES: OverlayCommandPaths fills a ze:command node's missing help from
// the registry entry on a copy, without writing to the shared tree.
// PREVENTS: a plugin's Stage 1 text overwriting the help its node declares,
// and two requests racing on one map of the shared tree.
func TestOverlayCommandPathsLeavesBaseUntouched(t *testing.T) {
	base := &Node{Children: map[string]*Node{
		"show": {Name: "show", Children: map[string]*Node{
			"version": {Name: "version", ShortHelp: "builtin help", WireMethod: "ze-system:version"},
			"zz":      {Name: "zz", Children: map[string]*Node{"plugin": {Name: "plugin", WireMethod: "ze-zz:plugin"}}},
		}},
	}}

	got := OverlayCommandPaths(base, []CommandEntry{
		{Name: "show zz plugin", ShortHelp: "plugin help", Description: "plugin explanation"},
		{Name: "show version", ShortHelp: "plugin must not win", Description: "plugin explanation"},
	})

	leaf := got.Children["show"].Children["zz"].Children["plugin"]
	if leaf.ShortHelp != "plugin help" || leaf.Description != "plugin explanation" {
		t.Errorf("show zz plugin help = %q / %q, want the entry's two texts filling the node's empty fields", leaf.ShortHelp, leaf.Description)
	}
	version := got.Children["show"].Children["version"]
	if version.ShortHelp != "builtin help" || version.WireMethod != "ze-system:version" {
		t.Errorf("show version = %q %q, want the node's help and wire method kept", version.ShortHelp, version.WireMethod)
	}
	if version.Description != "plugin explanation" {
		t.Errorf("show version description = %q, want the entry's explanation filling the empty field", version.Description)
	}

	if h := base.Children["show"].Children["zz"].Children["plugin"].ShortHelp; h != "" {
		t.Errorf("the overlay wrote %q into the base tree's show zz plugin", h)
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
