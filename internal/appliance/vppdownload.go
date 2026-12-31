// Design: docs/architecture/appliance/build-artifacts.md -- the ready-built VPP bundle a checkout pins.
// Related: vppbundle.go -- the cache key, the validation and the publication a download goes through.
package appliance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/network"
)

// VPPBundlePinRel is the checkout-relative file that names the ready-built VPP
// bundles. `./le build release vpp-pin` writes it (internal/le/build/release),
// and TestVPPDownloadReadsTheReleasePin holds the two packages to one file and
// one format.
const VPPBundlePinRel = "deploy/release/vpp-bundle.json"

// vppAssetBytesMax bounds one download. The bundle is about 20 MB.
const vppAssetBytesMax int64 = 1 << 30

var (
	// ErrVPPPinAbsent means the checkout names no ready-built bundle.
	ErrVPPPinAbsent = errors.New("this checkout names no ready-built VPP bundle in " + VPPBundlePinRel)
	// ErrVPPPinStale means the ready-built bundle came from other VPP sources,
	// patches or build recipe than the checkout holds.
	ErrVPPPinStale = errors.New("the ready-built VPP bundle that " + VPPBundlePinRel + " names was built from other VPP sources than this checkout holds")
)

// vppPinFile is the part of the pin a download reads. The release build owns
// the whole format, and refuses a malformed pin before a release.
type vppPinFile struct {
	Bundles map[string]struct {
		Key            string `json:"bundle-key"`
		ArchiveURL     string `json:"archive-url"`
		ArchiveSHA256  string `json:"archive-sha256"`
		ManifestURL    string `json:"manifest-url"`
		ManifestSHA256 string `json:"manifest-sha256"`
	} `json:"bundles"`
	Sources []struct {
		Name   string `json:"name"`
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
	} `json:"sources"`
}

// vppAsset is one file of a pin: where it is fetched from, its digest, and its
// path inside the cache entry.
type vppAsset struct {
	url    string
	sha256 string
	rel    string
}

// PinnedVPPDownload is a ready-built bundle that matches the checkout. Only
// PinnedVPPBundle builds one. The zero value names no file, and its Download
// answers ErrVPPPinAbsent.
type PinnedVPPDownload struct {
	entry  VPPBundleEntry
	assets []vppAsset
}

// PinnedVPPBundle answers the ready-built bundle root's pin names for arch
// (empty is the host's). It reads the checkout only and opens no connection.
// It answers ErrVPPPinAbsent when there is no pin, or no bundle for arch, and
// ErrVPPPinStale when the bundle was built from other inputs than root holds.
func PinnedVPPBundle(root, arch string) (PinnedVPPDownload, error) {
	key, err := VPPBundleCacheKey(root, arch, VPPBundlePlatformDefault)
	if err != nil {
		return PinnedVPPDownload{}, err
	}
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(VPPBundlePinRel))) //nolint:gosec // G304: fixed path inside the checkout
	if errors.Is(err, fs.ErrNotExist) {
		return PinnedVPPDownload{}, ErrVPPPinAbsent
	}
	if err != nil {
		return PinnedVPPDownload{}, fmt.Errorf("read the VPP pin: %w", err)
	}
	var pin vppPinFile
	if err := json.Unmarshal(body, &pin); err != nil {
		return PinnedVPPDownload{}, unusableVPPPin(err)
	}
	pinned, ok := pin.Bundles["linux/"+key.Arch]
	if !ok {
		return PinnedVPPDownload{}, fmt.Errorf("%w for linux/%s", ErrVPPPinAbsent, key.Arch)
	}
	// The key covers the VPP commit, every patch, the build recipe and the
	// plugin list, so one comparison finds each way the pin can be stale.
	if pinned.Key != key.Key {
		return PinnedVPPDownload{}, ErrVPPPinStale
	}
	assets := []vppAsset{
		{url: pinned.ManifestURL, sha256: pinned.ManifestSHA256, rel: VPPBundleManifestName},
		{url: pinned.ArchiveURL, sha256: pinned.ArchiveSHA256, rel: VPPBundleArchiveName},
	}
	for _, source := range pin.Sources {
		if !validNameRe.MatchString(source.Name) {
			return PinnedVPPDownload{}, unusableVPPPin(fmt.Errorf("source archive %q is not a plain file name", source.Name))
		}
		assets = append(assets, vppAsset{url: source.URL, sha256: source.SHA256, rel: filepath.Join(VPPBundleSourcesDir, source.Name)})
	}
	for _, asset := range assets {
		if err := asset.check(); err != nil {
			return PinnedVPPDownload{}, unusableVPPPin(err)
		}
	}
	return PinnedVPPDownload{entry: EntryForKey(key), assets: assets}, nil
}

func unusableVPPPin(cause error) error {
	return fmt.Errorf("the VPP pin %s is not usable: %w", VPPBundlePinRel, cause)
}

// check refuses an asset that could not be fetched, or not be verified after.
func (a vppAsset) check() error {
	if err := validateDownloadURL(a.url); err != nil {
		return fmt.Errorf("%s: %w", a.rel, err)
	}
	digest, err := hex.DecodeString(a.sha256)
	if err != nil {
		return fmt.Errorf("%s has no SHA-256 digest: %w", a.rel, err)
	}
	if len(digest) != sha256.Size {
		return fmt.Errorf("%s has a digest of %d bytes, and SHA-256 has %d", a.rel, len(digest), sha256.Size)
	}
	return nil
}

// Download fetches the bundle and its source archives, checks each SHA-256,
// and publishes them as the cache entry a local build would have made. A valid
// entry already in the cache is answered with no download.
func (d PinnedVPPDownload) Download(ctx context.Context) (VPPBundleEntry, error) {
	if len(d.assets) == 0 {
		return VPPBundleEntry{}, ErrVPPPinAbsent
	}
	return PublishVPPBundle(d.entry, func(staging string) error {
		if err := os.MkdirAll(filepath.Join(staging, VPPBundleSourcesDir), cacheDirPerm); err != nil { //nolint:gosec // G301: public build artifacts use 0755 directories; only the owner can write.
			return err
		}
		for _, asset := range d.assets {
			if err := asset.fetch(ctx, filepath.Join(staging, asset.rel)); err != nil {
				return err
			}
		}
		return nil
	})
}

// fetch writes the asset to dest and refuses other bytes than the pin names.
// dest lies in the staging directory, which PublishVPPBundle publishes only
// after every fetch succeeded, so a refused file never reaches the cache.
func (a vppAsset) fetch(ctx context.Context, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	body, err := a.open(ctx)
	if err != nil {
		return fmt.Errorf("download %s: %w", a.url, err)
	}
	defer body.Close() //nolint:errcheck // read-only input

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644) //nolint:gosec // G302,G304: public artifact inside the staging directory
	if err != nil {
		return err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(body, vppAssetBytesMax+1))
	if err := errors.Join(copyErr, out.Sync(), out.Close()); err != nil {
		return fmt.Errorf("download %s: %w", a.url, err)
	}
	if written > vppAssetBytesMax {
		return fmt.Errorf("download %s: it is larger than %d bytes, the most one VPP file may have", a.url, vppAssetBytesMax)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, a.sha256) {
		return fmt.Errorf("%s served a file with SHA-256 %s, not the %s that %s names, so it was not cached",
			a.url, got, a.sha256, VPPBundlePinRel)
	}
	return nil
}

// open answers the asset's bytes from a file:// URL, which a release rehearsal
// uses, or over HTTP. PinnedVPPBundle accepted only file:// and https://. The
// caller MUST close the answer.
func (a vppAsset) open(ctx context.Context) (io.ReadCloser, error) {
	if strings.HasPrefix(a.url, "file://") {
		parsed, err := url.Parse(a.url)
		if err != nil {
			return nil, err
		}
		return os.Open(filepath.FromSlash(parsed.Path))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url, http.NoBody)
	if err != nil {
		return nil, err
	}
	transport := network.CloneDefaultHTTPTransport()
	client := &http.Client{Transport: transport}
	resp, err := client.Do(req) //nolint:bodyclose // the caller closes it
	if err != nil {
		transport.CloseIdleConnections()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		closeErr := resp.Body.Close()
		transport.CloseIdleConnections()
		return nil, errors.Join(fmt.Errorf("the server answered HTTP %d", resp.StatusCode), closeErr)
	}
	return &downloadBody{ReadCloser: resp.Body, cancel: func() {}, closeIdle: transport.CloseIdleConnections}, nil
}
