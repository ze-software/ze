// Design: docs/architecture/appliance/build-artifacts.md -- doctor check functions for appliance build prerequisites

package appliance

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	// componentAppliance is the doctor component that owns the appliance build checks.
	componentAppliance = "appliance"
	// dependencyExternalBinary is the doctor dependency of a check that runs a program from PATH.
	dependencyExternalBinary = "external-binary"
	// grubStandalone and grubStandalone2 are the two names distributions give the
	// GRUB standalone EFI image builder. Debian keeps the original name, and the
	// distributions that packaged GRUB 2 beside GRUB Legacy prefix theirs.
	grubStandalone  = "grub-mkstandalone"
	grubStandalone2 = "grub2-mkstandalone"
	doctorGRUBCode  = "doctor-appliance-grub"
)

var doctorLookPathFn = exec.LookPath

// doctorRuntimeBuilderFn answers the kernel builder this host would use, with
// the same choice a build makes (kernelbuilder.SelectBuilder, no builder named):
// Docker, else QEMU and Go with a hardware accelerator this host can use. It is
// a package var so the doctor tests run with no Docker and no QEMU.
var doctorRuntimeBuilderFn = func(arch string) (string, error) {
	return kernelbuilder.SelectBuilder(context.Background(), "", arch)
}

func applianceDoctorChecks() []diagnostic.DoctorCheck {
	return []diagnostic.DoctorCheck{
		{
			Name:         "appliance-kernel",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        800,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{doctorKernelCode},
			Check:        checkKernelArtifact,
		},
		{
			Name:         "appliance-initrd",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        801,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{"doctor-appliance-initrd"},
			Check:        checkInitrdArtifact,
		},
		{
			Name:         "appliance-grub",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        802,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{doctorGRUBCode},
			Check:        checkGrubBinary,
		},
		{
			Name:         "appliance-xorriso",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        803,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{"doctor-appliance-xorriso"},
			Check:        checkXorrisoBinary,
		},
		{
			Name:         "appliance-e2fsprogs",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        804,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{"doctor-appliance-e2fsprogs"},
			Check:        checkE2fsprogs,
		},
		{
			Name:         "appliance-runtime-kernel",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        805,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{"doctor-appliance-runtime-kernel"},
			Check:        checkRuntimeKernel,
		},
		{
			Name:         "appliance-go-toolchain",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        806,
			Component:    componentAppliance,
			Dependencies: []string{dependencyExternalBinary},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{"doctor-appliance-go-toolchain"},
			Check:        checkGoToolchain,
		},
		{
			Name:         "appliance-signing-key",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        807,
			Component:    componentAppliance,
			Dependencies: []string{"filesystem"},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{codeApplianceNoSigningKey},
			Check:        checkApplianceSigningKeys,
		},
		{
			Name:         "appliance-model",
			Phase:        diagnostic.DoctorPhasePreConfig,
			Order:        808,
			Component:    componentAppliance,
			Dependencies: []string{"filesystem"},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{codeApplianceModel},
			Check:        checkHardwareModels,
		},
	}
}

// doctorKernelCode is the code of the installer-kernel check and its reports.
const doctorKernelCode = "doctor-appliance-kernel"

const doctorCheckoutAction = "cd to the root of the Ze source checkout"

func doctorAgainFix(action string) string {
	return action + ", then run " + kernelbuilder.HostDriver + " doctor again"
}

func checkKernelArtifact(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	profiles, err := registeredKernelProfiles(kernelInstallerConfigDir)
	if err != nil {
		// Without the profile list there is nothing to search for, so the
		// kernel is neither found nor missing: say which input is unreadable
		// rather than advise a kernel build that would fail on the same read.
		return []diagnostic.Diagnostic{{
			Code:     doctorKernelCode,
			Severity: diagnostic.SeverityWarning,
			Message:  "cannot check the installer kernel: " + err.Error(),
			Help:     "the installer kernel profiles live in " + kernelInstallerConfigDir + " of the Ze source checkout, read relative to the working directory",
			Fix:      doctorAgainFix(doctorCheckoutAction),
		}}
	}
	for _, arch := range []string{archAMD64, archARM64} {
		for _, profile := range profiles {
			p, err := isoKernelCachePath(arch, profile)
			if err != nil {
				return []diagnostic.Diagnostic{{
					Code:     doctorKernelCode,
					Severity: diagnostic.SeverityWarning,
					Message:  "cannot check the installer kernel: " + err.Error(),
					Help:     "ze doctor resolves the installer kernel cache path from XDG_CACHE_HOME or HOME",
					Fix:      doctorAgainFix("set HOME or XDG_CACHE_HOME to a writable directory"),
				}}
			}
			if p != "" {
				return nil
			}
		}
		if installerKernelFallbackPath(arch, profiles) != "" {
			return nil
		}
	}
	return []diagnostic.Diagnostic{{
		Code:     doctorKernelCode,
		Severity: diagnostic.SeverityWarning,
		Message:  "installer kernel not found",
		Help:     kernelbuilder.HostDriver + " appliance iso needs the installer kernel, so it cannot build an installer ISO until the kernel is cached or built",
		Fix:      kernelbuilder.HostDriver + " appliance kernel --target " + kernelTargetInstaller + " --arch " + kernelbuilder.HostArch(),
	}}
}

func checkInitrdArtifact(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	for _, path := range []string{
		initrdCachePath(defaultInitrdVersion, runtime.GOARCH),
		defaultISOInitrd,
	} {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
	}
	return []diagnostic.Diagnostic{{
		Code:     "doctor-appliance-initrd",
		Severity: diagnostic.SeverityWarning,
		Message:  "installer initrd not found",
		Help:     kernelbuilder.HostDriver + " appliance iso needs the installer initrd, so it cannot build an installer ISO until the initrd is cached or built",
		Fix:      initrdCommand,
	}}
}

func checkGrubBinary(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	for _, name := range []string{grubStandalone, grubStandalone2} {
		builder, err := doctorLookPathFn(name)
		if err != nil {
			continue
		}
		target, _, targetErr := isoGRUBTarget(runtime.GOARCH)
		if targetErr == nil {
			_, targetErr = isoModuleCheckFn(builder, target)
		}
		if targetErr == nil {
			return nil
		}
		failure := isoGRUBModuleError(targetErr, builder, target, "")
		var message textbuf.Buffer
		message.Str(failure.Problem())
		if cause := failure.Unwrap(); cause != nil {
			message.Str(": ").Err(cause)
		}
		return []diagnostic.Diagnostic{{
			Code:     doctorGRUBCode,
			Severity: diagnostic.SeverityWarning,
			Message:  message.String(),
			Help:     failure.Why(),
			Fix:      failure.Fix(),
		}}
	}
	missing := diagnostic.Diagnostic{
		Code:     doctorGRUBCode,
		Severity: diagnostic.SeverityWarning,
		Message:  "grub-mkstandalone not found; install GRUB EFI tooling for ISO builds",
		Help:     "GRUB_BIN_DIR must contain an executable named grub-mkstandalone or grub2-mkstandalone, with readable matching host-target EFI modules in a supported installation layout; use a supported Linux build host if no complete installation is available",
		Fix:      `PATH="${GRUB_BIN_DIR:?set GRUB_BIN_DIR to the absolute bin directory of a complete GRUB installation}:$PATH" ` + kernelbuilder.HostDriver + ` doctor`,
	}
	target, _, err := isoGRUBTarget(runtime.GOARCH)
	if err != nil {
		var help textbuf.Buffer
		missing.Help = help.Str(missing.Help).Str("; ").Err(err).String()
		return []diagnostic.Diagnostic{missing}
	}
	failure := isoGRUBModuleError(exec.ErrNotFound, grubStandalone, target, "")
	if failure.Fix() == isoGRUBOverride {
		return []diagnostic.Diagnostic{missing}
	}
	missing.Help = failure.Why()
	missing.Fix = failure.Fix()
	return []diagnostic.Diagnostic{missing}
}

func checkXorrisoBinary(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if _, err := doctorLookPathFn("xorriso"); err == nil {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     "doctor-appliance-xorriso",
		Severity: diagnostic.SeverityWarning,
		Message:  "xorriso not found; install xorriso for ISO builds",
		Help:     kernelbuilder.HostDriver + " appliance iso builds bootable ISO images with xorriso",
		Fix:      doctorAgainFix("install xorriso (e.g. apt install xorriso or brew install xorriso)"),
	}}
}

func checkE2fsprogs(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	missing := missingE2FSTools()
	if len(missing) == 0 {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     "doctor-appliance-e2fsprogs",
		Severity: diagnostic.SeverityWarning,
		Message:  "e2fsprogs tools missing (" + strings.Join(missing, ", ") + ")",
		Help:     "appliance builds format and verify the persistent partition with e2fsprogs 1.43 or later",
		Fix:      e2fsInstallFix,
	}}
}

// checkRuntimeKernel reports a host that cannot produce the runtime kernel
// `ze appliance build` boots. The kernel builds only on a host of its own arch
// (AC-13 of the kernel spec), so the check asks about this host's arch: the
// cache entry the image build would serve, else a usable builder for the cold
// build. It mirrors resolveRuntimeKernel, which serves the entry when its
// vmlinuz is present and otherwise builds.
func checkRuntimeKernel(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	root, err := os.Getwd()
	if err != nil {
		return runtimeKernelDiagnostic(
			"cannot resolve the runtime kernel source directory: "+err.Error(),
			doctorAgainFix(doctorCheckoutAction),
		)
	}
	arch := kernelbuilder.HostArch()
	entries, err := defaultRuntimeKernelEntries(root, arch)
	if err != nil {
		return runtimeKernelDiagnostic(
			"cannot check the runtime kernel: "+err.Error()+"\n"+
				kernelbuilder.HostDriver+" appliance build reads the kernel config from "+runtimeKernelConfigDir+" in the Ze source tree.\n"+
				"run ze doctor from the top of the Ze source tree",
			doctorAgainFix(doctorCheckoutAction),
		)
	}
	_, found, err := publishedRuntimeKernel(entries, runtimeKernelArtifact)
	if err != nil {
		return runtimeKernelDiagnostic(
			err.Error(),
			doctorAgainFix("check permissions on the runtime kernel cache directory"),
		)
	}
	if found {
		return nil
	}
	cached := entries[0]
	_, builderErr := doctorRuntimeBuilderFn(arch)
	if builderErr == nil {
		return nil
	}
	return runtimeKernelDiagnostic(
		"the runtime kernel "+defaultKernelVersion+" for "+arch+" is not in the cache, "+
			"and this host cannot build it: "+builderErr.Error()+"\n"+
			kernelbuilder.HostDriver+" appliance build boots this kernel, so it cannot build an image on this host.\n"+
			"cache entry: "+cached+"\n"+
			"install Docker, or QEMU and Go with hvf or kvm usable, then build the kernel once, with network access:\n"+
			kernelbuilder.HostDriver+" appliance kernel --target runtime --arch "+arch,
		kernelbuilder.HostDriver+" appliance kernel --target runtime --arch "+arch,
	)
}

// checkGoToolchain reports a host whose go cannot compile the image: the same
// question `ze appliance build` asks before it starts (CheckGoToolchain), so a
// host with Docker and an old go fails here rather than after the kernel.
func checkGoToolchain(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	goMod := "go.mod"
	if _, err := os.Stat(goMod); err != nil {
		return goToolchainDiagnostic(
			"cannot check the go toolchain: no go.mod here ("+err.Error()+"), and "+kernelbuilder.HostDriver+" appliance build compiles the image from the Ze source tree, with the go its go.mod requires.\n"+
				"run ze doctor from the top of the Ze source tree",
			doctorAgainFix(doctorCheckoutAction),
		)
	}
	if err := CheckGoToolchain(goMod); err != nil {
		return goToolchainDiagnostic(
			err.Error(),
			doctorAgainFix("install the Go version declared in go.mod (https://go.dev/dl/)"),
		)
	}
	return nil
}

func goToolchainDiagnostic(message, fix string) []diagnostic.Diagnostic {
	return []diagnostic.Diagnostic{{
		Code:     "doctor-appliance-go-toolchain",
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Fix:      fix,
	}}
}

func runtimeKernelDiagnostic(message, fix string) []diagnostic.Diagnostic {
	return []diagnostic.Diagnostic{{
		Code:     "doctor-appliance-runtime-kernel",
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Fix:      fix,
	}}
}

// checkApplianceSigningKeys verifies that every configured appliance instance
// under the appliance directory holds at least one valid signing public key
// (ecdsa-sha2-nistp384 or ssh-mldsa-87) in secrets/image-signing.pub (covering
// both local-key and SSH-agent-key instances).
func checkApplianceSigningKeys(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	dir := ResolveDir("")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return []diagnostic.Diagnostic{{
			Code:     codeApplianceNoSigningKey,
			Severity: diagnostic.SeverityWarning,
			Message:  "cannot read appliance directory " + dir + ": " + err.Error(),
			Help:     "ze doctor checks each appliance instance for an " + updatesig.SupportedKeyTypesSummary + " signing key in secrets/image-signing.pub",
			Fix:      "ze appliance list",
		}}
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if e.Name() == sharedDirName {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, statErr := os.Stat(ConfigPath(dir, e.Name())); statErr != nil {
			continue
		}
		names = append(names, e.Name())
	}
	slices.Sort(names)

	var diags []diagnostic.Diagnostic
	for _, name := range names {
		pubPath := secretFilePath(dir, name, imageSigningPubFile)
		data, readErr := os.ReadFile(pubPath) //nolint:gosec // appliance public key path
		if readErr == nil {
			keys, parseErr := updatesig.ParseAuthorizedKeys(data)
			if parseErr == nil && len(keys) > 0 {
				continue
			}
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeApplianceNoSigningKey,
			Severity: diagnostic.SeverityWarning,
			Message:  "appliance " + name + " has no image signing key",
			Help:     "ze appliance build and ze appliance push require an " + updatesig.SupportedKeyTypesSummary + " public key in secrets/image-signing.pub so devices can verify pushed images",
			Fix:      "ze appliance key generate " + name,
		})
	}
	return diags
}

// checkHardwareModels reports each malformed hardware model file, or the model
// directory that cannot be read, and what checkModelDrivers finds in the
// well-formed models. A host with no model directory gets no finding: one that
// only downloads artifacts has none.
func checkHardwareModels(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	scan := scanModels()
	if scan.absent {
		return nil
	}
	if scan.unreadable != nil {
		return []diagnostic.Diagnostic{hardwareModelDiagnostic(scan.unreadable)}
	}
	diags := make([]diagnostic.Diagnostic, 0, len(scan.malformed))
	for i := range scan.malformed {
		diags = append(diags, hardwareModelDiagnostic(scan.malformed[i].refusal))
	}
	return append(diags, checkModelDrivers(scan.models)...)
}

// checkModelDrivers reports each driver that the runtime kernel's fragments do
// not ask for in the form its kind takes, or, once for all the models, that no
// driver could be compared. It reads no fragment when no model states a driver.
func checkModelDrivers(models []hardwareModel) []diagnostic.Diagnostic {
	if !slices.ContainsFunc(models, func(model hardwareModel) bool { return len(model.drivers) != 0 }) {
		return nil
	}
	options, err := requestedKernelOptions()
	if err != nil {
		return []diagnostic.Diagnostic{hardwareModelDiagnostic(
			driversNotChecked(err, "the hardware models", kernelbuilder.HostDriver+" doctor"))}
	}
	var diags []diagnostic.Diagnostic
	for i := range models {
		for _, gap := range driverGaps(&models[i], options) {
			diags = append(diags, hardwareModelDiagnostic(gap))
		}
	}
	return diags
}

// hardwareModelDiagnostic gives an operator error about a model in the words
// `appliance model` prints. The accepted form of a key is in the reason, and
// the text report of ze doctor draws no Help, so the reason goes in the message.
func hardwareModelDiagnostic(refusal *opererr.Error) diagnostic.Diagnostic {
	var message textbuf.Buffer
	message.Str(refusal.Problem()).Byte('\n').Str(refusal.Why())
	if cause := refusal.Unwrap(); cause != nil {
		message.Str(": ").Err(cause)
	}
	return diagnostic.Diagnostic{
		Code:     codeApplianceModel,
		Severity: diagnostic.SeverityWarning,
		Message:  message.String(),
		Fix:      refusal.Fix(),
	}
}
