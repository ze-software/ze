// Design: docs/architecture/config/yang-config-design.md -- check source hashes before use.
// Related: sources.go -- the source inventory shared with compilation.

package yangglue

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

const compiledManifestPath = "internal/component/config/yang/compiled-sources.json"

// checkoutGeneratorManifestFormat distinguishes results from the checkout's
// generator from the unversioned cache an older le could stamp in process.
const checkoutGeneratorManifestFormat = 1

type compiledManifest struct {
	Format    int                 `json:"format"`
	Sources   map[string]string   `json:"sources"`
	Modules   map[string][]string `json:"modules"`
	Compiler  map[string]string   `json:"compiler"`
	Artifacts map[string]string   `json:"artifacts"`
}

func renderCompiledManifest(snapshot *sourceSnapshot, inputs map[string][]*sourceFile, compilerInputs []sourceDigest, artifacts map[string]string) ([]byte, error) {
	manifest := compiledManifest{
		Format:    checkoutGeneratorManifestFormat,
		Sources:   make(map[string]string),
		Modules:   make(map[string][]string, len(inputs)),
		Compiler:  make(map[string]string, len(compilerInputs)),
		Artifacts: artifacts,
	}
	for _, digest := range sourceDigests(snapshot.files()) {
		manifest.Sources[digest.path] = hex.EncodeToString(digest.digest[:])
	}
	for _, digest := range compilerInputs {
		manifest.Compiler[digest.path] = hex.EncodeToString(digest.digest[:])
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
	if len(manifest.Artifacts) == 0 {
		return manifest, fmt.Errorf("%s has no compiled artifact inventory", compiledManifestPath)
	}
	if len(manifest.Compiler) == 0 {
		return manifest, fmt.Errorf("%s has no compiler input hashes", compiledManifestPath)
	}
	return manifest, nil
}

// DaemonYANGInputs separates canonical source provenance from regenerable Go.
type DaemonYANGInputs struct {
	Sources   []string
	Artifacts []string
}

// CheckDaemonYANGInputs verifies the source bytes and generated file inventory
// without changing the cache. The source and compiler bytes describe how to
// recreate the artifacts, including in an archive with no generated files.
func CheckDaemonYANGInputs(root string) (DaemonYANGInputs, *opererr.Error) {
	manifest, err := readCompiledManifest(root)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot read the compiled YANG source manifest",
			"The build cannot check whether the compiled schema matches its inputs.", "./le yang glue update")
	}
	if manifest.Format != checkoutGeneratorManifestFormat {
		return DaemonYANGInputs{}, opererr.New("Compiled YANG manifest format needs regeneration",
			"The build requires output from the checkout's standalone YANG generator.", "go run ./internal/le/yang/glue/gen ensure")
	}
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot list built-in YANG sources",
			"Check that the checkout and its YANG directories can be read.", "./le yang glue update")
	}
	changed, err := checkCompiledSources(root, manifest, inventory)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot verify the built-in YANG source hashes",
			"The daemon build requires a verified source set.", "./le yang glue update")
	}
	if len(changed) > 0 {
		return DaemonYANGInputs{}, opererr.New("Compiled YANG sources changed: "+strings.Join(changed, ", "),
			"The daemon build requires generated schema from the current sources.", "./le yang glue update")
	}
	changed, err = checkCompilerInputs(root, manifest)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot verify the built-in YANG compiler hashes",
			"The daemon build requires generated schema from the current compiler sources.", "./le yang glue update")
	}
	if len(changed) != 0 {
		return DaemonYANGInputs{}, opererr.New("Compiled YANG compiler inputs changed: "+strings.Join(changed, ", "),
			"The daemon build requires generated schema from the current compiler sources.", "./le yang glue update")
	}
	actual, err := compiledArtifacts(root, inventory)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot list generated YANG files",
			"Check that the checkout and the generated Go files can be read.", "./le yang glue update")
	}
	expected := slices.Collect(maps.Keys(manifest.Artifacts))
	if obsolete := extraCompiledArtifacts(expected, actual); len(obsolete) > 0 {
		return DaemonYANGInputs{}, opererr.New("Obsolete generated YANG files: "+strings.Join(obsolete, ", "),
			"These files can still register modules whose source is gone.",
			"go run ./internal/le/yang/glue/gen ensure")
	}
	changed, err = changedCompiledArtifactPaths(root, manifest.Artifacts, actual)
	if err != nil {
		return DaemonYANGInputs{}, opererr.Wrap(err, "Cannot verify the generated YANG file hashes",
			"The daemon build requires a verified set of compiled files.", "./le yang glue update")
	}
	if len(changed) > 0 {
		return DaemonYANGInputs{}, opererr.New("Generated YANG files changed or are missing: "+strings.Join(changed, ", "),
			"The daemon build requires the full compiled file set recorded with the sources.", "./le yang glue update")
	}
	paths := slices.Collect(maps.Keys(manifest.Sources))
	paths = append(paths, slices.Collect(maps.Keys(manifest.Compiler))...)
	slices.Sort(paths)
	return DaemonYANGInputs{Sources: paths, Artifacts: actual}, nil
}

func checkCompilerInputs(root string, manifest compiledManifest) ([]string, error) {
	recorded, err := decodeRecordedDigests(manifest.Compiler)
	if err != nil {
		return nil, err
	}
	current, err := compilerInputDigests(root)
	if err != nil {
		return nil, err
	}
	return changedSourcePaths(recorded, current), nil
}

// CheckCompiledSources returns the source paths whose bytes or presence changed.
// Build callers use CheckDaemonYANGInputs to also check generated files.
func CheckCompiledSources(root string) ([]string, error) {
	manifest, err := readCompiledManifest(root)
	if err != nil {
		return nil, err
	}
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	return checkCompiledSources(root, manifest, inventory)
}

// checkCompiledSources hashes the exact bytes without parsing. An invalid
// edit is reported by the build gate before a toolchain starts.
func checkCompiledSources(root string, manifest compiledManifest, inventory sourceInventory) ([]string, error) {
	recorded, err := decodeRecordedDigests(manifest.Sources)
	if err != nil {
		return nil, fmt.Errorf("read a compiled YANG source hash: %w", err)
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

func compiledArtifactHashes(root string, files []glue) map[string]string {
	hashes := make(map[string]string, len(files))
	for _, file := range files {
		sum := sha256.Sum256(file.want)
		hashes[relativeTo(root, file.path)] = hex.EncodeToString(sum[:])
	}
	return hashes
}

// changedCompiledArtifactPaths hashes the files discovery proved belong to
// this generator. An interrupted write can leave whole files from different
// runs, so path presence alone cannot verify the manifest's generation.
func changedCompiledArtifactPaths(root string, hashes map[string]string, actual []string) ([]string, error) {
	recorded, err := decodeRecordedDigests(hashes)
	if err != nil {
		return nil, fmt.Errorf("read a generated YANG file hash: %w", err)
	}
	current := make([]sourceDigest, 0, len(actual))
	for _, path := range actual {
		sum, err := compiledArtifactDigest(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return nil, fmt.Errorf("hash generated YANG file %s: %w", path, err)
		}
		current = append(current, sourceDigest{path: path, digest: sum})
	}
	return changedSourcePaths(recorded, current), nil
}

func compiledArtifactDigest(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	file, err := os.Open(path) //nolint:gosec // discovery selected generated Go in the checkout
	if err != nil {
		return sum, err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

func compiledOutputPaths(root string, files []glue) []string {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		rel := relativeTo(root, file.path)
		if rel != compiledManifestPath {
			paths = append(paths, rel)
		}
	}
	slices.Sort(paths)
	return paths
}

func compiledArtifacts(root string, inventory sourceInventory) ([]string, error) {
	dirs := slices.Clone(inventory.directories)
	for _, path := range []string{coreSchemaPackagePath(root), migrationPackagePath(root)} {
		dir, err := readSourceDirectory(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, dir)
	}
	var paths []string
	for _, dir := range dirs {
		for _, path := range dir.generated {
			owned, err := hasGeneratedHeader(path)
			if err != nil {
				return nil, err
			}
			if owned {
				paths = append(paths, relativeTo(root, path))
			}
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// IsGeneratedFile reports whether path begins with the header written by the
// compiled YANG generator. A read error is returned rather than treated as false.
func IsGeneratedFile(path string) (bool, error) {
	return hasGeneratedHeader(path)
}

func hasGeneratedHeader(path string) (bool, error) {
	file, err := os.Open(path) //nolint:gosec // discovery selected only generated Go file names in the checkout
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()
	var header [len(generatedHeader)]byte
	_, err = io.ReadFull(file, header[:])
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return false, nil
	}
	return bytes.Equal(header[:], []byte(generatedHeader)), err
}

func extraCompiledArtifacts(expected, actual []string) []string {
	known := make(map[string]bool, len(expected))
	for _, path := range expected {
		known[path] = true
	}
	var extra []string
	for _, path := range actual {
		if !known[path] {
			extra = append(extra, path)
		}
	}
	return extra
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
