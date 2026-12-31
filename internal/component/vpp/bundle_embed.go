//go:build linux && ze_vpp_runtime

// Design: docs/research/vpp-deployment-reference.md -- Linux release VPP bundle payload.
// Design: docs/architecture/vpp-direct-start.md -- how VPP can start from the bytes in the ze binary, with no unpacking.
package vpp

import (
	_ "embed"
)

//go:embed embedded/manifest.json
var embeddedVPPManifest []byte

//go:embed embedded/vpp-bundle.tar.zst
var embeddedVPPArchive []byte

func compiledEmbeddedBundleManifest() ([]byte, bool) {
	if len(embeddedVPPManifest) == 0 {
		return nil, false
	}
	return embeddedVPPManifest, true
}

func compiledEmbeddedBundleArchive() ([]byte, bool) {
	if len(embeddedVPPArchive) == 0 {
		return nil, false
	}
	return embeddedVPPArchive, true
}
