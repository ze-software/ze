// Design: docs/architecture/config/syntax.md -- parser, tree, pruning, and set-parser review fixes.
// Related: flatten.go, parser.go, parser_list.go, parser_freeform.go, tree.go, setparser.go, setparser_meta.go, list_key.go, prune.go, plugin_map.go.

package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/configvalue"
)

func prefixOrIPUnion() []UnionMember {
	return []UnionMember{
		{TypeName: "zt:ip-prefix", Leaf: Leaf(TypePrefix)},
		{TypeName: "zt:ip-address", Leaf: Leaf(TypeIP)},
	}
}

func reviewHostPrefixSchema() *Schema {
	schema := NewSchema()
	voa := valueOrArray(TypeString)
	voa.Union = prefixOrIPUnion()
	bll := bracketLeafList(TypeString)
	bll.Union = prefixOrIPUnion()
	schema.Define("sources", voa)
	schema.Define("bracket-sources", bll)
	return schema
}

func reviewMultiLeafKeySchema() *Schema {
	schema := NewSchema()
	ifaceLeaf := Leaf(TypeString)
	ifaceLeaf.Patterns = []string{`[a-z][a-z0-9-]*`}
	vrfLeaf := LeafWithDefault(TypeString, "default")
	peerLeaf := Leaf(TypeIP)
	sess := List(TypeIP,
		Field("peer", peerLeaf),
		Field("vrf", vrfLeaf),
		Field("interface", ifaceLeaf),
		Field("profile", Leaf(TypeString)),
	)
	sess.KeyName = "peer vrf interface"
	sess.KeyLeaf = peerLeaf
	schema.Define("sess", sess)
	return schema
}

// VALIDATES: CanFlattenContainer returns false when any list entry is inactive or when inputs are nil.
// PREVENTS: Flattened serialization emitting `inactive:` in front of the container name instead of the entry.
func TestCanFlattenContainerRejectsInactiveEntry(t *testing.T) {
	targetList := List(TypeString,
		Field("name", Leaf(TypeString)),
		Field("run", Leaf(TypeString)),
		Field("note", Leaf(TypeString)),
	)
	targetList.KeyName = "name"
	bindNode := Container(Field("target", targetList))
	bindNode.Flatten = true

	assert.False(t, CanFlattenContainer(nil, bindNode))
	assert.False(t, CanFlattenContainer(NewTree(), nil))

	tree := NewTree()
	activeEntry := NewTree()
	activeEntry.Set("run", "x")
	tree.AddListEntry("target", "lg", activeEntry)
	assert.True(t, CanFlattenContainer(tree, bindNode))

	inactiveEntry := NewTree()
	inactiveEntry.Set("run", "y")
	inactiveEntry.SetInactive(true)
	tree.AddListEntry("target", "other", inactiveEntry)
	assert.False(t, CanFlattenContainer(tree, bindNode))
}

// VALIDATES: parseList routes anonymous blocks opening with `inactive:` to parseListFieldBlock and routes quoted keys matching a child field name to parseListInlineBlock.
// PREVENTS: Anonymous list entries starting with `inactive:` being misread as grouped blocks keyed `"inactive:"`, and quoted entry keys like `"weight"` failing with `expected keyword, got STRING`.
func TestParseListAnonymousInactiveAndQuotedKey(t *testing.T) {
	schema := NewSchema()
	ifaceList := List(TypeString,
		Field("weight", Leaf(TypeUint16)),
		Field("cost", Leaf(TypeUint16)),
	)
	ifaceList.KeyName = "name"
	schema.Define("interface", ifaceList)

	anonTree, err := NewParser(schema).Parse("interface {\n\tinactive: weight 2\n}\n")
	require.NoError(t, err)
	anonEntry := anonTree.GetList("interface")[KeyDefault]
	require.NotNil(t, anonEntry)
	gotWeight, ok := anonEntry.Get("weight")
	assert.True(t, ok)
	assert.Equal(t, "2", gotWeight)
	assert.True(t, anonEntry.IsLeafInactive("weight"))

	quotedTree, err := NewParser(schema).Parse("interface {\n\t\"weight\" 2\n}\n")
	require.NoError(t, err)
	quotedEntry := quotedTree.GetList("interface")["weight"]
	require.NotNil(t, quotedEntry)
	gotQuotedWeight, ok := quotedEntry.Get("weight")
	assert.True(t, ok)
	assert.Equal(t, "2", gotQuotedWeight)
}

// VALIDATES: Inline list entries and InlineListNode normalize leaf values identically to block form, and ASI errors report the statement line rather than a line after trailing comments.
// PREVENTS: Raw `enable`, asdot ASNs, or bare-host prefixes surviving inline parsing, and misleading line numbers after comments.
func TestParseInlineNormalizationAndASILineNumbers(t *testing.T) {
	schema := NewSchema()
	itemList := List(TypeString,
		Field("enabled", Leaf(TypeBool)),
		Field("asn", Leaf(TypeASN)),
		Field("prefix", Leaf(TypePrefix)),
	)
	itemList.KeyName = "name"
	schema.Define("item", itemList)

	routeList := InlineList(TypePrefix,
		Field("enabled", Leaf(TypeBool)),
		Field("asn", Leaf(TypeASN)),
	)
	schema.Define("route", routeList)

	ml := multiLeaf(TypeString)
	ml.Patterns = []string{`^ok`}
	schema.Define("tag", ml)

	tree, err := NewParser(schema).Parse("item foo enable 1.10 10.0.0.1\nroute 10.0.0.0/8 enabled enable asn 1.10\n")
	require.NoError(t, err)

	entry := tree.GetList("item")["foo"]
	require.NotNil(t, entry)
	enabledVal, _ := entry.Get("enabled")
	asnVal, _ := entry.Get("asn")
	prefixVal, _ := entry.Get("prefix")
	assert.Equal(t, "true", enabledVal)
	assert.Equal(t, "65546", asnVal)
	assert.Equal(t, "10.0.0.1/32", prefixVal)

	routeEntry := tree.GetList("route")["10.0.0.0/8"]
	require.NotNil(t, routeEntry)
	routeEnabled, _ := routeEntry.Get("enabled")
	routeASN, _ := routeEntry.Get("asn")
	assert.Equal(t, "true", routeEnabled)
	assert.Equal(t, "65546", routeASN)

	// Trailing comments and blank lines after an ASI-terminated statement must
	// not shift the reported error line downward.
	_, err = NewParser(schema).Parse("item bad enable 1.10 not-a-prefix\n# comment line 2\n# comment line 3\n\n")
	require.Error(t, err)
	line, _ := SplitLine(err)
	assert.Equal(t, 1, line)

	_, err = NewParser(schema).Parse("tag nope\n# comment line 2\n\n")
	require.Error(t, err)
	multiLine, _ := SplitLine(err)
	assert.Equal(t, 1, multiLine)
}

// VALIDATES: Tree.mergeFrom reconciles inactive leaf and container markers, pruneInactiveLeaves removes storedSecrets, and CopyListEntry checks destination collision under lock.
// PREVENTS: Merged blocks losing or leaking inactive markers, orphaned stored secrets after pruning, and data races in CopyListEntry.
func TestMergeFromInactiveSemanticsAndPruneSecrets(t *testing.T) {
	first := NewTree()
	first.Set("a", "1")
	first.SetLeafInactive("a", true)
	first.Set("b", "1")
	firstSub := NewTree()
	firstSub.Set("x", "1")
	first.SetContainer("sub", firstSub)

	second := NewTree()
	second.Set("a", "2")
	second.Set("b", "2")
	second.SetLeafInactive("b", true)
	secondSub := NewTree()
	secondSub.Set("y", "2")
	secondSub.SetInactive(true)
	second.SetContainer("sub", secondSub)

	root := NewTree()
	require.NoError(t, root.MergeContainer("grp", first, nil))
	require.NoError(t, root.MergeContainer("grp", second, nil))

	merged := root.GetContainer("grp")
	require.NotNil(t, merged)
	gotA, _ := merged.Get("a")
	gotB, _ := merged.Get("b")
	assert.Equal(t, "2", gotA)
	assert.False(t, merged.IsLeafInactive("a"), "active override in second block must clear earlier inactive marker")
	assert.Equal(t, "2", gotB)
	assert.True(t, merged.IsLeafInactive("b"), "inactive leaf in second block must stay inactive")
	assert.True(t, merged.GetContainer("sub").IsInactive(), "inactive nested container in second block must mark merged container inactive")

	secretTree := NewTree()
	secretTree.Set("password", "plain")
	secretTree.SetStoredSecret("password", "$9$fake")
	secretTree.SetLeafInactive("password", true)
	secretTree.pruneInactiveLeaves()
	_, hasVal := secretTree.Get("password")
	_, hasSecret := secretTree.StoredSecret("password")
	assert.False(t, hasVal)
	assert.False(t, hasSecret)

	listTree := NewTree()
	e1 := NewTree()
	e2 := NewTree()
	listTree.AddListEntry("peer", "p1", e1)
	listTree.AddListEntry("peer", "p1", e2)
	err := listTree.CopyListEntry("peer", "p1", "p1#1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "p1#1")
}

// VALIDATES: Tree.Delete removes inactiveValues, storedSecrets, and leaf comments alongside the leaf value.
// PREVENTS: Re-adding a deleted leaf inheriting stale inactive markers, stored secrets, or comments.
func TestTreeDeleteClearsInactiveSecretAndComments(t *testing.T) {
	tree := NewTree()
	tree.Set("secret", "plain")
	tree.SetLeafInactive("secret", true)
	tree.SetStoredSecret("secret", "$9$encoded")
	tree.commentSlotOfLeaf("secret", "").addLeading([]string{"old note"})

	tree.Delete("secret")

	_, hasVal := tree.Get("secret")
	_, hasSecret := tree.StoredSecret("secret")
	assert.False(t, hasVal)
	assert.False(t, tree.IsLeafInactive("secret"))
	assert.False(t, hasSecret)
	assert.Empty(t, tree.leafComments)
}

// VALIDATES: Leaf-list member deactivation and deletion normalize bare host IP addresses identically in Parser and SetParser.
// PREVENTS: `nop`, `inactive`, `delete`, or `inactive:` with a bare host IP failing to match the stored `/32` member.
func TestNormalizeLeafListMemberDeactivateAndDelete(t *testing.T) {
	schema := reviewHostPrefixSchema()

	// SetParser: nop, inactive, and delete normalize bare host IPs on both leaf-list kinds.
	setInput := "" +
		"set sources 10.0.0.1\n" +
		"set sources 10.0.0.2\n" +
		"nop sources 10.0.0.1\n" +
		"delete sources 10.0.0.2\n" +
		"set bracket-sources [ 10.0.1.1 10.0.1.2 ]\n" +
		"nop bracket-sources 10.0.1.1\n" +
		"delete bracket-sources 10.0.1.2\n"
	tree, err := NewSetParser(schema).Parse(setInput)
	require.NoError(t, err)

	present, inactive := tree.MultiValueMemberState("sources", "10.0.0.1/32")
	assert.True(t, present)
	assert.True(t, inactive)
	assert.False(t, tree.HasMultiValueMember("sources", "10.0.0.2/32"))

	present, inactive = tree.MultiValueMemberState("bracket-sources", "10.0.1.1/32")
	assert.True(t, present)
	assert.True(t, inactive)
	assert.False(t, tree.HasMultiValueMember("bracket-sources", "10.0.1.2/32"))

	// SetParser: inactive verb on both leaf-list kinds.
	inactiveInput := "" +
		"set sources 10.0.2.1\n" +
		"inactive sources 10.0.2.1\n" +
		"set bracket-sources [ 10.0.3.1 ]\n" +
		"inactive bracket-sources 10.0.3.1\n"
	inTree, err := NewSetParser(schema).Parse(inactiveInput)
	require.NoError(t, err)
	present, inactive = inTree.MultiValueMemberState("sources", "10.0.2.1/32")
	assert.True(t, present)
	assert.True(t, inactive)
	present, inactive = inTree.MultiValueMemberState("bracket-sources", "10.0.3.1/32")
	assert.True(t, present)
	assert.True(t, inactive)

	// Hierarchical Parser: `inactive:` single-member statements normalize bare host IPs.
	fileInput := "" +
		"sources [ 10.0.4.1 10.0.4.2 ]\n" +
		"inactive: sources 10.0.4.1\n" +
		"bracket-sources [ 10.0.5.1 10.0.5.2 ]\n" +
		"inactive: bracket-sources 10.0.5.1\n"
	fileTree, err := NewParser(schema).Parse(fileInput)
	require.NoError(t, err)
	present, inactive = fileTree.MultiValueMemberState("sources", "10.0.4.1/32")
	assert.True(t, present)
	assert.True(t, inactive)
	present, inactive = fileTree.MultiValueMemberState("bracket-sources", "10.0.5.1/32")
	assert.True(t, present)
	assert.True(t, inactive)
}

// VALIDATES: PruneInactive and PruneActive walk InlineListNode, FlexNode, and FreeformNode, including nested leaves and repeat promotion.
// PREVENTS: Deactivated inline-list entries, flex containers/entries, or freeform blocks/leaves surviving PruneInactive.
func TestPruneInactiveAndActiveForInlineListFlexFreeform(t *testing.T) {
	schema := NewSchema()
	schema.Define("route", InlineList(TypePrefix,
		Field("next-hop", Leaf(TypeIP)),
		Field("local-preference", Leaf(TypeUint32)),
	))
	schema.Define("vpls", Flex(
		Field("rd", Leaf(TypeString)),
		Field("note", Leaf(TypeString)),
	))
	schema.Define("family", Freeform())

	tree := NewTree()
	// InlineList: inactive first entry, active repeat under same written key, and nested inactive leaf.
	rInactive := NewTree()
	rInactive.Set("next-hop", "1.1.1.1")
	rInactive.SetInactive(true)
	rActive := NewTree()
	rActive.Set("next-hop", "2.2.2.2")
	rActive.Set("local-preference", "100")
	rActive.SetLeafInactive("local-preference", true)
	tree.AddListEntry("route", "10.0.0.0/8", rInactive)
	tree.AddListEntry("route", "10.0.0.0/8", rActive)

	// Flex: inactive container + active and inactive named entries.
	vplsCont := NewTree()
	vplsCont.Set("rd", "65000:1")
	vplsCont.SetInactive(true)
	tree.SetContainer("vpls", vplsCont)

	siteOff := NewTree()
	siteOff.Set("rd", "65000:2")
	siteOff.SetInactive(true)
	siteOn := NewTree()
	siteOn.Set("rd", "65000:3")
	siteOn.Set("note", "drop")
	siteOn.SetLeafInactive("note", true)
	tree.AddListEntry("vpls", "site1", siteOff)
	tree.AddListEntry("vpls", "site1", siteOn)

	// Freeform: active container with one active and one inactive entry.
	fam := NewTree()
	fam.Set("ipv4/unicast", configTrue)
	fam.Set("ipv6/unicast", configTrue)
	fam.SetLeafInactive("ipv6/unicast", true)
	tree.SetContainer("family", fam)

	inactivePruned := tree.Clone()
	PruneInactive(inactivePruned, schema)

	routes := inactivePruned.GetList("route")
	require.Len(t, routes, 1)
	require.NotNil(t, routes["10.0.0.0/8"], "surviving repeat must be promoted to written key")
	_, hasLP := routes["10.0.0.0/8"].Get("local-preference")
	assert.False(t, hasLP, "nested inactive leaf on inline-list entry must be pruned")

	assert.Nil(t, inactivePruned.GetContainer("vpls"), "inactive flex container must be pruned")
	sites := inactivePruned.GetList("vpls")
	require.Len(t, sites, 1)
	require.NotNil(t, sites["site1"], "surviving flex repeat must be promoted")
	_, hasNote := sites["site1"].Get("note")
	assert.False(t, hasNote, "nested inactive leaf on flex entry must be pruned")

	prunedFam := inactivePruned.GetContainer("family")
	require.NotNil(t, prunedFam)
	_, hasV4 := prunedFam.Get("ipv4/unicast")
	_, hasV6 := prunedFam.Get("ipv6/unicast")
	assert.True(t, hasV4)
	assert.False(t, hasV6, "inactive leaf inside freeform block must be pruned")

	activePruned := tree.Clone()
	PruneActive(activePruned, schema)
	assert.Len(t, activePruned.GetList("route"), 1)
	assert.NotNil(t, activePruned.GetList("route")["10.0.0.0/8"])
	assert.True(t, activePruned.GetList("route")["10.0.0.0/8"].IsInactive())
	assert.NotNil(t, activePruned.GetContainer("vpls"))
	assert.Len(t, activePruned.GetList("vpls"), 1)
	assert.Nil(t, activePruned.GetContainer("family"), "active freeform container must be removed by PruneActive")
}

// VALIDATES: SetParser handles nop/inactive on InlineListNode, FlexNode, and FreeformNode, validates InlineListNode keys, Parser applyInactive targets the statement's flex form, and ParseWithMeta handles bare `#`, `\n/\r/\t` escapes, `inactive:` members, and `unknownField`.
// PREVENTS: Phantom flex containers on `nop`, missing inline-list/freeform deactivation, wrong flex node deactivated in file mode, and ParseWithMeta divergences.
func TestSetParserInactiveNopMetaAndFlexApplyInactive(t *testing.T) {
	schema := NewSchema()
	schema.Define("route", InlineList(TypePrefix,
		Field("next-hop", Leaf(TypeIP)),
	))
	schema.Define("vpls", Flex(
		Field("rd", Leaf(TypeString)),
	))
	schema.Define("family", Freeform())
	schema.Define("filters", valueOrArray(TypeString))
	schema.Define("desc", Leaf(TypeString))

	// SetParser nop/inactive on InlineList, Flex (scalar + named entry), and Freeform.
	setInput := "" +
		"nop route 10.0.0.0/8 next-hop 1.1.1.1\n" +
		"set route 10.1.0.0/16 next-hop 2.2.2.2\n" +
		"inactive route 10.1.0.0/16\n" +
		"nop vpls scalar-val\n" +
		"set vpls site5 rd 65000:5\n" +
		"inactive vpls site5\n" +
		"nop family ipv4/unicast\n"
	tree, err := NewSetParser(schema).Parse(setInput)
	require.NoError(t, err)

	r1 := tree.GetList("route")["10.0.0.0/8"]
	require.NotNil(t, r1)
	assert.True(t, r1.IsLeafInactive("next-hop"))
	r2 := tree.GetList("route")["10.1.0.0/16"]
	require.NotNil(t, r2)
	assert.True(t, r2.IsInactive())

	assert.True(t, tree.IsLeafInactive("vpls"))
	assert.Nil(t, tree.GetContainer("vpls"), "nop on flex scalar must not create a phantom container")
	site5 := tree.GetList("vpls")["site5"]
	require.NotNil(t, site5)
	assert.True(t, site5.IsInactive())

	fam := tree.GetContainer("family")
	require.NotNil(t, fam)
	assert.True(t, fam.IsLeafInactive("ipv4/unicast"))

	// Invalid InlineListNode key is refused in SetParser.
	_, err = NewSetParser(schema).Parse("set route not-a-prefix next-hop 1.1.1.1\n")
	require.Error(t, err)

	// Parser applyInactive marks the named flex block just parsed rather than an earlier scalar value.
	fileTree, err := NewParser(schema).Parse("vpls scalar-val;\ninactive: vpls site5 { rd 65000:5; }\n")
	require.NoError(t, err)
	assert.False(t, fileTree.IsLeafInactive("vpls"), "earlier flex value must remain active")
	fileSite5 := fileTree.GetList("vpls")["site5"]
	require.NotNil(t, fileSite5)
	assert.True(t, fileSite5.IsInactive())

	// ParseWithMeta: bare `#`, escaped \n/\r/\t in ^"...", inline inactive: member prefix.
	metaInput := "" +
		"#\n" +
		"# comment line\n" +
		"#alice @local ^\"line1\\nline2\\r\\tend\" set desc hello\n" +
		"#alice @local set filters [ inactive:off active-one ]\n"
	metaTree, meta, err := NewSetParser(schema).ParseWithMeta(metaInput)
	require.NoError(t, err)

	descMeta, ok := meta.GetEntry("desc")
	require.True(t, ok)
	assert.Equal(t, "line1\nline2\r\tend", descMeta.Previous)

	present, inactive := metaTree.MultiValueMemberState("filters", "off")
	assert.True(t, present)
	assert.True(t, inactive)
	present, inactive = metaTree.MultiValueMemberState("filters", "active-one")
	assert.True(t, present)
	assert.False(t, inactive)

	// ParseWithMeta unknown field returns a typed unknown-node LineError and refuses bad InlineList key.
	_, _, err = NewSetParser(schema).ParseWithMeta("#alice @local set no-such-field 1\n")
	require.Error(t, err)
	assert.True(t, RefusesUnknownNode(err))

	_, _, err = NewSetParser(schema).ParseWithMeta("#alice @local set route bad-prefix next-hop 1.1.1.1\n")
	require.Error(t, err)
}

// VALIDATES: SetParser addresses multi-leaf-key list repeats whose non-first key leaf carries `#N` across set, nop, inactive, comment, delete, and ParseWithMeta, while still refusing unrecorded invalid keys.
// PREVENTS: Composite-key repeats failing ParseListAddress pattern validation on `"zbl1#1"` during set-format replay.
func TestSetParserMultiLeafKeyRepeatAddressing(t *testing.T) {
	schema := reviewMultiLeafKeySchema()

	input := "" +
		"set sess fe80::b interface zbl1 profile slow\n" +
		"set sess fe80::b interface \"zbl1#1\" !list-key fe80::b interface zbl1\n" +
		"nop sess fe80::b interface \"zbl1#1\"\n" +
		"set sess fe80::b interface \"zbl1#1\" profile fast\n" +
		"comment block-leading sess fe80::b interface \"zbl1#1\" \"backup\"\n"
	tree, err := NewSetParser(schema).Parse(input)
	require.NoError(t, err)

	entries := tree.GetList("sess")
	require.Len(t, entries, 2)
	repeat := entries["fe80::b interface zbl1#1"]
	require.NotNil(t, repeat)
	assert.True(t, repeat.IsInactive())
	prof, _ := repeat.Get("profile")
	iface, _ := repeat.Get("interface")
	assert.Equal(t, "fast", prof)
	assert.Equal(t, "zbl1", iface)
	assert.Equal(t, "fe80::b interface zbl1", tree.ListEntryKey("sess", "fe80::b interface zbl1#1"))
	assert.Equal(t, []string{"backup"}, repeat.commentsOfBlock().Statement.Leading)

	// ParseWithMeta also accepts set, leaf delete, and entry delete on a multi-leaf-key repeat.
	metaInput := "" +
		"#alice @local set sess fe80::b interface zbl1 profile slow\n" +
		"#alice @local set sess fe80::b interface \"zbl1#1\" !list-key fe80::b interface zbl1\n" +
		"#alice @local nop sess fe80::b interface \"zbl1#1\"\n" +
		"#alice @local set sess fe80::b interface \"zbl1#1\" profile fast\n" +
		"#alice @local delete sess fe80::b interface \"zbl1#1\" profile\n" +
		"#alice @local delete sess fe80::b interface \"zbl1#1\"\n"
	metaTree, _, err := NewSetParser(schema).ParseWithMeta(metaInput)
	require.NoError(t, err)
	assert.Len(t, metaTree.GetList("sess"), 1)

	// An unrecorded invalid non-first key leaf must still be refused.
	_, err = NewSetParser(schema).Parse("set sess fe80::b interface \"zbl1#99\" profile fast\n")
	require.Error(t, err)
}

// VALIDATES: TreeFromPluginMap skips `!list-key` when recording single-entry listOrder and preserves both MultiLeafNode and multi-occurrence or whitespace-holding FlexNode values through ToPluginMap -> TreeFromPluginMap -> Serialize/SerializeSet/SubtreesEqual.
// PREVENTS: `!list-key` corrupting single-entry listOrder, MultiLeafNode vanishing after plugin-map round-trips, and SetSlice corrupting FlexNode multi-occurrence or whitespace-holding values into scalar mirrors.
func TestTreeFromPluginMapListKeyAndMultiLeaf(t *testing.T) {
	// Single nested map alongside a `!list-key` record must not place `!list-key` in listOrder.
	raw := map[string]any{
		"outer": map[string]any{
			configvalue.ListKeyField: []any{"orig"},
			"only": map[string]any{
				"leaf": "val",
			},
		},
	}
	for range 16 {
		restored, err := TreeFromPluginMap(raw)
		require.NoError(t, err)
		ordered := restored.GetListOrdered("outer")
		require.Len(t, ordered, 1)
		assert.Equal(t, "only", ordered[0].Key)
	}

	// Both MultiLeafNode (top-level and inside an inlined container) and
	// FlexNode (multi-occurrence and single whitespace-holding) round-trip
	// through ToPluginMap (direct []string and JSON []any) -> TreeFromPluginMap.
	schema := NewSchema()
	schema.Define("match", multiLeaf(TypeString))
	schema.Define("grp", Container(Field("words", multiLeaf(TypeString))))
	schema.Define("mup", Flex(Field("sub", Leaf(TypeString))))
	schema.Define("single", Flex(Field("sub", Leaf(TypeString))))

	orig := NewTree()
	orig.SetSlice("match", []string{"alpha", "beta"})
	grp := NewTree()
	grp.SetSlice("words", []string{"one", "two"})
	orig.SetContainer("grp", grp)
	orig.AppendValue("mup", "route 1")
	orig.AppendValue("mup", "route 2")
	orig.AppendValue("single", "hello world")

	for _, wire := range []bool{false, true} {
		input := orig.ToPluginMap()
		if wire {
			encoded, err := json.Marshal(input)
			require.NoError(t, err)
			input = nil
			require.NoError(t, json.Unmarshal(encoded, &input))
		}

		restored, err := TreeFromPluginMap(input)
		require.NoError(t, err)

		assert.Equal(t, []string{"alpha", "beta"}, restored.GetSlice("match"))
		assert.Equal(t, []string{"route 1", "route 2"}, restored.GetMultiValues("mup"))
		assert.Equal(t, []string{"hello world"}, restored.GetMultiValues("single"))

		// FlexNode slices must stay in multiValues without a mirrored scalar in values.
		_, mupScalar := restored.Get("mup")
		_, singleScalar := restored.Get("single")
		assert.False(t, mupScalar)
		assert.False(t, singleScalar)

		wantHier := "" +
			"match alpha beta\n" +
			"grp words one two\n" +
			"mup \"route 1\"\n" +
			"mup \"route 2\"\n" +
			"single \"hello world\"\n"
		wantSet := "" +
			"set match alpha beta\n" +
			"set grp words one two\n" +
			"set mup \"route 1\"\n" +
			"set mup \"route 2\"\n" +
			"set single \"hello world\"\n"

		assert.Equal(t, wantHier, Serialize(restored, schema))
		assert.Equal(t, wantSet, SerializeSet(restored, schema))
		assert.Equal(t, wantSet, SerializeSetWithMeta(restored, NewMetaTree(), schema))
		assert.Contains(t, FormScreen.SerializeAnnotatedTree(restored, NewMetaTree(), schema, ShowColumns{Changes: true}), "match alpha beta\n")
		assert.Contains(t, SerializeAnnotatedSet(restored, NewMetaTree(), schema, ShowColumns{Changes: true}), "set match alpha beta\n")
		assert.Contains(t, SerializeBlame(restored, NewMetaTree(), schema), "match alpha beta\n")
		assert.True(t, SubtreesEqual(orig, restored, schema.root))
		assert.True(t, SubtreesEqual(restored, orig, schema.root))
	}
}

// VALIDATES: ParseWithMeta replaces contested FlexNode values via ReplaceFlexValue, clearing prior multi-values while preserving leaf comments and whole-leaf deactivation.
// PREVENTS: tree.Delete on a contested FlexNode wiping out its comments and inactive marker.
func TestParseWithMetaContestedFlexPreservesInactiveAndComments(t *testing.T) {
	schema := NewSchema()
	schema.Define("note", Flex(Field("sub", Leaf(TypeString))))

	input := "" +
		"comment leading note \"keep this comment\"\n" +
		"#alice @s1 nop note first-a\n" +
		"#alice @s1 nop note first-b\n" +
		"#bob @s2 set note second\n"
	tree, meta, err := NewSetParser(schema).ParseWithMeta(input)
	require.NoError(t, err)

	val, ok := tree.Get("note")
	assert.True(t, ok)
	assert.Equal(t, "second", val)
	assert.Empty(t, tree.GetMultiValues("note"))
	assert.True(t, tree.IsLeafInactive("note"), "whole-leaf deactivation must survive contested Flex replacement")

	tree.mu.RLock()
	leading := tree.leafCommentsLocked("note", "").Leading
	tree.mu.RUnlock()
	assert.Equal(t, []string{"keep this comment"}, leading)

	meta.mu.RLock()
	entries := meta.entries["note"]
	meta.mu.RUnlock()
	assert.Len(t, entries, 2)
}
