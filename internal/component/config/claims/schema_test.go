package claims

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
)

const fixtureYANG = `module ze-fixture-conf {
  namespace "urn:ze:fixture";
  prefix zefix;
  container fixture {
    leaf size { type uint32; }
    container inner { leaf depth { type uint32; } }
    container state-only {
      config false;
      leaf counter { type uint32; }
    }
  }
  rpc fixture-rpc { input { leaf arg { type string; } } }
}`

// TestSchemaTreeSkipsNonConfigNodes checks the enumeration side.
//
// The gate's subject is config an operator can write. A state container, an
// RPC, and a notification are not that, and reporting them as unclaimed would
// bury the real findings.
//
// VALIDATES: the config-schema tree carries config data nodes only.
// PREVENTS: the gate reporting read-only state as undelivered config.
func TestSchemaTreeSkipsNonConfigNodes(t *testing.T) {
	l := compiler.NewLoader()
	if err := l.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("LoadEmbedded: %v", err)
	}
	if err := l.AddModuleFromText("ze-fixture-conf.yang", fixtureYANG); err != nil {
		t.Fatalf("AddModuleFromText: %v", err)
	}
	schema, err := l.Resolve()
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	root, err := SchemaTree(schema)
	if err != nil {
		t.Fatalf("SchemaTree: %v", err)
	}

	fixture := root.Children["fixture"]
	if fixture == nil {
		t.Fatalf("fixture container missing from the config schema tree: %v", childNames(root))
	}
	if fixture.Children["size"] == nil || !fixture.Children["size"].IsLeaf {
		t.Error("config leaf fixture/size is missing or not marked as a leaf")
	}
	if fixture.Children["inner"] == nil {
		t.Error("config container fixture/inner is missing")
	}
	if fixture.Children["state-only"] != nil {
		t.Error("state container fixture/state-only must not be in the config schema tree")
	}
	if root.Children["fixture-rpc"] != nil {
		t.Error("RPC fixture-rpc must not be in the config schema tree")
	}
	if got := fixture.Modules; len(got) != 1 || got[0] != "ze-fixture-conf" {
		t.Errorf("want the contributing module recorded, got %v", got)
	}
}

// TestSchemaTreeAttributesAugmentedConfigToItsModule checks the owner and the
// two forms of augments in the same resolved container.
//
// VALIDATES: a grouped leaf belongs to the module that places the grouping.
// PREVENTS: a claims finding blaming the container owner or library for a
// configuration node another module contributes.
func TestSchemaTreeAttributesAugmentedConfigToItsModule(t *testing.T) {
	const owner = `module ze-claims-owner-conf {
    namespace "urn:ze:test:claims-owner";
    prefix owner;
    grouping settings { leaf grouped { type string; } }
    container shared { leaf own { type string; } }
}`
	const extension = `module ze-claims-augment-conf {
    namespace "urn:ze:test:claims-augment";
    prefix more;
    import ze-claims-owner-conf { prefix owner; }
    augment "/owner:shared" {
        leaf added { type string; }
        uses owner:settings;
    }
}`
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleFromText("ze-claims-owner-conf.yang", owner))
	require.NoError(t, loader.AddModuleFromText("ze-claims-augment-conf.yang", extension))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	root, err := SchemaTree(resolved)
	require.NoError(t, err)

	shared := root.Children["shared"]
	require.NotNil(t, shared)
	require.Equal(t, []string{"ze-claims-owner-conf"}, shared.Modules)
	for _, tc := range []struct{ name, module string }{
		{"own", "ze-claims-owner-conf"},
		{"added", "ze-claims-augment-conf"},
		{"grouped", "ze-claims-augment-conf"},
	} {
		child := shared.Children[tc.name]
		require.NotNil(t, child, "missing shared/%s", tc.name)
		require.Equal(t, []string{tc.module}, child.Modules, "shared/%s", tc.name)
	}
}
