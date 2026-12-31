// Design: docs/architecture/api/commands.md -- one matcher for typed command declarations.
// Related: invocation_scan.go -- decoded operational words; arguments.go -- placement.
package command

import "strings"

// SelectorLeaf is the YANG leaf name a command gives the one value that selects
// what it acts on, such as the peer of `request peer <selector> pause`. It is the
// only leaf a line may fill between two words of the command without naming it
// (ImplicitInvocationArg), because it is the only one the dispatcher moves to its
// own place before it authorizes the line.
const SelectorLeaf = "selector"

// MatchInvocationPath matches decoded words against a registered path and its
// original typed definitions. It returns the unconsumed arguments and bound
// inline selectors, without invoking a handler. Explicit and anchored slots
// are bound here and judged by ValidateArgs at execution; the selector typed at
// another place in the path is validated before it is accepted. No definitions
// means literal path matching, as for a plugin with no CLI declaration.
// Definitions MUST be the immutable registered values, never reconstructed
// unrestricted placeholders. Input words and the declaration bound all loops.
func MatchInvocationPath(tokens []string, key string, defs []ArgDef) ([]string, map[string]string, bool) {
	return MatchInvocationPathFields(tokens, strings.Fields(key), defs)
}

// MatchInvocationPathFields is MatchInvocationPath for callers that already
// split the registered command path into whitespace-delimited words, avoiding
// repeated strings.Fields allocations on every dispatch.
func MatchInvocationPathFields(tokens, pathFields []string, defs []ArgDef) ([]string, map[string]string, bool) {
	if len(pathFields) == 0 {
		return nil, nil, false
	}
	if len(tokens) < len(pathFields) {
		return nil, nil, false
	}
	if !strings.EqualFold(tokens[0], pathFields[0]) {
		return nil, nil, false
	}
	inIdx := 0
	var selectors map[string]string
	for keyIdx, keyTok := range pathFields {
		if inIdx >= len(tokens) {
			return nil, nil, false
		}
		if !strings.EqualFold(tokens[inIdx], keyTok) {
			return nil, nil, false
		}
		if len(defs) > 0 && inIdx+1 < len(tokens) && keyIdx+1 == len(pathFields) {
			if def := findDefByNameFold(defs, keyTok); def != nil && def.Kind() != ArgFlag && !def.positionalOnly {
				// A keyword-only pair can precede the last leaf's value.
				// Leave both leaves to the binder so it can read either
				// order and recognize a value spelled like the keyword.
				if startsKeywordOnlyPair(tokens[inIdx+1:], defs) {
					return tokens[inIdx+1:], selectors, true
				}
				// The keyword declares the slot. ValidateArgs later names any
				// bound it breaks instead of reporting an unknown command.
				if selectors == nil {
					selectors = make(map[string]string)
				}
				selectors[def.Name()] = tokens[inIdx+1]
				inIdx += 2
				continue
			}
		}
		if keyIdx+1 < len(pathFields) && inIdx+1 < len(tokens) && !strings.EqualFold(tokens[inIdx+1], pathFields[keyIdx+1]) {
			if def := PathValueArg(keyTok, pathFields, tokens[inIdx+1], defs, selectors); def != nil {
				if selectors == nil {
					selectors = make(map[string]string)
				}
				selectors[def.Name()] = tokens[inIdx+1]
				inIdx += 2
				continue
			}
			if def := ImplicitInvocationArg(pathFields, defs, selectors); def != nil {
				// PathValueArg leaves an implicit selector whose value failed
				// validation unbound; reject the command match immediately,
				// matching pre-extraction behavior.
				return nil, nil, false
			}
		}
		inIdx++
	}
	return tokens[inIdx:], selectors, true
}

// PathValueArg answers the path-value leaf in defs that value, typed
// immediately after keyTok, binds: by the leaf's own name, by its declared
// anchor, or as the command's implicit selector (ImplicitInvocationArg), or
// nil when none binds it. pathFields holds the registered words of the command,
// and matched holds leaves already bound earlier on the path.
func PathValueArg(keyTok string, pathFields []string, value string, defs []ArgDef, matched map[string]string) *ArgDef {
	if len(defs) == 0 {
		return nil
	}
	if def := findDefByNameFold(defs, keyTok); def != nil && def.Kind() != ArgFlag && !def.positionalOnly {
		if _, taken := matched[def.Name()]; !taken {
			return def
		}
	}
	if def := AnchoredInvocationArg(keyTok, defs, matched); def != nil {
		return def
	}
	if def := ImplicitInvocationArg(pathFields, defs, matched); def != nil {
		if ValidateArgString(value, def) == nil {
			return def
		}
	}
	return nil
}

// TakesPathWord reports whether the command at path took, for a value its leaf
// refuses, a word that tokens type as a word of the command at other. defs and
// bound are the definitions of the command at path and the values
// MatchInvocationPathFields bound from tokens.
//
// Such a line names the command at other. `request config artifact save review
// <id>` matches `request config artifact review` with `save` in the place of the
// artifact, and that leaf takes 64 hexadecimal digits, so the line can only mean
// `request config artifact save`. A caller that picks the longest matching path
// asks this of each shorter command before it keeps its choice. A value the leaf
// accepts stays a value, and so does a refused one that no command spells, so
// ValidateArgs still names it.
func TakesPathWord(tokens, path []string, defs []ArgDef, bound map[string]string, other []string) bool {
	if len(bound) == 0 {
		return false
	}
	if !invocationMatchesPathPrefixFold(tokens, other) {
		return false
	}
	// The first word of tokens that path does not spell is the first value the
	// matcher took. tokens begins with the words of other.
	at := 0
	for at < len(path) && at < len(other) && strings.EqualFold(path[at], other[at]) {
		at++
	}
	if at >= len(other) {
		return false
	}
	for i := range defs {
		value, held := bound[defs[i].Name()]
		if !held {
			continue
		}
		if value != tokens[at] {
			continue
		}
		if ValidateArgString(value, &defs[i]) != nil {
			return true
		}
	}
	return false
}

// findDefByNameFold returns the last definition in defs whose name matches
// name case-insensitively, or nil when none does.
func findDefByNameFold(defs []ArgDef, name string) *ArgDef {
	for i := len(defs) - 1; i >= 0; i-- {
		if strings.EqualFold(defs[i].Name(), name) {
			return &defs[i]
		}
	}
	return nil
}

// AnchoredInvocationArg answers the one unmatched leaf whose declared anchor
// names keyTok. Two leaves on one keyword are ambiguous and name no slot.
// It borrows the immutable definitions supplied to MatchInvocationPath.
func AnchoredInvocationArg(keyTok string, defs []ArgDef, matched map[string]string) *ArgDef {
	var found *ArgDef
	for i := range defs {
		def := &defs[i]
		if _, ok := matched[def.Name()]; ok {
			continue
		}
		if def.Anchor() == "" {
			continue
		}
		if !strings.EqualFold(def.Anchor(), keyTok) {
			continue
		}
		if found != nil {
			return nil
		}
		found = def
	}
	return found
}

// ImplicitInvocationArg answers the leaf that takes a value typed between two path
// words, where neither the word in front nor an anchor names a leaf: the
// command's selector (SelectorLeaf), or nil.
//
// Every other leaf answers nil, so the line names no command. An authorization
// entry is compared with the text of the line, and only the selector is moved to
// its place before that. `request bgp-rib plugin restart` would otherwise run
// `request plugin restart`, and an entry that denies that command would not match
// it.
//
// The candidates are the unmatched mandatory string leaves. One pattern-less
// candidate wins over patterned candidates; otherwise exactly one patterned
// candidate wins. Two candidates of one shape are ambiguous and answer nil, a
// selector among them. Keyword-only leaves and leaves named in the path are never
// candidates. It borrows the immutable definitions supplied to
// MatchInvocationPath.
func ImplicitInvocationArg(keyTokens []string, defs []ArgDef, matched map[string]string) *ArgDef {
	var loose, patterned *ArgDef
	looseCount, patternedCount := 0, 0
	for i := range defs {
		def := &defs[i]
		if _, ok := matched[def.Name()]; ok {
			continue
		}
		if def.Kind() != ArgString {
			continue
		}
		if !def.Mandatory() {
			continue
		}
		if def.KeywordOnly() {
			continue
		}
		if def.positionalOnly {
			continue
		}
		if invocationKeyTokenPresent(keyTokens, def.Name()) {
			continue
		}
		if Constraint(def) == ConstraintPattern {
			patterned, patternedCount = def, patternedCount+1
			continue
		}
		loose, looseCount = def, looseCount+1
	}
	var candidate *ArgDef
	if looseCount == 1 {
		candidate = loose
	}
	if looseCount == 0 && patternedCount == 1 {
		candidate = patterned
	}
	// refuse-by-default: guards MatchInvocationPathFields -- no one leaf can take the value, so the line does not match this command.
	if candidate == nil {
		return nil
	}
	if candidate.Name() != SelectorLeaf {
		return nil
	}
	return candidate
}

func invocationKeyTokenPresent(keyTokens []string, name string) bool {
	for _, token := range keyTokens {
		if strings.EqualFold(token, name) {
			return true
		}
	}
	return false
}
