// Design: docs/architecture/host/inventory.md -- hardware inventory detection

//go:build !linux

package host

// DetectNICs on non-Linux platforms returns ErrUnsupported.
func (d *Detector) DetectNICs() ([]NICInfo, error) {
	return nil, ErrUnsupported
}

// PCIDeviceNUMANode on non-Linux platforms always reports unknown.
func PCIDeviceNUMANode(_, _ string) (int, bool) {
	return -1, false
}
