// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: completer_command.go — command mode operational completion
// Detail: completer_validate.go — YANG value validation

package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Completion represents a single completion suggestion.
// Completion is a type alias of contract.Completion.
type Completion = contract.Completion

// CompletionResult carries completion candidates together with pending and tail
// replacement metadata.
type CompletionResult = contract.CompletionResult

// CheckedCommandCompleter distinguishes typing-time completion from explicit
// Tab or '?' requests.
type CheckedCommandCompleter = contract.CheckedCommandCompleter

// The kinds a Completion carries in its Type field. The editor renders each
// kind differently, so a suggestion that names the wrong kind is shown wrong.
const (
	completionCommand = "command"
	completionKeyword = "keyword"
	completionListKey = "list-key"
	completionValue   = "value"
	completionHint    = "hint"
)

// typeHintAny is the hint shown for a leaf whose YANG type names nothing more
// specific. It is a word for the operator to read, not a completion kind.
const typeHintAny = "value"

// valuePlaceholder holds the place of a value the operator types, in a
// completion hint and in a fix line.
const valuePlaceholder = "<value>"

// leafBackend is the YANG leaf that names the active backend of a component.
const leafBackend = "backend"

// Completer provides YANG-driven completions.
//
// It holds only what every session shares and never changes after
// NewCompleter: the schema, the validator registry and the enum summary cache.
// The candidate tree a completion reads is an argument of each call, never a
// field, so one Completer serves many sessions at once (the web server shares
// one between every logged-in user). Safe for concurrent use.
type Completer struct {
	schema   *yang.Resolved
	registry *yang.ValidatorRegistry // Validator registry for ze:validate completions

	// Backend paths belong to this fixed schema. Their values come from the
	// requesting session's candidate tree on every completion.
	backendPaths     []string
	backendPathsOnce sync.Once

	// enumSummaries caches, per enumeration leaf, the ze:help summary each of
	// its values declares (enumValueSummaries). Completion runs on every
	// keystroke and the parse-tree walk allocates, so the walk runs once per
	// leaf. The cache is bounded by the number of enumeration leaves the
	// model declares, which is fixed once the loader resolves.
	enumSummaries   map[*model.Node]map[string]string
	enumSummariesMu sync.Mutex

	// values is the config schema over schema, the nodes the value and key
	// checks judge with (valueSchema), built once on first use so a completer
	// over its own module set judges with that set's nodes. Built from
	// schema, the set this completer took, and never from the set
	// DefaultLoader answers later: a completer built before the process
	// published the modules of its external plugins keeps one coherent set,
	// and a completer built after the publish holds the published one.
	values     *config.Schema
	valuesErr  error
	valuesOnce sync.Once
}

// NewCompleter creates a completer over the resolved YANG schema of every
// embedded and registered module. A module set that fails to load or resolve
// is an error: a completer without a schema would answer only the bare
// command words, and the operator could not tell that from a real answer.
//
// The schema is the process-wide one DefaultLoader resolves once and shares,
// because every model, editor session and restart builds a completer: each
// resolving the whole model again starved a loaded machine. The completer only
// reads it.
func NewCompleter() (*Completer, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	reg := yang.NewValidatorRegistry()
	config.RegisterValidators(reg)
	// The same two steps YANGValidatorWithPlugins runs (config/yang_schema.go).
	// Without the merge, every CompleteFn a domain package registers is absent
	// here, which is the surface the operator actually completes at.
	reg.MergeGlobalCompletions()
	return &Completer{schema: schema, registry: reg}, nil
}

// completion is one completion call: the Completer's shared schema plus the
// candidate tree of the session that asked, and the backends that tree
// selects. It is built by Completer.over for one call and dropped when the
// call returns, so nothing one session's tree holds outlives its own request.
type completion struct {
	*Completer
	tree     *config.Tree      // the caller's candidate tree; nil completes from the schema alone
	backends map[string]string // component root -> active backend name, from tree
}

// over starts one completion call over the caller's candidate tree.
func (c *Completer) over(tree *config.Tree) *completion {
	return &completion{Completer: c, tree: tree, backends: c.Backends(tree)}
}

// Backends reads each component's active backend value from the config tree,
// keyed by the component's container path. The containers it reads come from
// the schema rather than from a list here, so a component that gains a
// backend leaf is completed with no edit to this file. A nil tree, or one that
// selects no backend, answers nil: every backend-annotated node is then shown.
func (c *Completer) Backends(tree *config.Tree) map[string]string {
	if tree == nil {
		return nil
	}
	if c.schema == nil {
		return nil
	}
	m := make(map[string]string)
	for _, root := range c.backendRoots() {
		container := tree.GetContainerPath(root)
		if container == nil {
			continue
		}
		if value, set := container.Get(leafBackend); set && value != "" {
			m[root] = value
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// backendRoots answers every config container that names a component's active
// backend, as a path from the top-level container joined with "/".
//
// A container qualifies when it declares a `backend` leaf whose type is an
// open string. The open type is what identifies a COMPONENT backend: those
// register at run time (firewall.RegisterBackend, traffic.RegisterBackend, the
// iface backends), so the schema cannot close the set and the leaf has to
// accept any registered name.
//
// The discriminator is load-bearing rather than incidental: any container
// declaring a `backend` leaf over a CLOSED enumeration names a fixed mode
// rather than an extensible component backend. Every value this function's
// containers hold reaches backendAllowed, which shows a node annotated
// ze:backend when some active backend matches it, so admitting closed-enum
// leaves would leak non-component enum values into active backend matching.
func (c *Completer) backendRoots() []string {
	c.backendPathsOnce.Do(func() {
		var roots []string
		for _, module := range c.schema.ConfModuleNames() {
			for child := range c.schema.ModuleRoot(module).Children() {
				node := child.Node()
				if node.IsLeaf() {
					continue
				}
				if node.IsList() {
					continue
				}
				collectBackendRoots(node, node.Name, &roots)
			}
		}
		slices.Sort(roots)
		c.backendPaths = slices.Compact(roots)
	})
	return c.backendPaths
}

// collectBackendRoots appends the path of every container under entry that
// declares an open-string `backend` leaf. The walk recurses over the YANG model
// this binary compiled, which is a finite tree fixed at build time: no input an
// operator or a peer supplies reaches it.
//
// A list is not descended. Its entries are keyed, so a leaf inside one names
// the backend of a single list entry rather than of a component, and the path
// this function builds could not address it.
func collectBackendRoots(entry *model.Node, path string, roots *[]string) {
	var tb textbuf.Buffer
	for _, child := range entry.Children {
		name := child.Name
		if child.IsLeaf() {
			if name == leafBackend && path != "" && isOpenString(child) {
				*roots = append(*roots, path)
			}
			continue
		}
		if child.IsList() {
			continue
		}
		childPath := name
		if path != "" {
			childPath = tb.Reset().Str(path).Byte('/').Str(name).String()
		}
		collectBackendRoots(child, childPath, roots)
	}
}

// isOpenString reports whether a leaf accepts any string. A leaf whose type is
// an enumeration accepts a closed set the schema already names, so it is not a
// component's backend selector.
func isOpenString(leaf *model.Node) bool {
	return leaf.Type != nil && leaf.Type.Kind == model.TypeString
}

// commands is the available editor commands, derived from editorCommands
// (editor_help.go), the one table the help overlay also renders.
var commands = editorCompletions()

// Complete returns completions for the given input at cursor position.
// tree is the caller's candidate config, which list keys and backend
// filtering read; nil completes from the schema alone. contextPath is the
// current edit context (e.g., ["bgp", "peer", "192.168.1.1"]).
func (c *Completer) Complete(tree *config.Tree, input string, contextPath []string) []Completion {
	if c.schema == nil {
		return commands
	}
	return c.over(tree).complete(input, contextPath)
}

// complete is Complete over this call's tree.
func (c *completion) complete(input string, contextPath []string) []Completion {

	input = strings.TrimLeft(input, " ")
	tokens := tokenize(input)

	// Empty input or no tokens: show commands
	if len(tokens) == 0 {
		return commands
	}

	cmd := tokens[0]
	endsWithSpace := strings.HasSuffix(input, " ")

	// If we're still typing the first word
	if len(tokens) == 1 && !endsWithSpace {
		cmdCompletions := filterCompletions(commands, cmd)

		// Also suggest keywords with "set" prefix if partial matches a keyword
		entry := c.getEntry(contextPath)
		if entry != nil && len(entry.Children) != 0 {
			for _, name := range c.getSortedChildren(entry) {
				if strings.HasPrefix(name, cmd) {
					child := effectiveChild(entry, name)
					if !c.backendAllowed(child) {
						continue
					}
					var tb textbuf.Buffer
					cmdCompletions = append(cmdCompletions, Completion{
						Text:      tb.Str(cmdSet).Byte(' ').Str(name).String(),
						ShortHelp: tb.Reset().Str("Set ").Str(name).String(),
						Type:      completionKeyword,
					})
				}
			}
		}
		return cmdCompletions
	}

	// Dispatch based on command
	switch cmd {
	case cmdSet, cmdDelete, cmdDeactivate, cmdActivate:
		return c.completeSetPath(tokens[1:], contextPath, endsWithSpace)
	case cmdInsert:
		return c.completeInsertPath(tokens[1:], contextPath, endsWithSpace)
	case cmdRename, cmdCopy:
		return c.completeRenamePath(tokens[1:], contextPath, endsWithSpace)
	case cmdEdit:
		return c.completeEditPath(tokens[1:], contextPath, endsWithSpace)
	case cmdShow:
		return c.completeShowPath(tokens[1:], contextPath, endsWithSpace)
	case cmdOption:
		return c.completeOptionPath(tokens[1:], contextPath, endsWithSpace)
	case cmdDiscard:
		return c.completeDiscardPath(tokens[1:], contextPath, endsWithSpace)
	case cmdResume:
		return completeResume(tokens[1:], endsWithSpace)
	case cmdCommit:
		return completeCommit(tokens[1:], endsWithSpace)
	default: // No subcommand completions for other commands
		return nil
	}
}

// GhostText returns the best single completion for inline ghost text, over
// the caller's candidate tree as Complete reads it.
func (c *Completer) GhostText(tree *config.Tree, input string, contextPath []string) string {
	if input == "" {
		return ""
	}
	if c.schema == nil {
		return ""
	}

	tokens := tokenize(input)
	if len(tokens) == 0 {
		return ""
	}

	endsWithSpace := strings.HasSuffix(input, " ")
	if endsWithSpace {
		return ""
	}

	lastWord := tokens[len(tokens)-1]
	completions := c.Complete(tree, input, contextPath)

	if len(completions) == 0 {
		return ""
	}

	// Find completions that start with the last word
	var matches []Completion
	for _, comp := range completions {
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

// completeRenamePath completes paths for the rename command.
// Before "to": delegates to completeSetPath for list entry navigation.
// After "to": no completions (user types the new name).
func (c *completion) completeRenamePath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	// Check if "to" is already present
	if slices.Contains(tokens, "to") {
		return nil
	}
	// Before "to", complete the path to the list entry
	return c.completeSetPath(tokens, contextPath, endsWithSpace)
}

// completeSetPath completes paths for set/delete commands.
func (c *completion) completeSetPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	currentPath := append([]string{}, contextPath...)
	// Track how many path elements came from tokens (vs context)
	tokensAdded := 0

	// inBracket is set once a leaf-list's `[` opens: every later token is one
	// of its values, so the path stays at the leaf-list and its next value
	// completes (`set filters [ A B `), until `]` closes it.
	inBracket := false

	// Navigate through tokens, handling list keys
	for i, token := range tokens {
		isLast := i == len(tokens)-1

		if inBracket {
			if token == "]" {
				return nil
			}
			if isLast && !endsWithSpace {
				return c.matchChildren(currentPath, token)
			}
			continue
		}
		if token == "[" && tokensAdded > 0 && c.isLeafList(currentPath) {
			inBracket = true
			continue
		}

		if isLast && !endsWithSpace {
			// Partial match on this token.
			// Check if we're at a list that needs a key — show existing keys.
			if c.isListNeedingKey(currentPath) {
				return c.listKeyCompletions(currentPath[len(currentPath)-1], token, currentPath[:len(currentPath)-1])
			}
			return c.matchChildren(currentPath, token)
		}

		// Navigate deeper (token is either a schema child or a list key value).
		// If the current path ends at a list needing a key, validate the token as a key value.
		if tokensAdded > 0 && c.isListNeedingKey(currentPath) {
			listPath := make([]string, len(currentPath))
			copy(listPath, currentPath)
			keyEntry := c.getListKeyEntry(listPath)
			// Only a new key is judged: a stored key is read back unjudged,
			// as the lookup walk reads it, so an entry the tree holds is
			// always navigable.
			if keyEntry != nil && !c.holdsListKey(listPath, token) && c.keyRefusal(listPath, token) != nil {
				listName := currentPath[len(currentPath)-1]
				hint := c.TypeHint(keyEntry.Type)
				return []Completion{{
					Text: token,
					ShortHelp: func() string {
						var tb textbuf.Buffer
						return tb.Str("invalid ").Str(listName).Str(" key (expected ").Str(hint).Byte(')').String()
					}(),
					Type: "error",
				}}
			}
		}
		currentPath = append(currentPath, token)
		tokensAdded++
	}

	// If we ended with space, show next level.
	// Only show list key completions if the user navigated here via tokens.
	// When the context path itself ends at a list (tokensAdded == 0),
	// show schema children instead -- the user is already in that context.
	if c.isListNeedingKey(currentPath) && len(currentPath) > 0 && tokensAdded > 0 {
		listName := currentPath[len(currentPath)-1]
		parentPath := currentPath[:len(currentPath)-1]
		return c.listKeyCompletions(listName, "", parentPath)
	}
	return c.matchChildren(currentPath, "")
}

// isLeafList reports whether path names a leaf-list.
func (c *Completer) isLeafList(path []string) bool {
	entry := c.getEntry(path)
	return entry != nil && entry.IsLeafList()
}

// isListNeedingKey returns true if the path ends at a list element (not a key value).
// Path ["bgp", "peer"] → true (peer is a list, needs a key).
// Path ["bgp", "peer", "1.1.1.1"] → false (1.1.1.1 is a key, we're inside the entry).
func (c *Completer) isListNeedingKey(path []string) bool {
	if len(path) == 0 {
		return false
	}
	entry := c.getEntry(path)
	if !entry.IsList() {
		return false
	}
	// Check if the last element is a schema child name (list name) or a key value.
	// If the parent's schema has the last element as a child, it's the list name itself.
	// Exception: if the parent is a list and the last element matches its key leaf,
	// the element is a key value (e.g., "peer name" where "name" is peer's key leaf).
	lastName := path[len(path)-1]
	parentEntry := c.getEntry(path[:len(path)-1])
	if parentEntry != nil {
		if parentEntry.Child(lastName) != nil {
			// If parent is a list and lastName is its key leaf, it's a key value, not the list name.
			if parentEntry.IsList() && parentEntry.List.Key == lastName {
				return false
			}
			return true // Last element IS the list name → needs a key
		}
	}
	return false // Last element is a key value → inside the entry
}

// completeEditPath completes paths for edit command.
func (c *completion) completeEditPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	// For edit, we're looking for lists and containers
	if len(tokens) == 0 || (len(tokens) == 1 && !endsWithSpace) {
		prefix := ""
		if len(tokens) == 1 {
			prefix = tokens[0]
		}
		return c.matchEditTargets(contextPath, prefix)
	}

	// After first token (list name), show existing keys
	if len(tokens) == 1 && endsWithSpace {
		listPath := append(append([]string{}, contextPath...), tokens[0])
		if c.isList(listPath) {
			return c.listKeyCompletions(tokens[0], "", contextPath)
		}
	}

	// Partial match on list key
	if len(tokens) == 2 && !endsWithSpace {
		listPath := append(append([]string{}, contextPath...), tokens[0])
		if c.isList(listPath) {
			return c.listKeyCompletions(tokens[0], tokens[1], contextPath)
		}
	}

	// A multi-leaf-key address continues after its first value with
	// `name value` pairs: offer the key leaf names not given yet.
	if len(tokens) >= 2 {
		listPath := append(append([]string{}, contextPath...), tokens[0])
		if listEntry := c.getEntry(listPath); listEntry != nil && listEntry.IsList() {
			if keyLeaves := strings.Fields(listEntry.List.Key); len(keyLeaves) > 1 {
				return keyLeafNameCompletions(keyLeaves[1:], tokens[2:], endsWithSpace)
			}
		}
	}

	return nil
}

// keyLeafNameCompletions offers the names of the key leaves an entry
// address has not given yet, after its first value. pairs are the tokens
// typed after the first value. Where a key leaf value is due next, it offers
// nothing: the value is the operator's.
func keyLeafNameCompletions(otherKeyLeaves, pairs []string, endsWithSpace bool) []Completion {
	prefix := ""
	given := pairs
	if !endsWithSpace {
		if len(pairs) == 0 {
			return nil
		}
		prefix = pairs[len(pairs)-1]
		given = pairs[:len(pairs)-1]
	}
	if len(given)%2 == 1 {
		return nil // A key leaf name was typed: its value is due.
	}
	named := make(map[string]bool, len(given)/2)
	for i := 0; i < len(given); i += 2 {
		named[given[i]] = true
	}
	var completions []Completion
	for _, leaf := range otherKeyLeaves {
		if named[leaf] || !strings.HasPrefix(leaf, prefix) {
			continue
		}
		completions = append(completions, Completion{
			Text:      leaf,
			ShortHelp: "key leaf",
			Type:      completionKeyword,
		})
	}
	return completions
}

const (
	helpListEditingSessions = "List the editing sessions with pending changes"
	helpPipeOutputFilters   = "Pipe output through filters"
	typeNameBool            = "bool"
	typeNameBoolean         = "boolean"
)

// completeShowPath completes paths for show command (content display).
func (c *completion) completeShowPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	// Check for pipe: find the last "|" and complete pipe filters after it.
	pipeIdx := -1
	for i, t := range tokens {
		if t == "|" {
			pipeIdx = i
		}
	}
	if pipeIdx >= 0 {
		return completePipeFilter(showPipeFilters, tokens[pipeIdx+1:], endsWithSpace)
	}

	if len(tokens) == 0 || (len(tokens) == 1 && !endsWithSpace) {
		prefix := ""
		if len(tokens) == 1 {
			prefix = tokens[0]
		}
		// Offer schema children (peer, rib, etc.), the sessions listing and pipe.
		completions := c.matchEditTargets(contextPath, prefix)
		completions = append(completions, filterCompletions([]Completion{
			{Text: cmdSessions, ShortHelp: helpListEditingSessions, Type: completionKeyword},
		}, prefix)...)
		if prefix == "" || prefix == "|" {
			completions = append(completions, Completion{Text: "|", ShortHelp: helpPipeOutputFilters, Type: completionKeyword})
		}
		return completions
	}

	prefix := ""
	if !endsWithSpace {
		prefix = tokens[len(tokens)-1]
		tokens = tokens[:len(tokens)-1]
	}
	path := append(append([]string{}, contextPath...), tokens...)
	if c.isListNeedingKey(path) {
		return c.listKeyCompletions(path[len(path)-1], prefix, path[:len(path)-1])
	}
	return c.matchEditTargets(path, prefix)
}

// optionSubcommands are completions offered when typing "option ".
var optionSubcommands = editorOptionCompletions()

func editorOptionCompletions() []Completion {
	options := contract.EditorOptions()
	choices := make([]Completion, 0, len(options))
	for _, option := range options {
		choices = append(choices, Completion{Text: option.Name, ShortHelp: option.Help, Type: completionKeyword})
	}
	return choices
}

// completeOptionPath completes paths for option command (display settings).
func (c *Completer) completeOptionPath(tokens, _ []string, endsWithSpace bool) []Completion {
	if len(tokens) == 0 || (len(tokens) == 1 && !endsWithSpace) {
		prefix := ""
		if len(tokens) == 1 {
			prefix = tokens[0]
		}
		return filterCompletions(optionSubcommands, prefix)
	}

	if len(tokens) == 1 && endsWithSpace {
		for _, option := range contract.EditorOptions() {
			if option.Name != tokens[0] {
				continue
			}
			var choices []Completion
			for _, value := range option.Values {
				if value != "" {
					choices = append(choices, Completion{Text: value, ShortHelp: option.Help, Type: completionKeyword})
				}
			}
			return choices
		}
	}

	return nil
}

// textPipeFilters are basic text filters available to any piped command.
var textPipeFilters = []Completion{
	{Text: cmdMatch, ShortHelp: "Filter lines matching pattern", Type: completionKeyword},
	{Text: cmdHead, ShortHelp: "Show first N lines", Type: completionKeyword},
	{Text: cmdTail, ShortHelp: "Show last N lines", Type: completionKeyword},
}

// showPipeFilters extend text filters with show-specific pipes.
var showPipeFilters = append([]Completion{
	{Text: cmdBlame, ShortHelp: "Annotate with authorship", Type: completionKeyword},
	{Text: cmdChanges, ShortHelp: "Pending changes", Type: completionKeyword},
	{Text: cmdCompare, ShortHelp: "Diff against baseline", Type: completionKeyword},
	{Text: cmdErrors, ShortHelp: "Validation issues", Type: completionKeyword},
	{Text: cmdFormat, ShortHelp: "Output format (tree or config)", Type: completionKeyword},
	{Text: cmdHistory, ShortHelp: "Rollback revisions", Type: completionKeyword},
	{Text: cmdImplied, ShortHelp: "Include implied endpoints, wiring and filters", Type: completionKeyword},
	{Text: cmdActive, ShortHelp: "Show only active nodes (hide inactive)", Type: completionKeyword},
	{Text: cmdInactive, ShortHelp: "Show only inactive nodes", Type: completionKeyword},
}, textPipeFilters...)

// completePipeFilter completes pipe filter names and their arguments.
// The available filters list is passed in so each command can offer different pipes.
func completePipeFilter(available []Completion, tokens []string, endsWithSpace bool) []Completion {
	// No tokens after pipe or partial filter name: suggest filter names.
	if len(tokens) == 0 || (len(tokens) == 1 && !endsWithSpace) {
		prefix := ""
		if len(tokens) == 1 {
			prefix = tokens[0]
		}
		return filterCompletions(available, prefix)
	}

	// After a filter name, suggest arguments.
	filter := tokens[len(tokens)-1]
	if !endsWithSpace {
		if len(tokens) < 2 {
			return nil
		}

		filter = tokens[len(tokens)-2]
	}

	switch filter {
	case cmdFormat:
		prefix := ""
		if !endsWithSpace && len(tokens) >= 2 {
			prefix = tokens[len(tokens)-1]
		}
		return filterCompletions([]Completion{
			{Text: fmtTree, ShortHelp: "Hierarchical tree format", Type: completionKeyword},
			{Text: fmtConfig, ShortHelp: "Flat set-command format", Type: completionKeyword},
		}, prefix)
	case cmdCompare:
		prefix := ""
		if !endsWithSpace && len(tokens) >= 2 {
			prefix = tokens[len(tokens)-1]
		}
		return filterCompletions([]Completion{
			{Text: "committed", ShortHelp: "Compare with committed config", Type: completionKeyword},
			{Text: "saved", ShortHelp: "Compare with saved draft", Type: completionKeyword},
			{Text: "rollback", ShortHelp: "Compare with rollback N", Type: completionKeyword},
		}, prefix)
	case cmdChanges:
		prefix := ""
		if !endsWithSpace && len(tokens) >= 2 {
			prefix = tokens[len(tokens)-1]
		}
		return filterCompletions([]Completion{
			{Text: cmdAll, ShortHelp: "All sessions' pending changes", Type: completionKeyword},
		}, prefix)
	}

	return nil
}

// completeDiscardPath completes the discard command: its keywords and the YANG
// paths. The same words follow `force`, but for `force` itself.
func (c *completion) completeDiscardPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	complete := len(tokens) // The words that are typed to their end.
	prefix := ""
	if complete != 0 && !endsWithSpace {
		complete--
		prefix = tokens[complete]
	}
	forced := complete != 0 && tokens[0] == contract.DiscardForce
	if forced {
		tokens = tokens[1:]
		complete--
	}
	if complete == 0 {
		keywords := contract.DiscardKeywords(forced)
		words := make([]Completion, 0, len(keywords))
		for _, keyword := range keywords {
			words = append(words, Completion{Text: keyword.Word, ShortHelp: keyword.Help, Type: completionKeyword})
		}
		return append(filterCompletions(words, prefix), c.completeSetPath(tokens, contextPath, endsWithSpace)...)
	}
	if tokens[0] != contract.DiscardSaved {
		return c.completeSetPath(tokens, contextPath, endsWithSpace)
	}
	if complete != 1 {
		return nil
	}
	return filterCompletions([]Completion{
		{Text: cmdAll, ShortHelp: "Remove what every user saved", Type: completionKeyword},
	}, prefix)
}

// completeResume completes `resume session all`: the `session` keyword, then
// `all`. A session id is typed as `show sessions` lists it.
func completeResume(tokens []string, endsWithSpace bool) []Completion {
	// The word being completed: the last token while it is still typed, an
	// empty word after a space.
	typed := len(tokens)
	prefix := ""
	if !endsWithSpace {
		if typed > 0 {
			typed--
			prefix = tokens[typed]
		}
	}
	switch typed {
	case 0:
		return filterCompletions([]Completion{
			{Text: cmdSession, ShortHelp: "Take over an earlier session's pending changes", Type: completionKeyword},
		}, prefix)
	case 1:
		if tokens[0] != cmdSession {
			return nil
		}
		return filterCompletions([]Completion{
			{Text: cmdAll, ShortHelp: "Take over every earlier session of your account", Type: completionKeyword},
		}, prefix)
	}
	return nil
}

// completeCommit completes the commit grammar from contract.CommitSubcommands:
// a subcommand first, then `force` once the subcommand and its seconds are
// complete, for the subcommands force may follow.
func completeCommit(tokens []string, endsWithSpace bool) []Completion {
	subs := contract.CommitSubcommands()
	if len(tokens) == 0 || (len(tokens) == 1 && !endsWithSpace) {
		prefix := ""
		if len(tokens) == 1 {
			prefix = tokens[0]
		}
		all := make([]Completion, 0, len(subs))
		for _, sub := range subs {
			all = append(all, Completion{Text: sub.Keyword, ShortHelp: sub.Help, Type: completionKeyword})
		}
		return filterCompletions(all, prefix)
	}
	idx := slices.IndexFunc(subs, func(s contract.CommitSubcommand) bool { return s.Keyword == tokens[0] })
	if idx < 0 {
		return nil
	}
	sub := subs[idx]
	if !sub.Forceable {
		return nil
	}
	// The tokens a complete subcommand holds: its keyword, and its seconds.
	complete := 1
	if sub.TakesSeconds {
		complete = 2
	}
	var prefix string
	switch {
	case len(tokens) == complete && endsWithSpace:
		prefix = ""
	case len(tokens) == complete+1 && !endsWithSpace:
		prefix = tokens[complete]
	default:
		return nil
	}
	return filterCompletions([]Completion{
		{Text: contract.CommitForce, ShortHelp: "Override validation warnings and conflicts", Type: completionKeyword},
	}, prefix)
}

// holdsListKey reports whether the call's tree holds an entry of the list at
// listPath that token names: by its key's first value, or by the positional
// id (#N) listKeyCompletions offers for an unnamed entry.
func (c *completion) holdsListKey(listPath []string, token string) bool {
	if c.tree == nil {
		return false
	}
	tree := c.navigateTreeToPath(listPath[:len(listPath)-1])
	if tree == nil {
		return false
	}
	var keyLeaves []string
	if listEntry := c.getEntry(listPath); listEntry != nil {
		keyLeaves = strings.Fields(listEntry.List.Key)
	}
	for i, entry := range tree.GetListOrdered(listPath[len(listPath)-1]) {
		if tree.ListEntryKey(listPath[len(listPath)-1], entry.Key) == config.KeyDefault {
			if token == textbuf.StrInt("#", int64(i+1)) {
				return true
			}
			continue
		}
		if config.ListKeyFirstValue(keyLeaves, entry.Key) == token {
			return true
		}
	}
	return false
}

// listKeyCompletions returns completions for list keys.
// contextPath is used to navigate to the correct container in the config tree.
// Single-entry lists return nil (auto-selected, no key needed) unless the key's
// vocabulary (enumeration, reference, or registered suggestions) still offers an
// unused key.
// Multi-entry lists show positional IDs (#1, #2, ...) instead of raw keys.
// A list keyed by an enumeration, a reference, or a leaf with registered
// suggestions also offers the keys the operator has not created yet, after
// wildcard `*` and existing entries.
func (c *completion) listKeyCompletions(listName, prefix string, contextPath []string) []Completion {
	// Count existing entries to decide behavior
	var entryCount int
	var orderedEntries []struct {
		Key   string
		Value *config.Tree
	}
	// listTree holds the list: it is set whenever orderedEntries holds an
	// entry, and answers the key each entry was written under.
	var listTree *config.Tree
	if c.tree != nil {
		listTree = c.navigateTreeToPath(contextPath)
		if listTree != nil {
			orderedEntries = listTree.GetListOrdered(listName)
			entryCount = len(orderedEntries)
		}
	}

	listPath := append(append([]string{}, contextPath...), listName)
	keyEntry := c.getListKeyEntry(listPath)
	// A multi-leaf-key list is completed one token at a time: its entries
	// are offered by their first values, each once, and the key leaf names
	// that follow come from the entry's children.
	var keyLeaves []string
	if listEntry := c.getEntry(listPath); listEntry != nil {
		keyLeaves = strings.Fields(listEntry.List.Key)
	}
	taken := make(map[string]bool, entryCount)
	for _, entry := range orderedEntries {
		taken[config.ListKeyFirstValue(keyLeaves, entry.Key)] = true
	}
	vocabulary := enumKeyVocabulary(keyEntry, c.enumValueSummaries(keyEntry), taken)
	vocabulary = append(vocabulary, c.referenceKeyVocabulary(listPath, keyEntry, keyLeaves, taken)...)
	vocabulary = append(vocabulary, c.suggestionKeyVocabulary(keyEntry, keyLeaves, taken)...)

	// Single entry with no prefix — auto-select, no key needed.
	// A list whose vocabulary still has an unused key is the exception: there
	// is a second key to create, so auto-selecting the one that exists hides it.
	if entryCount == 1 && prefix == "" && len(vocabulary) == 0 {
		return nil
	}

	var completions []Completion

	// Add wildcard template option
	if prefix == "" || prefix == "*" {
		completions = append(completions, Completion{
			Text:      "*",
			ShortHelp: "Template for all entries",
			Type:      completionListKey,
		})
	}

	// Multiple entries — show actual keys for named entries, #N for unnamed
	offered := make(map[string]bool, entryCount)
	for i, entry := range orderedEntries {
		if listTree.ListEntryKey(listName, entry.Key) == config.KeyDefault {
			// Unnamed entry — show as positional ID
			id := textbuf.StrInt("#", int64(i+1))
			if prefix == "" || strings.HasPrefix(id, prefix) {
				completions = append(completions, Completion{
					Text:      id,
					ShortHelp: listName,
					Type:      completionListKey,
				})
			}
		} else if first := config.ListKeyFirstValue(keyLeaves, entry.Key); !offered[first] && (prefix == "" || strings.HasPrefix(first, prefix)) {
			// Named entry — show actual key (its first value for a multi-leaf key)
			offered[first] = true
			completions = append(completions, Completion{
				Text:      first,
				ShortHelp: listName,
				Type:      completionListKey,
			})
		}
	}

	// The keys the schema allows or suggests and the config does not hold yet.
	// They come after the existing entries, so what is configured stays at the top.
	for _, option := range vocabulary {
		if prefix != "" && !strings.HasPrefix(option.name, prefix) {
			continue
		}
		completions = append(completions, Completion{
			Text:      option.name,
			ShortHelp: option.help,
			Type:      completionListKey,
			Suggested: option.suggested,
		})
	}

	if prefix == "" && entryCount == 0 && len(vocabulary) == 0 {
		// No entries, nothing typed and no vocabulary to offer — show a
		// placeholder hint (display-only, not applicable).
		var tb textbuf.Buffer
		completions = append(completions, Completion{
			Text:      valuePlaceholder,
			ShortHelp: tb.Str("New ").Str(listName).Str(" key").String(),
			Type:      completionHint,
		})
	} else if prefix != "" && len(completions) == 0 {
		// User typed a value that doesn't match any existing key —
		// validate against YANG key type before offering as completion.
		var tb textbuf.Buffer
		if keyEntry == nil || c.keyRefusal(listPath, prefix) == nil {
			completions = append(completions, Completion{
				Text:      prefix,
				ShortHelp: tb.Str("New ").Str(listName).Str(" key").String(),
				Type:      completionListKey,
			})
		} else {
			hint := c.TypeHint(keyEntry.Type)
			completions = append(completions, Completion{
				Text:      prefix,
				ShortHelp: tb.Reset().Str("invalid ").Str(listName).Str(" key (expected ").Str(hint).Byte(')').String(),
				Type:      "warning",
			})
		}
	}

	return completions
}

// enumKeyOption is one key a list's key leaf vocabulary (enumeration,
// reference, or registered suggestions) can still take, with its help text.
type enumKeyOption struct {
	name      string
	help      string
	suggested bool
}

// enumKeyVocabulary returns the enum values keyEntry allows and taken does not
// already hold, sorted by name, which is the order EnumType.Names gives and the
// order every other value completion in this file uses. It returns nil for
// any key that is not an enumeration.
//
// help is the summary each value declares (enumValueSummaries); a value the
// map does not name comes back with no help rather than with the wrong help.
func enumKeyVocabulary(keyEntry *model.Node, help map[string]string, taken map[string]bool) []enumKeyOption {
	if keyEntry == nil {
		return nil
	}
	if keyEntry.Type == nil {
		return nil
	}
	if keyEntry.Type.Kind != model.TypeEnumeration {
		return nil
	}
	names := yang.EnumValueNames(keyEntry)
	if len(names) == 0 {
		return nil
	}
	options := make([]enumKeyOption, 0, len(names))
	for _, name := range names {
		if taken[name] {
			continue
		}
		options = append(options, enumKeyOption{name: name, help: help[name]})
	}
	return options
}

// referenceKeyVocabulary answers the keys a list whose single key leaf is a
// reference leaf (a leafref, or a ze:reference source) may still take: the
// names the reference walk offers for a new entry, less those taken. It is
// the list-key form of referenceCompletions, so a key such as a
// delegated-prefix source completes the names commit accepts before the entry
// exists. A list with a multi-leaf key, or whose key is no reference, has none.
func (c *completion) referenceKeyVocabulary(listPath []string, keyEntry *model.Node, keyLeaves []string, taken map[string]bool) []enumKeyOption {
	if len(keyLeaves) != 1 {
		return nil
	}
	if !yang.IsReferenceLeaf(keyEntry) {
		return nil
	}
	leafPath, ok := c.referenceDataPath(listPath)
	// refuse-by-default: guards listKeyCompletions -- a list path the schema does not describe offers no key, and the existing entries still speak
	if !ok {
		return nil
	}
	// A new entry has no key yet: the empty address reads as an empty entry,
	// from which the walk resolves the key leaf's reference.
	leafPath = append(leafPath, "", keyLeaves[0])
	root, leafPath, ok := c.data(leafPath)
	// refuse-by-default: guards listKeyCompletions -- without the active configuration no name is known to be one commit accepts, and the existing entries still speak
	if !ok {
		return nil
	}
	var options []enumKeyOption
	for _, name := range yang.NewValidator(c.schema).ReferenceInstances(root, leafPath) {
		if taken[name] {
			continue
		}
		options = append(options, enumKeyOption{name: name, help: "configured " + keyEntry.Name})
	}
	return options
}

// suggestionKeyVocabulary answers the keys a list whose single key leaf
// declares ze:validate suggestions (RegisterSuggestion / CompleteFn) may still
// take, omitting keys already present in taken and deduplicating across piped
// validators. Suggestions keep the declaration order returned by CompleteFn and
// refuse nothing: any other valid key remains accepted by listKeyCompletions.
func (c *completion) suggestionKeyVocabulary(keyEntry *model.Node, keyLeaves []string, taken map[string]bool) []enumKeyOption {
	if len(keyLeaves) != 1 {
		return nil
	}
	if keyEntry == nil {
		return nil
	}
	if c.registry == nil {
		return nil
	}
	arg := yang.GetValidateExtension(keyEntry)
	if arg == "" {
		return nil
	}

	var options []enumKeyOption
	seen := make(map[string]bool)
	for _, name := range yang.SplitValidatorNames(arg) {
		cv := c.registry.Get(name)
		if cv == nil {
			continue
		}
		if cv.CompleteFn == nil {
			continue
		}
		for _, v := range cv.CompleteFn() {
			if taken[v] {
				continue
			}
			if seen[v] {
				continue
			}
			seen[v] = true
			var comment string
			if cv.DescribeFn != nil {
				comment = cv.DescribeFn(v)
			}
			options = append(options, enumKeyOption{
				name:      v,
				help:      comment,
				suggested: comment != "",
			})
		}
	}
	return options
}

// enumValueSummaries answers the ze:help summary each value of entry's
// enumeration declares, resolved once per entry through
// yang.EnumValueSummaries and then served from the cache. A value that
// declares none is absent from the map, so the row it renders carries an
// empty summary: nothing stands in for a declaration the author did not
// write. Safe for concurrent use.
func (c *Completer) enumValueSummaries(entry *model.Node) map[string]string {
	c.enumSummariesMu.Lock()
	defer c.enumSummariesMu.Unlock()

	if summaries, held := c.enumSummaries[entry]; held {
		return summaries
	}
	if c.enumSummaries == nil {
		c.enumSummaries = make(map[*model.Node]map[string]string)
	}
	summaries := yang.EnumValueSummaries(entry)
	c.enumSummaries[entry] = summaries
	return summaries
}

// navigateTreeToPath walks the config tree along a context path,
// handling both containers and list entries using the YANG schema
// to distinguish list keys from child names.
func (c *completion) navigateTreeToPath(contextPath []string) *config.Tree {
	tree := c.tree
	if tree == nil {
		return nil
	}

	if len(contextPath) == 0 {
		return tree
	}

	// Find the module that owns the first path element
	entry := c.findModuleEntry(contextPath[0])
	if entry == nil {
		return nil
	}

	for i := 0; i < len(contextPath); i++ {
		var part string
		if i == 0 {
			// First element already resolved to entry
			part = contextPath[0]
		} else {
			part = contextPath[i]
			children := effectiveChildren(entry)
			child, ok := children[part]
			if !ok {
				return nil
			}
			entry = child
		}

		// If this is a list, next path element is the key value
		if entry.IsList() && i+1 < len(contextPath) {
			if listRestStartsWithKey(entry, contextPath[i+1:]) {
				// Next element opens the entry address: navigate into the
				// list entry. A multi-leaf address is matched as typed, so
				// one that spells a key leaf at its default, or out of YANG
				// order, finds no entry and completes nothing below it.
				span := config.ListAddressSpan(strings.Fields(entry.List.Key), contextPath[i+1:], func(string) bool { return false })
				entries := tree.GetList(part)
				if entries == nil {
					return nil
				}
				entryTree, ok := entries[strings.Join(contextPath[i+1:i+1+span], " ")]
				if !ok {
					return nil
				}
				tree = entryTree
				i += span // skip the entry address
				continue
			}
		}

		// Container navigation
		container := tree.GetContainer(part)
		if container == nil {
			return nil
		}

		tree = container
	}

	return tree
}

// matchChildren returns completions for children at path matching prefix.
func (c *completion) matchChildren(path []string, prefix string) []Completion {
	entry := c.getEntry(path)
	if entry == nil {
		return nil
	}

	// If this is a leaf, show value hints
	// Leaves yield values and other nodes yield paths.
	//exhaustive:ignore
	switch entry.Kind {
	case model.NodeLeaf, model.NodeLeafList:
		return c.valueCompletions(path, entry, prefix)
	}

	// Get children, excluding list key when inside an entry (key already set as identifier).
	// When AT the list level (no key provided yet), show the key so users can set it.
	var completions []Completion
	children := c.getSortedChildren(entry)
	skipKey := entry.IsList() && !c.isListNeedingKey(path)

	for _, name := range children {
		if skipKey && entry.List.Key == name {
			continue // Skip list key — already set as the identifier
		}
		if prefix == "" || strings.HasPrefix(name, prefix) {
			child := effectiveChild(entry, name)
			if !c.backendAllowed(child) {
				continue
			}
			completions = append(completions, Completion{
				Text:        name,
				ShortHelp:   c.entryShortHelp(child),
				Description: entryDescription(child),
				Type:        completionKeyword,
			})
		}
	}

	return completions
}

// matchEditTargets returns completions for show/edit targets.
// Includes containers, lists, and leaves — anything that can be shown or navigated.
func (c *completion) matchEditTargets(path []string, prefix string) []Completion {
	entry := c.getEntry(path)
	if entry == nil {
		return nil
	}

	var completions []Completion
	children := c.getSortedChildren(entry)

	for _, name := range children {
		if prefix == "" || strings.HasPrefix(name, prefix) {
			child := effectiveChild(entry, name)
			if !c.backendAllowed(child) {
				continue
			}
			completions = append(completions, Completion{
				Text:        name,
				ShortHelp:   c.entryShortHelp(child),
				Description: entryDescription(child),
				Type:        completionKeyword,
			})
		}
	}

	return completions
}

// backendAllowed returns true if the YANG entry should be shown given active backends.
// No ze:backend annotation means unrestricted (always shown).
func (c *completion) backendAllowed(entry *model.Node) bool {
	be := yang.GetBackendExtension(entry)
	if be == nil || c.backends == nil {
		return true
	}
	for _, allowed := range be {
		for _, active := range c.backends {
			if allowed == active {
				return true
			}
		}
	}
	return false
}

// valueCompletions returns completions for the value of the leaf at path,
// whose schema node is entry.
func (c *completion) valueCompletions(path []string, entry *model.Node, prefix string) []Completion {
	if entry.Type == nil {
		return []Completion{{Text: "<" + typeHintAny + ">", ShortHelp: typeHintAny, Type: completionHint}}
	}

	// A reference leaf (a leafref, or a ze:reference source) offers the
	// entries the candidate tree configures that it may name, which are the
	// values commit accepts. With none configured, it falls through to the
	// type hint, so the operator still learns what the leaf takes.
	if completions := c.referenceCompletions(path, entry, prefix); len(completions) > 0 {
		return completions
	}

	// Check ze:validate extension for CompleteFn-based completions.
	// CompleteFn takes priority over enum because it provides runtime-determined
	// values (e.g., registered address families, event types). If a developer
	// sets ze:validate on an enum leaf, they want dynamic completion.
	if completions := c.validateCompletions(entry, prefix); len(completions) > 0 {
		return completions
	}

	// Handle booleans
	if entry.Type.Kind == model.TypeBoolean {
		return filterCompletions([]Completion{
			{Text: boolTrue, ShortHelp: "Enable", Type: completionValue},
			{Text: boolFalse, ShortHelp: "Disable", Type: completionValue},
		}, prefix)
	}

	// Handle enums (static YANG values, used when no ze:validate is present):
	// an enumeration leaf's own values and every enumeration member of a
	// union, through the one reader every surface shares. The row's summary is
	// the ze:help the value itself declares. A union whose enumeration values
	// none match the prefix falls through to the type hint, because its other
	// members still accept a value; an enumeration leaf accepts nothing else.
	if names := yang.EnumValueNames(entry); len(names) > 0 {
		summaries := c.enumValueSummaries(entry)
		var completions []Completion
		for _, name := range names {
			if prefix == "" || strings.HasPrefix(name, prefix) {
				completions = append(completions, Completion{
					Text:      name,
					ShortHelp: summaries[name],
					Type:      completionValue,
				})
			}
		}
		switch {
		case len(completions) > 0, entry.Type.Kind == model.TypeEnumeration:
			return completions
		}
	}

	// Type hint based on YANG type — hint-only, not applicable by Tab
	hint := c.TypeHint(entry.Type)
	var tb textbuf.Buffer
	return []Completion{{Text: tb.Byte('<').Str(hint).Byte('>').String(), ShortHelp: tb.Reset().Str(hint).Str(" value").String(), Type: completionHint}}
}

// referenceCompletions returns the configured entries the reference leaf at
// path may name, matching prefix: the answer of Validator.ReferenceInstances,
// the walk commit validation checks the value with, over the active
// configuration data answers for the leaf's position. It answers nil for a
// leaf that is no reference.
func (c *completion) referenceCompletions(path []string, entry *model.Node, prefix string) []Completion {
	if !yang.IsReferenceLeaf(entry) {
		return nil
	}
	leafPath, ok := c.referenceDataPath(path)
	// refuse-by-default: guards valueCompletions -- a path the schema does not describe names no instance, and the empty answer lets the type hint speak
	if !ok {
		return nil
	}
	root, leafPath, ok := c.data(leafPath)
	// refuse-by-default: guards valueCompletions -- without the active configuration no name is known to be one commit accepts, and the type hint speaks
	if !ok {
		return nil
	}
	var completions []Completion
	for _, name := range yang.NewValidator(c.schema).ReferenceInstances(root, leafPath) {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		completions = append(completions, Completion{Text: name, ShortHelp: "configured " + entry.Name, Type: completionValue})
	}
	return completions
}

// data answers the configuration the reference walk reads for the leaf at
// leafPath, lowered as Tree.ToPluginMap lowers it, and leafPath as that
// configuration addresses the leaf. A call with no tree answers an empty
// tree, in which a ze:reference source may still find names. It answers
// false when the schema the pruning needs cannot be built.
//
// That configuration is the active one (PruneInactive on a clone), because
// commit judges a reference against it (ConfigValidator.sectionErrors): a
// name only a deactivated entry holds is one commit refuses. Pruning also
// re-keys an active entry written beside a deactivated one to the key as
// written: the candidate stores it under a generated key ("fast#1"), a name
// the operator never wrote that every source reading map keys would
// otherwise offer.
//
// The blocks enclosing the leaf stay in that configuration, made active
// first (activateLeafBlocks): Tab inside a deactivated block offers what its
// references name once the block is active again, as a relative reference
// (`../slot/id`) reads the block's own entries, rather than reading the
// position as absent and showing only the type hint. leafPath is rewritten
// to the keys the pruning stored those blocks under, so a typed path that
// carries a repeat's generated key still reaches its entry.
func (c *completion) data(leafPath []string) (map[string]any, []string, bool) {
	if c.tree == nil {
		return map[string]any{}, leafPath, true
	}
	schema, err := c.valueSchema()
	if err != nil {
		return nil, nil, false
	}
	view := c.tree.Clone()
	blocks := activateLeafBlocks(view, leafPath)
	config.PruneInactive(view, schema)
	addressed := slices.Clone(leafPath)
	for _, block := range blocks {
		for key, entry := range block.owner.GetList(block.list) {
			if entry == block.entry {
				addressed[block.at] = key
				break
			}
		}
	}
	return view.ToPluginMap(), addressed, true
}

// leafBlock is one list entry enclosing a completed leaf: the entry, the
// tree holding its list, the list's name, and the index of the entry's key
// in the leaf's data path.
type leafBlock struct {
	owner *config.Tree
	list  string
	at    int
	entry *config.Tree
}

// activateLeafBlocks marks active, in tree, every container and list entry
// leafPath descends through, and answers those list entries. An entry it
// activates displaces its repeats (yieldRepeats), so pruning keeps it and
// stores it under the key it was written with. It stops at the first node of
// the path tree does not hold. tree MUST be a clone the caller owns.
func activateLeafBlocks(tree *config.Tree, leafPath []string) []leafBlock {
	var blocks []leafBlock
	node := tree
	for i := 0; i < len(leafPath)-1; i++ {
		name := leafPath[i]
		if sub := node.GetContainer(name); sub != nil {
			sub.SetInactive(false)
			node = sub
			continue
		}
		// No container: a list, whose entry's key follows its name, or a node
		// the tree lacks, whose nil list holds no entry and ends the walk.
		i++
		entry, held := node.GetList(name)[leafPath[i]]
		if !held {
			return blocks
		}
		if entry.IsInactive() {
			entry.SetInactive(false)
			yieldRepeats(node, name, leafPath[i])
		}
		blocks = append(blocks, leafBlock{owner: node, list: name, at: i, entry: entry})
		node = entry
	}
	return blocks
}

// yieldRepeats marks inactive every entry of list in owner, other than the
// one stored under storageKey, written under that entry's key. The view then
// holds one entry under that key, the one the cursor is in, and pruning
// stores it under the key as written: a repeat left active beside it would
// keep a generated key ("p1#1") that a reference to the list would offer.
// For most lists this is also the only configuration commit can reach once
// the entry is active, since the parser refuses two active entries under one
// key.
func yieldRepeats(owner *config.Tree, list, storageKey string) {
	written := owner.ListEntryKey(list, storageKey)
	for key, repeat := range owner.GetList(list) {
		if key == storageKey {
			continue
		}
		if owner.ListEntryKey(list, key) != written {
			continue
		}
		repeat.SetInactive(true)
	}
}

// referenceDataPath converts a completion path, whose multi-leaf list entry
// address spans several tokens, to the data path ReferenceInstances takes,
// where each list entry address is one element: the map key the tree stores
// the entry under. It navigates as getEntry does, and answers false for a
// path the schema does not describe.
func (c *Completer) referenceDataPath(path []string) ([]string, bool) {
	if len(path) == 0 {
		return nil, false
	}
	entry := c.findModuleEntry(path[0])
	if entry == nil {
		return nil, false
	}
	out := []string{path[0]}
	for i := 1; i < len(path); i++ {
		child, ok := effectiveChildren(entry)[path[i]]
		if !ok {
			return nil, false
		}
		entry = child
		out = append(out, path[i])
		if !entry.IsList() {
			continue
		}
		if i+1 >= len(path) {
			continue // the list name is last: no entry address follows
		}
		if !listRestStartsWithKey(entry, path[i+1:]) {
			continue
		}
		span := config.ListAddressSpan(strings.Fields(entry.List.Key), path[i+1:], func(string) bool { return false })
		out = append(out, strings.Join(path[i+1:i+1+span], " "))
		i += span
	}
	return out, true
}

// validateCompletions returns completions from ze:validate CompleteFn if available.
// Handles pipe-separated validators by unioning their CompleteFn results.
// Returns nil if no validator has a CompleteFn.
func (c *Completer) validateCompletions(entry *model.Node, prefix string) []Completion {
	if c.registry == nil {
		return nil
	}

	arg := yang.GetValidateExtension(entry)
	if arg == "" {
		return nil
	}

	var values []string
	seen := make(map[string]bool)
	// help holds what each value MEANS, taken from the validator that offered
	// it. A value no DescribeFn knows keeps the generic label below.
	help := make(map[string]string)

	for _, name := range yang.SplitValidatorNames(arg) {
		cv := c.registry.Get(name)
		if cv == nil || cv.CompleteFn == nil {
			continue
		}
		for _, v := range cv.CompleteFn() {
			if seen[v] {
				continue
			}
			seen[v] = true
			values = append(values, v)
			if cv.DescribeFn != nil {
				help[v] = cv.DescribeFn(v)
			}
		}
	}

	if len(values) == 0 {
		return nil
	}

	slices.Sort(values)

	var completions []Completion
	for _, v := range values {
		if prefix != "" && !strings.HasPrefix(v, prefix) {
			continue
		}
		comment := help[v]
		description := comment
		if description == "" {
			description = "valid value"
		}
		completions = append(completions, Completion{
			Text:      v,
			ShortHelp: description,
			Type:      completionValue,
			Suggested: comment != "",
		})
	}
	return completions
}

// TypeHint returns a hint string for a YANG type.
func (c *Completer) TypeHint(t *model.Type) string {
	if t == nil {
		return typeHintAny
	}
	// Compact hints cover selected types; other kinds use their type names below.
	//exhaustive:ignore
	switch t.Kind {
	case model.TypeString:
		return "string"
	case model.TypeUint8:
		return "0-255"
	case model.TypeUint16:
		return "0-65535"
	case model.TypeUint32:
		return "0-4294967295"
	case model.TypeBoolean:
		return typeNameBoolean
	case model.TypeEnumeration:
		return "enum"
	}
	// For union types: list member type names for clarity
	if t.Kind == model.TypeUnion && len(t.Union) > 0 {
		names := make([]string, 0, len(t.Union))
		for _, member := range t.Union {
			if member.Name != "" {
				names = append(names, member.Name)
			}
		}
		if len(names) > 0 {
			return textbuf.Join(names, " or ")
		}
	}
	// For typedef and other types: use the YANG type name if available
	if t.Name != "" && t.Name != "union" {
		return t.Name
	}
	return typeHintAny
}

// entryDescription returns the long explanation a YANG entry declares in its
// description statement, and the empty string when it declares none. The text
// is returned whole, newlines included: the ? box is where it is read, and
// nothing on the one-line menu row reads it.
func entryDescription(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	return entry.Description
}

// entryShortHelp returns the one-line summary a YANG entry declares in its
// ze:help extension, which is what the dropdown row and the ? box heading show.
func (c *Completer) entryShortHelp(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	// A ze:help argument can span lines; collapse it to one line for the row.
	desc := textbuf.Join(strings.Fields(yang.GetHelpExtension(entry.Extensions)), " ")
	if entry.Mandatory == model.True && !strings.Contains(desc, "(required)") {
		if desc == "" {
			desc = "required"
		} else {
			var tb textbuf.Buffer
			desc = tb.Str(desc).Str(" (required)").String()
		}
	}
	return desc
}

// confModuleNames returns all loaded YANG config module names (ending in "-conf").
func (c *Completer) confModuleNames() []string {
	if c.schema == nil {
		return nil
	}
	return c.schema.ConfModuleNames()
}

// getEntry returns the YANG entry at the given path.
// Handles list keys by skipping key values (e.g., "peer", "1.1.1.1" → navigate to peer list children).
// Searches all config modules to find the path root.
func (c *Completer) getEntry(path []string) *model.Node {
	if c.schema == nil {
		return nil
	}

	// Empty path: return a virtual root with children from all modules
	if len(path) == 0 {
		return c.mergedRoot()
	}

	// The root can itself be a keyed list. Consume its address before
	// looking up the next child, as validateTokenPath does.
	entry := c.findModuleEntry(path[0])
	for i := 0; i < len(path); i++ {
		if i > 0 {
			entry = effectiveChildren(entry)[path[i]]
		}
		// refuse-by-default: guards isLeafList -- a path the schema does not describe has no node, and every caller reads nil as "offer nothing here"
		if entry == nil {
			return nil
		}

		// If this is a list and there's a next element, check if it opens an entry key.
		if entry.IsList() && i+1 < len(path) {
			if listRestStartsWithKey(entry, path[i+1:]) {
				// Next element opens the entry address: skip it, and a
				// multi-leaf key's `name value` pairs after it.
				i += config.ListAddressSpan(strings.Fields(entry.List.Key), path[i+1:], func(string) bool { return false })
			}
		}
	}

	return entry
}

// mergedRoot collects the top-level nodes of the linked config modules.
func (c *Completer) mergedRoot() *model.Node {
	root := &model.Node{Kind: model.NodeContainer}
	for _, name := range c.confModuleNames() {
		for child := range c.schema.ModuleRoot(name).Children() {
			root.Children = append(root.Children, child.Node())
		}
	}
	if len(root.Children) == 0 {
		return nil
	}
	return root
}

// findModuleEntry finds the sole owner of a top-level schema node. Linked
// augments already share the owner's tree.
func (c *Completer) findModuleEntry(name string) *model.Node {
	for _, modName := range c.confModuleNames() {
		if child := c.schema.ModuleRoot(modName).Child(name).Node(); child != nil {
			return child
		}
	}
	return nil
}

// mergeAugmentedEntries creates a completion view for a name shared between
// schema branches, joining their children and distinct help texts. The shared
// compiled nodes and their slices stay immutable.
func mergeAugmentedEntries(entries []*model.Node) *model.Node {
	if len(entries) == 0 {
		return nil
	}
	if len(entries) == 1 {
		return entries[0]
	}
	groups := make(map[string][]*model.Node)
	for _, e := range entries {
		for _, child := range e.Children {
			groups[child.Name] = append(groups[child.Name], child)
		}
	}
	explanation, joined := mergeDescriptions(entries)
	summary, summarized := mergeHelpExts(entries)
	if len(groups) == 0 && !joined && !summarized {
		return entries[0]
	}
	merged := *entries[0]
	if joined {
		merged.Description = explanation
	}
	if summarized {
		merged.Extensions = summary
	}
	if len(groups) > 0 {
		merged.Children = make([]*model.Node, 0, len(groups))
		for _, name := range slices.Sorted(maps.Keys(groups)) {
			merged.Children = append(merged.Children, mergeAugmentedEntries(groups[name]))
		}
	}
	return &merged
}

// mergeHelpExts answers the extension list a merged entry carries when more
// than one declaration summarizes the node. The bool is false when the first
// entry's own summary already says everything there is to say, so the caller
// keeps the list the loader parsed.
//
// Every distinct summary is kept, in declaration order, joined onto one line:
// entryShortHelp collapses whitespace for the row, so the join needs no
// sentence of its own. The list is written to the merged COPY of the first
// entry, never to the entry the loader parsed, for the reason mergeDescriptions
// gives: that one is shared by every reader of the schema tree.
func mergeHelpExts(entries []*model.Node) ([]model.Extension, bool) {
	var texts []string
	for _, e := range entries {
		text := yang.GetHelpExtension(e.Extensions)
		if text == "" {
			continue
		}
		if slices.Contains(texts, text) {
			continue
		}
		texts = append(texts, text)
	}
	if len(texts) == 0 {
		return nil, false
	}
	// One summary the first entry already carries needs no copy. One it does
	// NOT carry does: it belongs to a later declaration, and answering false
	// here would leave the row with the empty summary of a silent module.
	if len(texts) == 1 && yang.GetHelpExtension(entries[0].Extensions) == texts[0] {
		return nil, false
	}
	var tb textbuf.Buffer
	for i, text := range texts {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(text)
	}
	merged := make([]model.Extension, 0, len(entries[0].Extensions)+1)
	for _, ext := range entries[0].Extensions {
		if yang.IsHelpExtension(ext) {
			continue
		}
		merged = append(merged, ext)
	}
	return append(merged, yang.MakeHelpExtension(tb.String())), true
}

// mergeDescriptions answers the long explanation a merged entry carries when
// more than one declaration explains the node. The bool is false when the
// first entry's own description already says everything there is to say, so
// the caller keeps the entry the loader parsed.
//
// The joined text is written to the merged COPY of the first entry, never to
// the entry the loader parsed: that one is shared by every reader of the
// schema tree, so writing to it would change what an unrelated caller sees.
func mergeDescriptions(entries []*model.Node) (string, bool) {
	var texts []string
	for _, e := range entries {
		text := e.Description
		if text == "" {
			continue
		}
		if slices.Contains(texts, text) {
			continue
		}
		texts = append(texts, text)
	}
	if len(texts) == 0 {
		return "", false
	}
	// One text that the first entry already carries needs no copy. One text
	// the first entry does NOT carry does: it belongs to a later declaration,
	// and the first entry is silent, so answering false here would leave the
	// node with no explanation at all.
	if len(texts) == 1 && entries[0].Description == texts[0] {
		return "", false
	}
	var tb textbuf.Buffer
	for i, text := range texts {
		if i > 0 {
			tb.Str("\n\n")
		}
		tb.Str(text)
	}
	return tb.String(), true
}

func effectiveChildren(entry *model.Node) map[string]*model.Node {
	if entry == nil {
		return nil
	}
	var children map[string]*model.Node
	for child := range entry.DefinitionChildren() {
		if children == nil {
			children = make(map[string]*model.Node, len(entry.Children))
		}
		if existing, seen := children[child.Name]; seen {
			child = mergeAugmentedEntries([]*model.Node{existing, child})
		}
		children[child.Name] = child
	}
	return children
}

func effectiveChild(entry *model.Node, name string) *model.Node {
	if entry == nil {
		return nil
	}
	for child := range entry.DefinitionChildren() {
		if child.Name == name {
			return child
		}
	}
	return nil
}

// getSortedChildren returns sorted child names.
func (c *Completer) getSortedChildren(entry *model.Node) []string {
	childrenMap := effectiveChildren(entry)
	if len(childrenMap) == 0 {
		return nil
	}
	children := make([]string, 0, len(childrenMap))
	for name := range childrenMap {
		children = append(children, name)
	}
	slices.Sort(children)
	return children
}

// isList returns true if the path points to a list.
func (c *Completer) isList(path []string) bool {
	entry := c.getEntry(path)
	return entry != nil && entry.IsList()
}

// Helper functions

func tokenize(input string) []string {
	return strings.Fields(input)
}

func filterCompletions(completions []Completion, prefix string) []Completion {
	if prefix == "" {
		return completions
	}
	var filtered []Completion
	for _, c := range completions {
		if strings.HasPrefix(c.Text, prefix) {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

func commonPrefix(a, b string) string {
	minLen := min(len(b), len(a))
	for i := range minLen {
		if a[i] != b[i] {
			return a[:i]
		}
	}
	return a[:minLen]
}

// ValidateValueAtPath validates a value against the YANG type at the given path.
// Returns nil if valid, an error describing why the value is invalid.
// Path should include the leaf name (e.g., ["bgp", "peer", "1.1.1.1", "receive-hold-time"]).
func (c *Completer) ValidateValueAtPath(path []string, value string) error {
	if c.schema == nil {
		return nil // No schema loaded — cannot validate
	}
	entry := c.getEntry(path)
	if entry == nil {
		return fmt.Errorf("unknown path: %s", textbuf.Join(path, " "))
	}
	if !entry.IsLeaf() && !entry.IsLeafList() {
		return fmt.Errorf("%s is not a leaf -- did you forget a value?", path[len(path)-1])
	}
	// Reject config false paths — read-only state cannot be set.
	// Check the leaf itself and all ancestors (config false is inherited per RFC 7950 §7.21.1).
	if c.isConfigFalse(path) {
		return fmt.Errorf("path %s is read-only (config false)", textbuf.Join(path, " "))
	}
	// Reject setting a list key leaf — the key is already the list identifier
	// (e.g., "address" in "peer 1.1.1.1" is the key, not a settable field)
	if len(path) >= 2 {
		parentEntry := c.getEntry(path[:len(path)-1])
		if parentEntry != nil && parentEntry.IsList() && parentEntry.List.Key == path[len(path)-1] {
			return fmt.Errorf("%s is the list key (already set as the identifier)", path[len(path)-1])
		}
	}
	// The value is judged by the checks the parsers apply, so a value refused
	// here is one a file holding it would be refused for, and the refusal is
	// the same operator error: the path as typed, the accepted values or
	// bounds, and a root-form `set` fix a frame may replace (FramedSetRefusal).
	schema, err := c.valueSchema()
	if err != nil {
		return err
	}
	err = config.ValidateNodeValue(schema.LookupTokenPath(path), path, value)
	if err == nil {
		return nil
	}
	if _, refused := valueRefusal(err); refused {
		return err
	}
	// A type miss keeps the parser's own text, which names neither the leaf
	// nor the type it takes: the path as typed and the type hint say both.
	return fmt.Errorf("%s: %w (expected %s)", textbuf.Join(path, " "), err, c.TypeHint(entry.Type))
}
