// Design: docs/architecture/le-tooling.md -- the files a named change touches
// Overview: pages.go -- asks for the change and derives its pages
// Related: subject.go -- the validated subject a change is read for

package docpages

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
	"github.com/ze-software/ze/internal/le/gitenv"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// change is the files a subject touches, never none, and what it reached in
// the Go files among them that a source link names a symbol of.
type change struct {
	files   []string
	touched map[string]docreach.Touched
}

// changeOf reads the change selected names. linked holds the paths a source
// link names a symbol of: no other file needs its symbols read.
func changeOf(root string, selected subject, linked map[string]bool) (change, error) {
	switch named := selected.(type) {
	case specSubject:
		return changeOfSpec(root, named, linked)
	case commitSubject:
		return changeOfCommit(root, named, linked)
	case directorySubject:
		return changeOfDirectory(root, named, linked)
	}
	panic("BUG: docpages: changeOf was given a subject it does not read")
}

// changeOfSpec reads the commits attributed to a spec. One with none is
// refused: a misspelled stem would otherwise read as a spec that reaches no
// page.
func changeOfSpec(root string, spec specSubject, linked map[string]bool) (change, error) {
	population, err := commit.SpecWorkPopulation(root, spec.stem, "HEAD")
	if err != nil {
		return change{}, opererr.Wrap(err, "the commits of spec "+spec.stem+" cannot be read",
			"the change is every file those commits touched", "./le doc pages list spec "+spec.stem)
	}
	if len(population.Commits) == 0 {
		return change{}, opererr.New("no commit reachable from HEAD is attributed to spec "+spec.stem,
			"a commit is attributed by the line Spec-work: "+spec.stem+" in its message, and the match is exact; "+
				"a spec renamed or split since then keeps its earlier name there",
			"name one of its commits instead: "+fixCommit)
	}
	return changeOfCommits(root, spec, population.Commits, population.Paths, linked)
}

// changeOfCommit reads one commit against its first parent.
func changeOfCommit(root string, named commitSubject, linked map[string]bool) (change, error) {
	names, err := gitQuery(root, "diff-tree", "--root", "-r", "-z", "--no-renames", "--name-only", "--no-commit-id",
		"--diff-merges=first-parent", named.id, "--")
	if err != nil {
		return change{}, opererr.Wrap(err, "the files of commit "+named.id+" cannot be read",
			"the change is the files that commit touched", fixCommit)
	}
	return changeOfCommits(root, named, []string{named.id}, splitNames(names), linked)
}

// changeOfDirectory reads every file under one directory as changed whole.
// A file git ignores is not part of the checkout.
func changeOfDirectory(root string, directory directorySubject, linked map[string]bool) (change, error) {
	names, err := gitQuery(root, "--literal-pathspecs", "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--", directory.path)
	if err != nil {
		return change{}, opererr.Wrap(err, "the files under "+directory.path+" cannot be listed",
			"the change is every file under that directory", fixPath)
	}
	files, err := filesOf(directory, splitNames(names))
	if err != nil {
		return change{}, err
	}
	touched := map[string]docreach.Touched{}
	for _, file := range files {
		if linked[file] {
			touched[file] = docreach.Touched{Whole: true}
		}
	}
	return change{files: files, touched: touched}, nil
}

func changeOfCommits(root string, selected subject, commits, names []string, linked map[string]bool) (change, error) {
	files, err := filesOf(selected, names)
	if err != nil {
		return change{}, err
	}
	touched, err := touchedIn(root, commits, files, linked)
	if err != nil {
		return change{}, opererr.Wrap(err, "the symbols "+selected.String()+" changed cannot be read",
			"a page whose source link names one of them is listed first", fixCommit)
	}
	return change{files: files, touched: touched}, nil
}

// filesOf answers names sorted and each once, and refuses a subject with none.
func filesOf(selected subject, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, opererr.New(selected.String()+" touches no file",
			"the pages are found from the files of the change", fixCommit)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// touchedIn answers what commits reached in each linked file of files: the
// declarations each commit changed, read from that commit's own copy. A file
// the checkout no longer holds was reached whole.
func touchedIn(root string, commits, files []string, linked map[string]bool) (map[string]docreach.Touched, error) {
	touched := map[string]docreach.Touched{}
	for _, file := range files {
		if !linked[file] {
			continue
		}
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		touched[file] = docreach.Touched{Whole: err != nil, Names: map[string]bool{}}
	}
	if len(touched) == 0 {
		return touched, nil
	}
	for _, id := range commits {
		parents, err := gitQuery(root, "rev-list", "--parents", "-n", "1", id, "--")
		if err != nil {
			return nil, err
		}
		// The commit that starts a history has nothing before it to compare
		// with, so it reached every file whole.
		if len(strings.Fields(parents)) == 1 {
			for file := range touched {
				touched[file] = docreach.Touched{Whole: true}
			}
			return touched, nil
		}
		lines, err := repochanged.LinesInCommit(root, id)
		if err != nil {
			return nil, err
		}
		if err := addTouched(root, id, lines, touched); err != nil {
			return nil, err
		}
	}
	return touched, nil
}

// addTouched adds to touched the declarations that lines, the lines one commit
// changed, reach in that commit's copy of each file.
func addTouched(root, id string, lines repochanged.ChangedLines, touched map[string]docreach.Touched) error {
	for file, reached := range touched {
		if reached.Whole {
			continue
		}
		if len(lines[file]) == 0 {
			continue
		}
		body, err := gitQuery(root, "show", id+":"+file)
		if err != nil {
			return err
		}
		names, readable := docindex.TouchedSymbolsIn(file, []byte(body), lines)
		if !readable {
			touched[file] = docreach.Touched{Whole: true}
			continue
		}
		for name := range names {
			reached.Names[name] = true
		}
	}
	return nil
}

// splitNames answers the names of a NUL-separated list.
func splitNames(list string) []string {
	var names []string
	for name := range strings.SplitSeq(list, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// gitQuery runs one read-only git query at root and answers what it printed.
// Its error carries git's own message.
func gitQuery(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitDeadline)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed read-only queries; every value is one argv operand.
	command.Dir = root
	command.Env = gitenv.ReadOnly(os.Environ())
	output, err := command.Output()
	if err != nil {
		if exit, exited := errors.AsType[*exec.ExitError](err); exited {
			err = errors.New(err.Error() + ": " + strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return string(output), nil
}
