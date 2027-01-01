//go:build !linux || (!amd64 && !arm64) || !ze_vpp_runtime

// Design: docs/research/vpp-deployment-reference.md -- non-runtime builds omit embedded VPP bytes.
package vpp

// compiledMemoryLibrary answers nil: a ze without VPP holds no library. The load
// refuses a program that needs one.
func compiledMemoryLibrary() []byte { return nil }

func compiledEmbeddedBundleManifest() ([]byte, bool) {
	return nil, false
}

func compiledEmbeddedBundleArchive() ([]byte, bool) {
	return nil, false
}
