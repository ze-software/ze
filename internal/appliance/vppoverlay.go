// Design: docs/architecture/appliance/build-artifacts.md -- embedding the cached VPP bundle in a local build of ze.
// Related: vppbundle.go -- the cache entry the overlay points at.
package appliance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// vppEmbedRel is the checkout-relative directory the go:embed lines of
// internal/component/vpp/bundle_embed.go read.
const vppEmbedRel = "internal/component/vpp/embedded/"

// VPPEmbedPaths answers the checkout-relative paths of the two files a build
// with VPPRuntimeBuildTag embeds. WriteVPPOverlay puts a bundle at them, and the
// checkout itself never holds them.
func VPPEmbedPaths() (manifest, archive string) {
	return vppEmbedRel + VPPBundleManifestName, vppEmbedRel + VPPBundleArchiveName
}

// WriteVPPOverlay writes the file `go build -overlay` reads to embed entry in
// ze, by atomic rename, so concurrent builds of one checkout each read a whole
// file. The build then sees the two embedded files at their place in the
// checkout, and neither the checkout nor a copy of it holds them.
//
// The replaced paths are relative, and go resolves them against its working
// directory, so the build MUST run in the root of the checkout with
// VPPRuntimeBuildTag among its tags.
func WriteVPPOverlay(path string, entry VPPBundleEntry) error {
	manifest, archive := VPPEmbedPaths()
	body, err := json.Marshal(map[string]map[string]string{"Replace": {
		manifest: entry.ManifestPath,
		archive:  entry.ArchivePath,
	}})
	if err != nil {
		return fmt.Errorf("encode the VPP overlay: %w", err)
	}
	staged, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("stage the VPP overlay: %w", err)
	}
	defer os.Remove(staged.Name()) //nolint:errcheck // gone after the rename; a leftover only on failure
	_, writeErr := staged.Write(body)
	if err := errors.Join(writeErr, staged.Close()); err != nil {
		return fmt.Errorf("write the VPP overlay: %w", err)
	}
	if err := os.Rename(staged.Name(), path); err != nil {
		return fmt.Errorf("publish the VPP overlay: %w", err)
	}
	return nil
}
