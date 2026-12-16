// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Related: prepare.go -- Create, which calls this gate after the verification gates
// Related: review.go -- workingTreeSides, the two sides this gate reads
// Related: ../spec/path/closure.go -- ClosedStems, the rename rule this gate shares
// Related: ../spec/mechanisms/specmechanisms.go -- Problem, the judgement this gate applies
// Related: ../spec/status/relocation.go -- Relocated, the relocation rule this gate shares with the write hooks

package commit

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/commit/hunks"
	specmechanisms "github.com/ze-software/ze/internal/le/spec/mechanisms"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// specMechanismsRefusal refuses edited carried specs with invalid Status
// metadata, missing required Existing Mechanisms rows, or, for a spec written
// from the current template, an incomplete Changed-Wire Census or an
// absence-only Acceptance Criterion (specmechanisms.Problem).
// Only specs in paths are judged, read as the commit carries them.
// A carried spec whose text is not an
// edit is not judged either: the text HEAD holds at the same path, or the text
// of a spec the commit removes with its stem replaced (a rename or a move
// between buckets, as specpath.ClosedStems reads one), or either with nothing
// changed but where specs are filed (specTextUnedited). A spec that predates the rule
// therefore owes the section only in the commit that next changes its text. A
// removed spec carries no design and is judged by nobody.
func specMechanismsRefusal(root string, paths, removed []string, selection hunks.Selection, head string) error {
	sides := workingTreeSides(root, head, selection)
	var problems []string
	for _, path := range paths {
		if !specpath.IsSpec(path) {
			continue
		}
		text, present, problem := sides.After(path)
		if problem != "" {
			return couldNotRun(errors.New("judge the Existing Mechanisms section of " + path + ": " + problem))
		}
		if !present {
			continue
		}
		unedited, problem := specTextUnedited(root, head, path, text, paths, removed, sides)
		if problem != "" {
			return couldNotRun(errors.New("judge the Existing Mechanisms section of " + path + ": " + problem))
		}
		if unedited {
			continue
		}
		if _, err := specstatus.MetadataStatus(text); err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
		if refusal := specmechanisms.Problem(path, text); refusal != "" {
			problems = append(problems, refusal)
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "\n\n"))
}

// specTextUnedited reports whether text is a spec's committed text carried
// with no edit of its design: HEAD's text at path, or a removed spec's HEAD
// text with its stem replaced by path's stem, or either of them with nothing
// changed but where specs are filed (specstatus.Relocated, the rule the write
// hooks ask too), each also with one Subsystem row added to its metadata
// table, or HEAD's text at path with only one Split from row added to it
// (specstatus.ExemptRowAdded). A removed spec of the same file name is the spec moving
// between buckets, whose Priority and Release reason rows may change with it.
// A cited spec is filed at a path this commit carries, or at one HEAD holds
// and this commit does not remove. A closed citation replaces a path when
// head, the commit's parent in the checkout at root, confirms the commit it
// names closed that spec, and this commit files no spec of that file name
// (specClosed).
func specTextUnedited(root, head, path, text string, paths, removed []string, sides specpath.Sides) (bool, string) {
	before, present, problem := sides.Before(path)
	if problem != "" {
		return false, problem
	}
	if present && before == text {
		return true, ""
	}
	filed := specFiled(paths, removed, sides)
	closed := specClosed(root, head, paths, sides)
	if present {
		// A spec that only gains its Subsystem row adds no design: the row
		// names the component the homepage countdown counts it in. Nor does
		// one that only gains its Split from row, which the split rule
		// (specpath.ClosedStems) judges; that row passes only alone.
		unrowed, withMove, added := specstatus.ExemptRowAdded(before, text)
		if added && unrowed == before {
			return true, ""
		}
		if !withMove {
			unrowed = text
		}
		if _, only := specstatus.Relocated(before, unrowed, path, false, filed, closed); only {
			return true, ""
		}
	}
	for _, source := range removed {
		stem := specpath.Stem(source)
		if stem == "" {
			continue
		}
		old, present, problem := sides.Before(source)
		if problem != "" {
			return false, problem
		}
		if !present {
			continue
		}
		if strings.ReplaceAll(old, stem, specpath.Stem(path)) == text {
			return true, ""
		}
		// The same file name removed from another bucket is this spec moving.
		if filepath.Base(source) != filepath.Base(path) {
			continue
		}
		// A move may add the Subsystem row too, so the moved text is judged
		// without the row it gained. A Split from row never rides a move.
		unrowed, withMove, _ := specstatus.ExemptRowAdded(old, text)
		if !withMove {
			unrowed = text
		}
		if _, only := specstatus.Relocated(old, unrowed, path, true, filed, closed); only {
			return true, ""
		}
	}
	return false, ""
}

// specClosed answers the relocation rule's check of a closed citation for
// this commit: no path the commit carries files a spec of the closed spec's
// file name, and specstatus.ClosedIn confirms the closure over head in the
// checkout at root, within closedCitationTimeout. A side or a git that cannot
// answer confirms nothing, so the spec is judged as an edit.
func specClosed(root, head string, paths []string, sides specpath.Sides) specstatus.Closed {
	return func(target, commit string) bool {
		name := filepath.Base(target)
		for _, carried := range paths {
			if filepath.Base(carried) != name {
				continue
			}
			if !specpath.IsSpec(carried) {
				continue
			}
			_, held, problem := sides.After(carried)
			if problem != "" {
				return false
			}
			if held {
				return false
			}
		}
		timeout, cancel := context.WithTimeout(context.Background(), closedCitationTimeout)
		defer cancel()
		closed, err := specstatus.ClosedIn(timeout, root, head, target, commit)
		if err != nil {
			return false
		}
		return closed
	}
}

// closedCitationTimeout bounds the git reads of one closed-citation check.
const closedCitationTimeout = 30 * time.Second

// specFiled answers, for the relocation rule, whether a spec is filed at a
// path once this commit lands: the commit carries a text there, or HEAD holds
// one and the commit leaves it. A path the commit removes holds nothing, and a
// side that cannot be read confirms nothing.
func specFiled(paths, removed []string, sides specpath.Sides) func(cited string) bool {
	return func(cited string) bool {
		if slices.Contains(removed, cited) {
			return false
		}
		side := sides.Before
		if slices.Contains(paths, cited) {
			side = sides.After
		}
		_, held, problem := side(cited)
		if problem != "" {
			return false
		}
		return held
	}
}
