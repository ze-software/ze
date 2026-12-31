// Design: docs/contributing/preview-artifacts.md -- prove which preview artifacts carry VPP.
// Related: vpp.go -- the record these checks compare each artifact with.
package buildpreview

import (
	"debug/elf"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/ze-software/ze/internal/appliance"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// The two variables internal/component/vpp/bundle_embed.go fills. A binary built
// without VPPRuntimeBuildTag does not compile that file and has neither symbol.
const (
	vppManifestSymbol = "github.com/ze-software/ze/internal/component/vpp.embeddedVPPManifest"
	vppArchiveSymbol  = "github.com/ze-software/ze/internal/component/vpp.embeddedVPPArchive"
)

// inspectVPP proves from the bytes of a binary that it embeds the bundle source
// records for arch, or that it embeds none when source records no VPP. It never
// runs the binary.
func inspectVPP(file *elf.File, arch string, source Source) error {
	tagged := slices.Contains(source.Tags, appliance.VPPRuntimeBuildTag)
	if source.VPP == nil {
		if tagged {
			return fmt.Errorf("the source has the tag %s and records no VPP", appliance.VPPRuntimeBuildTag)
		}
		for _, symbol := range []string{vppManifestSymbol, vppArchiveSymbol} {
			_, found, err := elfSliceSum(file, symbol)
			if err != nil {
				return err
			}
			if found {
				return errors.New("this binary must carry no VPP, and it embeds a VPP bundle")
			}
		}
		return nil
	}
	if !tagged {
		return fmt.Errorf("the source records VPP and lacks the tag %s", appliance.VPPRuntimeBuildTag)
	}
	index := slices.IndexFunc(source.VPP.Bundles, func(bundle VPPBundle) bool { return bundle.Arch == arch })
	if index < 0 {
		return fmt.Errorf("the source records no VPP bundle for %s", arch)
	}
	bundle := source.VPP.Bundles[index]
	for _, part := range []struct{ name, symbol, want string }{
		{"manifest", vppManifestSymbol, bundle.ManifestSHA256},
		{kindArchive, vppArchiveSymbol, bundle.ArchiveSHA256},
	} {
		sum, found, err := elfSliceSum(file, part.symbol)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("the binary embeds no VPP bundle %s", part.name)
		}
		if sum != part.want {
			return fmt.Errorf("the VPP bundle %s in the binary has SHA-256 %s, not the pinned %s", part.name, sum, part.want)
		}
	}
	return nil
}

// checkVPPOffer checks the pin and the source archives of a bundle, and answers
// the pin. sources holds the digest of each source archive by file name, which
// the caller already compared with the file.
//
// The pin is one of the captured inputs, so the source digest covers it, and
// through it every bundle digest the binaries are compared with.
func checkVPPOffer(output, pinFile string, sources map[string]string, source Source) (*buildrelease.VPPBundlePin, error) {
	want, err := inputSum(source, buildrelease.VPPBundlePinFile)
	if err != nil {
		return nil, err
	}
	if pinFile != vppPinName {
		return nil, fmt.Errorf("the preview does not hold the VPP pin %s", vppPinName)
	}
	if err := verifySum(output, pinFile, want); err != nil {
		return nil, fmt.Errorf("the VPP pin differs from the captured %s: %w", buildrelease.VPPBundlePinFile, err)
	}
	body, err := regularFile(output, pinFile, bundleMetadataLimit)
	if err != nil {
		return nil, err
	}
	pin, err := buildrelease.ParseVPPBundlePin(body)
	if err != nil {
		return nil, fmt.Errorf("the VPP pin %s: %w", pinFile, err)
	}
	record, err := describeVPP(pin)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(record, source.VPP) {
		return nil, errors.New("the VPP the manifest records differs from the VPP pin")
	}
	if !slices.Contains(source.Tags, appliance.VPPRuntimeBuildTag) {
		return nil, fmt.Errorf("the preview was not built with the tag %s, so it carries no VPP", appliance.VPPRuntimeBuildTag)
	}
	for _, archive := range pin.Sources {
		if sources[archive.Name] != archive.SHA256 {
			return nil, fmt.Errorf("the VPP source archive %s is missing or differs from the VPP pin", archive.Name)
		}
	}
	if len(sources) != len(pin.Sources) {
		return nil, errors.New("the preview holds a VPP source archive that the VPP pin does not name")
	}
	return pin, nil
}
