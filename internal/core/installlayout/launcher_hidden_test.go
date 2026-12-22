// Design: docs/architecture/cli/plugin-modes.md -- hidden versions, and what the launcher says when a step of an install or a removal fails.

package installlayout_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// VALIDATES: while a newer version is hidden, the newest visible one starts, and
// stderr names both and the command that puts the newest hidden one back. A
// hidden copy that holds no program, or whose release is visible, is not
// reported. ZE_VERSION naming a hidden release is refused with that command.
// PREVENTS: a router that silently starts an older Ze after an interrupted
// reinstall, and an install or a removal that warns about a start it never makes.
func TestLauncherReportsANewerHiddenVersion(t *testing.T) {
	live := "." + strconv.Itoa(os.Getpid())
	place := func(t *testing.T) (launcherPath, zeHome string) {
		t.Helper()
		launcherPath, zeHome = placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
		writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\necho kept\n")
		for _, release := range []string{"26.47.11", "26.48.61", "26.49.41", "26.50.11"} {
			writeStubVersion(t, zeHome, ".replaced-"+release+live, "#!/bin/sh\necho hidden\n")
		}
		if err := os.Mkdir(filepath.Join(zeHome, ".replaced-26.51.11"+live), 0o750); err != nil {
			t.Fatal(err)
		}
		return launcherPath, zeHome
	}
	putBack := func(zeHome, release string) string {
		return "fix: sudo mv '" + filepath.Join(zeHome, ".replaced-"+release+live) + "' '" + filepath.Join(zeHome, release) + "'"
	}

	t.Run("start", func(t *testing.T) {
		launcherPath, zeHome := place(t)
		res := runLauncher(t, launcherPath, nil, []string{"version"})
		if res.stdout != "kept\n" {
			t.Errorf("the launcher ran %q with exit %d, want the visible version", res.stdout, res.exitCode)
		}
		if want := "Ze 26.48.61 runs instead of the newer Ze 26.50.11, which is hidden in " + zeHome; !strings.Contains(res.stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
		}
		if got, want := lastLine(res.stderr), putBack(zeHome, "26.50.11"); got != want {
			t.Errorf("last line = %q, want %q", got, want)
		}
	})

	t.Run("the variable names a hidden release", func(t *testing.T) {
		launcherPath, zeHome := place(t)
		res := runLauncher(t, launcherPath, []string{"ZE_VERSION=26.49.41"}, []string{"version"})
		if res.exitCode != 2 {
			t.Errorf("the launcher ran %q with exit %d, want a refusal with exit 2", res.stdout, res.exitCode)
		}
		if got, want := lastLine(res.stderr), putBack(zeHome, "26.49.41"); got != want {
			t.Errorf("last line = %q, want %q", got, want)
		}
	})

	t.Run("the variable names a visible release", func(t *testing.T) {
		launcherPath, _ := place(t)
		res := runLauncher(t, launcherPath, []string{"ZE_VERSION=26.48.61"}, []string{"version"})
		if res.stdout != "kept\n" {
			t.Errorf("the launcher ran %q, want the named version", res.stdout)
		}
		if res.stderr != "" {
			t.Errorf("a version asked for by name got the warning:\n%s", res.stderr)
		}
	})

	t.Run("install and removal do not warn", func(t *testing.T) {
		launcherPath, _ := place(t)
		tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
		writeReleaseTarball(t, tarball, "26.48.71", "NEW=26.48.71")
		for _, args := range [][]string{{"install", "release", tarball}, {"uninstall", "version", "26.48.71"}} {
			res := runLauncher(t, launcherPath, nil, args)
			if res.exitCode != 0 {
				t.Errorf("%v exit = %d: %s", args, res.exitCode, res.stderr)
			}
			if res.stderr != "" {
				t.Errorf("%v warned:\n%s", args, res.stderr)
			}
		}
	})

	t.Run("only older versions are hidden", func(t *testing.T) {
		launcherPath, zeHome := place(t)
		writeStubVersion(t, zeHome, "26.52.11", "#!/bin/sh\necho newest\n")
		res := runLauncher(t, launcherPath, nil, []string{"version"})
		if res.stdout != "newest\n" {
			t.Errorf("the launcher ran %q, want the newest", res.stdout)
		}
		if res.stderr != "" {
			t.Errorf("the newest version got the warning:\n%s", res.stderr)
		}
	})
}

// VALIDATES: removing a release deletes its replaced copies whatever process
// number they carry, and keeps the copies of other releases.
// PREVENTS: a removed release that comes back, because the number of the stopped
// install belonged to another process when the release was removed.
func TestUninstallVersionRemovesAReplacedCopyWithALiveNumber(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	live := "." + strconv.Itoa(os.Getpid())
	for _, name := range []string{"26.48.61", "26.49.41", ".replaced-26.49.41" + live, ".replaced-26.47.11" + live} {
		writeStubVersion(t, zeHome, name, "#!/bin/sh\nexit 0\n")
	}
	if res := runLauncher(t, launcherPath, nil, []string{"uninstall", "version", "26.49.41"}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertEntries(t, zeHome, ".replaced-26.47.11"+live, "26.48.61")
}

// VALIDATES: a replaced copy that cannot be deleted stops the removal before the
// release goes, with the cause and the command that deletes both.
// PREVENTS: a removal that reports success and is undone by a later start.
func TestUninstallVersionRefusesWhileAReplacedCopyStays(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
	hidden := ".replaced-26.49.41." + endedPID(t)
	writeStubVersion(t, zeHome, "26.49.41", "#!/bin/sh\nexit 0\n")
	writeStubVersion(t, zeHome, hidden, "#!/bin/sh\nexit 0\n")
	remove, err := exec.LookPath("rm")
	if err != nil {
		t.Fatal(err)
	}
	failing := stubCommand(t, "rm", "case \"$*\" in\n*/.replaced-*) echo 'rm: the disk failed' >&2; exit 1 ;;\nesac\nexec "+remove+" \"$@\"\n")
	res := runLauncher(t, launcherPath, []string{failing}, []string{"uninstall", "version", "26.49.41"})
	if res.exitCode != 1 {
		t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stderr, "could not be deleted: rm: the disk failed") {
		t.Errorf("stderr does not name the cause:\n%s", res.stderr)
	}
	want := "fix: sudo rm -rf '" + filepath.Join(zeHome, hidden) + "' && sudo '" + launcherPath + "' uninstall version 26.49.41"
	if got := lastLine(res.stderr); got != want {
		t.Errorf("last line = %q, want %q", got, want)
	}
	assertEntries(t, zeHome, hidden, "26.49.41")
}

// VALIDATES: an install that cannot write says why, and names sudo only when a
// permission is missing. A full or read-only file system gets the command that
// shows it.
// PREVENTS: root told to run the command it just ran, with sudo.
func TestInstallReleaseNamesWhyItCannotWrite(t *testing.T) {
	for cause, wantSudo := range map[string]bool{
		"Permission denied":       true,
		"No space left on device": false,
		"Read-only file system":   false,
	} {
		t.Run(cause, func(t *testing.T) {
			launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
			writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\nexit 0\n")
			tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
			writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
			failing := stubCommand(t, "mkdir", "echo 'mkdir: "+cause+"' >&2\nexit 1\n")
			res := runLauncher(t, launcherPath, []string{failing}, []string{"install", "release", tarball})
			if res.exitCode != 1 {
				t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
			}
			for _, want := range []string{"mkdir: " + cause, "Nothing was installed"} {
				if !strings.Contains(res.stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
				}
			}
			want := "fix: df -h '" + filepath.Dir(launcherPath) + "'"
			if wantSudo {
				want = "fix: sudo '" + launcherPath + "' install release '" + tarball + "'"
			}
			if got := lastLine(res.stderr); got != want {
				t.Errorf("last line = %q, want %q", got, want)
			}
			assertEntries(t, zeHome, "26.48.61")
		})
	}
}

// VALIDATES: a Ze home that cannot be written is the one the message names, and
// the private copy beside the launcher is deleted.
// PREVENTS: the free space of another directory shown as the cause.
func TestInstallReleaseNamesTheZeHomeItCannotWrite(t *testing.T) {
	makeDir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\nexit 0\n")
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	failing := stubCommand(t, "mkdir", "case \"$*\" in\n*/.installing-*) echo 'mkdir: No space left on device' >&2; exit 1 ;;\nesac\nexec "+makeDir+" \"$@\"\n")
	res := runLauncher(t, launcherPath, []string{failing}, []string{"install", "release", tarball})
	if res.exitCode != 1 {
		t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
	}
	if got, want := lastLine(res.stderr), "fix: df -h '"+zeHome+"'"; got != want {
		t.Errorf("last line = %q, want %q", got, want)
	}
	assertEntries(t, zeHome, "26.48.61")
	assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
}

// VALIDATES: whichever rename of a reinstall fails, the launcher says what is
// installed now and prints the command that goes on from there.
// PREVENTS: a bare message of mv that leaves the operator to find out whether
// the version was placed, and a hidden version nobody is told about.
func TestInstallReleaseExplainsAFailedRename(t *testing.T) {
	const release = "26.49.41"
	move, err := exec.LookPath("mv")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		pattern string // The arguments of the mv calls that fail.
		says    string
		fix     func(launcherPath, zeHome, tarball string) string
		runs    string // What the next start prints.
	}{
		{
			name: "installed version", pattern: "*/.replaced-*", says: "Nothing was installed", runs: "old\n",
			fix: func(_, zeHome, _ string) string { return "df -h '" + zeHome + "'" },
		},
		{
			name: "new version", pattern: "*/.installing-*", says: "Nothing was installed", runs: "old\n",
			fix: func(_, zeHome, _ string) string { return "df -h '" + zeHome + "'" },
		},
		{
			name: "new version and rollback", pattern: "*/.installing-* | */.replaced-*' '*", says: "is now hidden", runs: "old\n",
			fix: func(_, zeHome, _ string) string {
				hidden := entryNames(t, zeHome)[0]
				return "sudo mv '" + filepath.Join(zeHome, hidden) + "' '" + filepath.Join(zeHome, release) + "'"
			},
		},
		{
			name: "launcher", pattern: "'-f '*", says: "Ze " + release + " is installed", runs: "NEW\n",
			fix: func(launcherPath, _, tarball string) string {
				return "sudo '" + launcherPath + "' install release '" + tarball + "'"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
			writeStubVersion(t, zeHome, release, "#!/bin/sh\necho old\n")
			tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
			writeReleaseTarball(t, tarball, release, "NEW")
			failing := stubCommand(t, "mv", "case \"$*\" in\n"+tc.pattern+") echo 'mv: the disk failed' >&2; exit 1 ;;\nesac\nexec "+move+" \"$@\"\n")
			res := runLauncher(t, launcherPath, []string{failing}, []string{"install", "release", tarball})
			if res.exitCode != 1 {
				t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
			}
			for _, want := range []string{"mv: the disk failed", tc.says} {
				if !strings.Contains(res.stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
				}
			}
			if got, want := lastLine(res.stderr), "fix: "+tc.fix(launcherPath, zeHome, tarball); got != want {
				t.Errorf("last line = %q, want %q", got, want)
			}
			assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
			if tc.name != "new version and rollback" {
				assertEntries(t, zeHome, release) // Before a start could put it back.
			}
			if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != tc.runs {
				t.Errorf("the launcher then ran %q, want %q: %s", res.stdout, tc.runs, res.stderr)
			}
			assertEntries(t, zeHome, release)
		})
	}
}
