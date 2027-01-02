// Design: docs/architecture/api/process-protocol.md -- internal Server lock hierarchy and state encapsulation
// Overview: server.go -- Server struct embedding these lock-owning sub-structs
// Related: reload.go, startup_removal.go, dispatch_route.go, doctor_worker.go, drain.go, drift.go, runtime_inspect.go

package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Server lock hierarchy (outermost to innermost; never invert):
//
//  1. Server.lifecycleMu — serializes Start, final startup publication, and
//     terminal Stop admission. Never held across config transactions, IPC, or
//     the sub-struct locks below.
//  2. reloadCoordinator.txLock — config transaction exclusion (one active
//     config transaction, reload, restart, or removal recovery at a time).
//     Acquired before restartControllers, removalTracker.mu,
//     Server.deliveryGraphMu, and routeInstallTable. txLock.mu is a short-hold
//     leaf mutex never held across callbacks or peer-declaration notifications.
//  3. removalTracker.mu — provisional removal tracking, active Configure
//     authority scopes, unconfigure-on-accept, and held-down-on-reject sets.
//     Leaf mutex: never held across IPC, txLock, or lifecycleMu.
//  4. Server.deliveryGraphMu — serializes DeliveryGraph read-modify-write
//     refreshes and atomic publications. Released before participant filter
//     worker wakeups.
//  5. routeInstallTable.applyMu -> routeInstallTable.mu — applyMu serializes
//     Loc-RIB batch application with ownership recording; applyMu MUST always
//     be acquired before mu.
//  6. Independent leaf locks (never acquire any other Server lock while held):
//     reloadCoordinator.reloadGen.mu, doctorWorkerPool.mu, drainTracker.mu,
//     driftRegistry.mu, inspectTracker.mu, filterPushPool.mu,
//     roleGraphCache.mu, acceptedExternalSet.mu, coordinatorSlot.mu,
//     runtimeFamilyRegistry.mu, Server.loadedPluginsMu,
//     runningSelectionState.mu, advertisedClaimRegistry.mu, busCatalogState.mu.
//
// All sub-structs are zero-value safe so &Server{} literals in tests work
// without calling NewServer.

// reloadCoordinator owns config transaction exclusion, applied-configuration
// generation counters, read-preview compile accounting, reload history, and
// watchdog stall threshold overrides. Safe for concurrent use.
type reloadCoordinator struct {
	txLock              txLock
	appliedGen          atomic.Uint64
	readPreviewCompiles atomic.Uint64
	reloadGen           reloadGeneration
	txLockStallOverride atomic.Int64
}

// removalTracker owns provisional plugin removals, active Configure authority
// scopes, processless unconfigure-on-accept entries, and held-down-on-reject
// records. Safe for concurrent use.
type removalTracker struct {
	mu                  sync.Mutex
	removals            map[*process.Process]*pluginRemoval
	unconfigureOnAccept map[*reloadAcceptance]map[string]struct{}
	heldDownOnReject    map[*reloadAcceptance]map[string]*heldDownPlugin
	configureConfigs    map[*process.Process]configureConfig
}

// routeInstallTable tracks forked-plugin Loc-RIB route ownership and RPC
// counters. Lock order: applyMu MUST be acquired before mu.
// Safe for concurrent use.
type routeInstallTable struct {
	applyMu           sync.Mutex
	mu                sync.Mutex
	installedByPlugin map[string]map[routeKey]struct{}
	metricOnce        sync.Once
	installRPCs       metrics.CounterVec
}

// doctorWorkerPool holds one doctor check worker per live plugin generation
// that declared DoctorChecks, plus a broadcast channel waking callers waiting
// for startup worker registration. Safe for concurrent use.
type doctorWorkerPool struct {
	mu      sync.Mutex
	workers map[*process.Process]*doctorWorker
	notify  chan struct{}
}

// drainTracker holds one stop-drain caller per live plugin generation whose
// registration declared a DrainBudget, plus a broadcast channel waking an
// instance drain that waits for a caller to be registered. Safe for concurrent
// use.
type drainTracker struct {
	mu      sync.Mutex
	callers map[*process.Process]*drainCaller
	notify  chan struct{}
}

// driftRegistry tracks per-process Stage 1 declared drift subsystems and prunes
// retired generations against live process slots. byPlugin holds the last
// declaration of each configured plugin by its name, and outlives the process that
// made it. Safe for concurrent use.
type driftRegistry struct {
	mu         sync.Mutex
	subsystems map[*process.Process][]string
	manual     map[*process.Process]map[string]string
	byPlugin   map[string][]string
}

// inspectTracker bounds per-process in-flight runtime-inspect requests and
// removes retired process entries as soon as their count reaches zero.
// Safe for concurrent use.
type inspectTracker struct {
	mu       sync.Mutex
	inFlight map[*process.Process]int
}

// filterPushPool owns the long-lived participant filter notification workers
// (at most one per running endpoint connection) and joins them on Stop.
// Safe for concurrent use.
type filterPushPool struct {
	mu      sync.Mutex
	workers map[string]*participantFilterWorker
	wg      sync.WaitGroup
	stopped bool
}

// roleGraphCache retains the shared dissemination role graphs for the live
// generation ([0]) and the generation it just replaced ([1]). Its mutex is
// never held across a graph compile. Safe for concurrent use.
type roleGraphCache struct {
	mu     sync.Mutex
	graphs [2]*sharedRoleGraph
}

// acceptedExternalSet stores external bus endpoints accepted in the server's
// running configuration generation. Safe for concurrent use.
type acceptedExternalSet struct {
	mu      sync.RWMutex
	targets map[string]plugin.PluginConfig
}

// coordinatorSlot guards reads and writes of the active startup tier
// coordinator. Safe for concurrent use.
type coordinatorSlot struct {
	mu          sync.Mutex
	coordinator *plugin.StartupCoordinator
}

// runtimeFamilyRegistry records dynamic address families committed per plugin
// so unregistering a stopped plugin cleans up its batch. Safe for concurrent use.
type runtimeFamilyRegistry struct {
	mu       sync.Mutex
	families map[string][]family.FamilyRegistration
}

// runningSelectionState holds the judged candidate plugin selection of the
// configuration the server currently runs. Safe for concurrent use.
type runningSelectionState struct {
	mu        sync.RWMutex
	selection []plugin.PluginConfig
	set       bool
}

// advertisedClaimRegistry tracks exclusive-role claims keyed by
// claimScope{instance, token} to single-name process claimants.
// Safe for concurrent use.
type advertisedClaimRegistry struct {
	mu     sync.Mutex
	claims map[claimScope]map[string]bool
}

// busCatalogState stores each live plugin's Stage 1 Sends declarations for
// Stage 2 BusCatalog assembly. Safe for concurrent use.
type busCatalogState struct {
	mu            sync.Mutex
	declaredSends map[string][]rpc.MessageSendDecl
}

// --- reloadCoordinator ---

func (c *reloadCoordinator) tryAcquire() bool {
	return c.txLock.tryAcquire()
}

func (c *reloadCoordinator) tryAcquireFor(holder txHolder) (txHolder, bool) {
	return c.txLock.tryAcquireFor(holder)
}

func (c *reloadCoordinator) acquire(ctx context.Context) error {
	return c.txLock.acquire(ctx)
}

func (c *reloadCoordinator) acquireFor(ctx context.Context, holder txHolder) error {
	return c.txLock.acquireFor(ctx, holder)
}

func (c *reloadCoordinator) release() {
	c.txLock.release()
}

func (c *reloadCoordinator) admissionError() error {
	return c.txLock.admissionError()
}

func (c *reloadCoordinator) closeAdmission() (context.CancelCauseFunc, <-chan struct{}) {
	return c.txLock.closeAdmission()
}

func (c *reloadCoordinator) setCancel(cancel context.CancelCauseFunc, acceptance *reloadAcceptance) {
	c.txLock.setCancel(cancel, acceptance)
}

func (c *reloadCoordinator) inFlight() (context.CancelCauseFunc, <-chan struct{}) {
	return c.txLock.inFlight()
}

func (c *reloadCoordinator) holdDuration(now time.Time) time.Duration {
	return c.txLock.holdDuration(now)
}

func (c *reloadCoordinator) deferPeerDeclarationChange(s *Server, proc *process.Process) bool {
	return c.txLock.deferPeerDeclarationChange(s, proc)
}

func (c *reloadCoordinator) refreshPeerDeclarationReplacement(s *Server, proc *process.Process) {
	c.txLock.refreshPeerDeclarationReplacement(s, proc)
}

func (c *reloadCoordinator) pendingPeerDeclarationReplacement(name string) (peerDeclarationReplacement, bool) {
	c.txLock.mu.Lock()
	current, pending := c.txLock.peerDeclarationReplacements[name]
	c.txLock.mu.Unlock()
	return current, pending
}

func (c *reloadCoordinator) clearPeerDeclarationReplacementIf(name string, proc *process.Process) {
	c.txLock.mu.Lock()
	if c.txLock.peerDeclarationReplacements[name].proc == proc {
		delete(c.txLock.peerDeclarationReplacements, name)
	}
	c.txLock.mu.Unlock()
}

func (c *reloadCoordinator) hasPendingPeerDeclarationReplacement(name string) bool {
	c.txLock.mu.Lock()
	_, pending := c.txLock.peerDeclarationReplacements[name]
	c.txLock.mu.Unlock()
	return pending
}

func (c *reloadCoordinator) acceptanceScope() *reloadAcceptance {
	c.txLock.mu.Lock()
	scope := c.txLock.acceptance
	c.txLock.mu.Unlock()
	return scope
}

func (c *reloadCoordinator) unsettledState() (locked bool, holder txHolder, pendingComp bool, owner *reloadAcceptance) {
	c.txLock.mu.Lock()
	locked = c.txLock.locked
	holder = c.txLock.holder
	pendingComp = c.txLock.pendingCompensation != nil
	owner = c.txLock.configOwner
	c.txLock.mu.Unlock()
	return locked, holder, pendingComp, owner
}

func (c *reloadCoordinator) holderSnapshot() txHolder {
	c.txLock.mu.Lock()
	holder := c.txLock.holder
	c.txLock.mu.Unlock()
	return holder
}

func (c *reloadCoordinator) setInFlightForTest(cancel context.CancelCauseFunc, done chan struct{}) {
	c.txLock.mu.Lock()
	c.txLock.done = done
	c.txLock.cancel = cancel
	c.txLock.mu.Unlock()
}

func (c *reloadCoordinator) configOwner() *reloadAcceptance {
	c.txLock.mu.Lock()
	owner := c.txLock.configOwner
	c.txLock.mu.Unlock()
	return owner
}

func (c *reloadCoordinator) setConfigOwner(owner *reloadAcceptance) {
	c.txLock.mu.Lock()
	c.txLock.configOwner = owner
	c.txLock.mu.Unlock()
}

func (c *reloadCoordinator) pendingCompensation() *reloadAcceptance {
	c.txLock.mu.Lock()
	pending := c.txLock.pendingCompensation
	c.txLock.mu.Unlock()
	return pending
}

func (c *reloadCoordinator) setPendingCompensation(pending *reloadAcceptance) {
	c.txLock.mu.Lock()
	c.txLock.pendingCompensation = pending
	c.txLock.mu.Unlock()
}

func (c *reloadCoordinator) finishCompensation(pending, previous *reloadAcceptance) {
	c.txLock.mu.Lock()
	if c.txLock.pendingCompensation == pending {
		c.txLock.pendingCompensation = nil
	}
	c.txLock.configOwner = previous
	c.txLock.mu.Unlock()
	c.appliedGen.Add(1)
}

func (c *reloadCoordinator) nextConfigGeneration() uint64 {
	c.txLock.configGeneration++
	return c.txLock.configGeneration
}

func (c *reloadCoordinator) configTransactionsClone() map[string]string {
	return maps.Clone(c.txLock.configTransactions)
}

func (c *reloadCoordinator) setConfigTransactions(txs map[string]string) {
	c.txLock.configTransactions = txs
}

func (c *reloadCoordinator) currentConfigTransactions() map[string]string {
	return c.txLock.configTransactions
}

func (c *reloadCoordinator) advanceAppliedGen() {
	c.appliedGen.Add(1)
}

func (c *reloadCoordinator) appliedGeneration() uint64 {
	return c.appliedGen.Load()
}

func (c *reloadCoordinator) incReadPreviewCompiles() {
	c.readPreviewCompiles.Add(1)
}

func (c *reloadCoordinator) readPreviewCompileCount() uint64 {
	return c.readPreviewCompiles.Load()
}

func (c *reloadCoordinator) markReloadProcessed(applied bool) {
	c.reloadGen.mark(applied)
}

func (c *reloadCoordinator) markReloadProcessedWithRecord(rec ReloadRecord) uint64 {
	return c.reloadGen.markWithRecord(rec)
}

func (c *reloadCoordinator) reloadStatusWithOp() (generation uint64, outcome string, at time.Time, opID string) {
	return c.reloadGen.statusWithOp()
}

func (c *reloadCoordinator) reloadHistory(limit int, opID string) []ReloadRecord {
	return c.reloadGen.snapshotHistory(limit, opID)
}

func (c *reloadCoordinator) setStallThreshold(d time.Duration) {
	c.txLockStallOverride.Store(int64(d))
}

func (c *reloadCoordinator) stallLimit(defaultLimit time.Duration) time.Duration {
	if override := time.Duration(c.txLockStallOverride.Load()); override > 0 {
		return override
	}
	return defaultLimit
}

// --- removalTracker ---

func (t *removalTracker) bindConfigureConfig(procs []*process.Process, selected configureConfig) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, proc := range procs {
		if _, exists := t.configureConfigs[proc]; exists {
			return fmt.Errorf("plugin %q already owns a Configure scope", proc.Name())
		}
	}
	if t.configureConfigs == nil {
		t.configureConfigs = make(map[*process.Process]configureConfig, len(procs))
	}
	for _, proc := range procs {
		t.configureConfigs[proc] = selected
	}
	return nil
}

func (t *removalTracker) clearConfigureConfig(procs []*process.Process) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, proc := range procs {
		delete(t.configureConfigs, proc)
	}
}

func (t *removalTracker) configureConfigFor(proc *process.Process) (configureConfig, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	selected, scoped := t.configureConfigs[proc]
	return selected, scoped
}

func (t *removalTracker) configureConfigTreeForBridge(bridge *rpc.DirectBridge) (map[string]any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for proc, selected := range t.configureConfigs {
		if proc.Bridge() != bridge {
			continue
		}
		if selected.tree == nil {
			return nil, errors.New("configure scope has no selected authority")
		}
		return selected.tree, nil
	}
	return nil, errors.New("connection owns no Configure authority scope")
}

func (t *removalTracker) configuresCandidateForBridge(bridge *rpc.DirectBridge) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for proc, selected := range t.configureConfigs {
		if proc.Bridge() == bridge {
			return selected.candidate
		}
	}
	return false
}

func (t *removalTracker) selectRunningConfigureConfig(proc *process.Process) configureConfig {
	t.mu.Lock()
	defer t.mu.Unlock()
	selected := t.configureConfigs[proc]
	selected.tree = selected.running
	selected.candidate = false
	t.configureConfigs[proc] = selected
	return selected
}

func (t *removalTracker) addUnconfigureOnAccept(scope *reloadAcceptance, name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unconfigureOnAccept == nil {
		t.unconfigureOnAccept = make(map[*reloadAcceptance]map[string]struct{})
	}
	names := t.unconfigureOnAccept[scope]
	if names == nil {
		names = make(map[string]struct{})
		t.unconfigureOnAccept[scope] = names
	}
	names[name] = struct{}{}
}

func (t *removalTracker) isPending(proc *process.Process) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.removals[proc] != nil
}

func (t *removalTracker) isPendingByName(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for proc := range t.removals {
		if proc.Name() == name {
			return true
		}
	}
	return false
}

func (t *removalTracker) lookup(proc *process.Process) *pluginRemoval {
	t.mu.Lock()
	attempt := t.removals[proc]
	t.mu.Unlock()
	return attempt
}

func (t *removalTracker) isRemovedForScope(proc *process.Process, scope *reloadAcceptance) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	attempt := t.removals[proc]
	return attempt != nil && attempt.scope == scope && attempt.stopped
}

func (t *removalTracker) beginRemoval(proc *process.Process, scope *reloadAcceptance, provisional bool) (attempt *pluginRemoval, started, awaitingRecovery, noConn bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	attempt = t.removals[proc]
	if attempt != nil && (attempt.recovering || attempt.stopped) {
		return nil, false, true, false
	}
	if attempt != nil {
		return attempt, false, false, false
	}
	conn := proc.Conn()
	if conn == nil {
		return nil, false, false, true
	}
	attempt = &pluginRemoval{conn: conn, done: make(chan struct{}), scope: scope, direct: !provisional}
	if t.removals == nil {
		t.removals = make(map[*process.Process]*pluginRemoval)
	}
	t.removals[proc] = attempt
	return attempt, true, false, false
}

func (t *removalTracker) deleteRemoval(proc *process.Process) {
	t.mu.Lock()
	delete(t.removals, proc)
	t.mu.Unlock()
}

func (t *removalTracker) markStopped(attempt *pluginRemoval) {
	t.mu.Lock()
	attempt.stopped = true
	t.mu.Unlock()
}

func (t *removalTracker) finishScope(scope *reloadAcceptance, accepted bool) (finalized []string, pendingUnconfigure map[string]struct{}, rejected map[*process.Process]*pluginRemoval) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for proc, attempt := range t.removals {
		if attempt.scope != scope {
			continue
		}
		if accepted && attempt.stopped {
			delete(t.removals, proc)
			finalized = append(finalized, proc.Name())
			continue
		}
		if rejected == nil {
			rejected = make(map[*process.Process]*pluginRemoval)
		}
		rejected[proc] = attempt
	}
	pendingUnconfigure = t.unconfigureOnAccept[scope]
	delete(t.unconfigureOnAccept, scope)
	return finalized, pendingUnconfigure, rejected
}

func (t *removalTracker) markRecovering(attempt *pluginRemoval) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if attempt.recovering {
		return false
	}
	attempt.recovering = true
	return true
}

func (t *removalTracker) finishRecovery(proc *process.Process, attempt *pluginRemoval, err error) {
	t.mu.Lock()
	attempt.recovering = false
	attempt.recoveryErr = err
	if err == nil {
		delete(t.removals, proc)
	}
	t.mu.Unlock()
}

func (t *removalTracker) claimRetryPending() map[*process.Process]*pluginRemoval {
	t.mu.Lock()
	defer t.mu.Unlock()
	var pending map[*process.Process]*pluginRemoval
	for proc, attempt := range t.removals {
		if !attempt.recovering && attempt.recoveryErr != nil {
			attempt.recovering = true
			if pending == nil {
				pending = make(map[*process.Process]*pluginRemoval)
			}
			pending[proc] = attempt
		}
	}
	return pending
}

func (t *removalTracker) unrecoveredRecords() []RemovalUnrecovered {
	t.mu.Lock()
	defer t.mu.Unlock()
	var records []RemovalUnrecovered
	for proc, attempt := range t.removals {
		if attempt.recoveryErr == nil {
			continue
		}
		records = append(records, RemovalUnrecovered{
			Plugin: proc.Name(),
			Err:    process.BoundDoctorDetail(attempt.recoveryErr.Error()),
		})
	}
	slices.SortFunc(records, func(a, b RemovalUnrecovered) int { return strings.Compare(a.Plugin, b.Plugin) })
	return records
}

func (t *removalTracker) recordHeldDown(scope *reloadAcceptance, held map[string]*heldDownPlugin, started bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.heldDownOnReject == nil {
		t.heldDownOnReject = make(map[*reloadAcceptance]map[string]*heldDownPlugin)
	}
	names := t.heldDownOnReject[scope]
	if names == nil {
		names = make(map[string]*heldDownPlugin, len(held))
		t.heldDownOnReject[scope] = names
	}
	for name, entry := range held {
		// The first record of a scope is the state the running config held.
		if first, recorded := names[name]; recorded {
			first.started = first.started || started
			continue
		}
		names[name] = entry
	}
}

// dropHeldDown ends the record of scope. heldDownOf reads it first.
func (t *removalTracker) dropHeldDown(scope *reloadAcceptance) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.heldDownOnReject, scope)
}

// heldDownOf answers the record of scope, and leaves it in place.
func (t *removalTracker) heldDownOf(scope *reloadAcceptance) map[string]*heldDownPlugin {
	t.mu.Lock()
	defer t.mu.Unlock()
	return maps.Clone(t.heldDownOnReject[scope])
}

// heldDownNames answers every plugin that a refused reload would put back, in a map
// that the caller owns.
func (t *removalTracker) heldDownNames() map[string]struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	names := make(map[string]struct{})
	for _, held := range t.heldDownOnReject {
		for name := range held {
			names[name] = struct{}{}
		}
	}
	return names
}

func (t *removalTracker) heldDownOrUnconfigureNames(scope *reloadAcceptance) map[string]bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	held := t.heldDownOnReject[scope]
	unconfig := t.unconfigureOnAccept[scope]
	if len(held) == 0 && len(unconfig) == 0 {
		return nil
	}
	skip := make(map[string]bool, len(held)+len(unconfig))
	for name := range held {
		skip[name] = true
	}
	for name := range unconfig {
		skip[name] = true
	}
	return skip
}

func (t *removalTracker) setForTest(proc *process.Process, attempt *pluginRemoval) {
	t.mu.Lock()
	if t.removals == nil {
		t.removals = make(map[*process.Process]*pluginRemoval)
	}
	t.removals[proc] = attempt
	t.mu.Unlock()
}

func (t *removalTracker) isRecovering(proc *process.Process, retained *pluginRemoval) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if retained != nil && retained.recovering {
		return true
	}
	current := t.removals[proc]
	return current != nil && current.recovering
}

func (t *removalTracker) hasFailedRecovery(proc *process.Process) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	attempt := t.removals[proc]
	return attempt != nil && !attempt.recovering && attempt.recoveryErr != nil
}

// --- routeInstallTable ---

func (t *routeInstallTable) install(pluginName string, applyFn func() ([]routeKey, error)) ([]routeKey, error) {
	t.applyMu.Lock()
	defer t.applyMu.Unlock()
	keys, err := applyFn()
	if err != nil {
		return nil, err
	}
	t.recordInstalled(pluginName, keys)
	return keys, nil
}

func (t *routeInstallTable) remove(pluginName string, keys []routeKey, removeFn func([]routeKey)) []routeKey {
	t.applyMu.Lock()
	defer t.applyMu.Unlock()
	owned := t.unrecordInstalled(pluginName, keys)
	removeFn(owned)
	return owned
}

func (t *routeInstallTable) recordInstalled(pluginName string, keys []routeKey) {
	if len(keys) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.installedByPlugin == nil {
		t.installedByPlugin = make(map[string]map[routeKey]struct{})
	}
	set := t.installedByPlugin[pluginName]
	if set == nil {
		set = make(map[routeKey]struct{})
		t.installedByPlugin[pluginName] = set
	}
	for _, k := range keys {
		set[k] = struct{}{}
	}
	for name, other := range t.installedByPlugin {
		if name == pluginName {
			continue
		}
		for _, k := range keys {
			delete(other, k)
		}
		if len(other) == 0 {
			delete(t.installedByPlugin, name)
		}
	}
}

func (t *routeInstallTable) unrecordInstalled(pluginName string, keys []routeKey) []routeKey {
	if len(keys) == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	set := t.installedByPlugin[pluginName] // A plugin that installed nothing owns no key.
	owned := make([]routeKey, 0, len(keys))
	for _, k := range keys {
		if _, ok := set[k]; !ok {
			continue
		}
		delete(set, k)
		owned = append(owned, k)
	}
	if len(set) == 0 {
		delete(t.installedByPlugin, pluginName)
	}
	return owned
}

func (t *routeInstallTable) snapshotKeys(pluginName string) []routeKey {
	t.mu.Lock()
	set := t.installedByPlugin[pluginName]
	keys := make([]routeKey, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	t.mu.Unlock()
	return keys
}

func (t *routeInstallTable) hasPlugin(pluginName string) bool {
	t.mu.Lock()
	_, ok := t.installedByPlugin[pluginName]
	t.mu.Unlock()
	return ok
}

func (t *routeInstallTable) hasRoute(pluginName string, key routeKey) bool {
	t.mu.Lock()
	_, ok := t.installedByPlugin[pluginName][key]
	t.mu.Unlock()
	return ok
}

func (t *routeInstallTable) counter(reg metrics.Registry) metrics.CounterVec {
	t.metricOnce.Do(func() {
		if reg == nil {
			t.installRPCs = metrics.NopRegistry{}.CounterVec("", "", nil)
			return
		}
		t.installRPCs = reg.CounterVec(
			"ze_route_install_rpc_total",
			"Forked-plugin route-install/route-remove RPCs handled by the engine, by plugin, op, and result.",
			[]string{"plugin", "op", "result"},
		)
	})
	return t.installRPCs
}

// --- doctorWorkerPool ---

func (p *doctorWorkerPool) add(proc *process.Process, worker *doctorWorker) {
	p.mu.Lock()
	if p.workers == nil {
		p.workers = make(map[*process.Process]*doctorWorker)
	}
	p.workers[proc] = worker
	if p.notify != nil {
		close(p.notify)
		p.notify = nil
	}
	p.mu.Unlock()
}

func (p *doctorWorkerPool) remove(proc *process.Process) {
	p.mu.Lock()
	delete(p.workers, proc)
	p.mu.Unlock()
}

func (p *doctorWorkerPool) get(proc *process.Process) *doctorWorker {
	p.mu.Lock()
	w := p.workers[proc]
	p.mu.Unlock()
	return w
}

func (p *doctorWorkerPool) getOrNotify(proc *process.Process) (*doctorWorker, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if w := p.workers[proc]; w != nil {
		return w, nil
	}
	if p.notify == nil {
		p.notify = make(chan struct{})
	}
	return nil, p.notify
}

func (p *doctorWorkerPool) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.workers)
}

// --- drainTracker ---

func (d *drainTracker) add(proc *process.Process, caller *drainCaller) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.callers == nil {
		d.callers = make(map[*process.Process]*drainCaller)
	}
	d.callers[proc] = caller
	if d.notify != nil {
		close(d.notify)
		d.notify = nil
	}
}

// getOrNotify answers proc's caller, or a channel that closes when the next
// caller is registered.
func (d *drainTracker) getOrNotify(proc *process.Process) (*drainCaller, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if caller := d.callers[proc]; caller != nil {
		return caller, nil
	}
	if d.notify == nil {
		d.notify = make(chan struct{})
	}
	return nil, d.notify
}

func (d *drainTracker) remove(proc *process.Process) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.callers, proc)
}

func (d *drainTracker) snapshot() []*drainCaller {
	d.mu.Lock()
	callers := make([]*drainCaller, 0, len(d.callers))
	for _, caller := range d.callers {
		callers = append(callers, caller)
	}
	d.mu.Unlock()
	slices.SortFunc(callers, func(a, b *drainCaller) int { return strings.Compare(a.plugin, b.plugin) })
	return callers
}

func (d *drainTracker) get(proc *process.Process) *drainCaller {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.callers[proc]
}

func (d *drainTracker) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.callers)
}

func (d *drainTracker) holdForTest() func() {
	d.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(d.mu.Unlock)
	}
}

// --- driftRegistry ---

func (r *driftRegistry) register(proc *process.Process, subsystems []string, manual map[string]string, liveSet map[*process.Process]struct{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(subsystems) == 0 {
		if r.subsystems != nil {
			delete(r.subsystems, proc)
		}
		if r.manual != nil {
			delete(r.manual, proc)
		}
		return nil
	}
	for p := range r.subsystems {
		if p == proc {
			continue
		}
		if liveSet != nil {
			if _, alive := liveSet[p]; !alive {
				delete(r.subsystems, p)
				delete(r.manual, p)
			}
			continue
		}
		if !p.Running() {
			delete(r.subsystems, p)
			delete(r.manual, p)
		}
	}
	for _, want := range subsystems {
		for owner, declared := range r.subsystems {
			if owner == proc {
				continue
			}
			if slices.Contains(declared, want) {
				var tb textbuf.Buffer
				return errors.New(tb.Str("drift subsystem ").Quoted(want).Str(" is already registered by plugin ").Quoted(owner.Name()).String())
			}
		}
	}
	if r.subsystems == nil {
		r.subsystems = make(map[*process.Process][]string)
	}
	r.subsystems[proc] = slices.Clone(subsystems)
	if len(manual) > 0 {
		if r.manual == nil {
			r.manual = make(map[*process.Process]map[string]string)
		}
		r.manual[proc] = maps.Clone(manual)
	} else {
		delete(r.manual, proc)
	}
	return nil
}

func (r *driftRegistry) unregister(proc *process.Process) {
	r.mu.Lock()
	if r.subsystems != nil {
		delete(r.subsystems, proc)
	}
	if r.manual != nil {
		delete(r.manual, proc)
	}
	r.mu.Unlock()
}

func (r *driftRegistry) clear() {
	r.mu.Lock()
	r.subsystems = nil
	r.manual = nil
	r.byPlugin = nil
	r.mu.Unlock()
}

// remember replaces the declaration held for the plugin name by subsystems. A
// plugin outside configured, such as an ad-hoc session, is not held, and what was
// held for one that left configured is dropped here, so the map has at most one
// entry for each configured plugin after a call. Reads do not drop: a refused reload
// can put a plugin back.
func (r *driftRegistry) remember(name string, subsystems []string, configured map[string]struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for held := range r.byPlugin {
		if _, ok := configured[held]; !ok {
			delete(r.byPlugin, held)
		}
	}
	delete(r.byPlugin, name)
	if len(subsystems) == 0 {
		return
	}
	if _, ok := configured[name]; !ok {
		return
	}
	if r.byPlugin == nil {
		r.byPlugin = make(map[string][]string)
	}
	r.byPlugin[name] = slices.Clone(subsystems)
}

// declaredBy answers the sorted unique subsystems held for the plugins in
// configured.
func (r *driftRegistry) declaredBy(configured map[string]struct{}) []string {
	r.mu.Lock()
	var names []string
	for owner, subsystems := range r.byPlugin {
		if _, ok := configured[owner]; ok {
			names = append(names, subsystems...)
		}
	}
	r.mu.Unlock()
	slices.Sort(names)
	return slices.Compact(names)
}

func (r *driftRegistry) snapshotTargets(liveSet map[*process.Process]struct{}, runningProcs []*process.Process, subsystem string) []driftTarget {
	r.mu.Lock()
	for p := range r.subsystems {
		if _, alive := liveSet[p]; !alive {
			delete(r.subsystems, p)
			delete(r.manual, p)
		}
	}
	var targets []driftTarget
	for _, proc := range runningProcs {
		if !proc.Running() {
			continue
		}
		declared := r.subsystems[proc]
		if len(declared) == 0 {
			continue
		}
		manual := r.manual[proc]
		for _, sub := range declared {
			if subsystem != "" && sub != subsystem {
				continue
			}
			targets = append(targets, driftTarget{
				pluginName:   proc.Name(),
				subsystem:    sub,
				manualReason: manual[sub],
				proc:         proc,
			})
		}
	}
	r.mu.Unlock()

	slices.SortFunc(targets, func(a, b driftTarget) int {
		if cmp := strings.Compare(a.subsystem, b.subsystem); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.pluginName, b.pluginName)
	})
	return targets
}

func (r *driftRegistry) count() int {
	r.mu.Lock()
	n := len(r.subsystems)
	r.mu.Unlock()
	return n
}

// --- inspectTracker ---

func (t *inspectTracker) acquire(proc *process.Process, maxInFlight int) (func(), bool) {
	t.mu.Lock()
	if t.inFlight[proc] >= maxInFlight {
		t.mu.Unlock()
		return nil, false
	}
	if t.inFlight == nil {
		t.inFlight = make(map[*process.Process]int)
	}
	t.inFlight[proc]++
	t.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			if t.inFlight != nil {
				n := t.inFlight[proc] - 1
				if n <= 0 {
					delete(t.inFlight, proc)
				} else {
					t.inFlight[proc] = n
				}
			}
			t.mu.Unlock()
		})
	}, true
}

func (t *inspectTracker) count() int {
	t.mu.Lock()
	n := len(t.inFlight)
	t.mu.Unlock()
	return n
}

// --- filterPushPool ---

func (p *filterPushPool) getOrStart(
	proc *process.Process,
	conn *plugipc.PluginConn,
	prepare func() context.Context,
	run func(*participantFilterWorker),
) *participantFilterWorker {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil
	}
	lifetime := prepare()
	if lifetime == nil {
		return nil
	}
	name := proc.Name()
	if prev := p.workers[name]; prev != nil {
		if prev.proc == proc && prev.conn == conn {
			return prev
		}
		prev.cancel()
	}
	ctx, cancel := context.WithCancel(lifetime)
	w := &participantFilterWorker{
		proc:   proc,
		conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		notify: make(chan struct{}, 1),
		admit:  make(chan chan error),
	}
	if p.workers == nil {
		p.workers = make(map[string]*participantFilterWorker)
	}
	p.workers[name] = w
	p.wg.Go(func() { run(w) })
	return w
}

func (p *filterPushPool) removeIfCurrent(w *participantFilterWorker) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.workers[w.proc.Name()] == w {
		delete(p.workers, w.proc.Name())
	}
	w.cancel()
}

func (p *filterPushPool) stop() {
	p.mu.Lock()
	p.stopped = true
	for _, w := range p.workers {
		w.cancel()
	}
	p.mu.Unlock()
	p.wg.Wait()
}

// --- roleGraphCache ---

func (c *roleGraphCache) lookupOrInsert(
	published *busgraph.DeliveryGraph,
	busCfg plugin.BusConfig,
	endpoints []busgraph.BusParticipantInput,
	isLive func() bool,
) (*sharedRoleGraph, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.graphs {
		if entry.compiledFrom(published, busCfg, endpoints) {
			return entry, true
		}
	}
	entry := &sharedRoleGraph{
		published: published,
		busCfg:    busCfg,
		endpoints: endpoints,
		ready:     make(chan struct{}),
	}
	if isLive() {
		c.graphs[1] = c.graphs[0]
		c.graphs[0] = entry
	}
	return entry, false
}

func (c *roleGraphCache) latest() *sharedRoleGraph {
	c.mu.Lock()
	entry := c.graphs[0]
	c.mu.Unlock()
	return entry
}

// --- acceptedExternalSet ---

func (a *acceptedExternalSet) set(targets map[string]plugin.PluginConfig) {
	a.mu.Lock()
	a.targets = targets
	a.mu.Unlock()
}

func (a *acceptedExternalSet) clear() {
	a.mu.Lock()
	a.targets = nil
	a.mu.Unlock()
}

func (a *acceptedExternalSet) get(name string) (plugin.PluginConfig, bool) {
	a.mu.RLock()
	target, ok := a.targets[name]
	a.mu.RUnlock()
	return target, ok
}

func (a *acceptedExternalSet) names() []string {
	a.mu.RLock()
	names := make([]string, 0, len(a.targets))
	for name := range a.targets {
		names = append(names, name)
	}
	a.mu.RUnlock()
	slices.Sort(names)
	return names
}

// --- coordinatorSlot ---

func (c *coordinatorSlot) get() *plugin.StartupCoordinator {
	c.mu.Lock()
	coord := c.coordinator
	c.mu.Unlock()
	return coord
}

func (c *coordinatorSlot) set(coord *plugin.StartupCoordinator) {
	c.mu.Lock()
	c.coordinator = coord
	c.mu.Unlock()
}

// --- runtimeFamilyRegistry ---

func (r *runtimeFamilyRegistry) add(name string, regs []family.FamilyRegistration) {
	if len(regs) == 0 {
		return
	}
	r.mu.Lock()
	if r.families == nil {
		r.families = make(map[string][]family.FamilyRegistration)
	}
	r.families[name] = append(r.families[name], regs...)
	r.mu.Unlock()
}

func (r *runtimeFamilyRegistry) take(name string) []family.FamilyRegistration {
	r.mu.Lock()
	regs := append([]family.FamilyRegistration(nil), r.families[name]...)
	delete(r.families, name)
	r.mu.Unlock()
	return regs
}

// --- runningSelectionState ---

func (r *runningSelectionState) get() ([]plugin.PluginConfig, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.set {
		return nil, false
	}
	return slices.Clone(r.selection), true
}

func (r *runningSelectionState) store(selection []plugin.PluginConfig, hasSelection bool) {
	r.mu.Lock()
	r.set = hasSelection
	if hasSelection {
		r.selection = slices.Clone(selection)
	} else {
		r.selection = nil
	}
	r.mu.Unlock()
}

// --- advertisedClaimRegistry ---

func (r *advertisedClaimRegistry) record(scope claimScope, claimant string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.claims == nil {
		r.claims = make(map[claimScope]map[string]bool)
	}
	if r.claims[scope] == nil {
		r.claims[scope] = make(map[string]bool)
	}
	r.claims[scope][claimant] = true
}

func (r *advertisedClaimRegistry) retract(scope claimScope, claimant string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	claimants := r.claims[scope]
	if len(claimants) == 0 {
		return
	}
	delete(claimants, claimant)
	if len(claimants) == 0 {
		delete(r.claims, scope)
	}
}

func (r *advertisedClaimRegistry) replace(instance networkinstance.Scope, claimant string, desired map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for scope, claimants := range r.claims {
		if scope.instance != instance {
			continue
		}
		if !claimants[claimant] {
			continue
		}
		if desired[scope.token] {
			continue
		}
		delete(claimants, claimant)
		if len(claimants) == 0 {
			delete(r.claims, scope)
		}
	}
	if len(desired) == 0 {
		return
	}
	if r.claims == nil {
		r.claims = make(map[claimScope]map[string]bool)
	}
	for token := range desired {
		scope := claimScope{instance: instance, token: token}
		if r.claims[scope] == nil {
			r.claims[scope] = make(map[string]bool)
		}
		r.claims[scope][claimant] = true
	}
}

func (r *advertisedClaimRegistry) allByToken() map[string][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.claims) == 0 {
		return nil
	}
	advertised := make(map[string][]string, len(r.claims))
	for scope, claimants := range r.claims {
		for claimant := range claimants {
			if !slices.Contains(advertised[scope.token], claimant) {
				advertised[scope.token] = append(advertised[scope.token], claimant)
			}
		}
	}
	return advertised
}

func (r *advertisedClaimRegistry) byTokenInInstance(instance networkinstance.Scope) map[string][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.claims) == 0 {
		return nil
	}
	var advertised map[string][]string
	for scope, claimants := range r.claims {
		if scope.instance != instance {
			continue
		}
		if advertised == nil {
			advertised = make(map[string][]string)
		}
		for claimant := range claimants {
			advertised[scope.token] = append(advertised[scope.token], claimant)
		}
	}
	return advertised
}

func (r *advertisedClaimRegistry) claimantsForScope(scope claimScope) map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.claims[scope])
}

// --- busCatalogState ---

func (b *busCatalogState) set(pluginName string, sends []rpc.MessageSendDecl) {
	b.mu.Lock()
	if b.declaredSends == nil {
		b.declaredSends = make(map[string][]rpc.MessageSendDecl)
	}
	b.declaredSends[pluginName] = sends
	b.mu.Unlock()
}

func (b *busCatalogState) delete(pluginName string) {
	b.mu.Lock()
	delete(b.declaredSends, pluginName)
	b.mu.Unlock()
}

func (b *busCatalogState) forEach(fn func(pluginName string, sends []rpc.MessageSendDecl)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for pluginName, sends := range b.declaredSends {
		fn(pluginName, sends)
	}
}
