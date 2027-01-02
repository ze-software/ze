// Design: docs/architecture/plugin/rib-storage-design.md — single-process multi-VRF BGP RIB runtime
// Related: rib.go — RIBManager core, runRIBPlugin entry point
// Related: config_tx.go — multi-VRF ribPluginConfig parsing and ConfigTx
// Related: rib_inject.go — per-table inject-wire-route handling

package rib

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// activePlugin holds the live single-process multi-VRF bgp-rib runtime while
// runRIBPlugin is initialized, cleared on clean shutdown.
var activePlugin atomic.Pointer[ribPlugin]

// ribPlugin owns all configured network instances' RIBManagers inside the
// single bgp-rib plugin process (Option B2), sharing the attribute tables and
// their one worker, one metrics polling loop, and one SDK connection. Default uses canonical key "" (table 254, metric label
// "default"); named VRFs use their instance name (tables 1000..1999).
//
// Safe for concurrent use: mu guards ribs, tableToInstance, and worker
// lifecycle state and is never held across RIBManager locks or engine RPCs.
type ribPlugin struct {
	ctx             context.Context //nolint:containedctx // plugin run lifetime used to bind dynamically added VRF RIBManagers on live reload
	plugin          *sdk.Plugin
	recordsNotation bool

	mu                  sync.RWMutex
	initialized         bool
	started             bool
	stopped             bool
	issues              *issuequeue.Queue
	forkBatches         forkedBatches         // Shared by ribs and the L3VPN sinks.
	feedFailure         atomic.Pointer[error] // Shared by ribs and the L3VPN sinks. The first cause that ended the plugin.
	ribs                map[string]*RIBManager
	tableToInstance     map[uint32]string
	defaultRIB          *RIBManager
	workerCtx           context.Context //nolint:containedctx // parent context for dynamically added VRF workers after OnStarted
	workerCancel        context.CancelFunc
	workerWG            sync.WaitGroup
	tableWorker         *attrtable.Worker // the one worker of the attribute tables, from startWorkers to the end of shutdown
	registeredFlowSpec  bool
	registeredRedirect  bool
	recovery            *ribevents.RecoveryOwner
	releaseGateDispatch func()
	registeredInjector  bool
	sdkEBSlot           *ze.EventBus
	prevEBSlot          *ze.EventBus
	importBySource      map[string][]configredist.InstanceImportRule
	importByTarget      map[string][]configredist.InstanceImportRule
	runningCfg          *ribPluginConfig
	installEpoch        uint64
	retired             map[string]retiredRIBInstance

	// interrupted holds what is left of the hold of each network instance whose
	// RIB stopped while it deferred route selection (interruptHold, resumeHold).
	// Under mu.
	interrupted map[string]interruptedHold
	// bounded holds the network instances to which this start of BGP gave a bound
	// above zero (deferSelection). Under mu.
	bounded  map[string]struct{}
	deferClk clock.Clock // given to every RIBManager; nil is the real clock

	// localAddresses is the interface addresses of each network instance, as the
	// reactor last stated them. A RIB that starts later takes its
	// own from here (applyLocalAddresses). localAddressMu guards it, and is taken
	// before the peerMu of a RIBManager and never under it.
	localAddressMu sync.Mutex
	localAddresses map[string][]netip.Addr

	// completion announces the end of deferred route selection for every
	// network instance, one with no bgp block included. It has its own lock.
	completion *selectionCompletion
}

type retiredRIBInstance struct {
	instance string
	tableID  uint32
	hasCfg   bool
	cfg      instanceRIBConfig
	imports  []configredist.InstanceImportRule
}

// newRIBPlugin creates an uninitialized multi-VRF bgp-rib runtime bound to the
// plugin run context and SDK handle. No workers or process globals are mutated
// until initRuntime runs at Stage 2 OnConfigure (preserving Stage 1 inertness).
func newRIBPlugin(ctx context.Context, p *sdk.Plugin, recordsNotation bool) *ribPlugin {
	return &ribPlugin{
		ctx:             ctx,
		plugin:          p,
		recordsNotation: recordsNotation,
		ribs:            make(map[string]*RIBManager),
		tableToInstance: make(map[uint32]string),
		completion:      newSelectionCompletion(),
	}
}

// normalizeInstanceName maps "" and "default" to canonical "" while keeping
// named VRF labels unchanged.
func normalizeInstanceName(name string) string {
	if name == "" {
		return ""
	}
	if name == ni.DefaultName {
		return ""
	}
	return name
}

// errNoRIBForTable builds the operator refusal when wire-route injection names
// a valid table ID that has no configured BGP RIB.
func errNoRIBForTable(tableID uint32) error {
	var problem textbuf.Buffer
	problem.Str("bgp-rib: no RIB configured for table-id ").Uint32(tableID)
	return opererr.New(
		problem.String(),
		"wire route injection requires a configured BGP RIB for the target table",
		"configure BGP in the network instance owning that table, or target table-id 254 for the default instance",
	)
}

// errNoRIBForInstance builds the operator refusal when a command or callback
// targets a network instance that has no configured BGP RIB.
func errNoRIBForInstance(instance string) error {
	var problem, fix textbuf.Buffer
	problem.Str("bgp-rib: no RIB configured for network instance ").Str(instance)
	fix.Str("set network instance ").Str(instance).Str(" bgp router-id <address>")
	return opererr.New(
		problem.String(),
		"BGP is not configured in the named network instance",
		fix.String(),
	)
}

// newRIBManagerForInstance returns a fully initialized RIBManager scoped to
// networkInstance ("" for default) and tableID (254 for default, 1000..1999 for
// named instances).
func newRIBManagerForInstance(p *sdk.Plugin, networkInstance string, tableID uint32) *RIBManager {
	norm := normalizeInstanceName(networkInstance)
	if tableID == 0 {
		tableID = rpc.DefaultRouteTableID
	}
	r := newRIBManager(p)
	r.networkInstance = norm
	r.tableID = tableID
	r.selectionDefer.networkInstance = norm
	return r
}

// tableNumber returns the kernel routing table number owned by r (defaulting to
// 254 when zero).
func (r *RIBManager) tableNumber() uint32 {
	if r.tableID == 0 {
		return rpc.DefaultRouteTableID
	}
	return r.tableID
}

// tableName returns the operator-facing table label ("default" or VRF name) for
// show rows and table filters.
func (r *RIBManager) tableName() string {
	if r.networkInstance == "" {
		return rowTableDefault
	}
	return r.networkInstance
}

// metricInstance returns the Prometheus network_instance label value ("default"
// for the default instance, or the VRF name).
func (r *RIBManager) metricInstance() string {
	if r.networkInstance == "" {
		return ni.DefaultName
	}
	return r.networkInstance
}

// initRuntime initializes the default RIBManager and process-wide bridge/event
// registrations once at Stage 2 OnConfigure. Idempotent on redelivery.
func (rp *ribPlugin) initRuntime() error {
	rp.mu.Lock()
	if rp.initialized {
		rp.mu.Unlock()
		return nil
	}
	rp.initialized = true
	rp.mu.Unlock()

	issues := issuequeue.Start(rp.plugin)
	rp.mu.Lock()
	rp.issues = issues
	rp.mu.Unlock()

	defaultMgr, err := rp.createInstanceManager("", rpc.DefaultRouteTableID)
	if err != nil {
		return err
	}

	rp.mu.Lock()
	rp.defaultRIB = defaultMgr
	rp.ribs[""] = defaultMgr
	rp.tableToInstance[rpc.DefaultRouteTableID] = ""
	rp.mu.Unlock()

	activeManager.Store(defaultMgr)
	activePlugin.Store(rp)

	ribevents.RegisterFlowSpecLookup(rp.flowSpecEligible, rp.flowSpecPresent, rp.flowSpecPath, rp.flowSpecRoutes, rp.sourceProgress)
	rp.registeredFlowSpec = true
	ribevents.RegisterFlowSpecRedirectLookup(rp.flowSpecRedirectRefusedFor)
	rp.registeredRedirect = true
	rp.recovery = ribevents.PublishRecovery(rp.recoveryRoutes)
	rp.releaseGateDispatch = ribevents.RegisterGateDispatch(func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
		return rp.plugin.DispatchCommandArgs(ctx, command, args, "")
	})

	rpc.RegisterRouteInjector(rp.handleInjectWireRouteForTable)
	rp.registeredInjector = true

	if rp.plugin != nil && !rp.plugin.IsInternal() {
		eb := ze.EventBus(&sdkEventBus{plugin: rp.plugin})
		rp.sdkEBSlot = &eb
		rp.prevEBSlot = eventBusPtr.Swap(rp.sdkEBSlot)
	}
	return nil
}

// createInstanceManager constructs and wires one per-instance RIBManager
// against its dedicated Loc-RIB table (in-process) or forked routeinstall sink.
func (rp *ribPlugin) createInstanceManager(instance string, tableID uint32) (*RIBManager, error) {
	norm := normalizeInstanceName(instance)
	r := newRIBManagerForInstance(rp.plugin, norm, tableID)
	r.issues = rp.issues
	r.completion = rp.completion
	r.deferClk = rp.deferClk
	r.onLeakChange = rp.projectLeakChange
	r.forkBatches = &rp.forkBatches
	r.feedFailure = &rp.feedFailure
	r.resolveSourceTableDistance = rp.resolveTableDistance

	selected, err := newSelectedDispatch(rp.ctx, rp.selectRoutesFor(norm), r.signalSelectedReady, r.reportSelectedDestinations)
	if err != nil {
		logger().Error("BGP selected output could not start", "network-instance", r.metricInstance(), "error", err,
			"code", codeDoctorBGPSelectedOutput, "fix", "ze request restart")
		return nil, err
	}
	selected.networkInstance = norm
	selected.ownAggregate = r.originIsOwnAggregate
	r.peerMu.Lock()
	r.selectedDispatch = selected
	r.peerMu.Unlock()

	if err := r.bindSelectedRefresh(selected, rp.selectRefreshFor(norm)); err != nil {
		logger().Error("BGP selected refresh could not start", "network-instance", r.metricInstance(), "error", err,
			"code", codeDoctorBGPSelectedOutput, "fix", "ze request restart")
		_ = selected.stop(context.Background())
		return nil, err
	}

	if tables := locrib.DefaultTables(); tables != nil {
		loc, err := tables.Table(tableID)
		if err != nil {
			_ = selected.stop(context.Background())
			return nil, fmt.Errorf("bgp-rib: open Loc-RIB table %d for instance %q: %w", tableID, r.metricInstance(), err)
		}
		r.SetLocRIB(loc)
	} else {
		r.setupRemoteRIB(rp.ctx)
	}

	if rp.plugin != nil {
		r.sourceLeases = newRIBSourceLeases(r)
		r.sourceLeases.start(rp.ctx)
		selected.setOnSettled(r.sourceLeases.notify)
		r.startRecoveryRemovals(rp.ctx, r.sendRecoveryRemoval)
	}
	return r, nil
}

// selectRoutesFor returns a SelectRoutesHandler that stamps instance onto every
// outgoing SelectRoutesInput.
func (rp *ribPlugin) selectRoutesFor(instance string) rpc.SelectRoutesHandler {
	return func(ctx context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		input.NetworkInstance = instance
		return rp.plugin.SelectRoutes(ctx, input)
	}
}

// selectRefreshFor returns a selectedRefreshSender that stamps instance onto
// every outgoing SelectRefreshInput.
func (rp *ribPlugin) selectRefreshFor(instance string) selectedRefreshSender {
	return func(ctx context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		input.NetworkInstance = instance
		return rp.plugin.SelectRefresh(ctx, input)
	}
}

// newConfigTx returns the multi-VRF config transaction for the single-process
// bgp-rib plugin.
func (rp *ribPlugin) newConfigTx() *sdk.ConfigTx[ribPluginConfig] {
	initial := unconfiguredPluginRIB()
	var running atomic.Pointer[ribPluginConfig]
	parse := func(sections []sdk.ConfigSection) (ribPluginConfig, bool, error) {
		if current := running.Load(); current != nil {
			return parseRIBPluginConfigSections(*current, sections)
		}
		return parseRIBPluginConfig(sections)
	}
	install := func(cfg ribPluginConfig) error {
		if err := rp.installConfig(cfg); err != nil {
			return err
		}
		cfgCopy := cfg
		running.Store(&cfgCopy)
		rp.mu.Lock()
		rp.runningCfg = &cfgCopy
		rp.installEpoch++
		rp.mu.Unlock()
		extendMetricPeers(&cfgCopy)
		return nil
	}
	return sdk.NewConfigTx(initial, parse, install)
}

// applyConfigTx runs tx.Apply and, if a prior SectionRetire removed a VRF
// whose ribPluginConfig remained unchanged (for instance an interface-only
// rebind with identical table-id), reinstalls runningCfg so the surviving
// rebound instance regains its RIBManager after Zone 2.
func (rp *ribPlugin) applyConfigTx(tx *sdk.ConfigTx[ribPluginConfig]) error {
	rp.mu.RLock()
	beforeEpoch := rp.installEpoch
	rp.mu.RUnlock()

	if err := tx.Apply(); err != nil {
		return err
	}

	rp.mu.RLock()
	needsRebind := rp.installEpoch == beforeEpoch && len(rp.retired) > 0 && rp.runningCfg != nil
	var cfgCopy *ribPluginConfig
	if needsRebind {
		c := *rp.runningCfg
		cfgCopy = &c
	}
	rp.mu.RUnlock()

	if cfgCopy == nil {
		return nil
	}
	return rp.installConfig(*cfgCopy)
}

// installConfig reconciles default and all named-instance RIBManagers to match
// cfg. Removing a named instance tears down ONLY that instance's RIBManager
// (withdrawing its routes from its Loc-RIB table / forked sink) while leaving
// default and all other VRFs untouched.
func (rp *ribPlugin) installConfig(cfg ribPluginConfig) error {
	// 1. Update default instance (always present after initRuntime).
	defaultMgr, ok := rp.ribForInstance("")
	if !ok {
		return errors.New("bgp-rib: default RIB manager is not initialized")
	}
	if err := defaultMgr.installConfig(cfg.defaultCfg, rp.recordsNotation); err != nil {
		return err
	}

	// 2. Identify named instances to remove (deleted or table ID changed).
	var removed []*RIBManager
	rp.mu.Lock()
	for inst, mgr := range rp.ribs {
		if inst == "" {
			continue
		}
		desired, exists := cfg.instances[inst]
		if !exists || desired.tableID != mgr.tableNumber() {
			delete(rp.ribs, inst)
			delete(rp.tableToInstance, mgr.tableNumber())
			removed = append(removed, mgr)
		}
	}
	rp.mu.Unlock()

	for _, mgr := range removed {
		rp.retireManager(mgr)
	}

	// 3. Add new named instances or update existing ones in deterministic order.
	names := make([]string, 0, len(cfg.instances))
	for name := range cfg.instances {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		desired := cfg.instances[name]
		mgr, exists := rp.ribForInstance(name)
		if !exists {
			created, err := rp.createInstanceManager(desired.instance, desired.tableID)
			if err != nil {
				return err
			}
			if err := created.installConfig(desired.cfg, false); err != nil {
				created.teardownInstance()
				return err
			}
			rp.resumeHold(created)
			rp.mu.Lock()
			if rp.stopped {
				rp.mu.Unlock()
				created.teardownInstance()
				return errRIBStopped
			}
			if existing, tableBusy := rp.tableToInstance[desired.tableID]; tableBusy && existing != desired.instance {
				rp.mu.Unlock()
				rp.interruptHold(created)
				created.teardownInstance()
				return fmt.Errorf("bgp-rib: table-id %d already owned by instance %q", desired.tableID, existing)
			}
			rp.ribs[desired.instance] = created
			rp.tableToInstance[desired.tableID] = desired.instance
			started := rp.started
			workerCtx := rp.workerCtx
			rp.mu.Unlock()
			rp.applyLocalAddresses(created)
			if started && workerCtx != nil {
				if err := created.startInstanceWorkers(workerCtx); err != nil {
					return err
				}
			}
			continue
		}
		if err := mgr.installConfig(desired.cfg, false); err != nil {
			return err
		}
	}
	rp.reconcileImportRules(cfg.imports)
	rp.reconcileL3VPN(cfg)
	// Only now are the import rules of every instance in force, so only now is it
	// known which instance waits for which. The start of BGP arms the holds
	// (deferSelection). A configuration only goes on with one (resumeHold).
	rp.completion.plan(selectionFeeds(&cfg))
	return nil
}

// startWorkers starts ONE worker of the attribute tables and ONE metrics loop
// for all instances, and per-instance AIGP/aggregate workers on every active
// RIBManager.
func (rp *ribPlugin) startWorkers(parent context.Context) error {
	rp.mu.Lock()
	if rp.stopped {
		rp.mu.Unlock()
		return errRIBStopped
	}
	if rp.started {
		rp.mu.Unlock()
		return nil
	}
	workerCtx, workerCancel := context.WithCancel(parent)
	rp.workerCtx = workerCtx
	rp.workerCancel = workerCancel
	rp.started = true
	managers := rp.allRIBsLocked()
	rp.mu.Unlock()

	// The worker of the attribute tables has a stop of its own, because it
	// outlives every worker below (shutdown).
	tableWorker, err := startTableWorker(rp.issues, clock.RealClock{})
	if err != nil {
		// The tables still work: a release frees what it can itself.
		logger().Error("bgp-rib: a second RIB runs in this process, and shares the worker of the first. "+
			"This is a defect in Ze: report it with this line", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
	}
	rp.mu.Lock()
	rp.tableWorker = tableWorker
	rp.mu.Unlock()
	if metricsPtr.Load() != nil {
		rp.workerWG.Go(func() {
			rp.runMetricsLoop(workerCtx)
		})
	}
	for _, mgr := range managers {
		if err := mgr.startInstanceWorkers(workerCtx); err != nil {
			return err
		}
	}
	return nil
}

// runMetricsLoop periodically refreshes Prometheus gauges for all active
// RIBManagers, and those of the attribute tables they share once per tick.
func (rp *ribPlugin) runMetricsLoop(ctx context.Context) {
	ticker := time.NewTicker(metricsUpdateInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rp.updateAllMetrics()
		}
	}
}

// updateAllMetrics updates per-instance metrics across every active RIBManager
// and those of the attribute tables they share once.
func (rp *ribPlugin) updateAllMetrics() {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	for _, mgr := range rp.allRIBs() {
		mgr.updateInstanceMetrics(m)
	}
	updatePoolMetrics(m)
}

// shutdown stops shared workers and every active RIBManager and restores
// process-wide registrations on clean exit.
func (rp *ribPlugin) shutdown() {
	rp.mu.Lock()
	if !rp.initialized {
		rp.mu.Unlock()
		return
	}
	rp.stopped = true
	cancel := rp.workerCancel
	managers := rp.allRIBsLocked()
	defaultMgr := rp.defaultRIB
	clear(rp.ribs)
	clear(rp.tableToInstance)
	rp.mu.Unlock()

	rp.completion.stop()

	rp.shutdownL3VPN()
	if cancel != nil {
		cancel()
	}
	rp.workerWG.Wait()

	for _, mgr := range managers {
		if mgr == defaultMgr {
			continue
		}
		mgr.shutdownReceivedSources()
		mgr.deleteMetrics()
		ribevents.ClearSelectionDeferredInInstance(mgr.networkInstance)
	}
	if defaultMgr != nil {
		defaultMgr.shutdownReceivedSources()
	}
	// Last of the workers: it works on what the stores released just now. It
	// reports through rp.issues, which stops below.
	rp.mu.Lock()
	tableWorker := rp.tableWorker
	rp.tableWorker = nil
	rp.mu.Unlock()
	if tableWorker != nil {
		tableWorker.Stop()
	}

	if rp.registeredInjector {
		rpc.RegisterRouteInjector(nil)
	}
	if rp.sdkEBSlot != nil {
		eventBusPtr.CompareAndSwap(rp.sdkEBSlot, rp.prevEBSlot)
	}
	if defaultMgr != nil {
		defaultMgr.SetLocRIB(nil)
	}
	if rp.releaseGateDispatch != nil {
		rp.releaseGateDispatch()
	}
	if rp.recovery != nil {
		rp.recovery.Close()
	}
	if rp.registeredRedirect {
		ribevents.RegisterFlowSpecRedirectLookup(nil)
	}
	if rp.registeredFlowSpec {
		ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
	}
	if defaultMgr != nil {
		activeManager.CompareAndSwap(defaultMgr, nil)
	}
	activePlugin.CompareAndSwap(rp, nil)
	if rp.issues != nil {
		rp.issues.Stop()
	}
}

// ribForInstance returns the RIBManager for instance ("" or "default" -> default).
func (rp *ribPlugin) ribForInstance(instance string) (*RIBManager, bool) {
	norm := normalizeInstanceName(instance)
	rp.mu.RLock()
	mgr, ok := rp.ribs[norm]
	rp.mu.RUnlock()
	return mgr, ok
}

// ribForTable returns the RIBManager owning routing table tableID.
func (rp *ribPlugin) ribForTable(tableID uint32) (*RIBManager, bool) {
	rp.mu.RLock()
	inst, ok := rp.tableToInstance[tableID]
	if !ok {
		rp.mu.RUnlock()
		return nil, false
	}
	mgr, exists := rp.ribs[inst]
	rp.mu.RUnlock()
	return mgr, exists
}

// allRIBs returns all active RIBManagers sorted by canonical instance name
// (default "" first, then named instances alphabetically).
func (rp *ribPlugin) allRIBs() []*RIBManager {
	rp.mu.RLock()
	out := rp.allRIBsLocked()
	rp.mu.RUnlock()
	return out
}

func (rp *ribPlugin) allRIBsLocked() []*RIBManager {
	out := make([]*RIBManager, 0, len(rp.ribs))
	for _, mgr := range rp.ribs {
		out = append(out, mgr)
	}
	slices.SortFunc(out, func(a, b *RIBManager) int {
		return cmp.Compare(a.networkInstance, b.networkInstance)
	})
	return out
}

// handleInjectWireRouteForTable validates tableID and dispatches wire-route
// injection strictly to the RIBManager owning tableID. Refuses invalid or
// unconfigured tables with an operator error naming table-id.
func (rp *ribPlugin) handleInjectWireRouteForTable(tableID uint32, protocol, peerKey string, updateBody []byte) error {
	if err := rpc.ValidateRouteTableID(tableID); err != nil {
		return err
	}
	mgr, ok := rp.ribForTable(tableID)
	if !ok {
		return errNoRIBForTable(tableID)
	}
	return mgr.handleInjectWireRoute(protocol, peerKey, updateBody)
}

// dispatchStructured routes one DirectBridge StructuredEvent strictly to the
// RIBManager owning se.NetworkInstance.
func (rp *ribPlugin) dispatchStructured(se *rpc.StructuredEvent) {
	mgr, ok := rp.ribForInstance(se.NetworkInstance)
	if !ok {
		logger().Debug("bgp-rib: structured event ignored for unconfigured network instance",
			"network-instance", se.NetworkInstance, "peer", se.PeerAddress)
		return
	}
	mgr.dispatchStructured(se)
}

// dispatchText routes one JSON event string strictly by its network instance.
func (rp *ribPlugin) dispatchText(jsonStr string) {
	routes, matched, err := ribevents.DecodeValidationChange(jsonStr)
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: validation-change event refused: ").Err(err).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "validation-change", msg, fixShowErrors)
		logger().Warn("bgp-rib: validation-change refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, issuequeue.Outcome(reportErr))
		return
	}
	if matched {
		byInstance := make(map[string][]ribevents.ValidationRoute)
		for _, route := range routes {
			inst := normalizeInstanceName(route.NetworkInstance)
			byInstance[inst] = append(byInstance[inst], route)
		}
		for inst, group := range byInstance {
			if mgr, ok := rp.ribForInstance(inst); ok {
				mgr.validationChanged(group)
			}
		}
		return
	}

	gate, matched, err := ribevents.DecodeValidationGate(jsonStr)
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: validation-gate event refused: ").Err(err).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "validation-gate", msg, fixShowErrors)
		logger().Warn("bgp-rib: validation-gate refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, issuequeue.Outcome(reportErr))
		return
	}
	if matched {
		ribevents.NoteValidationGate(gate)
		for _, mgr := range rp.allRIBs() {
			mgr.gateState.setGateQueryErr("")
		}
		return
	}

	if handled, replayErr := rp.dispatchReplayRequest(jsonStr); replayErr != nil {
		msg := textbuf.New().Str("bgp-rib: replay-request refused: ").Err(replayErr).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "replay-request", msg, fixShowErrors)
		logger().Warn("bgp-rib: replay-request refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", replayErr, issuequeue.Outcome(reportErr))
		return
	} else if handled {
		return
	}

	if handled, l3vpnErr := rp.dispatchL3VPNEvent(jsonStr); l3vpnErr != nil {
		msg := textbuf.New().Str("bgp-rib: l3vpn event refused: ").Err(l3vpnErr).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "l3vpn-event", msg, fixShowErrors)
		logger().Warn("bgp-rib: l3vpn event refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", l3vpnErr, issuequeue.Outcome(reportErr))
		return
	} else if handled {
		return
	}

	if handled, boundErr := rp.handleDeferralBound(jsonStr); boundErr != nil {
		msg := textbuf.New().Str("bgp-rib: deferral-bound event refused, so routes are selected at once: ").Err(boundErr).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "deferral-bound", msg, fixShowErrors)
		logger().Warn("bgp-rib: deferral-bound refused, so routes are selected at once",
			"code", diagnostic.CodeDoctorInternalDefect, "error", boundErr, issuequeue.Outcome(reportErr))
		return
	} else if handled {
		return
	}

	if handled, addressErr := rp.handleLocalAddresses(jsonStr); addressErr != nil {
		msg := textbuf.New().Str("bgp-rib: local-addresses event refused, so the addresses of the last one stay in use: ").Err(addressErr).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "local-addresses", msg, fixShowErrors)
		logger().Warn("bgp-rib: local-addresses refused, so the addresses of the last one stay in use",
			"code", diagnostic.CodeDoctorInternalDefect, "error", addressErr, issuequeue.Outcome(reportErr))
		return
	} else if handled {
		return
	}

	if ribevents.IsGateQuery(jsonStr) {
		if mgr, ok := rp.ribForInstance(""); ok {
			if err := mgr.announceFlowSpecGate(); err != nil {
				logger().Error("bgp-rib: flowspec-gate not announced again: a reader that subscribed late reads no FlowSpec rule",
					"code", codeDoctorBGPRIBGateUnannounced, "fix", mgr.advertiseRepair(), "error", err)
			}
		}
		return
	}

	inst, instErr := extractJSONNetworkInstance(jsonStr)
	if instErr != nil {
		msg := textbuf.New().Str("bgp-rib: failed to parse BGP event JSON: ").Err(instErr).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "event-parse", msg, fixShowErrors)
		logger().Warn("parse error",
			"code", diagnostic.CodeDoctorInternalDefect, "error", instErr,
			"line", jsonStr[:min(100, len(jsonStr))], issuequeue.Outcome(reportErr))
		return
	}
	mgr, ok := rp.ribForInstance(inst)
	if !ok {
		logger().Debug("bgp-rib: JSON event ignored for unconfigured network instance", "network-instance", inst)
		return
	}
	handledDeferral, deferErr := mgr.handleSelectionDeferralText(jsonStr)
	if deferErr != nil {
		logger().Warn("bgp-rib: selection-deferral event ignored", "code", codeDoctorBGPSelectedOutput, "error", deferErr)
	}
	if handledDeferral {
		return
	}
	event, err := parseEvent([]byte(jsonStr))
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: failed to parse BGP event JSON: ").Err(err).String()
		reportErr := raiseTransientIssue(rp.issues, diagnostic.CodeDoctorInternalDefect, "event-parse", msg, fixShowErrors)
		logger().Warn("parse error",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err,
			"line", jsonStr[:min(100, len(jsonStr))], issuequeue.Outcome(reportErr))
		return
	}
	mgr.dispatch(event)
}

// dispatchReplayRequest handles enveloped bgp-rib/replay-request and
// redistribute/replay-request across all active RIBManagers.
func (rp *ribPlugin) dispatchReplayRequest(text string) (bool, error) {
	if text == "" {
		return false, nil
	}
	if text[0] != '{' {
		return false, nil
	}
	var raw struct {
		Namespace string          `json:"namespace"`
		Event     string          `json:"event"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return false, fmt.Errorf("parse event envelope: %w", err)
	}
	if raw.Namespace == "" {
		return false, nil
	}
	if raw.Event != ribevents.EventReplayRequest {
		return false, nil
	}
	if raw.Namespace != ribevents.Namespace && raw.Namespace != redistevents.ReplayNamespace {
		return false, nil
	}
	var req replay.Request
	if err := json.Unmarshal(raw.Payload, &req); err != nil {
		return true, fmt.Errorf("decode replay-request for namespace %s: %w", raw.Namespace, err)
	}
	if raw.Namespace == ribevents.Namespace {
		rp.replayAllBestPaths(&req)
		return true, nil
	}
	for _, mgr := range rp.allRIBs() {
		mgr.replayRedistribute(&req)
	}
	return true, nil
}

// replayAllBestPaths replays FlowSpec and best-path state across every active
// instance under one bestChangeEmitMu hold, emitting one ReplayComplete once
// all instances have been flushed.
func (rp *ribPlugin) replayAllBestPaths(req *replay.Request) {
	if req == nil {
		return
	}
	ribs := rp.allRIBs()
	for _, mgr := range ribs {
		mgr.replayFlowSpecs()
	}
	eb := getEventBus()
	if eb == nil {
		return
	}
	bestChangeEmitMu.Lock()
	defer bestChangeEmitMu.Unlock()

	allEmitted := true
	for _, mgr := range ribs {
		collected := mgr.collectBestPaths()
		mgr.sendForkedRoutes()
		for famName, changes := range collected {
			batch := &bestChangeBatch{
				Protocol:        protocolNameBGP,
				NetworkInstance: mgr.networkInstance,
				Family:          famName,
				ReplayID:        req.ReplayID,
				Changes:         changes,
			}
			if _, err := ribevents.BestChange.Emit(eb, batch); err != nil {
				allEmitted = false
				var detail textbuf.Buffer
				detail.Str("replay emit failed for replay-id ").Uint(req.ReplayID).Str(" family ").Str(famName.String())
				mgr.reportEventNotEmitted("best-change-replay", "BMP, FIB, and monitoring consumers", detail.String(), err,
					"replay-id", req.ReplayID, "family", famName.String())
			}
		}
	}
	if !allEmitted {
		return
	}
	if _, err := ribevents.ReplayComplete.Emit(eb, &replay.Request{ReplayID: req.ReplayID}); err != nil {
		var detail textbuf.Buffer
		detail.Str("replay-complete emit failed for replay-id ").Uint(req.ReplayID)
		reportEventNotEmittedWithIssues(rp.issues, ribevents.EventReplayComplete, "BMP and late-joining consumers", detail.String(), err,
			"replay-id", req.ReplayID)
	}
}

// extractJSONNetworkInstance reads an optional "network-instance" string from
// a raw, enveloped, or bgp/rib-wrapped BGP JSON event. Returns canonical ""
// for absent or "default", or an error if the JSON is malformed.
func extractJSONNetworkInstance(jsonStr string) (string, error) {
	if jsonStr == "" {
		return "", nil
	}
	if jsonStr[0] != '{' {
		return "", nil
	}
	var outer struct {
		NetworkInstance string          `json:"network-instance"`
		Payload         json.RawMessage `json:"payload"`
		BGP             json.RawMessage `json:"bgp"`
		RIB             json.RawMessage `json:"rib"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &outer); err != nil {
		return "", err
	}
	if outer.NetworkInstance != "" {
		return normalizeInstanceName(outer.NetworkInstance), nil
	}
	for _, nested := range []json.RawMessage{outer.BGP, outer.RIB} {
		inst, err := extractNestedNetworkInstance(nested)
		if err != nil {
			return "", err
		}
		if inst != "" {
			return inst, nil
		}
	}
	if len(outer.Payload) > 0 && outer.Payload[0] == '{' {
		return extractJSONNetworkInstance(string(outer.Payload))
	}
	return "", nil
}

func extractNestedNetworkInstance(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if raw[0] != '{' {
		return "", nil
	}
	var inner struct {
		NetworkInstance string `json:"network-instance"`
	}
	if err := json.Unmarshal(raw, &inner); err != nil {
		return "", err
	}
	return normalizeInstanceName(inner.NetworkInstance), nil
}

// handleExecuteCommand dispatches an operator or internal command to the
// RIBManager for instance, with per-table routing for wire-inject and
// multi-instance routing for drain-replay.
func (rp *ribPlugin) handleExecuteCommand(instance sdk.CommandInstance, _, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
	if command == cmdInjectWireRoute {
		if len(pipe) > 0 {
			return statusError, "", refuseUndeclaredOperation(command, pipe[0].Name)
		}
		return rp.injectWireRouteCommand(instance, args)
	}
	if command == cmdDrainReplay {
		if len(pipe) > 0 {
			return statusError, "", refuseUndeclaredOperation(command, pipe[0].Name)
		}
		return rp.drainReplayCommand(instance.Name, args)
	}
	mgr, ok := rp.ribForInstance(instance.Name)
	if !ok {
		return statusError, "", errNoRIBForInstance(instance.Name)
	}
	return mgr.handleCommand(command, peer, args, pipe...)
}

// drainReplayCommand walks either one named RIBManager (when instanceName is
// non-empty), only the filtered instances named in "instance <name...>", or
// every active RIBManager when neither instance scope is given.
func (rp *ribPlugin) drainReplayCommand(instanceName string, args []string) (string, any, error) {
	req, err := parseDrainReplayArgs(args)
	if err != nil {
		return statusError, nil, err
	}
	if instanceName != "" {
		if !drainReplayMatchesInstance(instanceName, req.instances) {
			return statusDone, map[string]any{jsonKeyResent: 0, reconcileKeyRefused: 0, jsonKeyPeers: 0}, nil
		}
		mgr, ok := rp.ribForInstance(instanceName)
		if !ok {
			return statusError, "", errNoRIBForInstance(instanceName)
		}
		result, err := mgr.drainReplayWalk(req)
		if err != nil {
			return statusError, nil, err
		}
		return statusDone, result, nil
	}

	targets := rp.drainReplayTargets(req.instances)
	totalResent, totalRefused, totalPeers := 0, 0, 0
	for _, mgr := range targets {
		res, walkErr := mgr.drainReplayWalk(req)
		if walkErr != nil {
			return statusError, nil, walkErr
		}
		if n, ok := res[jsonKeyResent].(int); ok {
			totalResent += n
		}
		if n, ok := res[reconcileKeyRefused].(int); ok {
			totalRefused += n
		}
		if n, ok := res[jsonKeyPeers].(int); ok {
			totalPeers += n
		}
	}
	return statusDone, map[string]any{jsonKeyResent: totalResent, reconcileKeyRefused: totalRefused, jsonKeyPeers: totalPeers}, nil
}

func (rp *ribPlugin) drainReplayTargets(instances []string) []*RIBManager {
	if len(instances) == 0 {
		targets := rp.allRIBs()
		slices.SortFunc(targets, func(a, b *RIBManager) int {
			return cmp.Compare(a.networkInstance, b.networkInstance)
		})
		return targets
	}
	targets := make([]*RIBManager, 0, len(instances))
	for _, inst := range instances {
		if mgr, ok := rp.ribForInstance(inst); ok {
			targets = append(targets, mgr)
		}
	}
	return targets
}

// handleConfigOperationApply executes pre-Zone-2 SectionRetire operations for
// removed or rebound named instances' BGP sections, tearing down each retired
// RIBManager and withdrawing its cross-instance leaks before VRF teardown.
func (rp *ribPlugin) handleConfigOperationApply(input *sdk.ConfigOperationApplyInput) (*rpc.ConfigOperationApplyOutput, error) {
	if input.Operation.Type != rpc.OperationSectionRetire {
		return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	}
	instances := retiredBGPInstances(&input.Operation)
	if len(instances) == 0 {
		return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	}

	type retiringManager struct {
		inst string
		mgr  *RIBManager
	}
	var retiring []retiringManager

	rp.mu.Lock()
	if rp.retired == nil {
		rp.retired = make(map[string]retiredRIBInstance)
	}
	for _, inst := range instances {
		mgr, exists := rp.ribs[inst]
		if !exists {
			continue
		}
		snap := retiredRIBInstance{
			instance: inst,
			tableID:  mgr.tableNumber(),
		}
		if rp.runningCfg != nil {
			if icfg, ok := rp.runningCfg.instances[inst]; ok {
				snap.hasCfg = true
				snap.cfg = icfg
				snap.imports = slices.Clone(rp.runningCfg.imports)
			}
		}
		if !snap.hasCfg {
			snap.cfg = instanceRIBConfig{
				instance: inst,
				tableID:  mgr.tableNumber(),
				cfg:      unconfiguredRIB(),
			}
		}
		rp.retired[inst] = snap
		delete(rp.ribs, inst)
		delete(rp.tableToInstance, mgr.tableNumber())
		retiring = append(retiring, retiringManager{inst: inst, mgr: mgr})
	}
	rp.mu.Unlock()

	for _, r := range retiring {
		rp.retireManager(r.mgr)
	}
	return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
}

// handleConfigOperationRollback restores any retired instance RIBManagers if
// the transaction aborts during Zone 2 before ConfigTx.Apply runs.
func (rp *ribPlugin) handleConfigOperationRollback(_ sdk.ConfigOperationRollbackInput) error {
	return rp.restoreRetiredInstances()
}

// handleConfigOperationCommit discards SectionRetire undo state once the
// transaction commits.
func (rp *ribPlugin) handleConfigOperationCommit(_ sdk.ConfigOperationCommitInput) error {
	rp.clearRetiredInstances()
	return nil
}

// retireManager stops the RIB of a named instance that rp.ribs no longer holds:
// it remembers what is left of its hold, withdraws what other instances imported
// from its table, and tears it down.
func (rp *ribPlugin) retireManager(mgr *RIBManager) {
	rp.interruptHold(mgr)
	rp.withdrawAllLeaksFrom(mgr.tableNumber())
	mgr.teardownInstance()
}

// handleConfigComplete settles SectionRetire undo state at the whole-reload
// boundary when accepted or restores retired instances if rejected. The daemon
// calls it for every reload that changes a bgp block, because bgp-rib takes part
// in each of them, so an accepted one also tells the holds which peers are left.
// Both ways complete an instance that came back with no hold
// (selectionCompletion.returned).
func (rp *ribPlugin) handleConfigComplete(_ context.Context, input sdk.ConfigCompleteInput) error {
	defer rp.completion.settle()
	rp.settleMetricPeers()
	if input.Accepted {
		rp.clearRetiredInstances()
		rp.settleHolds()
		return nil
	}
	return rp.restoreRetiredInstances()
}

func (rp *ribPlugin) clearRetiredInstances() {
	rp.mu.Lock()
	rp.retired = nil
	rp.mu.Unlock()
}

func (rp *ribPlugin) restoreRetiredInstances() error {
	rp.mu.Lock()
	if len(rp.retired) == 0 {
		rp.mu.Unlock()
		return nil
	}
	snapshots := make([]retiredRIBInstance, 0, len(rp.retired))
	for inst := range rp.retired {
		snapshots = append(snapshots, rp.retired[inst])
	}
	rp.retired = nil
	rp.mu.Unlock()

	slices.SortFunc(snapshots, func(a, b retiredRIBInstance) int {
		return cmp.Compare(a.instance, b.instance)
	})

	var restoredImports []configredist.InstanceImportRule
	restoreImports := false
	for i := range snapshots {
		snap := &snapshots[i]
		if existing, ok := rp.ribForInstance(snap.instance); ok && existing.tableNumber() == snap.tableID {
			continue
		}
		created, err := rp.createInstanceManager(snap.instance, snap.tableID)
		if err != nil {
			return err
		}
		if err := created.installConfig(snap.cfg.cfg, false); err != nil {
			created.teardownInstance()
			return err
		}
		rp.resumeHold(created)
		rp.mu.Lock()
		if rp.stopped {
			rp.mu.Unlock()
			created.teardownInstance()
			return errRIBStopped
		}
		if existing, busy := rp.tableToInstance[snap.tableID]; busy && existing != snap.instance {
			rp.mu.Unlock()
			rp.interruptHold(created)
			created.teardownInstance()
			return fmt.Errorf("bgp-rib: table-id %d already owned by instance %q on rollback", snap.tableID, existing)
		}
		rp.ribs[snap.instance] = created
		rp.tableToInstance[snap.tableID] = snap.instance
		started := rp.started
		workerCtx := rp.workerCtx
		rp.mu.Unlock()
		rp.applyLocalAddresses(created)
		if started && workerCtx != nil {
			if err := created.startInstanceWorkers(workerCtx); err != nil {
				return err
			}
		}
		if snap.hasCfg {
			restoreImports = true
			restoredImports = snap.imports
		}
	}
	if restoreImports {
		rp.reconcileImportRules(restoredImports)
	}
	rp.mu.RLock()
	running := rp.runningCfg
	rp.mu.RUnlock()
	if running != nil {
		rp.completion.plan(selectionFeeds(running))
	}
	return nil
}

func retiredBGPInstances(op *rpc.ConfigOperation) []string {
	var out []string
	if len(op.Params.Config) > 0 {
		var sections []rpc.ConfigDiffSection
		if err := json.Unmarshal(op.Params.Config, &sections); err == nil {
			for _, sec := range sections {
				if sec.Root != instanceRootBGP {
					continue
				}
				inst := normalizeInstanceName(sec.NetworkInstance)
				if inst != "" && !slices.Contains(out, inst) {
					out = append(out, inst)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	if op.Root == instanceRootBGP || op.NetworkInstance != "" {
		inst := normalizeInstanceName(op.NetworkInstance)
		if inst != "" {
			out = append(out, inst)
		}
	}
	return out
}

// injectWireRouteCommand decodes `request bgp rib wire-inject` for either a
// bare per-table call (forwarded by opInjectWireRoute) or an instance-scoped
// CLI call (`request network instance <name> bgp rib wire-inject`).
func (rp *ribPlugin) injectWireRouteCommand(instance sdk.CommandInstance, args []string) (string, any, error) {
	if len(args) != 4 {
		return statusError, "", errInjectWireRouteCommandArgs
	}
	tableVal, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		return statusError, "", fmt.Errorf("inject-wire-route: invalid table-id %q: %w", args[0], err)
	}
	body, err := base64.StdEncoding.DecodeString(args[3])
	if err != nil {
		return statusError, "", fmt.Errorf("inject-wire-route: invalid base64 body: %w", err)
	}
	tableID := uint32(tableVal)
	if instance.Name != "" {
		mgr, ok := rp.ribForInstance(instance.Name)
		if !ok {
			return statusError, "", errNoRIBForInstance(instance.Name)
		}
		if tableID != mgr.tableNumber() {
			var problem, fix textbuf.Buffer
			problem.Str("bgp-rib: table-id ").Uint32(tableID).Str(" does not match network instance ").
				Str(instance.Name).Str(" (table-id ").Uint32(mgr.tableNumber()).Byte(')')
			fix.Str("request network instance ").Str(instance.Name).Str(" bgp rib wire-inject ").
				Uint32(mgr.tableNumber()).Byte(' ').Str(args[1]).Byte(' ').Str(args[2]).Str(" <base64-update-body>")
			return statusError, "", opererr.New(
				problem.String(),
				"an instance-scoped wire-inject command may only target that network instance's routing table",
				fix.String(),
			)
		}
		if err := mgr.handleInjectWireRoute(args[1], args[2], body); err != nil {
			return statusError, "", err
		}
		return statusDone, map[string]any{jsonKeyInjected: true}, nil
	}
	if err := rp.handleInjectWireRouteForTable(tableID, args[1], args[2], body); err != nil {
		return statusError, "", err
	}
	return statusDone, map[string]any{jsonKeyInjected: true}, nil
}

// handleSourcePolicy routes RFC 8212 source-policy lifecycle phases strictly by
// input.Source.NetworkInstance.
func (rp *ribPlugin) handleSourcePolicy(ctx context.Context, input rpc.SourcePolicyInput) error {
	mgr, ok := rp.ribForInstance(input.Source.NetworkInstance)
	if !ok {
		return errNoRIBForInstance(input.Source.NetworkInstance)
	}
	return mgr.handleSourcePolicy(ctx, input)
}

// handleCurrentSelection routes current-selection callbacks strictly by
// input.NetworkInstance.
func (rp *ribPlugin) handleCurrentSelection(ctx context.Context, input rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
	mgr, ok := rp.ribForInstance(input.NetworkInstance)
	if !ok {
		return nil, errNoRIBForInstance(input.NetworkInstance)
	}
	mgr.peerMu.Lock()
	d := mgr.selectedDispatch
	mgr.peerMu.Unlock()
	if d == nil {
		return nil, errors.New("bgp-rib: selected dispatcher is not initialized")
	}
	return d.currentSelection(ctx, input)
}

// handleOriginIntake routes origin-intake callbacks strictly by
// input.NetworkInstance.
func (rp *ribPlugin) handleOriginIntake(ctx context.Context, input rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
	mgr, ok := rp.ribForInstance(input.NetworkInstance)
	if !ok {
		return nil, errNoRIBForInstance(input.NetworkInstance)
	}
	mgr.peerMu.Lock()
	d := mgr.selectedDispatch
	mgr.peerMu.Unlock()
	if d == nil {
		return nil, errors.New("bgp-rib: selected dispatcher is not initialized")
	}
	return d.originIntake(ctx, input)
}

// settleEvents joins deferred output and source-lease settlement across every
// active RIBManager.
func (rp *ribPlugin) settleEvents(ctx context.Context) error {
	var errs []error
	for _, mgr := range rp.allRIBs() {
		if err := mgr.settleEvents(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// doctorCheck collects runtime doctor diagnostics across every active
// RIBManager.
func (rp *ribPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	var all []rpc.DoctorCheckDiagnostic
	for _, mgr := range rp.allRIBs() {
		findings, err := mgr.doctorCheck(name)
		if err != nil {
			return nil, err
		}
		if mgr.networkInstance != "" {
			for i := range findings {
				findings[i].Message = "network instance " + mgr.networkInstance + ": " + findings[i].Message
			}
		}
		all = append(all, findings...)
	}
	return all, nil
}

// recoveryRoutes dispatches recovery lookups strictly by
// request.NetworkInstance.
func (rp *ribPlugin) recoveryRoutes(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
	mgr, ok := rp.ribForInstance(request.NetworkInstance)
	if !ok {
		return nil, errNoRIBForInstance(request.NetworkInstance)
	}
	return mgr.recoveryRoutes(request)
}

func (rp *ribPlugin) flowSpecEligible(key ribevents.ValidationRoute, msgID uint64) bool {
	mgr, ok := rp.ribForInstance(key.NetworkInstance)
	if !ok {
		return false
	}
	return mgr.flowSpecEligible(key, msgID)
}

func (rp *ribPlugin) flowSpecPresent(key ribevents.ValidationRoute) bool {
	mgr, ok := rp.ribForInstance(key.NetworkInstance)
	if !ok {
		return false
	}
	return mgr.flowSpecPresent(key)
}

func (rp *ribPlugin) flowSpecPath(key ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
	mgr, ok := rp.ribForInstance(key.NetworkInstance)
	if !ok {
		return ribevents.FlowSpecPath{}, false
	}
	return mgr.flowSpecPath(key)
}

func (rp *ribPlugin) flowSpecRoutes() []ribevents.ValidationRoute {
	var all []ribevents.ValidationRoute
	for _, mgr := range rp.allRIBs() {
		all = append(all, mgr.flowSpecRoutes()...)
	}
	return all
}

func (rp *ribPlugin) flowSpecRedirectRefusedFor(key ribevents.ValidationRoute, msgID uint64) bool {
	mgr, ok := rp.ribForInstance(key.NetworkInstance)
	if !ok {
		return false
	}
	return mgr.flowSpecRedirectRefusedFor(key, msgID)
}

func (rp *ribPlugin) sourceProgress(route ribevents.ValidationRoute, min uint64) (bool, error) {
	mgr, ok := rp.ribForInstance(route.NetworkInstance)
	if !ok {
		return false, errNoRIBForInstance(route.NetworkInstance)
	}
	return mgr.sourceProgress(route, min)
}

// teardownInstance cleanly removes one named instance's RIBManager on config
// reload or rollback: withdraws every BGP best path and aggregate installed in
// its Loc-RIB table or forked sink, stops its workers and releases storage
// references, deletes its Prometheus gauges, and clears any active selection
// deferral and the next-hop lookup warning for that instance.
func (r *RIBManager) teardownInstance() {
	r.shutdownReceivedSourcesWith(true)
	r.clearRemovedMetricWarning()
	r.deleteMetrics()
	if r.completion != nil {
		r.completion.remove(r.networkInstance)
	}
	ribevents.ClearSelectionDeferredInInstance(r.networkInstance)
}

// withdrawAllInstalledLocRIB removes every BGP best path and synthesized
// aggregate currently mirrored by r from its Loc-RIB table or forked sink.
func (r *RIBManager) withdrawAllInstalledLocRIB() {
	batch := r.beginForkedBatch()
	defer batch.end()
	type installedPrefix struct {
		fam family.Family
		pfx netip.Prefix
	}
	var prefixes []installedPrefix
	if r.bestPrev != nil {
		for _, fam := range r.bestPrev.familyList() {
			if !storage.IsCIDRFamily(fam) {
				continue
			}
			fs := r.bestPrev.familyShards(fam, false)
			if fs == nil {
				continue
			}
			for i := range fs.shards {
				sh := &fs.shards[i]
				sh.mu.RLock()
				if sh.store.direct != nil {
					sh.store.direct.Iterate(func(pfx netip.Prefix, _ bestPrevRecord) bool {
						prefixes = append(prefixes, installedPrefix{fam: fam, pfx: pfx})
						return true
					})
				}
				sh.mu.RUnlock()
			}
		}
	}
	for _, entry := range prefixes {
		r.removeLocRIB(entry.fam, entry.pfx)
	}

	var aggregates []installedPrefix
	r.aggregateMu.Lock()
	for _, agg := range r.activeAggregates {
		if agg != nil {
			aggregates = append(aggregates, installedPrefix{fam: agg.Family, pfx: agg.Prefix})
		}
	}
	clear(r.activeAggregates)
	r.aggregateMu.Unlock()
	for _, entry := range aggregates {
		r.removeLocRIBInstance(entry.fam, entry.pfx, bgpLocRIBInstanceAggregate)
	}

	if remote := r.forkRIB; remote != nil {
		remote.mu.Lock()
		for key := range remote.installed {
			remote.sink.Remove(key.fam, key.prefix, bgpProtocolID, key.instance)
			remote.noteUnsentLocked(key.prefix)
		}
		clear(remote.installed)
		remote.mu.Unlock()
		r.holdForkedRoute()
	}
}

// deleteMetrics deletes all Prometheus gauge series belonging to r's
// network_instance so removing a VRF leaves no stale gauges behind.
func (r *RIBManager) deleteMetrics() {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	inst := r.metricInstance()
	m.routesIn.Delete(inst)
	m.routesOut.Delete(inst)
	for peer := range r.lastMetricsInPeers {
		m.routesInVec.Delete(peer, inst)
	}
	for peer := range r.lastMetricsOutPeers {
		m.routesOutVec.Delete(peer, inst)
	}
	clear(r.lastMetricsInPeers)
	clear(r.lastMetricsOutPeers)
	m.selectedCurrent.Delete(inst)
	m.selectedDestinations.Delete(inst)
	m.selectedPending.Delete(inst)
	m.selectedInFlight.Delete(inst)
	m.selectedFailures.Delete(inst)
	m.bestpathInternerSize.Delete("peers", inst)
	m.bestpathInternerSize.Delete("nexthops", inst)
	m.bestpathInternerSize.Delete("metrics", inst)
	for key := range r.lastMetricsBestprev {
		m.bestprevShardDepth.Delete(key.family, key.shard, inst)
	}
	clear(r.lastMetricsBestprev)
}
