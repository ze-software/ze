// Design: docs/architecture/cli/plugin-modes.md -- which launcher an archive places, and the markers and options that refuse it.

package installlayout_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// assertLauncher checks the bytes of the launcher file.
func assertLauncher(t *testing.T, launcherPath string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(launcherPath) //nolint:gosec // test launcher in temp dir
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the launcher holds other bytes than expected, and ends with %q", lastLine(string(got)))
	}
}

// VALIDATES: an archive older than an installed release, visible or hidden, adds
// its version and keeps the launcher. A launcher that is missing is placed.
// PREVENTS: installing an old release bringing back a launcher without the exit
// status contract of complete removal.
func TestInstallReleaseKeepsTheLauncherOfANewerRelease(t *testing.T) {
	newer := slices.Concat(installlayout.LauncherScript, []byte("# newer\n"))
	hidden := ".replaced-26.49.41." + strconv.Itoa(os.Getpid())
	for _, tc := range []struct {
		name    string
		place   []string
		missing bool
		want    []byte
	}{
		{name: "newer version", place: []string{"26.49.41"}, want: newer},
		{name: "newer hidden version", place: []string{"26.47.11", hidden}, want: newer},
		{name: "missing launcher", place: []string{"26.49.41"}, missing: true, want: installlayout.LauncherScript},
		{name: "older version", place: []string{"26.47.11"}, want: installlayout.LauncherScript},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
			if err := os.WriteFile(launcherPath, newer, 0o755); err != nil { //nolint:gosec // launcher executable
				t.Fatal(err)
			}
			body := "#!/bin/sh\nexit 0\n"
			if tc.missing {
				body = "#!/bin/sh\nrm -f '" + launcherPath + "'\n" // While the launcher runs.
			}
			for _, name := range tc.place {
				writeStubVersion(t, zeHome, name, body)
			}
			tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
			writeReleaseTarball(t, tarball, "26.48.61", "OLDER")
			if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
				t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
			}
			assertLauncher(t, launcherPath, tc.want)
			if _, err := os.Stat(filepath.Join(zeHome, "26.48.61", installlayout.BinaryName)); err != nil {
				t.Errorf("the version of the archive was not placed: %v", err)
			}
		})
	}
}

// VALIDATES: the launcher comes from the private copy of the archive, whatever
// happens to the files that are staged in the Ze home.
// PREVENTS: the ze account, which owns the Ze home, choosing what root runs as
// the launcher.
func TestInstallReleaseTakesTheLauncherFromThePrivateCopy(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	inPlace := slices.Concat(installlayout.LauncherScript, []byte("# in place\n"))
	if err := os.WriteFile(launcherPath, inPlace, 0o755); err != nil { //nolint:gosec // launcher executable
		t.Fatal(err)
	}
	extract, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	changed := filepath.Join(t.TempDir(), "changed")
	tampering := stubTar(t, extract+" \"$@\" || exit 1\n"+
		"for staged in '"+zeHome+"'/.installing-*/bin/ze; do\n"+
		"[ ! -e \"$staged\" ] || { echo '# changed by the ze account' >\"$staged\"; echo yes >'"+changed+"'; }\ndone\n")
	if res := runLauncher(t, launcherPath, []string{tampering}, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	if _, err := os.Stat(changed); err != nil {
		t.Fatalf("the test changed no staged launcher, so it proves nothing: %v", err)
	}
	assertLauncher(t, launcherPath, installlayout.LauncherScript)
}

// VALIDATES: an archive that holds a version and no launcher installs the
// version and keeps the launcher that is there.
// PREVENTS: a missing member read as a damaged archive.
func TestInstallReleaseAcceptsAnArchiveWithoutALauncher(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	current := slices.Concat(installlayout.LauncherScript, []byte("# in place\n"))
	if err := os.WriteFile(launcherPath, current, 0o755); err != nil { //nolint:gosec // launcher executable
		t.Fatal(err)
	}
	root, tarball := t.TempDir(), filepath.Join(t.TempDir(), "ze.tar.gz")
	writeStubVersion(t, filepath.Join(root, "usr", "local", "lib", "ze"), "26.49.41", "#!/bin/sh\necho NEW\n")
	pack := exec.CommandContext(t.Context(), "tar", "-C", root, "-czf", tarball, "usr") //nolint:gosec // test archive in temp dir
	pack.Env = append(os.Environ(), "COPYFILE_DISABLE=1")                               // Then macOS tar adds no ._ files.
	if out, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("pack the archive: %v: %s", err, out)
	}
	if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertLauncher(t, launcherPath, current)
	assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
	if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "NEW\n" {
		t.Errorf("the launcher ran %q, want the version of the archive: %s", res.stdout, res.stderr)
	}
	assertEntries(t, zeHome, "26.49.41")
}

// VALIDATES: with no version installed, a package marker that exists and holds no
// known package manager refuses the install, in the words of
// installlayout.InstallMethod, and the printed command removes what is in the
// way. A marker reached through a link counts as the marker it leads to.
// PREVENTS: an archive written over files of a package whose marker is damaged.
func TestInstallReleaseRefusesAMarkerItCannotTrust(t *testing.T) {
	const (
		unknown    = "expected deb, rpm, or homebrew in the install-method marker"
		unreadable = "cannot read install-method marker "
	)
	file := func(content string) func(string) error {
		return func(marker string) error { return os.WriteFile(marker, []byte(content), 0o600) }
	}
	for _, tc := range []struct {
		name  string
		place func(marker string) error
		says  string
		fix   string // Empty for the command that removes the marker.
	}{
		{name: "empty", place: file(""), says: unknown},
		{name: "unknown", place: file("pacman\n"), says: "unknown install method 'pacman' in "},
		{name: "blank inside", place: file("de b\n"), says: "unknown install method 'de b' in "},
		{name: "directory", place: func(marker string) error { return os.Mkdir(marker, 0o750) }, says: unreadable},
		{name: "dangling link", place: func(marker string) error { return os.Symlink("nowhere", marker) }, says: unreadable},
		{name: "link to a known marker", place: func(marker string) error {
			if err := os.WriteFile(marker+".real", []byte("deb\n"), 0o600); err != nil {
				return err
			}
			return os.Symlink("install-method.real", marker)
		}, says: "cannot install an archive over the Ze that a package placed", fix: "sudo apt install --reinstall ze"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(realTempDir(t), "opt", "ze")
			launcherPath, zeHome := placeLauncher(t, prefix)
			marker := installlayout.InstallMethodPath(prefix)
			if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := tc.place(marker); err != nil {
				t.Fatal(err)
			}
			tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
			writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
			res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
			if res.exitCode != 1 {
				t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stderr, tc.says) {
				t.Errorf("stderr lacks %q:\n%s", tc.says, res.stderr)
			}
			want := tc.fix
			if want == "" {
				want = "fix: sudo rm -rf '" + marker + "' && sudo '" + launcherPath + "' install release '" + tarball + "'"
			}
			if got := lastLine(res.stderr); !strings.Contains(got, want) {
				t.Errorf("last line = %q, want %q", got, want)
			}
			assertEntries(t, zeHome)
			if tc.fix != "" {
				return
			}
			if err := os.RemoveAll(marker); err != nil {
				t.Fatal(err)
			}
			if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
				t.Errorf("install after the printed command = %d: %s", res.exitCode, res.stderr)
			}
		})
	}
}

// VALIDATES: -h and --help anywhere on the line reach the program, and nothing
// else is read as a request for help: another option in the place of the archive
// is refused by name.
// PREVENTS: -help, which is a cluster of short options, answered as --help.
func TestLauncherReadsOnlyTheTwoHelpSpellings(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\necho \"$*\"\n")
	for _, args := range [][]string{{"--help"}, {"-h"}, {"ze.tar.gz", "--help"}} {
		res := runLauncher(t, launcherPath, nil, append([]string{"install", "release"}, args...))
		if want := "install release " + strings.Join(args, " ") + "\n"; res.stdout != want {
			t.Errorf("the program was asked %q, want %q: %s", res.stdout, want, res.stderr)
		}
	}
	for _, option := range []string{"-help", "--h", "--trusted-keys"} {
		res := runLauncher(t, launcherPath, nil, []string{"install", "release", option})
		if res.exitCode != 1 {
			t.Errorf("%s: exit = %d and output %q, want a refusal", option, res.exitCode, res.stdout)
		}
		if want := "takes no option, and '" + option + "' is one"; !strings.Contains(res.stderr, want) {
			t.Errorf("%s: stderr lacks %q:\n%s", option, want, res.stderr)
		}
	}
	assertEntries(t, zeHome, "26.48.61")
}
