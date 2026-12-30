// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE control-plane coordinator, label gating, and lock discipline
// Design: docs/architecture/mpls/mpls-kernel.md -- synchronous per-(VRF, AF) MPLS pop label gating before VPN origination
// RFC: standards/rfc/short/rfc4364.md -- PE VRF RD/RT control plane, same-PE VRF-to-VRF, and CE security
// Related: rib_l3vpn_config.go -- L3VPN PE config validation and Route Reflector detection
// Related: rib_l3vpn_import.go -- vpnImportStore keyed by (rd, fam, pfx) and CE BGP origination
// Related: rib_l3vpn_export.go -- CE BGP export with zero-copy attrpool reuse and Section 4.3.1 filtering
// Related: rib_l3vpn_nonbgp.go -- lightweight non-BGP VRF lifecycle (in-process Loc-RIB and forked route-change)

package rib

import (
	"context"
	"encoding/json"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// vpnLocRIBInstance distinguishes imported L3VPN PE routes in Loc-RIB from
	// local VRF BGP routes (bgpLocRIBInstance), aggregates (+1), and labeled
	// unicast (+2). Never re-exported back into VPNv4/VPNv6.
	vpnLocRIBInstance = ribevents.LocRIBInstanceVPNImport

	// vpnImportedOwnerMask marks a synthetic storeOwner in RIBManager encoding
	// the origin VRF table ID (same-PE RFC 4364 Section 4.3.6) or DefaultTableID
	// for remote MPLS-labeled VPN routes.
	vpnImportedOwnerMask uint64 = 1 << 62
)

func vpnImportedStoreOwner(sourceTable uint32) uint64 {
	return vpnImportedOwnerMask | uint64(sourceTable)
}

func isVPNImportedOwner(owner uint64) bool {
	return owner&vpnImportedOwnerMask != 0
}

func vpnImportedSourceTable(owner uint64) uint32 {
	return uint32(owner &^ vpnImportedOwnerMask)
}

type l3vpnPEMetrics struct {
	importedRoutes metrics.Counter
	exportedRoutes metrics.Counter
	withdrawnVPN   metrics.Counter
	nonBGPExports  metrics.Counter
}

var l3vpnPEMetricsPtr atomic.Pointer[l3vpnPEMetrics]

// SetL3VPNPEMetricsRegistry creates L3VPN PE import/export metrics from reg.
// Called via ConfigureMetrics callback before RunEngine.
func SetL3VPNPEMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		l3vpnPEMetricsPtr.Store(nil)
		return
	}
	l3vpnPEMetricsPtr.Store(&l3vpnPEMetrics{
		importedRoutes: reg.Counter("ze_rib_l3vpn_imported_routes_total", "L3VPN PE routes imported into VRF routing tables."),
		exportedRoutes: reg.Counter("ze_rib_l3vpn_exported_routes_total", "L3VPN PE VPNv4/VPNv6 routes originated from VRF customer routes."),
		withdrawnVPN:   reg.Counter("ze_rib_l3vpn_withdrawn_routes_total", "L3VPN PE VPNv4/VPNv6 routes withdrawn from BGP."),
		nonBGPExports:  reg.Counter("ze_rib_l3vpn_nonbgp_exports_total", "L3VPN PE non-BGP customer routes exported from VRFs."),
	})
}

func incL3VPNImported() {
	if m := l3vpnPEMetricsPtr.Load(); m != nil {
		m.importedRoutes.Inc()
	}
}

func incL3VPNExported() {
	if m := l3vpnPEMetricsPtr.Load(); m != nil {
		m.exportedRoutes.Inc()
	}
}

func incL3VPNWithdrawn() {
	if m := l3vpnPEMetricsPtr.Load(); m != nil {
		m.withdrawnVPN.Inc()
	}
}

func incL3VPNNonBGPExported() {
	if m := l3vpnPEMetricsPtr.Load(); m != nil {
		m.nonBGPExports.Inc()
	}
}

// l3vpnUpdateSink abstracts `UpdateRouteRequestResult` so both live SDK
// plugins and unit tests can observe/execute `update hex ...` commands.
type l3vpnUpdateSink interface {
	UpdateRoute(ctx context.Context, input rpc.UpdateRouteInput) error
}

type sdkL3VPNUpdateSink struct {
	plugin *sdk.Plugin
}

func (s sdkL3VPNUpdateSink) UpdateRoute(ctx context.Context, input rpc.UpdateRouteInput) error {
	if s.plugin == nil {
		return nil
	}
	_, err := s.plugin.UpdateRouteRequestResult(ctx, input)
	return err
}

// l3vpnPluginControllers attaches an *l3vpnPEController to each *ribPlugin
// without adding fields to ribPlugin.
var l3vpnPluginControllers sync.Map

// l3vpnManagerRegistry attaches an *l3vpnManagerState to each *RIBManager
// without adding fields to RIBManager.
var l3vpnManagerRegistry sync.Map

type l3vpnManagerState struct {
	mgr *RIBManager

	// allowCE is the CE Route Target policy of the VRF, nil when it has none.
	allowCE atomic.Pointer[[]attribute.ExtendedCommunity]

	// mu guards the fields below: a config reload rewrites them on a live manager.
	mu       sync.Mutex
	ctrl     *l3vpnPEController
	instance string
	tableID  uint32
	imported *vpnImportStore
}

func newL3VPNManagerState(mgr *RIBManager, ctrl *l3vpnPEController, instance string, tableID uint32) *l3vpnManagerState {
	return &l3vpnManagerState{
		mgr:      mgr,
		ctrl:     ctrl,
		instance: instance,
		tableID:  tableID,
		imported: newVPNImportStore(),
	}
}

func setManagerAllowCE(st *l3vpnManagerState, allowCE []attribute.ExtendedCommunity) {
	if st == nil {
		return
	}
	if len(allowCE) == 0 {
		st.allowCE.Store(nil)
		return
	}
	copied := slices.Clone(allowCE)
	st.allowCE.Store(&copied)
}

func attachManagerToL3VPN(mgr *RIBManager, ctrl *l3vpnPEController, instance string, tableID uint32) *l3vpnManagerState {
	if mgr == nil {
		return nil
	}
	var allowCE []attribute.ExtendedCommunity
	if ctrl != nil && instance != "" {
		if vcfg, ok := ctrl.lookupVRFByName(instance); ok {
			allowCE = vcfg.routeTargets.AllowCEWire
		}
	}
	if existing, ok := l3vpnManagerRegistry.Load(mgr); ok {
		if st, ok := existing.(*l3vpnManagerState); ok {
			st.mu.Lock()
			st.ctrl = ctrl
			st.instance = instance
			st.tableID = tableID
			setManagerAllowCE(st, allowCE)
			st.mu.Unlock()
			return st
		}
	}
	st := newL3VPNManagerState(mgr, ctrl, instance, tableID)
	setManagerAllowCE(st, allowCE)
	actual, _ := l3vpnManagerRegistry.LoadOrStore(mgr, st)
	if stored, ok := actual.(*l3vpnManagerState); ok {
		setManagerAllowCE(stored, allowCE)
		return stored
	}
	return st
}

func detachManagerFromL3VPN(mgr *RIBManager) {
	if mgr == nil {
		return
	}
	existing, ok := l3vpnManagerRegistry.LoadAndDelete(mgr)
	if !ok {
		return
	}
	st, ok := existing.(*l3vpnManagerState)
	if !ok {
		return
	}
	st.mu.Lock()
	entries := st.imported.clearLocked()
	st.mu.Unlock()
	for i := range entries {
		entries[i].entry.Release()
	}
}

func loadL3VPNManagerState(mgr *RIBManager) (*l3vpnManagerState, bool) {
	if mgr == nil {
		return nil, false
	}
	v, ok := l3vpnManagerRegistry.Load(mgr)
	if !ok {
		return nil, false
	}
	st, ok := v.(*l3vpnManagerState)
	return st, ok
}

// l3vpnPEController coordinates L3VPN PE VPNv4/VPNv6 import, export, label
// allocation, and non-BGP VRF state across all instances inside one ribPlugin.
type l3vpnPEController struct {
	rp     *ribPlugin
	ctx    context.Context //nolint:containedctx // controller lifecycle lifetime for asynchronous non-BGP worker and label RPCs
	cancel context.CancelFunc
	wg     sync.WaitGroup

	allocator *l3vpnLabelAllocator

	mu               sync.Mutex
	updateSink       l3vpnUpdateSink
	forkSinkFactory  func(tableID uint32) (*routeinstall.Sink, error)
	resolveDistance  func(tableID uint32, nh netip.Addr) bool
	vrfs             map[string]l3vpnVRFConfig
	tableToVRF       map[uint32]string
	distances        map[string]uint8
	isRouteReflector bool

	// defaultVPN records the current best-path VPN routes elected in default so
	// reload/VRF creation can immediately import matching routes.
	defaultVPN map[string]defaultVPNBest
	// localBest records local customer best entries (CE BGP or non-BGP)
	// keyed by (vrfName, fam, pfx) so VRF policy reload re-exports cleanly.
	localBest map[localCustomerKey]localCustomerEntry
	// originatedVPN records the VPN NLRI wire state currently originated into default.
	originatedVPN map[localCustomerKey]originatedVPNState
	// originatedCE records prefixes originated into a VRF's CE BGP peers.
	originatedCE map[originatedCEKey]originatedCEState
	// samePESent tracks RFC 4364 Section 4.3.6 same-PE deliveries from srcVRF -> dstVRFs.
	samePESent map[localCustomerKey][]string

	nonBGP            map[uint32]*nonBGPVRFState
	forkSinks         map[uint32]*routeinstall.Sink
	defaultTableUnsub func()
	nonBGPWorkers     atomic.Bool
	ready             atomic.Bool
	nonBGPCh          chan nonBGPLocEvent
}

type localCustomerKey struct {
	vrfName string
	fam     family.Family
	pfx     netip.Prefix
}

type localCustomerEntry struct {
	entry storage.RouteEntry
	isCE  bool
}

type originatedVPNState struct {
	fam      family.Family
	nlri     []byte
	attrHash uint64
	label    uint32
}

type originatedCEKey struct {
	vrfName string
	fam     family.Family
	pfx     netip.Prefix
}

type originatedCEState struct {
	fam          family.Family
	nlri         []byte
	strippedWire []byte
	attrHash     uint64
	sent         bool
}

func newL3VPNPEController(rp *ribPlugin) *l3vpnPEController {
	baseCtx := context.Background()
	var sdkPlugin *sdk.Plugin
	if rp != nil {
		if rp.ctx != nil {
			baseCtx = rp.ctx
		}
		sdkPlugin = rp.plugin
	}
	ctx, cancel := context.WithCancel(baseCtx)
	var mplsClient l3vpnMPLSClient
	var updSink l3vpnUpdateSink
	if sdkPlugin != nil {
		mplsClient = sdkPlugin
		updSink = sdkL3VPNUpdateSink{plugin: sdkPlugin}
	}
	alloc := newL3VPNLabelAllocator(mplsClient)
	if rp != nil {
		if rp.plugin != nil && rp.issues != nil {
			alloc.SetIssues(rp.issues)
		}
	}
	ctrl := &l3vpnPEController{
		rp:            rp,
		ctx:           ctx,
		cancel:        cancel,
		allocator:     alloc,
		updateSink:    updSink,
		vrfs:          make(map[string]l3vpnVRFConfig),
		tableToVRF:    make(map[uint32]string),
		distances:     originDefaultDistances(),
		defaultVPN:    make(map[string]defaultVPNBest),
		localBest:     make(map[localCustomerKey]localCustomerEntry),
		originatedVPN: make(map[localCustomerKey]originatedVPNState),
		originatedCE:  make(map[originatedCEKey]originatedCEState),
		samePESent:    make(map[localCustomerKey][]string),
		nonBGP:        make(map[uint32]*nonBGPVRFState),
		forkSinks:     make(map[uint32]*routeinstall.Sink),
		nonBGPCh:      make(chan nonBGPLocEvent, 1024),
	}
	if rp != nil {
		ctrl.resolveDistance = func(tableID uint32, nh netip.Addr) bool {
			return rp.resolveTableDistance(tableID, nh).Resolved
		}
	}
	isMock := rp == nil
	if !isMock {
		isMock = rp.plugin == nil
	}
	ctrl.ready.Store(isMock)
	return ctrl
}

func (rp *ribPlugin) l3vpnController(create bool) *l3vpnPEController {
	if rp == nil {
		return nil
	}
	if v, ok := l3vpnPluginControllers.Load(rp); ok {
		if ctrl, ok := v.(*l3vpnPEController); ok {
			return ctrl
		}
	}
	if !create {
		return nil
	}
	ctrl := newL3VPNPEController(rp)
	actual, loaded := l3vpnPluginControllers.LoadOrStore(rp, ctrl)
	if loaded {
		ctrl.cancel()
		if stored, ok := actual.(*l3vpnPEController); ok {
			return stored
		}
	}
	return ctrl
}

// setL3VPNMPLSClient installs an MPLS client implementation for tests.
func (rp *ribPlugin) setL3VPNMPLSClient(client l3vpnMPLSClient) {
	ctrl := rp.l3vpnController(true)
	if ctrl == nil {
		return
	}
	ctrl.allocator.mu.Lock()
	ctrl.allocator.client = client
	ctrl.allocator.mu.Unlock()
}

// setL3VPNUpdateSink installs an update route sink for tests.
func (rp *ribPlugin) setL3VPNUpdateSink(sink l3vpnUpdateSink) {
	ctrl := rp.l3vpnController(true)
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	ctrl.updateSink = sink
	ctrl.mu.Unlock()
}

// setL3VPNRouteInstallFactory overrides forked routeinstall sink creation for tests.
func (rp *ribPlugin) setL3VPNRouteInstallFactory(factory func(tableID uint32) (*routeinstall.Sink, error)) {
	ctrl := rp.l3vpnController(true)
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	ctrl.forkSinkFactory = factory
	ctrl.mu.Unlock()
}

func (ctrl *l3vpnPEController) startNonBGPWorkerLocked() {
	if ctrl.nonBGPWorkers.Swap(true) {
		return
	}
	ctrl.wg.Add(1)
	go ctrl.runNonBGPWorker()
}

// reconcileL3VPN reconciles VRF L3VPN state, labels, non-BGP listeners, and
// active imports/exports when ribPluginConfig is installed or reloaded.
func (rp *ribPlugin) reconcileL3VPN(cfg ribPluginConfig) {
	if rp == nil {
		return
	}
	create := len(cfg.l3vpn) > 0
	ctrl := rp.l3vpnController(create)
	if ctrl == nil {
		return
	}

	ctrl.attachRegisteredManagers()
	ctrl.reconcileConfig(cfg)
}

func (ctrl *l3vpnPEController) attachRegisteredManagers() {
	if ctrl.rp == nil {
		return
	}
	ctrl.rp.mu.RLock()
	defaultMgr := ctrl.rp.defaultRIB
	ribsSnapshot := make(map[string]*RIBManager, len(ctrl.rp.ribs))
	maps.Copy(ribsSnapshot, ctrl.rp.ribs)
	ctrl.rp.mu.RUnlock()

	if defaultMgr != nil {
		attachManagerToL3VPN(defaultMgr, ctrl, "", defaultMgr.tableNumber())
	}
	for name, mgr := range ribsSnapshot {
		if mgr == nil {
			continue
		}
		attachManagerToL3VPN(mgr, ctrl, name, mgr.tableNumber())
	}
}

func (ctrl *l3vpnPEController) reconcileConfig(cfg ribPluginConfig) {
	var (
		addedOrChanged []l3vpnVRFConfig
		removed        []l3vpnVRFConfig
		needReplay     []l3vpnVRFConfig
		allowCEChanged []string
	)

	ctrl.mu.Lock()
	oldVRFs := make(map[string]l3vpnVRFConfig, len(ctrl.vrfs))
	maps.Copy(oldVRFs, ctrl.vrfs)
	oldRR := ctrl.isRouteReflector

	newVRFs := make(map[string]l3vpnVRFConfig, len(cfg.l3vpn))
	newTableMap := make(map[uint32]string, len(cfg.l3vpn))
	for name := range cfg.l3vpn {
		vcfg := cfg.l3vpn[name]
		newVRFs[name] = vcfg
		newTableMap[vcfg.tableID] = name
		prev, existed := oldVRFs[name]
		if !existed {
			addedOrChanged = append(addedOrChanged, vcfg)
			if !vcfg.hasBGP {
				needReplay = append(needReplay, vcfg)
			} else if len(vcfg.routeTargets.AllowCEWire) > 0 {
				allowCEChanged = append(allowCEChanged, name)
			}
			continue
		}
		if vcfg.hasBGP && !slices.Equal(prev.routeTargets.AllowCEWire, vcfg.routeTargets.AllowCEWire) {
			allowCEChanged = append(allowCEChanged, name)
		}
		if !prev.Equal(vcfg) {
			addedOrChanged = append(addedOrChanged, vcfg)
			if !vcfg.hasBGP {
				if prev.tableID != vcfg.tableID {
					needReplay = append(needReplay, vcfg)
				}
			}
		}
	}
	for name := range oldVRFs {
		if _, ok := newVRFs[name]; !ok {
			removed = append(removed, oldVRFs[name])
			if oldVRFs[name].hasBGP && len(oldVRFs[name].routeTargets.AllowCEWire) > 0 {
				allowCEChanged = append(allowCEChanged, name)
			}
		}
	}

	if len(cfg.defaultCfg.distances) > 0 {
		ctrl.distances = make(map[string]uint8, len(cfg.defaultCfg.distances))
		maps.Copy(ctrl.distances, cfg.defaultCfg.distances)
	}
	ctrl.vrfs = newVRFs
	ctrl.tableToVRF = newTableMap
	ctrl.isRouteReflector = cfg.isRouteReflector
	ctrl.mu.Unlock()

	for name := range newVRFs {
		vcfg := newVRFs[name]
		if vcfg.hasBGP {
			ctrl.syncManagerAllowCE(name, vcfg.routeTargets.AllowCEWire)
		}
	}
	for i := range removed {
		if removed[i].hasBGP {
			ctrl.syncManagerAllowCE(removed[i].name, nil)
		}
	}

	// Tear down removed VRFs outside locks: withdraw originated routes,
	// clear imported/non-BGP entries, and release MPLS labels.
	for i := range removed {
		ctrl.teardownRemovedVRF(&removed[i])
	}

	for _, name := range allowCEChanged {
		if mgr := ctrl.ribManagerForVRF(name); mgr != nil {
			mgr.reselectAIGPRoutes()
		}
	}

	// Defer MPLS label RPCs, non-BGP workers/replays, and route exports until
	// Stage 5 OnStarted has completed the plugin startup handshake.
	if !ctrl.ready.Load() {
		return
	}

	// Reconcile labels and non-BGP observers for added or modified VRFs.
	for i := range addedOrChanged {
		vcfg := &addedOrChanged[i]
		if old, existed := oldVRFs[vcfg.name]; existed {
			needRelease := old.tableID != vcfg.tableID
			if len(vcfg.routeTargets.ExportWire) == 0 {
				needRelease = true
			}
			if needRelease {
				ctrl.withdrawVRFOriginations(&old)
				_ = ctrl.allocator.ReleaseVRFLabels(ctrl.ctx, old.tableID)
				if old.tableID != vcfg.tableID {
					ctrl.teardownNonBGPVRF(old.tableID)
				}
			}
		}
		if vcfg.hasBGP {
			ctrl.teardownNonBGPVRF(vcfg.tableID)
		} else {
			ctrl.ensureNonBGPVRF(vcfg)
		}
	}

	// Allocate or retry MPLS labels for every export-enabled VRF.
	vrfsSnap, _ := ctrl.snapshotVRFs()
	hasBGPVRF := false
	for i := range vrfsSnap {
		if vrfsSnap[i].hasBGP {
			hasBGPVRF = true
			break
		}
	}
	if hasBGPVRF {
		ctrl.ensureDefaultTableWatch()
	}
	recoveredLabels := ctrl.ensureAndRecoverVRFLabels(ctrl.ctx, vrfsSnap)

	if len(needReplay) > 0 {
		ctrl.requestNonBGPRedistReplay()
	}

	changed := len(addedOrChanged) > 0
	if len(removed) > 0 {
		changed = true
	}
	if oldRR != cfg.isRouteReflector {
		changed = true
	}
	if changed || recoveredLabels {
		ctrl.reevaluateDefaultVPNImports()
		ctrl.reevaluateLocalExports()
	}
}

// ensureAndRecoverVRFLabels ensures MPLS VRF pop labels are allocated and
// installed for every export-enabled VRF still missing active labels.
// Reports whether any VRF newly obtained labels.
func (ctrl *l3vpnPEController) ensureAndRecoverVRFLabels(ctx context.Context, vrfs []l3vpnVRFConfig) bool {
	recovered := false
	for i := range vrfs {
		vcfg := &vrfs[i]
		if len(vcfg.routeTargets.ExportWire) == 0 {
			continue
		}
		if _, have := ctrl.allocator.LabelsForTable(vcfg.tableID); have {
			continue
		}
		if _, err := ctrl.allocator.EnsureVRFLabels(ctx, vcfg.tableID); err == nil {
			recovered = true
		}
	}
	return recovered
}

// startL3VPN activates L3VPN PE label allocation, non-BGP VRF observers, and
// initial route imports/exports once Stage 5 OnStarted has opened engine RPCs.
func (rp *ribPlugin) startL3VPN(ctx context.Context) {
	if rp == nil {
		return
	}
	ctrl := rp.l3vpnController(false)
	if ctrl == nil {
		return
	}
	ctrl.ready.Store(true)

	vrfs, _ := ctrl.snapshotVRFs()
	_ = ctrl.ensureAndRecoverVRFLabels(ctx, vrfs)

	hasNonBGP := false
	hasBGP := false
	for i := range vrfs {
		vcfg := &vrfs[i]
		if vcfg.hasBGP {
			hasBGP = true
			continue
		}
		ctrl.ensureNonBGPVRF(vcfg)
		hasNonBGP = true
	}
	if hasBGP {
		ctrl.ensureDefaultTableWatch()
	}
	if hasNonBGP {
		ctrl.requestNonBGPRedistReplay()
	}
	ctrl.reevaluateDefaultVPNImports()
	ctrl.reevaluateLocalExports()
}

// ensureDefaultTableWatch subscribes once to table 254 (default) Loc-RIB
// changes so BGP VRF imported VPN routes whose transport next-hop is resolved in
// table 254 are re-selected whenever table 254 reachability changes.
func (ctrl *l3vpnPEController) ensureDefaultTableWatch() {
	ctrl.mu.Lock()
	already := ctrl.defaultTableUnsub != nil
	if !already {
		ctrl.startNonBGPWorkerLocked()
	}
	ctrl.mu.Unlock()
	if already {
		return
	}
	tables := locrib.DefaultTables()
	if tables == nil {
		return
	}
	tbl, err := tables.Table(ni.DefaultTableID)
	if err != nil {
		return
	}
	if tbl == nil {
		return
	}
	unsub := tbl.OnChange(func(_ locrib.Change) {
		ctrl.enqueueDefaultTableImportReeval()
	})
	ctrl.mu.Lock()
	if ctrl.defaultTableUnsub == nil {
		ctrl.defaultTableUnsub = unsub
		unsub = nil
	}
	ctrl.mu.Unlock()
	if unsub != nil {
		unsub()
	}
}

// reevaluateDefaultTableBGPVRFImports re-runs best-path selection on every BGP
// VRF prefix that currently holds an imported VPN candidate resolving via table
// 254 (`DefaultTableID`).
func (ctrl *l3vpnPEController) reevaluateDefaultTableBGPVRFImports() {
	vrfs, _ := ctrl.snapshotVRFs()
	for i := range vrfs {
		vcfg := &vrfs[i]
		if !vcfg.hasBGP {
			continue
		}
		mgr := ctrl.ribManagerForVRF(vcfg.name)
		if mgr == nil {
			continue
		}
		st, ok := loadL3VPNManagerState(mgr)
		if !ok {
			continue
		}
		var seen map[vpnPrefixKey]struct{}
		st.mu.Lock()
		for pk, keys := range st.imported.byPrefix {
			for _, k := range keys {
				item, exists := st.imported.byKey[k]
				if !exists {
					continue
				}
				if item.nextHopTableID != ni.DefaultTableID {
					continue
				}
				if seen == nil {
					seen = make(map[vpnPrefixKey]struct{})
				}
				seen[pk] = struct{}{}
				break
			}
		}
		st.mu.Unlock()
		for pk := range seen {
			mgr.reselectVPNImportedPrefix(pk.fam, pk.pfx)
		}
	}
}

// shutdownL3VPN tears down L3VPN PE workers, releases allocated MPLS labels, and
// detaches plugin and RIBManager registrations on plugin shutdown.
func (rp *ribPlugin) shutdownL3VPN() {
	if rp == nil {
		return
	}
	v, ok := l3vpnPluginControllers.LoadAndDelete(rp)
	if !ok {
		return
	}
	ctrl, ok := v.(*l3vpnPEController)
	if !ok {
		return
	}
	ctrl.shutdown()
}

// notifyL3VPNPeerUp triggers re-evaluation/re-origination of pending L3VPN VPNv4/VPNv6
// or VRF CE routes when a BGP peer transitions up or attaches after local routes arrived.
func (r *RIBManager) notifyL3VPNPeerUp(peer netip.Addr) {
	if r == nil {
		return
	}
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		return
	}
	st.mu.Lock()
	ctrl := st.ctrl
	instance := st.instance
	st.mu.Unlock()
	if ctrl == nil {
		return
	}
	if !ctrl.ready.Load() {
		return
	}
	isMock := ctrl.rp == nil
	if !isMock {
		isMock = ctrl.rp.plugin == nil
	}
	if isMock {
		ctrl.handlePeerUpResync(instance, peer)
		return
	}
	ctrl.enqueuePeerUpResync(instance, peer)
}

func (ctrl *l3vpnPEController) shutdown() {
	ctrl.mu.Lock()
	defaultUnsub := ctrl.defaultTableUnsub
	ctrl.defaultTableUnsub = nil
	ctrl.mu.Unlock()
	if defaultUnsub != nil {
		defaultUnsub()
	}

	ctrl.cancel()
	ctrl.wg.Wait()

	ctrl.mu.Lock()
	vrfs := make([]l3vpnVRFConfig, 0, len(ctrl.vrfs))
	for name := range ctrl.vrfs {
		vrfs = append(vrfs, ctrl.vrfs[name])
	}
	nonBGPTables := make([]uint32, 0, len(ctrl.nonBGP))
	for tid := range ctrl.nonBGP {
		nonBGPTables = append(nonBGPTables, tid)
	}
	defaultSnap := make([]defaultVPNBest, 0, len(ctrl.defaultVPN))
	for k := range ctrl.defaultVPN {
		defaultSnap = append(defaultSnap, ctrl.defaultVPN[k])
		delete(ctrl.defaultVPN, k)
	}
	localSnap := make([]localCustomerEntry, 0, len(ctrl.localBest))
	for k := range ctrl.localBest {
		localSnap = append(localSnap, ctrl.localBest[k])
		delete(ctrl.localBest, k)
	}
	ctrl.mu.Unlock()

	for _, tid := range nonBGPTables {
		ctrl.teardownNonBGPVRF(tid)
	}
	for i := range vrfs {
		ctrl.teardownRemovedVRF(&vrfs[i])
	}
	for i := range defaultSnap {
		defaultSnap[i].release()
	}
	for i := range localSnap {
		localSnap[i].entry.Release()
	}
	_ = ctrl.allocator.ReleaseAllLabels(context.Background())

	var attached []*RIBManager
	l3vpnManagerRegistry.Range(func(k, v any) bool {
		st, ok := v.(*l3vpnManagerState)
		if !ok {
			return true
		}
		st.mu.Lock()
		belongs := st.ctrl == ctrl
		st.mu.Unlock()
		if !belongs {
			return true
		}
		if mgr, ok := k.(*RIBManager); ok {
			attached = append(attached, mgr)
		}
		return true
	})
	for _, mgr := range attached {
		detachManagerFromL3VPN(mgr)
	}

	if ctrl.rp != nil {
		ctrl.rp.mu.RLock()
		defaultMgr := ctrl.rp.defaultRIB
		ribsSnapshot := make([]*RIBManager, 0, len(ctrl.rp.ribs))
		for _, mgr := range ctrl.rp.ribs {
			ribsSnapshot = append(ribsSnapshot, mgr)
		}
		ctrl.rp.mu.RUnlock()
		detachManagerFromL3VPN(defaultMgr)
		for _, mgr := range ribsSnapshot {
			detachManagerFromL3VPN(mgr)
		}
	}
}

func (ctrl *l3vpnPEController) teardownRemovedVRF(vcfg *l3vpnVRFConfig) {
	ctrl.teardownNonBGPVRF(vcfg.tableID)
	ctrl.withdrawVRFOriginations(vcfg)
	ctrl.clearVRFImports(vcfg)
	_ = ctrl.allocator.ReleaseVRFLabels(ctrl.ctx, vcfg.tableID)
}

func (ctrl *l3vpnPEController) lookupVRFByName(name string) (l3vpnVRFConfig, bool) {
	ctrl.mu.Lock()
	vcfg, ok := ctrl.vrfs[name]
	ctrl.mu.Unlock()
	return vcfg, ok
}

func (ctrl *l3vpnPEController) lookupVRFByTable(tableID uint32) (l3vpnVRFConfig, bool) {
	ctrl.mu.Lock()
	name, ok := ctrl.tableToVRF[tableID]
	if !ok {
		ctrl.mu.Unlock()
		return l3vpnVRFConfig{}, false
	}
	vcfg, ok := ctrl.vrfs[name]
	ctrl.mu.Unlock()
	return vcfg, ok
}

func (ctrl *l3vpnPEController) snapshotVRFs() ([]l3vpnVRFConfig, bool) {
	ctrl.mu.Lock()
	out := make([]l3vpnVRFConfig, 0, len(ctrl.vrfs))
	for name := range ctrl.vrfs {
		out = append(out, ctrl.vrfs[name])
	}
	isRR := ctrl.isRouteReflector
	ctrl.mu.Unlock()
	return out, isRR
}

func (ctrl *l3vpnPEController) syncManagerAllowCE(vrfName string, allowCE []attribute.ExtendedCommunity) {
	mgr := ctrl.ribManagerForVRF(vrfName)
	if mgr == nil {
		return
	}
	st, ok := loadL3VPNManagerState(mgr)
	if !ok {
		st = attachManagerToL3VPN(mgr, ctrl, vrfName, mgr.tableNumber())
	}
	setManagerAllowCE(st, allowCE)
}

func (r *RIBManager) ceRouteTargetsAllowed(entry storage.RouteEntry) bool {
	st, ok := loadL3VPNManagerState(r)
	// refuse-by-default: guards candidateAdmissionExclusion -- non-L3VPN RIBManagers have no VRF allow-ce policy, so CE RT candidacy restriction does not apply
	if !ok {
		return true
	}
	// Best-path selection runs beside a config reload, so it reads the policy alone:
	// st.mu guards instance, and the default instance never has a policy.
	allowPtr := st.allowCE.Load()
	if allowPtr == nil {
		return true
	}
	if len(*allowPtr) == 0 {
		return true
	}
	b := entry.GetBundle()
	if !b.ExtCommunities.IsValid() {
		return true
	}
	data, err := pool.ExtCommunities.Get(b.ExtCommunities)
	// refuse-by-default: guards candidateAdmissionExclusion -- unreadable EXT_COMMUNITIES fails closed when allow-ce is configured
	if err != nil {
		return false
	}
	for off := 0; off+8 <= len(data); off += 8 {
		var ec attribute.ExtendedCommunity
		copy(ec[:], data[off:off+8])
		if !attribute.IsRouteTarget(ec) {
			continue
		}
		if !slices.Contains(*allowPtr, ec) {
			return false
		}
	}
	return true
}

func (ctrl *l3vpnPEController) ribManagerForVRF(vrfName string) *RIBManager {
	if ctrl.rp == nil {
		return nil
	}
	ctrl.rp.mu.RLock()
	var mgr *RIBManager
	if vrfName == "" {
		mgr = ctrl.rp.defaultRIB
	} else {
		mgr = ctrl.rp.ribs[vrfName]
	}
	ctrl.rp.mu.RUnlock()
	return mgr
}

func parseL3VPNEnvelope(text string) (ns, event, payload string, ok bool) {
	if text == "" {
		return "", "", "", false
	}
	if text[0] != '{' {
		return "", "", "", false
	}
	var raw struct {
		Namespace string          `json:"namespace"`
		Event     string          `json:"event"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return "", "", "", false
	}
	if raw.Namespace == "" {
		return "", "", "", false
	}
	if raw.Event == "" {
		return "", "", "", false
	}
	return raw.Namespace, raw.Event, string(raw.Payload), true
}

// dispatchL3VPNEvent parses an event-bus JSON envelope and routes L3VPN
// messages (`mpls-fib:replay-request` and `<proto>:route-change`) to the PE
// controller. Returns (false, nil) for unrelated or non-JSON messages.
func (rp *ribPlugin) dispatchL3VPNEvent(text string) (bool, error) {
	ns, ev, payload, ok := parseL3VPNEnvelope(text)
	if !ok {
		return false, nil
	}
	rp.mu.RLock()
	ctx := rp.workerCtx
	rp.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}
	return rp.handleL3VPNBusEvent(ctx, ns, ev, payload)
}

// handleL3VPNBusEvent dispatches L3VPN-related bus events delivered to the
// single-process bgp-rib runtime (mpls-fib replay-request and forked non-BGP
// route-change / replay-request messages). Reports whether the event belonged to L3VPN.
func (rp *ribPlugin) handleL3VPNBusEvent(ctx context.Context, ns, eventType, payloadJSON string) (bool, error) {
	ctrl := rp.l3vpnController(false)
	if ctrl == nil {
		return false, nil
	}
	if ns == "mpls-fib" {
		if eventType == "replay-request" {
			var req replay.Request
			if payloadJSON != "" {
				if err := json.Unmarshal([]byte(payloadJSON), &req); err != nil {
					slogutil.PluginLogger(pluginName, "").Debug("l3vpn mpls-fib replay decode failed", "err", err)
					return true, err
				}
			}
			_ = ctrl.allocator.HandleReplayRequest(ctx, &req)
			if ctrl.ready.Load() {
				vrfs, _ := ctrl.snapshotVRFs()
				if ctrl.ensureAndRecoverVRFLabels(ctx, vrfs) {
					isMock := ctrl.rp == nil
					if !isMock {
						isMock = ctrl.rp.plugin == nil
					}
					if isMock {
						ctrl.reevaluateLocalExports()
					} else {
						ctrl.enqueueExportReevaluation()
					}
				}
			}
			return true, nil
		}
	}
	if ns == redistevents.ReplayNamespace {
		if eventType == redistevents.ReplayRequestEventType {
			return false, nil
		}
	}
	if eventType == redistevents.EventType {
		if isNonBGPProtoNamespace(ns) {
			var batch redistevents.RouteChangeBatch
			if err := json.Unmarshal([]byte(payloadJSON), &batch); err != nil {
				return true, err
			}
			ctrl.applyNonBGPRouteBatch(&batch)
			return true, nil
		}
	}
	return false, nil
}

func isNonBGPProtoNamespace(ns string) bool {
	switch ns {
	case "connected", "static", "ospf", "isis", l3vpnBackendKernel, redistevents.ReplayNamespace:
		return true
	default:
		return false
	}
}

// l3vpnLabelDoctorCheck converts the active label allocator's failure queue
// into Stage 1 runtime doctor diagnostics. Safe under concurrent reads.
func (r *RIBManager) l3vpnLabelDoctorCheck() []rpc.DoctorCheckDiagnostic {
	st, ok := loadL3VPNManagerState(r)
	if ok {
		st.mu.Lock()
		ctrl := st.ctrl
		st.mu.Unlock()
		if ctrl != nil {
			return ctrl.allocator.DoctorStatus()
		}
	}
	if rp := activePlugin.Load(); rp != nil {
		if ctrl := rp.l3vpnController(false); ctrl != nil {
			return ctrl.allocator.DoctorStatus()
		}
	}
	return nil
}

// l3vpnBestSnapshot holds an immutable post-election snapshot captured under the
// route's bestPrev shard lock and dispatched after ALL locks release.
type l3vpnBestSnapshot struct {
	isDefaultVPN bool
	isVRFExport  bool
	vrfName      string
	tableID      uint32
	fam          family.Family
	routeKey     string
	pfx          netip.Prefix
	present      bool
	isCEOrigin   bool

	// For default 1/128 or 2/128 VPN routes:
	vpnNLRI []byte
	nextHop netip.Addr

	// Retained attribute set + identity for both import and export.
	entry    storage.RouteEntry
	hasEntry bool
	peerAddr string
	peerIP   netip.Addr
	peerASN  uint32
	localASN uint32
	routerID uint32
	pathID   uint32
	addPath  bool
	med      uint32
	aigp     uint64
	hasAIGP  bool
	isEBGP   bool
}

func (s *l3vpnBestSnapshot) release() {
	if s.hasEntry {
		s.entry.Release()
		s.hasEntry = false
	}
}

func (r *RIBManager) hasL3VPNImportedLocked() bool {
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		// refuse-by-default: guards RIBManager.hasL3VPNImportedLocked -- unattached manager has no imported VPN candidates.
		return false
	}
	st.mu.Lock()
	has := len(st.imported.byKey) > 0
	st.mu.Unlock()
	return has
}

// captureL3VPNSnapshotLocked answers what the L3VPN controller has to know about the
// new best of a route, or about its loss when newBest is nil. Caller MUST hold the
// route's bestPrev shard lock, and peerMu for reading when newBest is not nil.
func (r *RIBManager) captureL3VPNSnapshotLocked(fam family.Family, routeKey []byte, pfx netip.Prefix, winnerNLRI []byte, newBest *Candidate, havePrev bool) (*l3vpnBestSnapshot, bool) {
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		return nil, false
	}
	st.mu.Lock()
	ctrl := st.ctrl
	instance := st.instance
	tableID := st.tableID
	st.mu.Unlock()
	if ctrl == nil {
		return nil, false
	}

	// Case 1: default RIB elected or withdrew a 1/128 or 2/128 VPN route.
	if instance == "" && fam.SAFI == family.SAFIVPN {
		if len(routeKey) == 0 {
			return nil, false
		}
		if newBest == nil {
			if !havePrev {
				return nil, false
			}
			return &l3vpnBestSnapshot{
				isDefaultVPN: true,
				fam:          fam,
				routeKey:     string(routeKey),
				present:      false,
			}, true
		}
		cloned := newBest.entry.Clone()
		if cloned == nil {
			return nil, false
		}
		var routerID uint32
		if meta := r.peerMeta[newBest.storeOwner]; meta != nil {
			routerID = meta.RemoteRouterID
		}
		return &l3vpnBestSnapshot{
			isDefaultVPN: true,
			fam:          fam,
			routeKey:     string(routeKey),
			present:      true,
			vpnNLRI:      slices.Clone(winnerNLRI),
			nextHop:      entryNextHopAddr(fam, newBest.entry),
			entry:        *cloned,
			hasEntry:     true,
			peerAddr:     newBest.PeerAddr,
			peerIP:       newBest.PeerIP,
			peerASN:      newBest.PeerASN,
			localASN:     newBest.LocalASN,
			routerID:     routerID,
			pathID:       newBest.PathID,
			addPath:      newBest.AddPath,
			med:          newBest.MED,
			aigp:         newBest.AIGP,
			hasAIGP:      newBest.HasAIGP,
			isEBGP:       r.protocolType(newBest) == routeaction.ProtocolEBGP,
		}, true
	}

	// Case 2: named VRF elected or withdrew an IPv4/IPv6 unicast prefix.
	if instance != "" && fam.SAFI == family.SAFIUnicast {
		if !pfx.IsValid() {
			return nil, false
		}
		// Imported VPN routes and Phase 6 cross-instance leaks must never be
		// re-exported as VPN routes, and any previous export for this prefix
		// must be withdrawn.
		skipExport := newBest == nil
		if newBest != nil {
			if newBest.vpnImported {
				skipExport = true
			}
			if newBest.leakedFromTable != 0 {
				skipExport = true
			}
		}
		if skipExport {
			isCEImported := false
			if newBest != nil {
				isCEImported = newBest.vpnImported
			} else if !havePrev {
				return nil, false
			}
			// With a new best, havePrev false proves nothing: the purge of an ended
			// session deletes the record of the route it exported before this election.
			snap := &l3vpnBestSnapshot{
				isVRFExport: true,
				vrfName:     instance,
				tableID:     tableID,
				fam:         fam,
				pfx:         pfx,
				present:     false,
			}
			if isCEImported {
				cloned := newBest.entry.Clone()
				if cloned != nil {
					snap.isCEOrigin = true
					snap.entry = *cloned
					snap.hasEntry = true
				}
			}
			return snap, true
		}
		cloned := newBest.entry.Clone()
		if cloned == nil {
			return nil, false
		}
		return &l3vpnBestSnapshot{
			isVRFExport: true,
			vrfName:     instance,
			tableID:     tableID,
			fam:         fam,
			pfx:         pfx,
			present:     true,
			entry:       *cloned,
			hasEntry:    true,
			med:         newBest.MED,
		}, true
	}
	return nil, false
}

func (r *RIBManager) dispatchL3VPNSnapshot(snap *l3vpnBestSnapshot, has bool) {
	if !has {
		return
	}
	if snap == nil {
		return
	}
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		snap.release()
		return
	}
	st.mu.Lock()
	ctrl := st.ctrl
	st.mu.Unlock()
	if ctrl == nil {
		snap.release()
		return
	}
	if snap.isDefaultVPN {
		ctrl.applyDefaultVPNBestSnapshot(snap)
		return
	}
	if snap.isVRFExport {
		ctrl.applyVRFUnicastBestSnapshot(snap)
		return
	}
	snap.release()
}
