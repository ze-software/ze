// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP driver tests
// Related: driver.go -- Driver reconcile, event bridge, restart replay, and show readback
// Related: ops.go -- vrrpOps and eventStream interfaces

package vrrpvpp

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errFakeStartFail  = errors.New("fake VPP start failed")
	errFakeTrackFail  = errors.New("fake VPP track failed")
	errFakeDumpFail   = errors.New("fake VPP dump failed")
	errFakeNoProcess  = errors.New("fake VPP process has no kernel lease")
	errFakeMissingIdx = errors.New("fake VPP interface not found")
)

type fakeEventStream struct {
	ch     chan *vrrpbinapi.VrrpVrEvent
	mu     sync.Mutex
	closed bool
}

func newFakeEventStream() *fakeEventStream {
	return &fakeEventStream{
		ch: make(chan *vrrpbinapi.VrrpVrEvent, 16),
	}
}

func (s *fakeEventStream) Events() <-chan *vrrpbinapi.VrrpVrEvent {
	return s.ch
}

func (s *fakeEventStream) Send(ev *vrrpbinapi.VrrpVrEvent) {
	s.ch <- ev
}

func (s *fakeEventStream) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

func (s *fakeEventStream) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

type fakeIncarnationSource struct {
	gen uint64
}

func (s fakeIncarnationSource) ConnectionGeneration() (uint64, error) {
	return s.gen, nil
}

func (s fakeIncarnationSource) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errFakeNoProcess
}

type fakeTestBus struct {
	mu     sync.Mutex
	nextID int
	subs   map[string]map[int]func(any)
}

var _ ze.EventBus = (*fakeTestBus)(nil)

func (b *fakeTestBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	key := namespace + "/" + eventType
	handlers := make([]func(any), 0, len(b.subs[key]))
	for _, fn := range b.subs[key] {
		handlers = append(handlers, fn)
	}
	b.mu.Unlock()
	for _, fn := range handlers {
		fn(payload)
	}
	return len(handlers), nil
}

func (b *fakeTestBus) Subscribe(namespace, eventType string, fn func(any)) func() {
	b.mu.Lock()
	if b.subs == nil {
		b.subs = make(map[string]map[int]func(any))
	}
	key := namespace + "/" + eventType
	if b.subs[key] == nil {
		b.subs[key] = make(map[int]func(any))
	}
	id := b.nextID
	b.nextID++
	b.subs[key][id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs[key], id)
		b.mu.Unlock()
	}
}

type fakeVRRPOps struct {
	mu           sync.Mutex
	calls        []string
	vrs          map[VRKey]*vrrpbinapi.VrrpVrDetails
	tracked      map[VRKey][]vrrpbinapi.VrrpVrTrackIf
	started      map[VRKey]bool
	incarnation  incarnation.Source
	failStartKey *VRKey
	failTrackKey *VRKey
	failDump     error
	streams      []*fakeEventStream
	onStart      func(VRKey)
}

func newFakeVRRPOps() *fakeVRRPOps {
	return &fakeVRRPOps{
		vrs:     make(map[VRKey]*vrrpbinapi.VrrpVrDetails),
		tracked: make(map[VRKey][]vrrpbinapi.VrrpVrTrackIf),
		started: make(map[VRKey]bool),
	}
}

func formatVRKeyCall(verb string, key VRKey) string {
	var tb textbuf.Buffer
	tb.Str(verb).Byte(':').
		Uint(uint64(key.SwIfIndex)).Byte('/').
		Uint8(key.VrID).Byte('/')
	if key.IsIPv6 {
		tb.Str("v6")
	} else {
		tb.Str("v4")
	}
	return tb.String()
}

func (f *fakeVRRPOps) ProcessIncarnation() (incarnation.Source, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.incarnation, nil
}

func (f *fakeVRRPOps) AddDelVR(req *vrrpbinapi.VrrpVrAddDel) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := VRKeyFromAddDel(req)
	if req.IsAdd != 0 {
		f.calls = append(f.calls, formatVRKeyCall("add", key))
		f.vrs[key] = &vrrpbinapi.VrrpVrDetails{
			Config: vrrpbinapi.VrrpVrConf{
				SwIfIndex: req.SwIfIndex,
				VrID:      req.VrID,
				Priority:  req.Priority,
				Interval:  req.Interval,
				Flags:     req.Flags,
			},
			Runtime: vrrpbinapi.VrrpVrRuntime{
				State:        vrrpbinapi.VRRP_API_VR_STATE_INIT,
				MasterAdvInt: req.Interval,
			},
			NAddrs: req.NAddrs,
			Addrs:  slices.Clone(req.Addrs),
		}
		return nil
	}
	f.calls = append(f.calls, formatVRKeyCall("del", key))
	delete(f.vrs, key)
	delete(f.tracked, key)
	delete(f.started, key)
	return nil
}

func (f *fakeVRRPOps) StartStopVR(req *vrrpbinapi.VrrpVrStartStop) error {
	f.mu.Lock()
	key := VRKey{SwIfIndex: req.SwIfIndex, VrID: req.VrID, IsIPv6: req.IsIPv6 != 0}
	if req.IsStart != 0 {
		f.calls = append(f.calls, formatVRKeyCall("start", key))
		if f.failStartKey != nil {
			if *f.failStartKey == key {
				f.mu.Unlock()
				return errFakeStartFail
			}
		}
		f.started[key] = true
		cb := f.onStart
		f.mu.Unlock()
		if cb != nil {
			cb(key)
		}
		return nil
	}
	f.calls = append(f.calls, formatVRKeyCall("stop", key))
	f.started[key] = false
	f.mu.Unlock()
	return nil
}

func (f *fakeVRRPOps) TrackIfAddDel(req *vrrpbinapi.VrrpVrTrackIfAddDel) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := VRKey{SwIfIndex: req.SwIfIndex, VrID: req.VrID, IsIPv6: req.IsIPv6 != 0}
	f.calls = append(f.calls, formatVRKeyCall("track", key))
	if f.failTrackKey != nil {
		if *f.failTrackKey == key {
			return errFakeTrackFail
		}
	}
	if req.IsAdd == 0 {
		delete(f.tracked, key)
	} else {
		f.tracked[key] = slices.Clone(req.Ifs)
	}
	return nil
}

func (f *fakeVRRPOps) DumpVRs(_ interface_types.InterfaceIndex) ([]*vrrpbinapi.VrrpVrDetails, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "dump")
	if f.failDump != nil {
		return nil, f.failDump
	}
	out := make([]*vrrpbinapi.VrrpVrDetails, 0, len(f.vrs))
	for _, det := range f.vrs {
		cp := *det
		cp.Addrs = slices.Clone(det.Addrs)
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeVRRPOps) SubscribeEvents() (eventStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "subscribe")
	st := newFakeEventStream()
	f.streams = append(f.streams, st)
	return st, nil
}

func (f *fakeVRRPOps) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.calls)
	f.calls = nil
	return out
}

func (f *fakeVRRPOps) vrCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.vrs)
}

func (f *fakeVRRPOps) latestStream() *fakeEventStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.streams) == 0 {
		return nil
	}
	return f.streams[len(f.streams)-1]
}

type recordedTransition struct {
	device string
	group  string
	vrid   uint8
	family string
	to     fsm.State
}

type recordedEvent struct {
	device string
	group  string
	vrid   uint8
	family string
	from   fsm.State
	to     fsm.State
	reason string
}

// requireRefusedGroup requires that err names one group, with the answer of VPP, and no
// group that is left behind.
func requireRefusedGroup(t *testing.T, err error, name string, answer error) {
	t.Helper()
	failed, ok := errors.AsType[*vrrp.ApplyError](err)
	if !ok {
		t.Fatalf("Apply = %v, want an *vrrp.ApplyError", err)
	}
	wantFailed(t, failed.NotApplied, name, answer)
	if len(failed.NotRemoved) != 0 {
		t.Errorf("groups left behind = %v, want none", failed.NotRemoved)
	}
	if failed.Stray != nil {
		t.Errorf("stray failure = %v, want none", failed.Stray)
	}
}

// requireVRs requires that VPP has the virtual routers of keys and no other.
func requireVRs(t *testing.T, ops *fakeVRRPOps, keys ...VRKey) {
	t.Helper()
	ops.mu.Lock()
	defer ops.mu.Unlock()
	if len(ops.vrs) != len(keys) {
		t.Fatalf("VPP has %d virtual routers, want %d", len(ops.vrs), len(keys))
	}
	for _, key := range keys {
		if ops.vrs[key] == nil {
			t.Fatalf("VPP has no virtual router %v", key)
		}
	}
}

// TestVPPVRRPDriverApplyUpdateDeleteUndo verifies the VPP VRRP driver's
// reconciliation lifecycle against a scripted vrrpOps double.
//
// VALIDATES: spec-vrrp-7 AC-3, AC-4 -- initial orphan sweep, create ordering
// (add -> track -> start), zero-op idempotent re-apply, in-place update with
// metric cleanup, a group that VPP refuses on StartStop/TrackIf taking back its
// own parts alone and leaving zero VPP orphans, delete stopping before deleting, and VPP restart replay
// via incarnation.Tracker + iface.FollowDataplaneRestored.
// PREVENTS: orphaned VPP virtual routers on startup or failed apply, redundant
// churn on unchanged re-applies, or stale sw_if_index values after VPP restart.
func TestVPPVRRPDriverApplyUpdateDeleteUndo(t *testing.T) {
	ops := newFakeVRRPOps()
	bus := &fakeTestBus{}

	var idxMu sync.Mutex
	indices := map[string]interface_types.InterfaceIndex{
		"eth0": 3,
		"eth1": 7,
	}
	resolve := func(name string) (interface_types.InterfaceIndex, error) {
		idxMu.Lock()
		defer idxMu.Unlock()
		idx, ok := indices[name]
		if !ok {
			return 0, fmt.Errorf("%s: %w", name, errFakeMissingIdx)
		}
		return idx, nil
	}

	var clearedMu sync.Mutex
	var cleared []string
	deps := vrrp.BackendDeps{
		ClearMetrics: func(spec vrrp.GroupSpec) {
			clearedMu.Lock()
			cleared = append(cleared, spec.ParentDevice+"/"+spec.Name)
			clearedMu.Unlock()
		},
	}

	drv, err := newDriverWith(deps, ops, resolve, bus)
	if err != nil {
		t.Fatalf("newDriverWith: %v", err)
	}
	defer drv.Stop()

	// (a) Seed an unmanaged orphan VR in VPP before first apply.
	orphanKey := VRKey{SwIfIndex: 99, VrID: 55, IsIPv6: false}
	ops.vrs[orphanKey] = &vrrpbinapi.VrrpVrDetails{
		Config: vrrpbinapi.VrrpVrConf{SwIfIndex: 99, VrID: 55, Priority: 100, Interval: 100},
	}

	// (b) Create IPv4 (with tracked interface) + IPv6 VRs.
	v4 := validVPPv4Group()
	v4.TrackedInterfaces = []vrrp.TrackedInterface{{Name: "eth1", PriorityDecrement: 40}}
	v6 := validVPPv6Group()

	if err := drv.Apply([]vrrp.GroupSpec{v4, v6}); err != nil {
		t.Fatalf("initial Apply: %v", err)
	}
	calls := ops.takeCalls()
	wantInitial := []string{
		"dump",
		"stop:99/55/v4",
		"del:99/55/v4",
		"subscribe",
		"add:3/10/v4",
		"track:3/10/v4",
		"start:3/10/v4",
		"add:3/10/v6",
		"start:3/10/v6",
	}
	if !slices.Equal(calls, wantInitial) {
		t.Fatalf("initial calls:\n got: %v\nwant: %v", calls, wantInitial)
	}
	if ops.vrCount() != 2 {
		t.Fatalf("live VR count = %d, want 2", ops.vrCount())
	}

	// (c) Idempotent re-apply sends ZERO mutating calls.
	if err := drv.Apply([]vrrp.GroupSpec{v4, v6}); err != nil {
		t.Fatalf("idempotent re-apply: %v", err)
	}
	if got := ops.takeCalls(); len(got) != 0 {
		t.Fatalf("idempotent re-apply calls = %v, want zero calls", got)
	}

	// (d) In-place update on v4 (changed priority & interval) stops/deletes
	// old v4 and recreates it without touching unchanged v6.
	v4Updated := v4
	v4Updated.Priority = 180
	v4Updated.AdvertIntervalMs = 500
	if err := drv.Apply([]vrrp.GroupSpec{v4Updated, v6}); err != nil {
		t.Fatalf("update Apply: %v", err)
	}
	calls = ops.takeCalls()
	wantUpdate := []string{
		"stop:3/10/v4",
		"del:3/10/v4",
		"add:3/10/v4",
		"track:3/10/v4",
		"start:3/10/v4",
	}
	if !slices.Equal(calls, wantUpdate) {
		t.Fatalf("update calls:\n got: %v\nwant: %v", calls, wantUpdate)
	}
	v4Key := VRKey{SwIfIndex: 3, VrID: 10, IsIPv6: false}
	if got := ops.vrs[v4Key].Config.Priority; got != 180 {
		t.Errorf("updated v4 priority = %d, want 180", got)
	}
	if got := ops.vrs[v4Key].Config.Interval; got != 50 {
		t.Errorf("updated v4 interval = %d cs, want 50", got)
	}

	// (e) One refused group: adding two new VRs where the second fails on StartStopVR
	// takes back the second alone. The first runs, and the answer names the second.
	extraA := validVPPv4Group()
	extraA.Name = "extra-a"
	extraA.VRID = 20
	extraB := validVPPv4Group()
	extraB.Name = "extra-b"
	extraB.VRID = 21
	failKey := VRKey{SwIfIndex: 3, VrID: 21, IsIPv6: false}
	ops.failStartKey = &failKey

	err = drv.Apply([]vrrp.GroupSpec{v4Updated, v6, extraA, extraB})
	if !errors.Is(err, errFakeStartFail) {
		t.Fatalf("partial-failure Apply err = %v, want %v", err, errFakeStartFail)
	}
	requireRefusedGroup(t, err, "extra-b", errFakeStartFail)
	ops.failStartKey = nil
	requireVRs(t, ops, v4Key, VRKey{SwIfIndex: 3, VrID: 10, IsIPv6: true}, VRKey{SwIfIndex: 3, VrID: 20})
	calls = ops.takeCalls()
	wantUnwind := []string{
		"add:3/20/v4",
		"start:3/20/v4",
		"add:3/21/v4",
		"start:3/21/v4",
		"del:3/21/v4",
	}
	if !slices.Equal(calls, wantUnwind) {
		t.Fatalf("unwind calls:\n got: %v\nwant: %v", calls, wantUnwind)
	}

	// A TrackIfAddDel failure takes back the added VR. extra-a is no longer in the
	// configuration, so it leaves first.
	extraTrack := validVPPv4Group()
	extraTrack.Name = "extra-track"
	extraTrack.VRID = 22
	extraTrack.TrackedInterfaces = []vrrp.TrackedInterface{{Name: "eth1", PriorityDecrement: 10}}
	failTrack := VRKey{SwIfIndex: 3, VrID: 22, IsIPv6: false}
	ops.failTrackKey = &failTrack
	err = drv.Apply([]vrrp.GroupSpec{v4Updated, v6, extraTrack})
	if !errors.Is(err, errFakeTrackFail) {
		t.Fatalf("track-failure Apply err = %v, want %v", err, errFakeTrackFail)
	}
	requireRefusedGroup(t, err, "extra-track", errFakeTrackFail)
	ops.failTrackKey = nil
	requireVRs(t, ops, v4Key, VRKey{SwIfIndex: 3, VrID: 10, IsIPv6: true})
	calls = ops.takeCalls()
	wantTrack := []string{"stop:3/20/v4", "del:3/20/v4", "add:3/22/v4", "track:3/22/v4", "del:3/22/v4"}
	if !slices.Equal(calls, wantTrack) {
		t.Fatalf("track-failure calls:\n got: %v\nwant: %v", calls, wantTrack)
	}

	// (f) Delete v6 removes it and clears its metrics; deleting all stops the
	// event stream.
	clearedMu.Lock()
	cleared = nil
	clearedMu.Unlock()
	if err := drv.Apply([]vrrp.GroupSpec{v4Updated}); err != nil {
		t.Fatalf("delete v6 Apply: %v", err)
	}
	calls = ops.takeCalls()
	if !slices.Equal(calls, []string{"stop:3/10/v6", "del:3/10/v6"}) {
		t.Fatalf("delete v6 calls = %v, want [stop:3/10/v6 del:3/10/v6]", calls)
	}
	clearedMu.Lock()
	gotCleared := slices.Clone(cleared)
	clearedMu.Unlock()
	if !slices.Equal(gotCleared, []string{"eth0/uplink-v6"}) {
		t.Fatalf("cleared metrics = %v, want [eth0/uplink-v6]", gotCleared)
	}

	// (g) VPP restart across a new incarnation.Source via FollowDataplaneRestored:
	// drops stale state, sweeps orphans on the new VPP, and replays lastDesired
	// with the new sw_if_index values.
	oldStream := ops.latestStream()
	replayedCh := make(chan VRKey, 1)

	ops.mu.Lock()
	ops.vrs = map[VRKey]*vrrpbinapi.VrrpVrDetails{
		{SwIfIndex: 88, VrID: 77, IsIPv6: false}: {
			Config: vrrpbinapi.VrrpVrConf{SwIfIndex: 88, VrID: 77, Priority: 100, Interval: 100},
		},
	}
	ops.tracked = make(map[VRKey][]vrrpbinapi.VrrpVrTrackIf)
	ops.started = make(map[VRKey]bool)
	ops.incarnation = fakeIncarnationSource{gen: 2}
	ops.onStart = func(k VRKey) {
		select {
		case replayedCh <- k:
		default:
		}
	}
	ops.mu.Unlock()

	idxMu.Lock()
	indices["eth0"] = 13
	indices["eth1"] = 17
	idxMu.Unlock()

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, ""); err != nil {
		t.Fatalf("emit EventReconnected: %v", err)
	}

	select {
	case key := <-replayedCh:
		wantKey := VRKey{SwIfIndex: 13, VrID: 10, IsIPv6: false}
		if key != wantKey {
			t.Fatalf("replayed VR key = %+v, want %+v", key, wantKey)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for VPP restart replay via FollowDataplaneRestored")
	}

	if !oldStream.isClosed() {
		t.Error("old event stream was not closed across VPP incarnation restart")
	}
	if ops.vrCount() != 1 {
		t.Fatalf("after restart replay VR count = %d, want 1 (orphan 88/77 swept)", ops.vrCount())
	}
	if got := ops.tracked[VRKey{SwIfIndex: 13, VrID: 10, IsIPv6: false}]; !slices.Equal(got, []vrrpbinapi.VrrpVrTrackIf{{SwIfIndex: 17, Priority: 40}}) {
		t.Errorf("replayed tracked interfaces = %+v, want [{SwIfIndex:17 Priority:40}]", got)
	}

	// Empty apply removes remaining VR and stops the event stream.
	ops.mu.Lock()
	ops.incarnation = nil
	ops.onStart = nil
	ops.mu.Unlock()
	activeStream := ops.latestStream()
	if err := drv.Apply(nil); err != nil {
		t.Fatalf("empty Apply: %v", err)
	}
	if !activeStream.isClosed() {
		t.Error("event stream stayed open after empty Apply")
	}
	if ops.vrCount() != 0 {
		t.Fatalf("VR count after empty Apply = %d, want 0", ops.vrCount())
	}
}

// TestVPPVRRPEventsAndShowReadback verifies VrrpVrEvent delivery to metrics
// and state-change callbacks, live VrrpVrDump readback in Snapshots and
// Statistics, ClearStatistics == 0, and clean idempotent Stop teardown.
//
// VALIDATES: spec-vrrp-7 AC-4 -- VrrpVrEvent INIT -> BACKUP -> MASTER drives
// RecordTransition and PublishStateChange with exact labels, Snapshots and
// Statistics map live VrrpVrDump runtime state, tracked priority, active
// interval, and microsecond skew/master-down timers, ClearStatistics returns 0,
// and Stop unsubscribes, removes VRs, and joins cleanly without races.
// PREVENTS: missed or mislabeled state-change events, stale show output,
// timer unit conversion bugs, or leaked event goroutines on shutdown.
func TestVPPVRRPEventsAndShowReadback(t *testing.T) {
	ops := newFakeVRRPOps()
	resolve := func(name string) (interface_types.InterfaceIndex, error) {
		switch name {
		case "eth0.100":
			return 5, nil
		case "eth1":
			return 8, nil
		default:
			return 0, fmt.Errorf("%s: %w", name, errFakeMissingIdx)
		}
	}

	var (
		cbMu        sync.Mutex
		transitions []recordedTransition
		evLog       []recordedEvent
		cleared     []string
		evNotify    = make(chan recordedEvent, 8)
	)
	deps := vrrp.BackendDeps{
		RecordTransition: func(spec vrrp.GroupSpec, to fsm.State) {
			cbMu.Lock()
			transitions = append(transitions, recordedTransition{
				device: spec.ParentDevice,
				group:  spec.Name,
				vrid:   spec.VRID,
				family: spec.Family,
				to:     to,
			})
			cbMu.Unlock()
		},
		PublishStateChange: func(spec vrrp.GroupSpec, from, to fsm.State, reason string) {
			rec := recordedEvent{
				device: spec.ParentDevice,
				group:  spec.Name,
				vrid:   spec.VRID,
				family: spec.Family,
				from:   from,
				to:     to,
				reason: reason,
			}
			cbMu.Lock()
			evLog = append(evLog, rec)
			cbMu.Unlock()
			evNotify <- rec
		},
		ClearMetrics: func(spec vrrp.GroupSpec) {
			cbMu.Lock()
			cleared = append(cleared, spec.ParentDevice+"/"+spec.Name)
			cbMu.Unlock()
		},
	}

	drv, err := newDriverWith(deps, ops, resolve, nil)
	if err != nil {
		t.Fatalf("newDriverWith: %v", err)
	}

	spec := validVPPv4Group()
	spec.Unit = "100"
	spec.VLANID = 100
	spec.Priority = 200
	spec.AdvertIntervalMs = 1000
	spec.TrackedInterfaces = []vrrp.TrackedInterface{{Name: "eth1", PriorityDecrement: 50}}

	if err := drv.Apply([]vrrp.GroupSpec{spec}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	stream := ops.latestStream()
	if stream == nil {
		t.Fatal("expected event stream to be subscribed")
	}

	// Deliver INIT -> BACKUP -> MASTER transitions over the event stream.
	stream.Send(&vrrpbinapi.VrrpVrEvent{
		Vr:       vrrpbinapi.VrrpVrKey{SwIfIndex: 5, VrID: 10, IsIPv6: 0},
		OldState: vrrpbinapi.VRRP_API_VR_STATE_INIT,
		NewState: vrrpbinapi.VRRP_API_VR_STATE_BACKUP,
	})
	stream.Send(&vrrpbinapi.VrrpVrEvent{
		Vr:       vrrpbinapi.VrrpVrKey{SwIfIndex: 5, VrID: 10, IsIPv6: 0},
		OldState: vrrpbinapi.VRRP_API_VR_STATE_BACKUP,
		NewState: vrrpbinapi.VRRP_API_VR_STATE_MASTER,
	})

	for range 2 {
		select {
		case <-evNotify:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for VrrpVrEvent callback")
		}
	}

	cbMu.Lock()
	gotTransitions := slices.Clone(transitions)
	gotEvents := slices.Clone(evLog)
	cbMu.Unlock()

	wantTransitions := []recordedTransition{
		{device: "eth0.100", group: "uplink", vrid: 10, family: vrrp.FamilyIPv4, to: fsm.StateBackup},
		{device: "eth0.100", group: "uplink", vrid: 10, family: vrrp.FamilyIPv4, to: fsm.StateMaster},
	}
	if !slices.Equal(gotTransitions, wantTransitions) {
		t.Fatalf("RecordTransition:\n got: %+v\nwant: %+v", gotTransitions, wantTransitions)
	}
	wantEvents := []recordedEvent{
		{device: "eth0.100", group: "uplink", vrid: 10, family: vrrp.FamilyIPv4, from: fsm.StateInitialize, to: fsm.StateBackup, reason: vppEventReason},
		{device: "eth0.100", group: "uplink", vrid: 10, family: vrrp.FamilyIPv4, from: fsm.StateBackup, to: fsm.StateMaster, reason: vppEventReason},
	}
	if !slices.Equal(gotEvents, wantEvents) {
		t.Fatalf("PublishStateChange:\n got: %+v\nwant: %+v", gotEvents, wantEvents)
	}

	// Populate live VrrpVrDump runtime values including tracked priority drop
	// (200 - 50 = 150), active master advert interval (200 cs = 2000 ms),
	// skew (41 cs = 410000 us), and master-down (641 cs = 6410000 us).
	vrKey := VRKey{SwIfIndex: 5, VrID: 10, IsIPv6: false}
	ops.mu.Lock()
	ops.vrs[vrKey].Runtime = vrrpbinapi.VrrpVrRuntime{
		State:         vrrpbinapi.VRRP_API_VR_STATE_MASTER,
		MasterAdvInt:  200,
		Skew:          41,
		MasterDownInt: 641,
		Tracking: vrrpbinapi.VrrpVrTracking{
			InterfacesDec: 1,
			Priority:      150,
		},
	}
	ops.mu.Unlock()

	snaps := drv.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("len(Snapshots) = %d, want 1", len(snaps))
	}
	snap := snaps[0]
	if snap.Interface != "eth0" || snap.Unit != "100" || snap.Device != "eth0.100" {
		t.Errorf("identity = %s/%s/%s, want eth0/100/eth0.100", snap.Interface, snap.Unit, snap.Device)
	}
	if snap.State != "master" {
		t.Errorf("State = %q, want master", snap.State)
	}
	if snap.Priority != 200 || snap.EffectivePriority != 150 {
		t.Errorf("Priority/EffectivePriority = %d/%d, want 200/150", snap.Priority, snap.EffectivePriority)
	}
	if snap.ConfiguredIntervalMs != 1000 || snap.ActiveIntervalMs != 2000 {
		t.Errorf("Configured/Active interval = %d/%d ms, want 1000/2000", snap.ConfiguredIntervalMs, snap.ActiveIntervalMs)
	}
	if !slices.Equal(snap.VIPs, []string{"192.0.2.1"}) {
		t.Errorf("VIPs = %v, want [192.0.2.1]", snap.VIPs)
	}
	if snap.Since.IsZero() {
		t.Error("Since must be populated after state transition")
	}

	stats := drv.Statistics()
	if len(stats) != 1 {
		t.Fatalf("len(Statistics) = %d, want 1", len(stats))
	}
	st := stats[0]
	if st.State != "master" {
		t.Errorf("Statistics.State = %q, want master", st.State)
	}
	if st.SkewTimeMicroseconds != 410000 {
		t.Errorf("SkewTimeMicroseconds = %d, want 410000", st.SkewTimeMicroseconds)
	}
	if st.MasterDownMicroseconds != 6410000 {
		t.Errorf("MasterDownMicroseconds = %d, want 6410000", st.MasterDownMicroseconds)
	}

	// Verify graceful fallback to cached state when VrrpVrDump errors.
	ops.mu.Lock()
	ops.failDump = errFakeDumpFail
	ops.mu.Unlock()
	fallback := drv.Snapshots()
	if len(fallback) != 1 || fallback[0].State != "master" {
		t.Fatalf("fallback Snapshots = %+v, want cached state master", fallback)
	}
	ops.mu.Lock()
	ops.failDump = nil
	ops.mu.Unlock()

	if got := drv.ClearStatistics(); got != 0 {
		t.Errorf("ClearStatistics() = %d, want 0", got)
	}

	// Stop unsubscribes, stops & deletes VRs, clears metrics, and is idempotent.
	ops.takeCalls()
	drv.Stop()
	drv.Stop()

	if !stream.isClosed() {
		t.Error("Stop did not close event stream")
	}
	if ops.vrCount() != 0 {
		t.Fatalf("VR count after Stop = %d, want 0", ops.vrCount())
	}
	stopCalls := ops.takeCalls()
	if !slices.Equal(stopCalls, []string{"stop:5/10/v4", "del:5/10/v4"}) {
		t.Fatalf("Stop calls = %v, want [stop:5/10/v4 del:5/10/v4]", stopCalls)
	}
	cbMu.Lock()
	gotCleared := slices.Clone(cleared)
	cbMu.Unlock()
	if !slices.Equal(gotCleared, []string{"eth0.100/uplink"}) {
		t.Fatalf("cleared metrics after Stop = %v, want [eth0.100/uplink]", gotCleared)
	}
	if err := drv.Apply([]vrrp.GroupSpec{spec}); !errors.Is(err, errDriverStopped) {
		t.Fatalf("Apply after Stop = %v, want %v", err, errDriverStopped)
	}
	if got := drv.Snapshots(); len(got) != 0 {
		t.Fatalf("Snapshots after Stop = %+v, want empty", got)
	}
	if got := drv.Statistics(); len(got) != 0 {
		t.Fatalf("Statistics after Stop = %+v, want empty", got)
	}
}
