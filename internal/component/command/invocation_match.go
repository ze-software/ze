// Design: docs/architecture/api/commands.md -- one matcher for typed command declarations.
// Related: invocation_scan.go -- decoded operational words; arguments.go -- placement.
package command

import "strings"

// MatchInvocationPath matches decoded words against a registered path and its
// original typed definitions. It returns the unconsumed arguments and bound
// inline selectors, without invoking a handler. Explicit and anchored slots
// are bound here and judged by ValidateArgs at execution; the existing implicit
// selector fallback validates its guess before accepting it. No definitions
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
		if len(defs) > 0 && inIdx+1 < len(tokens) {
			if def := findDefByNameFold(defs, keyTok); def != nil && def.Kind() != ArgFlag && !def.positionalOnly {
				// A keyword-only pair can precede the last leaf's value.
				// Leave both leaves to the binder so it can read either
				// order and recognize a value spelled like the keyword.
				if keyIdx+1 == len(pathFields) && startsKeywordOnlyPair(tokens[inIdx+1:], defs) {
					return tokens[inIdx+1:], selectors, true
				}
				nextMatchesPath := keyIdx+1 < len(pathFields) && strings.EqualFold(tokens[inIdx+1], pathFields[keyIdx+1])
				if !nextMatchesPath {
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
		}
		if keyIdx+1 < len(pathFields) && inIdx+1 < len(tokens) && !strings.EqualFold(tokens[inIdx+1], pathFields[keyIdx+1]) {
			if def := AnchoredInvocationArg(keyTok, defs, selectors); def != nil {
				if selectors == nil {
					selectors = make(map[string]string)
				}
				selectors[def.Name()] = tokens[inIdx+1]
				inIdx += 2
				continue
			}
			if def := ImplicitInvocationArg(pathFields, defs, selectors); def != nil {
				value := tokens[inIdx+1]
				if err := ValidateArgString(value, def); err != nil {
					return nil, nil, false
				}
				if selectors == nil {
					selectors = make(map[string]string)
				}
				selectors[def.Name()] = value
				inIdx += 2
				continue
			}
		}
		inIdx++
	}
	return tokens[inIdx:], selectors, true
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

// ImplicitInvocationArg retains the dispatcher's fallback for an unmatched
// mandatory string leaf between path words. One pattern-less candidate wins
// over patterned candidates; otherwise exactly one patterned candidate wins.
// Keyword-only leaves and leaves named in the path are never candidates.
// It borrows the immutable definitions supplied to MatchInvocationPath.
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
	if looseCount == 1 {
		return loose
	}
	if looseCount == 0 && patternedCount == 1 {
		return patterned
	}
	return nil
}

func invocationKeyTokenPresent(keyTokens []string, name string) bool {
	for _, token := range keyTokens {
		if strings.EqualFold(token, name) {
			return true
		}
	}
	return false
}
