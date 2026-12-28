// Design: docs/architecture/config/tokenizer.md -- template placeholders
// Related: template_text_test.go -- the schema, the values and the refusal check these tests share

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// templateRowSchema holds lists whose one-line entry reaches each template rule
// by one path only: the marked leaf stands before the last child, where the
// value is assigned by position, or it is the last child, which a bracket list
// reaches without that assignment.
func templateRowSchema() *Schema {
	once := func() *LeafNode { return &LeafNode{Type: TypeString, Ephemeral: true} }
	source := func() *LeafNode { return &LeafNode{Type: TypeString, ConfigTemplate: true} }
	onceFirst := List(TypeString, Field("once", once()), Field("note", Leaf(TypeString)))
	onceFirst.KeyName = "name"
	onceLast := List(TypeString, Field("note", Leaf(TypeString)), Field("once", once()))
	onceLast.KeyName = "name"
	sourceFirst := List(TypeString, Field("source", source()), Field("note", Leaf(TypeString)))
	sourceFirst.KeyName = "name"
	sourceLast := List(TypeString, Field("note", Leaf(TypeString)), Field("source", source()))
	sourceLast.KeyName = "name"
	tagged := List(TypeString, Field("note", Leaf(TypeString)), Field("tags", &ValueOrArrayNode{Type: TypeString}))
	tagged.KeyName = "name"

	schema := NewSchema()
	schema.Define("once-first", onceFirst)
	schema.Define("once-last", onceLast)
	schema.Define("source-first", sourceFirst)
	schema.Define("source-last", sourceLast)
	schema.Define("tagged", tagged)
	schema.Define("box", Container(
		Field("once-tags", &BracketLeafListNode{Type: TypeString, Ephemeral: true}),
		Field("once-path", &ValueOrArrayNode{Type: TypeString, Ephemeral: true}),
	))
	return schema
}

// VALIDATES: a template that gives a device nothing to run is refused, whether
// it holds no statement or only deactivated ones.
// PREVENTS: a commit that gives every device of a group an empty configuration.
// MUTATION: drop the first pruneTreeEmpty check of CheckTemplateSource (a text
// of blanks is reported as deactivated), or the second one (the deactivated
// texts pass).
func TestTemplateWithNothingToRunRefused(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{"", "\n", " \t\r\n", "# only a comment", "# one\n\n# two\n"} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "the template is empty", "%q", source)
	}
	for _, source := range []string{
		"inactive: system { host a; }",
		"# a comment\ninactive: peer a { }",
		"inactive: system { host a; }\ninactive: peer a { }",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "every statement of the template is deactivated", source)
	}
	require.NoError(t, CheckTemplateSource("inactive: peer a { } system { host b; }", schema))
}

// VALIDATES: `\{{` inside quotes is the text `{{`, at the check, at the render
// and in the configuration the device reads back, beside a real placeholder
// too. In a hub configuration the source is itself quoted, so it is `\\{{`.
// PREVENTS: a command that holds braces, such as a docker healthcheck, that no
// template can carry.
// MUTATION: drop the atEscapedPlaceholder branch of readString (the third brace
// of `\{{{{.Group}}}}` then opens a placeholder with no end).
func TestTemplateLiteralBraces(t *testing.T) {
	schema := templateTestSchema()
	const command = `docker inspect -f '{{.State.Running}}' web`
	render := func(source string) *Tree {
		t.Helper()
		require.NoError(t, CheckTemplateSource(source, schema), source)
		text, err := RenderTemplate(source, schema, templateTestValues("x"))
		require.NoError(t, err, source)
		tree, err := NewParser(schema).Parse(text)
		require.NoError(t, err, text)
		return tree.GetContainer("system")
	}
	system := render(`system { contact "docker inspect -f '\{{.State.Running}}' web"; host "\{{{{.Group}}}}"; domain '\{{.Group}}'; }`)
	for name, want := range map[string]string{"contact": command, "host": "{{west}}", "domain": "{{.Group}}"} {
		value, _ := system.Get(name)
		require.Equal(t, want, value, name)
	}

	hub, err := NewParser(schema).Parse(`bus { hub { template edge {
		source "system { contact \"docker inspect -f '\\{{.State.Running}}' web\"; }"; } } }`)
	require.NoError(t, err)
	require.Empty(t, CheckTemplateSources(hub, schema))
	source, set := hub.GetContainer("bus").GetContainer("hub").GetList("template")["edge"].Get("source")
	require.True(t, set)
	contact, _ := render(source).Get("contact")
	require.Equal(t, command, contact)

	bare := "system {\ncontact \"" + command + "\"; }"
	refusal := requireTemplateRefusal(t, CheckTemplateSource(bare, schema), bare)
	require.Contains(t, refusal.Error(), `write \{{.`)
	require.Contains(t, refusal.Error(), `that is \\{{`)
}

// VALIDATES: a value that holds the text `{{` and no placeholder is judged when
// the template is checked.
// PREVENTS: a wrong value that the commit accepts and each device then fails on.
// MUTATION: make awaitsValue look for placeholderOpen, or drop the NUL refusal
// of CheckTemplateSource.
func TestTemplateLiteralBracesAreJudged(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{
		"system {\nport \"\\{{\"; }",
		"system {\nmode \"\\{{.Group}}\"; }",
		"\nuser \"\\{{.Group}}\" { }",
		"\npeer a x \"\\{{.Group}}\";",
		"system {\nport \"\x00\"; }",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", "%q", source)
	}
}

// VALIDATES: a schema stamp in a template does not reach the device, wherever
// the printer would put it on line 1, and the other comments do.
// PREVENTS: a device that reads its configuration as written by another release.
// MUTATION: serialize the tree without withoutSchemaStamp (the first two texts
// then start with a blank line), or drop the loop after it (the third keeps the
// stamp).
func TestTemplateSchemaStampLeftOut(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{
		"# ze-schema: 26.41.31\n# site edge\nsystem { host a; }",
		"# ze-schema: 26.41.31\n\n# site edge\nsystem { host a; }",
		"\n# ze-schema: 26.41.31\n# site edge\nsystem { host a; }",
	} {
		require.NoError(t, CheckTemplateSource(source, schema), "%q", source)
		text, err := RenderTemplate(source, schema, templateTestValues("x"))
		require.NoError(t, err, "%q", source)
		require.NotContains(t, text, "ze-schema", "%q", source)
		require.True(t, strings.HasPrefix(text, "# site edge\n"), "%q renders:\n%s", source, text)
	}
}

// VALIDATES: a placeholder in the bracket list of a one-line entry is refused
// where the last child keeps the list as one text, and is a member where that
// child is a leaf-list.
// PREVENTS: a label that adds a word to such a text.
// MUTATION: make refuseInlineArray answer nil (peer is accepted), or drop its
// isInlineLeafListChild branch (tagged is refused).
func TestTemplatePlaceholderInRowArray(t *testing.T) {
	const refused = "\npeer a x [ {{.Group}} ];"
	refusal := requireTemplateRefusal(t, CheckTemplateSource(refused, templateTestSchema()), refused)
	require.Contains(t, refusal.Error(), "line 2 of the template: a placeholder is in a one-line entry of peer")

	schema := templateRowSchema()
	const accepted = "tagged a x [ {{.Group}} b ];"
	require.NoError(t, CheckTemplateSource(accepted, schema))
	text, err := RenderTemplate(accepted, schema, templateTestValues("x"))
	require.NoError(t, err)
	tree, err := NewParser(schema).Parse(text)
	require.NoError(t, err, text)
	require.Equal(t, []string{"west", "b"}, tree.GetList("tagged")["a"].GetSlice("tags"))
}

// VALIDATES: AC-22 in a one-line list entry, which assigns its values without
// parseNode: a leaf Ze never prints and a nested template are refused at each
// position.
// PREVENTS: a render that drops a value the template holds.
// MUTATION: drop the refuseTemplateNode call of inlineSlotText (the two -first
// lists are accepted), or the one of setInlineLastChild (the two -last lists).
func TestTemplateRowLeafRefused(t *testing.T) {
	schema := templateRowSchema()
	for _, tc := range []struct{ source, want string }{
		{"\nonce-first a hunter2;", "once cannot stand in a template"},
		{"\nonce-last a x [ hunter2 ];", "once cannot stand in a template"},
		{"\nsource-first a hunter2;", "source holds a template"},
		{"\nsource-last a x [ hunter2 ];", "source holds a template"},
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(tc.source, schema), tc.source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", tc.source)
		require.Contains(t, refusal.Error(), tc.want, tc.source)
		require.NotContains(t, refusal.Error(), hiddenWord, tc.source)
	}
}

// VALIDATES: AC-22 for both kinds of leaf-list, active and deactivated.
// PREVENTS: a leaf-list that the printer leaves out of the configuration.
// MUTATION: drop the BracketLeafListNode case of isEphemeralNode (once-tags is
// accepted), or the ValueOrArrayNode case (once-path is accepted).
func TestTemplateEphemeralLeafListRefused(t *testing.T) {
	schema := templateRowSchema()
	for _, tc := range []struct{ source, name string }{
		{"box {\nonce-tags [ hunter2 ]; }", "once-tags"},
		{"box {\ninactive: once-tags [ hunter2 ]; }", "once-tags"},
		{"box {\nonce-path hunter2; }", "once-path"},
		{"box {\ninactive: once-path hunter2; }", "once-path"},
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(tc.source, schema), tc.source)
		require.Contains(t, refusal.Error(), "line 2 of the template: "+tc.name+" cannot stand in a template", tc.source)
		require.NotContains(t, refusal.Error(), hiddenWord, tc.source)
	}
}

// VALIDATES: AC-16 for a secret in the key of a list entry, as the whole key
// and as the second of two key leaves: each render writes the text the template
// holds.
// PREVENTS: a list entry whose key changes at each read.
// MUTATION: make parseList store the decoded key (vault), or drop the
// SetStoredSecret call of decodeSecretLeaf (door gets a new salt each time).
func TestTemplateSecretListKeyRendersTheSame(t *testing.T) {
	vault := List(TypeString, Field("note", Leaf(TypeString)))
	vault.KeyName = "token"
	vault.KeyLeaf = &LeafNode{Type: TypeString, Sensitive: true}
	door := List(TypeString, Field("name", Leaf(TypeString)),
		Field("token", &LeafNode{Type: TypeString, Sensitive: true}), Field("note", Leaf(TypeString)))
	door.KeyName = "name token"
	schema := NewSchema()
	schema.Define("vault", vault)
	schema.Define("door", door)

	encoded := encodedTestSecret(t)
	source := "vault \"" + encoded + "\" { note {{.Group}}; }\ndoor a { token \"" + encoded + "\"; note b; }"
	require.NoError(t, CheckTemplateSource(source, schema))
	first, err := RenderTemplate(source, schema, templateTestValues("x"))
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(first, encoded), first)
	second, err := RenderTemplate(source, schema, templateTestValues("x"))
	require.NoError(t, err)
	require.Equal(t, first, second)

	tree, err := NewParser(schema).Parse(first)
	require.NoError(t, err, first)
	require.NotNil(t, tree.GetList("vault")[encoded], first)
}
