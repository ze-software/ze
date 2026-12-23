// Design: docs/contributing/running-commands.md -- where a Go test keeps its temp dirs, and -trimpath
// Related: scratch_test.go -- TestLauncherLinkMatchesCacheTarget, the parity test this one follows

package scratch

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// launcherGoSettings is the shell function both launcher scripts carry.
const launcherGoSettings = "export_go_settings"

// launcherUnset is what the probe prints for a variable the function left unset.
const launcherUnset = "(unset)"

// TestLauncherGoSettingsMatchTheToolchain runs the export_go_settings function
// of the `le` script and of `launcher-lib`, which set GOFLAGS and GOTMPDIR for
// the go commands of a launcher build, against the Go rules le applies to
// every Go command it starts: gotoolchain.TrimpathGoFlagsFor for GOFLAGS, and
// gotoolchain.UserCacheHome with gotoolchain.TestTempBase for GOTMPDIR.
//
// VALIDATES: the two scripts carry the same function and call it in their
// build right after the toolchain pin. GOFLAGS gains -trimpath, composed from
// an exported GOFLAGS, else from what go answers for `go env GOFLAGS`, never
// doubled, and is left unset when go cannot answer. GOTMPDIR is
// <cache home>/zt, under XDG_CACHE_HOME or HOME, created 0700 with no probe
// left in it, exactly when TestTempBase accepts the base, and is left unset
// for a base that is too long or relative, and with no home at all.
// PREVENTS: the launcher builds compiling the export of HEAD and the checkout
// into two trees of the shared Go cache (no -trimpath), a launcher build's
// work directory left under TMPDIR, which other programs share, and the
// shell and the Go rule drifting apart.
func TestLauncherGoSettingsMatchTheToolchain(t *testing.T) {
	functions := map[string]string{}
	builds := map[string]string{"le": "build_le", "launcher-lib": "launcher_build"}
	for name, build := range builds {
		script, err := os.ReadFile(filepath.Join("..", "..", "..", name))
		if err != nil {
			t.Fatalf("read the %s script: %v", name, err)
		}
		functions[name] = launcherFunction(t, string(script), launcherGoSettings)
		body := launcherFunction(t, string(script), build)
		if !strings.Contains(body, "\t\texport GOTOOLCHAIN\n\tfi\n\t"+launcherGoSettings+"\n") {
			t.Errorf("the %s script's %s does not call %s right after the toolchain pin", name, build, launcherGoSettings)
		}
	}
	if functions["le"] != functions["launcher-lib"] {
		t.Errorf("launcher-lib's %s differs from the le script's:\nle:\n%s\nlauncher-lib:\n%s",
			launcherGoSettings, functions["le"], functions["launcher-lib"])
	}
	for name, function := range functions {
		t.Run(name+"/GOFLAGS", func(t *testing.T) { checkLauncherGoFlags(t, function) })
		t.Run(name+"/GOTMPDIR", func(t *testing.T) { checkLauncherGoTemp(t, function) })
	}
}

// checkLauncherGoFlags runs the function with HOME and XDG_CACHE_HOME set
// empty, never absent (bash as sh fills an absent HOME from the password
// database), so only GOFLAGS is set, and compares its GOFLAGS with the entry TrimpathGoFlagsFor answers for
// the same environment and the same go.
func checkLauncherGoFlags(t *testing.T, function string) {
	t.Helper()
	answering := fakeGo(t, "[ \"$1 $2\" = 'env GOFLAGS' ] || exit 2\necho -tags=probe\n")
	failing := fakeGo(t, "exit 1\n")
	cases := []struct {
		name    string
		goDir   string
		goFlags []string
	}{
		{"exported flags gain -trimpath", answering, []string{"GOFLAGS=-mod=vendor"}},
		{"an exported -trimpath is not doubled", answering, []string{"GOFLAGS=-trimpath -v"}},
		{"no exported flags asks go", answering, nil},
		{"an empty export asks go", answering, []string{"GOFLAGS="}},
		{"go cannot answer", failing, nil},
	}
	for _, tc := range cases {
		environ := append([]string{"PATH=" + tc.goDir + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=", "XDG_CACHE_HOME="}, tc.goFlags...)
		goFlags, goTemp := runLauncherGoSettings(t, function, environ)
		if goTemp != launcherUnset {
			t.Errorf("%s: with no home the function set GOTMPDIR=%s", tc.name, goTemp)
		}
		want, err := gotoolchain.TrimpathGoFlagsFor(t.Context(), []string{filepath.Join(tc.goDir, "go")}, environ, t.TempDir())
		if err != nil {
			if goFlags != launcherUnset {
				t.Errorf("%s: Go cannot answer (%v), and the shell set GOFLAGS=%s", tc.name, err, goFlags)
			}
			continue
		}
		if got := "GOFLAGS=" + goFlags; got != want {
			t.Errorf("%s: the shell set %q, the Go rule answers %q", tc.name, got, want)
		}
	}
	environ := []string{"PATH=" + answering + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=", "XDG_CACHE_HOME="}
	if goFlags, _ := runLauncherGoSettings(t, function, environ); goFlags != "-tags=probe -trimpath" {
		t.Errorf("with no exported GOFLAGS the shell set GOFLAGS=%q, want what go answered plus -trimpath", goFlags)
	}
}

// checkLauncherGoTemp runs the function under each cache home and compares
// its GOTMPDIR with the base TestTempBase answers for the cache home
// UserCacheHome derives from the same two variables.
func checkLauncherGoTemp(t *testing.T, function string) {
	t.Helper()
	shortXDG := shortTmpDir(t)
	shortHome := shortTmpDir(t)
	cases := []struct {
		name      string
		xdg, home string
	}{
		{"short XDG_CACHE_HOME", shortXDG, t.TempDir()},
		{"short HOME", "", shortHome},
		{"long XDG_CACHE_HOME", t.TempDir(), shortHome},
		{"long HOME", "", t.TempDir()},
		{"relative XDG_CACHE_HOME", "relative/cache", shortHome},
		{"no home", "", ""},
	}
	for _, tc := range cases {
		t.Setenv("XDG_CACHE_HOME", tc.xdg)
		t.Setenv("HOME", tc.home)
		want := ""
		if cacheHome, err := gotoolchain.UserCacheHome(); err == nil {
			if base, err := gotoolchain.TestTempBase(cacheHome); err == nil {
				want = base
			}
		}
		environ := []string{"PATH=" + os.Getenv("PATH"), "GOFLAGS=-v", "XDG_CACHE_HOME=" + tc.xdg, "HOME=" + tc.home}
		_, goTemp := runLauncherGoSettings(t, function, environ)
		if want == "" {
			if goTemp != launcherUnset {
				t.Errorf("%s: the Go rule refuses this base, and the shell set GOTMPDIR=%s", tc.name, goTemp)
			}
			continue
		}
		if goTemp != want {
			t.Errorf("%s: the shell set GOTMPDIR=%s, the Go rule answers %s", tc.name, goTemp, want)
			continue
		}
		info, err := os.Stat(want)
		if err != nil {
			t.Fatalf("%s: the shell set GOTMPDIR=%s and did not create it: %v", tc.name, want, err)
		}
		if !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %s is %v, want a directory with mode 0700", tc.name, want, info.Mode())
		}
		if left, _ := filepath.Glob(filepath.Join(want, "probe-*")); len(left) != 0 {
			t.Errorf("%s: the writability probe was left behind: %v", tc.name, left)
		}
	}
}

// runLauncherGoSettings runs function under `sh -eu` in exactly environ, as
// the launchers run it, and answers the GOFLAGS and GOTMPDIR it left, each
// launcherUnset when it is not set.
func runLauncherGoSettings(t *testing.T, function string, environ []string) (goFlags, goTemp string) {
	t.Helper()
	probe := function + launcherGoSettings + "\nprintf '%s\\n%s\\n' \"${GOFLAGS-" + launcherUnset + "}\" \"${GOTMPDIR-" + launcherUnset + "}\"\n"
	command := exec.CommandContext(t.Context(), "sh", "-euc", probe) //nolint:gosec // the test chooses the program and its arguments
	command.Env = environ
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("%s: %v\n%s", launcherGoSettings, err, stderr.String())
	}
	lines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("%s printed %q, want two lines: GOFLAGS and GOTMPDIR", launcherGoSettings, stdout.String())
	}
	return lines[0], lines[1]
}

// fakeGo writes a `go` program with body to a directory of its own and
// answers that directory, for a PATH that finds it first.
func fakeGo(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // an executable test fixture
		t.Fatalf("write the fake go: %v", err)
	}
	return dir
}

// shortTmpDir makes a directory directly under /tmp whose path is at most 10
// bytes, and removes it when the test ends. t.TempDir() is far longer than
// the 23 bytes a temp base may take, so the accepted cases need this: with
// "/zt" or "/.cache/zt" added, the base stays within the budget.
func shortTmpDir(t *testing.T) string {
	t.Helper()
	for attempt := range 1000 {
		dir := "/tmp/z" + strconv.Itoa((os.Getpid()+attempt)%10000)
		err := os.Mkdir(dir, 0o700)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			t.Fatalf("make a short directory under /tmp: %v", err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(dir); err != nil {
				t.Errorf("remove %s: %v", dir, err)
			}
		})
		return dir
	}
	t.Fatal("no free short directory name under /tmp after 1000 tries")
	return ""
}
