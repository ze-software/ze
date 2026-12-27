// Design: docs/architecture/host/inventory.md -- hardware inventory detection

//go:build !linux

package host

// DetectNICChannelBounds on non-Linux platforms returns ErrUnsupported.
func DetectNICChannelBounds(string) (NICChannelBounds, error) {
	return NICChannelBounds{}, ErrUnsupported
}
