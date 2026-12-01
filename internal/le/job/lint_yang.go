// Design: docs/architecture/testing/verify-freshness-scope.md -- a scoped PASS judged by content.

package job

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// LintYANGInputs is the artifact inventory validated before go list. Its zero
// value admits no ignored input, including in fixtures without a generator.
type LintYANGInputs struct {
	artifacts map[string]string
}

// PrepareLintYANGInputs ensures the current source cache and captures the
// exact generated files it owns. Each lint flavor uses this same inventory.
func PrepareLintYANGInputs(ctx context.Context, root string) (LintYANGInputs, error) {
	_, err := os.Stat(filepath.Join(root, yangglue.CompilerCacheMarker))
	// refuse-by-default: guards PrepareLintYANGInputs -- older trees and lint fixtures lack the standalone generator.
	if errors.Is(err, fs.ErrNotExist) {
		return LintYANGInputs{}, nil
	}
	if err != nil {
		return LintYANGInputs{}, err
	}
	prepared, err := yangglue.EnsureBuildCache(ctx, root)
	if err != nil {
		return LintYANGInputs{}, err
	}
	hashes, err := yangglue.ReadCompiledCacheArtifactHashes(root)
	if err != nil {
		return LintYANGInputs{}, err
	}
	if len(hashes) != len(prepared.Artifacts) {
		return LintYANGInputs{}, errors.New("compiled YANG manifest changed during lint preparation")
	}
	for _, path := range prepared.Artifacts {
		if _, found := hashes[path]; !found {
			return LintYANGInputs{}, fmt.Errorf("compiled YANG manifest changed during lint preparation: %s", path)
		}
	}
	return LintYANGInputs{artifacts: hashes}, nil
}

// CheckSnapshot binds the verified compiler population to the first plan
// measurement. A cache edit between preparation and planning refuses it.
func (inputs LintYANGInputs) CheckSnapshot(snapshot InputSnapshot) error {
	for path, digest := range inputs.artifacts {
		if snapshot.dirty[path] != digest {
			return fmt.Errorf("compiled YANG lint input %s changed during preparation", path)
		}
	}
	return nil
}

// inputPathsForLabel combines Git's population with the lint generator's
// published inventory. It returns the generated paths separately so callers
// can avoid following a replacement symlink before reading their contents.
func inputPathsForLabel(root, commit, label string) ([]string, map[string]string, error) {
	paths, err := changedPaths(root, commit)
	if err != nil {
		return nil, nil, err
	}
	if label != LintLabel {
		return paths, nil, nil
	}
	generated, err := yangglue.ReadCompiledCacheArtifactHashes(root)
	if err != nil {
		return nil, nil, err
	}
	if len(generated) == 0 {
		return paths, nil, nil
	}
	generated[yangglue.CompiledCacheManifest] = ""
	for path := range generated {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return slices.Compact(paths), generated, nil
}

func generatedInputFingerprint(root, rel string) (string, error) {
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve checkout for generated lint input %s: %w", rel, err)
	}
	path := filepath.Join(canonicalRoot, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	// refuse-by-default: guards generatedInputFingerprint -- an absent file is a measured deletion.
	if errors.Is(err, fs.ErrNotExist) {
		return strings.TrimSpace(missingFile), nil
	}
	if err != nil {
		return "", fmt.Errorf("stat generated lint input %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("generated lint input %s is not a regular file", rel)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve generated lint input %s: %w", rel, err)
	}
	if canonical != path {
		return "", fmt.Errorf("generated lint input %s resolves through a symlink", rel)
	}
	return inputFingerprint(canonicalRoot, rel)
}

func labelInputFingerprint(root, rel string, generated map[string]string) (string, error) {
	if _, owned := generated[rel]; owned {
		return generatedInputFingerprint(root, rel)
	}
	return inputFingerprint(root, rel)
}
