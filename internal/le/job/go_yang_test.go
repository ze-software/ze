// Design: docs/architecture/config/yang-config-design.md -- build-time YANG cache admission.

package job

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// VALIDATES: Go jobs prepare the cache for the module they compile.
// PREVENTS: preparing another checkout or regenerating during a source check.
func TestGoYANGPreparation(t *testing.T) {
	t.Setenv("MAKEFLAGS", "")
	base := t.TempDir()
	for _, file := range []string{
		"current/go.mod", "current/feature-gates.txt", "current/" + yangCacheSource,
		"current/foreign/go.mod",
		"old/go.mod", "old/feature-gates.txt", "old/internal/component/config/yang/generate.go",
	} {
		path := filepath.Join(base, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(filepath.Join(base, "current"))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		dir  string
		argv []string
		want bool
	}{
		{"build", "current", []string{"go", "build", "./cmd/ze"}, true},
		{"run", "current", []string{"go", "run", "./cmd/ze"}, true},
		{"test", "", []string{"go", "-C=current", "test", "./..."}, true},
		{"fuzz", "", []string{"go", "-C", "current", "test", "-fuzz", "FuzzConfig"}, true},
		{"vet", "current", []string{"go", "vet", "./cmd/ze"}, true},
		{"old source checkout", "old", []string{"go", "build", "./cmd/ze"}, false},
		{"foreign nested module", "current/foreign", []string{"go", "test"}, false},
		{"metadata", "current", []string{"go", "env", "GOFLAGS"}, false},
		{"explicit generator check", "current", []string{"go", "run", "-mod", "vendor", "./" + yangGeneratorPath, "check"}, false},
		{"explicit stdpatch bootstrap", "current", []string{"go", "run", "./" + stdpatchProgramPath}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			environ := []string{"PATH=/keep", "CGO_ENABLED=1", "GOOS=plan9", "GOARCH=386", "GOAMD64=v4"}
			prep, err := PrepareGoYANG(tc.argv, filepath.Join(base, tc.dir), environ)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.want {
				if prep != nil {
					t.Fatalf("unexpected generator command %v in %s", prep.Argv, prep.Dir)
				}
				return
			}
			if prep == nil {
				t.Fatal("Go job has no YANG preflight")
			}
			wantArgs := []string{"go", "run", "./" + yangGeneratorPath, "ensure"}
			if prep.Dir != root || !slices.Equal(prep.Argv, wantArgs) {
				t.Fatalf("YANG preflight %v in %s, want %v in %s", prep.Argv, prep.Dir, wantArgs, root)
			}
			wantEnvironment := []string{"PATH=/keep", "CGO_ENABLED=0", "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}
			if !slices.Equal(prep.Environ, wantEnvironment) {
				t.Fatalf("YANG preflight environment %v, want %v", prep.Environ, wantEnvironment)
			}
		})
	}
}

// VALIDATES: PrepareGoYANG strips ambient GOFLAGS, GOWORK, GOENV, and CPU-arch
// variables so CGO_ENABLED=0 host generation cannot fail under GOFLAGS=-race or
// cross-target microarchitecture flags.
// PREVENTS: Ambient GOFLAGS=-race breaking Go jobs before the main command runs.
func TestPrepareGoYANGStripsAmbientGoFlagsAndWorkspace(t *testing.T) {
	t.Setenv("MAKEFLAGS", "")
	base := t.TempDir()
	for _, file := range []string{"go.mod", "feature-gates.txt", yangCacheSource} {
		path := filepath.Join(base, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	environ := []string{
		"PATH=/keep",
		"CGO_ENABLED=1",
		"GOOS=linux",
		"GOARCH=arm64",
		"GOARM=7",
		"GOARM64=v8.2",
		"GOAMD64=v4",
		"GO386=softfloat",
		"GOMIPS=softfloat",
		"GOMIPS64=softfloat",
		"GOPPC64=power10",
		"GORISCV64=rva22u64",
		"GOWASM=satconv",
		"GOFLAGS=-race",
		"GOWORK=/tmp/go.work",
		"GOENV=/tmp/go.env",
	}
	prep, err := PrepareGoYANG([]string{"go", "test", "./..."}, base, environ)
	if err != nil {
		t.Fatal(err)
	}
	if prep == nil {
		t.Fatal("Go job has no YANG preflight")
	}
	wantEnvironment := []string{"PATH=/keep", "CGO_ENABLED=0", "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}
	if !slices.Equal(prep.Environ, wantEnvironment) {
		t.Fatalf("YANG preflight environment %v, want %v", prep.Environ, wantEnvironment)
	}
}
