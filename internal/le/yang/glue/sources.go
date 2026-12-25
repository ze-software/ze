// Design: docs/architecture/command-ownership.md -- YANG as data, generated glue wires it in.
// Related: imports.go -- the package imports derived from snapshot declarations.

package yangglue

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	goyang "github.com/openconfig/goyang/pkg/yang"
)

// sourceDirectory is a path and the names listed by discovery.
type sourceDirectory struct {
	path      string
	names     []string
	generated []string
}

type sourceInventory struct {
	packages    []sourceDirectory
	directories []sourceDirectory
	bootstrap   sourceDirectory
	migration   string
}

// DaemonSchemaPackages returns the sorted checkout-relative directories of
// every production YANG schema package that registers into the daemon schema
// registry, discovered from tracked .yang source files without requiring
// generated register.go files to exist on disk.
//
// Test harness packages under internal/test/ and the isolated ExaBGP migration
// schema are excluded, matching the daemon composition root.
func DaemonSchemaPackages(root string) ([]string, error) {
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	var packages []string
	if len(inventory.bootstrap.names) > 0 {
		packages = append(packages, relativeTo(root, inventory.bootstrap.path))
	}
	for _, dir := range inventory.packages {
		rel := relativeTo(root, dir.path)
		if daemonSchemaDirectory(rel) {
			packages = append(packages, rel)
		}
	}
	slices.Sort(packages)
	return packages, nil
}

// IsDaemonModule reports whether filename, a slash-separated path from the root
// of the checkout, holds YANG that registers into the daemon schema registry.
// It judges the path alone and opens nothing, so it also answers for a file of
// a git tree that is gone from the disk. Over the files on disk it names the
// directories DaemonSchemaPackages answers.
func IsDaemonModule(filename string) bool {
	if !strings.HasSuffix(filename, ".yang") {
		return false
	}
	return daemonSchemaDirectory(path.Dir(filename))
}

// daemonSchemaDirectory is the one rule for which directory holds shipped YANG:
// the bootstrap directory, and every production schema directory outside the
// test harness, whose built-in plugins productionSchemaDirectory also admits.
func daemonSchemaDirectory(directory string) bool {
	if directory == filepath.ToSlash(coreSchemaPackagePath("")) {
		return true
	}
	if strings.HasPrefix(directory, "internal/test/") {
		return false
	}
	return productionSchemaDirectory(directory)
}

// DaemonGeneratedFiles returns the sorted checkout-relative Go files Write
// produces in the packages DaemonSchemaPackages names, whether or not they are
// on disk. Git ignores them, so a checkout where nothing has generated them yet
// holds the YANG sources and none of these files.
func DaemonGeneratedFiles(root string) ([]string, error) {
	packages, err := DaemonSchemaPackages(root)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, 2*len(packages))
	for _, pkg := range packages {
		files = append(files, path.Join(pkg, compiledFileName), path.Join(pkg, registerFileName))
	}
	slices.Sort(files)
	return files, nil
}

func discoverSourceInventory(root string) (sourceInventory, error) {
	dirs, err := discoverSchemaDirectories(root)
	if err != nil {
		return sourceInventory{}, err
	}
	bootstrap, err := readSourceDirectory(coreSchemaPackagePath(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return sourceInventory{}, err
	}
	migration := filepath.Join(migrationPackagePath(root), "exabgp.yang")
	if _, err := os.Stat(migration); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return sourceInventory{}, err
		}
		migration = ""
	}
	inventory := sourceInventory{
		directories: dirs,
		bootstrap:   bootstrap,
		migration:   migration,
	}
	for _, dir := range dirs {
		if len(dir.names) > 0 {
			inventory.packages = append(inventory.packages, dir)
		}
	}
	return inventory, nil
}

func migrationPackagePath(root string) string {
	return filepath.Join(root, "internal", "exabgp", "migration", "yang")
}

func coreSchemaPackagePath(root string) string {
	return filepath.Join(root, "internal", registryPackage, "coreyang")
}

func (i sourceInventory) filenames() []string {
	var filenames []string
	for _, dir := range i.packages {
		for _, name := range dir.names {
			filenames = append(filenames, filepath.Join(dir.path, name))
		}
	}
	for _, name := range i.bootstrap.names {
		filenames = append(filenames, filepath.Join(i.bootstrap.path, name))
	}
	if i.migration != "" {
		filenames = append(filenames, i.migration)
	}
	return filenames
}

// sourceFile retains the exact bytes used for declarations, later compilation,
// and hashing. Paths are relative to the checkout and use slash separators.
type sourceFile struct {
	path         string
	text         string
	digest       [sha256.Size]byte
	declarations []schemaModule
}

type sourcePackage struct {
	path  string
	files []sourceFile
}

// sourceSnapshot is constructed by readSourceSnapshot and read without further
// filesystem access. Its zero value is an empty inventory. The ExaBGP schema
// is a separate compile root, with the bootstrap modules available as imports.
type sourceSnapshot struct {
	packages  []sourcePackage
	bootstrap []sourceFile
	migration *sourceFile
	index     sourceIndex
}

// readSourceSnapshot continues through individual source failures so the
// caller can diagnose dependencies of the sources it could read. A partial
// snapshot is for diagnostics only and cannot be compiled or written.
func readSourceSnapshot(root string) (*sourceSnapshot, error) {
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	var failures []error
	bootstrap, err := readSourceFiles(root, inventory.bootstrap.path, inventory.bootstrap.names)
	if err != nil {
		failures = append(failures, err)
	}
	var migration *sourceFile
	if inventory.migration != "" {
		migration, err = readSourceFile(root, inventory.migration)
		if err != nil {
			failures = append(failures, err)
		}
	}
	snapshot := &sourceSnapshot{bootstrap: bootstrap, migration: migration, index: make(sourceIndex)}
	if err := snapshot.index.add("", snapshot.bootstrap); err != nil {
		return nil, errors.Join(append(failures, err)...)
	}
	for _, dir := range inventory.packages {
		files, err := readSourceFiles(root, dir.path, dir.names)
		if err != nil {
			failures = append(failures, err)
		}
		if err := snapshot.index.add(dir.path, files); err != nil {
			failures = append(failures, err)
			continue
		}
		snapshot.packages = append(snapshot.packages, sourcePackage{path: dir.path, files: files})
	}
	return snapshot, errors.Join(failures...)
}

func readSourceFiles(root, dir string, names []string) ([]sourceFile, error) {
	files := make([]sourceFile, 0, len(names))
	var failures []error
	for _, name := range names {
		file, err := readSourceFile(root, filepath.Join(dir, name))
		if err != nil {
			failures = append(failures, err)
			continue
		}
		files = append(files, *file)
	}
	return files, errors.Join(failures...)
}

func readSourceFile(root, filename string) (*sourceFile, error) {
	data, err := os.ReadFile(filename) //nolint:gosec // a build tool reads the checkout it was pointed at
	if err != nil {
		return nil, err
	}
	return parseSourceBytes(relativeTo(root, filename), data)
}

func parseSourceBytes(relative string, data []byte) (*sourceFile, error) {
	text := string(data)
	statements, err := goyang.Parse(text, relative)
	if err != nil {
		return nil, err
	}
	if len(statements) == 0 {
		return nil, fmt.Errorf("%s: YANG source declares no module or submodule", relative)
	}
	file := &sourceFile{path: relative, text: text, digest: sha256.Sum256(data)}
	for _, statement := range statements {
		declaration, err := readSchemaModule(statement)
		if err != nil {
			return nil, err
		}
		file.declarations = append(file.declarations, declaration)
	}
	return file, nil
}

type sourceDigest struct {
	path   string
	digest [sha256.Size]byte
}

// sourceDigests answers path-sorted hashes to compare before accepting a
// compiled schema. Its inputs may be a compile closure or the full snapshot.
func sourceDigests(files []*sourceFile) []sourceDigest {
	digests := make([]sourceDigest, 0, len(files))
	for _, file := range files {
		digests = append(digests, sourceDigest{path: file.path, digest: file.digest})
	}
	slices.SortFunc(digests, func(a, b sourceDigest) int { return strings.Compare(a.path, b.path) })
	return digests
}

// changedSourcePaths lists additions, removals, and edits in path order. It
// accepts the output of sourceDigests, whose paths are unique and sorted.
func changedSourcePaths(recorded, current []sourceDigest) []string {
	positions := make(map[string][sha256.Size]byte, len(recorded))
	for _, entry := range recorded {
		positions[entry.path] = entry.digest
	}
	var changed []string
	for _, entry := range current {
		digest, found := positions[entry.path]
		if !found || digest != entry.digest {
			changed = append(changed, entry.path)
		}
		delete(positions, entry.path)
	}
	for deleted := range positions {
		changed = append(changed, deleted)
	}
	slices.Sort(changed)
	return changed
}

// files answers the full inventory without exposing its slice storage.
func (s *sourceSnapshot) files() []*sourceFile {
	var files []*sourceFile
	for i := range s.bootstrap {
		files = append(files, &s.bootstrap[i])
	}
	for _, pkg := range s.packages {
		for i := range pkg.files {
			files = append(files, &pkg.files[i])
		}
	}
	if s.migration != nil {
		files = append(files, s.migration)
	}
	return files
}

// closure answers the sources the loader must explicitly add for start. Each
// file is visited once and all declarations in that file contribute their
// dependencies. The visited map also bounds cycles in malformed input.
func (s *sourceSnapshot) closure(start *sourceFile) ([]*sourceFile, error) {
	queue := []*sourceFile{start}
	seen := map[string]bool{start.path: true}
	for index := 0; index < len(queue); index++ {
		for _, declaration := range queue[index].declarations {
			for _, dependency := range declaration.dependencies {
				holder, err := s.index.lookup(declaration, dependency)
				if err != nil {
					return nil, err
				}
				if !seen[holder.file.path] {
					seen[holder.file.path] = true
					queue = append(queue, holder.file)
				}
			}
		}
	}
	slices.SortFunc(queue, func(a, b *sourceFile) int { return strings.Compare(a.path, b.path) })
	return queue, nil
}
