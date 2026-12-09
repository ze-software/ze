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
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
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
	// `ospf filter export filters` declares ze:reference "policy-filter"; this
	// tells that source the chain compiles at "ospf export".
	policy.MustRegisterRouteChainPath(policy.ExportChainPath(Namespace), exportAttachment)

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

	reg := registry.Registration{
		Name:        Namespace,
		Description: "Open Shortest Path First v2 (RFC 2328): native link-state IPv4 IGP",
		Features:    "yang",
		YANG:        ospfyang.ZeOSPFConf,
		ConfigRoots: []string{Namespace},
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
		RFCs:                    []string{"2328", "5709", "7474", "9129"},
		Sends:                   ospfSends(),
		RunEngine:               runOSPFEngine,
		Commands:                commandDecls(),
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
		Description: "OSPF is configured but no router-id is set and none can be derived from an interface IPv4 address. The engine cannot originate LSAs or form adjacencies without a router-id; set `ospf { router-id <dotted-quad> }`.",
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
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeOSPFDrainGraceIncomplete}); err != nil {
		panic("BUG: register OSPF drain grace event: " + err.Error())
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
		Codes:        []string{codeOSPFRouterIDMissing, codeOSPFInterfaceAreaUnbound, codeOSPFBFDPluginAbsent, codeOSPFUnnumberedDonorAbsent},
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

func rpcConfigSections(sections []rpc.ConfigSection) []configSection {
	out := make([]configSection, len(sections))
	for i, s := range sections {
		out[i] = configSection{Root: s.Root, Data: s.Data}
	}
	return out
}

func verifyOSPFConfigSections(sections []rpc.ConfigSection) error {
	ospfSections := rpcConfigSections(sections)
	cfg, err := parseOSPFConfig(ospfSections, systemRouterIDSource{})
	if err != nil {
		return err
	}
	if err := checkBFDOptIns(cfg, ospfSections); err != nil {
		return err
	}
	if err := checkUnnumberedNetworkTypes(cfg, ospfSections); err != nil {
		return err
	}
	return validateConfig(cfg)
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
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if err := tx.Configure(sections); err != nil {
			return err
		}
		ensureInitialized()
		cfgMu.Lock()
		cfg := active.cfg
		cfgMu.Unlock()
		// Resolve the startup SR config for both address families before their
		// engines start, retaining the existing SR configuration owner.
		applySRConfig(sdkConfigSections(sections), cfg)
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
		e, inst, v6 := ensureInitialized()
		cfgMu.Lock()
		cfg := active.cfg
		cfgMu.Unlock()
		if cfg.Present() {
			if err := e.initializeState(); err != nil {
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
		if replaced := configredist.ReregisterConsumer(consumer); replaced {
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
		// watcher wired above.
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

	p.OnExecuteCommand(func(_, command string, cmdArgs []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		const statusDone = "done"
		const statusError = "error"
		e, inst, v6 := currentRuntime()
		if e == nil {
			return statusError, "", opererr.New("OSPF engine not started",
				"The OSPF plugin has not completed startup configuration yet.",
				"ze show status")
		}
		switch command {
		case "show ospf":
			return statusDone, e.processSummary(), nil
		case "show ospf ipv6":
			// RFC 5838 §2: identify each OSPFv3 address-family instance (AF + Instance ID).
			return statusDone, v6.afSummary(), nil
		case "show ospf instance":
			return statusDone, inst.instanceSnapshot(), nil
		case "show ospf neighbor":
			return statusDone, e.neighborSnapshot(), nil
		case "show ospf interface":
			return statusDone, e.interfaceSnapshot(), nil
		case "show ospf database":
			return statusDone, e.databaseSnapshot(), nil
		case cmdShowDatabaseRouter, cmdShowDatabaseNetwork, cmdShowDatabaseSummary,
			cmdShowDatabaseASBRSummary, cmdShowDatabaseExternal, cmdShowDatabaseNSSAExternal,
			cmdShowDatabaseOpaqueLink:
			return statusDone, e.databaseSnapshotByType(dbSubviewType[command]), nil
		case cmdShowDatabaseOpaqueArea:
			// RFC 3630 / RFC 5392: decode any TE LSA body inline (AC-16), not as raw hex.
			// RFC 7684 (spec-ospf-ext-4): also decode Extended Prefix/Link (Opaque Type 7/8).
			out := e.databaseOpaqueWithTEDecode(dbSubviewType[command], OpaqueScopeArea)
			return statusDone, e.appendExtOpaqueDecode(out, OpaqueScopeArea), nil
		case cmdShowDatabaseOpaqueAS:
			out := e.databaseOpaqueWithTEDecode(dbSubviewType[command], OpaqueScopeAS)
			return statusDone, e.appendExtOpaqueDecode(out, OpaqueScopeAS), nil
		case cmdShowDatabaseRI:
			// RFC 7770: the RI LSAs of e (OSPFv2 opaque type 4), whole, and of each OSPFv3
			// address family `address-family <af>` selects (function code 12), decoded into
			// capability bits + TLVs.
			answer, err := routerInformationView(v6, e, command, cmdArgs)
			if err != nil {
				return statusError, "", err
			}
			return statusDone, answer, nil
		case "show ospf te-database":
			return statusDone, e.teDatabaseSnapshot(), nil
		case "show ospf route":
			return statusDone, e.routeSnapshot(), nil
		case "show ospf route fast-reroute":
			// spec-ospf-ext-6: RFC 5286 / TI-LFA per-prefix primary + backup + class.
			return statusDone, e.fastRerouteSnapshot(), nil
		case "show ospf virtual-links":
			return statusDone, e.virtualLinkSnapshot(), nil
		case "show ospf border-routers":
			return statusDone, e.borderRouterSnapshot(), nil
		case "show ospf spf":
			return statusDone, e.spfSnapshot(), nil
		case "show ospf ldp-sync":
			return statusDone, e.ldpSyncSnapshot(), nil
		case cmdShowGracefulRestart:
			// RFC 3623: OSPFv2 Graceful Restart state (restarter + helper) from the base engine.
			return statusDone, e.grSnapshot(), nil
		case cmdShowSegmentRouting:
			// RFC 8665: OSPFv2 Segment Routing state (SRGB/SRLB, Prefix-SIDs, Adj-SIDs).
			return statusDone, e.srSnapshot(interfaceFamilyIPv4), nil
		case cmdClearProcess:
			return statusDone, clearResult{Action: cmdClearProcess, Cleared: e.clearProcess()}, nil
		case cmdClearNeighbor:
			return statusDone, clearResult{Action: cmdClearNeighbor, Cleared: e.clearNeighbors()}, nil
		case cmdClearCounters:
			e.clearCounters()
			return statusDone, clearResult{Action: cmdClearCounters, Cleared: 0}, nil
		case cmdGRPrepare:
			// RFC 3623 sec 2.1: operator-triggered planned graceful restart on the base
			// (IPv4/OSPFv2) engine. Runs against live engine state, so it forwards here.
			return statusDone, e.grPrepare(), nil

		// spec-ospf-ext-14 IPv4 deep-introspection views.
		case cmdShowDatabaseOpaqueAreaDetail:
			return statusDone, e.opaqueDetailSnapshot(OpaqueScopeArea), nil
		case cmdShowDatabaseOpaqueASDetail:
			return statusDone, e.opaqueDetailSnapshot(OpaqueScopeAS), nil
		case cmdShowDatabaseOpaqueLinkDetail:
			return statusDone, e.opaqueDetailSnapshot(OpaqueScopeLink), nil
		case cmdShowSPFDetail:
			return statusDone, e.spfExplainSnapshot(), nil
		case cmdShowNeighborDetail:
			return statusDone, e.neighborDetailSnapshot(), nil
		case cmdShowInterfaceDetail:
			return statusDone, e.interfaceDetailSnapshot(), nil

		// spec-ospf-ext-14 IPv6 deep-introspection views. Every other OSPFv3 view answers
		// for each running address family through v3Views (default arm).
		case cmdShowIPv6DatabaseRI:
			answer, err := v3RouterInformationView(v6, e, command, cmdArgs)
			if err != nil {
				return statusError, "", err
			}
			return statusDone, answer, nil
		case cmdShowIPv6Instance:
			return statusDone, v6.instanceListing(), nil

		// spec-ospf-ext-14 guarded LSA injection (both families) + the shared enablement.
		case cmdDebugInjectEnable:
			setDebugInjectEnabled(true)
			return statusDone, debugEnableResult{Action: "enable", Enabled: true}, nil
		case cmdDebugInjectDisable:
			setDebugInjectEnabled(false)
			return statusDone, debugEnableResult{Action: "disable", Enabled: false}, nil
		case cmdDebugInjectOpaque:
			res, err := e.debugInjectOpaque(cmdArgs)
			if err != nil {
				return statusError, "", err
			}
			return statusDone, res, nil
		case cmdDebugInjectLSA:
			// RFC 5838 Section 2: the LSA goes to one address family's LSDB. The enablement is
			// checked before the family is read, so a disarmed router refuses any family.
			res, err := v6.debugInjectIntoAF(cmdArgs)
			if err != nil {
				return statusError, "", err
			}
			return statusDone, res, nil

		default:
			// RFC 5838 Section 2: every OSPFv3 view in v3Views (debug_wiring.go) answers for
			// each running address family, or the one `address-family <af>` names.
			if view, ok := v3Views[command]; ok {
				answer, err := view(v6, e, command, cmdArgs)
				if err != nil {
					return statusError, "", err
				}
				return statusDone, answer, nil
			}
			return statusError, "", fmt.Errorf("unknown command: %s", command)
		}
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
		WantsConfig:  []string{Namespace, policy.RootName},
		VerifyBudget: 1,
		ApplyBudget:  1,
		DrainBudget:  ospfDrainBudgetSeconds,
		Commands:     commandDecls(),
		Sends:        ospfSends(),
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

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
//
// Every Name is a string literal or a package constant, because `./le cli dispatch check`
// reads these literals from the source (pluginCommandDecls, internal/le/cli/dispatch) and
// refuses a name it cannot read there. So each per-address-family OSPFv3 view is listed here
// a second time beside its producer in v3Views (debug_wiring.go), which is the source, and
// TestOSPFv3ViewDeclsMatchV3Views compares the two.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{Name: "show ospf"},
		{Name: "show ospf ipv6"},
		{Name: "show ospf instance"},
		{Name: "show ospf neighbor"},
		{Name: "show ospf interface"},
		{Name: "show ospf database"},
		{Name: cmdShowDatabaseRouter},
		{Name: cmdShowDatabaseNetwork},
		{Name: cmdShowDatabaseSummary},
		{Name: cmdShowDatabaseASBRSummary},
		{Name: cmdShowDatabaseExternal},
		{Name: cmdShowDatabaseNSSAExternal},
		{Name: cmdShowDatabaseOpaqueLink},
		{Name: cmdShowDatabaseOpaqueArea},
		{Name: cmdShowDatabaseOpaqueAS},
		{Name: cmdShowDatabaseRI, Shape: rpc.AnswerTypeTable, Columns: riViewColumns()},
		{Name: "show ospf te-database"},
		{Name: "show ospf route"},
		{Name: "show ospf route fast-reroute"},
		{Name: "show ospf virtual-links"},
		{Name: "show ospf border-routers"},
		{Name: "show ospf spf"},
		{Name: "show ospf ldp-sync"},
		{Name: cmdShowGracefulRestart},
		{Name: cmdShowSegmentRouting},
		{Name: cmdClearProcess},
		{Name: cmdClearNeighbor},
		{Name: cmdClearCounters},
		{Name: cmdGRPrepare},
		// spec-ospf-ext-14 IPv4 deep-introspection views.
		{Name: cmdShowDatabaseOpaqueAreaDetail},
		{Name: cmdShowDatabaseOpaqueASDetail},
		{Name: cmdShowDatabaseOpaqueLinkDetail},
		{Name: cmdShowSPFDetail},
		{Name: cmdShowNeighborDetail},
		{Name: cmdShowInterfaceDetail},
		// spec-ospf-ext-14 IPv6 deep-introspection views not in v3Views.
		{Name: cmdShowIPv6DatabaseRI, Shape: rpc.AnswerTypeTable, Columns: riViewColumns()},
		{Name: cmdShowIPv6Instance},
		// spec-ospf-ext-14 guarded LSA injection (both families) + shared enablement.
		{Name: cmdDebugInjectEnable},
		{Name: cmdDebugInjectDisable},
		{Name: cmdDebugInjectOpaque},
		{Name: cmdDebugInjectLSA},
		// The per-address-family OSPFv3 views, one entry per v3Views key (debug_wiring.go),
		// each read against v3ViewColumns.
		{Name: cmdShowIPv6Interface, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6Neighbor, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6NeighborDetail, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6InterfaceDetail, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6SPF, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6Route, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6GracefulRestart, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6SegmentRouting, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseSegmentRouting, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6SPFDetail, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6Database, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseDetail, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseRouterDetail, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseScopeLink, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseScopeArea, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseScopeAS, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
		{Name: cmdShowIPv6DatabaseExtended, Shape: rpc.AnswerTypeTable, Columns: v3ViewColumns()},
	}
}

// v3ViewColumns leads the table of every v3Views answer with the instance a row came from,
// in the order afTaggedRow.MarshalJSON writes the two keys. `| table` and `| text` put a key
// no order names after the declared ones, sorted by name (pipe_table.go, declaredKeys), so
// the rest of a row keeps the order it rendered in before the views read every address
// family. `| json` and `| yaml` sort every key by name whatever a command declares.
// It answers a fresh slice on each call, because the engine keeps the slice it is given.
func v3ViewColumns() []string {
	return []string{keywordAddressFamily, fieldInstanceID}
}

// riViewColumns leads each Router Information entry of the two Router Information views
// (routerInformationView, v3RouterInformationView, ri_show.go) with its OSPF version and,
// for an OSPFv3 entry, the instance it came from, in the order riRouterEntry writes them. An
// OSPFv2 entry has no instance keys, and its two cells stay empty. Each view declares these
// columns: without a declaration `show ospf ipv6 database router-information` would take the
// order of `show ospf ipv6 database`, the longest declared prefix of its path. It answers a
// fresh slice on each call, because the engine keeps the slice it is given.
func riViewColumns() []string {
	return []string{"af", keywordAddressFamily, fieldInstanceID}
}
