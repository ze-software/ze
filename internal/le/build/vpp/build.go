// Design: docs/labs/pppoe-interop.md -- reproducible VPP image for PPPoE lab proofs.
// Related: register.go -- the native action and shared image declaration.
// Upstream: https://github.com/FDio/vpp/tree/v26.06; the lab builds the
// retained changes documented in third_party/vpp-patches-v26.06/README.md.
package buildvpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// ImageName identifies the shared lab image. Its Dockerfile is the sole source
// of the VPP version, source digest and patch order.
const ImageName = "ze-vpp-pppoe-lab"

// MetadataImageName keeps the counterfactual separate from the baseline cache.
const MetadataImageName = ImageName + "-" + metadataVariantName

// Report names the immutable artifact and its build recipe. Building the image
// proves no PPPoE behavior: the deployment lab must run it separately.
type Report struct {
	Image        interoplab.ImageResult `json:"image"`
	Recipe       string                 `json:"recipe"`
	ProofVariant string                 `json:"proof-variant"`
}

// imageBuilder owns the Docker retention tag. buildImage MUST release that tag
// after a successful Build; ReleaseImage MUST preserve the shared cache tag.
type imageBuilder interface {
	Build(context.Context, interoplab.ImageBuild) (interoplab.ImageResult, error)
	ReleaseImage(context.Context, interoplab.ImageResult) error
}

type resolvedImageBuild struct {
	Image  interoplab.ImageResult
	Recipe string
}

func resolveAndBuildImage(ctx context.Context, root, imageName, imageKind string, builder imageBuilder) (resolvedImageBuild, error) {
	builds, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, []string{imageName})
	if err != nil {
		return resolvedImageBuild{}, err
	}
	if len(builds) != 1 {
		return resolvedImageBuild{}, errors.New("the VPP " + imageKind + " registration did not resolve exactly one build")
	}
	build := builds[0]
	build.Progress = os.Stderr
	image, err := builder.Build(ctx, build)
	if err != nil {
		return resolvedImageBuild{}, err
	}
	resolved := resolvedImageBuild{Image: image, Recipe: build.Dockerfile}
	if err := builder.ReleaseImage(context.WithoutCancel(ctx), image); err != nil {
		return resolved, err
	}
	return resolved, nil
}

func buildImage(ctx context.Context, root string, variant proofVariant, builder imageBuilder) (Report, error) {
	proof, err := proofImage(variant)
	if err != nil {
		return Report{}, err
	}
	resolved, err := resolveAndBuildImage(ctx, root, proof.image, "image", builder)
	if err != nil {
		return Report{Image: resolved.Image, Recipe: resolved.Recipe, ProofVariant: proof.name}, err
	}
	return Report{Image: resolved.Image, Recipe: resolved.Recipe, ProofVariant: proof.name}, nil
}

func imageRecipe(context interoplab.ImageContext) interoplab.ImageBuild {
	directory := filepath.Join(context.Root, "third_party", "vpp-patches-v26.06")
	return interoplab.ImageBuild{
		Name: ImageName, Tag: ImageName,
		Dockerfile: filepath.Join(directory, "Dockerfile"), Context: directory,
		BuildArgs: []string{"VPP_PLUGINS=af_packet,linux_cp,policer,pppoe"},
		// Suite callers need the compiler diagnostics the build action retains.
		Progress: os.Stderr,
		// The recipe sizes its compile jobs to the Docker host's cores and
		// memory, so a two-GiB host still builds serially. This bound only
		// ever lengthens the machine's (interoplab.ImageBuild.Timeout: 90
		// minutes unless BUILD_TIMEOUT says otherwise), so it holds a cold
		// serial compile on a small host only where BUILD_TIMEOUT is lower.
		// A build answered from the image cache takes the time of a load.
		Timeout: 45 * time.Minute, Required: true,
		// The compile takes about twenty minutes, and the docker-lab guest
		// discards its image store at every shutdown, so the image is kept in
		// the host's image cache. VPP_BUILD_NATIVE_ONLY compiles for the
		// build host's CPU, so the key carries that CPU and an entry is never
		// loaded on another one.
		Cache: true, HostCPUSpecific: true,
	}
}

func metadataImageRecipe(context interoplab.ImageContext) interoplab.ImageBuild {
	build := imageRecipe(context)
	build.Name = MetadataImageName
	build.Tag = MetadataImageName
	build.BuildArgs = append(slices.Clone(build.BuildArgs), proofBuildArgument+"="+metadataVariantName)
	return build
}
