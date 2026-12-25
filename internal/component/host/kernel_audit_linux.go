// Design: docs/architecture/host/inventory.md -- Linux kernel audit detection
// Related: kernel_audit.go -- KernelAudit types, parsers, manifest reader, and verifier
// Related: kernel_audit_other.go -- non-Linux DetectKernelAudit stub

//go:build linux

package host

import (
	"runtime"
	"syscall"
)

// DetectKernelAudit collects live Linux kernel metadata, vulnerability
// mitigations, build provenance from `/etc/ze/kernel-manifest.json`, and
// running-versus-installed verification checks under d.root().
func (d *Detector) DetectKernelAudit() (*KernelAudit, error) {
	machine, err := detectKernelMachine()
	if err != nil {
		machine = archToMachine(runtime.GOARCH)
	}
	if machine == "" {
		machine = archToMachine(runtime.GOARCH)
	}
	platType := PlatformUnknown
	if plat, platErr := d.DetectPlatform(); platErr == nil {
		if plat != nil {
			platType = plat.Type
		}
	}
	return detectKernelAuditFromRoot(d.root(), runtime.GOARCH, machine, platType)
}

func detectKernelMachine() (string, error) {
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err != nil {
		return "", err
	}
	return utsCharsToString(uts.Machine[:]), nil
}

// utsCharsToString converts a NUL-terminated Linux utsname char array to a
// string across architectures where syscall.Utsname uses []int8 (amd64) or
// []uint8 (arm64).
func utsCharsToString[T ~int8 | ~uint8](in []T) string {
	buf := make([]byte, 0, len(in))
	for _, c := range in {
		if c == 0 {
			break
		}
		buf = append(buf, byte(c))
	}
	return string(buf)
}
