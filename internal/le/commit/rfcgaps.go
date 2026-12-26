// Design: docs/contributing/committing.md -- the RFC gaps gate of ./le commit create
// Related: prepare.go -- Create, which calls this gate directly after departureRefusal
// Related: designapproval.go -- departureRefusal and closedSpecPath, the closure gate this one follows
// Related: ../rfc/gapitems.go -- JudgeGaps, the one answer of what an item still owes
// Related: ../spec/status/specstatus.go -- RFCGaps, the one parser of the cell
//
// rfcgaps.go refuses a commit that closes a spec while an item of its
// `RFC gaps` row still owes work, or that drops such an item from the row of a
// spec it carries. The item passes when a spec the commit leaves open names it,
// so one test covers a row that kept it, a move, a rename, a split and a
// transfer to another spec.

package commit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	"github.com/ze-software/ze/internal/le/repo/export"
	"github.com/ze-software/ze/internal/le/rfc"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// gapExportMax bounds one export of a tree. It is a guard against a hung git,
// never a budget a loaded machine exceeds.
const gapExportMax = 5 * time.Minute

// retirementDir is where a paragraph that retires a requirement id is written.
const retirementDir = "standards/rfc/corrections/"

// gapClaim is what one spec's `RFC gaps` row named at the parent.
type gapClaim struct {
	spec    string // the path the parent held the spec at
	closing bool   // the commit closes the spec
	items   []string
}

// rfcGapsRefusal judges every spec whose `RFC gaps` row, as the parent held
// it, names an item no spec names in the tree the commit leaves. Each such item
// must owe nothing in that tree. A commit that leaves every item named pays for
// no figure.
func rfcGapsRefusal(root string, paths, removed []string, selection hunks.Selection, content prospectiveContent) error {
	claims, err := parentGapClaims(root, paths, removed, selection, content)
	if err != nil {
		return err
	}
	claims, named, err := unownedGapClaims(root, paths, content.tree, claims)
	if err != nil {
		return err
	}
	if len(claims) == 0 {
		return nil
	}
	judged, err := judgeGapClaims(root, content, claims)
	if err != nil {
		return err
	}
	var problems []string
	for _, claim := range claims {
		for _, item := range claim.items {
			verdict, owed := judged[item], []rfc.GapRow(nil)
			for _, row := range verdict.Owed {
				if !gapNamed(named, row.ID) {
					owed = append(owed, row)
				}
			}
			switch {
			case verdict.Unlisted:
				// Dropping an item that the parent's summaries do not list
				// either corrects a misspelled id. A closure corrects nothing.
				if claim.closing || verdict.listedBefore {
					problems = append(problems, unlistedGapProblem(claim, item).Error())
				}
			case verdict.Unwalked, len(owed) != 0:
				problems = append(problems, openGapProblem(claim, item, verdict.Unwalked, owed).Error())
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "\n\n"))
}

// parentGapClaims reads the row of every spec the commit carries or removes,
// as the parent held it. A spec the parent did not hold claims nothing.
func parentGapClaims(root string, paths, removed []string, selection hunks.Selection, content prospectiveContent) ([]gapClaim, error) {
	stem, err := closedSpecStem(paths, removed, workingTreeSides(root, content.before, selection))
	if err != nil {
		return nil, err
	}
	closed := ""
	if stem != "" {
		path, found := closedSpecPath(removed, stem)
		if !found {
			return nil, couldNotRun(errors.New("the closed spec spec-" + stem + ".md is not among the removed paths"))
		}
		closed = path
	}
	var claims []gapClaim
	for _, path := range unique(slices.Concat(paths, removed)) {
		if _, isSpec := specpath.HistoricalBucket(path); !isSpec {
			continue
		}
		items, err := gapItemsAt(root, content.before, path)
		if err != nil {
			return nil, err
		}
		if len(items) != 0 {
			claims = append(claims, gapClaim{spec: path, closing: path == closed, items: items})
		}
	}
	return claims, nil
}

// gapItemsAt answers the `RFC gaps` items of the spec at path in treeish, and
// none when treeish holds no such file.
func gapItemsAt(root, treeish, path string) ([]string, error) {
	text, present, problem := committedText(root, treeish, path)
	if problem != "" {
		return nil, couldNotRun(errors.New("read the RFC gaps row of " + path + ": " + problem))
	}
	// refuse-by-default: guards parentGapClaims -- a spec the parent does not hold is new, so its row lost no item, and a removed one names none in the resulting tree
	if !present {
		return nil, nil
	}
	return specstatus.RFCGaps([]byte(text), path, nil), nil
}

// unownedGapClaims leaves out of claims every item some spec in tree names,
// and answers what is left with everything the specs of tree name. Every spec
// file in a current bucket is open, one marked done too, because its own
// closure is judged when its file is removed.
//
// The specs the commit carries are read first: a commit that leaves their rows
// as they were, which is nearly every one, reads no other spec.
func unownedGapClaims(root string, paths []string, tree string, claims []gapClaim) ([]gapClaim, []string, error) {
	var named []string
	for _, path := range paths {
		if !specpath.IsSpec(path) {
			continue
		}
		items, err := gapItemsAt(root, tree, path)
		if err != nil {
			return nil, nil, err
		}
		named = append(named, items...)
	}
	claims = withoutNamedGaps(claims, named)
	if len(claims) == 0 {
		return nil, named, nil
	}
	held, err := committedUnder(root, tree, specpath.Root)
	if err != nil {
		return nil, nil, couldNotRun(errors.New("read the specs this commit leaves, to find who owns the RFC gaps it drops: " + err.Error()))
	}
	for path, text := range held {
		if specpath.IsSpec(path) {
			named = append(named, specstatus.RFCGaps([]byte(text), path, nil)...)
		}
	}
	return withoutNamedGaps(claims, named), named, nil
}

// withoutNamedGaps answers claims with the items named covers left out, and
// without the claims that leaves empty.
func withoutNamedGaps(claims []gapClaim, named []string) []gapClaim {
	var left []gapClaim
	for _, claim := range claims {
		var items []string
		for _, item := range claim.items {
			if !gapNamed(named, item) {
				items = append(items, item)
			}
		}
		if len(items) != 0 {
			left = append(left, gapClaim{spec: claim.spec, closing: claim.closing, items: items})
		}
	}
	return left
}

// gapNamed reports whether one of named is item, or the whole RFC item
// belongs to.
func gapNamed(named []string, item string) bool {
	return slices.ContainsFunc(named, func(one string) bool { return rfc.GapNames(one, item) })
}

// judgedGap is what one item owes in the tree the commit leaves.
type judgedGap struct {
	rfc.GapItem
	// listedBefore says that the parent's summaries list an Unlisted item. It
	// is read only for an item a carried spec drops, never for a closure.
	listedBefore bool
}

// judgeGapClaims answers every item of claims, by name. The parent's tree is
// read only when a carried spec drops an item the resulting tree does not
// list.
func judgeGapClaims(root string, content prospectiveContent, claims []gapClaim) (map[string]judgedGap, error) {
	var items []string
	for _, claim := range claims {
		items = append(items, claim.items...)
	}
	items = unique(items)
	var verdicts []rfc.GapItem
	if err := readExportedTree(root, content.tree, items, func(tree string) (err error) {
		verdicts, err = rfc.JudgeGaps(tree, items)
		return err
	}); err != nil {
		return nil, err
	}
	judged := make(map[string]judgedGap, len(verdicts))
	for _, verdict := range verdicts {
		judged[verdict.Name] = judgedGap{GapItem: verdict}
	}
	var dropped []string
	for _, claim := range claims {
		if claim.closing {
			continue
		}
		for _, item := range claim.items {
			if judged[item].Unlisted {
				dropped = append(dropped, item)
			}
		}
	}
	if len(dropped) == 0 {
		return judged, nil
	}
	var listed []string
	if err := readExportedTree(root, content.before, dropped, func(tree string) (err error) {
		listed, err = rfc.ListedGaps(tree, dropped)
		return err
	}); err != nil {
		return nil, err
	}
	for _, item := range listed {
		verdict := judged[item]
		verdict.listedBefore = true
		judged[item] = verdict
	}
	return judged, nil
}

// readExportedTree exports treeish into a directory private to this call,
// hands it to read, and removes it before it answers. Any failure means that
// items were not judged, so it is an operation that could not run.
func readExportedTree(root, treeish string, items []string, read func(tree string) error) error {
	if err := exportTree(root, treeish, read); err != nil {
		var problem textbuf.Buffer
		problem.Str("the RFC gaps ").Join(items, ", ").Str(" could not be judged")
		return couldNotRun(opererr.Wrap(err, problem.String(),
			"nothing says whether they are finished, and a check that did not run has accepted nothing",
			"repair what the line above names, then prepare the commit again"))
	}
	return nil
}

// exportTree is readExportedTree with its errors as they come.
func exportTree(root, treeish string, read func(tree string) error) (err error) {
	directory, err := os.MkdirTemp(filepath.Join(root, "tmp"), "commit-gaps-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	ctx, cancel := context.WithTimeout(context.Background(), gapExportMax)
	defer cancel()
	if err := export.CommitExcluding(ctx, root, treeish, directory, "vendor", "third_party", "website", "demos", "deploy", "features"); err != nil {
		return err
	}
	return read(directory)
}

// openGapProblem refuses an item that still owes work: its walk when unwalked,
// and each row of owed. An edit is offered first the fix that costs nothing,
// keeping the item in the row.
func openGapProblem(claim gapClaim, item string, unwalked bool, owed []rfc.GapRow) *opererr.Error {
	var problem textbuf.Buffer
	if claim.closing {
		problem.Str("closing ").Str(claim.spec).Str(" leaves the RFC gap ").Str(item).Str(" open: ")
	} else {
		problem.Str("this commit drops the RFC gap ").Str(item).Str(" from ").Str(claim.spec).Str(" while it is open: ")
	}
	if unwalked {
		problem.Str(item).Str(" still owes its walk, because it has no valid extraction sign-off (./le rfc extraction create stem ").
			Str(item).Str(" starts one)")
	}
	for position, row := range owed {
		if position != 0 || unwalked {
			problem.Str("; ")
		}
		writeOwedRow(&problem, row)
	}
	var fix textbuf.Buffer
	if !claim.closing {
		// claim.spec is the parent's path, which a move or a split leaves, so
		// the row is named without one.
		fix.Str("put ").Str(item).Str(" back in the `RFC gaps` row of the spec, or ")
	}
	fix.Str("finish ").Str(item).Str(", or add ").Str(item).
		Str(" to the `RFC gaps` row of the open spec that takes it over and to the `Work Not Done` table of ").
		Str(claim.spec).Str(", then prepare the commit again")
	return opererr.New(problem.String(),
		"no open spec names it, so the count of the work left to do would drop while the work is not done",
		fix.String())
}

// writeOwedRow words what one row still owes.
func writeOwedRow(problem *textbuf.Buffer, row rfc.GapRow) {
	problem.Str(row.ID)
	switch row.Owes {
	case rfc.GapOwesZeCode:
		problem.Str(" still owes Ze code")
	case rfc.GapOwesOSTest:
		problem.Str(" still owes a test of the layer under Ze")
	case rfc.GapOwesUnsettled:
		problem.Str(" sums ").Str(row.Through).Str(", which nothing settles: no summary lists it, its RFC is not enrolled, or it sums itself")
		return
	case rfc.GapOwesUnspecified:
		panic("BUG: rfc.JudgeGaps answered an owed row that owes nothing: " + row.ID)
	}
	if row.Through != "" {
		problem.Str(" through ").Str(row.Through).Str(", a row it sums")
	}
}

// unlistedGapProblem refuses an item no summary lists: at a closure, or in an
// edit when the parent's summaries still listed it.
func unlistedGapProblem(claim gapClaim, item string) *opererr.Error {
	if claim.closing {
		return opererr.New("closing "+claim.spec+" leaves the RFC gap "+item+" unanswered: no summary lists "+item,
			"a misspelled or deleted id cannot be shown to be finished, so its work could be lost",
			"correct "+item+" in the `RFC gaps` row of "+claim.spec+" in a commit before the closure, or, when the requirement "+
				"was withdrawn, write the paragraph that retires "+item+" under "+retirementDir+", then prepare the commit again")
	}
	return opererr.New("this commit drops the RFC gap "+item+" from "+claim.spec+" and its row from the summary",
		"a requirement deleted with the gap that named it is work nobody can find again",
		"put the row "+item+" back in its summary, or write the paragraph that retires "+item+" under "+retirementDir+
			", then prepare the commit again")
}
