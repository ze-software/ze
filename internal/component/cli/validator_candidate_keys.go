// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: validator.go -- activeTree, validateWithYANG, sectionErrors

package cli

import (
	"github.com/ze-software/ze/internal/component/config"
)

// entryAddress is where a list entry sits in the candidate the editor holds.
// key is the storage key a path typed in the editor reaches it by
// (docs/architecture/config/syntax.md, "Entries written under one key");
// written is the key the printer writes for it, and repeat how many entries
// of its list were written under that key before it, which together place its
// line in the printed candidate.
type entryAddress struct {
	key     string
	written string
	repeat  int
}

// candidateKeys maps each list entry of an active configuration to its
// address in the candidate it was pruned from. PruneInactive moves an entry
// written beside a deactivated one to the key as written (promoteListRepeats),
// so the active configuration names the active `peer edge` by a key that,
// typed at the prompt, reaches the deactivated twin. Entries are matched by
// identity, since pruning removes and moves entries and never copies one: the
// map is recorded over the clone before PruneInactive runs on it.
type candidateKeys map[*config.Tree]entryAddress

// recordCandidateKeys answers the address of every list entry tree holds, at
// any depth. tree is the candidate itself, or a clone not yet pruned.
func recordCandidateKeys(tree *config.Tree) candidateKeys {
	keys := candidateKeys{}
	keys.record(tree)
	return keys
}

// record adds the entries under tree. Its recursion follows the nesting of
// the configuration, which the schema bounds.
func (k candidateKeys) record(tree *config.Tree) {
	if tree == nil {
		return
	}
	for _, name := range tree.ContainerNames() {
		k.record(tree.GetContainer(name))
	}
	for _, name := range tree.ListNames() {
		repeats := make(map[string]int)
		for _, entry := range tree.GetListOrdered(name) {
			written := tree.ListEntryKey(name, entry.Key)
			k[entry.Value] = entryAddress{key: entry.Key, written: written, repeat: repeats[written]}
			repeats[written]++
			k.record(entry.Value)
		}
	}
}

// address answers the candidate address of the entry stored under key in list
// of parent, a tree of the active configuration k was recorded for.
func (k candidateKeys) address(parent *config.Tree, list, key string) entryAddress {
	at, recorded := k[parent.GetList(list)[key]]
	if !recorded {
		panic("BUG: cli: entry " + key + " of list " + list + " is not in the candidate the active configuration was pruned from")
	}
	return at
}

// candidatePath answers path, a setting path from node and tree of the active
// configuration, with every list entry it names addressed by the storage key
// the candidate holds it under, and the address of the deepest entry it names
// (walked is false when it names none). The rewriting stops at the first word
// it cannot follow: a node tree does not hold (a missing field, or a field a
// group member inherits), a leaf, a keyless entry, an address the list does
// not parse. The rest of path is kept as it was. node MUST NOT be nil.
func (k candidateKeys) candidatePath(node schemaGetter, tree *config.Tree, path []string) (addressed []string, deepest entryAddress, walked bool) {
	addressed = make([]string, 0, len(path))
	i := 0
walk:
	for i < len(path) && tree != nil {
		name := path[i]
		switch n := node.Get(name).(type) {
		case *config.ContainerNode:
			node, tree = n, tree.GetContainer(name)
			addressed = append(addressed, name)
			i++
		case *config.FlexNode:
			node, tree = n, tree.GetContainer(name)
			addressed = append(addressed, name)
			i++
		case *config.ListNode:
			// A keyless entry (the next word a child of the list) has no key
			// word to rewrite.
			if i+1 >= len(path) {
				break walk
			}
			if n.Get(path[i+1]) != nil {
				break walk
			}
			step, err := config.ListPathStep(name, n, path[i+1:])
			if err != nil {
				break walk
			}
			entry := tree.GetList(name)[step.Key]
			at, recorded := k[entry]
			if !recorded {
				break walk
			}
			addressed = append(addressed, name)
			if at.key == step.Key {
				addressed = append(addressed, path[i+1:i+1+step.Tokens]...)
			} else {
				addressed = append(addressed, config.ListKeyTokens(n, at.key)...)
			}
			node, tree, deepest, walked = n, entry, at, true
			i += 1 + step.Tokens
		case *config.InlineListNode:
			if i+1 >= len(path) {
				break walk
			}
			if n.Get(path[i+1]) != nil {
				break walk
			}
			entry := tree.GetList(name)[path[i+1]]
			at, recorded := k[entry]
			if !recorded {
				break walk
			}
			addressed = append(addressed, name, at.key)
			node, tree, deepest, walked = n, entry, at, true
			i += 2
		default:
			// A leaf, or a word the schema does not hold here.
			break walk
		}
	}
	return append(addressed, path[i:]...), deepest, walked
}
