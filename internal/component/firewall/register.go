// Design: docs/architecture/firewall/README.md -- Firewall plugin registration
// Related: engine.go -- runEngine entry point driven by this registration

package firewall

import (
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	firewallyang "github.com/ze-software/ze/internal/component/firewall/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

func firewallSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventDefault},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventClearSourceDefaults},
	}
}

func firewallReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: policygroup.NoticeNamespace + ":" + policygroup.EventDatasetStored},
	}
}

var (
	eventBusMu  sync.Mutex
	eventBusRef ze.EventBus
)

func setEventBusRef(eb ze.EventBus) {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	eventBusRef = eb
}

func getEventBusRef() ze.EventBus {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	return eventBusRef
}

// vppPlugin is the registration name of the VPP component
// (internal/component/vpp), which the VPP firewall backend
// (internal/plugins/firewall/vpp) drives. backendVPP is the backend leaf value
// that selects that backend. The two spellings match, but one names a plugin
// and the other a value of the leaf. The optional edge orders firewall after
// vpp whenever both run, as the StartAfter it replaces did, and the config
// need pulls vpp only when the leaf selects it. In a build without ze_vpp that
// value is refused at validate, commit and boot, before LoadBackend would fail
// at apply.
const (
	vppPlugin           = "vpp"
	backendVPP          = "vpp"
	configRootPolicy    = "policy"
	configRootNetwork   = "network"
	configRootInterface = "interface"
)

func init() { //nolint:gochecknoinits // plugin registration
	config.MustRegisterMisplacedBlock([]string{ConfigRoot, traceLeafTable, traceLeafChain, fwLeafTerm}, "from", "when")

	if err := policygroup.RegisterPacketSetSource(dynamicSourceNode, parseDynamicPacketSet); err != nil {
		panic("BUG: firewall: register dynamic address-group source failed: " + err.Error())
	}
	if err := policygroup.RegisterPacketSetSource(externalSourceNode, parseExternalPacketSet); err != nil {
		panic("BUG: firewall: register external address-group source failed: " + err.Error())
	}

	// Read-only grant over sourced policy address-group datasets, pointers, and
	// the monotonic generation counter. Writes remain exclusive to address-group.
	statestore.RegisterPluginReadKeys(
		"firewall",
		zefs.KeyAddressGroupDataset,
		zefs.KeyAddressGroupSet,
		zefs.KeyAddressGroupGeneration,
	)
	if err := transaction.RegisterFilterRestoreConfigRoot(ConfigRoot, ConfigRoot); err != nil {
		panic("BUG: firewall: restore operation registration failed: " + err.Error())
	}
	if err := storage.RegisterRestoreInputSelector(ConfigRoot, []string{ConfigRoot, configRootPolicy}, selectSourcedGroupRestoreInputs); err != nil {
		panic("BUG: firewall: restore input selector registration failed: " + err.Error())
	}
	if err := RegisterRestoreTableBuilder(ConfigRoot, buildRestoredFirewallTables); err != nil {
		panic("BUG: firewall: restore table builder registration failed: " + err.Error())
	}

	// The helper tables are this engine's own, registered under
	// conntrackHelperOwner; an operator table of the same name would merge
	// into them (reservation.go).
	MustReserveTableNames(conntrackHelperOwner, TableControl{
		Plugin:  "firewall component's conntrack helpers",
		Decides: "the helper modules of the system conntrack configuration",
		Command: "show firewall ruleset | limit name conntrack_helpers",
	}, conntrackHelperTableInet, conntrackHelperTableIP)

	// The VRF conntrack-zone table is this engine's own, registered under
	// vrfConntrackOwner; an operator table of the same name would merge into it.
	MustReserveTableNames(vrfConntrackOwner, TableControl{
		Plugin:  "firewall component's VRF conntrack zones",
		Decides: "the original-direction conntrack zones of configured network instances",
		Command: "show firewall ruleset | limit name vrf_conntrack",
	}, vrfConntrackTableName)

	reg := registry.Registration{
		Name:        "firewall",
		Description: "Packet filter and NAT rules (nftables on Linux)",
		Features:    "yang",
		YANG:        firewallyang.ZeFirewallConf,
		// `system conntrack` is the second root: its helpers lower to nftables
		// tables, so a config that lists one starts this engine with no
		// `firewall {}` block, and the transaction verifies, applies and rolls
		// back the helper tables with the firewall tables (engine.go).
		ConfigRoots:          []string{ConfigRoot, configRootConntrack},
		ConfigReads:          []string{configRootPolicy, configRootNetwork, configRootInterface},
		OptionalDependencies: []string{vppPlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{"firewall", "backend"},
			Value:     backendVPP,
			Providers: []string{vppPlugin},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           backendLeafPath,
			Roots:              []string{ConfigRoot, configRootConntrack},
			RegisteredBackends: RegisteredBackends,
		},
		// The firewall is an essential service: a router that comes up
		// without its filter is exposed, so ze never starts with the firewall
		// left out (plan/records/ruling-essential-services-hold-boot.md).
		HoldsBoot:               true,
		InProcessConfigVerifier: VerifyConfig,
		Sends:                   firewallSends(),
		Receives:                firewallReceives(),
		Commands:                firewallCommandDecls(),
		RunEngine:               runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBusRef(eb)
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			bindMetrics(reg)
		},
		// The engine loads the firewall backend and applies the table registry
		// every other component of the daemon registers into.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: firewall: registration failed: " + err.Error())
	}
	// An extra root registered after this point adds itself to the firewall from its
	// owner's init() (policygroup.RegisterExtraConfigRead).
	for _, root := range policygroup.RegisterExtraConfigReader(ConfigRoot) {
		if err := registry.AddConfigRead(ConfigRoot, root); err != nil {
			panic("BUG: firewall: add extra config read failed: " + err.Error())
		}
		if err := storage.AddRestoreInputSelectorRoot(ConfigRoot, root); err != nil {
			panic("BUG: firewall: add extra restore input selector root failed: " + err.Error())
		}
	}
	const cmdShowFirewallTrace = "show firewall trace"
	command.RegisterShape([]string{cmdShowFirewallTrace}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowFirewallTrace},
		command.ColumnOrder{traceLeafTable, fwLeafFamily, traceLeafChain, "verdict", "matched-chain", "matched-term", "default-policy", "incomplete", "steps"},
	)
	command.RegisterAddressFields([]string{cmdShowFirewallTrace})
	command.RegisterShape([]string{cmdAppliedDestinations}, command.ShapeDoc)
	command.RegisterShape([]string{cmdClearBarrier}, command.ShapeDoc)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-firewall:show-trace",
			Handler:    handleShowFirewallTrace,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    wireMethodAppliedDestinations,
			Handler:       forwardAppliedDestinations,
			PluginCommand: cmdAppliedDestinations,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    wireMethodClearBarrier,
			Handler:       forwardClearBarrier,
			PluginCommand: cmdClearBarrier,
		},
	)
}
