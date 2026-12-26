// Design: docs/architecture/testing/tracked-build-gate.md -- pathspec scoping for Go compile/lint exports
//
// Related: export.go -- CommitBuildInputs and CommitExcluding, which export the paths this file selects

package export

import (
	"context"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strings"
)

// buildExcludedTop lists top-level entries that hold no root-module Go source
// or embedded build assets (standards/, plan/, docs/, website/, ai/, features/,
// separate-module trees third_party/ and examples/, and tool metadata).
var buildExcludedTop = map[string]bool{
	"standards":   true,
	"third_party": true,
	"plan":        true,
	"docs":        true,
	"website":     true,
	"ai":          true,
	"features":    true,
	"examples":    true,
	".claude":     true,
	".github":     true,
	".agents":     true,
}

// buildGoOnlyDirs lists top-level directories that are overwhelmingly non-Go
// assets (such as thousands of .ci/.conf/.et fixtures under test/) while still
// holding a small number of root-module Go packages. CommitBuildInputs exports
// only the files belonging to Go package directories inside these trees.
var buildGoOnlyDirs = map[string]bool{
	"test":   true,
	"demos":  true,
	"deploy": true,
}

// buildInputsPaths returns the literal git paths of commit that a Go build,
// test compile, YANG codegen, or golangci-lint run can read. Any top-level
// entry outside buildExcludedTop and buildGoOnlyDirs (including internal/,
// cmd/, pkg/, api/, root files, and synthetic test fixture packages) is kept
// whole; vendor is omitted when skipVendor is true.
func buildInputsPaths(ctx context.Context, repo, commit string, skipVendor bool) ([]string, error) {
	top, err := lsTreeNames(ctx, repo, commit, false, nil)
	if err != nil {
		return nil, err
	}
	var selected []string
	var mixed []string
	for _, entry := range top {
		if entry == "vendor" && skipVendor {
			continue
		}
		if buildExcludedTop[entry] {
			continue
		}
		if buildGoOnlyDirs[entry] {
			mixed = append(mixed, entry)
			continue
		}
		selected = append(selected, entry)
	}
	if len(mixed) == 0 {
		return selected, nil
	}
	mixedFiles, err := lsTreeNames(ctx, repo, commit, true, mixed)
	if err != nil {
		return nil, err
	}
	selected = append(selected, goPackageFiles(mixedFiles)...)
	return selected, nil
}

// excludingTopPaths returns every top-level entry of commit except those in
// excluded.
func excludingTopPaths(ctx context.Context, repo, commit string, excluded map[string]bool) ([]string, error) {
	top, err := lsTreeNames(ctx, repo, commit, false, nil)
	if err != nil {
		return nil, err
	}
	selected := make([]string, 0, len(top))
	for _, entry := range top {
		if excluded[entry] {
			continue
		}
		selected = append(selected, entry)
	}
	return selected, nil
}

// goPackageFiles selects every file whose immediate directory contains a .go
// file and does not sit inside a nested Go module (a directory with its own
// go.mod). Keeping sibling files in each Go package directory preserves any
// package-local //go:embed inputs while dropping thousands of non-Go fixtures.
func goPackageFiles(files []string) []string {
	var nestedMods []string
	for _, file := range files {
		if path.Base(file) == "go.mod" {
			nestedMods = append(nestedMods, path.Dir(file))
		}
	}
	inNestedMod := func(dir string) bool {
		for _, modDir := range nestedMods {
			if dir == modDir {
				return true
			}
			if strings.HasPrefix(dir, modDir+"/") {
				return true
			}
		}
		return false
	}
	goDirs := map[string]bool{}
	for _, file := range files {
		if !strings.HasSuffix(file, ".go") {
			continue
		}
		dir := path.Dir(file)
		if inNestedMod(dir) {
			continue
		}
		goDirs[dir] = true
	}
	if len(goDirs) == 0 {
		return nil
	}
	var kept []string
	for _, file := range files {
		if goDirs[path.Dir(file)] {
			kept = append(kept, file)
		}
	}
	slices.Sort(kept)
	return kept
}

// lsTreeNames runs `git ls-tree --name-only` (optionally recursive) on commit.
func lsTreeNames(ctx context.Context, repo, commit string, recursive bool, paths []string) ([]string, error) {
	args := []string{"-c", "core.quotePath=false", "-C", repo, "ls-tree", "--name-only"}
	if recursive {
		args = append(args, "-r")
	}
	args = append(args, commit)
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // commit is validated non-option and paths are repo entries
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %w", commit, err)
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return nil, nil
	}
	return strings.Split(trimmed, "\n"), nil
}
