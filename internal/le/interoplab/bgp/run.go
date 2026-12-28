// Design: docs/architecture/testing/interop.md -- native general interoperability gate.
// Related: prepare.go -- scenario rendering and peer construction.
// Related: checkers.go -- complete typed scenario checker catalog.
package bgp

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/suites"
)

// defaultPMACCTImage is the third-party BMP collector the RFC 9069 Loc-RIB
// scenario reads ze's stream with. pmacct decodes the Loc-RIB Instance Peer
// type, the Peer Up Information TLVs and the Peer Down reason itself, so what
// it writes is another implementation's reading of ze's bytes rather than ze's
// own.
const defaultPMACCTImage = "pmacct/pmbmpd:v1.8.0"

// LabBinaries declares the binaries this lab stages into its Docker build
// context by delegating to suites.BGPLabBinaries so callers outside this
// package can read the declaration without importing plugin/all.
func LabBinaries() []interoplab.LabBinary {
	return suites.BGPLabBinaries()
}

// Options selects one exact scenario and controls image reuse. Empty fields use
// the documented environment and process-id defaults.
type Options struct {
	Scenario string
	NoBuild  bool
	Suffix   string
}

// Run executes the native ze-interop-test adapter from the current checkout.
func Run(ctx context.Context, options Options) interoplab.SuiteReport {
	root, err := os.Getwd()
	if err != nil {
		return setupFailure(err)
	}
	return RunAt(ctx, root, options)
}

// RunAt executes the native ze-interop-test adapter at root.
func RunAt(ctx context.Context, root string, options Options) interoplab.SuiteReport {
	suite, err := suiteFor(root, options)
	if err != nil {
		return setupFailure(err)
	}
	return suite.Run(ctx)
}

// suiteFor builds the complete suite without starting anything, so a test can
// assert what this lab declares rather than what a Docker run happens to do.
func suiteFor(root string, options Options) (interoplab.Suite, error) {
	environment := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{
		SelectorVariable: selectorVariable,
		SuffixVariable:   "ZE_INTEROP_SUFFIX",
		DefaultImage:     interoplab.FRRImage,
		DefaultSuffix:    options.Suffix,
	})
	if options.Scenario == "" {
		options.Scenario = environment.Selector
	}
	if options.Suffix == "" {
		options.Suffix = environment.Suffix
	}
	if !options.NoBuild {
		options.NoBuild = environment.NoBuild
	}

	producer := filepath.Join(root, "test", "interop")
	sources, err := interoplab.Discover(
		filepath.Join(root, filepath.FromSlash(scenarioDirectory)), options.Scenario, checkers())
	if err != nil {
		return interoplab.Suite{}, err
	}
	plans, err := scenarioPlans(root, producer, options.Suffix, sources)
	if err != nil {
		return interoplab.Suite{}, err
	}
	pinned, err := pinnedFRRImages(sources)
	if err != nil {
		return interoplab.Suite{}, err
	}
	freeRtr, err := freeRtrImages(root, sources)
	if err != nil {
		return interoplab.Suite{}, err
	}
	vppImages, err := vppDeploymentImages(root, sources)
	if err != nil {
		return interoplab.Suite{}, err
	}
	return interoplab.Suite{
		SuffixVariable:     environment.SuffixVariable,
		Docker:             interoplab.NewDocker(),
		Preflight:          interoplab.StageBinaries(root, options.NoBuild, LabBinaries()...),
		StagedZe:           interoplab.StagedZePath(root, LabBinaries()),
		KernelCapabilities: interoplab.KernelCapabilitiesNone(),
		// Image order: registered suite images, the configured FRR image,
		// per-scenario pinned FRR images, freeRouter when selected, and VPP when
		// a selected scenario uses VPP.
		Images: slices.Concat(interoplab.SuiteImages(imageOwner, interoplab.ImageContext{Root: root}),
			[]interoplab.ImageBuild{{Name: peerFRR, Tag: environment.Image, Pull: true, Required: true}}, pinned, freeRtr, vppImages),
		Scenarios:      plans,
		NoBuild:        options.NoBuild,
		ImagesOnDemand: options.Scenario != "",
		Checkout:       root,
	}, nil
}

func setupFailure(err error) interoplab.SuiteReport {
	return interoplab.SuiteReport{SetupError: err.Error(), Code: 1}
}

// pinnedFRRImages declares one pulled image for each FRR release a selected
// scenario pins in its frrImageFile, once per release. Each is optional: a pin
// that cannot be pulled fails its own scenario, not the rest of the suite.
func pinnedFRRImages(sources []interoplab.ScenarioSource) ([]interoplab.ImageBuild, error) {
	var images []interoplab.ImageBuild
	seen := make(map[string]bool)
	for _, source := range sources {
		reference, err := scenarioFRRReference(source.Directory)
		if err != nil {
			return nil, err
		}
		if reference == "" {
			continue
		}
		if seen[reference] {
			continue
		}
		seen[reference] = true
		images = append(images, interoplab.ImageBuild{Name: frrImageName(reference), Tag: reference, Pull: true})
	}
	return images, nil
}
