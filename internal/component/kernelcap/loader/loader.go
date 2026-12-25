// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader
// Detail: loader_linux.go -- Linux modprobe execution and default host readers
// Detail: loader_other.go -- non-Linux no-op load record
// Detail: vendor.go -- /etc/os-release reading and VendorFamily classification
// Related: ../kernelcap.go -- Capability enrolment and four-caller verdict
// Related: ../load_record.go -- LoadRecord value types and start-record slot
//
// This package is kept separate from internal/component/kernelcap so that
// internal/component/kernelcap/ remains free of os/exec imports
// (TestCapabilityProbeExecsNoBinary).

// Package loader loads kernel modules declared by in-use kernelcap.Capability
// enrolments when Ze runs on a vendor Linux kernel (a release not ending in
// "-ze").
package loader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// modprobeTimeout bounds each individual modprobe execution (R-2).
	modprobeTimeout = 10 * time.Second

	// capSysModuleBit is Linux CAP_SYS_MODULE (16) in /proc/self/status CapEff.
	capSysModuleBit  = 16
	capSysModuleMask = uint64(1) << capSysModuleBit
)

// loaderLog is the subsystem logger for vendor-kernel module loading.
// Controlled by ze.log.kernelcap.loader.
//
//nolint:gochecknoglobals // Package-level lazy logger.
var loaderLog = slogutil.LazyLoggerWithDesc("kernelcap.loader", "Linux kernel module loader")

type modprobeRunner func(ctx context.Context, modprobePath, module string) (stderr string, err error)

type loaderDeps struct {
	runModprobe     modprobeRunner
	osReleasePaths  []string
	selfStatusPath  string
	modulesRootBase string
	loadedModules   func() map[string]bool
	builtinModules  func(release string) map[string]bool
	timeout         time.Duration
}

type neededModule struct {
	name       string
	norm       string
	subsystems []string
	configLeaf string
}

// Load evaluates kernel identity and, on a vendor Linux kernel, loads missing
// modules declared by in-use kernelcap.Capability enrolments without updating
// the process-wide start record. Used by `ze kernel module load` and by
// LoadForStart.
func Load(tree *config.Tree) *kernelcap.LoadRecord {
	return load(tree)
}

// LoadForStart evaluates kernel identity and, on a vendor Linux kernel, loads
// missing modules declared by in-use kernelcap.Capability enrolments before
// kernelcap.Refuse judges them. It publishes the resulting LoadRecord via
// kernelcap.SetStartLoadRecord so Refuse, Evaluate, and doctor can render it.
func LoadForStart(tree *config.Tree) *kernelcap.LoadRecord {
	rec := Load(tree)
	kernelcap.SetStartLoadRecord(rec)
	return rec
}

func loadWithDeps(tree *config.Tree, deps loaderDeps) *kernelcap.LoadRecord {
	// Step 1: Kernel identity from /proc/sys/kernel/osrelease.
	release, err := readKernelRelease()
	if err != nil {
		return &kernelcap.LoadRecord{
			KernelIdentity:     kernelrelease.IdentityUnknown,
			Precondition:       kernelcap.PreconditionIdentityUnknown,
			PreconditionReason: err.Error(),
		}
	}

	identity := kernelrelease.Classify(release)
	switch identity {
	case kernelrelease.IdentityZe:
		return &kernelcap.LoadRecord{
			KernelRelease:  release,
			KernelIdentity: kernelrelease.IdentityZe,
			Precondition:   kernelcap.PreconditionZeKernel,
		}
	case kernelrelease.IdentityUnknown, kernelrelease.IdentityUnspecified:
		return &kernelcap.LoadRecord{
			KernelRelease:      release,
			KernelIdentity:     kernelrelease.IdentityUnknown,
			Precondition:       kernelcap.PreconditionIdentityUnknown,
			PreconditionReason: "kernel release from /proc/sys/kernel/osrelease is empty",
		}
	case kernelrelease.IdentityVendor:
	default:
		panic("BUG: invalid kernel release identity")
	}

	rec := &kernelcap.LoadRecord{
		KernelRelease:  release,
		KernelIdentity: kernelrelease.IdentityVendor,
	}

	// Step 2: Collect needed modules from in-use SourceModules capabilities.
	needed := collectNeededModules(tree)
	if len(needed) == 0 {
		rec.Precondition = kernelcap.PreconditionOK
		return rec
	}

	// Step 3: Detect vendor family (advisory for fix lines; never gates loading).
	family, vendorID := DetectVendor(deps.osReleasePaths...)
	rec.VendorFamily = string(family)
	rec.VendorID = vendorID
	if family == FamilyUnrecognised {
		loaderLog().Warn("unrecognised distribution", //nolint:misspell // spec contract spelling
			"code", kernelcap.CodeDoctorKernelUnrecognisedDistribution,
			"vendor_id", vendorID,
			"kernel_release", release,
		)
	}

	// Step 4: Check preconditions before any exec.
	loaded := readLoadedModulesWithDeps(deps)
	builtin := readBuiltinModulesWithDeps(deps, release)

	if !loadKernelModulesEnabled(tree) {
		rec.Precondition = kernelcap.PreconditionDisabledByConfig
		rec.PreconditionReason = "environment daemon load-kernel-modules (" + kernelcap.EnvKeyLoadKernelModules + ") is false"
		rec.Outcomes = buildNotAttemptedOutcomes(needed, loaded, builtin)
		return rec
	}

	statusPath := resolveSelfStatusPath(deps.selfStatusPath)
	if held, reason := checkCapSysModule(statusPath); !held {
		rec.Precondition = kernelcap.PreconditionNoCapability
		rec.PreconditionReason = reason
		rec.Outcomes = buildNotAttemptedOutcomes(needed, loaded, builtin)
		return rec
	}

	if precond, reason := checkModulesDisabled(); precond != kernelcap.PreconditionOK {
		rec.Precondition = precond
		rec.PreconditionReason = reason
		rec.Outcomes = buildNotAttemptedOutcomes(needed, loaded, builtin)
		return rec
	}

	modRoot := resolveModulesRoot(deps.modulesRootBase, release)
	if reason, ok := checkModulesDir(modRoot); !ok {
		rec.Precondition = kernelcap.PreconditionNoModulesDir
		rec.PreconditionReason = reason
		rec.Outcomes = buildNotAttemptedOutcomes(needed, loaded, builtin)
		return rec
	}

	modprobePath, reason, ok := checkModprobePath()
	rec.ModprobePath = modprobePath
	if !ok {
		rec.Precondition = kernelcap.PreconditionNoModprobe
		rec.PreconditionReason = reason
		rec.Outcomes = buildNotAttemptedOutcomes(needed, loaded, builtin)
		return rec
	}

	// Step 5 & 6: Skip present modules (/proc/modules or modules.builtin) and
	// load each missing module under a bounded timeout.
	timeout := deps.timeout
	if timeout <= 0 {
		timeout = modprobeTimeout
	}

	rec.Precondition = kernelcap.PreconditionOK
	rec.Outcomes = make([]kernelcap.ModuleOutcome, 0, len(needed))
	for i := range needed {
		item := &needed[i]
		if isModulePresent(item.name, loaded, builtin) {
			rec.Outcomes = append(rec.Outcomes, kernelcap.ModuleOutcome{
				Module:     item.name,
				Subsystems: append([]string(nil), item.subsystems...),
				ConfigLeaf: item.configLeaf,
				Status:     kernelcap.ModuleStatusPresent,
			})
			continue
		}
		rec.Outcomes = append(rec.Outcomes, runOneModprobe(deps.runModprobe, modprobePath, item, timeout))
	}
	return rec
}

func runOneModprobe(runner modprobeRunner, modprobePath string, item *neededModule, timeout time.Duration) kernelcap.ModuleOutcome {
	if runner == nil {
		panic("BUG: kernelcap/loader: nil modprobe runner")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	stderr, err := runner(ctx, modprobePath, item.name)
	ctxErr := ctx.Err()
	cancel()

	trimmedStderr := strings.TrimSpace(stderr)
	subsystems := append([]string(nil), item.subsystems...)
	subsystemLabel := strings.Join(subsystems, ",")

	if err == nil {
		loaderLog().Info("kernel module loaded",
			"subsystem", subsystemLabel,
			"module", item.name,
			"config_leaf", item.configLeaf,
		)
		return kernelcap.ModuleOutcome{
			Module:     item.name,
			Subsystems: subsystems,
			ConfigLeaf: item.configLeaf,
			Status:     kernelcap.ModuleStatusLoaded,
		}
	}

	if isDeadlineExceeded(err, ctxErr) {
		timeoutErr := "timed out after " + timeout.String()
		loaderLog().Warn("kernel module load timed out",
			"code", kernelcap.CodeDoctorKernelModuleNotShipped,
			"subsystem", subsystemLabel,
			"module", item.name,
			"config_leaf", item.configLeaf,
			"stderr", trimmedStderr,
			"error", timeoutErr,
		)
		return kernelcap.ModuleOutcome{
			Module:     item.name,
			Subsystems: subsystems,
			ConfigLeaf: item.configLeaf,
			Status:     kernelcap.ModuleStatusTimedOut,
			Stderr:     trimmedStderr,
			Err:        timeoutErr,
		}
	}

	loaderLog().Warn("kernel module load failed",
		"code", kernelcap.CodeDoctorKernelModuleNotShipped,
		"subsystem", subsystemLabel,
		"module", item.name,
		"config_leaf", item.configLeaf,
		"stderr", trimmedStderr,
		"error", err.Error(),
	)
	return kernelcap.ModuleOutcome{
		Module:     item.name,
		Subsystems: subsystems,
		ConfigLeaf: item.configLeaf,
		Status:     kernelcap.ModuleStatusFailed,
		Stderr:     trimmedStderr,
		Err:        err.Error(),
	}
}

func isDeadlineExceeded(err, ctxErr error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return errors.Is(ctxErr, context.DeadlineExceeded)
}

func collectNeededModules(tree *config.Tree) []neededModule {
	if tree == nil {
		return nil
	}
	caps := kernelcap.Capabilities()
	indexByNorm := make(map[string]int)
	var needed []neededModule
	for i := range caps {
		capEntry := &caps[i]
		if capEntry.ModuleSource != kernelcap.SourceModules {
			continue
		}
		if !capEntry.InUse(tree) {
			continue
		}
		for _, mod := range capEntry.Modules {
			norm := kernelcap.NormalizeModuleName(mod)
			if idx, seen := indexByNorm[norm]; seen {
				if !slices.Contains(needed[idx].subsystems, capEntry.Subsystem) {
					needed[idx].subsystems = append(needed[idx].subsystems, capEntry.Subsystem)
				}
				continue
			}
			indexByNorm[norm] = len(needed)
			needed = append(needed, neededModule{
				name:       mod,
				norm:       norm,
				subsystems: []string{capEntry.Subsystem},
				configLeaf: capEntry.ConfigLeaf,
			})
		}
	}
	return needed
}

func loadKernelModulesEnabled(tree *config.Tree) bool {
	// OS environment (or ApplyEnvConfig-plumbed env) takes precedence over the
	// tree leaf, matching ai/rules/config.md.
	if env.Get(kernelcap.EnvKeyLoadKernelModules) != "" {
		return kernelcap.LoadKernelModulesEnabled()
	}
	if tree == nil {
		return true
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return true
	}
	daemonBlock := envBlock.GetContainer("daemon")
	if daemonBlock == nil {
		return true
	}
	raw, ok := daemonBlock.Get("load-kernel-modules")
	// refuse-by-default: guards loadWithDeps -- YANG ze-hub-conf defaults environment daemon load-kernel-modules to true when omitted from config
	if !ok {
		return true
	}
	if raw == "" {
		return true
	}
	enabled, err := config.ParseBoolStrict(raw)
	if err != nil {
		return true
	}
	return enabled
}

func readKernelRelease() (string, error) {
	return kernelcap.ReadKernelRelease()
}

func resolveSelfStatusPath(override string) string {
	if override != "" {
		return override
	}
	if testPath := kernelcap.TestSelfStatusPath(); testPath != "" {
		return testPath
	}
	return kernelcap.ProcPath("self", "status")
}

func resolveModulesRoot(baseOverride, release string) string {
	if baseOverride != "" {
		return filepath.Join(baseOverride, release)
	}
	return kernelcap.ModulesRoot(release)
}

func readLoadedModulesWithDeps(deps loaderDeps) map[string]bool {
	if deps.loadedModules != nil {
		return deps.loadedModules()
	}
	return nil
}

func readBuiltinModulesWithDeps(deps loaderDeps, release string) map[string]bool {
	if deps.builtinModules != nil {
		return deps.builtinModules(release)
	}
	return kernelcap.BuiltinModulesFromRoot(resolveModulesRoot(deps.modulesRootBase, release))
}

func isModulePresent(name string, loaded, builtin map[string]bool) bool {
	if kernelcap.ModuleLoaded(loaded, name) {
		return true
	}
	return kernelcap.ModuleLoaded(builtin, name)
}

func buildNotAttemptedOutcomes(needed []neededModule, loaded, builtin map[string]bool) []kernelcap.ModuleOutcome {
	outcomes := make([]kernelcap.ModuleOutcome, 0, len(needed))
	for i := range needed {
		item := &needed[i]
		status := kernelcap.ModuleStatusNotAttempted
		if isModulePresent(item.name, loaded, builtin) {
			status = kernelcap.ModuleStatusPresent
		}
		outcomes = append(outcomes, kernelcap.ModuleOutcome{
			Module:     item.name,
			Subsystems: append([]string(nil), item.subsystems...),
			ConfigLeaf: item.configLeaf,
			Status:     status,
		})
	}
	return outcomes
}

func checkCapSysModule(statusPath string) (held bool, reason string) {
	data, err := os.ReadFile(statusPath) //nolint:gosec // procfs path from kernelcap.ProcPath or zetest fixture
	if err != nil {
		return false, "cannot read " + statusPath + ": " + err.Error()
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		rest, found := strings.CutPrefix(line, "CapEff:")
		if !found {
			continue
		}
		hexStr := strings.TrimSpace(rest)
		if hexStr == "" {
			return false, "CapEff field in " + statusPath + " is empty"
		}
		mask, parseErr := strconv.ParseUint(hexStr, 16, 64)
		if parseErr != nil {
			return false, "invalid CapEff value in " + statusPath + ": " + parseErr.Error()
		}
		if mask&capSysModuleMask == 0 {
			return false, "process does not hold CAP_SYS_MODULE in CapEff"
		}
		return true, ""
	}
	return false, "CapEff field not found in " + statusPath
}

func checkModulesDisabled() (kernelcap.LoadPrecondition, string) {
	return kernelcap.CheckModulesDisabled()
}

func checkModulesDir(modRoot string) (reason string, ok bool) {
	info, err := os.Stat(modRoot)
	if err != nil {
		return modRoot + ": " + err.Error(), false
	}
	if !info.IsDir() {
		return modRoot + " is not a directory", false
	}
	return "", true
}

func checkModprobePath() (modprobePath, reason string, ok bool) {
	return kernelcap.InspectModprobePath()
}
