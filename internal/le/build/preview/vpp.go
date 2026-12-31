// Design: docs/contributing/preview-artifacts.md -- the pinned VPP every preview download carries.
// Related: check_vpp.go -- proves that each artifact holds the VPP recorded here.
package buildpreview

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// The kinds of artifact VPP adds to a preview. The pin and the source archives
// belong to no platform, so their OS and Arch are empty.
const (
	// kindLabBinary is the arm64 daemon without VPP that the website's router
	// lab runs in a visitor's browser. Nobody installs it.
	kindLabBinary = "lab-binary"
	// kindVPPPin is the VPP pin the preview was built from, byte for byte.
	kindVPPPin = "vpp-pin"
	// kindVPPSource is a source archive of an LGPL library in the VPP bundle.
	kindVPPSource = "vpp-source"
)

// labArch is the architecture of the machine the router lab emulates.
const labArch = archARM64

// vppPinName is the name the pin has in a preview bundle.
var vppPinName = path.Base(buildrelease.VPPBundlePinFile)

// VPP records the VPP that each binary of a preview carries, the router lab's
// binary excepted. The values are those of the captured pin.
type VPP struct {
	Version      string      `json:"version"`
	SourceCommit string      `json:"source-commit"`
	PatchDigest  string      `json:"patch-digest"`
	Bundles      []VPPBundle `json:"bundles"`
}

// VPPBundle holds the digests of the two files one architecture embeds.
type VPPBundle struct {
	Arch           string `json:"arch"`
	ManifestSHA256 string `json:"manifest-sha256"`
	ArchiveSHA256  string `json:"archive-sha256"`
}

// describeVPP answers the record of pin's VPP. It refuses a pin that lacks the
// bundle of an architecture a preview is built for.
func describeVPP(pin *buildrelease.VPPBundlePin) (*VPP, error) {
	record := &VPP{Version: pin.Version, SourceCommit: pin.SourceCommit, PatchDigest: pin.PatchDigest}
	for _, arch := range []string{archAMD64, archARM64} {
		bundle, found := pin.Bundles[targetOS+"/"+arch]
		if !found {
			return nil, fmt.Errorf("the VPP pin %s has no bundle for %s/%s", buildrelease.VPPBundlePinFile, targetOS, arch)
		}
		record.Bundles = append(record.Bundles, VPPBundle{Arch: arch, ManifestSHA256: bundle.ManifestSHA256, ArchiveSHA256: bundle.ArchiveSHA256})
	}
	return record, nil
}

// withoutVPP answers the identity of the router lab's binary: the same source,
// built without the tag that embeds VPP.
func (s Source) withoutVPP() Source {
	s.Tags = slices.DeleteFunc(slices.Clone(s.Tags), func(tag string) bool { return tag == appliance.VPPRuntimeBuildTag })
	s.VPP = nil
	return s
}

// pinRefusal marks a refusal of the VPP pin. Its cause already names the command
// that fixes it, so runPreview reports the cause alone.
type pinRefusal struct{ cause *opererr.Error }

func (r *pinRefusal) Error() string { return r.cause.Error() }

func (r *pinRefusal) Unwrap() error { return r.cause }

// operatorRefusal answers r as the operator reads it, with its fix last.
func operatorRefusal(r *pinRefusal) *opererr.Error { return r.cause }

// loadPin reads the VPP pin of the checkout, and refuses one that is absent or
// that was written for other VPP sources than the checkout holds.
func loadPin(root string) (*buildrelease.VPPBundlePin, error) {
	var targets []buildrelease.Target
	for _, arch := range []string{archAMD64, archARM64} {
		target, err := buildrelease.LookupTarget(targetOS, arch)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	pin, err := buildrelease.LoadVPPBundlePin(root, targets)
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return nil, &pinRefusal{cause: refusal}
	}
	if err != nil {
		return nil, err
	}
	return pin, nil
}

// stagedVPP is the pinned VPP of one preview, ready to embed. overlays holds, by
// architecture, the overlay file whose bundle has the digests of the pin.
type stagedVPP struct {
	pin      *buildrelease.VPPBundlePin
	overlays map[string]string
	fetch    buildrelease.VPPAssetFetcher
}

// stageVPP puts the bundle of each architecture in work, from the cache or by the
// pinned download, and writes the overlay each build embeds it through. It reads
// the pin first, so a missing or stale one is refused before any download.
//
// The cache can hold a bundle this host compiled, whose bytes can differ from the
// published one. Each file is compared with the pin, and fetched again when it
// differs, so a preview embeds the bytes its manifest names. The cache entry stays.
func stageVPP(ctx context.Context, root, work string) (stagedVPP, error) {
	pin, err := loadPin(root)
	if err != nil {
		return stagedVPP{}, err
	}
	cached := map[string]cachedVPPFile{}
	staged := stagedVPP{pin: pin, overlays: map[string]string{}, fetch: cachedVPPFetcher(cached)}
	for _, arch := range []string{archAMD64, archARM64} {
		download, err := appliance.PinnedVPPBundle(root, arch)
		if err != nil {
			return stagedVPP{}, fmt.Errorf("select the VPP bundle for %s: %w", arch, err)
		}
		entry, err := download.Download(ctx)
		if err != nil {
			return stagedVPP{}, fmt.Errorf("get the VPP bundle for %s: %w", arch, err)
		}
		bundle := pin.Bundles[targetOS+"/"+arch]
		cached[bundle.ManifestURL] = cachedVPPFile{path: entry.ManifestPath, sha256: bundle.ManifestSHA256}
		cached[bundle.ArchiveURL] = cachedVPPFile{path: entry.ArchivePath, sha256: bundle.ArchiveSHA256}
		for _, source := range pin.Sources {
			cached[source.URL] = cachedVPPFile{path: filepath.Join(entry.SourcesDir, source.Name), sha256: source.SHA256}
		}
		embed := appliance.VPPBundleEntry{
			ManifestPath: filepath.Join(work, arch, appliance.VPPBundleManifestName),
			ArchivePath:  filepath.Join(work, arch, appliance.VPPBundleArchiveName),
		}
		for _, asset := range []struct{ url, sha256, dest string }{
			{bundle.ManifestURL, bundle.ManifestSHA256, embed.ManifestPath},
			{bundle.ArchiveURL, bundle.ArchiveSHA256, embed.ArchivePath},
		} {
			if _, err := buildrelease.FetchPinnedVPPAsset(ctx, staged.fetch, "the VPP bundle for "+arch, asset.url, asset.sha256, asset.dest, "curl -fLO "+asset.url); err != nil {
				return stagedVPP{}, err
			}
		}
		overlay := filepath.Join(work, arch+"-overlay.json")
		if err := appliance.WriteVPPOverlay(overlay, embed); err != nil {
			return stagedVPP{}, err
		}
		staged.overlays[arch] = overlay
	}
	return staged, nil
}

// cachedVPPFile is a file of the VPP cache that may hold a pinned asset.
type cachedVPPFile struct {
	path   string
	sha256 string
}

// cachedVPPFetcher fetches a pinned asset from the cache when the file there has
// the pinned digest, and from its URL when the cache has no such file or holds
// other bytes. cached is keyed by URL and may be filled after the call.
func cachedVPPFetcher(cached map[string]cachedVPPFile) buildrelease.VPPAssetFetcher {
	return func(ctx context.Context, rawURL, dest string) error {
		file, found := cached[rawURL]
		if !found {
			return buildrelease.DefaultVPPAssetFetcher(ctx, rawURL, dest)
		}
		sum, err := fileSum(file.path)
		if errors.Is(err, fs.ErrNotExist) {
			return buildrelease.DefaultVPPAssetFetcher(ctx, rawURL, dest)
		}
		if err != nil {
			return err
		}
		if sum != file.sha256 {
			return buildrelease.DefaultVPPAssetFetcher(ctx, rawURL, dest)
		}
		local := url.URL{Scheme: "file", Path: filepath.ToSlash(file.path)}
		return buildrelease.DefaultVPPAssetFetcher(ctx, local.String(), dest)
	}
}

// writeVPPOffer puts the pin and the source archives of the LGPL libraries in the
// bundle, as a release publishes them beside its binaries. The pin must be the
// captured one: the checker reads the licences and the digests from it.
func writeVPPOffer(ctx context.Context, root, output string, staged stagedVPP, manifest *Manifest) error {
	body, err := packageInput(root, buildrelease.VPPBundlePinFile, manifest.Source)
	if err != nil {
		return err
	}
	pinPath := filepath.Join(output, vppPinName)
	if err := os.WriteFile(pinPath, body, 0o644); err != nil { //nolint:gosec // G306: the pin is part of a published download
		return err
	}
	sum, err := fileSum(pinPath)
	if err != nil {
		return err
	}
	manifest.Artifacts = append(manifest.Artifacts, Artifact{File: vppPinName, Kind: kindVPPPin, SHA256: sum})
	records, err := buildrelease.CopyPinnedVPPSources(ctx, output, staged.pin, staged.fetch)
	if err != nil {
		return err
	}
	for _, record := range records {
		manifest.Artifacts = append(manifest.Artifacts, Artifact{File: record.Name, Kind: kindVPPSource, SHA256: record.SHA256})
	}
	return nil
}
