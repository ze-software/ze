// Design: docs/architecture/api/commands.md — CLI pipe operators
// Overview: pipe_records.go — the chain the records pass through before this
// Related: pipe.go — the same operator chain applied to one whole payload
//
// render_records.go turns the records of one answer into the bytes an operator
// reads. It is the edge that owns both the rendering writer and the decision to
// keep record streaming or run one ordered document chain.
//
// Two decisions live in this file and they are independent.
//
// The first is what the answer IS. A walk that ends within
// rpc.AnswerBufferThreshold records is one document. A walk that passes the
// threshold is a stream unless operator order requires a rendered document.
// A format followed by a row transform usually requires that document at every
// row count. NDJSON line transforms retain the record path and its bounds.
//
// The second is how the answer is RENDERED, and it is read from the chain. Only
// `| ndjson` names one JSON value per line, so only `| ndjson` can be written as
// the records arrive. Every other format renders a document: `| json` and
// `| yaml` serialize one, `| table` and `| text` measure a column over every row,
// and `| raw` is the document itself. Those collect, which is the cost R-6 of
// spec-streaming-answer-protocol accepts and states rather than hides.

package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// RecordAnswer is what a walk turned out to be, for the caller that frames it.
//
// Type is rpc.AnswerTypeDocument when the walk ended within the threshold or
// operator order requires one rendered document. Otherwise it is
// rpc.AnswerTypeMap or rpc.AnswerTypeTable. Count and Faults are the records the
// chain produced, not the records the command did: `| count` answers one record
// whatever it counted. Fields is the positional schema after every selection
// and enrichment, and is empty once NDJSON has made each row self-describing.
type RecordAnswer struct {
	Type   string
	Fields []string
	Count  uint64
	Faults uint64
}

// RenderRecords runs the pipe chain in input over rows and writes the rendering
// to w, one record at a time where the chain allows it.
//
// key and fields are the envelope and the column schema the answer declares.
// sessionFormat is the caller's `set cli format` override, empty for none; the
// configured default (ze.cli.format) applies when the chain names no format,
// exactly as it does for a whole payload.
//
// The returned RecordAnswer describes the answer for a caller that frames it.
// An error means the rendering did not reach w whole: the chain was refused
// before any record was pulled, or a write failed part way and the walk stopped
// because every later record would be produced for nobody.
func RenderRecords(w io.Writer, input, sessionFormat, key string, fields []string, rows iter.Seq[rpc.Record]) (RecordAnswer, error) {
	return RenderRecordsWithOptions(w, input, sessionFormat, key, fields, rows, RenderOptions{})
}

// RenderRecordsWithOptions is RenderRecords with explicit human-rendering
// options (terminal width, nesting depth, and table orientation) and the
// envelope scalars of the answer (RenderOptions.Scalars).
//
// The scalars describe every row the command produced, whichever of them the
// chain kept, as the counters of a document do under the same chain, and the
// chain leaves the scalars it leaves of a document (chainScalars). A rendered
// document carries them beside its rows. `| ndjson` writes them as one last
// line at every size (streamed and collapsed alike), which is no record and is
// counted in no count; a chain that transforms its lines (`| ndjson | first 3`)
// asked for rows as lines, so it states none.
func RenderRecordsWithOptions(
	w io.Writer,
	input, sessionFormat, key string,
	fields []string,
	rows iter.Seq[rpc.Record],
	opts RenderOptions,
) (RecordAnswer, error) {
	resolve := opts.Resolve
	// refuse-by-default: guards RenderRecordsWithOptions -- a caller in a process with no dispatcher passes none, and this process's own resolver is the one that knows its commands.
	if resolve == nil {
		resolve = dispatchedCommand
	}
	canonical, err := canonicalLineWith(input, resolve)
	if err != nil {
		return RecordAnswer{}, err
	}
	input = canonical
	command, ops := parsePipeChain(input)
	part := partitionPipeChain(command, ops)
	style := applyRenderOptions(part.renderStyle(), opts, part.renderDepth)
	chain, meta := part.residual, part.meta
	if msg := ValidatePipes(chain); msg != "" {
		return RecordAnswer{}, errors.New(msg)
	}
	if msg := validateDeclaredShapeAfterReplace(part.renderCommand(), chain, part.answerReplaced); msg != "" {
		return RecordAnswer{}, errors.New(msg)
	}
	if requiresDocumentPipeline(chain) {
		docOps := chain
		if !hasFormatOp(docOps) {
			docOps = append(slices.Clone(docOps), pipeOp{kind: defaultFormatFor(part.renderCommand(), sessionFormat)})
		}
		return renderRecordsDocument(w, key, fields, rows, opts.Scalars, docOps, meta, style)
	}

	answered := chainAnswersItsOwnDocument(chain)
	scalars := chainScalars(chain, opts.Scalars)
	explicitNDJSON := false
	for _, op := range chain {
		if op.kind == pipeNDJSON {
			explicitNDJSON = true
			break
		}
	}
	ops = renderOps(chain, sessionFormat)
	// The chain runs over the records BEFORE the threshold is measured, so the
	// threshold is measured over what the operator receives. `| first 10` and
	// `| count` are therefore bounded answers however long the walk behind them
	// is, which is what makes them cost ten rows and one integer. Display also
	// narrows a positional head schema beside each row's values.
	records, fields, msg := applyPipesRecords(input, fields, rows)
	if msg != "" {
		return RecordAnswer{}, errors.New(msg)
	}

	// NDJSON followed by a line transform stays record-shaped. Positional rows
	// already became self-describing objects when applyPipesRecords reached the
	// NDJSON operator. Singleton metadata preserves document-path output. The
	// wrapper retains at most one transformed record.
	lineTransformedNDJSON := ndjsonBeforeLineTransform(chain)
	if lineTransformedNDJSON && len(meta) > 0 {
		records = recordsWithSingletonMetadata(records, meta)
		meta = nil
	}

	answer := RecordAnswer{
		Type:   rpc.AnswerTypeDocument,
		Fields: append([]string(nil), fields...),
	}
	streamed := streamsPerRecord(ops, fields, meta)

	// held is the window the answer is decided in. It grows to the threshold
	// and stops there when the rendering can stream, and it grows to the whole
	// answer when the rendering needs a document.
	var held []rpc.Record
	writing := false
	for record := range records {
		switch {
		case len(record.Fault) > 0:
			answer.Faults++
		case len(record.Item) > 0:
			answer.Count++
		default:
			return answer, errEmptyRenderedRecord
		}

		if writing {
			if err := writeRecordJSON(w, record, explicitNDJSON); err != nil {
				return answer, err
			}
			continue
		}

		held = append(held, record)
		if len(held) <= rpc.AnswerBufferThreshold {
			continue
		}

		// One record past the threshold, so this answer is not one document.
		// The records already held go out first, in the order the walk
		// produced them, and the rest follow as they arrive.
		answer.Type = rpc.AnswerStreamType(fields)
		if !streamed {
			continue
		}
		for i := range held {
			if err := writeRecordJSON(w, held[i], explicitNDJSON); err != nil {
				return answer, err
			}
		}
		held = nil
		writing = true
	}

	if writing {
		if lineTransformedNDJSON {
			return answer, nil
		}
		return answer, writeScalarsLine(w, key, scalars)
	}
	if lineTransformedNDJSON {
		for i := range held {
			if err := writeRecordJSON(w, held[i], explicitNDJSON); err != nil {
				return answer, err
			}
		}
		return answer, nil
	}
	return answer, writeDocument(w, held, key, fields, answered, scalars, ops, meta, style)
}

// requiresDocumentPipeline reports whether the chain needs the whole collapsed
// document before running (format before transform, or whole-collection
// operators such as sort, get, status, and summary).
func requiresDocumentPipeline(ops []pipeOp) bool {
	if formatBeforeDataTransform(ops) {
		return true
	}
	for _, op := range ops {
		// Only whole-collection operators require collapsing records into a document.
		//exhaustive:ignore
		switch op.kind {
		case pipeSort, pipeGet, pipeStatus, pipeSummary:
			return true
		}
	}
	return false
}

// formatBeforeDataTransform reports whether a later operator needs the rendered
// document. NDJSON is the exception. Each record is one rendered line. Match,
// count, first and last keep their record wrappers and their bounds.
func formatBeforeDataTransform(ops []pipeOp) bool {
	var format pipeKind
	formatSeen := false
	for _, op := range ops {
		if isFormatOp(op.kind) {
			format = op.kind
			formatSeen = true
			continue
		}
		if !formatSeen || !isDataTransformOp(op.kind) {
			continue
		}
		if format == pipeNDJSON && isLineTransformOp(op.kind) {
			continue
		}
		return true
	}
	return false
}

func ndjsonBeforeLineTransform(ops []pipeOp) bool {
	ndjsonSeen := false
	for _, op := range ops {
		if isFormatOp(op.kind) {
			ndjsonSeen = op.kind == pipeNDJSON
			continue
		}
		if ndjsonSeen && isLineTransformOp(op.kind) {
			return true
		}
	}
	return false
}

func renderRecordsDocument(
	w io.Writer,
	key string,
	fields []string,
	rows iter.Seq[rpc.Record],
	scalars func() []rpc.EnvelopeScalar,
	ops []pipeOp,
	meta pipeChainMeta,
	style tableStyle,
) (RecordAnswer, error) {
	answer := RecordAnswer{Type: rpc.AnswerTypeDocument}
	var held []rpc.Record
	for record := range rows {
		switch {
		case len(record.Fault) > 0:
			answer.Faults++
		case len(record.Item) > 0:
		default:
			return answer, errEmptyRenderedRecord
		}
		held = append(held, record)
	}
	document, err := answerDocument(held, key, fields, false, scalars)
	if err != nil {
		return answer, err
	}
	if formatAt := formatWithoutLaterTransform(ops); formatAt >= 0 {
		// Run pre-format transforms first so answer.Count reflects the exact
		// row count (0 on empty rows, N on N rows) before a format like
		// `| ndjson` appends trailing envelope scalars or `| table` draws lines.
		splitStyle := style
		splitStyle.request = columnsInChain(ops)
		splitStyle = applyRenderModifiers(splitStyle, ops).withChain(ops)
		preFormat, errMsg := applyPipesWithStyle(string(document), ops[:formatAt], nil, splitStyle, pipeSurfaceOneShot)
		if errMsg != "" {
			return answer, errors.New(errMsg)
		}
		answer.Count = renderedRecordCount(preFormat, false)
		metaForFormat := meta
		if !chainInjectsMetadata(ops, metaForFormat) {
			metaForFormat = nil
		}
		splitStyle.chainAt = formatAt
		rendered, errMsg := applyPipesWithStyle(preFormat, ops[formatAt:], metaForFormat, splitStyle, pipeSurfaceOneShot)
		if errMsg != "" {
			return answer, errors.New(errMsg)
		}
		return answer, writeRenderedDocument(w, rendered)
	}
	rendered, errMsg := applyPipesStyled(string(document), ops, meta, style)
	if errMsg != "" {
		return answer, errors.New(errMsg)
	}
	answer.Count = renderedRecordCount(rendered, chainInjectsMetadata(ops, meta))
	return answer, writeRenderedDocument(w, rendered)
}

// formatWithoutLaterTransform returns the index of the chain's format operator
// when no data or line transform follows it, or -1 otherwise.
func formatWithoutLaterTransform(ops []pipeOp) int {
	formatAt := -1
	for i, op := range ops {
		if isFormatOp(op.kind) {
			formatAt = i
			continue
		}
		if formatAt >= 0 && (isLineTransformOp(op.kind) || isDataTransformOp(op.kind)) {
			return -1
		}
	}
	return formatAt
}

func chainInjectsMetadata(ops []pipeOp, meta pipeChainMeta) bool {
	if len(meta) == 0 {
		return false
	}
	for _, op := range ops {
		if op.kind == pipeRaw {
			return false
		}
		if op.kind == pipeNDJSON {
			if !hasRowSelectionMeta(meta) {
				return false
			}
		}
	}
	return true
}

func renderedRecordCount(rendered string, hasMetadata bool) uint64 {
	trimmed := strings.TrimSpace(rendered)
	if trimmed == "" {
		return 0
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(trimmed), &data); err == nil {
		if object, ok := data.(map[string]any); ok {
			if hasMetadata {
				delete(object, pipeMetaKey)
			}
		}
		if rows, _, ok := rowsIn(data); ok {
			return uint64(len(rows))
		}
		return 1
	}
	var count uint64
	for line := range strings.SplitSeq(rendered, "\n") {
		if line != "" {
			count++
		}
	}
	return count
}

// chainAnswersItsOwnDocument reports whether the chain answers a document of
// its own rather than the rows of the command's answer.
//
// `| count` is the one operator that does. It answers {"count":N} whatever it
// counted, and the string path replaces the whole payload for the same reason
// (applyCount, pipe.go). Every other operator on the record path filters,
// shapes or decorates the rows it was given, and those rows still belong to the
// command that produced them.
func chainAnswersItsOwnDocument(ops []pipeOp) bool {
	for _, op := range ops {
		if op.kind == pipeCount {
			return true
		}
	}
	return false
}

// chainScalars is what the chain leaves of the envelope scalars of an answer
// whose rows it reads one record at a time. The operators that name fields
// reach the scalars of a document, so they reach these too, and one chain
// leaves the same counters on both sides of the buffering threshold: `| select`
// keeps the rows' fields and no counter, `| hide` drops the counter it names,
// and `| count` replaces the envelope.
func chainScalars(ops []pipeOp, scalars func() []rpc.EnvelopeScalar) func() []rpc.EnvelopeScalar {
	if scalars == nil {
		return nil
	}
	if chainAnswersItsOwnDocument(ops) {
		return nil
	}
	if columnsInChain(ops).selects() {
		return nil
	}
	hidden := make(map[string]struct{})
	for _, op := range ops {
		if op.kind == pipeHide {
			maps.Copy(hidden, keepFields(parseHide(op.arg)))
		}
	}
	if len(hidden) == 0 {
		return scalars
	}
	return func() []rpc.EnvelopeScalar {
		return slices.DeleteFunc(slices.Clone(scalars()), func(scalar rpc.EnvelopeScalar) bool {
			_, dropped := hidden[scalar.Key]
			return dropped
		})
	}
}

// writeDocument collapses the records the walk held into the one document a
// buffered rendering needs, with the envelope's scalars beside them, renders it
// through the format the chain named, and writes it.
func writeDocument(w io.Writer, held []rpc.Record, key string, fields []string, answered bool, scalars func() []rpc.EnvelopeScalar, ops []pipeOp, meta pipeChainMeta, style tableStyle) error {
	rendered, err := renderDocument(held, key, fields, answered, scalars, ops, meta, style)
	if err != nil {
		return err
	}
	return writeRenderedDocument(w, rendered)
}

func renderDocument(held []rpc.Record, key string, fields []string, answered bool, scalars func() []rpc.EnvelopeScalar, ops []pipeOp, meta pipeChainMeta, style tableStyle) (string, error) {
	document, err := answerDocument(held, key, fields, answered, scalars)
	if err != nil {
		return "", err
	}
	rendered, errMsg := applyPipesStyled(string(document), ops, meta, style)
	if errMsg != "" {
		return "", errors.New(errMsg)
	}
	return rendered, nil
}

func writeRenderedDocument(w io.Writer, rendered string) error {
	if rendered == "" {
		return nil
	}
	if _, err := io.WriteString(w, rendered); err != nil {
		return err
	}
	if rendered[len(rendered)-1] == '\n' {
		return nil
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// answerDocument is the one document the held records collapse to.
//
// A chain that filtered, shaped or decorated the command's rows still answers
// rows, so they collapse under the answer's envelope, beside the scalars the
// envelope carries. That collapse is rpc.CollapseRecordsScalars, which is what a
// surface reading the whole answer as one string gets from the same records
// (Records.MarshalJSON, internal/component/plugin/types.go), and one collapse
// for both is what keeps `| raw` answering the dispatcher's JSON byte for byte.
//
// A chain that answered for itself has already produced the whole document in
// one record, and that record IS the answer. Filing it under the envelope would
// put `{"count":N}` beneath a key naming the rows it counted, so
// `system command list | count` would answer one shape on the exec channel and
// another on every surface that reads the payload whole.
//
// A rejected row alongside it keeps the collapse. The envelope is then wrong
// about one record and right about the rejected ones, which is the lesser of
// the two, because a fault an operator never sees is one they act as if had not
// happened. Nothing on this channel produces a fault today.
func answerDocument(held []rpc.Record, key string, fields []string, answered bool, scalars func() []rpc.EnvelopeScalar) (json.RawMessage, error) {
	if answered && len(held) == 1 && len(held[0].Item) > 0 {
		return held[0].Item, nil
	}
	return rpc.CollapseRecordsScalars(key, fields, slices.Values(held), scalars)
}

// writeScalarsLine writes the envelope scalars of a streamed `| ndjson` answer
// as its last line, one canonical JSON object (alphabetical key order and
// unescaped HTML characters, matching applyNDJSONForChain on a collapsed
// document), because the rows went out one at a time and no document is left
// to carry them. key is the envelope the rows belong under, which no scalar
// may name. An answer that states none writes no line.
func writeScalarsLine(w io.Writer, key string, scalars func() []rpc.EnvelopeScalar) error {
	if scalars == nil {
		return nil
	}
	stated := scalars()
	if len(stated) == 0 {
		return nil
	}
	if key == "" {
		key = rpc.AnswerDefaultKey
	}
	raw, err := rpc.AppendScalarsObject(nil, key, stated)
	if err != nil {
		return err
	}
	var object any
	if err := decodePipeJSON(bytes.NewReader(raw), &object); err != nil {
		return err
	}
	line, err := marshalPipeJSON(object)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	n, err := w.Write(line)
	if err != nil {
		return err
	}
	if n != len(line) {
		return io.ErrShortWrite
	}
	return nil
}

// writeRecordJSON writes one record as one line of newline-delimited JSON.
//
// An explicit NDJSON chain has already decoded and canonically encoded every
// payload in recordsNDJSONRendered before a line transform saw it. Writing
// those exact bytes preserves metadata field order shared with ApplyPipes. A
// configured NDJSON default did not pass through that wrapper, so it is
// canonicalized here instead.
func writeRecordJSON(w io.Writer, record rpc.Record, alreadyRendered bool) error {
	line := recordPayload(record)
	if len(line) == 0 {
		return errEmptyRenderedRecord
	}
	if !alreadyRendered {
		var err error
		line, err = marshalRecordJSON(record)
		if err != nil {
			return err
		}
	}
	n, err := w.Write(line)
	if err != nil {
		return err
	}
	if n != len(line) {
		return io.ErrShortWrite
	}
	_, err = io.WriteString(w, "\n")
	return err
}

// streamsPerRecord reports whether the chain can be rendered one record at a
// time. Three properties must hold together, and each one is a shape a stream
// has no room for.
//
// The format must be `| ndjson`, the one operator that names a line for each
// value rather than one document for the answer.
//
// A positional answer becomes self-describing when the record pipeline reaches
// NDJSON. A non-empty schema here therefore means no NDJSON operator converted
// it, and the answer still needs a document that carries the schema.
//
// The chain must have folded no row-selection display metadata
// (hasRowSelectionMeta). Declared command-owned operations (`| limit ...`,
// views) shape the query at the command rather than folding residual display
// metadata, so they stream under `| ndjson` and emit rows plus trailing
// envelope scalars at every size; a row-selection chain such as
// `| first 10 | ndjson` collapses to one document carrying its `pipe` metadata
// so it keeps the same shape at every size.
func streamsPerRecord(ops []pipeOp, fields []string, meta pipeChainMeta) bool {
	if len(fields) > 0 {
		return false
	}
	if hasRowSelectionMeta(meta) {
		return false
	}
	for _, op := range ops {
		if op.kind == pipeNDJSON {
			return true
		}
	}
	return false
}

// renderOps returns the operators the RENDERING still owes once the records
// have passed through the chain, with the configured format appended when the
// chain named none.
//
// Data-shaping operators are dropped because applyPipesRecords already applied
// them. Display and fill remain because the renderer reads their requested
// column order. A display that selected record data is marked, so ApplyPipes
// reads its order without selecting the collapsed rows and faults a second time.
func renderOps(ops []pipeOp, sessionFormat string) []pipeOp {
	kept := make([]pipeOp, 0, len(ops)+1)
	selectionApplied := columnsInChain(ops).selects()
	for _, op := range ops {
		if op.kind == pipeSelect {
			op.selectionApplied = selectionApplied
		}
		if recordRendererKeeps(op.kind) {
			kept = append(kept, op)
		}
	}
	if !hasFormatOp(kept) {
		kept = append(kept, pipeOp{kind: configuredDefault(sessionFormat)})
	}
	return kept
}

func recordRendererKeeps(kind pipeKind) bool {
	// Keep column-order requests, render modifiers, and formats; record transforms have already run.
	//exhaustive:ignore
	switch kind {
	case pipeSelect, pipeFill, pipeDepth, pipeRecursive, pipeTranspose, pipeVertical, pipeWide:
		return true
	default:
		return isFormatOp(kind)
	}
}

// errEmptyRenderedRecord is what a record carrying neither a result nor a
// rejection earns. rpc.Record sets exactly one of the two, and the encoder
// refuses the same shape (rpc.ErrEmptyAnswerRecord);
// rendering it would put an empty line in front of the operator and count a row
// that carries nothing.
var errEmptyRenderedRecord = errors.New("answer record carries neither an item nor a fault")
