// Design: docs/architecture/config/yang-config-design.md -- compiled YANG cache inputs.

package yangglue

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The generator and compiler, plus the production model, linker, and lowering
// code that decides which generated declarations a daemon build can accept.
// These directories are read one level deep so generated packages and tests
// never become their own inputs.
var compilerInputDirs = []string{
	"internal/le/yang/glue",
	"internal/le/yang/glue/gen",
	"internal/component/config",
	"internal/component/config/yang",
	"internal/component/config/yang/compiler",
	"internal/component/config/yang/internal/identifier",
	"internal/component/config/yang/model",
	"internal/core/bgp/busparticipant",
	"internal/core/configtext",
	"internal/core/textbuf",
	"vendor/github.com/openconfig/goyang/pkg/yang",
}

func compilerInputDigests(root string) ([]sourceDigest, error) {
	paths := []string{"go.mod"}
	for _, directory := range compilerInputDirs {
		entries, err := os.ReadDir(filepath.Join(root, directory))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				continue
			}
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			if strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".abnf") {
				paths = append(paths, filepath.ToSlash(filepath.Join(directory, name)))
			}
		}
	}
	digests := make([]sourceDigest, 0, len(paths))
	for _, path := range paths {
		sum, err := compiledArtifactDigest(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return nil, fmt.Errorf("hash YANG compiler input %s: %w", path, err)
		}
		digests = append(digests, sourceDigest{path: path, digest: sum})
	}
	return digests, nil
}
