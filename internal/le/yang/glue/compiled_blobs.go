// Design: docs/architecture/config/yang-config-design.md -- reproducing the YANG cache from source.

package yangglue

import (
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// RenderCompiledGoFromSources generates the same Go as the checkout writer,
// from a captured set of source paths and bytes. Returned paths are relative
// to the checkout. It reads no generated files and writes nothing.
func RenderCompiledGoFromSources(modulePath string, sourceBlobs map[string][]byte) (map[string][]byte, error) {
	snapshot, err := snapshotFromBlobs(sourceBlobs)
	if err != nil {
		return nil, err
	}
	inputs, err := compileInputs(snapshot)
	if err != nil {
		return nil, err
	}
	files, _, err := renderCompiledGo("", modulePath, snapshot, inputs)
	if err != nil {
		return nil, err
	}
	generated := make(map[string][]byte, len(files))
	for _, file := range files {
		generated[filepath.ToSlash(file.path)] = file.want
	}
	return generated, nil
}

func snapshotFromBlobs(blobs map[string][]byte) (*sourceSnapshot, error) {
	snapshot := &sourceSnapshot{index: make(sourceIndex)}
	byPackage := make(map[string][]sourceFile)
	core := filepath.ToSlash(coreSchemaPackagePath(""))
	migration := filepath.ToSlash(filepath.Join(migrationPackagePath(""), "exabgp.yang"))
	for _, filename := range slices.Sorted(maps.Keys(blobs)) {
		if !strings.HasSuffix(filename, ".yang") {
			continue
		}
		directory := path.Dir(filename)
		if directory != core && filename != migration && !productionSchemaDirectory(directory) {
			continue
		}
		file, err := parseSourceBytes(filename, blobs[filename])
		if err != nil {
			return nil, err
		}
		switch {
		case directory == core:
			snapshot.bootstrap = append(snapshot.bootstrap, *file)
		case filename == migration:
			snapshot.migration = file
		default:
			byPackage[directory] = append(byPackage[directory], *file)
		}
	}
	if err := snapshot.index.add("", snapshot.bootstrap); err != nil {
		return nil, err
	}
	for _, directory := range slices.Sorted(maps.Keys(byPackage)) {
		files := byPackage[directory]
		if err := snapshot.index.add(directory, files); err != nil {
			return nil, err
		}
		snapshot.packages = append(snapshot.packages, sourcePackage{path: directory, files: files})
	}
	return snapshot, nil
}

// productionSchemaDirectory mirrors the directory admission shared by the
// checkout walk and in-memory exports. Bootstrap and ExaBGP are explicit.
func productionSchemaDirectory(directory string) bool {
	if !strings.HasPrefix(directory, "internal/") {
		return false
	}
	if path.Base(directory) != schemaPackageName {
		return false
	}
	registry := "internal/" + filepath.ToSlash(registryPackage)
	if strings.HasPrefix(directory+"/", registry+"/") {
		return false
	}
	if directory == filepath.ToSlash(migrationPackagePath("")) {
		return false
	}
	ancestors := strings.Split(path.Dir(directory), "/")
	if slices.Contains(ancestors, "testdata") {
		return false
	}
	if slices.Contains(ancestors, schemaPackageName) {
		return false
	}
	return !strings.HasPrefix(directory, "internal/test/") || strings.HasPrefix(directory, "internal/test/plugins/")
}
