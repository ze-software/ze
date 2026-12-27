package filter_community

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	fcyang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	filterCommunityPluginName = "bgp-filter-community"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-filter-community when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

func init() {
	// Register AttrModHandlers for community attribute codes (progressive
	// build path).
	filterapi.RegisterAttrModHandler(byte(attribute.AttrCommunity), communityAttrModHandler)
	filterapi.RegisterAttrModHandler(byte(attribute.AttrLargeCommunity), largeCommunityAttrModHandler)
	filterapi.RegisterAttrModHandler(byte(attribute.AttrExtCommunity), extCommunityAttrModHandler)

	// JSON formatters for community attributes.
	attribute.RegisterJSONFormatter(attribute.AttrCommunity, "communities", appendCommunitiesJSON)
	attribute.RegisterJSONFormatter(attribute.AttrLargeCommunity, "large-communities", appendLargeCommunitiesJSON)
	attribute.RegisterJSONFormatter(attribute.AttrExtCommunity, "extended-communities", appendExtCommunitiesJSON)
	attribute.RegisterJSONFormatter(attribute.AttrIPv6ExtCommunity, "ipv6-extended-communities", appendIPv6ExtCommunitiesJSON)

	// The members' view readers (community_filter.go), resolved once the
	// session facts are registered.
	resolveCommunityReaders()

	reg := registry.Registration{
		Name:        filterCommunityPluginName,
		Description: "Community tag/strip filter (standard, large, extended)",
		ConfigRoots: []string{configRootBGP, instanceRootBGP},
		// RFC 7999 blackhole prefix authorizations resolve policy address
		// groups, so the plugin reads policy without auto-loading on policy-only
		// configs.
		ConfigReads:  []string{policy.RootName},
		Dependencies: []string{configRootBGP},
		YANG:         fcyang.ZeFilterCommunity,
		Sends:        filterapi.DefinitionSends(),
		RunEngine:    runFilterCommunity,
		// The members an operator names in a peer's chain and the RFC 7999
		// Section 3.1 agreement check inserted on bilateral eBGP export,
		// served by evaluateCommunityFilter (community_filter.go).
		Filters:          communityFilterDecls(),
		FilterInsertions: communityInsertions(),
		// The counters of the members (metrics.go).
		ConfigureMetrics: setMetricsRegistry,
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         blackholeWithheldCheckName,
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2150,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorBGPBlackholeWithheld},
			Check:        checkBlackholeWithheld,
		}},
	}
	// The forked form (`ze plugin bgp-filter-community`) runs the engine over
	// TLS connect-back, as every external plugin does. A handler that returns
	// at once leaves the daemon waiting on a connect-back that never comes.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return fcyang.ZeFilterCommunity.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{filterCommunityPluginName},
	}); err != nil {
		panic("BUG: " + reg.Name + ": config need of the network instances: " + err.Error())
	}
}
