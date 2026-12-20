// Design: docs/architecture/config/syntax.md — regression tests for serializer, annotated, blame, and implied rendering review fixes.
// Related: serialize.go — hierarchical serializer and positional list predicates.
// Related: serialize_set.go — set-format and metadata serializer.
// Related: serialize_annotated.go — column-aware annotated serializer.
// Related: serialize_blame.go — blame view serializer.
// Related: implied_render.go — implied filter line annotation.

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestInlineContainerMirroredLeafLists checks that containers holding a single
// mirrored leaf-list or multi-leaf inline cleanly and round-trip.
//
// VALIDATES: printedChildrenLocked skips mirrored scalar copies in tree.values
// so containers whose sole printed child is MultiLeafNode, BracketLeafListNode,
// or ValueOrArrayNode inline in both FormFile and FormScreen and parse back to
// an equal tree.
// PREVENTS: double-counting mirrored leaf-lists as 2 children, which blocked
// container inlining for every leaf-list and multi-leaf container.
func TestInlineContainerMirroredLeafLists(t *testing.T) {
	schema := NewSchema()
	schema.Define("multi", Container(Field("words", multiLeaf())))
	schema.Define("bracket", Container(Field("filters", bracketLeafList(TypeString))))
	schema.Define("array", Container(Field("items", valueOrArray(TypeString))))

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "multi-leaf",
			input: "multi {\n\twords alpha bravo\n}\n",
			want:  "multi words alpha bravo\n",
		},
		{
			name:  "bracket-leaf-list",
			input: "bracket {\n\tfilters [ no-self-as reject-bogons ]\n}\n",
			want:  "bracket filters [ no-self-as reject-bogons ]\n",
		},
		{
			name:  "value-or-array single",
			input: "array {\n\titems one\n}\n",
			want:  "array items one\n",
		},
		{
			name:  "value-or-array multiple",
			input: "array {\n\titems [ one two ]\n}\n",
			want:  "array items [ one two ]\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse(tc.input)
			require.NoError(t, err)

			for _, form := range []Form{FormFile, FormScreen} {
				got := form.Serialize(tree, schema)
				assert.Equal(t, tc.want, got)

				reparsed, parseErr := NewParser(schema).Parse(got)
				require.NoError(t, parseErr, "inlined output must parse:\n%s", got)
				assert.True(t, TreeEqual(tree, reparsed), "inlined output must round-trip:\n%s", got)
			}
		})
	}
}

// TestAnnotateWrittenFilterLinesInlinedDirection checks that implied filter
// annotations attach to inlined `import filters ...` and `export filters ...`
// lines just as they do to explicit `import { filters ... }` blocks.
//
// VALIDATES: annotateWrittenFilterLines matches inlined direction filter lines
// with no braces and leaves no unplaced filters in remaining.
// PREVENTS: inlining `import { filters [ ... ] }` into `import filters [ ... ]`
// breaking inline `# implied:` annotations.
func TestAnnotateWrittenFilterLinesInlinedDirection(t *testing.T) {
	written := "bgp {\n\tpeer edge1 {\n\t\tfilter {\n\t\t\timport filters [ my-filter ]\n\t\t\texport filters [ out-filter ]\n\t\t}\n\t}\n}\n"
	filters := []ImpliedFilterMember{
		{
			TargetPath: "/bgp/peer/edge1",
			Direction:  "import",
			Position:   "head",
			Ref:        "loop-detection",
			ImpliedBy:  "built-in BGP",
		},
		{
			TargetPath: "/bgp/peer/edge1",
			Direction:  "export",
			Position:   "tail",
			Ref:        "rfc8212-ebgp",
			ImpliedBy:  "built-in BGP",
		},
	}

	annotated, remaining := annotateWrittenFilterLines(written, filters)
	assert.Contains(t, annotated, "import filters [ my-filter ] # implied: import head loop-detection")
	assert.Contains(t, annotated, "export filters [ out-filter ] # implied: export tail rfc8212-ebgp")
	assert.Empty(t, remaining)
}

// TestPositionalListGuardsKeyDefaultNilExtraAndWrittenKey checks every guard
// added to entriesArePositional and entriesArePositionalForTree.
//
// VALIDATES: KeyDefault entries of a list whose key refuses `default`, nil
// entries, entries with extra values outside the schema, and entries whose
// written key collides with a child leaf name refuse positional formatting and
// never panic. A KeyDefault entry of a list whose key accepts `default` prints
// that key like any other, and reads back to the same tree.
// PREVENTS: printing `default` as a key where the parser would refuse it,
// hiding it where it is the entry's key, dropping unknown values, misparsing
// colliding written keys, or panicking on nil entries.
func TestPositionalListGuardsKeyDefaultNilExtraAndWrittenKey(t *testing.T) {
	iface := List(TypeString, Field("weight", Leaf(TypeUint16)), Field("note", Leaf(TypeString)))
	iface.KeyName = "name"
	schema := NewSchema()
	schema.Define("interface", iface)

	t.Run("key-default keeps block form where default is not a valid key", func(t *testing.T) {
		slot := List(TypeUint16, Field("weight", Leaf(TypeUint16)), Field("note", Leaf(TypeString)))
		slot.KeyName = "id"
		numbered := NewSchema()
		numbered.Define("slot", slot)
		tree, err := NewParser(numbered).Parse("slot {\n\tweight 2\n}\n")
		require.NoError(t, err)
		assert.False(t, ListUsesMultiBlock(tree.GetList("slot"), slot))
		got := Serialize(tree, numbered)
		assert.Equal(t, "slot {\n\tweight 2\n}\n", got)
		assert.Equal(t, got, FormScreen.Serialize(tree, numbered))
	})

	t.Run("key-default prints its key where default is a valid key", func(t *testing.T) {
		tree, err := NewParser(schema).Parse("interface {\n\tweight 2\n}\n")
		require.NoError(t, err)
		got := Serialize(tree, schema)
		assert.Contains(t, got, "default 2")
		back, err := NewParser(schema).Parse(got)
		require.NoError(t, err)
		assert.Equal(t, got, Serialize(back, schema))
		weight, ok := back.GetList("interface")[KeyDefault].Get("weight")
		require.True(t, ok)
		assert.Equal(t, "2", weight)
	})

	t.Run("extra value outside schema keeps block form", func(t *testing.T) {
		tree := NewTree()
		entry := NewTree()
		entry.Set("weight", "2")
		entry.Set("extra-field", "kept")
		tree.AddListEntry("interface", "eth0", entry)

		assert.False(t, ListUsesMultiBlock(tree.GetList("interface"), iface))
		got := Serialize(tree, schema)
		assert.Contains(t, got, "interface eth0 {\n")
		assert.Contains(t, got, "extra-field kept\n")
	})

	t.Run("written key colliding with child name keeps block form", func(t *testing.T) {
		tree := NewTree()
		entry := tree.EnsureListRepeat("interface", "weight#1", "weight")
		entry.Set("weight", "7")

		got := Serialize(tree, schema)
		assert.Contains(t, got, "interface weight {\n")
		assert.Contains(t, got, "\tweight 7\n")
	})

	t.Run("nil entry is rejected without panic", func(t *testing.T) {
		entries := map[string]*Tree{"eth0": nil}
		assert.False(t, ListUsesMultiBlock(entries, iface))
		assert.False(t, ListPrintsOneRow(entries, iface))

		tree := NewTree()
		tree.lists["interface"] = entries
		assert.NotPanics(t, func() {
			_ = FormScreen.Serialize(tree, schema)
		})
	})
}

// TestPositionalRowSkipsEphemeralAndNormalizesBool checks that positional rows
// omit ze:ephemeral leaves and format boolean leaves through LeafNode.valueText.
//
// VALIDATES: trailing ephemeral leaves never appear in positional rows, leading
// ephemeral leaves prevent slot shifting, and TypeBool values print as
// enable/disable and round-trip cleanly.
// PREVENTS: leaking write-only secrets in positional rows or writing raw
// true/false inconsistent with serializeNode.
func TestPositionalRowSkipsEphemeralAndNormalizesBool(t *testing.T) {
	t.Run("trailing ephemeral omitted and bool normalized", func(t *testing.T) {
		secret := Leaf(TypeString)
		secret.Ephemeral = true
		item := List(TypeString, Field("active", Leaf(TypeBool)), Field("secret", secret))
		item.KeyName = "name"
		schema := NewSchema()
		schema.Define("item", item)

		tree := NewTree()
		entry := NewTree()
		entry.Set("active", "true")
		entry.Set("secret", "top-secret")
		tree.AddListEntry("item", "one", entry)

		gotFile := Serialize(tree, schema)
		assert.Equal(t, "item {\n\tone enable\n}\n", gotFile)
		assert.NotContains(t, gotFile, "top-secret")

		gotScreen := FormScreen.Serialize(tree, schema)
		assert.Equal(t, "item one enable\n", gotScreen)

		reparsed, err := NewParser(schema).Parse(gotScreen)
		require.NoError(t, err)
		val, ok := reparsed.GetList("item")["one"].Get("active")
		require.True(t, ok)
		assert.Equal(t, "true", val)
	})

	t.Run("leading ephemeral prevents slot shift", func(t *testing.T) {
		secret := Leaf(TypeString)
		secret.Ephemeral = true
		item := List(TypeString, Field("secret", secret), Field("active", Leaf(TypeBool)))
		item.KeyName = "name"
		schema := NewSchema()
		schema.Define("item", item)

		tree := NewTree()
		entry := NewTree()
		entry.Set("secret", "top-secret")
		entry.Set("active", "false")
		tree.AddListEntry("item", "one", entry)

		got := Serialize(tree, schema)
		assert.Equal(t, "item one {\n\tactive disable\n}\n", got)
		assert.NotContains(t, got, "top-secret")
	})
}

// TestFlexInactiveAndRepeatsAcrossPrinters checks that deactivation markers,
// empty inactive named entries, and repeated keys on FlexNode survive every
// printer and round-trip through SetParser.Parse and SetParser.ParseWithMeta.
//
// VALIDATES: FlexNode preserves inactive:/nop/inactive on scalar values,
// multi-values, containers (including beside an active scalar value), and named
// list entries; emits !list-key without bare active empty-entry set lines; and
// round-trips faithfully through SetParser.Parse and SetParser.ParseWithMeta.
// PREVENTS: silently dropping deactivation markers, corrupting inactive flex
// containers/entries into scalar flags on set replay, or failing to parse
// repeated Flex named entries.
func TestFlexInactiveAndRepeatsAcrossPrinters(t *testing.T) {
	schema := NewSchema()
	schema.Define("valflex", Flex(Field("sub", Leaf(TypeString))))
	schema.Define("mvflex", Flex(Field("sub", Leaf(TypeString))))
	schema.Define("cflex", Flex(Field("sub", Leaf(TypeString))))
	schema.Define("mixedflex", Flex(Field("sub", Leaf(TypeString))))
	schema.Define("lflex", Flex(Field("sub", Leaf(TypeString))))

	tree := NewTree()
	tree.Set("valflex", "alpha")
	tree.SetLeafInactive("valflex", true)

	tree.AppendValue("mvflex", "one")
	tree.AppendValue("mvflex", "two")
	tree.SetLeafInactive("mvflex", true)

	cSub := NewTree()
	cSub.Set("sub", "inside")
	cSub.SetInactive(true)
	tree.SetContainer("cflex", cSub)

	mixedSub := NewTree()
	mixedSub.Set("sub", "dormant")
	mixedSub.SetInactive(true)
	tree.SetContainer("mixedflex", mixedSub)
	tree.Set("mixedflex", "live")

	lInactive := NewTree()
	lInactive.Set("sub", "v1")
	lInactive.SetInactive(true)
	tree.AddListEntry("lflex", "site1", lInactive)

	lEmptyActive := NewTree()
	tree.AddListEntry("lflex", "empty", lEmptyActive)

	lEmptyInactive := NewTree()
	lEmptyInactive.SetInactive(true)
	tree.AddListEntry("lflex", "empty-off", lEmptyInactive)

	lRepeat := tree.EnsureListRepeat("lflex", "site1#1", "site1")
	lRepeat.Set("sub", "v2")

	hier := Serialize(tree, schema)
	assert.Contains(t, hier, "inactive: valflex alpha\n")
	assert.Contains(t, hier, "inactive: mvflex one\n")
	assert.Contains(t, hier, "inactive: mvflex two\n")
	assert.Contains(t, hier, "inactive: cflex {\n")
	assert.Contains(t, hier, "inactive: mixedflex {\n")
	assert.Contains(t, hier, "mixedflex live\n")
	assert.Contains(t, hier, "inactive: lflex site1 {\n")

	setText := SerializeSet(tree, schema)
	setMeta := SerializeSetWithMeta(tree, NewMetaTree(), schema)
	cols := ShowColumns{Changes: true}
	annSet := SerializeAnnotatedSet(tree, NewMetaTree(), schema, cols)

	for name, out := range map[string]string{
		"SerializeSet":          setText,
		"SerializeSetWithMeta":  setMeta,
		"SerializeAnnotatedSet": annSet,
	} {
		assert.Contains(t, out, "nop valflex alpha\n", name)
		assert.Contains(t, out, "nop mvflex one\n", name)
		assert.Contains(t, out, "nop mvflex two\n", name)
		assert.Contains(t, out, "inactive cflex\n", name)
		assert.NotContains(t, out, "nop cflex\n", name)
		assert.Contains(t, out, "inactive lflex site1\n", name)
		assert.NotContains(t, out, "nop lflex site1\n", name)
		assert.Contains(t, out, "inactive lflex empty-off\n", name)
		assert.NotContains(t, out, "set lflex empty\n", name)
		assert.Contains(t, out, `set lflex "site1#1" !list-key site1`+"\n", name)

		inactiveIdx := strings.Index(out, "inactive mixedflex\n")
		scalarIdx := strings.Index(out, "set mixedflex live\n")
		require.NotEqual(t, -1, inactiveIdx, "%s missing inactive mixedflex:\n%s", name, out)
		require.NotEqual(t, -1, scalarIdx, "%s missing set mixedflex live:\n%s", name, out)
		assert.Less(t, inactiveIdx, scalarIdx, "%s inactive flex container must precede scalar value:\n%s", name, out)
	}

	assertRoundTripped := func(t *testing.T, reparsed *Tree) {
		t.Helper()

		vVal, hasVal := reparsed.Get("valflex")
		assert.True(t, hasVal)
		assert.Equal(t, "alpha", vVal)
		assert.True(t, reparsed.IsLeafInactive("valflex"))

		mvStates := reparsed.GetMultiValuesState("mvflex")
		require.Len(t, mvStates, 2)
		assert.Equal(t, "one", mvStates[0].Value)
		assert.Equal(t, "two", mvStates[1].Value)
		assert.True(t, reparsed.IsLeafInactive("mvflex"))

		gotC := reparsed.GetContainer("cflex")
		require.NotNil(t, gotC)
		assert.True(t, gotC.IsInactive())
		cSubVal, _ := gotC.Get("sub")
		assert.Equal(t, "inside", cSubVal)
		_, cPhantom := reparsed.Get("cflex")
		assert.False(t, cPhantom)
		assert.False(t, reparsed.IsLeafInactive("cflex"))

		gotMixed := reparsed.GetContainer("mixedflex")
		require.NotNil(t, gotMixed)
		assert.True(t, gotMixed.IsInactive())
		mixedSubVal, _ := gotMixed.Get("sub")
		assert.Equal(t, "dormant", mixedSubVal)
		mixedScalar, hasMixedScalar := reparsed.Get("mixedflex")
		assert.True(t, hasMixedScalar)
		assert.Equal(t, "live", mixedScalar)
		assert.False(t, reparsed.IsLeafInactive("mixedflex"))

		_, lPhantom := reparsed.Get("lflex")
		assert.False(t, lPhantom, "active empty flex entry must not corrupt into a scalar value")
		entries := reparsed.GetList("lflex")
		require.NotNil(t, entries["site1"])
		assert.True(t, entries["site1"].IsInactive())
		s1Sub, _ := entries["site1"].Get("sub")
		assert.Equal(t, "v1", s1Sub)

		require.NotNil(t, entries["empty-off"])
		assert.True(t, entries["empty-off"].IsInactive())

		require.NotNil(t, entries["site1#1"])
		assert.False(t, entries["site1#1"].IsInactive())
		s1RepSub, _ := entries["site1#1"].Get("sub")
		assert.Equal(t, "v2", s1RepSub)
		assert.Equal(t, "site1", reparsed.ListEntryKey("lflex", "site1#1"))
	}

	reparsedSet, err := NewSetParser(schema).Parse(setText)
	require.NoError(t, err, "SerializeSet output must parse:\n%s", setText)
	assertRoundTripped(t, reparsedSet)

	reparsedMeta, _, err := NewSetParser(schema).ParseWithMeta(setMeta)
	require.NoError(t, err, "SerializeSetWithMeta output must parse:\n%s", setMeta)
	assertRoundTripped(t, reparsedMeta)

	// Repeated named Flex blocks round-trip through SerializeSet -> SetParser.Parse
	// matching parseFlexValue (which admits repeated named blocks on a FlexNode).
	dupActive := "" +
		"set lflex site1 sub v1\n" +
		`set lflex "site1#1" !list-key site1` + "\n" +
		`set lflex "site1#1" sub v2` + "\n"
	dupTree, err := NewSetParser(schema).Parse(dupActive)
	require.NoError(t, err)
	assert.Equal(t, "site1", dupTree.ListEntryKey("lflex", "site1#1"))

	orderedSchema := NewSchema()
	orderedFlex := Flex(Field("sub", Leaf(TypeString)))
	orderedFlex.Ordered = true
	orderedSchema.Define("lflex", orderedFlex)
	orderedTree, err := NewSetParser(orderedSchema).Parse(dupActive)
	require.NoError(t, err)
	assert.Equal(t, "site1", orderedTree.ListEntryKey("lflex", "site1#1"))

	annTree := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, cols)
	assert.Contains(t, annTree, "inactive: valflex alpha\n")
	assert.Contains(t, annTree, "inactive: mvflex one\n")
	assert.Contains(t, annTree, "inactive: cflex {\n")
	assert.Contains(t, annTree, "inactive: lflex site1 {\n")

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	assert.Contains(t, blame, "inactive: valflex alpha\n")
	assert.Contains(t, blame, "inactive: mvflex one\n")
	assert.Contains(t, blame, "inactive: cflex {\n")
	assert.Contains(t, blame, "inactive: lflex site1 {\n")
}

// TestInlineListInactiveEmptyAndNestedAcrossPrinters checks deactivation, empty
// entries, nested containers, and extra values on InlineListNode across all
// printers.
//
// VALIDATES: InlineListNode preserves entry-level and leaf-level deactivation
// (forcing block form when a child leaf is inactive), emits bare set lines for
// empty entries, and prints nested containers and extra values in every view.
// PREVENTS: dropping inactive markers, empty entries, nested blocks, or extra
// values on inline-list entries.
func TestInlineListInactiveEmptyAndNestedAcrossPrinters(t *testing.T) {
	schema := NewSchema()
	schema.Define("route", InlineList(TypeString,
		Field("next-hop", Leaf(TypeString)),
		Field("meta", Container(Field("tag", Leaf(TypeString)))),
	))

	tree := NewTree()

	eInactive := NewTree()
	eInactive.Set("next-hop", "192.0.2.1")
	eInactive.SetInactive(true)
	tree.AddListEntry("route", "10.0.0.0/8", eInactive)

	eInactiveAttr := NewTree()
	eInactiveAttr.Set("next-hop", "192.0.2.2")
	eInactiveAttr.SetLeafInactive("next-hop", true)
	tree.AddListEntry("route", "10.1.0.0/16", eInactiveAttr)

	eEmpty := NewTree()
	tree.AddListEntry("route", "10.2.0.0/16", eEmpty)

	eNested := NewTree()
	eNested.Set("next-hop", "192.0.2.3")
	eNested.Set("extra-attr", "val")
	metaSub := NewTree()
	metaSub.Set("tag", "blue")
	eNested.SetContainer("meta", metaSub)
	tree.AddListEntry("route", "10.3.0.0/16", eNested)

	hier := Serialize(tree, schema)
	assert.Contains(t, hier, "inactive: route 10.0.0.0/8 next-hop 192.0.2.1\n")
	assert.Contains(t, hier, "route 10.1.0.0/16 {\n\tinactive: next-hop 192.0.2.2\n}\n")
	assert.Contains(t, hier, "route 10.3.0.0/16 {\n")
	assert.Contains(t, hier, "extra-attr val\n")

	for name, setOut := range map[string]string{
		"SerializeSet":          SerializeSet(tree, schema),
		"SerializeSetWithMeta":  SerializeSetWithMeta(tree, NewMetaTree(), schema),
		"SerializeAnnotatedSet": SerializeAnnotatedSet(tree, NewMetaTree(), schema, ShowColumns{Changes: true}),
	} {
		assert.Contains(t, setOut, "nop route 10.0.0.0/8\n", name)
		assert.Contains(t, setOut, "nop route 10.1.0.0/16 next-hop 192.0.2.2\n", name)
		assert.Contains(t, setOut, "set route 10.2.0.0/16\n", name)
		assert.Contains(t, setOut, "set route 10.3.0.0/16 meta tag blue\n", name)
		assert.Contains(t, setOut, "set route 10.3.0.0/16 extra-attr val\n", name)
	}

	cols := ShowColumns{Changes: true}
	annTree := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, cols)
	assert.Contains(t, annTree, "inactive: route 10.0.0.0/8 next-hop 192.0.2.1\n")
	assert.Contains(t, annTree, "route 10.1.0.0/16 {\n")
	assert.Contains(t, annTree, "inactive: next-hop 192.0.2.2\n")
	assert.Contains(t, annTree, "meta tag blue\n")
	assert.Contains(t, annTree, "extra-attr val\n")

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	assert.Contains(t, blame, "inactive: route 10.0.0.0/8 next-hop 192.0.2.1\n")
	assert.Contains(t, blame, "route 10.1.0.0/16 {\n")
	assert.Contains(t, blame, "inactive: next-hop 192.0.2.2\n")
	assert.Contains(t, blame, "meta {\n")
	assert.Contains(t, blame, "tag blue\n")
	assert.Contains(t, blame, "extra-attr val\n")
}

// TestSetFormatBareHashFreeformQuotingExtraNopAndMetaPrevious checks four set
// serializer fixes: DetectFormat bare "#", freeform key quoting, inactive extra
// values, and newline/tab escaping in MetaEntry.Previous.
//
// VALIDATES: bare "#" is treated as a comment in DetectFormat, freeform keys
// with whitespace are quoted in SerializeSet, inactive extra values emit nop,
// and writeMetaPrefix escapes control characters in ^previous.
// PREVENTS: misdetecting bare "#" comment lines as hierarchical, unquoted
// multi-word freeform keys, reactivating inactive extra values, and breaking
// set-meta line framing with raw newlines in Previous.
func TestSetFormatBareHashFreeformQuotingExtraNopAndMetaPrevious(t *testing.T) {
	assert.Equal(t, FormatSet, DetectFormat("#\nset bgp router-id 1.2.3.4\n"))
	assert.Equal(t, FormatHierarchical, DetectFormat("#\nbgp { router-id 1.2.3.4 }\n"))

	schema := NewSchema()
	schema.Define("raw", Freeform())
	schema.Define("host", Leaf(TypeString))

	tree := NewTree()
	rawTree := NewTree()
	rawTree.Set("key with space", "val")
	tree.SetContainer("raw", rawTree)
	tree.Set("host", "router1")
	tree.Set("custom-extra", "secret")
	tree.SetLeafInactive("custom-extra", true)

	setOut := SerializeSet(tree, schema)
	assert.Contains(t, setOut, `set raw "key with space" val`+"\n")
	assert.Contains(t, setOut, "nop custom-extra secret\n")

	meta := NewMetaTree()
	meta.SetEntry("host", MetaEntry{
		User:     "alice",
		Source:   "ssh",
		Time:     time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		Previous: "line1\nline2\r\t\"end\\\"",
	})
	setMeta := SerializeSetWithMeta(tree, meta, schema)
	assert.Contains(t, setMeta, `^"line1\nline2\r\t\"end\\\""`)
	assert.Contains(t, setMeta, "nop custom-extra secret\n")
	for line := range strings.SplitSeq(strings.TrimSuffix(setMeta, "\n"), "\n") {
		assert.NotContains(t, line, "\r")
	}
}

// TestAnnotatedFormFileGroupedMultiBlock checks that FormFile.SerializeAnnotatedTree
// prints grouped positional lists in the same multi-entry block form as
// FormFile.Serialize while FormScreen keeps per-entry blocks for 2+ entries.
//
// VALIDATES: FormFile.SerializeAnnotatedTree matches FormFile.Serialize after
// gutter removal for multi-entry positional lists, and FormScreen keeps its
// documented per-entry form for 2+ entries.
// PREVENTS: FormFile annotated output disagreeing with FormFile.Serialize on
// grouped lists.
func TestAnnotatedFormFileGroupedMultiBlock(t *testing.T) {
	schema := oneRowSchema()
	input := "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t\teth0\n\t\t}\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)

	plainFile := FormFile.Serialize(tree, schema)
	annotatedFile := FormFile.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
	gutter := strings.Repeat(" ", annotatedChangesWidth+annotatedColumnSpacing)
	var stripped textbuf.Buffer
	for line := range strings.SplitSeq(strings.TrimSuffix(annotatedFile, "\n"), "\n") {
		body, ok := strings.CutPrefix(line, gutter)
		require.True(t, ok, "line missing gutter: %q", line)
		stripped.Str(body).Byte('\n')
	}
	assert.Equal(t, plainFile, stripped.String())

	// FormScreen with 2+ entries keeps one statement per entry (syntax.md:406-408).
	annotatedScreen := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
	assert.Contains(t, annotatedScreen, "interface ppp0 {\n")
	assert.Contains(t, annotatedScreen, "interface eth0\n")
}

// TestAnnotatedAndBlameEmptyLeafPrintsBare checks that type-empty flag leaves
// print without a spurious value token across annotated and blame printers.
//
// VALIDATES: TypeEmpty leaves emit bare `<name>` / `inactive: <name>` in
// SerializeAnnotatedTree and SerializeBlame, and bare `set <path>` / `nop <path>`
// in SerializeAnnotatedSet.
// PREVENTS: printing `flag enable` or `set flag enable` for type-empty flags.
func TestAnnotatedAndBlameEmptyLeafPrintsBare(t *testing.T) {
	schema := NewSchema()
	schema.Define("active-flag", Leaf(TypeEmpty))
	schema.Define("inactive-flag", Leaf(TypeEmpty))

	tree := NewTree()
	tree.Set("active-flag", configTrue)
	tree.Set("inactive-flag", configTrue)
	tree.SetLeafInactive("inactive-flag", true)

	cols := ShowColumns{Changes: true}
	annTree := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, cols)
	assert.Contains(t, annTree, "active-flag\n")
	assert.Contains(t, annTree, "inactive: inactive-flag\n")
	assert.NotContains(t, annTree, "enable")

	annSet := SerializeAnnotatedSet(tree, NewMetaTree(), schema, cols)
	assert.Contains(t, annSet, "set active-flag\n")
	assert.Contains(t, annSet, "nop inactive-flag\n")
	assert.NotContains(t, annSet, "enable")

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	assert.Contains(t, blame, "active-flag\n")
	assert.Contains(t, blame, "inactive: inactive-flag\n")
	assert.NotContains(t, blame, "enable")
}

// TestAnnotatedAndBlameContainerGuardsPresenceAndNil checks leading-comment,
// trailing-comment, and hidden-child inlining guards, deactivated presence
// values/blocks, and SerializeBlame nil safety.
//
// VALIDATES: containers with leading comments, trailing comments (including 2
// trailing comments on a merged container), or a sole ze:hidden child do not
// inline in SerializeAnnotatedTree; deactivated presence values and blocks keep
// their markers in annotated and blame views; SerializeBlame handles nil inputs.
// PREVENTS: un-guttered comment lines, leaking hidden leaves into annotated
// output, dropping presence deactivation, or panicking on nil schema/tree.
func TestAnnotatedAndBlameContainerGuardsPresenceAndNil(t *testing.T) {
	hiddenLeaf := Leaf(TypeString)
	hiddenLeaf.Hidden = true

	pres := Container(Field("child", Leaf(TypeString)))
	pres.Presence = true

	schema := NewSchema()
	schema.Define("commented", Container(Field("leaf", Leaf(TypeString))))
	schema.Define("merged-trailing", Container(Field("leaf", Leaf(TypeString))))
	schema.Define("secret-box", Container(Field("hidden-leaf", hiddenLeaf)))
	schema.Define("mode", pres)

	input := "" +
		"# leading comment\n" +
		"commented {\n\tleaf val\n}\n" +
		"merged-trailing {\n\tleaf v1\n} # first trailing\n" +
		"merged-trailing {\n\tleaf v2\n} # second trailing\n" +
		"secret-box {\n\thidden-leaf concealed\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	require.Len(t, tree.GetContainer("merged-trailing").commentsOfBlock().Statement.Trailing, 2)

	tree.Set("mode", configTrue)
	tree.SetLeafInactive("mode", true)
	modeChild := tree.GetOrCreateContainer("mode")
	modeChild.Set("child", "kept")
	modeChild.SetInactive(true)

	cols := ShowColumns{Changes: true}
	gutter := strings.Repeat(" ", annotatedChangesWidth+annotatedColumnSpacing)

	annTree := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, cols)
	for line := range strings.SplitSeq(strings.TrimSuffix(annTree, "\n"), "\n") {
		assert.True(t, strings.HasPrefix(line, gutter), "every annotated line must carry its gutter: %q", line)
	}
	assert.Contains(t, annTree, "commented {\n")
	assert.Contains(t, annTree, "merged-trailing {\n")
	assert.NotContains(t, annTree, "# first trailing")
	assert.NotContains(t, annTree, "concealed")
	assert.Contains(t, annTree, "inactive: mode\n")
	assert.Contains(t, annTree, "inactive: mode {\n")

	annSet := SerializeAnnotatedSet(tree, NewMetaTree(), schema, cols)
	inactiveIdx := strings.Index(annSet, "inactive mode\n")
	nopIdx := strings.Index(annSet, "nop mode\n")
	require.NotEqual(t, -1, inactiveIdx, "deactivated presence block must emit `inactive mode`:\n%s", annSet)
	require.NotEqual(t, -1, nopIdx, "deactivated presence value must emit `nop mode`:\n%s", annSet)
	assert.Less(t, inactiveIdx, nopIdx, "deactivated presence block must precede value line:\n%s", annSet)

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	assert.Contains(t, blame, "inactive: mode\n")
	assert.Contains(t, blame, "inactive: mode {\n")
	assert.NotContains(t, blame, "concealed")

	assert.Empty(t, SerializeBlame(nil, nil, schema))
	assert.Empty(t, SerializeBlame(tree, nil, nil))
}

// TestFreeformInactiveSetRoundTrip checks that deactivated freeform containers
// and deactivated freeform entries emit `inactive` / `nop` across set printers
// and round-trip through SetParser.Parse and SetParser.ParseWithMeta.
//
// VALIDATES: serializeSetFreeform, writeFreeformLines, and
// serializeAnnotatedSetChild emit `inactive <path>` for inactive freeform
// containers and `nop` for inactive freeform entries, round-tripping cleanly.
// PREVENTS: dropping freeform container or entry deactivation during set-format
// serialization and replay.
func TestFreeformInactiveSetRoundTrip(t *testing.T) {
	schema := NewSchema()
	schema.Define("inactive-ff", Freeform())
	schema.Define("active-ff", Freeform())

	tree := NewTree()
	offFF := NewTree()
	offFF.Set("ipv4/unicast", configTrue)
	offFF.SetInactive(true)
	tree.SetContainer("inactive-ff", offFF)

	onFF := NewTree()
	onFF.Set("ipv4/unicast", configTrue)
	onFF.Set("ipv6/unicast", configTrue)
	onFF.SetLeafInactive("ipv6/unicast", true)
	tree.SetContainer("active-ff", onFF)

	setOut := SerializeSet(tree, schema)
	setMeta := SerializeSetWithMeta(tree, NewMetaTree(), schema)
	annSet := SerializeAnnotatedSet(tree, NewMetaTree(), schema, ShowColumns{Changes: true})

	for name, out := range map[string]string{
		"SerializeSet":          setOut,
		"SerializeSetWithMeta":  setMeta,
		"SerializeAnnotatedSet": annSet,
	} {
		assert.Contains(t, out, "inactive inactive-ff\n", name)
		assert.Contains(t, out, "set inactive-ff ipv4/unicast\n", name)
		assert.Contains(t, out, "set active-ff ipv4/unicast\n", name)
		assert.Contains(t, out, "nop active-ff ipv6/unicast\n", name)
	}

	assertFreeform := func(t *testing.T, reparsed *Tree) {
		t.Helper()
		gotOff := reparsed.GetContainer("inactive-ff")
		require.NotNil(t, gotOff)
		assert.True(t, gotOff.IsInactive())
		v4, ok := gotOff.Get("ipv4/unicast")
		assert.True(t, ok)
		assert.Equal(t, configTrue, v4)

		gotOn := reparsed.GetContainer("active-ff")
		require.NotNil(t, gotOn)
		assert.False(t, gotOn.IsInactive())
		assert.False(t, gotOn.IsLeafInactive("ipv4/unicast"))
		assert.True(t, gotOn.IsLeafInactive("ipv6/unicast"))
	}

	reparsedSet, err := NewSetParser(schema).Parse(setOut)
	require.NoError(t, err)
	assertFreeform(t, reparsedSet)

	reparsedMeta, _, err := NewSetParser(schema).ParseWithMeta(setMeta)
	require.NoError(t, err)
	assertFreeform(t, reparsedMeta)
}

// TestCanInlineContainerAfterTreeFromPluginMap checks that singleton string
// leaves stored in both values and multiValues by TreeFromPluginMap do not
// double-count in printedChildrenLocked and block container inlining.
//
// VALIDATES: CanInlineContainer returns true and Serialize inlines a container
// holding a single LeafNode or MultiLeafNode after ToPluginMap -> TreeFromPluginMap.
// PREVENTS: printedChildrenLocked double-counting a LeafNode stored in both
// tree.values and tree.multiValues by TreeFromPluginMap.
func TestCanInlineContainerAfterTreeFromPluginMap(t *testing.T) {
	localNode := Container(Field("ip", Leaf(TypeString)))
	multiNode := Container(Field("words", multiLeaf()))
	schema := NewSchema()
	schema.Define("local", localNode)
	schema.Define("multi", multiNode)

	orig := NewTree()
	localTree := NewTree()
	localTree.Set("ip", "1.2.3.4")
	orig.SetContainer("local", localTree)

	multiTree := NewTree()
	multiTree.SetSlice("words", []string{"solo"})
	orig.SetContainer("multi", multiTree)

	restored, err := TreeFromPluginMap(orig.ToPluginMap())
	require.NoError(t, err)

	assert.True(t, CanInlineContainer(restored.GetContainer("local"), localNode))
	assert.True(t, CanInlineContainer(restored.GetContainer("multi"), multiNode))
	assert.Equal(t, "local ip 1.2.3.4\nmulti words solo\n", Serialize(restored, schema))
}

// TestRoundTwoSerializerAndSetEdgeCases checks the eight Round-2 review findings:
// quoted MultiLeafNode round-trip through TreeFromPluginMap, single-session
// FreeformNode deletes in set-meta, single-value Flex non-duplication from
// TreeFromPluginMap, contested deleted Flex non-duplication, `!list-key` as a
// Flex child leaf value, annotated FreeformNode quoting, and empty inactive
// Flex entries beside scalar values.
//
// VALIDATES: Every Round-2 serializer and set-parser edge case preserves exact
// round-trip semantics without duplication, quoting loss, or misrouting.
// PREVENTS: MultiLeaf quoting loss, freeform delete corruption, Flex duplication,
// and `!list-key` colliding with Flex child leaves.
func TestRoundTwoSerializerAndSetEdgeCases(t *testing.T) {
	t.Run("multiLeafText quotes multiValues from TreeFromPluginMap", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("ml", multiLeaf())
		orig, err := NewParser(schema).Parse("ml \"hello world\" foo;\n")
		require.NoError(t, err)

		rebuilt, err := TreeFromPluginMap(orig.ToPluginMap())
		require.NoError(t, err)
		assert.True(t, SubtreesEqual(orig, rebuilt, schema.root))
		assert.Equal(t, "ml \"hello world\" foo\n", Serialize(rebuilt, schema))
		assert.Equal(t, "set ml \"hello world\" foo\n", SerializeSet(rebuilt, schema))
	})

	t.Run("single-session freeform delete emits delete not empty set", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("api", Freeform())
		tree := NewTree()
		tree.SetContainer("api", NewTree())
		meta := NewMetaTree()
		meta.GetOrCreateContainer("api").SetEntry("receive", MetaEntry{User: "alice", Source: "local", Value: ""})

		out := SerializeSetWithMeta(tree, meta, schema)
		assert.Contains(t, out, "delete api receive\n")
		assert.NotContains(t, out, "set api receive \"\"")
	})

	t.Run("single-value Flex from TreeFromPluginMap is not duplicated in set output", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("flex", Flex(Field("desc", Leaf(TypeString))))
		rebuilt, err := TreeFromPluginMap(map[string]any{"flex": "foo"})
		require.NoError(t, err)

		assert.Equal(t, "set flex foo\n", SerializeSet(rebuilt, schema))
		assert.Equal(t, "set flex foo\n", SerializeSetWithMeta(rebuilt, NewMetaTree(), schema))
	})

	t.Run("contested deleted Flex leaf is emitted once and keeps committed fallback", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("flex", Flex())
		meta := NewMetaTree()
		meta.SetEntry("flex", MetaEntry{User: "alice", Source: "s1", Value: "a"})
		meta.SetEntry("flex", MetaEntry{User: "bob", Source: "s2", Value: ""})

		out := SerializeSetWithMeta(NewTree(), meta, schema)
		assert.Equal(t, 1, strings.Count(out, "delete flex\n"))
		assert.Equal(t, 1, strings.Count(out, "set flex a\n"))
	})

	t.Run("Flex child leaf accepts literal !list-key value", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("flex", Flex(Field("desc", Leaf(TypeString))))
		tree, err := NewSetParser(schema).Parse("set flex desc \"!list-key\"\n")
		require.NoError(t, err)
		v, ok := tree.GetContainer("flex").Get("desc")
		assert.True(t, ok)
		assert.Equal(t, "!list-key", v)

		metaTree, _, err := NewSetParser(schema).ParseWithMeta("#alice @s1 set flex desc \"!list-key\"\n")
		require.NoError(t, err)
		v, ok = metaTree.GetContainer("flex").Get("desc")
		assert.True(t, ok)
		assert.Equal(t, "!list-key", v)
	})

	t.Run("annotated set FreeformNode quotes values instead of double-bracketing", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("api", Freeform())
		tree, err := NewParser(schema).Parse("api {\n\treceive [ update ];\n}\n")
		require.NoError(t, err)
		cols := ShowColumns{Author: true}
		out := SerializeAnnotatedSet(tree, NewMetaTree(), schema, cols)
		assert.Contains(t, out, `set api receive "[ update ]"`+"\n")
		assert.NotContains(t, out, "[ [ update ] ]")
	})

	t.Run("empty inactive Flex entry beside scalar value round-trips", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("flex", Flex(Field("sub", Leaf(TypeString))))
		tree := NewTree()
		tree.Set("flex", "foo")
		emptyOff := NewTree()
		emptyOff.SetInactive(true)
		tree.AddListEntry("flex", "site5", emptyOff)

		setOut := SerializeSet(tree, schema)
		reparsed, err := NewSetParser(schema).Parse(setOut)
		require.NoError(t, err, "set output:\n%s", setOut)
		v, ok := reparsed.Get("flex")
		assert.True(t, ok)
		assert.Equal(t, "foo", v)
		assert.False(t, reparsed.IsLeafInactive("flex"))
		require.NotNil(t, reparsed.GetList("flex")["site5"])
		assert.True(t, reparsed.GetList("flex")["site5"].IsInactive())
	})

	t.Run("inactive Flex scalar beside active same-named block and inactive sibling round-trips", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("flex", Flex(Field("sub", Leaf(TypeString))))
		tree := NewTree()
		tree.Set("flex", "foo")
		tree.SetLeafInactive("flex", true)
		activeFoo := NewTree()
		activeFoo.Set("sub", "a")
		tree.AddListEntry("flex", "foo", activeFoo)
		inactiveBar := NewTree()
		inactiveBar.Set("sub", "b")
		inactiveBar.SetInactive(true)
		tree.AddListEntry("flex", "bar", inactiveBar)

		for name, out := range map[string]string{
			"set":      SerializeSet(tree, schema),
			"set-meta": SerializeSetWithMeta(tree, NewMetaTree(), schema),
		} {
			var reparsed *Tree
			var err error
			if name == "set" {
				reparsed, err = NewSetParser(schema).Parse(out)
			} else {
				reparsed, _, err = NewSetParser(schema).ParseWithMeta(out)
			}
			require.NoError(t, err, "%s output:\n%s", name, out)
			v, ok := reparsed.Get("flex")
			assert.True(t, ok, "%s lost inactive scalar:\n%s", name, out)
			assert.Equal(t, "foo", v)
			assert.True(t, reparsed.IsLeafInactive("flex"))
			gotFoo := reparsed.GetList("flex")["foo"]
			require.NotNil(t, gotFoo)
			assert.False(t, gotFoo.IsInactive(), "%s wrongly deactivated active block foo:\n%s", name, out)
			gotBar := reparsed.GetList("flex")["bar"]
			require.NotNil(t, gotBar)
			assert.True(t, gotBar.IsInactive())
		}
	})

	t.Run("absent freeform container and user-only delete metadata survive SerializeSetWithMeta", func(t *testing.T) {
		schema := NewSchema()
		schema.Define("api", Freeform())

		metaOnly := NewMetaTree()
		metaOnly.GetOrCreateContainer("api").SetEntry("foo", MetaEntry{User: "alice", Source: "s1", Value: ""})
		out := SerializeSetWithMeta(NewTree(), metaOnly, schema)
		assert.Contains(t, out, "#alice @s1 delete api foo\n")

		treeWithBar := NewTree()
		apiTree := NewTree()
		apiTree.Set("bar", "1")
		treeWithBar.SetContainer("api", apiTree)
		metaNoSource := NewMetaTree()
		metaNoSource.GetOrCreateContainer("api").SetEntry("foo", MetaEntry{User: "alice", Value: ""})
		out2 := SerializeSetWithMeta(treeWithBar, metaNoSource, schema)
		assert.Contains(t, out2, "#alice delete api foo\n")
	})
}
