// Design: docs/architecture/api/commands.md — command completion
// Overview: node.go — command tree types

package command

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Suggestion represents a single completion suggestion from the command completer.
// The editor maps these to its own Completion type for display.
type Suggestion struct {
	Text        string
	Description string
	InsertText  string
	Type        string // one of the suggestion kinds below
	Group       string // functional group for pipe completions (view, filter, shape, format)
}

// The kinds a Suggestion carries in its Type field. They are exported because
// a caller in another package builds Suggestions too, and the editor renders
// each kind differently: a suggestion that names the wrong kind is shown wrong.
const (
	SuggestionCommand  = "command"
	SuggestionPipe     = "pipe"
	SuggestionValue    = "value"
	SuggestionSelector = "selector"
	// SuggestionError is an explicit unavailable result for legacy callers that
	// cannot return an error separately. It MUST NOT be inserted as a command.
	SuggestionError = "error"
)

// TreeCompleter provides completions for operational commands from a Node tree.
// Used by both the CLI and the editor's command mode.
type TreeCompleter struct {
	root           *Node
	activeBackends map[string]string // component root name -> active backend name
}

// NewTreeCompleter creates a completer from a command tree root.
func NewTreeCompleter(root *Node) *TreeCompleter {
	if root == nil {
		return &TreeCompleter{root: &Node{}}
	}
	return &TreeCompleter{root: root}
}

// SetActiveBackends sets the per-component active backend map.
// Keys are component root paths (e.g. "interface", "firewall", "traffic/control"),
// values are backend names (e.g. "kernel", "vpp").
func (c *TreeCompleter) SetActiveBackends(backends map[string]string) {
	c.activeBackends = backends
}

const pipeNameLimit = "limit"

// groupedPipeOperation pairs a command's pipe operation entry with its
// Tab-completion group so completePipeForCommand sorts by group then name.
type groupedPipeOperation struct {
	entry PipeOperationEntry
	group PipeCompletionGroup
}

// pipeSubArgs maps pipe operators to their sub-argument completions.
var pipeSubArgs = map[string][]Suggestion{
	"json": {
		{Text: "compact", Description: "Single-line JSON", Type: SuggestionPipe},
		{Text: "pretty", Description: "Indented JSON (default)", Type: SuggestionPipe},
	},
	"fill": {
		{Text: fillWayAlpha, Description: "Remaining columns by field name", Type: SuggestionPipe},
		{Text: fillWordReverse, Description: "Flip the order in force", Type: SuggestionPipe},
	},
}

// whereOpSuggestions lists the eight comparison operators accepted by `| where`.
var whereOpSuggestions = []Suggestion{
	{Text: "=", Description: "Equal to", Type: SuggestionPipe},
	{Text: "==", Description: "Equal to", Type: SuggestionPipe},
	{Text: "!=", Description: "Not equal to", Type: SuggestionPipe},
	{Text: "~", Description: "Matches pattern", Type: SuggestionPipe},
	{Text: ">", Description: "Greater than", Type: SuggestionPipe},
	{Text: "<", Description: "Less than", Type: SuggestionPipe},
	{Text: ">=", Description: "Greater than or equal to", Type: SuggestionPipe},
	{Text: "<=", Description: "Less than or equal to", Type: SuggestionPipe},
}

// sortDirSuggestions lists the direction keywords accepted by `| sort`.
var sortDirSuggestions = []Suggestion{
	{Text: sortDirDesc, Description: "Sort descending", Type: SuggestionPipe},
	{Text: sortDirAsc, Description: "Sort ascending", Type: SuggestionPipe},
}

// pipeCompletionGroupForEntry classifies one command pipe operation into the
// four functional Tab-completion groups (view, filter, shape, format).
// Generic operators and command overrides keep the group declared in
// pipeCatalog; command-owned keyed filters (such as `limit`) belong in
// PipeGroupFilter; all other command-owned operations and aliases are views
// or branches in PipeGroupView.
func pipeCompletionGroupForEntry(entry PipeOperationEntry) PipeCompletionGroup {
	if op, ok := lookupPipeOperatorByName(entry.Name); ok {
		return op.Group
	}
	if entry.Source == PipeSourceCommand {
		if entry.Name == pipeNameLimit {
			return PipeGroupFilter
		}
		if len(entry.Keys) > 0 {
			return PipeGroupFilter
		}
	}
	return PipeGroupView
}

// completePipeForCommand completes one pipe segment of command: its operation
// name, or the argument of an operation already named.
//
// The names offered are exactly the command's pipe operations
// (PipeOperationsForCommand), the list `show command help` answers, each with
// the description that list carries: an override shows the command's own
// description, not the generic's. A name the chain would refuse on this
// command is not offered, and neither is a name the partition refuses after
// chain, the stages typed before partial (lateOperationJudge): past a view or
// a residual operation, an operation of the command's own name, whose
// argument is not completed there either. Suggestions are ordered into four
// functional groups (views & branches -> filters & search -> shaping &
// orientation -> formats) and sorted alphabetically within each group.
//
// An argument is matched on the LAST token typed, not on everything after the
// operator name. `| select address st` asks about "st". Matching the whole
// tail "address st" against a field name answers nothing after the first
// field.
func completePipeForCommand(command, chain, partial string) ([]Suggestion, error) {
	refusedLate, err := lateOperationJudge(command, chain)
	if err != nil {
		return nil, err
	}
	line, render, err := completionOperations(command, chain)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(partial)
	fields := strings.Fields(trimmed)
	naming := len(fields) > 1 || (len(fields) == 1 && strings.HasSuffix(partial, " "))

	if naming {
		// refuse-by-default: guards TreeCompleter.CompleteChecked -- the partition refuses this operation after the stages typed before it, so no argument of it is offered
		if refusedLate(fields[0]) {
			return nil, nil
		}
		typed := fields[1:]
		last := ""
		if !strings.HasSuffix(partial, " ") {
			last = typed[len(typed)-1]
			typed = typed[:len(typed)-1]
		}
		return completePipeArg(render, &line, fields[0], typed, last), nil
	}

	operations := pipeOperationsForLine(command, render, &line)
	matched := make([]groupedPipeOperation, 0, len(operations))
	for i := range operations {
		operation := &operations[i]
		if !strings.HasPrefix(operation.Name, trimmed) {
			continue
		}
		if refusedLate(operation.Name) {
			continue
		}
		matched = append(matched, groupedPipeOperation{
			entry: *operation,
			group: pipeCompletionGroupForEntry(*operation),
		})
	}
	slices.SortFunc(matched, func(a, b groupedPipeOperation) int {
		if a.group != b.group {
			return cmp.Compare(a.group, b.group)
		}
		return strings.Compare(a.entry.Name, b.entry.Name)
	})

	completions := make([]Suggestion, len(matched))
	for i := range matched {
		item := &matched[i]
		completions[i] = Suggestion{
			Text:        item.entry.Name,
			Description: item.entry.Description,
			Type:        SuggestionPipe,
			Group:       item.group.String(),
		}
	}
	return completions, nil
}

// completionOperations answers the operation set a line of command reads with
// chain, the stages typed before the one being completed, without its leading
// pipe: the command's own set, merged with the provider the partition of that
// line names (partitionPipeChain, operationsForProtocol), so Tab and the
// partition read one answer. It also answers the command whose declarations
// describe the line's answer (pipePartition.renderCommand), which Tab reads
// the field names and the admitted generics from, as the renderers and the
// admission do. A line the partition refuses names no provider, so it
// completes over the command's own set and declarations. An error is the
// chain grammar's refusal of chain.
func completionOperations(command, chain string) (line lineOperations, render string, err error) {
	scanned, err := scanChain(chain)
	if err != nil {
		return lineOperations{}, "", err
	}
	_, ops := expandPipeChain(command, chainPipeOps(scanned.operations))
	part := partitionPipeChain(command, ops)
	return operationsForProtocol(command, part.protocol), part.renderCommand(), nil
}

// completePipeArg completes the argument of the named operator. typed holds the
// argument tokens already complete, and last holds the token being typed.
// line is the operation set the line reads, and render the command whose
// declarations describe its answer (completionOperations): a field name is
// offered from render's column orders.
func completePipeArg(render string, line *lineOperations, opName string, typed []string, last string) []Suggestion {
	// knownPipeOps is the one list of operator names, so the completer reads
	// the kind rather than repeating a spelling. An unknown name maps to the
	// zero kind, which falls through to pipeSubArgs and completePipeKeys.
	//
	// `| select` and `| hide` take declared field names (omitting fields
	// already typed on the stage); `| get` takes one declared field/branch;
	// `| where` takes a field then a comparison operator; `| sort` takes a
	// field then `desc` or `asc`. Generic sub-arguments sit in pipeSubArgs.
	// Keyed command-owned pipe operations (`PipeFilter.Keys`, such as
	// `| limit <key> <val>`) complete their registered YANG keys for the first
	// argument from PipeOperationsForCommand.
	//
	// Only field-taking pipe operators need field, operator, or direction completion here.
	//exhaustive:ignore
	switch knownPipeOps[opName] {
	case pipeSelect, pipeHide:
		return completeCommandFields(render, typed, last)
	case pipeGet:
		if len(typed) > 0 {
			return nil
		}
		return completeCommandFields(render, nil, last)
	case pipeWhere:
		return completeWhereArg(render, typed, last)
	case pipeSort:
		return completeSortArg(render, typed, last)
	}

	if subs, ok := pipeSubArgs[opName]; ok {
		return filterSuggestionsByPrefix(subs, last)
	}

	return completePipeKeys(line, opName, typed, last)
}

func completeWhereArg(command string, typed []string, last string) []Suggestion {
	switch len(typed) {
	case 0:
		return completeCommandFields(command, nil, last)
	case 1:
		return filterSuggestionsByPrefix(whereOpSuggestions, last)
	default:
		return nil
	}
}

func completeSortArg(command string, typed []string, last string) []Suggestion {
	switch len(typed) {
	case 0:
		return completeCommandFields(command, nil, last)
	case 1:
		return filterSuggestionsByPrefix(sortDirSuggestions, last)
	default:
		return nil
	}
}

func filterSuggestionsByPrefix(candidates []Suggestion, prefix string) []Suggestion {
	var completions []Suggestion
	for _, s := range candidates {
		if !strings.HasPrefix(s.Text, prefix) {
			continue
		}
		completions = append(completions, s)
	}
	return completions
}

// completePipeKeys offers the registered YANG key names for the first argument
// of a keyed command-owned pipe operation (`| <op> <key> <val>`), derived
// strictly from PipeOperationsForCommand with no hardcoded command names. Once
// a key has been typed, the cursor is in the value position, and the values
// the key's value kind enumerates are offered (completePipeKeyValue); past the
// value nothing is offered.
func completePipeKeys(line *lineOperations, opName string, typed []string, last string) []Suggestion {
	if len(typed) == 1 {
		return completePipeKeyValue(line, opName, typed[0], last)
	}
	if len(typed) > 1 {
		return nil
	}
	operation, declared := line.set.byName[strings.ToLower(opName)]
	// refuse-by-default: guards completePipeArg -- an operation the line's set does not declare takes no key, so no key is offered.
	if !declared {
		return nil
	}
	var completions []Suggestion
	for _, key := range operation.Keys {
		if !strings.HasPrefix(key, last) {
			continue
		}
		completions = append(completions, Suggestion{Text: key, Description: "Key", Type: SuggestionValue})
	}
	return completions
}

// completePipeKeyValue offers, in the value position of `| <op> <key> `, the
// values the value kind the command declares for key enumerates, sorted and
// filtered by the typed prefix (AC-12). The kind is the one declaration: a
// compiled-in owner names it on its PipeFilter key and an external plugin
// through rpc.PipeDecl.KeyValues, and both reach the pipe-filter registry, so
// one path completes both, and the completer holds no value list. A kind's
// enumeration reads the registry its check reads, so an offered value is one
// the check accepts. A key that names no registered kind, or a kind judged by
// form (no enumeration: an IP prefix, an AS number), offers nothing.
//
// line is the operation set the line reads (completionOperations): a key a
// selected provider adds completes from the kind that provider declared, and
// on a line selecting a provider that declares supported families, the
// `| limit family` key offers those families alone, each one the key's kind
// accepts (lineOperations.familyRefusal refuses the others).
func completePipeKeyValue(line *lineOperations, opName, key, last string) []Suggestion {
	operation, declared := line.set.byName[strings.ToLower(opName)]
	// refuse-by-default: guards completePipeKeys -- an operation the line's set does not declare has no key whose value could be offered.
	if !declared {
		return nil
	}
	key = strings.ToLower(key)
	kind, registered := LookupValueKind(operation.KeyKinds[key])
	// refuse-by-default: guards completePipeKeys -- an untyped key, or one whose kind this build does not link, has no set of values to offer, so the operator types the value
	if !registered {
		return nil
	}
	var values []string
	switch {
	case line.selected && key == providerFamilyKey && len(line.provider.Families) > 0:
		values = slices.Clone(line.provider.Families)
	case kind.Enumerate != nil:
		values = slices.Clone(kind.Enumerate())
	default:
		return nil
	}
	slices.Sort(values)
	var completions []Suggestion
	for _, value := range values {
		if !strings.HasPrefix(value, last) {
			continue
		}
		completions = append(completions, Suggestion{Text: value, Description: kind.Noun, Type: SuggestionValue})
	}
	return completions
}

// completeCommandFields offers the field names the command declared, which is
// the only in-process list of what its answer carries. A command that declared
// no column order offers no field names, and the operator types them by hand.
//
// Any name already present in typed is omitted so multi-field operators
// (`| select`, `| hide`) do not offer a field a second time.
func completeCommandFields(command string, typed []string, last string) []Suggestion {
	named := make(map[string]bool, len(typed))
	for _, name := range typed {
		named[strings.ToLower(name)] = true
	}

	var completions []Suggestion
	offered := make(map[string]bool)
	for _, order := range ColumnsForCommand(command) {
		for _, name := range order {
			if named[name] {
				continue
			}
			if offered[name] {
				continue
			}
			if !strings.HasPrefix(name, last) {
				continue
			}
			offered[name] = true
			completions = append(completions, Suggestion{Text: name, Description: "Column", Type: SuggestionValue})
		}
	}
	return completions
}

type resolvedPath struct {
	node       *Node
	arguments  []string
	registered []string
	typed      []string
	bound      map[string]string
	tookValue  bool
}

// resolve walks the words from the root and returns the node they name, the
// unconsumed tail arguments, registered and typed path segments, and any bound
// path values. It returns a zero resolvedPath when a word names neither a
// static child, a dynamic selector, an argument tail, nor a path value.
//
// Complete and Explain both read this one walk. The path a candidate is offered
// for and the path an explanation is answered for cannot drift apart.
func (c *TreeCompleter) resolve(words []string) resolvedPath {
	current := c.root
	// refuse-by-default: guards TreeCompleter.completeWords -- a completer built without a root node resolves to zero so callers offer nothing
	if current == nil {
		return resolvedPath{}
	}
	if current.Hidden {
		return resolvedPath{}
	}
	var registered, typed []string
	var bound map[string]string
	tookValue := false

	for i, word := range words {
		if child, ok := current.Children[word]; ok && !child.concealed() {
			nextReg := appendRegisteredWord(registered, word)
			takes := len(bound) == 0
			if !takes {
				takes = c.subtreeTakesBound(child, nextReg, bound)
			}
			if takes {
				current = child
				registered = nextReg
				typed = append(typed, word)
				tookValue = false
				continue
			}
		}
		// Word is not a static child. If parent has DynamicChildren,
		// the word might be a dynamic selector (e.g., peer name).
		// Skip it and stay on the same node.
		if current.DynamicChildren != nil {
			continue
		}
		if !tookValue && current.acceptsArgumentTail() {
			return resolvedPath{
				node:       current,
				arguments:  words[i:],
				registered: registered,
				typed:      typed,
				bound:      bound,
			}
		}
		if len(registered) > 0 && !tookValue {
			if leaf := c.matchPathValueLeaf(current, registered, word, bound); leaf != "" {
				if bound == nil {
					bound = make(map[string]string)
				}
				bound[leaf] = word
				typed = append(typed, word)
				tookValue = true
				continue
			}
		}
		return resolvedPath{}
	}
	return resolvedPath{
		node:       current,
		registered: registered,
		typed:      typed,
		bound:      bound,
		tookValue:  tookValue,
	}
}

func appendRegisteredWord(registered []string, word string) []string {
	next := make([]string, len(registered)+1)
	copy(next, registered)
	next[len(registered)] = word
	return next
}

func argDefsForCompletion(path string, n *Node) []ArgDef {
	if n != nil {
		if len(n.ArgDefs) > 0 {
			return n.ArgDefs
		}
	}
	if argDefSource != nil {
		defs, err := argDefSource(modelPath(path))
		if err == nil {
			if len(defs) > 0 {
				return defs
			}
		}
	}
	return nil
}

func (c *TreeCompleter) matchPathValueLeaf(current *Node, regPath []string, value string, bound map[string]string) string {
	keyTok := regPath[len(regPath)-1]
	var leaf string
	c.walkCommandDescendants(current, regPath, func(n *Node, pathFields []string) bool {
		defs := argDefsForCompletion(textbuf.Join(pathFields, " "), n)
		if def := PathValueArg(keyTok, pathFields, value, defs, bound); def != nil {
			if n.Inherit == ArgInheritNone && !nodeHasOwnArgDef(n, def.Name()) {
				return true
			}
			leaf = def.Name()
			return false
		}
		return true
	})
	return leaf
}

func (c *TreeCompleter) subtreeTakesBound(node *Node, regPath []string, bound map[string]string) bool {
	takes := false
	c.walkCommandDescendants(node, regPath, func(n *Node, pathFields []string) bool {
		defs := argDefsForCompletion(textbuf.Join(pathFields, " "), n)
		for leaf := range bound {
			if !hasArgDef(defs, leaf) {
				return true
			}
			if n.Inherit == ArgInheritNone && !nodeHasOwnArgDef(n, leaf) {
				return true
			}
		}
		takes = true
		return false
	})
	return takes
}

func (c *TreeCompleter) walkCommandDescendants(node *Node, regPath []string, visit func(n *Node, pathFields []string) bool) bool {
	if node == nil {
		return true
	}
	if node.concealed() {
		return true
	}
	if node.WireMethod != "" || node.completionCommand || len(node.ArgDefs) > 0 {
		if !visit(node, regPath) {
			return false
		}
	}
	if len(node.Children) == 0 {
		return true
	}
	keys := make([]string, 0, len(node.Children))
	for k := range node.Children {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, name := range keys {
		child := node.Children[name]
		if !c.walkCommandDescendants(child, appendRegisteredWord(regPath, name), visit) {
			return false
		}
	}
	return true
}

func hasArgDef(defs []ArgDef, name string) bool {
	for i := range defs {
		if defs[i].Name() == name {
			return true
		}
	}
	return false
}

func nodeHasOwnArgDef(n *Node, name string) bool {
	if n == nil {
		return false
	}
	for i := range n.ArgDefs {
		if n.ArgDefs[i].Name() == name && n.ArgDefs[i].Anchor() == "" {
			return true
		}
	}
	return false
}

func formatTypedPath(words []string) string {
	if len(words) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	for i, w := range words {
		if i > 0 {
			tb.Byte(' ')
		}
		WriteInvocationValue(&tb, w)
	}
	return tb.String()
}

func (n *Node) acceptsArgumentTail() bool {
	if n.WireMethod != "" {
		return true
	}
	if n.completionCommand {
		return true
	}
	if len(n.ArgDefs) > 0 {
		if len(n.Children) == 0 {
			return true
		}
	}
	if n.ArgumentHints != nil {
		return true
	}
	return n.ValueHints != nil
}

// Complete returns completions for the given input.
func (c *TreeCompleter) Complete(input string) []Suggestion {
	suggestions, err := c.CompleteChecked(input)
	if err != nil {
		return []Suggestion{{Text: err.Error(), Type: SuggestionError}}
	}
	return suggestions
}

// CompleteChecked preserves runtime-query failures for transports that can
// refuse a request or display a completion error separately from candidates.
func (c *TreeCompleter) CompleteChecked(input string) ([]Suggestion, error) {
	ans, err := c.CompleteCheckedAnswer(input)
	if err != nil {
		return nil, err
	}
	return ans.Suggestions, nil
}

// CompleteCheckedAnswer returns candidates along with tail replacement length
// and whether live candidates await an explicit request, performing live I/O as
// an explicit user request (Tab / ?).
func (c *TreeCompleter) CompleteCheckedAnswer(input string) (CompletionAnswer, error) {
	return c.completeChecked(input, true)
}

// CompleteTypingAnswer returns candidates while typing: producers marked
// CompleteOnRequest are left uncalled and answered with Pending=true.
func (c *TreeCompleter) CompleteTypingAnswer(input string) (CompletionAnswer, error) {
	return c.completeChecked(input, false)
}

func (c *TreeCompleter) completeChecked(input string, onRequest bool) (CompletionAnswer, error) {
	// After a pipe character, complete pipe operators.
	words, pipeAt, quoteOpen, err := ScanInvocation(input)
	if pipeAt >= 0 {
		// The command part is read under the one grammar (ReadCommandPart), so
		// the operations offered are the ones of the command the line names.
		// The stage being typed is cut by the same grammar, so a quoted bar
		// inside a value stays in its stage, and the stages typed before it
		// are what the partition judges the candidates after.
		commandPart, _ := ReadCommandPart(input)
		commandPart, instance := BareLine(commandPart)
		typed, stage, stageErr := typedPipeStage(input, pipeAt)
		if stageErr != nil {
			return CompletionAnswer{}, stageErr
		}
		commandPart, typed = judgedCompletionLine(commandPart, typed)
		operations, completeErr := completePipeForCommand(commandPart, typed, stage)
		if completeErr != nil {
			return CompletionAnswer{}, completeErr
		}
		if instance == "" {
			return CompletionAnswer{Suggestions: operations}, nil
		}
		return CompletionAnswer{Suggestions: stageInInstance(commandPart, stage, operations)}, nil
	}
	if err != nil {
		return CompletionAnswer{}, err
	}

	if c.root == nil || c.root.Children == nil {
		return CompletionAnswer{}, nil
	}

	input = strings.TrimLeft(input, " ")

	// A last word with no space after it is what the operator still types. It
	// is the prefix to match rather than a step on the path.
	var partial string
	lastIsPartial := !strings.HasSuffix(input, " ")
	if quoteOpen {
		lastIsPartial = true
	}
	if len(words) > 0 {
		if lastIsPartial {
			partial = words[len(words)-1]
			words = words[:len(words)-1]
		}
	}

	if bare, instance := splitInstanceStart(words); instance != "" {
		return c.completeInInstanceAnswer(input, bare, instance, partial, quoteOpen, onRequest)
	}
	ans, err := c.completeWordsAnswer(input, words, "", partial, quoteOpen, onRequest)
	if err != nil {
		return CompletionAnswer{}, err
	}
	if ans.Pending {
		return ans, nil
	}
	ofForm, err := c.instanceCandidates(words, partial)
	if err != nil {
		return CompletionAnswer{}, err
	}
	ans.Suggestions = appendUnoffered(ans.Suggestions, ofForm)
	return ans, nil
}

// completeWords answers the candidates for the word partial begins, after
// words. instance is the network instance the live argument values are asked
// for, and "" for the bare command.
func (c *TreeCompleter) completeWords(words []string, instance, partial string) ([]Suggestion, error) {
	ans, err := c.completeWordsAnswer("", words, instance, partial, false, true)
	if err != nil {
		return nil, err
	}
	return ans.Suggestions, nil
}

func (c *TreeCompleter) completeWordsAnswer(rawInput string, words []string, instance, partial string, quoteOpen, onRequest bool) (CompletionAnswer, error) {
	res := c.resolve(words)
	if res.node == nil {
		return CompletionAnswer{}, nil
	}
	typedPath := formatTypedPath(res.typed)
	if len(res.arguments) == 0 && !res.tookValue && res.node.PathValueHints != nil {
		if !onRequest && res.node.CompleteOnRequest {
			return CompletionAnswer{Pending: true}, nil
		}
		live, err := res.node.PathValueHints(HintRequest{
			Instance:  instance,
			TypedPath: typedPath,
			Partial:   partial,
		})
		if err != nil {
			return CompletionAnswer{}, err
		}
		tailBytes := lastOuterTokenBytes(rawInput, quoteOpen)
		matching := make([]Suggestion, 0, len(live))
		for _, candidate := range live {
			if strings.HasPrefix(candidate.Text, partial) {
				candidate.InsertText = formatInvocationValue(candidate.Text)
				matching = append(matching, candidate)
			}
		}
		return CompletionAnswer{Suggestions: matching, TailBytes: tailBytes}, nil
	}

	if res.node.ArgumentHints != nil && res.node.ArgumentCommandLine {
		restActive, closedQuote, wholeOuterQuoted, _ := commandLineOuterState(rawInput, res, instance, partial, quoteOpen)
		if restActive {
			if closedQuote {
				// Nothing is asked once the outer quote of a command line argument closes.
				return CompletionAnswer{}, nil
			}
			if !onRequest && res.node.CompleteOnRequest {
				return CompletionAnswer{Pending: true}, nil
			}
			innerWord, tailBytes, wErr := commandLineWordAndTail(rawInput, partial, quoteOpen, wholeOuterQuoted)
			if wErr != nil {
				return CompletionAnswer{}, wErr
			}
			live, err := res.node.ArgumentHints(HintRequest{
				Instance:  instance,
				TypedPath: typedPath,
				Completed: res.arguments,
				Partial:   partial,
			})
			if err != nil {
				return CompletionAnswer{}, err
			}
			matching := make([]Suggestion, 0, len(live))
			for _, candidate := range live {
				if !strings.HasPrefix(candidate.Text, innerWord) {
					continue
				}
				candidate.InsertText = CommandLineInsertText(candidate.Text, wholeOuterQuoted)
				matching = append(matching, candidate)
			}
			return CompletionAnswer{Suggestions: matching, TailBytes: tailBytes}, nil
		}
	}

	var suggestions []Suggestion
	if len(res.arguments) == 0 {
		suggestions = c.matchChildrenForBound(res.node, partial, res.registered, res.bound)
		suggestions = appendSelectorWords(suggestions, res.registered, partial)
	}
	if res.node.ArgumentHints == nil {
		return CompletionAnswer{Suggestions: suggestions}, nil
	}
	if !onRequest && res.node.CompleteOnRequest {
		return CompletionAnswer{Pending: true}, nil
	}
	live, err := res.node.ArgumentHints(HintRequest{
		Instance:  instance,
		TypedPath: typedPath,
		Completed: res.arguments,
		Partial:   partial,
	})
	if err != nil {
		return CompletionAnswer{}, err
	}
	matching := make([]Suggestion, 0, len(live))
	for _, candidate := range live {
		if strings.HasPrefix(candidate.Text, partial) {
			matching = append(matching, candidate)
		}
	}
	return CompletionAnswer{Suggestions: appendUnoffered(suggestions, matching)}, nil
}

// appendUnoffered adds to suggestions each candidate whose text none of them
// has.
func appendUnoffered(suggestions, candidates []Suggestion) []Suggestion {
	for _, candidate := range candidates {
		if slices.ContainsFunc(suggestions, func(prior Suggestion) bool { return prior.Text == candidate.Text }) {
			continue
		}
		suggestions = append(suggestions, candidate)
	}
	return suggestions
}

// appendSelectorWords adds to suggestions, on a command its owner opened to
// protocol providers, the words the one word after it may be besides a child
// command: each view of the command (commandViews), then each value the
// kind of one of its default selector's keys enumerates, the protocol choice
// included, so `show rib <TAB>` offers the protocols. A word already offered
// is not offered twice. A command not open to providers completes as before
// providers existed.
func appendSelectorWords(suggestions []Suggestion, words []string, partial string) []Suggestion {
	path := normalizeCommand(textbuf.Join(words, " "))
	// refuse-by-default: guards TreeCompleter.CompleteChecked -- only a command open to providers offers its selector's values here.
	if !isProviderPath(path) {
		return suggestions
	}
	offer := func(text, description string) {
		if !strings.HasPrefix(text, partial) {
			return
		}
		if slices.ContainsFunc(suggestions, func(prior Suggestion) bool { return prior.Text == text }) {
			return
		}
		suggestions = append(suggestions, Suggestion{Text: text, Description: description, Type: SuggestionValue})
	}
	for _, view := range commandViews(path) {
		offer(view, "View")
	}
	selector, declared := DefaultSelectorForCommand(path)
	if !declared {
		return suggestions
	}
	keyKinds := limitKeyKinds(path)
	for _, choice := range selectorChoicesOf(selector) {
		kindName := choice.Kind
		if kindName == "" {
			kindName = keyKinds[choice.Key]
		}
		kind, registered := LookupValueKind(kindName)
		if !registered {
			continue
		}
		if kind.Enumerate == nil {
			continue
		}
		values := slices.Clone(kind.Enumerate())
		slices.Sort(values)
		for _, value := range values {
			offer(value, kind.Noun)
		}
	}
	return suggestions
}

// selectorChoicesOf answers the choices of selector, each key a word after the
// command may be the value of: its choices in order, or its one key as a
// choice judged by the key's type; none for a `| first` selector.
func selectorChoicesOf(selector DefaultSelector) []SelectorChoice {
	if choices := selector.Choices(); len(choices) > 0 {
		return choices
	}
	if key, keyed := selector.Key(); keyed {
		return []SelectorChoice{{Key: key}}
	}
	return nil
}

// Explain returns the long explanation the command the input names declares. It
// returns false when the input names no command, and when the command declares
// none.
//
// The caller MUST NOT invent text for a false answer. An empty explanation reads
// on screen as a command whose author wrote nothing, which is a different claim.
//
// Static children and dynamic selectors resolve the path. After a declared
// command, ordinary terminal arguments retain that command's explanation.
// Complete treats the last word as a prefix; Explain reads it as completed.
func (c *TreeCompleter) Explain(input string) (string, bool) {
	if c.root == nil {
		return "", false
	}

	// A pipe operator explains nothing about the command, so read the part
	// before the first one, as Complete does.
	words, pipeAt, open, err := ScanInvocation(input)
	if pipeAt >= 0 {
		words, _, open, err = ScanInvocation(input[:pipeAt])
	}
	if err != nil {
		return "", false
	}
	if open {
		return "", false
	}
	if len(words) == 0 {
		return "", false
	}

	// A line of the instance form is explained by its bare command.
	words, _ = SplitInstance(words)
	res := c.resolve(words)
	node := res.node
	if node == nil {
		return "", false
	}
	if node.ArgumentCommandLine && len(res.arguments) > 0 {
		return "", false
	}
	if node.Description == "" {
		return "", false
	}
	return node.Description, true
}

// GhostText returns the best single completion for inline display.
func (c *TreeCompleter) GhostText(input string) string {
	ans, err := c.CompleteTypingAnswer(input)
	// refuse-by-default: guards CommandCompleter.GhostText -- an errored or pending completion produces no inline ghost suffix
	if err != nil {
		return ""
	}
	return GhostTextFromAnswer(input, ans)
}

// GhostTextFrom derives the suffix from candidates already queried, so an
// interactive update does not perform a second runtime completion RPC.
func GhostTextFrom(input string, completions []Suggestion) string {
	if input == "" {
		return ""
	}

	if strings.HasSuffix(input, " ") {
		return ""
	}

	if len(completions) == 0 {
		return ""
	}

	// For pipe completions, extract the last word after the pipe.
	// When pipe has sub-args (e.g., "| json c"), lastWord should be "c".
	var lastWord string
	words, pipeAt, _, err := ScanInvocation(input)
	// refuse-by-default: guards TreeCompleter.GhostText -- Complete retains the scan error as SuggestionError, so invalid input has no insertable suffix
	if err != nil {
		return ""
	}
	if pipeAt >= 0 {
		_, afterPipe, stageErr := typedPipeStage(input, pipeAt)
		// refuse-by-default: a chain the grammar refuses has no stage to extend
		if stageErr != nil {
			return ""
		}
		fields := strings.Fields(strings.TrimSpace(afterPipe))
		if len(fields) > 0 {
			lastWord = fields[len(fields)-1]
		}
	} else {
		if len(words) == 0 {
			return ""
		}
		lastWord = words[len(words)-1]
	}

	if lastWord == "" {
		return ""
	}

	var matches []Suggestion
	for _, comp := range completions {
		if comp.Type == SuggestionError {
			return ""
		}
		if strings.HasPrefix(comp.Text, lastWord) {
			matches = append(matches, comp)
		}
	}

	if len(matches) == 1 {
		return matches[0].Text[len(lastWord):]
	}

	if len(matches) > 1 {
		common := matches[0].Text
		for _, m := range matches[1:] {
			common = commonPrefix(common, m.Text)
		}
		if len(common) > len(lastWord) {
			return common[len(lastWord):]
		}
	}

	return ""
}

// choiceSuggestions offers the words a choice group's leaf declares. The group
// carries one leaf whose type states a closed set, so the loop is bounded by
// that set.
func choiceSuggestions(node *Node, prefix string) []Suggestion {
	var out []Suggestion
	for i := range node.ArgDefs {
		for _, value := range node.ArgDefs[i].enumValues {
			if prefix != "" && !strings.HasPrefix(value, prefix) {
				continue
			}
			out = append(out, Suggestion{Text: value, Description: node.ShortHelp, Type: SuggestionValue})
		}
	}
	return out
}

// oneOfSuggestions offers the KEYWORDS a one-of group's members declare, sorted
// by name. The group holds a closed set of member containers, so the loop is
// bounded by the model.
//
// The member's own name is what the operator types, and its values follow it,
// so a member is offered exactly as a plain trailing group would be. The group
// container's name is offered by nothing, here or in help.
func (c *TreeCompleter) oneOfSuggestions(node *Node, prefix string) []Suggestion {
	names := make([]string, 0, len(node.Children))
	for name := range node.Children {
		names = append(names, name)
	}
	slices.Sort(names)

	out := make([]Suggestion, 0, len(names))
	for _, name := range names {
		member := node.Children[name]
		if member == nil || !c.backendAllowed(member) {
			continue
		}
		if member.concealed() {
			continue
		}
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		out = append(out, Suggestion{Text: name, Description: member.ShortHelp, Type: SuggestionCommand})
	}
	return out
}

// matchChildren returns sorted completions for children matching prefix.
// Includes both static children and dynamic suggestions from DynamicChildren callback.
func (c *TreeCompleter) matchChildren(node *Node, prefix string) []Suggestion {
	return c.matchChildrenForBound(node, prefix, nil, nil)
}

func (c *TreeCompleter) matchChildrenForBound(node *Node, prefix string, regPath []string, bound map[string]string) []Suggestion {
	if node == nil {
		return nil
	}
	if node.Hidden {
		return nil
	}

	var completions []Suggestion

	// Static children from tree.
	if node.Children != nil {
		keys := make([]string, 0, len(node.Children))
		for k := range node.Children {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		for _, name := range keys {
			child := node.Children[name]
			if child.concealed() {
				continue
			}
			if !c.backendAllowed(child) {
				continue
			}
			if len(bound) > 0 && !c.subtreeTakesBound(child, appendRegisteredWord(regPath, name), bound) {
				continue
			}
			// A choice group's own name is never typed: the WORDS its leaf
			// declares are the tokens (usage.go, ModifierChoice). Offering the
			// container would complete a token the handler rejects.
			if child.Modifier == ModifierChoice {
				completions = append(completions, choiceSuggestions(child, prefix)...)
				continue
			}
			// A one-of group's own name is never typed either. Its MEMBERS are
			// the keywords, so the operator is offered those (usage.go,
			// ModifierOneOf).
			if child.Modifier == ModifierOneOf {
				completions = append(completions, c.oneOfSuggestions(child, prefix)...)
				continue
			}
			if prefix == "" || strings.HasPrefix(name, prefix) {
				completions = append(completions, Suggestion{
					Text:        name,
					Description: child.ShortHelp,
					Type:        SuggestionCommand,
				})
			}
		}
	}

	// Dynamic children (e.g., peer names/IPs).
	if node.DynamicChildren != nil {
		for _, s := range node.DynamicChildren() {
			if prefix == "" || strings.HasPrefix(s.Text, prefix) {
				completions = append(completions, s)
			}
		}
	}

	// Value hints (terminal argument values like families, log levels).
	if node.ValueHints != nil {
		for _, s := range node.ValueHints() {
			if prefix == "" || strings.HasPrefix(s.Text, prefix) {
				completions = append(completions, s)
			}
		}
	}

	// YANG-declared argument definitions: enum values as value suggestions,
	// leaf names as keyword suggestions. Deduplicate against ValueHints.
	var seen map[string]bool
	if node.ValueHints != nil && len(node.ArgDefs) > 0 {
		seen = make(map[string]bool, len(completions))
		for _, s := range completions {
			seen[s.Text] = true
		}
	}
	for i := range node.ArgDefs {
		def := &node.ArgDefs[i]
		if _, alreadyBound := bound[def.name]; alreadyBound {
			continue
		}
		for _, v := range def.enumValues {
			// A keyword-only leaf's value is refused without its keyword, so
			// a bare value is never offered; the keyword is, below.
			if def.keywordOnly {
				break
			}
			if seen != nil && seen[v] {
				continue
			}
			if prefix == "" || strings.HasPrefix(v, prefix) {
				completions = append(completions, Suggestion{
					Text: v,
					Type: SuggestionValue,
				})
			}
		}
		// An ENUM the command runs without is reached through its own keyword,
		// so the keyword is offered beside its values. The renderer states the
		// same fact from the same field: a mandatory leaf is a bare positional
		// and an optional one is `[<name> <value>]` (Usage, appendLeafTokens).
		// Without this the completer offered `open` for `send bgp <selector>
		// raw`, where a bare `open` is refused and only `type open` is accepted.
		enumNeedsItsKeyword := def.kind == ArgEnum && !def.mandatory
		if def.kind == ArgUint || def.kind == ArgString || def.kind == ArgFlag || enumNeedsItsKeyword || def.keywordOnly {
			// A leaf named like the command's own last path word already
			// has its keyword typed: MatchInvocationPath binds the word after
			// that path word to the leaf. Offering the keyword again builds
			// `delete interface name name`, which runs with the keyword
			// itself as the value.
			if valueFollowsPathWord(node, def) {
				continue
			}
			if seen != nil && seen[def.name] {
				continue
			}
			if prefix == "" || strings.HasPrefix(def.name, prefix) {
				completions = append(completions, Suggestion{
					Text: def.name,
					Type: SuggestionValue,
				})
			}
		}
	}

	return completions
}

// valueFollowsPathWord reports whether node's own name is the keyword of def,
// so the word typed after the path is already def's value. It mirrors the
// keyword binding in MatchInvocationPath: a flag and a positional-only leaf
// are never bound by their keyword there, so they keep their keyword here.
func valueFollowsPathWord(node *Node, def *ArgDef) bool {
	if def.kind == ArgFlag {
		return false
	}
	if def.positionalOnly {
		return false
	}
	return strings.EqualFold(node.Name, def.name)
}

// backendAllowed returns true if the node should be shown given the active backends.
// Nil Backend means unrestricted (always shown). When Backend is set, at least one
// entry must match an active backend value.
func (c *TreeCompleter) backendAllowed(node *Node) bool {
	if node.Backend == nil || c.activeBackends == nil {
		return true
	}
	for _, allowed := range node.Backend {
		for _, active := range c.activeBackends {
			if allowed == active {
				return true
			}
		}
	}
	return false
}

// commonPrefix returns the longest common prefix of two strings.
func commonPrefix(a, b string) string {
	minLen := min(len(b), len(a))
	for i := range minLen {
		if a[i] != b[i] {
			return a[:i]
		}
	}
	return a[:minLen]
}

// judgedCompletionLine answers command, the command part of a line being
// completed after a pipe, and typed, the stages typed before the one being
// completed (typedPipeStage), as a run of the line reads them: the words typed
// after the command judged once by the dispatcher's tail judgment
// (CanonicalLine), so a view word or a default selector's value typed after
// the command (`show rib isis`) becomes the stage it runs as (`show rib |
// limit protocol isis`), placed ahead of typed. The completer then reads the
// declarations of the command's own path. Read as typed, the word is below
// the command, and a child boundary on the command (RegisterChildBoundary)
// answers its empty floor there, so Tab offered none of the command's keys,
// views or values on the one-word spelling.
//
// A command part the judgment leaves unchanged, refuses, or names no command
// this process knows is answered as typed: a run of the line refuses what the
// judgment refuses, and Tab completes over what the typed path declares.
func judgedCompletionLine(command, typed string) (string, string) {
	canonical, err := CanonicalLine(command)
	if err != nil {
		return command, typed
	}
	_, pipeAt, _, scanErr := ScanInvocation(canonical)
	if scanErr != nil {
		return command, typed
	}
	if pipeAt < 0 {
		return command, typed
	}
	var chain textbuf.Buffer
	chain.Str(strings.TrimSpace(canonical[pipeAt+1:])).Str(" |").Str(typed)
	return strings.TrimSpace(canonical[:pipeAt]), chain.String()
}

// typedPipeStage answers the text of the pipe stage the operator is typing,
// stage: what follows the last pipe the chain grammar (scanChain) reads as a
// separator, and typed, the chain text before it, every stage in it whole and
// without the pipe that opens the chain. pipeAt is the offset of the first
// unquoted pipe in input, as ScanInvocation answers it. A bar inside a quoted
// value is no separator, so `| match "a|b` is still the `match` stage. A
// chain the grammar refuses (an undefined quoted escape) has no stage, and the
// error says why.
func typedPipeStage(input string, pipeAt int) (typed, stage string, err error) {
	chain := input[pipeAt+1:]
	scanned, err := scanChain(chain)
	if err != nil {
		return "", "", err
	}
	return chain[:scanned.lastStageAt], chain[scanned.lastStageAt:], nil
}
