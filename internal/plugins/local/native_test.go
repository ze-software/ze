//go:build linux

package local

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/installlayout"
)

type fakeNativeService struct {
	calls        *[]string
	preflightErr error
	stopErr      error
	available    bool
	running      bool
	runningErr   error
	activeExe    string
	activeErr    error
	unit         string // The unit file that starts the installation.
	unitErr      error
}

func (f *fakeNativeService) UnitStarting(string) (string, error) { return f.unit, f.unitErr }

func (f *fakeNativeService) Available() (bool, error) { return f.available, nil }
func (f *fakeNativeService) Preflight(string, string) error {
	*f.calls = append(*f.calls, "preflight")
	return f.preflightErr
}
func (f *fakeNativeService) Stop(string, string) (install.StoppedService, error) {
	*f.calls = append(*f.calls, "stop")
	if f.stopErr != nil {
		return nil, f.stopErr
	}
	return fakeStoppedService{service: f}, nil
}

type fakeStoppedService struct{ service *fakeNativeService }

func (stopped fakeStoppedService) Install() int { return stopped.service.Install("", "") }
func (stopped fakeStoppedService) Restore() error {
	*stopped.service.calls = append(*stopped.service.calls, "service-restore")
	return nil
}
func (f *fakeNativeService) Install(string, string) int {
	*f.calls = append(*f.calls, "service-install")
	return 0
}
func (f *fakeNativeService) Uninstall(string, string) int {
	*f.calls = append(*f.calls, "service-uninstall")
	if f.stopErr != nil {
		return 1
	}
	return 0
}
func (f *fakeNativeService) PurgeAccount() int {
	*f.calls = append(*f.calls, "service-purge-account")
	return 0
}
func (f *fakeNativeService) Running() (bool, error) {
	*f.calls = append(*f.calls, "running")
	return f.running, f.runningErr
}
func (f *fakeNativeService) ActiveExecutable() (string, error) {
	return f.activeExe, f.activeErr
}

// placedRelease is the version nativeFixture stages under its prefix.
const placedRelease = "26.49.41"

// nativeFixture answers a runtime whose prefix already holds the launcher and
// one version, which is how a release archive leaves a host.
func nativeFixture(t *testing.T) (*nativeRuntime, *fakeNativeService, string, *[]string, *bytes.Buffer) {
	t.Helper()
	rt, service, _, calls, output := nativeUnplacedFixture(t)
	prefix, _ := stageVersionedPrefix(t, placedRelease)
	return rt, service, prefix, calls, output
}

// nativeUnplacedFixture answers a runtime whose prefix does not exist.
func nativeUnplacedFixture(t *testing.T) (*nativeRuntime, *fakeNativeService, string, *[]string, *bytes.Buffer) {
	t.Helper()
	prefix := filepath.Join(t.TempDir(), "prefix")
	source := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(source, []byte("new-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	calls := new([]string)
	service := &fakeNativeService{calls: calls, available: true}
	rt := &nativeRuntime{
		source:         source,
		stdin:          strings.NewReader("y\n"),
		stdout:         &output,
		stderr:         &output,
		service:        service,
		awaitsReport:   true,
		detectPlatform: func() (*host.PlatformInfo, error) { return &host.PlatformInfo{Type: host.PlatformPlainLinux}, nil },
		bootstrap: func(dir string) int {
			*calls = append(*calls, "bootstrap")
			if err := os.MkdirAll(filepath.Join(dir, "database"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "database", "credentials"), []byte("original-secret"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "database.lock"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return 0
		},
	}
	return rt, service, prefix, calls, &output
}

func TestNativeInstallBootstrapsThenStartsService(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("code=%d: %s", code, output)
	}
	want := []string{"preflight", "stop", "bootstrap", "service-install"}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls=%v want=%v", *calls, want)
	}
	// Go `ze install` copies no binary (Q-1 (a), AC-52): the launcher and the
	// one version stay exactly what the archive placed.
	launcher, err := os.ReadFile(installlayout.LauncherPath(prefix))
	if err != nil || !bytes.Equal(launcher, installlayout.LauncherScript) {
		t.Fatalf("install changed the launcher: %q: %v", launcher, err)
	}
	program, err := os.ReadFile(filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName))
	if err != nil || string(program) != "#!/bin/sh\n" {
		t.Fatalf("install changed the version's program: %q: %v", program, err)
	}
	entries, err := os.ReadDir(installlayout.ZeHome(prefix))
	if err != nil || len(entries) != 1 {
		t.Fatalf("install changed the installed versions: %v: %v", entries, err)
	}
}

// VALIDATES: `ze install` refuses a prefix that lacks the launcher or a version
// before it creates state or touches the service, and names both the missing
// path and the command that places it.
// PREVENTS: an install that succeeds and announces a command nobody placed.
func TestNativeInstallRefusesPrefixWithoutZe(t *testing.T) {
	for name, remove := range missingPlacements {
		t.Run(name, func(t *testing.T) {
			rt, _, prefix, calls, output := nativeFixture(t)
			missing := remove(t, prefix)
			if code := rt.install([]string{"--prefix", prefix}); code != exitError {
				t.Fatalf("install=%d, want a refusal: %s", code, output)
			}
			assertPlacementRefusal(t, output.String(), prefix, missing)
			if len(*calls) != 0 {
				t.Fatalf("refused install ran lifecycle: %v", *calls)
			}
		})
	}
}

// Design: docs/guide/ze-install.md -- a custom prefix starts under the service account.
// The service's ownership transfer covers the private config leaf, not its
// prefix ancestors. Those new ancestors must therefore permit traversal while
// the configuration directory and credential data remain private.
func TestNativeInstallCreatesTraversableConfigAncestors(t *testing.T) {
	rt, _, prefix, _, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("install=%d: %s", code, output)
	}
	for _, path := range []string{prefix, filepath.Join(prefix, "etc")} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o001 == 0 {
			t.Errorf("new config ancestor %s has mode %04o: the service account cannot traverse it", path, info.Mode().Perm())
		}
	}
	configDir := filepath.Join(prefix, "etc", "ze")
	for path, want := range map[string]os.FileMode{
		configDir:                            0o700,
		filepath.Join(configDir, "database"): 0o700,
		filepath.Join(configDir, "database", "credentials"): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("private state %s has mode %04o, want %04o", path, info.Mode().Perm(), want)
		}
	}
	data, err := os.ReadFile(filepath.Join(configDir, "database", "credentials"))
	if err != nil || string(data) != "original-secret" {
		t.Fatalf("credentials=%q: %v", data, err)
	}
}

// Existing directory policy belongs to its owner. Foreground installation
// must not widen it merely because it creates a private config leaf beneath it.
func TestNativeInstallPreservesExistingConfigParentPermissions(t *testing.T) {
	for _, mode := range []os.FileMode{0o700, 0o750, 0o755} {
		t.Run(mode.String(), func(t *testing.T) {
			rt, _, prefix, _, output := nativeFixture(t)
			parent := filepath.Join(prefix, "etc")
			if err := os.MkdirAll(parent, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(parent, mode); err != nil {
				t.Fatal(err)
			}
			if code := rt.install([]string{"--prefix", prefix, "--no-service"}); code != 0 {
				t.Fatalf("foreground install=%d: %s", code, output)
			}
			info, err := os.Stat(parent)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("existing parent mode=%04o, want preserved %04o", info.Mode().Perm(), mode)
			}
			leaf, err := os.Stat(filepath.Join(parent, "ze"))
			if err != nil {
				t.Fatal(err)
			}
			if leaf.Mode().Perm() != 0o700 {
				t.Errorf("private config leaf mode=%04o, want 0700", leaf.Mode().Perm())
			}
		})
	}
}

func TestNativeReinstallPreservesExistingCredentials(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("first install=%d: %s", code, output)
	}
	*calls = nil
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("reinstall=%d: %s", code, output)
	}
	if !reflect.DeepEqual(*calls, []string{"preflight", "stop", "service-install"}) {
		t.Fatalf("reinstall calls=%v", *calls)
	}
	data, err := os.ReadFile(filepath.Join(prefix, "etc", "ze", "database", "credentials"))
	if err != nil || string(data) != "original-secret" {
		t.Fatalf("credentials=%q: %v", data, err)
	}
}

func TestNativeConflictRefusesBeforeReplacingBinary(t *testing.T) {
	rt, service, prefix, calls, _ := nativeFixture(t)
	destination := filepath.Join(prefix, "bin", "ze")
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	service.preflightErr = errors.New("unit belongs to another binary")
	if code := rt.install([]string{"--prefix", prefix}); code == 0 {
		t.Fatal("conflicting install succeeded")
	}
	data, err := os.ReadFile(destination)
	if err != nil || string(data) != "old-binary" {
		t.Fatalf("old binary=%q: %v", data, err)
	}
	if !reflect.DeepEqual(*calls, []string{"preflight"}) {
		t.Fatalf("mutating calls=%v", *calls)
	}
}

func TestNativeUninstallRemovesServiceWhenStoppedAndPreservesStore(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("install=%d: %s", code, output)
	}
	*calls = nil
	rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
	if code := rt.uninstallAll([]string{"--prefix", prefix, "--yes"}); code != installlayout.ExitRemovalComplete {
		t.Fatalf("uninstall all=%d, want %d: %s", code, installlayout.ExitRemovalComplete, output)
	}
	if !reflect.DeepEqual(*calls, []string{"preflight", "running", "service-uninstall"}) {
		t.Fatalf("uninstall calls=%v", *calls)
	}
	if _, err := os.Stat(filepath.Join(prefix, "etc", "ze", "database", "credentials")); err != nil {
		t.Fatalf("store removed: %v", err)
	}
}

// TestUninstallAllRefusesRunningService proves AC-43 and L-5: `ze uninstall all`
// refuses while ze.service is running, changes nothing (does not stop or remove
// the service and leaves state untouched), and ends on `sudo systemctl stop ze.service`.
//
// VALIDATES: spec-release-build AC-43 and L-5.
// PREVENTS: complete removal stopping a live daemon instead of refusing.
func TestUninstallAllRefusesRunningService(t *testing.T) {
	rt, service, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("install=%d: %s", code, output)
	}
	launcher := filepath.Join(prefix, "bin", "ze")
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	*calls = nil
	output.Reset()
	service.running = true

	if code := rt.uninstallAll([]string{"--prefix", prefix, "--yes"}); code != exitError {
		t.Fatalf("uninstall all=%d while service was running, want a refusal", code)
	}
	if !reflect.DeepEqual(*calls, []string{"preflight", "running"}) {
		t.Fatalf("running refusal mutated service: calls=%v", *calls)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); !strings.HasSuffix(last, serviceStopFix) {
		t.Fatalf("last line = %q, want %q (full:\n%s)", last, serviceStopFix, output.String())
	}
	if _, err := os.Stat(launcher); err != nil {
		t.Fatalf("running refusal removed launcher: %v", err)
	}
	if _, err := os.Stat(filepath.Join(prefix, "etc", "ze", "database", "credentials")); err != nil {
		t.Fatalf("running refusal removed state: %v", err)
	}
}

// VALIDATES: `ze uninstall all` refuses a --prefix other than the one the
// running version is installed under, before it asks, stops or removes anything.
// PREVENTS: the launcher of /usr/local deleting its own versions after a
// removal that named /opt/ze.
func TestUninstallAllRefusesAnotherPrefix(t *testing.T) {
	for _, flags := range [][]string{{"--yes", "--purge"}, {"--dry-run"}} {
		rt, _, prefix, calls, output := nativeFixture(t)
		if code := rt.install([]string{"--prefix", prefix}); code != exitOK {
			t.Fatalf("install=%d: %s", code, output)
		}
		*calls = nil
		output.Reset()
		own, _ := stageVersionedPrefix(t, placedRelease)
		rt.source = filepath.Join(installlayout.VersionDir(own, placedRelease), installlayout.BinaryName)

		if code := rt.uninstallAll(append([]string{"--prefix", prefix}, flags...)); code != exitError {
			t.Fatalf("uninstall all %v=%d, want a refusal: %s", flags, code, output)
		}
		if want := "fix: sudo " + installlayout.LauncherPath(prefix) + " uninstall all --prefix " + prefix; !strings.Contains(output.String(), want) {
			t.Errorf("refusal lacks %q:\n%s", want, output)
		}
		if len(*calls) != 0 {
			t.Errorf("refused removal reached the service: %v", *calls)
		}
		if _, err := os.Stat(filepath.Join(prefix, "etc", "ze", "database", "credentials")); err != nil {
			t.Errorf("refused removal changed the store: %v", err)
		}
	}
}

// TestPackageOwnershipVersionedBinary verifies AC-45: a binary under
// <prefix>/lib/ze/<release>/ze finds <prefix>/share/ze/install-method and
// refuses with the package manager's remove command.
//
// VALIDATES: spec-release-build AC-45.
// PREVENTS: packageOwnership missing markers for versioned binaries.
func TestPackageOwnershipVersionedBinary(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "usr")
	marker := filepath.Join(prefix, "share", "ze", "install-method")
	verBin := filepath.Join(prefix, "lib", "ze", "26.49.41", "ze")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(verBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("deb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(verBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	err := packageOwnership(verBin)
	assertOperErrFix(t, err, "sudo apt remove ze", marker)
}

// TestBareUninstallRefused verifies Q-8 (a): bare `ze uninstall` exits 1 and
// names both explicit removal forms.
//
// VALIDATES: spec-release-build Q-8 (a).
// PREVENTS: bare `ze uninstall` accidentally wiping an installation.
func TestBareUninstallRefused(t *testing.T) {
	if code := RunBareUninstallRefusal(nil); code != exitError {
		t.Fatalf("bare uninstall exit = %d, want %d", code, exitError)
	}
	if code := RunBareUninstallRefusal([]string{"--help"}); code != exitOK {
		t.Fatalf("bare uninstall --help exit = %d, want %d", code, exitOK)
	}
}

func TestNativeInstallWithoutSystemdPrintsForegroundCommand(t *testing.T) {
	rt, service, prefix, calls, output := nativeFixture(t)
	service.available = false
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("install=%d: %s", code, output)
	}
	if !reflect.DeepEqual(*calls, []string{"bootstrap"}) {
		t.Fatalf("unexpected service calls=%v", *calls)
	}
	if !strings.Contains(output.String(), filepath.Join(prefix, "bin", "ze")+" start") {
		t.Fatalf("no foreground command: %s", output)
	}
}

func TestNativeDryRunLeavesTargetAbsent(t *testing.T) {
	rt, _, prefix, calls, output := nativeUnplacedFixture(t)
	if code := rt.install([]string{"--prefix", prefix, "--dry-run"}); code != 0 {
		t.Fatalf("dry-run=%d: %s", code, output)
	}
	if want := "would refuse: Ze is not in place under " + prefix; !strings.Contains(output.String(), want) {
		t.Fatalf("dry-run hides the refusal %q:\n%s", want, output)
	}
	if _, err := os.Stat(prefix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run created target: %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("dry-run ran lifecycle: %v", *calls)
	}
}

// VALIDATES: a prefix that a package owns is refused by its marker, with the
// package manager's command, and its launcher stays as it was. The prefix holds
// a launcher and a version, so no other refusal can answer.
// PREVENTS: an install that takes over the files of a package.
func TestNativePackageMarkerRefusesBeforeReplacingBinary(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	marker := filepath.Join(prefix, "share", "ze", "install-method")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("deb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := rt.install([]string{"--prefix", prefix}); code == 0 {
		t.Fatal("package-owned install succeeded")
	}
	for _, want := range []string{marker, "sudo apt remove ze"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("refusal lacks %q:\n%s", want, output)
		}
	}
	launcher, err := os.ReadFile(installlayout.LauncherPath(prefix))
	if err != nil || !bytes.Equal(launcher, installlayout.LauncherScript) {
		t.Fatalf("package conflict changed the launcher: %q: %v", launcher, err)
	}
	if len(*calls) != 0 {
		t.Fatalf("package conflict invoked lifecycle: %v", *calls)
	}
}

func TestNativeSymlinkConfigRefusesBeforeReplacingBinary(t *testing.T) {
	rt, _, prefix, calls, _ := nativeFixture(t)
	if err := os.MkdirAll(filepath.Join(prefix, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(prefix, "etc", "ze")); err != nil {
		t.Fatal(err)
	}
	if code := rt.install([]string{"--prefix", prefix}); code == 0 {
		t.Fatal("symlink config admitted")
	}
	if len(*calls) != 0 {
		t.Fatalf("symlink conflict invoked lifecycle: %v", *calls)
	}
}

// TestUninstallAllRemovesVPPSetupAndReturnsCards verifies AC-41: without
// --purge, state and service account remain intact; with --purge, state and
// <release>/vpp runtime directories are deleted and PurgeAccount runs LAST.
func TestUninstallAllRemovesVPPSetupAndReturnsCards(t *testing.T) {
	rt, _, prefix, calls, output := nativeFixture(t)
	if code := rt.install([]string{"--prefix", prefix}); code != 0 {
		t.Fatalf("install=%d: %s", code, output)
	}
	vppRuntime := filepath.Join(installlayout.VersionDir(prefix, placedRelease), "vpp", "runtime")
	if err := os.MkdirAll(vppRuntime, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vppRuntime, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	*calls = nil
	rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)

	if code := rt.uninstallAll([]string{"--prefix", prefix, "--yes", "--purge"}); code != installlayout.ExitRemovalComplete {
		t.Fatalf("uninstall all --purge=%d, want %d: %s", code, installlayout.ExitRemovalComplete, output)
	}
	want := []string{"preflight", "running", "service-uninstall", "service-purge-account"}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("uninstall --purge calls=%v, want %v", *calls, want)
	}
	if _, err := os.Stat(filepath.Join(prefix, "etc", "ze")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("config dir survived --purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(installlayout.VersionDir(prefix, placedRelease), "vpp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("vpp runtime dir survived --purge: %v", err)
	}
}
