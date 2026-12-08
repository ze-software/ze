//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: probe.go -- the shared /proc root and the test override
// Related: modules_linux.go -- LoadedModules, the /proc/modules reader
// Related: probe_linux.go -- the netlink socket and sysctl probes beside this
//
// Module-backed capabilities (firewall flowtables, tc actions/qdiscs/filters,
// flow sampling, conntrack helpers) need a probe that answers accurately across
// both packagings without executing any external binary and without sending a
// netlink request that would trigger kernel module autoload:
//   - On a vendor distribution kernel, the feature is packaged as a loadable
//     module: /proc/modules lists it once loaded, /lib/modules/<release>/modules.builtin
//     lists it if built in, and absence from both is StateAbsent even when ze
//     runs unprivileged without CAP_NET_ADMIN or CAP_SYS_ADMIN.
//   - On Ze's own -ze kernel (including inside Docker containers, QEMU guests,
//     and gokrazy appliances where /lib/modules/<release>/modules.builtin is not
//     mounted), every networking feature is built in (=y) and /proc/config.gz
//     (CONFIG_IKCONFIG_PROC=y in deploy/kernel/runtime/kernel.config) proves presence
//     without needing privileges or external binaries.

package kernelcap

import (
	"bufio"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ModuleProbeSpec pairs one Linux kernel module name with the Kconfig symbol
// that builds it in (for example Module: "act_police", Config: "CONFIG_NET_ACT_POLICE").
type ModuleProbeSpec struct {
	Module string
	Config string
}

const (
	// moduleProbeConfigBytesMax bounds /proc/config.gz reads. A compressed Linux
	// kernel config is ~40 KiB; a gzip stream expanding past 4 MiB is not a config.
	moduleProbeConfigBytesMax = 4 << 20

	// moduleProbeBuiltinBytesMax bounds modules.builtin reads. A full kernel's
	// modules.builtin is ~15-50 KiB; a file past 4 MiB is not a builtin index.
	moduleProbeBuiltinBytesMax = 4 << 20

	procModulesPath  = "/proc/modules"
	procConfigGzPath = "/proc/config.gz"
)

// moduleProbeReadFile, moduleProbeOpenFile, and moduleProbeStat are package
// vars so unit tests drive procfs, modules.builtin, config.gz, and /sys/module
// paths cleanly. Tests that replace them MUST restore them.
var (
	moduleProbeReadFile = os.ReadFile
	moduleProbeOpenFile = os.Open
	moduleProbeStat     = os.Stat
)

// ProbeModules reports whether the running kernel provides every module named
// in specs, either loaded (/proc/modules), built in
// (/lib/modules/<release>/modules.builtin or /proc/config.gz), or exposed under
// /sys/module/<name>.
//
// It never executes an external binary and never sends a netlink request that
// could trigger kernel module autoload. When no kernel evidence source can be
// read, it returns StateUnknown rather than guessing presence or absence.
func ProbeModules(specs ...ModuleProbeSpec) Result {
	if len(specs) == 0 {
		panic("BUG: kernelcap: ProbeModules called with no modules")
	}

	remaining := append([]ModuleProbeSpec(nil), specs...)

	// Step 1: check loaded modules (/proc/modules or ze.test.doctor.modules-file).
	loaded := LoadedModules()
	if loaded != nil {
		loadedNorm := make(map[string]bool, len(loaded))
		for name, ok := range loaded {
			if ok {
				loadedNorm[moduleProbeNormalize(name)] = true
			}
		}
		remaining = moduleProbeFilterAbsent(remaining, loadedNorm)
		if len(remaining) == 0 {
			return Result{State: StatePresent}
		}
	}

	// Step 2: check /lib/modules/<release>/modules.builtin (or zetest override).
	// When ze.test.doctor.modules-file (or procfs-root) is overridden without
	// ze.test.kernelcap.modules-root, skip host /lib/modules so the host kernel
	// never masks a fixture modules file.
	modulesFileOverridden := loadedModulesPath() != procModulesPath
	modulesRoot := TestModulesRoot()
	checkBuiltin := !modulesFileOverridden
	if modulesRoot != "" {
		checkBuiltin = true
	}

	var (
		releaseErr  error
		identity    kernelrelease.Identity
		builtinRead bool
		builtinErr  error
	)
	if checkBuiltin {
		var releaseData []byte
		releaseData, releaseErr = moduleProbeReadFile(ProcPath("sys", "kernel", "osrelease"))
		release := strings.TrimSpace(string(releaseData))
		identity = kernelrelease.Classify(release)

		if modulesRoot == "" {
			modulesRoot = defaultModulesRoot
		}
		if releaseErr == nil && release != "" {
			builtinPath := filepath.Join(modulesRoot, release, modulesBuiltinFile)
			builtinSet, err := moduleProbeReadBuiltin(builtinPath)
			if err == nil {
				builtinRead = true
				remaining = moduleProbeFilterAbsent(remaining, builtinSet)
				if len(remaining) == 0 {
					return Result{State: StatePresent}
				}
			} else {
				builtinErr = err
			}
		}
	}

	if builtinRead && loaded != nil {
		return Result{State: StateAbsent, Reason: moduleProbeAbsentError(remaining)}
	}

	// Step 3: check /proc/config.gz (present on Ze's kernel everywhere, including
	// Docker containers, QEMU guests, and gokrazy without /lib/modules).
	// When modules-file is overridden without a procfs-root override, skip host
	// /proc/config.gz so a built-in host kernel never masks an empty fixture.
	configGzPath := ProcPath("config.gz")
	checkConfigGz := !modulesFileOverridden
	if configGzPath != procConfigGzPath {
		checkConfigGz = true
	}
	var cfgErr error
	if checkConfigGz {
		var cfgValues map[string]string
		cfgValues, cfgErr = moduleProbeReadConfigGz(configGzPath)
		if cfgErr == nil {
			return moduleProbeClassifyConfig(remaining, cfgValues, loaded != nil)
		}
	}

	// Step 4: fallback when neither modules.builtin nor /proc/config.gz is readable.
	// On a real host (never under a fixture proc/modules override), /sys/module/<name>
	// proves presence for built-in modules that expose module parameters.
	isFixture := modulesFileOverridden || TestModulesRoot() != ""
	if !isFixture {
		remaining = moduleProbeFilterSysfs(remaining)
		if len(remaining) == 0 {
			return Result{State: StatePresent}
		}
	}

	if loaded != nil {
		if isFixture {
			return Result{State: StateAbsent, Reason: moduleProbeAbsentError(remaining)}
		}
		if identity == kernelrelease.IdentityVendor {
			return Result{State: StateAbsent, Reason: moduleProbeAbsentError(remaining)}
		}
	}

	return Result{State: StateUnknown, Reason: moduleProbeUnknownError(releaseErr, builtinErr, cfgErr)}
}

// moduleProbeNormalize folds '-' to '_', matching Linux /proc/modules and kmod.
func moduleProbeNormalize(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "-", "_")
}

// moduleProbeFilterAbsent returns the subset of specs not found in present.
func moduleProbeFilterAbsent(specs []ModuleProbeSpec, present map[string]bool) []ModuleProbeSpec {
	var missing []ModuleProbeSpec
	for _, spec := range specs {
		if !present[moduleProbeNormalize(spec.Module)] {
			missing = append(missing, spec)
		}
	}
	return missing
}

// moduleProbeFilterSysfs returns the subset of specs with no /sys/module/<name> entry.
func moduleProbeFilterSysfs(specs []ModuleProbeSpec) []ModuleProbeSpec {
	var missing []ModuleProbeSpec
	for _, spec := range specs {
		path := "/sys/module/" + moduleProbeNormalize(spec.Module)
		if _, err := moduleProbeStat(path); err != nil {
			missing = append(missing, spec)
		}
	}
	return missing
}

// moduleProbeReadBuiltin parses a kernel modules.builtin index file into a set
// of normalized module names (basename with ".ko" stripped and '-' as '_').
func moduleProbeReadBuiltin(path string) (map[string]bool, error) {
	info, err := moduleProbeStat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > moduleProbeBuiltinBytesMax {
		return nil, errors.New("modules.builtin exceeds maximum size")
	}
	data, err := moduleProbeReadFile(path)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '#' {
			continue
		}
		base := filepath.Base(line)
		base = strings.TrimSuffix(base, ".ko")
		if base != "" {
			set[moduleProbeNormalize(base)] = true
		}
	}
	return set, nil
}

// moduleProbeReadConfigGz parses /proc/config.gz into CONFIG_SYMBOL -> value
// ("y", "m", etc.). Symbols not set are absent from the map.
func moduleProbeReadConfigGz(path string) (map[string]string, error) {
	f, err := moduleProbeOpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // read-only procfs close

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close() //nolint:errcheck // read-only gzip close

	values := make(map[string]string)
	scanner := bufio.NewScanner(gz)
	readBytes := 0
	for scanner.Scan() {
		line := scanner.Text()
		readBytes += len(line) + 1
		if readBytes > moduleProbeConfigBytesMax {
			return nil, errors.New("config.gz exceeds maximum uncompressed size")
		}
		if !strings.HasPrefix(line, "CONFIG_") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[key] = val
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

// moduleProbeClassifyConfig turns remaining specs and parsed /proc/config.gz
// values into a verdict.
func moduleProbeClassifyConfig(remaining []ModuleProbeSpec, cfgValues map[string]string, loadedKnown bool) Result {
	var absent []ModuleProbeSpec
	var modularUnknown []ModuleProbeSpec

	for _, spec := range remaining {
		if spec.Config == "" {
			if loadedKnown {
				absent = append(absent, spec)
			} else {
				modularUnknown = append(modularUnknown, spec)
			}
			continue
		}
		switch cfgValues[spec.Config] {
		case "y":
			// Built into the kernel.
		case "m":
			if loadedKnown {
				absent = append(absent, spec)
			} else {
				modularUnknown = append(modularUnknown, spec)
			}
		default:
			// Not enabled in kernel config (=n or unset).
			absent = append(absent, spec)
		}
	}

	if len(absent) > 0 {
		return Result{State: StateAbsent, Reason: moduleProbeAbsentError(absent)}
	}
	if len(modularUnknown) > 0 {
		return Result{State: StateUnknown, Reason: errors.New("cannot read /proc/modules to check whether modular kernel features are loaded")}
	}
	return Result{State: StatePresent}
}

func moduleProbeAbsentError(missing []ModuleProbeSpec) error {
	names := make([]string, len(missing))
	for i, spec := range missing {
		names[i] = spec.Module
	}
	var tb textbuf.Buffer
	tb.Str("kernel module not loaded or built in: ").Join(names, ", ")
	return errors.New(tb.String())
}

func moduleProbeUnknownError(releaseErr, builtinErr, cfgErr error) error {
	if releaseErr != nil {
		return releaseErr
	}
	if cfgErr != nil {
		return cfgErr
	}
	if builtinErr != nil {
		return builtinErr
	}
	return errors.New("cannot read /proc/modules, modules.builtin, or /proc/config.gz")
}
