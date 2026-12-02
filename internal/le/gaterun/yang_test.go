// Design: docs/architecture/config/yang-config-design.md -- build-time YANG cache admission.
// Related: yang.go -- gate command YANG cache preflight.

package gaterun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// VALIDATES: Direct Go compile/test/vet/run gate commands prepare the built-in
// YANG cache for the Ze checkout they target, while non-Go commands, foreign
// modules, metadata queries, and bootstrap generator calls skip preparation.
// PREVENTS: Fresh-checkout `le test unit`, `le test integration`, and
// `le test integration docker-peers` runs failing for lack of generated YANG.
func TestPrepareGoYANGCoversGateCommandsAndSkipsNonTargets(t *testing.T) {
	base := t.TempDir()
	for _, file := range []string{
		"current/go.mod",
		"current/feature-gates.txt",
		"current/" + yangglue.CompilerCacheMarker,
		"current/foreign/go.mod",
		"old/go.mod",
		"old/feature-gates.txt",
	} {
		path := filepath.Join(base, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wantRoot, err := filepath.EvalSymlinks(filepath.Join(base, "current"))
	if err != nil {
		t.Fatal(err)
	}

	var prepared []string
	old := ensureBuildCacheFn
	ensureBuildCacheFn = func(_ context.Context, root string) (yangglue.DaemonYANGInputs, error) {
		prepared = append(prepared, root)
		return yangglue.DaemonYANGInputs{}, nil
	}
	t.Cleanup(func() { ensureBuildCacheFn = old })

	cases := []struct {
		name string
		dir  string
		argv []string
		want bool
	}{
		{"go test", "current", []string{"go", "test", "./..."}, true},
		{"go build", "current", []string{"go", "build", "./cmd/ze"}, true},
		{"go vet", "current", []string{"go", "vet", "./internal/install/..."}, true},
		{"go -C test", "", []string{"go", "-C", "current", "test", "./..."}, true},
		{"go -C= test", "", []string{"go", "-C=current", "test", "./..."}, true},
		{"go run app", "current", []string{"go", "run", "./cmd/ze"}, true},
		{"go env metadata", "current", []string{"go", "env", "GOFLAGS"}, false},
		{"non-go command", "current", []string{"sh", "-c", "true"}, false},
		{"older checkout", "old", []string{"go", "test", "./..."}, false},
		{"foreign nested module", "current/foreign", []string{"go", "test", "./..."}, false},
		{"explicit generator", "current", []string{"go", "run", "-mod", "vendor", "./" + yangGeneratorPath, "ensure"}, false},
		{"explicit stdpatch", "current", []string{"go", "run", "./" + stdpatchProgramPath}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prepared = nil
			if err := prepareGoYANG(t.Context(), tc.argv, filepath.Join(base, tc.dir)); err != nil {
				t.Fatalf("prepareGoYANG: %v", err)
			}
			var want []string
			if tc.want {
				want = []string{wantRoot}
			}
			if !slices.Equal(prepared, want) {
				t.Fatalf("prepared roots = %v, want %v", prepared, want)
			}
		})
	}
}

// VALIDATES: Stream and StreamContext stop before starting `go` when compiled
// YANG cache preparation fails.
// PREVENTS: A broken YANG source producing a cascade of missing-package compiler
// errors instead of reporting the cache preparation failure directly.
func TestStreamStopsBeforeGoWhenYANGPreparationFails(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"go.mod", "feature-gates.txt", yangglue.CompilerCacheMarker} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	old := ensureBuildCacheFn
	ensureBuildCacheFn = func(context.Context, string) (yangglue.DaemonYANGInputs, error) {
		return yangglue.DaemonYANGInputs{}, errors.New("yang cache preparation refused")
	}
	t.Cleanup(func() { ensureBuildCacheFn = old })

	// Use an empty PATH so a bug that skips preparation would return CannotStart (127)
	// rather than the preparation refusal exit code (1).
	if code := Stream([]string{"go", "test", "./..."}, root, []string{"PATH="}); code != 1 {
		t.Fatalf("Stream answered %d, want 1 from YANG preparation failure", code)
	}
	if code, _ := StreamContext(t.Context(), []string{"go", "test", "./..."}, root, []string{"PATH="}); code != 1 {
		t.Fatalf("StreamContext answered %d, want 1 from YANG preparation failure", code)
	}
}
