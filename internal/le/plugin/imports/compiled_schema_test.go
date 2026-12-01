// Design: docs/architecture/config/yang-config-design.md -- built-in YANG registration.
package pluginimports

import (
	"slices"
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
