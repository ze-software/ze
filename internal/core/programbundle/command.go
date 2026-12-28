// Design: docs/architecture/core-design.md -- self-contained program command construction.
package programbundle

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

// Command returns the executable and argv slice to run the bundled program with
// progArgs. When manifest.Loader is empty, it returns the entry binary directly;
// otherwise it runs through the bundled loader with its library directory and
// optional loader argv0 flag.
func Command(bundleDir string, manifest *Manifest, progArgs ...string) (string, []string, error) {
	if strings.TrimSpace(bundleDir) == "" {
		return "", nil, errors.New("program bundle directory is empty")
	}
	if err := manifest.Validate(); err != nil {
		return "", nil, err
	}

	root := filepath.Clean(bundleDir)
	entryPath := filepath.Join(root, filepath.FromSlash(manifest.Entry))
	if manifest.Loader == "" {
		return entryPath, slices.Clone(progArgs), nil
	}

	loaderPath := filepath.Join(root, filepath.FromSlash(manifest.Loader))
	args := make([]string, 0, 5+len(progArgs))
	if manifest.LibDir != "" {
		libDir := filepath.Join(root, filepath.FromSlash(manifest.LibDir))
		args = append(args, "--library-path", libDir)
	}
	if manifest.LoaderArgv0 != "" {
		args = append(args, manifest.LoaderArgv0, manifest.Name)
	}
	args = append(args, entryPath)
	args = append(args, progArgs...)
	return loaderPath, args, nil
}
