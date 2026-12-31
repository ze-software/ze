// Design: docs/architecture/cli/command-completion.md -- builtin argument completion
// Related: ../server/system.go -- handleArgComplete, the RPC every caller outside the daemon asks
// Related: ../server/register_plugin_restart.go -- completePluginRestart, a completer it serves
//
// A command whose argument names runtime state declares its completer with its
// handler. Every interactive surface asks the same system completion RPC under
// its own authenticated caller; no tree callback bypasses that authorization.

package dispatch

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
)

// ArgCompleter answers the values permitted at the position after completed,
// read from the daemon's runtime state. completed contains whole argument
// values, not command path words or the current partial. The producer MUST
// neither mutate nor retain that caller-owned slice. Prefix filtering remains
// with handleArgComplete and command.TreeCompleter. Safe for concurrent use:
// every session can call the same registered producer.
type ArgCompleter func(s Runtime, completed []string) []Completion

// ArgCompletionRequest carries the caller's completed and unfinished tokens for
// one live argument or path-value completion query.
type ArgCompletionRequest struct {
	Leaf      string
	Completed []string
	Partial   string
	InnerLine string
}

// ContextArgCompleter answers live argument or path-value candidates for one
// authenticated caller context, or an error describing why completion failed.
type ContextArgCompleter func(ctx *CommandContext, req ArgCompletionRequest) ([]Completion, error)

// BuiltinArgCompletions answers the candidates the builtin command name
// completes that start with partial. ok is false when no builtin of that name
// declares a completer, so the caller can try the plugin commands instead.
func (d *Dispatcher) BuiltinArgCompletions(s Runtime, name string, completed []string, partial string) (candidates []Completion, ok bool) {
	builtin := d.Lookup(name)
	if builtin == nil {
		return nil, false
	}
	if builtin.Complete == nil {
		return nil, false
	}
	candidates = []Completion{}
	for _, candidate := range builtin.Complete(s, completed) {
		if strings.HasPrefix(candidate.Value, partial) {
			candidates = append(candidates, candidate)
		}
	}
	return candidates, true
}

// WireArgCompletion hangs the shared RPC producer of every completable command on
// its node in tree, as argument hints, so Tab after the command offers
// what the running daemon holds. A command tree carries no node for a command
// it does not offer, and such a command is skipped. A nil dispatcher wires
// nothing: no daemon state is there to complete from.
func WireArgCompletion(d *Dispatcher, tree *command.Node, query command.ArgumentQuery) {
	if d == nil {
		return
	}
	wireArgumentPaths(d, tree, argumentPaths(d, tree), query)
}

// wireArgumentPaths consumes one registration snapshot. The immutable overlay
// copies these exact paths before this writer sees them, even during reload.
func wireArgumentPaths(d *Dispatcher, tree *command.Node, paths []command.CommandEntry, query command.ArgumentQuery) {
	for _, path := range paths {
		node := command.FindNode(tree, strings.Fields(path.Name))
		if node == nil {
			continue
		}
		builtin := d.Lookup(path.Name)
		if builtin == nil || builtin.HasCompleter() {
			name := path.Name
			node.ArgumentHints = func(req command.HintRequest) ([]command.Suggestion, error) {
				target := req.TypedPath
				if target == "" {
					target = name
				}
				if req.Instance != "" {
					target = InstanceCommandName(target, req.Instance)
				}
				return command.ArgumentSuggestions(query, target, req.Completed, req.Partial)
			}
		}
		if builtin == nil {
			continue
		}
		if builtin.CompleteOnRequest {
			node.CompleteOnRequest = true
		}
		if builtin.ArgumentCommandLine {
			node.ArgumentCommandLine = true
		}
		wirePathValueHints(tree, builtin, query)
	}
}

func wirePathValueHints(tree *command.Node, builtin *Command, query command.ArgumentQuery) {
	if builtin.CompleteWithContext == nil {
		return
	}
	if len(builtin.CompletePathValues) == 0 {
		return
	}
	pathFields := strings.Fields(builtin.Name)
	for _, leafName := range builtin.CompletePathValues {
		ancIdx := pathValueAnchorIndex(pathFields, builtin.ArgDefs, leafName)
		if ancIdx < 0 {
			continue
		}
		ancNode := command.FindNode(tree, pathFields[:ancIdx+1])
		if ancNode == nil {
			continue
		}
		if ancNode.PathValueHints != nil {
			continue
		}
		prefix := strings.Join(pathFields[:ancIdx+1], " ")
		ancNode.PathValueHints = func(req command.HintRequest) ([]command.Suggestion, error) {
			target := req.TypedPath
			if target == "" {
				target = prefix
			}
			if req.Instance != "" {
				target = InstanceCommandName(target, req.Instance)
			}
			return command.ArgumentSuggestions(query, target, req.Completed, req.Partial)
		}
		if builtin.CompleteOnRequest {
			ancNode.CompleteOnRequest = true
		}
	}
}

func pathValueAnchorIndex(pathFields []string, defs []command.ArgDef, leafName string) int {
	var def *command.ArgDef
	for i := range defs {
		if strings.EqualFold(defs[i].Name(), leafName) {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		return -1
	}
	for i := range len(pathFields) - 1 {
		if def.Anchor() != "" && strings.EqualFold(pathFields[i], def.Anchor()) {
			return i
		}
		if strings.EqualFold(pathFields[i], def.Name()) {
			return i
		}
	}
	return -1
}

// WithArgCompletion returns a request-owned overlay carrying live builtin/plugin
// argument producers. Only paths WireArgCompletion writes are copied; unrelated
// subtrees stay immutable and shared. The input tree MUST NOT be mutated by the
// caller while this function reads it. Safe for concurrent completion requests.
func WithArgCompletion(d *Dispatcher, tree *command.Node, query command.ArgumentQuery) *command.Node {
	if d == nil {
		return tree
	}
	paths := argumentPaths(d, tree)
	overlay := command.OverlayCommandPaths(tree, paths)
	wireArgumentPaths(d, overlay, paths, query)
	return overlay
}

// argumentPaths reads actual registrations and only paths the surface offers.
// A builtin wins a collision just as it does in command dispatch. Builtins are
// returned in sorted path order so the first path-value completer wins stably.
func argumentPaths(d *Dispatcher, tree *command.Node) []command.CommandEntry {
	if d == nil {
		return nil
	}
	builtins := d.Commands()
	slices.SortFunc(builtins, func(a, b *Command) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var paths []command.CommandEntry
	for _, builtin := range builtins {
		if !needsArgumentWiring(builtin) {
			continue
		}
		if command.FindNode(tree, strings.Fields(builtin.Name)) == nil {
			continue
		}
		paths = append(paths, command.CommandEntry{Name: builtin.Name})
	}
	for _, registered := range d.Registry().All() {
		if !registered.Completable {
			continue
		}
		if builtin := d.Lookup(registered.Name); builtin != nil {
			if builtin.HasCompleter() {
				continue
			}
		}
		if command.FindNode(tree, strings.Fields(registered.Name)) == nil {
			continue
		}
		paths = append(paths, command.CommandEntry{Name: registered.Name})
	}
	return paths
}

func needsArgumentWiring(builtin *Command) bool {
	if builtin.HasCompleter() {
		return true
	}
	if builtin.CompleteOnRequest {
		return true
	}
	if builtin.ArgumentCommandLine {
		return true
	}
	return len(builtin.CompletePathValues) > 0
}

// PathValueCompletionTarget identifies a builtin command whose path awaits a
// value at the prefix the operator typed.
type PathValueCompletionTarget struct {
	Command     *Command
	Leaf        string
	PrefixWords []string
	SuffixWords []string
	Selectors   map[string]string
}

// MatchPathValueCompletionTargets finds every builtin command whose registered
// path passes through cmdTokens and stops at a keyword awaiting a path-value
// leaf declared in CompletePathValues, ordered by path spelling.
func (d *Dispatcher) MatchPathValueCompletionTargets(cmdTokens []string) []PathValueCompletionTarget {
	if d == nil {
		return nil
	}
	if len(cmdTokens) == 0 {
		return nil
	}
	builtins := d.Commands()
	slices.SortFunc(builtins, func(a, b *Command) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var targets []PathValueCompletionTarget
	for _, cmd := range builtins {
		if cmd.CompleteWithContext == nil {
			continue
		}
		if len(cmd.CompletePathValues) == 0 {
			continue
		}
		pathFields := strings.Fields(cmd.Name)
		prefixWords, selectors, keyIdx, ok := matchStrictPathPrefix(cmdTokens, pathFields, cmd.ArgDefs)
		if !ok {
			continue
		}
		keyTok := pathFields[keyIdx]
		for _, leafName := range cmd.CompletePathValues {
			if _, taken := selectors[strings.ToLower(leafName)]; taken {
				continue
			}
			def := pathValueLeafForKey(keyTok, cmd.ArgDefs, leafName, selectors)
			if def == nil {
				continue
			}
			targets = append(targets, PathValueCompletionTarget{
				Command:     cmd,
				Leaf:        def.Name(),
				PrefixWords: prefixWords,
				SuffixWords: slices.Clone(pathFields[keyIdx+1:]),
				Selectors:   selectors,
			})
		}
	}
	return targets
}

func matchStrictPathPrefix(cmdTokens, pathFields []string, defs []command.ArgDef) (prefixWords []string, selectors map[string]string, keyIdx int, ok bool) {
	if len(cmdTokens) == 0 {
		return nil, nil, 0, false
	}
	if len(pathFields) < 2 {
		return nil, nil, 0, false
	}
	inIdx := 0
	for k := range len(pathFields) - 1 {
		if inIdx >= len(cmdTokens) {
			return nil, nil, 0, false
		}
		if !strings.EqualFold(cmdTokens[inIdx], pathFields[k]) {
			return nil, nil, 0, false
		}
		prefixWords = append(prefixWords, pathFields[k])
		inIdx++
		if inIdx == len(cmdTokens) {
			return prefixWords, selectors, k, true
		}
		if strings.EqualFold(cmdTokens[inIdx], pathFields[k+1]) {
			continue
		}
		def := command.PathValueArg(pathFields[k], pathFields, cmdTokens[inIdx], defs, selectors)
		if def == nil {
			return nil, nil, 0, false
		}
		if selectors == nil {
			selectors = make(map[string]string)
		}
		selectors[strings.ToLower(def.Name())] = cmdTokens[inIdx]
		prefixWords = append(prefixWords, cmdTokens[inIdx])
		inIdx++
		if inIdx == len(cmdTokens) {
			// A value was already typed after pathFields[k]; cmdTokens no longer stops at the keyword.
			return nil, nil, 0, false
		}
	}
	return nil, nil, 0, false
}

func pathValueLeafForKey(keyTok string, defs []command.ArgDef, leafName string, selectors map[string]string) *command.ArgDef {
	var def *command.ArgDef
	for i := range defs {
		if strings.EqualFold(defs[i].Name(), leafName) {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		return nil
	}
	if def.Kind() == command.ArgFlag {
		return nil
	}
	if _, taken := selectors[strings.ToLower(def.Name())]; taken {
		return nil
	}
	if def.Anchor() != "" && strings.EqualFold(def.Anchor(), keyTok) {
		return def
	}
	if strings.EqualFold(def.Name(), keyTok) {
		return def
	}
	return nil
}

// SpellTypedPathTokens returns cmdTokens with each matched registered path word
// normalized to its spelling in registeredPath while keeping any typed path
// values in place.
func SpellTypedPathTokens(registeredPath string, cmdTokens []string) []string {
	pathFields := strings.Fields(registeredPath)
	out := make([]string, 0, len(cmdTokens))
	k := 0
	for _, tok := range cmdTokens {
		if k < len(pathFields) && strings.EqualFold(tok, pathFields[k]) {
			out = append(out, pathFields[k])
			k++
			continue
		}
		out = append(out, tok)
	}
	return out
}
