// Design: docs/architecture/command-ownership.md -- YANG sources and generated package imports.
// Related: sources.go -- the source and digest snapshot.

package yangglue

import (
	"crypto/sha256"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const (
	hostSchema      = "internal/plugins/host/yang/ze-host-cmd.yang"
	bgpSchema       = "internal/component/bgp/yang/ze-bgp.yang"
	bootstrapSchema = "internal/component/config/yang/coreyang/ze-types.yang"
	partSchema      = "internal/plugins/host/parts/yang/host-part.yang"
	migrationSchema = "internal/exabgp/migration/yang/exabgp.yang"
)

// VALIDATES: compilation and hashing can use the same unchanged source bytes,
// including the bootstrap and migration roots.
// PREVENTS: a second filesystem read accepting a file changed during generation.
func TestSourceSnapshotKeepsExactBytes(t *testing.T) {
	root := fixture(t)
	const original = "module ze-types {\r\n    // UTF-8: café\r\n}\r\n"
	write(t, root, bootstrapSchema, original)
	write(t, root, migrationSchema, "module exabgp { import ze-types { prefix t; } }\n")
	snapshot := requireSourceSnapshot(t, root)
	write(t, root, bootstrapSchema, "module ze-types {}\n")

	core := requireSnapshotFile(t, snapshot, bootstrapSchema)
	if core.text != original || core.digest != sha256.Sum256([]byte(original)) {
		t.Fatal("the saved bootstrap source does not hash to the exact bytes read")
	}
	if migration := requireSnapshotFile(t, snapshot, migrationSchema); migration != snapshot.migration {
		t.Fatal("the migration source lost its separate compile root")
	}
	if changed := changedSourcePaths(sourceDigests(snapshot.files()), sourceDigests(snapshot.files())); len(changed) != 0 {
		t.Fatalf("an unchanged snapshot reports stale paths: %v", changed)
	}
}

// VALIDATES: a module hashes its direct and transitive imports and includes.
// PREVENTS: reuse of a compiled module after one of its dependencies changes.
func TestSourceSnapshotClosureTracksImportsAndIncludes(t *testing.T) {
	root := fixture(t)
	write(t, root, hostSchema, "module ze-host-cmd { import ze-bgp { prefix b; } include host-part; }\n")
	write(t, root, partSchema, "submodule host-part { belongs-to ze-host-cmd { prefix h; } import ze-types { prefix t; } }\n")
	write(t, root, bootstrapSchema, "module ze-types {}\n")
	// This module shares the submodule's name. An include must select the submodule.
	write(t, root, "internal/plugins/other/yang/host-part.yang", "module host-part {}\n")
	before := closureDigests(t, requireSourceSnapshot(t, root), hostSchema)
	paths := make([]string, 0, len(before))
	for _, digest := range before {
		paths = append(paths, digest.path)
	}
	want := []string{bgpSchema, bootstrapSchema, partSchema, hostSchema}
	if !slices.Equal(paths, want) {
		t.Fatalf("closure paths %v, want %v", paths, want)
	}

	write(t, root, bgpSchema, "module ze-bgp { description \"changed import\"; }\n")
	write(t, root, partSchema, "submodule host-part { belongs-to ze-host-cmd { prefix h; } }\n")
	after := closureDigests(t, requireSourceSnapshot(t, root), hostSchema)
	if got := changedSourcePaths(before, after); !slices.Equal(got, []string{bgpSchema, bootstrapSchema, partSchema}) {
		t.Fatalf("changed dependency paths %v, want the import, include and removed transitive import", got)
	}
}

// VALIDATES: the source inventory detects added and deleted inputs.
// PREVENTS: comparing only the files the old generated output remembers.
func TestSourceSnapshotFindsAddedAndDeletedInputs(t *testing.T) {
	root := fixture(t)
	before := requireSourceSnapshot(t, root)
	if err := os.Remove(filepath.Join(root, bgpSchema)); err != nil {
		t.Fatalf("remove fixture module: %v", err)
	}
	const added = "internal/plugins/new/yang/ze-new.yang"
	write(t, root, added, "module ze-new {}\n")
	after := requireSourceSnapshot(t, root)
	got := changedSourcePaths(sourceDigests(before.files()), sourceDigests(after.files()))
	if want := []string{bgpSchema, added}; !slices.Equal(got, want) {
		t.Fatalf("changed input paths %v, want %v", got, want)
	}
}

// VALIDATES: the compiler input and generated import names use the requested
// revision from the same source inventory.
// PREVENTS: resolving a revisioned import to the package of the newest revision.
func TestSourceSnapshotSelectsRequestedImportRevision(t *testing.T) {
	root := fixture(t)
	const newest = "internal/component/newest/yang/ze-bgp.yang"
	write(t, root, hostSchema, `module ze-host-cmd {
		namespace "urn:ze:host:cmd";
		prefix host;
		import ze-bgp { prefix b; revision-date 2025-01-01; }
	}`)
	write(t, root, bgpSchema, `module ze-bgp {
		namespace "urn:ze:bgp";
		prefix b;
		revision 2025-01-01;
	}`)
	write(t, root, newest, `module ze-bgp {
		namespace "urn:ze:bgp";
		prefix b;
		revision 2026-01-01;
	}`)
	snapshot := requireSourceSnapshot(t, root)
	sources, err := snapshot.closure(requireSnapshotFile(t, snapshot, hostSchema))
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 || sources[0].path != bgpSchema || sources[1].path != hostSchema {
		t.Fatalf("the requested revision did not select %s: %+v", bgpSchema, sourceDigests(sources))
	}

	// Compile just this closure. One daemon cannot register two revisions of
	// the same module name, but the input selector must still honor the import.
	modules, _, err := compileFiles(sources)
	if err != nil {
		t.Fatal(err)
	}
	const modulePath = "example.test/glue"
	inputs := map[string][]*sourceFile{"ze-host-cmd": sources}
	outputs, err := collectCompiledOutputs(root, modulePath, modules, compiledTargets(root, snapshot), inputs)
	if err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(root, "internal", "plugins", "host", "yang")
	index := slices.IndexFunc(outputs, func(output *compiledOutput) bool { return output.target.directory == host })
	if index < 0 {
		t.Fatal("no generated package for the importing module")
	}
	output := outputs[index]
	registration, err := renderCompiledRegistration(output.target.packageName, modulePath, output.modules, output.dependencies)
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), registerFileName, registration, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var imports []string
	for _, spec := range file.Imports {
		if spec.Name != nil && spec.Name.Name == "_" {
			imports = append(imports, spec.Path.Value)
		}
	}
	want := []string{`"example.test/glue/internal/component/bgp/yang"`}
	if !slices.Equal(imports, want) {
		t.Fatalf("generated blank imports %v, want %v", imports, want)
	}
}

func requireSourceSnapshot(t *testing.T, root string) *sourceSnapshot {
	t.Helper()
	snapshot, err := readSourceSnapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func requireSnapshotFile(t *testing.T, snapshot *sourceSnapshot, path string) *sourceFile {
	t.Helper()
	for _, file := range snapshot.files() {
		if file.path == path {
			return file
		}
	}
	t.Fatalf("snapshot lacks %s", path)
	return nil
}

func closureDigests(t *testing.T, snapshot *sourceSnapshot, path string) []sourceDigest {
	t.Helper()
	files, err := snapshot.closure(requireSnapshotFile(t, snapshot, path))
	if err != nil {
		t.Fatal(err)
	}
	return sourceDigests(files)
}
