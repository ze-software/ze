//go:build linux && (amd64 || arm64) && ze_vpp_runtime

// Design: docs/research/vpp-deployment-reference.md -- Linux release VPP bundle payload.
// Design: docs/architecture/vpp-direct-start.md -- the VPP and the interception library that ze carries.
package vpp

import (
	_ "embed"

	"github.com/ze-software/ze/internal/core/programbundle/memlib"
)

//go:embed embedded/manifest.json
var embeddedVPPManifest []byte

//go:embed embedded/vpp-bundle.tar.zst
var embeddedVPPArchive []byte

// compiledMemoryLibrary answers the library that gives the memory files of VPP
// their names. This file is its one importer, so a ze without VPP links none.
func compiledMemoryLibrary() []byte { return memlib.Library() }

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
