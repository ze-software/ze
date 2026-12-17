// Design: docs/architecture/api/commands.md — the pipe chain: declared operations and the residual chain
// Related: pipe.go — the chain parse, ApplyPipes and the surface wrappers that call the partition
// Related: pipe_filter.go — the registry of a command's declared operations
// Related: pipe_catalog.go — overridability and the answer shape an override is held to
//
// pipe_partition.go is the ONE place a typed pipe chain is split between the
// command and the engine. The command part is never rewritten: the operations
// the command declares leave the chain as a structured list its handler
// receives, and the rest of the chain runs over the answer. The check that
// holds an override's answer to its generic's shape lives beside it: for one
// answer (CheckOverrideAnswer) and for each event of a stream
// (overrideEventJudge).

package command

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pipePartition is a typed chain split for one command.
//
// command is the command part as typed, trimmed and never rewritten. declared
// is the operations the command declares, in chain order, each with the
// argument words the chain grammar decoded. residual is every other operation,
// in chain order, for ApplyPipes; a refusal is carried there as one
// pipeInvalid operation, which every caller's validation reports by its text.
// meta records every row-shaping operation of the whole chain, declared ones
// included, because they shaped the answer as much as a generic one.
// valueless records each keyed operation refused only for a value it lacks:
// a declared key typed with no value (`| limit name`) or with an empty one
// (`| limit name ""`), whose refusal also sits in residual: the line reader
// has the key's kind word that refusal (judgeDeclaredLimits).
// answerReplaced records that a declared operation replaced the shape of the
// command's answer before the residual chain runs: a `| get` that re-rooted
// it, or a view that ended the command's data (endsCommandData). The command's
// declared shape then no longer describes what the residual chain is handed,
// so the residual chain is not judged against it
// (validateDeclaredShapeAfterReplace).
// lateRefused holds the chain index of every operation of the command's own
// name refused for being typed after the boundary (lateOperations), nil when
// none is: the completer reads it (lateOperationJudge), so Tab never offers
// an operation this partition refuses there.
type pipePartition struct {
	command        string
	declared       []PipeOperation
	residual       []pipeOp
	valueless      []valuelessKey
	meta           pipeChainMeta
	renderDepth    int
	answerReplaced bool
	lateRefused    []int
	// view names the declared answer-replacing view the command ran (a
	// declared operation that ends its data, endsCommandData: `summary`,
	// `status`, a view marked ReplacesAnswer), lowercased, "" when the chain
	// ran none. A one-word view shorthand is rewritten into its pipe before
	// the partition, so both spellings record it. The table renderer keeps
	// the cells registered for that view (tableStyle.forView).
	view string
	// protocol and hiddenCommand name the protocol provider the line selects
	// on a command its owner opened to providers, and the hidden command a
	// line selecting it is forwarded to; both "" when it selects none
	// (readLineOperations).
	protocol      string
	hiddenCommand string
}

// renderCommand names the command whose declarations describe the answer of
// the line: the hidden command of the protocol provider the line selects, else
// the command part. A provider's answer is its hidden command's answer, so the
// hidden command's declarations (shape, column orders, table cells, column
// labels, address fields) are that answer's, with no fallback to the command
// the line typed: every renderer, the admission of the residual chain and Tab
// read them through this one path, so the three agree on a provider's line.
func (p *pipePartition) renderCommand() string {
	if p.hiddenCommand != "" {
		return p.hiddenCommand
	}
	return p.command
}

// renderStyle is the table style the line renders by: renderCommand's column
// orders, table cells and column labels, the cells kept for the view the line
// ran.
func (p *pipePartition) renderStyle() tableStyle {
	return tableStyleForCommand(p.renderCommand()).forView(p.view)
}

// valuelessKey is a keyed operation the partition refused for the value it
// lacks: the operation, whose Args are the key lowercased alone when no value
// was typed, or the key lowercased and "" when the value typed was empty, and
// how many declared operations were typed before it, which places it in typed
// order among them.
type valuelessKey struct {
	operation      PipeOperation
	declaredBefore int
}

// partitionPipeChain splits ops, the expanded and bound chain typed after
// command, between the command's declared operations and the residual chain.
//
// Known catalog arguments and count's document followers are validated over
// the whole chain BEFORE any operation is taken out of it, so a declared count
// cannot hide a follower it makes invalid.
//
// The prefix rule: an operation the command declares is taken only while every
// operation before it was taken too, and none of them was a view that replaces
// the command's answer (endsCommandData: a catalog view such as `| status`,
// `| summary` or `| count`, or an operation of the command's own name marked
// ReplacesAnswer). That view is taken, and it is the last: the command's data
// ends there. From the first residual operation or the first such view on, a
// generic-named operation (an override) stays residual and runs as the generic
// over the answer in hand, and an operation only the command declares is
// refused by name, with the operator's line fixed (lateOperationRefusal): the
// command applies it to its own data before its answer exists, so it moves
// before the operation that acts on that answer, and a second view of the
// command's own name replaces the first, since the command answers one view.
//
// A command that declares no set leaves the chain whole, less each operation
// no generic operator names, which is refused naming the command
// (unknownOperatorError). On a command that does, an operation that is
// neither generic nor declared is refused with the valid set
// (unknownFilterError).
func partitionPipeChain(command string, ops []pipeOp) pipePartition {
	trimmed := strings.TrimSpace(command)
	if len(ops) == 0 {
		return unpipedPartition(trimmed, nil)
	}
	return partitionPipeChainWith(trimmed, nil, ops, func() (pipeFilterSet, string, bool) {
		return pipeFilterRegistry.lookupPath(trimmed)
	})
}

// unpipedPartition is the partition of a command part typed with no chain:
// nothing to split, and, on a command its owner opened to providers, the
// provider the one word after the command selects (`show rib bgp`), named as
// a piped line names it (readLineOperations). words is nil to scan trimmed.
// A command part that does not begin with the path of a command open to
// providers is answered before any registry lookup (mayNameProvider), so an
// unpiped line of every other command costs what it cost before providers.
func unpipedPartition(trimmed string, words []string) pipePartition {
	part := pipePartition{command: trimmed}
	// refuse-by-default: guards partitionPipeChain -- a command part that begins with no command open to providers names no provider.
	if !mayNameProvider(trimmed) {
		return part
	}
	set, path, found := pipeFilterRegistry.lookupPath(trimmed)
	// refuse-by-default: guards partitionPipeChain -- a command that declares no set has no provider to name.
	if !found {
		return part
	}
	// refuse-by-default: guards partitionPipeChain -- a command no owner opened to providers has no provider to name.
	if !isProviderPath(path) {
		return part
	}
	if words == nil {
		words, _, _ = ScanExecution(trimmed)
	}
	line, _ := readLineOperations(set, path, words, nil)
	if line.selected {
		part.protocol = line.provider.Protocol
		part.hiddenCommand = line.provider.HiddenCommand
	}
	return part
}

func partitionPipeChainWords(command string, words []string, ops []pipeOp) pipePartition {
	trimmed := strings.TrimSpace(command)
	if len(ops) == 0 {
		return unpipedPartition(trimmed, words)
	}
	return partitionPipeChainWith(trimmed, words, ops, func() (pipeFilterSet, string, bool) {
		return pipeFilterRegistry.lookupPathWords(words)
	})
}

// partitionPipeChainWith partitions ops, typed after trimmed, whose words are
// the command part's decoded words (nil to scan trimmed where they are
// needed), against the set lookupFilters finds and the path it is declared
// on. On a command its owner opened to protocol providers the set is the one
// the line reads (readLineOperations): the command's own merged with the
// provider the line selects, which the partition names (protocol,
// hiddenCommand). A line naming two protocols, or holding an operation or a
// key only another provider declares, is refused as a whole.
func partitionPipeChainWith(trimmed string, words []string, ops []pipeOp, lookupFilters func() (pipeFilterSet, string, bool)) pipePartition {
	part := pipePartition{
		command:     trimmed,
		meta:        collectPipeMeta(ops),
		renderDepth: renderDepthInOps(ops),
	}
	if msg := validateKnownPipeArguments(ops); msg != "" {
		part.residual = []pipeOp{{kind: pipeInvalid, arg: msg}}
		return part
	}
	if msg := validateMutualExclusions(ops); msg != "" {
		part.residual = []pipeOp{{kind: pipeInvalid, arg: msg}}
		return part
	}
	if msg := validateCountDocumentFollowers(ops); msg != "" {
		part.residual = []pipeOp{{kind: pipeInvalid, arg: msg}}
		return part
	}

	set, path, ok := lookupFilters()
	if !ok {
		part.residual = refuseUnknownOperations(part.command, ops)
		return part
	}
	if len(set.filters) == 0 {
		part.residual = refuseUnknownOperations(part.command, ops)
		return part
	}
	if words == nil && isProviderPath(path) {
		// A command part the grammar refuses leaves words nil: the line then
		// names no protocol by its words, and its route refuses the fault.
		words, _, _ = ScanExecution(trimmed)
	}
	line, refusal := readLineOperations(set, path, words, ops)
	if refusal != "" {
		part.residual = []pipeOp{{kind: pipeInvalid, arg: refusal}}
		return part
	}
	set = line.set
	if line.selected {
		part.protocol = line.provider.Protocol
		part.hiddenCommand = line.provider.HiddenCommand
	}

	late := lateOperations{boundary: -1}
	for i, op := range ops {
		filter, args, declared := declaredOperation(set, op)
		if !declared {
			if op.kind == pipeUnknown {
				op = pipeOp{kind: pipeInvalid, arg: unknownFilterError(part.command, op, set)}
			}
			late.passed(i, residualEndsData(op))
			part.residual = append(part.residual, op)
			continue
		}
		if late.boundary >= 0 {
			if _, generic := lookupPipeOperatorByName(filter.Name); generic {
				// An override typed after the boundary is the generic, over
				// the answer in hand: the order the operator typed.
				late.passed(i, endsCommandData(filter))
				part.residual = append(part.residual, op)
				continue
			}
			late.own(i, filter.ReplacesAnswer)
			continue
		}
		if msg := validateDeclaredArgument(filter, args); msg != "" {
			part.residual = append(part.residual, pipeOp{kind: pipeInvalid, arg: msg})
			if operation, lacks := valuelessKeyedOperation(filter, args); lacks {
				part.valueless = append(part.valueless, valuelessKey{
					operation:      operation,
					declaredBefore: len(part.declared),
				})
			}
			continue
		}
		if len(filter.Keys) > 0 {
			// Copy and normalize the key token so line.chain keeps the exact
			// words typed for accounting and authorization.
			args = []string{strings.ToLower(args[0]), args[1]}
		}
		view := endsCommandData(filter)
		if view {
			part.answerReplaced = true
			part.view = strings.ToLower(filter.Name)
		}
		if filter.Name == pipeNameGet {
			part.answerReplaced = true
		}
		part.declared = append(part.declared, PipeOperation{Name: filter.Name, Args: args})
		if view {
			// The view is the command's last operation: what follows acts on
			// the answer it replaced the command's data with.
			late.passed(i, true)
		}
	}
	if line.selected {
		// Both binders run before the partition, on the command part, so the
		// residual address operators carry the typed command's fields; the
		// answer they act on is the provider's (renderCommand).
		part.residual = applyBoundAddressFields(part.residual, AddressFieldsForCommand(part.hiddenCommand))
	}
	if late.refused() {
		part.lateRefused = slices.Concat(late.narrowing, late.laterViews)
		head := part.command
		if line.selected {
			// The fixed line selects the provider as the operator's own
			// shorthand would (providerLine); its protocol stages are not
			// written again (lateOperationRefusal).
			head = providerLine(path, line.provider.Protocol)
		}
		part.residual = []pipeOp{{kind: pipeInvalid, arg: lateOperationRefusal(part.command, head, ops, &late)}}
	}
	return part
}

// lateOperationJudge answers the function that reports whether the partition
// refuses an operation named name, typed as the next stage after typed on
// command, because the command no longer takes its own operations there: past
// its first residual operation or its first view (lateOperationRefusal).
// typed is the chain text before the stage being typed, without the pipe that
// opens the chain, every stage in it whole.
//
// The answer is the partition's own, never a second reading of its rule: the
// named operation is appended to the typed stages, aliases expanded as a run
// expands them, and the line partitioned. A catalog operation is never refused
// this way, since after the boundary it runs as the generic. A typed chain the
// partition refuses earlier for another reason (a catalog argument it refuses)
// reaches no boundary, so no name is refused as late: that line is refused
// whatever follows it.
//
// An error is the chain grammar's refusal of typed (an undefined quoted
// escape).
func lateOperationJudge(command, typed string) (func(name string) bool, error) {
	scanned, err := scanChain(typed)
	if err != nil {
		return nil, err
	}
	_, prior := expandPipeChain(command, chainPipeOps(scanned.operations))
	return func(name string) bool {
		_, next := expandPipeChain(command, chainPipeOps([][]string{{name}}))
		part := partitionPipeChain(command, slices.Concat(prior, next))
		for _, i := range part.lateRefused {
			if i >= len(prior) {
				return true
			}
		}
		return false
	}, nil
}

// endsCommandData reports whether the declared filter is a view that replaces
// the command's answer: an override of a catalog view (endsAnswer), or an
// operation of the command's own name marked ReplacesAnswer.
func endsCommandData(filter PipeFilter) bool {
	if filter.ReplacesAnswer {
		return true
	}
	generic, isGeneric := lookupPipeOperatorByName(filter.Name)
	if !isGeneric {
		return false
	}
	return endsAnswer(generic)
}

// TwoViewsFault answers the refusal of a command handler handed two views
// that each replace its answer, first and second (`status` and `summary`, or
// two views of the command's own name marked ReplacesAnswer). The partition
// hands a command one such view at most (partitionPipeChain, the prefix
// rule), so two are a fault between the dispatcher and the handler of
// commandName. It is answered as that fault, never by answering one view and
// dropping the other. Every handler that answers a view uses it, so the fault
// reads the same on each command.
func TwoViewsFault(commandName, first, second string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("internal fault: ").Str(commandName).Str(" was handed two views, | ").Str(first).
		Str(" and | ").Str(second)
	return viewFault(commandName, problem.String())
}

// AfterViewFault answers the refusal of a command handler handed the
// operation after typed after view, a view that replaces its answer. The
// partition hands a command nothing after such a view (partitionPipeChain,
// the prefix rule), so after reaching the handler of commandName is a fault
// between the two, answered as that fault rather than applied or dropped.
// A handler that reads its operations in order uses it, and TwoViewsFault
// when after is a view too.
func AfterViewFault(commandName, view, after string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("internal fault: ").Str(commandName).Str(" was handed | ").Str(after).
		Str(" after the view | ").Str(view)
	return viewFault(commandName, problem.String())
}

// viewFault answers problem, a fault of commandName's handler handed more
// than the partition hands after a view, with its why and fix.
func viewFault(commandName, problem string) *opererr.Error {
	var why textbuf.Buffer
	why.Str("The dispatcher hands a command no operation typed after a view that replaces its answer, so the dispatcher and ").
		Str(commandName).Str(" disagree.")
	return opererr.New(problem, why.String(), "ze show doctor")
}

// residualEndsData reports whether op, an operation the command does not
// declare, is a catalog view that replaces the answer it is applied to.
func residualEndsData(op pipeOp) bool {
	entry, known := lookupPipeOperatorByKind(op.kind)
	if !known {
		return false
	}
	return endsAnswer(entry)
}

// endsAnswer reports whether the catalog operator generic answers something
// other than the rows it is given, so nothing that narrows those rows can follow
// it: the shape its override is held to is one count or one document
// (`count`, `status`, `summary`). The catalog entry decides, so an operator the
// catalog adds is judged by the shape its entry states.
func endsAnswer(generic PipeOperator) bool {
	switch generic.override {
	case overrideCount, overrideDocument:
		return true
	case overrideNone, overrideRowsAtMost, overrideRows, overrideStructured:
		return false
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}

// lateOperations records, while the partition walks a chain, what the command
// is not handed: boundary is the first operation it is not handed whole (the
// first residual operation) or the last it is handed (the first view that
// ends its data), -1 until one is met. views holds every operation from the
// boundary on that replaces the answer, in typed order; narrowing every
// operation of the command's own name typed after the boundary that works on
// the command's data; laterViews every operation of the command's own name
// marked ReplacesAnswer typed after a view.
//
// NOT safe for concurrent use: one partition owns it.
type lateOperations struct {
	boundary   int
	views      []int
	narrowing  []int
	laterViews []int
}

// passed records operation i, which the command is not handed after it
// (residual) or is handed as its last (a view): view says it replaces the
// answer.
func (l *lateOperations) passed(i int, view bool) {
	if l.boundary < 0 {
		l.boundary = i
	}
	if view {
		l.views = append(l.views, i)
	}
}

// own records operation i, of the command's own name and typed after the
// boundary. A view typed after another view is a second answer; any other
// operation, a view after no view included, moves before the boundary, and a
// view moved that way still counts as a view for the operations after it.
func (l *lateOperations) own(i int, view bool) {
	if !view {
		l.narrowing = append(l.narrowing, i)
		return
	}
	if len(l.views) > 0 {
		l.laterViews = append(l.laterViews, i)
		return
	}
	l.narrowing = append(l.narrowing, i)
	l.views = append(l.views, i)
}

// refused reports whether the partition refuses the line.
func (l *lateOperations) refused() bool {
	if len(l.laterViews) > 0 {
		return true
	}
	return len(l.narrowing) > 0
}

// kept answers the view the fixed line keeps when the line holds two views of
// the command's own name, the last one typed, or -1 when it holds no second
// view.
func (l *lateOperations) kept() int {
	if len(l.laterViews) == 0 {
		return -1
	}
	return l.laterViews[len(l.laterViews)-1]
}

// dropped reports whether the fixed line leaves operation i out: a view typed
// before the view it keeps.
func (l *lateOperations) dropped(i int) bool {
	kept := l.kept()
	if i >= kept {
		return false
	}
	if slices.Contains(l.views, i) {
		return true
	}
	return slices.Contains(l.laterViews, i)
}

// moved reports whether the fixed line writes operation i at the boundary
// rather than where it was typed.
func (l *lateOperations) moved(i int) bool {
	if i == l.kept() {
		return true
	}
	return slices.Contains(l.narrowing, i)
}

// renderDepthInOps reads the nesting depth requested by `depth <n>` or
// `recursive` from the full chain before declared overrides are partitioned out.
func renderDepthInOps(ops []pipeOp) int {
	depth := 0
	for _, op := range ops {
		if op.kind == pipeRecursive {
			return RenderDepthRecursive
		}
		if op.kind == pipeDepth {
			if n, err := strconv.Atoi(strings.TrimSpace(op.arg)); err == nil && n > 0 {
				depth = n
			}
		}
	}
	return depth
}

// declaredOperation answers the command's declaration op names and the
// argument words op carries, or false when the command declares no operation of
// that name. A generic operator is declared only through its catalog name, so
// an op built in code with no words still finds its override.
func declaredOperation(set pipeFilterSet, op pipeOp) (PipeFilter, []string, bool) {
	if op.kind == pipeUnknown {
		return lookupFilter(set, op.words)
	}
	entry, generic := lookupPipeOperatorByKind(op.kind)
	if !generic {
		return PipeFilter{}, nil, false
	}
	filter, owned := set.byName[entry.Name]
	if !owned {
		return PipeFilter{}, nil, false
	}
	if len(op.words) > 0 {
		return filter, argumentWords(op.words), true
	}
	if op.arg == "" {
		return filter, nil, true
	}
	return filter, []string{op.arg}, true
}

// argumentWords answers the words after an operation's name, or nil when the
// operation carries none. Nil is the one spelling of "no argument" every branch
// of the partition answers: a handler compares one value, and nil survives a
// JSON round trip unchanged whether the field is written as null or omitted,
// where an omitted empty slice would come back nil and differ from what the
// sender held.
func argumentWords(words []string) []string {
	if len(words) < 2 {
		return nil
	}
	return words[1:]
}

// lookupFilter finds the command's filter that words names, its name first, and
// answers the argument words after the name as the chain grammar decoded them.
func lookupFilter(set pipeFilterSet, words []string) (PipeFilter, []string, bool) {
	if len(words) == 0 {
		return PipeFilter{}, nil, false
	}
	filter, ok := set.byName[strings.ToLower(words[0])]
	if !ok {
		return PipeFilter{}, nil, false
	}
	return filter, argumentWords(words), true
}

// validateDeclaredArgument judges the argument words the chain grammar decoded
// for a declared operation against its argument kind, the closed vocabulary a
// builtin's PipeFilter and a plugin's declaration share. When filter declares
// Keys, values MUST carry exact `<key> <value>` arity, a registered key, a
// non-empty value, and a value within maxArgLength bytes (without re-splitting
// already-decoded quoted words). An override's words were already judged
// against the catalog by validateKnownPipeArguments, and its recorded kind is
// the catalog's, so the two judgments agree.
func validateDeclaredArgument(filter PipeFilter, values []string) string {
	if len(filter.Keys) > 0 {
		return validateKeyedDeclaredArgument(filter, values)
	}
	var tb textbuf.Buffer
	tb.Str("pipe filter ").Str(filter.Name)
	switch filter.Argument {
	case ArgNone:
		if len(values) == 0 {
			return ""
		}
		return tb.Str(" does not accept an argument").String()
	case ArgOptional:
		if len(values) <= 1 {
			return ""
		}
		return tb.Str(" accepts at most one argument").String()
	case ArgText, ArgFields:
		if len(values) > 0 {
			return ""
		}
		return tb.Str(" requires an argument").String()
	case ArgCount:
		if len(values) != 1 {
			return tb.Str(" accepts one numeric argument").String()
		}
		n, err := strconv.Atoi(values[0])
		if err != nil {
			return tb.Str(" requires a positive number").String()
		}
		if n <= 0 {
			return tb.Str(" requires a positive number").String()
		}
		return ""
	case ArgPath:
		if len(values) == 1 && values[0] != "" {
			return ""
		}
		return tb.Str(" requires one path").String()
	default:
		panic("BUG: pipe filter " + filter.Name + " was recorded with an argument kind outside the vocabulary")
	}
}

// validateKeyedDeclaredArgument judges the already-decoded argument words of a
// keyed pipe operation (`| <op> <key> <value>`). It reads values directly
// without re-splitting so quoted values carrying spaces or pipes survive as
// one word, and never echoes the value in refusals so secrets stay out of
// diagnostics.
func validateKeyedDeclaredArgument(filter PipeFilter, values []string) string {
	const valuePlaceholder = " <value>"

	var tb textbuf.Buffer
	validKeys := textbuf.Join(filter.Keys, ", ")
	firstKey := filter.Keys[0]
	tb.Str("pipe filter ").Str(filter.Name)

	if len(values) == 0 {
		return tb.Str(" requires <key> <value> (valid keys: ").Str(validKeys).
			Str("); use: | ").Str(filter.Name).Byte(' ').Str(firstKey).Str(valuePlaceholder).String()
	}

	key := strings.ToLower(values[0])
	if !slices.Contains(filter.Keys, key) {
		return tb.Str(" does not accept key ").Quoted(echoValue(values[0])).
			Str(" (valid keys: ").Str(validKeys).
			Str("); use: | ").Str(filter.Name).Byte(' ').Str(firstKey).Str(valuePlaceholder).String()
	}

	switch {
	case len(values) == 1:
		// This refusal is the guard on every route; the line reader answers
		// the key's kind's refusal before it (valuelessKeyedOperation).
		return tb.Str(" requires a value after key ").Str(key).
			Str("; use: | ").Str(filter.Name).Byte(' ').Str(key).Str(valuePlaceholder).String()
	case len(values) > 2:
		return tb.Str(" accepts <key> <value> and got extra unquoted words; quote a value containing spaces: | ").
			Str(filter.Name).Byte(' ').Str(key).Str(` "value with spaces"`).String()
	}

	val := values[1]
	// This refusal is the guard on every route; the line reader answers the
	// key's kind's refusal before it where the key is typed (valuelessKeyedOperation).
	if val == "" {
		return tb.Str(" requires a non-empty value after key ").Str(key).
			Str("; use: | ").Str(filter.Name).Byte(' ').Str(key).Str(valuePlaceholder).String()
	}
	if len(val) > maxArgLength {
		return tb.Str(" value for key ").Str(key).Str(" is too long (").
			Int(int64(len(val))).Str(" bytes, max ").Int(maxArgLength).
			Str(" bytes); shorten it to ").Int(maxArgLength).Str(" bytes or fewer").String()
	}
	return ""
}

// valuelessKeyedOperation answers the operation validateKeyedDeclaredArgument
// refused values for, when it refused them only for the value they lack: a
// keyed filter and a key the filter declares, typed alone (`<key>`, the
// operation's Args the key alone) or with an empty value (`<key> ""`, the
// key and ""), the key lowercased. lacks is false for any other refusal.
func valuelessKeyedOperation(filter PipeFilter, values []string) (operation PipeOperation, lacks bool) {
	if len(filter.Keys) == 0 {
		return PipeOperation{}, false
	}
	if len(values) == 0 {
		return PipeOperation{}, false
	}
	key := strings.ToLower(values[0])
	if !slices.Contains(filter.Keys, key) {
		return PipeOperation{}, false
	}
	switch len(values) {
	case 1:
		return PipeOperation{Name: filter.Name, Args: []string{key}}, true
	case 2:
		if values[1] != "" {
			return PipeOperation{}, false
		}
		return PipeOperation{Name: filter.Name, Args: []string{key, ""}}, true
	}
	return PipeOperation{}, false
}

// pipeLanguageHelp is the fix of a refusal on a chain no command owns: the
// page of `ze pipe`, which lists every operator of the pipe language
// (PipeOperatorCatalog).
const pipeLanguageHelp = "ze pipe help"

// refuseUnknownOperations answers ops, the chain of command, which declares no
// pipe operation of its own, with each operation no generic operator names
// (kind pipeUnknown) replaced by its refusal naming command
// (unknownOperatorError). ops itself is never written: a chain holding such
// an operation is answered as a copy.
//
// A chain typed with no command part is the pipe language alone, so it is
// answered unchanged and validatePipeLanguage refuses its unknown operation
// as the standalone chain's (pipeLanguageUnknownOperation): no command is
// there to name, and no help page of one to give as the fix.
func refuseUnknownOperations(command string, ops []pipeOp) []pipeOp {
	if command == "" {
		return ops
	}
	if !slices.ContainsFunc(ops, func(op pipeOp) bool { return op.kind == pipeUnknown }) {
		return ops
	}
	refused := slices.Clone(ops)
	for i, op := range refused {
		if op.kind == pipeUnknown {
			refused[i] = pipeOp{kind: pipeInvalid, arg: unknownOperatorError(command, op)}
		}
	}
	return refused
}

// unknownFilterError refuses op, an operation no generic operator names, on
// command, which declares a set of pipe operations without it. The problem
// names the operation and lists the set (valid), the words the refusal has
// always had; the why and the fix are undeclaredOperationRefusal's.
func unknownFilterError(command string, op pipeOp, set pipeFilterSet) string {
	var problem textbuf.Buffer
	problem.Str("unknown pipe filter for ").Str(redact.Command(command)).Str(": ").Str(redact.Command(chainOpName(op)))
	if valid := set.filterNames(); valid != "" {
		problem.Str(" (valid: ").Str(valid).Byte(')')
	}
	return undeclaredOperationRefusal(problem.String(), command, op)
}

// unknownOperatorError refuses op, an operation no generic operator names, on
// command, which declares no pipe operation of its own. The problem names the
// operation as typed, its argument words included, the words the refusal has
// always had; the why and the fix are undeclaredOperationRefusal's.
func unknownOperatorError(command string, op pipeOp) string {
	var problem textbuf.Buffer
	problem.Str("unknown pipe operator: ").Str(redact.Command(op.arg))
	return undeclaredOperationRefusal(problem.String(), command, op)
}

// undeclaredOperationRefusal renders problem, the refusal of op on command,
// as an operator error: the why says that neither the command nor the generic
// catalog has an operation of that name, and the fix is the command's help,
// which lists every pipe operation the command takes, generic and declared
// (PipeOperationsForCommand). The fix names no operation, so it never names a
// near miss of what was typed, a former spelling included.
func undeclaredOperationRefusal(problem, command string, op pipeOp) string {
	owner := pipeRefusalCommand(command)
	var why, fix textbuf.Buffer
	why.Str(owner).Str(" declares no pipe operation named ").Str(redact.Command(chainOpName(op))).
		Str(", and no generic pipe operation has that name")
	fix.Str(`show command help "`).Str(owner).Byte('"')
	return opererr.New(problem, why.String(), fix.String()).Error()
}

// pipeRefusalCommand answers the command a pipe refusal names in its why and
// its fix. `show command help` looks a command up by its exact path, so it is
// the longest command path this process recorded that leads the command
// part's words (RegisterCommandPath, which the daemon's dispatcher calls for
// every command it registers): a selector typed inside the line, such as the
// peer of `show bgp peer edge1`, is not part of it.
//
// A command part whose words lead no recorded path, as in a process that
// records none, is named as typed. It is the operator's own line, so it is
// masked as every echo of a line is (redact.Command).
func pipeRefusalCommand(command string) string {
	words, _, err := ScanExecution(command)
	if err != nil {
		// The command part is read with its line, so a part the grammar
		// refuses holds no path to resolve and is named as typed.
		return redact.Command(command)
	}
	var keyBytes [commandKeyBytesInline]byte
	var ends [commandPathWordsMax]int
	key, count := commandPathKey(keyBytes[:0], &ends, words)
	recorded := recordedPathWords(key, ends[:count])
	if recorded == 0 {
		return redact.Command(command)
	}
	return string(key[:ends[recorded-1]])
}

// pipeLanguageUnknownOperation refuses op, an operation no operator of the
// pipe language names, on a chain no command owns: the standalone `ze pipe`
// chain, or one typed with no command part. A command's chain never reaches
// it with such an operation, because its partition refuses the operation
// naming the command (unknownFilterError, unknownOperatorError).
func pipeLanguageUnknownOperation(op pipeOp) string {
	var problem, why textbuf.Buffer
	problem.Str("unknown pipe operator: ").Str(redact.Command(op.arg))
	why.Str("the pipe language has no operation named ").Str(redact.Command(chainOpName(op)))
	return opererr.New(problem.String(), why.String(), pipeLanguageHelp).Error()
}

// lateOperationRefusal refuses the operations of the command's own name that
// late holds, as an operator error whose fix is the operator's line fixed: the
// operations before the boundary, then every narrowing operation in the order
// typed, then the view kept when the line holds two views of the command's own
// name, then the rest of the chain, less each view the kept one replaces.
// Nothing else the operator typed is dropped.
//
// The refusal names the second view when there is one, since the command
// answers one view; otherwise the first narrowing operation and the operation
// at the boundary it must come before.
//
// head starts the fixed line: command, or on a line that selects a protocol
// provider the line selecting it (providerLine), whose `| limit protocol`
// stages are then not written again.
func lateOperationRefusal(command, head string, ops []pipeOp, late *lateOperations) string {
	var line textbuf.Buffer
	line.Str(head)
	skipProtocol := head != command
	for _, op := range ops[:late.boundary] {
		if skipProtocol && isProtocolStage(op.words) {
			continue
		}
		writeChainOp(&line, op)
	}
	for _, i := range late.narrowing {
		if skipProtocol && isProtocolStage(ops[i].words) {
			continue
		}
		if !late.dropped(i) {
			writeChainOp(&line, ops[i])
		}
	}
	kept := late.kept()
	if kept >= 0 {
		writeChainOp(&line, ops[kept])
	}
	for i := late.boundary; i < len(ops); i++ {
		if late.moved(i) {
			continue
		}
		if late.dropped(i) {
			continue
		}
		if skipProtocol && isProtocolStage(ops[i].words) {
			continue
		}
		writeChainOp(&line, ops[i])
	}
	// The refusal repeats the operator's line, so a secret on it is masked as
	// every echo of a line is (redact.Command).
	owner := redact.Command(command)
	fix := redact.Command(line.String())
	var problem, why textbuf.Buffer
	if kept >= 0 {
		name := chainOpName(ops[kept])
		first := chainOpName(ops[late.views[0]])
		problem.Str("pipe operation ").Str(name).Str(" of ").Str(owner).Str(" is typed after ").Str(first).
			Str(", and both replace the command's answer")
		why.Str(name).Str(" answers in place of ").Str(owner).Str(", as ").Str(first).
			Str(" does, and the command answers one of them")
		return opererr.New(problem.String(), why.String(), fix).Error()
	}
	name := chainOpName(ops[late.narrowing[0]])
	after := chainOpName(ops[late.boundary])
	problem.Str("pipe operation ").Str(name).Str(" of ").Str(owner).Str(" is typed after ").Str(after)
	why.Str(owner).Str(" applies ").Str(name).Str(" to its own data before it answers, and ").Str(after).
		Str(" acts on that answer, so ").Str(name).Str(" must come before ").Str(after)
	if slices.Contains(late.views, late.boundary) {
		// The view replaced the command's data, and its answer is filtered
		// post-processing, by a generic (the row on `| limit` as
		// pre-processing).
		why.Str("; to filter the answer of ").Str(after).Str(", use | ").Str(pipeNameWhere)
	}
	return opererr.New(problem.String(), why.String(), fix).Error()
}

// writeChainOp appends one operation to a line as the operator types it: a
// pipe, the name, then each argument word, quoted where a byte would change
// its boundary.
func writeChainOp(tb *textbuf.Buffer, op pipeOp) {
	tb.Str(" | ")
	if len(op.words) > 0 {
		for i, word := range op.words {
			if i > 0 {
				tb.Byte(' ')
			}
			WriteInvocationValue(tb, word)
		}
		return
	}
	tb.Str(chainOpName(op))
	if op.arg != "" {
		tb.Byte(' ').Str(op.arg)
	}
}

// chainOpName answers the name an operation was typed with.
func chainOpName(op pipeOp) string {
	if len(op.words) > 0 {
		return op.words[0]
	}
	entry, known := lookupPipeOperatorByKind(op.kind)
	if !known {
		return op.arg
	}
	return entry.Name
}

// AnswerOutcome is how a handler's answer ended, which decides whether an
// override's answer is held to its generic's shape. Its zero value is no
// outcome, and CheckOverrideAnswer refuses to guess one.
type AnswerOutcome uint8

const (
	answerOutcomeUnspecified AnswerOutcome = iota
	// AnswerDone is a complete answer the handler returned whole.
	AnswerDone
	// AnswerFailed is an error answer: it belongs to the error, not to the
	// override, so its shape is not checked.
	AnswerFailed
	// AnswerStreamed is a complete answer delivered as a generator of rows,
	// which the engine does not hold whole. It is the command's rows by
	// construction: it keeps the shape of every override that answers rows,
	// with no count of them, and never the shape of `count`. The events of a
	// monitor are another thing, judged one by one (overrideEventJudge).
	AnswerStreamed
)

// CheckOverrideAnswer holds the answer of a command's override to the shape of
// the generic it overrides (docs/architecture/api/commands.md, "Per-command
// declarations: what a command says about itself"). Every route that hands a
// handler its declared list judges the answer: Dispatch and ServeLocal call
// this function on the one answer, and the stream route judges each event
// inside StreamLine.Run (overrideEventJudge), so the check is a step beside
// the partition and not of one route.
//
// path is the command path, operations the declared list the handler was
// handed, and document the answer's JSON. Only the LAST declared operation is
// judged, and only when it is an override: an error answer, an override
// followed by another declared operation and a list ending in an own-named
// operation are not checked, because the answer then belongs to something
// else.
//
// The answer of a `count` override is one object holding an integer `count`;
// that of `first N` and `last N` the command's rows, at most N of them; that of
// every other data operator (`match`, `display`, `fill`, `resolve`, `origin`)
// the command's rows, the envelope its generic keeps. The catalog entry's
// override shape decides which, so an operator the catalog adds is held to the
// shape its entry states.
//
// On AnswerStreamed document is not read, because the rows were not collected:
// the answer is rows, which a `count` override never answers and every other
// override does, and `first N` and `last N` are not counted.
func CheckOverrideAnswer(path string, operations []PipeOperation, outcome AnswerOutcome, document string) error {
	switch outcome {
	case AnswerDone, AnswerStreamed:
	case AnswerFailed:
		return nil
	case answerOutcomeUnspecified:
		panic("BUG: CheckOverrideAnswer called with no answer outcome")
	default:
		panic("BUG: CheckOverrideAnswer called with an unknown answer outcome")
	}
	generic, args, held := lastOverride(operations)
	if !held {
		return nil
	}
	if outcome == AnswerStreamed {
		return checkOverrideRowGenerator(path, generic)
	}
	var data any
	if err := json.Unmarshal([]byte(document), &data); err != nil {
		return overrideShapeRefusal(path, generic, "an answer that is not one JSON document")
	}
	switch generic.override {
	case overrideCount:
		isObject, holdsCount := countObject(data)
		if !isObject {
			return overrideShapeRefusal(path, generic, "an answer that is not one object")
		}
		if !holdsCount {
			return overrideShapeRefusal(path, generic, "an object with no integer count")
		}
		return nil
	case overrideRowsAtMost:
		rows, _, hasRows := rowsIn(data)
		if !hasRows {
			return overrideShapeRefusal(path, generic, "an answer with no rows")
		}
		limit, err := strconv.Atoi(firstArg(args))
		if err != nil {
			return overrideShapeRefusal(path, generic, "an answer to a count it cannot read")
		}
		if len(rows) > limit {
			return overrideShapeRefusal(path, generic, "more rows than it was asked for")
		}
		return nil
	case overrideRows:
		if _, _, hasRows := rowsIn(data); !hasRows {
			return overrideShapeRefusal(path, generic, "an answer with no rows")
		}
		return nil
	case overrideDocument:
		if _, isObject := data.(map[string]any); !isObject {
			return overrideShapeRefusal(path, generic, "an answer that is not one object")
		}
		return nil
	case overrideStructured:
		return nil
	case overrideNone:
		panic("BUG: command " + path + " recorded an override of " + generic.Name + ", which the catalog does not let a command override")
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}

// lastOverride answers the generic the last operation of operations overrides,
// and that operation's argument words. held is false when the list is empty or
// ends in an operation of the command's own name: no override owns the answer
// then, and nothing is judged.
func lastOverride(operations []PipeOperation) (generic PipeOperator, args []string, held bool) {
	if len(operations) == 0 {
		return PipeOperator{}, nil, false
	}
	last := operations[len(operations)-1]
	generic, held = lookupPipeOperatorByName(last.Name)
	if !held {
		return PipeOperator{}, nil, false
	}
	return generic, last.Args, true
}

// countObject answers whether data is one object, and whether that object
// holds an integer `count`, the shape applyCount answers.
func countObject(data any) (isObject, holdsCount bool) {
	object, isObject := data.(map[string]any)
	if !isObject {
		return false, false
	}
	count, isNumber := object[pipeNameCount].(float64)
	if !isNumber {
		return true, false
	}
	return true, count == float64(int64(count))
}

// checkOverrideRowGenerator judges an answer delivered as a generator of rows
// (AnswerStreamed) without reading a row: what was answered is rows.
func checkOverrideRowGenerator(path string, generic PipeOperator) error {
	switch generic.override {
	case overrideCount:
		return overrideShapeRefusal(path, generic, "its rows, one by one, where one count was asked for")
	case overrideDocument:
		return overrideShapeRefusal(path, generic, "its rows, one by one, where one document was asked for")
	case overrideRowsAtMost, overrideRows, overrideStructured:
		return nil
	case overrideNone:
		panic("BUG: command " + path + " recorded an override of " + generic.Name + ", which the catalog does not let a command override")
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}

// acceptStreamEvent is the judge of a stream no override answers: every event
// passes.
func acceptStreamEvent(string) error { return nil }

// overrideEventJudge answers the function that holds each event of a monitor's
// stream to the shape of the generic the command overrides. It is
// CheckOverrideAnswer for the stream route, where no answer ever ends: the
// same last declared operation is judged, on every event the handler writes.
//
// A stream's rows are its events (applyEventMatch), so an event is one row of
// the command's rows. The event of a `count` override is one object holding an
// integer `count`; that of every other override one JSON document, which is
// the row. The events of `first N` and `last N` are not counted, because the
// engine holds no stream whole. A blank line is no event and is not judged.
//
// path is the command as typed, named in the refusal by the path its
// operations are declared at. held is false when no override owns the stream:
// the judge then passes every event, and a caller need not run it.
func overrideEventJudge(path string, operations []PipeOperation) (judge func(event string) error, held bool) {
	generic, _, held := lastOverride(operations)
	if !held {
		return acceptStreamEvent, false
	}
	if _, declaredAt, found := pipeFilterRegistry.lookupPath(path); found {
		path = declaredAt
	}
	switch generic.override {
	case overrideCount:
		return func(event string) error { return checkCountEvent(path, generic, event) }, true
	case overrideDocument:
		return func(event string) error { return checkDocumentEvent(path, generic, event) }, true
	case overrideRowsAtMost, overrideRows, overrideStructured:
		return func(event string) error { return checkRowEvent(path, generic, event) }, true
	case overrideNone:
		panic("BUG: command " + path + " recorded an override of " + generic.Name + ", which the catalog does not let a command override")
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}

// checkCountEvent holds one event of a `count` override's stream to one object
// holding an integer `count`.
func checkCountEvent(path string, generic PipeOperator, event string) error {
	if strings.TrimSpace(event) == "" {
		return nil
	}
	var data any
	if err := json.Unmarshal([]byte(event), &data); err != nil {
		return overrideEventRefusal(path, generic, "an event that is not one JSON document")
	}
	isObject, holdsCount := countObject(data)
	if !isObject {
		return overrideEventRefusal(path, generic, "an event that is not one object")
	}
	if !holdsCount {
		return overrideEventRefusal(path, generic, "an event with no integer count")
	}
	return nil
}

// checkDocumentEvent holds one event of a document override's stream to one
// JSON object.
func checkDocumentEvent(path string, generic PipeOperator, event string) error {
	if strings.TrimSpace(event) == "" {
		return nil
	}
	var data any
	if err := json.Unmarshal([]byte(event), &data); err != nil {
		return overrideEventRefusal(path, generic, "an event that is not one JSON document")
	}
	if _, isObject := data.(map[string]any); !isObject {
		return overrideEventRefusal(path, generic, "an event that is not one object")
	}
	return nil
}

// checkRowEvent holds one event of a rows override's stream to one row: one
// JSON document, whatever its fields, which are the override's meaning.
func checkRowEvent(path string, generic PipeOperator, event string) error {
	if strings.TrimSpace(event) == "" {
		return nil
	}
	if !json.Valid([]byte(event)) {
		return overrideEventRefusal(path, generic, "an event that is not one JSON document")
	}
	return nil
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// overrideShapeRefusal names the command whose override of generic answered
// what the generic never answers.
func overrideShapeRefusal(path string, generic PipeOperator, answered string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("The override of ").Str(generic.Name).Str(" by ").Str(path).Str(" answered ").Str(answered)
	why.Str("A command that overrides ").Str(generic.Name).Str(" keeps its answer shape: ").Str(overrideShapeText(generic))
	fix.Str(`show command help "`).Str(path).Byte('"')
	return opererr.New(problem.String(), why.String(), fix.String())
}

// overrideShapeText says in words what an override of generic answers.
func overrideShapeText(generic PipeOperator) string {
	switch generic.override {
	case overrideCount:
		return `one object holding an integer count, {"count": N}`
	case overrideRowsAtMost:
		return "the command's rows, at most the N asked for"
	case overrideRows:
		return "the command's rows"
	case overrideDocument:
		return "one JSON object document"
	case overrideStructured:
		return "a structured JSON value"
	case overrideNone:
		return "none, because it cannot be overridden"
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}

// overrideEventRefusal names the command whose override of generic wrote, on
// its stream, an event the generic never answers.
func overrideEventRefusal(path string, generic PipeOperator, answered string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("The override of ").Str(generic.Name).Str(" by ").Str(path).Str(" answered ").Str(answered)
	why.Str("A command that overrides ").Str(generic.Name).Str(" keeps its answer shape on a stream: ").Str(overrideEventShapeText(generic))
	fix.Str(`show command help "`).Str(path).Byte('"')
	return opererr.New(problem.String(), why.String(), fix.String())
}

// overrideEventShapeText says in words what each event of a stream answered by
// an override of generic is.
func overrideEventShapeText(generic PipeOperator) string {
	switch generic.override {
	case overrideCount:
		return `each event is one object holding an integer count, {"count": N}`
	case overrideRowsAtMost, overrideRows:
		return "each event is one row, a JSON document"
	case overrideDocument:
		return "each event is one JSON object document"
	case overrideStructured:
		return "each event is a structured JSON value"
	case overrideNone:
		return "none, because it cannot be overridden"
	default:
		panic("BUG: unknown override shape of " + generic.Name)
	}
}
