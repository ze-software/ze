// Design: docs/architecture/api/process-protocol.md — 5-stage plugin startup protocol
// Design: docs/architecture/api/commands.md — a plugin declares a pipe alias or a pipe operation
// Overview: server.go — Server struct and lifecycle
// Detail: startup_autoload.go — auto-loading plugins for config paths, families, data planes, and dependencies
// Related: peer_ready.go — filterDeclarationRecord, which onRegistration writes
// Related: plugin_graph.go -- pluginGraph, the edges of the selected plugins by instance
// Detail: startup_failure.go — the error reported when a plugin never reaches StageRunning

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errNoProcessspawnerSetCallSetprocessspawner = errors.New("no ProcessSpawner set — call SetProcessSpawner before Start")
	errSpawnerDidNotProduceAValid               = errors.New("spawner did not produce a valid ProcessManager")
	errFamilyDeclarationMissingName             = errors.New("family declaration missing name")

	startupRegistrationMu sync.Mutex

	// stage1DisseminationValidateHook is an optional test observer invoked
	// immediately before each Stage 1 validateDisseminationForProcess run.
	stage1DisseminationValidateHook atomic.Pointer[func(*Server)]
)

// tierGraphSync deduplicates Stage 1 dissemination validation and the initial
// Stage 2 DeliveryGraph refresh across all plugins sharing one tier barrier.
// Safe for concurrent use by every handshake goroutine in the tier.
type tierGraphSync struct {
	procs           []*process.Process
	deferValidation bool
	validateOnce    sync.Once
	validateErr     error
	refreshOnce     sync.Once
}

// Family mode constants (mirrored from root registration.go — unexported, not cross-package accessible).
const (
	familyModeDecode = "decode"
	familyModeBoth   = "both"
)

// stageTransition handles coordinator stage completion and waiting.
// Returns true if transition succeeded, false if failed (caller should return true to stop processing).
// ctx bounds the wait: the server lifetime for ordinary startup, and the shared
// rollback deadline for a recovery startup inside reload compensation.
func (s *Server) stageTransition(ctx context.Context, coord *plugin.StartupCoordinator, proc *process.Process, pluginName string, completeStage, waitStage plugin.PluginStage) bool {
	if coord == nil {
		return true
	}
	if s.beforeStageTransition != nil {
		s.beforeStageTransition()
	}

	logger().Debug("server: stageTransition START", "plugin", pluginName, "complete", completeStage, "wait_for", waitStage)
	// Registration MUST record its accepted configure allowance before its
	// completion can open the next stage for another member of this tier.
	if completeStage == plugin.StageRegistration {
		if err := coord.DeclareConfigureBudget(proc.Index(), declaredConfigureBudget(proc.Registration())); err != nil {
			// A sibling failed the tier before this plugin declared: the plugin
			// meets the barrier's abort one step early, and takes the wait
			// failure's route below. The sibling's error is not this plugin's
			// cause, so only its own end is recorded, and the handshake records
			// the barrier abort otherwise. PluginFailed is not called: the tier
			// already holds its failure, and the coordinator keeps only the first.
			if errors.Is(err, plugin.ErrStartupTierFailed) {
				if proc.PluginEnded() {
					proc.SetStartupError(errStartupPluginEnded)
				}
				logger().Error("plugin startup ended because another plugin of its startup tier failed first; correct the failure this line names and reload",
					"plugin", pluginName, "error", err, "code", diagnostic.CodeDoctorPluginStopped)
				proc.Stop()
				return false
			}
			proc.SetStartupError(err)
			coord.PluginFailed(proc.Index(), err.Error())
			proc.Stop()
			return false
		}
	}
	logger().Debug("server: stageTransition calling StageComplete", "plugin", pluginName, "index", proc.Index())
	coord.StageComplete(proc.Index(), completeStage)
	logger().Debug("server: stageTransition StageComplete returned", "plugin", pluginName)

	// Use per-plugin timeout if configured, else env var, else default.
	// Priority: config > env > default.
	timeout := startupStageStall(coord, proc, completeStage, waitStage)

	// The timeout bounds a STALL, not the stage. It expires only when no
	// plugin in the tier completes a stage for that long.
	//
	// It used to be a flat wall-clock budget (stageStartTime + timeout) for
	// the whole stage, shared by every plugin in the tier. A tier is routinely
	// 20+ plugins (bgp plus every bgp-* plugin), and on a loaded host they all
	// slow down together: the shared budget expired while every plugin was
	// still handshaking normally, and the engine then stopped all of them
	// ("startup barrier aborted"), so a busy router dropped its own plugins.
	// Raising the constant only moves the load level at which that happens.
	//
	// Still bounded: progress events are finite (a plugin completes each stage
	// once; repeats are ignored), so a wedged tier trips the barrier within
	// `timeout` of the last progress, and ctx ends the wait on shutdown or at
	// the recovery deadline.
	err := coord.WaitForStageProgress(ctx, waitStage, timeout)

	if err != nil {
		// The wait watches no connection, so a plugin can have died inside it. The
		// Stop below closes the connection, which makes this the last moment its
		// end says anything about the plugin, and the first recorded cause stands
		// over the barrier abort the handshake reports next.
		if proc.PluginEnded() {
			proc.SetStartupError(errStartupPluginEnded)
		}
		logger().Error("stage stalled", "plugin", pluginName, "waiting_for", waitStage, "error", err)
		coord.PluginFailed(proc.Index(), fmt.Sprintf("stage timeout: %v", err))
		proc.Stop()
		return false
	}
	return true
}

// runPluginStartup handles three-phase plugin startup:
// Phase 1: Auto-load config-path plugins and their already-selected prerequisites.
// Phase 2: Start the remaining explicit plugins.
// Phase 3: Auto-load plugins for unclaimed families.
func (s *Server) runPluginStartup() {
	defer s.wg.Done()

	s.apiShares.expect(s.config.Plugins)

	// Phase 1: Auto-load plugins for config paths (e.g., bgp, interface, fib).
	// Config-path plugins run first because they establish infrastructure
	// (like the BGP reactor) that explicit and family plugins depend on.
	//
	// Every boot auto-load set resolves its hard dependencies before the first
	// plugin starts. A plugin whose Registration.Dependencies names a plugin
	// this build lacks never works, so boot refuses with the plugin, the
	// dependency and the build tag rather than starting it alone. Unclaimed
	// families start after the explicit plugins, so they are resolved here too:
	// a refusal found only in phase 3 would leave earlier phases' plugins running.
	autoLoadConfigPaths, err := s.getConfigPathPlugins()
	if err != nil {
		s.refuseBootAutoLoad("config path", err)
		return
	}
	if err := s.refuseUnresolvableDeferredAutoLoad(); err != nil {
		s.refuseBootAutoLoad("family", err)
		return
	}
	s.apiShares.expect(autoLoadConfigPaths)
	autoCount := len(autoLoadConfigPaths)
	// The endpoints dependency resolution added beside the written ones start
	// in the explicit phase, which records no reason, so they are recorded
	// here for `| implied`.
	s.recordImpliedEndpointReasons()
	configPhase, explicitPhase, err := startupSelectedPhases(autoLoadConfigPaths, s.config.Plugins)
	if err != nil {
		s.recordStartupFailure(fmt.Errorf("selected plugin startup ordering failed: %w", err))
		s.signalStartupComplete()
		return
	}
	// Partition boot plugins into Stage 1 (ApplyStageInterface + transitive
	// prerequisites), Stage 2 (management plane callback), and Stage 3
	// (remaining config-path and explicit plugins, then staggered routing
	// activation in signalStartupComplete).
	stage1Phase, stage3ConfigPhase, stage3ExplicitPhase := partitionBootStages(configPhase, explicitPhase)
	if len(configPhase) > 0 && s.reactor != nil {
		s.reactor.AddAPIProcessCount(autoCount)
	}
	if len(stage1Phase) > 0 {
		logger().Debug("starting stage 1 interface plugins", "count", len(stage1Phase))
		if err := s.runPluginPhase(stage1Phase); err != nil {
			logger().Error("stage 1 interface plugin startup failed", "error", err, "code", CodeDoctorPluginFatalStop)
			s.takeBackAPIShares(keysOfConfigs(autoLoadConfigPaths))
			s.recordStartupFailure(fmt.Errorf("stage 1 interface plugin startup failed: %w", err))
			s.signalStartupComplete()
			return
		}
	}

	// Stage 2: Management plane (AAA, SSH, management listeners) comes online
	// immediately after interfaces are up and strictly before Stage 3 (firewall,
	// remaining plugins, and routing protocols).
	if err := s.runManagementReady(s.ctx); err != nil {
		logger().Error("management plane startup failed", "error", err, "code", CodeDoctorPluginFatalStop)
		s.takeBackAPIShares(keysOfConfigs(autoLoadConfigPaths))
		s.recordStartupFailure(fmt.Errorf("management plane startup failed: %w", err))
		s.signalStartupComplete()
		return
	}

	// Stage 3: Remaining config-path plugins (policy, rib, fib, bfd, bgp,
	// firewall, routing protocols, etc.).
	if len(stage3ConfigPhase) > 0 {
		logger().Debug("auto-loading stage 3 config-path plugins",
			"count", len(stage3ConfigPhase))

		if err := s.runPluginPhase(stage3ConfigPhase); err != nil {
			logger().Error("auto-load config path plugin startup failed", "error", err)
			s.takeBackAPIShares(keysOfConfigs(autoLoadConfigPaths))
			s.recordStartupFailure(fmt.Errorf("config-path plugin startup failed: %w", err))
			s.signalStartupComplete()
			return
		}
	}

	// Stage 3 (continued): Remaining explicit plugins (from config bus { endpoint ... } section).
	// These run after config-path plugins so infrastructure is available.
	if len(stage3ExplicitPhase) > 0 {
		logger().Debug("starting explicit plugins", "count", len(stage3ExplicitPhase))
		if err := s.runPluginPhase(stage3ExplicitPhase); err != nil {
			logger().Error("explicit plugin startup failed", "error", err)
			s.recordStartupFailure(fmt.Errorf("explicit plugin startup failed: %w", err))
			s.signalStartupComplete()
			return
		}
	}

	// Phase 3: Auto-load plugins for unclaimed families
	// Now registry has families from explicit plugins - use family-based check
	autoLoadFamilies, err := s.getUnclaimedFamilyPlugins()
	if err != nil {
		s.refuseBootAutoLoad("family", err)
		return
	}
	if len(autoLoadFamilies) > 0 {
		s.apiShares.expect(autoLoadFamilies)
		logger().Debug("auto-loading plugins for unclaimed families",
			"count", len(autoLoadFamilies))

		if s.reactor != nil {
			s.reactor.AddAPIProcessCount(len(autoLoadFamilies))
		}

		if err := s.runPluginPhase(autoLoadFamilies); err != nil {
			logger().Error("auto-load family plugin startup failed", "error", err)
			s.takeBackAPIShares(keysOfConfigs(autoLoadFamilies))
			// A failed family phase records no startup failure: ze runs on.
			s.signalStartupComplete()
			s.reportOptionalStartupsLeftOut()
			return
		}
	}

	// An explicitly configured bus > hub > server listener must bind even when
	// no plugin phase spawned a process (for example a standalone hub with no
	// external endpoints or protocol plugins configured).
	if s.spawner != nil && s.config != nil && s.config.Hub != nil && len(s.config.Hub.Servers) > 0 {
		if err := s.spawner.SpawnMore(nil); err != nil {
			logger().Error("bus hub acceptor startup failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
			s.recordStartupFailure(fmt.Errorf("bus hub acceptor startup failed: %w", err))
			s.signalStartupComplete()
			return
		}
	}

	// Signal that all plugin phases are complete. The completion step can
	// still refuse the boot, so the plugins ze started without are reported
	// after it, once its result is published.
	s.signalStartupComplete()
	s.reportOptionalStartupsLeftOut()
}

// refuseBootAutoLoad ends startup because the auto-load set for trigger (the
// config path or a family) cannot resolve its dependencies. The error is the
// operator's message as ResolveDependencies wrote it, so it is the startup
// error unwrapped: for a missing hard dependency it already names the plugin,
// the dependency, the build tag and the fix.
func (s *Server) refuseBootAutoLoad(trigger string, err error) {
	logger().Error("boot auto-load refused: its plugin dependencies do not resolve",
		"trigger", trigger, "error", err)
	s.recordStartupFailure(err)
	s.signalStartupComplete()
}

// refuseStartupOnLoadedChain fails daemon startup when a plugin was refused at
// Stage 1 because a chain the loaded config holds names a filter its
// declaration does not cover or fit (registry.ErrLoadedChainRefused). The
// config cannot be applied as written, so ze does not start with it, whatever
// the plugin's failure policy: a reload refuses the same chain at config load
// (or, for a plugin the reload starts, through reloadChainRefusal), and
// startup refuses it here, where the reference is first judged.
//
// It records the first such refusal only, and only before startup completes:
// WaitForStartupComplete answers it, and cmd/ze/hub exits on it.
func (s *Server) refuseStartupOnLoadedChain(err error) {
	if !errors.Is(err, registry.ErrLoadedChainRefused) {
		return
	}
	s.recordStartupFailure(fmt.Errorf("%w; ze does not start with a config whose filter chain names a filter "+
		"its plugin refuses: correct the chain reference in the config, or the plugin's filter declaration, "+
		"then start ze again", err))
}

// selectedPluginGraph resolves registration edges (implementation names) to the
// keys of the selected processes (pluginGraph). Every alias of a prerequisite
// must finish before its consumers. Compiled plugins resolve via
// cfg.CompiledIdentity(), giving foreign external programs no compiled-in edges
// even beside a same-named internal implementation. The original execution
// configs are never rewritten.
//
// runsPerInstance says for each node whether its plugin runs once for each
// network instance.
func selectedPluginGraph(groups ...[]plugin.PluginConfig) map[instancekey.Key][]instancekey.Key {
	var nodes []graphNode
	for _, group := range groups {
		for _, cfg := range group {
			node := graphNode{key: plugin.ConfigKey(&cfg), implementation: cfg.Name}
			if cfg.IsCompiled() {
				if deps, ok := registry.StartupDepsOf(cfg.CompiledIdentity()); ok {
					node.implementation = deps.Name
					node.edges = &deps
				}
			}
			node.perInstance = runsPerInstance(node.implementation)
			nodes = append(nodes, node)
		}
	}
	return pluginGraph(nodes)
}

// startupSelectedPhases preserves the config-path-before-explicit contract
// except where an already-selected explicit prerequisite must run earlier.
// It never resolves dependencies or activates a plugin. All selected edges
// are checked together, so a cycle cannot hide across the two phase inputs.
func startupSelectedPhases(configPaths, explicit []plugin.PluginConfig) ([]plugin.PluginConfig, []plugin.PluginConfig, error) {
	graph := selectedPluginGraph(configPaths, explicit)
	if _, err := pluginTiers(graph); err != nil {
		return nil, nil, err
	}
	early := make(map[instancekey.Key]bool, len(configPaths))
	queue := make([]instancekey.Key, 0, len(graph))
	for _, key := range keysOfConfigs(configPaths) {
		early[key] = true
		queue = append(queue, key)
	}
	for len(queue) > 0 {
		dependencies := graph[queue[0]]
		queue = queue[1:]
		for _, dependency := range dependencies {
			if early[dependency] {
				continue
			}
			early[dependency] = true
			queue = append(queue, dependency)
		}
	}
	first := slices.Clone(configPaths)
	remaining := make([]plugin.PluginConfig, 0, len(explicit))
	for _, cfg := range explicit {
		if early[plugin.ConfigKey(&cfg)] {
			first = append(first, cfg)
		} else {
			remaining = append(remaining, cfg)
		}
	}
	return first, remaining, nil
}

// signalStartupComplete freezes registries for lock-free dispatch and
// notifies reactor that plugin startup is done. A terminal lifetime or an
// earlier recorded startup refusal observed before completion skips reactor
// readiness and post-startup fan-out, closing the completion channel with that
// error instead.
func (s *Server) signalStartupComplete() {
	defer s.finishStartupCompletion()
	if s.startupCompletionStopped() {
		return
	}
	if s.startupFailed() {
		return
	}

	// Pre-registration names belong only to the boot configuration pass. The
	// reactor's final rebuild must see the providers that actually registered.
	if pm := s.procManager.Load(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			proc.ReleaseHeldFamilies()
		}
	}

	// Freeze registries: all registrations are complete, no writers after this point.
	if s.dispatcher != nil {
		if sm := s.dispatcher.Subsystems(); sm != nil {
			sm.Freeze()
		}
		if cr := s.dispatcher.Registry(); cr != nil {
			cr.Freeze()
		}
	}

	// Every phase has settled and failed plugins are rolled back, so this is the
	// first point with complete knowledge of which plugins are running -- and it
	// is still before StartPeers. Check that every exclusive role advertised at
	// Stage 2 has a live claimant; a plugin that stood down for a claimant which
	// never came up would silently perform nothing (startup_claims.go).
	s.verifyAdvertisedClaims()
	if s.startupCompletionStopped() {
		return
	}

	// Compile the bus filter index from all Stage 1 declarations and BusConfig,
	// publishing every endpoint's command profile before any reactor post-startup
	// or OnAllPluginsReady handler runs.
	s.RefreshDeliveryGraph()

	// Signal reactor startup completion before routing activation and
	// post-startup fan-out. A reactor callback may refuse the loaded config
	// or stop the daemon; an earlier startup refusal already returned above.
	if s.reactor != nil {
		if err := s.reactor.SignalPluginStartupComplete(); err != nil {
			logger().Error("plugin startup: the reactor refused the loaded config after every plugin phase", "error", err)
			s.recordStartupFailure(err)
			return
		}
	}
	// The reactor callback can itself stop the daemon. It MUST run without
	// lifecycleMu held, and its return cannot turn that stop into a clean boot.
	if s.startupCompletionStopped() {
		return
	}

	// Activate deferred routing protocols in ascending (administrative distance,
	// plugin name) order with start-to-start stagger before post-startup fan-out.
	// A routing activation refusal (for example BGP filter-insertion refusal)
	// aborts startup cleanly so WaitForStartupComplete returns it and
	// post-startup callbacks never fire.
	s.routingActivationStarted.Store(true)
	activateCtx := s.ctx
	if activateCtx == nil {
		activateCtx = context.Background()
	}
	if err := s.activateBootRoutingPlugins(activateCtx); err != nil {
		logger().Error("plugin startup: routing protocol activation refused", "error", err, "code", CodeDoctorPluginFatalStop)
		s.recordStartupFailure(err)
		return
	}
	if s.startupCompletionStopped() {
		return
	}

	// Fan out the post-startup callback to every running plugin so that
	// OnAllPluginsReady handlers (e.g., bgp-rpki enabling the adj-rib-in
	// validation gate) can safely dispatch cross-plugin commands -- at this
	// point the dispatcher command registry is frozen and guaranteed to hold
	// every registered command from every startup phase, and peers are already
	// rebuilt and started. Best-effort.
	//
	// A command can be registered and still be unanswerable: an engine
	// subsystem registers its commands at init and serves them only once it has
	// started, which is after this function returns. The daemon therefore holds
	// this fan-out (HoldPostStartup) and releases it after its last subsystem
	// started. A server nobody holds has nothing to wait for and fans out here.
	//
	// Nothing that must be in place before the first peer-up may be decided
	// here: this fan-out runs after StartPeers. Such state is declared instead
	// and delivered on the Stage-2 configure callback -- see
	// sendPostStartupToAll's doc comment and startup_claims.go.
	if s.owePostStartup() {
		return
	}
	s.sendPostStartupToAll()
	if s.startupCompletionStopped() {
		return
	}
}

// finishStartupCompletion orders the historical startup result with Stop's
// terminal admission. The final recheck, last-stop settlement and channel close
// share lifecycleMu with refusal recording; no plugin or reactor callback runs
// under it.
// Success linearizes at the final lifetime check. Parent cancellation does not
// take lifecycleMu: one observed after that check does not rewrite the result.
// StartWithContext MUST release lifecycleMu before synchronous completion.
func (s *Server) finishStartupCompletion() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	defer s.startupDoneOnce.Do(func() { close(s.startupDone) })
	if s.startupCompletionStoppedLocked() {
		return
	}
	// A refusal records why ze does not start; a clean start clears the prior
	// stop. Stop cannot enter between this settlement and publishing the result.
	s.settleLastStop()
}

// recordStartupFailure keeps the first startup refusal admitted while live.
// Stop admission, refusal recording and final publication share lifecycleMu:
// a phase returning after Stop cannot displace the terminal startup outcome,
// and no late refusal changes an outcome startupDone already published.
func (s *Server) recordStartupFailure(err error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.startupCompletionStoppedLocked() {
		return
	}
	if s.startupErr != nil {
		return
	}
	s.startupErr = err
}

// startupCompletionStopped refuses further completion steps after publication
// or once the server lifetime is observed to have ended. The phase failure
// policy still decides whether an ordinary live plugin failure is fatal.
// Callbacks MUST run after this method releases lifecycleMu.
func (s *Server) startupCompletionStopped() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.startupCompletionStoppedLocked()
}

// startupFailed reports whether a startup refusal was already recorded before
// completion steps run. Callbacks MUST run after this method releases
// lifecycleMu.
func (s *Server) startupFailed() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.startupErr != nil
}

// startupCompletionStoppedLocked orders terminal result recording against Stop
// and final publication. The caller MUST hold lifecycleMu. An earlier live
// refusal survives Stop, and an already published result is never rewritten.
func (s *Server) startupCompletionStoppedLocked() bool {
	if s.startupComplete() {
		return true
	}
	if s.stopEntered.Load() {
		if s.startupErr == nil {
			s.startupErr = errServerStopped
		}
		return true
	}
	if s.ctx == nil {
		return false
	}
	if err := context.Cause(s.ctx); err != nil {
		if s.startupErr == nil {
			s.startupErr = err
		}
		return true
	}
	return false
}

// WaitForStartupComplete blocks until all plugin startup phases are done.
// Returns a non-nil error if a config-path plugin failed during startup
// (e.g., invalid BGP config), the reactor refused the final configuration, Stop
// entered or parent cancellation was observed before final publication, or the
// caller's context expired. Success linearizes at the final lifetime check;
// parent cancellation after that check does not change the historical result.
func (s *Server) WaitForStartupComplete(ctx context.Context) error {
	select {
	case <-s.startupDone:
		return s.startupErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// startupComplete reports whether signalStartupComplete has run, without
// waiting for it. It answers false while any startup phase is still to come,
// which is what tells a caller that the once-per-daemon post-startup fan-out is
// still ahead of it (restartHandshake, restart.go). It also answers true while
// that fan-out is held (HoldPostStartup) and so still ahead: sendPostStartupTo
// makes no single delivery then, and the release reaches that plugin.
//
// A Server built without NewServer carries no channel, and a receive on a nil
// channel is never ready, so it answers false. That is the safe direction: the
// caller then leaves the delivery to the fan-out rather than making a second one.
func (s *Server) startupComplete() bool {
	select {
	case <-s.startupDone:
		return true
	default:
		return false
	}
}

// runPluginPhase starts a batch of plugins with tier-ordered handshake.
//
// All processes are started at once (single ProcessManager), but the 5-stage
// handshake is sequenced by dependency tiers. Tier 0 (no dependencies) completes
// fully — including command registration — before tier 1 begins, ensuring that
// dependent plugins can dispatch commands to their dependencies immediately.
//
// Async handlers (handleSingleProcessCommandsRPC) start only after ALL tiers
// complete, because they read from the same connections used during startup.
//
// It is the boot phases' entry (runPluginStartup), and the one place that
// declares a phase the boot start (configureConfig.initialBoot): a reload's
// auto-load and a recovery call runPluginPhaseWithin with it left false.
func (s *Server) runPluginPhase(plugins []plugin.PluginConfig) error {
	selected := s.currentConfigureConfig()
	selected.initialBoot = true
	return s.runPluginPhaseWithin(s.ctx, plugins, selected)
}

// runPluginPhaseWithin runs one startup phase whose handshakes end when ctx
// does. A recovery phase inside reload compensation passes the shared rollback
// context, so startup itself obeys that deadline rather than only checking it
// before blocking. An expired ctx fails the handshake through the ordinary
// failed-startup rollback. Once BeginDrain has sealed post-fence admission or
// Stop has entered, new phases are refused with transaction.ErrShutdown.
func (s *Server) runPluginPhaseWithin(ctx context.Context, plugins []plugin.PluginConfig, selected configureConfig) error {
	if len(plugins) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("plugin startup not begun: %w", err)
	}
	if s.stopEntered.Load() {
		return transaction.ErrShutdown
	}
	if s.drainBegan.Load() {
		return transaction.ErrShutdown
	}

	// A process of the plugin that a restart stopped and could not wait for
	// still owes its runtime cleanup, which removes what is keyed by the
	// plugin's name. A generation a reload's auto-load or a removal's
	// recovery starts now would lose its routes and hook state to it, so the
	// phase is refused as restartPluginProcess refuses a restart. The refusal
	// names the reload as the retry: a reload's auto-load or a removal's
	// recovery is the phase that names a plugin already started once, so a
	// reload is what starts it again.
	for i := range plugins {
		if s.cleanupOwed(plugin.ConfigKey(&plugins[i])) {
			return fmt.Errorf("plugin %s not started: %w; once that cleanup has finished, retry with: ze request reload",
				plugins[i].Name, errReplacedCleanupLate)
		}
	}

	schema, schemaErr := schemaForReload(ctx)
	if schemaErr != nil {
		return schemaErr
	}
	selected.schema = schema

	// Step (a): Spawn processes via PluginManager (ProcessSpawner).
	if s.spawner == nil {
		return errNoProcessspawnerSetCallSetprocessspawner
	}
	if err := s.spawner.SpawnMore(plugins); err != nil {
		// A spawner that refuses the phase for a plugin that did not start
		// before the config was parsed records that plugin down in its
		// process manager (Manager.takeDeclared). Published here, the record
		// reaches the doctor snapshot and the restart command the row names;
		// left unpublished, a phase refused before any other ran would leave
		// doctor answering that no plugin was started.
		if held, isManager := s.spawner.GetProcessManager().(*process.ProcessManager); isManager {
			if held != nil {
				s.procManager.Store(held)
			}
		}
		return err
	}
	pm, ok := s.spawner.GetProcessManager().(*process.ProcessManager)
	if !ok || pm == nil {
		return errSpawnerDidNotProduceAValid
	}
	s.procManager.Store(pm)
	allProcesses := make([]*process.Process, 0, len(plugins))
	for _, cfg := range plugins {
		if proc := pm.Get(plugin.ConfigKey(&cfg)); proc != nil {
			allProcesses = append(allProcesses, proc)
		}
	}
	// Peers start after the plugins of the first start only. A later phase can
	// start an OPEN validator while sessions are up.
	if !selected.initialBoot {
		for _, proc := range allProcesses {
			proc.HoldOpenPolicy()
		}
	}
	if err := s.bindConfigureConfig(allProcesses, selected); err != nil {
		return err
	}
	// Retain the exact scope through failed-startup rollback and failure policy.
	defer s.clearConfigureConfig(allProcesses)

	// Track loaded compiled plugins by registration identity so later phases
	// do not re-load them.
	for _, p := range plugins {
		s.markPluginConfigLoaded(p)
	}

	// Step (b): Compute dependency tiers from plugin configs.
	tiers, err := pluginTiers(selectedPluginGraph(plugins))
	if err != nil {
		logger().Error("tier computation failed", "error", err)
		pm.Stop()
		return err
	}

	logger().Debug("plugin startup tiers computed", "tiers", tierNames(tiers))

	var phaseErr error
	// At boot, a plugin only an optional dependency loads handshakes alone,
	// after its tier's required plugins, and ze starts without it when it
	// fails (startup_optional.go). dropped holds the registrations left out in
	// each instance, by this phase or an earlier one, so a later tier never starts a
	// plugin whose hard dependency is gone.
	optionalOnly := s.optionalOnlyStartups(plugins, selected)
	dropped := s.leftOutRegistrations()

	// Step (c): For each tier, create a coordinator and run the 5-stage handshake.
	for tierIdx, tier := range tiers {
		tierProcs := make([]*process.Process, 0, len(tier))
		for _, key := range tier {
			proc := pm.Get(key)
			if proc == nil {
				logger().Error("tier process not found in PM", "plugin", key.Name(), "tier", tierIdx,
					"code", diagnostic.CodeDoctorInternalDefect)
				raiseServerEvent(diagnostic.CodeDoctorInternalDefect, key.Name(), "tier process not found in PM")
				continue
			}
			tierProcs = append(tierProcs, proc)
		}

		if len(tierProcs) == 0 {
			continue
		}

		logger().Debug("starting tier handshake", "tier", tierIdx, "plugins", keyNames(tier))

		tierProcs, optionalProcs := splitOptionalStartups(tierProcs, optionalOnly)
		s.runTierHandshake(ctx, tierProcs)

		tierCause := tierFailureCause(tierProcs)
		for _, proc := range tierProcs {
			if proc.Stage() >= plugin.StageRunning {
				continue
			}
			err := startupFailureError(proc)
			phaseErr = preferDiagnosedError(phaseErr, err)
			logger().Error("plugin startup failed", "plugin", proc.Name(), "stage", proc.Stage(), "error", err)
			candidateReload := s.unconfigureFailedReloadStart(proc)
			if rollbackErr := s.rollbackStartupProcess(proc); rollbackErr != nil {
				phaseErr = errors.Join(phaseErr, rollbackErr)
			}
			// Recorded after the rollback, because the rollback removes the
			// process and a removal clears the record. A failed candidate reload
			// auto-load was never committed, so it leaves neither pm.configs nor
			// a stop record behind.
			if !candidateReload {
				recordStop(pm, proc.Key(), process.PluginStop{Cause: process.StopHandshakeFailed, Detail: err.Error()})
			}
			// A phase that fails leaves the daemon running without those
			// plugins, which is right for a plugin that said nothing about its
			// own failure and wrong for one that did (failure_policy.go).
			s.stopDaemonOnStartupFailure(ctx, proc, withTierCause(err, tierCause))
			s.refuseStartupOnLoadedChain(err)
		}
		if phaseErr != nil {
			break
		}

		// Nothing in a tier depends on a sibling, so an optional-only plugin
		// runs after the required ones under a coordinator of its own: its
		// failure aborts no sibling's barrier.
		for _, proc := range optionalProcs {
			if dep := droppedHardDependency(proc, dropped); dep != "" {
				cause := fmt.Errorf("plugin %s not started: the plugin it depends on, %s, did not start", proc.Name(), dep)
				phaseErr = errors.Join(phaseErr, s.dropOptionalStartup(ctx, pm, proc, cause))
				dropped[startupRegistrationKey(proc)] = true
				continue
			}
			s.runTierHandshake(ctx, []*process.Process{proc})
			if proc.Stage() >= plugin.StageRunning {
				continue
			}
			phaseErr = errors.Join(phaseErr, s.dropOptionalStartup(ctx, pm, proc, startupFailureError(proc)))
			dropped[startupRegistrationKey(proc)] = true
		}

		logger().Debug("tier handshake complete", "tier", tierIdx)
		if phaseErr != nil {
			break
		}
	}

	if phaseErr != nil {
		s.rollbackNonRunningStartupProcesses(pm, plugins)
	}

	s.coordinatorMu.Lock()
	s.coordinator = nil
	s.coordinatorMu.Unlock()

	// Step (d): Start async handlers only for processes that committed and
	// still hold their manager slot.
	for _, proc := range allProcesses {
		if proc.Stage() < plugin.StageRunning {
			continue
		}
		if pm.Get(proc.Key()) != proc {
			continue
		}
		pm.ClearStoppedForRunning(proc)
		s.clearOpenPolicyOwedForRunning(proc)
		// Recorded before the supervisor runs, so a plugin that ends at once is
		// still judged by the boot's routing activation.
		if selected.initialBoot {
			s.recordBootRouting(proc, optionalOnly[proc.Key()])
		}
		s.wg.Go(func() {
			s.superviseProcess(proc)
		})
	}

	// Runtime readers are now live on both transports. Ready work stays on the
	// owning startup goroutine and MUST join before this phase reports success.
	for _, proc := range allProcesses {
		if proc.Stage() < plugin.StageRunning {
			continue
		}
		if pm.Get(proc.Key()) != proc {
			continue
		}
		if err := s.runProcessGenerationReady(ctx, proc); err != nil {
			proc.SetStartupError(err)
			// The ready work is the last step of the plugin's start, and its
			// failure is recorded as a failed handshake, so an optional-only
			// plugin is left out here too.
			if optionalOnly[proc.Key()] {
				phaseErr = errors.Join(phaseErr, s.dropOptionalStartup(ctx, pm, proc, err))
				dropped[startupRegistrationKey(proc)] = true
				continue
			}
			candidateReload := s.unconfigureFailedReloadStart(proc)
			s.rollbackReplacement(proc)
			phaseErr = errors.Join(phaseErr, err)
			if candidateReload {
				unconfigurePlugin(pm, proc.Key())
				s.clearOpenPolicyOwed(proc.Name())
				s.unmarkPluginLoaded(proc.Key())
			} else {
				recordStop(pm, proc.Key(), process.PluginStop{Cause: process.StopHandshakeFailed, Detail: err.Error()})
			}
			s.stopDaemonOnStartupFailure(ctx, proc, err)
			s.refuseStartupOnLoadedChain(err)
		}
	}
	return errors.Join(phaseErr, s.dropOrphanedOptionalStartups(ctx, pm, allProcesses, optionalOnly, dropped))
}

// runTierHandshake runs the 5-stage handshake of procs under one startup
// coordinator, whose barrier holds them in step, and returns once every one
// has finished or failed. A process's outcome is its Stage. procs MUST have
// no dependency edge between them. Each handshake runs on a worker that ends
// with it, and the wait joins them all before the call returns.
func (s *Server) runTierHandshake(ctx context.Context, procs []*process.Process) {
	if len(procs) == 0 {
		return
	}
	for i, proc := range procs {
		proc.SetIndex(i)
	}

	newCoord := plugin.NewStartupCoordinator(len(procs))
	newCoord.SetStartTime(time.Now())
	s.coordinatorMu.Lock()
	s.coordinator = newCoord
	s.coordinatorMu.Unlock()

	// Deduplicate Stage 1 dissemination validation and the initial Stage 2
	// DeliveryGraph refresh across all processes sharing this tier barrier.
	// Reload tiers keep per-plugin Stage 1 validation so a fatal-policy
	// sibling's attribution stays unchanged under reloadOwnsStartup.
	tier := &tierGraphSync{
		procs:           procs,
		deferValidation: len(procs) > 1 && !reloadOwnsStartup(ctx),
	}

	var procWg sync.WaitGroup
	for _, proc := range procs {
		procWg.Go(func() {
			s.handleProcessStartupWithinTier(ctx, proc, newCoord, tier)
		})
	}
	procWg.Wait()
}

func (s *Server) unmarkPluginLoaded(key instancekey.Key) {
	s.loadedPluginsMu.Lock()
	delete(s.loadedPlugins, key)
	s.loadedPluginsMu.Unlock()
	s.clearAutoLoadReason(key)
}

func (s *Server) rememberPluginFamilies(name string, regs []family.FamilyRegistration) {
	if len(regs) == 0 {
		return
	}
	s.runtimeFamiliesMu.Lock()
	if s.runtimeFamilies == nil {
		s.runtimeFamilies = make(map[string][]family.FamilyRegistration)
	}
	s.runtimeFamilies[name] = append(s.runtimeFamilies[name], regs...)
	s.runtimeFamiliesMu.Unlock()
}

func (s *Server) removePluginFamilies(name string) {
	s.runtimeFamiliesMu.Lock()
	regs := append([]family.FamilyRegistration(nil), s.runtimeFamilies[name]...)
	delete(s.runtimeFamilies, name)
	s.runtimeFamiliesMu.Unlock()
	family.UnregisterFamilyBatch(regs)
}

func (s *Server) rollbackNonRunningStartupProcesses(pm *process.ProcessManager, plugins []plugin.PluginConfig) {
	for _, cfg := range plugins {
		proc := pm.Get(plugin.ConfigKey(&cfg))
		if proc == nil {
			s.unmarkPluginConfigLoaded(cfg)
			continue
		}
		if proc.Stage() >= plugin.StageRunning {
			continue
		}
		logger().Error("plugin startup failed before tier handshake completed",
			"plugin", proc.Name(), "stage", proc.Stage())
		candidateReload := s.unconfigureFailedReloadStart(proc)
		if err := s.rollbackStartupProcess(proc); err != nil {
			logger().Error("plugin startup rollback failed", "plugin", proc.Name(), "error", err)
		}
		if !candidateReload {
			recordStop(pm, proc.Key(), process.PluginStop{Cause: process.StopHandshakeFailed,
				Detail: "the startup phase failed before its tier handshake completed; the log names the plugin that failed it"})
		}
	}
}

// handleProcessStartupRPC runs the shared 5-stage startup handshake for a
// tier-managed engine plugin. It initializes the process connection, then drives
// runStartupHandshake with an engineStartupSink that performs the full engine
// registration set and synchronizes the tier through the StartupCoordinator
// barrier. Startup completion is reported through proc.Stage() (set by the
// sink's Transition), not the returned error -- which is why the driver's error
// is only logged here and the outer runPluginPhase inspects the process stage.
func (s *Server) handleProcessStartupRPC(proc *process.Process) {
	s.coordinatorMu.Lock()
	coord := s.coordinator
	s.coordinatorMu.Unlock()
	s.handleProcessStartupRPCWithin(s.ctx, proc, coord)
}

// handleProcessStartupRPCWithin is handleProcessStartupRPC bounded by ctx: it
// binds the process's Configure scope, then runs handleProcessStartupWithin
// under ctx with coord as its explicit tier coordinator (nil for unbarriered
// handshakes). A restart passes its handshake bound (restartHandshake) and nil.
func (s *Server) handleProcessStartupRPCWithin(ctx context.Context, proc *process.Process, coord *plugin.StartupCoordinator) {
	scoped := []*process.Process{proc}
	selected := s.currentConfigureConfig()
	schema, err := schemaForReload(ctx)
	if err != nil {
		logger().Error("plugin Configure schema unavailable", "plugin", proc.Name(), "error", err,
			"code", diagnostic.CodeDoctorInternalDefect)
		return
	}
	selected.schema = schema
	if err := s.bindConfigureConfig(scoped, selected); err != nil {
		logger().Error("plugin Configure scope refused", "plugin", proc.Name(), "error", err)
		return
	}
	defer s.clearConfigureConfig(scoped)
	s.handleProcessStartupWithin(ctx, proc, coord)
}

// handleProcessStartupWithin is handleProcessStartupRPC bounded by ctx, which
// reaches every handshake read, send and barrier wait. coord is this
// handshake's tier coordinator, or nil for an unbarriered handshake.
func (s *Server) handleProcessStartupWithin(ctx context.Context, proc *process.Process, coord *plugin.StartupCoordinator) {
	s.handleProcessStartupWithinTier(ctx, proc, coord, nil)
}

// handleProcessStartupWithinTier drives one handshake within an optional tier
// graph-synchronization scope.
func (s *Server) handleProcessStartupWithinTier(ctx context.Context, proc *process.Process, coord *plugin.StartupCoordinator, tier *tierGraphSync) {
	proc.SetStage(plugin.StageRegistration)

	// Signal coordinator on early exit if startup didn't complete.
	// Without this, other plugins hang at WaitForStage until timeout.
	defer func() {
		if proc.Stage() < plugin.StageRunning && coord != nil {
			coord.PluginFailed(proc.Index(), "startup incomplete")
		}
	}()

	// Publish the connection to the tier that owns this handshake.
	//
	// Every failure path below records its cause on the process as well as
	// logging it: startup completion is reported through proc.Stage(), which
	// says WHERE the handshake stopped but never WHY, and runPluginPhase turns
	// that stage into the error the operator sees. Without the recording, the
	// cause died here (the handshake one at Debug level, below the default WARN)
	// and ze exited with an unactionable "failed during startup at stage Config".
	if err := proc.InitConns(); err != nil {
		logger().Error("rpc startup: init connections failed", "plugin", proc.Name(), "error", err)
		proc.SetStartupError(fmt.Errorf("init connections: %w", err))
		return
	}
	if proc.Conn() == nil {
		logger().Debug("rpc startup: no connection (startup failed?)", "plugin", proc.Name())
		proc.SetStartupError(errStartupConnClosed)
		return
	}

	handshakeSucceeded := false
	defer func() {
		if handshakeSucceeded {
			return
		}
		// The final barrier precedes the ready acknowledgement and
		// initialization join. A failed write or panic in onRunning or
		// joinStartupInitialization has not committed startup, even though
		// that barrier reached Running. Reset so failed-startup Stop/Wait
		// rollback and WaitRuntimeCleanup never stall waiting for a runtime
		// loop that never started.
		if proc.Stage() == plugin.StageRunning {
			proc.SetStage(plugin.StageReady)
		}
	}()
	if err := runStartupHandshake(ctx, &engineStartupSink{s: s, proc: proc, coord: coord, tier: tier, startup: ctx}); err != nil {
		logger().Debug("rpc startup: handshake ended before running", "plugin", proc.Name(), "error", err)
		proc.SetStartupError(err)
		return
	}
	handshakeSucceeded = true
}

// engineStartupSink adapts the engine Server to the shared startup driver. It
// performs the full set of engine-side registrations between stages and
// synchronizes concurrent plugins in a tier through its explicit
// StartupCoordinator barrier (a nil coordinator, as in ad-hoc and restart
// sessions, makes every Transition an immediate success without touching any
// concurrent tier coordinator).
type engineStartupSink struct {
	s     *Server
	proc  *process.Process
	coord *plugin.StartupCoordinator
	tier  *tierGraphSync
	// startup bounds the barrier waits, as the handshake's own context bounds
	// its reads. Nil means the server lifetime (see lifetime).
	startup context.Context
}

// lifetime answers the context the tier barrier waits under.
func (e *engineStartupSink) lifetime() context.Context {
	// refuse-by-default: guards stageTransition -- a sink built without a startup context belongs to the server lifetime
	if e.startup == nil {
		return e.s.ctx
	}
	return e.startup
}

func (e *engineStartupSink) conn() *plugipc.PluginConn { return e.proc.Conn() }

func (e *engineStartupSink) pluginName() string { return e.proc.Config().Name }

func (e *engineStartupSink) registrationName() string {
	if reg := e.proc.RegistrationName(); reg != "" {
		return reg
	}
	return e.proc.Name()
}

// replayResultVersion advertises typed update-route replay-result support when
// this engine serves update-route.
func (e *engineStartupSink) replayResultVersion() int {
	if e.s == nil {
		return 0
	}
	if lookupEngineOp(rpc.MethodUpdateRoute) == nil {
		return 0
	}
	return rpc.ReplayResultVersionV1
}

// missingDependency answers the first plugin of deps that is neither configured
// nor loaded where it serves the network instance of the plugin key
// (servingKey). perInstance is runsPerInstance, except in a test.
func (s *Server) missingDependency(key instancekey.Key, deps []string, perInstance func(string) bool) (string, bool) {
	for _, dep := range deps {
		serving := servingKey(key.Scope(), dep, perInstance)
		if s.hasConfiguredPlugin(serving) {
			continue
		}
		if !s.isPluginLoaded(serving) {
			return dep, true
		}
	}
	return "", false
}

// OnRegistration validates and applies the plugin's declare-registration:
// doctor-check and enricher declarations, cache-consumer state, dependency
// checks, the PluginRegistry row, declared runtime families (rolled back on
// conflict), and proxy enrichers. A returned error's text is the exact message
// the driver relays to the plugin; the failed process is torn down by
// rollbackStartupProcess after the tier handshake completes.
func (e *engineStartupSink) onRegistration(input *rpc.DeclareRegistrationInput) error {
	s, proc := e.s, e.proc

	// The sink-phase checks of the Stage 1 table run before conversion, in
	// table order, so a refused declaration stores nothing. Each entry carries
	// its reason, its wrap prefix and its log line (stage1_checks.go).
	if err := e.refuseSinkChecks(input); err != nil {
		return err
	}
	if err := proc.AdmitTerminalCleanup(input.ExitConfirmsCleanup); err != nil {
		return err
	}

	// Convert RPC input to engine registration type.
	reg := registrationFromRPC(input)
	reg.Name = proc.Config().Name
	joinConfigReads(reg, registryConfigReads(proc.Config()))
	proc.SetRegistration(reg)
	s.filterDeclarations.record(filterReferencePrefix(proc), reg.Filters)
	if !e.shouldDeferDisseminationValidation() {
		if err := s.runStage1DisseminationValidation(proc); err != nil {
			return fmt.Errorf("dissemination grants: %w", err)
		}
	}
	proc.SetCacheConsumer(input.CacheConsumer)
	if input.CacheConsumer && s.reactor != nil {
		s.reactor.RegisterCacheConsumer(proc.Name(), input.CacheConsumerUnordered)
	}

	// Validate declared dependencies against the plugins this daemon runs. A
	// dependency is met by a plugin the operator configured, or by one a
	// startup phase loaded: auto-load resolves a registry plugin's
	// dependencies (registry.ResolveDependencies) and starts them in the same
	// phase, which marks every member loaded before any Stage 1 begins
	// (runPluginPhaseWithin). An external program's dependency is resolved by
	// nobody, so the operator configures it or this refuses, with the
	// *registry.MissingDependencyError that names what to configure, or the
	// build tags when this build was compiled without the dependency.
	if dep, missing := s.missingDependency(proc.Key(), input.Dependencies, runsPerInstance); missing {
		logger().Error("rpc startup: dependency not configured", "plugin", proc.Name(), "dependency", dep)
		return registry.UnloadedDependencyError(proc.Config().Name, dep)
	}

	// Register the registry rows, then the pipe aliases, then the protocol
	// providers, then the answer shapes, then the command failures, then the
	// declared runtime families.
	// Each failure below unwinds what the ones above it wrote, in the reverse
	// order, so a refused declaration is invisible to later startup phases. A
	// failure in a LATER STAGE unwinds them through rollbackStartupProcess.
	owner := s.declarationOwner(reg.Name)
	startupRegistrationMu.Lock()
	if err := s.refuseStage1DependencyCycle(proc, reg); err != nil {
		startupRegistrationMu.Unlock()
		logger().Error("rpc startup: dependency cycle refused", "plugin", proc.Name(), "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return err
	}
	if err := s.registry.Register(reg); err != nil {
		startupRegistrationMu.Unlock()
		logger().Error("plugin registration conflict", "plugin", reg.Name, "error", err)
		return fmt.Errorf("registration conflict: %w", err)
	}
	if err := registerPluginPipes(owner, input.Pipes, input.Commands); err != nil {
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin pipe alias refused", "plugin", reg.Name, "error", err)
		return err
	}
	// The protocol providers join the registry after the pipes, so a refusal
	// the live registry gives (a second provider of one command and protocol,
	// a command not open to providers, a name the command already holds) is
	// the Stage 1 refusal, and every later failure takes them back.
	if err := registerPluginProtocolProviders(owner, input.ProtocolProviders); err != nil {
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin protocol provider refused", "plugin", reg.Name, "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("protocol provider refused: %s: %w", reg.Name, err)
	}
	if err := registerPluginShapes(owner, input.Commands); err != nil {
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin answer shape refused", "plugin", reg.Name, "error", err)
		return fmt.Errorf("answer shape refused: %s: %w", reg.Name, err)
	}
	if err := registerPluginFailures(owner, input.Commands); err != nil {
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin command failures refused", "plugin", reg.Name, "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("command failures refused: %s: %w", reg.Name, err)
	}
	if err := registerPluginExamples(owner, input.Commands); err != nil {
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin command examples refused", "plugin", reg.Name, "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("command examples refused: %s: %w", reg.Name, err)
	}
	if err := s.registerPluginInteractiveCommands(reg.Name, input.Commands); err != nil {
		command.UnregisterPluginExamples(owner)
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin interactive command refused", "plugin", reg.Name, "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("interactive command refused: %s: %w", reg.Name, err)
	}
	addedFamilies, err := registerPluginFamilies(input.Families)
	if err != nil {
		s.Sessions().UnregisterDynamicPluginInteractive(reg.Name)
		command.UnregisterPluginExamples(owner)
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin family registration conflict", "plugin", reg.Name, "error", err)
		return fmt.Errorf("family registration conflict: %w", err)
	}
	if err := s.registerDeclaredBusSends(reg.Name, input.Sends); err != nil {
		family.UnregisterFamilyBatch(addedFamilies)
		s.Sessions().UnregisterDynamicPluginInteractive(reg.Name)
		command.UnregisterPluginExamples(owner)
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin bus send registration refused", "plugin", reg.Name, "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("bus send registration: %w", err)
	}
	if err := s.registerPluginDriftSubsystems(proc, input.DriftSubsystems); err != nil {
		s.unregisterDeclaredBusSends(reg.Name)
		family.UnregisterFamilyBatch(addedFamilies)
		s.Sessions().UnregisterDynamicPluginInteractive(reg.Name)
		command.UnregisterPluginExamples(owner)
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		s.registry.Unregister(reg.Name)
		startupRegistrationMu.Unlock()
		logger().Error("plugin drift subsystem conflict", "plugin", reg.Name, "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("drift subsystem registration: %w", err)
	}
	s.rememberPluginFamilies(reg.Name, addedFamilies)
	proc.ReleaseHeldFamilies()
	startupRegistrationMu.Unlock()

	withdrawStopHook, stopErr := s.OnStop(func() error {
		startupRegistrationMu.Lock()
		defer startupRegistrationMu.Unlock()
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginProtocolProviders(owner)
		command.UnregisterPluginShapes(owner)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginFailures(owner)
		command.UnregisterPluginExamples(owner)
		s.Sessions().UnregisterDynamicPluginInteractive(reg.Name)
		return nil
	})
	// OnStop refuses only once the daemon's stop has begun, and then there is
	// no hook to withdraw.
	if stopErr == nil {
		s.declarationStopHooks.Store(proc, withdrawStopHook)
	}

	// Register proxy enrichers for declared show enrichers.
	if len(input.Enrichers) > 0 {
		registerProxyEnrichers(proc.Config().Name, input.Enrichers, proc.Conn())
	}
	// The roots an external plugin wants exist only in this declaration: keep
	// them for the doctor check that asks which config reaches a consumer.
	recordExternalConfigRoots(proc.Config(), reg.WantsConfigRoots)
	return nil
}

// DeliverConfig delivers the real config sections for the plugin's requested
// roots. A send failure is fatal to this plugin's startup (barrier signaled,
// process stopped) and aborts the driver. It stops ze itself only when the
// plugin REFUSED the configuration and its registration asked for that; see
// deliverConfigRPC and configRefusalIsFatal.
func (e *engineStartupSink) deliverConfig(ctx context.Context) error {
	return e.s.deliverConfigRPCWithRefresh(ctx, e.proc, e.coord, e.tier != nil)
}

// OnCapabilities converts and registers the plugin's declared capabilities into
// the capability injector, replacing any kept declarations from a previous
// generation of the same plugin atomically (so a restarted OPEN-policy
// validator replaces its predecessor's kept declarations without self-conflict
// and drops stale peer entries). A conflict with another plugin returns the
// exact plugin-facing message and leaves kept declarations untouched.
//
// Stage 3 records no answer shape. One answer has one encoding, so a command
// answer is a head, its records and a terminator whatever this plugin declared
// here (WriteRecordAnswer, pkg/plugin/rpc/answer_write.go).
func (e *engineStartupSink) onCapabilities(input *rpc.DeclareCapabilitiesInput) error {
	caps := capabilitiesFromRPC(input)
	caps.PluginName = e.proc.Config().Name
	e.proc.SetCapabilities(caps)
	if err := e.s.capInjector.ReplacePluginCapabilities(map[string]*plugin.PluginCapabilities{caps.PluginName: caps}); err != nil {
		logger().Error("plugin capability declaration refused", "plugin", caps.PluginName, "error", err,
			"code", diagnostic.CodeDoctorPluginStopped)
		return fmt.Errorf("declare-capabilities refused: %w", err)
	}
	e.s.publishCapabilities([]string{caps.PluginName})
	return nil
}

// DeliverRegistry shares the command registry with the plugin. The engine treats
// a share-registry send failure as non-fatal (logged inside deliverRegistryRPC);
// startup continues to the Ready stage, so this never aborts the driver.
func (e *engineStartupSink) deliverRegistry(ctx context.Context) error {
	e.s.deliverRegistryRPC(ctx, e.proc)
	return nil
}

// OnReady registers startup subscriptions, wires bridge dispatch, and registers
// the plugin's commands with the dispatcher -- all before the Ready->Running
// barrier so every command is visible when the barrier releases.
func (e *engineStartupSink) onReady(input *rpc.ReadyInput) error {
	s, proc := e.s, e.proc

	// Registering subscriptions here (before SignalAPIReady) ensures the plugin
	// receives events from the very first route send -- no race with the reactor.
	if s.subscriptions != nil {
		var receives []rpc.MessageReceiveDecl
		if reg := proc.Registration(); reg != nil {
			receives = reg.Receives
			if reg.WantsValidateOpen {
				ns := s.DeliveryGraph().namespace
				if ns == "" && events.IsValidNamespace("bgp") {
					ns = "bgp"
				}
				if ns != "" {
					stateMsg := ns + ":state"
					if !slices.ContainsFunc(receives, func(d rpc.MessageReceiveDecl) bool { return d.Message == stateMsg }) {
						receives = append(slices.Clone(receives), rpc.MessageReceiveDecl{Message: stateMsg})
					}
				}
			}
		}
		s.registerReceiveDeclarations(proc, receives, input)
		if len(receives) > 0 {
			logger().Debug("rpc startup: registered declared receives",
				"plugin", proc.Name(), "count", len(receives))
		}
	}

	// Wire direct bridge dispatch BEFORE the OK is sent (in the driver), so the
	// engine's DispatchRPC handler is registered before the SDK calls SetReady()
	// -- preventing a race where the SDK takes the bridge path before the engine
	// handler is wired.
	s.wireBridgeDispatch(proc)

	// Register plugin commands with the dispatcher. Commands were declared in
	// Stage 1 (PluginRegistry) but the dispatcher's CommandRegistry (used by
	// dispatchPlugin) needs its own entries. Registering here -- before the
	// StageReady barrier -- ensures all plugin commands are visible by the time
	// the barrier releases and event loops can trigger inter-plugin dispatch
	// (e.g., bgp-rs dispatching "request bgp adj-rib-in replay routes").
	if reg := proc.Registration(); reg == nil {
		logger().Debug("no registration for plugin", "plugin", proc.Name())
	} else {
		logger().Debug("plugin registration", "plugin", proc.Name(), "commands", reg.Commands, "families", reg.Families)
	}
	registerProcessCommands(s.dispatcher.Registry(), proc, proc.Registration())
	return nil
}

// readyParamsRefused records that the ready parameters did not parse, so
// per-process wire delivery options were dropped (AC-14).
func (e *engineStartupSink) readyParamsRefused(err error) {
	e.proc.RecordSubscriptionDrop(process.SubscriptionDrop{
		Cause: process.SubscriptionDropReadyParamsUnparsable, Detail: err.Error(),
	})
}

// OnRunning signals the reactor that a plugin's API is ready, after the
// Ready->Running barrier and before the final OK. The handshake can still
// fail after it, so a plugin left out then has already signaled, and its
// share stays counted (startup_api_count.go).
func (e *engineStartupSink) onRunning() {
	e.s.signalAPIReady(e.proc)
}

// publishTransport publishes bridge callbacks on the handshake's captured
// transport, before onReady registers the startup subscriptions and before the
// final OK allows the SDK to activate the bridge and close its pipe. An event
// delivered from then on waits on the bridge callback channel for the SDK's
// bridge loop, never on the pipe it closes. Stop can already have cleared
// proc.Conn; the final OK reports that closure.
func (e *engineStartupSink) publishTransport(conn *plugipc.PluginConn, input *rpc.ReadyInput) {
	if input.Transport == "bridge" && e.proc.Bridge() != nil {
		conn.SetBridge(e.proc.Bridge())
		logger().Debug("rpc startup: switched to bridge transport", "plugin", e.proc.Name())
	}
}

// shouldDeferDisseminationValidation reports whether Stage 1 dissemination
// validation is deferred from per-plugin onRegistration to the once-per-tier
// Stage 1 to Stage 2 barrier.
func (e *engineStartupSink) shouldDeferDisseminationValidation() bool {
	if e.tier == nil {
		return false
	}
	return e.tier.deferValidation
}

// runStage1DisseminationValidation invokes the test observer (when set) and
// validates dissemination grants for proc.
func (s *Server) runStage1DisseminationValidation(proc *process.Process) error {
	if hook := stage1DisseminationValidateHook.Load(); hook != nil {
		(*hook)(s)
	}
	return s.validateDisseminationForProcess(proc)
}

// finishStage1TierBarrier runs once-per-tier Stage 1 dissemination validation
// (when deferred from per-plugin onRegistration) and compiles the tier's
// DeliveryGraph once before any plugin in the tier enters Stage 2 configure.
func (e *engineStartupSink) finishStage1TierBarrier() bool {
	if e.tier.deferValidation {
		e.tier.validateOnce.Do(func() {
			err := e.s.runStage1DisseminationValidation(e.proc)
			if err == nil {
				return
			}
			wrapped := fmt.Errorf("dissemination grants: %w", err)
			e.tier.validateErr = wrapped
			// Attribute the tier's validation refusal to its owning process
			// before validateOnce.Do returns: once any sibling calls
			// coord.PluginFailed below, the owner can abort inside
			// stageTransition and never enter finishStage1TierBarrier.
			// Process.SetStartupError keeps its first non-nil cause, so
			// handleProcessStartupWithinTier's errStartupBarrierAborted will
			// not overwrite this diagnosed refusal.
			owner := selectDisseminationErrorOwner(e.tier.procs, err)
			if owner == nil {
				e.proc.SetStartupError(wrapped)
			} else {
				owner.SetStartupError(wrapped)
			}
		})
		if e.tier.validateErr != nil {
			if e.coord != nil {
				e.coord.PluginFailed(e.proc.Index(), e.tier.validateErr.Error())
			}
			e.proc.Stop()
			return false
		}
	}
	e.tier.refreshOnce.Do(func() {
		e.s.RefreshDeliveryGraph()
	})
	return true
}

// selectDisseminationErrorOwner picks one process in procs to carry a tier's
// dissemination refusal so siblings record errStartupBarrierAborted cleanly.
func selectDisseminationErrorOwner(procs []*process.Process, err error) *process.Process {
	msg := err.Error()
	var firstDissemination *process.Process
	for _, proc := range procs {
		reg := proc.Registration()
		if reg == nil {
			continue
		}
		if len(reg.Dissemination) == 0 {
			continue
		}
		if firstDissemination == nil {
			firstDissemination = proc
		}
		if strings.Contains(msg, proc.Name()) {
			return proc
		}
	}
	if firstDissemination != nil {
		return firstDissemination
	}
	for _, proc := range procs {
		if strings.Contains(msg, proc.Name()) {
			return proc
		}
	}
	// refuse-by-default: guards finishStage1TierBarrier -- an empty tier has no process to attribute a refusal to.
	if len(procs) == 0 {
		return nil
	}
	return procs[0]
}

// Transition advances the tier barrier from one stage to the next and records
// the new process stage. A nil coordinator (ad-hoc or restart session) makes
// stageTransition an immediate success.
func (e *engineStartupSink) transition(from, to plugin.PluginStage) bool {
	if !e.s.stageTransition(e.lifetime(), e.coord, e.proc, e.proc.Name(), from, to) {
		return false
	}
	if to == plugin.StageConfig {
		if e.tier != nil {
			if !e.finishStage1TierBarrier() {
				return false
			}
		}
	}
	e.proc.SetStage(to)
	return true
}

// deliverConfigRPC sends configuration to a plugin via RPC (Stage 2) without a
// tier coordinator. Handshakes use deliverConfigRPCWithCoordinator directly.
func (s *Server) deliverConfigRPC(ctx context.Context, proc *process.Process) error {
	return s.deliverConfigRPCWithCoordinator(ctx, proc, nil)
}

// deliverConfigRPCWithCoordinator sends configuration to a plugin via RPC
// (Stage 2). Sends ze-plugin-callback:configure RPC to the plugin. Returns a
// non-nil error if building any section fails or the RPC fails. Never send
// a partial configuration after a failed build.
func (s *Server) deliverConfigRPCWithCoordinator(ctx context.Context, proc *process.Process, coord *plugin.StartupCoordinator) error {
	return s.deliverConfigRPCWithRefresh(ctx, proc, coord, false)
}

// deliverConfigRPCWithRefresh is deliverConfigRPCWithCoordinator with an
// explicit flag stating whether the tier barrier already refreshed the
// DeliveryGraph for all Stage 1 registrations in this tier.
func (s *Server) deliverConfigRPCWithRefresh(ctx context.Context, proc *process.Process, coord *plugin.StartupCoordinator, tierRefreshed bool) error {
	reg := proc.Registration()
	conn := proc.Conn()
	if conn == nil {
		logger().Error("deliverConfigRPC: connection closed", "plugin", proc.Name())
		return errStartupConnClosed
	}

	var sections []rpc.ConfigSection

	selected, scoped := s.pluginConfigureConfig(proc)
	recovering := scoped && selected.recovering
	// Direct ad-hoc delivery has the explicit current authority. Actual startup
	// and recovery callbacks use their process-owned selection throughout.
	if !scoped {
		selected = s.currentConfigureConfig()
		schema, err := schemaForReload(ctx)
		if err != nil {
			return err
		}
		selected.schema = schema
	}
	if selected.running != nil && startsOnRunning(reg) {
		selected = s.configureOnRunning(proc)
	}
	if len(reg.WantsConfigRoots) > 0 && selected.tree != nil {
		var err error
		sections, err = config.BuildEndpointSections(selected.schema.Projection(proc.Name()), nil, selected.tree, reg.WantsConfigRoots)
		if err != nil {
			return fmt.Errorf("build sections for plugin %q: %w", proc.Name(), err)
		}
	}
	restore := selected.restore
	if restore == nil && !recovering {
		// A runtime respawn that loses the originally captured receipt stays
		// private only while the restore transaction itself is still active.
		// Once the transaction has ended and s.filterRestore is held only for
		// background firewall recovery, a respawned owner will never receive
		// ConfigComplete and must configure normally.
		if current := s.filterRestore.Load(); current != nil && current.transactionActive.Load() {
			restore = current
		}
	}
	if restore != nil && restore.plan.OwnerRoots[proc.Name()] != "" {
		sections = append(sections, rpc.ConfigSection{Root: transaction.FilterRestoreStartupSection, Data: "{}"})
	}

	// Exclusive roles other plugins have claimed. Delivered here, on Stage 2,
	// because the sequential handshake puts it before the plugin's Stage-5 ready
	// and therefore before the reactor starts peers -- see startup_claims.go.
	claims := s.advertiseClaims(proc.Key())
	if len(claims) > 0 {
		logger().Debug("delivering claimed exclusive roles at stage 2",
			"plugin", proc.Name(), "roles", claims)
	}

	busCatalog := s.buildBusCatalog()
	if !tierRefreshed {
		participantFilter := s.DeliveryGraph().Stage2FilterFor(proc.Name())
		needsRefresh := participantFilter == nil
		if !needsRefresh && reg != nil {
			if len(reg.Sends) > 0 && len(participantFilter.SendRules) == 0 {
				needsRefresh = true
			}
			if len(reg.Receives) > 0 && len(participantFilter.ReceiveRules) == 0 {
				needsRefresh = true
			}
		}
		if needsRefresh {
			s.RefreshDeliveryGraph()
		}
	}
	err := s.configureParticipantFilter(ctx, ctx, proc, conn, func(filter *rpc.BusParticipantFilter) error {
		return conn.SendConfigureServing(ctx, sections, claims, busCatalog, filter, func(req *rpc.Request) (bool, error) {
			return s.serveConfigureEngineOp(ctx, proc, conn, req)
		})
	})
	if err != nil {
		logger().Error("deliverConfigRPC failed", "plugin", proc.Name(), "error", err)
		if coord != nil {
			var tb textbuf.Buffer
			coord.PluginFailed(proc.Index(), tb.Str("configure failed: ").Err(err).String())
		}
		proc.Stop()
		if configRefusalIsFatal(proc.RegistrationName(), err) && !recovering {
			s.recordStartupFailure(fmt.Errorf("%s: %w", proc.Name(), err))
		}
		return err
	}
	return nil
}

// isConfigRefusal reports whether err is the plugin REFUSING the configuration
// it was sent, rather than a failure to DELIVER that configuration.
//
// Two different things come back from SendConfigure and only one of them is a
// statement about the configuration. The plugin's Stage 2 handler returning an
// error is a refusal: the plugin read the configuration and declined it
// (handleConfigure, pkg/plugin/sdk/sdk_dispatch.go). A closed connection, a
// timeout or a canceled context is not a statement about the configuration at
// all, and stopping ze because an RPC died is the wrong answer to a dead RPC.
//
// The refusal is recognized POSITIVELY, by the type the plugin's error
// RESPONSE parses into. Only parseRPCError builds an *rpc.RPCCallError, and it
// builds one only from a response line the plugin wrote
// (interpretResponse, pkg/plugin/rpc/mux.go), so no transport failure can wear
// that type and no error this function has not met before is read as a
// refusal.
//
// The alternative shape was a `config-refused` code stamped on the wire by the
// SDK and matched here. It was rejected for two reasons. It fails OPEN: a
// plugin written against the protocol rather than the Go SDK -- Python, Rust --
// answers with a plain error response, which would stop being a refusal and
// would let ze start on a configuration that plugin rejected. And at Stage 2
// the transport is always the pipe, because the DirectBridge is switched in
// only at Stage 5 (publishTransport, this file), so no second transport needs a
// code to carry the distinction the response type already carries.
func isConfigRefusal(err error) bool {
	var callErr *rpc.RPCCallError
	return errors.As(err, &callErr)
}

// configRefusalIsFatal reports whether a Stage 2 failure stops ze. Only a
// refusal can, and only for a compiled-in plugin whose registration asked for
// it: a bad configuration must not produce a running router silently missing
// the feature that plugin owns. A foreign external program has an empty
// registrationName and returns false.
func configRefusalIsFatal(registrationName string, err error) bool {
	if registrationName == "" {
		return false
	}
	if !isConfigRefusal(err) {
		return false
	}
	return registry.IsFatalOnConfigError(registrationName)
}

// deliverRegistryRPC sends the command registry to a plugin via RPC (Stage 4).
// Sends ze-plugin-callback:share-registry RPC to the plugin. A send failure is
// logged but non-fatal: engine startup proceeds to the Ready stage.
func (s *Server) deliverRegistryRPC(ctx context.Context, proc *process.Process) {
	allCommands := s.registry.BuildCommandInfo()

	totalCmds := 0
	for _, cmds := range allCommands {
		totalCmds += len(cmds)
	}
	commands := make([]rpc.RegistryCommand, 0, totalCmds)
	for pluginName, cmds := range allCommands {
		for _, cmd := range cmds {
			commands = append(commands, rpc.RegistryCommand{
				Name:     cmd.Command,
				Plugin:   pluginName,
				Encoding: cmd.Encoding,
			})
		}
	}

	conn := proc.Conn()
	if conn == nil {
		logger().Error("deliverRegistryRPC: connection closed", "plugin", proc.Name())
		return
	}
	if err := conn.SendShareRegistry(ctx, commands); err != nil {
		logger().Error("deliverRegistryRPC failed", "plugin", proc.Name(), "error", err)
	}
}

// ExtractConfigSubtree extracts a subtree from the config based on path.
// Always returns data wrapped in its full path structure from root.
// Supports:
//   - "*" -> entire tree
//   - "bgp" -> {"bgp": configTree["bgp"]}
//   - "bgp/peer" -> {"bgp": {"peer": configTree["bgp"]["peer"]}}
func ExtractConfigSubtree(configTree map[string]any, path string) any {
	return config.ExtractConfigSubtree(configTree, path)
}

// registerPluginFamilies registers each declared family with the nlri registry.
// Called after a plugin completes its declare-registration RPC, so that
// Family.String() and LookupFamily() work for families introduced by external
// plugins at runtime.
//
// The plugin provides a canonical "afi/safi" name (e.g., "ipv4/flow"). When the
// plugin also supplies AFI/SAFI numbers (RFC 4760 wire-format values), the family
// is registered with the registry. When AFI/SAFI are unset (0), this means the
// plugin uses the older protocol that doesn't carry numeric AFI/SAFI; in that
// case, the family must already be registered (typically by an internal plugin's
// init) and this call is a no-op.
//
// Re-registration with identical values is a no-op. Conflicting AFI or SAFI
// names return an error, which propagates as a registration failure.
func registerPluginFamilies(families []rpc.FamilyDecl) ([]family.FamilyRegistration, error) {
	registrations := make([]family.FamilyRegistration, 0, len(families))
	for _, fam := range families {
		if fam.Name == "" {
			return nil, errFamilyDeclarationMissingName
		}
		parts := strings.SplitN(fam.Name, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid family name %q (expected afi/safi)", fam.Name)
		}
		// Older plugins don't send AFI/SAFI numbers. If both are unset, the
		// family must already be registered by an internal plugin's init -- skip.
		if fam.AFI == 0 && fam.SAFI == 0 {
			if _, ok := family.LookupFamily(fam.Name); ok {
				continue
			}
			return nil, fmt.Errorf("family %q: plugin sent AFI=0 SAFI=0 and family is not pre-registered", fam.Name)
		}
		registrations = append(registrations, family.FamilyRegistration{
			AFI: family.AFI(fam.AFI), SAFI: family.SAFI(fam.SAFI), AFIName: parts[0], SAFIName: parts[1],
		})
	}
	added, err := family.RegisterFamilyBatch(registrations)
	if err != nil {
		return nil, fmt.Errorf("family registration: %w", err)
	}
	return added, nil
}

// registryRow answers the registry row (without its compiled YANG declaration)
// of the compiled implementation a process runs, or nil for a foreign external
// program. An aliased compiled plugin resolves via cfg.CompiledIdentity()
// regardless of endpoint name or transport, and a foreign external program
// never borrows a compiled row even when its endpoint shares a compiled
// registration name.
func registryRow(cfg plugin.PluginConfig) *registry.Registration {
	if !cfg.IsCompiled() {
		return nil
	}
	return registry.LookupWithoutYANG(cfg.CompiledIdentity())
}

// registryConfigReads answers the roots the compiled registration declares the
// process reads, so bgp-rpki under a renamed block keeps its pki section. A
// foreign external program or unregistered name reads nothing through the
// registry, and nil is its answer.
func registryConfigReads(cfg plugin.PluginConfig) []string {
	if !cfg.IsCompiled() {
		return nil
	}
	return registry.ConfigReadsOf(cfg.CompiledIdentity())
}

// registryConfigRoots answers the roots the compiled registration declares the
// process owns. A foreign external program or unregistered name owns nothing
// through the registry, and nil is its answer.
func registryConfigRoots(cfg plugin.PluginConfig) []string {
	if !cfg.IsCompiled() {
		return nil
	}
	return registry.ConfigRootsOf(cfg.CompiledIdentity())
}

// joinConfigReads adds the roots a plugin's registry Registration reads
// (registry.Registration.ConfigReads) to the roots the server delivers to it.
// ConfigReads is declared once, on the registry; the SDK's WantsConfig does
// not repeat it. Without the join a read root reaches `ze config validate`
// (config/plugin_verify.go reads ConfigSectionRoots) and never the daemon's
// commit or SIGHUP, whose deliveries walk WantsConfigRoots. The SDK's slice is
// cloned so the join never writes into the declaration it was handed.
//
// reg.ConfigReads keeps every read root, including one the SDK also listed:
// the registry's ConfigReads is the declaration that the plugin reads a root
// and does not own it. buildTxInputs (reload_tx.go) subtracts it from
// WantsConfigRoots to find the roots the plugin owns, so a read root is
// delivered to the reader and never counted as the reader's for operation
// coverage.
func joinConfigReads(reg *plugin.PluginRegistration, reads []string) {
	if len(reads) == 0 {
		return
	}
	reg.ConfigReads = slices.Clone(reads)
	roots := slices.Clone(reg.WantsConfigRoots)
	for _, root := range reads {
		if slices.Contains(roots, root) {
			continue
		}
		roots = append(roots, root)
	}
	reg.WantsConfigRoots = roots
}

// registrationFromRPC converts DeclareRegistrationInput (RPC types) to PluginRegistration (engine types).
func registrationFromRPC(input *rpc.DeclareRegistrationInput) *plugin.PluginRegistration {
	reg := &plugin.PluginRegistration{
		WantsConfigRoots:      input.WantsConfig,
		ConfigOperations:      input.ConfigOperations,
		ConfigCompletion:      input.ConfigCompletion,
		SourcePolicyOwner:     input.SourcePolicyOwner,
		SourcePolicy:          input.SourcePolicy,
		OriginIntake:          input.OriginIntake,
		CurrentSelection:      input.CurrentSelection,
		CurrentExportOffer:    input.CurrentExportOffer,
		OriginAdmissionLookup: input.OriginAdmissionLookup,
		EventSettlement:       input.EventSettlement,
		VerifyBudget:          input.VerifyBudget,
		ApplyBudget:           input.ApplyBudget,
		StartedHandler:        input.StartedHandler,
		ExitConfirmsCleanup:   input.ExitConfirmsCleanup,
		DrainBudget:           time.Duration(input.DrainBudget) * time.Second,
		WantsValidateOpen:     input.WantsValidateOpen,
		Claims:                input.Claims,
		ParticipantNodes:      slices.Clone(input.ParticipantNodes),
		Sends:                 cloneMessageSendDecls(input.Sends),
		Receives:              cloneMessageReceiveDecls(input.Receives),
		Dissemination:         input.Dissemination,
		SignalsSessionReady:   input.SignalsSessionReady,
		FencesLiveForwards:    input.FencesLiveForwards,
		FailurePolicy:         input.FailurePolicy,
		ResolverCaches:        slices.Clone(input.ResolverCaches),
		FilterInsertions:      slices.Clone(input.FilterInsertions),
		RoutingDistanceKey:    input.RoutingDistanceKey,
		DeferRoutingActivate:  input.DeferRoutingActivate,
		Done:                  true,
		// The declared ordering edges, read by the state delivery order for
		// a process that runs an external program.
		Dependencies:         slices.Clone(input.Dependencies),
		OptionalDependencies: slices.Clone(input.OptionalDependencies),
		StartAfter:           slices.Clone(input.StartAfter),
	}

	for _, fam := range input.Families {
		switch fam.Mode {
		case familyModeBoth:
			reg.Families = append(reg.Families, fam.Name)
			reg.DecodeFamilies = append(reg.DecodeFamilies, fam.Name)
		case familyModeDecode:
			reg.DecodeFamilies = append(reg.DecodeFamilies, fam.Name)
		default: // "encode" or unspecified
			reg.Families = append(reg.Families, fam.Name)
		}
	}

	for i := range input.Commands {
		cmd := &input.Commands[i]
		reg.Commands = append(reg.Commands, cmd.Name)
		if cmd.Completable {
			if reg.CommandCompletable == nil {
				reg.CommandCompletable = make(map[string]bool, len(input.Commands))
			}
			reg.CommandCompletable[cmd.Name] = true
		}
		// The command-timeouts Stage 1 check refused a negative bound and one
		// above the ceiling before the sink saw it, so a positive value here is
		// a bound the engine honors as declared.
		if cmd.Timeout > 0 {
			if reg.CommandTimeout == nil {
				reg.CommandTimeout = make(map[string]time.Duration, len(input.Commands))
			}
			reg.CommandTimeout[cmd.Name] = time.Duration(cmd.Timeout) * time.Second
		}
	}

	// Stage 1 YANG modules (input.Schemas) are read directly at boot by
	// HoldDeclaredPlugins and by the Stage 1 checks (refuseChangedSchema,
	// refuseUnservedCommandNodes), so PluginRegistration keeps no copy.

	// runStartupHandshake refused a declaration that does not compile
	// (registry.CheckFilterDeclarations) before the sink saw it, so a failure
	// here is a Ze defect.
	declared, err := registry.CompileFilterDeclarations("", input.Filters)
	if err != nil {
		panic("BUG: filter declarations reached the registration unchecked: " + err.Error())
	}
	for i := range input.Filters {
		f := &input.Filters[i]
		onError := rpc.OnErrorReject
		if f.OnError != rpc.OnErrorUnspecified {
			onError = f.OnError
		}
		reg.Filters = append(reg.Filters, plugin.FilterRegistration{
			DeclaredFilter: declared[i],
			Raw:            declared[i].ReadsRaw(),
			OnError:        onError,
			Overrides:      f.Overrides,
			Readvertise:    f.Readvertise,
			JudgesFinal:    f.JudgesFinal,
			PeersWait:      f.PeersWait,
		})
	}

	for _, dc := range input.DoctorChecks {
		platforms := dc.Platforms
		if len(platforms) == 0 {
			platforms = []string{"any"}
		}
		reg.DoctorChecks = append(reg.DoctorChecks, plugin.DoctorCheckRegistration{
			Name:         dc.Name,
			Phase:        dc.Phase,
			Order:        dc.Order,
			Dependencies: dc.Dependencies,
			Platforms:    platforms,
			Codes:        dc.Codes,
		})
	}

	return reg
}

// capabilitiesFromRPC converts DeclareCapabilitiesInput (RPC types) to PluginCapabilities (engine types).
func capabilitiesFromRPC(input *rpc.DeclareCapabilitiesInput) *plugin.PluginCapabilities {
	caps := &plugin.PluginCapabilities{
		Done: true,
	}

	for _, cap := range input.Capabilities {
		caps.Capabilities = append(caps.Capabilities, plugin.PluginCapability{
			Code:     cap.Code,
			Encoding: cap.Encoding,
			Payload:  cap.Payload,
			Peers:    cap.Peers,
		})
	}

	return caps
}

// validateDrainDecl refuses a Stage 1 drain declaration the daemon cannot
// honor: a negative budget, a budget above the daemon drain ceiling, which
// the daemon would cut short and the supervisor's stop timeout does not
// cover, or a budget with no drain handler to answer the drain. Each refusal
// names the plugin, the budget and the ceiling.
func validateDrainDecl(name string, budgetSeconds int, handler bool) error {
	if budgetSeconds < 0 {
		return fmt.Errorf("plugin %q declares drain-budget %d s: a budget is 0 to %d s (the daemon drain ceiling)",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	if budgetSeconds > rpc.DrainCeilingSeconds {
		return fmt.Errorf("plugin %q declares drain-budget %d s, above the daemon drain ceiling of %d s",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	if budgetSeconds > 0 && !handler {
		return fmt.Errorf("plugin %q declares drain-budget %d s (daemon drain ceiling %d s) and no drain handler",
			name, budgetSeconds, rpc.DrainCeilingSeconds)
	}
	return nil
}

// refuseUndrainedByProtocol refuses a loaded plugin named by a registered
// redistevents protocol's `drained by <plugin>` disposition when the plugin's
// Stage 1 declaration omitted either a drain handler or a positive drain
// budget (AC-24). Negative budgets are left for validateDrainDecl so malformed
// values keep their own refusal. Each refusal names both the protocol and the
// plugin.
func refuseUndrainedByProtocol(pluginName string, budgetSeconds int, handler bool) error {
	if budgetSeconds < 0 {
		return nil
	}
	for _, entry := range redistevents.DrainDispositions() {
		if !entry.Disposition.IsDrained() {
			continue
		}
		if entry.Disposition.Plugin() != pluginName {
			continue
		}
		if !handler {
			return fmt.Errorf("plugin %q is named as drain owner for protocol %q but declared no OnDrain handler at Stage 1",
				pluginName, entry.Name)
		}
		if budgetSeconds == 0 {
			return fmt.Errorf("plugin %q is named as drain owner for protocol %q but declared no DrainBudget at Stage 1",
				pluginName, entry.Name)
		}
	}
	return nil
}

// refuseDoctorCheckDeclaredTwice refuses a Stage 1 doctor check whose name the
// plugin's compiled-in registry row (row, nil for a plugin with none) already
// declares as a registry.DoctorCheckDef. The two declarations run by different
// routes: the row's function in the process that answers ze doctor, and the
// Stage 1 one through the doctor callback on the daemon route. One check
// declared both ways would run twice in one show doctor answer and list its
// findings twice, so each check has exactly one declaration.
func refuseDoctorCheckDeclaredTwice(pluginName string, row *registry.Registration, checks []rpc.DoctorCheckDecl) error {
	// A plugin with no registry row registered no function, so its Stage 1
	// declarations are the only ones it has.
	var defs []registry.DoctorCheckDef
	if row != nil {
		defs = row.DoctorChecks
	}
	for _, decl := range checks {
		for _, def := range defs {
			if def.Name != decl.Name {
				continue
			}
			return fmt.Errorf("plugin %q declares doctor check %q twice, in its registry.Registration DoctorChecks and in its Stage 1 sdk.Registration DoctorChecks, so show doctor would run it twice; keep one: the registry entry for a config check, the Stage 1 one answered by OnDoctorCheck for a check of live state",
				pluginName, decl.Name)
		}
	}
	return nil
}

// validateDoctorCheckDecls validates doctor check declarations from Stage 1 registration.
func validateDoctorCheckDecls(checks []rpc.DoctorCheckDecl) error {
	const maxChecks = 32
	const maxNameLen = 128
	const maxOrder = 9999
	const maxCodes = 16

	if len(checks) > maxChecks {
		return fmt.Errorf("too many doctor checks: %d (max %d)", len(checks), maxChecks)
	}
	seen := make(map[string]struct{}, len(checks))
	for _, dc := range checks {
		if dc.Name == "" || len(dc.Name) > maxNameLen {
			return fmt.Errorf("invalid doctor check name %q (must be 1-%d chars)", dc.Name, maxNameLen)
		}
		if !isLowerKebab(dc.Name) {
			return fmt.Errorf("invalid doctor check name %q (must be kebab-case)", dc.Name)
		}
		if _, exists := seen[dc.Name]; exists {
			return fmt.Errorf("duplicate doctor check name %q", dc.Name)
		}
		seen[dc.Name] = struct{}{}
		if !dc.Phase.Valid() {
			return fmt.Errorf("invalid doctor check phase %q for %q", dc.Phase, dc.Name)
		}
		if dc.Order < 0 || dc.Order > maxOrder {
			return fmt.Errorf("invalid doctor check order %d for %q (must be 0-%d)", dc.Order, dc.Name, maxOrder)
		}
		if len(dc.Codes) == 0 || len(dc.Codes) > maxCodes {
			return fmt.Errorf("invalid doctor check codes count %d for %q (must be 1-%d)", len(dc.Codes), dc.Name, maxCodes)
		}
		for _, code := range dc.Codes {
			if !strings.HasPrefix(code, "doctor-") {
				return fmt.Errorf("invalid doctor check code %q for %q (must start with \"doctor-\")", code, dc.Name)
			}
		}
	}
	return nil
}

// validatePipeDecls validates the pipe declarations of Stage 1 registration,
// aliases and operations alike. It reads the shape of each declaration, and it
// confirms the plugin declared the command path the word sits on in the same
// message. Whether a NAME is already taken is decided by the alias registry
// and the pipe filter registry, which are the only holders of that answer.
//
// An entry is an alias when it states an expansion and an operation when it
// states an argument kind, and it MUST state exactly one: both, or neither, is
// refused by name, because an entry that states nothing would otherwise be
// read as one kind by default.
//
// An alias sits on a command PATH, and a path the plugin did not declare belongs
// to whoever did. The check reads the declared command names and refuses every
// path it does not find there, so a plugin that declares no command declares no
// alias either.
func validatePipeDecls(pipes []rpc.PipeDecl, commands []rpc.CommandDecl) error {
	const maxPipes = 32
	const maxNameLen = 64

	if len(pipes) > maxPipes {
		return fmt.Errorf("too many pipe aliases: %d (max %d)", len(pipes), maxPipes)
	}
	declared := make(map[string]struct{}, len(commands))
	for i := range commands {
		c := &commands[i]
		if path := commandPathKey(c.Name); path != "" {
			declared[path] = struct{}{}
		}
	}
	for i := range pipes {
		p := &pipes[i]
		if strings.TrimSpace(p.Command) == "" {
			return fmt.Errorf("pipe alias %q declares no command path", p.Name)
		}
		if p.Name == "" || len(p.Name) > maxNameLen {
			return fmt.Errorf("invalid pipe alias name %q (must be 1-%d chars)", p.Name, maxNameLen)
		}
		if !isLowerKebab(p.Name) {
			return fmt.Errorf("invalid pipe alias name %q (must be kebab-case)", p.Name)
		}
		expands := strings.TrimSpace(p.Expansion) != ""
		var argKind command.PipeArgKind
		if p.Argument != "" {
			if expands {
				return fmt.Errorf("pipe word %q on %q states both an expansion and an argument; "+
					"an alias states its expansion, an operation its argument", p.Name, p.Command)
			}
			var known bool
			argKind, known = command.PipeArgKindNamed(p.Argument)
			if !known {
				return fmt.Errorf("pipe operation %q on %q states argument %q "+
					"(must be one of none, optional, text, count, fields, path)", p.Name, p.Command, p.Argument)
			}
		} else if !expands {
			return fmt.Errorf("pipe alias %q on %q expands to nothing, and states no argument "+
				"that would make it an operation", p.Name, p.Command)
		}
		if err := validatePipeKeys(p, argKind); err != nil {
			return err
		}
		// An alias stands for a chain of operators, each of which already says
		// whether it replaces the answer; only an operation is a view of its own.
		// Where the mark cannot hold on an operation (a generic's override,
		// limit), the pipe filter registry refuses it (registerPluginPipes).
		if p.ReplacesAnswer && p.Argument == "" {
			return fmt.Errorf("pipe alias %q on %q declares replaces-answer, which is permitted only on pipe operations",
				p.Name, clampDeclared(p.Command))
		}
		// The alias description is a one-line summary, and completion writes it
		// into the same tab-separated format a command summary goes into.
		if err := validateDeclaredText(p.Description, maxSummaryLen, textOneLine); err != nil {
			return fmt.Errorf("pipe alias %q declares an invalid description: %w", p.Name, err)
		}
		if _, owned := declared[commandPathKey(p.Command)]; !owned {
			return fmt.Errorf("pipe alias %q sits on %q, a command this plugin does not declare", p.Name, p.Command)
		}
		// A view named like a child command this message declares one word
		// below would answer only through the pipe: the child wins the word.
		if _, child := declared[commandPathKey(p.Command+" "+p.Name)]; child {
			view := command.ViewPipeOperation
			if p.Argument == "" {
				view = command.ViewPipeAlias
			}
			return command.ViewChildClash(commandPathKey(p.Command), strings.ToLower(p.Name), view)
		}
	}
	return nil
}

const (
	maxPipeKeys   = 16
	maxPipeKeyLen = 64
)

// validatePipeKeys validates PipeDecl.Keys for one Stage 1 pipe entry.
// Keys are permitted only on operations whose argument kind is text (never on
// an alias or any other argument kind), bounded to maxPipeKeys entries, each a
// unique 1..64-byte lowercase ASCII token matching [a-z][a-z0-9-]*.
func validatePipeKeys(p *rpc.PipeDecl, argKind command.PipeArgKind) error {
	if len(p.Keys) == 0 {
		return nil
	}
	if p.Argument == "" {
		return fmt.Errorf("pipe alias %q on %q declares keys, which are permitted only on pipe operations with argument \"text\"",
			p.Name, clampDeclared(p.Command))
	}
	if argKind != command.ArgText {
		return fmt.Errorf("pipe operation %q on %q declares keys with argument %q (keys require argument \"text\")",
			p.Name, clampDeclared(p.Command), p.Argument)
	}
	if len(p.Keys) > maxPipeKeys {
		return fmt.Errorf("pipe operation %q on %q declares %d keys (max %d)",
			p.Name, clampDeclared(p.Command), len(p.Keys), maxPipeKeys)
	}
	seen := make(map[string]struct{}, len(p.Keys))
	for _, key := range p.Keys {
		if !isValidPipeKey(key) {
			return fmt.Errorf("pipe operation %q on %q declares invalid key %q (must be 1-%d lowercase ASCII chars [a-z0-9-] starting with [a-z])",
				p.Name, clampDeclared(p.Command), clampDeclared(key), maxPipeKeyLen)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("pipe operation %q on %q declares duplicate key %q",
				p.Name, clampDeclared(p.Command), key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// isValidPipeKey reports whether key is a 1..64-byte lowercase ASCII token
// starting with [a-z] and containing only [a-z0-9-].
func isValidPipeKey(key string) bool {
	if key == "" {
		return false
	}
	if len(key) > maxPipeKeyLen {
		return false
	}
	first := key[0]
	if first < 'a' {
		return false
	}
	if first > 'z' {
		return false
	}
	for i := 1; i < len(key); i++ {
		ch := key[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		if ch >= '0' && ch <= '9' {
			continue
		}
		if ch == '-' {
			continue
		}
		return false
	}
	return true
}

// commandPathKey is the one spelling of a command path the ownership check
// compares. It matches what the alias registry stores: lowercase, with one
// space between words.
//
// Two spellings of one path MUST answer the same here. A path that carries
// nothing but spaces answers the empty string, which no declared command can
// match, so it is refused rather than confirmed.
func commandPathKey(command string) string {
	return strings.ToLower(textbuf.Join(strings.Fields(command), " "))
}

// registerPluginPipes writes the declared pipe words under the plugin's name:
// each operation (an entry with an argument) into the pipe filter registry the
// partition reads, each alias (an entry with an expansion) into the alias
// registry the pipe resolver reads. Each kind is handed over in one call,
// because each registry refuses the batch rather than half of it, and the
// operations go first, so an alias that would shadow one of this message's
// operations is refused by the alias registry's own check. An alias refused
// after the operations were recorded withdraws them: the whole declaration is
// recorded or none of it.
//
// The refusal names the kind of word refused and the plugin that declared it:
// "pipe operation refused: <plugin>: ..." for an operation, "pipe alias
// refused: <plugin>: ..." for an alias. Only this function knows which kind
// the registry refused, so it writes that prefix and its caller adds none.
//
// The plugin's own command names travel with it. Each registry derives from
// them the empty declaration that stops a word reaching a command below the
// one it sits on, so a declaring author never has to know how a command
// resolves a pipe word. The names are the same list validatePipeDecls read to
// decide the plugin owns the paths it named, and validatePipeDecls has already
// refused an entry stating both kinds, neither, or an unknown argument kind.
//
// The owner is what Server.declarationOwner answers for the plugin, and what
// UnregisterPluginPipeFilters and UnregisterPluginAliases take the declaration
// back under, on the rollback path and when the plugin stops.
//
// The conversion is command.PluginPipesFromDecls, the one a compiled-in plugin
// that records its operations from init() uses too (command.RegisterDeclaredPipes).
// Its Stage 1 restatement is then the equal set the registry already holds,
// which RegisterPluginPipeFilters accepts with no record under the owner, so
// this plugin's stop or rollback leaves the init declaration in place.
func registerPluginPipes(owner string, pipes []rpc.PipeDecl, commands []rpc.CommandDecl) error {
	if len(pipes) == 0 {
		return nil
	}
	name := command.DeclarationOwnerPlugin(owner)
	operations, aliases, err := command.PluginPipesFromDecls(pipes)
	if err != nil {
		return fmt.Errorf("pipe operation refused: %s: %w", name, err)
	}
	declaredCommands := make([]string, 0, len(commands))
	for i := range commands {
		c := &commands[i]
		declaredCommands = append(declaredCommands, c.Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, declaredCommands, operations); err != nil {
		return fmt.Errorf("pipe operation refused: %s: %w", name, err)
	}
	if len(aliases) == 0 {
		return nil
	}
	if err := command.RegisterPluginAliases(owner, declaredCommands, aliases); err != nil {
		command.UnregisterPluginPipeFilters(owner)
		return fmt.Errorf("pipe alias refused: %s: %w", name, err)
	}
	return nil
}

// declarationOwner answers the owner the plugin's declarations are recorded
// under in the command registries: its pipes, protocol providers, answer
// shapes, command declarations, failures and examples. Those registries are
// process-wide, so the owner names this server beside the plugin, and another
// server of the process can run the same plugin. Every path that records a
// declaration and every path that takes one back MUST ask here.
func (s *Server) declarationOwner(name string) string {
	return s.declarationScope.Owner(name)
}

// validateShapeDecls validates the answer-shape declarations the Stage 1
// command declarations carry: the wire spelling of the shape, the column order
// and the address-field list.
//
// It runs where validatePipeDecls runs, before onRegistration converts
// anything. A declaration that reaches a registry decides which operators the
// command publishes and which it refuses before dispatch, so a refusal happens
// before the write.
//
// Five declarations are refused, and the message names the command and the
// value each time:
//
//   - a spelling no shape writes. Read as ShapeDoc it would publish the
//     operators of a document and refuse the row operators the command
//     supports, in silence;
//   - a column order or an address-field list with no shape. Such a declaration
//     can never act: validateDeclaredShape (pipe.go) returns before it reads the
//     address fields when the command declares no shape;
//   - a declaration on no command path. A shape belongs to the command it is
//     declared on, so a nameless command declares nothing;
//   - a list or a name past its bound. The strings arrive from another process
//     (docs/contributing/ze-go-style.md, "A limit on everything");
//   - a field name carrying a control character. A declared column reaches the
//     operator's terminal as a `| display` completion candidate and as a table
//     header, so it is bound by the rule a command's description is bound by.
//
// The bounds are the spec's: 64 columns and 16 address fields for one command,
// each name 1 to 64 bytes. They are the widest answer in the tree with room
// over it, and a plugin past one of them has a defect rather than a wide table.
func validateShapeDecls(commands []rpc.CommandDecl) error {
	const maxColumns = 64
	const maxAddressFields = 16
	const maxFieldNameLen = 64

	for i := range commands {
		c := &commands[i]
		if c.Shape == "" {
			if len(c.Columns) == 0 && len(c.AddressFields) == 0 {
				continue
			}
			return fmt.Errorf("command %q declares answer fields but no answer shape", clampDeclared(c.Name))
		}
		if commandPathKey(c.Name) == "" {
			return fmt.Errorf("answer shape %q is declared for no command path", clampDeclared(c.Shape))
		}
		if _, known := command.ParseAnswerShape(c.Shape); !known {
			return fmt.Errorf("command %q declares answer shape %q, which is not %s",
				clampDeclared(c.Name), clampDeclared(c.Shape), command.AnswerShapeSpellings())
		}
		if len(c.Columns) > maxColumns {
			return fmt.Errorf("command %q declares %d columns (max %d)",
				clampDeclared(c.Name), len(c.Columns), maxColumns)
		}
		if len(c.AddressFields) > maxAddressFields {
			return fmt.Errorf("command %q declares %d address fields (max %d)",
				clampDeclared(c.Name), len(c.AddressFields), maxAddressFields)
		}
		for _, name := range c.Columns {
			if err := validateDeclaredFieldName(c.Name, "column", name, maxFieldNameLen); err != nil {
				return err
			}
		}
		for _, name := range c.AddressFields {
			if err := validateDeclaredFieldName(c.Name, "address field", name, maxFieldNameLen); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateDeclaredFieldName refuses a declared field name that names nothing,
// runs past the bound, or carries a control character. The kind is the word the
// message uses for it, "column" or "address field", so one check reports both
// lists.
//
// A field name reaches the operator's terminal: completeDisplayFields
// (internal/component/command/completer.go) offers each declared column as a
// `| display` candidate, and the table and text renderers write it as a header.
// So it is a declared text under the same rule as a command's description, and
// validateDeclaredText is what enforces both the bound and the control
// characters. A tab breaks the completion format for every candidate after it,
// and an ESC writes an ANSI sequence to the terminal.
func validateDeclaredFieldName(command, kind, name string, maxNameLen int) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("command %q declares a %s with no name", clampDeclared(command), kind)
	}
	if err := validateDeclaredText(name, maxNameLen, textOneLine); err != nil {
		return fmt.Errorf("command %q declares an invalid %s %q: %w",
			clampDeclared(command), kind, clampDeclared(name), err)
	}
	return nil
}

// The bounds on the two help texts a plugin declares. They are the widest text
// in this repository with room over it. The longest declared summary in the
// tree is 64 bytes, and an authored summary is one sentence of at most 25
// words. A declaration past a bound has a defect rather than a long
// explanation. The strings also arrive from another process
// (docs/contributing/ze-go-style.md, "A limit on everything").
const (
	maxSummaryLen = 256
	// The description bound is command.MaxDescriptionBytes rather than a number of
	// its own, so this validator and `le doc yang-contract help-shape` cannot disagree
	// about what a long explanation is allowed to be.
	maxDescriptionLen = command.MaxDescriptionBytes
)

// textShape says whether a declared text is read as one line or as a
// paragraph. The zero value is the stricter reading, so a text whose shape
// nobody stated is held to the one-line rule.
type textShape uint8

const (
	textOneLine   textShape = iota // No control character at all.
	textParagraph                  // Newlines are kept; every other control character is refused.
)

// validateTimeoutDecls refuses a command bound the engine cannot honor as
// declared: a negative one, and one above rpc.CommandTimeoutCeilingSeconds.
// It never clamps, so a plugin never runs under a bound it did not declare.
// Each refusal names the command, the bound and the ceiling.
func validateTimeoutDecls(commands []rpc.CommandDecl) error {
	for i := range commands {
		c := &commands[i]
		if c.Timeout < 0 {
			return fmt.Errorf("command %q declares timeout %d s: a bound is 1 to %d s, or absent for the default of %s",
				clampDeclared(c.Name), c.Timeout, rpc.CommandTimeoutCeilingSeconds, DefaultCommandTimeout)
		}
		if c.Timeout > rpc.CommandTimeoutCeilingSeconds {
			return fmt.Errorf("command %q declares timeout %d s, above the ceiling of %d s",
				clampDeclared(c.Name), c.Timeout, rpc.CommandTimeoutCeilingSeconds)
		}
	}
	return nil
}

// validateFailureDecls validates the operational failure declarations carried
// by Stage 1 command declarations before any registry write.
//
// It delegates to command.PluginFailuresFromDecls so built-in registration,
// running plugins, offline conformance checks, and compiled-tree tests enforce
// the exact same bounds, one-line control-character ban, required fields,
// uniqueness rule, and clamped refusal text.
func validateFailureDecls(commands []rpc.CommandDecl) error {
	_, err := command.PluginFailuresFromDecls(commands)
	return err
}

// validateExampleDecls validates the canonical example declarations carried by
// Stage 1 command declarations before any registry write.
//
// It delegates to command.PluginExamplesFromDecls so built-in registration,
// running plugins, offline conformance checks, and compiled-tree tests enforce
// the exact same bounds, one-line control-character ban, prefix match,
// uniqueness rule, and clamped refusal text.
func validateExampleDecls(commands []rpc.CommandDecl) error {
	_, err := command.PluginExamplesFromDecls(commands)
	return err
}

// validateDeclaredText refuses a declared text that runs past its bound or
// carries a control character its shape does not allow. The caller names the
// declaration the text belongs to, because this reports on the text alone.
//
// An empty text is valid: it says the plugin declared nothing there.
func validateDeclaredText(text string, maxLen int, shape textShape) error {
	if len(text) > maxLen {
		return fmt.Errorf("%d bytes (max %d)", len(text), maxLen)
	}
	for i := range len(text) {
		c := text[i]
		if c == '\n' && shape == textParagraph {
			continue
		}
		if c >= 0x20 && c != 0x7f {
			continue
		}
		return fmt.Errorf("control character %#02x at byte %d", c, i)
	}
	return nil
}

// clampDeclared bounds a string from a plugin message before it reaches an error
// message, and through it the daemon log.
//
// A refusal names the value it refused, which is what makes it actionable, and
// the value is whatever the other process sent. Mirroring it whole gives a
// plugin an unbounded write to the operator's log and to the disk under it.
//
// The clamp stops on a rune boundary, so a log line never carries half a rune.
func clampDeclared(value string) string {
	const maxReportedLen = 64

	if len(value) <= maxReportedLen {
		return value
	}
	clamped := value[:maxReportedLen]
	for clamped != "" && !utf8.ValidString(clamped) {
		clamped = clamped[:len(clamped)-1]
	}

	var tb textbuf.Buffer
	tb.Str(clamped).Str("...")
	return tb.String()
}

// registerPluginShapes writes the declared answer shapes, column orders and
// address-field lists into the three registries the pipe layer reads, under the
// plugin's name.
//
// It runs under startupRegistrationMu, between the pipe aliases and the runtime
// families, and its failure unwinds the two steps above it. A conflict with a
// declaration another package holds is refused HERE rather than panicked on,
// which is the whole reason the registries carry a caller-facing write at all
// (command.RegisterPluginShapes).
//
// The plugin name is what UnregisterPluginShapes takes the declaration back
// under, on the rollback path and when the plugin stops.
//
// The conversion from a declaration to a shape is command.PluginShapesFromDecls,
// the one function a test that renders a plugin's answers under its own
// declarations calls too. validateShapeDecls has refused every shape spelling
// that conversion would refuse, so its error is not expected here.
func registerPluginShapes(owner string, commands []rpc.CommandDecl) error {
	declared, err := command.PluginShapesFromDecls(commands)
	if err != nil {
		return err
	}
	if len(declared) > 0 {
		if err := command.RegisterPluginShapes(owner, declared); err != nil {
			return err
		}
	}
	// The per-command declarations (the command paths, the default selector)
	// ride with the shapes: every path that takes the
	// shapes back calls UnregisterPluginCommandDeclarations beside it.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(commands)); err != nil {
		command.UnregisterPluginShapes(owner)
		return err
	}
	return nil
}

// validateCommandDeclarations judges the per-command members of a Stage 1
// message (rpc.ValidateCommandDeclarations), then asks what only the engine
// can answer: whether each value kind a key or a default-selector choice names
// is registered in this build. A key kind no package registered would refuse
// every value of its key at dispatch, and a choice kind would take no word, so
// the plugin is refused before it starts. A command's leftover-redirect is
// judged the same way (validateLeftoverRedirectKinds).
func validateCommandDeclarations(commands []rpc.CommandDecl, pipes []rpc.PipeDecl) error {
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		return err
	}
	for i := range pipes {
		for _, kv := range pipes[i].KeyValues {
			if _, registered := command.LookupValueKind(kv.Kind); !registered {
				return fmt.Errorf("pipe %q on %q key-values gives key %s the value kind %q, which no package in this build registers (registered: %s)",
					pipes[i].Name, pipes[i].Command, kv.Key, kv.Kind, strings.Join(command.ValueKindNames(), ", "))
			}
		}
	}
	for i := range commands {
		for _, choice := range commands[i].DefaultSelectorChoices {
			if choice.Kind == "" {
				continue
			}
			if _, registered := command.LookupValueKind(choice.Kind); !registered {
				return fmt.Errorf("command %q default-selector-choices gives key %s the value kind %q, which no package in this build registers (registered: %s)",
					commands[i].Name, choice.Key, choice.Kind, strings.Join(command.ValueKindNames(), ", "))
			}
		}
		if err := validateLeftoverRedirectKinds(&commands[i]); err != nil {
			return err
		}
	}
	return nil
}

// validateLeftoverRedirectKinds judges a command's leftover-redirect past what
// rpc.ValidateCommandDeclarations judged from the message alone (the bounds
// and each key among the command's `| limit` keys): the shape of each entry,
// by command.ValidateLeftoverRedirect, the one check a compiled-in owner's
// redirect passes too, then whether each kind it names is registered in this
// build, which the registry walk test judges for a compiled-in owner and a
// Stage 1 plugin arrives too late for.
func validateLeftoverRedirectKinds(c *rpc.CommandDecl) error {
	entries := command.RedirectEntriesFromDecls(c.LeftoverRedirect)
	if err := command.ValidateLeftoverRedirect(entries); err != nil {
		return fmt.Errorf("command %q leftover-redirect: %w", clampDeclared(c.Name), err)
	}
	for i := range entries {
		kind := entries[i].Kind
		if kind == "" {
			continue
		}
		if _, registered := command.LookupValueKind(kind); !registered {
			var problem textbuf.Buffer
			problem.Str("command ").Quoted(clampDeclared(c.Name)).Str(" leftover-redirect entry ").Int(int64(i + 1)).
				Str(" names the value kind ").Quoted(kind).Str(", which no package in this build registers")
			return opererr.New(problem.String(),
				"the kind recognizes a word left over after the command, and a kind no package registers would take no word",
				"name one of the kinds this build registers: "+strings.Join(command.ValueKindNames(), ", "))
		}
	}
	return nil
}

// registerPluginFailures writes the declared command failures into
// command.failureRegistry under the plugin's name.
//
// It runs under startupRegistrationMu right after registerPluginShapes, and its
// failure unwinds every write above it. validateFailureDecls has already
// validated the declarations in stage1Checks before conversion.
func registerPluginFailures(owner string, commands []rpc.CommandDecl) error {
	declared, err := command.PluginFailuresFromDecls(commands)
	if err != nil {
		return err
	}
	if len(declared) == 0 {
		return nil
	}
	return command.RegisterPluginFailures(owner, declared)
}

// registerPluginExamples writes the declared canonical command examples into
// command.exampleRegistry under the plugin's name.
//
// It runs under startupRegistrationMu right after registerPluginFailures, and
// its failure unwinds every write above it. validateExampleDecls has already
// validated the declarations in stage1Checks before conversion.
func registerPluginExamples(owner string, commands []rpc.CommandDecl) error {
	declared, err := command.PluginExamplesFromDecls(commands)
	if err != nil {
		return err
	}
	if len(declared) == 0 {
		return nil
	}
	return command.RegisterPluginExamples(owner, declared)
}

// isLowerKebab reports whether s is a valid lower-kebab-case identifier.
func isLowerKebab(s string) bool {
	if s == "" {
		return false
	}
	prevHyphen := true
	for i := range len(s) {
		c := s[i]
		if c == '-' {
			if prevHyphen {
				return false
			}
			prevHyphen = true
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			prevHyphen = false
			continue
		}
		return false
	}
	return !prevHyphen
}
