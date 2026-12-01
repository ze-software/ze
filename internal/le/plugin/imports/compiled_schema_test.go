// Design: docs/architecture/config/yang-config-design.md -- built-in YANG registration.
package pluginimports

import (
	"slices"
	"strings"
	"testing"
)

func TestSchemaDiscoveryIncludesCoreAndExcludesMigration(t *testing.T) {
	root := fixture(t)
	const core = "internal/component/config/yang/coreyang"
	const migration = "internal/exabgp/migration/yang"
	write(t, root, core+"/register.go", "package coreyang\nimport schema \""+module+"/internal/component/config/yang\"\nfunc init() { schema.RegisterCompiledModule(Declaration) }\n")
	write(t, root, migration+"/register.go", "package yang\nimport \""+module+"/internal/component/config/yang/model\"\nfunc CompiledModules() []*model.Module { return nil }\n")

	schemas, err := discoverSchemas(root, module)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{module + "/" + core, module + "/internal/plugins/host/yang"}
	if !slices.Equal(schemas, want) {
		t.Fatalf("schema composition = %v, want %v", schemas, want)
	}
}

// VALIDATES: Write and Check use the same production population for relative and absolute roots.
// PREVENTS: test-only schema registrations or le namespaces entering a shipped daemon.
func TestCompositionDiscoveryUsesCheckoutRelativePaths(t *testing.T) {
	root := fixture(t)
	const harness = "internal/test/plugins/sample/yang"
	write(t, root, harness+"/register.go", "package yang\nimport schema \""+module+"/internal/component/config/yang\"\nfunc init() { schema.RegisterCompiledModule(Declaration) }\n")

	if _, err := Write(root); err != nil {
		t.Fatal(err)
	}
	product := readFile(t, root, allFile)
	if !strings.Contains(product, module+"/internal/plugins/host/yang") {
		t.Fatal("the production schema is missing from the composition root")
	}
	for _, excluded := range []string{harness, "internal/le/plugin/imports"} {
		if strings.Contains(product, module+"/"+excluded) {
			t.Fatalf("the product links %s", excluded)
		}
	}

	t.Chdir(root)
	written, err := Write(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(written.Written) != 0 || len(written.Removed) != 0 {
		t.Fatalf("relative root changed the composition: %+v", written)
	}
	checked, err := Check(".")
	if err != nil {
		t.Fatal(err)
	}
	if checked.Stale != "" {
		t.Fatalf("relative root reported %s as stale", checked.Stale)
	}
}
