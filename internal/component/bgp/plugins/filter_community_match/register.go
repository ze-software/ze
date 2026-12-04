package filter_community_match

import (
	cmyang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match/yang"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// filterTypeName is the pure-data community-match list this plugin owns under
// the policy root.
const filterTypeName = "community-match"

func init() {
	communityFields := []policy.Field{
		policy.FieldCommunity,
		policy.FieldLargeCommunity,
		policy.FieldExtendedCommunity,
	}

	// The named community-match list condition for policy statements
	// (`when { community-match NAME; }`), judged at a BGP chain over the
	// attributes' octets.
	communityMatchCondition := policy.MustRegisterMatchCondition(filterTypeName, communityFields, false)
	policychain.MatchConditions.MustAdd(communityMatchCondition, compileBGPCondition)
	policychain.MustAddMatchReporter(communityMatchCondition,
		policychain.MatchReporter{Enabled: bgpReportEnabled, Compile: compileBGPReport})

	// Legacy `match { community NAME; }` condition kept until policy match is
	// retired and `when { community [ ... ]; }` switches to inline communities.
	communityCondition := policy.MustRegisterMatchCondition(policy.FieldCommunity.String(), communityFields, false)
	policychain.MatchConditions.MustAdd(communityCondition, compileBGPCondition)
	policychain.MustAddMatchReporter(communityCondition,
		policychain.MatchReporter{Enabled: bgpReportEnabled, Compile: compileBGPReport})

	// The leaf naming a list completes and is checked at commit through this
	// source (community_match_reference.go).
	yang.RegisterReferenceSource(communityMatchReferenceSource, communityMatchReference)

	reg := registry.Registration{
		Name:                    "bgp-filter-community-match",
		Description:             "Named community match filter (ordered entries, first match wins, accept/reject)",
		ConfigRoots:             []string{configRootBGP},
		ConfigReads:             []string{policy.RootName},
		Dependencies:            []string{configRootBGP, policy.PluginName},
		YANG:                    cmyang.ZeFilterCommunityMatch,
		RunEngine:               runFilterCommunityMatch,
		InProcessConfigVerifier: verifyCommunityMatchConfig,
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return cmyang.ZeFilterCommunityMatch.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
}
