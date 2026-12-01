// Design: docs/architecture/command-ownership.md -- YANG as data, generated glue wires it in.
// Related: imports.go -- the package imports derived from snapshot declarations.

package yangglue

import (
	"crypto/sha256"
	"errors"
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
	path  string
	names []string
}

type sourceInventory struct {
	packages  []sourceDirectory
	bootstrap sourceDirectory
	migration string
}

func discoverSourceInventory(root string) (sourceInventory, error) {
	dirs, err := discover(root)
	if err != nil {
		return sourceInventory{}, err
	}
	bootstrap := filepath.Join(root, "internal", registryPackage, "modules")
	names, err := modulesIn(bootstrap)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return sourceInventory{}, err
	}
	migration := filepath.Join(root, "internal", "exabgp", "migration", "exabgp.yang")
	if _, err := os.Stat(migration); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return sourceInventory{}, err
		}
		migration = ""
	}
	return sourceInventory{
		packages:  dirs,
		bootstrap: sourceDirectory{path: bootstrap, names: names},
		migration: migration,
	}, nil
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

func (p *sourcePackage) names() []string {
	names := make([]string, 0, len(p.files))
	for i := range p.files {
		names = append(names, path.Base(p.files[i].path))
	}
	return names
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

func readSourceSnapshot(root string) (*sourceSnapshot, error) {
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	bootstrap, err := readSourceFiles(root, inventory.bootstrap.path, inventory.bootstrap.names)
	if err != nil {
		return nil, err
	}
	var migration *sourceFile
	if inventory.migration != "" {
		migration, err = readSourceFile(root, inventory.migration)
		if err != nil {
			return nil, err
		}
	}
	snapshot := &sourceSnapshot{bootstrap: bootstrap, migration: migration, index: make(sourceIndex)}
	if err := snapshot.index.add("", snapshot.bootstrap); err != nil {
		return nil, err
	}
	for _, dir := range inventory.packages {
		files, err := readSourceFiles(root, dir.path, dir.names)
		if err != nil {
			return nil, err
		}
		if err := snapshot.index.add(dir.path, files); err != nil {
			return nil, err
		}
		snapshot.packages = append(snapshot.packages, sourcePackage{path: dir.path, files: files})
	}
	return snapshot, nil
}

func readSourceFiles(root, dir string, names []string) ([]sourceFile, error) {
	files := make([]sourceFile, 0, len(names))
	for _, name := range names {
		file, err := readSourceFile(root, filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		files = append(files, *file)
	}
	return files, nil
}

func readSourceFile(root, filename string) (*sourceFile, error) {
	data, err := os.ReadFile(filename) //nolint:gosec // a build tool reads the checkout it was pointed at
	if err != nil {
		return nil, err
	}
	relative := relativeTo(root, filename)
	text := string(data)
	statements, err := goyang.Parse(text, relative)
	if err != nil {
		return nil, err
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
