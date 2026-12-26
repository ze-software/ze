// Design: docs/architecture/appliance/build-artifacts.md -- installer kernel download/build
// Design: docs/architecture/appliance/kernel-profiles.md -- installer kernel profile registry
// Kernel builds run entirely in Go; Docker and QEMU are native backends.

package appliance

import (
	"context"
	"crypto/sha256"
	_ "embed" // for go:embed kernel.version
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// kernelVersionFile holds the single source of truth for the Linux kernel
// version Ze builds. Bump the kernel by editing
// internal/appliance/kernel.version only.
//
//go:embed kernel.version
var kernelVersionFile string

// defaultKernelVersion is the trimmed contents of kernel.version.
var defaultKernelVersion = strings.TrimSpace(kernelVersionFile)

// KernelVersion answers the Linux release Ze ships, as kernel.version names
// it, for a package outside this one that must name the pinned release rather
// than copy it.
func KernelVersion() string { return defaultKernelVersion }

const (
	kernelURLKey             = "ze.appliance.kernel.url"
	kernelBuilderDir         = kernelbuilder.DefaultBuilderDir
	kernelInstallerConfigDir = "deploy/kernel/installer"
	kernelInstallerOutputDir = "build/kernel"
	runtimeKernelConfigDir   = "deploy/kernel/runtime"
	runtimeKernelOutputDir   = "tmp/kernel/build"
	runtimeKernelPatchesDir  = "deploy/kernel/runtime/patches"
	runtimeKernelArtifact    = "vmlinuz"
	builderDocker            = "docker"
	builderQEMU              = "qemu"
	firmwareCacheDir         = "firmware"
	kernelTargetInstaller    = "installer"
	kernelTargetRuntime      = "runtime"
	defaultKernelTarget      = kernelTargetInstaller
	runtimeKernelProfile     = "runtime"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         kernelURLKey,
	Type:        envTypeString,
	Description: "Base URL for pre-built installer kernel downloads",
})

// kernelBuildFn invokes the native builder. It is a package var so unit tests can
// substitute a fake build without Docker or QEMU.
var kernelBuildFn = defaultKernelBuild

var nativeKernelBuildFn = kernelbuilder.Build

// kernelBuildTimeout is Ze's limit on one kernel build (owner decision
// 2026-10-11, "2 hours"), and the only declaration of it: defaultKernelBuild
// hands it to kernelbuilder.WithBuildLimit, so a build that runs out of it
// names it. A variable only so a test can expire it.
var kernelBuildTimeout = 120 * time.Minute

func init() {
	cmdKernel = runKernel
}

// kernelTargetDesc captures the per-target build parameters. The installer emits
// a single Image; the runtime emits a tree (vmlinuz + lib/modules + DTBs).
type kernelTargetDesc struct {
	name           string
	configDir      string
	outputDir      string
	patchesDir     string
	artifact       string
	defaultProfile string
	floor          []string
	isTree         bool
	allowDownload  bool
}

// kernelTestOutputDirEnv lets a test relocate the build output dir so parallel
// `ze appliance kernel` runs don't race on the shared build output directory.
// Unset in production, where the hardcoded per-target dirs are used.
const kernelTestOutputDirEnv = "ZE_KERNEL_TEST_OUTPUT_DIR"

func kernelOutputDir(def string) string {
	if v := os.Getenv(kernelTestOutputDirEnv); v != "" {
		return v
	}
	return def
}

func kernelTargetFor(target string) (kernelTargetDesc, error) {
	switch target {
	case kernelTargetInstaller:
		return kernelTargetDesc{
			name:           kernelTargetInstaller,
			configDir:      kernelInstallerConfigDir,
			outputDir:      kernelOutputDir(kernelInstallerOutputDir),
			patchesDir:     "",
			artifact:       kernelFileName,
			defaultProfile: defaultKernelProfile,
			floor:          universalKernelRequirements,
			isTree:         false,
			allowDownload:  true,
		}, nil
	case kernelTargetRuntime:
		return kernelTargetDesc{
			name:           kernelTargetRuntime,
			configDir:      runtimeKernelConfigDir,
			outputDir:      kernelOutputDir(runtimeKernelOutputDir),
			patchesDir:     runtimeKernelPatchesDir,
			artifact:       runtimeKernelArtifact,
			defaultProfile: runtimeKernelProfile,
			floor:          runtimeKernelRequirements,
			isTree:         true,
			allowDownload:  false,
		}, nil
	default:
		return kernelTargetDesc{}, fmt.Errorf("target %q must be %s or %s", target, kernelTargetInstaller, kernelTargetRuntime)
	}
}

// validateKernelVersionString mirrors kernelbuilder.ValidateVersion. The
// embedded version is checked in the command path (not package init, which
// would panic every `ze` invocation) so a malformed version fails before work.
func validateKernelVersionString(version string) error {
	if version == "" || strings.HasPrefix(version, ".") || strings.HasSuffix(version, ".") {
		return fmt.Errorf("kernel version %q must be a non-empty dotted release such as 7.3 or 7.3.1", version)
	}
	for _, ch := range version {
		if (ch < '0' || ch > '9') && ch != '.' {
			return fmt.Errorf("kernel version %q must contain only digits and dots", version)
		}
	}
	major, _, _ := strings.Cut(version, ".")
	if !majorAtLeast(major, 7) {
		return fmt.Errorf("kernel version %q: major must be >= 7 (L2TP_NETLINK removed, serial 8250 deps changed)", version)
	}
	return nil
}

func majorAtLeast(major string, min int) bool {
	if major == "" {
		return false
	}
	n := 0
	for _, ch := range major {
		if ch < '0' || ch > '9' {
			return false
		}
		n = n*10 + int(ch-'0')
	}
	return n >= min
}

func runKernel(args []string) int {
	fs := flag.NewFlagSet("appliance kernel", flag.ContinueOnError)
	archFlag := fs.String("arch", "", "Target architecture: "+strings.Join(kernelbuilder.SupportedArches(), " or ")+" (default: from appliance config or host)")
	profileFlag := fs.String("profile", "", "Kernel profile token (default: from appliance config, else from its hardware model, else target default)")
	builderFlag := fs.String("builder", "", "Build backend: docker or qemu (default: docker if available, else qemu)")
	targetFlag := fs.String("target", defaultKernelTarget, "Kernel target: installer (default) or runtime")
	versionFlag := fs.String("version", defaultKernelVersion, "Linux kernel version")
	jobsFlag := fs.Int("jobs", 0, "Parallel kernel build jobs (positive; default: builder CPU count)")
	printCacheDirFlag := fs.Bool("print-cache-dir", false, "Print the durable cache path for this kernel (key = target+arch+config) and exit, without downloading or building.")
	evictCacheFlag := fs.Bool("evict-cache", false, "Bound this kernel's cache namespace to the keep-N most recent entries of each architecture, keeping every entry this kernel may be served from, and exit. Evicts, does not build.")

	fs.Usage = func() {
		p := helpfmt.Page{
			Command:   kernelbuilder.HostDriver + " appliance kernel",
			ShortHelp: "Download or build a Ze kernel (installer or runtime target)",
			Usage:     []string{kernelbuilder.HostDriver + " appliance kernel [options] [<name>]"},
			Sections: []helpfmt.HelpSection{
				{Title: "Options", Entries: []helpfmt.HelpEntry{
					{Name: "--target <target>", Desc: "Kernel target: installer (default, monolithic PXE Image) or runtime (modules + vmlinuz tree for the gokrazy appliance)"},
					{Name: "--arch <arch>", Desc: "Target architecture: " + strings.Join(kernelbuilder.SupportedArches(), " or ") + " (default: from appliance config or host)"},
					{Name: "--profile <profile>", Desc: "Kernel profile token (default: from appliance config, else from its hardware model, else the target default: qemu for installer, runtime for runtime)"},
					{Name: "--builder <backend>", Desc: "Build backend: docker or qemu (default: docker if available, else qemu)"},
					{Name: "--jobs <count>", Desc: "Positive parallel kernel build job count (default: builder CPU count); does not change the cache key"},
					{Name: "--version <ver>", Desc: func() string {
						var tb textbuf.Buffer
						return tb.Str("Linux kernel version (default: ").Str(defaultKernelVersion).Byte(')').String()
					}()},
				}},
			},
			Examples: []string{
				kernelbuilder.HostDriver + " appliance kernel prod",
				kernelbuilder.HostDriver + " appliance kernel --profile hardware prod",
				kernelbuilder.HostDriver + " appliance kernel --target runtime",
				kernelbuilder.HostDriver + " appliance kernel --builder docker --arch amd64",
			},
		}
		p.WriteErr()
	}

	if err := fs.Parse(args); err != nil {
		return exitError
	}
	jobs := ""
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "jobs" {
			jobs = strconv.Itoa(*jobsFlag)
		}
	})
	if jobs != "" && *jobsFlag <= 0 {
		cliErrorf("--jobs must be positive; use --jobs 4 to limit kernel compilation to four jobs")
		return exitError
	}

	target := *targetFlag
	td, err := kernelTargetFor(target)
	if err != nil {
		cliErrorf("%v", err)
		return exitError
	}

	arch := *archFlag
	profile := *profileFlag
	builder := *builderFlag
	// archConfig is the config file arch came from, empty for one the operator
	// typed and for this host's.
	archConfig := ""
	if fs.NArg() > 0 {
		name := fs.Arg(0)
		dir := getBaseDir()
		cfgPath := ConfigPath(dir, name)
		cfg, err := LoadConfig(cfgPath)
		if err != nil {
			cliErrorf("load appliance %q config: %v", name, err)
			return exitError
		}
		// LoadConfig only decodes. Validate checks every field of the config,
		// as buildOne does, so any invalid field (hostname, address, ...)
		// refuses the kernel build too. For image.arch it refuses an arch Ze
		// builds no kernel for, naming the config field and ending with the
		// line to set in the file, so the --arch refusal below is reached
		// only by an arch the operator typed.
		use := modelUse{
			configPath: cfgPath,
			command:    operatorCommand("kernel", append(givenOptions(fs), fs.Args()...)...),
			outcome:    buildYieldsNothing,
		}
		refuse := func(err error) int {
			if refusal, isModel := modelRefusal(err, use); isModel {
				return refuseModel(refusal)
			}
			cliErrorf("appliance %q config %s: %v", name, cfgPath, err)
			return exitError
		}
		if err := cfg.Validate(); err != nil {
			return refuse(err)
		}
		cfg.reportOtherModels()
		if arch == "" {
			arch, archConfig = cfg.Image.Arch, cfgPath
		}
		// The appliance's profile is installer-oriented (qemu/hardware/...).
		// The runtime kernel is a single global profile (runtime), so only the
		// installer target takes the profile of the appliance or its model; a
		// runtime build with an appliance name must not pick up the installer
		// "qemu" default.
		if target == kernelTargetInstaller && profile == "" {
			profile, err = cfg.installerKernelProfile()
			if err != nil {
				return refuse(err)
			}
		}
	}
	if arch == "" {
		arch = kernelbuilder.HostArch()
	}
	if profile == "" {
		profile = td.defaultProfile
	}

	if !slices.Contains(kernelbuilder.SupportedArches(), arch) {
		host := kernelbuilder.HostArch()
		cliErrorf("%s\n"+kernelbuilder.HostDriver+" appliance kernel --target %s --arch %s", unsupportedArch("--arch", arch, "build this host's arch instead:"), target, host)
		return exitError
	}
	if err := validateKernelProfileName(profile); err != nil {
		cliErrorf("%v", err)
		return exitError
	}
	if builder != "" && builder != builderDocker && builder != builderQEMU {
		cliErrorf("builder %q must be docker or qemu", builder)
		return exitError
	}
	if err := validateKernelVersionString(*versionFlag); err != nil {
		cliErrorf("%v", err)
		return exitError
	}
	root, err := os.Getwd()
	if err != nil {
		cliErrorf("resolve kernel source root: %v", err)
		return exitError
	}

	if *printCacheDirFlag {
		dir, err := servedKernelCachePath(root, *versionFlag, arch, profile, builder, target)
		if err != nil {
			cliErrorf("%v", err)
			return exitError
		}
		fmt.Fprintln(os.Stdout, dir) //nolint:errcheck // CLI output
		return exitOK
	}

	if *evictCacheFlag {
		ns := kernelCacheDir
		if td.isTree {
			ns = runtimeKernelCacheDir
		}
		servable, err := servableKernelCachePaths(root, *versionFlag, arch, profile, builder, target)
		if err != nil {
			cliErrorf("%v", err)
			return exitError
		}
		evictKeepN(filepath.Join(resolveCacheDir(), ns), servable...)
		return exitOK
	}

	path, err := resolveKernel(root, *versionFlag, arch, profile, builder, target, jobs)
	if err != nil {
		if foreign, ok := errors.AsType[*foreignInstallerKernelError](err); ok && archConfig != "" {
			err = foreign.forConfig(archConfig)
		}
		cliErrorf("%v", err)
		return exitError
	}
	if td.isTree {
		output, err := kernelOutputPath(root, td.outputDir)
		if err != nil {
			cliErrorf("resolve runtime kernel CLI output: %v", err)
			return exitError
		}
		if err := copyTree(path, output); err != nil {
			cliErrorf("materialize runtime kernel at %s: %v", output, err)
			return exitError
		}
	}

	fmt.Fprintf(os.Stdout, "kernel ready: %s (target=%s, profile=%s, version=%s)\n", path, target, profile, *versionFlag) //nolint:errcheck // CLI output
	return exitOK
}

func resolveKernel(root, version, arch, profile, builder, target, jobs string) (string, error) {
	td, err := kernelTargetFor(target)
	if err != nil {
		return "", err
	}
	resolved, err := resolveKernelProfile(root, td.configDir, profile)
	if err != nil {
		return "", err
	}
	variant, err := kernelCacheVariantFor(root, target, arch, builder, resolved)
	if err != nil {
		return "", err
	}
	if td.isTree {
		return resolveRuntimeKernel(root, version, arch, profile, builder, td, resolved, jobs)
	}
	td.outputDir, err = kernelOutputPath(root, td.outputDir)
	if err != nil {
		return "", err
	}
	return resolveInstallerKernel(root, version, arch, profile, builder, td, resolved, variant, jobs)
}

// servedKernelCachePath answers the cache directory --print-cache-dir prints:
// the entry a resolution with the same flags uses, observed without
// downloading or building. A runtime target with no --builder is served the
// other backend's build of the same inputs when only that one exists
// (runtimeKernelBackends), so it answers the entry publishedRuntimeKernel
// serves, and the entry a build here publishes when none holds a kernel.
// Every other request has one entry, kernelCachePathFor's.
func servedKernelCachePath(root, version, arch, profile, builder, target string) (string, error) {
	td, err := kernelTargetFor(target)
	if err != nil {
		return "", err
	}
	if !td.isTree {
		return kernelCachePathFor(root, version, arch, profile, builder, target)
	}
	entries, err := runtimeKernelCacheEntries(root, version, arch, profile, builder, td)
	if err != nil {
		return "", err
	}
	entry, found, err := publishedRuntimeKernel(entries, td.artifact)
	if err != nil {
		return "", err
	}
	if found {
		return entry, nil
	}
	return entries[0], nil
}

// servableKernelCachePaths answers every cache directory a resolution with the
// same flags may be served from, the entries --evict-cache keeps whatever
// their age: both backends' entries for a runtime target with no --builder
// (runtimeKernelEntries), else the one entry kernelCachePathFor answers.
func servableKernelCachePaths(root, version, arch, profile, builder, target string) ([]string, error) {
	td, err := kernelTargetFor(target)
	if err != nil {
		return nil, err
	}
	if td.isTree {
		return runtimeKernelCacheEntries(root, version, arch, profile, builder, td)
	}
	entry, err := kernelCachePathFor(root, version, arch, profile, builder, target)
	if err != nil {
		return nil, err
	}
	return []string{entry}, nil
}

// runtimeKernelCacheEntries answers runtimeKernelEntries for the runtime target
// td under profile, the entries resolveRuntimeKernel tries in order.
func runtimeKernelCacheEntries(root, version, arch, profile, builder string, td kernelTargetDesc) ([]string, error) {
	resolved, err := resolveKernelProfile(root, td.configDir, profile)
	if err != nil {
		return nil, err
	}
	return runtimeKernelEntries(root, version, arch, builder, resolved)
}

// kernelCachePathFor returns the durable cache directory a build with the same
// identity resolveKernel uses publishes. It observes the cache namespace
// without downloading or building. Runtime targets return the tree directory;
// installer targets return the directory containing Image. builder is the
// --builder value, empty for the backend a build here would choose
// (kernelbuilder.PreferredBackend). A runtime lookup with no builder may be
// served another entry: servedKernelCachePath answers that one.
func kernelCachePathFor(root, version, arch, profile, builder, target string) (string, error) {
	td, err := kernelTargetFor(target)
	if err != nil {
		return "", err
	}
	resolved, err := resolveKernelProfile(root, td.configDir, profile)
	if err != nil {
		return "", err
	}
	variant, err := kernelCacheVariantFor(root, target, arch, builder, resolved)
	if err != nil {
		return "", err
	}
	if td.isTree {
		return filepath.Abs(kernelTreeCachePath(version, variant))
	}
	return filepath.Abs(filepath.Dir(kernelCachePath(version, variant)))
}

// kernelOutputPath keeps implicit outputs source-root-relative and the existing
// internal test override invocation-relative. It declares no new CLI option.
func kernelOutputPath(root, output string) (string, error) {
	if filepath.IsAbs(output) {
		return output, nil
	}
	if os.Getenv(kernelTestOutputDirEnv) != "" {
		return filepath.Abs(output)
	}
	return filepath.Join(root, output), nil
}

// installerKernelVariantFile records the installer arch, profile, version, and
// backend. installerKernelBuildMatches in cmd_iso.go reads it before accepting
// build/kernel/Image as an ISO input.
const installerKernelVariantFile = ".variant"

func invalidateInstallerKernelVariant(outputDir string) error {
	path := filepath.Join(outputDir, installerKernelVariantFile)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale build record %s: %w", path, err)
	}
	return nil
}

func resolveInstallerKernel(root, version, arch, profile, builder string, td kernelTargetDesc, resolved kernelProfileResolution, variant, jobs string) (string, error) {
	cached := kernelCachePath(version, variant)
	toolsDst := filepath.Join(td.outputDir, td.artifact)
	// Before any path below replaces the image, so no branch can leave an old
	// arch/profile record beside new bytes.
	if err := invalidateInstallerKernelVariant(td.outputDir); err != nil {
		return "", err
	}

	if _, err := os.Stat(cached); err == nil {
		if cpErr := copyToToolsPath(cached, toolsDst); cpErr != nil {
			fmt.Fprintf(os.Stdout, "warning: copy to %s: %v\n", toolsDst, cpErr) //nolint:errcheck // CLI warning
		}
		return cached, nil
	}

	if td.allowDownload {
		if baseURL := env.Get(kernelURLKey); baseURL != "" {
			var tb textbuf.Buffer
			artifactURL := tb.Str(baseURL).Byte('/').Str(version).Byte('-').Str(arch).Byte('-').Str(profile).Byte('/').Str(td.artifact).String()
			checksumURL := tb.Reset().Str(artifactURL).Str(checksumSuffix).String()
			downloadErr := downloadAndVerify(artifactURL, checksumURL, cached)
			if downloadErr == nil {
				if cpErr := copyToToolsPath(cached, toolsDst); cpErr != nil {
					fmt.Fprintf(os.Stdout, "warning: copy to %s: %v\n", toolsDst, cpErr) //nolint:errcheck // CLI warning
				}
				return cached, nil
			}
			fmt.Fprintf(os.Stdout, "warning: download from %s failed: %v; falling back to local build\n", baseURL, downloadErr) //nolint:errcheck // CLI warning
		}
	}

	if err := kernelbuilder.CheckArch(arch); err != nil {
		return "", &foreignInstallerKernelError{version: version, arch: arch, profile: profile, cause: err}
	}
	if err := buildKernelArtifact(root, version, arch, profile, builder, td, jobs); err != nil {
		return "", err
	}

	builtKernel := filepath.Join(td.outputDir, td.artifact)
	if _, err := os.Stat(builtKernel); err != nil {
		return "", fmt.Errorf("kernel not produced at %s", builtKernel)
	}
	if err := enforceKernelRequirements(resolved, filepath.Join(td.outputDir, "config"), td.floor); err != nil {
		return "", err
	}
	if err := copyToToolsPath(builtKernel, cached); err != nil {
		return "", err
	}
	if err := copyToToolsPath(cached, toolsDst); err != nil {
		fmt.Fprintf(os.Stdout, "warning: copy to %s: %v\n", toolsDst, err) //nolint:errcheck // CLI warning
	}
	return cached, nil
}

// resolveRuntimeKernel answers the runtime kernel cache entry, building it on a
// miss. Only an explicit build reaches it (ze appliance kernel, ze appliance
// build, ./le build gokrazy, ./le setup docker host build); a test, a record
// run or a lab reads the cache through CachedRuntimeKernelTree, which never
// builds. The build runs under the key's lock and is published by one rename
// (publishRuntimeKernel), so concurrent runs build the key once and no failure
// leaves a partial entry. With no builder requested, the other backend's entry
// of the same inputs serves too, so a kernel either backend built is never
// built again (runtimeKernelBackends); the build on a miss uses the preferred
// backend and publishes its entry.
func resolveRuntimeKernel(root, version, arch, profile, builder string, td kernelTargetDesc, resolved kernelProfileResolution, jobs string) (string, error) {
	if err := enforceReserveMemKernelFloor(version); err != nil {
		return "", err
	}
	entries, err := runtimeKernelEntries(root, version, arch, builder, resolved)
	if err != nil {
		return "", err
	}
	entry, found, err := publishedRuntimeKernel(entries, td.artifact)
	if err != nil {
		return "", err
	}
	if found {
		return entry, nil
	}
	cachedDir := entries[0]
	// A cold foreign-arch entry cannot be built here, before any output exists.
	if arch != kernelbuilder.HostArch() {
		return "", &foreignArchKernelError{version: version, arch: arch, cachedDir: cachedDir}
	}
	path, err := publishRuntimeKernel(cachedDir, runtimeKernelBuild{
		artifact: td.artifact,
		build: func(staging string) error {
			td.outputDir = staging
			return buildKernelArtifact(root, version, arch, profile, builder, td, jobs)
		},
		validate: func(staging string) error {
			return validateRuntimeKernelTree(staging, td, resolved)
		},
	})
	if err != nil {
		return "", fmt.Errorf("runtime kernel %s for %s is not in the cache at %s, and building it failed: %w\n"+
			"build it once, with network access, on this host:\n"+kernelbuilder.HostDriver+" appliance kernel --target runtime --arch %s",
			version, arch, cachedDir, err, arch)
	}
	return path, nil
}

// validateRuntimeKernelTree checks a staged runtime kernel tree before it is
// published: the kernel, its modules, the requirements of its profile, and
// that every built release directory ends with kernelrelease.Suffix.
func validateRuntimeKernelTree(staging string, td kernelTargetDesc, resolved kernelProfileResolution) error {
	builtKernel := filepath.Join(staging, td.artifact)
	if _, err := os.Stat(builtKernel); err != nil {
		return fmt.Errorf("runtime kernel not produced at %s: %w", builtKernel, err)
	}
	modulesDir := filepath.Join(staging, "lib", "modules")
	if _, err := os.Stat(modulesDir); err != nil {
		return fmt.Errorf("runtime kernel modules not produced at %s: %w", modulesDir, err)
	}
	if err := enforceKernelRequirements(resolved, filepath.Join(staging, "config"), td.floor); err != nil {
		return err
	}
	return validateRuntimeKernelRelease(modulesDir)
}

// validateRuntimeKernelRelease refuses a runtime kernel tree unless
// staging/lib/modules contains at least one release directory and every
// release directory name ends with kernelrelease.Suffix.
func validateRuntimeKernelRelease(modulesDir string) error {
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return fmt.Errorf("read runtime kernel modules directory %s: %w", modulesDir, err)
	}
	releases := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		releases++
		name := entry.Name()
		if !kernelrelease.IsZe(name) {
			return fmt.Errorf("runtime kernel release %q in %s does not end with %q; set CONFIG_LOCALVERSION=%q in deploy/kernel/runtime/runtime.config and rebuild",
				name, modulesDir, kernelrelease.Suffix, kernelrelease.Suffix)
		}
	}
	if releases == 0 {
		return fmt.Errorf("runtime kernel modules directory %s holds no release directory ending with %q; set CONFIG_LOCALVERSION=%q in deploy/kernel/runtime/runtime.config and rebuild",
			modulesDir, kernelrelease.Suffix, kernelrelease.Suffix)
	}
	return nil
}

// foreignInstallerKernelError refuses an installer kernel this host cannot
// build and the cache does not hold. cause is kernelbuilder.CheckArch's refusal,
// which offers this host's arch and answers a request that typed its arch.
type foreignInstallerKernelError struct {
	version, arch, profile string
	cause                  error
}

func (e *foreignInstallerKernelError) Error() string { return e.cause.Error() }

func (e *foreignInstallerKernelError) Unwrap() error { return e.cause }

// forConfig answers the refusal for an appliance whose config file, configPath,
// sets the arch. A kernel of this host's arch is no use to it. The command names
// no appliance, because the other host does not hold this one.
func (e *foreignInstallerKernelError) forConfig(configPath string) error {
	var tb textbuf.Buffer
	tb.Str("kernel for ").Str(e.arch).Str(" cannot be built here: the host is ").Str(kernelbuilder.HostArch()).
		Str(", and Ze builds every kernel on a host of its own arch, with no CPU emulation; ").
		Str(configPath).Str(" sets ").Str(fieldImageArch).Str(" to ").Quoted(e.arch).
		Str(". Run this on an ").Str(e.arch).Str(" host, from the top of its Ze source tree, then copy the kernel file it reports to this host for `iso --kernel`:\n").
		Str(kernelbuilder.HostDriver).Str(" appliance kernel --arch ").Str(e.arch).Str(" --profile ").Str(e.profile)
	if e.version != defaultKernelVersion {
		tb.Str(" --version ").Str(e.version)
	}
	return errors.New(tb.String())
}

// foreignArchKernelError refuses a runtime kernel this host cannot build: the
// cache holds no entry for arch, and Ze builds every kernel on a host of its own
// arch (AC-13). unsupported marks an arch Ze builds no kernel for on any host,
// whose fix can only be this host's arch; only `./le build gokrazy` meets it,
// since its GOARCH reaches runtimeKernelReachable unchecked, while runKernel
// and applianceConfig.Validate refuse such an arch first (unsupportedArch).
// Error answers the fix for a bare kernel request; forInstance answers it for
// an image build, naming the instance file and the build command, and forModel
// for the image build of an appliance that names a hardware model.
type foreignArchKernelError struct {
	version, arch, cachedDir string
	unsupported              bool
}

func (e *foreignArchKernelError) refusal(fix string) string {
	var tb textbuf.Buffer
	tb.Str("runtime kernel ").Str(e.version).Str(" for ").Str(e.arch)
	if e.unsupported {
		return tb.Str(" cannot be built on any host: Ze builds kernels for ").
			Str(strings.Join(kernelbuilder.SupportedArches(), " and ")).
			Str(" only, each on a host of its own arch; ").Str(fix).String()
	}
	return tb.Str(" is not in the cache at ").Str(e.cachedDir).
		Str(", and this ").Str(kernelbuilder.HostArch()).
		Str(" host cannot build it: Ze builds every kernel on a host of its own arch, with no CPU emulation; ").
		Str(fix).String()
}

func (e *foreignArchKernelError) Error() string {
	return e.refusal("run this on an " + e.arch + " host, which builds it into that host's cache:\n" + kernelbuilder.HostDriver + " appliance kernel --target runtime --arch " + e.arch)
}

// forInstance answers the refusal for the image build of appliance name in
// dir. A kernel built on another host fills that host's cache, never this one,
// so the moves that work are building the image there, or building an image
// of this host's arch here; both end in the same command.
func (e *foreignArchKernelError) forInstance(dir, name string) error {
	host := kernelbuilder.HostArch()
	return errors.New(e.refusal("build the image on an " + e.arch + " host, or set \"image\": {\"arch\": \"" + host +
		"\"} in " + ConfigPath(dir, name) + " to build an " + host + " image here; then run:\n" + kernelbuilder.HostDriver + " appliance --dir " + shellArg(dir) + " build " + shellArg(name)))
}

// forModel is forInstance for an appliance whose config, cfg, names a hardware
// model. The model fixes the architecture, so Validate would refuse the config
// with this host's: building the image on the other host is the one move that
// works. That host does not hold the appliance, so the commands take it there,
// and name no base directory of this host.
func (e *foreignArchKernelError) forModel(dir, name string, cfg *applianceConfig) error {
	archive := shellArg(name + ".ze.enc")
	var fix textbuf.Buffer
	fix.Str("hardware model ").Str(cfg.Image.Model).Str(" is an ").Str(e.arch).Str(" box, so build the image on an ").Str(e.arch).
		Str(" host. Export the appliance here, into the current directory:\n").
		Str(kernelbuilder.HostDriver).Str(" appliance --dir ").Str(shellArg(dir)).Str(" export ").Str(shellArg(name)).
		Str("\nCopy ").Str(archive).Str(" to the top of the same Ze source tree on that host.")
	// The archive holds the appliance directory alone.
	if cfg.ConfigBase != "" && !filepath.IsLocal(cfg.ConfigBase) {
		fix.Str(" The export leaves out the config-base file ").Str(cfg.ConfigBase).Str(": copy it to the same place there.")
	}
	fix.Str(" Then run there, with that host's own --dir after `appliance` if it does not use the default:\n").
		Str(kernelbuilder.HostDriver).Str(" appliance import ").Str(archive).Byte('\n').
		Str(kernelbuilder.HostDriver).Str(" appliance build ").Str(shellArg(name))
	return errors.New(e.refusal(fix.String()))
}

// forImage answers the refusal for an image build whose command for an arch
// is imageBuild(arch). The kernel cannot be built here, so the moves that work
// are building the image on an e.arch host, or building this host's arch here.
func (e *foreignArchKernelError) forImage(imageBuild func(arch string) string) error {
	host := kernelbuilder.HostArch()
	if e.unsupported {
		return errors.New(e.refusal("build an " + host + " image here:\n" + imageBuild(host)))
	}
	return errors.New(e.refusal("build the image on an " + e.arch + " host:\n" + imageBuild(e.arch) +
		"\nor build an " + host + " image here:\n" + imageBuild(host)))
}

// forGokrazy answers the refusal for `./le build gokrazy` run with args, whose
// GOARCH asked for e.arch. The kernel cannot be built here, so the moves that
// work are building on an e.arch host, or building this host's arch here.
func (e *foreignArchKernelError) forGokrazy(args []string) error {
	host := kernelbuilder.HostArch()
	quoted := make([]string, len(args))
	for index, arg := range args {
		quoted[index] = shellArg(arg)
	}
	if e.unsupported {
		return errors.New(e.refusal("GOARCH=" + e.arch + " asks for an " + e.arch + " image; build an " + host +
			" image here:\nGOARCH=" + host + " ./le build gokrazy " + strings.Join(quoted, " ")))
	}
	return errors.New(e.refusal("GOARCH=" + e.arch + " asks for an " + e.arch + " image: build it on an " + e.arch +
		" host, or build an " + host + " image here:\nGOARCH=" + host + " ./le build gokrazy " + strings.Join(quoted, " ")))
}

// shellArg answers value as one shell word: unchanged when it holds only
// characters no shell treats specially, else single-quoted.
func shellArg(value string) string {
	if value != "" && strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-=:,+@") == "" {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// unsupportedArch answers the refusal of arch, an architecture Ze builds no
// kernel for on any host, named as the operator gave it (what: a flag or a
// config field), with the arches Ze does build and fix, which the caller ends
// with its command on a line of its own.
func unsupportedArch(what, arch, fix string) string {
	return what + " " + strconv.Quote(arch) + " names an architecture Ze builds no kernel for: Ze builds kernels for " +
		strings.Join(kernelbuilder.SupportedArches(), " and ") + " only, each on a host of its own arch; " + fix
}

// runtimeKernelReachable answers the refusal an image build of arch would meet
// at the runtime kernel, before anything long starts: nil when this host can
// build arch, or when the cache already holds its kernel. An arch Ze builds no
// kernel for is refused first, so the fix never sends the operator to a host
// that cannot build it either.
//
// The cache is asked with no backend requested, so either backend's entry of
// the current inputs counts, the preferred one first (runtimeKernelBackends,
// docs/architecture/appliance/build-artifacts.md).
func runtimeKernelReachable(root, arch string) error {
	if !kernelbuilder.ArchSupported(arch) {
		return &foreignArchKernelError{version: defaultKernelVersion, arch: arch, unsupported: true}
	}
	if arch == kernelbuilder.HostArch() {
		return nil
	}
	entries, err := defaultRuntimeKernelEntries(root, arch)
	if err != nil {
		return err
	}
	_, found, err := publishedRuntimeKernel(entries, runtimeKernelArtifact)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	return &foreignArchKernelError{version: defaultKernelVersion, arch: arch, cachedDir: entries[0]}
}

// buildKernelArtifact resolves the firmware directory then invokes the native driver.
func buildKernelArtifact(root, version, arch, profile, builder string, td kernelTargetDesc, jobs string) error {
	// The arch is refused before the firmware download, which a build this
	// host cannot run would only waste.
	if err := kernelbuilder.CheckArch(arch); err != nil {
		return err
	}
	fwDir, err := ensureFirmware(profile)
	if err != nil {
		return err
	}
	if fwDir != "" {
		absFW, absErr := filepath.Abs(fwDir)
		if absErr != nil {
			return fmt.Errorf("resolve firmware directory: %w", absErr)
		}
		fwDir = absFW
	}
	fmt.Fprintf(os.Stdout, "building %s kernel via Go...\n", td.name) //nolint:errcheck // CLI output
	return kernelBuildFn(kernelBuildSpec{
		root:     root,
		version:  version,
		arch:     arch,
		profile:  profile,
		builder:  builder,
		target:   td.name,
		srcDir:   td.configDir,
		outDir:   td.outputDir,
		patches:  td.patchesDir,
		firmware: fwDir,
		jobs:     jobs,
	})
}

// kernelBuildSpec is the request handed to the native kernel builder.
type kernelBuildSpec struct {
	root     string
	version  string
	arch     string
	profile  string
	builder  string
	target   string
	srcDir   string
	outDir   string
	patches  string
	firmware string
	jobs     string
}

func defaultKernelBuild(spec kernelBuildSpec) error {
	if err := os.MkdirAll(spec.outDir, cacheDirPerm); err != nil { //nolint:gosec // G301: public kernel build outputs use 0755 directories; only the owner can write.
		return fmt.Errorf("create output directory: %w", err)
	}
	resolved, err := resolveKernelProfile(spec.root, spec.srcDir, spec.profile)
	if err != nil {
		return err
	}
	fragments, err := kernelRelativePaths(spec.root, resolved.Fragments)
	if err != nil {
		return err
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// kernelBuildTimeout is Ze's limit on one kernel build, so it goes in as
	// that (WithBuildLimit): a build that runs out of it names the limit.
	buildCtx, cancel := kernelbuilder.WithBuildLimit(signalCtx, kernelBuildTimeout)
	defer cancel()
	// The builder directory, the common directory and the modules switch are
	// left to the builder (kernelbuilder.normalizeRequest): they decide the
	// kernel's bytes, so they are declared where the cache key hashes them.
	return nativeKernelBuildFn(buildCtx, kernelbuilder.Request{
		Root:        spec.root,
		Version:     spec.version,
		Arch:        spec.arch,
		Profile:     spec.profile,
		Builder:     spec.builder,
		Target:      spec.target,
		SourceDir:   spec.srcDir,
		OutputDir:   spec.outDir,
		PatchesDir:  spec.patches,
		FirmwareDir: spec.firmware,
		Jobs:        spec.jobs,
		Fragments:   fragments,
		Stdout:      os.Stdout,
		Stderr:      os.Stdout,
	})
}

// ensureFirmware fills the firmware cache with the blobs the hardware-kms
// profile compiles into the kernel (kernelbuilder.HardwareKMSFirmware) and
// answers its directory, or "" for a profile that compiles in none.
func ensureFirmware(profile string) (string, error) {
	if profile != hardwareKMSProfile {
		return "", nil
	}
	fwDir := filepath.Join(resolveCacheDir(), firmwareCacheDir)
	for _, blob := range kernelbuilder.HardwareKMSFirmware() {
		if err := ensureFirmwareBlob(fwDir, blob); err != nil {
			return "", err
		}
	}
	return fwDir, nil
}

// ensureFirmwareBlob uses the cached copy of blob once its SHA-256 matches the
// pin, refuses a cached copy that differs, and fetches a missing one at its
// pinned commit. A refused copy is left where it is: it is the evidence of
// what changed it, and its rm is in the refusal.
func ensureFirmwareBlob(fwDir string, blob kernelbuilder.FirmwareBlob) error {
	dest := filepath.Join(fwDir, filepath.FromSlash(blob.Path))
	got, err := kernelbuilder.FileSHA256(dest)
	if errors.Is(err, fs.ErrNotExist) {
		if err := downloadFirmwareBlob(blob.URL(), dest, blob); err != nil {
			return fmt.Errorf("download firmware %s: %w", blob.Path, err)
		}
		var line textbuf.Buffer
		line.Str("  firmware: ").Str(blob.Path).Str(" at linux-firmware ").Str(blob.Commit).Byte('\n').StdOut() //nolint:errcheck // CLI output
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot read cached firmware %s (%w), so it cannot be checked against its pin; "+
			"make it readable, or remove it and the next build fetches the pinned blob:\nrm -r %s",
			dest, err, shellArg(dest))
	}
	if got != blob.SHA256 {
		return fmt.Errorf("cached firmware %s has SHA-256 %s, not the %s Ze pins for %s at linux-firmware commit %s: "+
			"it changed after it was cached, or was fetched from another commit, and the build would compile it into the kernel. "+
			"Remove it, and the next build fetches the pinned blob:\nrm %s",
			dest, got, blob.SHA256, blob.Path, blob.Commit, shellArg(dest))
	}
	return nil
}

// downloadFirmwareBlob fetches rawURL to destPath through a temporary file in
// the same directory, and moves it into place only when its SHA-256 is blob's
// pin, so a failed or refused download leaves nothing in the cache. rawURL is
// blob.URL() in a build; a test points it at its own server.
func downloadFirmwareBlob(rawURL, destPath string, blob kernelbuilder.FirmwareBlob) error {
	if err := os.MkdirAll(filepath.Dir(destPath), cacheDirPerm); err != nil { //nolint:gosec // G301: public firmware blobs use 0755 directories; only the owner can write.
		return fmt.Errorf("create firmware directory: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody) //nolint:gosec // URL from constant
	if err != nil {
		return err
	}
	tr := network.CloneDefaultHTTPTransport()
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	resp, err := client.Do(req) //nolint:bodyclose // closed below
	if err != nil {
		return firmwareDownloadFailed(ctx, rawURL, destPath, err)
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".fw-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		os.Remove(tmpPath) //nolint:errcheck // cleanup
	}()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hash), resp.Body); err != nil {
		tmp.Close() //nolint:errcheck // cleanup
		return firmwareDownloadFailed(ctx, rawURL, destPath, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != blob.SHA256 {
		return fmt.Errorf("%s served %s with SHA-256 %s, not the %s Ze pins for it at linux-firmware commit %s, so it was not cached: "+
			"the file at a fixed commit never changes, so something between this host and the server changed it. "+
			"Fetch it by hand and compare the digest:\ncurl -fL %s | sha256sum",
			rawURL, blob.Path, got, blob.SHA256, blob.Commit, shellArg(rawURL))
	}
	return os.Rename(tmpPath, destPath)
}

// firmwareDownloadFailed names a firmware download that failed or ran out of
// downloadTimeout, with the fetch to run by hand: net/http's own error is a
// URL and "context deadline exceeded" at best. ensureFirmware uses a blob
// already at destPath once its SHA-256 matches the pin, so one fetched there
// by hand is the next build's, and one from another commit is refused. The
// fetch goes to a .part file first, so a curl cut short leaves no partial blob.
func firmwareDownloadFailed(ctx context.Context, rawURL, destPath string, err error) error {
	var fetch textbuf.Buffer
	fetch.Str("curl -fL -o ").Str(shellArg(destPath + ".part")).Byte(' ').Str(shellArg(rawURL)).
		Str(" && mv ").Str(shellArg(destPath + ".part")).Byte(' ').Str(shellArg(destPath))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the download did not finish within the %s limit Ze gives one firmware download (%w); "+
			"check that this host reaches %s, or fetch it by hand to where the build looks for it:\n%s",
			kernelbuilder.LimitWords(downloadTimeout), ctx.Err(), rawURL, fetch.String())
	}
	return fmt.Errorf("the download from %s failed (%w); check that this host reaches it, "+
		"or fetch it by hand to where the build looks for it:\n%s", rawURL, err, fetch.String())
}

// cliErrorf writes a refusal to stderr, where a CLI error belongs
// (ai/rules/cli.md), so stdout carries only the command's answer.
func cliErrorf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: %s\n", fmt.Sprintf(format, args...)) //nolint:errcheck // CLI output
}
