// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/kernelcap.

package kernelcap

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// CodeDoctorKernelCapabilityForced is the doctor diagnostic code "doctor-kernel-capability-forced".
	CodeDoctorKernelCapabilityForced = "doctor-kernel-capability-forced"
	codeDoctorKernelCapabilityDenied = "doctor-kernel-capability-denied"

	// CodeDoctorKernelModuleStatus reports informational vendor-kernel module readiness (kernel identity, vendor family, modprobe path, and built-in, loaded, or loadable module states).
	CodeDoctorKernelModuleStatus = "doctor-kernel-module-status"
	// CodeDoctorKernelModuleNotShipped reports a required kernel module that modprobe failed to load or is missing from the kernel's module tree.
	CodeDoctorKernelModuleNotShipped = "doctor-kernel-module-not-shipped"
	// CodeDoctorKernelModuleLoaderMissing reports that the modprobe binary configured in /proc/sys/kernel/modprobe does not exist or is not executable.
	CodeDoctorKernelModuleLoaderMissing = "doctor-kernel-module-loader-missing"
	// CodeDoctorKernelModulesDisabled reports that /proc/sys/kernel/modules_disabled is 1 so no kernel module can be loaded until reboot.
	CodeDoctorKernelModulesDisabled = "doctor-kernel-modules-disabled"
	// CodeDoctorKernelUnrecognisedDistribution reports a vendor Linux distribution whose /etc/os-release ID and ID_LIKE match no recognized family.
	CodeDoctorKernelUnrecognisedDistribution = "doctor-kernel-unrecognised-distribution" //nolint:misspell // spec contract spelling
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        CodeDoctorKernelCapabilityForced,
		Title:       "Kernel capability answer forced by a test",
		Description: "A kernel capability probe did not run: its answer was forced through ze.test.kernelcap.force, which only a zetest build (the functional-test daemon) reads. Every forced answer says so, a forced present included, so a verdict injected by a test is never read as the host's kernel. This code carries a forced PRESENT, at WARNING severity, and does not refuse a start; a forced absent or unknown reports the capability's own code with the variable named in its message. A shipped ze never reads the variable, so seeing this code from a shipped binary is a build defect. Remedy: unset ze.test.kernelcap.force, or run the build you meant to test.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-capability-forced"},
	},
	{
		Code:        codeDoctorKernelCapabilityDenied,
		Title:       "Kernel capability probe denied by the host's security policy",
		Description: "A kernel capability probe could not ask the kernel because a security policy confining ze (an AppArmor profile such as Docker's docker-default, or an SELinux label) refused a step it needs: the probe's mount of /proc/sys in a private mount namespace, or its write to /proc/sys/net/mpls/platform_labels. The answer is neither present nor absent, and the message names the policy, the denied step and the grant. It is a WARNING and does not refuse a start, as for a probe that could not ask, but `ze doctor kernel-capabilities '|' json` reports the row denied and exits 1, and the Docker kernel check refuses it. Remedy: grant the probe those steps; Ze's AppArmor profile ze-kernel-probe grants exactly them, and on a Docker host `./le setup docker kernel apparmor` loads it.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-capability-denied"},
	},
	{
		Code:        CodeDoctorKernelModuleStatus,
		Title:       "Vendor kernel module readiness status",
		Description: "Informational summary of the running vendor Linux kernel identity, distribution family, modprobe path, and per-module readiness state (built-in, loaded, or loadable via modules.dep) for features used by the active configuration. This diagnostic is informational (SeverityInfo) and does not affect readiness. Remedy: run sudo ze kernel module load to load loadable modules before starting Ze.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-module-status"},
	},
	{
		Code:        CodeDoctorKernelModuleNotShipped,
		Title:       "Required kernel module could not be loaded",
		Description: "Ze attempted to load a kernel module declared by a configured feature on a vendor Linux kernel, and modprobe exited non-zero, timed out, or the module is absent from the kernel's module tree. Remedy: install the distribution's extra kernel modules package for the running kernel release or load the module manually with sudo modprobe -- <module>.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-module-not-shipped"},
	},
	{
		Code:        CodeDoctorKernelModuleLoaderMissing,
		Title:       "Kernel module loader (modprobe) is missing or not executable",
		Description: "The path configured in /proc/sys/kernel/modprobe does not exist or is not an executable regular file, so Ze cannot automatically load required kernel modules on this vendor kernel. Remedy: install the kmod package for your distribution.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-module-loader-missing"},
	},
	{
		Code:        CodeDoctorKernelModulesDisabled,
		Title:       "Kernel module loading is disabled until reboot",
		Description: "/proc/sys/kernel/modules_disabled is set to 1, which prevents Linux from loading any additional kernel modules until the host reboots. Remedy: add the required modules to /etc/modules-load.d/ze.conf and reboot.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-modules-disabled"},
	},
	{
		Code:        CodeDoctorKernelUnrecognisedDistribution,
		Title:       "Unrecognized Linux distribution in os-release",
		Description: "The host's /etc/os-release ID and ID_LIKE did not match Debian, Ubuntu, RHEL, Fedora, Arch, or Alpine. Ze still attempts to load required modules via modprobe, and uses family-neutral sudo modprobe fix commands if loading fails. Remedy: inspect /etc/os-release or load missing modules with sudo modprobe -- <module>.",
		Examples:    []string{fixDoctorJSON, "ze show diagnostic doctor-kernel-unrecognised-distribution"}, //nolint:misspell // spec contract spelling
	},
}

// loaderEventCodes declares the transient WARN codes emitted by
// internal/component/kernelcap/loader so doctor-coverage recognizes them.
var loaderEventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorKernelModuleNotShipped},
	{Code: CodeDoctorKernelUnrecognisedDistribution},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: kernelcap: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range loaderEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: kernelcap: event code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterDoctorCheck(kernelModulesCheck); err != nil {
		panic("BUG: kernelcap: register kernel-modules doctor check: " + err.Error())
	}
}
