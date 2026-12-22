//go:build linux

// Design: docs/architecture/cli/plugin-modes.md -- what `ze uninstall all` answers the launcher.

package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// VALIDATES: a prefix typed through a symbolic link is refused with the command
// that works, on the directory the link leads to.
// PREVENTS: a fix line that repeats the command just refused.
func TestUninstallAllNamesTheRealPrefixBehindALink(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(prefix, linked); err != nil {
		t.Fatal(err)
	}
	rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
	if code := rt.uninstallAll([]string{"--prefix", linked, "--yes"}); code != exitError {
		t.Fatalf("uninstall all through a link=%d, want a refusal: %s", code, output)
	}
	want := "fix: sudo " + installlayout.LauncherPath(prefix) + " uninstall all --prefix " + prefix + "\n"
	if !strings.Contains(output.String(), want) {
		t.Errorf("refusal lacks %q:\n%s", want, output)
	}
	if len(*calls) != 0 {
		t.Errorf("refused removal reached the service: %v", *calls)
	}
}

// VALIDATES: a removal answers ExitRemovalComplete, and a dry run or a request
// for help answers success in every spelling, without reaching the service.
// PREVENTS: the launcher deleting an installation it was asked to describe.
func TestUninstallAllReportsOnlyARealRemoval(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		want  int
	}{
		{flags: []string{"--dry-run"}, want: exitOK},
		{flags: []string{"--dry-run=false", "--dry-run"}, want: exitOK},
		{flags: []string{"--help"}, want: exitOK},
		{flags: []string{"--help=true"}, want: exitOK},
		{flags: []string{"-h=1"}, want: exitOK},
		{flags: []string{"--dry-run", "--dry-run=false"}, want: installlayout.ExitRemovalComplete},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			rt, _, prefix, calls, output := nativeFixture(t)
			if code := rt.install([]string{"--prefix", prefix}); code != exitOK {
				t.Fatalf("install=%d: %s", code, output)
			}
			*calls = nil
			rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
			args := append([]string{"--prefix", prefix, "--yes"}, tc.flags...)
			if code := rt.uninstallAll(args); code != tc.want {
				t.Fatalf("uninstall all %v=%d, want %d: %s", tc.flags, code, tc.want, output)
			}
			if reached := len(*calls) != 0; reached != (tc.want == installlayout.ExitRemovalComplete) {
				t.Errorf("uninstall all %v called the service with %v", tc.flags, *calls)
			}
		})
	}
}

// VALIDATES: a version that no reporting launcher started refuses a removal, its
// dry run and its help before anything runs. An older or missing launcher gets the
// command that replaces it, and a current one gets the command that starts it.
// PREVENTS: an old launcher, kept by a self-update, deleting the installation
// after a dry run, and an archive asked for when the launcher is already right.
func TestUninstallAllRefusesAnOutdatedLauncher(t *testing.T) {
	replace := func(_, prefix string) (says, fix string) {
		return "this release or newer", placementFix(prefix)
	}
	for _, tc := range []struct {
		name  string
		place func(launcher string) error
		want  func(launcher, prefix string) (says, fix string)
	}{
		{name: "older launcher", want: replace, place: func(launcher string) error {
			return os.WriteFile(launcher, []byte("#!/bin/sh\nexit 0\n"), 0o755)
		}},
		{name: "current launcher", place: func(string) error { return nil }, want: func(launcher, _ string) (says, fix string) {
			return "was not started by its launcher", "sudo " + launcher + " uninstall all"
		}},
		{name: "current launcher that cannot run", want: replace, place: func(launcher string) error {
			return os.Chmod(launcher, 0o644)
		}},
		{name: "no launcher", want: replace, place: os.Remove},
	} {
		for _, option := range []string{"--yes", "--dry-run", "--help=true"} {
			t.Run(tc.name+" "+option, func(t *testing.T) {
				rt, _, prefix, calls, output := nativeFixture(t)
				rt.awaitsReport = false
				launcher := installlayout.LauncherPath(prefix)
				if err := tc.place(launcher); err != nil {
					t.Fatal(err)
				}
				rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
				if code := rt.uninstallAll([]string{"--prefix", prefix, option}); code != exitError {
					t.Fatalf("uninstall all %s=%d, want a refusal: %s", option, code, output)
				}
				says, fix := tc.want(launcher, prefix)
				for _, want := range []string{says, launcher} {
					if !strings.Contains(output.String(), want) {
						t.Errorf("refusal lacks %q:\n%s", want, output)
					}
				}
				if !strings.HasSuffix(output.String(), "fix: "+fix+"\n") {
					t.Errorf("refusal does not end with the fix %q:\n%s", fix, output)
				}
				if len(*calls) != 0 {
					t.Errorf("refused removal reached the service: %v", *calls)
				}
			})
		}
	}
}

// VALIDATES: a prefix that a package owns is refused with the command that
// removes the package, whether or not the launcher reports. /usr is refused
// without a marker too.
// PREVENTS: a fix that names an archive for files the package manager owns.
func TestUninstallAllNamesThePackageRemoval(t *testing.T) {
	for _, awaits := range []bool{true, false} {
		rt, _, prefix, calls, output := nativeFixture(t)
		rt.awaitsReport = awaits
		marker := installlayout.InstallMethodPath(prefix)
		if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(marker, []byte(installlayout.InstallMethodDeb+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
		if code := rt.uninstallAll([]string{"--yes"}); code != exitError {
			t.Fatalf("reporting launcher %v: uninstall all=%d, want a refusal: %s", awaits, code, output)
		}
		if want := "fix: " + packageRemoveCommand(installlayout.InstallMethodDeb); !strings.Contains(output.String(), want) {
			t.Errorf("reporting launcher %v: refusal lacks %q:\n%s", awaits, want, output)
		}
		if len(*calls) != 0 {
			t.Errorf("reporting launcher %v: refused removal reached the service: %v", awaits, *calls)
		}
	}
	for _, prefix := range []string{"/", "/usr"} {
		if err := packageRemoval(prefix); err == nil {
			t.Errorf("the removal of %s is not refused", prefix)
		}
	}
}

// VALIDATES: a removal that would leave the service unit is refused before
// anything changes, with --no-service and where no systemd runs. The fix removes
// the unit, and --purge stays on the command. A unit of another installation
// does not block, and a unit that cannot be read does.
// PREVENTS: an enabled ze.service whose program is gone, failing at every boot.
func TestUninstallAllRefusesToStrandTheUnit(t *testing.T) {
	const unit = "/etc/systemd/system/ze.service"
	for _, tc := range []struct {
		name      string
		available bool
		unit      string
		unitErr   error
		flags     []string
		want      func(launcher string) []string // Nil when the removal goes on.
	}{
		{name: "no-service", available: true, unit: unit, flags: []string{"--no-service"}, want: func(launcher string) []string {
			return []string{unit + " still starts " + launcher, "Without --no-service", "fix: sudo " + launcher + " uninstall all\n"}
		}},
		{name: "no-service with purge", available: true, unit: unit, flags: []string{"--no-service", "--purge"}, want: func(launcher string) []string {
			return []string{"fix: sudo " + launcher + " uninstall all --purge\n"}
		}},
		{name: "chroot", unit: unit, want: func(launcher string) []string {
			return []string{"no systemd runs here", "Then run sudo " + launcher + " uninstall all", "fix: sudo systemctl disable ze.service; sudo rm -f " + unit + "\n"}
		}},
		{name: "chroot with no-service", unit: unit, flags: []string{"--no-service"}, want: func(string) []string {
			return []string{"fix: sudo systemctl disable ze.service; sudo rm -f " + unit + "\n"}
		}},
		{name: "unreadable unit", unitErr: os.ErrPermission, want: func(string) []string {
			return []string{"cannot tell whether a ze.service unit starts", "fix: systemctl cat ze.service\n"}
		}},
		{name: "no unit", flags: []string{"--no-service"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, service, prefix, calls, output := nativeFixture(t)
			if code := rt.install([]string{"--prefix", prefix}); code != exitOK {
				t.Fatalf("install=%d: %s", code, output)
			}
			*calls = nil
			output.Reset()
			service.available, service.unit, service.unitErr = tc.available, tc.unit, tc.unitErr
			rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
			code := rt.uninstallAll(append([]string{"--yes"}, tc.flags...))
			if tc.want == nil {
				if code != installlayout.ExitRemovalComplete {
					t.Fatalf("uninstall all=%d, want %d: %s", code, installlayout.ExitRemovalComplete, output)
				}
				return
			}
			if code != exitError {
				t.Fatalf("uninstall all=%d, want a refusal: %s", code, output)
			}
			for _, want := range tc.want(installlayout.LauncherPath(prefix)) {
				if !strings.Contains(output.String(), want) {
					t.Errorf("refusal lacks %q:\n%s", want, output)
				}
			}
			if len(*calls) != 0 {
				t.Errorf("refused removal reached the service: %v", *calls)
			}
			if _, err := os.Stat(filepath.Join(prefix, "etc", "ze", "database", "credentials")); err != nil {
				t.Errorf("refused removal changed the store: %v", err)
			}
		})
	}
}

// VALIDATES: a binary outside any version directory answers success, because no
// launcher waits for its report, and prints the command that deletes the files.
// PREVENTS: exit status 10 and a promise that a launcher will delete them.
func TestUninstallAllFromALooseBinaryNamesTheNextStep(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != exitOK {
		t.Fatalf("install=%d: %s", code, output)
	}
	*calls = nil
	output.Reset()
	if code := rt.uninstallAll([]string{"--prefix", prefix, "--yes"}); code != exitOK {
		t.Fatalf("uninstall all=%d, want %d: %s", code, exitOK, output)
	}
	want := "to delete them, run: sudo rm -rf '" + installlayout.ZeHome(prefix) + "' '" + installlayout.LauncherPath(prefix) + "'\n"
	if !strings.HasSuffix(output.String(), want) {
		t.Errorf("output does not end with %q:\n%s", want, output)
	}
	if strings.Contains(output.String(), "itself") {
		t.Errorf("output says that a launcher deletes the files:\n%s", output)
	}
	if len(*calls) == 0 {
		t.Error("the removal did not reach the service")
	}
}

// VALIDATES: a --prefix that holds no launcher is refused with a command that
// can run, and a path that a shell would split is quoted in the fix.
// PREVENTS: a fix that starts a launcher which does not exist.
func TestUninstallAllRefusesAPrefixWithoutALauncher(t *testing.T) {
	rt, _, prefix, _, output := nativeFixture(t)
	rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
	other := t.TempDir()
	if code := rt.uninstallAll([]string{"--prefix", other, "--yes"}); code != exitError {
		t.Fatalf("uninstall all=%d, want a refusal: %s", code, output)
	}
	for _, want := range []string{"no Ze launcher is installed at " + installlayout.LauncherPath(other), "fix: ls " + installlayout.ZeHome(other) + "\n"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("refusal lacks %q:\n%s", want, output)
		}
	}

	spaced, link := filepath.Join(t.TempDir(), "my ze"), filepath.Join(t.TempDir(), "link")
	launcher := installlayout.LauncherPath(spaced)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, installlayout.LauncherScript, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(spaced, link); err != nil {
		t.Fatal(err)
	}
	err := requireOwnPrefix(rt.source, link)
	assertOperErrFix(t, err, "sudo '"+launcher+"' uninstall all --prefix '"+spaced+"'", "cannot remove the installation")
}

// VALIDATES: with no --prefix, a version removes the prefix it is installed
// under, and the command it prints for leftover files quotes both paths.
// PREVENTS: `/opt/ze/bin/ze uninstall all` naming the installation in /usr/local.
func TestUninstallAllDefaultsToItsOwnPrefix(t *testing.T) {
	for _, tc := range []struct {
		flag string
		code int
		want func(home, launcher string) string
	}{
		{flag: "--dry-run", code: exitOK, want: func(home, launcher string) string {
			return "remove versions: " + home + "\nremove launcher: " + launcher + "\n"
		}},
		{flag: "--yes", code: installlayout.ExitRemovalComplete, want: func(home, launcher string) string {
			return "sudo rm -rf '" + home + "' '" + launcher + "'\n"
		}},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			rt, _, prefix, _, output := nativeFixture(t)
			rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
			if code := rt.uninstallAll([]string{tc.flag}); code != tc.code {
				t.Fatalf("uninstall all %s=%d, want %d: %s", tc.flag, code, tc.code, output)
			}
			if want := tc.want(installlayout.ZeHome(prefix), installlayout.LauncherPath(prefix)); !strings.Contains(output.String(), want) {
				t.Errorf("output lacks %q:\n%s", want, output)
			}
		})
	}
	if got := removalPrefix("/download/ze"); got != defaultPrefix {
		t.Errorf("a loose binary defaults to %s, want %s", got, defaultPrefix)
	}
}
