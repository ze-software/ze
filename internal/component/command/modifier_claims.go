// Design: docs/architecture/api/commands.md — the words a command's modifier groups claim
// Related: tail_judgment.go — keywordClaims, which reads the claims built here
// Related: usage.go — modifierChildren, the same groups rendered as the usage line
// Related: column_order.go — claimedByParentGroup, the child boundary that keeps a group's words with its command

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
// refused; a child inheritance boundary reads it too (claimedByParentGroup), so
// a group's words keep the command's per-command declarations.
//
// The same claims bind what a line gave each group's leaves (bindGroups), so a
// handler reads a group's leaf by name (ValidatedArgs.Value) as it reads one of
// the command's own leaves, and a group the model declares once is refused when
// a line gives it twice.
//
// It is built once per command from the model's command tree when the model
// is loaded (ModifierClaimsOf), never per line. The zero value claims nothing.
// Immutable after construction, so safe for concurrent use.
type ModifierClaims struct {
	groups map[string]claimedGroup // a group's keyword -> its leaves and how often it is typed
	words  map[string]choiceWord   // a word of a choice group -> the group and the leaf it gives
	// shared holds each leaf name that two groups binding by name declare
	// (markShared): a name that answers for two groups answers for neither, so
	// bindGroups binds no value under it.
	shared map[string]bool
}

// claimedGroup is one group whose keyword the operator types: its leaves, in
// declaration order, and whether the model declares it repeatable.
type claimedGroup struct {
	leaves []ArgDef
	// repeat is true for a `repeat` group: each occurrence gives its leaves a
	// value of their own, so no single value is bound under a leaf's name and
	// the handler reads the occurrences from the tokens.
	repeat bool
}

// choiceWord is what one word of a choice group gives: the group, whose name
// is never typed, and the leaf whose enumeration declares the word.
type choiceWord struct {
	group string
	leaf  string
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

// ReplaceModifierClaimSourceForTest installs source and answers the source it
// replaced, which the test MUST reinstall the same way when it ends. It lets a
// test of another package declare the modifier groups of a command the model
// does not hold. Not safe for concurrent use with any route.
func ReplaceModifierClaimSourceForTest(source ModifierClaimSource) ModifierClaimSource {
	replaced := modifierClaimSource
	modifierClaimSource = source
	return replaced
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
	claims.markShared()
	return claims
}

// markShared records each leaf name that two groups binding by name declare:
// a choice group's leaf, or a leaf of a group that is not repeatable.
func (c *ModifierClaims) markShared() {
	var owners map[string]string
	for keyword, group := range c.groups {
		if group.repeat {
			continue
		}
		for i := range group.leaves {
			owners = c.noteOwner(owners, group.leaves[i].name, keyword)
		}
	}
	for _, choice := range c.words {
		owners = c.noteOwner(owners, choice.leaf, choice.group)
	}
}

// noteOwner records group as a declarer of leaf in owners, marking leaf shared
// when another group declared it first, and answers owners.
func (c *ModifierClaims) noteOwner(owners map[string]string, leaf, group string) map[string]string {
	if owners == nil {
		owners = make(map[string]string)
	}
	first, declared := owners[leaf]
	if !declared {
		owners[leaf] = group
		return owners
	}
	if first == group {
		return owners
	}
	if c.shared == nil {
		c.shared = make(map[string]bool)
	}
	c.shared[leaf] = true
	return owners
}

// IsEmpty reports whether the claims hold no group and no word.
func (c ModifierClaims) IsEmpty() bool {
	return len(c.groups) == 0 && len(c.words) == 0
}

// claimsWord reports whether word is a choice word or a group's keyword of
// these claims, without regard to case (keywordOf), as claimAt matches the
// first word of a group. A child inheritance boundary reads it
// (claimedByParentGroup), so a word that opens one of the parent's groups keeps
// the parent's declarations rather than meeting the child floor.
func (c ModifierClaims) claimsWord(word string) bool {
	keyword := keywordOf(word)
	if _, isChoice := c.words[keyword]; isChoice {
		return true
	}
	_, isGroup := c.groups[keyword]
	return isGroup
}

// addGroup records group's keyword, its leaves and whether it repeats.
func (c *ModifierClaims) addGroup(group *Node) {
	if c.groups == nil {
		c.groups = make(map[string]claimedGroup)
	}
	c.groups[group.Name] = claimedGroup{leaves: group.ArgDefs, repeat: group.Modifier == ModifierRepeat}
}

// addWords records the words a choice group's leaves declare, each with the
// group and the leaf it gives: the operator types one of them, never the
// group's name. For a union leaf they are the flattened names of its enum
// members.
func (c *ModifierClaims) addWords(group *Node) {
	for i := range group.ArgDefs {
		for _, word := range group.ArgDefs[i].enumValues {
			if c.words == nil {
				c.words = make(map[string]choiceWord)
			}
			c.words[word] = choiceWord{group: group.Name, leaf: group.ArgDefs[i].name}
		}
	}
}

// claimAt marks the words of tail a modifier group claims from at, when
// tail[at] is a choice word or a group's keyword, and answers the index of the
// last word claimed; matched is false, and nothing is marked, when tail[at] is
// neither. A group's keyword claims the words walkGroup reads for its leaves.
//
// A keyword and a choice word match without regard to case (keywordOf), as
// the handlers that parse the groups read them (`show policy test ... UPDATE
// <hex>`).
func (c ModifierClaims) claimAt(tail []string, at int, claimed []bool) (last int, matched bool) {
	word := keywordOf(tail[at])
	if _, isChoice := c.words[word]; isChoice {
		claimed[at] = true
		return at, true
	}
	group, isGroup := c.groups[word]
	if !isGroup {
		return at, false
	}
	last = walkGroup(tail, at, group.leaves, nil)
	for i := at; i <= last; i++ {
		claimed[i] = true
	}
	return last, true
}

// walkGroup reads the words of the group whose keyword is tail[at] as its
// handler reads them, and answers the index of the group's last word. A word
// naming one of the group's leaves not yet given is that leaf's keyword and,
// unless the leaf is a flag, the word after it is its value (`update hex
// <octets>`); any other word is the value of the group's next mandatory leaf
// not yet given (`update <octets>`), whatever the word is, as a keyword's
// value is. A leaf the group runs without is given by its keyword alone, as
// the usage line writes it. Each step gives one leaf, so the walk is bounded by
// the group's leaves and reads at most two words per leaf.
//
// give, when not nil, is called for each leaf given, with its index in leaves
// and the index in tail of its value: -1 for a flag, and for a leaf whose
// keyword is the last word of tail.
func walkGroup(tail []string, at int, leaves []ArgDef, give func(leaf, valueAt int)) (last int) {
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
			if give != nil {
				give(leaf, last)
			}
			continue
		}
		given[leaf] = true
		last++
		valueAt := -1
		if leaves[leaf].kind != ArgFlag {
			if last+1 < len(tail) {
				last++
				valueAt = last
			}
		}
		if give != nil {
			give(leaf, valueAt)
		}
	}
	return last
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
