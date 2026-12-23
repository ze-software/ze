package config

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- the lockout guard lowers for the registered
// checks only the blocks they read, and changes none of them in the tree.
// PREVENTS: a remote commit that copies and lowers a whole large config twice for a check of
// two small blocks.
// MUTATION: build read with tree.Clone() in activeBlocks.
func TestActiveBlocksReadsOnlyTheGivenRoots(t *testing.T) {
	block := func(leaf string) *Tree {
		tree := NewTree()
		tree.Set(leaf, "1")
		return tree
	}
	tree := NewTree()
	tree.SetContainer("network", block("table"))
	tree.SetContainer("bgp", block("router-id"))

	lowered := activeBlocks(tree, nil, []string{"network", "interface"})
	assert.Equal(t, map[string]any{"network": map[string]any{"table": "1"}}, lowered)

	names := tree.ContainerNames()
	assert.True(t, slices.Equal(names, []string{"bgp", "network"}), "tree now holds %v", names)
}
