// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: compiled.go -- validates a source snapshot before rendering.

package yangglue

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

const (
	compiledHostModule = "ze-host-conf"
	compiledHostSource = "internal/plugins/host/yang/ze-host-conf.yang"
	compiledHostGo     = "internal/plugins/host/yang/compiled.go"
	compiledHostReg    = "internal/plugins/host/yang/register.go"
	compiledPartSource = "internal/plugins/host/parts/yang/host-part.yang"
	compiledCoreGo     = "internal/component/config/yang/coreyang/compiled.go"
	compiledBGPGo      = "internal/component/bgp/yang/compiled.go"
	compiledMigration  = "internal/exabgp/migration/yang/compiled.go"
	migrationRegister  = "internal/exabgp/migration/yang/register.go"
)

func compiledFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "go.mod", "module example.test/glue\n\ngo 1.26\n")
	write(t, root, "feature-gates.txt", "")
	write(t, root, bootstrapSchema, `module ze-types {
		yang-version 1.1;
		namespace "urn:ze:types";
		prefix zt;
		typedef label { type string; }
	}`)
	write(t, root, "internal/component/config/yang/coreyang/ze-extensions.yang", `module ze-extensions {
		yang-version 1.1;
		namespace "urn:ze:extensions";
		prefix ze;
		extension help { argument text; }
	}`)
	write(t, root, bgpSchema, `module ze-bgp {
		yang-version 1.1;
		namespace "urn:ze:bgp";
		prefix b;
		import ze-types { prefix zt; }
		container anchor { leaf name { type zt:label; } }
	}`)
	write(t, root, compiledPartSource, `submodule host-part {
		yang-version 1.1;
		belongs-to ze-host-conf { prefix host; }
		container included { leaf note { type string; } }
	}`)
	writeCompiledHost(t, root, `
		import ze-bgp { prefix b; }
		include host-part;
		augment "/b:anchor" { leaf alias { type string; } }
	`)
	write(t, root, migrationSchema, `module exabgp {
		namespace "urn:exabgp";
		prefix e;
		import ze-types { prefix zt; }
		container neighbor { leaf name { type zt:label; } }
	}`)
	return root
}

func writeCompiledHost(t *testing.T, root, body string) {
	t.Helper()
	write(t, root, compiledHostSource, `module ze-host-conf {
		yang-version 1.1;
		namespace "urn:ze:host:conf";
		prefix host;
	`+body+"\n}\n")
}

// TestGenerateWritesCompiledModuleBesideEachYANG exercises the compiled
// generator for a module, a separate include and the standalone migration.
// VALIDATES: AC-1, the registration uses each generated static module.
// PREVENTS: a missing module or import in the generated Go.
func TestGenerateWritesCompiledModuleBesideEachYANG(t *testing.T) {
	root := compiledFixture(t)
	_, err := WriteCompiled(root)
	require.NoError(t, err)

	files := []string{compiledHostGo, compiledHostReg, compiledCoreGo, compiledBGPGo, compiledMigration, migrationRegister}
	for _, rel := range files {
		_, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, rel), nil, parser.AllErrors)
		require.NoError(t, err, "generated Go at %s", rel)
	}
	host := readCompiledFixtureFile(t, root, compiledHostGo)
	require.Contains(t, host, "var ZeHostConf = &model.Module{")
	require.Contains(t, host, "Grafts:")
	require.Contains(t, host, `Name: "host-part"`)
	register := readCompiledFixtureFile(t, root, compiledHostReg)
	require.Contains(t, register, "configyang.RegisterCompiledModule(ZeHostConf)")
	require.Contains(t, register, `_ "example.test/glue/internal/component/bgp/yang"`)
	require.NotContains(t, register, "host/parts/yang")
	migration := readCompiledFixtureFile(t, root, migrationRegister)
	require.Contains(t, migration, "func CompiledModules() []*model.Module")
	require.Contains(t, migration, "schema0.ZeTypes")
	require.NotContains(t, migration, "RegisterCompiledModule")
	manifest, err := readCompiledManifest(root)
	require.NoError(t, err)
	require.Contains(t, manifest.Modules[compiledHostModule], bgpSchema)
	require.Contains(t, manifest.Modules[compiledHostModule], bootstrapSchema)
	require.Contains(t, manifest.Modules[compiledHostModule], compiledPartSource)
	require.Contains(t, manifest.Modules["exabgp"], bootstrapSchema)
}

// TestGenerateIsByteStable verifies an unchanged source snapshot leaves its
// generated files and manifest alone.
// VALIDATES: AC-1, identical inputs generate identical bytes.
// PREVENTS: ordering by a map or temp path triggering an unnecessary rebuild.
func TestGenerateIsByteStable(t *testing.T) {
	root := compiledFixture(t)
	first, err := WriteCompiled(root)
	require.NoError(t, err)
	require.NotEmpty(t, first.Written)
	next, err := WriteCompiled(root)
	require.NoError(t, err)
	require.Empty(t, next.Written)
	check, err := CheckCompiled(root)
	require.NoError(t, err)
	require.Empty(t, check.Stale)
}

// TestGenerateRefusesBrokenModule feeds the generator faults discovered while
// processing YANG and while lowering a validly parsed config module.
// VALIDATES: AC-2 and AC-3, the generator reports the fault from the existing judge.
// PREVENTS: a bad input replacing a previous compiled schema.
func TestGenerateRefusesBrokenModule(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"extension", `import ze-extensions { prefix ze; } leaf probe { type string; ze:comand "bad"; }`, compiler.ErrUndeclaredExtension.Error()},
		{"pattern", `leaf probe { type string { pattern "["; } }`, compiler.ErrUncompilablePattern.Error()},
		{"length", `leaf probe { type string { length "10..20 | 1..5"; } }`, compiler.ErrLengthOrder.Error()},
		{"enum value", `leaf probe { type enumeration { enum x { value 1; } enum y { value 1; } } }`, configyang.ErrEnumValue.Error()},
		{"restricted enum", `typedef base { type enumeration { enum x; } } leaf probe { type base { enum y; } }`, compiler.ErrEnumRestriction.Error()},
		{"extension body", `import ze-extensions { prefix ze; } leaf probe { type string; ze:help "test" { Bogus "bad"; } }`, compiler.ErrExtensionSubstatement.Error()},
		{"missing import", `import missing-module { prefix m; } leaf probe { type string; }`, "missing-module"},
		{"typedef default", `typedef probe-type { type uint8; default bad; } leaf probe { type probe-type; }`, "typedef default"},
		{"conditional default", `feature f; leaf probe { type enumeration { enum x { if-feature f; } enum y; } default x; }`, "if-feature"},
		{"missing augment target", `import ze-bgp { prefix b; } augment "/b:missing" { leaf probe { type string; } }`, "augment"},
		{"duplicate augment node", `import ze-bgp { prefix b; } augment "/b:anchor" { leaf name { type string; } }`, "Duplicate node"},
		{"leafref prefix", `leaf probe { type leafref { path "/unknown:leaf"; } }`, configyang.ErrLeafrefPath.Error()},
		{"invalid deviation", `import ze-bgp { prefix b; } deviation "/b:missing" { deviate not-supported; }`, "cannot find target node to deviate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := compiledFixture(t)
			_, err := WriteCompiled(root)
			require.NoError(t, err)
			originalGo := readCompiledFixtureFile(t, root, compiledHostGo)
			originalManifest := readCompiledFixtureFile(t, root, compiledManifestPath)

			writeCompiledHost(t, root, tc.body)
			_, err = WriteCompiled(root)
			require.ErrorContains(t, err, tc.want)
			if tc.name == "extension" {
				require.ErrorIs(t, err, compiler.ErrUndeclaredExtension)
				require.ErrorContains(t, err, "module "+compiledHostModule)
				require.ErrorContains(t, err, compiledHostSource+":")
			}
			require.Equal(t, originalGo, readCompiledFixtureFile(t, root, compiledHostGo))
			require.Equal(t, originalManifest, readCompiledFixtureFile(t, root, compiledManifestPath))
		})
	}
}

// TestGenerateRefusesInvalidLoweredSchema exercises a mandatory-leaf default
// that the loader accepts and config lowering refuses.
// VALIDATES: AC-27, the generator runs the same lowering checks as config.
// PREVENTS: moving a startup failure past the generator into a daemon build.
func TestGenerateRefusesInvalidLoweredSchema(t *testing.T) {
	root := compiledFixture(t)
	writeCompiledHost(t, root, `leaf probe { type string; mandatory true; default x; }`)
	_, err := WriteCompiled(root)
	require.ErrorContains(t, err, "on a mandatory leaf is invalid")
	require.ErrorContains(t, err, compiledHostSource)
	for _, path := range []string{compiledHostGo, compiledManifestPath} {
		_, err := os.Stat(filepath.Join(root, path))
		require.ErrorIs(t, err, os.ErrNotExist)
	}
}

// TestGlueCheckNamesStaleCompiledFile edits only a generated file.
// VALIDATES: AC-4, byte comparison finds changes the source digest cannot see.
// PREVENTS: a hand edit to compiled data passing the generated-file gate.
func TestGlueCheckNamesStaleCompiledFile(t *testing.T) {
	root := compiledFixture(t)
	_, err := WriteCompiled(root)
	require.NoError(t, err)
	write(t, root, compiledHostGo, "package yang\n")
	report, err := CheckCompiled(root)
	require.NoError(t, err)
	require.Equal(t, []string{compiledHostGo}, report.Stale)
}

// TestCompiledSourceCheckReadsInvalidBytes edits the source, an import and
// an include, adds one file and removes another without changing the manifest.
// VALIDATES: AC-4, the source check needs no parser or generated Go package.
// PREVENTS: missing invalid bytes or additions and removals in a stale inventory.
func TestCompiledSourceCheckReadsInvalidBytes(t *testing.T) {
	root := compiledFixture(t)
	_, err := WriteCompiled(root)
	require.NoError(t, err)
	write(t, root, compiledHostSource, "invalid {")
	write(t, root, bgpSchema, "changed import")
	write(t, root, compiledPartSource, "changed include")
	const added = "internal/plugins/new/yang/ze-new.yang"
	write(t, root, added, "invalid new input")
	require.NoError(t, os.Remove(filepath.Join(root, migrationSchema)))
	stale, err := CheckCompiledSources(root)
	require.NoError(t, err)
	require.Equal(t, []string{bgpSchema, migrationSchema, compiledPartSource, compiledHostSource, added}, stale)
}

// TestWriteCompiledRemovesObsoleteGeneratedFiles deletes the last .yang source
// in a schema package and proves WriteCompiled removes its obsolete generated
// Go so a subsequent CheckCompiled reports clean.
// VALIDATES: WriteCompiled computes and removes obsolete compiler-owned artifacts.
// PREVENTS: stale compiled.go/register.go surviving ./le yang glue update after a
// schema directory's last .yang file is deleted.
func TestWriteCompiledRemovesObsoleteGeneratedFiles(t *testing.T) {
	root := compiledFixture(t)
	const (
		extraSource = "internal/plugins/obsolete/yang/ze-obsolete.yang"
		extraGo     = "internal/plugins/obsolete/yang/compiled.go"
		extraReg    = "internal/plugins/obsolete/yang/register.go"
	)
	write(t, root, extraSource, `module ze-obsolete {
		yang-version 1.1;
		namespace "urn:ze:obsolete";
		prefix obs;
		leaf note { type string; }
	}`)

	_, err := WriteCompiled(root)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, extraGo))
	require.FileExists(t, filepath.Join(root, extraReg))

	require.NoError(t, os.Remove(filepath.Join(root, extraSource)))

	stale, err := CheckCompiled(root)
	require.NoError(t, err)
	require.Contains(t, stale.Stale, extraGo)
	require.Contains(t, stale.Stale, extraReg)

	_, err = WriteCompiled(root)
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(root, extraGo))
	require.NoFileExists(t, filepath.Join(root, extraReg))

	clean, err := CheckCompiled(root)
	require.NoError(t, err)
	require.Empty(t, clean.Stale)
}

func readCompiledFixtureFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	require.NoError(t, err)
	return string(data)
}
