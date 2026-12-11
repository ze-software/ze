// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module readiness doctor check
// Overview: kernelcap.go -- Capability enrolment and four-caller verdict
// Related: modules.go -- BuiltinModules, DepModules, ReadKernelRelease, CheckModulesDisabled, InspectModprobePath
// Related: vendor.go -- VendorFamily, DetectVendor, static package-manager fix commands
// Related: register_doctor_codes.go -- doctor-kernel-module-* codes and check registration
//
// Implements the `kernel-module-loader` post-config doctor check (registered from
// register_doctor_codes.go). On a vendor Linux kernel (a release not ending in
// "-ze") with at least one in-use SourceModules capability, it reports kernel
// identity, distribution family, modprobe path, and per-module readiness state
// (built-in, loaded, loadable, or not-shipped) using only procfs, os-release,
// and /lib/modules/<release>/modules.{builtin,dep}. Zero external binaries are
// executed (TestCapabilityProbeExecsNoBinary).

package kernelcap

import (
	"os"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	kernelModulesCheckName  = "kernel-module-loader"
	kernelModulesCheckOrder = 730
	kernelModulesComponent  = "kernelcap"

	fixDoctorJSON        = "ze doctor '|' json"
	fixDoctorModulesLoad = "sudo ze kernel module load"

	labelUnavailable = "unavailable"
)

// ModuleReadiness classifies one required kernel module's state on a vendor
// Linux kernel during `ze doctor`.
//
// Zero is ReadinessUnspecified so an uninitialized value never reads as a
// present or missing module.
type ModuleReadiness uint8

const (
	// ReadinessUnspecified is the zero value.
	ReadinessUnspecified ModuleReadiness = iota
	// ReadinessLoaded means the module is currently listed in /proc/modules.
	ReadinessLoaded
	// ReadinessBuiltIn means the module is listed in modules.builtin.
	ReadinessBuiltIn
	// ReadinessLoadable means the module is listed in modules.dep and can be loaded by modprobe.
	ReadinessLoadable
	// ReadinessNotShipped means the module is absent from /proc/modules, modules.builtin, and modules.dep.
	ReadinessNotShipped
)

// String returns the human-readable spelling of r.
func (r ModuleReadiness) String() string {
	switch r {
	case ReadinessUnspecified:
		return unspecifiedLabel
	case ReadinessLoaded:
		return "loaded"
	case ReadinessBuiltIn:
		return "built-in"
	case ReadinessLoadable:
		return "loadable"
	case ReadinessNotShipped:
		return "not-shipped"
	default:
		panic("BUG: invalid kernel module readiness state")
	}
}

type doctorModulesDeps struct {
	readRelease          func() (string, error)
	detectVendor         func() (VendorFamily, string)
	inspectModprobe      func() (string, string, bool)
	checkModulesDisabled func() (LoadPrecondition, string)
	loadedModules        func() map[string]bool
	builtinModules       func(release string) map[string]bool
	depModules           func(release string) map[string]bool
}

var kernelModulesCheck = diagnostic.DoctorCheck{
	Name:         kernelModulesCheckName,
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        kernelModulesCheckOrder,
	Component:    kernelModulesComponent,
	Dependencies: []string{"config-tree", "kernel"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes: []string{
		CodeDoctorKernelModuleStatus,
		CodeDoctorKernelModuleNotShipped,
		CodeDoctorKernelModuleLoaderMissing,
		CodeDoctorKernelModulesDisabled,
		CodeDoctorKernelUnrecognisedDistribution,
	},
	Check: checkKernelModules,
}

func defaultDoctorModulesDeps() doctorModulesDeps {
	return doctorModulesDeps{
		readRelease:          ReadKernelRelease,
		detectVendor:         func() (VendorFamily, string) { return DetectVendor() },
		inspectModprobe:      InspectModprobePath,
		checkModulesDisabled: CheckModulesDisabled,
		loadedModules:        readLoadedModulesForDoctor,
		builtinModules:       BuiltinModules,
		depModules:           DepModules,
	}
}

func readLoadedModulesForDoctor() map[string]bool {
	if loaded := loadedModulesForRender(); loaded != nil {
		return loaded
	}
	data, err := os.ReadFile(ProcPath("modules")) //nolint:gosec // procfs path built by ProcPath
	// refuse-by-default: guards evaluateKernelModules -- nil distinguishes an unreadable /proc/modules from an empty set so evaluateKernelModules still classifies modules via modules.builtin and modules.dep
	if err != nil {
		return nil
	}
	return ParseLoadedModules(data)
}

func checkKernelModules(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards kernelModulesCheck -- DoctorPhasePostConfig supplies *config.Tree; a non-*Tree context carries no parsed config
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	return evaluateKernelModules(tree, defaultDoctorModulesDeps())
}

func evaluateKernelModules(tree *config.Tree, deps doctorModulesDeps) []diagnostic.Diagnostic {
	if tree == nil {
		return nil
	}
	release, err := deps.readRelease()
	// refuse-by-default: guards kernelModulesCheck -- kernelModulesCheck runs on DoctorPlatformAny and skips non-Linux or unreadable procfs where /proc/sys/kernel/osrelease is absent
	if err != nil {
		return nil
	}
	identity := kernelrelease.Classify(release)
	if identity != kernelrelease.IdentityVendor {
		return nil
	}

	inUse := inUseModuleCapabilities(tree)
	if len(inUse) == 0 {
		return nil
	}

	family, vendorID := deps.detectVendor()
	modprobePath, modprobeReason, modprobeOK := deps.inspectModprobe()
	modprobeDisplay := modprobePath
	if modprobeDisplay == "" {
		modprobeDisplay = labelUnavailable
	}

	loaded := deps.loadedModules()
	builtin := deps.builtinModules(release)
	dep := deps.depModules(release)

	var diags []diagnostic.Diagnostic
	diags = append(diags, hostKernelModulesSummaryDiag(identity, release, family, modprobeDisplay))

	if family == FamilyUnrecognised {
		diags = append(diags, unrecognisedDistributionDiag(release, vendorID, modprobeDisplay))
	}

	seenLoadable := make(map[string]bool)
	var loadable []string

	for i := range inUse {
		capEntry := &inUse[i]
		for _, mod := range capEntry.Modules {
			state := classifyModuleReadiness(mod, loaded, builtin, dep)
			if state == ReadinessLoadable {
				norm := NormalizeModuleName(mod)
				if !seenLoadable[norm] {
					seenLoadable[norm] = true
					loadable = append(loadable, mod)
				}
			}
			diags = append(diags, moduleReadinessDiag(capEntry, mod, state, identity, release, family, modprobeDisplay))
		}
	}

	if len(loadable) > 0 {
		if precond, _ := deps.checkModulesDisabled(); precond == PreconditionModulesDisabled {
			diags = append(diags, modulesDisabledDoctorDiag(release, family, loadable))
		}
		if !modprobeOK {
			diags = append(diags, modprobeMissingDoctorDiag(release, family, modprobePath, modprobeReason, loadable))
		}
	}

	return diags
}

func inUseModuleCapabilities(tree *config.Tree) []Capability {
	caps := Capabilities()
	var inUse []Capability
	for i := range caps {
		if caps[i].ModuleSource != SourceModules {
			continue
		}
		if !caps[i].InUse(tree) {
			continue
		}
		inUse = append(inUse, caps[i])
	}
	return inUse
}

func classifyModuleReadiness(module string, loaded, builtin, dep map[string]bool) ModuleReadiness {
	if ModuleLoaded(loaded, module) {
		return ReadinessLoaded
	}
	if ModuleLoaded(builtin, module) {
		return ReadinessBuiltIn
	}
	if ModuleLoaded(dep, module) {
		return ReadinessLoadable
	}
	return ReadinessNotShipped
}

func hostKernelModulesSummaryDiag(identity kernelrelease.Identity, release string, family VendorFamily, modprobeDisplay string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("vendor kernel modules: kernel-identity=").Str(identity.String()).
		Str(" release=").Str(release).
		Str(" vendor-family=").Str(string(family)).
		Str(" modprobe=").Str(modprobeDisplay)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelModuleStatus,
		Severity: diagnostic.SeverityInfo,
		Message:  tb.String(),
		Fix:      fixDoctorModulesLoad,
	}
}

func unrecognisedDistributionDiag(release, vendorID, modprobeDisplay string) diagnostic.Diagnostic {
	idDisplay := vendorID
	if idDisplay == "" {
		idDisplay = "unknown"
	}
	var tb textbuf.Buffer
	tb.Str("vendor kernel distribution ID ").Str(idDisplay).
		Str(" is not in the recognized distribution families (release=").Str(release).
		Str(", modprobe=").Str(modprobeDisplay).
		Str("); Ze will still attempt modprobe with family-neutral fix commands")
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelUnrecognisedDistribution,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fixDoctorJSON,
	}
}

func moduleReadinessDiag(capability *Capability, module string, state ModuleReadiness, identity kernelrelease.Identity, release string, family VendorFamily, modprobeDisplay string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str(capability.Subsystem).Str(": kernel module ").Str(module).
		Str(" (required by ").Str(capability.ConfigLeaf).
		Str(") is ").Str(state.String()).
		Str(" (kernel-identity=").Str(identity.String()).
		Str(", release=").Str(release).
		Str(", vendor-family=").Str(string(family)).
		Str(", modprobe=").Str(modprobeDisplay).Byte(')')

	switch state {
	case ReadinessNotShipped:
		return diagnostic.Diagnostic{
			Code:     CodeDoctorKernelModuleNotShipped,
			Severity: diagnostic.SeverityError,
			Message:  tb.String(),
			Fix:      family.extraModulesFixForModule(release, module),
		}
	case ReadinessLoadable:
		return diagnostic.Diagnostic{
			Code:     CodeDoctorKernelModuleStatus,
			Severity: diagnostic.SeverityInfo,
			Message:  tb.String(),
			Fix:      fixDoctorModulesLoad,
		}
	case ReadinessLoaded, ReadinessBuiltIn:
		return diagnostic.Diagnostic{
			Code:     CodeDoctorKernelModuleStatus,
			Severity: diagnostic.SeverityInfo,
			Message:  tb.String(),
			Fix:      fixDoctorJSON,
		}
	case ReadinessUnspecified:
		panic("BUG: moduleReadinessDiag called with ReadinessUnspecified")
	default:
		panic("BUG: invalid kernel module readiness state")
	}
}

func modulesDisabledDoctorDiag(release string, family VendorFamily, loadable []string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("kernel module loading is disabled until reboot (/proc/sys/kernel/modules_disabled is 1) on ").
		Str(release).Str(" (vendor-family=").Str(string(family)).
		Str("); loadable modules not yet loaded: ").Join(loadable, ", ")
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelModulesDisabled,
		Severity: diagnostic.SeverityError,
		Message:  tb.String(),
		Fix:      modulesDisabledFix(loadable),
	}
}

func modprobeMissingDoctorDiag(release string, family VendorFamily, modprobePath, reason string, loadable []string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("kernel module loader (modprobe) is unavailable on ").Str(release).
		Str(" (vendor-family=").Str(string(family))
	if modprobePath != "" {
		tb.Str(", modprobe=").Str(modprobePath)
	}
	if reason != "" {
		tb.Str(": ").Str(reason)
	}
	tb.Str("); loadable modules cannot be loaded automatically: ").Join(loadable, ", ")
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelModuleLoaderMissing,
		Severity: diagnostic.SeverityError,
		Message:  tb.String(),
		Fix:      family.KmodInstallCommand(),
	}
}
