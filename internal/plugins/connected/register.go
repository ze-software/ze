// Design: docs/architecture/rib/unified-locrib.md -- connected plugin registration

package connected

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/slogutil"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	connectedyang "github.com/ze-software/ze/internal/plugins/connected/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func connectedSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: connectedevents.Namespace + ":" + redistevents.EventType},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventAddressReplayRequest},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
	}
}

func connectedReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventAddrAdded},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventAddrRemoved},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventInstanceAddrAdded},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventInstanceAddrRemoved},
		{Message: redistevents.ReplayNamespace + ":" + redistevents.ReplayRequestEventType},
	}
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []rpc.CommandDecl {
	return []rpc.CommandDecl{
		{
			// The hidden command of the connected provider of show rib: its
			// answer is show rib's routes envelope, so it declares show rib's
			// columns.
			Name:          cmdShowRIBProvider,
			Shape:         rpc.AnswerTypeTable,
			Columns:       ribrows.CoreColumns(),
			AddressFields: []string{ribrows.KeyPrefix, ribrows.KeyNextHop},
			Instance:      true,
		},
	}
}

func init() {
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: diagnostic.CodeDoctorPluginPanic}); err != nil {
		panic("BUG: connected replay diagnostic registration refused: " + err.Error())
	}
	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	policy.MustRegisterRouteAttachment(pluginName, "connected import",
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldInterface},
		[]policy.Field{policy.FieldDistance, policy.FieldTag})
	// The import chain is compiled into the Loc-RIB gate by the policy plugin.
	policy.MustRegisterRIBImport(policy.RIBImport{Attachment: "connected import", Root: pluginName, Scope: policy.RIBScopeSource, Protocol: pluginName})

	// Register the redistribute source at init so `import connected` resolves
	// during `ze config validate`, which imports plugins without starting their
	// engines.
	registerConnectedSources()

	// Connected answers `show rib connected` (show rib | limit protocol
	// connected) as the connected protocol provider of show rib, through its
	// hidden command (show_rib_provider.go).
	command.RegisterProtocolProvider(ribProvider())

	reg := registry.Registration{
		Name:                    pluginName,
		Description:             "Connected routes: redistribute directly connected interface prefixes",
		Features:                "yang",
		YANG:                    connectedyang.ZeConnectedConf,
		ConfigRoots:             []string{pluginName},
		SupportsNetworkInstance: true,
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies: []string{policy.PluginName},
		// OptionalDependencies pulls the interface component whenever connected
		// loads, with or without an `interface` stanza, and orders interface
		// before connected so the address monitor and replay handler are active
		// before connected requests the initial address inventory. It is
		// optional only in that a build without the interface plugin still runs
		// connected.
		//
		// Ordering against redistribute-orchestrator runs through the list-key
		// ConfigNeeds attached below: AddConfigNeed adds connected to
		// redistribute-orchestrator's OptionalDependencies, pulling connected on
		// `import connected` (even with no `connected { }` or top-level `bgp`
		// block), ordering connected before redistribute-orchestrator so
		// redistribute-orchestrator's startup replay reaches connected, and
		// keeping the dependency graph acyclic (./le plugin coupling check).
		OptionalDependencies: []string{"interface"},
		Sends:                connectedSends(),
		Receives:             connectedReceives(),
		Commands:             commandDecls(),
		RunEngine:            runConnectedPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: connected: registration failed: " + err.Error())
	}
	// List-key ConfigNeeds on redistribute-orchestrator so `import connected`
	// at the top level (e.g. destination ospf/isis/bgp) or inside a named
	// network instance auto-loads connected with no `connected { }` block and
	// no top-level `bgp` block (AC-44).
	const keyImport = "import"
	if err := registry.AddConfigNeed("redistribute-orchestrator", registry.ConfigNeed{
		Path:      []string{"redistribute", "destination", registry.AnyEntry, keyImport},
		Value:     pluginName,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: connected: redistribute config need failed: " + err.Error())
	}
	if err := registry.AddConfigNeed("redistribute-orchestrator", registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, "redistribute", "destination", registry.AnyEntry, keyImport},
		Value:     pluginName,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: connected: network-instance redistribute config need failed: " + err.Error())
	}
}
