// Design: docs/architecture/testing/interop.md -- images registered by name.
// Related: ipsec.go -- RunAt, which derives this suite's list from these registrations.
package ipsec

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/le/interoplab"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// imageOwner is the owner this suite's registered images name.
const imageOwner = "interop-ipsec"

// ipsecImage registers one image this suite builds, named by its tag, which
// no other suite shares. labContext builds from test/interop-ipsec rather
// than the checkout (the ze and strongSwan images copy staged binaries from
// the checkout).
func ipsecImage(tag, dockerfile string, labContext bool) interoplab.RegisteredImage {
	return interoplab.RegisteredImage{Name: tag, Owner: imageOwner,
		Build: func(context interoplab.ImageContext) interoplab.ImageBuild {
			directory := filepath.Join(context.Root, "test", "interop-ipsec")
			build := interoplab.ImageBuild{Name: tag, Tag: tag, Dockerfile: filepath.Join(directory, dockerfile),
				Context: context.Root, Required: true}
			if labContext {
				build.Context = directory
			}
			return build
		}}
}

// The FRR image is not registered: its reference comes from the run's
// environment.
func init() {
	ze := ipsecImage(zeImage, "Dockerfile.ze", false)
	ze.Binaries = []interoplab.LabBinary{
		{Name: "ze", Base: repofeaturetags.DaemonBase, Output: "bin/interop-ipsec/ze-linux"},
	}
	interoplab.RegisterImage(ze)
	swan := ipsecImage(swanImage, "Dockerfile.strongswan", false)
	swan.Binaries = []interoplab.LabBinary{
		{Name: "ipsec-peerform", Package: "./internal/le/interoplab/ipsec/peerform", Base: "ze_core", Output: "bin/interop-ipsec/ipsec-peerform-linux"},
	}
	interoplab.RegisterImage(swan)
	interoplab.RegisterImage(ipsecImage(natImage, "Dockerfile.nat", true))
}
