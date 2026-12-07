package appliance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsoCheckAllReady(t *testing.T) {
	dir := t.TempDir()

	kernelPath := filepath.Join(dir, "kernel")
	if err := os.WriteFile(kernelPath, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	initrdPath := filepath.Join(dir, "initrd.img.gz")
	if err := os.WriteFile(initrdPath, []byte("i"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldLookPath := isoLookPathFn
	oldModules := isoModuleCheckFn
	isoLookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	isoModuleCheckFn = func(string, string) (string, error) { return "/test/modules", nil }
	t.Cleanup(func() { isoLookPathFn = oldLookPath })
	t.Cleanup(func() { isoModuleCheckFn = oldModules })

	code := checkISOPrerequisites(isoOptions{
		kernelPath: kernelPath,
		initrdPath: initrdPath,
	})
	if code != exitOK {
		t.Errorf("checkISOPrerequisites = %d, want %d", code, exitOK)
	}
}

// TestDefaultISOKernelPathRefusesUnreadableProfiles verifies the ISO default
// kernel lookup answers an error when the kernel profile registry cannot be
// read, rather than "" (no kernel).
// VALIDATES: an unreadable profile registry reaches `appliance iso --check` as
// "cannot check" with the read error, not as a missing kernel.
// PREVENTS: the operator being told to build a kernel that reads the same
// unreadable registry.
func TestDefaultISOKernelPathRefusesUnreadableProfiles(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	found, err := defaultISOKernelPath()
	if err == nil {
		t.Fatalf("defaultISOKernelPath() = %q, nil; want the registry read error", found)
	}
	if !strings.Contains(err.Error(), "scan kernel profile registry "+kernelInstallerConfigDir) {
		t.Errorf("error = %q, want the registry read error naming %s", err, kernelInstallerConfigDir)
	}
	if !strings.Contains(err.Error(), "root of the Ze source checkout") {
		t.Errorf("error = %q, want the fix: run from the root of the Ze source checkout", err)
	}
}

func TestIsoCheckRejectsStaleDefaultKernelFallback(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeInstallerKernelRegistry(t)
	kernelPath := filepath.Join(root, "build", "kernel", "Image")
	if err := os.MkdirAll(filepath.Dir(kernelPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kernelPath, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeIsoTestFile(t, filepath.Join(root, "build", "kernel", ".variant"), archAMD64+"-custom-"+defaultKernelVersion+"-docker")
	initrdPath := filepath.Join(root, "build", "initrd", "initrd.img.gz")
	if err := os.MkdirAll(filepath.Dir(initrdPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeIsoTestFile(t, initrdPath, "default-initrd")

	oldLookPath := isoLookPathFn
	isoLookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	t.Cleanup(func() { isoLookPathFn = oldLookPath })

	code := checkISOPrerequisites(isoOptions{
		initrdPath: initrdPath,
	})
	if code != exitError {
		t.Errorf("checkISOPrerequisites = %d, want %d", code, exitError)
	}
}

func TestIsoCheckMissing(t *testing.T) {
	oldLookPath := isoLookPathFn
	isoLookPathFn = func(name string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { isoLookPathFn = oldLookPath })

	code := checkISOPrerequisites(isoOptions{
		kernelPath: "/nonexistent/kernel",
		initrdPath: "/nonexistent/initrd",
	})
	if code != exitError {
		t.Errorf("checkISOPrerequisites = %d, want %d", code, exitError)
	}
}
