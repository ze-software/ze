// Design: docs/contributing/running-commands.md -- -trimpath on every le-driven Go command
// Related: process.go -- commandEnvironment, withTrimpath

package job

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDirectGoCommandsCompileWithTrimpath covers the GOFLAGS entry of a
// direct Go command, which the GOTMPDIR tests in process_test.go leave aside.
// TestMain sets no temp dir, so no GOTMPDIR entry is added here.
//
// VALIDATES: a direct go build, test, vet, list or run, with a path to go or a
// -C flag, gets exactly one GOFLAGS entry, the caller's flags with -trimpath
// appended, and keeps the rest of its environment; an exported -trimpath is
// not doubled; a go subcommand that compiles nothing keeps its environment
// whole; with no exported GOFLAGS the go that argv names is asked, not the
// go on PATH; and when that go cannot answer, a build still gets an
// environment, unchanged, rather than a refusal.
// PREVENTS: a `./le job run ... command go build` or `go test` compiling with
// the checkout directory in every action ID, so the export of HEAD, each
// verify worktree and the checkout fill the shared cache with a tree each.
func TestDirectGoCommandsCompileWithTrimpath(t *testing.T) {
	inherited := []string{"PATH=/keep", "GOFLAGS=-mod=vendor"}
	for _, command := range [][]string{
		{"go", "build", "./cmd/ze"},
		{"go", "test", "-race=false", "./..."},
		{"/tools/go", "vet", "./..."},
		{"go", "-C", "/fixture", "list", "./..."},
		{"go", "-C=/fixture", "run", "./tool"},
	} {
		got, err := commandEnvironment(t.Context(), command, "", inherited)
		if err != nil {
			t.Fatalf("%v environment: %v", command, err)
		}
		if flags := goFlagsEntries(got); !slices.Equal(flags, []string{"GOFLAGS=-mod=vendor -trimpath"}) {
			t.Errorf("%v GOFLAGS entries = %q, want the one entry GOFLAGS=-mod=vendor -trimpath", command, flags)
		}
		if !slices.Contains(got, "PATH=/keep") {
			t.Errorf("%v lost the rest of its environment: %q", command, got)
		}
	}

	got, err := commandEnvironment(t.Context(), []string{"go", "build", "./..."}, "", []string{"GOFLAGS=-trimpath -v"})
	if err != nil {
		t.Fatal(err)
	}
	if flags := goFlagsEntries(got); !slices.Equal(flags, []string{"GOFLAGS=-trimpath -v"}) {
		t.Errorf("an exported -trimpath became %q, want it kept once", flags)
	}

	for _, command := range [][]string{{"go", "env", "GOPATH"}, {"go", "mod", "tidy"}, {"go", "version"}} {
		got, err := commandEnvironment(t.Context(), command, "", inherited)
		if err != nil {
			t.Fatalf("%v environment: %v", command, err)
		}
		if !slices.Equal(got, inherited) {
			t.Errorf("%v compiles nothing and its environment changed: %q", command, got)
		}
	}

	goDir := t.TempDir()
	fake := filepath.Join(goDir, "go")
	script := "#!/bin/sh\n[ \"$1 $2\" = 'env GOFLAGS' ] || exit 2\necho -tags=argv-go\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil { //nolint:gosec // an executable test fixture
		t.Fatal(err)
	}
	got, err = commandEnvironment(t.Context(), []string{fake, "build", "./..."}, "", []string{"PATH=/nowhere"})
	if err != nil {
		t.Fatalf("a build through the go argv names: %v", err)
	}
	if flags := goFlagsEntries(got); !slices.Equal(flags, []string{"GOFLAGS=-tags=argv-go -trimpath"}) {
		t.Errorf("GOFLAGS entries = %q, want what the go argv names answered, plus -trimpath", flags)
	}

	missing := filepath.Join(t.TempDir(), "go")
	got, err = commandEnvironment(t.Context(), []string{missing, "build", "./..."}, "", []string{"PATH=/keep"})
	if err != nil {
		t.Fatalf("a build whose go cannot answer GOFLAGS was refused: %v", err)
	}
	if !slices.Equal(got, []string{"PATH=/keep"}) {
		t.Errorf("a build whose go cannot answer GOFLAGS got %q, want its environment unchanged", got)
	}
}

// goFlagsEntries answers every GOFLAGS entry of environ, in order.
func goFlagsEntries(environ []string) []string {
	var entries []string
	for _, entry := range environ {
		if strings.HasPrefix(entry, "GOFLAGS=") {
			entries = append(entries, entry)
		}
	}
	return entries
}
