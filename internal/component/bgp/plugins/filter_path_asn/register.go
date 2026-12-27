package filter_path_asn

import (
	fpayang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_path_asn/yang"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// filterTypeName is the ze:filter list this plugin owns under the policy root.
	filterTypeName = "reject-asn"
	// instanceRootBGP is the `bgp` block of a network instance, read alongside
	// top-level `bgp` without auto-loading this plugin.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
)

func init() {
	// The route fields the filter type reads and sets, against which a chain
	// at an attachment point is checked (spec "Fields each filter type reads
	// and sets").
	policy.MustRegisterFilterType(filterTypeName,
		[]policy.Field{policy.FieldASPath},
		nil)

	// The reject-asn condition of a match instance (condition.go), keyed like
	// the list it names and judged at a BGP chain. The Loc-RIB route carries
	// no AS path, so it has no check there.
	rejectASNCondition := policy.MustRegisterMatchCondition(filterTypeName,
		[]policy.Field{policy.FieldASPath}, false)
	policychain.MatchConditions.MustAdd(rejectASNCondition, compileBGPCondition)
	// Its decision line, the one the filter writes (condition.go).
	policychain.MustAddMatchReporter(rejectASNCondition,
		policychain.MatchReporter{Enabled: bgpReportEnabled, Compile: compileBGPReport})
	// The match leaf naming a list completes and is checked at commit
	// through this source (reject_asn_reference.go).
	yang.RegisterReferenceSource(rejectASNReferenceSource, rejectASNReference)

	reg := registry.Registration{
		Name:         "bgp-filter-path-asn",
		Description:  "Named reject-asn list: rejects a route whose AS_PATH carries a listed ASN at a listed position",
		ConfigRoots:  []string{policy.RootName + "/" + filterTypeName},
		ConfigReads:  []string{policy.RootName, configRootBGP, instanceRootBGP},
		Dependencies: []string{policy.PluginName},
		StartAfter:   []string{configRootBGP},
		YANG:         fpayang.ZeFilterPathAsn,
		RunEngine:    runFilterPathASN,
		Commands:     commandDecls(),
	}
	// The forked form (`ze plugin <name>`) runs the engine over TLS
	// connect-back, as every external plugin does.
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return fpayang.ZeFilterPathAsn.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
	}
	// The match condition runs in the daemon even when the command owner is
	// forked. Bind its counters there, never through the child's publisher.
	registry.InjectPluginMetrics(reg.Name, setMetricsRegistry)
}
