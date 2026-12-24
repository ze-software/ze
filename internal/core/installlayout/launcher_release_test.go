// Design: docs/architecture/cli/plugin-modes.md -- where `ze install release` places an archive.

package installlayout_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// lastLine is the last line of what a command printed.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}

// entryNames lists dir, hidden names included.
func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func assertEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := entryNames(t, dir); !slices.Equal(got, want) {
		t.Errorf("%s holds %v, want %v", dir, got, want)
	}
}

// stubTar answers a PATH whose tar is body. The launcher calls it as
// `tar -C <directory> ...`.
func stubTar(t *testing.T, body string) string {
	t.Helper()
	return stubCommand(t, "tar", body)
}

// VALIDATES: a single quote in the prefix is escaped in the command that places
// a version, and Go and the launcher print the same command.
// PREVENTS: a pasted command that the shell splits in the middle of a path.
func TestInstallFixQuotesThePrefix(t *testing.T) {
	prefix := filepath.Join(realTempDir(t), "it's 'here'")
	launcherPath, zeHome := placeLauncher(t, prefix)
	res := runLauncher(t, launcherPath, nil, []string{"version"})
	want := "tar -C '" + strings.ReplaceAll(prefix, "'", `'\''`) + "' --strip-components=2 "
	if !strings.Contains(lastLine(res.stderr), want) {
		t.Errorf("launcher fix = %q, want %q", lastLine(res.stderr), want)
	}
	_, err := installlayout.SelectVersion(zeHome, "")
	if err == nil {
		t.Fatal("SelectVersion found a version in an empty Ze home")
	}
	if got := lastLine(err.Error()); got != lastLine(res.stderr) {
		t.Errorf("Go fix = %q, launcher fix = %q", got, lastLine(res.stderr))
	}
}

// VALIDATES: a launcher reached through symbolic links runs, verifies with,
// installs into and removes the versions beside the real launcher.
// PREVENTS: an archive extracted unverified into the directory of a link.
func TestLauncherFollowsLinksToItsPrefix(t *testing.T) {
	for _, tc := range []struct {
		name string
		// links maps a link, relative to the root, to its target. "/" at the
		// start of a target stands for the root.
		links map[string]string
	}{
		{name: "absolute", links: map[string]string{"home/bin/ze": "/opt/ze/bin/ze"}},
		{name: "relative", links: map[string]string{"home/bin/ze": "../../opt/ze/bin/ze"}},
		{name: "chain", links: map[string]string{"home/bin/ze": "ze-stable", "home/bin/ze-stable": "../../opt/ze/bin/ze"}},
		{name: "directory", links: map[string]string{"home/bin": "/opt/ze/bin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := realTempDir(t)
			prefix := filepath.Join(root, "opt", "ze")
			launcherPath, zeHome := placeLauncher(t, prefix)
			verified := filepath.Join(root, "verified")
			writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\n[ \"$2\" != verify-release ] || echo yes >'"+verified+"'\n")
			for link, target := range tc.links {
				link = filepath.Join(root, link)
				if strings.HasPrefix(target, "/") {
					target = filepath.Join(root, target)
				}
				if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
			}
			linked := filepath.Join(root, "home", "bin", "ze")

			tarball := filepath.Join(root, "ze.tar.gz")
			writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
			if res := runLauncher(t, linked, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
				t.Fatalf("install release exit = %d: %s", res.exitCode, res.stderr)
			}
			if _, err := os.Stat(verified); err != nil {
				t.Errorf("the archive was not verified: %v", err)
			}
			assertEntries(t, filepath.Join(root, "home"), "bin")
			assertEntries(t, zeHome, "26.48.61", "26.49.41")
			if res := runLauncher(t, linked, nil, []string{"version"}); res.stdout != "NEW=26.49.41\n" {
				t.Errorf("the link ran %q, want the release it installed: %s", res.stdout, res.stderr)
			}

			writeStubVersion(t, zeHome, "26.49.41", "#!/bin/sh\nexit "+strconv.Itoa(installlayout.ExitRemovalComplete)+"\n")
			if res := runLauncher(t, linked, nil, []string{"uninstall", "all", "--yes"}); res.exitCode != 0 {
				t.Fatalf("uninstall all exit = %d: %s", res.exitCode, res.stderr)
			}
			for _, path := range []string{zeHome, launcherPath} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the removal kept %s: %v", path, err)
				}
			}
		})
	}
}

// VALIDATES: `ze install release` refuses a prefix that belongs to the
// distribution, and one that a package marks, before tar runs.
// PREVENTS: an archive written over files that a package manager owns.
func TestInstallReleaseRefusesADistributionPrefix(t *testing.T) {
	refused := func(t *testing.T, launcherPath, wantFix string) {
		t.Helper()
		ran := filepath.Join(t.TempDir(), "tar-ran")
		tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
		writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
		res := runLauncher(t, launcherPath, []string{stubTar(t, "echo yes >'"+ran+"'\n")}, []string{"install", "release", tarball})
		if res.exitCode != 1 {
			t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
		}
		if !strings.Contains(lastLine(res.stderr), wantFix) {
			t.Errorf("last line = %q, want %q", lastLine(res.stderr), wantFix)
		}
		if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("tar ran before the refusal: %v", err)
		}
	}

	// The test cannot place a launcher in /usr, so it tells the launcher that it
	// stands there. The Ze home stays the test's own.
	for _, prefix := range []string{"/", "/usr"} {
		t.Run(prefix, func(t *testing.T) {
			launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "usr"))
			writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\nexit 0\n")
			const after = "\n# Prints $1 as one shell word"
			script := strings.Replace(string(installlayout.LauncherScript), after, "\nze_prefix="+prefix+after, 1)
			if script == string(installlayout.LauncherScript) {
				t.Fatalf("launcher.sh no longer holds %q", after)
			}
			if err := os.WriteFile(launcherPath, []byte(script), 0o755); err != nil { //nolint:gosec // launcher executable
				t.Fatal(err)
			}
			refused(t, launcherPath, "fix: sudo tar -C / -xzf '")
			assertEntries(t, zeHome, "26.48.61")
		})
	}

	t.Run("package marker without a version", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "opt", "ze")
		launcherPath, zeHome := placeLauncher(t, prefix)
		marker := installlayout.InstallMethodPath(prefix)
		if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(marker, []byte(installlayout.InstallMethodDeb+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, launcherPath, "sudo apt install --reinstall ze")
		assertEntries(t, zeHome)
	})
}

// VALIDATES: AC-7 -- `ze install release` prints the pre-restart validation
// command naming the installed release after placing the version directory.
// PREVENTS: manual installs silently omitting the config validation step before
// restarting into a new release.
func TestLauncherPrintsPreRestartValidate(t *testing.T) {
	prefix := filepath.Join(realTempDir(t), "opt", "ze")
	launcherPath, zeHome := placeLauncher(t, prefix)
	writeStubVersion(t, zeHome, "26.48.61", "#!/bin/sh\nexit 0\n")

	tarball := filepath.Join(realTempDir(t), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")

	res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
	if res.exitCode != 0 {
		t.Fatalf("install release exit = %d: %s", res.exitCode, res.stderr)
	}
	wantLine := "ZE_VERSION=26.49.41 ze config validate --local <config-file>"
	if !strings.Contains(res.stdout, "To validate your configuration before restarting:") {
		t.Errorf("stdout missing pre-restart validation header:\n%s", res.stdout)
	}
	if !strings.Contains(res.stdout, wantLine) {
		t.Errorf("stdout missing %q:\n%s", wantLine, res.stdout)
	}
}

// VALIDATES: a release is chosen only once it is complete. An archive that is
// cut short, holds no version, or whose extraction is killed leaves the
// installed version chosen, and the next run removes what the killed one left.
// PREVENTS: a truncated program that the launcher starts because it is newest.
func TestInstallReleasePlacesOnlyACompleteVersion(t *testing.T) {
	const kept = "26.48.61"
	place := func(t *testing.T) (launcherPath, zeHome string) {
		t.Helper()
		launcherPath, zeHome = placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
		writeStubVersion(t, zeHome, kept, "#!/bin/sh\necho kept\n")
		return launcherPath, zeHome
	}
	assertKept := func(t *testing.T, launcherPath string) {
		t.Helper()
		if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "kept\n" {
			t.Errorf("the launcher ran %q, want the version installed before: %s", res.stdout, res.stderr)
		}
	}

	for name, damage := range map[string]func(t *testing.T, tarball string){
		"cut short": func(t *testing.T, tarball string) {
			writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
			info, err := os.Stat(tarball)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(tarball, info.Size()/2); err != nil {
				t.Fatal(err)
			}
		},
		"no version": func(t *testing.T, tarball string) {
			writeReleaseTarball(t, tarball, "unnamed", "NEW=unnamed")
		},
	} {
		t.Run(name, func(t *testing.T) {
			launcherPath, zeHome := place(t)
			tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
			damage(t, tarball)
			res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
			if res.exitCode != 1 {
				t.Errorf("exit = %d, want 1: %s", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stderr, "nothing was installed") {
				t.Errorf("stderr does not say that nothing was installed:\n%s", res.stderr)
			}
			assertEntries(t, zeHome, kept)
			assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
			assertKept(t, launcherPath)
		})
	}

	t.Run("killed", func(t *testing.T) {
		launcherPath, zeHome := place(t)
		tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
		writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
		partial := stubTar(t, "mkdir -p \"$2/lib/ze/26.49.41\"\n"+
			"printf '#!/bin/sh\\necho partial\\n' >\"$2/lib/ze/26.49.41/ze\"\n"+
			"chmod 755 \"$2/lib/ze/26.49.41/ze\"\n"+
			"kill -KILL \"$PPID\"\n")
		if res := runLauncher(t, launcherPath, []string{partial}, []string{"install", "release", tarball}); res.exitCode == 0 {
			t.Fatalf("the killed launcher succeeded: %s", res.stderr)
		}
		if got := entryNames(t, zeHome); len(got) != 2 {
			t.Fatalf("%s holds %v, want the kept version and one leftover", zeHome, got)
		}
		assertKept(t, launcherPath)

		if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
			t.Fatalf("install after the kill = %d: %s", res.exitCode, res.stderr)
		}
		assertEntries(t, zeHome, kept, "26.49.41")
		assertEntries(t, filepath.Dir(launcherPath), installlayout.BinaryName)
	})
}

// VALIDATES: installing the number that is already installed replaces the whole
// version and the launcher.
// PREVENTS: files of two builds mixed in one version directory.
func TestInstallReleaseReplacesTheSameNumber(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	if err := os.WriteFile(launcherPath, slices.Concat(installlayout.LauncherScript, []byte("# earlier\n")), 0o755); err != nil { //nolint:gosec // launcher executable
		t.Fatal(err)
	}
	writeStubVersion(t, zeHome, "26.49.41", "#!/bin/sh\nexit 0\n")
	version := filepath.Join(zeHome, "26.49.41")
	if err := os.WriteFile(filepath.Join(version, "earlier.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertEntries(t, zeHome, "26.49.41")
	assertEntries(t, version, "LICENSE", "README.md", installlayout.BinaryName)
	launcher, err := os.ReadFile(launcherPath) //nolint:gosec // test launcher in temp dir
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(launcher, installlayout.LauncherScript) {
		t.Error("the launcher is not the one of the archive")
	}
	if res := runLauncher(t, launcherPath, nil, []string{"version"}); res.stdout != "NEW=26.49.41\n" {
		t.Errorf("the launcher ran %q: %s", res.stdout, res.stderr)
	}
}

// VALIDATES: an install removes the hidden files of a run that ended, and keeps
// those of one that still runs.
// PREVENTS: leftovers that pile up, and one install deleting another's files.
func TestInstallReleaseClearsOnlyDeadLeftovers(t *testing.T) {
	launcherPath, zeHome := placeLauncher(t, filepath.Join(t.TempDir(), "opt", "ze"))
	ended := exec.CommandContext(t.Context(), "true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	dead, live := strconv.Itoa(ended.Process.Pid), strconv.Itoa(os.Getpid())
	binDir := filepath.Dir(launcherPath)
	for _, dir := range []string{
		filepath.Join(zeHome, ".installing-"+dead),
		filepath.Join(zeHome, ".removing-26.40.41."+dead),
		filepath.Join(binDir, ".ze-installing-"+dead),
		filepath.Join(zeHome, ".installing-"+live),
	} {
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	tarball := filepath.Join(t.TempDir(), "ze.tar.gz")
	writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")
	if res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball}); res.exitCode != 0 {
		t.Fatalf("exit = %d: %s", res.exitCode, res.stderr)
	}
	assertEntries(t, zeHome, ".installing-"+live, "26.49.41")
	assertEntries(t, binDir, installlayout.BinaryName)
}
