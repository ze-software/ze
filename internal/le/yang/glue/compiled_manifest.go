// Design: docs/architecture/config/yang-config-design.md -- check source hashes before use.
// Related: sources.go -- the source inventory shared with compilation.

package yangglue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const compiledManifestPath = "internal/component/config/yang/compiled-sources.json"

type compiledManifest struct {
	Sources map[string]string   `json:"sources"`
	Modules map[string][]string `json:"modules"`
}

func renderCompiledManifest(snapshot *sourceSnapshot, inputs map[string][]*sourceFile) ([]byte, error) {
	manifest := compiledManifest{
		Sources: make(map[string]string),
		Modules: make(map[string][]string, len(inputs)),
	}
	for _, digest := range sourceDigests(snapshot.files()) {
		manifest.Sources[digest.path] = hex.EncodeToString(digest.digest[:])
	}
	for name, sources := range inputs {
		paths := make([]string, 0, len(sources))
		for _, source := range sources {
			paths = append(paths, source.path)
		}
		manifest.Modules[name] = paths
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func readCompiledManifest(root string) (compiledManifest, error) {
	var manifest compiledManifest
	data, err := os.ReadFile(filepath.Join(root, compiledManifestPath)) //nolint:gosec // the generator owns its manifest path
	if err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if manifest.Sources == nil {
		return manifest, fmt.Errorf("%s has no source hashes", compiledManifestPath)
	}
	return manifest, nil
}

// CheckCompiledSources returns the sorted paths of edited, added and removed
// YANG sources. It reads their bytes without parsing, so a syntactically
// broken edit still yields the changed path and the build can refuse it.
func CheckCompiledSources(root string) ([]string, error) {
	manifest, err := readCompiledManifest(root)
	if err != nil {
		return nil, fmt.Errorf("read the compiled YANG source manifest: %w", err)
	}
	recorded, err := decodeRecordedDigests(manifest.Sources)
	if err != nil {
		return nil, fmt.Errorf("read a compiled YANG source hash: %w", err)
	}
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	var current []sourceDigest
	for _, filename := range inventory.filenames() {
		data, err := os.ReadFile(filename) //nolint:gosec // a build tool reads the checkout it was pointed at
		if err != nil {
			return nil, err
		}
		current = append(current, sourceDigest{path: relativeTo(root, filename), digest: sha256.Sum256(data)})
	}
	return changedSourcePaths(recorded, current), nil
}

func decodeRecordedDigests(hashes map[string]string) ([]sourceDigest, error) {
	digests := make([]sourceDigest, 0, len(hashes))
	for path, encoded := range hashes {
		var digest [sha256.Size]byte
		if len(encoded) != hex.EncodedLen(len(digest)) {
			return nil, fmt.Errorf("expected a SHA-256 digest for %s", path)
		}
		if _, err := hex.Decode(digest[:], []byte(encoded)); err != nil {
			return nil, fmt.Errorf("read SHA-256 digest for %s: %w", path, err)
		}
		digests = append(digests, sourceDigest{path: path, digest: digest})
	}
	return digests, nil
}
