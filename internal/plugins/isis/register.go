// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS component registration
// Related: config.go -- typed config resolution
// Related: server.go -- engine orchestration + PDU dispatcher
// Related: events.go -- event namespace + typed handles
//
// Package isis implements native IS-IS (ISO/IEC 10589, RFC 1195 / 5305 / 5301),
// a link-state interior gateway protocol that runs directly over Layer 2. This
// file is the component wiring backbone (spec-isis-4): it registers the
// component in the plugin registry, embeds ze-isis-conf.yang, and runs the SDK
// lifecycle (verify/configure/apply/rollback/start/command). The sibling files
// implement adjacency, LSDB, flooding, SPF, route installation and show views.
package isis

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/locatororigin"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	isisyang "github.com/ze-software/ze/internal/plugins/isis/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func isisSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":" + EventSessionUp},
		{Message: Namespace + ":" + EventSessionDown},
		{Message: Namespace + ":" + EventLSPChange},
		{Message: Namespace + ":" + redistevents.EventType},
		{Message: Namespace + ":" + linkstateevents.EventType},
		{Message: locatororigin.Namespace + ":" + locatororigin.EventSnapshot},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
	}
}

func isisReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: locatororigin.Namespace + ":" + locatororigin.EventSnapshotRequest},
	}
}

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
	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	policy.MustRegisterRouteAttachment(componentName, "isis import",
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldInterface, policy.FieldMetric, policy.FieldLevel},
		[]policy.Field{policy.FieldDistance, policy.FieldTag})
	// The import chain is compiled into the Loc-RIB gate by the policy plugin.
	policy.MustRegisterRIBImport(policy.RIBImport{Attachment: "isis import", Root: configRoot, Scope: policy.RIBScopeSource, Protocol: componentName, Floods: true})
	// The export chain judges a redistributed route before IS-IS injects it.
	// The level is where IS-IS will inject the route, at every origination
	// level, not a field the route arrives with, so the chain cannot match on
	// it; and no filter sets a level the consumer could honor, so it is not
	// settable either.
	policy.MustRegisterRouteAttachment(componentName, exportAttachment,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldMetric, policy.FieldTag},
		[]policy.Field{policy.FieldMetric})
	// `isis filter export filters` declares ze:reference "policy-filter"; this
	// tells that source the chain compiles at "isis export".
	policy.MustRegisterRouteChainPath(policy.ExportChainPath(configRoot), exportAttachment)

	loggerPtr.Store(slogutil.DiscardLogger())
}

// logger returns the component logger (a discard logger until configured).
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

// setMetricsRegistry records the plugin's registry for the engine, and hands it
// to the engine guard, which is one per plugin (enginePanics) rather than one
// per engine, so its shared ze_task_panics_total series is registered here.
func setMetricsRegistry(reg metrics.Registry) {
	if reg != nil {
		metricsPtr.Store(&reg)
		enginePanics().guard.SetMetricsRegistry(reg)
	}
}

// setRouteInstallClient records the plugin run context and SDK handle SPF uses
// to ship computed routes to the engine when IS-IS runs FORKED (locrib.Default()
// is nil in a subprocess). Set once at engine start, before initSPF builds the
// installers. Returns a cleanup that clears this binding when the engine stops.
// In-process this stays unused and installers write the local Loc-RIB.
func setRouteInstallClient(ctx context.Context, p *sdk.Plugin) func() {
	if p == nil {
		routeInstallPtr.Store(nil)
		return func() {}
	}
	if ctx == nil {
		panic("BUG: isis: route-install client registered with nil context")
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

func getMetricsRegistry() metrics.Registry {
	p := metricsPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// registerISIS builds and registers the IS-IS component. It registers the event
// namespace, the NET/system-id completion hooks (the ValidateFns live centrally
// per the mac-address precedent), and the registry.Registration with the
// embedded YANG. Called from init().
func registerISIS() {
	_ = events.RegisterNamespace(Namespace, EventSessionUp, EventSessionDown, EventLSPChange)

	// Register the SINGLE IS-IS redistribute config source "isis" at init so the
	// `redistribute-source` YANG validator and editor completion accept `import
	// isis` during `ze config validate` -- which links in all components but does
	// NOT start the IS-IS engine, so an OnStarted-only registration would be too
	// late (AC-2 / AC-9). Idempotent (sync.Once). The redistevents PRODUCER is
	// registered separately by importing the redistribute/events package (done via
	// the redistribute package import below); see isis-11 producer wiring.
	isisredistribute.RegisterISISSources()

	// Declare the "isis" redistribution destination and the root it needs at
	// init, for the same reason: the consumer registers only in OnStarted, so
	// `ze config validate`, a commit and the boot load could not otherwise tell
	// that `destination isis` with no isis block moves nothing. They refuse it
	// (config.RefuseRedistributeRules).
	if err := configredist.RegisterDestination(configredist.Destination{
		Name:       isisredistribute.ConsumerName,
		ConfigRoot: configRoot,
	}); err != nil {
		panic("BUG: IS-IS redistribute destination registration failed: " + err.Error())
	}

	// Self-contained CLI completion for the NET and system-id leaves: the central
	// config package owns the ValidateFn (config can't import isis without a
	// cycle), but the completion guidance is registered here so the IS-IS package
	// owns its own CompleteFn (mac-address precedent, ai/rules/plugins.md).
	configyang.RegisterCompleteFn("isis-net", netCompletions)
	configyang.RegisterCompleteFn("isis-system-id", systemIDCompletions)

	// Register the IS-IS config-sanity diagnostic codes (codes.go) this component
	// OWNS, so `ze show diagnostic` can describe them and deleting the component removes
	// them (they are not in the central diagnostic.builtinCodes slice;
	// ai/rules/plugins.md). The raw-socket code is owned/listed by
	// the transport, never here (one code, one owner).
	registerISISDiagnosticCodes()

	// Register the IS-IS config-sanity doctor checks (doctor.go). The raw-socket
	// check is registered separately by the transport (isis-3); this adds only the
	// two config-sanity codes, never the raw-socket code (one code, one owner).
	registerISISDoctor()

	// Isolate `show isis` from its child subjects (`neighbor`, `database`,
	// `route`, `interface`, `hostname`, `spf-log`) so parent pipes and metadata
	// never leak downward.
	command.RegisterChildBoundary(cmdShowISIS, nil)

	// The type of `show isis route | limit family`, judged by the dispatcher
	// before the command runs (route_family_kind.go).
	registerRouteFamilyKind()

	reg := registry.Registration{
		Name:        componentName,
		Description: "Intermediate System to Intermediate System (ISO/IEC 10589, RFC 1195): native link-state IGP",
		Features:    "yang",
		YANG:        isisyang.ZeIsisConf,
		ConfigRoots: []string{configRoot},
		// The export chain names filter instances under the policy root.
		ConfigReads: []string{policy.RootName},
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies: []string{"sysctl", policy.PluginName},
		// IS-IS's routes reach forwarding only through the writer of the data
		// plane `interface { backend }` selects (fib-kernel on kernel, fib-vpp
		// on VPP), so the engine resolves and loads that writer. Naming
		// fib-kernel here would load the kernel writer on a VPP deployment.
		NeedsDataPlane: true,
		RFCs:           []string{"1195", "5301", "5303", "5305", "5308", "5310"},
		Sends:          isisSends(),
		Receives:       isisReceives(),
		RunEngine:      runISISEngine,
		Commands:       commandDecls(),
		Pipes:          pipeDecls(),
		// The component and its transport share one logger. The transport's
		// own default discards, so without this its warnings (a circuit whose
		// receive path ended among them) never reach the daemon log. One
		// slogutil.Logger call, not one per package: each call registers a new
		// level for the subsystem, and `request log level isis` would then
		// reach only the logger made last.
		ConfigureEngineLogger: func(loggerName string) {
			l := slogutil.Logger(loggerName)
			setLogger(l)
			transport.SetLogger(l)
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
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: isis: registration failed: " + err.Error())
	}
}

func init() { registerISIS() }

// registerISISDiagnosticCodes registers the IS-IS config-sanity diagnostic codes
// (metadata in codes.go) the component OWNS, so `ze show diagnostic <code>` can describe
// them. They are deliberately NOT in the central diagnostic.builtinCodes slice:
// owning them here means deleting the IS-IS component removes the codes with it
// (ai/rules/plugins.md). A duplicate registration is benign (the
// code is already explainable), so the error is ignored like RegisterBuiltinCodes
// does; this function is the only registrant of these config-sanity codes.
func registerISISDiagnosticCodes() {
	for _, m := range isisDiagnosticCodes {
		_ = diagnostic.Register(m)
	}
	// The Hello sender raises codeHelloSendFailed on the report bus (circuits.go,
	// helloSendWarn), so the recent-events doctor check reports it. Its metadata is
	// registered just above, which RegisterEventCode requires.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeHelloSendFailed}); err != nil {
		panic("BUG: register IS-IS hello send event code: " + err.Error())
	}
}

// registerISISDoctor registers the IS-IS config-sanity doctor check
// (checkISISConfigSanity in doctor.go). It lives in register.go (not doctor.go)
// so the registration side effect is confined to the component's registration
// file (ai/patterns/registration.md).
func registerISISDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "isis-config-sanity",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        731, // just after the isis-3 raw-socket check (730)
		Component:    componentName,
		Dependencies: []string{"config-tree"}, // reads the parsed isis config block
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeNETMissing, codeSystemIDMismatch, codeInterfaceLevelMismatch},
		Check:        checkISISConfigSanity,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: isis: doctor config-sanity registration: " + err.Error())
	}
}

// netCompletions returns example NETs for `net` tab-completion. There is no
// enumerable set, so it offers a canonical template the operator can edit.
func netCompletions() []string {
	return []string{"49.0001.0000.0000.0001.00"}
}

// systemIDCompletions returns an example System ID for `system-id` completion.
func systemIDCompletions() []string {
	return []string{"0000.0000.0001"}
}

// toConfigSections converts the SDK-delivered sections into the config package's
// SDK-free section shape.
func toConfigSections(sections []sdk.ConfigSection) []configSection {
	out := make([]configSection, len(sections))
	for i, s := range sections {
		out[i] = configSection{Root: s.Root, Data: s.Data}
	}
	return out
}

// runISISEngine is the SDK lifecycle entry point (registry.RunEngine). It wires
// the verify/configure/apply/start/command callbacks and runs the plugin until
// shutdown, then tears the engine down cleanly. All side-effecting runtime
// state (route-install client, issuequeue worker, engine/Loc-RIB wiring) is
// deferred into one-time Stage 2 initialization so a Stage 1 abort is inert.
func runISISEngine(conn net.Conn) int {
	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p := sdk.NewWithConn(componentName, conn)
	return runISISPluginWithFactory(ctx, p, func() *engine {
		return newEngine(transport.New(transport.NewBackend()))
	})
}

// runISISPlugin binds the SDK lifecycle to a caller-supplied engine. Lifecycle
// tests supply a fake raw backend while exercising the same callbacks and SDK
// gate.
func runISISPlugin(ctx context.Context, p *sdk.Plugin, eng *engine) int {
	return runISISPluginWithFactory(ctx, p, func() *engine { return eng })
}

// runISISPluginWithFactory binds the SDK lifecycle to an engine built lazily on
// first Stage 2 configure (or OnStarted if configure delivered no root).
func runISISPluginWithFactory(ctx context.Context, p *sdk.Plugin, buildEngine func() *engine) int {
	log := logger()
	log.Debug("isis engine starting")
	defer func() { _ = p.Close() }()

	var (
		initMu            sync.Mutex
		initialized       bool
		eng               *engine
		issues            *issuequeue.Queue
		clearRouteInstall func()

		cfgMu     sync.Mutex
		activeCfg runtimeConfig
		started   bool
		// redistConsumer is the redistribution consumer OnStarted registered,
		// nil before it. A config apply that installs a new export chain
		// re-judges the routes it already holds.
		redistConsumer *isisredistribute.Consumer
		// redistReplayUnsub drops the replay subscription of the producer
		// Source OnStarted wired last, nil before it. OnStarted re-fires on an
		// SDK reconnect with a fresh Source, which replaces the old one.
		redistReplayUnsub func()
	)

	// ensureInitialized performs one-time runtime setup after Stage 1 succeeds
	// (guarded against Stage 2 configure redelivery).
	ensureInitialized := func() *engine {
		initMu.Lock()
		defer initMu.Unlock()
		if initialized {
			return eng
		}
		initialized = true
		// Ship SPF routes to the engine over RPC when IS-IS runs FORKED
		// (locrib.Default() is nil in a subprocess). No-op in-process. Set
		// before buildEngine constructs the SPF installers via initSPF.
		clearRouteInstall = setRouteInstallClient(ctx, p)
		// Raise and clear IS-IS's operating problems on the daemon's report bus
		// through p, which reaches the daemon whether IS-IS runs in it or
		// forked, behind the plugin report queue (issues.go).
		issues = issuequeue.Start(p)
		issueQueue.Store(issues)

		eng = buildEngine()
		// Forward the metrics registry to the transport, which OWNS and
		// registers the ze_isis_frames_* / ze_isis_sockets_open series
		// (umbrella Metrics table, owner isis-3). isis-4 only wires the
		// registry through; the other ze_isis_* series are registered per-owner
		// by the runtime siblings. The adjacency series ze_isis_adjacencies_up
		// / ze_isis_adjacencies_total are owned and registered HERE (isis-5)
		// via eng.setMetrics.
		if reg := getMetricsRegistry(); reg != nil {
			eng.transport.SetMetrics(reg)
			eng.setMetrics(reg)
		}
		// Wire the session up/down event sink so circuits emit on the IS-IS
		// events namespace (isis-5). nil bus leaves a no-op sink.
		if eb := getEventBus(); eb != nil {
			eng.setEventSink(newEventSink(eb))
		}
		return eng
	}

	currentEngine := func() *engine {
		initMu.Lock()
		e := eng
		initMu.Unlock()
		return e
	}

	// Deferred after p.Close so engine teardown and issuequeue drain finish
	// before p closes; clears queued by circuits' teardown are still sent.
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
		e := eng
		q := issues
		clearRoute := clearRouteInstall
		initMu.Unlock()

		if e != nil {
			e.shutdown()
		}
		if q != nil {
			issueQueue.CompareAndSwap(q, nil)
			q.Stop()
		}
		if clearRoute != nil {
			clearRoute()
		}
	}()

	// One ConfigTx owns both protocol state and the compiled export chain. Its
	// installer MUST undo a failed runtime install before refusing it; if that
	// repair fails too, ErrRunningConfigLost keeps SDK compensation reachable.
	tx := sdk.NewConfigTx(runtimeConfig{}, parseRuntimeConfig, func(next runtimeConfig) error {
		e := ensureInitialized()
		cfgMu.Lock()
		previous := activeCfg
		live := started
		consumer := redistConsumer
		cfgMu.Unlock()
		next.export.install()
		if live {
			result := e.reconcile(next.cfg)
			if result.err != nil {
				previous.export.install()
				undo := e.reconcile(previous.cfg)
				if consumer != nil {
					consumer.Rejudge(context.Background())
				}
				if undo.err != nil {
					return runningConfigLost(result.err, undo.err)
				}
				return result.err
			}
		} else {
			// Configure stages the accepted value without opening a raw socket.
			e.setConfig(next.cfg)
		}
		cfgMu.Lock()
		activeCfg = next
		cfgMu.Unlock()
		if live {
			if consumer != nil {
				consumer.Rejudge(context.Background())
			}
		}
		return nil
	})
	tx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if err := tx.Configure(sections); err != nil {
			return err
		}
		ensureInitialized()
		return nil
	})

	p.SetEnvelope(true)
	p.OnEvent(func(jsonStr string) error {
		e := currentEngine()
		if e == nil {
			return nil
		}
		e.handleLocatorOriginEvent(jsonStr)
		return nil
	})
	p.OnBye(func(_ string) error {
		e := currentEngine()
		if e == nil {
			return nil
		}
		e.stopLocatorOrigin()
		return nil
	})
	p.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		e := currentEngine()
		if e == nil {
			return nil
		}
		return e.drain(drainCtx, input)
	})

	// OnStarted: open a circuit per enabled interface via the spec-isis-3
	// transport and launch the per-circuit workers (AC-1). A config with
	// no NET leaves the engine idle (like LDP with no lsr-id).
	p.OnStarted(func(_ context.Context) error {
		e := ensureInitialized()
		e.startBGPLS()
		e.startLocatorOrigin(p)
		// Redistribution consumer + producer wiring (isis-11), done BEFORE the idle
		// check so the `redistribute { destination isis { import ... } }` config has
		// a consumer to dispatch to even when the engine is idle. The SINGLE config
		// source "isis" is registered at init (registerISIS) so it validates without
		// the engine running; the redistevents PRODUCER is registered by importing
		// the events package (source.go does). The consumer writes imported routes
		// into the engine's LSPs (e implements LSPInjector). The producer Source
		// emits SPF route changes via the SPF Computer OnChange hook (IS-IS -> BGP).
		consumer := isisredistribute.NewConsumer(e)
		if reg := getMetricsRegistry(); reg != nil {
			consumer.SetMetrics(reg)
		}
		// Idempotent rewire: OnStarted can re-fire on an SDK reconnect, creating a
		// fresh engine instance. A plain RegisterConsumer would then fail with
		// ErrConsumerConflict and redistribution into IS-IS would silently stop for
		// the new instance. ReregisterConsumer replaces the stale consumer so the
		// new engine receives redistributed routes (isis-11).
		if replaced := configredist.ReregisterConsumer(consumer); replaced {
			log.Info("isis: rewired redistribution consumer for new engine instance")
		}
		source := isisredistribute.NewSource(getEventBus())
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

		cfgMu.Lock()
		redistConsumer = consumer
		started = true
		cfg := activeCfg.cfg
		cfgMu.Unlock()
		if !cfg.Present() {
			log.Warn("isis: no net configured, engine idle")
			e.publishLocatorOrigin()
			return nil
		}
		e.setConfig(cfg)
		if err := e.openCircuits(); err != nil {
			return fmt.Errorf("isis: opening circuits: %w", err)
		}
		e.publishLocatorOrigin()
		log.Info("isis: engine started",
			"system-id", cfg.SystemID.String(),
			"level", cfg.Level.String(),
			"circuits", e.transport.OpenCircuitCount())
		return nil
	})

	// OnExecuteCommand: dispatch the `show isis*` / `clear isis*` surface with
	// declared pipe operations (show_views.go). Each show command returns a
	// named JSON object envelope; the clear actions mutate runtime state and
	// return a status payload. No word typed after a command reaches here: no
	// IS-IS command declares a leaf, and the daemon judges the words before
	// it asks this process (executeCommand).
	p.OnExecuteCommand(func(_, cmd string, _ []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		e := currentEngine()
		if e == nil {
			return rpc.StatusError, "", opererr.New("IS-IS engine not started",
				"The IS-IS plugin has not completed startup configuration yet.", "ze show status")
		}
		return e.executeCommand(cmd, pipes)
	})

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot, policy.RootName},
		VerifyBudget: 1,
		ApplyBudget:  1,
		DrainBudget:  isisDrainBudgetSeconds,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        isisSends(),
		Receives:     isisReceives(),
	})
	if err != nil {
		log.Error("isis engine failed", "error", err)
		return 1
	}

	return 0
}

// clearResult is the status payload a `clear isis <action>` returns: the action
// performed and how many records it affected (adjacencies dropped; 0 for a
// counter reset). Flat value, JSON-tagged so the pipe machinery and the web
// disconnect action read it uniformly (spec-isis-13 AC-8).
type clearResult struct {
	Action  string `json:"action"`
	Cleared int    `json:"cleared"`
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
			Name:      cmdShowISIS,
			ShortHelp: "Show IS-IS speaker overview and status",
			Description: "Shows IS-IS speaker identity, configured NETs, level, metric style, " +
				"overload state, and counts of circuits, adjacencies, LSPs, routes, and SPF runs. " +
				"Use | status or | summary for compact views.",
			Shape: shapeDoc,
			Columns: []string{
				"configured", colSystemID, "hostname", colLevel, "metric-style",
				"overload", "draining", keyInterfacesTotal, keyInterfacesActive,
				"adjacencies-total", keyAdjacenciesUp, keyLSPsL1, keyLSPsL2,
				keyRoutesIPv4, keyRoutesIPv6, "spf-runs", "nets",
				"lsp-lifetime", "lsp-refresh-interval",
			},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowISIS, Summary: "Show IS-IS speaker overview"},
				{Command: cmdShowISIS + " | status", Summary: "Show IS-IS operational health"},
				{Command: cmdShowISIS + " | summary", Summary: "Show compact IS-IS totals"},
			},
		},
		{
			Name:      cmdShowNeighbor,
			ShortHelp: "Show IS-IS adjacencies",
			Description: "Lists IS-IS neighbor adjacencies across all live circuits wrapped in " +
				"a neighbors array. Use | status or | summary for adjacency rollups.",
			Shape: shapeTab,
			Columns: []string{
				colSystemID, colInterface, colLevel, "state",
				colIPv4, colIPv6, "hold-time", "hold-expiry-unix",
			},
			AddressFields: []string{colIPv4, colIPv6},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowNeighbor, Summary: "Show all IS-IS neighbor adjacencies"},
				{Command: cmdShowNeighbor + " | status", Summary: "Show neighbor health rollups and rows"},
				{Command: cmdShowNeighbor + " | summary", Summary: "Show neighbor counts"},
			},
		},
		{
			Name:      cmdShowDatabase,
			ShortHelp: "Show the IS-IS link-state database",
			Description: "Lists Level-1 and Level-2 LSP headers wrapped in an lsps array. " +
				"Use | depth 2 or | recursive to lazily decode and expand each LSP's TLVs.",
			Shape: shapeTab,
			Columns: []string{
				"lsp-id", colLevel, "sequence", "lifetime", "checksum", "overload", "own",
			},
			// The retired `show isis database detail`, refused by the
			// dispatcher with this why and the pipe form that replaced it.
			RetiredSpellings: []rpc.RetiredSpellingDecl{
				{Pattern: retiredWordDetail, Why: whyRetiredDatabaseDetail, Replacement: cmdShowDatabase + " | " + pipeOpDepth + " 2"},
			},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowDatabase, Summary: "Show IS-IS link-state database headers"},
				{Command: cmdShowDatabase + " | depth 2", Summary: "Show IS-IS LSPs with decoded TLVs"},
				{Command: cmdShowDatabase + " | recursive", Summary: "Show full IS-IS LSPs and decoded TLVs"},
				{Command: cmdShowDatabase + " | summary", Summary: "Show LSDB counts by level and state"},
			},
		},
		{
			Name:      cmdShowRoute,
			ShortHelp: "Show IS-IS-computed routes",
			Description: "Lists IPv4 and IPv6 routes installed by IS-IS SPF wrapped in a routes array. " +
				"Narrow by address family with | limit family ipv4 or | limit family ipv6; " +
				"one word after the command is that family (show isis route ipv6).",
			Shape: shapeTab,
			// One word typed after the command is the value of `| limit family`.
			DefaultSelector: limitKeyFamily,
			Columns: []string{
				"prefix", limitKeyFamily, colLevel, "metric", "next-hops",
			},
			AddressFields: []string{colNextHop},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowRoute, Summary: "Show all IPv4 and IPv6 IS-IS routes"},
				{Command: cmdShowRoute + " | limit family ipv4", Summary: "Show IPv4 IS-IS routes"},
				{Command: cmdShowRoute + " | limit family ipv6", Summary: "Show IPv6 IS-IS routes"},
				{Command: cmdShowRoute + " | summary", Summary: "Show IS-IS route counts by family and level"},
			},
		},
		{
			Name:      cmdShowInterface,
			ShortHelp: "Show IS-IS-enabled circuits",
			Description: "Lists configured IS-IS interfaces with level, circuit type, metric, timers, " +
				"passive flag, and Up adjacency count wrapped in an interfaces array.",
			Shape: shapeTab,
			Columns: []string{
				"name", colLevel, "circuit-type", "metric",
				keyAdjacenciesUp, "passive", "hello-interval", "hold-multiplier",
			},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowInterface, Summary: "Show all IS-IS-enabled circuits"},
				{Command: cmdShowInterface + " | summary", Summary: "Show IS-IS circuit totals"},
			},
		},
		{
			Name:      cmdShowHostname,
			ShortHelp: "Show the IS-IS dynamic-hostname mapping (RFC 5301)",
			Description: "Maps each System ID to the dynamic hostname advertised in TLV 137 " +
				"wrapped in a hostnames array.",
			Shape:   shapeTab,
			Columns: []string{colSystemID, "hostname", colLevel},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowHostname, Summary: "Show System ID to hostname mappings"},
				{Command: cmdShowHostname + " | summary", Summary: "Show dynamic hostname counts"},
			},
		},
		{
			Name:      cmdShowSPFLog,
			ShortHelp: "Show recent IS-IS SPF runs",
			Description: "Lists the bounded history of recent IS-IS SPF computations newest-first " +
				"wrapped in an entries array.",
			Shape:   shapeTab,
			Columns: []string{"time-unix", colLevel, "trigger", "nodes", "duration-seconds"},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowSPFLog, Summary: "Show recent IS-IS SPF runs"},
				{Command: cmdShowSPFLog + " | summary", Summary: "Show SPF run totals by level"},
			},
		},
		{Name: cmdClearAdjacency, ShortHelp: "Tear down every IS-IS adjacency so neighbors re-form"},
		{Name: cmdClearCounters, ShortHelp: "Reset IS-IS observational counters and the SPF log"},
	}
}

// pipeDecls declares the pipe operations the IS-IS plugin owns on its `show isis*`
// commands (pkg/plugin/rpc/types.go, PipeDecl).
//
// It has two readers and MUST stay one function, the same rule commandDecls
// carries. init() puts it on the registry.Registration and the runner sends it
// in Stage 1 registration.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowISIS,
			Name:        pipeOpStatus,
			Description: "Show IS-IS health and operational status",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowISIS,
			Name:        pipeOpSummary,
			Description: "Show compact IS-IS overview and totals",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowNeighbor,
			Name:        pipeOpStatus,
			Description: "Show IS-IS neighbor health rollups and rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowNeighbor,
			Name:        pipeOpSummary,
			Description: "Show IS-IS neighbor counts by level and state",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowDatabase,
			Name:        pipeOpStatus,
			Description: "Show LSDB health rollups and LSP rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowDatabase,
			Name:        pipeOpSummary,
			Description: "Show compact LSDB counts by level and state",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowDatabase,
			Name:        pipeOpDepth,
			Description: "Expand LSP decoded TLVs at depth 2 or greater",
			Argument:    pipeArgCount,
		},
		{
			Command:     cmdShowDatabase,
			Name:        pipeOpRecursive,
			Description: "Expand all LSPs with decoded TLVs",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowRoute,
			Name:        pipeOpStatus,
			Description: "Show IS-IS route rollups and rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowRoute,
			Name:        pipeOpSummary,
			Description: "Show compact IS-IS route counts by family and level",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowRoute,
			Name:        pipeOpLimit,
			Description: "Narrow IS-IS routes by address family (ipv4 or ipv6)",
			Argument:    pipeArgText,
			Keys:        []string{limitKeyFamily},
			KeyValues:   []rpc.KeyValueDecl{{Key: limitKeyFamily, Kind: valueKindRouteFamily}},
		},
		{
			Command:     cmdShowInterface,
			Name:        pipeOpStatus,
			Description: "Show IS-IS circuit health rollups and rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowInterface,
			Name:        pipeOpSummary,
			Description: "Show compact IS-IS circuit counts",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowHostname,
			Name:        pipeOpStatus,
			Description: "Show dynamic hostname counts and rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowHostname,
			Name:        pipeOpSummary,
			Description: "Show compact dynamic hostname counts",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowSPFLog,
			Name:        pipeOpStatus,
			Description: "Show SPF run totals and log entries",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowSPFLog,
			Name:        pipeOpSummary,
			Description: "Show compact SPF run counts by level",
			Argument:    pipeArgNone,
		},
	}
}
