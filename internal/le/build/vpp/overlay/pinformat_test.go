package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// VALIDATES: the pin the release build writes is the file and the format a
// developer's download reads. Each field the download needs is read: without
// it, the pin is refused.
// PREVENTS: the two packages, which each declare the format because the setup
// command cannot import the release build, drifting apart.
func TestVPPDownloadReadsTheReleasePin(t *testing.T) {
	if appliance.VPPBundlePinRel != buildrelease.VPPBundlePinFile {
		t.Fatalf("the download reads %s, and the release build writes %s", appliance.VPPBundlePinRel, buildrelease.VPPBundlePinFile)
	}
	thirdParty, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "third_party"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(thirdParty, filepath.Join(root, "third_party")); err != nil {
		t.Fatal(err)
	}
	key, err := appliance.VPPBundleCacheKey(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("ab", 32)
	read := func(change func(*buildrelease.VPPPinnedBundle, *buildrelease.VPPPinnedSource)) error {
		bundle := buildrelease.VPPPinnedBundle{
			Key: key.Key, ArchiveURL: "https://example.org/a", ArchiveSHA256: digest,
			ManifestURL: "https://example.org/m", ManifestSHA256: digest,
		}
		source := buildrelease.VPPPinnedSource{Name: "libx-1.0.tar.gz", URL: "https://example.org/s", SHA256: digest}
		change(&bundle, &source)
		body, err := json.Marshal(buildrelease.VPPBundlePin{
			Bundles: map[string]buildrelease.VPPPinnedBundle{"linux/" + key.Arch: bundle},
			Sources: []buildrelease.VPPPinnedSource{source},
		})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, filepath.FromSlash(buildrelease.VPPBundlePinFile))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = appliance.PinnedVPPBundle(root, "")
		return err
	}

	if err := read(func(*buildrelease.VPPPinnedBundle, *buildrelease.VPPPinnedSource) {}); err != nil {
		t.Fatalf("a complete pin is refused: %v", err)
	}
	stale := read(func(b *buildrelease.VPPPinnedBundle, _ *buildrelease.VPPPinnedSource) { b.Key = digest })
	if !errors.Is(stale, appliance.ErrVPPPinStale) {
		t.Errorf("another bundle key answered %v, want a stale pin", stale)
	}
	for name, change := range map[string]func(*buildrelease.VPPPinnedBundle, *buildrelease.VPPPinnedSource){
		"archive URL":     func(b *buildrelease.VPPPinnedBundle, _ *buildrelease.VPPPinnedSource) { b.ArchiveURL = "" },
		"archive digest":  func(b *buildrelease.VPPPinnedBundle, _ *buildrelease.VPPPinnedSource) { b.ArchiveSHA256 = "" },
		"manifest URL":    func(b *buildrelease.VPPPinnedBundle, _ *buildrelease.VPPPinnedSource) { b.ManifestURL = "" },
		"manifest digest": func(b *buildrelease.VPPPinnedBundle, _ *buildrelease.VPPPinnedSource) { b.ManifestSHA256 = "" },
		"source name":     func(_ *buildrelease.VPPPinnedBundle, s *buildrelease.VPPPinnedSource) { s.Name = "" },
		"source URL":      func(_ *buildrelease.VPPPinnedBundle, s *buildrelease.VPPPinnedSource) { s.URL = "" },
		"source digest":   func(_ *buildrelease.VPPPinnedBundle, s *buildrelease.VPPPinnedSource) { s.SHA256 = "" },
	} {
		if read(change) == nil {
			t.Errorf("a pin without its %s is accepted, so the download does not read it", name)
		}
	}
}
