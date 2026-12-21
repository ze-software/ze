// Design: docs/contributing/rfc-conformance-gates.md -- one reader for a checkout and for the tree a commit leaves
// Related: account.go -- the accounted-for answer, read through a LeavesReader
// Related: scope_commit.go -- the scope judges, read through a LeavesReader
//
// leaves.go lets one parser and one judgment serve two trees: the checkout on
// disk, and the tree a commit leaves, which exists nowhere as files. Each
// producer that used to open a path under a checkout takes the text from here.
package rfc

import (
	"errors"
	"io/fs"
	"os"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// LeavesReader reads one root-relative, slash-separated path of a tree: the one
// a commit leaves, its parent, or a checkout. present false is a tree that does
// not hold the path. A non-nil error is a read that failed, which a caller MUST
// answer as an error rather than as an absent file.
type LeavesReader func(rel string) (text string, present bool, err error)

// treeLeaves reads the checkout at tree.
func treeLeaves(tree string) LeavesReader {
	return func(rel string) (string, bool, error) {
		raw, err := os.ReadFile(treePath(tree, rel)) // #nosec G304 -- a path under the checkout this tool was pointed at
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		return string(raw), true, nil
	}
}

// CommitLeaves reads the tree change leaves: absent where the commit removes the
// path, the carried selection where it carries one, and the parent everywhere
// else. The working tree is never read for a path the commit does not carry,
// because other sessions' edits sit there.
func CommitLeaves(change changecheck.Change) LeavesReader {
	carried := make(map[string]bool, len(change.Paths))
	for _, rel := range change.Paths {
		carried[rel] = true
	}
	removed := make(map[string]bool, len(change.Removed))
	for _, rel := range change.Removed {
		removed[rel] = true
	}
	return func(rel string) (string, bool, error) {
		if removed[rel] {
			return "", false, nil
		}
		if carried[rel] {
			return change.After(rel)
		}
		return change.Before(rel)
	}
}

// trackedLeaves reads a tree and keeps the first read that failed.
//
// A judgment asks many paths, and the parsers it calls render a failed read as
// one more thing wrong with the summary. The caller MUST ask failed before it
// uses the verdict, so an input nobody could read ends as an error and never as
// a state of the RFC. NOT safe for concurrent use.
type trackedLeaves struct {
	source LeavesReader
	failed error
}

// read is the tracked LeavesReader, for a function that takes one.
func (l *trackedLeaves) read(rel string) (string, bool, error) {
	text, present, err := l.source(rel)
	if err == nil {
		return text, present, nil
	}
	if l.failed == nil {
		l.failed = opererr.Wrap(err, rel+" cannot be read",
			"a check that could not read its input has judged nothing",
			"make "+rel+" readable, then run the same command again")
	}
	return "", false, err
}

// text answers one path's text, and false for a path the tree does not hold.
// It also answers false for a failed read, which failed then reports.
func (l *trackedLeaves) text(rel string) (string, bool) {
	text, present, err := l.read(rel)
	if err != nil {
		// refuse-by-default: guards trackedLeaves.failed -- the failure is kept there, and every caller answers it before its verdict
		return "", false
	}
	return text, present
}
