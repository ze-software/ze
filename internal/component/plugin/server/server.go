// Design: docs/architecture/api/process-protocol.md — plugin process management
// Detail: startup.go — 5-stage plugin startup protocol
// Detail: dispatch.go — command dispatch routing
// Detail: events.go — event delivery to plugins
// Detail: monitor.go — CLI monitor client management
// Detail: peer_ready.go — whether a filter holds its peers back, and the question to its plugin

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/ipc"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errFilterUpdateNoProcessManager = errors.New("filter-update: no process manager")

// errNoFilterProcess is the answer of filterProcessIn and runningFilterProcessIn
// when no process serves the reference prefix: no compiled-in plugin runs that
// registration and no foreign external program has that endpoint name. It is
// returned bare so a per-route lookup allocates nothing; a caller that reports
// it names the plugin.
var errNoFilterProcess = errors.New("unknown plugin")

// errStage1NoProcessManager refuses a Stage 1 declaration the server cannot
// judge against the other running blocks.
var errStage1NoProcessManager = errors.New("stage 1: no process manager to judge the filter declarations against")

// LogSubsystem is the plugin server's log subsystem: the `component` a log
// entry it wrote carries in `ze show log recent`, which is how a doctor row
// names the entries this package only logs.
const LogSubsystem = "plugin.server"

// logger is the plugin server subsystem logger (lazy initialization).
// Controlled by ze.log.plugin.server environment variable.
var logger = slogutil.LazyLogger(LogSubsystem)

// Default stall timeout for the plugin registration protocol.
//
// This is NOT a budget for how long a stage may take. It bounds how long the
// whole tier may go with NO plugin completing a stage: any completion restarts
// the window (see StartupCoordinator.WaitForStageProgress). A tier of 20+
// plugins on a loaded host takes far longer than this in total and must still
// start; only a genuinely wedged plugin should trip it.
//
// Override via ze.plugin.stage.timeout env var or per-plugin config timeout.
const defaultStageTimeout = 5 * time.Second

// Env var registration for stage stall timeout.
var _ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.stage.timeout", Type: "duration", Default: "5s", Description: "Plugin registration protocol: how long a startup stage may stall with no plugin making progress"})

// stageTimeoutFromEnv reads ze.plugin.stage.timeout and returns the parsed duration.
// Falls back to defaultStageTimeout on missing or invalid values.
func stageTimeoutFromEnv() time.Duration {
	return env.GetDuration("ze.plugin.stage.timeout", defaultStageTimeout)
}

// rpcParams is the standard params format for JSON RPC requests from socket clients.
// Handlers receive Args as positional arguments and Selector as the peer filter.
// Identity (Username) is never accepted from client JSON; it must be injected by
// the transport layer (SSH session, plugin process manager, TLS auth).
type rpcParams struct {
	Selector string   `json:"selector,omitempty"` // Peer selector (optional)
	Args     []string `json:"args,omitempty"`     // Command arguments (optional)
}

// Server manages API connections and command dispatch.
type Server struct {
	config            *ServerConfig
	pluginMetrics     pluginMetricSet  // metrics plugins publish over the protocol (dispatch_metrics.go)
	pluginReports     pluginReportRate // each plugin's report-issue raise bound (dispatch_report.go)
	committed         committedRecord  // the daemon's last committed config transaction (doctor_delivery.go)
	reactor           plugin.ReactorLifecycle
	dispatcher        *Dispatcher
	rpcDispatcher     *ipc.RPCDispatcher                            // Wire method dispatch for socket clients
	rpcHandlers       map[string]func(json.RawMessage) (any, error) // Lazily collected from registry
	rpcHandlersOnce   sync.Once
	commitManager     any
	procManager       atomic.Pointer[process.ProcessManager]
	filterRestoreView atomic.Pointer[filterRestoreView]
	filterRestore     atomic.Pointer[serverFilterRestore]
	stateWrites       stateWriteAdmission
	adHocOwners       sync.Map // private AAA lookup by generated SSH session name; visible only at StageRunning
	busConfig         atomic.Pointer[plugin.BusConfig]
	busConfigTree     atomic.Pointer[map[string]any] // in-flight reload tree while ApplyConfigDiff runs (delivery_graph.go)
	spawner           plugin.ProcessSpawner          // PluginManager for process lifecycle
	subscriptions     *SubscriptionManager           // API-driven event subscriptions (plugin processes)
	deliveryGraphMu   sync.Mutex                     // serializes DeliveryGraph read-modify-write refreshes and publishes (delivery_graph.go)
	deliveryGraph     atomic.Pointer[DeliveryGraph]  // compiled bus delivery index (delivery_graph.go)
	prevDeliveryGraph atomic.Pointer[DeliveryGraph]  // previous delivery graph retained for post-swap unbind delivery
	// roleGraphMu guards roleGraphs, the dissemination role graphs shared by
	// per-peer resolutions: [0] the live generation's, [1] the one it
	// replaced. Never held across a compile (dissemination.go, roleGraph).
	roleGraphMu sync.Mutex
	roleGraphs  [2]*sharedRoleGraph
	// One live notification worker per running endpoint connection. Stop cancels
	// and joins these independently of the post-startup deliveries on wg.
	filterPushMu      sync.Mutex
	filterPushWorkers map[string]*participantFilterWorker
	filterPushWG      sync.WaitGroup
	filterPushStopped bool

	engineSubscribers       *engineEventSubscribers // Engine-side stream subscribers (orchestrator etc.)
	monitors                *MonitorManager         // CLI monitor subscriptions
	quiescers               QuiescerRegistry        // Subsystem drains invoked by `request quiesce`
	stopHooks               stopHooks               // Work a command started that Stop ends (stop_hooks.go)
	acceptedExternalMu      sync.RWMutex            // Guards acceptedExternalTargets
	acceptedExternalTargets map[string]plugin.PluginConfig

	// Plugin registration protocol
	coordinator           *plugin.StartupCoordinator // Active tier coordinator (observed by tier startup tests)
	coordinatorMu         sync.Mutex                 // Protects coordinator reads/writes
	beforeStageTransition func()                     // Optional test gate before tier stageTransition
	registry              *plugin.PluginRegistry     // Command/capability registry
	capInjector           *plugin.CapabilityInjector // Capability injection for OPEN
	capabilityPublication capabilityPublication
	runtimeFamilies       map[string][]family.FamilyRegistration // dynamic families committed by each plugin
	runtimeFamiliesMu     sync.Mutex

	eventRing *EventRing // Global event history ring (diag-2)

	running             atomic.Bool
	lifecycleMu         sync.Mutex  // Serializes Start, final startup publication and terminal Stop admission.
	stopEntered         atomic.Bool // Reentrant Stop never waits for its own engine.
	drainBegan          atomic.Bool // Post-fence stop drain began; seals reload and startup-phase admission.
	releaseRuntimeSeams []func()    // Owned runtime lookups; Stop MUST release them. Guarded by lifecycleMu.
	stopping            atomic.Bool // Full teardown only; a drain still records real plugin exits.

	// loadedPlugins tracks all plugins loaded across startup phases. The name in
	// a key is the registration identity (plugin.PluginConfig.CompiledIdentity).
	loadedPlugins   map[instancekey.Key]bool
	loadedPluginsMu sync.Mutex // protects loadedPlugins

	// runningSelection holds the candidate plugin selection of the config this
	// server currently runs, initialized from ServerConfig.CandidateSelection
	// at boot and updated when a reload commits or rolls back.
	runningSelectionMu  sync.RWMutex
	runningSelection    []plugin.PluginConfig
	hasRunningSelection bool

	// advertisedClaims records every exclusive-role token the engine told a
	// plugin was claimed (Stage-2 configure), in its network instance, mapped to
	// the claimants it was derived from. Read back in signalStartupComplete to
	// prove each claimant actually reached Running -- see startup_claims.go.
	advertisedClaims   map[claimIn]map[instancekey.Key]bool
	advertisedClaimsMu sync.Mutex

	// busDeclaredSends records each live plugin's Stage 1 Sends declarations
	// so buildBusCatalog delivers compiled-in and runtime-declared external
	// sends together at Stage 2 configure (bus_catalog.go).
	busCatalogMu     sync.Mutex
	busDeclaredSends map[string][]rpc.MessageSendDecl

	startupDone              chan struct{} // closed when signalStartupComplete runs
	startupDoneOnce          sync.Once
	routingActivationStarted atomic.Bool                 // Replacements admitted after boot routing activation begins activate immediately.
	postStartupStarted       atomic.Bool                 // Replacements admitted during the initial fan-out owe the same callback.
	clk                      clock.Clock                 // Clock for routing activation stagger waits; guarded by lifecycleMu.
	routingStagger           time.Duration               // Start-to-start stagger between routing protocol activations; guarded by lifecycleMu.
	onManagementReady        func(context.Context) error // Stage 2 management callback (after interfaces, before routing); guarded by lifecycleMu.
	// postStartupHeld is true from HoldPostStartup until its release: the
	// daemon-wide fan-out and every single delivery wait for the owner that
	// starts after the plugins (poststartup.go).
	postStartupHeld atomic.Bool
	// postStartupOwed records that startup completed while the fan-out was
	// held, so the release makes it. Guarded by lifecycleMu.
	postStartupOwed bool
	// lastStopRecorded is true once this server wrote the last-stop record
	// (last_stop.go), so its own startup end does not delete it as a clean start.
	lastStopRecorded atomic.Bool
	// stopFailure retains the first fatal plugin cause and any resource cleanup
	// failures (recordStopFailure), nil while neither occurred. The daemon
	// exits 1 and prints it when it is set (StopFailure, cmd/ze/hub/main.go).
	stopFailure atomic.Pointer[opererr.Error]
	// stopCauseClaimed is won, once, by the first plugin failure that stops
	// the daemon (stopDaemonForPlugin), so a second plugin failing at the same
	// time overwrites neither the last-stop record nor the stop failure.
	stopCauseClaimed atomic.Bool
	startupErr       error // Outcome published before startupDone closes; nil for a successful live completion.
	// apiShares settles each boot plugin's share of the reactor's API
	// readiness count once (startup_api_count.go).
	apiShares apiShares
	// optionalLeftOut holds the boot plugins ze started without
	// (startup_optional.go). Only the boot startup goroutine writes it; the
	// boot phases read it, and a phase after boot reads it once startupDone
	// has closed.
	optionalLeftOut []optionalLeftOut
	// bootRouting holds, by network instance and plugin name, the boot plugins
	// that wait for their routing activation (routing_activate.go). Only the boot
	// startup goroutine uses it, and the boot pass empties it.
	bootRouting map[instancekey.Key]bootRoutingPlugin

	configLoader          ConfigLoader                        // Loads new config tree for ReloadFromDisk
	fullReload            FullReloadFunc                      // Runs hub-level reload for daemon-reload RPC
	rebootFunc            func()                              // Set by daemon; called on "daemon reboot" RPC
	shutdownFunc          func()                              // Set by daemon; reactor-independent daemon shutdown (used when no BGP reactor is present)
	daemonRestart         atomic.Pointer[func()]              // Installed by the daemon; one shared in-place restart action.
	restartPreparation    func(context.Context, string) error // Protected by lifecycleMu.
	acceptedStop          terminalStop                        // Protected by lifecycleMu.
	shutdownRequested     chan struct{}
	shutdownRequestedOnce sync.Once

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// drainCallers holds one drain caller per live plugin generation whose
	// registration declared a DrainBudget (drain.go). superviseProcess adds
	// and removes each entry; BeginDrain snapshots the set.
	drainMu      sync.Mutex
	drainCallers map[*process.Process]*drainCaller

	// doctorWorkers holds one doctor check worker per live plugin generation
	// whose registration declared DoctorChecks (doctor_worker.go).
	// superviseProcess adds and removes each entry; RunDoctorChecks looks up
	// the live worker for each plugin. doctorWorkersNotify is closed and reset
	// on every addDoctorWorker so a caller racing startup wakes promptly.
	doctorWorkersMu     sync.Mutex
	doctorWorkers       map[*process.Process]*doctorWorker
	doctorWorkersNotify chan struct{}

	txLock txLock // Transaction exclusion (one config transaction at a time)

	// appliedGen advances atomically whenever applied bus config, delivery
	// graph, reload acceptance, or rollback compensation settles. Read-only
	// inspection paths check appliedGen and reload state without acquiring
	// txLock, so polling reads never fail concurrent operator commits.
	appliedGen          atomic.Uint64
	readPreviewCompiles atomic.Uint64

	// reloadGen is the monotonic "reload processed" fence surfaced by
	// `show system reload | status`. Advanced by MarkReloadProcessed once a whole
	// reload sequence completes, applied or rejected. See reload_generation.go.
	reloadGen reloadGeneration

	// hungHandlers tracks timed-out builtin command handlers under a leaf lock,
	// and watchdogUnregs holds unregister callbacks for Server's liveness probes.
	hungHandlers        hungHandlerTracker
	txLockStallOverride atomic.Int64
	watchdogUnregs      []func()

	// Removal retains the callback and dependency lifetime across a refused
	// reload, until cleanup and committed-configuration recovery both finish.
	// unconfigureOnAccept tracks configured plugins with no live process whose
	// removal becomes final only when their reload acceptance scope is accepted.
	// heldDownOnReject holds, per scope, the configured-down plugins a reload
	// starts, so a rejected scope holds them down again (startup_optional.go).
	removalMu           sync.Mutex
	removals            map[*process.Process]*pluginRemoval
	unconfigureOnAccept map[*reloadAcceptance]map[string]struct{}
	heldDownOnReject    map[*reloadAcceptance]map[string]*heldDownPlugin
	// lateCleanups holds each replaced process whose runtime cleanup outlived
	// its restart's wait, until that cleanup has run (restart.go).
	lateCleanups lateCleanupRecord
	// openPolicyOwed holds each configured OPEN-policy validator whose
	// per-peer capability declarations remain injected while no running
	// generation answers validate-open (restart.go).
	openPolicyOwed openPolicyOwedRecord
	// filterDeclarations keeps the filters each plugin last declared, so a
	// plugin that stopped still says whether its peers wait (peer_ready.go).
	filterDeclarations filterDeclarationRecord
	// declarationStopHooks holds, per process, the func() that withdraws the
	// Stop hook its Stage 1 registered, until the process's registrations are
	// released (releasePluginRegistrations).
	declarationStopHooks sync.Map
	// declarationScope keeps what this server's plugins declare in the
	// process-wide command registries apart from what the same plugins of
	// another server in this process declare (declarationOwner, startup.go).
	declarationScope command.DeclarationScope
	// restartControllers reserves a name through replacement cleanup and startup.
	restartControllers restartControllerSet
	// capabilityRestore is the latest failed capability restore since the
	// last committed reload (doctor_reload_records.go).
	capabilityRestore capabilityRestoreRecord
	configureConfigs  map[*process.Process]configureConfig

	// Forked route-installing plugins (OSPF, IS-IS) insert into the engine's
	// Loc-RIBs, one per route table, via the route-install RPC. installedByPlugin
	// tracks each plugin's live routes (keyed by plugin name, each route by its
	// table) so a disconnect withdraws them (AC-8: no stale routes when a forked
	// plugin dies without withdrawing). A route is in one plugin's set at most:
	// the last installer's. Lazily initialized.
	//
	// routeApplyMu makes applying a batch and recording its owner one operation.
	// It is taken before routeMu.
	routeApplyMu      sync.Mutex
	routeMu           sync.Mutex
	installedByPlugin map[string]map[routeKey]struct{}
	routeMetricOnce   sync.Once
	routeInstallRPCs  metrics.CounterVec // ze_route_install_rpc_total{plugin,op,result}

	// Per-process in-flight runtime-inspect counter (runtime_inspect.go).
	// Protected by its own leaf mutex; entries are deleted when count reaches 0
	// so retired *process.Process pointers never leak.
	inspectMu       sync.Mutex
	inspectInFlight map[*process.Process]int

	// Per-process Stage 1 declared drift subsystems (drift.go).
	// Keyed by live *process.Process and pruned against ProcessManager so
	// stopped or restarted generations never leak or shadow live plugins.
	driftMu         sync.Mutex
	driftSubsystems map[*process.Process][]string
}

// wrapHandler adapts a Handler to an ipc.RPCHandler for the RPC dispatcher.
// Creates a CommandContext from the server state and extracts args from JSON params.
// The cliCommand and readOnly parameters enable authorization checks on the RPC path
// (same checks that Dispatch() applies on the text protocol path).
func (s *Server) wrapHandler(handler Handler, cliCommand string, readOnly bool) ipc.RPCHandler {
	return func(_ string, params json.RawMessage) (any, error) {
		ctx := &CommandContext{
			Server:         s,
			RequestContext: s.Context(),
			Peer:           "*",
			// Inject the reserved trusted internal identity (spec-fixit-authz-admin-
			// fallthrough O-4). Store.Authorize now fails closed on an empty username,
			// so without this every RPC method would be denied on a box with
			// authorization configured. The reserved prefix is un-typeable, so no
			// authenticated client can present it.
			Username: internalRPCIdentity,
			// Sender stays unset, and a command that puts a message on a peer's
			// wire is refused here by name (send_permission.go). An RPCHandler is
			// handed the method and the params and no caller identity, so this
			// path cannot say whether a process or an operator called it. Nothing
			// dispatches through s.rpcDispatcher today. Whoever wires it must
			// carry the caller down to here and state the sender.
		}

		var rpcParams rpcParams
		if len(params) > 0 {
			if err := json.Unmarshal(params, &rpcParams); err != nil {
				return nil, rpc.NewCodedError("invalid-params", fmt.Sprintf("invalid params: %v", err))
			}
		}

		if rpcParams.Selector != "" {
			ctx.Peer = rpcParams.Selector
		}
		// Username is NOT read from client params — identity must be injected
		// by the transport layer (see loader.go SSH wiring, dispatch.go plugin wiring).

		// Authorization check — same path as Dispatch() in command.go.
		if s.dispatcher != nil {
			if cmd := s.dispatcher.Lookup(cliCommand); cmd != nil && cmd.RequireExplicitAuthz {
				typedTokens := aaa.CanonicalCommandTokens(cmd.Name, rpcParams.Args, ctx.Peer)
				if !s.dispatcher.isAuthorizedExplicit(ctx, cmd.Name, typedTokens, readOnly) {
					auditInput := aaa.CanonicalCommand(cmd.Name, rpcParams.Args, ctx.Peer)
					s.dispatcher.recordCommandAuditOutcome(ctx, cmd.AuditAction, auditInput, audit.OutcomeDenied)
					return nil, rpc.NewCodedError("unauthorized", plugin.UnauthorizedMessage)
				}
			} else if !s.dispatcher.IsAuthorized(ctx, cliCommand, readOnly) {
				// The code stays "unauthorized" (wire contract); only the human
				// text carries the operator-facing wording.
				return nil, rpc.NewCodedError("unauthorized", plugin.UnauthorizedMessage)
			}
		}

		// Route R4: the params' tokens are judged as the model route judges
		// them (command.ValidateModelArgs: the tail judgment, then the leaves
		// the model declares for the command), with the selector the params
		// named bound as the dispatcher binds an inline one, and the handler
		// runs only on the judged tokens.
		var bound map[string]string
		if rpcParams.Selector != "" {
			bound = map[string]string{selectorLeaf: rpcParams.Selector}
		}
		validated, argErr := command.ValidateModelArgs(cliCommand, rpcParams.Args, bound)
		input := strings.Join(append([]string{cliCommand}, rpcParams.Args...), " ")
		// A flag is the client's, and the daemon reads none, so a flag-shaped
		// word is refused by name before the argument verdict, as Dispatch
		// refuses it (firstFlagToken, flagRefusal). The tail judgment keeps a
		// line that holds a flag the command does not declare as typed, and
		// leaves that flag to this refusal: without it, a word beside such a
		// flag would reach the handler unread. Keyword and rest-of-line values
		// are data, so only the tokens the validator left positional are read
		// once the arguments are judged.
		flagArgs := rpcParams.Args
		if argErr == nil {
			flagArgs = validated.PositionalTokens()
		}
		if flag := firstFlagToken(flagArgs); flag != "" {
			return nil, rpc.NewCodedError("invalid-params", flagRefusal(cliCommand, flag, input).Error())
		}
		if argErr != nil {
			return nil, rpc.NewCodedError("invalid-params", argErr.Error())
		}
		// A wire call answers once, as Dispatch does, so a streaming-only
		// command is refused here the same way.
		if refusal := streamingOnlyRefusal(cliCommand, input); refusal != nil {
			return nil, rpc.NewCodedError("streaming-only", refusal.Error())
		}

		// The operations the judgment staged (a view word, a default
		// selector's value) are this call's declared list, as Dispatch sets
		// the line's: a proxy handler forwards ctx.PipeOperations() to its
		// plugin (routeToProcess), so a list held only in validated would
		// reach the plugin as no narrowing at all.
		ctx.pipeOperations = validated.PipeOperations()
		resp, err := handler(ctx, validated)
		if err != nil {
			// The code stays command-not-available (wire contract); the text
			// is the refusal the CLI route gives the same command, which names
			// the plugin that serves it and how to run it.
			if errors.Is(err, ErrUnknownCommand) {
				return nil, rpc.NewCodedError("command-not-available", absentCommandRefusal(ctx, cliCommand, err).Error())
			}
			return nil, err
		}
		if resp == nil {
			return nil, nil
		}
		if resp.Status == plugin.StatusError {
			return nil, rpc.NewCodedError("handler-error", fmt.Sprintf("%v", resp.Data))
		}
		return resp.Data, nil
	}
}

// moduleSetKeeperName names, in the refusal of a publish that comes too late
// (yang.PublishExternalModules), what a Server keeps from the module set.
const moduleSetKeeperName = "the plugin server's command maps"

// NewServer creates a new API server.
//
// It reads the YANG module set once and keeps what it derives from it. In a
// process that publishes the modules of external plugins
// (yang.PublishExternalModules), it MUST be called after that publish.
func NewServer(config *ServerConfig, reactor plugin.ReactorLifecycle) (*Server, error) {
	s := &Server{
		config:            config,
		reactor:           reactor,
		dispatcher:        NewDispatcher(),
		rpcDispatcher:     ipc.NewRPCDispatcher(),
		subscriptions:     newSubscriptionManager(),
		engineSubscribers: newEngineEventSubscribers(),
		monitors:          NewMonitorManager(),
		registry:          plugin.NewPluginRegistry(),
		capInjector:       plugin.NewCapabilityInjector(),
		eventRing:         NewEventRing(defaultEventRingCapacity),
		startupDone:       make(chan struct{}),
		shutdownRequested: make(chan struct{}),
		loadedPlugins:     make(map[instancekey.Key]bool),
		runtimeFamilies:   make(map[string][]family.FamilyRegistration),
		clk:               clock.RealClock{},
		routingStagger:    transaction.DefaultRoutingStagger,
		declarationScope:  command.NewDeclarationScope(),
	}
	if config != nil && config.HasCandidateSelection {
		s.runningSelection = slices.Clone(config.CandidateSelection)
		s.hasRunningSelection = true
	}

	// Register the reactor's forward pool as a quiescer so `request quiesce`
	// drains queued routes to peer sockets (see quiesce.go).
	registerReactorQuiescer(s, reactor)
	// And the inbound half: what ze owes its plugins (see quiesce.go).
	registerPluginEventQuiescer(s)
	// Interactive command sessions end before Stop returns, after context
	// cancellation and plugin teardown hooks.
	if _, err := s.OnStop(s.dispatcher.sessions.Stop); err != nil {
		return nil, fmt.Errorf("interactive session stop hook: %w", err)
	}

	// Wire the plugin write-watchdog counter. When a write on a non-deadline
	// transport (SSH channel, io.Pipe) stalls past the watchdog window, the rpc
	// layer closes the connection (fail-fast) and invokes this hook. The hook
	// is a process-wide package global in rpc, so the last server with a
	// registry wins -- fine, since production runs a single plugin server.
	if config != nil && config.MetricsRegistry != nil {
		wd := config.MetricsRegistry.CounterVec(
			"ze_plugin_write_watchdog_total",
			"plugin RPC connections closed because a write stalled past the write-watchdog window",
			[]string{"transport"})
		rpc.SetWriteWatchdogHook(func(transport, _ string) {
			wd.With(transport).Inc()
		})
		setPluginPanicMetrics(config.MetricsRegistry)
		pluginipc.SetFilterMetrics(config.MetricsRegistry)
		SetBusSendRefusedMetrics(config.MetricsRegistry)
	}

	// Build WireMethod -> CLI path mapping from shared YANG loader. The maps
	// built here, and the argument definitions seeded below, are kept for the
	// server's life, so the server MUST be built after the process published
	// the modules of its external plugins: KeepsModuleSet makes a publish that
	// comes after this point a refusal, where it would leave these maps stale.
	yang.KeepsModuleSet(moduleSetKeeperName)
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG command tree: %w", err)
	}
	commands := yang.BuildCommandMetadata(schema)
	// Every dispatch route (command.ValidateModelArgs, the tail judgment)
	// judges a line against this same model: its argument definitions, its
	// modifier-group claims and its declared paths. Seeding all three here
	// spares the first plugin command a second load of the model, which
	// delayed it past the first BGP UPDATE it was sent to precede.
	yang.SeedCommandModel(commands)

	// Register core handlers (text dispatcher for plugin protocol),
	// including all YANG command aliases. Two builtins holding one command
	// name or one wire method is a collision, and the server refuses to serve
	// rather than let the later init() win in silence.
	if err := loadBuiltinsWithAliases(s.dispatcher, AllBuiltinRPCs(), commands.WireToPaths, commands.Descriptions, commands.Help, commands.ArgDefs, commands.Tree); err != nil {
		return nil, fmt.Errorf("builtin commands: %w", err)
	}

	// Register all builtin RPCs with wire method dispatcher (for socket clients)
	for _, reg := range AllBuiltinRPCs() {
		if reg.Handler == nil {
			continue // Skip editor-internal RPCs with nil handlers
		}
		cliPath := commands.WireToPath[reg.WireMethod] // YANG-derived CLI path for authz/errors
		if cliPath == "" {
			continue // Skip RPCs without YANG path (no authz possible)
		}
		if err := s.rpcDispatcher.Register(reg.WireMethod, s.wrapHandler(reg.Handler, cliPath, IsReadOnlyPath(cliPath) && !reg.NotReadOnly)); err != nil {
			return nil, fmt.Errorf("builtin wire methods: %w", err)
		}
	}

	return s, nil
}

// ConfigPath returns the path to the config file. Empty if not set.
func (s *Server) ConfigPath() string {
	if s.config == nil {
		return ""
	}
	return s.config.ConfigPath
}

// currentRunningSelection returns a copy of the running configuration's judged
// plugin selection and whether one has been recorded. Safe for concurrent use.
func (s *Server) currentRunningSelection() ([]plugin.PluginConfig, bool) {
	s.runningSelectionMu.RLock()
	defer s.runningSelectionMu.RUnlock()
	if !s.hasRunningSelection {
		return nil, false
	}
	return slices.Clone(s.runningSelection), true
}

// setRunningSelection records the judged plugin selection of the configuration
// this server now runs. Safe for concurrent use.
func (s *Server) setRunningSelection(selection []plugin.PluginConfig, hasSelection bool) {
	s.runningSelectionMu.Lock()
	if hasSelection {
		s.runningSelection = slices.Clone(selection)
		s.hasRunningSelection = true
	} else {
		s.runningSelection = nil
		s.hasRunningSelection = false
	}
	s.runningSelectionMu.Unlock()
}

// runningSelectionOrBoot returns the running configuration's judged plugin
// selection, falling back to ServerConfig.CandidateSelection or
// ServerConfig.Plugins only when no judged selection has been recorded (legacy
// unit tests that construct a Server without HasCandidateSelection).
// Safe for concurrent use.
func (s *Server) runningSelectionOrBoot() []plugin.PluginConfig {
	if sel, ok := s.currentRunningSelection(); ok {
		return sel
	}
	if s.config == nil {
		return nil
	}
	if s.config.HasCandidateSelection {
		return slices.Clone(s.config.CandidateSelection)
	}
	return slices.Clone(s.config.Plugins)
}

// hasConfiguredPlugin reports whether the config already holds, in the network
// instance of key, an endpoint whose compiled registration identity or endpoint
// name matches the name of key: one the operator wrote, or one dependency
// resolution added for it (plugin.PluginConfig.Implied; hasWrittenPlugin tells
// the two apart). A key that states no instance has no endpoint.
// Stage-1 dependency validation and the auto-loader both ask it before they
// start a plugin, so a false answer for a configured plugin would launch a
// duplicate process.
func (s *Server) hasConfiguredPlugin(key instancekey.Key) bool {
	if key.Validate() != nil {
		return false
	}
	if s.config == nil {
		return false
	}
	for _, p := range s.config.Plugins {
		if plugin.ConfigKey(&p).Scope() != key.Scope() {
			continue
		}
		if p.CompiledIdentity() == key.Name() {
			return true
		}
		if p.Name == key.Name() {
			return true
		}
	}
	return false
}

// markPluginLoaded records that a plugin was loaded in a startup phase.
// Used to prevent re-loading across phases. A key that states no instance marks
// nothing.
func (s *Server) markPluginLoaded(key instancekey.Key) {
	if key.Validate() != nil {
		return
	}
	s.loadedPluginsMu.Lock()
	s.loadedPlugins[key] = true
	s.loadedPluginsMu.Unlock()
}

// markPluginConfigLoaded records a compiled plugin's registration identity as
// loaded in the network instance of cfg. A foreign external program carries no
// compiled identity and is never recorded as a compiled plugin.
func (s *Server) markPluginConfigLoaded(cfg plugin.PluginConfig) {
	if id := cfg.CompiledIdentity(); id != "" {
		s.markPluginLoaded(plugin.KeyIn(plugin.ConfigKey(&cfg).Scope(), id))
	}
}

// unmarkPluginConfigLoaded clears the loaded mark for cfg's compiled
// registration identity when no remaining running process serves that
// registration, and clears any explicit endpoint-name mark when the endpoint
// is no longer running. It looks in the network instance of cfg alone.
func (s *Server) unmarkPluginConfigLoaded(cfg plugin.PluginConfig) {
	pm := s.procManager.Load()
	key := plugin.ConfigKey(&cfg)
	if id := cfg.CompiledIdentity(); id != "" {
		if pm == nil || len(pm.BlocksIn(key.Scope(), id)) == 0 {
			s.unmarkPluginLoaded(plugin.KeyIn(key.Scope(), id))
		}
	}
	if cfg.Name != "" && cfg.Name != cfg.CompiledIdentity() {
		if pm == nil || pm.Get(key) == nil {
			s.unmarkPluginLoaded(key)
		}
	}
}

// isPluginLoaded reports whether a compiled registration identity (or
// explicitly marked plugin name) is currently running in the process manager
// or was loaded in an earlier startup phase, in the network instance of key. An
// aliased compiled plugin satisfies checks for its compiled registration
// identity; a foreign external program sharing a compiled plugin's name does
// not. A key that states no instance is not loaded.
func (s *Server) isPluginLoaded(key instancekey.Key) bool {
	if key.Validate() != nil {
		return false
	}
	if pm := s.procManager.Load(); pm != nil {
		if len(pm.BlocksIn(key.Scope(), key.Name())) > 0 {
			return true
		}
	}
	s.loadedPluginsMu.Lock()
	loaded := s.loadedPlugins[key]
	s.loadedPluginsMu.Unlock()
	return loaded
}

// Context returns the server's context. Used by RPC handlers that need
// a cancellable context tied to the server's lifetime (e.g., coordinator reload).
func (s *Server) Context() context.Context {
	return s.ctx
}

// UpdateProtocolConfig sets protocol-specific auto-load configuration after the
// reactor has parsed settings. Called by the protocol plugin's RunEngine after
// creating the reactor, so that the family auto-load phase has the data.
func (s *Server) UpdateProtocolConfig(families []string) {
	s.config.ConfiguredFamilies = families
}

// ReactorAny returns the reactor as any, satisfying registry.PluginServerAccessor.
func (s *Server) ReactorAny() any {
	return s.reactor
}

// ReactorFor returns a named protocol reactor from the Coordinator, or nil.
// This allows plugins to access non-BGP reactors (e.g., OSPF, IS-IS) by name.
func (s *Server) ReactorFor(name string) any {
	if c, ok := s.reactor.(*plugin.Coordinator); ok {
		return c.Reactor(name)
	}
	return nil
}

func (s *Server) Reactor() plugin.ReactorLifecycle {
	// When the reactor is a Coordinator, return the underlying reactor adapter
	// (which implements both ReactorLifecycle and BGPReactor) so that type
	// assertions to BGPReactor succeed.
	if c, ok := s.reactor.(*plugin.Coordinator); ok {
		return c.FullReactor()
	}
	return s.reactor
}

// Dispatcher returns the command dispatcher.
func (s *Server) Dispatcher() *Dispatcher {
	return s.dispatcher
}

// getRPCHandlers returns the collected RPC handlers, lazily initializing on first call.
// This allows handlers registered after server creation (e.g., from bgp/server init())
// to be included.
func (s *Server) getRPCHandlers() map[string]func(json.RawMessage) (any, error) {
	s.rpcHandlersOnce.Do(func() {
		if s.rpcHandlers == nil {
			s.rpcHandlers = registry.CollectRPCHandlers()
		}
	})
	return s.rpcHandlers
}

// CommitManager returns the commit manager.
func (s *Server) CommitManager() any {
	return s.commitManager
}

// SetCommitManager sets the commit manager. Called by the BGP plugin during
// configuration to inject a CommitManager created with BGP-specific types.
// MUST be called before any RPC dispatch (i.e., during init-time registration).
// NOT safe for concurrent use with CommitManager().
func (s *Server) SetCommitManager(cm any) {
	s.commitManager = cm
}

// Subscriptions returns the subscription manager.
func (s *Server) Subscriptions() *SubscriptionManager {
	return s.subscriptions
}

// Monitors returns the monitor manager for CLI monitor sessions.
func (s *Server) Monitors() *MonitorManager {
	return s.monitors
}

// ProcessManager returns the process manager.
// Used by BGP hook implementations to iterate plugin processes.
func (s *Server) ProcessManager() *process.ProcessManager {
	return s.procManager.Load()
}

// SetProcessManagerForTest installs a process manager on s. Used by tests that wire
// process registrations without running the full startup coordinator.
func (s *Server) SetProcessManagerForTest(pm *process.ProcessManager) {
	s.procManager.Store(pm)
}

// EventRing returns the global event history ring for CLI queries.
func (s *Server) EventRing() *EventRing {
	return s.eventRing
}

// SetProcessSpawner sets the PluginManager as the process spawner.
// When set, runPluginPhase delegates process creation to the spawner
// instead of creating ProcessManager directly.
// Must be called before Start.
// If the spawner supports SetMetricsRegistry (e.g., PluginManager),
// the server's metrics registry is forwarded for plugin health metrics.
func (s *Server) SetProcessSpawner(sp plugin.ProcessSpawner) {
	s.spawner = sp
	// Thread metrics registry to the spawner if it supports it.
	if setter, ok := sp.(interface{ SetMetricsRegistry(metrics.Registry) }); ok && s.config.MetricsRegistry != nil {
		setter.SetMetricsRegistry(s.config.MetricsRegistry)
	}
}

// SetMetricsRegistry forwards a registry that becomes available after the
// server and its process spawner were created. BGP creates the registry during
// plugin configuration, after external processes have already been spawned.
func (s *Server) SetMetricsRegistry(reg metrics.Registry) {
	if s.config != nil {
		s.config.MetricsRegistry = reg
	}
	s.pluginMetrics.setRegistry(reg)
	if reg != nil {
		setPluginPanicMetrics(reg)
		pluginipc.SetFilterMetrics(reg)
		SetBusSendRefusedMetrics(reg)
	}
	if setter, ok := s.spawner.(interface{ SetMetricsRegistry(metrics.Registry) }); ok && reg != nil {
		setter.SetMetricsRegistry(reg)
	}
}

// filterProcessIn resolves the process serving filter references prefixed with
// pluginName: a compiled-in plugin running registration pluginName (under any
// endpoint alias or transport), or a foreign external program whose endpoint
// name is pluginName. An aliased compiled-in plugin is never matched by its
// endpoint alias. It answers errNoFilterProcess when neither exists. Used for
// Stage 1 declaration reads; runtime senders use runningFilterProcessIn instead.
func filterProcessIn(pm *process.ProcessManager, pluginName string) (*process.Process, error) {
	// A chain reference names the default instance until Phase 6 gives filters the pair.
	key := plugin.DefaultKey(pluginName)
	proc, err := pm.Serving(key.Scope(), pluginName)
	if err == nil {
		return proc, nil
	}
	if !errors.Is(err, process.ErrNoProcessServing) {
		return nil, err
	}
	if proc = pm.Get(key); proc != nil && proc.RegistrationName() == "" {
		return proc, nil
	}
	return nil, errNoFilterProcess
}

// runningFilterProcessIn is filterProcessIn restricted to processes at
// plugin.StageRunning so CallFilterUpdate never sends filter-update to a
// replacement still in its handshake. It answers errNoFilterProcess when no
// running process serves pluginName.
func runningFilterProcessIn(pm *process.ProcessManager, pluginName string) (*process.Process, error) {
	// A chain reference names the default instance until Phase 6 gives filters the pair.
	key := plugin.DefaultKey(pluginName)
	proc, err := pm.RunningServing(key.Scope(), pluginName)
	if err == nil {
		return proc, nil
	}
	if !errors.Is(err, process.ErrNoProcessServing) {
		return nil, err
	}
	if proc = pm.GetRunning(key); proc != nil && proc.RegistrationName() == "" {
		return proc, nil
	}
	return nil, errNoFilterProcess
}

// CallFilterUpdate judges route by a named plugin's filter, through the plugin's
// typed filter slot. pluginName is the reference's prefix, the registration
// name for a compiled-in plugin or the endpoint name for a foreign external
// program. The route goes through the slot when the
// plugin runs internal, and in its next filter-update batch otherwise (ipc
// PluginConn.CallFilter, D-12). A plugin whose slot is closed
// (stopped, crashed or respawning) answers an error naming it unavailable
// and wrapping rpc.ErrBridgeClosed, and the caller applies the filter's
// on-error (FR-11). Returns an error if the plugin is not found, still in its
// handshake, not yet told the OPENs it missed (process.OpenPolicyHeld), or not
// connected.
func (s *Server) CallFilterUpdate(ctx context.Context, pluginName string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	pm := s.procManager.Load()
	if pm == nil {
		return nil, errFilterUpdateNoProcessManager
	}
	proc, err := runningFilterProcessIn(pm, pluginName)
	if errors.Is(err, errNoFilterProcess) {
		return nil, fmt.Errorf("filter-update: %w %q", err, pluginName)
	}
	if err != nil {
		return nil, fmt.Errorf("filter-update: %w", err)
	}
	// An OPEN validator's filters judge by what the OPENs said. A replacement
	// answers as if its handshake still ran until it was told them.
	if proc.OpenPolicyHeld() {
		return nil, fmt.Errorf("filter-update: plugin %q is starting: it was not yet told the OPENs of the running sessions", pluginName)
	}
	conn := proc.Conn()
	if conn == nil {
		return nil, fmt.Errorf("filter-update: plugin %q not connected", pluginName)
	}
	out, err := conn.CallFilter(ctx, route)
	if errors.Is(err, rpc.ErrBridgeClosed) {
		return nil, fmt.Errorf("filter %s: plugin %q is unavailable (stopped, crashed or respawning): %w",
			route.Filter(), pluginName, err)
	}
	return out, err
}

// DoctorCheckPlugins returns the names and doctor check registrations of
// plugins currently at plugin.StageRunning.
func (s *Server) DoctorCheckPlugins() map[string][]plugin.DoctorCheckRegistration {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	result := make(map[string][]plugin.DoctorCheckRegistration)
	for _, proc := range pm.RunningProcesses() {
		reg := proc.Registration()
		if reg == nil || len(reg.DoctorChecks) == 0 {
			continue
		}
		checks := make([]plugin.DoctorCheckRegistration, len(reg.DoctorChecks))
		copy(checks, reg.DoctorChecks)
		result[proc.Name()] = checks
	}
	return result
}

// FilterOnError returns the declared on-error mode for a named filter.
// Returns rpc.OnErrorReject (fail-closed) if the plugin or filter is not found.
func (s *Server) FilterOnError(pluginName, filterName string) rpc.OnErrorPolicy {
	pm := s.procManager.Load()
	if pm == nil {
		return rpc.OnErrorReject
	}
	proc, err := filterProcessIn(pm, pluginName)
	// refuse-by-default: guards refuseAmbiguousRegistration -- an unknown plugin (errNoFilterProcess) fails closed, and Stage 1 refuses a second block, so no running chain meets two
	if err != nil {
		return rpc.OnErrorReject
	}
	reg := proc.Registration()
	if reg == nil {
		return rpc.OnErrorReject
	}
	f := findFilterRegistration(reg.Filters, filterName)
	if f != nil && f.OnError == rpc.OnErrorAccept {
		return rpc.OnErrorAccept
	}
	return rpc.OnErrorReject
}

// FilterReadsRaw answers whether the declaration serving filterName reads the
// raw UPDATE body (the rpc.FilterFieldRaw read). It answers false when no
// running plugin declares the filter; the caller that needs the declaration
// itself asks FilterDeclaration, which says so.
func (s *Server) FilterReadsRaw(pluginName, filterName string) bool {
	if f := s.filterRegistration(pluginName, filterName); f != nil {
		return f.Raw
	}
	// refuse-by-default: guards FilterDeclaration -- an undeclared filter fails its route there, so "not raw" lets that refusal run
	return false
}

// FilterReads answers what the declaration serving filterName reads: route
// field names of the policy vocabulary, and rpc.FilterFieldRaw for the raw
// UPDATE body. The reactor sends exactly those fields in filter-update
// (FilterUpdateInput.Fields). It answers nil when no running plugin declares
// the filter, and the call that follows then fails as an IPC error.
func (s *Server) FilterReads(pluginName, filterName string) []string {
	if f := s.filterRegistration(pluginName, filterName); f != nil {
		return f.Reads
	}
	return nil
}

// FilterDeclaration answers what the declaration serving filterName reads
// and sets, in vocabulary field names (rpc.FilterFieldRaw among the reads for
// the raw UPDATE body), and its on-error. ok is false when no running plugin
// declares the filter. A BGP chain holding in-process members reaches a
// plugin's filter through it (policychain.ExternalDeclaration).
func (s *Server) FilterDeclaration(pluginName, filterName string) (reads, sets []string, onError rpc.OnErrorPolicy, ok bool) {
	f := s.filterRegistration(pluginName, filterName)
	if f == nil {
		return nil, nil, rpc.OnErrorReject, false
	}
	onError = rpc.OnErrorReject
	if f.OnError == rpc.OnErrorAccept {
		onError = rpc.OnErrorAccept
	}
	return f.Reads, f.Sets, onError, true
}

// FilterReadvertise answers whether the declaration serving filterName opts
// into the stale readvertise rail (rpc.FilterDecl.Readvertise). ok is false
// when no running plugin declares the filter.
func (s *Server) FilterReadvertise(pluginName, filterName string) (readvertise, ok bool) {
	f := s.filterRegistration(pluginName, filterName)
	if f == nil {
		return false, false
	}
	return f.Readvertise, true
}

// FilterJudgesFinal answers whether the declaration serving filterName runs again
// over a body the export chain rewrote (rpc.FilterDecl.JudgesFinal). ok is false
// when no running plugin declares the filter.
func (s *Server) FilterJudgesFinal(pluginName, filterName string) (judgesFinal, ok bool) {
	f := s.filterRegistration(pluginName, filterName)
	if f == nil {
		return false, false
	}
	return f.JudgesFinal, true
}

// filterRegistration answers the declaration of a running plugin that serves
// filterName, nil when the plugin is not running or declares no such filter.
func (s *Server) filterRegistration(pluginName, filterName string) *plugin.FilterRegistration {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	proc, err := filterProcessIn(pm, pluginName)
	// refuse-by-default: guards refuseAmbiguousRegistration -- an unknown plugin (errNoFilterProcess) declares no filter, and Stage 1 refuses a second block, so no running chain meets two
	if err != nil {
		return nil
	}
	reg := proc.Registration()
	if reg == nil {
		return nil
	}
	return findFilterRegistration(reg.Filters, filterName)
}

// findFilterRegistration answers the filter that serves filterName: the one
// declaring it exactly, else the first whose name pattern covers it; nil when
// none does.
func findFilterRegistration(filters []plugin.FilterRegistration, filterName string) *plugin.FilterRegistration {
	var covering *plugin.FilterRegistration
	for i := range filters {
		f := &filters[i]
		if f.Pattern == nil && f.Name == filterName {
			return f
		}
		if covering == nil && f.Pattern != nil && f.Pattern.MatchString(filterName) {
			covering = f
		}
	}
	return covering
}

// declaredFilters answers the Stage 1 filter declarations of a running
// process (registry.RuntimeFilterDeclarations); false while the process has
// not declared.
func (s *Server) declaredFilters(process string) ([]registry.DeclaredFilter, bool) {
	pm := s.procManager.Load()
	if pm == nil {
		return nil, false
	}
	proc, err := filterProcessIn(pm, process)
	// refuse-by-default: guards refuseAmbiguousRegistration -- an unknown plugin (errNoFilterProcess) has not declared, and Stage 1 refuses a second block, so no running chain meets two
	if err != nil {
		return nil, false
	}
	reg := proc.Registration()
	if reg == nil {
		return nil, false
	}
	// An allocated registration is not an authoritative empty declaration.
	if !reg.Done {
		return nil, false
	}
	declared := make([]registry.DeclaredFilter, len(reg.Filters))
	for i := range reg.Filters {
		declared[i] = reg.Filters[i].DeclaredFilter
	}
	return declared, true
}

// refuseAmbiguousRegistration refuses at Stage 1 a process declaring filters
// or filter insertions while another block runs the same registration
// (`internal gr { use bgp-gr; }` beside `internal bgp-gr { }`). A chain
// reference and an inserted member name the plugin, never the block, so with
// two blocks no reference could say which one judges the route. A plugin that
// declares neither serves no reference, and its blocks are left alone.
func (s *Server) refuseAmbiguousRegistration(proc *process.Process, input *rpc.DeclareRegistrationInput) error {
	if len(input.Filters) == 0 && len(input.FilterInsertions) == 0 {
		return nil
	}
	pm := s.procManager.Load()
	if pm == nil {
		return errStage1NoProcessManager
	}
	regName := proc.RegistrationName()
	if regName == "" {
		return nil
	}
	blocks := pm.BlocksIn(proc.Key().Scope(), regName)
	if len(blocks) > 1 {
		return process.AmbiguousRegistration(regName, blocks)
	}
	return nil
}

// thirdPartyFilterInsertions answers the Stage 1 filter insertions of every
// running process that no compiled registration describes
// (registry.RuntimeFilterInsertions). A process whose config names a compiled
// registration, under its own name or an alias's `use`, is left out: config
// load reads that registration's insertions from registry.All() already, and
// counting them twice would insert the member twice. Sorted by process name,
// so the answer never depends on map order.
func (s *Server) thirdPartyFilterInsertions() []registry.ProcessFilterInsertions {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	var answer []registry.ProcessFilterInsertions
	for _, proc := range pm.AllProcesses() {
		reg := proc.Registration()
		if reg == nil {
			continue
		}
		if len(reg.FilterInsertions) == 0 {
			continue
		}
		if hasCompiledRegistration(proc.Config()) {
			continue
		}
		answer = append(answer, registry.ProcessFilterInsertions{
			Process:    proc.Name(),
			Insertions: slices.Clone(reg.FilterInsertions),
		})
	}
	slices.SortFunc(answer, func(a, b registry.ProcessFilterInsertions) int { return strings.Compare(a.Process, b.Process) })
	return answer
}

// loadedPluginNames answers the registry names of every process this server
// runs, configured or auto-loaded, under each name its config files it by
// (plugin.RegistryNames), sorted and unique (registry.LoadedPlugins).
func (s *Server) loadedPluginNames() []string {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	var names []string
	for _, proc := range pm.AllProcesses() {
		names = append(names, plugin.RegistryNames(proc.Config())...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// hasCompiledRegistration reports whether a compiled registration describes
// the process cfg configures, under any name it may be filed by.
func hasCompiledRegistration(cfg plugin.PluginConfig) bool {
	for _, name := range plugin.RegistryNames(cfg) {
		if registry.Lookup(name) != nil {
			return true
		}
	}
	return false
}

// Running returns true if the server is running.
func (s *Server) Running() bool {
	return s.running.Load()
}

// Start begins accepting connections.
func (s *Server) Start() error {
	return s.StartWithContext(context.Background())
}

// StartWithContext begins accepting connections with the given context.
// External access is via SSH; the plugin server handles only in-process dispatch.
func (s *Server) StartWithContext(ctx context.Context) error {
	s.lifecycleMu.Lock()
	if s.stopEntered.Load() {
		s.lifecycleMu.Unlock()
		return errServerStopped
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.running.Store(true)
	// The runtime doctor checks read plugin state through this publication
	// (doctor_snapshot.go); Stop withdraws it.
	publishDoctorSnapshot(s)
	publishPluginProfileServer(s)

	// Hold the door open for the reactor's initial-sync barrier, which asks
	// whether a process declared it reports `plugin session ready`. An external
	// plugin declares that at Stage 1 and appears in no compile-time registry,
	// so this server is the only thing that can answer for it
	// (declaresSessionReady, events.go).
	s.releaseRuntimeSeams = []func(){
		func() { withdrawPluginProfileServer(s) },
		registry.SetRuntimeSessionReady(s.declaresSessionReady),
		registry.SetRuntimeReplayFence(s.declaresReplayFence),
		// The replay fence asks the same alias question (registry.FencesLiveForwards).
		registry.SetRuntimeRegistryNames(s.processRegistryNames),
		// A config reload judges a chain naming an external filter against what
		// that plugin declared at Stage 1 (D-10).
		registry.SetRuntimeFilterDeclarations(s.declaredFilters),
		// Config load inserts the members a third-party plugin declared at
		// Stage 1, which no compiled registration carries
		// (spec-filter-wire-6-stage-filters A-12).
		registry.SetRuntimeFilterInsertions(s.thirdPartyFilterInsertions),
		// Config load places a compiled-in plugin's insertions only where this
		// daemon runs that plugin.
		registry.SetRuntimeLoadedPlugins(s.loadedPluginNames),
		// Dataplane drift checks fan out to running internal and forked plugins
		// over ze-plugin-callback:drift-check (drift.go).
		drift.RegisterRemoteCollector(s.collectPluginDrift),
		drift.RegisterRemoteLister(s.listPluginDriftSubsystems),
		s.clearPluginDriftSubsystems,
	}
	s.releaseRuntimeSeams = append(s.releaseRuntimeSeams, s.registerSupportModules()...)
	s.watchdogUnregs = s.registerWatchdogProbes()

	// Start plugin phases asynchronously (non-blocking)
	// Phase 1: Explicit plugins
	// Phase 2: Auto-load plugins for config paths (ConfigRoots matching)
	// Phase 3: Auto-load plugins for unclaimed families
	if s.hasStartupPlugins() {
		s.wg.Add(1)
		go s.runPluginStartup()
		s.lifecycleMu.Unlock()
		return nil
	}
	s.lifecycleMu.Unlock()
	// Stage 2 (management) runs even when no plugins are configured to start
	// (e.g., an SSH-only daemon with no interface or routing plugins).
	// refuse-by-default: guards WaitForStartupComplete -- a Stage 2 refusal is published as startupErr on WaitForStartupComplete, matching runPluginStartup
	if err := s.runManagementReady(s.ctx); err != nil {
		logger().Error("management plane startup failed", "error", err, "code", CodeDoctorPluginFatalStop)
		s.recordStartupFailure(fmt.Errorf("management plane startup failed: %w", err))
		s.signalStartupComplete()
		return nil
	}
	// No plugins to start -- signal immediately so WaitForStartupComplete
	// does not block. A standalone reactor arms the startupComplete channel
	// (SetAPIProcessCount) before starting this server, and without
	// runPluginStartup nothing would close it. Completion takes lifecycleMu
	// only for final publication; callbacks run without it and may call Stop.
	s.signalStartupComplete()

	return nil
}

func (s *Server) hasStartupPlugins() bool {
	if len(s.config.Plugins) > 0 {
		return true
	}
	if len(s.config.ConfiguredPaths) > 0 {
		return true
	}
	return len(s.config.ConfiguredFamilies) > 0
}

// replyContext carries a RESPONSE to a request the engine has already run. It
// is s.ctx with Stop cancellation removed because a reply and the next request
// are owed different things: reading the next request stops with the server,
// while an admitted reply must still be attempted.
//
// Daemon termination commands defer their lifecycle action until the response
// transport completes, but parent cancellation or another concurrent stop can
// still cancel s.ctx between handler completion and the write. Without this
// context split, writeAppended (pkg/plugin/rpc/conn.go) returns ctx.Err()
// without writing the response. The write remains bounded by
// defaultWriteDeadline, or by the socket error when the plugin is gone.
func (s *Server) replyContext() context.Context {
	return context.WithoutCancel(s.ctx)
}

// SignalShutdownRequested ends Wait for an accepted daemon stop. The caller
// MUST already have started the stop it owns (the reactor's, or the daemon's
// signal-based teardown): this only tells the daemon's wait loop to proceed to
// the ordered shutdown. The command handlers in system.go call it, and so does
// every transport that accepts a lifecycle command outside the dispatcher (the
// SSH exec `stop`, `restart` and `reboot`, cmd/ze/hub/service_ssh.go). A stop
// that skips it leaves the daemon running after it reported success. The hub
// also calls it when an operator's signal starts the stop (runYANGConfig), and
// BeginDrain calls it, so a closed shutdownRequested is the one fact that says
// the stop is under way (stopUnderWay). Safe for concurrent use; calls after
// the first do nothing.
func (s *Server) SignalShutdownRequested() {
	s.shutdownRequestedOnce.Do(func() {
		if s.shutdownRequested != nil {
			close(s.shutdownRequested)
		}
	})
}

// stopUnderWay reports whether the daemon's stop has begun: shutdownRequested
// is closed (SignalShutdownRequested). Once true (across the config fence, the
// stop drain, and teardown), a plugin that fails is an effect of the stop
// rather than its cause (stopDaemonForPlugin), applyFailurePolicy skips
// retiring ended generations, and restartPluginProcess refuses respawns with
// transaction.ErrRestartRefused wrapping process.ErrDaemonStopping. Already-
// admitted reloads still finish during the config fence until BeginDrain seals
// post-fence admission. Safe for concurrent use.
func (s *Server) stopUnderWay() bool {
	if s.shutdownRequested == nil {
		return false
	}
	select {
	case <-s.shutdownRequested:
		return true
	default:
		return false
	}
}

// TearingDown reports whether the whole-daemon teardown has begun: Stop has
// started closing every plugin, or the server context has ended. A plugin
// generation that ends from here ends because the daemon stops it, never
// because it failed or was removed, so its cleanup MUST NOT run the exit
// policy of a plugin that died (no bus:participant-exit, no route withdrawal).
// Narrower than IsStopping: across the config fence and the stop drain every
// plugin connection is still up, and a plugin that ends there ended on its own.
// Safe for concurrent use.
func (s *Server) TearingDown() bool {
	if s.stopping.Load() {
		return true
	}
	if s.ctx == nil {
		return false
	}
	return s.ctx.Err() != nil
}

// IsStopping reports whether the daemon has begun stopping (shutdown requested,
// Stop entered, teardown running, or the server context canceled). Event
// delivery paths check this before stopping a failed recipient so a failure
// during the stop drain or teardown ends nothing. Safe for concurrent use.
func (s *Server) IsStopping() bool {
	if s.stopUnderWay() {
		return true
	}
	if s.stopEntered.Load() {
		return true
	}
	if s.stopping.Load() {
		return true
	}
	if s.ctx == nil {
		return false
	}
	return s.ctx.Err() != nil
}

// StopFailure answers the operator error of the first fatal plugin cause and
// any resource cleanup failures, or nil when neither occurred. The daemon
// prints it and exits 1 when it is set (runYANGConfig, cmd/ze/hub/main.go),
// so a service manager and an operator's script can tell
// this stop from a clean one. Safe for concurrent use.
func (s *Server) StopFailure() *opererr.Error {
	return s.stopFailure.Load()
}

// Stop signals the server to stop and cleans up resources.
//
// An in-flight config transaction is stood down FIRST, and given a bounded
// moment to unwind (stopTransaction, reload.go). cleanup closes every plugin
// connection, and the transaction is still using them. Closed under it, the
// bridge reads each connection as a crashed plugin. That elects a rollback,
// which restarts plugins the next line is about to kill.
func (s *Server) Stop() {
	s.lifecycleMu.Lock()
	if s.stopEntered.Swap(true) {
		s.lifecycleMu.Unlock()
		return
	}
	releaseSeams := s.releaseRuntimeSeams
	s.releaseRuntimeSeams = nil
	watchdogUnregs := s.watchdogUnregs
	s.watchdogUnregs = nil
	s.lifecycleMu.Unlock()
	for _, unreg := range watchdogUnregs {
		if unreg != nil {
			unreg()
		}
	}
	for _, release := range releaseSeams {
		if release != nil {
			release()
		}
	}
	finishProcessLifetime := s.sealProcessAdmission()
	defer finishProcessLifetime()
	s.running.Store(false)
	withdrawDoctorSnapshot(s)
	s.stopTransaction(txShutdownGrace)
	s.stopping.Store(true)
	// Engine finalizers can still call their dependencies. Canceling the server
	// first also closes every provider's dispatch lifetime and process parent.
	s.cleanup()
	if s.cancel != nil {
		s.cancel()
	}
	s.stopParticipantFilterPushWorker()
	s.clearAcceptedExternalPlugins()
	// Work a command started under the server ends with it, and Stop waits.
	if err := s.stopHooks.run(); err != nil {
		s.recordStopFailure(opererr.Wrap(err,
			"the daemon could not finish resource cleanup",
			"daemon-owned resources can remain after this stop",
			"ze doctor"))
	}
}

// Wait reports an accepted explicit shutdown request after its response
// boundary, so the daemon can call Stop without closing the requesting
// connection too early. After direct Stop or parent cancellation, it drains
// runtime handlers. An empty runtime plugin set does not stop the server.
func (s *Server) Wait(ctx context.Context) error {
	var serverDone <-chan struct{}
	if s.ctx != nil {
		serverDone = s.ctx.Done()
	}
	if serverDone == nil && s.shutdownRequested == nil {
		return syncutil.WaitGroupWait(ctx, &s.wg)
	}
	if !s.running.Load() {
		return syncutil.WaitGroupWait(ctx, &s.wg)
	}
	select {
	case <-s.shutdownRequested:
		return nil
	default:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.shutdownRequested:
		return nil
	case <-serverDone:
		select {
		case <-s.shutdownRequested:
			return nil
		default:
		}
		return syncutil.WaitGroupWait(ctx, &s.wg)
	}
}

// cleanup stops processes.
func (s *Server) cleanup() {
	// Stop processes
	if pm := s.procManager.Load(); pm != nil {
		pm.StopByTier(shutdownPluginTiers(pm))
		if failure := pm.ShutdownOrderFailure(); failure != nil {
			s.recordStop(LastStopEntry{
				Reason: LastStopShutdownOrder, Detail: failure.Error(), Fix: failure.Fix(),
			})
		}
		// An engine that missed its shutdown grace may leave what it
		// installed behind; the next local `ze doctor` names it. That record
		// holds names until the reports name the instance (spec-vrf-4e-1, Phase 9).
		recordLateEngines(keyNames(pm.LateCleanups()))
	}
}

// encodeAlphaSerial converts a number to alpha serial by shifting digits.
// 0->a, 1->b, ..., 9->j. Example: 123 -> "bcd", 0 -> "a", 99 -> "jj".
// Used by PendingRequests for engine-initiated request serials.
func encodeAlphaSerial(n uint64) string {
	if n == 0 {
		return "a"
	}
	var result []byte
	for n > 0 {
		digit := n % 10
		result = append([]byte{byte('a' + digit)}, result...)
		n /= 10
	}
	return string(result)
}

// isAlphaSerial returns true if serial uses alpha encoding (a-j digits).
func isAlphaSerial(serial string) bool {
	if serial == "" {
		return false
	}
	for _, c := range serial {
		if c < 'a' || c > 'j' {
			return false
		}
	}
	return true
}

// GetPluginCapabilitiesForSelectors returns plugin-declared capabilities for one
// peer that several selectors can name, resolved in the order given: for each
// capability code the first selector that declares it wins, then the globals.
//
// Callers MUST prefer this over probing selectors one at a time. Every answer
// carries the global capabilities, so a caller that stops at the first non-empty
// result stops at the globals and never reaches its later selectors.
func (s *Server) GetPluginCapabilitiesForSelectors(selectors ...string) []plugin.InjectedCapability {
	if s.capInjector == nil {
		return nil
	}
	return s.capInjector.GetCapabilitiesForSelectors(selectors...)
}

// PluginsWithPerPeerOpenPolicy names the plugins that hold OPEN-validation policy for
// ONE peer, sorted and deduplicated. It returns nothing for a peer that no plugin
// singled out.
//
// A plugin holds policy for one peer when it declared a capability for that peer alone
// rather than for every peer: InjectedCapability.PeerAddr carries the selector it named,
// and is empty for a global declaration. It holds OPEN-validation policy when it also
// registered a validate-open callback, which Stage 1 records as
// PluginRegistration.WantsValidateOpen. Both conditions are needed: bgp-gr and
// bgp-softver declare per-peer capabilities and validate no OPEN, so a per-peer
// declaration alone does not make a plugin an OPEN validator.
//
// This producer reads BOTH live slots (pm.AllProcesses, intentionally never restricted
// to running-only processes) AND openPolicyOwed: when a configured OPEN-policy validator
// exits, fails a restart, or is mid-restart, releasePluginRegistrations and
// applyFailurePolicy keep its per-peer capability declarations injected and record its
// name in openPolicyOwed (RFC 9234 Sections 4.1 and 4.2). The record clears only when a
// replacement reaches StageRunning or an accepted reload removes the plugin.
//
// broadcastStampedValidateOpen (internal/component/bgp/server/validate.go) requires an
// answer from every name this returns, and refuses the OPEN fail-closed when one does
// not answer.
func (s *Server) PluginsWithPerPeerOpenPolicy(selectors ...string) []string {
	if s.capInjector == nil {
		return nil
	}

	validators := make(map[string]bool)
	if pm := s.ProcessManager(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			if reg := proc.Registration(); reg != nil && reg.WantsValidateOpen {
				validators[proc.Name()] = true
			}
		}
	}
	s.openPolicyOwed.addTo(validators)
	if len(validators) == 0 {
		return nil
	}

	var names []string
	for _, injected := range s.capInjector.GetCapabilitiesForSelectors(selectors...) {
		if injected.PeerAddr == "" {
			continue
		}
		if !validators[injected.Plugin] {
			continue
		}
		if slices.Contains(names, injected.Plugin) {
			continue
		}
		names = append(names, injected.Plugin)
	}
	slices.Sort(names)
	return names
}

// allPluginCapabilities returns all stored capabilities (global + all per-peer).
// Used by the restart handler to compute max restart-time for the GR marker.
func (s *Server) allPluginCapabilities() []plugin.InjectedCapability {
	if s.capInjector == nil {
		return nil
	}
	return s.capInjector.AllCapabilities()
}

// HeldConfigFamily resolves a configuration name across the gap between the
// early declaration and the provider's startup tier. A held name grants no
// codec. The post-startup rebuild always reads the live registrations.
func (s *Server) HeldConfigFamily(name string) (family.Family, bool) {
	pm := s.procManager.Load()
	if pm != nil && !s.startupComplete() {
		var declarations []rpc.FamilyDecl
		for _, proc := range pm.AllProcesses() {
			declarations = append(declarations, proc.HeldFamilyDeclarations()...)
		}
		if f, ok := registry.DeclaredFamily(name, declarations); ok {
			return f, true
		}
	}
	// The provider may have installed its family and retired its held copy
	// since the caller first looked in the live registry.
	return family.LookupFamily(name)
}

// GetDecodeFamilies returns all families that have decode plugins registered.
// Used by Session to auto-add Multiprotocol capabilities in OPEN.
// Plugins that can decode a family should advertise that family to peers.
func (s *Server) GetDecodeFamilies() []string {
	if s.registry == nil {
		return nil
	}
	return s.registry.GetDecodeFamilies()
}

// DecodeFamiliesForPlugins returns the decode families of the named plugins only.
// A peer offers what ITS attached processes decode, not what the process holds.
func (s *Server) DecodeFamiliesForPlugins(names []string) []string {
	if s.registry == nil {
		return nil
	}
	return s.registry.DecodeFamiliesForPlugins(names)
}
