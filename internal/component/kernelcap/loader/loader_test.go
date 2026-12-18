// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader

package loader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

type loaderFixture struct {
	procRoot    string
	modulesBase string
	osRelease   string
	selfStatus  string
	modprobe    string
	release     string
	loaded      map[string]bool
	calls       []string
	runner      modprobeRunner
	timeout     time.Duration
}

func newLoaderFixture(t *testing.T, release string) *loaderFixture {
	t.Helper()
	// What an owner's init() enrolled belongs to the binary, not to this
	// fixture: the integration build links the traffic backend, and
	// TestLoaderLoadsActPoliceOnVendorKernel reads what it enrolled.
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.ResetForTest()
	t.Cleanup(kernelcap.ResetStartLoadRecordForTest)
	t.Cleanup(env.ResetCache)

	root := t.TempDir()
	procRoot := filepath.Join(root, "proc")
	modulesBase := filepath.Join(root, "lib", "modules")
	modDir := filepath.Join(modulesBase, release)
	if err := os.MkdirAll(filepath.Join(procRoot, "sys", "kernel"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(procRoot, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}

	modprobePath := filepath.Join(root, "sbin", "modprobe")
	if err := os.MkdirAll(filepath.Dir(modprobePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modprobePath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	osReleasePath := filepath.Join(root, "os-release")
	if err := os.WriteFile(osReleasePath, []byte("ID=debian\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	selfStatusPath := filepath.Join(procRoot, "self", "status")
	// Bit 16 (CAP_SYS_MODULE) set in CapEff.
	if err := os.WriteFile(selfStatusPath, []byte("Name:\tze\nCapEff:\t0000000000010000\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	writeFixtureFile(t, filepath.Join(procRoot, "sys", "kernel", "osrelease"), release+"\n")
	writeFixtureFile(t, filepath.Join(procRoot, "sys", "kernel", "modules_disabled"), "0\n")
	writeFixtureFile(t, filepath.Join(procRoot, "sys", "kernel", "modprobe"), modprobePath+"\n")
	writeFixtureFile(t, filepath.Join(modDir, "modules.builtin"), "")

	t.Setenv("ZE_TEST_DOCTOR_PROCFS_ROOT", procRoot)
	t.Setenv("ZE_DAEMON_LOAD_KERNEL_MODULES", "")
	env.ResetCache()

	f := &loaderFixture{
		procRoot:    procRoot,
		modulesBase: modulesBase,
		osRelease:   osReleasePath,
		selfStatus:  selfStatusPath,
		modprobe:    modprobePath,
		release:     release,
		loaded:      make(map[string]bool),
		timeout:     modprobeTimeout,
	}
	f.runner = func(_ context.Context, modprobePath, module string) (string, error) {
		f.calls = append(f.calls, modprobePath+" -- "+module)
		return "", nil
	}
	return f
}

func (f *loaderFixture) deps() loaderDeps {
	return loaderDeps{
		runModprobe:     f.runner,
		osReleasePaths:  []string{f.osRelease},
		selfStatusPath:  f.selfStatus,
		modulesRootBase: f.modulesBase,
		loadedModules:   func() map[string]bool { return f.loaded },
		timeout:         f.timeout,
	}
}

func writeFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func enrolModuleCap(subsystem, configLeaf string, inUse bool, modules ...string) {
	kernelcap.EnrolForTest(kernelcap.Capability{
		Subsystem:    subsystem,
		Component:    subsystem,
		Kernel:       "CONFIG_" + strings.ToUpper(strings.ReplaceAll(subsystem, "-", "_")),
		ConfigLeaf:   configLeaf,
		ModuleSource: kernelcap.SourceModules,
		Modules:      modules,
		CodeAbsent:   "doctor-" + subsystem + "-unavailable",
		CodeUnknown:  "doctor-" + subsystem + "-unknown",
		InUse:        func(*config.Tree) bool { return inUse },
		Probe:        func() kernelcap.Result { return kernelcap.Result{State: kernelcap.StatePresent} },
	})
}

func enrolNonModuleCap(subsystem string, source kernelcap.ModuleSource) {
	kernelcap.EnrolForTest(kernelcap.Capability{
		Subsystem:    subsystem,
		Component:    subsystem,
		Kernel:       "CONFIG_" + strings.ToUpper(strings.ReplaceAll(subsystem, "-", "_")),
		ConfigLeaf:   subsystem + " block",
		ModuleSource: source,
		CodeAbsent:   "doctor-" + subsystem + "-unavailable",
		CodeUnknown:  "doctor-" + subsystem + "-unknown",
		InUse:        func(*config.Tree) bool { return true },
		Probe:        func() kernelcap.Result { return kernelcap.Result{State: kernelcap.StatePresent} },
	})
}

// VALIDATES: a test that uses the loader fixture sees only what it enrolls
// itself, and leaves the enrolment it found.
// PREVENTS: the fixture's cleanup emptying the enrolment an owner's init()
// filled, which left TestLoaderLoadsActPoliceOnVendorKernel, a later test of
// the integration binary, with no act_police enrolment to load.
func TestLoaderFixtureRestoresTheEnrolment(t *testing.T) {
	t.Cleanup(kernelcap.SnapshotForTest())
	enrolModuleCap("fixture-restore-owner", "fixture restore", true, "fixture_restore")
	before := kernelcap.Enrolled()

	t.Run("a test using the fixture", func(t *testing.T) {
		newLoaderFixture(t, "6.12.48+deb13-amd64")
		if got := kernelcap.Enrolled(); len(got) != 0 {
			t.Errorf("the fixture starts with %v enrolled, want nothing", got)
		}
		enrolModuleCap("fixture-restore-own", "fixture own", true, "fixture_own")
	})

	if got := kernelcap.Enrolled(); !slices.Equal(got, before) {
		t.Errorf("after the fixture's test the enrolment is %v, want %v as before it", got, before)
	}
}

// VALIDATES: Phase 1 wiring of LoadForStart publishes its LoadRecord to
// kernelcap.StartLoadRecord() with a non-unspecified precondition on every
// platform, and mutating the returned record does not mutate the published
// copy.
// PREVENTS: hub startup calling LoadForStart without publishing its record for
// Refuse and doctor, or leaving PreconditionUnspecified as a zero value.
func TestLoadForStartPublishesRecord(t *testing.T) {
	t.Cleanup(kernelcap.ResetStartLoadRecordForTest)

	rec := LoadForStart(config.NewTree())
	if rec == nil {
		t.Fatal("LoadForStart returned nil")
	}
	if rec.Precondition == kernelcap.PreconditionUnspecified {
		t.Fatalf("LoadForStart left Precondition unspecified: %+v", rec)
	}
	if runtime.GOOS != "linux" {
		if rec.Precondition != kernelcap.PreconditionNotLinux {
			t.Errorf("non-Linux Precondition = %v, want PreconditionNotLinux", rec.Precondition)
		}
	}

	published := kernelcap.StartLoadRecord()
	if published == nil {
		t.Fatal("StartLoadRecord returned nil after LoadForStart")
	}
	if published.Precondition != rec.Precondition {
		t.Errorf("published Precondition = %v, want %v", published.Precondition, rec.Precondition)
	}

	rec.KernelRelease = "mutated"
	if again := kernelcap.StartLoadRecord(); again.KernelRelease == "mutated" {
		t.Error("mutating LoadForStart return value mutated the published StartLoadRecord")
	}
}

// VALIDATES: AC-3, AC-4, AC-5. On a vendor kernel, the loader runs modprobe
// only for declared modules of in-use SourceModules capabilities that are
// absent from both /proc/modules and modules.builtin, in declaration order,
// deduplicating shared modules across subsystems; unused, SourceBuiltIn, and
// SourceZeKernelOnly capabilities trigger zero execs; an empty needed set
// returns PreconditionOK with zero execs.
// PREVENTS: redundant modprobe invocations on already-loaded or built-in
// modules, or loading modules for unconfigured features.
func TestLoaderLoadsOnlyWhatIsMissing(t *testing.T) {
	t.Run("loads only missing in declaration order", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		f.loaded["already_loaded"] = true
		writeFixtureFile(t, filepath.Join(f.modulesBase, f.release, "modules.builtin"),
			"kernel/net/sched/already_builtin.ko.xz\n")

		enrolModuleCap("alpha", "alpha block", true, "already_loaded", "missing_one", "already_builtin", "missing_two")
		enrolModuleCap("bravo", "bravo block", true, "missing_two", "missing_three")
		enrolModuleCap("unused", "unused block", false, "never_load")
		enrolNonModuleCap("builtin-only", kernelcap.SourceBuiltIn)
		enrolNonModuleCap("ze-only", kernelcap.SourceZeKernelOnly)

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionOK {
			t.Fatalf("Precondition = %v (%s), want PreconditionOK", rec.Precondition, rec.PreconditionReason)
		}
		if rec.VendorFamily != string(FamilyDebian) || rec.VendorID != "debian" {
			t.Errorf("vendor = (%q, %q), want (debian, debian)", rec.VendorFamily, rec.VendorID)
		}

		wantCalls := []string{
			f.modprobe + " -- missing_one",
			f.modprobe + " -- missing_two",
			f.modprobe + " -- missing_three",
		}
		if !slices.Equal(f.calls, wantCalls) {
			t.Errorf("runner calls = %v, want %v", f.calls, wantCalls)
		}

		wantStatus := map[string]kernelcap.ModuleStatus{
			"already_loaded":  kernelcap.ModuleStatusPresent,
			"already_builtin": kernelcap.ModuleStatusPresent,
			"missing_one":     kernelcap.ModuleStatusLoaded,
			"missing_two":     kernelcap.ModuleStatusLoaded,
			"missing_three":   kernelcap.ModuleStatusLoaded,
		}
		if len(rec.Outcomes) != len(wantStatus) {
			t.Fatalf("got %d outcomes (%+v), want %d", len(rec.Outcomes), rec.Outcomes, len(wantStatus))
		}
		for _, out := range rec.Outcomes {
			if out.Status != wantStatus[out.Module] {
				t.Errorf("outcome[%s].Status = %v, want %v", out.Module, out.Status, wantStatus[out.Module])
			}
			if out.Module == "missing_two" && !slices.Equal(out.Subsystems, []string{"alpha", "bravo"}) {
				t.Errorf("shared module subsystems = %v, want [alpha bravo]", out.Subsystems)
			}
		}
	})

	t.Run("empty needed set does zero execs", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		enrolModuleCap("unused", "unused block", false, "act_police")
		enrolNonModuleCap("builtin-only", kernelcap.SourceBuiltIn)

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionOK {
			t.Errorf("Precondition = %v, want PreconditionOK", rec.Precondition)
		}
		if len(rec.Outcomes) != 0 {
			t.Errorf("Outcomes = %+v, want empty", rec.Outcomes)
		}
		if len(f.calls) != 0 {
			t.Errorf("runner called for empty needed set: %v", f.calls)
		}
	})
}

// VALIDATES: AC-1 and AC-2. When /proc/sys/kernel/osrelease ends in "-ze", the
// loader immediately returns PreconditionZeKernel with zero modprobe calls and
// without consulting /etc/os-release, even when os-release says Debian and
// modules are absent.
// PREVENTS: Ze executing modprobe on its own built-in kernel (including on a
// Debian userland after `le setup docker kernel install`).
func TestLoaderNeverRunsOnZeKernel(t *testing.T) {
	f := newLoaderFixture(t, "7.3.0-ze")
	enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

	rec := loadWithDeps(config.NewTree(), f.deps())
	if rec.KernelIdentity != kernelrelease.IdentityZe {
		t.Errorf("KernelIdentity = %v, want IdentityZe", rec.KernelIdentity)
	}
	if rec.Precondition != kernelcap.PreconditionZeKernel {
		t.Errorf("Precondition = %v, want PreconditionZeKernel", rec.Precondition)
	}
	if rec.VendorFamily != "" || rec.VendorID != "" {
		t.Errorf("os-release should not be read on Ze kernel, got vendor (%q, %q)", rec.VendorFamily, rec.VendorID)
	}
	if len(rec.Outcomes) != 0 {
		t.Errorf("Outcomes = %+v, want empty", rec.Outcomes)
	}
	if len(f.calls) != 0 {
		t.Errorf("modprobe ran on Ze kernel: %v", f.calls)
	}
}

// VALIDATES: AC-7, AC-8, AC-9, AC-10, AC-12. Every failing precondition stops
// before executing modprobe (zero calls), records the exact LoadPrecondition
// and reason, and marks missing modules ModuleStatusNotAttempted while keeping
// already-present modules ModuleStatusPresent.
// PREVENTS: running modprobe when disabled, unprivileged, locked, in a
// container, or without an executable modprobe binary.
func TestLoaderPreconditionsRefuseWithTheirFix(t *testing.T) {
	t.Run("disabled by config tree leaf", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		f.loaded["present_mod"] = true
		enrolModuleCap("policer", "interface eth0 policer", true, "present_mod", "act_police")

		tree := config.NewTree()
		daemon := tree.GetOrCreateContainer("environment").GetOrCreateContainer("daemon")
		daemon.Set("load-kernel-modules", "false")

		rec := loadWithDeps(tree, f.deps())
		if rec.Precondition != kernelcap.PreconditionDisabledByConfig {
			t.Fatalf("Precondition = %v, want PreconditionDisabledByConfig", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when disabled by config: %v", f.calls)
		}
		assertOutcomeStatuses(t, rec.Outcomes, map[string]kernelcap.ModuleStatus{
			"present_mod": kernelcap.ModuleStatusPresent,
			"act_police":  kernelcap.ModuleStatusNotAttempted,
		})
	})

	t.Run("disabled by env overrides config tree true", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		tree := config.NewTree()
		daemon := tree.GetOrCreateContainer("environment").GetOrCreateContainer("daemon")
		daemon.Set("load-kernel-modules", "true")

		t.Setenv("ZE_DAEMON_LOAD_KERNEL_MODULES", "false")
		env.ResetCache()

		rec := loadWithDeps(tree, f.deps())
		if rec.Precondition != kernelcap.PreconditionDisabledByConfig {
			t.Fatalf("Precondition = %v, want PreconditionDisabledByConfig", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when disabled by env: %v", f.calls)
		}
	})

	t.Run("no CAP_SYS_MODULE in CapEff", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		// Daemon capabilities without CAP_SYS_MODULE (bit 16 clear).
		writeFixtureFile(t, f.selfStatus, "Name:\tze\nCapEff:\t0000000000003400\n")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoCapability {
			t.Fatalf("Precondition = %v, want PreconditionNoCapability", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called without CAP_SYS_MODULE: %v", f.calls)
		}
	})

	t.Run("unreadable self status refuses with PreconditionNoCapability", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		f.selfStatus = filepath.Join(t.TempDir(), "missing-status")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoCapability {
			t.Fatalf("Precondition = %v, want PreconditionNoCapability", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called with unreadable status: %v", f.calls)
		}
	})

	t.Run("modules_disabled is 1", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		writeFixtureFile(t, filepath.Join(f.procRoot, "sys", "kernel", "modules_disabled"), "1\n")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionModulesDisabled {
			t.Fatalf("Precondition = %v, want PreconditionModulesDisabled", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when modules_disabled=1: %v", f.calls)
		}
	})

	t.Run("missing /lib/modules/<release>", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		if err := os.RemoveAll(filepath.Join(f.modulesBase, f.release)); err != nil {
			t.Fatal(err)
		}
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoModulesDir {
			t.Fatalf("Precondition = %v, want PreconditionNoModulesDir", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called without modules dir: %v", f.calls)
		}
	})

	t.Run("missing modprobe binary", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		missing := filepath.Join(t.TempDir(), "no-such-modprobe")
		writeFixtureFile(t, filepath.Join(f.procRoot, "sys", "kernel", "modprobe"), missing+"\n")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoModprobe {
			t.Fatalf("Precondition = %v, want PreconditionNoModprobe", rec.Precondition)
		}
		if rec.ModprobePath != missing {
			t.Errorf("ModprobePath = %q, want %q", rec.ModprobePath, missing)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when path missing: %v", f.calls)
		}
	})

	t.Run("non-executable modprobe file", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		if err := os.Chmod(f.modprobe, 0o600); err != nil {
			t.Fatal(err)
		}
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoModprobe {
			t.Fatalf("Precondition = %v, want PreconditionNoModprobe", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when not executable: %v", f.calls)
		}
	})

	t.Run("directory as modprobe path", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		dirPath := t.TempDir()
		writeFixtureFile(t, filepath.Join(f.procRoot, "sys", "kernel", "modprobe"), dirPath+"\n")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionNoModprobe {
			t.Fatalf("Precondition = %v, want PreconditionNoModprobe", rec.Precondition)
		}
		if len(f.calls) != 0 {
			t.Errorf("modprobe called when path is a directory: %v", f.calls)
		}
	})
}

// VALIDATES: spec Boundary Tests for /proc/sys/kernel/modules_disabled ("0"
// loads, "1" refuses as PreconditionModulesDisabled, and "2", empty, or
// unreadable refuse as PreconditionModulesDisabledUnknown with zero execs).
// PREVENTS: an unreadable or unexpected modules_disabled value being read as 0.
func TestLoaderModulesDisabledBoundary(t *testing.T) {
	cases := []struct {
		name        string
		present     bool
		content     string
		wantPrecond kernelcap.LoadPrecondition
		wantCalls   int
	}{
		{"zero proceeds", true, "0\n", kernelcap.PreconditionOK, 1},
		{"one refuses", true, "1\n", kernelcap.PreconditionModulesDisabled, 0},
		{"two unknown", true, "2\n", kernelcap.PreconditionModulesDisabledUnknown, 0},
		{"empty unknown", true, "  \n", kernelcap.PreconditionModulesDisabledUnknown, 0},
		{"unreadable unknown", false, "", kernelcap.PreconditionModulesDisabledUnknown, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLoaderFixture(t, "6.12.48+deb13-amd64")
			enrolModuleCap("policer", "interface eth0 policer", true, "act_police")
			mdPath := filepath.Join(f.procRoot, "sys", "kernel", "modules_disabled")
			if tc.present {
				writeFixtureFile(t, mdPath, tc.content)
			} else {
				if err := os.Remove(mdPath); err != nil {
					t.Fatal(err)
				}
			}

			rec := loadWithDeps(config.NewTree(), f.deps())
			if rec.Precondition != tc.wantPrecond {
				t.Errorf("Precondition = %v, want %v", rec.Precondition, tc.wantPrecond)
			}
			if len(f.calls) != tc.wantCalls {
				t.Errorf("runner calls = %d (%v), want %d", len(f.calls), f.calls, tc.wantCalls)
			}
		})
	}
}

// VALIDATES: AC-6, AC-11, and modprobe timeout boundary. Non-zero exit records
// ModuleStatusFailed with trimmed stderr; context.DeadlineExceeded (both direct
// and via real context expiry) records ModuleStatusTimedOut; an unrecognized
// distribution still attempts loading and records FamilyUnrecognised + raw ID.
// PREVENTS: lost modprobe stderr diagnostics, hung modprobe stalling startup,
// or openSUSE/Gentoo hosts being blocked before trying modprobe.
func TestLoaderRecordsFailureStderr(t *testing.T) {
	t.Run("non-zero exit captures stderr", func(t *testing.T) {
		f := newLoaderFixture(t, "5.14.0-427.el9.x86_64")
		writeFixtureFile(t, f.osRelease, "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n")
		enrolModuleCap("mpls", "fib kernel + ldp", true, "mpls_router")
		f.runner = func(_ context.Context, _, _ string) (string, error) {
			return "modprobe: FATAL: Module mpls_router not found in directory /lib/modules/5.14.0-427.el9.x86_64\n",
				errors.New("exit status 1")
		}

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.Precondition != kernelcap.PreconditionOK {
			t.Fatalf("Precondition = %v, want PreconditionOK", rec.Precondition)
		}
		if rec.VendorFamily != string(FamilyRHEL) || rec.VendorID != "rocky" {
			t.Errorf("vendor = (%q, %q), want (rhel, rocky)", rec.VendorFamily, rec.VendorID)
		}
		if len(rec.Outcomes) != 1 {
			t.Fatalf("got %d outcomes, want 1", len(rec.Outcomes))
		}
		out := rec.Outcomes[0]
		if out.Status != kernelcap.ModuleStatusFailed {
			t.Errorf("Status = %v, want ModuleStatusFailed", out.Status)
		}
		if !strings.Contains(out.Stderr, "Module mpls_router not found") {
			t.Errorf("Stderr = %q, want FATAL message", out.Stderr)
		}
		if out.Err != "exit status 1" {
			t.Errorf("Err = %q, want exit status 1", out.Err)
		}
	})

	t.Run("timeout records ModuleStatusTimedOut with 10s message", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")
		f.runner = func(_ context.Context, _, _ string) (string, error) {
			return "", context.DeadlineExceeded
		}

		rec := loadWithDeps(config.NewTree(), f.deps())
		if len(rec.Outcomes) != 1 {
			t.Fatalf("got %d outcomes, want 1", len(rec.Outcomes))
		}
		out := rec.Outcomes[0]
		if out.Status != kernelcap.ModuleStatusTimedOut {
			t.Errorf("Status = %v, want ModuleStatusTimedOut", out.Status)
		}
		if out.Err != "timed out after 10s" {
			t.Errorf("Err = %q, want %q", out.Err, "timed out after 10s")
		}
	})

	t.Run("real context deadline cancels hung runner", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.48+deb13-amd64")
		f.timeout = 20 * time.Millisecond
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")
		f.runner = func(ctx context.Context, _, _ string) (string, error) {
			<-ctx.Done()
			return "stalled", ctx.Err()
		}

		rec := loadWithDeps(config.NewTree(), f.deps())
		if len(rec.Outcomes) != 1 {
			t.Fatalf("got %d outcomes, want 1", len(rec.Outcomes))
		}
		out := rec.Outcomes[0]
		if out.Status != kernelcap.ModuleStatusTimedOut {
			t.Errorf("Status = %v, want ModuleStatusTimedOut", out.Status)
		}
		if !strings.Contains(out.Err, "timed out after") {
			t.Errorf("Err = %q, want timed out message", out.Err)
		}
	})

	t.Run("unrecognized distribution still attempts load (AC-11)", func(t *testing.T) {
		f := newLoaderFixture(t, "6.12.0-gentoo")
		writeFixtureFile(t, f.osRelease, "ID=gentoo\n")
		enrolModuleCap("policer", "interface eth0 policer", true, "act_police")

		rec := loadWithDeps(config.NewTree(), f.deps())
		if rec.VendorFamily != string(FamilyUnrecognised) || rec.VendorID != "gentoo" {
			t.Errorf("vendor = (%q, %q), want (%q, gentoo)", rec.VendorFamily, rec.VendorID, FamilyUnrecognised)
		}
		if rec.Precondition != kernelcap.PreconditionOK {
			t.Errorf("Precondition = %v, want PreconditionOK", rec.Precondition)
		}
		if len(f.calls) != 1 {
			t.Errorf("expected modprobe attempt on unrecognized distro, got calls = %v", f.calls)
		}
	})
}

// VALIDATES: module name comparison treats "-" and "_" as equal against both
// /proc/modules and modules.builtin (e.g. nf-conntrack-ftp matches
// nf_conntrack_ftp).
// PREVENTS: spurious modprobe runs when an enrolment or vendor spells a module
// with hyphens while /proc/modules lists underscores.
func TestModuleNamesCompareDashAndUnderscore(t *testing.T) {
	f := newLoaderFixture(t, "6.12.48+deb13-amd64")
	f.loaded = kernelcap.ParseLoadedModules([]byte("nf_conntrack_ftp 24576 0 - Live 0x0\n"))
	writeFixtureFile(t, filepath.Join(f.modulesBase, f.release, "modules.builtin"),
		"kernel/net/sched/act_police.ko.zst\n")

	enrolModuleCap("conntrack", "system conntrack module ftp", true, "nf-conntrack-ftp")
	enrolModuleCap("policer", "interface eth0 policer", true, "act-police")

	rec := loadWithDeps(config.NewTree(), f.deps())
	if rec.Precondition != kernelcap.PreconditionOK {
		t.Fatalf("Precondition = %v, want PreconditionOK", rec.Precondition)
	}
	if len(f.calls) != 0 {
		t.Errorf("modprobe ran for already-present hyphenated names: %v", f.calls)
	}
	assertOutcomeStatuses(t, rec.Outcomes, map[string]kernelcap.ModuleStatus{
		"nf-conntrack-ftp": kernelcap.ModuleStatusPresent,
		"act-police":       kernelcap.ModuleStatusPresent,
	})
}

func assertOutcomeStatuses(t *testing.T, outcomes []kernelcap.ModuleOutcome, want map[string]kernelcap.ModuleStatus) {
	t.Helper()
	if len(outcomes) != len(want) {
		t.Fatalf("got %d outcomes (%+v), want %d", len(outcomes), outcomes, len(want))
	}
	for _, out := range outcomes {
		if out.Status != want[out.Module] {
			t.Errorf("outcome[%s].Status = %v, want %v", out.Module, out.Status, want[out.Module])
		}
	}
}
