// Design: docs/architecture/core-design.md -- the key sets one walk looks every string up in
// Related: corpus.go -- the registries the indexed keys are read from
// Related: enumeration.go -- the units judged against the index

package archenumeration

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
)

// indexedCorpus is a corpus whose keys name the groups that hold them.
//
// The walk meets every string constant in the tree, and the YANG corpus alone
// holds over a hundred groups. Looking one string up costs the same whatever
// the number of groups; asking each group in turn costs one set for each group,
// at every unit. Read-only once built, so every worker shares it.
type indexedCorpus struct {
	Corpus
	// holders maps a key to the positions in Groups of the groups that hold it,
	// in order. A group no unit can be judged a copy of is left out.
	holders map[string][]int
}

// indexCorpora indexes each corpus, and answers every key any of them holds.
func indexCorpora(corpora []Corpus) ([]*indexedCorpus, map[string]bool) {
	indexed := make([]*indexedCorpus, 0, len(corpora))
	keys := map[string]bool{}
	for _, corpus := range corpora {
		entry := &indexedCorpus{Corpus: corpus, holders: map[string][]int{}}
		for i, group := range corpus.Groups {
			if corpus.Closed && len(group.Keys) < closedGroupKeysMin {
				continue
			}
			for _, key := range group.Keys {
				if slices.Contains(entry.holders[key], i) {
					continue
				}
				entry.holders[key] = append(entry.holders[key], i)
				keys[key] = true
			}
		}
		indexed = append(indexed, entry)
	}
	return indexed, keys
}

// bestGroup answers the group of this corpus that keys matches most, and the
// keys it matched. A unit matching two groups is reported against the one it
// restates most of, because one unit copying one set is one finding. Of two
// groups matched equally, the first one the corpus lists is answered.
//
// keys holds each string once, as stringConstants answers them.
func (c *indexedCorpus) bestGroup(keys []string) (string, []string) {
	counts := map[int]int{}
	for _, key := range keys {
		for _, group := range c.holders[key] {
			counts[group]++
		}
	}
	best, most := -1, 0
	for group, count := range counts {
		if !c.copied(group, count, len(keys)) {
			continue
		}
		if count < most {
			continue
		}
		if count == most && group > best {
			continue
		}
		best, most = group, count
	}
	if best < 0 {
		return "", nil
	}
	matched := make([]string, 0, most)
	for _, key := range keys {
		if slices.Contains(c.holders[key], best) {
			matched = append(matched, key)
		}
	}
	slices.Sort(matched)
	return c.Groups[best].Name, matched
}

// copied reports whether a unit of total strings, count of them keys of the
// group, holds a copy of that group.
//
// A CLOSED corpus is judged differently, and the difference is the whole reason
// the flag exists. Its groups are enumerations rather than registries: nobody
// transcribes part of an enumeration, so a partial match is a coincidence of
// values and a full match of a set worth transcribing is the copy. A FLAT
// corpus is measured from the other end, by how much of the literal the keys
// are (flatKeyShareMin).
func (c *indexedCorpus) copied(group, count, total int) bool {
	if c.Closed {
		return count == len(c.Groups[group].Keys)
	}
	return count*100 >= flatKeyShareMin*total
}

// keyPositions answers where decl spells a key of any corpus, in source order.
//
// Most declarations spell none, and a unit that spells fewer than two is never
// a copy, so these positions decide which units are worth reading.
func (s *scan) keyPositions(decl ast.Decl) []token.Pos {
	var positions []token.Pos
	ast.Inspect(decl, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if !ok {
			return true
		}
		if literal.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			// stringConstants passes over the same literal, for the same reason.
			return true
		}
		if s.keys[value] {
			positions = append(positions, literal.Pos())
		}
		return true
	})
	slices.Sort(positions)
	return positions
}

// spellsACopy reports whether at least keyThreshold of the positions stand
// inside node. Every constant of a unit stands between its first and its last
// token, so a unit that answers false, and every unit inside it, matches no
// group.
func spellsACopy(positions []token.Pos, node ast.Node) bool {
	first, _ := slices.BinarySearch(positions, node.Pos())
	last := first + keyThreshold - 1
	return last < len(positions) && positions[last] < node.End()
}
