// Design: website/AI.md -- release public key publication in site builds.
// Related: build.go -- Build, publishReleaseKey; paths.go -- sourceOnlyFiles.
package site

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// VALIDATES: spec-release-build AC-31 -- `./le site build` copies
// website/release/ze-release.asc byte-identically to <out>/release/ze-release.asc,
// never publishes install.sh (even when seeded from an older artifact), skips
// cleanly when website/release/ze-release.asc has not been added yet, and
// refuses a symlinked key file.
// PREVENTS: the release GPG key being omitted or altered during site builds,
// or a retired install.sh reappearing on ze-software.net.
func TestSiteBuildPublishesReleaseKey(t *testing.T) {
	const catalog = `[{"path":"show test","short-help":"Show rows","mode":"read-only"}]`

	t.Run("publishes-release-key-and-omits-install-sh", func(t *testing.T) {
		stubLiveInputs(t, catalog)
		stubProducers(t)
		root, output := siteFixture(t)

		keyBytes := []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n\nTEST-SYNTHETIC-RELEASE-PUBLIC-KEY\n-----END PGP PUBLIC KEY BLOCK-----\n")
		keySource := filepath.Join(root, "website", "release", "ze-release.asc")
		if err := os.MkdirAll(filepath.Dir(keySource), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keySource, keyBytes, 0o644); err != nil {
			t.Fatal(err)
		}

		// Plant a retired install.sh in the previous gh-pages seed to verify
		// that Build never carries install.sh into the published site.
		seedInstall := filepath.Join(filepath.Dir(root), "gh-pages", "install.sh")
		if err := os.WriteFile(seedInstall, []byte("#!/bin/sh\necho retired\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := Build(t.Context(), BuildOptions{Repository: root, Output: output}); err != nil {
			t.Fatalf("Build() error = %v", err)
		}

		publishedKey, err := os.ReadFile(filepath.Join(output, "release", "ze-release.asc"))
		if err != nil {
			t.Fatalf("read published release key: %v", err)
		}
		if !bytes.Equal(publishedKey, keyBytes) {
			t.Fatalf("published release key differs from source:\ngot:  %q\nwant: %q", publishedKey, keyBytes)
		}

		if _, err := os.Lstat(filepath.Join(output, "install.sh")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("install.sh must not be published in site output; lstat err = %v", err)
		}
	})

	t.Run("absent-release-key-skips-cleanly", func(t *testing.T) {
		stubLiveInputs(t, catalog)
		stubProducers(t)
		root, output := siteFixture(t)

		if _, err := Build(t.Context(), BuildOptions{Repository: root, Output: output}); err != nil {
			t.Fatalf("Build() without release key error = %v", err)
		}

		if _, err := os.Lstat(filepath.Join(output, "release", "ze-release.asc")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("release/ze-release.asc should not exist when source is absent; err = %v", err)
		}
		if _, err := os.Lstat(filepath.Join(output, "install.sh")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("install.sh must not be published in site output; lstat err = %v", err)
		}
	})

	t.Run("refuses-symlink-release-key", func(t *testing.T) {
		source := t.TempDir()
		output := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.asc")
		if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
			t.Fatal(err)
		}
		releaseDir := filepath.Join(source, "release")
		if err := os.MkdirAll(releaseDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(releaseDir, "ze-release.asc")); err != nil {
			t.Fatal(err)
		}

		if err := publishReleaseKey(Paths{Source: source, Output: output}); err == nil {
			t.Fatal("publishReleaseKey accepted a symlink release key")
		}
	})
}
