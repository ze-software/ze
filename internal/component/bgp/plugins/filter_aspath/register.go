package filter_aspath

import (
	fayang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath/yang"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// filterTypeName is the pure-data as-path-list this plugin owns under the policy root.
const filterTypeName = "as-path-list"

// configRoot is the nested policy list path that auto-loads this plugin.
const configRoot = policy.RootName + "/" + filterTypeName

func init() {
	// The as-path condition of a policy statement or match instance
	// (condition.go), keyed by the field it reads and judged at a BGP chain
	// only: a Loc-RIB route carries no AS path, so a rule naming it there is
	// refused.
	asPathCondition := policy.MustRegisterMatchCondition(policy.FieldASPath.String(),
		[]policy.Field{policy.FieldASPath}, false)
	policychain.MatchConditions.MustAdd(asPathCondition, compileBGPCondition)
	// Its decision line, the one the filter writes (condition.go).
	policychain.MustAddMatchReporter(asPathCondition,
		policychain.MatchReporter{Enabled: bgpReportEnabled, Compile: compileBGPReport})
	// The leaf naming a list completes and is checked at commit through this
	// source (as_path_list_reference.go).
	yang.RegisterReferenceSource(asPathListReferenceSource, asPathListReference)

	reg := registry.Registration{
		Name:                    "bgp-filter-aspath",
		Description:             "Named AS-path regex filter (ordered entries, first match wins, accept/reject)",
		ConfigRoots:             []string{configRoot},
		ConfigReads:             []string{policy.RootName},
		Dependencies:            []string{policy.PluginName},
		YANG:                    fayang.ZeFilterAsPath,
		RunEngine:               runFilterAsPath,
		InProcessConfigVerifier: verifyAsPathConfig,
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return fayang.ZeFilterAsPath.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
}
