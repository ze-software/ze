// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPFv2 plugin registration
// Related: config.go -- typed config resolution
// Related: instance.go -- engine orchestration and packet dispatcher
// Related: vrf_runtime.go -- multi-VRF ospfRuntime container
package ospf

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"slices"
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
		// An interface's `bfd` block opts into BFD and may name a profile under
		// the bfd root, so commit hands OSPF the candidate bfd section to refuse
		// the opt-in while BFD is absent or disabled and to check the profile
		// (checkBFDOptIns). A read never auto-loads OSPF.
		// The interface section is read so commit refuses OSPF on an unnumbered
		// unit that is not point-to-point (checkUnnumberedNetworkTypes).
		// The export chain names filter instances under the policy root.
		ConfigReads: []string{bfdapi.ConfigRoot, ifcomp.ConfigRoot, policy.RootName},
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies: []string{labelInterface, "sysctl", policy.PluginName},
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
	return runOSPFEngineWithOptions(conn, ospfRuntimeOptions{})
}

func runOSPFEngineWithOptions(conn net.Conn, opts ospfRuntimeOptions) int {
	log := logger()
	log.Debug("ospf engine starting")

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p := sdk.NewWithConn(Namespace, conn)
	defer func() { _ = p.Close() }()

	var (
		initMu            sync.Mutex
		initialized       bool
		issues            *issuequeue.Queue
		clearRouteInstall func()
		rt                *ospfRuntime

		cfgMu  sync.Mutex
		active ospfTransactionConfig
	)

	// ensureInitialized performs one-time runtime setup after Stage 1 succeeds
	// (guarded against Stage 2 configure redelivery). Preserves relative order:
	// issuequeue.Start and setRouteInstallClient run before any engine is built.
	ensureInitialized := func() *ospfRuntime {
		initMu.Lock()
		if initialized {
			got := rt
			initMu.Unlock()
			return got
		}
		initialized = true

		// OSPF's problems reach the daemon's report bus through p behind the
		// plugin report queue (issues.go). Started before any engine, so the
		// first problem already reaches the daemon.
		issues = issuequeue.Start(p)
		issueQueue.Store(issues)

		// Ship SPF routes to the engine over RPC when OSPF runs FORKED
		// (locrib.Default() is nil in a subprocess). No-op in-process, where
		// the installer writes the local Loc-RIB directly. Set before any
		// engine builds its SPF installer. (spec-forked-route-install)
		clearRouteInstall = setRouteInstallClient(ctx, p)

		rt = newOSPFRuntimeWithOptions(p, opts)
		got := rt
		initMu.Unlock()
		if opts.onRuntime != nil {
			opts.onRuntime(got)
		}
		return got
	}

	currentOSPFRuntime := func() *ospfRuntime {
		initMu.Lock()
		got := rt
		initMu.Unlock()
		return got
	}

	// Deferred after p.Close so engines shut down and issues drains before p
	// closes: reports the engines' teardown queued are still sent.
	defer func() {
		initMu.Lock()
		if !initialized {
			initMu.Unlock()
			return
		}
		got := rt
		q := issues
		clearRoute := clearRouteInstall
		initMu.Unlock()

		if got != nil {
			got.shutdownAll()
		}
		if clearRoute != nil {
			clearRoute()
		}
		if q != nil {
			issueQueue.CompareAndSwap(q, nil)
			q.Stop()
		}
	}()

	// ConfigTx retains one complete prior value for an accepted apply. The
	// installer MUST undo its own partial failure before returning; ConfigTx's
	// rollback installs the retained value after another participant fails.
	tx := sdk.NewConfigTx(ospfTransactionConfig{}, parseOSPFTransactionSections, func(next ospfTransactionConfig) error {
		runtime := ensureInitialized()
		return runtime.applyConfig(&cfgMu, &active, &next)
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
	p.OnConfigCommitted(func(txID string) error {
		if got := currentOSPFRuntime(); got != nil {
			got.clearRetired(txID)
		}
		return nil
	})
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("ospf: unexpected config operation %q", input.Operation.Type)
		}
		names, err := retiredInstanceNames(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("ospf: decode section-retire payload: %w", err)
		}
		if len(names) > 0 {
			runtime := ensureInitialized()
			runtime.retireInstancesForTx(input.TransactionID, names, &cfgMu, &active)
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})
	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		got := currentOSPFRuntime()
		if got == nil {
			return nil
		}
		return got.rollbackRetired(input.TransactionID)
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		got := currentOSPFRuntime()
		if name == interfaceAddressCheckName {
			if got == nil {
				return nil, nil
			}
			return got.interfaceAddressDoctorFindings(), nil
		}
		// The SR label record lives in this process, internal and forked
		// alike; before any engine wired SR it holds nothing to report.
		if name == srLabelEntriesCheckName {
			return srLabelDoctorFindings(), nil
		}
		if name != "ospf-state" {
			return nil, fmt.Errorf("unknown ospf doctor check %s", name)
		}
		if got == nil {
			return nil, nil
		}
		cfgMu.Lock()
		cfg := active
		cfgMu.Unlock()
		return got.grStateDoctorFindings(p, &cfg), nil
	})

	p.OnStarted(func(_ context.Context) error {
		runtime := ensureInitialized()
		cfgMu.Lock()
		cfg := active
		cfgMu.Unlock()
		return runtime.startAll(&cfg)
	})

	// OnRoutingActivate starts the OSPFv2 instance engines and OSPFv3 address
	// family engines (opening raw sockets and neighbor state machines) across
	// every configured network instance in ascending configured rib/distance order.
	p.OnRoutingActivate(func(_ context.Context) error {
		runtime := ensureInitialized()
		cfgMu.Lock()
		cfg := active
		cfgMu.Unlock()
		return runtime.activateAll(&cfg)
	})

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, command string, cmdArgs []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		got := currentOSPFRuntime()
		if got == nil {
			return rpc.StatusError, "", opererr.New("OSPF engine not started",
				"The OSPF plugin has not completed startup configuration yet.",
				"ze show status")
		}
		return got.executeCommand(instance, command, cmdArgs, pipes)
	})

	p.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		initMu.Lock()
		ready := initialized
		got := rt
		initMu.Unlock()
		if !ready {
			return nil
		}
		cfgMu.Lock()
		cfg := active
		cfgMu.Unlock()
		return drainVRFs(drainCtx, input, got.drainTargetsFor(&cfg, input.NetworkInstances))
	})

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:        []string{Namespace, instanceRoot, policy.RootName},
		RoutingDistanceKey: Namespace,
		VerifyBudget:       1,
		ApplyBudget:        1,
		DrainBudget:        ospfDrainBudgetSeconds,
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       instanceRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
		Commands: commandDecls(),
		Pipes:    pipeDecls(),
		Sends:    ospfSends(),
		DoctorChecks: []rpc.DoctorCheckDecl{{
			Name: "ospf-state", Phase: rpc.DoctorPhasePostConfig,
			Codes: []string{codeOSPFGracefulRestartNVS},
		}, srLabelEntriesCheckDecl, interfaceAddressCheckDecl},
	})
	if err != nil {
		log.Error("ospf engine failed", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		return 1
	}
	return 0
}

// isNamedInstanceName reports whether name identifies a non-default network
// instance. Empty and ni.DefaultName both refer to the default instance.
func isNamedInstanceName(name string) bool {
	if name == "" {
		return false
	}
	return name != ni.DefaultName
}

// isNamedInstance reports whether instance selects a non-default network
// instance. Bare commands carry an empty Name, and explicit default-instance
// commands carry ni.DefaultName; both act on the default engine.
func isNamedInstance(instance sdk.CommandInstance) bool {
	return isNamedInstanceName(instance.Name)
}

func retiredInstanceNames(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var sections []rpc.ConfigDiffSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(sections))
	names := make([]string, 0, len(sections))
	for _, s := range sections {
		if !isNamedInstanceName(s.NetworkInstance) {
			continue
		}
		if _, dup := seen[s.NetworkInstance]; dup {
			continue
		}
		seen[s.NetworkInstance] = struct{}{}
		names = append(names, s.NetworkInstance)
	}
	return names, nil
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
			Columns:  []string{ospfKeyAreaID, colType, "interface-count"},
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
			Columns:         []string{"name", colArea, colState, "network-type", ospfKeyCost, "neighbor-count", colDR, colBDR, colPriority, ospfKeyPassive, "hello-interval", "dead-interval"},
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
			Columns:       []string{"remote-router-id", "transit-area", colState, ospfKeyCost},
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
			Columns:  []string{keywordAddressFamily, fieldInstanceID, colRouterID, keyInterfaces, "neighbors"},
		},
		{
			Name:     cmdShowIPv6Instance,
			Shape:    rpc.AnswerTypeTable,
			Instance: true,
			Columns:  []string{keywordAddressFamily, fieldInstanceID, colRouterID, ospfKeyAreas, "neighbors"},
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
