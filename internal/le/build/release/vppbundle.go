// Design: docs/architecture/appliance/release-build.md -- pinned VPP release bundle fetch and LGPL source asset staging.
// Related: build.go -- stages embedded bundle before Linux target compiles and publishes source assets.
// Related: vpppin.go -- reads the committed pin these functions fetch from.
package buildrelease

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// VPPRuntimeBuildTag is passed when compiling Linux release binaries that
	// embed a digest-pinned VPP bundle (`spec-vpp-embedded-runtime` AC-24).
	VPPRuntimeBuildTag = "ze_vpp_runtime"

	artifactKindSource = "vpp-source"

	embeddedBundleRelDir  = "internal/component/vpp/embedded"
	embeddedManifestName  = programbundle.ManifestFileName
	embeddedArchiveName   = "vpp-bundle.tar.zst"
	vppAssetFetchTimeout  = 10 * time.Minute
	vppBundleRefetchCmd   = "./le build vpp bundle"
	vppSourceCopyFilename = "invalid VPP source archive name"
)

// VPPPinnedBundle identifies the pinned bundle archive and manifest for one
// Linux architecture.
type VPPPinnedBundle struct {
	// Key is the bundle cache key (appliance.VPPBundleKey.Key) of the inputs
	// the bundle was built from. The pin file is refused when the tree being
	// built has another one.
	Key            string `json:"bundle-key"`
	ArchiveName    string `json:"archive-name"`
	ArchiveURL     string `json:"archive-url"`
	ArchiveSHA256  string `json:"archive-sha256"`
	ManifestName   string `json:"manifest-name"`
	ManifestURL    string `json:"manifest-url"`
	ManifestSHA256 string `json:"manifest-sha256"`
}

// VPPPinnedSource identifies one LGPL source archive published as a release
// asset beside the binaries when Ze ships VPP (AC-25).
type VPPPinnedSource struct {
	Name      string `json:"name"`
	Component string `json:"component"`
	License   string `json:"license"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
}

// VPPComponentLicense records attribution metadata written into the package
// copyright file when Ze ships VPP (AC-24).
type VPPComponentLicense struct {
	Component string `json:"component"`
	License   string `json:"license"`
	Copyright string `json:"copyright,omitempty"`
	Text      string `json:"text"`
}

// VPPBundlePin names the digest-verified VPP bundle and LGPL source archives
// fetched by release builds and CI rebuilds (N-9 (a), AC-25). Its JSON form is
// VPPBundlePinFile. Version is the one the bundle manifests carry, and Bundles
// is keyed by target pair ("linux/amd64").
type VPPBundlePin struct {
	Version      string                     `json:"version"`
	SourceCommit string                     `json:"source-commit"`
	PatchDigest  string                     `json:"patch-digest"`
	Bundles      map[string]VPPPinnedBundle `json:"bundles"`
	Sources      []VPPPinnedSource          `json:"sources"`
	Licenses     []VPPComponentLicense      `json:"licenses"`
}

// VPPAssetFetcher downloads one pinned release asset from rawURL into destPath.
type VPPAssetFetcher func(ctx context.Context, rawURL, destPath string) error

// DefaultVPPAssetFetcher resolves file:// and https:// asset URLs to destPath.
func DefaultVPPAssetFetcher(ctx context.Context, rawURL, destPath string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return opererr.Wrap(
			err,
			"invalid VPP asset URL "+rawURL,
			"Pinned VPP release assets must use an https:// or file:// URL.",
			vppBundleRefetchCmd,
		)
	}
	switch parsed.Scheme {
	case "file":
		srcPath := filepath.FromSlash(parsed.Path)
		info, statErr := os.Lstat(srcPath)
		if statErr != nil {
			return opererr.Wrap(
				statErr,
				"cannot read local VPP asset "+srcPath,
				"Pinned VPP bundle files must exist before assembling a VPP release.",
				vppBundleRefetchCmd,
			)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return opererr.New(
				"refusing symlinked VPP asset "+srcPath,
				"Pinned VPP release assets must be regular files.",
				vppBundleRefetchCmd,
			)
		}
		in, openErr := os.Open(srcPath) //nolint:gosec // G304: verified local file:// URL for release asset staging
		if openErr != nil {
			return openErr
		}
		defer in.Close() //nolint:errcheck // read-only input stream
		return writeStreamToDest(in, destPath)
	case "https":
		reqCtx, cancel := context.WithTimeout(ctx, vppAssetFetchTimeout)
		defer cancel()
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, http.NoBody) //nolint:gosec // G107: URL comes from pinned release manifest
		if reqErr != nil {
			return reqErr
		}
		resp, respErr := http.DefaultClient.Do(req) //nolint:gosec // G704: pinned release asset fetch over HTTPS
		if respErr != nil {
			return respErr
		}
		defer resp.Body.Close() //nolint:errcheck // HTTP response stream
		if resp.StatusCode != http.StatusOK {
			var tb textbuf.Buffer
			tb.Str("fetching ").Str(rawURL).Str(" returned HTTP ").Int(int64(resp.StatusCode))
			return opererr.New(
				tb.String(),
				"Release builds require reachable pinned VPP assets.",
				vppBundleRefetchCmd,
			)
		}
		return writeStreamToDest(resp.Body, destPath)
	default:
		return opererr.New(
			"unsupported VPP asset URL scheme "+parsed.Scheme,
			"Pinned VPP release assets support only https:// and file:// URLs.",
			vppBundleRefetchCmd,
		)
	}
}

func writeStreamToDest(r io.Reader, destPath string) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec // G304: destination inside controlled staging or output dir
	if err != nil {
		return err
	}
	if _, copyErr := io.Copy(out, r); copyErr != nil {
		_ = out.Close()
		return copyErr
	}
	if syncErr := out.Sync(); syncErr != nil {
		_ = out.Close()
		return syncErr
	}
	return out.Close()
}

// FetchPinnedVPPAsset downloads rawURL into destPath through fetcher (or
// DefaultVPPAssetFetcher when nil) and refuses any SHA-256 mismatch naming both
// expected and actual digests alongside the re-fetch command (AC-25).
func FetchPinnedVPPAsset(
	ctx context.Context,
	fetcher VPPAssetFetcher,
	label, rawURL, expectedSHA256, destPath, refetchCmd string,
) (string, error) {
	want := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !isLowerHexSHA256(want) {
		return "", opererr.New(
			"invalid pinned SHA-256 digest for "+label+": "+expectedSHA256,
			"Every pinned VPP bundle and source archive must declare a 64-character lowercase SHA-256 digest.",
			refetchCmd,
		)
	}
	if strings.TrimSpace(rawURL) == "" {
		return "", opererr.New(
			"missing URL for pinned VPP asset "+label,
			"Every pinned VPP release asset must declare a fetch URL (N-9).",
			refetchCmd,
		)
	}
	if refetchCmd == "" {
		refetchCmd = vppBundleRefetchCmd
	}
	if fetcher == nil {
		fetcher = DefaultVPPAssetFetcher
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".vpp-fetch-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if fetchErr := fetcher(ctx, rawURL, tmpPath); fetchErr != nil {
		return "", opererr.Wrap(
			fetchErr,
			"failed fetching "+label+" from "+rawURL,
			"Release builds require every pinned VPP bundle and source archive to be fetched by digest without rebuilding VPP.",
			refetchCmd,
		)
	}
	got, err := verifyFetchedFileDigest(tmpPath, label, want, refetchCmd)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil { //nolint:gosec // G302: embedded/released non-executable asset
		return "", err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", err
	}
	cleanupTmp = false
	return got, nil
}

func verifyFetchedFileDigest(path, label, want, refetchCmd string) (string, error) {
	got, err := FileSHA256(path)
	if err != nil {
		return "", err
	}
	if got != want {
		var problem textbuf.Buffer
		problem.Str("digest mismatch for ").Str(label).Str(": expected ").Str(want).Str(", got ").Str(got)
		return "", opererr.New(
			problem.String(),
			"Release builds refuse VPP assets whose SHA-256 digest differs from the release pin.",
			refetchCmd,
		)
	}
	return got, nil
}

// StageEmbeddedVPPBundle fetches and SHA-256-verifies the pinned manifest and
// zstd archive for target into srcDir/internal/component/vpp/embedded/. It
// returns staged=false without reading any VPP input for a non-Linux target,
// and refuses a Linux target that pin does not name: every Linux build carries
// VPP (AC-25).
func StageEmbeddedVPPBundle(
	ctx context.Context,
	srcDir string,
	target Target,
	pin *VPPBundlePin,
	fetcher VPPAssetFetcher,
) (bool, error) {
	if target.OS != osLinux {
		return false, nil
	}
	pinned, err := pinnedBundleFor(pin, target)
	if err != nil {
		return false, err
	}

	embedDir := filepath.Join(srcDir, filepath.FromSlash(embeddedBundleRelDir))
	manifestDest := filepath.Join(embedDir, embeddedManifestName)
	archiveDest := filepath.Join(embedDir, embeddedArchiveName)

	manifestCmd := "fetch " + pinned.ManifestURL + " --sha256 " + pinned.ManifestSHA256
	if _, err := FetchPinnedVPPAsset(ctx, fetcher, "VPP manifest "+target.Pair(), pinned.ManifestURL, pinned.ManifestSHA256, manifestDest, manifestCmd); err != nil {
		return false, err
	}

	rawManifest, err := os.ReadFile(manifestDest) //nolint:gosec // G304: freshly verified manifest inside staging dir
	if err != nil {
		return false, err
	}
	parsed, err := programbundle.ParseManifest(rawManifest)
	if err != nil {
		return false, opererr.Wrap(
			err,
			"invalid pinned VPP manifest for "+target.Pair(),
			"Staged VPP manifest failed validation.",
			vppBundleRefetchCmd,
		)
	}
	if err := checkPinnedManifestIdentity(parsed, pin, target); err != nil {
		return false, err
	}

	archiveCmd := "fetch " + pinned.ArchiveURL + " --sha256 " + pinned.ArchiveSHA256
	if _, err := FetchPinnedVPPAsset(ctx, fetcher, "VPP bundle archive "+target.Pair(), pinned.ArchiveURL, pinned.ArchiveSHA256, archiveDest, archiveCmd); err != nil {
		_ = CleanStagedEmbeddedVPPBundle(srcDir)
		return false, err
	}
	return true, nil
}

func checkPinnedManifestIdentity(parsed *programbundle.Manifest, pin *VPPBundlePin, target Target) error {
	mismatch := parsed.Version != pin.Version
	if parsed.SourceCommit != pin.SourceCommit {
		mismatch = true
	}
	if parsed.PatchDigest != pin.PatchDigest {
		mismatch = true
	}
	if parsed.Arch != target.Arch {
		mismatch = true
	}
	if !mismatch {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("VPP manifest identity mismatch for ").Str(target.Pair()).
		Str(": got ").Str(parsed.Version).Byte('/').Str(parsed.Arch).Byte('/').Str(parsed.SourceCommit).Byte('/').Str(parsed.PatchDigest).
		Str(", want ").Str(pin.Version).Byte('/').Str(target.Arch).Byte('/').Str(pin.SourceCommit).Byte('/').Str(pin.PatchDigest)
	return opererr.New(
		problem.String(),
		"The staged VPP manifest must match the release pin identity and target architecture.",
		vppBundleRefetchCmd,
	)
}

// CleanStagedEmbeddedVPPBundle removes staged VPP bundle payload files from
// srcDir between per-target compilations.
func CleanStagedEmbeddedVPPBundle(srcDir string) error {
	embedDir := filepath.Join(srcDir, filepath.FromSlash(embeddedBundleRelDir))
	for _, name := range []string{embeddedManifestName, embeddedArchiveName} {
		err := os.Remove(filepath.Join(embedDir, name))
		if err == nil {
			continue
		}
		if os.IsNotExist(err) {
			continue
		}
		return err
	}
	return nil
}

// CopyPinnedVPPSources fetches and SHA-256-verifies each LGPL source archive
// pinned by pin into outputDir and returns release ArtifactRecords so every
// source archive is recorded in checksums.txt and SHA256SUMS (AC-25).
func CopyPinnedVPPSources(
	ctx context.Context,
	outputDir string,
	pin *VPPBundlePin,
	fetcher VPPAssetFetcher,
) ([]ArtifactRecord, error) {
	if pin == nil {
		return nil, nil
	}
	if len(pin.Sources) == 0 {
		return nil, nil
	}

	sorted := slices.Clone(pin.Sources)
	slices.SortFunc(sorted, func(a, b VPPPinnedSource) int {
		return strings.Compare(a.Name, b.Name)
	})

	records := make([]ArtifactRecord, 0, len(sorted))
	for _, src := range sorted {
		if err := validatePayloadFilename(src.Name); err != nil {
			return nil, opererr.Wrap(err, vppSourceCopyFilename+": "+src.Name, "LGPL source archive names must be safe release payload filenames.", vppBundleRefetchCmd)
		}
		destPath := filepath.Join(outputDir, src.Name)
		refetchCmd := "fetch " + src.URL + " --sha256 " + src.SHA256
		sum, err := FetchPinnedVPPAsset(ctx, fetcher, "VPP source archive "+src.Name, src.URL, src.SHA256, destPath, refetchCmd)
		if err != nil {
			return nil, err
		}
		records = append(records, ArtifactRecord{
			Name:   src.Name,
			Kind:   artifactKindSource,
			SHA256: sum,
		})
	}
	return records, nil
}
