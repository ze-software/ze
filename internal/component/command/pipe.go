// Design: docs/architecture/api/commands.md — CLI pipe operators
// Detail: pipe_table.go — table rendering (ApplyTable)
// Detail: pipe_records.go — the same chain over a streamed answer, one record at a time
// Related: format.go — YAML and number formatting
//
// pipe.go parses and applies the operators declared by pipeCatalog. The catalog
// owns their names and argument contracts; this file carries no second list.
//
// The DAEMON runs the chain, not the client. A client sends the operator's text
// with its pipes intact and prints the answer (cliClient.Execute,
// internal/component/cli/client/main.go). The SSH exec handler splits the chain
// off the command and applies it to the dispatcher's JSON (execMiddleware,
// internal/component/ssh/ssh.go). One implementation therefore renders every
// surface, and the daemon is the process that holds the configured default
// format.
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// pipeKind identifies the type of pipe operator.
type pipeKind int

const (
	pipeMatch     pipeKind = iota // | match <pattern>: keep rows holding the text, or rendered lines after a line format
	pipeExclude                   // | exclude <pattern>: drop rows holding the text, or rendered lines after a line format
	pipeWhere                     // | where <field> <op> <value>: keep rows matching a field comparison
	pipeSort                      // | sort <field> [asc|desc]: sort rows by a field value
	pipeCount                     // | count — count items (returns JSON {"count": N})
	pipeNoMore                    // | no-more — disable paging (currently no-op)
	pipeJSON                      // | json [pretty|compact] — format as JSON array
	pipeNDJSON                    // | ndjson — one compact JSON object per line
	pipeTable                     // | table — nushell-style table rendering with box-drawing
	pipeText                      // | text — space-aligned columns without box-drawing
	pipeYAML                      // | yaml — YAML-formatted output
	pipeRaw                       // | raw — the dispatcher's JSON, byte for byte
	pipeResolve                   // | resolve — add reverse DNS names for IP address values
	pipeOrigin                    // | origin — add ASN and network name for IP address values
	pipeLog                       // | log — append each update instead of replacing
	pipeFirst                     // | first N — take first N items
	pipeLast                      // | last N — take last N items
	pipeSelect                    // | select <field>... — the fields to answer with, in that order
	pipeHide                      // | hide <field>... — drop named fields while keeping the rest
	pipeFill                      // | fill [<way>] [reverse] — bring the remaining fields back, in a named order
	pipeGet                       // | get <field[.sub]> — extract a nested object, list, or scalar and re-root it
	pipeStatus                    // | status — show health and status fields
	pipeSummary                   // | summary — show compact overview and totals
	pipeDepth                     // | depth <n> — expand nested structures up to depth N
	pipeRecursive                 // | recursive — expand all nested structures without a depth limit
	pipeTranspose                 // | transpose — flip rows and columns across the screen
	pipeVertical                  // | vertical — render each item as a stacked vertical block
	pipeWide                      // | wide — keep horizontal columns without width-based flipping
	pipeSave                      // | save <path> — write the answer to a file
	pipeUnknown                   // unrecognized operator
	pipeInvalid                   // validation error produced while expanding an alias or partitioning the chain
)

// TableOrientation controls how human renderers (`| text`, `| table`) orient
// multi-row tables relative to the terminal width.
type TableOrientation uint8

const (
	// OrientationAuto fits horizontal columns when they fit within Width,
	// auto-transposes when columns overflow and items fit side by side, and
	// falls back to stacked vertical blocks when both overflow.
	OrientationAuto TableOrientation = iota
	// OrientationTranspose forces items across the top and fields down the left,
	// splitting items into width-fitted bands when wider than Width.
	OrientationTranspose
	// OrientationVertical forces one stacked key-value block per item.
	OrientationVertical
	// OrientationWide forces horizontal columns without width-based flipping.
	OrientationWide
)

// RenderDepthRecursive removes the default nesting depth cap (`| recursive`).
const RenderDepthRecursive = -1

// maxRenderDepth caps `| depth <n>` to prevent excessive nesting traversal.
const maxRenderDepth = 64

// RenderOptions carries what a renderer is told beside the line and the
// answer. Its zero value is unbounded horizontal width with default depth
// limits, automatic orientation and an envelope that holds its rows alone.
//
// Width, MaxDepth and Orientation are display context for human rendering
// (`| text` and `| table`); structured formats (`| json`, `| yaml`, `| ndjson`,
// `| raw`) ignore them.
type RenderOptions struct {
	// Width is the terminal width in columns. Zero or negative means unbounded
	// horizontal width unless an explicit orientation operator overrides it.
	Width int
	// MaxDepth controls nesting depth for human rendering. Zero uses the
	// renderer default (depth 1 for tables, depth 2 for a single vertical
	// record). A positive value caps nesting at that depth. RenderDepthRecursive
	// removes the depth cap.
	MaxDepth int
	// Orientation selects horizontal, transposed, vertical, or automatic layout.
	Orientation TableOrientation
	// Resolve is the resolver the formatter reads the line with
	// (canonicalLineWith). A daemon surface passes its dispatcher's
	// (Dispatcher.LineResolver), so the formatter and the dispatcher read one
	// line as one command. Nil reads it with this process's own resolver
	// (CanonicalLine), the answer for a process that holds no dispatcher: the
	// client, the offline editor, a local route.
	Resolve CommandResolver
	// Scalars answers the keys the envelope of a walked answer carries beside
	// its rows (rpc.EnvelopeScalar). RenderRecordsWithOptions calls it at most
	// once, after the walk it ranges has returned, and every format carries
	// what it answers, because they are the answer's data. It MUST answer none
	// when the walk did not run to its end. Nil is an answer that carries none,
	// and a document carries its own, so the document renderers never read it.
	Scalars func() []rpc.EnvelopeScalar
	// needsDNS, when non-nil, is set by ProcessStandalonePipesChecked if the
	// parsed chain contains | resolve.
	needsDNS *bool
}

const (
	jsonPretty  = "pretty"
	jsonCompact = "compact"
)

// pipeOp represents one parsed operator. Address declarations are bound when
// the command is parsed, so both document and record paths transform the same
// fields whichever operations the command declares (partitionPipeChain).
// allAddressFields is the explicit standalone-stdin contract. Command paths
// always use declarations. selectionApplied marks display data already selected
// on the record path. The renderer still reads its argument for column order.
//
// words holds every word of a parsed operation as the chain grammar decoded
// it (scanChain), its name first, so a quoted value keeps its spaces and pipes
// as one word. arg is the text a generic operator reads: the argument words
// joined by one space, or for an unknown operator every word. An op built in
// code rather than parsed carries no words, and no reader of words is handed
// one: only the parser builds an op that names a command's filter or an alias.
type pipeOp struct {
	kind             pipeKind
	arg              string
	words            []string
	addressFields    []string
	allAddressFields bool
	selectionApplied bool
}

func (op pipeOp) hasAddressFields() bool {
	return op.allAddressFields || len(op.addressFields) > 0
}

func isAddressOp(kind pipeKind) bool {
	return kind == pipeResolve || kind == pipeOrigin
}

// pipeSurface says whether a caller receives one answer or a sequence.
// ClassStream operators are accepted only on pipeSurfaceStream.
type pipeSurface uint8

const (
	// Zero is invalid so an omitted surface fails every explicit comparison.
	pipeSurfaceOneShot pipeSurface = iota + 1
	// pipeSurfaceStream receives a sequence of answers.
	pipeSurfaceStream
)

// ParsePipe splits user input into the command and a chain of pipe operators.
// Input "show bgp peer list | match established | count" returns ("show bgp peer list", [{match,"established"}, {count,""}]).
//
// The command part and the chain are read under one quote grammar
// (ScanInvocation, scanChain): `| match "link down"` hands match one argument,
// its quotes removed. ParsePipe also serves input that is not yet whole, so an
// unfinished quote in the chain keeps its partial word here; an execution route
// refuses it through ScanExecution. A quoted escape the grammar does not define
// becomes an invalid op, which every caller's validation refuses by its text.
func ParsePipe(input string) (command string, ops []pipeOp) {
	_, pipeAt, _, _ := ScanInvocation(input)
	if pipeAt == -1 {
		// Keep malformed input whole: the dispatcher refuses its lexical fault,
		// rather than running a prefix cut out of an invalid command.
		return strings.TrimSpace(input), nil
	}
	command = strings.TrimSpace(input[:pipeAt])
	chain, err := scanChain(input[pipeAt+1:])
	if err != nil {
		return command, []pipeOp{{kind: pipeInvalid, arg: err.Error()}}
	}
	return command, chainPipeOps(chain.operations)
}

// ReadCommandPart answers the command part of input under the one grammar
// (ScanInvocation), and whether a pipe chain follows it. A pipe inside quotes
// is part of a word and never starts a chain, so a caller asking which command
// a line names reads it here rather than cutting at the first bar. Malformed
// input is answered whole and unpiped, as ParsePipe answers it: the route that
// runs the line refuses its lexical fault.
func ReadCommandPart(input string) (command string, piped bool) {
	// The lexical fault is the running route's to refuse (ScanExecution);
	// here it only means no chain was found.
	_, pipeAt, _, _ := ScanInvocation(input)
	if pipeAt == -1 {
		return strings.TrimSpace(input), false
	}
	return strings.TrimSpace(input[:pipeAt]), true
}

// parsePipeOps reads a whole operator chain written without its leading pipe,
// under the same grammar as the chain of a command line (scanChain). It refuses
// an unfinished quote with its column in chain, and an undefined quoted escape.
//
// An alias registers its expansion in this same spelling, so RegisterAliases
// parses it here rather than carrying a second reading of the operator names,
// and so does `ze pipe`, whose operators arrive with no command.
func parsePipeOps(chain string) ([]pipeOp, error) {
	scanned, err := scanChain(chain)
	if err != nil {
		return nil, err
	}
	if scanned.quoteAt >= 0 {
		return nil, unfinishedQuote(chain, scanned.quoteAt)
	}
	return chainPipeOps(scanned.operations), nil
}

// chainPipeOps names each operation scanChain read. Every operation holds at
// least one word, its name, because scanChain answers no empty operation.
func chainPipeOps(operations [][]string) []pipeOp {
	ops := make([]pipeOp, 0, len(operations))
	for _, words := range operations {
		kind, known := knownPipeOps[words[0]]
		if !known {
			// Unknown operator: a command's filter or an alias, resolved by
			// name from words, or reported by ApplyPipes from arg.
			ops = append(ops, pipeOp{kind: pipeUnknown, arg: textbuf.Join(words, " "), words: words})
			continue
		}

		op := pipeOp{kind: kind, words: words}
		if len(words) > 1 {
			// Validation reads the catalog's argument contract. Keeping every
			// word here is what lets it reject surplus words instead of
			// silently executing a shorter chain than the operator typed.
			op.arg = textbuf.Join(words[1:], " ")
		}
		if kind == pipeJSON && op.arg == "" {
			op.arg = jsonPretty
		}
		ops = append(ops, op)
	}
	if len(ops) == 0 {
		return nil
	}
	return ops
}

// parsePipeChain splits user input into the command and the operator chain it
// runs, with every alias replaced by the operators it names.
//
// A caller uses it instead of ParsePipe. An alias is a spelling of an operator
// chain rather than a chain of its own. Expansion happens before partitionPipeChain.
// The ops that reach classification are therefore ops the parser already knows.
//
// The command answered is the bare one when input is in the instance form.
func parsePipeChain(input string) (command string, ops []pipeOp) {
	input, _ = BareLine(input)
	command, ops = ParsePipe(input)
	return expandPipeChain(command, ops)
}

// parseExecutionPipeChain refuses incomplete input before aliases, filters,
// source work or stream-save files can turn it into an execution: an unfinished
// quote in the command part or in the chain, with its column (scanExecution).
//
// The command answered is the bare one when input is in the instance form, so
// every declaration is read for the command that runs. A caller that hands the
// command on to be dispatched MUST put the instance back (commandInInstanceOf).
func parseExecutionPipeChain(input string) (command string, ops []pipeOp, err error) {
	scanned, chain, err := scanExecution(input)
	if err != nil {
		return "", nil, err
	}
	// The line as typed is judged first, so a refusal names its column.
	if bare, instance := BareLine(input); instance != "" {
		input = bare
		scanned, chain, err = scanExecution(input)
		if err != nil {
			return "", nil, err
		}
	}
	if scanned.pipeAt == -1 {
		return strings.TrimSpace(input), nil, nil
	}
	command = strings.TrimSpace(input[:scanned.pipeAt])
	ops = expandPipeChainWords(scanned.tokens, chainPipeOps(chain.operations))
	return command, ops, nil
}

func expandPipeChain(command string, ops []pipeOp) (string, []pipeOp) {
	if len(ops) == 0 {
		return command, ops
	}
	ops = expandAliases(command, ops)
	return command, bindAddressFields(command, ops)
}

func expandPipeChainWords(words []string, ops []pipeOp) []pipeOp {
	if len(ops) == 0 {
		return ops
	}
	ops = expandAliasesWords(words, ops)
	return bindAddressFieldsWords(words, ops)
}

// bindAddressFields fixes the declaration onto each address operator before
// the partition splits the chain (partitionPipeChain). The declaration is copied so
// a later registry withdrawal cannot change an in-flight chain. On a line that
// selects a protocol provider the partition binds the residual operators again,
// to the provider's hidden command's fields (pipePartition.renderCommand).
func bindAddressFields(command string, ops []pipeOp) []pipeOp {
	if !hasAddressOp(ops) {
		return ops
	}
	return applyBoundAddressFields(ops, AddressFieldsForCommand(command))
}

func bindAddressFieldsWords(words []string, ops []pipeOp) []pipeOp {
	if !hasAddressOp(ops) {
		return ops
	}
	fields, _ := addressFieldRegistry.lookupWords(words)
	return applyBoundAddressFields(ops, fields)
}

func hasAddressOp(ops []pipeOp) bool {
	for i := range ops {
		if isAddressOp(ops[i].kind) {
			return true
		}
	}
	return false
}

func applyBoundAddressFields(ops []pipeOp, fields []string) []pipeOp {
	for i := range ops {
		if !isAddressOp(ops[i].kind) {
			continue
		}
		ops[i].addressFields = append([]string(nil), fields...)
	}
	return ops
}

// expandAliases replaces each alias in a chain with the operators it names.
//
// This is ONE pass, and it can produce no alias of its own. RegisterAliases
// refuses an alias whose expansion names another alias, so every operator
// spliced in here is one ParsePipe already knows. The result therefore holds at
// most one expansion for each op of the input chain, each of a length fixed at
// registration.
//
// An alias takes no argument. A word after the name is refused rather than
// dropped, so an operator who expected it to filter is told that it does not.
func expandAliases(command string, ops []pipeOp) []pipeOp {
	return expandAliasesWith(ops, func(name string) (aliasEntry, bool) {
		return lookupAlias(command, name)
	})
}

func expandAliasesWords(words []string, ops []pipeOp) []pipeOp {
	return expandAliasesWith(ops, func(name string) (aliasEntry, bool) {
		return lookupAliasWords(words, name)
	})
}

func expandAliasesWith(ops []pipeOp, lookup func(name string) (aliasEntry, bool)) []pipeOp {
	if len(ops) == 0 {
		return ops
	}
	hasUnknown := false
	for i := range ops {
		if ops[i].kind == pipeUnknown && len(ops[i].words) > 0 {
			hasUnknown = true
			break
		}
	}
	if !hasUnknown {
		return ops
	}

	expanded := make([]pipeOp, 0, len(ops))
	for _, op := range ops {
		// Only an unrecognized operator can be an alias, so no other kind is
		// looked up.
		if op.kind != pipeUnknown {
			expanded = append(expanded, op)
			continue
		}
		if len(op.words) == 0 {
			expanded = append(expanded, op)
			continue
		}
		entry, ok := lookup(op.words[0])
		if !ok {
			expanded = append(expanded, op)
			continue
		}
		if len(op.words) > 1 {
			var tb textbuf.Buffer
			message := tb.Str("pipe alias ").Str(entry.alias.Name).Str(" does not accept an argument").String()
			expanded = append(expanded, pipeOp{kind: pipeInvalid, arg: message})
			continue
		}
		expanded = append(expanded, entry.ops...)
	}
	return expanded
}

// pipeChainStep is one operator that shaped an answer.
type pipeChainStep struct {
	Op  string `json:"op"`
	Arg string `json:"arg,omitempty"`
}

// pipeChainMeta records the operators that shaped an answer, IN CHAIN ORDER.
//
// It was a map keyed by operator name, which could not record a chain that
// repeats one: `match idle | match 192` wrote meta["match"] twice and published
// only "192", so the key a tool author parses under-reported the chain that
// actually ran. A map has no order either, and order is what a chain is.
type pipeChainMeta []pipeChainStep

// collectPipeMeta records row-selection operators in chain order. Output
// formats, enrichment, display modes and paging are excluded: they remain
// visible in the command text but do not explain why a row was kept or removed.
func collectPipeMeta(ops []pipeOp) pipeChainMeta {
	var meta pipeChainMeta
	for _, op := range ops {
		// Only row-selection and command-owned filters contribute pipe metadata.
		//exhaustive:ignore
		switch op.kind {
		case pipeMatch:
			meta = append(meta, pipeChainStep{Op: pipeNameMatch, Arg: op.arg})
		case pipeExclude:
			meta = append(meta, pipeChainStep{Op: pipeNameExclude, Arg: op.arg})
		case pipeWhere:
			meta = append(meta, pipeChainStep{Op: pipeNameWhere, Arg: op.arg})
		case pipeCount:
			meta = append(meta, pipeChainStep{Op: pipeNameCount})
		case pipeFirst:
			if _, err := strconv.Atoi(op.arg); err == nil {
				meta = append(meta, pipeChainStep{Op: pipeNameFirst, Arg: op.arg})
			}
		case pipeLast:
			if _, err := strconv.Atoi(op.arg); err == nil {
				meta = append(meta, pipeChainStep{Op: pipeNameLast, Arg: op.arg})
			}
		case pipeUnknown:
			// A command-owned operation the partition hands the handler, which
			// shaped the answer as much as a generic operator did.
			if len(op.words) == 1 {
				meta = append(meta, pipeChainStep{Op: op.words[0]})
			} else if len(op.words) >= 2 {
				meta = append(meta, pipeChainStep{Op: op.words[0], Arg: textbuf.Join(op.words[1:], " ")})
			}
		}
	}
	return meta
}

// hasRowSelectionMeta reports whether meta carries any generic row-selection
// operator (match, exclude, where, count, first, last), as opposed to only
// command-owned declared operations such as `| limit` or a view.
func hasRowSelectionMeta(meta pipeChainMeta) bool {
	for _, step := range meta {
		switch step.Op {
		case pipeNameMatch, pipeNameExclude, pipeNameWhere, pipeNameCount, pipeNameFirst, pipeNameLast:
			return true
		}
	}
	return false
}

// injectsMetaBeforeFormat reports whether meta is folded into the document
// before format runs. Declared command-owned operations belong to the command's
// query rather than folded residual display metadata, so `| ndjson` leaves the
// envelope without a `pipe` key and unpacks rows plus trailing envelope scalars
// at every size, matching the streamed record path.
func injectsMetaBeforeFormat(format pipeKind, meta pipeChainMeta) bool {
	if format == pipeNDJSON {
		return hasRowSelectionMeta(meta)
	}
	return true
}

// ApplyPipes runs the output through each pipe operator in order.
// Returns the filtered output and an error message (empty on success).
// Rejects a chain that names more than one format operator. isFormatOp states
// which operators those are, and it is the only place that set is written.
// Metadata is injected only after the last data transform, so infrastructure
// never becomes a row set a later operator can select, count, match, or truncate.
// columns carries the column order the command declared, which reaches the
// table and text renderers only. A program reads json, ndjson and yaml, and
// column order carries no meaning for a program (owner directive, 2026-08-19).
//
// An `| select` the operator typed is the other half of that answer. Its
// SEQUENCE reaches the same two renderers and replaces the declared order, and
// so does the sequence an `| fill` asks for. SELECTION reaches every format,
// because which fields to answer with is a question the operator asked out
// loud rather than a rendering choice.
func ApplyPipes(output string, ops []pipeOp, meta pipeChainMeta, columns []ColumnOrder) (string, string) {
	return applyPipesWithOptions(output, ops, meta, columns, RenderOptions{})
}

// applyPipesWithOptions is ApplyPipes with explicit human-rendering options
// (terminal width, nesting depth, and table orientation). Structured formats
// ignore opts.
func applyPipesWithOptions(output string, ops []pipeOp, meta pipeChainMeta, columns []ColumnOrder, opts RenderOptions) (string, string) {
	style := applyRenderOptions(tableStyle{orders: columns}, opts, 0)
	return applyPipesStyled(output, ops, meta, style)
}

func applyRenderOptions(style tableStyle, opts RenderOptions, partDepth int) tableStyle {
	if opts.Width > 0 {
		style.width = opts.Width
	}
	if opts.MaxDepth != 0 {
		style.maxDepth = opts.MaxDepth
	}
	if partDepth != 0 {
		style.maxDepth = partDepth
	}
	if opts.Orientation != OrientationAuto {
		style.orientation = opts.Orientation
	}
	return style
}

func applyRenderModifiers(style tableStyle, ops []pipeOp) tableStyle {
	for _, op := range ops {
		// Only depth and orientation modifiers update tableStyle rendering flags.
		//exhaustive:ignore
		switch op.kind {
		case pipeDepth:
			if n, err := strconv.Atoi(strings.TrimSpace(op.arg)); err == nil && n > 0 {
				style.maxDepth = n
			}
		case pipeRecursive:
			style.maxDepth = RenderDepthRecursive
		case pipeTranspose:
			style.orientation = OrientationTranspose
		case pipeVertical:
			style.orientation = OrientationVertical
		case pipeWide:
			style.orientation = OrientationWide
		}
	}
	return style
}

func applyPipesStyled(output string, ops []pipeOp, meta pipeChainMeta, style tableStyle) (string, string) {
	style.request = columnsInChain(ops)
	style = applyRenderModifiers(style, ops).withChain(ops)
	return applyPipesWithStyle(output, ops, meta, style, pipeSurfaceOneShot)
}

// applyStreamEventPipes is ApplyPipes over one event of a stream, where the
// event is one row of the sequence (applyEventMatch). An empty answer is an
// event the chain removed, which RunStreamPipes writes nothing for.
func applyStreamEventPipes(event string, ops []pipeOp, meta pipeChainMeta, style tableStyle) (string, string) {
	style.request = columnsInChain(ops)
	style = applyRenderModifiers(style, ops).withChain(ops)
	return applyPipesWithStyle(event, ops, meta, style, pipeSurfaceStream)
}

// applyPipesWithStyle retains the whole chain's column request when a counted
// document captures a selection result before its final presentation. surface
// says whether output is a whole answer or one event of a stream.
func applyPipesWithStyle(output string, ops []pipeOp, meta pipeChainMeta, style tableStyle, surface pipeSurface) (string, string) {
	formatCount := 0
	lastTransform := -1
	for i, op := range ops {
		if isFormatOp(op.kind) {
			formatCount++
		}
		if isDataTransformOp(op.kind) {
			lastTransform = i
		}
		if op.kind == pipeRaw {
			// raw answers a program, not a reader. Pipe metadata is display
			// information for a renderer, so injecting it would leave the
			// caller parsing a key the dispatcher never produced.
			meta = nil
		}
	}
	if formatCount > 1 {
		return "", multipleFormatsError
	}
	if msg := validateCountDocumentFollowers(ops); msg != "" {
		return "", msg
	}
	if msg := validateFormatTransformCompatibility(ops); msg != "" {
		return "", msg
	}

	result := output
	metaInjected := false
	lineFormatExecuted := false
	for i, op := range ops {
		if !metaInjected {
			if isFormatOp(op.kind) {
				if i > lastTransform {
					if injectsMetaBeforeFormat(op.kind, meta) {
						var msg string
						result, msg = injectPipeMeta(result, meta)
						if msg != "" {
							return "", msg
						}
					}
					metaInjected = true
				}
			}
		}
		switch op.kind {
		case pipeMatch:
			if op.arg == "" {
				return "", "match requires a pattern"
			}
			if lineFormatExecuted {
				result = applyMatchLines(result, op.arg)
				continue
			}
			if surface == pipeSurfaceStream {
				kept, remains := applyEventMatch(result, op.arg)
				if !remains {
					// The event leaves the stream: no later operation
					// renders an event the chain removed.
					return "", ""
				}
				result = kept
				continue
			}
			// On a chain that renders `| text` or `| table`, the search reads
			// each row as it is rendered, the text of its table cells in place
			// of their anchors (searchCellsAt); the row itself is unchanged.
			matched, msg := applyMatchShown(result, op.arg, style.searchCellsAt(i))
			if msg != "" {
				// On a line-rendered surface (where the chain ends in a line
				// format such as default `| text`), a self-describing answer
				// with a registered text renderer (such as `{config, implied}`)
				// renders first so `| match` filters its lines.
				if hasTextFormatOp(ops) {
					drawn, found, renderMsg := applyRegisteredText(result)
					if renderMsg != "" {
						return "", renderMsg
					}
					if found {
						result = applyMatchLines(drawn, op.arg)
						lineFormatExecuted = true
						continue
					}
				}
				return "", msg
			}
			result = matched
		case pipeExclude:
			if op.arg == "" {
				return "", "exclude requires a pattern"
			}
			if lineFormatExecuted {
				result = applyExcludeLines(result, op.arg)
				continue
			}
			if surface == pipeSurfaceStream {
				kept, remains := applyEventExclude(result, op.arg)
				if !remains {
					return "", ""
				}
				result = kept
				continue
			}
			excluded, msg := applyExcludeShown(result, op.arg, style.searchCellsAt(i))
			if msg != "" {
				if hasTextFormatOp(ops) {
					drawn, found, renderMsg := applyRegisteredText(result)
					if renderMsg != "" {
						return "", renderMsg
					}
					if found {
						result = applyExcludeLines(drawn, op.arg)
						lineFormatExecuted = true
						continue
					}
				}
				return "", msg
			}
			result = excluded
		case pipeWhere:
			if surface == pipeSurfaceStream {
				kept, remains, msg := applyEventWhere(result, op)
				if msg != "" {
					return "", msg
				}
				if !remains {
					return "", ""
				}
				result = kept
				continue
			}
			filtered, msg := applyWhere(result, op)
			if msg != "" {
				return "", msg
			}
			result = filtered
		case pipeSort:
			sorted, msg := applySort(result, op)
			if msg != "" {
				return "", msg
			}
			result = sorted
		case pipeCount:
			if lineFormatExecuted {
				result = applyCountLines(result)
				continue
			}
			counted, msg := applyCount(result)
			if msg != "" {
				return "", msg
			}
			result = counted
		case pipeNoMore:
			// No-op: paging not yet implemented
		case pipeJSON:
			result = applyJSON(result, op.arg)
		case pipeNDJSON:
			result = applyNDJSONForChain(result, ndjsonBeforeLineTransform(ops))
			lineFormatExecuted = true
		case pipeTable:
			drawing := style
			drawing.live = style.cellsAt(i)
			result = applyTableStyled(result, drawing)
			lineFormatExecuted = true
		case pipeText:
			// An answer whose owner registered a drawing for its envelope key
			// is drawn by it (text_renderer.go); every other answer is the
			// generic text table.
			drawn, found, msg := applyRegisteredText(result)
			if msg != "" {
				return "", msg
			}
			if found {
				result = drawn
			} else {
				drawing := style
				drawing.plain = true
				drawing.live = style.cellsAt(i)
				result = applyTableStyled(result, drawing)
			}
			lineFormatExecuted = true
		case pipeYAML:
			result = applyYAML(result)
			lineFormatExecuted = true
		case pipeRaw:
			// Identity: the dispatcher's JSON is already the answer.
		case pipeResolve:
			if !op.hasAddressFields() {
				return "", addressOperatorRefusal("resolve")
			}
			if msg := resolveUnavailableRefusal(); msg != "" {
				return "", msg
			}
			result = applyResolve(result, op.addressFields, op.allAddressFields)
		case pipeOrigin:
			if !op.hasAddressFields() {
				return "", addressOperatorRefusal("origin")
			}
			if msg := originUnavailableRefusal(); msg != "" {
				return "", msg
			}
			result = applyOrigin(result, op.addressFields, op.allAddressFields)
		case pipeFirst:
			if lineFormatExecuted {
				result = applyTakeLines(result, op.arg, false)
				continue
			}
			taken, msg := applyFirst(result, op.arg)
			if msg != "" {
				return "", msg
			}
			result = taken
		case pipeLast:
			if lineFormatExecuted {
				result = applyTakeLines(result, op.arg, true)
				continue
			}
			taken, msg := applyLast(result, op.arg)
			if msg != "" {
				return "", msg
			}
			result = taken
		case pipeSelect:
			if op.selectionApplied {
				continue
			}
			selected, msg := applySelect(result, style.request)
			if msg != "" {
				return "", msg
			}
			result = selected
		case pipeHide:
			result = applyHide(result, parseHide(op.arg))
		case pipeGet:
			extracted, msg := applyGet(result, op)
			if msg != "" {
				return "", msg
			}
			result = extracted
		case pipeStatus:
			statusDoc, msg := applyStatus(result)
			if msg != "" {
				return "", msg
			}
			result = statusDoc
		case pipeSummary:
			summaryDoc, msg := applySummary(result)
			if msg != "" {
				return "", msg
			}
			result = summaryDoc
		case pipeDepth, pipeRecursive, pipeTranspose, pipeVertical, pipeWide:
			// Human-rendering modifiers applied to tableStyle before formatting.
		case pipeFill:
			// A sequence for the remaining fields, which changes no data. The
			// renderers read it from tableStyle.
		case pipeLog:
			// Display-mode modifier, not a data transform. Handled by caller.
		case pipeSave:
			// Applied after the whole chain, below: what an operator means by
			// saving is the answer they are looking at, and the configured
			// default format is appended to the END of a chain that names none.
		case pipeUnknown:
			return "", pipeLanguageUnknownOperation(op)
		case pipeInvalid:
			return "", op.arg
		default:
			panic("BUG: unknown pipe operator")
		}
	}
	if !metaInjected {
		trailingRenderedNewline := lineFormatExecuted && strings.HasSuffix(result, "\n")
		var msg string
		result, msg = injectPipeMeta(result, meta)
		if msg != "" {
			return "", msg
		}
		if trailingRenderedNewline && result != "" && !strings.HasSuffix(result, "\n") {
			result += "\n"
		}
	}
	if paths := savePathsInChain(ops); len(paths) > 0 {
		if msg := applySaves(result, paths); msg != "" {
			return "", msg
		}
	}
	return result, ""
}

// multipleFormatsError is refused by both the validator and the runner, so the
// two can never disagree about which operators are formats.
const multipleFormatsError = "multiple format operators (use only one of: json, ndjson, table, text, yaml, raw)"

// hasFormatOp returns true if the pipe chain contains an explicit display format.
// Count is a data transform (not a format) — it produces JSON for downstream formatting.
func hasFormatOp(ops []pipeOp) bool {
	for _, op := range ops {
		if isFormatOp(op.kind) {
			return true
		}
	}
	return false
}

// hasTextFormatOp reports whether the pipe chain holds a format that prints
// text rather than a JSON document. Those are the formats whose rendered lines
// become the input of a later operator (formatForcesLineTransforms): ndjson,
// table, text and yaml. json and raw leave the answer a JSON document.
func hasTextFormatOp(ops []pipeOp) bool {
	for _, op := range ops {
		if formatForcesLineTransforms(op.kind) {
			return true
		}
	}
	return false
}

// HasFormatPipe reports whether the input's pipe chain names an output format
// (json, ndjson, table, text, yaml).
//
// A caller that carries a default format of its own uses this to step aside:
// what the operator typed outranks a default. ProcessStreamPipes already
// applies that precedence internally. A caller that goes through
// processPipesChecked has to apply it itself, and this is what it asks.
func HasFormatPipe(input string) bool {
	return hasFormatOp(partitionPipeChain(parsePipeChain(input)).residual)
}

// DefaultFormatStage answers the name of the format stage the one-shot
// rendering surfaces append to input's chain when it names no format
// (prepareCanonicalDocumentPipes: defaultFormatFor with no session format, so
// the configured default, or text for a command declaring ShapeBlob), and
// whether one is appended at all. A line with no chain, a chain naming a format
// and a line the grammar refuses answer false: the first keeps its answer
// unrendered, the second names its own format, and the route that runs the
// third refuses it.
//
// A caller in another process than the daemon appends the stage to the line it
// sends, so the daemon renders the text `ze cli -c` prints for the line.
func DefaultFormatStage(input string) (string, bool) {
	command, ops, err := parseExecutionPipeChain(input)
	// refuse-by-default: guards prepareCanonicalDocumentPipes -- a line the grammar refuses gets no stage, so the daemon refuses the line as typed.
	if err != nil {
		return "", false
	}
	// refuse-by-default: guards prepareCanonicalDocumentPipes -- a line with no chain renders nothing, so its answer stays the JSON document.
	if len(ops) == 0 {
		return "", false
	}
	part := partitionPipeChain(command, ops)
	// refuse-by-default: guards prepareCanonicalDocumentPipes -- a chain naming a format renders in it, so no default is added.
	if hasFormatOp(part.residual) {
		return "", false
	}
	format, cataloged := lookupPipeOperatorByKind(defaultFormatFor(part.renderCommand(), ""))
	if !cataloged {
		panic("BUG: command: the default format has no catalog entry")
	}
	return format.Name, true
}

// ValidatePipes validates a one-shot pipe chain. ClassStream operators are
// refused because this API has no streaming lifecycle to honor them.
func ValidatePipes(ops []pipeOp) string {
	if msg := validatePipeLanguage(ops); msg != "" {
		return msg
	}
	return validateStreamOps(ops, pipeSurfaceOneShot)
}

func validatePipeLanguage(ops []pipeOp) string {
	if msg := validateKnownPipeArguments(ops); msg != "" {
		return msg
	}

	formatCount := 0
	for _, op := range ops {
		if op.kind == pipeInvalid {
			return op.arg
		}
		if op.kind == pipeUnknown {
			return pipeLanguageUnknownOperation(op)
		}
		if isFormatOp(op.kind) {
			formatCount++
		}
		if op.kind == pipeSelect {
			if msg := selectError(op.arg); msg != "" {
				return msg
			}
		}
		if op.kind == pipeHide {
			if msg := hideError(op.arg); msg != "" {
				return msg
			}
		}
		if op.kind == pipeFill {
			if msg := fillError(op.arg); msg != "" {
				return msg
			}
		}
	}
	if formatCount > 1 {
		return multipleFormatsError
	}
	if msg := validateCountDocumentFollowers(ops); msg != "" {
		return msg
	}
	if msg := validateFormatTransformCompatibility(ops); msg != "" {
		return msg
	}
	if msg := validateRepeats(ops); msg != "" {
		return msg
	}
	if msg := validateSelectNarrowing(ops); msg != "" {
		return msg
	}
	// The entry point checks the surface-dependent stream and save rules.
	return ""
}

// validateFormatTransformCompatibility refuses structured transforms after a
// renderer whose output is no longer one JSON value. JSON and raw keep that
// value. NDJSON, yaml, table and text do not. Line transforms remain meaningful
// after every format and run in chain order on the document or record path.
func validateFormatTransformCompatibility(ops []pipeOp) string {
	var format pipeKind
	formatSeen := false
	for _, op := range ops {
		if isFormatOp(op.kind) {
			format = op.kind
			formatSeen = true
			continue
		}
		if !formatSeen || !isStructuredTransformOp(op.kind) {
			continue
		}
		if format == pipeJSON || format == pipeRaw {
			continue
		}
		formatEntry, formatKnown := lookupPipeOperatorByKind(format)
		transformEntry, transformKnown := lookupPipeOperatorByKind(op.kind)
		if !formatKnown || !transformKnown {
			continue
		}
		var tb textbuf.Buffer
		return tb.Str(transformEntry.Name).Str(" cannot apply after ").
			Str(formatEntry.Name).Str(" format").String()
	}
	return ""
}

// validateCountDocumentFollowers protects count's document before source work.
// Line-oriented formats let later line operators consume the rendering.
// JSON, raw, and structured operators still require a document shape.
func validateCountDocumentFollowers(ops []pipeOp) string {
	countDocument := false
	rendered := false
	for _, op := range ops {
		if op.kind == pipeCount {
			if !countDocument {
				countDocument = true
				rendered = false
			}
			continue
		}
		if !countDocument {
			continue
		}
		if isFormatOp(op.kind) {
			rendered = formatForcesLineTransforms(op.kind)
			continue
		}
		if isLineTransformOp(op.kind) && rendered {
			continue
		}
		if !isDataTransformOp(op.kind) && !isStructuredTransformOp(op.kind) {
			continue
		}
		entry, known := lookupPipeOperatorByKind(op.kind)
		if !known {
			continue
		}
		var tb textbuf.Buffer
		tb.Str(entry.Name).Str(" cannot apply after count: count produces one document")
		if isLineTransformOp(op.kind) {
			return tb.Str(", not rendered lines; add a format before ").Str(entry.Name).String()
		}
		return tb.Str(" with no row or address shape").String()
	}
	return ""
}

// validateKnownPipeArguments runs before the partition takes any declared
// operation out of the chain. Unknown operators stay untouched for the
// declared-operation lookup. The partition validates them against the
// command's own declaration.
func validateKnownPipeArguments(ops []pipeOp) string {
	for _, op := range ops {
		if _, known := lookupPipeOperatorByKind(op.kind); !known {
			continue
		}
		if msg := validatePipeArgument(op); msg != "" {
			return msg
		}
		// Only operators with extra syntax or numeric bounds need a second check here.
		//exhaustive:ignore
		switch op.kind {
		case pipeLast:
			n, err := strconv.Atoi(op.arg)
			if err == nil && n > recordsLastLimit {
				return lastRetentionCountError(op.arg)
			}
		case pipeDepth:
			n, err := strconv.Atoi(strings.TrimSpace(op.arg))
			if err == nil && n > maxRenderDepth {
				var tb textbuf.Buffer
				return tb.Str("depth accepts a number between 1 and ").Int(maxRenderDepth).
					Str(", got ").Str(strings.TrimSpace(op.arg)).String()
			}
		case pipeGet:
			if msg := validateGetOp(op); msg != "" {
				return msg
			}
		case pipeWhere:
			if msg := validateWhereOp(op); msg != "" {
				return msg
			}
		case pipeSort:
			if msg := validateSortOp(op); msg != "" {
				return msg
			}
		case pipeSelect:
			if msg := selectError(op.arg); msg != "" {
				return msg
			}
		case pipeHide:
			if msg := hideError(op.arg); msg != "" {
				return msg
			}
		case pipeFill:
			if msg := fillError(op.arg); msg != "" {
				return msg
			}
		}
	}
	return ""
}

// validatePipeArgument applies the catalog's argument contract to the complete
// argument text the parser preserved.
func validatePipeArgument(op pipeOp) string {
	entry, known := lookupPipeOperatorByKind(op.kind)
	if !known {
		return ""
	}
	fields := strings.Fields(op.arg)
	switch entry.Arg {
	case ArgNone:
		if len(fields) == 0 {
			return ""
		}
		var tb textbuf.Buffer
		return tb.Str(entry.Name).Str(" does not accept an argument").String()
	case ArgOptional:
		if op.kind != pipeJSON {
			return ""
		}
		if len(fields) != 1 {
			return "json accepts one optional argument: pretty or compact"
		}
		if fields[0] == jsonPretty {
			return ""
		}
		if fields[0] == jsonCompact {
			return ""
		}
		return "json accepts one optional argument: pretty or compact"
	case ArgText:
		if len(fields) > 0 {
			return ""
		}
		if op.kind == pipeMatch {
			return "match requires a pattern"
		}
		if op.kind == pipeExclude {
			return "exclude requires a pattern"
		}
		var tb textbuf.Buffer
		return tb.Str(entry.Name).Str(" requires text").String()
	case ArgCount:
		if len(fields) == 0 {
			var tb textbuf.Buffer
			return tb.Str(entry.Name).Str(" requires a numeric argument").String()
		}
		if len(fields) > 1 {
			var tb textbuf.Buffer
			return tb.Str(entry.Name).Str(" accepts one numeric argument").String()
		}
		n, err := strconv.Atoi(fields[0])
		if err != nil {
			var tb textbuf.Buffer
			return tb.Str(entry.Name).Str(" requires a positive number").String()
		}
		if n <= 0 {
			var tb textbuf.Buffer
			return tb.Str(entry.Name).Str(" requires a positive number").String()
		}
		return ""
	case ArgPath:
		if strings.TrimSpace(op.arg) != "" {
			return ""
		}
		var tb textbuf.Buffer
		return tb.Str(entry.Name).Str(" requires a path to write to").String()
	case ArgFields:
		return ""
	default:
		panic("BUG: unknown pipe argument kind")
	}
}

// validatePipesForSurface validates the operator language and the two
// properties that only an entry point knows: whether the command streams, and
// whether filesystem effects belong to the local operator.
func validatePipesForSurface(command string, ops []pipeOp, surface pipeSurface, saveAllowed bool) string {
	return validatePipesForSurfaceAfterReplace(command, ops, surface, saveAllowed, false)
}

// validatePipesForSurfaceAfterReplace is validatePipesForSurface when a
// declared operation may already have replaced the answer's shape on the
// server (answerReplaced): a `| get` that re-rooted the document, or a view
// that ended the command's data.
func validatePipesForSurfaceAfterReplace(command string, ops []pipeOp, surface pipeSurface, saveAllowed, answerReplaced bool) string {
	if msg := validatePipeLanguage(ops); msg != "" {
		return msg
	}
	if msg := validateStreamOps(ops, surface); msg != "" {
		return msg
	}
	if msg := validateSaveOps(ops, saveAllowed); msg != "" {
		return msg
	}
	return validateDeclaredShapeAfterReplace(command, ops, answerReplaced)
}

func validateStreamOps(ops []pipeOp, surface pipeSurface) string {
	for _, op := range ops {
		entry, known := lookupPipeOperatorByKind(op.kind)
		if !known || entry.Class != ClassStream {
			continue
		}
		if surface != pipeSurfaceStream {
			var tb textbuf.Buffer
			return tb.Str(entry.Name).Str(" requires a streaming command").String()
		}
	}
	return ""
}

// validateSelectNarrowing refuses a chain whose `| select` requests have no
// field in common, because the answer would carry no fields at all and the
// operator would have no way to see why.
func validateSelectNarrowing(ops []pipeOp) string {
	var request ColumnOrder
	seen := 0
	for _, op := range ops {
		if op.kind != pipeSelect {
			continue
		}
		seen++
		request = narrowSelect(request, parseSelect(op.arg))
	}
	if seen < 2 || len(request) > 0 {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("select selects no field: each select narrows the one before it, ").
		Str("and these name nothing in common").String()
}

// validateDeclaredShape refuses an operator the command's DECLARED shape cannot
// support, before the command runs.
func validateDeclaredShape(command string, ops []pipeOp) string {
	return validateDeclaredShapeAfterReplace(command, ops, false)
}

// validateDeclaredShapeAfterReplace is validateDeclaredShape with
// answerReplaced indicating whether a declared operation already replaced the
// answer's shape on the server: a `| get` that re-rooted the document, or a
// view that ended the command's data (endsCommandData). Once that happened, or
// once `| get` appears in the residual chain, the parent command's declared
// shape is cleared so downstream row operators act on the answer they are
// handed at runtime rather than failing prematurely against the parent
// ShapeDoc. ShapeBlob still refuses `| get` itself before any reset.
func validateDeclaredShapeAfterReplace(command string, ops []pipeOp, answerReplaced bool) string {
	shape, declared := ShapeForCommand(command)
	addressFields := AddressFieldsForCommand(command)
	rendered := false
	shapeCleared := answerReplaced

	for _, op := range ops {
		if isFormatOp(op.kind) {
			rendered = formatForcesLineTransforms(op.kind)
			continue
		}
		if rendered && isLineTransformOp(op.kind) {
			continue
		}
		entry, known := lookupPipeOperatorByKind(op.kind)
		if !known {
			continue
		}
		if entry.NeedsAddressField {
			if !declared {
				return addressOperatorRefusal(entry.Name)
			}
			if len(addressFields) == 0 {
				return addressOperatorRefusal(entry.Name)
			}
		}
		if !declared {
			continue
		}
		if shapeCleared {
			continue
		}
		if entry.Applies(shape) {
			if op.kind == pipeGet {
				shapeCleared = true
			}
			continue
		}
		// The command is not named: parsePipeChain answers the command WITH its
		// arguments, so naming it here would echo a file path back at an
		// operator who just typed it.
		var tb textbuf.Buffer
		tb.Str(entry.Name).Str(" cannot apply here: this command answers ").
			Str(shapeDescription(shape)).Str(", and ").Str(entry.Name).
			Str(" acts on ").Str(operatorNeeds(entry))
		if shape == ShapeBlob {
			// The bytes have no rows to select from, so the fix is to read
			// them whole, or to take the encoded form a program can parse.
			tb.Str("; read it whole with | text, or as JSON with | json")
			return tb.String()
		}
		if isLineTransformOp(op.kind) {
			// After a format operator that renders lines, this operator acts
			// on those lines (the `rendered` branch above accepts it), so the
			// refusal names that chain as its fix, as the answer's own
			// refusal does (rowOperatorRefusal).
			tb.Str("; to act on the rendered lines instead, use | ").Str(pipeNameText).
				Str(" | ").Str(entry.Name)
			if op.arg != "" {
				tb.Str(" ").Str(op.arg)
			}
		}
		return tb.String()
	}
	return ""
}

func addressOperatorRefusal(name string) string {
	var tb textbuf.Buffer
	return tb.Str(name).Str(" cannot apply here: no field of this ").
		Str("command's answer is declared to hold an IP address").String()
}

// shapeDescription says what a shape holds, in the words a refusal reads best
// with.
//
// ShapeMap and ShapeTab both hold rows and are described differently, because a
// refusal that called them both "rows" could not explain itself to an operator
// whose answer HAS rows and whose operator was still refused. That is `fill`
// over a `map` answer, and it read "fill cannot apply here: this command answers
// rows, and fill acts on rows".
func shapeDescription(shape AnswerShape) string {
	switch shape {
	case ShapeDoc:
		return "one document"
	case ShapeMap:
		return "rows that describe themselves"
	case ShapeTab:
		return "rows read against a declared column order"
	case ShapeBlob:
		return "text or bytes, which hold no rows or fields"
	default:
		panic("BUG: unknown answer shape")
	}
}

// operatorNeeds says what an operator acts on, for the second half of a refusal.
//
// It is derived from the operator's own shape set rather than written as "rows",
// because one operator needs more than rows: `fill` brings back the columns a
// command declared, so it acts on ShapeTab alone and means nothing over an
// answer whose rows carry their own keys.
func operatorNeeds(op PipeOperator) string {
	shapes := op.Shapes()
	if len(shapes) == 1 && shapes[0] == ShapeTab {
		return "rows read against a declared column order"
	}
	if op.Applies(ShapeDoc) {
		return "structured data"
	}
	return "rows"
}

// lookupPipeOperatorByKind answers the catalog entry for a parsed operator.
func lookupPipeOperatorByKind(kind pipeKind) (PipeOperator, bool) {
	for _, op := range pipeCatalog {
		if op.Kind == kind {
			return op, true
		}
	}
	return PipeOperator{}, false
}

// validateRepeats refuses a second occurrence of an operator whose catalog
// entry says repetition has no honest answer.
//
// Four different things used to happen when an operator was repeated: the
// document data path composed, the document metadata path overwrote, the folded
// filter path appended, and the column path replaced. `display state | display
// address` therefore WIDENED, recovering the field the first request dropped.
// An operator that composes is checked by its own path; this refuses the ones
// where picking a winner would be a guess, so `fill alpha | fill reverse` no
// longer silently answers the second one alone.
// validateMutualExclusions refuses conflicting modifiers in one chain:
// combining `depth` with `recursive`, or combining two orientation modifiers
// (`transpose`, `vertical`, `wide`).
func validateMutualExclusions(ops []pipeOp) string {
	hasDepth := false
	hasRecursive := false
	orientations := 0
	for _, op := range ops {
		// Only depth/recursive and orientation modifiers are mutually exclusive here.
		//exhaustive:ignore
		switch op.kind {
		case pipeDepth:
			hasDepth = true
		case pipeRecursive:
			hasRecursive = true
		case pipeTranspose, pipeVertical, pipeWide:
			orientations++
		}
	}
	if hasDepth && hasRecursive {
		return "depth and recursive cannot be combined in one chain: use either | depth <n> or | recursive"
	}
	if orientations > 1 {
		return "orientation modifiers cannot be combined in one chain (use only one of: transpose, vertical, wide)"
	}
	return ""
}

func validateRepeats(ops []pipeOp) string {
	if msg := validateMutualExclusions(ops); msg != "" {
		return msg
	}
	seen := make(map[pipeKind]int, len(ops))
	for _, op := range ops {
		seen[op.kind]++
	}
	for _, entry := range pipeCatalog {
		if entry.Repeat != RepeatRefuse || seen[entry.Kind] < 2 {
			continue
		}
		var tb textbuf.Buffer
		return tb.Str(entry.Name).Str(" cannot be repeated in one chain: ").
			Str("a second ").Str(entry.Name).Str(" would act on the first one's answer").String()
	}
	return ""
}

// hasLogOp returns true if the pipe chain contains | log.
func hasLogOp(ops []pipeOp) bool {
	for _, op := range ops {
		if op.kind == pipeLog {
			return true
		}
	}
	return false
}

// applyMatch keeps the rows holding the text, case-insensitively.
//
// It used to grep LINES of whatever string was in hand. On the default chain
// that string is the dispatcher's compact JSON, which is one line, so a bare
// `| match idle` answered every row or none: three peers in, three peers out.
// The behavior only looked right when a format operator came first, and only
// the second spelling is what an operator types.
//
// A rendered answer still greps lines, because after `| text` the rows ARE
// lines and that is what the reader asked for.
func applyMatch(input, pattern string) (string, string) {
	return applyMatchShown(input, pattern, nil)
}

// applyMatchShown is applyMatch reading each row as it is rendered: cells are
// the table cells the chain draws (tableStyle.searchCellsAt), whose text is
// searched in place of their anchors' raw values, the keys they replace left
// out. With no cells the raw values are searched.
func applyMatchShown(input, pattern string, cells []TableCell) (string, string) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return applyMatchLines(input, pattern), ""
	}
	rows, keys, key, ok := rowsInKeyed(data)
	if !ok {
		return "", rowOperatorRefusal("match", pattern, data)
	}
	return matchRows(input, data, rows, keys, key, pattern, cells), ""
}

// applyEventMatch is match over one event of a stream. A stream's rows are its
// events, so a JSON event is one row: it is kept whole when one of its values
// holds the pattern and removed whole otherwise, where the same document
// answered by a one-shot command is matched row by row or refused
// (applyMatch). A rendered event is matched line by line, as a rendered
// one-shot answer is. remains is false when nothing of the event is left.
//
// The event is never searched for rows of its own. rowsInKeyed reads a map
// whose values are all objects as rows keyed by identity, and a monitor
// event's body is such a map ({"message":{...},"peer":{...},"open":{...}}):
// row by row, `| match state` emptied a BGP OPEN event and still sent it,
// and `| match 127.0.0.1` kept its peer and dropped its message type.
func applyEventMatch(event, pattern string) (kept string, remains bool) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(event)), &data); err != nil {
		lines := applyMatchLines(event, pattern)
		return lines, lines != ""
	}
	if rowHoldsText("", false, data, strings.ToLower(pattern)) {
		return event, true
	}
	return "", false
}

// matchRows keeps the rows of data, decoded from input, whose values hold
// pattern, and answers data with only those rows.
func matchRows(input string, data any, rows []any, keys []string, key, pattern string, cells []TableCell) string {
	lower := strings.ToLower(pattern)
	keyed := keys != nil
	keep := make([]int, 0, len(rows))
	for i, row := range rows {
		identity := ""
		if keyed {
			identity = keys[i]
		}
		if rowShowsText(identity, keyed, row, lower, cells) {
			keep = append(keep, i)
		}
	}
	out, marshalErr := marshalPipeJSON(selectRows(data, key, keys, rows, keep))
	if marshalErr != nil {
		return input
	}
	return string(out)
}

// RowHoldsText reports whether row, one row of a command's answer as the JSON
// document the answer carries it in, holds pattern the way `| match` means
// it: a case-insensitive substring of the row's values, never of its field
// names (rowHoldsText).
//
// It is the predicate of the generic `| match`, exported for a command that
// overrides `match` and selects its rows before its answer exists. An
// override keeps the generic's meaning (docs/architecture/api/commands.md,
// "Design decisions"), and calling this function over the row it would
// answer is how it holds exactly that meaning: there is one definition of
// what match keeps, and matchRows reads the same one.
//
// The row is decoded as the generic decodes an answer, so a number keeps the
// text it was written with. An error means row is not one JSON document: the
// question has no answer then, and the caller MUST NOT read false as "the
// row does not hold the text".
func RowHoldsText(row []byte, pattern string) (bool, error) {
	var data any
	if err := decodePipeJSON(bytes.NewReader(row), &data); err != nil {
		return false, err
	}
	return rowHoldsText("", false, data, strings.ToLower(pattern)), nil
}

// rowHoldsText is the one definition of what `| match` keeps: the row whose
// values, lowercased and written one after the other with a space between
// them, hold lowerPattern. A text that spans two values is therefore found
// when the values follow each other in the row, in the sorted order of their
// field names (appendShownValueText).
//
// identity is the key a row is listed under when its answer is keyed by
// identity (keyed true). It IS a value to a reader: it is the peer address
// `show bgp peer list` is keyed by, so it is searched first.
//
// lowerPattern MUST already be lower case: each caller lowers it once for
// all the rows it judges.
func rowHoldsText(identity string, keyed bool, row any, lowerPattern string) bool {
	return rowShowsText(identity, keyed, row, lowerPattern, nil)
}

// rowShowsText is rowHoldsText over the row as it is rendered: each object of
// the row, at every depth, is projected through cells (projectTableRow), the
// one projection the table renderer draws, so `| match` finds the word an
// operator reads in a cell and no longer finds a replaced key's raw value.
// With no cells it is rowHoldsText.
func rowShowsText(identity string, keyed bool, row any, lowerPattern string, cells []TableCell) bool {
	var hay textbuf.Buffer
	if keyed {
		hay.Str(strings.ToLower(identity)).Byte(' ')
	}
	var scratch textbuf.Buffer
	appendShownValueText(&hay, row, cells, &scratch)
	return strings.Contains(hay.String(), lowerPattern)
}

func applyMatchLines(input, pattern string) string {
	lower := strings.ToLower(pattern)
	var b textbuf.Buffer
	for line := range strings.SplitSeq(input, "\n") {
		if strings.Contains(strings.ToLower(line), lower) {
			b.Str(line).Byte('\n')
		}
	}
	return b.String()
}

// appendShownValueText writes a row's VALUES, lowercased, for matching against,
// each object projected through
// cells: a rendered cell's text stands in its anchor's place and the keys it
// replaces are skipped. scratch is the buffer the cells render into; it MAY be
// nil when cells is empty.
//
// The field NAMES are deliberately left out: matching them would make
// `| match state` keep every row that has a state field, which is every row.
func appendShownValueText(buf *textbuf.Buffer, v any, cells []TableCell, scratch *textbuf.Buffer) {
	switch typed := v.(type) {
	case map[string]any:
		projection := projectTableRow(cells, typed, scratch)
		keys := make([]string, 0, len(typed))
		for name := range typed {
			keys = append(keys, name)
		}
		slices.Sort(keys)
		for _, name := range keys {
			if _, replaced := projection.replaced[name]; replaced {
				continue
			}
			if shown, rendered := projection.shown[name]; rendered {
				buf.Str(strings.ToLower(shown.text)).Byte(' ')
				continue
			}
			appendShownValueText(buf, typed[name], cells, scratch)
		}
	case []any:
		for _, item := range typed {
			appendShownValueText(buf, item, cells, scratch)
		}
	case string:
		buf.Str(strings.ToLower(typed)).Byte(' ')
	case nil:
	default:
		encoded, err := json.Marshal(typed)
		if err == nil {
			buf.Str(strings.ToLower(string(encoded))).Byte(' ')
		}
	}
}

// applyCount counts items and returns JSON {"count": N}.
// If input is JSON, counts array elements or map keys
// (unwrapping single-key wrappers). Otherwise counts non-empty lines.
func applyCount(input string) (string, string) {
	if input == "" {
		return "{\"count\":0}\n", ""
	}
	rows, isJSON, msg := rowsForOperator(input, "count")
	if msg != "" {
		return "", msg
	}
	if isJSON {
		return textbuf.StrIntStr("{\"count\":", int64(len(rows)), "}\n"), ""
	}
	return applyCountLines(input), ""
}

func applyCountLines(input string) string {
	n := 0
	for line := range strings.SplitSeq(input, "\n") {
		if line != "" {
			n++
		}
	}
	return textbuf.StrIntStr("{\"count\":", int64(n), "}\n")
}

// rowsForOperator finds the rows a row operator acts on, and refuses by name
// when the answer has none.
//
// countItems used to answer the number of top-level KEYS for an answer carrying
// rows beside aggregates, so `| count` over a payload of six keys answered 6.
// That is a plausible number, and not the question that was asked.
// truncateItems had the same hole from the other side: it unwrapped a map of
// exactly one key and left a map of six alone, so `| first 1` over an answer
// holding rows beside aggregates answered the whole payload.
//
// isJSON false means a format operator upstream already rendered the answer,
// and the operator falls back to lines.
func rowsForOperator(input, operator string) (rows []any, isJSON bool, errMsg string) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return nil, false, ""
	}
	rows, _, ok := rowsIn(data)
	if ok {
		return rows, true, ""
	}
	return nil, true, rowOperatorRefusal(operator, "", data)
}

// rowOperatorRefusal says why a row operator cannot apply, and what to do about
// it. An operator the answer cannot support is refused BY NAME: accepting it
// and answering something is worse, because the answer looks plausible.
//
// On a multi-list document, the refusal suggests `| get <list-key> | <op>` so
// the operator can zoom directly into one list. On a single document with no
// list, line-capable operators suggest `| text | <op>` while field-aware
// structured operators suggest inspecting the document keys with `| json`.
func rowOperatorRefusal(operator, arg string, data any) string {
	var problem, why, fix textbuf.Buffer
	problem.Str(operator).Str(" needs rows, and this answer has none: ")
	if keys := rowKeys(data); len(keys) > 1 {
		slices.Sort(keys)
		problem.Str("it holds several lists (").Str(textbuf.Join(keys, ", ")).Str(")")
		why.Str("zoom into one list first with '| get <list-key>' so ").Str(operator).Str(" acts on its rows")
		fix.Str("| get ").Str(keys[0]).Str(" | ").Str(operator)
		if arg != "" {
			fix.Str(" ").Str(arg)
		}
		return opererr.New(problem.String(), why.String(), fix.String()).Error()
	}
	problem.Str("it holds one document")
	if kind, known := knownPipeOps[operator]; known && !isLineTransformOp(kind) {
		why.Str(operator).Str(" acts on the rows of a list; inspect the document keys or zoom into a nested list with '| get <field>'")
		fix.Str("| json")
		return opererr.New(problem.String(), why.String(), fix.String()).Error()
	}
	why.Str(operator).Str(" acts on the rows of a list, but after '| ").Str(pipeNameText).
		Str("' ").Str(operator).Str(" acts on the rendered lines instead")
	fix.Str("| ").Str(pipeNameText).Str(" | ").Str(operator)
	if arg != "" {
		fix.Str(" ").Str(arg)
	}
	return opererr.New(problem.String(), why.String(), fix.String()).Error()
}

// isFormatOp reports whether the operator decides the shape of the answer.
// A chain names at most one of them, and naming one stops the configured
// default being appended. pipeRaw is one: it names the dispatcher's JSON as
// the shape, which is a choice like any other.
func isFormatOp(k pipeKind) bool {
	return k == pipeJSON || k == pipeNDJSON || k == pipeTable || k == pipeText || k == pipeYAML || k == pipeRaw
}

// formatForcesLineTransforms reports whether rendered lines become the input.
// JSON and raw instead preserve structured row semantics.
func formatForcesLineTransforms(k pipeKind) bool {
	return k == pipeNDJSON || k == pipeTable || k == pipeText || k == pipeYAML
}

// isDataTransformOp reports whether an operator changes or selects the answer
// in hand. Metadata can be injected before a later format only after the last
// such operator, or it would become input to that operator.
func isDataTransformOp(k pipeKind) bool {
	// This predicate selects operators that change or select answer data.
	//exhaustive:ignore
	switch k {
	case pipeMatch, pipeExclude, pipeWhere, pipeSort, pipeCount,
		pipeResolve, pipeOrigin, pipeFirst, pipeLast,
		pipeSelect, pipeHide, pipeGet, pipeStatus, pipeSummary:
		return true
	default:
		return false
	}
}

func isStructuredTransformOp(k pipeKind) bool {
	// This predicate selects operators that require structured fields.
	//exhaustive:ignore
	switch k {
	case pipeSelect, pipeHide, pipeFill, pipeResolve, pipeOrigin,
		pipeGet, pipeWhere, pipeSort, pipeStatus, pipeSummary:
		return true
	default:
		return false
	}
}

func isLineTransformOp(k pipeKind) bool {
	// This predicate selects operators that can transform rendered lines.
	//exhaustive:ignore
	switch k {
	case pipeMatch, pipeExclude, pipeCount, pipeFirst, pipeLast:
		return true
	default:
		return false
	}
}

func injectPipeMeta(input string, meta pipeChainMeta) (string, string) {
	if len(meta) == 0 {
		return input, ""
	}
	trimmed := strings.TrimSpace(input)
	var data any
	if err := decodePipeJSON(strings.NewReader(trimmed), &data); err != nil {
		return input, ""
	}
	switch val := data.(type) {
	case map[string]any:
		if _, exists := val[pipeMetaKey]; exists {
			return input, `pipe metadata cannot be added: answer already has field "pipe"; use | raw to preserve the unmodified answer`
		}
		val[pipeMetaKey] = meta
		out, err := marshalPipeJSON(val)
		if err != nil {
			return input, ""
		}
		return string(out), ""
	case []any:
		wrapped := map[string]any{"data": val, pipeMetaKey: meta}
		out, err := marshalPipeJSON(wrapped)
		if err != nil {
			return input, ""
		}
		return string(out), ""
	}
	return input, ""
}

func applyFirst(input, arg string) (string, string) {
	return applyTake(input, arg, "first", false)
}

func applyLast(input, arg string) (string, string) {
	return applyTake(input, arg, "last", true)
}

// applyTake is `first` and `last`: both take N rows, from one end or the other.
//
// The rows are replaced IN PLACE, so an envelope keeps its aggregates and only
// its row list is shortened. truncateItems returned the whole value untouched
// for a map of more than one key, which is why `| first 1` over an answer
// holding rows beside aggregates answered the entire payload.
func applyTake(input, arg, operator string, fromEnd bool) (string, string) {
	n, err := strconv.Atoi(arg)
	if err != nil || n <= 0 {
		return input, ""
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return applyTakeLines(input, arg, fromEnd), ""
	}
	rows, keys, key, ok := rowsInKeyed(data)
	if !ok {
		return "", rowOperatorRefusal(operator, arg, data)
	}
	keep := make([]int, 0, len(rows))
	for i := range rows {
		keep = append(keep, i)
	}
	keep = sliceInts(keep, n, fromEnd)
	data = selectRows(data, key, keys, rows, keep)
	out, err := marshalPipeJSON(data)
	if err != nil {
		return input, ""
	}
	return string(out), ""
}

func applyTakeLines(input, arg string, fromEnd bool) string {
	n, err := strconv.Atoi(arg)
	if err != nil || n <= 0 {
		return input
	}
	if fromEnd {
		return applyLastLines(input, n)
	}
	return applyFirstLines(input, n)
}

// sliceInts takes N row indices from one end, which is what `first` and `last`
// each ask for.
func sliceInts(idx []int, n int, fromEnd bool) []int {
	if n >= len(idx) {
		return idx
	}
	if fromEnd {
		return idx[len(idx)-n:]
	}
	return idx[:n]
}

func applyFirstLines(input string, n int) string {
	if input == "" {
		return ""
	}
	var b textbuf.Buffer
	i := 0
	for line := range strings.SplitSeq(input, "\n") {
		if i >= n {
			break
		}
		b.Str(line).Byte('\n')
		i++
	}
	return b.String()
}

func applyLastLines(input string, n int) string {
	lines := strings.Split(input, "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if n >= len(lines) {
		return input
	}
	var b textbuf.Buffer
	for _, line := range lines[len(lines)-n:] {
		b.Str(line).Byte('\n')
	}
	return b.String()
}

// decodePipeJSON preserves number tokens and accepts exactly one JSON value.
// The EOF check keeps the fallback semantics of json.Unmarshal for trailing data.
func decodePipeJSON(input io.Reader, target any) error {
	decoder := json.NewDecoder(input)
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after JSON value")
	}
	return nil
}

// marshalPipeJSON encodes v on one line, as every pipe operation that prints
// JSON encodes it: `<`, `>` and `&` stay the characters the payload holds.
// encoding/json escapes them by default for HTML, which printed a usage line's
// `<id>` as a six-character unicode escape on the `| json` an operator reads,
// where the payload holds `<id>`. A site that encodes a value
// only to compare it, never to print it, keeps json.Marshal.
func marshalPipeJSON(v any) ([]byte, error) {
	return encodePipeJSON(v, "")
}

// marshalPipeJSONIndent is marshalPipeJSON indented by two spaces, as
// json.MarshalIndent(v, "", "  ") lays it out.
func marshalPipeJSONIndent(v any) ([]byte, error) {
	return encodePipeJSON(v, "  ")
}

// encodePipeJSON is the one encoder behind marshalPipeJSON and
// marshalPipeJSONIndent; an empty indent writes one line.
func encodePipeJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if indent != "" {
		encoder.SetIndent("", indent)
	}
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	// Encode ends the value with a newline json.Marshal does not write.
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

// applyJSON reformats JSON output as valid JSON. Single-key wrapper maps
// containing arrays are unwrapped. "pretty" indents, "compact" produces one
// line. Neither escapes `<`, `>` or `&` (marshalPipeJSON).
func applyJSON(input, mode string) string {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return input
	}

	data = unwrapSingleKeyArray(data)

	if mode == jsonCompact {
		out, err := marshalPipeJSON(data)
		if err != nil {
			return input
		}
		return string(out)
	}

	out, err := marshalPipeJSONIndent(data)
	if err != nil {
		return input
	}
	return string(out)
}

// applyNDJSON reformats JSON output as newline-delimited JSON (one compact
// value per line). An answer whose envelope holds one list of rows (found by
// rowsIn) beside other keys prints one line per row, each collapsed rejected
// row as its own line, and then one last line carrying every other key of the
// envelope; an answer with zero rows prints that last line alone. An envelope
// carrying folded display metadata (pipeMetaKey) or more than one list stays
// one document on one line.
func applyNDJSON(input string) string {
	return applyNDJSONForChain(input, false)
}

// applyNDJSONForChain is applyNDJSON for a pipe chain. When dropScalars is true
// (a line transform follows `| ndjson`), the trailing line of other envelope
// keys is omitted so line operations (`| ndjson | count`, `| ndjson | last 1`)
// act on the rows alone, matching the streamed record renderer.
func applyNDJSONForChain(input string, dropScalars bool) string {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return input
	}

	if arr, isArr := data.([]any); isArr {
		return marshalNDJSON(arr, marshalPipeJSON)
	}

	if obj, isObj := data.(map[string]any); isObj {
		if rows, rejected, rest, ok := ndjsonEnvelope(obj); ok {
			var sb textbuf.Buffer
			appendNDJSONLines(&sb, rows, marshalPipeJSON)
			appendNDJSONLines(&sb, rejected, marshalPipeJSON)
			if !dropScalars {
				if len(rest) > 0 {
					if out, err := marshalPipeJSON(rest); err == nil {
						sb.Write(out) //nolint:errcheck // textbuf.Write never fails
						sb.Byte('\n')
					}
				}
			}
			return sb.String()
		}
	}

	out, err := marshalPipeJSON(data)
	if err != nil {
		return input
	}
	var tb textbuf.Buffer
	tb.Str(string(out)).Byte('\n')
	return tb.String()
}

// ndjsonEnvelope unpacks an object holding one list of rows (found by rowsIn),
// optional rejected rows from record collapse (rpc.AnswerErrorsKey), and any
// remaining envelope keys (such as counters). An object carrying folded pipe
// metadata (pipeMetaKey) stays one document.
func ndjsonEnvelope(m map[string]any) (rows, rejected []any, rest map[string]any, ok bool) {
	if _, hasPipeMeta := m[pipeMetaKey]; hasPipeMeta {
		return nil, nil, nil, false
	}
	if rawErrors, hasErrors := m[rpc.AnswerErrorsKey]; hasErrors {
		if errList, isList := rawErrors.([]any); isList {
			withoutErrors := mapWithoutKey(m, rpc.AnswerErrorsKey)
			if r, rowKey, found := singleArrayRows(withoutErrors); found {
				return r, errList, envelopeRest(withoutErrors, rowKey), true
			}
		}
	}
	r, rowKey, found := singleArrayRows(m)
	if !found {
		return nil, nil, nil, false
	}
	return r, nil, envelopeRest(m, rowKey), true
}

// singleArrayRows answers the one JSON array row list in m found by rowsIn,
// returning false for empty maps, identity maps, and documents holding zero or
// several row sets.
func singleArrayRows(m map[string]any) (rows []any, rowKey string, ok bool) {
	r, keys, key, found := rowsInKeyed(m)
	if !found {
		return nil, "", false
	}
	if key == "" {
		return nil, "", false
	}
	if keys != nil {
		return nil, "", false
	}
	return r, key, true
}

func mapWithoutKey(m map[string]any, drop string) map[string]any {
	out := make(map[string]any, max(0, len(m)-1))
	for k, v := range m {
		if k != drop {
			out[k] = v
		}
	}
	return out
}

func envelopeRest(m map[string]any, rowKey string) map[string]any {
	if len(m) <= 1 {
		return nil
	}
	return mapWithoutKey(m, rowKey)
}

func unwrapSingleKeyArray(v any) any {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return v
	}
	for _, inner := range m {
		if arr, isArr := inner.([]any); isArr {
			return arr
		}
	}
	return v
}

func marshalNDJSON(arr []any, marshal func(any) ([]byte, error)) string {
	var sb textbuf.Buffer
	appendNDJSONLines(&sb, arr, marshal)
	return sb.String()
}

func appendNDJSONLines(sb *textbuf.Buffer, arr []any, marshal func(any) ([]byte, error)) {
	for _, item := range arr {
		out, err := marshal(item)
		if err != nil {
			continue
		}
		sb.Write(out) //nolint:errcheck // textbuf.Write never fails
		sb.Byte('\n')
	}
}

// applyYAML reformats JSON output as valid YAML.
// Non-JSON input passes through unchanged.
func applyYAML(input string) string {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return input
	}
	return RenderYAML(data)
}

// PipeErrorPrefix marks a formatted answer that is a REFUSAL rather than data.
//
// A chain can fail after the command has run — an operator the answer's shape
// cannot support is the common case — and by then the only channel back to the
// caller is the formatted string. A caller that must not treat a refusal as
// data reads this prefix; IsPipeError is that reading.
const PipeErrorPrefix = "pipe error: "

// IsPipeError reports whether a formatted answer is a refusal rather than data,
// so a caller can exit non-zero instead of printing the message as an answer.
func IsPipeError(answer string) bool {
	return strings.HasPrefix(answer, PipeErrorPrefix)
}

func pipeError(msg string) string {
	var tb textbuf.Buffer
	return tb.Str(PipeErrorPrefix).Str(msg).String()
}

// processPipesChecked splits user input into a command and a formatting function,
// validating the pipe chain upfront. The returned function applies pipe operators
// (table, json, yaml, match, count) to raw JSON output. If no pipes are present,
// the formatter returns raw JSON unchanged. Returns a non-empty errMsg (and a nil
// format) if the pipe chain is invalid.
func processPipesChecked(input string) (command string, format func(string) string, errMsg string) {
	command, ops, err := parseExecutionPipeChain(input)
	if err != nil {
		return command, nil, err.Error()
	}
	part := partitionPipeChain(command, ops)
	style := applyRenderOptions(part.renderStyle(), RenderOptions{}, part.renderDepth)
	command, ops, meta := part.command, part.residual, part.meta
	command = commandInInstanceOf(input, command)
	if msg := validatePipesForSurfaceAfterReplace(part.renderCommand(), ops, pipeSurfaceOneShot, true, part.answerReplaced); msg != "" {
		return command, nil, msg
	}

	if len(ops) == 0 {
		return command, func(s string) string {
			result, msg := injectPipeMeta(s, meta)
			if msg != "" {
				return pipeError(msg)
			}
			return result
		}, ""
	}

	return command, func(rawJSON string) string {
		result, applyErr := applyPipesStyled(rawJSON, ops, meta, style)
		if applyErr != "" {
			return pipeError(applyErr)
		}
		return result
	}, ""
}

// ProcessStandalonePipesChecked prepares one pipe chain over JSON read from
// stdin. Unlike command paths, standalone input has no declaration registry:
// resolve and origin therefore walk every JSON field whose value is an address.
func ProcessStandalonePipesChecked(operators string, opts ...RenderOptions) (format func(string) string, errMsg string) {
	var renderOpts RenderOptions
	if len(opts) > 0 {
		renderOpts = opts[0]
	}
	ops, err := parsePipeOps(operators)
	if err != nil {
		return nil, err.Error()
	}
	for i := range ops {
		if isAddressOp(ops[i].kind) {
			ops[i].allAddressFields = true
		}
		if ops[i].kind == pipeResolve && renderOpts.needsDNS != nil {
			*renderOpts.needsDNS = true
		}
	}
	if msg := validatePipeLanguage(ops); msg != "" {
		return nil, msg
	}
	if msg := validateStreamOps(ops, pipeSurfaceOneShot); msg != "" {
		return nil, msg
	}
	if msg := validateSaveOps(ops, true); msg != "" {
		return nil, msg
	}
	meta := collectPipeMeta(ops)
	return func(input string) string {
		result, applyErr := applyPipesWithOptions(input, ops, meta, nil, renderOpts)
		if applyErr != "" {
			return pipeError(applyErr)
		}
		return result
	}, ""
}

// ProcessStandalonePipesCheckedWithOptions is ProcessStandalonePipesChecked
// with explicit human-rendering options (terminal width, nesting depth, and
// table orientation). needsDNS reports whether the chain contains | resolve.
func ProcessStandalonePipesCheckedWithOptions(operators string, opts RenderOptions) (format func(string) string, needsDNS bool, errMsg string) {
	opts.needsDNS = &needsDNS
	format, errMsg = ProcessStandalonePipesChecked(operators, opts)
	return format, needsDNS, errMsg
}

// PipeFlags captures display-mode and data-transform flags from a pipe chain,
// and the operations its command declares (Declared, in chain order, nil when
// it declares none), which the caller MUST hand to the handler it starts.
type PipeFlags struct {
	Log       bool
	Resolve   bool
	Origin    bool
	HasFormat bool
	Declared  []PipeOperation
}

// pipeOperationsKey is the context key ContextWithPipeOperations sets.
type pipeOperationsKey struct{}

// ContextWithPipeOperations answers ctx carrying the operations a command
// declares, for a handler started with a context rather than a ValidatedArgs
// (the model's live views: PingFactory, TracerouteFactory). The handler reads
// them with PipeOperationsFromContext.
func ContextWithPipeOperations(ctx context.Context, operations []PipeOperation) context.Context {
	return context.WithValue(ctx, pipeOperationsKey{}, slices.Clone(operations))
}

// PipeOperationsFromContext answers a copy of the operations
// ContextWithPipeOperations attached, nil when none were.
func PipeOperationsFromContext(ctx context.Context) []PipeOperation {
	// A context that carries no list is a command that declares none.
	operations, _ := ctx.Value(pipeOperationsKey{}).([]PipeOperation)
	return slices.Clone(operations)
}

// ProcessStreamPipes prepares a local streaming chain and reports its display
// flags. The returned StreamSaves owns any `| save` temporary files. The caller
// MUST write displayed event bytes to it, then call Commit after stream success
// or Abort after any failure.
//
// sessionFormat is the caller's per-session format override. Pass "" for none.
func ProcessStreamPipes(input, sessionFormat string) (cmd string, format func(string) string, flags PipeFlags, saves *StreamSaves, errMsg string) {
	return processStreamPipes(input, sessionFormat, true)
}

// ProcessRemoteStreamPipes prepares a stream on behalf of a remote operator.
// It exposes the same stream surface as ProcessStreamPipes. Remote validation
// refuses `| save`, opens no file, and gives this API no save lifecycle.
func ProcessRemoteStreamPipes(input, sessionFormat string) (cmd string, format func(string) string, flags PipeFlags, errMsg string) {
	cmd, format, flags, _, errMsg = processStreamPipes(input, sessionFormat, false)
	return cmd, format, flags, errMsg
}

func processStreamPipes(input, sessionFormat string, saveAllowed bool) (cmd string, format func(string) string, flags PipeFlags, saves *StreamSaves, errMsg string) {
	cmd, ops, err := parseExecutionPipeChain(input)
	if err != nil {
		return cmd, nil, PipeFlags{}, nil, err.Error()
	}
	part := partitionPipeChain(cmd, ops)
	style := applyRenderOptions(part.renderStyle(), RenderOptions{}, part.renderDepth)
	cmd, ops, meta := commandInInstanceOf(input, part.command), part.residual, part.meta
	// The caller MUST hand these to the handler it starts, as every route
	// hands the declared list (ContextWithPipeOperations for a handler that
	// takes a context, not a ValidatedArgs).
	flags.Declared = slices.Clone(part.declared)

	if msg := validatePipesForSurfaceAfterReplace(part.renderCommand(), ops, pipeSurfaceStream, saveAllowed, part.answerReplaced); msg != "" {
		return cmd, nil, PipeFlags{}, nil, msg
	}

	flags.Log = hasLogOp(ops)
	for _, op := range ops {
		// Only address-enrichment operators set these stream display flags.
		//exhaustive:ignore
		switch op.kind {
		case pipeResolve:
			flags.Resolve = true
		case pipeOrigin:
			flags.Origin = true
		}
	}

	if saveAllowed {
		saves, errMsg = openStreamSaves(savePathsInChain(ops))
		if errMsg != "" {
			return cmd, nil, PipeFlags{}, nil, errMsg
		}
	}

	// The caller owns stream display mode and, on the local surface, save
	// lifecycle. ApplyPipes owns every operator that acts on one event.
	filtered := ops[:0]
	for _, op := range ops {
		if op.kind != pipeLog && op.kind != pipeSave {
			filtered = append(filtered, op)
		}
	}
	ops = filtered

	flags.HasFormat = hasFormatOp(ops)
	if !flags.HasFormat {
		ops = append(ops, pipeOp{kind: configuredDefault(sessionFormat)})
	}

	return cmd, func(rawJSON string) string {
		result, pipeErr := applyStreamEventPipes(rawJSON, ops, meta, style)
		if pipeErr != "" {
			return pipeError(pipeErr)
		}
		return result
	}, flags, saves, ""
}

var _ = env.MustRegister(env.EnvEntry{Key: "ze.cli.format", Type: env.TypeString, Default: pipeNameText, Description: "Default CLI output format (text, table, json, yaml, ndjson)"})

// configuredDefault returns the default pipe format to use when the input has no
// explicit format pipe.
//
// sessionFormat is the caller's per-session `set cli format` override; empty means
// "no override", in which case the configured default (ze.cli.format, plumbed from
// the environment cli format default YANG leaf) applies. The override is passed in
// rather than read from a global because it is per-session state: a CLI session
// storing it in the environment would change the format for every other concurrent
// session in the process.
//
// Falls back to pipeText if unset or invalid.
func configuredDefault(sessionFormat string) pipeKind {
	v := sessionFormat
	if v == "" {
		v = env.Get("ze.cli.format")
	}
	switch v {
	case pipeNameText:
		return pipeText
	case pipeNameTable:
		return pipeTable
	case pipeNameJSON:
		return pipeJSON
	case pipeNameYAML:
		return pipeYAML
	case "ndjson":
		return pipeNDJSON
	default:
		return pipeText
	}
}

// defaultFormatFor answers the format a chain naming none renders in. A
// command declaring ShapeBlob renders as text whatever the configured default
// is, because its text rendering is the bytes the operator asked for: a stored
// file shown as a table or as YAML of its envelope is not the file.
func defaultFormatFor(command, sessionFormat string) pipeKind {
	if shape, declared := ShapeForCommand(command); declared && shape == ShapeBlob {
		return pipeText
	}
	return configuredDefault(sessionFormat)
}

// ProcessPipesDefaultFormatChecked is processPipesChecked with the configured
// default appended when the chain names no explicit format.
//
// This is the REMOTE form: the caller is a process expanding the chain on
// somebody else's behalf, so `| save` is refused. The SSH exec channel and
// every web surface use it. A process expanding a chain the operator typed into
// it uses ProcessPipesDefaultFormatLocal instead.
//
// sessionFormat is the caller's per-session format override; pass "" for none.
// See configuredDefault.
func ProcessPipesDefaultFormatChecked(input, sessionFormat string) (command string, format func(string) string, errMsg string) {
	return ProcessPipesDefaultFormatCheckedWithOptions(input, sessionFormat, RenderOptions{})
}

// ProcessPipesDefaultFormatCheckedWithOptions is ProcessPipesDefaultFormatChecked
// with explicit human-rendering options (terminal width, nesting depth, and
// table orientation).
func ProcessPipesDefaultFormatCheckedWithOptions(input, sessionFormat string, opts RenderOptions) (command string, format func(string) string, errMsg string) {
	return processPipesDefaultFormat(input, sessionFormat, false, opts)
}

// ProcessPipesDefaultFormatLocal is ProcessPipesDefaultFormatChecked for a
// chain the operator typed into THIS process, so the filesystem operators are
// theirs to use: `| save` writes as them, and the operating system's
// permissions are the whole answer to what they may write.
//
// The interactive client is the caller that needs it, and it is the surface a
// shell redirect cannot reach: the answer is drawn to a terminal and never
// reaches a pipe.
func ProcessPipesDefaultFormatLocal(input, sessionFormat string) (command string, format func(string) string, errMsg string) {
	return ProcessPipesDefaultFormatLocalWithOptions(input, sessionFormat, RenderOptions{})
}

// ProcessPipesDefaultFormatLocalWithOptions is ProcessPipesDefaultFormatLocal
// with explicit human-rendering options (terminal width, nesting depth, and
// table orientation).
func ProcessPipesDefaultFormatLocalWithOptions(input, sessionFormat string, opts RenderOptions) (command string, format func(string) string, errMsg string) {
	return processPipesDefaultFormat(input, sessionFormat, true, opts)
}

func processPipesDefaultFormat(input, sessionFormat string, saveAllowed bool, opts RenderOptions) (command string, format func(string) string, errMsg string) {
	command, apply, errMsg := processPipesDefaultFormatResult(input, sessionFormat, saveAllowed, opts)
	if errMsg != "" {
		return command, nil, errMsg
	}
	return command, func(rawJSON string) string {
		result, failure := apply(rawJSON)
		if failure != "" {
			return pipeError(failure)
		}
		return result
	}, ""
}

// ProcessPipesDefaultFormatResult is the remote formatter with application
// errors kept separate from output. A successful answer may itself start with
// diagnostic-looking text; transports must use this outcome instead of parsing
// rendered bytes. Caller-local filesystem operators remain refused.
func ProcessPipesDefaultFormatResult(input, sessionFormat string) (command string, format func(string) (string, string), errMsg string) {
	return ProcessPipesDefaultFormatResultWithOptions(input, sessionFormat, RenderOptions{})
}

// ProcessPipesDefaultFormatResultWithOptions is ProcessPipesDefaultFormatResult
// with explicit human-rendering options (terminal width, nesting depth, and
// table orientation).
func ProcessPipesDefaultFormatResultWithOptions(input, sessionFormat string, opts RenderOptions) (command string, format func(string) (string, string), errMsg string) {
	return processPipesDefaultFormatResult(input, sessionFormat, false, opts)
}

func processPipesDefaultFormatResult(input, sessionFormat string, saveAllowed bool, opts RenderOptions) (command string, format func(string) (string, string), errMsg string) {
	plan, problem := prepareDocumentPipesWithOptions(input, sessionFormat, saveAllowed, opts)
	if problem != "" {
		return plan.command, nil, problem
	}

	return plan.command, func(rawJSON string) (string, string) {
		return applyPipesStyled(rawJSON, plan.ops, plan.meta, plan.style)
	}, ""
}
