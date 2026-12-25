// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPFv2 plugin registration
// Related: config.go -- typed config resolution
// Related: instance.go -- engine orchestration and packet dispatcher
package ospf

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	ospfyang "github.com/ze-software/ze/internal/plugins/ospf/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	// instanceBlock is the schema path of the `ospf` block of a network instance.
	instanceBlock = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + Namespace
	// instanceRoot is the `ospf` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRoot = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + Namespace
	// instancePlugin owns the list of network instances. It carries the need
	// that loads OSPF when only an instance has an `ospf` block.
	instancePlugin = "network-instance"
)

type routeInstallTarget struct {
	ctx    context.Context
	client *sdk.Plugin
}

var (
	loggerPtr       atomic.Pointer[slog.Logger]
	eventBusPtr     atomic.Pointer[ze.EventBus]
	metricsPtr      atomic.Pointer[metrics.Registry]
	routeInstallPtr atomic.Pointer[routeInstallTarget]
)

func init() {
	registerDoctorCodes()
	loggerPtr.Store(slogutil.DiscardLogger())
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// setMetricsRegistry records the plugin's registry for the engines, and hands it
// to the engine guard, which is one per plugin (enginePanics) rather than one
// per engine, so its shared ze_task_panics_total series is registered here and
// not with each engine's own ze_ospf_ series.
func setMetricsRegistry(reg metrics.Registry) {
	if reg != nil {
		metricsPtr.Store(&reg)
		enginePanics().guard.SetMetricsRegistry(reg)
	}
}

func getMetricsRegistry() metrics.Registry {
	p := metricsPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// setRouteInstallClient records the plugin run context and SDK handle SPF uses
// to ship computed routes to the engine when OSPF runs FORKED (locrib.Default()
// is nil in a subprocess). Set once at engine start, before the engines build
// their SPF installers. Returns a cleanup that clears this binding when the
// engine stops. In-process this stays unused and installers write the local
// Loc-RIB.
func setRouteInstallClient(ctx context.Context, p *sdk.Plugin) func() {
	if p == nil {
		routeInstallPtr.Store(nil)
		return func() {}
	}
	if ctx == nil {
		panic("BUG: ospf: route-install client registered with nil context")
	}
	target := &routeInstallTarget{ctx: ctx, client: p}
	routeInstallPtr.Store(target)
	return func() {
		routeInstallPtr.CompareAndSwap(target, nil)
	}
}

// routeInstallClient returns the forked route-install run context and SDK
// handle, or (nil, nil) when unset.
func routeInstallClient() (context.Context, *sdk.Plugin) {
	t := routeInstallPtr.Load()
	if t == nil {
		return nil, nil
	}
	return t.ctx, t.client
}

func ospfSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":" + EventNeighborUp},
		{Message: Namespace + ":" + EventNeighborDown},
		{Message: Namespace + ":" + EventInterfaceState},
		{Message: Namespace + ":" + EventDRChange},
		{Message: Namespace + ":" + EventNeighborChange},
		{Message: Namespace + ":" + EventLastKeyExpiration},
		{Message: Namespace + ":" + redistevents.EventType},
		{Message: Namespace + ":" + linkstateevents.EventType},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventEntry},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
	}
}

func registerOSPF() {
	// The types of the `show ospf*` `| limit` keys, judged by the dispatcher
	// before a command runs (limit_kinds.go).
	registerLimitKinds()
	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	policy.MustRegisterRouteAttachment(Namespace, "ospf import",
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldInterface, policy.FieldMetric, policy.FieldTag, policy.FieldRouteType},
		[]policy.Field{policy.FieldDistance, policy.FieldTag})
	// The import chain is compiled into the Loc-RIB gate by the policy plugin.
	policy.MustRegisterRIBImport(policy.RIBImport{Attachment: "ospf import", Root: Namespace, Scope: policy.RIBScopeSource, Protocol: Namespace, Floods: true})
	policy.MustRegisterRouteAttachment(Namespace, exportAttachment,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldMetric, policy.FieldTag},
		[]policy.Field{policy.FieldTag, policy.FieldMetric, policy.FieldMetricType})
	// `ospf filter export filters` and `network instance * ospf filter export
	// filters` declare ze:reference "policy-filter"; this tells that source the
	// chain compiles at "ospf export".
	policy.MustRegisterRouteChainPath(policy.ExportChainPath(Namespace), exportAttachment)
	policy.MustRegisterRouteChainPath(
		[]string{ni.ConfigRoot, ni.InstanceListKey, "*", Namespace, "filter", "export", "filters"},
		exportAttachment,
	)

	statestore.RegisterPluginKeys(Namespace, zefs.KeyOSPFAuthBootCount, zefs.KeyOSPFGRFact)
	_ = events.RegisterNamespace(Namespace, EventNeighborUp, EventNeighborDown, EventSPFRun, EventLSDBChange, EventInterfaceState, EventDRChange, EventNeighborChange)

	// Register the single "ospf" redistribution source at init (not OnStarted) so
	// `ze config validate` and editor completion of `import ospf` see it without the
	// engine running. The redistevents PRODUCER is registered transitively by the
	// ospfredistribute package import (its events sub-package init).
	ospfredistribute.RegisterOSPFSources()

	// Declare the "ospf" redistribution destination and the root it needs at
	// init, for the same reason: the consumer registers only in OnStarted, so
	// `ze config validate`, a commit and the boot load could not otherwise tell
	// that `destination ospf` with no ospf block moves nothing. They refuse it
	// (config.RefuseRedistributeRules).
	if err := configredist.RegisterDestination(configredist.Destination{
		Name:       ospfredistribute.ConsumerName,
		ConfigRoot: Namespace,
	}); err != nil {
		panic("BUG: OSPF redistribute destination registration failed: " + err.Error())
	}

	registerOSPFDiagnosticCodes()
	registerOSPFDoctor()
	registerOSPFIPsecDoctor()
	registerOSPFGracefulRestartDoctor()
	registerOSPFSegmentRoutingDoctor()
	registerOSPFDebugDoctor()
	// spec-ospf-ext-14: register the OSPFv3 base + extended LSA detail decoders (the codec's
	// own decoders) so `show ospf ipv6 database <type> detail` renders named bodies.
	registerV3BaseDecoders()

	configyang.RegisterCompleteFn("ospf-router-id", routerIDCompletions)
	configyang.RegisterCompleteFn("ospf-area-id", areaIDCompletions)

	// OSPF answers `show rib ospf` (show rib | limit protocol ospf) as the
	// ospf protocol provider of show rib, through its hidden command
	// (show_rib_provider.go).
	command.RegisterProtocolProvider(ribProvider())

	reg := registry.Registration{
		Name:        Namespace,
		Description: "Open Shortest Path First v2 (RFC 2328): native link-state IPv4 IGP",
		Features:    "yang",
		YANG:        ospfyang.ZeOSPFConf,
		// The second root is the block of each network instance. A path through a
		// list loads nothing, so the need added below loads OSPF for it.
		ConfigRoots: []string{Namespace, instanceRoot},
		// An interface's `bfd { enabled true }` opts into BFD, so commit hands
		// OSPF the candidate bfd section to refuse the opt-in while BFD is
		// absent or disabled (checkBFDOptIns). A read never auto-loads OSPF.
		// The interface section is read so commit refuses OSPF on an unnumbered
		// unit that is not point-to-point (checkUnnumberedNetworkTypes).
		// The export chain names filter instances under the policy root.
		ConfigReads: []string{bfdapi.ConfigRoot, ifcomp.ConfigRoot, policy.RootName},
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies: []string{"interface", "sysctl", policy.PluginName},
		// OSPF's routes reach forwarding only through the writer of the data
		// plane `interface { backend }` selects (fib-kernel on kernel, fib-vpp
		// on VPP), so the engine resolves and loads that writer. Naming
		// fib-kernel here would load the kernel writer on a VPP deployment.
		NeedsDataPlane:          true,
		RoutingDistance:         registry.RoutingDistanceDecl{Key: Namespace},
		RFCs:                    []string{"2328", "5709", "7474", "9129"},
		Sends:                   ospfSends(),
		RunEngine:               runOSPFEngine,
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		InProcessConfigVerifier: verifyOSPFConfigSections,
		// The component and both transports (OSPFv2 and OSPFv3) share one
		// logger. Each transport's own default discards, so a transport left
		// out loses every warning it logs, a receive path that ended among
		// them. One slogutil.Logger call, not one per package: each call
		// registers a new level for the subsystem, and `request log level
		// ospf` would then reach only the logger made last.
		ConfigureEngineLogger: func(loggerName string) {
			l := slogutil.Logger(loggerName)
			setLogger(l)
			transport.SetLogger(l)
			ospfv3transport.SetLogger(l)
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			setMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			l := slogutil.PluginLogger(reg.Name, level)
			setLogger(l)
			transport.SetLogger(l)
			ospfv3transport.SetLogger(l)
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ospf: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, Namespace},
		Value:     registry.AnyValue,
		Providers: []string{Namespace},
	}); err != nil {
		panic("BUG: ospf: config need of the network instances: " + err.Error())
	}
}

func init() { registerOSPF() }

// ospfDiagnosticCodes is the explanation metadata for the two OSPF config-sanity codes
// this component OWNS (spec-ospf-13). Deliberately NOT in the central
// diagnostic.builtinCodes slice -- owning them here removes them with the component
// (ai/rules/plugins.md). The doctor-ospf-raw-socket code is owned by
// ospf-3 and registered there.
var ospfDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeOSPFInterfaceAddressesUnavailable,
		Title:       "OSPF interface IPv4 addresses unavailable",
		Description: "A running OSPF interface's address inventory could not be read. OSPF preserves the area's existing self-LSAs until a complete read succeeds. Inspect the interface with ze show interface | limit name <name> | extensive and resolve the address-read error it reports.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-interface-addresses-unavailable"},
	},
	{
		Code:        codeOSPFRouterIDMissing,
		Title:       "OSPF router-id missing",
		Description: "OSPF is configured but no router-id is set and none can be derived: no interface of the default network instance has a usable IPv4 address, or Ze could not list the interfaces, and then a log line gives the cause. The engine cannot originate LSAs or form adjacencies without a router-id; set `ospf { router-id <dotted-quad> }`.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-router-id-missing"},
	},
	{
		Code:        codeOSPFInterfaceAreaUnbound,
		Title:       "OSPF interface bound to undeclared area",
		Description: "An OSPF interface references an area that is not declared under `areas`. The interface forms no adjacency; declare the area or correct the interface `area` binding.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-interface-area-unbound"},
	},
	{
		Code:        codeOSPFBFDPluginAbsent,
		Title:       "OSPF BFD enabled but BFD plugin not loaded",
		Description: "BFD (RFC 5880 / RFC 5881) is enabled on an OSPF interface but the BFD plugin is not loaded in this process. OSPF still forms adjacencies and detects loss on the Hello/Dead timers; sub-second BFD failure detection is unavailable until the `bfd` plugin runs.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-bfd-plugin-absent"},
	},
	{
		Code:        codeOSPFUnnumberedDonorAbsent,
		Title:       "OSPF unnumbered interface borrows from an interface outside OSPF",
		Description: "An OSPFv2 interface on an `ipv4 unnumbered` unit borrows the address of a donor interface that OSPF does not run on. The unnumbered link advertises no route to the borrowed address, so no other router can reach this router at that address. Add the donor to OSPF, usually as a passive interface: `set ospf interfaces interface <donor> area <area>` and `set ospf interfaces interface <donor> passive true`.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-unnumbered-donor-absent"},
	},
	{
		Code:  codeOSPFAuthNoUsableKey,
		Title: "OSPF interface has authentication configured and no key to use",
		Description: "The configuration asks for authentication on an OSPFv2 interface, and no key can provide it. The " +
			"key chain does not exist or has no key, it holds a key that Ze cannot use, the interface names a chain in a " +
			"mode that does not read it (inherit or none), its mode asks for a digest and a simple password of the chain " +
			"can sign, or its mode asks for authentication and no chain is named. The interface would otherwise run without " +
			"the authentication that you configured, so Ze refuses the configuration. A commit, a reload, a start and " +
			"`ze config validate` all refuse it. The finding names the interface, the cause and the command that corrects it.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-auth-no-usable-key"},
	},
	{
		Code:  codeOSPFAuthKeyNotStarted,
		Title: "OSPF interface waits for the send lifetime of its key to start",
		Description: "No key in the key chain of an OSPFv2 interface may sign yet, because the next send-lifetime starts " +
			"later. OSPF does not run on the interface and no adjacency comes up there. OSPF starts on the interface by " +
			"itself at that time. The finding names the interface and the time. If the time is wrong, correct the clock " +
			"of the router. A router that starts with a wrong clock and learns the time through OSPF can wait for ever. " +
			"To prevent that, keep one key without a `send-lifetime start`, or give the router an NTP server that it " +
			"reaches without OSPF. The command in the finding removes the start from the key that is next.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-auth-key-not-started"},
	},
	{
		Code:  codeOSPFAuthPasswordAccepted,
		Title: "OSPF still accepts a simple password beside a digest key",
		Description: "The key chain of an OSPFv2 interface signs with a digest, and a simple password in it has an " +
			"accept-lifetime that is still open. Every packet that carried the password carried it in clear. Until the " +
			"accept-lifetime ends, a person who captured it can send OSPF packets that Ze accepts, form an adjacency and " +
			"inject routes. The finding names the time at which that ends. When every neighbor signs with the digest, " +
			"delete the password with the command in the finding.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-auth-password-accepted"},
	},
	{
		Code:  codeOSPFAuthKeyChain,
		Title: "OSPF key chain does not work as it is written",
		Description: "An OSPFv2 key chain holds something that Ze does not use as the operator wrote it, and OSPF runs. " +
			"A chain has a key that Ze cannot use or a time at which no key signs, an md5 secret is longer than the 16 " +
			"octets that Ze uses, or an interface in mode inherit names a key chain of its own and signs with the chain " +
			"of its area. Ze refuses some of these faults in a chain that an interface uses, at a commit and at a start. " +
			"The finding names the chain and the command that corrects it.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-auth-key-chain"},
	},
	{
		Code:  codeOSPFv3IPsecEntryLeft,
		Title: "OSPFv3 IPsec left an entry it installed in the IPsec dataplane",
		Description: "OSPFv3 IPsec (RFC 4552) could not delete a security association or a security policy it " +
			"installed for an interface or a neighbor. Ze no longer tracks the entry, so it stays in the IPsec " +
			"dataplane until it is deleted by hand, and a policy left behind still requires IPsec on that " +
			"interface's OSPF packets. The event's fix is the ip xfrm command that deletes the entry from the " +
			"kernel's XFRM backend; with another IPsec backend, ze show vpn ipsec dataplane sa and ze show vpn " +
			"ipsec dataplane policy list what that backend holds.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospfv3-ipsec-entry-left"},
	},
	{
		Code:  codeOSPFv3IPsecInterfaceDown,
		Title: "OSPFv3 stays down on an interface because its IPsec could not be set up",
		Description: "The interface has an ipsec block (RFC 4552), and Ze could not install a part of it: the requirement " +
			"on the OSPF socket, a security association or a security policy. OSPFv3 does not run there, because it would " +
			"accept packets that no neighbor protected (RFC 4552 Section 3). Other interfaces run. The warning names the " +
			"interface, the address family and the cause. On an XFRM interface the cause is the interface itself: the " +
			"kernel does not apply the IPsec of OSPFv3 there, so remove the ipsec block, and the tunnel's own IPsec " +
			"protects what goes through it. `operation not permitted` means Ze lacks CAP_NET_ADMIN, or runs OSPF as a separate process while `vpn ipsec application-override deny` lets only " +
			"the Ze daemon set an IPsec policy on a socket. Ze tries again every 30 seconds, and the warning goes away " +
			"when the interface opens or its ipsec block is removed. Run `ze doctor` to find a kernel or capability problem.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospfv3-ipsec-interface-down"},
	},
	{
		Code:  codeOSPFDrainGraceIncomplete,
		Title: "OSPF planned graceful restart Grace-LSA drain incomplete",
		Description: "During a restart-kind drain with the OSPF graceful-restart restarter enabled, " +
			"OSPF could not prepare the planned restart, could not queue a Grace-LSA for a Full neighbor, " +
			"lost the adjacency before the Grace-LSA was acknowledged, or reached the drain deadline with " +
			"one or more Grace-LSAs still unacknowledged (RFC 3623 Section 2.1). A neighbor that did not " +
			"acknowledge a Grace-LSA may terminate graceful restart early when this router restarts. " +
			"Inspect OSPF graceful-restart state and neighbor adjacencies with `ze show ospf graceful-restart` " +
			"and `ze show ospf neighbor`.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-drain-grace-incomplete"},
	},
	{
		Code:  codeOSPFGracefulRestartLapsed,
		Title: "OSPF graceful restart prepared, and no restart took place",
		Description: "A graceful restart was prepared, and its grace period ended while this OSPF engine was " +
			"still running. OSPF canceled it: it flushed its Grace-LSAs, and its routes and labels follow the " +
			"network again, so nothing is left to repair. A daemon restart prepares a new graceful restart " +
			"itself. To prepare one for OSPFv2 by hand, run `ze request ospf graceful-restart` right before " +
			"the restart.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-graceful-restart-lapsed"},
	},
	{
		Code:  codeOSPFBootCountPending,
		Title: "OSPF waits for its boot count before it sends authenticated packets",
		Description: "An OSPFv2 interface with a cryptographic key chain signs every packet, and the number a " +
			"packet carries must stay above every number this router used before its last restart (RFC 7474 " +
			"Section 2). OSPF therefore saves a new boot count in ze's runtime state before it signs. The disk " +
			"is slow to save it, or ze could not save it, so OSPF sends nothing on the interfaces the warning " +
			"names and no adjacency comes up there. The other interfaces and every other protocol run, with one " +
			"exception: with support for unplanned graceful restarts, the other interfaces of that OSPF instance " +
			"wait too, until the count is saved or the grace period ends. OSPF tries again by itself, and the " +
			"warning goes away when the count is saved, or when a reload leaves no interface that waits for it. " +
			"Run `ze doctor` to find the store or disk problem.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-ospf-boot-count-pending"},
	},
}

func registerOSPFDiagnosticCodes() {
	for _, m := range ospfDiagnosticCodes {
		_ = diagnostic.Register(m)
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFInterfaceAddressesUnavailable}); err != nil {
		panic("BUG: register OSPF interface address event: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFv3IPsecEntryLeft}); err != nil {
		panic("BUG: register OSPFv3 IPsec entry event: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFv3IPsecInterfaceDown}); err != nil {
		panic("BUG: register OSPFv3 IPsec interface event: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFDrainGraceIncomplete}); err != nil {
		panic("BUG: register OSPF drain grace event: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFGracefulRestartLapsed}); err != nil {
		panic("BUG: register OSPF lapsed graceful restart event: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFBootCountPending}); err != nil {
		panic("BUG: register OSPF pending boot count event: " + err.Error())
	}
}

// registerOSPFDoctor registers the OSPF config-sanity doctor check (checkOSPFConfigSanity
// in doctor.go). Registration lives in this registration file
// (ai/patterns/registration.md).
func registerOSPFDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "ospf-config-sanity",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        736, // just after the ospf-3 raw-socket check (735)
		Component:    Namespace,
		Dependencies: []string{dependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeOSPFRouterIDMissing, codeOSPFInterfaceAreaUnbound, codeOSPFBFDPluginAbsent, codeOSPFUnnumberedDonorAbsent, codeOSPFAuthNoUsableKey, codeOSPFAuthKeyNotStarted, codeOSPFAuthPasswordAccepted, codeOSPFAuthKeyChain},
		Check:        checkOSPFConfigSanity,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: ospf: doctor config-sanity registration: " + err.Error())
	}
}

// registerOSPFGracefulRestartDoctor registers the RFC 3623 / RFC 5187 Graceful Restart NVS
// readiness check (doctor.go). It is a no-op unless the restarter is enabled and warns when
// the non-volatile restart-fact store is unwritable (spec-ospf-ext-9).
func registerOSPFGracefulRestartDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "ospf-graceful-restart-nvs",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        740, // just after the ospfv3 ipsec check (738)
		Component:    Namespace,
		Dependencies: []string{dependencyConfigTree, "blob-store"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeOSPFGracefulRestartNVS},
		Check:        checkOSPFGracefulRestartNVS,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: ospf: doctor graceful-restart registration: " + err.Error())
	}
}

// registerOSPFSegmentRoutingDoctor registers the RFC 8665 / RFC 8666 Segment Routing
// readiness check (sr_doctor.go). It is a no-op unless SR is enabled and warns when the
// SRGB/SRLB label ranges are unsound (spec-ospf-ext-5 AC-21).
func registerOSPFSegmentRoutingDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "ospf-segment-routing",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        742, // just after the graceful-restart NVS check (740)
		Component:    Namespace,
		Dependencies: []string{dependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeOSPFSegmentRoutingOverlap},
		Check:        checkOSPFSegmentRouting,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: ospf: doctor segment-routing registration: " + err.Error())
	}
}

// registerOSPFDebugDoctor registers the ext-14 debug-enabled sanity check (a Warning when
// debug LSA injection is left on, AC-25). It adds no new runtime dependency.
func registerOSPFDebugDoctor() {
	_ = diagnostic.Register(ospfDebugDoctorCode)
	check := diagnostic.DoctorCheck{
		Name:         "ospf-debug-enabled",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        744, // just after the segment-routing check (742)
		Component:    Namespace,
		Dependencies: []string{dependencyConfigTree},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeOSPFDebugEnabled},
		Check:        checkOSPFDebugEnabled,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: ospf: doctor debug-enabled registration: " + err.Error())
	}
}

// registerOSPFIPsecDoctor registers the RFC 4552 IPsec readiness check (doctor_ipsec.go).
// It is a no-op unless an IPv6-family interface configures IPsec and warns when the kernel
// XFRM dataplane is unavailable (spec-ospf-ext-16 AC-12).
func registerOSPFIPsecDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "ospfv3-ipsec",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        738, // just after the ospfv3 raw-socket check (737)
		Component:    Namespace,
		Dependencies: []string{dependencyConfigTree, "netlink"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeOSPFv3IPsec},
		Check:        checkOSPFv3IPsec,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: ospf: doctor ipsec registration: " + err.Error())
	}
}

func routerIDCompletions() []string { return []string{"192.0.2.1"} }

func areaIDCompletions() []string { return []string{"0.0.0.0", "0"} }

func sdkConfigSections(sections []sdk.ConfigSection) []configSection {
	out := make([]configSection, len(sections))
	for i, s := range sections {
		out[i] = configSection{Root: s.Root, Data: s.Data}
	}
	return out
}

func verifyOSPFConfigSections(sections []rpc.ConfigSection) error {
	_, _, err := parseOSPFTransactionSections(sections)
	return err
}

func runOSPFEngine(conn net.Conn) int {
	log := logger()
	log.Debug("ospf engine starting")

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p := sdk.NewWithConn(Namespace, conn)
	defer func() { _ = p.Close() }()

	// wireV4Engine builds a fresh OSPFv2 engine over its own raw transport and applies the
	// shared metrics/event-bus and opaque-consumer wiring. RFC 6549 multi-instance stands up
	// one such engine per configured Instance ID; each demuxes its own Instance ID on its own
	// socket, so a multicast datagram reaches every instance and only the matching one
	// processes it.
	wireV4Engine := func() *engine {
		e := newEngine(transport.New(transport.NewBackend()))
		e.state = p
		// Register the RFC 3630 / RFC 5392 TE opaque consumers (Opaque type 1 + 6) for the IPv4
		// engine (spec-ospf-ext-2). OSPFv3 TE is out of scope, so only the v4 engine registers.
		if err := registerTEConsumer(e); err != nil {
			log.Warn("ospf: TE opaque consumer registration", "error", err)
		}
		// Register the RFC 7770 Router Information opaque consumer (Opaque type 4) for the IPv4
		// engine (spec-ospf-ext-3). The OSPFv3 RI LSA is native (function code 12) and originated
		// by the v6 engine's self-LSA pass, so only the v4 engine registers the opaque consumer.
		if err := registerRIConsumer(e); err != nil {
			log.Warn("ospf: Router Information opaque consumer registration", "error", err)
		}
		// Register the RFC 7684 Extended Prefix (Opaque type 7) and Extended Link (Opaque type
		// 8) opaque consumers for the IPv4 engine (spec-ospf-ext-4). OSPFv3 uses RFC 8362
		// TLV-based LSAs, not opaque LSAs, so only the v4 engine registers.
		if err := registerExtConsumers(e); err != nil {
			log.Warn("ospf: Extended Prefix/Link opaque consumer registration", "error", err)
		}
		// Register the RFC 3623 Grace-LSA opaque consumer (Opaque type 3, link scope) for the
		// IPv4 engine (spec-ospf-ext-9). The OSPFv3 Grace-LSA is a native link-scope LSA (LS
		// Type 0x000B) delivered via the v6 LSUpdate scan, so only the v4 engine registers the
		// opaque consumer; the shared helper reacts in graceOnReceive.
		if err := registerGraceConsumer(e); err != nil {
			log.Warn("ospf: Graceful Restart opaque consumer registration", "error", err)
		}
		// Register the RFC 8665 Segment Routing TLV builders into the RI (Opaque type
		// 4) and Extended Prefix/Link (Opaque types 7/8) carriers (spec-ospf-ext-5).
		// The builders are process-global and shared with the OSPFv3 RI LSA, so
		// registration is idempotent-tolerant across the per-instance engine factory.
		if err := registerSRConsumer(e); err != nil {
			log.Warn("ospf: Segment Routing TLV registration", "error", err)
		}
		if reg := getMetricsRegistry(); reg != nil {
			e.transport.SetMetrics(reg)
			e.setMetrics(reg)
			e.setBFDMetrics(reg)
			// spec-ospf-ext-5: the ze_ospf_sr_* series are process-global (af-labeled),
			// registered once across all engine instances.
			setSRMetrics(reg)
			// spec-ospf-ext-14: the six ze_ospf_debug_* / ze_ospfv3_debug_* series are
			// process-global, registered once (NOT via setMetrics: the v6 series would trip
			// the ze_ospf_-only naming guard on setMetrics/setBFDMetrics).
			setDebugMetrics(reg)
		}
		if eb := getEventBus(); eb != nil {
			e.setEventSink(newEventSink(eb))
		}
		return e
	}

	var (
		initMu            sync.Mutex
		initialized       bool
		issues            *issuequeue.Queue
		clearRouteInstall func()
		eng               *engine
		instances         *instanceManager
		v6set             *v6EngineSet

		cfgMu  sync.Mutex
		active ospfTransactionConfig
		// redistConsumer is the redistribution consumer OnStarted registered,
		// nil before it. A config apply that installs a new export chain
		// re-judges the routes it already holds.
		redistConsumer *ospfredistribute.Consumer
		// redistReplayUnsub drops the replay subscription of the producer
		// Source OnStarted wired last, nil before it. OnStarted re-fires on an
		// SDK reconnect with a fresh Source, which replaces the old one.
		redistReplayUnsub func()
	)

	// ensureInitialized performs one-time runtime setup after Stage 1 succeeds
	// (guarded against Stage 2 configure redelivery). Preserves relative order:
	// issuequeue.Start and setRouteInstallClient run before wireV4Engine().
	ensureInitialized := func() (*engine, *instanceManager, *v6EngineSet) {
		initMu.Lock()
		defer initMu.Unlock()
		if initialized {
			return eng, instances, v6set
		}
		initialized = true

		// OSPF's problems reach the daemon's report bus through p behind the
		// plugin report queue (issues.go). Started before any engine, so the
		// first problem already reaches the daemon.
		issues = issuequeue.Start(p)
		issueQueue.Store(issues)

		// Ship SPF routes to the engine over RPC when OSPF runs FORKED
		// (locrib.Default() is nil in a subprocess). No-op in-process, where
		// the installer writes the local Loc-RIB directly. Set before
		// wireV4Engine builds the SPF installer. (spec-forked-route-install)
		clearRouteInstall = setRouteInstallClient(ctx, p)

		eng = wireV4Engine()
		var mInstances metrics.Gauge
		if reg := getMetricsRegistry(); reg != nil {
			mInstances = reg.Gauge("ze_ospf_instances", "Number of configured OSPFv2 instances (RFC 6549), one full engine each.")
		}
		// The base (Instance 0) engine additionally owns redistribution,
		// default-origination, and the show/clear surface; the manager stands up
		// one more engine per non-zero Instance ID configured on an interface
		// (RFC 6549). newEngine ignores the Instance ID argument -- setConfig
		// adopts it -- so the builder just constructs a standard engine.
		instances = newInstanceManager(eng, func(uint8) *engine { return wireV4Engine() }, mInstances)

		// The OSPFv3 (IPv6-transport) address families run as additional engine
		// instances over the v6 codec and the ospfv3 transport (RFC 5340/5838).
		// Each configured `ospf { address-family { <af> { ... } } }` maps to
		// one v6 engine keyed by its Instance-ID range; v6set spawns,
		// reconciles, and stops them per config. Engines stay idle (no sockets,
		// no goroutines) until openInterfaces, so an unconfigured AF costs
		// nothing. Each spawned engine wires the shared metric registry
		// (setMetrics), so its RFC 7770 ze_ospf_ri_* series publish under the
		// af=v3 label (spec-ospf-ext-3), deduped by name.
		v6set = newV6EngineSet()
		v6set.state = p
		return eng, instances, v6set
	}

	currentRuntime := func() (*engine, *instanceManager, *v6EngineSet) {
		initMu.Lock()
		e, inst, v6 := eng, instances, v6set
		initMu.Unlock()
		return e, inst, v6
	}

	// Deferred after p.Close so engines shut down and issues drains before p
	// closes: reports the engines' teardown queued are still sent.
	defer func() {
		cfgMu.Lock()
		unsub := redistReplayUnsub
		redistReplayUnsub = nil
		cfgMu.Unlock()
		if unsub != nil {
			unsub()
		}
		initMu.Lock()
		if !initialized {
			initMu.Unlock()
			return
		}
		inst := instances
		v6 := v6set
		q := issues
		clearRoute := clearRouteInstall
		initMu.Unlock()

		if inst != nil {
			inst.shutdownAll()
		}
		if v6 != nil {
			v6.shutdownAll()
		}
		if clearRoute != nil {
			clearRoute()
		}
		if q != nil {
			issueQueue.CompareAndSwap(q, nil)
			q.Stop()
		}
	}()

	// applyEngines reconciles the OSPFv2 instances and the OSPFv3 address
	// families to cfg live.
	applyEngines := func(inst *instanceManager, v6 *v6EngineSet, cfg ospfConfig) error {
		if err := inst.reconcile(cfg); err != nil {
			return err
		}
		return v6.apply(cfg.v6Families(), cfg.multiAF())
	}

	// ConfigTx retains one complete prior value for an accepted apply. The
	// installer MUST undo its own partial failure before returning; ConfigTx's
	// rollback installs the retained value after another participant fails.
	tx := sdk.NewConfigTx(ospfTransactionConfig{}, parseOSPFTransactionSections, func(next ospfTransactionConfig) error {
		_, inst, v6 := ensureInitialized()
		cfgMu.Lock()
		previous := active
		active = next
		consumer := redistConsumer
		cfgMu.Unlock()
		next.export.install()
		installSegmentRouting(&previous, &next)
		inst.mu.Lock()
		started := inst.started
		inst.mu.Unlock()
		if !started {
			inst.setConfig(next.cfg)
			v6.configure(next.cfg.v6Families(), next.cfg.multiAF())
			return nil
		}
		// Offered routes must be judged under the same config as the engines,
		// including both a rollback and the self-undo of a failed install.
		if consumer != nil {
			consumer.Rejudge(context.Background())
		}
		applyErr := applyEngines(inst, v6, next.cfg)
		if applyErr == nil {
			return nil
		}
		// A failing apply MUST undo its own partial work before it answers:
		// the transaction's rollback does not reach a plugin whose own apply
		// failed (pkg/plugin/sdk/config_tx_gate.go). Put the running config,
		// its export chain and the engines back.
		cfgMu.Lock()
		active = previous
		consumer = redistConsumer
		cfgMu.Unlock()
		previous.export.install()
		installSegmentRouting(&next, &previous)
		if consumer != nil {
			consumer.Rejudge(context.Background())
		}
		if undoErr := applyEngines(inst, v6, previous.cfg); undoErr != nil {
			// The engines could not be put back either: say so, which opens
			// the rollback gate so OnConfigRollback tries again, and answers
			// the error that restarts the plugin when that fails too.
			return runningEnginesLost(applyErr, undoErr)
		}
		return applyErr
	})
	tx.Register(p)
	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		return verifyOSPFWithContext(tx, &cfgMu, &active, sections, origin)
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if err := tx.Configure(sections); err != nil {
			return err
		}
		ensureInitialized()
		return nil
	})
	// A failed rollback answers an error, so the daemon can restart the plugin
	// rather than reporting a running config that its engines did not restore.
	p.OnConfigRollback(func(_ string) error {
		if err := tx.Rollback(); err != nil {
			return fmt.Errorf("ospf: rollback could not put the running config back: %w", err)
		}
		return nil
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		e, inst, _ := currentRuntime()
		if name == interfaceAddressCheckName {
			if inst == nil {
				return nil, nil
			}
			return inst.interfaceAddressDoctorFindings(), nil
		}
		// The SR label record lives in this process, internal and forked
		// alike; before any engine wired SR it holds nothing to report.
		if name == srLabelEntriesCheckName {
			return srLabelDoctorFindings(), nil
		}
		if name != "ospf-state" {
			return nil, fmt.Errorf("unknown ospf doctor check %s", name)
		}
		if e == nil {
			return nil, nil
		}
		cfgMu.Lock()
		cfg := active.cfg
		cfgMu.Unlock()
		if !grRestarterConfigured(&cfg) {
			return nil, nil
		}
		if err := checkGRState(p.StateKeys(e.ctx)); err != nil {
			return []rpc.DoctorCheckDiagnostic{{
				Code:     codeOSPFGracefulRestartNVS,
				Severity: "warning",
				Message:  fmt.Sprintf("ospf graceful-restart state unavailable: %v", err),
			}}, nil
		}
		return nil, nil
	})

	p.OnStarted(func(_ context.Context) error {
		e, _, v6 := ensureInitialized()
		cfgMu.Lock()
		cfg := active.cfg
		cfgMu.Unlock()
		if cfg.Present() {
			// The base engine runs Instance 0 only, so it asks for what those interfaces need.
			if err := e.initializeState(cfg.forInstance(0)); err != nil {
				return err
			}
		}
		// Wire redistribution before the idle check so a `redistribute { destination
		// ospf { import <source> } }` rule has a consumer even when OSPF is idle.
		// ReregisterConsumer (not RegisterConsumer) because OnStarted re-fires on SDK
		// reconnect with a fresh engine instance.
		consumer := ospfredistribute.NewConsumer(e)
		// IPv6 redistributed routes originate OSPFv3 AS-External-LSAs through the default
		// IPv6-unicast engine; IPv4 routes divert to the IPv4-over-OSPFv3 engine ONLY when
		// that AF is actually running (RFC 5838 §2.7, AC-13). The injectors resolve the live
		// engine from v6, and the IPv4-over-v3 injector reports itself inactive when its
		// AF engine is absent, so injectorFor falls back to the OSPFv2 engine and IPv4
		// redistribution still originates a Type 5 (regression guard, ext-15 review fix 1).
		consumer.SetV6Injector(v6InjectorAF{set: v6, af: afIPv6Unicast})
		consumer.SetV4OverV3Injector(v6InjectorAF{set: v6, af: afIPv4Unicast})
		if reg := getMetricsRegistry(); reg != nil {
			consumer.SetMetrics(reg)
		}
		if replaced := configredist.ReregisterConsumer(redistTable, consumer); replaced {
			log.Info("ospf: rewired redistribution consumer for new engine instance")
		}
		cfgMu.Lock()
		redistConsumer = consumer
		cfgMu.Unlock()
		source := ospfredistribute.NewSource(getEventBus())
		e.wireRedistProducer(source)
		// The Source answers the orchestrator's ReplayRequest with its current
		// route set, so a reload, a rollback or a late-joining peer gets the
		// SPF routes without waiting for the next SPF delta.
		cfgMu.Lock()
		if redistReplayUnsub != nil {
			redistReplayUnsub()
		}
		redistReplayUnsub = source.SubscribeReplay()
		cfgMu.Unlock()

		// Watch the Loc-RIB default route so a conditional `default-information
		// originate` reacts live when a non-OSPF default appears or disappears, even
		// while OSPF is otherwise idle. Started before the idle check; the worker stops
		// on engine shutdown.
		e.watchDefaultRoute()
		return nil
	})

	// OnRoutingActivate starts the OSPFv2 instance engines and OSPFv3 address
	// family engines (opening raw sockets and neighbor state machines) in
	// ascending configured rib/distance order.
	p.OnRoutingActivate(func(_ context.Context) error {
		e, inst, v6 := ensureInitialized()
		cfgMu.Lock()
		cfg := active.cfg
		cfgMu.Unlock()

		if !cfg.Present() {
			// Config-apply remains a live startup path even when this handshake
			// had no OSPF configuration. The base subscription sees no enrolled
			// interfaces until reconcile has initialized its durable state.
			inst.mu.Lock()
			inst.started = true
			inst.mu.Unlock()
			v6.mu.Lock()
			v6.started = true
			v6.mu.Unlock()
			e.subscribeIfaceEvents(getEventBus())
			log.Warn("ospf: no config present, engine idle")
			return nil
		}
		// Stand up the base (Instance 0) engine and one engine per configured non-zero
		// Instance ID (RFC 6549), each subscribing to interface events and opening its own
		// transport. The base engine keeps the redistribution consumer and default-route
		// watcher wired in OnStarted.
		if err := inst.start(cfg); err != nil {
			return err
		}
		log.Info("ospf: engine started", "router-id", cfg.RouterID.String(), "interfaces", e.transport.OpenInterfaceCount())
		// Bring up every configured OSPFv3 address family (RFC 5838): one engine per AF.
		if err := v6.start(cfg.v6Families(), cfg.multiAF()); err != nil {
			return fmt.Errorf("ospf: opening ipv6 interfaces: %w", err)
		}
		return nil
	})

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, command string, cmdArgs []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		if isNamedInstance(instance) {
			return rpc.StatusError, "", opererr.New(
				"OSPF in network instance "+instance.Name+" is not yet implemented",
				"Named-instance OSPF command dispatch is wired for Phase 1 while per-instance engines are built.",
				defaultInstanceCommandFix(command),
			)
		}
		e, inst, v6 := currentRuntime()
		return executeOSPFCommand(e, inst, v6, command, cmdArgs, pipes)
	})

	p.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		_, inst, v6 := currentRuntime()
		if inst == nil {
			return nil
		}
		cfgMu.Lock()
		waitSec := active.cfg.DrainOnShutdownSec
		cfgMu.Unlock()
		return drainOSPF(drainCtx, input, collectDrainEngines(inst, v6), waitSec)
	})

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:        []string{Namespace, instanceRoot, policy.RootName},
		RoutingDistanceKey: Namespace,
		VerifyBudget:       1,
		ApplyBudget:        1,
		DrainBudget:        ospfDrainBudgetSeconds,
		Commands:           commandDecls(),
		Pipes:              pipeDecls(),
		Sends:              ospfSends(),
		DoctorChecks: []rpc.DoctorCheckDecl{{
			Name: "ospf-state", Phase: rpc.DoctorPhasePostConfig,
			Codes: []string{codeOSPFGracefulRestartNVS},
		}, srLabelEntriesCheckDecl, interfaceAddressCheckDecl},
	})
	if err != nil {
		log.Error("ospf engine failed", "error", err)
		return 1
	}
	return 0
}

// isNamedInstance reports whether instance selects a non-default network
// instance. Bare commands carry an empty Name, and explicit default-instance
// commands carry ni.DefaultName; both act on the default engine.
func isNamedInstance(instance sdk.CommandInstance) bool {
	if instance.Name == "" {
		return false
	}
	return instance.Name != ni.DefaultName
}

// defaultInstanceCommandFix answers the executable default-instance command
// line for cmd, translating the hidden RIB provider command back to the
// operator-facing `ze show rib ospf` form.
func defaultInstanceCommandFix(cmd string) string {
	if cmd == cmdShowRIBProvider {
		return "ze show rib ospf"
	}
	return "ze " + cmd
}

// Shared column-name constants used across OSPF command declarations.
const (
	colRouterID    = "router-id"
	colArea        = "area"
	colState       = "state"
	colPriority    = "priority"
	colDeadTime    = "dead-time"
	colDR          = "dr"
	colBDR         = "bdr"
	colAddress     = "address"
	colPrefix      = "prefix"
	colType        = "type"
	colMetric      = "metric"
	colOrigin      = "origin"
	colNextHop     = "next-hop"
	colNextHops    = "next-hops"
	colNodeCount   = "node-count"
	colDurationSec = "duration-seconds"
	colPending     = "pending"
	colDelayMS     = "current-delay-ms"
)

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
//
// A command whose `| limit` operation declares keys names one of them as its
// DefaultSelector, so the dispatcher takes the one word typed after it as that
// key's value (limit_kinds.go types it); neither its proxy nor the engine reads a positional word of
// such a command.
//
// Every Name is a string literal or a package constant, because `./le cli dispatch check`
// reads these literals from the source (pluginCommandDecls, internal/le/cli/dispatch) and
// refuses a name it cannot read there.
func commandDecls() []sdk.CommandDecl {
	// Both the TED and the decoded opaque LSAs carry teLinkRow.
	teLinkAddresses := []string{"local-addresses", "remote-addresses", "remote-asbr-ipv4", "remote-asbr-ipv6"}
	return []sdk.CommandDecl{
		// OSPFv2 show commands (13).
		{
			Name:     cmdShowProcess,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{"area-id", colType, "interface-count"},
		},
		{
			Name:     cmdShowInstance,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{fieldInstanceID, colRouterID, "area-count", "interface-count", "neighbor-count", "lsa-count"},
		},
		{
			Name:     cmdShowGracefulRestart,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{labelInterface, dbTypeRouter, "remaining-seconds", "was-dr"},
		},
		{
			Name:     cmdShowSegmentRouting,
			Shape:    rpc.AnswerTypeDocument,
			Instance: true,
		},
		{
			Name:            cmdShowNeighbor,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{colRouterID, labelInterface, colState, colArea, colPriority, colDeadTime, colDR, colBDR, "opaque-capable"},
			AddressFields:   []string{colAddress},
			DefaultSelector: colRouterID,
		},
		{
			Name:            cmdShowInterface,
			DefaultSelector: ospfLimitKeyName,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{"name", colArea, colState, "network-type", "cost", "neighbor-count", colDR, colBDR, colPriority, "passive", "hello-interval", "dead-interval"},
		},
		{
			Name:            cmdShowDatabase,
			Shape:           rpc.AnswerTypeDocument,
			Instance:        true,
			AddressFields:   append([]string{teKindRouterAddress, colPrefix}, teLinkAddresses...),
			DefaultSelector: ospfLimitKeyType,
		},
		{
			Name:            cmdShowDatabaseRI,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         riV2ViewColumns(),
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:          cmdShowTEDatabase,
			Shape:         rpc.AnswerTypeDocument,
			Instance:      true,
			AddressFields: append([]string{colAddress}, teLinkAddresses...),
		},
		{
			Name:          cmdShowVirtualLinks,
			Shape:         rpc.AnswerTypeTable,
			Instance:      true,
			Columns:       []string{"remote-router-id", "transit-area", colState, "cost"},
			AddressFields: []string{colNextHop, "neighbor-address"},
		},
		{
			Name:          cmdShowBorderRouters,
			Shape:         rpc.AnswerTypeTable,
			Instance:      true,
			Columns:       []string{colRouterID, labelKind, colArea, colMetric, colNextHops},
			AddressFields: []string{colNextHop},
		},
		{
			Name:     cmdShowSPF,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{colArea, colNodeCount, colDurationSec, colPending, colDelayMS},
		},
		{
			Name:     cmdShowLDPSync,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{labelInterface, colState, "effective-metric", "holddown-seconds", "remaining-holddown-seconds", "stuck"},
		},

		// OSPFv3 show commands (9).
		{
			Name:     cmdShowIPv6,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{keywordAddressFamily, fieldInstanceID, colRouterID, "interfaces", "neighbors"},
		},
		{
			Name:     cmdShowIPv6Instance,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{keywordAddressFamily, fieldInstanceID, colRouterID, "areas", "neighbors"},
		},
		{
			Name:            cmdShowIPv6Interface,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{keywordAddressFamily, fieldInstanceID, labelInterface, "ipsec", "installed"},
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:            cmdShowIPv6GracefulRestart,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{keywordAddressFamily, fieldInstanceID, "restarter-enabled", "helper-enabled", "restarting", "restart-interval", "helpers"},
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:            cmdShowIPv6SegmentRouting,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{keywordAddressFamily, fieldInstanceID, labelFamily, "enabled", "srgb", "srlb", "prefix-sids", "adj-sids"},
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:     cmdShowIPv6Database,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{keywordAddressFamily, fieldInstanceID, "lsas"},
			// One word after the command is an OSPFv3 LSA type (`| limit type`).
			DefaultSelector: ospfLimitKeyType,
		},
		{
			Name:            cmdShowIPv6DatabaseRI,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         riViewColumns(),
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:            cmdShowIPv6Neighbor,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{keywordAddressFamily, fieldInstanceID, colRouterID, labelInterface, colState, colArea, colPriority, colDeadTime, colDR, colBDR},
			AddressFields:   []string{colAddress},
			DefaultSelector: keywordAddressFamily,
		},
		{
			Name:            cmdShowIPv6SPF,
			Shape:           rpc.AnswerTypeTable,
			Instance:        true,
			Columns:         []string{keywordAddressFamily, fieldInstanceID, colArea, colNodeCount, colDurationSec, colPending, colDelayMS},
			DefaultSelector: keywordAddressFamily,
		},
		{
			// The hidden command of the ospf provider of show rib: its answer
			// is show rib's routes envelope, so it declares show rib's columns.
			Name:          cmdShowRIBProvider,
			Shape:         rpc.AnswerTypeTable,
			Instance:      true,
			Columns:       ribrows.CoreColumns(),
			AddressFields: []string{ribrows.KeyPrefix, ribrows.KeyNextHop, "backup"},
		},

		// Operational clear / request / debug commands.
		{Name: cmdClearProcess, Instance: true},
		{Name: cmdClearNeighbor, Instance: true},
		{Name: cmdClearCounters, Instance: true},
		{Name: cmdGRPrepare, Instance: true},
		{Name: cmdDebugInjectEnable, Instance: true},
		{Name: cmdDebugInjectDisable, Instance: true},
		{Name: cmdDebugInjectOpaque, Instance: true},
		{Name: cmdDebugInjectLSA, Instance: true},
	}
}

// riV2ViewColumns leads each Router Information entry on the shared OSPFv2/OSPFv3 view
// with fields guaranteed on both OSPFv2 and OSPFv3 entries.
func riV2ViewColumns() []string {
	return []string{"af", labelScope, "advertising-router", "effective-instance", fieldInformationalCapabilities}
}

// riViewColumns leads each Router Information entry on `show ospf ipv6 database
// router-information` with its OSPF version, OSPFv3 instance identity, and capability fields.
func riViewColumns() []string {
	return []string{"af", keywordAddressFamily, fieldInstanceID, labelScope, "advertising-router", "effective-instance", fieldInformationalCapabilities}
}
