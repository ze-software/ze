package systemd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestUnitFileContent(t *testing.T) {
	// VALIDATES: AC-8 generated unit file contains correct ExecStart and systemd targets.
	// PREVENTS: shipping an unusable service unit with the wrong daemon command or boot target.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "[Unit]")
	assertContains(t, unit, "Description=Ze Network OS")
	assertContains(t, unit, "After=network-online.target")
	assertContains(t, unit, "Wants=network-online.target")
	assertContains(t, unit, `ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/local/bin/ze start'`)
	assertContains(t, unit, "WorkingDirectory=/etc/ze")
	assertContains(t, unit, "Environment=ZE_CONFIG_DIR=/etc/ze")
	assertContains(t, unit, "WantedBy=multi-user.target")
}

func TestUnitFileCustomConfig(t *testing.T) {
	// VALIDATES: AC-6 --config override appears in WorkingDirectory and ZE_CONFIG_DIR.
	// PREVENTS: silently ignoring the operator-selected config directory.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/opt/ze/bin/ze", ConfigDir: "/custom/path"})

	assertContains(t, unit, "WorkingDirectory=/custom/path")
	assertContains(t, unit, "Environment=ZE_CONFIG_DIR=/custom/path")
}

func TestUnitFileCapabilities(t *testing.T) {
	// VALIDATES: AC-10 generated unit file runs as ze with required network capabilities.
	// PREVENTS: accidentally running the service as root or without BGP/network privileges.
	// PREVENTS: a unit without CAP_BPF, under which the kernel refuses the eBPF loads of the IPsec ESP form fast path, the IPsec override guard and traffic-usage.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "User=ze")
	assertContains(t, unit, "Group=ze")
	assertContains(t, unit, "AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF\n")
	assertContains(t, unit, "CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF\n")
}

func TestUnitFileHardening(t *testing.T) {
	// VALIDATES: AC-10/AC-13 generated unit file includes hardening and runtime directory setup.
	// PREVENTS: regressions that remove the service sandbox or /run/ze ownership setup.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "NoNewPrivileges=true")
	assertContains(t, unit, "ProtectSystem=true")
	assertContains(t, unit, "ProtectHome=true")
	assertContains(t, unit, "RuntimeDirectory=ze")
	assertContains(t, unit, "Restart=on-failure")
	assertContains(t, unit, "RestartSec=5")
}

// TestUnitFileMemoryLock verifies the unit lifts RLIMIT_MEMLOCK.
//
// VALIDATES: the generated unit lets the memlock plugin lock the whole ze
// executable, which the systemd default of 8 MiB is far too small for.
// PREVENTS: a daemon whose pages the kernel can evict under memory pressure,
// reported only as a doctor warning nobody reads.
func TestUnitFileMemoryLock(t *testing.T) {
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "LimitMEMLOCK=infinity")
}

func TestUnitFileRuntimeDir(t *testing.T) {
	// VALIDATES: AC-13 generated unit file puts sockets and runtime files under /run/ze.
	// PREVENTS: daemon sockets falling back to /tmp/ze.socket under the ze user.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "Environment=XDG_RUNTIME_DIR=/run/ze")
	assertContains(t, unit, "RuntimeDirectory=ze")
}

func TestUnitFileNoPIDFile(t *testing.T) {
	// VALIDATES: AC-14 generated unit file uses Type=simple and has no PIDFile directive.
	// PREVENTS: adding a PIDFile line that systemd ignores for Type=simple.
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	assertContains(t, unit, "Type=simple")
	if strings.Contains(unit, "PIDFile=") {
		t.Fatalf("unit file must not contain PIDFile directive:\n%s", unit)
	}
}

func assertContains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("expected %q in:\n%s", want, got)
	}
}

// TestUnitFileStartsZeWithSIGHUPIgnored runs the generated ExecStart command
// line, with a probe standing in for ze, and sends the probe SIGHUP.
//
// VALIDATES: the process ExecStart execs inherits SIGHUP as ignored, which Go
// keeps until signal.Notify registers it.
// PREVENTS: a `systemctl reload` during Go package initialization killing ze.
// DISCRIMINATES: drop the `trap "" HUP` from buildUnitFile and the probe dies
// on its own SIGHUP before it prints.
func TestUnitFileStartsZeWithSIGHUPIgnored(t *testing.T) {
	probe := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(probe, []byte("#!/bin/sh\nkill -HUP $$\necho alive \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	unit := BuildUnitFile(UnitSpec{BinaryPath: probe, ConfigDir: "/etc/ze"})
	var execStart string
	for line := range strings.SplitSeq(unit, "\n") {
		if value, ok := strings.CutPrefix(line, "ExecStart="); ok {
			execStart = value
		}
	}
	if execStart == "" {
		t.Fatalf("unit has no ExecStart:\n%s", unit)
	}
	// The line uses only the quoting systemd and sh share, so sh reads it as
	// systemd does.
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", execStart).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "alive start" {
		t.Fatalf("ExecStart %q: err=%v output=%q, want the probe to survive SIGHUP", execStart, err, out)
	}
}

// TestExecStartExecutableReadsTheInstalledWrapper feeds the doctor's unit
// reader the ExecStart line buildUnitFile writes.
//
// VALIDATES: the doctor judges the ze binary the shell execs.
// PREVENTS: the doctor checking /bin/sh and passing a unit whose ze is gone.
func TestExecStartExecutableReadsTheInstalledWrapper(t *testing.T) {
	unit := parseServiceUnit([]byte(BuildUnitFile(UnitSpec{BinaryPath: "/opt/ze/bin/ze", ConfigDir: "/etc/ze"})))
	if unit.execStart != "/opt/ze/bin/ze" {
		t.Fatalf("execStart = %q, want /opt/ze/bin/ze", unit.execStart)
	}
	if got := execStartExecutable("/usr/bin/ze start"); got != "/usr/bin/ze" {
		t.Fatalf("plain ExecStart = %q, want /usr/bin/ze", got)
	}
}

// TestBuildUnitFileStopTimeoutDerivedFromCeiling reads the stop settings back
// out of the generated unit's [Service] section and compares them with the
// drain constants, not with a copied number.
//
// VALIDATES: spec-daemon-drain-before-stop AC-15: TimeoutStopSec is the drain
// ceiling plus the teardown margin, and KillMode is mixed, so systemd signals
// ze alone at stop and kills nothing while ze drains and tears down.
// PREVENTS: a unit whose stop timeout drifts from the ceiling the daemon
// enforces, and a control-group kill that SIGTERMs every external plugin at the
// start of the drain.
func TestBuildUnitFileStopTimeoutDerivedFromCeiling(t *testing.T) {
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})

	settings := map[string]string{}
	inService := false
	for line := range strings.SplitSeq(unit, "\n") {
		if strings.HasPrefix(line, "[") {
			inService = line == "[Service]"
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if inService && ok {
			settings[key] = value
		}
	}

	want := strconv.Itoa(rpc.DrainCeilingSeconds + rpc.DrainTeardownMarginSeconds)
	if got := settings["TimeoutStopSec"]; got != want {
		t.Errorf("[Service] TimeoutStopSec = %q, want %q (drain ceiling %d s + teardown margin %d s)",
			got, want, rpc.DrainCeilingSeconds, rpc.DrainTeardownMarginSeconds)
	}
	if got := settings["KillMode"]; got != "mixed" {
		t.Errorf("[Service] KillMode = %q, want mixed", got)
	}
}

// TestUnitFileReloadRunsOnlyTheShell reads the ExecReload line buildUnitFile
// writes, checks it names no program beyond the shell ExecStart already runs,
// then runs it with MAINPID set to a stand-in process.
//
// VALIDATES: `systemctl reload ze` sends SIGHUP to the main PID through the
// shell's builtin kill, so the unit runs on a host without procps.
// PREVENTS: ExecReload=/bin/kill, which systemd 257 refuses on a Debian slim
// host ("Command /bin/kill is not executable") so reload never runs.
// DISCRIMINATES: put `/bin/kill -HUP $MAINPID` back and the executable check
// fails; drop the `-HUP` and the stand-in dies of SIGTERM instead.
func TestUnitFileReloadRunsOnlyTheShell(t *testing.T) {
	unit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})
	if got := parseServiceUnit([]byte(unit)).execReload; len(got) != 1 || got[0] != execStartShell {
		t.Fatalf("ExecReload executables = %q, want only %s, the shell ExecStart runs:\n%s", got, execStartShell, unit)
	}

	var execReload string
	for line := range strings.SplitSeq(unit, "\n") {
		if value, ok := strings.CutPrefix(line, "ExecReload="); ok {
			execReload = value
		}
	}
	standIn := exec.CommandContext(t.Context(), "/bin/sleep", "30")
	if err := standIn.Start(); err != nil {
		t.Fatal(err)
	}
	// systemd passes MAINPID in the environment of every ExecReload command,
	// and the line uses only the quoting systemd and sh share.
	reload := exec.CommandContext(t.Context(), "/bin/sh", "-c", execReload)
	reload.Env = append(os.Environ(), "MAINPID="+strconv.Itoa(standIn.Process.Pid))
	if out, err := reload.CombinedOutput(); err != nil {
		t.Fatalf("ExecReload %q: err=%v output=%q", execReload, err, out)
	}
	err := standIn.Wait()
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		t.Fatalf("stand-in ended with %v, want death by SIGHUP", err)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGHUP {
		t.Fatalf("stand-in ended with %v, want death by SIGHUP", err)
	}
}

// TestUnitRunsLauncher verifies that ze install systemd writes ExecStart for
// the prefix launcher (<prefix>/bin/ze) even when running from a version
// directory (<prefix>/lib/ze/<release>/ze), and emits ReadWritePaths for the
// Ze home on standalone /usr/local installs while omitting it on /usr package
// installs.
//
// VALIDATES: spec-release-build AC-44 and AC-14 (exported UnitSpec/BuildUnitFile).
// PREVENTS: ExecStart pinning one release directory instead of the launcher, or
// ProtectSystem=true blocking the ze user from installing updates in /usr/local/lib/ze.
func TestUnitRunsLauncher(t *testing.T) {
	fake := newFakeServiceOps()
	fake.executablePath = "/usr/local/lib/ze/26.48.61/ze"
	fake.files["/usr/local/lib"] = ""
	fake.files["/usr/local/lib/ze"] = ""
	fake.files["/usr/local/lib/ze/26.48.61"] = ""
	fake.files["/usr/local/lib/ze/26.48.61/ze"] = "binary"
	fake.statModes["/usr/local/lib"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.48.61"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.48.61/ze"] = 0o755

	rt, stdout, stderr := newTestRuntime(fake)
	if code := rt.cmdInstall([]string{"--dry-run"}); code != 0 {
		t.Fatalf("dry-run exit = %d, stderr=%s", code, stderr.String())
	}

	unit := stdout.String()
	assertContains(t, unit, `ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/local/bin/ze start'`)
	if strings.Contains(unit, "/usr/local/lib/ze/26.48.61/ze") {
		t.Fatalf("unit must run the launcher, not a pinned release binary:\n%s", unit)
	}
	assertContains(t, unit, "ProtectSystem=true\n")
	assertContains(t, unit, "ReadWritePaths=/usr/local/lib/ze\n")

	pkgUnit := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})
	assertContains(t, pkgUnit, `ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/bin/ze start'`)
	assertContains(t, pkgUnit, "ProtectSystem=true\n")
	if strings.Contains(pkgUnit, "ReadWritePaths=") {
		t.Fatalf("package unit must not emit ReadWritePaths:\n%s", pkgUnit)
	}
}

// TestUnitFileLoadsKernelModulesAsRootBeforeStart verifies AC-15 and Q-5 (a):
// the root kernel-module pre-step is emitted only when LoadKernelModulesPreStep
// is explicitly set and WritableZeHome is empty (root-owned /usr package
// installs), while default zero-value UnitSpec and standalone /usr/local
// installs omit it and the daemon's own privileges remain unchanged.
//
// VALIDATES: spec-ze-loads-kernel-modules-on-vendor-kernels AC-15 and Q-5 (a).
// PREVENTS: executing a ze-writable /usr/local launcher as root, failing open
// on a zero-value UnitSpec, or granting CAP_SYS_MODULE to the long-lived daemon.
func TestUnitFileLoadsKernelModulesAsRootBeforeStart(t *testing.T) {
	const pkgBinary = "/usr/bin/ze"
	const wantPreStep = "+/usr/bin/ze kernel module load"
	if got := KernelModuleLoadCommand(pkgBinary); got != wantPreStep {
		t.Fatalf("KernelModuleLoadCommand(%q) = %q, want %q", pkgBinary, got, wantPreStep)
	}

	pkgUnit := BuildUnitFile(UnitSpec{
		BinaryPath:               pkgBinary,
		ConfigDir:                "/etc/ze",
		LoadKernelModulesPreStep: true,
	})
	wantStartPre := "ExecStartPre=" + wantPreStep + "\n"
	wantStart := "ExecStart=/bin/sh -c 'trap \"\" HUP; exec " + pkgBinary + " start'\n"
	wantReloadPre := "ExecReload=" + wantPreStep + "\n"
	wantReloadHUP := "ExecReload=" + execReloadSIGHUP + "\n"

	startPreIdx := strings.Index(pkgUnit, wantStartPre)
	startIdx := strings.Index(pkgUnit, wantStart)
	if startPreIdx < 0 || startIdx < 0 || startPreIdx >= startIdx {
		t.Fatalf("packaged unit must emit %q before %q:\n%s", wantStartPre, wantStart, pkgUnit)
	}
	reloadPreIdx := strings.Index(pkgUnit, wantReloadPre)
	reloadHUPIdx := strings.Index(pkgUnit, wantReloadHUP)
	if reloadPreIdx < 0 || reloadHUPIdx < 0 || reloadPreIdx >= reloadHUPIdx {
		t.Fatalf("packaged unit must emit %q before %q:\n%s", wantReloadPre, wantReloadHUP, pkgUnit)
	}

	assertContains(t, pkgUnit, "User=ze\n")
	assertContains(t, pkgUnit, "Group=ze\n")
	assertContains(t, pkgUnit, "AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF\n")
	assertContains(t, pkgUnit, "CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF\n")
	assertContains(t, pkgUnit, "NoNewPrivileges=true\n")
	assertContains(t, pkgUnit, "ProtectSystem=true\n")
	assertContains(t, pkgUnit, "ProtectHome=true\n")
	if strings.Contains(pkgUnit, "CAP_SYS_MODULE") {
		t.Fatalf("packaged unit must not grant CAP_SYS_MODULE:\n%s", pkgUnit)
	}
	if strings.Contains(pkgUnit, "ReadWritePaths=") {
		t.Fatalf("packaged unit must not emit ReadWritePaths:\n%s", pkgUnit)
	}

	// Default zero-value UnitSpec fails closed (no root pre-step).
	for _, spec := range []UnitSpec{
		{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"},
		{BinaryPath: pkgBinary, ConfigDir: "/etc/ze"},
	} {
		unit := BuildUnitFile(spec)
		if strings.Contains(unit, "ExecStartPre=") || strings.Contains(unit, "kernel module load") {
			t.Fatalf("default UnitSpec(%q) must omit root pre-step:\n%s", spec.BinaryPath, unit)
		}
	}

	// Defense in depth: WritableZeHome != "" suppresses the pre-step even when
	// LoadKernelModulesPreStep is set.
	standaloneUnit := BuildUnitFile(UnitSpec{
		BinaryPath:               "/usr/local/bin/ze",
		ConfigDir:                "/etc/ze",
		WritableZeHome:           "/usr/local/lib/ze",
		LoadKernelModulesPreStep: true,
	})
	if strings.Contains(standaloneUnit, "ExecStartPre=") || strings.Contains(standaloneUnit, "kernel module load") {
		t.Fatalf("standalone unit with WritableZeHome must omit root pre-step:\n%s", standaloneUnit)
	}
	assertContains(t, standaloneUnit, "ReadWritePaths=/usr/local/lib/ze\n")
}

// TestValidateNativePolicyKernelModulePreStep verifies that
// validateNativePolicy admits Ze's exact kernel-module loading pre-step only
// for verified root-owned /usr package installs with no ReadWritePaths override,
// while continuing to refuse /usr/local root pre-steps and arbitrary
// ExecStartPre or privileged ExecReload directives.
//
// VALIDATES: spec-ze-loads-kernel-modules-on-vendor-kernels AC-15 and Q-5 (a).
// PREVENTS: admitting root execution of a ze-writable /usr/local binary or
// relaxing the native unit policy to allow arbitrary ExecStartPre commands.
func TestValidateNativePolicyKernelModulePreStep(t *testing.T) {
	pkgUnit := BuildUnitFile(UnitSpec{
		BinaryPath:               "/usr/bin/ze",
		ConfigDir:                "/etc/ze",
		LoadKernelModulesPreStep: true,
	})

	t.Run("accepts verified root-owned /usr package unit with Ze pre-step", func(t *testing.T) {
		if err := validateNativePolicy([]byte(pkgUnit), "/usr/bin/ze", "/etc/ze", true); err != nil {
			t.Fatalf("packaged unit refused: %v", err)
		}
	})

	t.Run("refuses /usr package unit when root ownership is not verified", func(t *testing.T) {
		err := validateNativePolicy([]byte(pkgUnit), "/usr/bin/ze", "/etc/ze", false)
		if err == nil {
			t.Fatal("unverified /usr pre-step accepted")
		}
		if !strings.Contains(err.Error(), "ExecStartPre") {
			t.Fatalf("error %q does not name ExecStartPre", err.Error())
		}
	})

	t.Run("refuses /usr/local standalone unit with root pre-step", func(t *testing.T) {
		standaloneWithPreStep := BuildUnitFile(UnitSpec{
			BinaryPath:               "/usr/local/bin/ze",
			ConfigDir:                "/etc/ze",
			LoadKernelModulesPreStep: true,
		})
		for _, allow := range []bool{false, true} {
			if err := validateNativePolicy([]byte(standaloneWithPreStep), "/usr/local/bin/ze", "/etc/ze", allow); err == nil {
				t.Fatalf("/usr/local root pre-step accepted with allowRootPreStep=%v", allow)
			}
		}
	})

	t.Run("refuses /usr unit with ReadWritePaths alongside root pre-step", func(t *testing.T) {
		withRW := pkgUnit + "\n[Service]\nReadWritePaths=/usr/lib/ze\n"
		if err := validateNativePolicy([]byte(withRW), "/usr/bin/ze", "/etc/ze", true); err == nil {
			t.Fatal("unit with ReadWritePaths and root pre-step accepted")
		}
	})

	t.Run("refuses arbitrary ExecStartPre", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			binary string
			allow  bool
			unit   string
		}{
			{
				name:   "standalone arbitrary ExecStartPre",
				binary: "/usr/local/bin/ze",
				allow:  false,
				unit:   BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"}) + "\n[Service]\nExecStartPre=/bin/true\n",
			},
			{
				name:   "package arbitrary ExecStartPre",
				binary: "/usr/bin/ze",
				allow:  true,
				unit:   BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"}) + "\n[Service]\nExecStartPre=/bin/true\n",
			},
			{
				name:   "package extra ExecStartPre after Ze pre-step",
				binary: "/usr/bin/ze",
				allow:  true,
				unit:   pkgUnit + "\n[Service]\nExecStartPre=/bin/true\n",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := validateNativePolicy([]byte(tc.unit), tc.binary, "/etc/ze", tc.allow)
				if err == nil {
					t.Fatalf("%s accepted", tc.name)
				}
				if !strings.Contains(err.Error(), "ExecStartPre") {
					t.Fatalf("error %q does not name ExecStartPre", err.Error())
				}
			})
		}
	})

	t.Run("refuses arbitrary or misordered privileged ExecReload", func(t *testing.T) {
		base := BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"})
		for _, override := range []string{
			"ExecReload=\nExecReload=+/bin/true\n",
			"ExecReload=\nExecReload=!/bin/true\n",
			"ExecReload=\nExecReload=-+/bin/true\n",
			"ExecReload=\nExecReload=" + execReloadSIGHUP + "\nExecReload=" + KernelModuleLoadCommand("/usr/bin/ze") + "\n",
		} {
			err := validateNativePolicy([]byte(base+"\n[Service]\n"+override), "/usr/bin/ze", "/etc/ze", true)
			if err == nil {
				t.Fatalf("privileged ExecReload override accepted:\n%s", override)
			}
			if !strings.Contains(err.Error(), "ExecReload") {
				t.Fatalf("error %q does not name ExecReload", err.Error())
			}
		}

		localBase := BuildUnitFile(UnitSpec{BinaryPath: "/usr/local/bin/ze", ConfigDir: "/etc/ze"})
		localReloadOverride := "ExecReload=\nExecReload=" + KernelModuleLoadCommand("/usr/local/bin/ze") + "\nExecReload=" + execReloadSIGHUP + "\n"
		if err := validateNativePolicy([]byte(localBase+"\n[Service]\n"+localReloadOverride), "/usr/local/bin/ze", "/etc/ze", true); err == nil {
			t.Fatal("/usr/local privileged ExecReload pre-step accepted")
		}
	})

	t.Run("accepts standalone /usr/local unit with WritableZeHome and no pre-step", func(t *testing.T) {
		standalone := BuildUnitFile(UnitSpec{
			BinaryPath:     "/usr/local/bin/ze",
			ConfigDir:      "/etc/ze",
			WritableZeHome: "/usr/local/lib/ze",
		})
		if err := validateNativePolicy([]byte(standalone), "/usr/local/bin/ze", "/etc/ze", false); err != nil {
			t.Fatalf("standalone unit refused: %v", err)
		}
	})

	t.Run("accepts custom config directory and refuses mismatch", func(t *testing.T) {
		customUnit := BuildUnitFile(UnitSpec{
			BinaryPath: "/opt/ze/bin/ze",
			ConfigDir:  "/opt/ze/etc",
		})
		if err := validateNativePolicy([]byte(customUnit), "/opt/ze/bin/ze", "/opt/ze/etc", false); err != nil {
			t.Fatalf("custom config dir unit refused: %v", err)
		}
		if err := validateNativePolicy([]byte(customUnit), "/opt/ze/bin/ze", "/etc/ze", false); err == nil {
			t.Fatal("mismatched config dir unit accepted")
		}
	})
}

// TestPackageUnitPreservesKernelModulePreStep verifies AC-37: a dedicated
// UnitSpec field for /usr/lib/ze/<release>/vpp preserves emitKernelModulePreStep
// and admitsKernelModulePreStep on /usr package installs while continuing to
// refuse WritableZeHome or arbitrary ReadWritePaths alongside the root pre-step.
//
// VALIDATES: spec-vpp-embedded-runtime AC-37.
// PREVENTS: reusing WritableZeHome on package installs and accidentally dropping
// the root kernel-module pre-step, or admitting arbitrary writable paths.
func TestPackageUnitPreservesKernelModulePreStep(t *testing.T) {
	const pkgBinary = "/usr/bin/ze"
	const vppDir = "/usr/lib/ze/26.50.31/vpp"

	unit := BuildUnitFile(UnitSpec{
		BinaryPath:               pkgBinary,
		ConfigDir:                "/etc/ze",
		PackageVPPRuntimeDir:     vppDir,
		LoadKernelModulesPreStep: true,
	})
	assertContains(t, unit, "ExecStartPre=+"+pkgBinary+" kernel module load\n")
	assertContains(t, unit, "ExecReload=+"+pkgBinary+" kernel module load\n")
	assertContains(t, unit, "ReadWritePaths="+vppDir+"\n")
	if err := validateNativePolicy([]byte(unit), pkgBinary, "/etc/ze", true); err != nil {
		t.Fatalf("package unit with PackageVPPRuntimeDir refused: %v", err)
	}

	// Unverified root ownership still refuses the pre-step even with valid path.
	if err := validateNativePolicy([]byte(unit), pkgBinary, "/etc/ze", false); err == nil {
		t.Fatal("unverified /usr package pre-step with PackageVPPRuntimeDir admitted")
	}

	// Invalid ReadWritePaths beside the root pre-step MUST be refused.
	badPaths := []string{
		"/usr/lib/ze",
		"/usr/lib/ze/26.50.31",
		"/usr/lib/ze/26.50.31/vpp/extra",
		"/usr/lib/ze/dev/vpp",
		"/usr/lib/ze/../local/lib/ze/26.50.31/vpp",
		"/usr/local/lib/ze/26.50.31/vpp",
		"/usr/lib/ze/26.50.31/vpp /usr/lib/ze/26.50.32/vpp",
	}
	basePkgUnit := BuildUnitFile(UnitSpec{
		BinaryPath:               pkgBinary,
		ConfigDir:                "/etc/ze",
		LoadKernelModulesPreStep: true,
	})
	for _, bad := range badPaths {
		candidate := basePkgUnit + "\n[Service]\nReadWritePaths=" + bad + "\n"
		if err := validateNativePolicy([]byte(candidate), pkgBinary, "/etc/ze", true); err == nil {
			t.Errorf("admitted unsafe ReadWritePaths=%q alongside root pre-step", bad)
		}
	}
}
