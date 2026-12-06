//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- declared vendor module names match Ze's runtime kernel modules.builtin
// Related: internal/appliance/kernelreq_enrolled_linux_test.go -- sibling check pinning enrolled Kconfig symbols to runtime.require

package all_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// VALIDATES: every kernel module name declared on an enrolled SourceModules
// capability matches a real Linux module basename in the cached Ze runtime
// kernel's modules.builtin.
// PREVENTS: typos or non-existent kernel module names (for example a renamed
// or Kconfig-only spelling) reaching modprobe on vendor kernels.
func TestDeclaredModulesAreZeKernelModuleNames(t *testing.T) {
	caps := kernelcap.Capabilities()
	if len(caps) == 0 {
		t.Fatal("no kernel capabilities enrolled; cannot verify declared module names")
	}

	var moduleCaps []kernelcap.Capability
	for i := range caps {
		if caps[i].ModuleSource == kernelcap.SourceModules {
			moduleCaps = append(moduleCaps, caps[i])
		}
	}
	if len(moduleCaps) == 0 {
		t.Fatal("no SourceModules capabilities enrolled; cannot verify declared module names")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	builtinPath, found := findCachedRuntimeModulesBuiltin(repoRoot)
	if !found {
		t.Skipf("no cached runtime kernel modules.builtin on disk; build one with: ./le build host-driver && %s appliance kernel --arch %s",
			kernelbuilder.HostDriver, kernelbuilder.HostArch())
	}

	builtin, err := readBuiltinModuleNames(builtinPath)
	if err != nil {
		t.Fatalf("read %s: %v", builtinPath, err)
	}
	if len(builtin) == 0 {
		t.Fatalf("%s parsed zero built-in module names", builtinPath)
	}

	for i := range moduleCaps {
		capability := &moduleCaps[i]
		for _, mod := range capability.Modules {
			norm := strings.ReplaceAll(strings.TrimSpace(mod), "-", "_")
			if !builtin[norm] {
				t.Errorf("capability %s declares module %q (normalized %q), which is absent from %s",
					capability.Subsystem, mod, norm, builtinPath)
			}
		}
	}
}

func findCachedRuntimeModulesBuiltin(repoRoot string) (string, bool) {
	stagePattern := filepath.Join(repoRoot, "tmp", "kernel", "build", "lib", "modules", "*", "modules.builtin")
	if path, ok := firstZeModulesBuiltin(stagePattern); ok {
		return path, true
	}

	arch := kernelbuilder.HostArch()
	tree, err := appliance.CachedRuntimeKernelTree(repoRoot, arch, func(a string) string {
		return "./le build host-driver && " + kernelbuilder.HostDriver + " appliance kernel --arch " + a
	})
	if err == nil {
		cachePattern := filepath.Join(tree, "lib", "modules", "*", "modules.builtin")
		if path, ok := firstZeModulesBuiltin(cachePattern); ok {
			return path, true
		}
	}

	return runningZeHostModulesBuiltin()
}

func runningZeHostModulesBuiltin() (string, bool) {
	releaseBytes, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return "", false
	}
	release := strings.TrimSpace(string(releaseBytes))
	if !kernelrelease.IsZe(release) {
		return "", false
	}
	candidate := "/lib/modules/" + release + "/modules.builtin"
	if _, err := os.Stat(candidate); err != nil {
		return "", false
	}
	return candidate, true
}

func firstZeModulesBuiltin(pattern string) (string, bool) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", false
	}
	for _, match := range matches {
		release := filepath.Base(filepath.Dir(match))
		if kernelrelease.IsZe(release) {
			return match, true
		}
	}
	return "", false
}

func readBuiltinModuleNames(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // cached runtime kernel artifact path
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '#' {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(line), ".ko")
		if base != "" {
			names[strings.ReplaceAll(base, "-", "_")] = true
		}
	}
	return names, nil
}
