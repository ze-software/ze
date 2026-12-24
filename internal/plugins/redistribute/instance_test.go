// Design: docs/guide/redistribution.md -- import rules of a network instance
// Related: instance.go -- instanceRoot, the declared root of the block
// Related: config.go -- sectionRules, which reads the section of each instance

package redistribute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// instanceSections is the delivery for a config that imports fakeredist into isis at the
// top level and into ospf in the instance red, built by the engine's own section builder.
func instanceSections(t *testing.T) []sdk.ConfigSection {
	t.Helper()
	block := func(destination string) *config.Tree {
		dest := config.NewTree()
		dest.AddListEntry("import", "fakeredist", config.NewTree())
		redist := config.NewTree()
		redist.AddListEntry("destination", destination, dest)
		return redist
	}
	red := config.NewTree()
	red.Set("table", "1001")
	red.SetContainer(configRoot, block("ospf"))
	network := config.NewTree()
	network.AddListEntry("instance", "red", red)
	tree := config.NewTree()
	tree.SetContainer(configRoot, block("isis"))
	tree.SetContainer("network", network)
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRoot, instanceRoot})
	require.NoError(t, err)
	require.Len(t, sections, 2)
	return sections
}

// VALIDATES: K-9 (4) -- the rule of red has the table of red and matches no route of the
// main table, and the rule of the top level matches no route of red. When the block of red
// goes, its rule goes and the other stays. A section that holds another instance is refused.
// PREVENTS: a route of one customer announced to a neighbor of the router itself, or the
// reverse.
//
// MUTATION: drop instanceRoot from the test of rulesFromSections, and red has no rule. Call
// ExtractRedistributeRules for every section in sectionRules, and configure fails.
func TestInstanceRulesKeepTheirTable(t *testing.T) {
	restoreGlobal(t)
	require.NoError(t, configredist.RegisterSource(configredist.RouteSource{Name: "fakeredist", Protocol: "fakeredist"}))
	accepts := func(table uint32, destination string) bool {
		_, accepted := configredist.Global().Accept(&configredist.RedistRoute{
			Table: table, Origin: "fakeredist", Source: "fakeredist", Route: ribpolicy.Route{Family: family.IPv4Unicast},
		}, destination)
		return accepted
	}

	sections := instanceSections(t)
	state := &ruleState{}
	require.NoError(t, state.configure(sections))
	assert.True(t, accepts(redTable, "ospf"), "the rule of red, a route of red")
	assert.False(t, accepts(mainTable, "ospf"), "the rule of red, a route of the main table")
	assert.True(t, accepts(mainTable, "isis"), "the top-level rule, a route of the main table")
	assert.False(t, accepts(redTable, "isis"), "the top-level rule, a route of red")

	for i := range sections {
		if sections[i].Root != instanceRoot {
			continue
		}
		require.Equal(t, "red", sections[i].NetworkInstance)
		sections[i].NetworkInstance = "blue"
		require.Error(t, state.verify(sections), "the section of blue holds the block of red")
		sections[i].NetworkInstance = "red"
		sections[i].Data = `{}`
	}
	require.NoError(t, state.verify(sections))
	require.NoError(t, state.apply())
	assert.False(t, accepts(redTable, "ospf"), "the block of red is gone")
	assert.True(t, accepts(mainTable, "isis"))
}

// VALIDATES: the filter names of an import in a network instance are checked and offered as
// those of the top level are, and the orchestrator declares the root of the instance block.
// PREVENTS: a misspelled filter in red that `ze config validate` accepts, and that stops the
// daemon when it compiles the chain.
//
// MUTATION: drop the second MustRegisterRouteChainPath call of register_reference.go, or
// instanceRoot from the ConfigRoots of the registration.
func TestInstanceImportFiltersReferenceChecked(t *testing.T) {
	reg := registry.Lookup(Name)
	require.NotNil(t, reg)
	require.Contains(t, reg.ConfigRoots, "network/instance/*/redistribute")

	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)
	v := yang.NewValidator(resolved)
	tree, err := config.ParseTreeWithYANG(`
policy { statement TAGGED { rule r1 { when { tag [ 42 ]; } action accept; } default deny; } }
network {
	instance red {
		table 1001;
		redistribute {
			destination ospf {
				import static { filters [ TAGGED ]; final accept; }
				import connected { filters [ MISSING ]; final accept; }
			}
		}
	}
}
`, nil)
	require.NoError(t, err)
	root := tree.ToPluginMap()
	path := []string{"network", "instance", "red", "redistribute", "destination", "ospf", "import", "static", "filters"}
	assert.Contains(t, v.ReferenceInstances(root, path), "TAGGED")
	var refused []string
	for _, ve := range v.ValidateReferences(root) {
		refused = append(refused, ve.Path+": "+ve.Message)
	}
	require.Len(t, refused, 1, "only the undefined name is refused: %v", refused)
	assert.Contains(t, refused[0], "MISSING")
}
