// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- the VPP driver judges each group alone
// Related: driver.go -- Driver.Apply, deleteVR, reapplyAfterRestore
// Related: driver_test.go -- fakeVRRPOps, the VPP that takes everything
//
// VALIDATES: spec-vrrp-follows-a-commit AC-9, AC-11 and AC-15, for VPP.
// PREVENTS: one group that VPP refuses taking the address of another group away, and a
// group that the configuration removed serving its address for good.

package vrrpvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"
	"go.fd.io/govpp/core"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
)

const (
	lanIndex    interface_types.InterfaceIndex = 3
	officeIndex interface_types.InterfaceIndex = 5
	driverWait                                 = 5 * time.Second
)

// HasInterface makes fakeVRRPOps a VPP that never loses an interface.
func (f *fakeVRRPOps) HasInterface(interface_types.InterfaceIndex) (bool, error) { return true, nil }

// scriptedVPP is a fakeVRRPOps that refuses what the test names.
type scriptedVPP struct {
	*fakeVRRPOps
	// answers holds the error for one request, under the name that it has in the calls.
	answers map[string]error
	// absent holds the interfaces that VPP no longer has.
	absent map[interface_types.InterfaceIndex]bool
	// indices holds the interfaces that Ze finds in VPP by name.
	indices map[string]interface_types.InterfaceIndex
}

func newScriptedVPP() *scriptedVPP {
	return &scriptedVPP{
		fakeVRRPOps: newFakeVRRPOps(),
		answers:     make(map[string]error),
		absent:      make(map[interface_types.InterfaceIndex]bool),
		indices:     map[string]interface_types.InterfaceIndex{"lan": lanIndex, "office": officeIndex},
	}
}

// refusal records the request and answers its error when the test scripted one.
func (v *scriptedVPP) refusal(verb string, key VRKey) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	call := formatVRKeyCall(verb, key)
	err := v.answers[call]
	if err != nil {
		v.calls = append(v.calls, call)
	}
	return err
}

func (v *scriptedVPP) AddDelVR(req *vrrpbinapi.VrrpVrAddDel) error {
	verb := "del"
	if req.IsAdd != 0 {
		verb = "add"
	}
	if err := v.refusal(verb, VRKeyFromAddDel(req)); err != nil {
		return err
	}
	return v.fakeVRRPOps.AddDelVR(req)
}

func (v *scriptedVPP) StartStopVR(req *vrrpbinapi.VrrpVrStartStop) error {
	verb := "stop"
	if req.IsStart != 0 {
		verb = "start"
	}
	if err := v.refusal(verb, VRKey{SwIfIndex: req.SwIfIndex, VrID: req.VrID, IsIPv6: req.IsIPv6 != 0}); err != nil {
		return err
	}
	return v.fakeVRRPOps.StartStopVR(req)
}

func (v *scriptedVPP) HasInterface(index interface_types.InterfaceIndex) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.calls = append(v.calls, "interface")
	return !v.absent[index], nil
}

func (v *scriptedVPP) resolve(name string) (interface_types.InterfaceIndex, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	index, ok := v.indices[name]
	if !ok {
		return 0, fmt.Errorf("%s: %w", name, errFakeMissingIdx)
	}
	return index, nil
}

// vrids answers the VRIDs of the virtual routers that VPP has and that are started.
func (v *scriptedVPP) vrids() []uint8 {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]uint8, 0, len(v.vrs))
	for key := range v.vrs {
		if v.started[key] {
			out = append(out, key.VrID)
		}
	}
	slices.Sort(out)
	return out
}

func (v *scriptedVPP) driver(t *testing.T) *Driver {
	t.Helper()
	drv, err := newDriverWith(vrrp.BackendDeps{}, v, v.resolve, nil)
	if err != nil {
		t.Fatalf("make the driver: %v", err)
	}
	t.Cleanup(drv.Stop)
	return drv
}

// group is one IPv4 group on unit 0 of an interface.
func group(ifaceName, name string, vrid uint8) vrrp.GroupSpec {
	spec := validVPPv4Group()
	spec.Interface, spec.Name, spec.VRID = ifaceName, name, vrid
	spec.VIPs = []netip.Addr{netip.AddrFrom4([4]byte{192, 0, 2, vrid})}
	return spec
}

func mustApply(t *testing.T, drv *Driver, specs ...vrrp.GroupSpec) {
	t.Helper()
	if err := drv.Apply(specs); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}

// failures applies specs and answers the failure of each group, which the driver MUST
// name one by one.
func failures(t *testing.T, drv *Driver, specs ...vrrp.GroupSpec) *vrrp.ApplyError {
	t.Helper()
	err := drv.Apply(specs)
	failed, ok := errors.AsType[*vrrp.ApplyError](err)
	if !ok {
		t.Fatalf("Apply = %v, want an *vrrp.ApplyError", err)
	}
	return failed
}

// wantFailed requires that failed names exactly one group, with the answer of VPP.
func wantFailed(t *testing.T, failed []vrrp.GroupFailure, name string, answer error) {
	t.Helper()
	if len(failed) != 1 {
		t.Fatalf("failed groups = %v, want %s alone", failed, name)
	}
	if failed[0].Spec.Name != name {
		t.Errorf("failed group = %s, want %s", failed[0].Spec.Name, name)
	}
	if !errors.Is(failed[0].Err, answer) {
		t.Errorf("reason = %v, want %v", failed[0].Err, answer)
	}
}

func wantVRIDs(t *testing.T, vpp *scriptedVPP, want ...uint8) {
	t.Helper()
	if got := vpp.vrids(); !slices.Equal(got, want) {
		t.Fatalf("VPP runs the VRIDs %v, want %v", got, want)
	}
}

func wantCalls(t *testing.T, vpp *scriptedVPP, want ...string) {
	t.Helper()
	if got := vpp.takeCalls(); !slices.Equal(got, want) {
		t.Fatalf("calls:\n got: %v\nwant: %v", got, want)
	}
}

// TestVPPDriverJudgesEachGroupAlone proves that a group that VPP refuses changes nothing
// for the others, in the apply and in each retry.
//
// VALIDATES: AC-15. VPP has gateway and guests. The commit removes gateway and adds
// printers and cameras, and VPP refuses cameras.
func TestVPPDriverJudgesEachGroupAlone(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	gateway, guests := group("lan", "gateway", 10), group("lan", "guests", 20)
	printers, cameras := group("lan", "printers", 30), group("lan", "cameras", 40)
	mustApply(t, drv, gateway, guests)
	vpp.takeCalls()

	vpp.answers["add:3/40/v4"] = api.UNSPECIFIED
	failed := failures(t, drv, guests, printers, cameras)
	wantFailed(t, failed.NotApplied, "cameras", api.UNSPECIFIED)
	if len(failed.NotRemoved) != 0 {
		t.Errorf("not removed = %v, want none", failed.NotRemoved)
	}
	wantCalls(t, vpp, "stop:3/10/v4", "del:3/10/v4", "add:3/40/v4", "add:3/30/v4", "start:3/30/v4")
	wantVRIDs(t, vpp, 20, 30)

	// The retry asks for cameras alone. The dump looks for what a refused group left.
	failed = failures(t, drv, guests, printers, cameras)
	wantFailed(t, failed.NotApplied, "cameras", api.UNSPECIFIED)
	wantCalls(t, vpp, "dump", "add:3/40/v4")

	delete(vpp.answers, "add:3/40/v4")
	mustApply(t, drv, guests, printers, cameras)
	wantCalls(t, vpp, "dump", "add:3/40/v4", "start:3/40/v4")
	wantVRIDs(t, vpp, 20, 30, 40)
}

// TestVPPDriverKeepsAChangedGroupBesideARefusedOne proves that a group that the same
// commit edits runs with its new values when VPP refuses another one.
func TestVPPDriverKeepsAChangedGroupBesideARefusedOne(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	gateway := group("lan", "gateway", 10)
	mustApply(t, drv, gateway)
	vpp.takeCalls()

	gateway.Priority = 150
	vpp.answers["start:3/40/v4"] = api.UNSPECIFIED
	failed := failures(t, drv, gateway, group("lan", "cameras", 40))
	wantFailed(t, failed.NotApplied, "cameras", api.UNSPECIFIED)
	wantVRIDs(t, vpp, 10)
	if got := vpp.vrs[VRKey{SwIfIndex: lanIndex, VrID: 10}].Config.Priority; got != 150 {
		t.Errorf("priority of gateway in VPP = %d, want 150", got)
	}
	if got := vpp.vrCount(); got != 1 {
		t.Errorf("VPP has %d virtual routers, want 1: cameras takes back its own part", got)
	}
}

// TestVPPDriverRemovesAGroupWhileANameDoesNotResolve proves that a removal needs no name,
// and that a group whose interface cannot be found stays as it runs.
func TestVPPDriverRemovesAGroupWhileANameDoesNotResolve(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	gateway, guests := group("lan", "gateway", 10), group("office", "guests", 20)
	mustApply(t, drv, gateway, guests)
	vpp.takeCalls()

	delete(vpp.indices, "lan")
	delete(vpp.indices, "office")
	failed := failures(t, drv, guests)
	wantFailed(t, failed.NotApplied, "guests", errFakeMissingIdx)
	wantCalls(t, vpp, "stop:3/10/v4", "del:3/10/v4")
	wantVRIDs(t, vpp, 20)
}

// TestVPPDriverGoesOnWhenARemovalIsRefused proves that a group that VPP does not remove
// is named, holds back no other group, and is removed by a later attempt.
func TestVPPDriverGoesOnWhenARemovalIsRefused(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	printers := group("lan", "printers", 30)
	mustApply(t, drv, group("lan", "gateway", 10))

	vpp.answers["del:3/10/v4"] = api.UNSPECIFIED
	failed := failures(t, drv, printers)
	wantFailed(t, failed.NotRemoved, "gateway", api.UNSPECIFIED)
	if len(failed.NotApplied) != 0 {
		t.Errorf("not applied = %v, want none", failed.NotApplied)
	}
	if _, runs := vpp.vrs[VRKey{SwIfIndex: lanIndex, VrID: 30}]; !runs {
		t.Error("printers is not in VPP")
	}

	delete(vpp.answers, "del:3/10/v4")
	vpp.takeCalls()
	mustApply(t, drv, printers)
	wantCalls(t, vpp, "stop:3/10/v4", "del:3/10/v4")
	wantVRIDs(t, vpp, 30)
}

// TestVPPDriverRemovalIsDoneWhenVPPHasNoGroup proves that the driver asks VPP what it
// still has, and does not read the number of the refusal.
//
// VALIDATES: AC-9 in VPP, for a commit that deletes a bond with its group, and for a
// commit that makes the bond again under a new index.
func TestVPPDriverRemovalIsDoneWhenVPPHasNoGroup(t *testing.T) {
	old := VRKey{SwIfIndex: officeIndex, VrID: 10}
	for _, tc := range []struct {
		name   string
		script func(*scriptedVPP)
		done   bool
	}{
		{"the group went with its interface", func(v *scriptedVPP) { delete(v.vrs, old) }, true},
		{"VPP lists the group and has no interface", func(v *scriptedVPP) { v.absent[officeIndex] = true }, true},
		{"VPP has both", func(*scriptedVPP) {}, false},
		{"VPP does not say what it has", func(v *scriptedVPP) { v.failDump = errFakeDumpFail }, false},
	} {
		for _, answer := range []api.VPPApiError{api.INVALID_SW_IF_INDEX, api.NO_SUCH_ENTRY, api.UNSPECIFIED} {
			t.Run(tc.name+"/"+answer.Error(), func(t *testing.T) {
				vpp := newScriptedVPP()
				drv := vpp.driver(t)
				gateway := group("office", "gateway", 10)
				mustApply(t, drv, gateway)
				vpp.answers["stop:5/10/v4"], vpp.answers["del:5/10/v4"] = answer, answer
				tc.script(vpp)

				err := drv.Apply(nil)
				if !tc.done {
					failed, ok := errors.AsType[*vrrp.ApplyError](err)
					if !ok {
						t.Fatalf("Apply = %v, want an *vrrp.ApplyError", err)
					}
					wantFailed(t, failed.NotRemoved, "gateway", answer)
					return
				}
				if err != nil {
					t.Fatalf("Apply = %v, want the removal to be done", err)
				}

				// The bond comes back under another index, and its group with it.
				vpp.indices["office"] = 9
				mustApply(t, drv, gateway)
				if !vpp.started[VRKey{SwIfIndex: 9, VrID: 10}] {
					t.Error("gateway does not run on the new interface")
				}
			})
		}
	}
}

// TestVPPDriverMovesAGroupToARemadeInterface is the same within one commit: the group
// stays in the configuration while its bond gets a new index.
func TestVPPDriverMovesAGroupToARemadeInterface(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	gateway := group("office", "gateway", 10)
	mustApply(t, drv, gateway)

	delete(vpp.vrs, VRKey{SwIfIndex: officeIndex, VrID: 10})
	vpp.answers["stop:5/10/v4"] = api.INVALID_SW_IF_INDEX
	vpp.answers["del:5/10/v4"] = api.INVALID_SW_IF_INDEX
	vpp.indices["office"] = 9
	mustApply(t, drv, gateway)
	if !vpp.started[VRKey{SwIfIndex: 9, VrID: 10}] {
		t.Error("gateway does not run on the new interface")
	}
}

// TestVPPDriverStopsAtAVPPThatDoesNotAnswer proves that a VPP that hangs costs one time
// limit and not one for each group, and that no group is then reported as running.
func TestVPPDriverStopsAtAVPPThatDoesNotAnswer(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	guests, printers := group("lan", "guests", 20), group("lan", "printers", 30)
	mustApply(t, drv, group("lan", "gateway", 10), guests)
	vpp.takeCalls()

	vpp.answers["stop:3/10/v4"] = core.ErrReplyTimeout
	err := drv.Apply([]vrrp.GroupSpec{guests, printers})
	if !errors.Is(err, core.ErrReplyTimeout) {
		t.Fatalf("Apply = %v, want %v", err, core.ErrReplyTimeout)
	}
	if _, judged := errors.AsType[*vrrp.ApplyError](err); judged {
		t.Error("the driver answers for single groups of a VPP that it could not ask")
	}
	wantCalls(t, vpp, "stop:3/10/v4")

	delete(vpp.answers, "stop:3/10/v4")
	mustApply(t, drv, guests, printers)
	wantVRIDs(t, vpp, 20, 30)
}

// TestVPPDriverFindsThePartItCouldNotTakeBack proves that the rest of a failed group does
// not stay in VPP, and that the search for it leaves the running groups alone.
func TestVPPDriverFindsThePartItCouldNotTakeBack(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	guests, cameras := group("lan", "guests", 20), group("lan", "cameras", 40)
	mustApply(t, drv, guests)

	vpp.answers["start:3/40/v4"] = api.UNSPECIFIED
	vpp.answers["del:3/40/v4"] = api.UNSPECIFIED
	wantFailed(t, failures(t, drv, guests, cameras).NotApplied, "cameras", api.UNSPECIFIED)
	if got := vpp.vrCount(); got != 2 {
		t.Fatalf("VPP has %d virtual routers, want guests and the rest of cameras", got)
	}

	clear(vpp.answers)
	vpp.takeCalls()
	mustApply(t, drv, guests)
	wantCalls(t, vpp, "dump", "stop:3/40/v4", "del:3/40/v4")
	wantVRIDs(t, vpp, 20)
}

// TestVPPDriverKeepsGroupsOfAProcessItCannotIdentify proves that a retry does not make
// the running groups again while the connection to VPP is the same one.
func TestVPPDriverKeepsGroupsOfAProcessItCannotIdentify(t *testing.T) {
	vpp := newScriptedVPP()
	vpp.incarnation = fakeIncarnationSource{gen: 1}
	drv := vpp.driver(t)
	guests := group("lan", "guests", 20)
	mustApply(t, drv, guests)
	vpp.takeCalls()
	mustApply(t, drv, guests)
	wantCalls(t, vpp)

	vpp.incarnation = fakeIncarnationSource{gen: 2}
	mustApply(t, drv, guests)
	wantCalls(t, vpp, "dump", "stop:3/20/v4", "del:3/20/v4", "subscribe", "add:3/20/v4", "start:3/20/v4")
}

// TestVPPDriverGivesEveryAcceptedGroupToARestartedVPP proves that the return after a
// restart holds a group that the earlier VPP refused, and that a group that fails in the
// return asks for a retry.
//
// VALIDATES: AC-11 across a restart of VPP.
func TestVPPDriverGivesEveryAcceptedGroupToARestartedVPP(t *testing.T) {
	vpp := newScriptedVPP()
	bus := &fakeTestBus{}
	retries := make(chan struct{}, 8)
	deps := vrrp.BackendDeps{RetryGroups: func() { retries <- struct{}{} }}
	drv, err := newDriverWith(deps, vpp, vpp.resolve, bus)
	if err != nil {
		t.Fatalf("make the driver: %v", err)
	}
	t.Cleanup(drv.Stop)
	guests, printers, cameras := group("lan", "guests", 20), group("lan", "printers", 30), group("lan", "cameras", 40)
	vpp.answers["add:3/40/v4"] = api.UNSPECIFIED
	wantFailed(t, failures(t, drv, guests, printers, cameras).NotApplied, "cameras", api.UNSPECIFIED)

	// The new VPP takes cameras, and refuses printers.
	vpp.mu.Lock()
	clear(vpp.vrs)
	clear(vpp.started)
	clear(vpp.answers)
	vpp.answers["add:3/30/v4"] = api.UNSPECIFIED
	vpp.incarnation = fakeIncarnationSource{gen: 2}
	vpp.mu.Unlock()
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, ""); err != nil {
		t.Fatalf("emit the reconnect: %v", err)
	}
	select {
	case <-retries:
	case <-time.After(driverWait):
		t.Fatal("no retry was asked for after printers failed in the return")
	}
	wantVRIDs(t, vpp, 20, 40)
}

// TestVPPDriverDropsTheStateOfAnEndedVPP proves that the metric of each group goes with the VPP
// process that ran it.
//
// PREVENTS: ze_vrrp_state that says Active for a group that the new VPP refuses, or that a
// commit removed while VPP was away.
// MUTATION: remove the clearMetrics of checkIncarnationLocked.
func TestVPPDriverDropsTheStateOfAnEndedVPP(t *testing.T) {
	vpp := newScriptedVPP()
	var cleared []string
	drv, err := newDriverWith(vrrp.BackendDeps{
		ClearMetrics: func(spec vrrp.GroupSpec) { cleared = append(cleared, spec.Name) },
	}, vpp, vpp.resolve, nil)
	if err != nil {
		t.Fatalf("make the driver: %v", err)
	}
	t.Cleanup(drv.Stop)
	vpp.incarnation = fakeIncarnationSource{gen: 1}
	guests, printers := group("lan", "guests", 20), group("lan", "printers", 30)
	mustApply(t, drv, guests, printers)
	cleared = nil

	// Another VPP answers. It refuses printers, and the config no longer has guests.
	vpp.mu.Lock()
	clear(vpp.vrs)
	clear(vpp.started)
	vpp.answers["add:3/30/v4"] = api.UNSPECIFIED
	vpp.incarnation = fakeIncarnationSource{gen: 2}
	vpp.mu.Unlock()
	wantFailed(t, failures(t, drv, printers).NotApplied, "printers", api.UNSPECIFIED)
	slices.Sort(cleared)
	if got := slices.Compact(cleared); !slices.Equal(got, []string{"guests", "printers"}) {
		t.Fatalf("cleared the state of %v, want guests and printers", got)
	}
}

// connectionSource is a connection to VPP that the test can cut.
type connectionSource struct {
	fakeIncarnationSource
	err error
}

func (s *connectionSource) ConnectionGeneration() (uint64, error) { return s.gen, s.err }

// oneProcess remembers a process, and every later connection reaches the same one. A real
// tracker needs a live VPP for that.
type oneProcess struct {
	recorded bool
	// onSame runs while the driver compares the processes.
	onSame func()
}

func (p *oneProcess) Same(incarnation.Source) bool {
	if p.onSame != nil {
		p.onSame()
		return false // The comparison needs the connection.
	}
	return p.recorded
}

func (p *oneProcess) Record(incarnation.Source) error {
	p.recorded = true
	return nil
}

func (p *oneProcess) Close() error { return nil }

// TestVPPDriverKeepsItsGroupsWithoutAConnection proves that a pass while Ze has no
// connection to VPP forgets nothing, so the groups of a VPP that never stopped go on.
//
// PREVENTS: every group of a router resigning after a short loss of the API connection.
func TestVPPDriverKeepsItsGroupsWithoutAConnection(t *testing.T) {
	for _, tc := range []struct {
		name string
		cut  func(*connectionSource, *oneProcess)
	}{
		{"no connection at the start of the pass", func(s *connectionSource, _ *oneProcess) { s.err = vppcomp.ErrNotConnected }},
		{"the connection goes while Ze compares the processes", func(s *connectionSource, p *oneProcess) {
			s.gen = 2
			p.onSame = func() { s.err = vppcomp.ErrNotConnected }
		}},
		{"another connection comes while Ze compares the processes", func(s *connectionSource, p *oneProcess) {
			s.gen = 2
			p.onSame = func() { s.gen = 3 }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vpp := newScriptedVPP()
			drv := vpp.driver(t)
			source, process := &connectionSource{gen: 1}, &oneProcess{}
			vpp.incarnation, drv.process = source, process
			guests := group("lan", "guests", 20)
			mustApply(t, drv, guests)
			vpp.takeCalls()

			tc.cut(source, process)
			err := drv.Apply([]vrrp.GroupSpec{guests})
			if err == nil {
				t.Fatal("Apply without a connection = nil, want an error")
			}
			if !noAnswer(err) {
				t.Errorf("Apply = %v, want the error of a VPP that did not answer", err)
			}
			wantCalls(t, vpp)

			// The same process answers on a new connection, and that needs a new stream.
			source.err, source.gen, process.onSame = nil, 4, nil
			mustApply(t, drv, guests)
			wantCalls(t, vpp, "subscribe", "dump") // The dump reads what changed without a stream.
			wantVRIDs(t, vpp, 20)
		})
	}
}

// TestVPPDriverReadsTheStatesAfterANewSubscription proves that a state that changed while Ze
// had no connection to VPP reaches the metrics and the event bus after it is back.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-18.
// PREVENTS: ze_vrrp_state that says Backup for a router that VPP made Active meanwhile.
// MUTATION: drop readStatesLocked from ensureEventWorkerLocked, and no transition comes.
func TestVPPDriverReadsTheStatesAfterANewSubscription(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	source := &connectionSource{gen: 1}
	vpp.incarnation, drv.process = source, &oneProcess{}
	var transitions []string
	drv.deps.RecordTransition = func(spec vrrp.GroupSpec, to fsm.State) {
		transitions = append(transitions, spec.Name+" "+to.String())
	}
	guests := group("lan", "guests", 20)
	mustApply(t, drv, guests)

	vpp.mu.Lock()
	for _, det := range vpp.vrs {
		det.Runtime.State = vrrpbinapi.VRRP_API_VR_STATE_MASTER
	}
	vpp.mu.Unlock()
	source.gen = 2
	want := []string{"guests " + fsm.StateMaster.String()}
	for range 2 { // The second pass has the same stream, and reports nothing again.
		mustApply(t, drv, guests)
		if !slices.Equal(transitions, want) {
			t.Fatalf("transitions = %v, want %v", transitions, want)
		}
	}
}

// TestVPPDriverReadsTheStatesAgainAfterAFailedRead proves that a read of the states that fails
// is an error, touches no group, and is made again at the next pass on the same connection.
//
// PREVENTS: ze_vrrp_state that stays wrong with no message.
// MUTATION: drop the error of readStatesLocked in ensureEventWorkerLocked.
func TestVPPDriverReadsTheStatesAgainAfterAFailedRead(t *testing.T) {
	vpp := newScriptedVPP()
	drv := vpp.driver(t)
	source := &connectionSource{gen: 1}
	vpp.incarnation, drv.process = source, &oneProcess{}
	guests := group("lan", "guests", 20)
	mustApply(t, drv, guests)
	vpp.takeCalls()

	source.gen = 2
	refused := errors.New("VPP cannot list its virtual routers")
	vpp.failDump = refused
	if err := drv.Apply([]vrrp.GroupSpec{guests}); !errors.Is(err, refused) {
		t.Fatalf("Apply = %v, want %v", err, refused)
	}
	wantCalls(t, vpp, "subscribe", "dump")
	wantVRIDs(t, vpp, 20)

	vpp.failDump = nil
	mustApply(t, drv, guests)
	wantCalls(t, vpp, "subscribe", "dump")
	wantVRIDs(t, vpp, 20)
}

// TestVPPDriverStartsAGroupThatAFailedRemovalStopped proves that a group that VPP stopped
// and did not delete is started again when the configuration takes the old value back.
//
// PREVENTS: a gateway that stays stopped while the driver answers that it runs.
func TestVPPDriverStartsAGroupThatAFailedRemovalStopped(t *testing.T) {
	gateway := group("lan", "gateway", 10)
	changed := gateway
	changed.Priority = 150
	for _, tc := range []struct {
		name   string
		call   string
		answer error
		next   []vrrp.GroupSpec
	}{
		{"a change, and VPP refuses the delete", "del:3/10/v4", api.UNSPECIFIED, []vrrp.GroupSpec{changed}},
		{"a change, and the answer to the delete is lost", "del:3/10/v4", core.ErrReplyTimeout, []vrrp.GroupSpec{changed}},
		{"a change, and the answer to the stop is lost", "stop:3/10/v4", core.ErrReplyTimeout, []vrrp.GroupSpec{changed}},
		{"a removal, and VPP refuses the delete", "del:3/10/v4", api.UNSPECIFIED, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vpp := newScriptedVPP()
			drv := vpp.driver(t)
			mustApply(t, drv, gateway)
			vpp.answers[tc.call] = tc.answer
			if err := drv.Apply(tc.next); !errors.Is(err, tc.answer) {
				t.Fatalf("Apply = %v, want %v", err, tc.answer)
			}

			clear(vpp.answers)
			vpp.takeCalls()
			mustApply(t, drv, gateway)
			wantCalls(t, vpp, "stop:3/10/v4", "del:3/10/v4", "add:3/10/v4", "start:3/10/v4")
			wantVRIDs(t, vpp, 10)
		})
	}
}
