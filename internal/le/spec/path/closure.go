// Design: docs/contributing/spec-workflow.md -- what each closure gate reads
// Related: specpath.go -- HistoricalBucket and Stem, the layout this judgement reads
// Related: ../../commit/review.go -- closedSpecStem, the commit gate that applies it
// Related: ../status/closed.go -- the record of closed specs read from git history

package specpath

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

// Side answers a path's text on one side of a commit, whether that side
// holds the path, and the reason the read failed. present is what tells an
// absent path from an empty file.
type Side func(path string) (text string, present bool, problem string)

// Sides is the pair of texts a rename is judged over: Before is the commit
// the change starts from, and After is the content the change carries.
type Sides struct {
	Before Side
	After  Side
}

// ClosedStems answers the stems of the specs one commit's file population
// closes, sorted, from the population and the two sides of the commit that
// sides reads. paths is every path the commit carries, removed every path it
// deletes.
//
// A REMOVED spec file is the closure, and it is the only signal. A removal that
// relocatedSpecs, renamedSpecs or splitSpecs explains is no closure.
//
// This is the one statement of the rule. The commit gate applies it to the
// commit in hand and to a commit a discharge re-derives months later, and the
// record of closed specs (internal/le/spec/status) applies it to every commit
// of the history, so none of them holds a copy. Each caller supplies the sides
// it can see: a prepared commit reads HEAD and the working tree, a landed
// commit reads its parent and itself, and the rename and split judgements are
// the same over either pair. The gate's own refusal of a second closure in one
// commit is the gate's, not the rule's: history holds commits that closed
// several.
func ClosedStems(paths, removed []string, sides Sides) ([]string, error) {
	kept, err := explainRemovals(paths, removed, sides)
	if err != nil {
		return nil, err
	}
	var stems []string
	for _, path := range removed {
		if _, isSpec := HistoricalBucket(path); !isSpec {
			continue
		}
		if kept.moved[filepath.Base(path)] {
			continue
		}
		if _, isRenamed := kept.renamed[path]; isRenamed {
			continue
		}
		if kept.split[path] {
			continue
		}
		if stem := Stem(path); !slices.Contains(stems, stem) {
			stems = append(stems, stem)
		}
	}
	slices.Sort(stems)
	return stems, nil
}

// PriorPaths answers, for each spec path the commit carries that continues a
// spec the commit removes, the removed path it continues: a relocation, a
// rename or one piece of a split, by the rule ClosedStems reads a closure
// with. paths, removed and sides are what ClosedStems takes.
//
// A carried spec the map lacks continues nothing under another path: it is
// new, or it is edited in place, and its own path tells the two apart on the
// parent's side.
func PriorPaths(paths, removed []string, sides Sides) (map[string]string, error) {
	kept, err := explainRemovals(paths, removed, sides)
	if err != nil {
		return nil, err
	}
	prior := make(map[string]string)
	for _, gone := range removed {
		if _, isSpec := HistoricalBucket(gone); !isSpec {
			continue
		}
		if kept.moved[filepath.Base(gone)] {
			for _, path := range paths {
				if filepath.Base(path) != filepath.Base(gone) {
					continue
				}
				if slices.Contains(removed, path) {
					continue
				}
				if _, isSpec := HistoricalBucket(path); isSpec {
					prior[path] = gone
				}
			}
			continue
		}
		if target, isRenamed := kept.renamed[gone]; isRenamed {
			prior[target] = gone
			continue
		}
		if !kept.split[gone] {
			continue
		}
		for _, piece := range kept.pieces[Stem(gone)] {
			prior[piece] = gone
		}
	}
	return prior, nil
}

// removals is what explains the spec removals of one commit that close
// nothing. Built only by explainRemovals.
type removals struct {
	moved   map[string]bool     // relocatedSpecs: the file names moved
	renamed map[string]string   // renamedSpecs: each removed path and its new one
	split   map[string]bool     // splitSpecs: the removed paths split
	pieces  map[string][]string // piecesByOrigin: the declaring specs by origin stem
}

// explainRemovals judges the relocations, the renames and the splits of one
// commit, in that order, because each later one leaves out what an earlier one
// explains.
func explainRemovals(paths, removed []string, sides Sides) (removals, error) {
	moved := relocatedSpecs(paths, removed)
	added, err := addedSpecTexts(paths, removed, moved, sides)
	if err != nil {
		return removals{}, err
	}
	renamed, err := renamedSpecs(removed, moved, added, sides)
	if err != nil {
		return removals{}, err
	}
	return removals{moved: moved, renamed: renamed,
		split:  splitSpecs(removed, moved, renamed, added),
		pieces: piecesByOrigin(renamed, added)}, nil
}

// relocatedSpecs answers the spec file names this commit MOVES between release
// buckets rather than closes: the same name removed from one bucket directory
// and carried in another in the same commit. A DIFFERENT name is a closure
// unless renamedSpecs pairs it with the spec it was renamed to.
//
// The distinction is the whole of it. A closure retires a spec because its work
// is done. A relocation retires nothing: the spec is still open, still
// unimplemented, and has only been re-filed under the release that owes it.
// Counting a relocation as a closure made the commit gate refuse every batch of
// them, which is the shape the 2026-08-24 row in
// plan/journal/gate-fires-outside-its-population.md asks for: the question is
// not "does this commit remove a spec" but "does this commit CLOSE it".
//
// The rule read "removed from plan/ and added under plan/future/" until the
// release buckets replaced plan/future/. It now reads over every pair of
// buckets, in both directions, because a triage sweep re-files work upward as
// often as downward.
func relocatedSpecs(paths, removed []string) map[string]bool {
	removedFrom := make(map[string]string, len(removed))
	for _, path := range removed {
		if bucket, ok := HistoricalBucket(path); ok {
			removedFrom[filepath.Base(path)] = bucket
		}
	}

	moved := make(map[string]bool)
	for _, path := range paths {
		bucket, ok := HistoricalBucket(path)
		if !ok {
			continue
		}
		base := filepath.Base(path)
		from, wasRemoved := removedFrom[base]
		if !wasRemoved {
			continue
		}
		if from != bucket {
			moved[base] = true
		}
	}

	return moved
}

// renamedSpecs answers the removed spec paths this commit RENAMES rather than
// closes (Thomas, 2026-10-18: a rename is allowed and is not a closure), each
// with the added spec it was renamed to.
//
// A removed spec is renamed only when the commit adds exactly one NEW spec, one
// its parent does not hold, whose text equals the removed spec's text at the
// parent with every occurrence of the old stem replaced by the new stem, and
// that new spec matches no other removal. The replacement covers the title and
// every self-reference, which is all a rename rewrites. Any other edit, a
// missing parent blob, an added spec that already existed, or a match that is
// not one to one leaves the removal a closure, because the failure this guards
// is a real closure passing as a rename: a closure deletes a spec and carries
// its work elsewhere, never its text verbatim under a new name.
//
// A relocation (moved) is judged before this and is never a rename candidate
// on either side: added (addedSpecTexts) already leaves its target out.
func renamedSpecs(removed []string, moved map[string]bool, added map[string]string, sides Sides) (map[string]string, error) {
	gone := make([]string, 0, len(removed))
	for _, path := range removed {
		if _, isSpec := HistoricalBucket(path); !isSpec {
			continue
		}
		if !moved[filepath.Base(path)] {
			gone = append(gone, path)
		}
	}
	renamed := make(map[string]string)
	if len(gone) == 0 {
		return renamed, nil
	}
	if len(added) == 0 {
		return renamed, nil
	}

	matches := make(map[string][]string, len(gone))
	claims := make(map[string]int, len(added))
	for _, path := range gone {
		oldText, present, problem := sides.Before(path)
		if problem != "" {
			return nil, errors.New(problem)
		}
		if !present {
			continue
		}
		oldStem := Stem(path)
		if oldStem == "" {
			continue
		}
		for newPath, newText := range added {
			if strings.ReplaceAll(oldText, oldStem, Stem(newPath)) == newText {
				matches[path] = append(matches[path], newPath)
				claims[newPath]++
			}
		}
	}

	for path, targets := range matches {
		if len(targets) != 1 {
			continue
		}
		if claims[targets[0]] == 1 {
			renamed[path] = targets[0]
		}
	}
	return renamed, nil
}

// SplitFromField is the metadata row by which a spec declares that it is one
// of the specs a removed spec was split into. Its one value cell names that
// spec by its file name without the suffix, `spec-<stem>`, bare or in back
// quotes: `| Split from | `spec-show-rib-every-protocol` |`.
const SplitFromField = "Split from"

// splitPiecesMin is the fewest declaring specs a split takes. One new spec
// that names a removed one is its continuation, which is a rename at most and
// otherwise a closure that left follow-up work.
const splitPiecesMin = 2

// splitSpecs answers the removed spec paths this commit SPLITS rather than
// closes (docs/contributing/spec-workflow.md: moving or splitting a spec is not
// closure).
//
// A removed spec is split only when the commit adds at least splitPiecesMin
// NEW specs, ones its parent does not hold (added, from addedSpecTexts), each
// declaring in its metadata table one SplitFromField row that names the
// removed spec (splitDeclaration). A spec that declares nothing, declares
// another spec, or declares twice counts for nothing. A spec the parent
// already holds is no piece however it reads, and neither is a relocation's
// target nor a rename's target, each of which carries a spec of its own
// forward. The failure this guards is a real closure passing as a split: a
// closure removes its spec and adds no two new specs that each name it as
// their origin in their own metadata.
//
// A relocation (moved) and a rename (renamed) are judged before this, so a
// removal either of them explains is not judged here.
func splitSpecs(removed []string, moved map[string]bool, renamed, added map[string]string) map[string]bool {
	pieces := piecesByOrigin(renamed, added)
	split := make(map[string]bool)
	for _, path := range removed {
		if _, isSpec := HistoricalBucket(path); !isSpec {
			continue
		}
		if moved[filepath.Base(path)] {
			continue
		}
		if _, isRenamed := renamed[path]; isRenamed {
			continue
		}
		if len(pieces[Stem(path)]) >= splitPiecesMin {
			split[path] = true
		}
	}
	return split
}

// piecesByOrigin answers, by the stem each one declares it was split from, the
// paths of the added specs that declare one. A rename's target is left out: it
// carries a spec of its own forward.
func piecesByOrigin(renamed, added map[string]string) map[string][]string {
	renameTargets := make(map[string]bool, len(renamed))
	for _, target := range renamed {
		renameTargets[target] = true
	}
	pieces := make(map[string][]string)
	for path, text := range added {
		if renameTargets[path] {
			continue
		}
		if origin, declared := splitDeclaration(text); declared {
			pieces[origin] = append(pieces[origin], path)
		}
	}
	return pieces
}

// splitDeclaration answers the stem of the spec text declares it was split
// from, and whether it declares exactly one: the value of the one
// SplitFromField row of its metadata table (MetadataSpan), read by
// SplitFromValue. A table with no such row, two of them, or a row whose value
// SplitFromValue refuses declares nothing, because a declaration that has to
// be guessed at is no declaration.
func splitDeclaration(text string) (stem string, declared bool) {
	lines := strings.Split(text, "\n")
	first, end, found := MetadataSpan(lines)
	if !found {
		return "", false
	}
	cells := ""
	rows := 0
	for _, line := range lines[first:end] {
		field, rest, separated := MetadataRowField(line)
		if !separated {
			continue
		}
		if field != SplitFromField {
			continue
		}
		rows++
		cells = rest
	}
	if rows != 1 {
		return "", false
	}
	return SplitFromValue(cells)
}

// SplitFromValue answers the stem a SplitFromField row names, from rest, the
// row's text after its field cell (MetadataRowField), and whether the row is
// well formed: exactly one value cell, closed by `|`, holding one spec name,
// `spec-<stem>` bare or wholly in back quotes, with no suffix, blank, back
// quote, pipe or slash in the stem. This is the one grammar of the row: the
// split rule (splitDeclaration) reads it, and so does the spec-edit exemption
// for an added row (internal/le/spec/status, ExemptRowAdded).
func SplitFromValue(rest string) (stem string, ok bool) {
	value, trailing, closed := strings.Cut(rest, "|")
	if !closed {
		return "", false
	}
	if strings.TrimSpace(trailing) != "" {
		return "", false
	}
	origin := strings.TrimSpace(value)
	if len(origin) > 1 {
		if strings.HasPrefix(origin, "`") {
			if strings.HasSuffix(origin, "`") {
				origin = origin[1 : len(origin)-1]
			}
		}
	}
	stem, named := strings.CutPrefix(origin, namePrefix)
	if !named {
		return "", false
	}
	if stem == "" {
		return "", false
	}
	if strings.ContainsAny(stem, " \t`|/") {
		return "", false
	}
	// The row names the spec without its file suffix: `spec-x.md` is the
	// file, not the name, and is refused rather than read as stem "x.md".
	if strings.HasSuffix(stem, nameSuffix) {
		return "", false
	}
	return stem, true
}

// addedSpecTexts answers the text of every spec the commit ADDS: named in the
// population, not removed, not a relocation's target, and absent from the
// parent.
func addedSpecTexts(paths, removed []string, moved map[string]bool, sides Sides) (map[string]string, error) {
	added := make(map[string]string)
	for _, path := range paths {
		if _, isSpec := HistoricalBucket(path); !isSpec {
			continue
		}
		if slices.Contains(removed, path) {
			continue
		}
		if moved[filepath.Base(path)] {
			continue
		}
		if _, ok := added[path]; ok {
			continue
		}
		_, existed, problem := sides.Before(path)
		if problem != "" {
			return nil, errors.New(problem)
		}
		if existed {
			continue
		}
		text, present, problem := sides.After(path)
		if problem != "" {
			return nil, errors.New(problem)
		}
		if present {
			added[path] = text
		}
	}
	return added, nil
}
