package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/configvalue"
)

// storageKeys answers the storage keys of list name, in entry order.
func storageKeys(tree *Tree, name string) []string {
	var keys []string
	for _, entry := range tree.GetListOrdered(name) {
		keys = append(keys, entry.Key)
	}
	return keys
}

// hopWeight answers the weight of the hop stored under storageKey.
func hopWeight(t *testing.T, next *Tree, storageKey string) string {
	t.Helper()
	hop := next.GetList("hop")[storageKey]
	require.NotNil(t, hop, "hop %q", storageKey)
	weight, _ := hop.Get("weight")
	return weight
}

// threeHopConfig holds an active hop and two inactive hops, all written x:
// stored as x, x#1 and x#2.
const threeHopConfig = "route r1 {\n\tnext {\n" +
	"\t\thop x {\n\t\t\tweight 1\n\t\t}\n" +
	"\t\tinactive: hop x {\n\t\t\tweight 2\n\t\t}\n" +
	"\t\tinactive: hop x {\n\t\t\tweight 3\n\t\t}\n" +
	"\t}\n}\n"

// TestRestoreListEntryPutsARepeatBackUnderItsStorageKey checks the restore the
// editor's `discard <path>` runs for one list entry.
//
// VALIDATES: a repeat restored from the committed tree goes back under its
// own storage key, written under its written key, at its committed place,
// whatever the order of the discards.
// PREVENTS: a repeat restored under the first free key of its written key,
// where it takes the storage key of an entry still deleted, so the next
// discard replaces it (the weight-9 hop lost) or it lands under another
// repeat's key.
func TestRestoreListEntryPutsARepeatBackUnderItsStorageKey(t *testing.T) {
	schema := edgeFoldSchema()

	t.Run("the repeat first, then the entry written first", func(t *testing.T) {
		committed, err := NewParser(schema).Parse(
			"route r1 {\n\tnext {\n\t\tinactive: hop x {\n\t\t}\n\t\thop x {\n\t\t\tweight 9\n\t\t}\n\t}\n}\n")
		require.NoError(t, err)
		original := hopsOf(t, committed)
		require.Equal(t, []string{"x", "x#1"}, storageKeys(original, "hop"))

		working := committed.Clone()
		next := hopsOf(t, working)
		next.RemoveListEntry("hop", "x")
		next.RemoveListEntry("hop", "x#1")

		next.RestoreListEntry("hop", "x#1", original)
		next.RestoreListEntry("hop", "x", original)

		assert.Equal(t, []string{"x", "x#1"}, storageKeys(next, "hop"))
		assert.Equal(t, []string{"x", "x"}, writtenKeys(next, "hop"))
		assert.True(t, next.GetList("hop")["x"].IsInactive(), "the inactive hop is back")
		assert.Equal(t, "9", hopWeight(t, next, "x#1"), "the weight-9 hop is back")
	})

	t.Run("the last of three repeats", func(t *testing.T) {
		committed, err := NewParser(schema).Parse(threeHopConfig)
		require.NoError(t, err)
		original := hopsOf(t, committed)
		require.Equal(t, []string{"x", "x#1", "x#2"}, storageKeys(original, "hop"))

		working := committed.Clone()
		next := hopsOf(t, working)
		next.RemoveListEntry("hop", "x#1")
		next.RemoveListEntry("hop", "x#2")

		next.RestoreListEntry("hop", "x#2", original)

		assert.Equal(t, []string{"x", "x#2"}, storageKeys(next, "hop"))
		assert.Equal(t, []string{"x", "x"}, writtenKeys(next, "hop"))
		assert.Equal(t, "3", hopWeight(t, next, "x#2"))
	})

	t.Run("an entry the committed tree lacks is removed", func(t *testing.T) {
		committed, err := NewParser(schema).Parse(threeHopConfig)
		require.NoError(t, err)
		working := committed.Clone()
		next := hopsOf(t, working)
		next.AddListEntry("hop", "y", NewTree())

		next.RestoreListEntry("hop", "y", hopsOf(t, committed))
		next.RestoreListEntry("hop", "x#1", nil)

		assert.Equal(t, []string{"x", "x#2"}, storageKeys(next, "hop"))
	})
}

// TestPromoteListRepeatsRunsUntilNoneIsLeft checks the re-keying PruneInactive
// runs after it removed the inactive entries.
//
// VALIDATES: a repeat placed before the repeat whose promotion frees its
// written key is promoted too: no entry is left under a generated key while
// its written key is free.
// PREVENTS: one pass leaving the repeat of a written `x#1` under `x#1#1` once
// the repeat of `x` moved from `x#1` to `x`.
func TestPromoteListRepeatsRunsUntilNoneIsLeft(t *testing.T) {
	root := NewTree()
	route := NewTree()
	root.AddListEntry("route", "r1", route)
	next := NewTree()
	route.SetContainer("next", next)

	first := NewTree()
	first.SetInactive(true)
	next.AddListEntry("hop", "x", first)
	next.AddListEntry("hop", "x#1", NewTree())
	literal := NewTree()
	literal.Set("weight", "7")
	next.AddListEntry("hop", "x#1", literal)
	next.RemoveListEntry("hop", "x#1")
	repeat := NewTree()
	repeat.Set("weight", "9")
	next.AddListEntry("hop", "x", repeat)
	require.Equal(t, []string{"x", "x#1#1", "x#1"}, storageKeys(next, "hop"))
	require.Equal(t, []string{"x", "x#1", "x"}, writtenKeys(next, "hop"))

	PruneInactive(root, edgeFoldSchema())

	assert.Equal(t, []string{"x#1", "x"}, storageKeys(next, "hop"), "both survivors take their written key")
	assert.Equal(t, []string{"x#1", "x"}, writtenKeys(next, "hop"))
	assert.Equal(t, "7", hopWeight(t, next, "x#1"))
	assert.Equal(t, "9", hopWeight(t, next, "x"))
}

// TestPruneActiveWithSeveralSurvivors checks the inactive projection of three
// root routes written x: an active one, then two inactive repeats, stored as
// x, x#1 and x#2. The repeats sit in a list at the schema root because
// PruneActive walks only the root's children and removes an active entry
// whole, so repeats nested inside an active entry would go with it.
//
// VALIDATES: once the active route is removed, the first inactive survivor
// takes the written key and the second keeps its generated key, both written
// x, in the order written, each with its own distance.
// PREVENTS: a survivor re-keyed over another, or a survivor lost.
func TestPruneActiveWithSeveralSurvivors(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("route x {\n\tdistance 1\n}\n" +
		"inactive: route x {\n\tdistance 2\n}\n" +
		"inactive: route x {\n\tdistance 3\n}\n")
	require.NoError(t, err)
	require.Equal(t, []string{"x", "x#1", "x#2"}, storageKeys(tree, "route"))

	PruneActive(tree, schema)
	assert.Equal(t, []string{"x", "x#2"}, storageKeys(tree, "route"))
	assert.Equal(t, []string{"x", "x"}, writtenKeys(tree, "route"))
	assert.Equal(t, "2", routeDistance(t, tree, "x"))
	assert.Equal(t, "3", routeDistance(t, tree, "x#2"))
}

// routeDistance answers the distance of the root route stored under
// storageKey.
func routeDistance(t *testing.T, tree *Tree, storageKey string) string {
	t.Helper()
	route := tree.GetList("route")[storageKey]
	require.NotNil(t, route, "route %q", storageKey)
	distance, _ := route.Get("distance")
	return distance
}

// TestWrittenKeyRecordSurvivesCloneMergeRenameAndCopy checks every tree
// operation that moves an entry or its list.
//
// VALIDATES: Clone copies the record and owns it; a repeated container block
// merges a repeat with its record; a written `x#1` merged beside the repeat
// stored as `x#1` is a third entry; a rename or copy writes the entry under
// its destination key and leaves the source's record alone.
// PREVENTS: a clone sharing the record, a merge where the written `x#1`
// replaces the repeat of `x`, or a renamed repeat still printed as `x`.
func TestWrittenKeyRecordSurvivesCloneMergeRenameAndCopy(t *testing.T) {
	schema := edgeFoldSchema()

	t.Run("clone", func(t *testing.T) {
		tree, err := NewParser(schema).Parse(repeatedHopConfig)
		require.NoError(t, err)
		clone := tree.Clone()
		cloned := hopsOf(t, clone)
		assert.Equal(t, []string{"192.0.2.1", "192.0.2.1"}, writtenKeys(cloned, "hop"))

		cloned.RemoveListEntry("hop", "192.0.2.1#1")
		cloned.AddListEntry("hop", "other", NewTree())
		assert.Equal(t, []string{"192.0.2.1", "192.0.2.1"}, writtenKeys(hopsOf(t, tree), "hop"),
			"the original keeps its record")
	})

	t.Run("merge of a block holding repeats", func(t *testing.T) {
		tree, err := NewParser(schema).Parse("route r1 {\n\tnext {\n\t\thop y {\n\t\t}\n\t}\n" +
			"\tnext {\n\t\tinactive: hop x {\n\t\t}\n\t\thop x {\n\t\t\tweight 9\n\t\t}\n\t}\n}\n")
		require.NoError(t, err)
		next := hopsOf(t, tree)
		assert.Equal(t, []string{"y", "x", "x#1"}, storageKeys(next, "hop"))
		assert.Equal(t, []string{"y", "x", "x"}, writtenKeys(next, "hop"))
	})

	t.Run("merge of a written key spelled as a generated one", func(t *testing.T) {
		tree, err := NewParser(schema).Parse("route r1 {\n\tnext {\n\t\tinactive: hop x {\n\t\t}\n\t\thop x {\n\t\t\tweight 9\n\t\t}\n\t}\n" +
			"\tnext {\n\t\thop \"x#1\" {\n\t\t\tweight 7\n\t\t}\n\t}\n}\n")
		require.NoError(t, err)
		next := hopsOf(t, tree)
		assert.Equal(t, []string{"x", "x", "x#1"}, writtenKeys(next, "hop"))
		assert.Equal(t, "9", hopWeight(t, next, "x#1"), "the repeat of x stays")
		assert.Equal(t, "7", hopWeight(t, next, "x#1#1"), "the written x#1 is a third hop")
	})

	t.Run("rename and copy", func(t *testing.T) {
		tree, err := NewParser(schema).Parse(threeHopConfig)
		require.NoError(t, err)
		next := hopsOf(t, tree)

		require.NoError(t, next.RenameListEntry("hop", "x#1", "z"))
		require.NoError(t, next.CopyListEntry("hop", "x#2", "w"))
		assert.Equal(t, []string{"x", "z", "x#2", "w"}, storageKeys(next, "hop"))
		assert.Equal(t, []string{"x", "z", "x", "w"}, writtenKeys(next, "hop"))
	})
}

// TestRenameOntoARepeatNamesItsWrittenKey checks the refusal of a rename or
// copy onto the storage key of a repeat.
//
// VALIDATES: the refusal says the destination addresses a repeated entry and
// names the key that entry was written under.
// PREVENTS: "x#1 already exists" alone, when nothing in the file is written
// x#1.
func TestRenameOntoARepeatNamesItsWrittenKey(t *testing.T) {
	for name, run := range map[string]func(*Tree) error{
		"rename": func(tree *Tree) error { return tree.RenameListEntry("hop", "y", "x#1") },
		"copy":   func(tree *Tree) error { return tree.CopyListEntry("hop", "y", "x#1") },
	} {
		tree := NewTree()
		tree.AddListEntry("hop", "x", NewTree())
		tree.AddListEntry("hop", "x", NewTree())
		tree.AddListEntry("hop", "y", NewTree())

		err := run(tree)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "x#1 already exists in hop", name)
		assert.Contains(t, err.Error(), "repeated hop written x", name)
		assert.Equal(t, []string{"x", "x#1", "y"}, storageKeys(tree, "hop"), name)
	}
}

// TestPluginMapRoundTripsThroughJSON checks the map an external plugin
// receives, after JSON transport.
//
// VALIDATES: a tree rebuilt from ToPluginMap after a JSON encode and decode
// answers the key each repeat was written under, in the order written.
// PREVENTS: the record lost or misread in its decoded shape ([]any of string).
func TestPluginMapRoundTripsThroughJSON(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("notes {\n\ttext a\n}\nnotes {\n\ttext b\n}\nnotes {\n\ttext c\n}\n")
	require.NoError(t, err)

	encoded, err := json.Marshal(tree.ToPluginMap())
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))

	rebuilt, err := TreeFromPluginMap(decoded)
	require.NoError(t, err)
	assert.Equal(t, []string{KeyDefault, KeyDefault, KeyDefault}, writtenKeys(rebuilt, "notes"))
	var texts []string
	for _, entry := range rebuilt.GetListOrdered("notes") {
		text, _ := entry.Value.Get("text")
		texts = append(texts, text)
	}
	assert.Equal(t, []string{"a", "b", "c"}, texts)
}

// TestTreeFromPluginMapRefusesAMalformedListKey checks the record's shape.
//
// VALIDATES: a !list-key that is not an array of one string is refused, in a
// list entry and at the root, while a list entry keyed !list-key (a map) is
// config.
// PREVENTS: a malformed record rebuilt as a leaf or leaf-list named !list-key,
// a key nobody wrote, where configvalue.EntryKey refuses the same map.
func TestTreeFromPluginMapRefusesAMalformedListKey(t *testing.T) {
	for name, record := range map[string]any{
		"a string":         "x",
		"two keys":         []any{"a", "b"},
		"a non-string key": []any{float64(1)},
	} {
		inEntry := map[string]any{"notes": map[string]any{
			"default":   map[string]any{"text": "a"},
			"default#1": map[string]any{"text": "b", configvalue.ListKeyField: record},
		}}
		_, err := TreeFromPluginMap(inEntry)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), configvalue.ListKeyField, name)
		assert.Contains(t, err.Error(), "MUST be an array holding that one key", name)

		_, err = TreeFromPluginMap(map[string]any{configvalue.ListKeyField: record})
		require.Error(t, err, name+" at the root")
	}

	keyed := map[string]any{"peer": map[string]any{configvalue.ListKeyField: map[string]any{"text": "a"}}}
	rebuilt, err := TreeFromPluginMap(keyed)
	require.NoError(t, err)
	assert.Contains(t, rebuilt.GetList("peer"), configvalue.ListKeyField)
}

// TestListEntryDestinationOfACompositeRepeat checks the destination of a
// rename or copy of a repeat in a list keyed by two leaves.
//
// VALIDATES: the key leaves carried over are those of the key the repeat was
// written under; a destination naming the same interface is accepted; one
// naming another interface is refused with a delete line that reaches the
// repeat and a set line that holds no generated suffix.
// PREVENTS: `#1` carried into the interface key leaf (`alpha interface
// beta#1` renamed to `gamma interface beta#1`), and `to gamma interface beta`
// refused as a change of interface.
func TestListEntryDestinationOfACompositeRepeat(t *testing.T) {
	schema := compositeKeySchema()
	tree, err := NewParser(schema).Parse("routing {\n\tinactive: session alpha {\n\t\tinterface beta\n\t}\n" +
		"\tsession alpha {\n\t\tinterface beta\n\t\tdescription active\n\t}\n}\n")
	require.NoError(t, err)
	routing := tree.GetContainer("routing")
	require.NotNil(t, routing)
	const repeat = "alpha interface beta#1"
	require.Equal(t, []string{"alpha interface beta", repeat}, storageKeys(routing, "session"))
	written := routing.ListEntryKey("session", repeat)
	require.Equal(t, "alpha interface beta", written)

	container, ok := schema.Get("routing").(*ContainerNode)
	require.True(t, ok)
	node, ok := container.Get("session").(*ListNode)
	require.True(t, ok)

	for _, dst := range [][]string{{"gamma"}, {"gamma", "interface", "beta"}} {
		key, err := ListEntryDestination("rename", []string{"routing"}, "session", node, repeat, written, dst)
		require.NoError(t, err, "%v", dst)
		assert.Equal(t, "gamma interface beta", key, "%v", dst)
	}

	_, err = ListEntryDestination("copy", []string{"routing"}, "session", node, repeat, written,
		[]string{"gamma", "interface", "delta"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "delete routing session alpha interface \"beta#1\"")
	assert.Contains(t, err.Error(), "set routing session gamma interface delta")
}

// TestDeactivatedEntryAfterAnActiveOneUnderOneKey checks the parser's
// duplicate-key rule for a deactivated entry written after an active one.
//
// VALIDATES: an active `hop x` followed by `inactive: hop x` parses into two
// entries, the second deactivated, as the reverse order does, and the file
// form of the tree parses back to the same entries; two active entries under
// one key are still refused, also inside a deactivated block, whose prefix
// marks the block and not the entries in it.
// PREVENTS: the duplicate check reading the entry's deactivation before the
// `inactive:` prefix is applied (after the body), which refused this config
// with "duplicate list key for hop: x" although syntax.md admits a second
// entry when either is deactivated.
func TestDeactivatedEntryAfterAnActiveOneUnderOneKey(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(threeHopConfig)
	require.NoError(t, err)
	next := hopsOf(t, tree)
	assert.Equal(t, []string{"x", "x#1", "x#2"}, storageKeys(next, "hop"))
	hops := next.GetListOrdered("hop")
	require.Len(t, hops, 3)
	assert.False(t, hops[0].Value.IsInactive())
	assert.True(t, hops[1].Value.IsInactive())
	assert.True(t, hops[2].Value.IsInactive())

	again, err := NewParser(schema).Parse(Serialize(tree, schema))
	require.NoError(t, err, "the file form parses back")
	assert.Equal(t, []string{"x", "x", "x"}, writtenKeys(hopsOf(t, again), "hop"))

	_, err = NewParser(schema).Parse("route r1 {\n\tnext {\n\t\thop x {\n\t\t}\n\t\thop x {\n\t\t}\n\t}\n}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate list key for hop: x")

	_, err = NewParser(schema).Parse("route r1 {\n\tinactive: next {\n\t\thop x {\n\t\t}\n\t\thop x {\n\t\t}\n\t}\n}\n")
	require.Error(t, err, "the prefix on the block does not admit two active hops in it")
	assert.Contains(t, err.Error(), "duplicate list key for hop: x")
}
