package filter_irr

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	firryang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_irr/yang"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-filter-irr when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

func filterIRRBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: "bgp:refresh"},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventPeerReadinessChanged},
		{Message: events.NamespaceCLI + ":show bgp peer"},
		{Message: events.NamespaceCLI + ":request peer"},
		{Message: events.NamespaceCLI + ":" + cmdShowFetches},
		{Message: store.NoticeNamespace + ":" + store.EventInterestChanged},
	}
}

func filterIRRBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: store.NoticeNamespace + ":" + store.EventDatasetStored},
	}
}

func init() {
	filterapi.MustRegisterFilterNameForm(pluginName, "an AS-SET name, such as AS-TEST or AS64500:AS-CUSTOMERS")
	filterapi.MustRegisterFilterNamesTakeNoVariable(pluginName)
	if err := irr.RegisterConsumer(pluginName, bgpIRRNeeds); err != nil {
		panic("BUG: bgp-filter-irr: consumer registration failed: " + err.Error())
	}
	if err := transaction.RegisterFilterRestoreParticipant(pluginName, transaction.FilterRestoreParticipant{
		Root: configRootBGP, EnrollOnRootChange: true, HoldBGPImports: true,
	}); err != nil {
		panic("BUG: bgp-filter-irr: restore operation registration failed: " + err.Error())
	}
	// The filter tells the irr plugin what it enforces through its own interest
	// key, meta/irr-interest/bgp-filter-irr, and no other consumer's; it reads
	// the datasets, pointers, bindings and generation the irr plugin writes
	// (docs/architecture/irr-owner.md).
	statestore.RegisterPluginKeyInstance(pluginName, zefs.KeyIRRInterest, pluginName)
	statestore.RegisterPluginReadKeys(pluginName,
		zefs.KeyIRRDataset, zefs.KeyIRRSet, zefs.KeyIRRASN, zefs.KeyIRRGeneration)
	if err := storage.RegisterRestoreInputSelector(pluginName, []string{configRootBGP, store.OwnerConfigRoot}, selectIRRRestoreInputs); err != nil {
		panic("BUG: bgp-filter-irr: restore input registration failed: " + err.Error())
	}
	for _, meta := range irrDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-filter-irr: diagnostic code " + meta.Code + " registration failed: " + err.Error())
		}
	}
	for _, ev := range irrEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-filter-irr: doctor event code " + ev.Code + " registration failed: " + err.Error())
		}
	}

	reg := registry.Registration{
		Name:        pluginName,
		Description: "IRR-based prefix-list filter for eBGP peers",
		Features:    "yang",
		YANG:        firryang.ZeFilterIrr,
		ConfigRoots: []string{configRootBGP, instanceRootBGP},
		// The irr plugin fetches and stores the lists this filter enforces, so it
		// starts whenever the filter runs, and before it.
		Dependencies:            []string{configRootBGP, store.OwnerPlugin},
		RunEngine:               runFilterIRR,
		InProcessConfigVerifier: verifyIRRConfig,
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		Sends:                   filterIRRBusSends(),
		Receives:                filterIRRBusReceives(),
		Filters:                 filterDecls(), // the Stage 1 declaration: config load knows irr serves filters
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         irrConfigCheckName,
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2140,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes:        []string{codeIRRASSetInvalid, codeIRRNoRefresh},
			Check:        checkIRRConfig,
		}},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return firryang.ZeFilterIrr.SourceText() }
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: bgp-filter-irr: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: bgp-filter-irr: config need of the network instances: " + err.Error())
	}
}
