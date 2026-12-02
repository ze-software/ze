// Design: docs/architecture/api/commands.md — command argument definitions
// Related: node.go — the command tree that carries the definitions
// Related: argvalidate.go — validation of a token against a definition

package command

import (
	"errors"
	"fmt"
	"iter"
	"maps"
	"regexp"
	"slices"

	"github.com/ze-software/ze/internal/core/suggest"
)

// ErrArgDef is wrapped by every refusal of an argument definition
// constructor.
var ErrArgDef = errors.New("invalid command argument definition")

// ArgDef declares a typed argument for an operational command, extracted from
// YANG leaves inside ze:command containers. Drives completion, validation,
// and documentation from a single source.
//
// Only the constructors (NewStringArg, NewUintArg, NewEnumArg, NewUnionArg,
// NewFlagArg) build one, and every field is private, so a definition whose
// kind and payload disagree, or whose ranges overlap or descend, cannot be
// written outside this package. The constructors copy their input slices and
// the accessors expose no slice, so a validated definition cannot be changed
// through an alias.
//
// The zero value, ArgDef{}, compiles anywhere and is NOT a definition: it
// would otherwise read as an unrestricted string. ValidateArgs and
// ValidateArgString refuse it with an error (the constructed marker).
//
// A value is immutable after construction, so it is safe for concurrent use.
type ArgDef struct {
	name           string
	kind           ArgKind
	enumValues     []string         // ArgEnum names; for ArgUnion the flattened names of its enum members
	uintBits       int              // 8, 16, 32 or 64, for ArgUint
	ranges         []UintRange      // ArgUint value ranges, ascending and disjoint (nil = the whole width)
	lengths        []UintRange      // ArgString character-count ranges, ascending and disjoint (nil = any length)
	patterns       []*regexp.Regexp // ArgString patterns, all must match unless inverted (nil = any string)
	patternInverts []bool           // true for ArgString patterns with YANG modifier invert-match
	unionDefs      []ArgDef         // ArgUnion members, tried in order
	mandatory      bool

	// The error-message of each restriction (ArgOptions): rangeMessage of the
	// ranges, lengthMessage of the lengths, patternMessages[i] of patterns[i].
	rangeMessage    string
	lengthMessage   string
	patternMessages []string

	// enumHelp is the one-line ze:help of each enum value, by name, which a
	// refusal lists beside the value (ArgOptions.EnumHelp); for ArgUnion it is
	// its enum members' help merged. A value missing from it declares none.
	enumHelp map[string]string

	// formatText says in words what form a pattern accepts, and formatType
	// names the typedef the pattern comes from (ArgOptions.FormatText,
	// FormatType). A pattern refusal reads them, never the expression.
	formatText string
	formatType string

	// rest marks a free-text leaf, from its ze:rest-of-line statement: it takes
	// every word left on the line, joined by one space, and no word it takes is
	// read as a keyword (ValidateArgs). Only an ArgString can carry it, and a
	// command declares at most one; ValidateArgs refuses any other shape.
	rest bool

	// keywordOnly marks a leaf given by its keyword and never by position,
	// from its ze:keyword-only statement. ValidateArgs binds it in the keyword
	// phase alone: no spare token is offered to it, and it is never counted as
	// a definition a spare token could have been typed for. The usage line
	// writes its keyword in front of the value, mandatory or not.
	keywordOnly bool

	// positionalOnly requires a value in the order the command declares it.
	// A command using this placement declares only required positional leaves.
	positionalOnly bool

	// shortHelp is the leaf's one-line summary, from its ze:help statement, and
	// description is the long explanation, from its description statement.
	// Neither is derived from the other: a leaf that declares one text leaves
	// the other empty, and every reader prints the one it has.
	shortHelp   string
	description string
	// typeName retains the source YANG type, including a typedef's name, for
	// command metadata. Validation continues to use the constructed kind.
	typeName string

	// anchor names the path keyword this value follows, and it is set when the
	// leaf is declared by a container ABOVE the command rather than by the
	// command itself: `request interface <name> down` declares `name` on
	// `interface`, so the anchor is `interface`.
	//
	// It is empty for a leaf the command declares. Such a leaf follows the
	// container whose name it repeats, and trails the last keyword when it
	// repeats none, which is the rule the renderer already applied.
	//
	// The anchor decides where a value is printed (usageAnchor) and where the
	// dispatcher reads it: matchCommandTokens binds the bare token after the
	// anchor keyword to the leaf anchored there (anchoredDef,
	// internal/component/plugin/server), and the web admin form prints a
	// posted value at that same place (commandArguments,
	// internal/component/web).
	anchor string

	// constructed is true for every value a constructor returned. It is the
	// guard that tells a definition from the zero value (D-4).
	constructed bool
}

// ArgOptions carries the parts of a definition every kind shares. None of them
// bears an invariant, so the struct is plain data.
type ArgOptions struct {
	Mandatory      bool   // the YANG leaf has mandatory true
	ShortHelp      string // the ze:help summary
	Description    string // the YANG description
	TypeName       string // the source YANG type name, including a named typedef
	Anchor         string // the keyword of the container above the command that declares the leaf
	Rest           bool   // the leaf has ze:rest-of-line: it takes every remaining word
	KeywordOnly    bool   // the leaf has ze:keyword-only: no positional word fills it
	PositionalOnly bool   // the leaf has ze:positional-only: never read its own keyword

	// The RFC 7950 Section 7.5.4.1 error-message of each restriction, which a
	// refusal of that restriction carries after its own text. "" declares none.
	RangeMessage    string   // of the ArgUint range
	LengthMessage   string   // of the ArgString length
	PatternMessages []string // of each ArgString pattern, in the patterns' order; nil declares none
	PatternInverts  []bool   // invert-match flag for each ArgString pattern, in the patterns' order; nil means none inverted

	// What a value refusal lists and says (ValueArgumentError). EnumHelp is the
	// one-line ze:help of each ArgEnum value, by name; nil declares none.
	// FormatText is the form an ArgString pattern accepts, in words, and
	// FormatType the name of the typedef that declares the pattern; "" for none.
	EnumHelp   map[string]string
	FormatText string
	FormatType string
}

// NewStringArg builds an ArgString definition. lengths are character-count
// ranges and patterns the compiled patterns that must all match; either may be
// nil. It refuses an empty name, a nil pattern, and lengths that are not
// ascending and disjoint. The definition takes ownership of the compiled
// patterns: the caller MUST NOT call Longest on one afterwards, because that
// would change what the definition accepts.
func NewStringArg(name string, lengths []UintRange, patterns []*regexp.Regexp, opts ArgOptions) (ArgDef, error) {
	if err := checkArgName(name); err != nil {
		return ArgDef{}, err
	}
	// RFC 7950 Section 9.4.4: "If multiple values or ranges are given, they
	// all MUST be disjoint and MUST be in ascending order."
	if err := checkParts(name, "length", lengths, maxUint(64)); err != nil {
		return ArgDef{}, err
	}
	for i, pattern := range patterns {
		if pattern == nil {
			return ArgDef{}, fmt.Errorf("%w: %s: pattern %d is nil", ErrArgDef, name, i)
		}
	}
	// A message list that does not pair one message with each pattern would
	// give a refusal another pattern's message.
	if opts.PatternMessages != nil && len(opts.PatternMessages) != len(patterns) {
		return ArgDef{}, fmt.Errorf("%w: %s: %d pattern messages for %d patterns", ErrArgDef, name, len(opts.PatternMessages), len(patterns))
	}
	if opts.PatternInverts != nil && len(opts.PatternInverts) != len(patterns) {
		return ArgDef{}, fmt.Errorf("%w: %s: %d pattern invert flags for %d patterns", ErrArgDef, name, len(opts.PatternInverts), len(patterns))
	}
	def := newArgDef(name, ArgString, opts)
	def.lengths = slices.Clone(lengths)
	def.patterns = slices.Clone(patterns)
	def.patternInverts = slices.Clone(opts.PatternInverts)
	def.patternMessages = slices.Clone(opts.PatternMessages)
	def.formatText = opts.FormatText
	def.formatType = opts.FormatType
	return def, nil
}

// acceptedValues answers the enum values of d, an ArgEnum or ArgUnion, with the
// help each declares, in the order the definition holds them: the list a value
// refusal writes.
func acceptedValues(d *ArgDef) []suggest.Value {
	values := make([]suggest.Value, 0, len(d.enumValues))
	for _, name := range d.enumValues {
		values = append(values, suggest.Value{Name: name, Help: d.enumHelp[name]})
	}
	return values
}

// NewUintArg builds an ArgUint definition of the given width. ranges may be
// nil, meaning the whole width. It refuses an empty name, a width outside
// {8, 16, 32, 64}, a range above the width, and ranges that are not ascending
// and disjoint.
func NewUintArg(name string, bits int, ranges []UintRange, opts ArgOptions) (ArgDef, error) {
	if err := checkArgName(name); err != nil {
		return ArgDef{}, err
	}
	switch bits {
	case 8, 16, 32, 64:
	default:
		return ArgDef{}, fmt.Errorf("%w: %s: width %d is not 8, 16, 32 or 64", ErrArgDef, name, bits)
	}
	// RFC 7950 Section 9.2.4: "If multiple values or ranges are given, they
	// all MUST be disjoint and MUST be in ascending order."
	if err := checkParts(name, "range", ranges, maxUint(bits)); err != nil {
		return ArgDef{}, err
	}
	def := newArgDef(name, ArgUint, opts)
	def.uintBits = bits
	def.ranges = slices.Clone(ranges)
	return def, nil
}

// NewEnumArg builds an ArgEnum definition over values, in the order given. It
// refuses an empty name, an empty value list and an empty value.
func NewEnumArg(name string, values []string, opts ArgOptions) (ArgDef, error) {
	if err := checkArgName(name); err != nil {
		return ArgDef{}, err
	}
	if len(values) == 0 {
		return ArgDef{}, fmt.Errorf("%w: %s: an enumeration needs at least one value", ErrArgDef, name)
	}
	for i, value := range values {
		if value == "" {
			return ArgDef{}, fmt.Errorf("%w: %s: enum value %d is empty", ErrArgDef, name, i)
		}
	}
	def := newArgDef(name, ArgEnum, opts)
	def.enumValues = slices.Clone(values)
	def.enumHelp = maps.Clone(opts.EnumHelp)
	return def, nil
}

// NewUnionArg builds an ArgUnion definition over members, tried in order. Its
// enum values are the names of its enum members, flattened in member order. It
// refuses an empty name and a member no constructor built. A union of no
// members is a definition: it is what a union of types no command argument
// can carry lowers to, and it accepts no value.
func NewUnionArg(name string, members []ArgDef, opts ArgOptions) (ArgDef, error) {
	if err := checkArgName(name); err != nil {
		return ArgDef{}, err
	}
	var values []string
	var help map[string]string
	for i := range members {
		if !members[i].constructed {
			return ArgDef{}, fmt.Errorf("%w: %s: union member %d was not built by a constructor", ErrArgDef, name, i)
		}
		if members[i].kind != ArgEnum {
			continue
		}
		values = append(values, members[i].enumValues...)
		for value, text := range members[i].enumHelp {
			if help == nil {
				help = make(map[string]string)
			}
			help[value] = text
		}
	}
	def := newArgDef(name, ArgUnion, opts)
	def.unionDefs = slices.Clone(members)
	def.enumValues = values
	def.enumHelp = help
	return def, nil
}

// NewFlagArg builds an ArgFlag definition: the keyword alone is the argument.
// It refuses an empty name.
func NewFlagArg(name string, opts ArgOptions) (ArgDef, error) {
	if err := checkArgName(name); err != nil {
		return ArgDef{}, err
	}
	return newArgDef(name, ArgFlag, opts), nil
}

// newArgDef answers a constructed definition of kind carrying opts, with no
// payload. Every constructor starts from it, after its checks passed.
func newArgDef(name string, kind ArgKind, opts ArgOptions) ArgDef {
	return ArgDef{
		name:           name,
		kind:           kind,
		mandatory:      opts.Mandatory,
		shortHelp:      opts.ShortHelp,
		description:    opts.Description,
		typeName:       opts.TypeName,
		anchor:         opts.Anchor,
		rest:           opts.Rest,
		keywordOnly:    opts.KeywordOnly,
		positionalOnly: opts.PositionalOnly,
		rangeMessage:   opts.RangeMessage,
		lengthMessage:  opts.LengthMessage,
		constructed:    true,
	}
}

func checkArgName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: the name is empty", ErrArgDef)
	}
	return nil
}

// checkParts refuses parts whose bounds descend, that overlap or come out of
// order, or that exceed limit. The loop is bounded by the parts one YANG
// restriction declares.
func checkParts(name, what string, parts []UintRange, limit uint64) error {
	for i, part := range parts {
		if part.Min > part.Max {
			return fmt.Errorf("%w: %s: %s part %d..%d descends", ErrArgDef, name, what, part.Min, part.Max)
		}
		if part.Max > limit {
			return fmt.Errorf("%w: %s: %s part %d..%d exceeds %d", ErrArgDef, name, what, part.Min, part.Max, limit)
		}
		if i == 0 {
			continue
		}
		if part.Min <= parts[i-1].Max {
			return fmt.Errorf("%w: %s: %s parts %d..%d and %d..%d overlap or are not ascending",
				ErrArgDef, name, what, parts[i-1].Min, parts[i-1].Max, part.Min, part.Max)
		}
	}
	return nil
}

// maxUint answers the largest value an unsigned integer of bits holds.
func maxUint(bits int) uint64 {
	return ^uint64(0) >> (64 - bits)
}

// WithAnchor answers a copy of d anchored to the keyword of the container
// above the command that declares it. d itself is unchanged.
func (d ArgDef) WithAnchor(anchor string) ArgDef { //nolint:gocritic // hugeParam: this immutable value builder returns a copy and must not mutate its receiver.
	d.anchor = anchor
	return d
}

// Name answers the YANG leaf name, the keyword that introduces the value.
func (d ArgDef) Name() string { return d.name } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Kind answers the argument type category.
func (d ArgDef) Kind() ArgKind { return d.kind } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Mandatory reports whether the YANG leaf has mandatory true.
func (d ArgDef) Mandatory() bool { return d.mandatory } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// UintBits answers the width of an ArgUint, and 0 for every other kind.
func (d ArgDef) UintBits() int { return d.uintBits } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// ShortHelp answers the ze:help summary, empty when the leaf declares none.
func (d ArgDef) ShortHelp() string { return d.shortHelp } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Description answers the YANG description, empty when the leaf declares none.
func (d ArgDef) Description() string { return d.description } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// TypeName answers the source YANG type name, empty for a definition made
// without a source type. It does not choose or change the validation kind.
func (d ArgDef) TypeName() string { return d.typeName } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Anchor answers the keyword this value follows, empty for a leaf the command
// itself declares (see the anchor field).
func (d ArgDef) Anchor() string { return d.anchor } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Rest reports whether the leaf takes every word left on the line (see the
// rest field).
func (d ArgDef) Rest() bool { return d.rest } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// KeywordOnly reports whether the leaf is given only after its own keyword
// (see the keywordOnly field).
func (d ArgDef) KeywordOnly() bool { return d.keywordOnly } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// PositionalOnly reports that the argument belongs to a fixed sequence.
func (d ArgDef) PositionalOnly() bool { return d.positionalOnly } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// EnumValues yields the enum names, in declared order: an ArgEnum's own, or
// the flattened names of an ArgUnion's enum members.
func (d ArgDef) EnumValues() iter.Seq[string] { return slices.Values(d.enumValues) } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Ranges yields an ArgUint's value ranges, ascending; none means the whole
// width.
func (d ArgDef) Ranges() iter.Seq[UintRange] { return slices.Values(d.ranges) } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Lengths yields an ArgString's character-count ranges, ascending; none means
// any length.
func (d ArgDef) Lengths() iter.Seq[UintRange] { return slices.Values(d.lengths) } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// Patterns yields the source text of an ArgString's patterns. The compiled
// expressions stay private: a *regexp.Regexp has a mutating method, Longest.
func (d ArgDef) Patterns() iter.Seq[string] { //nolint:gocritic // hugeParam: keep the immutable value API's method set.
	return func(yield func(string) bool) {
		for _, pattern := range d.patterns {
			if !yield(pattern.String()) {
				return
			}
		}
	}
}

// UnionDefs yields an ArgUnion's members, in the order they are tried.
func (d ArgDef) UnionDefs() iter.Seq[ArgDef] { return slices.Values(d.unionDefs) } //nolint:gocritic // hugeParam: keep the immutable value API's method set.

// InvocationArg is what WriteInvocation reads of an argument: its name, the
// keyword it is anchored to, and whether it is a flag, whose keyword is the
// whole argument. Surface listers carry these placement facts without
// reconstructing validation definitions from type-name strings.
type InvocationArg struct {
	Name           string
	Anchor         string
	Flag           bool
	PositionalOnly bool
}

// InvocationArgs projects defs onto what WriteInvocation reads.
func InvocationArgs(defs []ArgDef) []InvocationArg {
	args := make([]InvocationArg, len(defs))
	for i := range defs {
		args[i] = InvocationArg{
			Name: defs[i].name, Anchor: defs[i].anchor, Flag: defs[i].kind == ArgFlag,
			PositionalOnly: defs[i].positionalOnly,
		}
	}
	return args
}
