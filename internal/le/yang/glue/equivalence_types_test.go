// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: equivalence_test.go -- the six selected schema sets.

package yangglue

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

func oracleExtensionSources(modules *gyang.Modules) map[*gyang.Statement]*gyang.Module {
	scopes := make(map[*gyang.Statement]*gyang.Module)
	for _, group := range [...]map[string]*gyang.Module{modules.Modules, modules.SubModules} {
		for _, module := range group {
			pending := []*gyang.Statement{module.Statement()}
			for len(pending) > 0 {
				next := pending[len(pending)-1]
				pending = pending[:len(pending)-1]
				if strings.Contains(next.Keyword, ":") {
					scopes[next] = module
				}
				pending = append(pending, next.SubStatements()...)
			}
		}
	}
	return scopes
}

func (o *textSchemaOracle) compareExtensions(want *gyang.Entry, got *model.Node, at string) {
	t := o.t
	t.Helper()
	require.Len(t, got.Extensions, len(want.Exts), "%s extensions", at)
	for index, statement := range want.Exts {
		extension := got.Extensions[index]
		alias, name, qualified := strings.Cut(statement.Keyword, ":")
		require.True(t, qualified, "%s extension keyword %s", at, statement.Keyword)
		scope := o.extensions[statement]
		require.NotNil(t, scope, "%s lexical source of %s", at, statement.Keyword)
		module := gyang.FindModuleByPrefix(scope, alias)
		require.NotNil(t, module, "%s declaration of %s", at, statement.Keyword)
		assert.Equal(t, model.QualifiedName{Module: textOwner(module), Local: name}, extension.Name, "%s extension", at)
		assert.Equal(t, statement.Argument, extension.Argument, "%s argument of %s", at, statement.Keyword)
		assert.Equal(t, statement.HasArgument, extension.HasArgument, "%s argument presence of %s", at, statement.Keyword)
		compareExtensionStatements(t, statement.SubStatements(), extension.Substatements, at)
	}
}

func compareExtensionStatements(t *testing.T, want []*gyang.Statement, got []model.Statement, at string) {
	t.Helper()
	require.Len(t, got, len(want), "%s extension statements", at)
	for index, child := range want {
		assert.Equal(t, child.Keyword, got[index].Keyword, "%s extension statement name", at)
		assert.Equal(t, child.Argument, got[index].Argument, "%s extension statement argument", at)
		assert.Equal(t, child.HasArgument, got[index].HasArgument, "%s extension statement argument presence", at)
		compareExtensionStatements(t, child.SubStatements(), got[index].Substatements, at)
	}
}

var compiledTypeForText = [...]model.TypeKind{
	gyang.Yint8: model.TypeInt8, gyang.Yint16: model.TypeInt16, gyang.Yint32: model.TypeInt32, gyang.Yint64: model.TypeInt64,
	gyang.Yuint8: model.TypeUint8, gyang.Yuint16: model.TypeUint16, gyang.Yuint32: model.TypeUint32, gyang.Yuint64: model.TypeUint64,
	gyang.Ybinary: model.TypeBinary, gyang.Ybits: model.TypeBits, gyang.Ybool: model.TypeBoolean, gyang.Ydecimal64: model.TypeDecimal64,
	gyang.Yempty: model.TypeEmpty, gyang.Yenum: model.TypeEnumeration, gyang.Yidentityref: model.TypeIdentityref,
	gyang.YinstanceIdentifier: model.TypeInstanceIdentifier, gyang.Yleafref: model.TypeLeafref, gyang.Ystring: model.TypeString,
	gyang.Yunion: model.TypeUnion,
}

func (o *textSchemaOracle) compareType(want *gyang.YangType, got *model.Type, leaf *gyang.Entry, namespace, at string) {
	t := o.t
	t.Helper()
	if want == nil {
		assert.Nil(t, got, "%s unexpected type", at)
		return
	}
	require.NotNil(t, got, "%s missing type", at)
	require.Less(t, int(want.Kind), len(compiledTypeForText), "%s unhandled text type", at)
	assert.Equal(t, compiledTypeForText[want.Kind], got.Kind, "%s type kind", at)
	assert.Equal(t, want.Name, got.Name, "%s type name", at)
	assert.Equal(t, want.Units, got.Units, "%s type units", at)
	assert.Equal(t, want.HasDefault, got.HasDefault, "%s type default presence", at)
	assert.Equal(t, want.Default, got.Default, "%s type default", at)
	assert.Equal(t, want.FractionDigits, int(got.FractionDigits), "%s fraction digits", at)
	compareTypeIntervals(t, want.Range, got.Ranges, at+" range")
	compareTypeIntervals(t, want.Length, got.Lengths, at+" length")
	compareTypeEnum(t, want, got.Enums, leaf, at)
	compareTypeBits(t, want.Bit, got.Bits, at)
	messages := textConstraintMessages(textTypeStatement(leaf, want))
	assert.Equal(t, messages.rangeText, got.RangeMessage, "%s range message", at)
	assert.Equal(t, messages.lengthText, got.LengthMessage, "%s length message", at)
	o.compareTypePatterns(want, got, messages, at)
	require.Len(t, got.Union, len(want.Type), "%s union size", at)
	for index, member := range want.Type {
		o.compareType(member, got.Union[index], leaf, namespace, at)
	}
	if want.Kind == gyang.Yleafref {
		require.NotNil(t, got.Leafref, "%s missing leafref", at)
		assert.Equal(t, want.Path, got.Leafref.Text, "%s exact leafref text", at)
		o.compareLeafref(want, got.Leafref, leaf, namespace, at)
	} else {
		assert.Nil(t, got.Leafref, "%s unexpected leafref", at)
	}
	if want.Kind == gyang.Yleafref || want.Kind == gyang.YinstanceIdentifier {
		assert.Equal(t, !want.OptionalInstance, got.RequireInstance, "%s require-instance", at)
	}
	if want.IdentityBase != nil {
		require.NotNil(t, got.Identityref, "%s missing identityref", at)
		name := model.QualifiedName{Module: textOwner(gyang.RootNode(want.IdentityBase)), Local: want.IdentityBase.Name}
		assert.Equal(t, name, got.Identityref.Base, "%s qualified identity base", at)
	} else {
		assert.Nil(t, got.Identityref, "%s unexpected identityref", at)
	}
}

func compareTypeIntervals(t *testing.T, want gyang.YangRange, got []model.Interval, at string) {
	t.Helper()
	require.Len(t, got, len(want), "%s bounds", at)
	for index, interval := range want {
		assert.Equal(t, oracleNumber(interval.Min), got[index].Min, "%s minimum", at)
		assert.Equal(t, oracleNumber(interval.Max), got[index].Max, "%s maximum", at)
	}
}

func oracleNumber(number gyang.Number) model.Number {
	return model.Number{Magnitude: number.Value, FractionDigits: number.FractionDigits, Negative: number.Negative}
}

func compareTypeEnum(t *testing.T, want *gyang.YangType, got []model.Enum, leaf *gyang.Entry, at string) {
	t.Helper()
	if want.Enum == nil {
		assert.Empty(t, got, "%s unexpected enum", at)
		return
	}
	expected := want.Enum.NameMap()
	// goyang can renumber a restriction. It is the original enum which
	// supplies the values for the names that survived the restriction.
	for base := want.Base; base != nil && base.YangType != nil && base.YangType.Enum != nil; {
		assignments := base.YangType.Enum.NameMap()
		for name := range expected {
			if value, present := assignments[name]; present {
				expected[name] = value
			}
		}
		if base == base.YangType.Base {
			break
		}
		base = base.YangType.Base
	}
	ordered := want.Enum.Names()
	slices.SortFunc(ordered, func(a, b string) int { return cmp.Compare(expected[a], expected[b]) })
	require.Len(t, got, len(ordered), "%s enum values", at)
	help := make(map[string]string)
	textEnumHelp(textLeafType(leaf), help, 0)
	actual := make(map[string]int64, len(got))
	for index, item := range got {
		actual[item.Name] = int64(item.Value)
		assert.Equal(t, ordered[index], item.Name, "%s enum member order", at)
		assert.Equal(t, help[item.Name], item.Help, "%s enum help for %s", at, item.Name)
	}
	assert.Equal(t, expected, actual, "%s enum assignments", at)
}

func compareTypeBits(t *testing.T, want *gyang.EnumType, got []model.Bit, at string) {
	t.Helper()
	if want == nil {
		assert.Empty(t, got, "%s unexpected bits", at)
		return
	}
	actual := make(map[string]int64, len(got))
	for _, item := range got {
		actual[item.Name] = int64(item.Position)
	}
	assert.Equal(t, want.NameMap(), actual, "%s bit assignments", at)
}

func (o *textSchemaOracle) compareTypePatterns(want *gyang.YangType, got *model.Type, messages textMessages, at string) {
	t := o.t
	t.Helper()
	require.Len(t, got.Patterns, len(want.Pattern), "%s patterns", at)
	for index, pattern := range got.Patterns {
		module, present := o.linked.Module(pattern.Module)
		require.True(t, present, "%s missing module for pattern", at)
		require.GreaterOrEqual(t, pattern.Index, 0, "%s pattern index", at)
		require.Less(t, pattern.Index, len(module.Patterns), "%s pattern index", at)
		assert.Equal(t, want.Pattern[index], module.Patterns[pattern.Index].Expression, "%s pattern expression", at)
		assert.Equal(t, messages.patterns[want.Pattern[index]], pattern.ErrorMessage, "%s pattern message", at)
	}
}

// compareLeafref renders the compiled path to compare with the oracle's
// original syntax, and checks each of its namespaces with goyang's lexical
// prefix lookup. This uses the typed result without a second path parser.
func (o *textSchemaOracle) compareLeafref(want *gyang.YangType, got *model.Leafref, leaf *gyang.Entry, namespace, at string) {
	t := o.t
	t.Helper()
	scope := o.modules.Modules[got.Origin.Source]
	if scope == nil {
		scope = o.modules.SubModules[got.Origin.Source]
	}
	require.NotNil(t, scope, "%s leafref's source module", at)
	assert.Equal(t, textOwner(scope), got.Origin.Module, "%s leafref's source owner", at)
	if leaf.Node != nil {
		for _, statement := range leaf.Node.Statement().SubStatements() {
			if statement.Keyword != "type" || statement.Argument != "leafref" {
				continue
			}
			// A direct path is written in the leaf's lexical module. Each
			// typedef and each deviation supplies its own lexical module.
			root := gyang.RootNode(leaf.Node)
			assert.Equal(t, root.Name, got.Origin.Source, "%s direct leafref source", at)
		}
	}
	checkName := func(name model.PathName) string {
		expectedOwner := namespace
		text := name.Name.Local
		if name.Prefix != "" {
			owner := gyang.FindModuleByPrefix(scope, name.Prefix)
			require.NotNil(t, owner, "%s prefix %s", at, name.Prefix)
			expectedOwner = textOwner(owner)
			text = name.Prefix + ":" + text
		}
		assert.Equal(t, expectedOwner, name.Name.Module, "%s owner of step %s", at, text)
		return text
	}
	var reconstructed strings.Builder
	if got.Absolute {
		assert.Zero(t, got.Up, "%s parent steps in absolute path", at)
		reconstructed.WriteByte('/')
	} else {
		assert.Positive(t, got.Up, "%s parent steps in relative path", at)
		reconstructed.WriteString(strings.Repeat("../", got.Up))
	}
	for index, step := range got.Steps {
		if index != 0 {
			reconstructed.WriteByte('/')
		}
		reconstructed.WriteString(checkName(step.Name))
		for _, key := range step.Keys {
			reconstructed.WriteByte('[')
			reconstructed.WriteString(checkName(key.Name))
			reconstructed.WriteString("=current()/")
			reconstructed.WriteString(strings.Repeat("../", key.Up))
			for index, node := range key.Nodes {
				if index != 0 {
					reconstructed.WriteByte('/')
				}
				reconstructed.WriteString(checkName(node))
			}
			reconstructed.WriteByte(']')
		}
	}
	assert.Equal(t, strings.Join(strings.Fields(want.Path), ""), reconstructed.String(), "%s reconstructed leafref path", at)
}

func textOwner(module *gyang.Module) string {
	if module.BelongsTo != nil {
		return module.BelongsTo.Name
	}
	return module.Name
}

// The text oracle reads source restrictions that goyang's resolved type drops.
type textMessages struct {
	rangeText  string
	lengthText string
	patterns   map[string]string
}

func textLeafType(leaf *gyang.Entry) *gyang.Type {
	switch node := leaf.Node.(type) {
	case *gyang.Leaf:
		return node.Type
	case *gyang.LeafList:
		return node.Type
	default:
		return nil
	}
}

func textTypeStatement(leaf *gyang.Entry, want *gyang.YangType) *gyang.Type {
	var find func(*gyang.Type, int) *gyang.Type
	find = func(typ *gyang.Type, depth int) *gyang.Type {
		if typ == nil || typ.YangType == nil || depth > 16 {
			return nil
		}
		if typ.YangType == want {
			return typ
		}
		for _, member := range typ.Type {
			if found := find(member, depth+1); found != nil {
				return found
			}
		}
		return find(textBaseType(typ), depth+1)
	}
	return find(textLeafType(leaf), 0)
}

func textBaseType(typ *gyang.Type) *gyang.Type {
	if typ.YangType == nil || typ.YangType.Base == typ {
		return nil
	}
	return typ.YangType.Base
}

func textConstraintMessages(typ *gyang.Type) textMessages {
	messages := textMessages{patterns: make(map[string]string)}
	var rangeRead, lengthRead bool
	for depth := 0; typ != nil && depth <= 16; depth++ {
		if !rangeRead && typ.Range != nil {
			rangeRead = true
			if message := typ.Range.ErrorMessage; message != nil {
				messages.rangeText = message.Name
			}
		}
		if !lengthRead && typ.Length != nil {
			lengthRead = true
			if message := typ.Length.ErrorMessage; message != nil {
				messages.lengthText = message.Name
			}
		}
		for _, restriction := range typ.Pattern {
			if restriction.ErrorMessage != nil && messages.patterns[restriction.Name] == "" {
				messages.patterns[restriction.Name] = restriction.ErrorMessage.Name
			}
		}
		typ = textBaseType(typ)
	}
	return messages
}

func textEnumHelp(typ *gyang.Type, help map[string]string, depth int) {
	if typ == nil || depth > 16 {
		return
	}
	for _, value := range typ.Enum {
		if help[value.Name] != "" {
			continue
		}
		for _, extension := range value.Extensions {
			_, name, qualified := strings.Cut(extension.Keyword, ":")
			if qualified && name == "help" {
				help[value.Name] = strings.Join(strings.Fields(extension.Argument), " ")
				break
			}
		}
	}
	for _, member := range typ.Type {
		textEnumHelp(member, help, depth+1)
	}
	textEnumHelp(textBaseType(typ), help, depth+1)
}
