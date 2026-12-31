// Design: docs/architecture/appliance/gokrazy-build-pins.md -- runs the tests the gokrazy patches carry
// Related: prepare_repo_test.go -- builds the same runtime without running its tests

package instance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// verifyModeKey is ZE_VERIFY_MODE, which CI and the verify runner set to 1.
// internal/test/runner declares it too, and this package cannot import that
// one: it reaches internal/appliance, which imports this package.
const verifyModeKey = "ze.verify.mode"

var _ = env.MustRegister(env.EnvEntry{Key: verifyModeKey, Type: "bool", Description: "Set by the verify runner; a missing module cache fails instead of skipping"})

// TestPatchedGokrazyRuntimeTestsPass runs every test of the patched gokrazy
// runtime package natively and offline in a prepared builddir. The package
// compiles for Linux only and sits outside the root module, so `./...` never
// reaches signed_update_test.go and the other tests the patches add.
//
// VALIDATES: each Test function the package's files declare ran and passed.
// PREVENTS: a patch whose own tests fail, are skipped or never run.
func TestPatchedGokrazyRuntimeTestsPass(t *testing.T) {
	root := repoRoot(t)
	if root == "" {
		t.Skip("checked-in gokrazy instance not found; not a full checkout")
	}
	modcache := filepath.Join(root, "third_party", "gokrazy", "modcache")
	if _, err := os.Stat(filepath.Join(modcache, "cache", "download")); err != nil {
		const missing = "third_party/gokrazy/modcache download cache not populated; run ./le setup install"
		if env.IsEnabled(verifyModeKey) {
			t.Fatal(missing)
		}
		t.Skip(missing)
	}

	// The inner go test opens these files, and this process does not, so go
	// would serve a cached pass over a changed patch. Reading them here makes
	// them inputs of this test.
	pin := filepath.Join(root, "deploy", "appliance", Name, buildDirName, filepath.FromSlash(gokrazyRuntimeModule), GoModName)
	source := requiredModuleDir(t, modcache, pin, gokrazyRuntimeModule)
	readTree(t, source)
	readTree(t, requiredModuleDir(t, modcache, filepath.Join(source, GoModName), "github.com/gokrazy/internal"))
	readTree(t, filepath.Join(root, "pkg", "updatesig"))
	declared := declaredTests(t, source)

	prepared, cleanup, err := Prepare(filepath.Join(root, "deploy", "appliance"), testOptions(t))
	if err != nil {
		t.Fatalf("Prepare the real instance: %v", err)
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-timeout=2m", "-json", gokrazyRuntimeModule)
	cmd.Dir = filepath.Join(prepared, Name, buildDirName, filepath.FromSlash(gokrazyRuntimeModule))
	var tb textbuf.Buffer
	cmd.Env = append(os.Environ(),
		"CGO_ENABLED=0",
		"GOPROXY=off",
		tb.Str("GOMODCACHE=").Str(modcache).String(),
		"GOFLAGS=-modcacherw",
		"GODEBUG=goindex=0",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	passed, skipped, output := readTestEvents(t, &stdout)
	if runErr != nil {
		t.Errorf("go test of the patched %s failed: %v\n%s%s", gokrazyRuntimeModule, runErr, output, stderr.String())
	}
	for _, name := range skipped {
		t.Errorf("%s was skipped, so the patch it covers is not tested", name)
	}
	for _, name := range declared {
		if !passed[name] {
			t.Errorf("%s is declared in %s and did not pass", name, source)
		}
	}
}

// requiredModuleDir answers the module cache directory of the version of module
// that manifest requires. The cache can hold other versions beside it.
func requiredModuleDir(t *testing.T, modcache, manifest, module string) string {
	t.Helper()
	data, err := os.ReadFile(manifest) //nolint:gosec // test-controlled repo path
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := modfile.Parse(manifest, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, requirement := range parsed.Require {
		if requirement.Mod.Path == module {
			return filepath.Join(modcache, filepath.FromSlash(module)+"@"+requirement.Mod.Version)
		}
	}
	t.Fatalf("%s does not require %s", manifest, module)
	return ""
}

// readTree opens every regular file under dir, which records it as an input of
// the running test in go's test cache.
func readTree(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		_, readErr := os.ReadFile(path) //nolint:gosec // test-controlled repo path
		return readErr
	})
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
}

// declaredTests answers the Test functions the package's _test.go files hold.
func declaredTests(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if function.Recv != nil {
				continue
			}
			if strings.HasPrefix(function.Name.Name, "Test") {
				names = append(names, function.Name.Name)
			}
		}
	}
	if len(names) == 0 {
		t.Fatalf("%s declares no test, so a run of it would prove nothing", dir)
	}
	return names
}

// readTestEvents reads the `go test -json` stream: the tests that passed, the
// tests and subtests that were skipped, and everything printed.
func readTestEvents(t *testing.T, stream io.Reader) (passed map[string]bool, skipped []string, output string) {
	t.Helper()
	passed = make(map[string]bool)
	var printed strings.Builder
	decoder := json.NewDecoder(stream)
	for {
		var event struct {
			Action string
			Test   string
			Output string
		}
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			return passed, skipped, printed.String()
		}
		if err != nil {
			t.Fatalf("read the go test -json stream: %v\n%s", err, printed.String())
		}
		printed.WriteString(event.Output)
		if event.Test == "" {
			continue
		}
		switch event.Action {
		case "pass":
			passed[event.Test] = true
		case "skip":
			skipped = append(skipped, event.Test)
		}
	}
}
