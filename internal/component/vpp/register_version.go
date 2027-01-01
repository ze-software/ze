// Design: docs/research/vpp-deployment-reference.md -- how `ze version --extended` says whether Ze carries VPP.
// Related: bundle.go -- resolveVPPSource, which the daemon and the start command ask too.
package vpp

import (
	"errors"

	"github.com/ze-software/ze/internal/core/programbundle"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

// noVPPCarried is the answer of a ze with no VPP, the word `ze vpp bundle
// info` prints for a binary that embeds none.
const noVPPCarried = "none"

func init() {
	zeversion.RegisterProgram(componentVPP, describeCarriedVPP)
}

// describeCarriedVPP answers the version of the VPP that this ze starts and where
// it is: inside the binary, or in a folder, as on an appliance.
// It reads manifests only, never the archive.
func describeCarriedVPP() string {
	bundle, err := resolveVPPSource()
	if errors.Is(err, programbundle.ErrNotFound) {
		return noVPPCarried
	}
	if err != nil {
		return "damaged, run: ze doctor"
	}
	if bundle.fromMemory() {
		return bundle.manifest.Version + " (inside this ze)"
	}
	return bundle.manifest.Version + " (in " + bundle.dir + ")"
}
