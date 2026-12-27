package filter_family

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	ffyang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_family/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// filterTypeName is the ze:filter list this plugin owns under the policy root.
	filterTypeName = "family-filter"
	// instanceRootBGP is the `bgp` block of a network instance, read alongside
	// top-level `bgp` without auto-loading this plugin.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
)

func init() {
	// The route fields the filter type reads and sets, against which a chain
	// at an attachment point is checked (spec "Fields each filter type reads
	// and sets").
	policy.MustRegisterFilterType(filterTypeName,
		[]policy.Field{policy.FieldFamily},
		nil)
	// The in-process evaluator the Loc-RIB import gate runs (rib_evaluator.go).
	policy.MustRegisterRouteEvaluator(filterTypeName, compileRouteEvaluator)

	reg := registry.Registration{
		Name:         pluginName,
		Description:  "Named address-family policy filter: remove a family's NLRI or tear down the session",
		ConfigRoots:  []string{policy.RootName + "/" + filterTypeName},
		ConfigReads:  []string{policy.RootName, configRootBGP, instanceRootBGP},
		Dependencies: []string{policy.PluginName},
		StartAfter:   []string{configRootBGP},
		YANG:         ffyang.ZeFilterFamily,
		FilterTypes:  []string{filterTypeName},
		// The Stage 1 registration (runFilterFamily) declares the same grant.
		Sends:     filterapi.DefinitionSends(),
		RunEngine: runFilterFamily,
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return ffyang.ZeFilterFamily.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
}
