package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sequenceSchema is a schema with one keyed list and one flex block, each
// declared a sequence (ze:ordered) or not:
//
//	flow { route <name> { label <text>; } }
//	l2vpn { vpls [<name>] { endpoint <n>; } }
func sequenceSchema(ordered bool) *Schema {
	route := List(TypeString, Field("label", Leaf(TypeString)))
	route.KeyName = "name"
	route.KeyLeaf = &LeafNode{Type: TypeString}
	route.Ordered = ordered

	vpls := Flex(Field("endpoint", Leaf(TypeUint32)))
	vpls.Ordered = ordered

	schema := NewSchema()
	schema.Define("flow", Container(Field("route", route)))
	schema.Define("l2vpn", Container(Field("vpls", vpls)))
	return schema
}

// sequenceEntries answers the entries of list name under the container root,
// each as its written key and the value of its leaf.
func sequenceEntries(t *testing.T, tree *Tree, root, name, leaf string) [][2]string {
	t.Helper()
	container := tree.GetContainer(root)
	require.NotNil(t, container, "container %s", root)
	var entries [][2]string
	for _, entry := range container.GetListOrdered(name) {
		value, _ := entry.Value.Get(leaf)
		entries = append(entries, [2]string{container.ListEntryKey(name, entry.Key), value})
	}
	return entries
}

const repeatedRouteBlocks = `
flow {
    route r1 {
        label first
    }
    route r1 {
        label second
    }
}
`

// TestParserOrderedListKeepsRepeatedKey parses two entries written under one
// key in a list the schema declares a sequence.
//
// VALIDATES: a list with ze:ordered keeps both entries, in the order written,
// the second under a generated storage key whose written key is the first's.
// PREVENTS: "duplicate list key" for a list whose schema says a repeat is
// another entry (two ExaBGP flow routes under one name).
func TestParserOrderedListKeepsRepeatedKey(t *testing.T) {
	tree, err := NewParser(sequenceSchema(true)).Parse(repeatedRouteBlocks)
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{"r1", "first"}, {"r1", "second"}},
		sequenceEntries(t, tree, "flow", "route", "label"))
	var storageKeys []string
	for _, entry := range tree.GetContainer("flow").GetListOrdered("route") {
		storageKeys = append(storageKeys, entry.Key)
	}
	assert.Equal(t, []string{"r1", "r1#1"}, storageKeys, "the repeat is stored under a generated key")
}

// TestParserUnorderedListRefusesRepeatedKey parses the same text against the
// same list without ze:ordered.
//
// VALIDATES: the schema's declaration is what admits the repeat.
// PREVENTS: every keyed list admitting two active entries under one key.
func TestParserUnorderedListRefusesRepeatedKey(t *testing.T) {
	_, err := NewParser(sequenceSchema(false)).Parse(repeatedRouteBlocks)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate list key for route: r1")
}

const namelessFlexBlocks = `
l2vpn {
    vpls {
        endpoint 5
    }
    vpls {
        endpoint 6
    }
}
`

// TestParserOrderedFlexKeepsNamelessBlocks parses two nameless blocks of a
// flex node the schema declares a sequence.
//
// VALIDATES: each nameless block is an entry of its own, stored like a named
// block, under the anonymous key.
// PREVENTS: the second block merging into the first, whose leaves it would
// overwrite (two ExaBGP `vpls { }` blocks read as one route).
func TestParserOrderedFlexKeepsNamelessBlocks(t *testing.T) {
	tree, err := NewParser(sequenceSchema(true)).Parse(namelessFlexBlocks)
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{KeyDefault, "5"}, {KeyDefault, "6"}},
		sequenceEntries(t, tree, "l2vpn", "vpls", "endpoint"))
	assert.Nil(t, tree.GetContainer("l2vpn").GetContainer("vpls"),
		"a sequence stores no merged container")
}

// TestParserOrderedFlexKeepsOneNamelessBlock parses a single nameless block of
// a flex node the schema declares a sequence.
//
// VALIDATES: one block is one entry, so a reader of the entries sees it.
// PREVENTS: a lone nameless block stored where the reader of entries does not
// look.
func TestParserOrderedFlexKeepsOneNamelessBlock(t *testing.T) {
	tree, err := NewParser(sequenceSchema(true)).Parse("l2vpn {\n    vpls {\n        endpoint 5\n    }\n}\n")
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{KeyDefault, "5"}},
		sequenceEntries(t, tree, "l2vpn", "vpls", "endpoint"))
}

// TestParserUnorderedFlexMergesNamelessBlocks parses the same text against the
// same flex node without ze:ordered.
//
// VALIDATES: a flex node that is not a sequence keeps merging its nameless
// blocks into one container, the later statement winning.
// PREVENTS: the sequence storage reaching a flex node that never declared it
// (`graceful-restart { }` written twice is one setting).
func TestParserUnorderedFlexMergesNamelessBlocks(t *testing.T) {
	tree, err := NewParser(sequenceSchema(false)).Parse(namelessFlexBlocks)
	require.NoError(t, err)

	l2vpn := tree.GetContainer("l2vpn")
	require.NotNil(t, l2vpn)
	merged := l2vpn.GetContainer("vpls")
	require.NotNil(t, merged, "the blocks merge into one container")
	endpoint, _ := merged.Get("endpoint")
	assert.Equal(t, "6", endpoint)
	assert.Empty(t, l2vpn.GetListOrdered("vpls"))
}

const repeatedContainerBlocks = `
flow {
    route r1 {
        label first
    }
}
flow {
    route r1 {
        label second
    }
}
l2vpn {
    vpls {
        endpoint 5
    }
}
l2vpn {
    vpls {
        endpoint 6
    }
}
`

// TestMergeKeepsSequenceEntriesOfRepeatedBlocks parses a container written
// twice, each block holding an entry under the key the other uses.
//
// VALIDATES: merging the second block into the first keeps both entries of a
// sequence, list and flex alike.
// PREVENTS: the second block's entry replacing the first's, which loses a
// route when the entries of a sequence are spread over two blocks.
func TestMergeKeepsSequenceEntriesOfRepeatedBlocks(t *testing.T) {
	tree, err := NewParser(sequenceSchema(true)).Parse(repeatedContainerBlocks)
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{"r1", "first"}, {"r1", "second"}},
		sequenceEntries(t, tree, "flow", "route", "label"))
	assert.Equal(t, [][2]string{{KeyDefault, "5"}, {KeyDefault, "6"}},
		sequenceEntries(t, tree, "l2vpn", "vpls", "endpoint"))
}

// TestMergeReplacesEntryOfUnorderedList parses a container written twice,
// each block holding an entry under one key of a list that is not a sequence.
//
// VALIDATES: the second block's entry replaces the first's, as before.
// PREVENTS: a merge keeping two entries under one key in a list that admits
// one.
func TestMergeReplacesEntryOfUnorderedList(t *testing.T) {
	text := "flow {\n    route r1 {\n        label first\n    }\n}\n" +
		"flow {\n    route r1 {\n        label second\n    }\n}\n"
	tree, err := NewParser(sequenceSchema(false)).Parse(text)
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{"r1", "second"}},
		sequenceEntries(t, tree, "flow", "route", "label"))
}

const repeatedRouteSetLines = "set flow route r1 label first\n" +
	"set flow route \"r1#1\" !list-key r1\n" +
	"set flow route \"r1#1\" label second\n"

// TestSetFormAdmitsRepeatOfOrderedList reads a record line that declares a
// second active entry under one key of a list the schema declares a sequence.
//
// VALIDATES: the set parser admits the repeat the hierarchical parser admits.
// PREVENTS: a tree the file form holds that its own set form refuses.
func TestSetFormAdmitsRepeatOfOrderedList(t *testing.T) {
	tree, err := NewSetParser(sequenceSchema(true)).Parse(repeatedRouteSetLines)
	require.NoError(t, err)

	assert.Equal(t, [][2]string{{"r1", "first"}, {"r1", "second"}},
		sequenceEntries(t, tree, "flow", "route", "label"))
}

// TestSetFormRefusesRepeatOfUnorderedList reads the same lines against the
// same list without ze:ordered.
//
// VALIDATES: the set parser refuses the repeat the hierarchical parser refuses.
// PREVENTS: the set form admitting what the file form cannot hold.
func TestSetFormRefusesRepeatOfUnorderedList(t *testing.T) {
	_, err := NewSetParser(sequenceSchema(false)).Parse(repeatedRouteSetLines)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate list key for route: r1 is written twice and both entries are active")
}

// TestMergeKeepsValuesOfBothBlocksEnumerable parses a freeform block written
// twice, each block holding a statement the other lacks.
//
// VALIDATES: Values lists the statements of both blocks, in the order written.
// PREVENTS: the second block's statements copied into the merged block where
// Get finds them and Values, the one way to enumerate a freeform block, does
// not: a reader of the block then drops them with no word.
func TestMergeKeepsValuesOfBothBlocksEnumerable(t *testing.T) {
	schema := NewSchema()
	schema.Define("family", Freeform())

	tree, err := NewParser(schema).Parse("family {\n    ipv4 unicast\n}\nfamily {\n    ipv6 unicast\n}\n")
	require.NoError(t, err)

	family := tree.GetContainer("family")
	require.NotNil(t, family)
	assert.Equal(t, []string{"ipv4 unicast", "ipv6 unicast"}, family.Values())
}
