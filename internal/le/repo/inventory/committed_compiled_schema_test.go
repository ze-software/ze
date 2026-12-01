// Design: docs/architecture/plugin/feature-gates.md -- committed YANG provenance.
package repoinventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCommittedCompiledSchemaNamesItsExactSource(t *testing.T) {
	const module = "module compiled-schema { namespace urn:example; prefix c; }\n"
	const schemaDir = "internal/extra/schema"
	const schemaFile = schemaDir + "/compiled-schema.yang"

	for _, fixture := range []struct {
		name      string
		source    string
		wantError string
	}{
		{name: "source recorded by generator", source: module},
		{name: "source changed", source: strings.TrimSpace(module), wantError: "compiled YANG source does not match the committed file " + schemaFile},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := committedInventoryFixture(t)
			const base = "github.com/ze-software/ze/internal/"
			write(t, root, "cmd/ze/main.go", "package main\nimport _ "+strconv.Quote(base+"plugins/example")+"\nfunc main() {}\n")
			write(t, root, "internal/component/config/yang/model/module.go", "package model\ntype Module struct { Name string; Sources []Source }; type Source struct { Name, File, Text string }\n")
			write(t, root, "internal/component/config/yang/register.go", "package yang\nimport "+strconv.Quote(base+"component/config/yang/model")+"\nfunc RegisterCompiledModule(*model.Module) {}\n")
			write(t, root, "internal/component/plugin/registry/registry.go", "package registry\nimport "+strconv.Quote(base+"component/config/yang/model")+"\ntype Registration struct { Name string; YANG *model.Module; RunEngine func() }; func Register(Registration) error { return nil }\n")
			write(t, root, "internal/plugins/example/register.go", "package example\nimport r "+strconv.Quote(base+"component/plugin/registry")+"\nimport "+strconv.Quote(base+"extra/schema")+"\nfunc engine() {}\nfunc init() { _ = r.Register(r.Registration{Name: \"example\", RunEngine: engine, YANG: schema.CompiledSchema}) }\n")
			write(t, root, schemaDir+"/compiled.go", "package schema\nimport "+strconv.Quote(base+"component/config/yang/model")+"\nvar CompiledSchema = &model.Module{Name: \"compiled-schema\", Sources: []model.Source{model.Source{Name: \"compiled-schema\", File: "+strconv.Quote(schemaFile)+", Text: "+strconv.Quote(module)+"}}}\n")
			write(t, root, schemaDir+"/register.go", "package schema\nimport "+strconv.Quote(base+"component/config/yang")+"\nfunc init() { yang.RegisterCompiledModule(CompiledSchema) }\n")
			write(t, root, schemaFile, fixture.source)
			write(t, root, "test/fixtures/duplicate.yang", module)
			commitInventoryFixture(t, root)

			snapshot, err := ReadCommitted(context.Background(), root)
			if err != nil {
				t.Fatal(err)
			}
			plugins, err := snapshot.DeclaredPlugins()
			if fixture.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), fixture.wantError) {
					t.Fatalf("stale compiled registration error = %v, want %q", err, fixture.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(plugins) != 1 || !plugins[0].HasYANG || !slices.Equal(plugins[0].YANGFiles, []string{schemaFile}) {
				t.Fatalf("plugins = %+v, want example with exact schema %s", plugins, schemaFile)
			}
			if directory := moduleDirectories(t, snapshot)["compiled-schema.yang"]; directory != schemaDir {
				t.Fatalf("compiled schema directory = %q, want %q", directory, schemaDir)
			}
		})
	}
}

// The old tracked-literal check above still applies to older commits. A new
// commit must supply the same registration and source identity when neither
// generated file is in Git or available in the working tree.
func TestCommittedCompiledSchemaDerivesIgnoredSources(t *testing.T) {
	const schemaDir = "internal/plugins/example/yang"
	const schemaFile = schemaDir + "/compiled-schema.yang"
	root := t.TempDir()
	write(t, root, ".gitignore", "/"+schemaDir+"/compiled.go\n/"+schemaDir+"/register.go\n")
	write(t, root, "go.mod", "module github.com/ze-software/ze\n\ngo 1.26\n")
	write(t, root, "feature-gates.txt", "ze_example internal/plugins/example\n")
	write(t, root, compiledYANGCacheMarker, "package yangglue\n")
	write(t, root, "cmd/ze/main.go", `package main
import _ "github.com/ze-software/ze/internal/plugins/example"
func main() {}
`)
	write(t, root, "internal/component/config/yang/model/module.go", `package model
type Module struct { Name string; Sources []Source }
type Source struct { Name, File, Text string }
`)
	write(t, root, "internal/component/config/yang/register.go", `package yang
import "github.com/ze-software/ze/internal/component/config/yang/model"
func RegisterCompiledModule(*model.Module) {}
`)
	write(t, root, "internal/component/plugin/registry/registry.go", `package registry
import "github.com/ze-software/ze/internal/component/config/yang/model"
type Registration struct { Name string; YANG *model.Module; RunEngine func() }
func Register(Registration) error { return nil }
`)
	write(t, root, "internal/plugins/example/register.go", `package example
import "github.com/ze-software/ze/internal/component/plugin/registry"
import "github.com/ze-software/ze/internal/plugins/example/yang"
func engine() {}
func init() { _ = registry.Register(registry.Registration{Name: "example", RunEngine: engine, YANG: yang.CompiledSchema}) }
`)
	source := "module compiled-schema { namespace \"urn:example\"; prefix c; }\n"
	write(t, root, schemaFile, source)
	write(t, root, "internal/plugins/example/testdata/yang/compiled-schema.yang", source)
	committedGit(t, root, "init", "--initial-branch=main")
	commitInventoryFixture(t, root)

	check := func() {
		t.Helper()
		snapshot, err := ReadCommitted(context.Background(), root)
		if err != nil {
			t.Fatal(err)
		}
		plugins, err := snapshot.DeclaredPlugins()
		if err != nil {
			t.Fatal(err)
		}
		if len(plugins) != 1 || !plugins[0].HasYANG || !slices.Equal(plugins[0].YANGFiles, []string{schemaFile}) {
			t.Fatalf("plugins = %+v, want example with exact schema %s", plugins, schemaFile)
		}
		if directory := moduleDirectories(t, snapshot)["compiled-schema.yang"]; directory != schemaDir {
			t.Fatalf("compiled schema directory = %q, want %q", directory, schemaDir)
		}
	}
	check()
	for _, generated := range []string{schemaDir + "/compiled.go", schemaDir + "/register.go"} {
		if _, err := os.Stat(filepath.Join(root, generated)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inventory wrote %s, stat error = %v", generated, err)
		}
		write(t, root, generated, "this file must never be read\n")
	}
	write(t, root, schemaFile, "this edit is outside the selected commit\n")
	check()
}
