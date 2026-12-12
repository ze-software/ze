// Design: docs/architecture/testing/verify-freshness-scope.md -- the graph holds no package git ignores
// Related: selector.go -- the selector that walks the graph this file prunes
package repochanged

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// dropIgnoredPackages removes from the graph every package whose directory git
// ignores, such as a copy of the sources kept under backups/.
//
// go list ./... reports such a directory as a package of this module whenever
// it holds no go.mod of its own. A copy that imports a changed package is then
// its importer, and the reverse walk selected it: `le go lint run changed`
// refused it as a lint input its fingerprint excludes, and a scoped verify
// tested code that no commit can carry and no build of the product compiles.
// The graph is the producer of every scoped answer, so the copy leaves it here.
func dropIgnoredPackages(root string, graph *packageGraph) error {
	ignored, err := ignoredPackageDirs(root, graph)
	if err != nil {
		return err
	}
	graph.without(ignored)
	return nil
}

// ignoredPackageDirs asks git which of the graph's package directories it
// ignores. The module root is never asked: it is the checkout itself.
func ignoredPackageDirs(root string, graph *packageGraph) (map[string]bool, error) {
	if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// refuse-by-default: guards dropIgnoredPackages -- a root that is not the top of a git work tree has no ignore rules of its own, so every package go list reported stays
			return map[string]bool{}, nil
		}
		return nil, fmt.Errorf("find the git work tree at %s: %w", root, err)
	}
	var input bytes.Buffer
	for dir := range graph.pathOf {
		if dir == "" {
			continue
		}
		input.WriteString(dir)
		input.WriteByte(0)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitDeadline)
	defer cancel()

	//nolint:gosec // every argument is a literal; only the directory and stdin vary
	cmd := exec.CommandContext(ctx, "git", "check-ignore", "-z", "--stdin")
	cmd.Dir = root
	cmd.Stdin = &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if exit, isExit := errors.AsType[*exec.ExitError](err); isExit {
		// refuse-by-default: guards dropIgnoredPackages -- exit 1 is git check-ignore's verdict that it ignores no package directory
		if exit.ExitCode() == 1 {
			return map[string]bool{}, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("git check-ignore in %s: %w: %s", root, errors.Join(err, ctx.Err()), strings.TrimSpace(stderr.String()))
	}
	ignored := map[string]bool{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		if entry == "" {
			continue
		}
		ignored[entry] = true
	}
	if len(ignored) == 0 {
		return nil, fmt.Errorf("git check-ignore in %s reported ignored package directories and named none", root)
	}
	return ignored, nil
}

// without removes the packages in dirs from the graph, both as packages and
// as the importers of others, so no walk can select one.
func (g *packageGraph) without(dirs map[string]bool) {
	removed := map[string]bool{}
	for dir := range dirs {
		importPath, listed := g.pathOf[dir]
		if !listed {
			continue
		}
		removed[importPath] = true
		delete(g.pathOf, dir)
		delete(g.dirOf, importPath)
		delete(g.importers, importPath)
		delete(g.testImporters, importPath)
	}
	isRemoved := func(importPath string) bool { return removed[importPath] }
	for _, edges := range []map[string][]string{g.importers, g.testImporters} {
		for importPath, importers := range edges {
			edges[importPath] = slices.DeleteFunc(importers, isRemoved)
		}
	}
}
