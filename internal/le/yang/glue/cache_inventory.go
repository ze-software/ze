// Design: docs/architecture/config/yang-config-design.md -- generated YANG cache inputs.

package yangglue

import (
	"errors"
	"fmt"
	"io/fs"
)

// CompiledCacheManifest identifies the ignored cache inventory for tooling that tracks generated inputs.
const CompiledCacheManifest = compiledManifestPath

// ReadCompiledCacheArtifactHashes reads the published file list without checking
// the current bytes. A caller measuring later edits must include a listed file
// even after it is changed or deleted. Build admission uses CheckDaemonYANGInputs.
func ReadCompiledCacheArtifactHashes(root string) (map[string]string, error) {
	manifest, err := readCompiledManifest(root)
	// An absent cache has no generated inputs. The lint runner prepares it
	// before planning when the checkout has a generator.
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read compiled YANG manifest: %w", err)
	}
	if manifest.Format != checkoutGeneratorManifestFormat {
		return nil, errors.New("compiled YANG manifest format needs regeneration: go run ./internal/le/yang/glue/gen ensure")
	}
	for path := range manifest.Artifacts {
		if !validCacheArtifactPath(path) {
			return nil, fmt.Errorf("invalid compiled YANG artifact path %q", path)
		}
	}
	return manifest.Artifacts, nil
}
