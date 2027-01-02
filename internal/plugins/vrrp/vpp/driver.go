// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP runtime driver
// Related: ops.go -- GoVPP binary API operations seam
// Related: eventworker.go -- the goroutine that drains the state changes of VPP
// Related: translate.go -- pure GroupSpec to VPP binapi/vrrp translation

package vrrpvpp

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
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
	errDriverStopped = errors.New("vrrp-vpp: driver has been stopped")
	errNilVRRPOps    = errors.New("vrrp-vpp: vrrpOps is required")
	// errConnectionChanged ends a pass whose connection to VPP went. The next one asks again.
	errConnectionChanged = errors.New("the connection to VPP changed while Ze looked for its process")
	errNilIndexResolver  = errors.New("vrrp-vpp: interface index resolver is required")
	_                    = vrrp.Driver((*Driver)(nil))
)

type appliedVR struct {
	spec       vrrp.GroupSpec
	device     string
	translated TranslatedVR
	vrKey      VRKey
	state      fsm.State
	since      time.Time
	// leaving is set before Ze asks VPP to stop the virtual router, and stays when the
	// removal fails. VPP can have stopped it then, so it never counts as running.
	leaving bool
}

// processMemory remembers the VPP process that the driver gave its groups to.
type processMemory interface {
	Same(source incarnation.Source) bool
	Record(source incarnation.Source) error
	Close() error
}

type desiredVR struct {
	key        string
	spec       vrrp.GroupSpec
	device     string
	translated TranslatedVR
}

// connectionMark remembers one connection to VPP. The zero value remembers none.
type connectionMark struct {
	known      bool
	generation uint64
}

func (m connectionMark) holds(generation uint64) bool {
	if !m.known {
		return false
	}
	return m.generation == generation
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
	process      processMemory

	// opMu serializes Apply, Stop, and event-worker start/stop across VPP RPCs.
	// Lock order: opMu -> mu (never mu -> opMu). handleEvent, Snapshots, and
	// Statistics acquire only mu so event-worker joins under opMu never deadlock.
	opMu sync.Mutex
	// swept is set when every virtual router in VPP is one that the driver gave it.
	swept bool
	// connection is the one that the last pass used.
	connection connectionMark
	evWorker   *eventWorker

	// changeMu is held for one change of a state and its report, so that the metrics and
	// the event bus get the changes in the order in which the driver took them. The event
	// worker and readStatesLocked both change states. Lock order: opMu -> changeMu -> mu, so
	// a callback of BackendDeps MUST NOT wait for an Apply.
	changeMu sync.Mutex

	// mu guards in-memory state shared with handleEvent, Snapshots, Statistics,
	// and reapplyAfterRestore. Never held across VPP RPCs, callbacks, or
	// goroutine joins.
	mu      sync.Mutex
	applied map[string]appliedVR
	byVRKey map[VRKey]string
	// lastDesired holds the accepted groups, also those that VPP did not take.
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
		process:      &incarnation.Tracker{},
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

// Apply brings VPP's virtual routers to specs, the groups of the configuration that Ze
// accepted. It judges each group alone:
//
//  1. It removes each group that specs no longer has. No name is resolved for that, so
//     an interface that VPP does not know holds no removal back.
//  2. It resolves each group of specs. A group that cannot be resolved stays as it is.
//  3. It adds or replaces each of the others. One that fails takes back only its own parts.
//
// A group that runs as specs says is not touched, so a caller may repeat Apply until it
// answers nil. A *vrrp.ApplyError names each group that failed. Any other error says that
// VPP did not answer: the pass ended there, because each request to such a VPP waits for
// its full time limit.
func (d *Driver) Apply(specs []vrrp.GroupSpec) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	if d.isStopped() {
		return errDriverStopped
	}

	// The accepted groups, and not only those that VPP takes now: a VPP that restarts
	// gets all of them.
	d.mu.Lock()
	d.lastDesired = slices.Clone(specs)
	d.mu.Unlock()
	return d.reconcileLocked(specs)
}

func (d *Driver) reconcileLocked(specs []vrrp.GroupSpec) error {
	if err := d.checkIncarnationLocked(); err != nil {
		return err
	}

	var failed vrrp.ApplyError
	if !d.swept {
		err := d.sweepStraysLocked()
		if noAnswer(err) {
			return err
		}
		failed.Stray = err
	}

	wanted := make(map[string]bool, len(specs))
	for i := range specs {
		wanted[specs[i].Key()] = true
	}
	running := d.snapshotApplied()
	for i := range running {
		old := &running[i]
		if wanted[old.spec.Key()] {
			continue
		}
		err := d.removeLocked(old)
		if noAnswer(err) {
			return err
		}
		if err != nil {
			failed.NotRemoved = append(failed.NotRemoved, vrrp.GroupFailure{Spec: old.spec, Err: err})
		}
	}

	changed := make([]desiredVR, 0, len(specs))
	for i := range specs {
		item, err := d.resolveGroup(&specs[i])
		if noAnswer(err) {
			return err
		}
		if err != nil {
			failed.NotApplied = append(failed.NotApplied, vrrp.GroupFailure{Spec: specs[i], Err: err})
			continue
		}
		if d.runsAsWanted(&item) {
			continue
		}
		changed = append(changed, item)
	}
	slices.SortFunc(changed, func(a, b desiredVR) int {
		return cmp.Compare(a.key, b.key)
	})

	watch := len(changed) > 0
	if !watch {
		watch = !d.idle() // A new connection to the same VPP needs a new stream.
	}
	if watch {
		if err := d.ensureEventWorkerLocked(); err != nil {
			return err
		}
	}

	// Every old virtual router goes before the first new one comes, because two groups
	// can exchange their sw_if_index when their interfaces are made again.
	ready := make([]*desiredVR, 0, len(changed))
	for i := range changed {
		item := &changed[i]
		err := d.removeReplacedLocked(item.key)
		if noAnswer(err) {
			return err
		}
		if err != nil {
			failed.NotApplied = append(failed.NotApplied, vrrp.GroupFailure{Spec: item.spec, Err: err})
			continue
		}
		ready = append(ready, item)
	}
	for _, item := range ready {
		err := d.addLocked(item)
		if noAnswer(err) {
			return err
		}
		if err != nil {
			failed.NotApplied = append(failed.NotApplied, vrrp.GroupFailure{Spec: item.spec, Err: err})
		}
	}

	d.stopEventWorkerIfIdleLocked()
	return failed.ErrorOrNil()
}

// checkIncarnationLocked forgets what the driver gave to VPP when another VPP process
// answers now.
func (d *Driver) checkIncarnationLocked() error {
	incSrc, err := d.ops.ProcessIncarnation()
	if err != nil {
		return fmt.Errorf("find the VPP process: %w", err)
	}
	if incSrc == nil {
		return nil
	}
	// Without a connection nobody knows which process answers next, so nothing is forgotten.
	generation, err := incSrc.ConnectionGeneration()
	if err != nil {
		return fmt.Errorf("find the VPP process: %w", err)
	}
	// One connection reaches one process, also one that Ze cannot identify.
	if d.connection.holds(generation) {
		return nil
	}
	same := d.process.Same(incSrc)
	// Same also answers false when the connection went while it looked.
	now, err := incSrc.ConnectionGeneration()
	if err != nil {
		return fmt.Errorf("find the VPP process: %w", err)
	}
	if now != generation {
		return errConnectionChanged
	}
	// The stream of state changes belongs to the connection before this one.
	d.stopEventWorkerLocked()
	d.connection = connectionMark{known: true, generation: generation}
	if same {
		return nil
	}

	// The state of each group ended with the other process. One that VPP does not take
	// again, or that the config no longer has, must not stay in the metrics as Active.
	gone := d.snapshotApplied()
	d.mu.Lock()
	clear(d.applied)
	clear(d.byVRKey)
	d.mu.Unlock()
	for i := range gone {
		d.clearMetrics(gone[i].spec)
	}
	d.swept = false
	if err := d.process.Record(incSrc); err != nil {
		d.log().Warn("vrrp-vpp: Ze could not identify the VPP process, so it makes every VRRP group again after the next reconnect",
			"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	}
	return nil
}

// resolveGroup finds the interfaces of spec in VPP and translates it. It changes nothing.
func (d *Driver) resolveGroup(spec *vrrp.GroupSpec) (desiredVR, error) {
	device := vrrp.UnitDeviceName(spec.Interface, spec.VLANID)
	swIfIndex, err := d.resolveIndex(device)
	if err != nil {
		return desiredVR{}, fmt.Errorf("find the interface in VPP: %w", err)
	}

	var tracked map[string]interface_types.InterfaceIndex
	if len(spec.TrackedInterfaces) > 0 {
		tracked = make(map[string]interface_types.InterfaceIndex, len(spec.TrackedInterfaces))
		for _, ti := range spec.TrackedInterfaces {
			idx, err := d.resolveIndex(ti.Name)
			if err != nil {
				return desiredVR{}, fmt.Errorf("find the tracked interface in VPP: %w", err)
			}
			tracked[ti.Name] = idx
		}
	}

	translated, err := TranslateGroup(*spec, swIfIndex, tracked)
	if err != nil {
		return desiredVR{}, err
	}
	item := desiredVR{key: spec.Key(), spec: *spec, device: device, translated: translated}
	item.spec.ParentDevice = device
	return item, nil
}

// runsAsWanted reports whether VPP has item already. It keeps the new spec then, because
// that can differ in a value that VPP does not get.
func (d *Driver) runsAsWanted(item *desiredVR) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	current, ok := d.applied[item.key]
	if !ok {
		return false
	}
	if current.leaving {
		return false
	}
	if current.device != item.device {
		return false
	}
	if !sameTranslatedVR(current.translated, item.translated) {
		return false
	}
	current.spec = item.spec
	d.applied[item.key] = current
	return true
}

// sweepStraysLocked removes each virtual router that VPP has and that the driver does not
// know: one of an earlier Ze, or a part of a group that failed. The driver sweeps again
// until every one is gone.
func (d *Driver) sweepStraysLocked() error {
	details, err := d.ops.DumpVRs(invalidSwIfIndex)
	if err != nil {
		return fmt.Errorf("list the virtual routers of VPP: %w", err)
	}
	var errs []error
	for _, det := range details {
		if det == nil {
			continue
		}
		key := VRKeyFromDetails(det)
		if _, known := d.holder(key); known {
			continue
		}
		delReq := addDelFromDetails(det, false)
		if err := d.stopAndDeleteVR(&delReq); err != nil {
			err = fmt.Errorf("remove the unknown virtual router with VRID %d from VPP interface %d: %w", key.VrID, key.SwIfIndex, err)
			if noAnswer(err) {
				return err
			}
			errs = append(errs, err)
		}
	}
	d.swept = len(errs) == 0
	return errors.Join(errs...)
}

// holder answers the group that the driver gave to VPP under key.
func (d *Driver) holder(key VRKey) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	group, ok := d.byVRKey[key]
	return group, ok
}

// removeLocked takes one group out of VPP. On an error the driver keeps the group, so the
// next Apply tries the removal again.
func (d *Driver) removeLocked(old *appliedVR) error {
	d.markLeaving(old.spec.Key())
	if err := d.stopAndDeleteVR(&old.translated.AddDel); err != nil {
		return fmt.Errorf("remove the group from VPP: %w", err)
	}
	d.forget(old.spec.Key(), old.vrKey)
	d.clearMetrics(old.spec)
	return nil
}

func (d *Driver) markLeaving(group string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if entry, ok := d.applied[group]; ok {
		entry.leaving = true
		d.applied[group] = entry
	}
}

// removeReplacedLocked removes the virtual router that runs for group, if there is one.
// VPP cannot change a virtual router in place.
func (d *Driver) removeReplacedLocked(group string) error {
	d.mu.Lock()
	old, ok := d.applied[group]
	d.mu.Unlock()
	if !ok {
		return nil
	}
	return d.removeLocked(&old)
}

func (d *Driver) forget(group string, key VRKey) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.applied, group)
	delete(d.byVRKey, key)
}

// addLocked adds one group to VPP and starts it. A group that fails takes back its own
// parts and no others.
func (d *Driver) addLocked(item *desiredVR) error {
	if other, held := d.holder(item.translated.Key); held {
		return fmt.Errorf("group %q already uses VRID %d on the same VPP interface", other, item.translated.Key.VrID)
	}

	addReq := item.translated.AddDel
	if err := d.ops.AddDelVR(&addReq); err != nil {
		// VPP can hold the virtual router all the same: the answer was lost, or a part
		// of an earlier attempt is the reason for the refusal.
		d.swept = false
		return fmt.Errorf("add the group to VPP: %w", err)
	}

	if len(item.translated.TrackIfs) > 0 {
		trackReq := makeTrackIfAddDel(item.translated.Key, item.translated.TrackIfs, true)
		if err := d.ops.TrackIfAddDel(&trackReq); err != nil {
			return d.takeBackLocked(item, fmt.Errorf("track the interfaces of the group in VPP: %w", err))
		}
	}

	// The first state event can come before the answer to the start.
	d.mu.Lock()
	d.applied[item.key] = appliedVR{
		spec:       item.spec,
		device:     item.device,
		translated: item.translated,
		vrKey:      item.translated.Key,
		state:      fsm.StateInitialize,
		since:      time.Now().UTC(),
	}
	d.byVRKey[item.translated.Key] = item.key
	d.mu.Unlock()

	startReq := makeStartStopVR(item.translated.Key, true)
	if err := d.ops.StartStopVR(&startReq); err != nil {
		d.forget(item.key, item.translated.Key)
		return d.takeBackLocked(item, fmt.Errorf("start the group in VPP: %w", err))
	}
	return nil
}

// takeBackLocked deletes the virtual router of a group that failed with cause. When VPP
// does not confirm it, the next Apply looks for what was left.
func (d *Driver) takeBackLocked(item *desiredVR, cause error) error {
	if noAnswer(cause) {
		d.swept = false
		return cause
	}
	if err := d.deleteVR(&item.translated.AddDel); err != nil {
		d.swept = false
		return errors.Join(cause, fmt.Errorf("delete the part of the group that VPP took: %w", err))
	}
	return cause
}

func (d *Driver) ensureEventWorkerLocked() error {
	if d.evWorker != nil {
		return nil
	}
	stream, err := d.ops.SubscribeEvents()
	if err != nil {
		return fmt.Errorf("subscribe to the VRRP events of VPP: %w", err)
	}
	d.evWorker = startEventWorker(stream, d.handleEvent)
	if err := d.readStatesLocked(); err != nil {
		d.stopEventWorkerLocked() // The next pass subscribes again, and reads them then.
		return fmt.Errorf("read the states of the VRRP groups of VPP: %w", err)
	}
	return nil
}

// readStatesLocked asks VPP for the state of each group that it has. VPP reports a change
// only to a stream that is open, so what changed without one would stay wrong in the metrics
// and on the event bus. It MUST be called after the subscription, so that no change falls
// between the two.
func (d *Driver) readStatesLocked() error {
	before := d.snapshotApplied()
	if len(before) == 0 {
		return nil
	}
	live, err := d.dumpByKey()
	if err != nil {
		return err
	}
	for i := range before {
		det := live[before[i].vrKey]
		if det == nil {
			continue // VPP lost it. That is no state, and the finding of the group is not this.
		}
		if next := VPPStateToFSM(det.Runtime.State); next != before[i].state {
			d.changeState(before[i].vrKey, next, &before[i])
		}
	}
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
	if d.idle() {
		d.stopEventWorkerLocked()
	}
}

// idle reports whether the driver has no virtual router in VPP.
func (d *Driver) idle() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.applied) == 0
}

// stopAndDeleteVR removes one virtual router. The removal is done when VPP no longer has
// the virtual router or its interface, whatever VPP answered.
func (d *Driver) stopAndDeleteVR(template *vrrpbinapi.VrrpVrAddDel) error {
	key := VRKeyFromAddDel(template)
	stopReq := makeStartStopVR(key, false)
	stopErr := d.ops.StartStopVR(&stopReq)
	if noAnswer(stopErr) {
		return stopErr
	}
	deleteErr := d.deleteVR(template)
	if deleteErr != nil {
		return errors.Join(stopErr, deleteErr)
	}
	if stopErr == nil {
		return nil
	}
	// Without its interface the virtual router had nothing to stop, and that is no fault.
	exists, err := d.ops.HasInterface(key.SwIfIndex)
	if err == nil {
		if !exists {
			return nil
		}
	}
	d.log().Warn("vrrp-vpp: VPP deleted a VRRP group that it did not stop first, so its peers can take over late",
		"sw_if_index", key.SwIfIndex, "vrid", key.VrID, "ipv6", key.IsIPv6, "error", errors.Join(stopErr, err),
		"code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	return nil
}

// deleteVR deletes one virtual router. VPP can refuse that because the virtual router went
// with its interface: a commit deletes a bond and its group together, or makes the bond
// again under a new sw_if_index. The answer that VPP gives there is not documented, so an
// error is never read for its number. The driver asks VPP what it still has.
func (d *Driver) deleteVR(template *vrrpbinapi.VrrpVrAddDel) error {
	delReq := *template
	delReq.IsAdd = 0
	err := d.ops.AddDelVR(&delReq)
	if err == nil {
		return nil
	}
	if noAnswer(err) {
		return err
	}
	gone, askErr := d.goneFromVPP(VRKeyFromAddDel(template))
	if askErr != nil {
		return errors.Join(err, askErr)
	}
	if gone {
		return nil
	}
	return err
}

// goneFromVPP reports whether VPP has no virtual router under key, or no interface with
// its index. It asks by index and not by name: an interface that got another name still
// has its index, and its virtual router still serves the address.
func (d *Driver) goneFromVPP(key VRKey) (bool, error) {
	live, err := d.dumpByKey()
	if err != nil {
		return false, err
	}
	_, listed := live[key]
	if listed {
		exists, err := d.ops.HasInterface(key.SwIfIndex)
		if err != nil {
			return false, err
		}
		return !exists, nil
	}
	return true, nil
}

// noAnswer reports whether err says that VPP did not answer, and not that it refused.
func noAnswer(err error) bool {
	for _, silent := range []error{errVPPConnectorUnavailable, errConnectionChanged, vppcomp.ErrNotConnected, core.ErrNotConnected, core.ErrReplyTimeout, net.ErrClosed, io.EOF} {
		if errors.Is(err, silent) {
			return true
		}
	}
	_, socketBroke := errors.AsType[*net.OpError](err)
	return socketBroke
}

// reapplyAfterRestore gives the accepted groups to a VPP that came back. When one of them
// fails, the plugin is asked to apply the groups again, because no commit does it.
func (d *Driver) reapplyAfterRestore() {
	err := d.restoreAccepted()
	if err == nil {
		return
	}
	d.log().Warn("vrrp-vpp: a VRRP group did not come back after VPP was restored",
		"error", err, "code", codeDoctorVPPVRRPPlugin, "fix", fixDoctorVPPVRRP)
	if d.deps.RetryGroups != nil {
		d.deps.RetryGroups()
	}
}

// restoreAccepted reads the accepted groups under opMu, so it never puts back the groups
// from before an Apply that ran meanwhile.
func (d *Driver) restoreAccepted() error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	d.mu.Lock()
	stopped := d.stopped
	accepted := slices.Clone(d.lastDesired)
	d.mu.Unlock()
	if stopped {
		return nil
	}
	if len(accepted) == 0 {
		return nil
	}
	return d.reconcileLocked(accepted)
}

func (d *Driver) handleEvent(ev *vrrpbinapi.VrrpVrEvent) {
	if ev == nil {
		return
	}
	d.changeState(VRKeyFromEvent(ev), VPPStateToFSM(ev.NewState), nil)
}

// changeState keeps the new state of a group, and reports it. seen is what a reader of VPP
// knew before it asked, and nil for an event: when an event came meanwhile, that one is the
// newer answer, and the call changes nothing.
func (d *Driver) changeState(key VRKey, next fsm.State, seen *appliedVR) {
	d.changeMu.Lock()
	defer d.changeMu.Unlock()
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
	if seen != nil {
		if !entry.since.Equal(seen.since) {
			d.mu.Unlock()
			return
		}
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
