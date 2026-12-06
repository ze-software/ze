// Design: docs/architecture/api/commands.md — command completion
// Overview: node.go — command tree types

package command

import (
	"slices"
	"strings"
)

// Suggestion represents a single completion suggestion from the command completer.
// The editor maps these to its own Completion type for display.
type Suggestion struct {
	Text        string
	Description string
	Type        string // one of the suggestion kinds below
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

// completePipeForCommand completes one pipe segment of command: its operation
// name, or the argument of an operation already named.
//
// The names offered are exactly the command's pipe operations
// (PipeOperationsForCommand), the list `show command help` answers, each with
// the description that list carries: an override shows the command's own
// description, not the generic's. A name the chain would refuse on this
// command is not offered.
//
// An argument is matched on the LAST token typed, not on everything after the
// operator name. `| display address st` asks about "st". Matching the whole
// tail "address st" against a field name answers nothing after the first
// field.
func completePipeForCommand(command, partial string) []Suggestion {
	trimmed := strings.TrimSpace(partial)
	fields := strings.Fields(trimmed)
	naming := len(fields) > 1 || (len(fields) == 1 && strings.HasSuffix(partial, " "))

	if naming {
		typed := fields[1:]
		last := ""
		if !strings.HasSuffix(partial, " ") {
			last = typed[len(typed)-1]
			typed = typed[:len(typed)-1]
		}
		return completePipeArg(command, fields[0], typed, last)
	}

	var completions []Suggestion
	for _, operation := range PipeOperationsForCommand(command) {
		if trimmed != "" && !strings.HasPrefix(operation.Name, trimmed) {
			continue
		}
		completions = append(completions, Suggestion{
			Text: operation.Name, Description: operation.Description, Type: SuggestionPipe,
		})
	}
	return completions
}

// completePipeArg completes the argument of the named operator. typed holds the
// argument tokens already complete, and last holds the token being typed.
func completePipeArg(command, opName string, typed []string, last string) []Suggestion {
	// knownPipeOps is the one list of operator names, so the completer reads
	// the kind rather than repeating a spelling. An unknown name maps to the
	// zero kind, which is not this one.
	//
	// `| display` takes field names, which are per-command and live in the
	// column registry. Generic sub-arguments sit in pipeSubArgs. Keyed
	// command-owned pipe operations (`PipeFilter.Keys`, such as `| limit
	// <key> <val>`) complete their registered YANG keys for the first argument
	// from PipeOperationsForCommand.
	if knownPipeOps[opName] == pipeDisplay {
		return completeDisplayFields(command, typed, last)
	}

	subs, ok := pipeSubArgs[opName]
	if ok {
		var completions []Suggestion
		for _, s := range subs {
			if last == "" || strings.HasPrefix(s.Text, last) {
				completions = append(completions, s)
			}
		}
		return completions
	}

	return completePipeKeys(command, opName, typed, last)
}

// completePipeKeys offers the registered YANG key names for the first argument
// of a keyed command-owned pipe operation (`| <op> <key> <val>`), derived
// strictly from PipeOperationsForCommand with no hardcoded command names. Once
// a key has already been typed (`len(typed) > 0`), the cursor is in the value
// position and key names are not offered again.
func completePipeKeys(command, opName string, typed []string, last string) []Suggestion {
	if len(typed) > 0 {
		return nil
	}
	for _, operation := range PipeOperationsForCommand(command) {
		if !strings.EqualFold(operation.Name, opName) {
			continue
		}
		if len(operation.Keys) == 0 {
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
	return nil
}

// completeDisplayFields offers the field names the command declared, which is
// the only in-process list of what its answer carries. A command that declared
// no column order can offer none, and the operator types the names by hand.
//
// A name already typed is not offered again, because naming a field twice
// displays it once.
func completeDisplayFields(command string, typed []string, last string) []Suggestion {
	named := make(map[string]bool, len(typed))
	for _, name := range typed {
		named[strings.ToLower(name)] = true
	}

	var completions []Suggestion
	offered := make(map[string]bool)
	for _, order := range ColumnsForCommand(command) {
		for _, name := range order {
			if named[name] || offered[name] {
				continue
			}
			if last != "" && !strings.HasPrefix(name, last) {
				continue
			}
			offered[name] = true
			completions = append(completions, Suggestion{Text: name, Description: "Column", Type: SuggestionValue})
		}
	}
	return completions
}

// resolve walks the words from the root and returns the node they name. It
// returns nil when a word names neither a static child nor a dynamic selector.
//
// Complete and Explain both read this one walk. The path a candidate is offered
// for and the path an explanation is answered for cannot drift apart.
func (c *TreeCompleter) resolve(words []string) (*Node, []string) {
	current := c.root
	if current.Hidden {
		return nil, nil
	}
	for i, word := range words {
		child, ok := current.Children[word]
		if !ok {
			// Word is not a static child. If parent has DynamicChildren,
			// the word might be a dynamic selector (e.g., peer name).
			// Skip it and stay on the same node.
			if current.DynamicChildren != nil {
				continue
			}
			if current.acceptsArgumentTail() {
				return current, words[i:]
			}
			return nil, nil
		}
		if child.Hidden {
			return nil, nil
		}
		current = child
	}
	return current, nil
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
	// After a pipe character, complete pipe operators.
	words, pipeAt, quoteOpen, err := ScanInvocation(input)
	if pipeAt >= 0 {
		// The command part is read under the one grammar (ReadCommandPart), so
		// the operations offered are the ones of the command the line names.
		// The stage being typed is cut by the same grammar, so a quoted bar
		// inside a value stays in its stage.
		commandPart, _ := ReadCommandPart(input)
		stage, stageErr := typedPipeStage(input, pipeAt)
		if stageErr != nil {
			return nil, stageErr
		}
		return completePipeForCommand(commandPart, stage), nil
	}
	if err != nil {
		return nil, err
	}

	if c.root == nil || c.root.Children == nil {
		return nil, nil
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

	current, arguments := c.resolve(words)
	if current == nil {
		return nil, nil
	}
	var suggestions []Suggestion
	if len(arguments) == 0 {
		suggestions = c.matchChildren(current, partial)
	}
	if current.ArgumentHints == nil {
		return suggestions, nil
	}
	live, err := current.ArgumentHints(arguments, partial)
	if err != nil {
		return nil, err
	}
	for _, candidate := range live {
		if !strings.HasPrefix(candidate.Text, partial) {
			continue
		}
		found := false
		for _, prior := range suggestions {
			if prior.Text == candidate.Text {
				found = true
				break
			}
		}
		if !found {
			suggestions = append(suggestions, candidate)
		}
	}
	return suggestions, nil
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

	node, _ := c.resolve(words)
	if node == nil {
		return "", false
	}
	if node.Description == "" {
		return "", false
	}
	return node.Description, true
}

// GhostText returns the best single completion for inline display.
func (c *TreeCompleter) GhostText(input string) string {
	return GhostTextFrom(input, c.Complete(input))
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
		afterPipe, stageErr := typedPipeStage(input, pipeAt)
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
		if member.Hidden {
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
			if child.Hidden {
				continue
			}
			if !c.backendAllowed(child) {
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
			// `show vpn ipsec peer name name`, which runs with the keyword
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

// typedPipeStage answers the text of the pipe stage the operator is typing:
// what follows the last pipe the chain grammar (scanChain) reads as a
// separator. pipeAt is the offset of the first unquoted pipe in input, as
// ScanInvocation answers it. A bar inside a quoted value is no separator, so
// `| match "a|b` is still the `match` stage. A chain the grammar refuses (an
// undefined quoted escape) has no stage, and the error says why.
func typedPipeStage(input string, pipeAt int) (string, error) {
	chain := input[pipeAt+1:]
	scanned, err := scanChain(chain)
	if err != nil {
		return "", err
	}
	return chain[scanned.lastStageAt:], nil
}
