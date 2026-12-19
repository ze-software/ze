// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: kernelcap.go -- the enrolment and four-caller verdict
// Related: load_record.go -- LoadRecord value types published by loader
// Related: vendor.go -- VendorFamily static package-manager fix commands
//
// Refusal and warning rendering combining capability probe verdicts with the
// published start-time LoadRecord (or reload context). Pure formatting over
// value types: zero os/exec imports.

package kernelcap

import (
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultCapFix     = "ze doctor kernel-capabilities"
	zeKernelOnlyFix   = "run Ze on Ze's own kernel (-ze)"
	modulesLoadDPath  = "/etc/modules-load.d/ze.conf"
	reloadOtherRemedy = "reload ze once the modules are loaded"
	reloadUnitRemedy  = "sudo systemctl reload ze"
	modprobeCmdPrefix = "sudo modprobe -- "
)

type refusalFailure struct {
	capability *Capability
	diag       diagnostic.Diagnostic
}

func zeKernelRebuildFix() string {
	return "./bin/ze-host appliance kernel --target runtime --arch " + runtime.GOARCH
}

// renderAbsentDiagnostic renders an absent-capability diagnostic, folding in
// the published LoadRecord context (if any) while preserving Degrades warnings
// at SeverityWarning.
func renderAbsentDiagnostic(capability *Capability, result Result, rec *LoadRecord) diagnostic.Diagnostic {
	var text textbuf.Buffer
	text.Str(capability.Subsystem).Str(": the kernel holds no ").Str(capability.Kernel).
		Str(", which ").Str(capability.ConfigLeaf).Str(" requires")
	if result.Reason != nil {
		text.Str(": ").Err(result.Reason)
	}

	// A capability that only degrades its subsystem never refuses: the daemon
	// starts, and the warning says what is lost.
	severity := diagnostic.SeverityError
	if capability.Degrades != "" {
		severity = diagnostic.SeverityWarning
		text.Str("; ze starts, and ").Str(capability.Degrades)
	}

	fix := defaultCapFix
	if rec != nil {
		detail, recFix := renderAbsentLoadContext(capability, rec)
		if detail != "" {
			text.Str("; ").Str(detail)
		}
		if recFix != "" {
			fix = recFix
		}
	}

	return diagnostic.Diagnostic{
		Code:     capability.CodeAbsent,
		Severity: severity,
		Message:  text.String(),
		Fix:      fix,
	}
}

// unconfirmedModuleLoad reports the failed loads without claiming that a
// blocked probe established absence. A positive probe always takes priority.
func unconfirmedModuleLoad(capability *Capability, reason error, rec *LoadRecord) (diagnostic.Diagnostic, bool) {
	var failures []string
	fix := defaultCapFix
	for _, out := range outcomesForCapability(capability, rec) {
		switch out.Status {
		case ModuleStatusFailed, ModuleStatusTimedOut:
			failures = append(failures, formatFailedModuleOutcome(&out, rec.KernelRelease))
		case ModuleStatusNotAttempted:
			failures = append(failures, "could not load module "+out.Module+" ("+rec.Precondition.String()+")")
		case ModuleStatusPresent, ModuleStatusLoaded, ModuleStatusUnspecified:
			continue
		}
		if len(failures) == 1 {
			fix = VendorFamily(rec.VendorFamily).extraModulesFixForModule(rec.KernelRelease, out.Module)
		}
	}
	if len(failures) == 0 {
		return diagnostic.Diagnostic{}, false
	}
	var text textbuf.Buffer
	text.Str(capability.Subsystem).Str(": cannot verify ").Str(capability.Kernel).
		Str(" required by ").Str(capability.ConfigLeaf).Str(": ").Err(reason).
		Str("; ").Join(failures, "; ")
	return diagnostic.Diagnostic{
		Code:     capability.CodeUnknown,
		Severity: diagnostic.SeverityError,
		Message:  text.String(),
		Fix:      fix,
	}, true
}

func renderAbsentLoadContext(capability *Capability, rec *LoadRecord) (detail, fix string) {
	switch rec.KernelIdentity {
	case kernelrelease.IdentityZe:
		var tb textbuf.Buffer
		tb.Str("Ze's kernel builds ").Str(capability.Kernel).Str(" in and this build lacks it")
		return tb.String(), zeKernelRebuildFix()
	case kernelrelease.IdentityVendor:
		return renderVendorAbsentContext(capability, rec)
	case kernelrelease.IdentityUnknown, kernelrelease.IdentityUnspecified:
		return "", ""
	default:
		panic("BUG: invalid kernel release identity in LoadRecord")
	}
}

func renderVendorAbsentContext(capability *Capability, rec *LoadRecord) (detail, fix string) {
	switch capability.ModuleSource {
	case SourceZeKernelOnly:
		var tb textbuf.Buffer
		tb.Str("only Ze's kernel provides ").Str(capability.Kernel).Str(" (no vendor kernel ships it)")
		return tb.String(), zeKernelOnlyFix
	case SourceBuiltIn:
		var tb textbuf.Buffer
		tb.Str(capability.Kernel).Str(" is a built-in kernel option with no loadable module")
		return tb.String(), "run Ze on a kernel built with " + capability.Kernel + "=y or Ze's own kernel (-ze)"
	case SourceModules:
		return renderVendorModulesDetail(capability, rec)
	case SourceUnspecified:
		return "", ""
	default:
		panic("BUG: invalid kernel capability module source")
	}
}

func renderVendorModulesDetail(capability *Capability, rec *LoadRecord) (detail, fix string) {
	family := VendorFamily(rec.VendorFamily)
	missing := missingModulesForCapability(capability, rec)

	switch rec.Precondition {
	case PreconditionOK:
		return renderModuleOutcomesDetail(capability, rec, family)
	case PreconditionNoCapability:
		var tb textbuf.Buffer
		tb.Str("process lacks CAP_SYS_MODULE so Ze did not load ").Join(missing, ", ")
		return tb.String(), privilege.RestartRemedy()
	case PreconditionModulesDisabled:
		var tb textbuf.Buffer
		tb.Str("module loading is disabled on this host until reboot (/proc/sys/kernel/modules_disabled is 1); add ").
			Join(missing, ", ").Str(" to ").Str(modulesLoadDPath)
		return tb.String(), modulesDisabledFix(missing)
	case PreconditionModulesDisabledUnknown:
		var tb textbuf.Buffer
		tb.Str("cannot read /proc/sys/kernel/modules_disabled (").Str(rec.PreconditionReason).
			Str("); Ze did not load ").Join(missing, ", ")
		return tb.String(), privilege.RestartRemedy()
	case PreconditionNoModprobe:
		var tb textbuf.Buffer
		tb.Str("modprobe binary unavailable (").Str(rec.PreconditionReason).
			Str("); Ze did not load ").Join(missing, ", ")
		return tb.String(), family.KmodInstallCommand()
	case PreconditionNoModulesDir:
		var tb textbuf.Buffer
		tb.Str("Ze runs where host modules are not visible (a container; ").
			Str(ModulesRoot(rec.KernelRelease)).Str(" is absent); load on the host: ").
			Str(joinModprobeInline(missing))
		return tb.String(), joinModprobeFix(missing)
	case PreconditionDisabledByConfig:
		var tb textbuf.Buffer
		tb.Str("kernel module loading is disabled by environment daemon load-kernel-modules (").
			Str(EnvKeyLoadKernelModules).Str("); load manually: ").Str(joinModprobeInline(missing))
		return tb.String(), joinModprobeFix(missing)
	case PreconditionZeKernel, PreconditionNotLinux, PreconditionIdentityUnknown, PreconditionUnspecified:
		return "", ""
	default:
		panic("BUG: invalid kernel module load precondition")
	}
}

func renderModuleOutcomesDetail(capability *Capability, rec *LoadRecord, family VendorFamily) (detail, fix string) {
	outcomes := outcomesForCapability(capability, rec)
	var parts []string
	firstFailed := ""
	for i := range outcomes {
		out := &outcomes[i]
		switch out.Status {
		case ModuleStatusFailed, ModuleStatusTimedOut:
			if firstFailed == "" {
				firstFailed = out.Module
			}
			parts = append(parts, formatFailedModuleOutcome(out, rec.KernelRelease))
		case ModuleStatusLoaded:
			var tb textbuf.Buffer
			tb.Str("module ").Str(out.Module).Str(" loaded on ").Str(rec.KernelRelease).
				Str(" but ").Str(capability.Kernel).Str(" remains absent")
			parts = append(parts, tb.String())
		case ModuleStatusPresent:
			var tb textbuf.Buffer
			tb.Str("module ").Str(out.Module).Str(" is already present on ").Str(rec.KernelRelease).
				Str(" but ").Str(capability.Kernel).Str(" remains absent")
			parts = append(parts, tb.String())
		case ModuleStatusNotAttempted:
			var tb textbuf.Buffer
			tb.Str("module ").Str(out.Module).Str(" was not attempted")
			parts = append(parts, tb.String())
		case ModuleStatusUnspecified:
		default:
			panic("BUG: invalid kernel module load status")
		}
	}
	if len(parts) == 0 {
		return "", ""
	}
	targetMod := firstFailed
	if targetMod == "" && len(capability.Modules) > 0 {
		targetMod = capability.Modules[0]
	}
	return strings.Join(parts, "; "), family.extraModulesFixForModule(rec.KernelRelease, targetMod)
}

func formatFailedModuleOutcome(out *ModuleOutcome, release string) string {
	var tb textbuf.Buffer
	tb.Str("module ").Str(out.Module)
	if release != "" {
		tb.Str(" on ").Str(release)
	}
	if out.Status == ModuleStatusTimedOut {
		tb.Str(" timed out")
	} else {
		tb.Str(" failed to load")
	}
	switch {
	case out.Stderr != "" && out.Err != "" && out.Stderr != out.Err:
		tb.Str(": ").Str(out.Err).Str(" (").Str(out.Stderr).Byte(')')
	case out.Stderr != "":
		tb.Str(": ").Str(out.Stderr)
	case out.Err != "":
		tb.Str(": ").Str(out.Err)
	}
	return tb.String()
}

func outcomesForCapability(capability *Capability, rec *LoadRecord) []ModuleOutcome {
	if rec == nil {
		return nil
	}
	if len(rec.Outcomes) == 0 {
		return nil
	}
	if len(capability.Modules) == 0 {
		return nil
	}
	byNorm := make(map[string]ModuleOutcome, len(rec.Outcomes))
	for i := range rec.Outcomes {
		byNorm[NormalizeModuleName(rec.Outcomes[i].Module)] = rec.Outcomes[i]
	}
	matched := make([]ModuleOutcome, 0, len(capability.Modules))
	for _, mod := range capability.Modules {
		if out, ok := byNorm[NormalizeModuleName(mod)]; ok {
			matched = append(matched, out)
		}
	}
	return matched
}

func missingModulesForCapability(capability *Capability, rec *LoadRecord) []string {
	if len(capability.Modules) == 0 {
		return nil
	}
	present := make(map[string]bool)
	if rec != nil {
		for i := range rec.Outcomes {
			if rec.Outcomes[i].Status == ModuleStatusPresent {
				present[NormalizeModuleName(rec.Outcomes[i].Module)] = true
			}
		}
	}
	missing := make([]string, 0, len(capability.Modules))
	for _, mod := range capability.Modules {
		if !present[NormalizeModuleName(mod)] {
			missing = append(missing, mod)
		}
	}
	if len(missing) == 0 {
		return append([]string(nil), capability.Modules...)
	}
	return missing
}

func collectMissingModules(failures []refusalFailure, rec *LoadRecord, forReload bool) []string {
	var loaded map[string]bool
	if forReload {
		loaded = loadedModulesForRender()
	}
	seen := make(map[string]bool)
	var mods []string
	for i := range failures {
		capEntry := failures[i].capability
		if capEntry.ModuleSource != SourceModules {
			continue
		}
		var capMods []string
		if forReload {
			for _, mod := range capEntry.Modules {
				if !ModuleLoaded(loaded, mod) {
					capMods = append(capMods, mod)
				}
			}
			if len(capMods) == 0 {
				capMods = capEntry.Modules
			}
		} else {
			capMods = missingModulesForCapability(capEntry, rec)
		}
		for _, mod := range capMods {
			norm := NormalizeModuleName(mod)
			if seen[norm] {
				continue
			}
			seen[norm] = true
			mods = append(mods, mod)
		}
	}
	return mods
}

func buildRefusalError(failures []refusalFailure, rec *LoadRecord, forReload bool) error {
	var problem textbuf.Buffer
	for i := range failures {
		if i > 0 {
			problem.Str("; ")
		}
		problem.Str(failures[i].diag.Message)
	}

	problemText := problem.String()
	if forReload {
		if err := buildReloadModuleRefusal(problemText, failures, rec); err != nil {
			return err
		}
	}

	why, fix := startRefusalWhyAndFix(failures, rec)
	return opererr.New(problemText, why, fix)
}

func buildReloadModuleRefusal(problem string, failures []refusalFailure, rec *LoadRecord) error {
	if rec != nil && rec.KernelIdentity == kernelrelease.IdentityZe {
		return nil
	}
	missing := collectMissingModules(failures, rec, true)
	if len(missing) == 0 {
		return nil
	}
	var why textbuf.Buffer
	why.Str("the running daemon does not hold CAP_SYS_MODULE to load kernel modules during reload; load the missing modules first:\n").
		Str(modprobeLines(missing))
	fix := privilege.ServiceRemedy(reloadUnitRemedy, reloadOtherRemedy)
	return opererr.New(problem, why.String(), fix)
}

func startRefusalWhyAndFix(failures []refusalFailure, rec *LoadRecord) (why, fix string) {
	if rec != nil {
		if rec.KernelIdentity == kernelrelease.IdentityZe {
			return "Ze's kernel builds required capabilities in and does not load external kernel modules", zeKernelRebuildFix()
		}
		if rec.KernelIdentity == kernelrelease.IdentityVendor {
			if missing := collectMissingModules(failures, rec, false); len(missing) > 0 {
				return vendorStartRefusalWhyAndFix(failures, rec, missing)
			}
			if allZeKernelOnly(failures) {
				return "only Ze's kernel provides these capabilities; no vendor kernel ships them", zeKernelOnlyFix
			}
		}
	}
	return "configured subsystems cannot run without their required kernel capabilities", firstDiagnosticFix(failures)
}

func allZeKernelOnly(failures []refusalFailure) bool {
	if len(failures) == 0 {
		return false
	}
	for i := range failures {
		if failures[i].capability.ModuleSource != SourceZeKernelOnly {
			return false
		}
	}
	return true
}

func vendorStartRefusalWhyAndFix(failures []refusalFailure, rec *LoadRecord, missing []string) (why, fix string) {
	family := VendorFamily(rec.VendorFamily)
	switch rec.Precondition {
	case PreconditionNoCapability:
		var tb textbuf.Buffer
		tb.Str("Ze lacks CAP_SYS_MODULE so it did not run modprobe; load the missing modules first:\n").
			Str(modprobeLines(missing))
		return tb.String(), privilege.RestartRemedy()
	case PreconditionModulesDisabled:
		var tb textbuf.Buffer
		tb.Str("module loading is disabled on this host until reboot (/proc/sys/kernel/modules_disabled is 1); add ").
			Join(missing, ", ").Str(" to ").Str(modulesLoadDPath)
		return tb.String(), modulesDisabledFix(missing)
	case PreconditionModulesDisabledUnknown:
		var tb textbuf.Buffer
		tb.Str("Ze could not verify /proc/sys/kernel/modules_disabled (").Str(rec.PreconditionReason).
			Str(") and did not run modprobe; load the missing modules first:\n").Str(modprobeLines(missing))
		return tb.String(), privilege.RestartRemedy()
	case PreconditionNoModprobe:
		var tb textbuf.Buffer
		tb.Str("the modprobe binary configured in /proc/sys/kernel/modprobe is missing or not executable (").
			Str(rec.PreconditionReason).Byte(')')
		return tb.String(), family.KmodInstallCommand()
	case PreconditionNoModulesDir:
		var tb textbuf.Buffer
		tb.Str("Ze runs where host modules are not visible (a container; ").
			Str(ModulesRoot(rec.KernelRelease)).Str(" is absent); run on the host:\n").Str(modprobeLines(missing))
		return tb.String(), joinModprobeFix(missing)
	case PreconditionDisabledByConfig:
		var tb textbuf.Buffer
		tb.Str("automatic kernel module loading is disabled by environment daemon load-kernel-modules (").
			Str(EnvKeyLoadKernelModules).Str("); load the missing modules manually:\n").Str(modprobeLines(missing))
		return tb.String(), joinModprobeFix(missing)
	case PreconditionOK:
		var tb textbuf.Buffer
		tb.Str("required kernel modules could not be loaded on kernel ").Str(rec.KernelRelease)
		return tb.String(), firstDiagnosticFix(failures)
	case PreconditionZeKernel, PreconditionNotLinux, PreconditionIdentityUnknown, PreconditionUnspecified:
		return "configured subsystems cannot run without their required kernel capabilities", firstDiagnosticFix(failures)
	default:
		panic("BUG: invalid kernel module load precondition")
	}
}

func firstDiagnosticFix(failures []refusalFailure) string {
	for i := range failures {
		if failures[i].diag.Fix != "" {
			return failures[i].diag.Fix
		}
	}
	return defaultCapFix
}

func modprobeLines(modules []string) string {
	var tb textbuf.Buffer
	for i, mod := range modules {
		if i > 0 {
			tb.Byte('\n')
		}
		tb.Str(modprobeCmdPrefix).Str(mod)
	}
	return tb.String()
}

func joinModprobeInline(modules []string) string {
	var tb textbuf.Buffer
	for i, mod := range modules {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(modprobeCmdPrefix).Str(mod)
	}
	return tb.String()
}

func joinModprobeFix(modules []string) string {
	var tb textbuf.Buffer
	for i, mod := range modules {
		if i > 0 {
			tb.Str(" && ")
		}
		tb.Str(modprobeCmdPrefix).Str(mod)
	}
	return tb.String()
}

func modulesDisabledFix(modules []string) string {
	var tb textbuf.Buffer
	tb.Str("add ").Join(modules, ", ").Str(" to ").Str(modulesLoadDPath).Str(" and reboot")
	return tb.String()
}
