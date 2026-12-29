// Design: third_party/vpp-patches-v26.06/README.md -- the patched VPP the deployment run boots.
// Related: register.go -- the action table that reaches this build.
// Upstream: https://github.com/FDio/vpp/tree/v26.06; the image carries Ze's
// patches documented in third_party/vpp-patches-v26.06/README.md.
package buildvpp

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/interoplab"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// DeploymentImageName identifies the VPP image `./le test deployment vpp`
// boots: VPP v26.06 with Ze's patches. Its Dockerfile is the sole source of
// the VPP version, source digest and patch list.
const DeploymentImageName = "ze-vpp-deployment"

// DeploymentWithout0108Variant selects the counterfactual deployment image with
// patch 0108 reversed for live netlink-resync proofs.
const DeploymentWithout0108Variant = "without-0108"

// DeploymentWithout0108ImageName identifies the counterfactual deployment
// image with patch 0108 reversed.
const DeploymentWithout0108ImageName = "ze-vpp-deployment:without-0108"

// DeploymentBuildCommand is the one command that builds DeploymentImageName.
// The deployment run never builds it: a cold cache refuses naming this.
const DeploymentBuildCommand = "./le build vpp deployment"

// DeploymentReport names the immutable image and its recipe. Building it
// proves no VPP behavior: the deployment run must boot it.
type DeploymentReport struct {
	Image        interoplab.ImageResult `json:"image"`
	Recipe       string                 `json:"recipe"`
	ProofVariant string                 `json:"proof-variant,omitempty"`
}

type deploymentVariant uint8

const (
	deploymentUnspecified deploymentVariant = iota
	deploymentBaseline
	deploymentWithout0108
)

func parseDeploymentVariant(value string) (deploymentVariant, error) {
	switch value {
	case "", baselineVariantName:
		return deploymentBaseline, nil
	case DeploymentWithout0108Variant:
		return deploymentWithout0108, nil
	}
	return deploymentUnspecified, opererr.New("unknown VPP deployment variant "+value,
		"The deployment builder supports only baseline or without-0108.",
		DeploymentBuildCommand+" "+variantKeyword+" "+baselineVariantName)
}

func deploymentImageForVariant(variant deploymentVariant) (proofDescriptor, error) {
	switch variant {
	case deploymentUnspecified:
		return proofDescriptor{}, errors.New("no VPP deployment variant was selected")
	case deploymentBaseline:
		return proofDescriptor{name: baselineVariantName, image: DeploymentImageName}, nil
	case deploymentWithout0108:
		return proofDescriptor{name: DeploymentWithout0108Variant, image: DeploymentWithout0108ImageName}, nil
	}
	return proofDescriptor{}, errors.New("unrecognized VPP deployment variant")
}

// deploymentImageRecipe builds the whole of VPP from source, every plugin the
// build host's libraries allow, so the deployment run's plugin probes see what
// an upstream release image ships.
func deploymentImageRecipe(context interoplab.ImageContext) interoplab.ImageBuild {
	directory := filepath.Join(context.Root, "third_party", "vpp-patches-v26.06")
	return interoplab.ImageBuild{
		Name: DeploymentImageName, Tag: DeploymentImageName,
		Dockerfile: filepath.Join(directory, "Dockerfile"), Context: directory,
		Progress: os.Stderr,
		// A whole-tree compile is longer than the PPPoE lab's three plugins.
		// The bound only ever lengthens the machine's (ImageBuild.Timeout).
		Timeout: 90 * time.Minute, Required: true,
		// VPP_BUILD_NATIVE_ONLY compiles for the build host's CPU, so the
		// cache key carries that CPU and an entry is never loaded on another.
		Cache: true, HostCPUSpecific: true,
	}
}

func deploymentWithout0108ImageRecipe(context interoplab.ImageContext) interoplab.ImageBuild {
	build := deploymentImageRecipe(context)
	build.Name = DeploymentWithout0108ImageName
	build.Tag = DeploymentWithout0108ImageName
	build.BuildArgs = []string{proofBuildArgument + "=" + DeploymentWithout0108Variant}
	return build
}

// BuildDeploymentVariant builds and caches either the baseline deployment
// image ("", "baseline") or the counterfactual "without-0108" image.
func BuildDeploymentVariant(ctx context.Context, root, variant string) (DeploymentReport, error) {
	parsed, err := parseDeploymentVariant(variant)
	if err != nil {
		return DeploymentReport{}, err
	}
	return buildDeploymentImageForVariant(ctx, root, parsed, newImageBuilder())
}

// buildDeploymentImage builds the registered deployment image, or loads it
// from the image cache, then releases the build's run-owned tag and keeps
// DeploymentImageName, the tag the deployment run boots.
func buildDeploymentImage(ctx context.Context, root string, builder imageBuilder) (DeploymentReport, error) {
	return buildDeploymentImageForVariant(ctx, root, deploymentBaseline, builder)
}

func buildDeploymentImageForVariant(ctx context.Context, root string, variant deploymentVariant, builder imageBuilder) (DeploymentReport, error) {
	proof, err := deploymentImageForVariant(variant)
	if err != nil {
		return DeploymentReport{}, err
	}
	resolved, err := resolveAndBuildImage(ctx, root, proof.image, "deployment image", builder)
	if err != nil {
		return DeploymentReport{Image: resolved.Image, Recipe: resolved.Recipe, ProofVariant: proof.name}, err
	}
	return DeploymentReport{Image: resolved.Image, Recipe: resolved.Recipe, ProofVariant: proof.name}, nil
}

func answerDeployment(args leaction.Arguments) (any, int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	variantName := args.One(variantKeyword)
	variant, err := parseDeploymentVariant(variantName)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	retryCommand := DeploymentBuildCommand
	if args.Has(variantKeyword) {
		retryCommand += " " + variantKeyword + " " + variantName
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the VPP deployment image build cannot find the Ze checkout",
			"The source pin and the patch cannot be located. Change to the checkout containing go.mod and run the build there.",
			retryCommand))
		return nil, 1
	}
	report, err := buildDeploymentImageForVariant(ctx, root, variant, newImageBuilder())
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the patched VPP deployment image could not be prepared",
			"`./le test deployment vpp` boots this image and never builds it. Check the Docker build output and repair the reported source, patch or Docker failure before retrying.",
			retryCommand))
		return nil, 1
	}
	return report, 0
}
