// Design: docs/architecture/cli/plugin-modes.md -- what the launcher does when an install or a removal cannot finish cleanly.

package installlayout_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// stubCommand answers a PATH whose command name is the shell script body.
func stubCommand(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil { //nolint:gosec // test executable stub
		t.Fatal(err)
	}
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// endedPID is the number of a process that has ended.
func endedPID(t *testing.T) string {
	t.Helper()
	ended := exec.CommandContext(t.Context(), "true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(ended.Process.Pid)
}

// VALIDATES: a reinstall of the installed number that is killed between its two
// renames keeps the old version. The next start runs it, and the next install
// still asks it to check the archive.
// PREVENTS: a host with no version after a power loss, and the install that
// repairs it accepting an archive that nothing verified.
func TestInstallReleaseSurvivesAStopBetweenTheRenames(t *testing.T) {
	const release = "26.49.41"
	mv, err := exec.LookPath("mv")
	if err != nil {
		t.Fatal(err)
	}
	stop := func(t *testing.T) (launcherPath, zeHome, checks, tarball string) {
		t.Helper()
		launcherPath, zeHome = placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
		checks = filepath.Join(t.TempDir(), "checks")
		writeStubVersion(t, zeHome, release, "#!/bin/sh\n[ \"$2\" != verify-release ] || echo checked >>'"+checks+"'\necho old\n")
		tarball = filepath.Join(t.TempDir(), "ze.tar.gz")
		writeReleaseTarball(t, tarball, release, "NEW="+release)
		killing := stubCommand(t, "mv", mv+" \"$@\" || exit 1\n"+
			"case \"$2\" in\n*/.removing-* | */.replaced-*) kill -KILL \"$PPID\" ;;\nesac\n")
		if res := runLauncher(t, launcherPath, []string{killing}, []string{"install", "release", tarball}); res.exitCode == 0 {
			t.Fatalf("the killed launcher succeeded: %s", res.stderr)
		}
		if _, err := os.Lstat(filepath.Join(zeHome, release)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the launcher was not stopped between the renames: %v", err)
		}
		return launcherPath, zeHome, checks, tarball
	}

	t.Run("the next start runs the old version", func(t *testing.T) {
		launcherPath, zeHome, _, _ := stop(t)
		if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "old\n" {
			t.Errorf("the launcher ran %q with exit %d, want the version installed before: %s", res.stdout, res.exitCode, res.stderr)
		}
		if _, err := os.Stat(filepath.Join(zeHome, release, "ze")); err != nil {
			t.Errorf("the version was not put back under its own name: %v", err)
		}
	})

	t.Run("the next install is verified", func(t *testing.T) {
		launcherPath, zeHome, checks, tarball := stop(t)
		if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
			t.Fatalf("install after the stop = %d: %s", res.exitCode, res.stderr)
		}
		got, err := os.ReadFile(checks) //nolint:gosec // test log in temp dir
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "checked\nchecked\n" {
			t.Errorf("the two installs were checked as %q, want one check each", got)
		}
		assertEntries(t, zeHome, release)
		assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
		if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "NEW="+release+"\n" {
			t.Errorf("the launcher ran %q, want the new build: %s", res.stdout, res.stderr)
		}
	})
}

// VALIDATES: while the process that replaces the only version still runs, the
// launcher names the command that puts the version back, and installs nothing.
// PREVENTS: a second install that skips the check, and one that deletes the
// version another install is replacing.
func TestLauncherLeavesAReplacementInProgress(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
	hidden := ".replaced-26.49.41." + strconv.Itoa(os.Getpid())
	writeStubVersion(t, zeHome, hidden, "#!/bin/sh\necho old\n")
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	want := "fix: sudo mv '" + filepath.Join(zeHome, hidden) + "' '" + filepath.Join(zeHome, "26.49.41") + "'"
	for _, tc := range []struct {
		args []string
		code int
	}{
		{args: []string{"version"}, code: 2},
		{args: []string{"install", "release", tarball}, code: 1},
	} {
		res := runLauncher(t, launcherPath, nil, tc.args)
		if res.exitCode != tc.code {
			t.Errorf("%v exit = %d, want %d: %s", tc.args, res.exitCode, tc.code, res.stderr)
		}
		if got := lastLine(res.stderr); got != want {
			t.Errorf("%v last line = %q, want %q", tc.args, got, want)
		}
		assertEntries(t, zeHome, hidden)
	}
}

// VALIDATES: a version removed on purpose stays removed when a stopped install
// left an older copy of the same number.
// PREVENTS: the next start putting that copy back.
func TestUninstallVersionRemovesItsReplacedCopy(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\necho kept\n")
	writeStubVersion(t, zeHome, "26.49.41", "#!/bin/sh\nexit 0\n")
	writeStubVersion(t, zeHome, ".replaced-26.49.41."+endedPID(t), "#!/bin/sh\necho old\n")
	if res := runLauncher(t, launcherPath, nil, []string{"uninstall", "version", "26.49.41"}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "kept\n" {
		t.Errorf("the launcher ran %q, want the version that was kept: %s", res.stdout, res.stderr)
	}
	assertEntries(t, zeHome, "26.48.61")
}

// VALIDATES: what root installs under umask 077 can be read and run by every
// account, and the service account is one of them.
// PREVENTS: a service that cannot execute the release root just installed.
func TestInstallReleaseIgnoresTheUmask(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "opt", "ze")
	launcherPath, zeHome := placeLauncher(t, prefix)
	if err := os.Remove(zeHome); err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	args := []string{"-c", `umask 077; exec "$@"`, "sh", launcherPath, "install", "release", tarball}
	if res := runLauncher(t, "/bin/sh", nil, args); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	version := filepath.Join(zeHome, "26.49.41")
	for path, want := range map[string]os.FileMode{
		zeHome:                             0o755,
		version:                            0o755,
		filepath.Join(version, "ze"):       0o755,
		filepath.Join(version, "LICENSE"):  0o644,
		installlayout.LauncherPath(prefix): 0o755,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Error(err)
			continue
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
}

// VALIDATES: the check and the extraction read one private copy of the archive
// and of its signature files. The copy is in a directory only the caller can
// enter, outside the Ze home, and is deleted afterwards.
// PREVENTS: another user replacing the archive between the check and the
// extraction.
func TestInstallReleaseExtractsTheCopyItChecked(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(realTempDir(t), "opt", "ze"))
	logs, downloads := t.TempDir(), t.TempDir()
	tarball := filepath.Join(downloads, "ze_26.49.41_linux_amd64.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "CHECKED")
	sidecars := []string{
		"ze_26.49.41_linux_amd64.tar.gz.statement", "ze_26.49.41_linux_amd64.tar.gz.statement.sig",
		"ze_26.49.41_linux_amd64.ze-update.json", "ze_26.49.41_linux_amd64.ze-update.json.sig",
	}
	for _, name := range append([]string{"unrelated"}, sidecars...) {
		if err := os.WriteFile(filepath.Join(downloads, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(tarball) //nolint:gosec // test archive in temp dir
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.tar.gz")
	writeReleaseTarball(t, other, "26.49.41", "SWAPPED")
	// The check accepts, and another user then replaces the original.
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\ncd '"+logs+"' || exit 1\n"+
		"dir=${3%/*}\necho \"$dir\" >dir\nls -A \"$dir\" >names\nls -ld \"$dir\" | cut -c1-10 >mode\n"+
		"cp \"$3\" archive\ncp '"+other+"' '"+tarball+"'\n")

	if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "CHECKED\n" {
		t.Errorf("the launcher ran %q, want the build that was checked", res.stdout)
	}
	logged := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(logs, name)) //nolint:gosec // test log in temp dir
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !bytes.Equal(logged("archive"), want) {
		t.Error("the check read other bytes than those of the archive")
	}
	if got := string(logged("mode")); got != "drwx------\n" {
		t.Errorf("the copy is in a directory of mode %q, want drwx------", got)
	}
	names := strings.Fields(string(logged("names")))
	slices.Sort(names)
	wantNames := append([]string{filepath.Base(tarball)}, sidecars...)
	slices.Sort(wantNames)
	if !slices.Equal(names, wantNames) {
		t.Errorf("the copy holds %v, want %v", names, wantNames)
	}
	dir := strings.TrimSpace(string(logged("dir")))
	if strings.HasPrefix(dir, zeHome) {
		t.Errorf("the copy is in %s, inside the Ze home that the service account owns", dir)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy was left in %s: %v", dir, err)
	}
}

// VALIDATES: a disk with no room for the copy ends the install before anything
// changed, and the message says why a copy is needed and how to see the space.
// PREVENTS: a bare "No space left on device" from cp.
func TestInstallReleaseExplainsAFullDisk(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\nexit 0\n")
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	full := stubCommand(t, "cp", "echo 'cp: No space left on device' >&2\nexit 1\n")
	res := runLauncher(t, launcherPath, []string{full}, []string{"install", "release", tarball})
	if res.exitCode != 1 {
		t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
	}
	for _, want := range []string{"Nothing was installed", "room for a second copy of the archive"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, res.stderr)
		}
	}
	if got := lastLine(res.stderr); !strings.HasPrefix(got, "fix: df -h ") {
		t.Errorf("last line = %q, want the free space command", got)
	}
	assertEntries(t, zeHome, "26.48.61")
	assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
}

// VALIDATES: a launcher whose Ze home is a symbolic link refuses to install and
// to remove before it calls the program, and names the launcher that owns the
// versions. It still runs them.
// PREVENTS: one installation deleting the versions of another.
func TestLauncherRefusesToChangeALinkedHome(t *testing.T) {
	root := realTempDir(t)
	owner, ownerHome := placeLauncher(t, filepath.Join(root, "opt", "ze"))
	linked, linkedHome := placeLauncher(t, filepath.Join(root, "opt", "other"))
	if err := os.Remove(linkedHome); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ownerHome, linkedHome); err != nil {
		t.Fatal(err)
	}
	asked := filepath.Join(root, "asked")
	writeStubVersion(t, ownerHome, "26.48.61", "#!/bin/sh\n[ \"$1\" != version ] || { echo runs; exit 0; }\necho \"$*\" >'"+asked+"'\nexit "+strconv.Itoa(installlayout.ExitRemovalComplete)+"\n")
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")

	for _, tc := range []struct {
		args []string
		fix  string
	}{
		{args: []string{"install", "release", tarball}, fix: "install release '" + tarball + "'"},
		{args: []string{"uninstall", "version", "26.48.61"}, fix: "uninstall version '26.48.61'"},
		{args: []string{"uninstall", "all", "--yes"}, fix: "uninstall all"},
	} {
		res := runLauncher(t, linked, nil, tc.args)
		if res.exitCode != 1 {
			t.Errorf("%v exit = %d, want 1: %s", tc.args, res.exitCode, res.stderr)
		}
		if got, want := lastLine(res.stderr), "fix: sudo '"+owner+"' "+tc.fix; got != want {
			t.Errorf("%v last line = %q, want %q", tc.args, got, want)
		}
		if _, err := os.Stat(asked); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%v called the program before the refusal: %v", tc.args, err)
		}
		assertEntries(t, ownerHome, "26.48.61")
	}
	if res := runLauncher(t, linked, nil, []string{"version"}); res.stdout != "runs\n" {
		t.Errorf("the linked launcher ran %q, want the version: %s", res.stdout, res.stderr)
	}
}

// VALIDATES: complete removal deletes what a stopped self-update left, and when
// a file of the operator keeps the Ze home, says so and names the file.
// PREVENTS: a removal that reports nothing and leaves a directory behind.
func TestUninstallAllReportsWhatRemains(t *testing.T) {
	launcherPath, program := placeRemovable(t, installlayout.ExitRemovalComplete)
	zeHome := filepath.Dir(filepath.Dir(program))
	for _, dir := range []string{".staging-26.50.11-123", ".update-archive-456"} {
		if err := os.Mkdir(filepath.Join(zeHome, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(zeHome, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res := runLauncher(t, launcherPath, nil, []string{"uninstall", "all", "--yes"})
	if res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertEntries(t, zeHome, "notes.txt")
	if !strings.Contains(res.stderr, "not an installed Ze version: notes.txt.") {
		t.Errorf("stderr does not name the file that remains:\n%s", res.stderr)
	}
	if got := lastLine(res.stderr); !strings.HasPrefix(got, "fix: ls -A ") {
		t.Errorf("last line = %q, want the command that lists the directory", got)
	}
}

// VALIDATES: after an older program that removed only its service, the launcher
// says how to delete the launcher file too.
// PREVENTS: an operator who removed every version and still has /usr/local/bin/ze.
func TestUninstallAllSaysHowTheLauncherGoes(t *testing.T) {
	launcherPath, _ := placeRemovable(t, 0)
	res := runLauncher(t, launcherPath, nil, []string{"uninstall", "all", "--yes"})
	if !strings.Contains(res.stderr, "That leaves the launcher: delete the file '") {
		t.Errorf("stderr does not say how the launcher is removed:\n%s", res.stderr)
	}
}

// VALIDATES: a leftover whose process belongs to another account is kept.
// Process 1 runs on every host, and only root may signal it.
// PREVENTS: "not permitted" read as "ended", which deletes a running install.
func TestInstallReleaseKeepsAnotherAccountsRun(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	if err := os.Mkdir(filepath.Join(zeHome, ".installing-1"), 0o750); err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertEntries(t, zeHome, ".installing-1", "26.49.41")
}

// VALIDATES: an extra argument is refused when no version is installed, where no
// program could refuse it.
// PREVENTS: a mistyped option that is silently ignored.
func TestInstallReleaseRefusesAnExtraArgument(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball, "--trusted-keys"})
	if res.exitCode != 1 {
		t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stderr, "'--trusted-keys' is an extra argument") {
		t.Errorf("stderr does not name the argument:\n%s", res.stderr)
	}
	assertEntries(t, zeHome)
}

// VALIDATES: a launcher in /, /usr or /usr/local that finds no version prints
// the plain tar command, for an archive of the system it runs on.
// PREVENTS: a Linux archive named on macOS, and one extracted below /usr/local.
func TestLauncherWithoutAVersionPrintsTheTarCommand(t *testing.T) {
	// The test cannot place a launcher there, so it tells the launcher that it
	// stands there. The Ze home stays the test's own.
	for _, prefix := range []string{"/", "/usr", "/usr/local"} {
		t.Run(prefix, func(t *testing.T) {
			if _, err := os.Stat(installlayout.InstallMethodPath(prefix)); err == nil {
				t.Skipf("a package manager owns the Ze in %s on this host", prefix)
			}
			launcherPath, _ := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
			const after = "\n# Prints $1 as one shell word"
			script := strings.Replace(string(installlayout.LauncherScript), after, "\nze_prefix="+prefix+after, 1)
			if script == string(installlayout.LauncherScript) {
				t.Fatalf("launcher.sh no longer holds %q", after)
			}
			if err := os.WriteFile(launcherPath, []byte(script), 0o755); err != nil { //nolint:gosec // launcher executable
				t.Fatal(err)
			}
			res := runLauncher(t, launcherPath, nil, []string{"version"})
			if res.exitCode != 2 {
				t.Errorf("exit = %d, want 2: %s", res.exitCode, res.stderr)
			}
			want := "fix: sudo tar -C / -xzf ze_<release>_" + runtime.GOOS + "_<arch>.tar.gz"
			if got := lastLine(res.stderr); got != want {
				t.Errorf("last line = %q, want %q", got, want)
			}
		})
	}
}
