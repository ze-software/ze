// Design: docs/architecture/api/commands.md — CLI pipe operators
// Detail: pipe.go — the parser and the document chain that read this catalog
// Related: completer.go — Tab completion, derived from here
// Related: docs/architecture/api/commands.md — the operator language this table defines
//
// pipe_catalog.go holds the ONE statement of the operator language: every
// operator, and what each one promises. Before it, the set was hand-copied into
// five surfaces and no two agreed — Tab completion had all sixteen, `ze help
// command --verbose` and the generated wiki page had ten, `ze pipe help` had a
// different ten, and column operators appeared in none of the lists a user or a
// tool could reach.
//
// Everything that names an operator MUST derive it from here
// (ai/rules/evidence.md).

package command

import "github.com/ze-software/ze/internal/core/textbuf"

// AnswerShape is what a command's answer holds, which decides which operators
// can act on it. The names match the answer head's item type on the wire
// (docs/architecture/api/wire-format.md), so a head and a declaration can be
// checked against each other.
//
// The head alone cannot be the contract: RenderRecords writes `doc` for a walk
// that ends within rpc.AnswerBufferThreshold and `map` or `tab` for one that
// passes it, so the same command answers `doc` at 200 rows and `tab` at 300.
// A command therefore DECLARES its shape and the head reports the shape of the
// answer in hand.
type AnswerShape uint8

const (
	// ShapeDoc is one document or one value. It has no rows, so no row
	// operator has anything to act on.
	ShapeDoc AnswerShape = iota
	// ShapeMap is rows that describe themselves, each carrying its own keys.
	ShapeMap
	// ShapeTab is rows read against column names the answer head declares.
	ShapeTab
	// ShapeBlob is text or bytes read as they are (Blob): a stored file, a
	// formatted config, a page of documentation. It has no rows and no fields,
	// so every data operator is refused by name. No answer head writes it: a
	// Blob travels in a `doc` answer as its JSON form, and the command's
	// declaration is what says the document is a blob.
	ShapeBlob
)

// allShapes is every shape, in wire order. It is the ONE statement of the
// population: anyShape, Shapes and ParseAnswerShape each read it, so a shape
// added to this list reaches all three.
var allShapes = []AnswerShape{ShapeDoc, ShapeMap, ShapeTab, ShapeBlob}

// String answers the wire spelling of the shape.
func (s AnswerShape) String() string {
	switch s {
	case ShapeMap:
		return "map"
	case ShapeTab:
		return "tab"
	case ShapeDoc:
		return "doc"
	case ShapeBlob:
		return "blob"
	default:
		panic("BUG: unknown answer shape")
	}
}

// AnswerShapeSpellings answers every shape's wire spelling, for a refusal that
// names what a declaration may say: "doc, map, tab or blob".
func AnswerShapeSpellings() string {
	var tb textbuf.Buffer
	for i, shape := range allShapes {
		switch {
		case i == 0:
		case i == len(allShapes)-1:
			tb.Str(" or ")
		default:
			tb.Str(", ")
		}
		tb.Str(shape.String())
	}
	return tb.String()
}

// ParseAnswerShape answers the shape a wire spelling names, and reports whether
// any shape names it. It is the reverse of String, and it reads String rather
// than a second literal, so the two can never disagree.
//
// A spelling no shape writes is REFUSED. It is not read as ShapeDoc, because a
// declaration arrives from another process: a plugin's typo would otherwise
// publish the operators of a document, and refuse the row operators the command
// actually supports, in silence.
//
// The comparison is exact. The wire spelling is lowercase, so "Doc" is a
// spelling no shape writes and is refused with the rest.
func ParseAnswerShape(spelling string) (AnswerShape, bool) {
	for _, shape := range allShapes {
		if shape.String() == spelling {
			return shape, true
		}
	}
	return ShapeDoc, false
}

// shapeSet is the set of shapes one operator acts on.
type shapeSet uint8

func setOf(shapes ...AnswerShape) shapeSet {
	var set shapeSet
	for _, shape := range shapes {
		set |= 1 << shape
	}
	return set
}

func (s shapeSet) has(shape AnswerShape) bool { return s&(1<<shape) != 0 }

// PipeClass separates operators that are answer-shape independent, operators
// that act on row data, and operators that act on a sequence of answers.
type PipeClass uint8

const (
	// ClassGlobal acts on the answer whatever it holds: the formats, paging,
	// and saving. Every output-producing command owes these on each surface
	// where the operator's LocalOnly contract permits it.
	ClassGlobal PipeClass = iota
	// ClassData acts on rows or fields. A command owes these only where its
	// shape supports them, and MUST refuse them by name where it does not.
	ClassData
	// ClassStream acts on a SEQUENCE of answers rather than on one, so it means
	// something only where a command keeps answering: the monitors.
	//
	// `log` was in the global class and was inert on both surfaces a tool
	// author uses. ApplyPipes calls it "handled by caller" and the exec channel
	// is not that caller, so a one-shot answer accepted the word and did
	// nothing with it. Publishing it as owed by every command asserted support
	// that could not exist for a command answering once: there is no second
	// update to append.
	ClassStream
)

// String answers the class name used in published documentation.
func (c PipeClass) String() string {
	switch c {
	case ClassGlobal:
		return "global"
	case ClassStream:
		return "stream"
	case ClassData:
		return "data"
	default:
		panic("BUG: unknown pipe class")
	}
}

// PipeArgKind is what an operator does with an argument, which ValidatePipes
// stated three separate times before this catalog existed.
type PipeArgKind uint8

const (
	// ArgNone takes no argument.
	ArgNone PipeArgKind = iota
	// ArgOptional takes an argument or none.
	ArgOptional
	// ArgText requires a non-empty argument.
	ArgText
	// ArgCount requires a positive whole number.
	ArgCount
	// ArgFields requires one or more field names.
	ArgFields
	// ArgPath requires a filesystem path.
	ArgPath
)

// The names of the pipe operators this package spells in more than one place:
// the catalog entry, the format selector, parsers, and the chain metadata.
const (
	pipeNameJSON      = "json"
	pipeNameText      = "text"
	pipeNameTable     = "table"
	pipeNameYAML      = "yaml"
	pipeNameCount     = "count"
	pipeNameFirst     = "first"
	pipeNameLast      = "last"
	pipeNameMatch     = "match"
	pipeNameSelect    = "select"
	pipeNameHide      = "hide"
	pipeNameGet       = "get"
	pipeNameWhere     = "where"
	pipeNameExclude   = "exclude"
	pipeNameSort      = "sort"
	pipeNameStatus    = "status"
	pipeNameSummary   = "summary"
	pipeNameDepth     = "depth"
	pipeNameRecursive = "recursive"
	pipeNameTranspose = "transpose"
	pipeNameVertical  = "vertical"
	pipeNameWide      = "wide"
)

// PipeCompletionGroup classifies pipe operators into the four functional groups
// Tab completion presents after a pipe character.
type PipeCompletionGroup uint8

const (
	pipeGroupUnspecified PipeCompletionGroup = iota
	// PipeGroupView covers subject views, sub-tree zoom, and depth expansion.
	PipeGroupView
	// PipeGroupFilter covers row filtering, searching, slicing, and counting.
	PipeGroupFilter
	// PipeGroupShape covers column shaping, sorting, IP enrichment, orientation, and delivery.
	PipeGroupShape
	// PipeGroupFormat covers output rendering formats.
	PipeGroupFormat
)

// String answers the completion group's published name.
func (g PipeCompletionGroup) String() string {
	switch g {
	case PipeGroupView:
		return "view"
	case PipeGroupFilter:
		return "filter"
	case PipeGroupShape:
		return "shape"
	case PipeGroupFormat:
		return "format"
	case pipeGroupUnspecified:
		panic("BUG: unspecified pipe completion group")
	default:
		panic("BUG: unknown pipe completion group")
	}
}

// String answers the argument kind's published name.
func (a PipeArgKind) String() string {
	switch a {
	case ArgOptional:
		return "optional"
	case ArgText:
		return "text"
	case ArgCount:
		return "count"
	case ArgFields:
		return "fields"
	case ArgPath:
		return "path"
	case ArgNone:
		return "none"
	default:
		panic("BUG: unknown pipe argument kind")
	}
}

// PipeRepeat says what a SECOND occurrence of the same operator in one chain
// means. Four different answers shipped before this was declared: the document
// data path composed, the document metadata path overwrote, the folded-filter
// path appended, and the column path replaced — so `display state | display
// address` recovered the field the first request had dropped.
type PipeRepeat uint8

const (
	// RepeatCompose narrows further: each occurrence applies in chain order.
	RepeatCompose PipeRepeat = iota
	// RepeatIdempotent means a second occurrence changes nothing.
	RepeatIdempotent
	// RepeatRefuse means a second occurrence is an error, because no answer to
	// "which one wins" is honest. Two orderings and two formats are the cases.
	RepeatRefuse
)

// String answers the repetition rule's published name.
func (r PipeRepeat) String() string {
	switch r {
	case RepeatIdempotent:
		return "idempotent"
	case RepeatRefuse:
		return "refuse"
	case RepeatCompose:
		return "compose"
	default:
		panic("BUG: unknown pipe repetition rule")
	}
}

// PipeOperator is one operator's whole contract.
type PipeOperator struct {
	// Name is the word an operator types after the pipe.
	Name string
	// Kind is the parser's internal tag.
	Kind pipeKind
	// Class decides whether every command owes this operator.
	Class PipeClass
	// Arg is what the operator does with an argument.
	Arg PipeArgKind
	// Repeat is what a second occurrence in one chain means.
	Repeat PipeRepeat
	// Group classifies this operator for grouped Tab completion after a pipe.
	Group PipeCompletionGroup
	// Description is the one line every published surface shows.
	Description string
	// NeedsAddressField marks an operator that acts on a field holding an IP
	// address. No shape says a field does, so these are refused until a command
	// declares one: applyResolve and applyOrigin otherwise guess by parsing
	// every value, and decorate anything that happens to parse.
	NeedsAddressField bool
	// LocalOnly marks an operator that MUST be expanded by the process the
	// operator started. A daemon-expanded remote chain refuses it at the
	// effect boundary because otherwise it would act with daemon privileges.
	LocalOnly bool
	// Presentation marks an operator that only presents the answer (the
	// formats, paging and `save`): it selects and reduces nothing, so the
	// trailing run of such operators is the part of a chain a client in another
	// process may render itself. Every operator that selects or reduces leaves
	// it false, which keeps that operator on the daemon's side.
	Presentation bool

	// shapes is the set this operator acts on.
	shapes shapeSet
	// override is the answer shape a command's own operation of the same name
	// is held to, and overrideNone for an operator no command may override.
	override overrideShape
}

// overrideShape is what a command's override of a generic operator must
// answer, so the override keeps the generic's answer shape
// (docs/architecture/api/commands.md, "Per-command declarations: what a
// command says about itself", the RegisterPipeFilters row). Every data
// operator states one: a command may override any
// operation that acts on its data, as long as the answer keeps the generic's
// data format (Thomas, 2026-11-20). A format, paging and `save` are the data
// format, and `log` is how the caller shows a stream of answers, so none of
// them states one and no command may declare their names.
//
// Its zero value refuses the override: a new catalog entry is not overridable
// until it states the shape an override is held to
// (TestEveryDataOperatorIsOverridable holds every data operator to stating it).
type overrideShape uint8

const (
	// overrideNone: no command may declare an operation of this name.
	overrideNone overrideShape = iota
	// overrideCount: one object holding an integer `count`, as applyCount
	// answers.
	overrideCount
	// overrideRowsAtMost: the command's rows, at most the N the operation
	// names, as applyFirst and applyLast answer.
	overrideRowsAtMost
	// overrideRows: the command's rows, the envelope every row-acting data
	// operator answers: applyMatch/applyExclude/applyWhere keep some rows,
	// applySort reorders rows, applySelect/applyHide shape fields, `fill`
	// changes no data, and applyResolve/applyOrigin add a field beside an
	// address. Which rows and which fields is the override's meaning, which no
	// check can read, so its own test holds it.
	overrideRows
	// overrideDocument: one JSON object document, as applyStatus and
	// applySummary answer.
	overrideDocument
	// overrideStructured: any valid structured JSON value (object, array, or
	// scalar), as applyGet, depth, and recursive answer.
	overrideStructured
)

// Applies answers whether this operator can act on an answer of that shape.
func (op PipeOperator) Applies(shape AnswerShape) bool { return op.shapes.has(shape) }

// Overridable answers whether a command may declare an operation of this
// operator's name, which then runs in the command's handler in place of the
// generic and is held to the generic's argument contract and answer shape.
func (op PipeOperator) Overridable() bool { return op.override != overrideNone }

// Renders reports whether this operator decides the FORM the answer is printed
// in, rather than which rows or fields it holds: `json`, `ndjson`, `table`,
// `text`, `yaml` and `raw`.
//
// It reads isFormatOp, the predicate the parser refuses a second format by, so
// the catalog and the parser cannot disagree about which operators render. The
// flag-register gate derives the flag spellings it bans from this
// (internal/component/command/grammar/flags.go, F3).
func (op PipeOperator) Renders() bool { return isFormatOp(op.Kind) }

// ArgHint answers the argument placeholder published surfaces show after the
// operator's name, so `ze pipe help`, root help and the generated pages spell
// an operator's argument the same way.
func (op PipeOperator) ArgHint() string {
	switch op.Arg {
	case ArgOptional:
		return "[<option>]"
	case ArgText:
		return "<text>"
	case ArgCount:
		return "<n>"
	case ArgFields:
		return "<field>..."
	case ArgPath:
		return "<path>"
	case ArgNone:
		return ""
	default:
		panic("BUG: unknown pipe argument kind")
	}
}

// Shapes answers the shapes this operator acts on, in wire order.
func (op PipeOperator) Shapes() []AnswerShape {
	var out []AnswerShape
	for _, shape := range allShapes {
		if op.shapes.has(shape) {
			out = append(out, shape)
		}
	}
	return out
}

// anyShape is every shape: the global class acts on an answer whatever it holds.
var anyShape = setOf(allShapes...)

// rowShapes are the shapes that carry rows. ShapeDoc is one value and has none,
// and ShapeBlob is bytes with no structure at all.
var rowShapes = setOf(ShapeMap, ShapeTab)

// tableOnlyShapes restricts an operator to tabular answers that carry a
// declared column order.
var tableOnlyShapes = setOf(ShapeTab)

// structuredShapes are every structured JSON shape. ShapeBlob is excluded so
// every ClassData operator refuses raw blobs by name.
var structuredShapes = setOf(ShapeDoc, ShapeMap, ShapeTab)

// pipeCatalog is the operator language, in the order published surfaces show
// it: the formats first, orientation and paging, then structured and row data
// operators.
var pipeCatalog = []PipeOperator{
	{Name: pipeNameJSON, Kind: pipeJSON, Class: ClassGlobal, Arg: ArgOptional, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "JSON output", Presentation: true},
	{Name: "ndjson", Kind: pipeNDJSON, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "One JSON object per line", Presentation: true},
	{Name: pipeNameTable, Kind: pipeTable, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "Render as table", Presentation: true},
	{Name: pipeNameText, Kind: pipeText, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "Space-aligned columns", Presentation: true},
	{Name: pipeNameYAML, Kind: pipeYAML, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "YAML output", Presentation: true},
	{Name: "raw", Kind: pipeRaw, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFormat, shapes: anyShape,
		Description: "Dispatcher JSON, unformatted", Presentation: true},
	{Name: pipeNameTranspose, Kind: pipeTranspose, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupShape, shapes: anyShape,
		Description: "Flip rows and columns across the screen", Presentation: true},
	{Name: pipeNameVertical, Kind: pipeVertical, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupShape, shapes: anyShape,
		Description: "Render each item as a stacked vertical block", Presentation: true},
	{Name: pipeNameWide, Kind: pipeWide, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupShape, shapes: anyShape,
		Description: "Keep horizontal columns without width-based flipping", Presentation: true},
	{Name: "no-more", Kind: pipeNoMore, Class: ClassGlobal, Arg: ArgNone, Repeat: RepeatIdempotent, Group: PipeGroupShape, shapes: anyShape,
		Description: "Disable paging", Presentation: true},
	{Name: "log", Kind: pipeLog, Class: ClassStream, Arg: ArgNone, Repeat: RepeatIdempotent, Group: PipeGroupShape, shapes: anyShape,
		Description: "Append each update instead of replacing it, where the command keeps answering"},
	{Name: "save", Kind: pipeSave, Class: ClassGlobal, Arg: ArgPath, Repeat: RepeatCompose, Group: PipeGroupShape, shapes: anyShape,
		Description: "Write the answer to a file", LocalOnly: true, Presentation: true},
	{Name: pipeNameStatus, Kind: pipeStatus, Class: ClassData, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupView, shapes: structuredShapes,
		Description: "Show health and status fields", override: overrideDocument},
	{Name: pipeNameSummary, Kind: pipeSummary, Class: ClassData, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupView, shapes: structuredShapes,
		Description: "Show compact overview and totals", override: overrideDocument},
	{Name: pipeNameGet, Kind: pipeGet, Class: ClassData, Arg: ArgText, Repeat: RepeatCompose, Group: PipeGroupView, shapes: structuredShapes,
		Description: "Extract a nested object, list, or scalar value and re-root it", override: overrideStructured},
	{Name: pipeNameDepth, Kind: pipeDepth, Class: ClassData, Arg: ArgCount, Repeat: RepeatRefuse, Group: PipeGroupView, shapes: structuredShapes,
		Description: "Expand nested structures up to depth N", override: overrideStructured},
	{Name: pipeNameRecursive, Kind: pipeRecursive, Class: ClassData, Arg: ArgNone, Repeat: RepeatIdempotent, Group: PipeGroupView, shapes: structuredShapes,
		Description: "Expand all nested structures without a depth limit", override: overrideStructured},
	{Name: pipeNameWhere, Kind: pipeWhere, Class: ClassData, Arg: ArgText, Repeat: RepeatCompose, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Keep rows matching a field comparison", override: overrideRows},
	{Name: pipeNameMatch, Kind: pipeMatch, Class: ClassData, Arg: ArgText, Repeat: RepeatCompose, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Keep the rows holding this text", override: overrideRows},
	{Name: pipeNameExclude, Kind: pipeExclude, Class: ClassData, Arg: ArgText, Repeat: RepeatCompose, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Drop the rows holding this text", override: overrideRows},
	{Name: pipeNameSort, Kind: pipeSort, Class: ClassData, Arg: ArgText, Repeat: RepeatRefuse, Group: PipeGroupShape, shapes: rowShapes,
		Description: "Sort rows by a field (ascending or desc)", override: overrideRows},
	{Name: pipeNameCount, Kind: pipeCount, Class: ClassData, Arg: ArgNone, Repeat: RepeatRefuse, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Count the rows", override: overrideCount},
	{Name: pipeNameFirst, Kind: pipeFirst, Class: ClassData, Arg: ArgCount, Repeat: RepeatCompose, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Take first N rows", override: overrideRowsAtMost},
	{Name: pipeNameLast, Kind: pipeLast, Class: ClassData, Arg: ArgCount, Repeat: RepeatCompose, Group: PipeGroupFilter, shapes: rowShapes,
		Description: "Take last N rows", override: overrideRowsAtMost},
	{Name: pipeNameSelect, Kind: pipeSelect, Class: ClassData, Arg: ArgFields, Repeat: RepeatCompose, Group: PipeGroupShape, shapes: rowShapes,
		Description: "Answer with these fields, in this order", override: overrideRows},
	{Name: pipeNameHide, Kind: pipeHide, Class: ClassData, Arg: ArgFields, Repeat: RepeatCompose, Group: PipeGroupShape, shapes: rowShapes,
		Description: "Drop these fields while keeping the rest", override: overrideRows},
	{Name: "fill", Kind: pipeFill, Class: ClassData, Arg: ArgOptional, Repeat: RepeatRefuse, Group: PipeGroupShape, shapes: tableOnlyShapes,
		Description: "Bring the remaining columns back, in the command's order or a named one", override: overrideRows},
	{Name: "resolve", Kind: pipeResolve, Class: ClassData, Arg: ArgNone, Repeat: RepeatIdempotent, Group: PipeGroupShape, shapes: rowShapes,
		Description: "Reverse DNS for IP addresses", NeedsAddressField: true, override: overrideRows},
	{Name: "origin", Kind: pipeOrigin, Class: ClassData, Arg: ArgNone, Repeat: RepeatIdempotent, Group: PipeGroupShape, shapes: rowShapes,
		Description: "ASN and network for IP addresses", NeedsAddressField: true, override: overrideRows},
}

// PipeOperatorCatalog answers every operator and its contract, in published
// order. It is the source every surface that names an operator MUST read.
func PipeOperatorCatalog() []PipeOperator {
	out := make([]PipeOperator, len(pipeCatalog))
	copy(out, pipeCatalog)
	return out
}

// pipeOperatorNames answers the operator words, in published order.
func pipeOperatorNames() []string {
	out := make([]string, 0, len(pipeCatalog))
	for _, op := range pipeCatalog {
		out = append(out, op.Name)
	}
	return out
}

// knownPipeOps maps operator names to their pipeKind, derived from the catalog
// so the parser and every published list cannot disagree.
var knownPipeOps = func() map[string]pipeKind {
	ops := make(map[string]pipeKind, len(pipeCatalog))
	for _, op := range pipeCatalog {
		ops[op.Name] = op.Kind
	}
	return ops
}()

// lookupPipeOperatorByName answers the catalog entry of a generic operator's
// name, and whether the catalog holds one.
func lookupPipeOperatorByName(name string) (PipeOperator, bool) {
	kind, known := knownPipeOps[name]
	if !known {
		return PipeOperator{}, false
	}
	return lookupPipeOperatorByKind(kind)
}

// declarable reports whether a is one of the closed argument kinds a command's
// own operation may state. A kind outside the vocabulary is a Ze defect in the
// declaration, refused when it is recorded.
func (a PipeArgKind) declarable() bool {
	switch a {
	case ArgNone, ArgOptional, ArgText, ArgCount, ArgFields, ArgPath:
		return true
	default:
		return false
	}
}

// declarableArgKinds is the closed argument vocabulary in published order:
// the kinds declarable accepts, each spelled by String.
var declarableArgKinds = [...]PipeArgKind{ArgNone, ArgOptional, ArgText, ArgCount, ArgFields, ArgPath}

// PipeArgKindNamed answers the argument kind a published spelling names
// ("none", "optional", "text", "count", "fields", "path"), the spelling a
// plugin's Stage 1 pipe operation states. false means the spelling is outside
// the vocabulary, and the declaration is refused: no kind is guessed for it.
func PipeArgKindNamed(spelling string) (PipeArgKind, bool) {
	for _, kind := range declarableArgKinds {
		if kind.String() == spelling {
			return kind, true
		}
	}
	return ArgNone, false
}

// RenderOperatorReference answers the published operator table, in Markdown.
//
// It lives beside the catalog so the page and the parser cannot disagree: the
// generator that writes docs/features/pipe-operators.generated.md and the gate
// that checks it are the same call. Before this, the operator set was
// hand-copied into five surfaces and no two agreed.
func RenderOperatorReference() string {
	var b textbuf.Buffer
	b.Reset()
	b.Str("<!-- GENERATED by `./le doc yang-contract update` from\n")
	b.Str("     internal/component/command/pipe_catalog.go. Do not edit by hand:\n")
	b.Str("     `./le doc check all` fails when this file and the catalog disagree. -->\n\n")
	b.Str("| Operator | Class | Surface | Argument | Repeated | What it does |\n")
	b.Str("|----------|-------|---------|----------|----------|--------------|\n")
	for _, op := range pipeCatalog {
		arg := op.ArgHint()
		if arg == "" {
			arg = "none"
		}
		repeat := "applies again, in order"
		switch op.Repeat {
		case RepeatIdempotent:
			repeat = "no effect"
		case RepeatRefuse:
			repeat = "refused"
		case RepeatCompose:
		default:
			panic("BUG: unknown pipe repetition rule")
		}
		class := "acts on any answer"
		switch op.Class {
		case ClassData:
			if op.Applies(ShapeDoc) {
				class = "acts on structured data"
			} else {
				class = "acts on rows"
			}
		case ClassStream:
			class = "acts on a stream of updates"
		case ClassGlobal:
		default:
			panic("BUG: unknown pipe class")
		}
		surface := "all"
		if op.LocalOnly {
			surface = "local process only"
		}
		b.Str("| `").Str(op.Name).Str("` | ")
		b.Str(class).Str(" | ")
		b.Str(surface).Str(" | ")
		b.Str(arg).Str(" | ")
		b.Str(repeat).Str(" | ")
		b.Str(op.Description).Str(" |\n")
	}
	b.Str("\nAn operator that acts on rows is refused BY NAME over an answer that has\n")
	b.Str("none, rather than answering something plausible. `resolve` and `origin` act\n")
	b.Str("on a field holding an IP address, and are refused unless the command\n")
	b.Str("declares one.\n")
	return b.String()
}
