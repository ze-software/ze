//go:build linux

// Design: docs/architecture/container/runtime.md -- host post-config doctor checks for privilege and init binary sealing
// Related: register_kernelcap_linux.go -- registers these checks alongside container-cgroup
// Related: doctor.go -- defines codeNotPrivileged, codeCgroupUnavailable, and codeSealCopiesBinary
// Related: privilege.go -- shared checkHostPrivilege helper used by V-11 and container-privilege

package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/opencontainers/runc/libcontainer/exeseal"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// initSealProbe reports an error when zero-copy overlay sealing of /proc/self/exe
// is unavailable and the runtime library would fall back to copying the binary
// into memory. Tests replace it.
var initSealProbe = probeInitSeal

// registerHostDoctorChecks registers the Linux post-config doctor checks that
// judge the host environment for containers.
func registerHostDoctorChecks() {
	checks := []diagnostic.DoctorCheck{
		{
			Name:         "container-privilege",
			Phase:        diagnostic.DoctorPhasePostConfig,
			Order:        787,
			Component:    pluginName,
			Dependencies: []string{doctorDepFilesystem},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{codeNotPrivileged},
			Check:        checkContainerPrivilegeDoctor,
		},
		{
			Name:         "container-seal",
			Phase:        diagnostic.DoctorPhasePostConfig,
			Order:        788,
			Component:    pluginName,
			Dependencies: []string{doctorDepFilesystem},
			Platforms:    []string{diagnostic.DoctorPlatformAny},
			Codes:        []string{codeSealCopiesBinary},
			Check:        checkContainerSeal,
		},
	}
	for _, check := range checks {
		if err := diagnostic.RegisterDoctorCheck(check); err != nil {
			panic("BUG: container: doctor check " + check.Name + " registration failed: " + err.Error())
		}
	}
}

// checkContainerPrivilegeDoctor reports doctor-container-not-privileged when
// the configuration holds an enabled container and the judging process does not
// run as root.
func checkContainerPrivilegeDoctor(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards containerInUse -- a post-config context without a parsed config tree has no container block to inspect
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if !containerInUse(tree) {
		return nil
	}
	err := checkHostPrivilege()
	if err == nil {
		return nil
	}
	message := err.Error()
	fix := privilegeFix
	if opErr, isOper := errors.AsType[*opererr.Error](err); isOper {
		message = opErr.Problem() + ": " + opErr.Why()
		fix = opErr.Fix()
	}
	return []diagnostic.Diagnostic{{
		Code:     codeNotPrivileged,
		Severity: diagnostic.SeverityError,
		Message:  message,
		Fix:      fix,
	}}
}

// checkContainerSeal reports doctor-container-seal-copies-binary as a warning
// when the configuration holds an enabled container, the process runs as root,
// and neither /proc/self/exe is already a sealed memfd nor zero-copy overlay
// sealing works on this host.
func checkContainerSeal(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards containerInUse -- a post-config context without a parsed config tree has no container block to inspect
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if !containerInUse(tree) {
		return nil
	}
	// Non-root processes cannot create an overlayfs mount; container-privilege
	// already reports the root requirement as an error.
	if currentEuid() != 0 {
		return nil
	}
	err := initSealProbe()
	if err == nil {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeSealCopiesBinary,
		Severity: diagnostic.SeverityWarning,
		Message:  "the init binary cannot use zero-copy overlay sealing and will be copied into memory at each container start: " + err.Error(),
		Fix:      "enable overlayfs and fsopen support on this host so container init sealing does not copy the ze binary into memory",
	}}
}

// probeInitSeal mirrors runc's exeseal.CloneSelfExe fast path without copying
// the binary into memory: if /proc/self/exe is already a sealed memfd or a
// read-only lower-only overlayfs mount over the binary succeeds, sealing does
// not copy the binary.
func probeInitSeal() error {
	if exeseal.IsSelfExeCloned() {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "ze-seal-probe-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(tmpDir) //nolint:errcheck // best-effort cleanup of temp probe directory
	}()
	return probeOverlaySeal(tmpDir)
}

func escapeOverlayLowerDir(path string) string {
	return strings.ReplaceAll(strings.ReplaceAll(path, `\`, `\\`), `:`, `\:`)
}

func probeOverlaySeal(tmpDir string) error {
	overlayFD, err := unix.Fsopen("overlay", unix.FSOPEN_CLOEXEC)
	if err != nil {
		return os.NewSyscallError("fsopen overlay", err)
	}
	defer func() {
		_ = unix.Close(overlayFD) //nolint:errcheck // best-effort close of temporary fsopen descriptor
	}()

	binPath, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return err
	}
	binLowerDir, binName := filepath.Split(binPath)
	lowerDir := escapeOverlayLowerDir(binLowerDir) + ":" + escapeOverlayLowerDir(tmpDir)
	if err := unix.FsconfigSetString(overlayFD, "lowerdir", lowerDir); err != nil {
		return os.NewSyscallError("fsconfig lowerdir", err)
	}
	// Optional optimization matching runc exeseal/overlayfs_linux.go.
	_ = unix.FsconfigSetString(overlayFD, "xino", "off") //nolint:errcheck // optional overlayfs tuning matching runc exeseal
	if err := unix.FsconfigCreate(overlayFD); err != nil {
		return os.NewSyscallError("fsconfig create overlay", err)
	}
	mountFD, err := unix.Fsmount(overlayFD, unix.FSMOUNT_CLOEXEC, unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID)
	if err != nil {
		return os.NewSyscallError("fsmount overlay", err)
	}
	defer func() {
		_ = unix.Close(mountFD) //nolint:errcheck // best-effort close of temporary fsmount descriptor
	}()

	exeFD, err := unix.Openat(mountFD, binName, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return os.NewSyscallError("openat overlay binary", err)
	}
	return unix.Close(exeFD)
}
