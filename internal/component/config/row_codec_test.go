// Design: docs/architecture/config/syntax.md -- compact rows with named children.
package config

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// VALIDATES: An unregistered row codec returns a structured *opererr.Error
// wrapped with its line number and a named-block fix line.
// PREVENTS: Surfacing an unstructured error with no actionable fix when a
// codec owner is not linked into the build.
func TestRowCodecUnavailableReturnsOperatorError(t *testing.T) {
	schema := rowSchema(t, "unavailable-rule-op")
	_, err := NewParser(schema).Parse("policy {\n\trule web accept 443\n}\n")
	require.Error(t, err)
	line, _ := SplitLine(err)
	require.Equal(t, 2, line)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)
	require.Contains(t, err.Error(), "fix:")
	require.Contains(t, opErr.Fix(), "rule web { ... }")
}

// VALIDATES: A compact line carries individual typed values and preserves
// quoted words and brackets across the screen, blame, annotated and file forms.
// PREVENTS: Joining the operands into one string or rendering the provider's
// field names instead of its compact syntax.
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
}

// VALIDATES: Multiple compact rows sharing a written key stay grouped across
// screen, file, blame, annotated and set round-trips.
// PREVENTS: Dropping a second row or flipping repeated keys out of compact
// syntax during serialization.
func TestRowCodecGroupedDuplicateKeysRoundTrip(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
	const row = `web "allow once" [ 80 443 ]`
	const grouped = "policy {\n\trule {\n\t\t" + row + "\n\t\tweb deny [ 8080 ]\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(grouped)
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

// VALIDATES: Both the row grammar and the declared member type apply when
// parsing compact rows.
// PREVENTS: Accepting malformed bracket syntax, quoted delimiters, trailing
// tokens or out-of-range member values.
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
}

// VALIDATES: An incomplete edit and a disabled value are saved in full by name
// in both file and screen forms and round-trip back to the identical subtree.
// PREVENTS: Losing part of an edit or dropping an inactive marker when folding
// a row-codec entry.
func TestRowCodecIncompleteAndInactiveFallback(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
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

// VALIDATES: yangToList rejects empty and whitespace-only ze:row-codec
// arguments at schema build time.
// PREVENTS: Accepting a blank codec name that can never match a registration.
func TestRowCodecSchemaRejectsWhitespaceName(t *testing.T) {
	for _, arg := range []string{"", "   ", "\t \n"} {
		node := &model.Node{
			Kind: model.NodeList,
			List: &model.List{Key: "name"},
			Extensions: []model.Extension{
				{
					Name:     model.QualifiedName{Module: "ze-extensions", Local: "row-codec"},
					Argument: arg,
				},
			},
		}
		var builder schemaBuilder
		list := builder.yangToList(yang.NodeCursor(node), "policy/rule")
		require.ErrorContains(t, builder.err(), "ze:row-codec requires a codec name")
		require.Empty(t, list.RowCodec)
	}
}

// VALIDATES: A row-codec entry whose leaf holds literal "[" or "]" fails
// text-tokenization round-trip in compactRow, falls back to named-block form
// on Serialize, and re-parses back to the identical tree.
// PREVENTS: Printing unquoted "[" or "]" delimiters for a leaf value so the
// serialized config fails to re-parse.
func TestRowCodecLiteralBracketFallsBackToNamedBlock(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
	for _, bracket := range []string{"[", "]"} {
		input := `policy { rule web { action "` + bracket + `"; port [ 80 ] } }`
		tree, err := NewParser(schema).Parse(input)
		require.NoError(t, err)
		for _, form := range []Form{FormFile, FormScreen} {
			text := form.Serialize(tree, schema)
			require.Contains(t, text, "rule web {", "literal %q must fall back to named-block form", bracket)
			again, err := NewParser(schema).Parse(text)
			require.NoError(t, err, "serialized fallback for literal %q must re-parse cleanly:\n%s", bracket, text)
			require.True(t, SubtreesEqual(tree, again, schema.root))
		}
	}
}

const testTypedCodec = "test-typed-rule"

var registerTypedRule = sync.OnceFunc(func() {
	RegisterRowCodec(testTypedCodec, func(_ string, words []string) (*Tree, error) {
		if len(words) != 3 {
			return nil, errors.New("expected <asn> <enabled> <secret>")
		}
		entry := NewTree()
		entry.Set("asn", words[0])
		entry.Set("enabled", words[1])
		entry.Set("secret", words[2])
		return entry, nil
	}, func(_ string, entry *Tree) ([]string, error) {
		a, ok1 := entry.Get("asn")
		e, ok2 := entry.Get("enabled")
		s, ok3 := entry.Get("secret")
		if !ok1 || !ok2 || !ok3 {
			return nil, errors.New("incomplete typed row")
		}
		return []string{a, e, s}, nil
	})
})

func typedRowSchema() *Schema {
	secretLeaf := Leaf(TypeString)
	secretLeaf.Sensitive = true
	list := List(TypeString,
		Field("asn", Leaf(TypeASN)),
		Field("enabled", Leaf(TypeBool)),
		Field("secret", secretLeaf),
	)
	list.KeyName = "name"
	list.RowCodec = testTypedCodec
	schema := NewSchema()
	schema.Define("policy", Container(Field("typed", list)))
	return schema
}

// VALIDATES: checkRowFields normalizes TypeASN (asdot to decimal) and TypeBool
// (enable to true) and decodes $9$ secrets identically to named-block parsing.
// PREVENTS: Compact rows storing raw unnormalized values or undecoded $9$ text
// that disagree with named-block syntax.
func TestRowCodecNormalizesASNBoolAndDecodesSecrets(t *testing.T) {
	registerTypedRule()
	schema := typedRowSchema()
	encoded, err := secret.Encode("top-secret-key")
	require.NoError(t, err)

	compactInput := "policy { typed r1 1.10 enable " + QuoteIfNeeded(encoded) + " }\n"
	blockInput := "policy { typed r1 { asn 1.10; enabled enable; secret " + QuoteIfNeeded(encoded) + " } }\n"

	compactTree, err := NewParser(schema).Parse(compactInput)
	require.NoError(t, err)
	blockTree, err := NewParser(schema).Parse(blockInput)
	require.NoError(t, err)

	entry := compactTree.GetContainer("policy").GetList("typed")["r1"]
	asnVal, ok := entry.Get("asn")
	require.True(t, ok)
	require.Equal(t, "65546", asnVal)
	enabledVal, ok := entry.Get("enabled")
	require.True(t, ok)
	require.Equal(t, configTrue, enabledVal)
	secretVal, ok := entry.Get("secret")
	require.True(t, ok)
	require.Equal(t, "top-secret-key", secretVal)
	stored, hasStored := entry.StoredSecret("secret")
	require.True(t, hasStored)
	require.Equal(t, encoded, stored)

	require.True(t, SubtreesEqual(blockTree, compactTree, schema.root))

	// Serializing must preserve the $9$ text without leaking plaintext and keep compact row form.
	printed := FormFile.Serialize(compactTree, schema)
	require.Contains(t, printed, encoded)
	require.NotContains(t, printed, "top-secret-key")
	require.NotContains(t, printed, "typed r1 {")
}

// VALIDATES: writeCodecRow fallback block uses the caller's tab prefix for
// body lines and closing brace instead of hardcoding indent 1 and column 0.
// PREVENTS: Misaligned fallback blocks when WritePositionalListEntry is called
// at nested indentation levels.
func TestRowCodecFallbackBlockUsesCallerIndent(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)
	policy, ok := schema.Get("policy").(*ContainerNode)
	require.True(t, ok, "policy is not a container in the test schema")
	list, ok := policy.Get("rule").(*ListNode)
	require.True(t, ok, "policy rule is not a list in the test schema")

	entry := NewTree()
	entry.Set("action", "allow") // missing port -> compactRow fails, triggers fallback

	var b textbuf.Buffer
	WritePositionalListEntry(&b, entry, "web", list, "\t\t")
	require.Equal(t, "\t\tweb {\n\t\t\taction allow\n\t\t}\n", b.String())
}

const testCountCodec = "test-count-rule"

var (
	countCodecFormats atomic.Int64
	registerCountRule = sync.OnceFunc(func() {
		RegisterRowCodec(testCountCodec, func(_ string, words []string) (*Tree, error) {
			if len(words) != 1 {
				return nil, errors.New("expected one value")
			}
			entry := NewTree()
			entry.Set("action", words[0])
			return entry, nil
		}, func(_ string, entry *Tree) ([]string, error) {
			countCodecFormats.Add(1)
			v, ok := entry.Get("action")
			if !ok {
				return nil, errors.New("missing action")
			}
			return []string{v}, nil
		})
	})
)

// VALIDATES: FormFile.Serialize, FormScreen.Serialize, SerializeAnnotatedTree
// and SerializeBlame invoke compactRow at most once per entry when rendering a
// multi-entry row-codec list.
// PREVENTS: Redundant double format+parse+validate passes on every row-codec
// entry during serialization.
func TestRowCodecFormatsOncePerEntryOnSerialize(t *testing.T) {
	registerCountRule()
	list := List(TypeString, Field("action", Leaf(TypeString)))
	list.KeyName = "name"
	list.Ordered = true
	list.RowCodec = testCountCodec
	schema := NewSchema()
	schema.Define("policy", Container(Field("counted", list)))

	tree, err := NewParser(schema).Parse("policy { counted { a allow; b deny } }\n")
	require.NoError(t, err)

	checks := []struct {
		name string
		run  func() string
	}{
		{"FormFile.Serialize", func() string { return FormFile.Serialize(tree, schema) }},
		{"FormScreen.Serialize", func() string { return FormScreen.Serialize(tree, schema) }},
		{"FormFile.SerializeAnnotatedTree", func() string {
			return FormFile.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
		}},
		{"FormScreen.SerializeAnnotatedTree", func() string {
			return FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
		}},
		{"SerializeBlame", func() string { return SerializeBlame(tree, NewMetaTree(), schema) }},
	}
	for _, tc := range checks {
		countCodecFormats.Store(0)
		_ = tc.run()
		require.Equal(t, int64(2), countCodecFormats.Load(), "%s should format each of the 2 entries once", tc.name)
	}
}

func enumRowSchema() *Schema {
	actionLeaf := Leaf(TypeString)
	actionLeaf.Enums = []string{"allow", "deny"}
	actionLeaf.EnumHelp = map[string]string{
		"allow": "Permit matching traffic",
		"deny":  "Drop matching traffic",
	}
	list := List(TypeString,
		Field("action", actionLeaf),
		Field("port", valueOrArray(TypeUint16)),
	)
	list.KeyName = "name"
	list.Ordered = true
	list.RowCodec = testRuleCodec
	schema := NewSchema()
	schema.Define("policy", Container(Field("rule", list)))
	return schema
}

// VALIDATES: An invalid enum value in a compact row preserves the structured
// *opererr.Error chain with full setting path, accepted choices and fix line.
// PREVENTS: Flattening ValidationError with %v and stripping operator help.
func TestRowCodecEnumRefusalPreservesOperatorError(t *testing.T) {
	registerRule()
	schema := enumRowSchema()

	_, err := NewParser(schema).Parse("policy {\n\trule web alow [ 80 ]\n}\n")
	require.Error(t, err)
	line, _ := SplitLine(err)
	require.Equal(t, 2, line)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)
	require.Contains(t, err.Error(), "policy rule web action")
	require.Contains(t, err.Error(), "fix:")
	require.Contains(t, opErr.Fix(), "action allow;")
}

// VALIDATES: Parser.KeepRefusedValues preserves a compact row whose leaf fails
// YANG restriction checks as written, without refusing or normalizing it.
// PREVENTS: Editor statement-placement read-back failing on compact rows that
// hold pending invalid values.
func TestRowCodecKeepRefusedValuesRetainsInvalidLeaf(t *testing.T) {
	registerRule()
	schema := enumRowSchema()

	p := NewParser(schema)
	p.KeepRefusedValues()
	tree, err := p.Parse("policy { rule web bogus [ 80 ] }\n")
	require.NoError(t, err)
	got, ok := tree.GetContainer("policy").GetList("rule")["web"].Get("action")
	require.True(t, ok)
	require.Equal(t, "bogus", got)
}

// VALIDATES: rowWords refuses semicolons inside [...] and reports an unclosed
// bracket on the offending line rather than swallowing the next row.
// PREVENTS: Multi-line or semicolon-split bracket syntax silently absorbing
// following rows and misreporting the error line.
func TestRowCodecRefusesSemicolonAndNewlineInsideBrackets(t *testing.T) {
	registerRule()
	schema := rowSchema(t, testRuleCodec)

	_, err := NewParser(schema).Parse("policy {\n\trule web allow [ 80; 443 ]\n}\n")
	require.Error(t, err)
	line, _ := SplitLine(err)
	require.Equal(t, 2, line)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)

	multiline := "policy {\n\trule {\n\t\tweb allow [ 80\n\t\tapi deny [ 443 ]\n\t}\n}\n"
	_, err = NewParser(schema).Parse(multiline)
	require.Error(t, err)
	line, _ = SplitLine(err)
	require.Equal(t, 3, line)
}

const (
	testMultiErrCodec = "test-multi-err-rule"
	testPresenceCodec = "test-presence-multi-rule"
)

var registerDeterministicAndPresenceCodecs = sync.OnceFunc(func() {
	RegisterRowCodec(testMultiErrCodec, func(key string, _ []string) (*Tree, error) {
		entry := NewTree()
		if key == "unknown" {
			entry.Set("zeta", "1")
			entry.Set("alpha", "2")
			return entry, nil
		}
		entry.Set("second", "99999")
		entry.Set("first", "88888")
		return entry, nil
	}, func(_ string, _ *Tree) ([]string, error) {
		return nil, errors.New("parse-only test codec")
	})

	RegisterRowCodec(testPresenceCodec, func(_ string, words []string) (*Tree, error) {
		if len(words) < 2 {
			return nil, errors.New("expected flag words...")
		}
		entry := NewTree()
		if words[0] == "active" {
			entry.Set("flag", configTrue)
		}
		entry.SetSlice("tags", words[1:])
		return entry, nil
	}, func(_ string, entry *Tree) ([]string, error) {
		flag, ok := entry.Get("flag")
		if !ok || flag != configTrue {
			return nil, errors.New("missing flag")
		}
		tags := entry.GetSlice("tags")
		if len(tags) == 0 {
			return nil, errors.New("missing tags")
		}
		return append([]string{"active"}, tags...), nil
	})
})

// VALIDATES: checkRowFields walks schema children in definition order and
// unknown keys in sorted order, producing deterministic errors across runs.
// PREVENTS: Go map iteration randomness changing which invalid or unknown
// field a compact row reports first.
func TestRowCodecCheckFieldsDeterministicOrder(t *testing.T) {
	registerDeterministicAndPresenceCodecs()
	list := List(TypeString,
		Field("first", Leaf(TypeUint16)),
		Field("second", Leaf(TypeUint16)),
	)
	list.KeyName = "name"
	list.RowCodec = testMultiErrCodec
	schema := NewSchema()
	schema.Define("policy", Container(Field("det", list)))

	for range 20 {
		_, err := NewParser(schema).Parse("policy { det bad x }\n")
		require.ErrorContains(t, err, "88888")
		_, err = NewParser(schema).Parse("policy { det unknown x }\n")
		require.ErrorContains(t, err, `unknown row leaf "alpha"`)
	}
}

// VALIDATES: checkRowFields accepts presence containers stored in entry.values
// and MultiLeafNode fields stored in entry.multiValues.
// PREVENTS: Rejecting valid row-codec trees that set a presence flag or a
// multi-word leaf.
func TestRowCodecAcceptsPresenceContainerAndMultiLeaf(t *testing.T) {
	registerDeterministicAndPresenceCodecs()
	flag := Container()
	flag.Presence = true
	tags := &MultiLeafNode{Type: TypeString}
	list := List(TypeString,
		Field("flag", flag),
		Field("tags", tags),
	)
	list.KeyName = "name"
	list.RowCodec = testPresenceCodec
	schema := NewSchema()
	schema.Define("policy", Container(Field("pm", list)))

	const input = "policy pm item active one two\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	entry := tree.GetContainer("policy").GetList("pm")["item"]
	gotFlag, ok := entry.Get("flag")
	require.True(t, ok)
	require.Equal(t, configTrue, gotFlag)
	require.Equal(t, []string{"one", "two"}, entry.GetSlice("tags"))
	require.Equal(t, input, FormScreen.Serialize(tree, schema))
}

// VALIDATES: compact row codecs parsed inside a configuration template enforce
// secret and ephemeral template rules and mask closed rather than printing
// unlocated secrets.
func TestRowCodecInsideTemplateEnforcesSecretAndMasksClosed(t *testing.T) {
	registerTypedRule()
	schema := typedRowSchema()
	encoded, err := secret.Encode("row-secret-99")
	require.NoError(t, err)

	clearErr := CheckTemplateSource("policy { typed r1 1.10 enable cleartext }\n", schema)
	_ = requireTemplateRefusal(t, clearErr, "clear secret inside row codec")

	good := "policy { typed r1 1.10 enable " + QuoteIfNeeded(encoded) + " }\n"
	require.NoError(t, CheckTemplateSource(good, schema))
	require.Equal(t, SecretDataPlaceholder, MaskTemplateSource(good, schema, DisplayStrip))
}
