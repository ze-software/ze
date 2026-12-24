// Design: docs/architecture/testing/tracked-build-gate.md -- an export is compiled only after its generated YANG glue is written.
// Goal: prove PrepareCompiledYANG gives an exported tree the untracked glue its
// tracked code imports, with the revision's own generator, and that a tree from
// before the cache producer is left alone.
// Method: commit a module whose tracked consumer imports a package only a stub
// generator writes, export it, and build it before and after the preparation.
package export

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
)

// glueModule is a committed tree shaped like Ze's: the cache producer marker,
// a generator at the path Ze's lives at, and a consumer of a package that
// only the generator writes. The generator answers "ensure" by writing that
// package, and any other argument with a refusal. The .gitkeep holds the
// directory the generator writes into, as Ze's tracked yang/ sources do.
var glueModule = map[string]string{
	"go.mod":                            "module fixture.example/glue\n\ngo 1.22\n",
	"internal/le/yang/glue/cache.go":    "package yangglue\n",
	"internal/le/yang/glue/gen/main.go": glueGenerator,
	"cmd/consumer/main.go":              "package main\n\nimport \"fixture.example/glue/internal/schema/yang\"\n\nfunc main() { _ = yang.Name }\n",
	"internal/schema/yang/.gitkeep":     "",
}

const glueGenerator = `package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "ensure" {
		fmt.Fprintln(os.Stderr, "fixture generator refuses", os.Args[1:])
		os.Exit(1)
	}
	if os.Getenv("FIXTURE_GENERATOR_FAILS") != "" {
		fmt.Fprintln(os.Stderr, "fixture YANG source is invalid")
		os.Exit(1)
	}
	if err := os.WriteFile("internal/schema/yang/compiled.go", []byte("package yang\n\nconst Name = \"glued\"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

// exportGlueModule commits files and exports the commit into a fresh
// directory, the way the tracked-build gate does.
func exportGlueModule(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, files)
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "glue fixture")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	commit, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	if err := Commit(ctx, repo, commit, tree); err != nil {
		t.Fatal(err)
	}
	return tree
}

// glueEnvironment is a module-local build environment: no inherited flags,
// workspace or go env file decides what the fixture compiles.
func glueEnvironment(extra ...string) []string {
	return append(append(os.Environ(), "CGO_ENABLED=0", "GOENV=off", "GOFLAGS=-buildvcs=false", "GOWORK=off"), extra...)
}

func buildGlueTree(t *testing.T, tree string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "./...")
	build.Dir = tree
	build.Env = glueEnvironment()
	out, err := build.CombinedOutput()
	return string(out), err
}

// VALIDATES: an exported tree compiles once PrepareCompiledYANG has run its
// own generator.
// PREVENTS: the tracked-build gate compiling an export whose tracked code
// imports untracked generated packages, which failed every flavor of verify
// run 47314763648 with "cannot find module providing package".
func TestPrepareCompiledYANGWritesTheGlueAnExportLacks(t *testing.T) {
	tree := exportGlueModule(t, glueModule)

	out, err := buildGlueTree(t, tree)
	if err == nil {
		t.Fatalf("the export built before its glue was generated, so this fixture cannot show the preparation matters:\n%s", out)
	}
	if !strings.Contains(out, "internal/schema/yang") {
		t.Fatalf("the unprepared export failed for a reason other than the missing generated package:\n%s", out)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if err := PrepareCompiledYANG(ctx, tree, glueEnvironment()); err != nil {
		t.Fatal(err)
	}
	if out, err := buildGlueTree(t, tree); err != nil {
		t.Fatalf("the prepared export does not build: %v\n%s", err, out)
	}
}

// VALIDATES: a generator that refuses is reported with its own words.
// PREVENTS: a broken committed YANG source surfacing as an unexplained
// compile error in every flavor.
func TestPrepareCompiledYANGQuotesTheGeneratorRefusal(t *testing.T) {
	tree := exportGlueModule(t, glueModule)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	err := PrepareCompiledYANG(ctx, tree, glueEnvironment("FIXTURE_GENERATOR_FAILS=1"))
	if err == nil {
		t.Fatal("a refusing generator was reported as success")
	}
	if !strings.Contains(err.Error(), "fixture YANG source is invalid") {
		t.Fatalf("the error does not carry the generator's reason: %v", err)
	}
}

// VALIDATES: a revision from before the cache producer is not prepared.
// PREVENTS: judging a past commit (REV=<sha>) failing because no generator
// exists in a tree that tracks its generated files.
func TestPrepareCompiledYANGLeavesATreeWithoutTheProducerAlone(t *testing.T) {
	files := map[string]string{
		"go.mod":               "module fixture.example/glue\n\ngo 1.22\n",
		"cmd/consumer/main.go": "package main\n\nfunc main() {}\n",
	}
	tree := exportGlueModule(t, files)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := PrepareCompiledYANG(ctx, tree, glueEnvironment()); err != nil {
		t.Fatalf("a tree without the cache producer was not left alone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tree, "internal")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the preparation wrote into a tree without the cache producer: %v", err)
	}
}

// VALIDATES: BuildLe passes -trimpath alongside -mod=vendor in GOFLAGS.
// PREVENTS: fresh git-archive exports from bypassing the shared Go build cache.
func TestBuildLeEnvironmentIncludesTrimpath(t *testing.T) {
	env := buildLeEnv([]string{"PATH=/bin"})
	found := false
	for _, entry := range env {
		value, ok := strings.CutPrefix(entry, "GOFLAGS=")
		if !ok {
			continue
		}
		found = true
		if !strings.Contains(value, "-mod=vendor") {
			t.Errorf("GOFLAGS %q lacks -mod=vendor", value)
		}
		if !strings.Contains(value, "-trimpath") {
			t.Errorf("GOFLAGS %q lacks -trimpath", value)
		}
	}
	if !found {
		t.Fatal("buildLeEnv omitted GOFLAGS")
	}
}
