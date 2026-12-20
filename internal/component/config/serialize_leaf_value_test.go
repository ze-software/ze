// Design: docs/architecture/config/syntax.md — a leaf value prints as its type reads it
// Related: serialize.go — LeafNode.valueText, the one place a stored value becomes config text

package config

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStringLeafKeepsTrue checks that only a boolean leaf prints its stored
// true or false as enable or disable.
//
// VALIDATES: a string leaf holding "true" or "false" (a healthcheck probe's
// shell command) prints that word in the file form and the set form, while a
// boolean leaf holding true prints enable, and both forms read back to the
// tree they were printed from.
// PREVENTS: `command "true";` formatted as `command enable;`, which changes
// the command the probe runs.
func TestStringLeafKeepsTrue(t *testing.T) {
	schema := NewSchema()
	schema.Define("command", Leaf(TypeString))
	schema.Define("fallback", Leaf(TypeString))
	schema.Define("active", Leaf(TypeBool))

	tree := NewTree()
	tree.Set("command", "true")
	tree.Set("fallback", "false")
	tree.Set("active", "true")

	file := Serialize(tree, schema)
	assert.Contains(t, file, "command true\n")
	assert.Contains(t, file, "fallback false\n")
	assert.Contains(t, file, "active enable\n")
	assert.NotContains(t, file, "command enable")
	assert.NotContains(t, file, "fallback disable")

	set := SerializeSet(tree, schema)
	assert.Contains(t, set, "set command true\n")
	assert.Contains(t, set, "set fallback false\n")
	assert.Contains(t, set, "set active enable\n")

	reparsed, err := NewParser(schema).Parse(file)
	require.NoError(t, err)
	assert.True(t, reflect.DeepEqual(tree.ToMap(), reparsed.ToMap()), "file form lowers to another map:\n%s", file)

	replayed, err := NewSetParser(schema).Parse(set)
	require.NoError(t, err)
	assert.True(t, reflect.DeepEqual(tree.ToMap(), replayed.ToMap()), "set form lowers to another map:\n%s", set)
}
