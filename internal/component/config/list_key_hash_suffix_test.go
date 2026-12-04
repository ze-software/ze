package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hashSuffixMetaPrefix is the metadata a set-meta line carries in these
// tests: a user, a source and a session start time.
const hashSuffixMetaPrefix = "#thomas @ssh %2026-12-04T12:00:00Z "

// literalSuffixFile holds, in every list shape listOrderSchema has, an
// ordinary key `edge` beside a key the operator wrote as `edge#3`: a named
// block list (peer), a grouped positional list (server), a Flex list (vpls)
// and an InlineList (route). It is also the canonical file form of itself.
const literalSuffixFile = `peer edge {
	description plain
}
peer "edge#3" {
	description literal
}
server {
	edge 1
	"edge#3" 3
}
vpls edge {
	rd plain
}
vpls "edge#3" {
	rd literal
}
route edge next-hop plain
route "edge#3" next-hop literal
`

// compositeSuffixFile holds two entries of a list keyed by peer and
// interface, the second with a final key value written as `beta#3`. It is the
// canonical file form of itself.
const compositeSuffixFile = "routing {\n\tsession alpha {\n\t\tinterface beta\n\t\tdescription plain\n\t}\n" +
	"\tsession alpha {\n\t\tinterface \"beta#3\"\n\t\tdescription literal\n\t}\n}\n"

// compositeKeySchema has the shape of a BFD single-hop session: a list keyed
// by a peer and an interface, with one leaf outside the key, so the set form
// writes a line under the address besides the address line itself.
func compositeKeySchema() *Schema {
	session := List(TypeString,
		Field("peer", Leaf(TypeString)),
		Field("interface", Leaf(TypeString)),
		Field("description", Leaf(TypeString)))
	session.KeyName = "peer interface"
	schema := NewSchema()
	schema.Define("routing", Container(Field("session", session)))
	return schema
}

// withMetaPrefix answers set text with hashSuffixMetaPrefix in front of every
// line, the form the committed file and the editor's session journal hold.
func withMetaPrefix(setText string) string {
	var lines strings.Builder
	for line := range strings.SplitSeq(strings.TrimSuffix(setText, "\n"), "\n") {
		lines.WriteString(hashSuffixMetaPrefix)
		lines.WriteString(line)
		lines.WriteByte('\n')
	}
	return lines.String()
}

// sessionKeys answers the session keys of the routing container of tree as
// the operator wrote them, in entry order.
func sessionKeys(t *testing.T, tree *Tree) []string {
	t.Helper()
	routing := tree.GetContainer("routing")
	require.NotNil(t, routing, "routing")
	return writtenKeys(routing, "session")
}

// TestLiteralHashSuffixKeyPrintsInEveryFileWriter checks the file form of a
// key the operator wrote as `edge#3`, beside the key `edge`.
//
// VALIDATES: the named block writer, the grouped positional writer, the Flex
// block writer and the InlineList line writer each print `"edge#3"` as written
// and `edge` exactly as an ordinary key prints; the text reads back to the
// same tree, with both keys in each list, and prints the same bytes again.
// PREVENTS: a writer taking the `#3` ending for the mark of a repeat and
// printing `edge` twice, which the parser refuses as a duplicate or reads as
// one entry.
func TestLiteralHashSuffixKeyPrintsInEveryFileWriter(t *testing.T) {
	schema := listOrderSchema()
	tree, err := NewParser(schema).Parse(literalSuffixFile)
	require.NoError(t, err)

	output := Serialize(tree, schema)
	require.Equal(t, literalSuffixFile, output)

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	for _, list := range []string{"peer", "server", "vpls", "route"} {
		assert.Equal(t, []string{"edge", "edge#3"}, writtenKeys(again, list), "%s, printed:\n%s", list, output)
	}
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
	assert.Equal(t, output, Serialize(again, schema))
}

// TestLiteralHashSuffixKeyFoldsAsWritten checks the writers that print a list
// entry without its block: the key-only line, that line folded onto its
// container's line, and a grouped list's one row on its container's line.
//
// VALIDATES: each fold prints `"edge#3"` as written, the key-only line prints
// `edge` beside it as an ordinary key prints, and each print reads back to the
// same tree (formatEdgeFold).
// PREVENTS: a folded line writing `edge` for the entry written `edge#3`.
func TestLiteralHashSuffixKeyFoldsAsWritten(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{
			name:  "a key-only hop folds onto next",
			input: "route r1 {\n\tdistance 250\n\tnext {\n\t\thop \"edge#3\" {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 250\n\tnext hop \"edge#3\"\n}\n",
		},
		{
			name:  "two key-only hops print one line each",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop edge {\n\t\t}\n\t\thop \"edge#3\" {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop edge\n\t\thop \"edge#3\"\n\t}\n}\n",
		},
		{
			name:  "a grouped list's one row folds onto pool",
			input: "pool {\n\tmember \"edge#3\" {\n\t\tsize 3\n\t}\n}\n",
			want:  "pool member \"edge#3\" 3\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, formatEdgeFold(t, tc.input))
		})
	}
}

// TestLiteralHashSuffixKeySurvivesSetForm checks the set form of a key the
// operator wrote as `edge#3`, beside the key `edge`, in every list shape.
//
// VALIDATES: the set form addresses each entry written `edge#3` as
// `"edge#3"`; both set parsers read it back to a tree that prints the file
// form and the set form unchanged.
// PREVENTS: a set line addressing `edge` for the entry written `edge#3`,
// which replays onto the entry `edge` and loses one of the two.
func TestLiteralHashSuffixKeySurvivesSetForm(t *testing.T) {
	schema := listOrderSchema()
	tree, err := NewParser(schema).Parse(literalSuffixFile)
	require.NoError(t, err)

	setText := SerializeSet(tree, schema)
	for _, line := range []string{
		"set peer \"edge#3\" description literal\n",
		"set peer edge description plain\n",
		"set server \"edge#3\" port 3\n",
		"set vpls \"edge#3\" ",
		"set route \"edge#3\" ",
	} {
		assert.Contains(t, setText, line, "the set form:\n%s", setText)
	}

	for _, parser := range setFormParsers {
		t.Run(parser.name, func(t *testing.T) {
			reread := parser.parse(t, schema, setText)
			for _, list := range []string{"peer", "server", "vpls", "route"} {
				assert.Equal(t, []string{"edge", "edge#3"}, writtenKeys(reread, list), "%s, set form:\n%s", list, setText)
			}
			assert.Equal(t, literalSuffixFile, Serialize(reread, schema), "file form after the set round trip")
			assert.Equal(t, setText, SerializeSet(reread, schema), "set form after the set round trip")
		})
	}
}

// TestLiteralHashSuffixKeySurvivesSetMetaForm checks the set-meta form, the
// committed file and the editor's session journal, of a key the operator
// wrote as `edge#3`.
//
// VALIDATES: a leaf under the entry written `edge#3` prints with its
// metadata under the address `"edge#3"`; the text reads back to a tree that
// prints the file form unchanged, with the metadata on that entry, and prints
// the same set-meta bytes again.
// PREVENTS: the metadata or the leaf of `edge#3` replayed onto the entry
// `edge`.
func TestLiteralHashSuffixKeySurvivesSetMetaForm(t *testing.T) {
	schema := listOrderSchema()
	parsed, err := NewParser(schema).Parse(literalSuffixFile)
	require.NoError(t, err)
	tree, meta, err := NewSetParser(schema).ParseWithMeta(withMetaPrefix(SerializeSet(parsed, schema)))
	require.NoError(t, err)

	output := SerializeSetWithMeta(tree, meta, schema)
	assert.Contains(t, output, hashSuffixMetaPrefix+"set peer \"edge#3\" description literal\n", "the set-meta form:\n%s", output)
	assert.Contains(t, output, hashSuffixMetaPrefix+"set peer edge description plain\n", "the set-meta form:\n%s", output)

	again, againMeta, err := NewSetParser(schema).ParseWithMeta(output)
	require.NoError(t, err, "the set-meta form does not parse:\n%s", output)
	for _, list := range []string{"peer", "server", "vpls", "route"} {
		assert.Equal(t, []string{"edge", "edge#3"}, writtenKeys(again, list), "%s, set-meta form:\n%s", list, output)
	}
	assert.Equal(t, literalSuffixFile, Serialize(again, schema), "file form after the set-meta round trip")
	assert.Equal(t, output, SerializeSetWithMeta(again, againMeta, schema), "set-meta form after the round trip")

	peerMeta := againMeta.GetContainer("peer")
	require.NotNil(t, peerMeta, "peer metadata")
	entryMeta := peerMeta.GetListEntry("edge#3")
	require.NotNil(t, entryMeta, "metadata of peer edge#3")
	entry, ok := entryMeta.GetEntry("description")
	require.True(t, ok, "metadata of peer edge#3 description")
	assert.Equal(t, "thomas", entry.User)
}

// TestCompositeKeyFinalHashSuffixRoundTrips checks a list keyed by two leaves
// whose final key value the operator wrote as `beta#3`, beside the entry whose
// final value is `beta`, through the file form, the set form and the
// set-meta form.
//
// VALIDATES: the file form prints both entries, `"beta#3"` as written and
// `beta` as an ordinary value prints; the set form and the set-meta form each
// address the entry as `alpha interface "beta#3"`; each form reads back to the
// same tree, both entries under their written keys in the order written, and
// the set-meta form keeps the metadata on the `beta#3` entry and prints the
// same bytes again.
// PREVENTS: a writer cutting `#3` from the last key value, so that the set
// line addresses `alpha interface beta` and the two entries replay as one.
func TestCompositeKeyFinalHashSuffixRoundTrips(t *testing.T) {
	schema := compositeKeySchema()
	tree, err := NewParser(schema).Parse(compositeSuffixFile)
	require.NoError(t, err)
	want := []string{"alpha interface beta", "alpha interface beta#3"}
	require.Equal(t, want, sessionKeys(t, tree))

	output := Serialize(tree, schema)
	require.Equal(t, compositeSuffixFile, output)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	assert.Equal(t, want, sessionKeys(t, again), "printed:\n%s", output)
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)

	setText := SerializeSet(tree, schema)
	for _, line := range []string{
		"set routing session alpha interface \"beta#3\"\n",
		"set routing session alpha interface \"beta#3\" description literal\n",
		"set routing session alpha interface beta description plain\n",
	} {
		assert.Contains(t, setText, line, "the set form:\n%s", setText)
	}
	for _, parser := range setFormParsers {
		t.Run(parser.name, func(t *testing.T) {
			reread := parser.parse(t, schema, setText)
			assert.Equal(t, want, sessionKeys(t, reread), "set form:\n%s", setText)
			assert.True(t, TreeEqual(tree, reread), "the set form parsed to another tree:\n%s", setText)
			assert.Equal(t, compositeSuffixFile, Serialize(reread, schema), "file form after the set round trip")
		})
	}

	journaled, meta, err := NewSetParser(schema).ParseWithMeta(withMetaPrefix(setText))
	require.NoError(t, err)
	metaText := SerializeSetWithMeta(journaled, meta, schema)
	assert.Contains(t, metaText, hashSuffixMetaPrefix+"set routing session alpha interface \"beta#3\" description literal\n",
		"the set-meta form:\n%s", metaText)
	replayed, replayedMeta, err := NewSetParser(schema).ParseWithMeta(metaText)
	require.NoError(t, err, "the set-meta form does not parse:\n%s", metaText)
	assert.Equal(t, want, sessionKeys(t, replayed), "set-meta form:\n%s", metaText)
	assert.True(t, TreeEqual(tree, replayed), "the set-meta form parsed to another tree:\n%s", metaText)
	assert.Equal(t, metaText, SerializeSetWithMeta(replayed, replayedMeta, schema), "set-meta form after the round trip")

	routingMeta := replayedMeta.GetContainer("routing")
	require.NotNil(t, routingMeta, "routing metadata")
	sessionMeta := routingMeta.GetContainer("session")
	require.NotNil(t, sessionMeta, "session metadata")
	entryMeta := sessionMeta.GetListEntry("alpha interface beta#3")
	require.NotNil(t, entryMeta, "metadata of session alpha interface beta#3")
	entry, ok := entryMeta.GetEntry("description")
	require.True(t, ok, "metadata of session alpha interface beta#3 description")
	assert.Equal(t, "thomas", entry.User)
}

// TestCompositeKeyRepeatBesideFinalHashSuffix checks a repeat of a
// two-leaf key beside an entry whose final key value the operator wrote as
// the generated key of that repeat would end.
//
// VALIDATES: an inactive and an active session `alpha` on interface `beta`,
// and a session `alpha` on interface `beta#1`, are three entries written
// `alpha interface beta` twice and `alpha interface beta#1` once, in that
// order; the file form prints each as written and reads back to the same
// three.
// PREVENTS: the repeat's generated storage key `alpha interface beta#1`
// taking the written `beta#1` entry, or printing as it.
func TestCompositeKeyRepeatBesideFinalHashSuffix(t *testing.T) {
	schema := compositeKeySchema()
	input := "routing {\n\tinactive: session alpha {\n\t\tinterface beta\n\t}\n" +
		"\tsession alpha {\n\t\tinterface beta\n\t\tdescription active\n\t}\n" +
		"\tsession alpha {\n\t\tinterface \"beta#1\"\n\t\tdescription literal\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	want := []string{"alpha interface beta", "alpha interface beta", "alpha interface beta#1"}
	require.Equal(t, want, sessionKeys(t, tree))

	output := Serialize(tree, schema)
	require.Equal(t, input, output)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	assert.Equal(t, want, sessionKeys(t, again), "printed:\n%s", output)
	assert.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
}
