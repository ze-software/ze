// Design: docs/contributing/patching-the-standard-library.md -- tests carried by vendor patches
// Related: pkg_test.go -- quiet job seam

package testunit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// VALIDATES: the race command names only packages with a tracked test for
// this build. A second test in one package must not run that package twice.
// PREVENTS: passing a platform-specific dependency to Go on the wrong host.
func TestPkgVendorPatchesSelectsTheHostTests(t *testing.T) {
	tc := fixtureToolchain()
	tc.Root = t.TempDir()
	for name, body := range map[string]string{
		"go.mod":                         "module " + fixtureModule + "\n",
		"vendor/z/b_test.go":             "package z\n",
		"vendor/z/a_test.go":             "package z\n",
		"vendor/a/nested/run_test.go":    "//go:build cgo && race && ze_core\n\npackage nested\n",
		"vendor/other/foreign_test.go":   "//go:build linux && windows\n\npackage other\n",
		"vendor/untracked/local_test.go": "package untracked\n",
	} {
		file := filepath.Join(tc.Root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Answer only the index query that excludes ordinary vendor Go files.
	const git = `#!/bin/sh
test "$*" = 'ls-files -z -- vendor/*_test.go' || exit 3
printf '%s\0' vendor/z/b_test.go vendor/a/nested/run_test.go vendor/z/a_test.go vendor/other/foreign_test.go
`
	vendorGitFixture(t, git)
	calls := recordQuietRuns(t, 7)
	_, code := answer([]string{"pkg", "vendor-patches"},
		func() (string, error) { return tc.Root, nil },
		func(string) (gotoolchain.Toolchain, error) { return tc, nil },
		noGroupRunner(t))
	if code != 7 {
		t.Fatalf("exit %d, want the test command's exit 7", code)
	}
	got := onlyCall(t, calls)
	want := []string{"go", "test", "-timeout", "20m", "-tags", fixtureTags, "-race", "./vendor/a/nested/", "./vendor/z/"}
	if !slices.Equal(got.argv, want) {
		t.Fatalf("got %q, want %q", got.argv, want)
	}
}

// VALIDATES: an empty index answer and a Git failure both stop the run before
// admission. The diagnostic distinguishes the two causes.
func TestPkgVendorPatchesRefusesMissingTests(t *testing.T) {
	noQuietRun(t)
	for script, message := range map[string]string{
		"#!/bin/sh\nexit 0\n":  "no tracked vendor test",
		"#!/bin/sh\nexit 23\n": "list tracked vendor tests",
	} {
		vendorGitFixture(t, script)
		var code int
		_, stderr := captureOutput(t, func() { _, _, code = answerPkgLine(t, "pkg", "vendor-patches") })
		if code != 2 || !strings.Contains(stderr, message) {
			t.Errorf("exit %d and stderr %q, want 2 and %q", code, stderr, message)
		}
	}
}

func vendorGitFixture(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // executable fixture
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// VALIDATES: the patch tests cannot silently replace another selection.
func TestPkgVendorPatchesRefusesOtherSelections(t *testing.T) {
	noQuietRun(t)
	for _, args := range [][]string{{"path", "./pkg/x/"}, {"changed"}} {
		_, _, code := answerPkgLine(t, append([]string{"pkg", "vendor-patches"}, args...)...)
		if code != 2 {
			t.Errorf("vendor-patches with %q answered %d, want 2", args, code)
		}
	}
}
