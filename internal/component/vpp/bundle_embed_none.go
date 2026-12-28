//go:build !linux || !ze_vpp_runtime

// Design: docs/research/vpp-deployment-reference.md -- non-runtime builds omit embedded VPP bytes.
package vpp

func compiledEmbeddedBundleManifest() ([]byte, bool) {
	return nil, false
}

func compiledEmbeddedBundleArchive() ([]byte, bool) {
	return nil, false
}
