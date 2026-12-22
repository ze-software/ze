package systemd

import (
	"errors"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/cmd/ze/install"
)

// VALIDATES: a unit that starts the Ze of another prefix is reported as that
// installation's, with its path and program, whatever else the unit holds and
// wherever it is. It does not count as a unit that starts this one, so a removal
// with --no-service can go on.
// PREVENTS: "unsupported arguments" for a service that is right for its owner.
func TestNativeServicePreflightNamesTheOtherInstallation(t *testing.T) {
	const binary = "/opt/ze/bin/ze"
	for _, tc := range []struct {
		name    string
		unit    string
		program string
		preStep bool
	}{
		{name: "standalone", unit: defaultUnitPath, program: "/usr/local/bin/ze"},
		{name: "one version", unit: defaultUnitPath, program: "/usr/local/lib/ze/26.49.41/ze"},
		{name: "package", unit: "/usr/lib/systemd/system/ze.service", program: "/usr/bin/ze", preStep: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeServiceOps()
			fake.files[tc.unit] = BuildUnitFile(UnitSpec{BinaryPath: tc.program, ConfigDir: "/etc/ze", LoadKernelModulesPreStep: tc.preStep})
			rt, _, _ := newTestRuntime(fake)
			service := nativeService{rt: rt}
			err := service.Preflight(binary, "/opt/ze/etc/ze")
			other, ok := errors.AsType[*install.OtherInstallationError](err)
			if !ok {
				t.Fatalf("Preflight = %v, want the other installation named", err)
			}
			if want := (install.OtherInstallationError{Unit: tc.unit, Program: tc.program, Binary: binary}); *other != want {
				t.Errorf("Preflight = %+v, want %+v", *other, want)
			}
			unit, err := service.UnitStarting(binary)
			if err != nil {
				t.Fatal(err)
			}
			if unit != "" {
				t.Errorf("UnitStarting = %q, want no unit", unit)
			}
			if len(fake.runCalls) != 0 {
				t.Errorf("the checks ran %v, want no command", fake.runCalls)
			}
		})
	}
}

func TestNativeServicePreflightRejectsConflictingUnit(t *testing.T) {
	fake := newFakeServiceOps()
	fake.files[defaultUnitPath] = BuildUnitFile(UnitSpec{BinaryPath: "/opt/other/bin/ze", ConfigDir: "/etc/ze"})
	rt, _, _ := newTestRuntime(fake)
	service := nativeService{rt: rt}
	if err := service.Preflight("/usr/local/bin/ze", "/etc/ze"); err == nil {
		t.Fatal("different binary admitted")
	}
	if len(fake.runCalls) != 0 {
		t.Fatalf("preflight mutated service: %v", fake.runCalls)
	}
}

// VALIDATES: the unit that starts an installation is found from files alone, in
// the order systemd reads them, whether it names the launcher or one version.
// PREVENTS: complete removal in a chroot leaving an enabled unit behind.
func TestNativeServiceFindsTheUnitThatStartsAnInstallation(t *testing.T) {
	const vendor = "/usr/lib/systemd/system/ze.service"
	unitFor := func(binary string) string {
		return BuildUnitFile(UnitSpec{BinaryPath: binary, ConfigDir: "/etc/ze"})
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{name: "none"},
		{name: "launcher", files: map[string]string{defaultUnitPath: unitFor("/usr/local/bin/ze")}, want: defaultUnitPath},
		{name: "one version", files: map[string]string{defaultUnitPath: unitFor("/usr/local/lib/ze/26.49.41/ze")}, want: defaultUnitPath},
		{name: "vendor unit", files: map[string]string{vendor: unitFor("/usr/local/bin/ze")}, want: vendor},
		{name: "another installation", files: map[string]string{defaultUnitPath: unitFor("/opt/ze/bin/ze")}},
		{name: "another installation hides the vendor unit", files: map[string]string{
			defaultUnitPath: unitFor("/opt/ze/bin/ze"), vendor: unitFor("/usr/local/bin/ze"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeServiceOps()
			delete(fake.lookPaths, "systemctl") // As in a chroot.
			maps.Copy(fake.files, tc.files)
			rt, _, _ := newTestRuntime(fake)
			got, err := nativeService{rt: rt}.UnitStarting("/usr/local/bin/ze")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("UnitStarting = %q, want %q", got, tc.want)
			}
			if len(fake.runCalls) != 0 {
				t.Errorf("UnitStarting ran %v, want no command", fake.runCalls)
			}
		})
	}
}

func TestNativeServiceReusesCompatibleAdministratorUnit(t *testing.T) {
	fake := newFakeServiceOps()
	original := strings.ReplaceAll(BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"}), "RestartSec=5", "RestartSec=12")
	fake.files[defaultUnitPath] = original
	rt, _, stderr := newTestRuntime(fake)
	service := nativeService{rt: rt}
	if err := service.Preflight("/usr/local/bin/ze", "/etc/ze"); err != nil {
		t.Fatal(err)
	}
	if code := service.Install("/usr/local/bin/ze", "/etc/ze"); code != 0 {
		t.Fatalf("install=%d: %s", code, stderr)
	}
	if fake.files[defaultUnitPath] != original {
		t.Fatal("administrator unit was rewritten")
	}
	if !reflect.DeepEqual(fake.runCalls, []string{"systemctl start ze.service"}) {
		t.Fatalf("unexpected reuse actions: %v", fake.runCalls)
	}
}

func TestNativeServiceRefusesPackagedVendorUnit(t *testing.T) {
	fake := newFakeServiceOps()
	fake.files["/usr/lib/systemd/system/ze.service"] = "vendor unit"
	rt, _, _ := newTestRuntime(fake)
	service := nativeService{rt: rt}
	if err := service.Preflight("/usr/local/bin/ze", "/etc/ze"); err == nil {
		t.Fatal("package service admitted")
	}
	if len(fake.runCalls) != 0 {
		t.Fatalf("package preflight mutated: %v", fake.runCalls)
	}
}

func TestNativeServicePreservesInactiveStateDuringUpgrade(t *testing.T) {
	fake := newFakeServiceOps()
	original := BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"})
	fake.files[defaultUnitPath] = original
	fake.outputs["systemctl show --property=ActiveState --value ze.service"] = "inactive\n"
	rt, _, stderr := newTestRuntime(fake)
	service := nativeService{rt: rt}
	stopped, err := service.Stop("/usr/local/bin/ze", "/etc/ze")
	if err != nil {
		t.Fatal(err)
	}
	if code := stopped.Install(); code != 0 {
		t.Fatalf("inactive upgrade=%d: %s", code, stderr)
	}
	if len(fake.runCalls) != 0 {
		t.Fatalf("inactive service policy changed: %v", fake.runCalls)
	}
	if fake.files[defaultUnitPath] != original {
		t.Fatal("inactive upgrade changed unit")
	}
}

func TestNativeServiceFailureRecoveryRestartsOnlyPriorActiveService(t *testing.T) {
	fake := newFakeServiceOps()
	fake.files[defaultUnitPath] = BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"})
	fake.outputs["systemctl show --property=ActiveState --value ze.service"] = "active\n"
	rt, _, _ := newTestRuntime(fake)
	stopped, err := (nativeService{rt: rt}).Stop("/usr/local/bin/ze", "/etc/ze")
	if err != nil {
		t.Fatal(err)
	}
	if err := stopped.Restore(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fake.runCalls, []string{"systemctl stop ze.service", "systemctl start ze.service"}) {
		t.Fatalf("recovery actions=%v", fake.runCalls)
	}
}

// TestInstallSystemdGivesHomeToZe proves that `ze install systemd` on a
// standalone /usr/local install hands /usr/local/lib/ze to ze:ze after
// creating the service account, writes ReadWritePaths=/usr/local/lib/ze in
// the unit, and does NOT transfer /usr/lib/ze on a package install.
//
// VALIDATES: spec-release-build AC-53 and Q-3 (a).
// PREVENTS: a standalone /usr/local install staying root-owned under
// /usr/local/lib/ze so the ze service user cannot install updates.
func TestInstallSystemdGivesHomeToZe(t *testing.T) {
	fake := newFakeServiceOps()
	fake.executablePath = "/usr/local/lib/ze/26.48.61/ze"
	fake.files["/usr/local/bin/ze"] = "#!/bin/sh\n"
	fake.files["/usr/local/lib"] = ""
	fake.files["/usr/local/lib/ze"] = ""
	fake.files["/usr/local/lib/ze/26.48.61"] = ""
	fake.files["/usr/local/lib/ze/26.48.61/ze"] = "binary"
	fake.statModes["/usr/local/bin/ze"] = 0o755
	fake.statModes["/usr/local/lib"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.48.61"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.48.61/ze"] = 0o755

	rt, _, stderr := newTestRuntime(fake)
	if code := rt.cmdInstall(nil); code != 0 {
		t.Fatalf("install exit = %d, stderr=%s", code, stderr.String())
	}

	assertCalls(t, fake.chownCalls, "/etc/ze ze:ze")
	assertCalls(t, fake.chownTreeCalls, "/usr/local/lib/ze ze:ze")
	assertContains(t, fake.files[defaultUnitPath], "ReadWritePaths=/usr/local/lib/ze\n")
	assertContains(t, fake.files[defaultUnitPath], `ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/local/bin/ze start'`)

	// A package install under /usr must NOT hand /usr/lib/ze to ze:ze or add ReadWritePaths.
	pkgFake := newFakeServiceOps()
	pkgFake.executablePath = "/usr/lib/ze/26.48.61/ze"
	pkgFake.files["/usr/bin"] = ""
	pkgFake.files["/usr/bin/ze"] = "#!/bin/sh\n"
	pkgFake.files["/usr/lib"] = ""
	pkgFake.files["/usr/lib/ze"] = ""
	pkgFake.files["/usr/lib/ze/26.48.61"] = ""
	pkgFake.files["/usr/lib/ze/26.48.61/ze"] = "binary"
	pkgFake.statModes["/usr/bin"] = os.ModeDir | 0o755
	pkgFake.statModes["/usr/bin/ze"] = 0o755
	pkgFake.statModes["/usr/lib"] = os.ModeDir | 0o755
	pkgFake.statModes["/usr/lib/ze"] = os.ModeDir | 0o755
	pkgFake.statModes["/usr/lib/ze/26.48.61"] = os.ModeDir | 0o755
	pkgFake.statModes["/usr/lib/ze/26.48.61/ze"] = 0o755

	pkgRT, _, pkgStderr := newTestRuntime(pkgFake)
	if code := pkgRT.cmdInstall(nil); code != 0 {
		t.Fatalf("pkg install exit = %d, stderr=%s", code, pkgStderr.String())
	}
	if len(pkgFake.chownTreeCalls) != 0 {
		t.Fatalf("package install must not chown Ze home: %v", pkgFake.chownTreeCalls)
	}
	if strings.Contains(pkgFake.files[defaultUnitPath], "ReadWritePaths=") {
		t.Fatalf("package install unit must not emit ReadWritePaths:\n%s", pkgFake.files[defaultUnitPath])
	}
}

// TestNativeServiceRunningAndActiveExecutable verifies Running and
// ActiveExecutable parse systemd state, MainPID, and /proc/<pid>/exe without
// guessing when the service is inactive or unreadable.
//
// VALIDATES: spec-release-build AC-39, AC-40, AC-43.
// PREVENTS: misidentifying which version directory the running ze.service uses.
func TestNativeServiceRunningAndActiveExecutable(t *testing.T) {
	fake := newFakeServiceOps()
	fake.files["/run/systemd/system"] = ""
	fake.statModes["/run/systemd/system"] = os.ModeDir | 0o755
	fake.outputs["systemctl show --property=ActiveState --value ze.service"] = "active\n"
	fake.outputs["systemctl show --property=ActiveState --property=MainPID --value ze.service"] = "active\n4321\n"
	fake.readlinks["/proc/4321/exe"] = "/usr/local/lib/ze/26.49.41/ze"

	rt, _, _ := newTestRuntime(fake)
	svc := nativeService{rt: rt}

	running, err := svc.Running()
	if err != nil {
		t.Fatalf("Running: %v", err)
	}
	if !running {
		t.Fatal("Running = false, want true")
	}

	exe, err := svc.ActiveExecutable()
	if err != nil {
		t.Fatalf("ActiveExecutable: %v", err)
	}
	if exe != "/usr/local/lib/ze/26.49.41/ze" {
		t.Fatalf("ActiveExecutable = %q, want /usr/local/lib/ze/26.49.41/ze", exe)
	}

	fake.outputs["systemctl show --property=ActiveState --value ze.service"] = "inactive\n"
	fake.outputs["systemctl show --property=ActiveState --property=MainPID --value ze.service"] = "inactive\n0\n"

	running, err = svc.Running()
	if err != nil || running {
		t.Fatalf("inactive Running = (%v, %v), want (false, nil)", running, err)
	}
	exe, err = svc.ActiveExecutable()
	if err != nil || exe != "" {
		t.Fatalf("inactive ActiveExecutable = (%q, %v), want (\"\", nil)", exe, err)
	}
}
