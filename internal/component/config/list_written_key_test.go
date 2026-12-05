package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/configvalue"
)

// repeatedHopConfig holds an inactive hop and an active one written under the
// same key, in that order.
const repeatedHopConfig = "route r1 {\n\tnext {\n\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n"

// hopsOf answers the hop list of route r1 and the tree that holds it.
func hopsOf(t *testing.T, tree *Tree) *Tree {
	t.Helper()
	route := tree.GetList("route")["r1"]
	require.NotNil(t, route, "route r1")
	next := route.GetContainer("next")
	require.NotNil(t, next, "route r1 next")
	return next
}

// writtenKeys answers the keys of list name as the operator wrote them, in
// entry order.
func writtenKeys(tree *Tree, name string) []string {
	var keys []string
	for _, entry := range tree.GetListOrdered(name) {
		keys = append(keys, tree.ListEntryKey(name, entry.Key))
	}
	return keys
}

// TestListRepeatIsWrittenUnderItsKey checks the entry written second under a
// key another entry holds.
//
// VALIDATES: an inactive hop and an active hop written under one key print
// under that key in the file form, the screen form, the annotated view and
// the blame view, and the tree answers that key for both, in the order
// written. The file form keeps the active hop's block; the screen form prints
// it as its key line. The set form addresses each entry by its storage key:
// the generated key 192.0.2.1#1 appears only on an address that a record line
// above it declares as written under 192.0.2.1, and the text reads back to
// the same storage keys, written keys and activations.
// PREVENTS: the storage key the tree generated for the second entry
// (192.0.2.1#1) reaching a printed line, where it reads back as another key.
func TestListRepeatIsWrittenUnderItsKey(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(repeatedHopConfig)
	require.NoError(t, err)

	next := hopsOf(t, tree)
	require.Equal(t, []string{"192.0.2.1", "192.0.2.1"}, writtenKeys(next, "hop"))
	hops := next.GetListOrdered("hop")
	require.Len(t, hops, 2)
	assert.True(t, hops[0].Value.IsInactive(), "the inactive hop was written first")
	assert.False(t, hops[1].Value.IsInactive(), "the active hop was written second")

	printed := map[string]string{
		"file":      Serialize(tree, schema),
		"screen":    FormScreen.Serialize(tree, schema),
		"annotated": FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{}),
		"blame":     SerializeBlame(tree, NewMetaTree(), schema),
	}
	for form, text := range printed {
		assert.NotContains(t, text, "#1", "%s form writes a generated key:\n%s", form, text)
		assert.Contains(t, text, "hop 192.0.2.1", "%s form:\n%s", form, text)
	}
	assert.Contains(t, printed["file"], "\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n")
	assert.Contains(t, printed["screen"], "\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.1\n")

	set := SerializeSet(tree, schema)
	assert.Contains(t, set, "hop 192.0.2.1", "set form:\n%s", set)
	assert.Contains(t, set, "set route r1 next hop \"192.0.2.1#1\" "+configvalue.ListKeyField+" 192.0.2.1\n",
		"the record line of the repeat:\n%s", set)
	assert.Equal(t, 1, strings.Count(set, " "+configvalue.ListKeyField+" "), "one repeat, one record line:\n%s", set)
	assertGeneratedKeysDeclared(t, set)

	replayed, err := NewSetParser(schema).Parse(set)
	require.NoError(t, err, "the set form does not parse:\n%s", set)
	replayedNext := hopsOf(t, replayed)
	assert.Equal(t, storageKeys(next, "hop"), storageKeys(replayedNext, "hop"), "set form:\n%s", set)
	assert.Equal(t, writtenKeys(next, "hop"), writtenKeys(replayedNext, "hop"), "set form:\n%s", set)
	replayedHops := replayedNext.GetListOrdered("hop")
	require.Len(t, replayedHops, 2, "set form:\n%s", set)
	assert.True(t, replayedHops[0].Value.IsInactive(), "the hop written first stays inactive, set form:\n%s", set)
	assert.False(t, replayedHops[1].Value.IsInactive(), "the hop written second stays active, set form:\n%s", set)
	assert.Equal(t, printed["file"], Serialize(replayed, schema), "the set form read back to another tree:\n%s", set)
}

// assertGeneratedKeysDeclared asserts every `#1` in the set text sits on an
// address a record line declared on an earlier line, or on the record line's
// own address: the address before ` !list-key `, never the written key after
// it. A line holding `#1` past the end of every declared address names a
// generated key nothing records, which reads back as another key.
func assertGeneratedKeysDeclared(t *testing.T, set string) {
	t.Helper()
	marker := " " + configvalue.ListKeyField + " "
	var declared []string // addresses record lines declared, verb dropped
	for line := range strings.Lines(set) {
		line = strings.TrimSuffix(line, "\n")
		_, path, _ := strings.Cut(line, " ")
		if address, written, found := strings.Cut(path, marker); found {
			assert.NotContains(t, written, "#1", "a record line declares a generated key as written: %q", line)
			declared = append(declared, address)
			continue
		}
		if !strings.Contains(path, "#1") {
			continue
		}
		onDeclared := false
		for _, address := range declared {
			if path != address && !strings.HasPrefix(path, address+" ") {
				continue
			}
			if strings.Contains(path[len(address):], "#1") {
				continue
			}
			onDeclared = true
		}
		assert.True(t, onDeclared, "a generated key on no address a record line above declares: %q\n%s", line, set)
	}
}

// TestListRepeatRoundTripsThroughTheFileForm checks parse, print, parse.
//
// VALIDATES: the printed file form of an inactive and an active hop under one
// key parses back to two entries written under that key, the inactive one
// first, and prints the same bytes again.
// PREVENTS: a print that reads back as a hop under another key, or as one hop.
func TestListRepeatRoundTripsThroughTheFileForm(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(repeatedHopConfig)
	require.NoError(t, err)
	output := Serialize(tree, schema)

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	next := hopsOf(t, again)
	require.Equal(t, []string{"192.0.2.1", "192.0.2.1"}, writtenKeys(next, "hop"), "printed:\n%s", output)
	hops := next.GetListOrdered("hop")
	assert.True(t, hops[0].Value.IsInactive())
	assert.False(t, hops[1].Value.IsInactive())
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
	assert.Equal(t, output, Serialize(again, schema))
}

// TestListKeyEndingInHashDigitsIsKeyData checks a key the operator wrote with
// a `#1` ending beside the key without it.
//
// VALIDATES: `x` and `x#1` are two keys: the grouped file form and the set
// form each write both, each form reads back to both, and the tree answers
// each key as written.
// PREVENTS: a printer taking the `#1` ending for the mark of a repeat and
// writing `x` twice, which the parser refuses or merges.
func TestListKeyEndingInHashDigitsIsKeyData(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("pool {\n\tmember x {\n\t\tsize 1\n\t}\n\tmember \"x#1\" {\n\t\tsize 2\n\t}\n}\n")
	require.NoError(t, err)
	pool := tree.GetContainer("pool")
	require.NotNil(t, pool)
	require.Equal(t, []string{"x", "x#1"}, writtenKeys(pool, "member"))

	output := Serialize(tree, schema)
	assert.Contains(t, output, "\"x#1\" 2\n", "the file form:\n%s", output)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	assert.Equal(t, []string{"x", "x#1"}, writtenKeys(again.GetContainer("pool"), "member"), "printed:\n%s", output)
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)

	set := SerializeSet(tree, schema)
	assert.Contains(t, set, "set pool member \"x#1\" size 2\n", "the set form:\n%s", set)
	replayed, err := NewSetParser(schema).Parse(set)
	require.NoError(t, err, "the set form does not parse:\n%s", set)
	assert.Equal(t, []string{"x", "x#1"}, writtenKeys(replayed.GetContainer("pool"), "member"), "set form:\n%s", set)
}

// TestGeneratedKeyNeverTakesAWrittenKey checks a repeat beside a key that ends
// in `#1`.
//
// VALIDATES: an inactive hop `x`, a hop `x#1` and an active hop `x` are three
// entries; the tree answers `x`, `x#1`, `x` in that order, the file form
// writes them so, and reads back to the same three.
// PREVENTS: the repeat of `x` stored over, or printed as, the written `x#1`.
func TestGeneratedKeyNeverTakesAWrittenKey(t *testing.T) {
	schema := edgeFoldSchema()
	input := "route r1 {\n\tnext {\n\t\tinactive: hop x {\n\t\t}\n\t\thop \"x#1\" {\n\t\t\tweight 7\n\t\t}\n\t\thop x {\n\t\t\tweight 9\n\t\t}\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	want := []string{"x", "x#1", "x"}
	require.Equal(t, want, writtenKeys(hopsOf(t, tree), "hop"))

	output := Serialize(tree, schema)
	assert.Contains(t, output, "hop \"x#1\" {\n\t\t\tweight 7\n", "printed:\n%s", output)
	assert.Contains(t, output, "hop x {\n\t\t\tweight 9\n", "printed:\n%s", output)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	assert.Equal(t, want, writtenKeys(hopsOf(t, again), "hop"), "printed:\n%s", output)
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
}

// TestKeylessRepeatsKeepTheirOrder checks a keyless list written three times,
// the shape of repeated `update { }` blocks and of ADD-PATH routes.
//
// VALIDATES: three keyless entries print as three keyless blocks in the order
// written, in the file form, the annotated view and the blame view, and the
// file form reads back to the same three in the same order.
// PREVENTS: the second and third printed with the key the tree stores them
// under (`notes "default#1" {`, or `notes default {`).
func TestKeylessRepeatsKeepTheirOrder(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("notes {\n\ttext a\n}\nnotes {\n\ttext b\n}\nnotes {\n\ttext c\n}\n")
	require.NoError(t, err)
	require.Equal(t, []string{KeyDefault, KeyDefault, KeyDefault}, writtenKeys(tree, "notes"))

	output := Serialize(tree, schema)
	for form, text := range map[string]string{
		"file":      output,
		"annotated": FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{}),
		"blame":     SerializeBlame(tree, NewMetaTree(), schema),
	} {
		assert.NotContains(t, text, KeyDefault, "%s form writes a key for a keyless entry:\n%s", form, text)
	}

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	var texts []string
	for _, entry := range again.GetListOrdered("notes") {
		text, _ := entry.Value.Get("text")
		texts = append(texts, text)
	}
	assert.Equal(t, []string{"a", "b", "c"}, texts, "printed:\n%s", output)
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
}

// TestPruneInactiveLeavesTheActiveRepeatUnderItsKey checks what a reader of the
// active configuration receives.
//
// VALIDATES: once the inactive hop is pruned, the active hop written under the
// same key is the list's one entry, under that key, in the tree and in the
// map a plugin receives.
// PREVENTS: a plugin receiving the hop under the storage key the tree
// generated for it, which is no address.
func TestPruneInactiveLeavesTheActiveRepeatUnderItsKey(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(repeatedHopConfig)
	require.NoError(t, err)

	active := tree.Clone()
	PruneInactive(active, schema)
	next := hopsOf(t, active)
	hops := next.GetList("hop")
	require.Len(t, hops, 1)
	require.Contains(t, hops, "192.0.2.1")
	assert.False(t, hops["192.0.2.1"].IsInactive())

	route, ok := active.ToPluginMap()["route"].(map[string]any)
	require.True(t, ok)
	r1, ok := route["r1"].(map[string]any)
	require.True(t, ok)
	lowered, ok := r1["next"].(map[string]any)
	require.True(t, ok)
	hopMap, ok := lowered["hop"].(map[string]any)
	require.True(t, ok)
	assert.Len(t, hopMap, 1)
	assert.Contains(t, hopMap, "192.0.2.1")
}

// TestLoweredMapKeepsWrittenKeys checks the map the daemon rebuilds its tree
// from.
//
// VALIDATES: a tree rebuilt from ToRunningMap, from the active projection of
// it, or from ToPluginMap answers the key each repeat was written under, in
// the order written; ToMap, whose keys are schema names, carries no record.
// PREVENTS: a reload, a verifier or a view reading a repeat under its storage
// key (an `nlri` family read as `ipv4/unicast#1`).
func TestLoweredMapKeepsWrittenKeys(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("notes {\n\ttext a\n}\nnotes {\n\ttext b\n}\n")
	require.NoError(t, err)

	running := tree.ToRunningMap()
	for name, lowered := range map[string]map[string]any{
		"running": running,
		"active":  ActiveConfigMap(running),
		"plugin":  tree.ToPluginMap(),
	} {
		rebuilt, err := TreeFromPluginMap(lowered)
		require.NoError(t, err, name)
		assert.Equal(t, []string{KeyDefault, KeyDefault}, writtenKeys(rebuilt, "notes"), name)
	}

	notes, ok := tree.ToMap()["notes"].(map[string]any)
	require.True(t, ok)
	require.Len(t, notes, 2)
	for key, entry := range notes {
		entryMap, ok := entry.(map[string]any)
		require.True(t, ok, key)
		assert.NotContains(t, entryMap, configvalue.ListKeyField, key)
	}
}
