// Design: docs/contributing/committing.md -- the change-set checks `./le commit create` runs
//
// Related: changecheck/changecheck.go -- the seam each check registers into

package commit

import (
	"context"
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/commit/hunks"
	"github.com/ze-software/ze/internal/le/repo/objects"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// changeCheckRefusal runs every check registered in changecheck over the
// commit being prepared and refuses it with their refusal texts. This code
// names no check: a check registers from its own package, and the
// composition root links it.
//
// After reads the carried selection (selection.Read), so a `hunks` commit is
// judged on the blob it carries, never on the working-tree file, and Before
// reads the tree the commit starts from (head), as dependencyRefusal does.
func changeCheckRefusal(change changecheck.Change) error {
	return judgeChange(change, changecheck.Registered())
}

// runChangeChecks is changeCheckRefusal over a given check list, so a test
// judges a fixture check without the composition root. The fixture commit
// removes no path, selects no hunks and starts from HEAD.
func runChangeChecks(root string, paths []string, checks []changecheck.Check) error {
	return judgeChange(changeOf(root, paths, nil, nil, "HEAD"), checks)
}

// changeOf is the commit being prepared as a check reads it. Create fills
// OwnerWords on it after the owner terminal admitted them. A path in removed
// stays on disk until the commit script lands (committing.md, "remove"), so
// After answers absent for removed paths instead of reading the working tree.
func changeOf(root string, paths, removed []string, selection hunks.Selection, head string) changecheck.Change {
	sides := workingTreeSides(root, head, selection)
	after := sideReader(sides.After)
	if len(removed) > 0 {
		removedSet := make(map[string]struct{}, len(removed))
		for _, path := range removed {
			removedSet[path] = struct{}{}
		}
		baseAfter := after
		after = func(path string) (string, bool, error) {
			if _, isRemoved := removedSet[path]; isRemoved {
				return "", false, nil
			}
			return baseAfter(path)
		}
	}
	return changecheck.Change{
		Root:    root,
		Paths:   paths,
		Removed: removed,
		Before:  sideReader(sides.Before),
		BeforeUnder: func(dir string) (map[string]string, error) {
			return committedUnder(root, head, dir)
		},
		After: after,
	}
}

// judgeChange runs checks over change and refuses it with their texts.
func judgeChange(change changecheck.Change, checks []changecheck.Check) error {
	if len(checks) == 0 {
		return nil
	}
	refusals, err := changecheck.Run(change, checks)
	if err != nil {
		return couldNotRun(err)
	}
	if len(refusals) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	for position, refusal := range refusals {
		if position > 0 {
			tb.Byte('\n')
		}
		tb.Str("./le ").Str(refusal.Check).Str(" refused what this commit adds:\n").Str(refusal.Text)
	}
	return errors.New(tb.String())
}

// committedUnder answers every regular file revision holds under dir, read in
// one listing and one blob batch rather than a git call per path. An empty
// revision is a parent with no commit yet, which holds nothing, as
// committedText answers for one path.
func committedUnder(root, revision, dir string) (map[string]string, error) {
	held := map[string]string{}
	if revision == "" {
		return held, nil
	}
	ctx := context.Background()
	tree, err := objects.ResolveTree(ctx, root, revision)
	if err != nil {
		return nil, err
	}
	entries, err := objects.List(ctx, root, tree)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	var paths, ids []string
	for _, entry := range entries {
		if !entry.Regular() {
			continue
		}
		if !strings.HasPrefix(entry.Path, prefix) {
			continue
		}
		paths = append(paths, entry.Path)
		ids = append(ids, entry.ID)
	}
	blobs, err := objects.Read(ctx, root, ids)
	if err != nil {
		return nil, err
	}
	for position, path := range paths {
		held[path] = string(blobs[position])
	}
	return held, nil
}

// sideReader adapts one commit side to the seam's Side, turning a read
// problem into an error a check cannot mistake for an absent file. The side's
// own present flag is passed through, so an absent path stays absent.
func sideReader(side specpath.Side) changecheck.Side {
	return func(path string) (string, bool, error) {
		text, present, problem := side(path)
		if problem != "" {
			return "", false, errors.New(problem)
		}
		return text, present, nil
	}
}
