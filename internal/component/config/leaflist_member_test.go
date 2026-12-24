package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStripInactiveMemberPrefix: the parse-boundary normalizer strips a real
// inline "inactive:MEMBER" prefix but leaves a bare "inactive:" token literal
// (so validation rejects the stray-space case rather than emitting an empty
// member) and leaves unprefixed members untouched.
func TestStripInactiveMemberPrefix(t *testing.T) {
	clean, deactivated := stripInactiveMemberPrefix([]string{"inactive:8.8.8.8", "9.9.9.9"})
	assert.Equal(t, []string{"8.8.8.8", "9.9.9.9"}, clean)
	assert.Equal(t, []string{"8.8.8.8"}, deactivated)

	// Bare "inactive:" (no member) is kept literal, never turned into "".
	clean, deactivated = stripInactiveMemberPrefix([]string{"inactive:", "9.9.9.9"})
	assert.Equal(t, []string{"inactive:", "9.9.9.9"}, clean)
	assert.Empty(t, deactivated)

	// No prefix: untouched, nothing deactivated.
	clean, deactivated = stripInactiveMemberPrefix([]string{"a", "b"})
	assert.Equal(t, []string{"a", "b"}, clean)
	assert.Empty(t, deactivated)
}

// TestEffectiveAccessorsActiveOnly: the effective-config accessors (GetSlice,
// GetMultiValues, ToMap) exclude a deactivated leaf-list member, while the
// structural accessors (GetMultiValuesState, MultiValueMemberState) still report it.
// A deactivated member never appears as a plain active value nor as an
// "inactive:"-prefixed string.
//
// VALIDATES: AC-2 -- active-only effective view; structural view retains state.
// PREVENTS: a deactivated member leaking into effective config as an active
// value or as a raw inactive: string.
func TestEffectiveAccessorsActiveOnly(t *testing.T) {
	tree := NewTree()
	tree.SetSlice("name-server", []string{"9.9.9.9", "8.8.8.8"})
	require.NoError(t, tree.DeactivateMultiValue("name-server", "8.8.8.8"))

	// Effective accessors: deactivated member excluded, values clean.
	assert.Equal(t, []string{"9.9.9.9"}, tree.GetSlice("name-server"))
	assert.Equal(t, []string{"9.9.9.9"}, tree.GetMultiValues("name-server"))
	assert.Equal(t, "9.9.9.9", tree.ToMap()["name-server"], "ToMap emits only the active member")
	for _, v := range tree.GetSlice("name-server") {
		assert.NotContains(t, v, "inactive:", "no inactive: string in the effective view")
	}

	// Structural accessors: deactivated member retained, tagged.
	present88, inactive88 := tree.MultiValueMemberState("name-server", "8.8.8.8")
	assert.True(t, present88 && inactive88, "8.8.8.8 present and deactivated")
	present99, inactive99 := tree.MultiValueMemberState("name-server", "9.9.9.9")
	assert.True(t, present99 && !inactive99, "9.9.9.9 present and active")
	assert.Equal(t, []MemberState{{Value: "9.9.9.9"}, {Value: "8.8.8.8", Inactive: true}},
		tree.GetMultiValuesState("name-server"))

	// Whole leaf-list deactivated -> effective view empty; ToMap omits the key.
	require.NoError(t, tree.DeactivateMultiValue("name-server", "9.9.9.9"))
	assert.Nil(t, tree.GetSlice("name-server"))
	assert.NotContains(t, tree.ToMap(), "name-server")
}

// TestInlineInactiveMemberPrefixNormalized: the compact inline deactivation
// form `leaf [ inactive:MEMBER ... ]` (an accepted operator input, e.g. a
// deactivated filter ref written directly in the bracket) is normalized at the
// parse boundary into the out-of-band per-member marker. The stored member
// value stays clean, the effective view excludes it, and it round-trips.
//
// VALIDATES: the inline inactive: member prefix keeps working as input
// (hierarchical and set-format) after the move to out-of-band deactivation.
// PREVENTS: the inline form silently storing "inactive:X" as a literal member.
func TestInlineInactiveMemberPrefixNormalized(t *testing.T) {
	schema := testLeafListSchema(t)

	cases := []struct {
		name  string
		parse func(string) (*Tree, error)
		input string
	}{
		{"hierarchical", func(s string) (*Tree, error) { return NewParser(schema).Parse(s) },
			"system {\n\tconntrack {\n\t\tmodule [ inactive:tftp ftp ]\n\t}\n}\n"},
		{"set-format", func(s string) (*Tree, error) { return NewSetParser(schema).Parse(s) },
			"set system conntrack module [ inactive:tftp ftp ]\n"},
	}
	wantState := []MemberState{{Value: "tftp", Inactive: true}, {Value: "ftp"}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := tc.parse(tc.input)
			require.NoError(t, err)
			ct := tree.GetContainer("system").GetContainer("conntrack")
			require.NotNil(t, ct)

			// Stored clean, out-of-band marker set, effective view excludes it.
			assert.Equal(t, []string{"ftp"}, ct.GetSlice("module"))
			_, inactive := ct.MultiValueMemberState("module", "tftp")
			assert.True(t, inactive, "tftp recorded deactivated out-of-band")
			assert.Equal(t, wantState, ct.GetMultiValuesState("module"))

			// No raw prefix reaches serialized output; round-trip is stable.
			out := SerializeSet(tree, schema)
			assert.NotContains(t, out, "inactive:tftp",
				"the inline prefix must normalize away, not persist on a value")
			tree2, err := NewSetParser(schema).Parse(out)
			require.NoError(t, err)
			assert.Equal(t, wantState, tree2.GetContainer("system").GetContainer("conntrack").GetMultiValuesState("module"))
		})
	}
}

// TestInlineInactiveFilterMember: the inline inactive: shorthand also works on
// an untyped (filter-name) leaf-list -- the case operators most commonly write,
// deactivating a filter reference directly in the chain. Complements the typed
// name-server coverage in TestInlineInactiveMemberPrefixNormalized.
//
// VALIDATES: inline inactive: on `filter import filters` normalizes to the out-of-band
// marker and serializes to the canonical statement form.
func TestInlineInactiveFilterMember(t *testing.T) {
	schema := testLeafListSchema(t)
	tree, err := NewParser(schema).Parse(
		"bgp {\n\tfilter {\n\t\timport {\n\t\t\tfilters [ inactive:no-self-as reject-bogons ];\n\t\t\tfinal accept;\n\t\t}\n\t}\n}\n")
	require.NoError(t, err)
	filter := tree.GetContainer("bgp").GetContainer("filter").GetContainer("import")
	require.NotNil(t, filter)

	assert.Equal(t, []string{"reject-bogons"}, filter.GetSlice("filters"),
		"deactivated filter ref is excluded from the effective chain")
	_, inactive := filter.MultiValueMemberState("filters", "no-self-as")
	assert.True(t, inactive, "no-self-as recorded deactivated out-of-band")
	assert.Equal(t, []MemberState{{Value: "no-self-as", Inactive: true}, {Value: "reject-bogons"}},
		filter.GetMultiValuesState("filters"))

	// Serializes to the canonical statement form, never the inline prefix.
	out := Serialize(tree, schema)
	assert.NotContains(t, out, "inactive:no-self-as", "inline prefix must not round-trip on a value")
	assert.Contains(t, out, "inactive: filters no-self-as", "canonical statement form on serialize")
	reparsed, err := NewParser(schema).Parse(out)
	require.NoError(t, err)
	policy := reparsed.GetContainer("bgp").GetContainer("filter").GetContainer("import")
	require.NotNil(t, policy)
	assert.Equal(t, filter.GetMultiValuesState("filters"), policy.GetMultiValuesState("filters"))
	final, present := policy.Get("final")
	assert.True(t, present)
	assert.Equal(t, "accept", final)
}

// testLeafListSchema returns the full YANG schema (system conntrack module is
// the reference plain leaf-list: ValueOrArrayNode, enumeration items).
func testLeafListSchema(t *testing.T) *Schema {
	t.Helper()
	schema, err := YANGSchema()
	require.NoError(t, err)
	return schema
}

// TestSetParserLeafListRoundTrip: set-format parse must store leaf-list
// members in the multi-value map (the map every serializer reads), so a
// parse → serialize round-trip preserves the lines. Before the fix the set
// parser stored a scalar and the serializer silently dropped the leaf-list.
//
// VALIDATES: set-format leaf-list lines survive parse → serialize.
// PREVENTS: committed config.conf losing leaf-list lines on every rewrite.
func TestSetParserLeafListRoundTrip(t *testing.T) {
	schema := testLeafListSchema(t)

	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"single member", "set system conntrack module tftp\n", []string{"tftp"}},
		{"bracket form", "set system conntrack module [ tftp sip ]\n", []string{"tftp", "sip"}},
		{"per-member lines accumulate", "set system conntrack module tftp\nset system conntrack module sip\n", []string{"tftp", "sip"}},
		{"duplicate member line is idempotent", "set system conntrack module tftp\nset system conntrack module tftp\n", []string{"tftp"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree, err := NewSetParser(schema).Parse(tt.input)
			require.NoError(t, err)
			ct := tree.GetContainer("system").GetContainer("conntrack")
			require.NotNil(t, ct, "system conntrack container should exist")
			assert.Equal(t, tt.want, ct.GetSlice("module"),
				"members must land in the multi-value store")

			out := SerializeSet(tree, schema)
			for _, member := range tt.want {
				assert.Contains(t, out, member,
					"serialized set format must preserve member %s", member)
			}
		})
	}
}

// TestSetParserLeafListMemberDelete: `delete <path> <member>` removes one
// member; `delete <path>` removes the whole leaf-list including the
// multi-value store.
//
// VALIDATES: member-delete line semantics and whole-leaf delete cleanup.
// PREVENTS: whole-leaf delete leaving stale members in multiValues.
func TestSetParserLeafListMemberDelete(t *testing.T) {
	schema := testLeafListSchema(t)

	tree, err := NewSetParser(schema).Parse(
		"set system conntrack module [ ftp tftp ]\ndelete system conntrack module tftp\n")
	require.NoError(t, err)
	ct := tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	assert.Equal(t, []string{"ftp"}, ct.GetSlice("module"),
		"member delete must remove exactly one member")

	tree, err = NewSetParser(schema).Parse(
		"set system conntrack module [ ftp tftp ]\ndelete system conntrack module\n")
	require.NoError(t, err)
	ct = tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	assert.Empty(t, ct.GetSlice("module"),
		"whole-leaf delete must clear the multi-value store")
	out := SerializeSet(tree, schema)
	assert.NotContains(t, out, "module", "deleted leaf-list must not serialize")
}

// TestMetaTreeMemberEntries: SetEntry keyed by (session, member) — two
// members from the same session coexist; re-setting the same member
// replaces its entry; scalar entries (Member=="") keep replace-by-session.
//
// VALIDATES: per-(path,member) session metadata representation.
// PREVENTS: the second member's metadata replacing the first (single-value
// SessionEntry assumption).
func TestMetaTreeMemberEntries(t *testing.T) {
	mt := NewMetaTree()
	when := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	base := MetaEntry{User: "thomas", Source: "ssh", Time: when}

	a := base
	a.Member = "8.8.8.8"
	a.Value = "8.8.8.8"
	b := base
	b.Member = "1.1.1.1"
	b.Value = "1.1.1.1"

	mt.SetEntry("name-server", a)
	mt.SetEntry("name-server", b)
	assert.Len(t, mt.GetAllEntries("name-server"), 2,
		"two members from one session must coexist")

	// Same member again: replaced, not duplicated.
	mt.SetEntry("name-server", a)
	assert.Len(t, mt.GetAllEntries("name-server"), 2,
		"re-setting the same member must replace its entry")

	// Scalar behavior unchanged: same session replaces.
	s1 := base
	s1.Value = "1.2.3.4"
	s2 := base
	s2.Value = "5.6.7.8"
	mt.SetEntry("router-id", s1)
	mt.SetEntry("router-id", s2)
	assert.Len(t, mt.GetAllEntries("router-id"), 1,
		"scalar entries keep replace-by-session semantics")
}

// TestParseWithMetaLeafListMembers: metadata-annotated per-member lines
// produce one MetaEntry per member with Member set; a member-delete line
// produces a delete-intent entry (Value empty, Member set) and the change
// round-trips through SerializeChangeFile.
//
// VALIDATES: change-file round-trip for leaf-list member set + delete.
// PREVENTS: member metadata lost or merged on change-file re-read.
func TestParseWithMetaLeafListMembers(t *testing.T) {
	schema := testLeafListSchema(t)
	input := "#thomas @ssh %2026-06-10T12:00:00Z set system conntrack module tftp\n" +
		"#thomas @ssh %2026-06-10T12:00:00Z set system conntrack module sip\n" +
		"#thomas @ssh %2026-06-10T12:00:00Z delete system conntrack module ftp\n"

	tree, meta, err := NewSetParser(schema).ParseWithMeta(input)
	require.NoError(t, err)

	ct := tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	assert.Equal(t, []string{"tftp", "sip"}, ct.GetSlice("module"))

	ctMeta := meta.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ctMeta, "system conntrack metadata container should exist")
	entries := ctMeta.GetAllEntries("module")
	require.Len(t, entries, 3, "one entry per member operation")

	byMember := map[string]MetaEntry{}
	for _, e := range entries {
		byMember[e.Member] = e
	}
	require.Contains(t, byMember, "tftp")
	require.Contains(t, byMember, "sip")
	require.Contains(t, byMember, "ftp")
	assert.Equal(t, "tftp", byMember["tftp"].Value)
	assert.Equal(t, "sip", byMember["sip"].Value)
	assert.Empty(t, byMember["ftp"].Value, "member delete intent has empty Value")

	// Round-trip: serialize the change file and re-parse.
	out := SerializeChangeFile(tree, meta, nil, schema)
	assert.Contains(t, out, "set system conntrack module tftp")
	assert.Contains(t, out, "set system conntrack module sip")
	assert.Contains(t, out, "delete system conntrack module ftp")

	tree2, meta2, err := NewSetParser(schema).ParseWithMeta(out)
	require.NoError(t, err)
	ct2 := tree2.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct2)
	assert.Equal(t, []string{"tftp", "sip"}, ct2.GetSlice("module"),
		"members must survive the round-trip")
	ctMeta2 := meta2.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ctMeta2)
	assert.Len(t, ctMeta2.GetAllEntries("module"), 3,
		"member metadata must survive the round-trip")
}

// TestLeafListMemberKeepsEveryOwner: a member that two sessions added keeps
// both owners when the draft is saved and read back, and stays the members the
// list had: one copy, or the copies an ordered list holds.
//
// VALIDATES: each owner of a member has a line in the draft.
// PREVENTS: the second owner lost at the save, so its commit leaves the
// member out and still reports success.
// MUTATION (by reasoning, not run): write the line of the first owner only in
// writeLeafListMemberLines, and every case loses the entry of bob. Store each
// line of an ordered list as a copy in walkAndSetWithMeta (no
// sessionMemberCopies), and the two ordered cases read back one red too many.
func TestLeafListMemberKeepsEveryOwner(t *testing.T) {
	start := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	alice := MetaEntry{User: "alice", Source: "ssh", Time: start, Member: "red", Value: "red"}
	bob := MetaEntry{User: "bob", Source: "ssh", Time: start.Add(time.Minute), Member: "red", Value: "red"}
	carolDeletes := MetaEntry{User: "carol", Source: "ssh", Time: start, Member: "red"}

	for _, tc := range []struct {
		name     string
		ordered  bool
		members  []string
		inactive bool
		entries  []MetaEntry
		lines    int // lines that name red
	}{
		{name: "unordered", members: []string{"red", "blue"}, entries: []MetaEntry{alice, bob}, lines: 2},
		{name: "inactive", members: []string{"red", "blue"}, inactive: true, entries: []MetaEntry{alice, bob}, lines: 2},
		{name: "deleted by a third session", members: []string{"red", "blue"}, entries: []MetaEntry{alice, carolDeletes, bob}, lines: 3},
		{name: "ordered", ordered: true, members: []string{"red", "blue"}, entries: []MetaEntry{alice, bob}, lines: 2},
		{name: "ordered with a repeat", ordered: true, members: []string{"red", "blue", "red"}, entries: []MetaEntry{alice, bob}, lines: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := NewSchema()
			schema.Define("plain", &ValueOrArrayNode{Type: TypeString, Ordered: tc.ordered})
			tree := NewTree()
			tree.SetLeafListMembers("plain", tc.members)
			if tc.inactive {
				require.NoError(t, tree.DeactivateMultiValue("plain", "red"))
				slot := tree.commentSlotOfLeaf("plain", "red")
				slot.addLeading([]string{" note above"})
				slot.addTrailing(" note after")
			}
			meta := NewMetaTree()
			for _, entry := range tc.entries {
				meta.SetEntry("plain", entry)
			}
			want := tree.GetMultiValuesState("plain")

			out := SerializeSetWithMeta(tree, meta, schema)
			assert.Equal(t, tc.lines, strings.Count(out, " plain red\n"), "saved:\n%s", out)
			if tc.inactive {
				assert.Equal(t, 2, strings.Count(out, "nop plain red\n"), "saved:\n%s", out)
				assert.Equal(t, 1, strings.Count(out, "note above"), "saved:\n%s", out)
				assert.Equal(t, 1, strings.Count(out, "note after"), "saved:\n%s", out)
			}

			for range 2 {
				got, owners, err := NewSetParser(schema).ParseWithMeta(out)
				require.NoError(t, err, "saved:\n%s", out)
				assert.Equal(t, want, got.GetMultiValuesState("plain"), "saved:\n%s", out)
				for _, entry := range tc.entries {
					saved := owners.SessionEntries(schema, entry.SessionKey())
					require.Len(t, saved, 1, "%s lost its change:\n%s", entry.User, out)
					assert.Equal(t, entry.Member, saved[0].Entry.Member)
					assert.Equal(t, entry.Value, saved[0].Entry.Value)
				}
				out = SerializeSetWithMeta(got, owners, schema)
			}
		})
	}
}

// TestSetFormatDeactivatedMemberRoundTrip: deactivated members serialize as
// individual `nop <path> <member>` lines (active as `set`, deactivated as
// `nop`), never as an "inactive:"-prefixed item which would fail item
// validation on reparse for typed leaf-lists (ip-address).
//
// VALIDATES: set-format round-trip of deactivated leaf-list members.
// PREVENTS: a committed config with a deactivated name-server member that
// the daemon can no longer parse.
func TestSetFormatDeactivatedMemberRoundTrip(t *testing.T) {
	schema := testLeafListSchema(t)
	input := "set system conntrack module [ ftp tftp ]\ninactive system conntrack module tftp\n"

	tree, err := NewSetParser(schema).Parse(input)
	require.NoError(t, err)
	ct := tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	require.Equal(t, []string{"ftp"}, ct.GetSlice("module"))
	require.Equal(t, []MemberState{{Value: "ftp"}, {Value: "tftp", Inactive: true}},
		ct.GetMultiValuesState("module"))

	for _, out := range []string{
		SerializeSet(tree, schema),
		SerializeSetWithMeta(tree, NewMetaTree(), schema),
	} {
		assert.NotContains(t, out, "inactive:tftp",
			"raw inactive: prefix must not be serialized (fails reparse validation)")
		assert.Contains(t, out, "nop system conntrack module tftp",
			"deactivated member must serialize as nop line")
		assert.Contains(t, out, "set system conntrack module ftp",
			"active member must serialize as set line")

		tree2, parseErr := NewSetParser(schema).Parse(out)
		require.NoError(t, parseErr, "serialized form must reparse")
		ct2 := tree2.GetContainer("system").GetContainer("conntrack")
		require.NotNil(t, ct2)
		assert.Equal(t, []string{"ftp"}, ct2.GetSlice("module"),
			"active member survives the round-trip")
		assert.Equal(t, []MemberState{{Value: "ftp"}, {Value: "tftp", Inactive: true}},
			ct2.GetMultiValuesState("module"),
			"deactivated member must survive the round-trip, tagged inactive out-of-band")
	}
}

// TestHierarchicalDeactivatedMemberRoundTrip: the hierarchical serializer
// renders a deactivated leaf-list member as the bare member in the leaf line
// plus an `inactive: <leaf> <member>` statement (the hierarchical analog of
// the set-format `nop <path> <member>` line), and the hierarchical
// parser restores the member state from that form.
//
// VALIDATES: hierarchical serialize/parse round-trip of deactivated members.
// PREVENTS: the internal "inactive:" member prefix leaking into hierarchical
// output, where typed leaf-lists (e.g. ip-address) fail item validation on
// reparse.
func TestHierarchicalDeactivatedMemberRoundTrip(t *testing.T) {
	schema := testLeafListSchema(t)
	input := "system {\n\tconntrack {\n\t\tmodule [ ftp tftp ]\n\t}\n}\n"

	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	ct := tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	require.NoError(t, ct.DeactivateMultiValue("module", "tftp"))

	out := Serialize(tree, schema)
	assert.NotContains(t, out, "inactive:tftp",
		"raw inactive: prefix must not be serialized (fails reparse validation)")
	assert.Contains(t, out, "inactive: module tftp",
		"deactivation must serialize as an inactive: member statement")

	tree2, parseErr := NewParser(schema).Parse(out)
	require.NoError(t, parseErr, "serialized form must reparse")
	ct2 := tree2.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct2)
	assert.Equal(t, []string{"ftp"}, ct2.GetSlice("module"),
		"active member survives the round-trip")
	assert.Equal(t, []MemberState{{Value: "ftp"}, {Value: "tftp", Inactive: true}},
		ct2.GetMultiValuesState("module"),
		"deactivated member must survive the round-trip, tagged inactive out-of-band")
	assert.False(t, ct2.IsLeafInactive("module"),
		"member deactivation must not deactivate the whole leaf")
}

// TestHierarchicalWholeLeafInactiveStillWorks: the whole-leaf form
// `inactive: <leaf> [ <values...> ]` keeps its meaning. A single bare value is
// one member, as `nop` is in set format (owner decision 2026-10-11), and
// TestHierarchicalInactiveMemberLikeNop covers it.
//
// VALIDATES: whole-leaf deactivation syntax is unchanged.
// PREVENTS: the member-aware inactive: parse path hijacking whole-leaf form.
func TestHierarchicalWholeLeafInactiveStillWorks(t *testing.T) {
	schema := testLeafListSchema(t)

	for _, tc := range []struct {
		name  string
		input string
		want  []string
	}{
		{"bracket form", "system {\n\tconntrack {\n\t\tinactive: module [ ftp tftp ]\n\t}\n}\n", []string{"ftp", "tftp"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse(tc.input)
			require.NoError(t, err)
			ct := tree.GetContainer("system").GetContainer("conntrack")
			require.NotNil(t, ct)
			assert.Equal(t, tc.want, ct.GetSlice("module"))
			assert.True(t, ct.IsLeafInactive("module"),
				"whole leaf must be inactive")
		})
	}
}

// TestHierarchicalSingleDeactivatedMemberRoundTrip: a one-member leaf-list
// whose only member is deactivated round-trips (leaf line + inactive line),
// distinct from the whole-leaf-inactive single-value form above.
//
// VALIDATES: single-member deactivation survives hierarchical round-trip.
// PREVENTS: ambiguity between member and whole-leaf deactivation collapsing
// the one-member case.
func TestHierarchicalSingleDeactivatedMemberRoundTrip(t *testing.T) {
	schema := testLeafListSchema(t)

	tree, err := NewParser(schema).Parse("system {\n\tconntrack {\n\t\tmodule tftp\n\t}\n}\n")
	require.NoError(t, err)
	ct := tree.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct)
	require.NoError(t, ct.DeactivateMultiValue("module", "tftp"))

	out := Serialize(tree, schema)
	tree2, parseErr := NewParser(schema).Parse(out)
	require.NoError(t, parseErr, "serialized form must reparse: %s", out)
	ct2 := tree2.GetContainer("system").GetContainer("conntrack")
	require.NotNil(t, ct2)
	// The sole member is deactivated -> effective config is empty, but the
	// member survives structurally, tagged inactive.
	assert.Nil(t, ct2.GetSlice("module"))
	assert.Equal(t, []MemberState{{Value: "tftp", Inactive: true}},
		ct2.GetMultiValuesState("module"))
	assert.False(t, ct2.IsLeafInactive("module"),
		"member deactivation must not deactivate the whole leaf")
}

// TestChangeFileMemberOpsRoundTrip: the leaf-list member structural ops
// (insert-member with position, deactivate-member, activate-member) survive
// the change-file serialize → parse round-trip.
//
// VALIDATES: per-user change files preserve ordered member operations.
// PREVENTS: a session's insert position or deactivation lost between edits.
func TestChangeFileMemberOpsRoundTrip(t *testing.T) {
	schema := testLeafListSchema(t)
	when := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	ops := []StructuralOp{
		{Type: StructuralOpInsertMember, User: "thomas", Source: "ssh", Time: when,
			ParentPath: EditTokens{"system", "conntrack"}, ListName: "module", NewKey: "sip", Position: InsertFirst},
		{Type: StructuralOpInsertMember, User: "thomas", Source: "ssh", Time: when,
			ParentPath: EditTokens{"system", "conntrack"}, ListName: "module", NewKey: "h323", Position: InsertBefore, OldKey: "ftp"},
		{Type: StructuralOpDeactivateMember, User: "thomas", Source: "ssh", Time: when,
			ParentPath: EditTokens{"system", "conntrack"}, ListName: "module", NewKey: "tftp"},
		{Type: StructuralOpActivateMember, User: "thomas", Source: "ssh", Time: when,
			ParentPath: EditTokens{"system", "conntrack"}, ListName: "module", NewKey: "tftp"},
	}

	out := SerializeChangeFile(NewTree(), NewMetaTree(), ops, schema)
	_, _, parsed, err := ParseChangeFile(out, NewSetParser(schema))
	require.NoError(t, err)
	require.Len(t, parsed, len(ops))
	for i := range ops {
		assert.Equal(t, ops[i].Type, parsed[i].Type, "op %d type", i)
		assert.Equal(t, ops[i].ParentPath, parsed[i].ParentPath, "op %d parent", i)
		assert.Equal(t, ops[i].ListName, parsed[i].ListName, "op %d leaf", i)
		assert.Equal(t, ops[i].NewKey, parsed[i].NewKey, "op %d member", i)
		assert.Equal(t, ops[i].OldKey, parsed[i].OldKey, "op %d ref", i)
		assert.Equal(t, ops[i].Position, parsed[i].Position, "op %d position", i)
	}
}

// TestPendingChangeMemberSummary: member operations carry the member in the
// unified pending-change view so diffs and conflict messages show it.
//
// VALIDATES: PendingChange propagates Member; delete summary names the member.
// PREVENTS: 'delete system name-server' shown without saying which member.
func TestPendingChangeMemberSummary(t *testing.T) {
	se := SessionEntry{
		Path: EditTokens{"system", "name-server"},
		Entry: MetaEntry{
			User: "thomas", Source: "ssh",
			Time:   time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC),
			Member: "8.8.8.8",
		},
	}
	pc := PendingChangeFromSessionEntry(se)
	assert.Equal(t, PendingChangeDelete, pc.Kind)
	assert.Equal(t, "8.8.8.8", pc.Member)
	assert.True(t, strings.Contains(pc.Summary(nil), "8.8.8.8"),
		"delete summary must name the member, got %q", pc.Summary(nil))
}
