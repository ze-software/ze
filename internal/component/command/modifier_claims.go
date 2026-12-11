// Design: docs/architecture/api/commands.md — the words a command's modifier groups claim
// Related: tail_judgment.go — keywordClaims, which reads the claims built here
// Related: usage.go — modifierChildren, the same groups rendered as the usage line

package command

// groupLeavesInline sizes the stack record of which leaves of one group a line
// gave (ModifierClaims.claimAt).
const groupLeavesInline = 8

// ModifierClaims is what the `ze:modifier` groups of one command claim of the
// words typed after it: the keyword of each once, repeat and required group,
// and of each member of a one-of group, with the leaves the group declares; and
// the words of each choice group, whose own name is never typed. The tail
// judgment (keywordClaims) reads it beside the command's own leaves, so a word
// of a group the handler parses is never left over for the default selector or
// refused.
//
// It is built once per command from the model's command tree when the model
// is loaded (ModifierClaimsOf), never per line. The zero value claims nothing.
// Immutable after construction, so safe for concurrent use.
type ModifierClaims struct {
	groups map[string][]ArgDef // a group's keyword -> its leaves, in declaration order
	words  map[string]bool     // the words of the command's choice groups
}

// ModifierClaimSource answers the claims of the modifier groups the model
// declares for a command path, the zero value when it declares none, or an
// error naming why the model could not answer. It MUST NOT call the
// declaration registries.
type ModifierClaimSource func(path string) (ModifierClaims, error)

// modifierClaimSource is the model's answer. The YANG package registers it
// (config/yang register.go) beside the argument definitions, from the same
// command tree, because that package already imports this one and so this one
// cannot import it.
var modifierClaimSource ModifierClaimSource

// RegisterModifierClaimSource installs the source the tail judgment reads a
// command's modifier groups from. Called from init(); not safe for concurrent
// use with any route.
func RegisterModifierClaimSource(source ModifierClaimSource) {
	modifierClaimSource = source
}

// ModifierClaimsOf answers what the modifier groups of node, a command, claim.
// It reads the groups as the usage line renders them (modifierChildren): a
// child that runs a command of its own is a subcommand, never a group, and a
// one-of group's members are read one level below it and no deeper.
//
// The recursion is two levels over a tree this process built from its own
// modules; no peer chooses its depth.
func ModifierClaimsOf(node *Node) ModifierClaims {
	var claims ModifierClaims
	if node == nil {
		return claims
	}
	for _, group := range modifierChildren(node) {
		switch group.Modifier {
		case ModifierChoice:
			claims.addWords(group)
		case ModifierOneOf:
			for _, member := range modifierChildren(group) {
				claims.addGroup(member)
			}
		case ModifierOnce, ModifierRepeat, ModifierRequired:
			claims.addGroup(group)
		case ModifierNone:
			// modifierChildren answers groups only, so this arm is never
			// reached; a node that is no group claims nothing.
		}
	}
	return claims
}

// IsEmpty reports whether the claims hold no group and no word.
func (c ModifierClaims) IsEmpty() bool {
	return len(c.groups) == 0 && len(c.words) == 0
}

// addGroup records group's keyword and its leaves.
func (c *ModifierClaims) addGroup(group *Node) {
	if c.groups == nil {
		c.groups = make(map[string][]ArgDef)
	}
	c.groups[group.Name] = group.ArgDefs
}

// addWords records the words a choice group's leaves declare: the operator
// types one of them, never the group's name. For a union leaf they are the
// flattened names of its enum members.
func (c *ModifierClaims) addWords(group *Node) {
	for i := range group.ArgDefs {
		for _, word := range group.ArgDefs[i].enumValues {
			if c.words == nil {
				c.words = make(map[string]bool)
			}
			c.words[word] = true
		}
	}
}

// claimAt marks the words of tail a modifier group claims from at, when
// tail[at] is a choice word or a group's keyword, and answers the index of the
// last word claimed; matched is false, and nothing is marked, when tail[at] is
// neither.
//
// A group's keyword claims the words of its leaves after it, as its handler
// reads them: a word naming one of the group's leaves not yet given is that
// leaf's keyword and, unless the leaf is a flag, the word after it is its
// value (`update hex <octets>`); any other word is the value of the group's
// next mandatory leaf not yet given (`update <octets>`), whatever the word is,
// as a keyword's value is. A leaf the group runs without is given by its
// keyword alone, as the usage line writes it. Each step gives one leaf, so the
// walk is bounded by the group's leaves and claims at most two words per leaf.
//
// A keyword and a choice word match without regard to case (keywordOf), as
// the handlers that parse the groups read them (`show policy test ... UPDATE
// <hex>`).
func (c ModifierClaims) claimAt(tail []string, at int, claimed []bool) (last int, matched bool) {
	word := keywordOf(tail[at])
	if c.words[word] {
		claimed[at] = true
		return at, true
	}
	leaves, isGroup := c.groups[word]
	if !isGroup {
		return at, false
	}
	claimed[at] = true
	last = at
	// A group declares a handful of leaves, so which ones were given is kept
	// on the stack; a larger group is still judged, on the heap.
	var givenInline [groupLeavesInline]bool
	given := givenInline[:min(len(leaves), groupLeavesInline)]
	if len(leaves) > groupLeavesInline {
		given = make([]bool, len(leaves))
	}
	for range leaves {
		if last+1 >= len(tail) {
			break
		}
		leaf := groupLeafNamed(leaves, given, tail[last+1])
		if leaf < 0 {
			leaf = nextMandatoryLeaf(leaves, given)
			if leaf < 0 {
				break
			}
			given[leaf] = true
			last++
			claimed[last] = true
			continue
		}
		given[leaf] = true
		last++
		claimed[last] = true
		if leaves[leaf].kind == ArgFlag {
			continue
		}
		if last+1 < len(tail) {
			last++
			claimed[last] = true
		}
	}
	return last, true
}

// groupLeafNamed answers the index of the leaf of leaves not yet given whose
// keyword is word, without regard to case (keywordOf), or -1.
func groupLeafNamed(leaves []ArgDef, given []bool, word string) int {
	keyword := keywordOf(word)
	for i := range leaves {
		if given[i] {
			continue
		}
		if leaves[i].name == keyword {
			return i
		}
	}
	return -1
}

// nextMandatoryLeaf answers the index of the first mandatory leaf of leaves
// not yet given that takes a value, or -1.
func nextMandatoryLeaf(leaves []ArgDef, given []bool) int {
	for i := range leaves {
		if given[i] {
			continue
		}
		if !leaves[i].mandatory {
			continue
		}
		if leaves[i].kind == ArgFlag {
			continue
		}
		return i
	}
	return -1
}
