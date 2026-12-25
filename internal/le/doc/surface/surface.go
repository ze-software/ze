// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Detail: modules.go -- the YANG half, settings
// Detail: packages.go -- the Go half, commands
//
// Package docsurface answers which YANG modules and which Go packages declare
// something an operator sees differently between two git trees. It compares two
// trees and never the disk, so another session's uncommitted file is not seen
// and a file an earlier commit removed still is.
package docsurface

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// searchBound guards the one git command this package runs itself against a git
// that hangs. It equals runBound of internal/le/repo/objects, which guards every
// other git read of a comparison and is not exported.
const searchBound = 5 * time.Minute

// Kind says what a Change names.
type Kind uint8

const (
	KindUnspecified Kind = iota
	// KindModule is a YANG module: the change is to a setting.
	KindModule
	// KindPackage is a Go package: the change is to a command declaration.
	KindPackage
)

// Difference is one place where the two sides disagree. Where names it. Before
// and After are what each side holds there, short enough for a refusal message,
// and empty on a side that holds nothing there.
type Difference struct{ Where, Before, After string }

// Change is one module or package whose declarations differ. Name is a YANG
// module name, or a package directory such as internal/component/cmd/show.
type Change struct {
	Kind        Kind
	Name        string
	Differences []Difference
}

// Compare answers the modules, then the packages, whose declarations differ
// between the git trees before and after, each group in name order. Each is a
// commit, a tree or any other revision that names a tree. A nil answer means
// that both trees were read and nothing an operator sees was found changed.
func Compare(root, before, after string) ([]Change, error) {
	t, err := newTrees(root, before, after)
	if err != nil {
		return nil, err
	}
	modules, err := compareModules(t)
	if err != nil {
		return nil, err
	}
	packages, err := comparePackages(t)
	if err != nil {
		return nil, err
	}
	return append(modules, packages...), nil
}

// Concerns reports whether a change to the file name, a slash-separated path
// from the root of the checkout, can change what Compare answers: a shipped
// YANG module or product Go. Compare answers nil for a change that touches no
// such file, so a caller that knows the paths spares itself the comparison.
func Concerns(name string) bool {
	return yangglue.IsDaemonModule(name) || isProductGo(name)
}

// side selects one of the two trees compared.
type side uint8

const (
	sideUnspecified side = iota
	sideBefore
	sideAfter
)

// trees reads the two sides of a comparison from git. Only newTrees constructs
// it. It is NOT safe for concurrent use: a read fills its cache.
type trees struct {
	root, before, after string // before and after are full tree object IDs.
	// changed holds each path that differs between the sides, in path order. A
	// path only one side holds is included.
	changed []string

	entries map[side]map[string]objects.Entry
	// members holds the regular files of each directory, in path order.
	members map[side]map[string][]string
	// texts holds each blob read, by object ID, so a file both sides share is
	// read once.
	texts map[string]string
}

func newTrees(root, before, after string) (*trees, error) {
	t := &trees{
		root:    root,
		entries: make(map[side]map[string]objects.Entry),
		members: make(map[side]map[string][]string),
		texts:   make(map[string]string),
	}
	var err error
	if t.before, err = t.open(sideBefore, before); err != nil {
		return nil, err
	}
	if t.after, err = t.open(sideAfter, after); err != nil {
		return nil, err
	}
	for name, entry := range t.entries[sideBefore] {
		if later, held := t.entries[sideAfter][name]; !held || later != entry {
			t.changed = append(t.changed, name)
		}
	}
	for name := range t.entries[sideAfter] {
		if _, held := t.entries[sideBefore][name]; !held {
			t.changed = append(t.changed, name)
		}
	}
	slices.Sort(t.changed)
	return t, nil
}

// open resolves revision to its tree and lists that tree as one side. One git
// process lists the whole tree, so what differs, what a directory holds and
// which blob a path names are all answered without another.
func (t *trees) open(s side, revision string) (string, error) {
	ctx := context.Background()
	tree, err := objects.ResolveTree(ctx, t.root, revision)
	if err != nil {
		return "", err
	}
	listed, err := objects.List(ctx, t.root, tree)
	if err != nil {
		return "", err
	}
	entries := make(map[string]objects.Entry, len(listed))
	members := make(map[string][]string)
	for _, entry := range listed {
		entries[entry.Path] = entry
		if entry.Regular() {
			directory := path.Dir(entry.Path)
			members[directory] = append(members[directory], entry.Path)
		}
	}
	for _, names := range members {
		slices.Sort(names)
	}
	t.entries[s], t.members[s] = entries, members
	return tree, nil
}

// read answers the text of one file on one side. A path that side does not
// hold as a regular file answers present=false.
//
// A file not read yet is read in one git process with those the caller asks
// for next: every changed file of its extension when it changed, and otherwise
// the files of its extension beside it.
func (t *trees) read(s side, name string) (text string, present bool, err error) {
	if _, err := t.treeOf(s); err != nil {
		return "", false, err
	}
	entry, held := t.entries[s][name]
	if !held {
		return "", false, nil
	}
	if !entry.Regular() {
		return "", false, nil
	}
	if known, cached := t.texts[entry.ID]; cached {
		return known, true, nil
	}
	companions := t.members[s][path.Dir(name)]
	if _, differs := slices.BinarySearch(t.changed, name); differs {
		companions = t.changed
	}
	names := []string{name}
	for _, companion := range companions {
		if path.Ext(companion) == path.Ext(name) {
			names = append(names, companion)
		}
	}
	if err := t.load(names); err != nil {
		return "", false, err
	}
	return t.texts[entry.ID], true, nil
}

// load reads both sides of each named file into the cache, in one git process.
func (t *trees) load(names []string) error {
	var ids []string
	wanted := make(map[string]bool)
	for _, name := range names {
		for _, s := range []side{sideBefore, sideAfter} {
			entry, held := t.entries[s][name]
			if !held {
				continue
			}
			if !entry.Regular() {
				continue
			}
			if _, cached := t.texts[entry.ID]; cached {
				continue
			}
			if wanted[entry.ID] {
				continue
			}
			wanted[entry.ID] = true
			ids = append(ids, entry.ID)
		}
	}
	blobs, err := objects.Read(context.Background(), t.root, ids)
	if err != nil {
		return err
	}
	for index, id := range ids {
		t.texts[id] = string(blobs[index])
	}
	return nil
}

// list answers the regular files directly in directory on one side, as whole
// paths read accepts, in path order. A directory that side lacks holds none.
func (t *trees) list(s side, directory string) ([]string, error) {
	if _, err := t.treeOf(s); err != nil {
		return nil, err
	}
	if path.IsAbs(directory) {
		return nil, fmt.Errorf("the directory %q is absolute; name it from the root of the checkout", directory)
	}
	return slices.Clone(t.members[s][path.Clean(directory)]), nil
}

// naming answers the .go files of one side, at any depth under the directory
// under, that hold word as a whole word, in path order. The text search finds
// comments and strings too, so an answer is a candidate to parse. The files it
// answers are read in one git process and cached for read.
func (t *trees) naming(s side, word, under string) ([]string, error) {
	if word == "" {
		return nil, errors.New("an empty word is in every file; name the identifier to search for")
	}
	if under == "" {
		return nil, errors.New("name the directory to search; the whole tree also holds the vendored modules")
	}
	tree, err := t.treeOf(s)
	if err != nil {
		return nil, err
	}
	bounded, cancel := context.WithTimeout(context.Background(), searchBound)
	defer cancel()
	output, err := searchTree(bounded, t.root, tree, word, under)
	if err != nil {
		return nil, err
	}
	if len(output) == 0 {
		return nil, nil
	}
	var names []string
	for record := range strings.SplitSeq(strings.TrimSuffix(string(output), "\x00"), "\x00") {
		name, found := strings.CutPrefix(record, tree+":")
		if !found {
			return nil, fmt.Errorf("git grep answered %q, which names no file of tree %s", record, tree)
		}
		if path.Ext(name) == ".go" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, t.load(names)
}

// searchTree answers git's list of the files under one directory of tree that
// hold word, each ended by NUL, and nothing when no file does. A search ctx
// stopped answers objects.ErrStopped, never that no file matches.
func searchTree(ctx context.Context, root, tree, word, under string) ([]byte, error) {
	started := time.Now()
	// -e keeps the word data, and what follows -- is a literal path.
	command := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", root, "--literal-pathspecs", //nolint:gosec // Fixed git argv; the tree is a resolved object ID, the word follows -e and the path follows --.
		"grep", "--no-recurse-submodules", "--no-color", "-l", "-z", "-F", "-w", "-e", word, tree, "--", under)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err == nil {
		return output, nil
	}
	if stopped := ctx.Err(); stopped != nil {
		return nil, fmt.Errorf("%w: git grep for %q ran for %s and its time ran out (%w); the repository is not damaged, "+
			"so run the command again when the machine is less loaded", objects.ErrStopped, word, time.Since(started).Round(time.Millisecond), stopped)
	}
	// Exit 1 with nothing on stderr is git's answer that no file matches.
	exit, exited := errors.AsType[*exec.ExitError](err)
	if exited && exit.ExitCode() == 1 && stderr.Len() == 0 {
		return nil, nil
	}
	return nil, fmt.Errorf("cannot search tree %s for %q: %w: %s", tree, word, err, strings.TrimSpace(stderr.String()))
}

// treeOf answers the object ID of one side.
func (t *trees) treeOf(s side) (string, error) {
	switch s {
	case sideBefore:
		return t.before, nil
	case sideAfter:
		return t.after, nil
	case sideUnspecified:
	}
	return "", fmt.Errorf("side %d is neither of the two trees compared", s)
}
