// Design: docs/architecture/config/syntax.md -- a list entry's key is printed as the operator wrote it.
// Related: serialize.go -- listKeyImplicit decides which key a printer omits.

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKeyedListEntryNamedDefaultKeepsKey prints a keyed list entry whose key
// the operator wrote as `default`, the spelling the parser also stores an
// anonymous entry under, beside the same entry keyed `k1`.
//
// VALIDATES: every printer (file, screen, annotated, blame, set) prints the
// `default` entry exactly as it prints the `k1` entry, key included, and the
// file form reads back to the same text.
// PREVENTS: `public-keys default { type ssh-ed25519 }` printing as
// `public-keys { type ssh-ed25519 }`, which hides the key's name.
func TestKeyedListEntryNamedDefaultKeepsKey(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	const src = "system {\n\tauthentication {\n\t\tuser alice {\n\t\t\tpublic-keys KEY {\n\t\t\t\ttype ssh-ed25519\n\t\t\t}\n\t\t}\n\t}\n}\n"
	printers := map[string]func(*Tree) string{
		"file":   func(tree *Tree) string { return FormFile.Serialize(tree, schema) },
		"screen": func(tree *Tree) string { return FormScreen.Serialize(tree, schema) },
		"annotated": func(tree *Tree) string {
			return FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{})
		},
		"blame": func(tree *Tree) string { return SerializeBlame(tree, NewMetaTree(), schema) },
		"set":   func(tree *Tree) string { return SerializeSet(tree, schema) },
	}
	parse := func(key string) *Tree {
		tree, err := NewParser(schema).Parse(strings.ReplaceAll(src, "KEY", key))
		require.NoError(t, err)
		return tree
	}
	named, dflt := parse("k1"), parse("default")
	for form, print := range printers {
		want := strings.ReplaceAll(print(named), "k1", "default")
		assert.Equal(t, want, print(dflt), "%s form", form)
	}

	file := printers["file"](dflt)
	back, err := NewParser(schema).Parse(file)
	require.NoError(t, err)
	assert.Equal(t, file, printers["file"](back))
}
