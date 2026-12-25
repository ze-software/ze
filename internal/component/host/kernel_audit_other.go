// Design: docs/architecture/host/inventory.md -- non-Linux kernel audit stub
// Related: kernel_audit.go -- KernelAudit types, parsers, manifest reader, and verifier
// Related: kernel_audit_linux.go -- Linux DetectKernelAudit implementation

//go:build !linux

package host

// DetectKernelAudit on non-Linux platforms returns ErrUnsupported.
func (d *Detector) DetectKernelAudit() (*KernelAudit, error) {
	return nil, ErrUnsupported
}
