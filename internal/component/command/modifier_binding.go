// Design: docs/architecture/api/commands.md — the values a command's modifier groups bind
// Related: modifier_claims.go — ModifierClaims, the groups bound here, and walkGroup
// Related: argbind.go — validateArgs, which binds the groups beside the command's own leaves

package command

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bindGroups binds the words of args that no keyword of the command consumed
// (consumed[i] false) to the leaves of the modifier groups c holds, reading
// them in the order typed, as the tail judgment claims them (claimAt):
//
//   - a choice word gives its group's leaf that word, as the model declares it
//     (lower case), so `show pki certificate fingerprint SHA512` binds
//     algorithm to sha512;
//   - a group's keyword gives each of its leaves the word walkGroup reads for
//     it, and a flag leaf its keyword alone (flags).
//
// A repeat group binds nothing, because each occurrence gives its leaves a
// value of their own and its handler reads them from the tokens; neither does
// a leaf name two groups declare (ModifierClaims.shared), which no single name
// answers. A choice group, or a group the model does not declare repeatable,
// given a second time on the line is a fault added to faults
// (secondGroupFault): its YANG declares it given once, and the handler would
// read one of the two and drop the other without saying so.
//
// A bound value is the word as typed; the handler that parses the group judges
// it, as it did before the group was bound. It answers nil maps when nothing
// was bound. consumed MUST be as long as args.
func (c ModifierClaims) bindGroups(args []string, consumed []bool, faults *faultList) (values map[string]string, flags map[string]bool) {
	if c.IsEmpty() {
		return nil, nil
	}
	// The words left after the command's own keywords, and where each was
	// typed, so a fault names its place in the line.
	at := make([]int, 0, len(args))
	for i := range args {
		if !consumed[i] {
			at = append(at, i)
		}
	}
	words := make([]string, len(at))
	for i, index := range at {
		words[i] = args[index]
	}
	// typed holds, for each group given once so far, the words that gave it.
	var typed map[string]string
	for i := 0; i < len(words); i++ {
		keyword := keywordOf(words[i])
		if choice, isChoice := c.words[keyword]; isChoice {
			if first, given := typed[choice.group]; given {
				faults.add(secondGroupFault(choice.leaf, words[i], first, false, at[i], 1))
				continue
			}
			typed = withEntry(typed, choice.group, words[i])
			values = c.bindValue(values, choice.leaf, keyword)
			continue
		}
		group, isGroup := c.groups[keyword]
		if !isGroup {
			continue
		}
		if group.repeat {
			i = walkGroup(words, i, group.leaves, nil)
			continue
		}
		if first, given := typed[keyword]; given {
			last := walkGroup(words, i, group.leaves, nil)
			faults.add(secondGroupFault(keyword, textbuf.Join(words[i:last+1], " "), first,
				groupHoldsCredential(keyword, group.leaves), at[i], at[last]-at[i]+1))
			i = last
			continue
		}
		last := walkGroup(words, i, group.leaves, func(leaf, valueAt int) {
			def := &group.leaves[leaf]
			if def.kind == ArgFlag {
				flags = withFlag(flags, def.name)
				return
			}
			if valueAt < 0 {
				// The keyword was typed last with no value after it: the
				// handler that parses the group refuses that line.
				return
			}
			values = c.bindValue(values, def.name, words[valueAt])
		})
		typed = withEntry(typed, keyword, textbuf.Join(words[i:last+1], " "))
		i = last
	}
	return values, flags
}

// bindValue answers values with leaf bound to value, unless leaf is a name two
// groups declare, which binds nothing.
func (c ModifierClaims) bindValue(values map[string]string, leaf, value string) map[string]string {
	if c.shared[leaf] {
		return values
	}
	return withEntry(values, leaf, value)
}

// withEntry answers entries with key set to value, made when entries is nil.
func withEntry(entries map[string]string, key, value string) map[string]string {
	if entries == nil {
		entries = make(map[string]string)
	}
	entries[key] = value
	return entries
}

// withFlag answers flags with name set, made when flags is nil.
func withFlag(flags map[string]bool, name string) map[string]bool {
	if flags == nil {
		flags = make(map[string]bool)
	}
	flags[name] = true
	return flags
}

// groupHoldsCredential reports whether a group's keyword or one of its leaves
// is a credential keyword, whose words a refusal never quotes.
func groupHoldsCredential(keyword string, leaves []ArgDef) bool {
	if redact.IsCredentialKeyword(keyword) {
		return true
	}
	for i := range leaves {
		if redact.IsCredentialKeyword(leaves[i].name) {
			return true
		}
	}
	return false
}

// secondGroupFault is the refusal of a group given a second time on one line:
// name is the choice group's leaf or the group's keyword, typed the words of
// the second occurrence and first the words of the first, typed at index at of
// the line over span tokens. Every route restates it with the whole command as
// its fix, the line without the second occurrence (dropped), which runs as the
// first occurrence alone gave it. A credential group's words are quoted as
// redact.Placeholder, as newValueFault quotes a credential leaf's value.
func secondGroupFault(name, typed, first string, credential bool, at, span int) *ValueArgumentError {
	quotedTyped, quotedFirst := echoValue(typed), echoValue(first)
	if credential {
		quotedTyped, quotedFirst = redact.Placeholder, redact.Placeholder
	}
	var why textbuf.Buffer
	why.Str(name).Str(" is given once on a line, and ").Str(strconv.Quote(quotedFirst)).Str(" already gave it")
	return &ValueArgumentError{
		Leaf:    name,
		subject: name,
		value:   quotedTyped,
		marker:  " is given a second time",
		why:     why.String(),
		dropped: true,
		at:      at,
		span:    span,
	}
}
