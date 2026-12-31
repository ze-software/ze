package appliance

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pinFixture is a checkout with a pin that names a valid bundle, served from
// file:// URLs.
type pinFixture struct {
	root   string
	key    VPPBundleKey
	assets string
	pin    map[string]any
}

func newPinFixture(t *testing.T) *pinFixture {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := seedVPPBundleFixtureRoot(t)
	key, err := VPPBundleCacheKey(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	assets := t.TempDir()
	writeValidVPPBundleDir(t, EntryForKey(key), assets)
	source := filepath.Join(assets, "libx-1.0.tar.gz")
	writeTestFile(t, source, "library source")

	digest := func(path string) string {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return firmwareDigest(body)
	}
	archive := filepath.Join(assets, VPPBundleArchiveName)
	manifest := filepath.Join(assets, VPPBundleManifestName)
	return &pinFixture{root: root, key: key, assets: assets, pin: map[string]any{
		"version": key.Version,
		"bundles": map[string]any{"linux/" + key.Arch: map[string]any{
			"bundle-key":  key.Key,
			"archive-url": "file://" + archive, "archive-sha256": digest(archive),
			"manifest-url": "file://" + manifest, "manifest-sha256": digest(manifest),
		}},
		"sources": []any{map[string]any{"name": "libx-1.0.tar.gz", "url": "file://" + source, "sha256": digest(source)}},
	}}
}

func (f *pinFixture) bundle() map[string]any {
	return pinObject(pinObject(f.pin["bundles"])["linux/"+f.key.Arch])
}

// pinObject answers v as a JSON object of the fixture this file writes.
func pinObject(v any) map[string]any {
	object, ok := v.(map[string]any)
	if !ok {
		panic("BUG: the pin fixture holds no object here")
	}
	return object
}

func (f *pinFixture) write(t *testing.T) {
	t.Helper()
	body, err := json.Marshal(f.pin)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.root, filepath.FromSlash(VPPBundlePinRel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(body))
}

// VALIDATES: a pin that matches the checkout is downloaded, checked and
// published as the cache entry a local build would have made, sources included.
// PREVENTS: a developer compiling VPP for an hour when a ready bundle exists.
func TestVPPDownloadPublishesThePinnedBundle(t *testing.T) {
	f := newPinFixture(t)
	f.write(t)
	if _, err := CachedVPPBundle(f.root, "", ""); err == nil {
		t.Fatal("the cache held a bundle before the download")
	}
	download, err := PinnedVPPBundle(f.root, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := download.Download(t.Context()); err != nil {
		t.Fatal(err)
	}
	entry, err := CachedVPPBundle(f.root, "", "")
	if err != nil {
		t.Fatalf("the published entry is not usable: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(entry.SourcesDir, "libx-1.0.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "library source" {
		t.Errorf("the source archive holds %q", body)
	}
}

// VALIDATES: bytes that differ from the pinned SHA-256 are refused, with both
// digests, and nothing is published.
// PREVENTS: a changed or replaced upload embedded in ze.
func TestVPPDownloadRefusesOtherBytes(t *testing.T) {
	f := newPinFixture(t)
	wrong := strings.Repeat("ab", 32)
	f.bundle()["archive-sha256"] = wrong
	f.write(t)
	download, err := PinnedVPPBundle(f.root, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = download.Download(t.Context())
	if err == nil {
		t.Fatal("other bytes were accepted")
	}
	if !strings.Contains(err.Error(), wrong) {
		t.Errorf("the refusal does not name the pinned digest: %v", err)
	}
	if _, err := os.Stat(f.key.CacheDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused download reached the cache: %v", err)
	}
}

// VALIDATES: no pin, a pin without this architecture, a pin of other sources
// and an unusable pin each have their own answer, before any download.
// PREVENTS: a stale bundle in the cache, or a file written outside the entry.
func TestPinnedVPPBundleRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*pinFixture)
		absent bool
		is     error
		says   string
	}{
		{name: "no pin", absent: true, is: ErrVPPPinAbsent},
		{name: "other architecture", change: func(f *pinFixture) {
			f.pin["bundles"] = map[string]any{"linux/other": f.bundle()}
		}, is: ErrVPPPinAbsent},
		{name: "stale", change: func(f *pinFixture) { f.bundle()["bundle-key"] = strings.Repeat("0", 64) }, is: ErrVPPPinStale},
		{name: "plain http", change: func(f *pinFixture) { f.bundle()["archive-url"] = "http://example.org/vpp" }, says: "HTTPS"},
		{name: "no digest", change: func(f *pinFixture) { f.bundle()["manifest-sha256"] = "" }, says: "digest"},
		{name: "source outside the entry", change: func(f *pinFixture) {
			f.pin["sources"] = []any{map[string]any{"name": "../escape", "url": "file:///x", "sha256": strings.Repeat("0", 64)}}
		}, says: "plain file name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPinFixture(t)
			if tc.change != nil {
				tc.change(f)
			}
			if !tc.absent {
				f.write(t)
			}
			_, err := PinnedVPPBundle(f.root, "")
			if err == nil {
				t.Fatal("the pin was accepted")
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("got %v, want %v", err, tc.is)
			}
			if !strings.Contains(err.Error(), tc.says) {
				t.Errorf("%v does not say %q", err, tc.says)
			}
		})
	}
}

// VALIDATES: an asset is read over HTTP, and a server that has no such file is
// named with its status.
func TestVPPAssetFetchOverHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bundle" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("bundle")) //nolint:errcheck // the client side judges the bytes
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "bundle")
	asset := vppAsset{url: server.URL + "/bundle", sha256: firmwareDigest([]byte("bundle")), rel: "bundle"}
	if err := asset.fetch(t.Context(), dest); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "bundle" {
		t.Errorf("fetched %q", body)
	}
	asset.url = server.URL + "/gone"
	err = asset.fetch(t.Context(), filepath.Join(t.TempDir(), "gone"))
	if err == nil {
		t.Fatal("a 404 was accepted")
	}
	if !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("the error does not name the status: %v", err)
	}
}
