// Design: docs/architecture/config/yang-config-design.md -- ownership of shared config nodes.

package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// TestSchemaRefusesASecondDefinitionNamingBothModules exercises the ordinary
// schema builder with a local compiled module that redefines the service root.
//
// VALIDATES: the schema refuses a duplicate with the node, both module names,
// and the augment statement to enter in the defining module.
// PREVENTS: compiled-in module order deciding which declaration Ze keeps.
func TestSchemaRefusesASecondDefinitionNamingBothModules(t *testing.T) {
	const duplicate = `module zz-duplicate-service-conf {
    namespace "urn:ze:test:duplicate-service";
    prefix duplicate;
    container service {
        leaf surprise { type string; }
    }
}`
	t.Cleanup(yangtest.UseModule(t, "zz-duplicate-service-conf.yang", duplicate))

	schema, err := config.YANGSchema()
	require.Nil(t, schema)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), `"zz-duplicate-service-conf"`)
	require.Contains(t, refusal.Problem(), `"ze-service-conf"`)
	require.Contains(t, refusal.Problem(), `"service"`)
	require.Contains(t, refusal.Fix(), "import ze-service-conf { prefix svc; }")
	require.Contains(t, refusal.Fix(), `augment "/svc:service"`)
}

// TestJoinRefusesReplacingServiceByDeviation checks that the joined schema
// still reserves the service root that the compiled-in module owns.
func TestJoinRefusesReplacingServiceByDeviation(t *testing.T) {
	const replacement = `module zz-replace-service-conf {
    namespace "urn:ze:test:replace-service";
    prefix replacement;
    import ze-service-conf { prefix svc; }
    deviation "/svc:service" { deviate not-supported; }
    container service { leaf replacement { type string; } }
}`
	joined, err := config.JoinExternalModules([]configyang.ExternalModule{{
		Plugin:    "service-replacement",
		Module:    "zz-replace-service-conf",
		Namespace: "urn:ze:test:replace-service",
		Text:      replacement,
	}})
	require.Nil(t, joined)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), `of plugin "service-replacement" defines top-level node "service"`)
	require.Contains(t, refusal.Problem(), `"ze-service-conf", compiled into ze already defines`)
	require.Contains(t, refusal.Fix(), `augment "/svc:service"`)
}

// TestSchemaRefusesEffectiveRootBelowChoice exercises two legal YANG paths
// that would collide after Ze flattens the choice in its config tree.
func TestSchemaRefusesEffectiveRootBelowChoice(t *testing.T) {
	const owner = `module aa-choice-root-conf {
    namespace "urn:ze:test:choice-root";
    prefix owner;
    choice mode {
        case primary {
            container shared { leaf value { type string; } }
        }
    }
}`
	const duplicate = `module zz-choice-root-conf {
    namespace "urn:ze:test:duplicate-choice-root";
    prefix duplicate;
    container shared { leaf extra { type string; } }
}`
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleFromText("aa-choice-root-conf.yang", owner))
	require.NoError(t, loader.AddModuleFromText("zz-choice-root-conf.yang", duplicate))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	schema, err := config.SchemaOf(resolved)
	require.Nil(t, schema)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), `"shared"`)
	require.Contains(t, refusal.Fix(), `augment "/owner:mode/owner:primary/owner:shared"`)
}
