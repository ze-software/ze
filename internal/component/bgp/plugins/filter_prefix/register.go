package filter_prefix

import (
	fpyang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_prefix/yang"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// filterTypeName is the pure-data prefix-list this plugin owns under the policy root.
const filterTypeName = "prefix-list"

func init() {
	// The prefix-list condition of a policy statement or match instance
	// (condition.go), keyed like the pure-data list it names.
	prefixListCondition := policy.MustRegisterMatchCondition(filterTypeName,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily}, false)
	policy.RouteConditions.MustAdd(prefixListCondition, compileRouteCondition)
	// The same condition at a BGP chain, judged prefix by prefix.
	policychain.MatchConditions.MustAdd(prefixListCondition, compileBGPCondition)
	// Its decision line, the one the list's filter writes.
	policychain.MustAddMatchReporter(prefixListCondition,
		policychain.MatchReporter{Enabled: bgpReportEnabled, Compile: compileBGPReport})
	// The leaf naming a list completes and is checked at commit through this
	// source (prefix_list_reference.go).
	yang.RegisterReferenceSource(prefixListReferenceSource, prefixListReference)
	// Original-tree validation checks prefix-list bounds and commit-only
	// address-group constraints even on unattached prefix-lists (validate.go).
	if err := config.RegisterTreeValidator(prefixListBoundsValidator, validatePolicyPrefixLists); err != nil {
		panic("BUG: bgp-filter-prefix: prefix-list bounds validator registration failed: " + err.Error())
	}

	reg := registry.Registration{
		Name:                    "bgp-filter-prefix",
		Description:             "Named prefix-list filter (CIDR + ge/le + accept/reject)",
		ConfigRoots:             []string{policy.RootName + "/" + filterTypeName},
		ConfigReads:             []string{policy.RootName},
		Dependencies:            []string{policy.PluginName},
		YANG:                    fpyang.ZeFilterPrefix,
		RunEngine:               RunFilterPrefix,
		InProcessConfigVerifier: verifyPrefixConfig,
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return fpyang.ZeFilterPrefix.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
}
