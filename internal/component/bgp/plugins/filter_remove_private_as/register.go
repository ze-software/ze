package filter_remove_private_as

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	frpayang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_remove_private_as/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// The BGP daemon appears twice under one spelling: as the config subtree
// listed in Stage 1 WantsConfig, and as the plugin this filter orders after
// when BGP is selected. Each meaning gets its name.
const (
	configRootBGP = "bgp"
	pluginNameBGP = "bgp"
)

// filterTypeName is the ze:filter list this plugin owns under the policy root.
const filterTypeName = "remove-private-as"

func init() {
	// The route fields the filter type reads and sets, against which a chain
	// at an attachment point is checked (spec "Fields each filter type reads
	// and sets").
	policy.MustRegisterFilterType(filterTypeName,
		[]policy.Field{policy.FieldASPath},
		[]policy.Field{policy.FieldASPath})
	reg := registry.Registration{
		Name:         "bgp-filter-remove-private-as",
		Description:  "Named AS-path action filter that removes RFC 6996 Private Use ASNs",
		ConfigRoots:  []string{policy.RootName + "/" + filterTypeName},
		ConfigReads:  []string{policy.RootName},
		Dependencies: []string{policy.PluginName},
		StartAfter:   []string{pluginNameBGP},
		YANG:         frpayang.ZeFilterRemovePrivateAS,
		FilterTypes:  []string{filterTypeName},
		Sends:        filterapi.DefinitionSends(),
		RunEngine:    runFilterRemovePrivateAS,
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return frpayang.ZeFilterRemovePrivateAS.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
}
