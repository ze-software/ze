package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// edgeFoldSchema has the shape of a static route: a route list whose entry
// holds a leaf and a non-presence next container, next holding two lists whose
// entries take two leaves each. A pool container holds a list the printer
// groups into one multi-entry block (a key name and one leaf child).
func edgeFoldSchema() *Schema {
	bfd := Container(Field("profile", Leaf(TypeString)))
	bfd.Presence = true
	hop := List(TypeString,
		Field("weight", Leaf(TypeUint16)),
		Field("bfd", bfd))
	via := List(TypeString,
		Field("weight", Leaf(TypeUint16)))
	// A ze:ephemeral token sits before hop in schema order, so a writer that
	// walks the children in order meets it first.
	token := Leaf(TypeString)
	token.Ephemeral = true
	next := Container(Field("token", token), Field("hop", hop), Field("interface", via))
	secret := Leaf(TypeString)
	secret.Ephemeral = true
	route := List(TypeString, Field("distance", Leaf(TypeUint32)), Field("next", next), Field("secret", secret))

	// auth has the shape of telemetry's basic-auth: a username and a
	// write-only plaintext-password, the ephemeral leaf first.
	plaintext := Leaf(TypeString)
	plaintext.Ephemeral = true
	auth := Container(Field("plaintext-password", plaintext), Field("username", Leaf(TypeString)))

	flagged := Container(Field("level", Leaf(TypeString)))
	flagged.Presence = true

	session := List(TypeString, Field("peer", Leaf(TypeString)), Field("interface", Leaf(TypeString)))
	session.KeyName = "peer interface"

	// A keyless list with a display key allows repeated entries
	// (allowsDuplicateParsedListEntries), stored as default, default#1, ...
	notes := List(TypeString, Field("text", Leaf(TypeString)))
	notes.DisplayKey = "text"

	member := List(TypeString, Field("size", Leaf(TypeUint32)))
	member.KeyName = "name"
	pool := Container(Field("member", member))

	bind := Container(Field("target", List(TypeString, Field("run", Leaf(TypeString)))))
	bind.Flatten = true

	tracked := Container(Field("probe", List(TypeString, Field("run", Leaf(TypeString)))))
	tracked.Presence = true

	schema := NewSchema()
	schema.Define("route", route)
	schema.Define("pool", pool)
	schema.Define("bind", bind)
	schema.Define("tracked", tracked)
	schema.Define("auth", auth)
	schema.Define("flagged", flagged)
	schema.Define("routing", Container(Field("session", session)))
	schema.Define("notes", notes)
	return schema
}

// formatTwice prints input, parses the print and prints it again, and checks
// the two prints are the same bytes. It does not compare trees: a
// ze:ephemeral value the input holds is never printed, so the reparsed tree
// lacks it by design.
func formatTwice(t *testing.T, input string) string {
	t.Helper()
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	output := FormScreen.Serialize(tree, schema)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	require.Equal(t, output, FormScreen.Serialize(again, schema), "a second format changed the text")
	return output
}

// formatEdgeFold parses input, prints it, and checks the round trip: the
// printed text parses back to the same tree (values, inactive markers,
// entries) and prints the same bytes again, which also holds the list order
// and every comment in place.
func formatEdgeFold(t *testing.T, input string) string {
	t.Helper()
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	output := FormScreen.Serialize(tree, schema)

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	require.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
	require.Equal(t, output, FormScreen.Serialize(again, schema), "a second format changed the text")
	return output
}

// TestSerializeEdgeFold checks which statements the screen form (FormScreen)
// prints without braces.
//
// VALIDATES: a list entry with a key and nothing beneath it prints as its
// key line alone, and a non-presence container whose one statement is such
// an entry prints on that line ("next hop 192.0.2.1"); every other shape keeps
// its block. Each golden round-trips (formatEdgeFold).
// PREVENTS: `next {\n\thop 192.0.2.1 {\n\t}\n}` for a hop with no options,
// and a fold that loses a value, a comment, an inactive marker or the order.
func TestSerializeEdgeFold(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{
			name:  "key-only hop folds into next, route keeps its block",
			input: "route r1 {\n\tdistance 250\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 250\n\tnext hop 192.0.2.1\n}\n",
		},
		{
			name:  "a route with nothing beneath it is its key line",
			input: "route r2 {\n}\n",
			want:  "route r2\n",
		},
		{
			name:  "a hop with a weight keeps its block and so does next",
			input: "route r1 {\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\tweight 5\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\tweight 5\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a hop with a bfd block keeps its block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\tbfd {\n\t\t\t\tprofile fast\n\t\t\t}\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\tbfd {\n\t\t\t\tprofile fast\n\t\t\t}\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "two hops: each folds, next keeps its block, order kept",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.2 {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.2\n\t\thop 192.0.2.1\n\t}\n}\n",
		},
		{
			name:  "a hop and an interface: two lists keep next's block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\tinterface ppp0 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface ppp0\n\t}\n}\n",
		},
		{
			name:  "a comment inside the entry keeps its block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 { # primary\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 { # primary\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a closing comment inside the entry keeps its block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\t# primary\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t\t# primary\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "the entry's own comments fold it but keep next's block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\t# primary\n\t\thop 192.0.2.1 {\n\t\t} # gateway\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\t# primary\n\t\thop 192.0.2.1 # gateway\n\t}\n}\n",
		},
		{
			name:  "the container's own comments stay on its folded line",
			input: "route r1 {\n\tdistance 5\n\t# forward\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t} # gateway\n}\n",
			want:  "route r1 {\n\tdistance 5\n\t# forward\n\tnext hop 192.0.2.1 # gateway\n}\n",
		},
		{
			name:  "an inactive entry keeps its block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "an inactive container folds with its marker",
			input: "route r1 {\n\tdistance 5\n\tinactive: next {\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tinactive: next hop 192.0.2.1\n}\n",
		},
		{
			name:  "the keyless default entry keeps its block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop {\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a key that is a child's name folds and reads back as the key",
			input: "route r1 {\n\tnext {\n\t\thop weight {\n\t\t}\n\t}\n}\nroute r3 {\n\tdistance 5\n\tnext {\n\t\thop weight {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext hop weight\n}\nroute r3 {\n\tdistance 5\n\tnext {\n\t\thop weight\n\t\thop 192.0.2.1\n\t}\n}\n",
		},
		{
			name:  "a flattened container's key-only entries fold",
			input: "bind {\n\ttarget lg {\n\t}\n\ttarget web {\n\t\trun x\n\t}\n}\n",
			want:  "bind target lg\nbind target web {\n\trun x\n}\n",
		},
		{
			name:  "a presence container keeps its block around a key-only entry",
			input: "tracked {\n\tprobe p1 {\n\t}\n}\n",
			want:  "tracked {\n\tprobe p1\n}\n",
		},
		{
			name:  "a presence container keeps its block around one leaf",
			input: "flagged {\n\tlevel 3\n}\n",
			want:  "flagged {\n\tlevel 3\n}\n",
		},
		{
			name:  "a quoted key prints quoted on its key line",
			input: "route \"r 1\" {\n}\n",
			want:  "route \"r 1\"\n",
		},
		{
			name:  "a quoted key prints quoted on the folded line",
			input: "route r1 {\n\tnext {\n\t\thop \"a b\" {\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext hop \"a b\"\n}\n",
		},
		{
			name:  "a grouped list's one entry folds onto its container's line",
			input: "pool {\n\tmember m1 {\n\t}\n}\n",
			want:  "pool member m1\n",
		},
		{
			name:  "a grouped list of two entries keeps its group and its container's block",
			input: "pool {\n\tmember m1 {\n\t}\n\tmember m2 {\n\t\tsize 4\n\t}\n}\n",
			want:  "pool {\n\tmember {\n\t\tm1\n\t\tm2 4\n\t}\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, formatEdgeFold(t, tc.input))
		})
	}
}

// TestSerializeEdgeFoldJudgesWhatPrints checks that an entry holding only a
// ze:ephemeral leaf is key-only.
//
// VALIDATES: the fold is decided by what the block would print, so the first
// print and the print after one reparse are the same text.
// PREVENTS: `user alice {\n}` for a user holding only a write-only
// plaintext-password, which reads back as an empty entry and prints
// `user alice`: the editor's validated text and its reparse then differ in
// line count, and validation hints lose their rows.
func TestSerializeEdgeFoldJudgesWhatPrints(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("route r9 {\n\tsecret s3\n}\n")
	require.NoError(t, err)
	_, held := tree.GetList("route")["r9"].Get("secret")
	require.True(t, held, "the entry must hold the ephemeral value for this test to mean anything")

	output := FormScreen.Serialize(tree, schema)
	require.Equal(t, "route r9\n", output)
	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err)
	require.Equal(t, output, FormScreen.Serialize(again, schema))
}

// TestSerializeEdgeFoldShortFormInput checks that the folded spelling an
// operator types reads as the block form does.
//
// VALIDATES: `next hop 192.0.2.1` and `hop 192.0.2.1` parse to the tree the
// block forms parse to, and print the same text.
// PREVENTS: a printed form whose parse differs from the form it replaced.
func TestSerializeEdgeFoldShortFormInput(t *testing.T) {
	schema := edgeFoldSchema()
	block := "route r1 {\n\tdistance 250\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.2 {\n\t\t}\n\t}\n}\nroute r2 {\n\tnext {\n\t\thop 192.0.2.3 {\n\t\t}\n\t}\n}\n"
	// A list entry holding a container is not at the edge, so route r2 keeps
	// its braces around the folded next line.
	short := "route r1 {\n\tdistance 250\n\tnext {\n\t\thop 192.0.2.1\n\t\thop 192.0.2.2\n\t}\n}\nroute r2 {\n\tnext hop 192.0.2.3\n}\n"

	fromBlock, err := NewParser(schema).Parse(block)
	require.NoError(t, err)
	fromShort, err := NewParser(schema).Parse(short)
	require.NoError(t, err)

	require.True(t, TreeEqual(fromBlock, fromShort), "the short form parsed to another tree")
	require.Equal(t, FormScreen.Serialize(fromBlock, schema), FormScreen.Serialize(fromShort, schema))
	require.Equal(t, short, FormScreen.Serialize(fromShort, schema))
}

// TestSerializeEdgeFoldOtherPrinters checks the annotated and blame views.
//
// VALIDATES: `show` with columns writes the folded forms FormScreen.Serialize writes,
// and the blame view writes a key-only entry as its key line.
// PREVENTS: one display folding a statement another prints as a block.
func TestSerializeEdgeFoldOtherPrinters(t *testing.T) {
	schema := edgeFoldSchema()
	input := "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.2 {\n\t\t}\n\t}\n}\nroute r2 {\n\tnext {\n\t\thop 192.0.2.3 {\n\t\t}\n\t}\n}\ntracked {\n\tprobe p1 {\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)

	plain := FormScreen.Serialize(tree, schema)
	require.Contains(t, plain, "route r2 {\n\tnext hop 192.0.2.3\n}\n")
	require.Contains(t, plain, "tracked {\n\tprobe p1\n}\n")
	assert.Equal(t, plain, FormScreen.SerializeAnnotatedTree(tree, nil, schema, ShowColumns{}))

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	var hops []string
	for line := range strings.SplitSeq(blame, "\n") {
		if strings.Contains(line, "hop 192.0.2.") {
			hops = append(hops, strings.TrimSpace(line))
		}
	}
	assert.Equal(t, []string{"hop 192.0.2.1", "hop 192.0.2.2", "hop 192.0.2.3"}, hops,
		"the blame view writes each key-only hop as its key line:\n%s", blame)
}

// TestSerializeEdgeFoldAnnotatedColumns checks `show` with a column on, the
// annotated writer's own walk (with no column it delegates to FormScreen.Serialize).
//
// VALIDATES: with the changes column on, every line is the empty gutter
// followed by the line FormScreen.Serialize prints: the folded next line, the key-only
// hops, and both presence containers (a list child, a leaf child) as blocks.
// PREVENTS: the annotated walk folding a presence container (`flagged level
// 3`, which reads back as the presence value) or opening a key-only entry.
func TestSerializeEdgeFoldAnnotatedColumns(t *testing.T) {
	schema := edgeFoldSchema()
	input := "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.2 {\n\t\t}\n\t}\n}\nroute r2 {\n\tnext {\n\t\thop 192.0.2.3 {\n\t\t}\n\t}\n}\ntracked {\n\tprobe p1 {\n\t}\n}\nflagged {\n\tlevel 3\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	plain := FormScreen.Serialize(tree, schema)
	require.Contains(t, plain, "flagged {\n\tlevel 3\n}\n")

	annotated := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
	gutter := strings.Repeat(" ", annotatedChangesWidth+annotatedColumnSpacing)
	var body strings.Builder
	for line := range strings.SplitSeq(strings.TrimSuffix(annotated, "\n"), "\n") {
		text, ok := strings.CutPrefix(line, gutter)
		require.True(t, ok, "a line lacks the empty gutter: %q", line)
		body.WriteString(text)
		body.WriteByte('\n')
	}
	assert.Equal(t, plain, body.String())
}

// TestSerializeEdgeFoldRoundTripKeys checks the fold with keys that are not
// one bare word.
//
// VALIDATES: an entry of a list keyed by two leaves keeps its block, because
// its body carries the second key leaf; a duplicate entry whose stored key
// carries the #N suffix folds, and its line reads back to the same tree as
// its block did. Both round-trip (formatEdgeFold).
// PREVENTS: a multi-key entry written as its first key alone, which drops the
// second key, and a duplicate kept in a block for a reason the block form
// does not have.
func TestSerializeEdgeFoldRoundTripKeys(t *testing.T) {
	multi := formatEdgeFold(t, "routing {\n\tsession zulu {\n\t\tinterface eth9\n\t}\n}\n")
	assert.Contains(t, multi, "session zulu {\n")
	assert.Contains(t, multi, "interface eth9\n")
	assert.NotContains(t, multi, "routing session")

	// The inactive entry is stored first, under 192.0.2.1; the active one is
	// its repeat, stored under a generated key (Tree.AddListEntry). The block
	// form writes the key as written on its opening line, and so does the line.
	duplicate := formatEdgeFold(t, "route r1 {\n\tnext {\n\t\tinactive: hop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n")
	assert.Equal(t, 3, strings.Count(duplicate, "{"),
		"route, next and the inactive hop open blocks; the active duplicate is its key line:\n%s", duplicate)
}

// TestSerializeEdgeFoldKeylessRepeatKeepsBlock checks a repeated entry of a
// keyless list.
//
// VALIDATES: the second empty entry of a keyless list, stored as default#1,
// keeps its block as the first (default) does: neither has a key to write.
// PREVENTS: the repeat taking the key-line path because its stored key is not
// KeyDefault itself, which would write the internal default#1 as a key.
func TestSerializeEdgeFoldKeylessRepeatKeepsBlock(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("notes {\n}\nnotes {\n}\n")
	require.NoError(t, err)
	require.Len(t, tree.GetList("notes"), 2, "the parser must store the repeat for this test to mean anything")
	output := FormScreen.Serialize(tree, schema)
	assert.Equal(t, 2, strings.Count(output, "{"), "each keyless entry keeps its block:\n%s", output)
}

// TestSerializeEdgeFoldIgnoresEphemeralChildren checks that a container's
// fold is judged by what it prints, as an entry's is.
//
// VALIDATES: a next holding an ephemeral token beside its one key-only hop,
// and an auth holding an ephemeral plaintext-password beside its username,
// each print their one line on the first format and on the second; a
// container holding only the ephemeral leaf keeps its block. The ephemeral
// value never appears, although it comes first in schema order.
// PREVENTS: a block on the first format and a folded line after one reparse
// (the editor's validated text and its reparse then differ in line count),
// and an inline writer that prints the first child holding data, which
// would publish a write-only password.
func TestSerializeEdgeFoldIgnoresEphemeralChildren(t *testing.T) {
	next := formatTwice(t, "route r1 {\n\tdistance 5\n\tnext {\n\t\ttoken t1\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n")
	assert.Equal(t, "route r1 {\n\tdistance 5\n\tnext hop 192.0.2.1\n}\n", next)

	auth := formatTwice(t, "auth {\n\tplaintext-password p1\n\tusername u\n}\n")
	assert.Equal(t, "auth username u\n", auth)

	only := formatTwice(t, "auth {\n\tplaintext-password p1\n}\n")
	assert.Equal(t, "auth {\n}\n", only)
}
