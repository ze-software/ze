// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: reference_path.go -- the grammar and namespace rules shared with the text loader.
// Related: enum_assignment.go -- the authoritative enumeration value assignment.

package compiler

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// emitType reads the resolved type of a declaration and the metadata goyang
// leaves on its source statements. Namespace is the instantiating module.
// An empty namespace leaves unprefixed paths in grouping prototypes open
// for instantiation. Only the output module's pattern table can be extended.
func emitType(declared *gyang.Type, namespace string, module *model.Module) (*model.Type, error) {
	patterns := module.Patterns
	compiled, err := emitResolvedType(declared, namespace, module.Name, &patterns, 0, true)
	if err != nil {
		return nil, err
	}
	module.Patterns = patterns
	return compiled, nil
}

// emitResolvedType recurses through declared union members up to typeDepthMax.
func emitResolvedType(declared *gyang.Type, namespace, module string, patterns *[]model.Pattern, depth int, includeDefaultBase bool) (*model.Type, error) {
	if declared == nil {
		return nil, fmt.Errorf("compile YANG type: no type statement")
	}
	if depth > typeDepthMax {
		return nil, fmt.Errorf("%s: union type nesting exceeds %d", gyang.Source(declared), typeDepthMax)
	}
	typ := declared.YangType
	if typ == nil {
		return nil, fmt.Errorf("%s: unresolved YANG type %q", gyang.Source(declared), declared.Name)
	}
	kind, err := emitTypeKind(typ.Kind)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", gyang.Source(declared), err)
	}
	chain, err := emitTypedefChain(declared)
	if err != nil {
		return nil, err
	}
	messages := typeConstraintMessages(declared)
	compiled := &model.Type{
		Name:           typ.Name,
		Kind:           kind,
		TypedefChain:   chain,
		Ranges:         emitIntervals(typ.Range),
		Lengths:        emitIntervals(typ.Length),
		RangeMessage:   messages.Range(),
		LengthMessage:  messages.Length(),
		FractionDigits: uint8(typ.FractionDigits),
		Units:          typ.Units,
		Default:        typ.Default,
		HasDefault:     typ.HasDefault,
	}
	if base := typ.Base; includeDefaultBase && typ.HasDefault && base != nil && base.YangType != nil && base.YangType != typ {
		compiled.TypedefDefaultBase, err = emitResolvedType(base, namespace, module, patterns, depth, false)
		if err != nil {
			return nil, err
		}
	}
	// Populate only kinds with payloads that need source or resolution context.
	//exhaustive:ignore
	switch kind {
	case model.TypeEnumeration:
		compiled.Enums, err = emitEnums(declared)
	case model.TypeBits:
		compiled.Bits, err = emitBits(declared)
	case model.TypeLeafref:
		compiled.RequireInstance = !typ.OptionalInstance
		compiled.Leafref, err = emitLeafref(declared, namespace)
	case model.TypeIdentityref:
		compiled.Identityref, err = emitIdentityref(declared)
	case model.TypeInstanceIdentifier:
		compiled.RequireInstance = !typ.OptionalInstance
	}
	if err != nil {
		return nil, err
	}
	members := unionStatements(declared)
	if len(typ.Type) != 0 && len(members) == 0 {
		return nil, fmt.Errorf("%s: no statements for resolved members of union %q", gyang.Source(declared), declared.Name)
	}
	for _, statement := range members {
		emitted, emitErr := emitResolvedType(statement, namespace, module, patterns, depth+1, includeDefaultBase)
		if emitErr != nil {
			return nil, emitErr
		}
		compiled.Union = append(compiled.Union, emitted)
	}
	for _, expression := range typ.Pattern {
		pattern := emitPatternStatement(declared, expression)
		if pattern == nil {
			return nil, fmt.Errorf("%s: no statement for resolved pattern %q", gyang.Source(declared), expression)
		}
		index := recordPattern(patterns, pattern)
		compiled.Patterns = append(compiled.Patterns, model.PatternRef{
			Module:       module,
			Index:        index,
			Invert:       valueText(pattern.Modifier) == "invert-match",
			ErrorMessage: messages.Pattern(expression),
		})
	}
	return compiled, nil
}

// unionStatements reads the declared members, since goyang merges members
// with equal lexical constraints even if their typedefs name different
// reference sources. Each statement still holds its own resolved type.
func unionStatements(declared *gyang.Type) []*gyang.Type {
	for typ := declared; typ != nil; typ = typedefStatement(typ) {
		if len(typ.Type) != 0 {
			return typ.Type
		}
	}
	return nil
}

func emitTypeKind(kind gyang.TypeKind) (model.TypeKind, error) {
	switch kind {
	case gyang.Ynone:
		return model.TypeUnspecified, fmt.Errorf("YANG type has no resolved base kind")
	case gyang.Yint8:
		return model.TypeInt8, nil
	case gyang.Yint16:
		return model.TypeInt16, nil
	case gyang.Yint32:
		return model.TypeInt32, nil
	case gyang.Yint64:
		return model.TypeInt64, nil
	case gyang.Yuint8:
		return model.TypeUint8, nil
	case gyang.Yuint16:
		return model.TypeUint16, nil
	case gyang.Yuint32:
		return model.TypeUint32, nil
	case gyang.Yuint64:
		return model.TypeUint64, nil
	case gyang.Ybinary:
		return model.TypeBinary, nil
	case gyang.Ybits:
		return model.TypeBits, nil
	case gyang.Ybool:
		return model.TypeBoolean, nil
	case gyang.Ydecimal64:
		return model.TypeDecimal64, nil
	case gyang.Yempty:
		return model.TypeEmpty, nil
	case gyang.Yenum:
		return model.TypeEnumeration, nil
	case gyang.Yidentityref:
		return model.TypeIdentityref, nil
	case gyang.YinstanceIdentifier:
		return model.TypeInstanceIdentifier, nil
	case gyang.Yleafref:
		return model.TypeLeafref, nil
	case gyang.Ystring:
		return model.TypeString, nil
	case gyang.Yunion:
		return model.TypeUnion, nil
	default:
		// The set is open to kinds a future goyang version supplies.
		return model.TypeUnspecified, fmt.Errorf("unsupported YANG base type kind %d", kind)
	}
}

func emitTypedefChain(declared *gyang.Type) ([]model.Typedef, error) {
	var chain []model.Typedef
	for base := typedefStatement(declared); base != nil; base = typedefStatement(base) {
		if definition, ok := base.ParentNode().(*gyang.Typedef); ok {
			extensions, err := emitExtensions(definition.Extensions, func(*gyang.Statement) *gyang.Module {
				return gyang.RootNode(definition)
			})
			if err != nil {
				return nil, err
			}
			origin := emitOrigin(definition)
			chain = append(chain, model.Typedef{
				Name:        model.QualifiedName{Module: origin.Module, Local: definition.Name},
				Origin:      origin,
				Extensions:  extensions,
				Help:        textHelpExtension(definition),
				Description: valueText(definition.Description),
			})
		}
	}
	return chain, nil
}

func emitIntervals(intervals gyang.YangRange) []model.Interval {
	if len(intervals) == 0 {
		// An unconstrained type has no interval records.
		return nil
	}
	out := make([]model.Interval, len(intervals))
	for index, interval := range intervals {
		out[index] = model.Interval{Min: emitNumber(interval.Min), Max: emitNumber(interval.Max)}
	}
	return out
}

func emitNumber(number gyang.Number) model.Number {
	return model.Number{Magnitude: number.Value, FractionDigits: number.FractionDigits, Negative: number.Negative}
}

func emitPatternStatement(declared *gyang.Type, expression string) *gyang.Pattern {
	for node := declared; node != nil; node = typedefStatement(node) {
		for _, pattern := range node.Pattern {
			if pattern.Name == expression {
				return pattern
			}
		}
	}
	// refuse-by-default: guards emitResolvedType -- every resolved XSD pattern has a declaration.
	return nil
}

func recordPattern(patterns *[]model.Pattern, declaration *gyang.Pattern) int {
	for index, pattern := range *patterns {
		if pattern.Expression == declaration.Name {
			return index
		}
	}
	index := len(*patterns)
	*patterns = append(*patterns, model.Pattern{Expression: declaration.Name, Origin: emitOrigin(declaration)})
	return index
}

func emitEnums(declared *gyang.Type) ([]model.Enum, error) {
	assigned, err := parseEnumAssignment(declared)
	if err != nil {
		return nil, err
	}
	summaries := make(map[string]string)
	collectEnumSummaries(declared, summaries, 0)
	names := assigned.namesByValue()
	out := make([]model.Enum, 0, len(names))
	for _, name := range names {
		value, held := assigned.Value(name)
		if !held {
			return nil, fmt.Errorf("%s: enum %q has no assigned value", gyang.Source(declared), name)
		}
		enum := model.Enum{Name: name, Value: int32(value), Help: summaries[name]}
		for node := declared; node != nil; node = typedefStatement(node) {
			for _, member := range node.Enum {
				if member.Name != name {
					continue
				}
				enum.IfFeature = enum.IfFeature || len(member.IfFeature) > 0
				if enum.Origin.Module == "" {
					enum.Origin = emitOrigin(member)
				}
				if enum.Description == "" {
					enum.Description = valueText(member.Description)
				}
			}
		}
		out = append(out, enum)
	}
	return out, nil
}

func emitBits(declared *gyang.Type) ([]model.Bit, error) {
	assigned := declared.YangType.Bit
	if assigned == nil {
		return nil, fmt.Errorf("%s: bits type has no assigned positions", gyang.Source(declared))
	}
	// The text validator looks up bits by name. Read the same direction of
	// goyang's map so aliases of one position retain their separate names.
	names := assigned.Names()
	out := make([]model.Bit, 0, len(names))
	for _, name := range names {
		bit := model.Bit{Name: name, Position: uint32(assigned.Value(name))}
		for node := declared; node != nil; node = typedefStatement(node) {
			for _, member := range node.Bit {
				if member.Name != name {
					continue
				}
				bit.IfFeature = bit.IfFeature || len(member.IfFeature) > 0
				if bit.Origin.Module == "" {
					bit.Origin = emitOrigin(member)
				}
				if bit.Description == "" {
					bit.Description = valueText(member.Description)
				}
			}
		}
		out = append(out, bit)
	}
	slices.SortStableFunc(out, func(left, right model.Bit) int {
		return cmp.Compare(left.Position, right.Position)
	})
	return out, nil
}

func emitLeafref(declared *gyang.Type, namespace string) (*model.Leafref, error) {
	statement := pathDefinition(declared)
	if statement == nil {
		return nil, &leafrefSyntaxError{err: configyang.ErrMissingLeafrefPath}
	}
	text := statement.Path.Name
	if text == "" {
		return nil, &leafrefSyntaxError{err: configyang.ErrMissingLeafrefPath}
	}
	parsed, err := parsePathArg(text)
	if err != nil {
		return nil, &leafrefSyntaxError{err: fmt.Errorf("leafref path %q does not parse: %w", text, err)}
	}
	ref := &model.Leafref{
		Text: text, Origin: emitOrigin(statement.Path), Absolute: parsed.up == 0, Up: parsed.up,
		InGrouping: pathWrittenInGrouping(statement),
	}
	for _, step := range parsed.steps {
		name, nameErr := emitPathName(statement, namespace, step.node)
		if nameErr != nil {
			return nil, nameErr
		}
		emitted := model.PathStep{Name: name}
		for _, key := range step.keys {
			name, keyErr := emitPathName(statement, namespace, key.node)
			if keyErr != nil {
				return nil, keyErr
			}
			predicate := model.PathKey{Name: name, Up: key.up}
			for _, node := range key.nodes {
				name, nodeErr := emitPathName(statement, namespace, node)
				if nodeErr != nil {
					return nil, nodeErr
				}
				predicate.Nodes = append(predicate.Nodes, name)
			}
			emitted.Keys = append(emitted.Keys, predicate)
		}
		ref.Steps = append(ref.Steps, emitted)
	}
	return ref, nil
}

// pathWrittenInGrouping checks the lexical scope of a path declaration.
func pathWrittenInGrouping(statement *gyang.Type) bool {
	for owner := statement.ParentNode(); owner != nil; owner = owner.ParentNode() {
		if _, grouping := owner.(*gyang.Grouping); grouping {
			return true
		}
	}
	return false
}

func emitPathName(statement *gyang.Type, namespace, name string) (model.PathName, error) {
	prefix := nodePrefix(name)
	if prefix != "" {
		if gyang.RootNode(statement) == nil {
			return model.PathName{}, fmt.Errorf("%s: leafref path %q has no declaration module", gyang.Source(statement.Path), statement.Path.Name)
		}
		module := gyang.FindModuleByPrefix(statement, prefix)
		namespace = ""
		if module != nil {
			namespace = belongingModule(module)
		}
	}
	return model.PathName{Name: model.QualifiedName{Module: namespace, Local: localName(name)}, Prefix: prefix}, nil
}

func emitIdentityref(declared *gyang.Type) (*model.Identityref, error) {
	base := declared.YangType.IdentityBase
	if base == nil {
		return nil, fmt.Errorf("%s: identityref has no resolved base", gyang.Source(declared))
	}
	owner := emitOrigin(base).Module
	for node := declared; node != nil; node = typedefStatement(node) {
		if node.IdentityBase != nil {
			return &model.Identityref{
				Base:   model.QualifiedName{Module: owner, Local: base.Name},
				Origin: emitOrigin(node.IdentityBase),
			}, nil
		}
	}
	return nil, fmt.Errorf("%s: identityref has no base statement", gyang.Source(declared))
}

// emitOrigin distinguishes the owning module from the source that contains
// the statement so declarations in submodules retain their provenance.
func emitOrigin(node gyang.Node) model.Origin {
	if node == nil {
		// An implicit declaration can have no source statement.
		return model.Origin{}
	}
	origin := model.Origin{Location: emitStatementLocation(node.Statement())}
	if root := gyang.RootNode(node); root != nil {
		origin.Module = belongingModule(root)
		origin.Source = root.Name
	}
	return origin
}

func emitStatementLocation(statement *gyang.Statement) model.Location {
	if statement == nil {
		return model.Location{}
	}
	location := statement.Location()
	if location == "unknown" {
		return model.Location{}
	}
	fileLine, columnText, hasColumn := strings.CutLast(location, ":")
	if !hasColumn {
		return model.Location{File: location}
	}
	column, columnErr := strconv.Atoi(columnText)
	if columnErr != nil {
		return model.Location{File: location}
	}
	if lineText, noFilename := strings.CutPrefix(fileLine, "line "); noFilename {
		line, lineErr := strconv.Atoi(lineText)
		if lineErr != nil {
			return model.Location{File: location}
		}
		return model.Location{Line: line, Column: column}
	}
	file, lineText, hasLine := strings.CutLast(fileLine, ":")
	if !hasLine {
		return model.Location{File: location}
	}
	line, lineErr := strconv.Atoi(lineText)
	if lineErr != nil {
		return model.Location{File: location}
	}
	return model.Location{File: file, Line: line, Column: column}
}

type leafrefSyntaxError struct{ err error }

func (e *leafrefSyntaxError) Error() string { return e.err.Error() }
func (e *leafrefSyntaxError) Unwrap() error { return e.err }
