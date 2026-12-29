// Design: docs/architecture/api/process-protocol.md — plugin process management
// Related: reload_tx.go — transaction coordinator wiring
// Related: config_tx_bridge.go — engine-side RPC bridge for per-plugin verify/apply events

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errNoConfigLoaderConfigured = errors.New("no config loader configured")
	errNoReactorConfigured      = errors.New("no reactor configured")
)

// affectedPlugin pairs a plugin process with the config sections that changed
// under its declared roots. Shared between reload.go (which builds the slice
// by walking WantsConfigRoots over the diff) and reload_tx.go (which converts
// it into transaction participants + diffs).
type affectedPlugin struct {
	proc      *process.Process
	sections  []rpc.ConfigSection
	projected map[rpc.SectionKey]transaction.DiffSection
}

type reloadCallerContextKey struct{}

func contextWithReloadCaller(ctx context.Context, proc *process.Process) context.Context {
	if proc == nil {
		return ctx
	}
	return context.WithValue(ctx, reloadCallerContextKey{}, proc)
}

func reloadCallerFromContext(ctx context.Context) *process.Process {
	proc, _ := ctx.Value(reloadCallerContextKey{}).(*process.Process)
	return proc
}

// txLock enforces one config transaction at a time.
// CLI/API commits are rejected when locked. A SIGHUP reload waits for the
// holder to end (ConfigTransactionDone), then runs.
//
// It also holds the handle Stop needs to stand down a running transaction.
// cancel stops it, and done reports when it has unwound. The transaction owns
// the plugin connections cleanup is about to close. Closed under it, the
// bridge reads every connection as a crashed plugin (config_tx_bridge.go,
// the conn == nil arm of subscribePhase).
type txLock struct {
	mu         sync.Mutex
	locked     bool
	holder     txHolder // The work that took the lock; zero while it is free.
	acquiredAt time.Time
	closed     bool // Terminal admission fence, captured with the in-flight owner.
	cancel     context.CancelCauseFunc
	done       chan struct{}
	acceptance *reloadAcceptance
	// configTransactions follows each participant's current configuration.
	// Only the holder of this transaction lock reads or changes it.
	configTransactions  map[string]string
	configOwner         *reloadAcceptance
	pendingCompensation *reloadAcceptance
	configGeneration    uint64 // Only the transaction holder assigns preparation generations.
	// peerDeclarationChangePending coalesces metadata changes until release,
	// before another transaction can replace the running config. Replacements
	// are bounded by configured names and retain exact process identities.
	peerDeclarationChangePending bool
	peerDeclarationReplacements  map[string]peerDeclarationReplacement
}

// tryAcquire attempts to acquire the transaction lock for a config reload, a
// commit or the rollback of one. Returns false if already held. Any other work
// MUST use tryAcquireFor, so a refusal names what really holds the lock.
func (l *txLock) tryAcquire() bool {
	_, acquired := l.tryAcquireFor(txHolder{work: txWorkConfigChange})
	return acquired
}

// tryAcquireFor attempts to acquire the transaction lock for the work holder
// names. On false it answers the work that holds the lock, read in the same
// critical section. That answer is the zero holder once shutdown closed the
// lock, which the caller MUST check first (admissionError).
func (l *txLock) tryAcquireFor(holder txHolder) (txHolder, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return txHolder{}, false
	}
	if l.locked {
		return l.holder, false
	}
	l.locked = true
	l.holder = holder
	l.acquiredAt = time.Now()
	l.done = make(chan struct{})
	return holder, true
}

// holdDuration reports how long the transaction lock has been continuously held
// as of now, or 0 when unlocked.
func (l *txLock) holdDuration(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.locked {
		return 0
	}
	if l.acquiredAt.IsZero() {
		return 0
	}
	d := now.Sub(l.acquiredAt)
	if d < 0 {
		return 0
	}
	return d
}

// acquire waits for the existing reload exclusion during lifecycle compensation.
// New operator reloads still use tryAcquire and report contention immediately.
// Work that is not a config change MUST use acquireFor.
func (l *txLock) acquire(ctx context.Context) error {
	return l.acquireFor(ctx, txHolder{work: txWorkConfigChange})
}

// acquireFor waits for the transaction lock and takes it for the work holder
// names.
func (l *txLock) acquireFor(ctx context.Context, holder txHolder) error {
	for {
		if errors.Is(l.admissionError(), transaction.ErrShutdown) {
			return transaction.ErrShutdown
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, acquired := l.tryAcquireFor(holder); acquired {
			return nil
		}
		if errors.Is(l.admissionError(), transaction.ErrShutdown) {
			return transaction.ErrShutdown
		}
		_, done := l.inFlight()
		if done == nil {
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// setCancel records the cancel function of the transaction now holding the
// lock, and marks its acceptance scope as one that entered the transaction.
// The holder calls it right after tryAcquire. The scope's own mutex is taken
// and released before l.mu, so no lock order between the two is introduced.
func (l *txLock) setCancel(cancel context.CancelCauseFunc, acceptance *reloadAcceptance) {
	if acceptance != nil {
		acceptance.mu.Lock()
		acceptance.entered = true
		acceptance.mu.Unlock()
	}
	l.mu.Lock()
	l.cancel = cancel
	l.acceptance = acceptance
	closed := l.closed
	l.mu.Unlock()
	if closed {
		// Stop may have captured the acquired lock before this handle existed.
		// Cancel outside the lock: cancellation can release the transaction.
		cancel(transaction.ErrShutdown)
	}
}

// inFlight returns the running transaction's cancel function and its done
// channel, or (nil, nil) when no transaction holds the lock. cancel is nil in
// the window between tryAcquire and setCancel. done is not nil there, so a
// caller that waits on done still covers that window.
func (l *txLock) inFlight() (context.CancelCauseFunc, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cancel, l.done
}

// deferPeerDeclarationChange transfers reconciliation to the current holder.
func (l *txLock) deferPeerDeclarationChange(s *Server, proc *process.Process) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.locked {
		return false
	}
	l.peerDeclarationChangePending = true
	if proc != nil {
		if l.peerDeclarationReplacements == nil {
			l.peerDeclarationReplacements = make(map[string]peerDeclarationReplacement)
		}
		l.peerDeclarationReplacements[proc.Name()] = peerDeclarationReplacement{server: s, proc: proc}
	}
	return true
}

// refreshPeerDeclarationReplacement preserves the current lifetime when an
// unchanged respawn follows a changed one before the transaction releases.
func (l *txLock) refreshPeerDeclarationReplacement(s *Server, proc *process.Process) {
	if proc == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, pending := l.peerDeclarationReplacements[proc.Name()]; pending {
		l.peerDeclarationReplacements[proc.Name()] = peerDeclarationReplacement{server: s, proc: proc}
	}
}

// release releases the transaction lock and wakes anyone waiting on done.
//
// A peer declaration change deferred to this holder is announced first, with
// the lock still held and l.mu not held: the listener rebuilds the BGP peers,
// which takes the reactor's lock and publishes the delivery graph back into
// this server, so holding l.mu across it would order l.mu before the
// reactor's lock. The check and the release share one critical section, so a
// change deferred after the last announce is never dropped.
func (l *txLock) release() {
	for {
		l.mu.Lock()
		if !l.peerDeclarationChangePending {
			l.peerDeclarationReplacements = nil
			break
		}
		l.peerDeclarationChangePending = false
		l.mu.Unlock()
		err := notifyPeerDeclarationsChanged()
		l.mu.Lock()
		replacements := make([]peerDeclarationReplacement, 0, len(l.peerDeclarationReplacements))
		for _, replacement := range l.peerDeclarationReplacements {
			replacements = append(replacements, replacement)
		}
		// Keep entries reachable while failed reconciliation reserves each name;
		// an unchanged concurrent respawn refreshes the exact disposal target.
		settled := err == nil && !l.peerDeclarationChangePending
		if settled {
			l.peerDeclarationReplacements = nil
		}
		l.mu.Unlock()
		if err != nil {
			for _, replacement := range replacements {
				replacement.refuse(err)
			}
		} else if settled {
			for _, replacement := range replacements {
				replacement.admit()
			}
		}
	}
	defer l.mu.Unlock()
	if l.done != nil {
		close(l.done)
		l.done = nil
	}
	l.cancel = nil
	l.acceptance = nil
	l.acquiredAt = time.Time{}
	l.holder = txHolder{}
	l.locked = false
}

// txLockHoldDuration reports how long the config transaction lock has been
// continuously held as of now, for the daemon liveness watchdog probe.
func (s *Server) txLockHoldDuration(now time.Time) time.Duration {
	return s.reload.holdDuration(now)
}

// ConfigTransactionDone returns a channel that closes when the config
// transaction holding the lock ends, with success or failure, or nil when no
// transaction holds it. A SIGHUP reload refused with ErrReloadInProgress waits
// on it and then runs, so the end of the holder starts the queued reload.
// Safe for concurrent use.
func (s *Server) ConfigTransactionDone() <-chan struct{} {
	_, done := s.reload.inFlight()
	return done
}

// ErrReloadInProgress is returned when a config reload is attempted while
// another is already running. Callers can check this with errors.Is to
// decide whether to queue the reload (SIGHUP) or reject it (CLI/API).
var ErrReloadInProgress = errors.New("config reload already in progress")

// ConfigLoader loads a new config tree and its judged candidate plugin
// selection from disk or another source.
// Set on Server.configLoader before calling ReloadFromDisk.
type ConfigLoader func() (map[string]any, []plugin.PluginConfig, error)

// FullReloadFunc runs the hub-level reload path for commits triggered through RPC.
// It includes plugin transactions plus ConfigProvider, engine, and subsystem refresh.
type FullReloadFunc func(context.Context) error

// SetConfigLoader sets the function used by ReloadFromDisk to load the config tree.
func (s *Server) SetConfigLoader(loader ConfigLoader) {
	s.configLoader = loader
}

// SetFullReloadFunc sets the function used by daemon-reload RPC when the hub is wired.
func (s *Server) SetFullReloadFunc(fn FullReloadFunc) {
	s.fullReload = fn
}

// hasFullReloadFunc reports whether a hub-level reload hook has been set.
func (s *Server) hasFullReloadFunc() bool {
	return s.fullReload != nil
}

// reloadFull runs the hub-level reload hook.
func (s *Server) reloadFull(ctx context.Context) error {
	if s.fullReload == nil {
		return errNoConfigLoaderConfigured
	}
	return s.fullReload(ctx)
}

// HasConfigLoader reports whether a config loader has been set.
// Used by SIGHUP handler to decide between coordinator path and direct reload.
func (s *Server) HasConfigLoader() bool {
	return s.configLoader != nil
}

// ReloadFromDisk loads the config from the configured loader and triggers reload.
// Returns error if the loader is not set, parsing fails, or reload fails.
func (s *Server) ReloadFromDisk(ctx context.Context) error {
	if s.configLoader == nil {
		return errNoConfigLoaderConfigured
	}

	newTree, selection, err := s.configLoader()
	if err != nil {
		return fmt.Errorf("config parse error: %w", err)
	}

	return s.reloadConfig(ctx, newTree, selection, true, nil)
}

// ReloadConfig orchestrates config reload across all config-interested plugins,
// keeping the server's current running plugin selection.
// Follows verify→apply protocol: all plugins must verify before any apply.
// Returns nil if there are no changes, or if verify→apply succeeds.
// Returns error if verify fails for any plugin, or if a reload is already in progress.
func (s *Server) ReloadConfig(ctx context.Context, newTree map[string]any) error {
	return s.reloadConfig(ctx, newTree, nil, false, nil)
}

// ReloadConfigWithSelection orchestrates config reload across all
// config-interested plugins using selection, the candidate plugin selection
// the config loader judged (declared bus endpoints merged with the process's
// --plugin list, with no dependencies expanded).
func (s *Server) ReloadConfigWithSelection(ctx context.Context, newTree map[string]any, selection []plugin.PluginConfig) error {
	return s.reloadConfig(ctx, newTree, selection, true, nil)
}

// txShutdownGrace bounds how long Stop waits for a canceled transaction to
// unwind before it closes the plugin connections anyway. A canceled
// transaction emits no event and returns on its next select, so this is a
// backstop and not a budget. It matches the daemon's own 3-second shutdown
// budget (cmd/ze/hub/main.go, stopCtx). A shutdown that can hang forever on a
// stuck reload is worse than the noise the wait removes.
const txShutdownGrace = 3 * time.Second

// stopTransaction cancels the in-flight config transaction, if there is one,
// and waits for it to unwind. Stop calls it BEFORE cleanup closes the plugin
// connections, because the transaction is still using them.
//
// The cause is transaction.ErrShutdown, which is what makes the orchestrator
// skip its rollback and its broken-plugin restart (rollback_context.go,
// canceledByShutdown). Cancellation alone would not: an apply interrupted for
// any other reason must still roll back.
//
// A transaction already rolling back is stood down too, including one whose
// context an ordinary deadline ended first: the cancel function ends the
// transaction's shutdown scope (transaction.WithShutdownScope), which the
// rollback context watches, so the acknowledgement wait and the rollback RPCs
// end and no CodeBroken plugin is restarted.
func (s *Server) stopTransaction(grace time.Duration) {
	cancel, done := s.reload.closeAdmission()
	if done == nil {
		return
	}
	logger().Info("shutdown: canceling in-flight config transaction")
	if cancel != nil {
		cancel(transaction.ErrShutdown)
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		stopTransactionLate(grace)
	}
}

// reloadConfig is the internal implementation of reload. When hasSelection is true, candidateSelection is
// the exact selection the config loader judged and is never replaced by
// s.config.Plugins.
func (s *Server) reloadConfig(ctx context.Context, newTree map[string]any, candidateSelection []plugin.PluginConfig, hasSelection bool, inputOperations []transaction.ConfigOperation) (result error) {
	restore := restoreReloadFrom(ctx)
	if s.drainBegan.Load() {
		return transaction.ErrShutdown
	}
	// Prevent concurrent reloads via transaction lock.
	if !s.reload.tryAcquire() {
		return s.reload.admissionError()
	}
	if s.filterRestore.Load() != nil {
		s.reload.release()
		return errors.New("a filter restore needs settlement before configuration can change")
	}
	// A direct server reload accepts at return. The hub supplies an outer
	// scope that keeps this transaction pending through its later steps.
	ctx, acceptReload := s.DeferReloadAcceptance(ctx)
	// Publish the cancel handle so Stop can stand this transaction down
	// instead of pulling the plugin connections out from under it. The scope
	// keeps that true after ctx itself has ended: a rollback runs detached
	// from a caller deadline, and a later ErrShutdown still reaches it.
	ctx, cancelTx := transaction.WithShutdownScope(ctx)
	acceptance, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	s.reload.setCancel(cancelTx, acceptance)
	if restore != nil {
		restore.transactionActive.Store(true)
		if acceptance != nil {
			acceptance.mu.Lock()
			acceptance.filterRestore = restore
			acceptance.mu.Unlock()
		}
		restore.admission.onRelease = func() {
			if restore.releaseState != nil {
				restore.releaseState()
			}
			s.filterRestore.CompareAndSwap(restore, nil)
		}
		s.filterRestore.Store(restore)
		defer func() {
			if !restore.cutover {
				restore.transactionActive.Store(false)
				restore.admission.Finish(false)
			} else if result != nil {
				restore.transactionActive.Store(false)
			}
		}()
	}
	var prepared []configPrepared
	var applied, startupPublished bool
	defer func() {
		var incomplete *transaction.IncompleteRollbackError
		uncertain := s.reload.pendingCompensation() != nil || errors.As(result, &incomplete) || errors.Is(result, transaction.ErrShutdown)
		// A failed startup can already have published its candidate. An
		// outer abort restores it after the inner attempt returns.
		awaitRestoration := startupPublished && s.reload.configOwner() == acceptance && !uncertain
		if result == nil || awaitRestoration {
			for i := range prepared {
				prepared[i].reconciled = applied
				prepared[i].rejected = result != nil
			}
			acceptance.mu.Lock()
			acceptance.prepared = append(acceptance.prepared, prepared...)
			acceptance.mu.Unlock()
		} else {
			cleanup, cancel := context.WithTimeout(acceptance.lifetime, reloadCompletionBudget)
			if uncertain {
				cleanup = context.WithValue(cleanup, configRestorationIncompleteKey{}, true)
			}
			result = opererr.Join(result, completeConfigPreparations(cleanup, prepared, false))
			cancel()
		}
		if result == nil {
			s.reload.setConfigTransactions(reloadTransactionIDs(ctx))
			s.claimReloadOwnership(acceptance)
		}
		cancelTx(nil)
		s.reload.release()
		result = opererr.Join(result, acceptReload(result == nil))
	}()
	if err := context.Cause(ctx); err != nil {
		return err
	}

	if s.reactor == nil {
		return errNoReactorConfigured
	}
	// A revert and an abort bring the earlier config back. The reactor removes
	// what stands in its way, where it refuses a config the operator chose.
	if transaction.ReloadOriginFrom(ctx).Cause != transaction.ReloadApplies {
		defer s.beginConfigReturn()()
	}
	if acceptance.schemaErr != nil {
		return acceptance.schemaErr
	}
	if restore != nil {
		operations, err := restore.operations(acceptance.schema)
		if err != nil {
			return err
		}
		inputOperations = append(inputOperations, operations...)
	}
	retryingRestore := s.reload.pendingCompensation() != nil
	if err := s.retryReloadCompensation(); err != nil {
		return err
	}
	if retryingRestore {
		ctx = context.WithValue(ctx, configRuntimeReconciledKey{}, true)
	}
	if err := s.retryRemovalRecovery(s.Context()); err != nil {
		return fmt.Errorf("pending plugin removal recovery: %w", err)
	}
	// Retries and unrelated changes accept the participants restored above too.
	s.seedReloadTransactions(ctx)
	var err error
	prepared, err = s.prepareConfig(ctx, newTree)
	if err != nil {
		return err
	}

	logger().InfoContext(ctx, "config reload started")
	// Every plugin the running state holds down is recorded as it is now,
	// before this reload records any auto-load reason, so a rejected scope
	// restores the running state's reason with the rest (holdDownOnReject).
	if pm := s.procManager.Load(); pm != nil {
		s.holdDownOnReject(ctx, pm.ConfiguredConfigs(), false)
	}

	// The running config, less the peers `create bgp peer` built that the
	// candidate does not declare: the candidate was read from a file they are
	// not in yet, so their absence from it is no removal. SetConfigTree keeps
	// them in the tree that replaces this one.
	running := s.reactor.ReloadRunning(newTree)

	diff, pluginDiff := config.DiffConfigViews(running, newTree)
	hasDiff := len(diff.Added)+len(diff.Removed)+len(diff.Changed) > 0
	if !hasDiff && len(inputOperations) == 0 {
		downPlugins, err := s.reloadRestartDownNames(s.procManager.Load(), nil)
		if err != nil {
			return fmt.Errorf("config reload: order down plugins: %w", err)
		}
		if len(downPlugins) == 0 {
			if trace := reloadTraceFrom(ctx); trace != nil {
				trace.recordTx("no-op", nil)
			}
			logger().InfoContext(ctx, "config reload: no changes")
			return nil // No changes
		}
		if err := s.restartDownPluginsForReload(ctx, downPlugins); err != nil {
			return err
		}
		if trace := reloadTraceFrom(ctx); trace != nil {
			trace.recordTx("no-op", nil)
		}
		logger().InfoContext(ctx, "config reload: restarted down plugins", "plugins", downPlugins)
		return nil
	}

	if trace := reloadTraceFrom(ctx); trace != nil {
		trace.recordRoots(changedRootsFromDiff(diff))
	}

	// A return to an earlier configuration is not compared with the one it
	// replaces: what the operator tried must not hold Ze in the trial.
	previous := running
	if transaction.ReloadOriginFrom(ctx).Cause != transaction.ReloadApplies {
		previous = nil
	}
	if errs := config.RunCandidateVerifiers(previous, newTree); len(errs) > 0 {
		return config.JoinPluginConfigVerifyErrors(errs)
	}

	logger().DebugContext(ctx, "config reload diff",
		"added", len(diff.Added), "removed", len(diff.Removed), "changed", len(diff.Changed))

	busCfg, busCfgErr := plugin.ExtractBusConfigFromMap(newTree)
	if busCfgErr != nil {
		return fmt.Errorf("bus config verify: %w", busCfgErr)
	}
	if err := s.RefuseChangedEndpointRIBTo(busCfg); err != nil {
		return err
	}
	// Expose candidate bus config and tree during reactor.VerifyConfig so
	// dissemination and RIB-policy verification reads the candidate bus rules
	// rather than the stale running bus config, then restore immediately until
	// the apply phase installs them.
	prevVerifyBusCfg := s.BusConfig()
	prevVerifyBusTree := s.currentBusConfigTree()
	s.SetBusConfig(busCfg)
	s.SetBusConfigTree(newTree)
	verifyErr := s.reactor.VerifyConfig(newTree)
	s.SetBusConfig(prevVerifyBusCfg)
	s.SetBusConfigTree(prevVerifyBusTree)
	if verifyErr != nil {
		return fmt.Errorf("reactor config verify: %w", verifyErr)
	}
	if errs := config.VerifyPluginConfigMapTransition(previous, newTree); len(errs) > 0 {
		refusal := config.JoinPluginConfigVerifyErrors(errs)
		raiseReloadRefused(reloadRefusalMessage(
			"plugin configuration verification rejected the candidate, so ze keeps the configuration it was running",
			nil, refusal), refusal)
		return refusal
	}

	// Collect added and removed config keys for writer judgement, auto-load,
	// and deferred stop (after verify+apply succeeds). Stopping plugins before
	// the transaction is proven risks divergence: if verify/apply fails, the
	// stopped plugins are gone and cannot be restarted with their old config.
	var addedKeys []string
	if len(diff.Added) > 0 {
		addedKeys = make([]string, 0, len(diff.Added))
		for k := range diff.Added {
			addedKeys = append(addedKeys, k)
		}
	}
	var removedKeys []string
	if len(diff.Removed) > 0 {
		removedKeys = make([]string, 0, len(diff.Removed))
		for k := range diff.Removed {
			removedKeys = append(removedKeys, k)
		}
	}

	preflightStopped := s.collectReloadStopProcesses(running, newTree, addedKeys, removedKeys, candidateSelection, hasSelection)
	if caller := reloadCallerFromContext(ctx); caller != nil && preflightStopped[caller.Name()] {
		return fmt.Errorf("config reload would stop calling plugin %q", caller.Name())
	}

	// Restart configured down plugins not removed by the candidate before
	// building the affected set, so each participates in verify and apply of
	// any change to its config roots. A failure refuses the reload before
	// anything of the candidate is applied.
	downPlugins, err := s.reloadRestartDownNames(s.procManager.Load(), preflightStopped)
	if err != nil {
		return fmt.Errorf("config reload: order down plugins: %w", err)
	}
	if len(downPlugins) > 0 {
		if err := s.restartDownPluginsForReload(ctx, downPlugins); err != nil {
			return err
		}
	}

	// Read before auto-load, whose startup can publish a runtime and so drop
	// the created peers the candidate declares. Every record below hands over
	// these marks, the ones the prior tree held.
	created := s.reactor.CreatedPeers()

	// Auto-load plugins for newly added config sections, newly held ConfigNeeds,
	// and the reload data-plane writer judgement. The judgement runs on remove-
	// only diffs too: removing the only FIB block while a route producer remains
	// must start the selected data plane's writer (AC-6, AC-20).
	var autoLoaded []string
	var deferredAutoLoad []AutoLoadedEndpoint
	if hasDiff {
		// Startup can publish a newly constructed runtime before verify/apply,
		// and a detaching runtime leaves its map behind, so the reload owns the
		// prior map as soon as the running tree moved, whether startup succeeded
		// or not. A startup that moved nothing leaves nothing to compensate: a
		// refusal before any apply never touches the reactor, and the scope's
		// last applied tree stays the one an earlier reload recorded.
		authority := s.reactor.GetConfigTree()
		var autoLoadErr error
		autoLoaded, deferredAutoLoad, autoLoadErr = s.autoLoadForReload(
			ctx, running, newTree, addedKeys, removedKeys, candidateSelection, hasSelection, preflightStopped,
		)
		if !reflect.DeepEqual(authority, s.reactor.GetConfigTree()) {
			startupPublished = true
			recordReloadCompensation(ctx, running, newTree, nil, created)
		}
		if autoLoadErr != nil {
			return autoLoadErr
		}
		// A reactor that the return itself started does not know of it yet. Returns nest.
		if transaction.ReloadOriginFrom(ctx).Cause != transaction.ReloadApplies {
			defer s.beginConfigReturn()()
		}
	}

	// Newly auto-loaded routing plugins carrying DeferRoutingActivate have
	// already received newTree in Stage 2 OnConfigure and wait for distance-
	// ordered staggered SendRoutingActivate after the transaction and
	// management hook settle. Exclude them from affected, the decomposing
	// plugins joined below included, so they do not receive a duplicate apply
	// in place of their activation.
	allAutoLoaded := slices.Clone(autoLoaded)
	deferredRoutingSet := make(map[string]bool)
	deferredRoutingNames := s.appendDeferredRoutingNames(nil, deferredRoutingSet, autoLoaded)

	// An input operation enrolls its owner independently of the section diff.
	var affected []affectedPlugin
	inputOwners := make(map[string]bool, len(inputOperations))
	for i := range inputOperations {
		inputOwners[inputOperations[i].Owner] = true
	}

	pm := s.procManager.Load()
	if pm != nil {
		for _, proc := range pm.AllProcesses() {
			if deferredRoutingSet[proc.Name()] {
				continue
			}
			reg := proc.Registration()
			if reg == nil || len(reg.WantsConfigRoots) == 0 {
				continue
			}

			sections, projected, err := reloadConfigSections(acceptance.schema.Projection(proc.Name()), running, newTree, pluginDiff, reg)
			if err != nil {
				return opererr.Join(err, s.autoStopPluginNames(allAutoLoaded))
			}

			if len(sections) > 0 || inputOwners[proc.Name()] {
				affected = append(affected, affectedPlugin{proc: proc, sections: sections, projected: projected})
			}
		}
	}

	// A change of a root no running plugin declares still owes a transaction
	// when a decomposer named that root as a further root it plans from.
	joinDecomposers := hasDiff && len(affected) > 0
	if hasDiff && !joinDecomposers {
		further, err := readFurtherRoots(running, newTree)
		if err != nil {
			return opererr.Join(err, s.autoStopPluginNames(allAutoLoaded))
		}
		joinDecomposers = len(readersOfChangedRoots(further)) > 0
	}
	if joinDecomposers {
		affected = appendDecomposingPlugins(pm, affected, deferredRoutingSet)
	}

	var removedInstances []networkinstance.Instance
	if hasDiff {
		var rErr error
		removedInstances, rErr = networkinstance.RemovedOrTableChangedInstances(
			config.PluginConfigMap(running),
			config.PluginConfigMap(newTree),
		)
		if rErr != nil {
			return opererr.Join(fmt.Errorf("detect removed network instances: %w", rErr), s.autoStopPluginNames(allAutoLoaded))
		}
	}
	if len(removedInstances) > 0 {
		affected = appendSectionRetirePlugins(pm, affected, deferredRoutingSet)
	}

	if joinDecomposers && len(affected) == 0 {
		if err := planWithoutParticipants(ctx, running, newTree); err != nil {
			return opererr.Join(err, s.autoStopPluginNames(allAutoLoaded))
		}
	}

	if len(affected) == 0 && len(inputOperations) == 0 {
		if trace := reloadTraceFrom(ctx); trace != nil {
			trace.recordTx("no-op", nil)
		}
		if preHook := preTeardownHookFrom(ctx); preHook != nil {
			preUndo, preErr := preHook(ctx)
			if preErr != nil {
				return opererr.Join(preErr, s.autoStopPluginNames(allAutoLoaded))
			}
			acceptance.setPreTeardownUndo(preUndo)
		}
		if mgmtHook := managementApplyHookFrom(ctx); mgmtHook != nil {
			mgmtUndo, mgmtErr := mgmtHook(ctx)
			if mgmtErr != nil {
				return opererr.Join(mgmtErr, acceptance.runPreTeardownUndo(ctx), s.autoStopPluginNames(allAutoLoaded))
			}
			acceptance.setManagementUndo(mgmtUndo)
		}
		recordReloadCompensation(ctx, running, newTree, nil, created)
		prevBusCfg := s.BusConfig()
		var prevBusTree map[string]any
		if p := s.busConfigTree.Load(); p != nil {
			prevBusTree = *p
		}
		s.SetBusConfig(busCfg)
		s.SetBusConfigTree(newTree)
		deferReactorDiff := len(deferredRoutingNames) > 0 || len(deferredAutoLoad) > 0
		if !deferReactorDiff {
			if err := s.reactor.ApplyConfigDiff(newTree); err != nil {
				s.SetBusConfig(prevBusCfg)
				s.SetBusConfigTree(prevBusTree)
				return opererr.Join(fmt.Errorf("reactor config apply: %w", err), s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
			}
		}
		// No plugins care about these changes. Recompute orphan ownership after
		// auto-load, stop removed config owners and displaced FIB writers, start
		// any same-name FIB endpoint replacements, activate deferred routing
		// plugins in distance order, then update the running config.
		logger().Info("config reload: no affected plugins, updating config")
		if err := s.stopCollectedProcesses(s.collectReloadStopProcesses(running, newTree, addedKeys, removedKeys, candidateSelection, hasSelection)); err != nil {
			s.SetBusConfig(prevBusCfg)
			s.SetBusConfigTree(prevBusTree)
			s.RefreshDeliveryGraph()
			return opererr.Join(err, s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
		}
		s.reattributeAutoLoadReasons(newTree)
		if len(deferredAutoLoad) > 0 {
			s.recordAutoLoadReasons(deferredAutoLoad)
			startedDeferred, err := s.startAutoLoadedWithMode(ctx, autoLoadedConfigs(deferredAutoLoad), newTree, false, true)
			if err != nil {
				s.SetBusConfig(prevBusCfg)
				s.SetBusConfigTree(prevBusTree)
				s.RefreshDeliveryGraph()
				return opererr.Join(err, s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
			}
			allAutoLoaded = append(allAutoLoaded, startedDeferred...)
			deferredRoutingNames = s.appendDeferredRoutingNames(deferredRoutingNames, deferredRoutingSet, startedDeferred)
		}
		if len(deferredRoutingNames) > 0 {
			if err := s.activateRoutingNames(ctx, deferredRoutingNames, newTree, s.RoutingStagger()); err != nil {
				s.SetBusConfig(prevBusCfg)
				s.SetBusConfigTree(prevBusTree)
				s.RefreshDeliveryGraph()
				return opererr.Join(fmt.Errorf("config reload routing activate: %w", err), s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
			}
			s.sendPostStartupToNames(deferredRoutingNames)
		}
		if deferReactorDiff {
			if err := s.reactor.ApplyConfigDiff(newTree); err != nil {
				s.SetBusConfig(prevBusCfg)
				s.SetBusConfigTree(prevBusTree)
				s.RefreshDeliveryGraph()
				return opererr.Join(fmt.Errorf("reactor config apply: %w", err), s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
			}
		}
		s.reactor.SetConfigTree(newTree)
		applied = true
		if hasSelection {
			s.setRunningSelection(candidateSelection, true)
		}
		s.RefreshDeliveryGraph()
		return nil
	}

	// Transaction path: drive the stream-based TxCoordinator via an RPC
	// bridge that translates per-plugin verify/apply events into the
	// existing SDK callback RPCs. The bridge collects acks back onto the
	// stream so the orchestrator's state machine (tiered deadlines,
	// reverse-tier rollback, broken plugin restart) can run unchanged.
	//
	// Crash handling moves from three hand-rolled checkpoints to the
	// bridge's lookupProcess + Conn() checks, which translate missing or
	// closed connections into verify-failed / apply-failed / rollback-ok
	// (CodeBroken) acks; the orchestrator reacts to those acks via the
	// same state machine it uses for real plugin-reported failures.
	// Install the candidate bus config and tree BEFORE runTxCoordinator so
	// plugin verify/apply operations (in particular BGP peer reconciliation
	// resolving dissemination owners and compiled RIB policy) read the
	// candidate bus rules instead of the stale running bus config. Any failure
	// restores prevBusCfg/prevBusTree (and records them in reload compensation
	// for post-commit abort).
	prevBusCfg := s.BusConfig()
	prevBusTree := s.currentBusConfigTree()
	s.SetBusConfig(busCfg)
	s.SetBusConfigTree(newTree)
	logger().InfoContext(ctx, "config reload: verify+apply phase", "plugins", len(affected))
	if err := s.runTxCoordinatorWithDeferred(ctx, affected, deferredRoutingNames, pluginDiff, running, newTree, inputOperations...); err != nil {
		s.SetBusConfig(prevBusCfg)
		s.SetBusConfigTree(prevBusTree)
		if errors.Is(err, transaction.ErrShutdown) {
			// Not a failure: Stop stood this transaction down. A WARN here
			// would say the reload was refused when it was interrupted.
			// The auto-loaded plugins below are not stopped either, because
			// cleanup is about to kill those processes.
			logger().InfoContext(ctx, "config reload: canceled by shutdown", "error", err)
			return err
		}
		if s.deliveryGraph.Load() != nil {
			s.RefreshDeliveryGraph()
		}
		// The transaction's error cannot tell a plugin's verify refusal from
		// a plugin that did not answer, a planning refusal or an apply that
		// rolled back: each reaches here as text. So the line carries the
		// reload code, never config-plugin-verify.
		logger().WarnContext(ctx, "config reload: transaction failed", "error", err,
			"code", CodeDoctorConfigReloadRefused)
		if len(autoLoaded) > 0 {
			logger().InfoContext(ctx, "config reload: stopping auto-loaded plugins after failed transaction", "plugins", autoLoaded)
			err = opererr.Join(err, s.autoStopPluginNames(autoLoaded))
		}
		report.RaiseErrorContext(ctx, serverEventSource, CodeDoctorConfigReloadRefused, configReloadSubject,
			report.FitMessage(reloadRefusalMessage(
				"the configuration transaction did not commit, so ze rolls the change back and keeps the configuration it was running",
				nil, err)),
			reloadRefusalFix(err))
		coverTransactionEvents(ctx)
		return err
	}
	// Deferred routing plugins started before runTxCoordinatorWithDeferred
	// already ran SendRoutingActivate inside Phase 5b in unified ascending
	// (distance, name) order with continuous stagger alongside running routing
	// protocols. Keep their names so post-startup fires once stop/deferred steps
	// settle.
	txActivatedRouting := slices.Clone(deferredRoutingNames)
	deferredRoutingNames = nil
	recordReloadCompensationWithBus(ctx, running, newTree, affected, created, prevBusCfg, prevBusTree)

	// Transaction committed. Recompute against the post-auto-load process set
	// so new dependents keep shared dependencies alive.
	if err := s.stopCollectedProcesses(s.collectReloadStopProcesses(running, newTree, addedKeys, removedKeys, candidateSelection, hasSelection)); err != nil {
		s.SetBusConfig(prevBusCfg)
		s.SetBusConfigTree(prevBusTree)
		if s.deliveryGraph.Load() != nil {
			s.RefreshDeliveryGraph()
		}
		return opererr.Join(err, s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
	}
	s.reattributeAutoLoadReasons(newTree)
	if len(deferredAutoLoad) > 0 {
		s.recordAutoLoadReasons(deferredAutoLoad)
		startedDeferred, err := s.startAutoLoadedWithMode(ctx, autoLoadedConfigs(deferredAutoLoad), newTree, false, true)
		if err != nil {
			s.SetBusConfig(prevBusCfg)
			s.SetBusConfigTree(prevBusTree)
			if s.deliveryGraph.Load() != nil {
				s.RefreshDeliveryGraph()
			}
			return opererr.Join(err, s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
		}
		allAutoLoaded = append(allAutoLoaded, startedDeferred...)
		deferredRoutingNames = s.appendDeferredRoutingNames(deferredRoutingNames, deferredRoutingSet, startedDeferred)
	}
	if len(deferredRoutingNames) > 0 {
		if err := s.activateRoutingNames(ctx, deferredRoutingNames, newTree, s.RoutingStagger()); err != nil {
			s.SetBusConfig(prevBusCfg)
			s.SetBusConfigTree(prevBusTree)
			if s.deliveryGraph.Load() != nil {
				s.RefreshDeliveryGraph()
			}
			return opererr.Join(fmt.Errorf("config reload routing activate: %w", err), s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
		}
		s.sendPostStartupToNames(deferredRoutingNames)
	}
	if len(txActivatedRouting) > 0 {
		s.sendPostStartupToNames(txActivatedRouting)
	}

	if err := s.reactor.ApplyConfigDiff(newTree); err != nil {
		s.SetBusConfig(prevBusCfg)
		s.SetBusConfigTree(prevBusTree)
		if s.deliveryGraph.Load() != nil {
			s.RefreshDeliveryGraph()
		}
		return opererr.Join(fmt.Errorf("reactor config apply: %w", err), s.compensateReload(ctx), s.autoStopPluginNames(allAutoLoaded))
	}
	// Update running config tree after the orchestrator commits. Plugins
	// have already persisted their per-root state via apply; reconciling
	// the reactor's config view happens last so the BGP peer reconcile
	// step sees every other plugin's apply in place.
	s.reactor.SetConfigTree(newTree)
	applied = true
	if hasSelection {
		s.setRunningSelection(candidateSelection, true)
	}
	s.RefreshDeliveryGraph()
	logger().InfoContext(ctx, "config reload completed")
	return nil
}

// appendDeferredRoutingNames appends any process names from started whose live
// registration carries DeferRoutingActivate: true into names and seen.
func (s *Server) appendDeferredRoutingNames(names []string, seen map[string]bool, started []string) []string {
	pm := s.procManager.Load()
	if pm == nil {
		return names
	}
	if len(started) == 0 {
		return names
	}
	for _, name := range started {
		if seen[name] {
			continue
		}
		if proc := pm.Get(name); proc != nil {
			if reg := proc.Registration(); reg != nil && reg.DeferRoutingActivate {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// reloadRestartDownNames returns the configured down plugins that reloadConfig
// restarts before verifying and applying the candidate, ordered by dependency
// tiers (selectedPluginGraph + registry.TopologicalGraphTiers).
//
// A plugin holding a stop record is excluded when:
//   - removed includes it (the candidate removes the plugin);
//   - a live process already holds its manager slot;
//   - it is a never-started boot-dropped optional-only plugin still listed in
//     s.optionalLeftOut (stays on the optional-drop path unless the candidate
//     needs it via configuredDownEndpoint / autoLoadForReload).
func (s *Server) reloadRestartDownNames(pm *process.ProcessManager, removed map[string]bool) ([]string, error) {
	// refuse-by-default: guards reloadConfig -- a server without a process manager holds no down plugins to restart
	if pm == nil {
		return nil, nil
	}
	stopped := pm.StoppedNames()
	// refuse-by-default: guards reloadConfig -- with no stop records every configured plugin is already running
	if len(stopped) == 0 {
		return nil, nil
	}
	configs := pm.ConfiguredConfigs()
	configByName := make(map[string]plugin.PluginConfig, len(configs))
	for i := range configs {
		configByName[configs[i].Name] = configs[i]
	}
	selected := make([]plugin.PluginConfig, 0, len(stopped))
	for _, name := range stopped {
		if removed[name] {
			continue
		}
		if pm.Get(name) != nil {
			continue
		}
		if s.isNeverStartedBootOptionalDrop(pm, name) {
			continue
		}
		cfg, configured := configByName[name]
		if !configured {
			continue
		}
		selected = append(selected, cfg)
	}
	// refuse-by-default: guards reloadConfig -- every stop record belonged to a removed, running, or boot-dropped optional plugin
	if len(selected) == 0 {
		return nil, nil
	}
	tiers, err := registry.TopologicalGraphTiers(selectedPluginGraph(selected))
	if err != nil {
		return nil, err
	}
	ordered := make([]string, 0, len(selected))
	for _, tier := range tiers {
		ordered = append(ordered, tier...)
	}
	return ordered, nil
}

// isNeverStartedBootOptionalDrop reports whether name is a boot-dropped
// optional-only plugin still carrying its initial boot handshake-failure stop
// record. Such a plugin stays on the optional-drop path until a reload needs
// it or an operator restarts it.
func (s *Server) isNeverStartedBootOptionalDrop(pm *process.ProcessManager, name string) bool {
	if !s.inOptionalLeftOut(name) {
		return false
	}
	stop, down := pm.StopOf(name)
	if !down {
		return false
	}
	return stop.Cause == process.StopHandshakeFailed
}

// inOptionalLeftOut reports whether boot left out name as an optional-only
// plugin (startup_optional.go).
func (s *Server) inOptionalLeftOut(name string) bool {
	for _, left := range s.optionalLeftOut {
		if left.name == name {
			return true
		}
	}
	return false
}

// restartDownPluginsForReload restarts every configured down plugin in names
// through restartPluginReplacementMode (reenable = false). A respawn-limit disable
// is never lifted by a reload. On any failure it logs and raises
// doctor-config-reload-refused and returns an operator error naming the
// plugin, why, and `ze request plugin restart <name>`.
func (s *Server) restartDownPluginsForReload(ctx context.Context, names []string) error {
	pm := s.procManager.Load()
	for _, name := range names {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		replacement, err := s.restartPluginReplacementMode(name, false)
		if err != nil {
			if errors.Is(err, process.ErrDaemonStopping) {
				logger().InfoContext(ctx, "config reload: down plugin restart canceled by shutdown",
					"plugin", name, "error", err)
				return err
			}
			refusal := reloadDownPluginFailure(name, err)
			logger().WarnContext(ctx, "config reload: restarting down plugin failed",
				"plugin", name, "error", refusal, "code", CodeDoctorConfigReloadRefused)
			raiseReloadRefused(reloadRefusalMessage(
				"down plugin "+name+" could not be started, so ze keeps the configuration it was running",
				[]string{name}, refusal), refusal)
			return refusal
		}
		if pm != nil {
			if replacement != nil {
				pm.ClearStoppedForRunning(replacement)
			}
		}
	}
	return nil
}

// reloadDownPluginFailure builds the operator error for a down plugin that
// reloadConfig could not start, preserving err in its chain and naming the
// plugin, why, and `ze request plugin restart <name>`.
func reloadDownPluginFailure(name string, err error) *opererr.Error {
	if errors.Is(err, errReplacedCleanupLate) {
		return opererr.Wrap(err,
			"config reload refused: down plugin "+name+" cannot be started while its stopped process still owes cleanup",
			"a new process cannot take the plugin's name until its stopped process finishes cleanup, so ze keeps the configuration it was running; "+
				process.DaemonRestartLastResort(),
			process.RestartCommand(name))
	}
	if errors.Is(err, process.ErrProcessDisabled) {
		return reloadDownPluginRespawnLimitFailure(name, err)
	}
	if errors.Is(err, process.ErrRespawnLimitExceeded) {
		return reloadDownPluginRespawnLimitFailure(name, err)
	}
	return opererr.Wrap(err,
		"config reload refused: down plugin "+name+" did not start",
		"ze refuses to commit a configuration while a configured plugin cannot start, so ze keeps the configuration it was running; "+
			"correct the failure and run the restart command, or remove the plugin from the configuration",
		process.RestartCommand(name))
}

func reloadDownPluginRespawnLimitFailure(name string, err error) *opererr.Error {
	return opererr.Wrap(err,
		"config reload refused: down plugin "+name+" is disabled by the respawn limit",
		"a config reload never lifts a respawn-limit disable, so ze keeps the configuration it was running; "+
			"correct why the plugin exited and run the restart command, or remove the plugin from the configuration",
		process.RestartCommand(name))
}

func changedRootsFromDiff(diff *config.ConfigDiff) []string {
	if diff == nil {
		return nil
	}
	roots := make([]string, 0, len(diff.Added)+len(diff.Removed)+len(diff.Changed))
	addKey := func(k string) {
		root, _, _ := strings.Cut(k, config.PathSep)
		if root != "" {
			roots = append(roots, root)
		}
	}
	for k := range diff.Added {
		addKey(k)
	}
	for k := range diff.Removed {
		addKey(k)
	}
	for k := range diff.Changed {
		addKey(k)
	}
	return roots
}

// appendDecomposingPlugins adds every running plugin that decomposes a config
// root and is not already in the affected list, carrying no section.
//
// A plugin joins here because what it owes this commit can be decided by
// ANOTHER root's change. An address that moves between interfaces changes the
// `interface` root, leaves the binder's own config byte for byte identical,
// and still requires the binder to stop before the address goes and start
// after it arrives (docs/architecture/config/apply-ordering.md). A decomposer
// can also name further roots it plans from, and it is asked when one of those
// changed. A plugin the transaction never heard of cannot be asked, and cannot
// be sent the operations it answers with.
//
// It joins with no sections, so the orchestrator's filterDiffs finds it no
// diff, sends it no verify and no apply event, and synthesizes it no coarse
// node. Nothing reaches it but the per-operation events for the operations it
// emits, so a commit that disturbs nothing costs it nothing.
//
// A plugin in deferredRouting never joins. This reload started it on the
// candidate, and it takes part through its routing activation instead
// (runTxCoordinatorWithDeferred). A joined plugin gets no activation: BGP added
// by a reload would apply its peers behind the start barrier only activation
// opens, and the reload would complete with no peer ever dialed.
//
// The list is not built here. Each plugin DECLARED that it decomposes, in its
// own registration, so no central enumeration of binders exists to go stale
// (ai/rules/principles.md).
func appendDecomposingPlugins(pm *process.ProcessManager, affected []affectedPlugin, deferredRouting map[string]bool) []affectedPlugin {
	if pm == nil {
		return affected
	}
	joined := make(map[string]struct{}, len(affected))
	for _, ap := range affected {
		joined[ap.proc.Name()] = struct{}{}
	}
	for _, proc := range pm.AllProcesses() {
		if _, exists := joined[proc.Name()]; exists {
			continue
		}
		if deferredRouting[proc.Name()] {
			continue
		}
		reg := proc.Registration()
		if reg == nil || !declaresDecomposition(reg.ConfigOperations) {
			continue
		}
		affected = append(affected, affectedPlugin{proc: proc})
	}
	return affected
}

// declaresDecomposition reports whether any of a plugin's config operation
// declarations asks to decompose its root.
func declaresDecomposition(decls []rpc.ConfigOperationDecl) bool {
	for _, decl := range decls {
		if decl.Decompose {
			return true
		}
	}
	return false
}

func appendSectionRetirePlugins(pm *process.ProcessManager, affected []affectedPlugin, deferredRouting map[string]bool) []affectedPlugin {
	if pm == nil {
		return affected
	}
	joined := make(map[string]struct{}, len(affected))
	for _, ap := range affected {
		joined[ap.proc.Name()] = struct{}{}
	}
	for _, proc := range pm.AllProcesses() {
		if _, exists := joined[proc.Name()]; exists {
			continue
		}
		if deferredRouting[proc.Name()] {
			continue
		}
		reg := proc.Registration()
		if reg == nil {
			continue
		}
		if !declaresSectionRetire(reg.ConfigOperations) {
			continue
		}
		affected = append(affected, affectedPlugin{proc: proc})
	}
	return affected
}

func declaresSectionRetire(decls []transaction.ConfigOperationDecl) bool {
	for _, decl := range decls {
		if decl.Decompose {
			continue
		}
		if slices.Contains(decl.Operations, transaction.OperationSectionRetire) {
			return true
		}
	}
	return false
}

// rootHasChanges returns true if the diff contains changes under the given root.
// Checks config key paths: "bgp" matches "bgp", "bgp/peer", "bgp/peer/foo", etc.
//
// It also matches a key that is an ANCESTOR of the root and whose value holds
// the root's subtree. config.DiffMaps records a wholly added or removed subtree
// as one key, so adding `traffic { usage { ... } }` to a config with no traffic
// block puts only "traffic" in diff.Added, and deleting the whole `ddos` block
// puts only "ddos" in diff.Removed. A plugin declaring "traffic/usage" or
// "ddos/local" is reached through that ancestor or not at all.
func rootHasChanges(diff *config.ConfigDiff, root string) bool {
	if root == "*" {
		return len(diff.Added) > 0 || len(diff.Removed) > 0 || len(diff.Changed) > 0
	}

	prefix := root + config.PathSep
	for k, v := range diff.Added {
		if k == root || strings.HasPrefix(k, prefix) {
			return true
		}
		if _, ok := rootUnderAncestor(k, v, root); ok {
			return true
		}
	}
	for k, v := range diff.Removed {
		if k == root || strings.HasPrefix(k, prefix) {
			return true
		}
		if _, ok := rootUnderAncestor(k, v, root); ok {
			return true
		}
	}
	for k, pair := range diff.Changed {
		if k == root || strings.HasPrefix(k, prefix) {
			return true
		}
		if _, ok := rootUnderAncestor(k, pair.Old, root); ok {
			return true
		}
		if _, ok := rootUnderAncestor(k, pair.New, root); ok {
			return true
		}
	}
	return false
}

// rootUnderAncestor answers the value root holds inside value, when key is a
// proper ancestor of root ("traffic" for "traffic/usage") and value, the
// ancestor's subtree, holds every segment between them. ok is false when key is
// not an ancestor of root or the subtree does not reach it.
func rootUnderAncestor(key string, value any, root string) (any, bool) {
	rest, isAncestor := strings.CutPrefix(root, key+config.PathSep)
	if !isAncestor {
		return nil, false
	}
	for seg := range strings.SplitSeq(rest, config.PathSep) {
		m, isMap := value.(map[string]any)
		if !isMap {
			return nil, false
		}
		next, found := m[seg]
		if !found {
			return nil, false
		}
		value = next
	}
	return value, true
}

// wildcardConfigRoot is the declared root meaning "every root in this reload".
// It never groups diff keys (it is not a real path); expandWildcardRoots resolves
// it to the concrete section roots once those exist.
const wildcardConfigRoot = "*"

// diffRootData groups diff entries by their top-level root key.
type diffRootData struct {
	added   map[string]any
	removed map[string]any
	changed map[string]any
}

// buildDiffSections converts a config.ConfigDiff into per-root ConfigDiffSections,
// grouping flat config keys by their top-level root ("bgp/peer/foo" -> "bgp").
//
// declaredRoots are the config roots the reload's participants actually declared.
// A key is grouped under EVERY declared root that equals it or is a whole-segment
// path prefix of it, and falls back to its top-level root when no declared root
// claims it.
//
// The declared-root pass exists because the transaction orchestrator matches a
// participant to its diff by EXACT map lookup -- filterDiffs does
// `allDiffs[root]` for each of Participant.ConfigRoots
// (internal/component/config/transaction/orchestrator.go:487-503) -- and both
// runVerify (:340-344) and runApply (:397-401) `continue` past any participant
// whose filtered diff is empty.
//
// Grouping solely by top-level root therefore made every plugin with a NESTED
// config root unreconfigurable by SIGHUP: reload.go put it in `affected`
// (rootHasChanges is prefix-aware, :297-319) and built a correctly-scoped verify
// section for it, but the diff was filed under "ddos" while the participant
// declared "ddos/local", so the exact lookup missed, the orchestrator skipped it
// for verify AND apply, and the reload reported success having told the plugin
// nothing. Eight plugins declare nested roots today: ddos/{detect,local,observe,
// flowspec,flowtriq}, anomaly/{detect,shape}, traffic/usage. It surfaced as
// test/plugin/ddos-transit-forward-drop.ci Phase B, where a SIGHUP flipping
// `ddos { local { forward-mitigation false } }` left the old value mitigating.
//
// Filing a key under every matching declared root (via matchingDeclaredRoots,
// matching whole path segments) ensures that when both a parent root (such as
// "interface") and a nested child root (such as "interface/wireguard") are
// declared by separate participants, neither steals the other's reload diffs.
func buildDiffSections(diff *config.ConfigDiff, declaredRoots []string) []rpc.ConfigDiffSection {
	roots := make(map[string]*diffRootData)

	ensure := func(root string) *diffRootData {
		if r, ok := roots[root]; ok {
			return r
		}
		r := &diffRootData{
			added:   make(map[string]any),
			removed: make(map[string]any),
			changed: make(map[string]any),
		}
		roots[root] = r
		return r
	}

	for k, v := range diff.Added {
		active := config.ActiveConfigValue(v)
		for _, root := range matchingDeclaredRoots(k, declaredRoots) {
			ensure(root).added[k] = active
		}
	}
	for k, v := range diff.Removed {
		active := config.ActiveConfigValue(v)
		for _, root := range matchingDeclaredRoots(k, declaredRoots) {
			ensure(root).removed[k] = active
		}
	}
	for k, v := range diff.Changed {
		if owner, private := inactiveDiffOwner(k, v); private {
			if owner != "" {
				for _, root := range matchingDeclaredRoots(owner, declaredRoots) {
					ensure(root)
				}
			}
			continue
		}
		pair := config.DiffPair{Old: config.ActiveConfigValue(v.Old), New: config.ActiveConfigValue(v.New)}
		for _, root := range matchingDeclaredRoots(k, declaredRoots) {
			ensure(root).changed[k] = pair
		}
	}

	// A key that is an ANCESTOR of a declared root ("traffic" for
	// "traffic/usage") carries that root's whole subtree, because
	// config.DiffMaps records a wholly added or removed subtree as one key.
	// The ancestor stays filed under its own root above; the declared root
	// also gets its part, keyed by the root itself, or the orchestrator's
	// exact lookup misses it exactly as it did before the declared-root pass.
	// A type change at the ancestor is an add or a removal for the root when
	// only one side holds it.
	for _, root := range declaredRoots {
		if root == "" || root == wildcardConfigRoot {
			continue
		}
		for k, v := range diff.Added {
			if sub, ok := rootUnderAncestor(k, v, root); ok {
				ensure(root).added[root] = config.ActiveConfigValue(sub)
			}
		}
		for k, v := range diff.Removed {
			if sub, ok := rootUnderAncestor(k, v, root); ok {
				ensure(root).removed[root] = config.ActiveConfigValue(sub)
			}
		}
		for k, pair := range diff.Changed {
			if _, private := inactiveDiffOwner(k, pair); private {
				continue
			}
			oldSub, inOld := rootUnderAncestor(k, pair.Old, root)
			newSub, inNew := rootUnderAncestor(k, pair.New, root)
			switch {
			case inOld && inNew:
				ensure(root).changed[root] = config.DiffPair{Old: config.ActiveConfigValue(oldSub), New: config.ActiveConfigValue(newSub)}
			case inNew:
				ensure(root).added[root] = config.ActiveConfigValue(newSub)
			case inOld:
				ensure(root).removed[root] = config.ActiveConfigValue(oldSub)
			}
		}
	}

	sections := make([]rpc.ConfigDiffSection, 0, len(roots))
	for root, data := range roots {
		s := rpc.ConfigDiffSection{Root: root}
		if len(data.added) > 0 {
			j, err := json.Marshal(data.added)
			if err != nil {
				logger().Error("config reload: marshal diff added", "root", root, "error", err,
					"code", diagnostic.CodeDoctorInternalDefect)
				raiseServerEvent(diagnostic.CodeDoctorInternalDefect, root, "config reload: marshal diff added: "+err.Error())
			} else {
				s.Added = string(j)
			}
		}
		if len(data.removed) > 0 {
			j, err := json.Marshal(data.removed)
			if err != nil {
				logger().Error("config reload: marshal diff removed", "root", root, "error", err,
					"code", diagnostic.CodeDoctorInternalDefect)
				raiseServerEvent(diagnostic.CodeDoctorInternalDefect, root, "config reload: marshal diff removed: "+err.Error())
			} else {
				s.Removed = string(j)
			}
		}
		if len(data.changed) > 0 {
			j, err := json.Marshal(data.changed)
			if err != nil {
				logger().Error("config reload: marshal diff changed", "root", root, "error", err,
					"code", diagnostic.CodeDoctorInternalDefect)
				raiseServerEvent(diagnostic.CodeDoctorInternalDefect, root, "config reload: marshal diff changed: "+err.Error())
			} else {
				s.Changed = string(j)
			}
		}
		sections = append(sections, s)
	}

	return sections
}

// inactiveDiffOwner strips only the final private marker before grouping a
// semantic intent change. A same-named map entry or its descendants are data.
func inactiveDiffOwner(path string, pair config.DiffPair) (string, bool) {
	last := strings.LastIndex(path, config.PathSep)
	name := path[last+1:]
	private := config.IsInactiveMemberMetadata(name, pair.Old)
	if !private {
		private = config.IsInactiveMemberMetadata(name, pair.New)
	}
	if !private {
		return "", false
	}
	if last < 0 {
		// Invalid root metadata cannot become a public section root.
		return "", true
	}
	return path[:last], true
}

// topLevelRoot extracts the first segment of a config key path.
// "bgp/peer/foo" → "bgp", "environment" → "environment".
func topLevelRoot(key string) string {
	root, _, _ := strings.Cut(key, config.PathSep)
	return root
}

// matchingDeclaredRoots returns every declared root that equals key or is a
// whole-segment path prefix of key, falling back to the key's top-level root
// when no declared root matches.
//
// Filing a key under every matching declared root (not only the longest) ensures
// that a plugin owning a nested root (for example "interface/wireguard") never
// starves the plugin owning its ancestor root ("interface") during reload: both
// plugins' exact-match FilterDiffs lookups receive the diff.
func matchingDeclaredRoots(key string, declaredRoots []string) []string {
	var matched []string
	for _, root := range declaredRoots {
		if root == "" || root == wildcardConfigRoot {
			continue
		}
		if key != root && !strings.HasPrefix(key, root+config.PathSep) {
			continue
		}
		if !slices.Contains(matched, root) {
			matched = append(matched, root)
		}
	}
	if len(matched) == 0 {
		return []string{topLevelRoot(key)}
	}
	return matched
}
