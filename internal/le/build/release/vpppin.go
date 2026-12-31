// Design: docs/architecture/appliance/release-build.md -- the committed VPP pin every Linux release target needs.
// Related: vppbundle.go -- fetches the assets the pin names; vpppin_write.go -- writes the pin from built bundles.
package buildrelease

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VPPBundlePinFile is the pin's path from the repository root. Build and
// Rebuild read it from the tree of the tag they build, so the maintainer's
// build and the CI rebuild embed the same VPP.
const VPPBundlePinFile = "deploy/release/vpp-bundle.json"

const vppPinWhy = "Every Linux build of Ze carries Ze's own VPP, so a release target or a nightly preview is refused without a pin that matches its source. " +
	"Build the bundle of each architecture on a host of that architecture, write the pin with './le build release vpp-pin', commit it, and build that commit. " +
	"The steps are in docs/contributing/releasing.md, section 'The VPP pin'"

// vppPinRefusal refuses a pin for arch. The fix builds the bundle, or finds it
// in the cache, which is the first step of writing a pin.
func vppPinRefusal(cause error, problem, arch string) error {
	return opererr.Wrap(cause, problem, vppPinWhy, appliance.VPPBundleBuildCommand(arch, ""))
}

// LoadVPPBundlePin reads the pin in srcDir, and refuses one that is absent,
// malformed, or written for other VPP build inputs than srcDir holds. srcDir is
// the extracted tree of the tag for a release, and the checkout for a nightly
// preview. targets are the targets requested; each Linux one MUST have an entry.
// Each refusal is an opererr.Error whose fix is the command to run.
func LoadVPPBundlePin(srcDir string, targets []Target) (*VPPBundlePin, error) {
	body, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(VPPBundlePinFile))) //nolint:gosec // G304: fixed repository path inside the extracted tag
	if errors.Is(err, fs.ErrNotExist) {
		return nil, vppPinRefusal(nil, "the source being built has no VPP pin at "+VPPBundlePinFile, archAMD64)
	}
	if err != nil {
		return nil, vppPinRefusal(err, "cannot read the VPP pin "+VPPBundlePinFile, archAMD64)
	}
	pin, err := ParseVPPBundlePin(body)
	if err != nil {
		return nil, vppPinRefusal(err, "the VPP pin "+VPPBundlePinFile+" is not usable", archAMD64)
	}
	for i := range targets {
		if targets[i].OS != osLinux {
			continue
		}
		if err := checkPinMatchesTree(srcDir, pin, targets[i]); err != nil {
			return nil, err
		}
	}
	return pin, nil
}

// pinnedBundleFor answers the bundle pin names for a Linux target, and refuses
// a target it does not name: a Linux build never goes out without VPP.
func pinnedBundleFor(pin *VPPBundlePin, target Target) (VPPPinnedBundle, error) {
	if pin == nil {
		return VPPPinnedBundle{}, vppPinRefusal(nil, "no VPP pin was given for "+target.Pair(), target.Arch)
	}
	pinned, ok := pin.Bundles[target.Pair()]
	if !ok {
		return VPPPinnedBundle{}, vppPinRefusal(nil, "the VPP pin has no bundle for "+target.Pair(), target.Arch)
	}
	return pinned, nil
}

// checkPinMatchesTree refuses a pinned bundle built from other inputs than
// srcDir holds. The bundle key covers the VPP commit and every patch, and also
// the build recipe and the plugin list, which the patch digest leaves out.
func checkPinMatchesTree(srcDir string, pin *VPPBundlePin, target Target) error {
	pinned, err := pinnedBundleFor(pin, target)
	if err != nil {
		return err
	}
	key, err := appliance.VPPBundleCacheKey(srcDir, target.Arch, "")
	if err != nil {
		return vppPinRefusal(err, "cannot read the VPP source pin and patches of the source being built", target.Arch)
	}
	if pin.SourceCommit != key.Commit {
		return stalePinRefusal(target, "VPP commit", pin.SourceCommit, key.Commit)
	}
	if pin.PatchDigest != key.PatchDigest {
		return stalePinRefusal(target, "VPP patches", pin.PatchDigest, key.PatchDigest)
	}
	if pinned.Key != key.Key {
		return stalePinRefusal(target, "VPP build recipe or plugin list", pinned.Key, key.Key)
	}
	return nil
}

func stalePinRefusal(target Target, what, pinned, tree string) error {
	return vppPinRefusal(
		errors.New("pin "+pinned+", source "+tree),
		"the VPP pin for "+target.Pair()+" is out of date: the "+what+" changed after "+VPPBundlePinFile+" was written",
		target.Arch,
	)
}

// ParseVPPBundlePin decodes a pin file. It refuses an unknown key, so a
// misspelled field is never read as an absent one.
func ParseVPPBundlePin(body []byte) (*VPPBundlePin, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var pin VPPBundlePin
	if err := decoder.Decode(&pin); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("it holds more than one JSON value")
	}
	if err := validateVPPBundlePin(&pin); err != nil {
		return nil, err
	}
	return &pin, nil
}

func validateVPPBundlePin(pin *VPPBundlePin) error {
	for _, field := range []struct{ name, value string }{
		{"version", pin.Version},
		{"source-commit", pin.SourceCommit},
		{"patch-digest", pin.PatchDigest},
	} {
		if strings.TrimSpace(field.value) == "" {
			return errors.New("it has no " + field.name)
		}
	}
	if len(pin.Sources) == 0 {
		return errors.New("it names no source archives, which the LGPL libraries in the bundle require")
	}
	if len(pin.Licenses) == 0 {
		return errors.New("it names no component licences")
	}
	for pair, bundle := range pin.Bundles {
		if bundle.Key == "" {
			return errors.New("the bundle for " + pair + " has no bundle-key")
		}
		if err := validatePinnedAsset(bundle.ArchiveName, bundle.ArchiveURL, bundle.ArchiveSHA256); err != nil {
			return err
		}
		if err := validatePinnedAsset(bundle.ManifestName, bundle.ManifestURL, bundle.ManifestSHA256); err != nil {
			return err
		}
	}
	names := make(map[string]bool, len(pin.Sources))
	for _, source := range pin.Sources {
		if err := validatePinnedAsset(source.Name, source.URL, source.SHA256); err != nil {
			return err
		}
		if names[source.Name] {
			return errors.New("it names source archive " + source.Name + " twice")
		}
		names[source.Name] = true
	}
	for _, license := range pin.Licenses {
		if license.Component == "" {
			return errors.New("a licence entry names no component")
		}
		if license.License == "" {
			return errors.New("component " + license.Component + " has no licence")
		}
	}
	return nil
}

func validatePinnedAsset(name, rawURL, digest string) error {
	if err := validatePayloadFilename(name); err != nil {
		return err
	}
	if rawURL == "" {
		return errors.New("asset " + name + " has no URL")
	}
	if !isLowerHexSHA256(digest) {
		return errors.New("asset " + name + " has no lowercase SHA-256 digest")
	}
	return nil
}
