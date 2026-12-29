// Design: docs/architecture/testing/ci-format.md -- shared .ci test runner logic
// VALIDATES: RunCISubcommand prints usage and returns 0 on help words without
// reaching discovery, refuses unknown flags with exit code 1, and FindBaseDir
// locates go.mod in an ancestor directory.
// PREVENTS: help requests or invalid flags starting suite discovery or exiting
// past the stderr relay.
package cirunner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureStderr(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := fn()
	os.Stderr = orig
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _ := r.Read(buf) //nolint:errcheck // short bounded capture
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return code, string(buf[:n])
}

func TestRunCISubcommandHelpAndUnknownFlag(t *testing.T) {
	cfg := CIRunnerConfig{
		Name:        "zzprobe",
		TestSubdir:  filepath.Join("zz-no-such-suite", t.Name()),
		Description: "probe",
		Detail:      "a suite whose directory does not exist",
	}

	for _, args := range [][]string{{"--help"}, {"-a", "help"}, {"-h"}} {
		code, stderr := captureStderr(t, func() int {
			return RunCISubcommand(cfg, args)
		})
		if code != 0 {
			t.Errorf("RunCISubcommand(%v) = %d, want 0 (stderr=%q)", args, code, stderr)
		}
		if !strings.Contains(stderr, "Usage: le test zzprobe") {
			t.Errorf("RunCISubcommand(%v) stderr missing usage header: %q", args, stderr)
		}
	}

	code, stderr := captureStderr(t, func() int {
		return RunCISubcommand(cfg, []string{"--no-such-flag"})
	})
	if code != 1 {
		t.Errorf("RunCISubcommand(--no-such-flag) = %d, want 1", code)
	}
	if !strings.Contains(stderr, "Error:") {
		t.Errorf("RunCISubcommand(--no-such-flag) stderr missing Error prefix: %q", stderr)
	}
}

func TestFindBaseDir(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)

	got, err := FindBaseDir()
	if err != nil {
		t.Fatalf("FindBaseDir() error: %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	if gotResolved != want {
		t.Errorf("FindBaseDir() = %q, want %q", gotResolved, want)
	}
}

// TestASelectionThatMatchesNothingExaminesNothing proves AC-1 for RunCISubcommand:
// an empty selection (no selector or --pattern matching nothing) prints
// "examined nothing:" and usage, and returns exit code 3.
func TestASelectionThatMatchesNothingExaminesNothing(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "go.mod"), []byte("module example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	suiteDir := filepath.Join(base, "test", "probe")
	if err := os.MkdirAll(suiteDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(suiteDir, "alpha.ci"), []byte("cmd=foreground:seq=1:exec=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)

	cfg := CIRunnerConfig{
		Name:        "probe",
		TestSubdir:  "probe",
		Description: "probe",
		Detail:      "probe tests",
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "no_selector", args: nil, want: "(no selector) matched no test of probe"},
		{name: "unmatched_pattern", args: []string{"--pattern", "no-such-test"}, want: "--pattern no-such-test matched no test of probe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stderr := captureStderr(t, func() int {
				return RunCISubcommand(cfg, tc.args)
			})
			if code != 3 {
				t.Errorf("RunCISubcommand(%v) = %d, want 3 (stderr=%q)", tc.args, code, stderr)
			}
			if !strings.Contains(stderr, "examined nothing: "+tc.want) {
				t.Errorf("RunCISubcommand(%v) stderr missing %q:\n%s", tc.args, "examined nothing: "+tc.want, stderr)
			}
			if !strings.Contains(stderr, "Usage: le test probe") {
				t.Errorf("RunCISubcommand(%v) stderr missing usage:\n%s", tc.args, stderr)
			}
		})
	}
}

// TestHelpFormsStillExitZero proves AC-1's survivor: -h, help, and -l still
// print and exit 0 because they ask for no verdict.
func TestHelpFormsStillExitZero(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "go.mod"), []byte("module example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	suiteDir := filepath.Join(base, "test", "probe")
	if err := os.MkdirAll(suiteDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(suiteDir, "alpha.ci"), []byte("cmd=foreground:seq=1:exec=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)

	cfg := CIRunnerConfig{
		Name:        "probe",
		TestSubdir:  "probe",
		Description: "probe",
		Detail:      "probe tests",
	}

	for _, args := range [][]string{{"-h"}, {"help"}, {"-l"}} {
		code, _ := captureStderr(t, func() int {
			return RunCISubcommand(cfg, args)
		})
		if code != 0 {
			t.Errorf("RunCISubcommand(%v) = %d, want 0", args, code)
		}
	}
}
