package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/test/runner"
)

func TestCISubcommandPrintsHeaderAndTopLevelRerunHints(t *testing.T) {
	tests := runner.NewEncodingTests(t.TempDir())
	r, err := runner.NewRunner(tests, t.TempDir())
	if err != nil {
		t.Fatalf("create runner: %v", err)
	}
	defer r.Cleanup()

	var display bytes.Buffer
	r.Display().SetOutput(&display)
	configureCIRunnerOutput(r, "ui")
	if !strings.Contains(display.String(), "ui") {
		t.Fatalf("missing suite header:\n%s", display.String())
	}

	if got := runner.FormatRerunCommand("ui", []string{"7"}); got != "./le test ui 7" {
		t.Fatalf("wrong top-level rerun hint: %s", got)
	}
	if got := runner.FormatRerunCommand("plugin", []string{"7"}); got != "./le test bgp plugin 7" {
		t.Fatalf("wrong BGP rerun hint: %s", got)
	}
}

func captureCLIStrerr(t *testing.T, fn func() int) (int, string) {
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
	buf := make([]byte, 8192)
	n, _ := r.Read(buf) //nolint:errcheck // bounded pipe capture
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return code, string(buf[:n])
}

func TestCmdBgpEmptySelectionExitsThreeAcrossBothDrivers(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "go.mod"), []byte("module example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, suite := range []string{"parse", "plugin"} {
		dir := filepath.Join(base, "test", suite)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sample.ci"), []byte("cmd=foreground:seq=1:exec=true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(base)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"parse"}, want: "examined nothing: (no selector) matched no test of parse"},
		{args: []string{"parse", "--pattern", "no-such-test"}, want: "examined nothing: --pattern no-such-test matched no test of parse"},
		{args: []string{"plugin"}, want: "examined nothing: (no selector) matched no test of plugin"},
		{args: []string{"plugin", "--pattern", "no-such-test"}, want: "examined nothing: --pattern no-such-test matched no test of plugin"},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			code, stderr := captureCLIStrerr(t, func() int {
				return CmdBgp(tc.args)
			})
			if code != 3 {
				t.Errorf("CmdBgp(%v) = %d, want 3 (stderr=%q)", tc.args, code, stderr)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("CmdBgp(%v) stderr missing %q:\n%s", tc.args, tc.want, stderr)
			}
			if !strings.Contains(stderr, "Usage: le test bgp") {
				t.Errorf("CmdBgp(%v) stderr missing usage:\n%s", tc.args, stderr)
			}
		})
	}
}
