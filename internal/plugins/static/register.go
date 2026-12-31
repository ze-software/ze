// Design: docs/architecture/static-routes.md -- plugin registration and lifecycle

package static

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
	staticyang "github.com/ze-software/ze/internal/plugins/static/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func staticSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: staticevents.Namespace + ":" + redistevents.EventType},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
	}
}

const pluginName = "static"

var sourcesOnce sync.Once

// pendingSection holds one parsed delivery until its apply consumes it. Its
// zero value holds no delivery. Safe for concurrent use. Startup uses one until
// routing-activate; transaction verify and apply share a separate one. The routes
// carry the interface classification parsing gave them against the candidate
// interface section (classifyDeclared), so apply never asks iface's published
// state which names are dynamic.
//
// Delivery is tracked apart from the route slice because the two questions have
// different answers for one value. A reload that DELETES the static section
// sends an empty section (server/reload.go, "Root was removed from new config").
// That section parses to zero routes, and it instructs this plugin to withdraw
// every route. A reload that changes another plugin's config sends static
// nothing at all, which must change nothing. Both leave a nil slice, so the
// slice alone cannot separate "withdraw everything" from "do not act".
type pendingSection struct {
	mu        sync.Mutex
	routes    []staticRoute
	dataPlane string
	delivered bool
}

// set records the routes parsed from a delivered static section. An empty or
// nil routes argument is a delivered section that declares no route, which is
// what a deletion looks like. A transaction's verify callback MUST call reset
// before set, so its delivery belongs to that transaction. Startup MUST use a
// separate, initially empty pendingSection and consume it with take at routing-activate.
func (p *pendingSection) set(routes []staticRoute) {
	p.setWithDataPlane(routes, "")
}

// setWithDataPlane records the parsed routes together with the configured data
// plane resolved from the same delivery.
func (p *pendingSection) setWithDataPlane(routes []staticRoute, dataPlane string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes = routes
	p.dataPlane = dataPlane
	p.delivered = true
}

// reset drops any section held from an earlier transaction. The verify callback
// MUST call it before it reads its sections, and set MUST be called after it.
//
// Clearing at apply time alone is not enough, because an apply is not reached
// when another plugin fails the same transaction: the coordinator publishes an
// abort, and no plugin-facing callback runs (config_tx_bridge.go subscribes to
// no abort event). A deletion verified in that transaction would otherwise
// stay delivered, and static is a participant in every reload carrying the
// "interface" root as well as its own, so the next interface-only reload would
// reach apply, take a delivered empty section, and withdraw every route the
// config still declares.
func (p *pendingSection) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes, p.dataPlane, p.delivered = nil, "", false
}

// take returns the parsed routes and reports whether a section was delivered.
// Transaction callers MUST reset at verify, so this reports only their current
// transaction. Startup MUST consume its separate delivery at routing-activate. It clears
// the state, so a second apply reports false rather than replaying the section.
func (p *pendingSection) take() ([]staticRoute, bool) {
	routes, _, delivered := p.takeWithDataPlane()
	return routes, delivered
}

// takeWithDataPlane returns the parsed routes, the configured data plane, and
// whether a section was delivered, clearing the pending state.
func (p *pendingSection) takeWithDataPlane() ([]staticRoute, string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	routes, dataPlane, delivered := p.routes, p.dataPlane, p.delivered
	p.routes, p.dataPlane, p.delivered = nil, "", false
	return routes, dataPlane, delivered
}

// registerStaticSources registers "static" as a redistribute source so
// `redistribute { destination <proto> { import static } }` resolves. Called from
// init() (not plugin run) so the source is visible to `ze config validate`, which
// imports plugins but does not start their engines. The static plugin already emits
// route-change events (inject.go emitRouteChange); this closes the config side.
func registerStaticSources() {
	sourcesOnce.Do(func() {
		_ = redistribute.RegisterSource(redistribute.RouteSource{
			Name:           pluginName,
			Protocol:       pluginName,
			Description:    "static routes",
			InstanceRoutes: true,
		})
	})
}

func init() {
	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	policy.MustRegisterRouteAttachment(pluginName, "static import",
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldInterface, policy.FieldMetric, policy.FieldTag},
		[]policy.Field{policy.FieldDistance, policy.FieldTag})
	// The import chain is compiled into the Loc-RIB gate by the policy plugin.
	policy.MustRegisterRIBImport(policy.RIBImport{Attachment: "static import", Root: pluginName, Scope: policy.RIBScopeSource, Protocol: pluginName})

	registerStaticSources()

	// Static answers `show rib static` (show rib | limit protocol static) as
	// the static protocol provider of show rib, through its hidden command
	// (show_rib_provider.go).
	command.RegisterProtocolProvider(ribProvider())

	reg := registry.Registration{
		Name:        pluginName,
		Description: "Static routes: config-driven kernel/VPP route programming with ECMP",
		Features:    "yang",
		YANG:        staticyang.ZeStaticConf,
		// The second root is the block of each network instance. A path through a
		// list loads nothing, so the need added below loads static for it.
		ConfigRoots: []string{pluginName, instanceRoot},
		// A next-hop's bfd block opts into BFD and may name a profile under the
		// bfd root, so commit hands static the candidate bfd section to check it
		// against (checkBFDProfiles). A read never auto-loads static.
		// A route's table names an entry under the routing root (`routing { table }`),
		// so commit hands static the candidate routing section too
		// (candidateTables): a table and a route in it then commit together.
		// The interface root supplies both declared dynamic interface names
		// (candidateDeclaredNames) and the configured data-plane selector
		// (candidateDataPlane) for named-table route backends. The network root
		// supplies declared network instances and table IDs for static next-table
		// resolution and cycle checking.
		ConfigReads: []string{bfdapi.ConfigRoot, routingtable.ConfigRoot, iface.ConfigRoot, ni.ConfigRoot},
		// The system RIB is where a static route of a Loc-RIB is arbitrated against
		// every other protocol offering the same prefix, so static cannot run
		// without it. It is not a data-plane choice: sysrib seeds every
		// protocol's declared distance from the schema at start, so a config with
		// no `rib { }` block gets the declared defaults rather than nothing.
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		// routing-table is NOT a dependency: static reads the candidate
		// routing section via ConfigReads and never calls
		// routingtable.GetRegistry(), keeping routing-table's ConfigNeeds edge
		// to static cycle-free.
		Dependencies: []string{"rib", policy.PluginName},
		// Static routes are an essential service that holds boot on a data-plane
		// mismatch. BootHoldRoots narrows protection to `routing/table` (for
		// nested static blocks such as kernel-only local routes) so VPP boot
		// refuses rather than pruning local out of a mandatory choice action
		// while still allowing VPP startup pruning of sibling `routing/rule`.
		HoldsBoot:     true,
		BootHoldRoots: []string{routingtable.TableConfigPath},
		// Such a route is a Loc-RIB path, so the system RIB
		// selects it and a FIB plugin writes it. With no writer the route
		// reaches arbitration and stops there. The engine resolves the writer
		// from the data plane `interface { backend }` selects, so a config with
		// static routes and no `fib { ... }` block starts and programs them
		// (owner decision, 2026-09-06). Naming fib-kernel here instead, the way
		// OSPF and IS-IS do, would load the kernel writer on a VPP deployment.
		NeedsDataPlane: true,
		// OptionalDependencies orders static AFTER the iface component when an
		// `interface` stanza is present, so the iface backend is loaded before
		// static applies a route whose next-hop names an interface. Without it
		// both plugins land in the same startup tier and static's resolve races
		// LoadBackend (spec-fixit-static-interface-nexthops A-1c). The edge
		// declares no ConfigNeed, so registry.ResolveDependencies pulls the
		// interface plugin whenever static loads, with or without an
		// `interface` stanza; it is optional only in that a build without the
		// interface plugin still runs static.
		OptionalDependencies: []string{"interface"},
		// StartAfter orders static after bfd when both are selected, so the
		// BFD service bfd publishes in its OnStarted exists when static's
		// OnStarted asks for it, once (runStaticPlugin). In one tier static
		// started first and every next-hop ran without BFD. Order only: it
		// never loads bfd, so a config or a build without BFD is unaffected.
		// redistribute-orchestrator is order only for the same reason: static
		// answers its late-join replay request, and a build or config without
		// BGP never asks (./le plugin coupling check).
		StartAfter:              []string{"bfd", "redistribute-orchestrator"},
		RoutingDistance:         registry.RoutingDistanceDecl{Key: pluginName},
		InProcessConfigVerifier: verifyStaticConfig,
		DoctorChecks:            staticDoctorChecks(),
		Sends:                   staticSends(),
		RunEngine:               runStaticPlugin,
		Commands:                commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: SetMetricsRegistry,
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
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
		panic("BUG: static: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, pluginName},
		Value:     registry.AnyValue,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: static: config need of the network instances: " + err.Error())
	}
}

func verifyStaticConfig(sections []sdk.ConfigSection) error {
	_, _, _, err := verifyCandidateStaticWithDataPlane(sections)
	return err
}

// verifyCandidateStaticWithDataPlane verifies the candidate static section and
// resolves the configured primary data plane from the same delivery.
func verifyCandidateStaticWithDataPlane(sections []sdk.ConfigSection) ([]staticRoute, string, bool, error) {
	routes, found, err := verifyCandidateStatic(sections)
	if err != nil {
		return nil, "", true, err
	}
	if !found {
		return nil, "", false, nil
	}
	dataPlane, err := candidateDataPlane(sections)
	if err != nil {
		return nil, "", true, err
	}
	return routes, dataPlane, true, nil
}

// candidateDataPlane resolves the configured data plane from the delivered
// candidate sections through the declared primary DataPlaneSelector and the
// YANG schema default, never from runtime VPP connector presence.
func candidateDataPlane(sections []sdk.ConfigSection) (string, error) {
	tree := config.NewTree()
	for _, section := range sections {
		if section.Root != iface.ConfigRoot {
			continue
		}
		if section.Data == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(section.Data), &raw); err != nil {
			return "", fmt.Errorf("static: reading candidate %s section: %w", iface.ConfigRoot, err)
		}
		rebuilt, err := config.TreeFromPluginMap(raw)
		if err != nil {
			return "", fmt.Errorf("static: rebuilding candidate %s section: %w", iface.ConfigRoot, err)
		}
		tree = rebuilt
		break
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return "", fmt.Errorf("static: load YANG schema for data plane: %w", err)
	}
	plane, err := config.ResolvePrimaryDataPlane(tree, schema)
	if err != nil {
		return "", fmt.Errorf("static: resolve configured data plane: %w", err)
	}
	return plane, nil
}

// verifyCandidateStatic verifies the static section against the routing
// tables of the same delivery, and classifies each interface next-hop against
// the interface section of the same delivery (classifyDeclared). The routes it
// answers carry that classification, so whoever holds them (the pending
// delivery, the apply, the journal's undo) holds the declared set verified
// with them.
func verifyCandidateStatic(sections []sdk.ConfigSection) ([]staticRoute, bool, error) {
	tables, err := candidateTables(sections)
	if err != nil {
		return nil, true, err
	}
	routes, found, err := verifyStaticSections(sections, tables)
	if err != nil {
		return nil, true, err
	}
	if !found {
		return nil, false, nil
	}
	declared, err := candidateDeclaredNames(sections)
	if err != nil {
		return nil, true, err
	}
	classifyDeclared(routes, declared)
	return routes, true, nil
}

// candidateDeclaredNames answers the interface names the delivery's interface
// section declares as dynamic: devices iface creates on demand and that may be
// absent. It reads the CANDIDATE section, never the resolver iface publishes at
// its own apply, for the reason candidateTables gives: the engine does not
// order participants within an apply, so a pppoe-client added in the same
// commit as a route through it would otherwise be declared or not by apply
// order. Which kinds are dynamic is iface's answer (iface.DeclaredDynamicNames);
// static never names a kind. A delivery with no interface section declares no
// name, which the zero DeclaredNames states.
func candidateDeclaredNames(sections []sdk.ConfigSection) (iface.DeclaredNames, error) {
	for _, section := range sections {
		if section.Root != iface.ConfigRoot {
			continue
		}
		declared, err := iface.DeclaredDynamicNames(section.Data)
		if err != nil {
			return iface.DeclaredNames{}, fmt.Errorf("static: reading the candidate interface section: %w", err)
		}
		return declared, nil
	}
	return iface.DeclaredNames{}, nil
}

// classifyDeclared marks every next-hop whose interface the candidate declares
// dynamic (nextHop.Dynamic), and clears the mark on every other one. A marked
// next-hop is a waiting member at apply: never resolved, never a skip, inactive
// until its device is up. An unmarked one keeps the resolve-or-skip path.
func classifyDeclared(routes []staticRoute, declared iface.DeclaredNames) {
	for i := range routes {
		for j := range routes[i].NextHops {
			nh := &routes[i].NextHops[j]
			nh.Dynamic = declared.Has(nh.Interface)
		}
	}
}

// candidateTables builds the registry a route's table resolves against from
// the routing section of the delivery, never from the installed registry:
// every participant verifies before any applies, so a table this commit adds
// is not installed when static verifies a route in it. A delivery with no
// routing section defines no named table.
func candidateTables(sections []sdk.ConfigSection) (*routingtable.Registry, error) {
	for _, section := range sections {
		if section.Root != routingtable.ConfigRoot {
			continue
		}
		tables, err := routingtable.ParseConfig(section.Data)
		if err != nil {
			return nil, err
		}
		return routingtable.New(tables), nil
	}
	return routingtable.New(nil), nil
}

// verifyStaticSections parses static routes from the top-level `static` section
// (main table 0), from any `routing { table <name> { static { ... } } }` entries in
// the `routing` section, and from the section of each network instance. It reports
// whether one of them was delivered. Static reads other roots, so a delivery holds
// all of them whole, and the answer is every route of the config.
func verifyStaticSections(sections []sdk.ConfigSection, tables *routingtable.Registry) ([]staticRoute, bool, error) {
	var routes []staticRoute
	found := false
	for _, section := range sections {
		switch section.Root {
		case pluginName:
			found = true
			mainRoutes, err := parseStaticConfig(section.Data)
			if err != nil {
				return nil, true, err
			}
			routes = append(routes, mainRoutes...)
		case routingtable.ConfigRoot:
			found = true
			tableRoutes, err := parseRoutingTableStaticRoutes(section.Data, tables)
			if err != nil {
				return nil, true, err
			}
			routes = append(routes, tableRoutes...)
		case instanceRoot:
			found = true
			instanceRoutes, err := parseInstanceStaticRoutes(section)
			if err != nil {
				return nil, true, err
			}
			routes = append(routes, instanceRoutes...)
		}
	}
	if !found {
		return nil, false, nil
	}
	if err := resolveAndValidateNextTables(routes, sections); err != nil {
		return nil, true, err
	}
	if err := checkBFDProfiles(routes, sections); err != nil {
		return nil, true, err
	}
	return routes, true, nil
}

// checkBFDProfiles refuses a next-hop opting into BFD (`bfd { ... }`) while the
// candidate bfd section is absent or disabled, and a next-hop whose `bfd { profile }`
// the candidate bfd section does not define or defines with a setting a single-hop
// session may not use (such as passive, RFC 5881 Section 3). Without it the commit
// succeeds and the session is refused at start, so the route runs unmonitored with
// a log line as the only trace.
func checkBFDProfiles(routes []staticRoute, sections []sdk.ConfigSection) error {
	var bfdData string
	for _, section := range sections {
		if section.Root == bfdapi.ConfigRoot {
			bfdData = section.Data
		}
	}
	// A next-hop with BFD enabled opts into BFD (with or without a named profile),
	// so a candidate whose bfd section is absent or sets `enabled false` is refused,
	// naming each such next-hop: BFD cannot be removed from under a monitored route.
	var optIns []string
	for i := range routes {
		for _, nh := range routes[i].NextHops {
			if !nh.BFDEnabled {
				continue
			}
			optIns = append(optIns, bfdNextHopPath(routes[i], nh.Address))
		}
	}
	if err := bfdapi.CheckOptIns(bfdData, optIns); err != nil {
		return err
	}
	for i := range routes {
		for _, nh := range routes[i].NextHops {
			if !nh.BFDEnabled {
				continue
			}
			if nh.BFDProfile == "" {
				continue
			}
			if _, err := bfdapi.CheckProfile(bfdData, nh.BFDProfile, staticBFDMode); err != nil {
				return fmt.Errorf("%s: %w", bfdNextHopPath(routes[i], nh.Address), err)
			}
		}
	}
	return nil
}

// bfdNextHopPath formats the operator-facing path of a static route next hop
// for BFD validation errors. Routes inside a named network instance start with
// `network instance <name> static route <prefix> next hop <addr>`; default and
// named-table routes keep their `static route <prefix> next-hop <addr>` text.
func bfdNextHopPath(r staticRoute, addr netip.Addr) string {
	var tb textbuf.Buffer
	if r.NetworkInstance != "" {
		tb.Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
			Str(configtext.QuoteCommandWord(r.NetworkInstance)).Byte(' ').
			Str(pluginName).Str(" route ").
			Str(configtext.QuoteCommandWord(r.Prefix.String())).
			Str(" next hop ").Str(configtext.QuoteCommandWord(addr.String()))
		return tb.String()
	}
	tb.Str("static route ").Str(r.Prefix.String()).Str(" next-hop ").Str(addr.String())
	return tb.String()
}

// warnIfExternal logs a warning when static is not running in-process.
//
// resolveNexthopIndex (backend_linux.go) resolves a route's next-hop INTERFACE
// name through iface.Resolve / iface.GetBackend, and the iface component lives
// in the HOST process. An external static plugin therefore sees
// iface.GetBackend() == nil for its entire lifetime no matter how the operator
// configured `interface { backend ... }`, so every interface-next-hop route
// fails with the misleading "no interface backend loaded" message and nothing
// else explains why. A next-hop naming an interface the config declares
// dynamic (a device iface creates on demand, such as a pppoe-client) is not
// resolved at apply: it waits as an inactive member until its device is up,
// and the news that the device is up is process-local too, so an external
// static never installs a route through it.
//
// Unlike as112 / trafficusage / flowexport -- which REFUSE to start when
// external, because the same-process call is their whole purpose -- static
// still provides real value external: gateway and device next-hop routes are
// installed through netlink unaffected. So this warns rather than refuses,
// matching internal/plugins/cos/register.go.
func warnIfExternal(isInternal bool) {
	if isInternal {
		return
	}
	logger().Warn("static: running as an external plugin process -- routes whose next-hop is an INTERFACE name cannot be resolved (the iface backend lives in the host process, so this process always sees none) and will fail with 'no interface backend loaded', and routes through an interface the config creates on demand (a pppoe-client) wait for that device and never install; run static internal if you use interface next-hops. Gateway and device next-hops are unaffected.")
}

func runStaticPlugin(conn net.Conn) int {
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	return runStaticPluginWithStores(ctx, conn, locrib.Default, locrib.DefaultTables)
}

// runStaticPluginWithContext runs the static plugin bound to ctx and loc. When
// loc is nil (forked subprocess), main-table routes ship to the engine over a
// routeinstall.Sink bound to ctx so stopping the plugin unblocks pending RPCs.
func runStaticPluginWithContext(ctx context.Context, conn net.Conn, loc *locrib.RIB) int {
	return runStaticPluginWithRIB(ctx, conn, func() *locrib.RIB { return loc })
}

// runStaticPluginWithRIB is runStaticPluginWithStores with the main table alone.
func runStaticPluginWithRIB(ctx context.Context, conn net.Conn, resolveLocRIB func() *locrib.RIB) int {
	return runStaticPluginWithStores(ctx, conn, resolveLocRIB, nil)
}

// runStaticPluginWithStores runs the static plugin bound to ctx, deferring
// issuequeue, Loc-RIB resolution, activeRouteManager publication, and replay
// subscription into one-time Stage 2 OnConfigure initialization so a Stage 1
// abort leaves host and process state untouched. resolveTables answers the set that
// holds the Loc-RIB of each network instance. In-process, a nil one leaves the run
// with the main table alone, and a route of an instance is skipped with the reason.
func runStaticPluginWithStores(ctx context.Context, conn net.Conn, resolveLocRIB func() *locrib.RIB, resolveTables func() *locrib.TableSet) int {
	logger().Debug("static plugin starting (RPC)")

	p := sdk.NewWithConn(pluginName, conn)
	warnIfExternal(p.IsInternal())
	defer func() { _ = p.Close() }()

	rm := newRouteManager(nil)
	rm.setBackendOpener(newStaticBackendForDataPlane)

	var (
		initialized bool
		issues      *issuequeue.Queue
		unsubReplay func()
		restored    *iface.RestoreFollower
	)
	defer func() {
		if !initialized {
			return
		}
		// Ended first: a reinstall after shutdown would program routes that
		// nothing withdraws.
		if restored != nil {
			restored.Stop()
			restored.Wait()
		}
		rm.shutdown()
		if err := rm.closeBackend(); err != nil {
			logger().Warn("static: backend close failed", "error", err)
		}
		if unsubReplay != nil {
			unsubReplay()
		}
		activeRouteManager.CompareAndSwap(rm, nil)
		if issues != nil {
			issues.Stop()
		}
	}()

	initRuntime := func() {
		if initialized {
			return
		}
		initialized = true
		issues = issuequeue.Start(p)
		rm.setIssueQueue(issues)
		// Routes of the main table and of the network instances are installed as
		// Loc-RIB Paths. In-process that is the shared Loc-RIB of the table;
		// forked, locrib.Default() answers nil and the operations travel to the
		// engine over the route-install RPC, which rebuilds the Path in the
		// engine's own Loc-RIB
		// (internal/component/plugin/server/dispatch_route.go).
		var loc *locrib.RIB
		if resolveLocRIB != nil {
			loc = resolveLocRIB()
		}
		var remote routeSink
		if loc == nil {
			remote = routeinstall.New(ctx, p)
		}
		rm.setLocRIB(loc, remote)
		if loc == nil {
			rm.setInstanceStores(forkedInstanceStores(ctx, p))
		} else if resolveTables != nil {
			rm.setInstanceStores(localInstanceStores(resolveTables()))
		}
		// Publish the live route manager so the static-route-skipped doctor
		// check can report routes skipped at apply time (per-route isolation,
		// AC-3). Cleared via CAS on exit so a stopped plugin leaves no stale
		// skip state behind and an aborting run never clobbers a live instance.
		activeRouteManager.Store(rm)
		// Redistribute late-join replay: on a ReplayRequest re-emit the current
		// static-route set tagged with the echoed ReplayID so a peer that
		// established after injection receives them (spec-redistribute-late-join-replay).
		if bus := getEventBus(); bus != nil {
			unsubReplay = redistevents.ReplayRequestEvent.Subscribe(bus, func(r *redistevents.ReplayRequest) {
				rm.reemitAll(r.ReplayID)
			})
			restored = iface.FollowDataplaneRestored(bus, rm.reinstallAfterVPPRestart)
		}
	}

	registerStaticCallbacksWithInit(p, rm, initRuntime)

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, command string, _ []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		if strings.EqualFold(command, cmdShowRIBProvider) {
			return rm.answerShowRIB(instance, pipes)
		}
		return rpc.StatusError, "", opererr.New(
			"unknown command: "+command,
			"The static plugin answers only the hidden command show rib static is forwarded to.",
			"ze show rib static",
		)
	})

	err := p.Run(ctx, sdkRegistration())
	if err != nil {
		logger().Error("static plugin failed", "error", err)
		return 1
	}

	return 0
}

func sdkRegistration() *sdk.Registration {
	return &sdk.Registration{
		// The "interface" root is requested so verify can classify an
		// interface next-hop against the candidate interface section
		// (candidateDeclaredNames): a name iface declares dynamic waits for
		// its device rather than being skipped (the payload is otherwise
		// blind to interface config: BuildPluginConfigSections sends only
		// declared roots). Static also reads `bfd` (the registry's
		// ConfigReads, which the server joins to these roots), so a reload that
		// changes any of static, interface or bfd delivers all three whole
		// (server reloadConfigSections): an interface-only reload re-parses the
		// unchanged static section and applyRoutes diffs it to a no-op
		// (spec-fixit-static-interface-nexthops C-8/R-10/R-11).
		WantsConfig:        []string{pluginName, instanceRoot, "interface", ni.ConfigRoot},
		RoutingDistanceKey: pluginName,
		VerifyBudget:       1,
		ApplyBudget:        applyBudgetSeconds(),
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       instanceRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
		Commands: commandDecls(),
		Sends:    staticSends(),
	}
}

// applyWorkSeconds is what an apply takes when the data plane answers.
const applyWorkSeconds = 2

// applyBudgetSeconds is how long static asks a commit to give its apply. It
// leaves room for one request VPP does not answer, which is the most an apply
// waits for (sendLocked). With less, the commit would miss its deadline and be
// undone, although static keeps the good routes and skips the others.
func applyBudgetSeconds() int {
	return applyWorkSeconds + int(math.Ceil(namedTableReplyWait().Seconds()))
}

// registerStaticCallbacks installs the configuration and startup handlers for one
// route manager. The caller MUST retain rm until p.Run returns, then shut it down.
func registerStaticCallbacks(p *sdk.Plugin, rm *routeManager) {
	registerStaticCallbacksWithInit(p, rm, nil)
}

// registerStaticCallbacksWithInit installs the configuration and startup
// handlers for one route manager, calling onFirstConfigure once Stage 2
// configuration succeeds.
func registerStaticCallbacksWithInit(p *sdk.Plugin, rm *routeManager, onFirstConfigure func()) {
	var mu sync.Mutex
	var currentRoutes []staticRoute
	var currentPlane string
	var pending pendingSection
	var startup pendingSection

	applyConfigured := func(routes []staticRoute, dataPlane string) error {
		if err := rm.applyRoutesForDataPlane(routes, dataPlane); err != nil {
			return fmt.Errorf("static routes: %w", err)
		}
		mu.Lock()
		currentRoutes = routes
		currentPlane = dataPlane
		mu.Unlock()
		logger().Info("static routes loaded", "count", len(routes))
		return nil
	}

	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		// This transaction's delivery starts empty, so a section verified in a
		// transaction that later aborted cannot be applied by a reload that
		// carries no static section of its own.
		pending.reset()
		routes, dataPlane, found, err := verifyCandidateStaticWithDataPlane(sections)
		if err != nil {
			return nil, err
		}
		if found {
			pending.setWithDataPlane(routes, dataPlane)
		}
		mu.Lock()
		running := currentRoutes
		mu.Unlock()
		return checkStaticRiskWarnings(running, routes, origin), nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		// The startup config gets the same check a commit gets
		// (verifyStaticSections, which reads the bfd section this plugin is
		// delivered through ConfigReads). A route naming an undefined bfd
		// profile therefore cannot boot, rather than boot and then have every
		// later commit that reaches static refused for a profile the commit
		// never touched.
		routes, dataPlane, found, err := verifyCandidateStaticWithDataPlane(sections)
		if err != nil {
			return err
		}
		if onFirstConfigure != nil {
			onFirstConfigure()
		}
		if found {
			startup.setWithDataPlane(routes, dataPlane)
		}
		return nil
	})

	// Initial installs run in ascending rib/distance order when the engine
	// delivers routing-activate (after Stage 5 handshakes and OnStarted BFD
	// wiring). Configuration MUST only retain the validated set above;
	// routing-activate MUST consume it and switch configure redelivery to
	// immediate runtime apply.
	p.OnRoutingActivate(func(_ context.Context) error {
		if routes, dataPlane, delivered := startup.takeWithDataPlane(); delivered {
			if err := applyConfigured(routes, dataPlane); err != nil {
				return err
			}
		}
		// Once the initial set is applied, configure redelivery is a runtime
		// operation. Replace its staging callback rather than retaining a
		// second readiness flag beside the SDK's lifecycle.
		p.OnConfigure(func(sections []sdk.ConfigSection) error {
			routes, dataPlane, found, err := verifyCandidateStaticWithDataPlane(sections)
			if err != nil {
				return err
			}
			if found {
				return applyConfigured(routes, dataPlane)
			}
			return nil
		})
		return nil
	})

	tx := staticTx{pending: &pending, rm: rm, mu: &mu, current: &currentRoutes, currentPlane: &currentPlane}
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return tx.apply() })
	p.OnConfigRollback(func(_ string) error { return tx.rollback() })
	p.OnConfigCommitted(func(txID string) error {
		rm.clearRetired(txID)
		return nil
	})
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("static: unexpected config operation %q", input.Operation.Type)
		}
		targets, err := retiredStaticInstanceTargets(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("static: decode section-retire payload: %w", err)
		}
		if len(targets) > 0 {
			rm.retireInstancesForTx(input.TransactionID, targets)
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})
	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		rm.rollbackRetired(input.TransactionID)
		return nil
	})

	p.OnStarted(func(_ context.Context) error {
		if svc := bfdapi.GetService(); svc != nil {
			rm.setBFD(svc)
			logger().Info("static: BFD service available")
		} else {
			logger().Info("static: BFD service not available, running without BFD")
		}
		return nil
	})

}

// applyStaticSection applies the section this transaction's verify delivered
// and returns the undo set the apply owns, which the rollback handler replays.
func retiredStaticInstanceTargets(raw json.RawMessage) ([]retiredInstanceTarget, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var sections []rpc.ConfigDiffSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, err
	}
	seen := make(map[retiredInstanceTarget]struct{}, len(sections))
	targets := make([]retiredInstanceTarget, 0, len(sections))
	for _, s := range sections {
		if s.NetworkInstance == "" {
			continue
		}
		if s.NetworkInstance == ni.DefaultName {
			continue
		}
		target := retiredInstanceTarget{name: s.NetworkInstance, table: s.Table}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}
		targets = append(targets, target)
	}
	return targets, nil
}

// No static section in this reload means another plugin's config changed and
// static keeps what it programmed. The answer is then an empty undo set, never
// the one kept from an earlier apply: the SDK runs the rollback handler after
// every accepted apply (pkg/plugin/sdk/config_tx_gate.go), and an undo set
// from a committed transaction would restore the state from before it. A
// section that arrived empty IS delivered, and falls through so applyRoutes
// withdraws the routes it no longer finds in the config.
func applyStaticSection(pending *pendingSection, rm *routeManager, mu *sync.Mutex, current *[]staticRoute, currentPlane *string) (*sdk.Journal, error) {
	newRoutes, newPlane, delivered := pending.takeWithDataPlane()
	if !delivered {
		return sdk.NewJournal(), nil
	}
	mu.Lock()
	oldRoutes := *current
	var oldPlane string
	if currentPlane != nil {
		oldPlane = *currentPlane
	}
	mu.Unlock()
	return applyRouteSetForDataPlane(rm, mu, current, currentPlane, oldRoutes, oldPlane, newRoutes, newPlane)
}

// staticTx holds the undo set the open transaction's apply owns, between
// OnConfigApply and the OnConfigRollback the SDK runs when that transaction
// fails. Every accepted apply replaces it, including an apply that received no
// static section, so a rollback never replays an undo kept from an earlier,
// committed transaction. Not safe for concurrent use: the SDK delivers apply
// and rollback one at a time.
type staticTx struct {
	pending      *pendingSection
	rm           *routeManager
	mu           *sync.Mutex
	current      *[]staticRoute
	currentPlane *string
	active       *sdk.Journal
}

// apply applies this transaction's section and keeps the undo set it owns.
func (t *staticTx) apply() error {
	j, err := applyStaticSection(t.pending, t.rm, t.mu, t.current, t.currentPlane)
	if err != nil {
		return err
	}
	t.active = j
	return nil
}

// rollback replays the undo set the open transaction's apply owns, once.
func (t *staticTx) rollback() error {
	j := t.active
	t.active = nil
	if j == nil {
		return nil
	}
	if errs := j.Rollback(); len(errs) > 0 {
		return fmt.Errorf("static rollback: %d errors", len(errs))
	}
	return nil
}

// applyRouteSet applies newRoutes and returns the journal whose undo re-applies
// oldRoutes. The OnConfigRollback handler runs that undo when the transaction
// aborts after this apply succeeded, so the Loc-RIB, and the FIB that follows
// it, return to the set the previous transaction committed. current is the set
// the plugin believes is live; each half records its own set there under mu.
// Each set carries the interface classification its own verify gave it
// (nextHop.Dynamic), so the undo restores the previous declared set together
// with the previous routes: a rolled-back commit that added a pppoe-client and
// a route through it leaves no waiting member behind.
//
// applyRoutes isolates a route it cannot program (rm.skipped) and returns nil,
// so the apply half does not fail on a bad route. Should it ever fail, Record
// stores no undo for it, so the error returns with no journal and nothing here
// undoes a partly applied set.
func applyRouteSet(rm *routeManager, mu *sync.Mutex, current *[]staticRoute, oldRoutes, newRoutes []staticRoute) (*sdk.Journal, error) {
	return applyRouteSetForDataPlane(rm, mu, current, nil, oldRoutes, "", newRoutes, "")
}

func applyRouteSetForDataPlane(rm *routeManager, mu *sync.Mutex, current *[]staticRoute, currentPlane *string, oldRoutes []staticRoute, oldPlane string, newRoutes []staticRoute, newPlane string) (*sdk.Journal, error) {
	j := sdk.NewJournal()
	err := j.Record(
		func() error {
			if applyErr := rm.applyRoutesForDataPlane(newRoutes, newPlane); applyErr != nil {
				return fmt.Errorf("static routes apply: %w", applyErr)
			}
			mu.Lock()
			*current = newRoutes
			if currentPlane != nil {
				*currentPlane = newPlane
			}
			mu.Unlock()
			logger().Info("static routes reloaded")
			return nil
		},
		func() error {
			if applyErr := rm.applyRoutesForDataPlane(oldRoutes, oldPlane); applyErr != nil {
				return fmt.Errorf("static routes rollback: %w", applyErr)
			}
			mu.Lock()
			*current = oldRoutes
			if currentPlane != nil {
				*currentPlane = oldPlane
			}
			mu.Unlock()
			logger().Info("static routes rolled back")
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	return j, nil
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			// The hidden command of the static provider of show rib: its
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
