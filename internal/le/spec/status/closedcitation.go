// Design: docs/contributing/spec-workflow.md -- a closed spec is cited by its name and the commit that closed it
// Related: relocation.go -- Relocated, which accepts a closed citation only where ClosedIn confirms it
// Related: ../path/closedcitation.go -- ClosedCitation, the form these reads prove true
// Related: closed.go -- closedGit, the git runner these reads share

package specstatus

import (
	"context"
	"errors"
	"os/exec"
	"path"
	"strconv"
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// ClosedIn reports whether commit closed the spec once filed at target, as
// the tree head names shows it: head holds no spec of target's file name in
// any spec directory, current or historical; commit is a commit, spelled as
// git abbreviates it at specpath.ClosedCommitDigits; its own tree holds no
// spec of that file name either; and its diff, read with rename detection
// off, deletes target. The file name is looked for in every directory because
// a move between buckets deletes the old path too: with renames off git
// reports the move as a deletion, and with them on it would report a closure
// that adds a similar file as a rename. Only the name's absence everywhere,
// at head and at the commit, tells the closure from a move, a later closure
// included. A name that is no commit answers false. An error is a git that
// could not answer, never a no.
func ClosedIn(ctx context.Context, root, head, target, commit string) (bool, error) {
	held, err := heldAnywhere(ctx, root, head, target)
	if err != nil {
		return false, err
	}
	if held {
		return false, nil
	}
	named, err := closedGit(ctx, root, "rev-parse", "--verify", "--quiet",
		"--short="+strconv.Itoa(specpath.ClosedCommitDigits), commit+"^{commit}")
	if err != nil {
		// git answers 1 under --quiet for a name that is no commit it holds:
		// a citation naming it is false, not unanswered.
		if exit, isExit := errors.AsType[*exec.ExitError](err); isExit {
			if exit.ExitCode() == 1 {
				return false, nil
			}
		}
		return false, err
	}
	// The one spelling of the commit is git's own abbreviation at
	// ClosedCommitDigits: a longer prefix, or the full name, is another
	// spelling of the same fact.
	if strings.TrimSpace(named) != commit {
		return false, nil
	}
	// A spec moved by this commit and closed by a later one is still filed
	// in this commit's tree: the commit deleted the path, and closed nothing.
	filed, err := heldAnywhere(ctx, root, commit, target)
	if err != nil {
		return false, err
	}
	if filed {
		return false, nil
	}
	deleted, err := closedGit(ctx, root, "show", "--no-renames", "--diff-filter=D", "--name-only", "-z", "--format=",
		commit, "--")
	if err != nil {
		return false, err
	}
	for entry := range strings.SplitSeq(deleted, "\x00") {
		if strings.TrimSpace(entry) == target {
			return true, nil
		}
	}
	return false, nil
}

// ClosingCommit answers the latest commit before head that deleted target,
// abbreviated as a closed citation writes it, when ClosedIn confirms that it
// closed the spec. found is false when no commit deleted target and when the
// spec is still filed under its file name: a stale path of a filed spec is
// repaired by pointing it where the spec is, never by a closed citation. An
// error is a git that could not answer.
func ClosingCommit(ctx context.Context, root, head, target string) (commit string, found bool, err error) {
	listed, err := closedGit(ctx, root, "log", "-1", "--no-renames", "--diff-filter=D",
		"--abbrev="+strconv.Itoa(specpath.ClosedCommitDigits), "--format=%h", head, "--", target)
	if err != nil {
		return "", false, err
	}
	commit = strings.TrimSpace(listed)
	if commit == "" {
		return "", false, nil
	}
	closed, err := ClosedIn(ctx, root, head, target, commit)
	if err != nil {
		return "", false, err
	}
	return commit, closed, nil
}

// heldAnywhere reports whether the tree revision names holds a file of
// target's name at target or in any spec directory, current or historical.
// One `git ls-tree` answers it.
func heldAnywhere(ctx context.Context, root, revision, target string) (bool, error) {
	name := path.Base(target)
	dirs := specpath.HistoricalDirs()
	candidates := make([]string, 0, 6+len(dirs))
	candidates = append(candidates, "ls-tree", "-z", "--name-only", revision, "--", target)
	for _, dir := range dirs {
		candidates = append(candidates, dir+"/"+name)
	}
	listed, err := closedGit(ctx, root, candidates...)
	if err != nil {
		return false, err
	}
	return strings.Trim(listed, "\x00") != "", nil
}
