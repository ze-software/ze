package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
)

// TestFlexNamedBlockRefusesUnknownField proves a named flex block refuses an
// undeclared field instead of recording a warning and skipping it.
//
// VALIDATES: AC-1 -- a named flex block with an undeclared field returns an
// unknown-node refusal naming the line, block, field, and closest key (or
// valid keys when no key is close), adds no parser warnings, and still parses
// when every field is declared.
// PREVENTS: parseFlexValue appending a warning and skipping the statement so
// callers that ignore Warnings() silently drop operator input.
func TestFlexNamedBlockRefusesUnknownField(t *testing.T) {
	schema := NewSchema()
	schema.Define("vpls", Flex(
		Field("endpoint", Leaf(TypeUint16)),
		Field("base", Leaf(TypeUint32)),
		Field("rd", Leaf(TypeString)),
	))

	t.Run("close key suggests closest field with no warning", func(t *testing.T) {
		p := NewParser(schema)
		tree, err := p.Parse("vpls site5 {\n\tbase 10732;\n\tendpint 5;\n}\n")
		require.Error(t, err)
		assert.Nil(t, tree)
		assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		line, msg := SplitLine(err)
		assert.Equal(t, 3, line)
		assert.Equal(t, "unknown field in vpls/site5: endpint (did you mean endpoint?)", msg)
		assert.Empty(t, p.Warnings())
	})

	t.Run("far key lists valid keys with no warning", func(t *testing.T) {
		p := NewParser(schema)
		tree, err := p.Parse("vpls site5 {\n\tqqqqqqqq 5;\n}\n")
		require.Error(t, err)
		assert.Nil(t, tree)
		assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		line, msg := SplitLine(err)
		assert.Equal(t, 2, line)
		assert.Equal(t, "unknown field in vpls/site5: qqqqqqqq (valid keys: base, endpoint, rd)", msg)
		assert.Empty(t, p.Warnings())
	})

	t.Run("declared fields still parse cleanly", func(t *testing.T) {
		p := NewParser(schema)
		tree, err := p.Parse("vpls site5 {\n\tbase 10732;\n\tendpoint 5;\n}\n")
		require.NoError(t, err)
		require.NotNil(t, tree)
		assert.Empty(t, p.Warnings())

		entries := tree.GetList("vpls")
		site5 := entries["site5"]
		require.NotNil(t, site5)
		baseVal, ok := site5.Get("base")
		assert.True(t, ok)
		assert.Equal(t, "10732", baseVal)
		endpointVal, ok := site5.Get("endpoint")
		assert.True(t, ok)
		assert.Equal(t, "5", endpointVal)
	})
}

// TestInlineListOneLineRefusesUndeclaredAttribute proves the one-line arm of
// parseInlineList refuses undeclared attributes with line and KeywordHint
// while preserving declared attributes in any order, including flags.
//
// VALIDATES: AC-2 -- undeclared one-line inline-list attributes fail with line,
// list name, attribute name, and closest/valid key hint; declared scalar,
// array, parenthesized, and flag attributes parse unchanged.
// PREVENTS: parseInlineList storing undeclared attributes unchecked.
func TestInlineListOneLineRefusesUndeclaredAttribute(t *testing.T) {
	schema := NewSchema()
	schema.Define("route", InlineList(TypePrefix,
		Field("next-hop", Leaf(TypeIP)),
		Field("med", Leaf(TypeUint32)),
		Field("community", valueOrArray(TypeString)),
		Field("aggregator", Leaf(TypeString)),
		Field("atomic-aggregate", Flex()),
		Field("withdraw", Flex()),
	))

	t.Run("close attribute suggests closest key", func(t *testing.T) {
		p := NewParser(schema)
		input := "route 10.0.0.0/24 next-hop 192.0.2.1;\n" +
			"route 10.0.1.0/24 next-hpp 192.0.2.1;\n"
		tree, err := p.Parse(input)
		require.Error(t, err)
		assert.Nil(t, tree)
		assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		line, msg := SplitLine(err)
		assert.Equal(t, 2, line)
		assert.Equal(t, "unknown field in route: next-hpp (did you mean next-hop?)", msg)
	})

	t.Run("far attribute lists valid keys", func(t *testing.T) {
		p := NewParser(schema)
		input := "route 10.0.0.0/24 next-hop 192.0.2.1;\n" +
			"route 10.0.1.0/24 med 100 next-hop 192.0.2.1;\n" +
			"route 10.0.2.0/24 next-hop 192.0.2.1 bogus 5;\n"
		tree, err := p.Parse(input)
		require.Error(t, err)
		assert.Nil(t, tree)
		assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		line, msg := SplitLine(err)
		assert.Equal(t, 3, line)
		assert.Equal(t, "unknown field in route: bogus (valid keys: aggregator, atomic-aggregate, community, med, next-hop, withdraw)", msg)
	})

	t.Run("declared attributes including flags parse in any order", func(t *testing.T) {
		p := NewParser(schema)
		input := "route 10.0.0.0/24 med 50 next-hop 192.0.2.1 community [ 65001:100 65001:200 ] aggregator ( 65001:192.0.2.1 );\n" +
			"route 10.0.1.0/24 atomic-aggregate next-hop 192.0.2.1;\n" +
			"route 10.0.2.0/24 next-hop 192.0.2.1 withdraw;\n" +
			"route 10.0.3.0/24 withdraw;\n"
		tree, err := p.Parse(input)
		require.NoError(t, err)
		require.NotNil(t, tree)

		routes := tree.GetList("route")
		require.Len(t, routes, 4)

		r0 := routes["10.0.0.0/24"]
		require.NotNil(t, r0)
		v, ok := r0.Get("med")
		assert.True(t, ok)
		assert.Equal(t, "50", v)
		v, ok = r0.Get("next-hop")
		assert.True(t, ok)
		assert.Equal(t, "192.0.2.1", v)
		v, ok = r0.Get("community")
		assert.True(t, ok)
		assert.Equal(t, "65001:100 65001:200", v)
		v, ok = r0.Get("aggregator")
		assert.True(t, ok)
		assert.Equal(t, "65001:192.0.2.1", v)

		r1 := routes["10.0.1.0/24"]
		require.NotNil(t, r1)
		v, ok = r1.Get("atomic-aggregate")
		assert.True(t, ok)
		assert.Equal(t, configTrue, v)
		v, ok = r1.Get("next-hop")
		assert.True(t, ok)
		assert.Equal(t, "192.0.2.1", v)

		r2 := routes["10.0.2.0/24"]
		require.NotNil(t, r2)
		v, ok = r2.Get("next-hop")
		assert.True(t, ok)
		assert.Equal(t, "192.0.2.1", v)
		v, ok = r2.Get("withdraw")
		assert.True(t, ok)
		assert.Equal(t, configTrue, v)

		r3 := routes["10.0.3.0/24"]
		require.NotNil(t, r3)
		v, ok = r3.Get("withdraw")
		assert.True(t, ok)
		assert.Equal(t, configTrue, v)
	})
}

// TestFlexAndInlineRefusalsNameClosestKey proves both nameless flex blocks and
// block-form inline-list entries carry KeywordHint on unknown fields.
//
// VALIDATES: AC-3 -- parseFlex (nameless block) and parseInlineList (block arm)
// suggest the closest valid key when close, list valid keys without "did you
// mean" when far, and emit no hint when the node declares no children.
// PREVENTS: flex or inline-list block refusals omitting KeywordHint or dropping
// the existing error prefix.
func TestFlexAndInlineRefusalsNameClosestKey(t *testing.T) {
	schema := NewSchema()
	schema.Define("vpls", Flex(
		Field("endpoint", Leaf(TypeUint16)),
		Field("base", Leaf(TypeUint32)),
		Field("rd", Leaf(TypeString)),
	))
	schema.Define("empty-flex", Flex())
	schema.Define("route", InlineList(TypePrefix,
		Field("next-hop", Leaf(TypeIP)),
		Field("med", Leaf(TypeUint32)),
	))
	schema.Define("empty-inline", InlineList(TypeString))

	cases := []struct {
		name      string
		input     string
		wantLine  int
		wantMsg   string
		noSuggest bool
	}{
		{
			name:     "nameless flex close key",
			input:    "vpls {\n\tendpint 5;\n}\n",
			wantLine: 2,
			wantMsg:  "unknown field in vpls: endpint (did you mean endpoint?)",
		},
		{
			name:      "nameless flex far key",
			input:     "vpls {\n\tqqqqqqqq 5;\n}\n",
			wantLine:  2,
			wantMsg:   "unknown field in vpls: qqqqqqqq (valid keys: base, endpoint, rd)",
			noSuggest: true,
		},
		{
			name:      "nameless flex without declared keys",
			input:     "empty-flex {\n\tqqqqqqqq 5;\n}\n",
			wantLine:  2,
			wantMsg:   "unknown field in empty-flex: qqqqqqqq",
			noSuggest: true,
		},
		{
			name:     "inline-list block close key",
			input:    "route 10.0.0.0/24 {\n\tnext-hpp 192.0.2.1;\n}\n",
			wantLine: 2,
			wantMsg:  "unknown field in route: next-hpp (did you mean next-hop?)",
		},
		{
			name:      "inline-list block far key",
			input:     "route 10.0.0.0/24 {\n\tqqqqqqqq 5;\n}\n",
			wantLine:  2,
			wantMsg:   "unknown field in route: qqqqqqqq (valid keys: med, next-hop)",
			noSuggest: true,
		},
		{
			name:      "inline-list block without declared keys",
			input:     "empty-inline alpha {\n\tqqqqqqqq 5;\n}\n",
			wantLine:  2,
			wantMsg:   "unknown field in empty-inline: qqqqqqqq",
			noSuggest: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse(tc.input)
			require.Error(t, err)
			assert.Nil(t, tree)
			assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
			line, msg := SplitLine(err)
			assert.Equal(t, tc.wantLine, line)
			assert.Equal(t, tc.wantMsg, msg)
			if tc.noSuggest {
				assert.NotContains(t, msg, "did you mean")
			}
		})
	}
}

// TestUnknownKeyRefusedOnEveryParsePath proves every strict parse entry point
// refuses an unknown key with its line and KeywordHint, while the three
// designed skipping modes still skip outside-schema keys.
//
// VALIDATES: AC-4 -- root, container, list entry, editor context (ParseAt),
// set line, and set-meta line each refuse unknown keys with line and closest
// valid key; SkipUnknownRoots, SetPreMigration, and lenient set-meta open
// preserve their skipping behavior.
// PREVENTS: an unguarded parse path letting an undeclared key enter an
// operator's config tree, or tightening breaking first-pass/migration/draft
// lenient modes.
func TestUnknownKeyRefusedOnEveryParsePath(t *testing.T) {
	entry := List(TypeString,
		Field("area", Leaf(TypeString)),
		Field("zone", Leaf(TypeString)),
	)
	entry.KeyName = "name"
	schema := NewSchema()
	schema.Define("site", Container(
		Field("metric", Leaf(TypeUint32)),
		Field("entry", entry),
	))

	strictCases := []struct {
		name     string
		parse    func() (*Tree, error)
		wantLine int
		wantMsg  string
	}{
		{
			name: "root",
			parse: func() (*Tree, error) {
				return NewParser(schema).Parse("sitte {\n\tmetric 1;\n}\n")
			},
			wantLine: 1,
			wantMsg:  "unknown top-level keyword: sitte (did you mean site?)",
		},
		{
			name: "container",
			parse: func() (*Tree, error) {
				return NewParser(schema).Parse("site {\n\tmetrc 1;\n}\n")
			},
			wantLine: 2,
			wantMsg:  "unknown field in site: metrc (did you mean metric?)",
		},
		{
			name: "list entry",
			parse: func() (*Tree, error) {
				return NewParser(schema).Parse("site {\n\tentry alpha {\n\t\tzon north;\n\t}\n}\n")
			},
			wantLine: 3,
			wantMsg:  "unknown field in entry: zon (did you mean zone?)",
		},
		{
			name: "editor context",
			parse: func() (*Tree, error) {
				return NewParser(schema).ParseAt("metrc 1;\n", []string{"site"})
			},
			wantLine: 1,
			wantMsg:  "unknown keyword: metrc (did you mean metric?)",
		},
		{
			name: "set line",
			parse: func() (*Tree, error) {
				return NewSetParser(schema).Parse("set site metric 10\nset site metrc 20\n")
			},
			wantLine: 2,
			wantMsg:  "unknown field: metrc (did you mean metric?)",
		},
		{
			name: "set-meta line",
			parse: func() (*Tree, error) {
				tree, _, err := NewSetParser(schema).ParseWithMeta("#alice @local set site metric 10\n#alice @local set site metrc 20\n")
				return tree, err
			},
			wantLine: 2,
			wantMsg:  "unknown field: metrc (did you mean metric?)",
		},
	}

	for _, tc := range strictCases {
		t.Run("strict/"+tc.name, func(t *testing.T) {
			tree, err := tc.parse()
			require.Error(t, err)
			assert.Nil(t, tree)
			assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
			line, msg := SplitLine(err)
			assert.Equal(t, tc.wantLine, line)
			assert.Equal(t, tc.wantMsg, msg)
		})
	}

	t.Run("survivor/SkipUnknownRoots brace", func(t *testing.T) {
		p := NewParser(schema)
		p.SkipUnknownRoots()
		tree, err := p.Parse("other-root {\n\tfoo bar;\n}\nsite {\n\tmetric 7;\n}\n")
		require.NoError(t, err)
		require.NotNil(t, tree)
		assert.Nil(t, tree.GetContainer("other-root"))
		site := tree.GetContainer("site")
		require.NotNil(t, site)
		val, ok := site.Get("metric")
		assert.True(t, ok)
		assert.Equal(t, "7", val)
	})

	t.Run("survivor/SkipUnknownRoots set", func(t *testing.T) {
		sp := NewSetParser(schema)
		sp.SkipUnknownRoots()
		tree, err := sp.Parse("set other-root foo bar\nset site metric 7\n")
		require.NoError(t, err)
		require.NotNil(t, tree)
		assert.Nil(t, tree.GetContainer("other-root"))
		site := tree.GetContainer("site")
		require.NotNil(t, site)
		val, ok := site.Get("metric")
		assert.True(t, ok)
		assert.Equal(t, "7", val)
	})

	t.Run("survivor/SetPreMigration set", func(t *testing.T) {
		sp := NewSetParser(schema)
		sp.SetPreMigration(true)
		tree, err := sp.Parse("set site metrc 20\nset site metric 7\n")
		require.NoError(t, err)
		require.NotNil(t, tree)
		require.Len(t, sp.UnknownFields(), 1)
		assert.Equal(t, 1, sp.UnknownFields()[0].Line())
		site := tree.GetContainer("site")
		require.NotNil(t, site)
		val, ok := site.Get("metric")
		assert.True(t, ok)
		assert.Equal(t, "7", val)
	})

	t.Run("survivor/lenient set-meta open", func(t *testing.T) {
		sp := NewSetParser(schema)
		sp.SetPreMigration(true)
		tree, meta, err := sp.ParseWithMeta("#alice @local set site metrc 20\n#alice @local set site metric 7\n")
		require.NoError(t, err)
		require.NotNil(t, tree)
		require.NotNil(t, meta)
		require.Len(t, sp.UnknownFields(), 1)
		assert.Equal(t, 1, sp.UnknownFields()[0].Line())
		site := tree.GetContainer("site")
		require.NotNil(t, site)
		val, ok := site.Get("metric")
		assert.True(t, ok)
		assert.Equal(t, "7", val)
	})
}

// TestAllowUnknownContainerKeepsArbitraryKey proves a container marked
// ze:allow-unknown-fields accepts undeclared key-value statements into the
// tree and passes validation, while an unmarked container refuses the same key.
//
// VALIDATES: AC-5 -- both sides of ContainerNode.AllowUnknown compiled from
// YANG ze:allow-unknown-fields.
// PREVENTS: tightening unknown-key refusals from breaking declared
// ze:allow-unknown-fields containers, or letting unmarked containers accept
// undeclared keys.
func TestAllowUnknownContainerKeepsArbitraryKey(t *testing.T) {
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	const mod = `module ze-allow-unknown-probe-conf {
    namespace "urn:ze:test:allow-unknown-probe";
    prefix probe;
    import ze-extensions { prefix ze; }
    container open-bag {
        ze:allow-unknown-fields;
        leaf level { type string; }
    }
    container strict-bag {
        leaf level { type string; }
    }
}`
	require.NoError(t, loader.AddModuleFromText("ze-allow-unknown-probe-conf.yang", mod))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	schema, err := schemaFromResolved(resolved)
	require.NoError(t, err)

	openBag, ok := schema.Get("open-bag").(*ContainerNode)
	require.True(t, ok)
	assert.True(t, openBag.AllowUnknown)
	strictBag, ok := schema.Get("strict-bag").(*ContainerNode)
	require.True(t, ok)
	assert.False(t, strictBag.AllowUnknown)

	tree, err := NewParser(schema).Parse("open-bag {\n\tlevel info;\n\tcustom.subsystem debug;\n}\n")
	require.NoError(t, err)
	require.NotNil(t, tree)
	bag := tree.GetContainer("open-bag")
	require.NotNil(t, bag)
	customVal, ok := bag.Get("custom.subsystem")
	assert.True(t, ok)
	assert.Equal(t, "debug", customVal)
	levelVal, ok := bag.Get("level")
	assert.True(t, ok)
	assert.Equal(t, "info", levelVal)

	validator := configyang.NewValidator(resolved)
	assert.Empty(t, validator.ValidateTreeAllModules("open-bag", bag.ToMap()))

	strictTree, err := NewParser(schema).Parse("strict-bag {\n\tlevel info;\n\tcustom.subsystem debug;\n}\n")
	require.Error(t, err)
	assert.Nil(t, strictTree)
	assert.True(t, RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
	line, msg := SplitLine(err)
	assert.Equal(t, 3, line)
	assert.Equal(t, "unknown field in strict-bag: custom.subsystem (valid keys: level)", msg)
}
