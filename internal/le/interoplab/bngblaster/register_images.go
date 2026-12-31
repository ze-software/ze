// Design: docs/architecture/testing/interop.md -- images registered by name.
// Related: bngblaster.go -- Peer, which names this image.
package bngblaster

import "github.com/ze-software/ze/internal/le/interoplab"

// ImageName is the registered name of the pinned BNG Blaster image.
const ImageName = "bngblaster"

// Image is the BNG Blaster release the labs pull, pinned to its tag and to the
// digest of that tag's image index, read from ghcr.io on 2026-12-31. The index
// carries linux/amd64 only, so these scenarios need an amd64 Docker host.
//
// BNG Blaster is under the BSD 3-Clause License. The labs run the published
// image unchanged as a separate program and redistribute nothing.
const Image = "ghcr.io/rtbrick/bngblaster:1.3.0@sha256:7f24a1b8e9130370d6511f0e1dd3e4459292c318ab63b844ee32ef3625272ec7"

func init() {
	interoplab.RegisterImage(interoplab.RegisteredImage{Name: ImageName, Owner: "interop-bngblaster",
		Build: func(interoplab.ImageContext) interoplab.ImageBuild {
			return interoplab.ImageBuild{Name: ImageName, Tag: Image, Pull: true, Required: true}
		}})
}
