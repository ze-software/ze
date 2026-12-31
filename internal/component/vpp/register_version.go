// Design: docs/research/vpp-deployment-reference.md -- how `ze version --extended` says whether Ze carries VPP.
// Related: bundle.go -- embeddedBundleManifestParsed, which `ze vpp bundle info` reads too.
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

// describeCarriedVPP answers the VPP version this ze carries and where it is:
// inside the binary, or in the Ze folder, where an appliance image holds it.
// It reads manifests only, never the archive.
func describeCarriedVPP() string {
	embedded, ok, err := embeddedBundleManifestParsed()
	if err != nil {
		return "damaged, run: ze doctor"
	}
	if ok {
		return embedded.Version + " (inside this ze)"
	}
	found, err := findProgramBundleFn(componentVPP)
	if errors.Is(err, programbundle.ErrNotFound) {
		return noVPPCarried
	}
	if err != nil {
		return "unknown: " + err.Error()
	}
	return found.Manifest.Version + " (in " + found.Dir + ")"
}
