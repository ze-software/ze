// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP runtime driver
// Related: ops.go -- GoVPP binary API operations seam
// Related: translate.go -- pure GroupSpec to VPP binapi/vrrp translation

package vrrpvpp

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	vppEventReason          = "vpp-event"
	centisecondMicroseconds = 10000
)

var (
	errDriverStopped    = errors.New("vrrp-vpp: driver has been stopped")
	errNilVRRPOps       = errors.New("vrrp-vpp: vrrpOps is required")
	errNilIndexResolver = errors.New("vrrp-vpp: interface index resolver is required")
	_                   = vrrp.Driver((*Driver)(nil))
)

type appliedVR struct {
	spec       vrrp.GroupSpec
	device     string
	translated TranslatedVR
	vrKey      VRKey
	state      fsm.State
	since      time.Time
}

type desiredVR struct {
	key        string
	spec       vrrp.GroupSpec
	device     string
	translated TranslatedVR
}

// eventWorker owns one long-lived goroutine draining a VPP VrrpVrEvent stream.
// Callers MUST call stopAndWait to close the stream and join the goroutine.
// Safe for concurrent use.
type eventWorker struct {
	stream eventStream
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

func startEventWorker(stream eventStream, onEvent func(*vrrpbinapi.VrrpVrEvent)) *eventWorker {
	w := &eventWorker{
		stream: stream,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go w.run(onEvent)
	return w
}

func (w *eventWorker) run(onEvent func(*vrrpbinapi.VrrpVrEvent)) {
	defer close(w.done)
	events := w.stream.Events()
	for {
		select {
		case <-w.stop:
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev != nil {
				onEvent(ev)
			}
		}
	}
}

func (w *eventWorker) stopAndWait() {
	w.once.Do(func() {
		close(w.stop)
		w.stream.Close()
	})
	<-w.done
}

// Driver reconciles VRRP virtual routers into VPP's vrrp_plugin.so, watches
// VPP state-change notifications on one dedicated long-lived worker goroutine,
// replays desired configuration after VPP restarts, and serves live show and
// statistics readbacks.
//
// Safe for concurrent use across Apply, Stop, Snapshots, Statistics, and
// ClearStatistics. Callers MUST call Stop when shutting down.
type Driver struct {
	deps         vrrp.BackendDeps
	ops          vrrpOps
	resolveIndex func(string) (interface_types.InterfaceIndex, error)
	process      incarnation.Tracker

	// opMu serializes Apply, Stop, and event-worker start/stop across VPP RPCs.
	// Lock order: opMu -> mu (never mu -> opMu). handleEvent, Snapshots, and
	// Statistics acquire only mu so event-worker joins under opMu never deadlock.
	opMu        sync.Mutex
	initialized bool
	evWorker    *eventWorker

	// mu guards in-memory state shared with handleEvent, Snapshots, Statistics,
	// and reapplyAfterRestore. Never held across VPP RPCs, callbacks, or
	// goroutine joins.
	mu              sync.Mutex
	applied         map[string]appliedVR
	byVRKey         map[VRKey]string
	lastDesired     []vrrp.GroupSpec
	stopped         bool
	restoreFollower *iface.RestoreFollower
}

// NewDriver constructs the production VPP VRRP driver backed by the active VPP
// connector, iface.ResolveVPPIndex, and iface.FollowDataplaneRestored.
func NewDriver(deps vrrp.BackendDeps) (*Driver, error) {
	return newDriverWith(
		deps,
		newGoVPPvrrpOps(nil),
		resolveVPPInterfaceIndex,
		registry.GetEventBus(),
	)
}

func newDriverWith(
	deps vrrp.BackendDeps,
	ops vrrpOps,
	resolveIndex func(string) (interface_types.InterfaceIndex, error),
	bus ze.EventBus,
) (*Driver, error) {
	if ops == nil {
		return nil, errNilVRRPOps
	}
	if resolveIndex == nil {
		return nil, errNilIndexResolver
	}
	d := &Driver{
		deps:         deps,
		ops:          ops,
		resolveIndex: resolveIndex,
		applied:      make(map[string]appliedVR),
		byVRKey:      make(map[VRKey]string),
	}
	if bus != nil {
		d.restoreFollower = iface.FollowDataplaneRestored(bus, d.reapplyAfterRestore)
	}
	return d, nil
}

func resolveVPPInterfaceIndex(name string) (interface_types.InterfaceIndex, error) {
	idx, err := iface.ResolveVPPIndex(name)
	if err != nil {
		return 0, err
	}
	return interface_types.InterfaceIndex(idx), nil
}

func (d *Driver) log() *slog.Logger {
	if d.deps.Logger != nil {
		if l := d.deps.Logger(); l != nil {
			return l
		}
	}
	return slogutil.DiscardLogger()
}

func (d *Driver) clearMetrics(spec vrrp.GroupSpec) {
	if d.deps.ClearMetrics != nil {
		d.deps.ClearMetrics(spec)
	}
}

func (d *Driver) isStopped() bool {
	d.mu.Lock()
	stopped := d.stopped
	d.mu.Unlock()
	return stopped
}

// Apply reconciles VPP's virtual routers to match specs. Resolution and
// translation run completely before any VPP mutation; partial creation failures
// unwind newly created VRs in reverse order so no orphan remains.
func (d *Driver) Apply(specs []vrrp.GroupSpec) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	if d.isStopped() {
		return errDriverStopped
	}

	if err := d.checkIncarnationLocked(); err != nil {
		return err
	}

	desiredList, desiredByKey, err := d.prepareDesired(specs)
	if err != nil {
		return err
	}

	if !d.initialized {
		if err := d.sweepOrphansLocked(); err != nil {
			return err
		}
		d.initialized = true
	}

	if err := d.deleteRemovedOrChangedLocked(desiredByKey); err != nil {
		return err
	}

	if len(desiredList) > 0 {
		if err := d.ensureEventWorkerLocked(); err != nil {
			return err
		}
	}

	if err := d.createMissingLocked(desiredList); err != nil {
		d.stopEventWorkerIfIdleLocked()
		return err
	}

	d.mu.Lock()
	d.lastDesired = slices.Clone(specs)
	d.mu.Unlock()

	if len(desiredList) == 0 {
		d.stopEventWorkerLocked()
	}
	return nil
}

func (d *Driver) checkIncarnationLocked() error {
	incSrc, err := d.ops.ProcessIncarnation()
	if err != nil {
		return fmt.Errorf("vrrp-vpp: check VPP process incarnation: %w", err)
	}
	if incSrc == nil {
		return nil
	}
	if d.process.Same(incSrc) {
		return nil
	}
	d.stopEventWorkerLocked()
	d.mu.Lock()
	clear(d.applied)
	clear(d.byVRKey)
	d.mu.Unlock()
	d.initialized = false
	if err := d.process.Record(incSrc); err != nil {
		d.log().Warn("vrrp-vpp: could not record VPP process lease; next apply will reconcile from scratch",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
	return nil
}

func (d *Driver) prepareDesired(specs []vrrp.GroupSpec) ([]desiredVR, map[string]desiredVR, error) {
	desiredList := make([]desiredVR, 0, len(specs))
	desiredByKey := make(map[string]desiredVR, len(specs))
	seenVRKey := make(map[VRKey]string, len(specs))

	for i := range specs {
		spec := specs[i]
		device := vrrp.UnitDeviceName(spec.Interface, spec.VLANID)
		swIfIndex, err := d.resolveIndex(device)
		if err != nil {
			return nil, nil, fmt.Errorf("vrrp-vpp: %s: resolve VPP interface %q: %w", spec.Describe(), device, err)
		}

		var tracked map[string]interface_types.InterfaceIndex
		if len(spec.TrackedInterfaces) > 0 {
			tracked = make(map[string]interface_types.InterfaceIndex, len(spec.TrackedInterfaces))
			for _, ti := range spec.TrackedInterfaces {
				tIdx, tErr := d.resolveIndex(ti.Name)
				if tErr != nil {
					return nil, nil, fmt.Errorf("vrrp-vpp: %s: resolve tracked VPP interface %q: %w", spec.Describe(), ti.Name, tErr)
				}
				tracked[ti.Name] = tIdx
			}
		}

		tr, err := TranslateGroup(spec, swIfIndex, tracked)
		if err != nil {
			return nil, nil, fmt.Errorf("vrrp-vpp: %w", err)
		}
		if prev, dup := seenVRKey[tr.Key]; dup {
			return nil, nil, fmt.Errorf("vrrp-vpp: %s collides with %q on VPP virtual router key %+v", spec.Describe(), prev, tr.Key)
		}
		seenVRKey[tr.Key] = spec.Key()

		spec.ParentDevice = device
		item := desiredVR{
			key:        spec.Key(),
			spec:       spec,
			device:     device,
			translated: tr,
		}
		desiredList = append(desiredList, item)
		desiredByKey[item.key] = item
	}

	slices.SortFunc(desiredList, func(a, b desiredVR) int {
		return cmp.Compare(a.key, b.key)
	})
	return desiredList, desiredByKey, nil
}

func (d *Driver) sweepOrphansLocked() error {
	details, err := d.ops.DumpVRs(invalidSwIfIndex)
	if err != nil {
		return fmt.Errorf("vrrp-vpp: dump existing VPP virtual routers: %w", err)
	}
	for _, det := range details {
		if det == nil {
			continue
		}
		delReq := addDelFromDetails(det, false)
		if err := d.stopAndDeleteVR(&delReq); err != nil {
			return fmt.Errorf("vrrp-vpp: remove orphan virtual router %+v: %w", VRKeyFromDetails(det), err)
		}
	}
	return nil
}

func (d *Driver) deleteRemovedOrChangedLocked(desiredByKey map[string]desiredVR) error {
	d.mu.Lock()
	current := maps.Clone(d.applied)
	d.mu.Unlock()

	keys := make([]string, 0, len(current))
	for k := range current {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, key := range keys {
		old := current[key]
		want, exists := desiredByKey[key]
		if exists {
			if old.device == want.device {
				if sameTranslatedVR(old.translated, want.translated) {
					continue
				}
			}
		}
		if err := d.stopAndDeleteVR(&old.translated.AddDel); err != nil {
			return fmt.Errorf("vrrp-vpp: delete %s: %w", old.spec.Describe(), err)
		}
		d.mu.Lock()
		delete(d.applied, key)
		delete(d.byVRKey, old.vrKey)
		d.mu.Unlock()
		d.clearMetrics(old.spec)
	}
	return nil
}

func (d *Driver) createMissingLocked(desiredList []desiredVR) error {
	created := make([]desiredVR, 0, len(desiredList))
	now := time.Now().UTC()

	for i := range desiredList {
		item := &desiredList[i]
		d.mu.Lock()
		existing, alreadyApplied := d.applied[item.key]
		if alreadyApplied {
			existing.spec = item.spec
			d.applied[item.key] = existing
			d.mu.Unlock()
			continue
		}
		d.mu.Unlock()

		addReq := item.translated.AddDel
		if err := d.ops.AddDelVR(&addReq); err != nil {
			return d.unwindCreatedLocked(created, fmt.Errorf("vrrp-vpp: add %s: %w", item.spec.Describe(), err))
		}

		if len(item.translated.TrackIfs) > 0 {
			trackReq := makeTrackIfAddDel(item.translated.Key, item.translated.TrackIfs, true)
			if err := d.ops.TrackIfAddDel(&trackReq); err != nil {
				delErr := d.deleteVR(&addReq)
				cause := errors.Join(fmt.Errorf("vrrp-vpp: track interfaces for %s: %w", item.spec.Describe(), err), delErr)
				return d.unwindCreatedLocked(created, cause)
			}
		}

		d.mu.Lock()
		d.applied[item.key] = appliedVR{
			spec:       item.spec,
			device:     item.device,
			translated: item.translated,
			vrKey:      item.translated.Key,
			state:      fsm.StateInitialize,
			since:      now,
		}
		d.byVRKey[item.translated.Key] = item.key
		d.mu.Unlock()

		startReq := makeStartStopVR(item.translated.Key, true)
		if err := d.ops.StartStopVR(&startReq); err != nil {
			d.mu.Lock()
			delete(d.applied, item.key)
			delete(d.byVRKey, item.translated.Key)
			d.mu.Unlock()
			delErr := d.deleteVR(&addReq)
			cause := errors.Join(fmt.Errorf("vrrp-vpp: start %s: %w", item.spec.Describe(), err), delErr)
			return d.unwindCreatedLocked(created, cause)
		}

		created = append(created, *item)
	}
	return nil
}

func (d *Driver) unwindCreatedLocked(created []desiredVR, cause error) error {
	errs := []error{cause}
	for i := range slices.Backward(created) {
		item := &created[i]
		d.mu.Lock()
		delete(d.applied, item.key)
		delete(d.byVRKey, item.translated.Key)
		d.mu.Unlock()
		if err := d.stopAndDeleteVR(&item.translated.AddDel); err != nil {
			errs = append(errs, fmt.Errorf("vrrp-vpp: unwind %s: %w", item.spec.Describe(), err))
		}
	}
	return errors.Join(errs...)
}

func (d *Driver) ensureEventWorkerLocked() error {
	if d.evWorker != nil {
		return nil
	}
	stream, err := d.ops.SubscribeEvents()
	if err != nil {
		return fmt.Errorf("vrrp-vpp: subscribe to VPP VRRP events: %w", err)
	}
	d.evWorker = startEventWorker(stream, d.handleEvent)
	return nil
}

func (d *Driver) stopEventWorkerLocked() {
	if d.evWorker == nil {
		return
	}
	w := d.evWorker
	d.evWorker = nil
	w.stopAndWait()
}

func (d *Driver) stopEventWorkerIfIdleLocked() {
	d.mu.Lock()
	idle := len(d.applied) == 0
	d.mu.Unlock()
	if idle {
		d.stopEventWorkerLocked()
	}
}

func (d *Driver) stopAndDeleteVR(template *vrrpbinapi.VrrpVrAddDel) error {
	key := VRKeyFromAddDel(template)
	stopReq := makeStartStopVR(key, false)
	if err := d.ops.StartStopVR(&stopReq); err != nil {
		d.log().Warn("vrrp-vpp: stop virtual router before delete returned error",
			"sw_if_index", key.SwIfIndex, "vrid", key.VrID, "ipv6", key.IsIPv6, "error", err,
			"code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
	return d.deleteVR(template)
}

func (d *Driver) deleteVR(template *vrrpbinapi.VrrpVrAddDel) error {
	delReq := *template
	delReq.IsAdd = 0
	return d.ops.AddDelVR(&delReq)
}

func (d *Driver) reapplyAfterRestore() {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	desired := slices.Clone(d.lastDesired)
	d.mu.Unlock()
	if len(desired) == 0 {
		return
	}
	if err := d.Apply(desired); err != nil {
		d.log().Warn("vrrp-vpp: reapply VRRP after VPP dataplane restore failed",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
}

func (d *Driver) handleEvent(ev *vrrpbinapi.VrrpVrEvent) {
	if ev == nil {
		return
	}
	key := VRKeyFromEvent(ev)
	next := VPPStateToFSM(ev.NewState)

	d.mu.Lock()
	specKey, ok := d.byVRKey[key]
	if !ok {
		d.mu.Unlock()
		return
	}
	entry, ok := d.applied[specKey]
	if !ok {
		d.mu.Unlock()
		return
	}
	oldState := entry.state
	entry.state = next
	entry.since = time.Now().UTC()
	d.applied[specKey] = entry
	spec := entry.spec
	spec.ParentDevice = entry.device
	d.mu.Unlock()

	if d.deps.RecordTransition != nil {
		d.deps.RecordTransition(spec, next)
	}
	if d.deps.PublishStateChange != nil {
		d.deps.PublishStateChange(spec, oldState, next, vppEventReason)
	}
}

func (d *Driver) snapshotApplied() []appliedVR {
	d.mu.Lock()
	if len(d.applied) == 0 {
		d.mu.Unlock()
		return nil
	}
	entries := make([]appliedVR, 0, len(d.applied))
	for k := range d.applied {
		entries = append(entries, d.applied[k])
	}
	d.mu.Unlock()

	slices.SortFunc(entries, func(a, b appliedVR) int {
		return cmp.Compare(a.spec.Key(), b.spec.Key())
	})
	return entries
}

func (d *Driver) dumpByKey() (map[VRKey]*vrrpbinapi.VrrpVrDetails, error) {
	details, err := d.ops.DumpVRs(invalidSwIfIndex)
	if err != nil {
		return nil, err
	}
	byKey := make(map[VRKey]*vrrpbinapi.VrrpVrDetails, len(details))
	for _, det := range details {
		if det == nil {
			continue
		}
		byKey[VRKeyFromDetails(det)] = det
	}
	return byKey, nil
}

// Snapshots returns live operational views of every applied VPP virtual router,
// sorted by spec key. Falls back to cached state if VrrpVrDump fails.
func (d *Driver) Snapshots() []vrrp.InstanceView {
	entries := d.snapshotApplied()
	if len(entries) == 0 {
		return nil
	}
	live, err := d.dumpByKey()
	if err != nil {
		d.log().Warn("vrrp-vpp: VrrpVrDump failed for Snapshots; falling back to cached state",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
	views := make([]vrrp.InstanceView, 0, len(entries))
	for i := range entries {
		entry := &entries[i]
		spec := entry.spec
		state := entry.state
		effectivePriority := spec.EffectivePriority(0)
		activeIntervalMs := int(spec.AdvertIntervalMs)

		if det := live[entry.vrKey]; det != nil {
			state = VPPStateToFSM(det.Runtime.State)
			if det.Runtime.Tracking.Priority > 0 {
				effectivePriority = det.Runtime.Tracking.Priority
			}
			if det.Runtime.MasterAdvInt > 0 {
				activeIntervalMs = int(det.Runtime.MasterAdvInt) * v3IntervalStepMs
			}
		}

		vips := make([]string, len(spec.VIPs))
		for j, vip := range spec.VIPs {
			vips[j] = vip.String()
		}

		views = append(views, vrrp.InstanceView{
			Interface:            spec.Interface,
			Unit:                 spec.Unit,
			Family:               spec.Family,
			Group:                spec.Name,
			VRID:                 spec.VRID,
			Device:               entry.device,
			State:                vrrp.ViewState(state),
			Version:              vrrp.VersionV3,
			Priority:             spec.Priority,
			EffectivePriority:    effectivePriority,
			IsOwner:              spec.IsOwner,
			Preempt:              spec.Preempt,
			AcceptMode:           spec.EffectiveAcceptMode(),
			ConfiguredIntervalMs: int(spec.AdvertIntervalMs),
			ActiveIntervalMs:     activeIntervalMs,
			VIPs:                 vips,
			Since:                entry.since,
		})
	}
	return views
}

// Statistics returns live timer-derived statistics for every applied VPP
// virtual router, sorted by spec key. Per-VR packet counters stay zero because
// VPP's vrrp.api exposes no counter RPC.
func (d *Driver) Statistics() []vrrp.StatisticsView {
	entries := d.snapshotApplied()
	if len(entries) == 0 {
		return nil
	}
	live, err := d.dumpByKey()
	if err != nil {
		d.log().Warn("vrrp-vpp: VrrpVrDump failed for Statistics; falling back to cached state",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
	stats := make([]vrrp.StatisticsView, 0, len(entries))
	for i := range entries {
		entry := &entries[i]
		spec := entry.spec
		state := entry.state
		var skewUs, masterDownUs int64

		if det := live[entry.vrKey]; det != nil {
			state = VPPStateToFSM(det.Runtime.State)
			skewUs = int64(det.Runtime.Skew) * centisecondMicroseconds
			masterDownUs = int64(det.Runtime.MasterDownInt) * centisecondMicroseconds
		}

		stats = append(stats, vrrp.StatisticsView{
			Interface:              spec.Interface,
			Unit:                   spec.Unit,
			Family:                 spec.Family,
			Group:                  spec.Name,
			VRID:                   spec.VRID,
			State:                  vrrp.ViewState(state),
			SkewTimeMicroseconds:   skewUs,
			MasterDownMicroseconds: masterDownUs,
		})
	}
	return stats
}

// ClearStatistics returns 0 because VPP's vrrp.api exposes no per-VR counter
// RPC to reset.
func (d *Driver) ClearStatistics() int {
	return 0
}

// Stop stops the dataplane-restore follower, unsubscribes and joins the event
// worker goroutine, stops and deletes every applied virtual router in VPP,
// clears their metrics, and releases the VPP process lease. Idempotent.
func (d *Driver) Stop() {
	d.mu.Lock()
	d.stopped = true
	rf := d.restoreFollower
	d.restoreFollower = nil
	d.mu.Unlock()

	if rf != nil {
		rf.Stop()
		rf.Wait()
	}

	d.opMu.Lock()
	defer d.opMu.Unlock()

	d.stopEventWorkerLocked()

	d.mu.Lock()
	entries := make([]appliedVR, 0, len(d.applied))
	for k := range d.applied {
		entries = append(entries, d.applied[k])
	}
	clear(d.applied)
	clear(d.byVRKey)
	d.lastDesired = nil
	d.mu.Unlock()

	slices.SortFunc(entries, func(a, b appliedVR) int {
		return cmp.Compare(a.spec.Key(), b.spec.Key())
	})
	for i := range entries {
		entry := &entries[i]
		if err := d.stopAndDeleteVR(&entry.translated.AddDel); err != nil {
			d.log().Warn("vrrp-vpp: delete virtual router during Stop failed",
				"group", entry.spec.Describe(), "error", err,
				"code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
		}
		d.clearMetrics(entry.spec)
	}

	if err := d.process.Close(); err != nil {
		d.log().Warn("vrrp-vpp: close VPP process lease failed",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
}

func makeStartStopVR(key VRKey, start bool) vrrpbinapi.VrrpVrStartStop {
	return vrrpbinapi.VrrpVrStartStop{
		SwIfIndex: key.SwIfIndex,
		VrID:      key.VrID,
		IsIPv6:    boolToUint8(key.IsIPv6),
		IsStart:   boolToUint8(start),
	}
}

func makeTrackIfAddDel(key VRKey, ifs []vrrpbinapi.VrrpVrTrackIf, add bool) vrrpbinapi.VrrpVrTrackIfAddDel {
	return vrrpbinapi.VrrpVrTrackIfAddDel{
		SwIfIndex: key.SwIfIndex,
		IsIPv6:    boolToUint8(key.IsIPv6),
		VrID:      key.VrID,
		IsAdd:     boolToUint8(add),
		NIfs:      uint8(len(ifs)),
		Ifs:       slices.Clone(ifs),
	}
}

func addDelFromDetails(det *vrrpbinapi.VrrpVrDetails, add bool) vrrpbinapi.VrrpVrAddDel {
	return vrrpbinapi.VrrpVrAddDel{
		IsAdd:     boolToUint8(add),
		SwIfIndex: det.Config.SwIfIndex,
		VrID:      det.Config.VrID,
		Priority:  det.Config.Priority,
		Interval:  det.Config.Interval,
		Flags:     det.Config.Flags,
		NAddrs:    uint8(len(det.Addrs)),
		Addrs:     slices.Clone(det.Addrs),
	}
}

func sameTranslatedVR(a, b TranslatedVR) bool {
	if a.Key != b.Key {
		return false
	}
	if a.AddDel.SwIfIndex != b.AddDel.SwIfIndex {
		return false
	}
	if a.AddDel.VrID != b.AddDel.VrID {
		return false
	}
	if a.AddDel.Priority != b.AddDel.Priority {
		return false
	}
	if a.AddDel.Interval != b.AddDel.Interval {
		return false
	}
	if a.AddDel.Flags != b.AddDel.Flags {
		return false
	}
	if !slices.Equal(a.AddDel.Addrs, b.AddDel.Addrs) {
		return false
	}
	return slices.Equal(a.TrackIfs, b.TrackIfs)
}

func boolToUint8(v bool) uint8 {
	if v {
		return 1
	}
	return 0
}
