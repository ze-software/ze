package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unknownFarKey is close to no key of validKeysSchema: it shares no letter
// with any of them.
const unknownFarKey = "qqqqqqqq"

// hiddenLeaf is a leaf the schema marks ze:hidden.
func hiddenLeaf() *LeafNode {
	leaf := Leaf(TypeString)
	leaf.Hidden = true
	return leaf
}

// validKeysSchema holds each kind of block an unknown key can be written in.
// Each block declares its keys out of alphabetical order, with one ze:hidden
// key among them: a container in the root, a list in site, a leaf elsewhere.
func validKeysSchema() *Schema {
	entry := List(TypeString, Field("zone", Leaf(TypeString)), Field("internal", hiddenLeaf()), Field("area", Leaf(TypeString)))
	entry.KeyName = "name"
	hiddenList := List(TypeString, Field("zone", Leaf(TypeString)))
	hiddenList.KeyName = "name"
	hiddenList.Hidden = true
	hiddenContainer := Container(Field("zone", Leaf(TypeString)))
	hiddenContainer.Hidden = true

	schema := NewSchema()
	schema.Define("site", Container(
		Field("metric", Leaf(TypeString)),
		Field("internal", hiddenList),
		Field("entry", entry),
	))
	schema.Define("internal", hiddenContainer)
	schema.Define("flexible", Flex(Field("rd", Leaf(TypeString)), Field("internal", hiddenLeaf()), Field("label", Leaf(TypeString))))
	schema.Define("inline", InlineList(TypeString, Field("next-hop", Leaf(TypeString)), Field("internal", hiddenLeaf()), Field("med", Leaf(TypeString))))
	return schema
}

// TestUnknownKeyListsValidKeys proves every parser path that refuses an
// unknown key close to no valid one lists the keys valid at that position.
// Method: a hand-built schema with one block of each kind, each holding a
// ze:hidden key too, and one unknown key in each block through each parser; the
// whole text after the key is compared.
//
// VALIDATES: the hierarchical parser (root, container, list entry, flex block,
// inline list entry, editor context), the set parser and the set-meta parser
// all print the keys of the block, sorted, without its ze:hidden key.
// PREVENTS: one parser path naming the refused key alone, which leaves the
// operator with no way to learn what the block accepts, and a refusal showing a
// key the schema hides from every display.
func TestUnknownKeyListsValidKeys(t *testing.T) {
	const (
		rootKeys      = " (valid keys: flexible, inline, site)"
		containerKeys = " (valid keys: entry, metric)"
		entryKeys     = " (valid keys: area, zone)"
	)
	brace := func(text string) func(*Schema) error {
		return func(schema *Schema) error {
			_, err := NewParser(schema).Parse(text)
			return err
		}
	}
	set := func(line string) func(*Schema) error {
		return func(schema *Schema) error {
			_, err := NewSetParser(schema).Parse(line + "\n")
			return err
		}
	}
	for _, tc := range []struct {
		name  string
		parse func(*Schema) error
		want  string
	}{
		{"root", brace(unknownFarKey + " { }"), "unknown top-level keyword: " + unknownFarKey + rootKeys},
		{"container", brace("site { " + unknownFarKey + " 1; }"), "unknown field in site: " + unknownFarKey + containerKeys},
		{"list entry", brace("site { entry one { " + unknownFarKey + " 1; } }"), "unknown field in entry: " + unknownFarKey + entryKeys},
		{"flex block", brace("flexible { " + unknownFarKey + " 1; }"), "unknown field in flexible: " + unknownFarKey + " (valid keys: label, rd)"},
		{"inline list entry", brace("inline one { " + unknownFarKey + " 1; }"), "unknown field in inline: " + unknownFarKey + " (valid keys: med, next-hop)"},
		{"editor context", func(schema *Schema) error {
			_, err := NewParser(schema).ParseAt(unknownFarKey+" 1;\n", []string{"site"})
			return err
		}, "unknown keyword: " + unknownFarKey + containerKeys},
		{"set root", set("set " + unknownFarKey + " 1"), "unknown field: " + unknownFarKey + rootKeys},
		{"set container", set("set site " + unknownFarKey + " 1"), "unknown field: " + unknownFarKey + containerKeys},
		{"set list entry", set("set site entry one " + unknownFarKey + " 1"), "unknown field: " + unknownFarKey + entryKeys},
		{"set delete", set("set site metric 1\ndelete site " + unknownFarKey), "unknown field: " + unknownFarKey + containerKeys},
		{"set-meta container", func(schema *Schema) error {
			_, _, err := NewSetParser(schema).ParseWithMeta("#alice @local set site " + unknownFarKey + " 1\n")
			return err
		}, "unknown field: " + unknownFarKey + containerKeys},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.parse(validKeysSchema())
			require.Error(t, err)
			assert.True(t, strings.HasSuffix(err.Error(), tc.want), "refusal = %q, want it to end with %q", err, tc.want)
		})
	}
}

// TestUnknownKeyValidKeysAreBounded proves the list is bounded and says when
// it is cut. Method: a block of exactly the bound and one of a key more, their
// keys given in reverse order beside a ze:hidden key that sorts first; the whole
// hint is compared.
//
// VALIDATES: a block at the bound lists every key, a larger one lists the first
// keys in alphabetical order with the total, a ze:hidden key counts toward
// neither the bound nor the total, and the schema's own order stays as it was.
// PREVENTS: a list cut in silence, read as everything the block accepts, a
// total that counts a key the list leaves out, and a hint that reorders the
// schema.
func TestUnknownKeyValidKeysAreBounded(t *testing.T) {
	names := make([]string, 0, validKeysShownMax+1)
	for i := range validKeysShownMax + 1 {
		names = append(names, fmt.Sprintf("key-%02d", i))
	}
	shown := strings.Join(names[:validKeysShownMax], ", ")
	block := func(names []string) *ContainerNode {
		fields := []FieldDef{Field("hidden", hiddenLeaf())}
		for _, name := range slices.Backward(names) {
			fields = append(fields, Field(name, Leaf(TypeString)))
		}
		return Container(fields...)
	}

	atBound := block(names[:validKeysShownMax])
	assert.Equal(t, " (valid keys: "+shown+")", UnknownKeywordHint(unknownFarKey, atBound))

	overBound := block(names)
	before := slices.Clone(overBound.Children())
	assert.Equal(t, fmt.Sprintf(" (first %d of %d valid keys: %s)", validKeysShownMax, validKeysShownMax+1, shown),
		UnknownKeywordHint(unknownFarKey, overBound))
	assert.Equal(t, before, overBound.Children(), "the hint reordered the schema's keys")
}

// TestUnknownKeyWithABetterAnswerListsNoKeys proves the list is the last
// answer: a key with one answer of its own keeps that answer alone. Method:
// one key of each kind through KeywordHint, beside valid keys the list would
// name.
//
// VALIDATES: a retired keyword, a compiled-out plugin's root and a near miss
// carry no list of valid keys, a near miss of a ze:hidden key names that key,
// and a block with no key to list adds nothing.
// PREVENTS: the one replacement an operator needs buried in a list of keys, a
// typo of a documented hidden block (redistribute) that never names it, and an
// empty list printed as an answer.
func TestUnknownKeyWithABetterAnswerListsNoKeys(t *testing.T) {
	block := Container(
		Field("router-id", Leaf(TypeString)),
		Field("system", Leaf(TypeString)),
		Field("redistribute", hiddenLeaf()),
	)
	for _, tc := range []struct {
		name    string
		keyword string
		want    string
	}{
		{"retired", "certificate-fingerprint", "certificate-fingerprint is retired: write "},
		{"compiled out", "mrt", "fix: rebuild ze with build tag ze_bgp"},
		{"near miss", "router-idd", "(did you mean router-id?)"},
		{"near miss of a hidden key", "redistribut", "(did you mean redistribute?)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hint := KeywordHint(nil, tc.keyword, block)
			assert.Contains(t, hint, tc.want)
			assert.NotContains(t, hint, "valid keys")
		})
	}
	assert.Empty(t, UnknownKeywordHint(unknownFarKey, nil))
	assert.Empty(t, UnknownKeywordHint(unknownFarKey, Container()))
	assert.Empty(t, UnknownKeywordHint(unknownFarKey, Container(Field("internal", hiddenLeaf()))))
}
