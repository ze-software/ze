package config

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const testRuleCodec = "test-rule"

var registerRule = sync.OnceFunc(func() {
	RegisterRowCodec(testRuleCodec, parseRuleRow, formatRuleRow)
})

func parseRuleRow(_ string, words []string) (*Tree, error) {
	if len(words) < 4 || words[1] != "[" || words[len(words)-1] != "]" {
		return nil, errors.New("expected action [ ports ]")
	}
	entry := NewTree()
	entry.Set("action", words[0])
	entry.SetSlice("port", words[2:len(words)-1])
	return entry, nil
}

func formatRuleRow(_ string, entry *Tree) ([]string, error) {
	action, ok := entry.Get("action")
	if !ok {
		return nil, errors.New("no action")
	}
	words := append([]string{action, "["}, entry.GetSlice("port")...)
	return append(words, "]"), nil
}

func rowSchema(t *testing.T, codec string) *Schema {
	t.Helper()
	var builder schemaBuilder
	entry := &model.Node{
		Kind: model.NodeList,
		Name: "rule",
		List: &model.List{Key: "name"},
		Children: []*model.Node{
			{Kind: model.NodeLeaf, Name: "name", Type: &model.Type{Kind: model.TypeString}},
			{Kind: model.NodeLeaf, Name: "action", Type: &model.Type{Kind: model.TypeString}},
			{Kind: model.NodeLeafList, Name: "port", Type: &model.Type{Kind: model.TypeUint16}},
		},
		Extensions: []model.Extension{
			{Name: model.QualifiedName{Module: "ze-extensions", Local: "ordered"}},
			{Name: model.QualifiedName{Module: "ze-extensions", Local: "row-codec"}, Argument: codec},
		},
	}
	node := builder.yangToList(yang.NodeCursor(entry), "policy/rule")
	require.NoError(t, builder.err())
	schema := NewSchema()
	schema.Define("policy", Container(Field("rule", node)))
	return schema
}

// VALIDATES: A schema consumer can load a list without its compact syntax
// provider, but the parser refuses inline use and names the missing codec.
// PREVENTS: Silently reading a custom row as ordinary positional fields.
func TestRowCodecUnavailable(t *testing.T) {
	schema := rowSchema(t, "unavailable-rule")
	_, err := NewParser(schema).Parse("policy { rule web accept 443 }")
	require.ErrorContains(t, err, "unavailable-rule")
	_, err = NewParser(schema).Parse("policy { rule web { action accept; port 443 } }")
	require.NoError(t, err)
}

// VALIDATES: A compact line carries individual typed values and preserves
// quoted words, brackets and duplicate keys across the screen, file and set forms.
// PREVENTS: Joining the operands into one string, dropping a second row or
// rendering the provider's field names instead of its compact syntax.
func TestRowCodecRoundTrip(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
	const row = `web "allow once" [ 80 443 ]`
	const single = "policy rule " + row + "\n"
	tree, err := NewParser(schema).Parse(single)
	require.NoError(t, err)
	entry := tree.GetContainer("policy").GetList("rule")["web"]
	action, ok := entry.Get("action")
	require.True(t, ok)
	require.Equal(t, "allow once", action)
	require.Equal(t, []string{"80", "443"}, entry.GetSlice("port"))
	require.Equal(t, single, FormScreen.Serialize(tree, schema))
	require.Contains(t, SerializeBlame(tree, NewMetaTree(), schema), "rule "+row)
	require.Contains(t, FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true}), "rule "+row)
	require.Equal(t, "policy {\n\trule {\n\t\t"+row+"\n\t}\n}\n", FormFile.Serialize(tree, schema))

	const grouped = "policy {\n\trule {\n\t\t" + row + "\n\t\tweb deny [ 8080 ]\n\t}\n}\n"
	tree, err = NewParser(schema).Parse(grouped)
	require.NoError(t, err)
	require.Len(t, tree.GetContainer("policy").GetList("rule"), 2)
	require.Equal(t, grouped, FormScreen.Serialize(tree, schema))
	require.Equal(t, grouped, FormFile.Serialize(tree, schema))
	for _, text := range []string{
		SerializeBlame(tree, NewMetaTree(), schema),
		FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true}),
		FormFile.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true}),
	} {
		require.Contains(t, text, row)
		require.Contains(t, text, "web deny [ 8080 ]")
	}
	lines := SerializeSet(tree, schema)
	require.Contains(t, lines, "set policy rule web port")
	again, err := NewSetParser(schema).Parse(lines)
	require.NoError(t, err)
	require.Equal(t, grouped, FormFile.Serialize(again, schema))
}

// VALIDATES: Both the row grammar and the declared member type apply. An
// incomplete edit and a disabled value are saved in full by name.
// PREVENTS: Losing part of an edit or bypassing the YANG member restrictions.
func TestRowCodecRefusals(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
	for _, input := range []string{
		`policy { rule web "allow [ 443 ]" }`,
		`policy { rule web allow "[" 443 "]" }`,
		"policy { rule web allow [ 70000 ] }",
		"policy { rule web allow [ 80 }",
		"policy { rule web allow [ 80 ] trailing }",
	} {
		_, err := NewParser(schema).Parse(input)
		require.Error(t, err, input)
	}
	for _, item := range []string{"", "port 443", "action allow", "action deny; inactive: port 22"} {
		tree, err := NewParser(schema).Parse("policy { rule web { " + item + " } }")
		require.NoError(t, err)
		for _, form := range []Form{FormFile, FormScreen} {
			text := form.Serialize(tree, schema)
			require.Contains(t, text, "rule web {")
			again, err := NewParser(schema).Parse(text)
			require.NoError(t, err)
			require.Equal(t, text, form.Serialize(again, schema))
			require.True(t, SubtreesEqual(tree, again, schema.root))
		}
	}
}

// VALIDATES: Only a sequence declaration permits two active rows for one
// key, including a list whose sole field happens to be named content.
// PREVENTS: Turning a field name into an implicit permission to repeat a key.
func TestRowCodecRepeatedKeyNeedsSequence(t *testing.T) {
	schema := NewSchema()
	list := List(TypeString, Field("content", Leaf(TypeString)))
	list.KeyName = "name"
	schema.Define("policy", Container(Field("rule", list)))
	const input = "policy { rule web first; rule web second }"
	_, err := NewParser(schema).Parse(input)
	require.ErrorContains(t, err, "duplicate list key")
	list.Ordered = true
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	require.Len(t, tree.GetContainer("policy").GetList("rule"), 2)
}

// VALIDATES: The extension applies only to standard lists with one key.
// PREVENTS: Declaring a row grammar on a node that cannot ever call it.
func TestRowCodecSchema(t *testing.T) {
	ext := model.Extension{
		Name:     model.QualifiedName{Module: "ze-extensions", Local: "row-codec"},
		Argument: testRuleCodec,
	}
	for _, node := range []*model.Node{
		{Kind: model.NodeContainer, Extensions: []model.Extension{ext}},
		{Kind: model.NodeList, Extensions: []model.Extension{ext}},
		{Kind: model.NodeList, List: &model.List{Key: "name owner"}, Extensions: []model.Extension{ext}},
		{Kind: model.NodeList, List: &model.List{Key: "name"}, Extensions: []model.Extension{ext, ext}},
	} {
		var builder schemaBuilder
		builder.yangToNode(yang.NodeCursor(node), "policy/rule")
		require.ErrorContains(t, builder.err(), "ze:row-codec")
	}
}
