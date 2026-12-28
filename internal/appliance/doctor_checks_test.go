package appliance

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

func TestApplianceDoctorChecksRegistered(t *testing.T) {
	names := diagnostic.DoctorCheckNames()
	expected := []string{
		"appliance-kernel",
		"appliance-initrd",
		"appliance-grub",
		"appliance-xorriso",
		"appliance-e2fsprogs",
		"appliance-runtime-kernel",
		"appliance-go-toolchain",
		"appliance-signing-key",
	}
	nameSet := make(map[string]bool, len(names))
	for _, n := range names {
		nameSet[n] = true
	}
	for _, want := range expected {
		if !nameSet[want] {
			t.Errorf("doctor check %q not registered", want)
		}
	}
}

func TestDoctorKernelPresent(t *testing.T) {
	cacheDir := t.TempDir()
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	cached := kernelCachePath(defaultKernelVersion, mustKernelCacheVariant(t, archAMD64, defaultKernelProfile))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}

	diags := checkKernelArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 0 {
		t.Errorf("expected no diagnostics when kernel present, got %d", len(diags))
	}
}

func TestDoctorKernelRejectsStaleFallback(t *testing.T) {
	cacheDir := t.TempDir()
	root := t.TempDir()
	t.Chdir(root)
	writeInstallerKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	kernelPath := filepath.Join(root, "build", "kernel", "Image")
	if err := os.MkdirAll(filepath.Dir(kernelPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kernelPath, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeIsoTestFile(t, filepath.Join(root, "build", "kernel", ".variant"), archAMD64+"-custom-"+defaultKernelVersion+"-docker")

	diags := checkKernelArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-kernel" {
		t.Errorf("code = %q, want doctor-appliance-kernel", diags[0].Code)
	}
}

func TestDoctorKernelRejectsVariantWithoutImage(t *testing.T) {
	cacheDir := t.TempDir()
	root := t.TempDir()
	t.Chdir(root)
	writeInstallerKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	buildDir := filepath.Join(root, "build", "kernel")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIsoTestFile(t, filepath.Join(buildDir, ".variant"), archAMD64+"-"+defaultKernelProfile+"-"+defaultKernelVersion+"-docker")

	diags := checkKernelArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-kernel" {
		t.Errorf("code = %q, want doctor-appliance-kernel", diags[0].Code)
	}
}

func TestDoctorKernelMissing(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)

	diags := checkKernelArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-kernel" {
		t.Errorf("code = %q, want doctor-appliance-kernel", diags[0].Code)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %q, want warning", diags[0].Severity)
	}
	wantFix := "./bin/ze-host appliance kernel --target installer --arch " + runtime.GOARCH
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want the command that builds this host's installer kernel: %q", diags[0].Fix, wantFix)
	}
}

// TestDoctorKernelUnreadableProfiles verifies that a host whose kernel profile
// registry cannot be read is told so, with the read error, rather than told
// the kernel is missing.
// VALIDATES: the appliance-kernel check reports an unreadable profile registry
// as its own cause, with a fix that does not send the operator to a build.
// PREVENTS: a dropped registry read error turning into "installer kernel not
// found" and a kernel build that fails on the same missing registry.
func TestDoctorKernelUnreadableProfiles(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	diags := checkKernelArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-kernel" {
		t.Errorf("code = %q, want doctor-appliance-kernel", diags[0].Code)
	}
	if diags[0].Message == "installer kernel not found" {
		t.Fatalf("message = %q, an unreadable profile registry was reported as a missing kernel", diags[0].Message)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %q, want warning", diags[0].Severity)
	}
	if !strings.Contains(diags[0].Message, "scan kernel profile registry "+kernelInstallerConfigDir) {
		t.Errorf("message = %q, want the registry read error naming %s", diags[0].Message, kernelInstallerConfigDir)
	}
	wantFix := "cd to the root of the Ze source checkout, then run " + kernelbuilder.HostDriver + " doctor again"
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want %q, not a kernel build that reads the same registry", diags[0].Fix, wantFix)
	}
}

// TestDoctorInitrdMissing verifies a host with no cached or built installer
// initrd gets a warning whose fix is the command that builds it.
// VALIDATES: the appliance-initrd check reports the missing initrd with a Fix.
// PREVENTS: a doctor report that names the problem but carries no command.
func TestDoctorInitrdMissing(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	diags := checkInitrdArtifact(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-initrd" {
		t.Errorf("code = %q, want doctor-appliance-initrd", diags[0].Code)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %q, want warning", diags[0].Severity)
	}
	if diags[0].Fix != "./bin/ze-host appliance initrd" {
		t.Errorf("fix = %q, want ./bin/ze-host appliance initrd", diags[0].Fix)
	}
}

func TestDoctorGrubPresent(t *testing.T) {
	old := doctorLookPathFn
	oldModules := isoModuleCheckFn
	doctorLookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	isoModuleCheckFn = func(string, string) (string, error) { return "/test/modules", nil }
	t.Cleanup(func() { doctorLookPathFn = old })
	t.Cleanup(func() { isoModuleCheckFn = oldModules })

	diags := checkGrubBinary(diagnostic.DoctorCheckContext{})
	if len(diags) != 0 {
		t.Errorf("expected no diagnostics when grub present, got %d", len(diags))
	}
}

// TestDoctorGrubMissing requires an actionable repair for a host whose GRUB
// installation cannot be selected by a known package manager.
func TestDoctorGrubMissing(t *testing.T) {
	old := doctorLookPathFn
	oldRelease := isoOSReleaseReadFn
	doctorLookPathFn = func(name string) (string, error) { return "", errors.New("not found") }
	isoOSReleaseReadFn = func(string) ([]byte, error) { return []byte("ID=unrecognized\n"), nil }
	t.Cleanup(func() { doctorLookPathFn = old })
	t.Cleanup(func() { isoOSReleaseReadFn = oldRelease })

	diags := checkGrubBinary(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-grub" {
		t.Errorf("code = %q, want doctor-appliance-grub", diags[0].Code)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %v, want warning", diags[0].Severity)
	}
	wantFix := `PATH="${GRUB_BIN_DIR:?set GRUB_BIN_DIR to the absolute bin directory of a complete GRUB installation}:$PATH" ./bin/ze-host doctor`
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want the complete GRUB installation exposed to doctor: %q", diags[0].Fix, wantFix)
	}
	for _, requirement := range []string{"grub-mkstandalone", "grub2-mkstandalone", "readable", "EFI modules", "supported Linux build host"} {
		if !strings.Contains(diags[0].Help, requirement) {
			t.Errorf("help = %q, missing prerequisite %q", diags[0].Help, requirement)
		}
	}
}

func TestDoctorXorrisoMissing(t *testing.T) {
	old := doctorLookPathFn
	doctorLookPathFn = func(name string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { doctorLookPathFn = old })

	diags := checkXorrisoBinary(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-xorriso" {
		t.Errorf("code = %q, want doctor-appliance-xorriso", diags[0].Code)
	}
	wantFix := "install xorriso (e.g. apt install xorriso or brew install xorriso), then run " + kernelbuilder.HostDriver + " doctor again"
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want %q", diags[0].Fix, wantFix)
	}
}

func TestDoctorE2fsprogsMissing(t *testing.T) {
	useE2FSDir(t, "")
	diags := checkE2fsprogs(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diags))
	}
	if diags[0].Code != "doctor-appliance-e2fsprogs" {
		t.Errorf("code = %q, want doctor-appliance-e2fsprogs", diags[0].Code)
	}
}

// setTestRuntimeBuilder makes doctorRuntimeBuilderFn answer err for every arch,
// so the runtime kernel check runs with no Docker and no QEMU.
func setTestRuntimeBuilder(t *testing.T, err error) {
	t.Helper()
	old := doctorRuntimeBuilderFn
	doctorRuntimeBuilderFn = func(string) (string, error) {
		if err != nil {
			return "", err
		}
		return "docker", nil
	}
	t.Cleanup(func() { doctorRuntimeBuilderFn = old })
}

// TestDoctorRuntimeKernelCached verifies a host holding the runtime kernel for
// its arch in the cache passes, even with no builder installed: the image build
// serves the cache entry and starts nothing.
//
// VALIDATES: the doctor check for the runtime kernel `ze appliance build` needs.
// PREVENTS: a warning on a host that can build images.
func TestDoctorRuntimeKernelCached(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestRuntimeBuilder(t, errors.New("no builder available"))
	cached, err := kernelCachePathFor(".", defaultKernelVersion, runtime.GOARCH, runtimeKernelProfile, "", kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}
	writeRuntimeKernelTree(t, cached, runtime.GOARCH)

	if diags := checkRuntimeKernel(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Errorf("a cached runtime kernel was reported: %+v", diags)
	}
}

// TestDoctorRuntimeKernelBuildable verifies a host with no cache entry but a
// usable builder passes: the first image build builds the kernel.
//
// VALIDATES: the doctor check accepts a usable builder in place of the cache.
func TestDoctorRuntimeKernelBuildable(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestRuntimeBuilder(t, nil)

	if diags := checkRuntimeKernel(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Errorf("a host with a usable builder was reported: %+v", diags)
	}
}

// TestDoctorRuntimeKernelMissing verifies a host with neither the cache entry
// nor a builder gets a warning that names the missing cache entry, why the
// image build needs it, and the commands that fix it.
//
// VALIDATES: the doctor check reports the condition before `ze appliance build` fails on it.
func TestDoctorRuntimeKernelMissing(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestRuntimeBuilder(t, errors.New("no builder available"))
	cached, err := kernelCachePathFor(".", defaultKernelVersion, runtime.GOARCH, runtimeKernelProfile, "", kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}

	diags := checkRuntimeKernel(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != "doctor-appliance-runtime-kernel" {
		t.Errorf("code = %q, want doctor-appliance-runtime-kernel", diags[0].Code)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %v, want warning", diags[0].Severity)
	}
	for _, want := range []string{
		cached,
		"./bin/ze-host appliance build",
		"install Docker, or QEMU and Go",
		"no builder available",
		"./bin/ze-host appliance kernel --target runtime --arch " + runtime.GOARCH,
	} {
		if !strings.Contains(diags[0].Message, want) {
			t.Errorf("message does not name %q:\n%s", want, diags[0].Message)
		}
	}
	wantFix := "./bin/ze-host appliance kernel --target runtime --arch " + runtime.GOARCH
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want %q", diags[0].Fix, wantFix)
	}
}

// TestDoctorRuntimeKernelOutsideSourceTree verifies a host that cannot read the
// runtime kernel config gets a warning naming the config directory, rather
// than a pass it cannot support.
//
// VALIDATES: a check that cannot answer says so.
func TestDoctorRuntimeKernelOutsideSourceTree(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestRuntimeBuilder(t, nil)

	diags := checkRuntimeKernel(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if !strings.Contains(diags[0].Message, runtimeKernelConfigDir) {
		t.Errorf("message does not name %s:\n%s", runtimeKernelConfigDir, diags[0].Message)
	}
	wantFix := "cd to the root of the Ze source checkout, then run " + kernelbuilder.HostDriver + " doctor again"
	if diags[0].Fix != wantFix {
		t.Errorf("fix = %q, want %q", diags[0].Fix, wantFix)
	}
}

// TestDoctorRuntimeKernelNamesTheBuilderCause verifies the warning carries the
// reason the builder query gave, so a host with QEMU whose accelerator cannot
// run is told that, and not that QEMU is missing.
//
// VALIDATES: round-1 ISSUE 1, the doctor reports an unusable accelerator.
// PREVENTS: "QEMU with Go is not installed" on a host that has both.
func TestDoctorRuntimeKernelNamesTheBuilderCause(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cause := "qemu-system-x86_64 lists kvm, but this host cannot use it: /dev/kvm cannot be opened"
	setTestRuntimeBuilder(t, errors.New(cause))

	diags := checkRuntimeKernel(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if !strings.Contains(diags[0].Message, cause) {
		t.Errorf("message does not carry the builder cause %q:\n%s", cause, diags[0].Message)
	}
	if strings.Contains(diags[0].Message, "QEMU with Go is not installed") {
		t.Errorf("message says QEMU is missing on a host whose accelerator is the cause:\n%s", diags[0].Message)
	}
}

// TestDoctorGoToolchainReportsAnOldGo verifies ze doctor reports a go older
// than go.mod requires, the refusal ze appliance build would otherwise meet
// only after the runtime kernel, and passes with a new enough go.
//
// VALIDATES: round-2 ISSUE 2.
func TestDoctorGoToolchainReportsAnOldGo(t *testing.T) {
	t.Chdir(t.TempDir())
	if diags := checkGoToolchain(diagnostic.DoctorCheckContext{}); len(diags) != 1 || !strings.Contains(diags[0].Message, "\nrun ze doctor from the top of the Ze source tree") {
		t.Fatalf("outside the source tree: got %+v, want the fix to run from the tree", diags)
	} else if wantFix := "cd to the root of the Ze source checkout, then run " + kernelbuilder.HostDriver + " doctor again"; diags[0].Fix != wantFix {
		t.Fatalf("outside the source tree: fix = %q, want %q", diags[0].Fix, wantFix)
	}
	if err := os.WriteFile("go.mod", []byte("module github.com/ze-software/ze\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeBin := t.TempDir()
	goScript := filepath.Join(fakeBin, "go")
	t.Setenv("PATH", fakeBin)
	for _, tc := range []struct {
		have string
		pass bool
	}{{"go1.20.1", false}, {"go1.27.0", true}} {
		if err := os.WriteFile(goScript, []byte("#!/bin/sh\necho "+tc.have+"\n"), 0o755); err != nil { //nolint:gosec // an executable test fake
			t.Fatal(err)
		}
		diags := checkGoToolchain(diagnostic.DoctorCheckContext{})
		if tc.pass {
			if len(diags) != 0 {
				t.Errorf("go %s: got %+v, want no diagnostic", tc.have, diags)
			}
			continue
		}
		if len(diags) != 1 || diags[0].Code != "doctor-appliance-go-toolchain" || !strings.Contains(diags[0].Message, "older than go 1.27.0") {
			t.Errorf("go %s: got %+v, want the old-go diagnostic", tc.have, diags)
		}
		wantFix := "install the Go version declared in go.mod (https://go.dev/dl/), then run " + kernelbuilder.HostDriver + " doctor again"
		if diags[0].Fix != wantFix {
			t.Errorf("go %s: fix = %q, want %q", tc.have, diags[0].Fix, wantFix)
		}
	}
}

// runModelDoctorCheck runs the hardware model check as ze doctor finds it, in
// the registry and at its phase, so a check that is not registered fails here.
func runModelDoctorCheck(t *testing.T) []diagnostic.Diagnostic {
	t.Helper()
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePreConfig) {
		if check.Name == "appliance-model" {
			return check.Check(diagnostic.DoctorCheckContext{})
		}
	}
	t.Fatal("no pre-config doctor check is registered as appliance-model")
	return nil
}

// writeModelFiles writes each file, keyed by its name, into the model directory
// under the working directory. The caller MUST have changed to a scratch
// directory: the tracked model directory is a live registry.
func writeModelFiles(t *testing.T, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(modelDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// wantModelDiagnostic checks that a finding is the model code's warning and
// gives the operator what the command gives for the same refusal: its text, and
// its fix.
func wantModelDiagnostic(t *testing.T, got diagnostic.Diagnostic, refusal *opererr.Error) {
	t.Helper()
	if got.Code != "doctor-appliance-model" {
		t.Errorf("code = %q, want doctor-appliance-model", got.Code)
	}
	if got.Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %q, want warning", got.Severity)
	}
	if got.Fix != "./bin/ze-host appliance model list" {
		t.Errorf("fix = %q, want ./bin/ze-host appliance model list", got.Fix)
	}
	if text := got.Message + "\nfix: " + got.Fix; text != refusal.Error() {
		t.Errorf("the finding reads:\n%s\nwant the text of the command:\n%s", text, refusal.Error())
	}
}

// TestDoctorModelCheckReportsAMalformedFile verifies AC-9 on the doctor side:
// each malformed model file is one warning that names the file, the key and the
// accepted form, and the well-formed file beside them is not reported.
//
// VALIDATES: ze doctor reports a malformed hardware model file as the command does.
// PREVENTS: a finding that says a file is wrong and not which key or what it takes.
func TestDoctorModelCheckReportsAMalformedFile(t *testing.T) {
	t.Chdir(t.TempDir())
	writeModelFiles(t, map[string]string{
		"basalt-9.model": `{"description": "Rack box used by this test", "arch": "mips"}`,
		"flint-3.model":  `{"description": "Desk board used by this test", "arch": "amd64"}`,
		"quartz-2.model": `{"description": "Wall box used by this test", "arch": "amd64", "console": "ttyS0"}`,
	})

	diags := runModelDoctorCheck(t)
	scan := scanModels()
	if len(scan.malformed) != 2 {
		t.Fatalf("the registry refused %d files, want basalt-9 and quartz-2", len(scan.malformed))
	}
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want one for each malformed file: %+v", len(diags), diags)
	}
	for i, want := range [][]string{
		{"basalt-9.model", "arch", "amd64", "arm64"},
		{"quartz-2.model", "console", "ttyS", "115200"},
	} {
		wantModelDiagnostic(t, diags[i], scan.malformed[i].refusal)
		for _, part := range want {
			if !strings.Contains(diags[i].Message, part) {
				t.Errorf("message does not name %q:\n%s", part, diags[i].Message)
			}
		}
	}
}

// TestDoctorModelCheckWithoutDirectory verifies AC-18: a host with no model
// directory, such as one that only downloads artifacts, gets no finding.
//
// VALIDATES: an absent model directory is not a problem.
// PREVENTS: a warning on every host that runs ze doctor outside the source tree.
func TestDoctorModelCheckWithoutDirectory(t *testing.T) {
	t.Chdir(t.TempDir())

	if diags := runModelDoctorCheck(t); len(diags) != 0 {
		t.Errorf("a host with no model directory was reported: %+v", diags)
	}
}

// TestDoctorModelCheckUnreadableDirectory verifies AC-26 on the doctor side: a
// model directory that exists and cannot be read is one warning, under a code
// that ze show diagnostic explains. A regular file in its place fails the read
// for every user, root included, where a permission bit does not.
//
// VALIDATES: a check that cannot look says so.
// PREVENTS: an unreadable model directory reported as a host with no models.
func TestDoctorModelCheckUnreadableDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(modelDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelDir, []byte("not a directory\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	diags := runModelDoctorCheck(t)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if !strings.Contains(diags[0].Message, modelDir) {
		t.Errorf("message does not name %s:\n%s", modelDir, diags[0].Message)
	}
	scan := scanModels()
	if scan.unreadable == nil {
		t.Fatal("the registry read a model directory that is a regular file")
	}
	wantModelDiagnostic(t, diags[0], scan.unreadable)
	if diagnostic.Lookup("doctor-appliance-model") == nil {
		t.Error("doctor-appliance-model has no registered explanation")
	}
}

// TestDoctorApplianceNoSigningKey verifies AC-24: an appliance instance lacking
// secrets/image-signing.pub (or holding an invalid key file) is reported with
// code doctor-appliance-no-signing-key and Fix "ze appliance key generate <name>",
// while instances holding a local signing key or configured agent key emit no finding.
// VALIDATES: AC-24 host doctor check for missing appliance signing keys.
// PREVENTS: operators discovering a missing signing key only at build or push time.
func TestDoctorApplianceNoSigningKey(t *testing.T) {
	dir := initTestAppliance(t, "local-ok", nil)
	t.Setenv("ZE_APPLIANCE_DIR", dir)
	env.ResetCache()

	// Create a second appliance configured with an agent public key (no local private key).
	agentDir := AppliancePath(dir, "agent-ok")
	if err := os.MkdirAll(SecretsDir(dir, "agent-ok"), 0o700); err != nil {
		t.Fatal(err)
	}
	agentCfg := DefaultConfig("agent-ok")
	if err := saveConfig(ConfigPath(dir, "agent-ok"), &agentCfg); err != nil {
		t.Fatal(err)
	}
	agentPub, _, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configureAgentSigningKey(dir, "agent-ok", agentPub.AuthorizedKey(), false); err != nil {
		t.Fatal(err)
	}
	_ = agentDir

	if diags := checkApplianceSigningKeys(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid local + agent appliances, got %+v", diags)
	}

	// Create an appliance without secrets/image-signing.pub.
	if err := os.MkdirAll(SecretsDir(dir, "missing-key"), 0o700); err != nil {
		t.Fatal(err)
	}
	missingCfg := DefaultConfig("missing-key")
	if err := saveConfig(ConfigPath(dir, "missing-key"), &missingCfg); err != nil {
		t.Fatal(err)
	}

	diags := checkApplianceSigningKeys(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != codeApplianceNoSigningKey {
		t.Errorf("code = %q, want %q", diags[0].Code, codeApplianceNoSigningKey)
	}
	if diags[0].Fix != "ze appliance key generate missing-key" {
		t.Errorf("fix = %q, want %q", diags[0].Fix, "ze appliance key generate missing-key")
	}
}
