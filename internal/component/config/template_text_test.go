// Design: docs/architecture/config/tokenizer.md -- template placeholders
// Related: template_text.go -- the check and the render of a whole template

package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/pkg/fleet"
)

// hiddenWord stands for a part of a secret. No refusal of a template can print it.
const hiddenWord = "hunter2"

// templateTestSchema holds one node of each kind a template can meet.
func templateTestSchema() *Schema {
	registerRule()
	peer := List(TypeString, Field("remote", Leaf(TypeString)), Field("weight", Leaf(TypeUint16)))
	peer.KeyName = "name"
	link := List(TypeString, Field("address", Leaf(TypeString)), Field("zone", Leaf(TypeString)))
	link.KeyName = "address zone"
	user := List(TypeUint16, Field("weight", Leaf(TypeUint16)))
	user.KeyName = "id"
	account := List(TypeString, Field("first", Leaf(TypeString)), Field("token", &LeafNode{Type: TypeString, Sensitive: true}))
	account.KeyName = "name"
	rule := List(TypeString, Field("action", Leaf(TypeString)), Field("port", &ValueOrArrayNode{Type: TypeUint16}))
	rule.KeyName = "name"
	rule.RowCodec = testRuleCodec
	template := List(TypeString, Field("source", &LeafNode{Type: TypeString, ConfigTemplate: true}))
	template.KeyName = "name"

	schema := NewSchema()
	schema.Define("system", Container(
		Field("host", Leaf(TypeString)),
		Field("domain", Leaf(TypeString)),
		Field("contact", Leaf(TypeString)),
		Field("mode", &LeafNode{Type: TypeString, Enums: []string{"fast", "slow"}}),
		Field("port", Leaf(TypeUint16)),
		Field("flag", Leaf(TypeEmpty)),
		Field("token", &LeafNode{Type: TypeString, Sensitive: true}),
		Field("password", &LeafNode{Type: TypeString, Bcrypt: true}),
		Field("plaintext-password", &LeafNode{Type: TypeString, Sensitive: true, Ephemeral: true}),
		Field("dns", &BracketLeafListNode{Type: TypeString}),
		Field("path", &ValueOrArrayNode{Type: TypeString, Ordered: true}),
	))
	schema.Define("peer", peer)
	schema.Define("link", link)
	schema.Define("user", user)
	schema.Define("account", account)
	schema.Define("rule", rule)
	schema.Define("words", Flex(Field("limit", Leaf(TypeUint16))))
	schema.Define("free", Freeform())
	schema.Define("route", InlineList(TypeUint16, Field("metric", Leaf(TypeUint16)), Field("key", &LeafNode{Type: TypeString, Sensitive: true})))
	schema.Define("bus", Container(Field("hub", Container(Field("template", template)))))
	return schema
}

func templateTestValues(site string) TemplateValues {
	return TemplateValues{DeviceName: "edge-01", Group: "west", Labels: map[string]string{"site": site}}
}

func encodedTestSecret(t *testing.T) string {
	t.Helper()
	encoded, err := secret.Encode("a-test-value")
	require.NoError(t, err)
	return encoded
}

// requireTemplateRefusal answers the refusal err is, after the checks that
// every refusal of a template owes.
func requireTemplateRefusal(t *testing.T, err error, source string) *TemplateRefusal {
	t.Helper()
	require.Error(t, err, source)
	refusal, ok := errors.AsType[*TemplateRefusal](err)
	require.True(t, ok, "%T for %s", err, source)
	_, holdsLine := errors.AsType[*LineError](err)
	require.False(t, holdsLine, "the line of the template would read as a line of the configuration file")
	require.Contains(t, err.Error(), "fix: ")
	return refusal
}

// VALIDATES: AC-2 and AC-3. A placeholder is a part of the bare word, the
// quoted string, the list key or the list member that holds it.
// PREVENTS: a placeholder read as braces, or a value split into two words.
func TestTemplatePlaceholderToken(t *testing.T) {
	schema := templateTestSchema()
	source := `# {{.DeviceName}} stays in a comment
system {
	host edge-{{.Labels.site}}-1;
	domain "{{.DeviceName}} of {{.Group}}";
	dns [ ns-{{.Labels.site}} "{{.Group}}" ];
	path {{.Group}};
}
peer {{.DeviceName}} { remote {{.Labels.site}}; }
`
	require.NoError(t, CheckTemplateSource(source, schema))
	text, err := RenderTemplate(source, schema, templateTestValues("london"))
	require.NoError(t, err)
	require.Contains(t, text, "# {{.DeviceName}} stays in a comment")

	tree, err := NewParser(schema).Parse(text)
	require.NoError(t, err)
	system := tree.GetContainer("system")
	host, _ := system.Get("host")
	require.Equal(t, "edge-london-1", host)
	domain, _ := system.Get("domain")
	require.Equal(t, "edge-01 of west", domain)
	require.Equal(t, []string{"ns-london", "west"}, system.GetSlice("dns"))
	require.Equal(t, []string{"west"}, system.GetSlice("path"))
	remote, _ := tree.GetList("peer")["edge-01"].Get("remote")
	require.Equal(t, "london", remote)
}

// VALIDATES: with the option off, a text with braces gives the tokens, the
// values and the refusals it gave before templates existed.
// PREVENTS: a template rule that reaches the parse of a configuration.
func TestTemplateOptionOffChangesNothing(t *testing.T) {
	var kinds, values []string
	for _, tok := range newTokenizer(`host {{.DeviceName}} "{{.Group}}"`).all() {
		kinds = append(kinds, tok.kind.String())
		values = append(values, tok.value)
		require.Empty(t, tok.written)
	}
	require.Equal(t, []string{
		"WORD", "LBRACE", "LBRACE", "WORD", "SEMICOLON", "RBRACE", "RBRACE", "STRING", "SEMICOLON", "EOF",
	}, kinds)
	require.Equal(t, []string{"host", "{", "{", ".DeviceName", ";", "}", "}", "{{.Group}}", ";", ""}, values)

	schema := templateTestSchema()
	tree, err := NewParser(schema).Parse(`system { host "{{.DeviceName}}"; plaintext-password clear; }`)
	require.NoError(t, err)
	host, _ := tree.GetContainer("system").Get("host")
	require.Equal(t, "{{.DeviceName}}", host)

	for _, tc := range []struct{ text, want string }{
		{`system { host {{.DeviceName}}; }`, "line 1: expected value for host, got LBRACE"},
		{`system { hunter2 x; }`, "line 1: unknown field in system: hunter2"},
		{`hunter2 x;`, "line 1: unknown top-level keyword: hunter2"},
		{`peer a { hunter2 x; }`, "line 1: unknown field in peer: hunter2"},
		{`peer hunter2 { } peer hunter2 { }`, "line 1: duplicate list key for peer: hunter2"},
		{`user hunter2 { }`, "hunter2"},
		{`link hunter2 { address other; }`, "the entry is written under hunter2 and its address leaf says other"},
		{`system { flag hunter2; }`, `got "hunter2"`},
		{`system { port hunter2; }`, "hunter2"},
		{`system { path [ hunter2 hunter2 ]; inactive: path hunter2; }`, `line 1: deactivate member path hunter2: cannot deactivate "hunter2" in path: it appears 2 times`},
		{`system { path [ hunter2 ]; } system { path hunter2; inactive: path hunter2; }`, `system: path: deactivated member "hunter2" is listed 2 times`},
		{`words { hunter2 1; }`, "line 1: unknown field in words: hunter2"},
		{`route hunter2 metric 1;`, "line 1: invalid key for route: "},
		{`route 1 metric hunter2;`, "hunter2"},
	} {
		_, err := NewParser(schema).Parse(tc.text)
		require.ErrorContains(t, err, tc.want, tc.text)
	}
}

// VALIDATES: AC-19. A placeholder where a statement name must stand, and a
// placeholder Ze does not know, are refused with the line and the fix.
// PREVENTS: a device value that names a statement.
func TestTemplatePlaceholderStatementNameRefused(t *testing.T) {
	schema := templateTestSchema()
	const isName = "a placeholder is where the name of a statement must be"
	const isUnknown = "this placeholder is not one that Ze knows"
	for _, tc := range []struct{ source, problem, fix string }{
		{"\n{{.Group}} { }", isName, "write the name of the statement"},
		{"\ninactive: {{.Group}} { }", isName, "write the name of the statement"},
		{"system {\n{{.Group}} x; }", isName, "write the name of the statement"},
		{"system {\nho{{.Group}} x; }", isName, "write the name of the statement"},
		{"system {\ninactive: {{.Group}} x; }", isName, "write the name of the statement"},
		{"peer a {\n{{.Group}} x; }", isName, "write the name of the statement"},
		{"words {\n{{.Group}} 1; }", isName, "write the name of the statement"},
		{"system {\nhost {{.Hostname}}; }", isUnknown, "{{.DeviceName}}, {{.Group}}"},
		{"system {\nhost \"{{ .Group }}\"; }", isUnknown, "write {{.Group}}"},
		{"system {\nhost {{.devicename}}; }", isUnknown, "write {{.DeviceName}}"},
		{"system {\nhost {{.Labels.Site}}; }", isUnknown, "{{.Labels.site}}"},
		{"system {\nhost {{.Labels.}}; }", isUnknown, "{{.Labels.site}}"},
		{"system {\nhost {{.Group}; }", "no closing }}", "{{.DeviceName}}"},
		{"system {\nhost \"{{.Group\n}}\"; }", "no closing }}", "{{.DeviceName}}"},
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(tc.source, schema), tc.source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", tc.source)
		require.Contains(t, refusal.Error(), tc.problem, tc.source)
		require.Contains(t, refusal.Error(), tc.fix, tc.source)
		line, named := refusal.Line()
		require.True(t, named, tc.source)
		require.Equal(t, 2, line, tc.source)
	}
}

// VALIDATES: AC-19. A statement the hub does not know, and a wrong literal
// value, are refused when the template is checked.
// PREVENTS: a template accepted at commit that no device can use.
func TestTemplateWrongTextRefused(t *testing.T) {
	schema := templateTestSchema()
	for _, tc := range []struct{ source, want string }{
		{"\nnetflow { }", "not a setting that this hub knows at the top level"},
		{"system {\nhots x; }", "not a setting that this hub knows in system"},
		{"system {\nmode quick; }", "fast"},
		{"system {\nport 70000; }", "port"},
		{"system {\nhost a b; }", "expected ';' after host value"},
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(tc.source, schema), tc.source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", tc.source)
		require.Contains(t, refusal.Error(), tc.want, tc.source)
	}
	_ = requireTemplateRefusal(t, CheckTemplateSource("system { host x;", schema), "block left open")
}

// VALIDATES: AC-15. The value of a label is whole in the one leaf that names
// it, whatever bytes it holds, as a leaf, inside a string and as a list key.
// PREVENTS: a label that adds a statement to the configuration of a device.
func TestTemplateValueCannotAddStatement(t *testing.T) {
	schema := templateTestSchema()
	const source = `system { host {{.Labels.site}}; domain "x-{{.Labels.site}}"; dns [ a {{.Labels.site}} ]; } peer {{.Labels.site}} { remote r; }`
	require.NoError(t, CheckTemplateSource(source, schema))
	for _, value := range []string{
		`a"b`, `it's`, "a;b", "a b", "a}b", "{", "}", "[", "]", "[ a b ]", "( a )", "#a", `a\`, `\"`, "$9$x",
		"x; contact evil", `x"; contact "evil`, "x } system { contact evil }", "x\ncontact evil", "x\r\ncontact evil",
		"{{.Group}}", "remote", "peer", "default", "true",
	} {
		text, err := RenderTemplate(source, schema, templateTestValues(value))
		require.NoError(t, err, "%q", value)
		tree, err := NewParser(schema).Parse(text)
		require.NoError(t, err, "%q renders:\n%s", value, text)
		system := tree.GetContainer("system")
		host, _ := system.Get("host")
		require.Equal(t, value, host)
		domain, _ := system.Get("domain")
		require.Equal(t, "x-"+value, domain)
		require.Equal(t, []string{"a", value}, system.GetSlice("dns"))
		_, added := system.Get("contact")
		require.False(t, added, "%q added a statement:\n%s", value, text)
		peers := tree.GetListOrdered("peer")
		require.Len(t, peers, 1, "%q", value)
		require.Equal(t, value, peers[0].Key)
		remote, _ := peers[0].Value.Get("remote")
		require.Equal(t, "r", remote)
	}
}

// VALIDATES: AC-15. A label that holds Ze's mark of a deactivated value cannot
// deactivate a member of a list or an entry, and a template can write the mark.
// PREVENTS: a label that turns off a part of a device's configuration.
func TestTemplateValueCannotDeactivate(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{
		"system { path [ a {{.Labels.site}} ]; }",
		"system { path {{.Labels.site}}; }",
		"system { dns [ {{.Labels.site}} ]; }",
	} {
		require.NoError(t, CheckTemplateSource(source, schema))
		_, err := RenderTemplate(source, schema, templateTestValues("inactive:a"))
		refusal := requireTemplateRefusal(t, err, source)
		require.Contains(t, refusal.Error(), "the mark of a deactivated value")
	}
	_, err := RenderTemplate("peer {{.Labels.site}} { }", schema, templateTestValues("inactive:"))
	_ = requireTemplateRefusal(t, err, "key")

	text, err := RenderTemplate("system { path [ b inactive:{{.Labels.site}} ]; }", schema, templateTestValues("a"))
	require.NoError(t, err)
	tree, err := NewParser(schema).Parse(text)
	require.NoError(t, err)
	_, inactive := tree.GetContainer("system").MultiValueMemberState("path", "a")
	require.True(t, inactive, text)
}

// VALIDATES: AC-16. A template with an encoded secret renders to the same
// bytes each time; a clear secret or a placeholder in it is refused with the
// leaf and `ze secret encode`.
// PREVENTS: a configuration that changes at each read.
func TestTemplateClearSecretRefused(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	source := "system { host {{.DeviceName}}; token \"" + encoded + "\"; }\naccount amy a \"" + encoded + "\";"
	require.NoError(t, CheckTemplateSource(source, schema))
	first, err := RenderTemplate(source, schema, templateTestValues("x"))
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(first, encoded))
	second, err := RenderTemplate(source, schema, templateTestValues("x"))
	require.NoError(t, err)
	require.Equal(t, first, second)

	for _, source := range []string{
		"system {\ntoken hunter2; }",
		"system {\ninactive: token hunter2; }",
		"system {\ntoken {{.Labels.site}}; }",
		"system {\ntoken \"hunter2{{.Labels.site}}\"; }",
		"system {\ntoken \"$9$\"; }",
		"\naccount amy a hunter2;",
		"\naccount amy a {{.Labels.site}};",
		"\nroute 1 key hunter2;",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", source)
		require.NotContains(t, refusal.Error(), hiddenWord, source)
		if strings.Contains(source, "route") {
			require.Contains(t, refusal.Error(), "key", source)
		} else {
			require.Contains(t, refusal.Error(), "token", source)
		}
		require.Contains(t, refusal.Error(), "ze secret encode", source)
	}
}

// VALIDATES: AC-22. A ze:bcrypt leaf holds a hash and no placeholder.
// PREVENTS: a clear password sent to each device of a group.
func TestTemplateBcryptRefused(t *testing.T) {
	schema := templateTestSchema()
	hash, err := bcrypt.GenerateFromPassword([]byte("a-test-value"), bcrypt.MinCost)
	require.NoError(t, err)
	source := "system { password \"" + string(hash) + "\"; }"
	require.NoError(t, CheckTemplateSource(source, schema))
	text, err := RenderTemplate(source, schema, templateTestValues("x"))
	require.NoError(t, err)
	require.Contains(t, text, string(hash))

	for _, source := range []string{
		"system {\npassword hunter2; }",
		"system {\npassword {{.Labels.site}}; }",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "line 2 of the template: password ")
		require.Contains(t, refusal.Error(), "ze passwd")
		require.NotContains(t, refusal.Error(), hiddenWord)
	}
}

// VALIDATES: AC-22. A leaf that Ze never prints is refused, and so is a text
// the parser would leave out with a warning.
// PREVENTS: a render that drops a statement the template holds.
func TestTemplateEphemeralRefused(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{
		"system {\nplaintext-password hunter2; }",
		"system {\ninactive: plaintext-password hunter2; }",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "line 2 of the template: plaintext-password cannot stand in a template")
		require.Contains(t, refusal.Error(), "write password with the hash")
	}
	refusal := requireTemplateRefusal(t, CheckTemplateSource("free { a { b; } }", schema), "nested free block")
	require.Contains(t, refusal.Error(), "a statement of the template would be lost")
}

// VALIDATES: AC-22. A template inside a template is refused.
// PREVENTS: placeholders that two hubs would both read.
func TestTemplateNestedRefused(t *testing.T) {
	const source = "bus { hub { template inner {\nsource \"system { }\"; } } }"
	refusal := requireTemplateRefusal(t, CheckTemplateSource(source, templateTestSchema()), source)
	require.Contains(t, refusal.Error(), "line 2 of the template: source holds a template")
	require.Contains(t, refusal.Error(), "direct configuration")
}

// VALIDATES: a placeholder is refused where Ze keeps the words of a statement
// as one text, and accepted in the block form of a list with a row codec.
// PREVENTS: a label that adds a word to such a text.
func TestTemplatePlaceholderInRawTextRefused(t *testing.T) {
	schema := templateTestSchema()
	for _, source := range []string{
		"rule {{.Group}} allow [ 80 ];",
		"rule web {{.Group}} [ 80 ];",
		"rule web allow [ {{.Labels.site}} ];",
		"words {{.Group}};",
		"free { {{.Group}}; }",
		"route 1 metric {{.Labels.site}};",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.Contains(t, refusal.Error(), "a placeholder is in", source)
	}
	source := "rule {{.Group}} { action {{.Labels.site}}; port [ 80 ]; }"
	require.NoError(t, CheckTemplateSource(source, schema))
	text, err := RenderTemplate(source, schema, templateTestValues("allow"))
	require.NoError(t, err)
	tree, err := NewParser(schema).Parse(text)
	require.NoError(t, err)
	action, _ := tree.GetList("rule")["west"].Get("action")
	require.Equal(t, "allow", action)
}

// VALIDATES: AC-8. A render names the label the device does not have, and a
// value the schema refuses is refused for this device with no value printed.
// PREVENTS: an empty text in place of a label.
func TestTemplateRenderRefusals(t *testing.T) {
	schema := templateTestSchema()
	source := "system {\nhost {{.Labels.rack}}; }"
	require.NoError(t, CheckTemplateSource(source, schema))
	_, err := RenderTemplate(source, schema, templateTestValues("x"))
	refusal := requireTemplateRefusal(t, err, source)
	label, missing := refusal.MissingLabel()
	require.True(t, missing)
	require.Equal(t, "rack", label)
	require.Contains(t, refusal.Error(), "line 2 of the template: ")
	require.Contains(t, refusal.Error(), "add the label rack to the device")
	require.Contains(t, refusal.Error(), "or remove the placeholder from the template")
	require.Contains(t, refusal.Error(), "\nfix: set bus hub server <server> client edge-01 label rack value <value>")

	for _, source := range []string{
		"system {\nport {{.Labels.site}}; }",
		"system {\nmode {{.Labels.site}}; }",
		"\npeer a { weight {{.Labels.site}}; }",
		"\nuser {{.Labels.site}} { }",
	} {
		require.NoError(t, CheckTemplateSource(source, schema), source)
		_, err := RenderTemplate(source, schema, templateTestValues(hiddenWord))
		refusal := requireTemplateRefusal(t, err, source)
		_, missing := refusal.MissingLabel()
		require.False(t, missing, source)
		require.Contains(t, refusal.Error(), "line 2 of the template: ", source)
		require.Contains(t, refusal.Error(), "a label of the device", source)
		require.NotContains(t, refusal.Error(), hiddenWord, source)
	}
}

// VALIDATES: AC-25. No refusal of a template prints a word of its text: the
// word is put at each position of a valid template, in each spelling, and in
// the places whose refusals quote a word for a configuration.
// PREVENTS: a part of a secret in a log or on a screen.
func TestTemplateRefusalPrintsNoWord(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	base := strings.Fields(`system { host edge ; mode fast ; port 22 ; flag ; token "` + encoded + `" ;
		dns [ a b ] ; path [ a a ] ; } peer edge { remote x ; weight 5 ; } peer { west y 3 ; }
		link a { zone z ; } user 7 5 ; account amy a "` + encoded + `" ; rule web allow [ 80 ] ;
		rule ssh { action allow ; port [ 22 ] ; } words { limit 1 ; } free { a b ; } route 1 metric 2 ;`)
	require.NoError(t, CheckTemplateSource(strings.Join(base, " "), schema))

	refused := 0
	check := func(source string) {
		err := CheckTemplateSource(source, schema)
		if err == nil {
			return
		}
		refused++
		_ = requireTemplateRefusal(t, err, source)
		require.NotContains(t, err.Error(), hiddenWord, source)
	}
	for at := range base {
		before, after := strings.Join(base[:at], " "), strings.Join(base[at:], " ")
		without := strings.Join(base[at+1:], " ")
		for _, word := range []string{
			"hunter2", `"hunter2"`, "; hunter2", "hunter2 ;", "hunter2 {", "[ hunter2", "( hunter2 )", "{{hunter2}}",
			"{{.hunter2", `"hunter2`, "inactive: hunter2", "x{{.Group}}hunter2",
		} {
			check(before + " " + word + " " + after)
			check(before + " " + word + " " + without)
		}
	}
	require.Greater(t, refused, len(base)*6, "the positions are refused, so the loop judged their texts")

	for _, source := range []string{
		"system { contact a;hunter2 }",
		"peer hunter2 { } peer hunter2 { }",
		"peer hunter2 { weight 99999; }",
		"user hunter2 5;",
		"route hunter2 metric 1;",
		"route 1 metric hunter2;",
		"route 1 { } route 1 { hunter2 1; }",
		"link hunter2 { address other; }",
		"link other { address hunter2; }",
		"system { path [ hunter2 hunter2 ]; inactive: path hunter2; }",
		"system { path [ hunter2 inactive:hunter2 ]; }",
		"system { path [ hunter2 ]; } system { path hunter2; inactive: path hunter2; }",
		"free { hunter2 { a; } }",
	} {
		refusal := requireTemplateRefusal(t, CheckTemplateSource(source, schema), source)
		require.NotContains(t, refusal.Error(), hiddenWord, source)
	}
}

// VALIDATES: the bounds. A source has 1 byte to 64 KiB, and a rendered
// configuration at most what a device can send back (fleet.HeldConfigMax).
// PREVENTS: a configuration the hub hands out and cannot take back.
func TestTemplateBounds(t *testing.T) {
	schema := templateTestSchema()
	_ = requireTemplateRefusal(t, CheckTemplateSource("", schema), "empty")
	const statement = "system { host a; }\n#"
	longest := statement + strings.Repeat("x", TemplateSourceOctetsMax-len(statement))
	require.Len(t, longest, 64<<10)
	require.NoError(t, CheckTemplateSource(longest, schema))
	_ = requireTemplateRefusal(t, CheckTemplateSource(longest+"x", schema), "one byte too long")

	const source = "system { host {{.Labels.site}}; }"
	short, err := RenderTemplate(source, schema, templateTestValues("a"))
	require.NoError(t, err)
	fits := fleet.HeldConfigMax - len(short) + 1
	text, err := RenderTemplate(source, schema, templateTestValues(strings.Repeat("a", fits)))
	require.NoError(t, err)
	require.Len(t, text, fleet.HeldConfigMax)
	_, err = RenderTemplate(source, schema, templateTestValues(strings.Repeat("a", fits+1)))
	_ = requireTemplateRefusal(t, err, "one byte over the rendered bound")
}

// VALIDATES: each marked leaf of a configuration is checked, and its failure
// names the list entry that holds it.
// PREVENTS: one refused template that takes the whole hub block down.
func TestCheckTemplateSources(t *testing.T) {
	schema := templateTestSchema()
	tree, err := NewParser(schema).Parse(`system { host "not {{ a template"; } bus { hub {
		template good { source "system { host {{.DeviceName}}; }"; }
		template edge { source "system { hots x; }"; }
		template bare { }
		template last { source ""; }
	} }`)
	require.NoError(t, err)
	failures := CheckTemplateSources(tree, schema)
	require.Len(t, failures, 2)
	require.Equal(t, "bus/hub/template[edge]", failures[0].BlockPath)
	_ = requireTemplateRefusal(t, failures[0].Err, "edge")
	require.Equal(t, "bus/hub/template[last]", failures[1].BlockPath)
}

// VALIDATES: A-4. A statement of an external plugin's module is checked and
// rendered with the restrictions the module declares.
// PREVENTS: a template limited to the settings Ze is built with.
func TestTemplatePluginStatement(t *testing.T) {
	schema := joinedMonitorSchema(t)
	const source = "acme-monitor { interval 5; target {{.Labels.site}}; }"
	require.NoError(t, CheckTemplateSource(source, schema))
	text, err := RenderTemplate(source, schema, templateTestValues("probe-1"))
	require.NoError(t, err)
	require.Contains(t, text, "target probe-1")
	_, err = RenderTemplate(source, schema, templateTestValues("Bad"))
	_ = requireTemplateRefusal(t, err, "a value the module refuses")
	_ = requireTemplateRefusal(t, CheckTemplateSource("acme-monitor { interval 11; }", schema), "out of range")
	_ = requireTemplateRefusal(t, CheckTemplateSource(source, templateTestSchema()), "a schema without the module")
}

// VALIDATES: a label a placeholder can name is a label a device can have.
// PREVENTS: the pattern of the YANG leaf and isLabelKey drifting apart.
func TestTemplateLabelKeyMatchesTheSchema(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	node, err := schema.Lookup("bus/hub/server/client/label")
	require.NoError(t, err)
	label, ok := node.(*ListNode)
	require.True(t, ok)
	for _, key := range []string{
		"", "a", "site", "a-", "a1", "a-1-b", "-a", "1a", "A", "aB", "a_b", "a.b", "a b", "a\n", "\u00e9", "a\u00e9",
		strings.Repeat("a", labelKeyCharsMax), strings.Repeat("a", labelKeyCharsMax+1),
	} {
		accepted := ValidateListKey(label, []string{"label"}, key) == nil
		require.Equal(t, accepted, isLabelKey(key), "%q", key)
	}
}

// VALIDATES: ze:config-template and ze:no-override set their flag on the node
// they are for, and the schema build refuses them on any other.
// PREVENTS: a mark that is dropped without a word.
func TestTemplateExtensionsSchema(t *testing.T) {
	mark := func(name string) model.Extension {
		return model.Extension{Name: model.QualifiedName{Module: "ze-extensions", Local: name}}
	}
	syntax := mark("syntax")
	syntax.Argument = "multi-leaf"
	text := &model.Type{Kind: model.TypeString}
	number := &model.Type{Kind: model.TypeUint16}
	name := []*model.Node{{Kind: model.NodeLeaf, Name: "name", Type: text}}
	template, noOverride := mark("config-template"), mark("no-override")

	var builder schemaBuilder
	leaf, ok := builder.yangToNode(yang.NodeCursor(&model.Node{
		Kind: model.NodeLeaf, Name: "source", Type: text, Extensions: []model.Extension{template},
	}), "a/source").(*LeafNode)
	require.True(t, ok)
	require.True(t, leaf.ConfigTemplate)
	plain, ok := builder.yangToNode(yang.NodeCursor(&model.Node{Kind: model.NodeLeaf, Name: "source", Type: text}), "a/source").(*LeafNode)
	require.True(t, ok)
	require.False(t, plain.ConfigTemplate)
	list, ok := builder.yangToNode(yang.NodeCursor(&model.Node{
		Kind: model.NodeList, Name: "group", List: &model.List{Key: "name"}, Children: name, Extensions: []model.Extension{noOverride},
	}), "a/group").(*ListNode)
	require.True(t, ok)
	require.True(t, list.NoOverride)
	require.NoError(t, builder.err())

	for _, tc := range []struct {
		node *model.Node
		want string
	}{
		{&model.Node{Kind: model.NodeLeaf, Type: number, Extensions: []model.Extension{template}}, "ze:config-template requires a string leaf"},
		{&model.Node{Kind: model.NodeLeafList, Type: text, Extensions: []model.Extension{template}}, "ze:config-template requires a leaf"},
		{&model.Node{Kind: model.NodeContainer, Extensions: []model.Extension{template}}, "ze:config-template requires a leaf"},
		{&model.Node{Kind: model.NodeLeaf, Type: text, Extensions: []model.Extension{template, syntax}}, "with no ze:syntax"},
		{&model.Node{Kind: model.NodeContainer, Extensions: []model.Extension{noOverride}}, "ze:no-override requires a list"},
		{&model.Node{Kind: model.NodeLeaf, Type: text, Extensions: []model.Extension{noOverride}}, "ze:no-override requires a list"},
	} {
		var refusing schemaBuilder
		refusing.yangToNode(yang.NodeCursor(tc.node), "a/b")
		require.ErrorContains(t, refusing.err(), tc.want)
	}
}

// VALIDATES: RenderTemplate enforces the same empty, size, and NUL-byte bounds
// as CheckTemplateSource, and CheckTemplateSources descends into FlexNode and
// InlineListNode containers/entries.
func TestRenderTemplateDirectBoundsAndFlexInlineListCheck(t *testing.T) {
	schema := templateTestSchema()

	_, err := RenderTemplate("", schema, templateTestValues("x"))
	_ = requireTemplateRefusal(t, err, "empty direct render")
	_, err = RenderTemplate("system { host a\x00b; }", schema, templateTestValues("x"))
	_ = requireTemplateRefusal(t, err, "nul byte direct render")
	_, err = RenderTemplate(strings.Repeat("a", TemplateSourceOctetsMax+1), schema, templateTestValues("x"))
	_ = requireTemplateRefusal(t, err, "oversize direct render")

	flexSchema := NewSchema()
	flexSchema.Define("system", Container(Field("host", Leaf(TypeString))))
	flexSchema.Define("wrap", Flex(Field("tpl", &LeafNode{Type: TypeString, ConfigTemplate: true})))
	flexSchema.Define("items", InlineList(TypeString, Field("source", &LeafNode{Type: TypeString, ConfigTemplate: true})))
	tree, err := NewParser(flexSchema).Parse(`wrap { tpl "system { hots x; }"; } items edge { source ""; }`)
	require.NoError(t, err)
	failures := CheckTemplateSources(tree, flexSchema)
	require.Len(t, failures, 2)
}
