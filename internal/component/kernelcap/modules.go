// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: probe.go -- the shared /proc root and test overrides
// Detail: modules_linux.go -- LoadedModules reading /proc/modules on Linux
// Detail: modules_other.go -- non-Linux loaded-module fallback
//
// Pure module-name normalization and /lib/modules/<release> file readers
// (modules.builtin, modules.dep). This file uses os.ReadFile only and never
// executes an external binary (TestCapabilityProbeExecsNoBinary).

package kernelcap

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	defaultModulesRoot = "/lib/modules"
	modulesBuiltinFile = "modules.builtin"
	modulesDepFile     = "modules.dep"
	procKernelDir      = "kernel"
)

// NormalizeModuleName normalizes a Linux kernel module name by replacing
// hyphens with underscores so spellings like "nf-conntrack-ftp" and
// "nf_conntrack_ftp" compare equal, matching modprobe and /proc/modules.
func NormalizeModuleName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}

// ModulesRoot returns the kernel module tree directory for release:
// <TestModulesRoot()>/<release> when a zetest fixture override is set, or
// /lib/modules/<release> otherwise.
func ModulesRoot(release string) string {
	base := TestModulesRoot()
	if base == "" {
		base = defaultModulesRoot
	}
	return filepath.Join(base, release)
}

// ModuleLoaded reports whether name is present in loaded, comparing normalized
// module names ("-" and "_" treated as equal). A nil or empty map answers
// false.
func ModuleLoaded(loaded map[string]bool, name string) bool {
	if len(loaded) == 0 {
		return false
	}
	norm := NormalizeModuleName(name)
	if loaded[norm] {
		return true
	}
	if loaded[name] {
		return true
	}
	for key, present := range loaded {
		if !present {
			continue
		}
		if NormalizeModuleName(key) == norm {
			return true
		}
	}
	return false
}

// ParseLoadedModules parses /proc/modules content into a set of normalized
// module names. An empty input yields a non-nil empty map.
func ParseLoadedModules(data []byte) map[string]bool {
	set := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		if sp := strings.IndexByte(line, ' '); sp > 0 {
			set[NormalizeModuleName(line[:sp])] = true
		}
	}
	return set
}

// BuiltinModules reads <ModulesRoot(release)>/modules.builtin and returns the
// set of normalized built-in module names, or nil when the file cannot be read.
// An empty readable file returns a non-nil empty map.
func BuiltinModules(release string) map[string]bool {
	return BuiltinModulesFromRoot(ModulesRoot(release))
}

// BuiltinModulesFromRoot reads <dir>/modules.builtin and returns the set of
// normalized built-in module names, or nil when the file cannot be read.
func BuiltinModulesFromRoot(dir string) map[string]bool {
	data, err := os.ReadFile(filepath.Join(dir, modulesBuiltinFile)) //nolint:gosec // kernel modules tree path from ModulesRoot or test fixture
	// refuse-by-default: guards classifyModuleReadiness -- nil distinguishes an unreadable modules.builtin from an empty readable file so callers fall through to modules.dep or modprobe
	if err != nil {
		return nil
	}
	return parseBuiltinModules(data)
}

// DepModules reads <ModulesRoot(release)>/modules.dep and returns the set of
// normalized loadable module names declared on the left side of ":", or nil
// when the file cannot be read. An empty readable file returns a non-nil empty
// map.
func DepModules(release string) map[string]bool {
	return DepModulesFromRoot(ModulesRoot(release))
}

// DepModulesFromRoot reads <dir>/modules.dep and returns the set of normalized
// loadable module names declared on the left side of ":", or nil when the file
// cannot be read.
func DepModulesFromRoot(dir string) map[string]bool {
	data, err := os.ReadFile(filepath.Join(dir, modulesDepFile)) //nolint:gosec // kernel modules tree path from ModulesRoot or test fixture
	// refuse-by-default: guards classifyModuleReadiness -- nil distinguishes an unreadable modules.dep from an empty readable file so classifyModuleReadiness reports not-shipped
	if err != nil {
		return nil
	}
	return parseDepModules(data)
}

func parseBuiltinModules(data []byte) map[string]bool {
	set := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		mod := moduleNameFromPath(line)
		if mod != "" {
			set[mod] = true
		}
	}
	return set
}

func parseDepModules(data []byte) map[string]bool {
	set := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		left, _, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		mod := moduleNameFromPath(left)
		if mod != "" {
			set[mod] = true
		}
	}
	return set
}

func moduleNameFromPath(relPath string) string {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return ""
	}
	base := path.Base(trimmed)
	if base == "." {
		return ""
	}
	if base == "/" {
		return ""
	}
	return NormalizeModuleName(stripModuleExt(base))
}

func stripModuleExt(base string) string {
	if trimmed, ok := strings.CutSuffix(base, ".ko"); ok {
		return trimmed
	}
	if idx := strings.LastIndex(base, ".ko."); idx > 0 {
		return base[:idx]
	}
	return base
}

// ReadKernelRelease reads the running kernel release string from
// <procRoot>/sys/kernel/osrelease via ProcPath.
func ReadKernelRelease() (string, error) {
	relPath := ProcPath(procSysDir, procKernelDir, "osrelease")
	data, err := os.ReadFile(relPath) //nolint:gosec // procfs path built by ProcPath
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// CheckModulesDisabled reads <procRoot>/sys/kernel/modules_disabled via
// ProcPath and classifies it into PreconditionOK ("0"),
// PreconditionModulesDisabled ("1"), or PreconditionModulesDisabledUnknown
// (unreadable or any other content).
func CheckModulesDisabled() (LoadPrecondition, string) {
	disabledPath := ProcPath(procSysDir, procKernelDir, "modules_disabled")
	data, err := os.ReadFile(disabledPath) //nolint:gosec // procfs path built by ProcPath
	if err != nil {
		return PreconditionModulesDisabledUnknown, "cannot read " + disabledPath + ": " + err.Error()
	}
	val := strings.TrimSpace(string(data))
	switch val {
	case "0":
		return PreconditionOK, ""
	case "1":
		return PreconditionModulesDisabled, disabledPath + " is 1"
	default:
		return PreconditionModulesDisabledUnknown, "unexpected " + disabledPath + " value " + strconv.Quote(val)
	}
}

// InspectModprobePath reads <procRoot>/sys/kernel/modprobe via ProcPath and
// checks that it names an existing executable regular file without executing
// any binary.
func InspectModprobePath() (modprobePath, reason string, ok bool) {
	sysctlPath := ProcPath(procSysDir, procKernelDir, "modprobe")
	data, err := os.ReadFile(sysctlPath) //nolint:gosec // procfs path built by ProcPath
	if err != nil {
		return "", "cannot read " + sysctlPath + ": " + err.Error(), false
	}
	candidate := strings.TrimSpace(string(data))
	if candidate == "" {
		return "", sysctlPath + " is empty", false
	}
	if !filepath.IsAbs(candidate) {
		return candidate, candidate + " is not an absolute path", false
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return candidate, err.Error(), false
	}
	if info.IsDir() {
		return candidate, candidate + " is a directory", false
	}
	if !info.Mode().IsRegular() {
		return candidate, candidate + " is not a regular file", false
	}
	if info.Mode().Perm()&0o111 == 0 {
		return candidate, candidate + " is not executable", false
	}
	return candidate, "", true
}
