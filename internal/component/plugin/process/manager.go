// Design: docs/architecture/api/process-protocol.md — multi-process coordination and respawn
// Overview: process.go — Process struct and lifecycle
// Related: instance_key.go — the key of a process, by which the manager holds every record
// Related: delivery.go — event delivery pipeline
// Related: exit_grace_norace.go — production exit and stop grace bounds (!race)
// Related: exit_grace_race.go — widened exit and stop grace bounds (race)

package process

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errProcessmanagerStartmoreCalledBeforeStartwithcontext = errors.New("ProcessManager: StartMore called before StartWithContext")

const (
	// RespawnLimit is max respawns per RespawnWindow before disabling.
	// ExaBGP: respawn_number=5 per ~63 seconds.
	RespawnLimit = 5

	// RespawnWindow is the time window for respawn limit tracking.
	RespawnWindow = 60 * time.Second

	// MaxTotalRespawns is the cumulative respawn limit before permanent disable.
	// Prevents a permanently broken plugin from cycling indefinitely across windows.
	MaxTotalRespawns = 20
)

// respawnJoinMargin is how long Restart waits, past the stopped process's own
// exit grace (stopExitGrace), for that process to end before it starts the
// replacement: the two make Process.StopJoinBound. A join that expires is
// raised as doctor-plugin-restart-overlap (recordRestartOverlap). A var for the
// same test seam as pluginStopGrace (exit_grace_norace.go, exit_grace_race.go):
// never written outside a test.
var respawnJoinMargin = time.Second

// Respawn errors.
var (
	ErrRespawnLimitExceeded = errors.New("respawn limit exceeded")
	ErrProcessDisabled      = errors.New("process disabled due to respawn limit")
	ErrProcessNotFound      = errors.New("process not found")
	// ErrDaemonStopping refuses a respawn once daemon stop is under way:
	// Server.restartPluginProcess returns it from SignalShutdownRequested
	// onward (covering the config fence, stop drain, and teardown), and
	// ProcessManager.Restart returns it once RefuseRespawns or terminal stop
	// has begun. The stop is terminal, so a plugin that exits stays down.
	ErrDaemonStopping = errors.New("respawn refused: ze is stopping")
	// ErrManagerNotStarted refuses a respawn before StartWithContext has run.
	ErrManagerNotStarted = errors.New("process manager not started")
)

// ErrNoProcessServing is the answer of Serving and RunningServing when no
// process of the network instance runs the registration (RunningServing: none
// at plugin.StageRunning), when the registration name is empty, or when the
// scope states no instance. Callers branch on it with errors.Is; it is returned
// bare so a per-route lookup allocates nothing.
var ErrNoProcessServing = errors.New("no process runs the registration")

// pluginMetrics holds Prometheus metrics for plugin health.
// Created by SetMetricsRegistry; nil when metrics are disabled.
//
// The label of every series is the name of the plugin alone: every process
// serves the default network instance until the first copy starts in a named
// one, and the phase that starts it adds the instance (configKey).
type pluginMetrics struct {
	status            metrics.GaugeVec   // ze_plugin_status: current stage per plugin
	restarts          metrics.CounterVec // ze_plugin_restarts_total: cumulative restart count
	delivered         metrics.CounterVec // ze_plugin_events_delivered_total: events enqueued
	failed            metrics.CounterVec // ze_plugin_delivery_failures_total: fire-and-forget batches that failed
	slow              metrics.CounterVec // ze_plugin_delivery_slow_batches_total: batches over DeliverySlowThreshold
	queueDepth        metrics.GaugeVec   // ze_plugin_delivery_queue_depth: current queued event count per plugin
	backpressureWaits metrics.CounterVec // ze_plugin_delivery_backpressure_waits_total: producer waits at queue ceiling

	// series holds, per plugin, the value last set on its status and
	// queue-depth gauges while deletePluginStatusLabel has not removed them.
	// A GaugeVec offers no read, so the manager keeps the value it sets:
	// HeldDownOf reads it and RestoreStopped puts a held-down plugin's series
	// back after a refused reload's rollback deleted them. Protected by
	// ProcessManager.statusMu.
	series map[instancekey.Key]gaugeSeries
}

// gaugeSeries is the value last set on one plugin's per-plugin gauges. A
// false has field is a series that does not exist: never set, or deleted.
type gaugeSeries struct {
	status        float64
	hasStatus     bool
	queueDepth    float64
	hasQueueDepth bool
}

// setStatus sets the status gauge of the plugin of key and keeps the value. The
// caller MUST hold ProcessManager.statusMu.
func (m *pluginMetrics) setStatus(key instancekey.Key, value float64) {
	m.status.With(key.Name()).Set(value)
	held := m.series[key]
	held.status, held.hasStatus = value, true
	m.series[key] = held
}

// setQueueDepth sets the queue-depth gauge of the plugin of key and keeps the
// value. The caller MUST hold ProcessManager.statusMu.
func (m *pluginMetrics) setQueueDepth(key instancekey.Key, value float64) {
	m.queueDepth.With(key.Name()).Set(value)
	held := m.series[key]
	held.queueDepth, held.hasQueueDepth = value, true
	m.series[key] = held
}

// restoreSeries sets again each gauge series of the plugin of key that held
// records as existing. The caller MUST hold ProcessManager.statusMu.
func (m *pluginMetrics) restoreSeries(key instancekey.Key, held gaugeSeries) {
	if held.hasStatus {
		m.setStatus(key, held.status)
	}
	if held.hasQueueDepth {
		m.setQueueDepth(key, held.queueDepth)
	}
}

// ProcessManager manages multiple external processes.
//
// It holds each record of a plugin under the key of that plugin, the pair of
// its network instance and its name, because two copies of one plugin have one
// name. A key that states no instance finds no process and no record, and every
// operation that changes a record refuses it with instancekey.ErrUnstated.
type ProcessManager struct {
	// configs holds exactly the plugins this manager is asked to run, one
	// entry per key (configKey): StartMore replaces a key it already holds, and
	// Unconfigure drops a key once its removal is final. Protected by mu.
	configs   []plugin.PluginConfig
	processes map[instancekey.Key]*Process

	// Respawn tracking: the times of the respawns of each plugin.
	respawnTimes map[instancekey.Key][]time.Time

	// Cumulative respawn counts, reset only by an operator's restart
	// (Enable, RestartReenabled).
	totalRespawns map[instancekey.Key]int

	// Disabled processes (respawn limit exceeded)
	disabled map[instancekey.Key]bool

	// stopped holds the record of every configured plugin that is down, and
	// why (stopped.go). A start that reaches running and a removal clear it.
	stopped map[instancekey.Key]PluginStop

	// TLS acceptor for external plugin connect-back (nil = use socketpairs).
	acceptor *ipc.PluginAcceptor

	// Plugin health metrics (nil when metrics disabled).
	pmetrics *pluginMetrics

	// statusMu is a leaf lock serializing ze_plugin_status and
	// ze_plugin_delivery_queue_depth gauge updates in wireMetrics against
	// deletePluginStatusLabel so concurrent updates cannot re-create deleted
	// gauge labels after clearMetricHooks. deliveryQueueDepth runs under
	// eventQueue.mu to serialize depth updates in queue mutation order.
	// NEVER acquire pm.mu, p.stageMu, or eventQueue.mu while holding statusMu.
	statusMu sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.RWMutex
	// respawning serializes concurrent Restart calls for the same plugin
	// without blocking readers or respawns of unrelated plugins, another copy
	// of the same plugin included. Protected by mu.
	respawning map[instancekey.Key]chan struct{}

	// stopping is true from the moment Stop signals until the next spawn clears it
	// (startConfigs). A second entry to Stop returns at once instead of waiting for
	// the engines a first entry is already waiting for. See Stop for why.
	stopping   atomic.Bool
	stopActive bool // mu fences admission while either stop owner is joining.

	// Terminal admission and unpublished owners share mu with stop ownership.
	shutdown atomic.Pointer[managerShutdown]
	spawns   sync.WaitGroup        // Add is fenced under mu before shutdown joins it.
	starting map[*Process]struct{} // Unpublished owners, protected by mu.

	// cleanupLate holds the plugins whose engine did not return within
	// pluginStopGrace at the last Stop, sorted. Protected by mu.
	cleanupLate []instancekey.Key

	// shutdownOrderFailure retains only the first ordering refusal of this
	// terminal stop. Its bounded operator message is protected by mu.
	shutdownOrderFailure *opererr.Error

	// respawnRefused is set once by RefuseRespawns when BeginDrain runs after
	// the config fence, and never cleared: the stop is terminal. Server-level
	// respawn refusal already starts earlier at SignalShutdownRequested
	// (restartPluginProcess).
	respawnRefused atomic.Bool
}

// RefuseRespawns makes every later Restart fail with ErrDaemonStopping. It is
// the manager's own terminal stop-drain guard, called by BeginDrain beside
// restartPluginProcess's stopUnderWay refusal (which already ends respawns
// from SignalShutdownRequested across the config fence, drain, and teardown).
// It MUST be called only on the stop path: nothing clears it. Safe for
// concurrent use.
func (pm *ProcessManager) RefuseRespawns() {
	pm.respawnRefused.Store(true)
}

// SetAcceptor sets the TLS acceptor for external plugin connect-back.
// Must be called before StartWithContext.
func (pm *ProcessManager) SetAcceptor(a *ipc.PluginAcceptor) {
	pm.acceptor = a
}

// SetMetricsRegistry creates plugin health metrics from the given registry.
// Must be called before StartWithContext. Nil registry disables metrics.
// Idempotent: second call is a no-op.
func (pm *ProcessManager) SetMetricsRegistry(reg metrics.Registry) {
	if reg == nil || pm.pmetrics != nil {
		return
	}
	pm.pmetrics = &pluginMetrics{
		status:            reg.GaugeVec("ze_plugin_status", "Current plugin stage (0=init, 6=running)", []string{reportSourcePlugin}),
		restarts:          reg.CounterVec("ze_plugin_restarts_total", "Total plugin restart attempts (process started)", []string{reportSourcePlugin}),
		delivered:         reg.CounterVec("ze_plugin_events_delivered_total", "Total events delivered to plugin", []string{reportSourcePlugin}),
		failed:            reg.CounterVec("ze_plugin_delivery_failures_total", "Event batches sent with no caller waiting that the plugin failed to take", []string{reportSourcePlugin}),
		slow:              reg.CounterVec("ze_plugin_delivery_slow_batches_total", "Event batches that took over 500ms to deliver to the plugin", []string{reportSourcePlugin}),
		queueDepth:        reg.GaugeVec("ze_plugin_delivery_queue_depth", "Current number of events queued for delivery to the plugin", []string{reportSourcePlugin}),
		backpressureWaits: reg.CounterVec("ze_plugin_delivery_backpressure_waits_total", "Producer waits when the plugin event delivery queue reached its ceiling", []string{reportSourcePlugin}),
		series:            make(map[instancekey.Key]gaugeSeries),
	}
}

// wireMetrics publishes the metrics callbacks of a process (metric_hooks.go).
// No-op when metrics are disabled (pm.pmetrics is nil) or the process has no
// name. Called before the process is started; the publication is atomic, so a
// later call is safe too.
func (pm *ProcessManager) wireMetrics(proc *Process) {
	if pm.pmetrics == nil {
		return
	}
	key := proc.Key()
	if key.Validate() != nil {
		return
	}
	name := key.Name()
	m := pm.pmetrics
	var hooks *processMetricHooks
	hooks = &processMetricHooks{
		stageChange: func(stage plugin.PluginStage) {
			pm.statusMu.Lock()
			defer pm.statusMu.Unlock()
			if proc.metricHooks.Load() != hooks {
				return
			}
			m.setStatus(key, float64(stage))
		},
		delivered: func() {
			m.delivered.With(name).Inc()
		},
		deliveryFailed: func() {
			m.failed.With(name).Inc()
		},
		deliverySlow: func() {
			m.slow.With(name).Inc()
		},
		deliveryQueueDepth: func(depth int) {
			pm.statusMu.Lock()
			defer pm.statusMu.Unlock()
			if proc.metricHooks.Load() != hooks {
				return
			}
			m.setQueueDepth(key, float64(depth))
		},
		deliveryBackpressure: func() {
			m.backpressureWaits.With(name).Inc()
		},
	}
	proc.metricHooks.Store(hooks)
}

// NewProcessManager creates a new process manager.
// It keeps its own copy of configs, because StartMore changes the list in
// place.
func NewProcessManager(configs []plugin.PluginConfig) *ProcessManager {
	return &ProcessManager{
		configs:       slices.Clone(configs),
		processes:     make(map[instancekey.Key]*Process),
		respawnTimes:  make(map[instancekey.Key][]time.Time),
		totalRespawns: make(map[instancekey.Key]int),
		disabled:      make(map[instancekey.Key]bool),
		stopped:       make(map[instancekey.Key]PluginStop),
		respawning:    make(map[instancekey.Key]chan struct{}),
	}
}

// Start starts all configured processes.
func (pm *ProcessManager) Start() error {
	return pm.StartWithContext(context.Background())
}

// StartWithContext starts all configured processes with the given context.
// On the first call it captures the context for use by later StartMore calls.
// Subsequent calls re-spawn pm.configs (legacy single-shot behavior); use
// StartMore to add additional configs while keeping the originals running.
func (pm *ProcessManager) StartWithContext(ctx context.Context) error {
	pm.mu.Lock()
	if pm.shutdown.Load() != nil {
		pm.mu.Unlock()
		return ErrDaemonStopping
	}
	if pm.stopActive {
		pm.mu.Unlock()
		return ErrDaemonStopping
	}
	pm.ctx, pm.cancel = context.WithCancel(ctx)
	configs := slices.Clone(pm.configs)
	pm.mu.Unlock()
	return pm.startConfigs(configs)
}

// StartMore starts the additional configs under the existing context.
// Must be called after StartWithContext (the context is captured then).
// Returns an error if the manager has not been started yet, and
// instancekey.ErrUnstated, with nothing changed, for a config with no name.
//
// A config whose key the manager already holds REPLACES the held one, in its
// place: a plugin a reload removed and added back runs, and is restarted
// (Restart), with the config it was added back with, never the stale one.
func (pm *ProcessManager) StartMore(configs []plugin.PluginConfig) error {
	pm.mu.Lock()
	if pm.shutdown.Load() != nil {
		pm.mu.Unlock()
		return ErrDaemonStopping
	}
	if pm.stopActive {
		pm.mu.Unlock()
		return ErrDaemonStopping
	}
	if pm.ctx == nil {
		pm.mu.Unlock()
		return errProcessmanagerStartmoreCalledBeforeStartwithcontext
	}
	if len(configs) == 0 {
		pm.mu.Unlock()
		return nil
	}
	for i := range configs {
		if err := configKey(&configs[i]).Validate(); err != nil {
			pm.mu.Unlock()
			return err
		}
	}
	for i := range configs {
		index := pm.configIndexLocked(configKey(&configs[i]))
		if index < 0 {
			pm.configs = append(pm.configs, configs[i])
			continue
		}
		pm.configs[index] = configs[i]
	}
	pm.mu.Unlock()
	return pm.startConfigs(configs)
}

// StartAll starts every config and answers, by the key of the plugin, the error
// of each one that did not start. Unlike StartWithContext and StartMore, one
// plugin that fails to start stops nothing: the others stay running and held,
// and the caller decides what a failure means. A config that started is
// registered like any other process; a config that failed is not. A config with
// no name is not held, and its failure is under the zero key.
//
// The daemon calls it at boot for the external plugins the config declares,
// before the full config can be parsed, so a plugin that cannot be run is an
// outcome the load reports and never the end of the plugins that did run.
//
// The first start of a manager captures ctx for every later StartMore; a
// manager already started keeps its context and ctx is not read. Configs MUST
// hold no plugin the manager already runs.
//
// environment holds the settings of the config's `environment` block
// (config.EnvironmentEntries), which the daemon has not applied to itself at
// that point: each external plugin forked here is given them for its own
// environment (Process.SetConfigEnvironment). They are kept nowhere else, so
// a Restart of the same plugin forks from the daemon's environment alone,
// which by then holds the block.
func (pm *ProcessManager) StartAll(ctx context.Context, configs []plugin.PluginConfig, environment []string) map[instancekey.Key]error {
	failures := make(map[instancekey.Key]error)
	pm.mu.Lock()
	stopping := pm.stopActive
	if pm.shutdown.Load() != nil {
		stopping = true
	}
	if stopping {
		pm.mu.Unlock()
		for i := range configs {
			failures[configKey(&configs[i])] = ErrDaemonStopping
		}
		return failures
	}
	if pm.ctx == nil {
		pm.ctx, pm.cancel = context.WithCancel(ctx)
	}
	for i := range configs {
		key := configKey(&configs[i])
		if key.Validate() != nil {
			continue // startProcess below refuses it and answers why.
		}
		if pm.configIndexLocked(key) < 0 {
			pm.configs = append(pm.configs, configs[i])
		}
	}
	pm.mu.Unlock()

	for i := range configs {
		if err := pm.startProcess(configs[i], environment); err != nil {
			failures[configKey(&configs[i])] = err
		}
	}
	return failures
}

// startConfigs spawns the given configs under pm.ctx and registers them in
// pm.processes. Used by both StartWithContext (initial spawn) and StartMore
// (incremental spawn). The shared map lets AllProcesses return every process
// regardless of which spawn phase created it.
func (pm *ProcessManager) startConfigs(configs []plugin.PluginConfig) error {
	// Every spawn is admitted and owned before Start; a failure remains owned
	// through its real process/engine join, including a terminal stop racing it.
	for _, cfg := range configs {
		if err := pm.startProcess(cfg, nil); err != nil {
			// Stop already started processes
			pm.Stop()
			return err
		}
	}

	return nil
}

// Stop stops all processes.
// Cancels context and closes connections immediately, which unblocks plugin
// reads on net.Pipe and causes prompt exit. No bye round-trip — closing the
// connection is the shutdown signal for internal plugins, and for external
// plugins too: on Linux each external plugin's superviseExit closes its
// connection when the context ends and kills its process group only if it is
// still running pluginExitGrace later; elsewhere the canceled context kills the
// group at once (newPluginShell, exitwait_*.go).
func (pm *ProcessManager) Stop() {
	pm.stop(nil, false)
}

// StopByTier seals process admission and reverses the tiers resolved from the
// sealed process snapshot. order MUST return the key of every process once in
// startup order; nil tiers request simultaneous forced stop after its
// diagnostic. No Bye is sent. One pluginStopGrace bounds all cleanup tiers.
// Unlike reusable Stop, this operation is terminal. Reentrant calls do not wait
// for themselves. The daemon owner MUST inspect ShutdownOrderFailure after this
// returns and persist any failure before its store closes. Safe for concurrent
// use.
func (pm *ProcessManager) StopByTier(order func([]plugin.PluginConfig) [][]instancekey.Key) {
	pm.stop(order, true)
}

func (pm *ProcessManager) stop(order func([]plugin.PluginConfig) [][]instancekey.Key, terminal bool) {
	engineCtx, engineCancel := context.WithTimeout(context.Background(), pluginStopGrace)
	defer engineCancel()
	// One entry owns cleanup. Reentrant calls cannot wait for their own engine;
	// during ordered stop they also MUST leave still-needed providers live.
	//
	// This is a guard, not the cure. The known re-entrant caller was a plugin engine
	// whose own shutdown reached back here (Reactor.cleanup stopping the server that
	// hosts it), and Reactor.cleanup now stops only a server it owns. The guard stays
	// because a second entry can only ever cost time: a plugin engine calling Stop on
	// its way out would otherwise wait for itself.
	// Publish the owner BEFORE any side effect can wake a failed start. That
	// start calls ordinary Stop; it must find this fence, never cancel providers.
	// No Start, process join or connect-back holds mu across a blocking operation.
	pm.mu.Lock()
	if pm.shutdown.Load() != nil {
		pm.mu.Unlock()
		return
	}
	entered := pm.stopping.Swap(true)
	if terminal {
		pm.shutdown.Store(&managerShutdown{ctx: engineCtx})
		pm.respawnRefused.Store(true)
	}
	managerCancel := pm.cancel
	if !entered {
		pm.stopActive = true
	}
	pm.mu.Unlock()
	// The terminal fence precedes diagnostics too. A reusable stop may
	// already own cleanup and never invoke this entry's resolver, but a
	// missing terminal resolver is still a real loss of dependency ordering.
	if terminal {
		if order == nil {
			pm.RecordShutdownOrderFailure(errors.New("no plugin dependency resolver was supplied"))
		}
	}
	if entered {
		return
	}
	defer func() {
		pm.mu.Lock()
		pm.stopActive = false
		pm.mu.Unlock()
	}()

	// Reusable Stop cancels the shared parent immediately. A terminal stop
	// keeps it live until every dependent has finished using its providers.
	// For internal plugins: closing engine-side net.Pipe unblocks the plugin's
	// ReadRequest, causing it to return an error and exit the event loop.
	// For external plugins: the same closed connection ends the plugin's SDK Run,
	// and on Linux its superviseExit kills the process group only when the plugin is
	// still running pluginExitGrace later (superviseExit in process.go; bounds in
	// exit_grace_norace.go and exit_grace_race.go). Elsewhere this cancel kills
	// the group at once.
	if !terminal {
		if managerCancel != nil {
			managerCancel()
		}
	}

	// Stop TLS acceptor if running (closes listener, cancels accept loop).
	if pm.acceptor != nil {
		pm.acceptor.Stop()
	}

	late := pm.joinUnpublished(engineCtx)
	processes := pm.AllProcesses()
	late = append(late, pm.stopTiers(engineCtx, processes, order, terminal)...)
	if managerCancel != nil {
		managerCancel()
	}

	// Report cleanup that missed the shared deadline; never imply it finished.
	//
	// Closing the connection unblocks a plugin's read loop at once, but the read loop
	// is not the whole engine: an engine releases what it installed AFTER its loop
	// ends, and that release can be netlink round-trips. The IKE engine's is its
	// catch-all and operator XFRM policy deletes plus a backend close (engine/runEngine), and
	// those policies are node-wide, so losing the release leaves them installed for a
	// daemon that no longer exists.
	//
	// This wait is what decides whether that release lands. It waited on the whole
	// goroutine group for 500ms and discarded its own timeout, so a slower box simply
	// lost the cleanup with nothing said: MEASURED 2026-08-17, a release delayed 700ms
	// left all eight IKE bypass policies in the kernel, and the same test failed the
	// same way in the QEMU VM at the real speed of that release
	// (test/ipsec/ipsec-teardown-leaves-nothing.ci).
	//
	// Internal plugins wait on the engine, not their delivery group: the QEMU
	// bgp delivery loop could take over 3s after its engine released everything.
	// An external consumer instead owes its real process and stderr-relay join
	// before providers close. Both waits use the same deadline, never a new grace.
	//
	// In production the bound matches the daemon shutdown budget in
	// cmd/ze/hub/main.go (3s in exit_grace_norace.go). Race builds widen
	// pluginStopGrace in exit_grace_race.go. An engine that returns promptly
	// costs nothing here.
	if len(late) > 0 {
		slices.SortFunc(late, instancekey.Key.Compare)
		late = slices.Compact(late)
		logger().Warn("plugin engine did not finish its shutdown cleanup in time, resources it installed may be left behind",
			"code", CodeDoctorPluginStopCleanupLate, "plugins", strings.Join(keyNames(late), ","), "grace", pluginStopGrace)
	}
	pm.mu.Lock()
	pm.cleanupLate = late
	pm.mu.Unlock()

	// Then the goroutine-leak wait, unchanged: the group holds the delivery loop and
	// the external-process monitor as well, and this is the "call Wait after Stop"
	// half of the Process contract rather than a cleanup guarantee. Each process gets
	// 500ms past its own exit grace: the monitor of an external plugin that ignores its
	// closed connection returns only once pluginExitGrace has killed it, and an
	// internal plugin has no such grace to wait out (stopExitGrace).
	var groupWg sync.WaitGroup
	for _, proc := range processes {
		groupWg.Add(1)
		go func(p *Process) {
			defer groupWg.Done()
			waitCtx, waitCancel := context.WithTimeout(context.Background(), p.stopExitGrace()+500*time.Millisecond)
			defer waitCancel()
			_ = p.Wait(waitCtx)
		}(proc)
	}
	groupWg.Wait()

	pm.mu.Lock()
	pm.processes = make(map[instancekey.Key]*Process)
	pm.mu.Unlock()
}

// LateCleanups answers the key of each plugin whose engine did not finish its
// shutdown cleanup within the grace at the last Stop, in the order of
// instancekey.Key.Compare; none before a Stop. The plugin server writes them to
// the last-stop record, so the next local `ze doctor` reports
// doctor-plugin-stop-cleanup-late. Safe for concurrent use.
func (pm *ProcessManager) LateCleanups() []instancekey.Key {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return slices.Clone(pm.cleanupLate)
}

// Wait waits for all processes to stop.
func (pm *ProcessManager) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		pm.mu.RLock()
		for _, proc := range pm.processes {
			_ = proc.Wait(ctx)
		}
		pm.mu.RUnlock()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Get returns the process of key at any stage (including a handshaking
// replacement), or nil if there is none or the key states no instance. Runtime
// senders MUST use GetRunning so a replacement is not sent runtime RPCs before
// StageRunning. It allocates nothing. Safe for concurrent use.
func (pm *ProcessManager) Get(key instancekey.Key) *Process {
	if key.Validate() != nil {
		return nil
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.processes[key]
}

// GetRunning returns the process of key only when it has reached
// plugin.StageRunning, or nil if absent, still in its handshake, or if the key
// states no instance. Runtime senders use this instead of Get so a handshaking
// replacement is never sent runtime calls before Stage 5 completes. It
// allocates nothing. Safe for concurrent use.
func (pm *ProcessManager) GetRunning(key instancekey.Key) *Process {
	proc := pm.Get(key)
	if proc == nil {
		return nil
	}
	if proc.Stage() != plugin.StageRunning {
		return nil
	}
	return proc
}

// Serving answers the process of the network instance scope that runs the
// registration a `<plugin>:<filter>` chain reference or a filter insertion names
// (Process.RegistrationName), at any stage. It answers ErrNoProcessServing when
// no process of that instance runs it, when registration is empty, or when the
// scope states no instance. Runtime senders MUST use RunningServing instead.
//
// The process filed under the registration's own name answers in one map
// lookup, which is the common `bus { endpoint bgp-gr { internal bgp-gr; } }` and every
// auto-loaded plugin; only an aliased block (`endpoint gr { internal bgp-gr; }`)
// walks the processes. When two blocks run the registration the walk answers
// an error naming both, because the reference cannot say which one judges the
// route. Stage 1 refuses the second such block of a plugin that declares
// filters or insertions (BlocksIn), so the error is a guard, not a path
// a running daemon takes. Safe for concurrent use.
func (pm *ProcessManager) Serving(scope instancekey.Scope, registration string) (*Process, error) {
	own, err := instancekey.New(scope, registration)
	if err != nil {
		return nil, ErrNoProcessServing
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if proc := pm.processes[own]; proc != nil && proc.registryName == registration {
		return proc, nil
	}
	var serving *Process
	for key, proc := range pm.processes {
		if proc.registryName != registration {
			continue
		}
		if key.Scope() != scope {
			continue
		}
		if serving != nil {
			return nil, AmbiguousRegistration(registration, []string{serving.Name(), proc.Name()})
		}
		serving = proc
	}
	if serving == nil {
		return nil, ErrNoProcessServing
	}
	return serving, nil
}

// RunningServing answers the process of the network instance scope running
// registration only when it has reached plugin.StageRunning. It answers
// ErrNoProcessServing when no process runs it or the one that does is still in
// its handshake. Ambiguity across multiple blocks serving registration still
// returns AmbiguousRegistration. Safe for concurrent use.
func (pm *ProcessManager) RunningServing(scope instancekey.Scope, registration string) (*Process, error) {
	proc, err := pm.Serving(scope, registration)
	if err != nil {
		return nil, err
	}
	if proc.Stage() != plugin.StageRunning {
		return nil, ErrNoProcessServing
	}
	return proc, nil
}

// BlocksIn answers the names of every process of the network instance scope
// that runs registration, sorted, and none for a scope that states no instance.
// Stage 1 asks it before a plugin's filters and insertions are accepted: more
// than one name means a chain reference to the plugin would be ambiguous. Safe
// for concurrent use.
func (pm *ProcessManager) BlocksIn(scope instancekey.Scope, registration string) []string {
	if scope.Validate() != nil {
		return nil
	}
	if registration == "" {
		return nil
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	var names []string
	for key, proc := range pm.processes {
		if proc.registryName != registration {
			continue
		}
		if key.Scope() == scope {
			names = append(names, proc.Name())
		}
	}
	slices.Sort(names)
	return names
}

// RegistrationOf returns the compiled registration identity of the configured
// endpoint of key, or empty string for a foreign external program, an unknown
// endpoint, or a key that states no instance. Works even when the endpoint is
// stopped or disabled. Safe for concurrent use.
func (pm *ProcessManager) RegistrationOf(key instancekey.Key) string {
	if key.Validate() != nil {
		return ""
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if index := pm.configIndexLocked(key); index >= 0 {
		return pm.configs[index].CompiledIdentity()
	}
	if proc := pm.processes[key]; proc != nil {
		return proc.RegistrationName()
	}
	return ""
}

// AmbiguousRegistration is the refusal of a filter reference that more than
// one plugin block serves: what is wrong, why, and the fix.
func AmbiguousRegistration(registration string, blocks []string) error {
	sorted := slices.Clone(blocks)
	slices.Sort(sorted)
	var tb textbuf.Buffer
	tb.Str("plugin blocks ")
	for i, name := range sorted {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Quoted(name)
	}
	tb.Str(" all run ").Quoted(registration).Str(", and a filter reference ").Quoted(registration + ":<filter>").
		Str(" names the plugin, not the block, so it cannot say which one judges the route; ").
		Str("keep one block that runs ").Quoted(registration).Str(" under bus { }")
	return errors.New(tb.String())
}

// Remove unregisters the stopped process of key. The plugin stays configured
// (ConfiguredKeys, Restart): a failed startup or restart handshake removes its
// process this way and records it down, and a reload's removal keeps it
// configured until the reload is accepted and Unconfigure drops it.
//
// A removed plugin is not down, so its stop record and its bus warning go
// with it, and so do the warnings it raised itself (report-issue) and its
// crash: its own source is cleared, because only the plugin could clear it.
//
// It refuses a key that states no instance.
func (pm *ProcessManager) Remove(key instancekey.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	delete(pm.processes, key)
	pm.clearStoppedLocked(key)
	report.ClearSource(key.Name())
	return nil
}

// Unconfigure drops the plugin of key from the manager's configured set once a
// reload removal is final or a rolled-back reload start ends, along with its
// respawn history, disable state, stop record, and status gauge label. It is a
// no-op when a live process is currently registered under key (for example, a
// replacement started under the same key). It refuses a key that states no
// instance. Safe for concurrent use.
func (pm *ProcessManager) Unconfigure(key instancekey.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.processes[key] != nil {
		return nil
	}
	pm.configs = slices.DeleteFunc(pm.configs, func(cfg plugin.PluginConfig) bool {
		return configKey(&cfg) == key
	})
	pm.enableLocked(key)
	pm.clearStoppedLocked(key)
	pm.deletePluginStatusLabel(key)
	return nil
}

// Add registers a process under key. Used by tests to inject mock processes.
// Wires metrics callbacks if a metrics registry is configured. It refuses a key
// that states no instance.
// A successful call transfers cleanup ownership to the manager. On refusal the
// caller retains ownership and MUST call Stop and Wait. Safe for concurrent use.
func (pm *ProcessManager) Add(key instancekey.Key, proc *Process) error {
	if err := key.Validate(); err != nil {
		return err
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.shutdown.Load() != nil {
		return ErrDaemonStopping
	}
	if pm.stopActive {
		return ErrDaemonStopping
	}
	pm.wireMetrics(proc)
	// The third spawn site, and it clears the re-entry guard for the same reason as
	// the other two: the manager now holds a process whose engine a Stop must wait for.
	pm.stopping.Store(false)
	pm.processes[key] = proc
	return nil
}

// AllProcesses returns a snapshot of all processes at every stage (including
// handshaking replacements). Runtime senders MUST use RunningProcesses instead.
// Caller may iterate and filter the returned slice without holding the lock.
// Safe for concurrent use.
func (pm *ProcessManager) AllProcesses() []*Process {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make([]*Process, 0, len(pm.processes))
	for _, proc := range pm.processes {
		result = append(result, proc)
	}
	return result
}

// RunningProcesses returns a snapshot of every process currently at
// plugin.StageRunning. Processes still in their startup or restart handshake
// are omitted so runtime senders never reach a replacement before Stage 5
// completes. Safe for concurrent use.
func (pm *ProcessManager) RunningProcesses() []*Process {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make([]*Process, 0, len(pm.processes))
	for _, proc := range pm.processes {
		if proc.Stage() == plugin.StageRunning {
			result = append(result, proc)
		}
	}
	return result
}

// processCount returns the number of running processes.
func (pm *ProcessManager) processCount() int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	count := 0
	for _, proc := range pm.processes {
		if proc.Running() {
			count++
		}
	}
	return count
}

// ConfiguredKeys returns the key of every plugin this manager is asked to run,
// once each, in the order it was first given them (NewProcessManager, then each
// StartMore). A plugin stays configured after its process ends or is disabled,
// which is what lets a reader tell a stopped plugin from an absent one.
// Unconfigure drops a plugin once a reload's removal is final or a rolled-back
// reload start ends. Safe for concurrent use.
func (pm *ProcessManager) ConfiguredKeys() []instancekey.Key {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	keys := make([]instancekey.Key, 0, len(pm.configs))
	for i := range pm.configs {
		keys = append(keys, configKey(&pm.configs[i]))
	}
	return keys
}

// ConfiguredConfigs returns a copy of every plugin configuration this manager
// currently holds, in the order of the keys of their plugins. Safe for
// concurrent use.
func (pm *ProcessManager) ConfiguredConfigs() []plugin.PluginConfig {
	pm.mu.RLock()
	configs := slices.Clone(pm.configs)
	pm.mu.RUnlock()
	slices.SortFunc(configs, func(a, b plugin.PluginConfig) int {
		return configKey(&a).Compare(configKey(&b))
	})
	return configs
}

// IsDisabled reports whether the respawn limit disabled the plugin of key
// (Restart). It is false for a key that states no instance. Safe for concurrent
// use.
func (pm *ProcessManager) IsDisabled(key instancekey.Key) bool {
	if key.Validate() != nil {
		return false
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.disabled[key]
}

// reportSourcePlugin is the report-bus source of every raise this manager
// makes. The codes are the doctor codes (diagnostic.CodeDoctorPluginCrashed,
// diagnostic.CodeDoctorPluginStopped), so `ze doctor` and the bus name one
// fault the same way.
const reportSourcePlugin = "plugin"

// RecordCrash records that the process of key ended when nothing asked it
// to, with how it ended (exitStatus) and the failure policy ze applies to it
// (policy). The engine calls it for EVERY unexpected exit, before it acts on
// the policy (Server.applyFailurePolicy,
// internal/component/plugin/server/failure_policy.go). It refuses a key that
// states no instance.
//
// It is separate from Restart because a crash and a restart are different
// events. A plugin that asked not to be started again still crashed, and an
// operator reading `ze doctor` needs that row whether or not ze acted on it.
//
// The warnings the plugin raised itself through report-issue are cleared
// here: their owner is gone and nothing else can clear them, so they would
// outlive it as stale faults. doctor-plugin-crashed and doctor-plugin-stopped
// then report the down.
//
// A process with no exit recorded within the wait is not said to have ended:
// the event says its connection closed and its process had not ended, and
// carries no exit-status detail.
func (pm *ProcessManager) RecordCrash(key instancekey.Key, exit ProcessExit, policy string) error {
	if err := key.Validate(); err != nil {
		return err
	}
	name := key.Name()
	report.ClearSource(name)
	var message textbuf.Buffer
	detail := map[string]any{"policy": policy}
	switch exit.kind {
	case exitNone:
		message.Str("plugin process exited unexpectedly: ").Str(name)
	case exitRecorded:
		message.Str("plugin process exited unexpectedly: ").Str(name).
			Str("; it ended with ").Str(exit.status)
		detail["exit-status"] = exit.status
	case exitUnrecorded:
		message.Str("plugin ").Str(name).
			Str(" closed its connection unexpectedly, and its process had not ended ").
			Str(exitStatusWaitMax.String()).Str(" later")
	}
	message.Str(", and ze applies its failure policy ").Str(policy)
	// A fork's exit status can carry a wait error's text, so the message is
	// fitted to the bus bound rather than refused. The subject is the plugin
	// name, at most 64 characters (ipc.PluginNameForm), and the fix is fixed.
	report.RaiseErrorFix(reportSourcePlugin, diagnostic.CodeDoctorPluginCrashed, name,
		report.FitMessage(message.String()), "ze show errors", detail)
	return nil
}

// Restart restarts the process of key, enforcing respawn limits. It returns the
// NEW process on success, and a nil process with a non-nil error on every other
// path.
//
// Respawns are serialized per plugin (respawning) rather than across the
// whole manager, and pm.mu is released before stopping/joining the outgoing
// generation or starting the replacement (including TLS connect-back). Readers
// (Get, GetRunning, AllProcesses, RunningProcesses, ConfiguredKeys,
// ConfiguredConfigs) and respawns of unrelated plugins never wait on another
// plugin's join or connect-back. The outgoing generation is withdrawn from
// pm.processes under pm.mu before Stop wakes its supervisor, so
// applyFailurePolicy sees Get(key) != old without blocking.
//
// The new process is published in pm.processes by startAdmitted and RETURNED
// before its startup handshake has run, so it starts at StageInit with no
// registration, no delivered config, no subscriptions, and no exclusive-role
// claim set. Runtime senders MUST read processes through RunningProcesses,
// GetRunning, or RunningServing, which omit the replacement until its handshake
// reaches StageRunning. The engine owns that handshake (Server.restartPluginReplacementMode,
// internal/component/plugin/server/reload_tx.go), and it cannot run one on a
// process this method keeps to itself.
//
// It asks NO question about whether this plugin may be restarted. Callers decide
// admission: failure-policy restarts read rpc.FailurePolicy, config-reload
// rollback restarts a CodeBroken plugin, config reloads restart configured down
// plugins, and operator restarts use RestartReenabled.
//
// Returns instancekey.ErrUnstated if the key states no instance.
// Returns ErrRespawnLimitExceeded if limit exceeded within window.
// Returns ErrProcessDisabled if process was previously disabled.
// Returns ErrProcessNotFound if the plugin is not in the configuration.
// Returns ErrDaemonStopping once RefuseRespawns or terminal stop has begun.
// Returns ErrManagerNotStarted if ProcessManager was not started (ctx is nil).
func (pm *ProcessManager) Restart(key instancekey.Key) (*Process, error) {
	return pm.restart(key, false)
}

// RestartReenabled is Restart for an operator's explicit restart command
// (`request plugin restart`). It runs every pre-spawn admission check first
// (manager started, daemon not stopping, plugin configured), and only after all
// pass atomically clears any respawn-limit disable and respawn counters under
// pm.mu before admitting the replacement. A refused call leaves disable state
// and respawn history untouched. Safe for concurrent use.
func (pm *ProcessManager) RestartReenabled(key instancekey.Key) (*Process, error) {
	return pm.restart(key, true)
}

// acquireRespawnSlot serializes concurrent respawns of the same plugin
// without blocking readers or respawns of unrelated plugins. The caller MUST
// call the returned release function once the respawn finishes.
func (pm *ProcessManager) acquireRespawnSlot(key instancekey.Key) func() {
	pm.mu.Lock()
	for {
		ch, busy := pm.respawning[key]
		if !busy {
			break
		}
		pm.mu.Unlock()
		<-ch
		pm.mu.Lock()
	}
	if pm.respawning == nil {
		pm.respawning = make(map[instancekey.Key]chan struct{})
	}
	done := make(chan struct{})
	pm.respawning[key] = done
	pm.mu.Unlock()
	return func() {
		pm.mu.Lock()
		delete(pm.respawning, key)
		close(done)
		pm.mu.Unlock()
	}
}

func (pm *ProcessManager) restart(key instancekey.Key, reenable bool) (*Process, error) {
	if err := key.Validate(); err != nil {
		return nil, err
	}
	releaseSlot := pm.acquireRespawnSlot(key)
	defer releaseSlot()

	pm.mu.Lock()
	pmLocked := true
	// Only rate/config bookkeeping and admission hold mu. Every early return
	// below precedes ownership transfer and releases that lock.
	defer func() {
		if pmLocked {
			pm.mu.Unlock()
		}
	}()

	// Check if ProcessManager was started.
	if pm.ctx == nil {
		return nil, ErrManagerNotStarted
	}

	if pm.respawnRefused.Load() {
		return nil, ErrDaemonStopping
	}
	if pm.shutdown.Load() != nil {
		return nil, ErrDaemonStopping
	}
	if pm.stopActive {
		return nil, ErrDaemonStopping
	}

	// Find config before mutating any disable or respawn state so an unknown
	// plugin is always refused without side effects.
	index := pm.configIndexLocked(key)
	if index < 0 {
		return nil, ErrProcessNotFound
	}

	// Lift disable state and respawn counters only after all pre-spawn
	// admission checks have passed, atomically under pm.mu.
	if reenable {
		pm.enableLocked(key)
	}

	// Check if already disabled.
	if pm.disabled[key] {
		return nil, ErrProcessDisabled
	}

	now := time.Now()

	// Clean up old respawn times (outside window).
	var validTimes []time.Time
	for _, t := range pm.respawnTimes[key] {
		if now.Sub(t) < RespawnWindow {
			validTimes = append(validTimes, t)
		}
	}

	// Check per-window limit.
	if len(validTimes) >= RespawnLimit {
		pm.disabled[key] = true
		pm.clearProcessCallbacks(key)
		pm.deletePluginStatusLabel(key)
		var detail textbuf.Buffer
		detail.Str("it was started ").Int(RespawnLimit).Str(" times within ").
			Str(RespawnWindow.String()).Str(", the per-window limit")
		pm.recordStoppedLocked(key, PluginStop{Cause: StopRespawnLimit, Detail: detail.String()})
		return nil, ErrRespawnLimitExceeded
	}

	// Check cumulative limit (prevents cycling indefinitely across windows).
	pm.totalRespawns[key]++
	if pm.totalRespawns[key] > MaxTotalRespawns {
		pm.disabled[key] = true
		pm.clearProcessCallbacks(key)
		pm.deletePluginStatusLabel(key)
		var detail textbuf.Buffer
		detail.Str("it was started ").Int(int64(pm.totalRespawns[key])).Str(" times, above the cumulative limit of ").
			Int(MaxTotalRespawns)
		pm.recordStoppedLocked(key, PluginStop{Cause: StopRespawnLimit, Detail: detail.String()})
		return nil, ErrRespawnLimitExceeded
	}

	// Record this respawn.
	validTimes = append(validTimes, now)
	pm.respawnTimes[key] = validTimes

	// Own the replacement before releasing mu. Ordered stop can now publish its
	// fence and wake connect-back without waiting for this caller's process join.
	newProc := pm.admitSpawnLocked(pm.configs[index])
	ctx := pm.ctx
	old := pm.processes[key]
	if old != nil {
		// Intentional retirement MUST withdraw the exact outgoing generation
		// before Stop wakes its failure-policy supervisor. It stays physically
		// owned by this admitted spawn until its real join below succeeds.
		delete(pm.processes, key)
		pm.starting[old] = struct{}{}
	}
	pmLocked = false
	pm.mu.Unlock()
	defer pm.spawns.Done()
	if old != nil {
		old.clearMetricHooks()
		old.Stop()
		joinBound := old.StopJoinBound()
		joinCtx, cancel := context.WithTimeout(context.Background(), joinBound)
		joinErr := old.Wait(joinCtx)
		cancel()
		if joinErr != nil {
			// A timed-out outgoing generation MUST remain owned for terminal
			// shutdown's join, even after the replacement occupies its slot.
			recordRestartOverlap(old, joinBound, joinErr)
		} else {
			pm.mu.Lock()
			delete(pm.starting, old)
			pm.mu.Unlock()
		}
	}
	if pm.shutdown.Load() != nil {
		pm.retireRejectedStart(newProc)
		return nil, ErrDaemonStopping
	}
	if err := pm.startAdmitted(newProc, ctx); err != nil {
		return nil, err
	}

	// A respawned process has not run its handshake yet, so the stop record
	// stays until that generation reaches running (Server.superviseProcess
	// calls ClearStoppedForRunning); a failed handshake replaces it.

	// Increment restart counter after successful start.
	if pm.pmetrics != nil {
		pm.pmetrics.restarts.With(key.Name()).Inc()
	}

	return newProc, nil
}

// clearProcessCallbacks takes the metrics callbacks back from the process of
// key (clearMetricHooks), so a dying or disabled process cannot re-create
// deleted metric labels via SetStage. MUST be called before
// deletePluginStatusLabel; caller holds pm.mu.
func (pm *ProcessManager) clearProcessCallbacks(key instancekey.Key) {
	if proc, ok := pm.processes[key]; ok {
		proc.clearMetricHooks()
	}
}

// deletePluginStatusLabel removes the per-plugin gauge labels (status and
// delivery queue depth) under leaf lock statusMu, serialized with wireMetrics's
// gauge callbacks so concurrent updates cannot re-create deleted gauge series
// after clearMetricHooks. Called when a plugin is disabled (respawn limit
// exceeded) or unconfigured. Only deletes gauges; restarts, delivered, failed,
// slow, and backpressure-wait counters are preserved for post-mortem
// monitoring (counters must not be deleted mid-lifetime as it breaks rate()
// and increase() queries).
func (pm *ProcessManager) deletePluginStatusLabel(key instancekey.Key) {
	if pm.pmetrics == nil {
		return
	}
	pm.statusMu.Lock()
	defer pm.statusMu.Unlock()
	pm.pmetrics.status.Delete(key.Name())
	pm.pmetrics.queueDepth.Delete(key.Name())
	delete(pm.pmetrics.series, key)
}

// DrainEventDelivery joins application of prior events and each live process's
// declared deferred work. It is the inbound half of `request quiesce`: the two
// reactor quiescers drain what ze owes the WIRE, and this drains what ze owes
// its PLUGINS. Processes already stopped when captured owe no work; a captured
// live process that stops during settlement fails its receipt.
//
// Without it a barrier built on quiesce is unsound in one direction. A command
// that reaches a plugin through the event rail, such as an RPKI validation
// decision returning to the adj-RIB-in, is still in the event delivery queue
// when quiesce answers, so a caller told "settled" reads state the decision
// has not reached yet.
//
// Every process is drained concurrently: they are independent, and a serial
// walk would charge the slowest plugin's timeout to each of the others.
func (pm *ProcessManager) DrainEventDelivery(ctx context.Context) error {
	pm.mu.RLock()
	procs := make([]*Process, 0, len(pm.processes))
	for _, proc := range pm.processes {
		if proc.Running() {
			procs = append(procs, proc)
		}
	}
	pm.mu.RUnlock()

	var group errgroup.Group
	for _, proc := range procs {
		group.Go(func() error { return proc.SettleEventsApplied(ctx) })
	}
	return group.Wait()
}
