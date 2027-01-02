// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- the groups follow the accepted commit
// Related: groupkeeper.go -- the worker, its retry and its status
// Related: groupkeeper_test.go -- keeperRig, which these tests use
//
// VALIDATES: what the retry for one group does to the others, what a commit does to a wait
// that runs, and which groups the finding names.
// PREVENTS: a Backup that never takes over because another group waits for its card.

package vrrp

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
)

// TestGroupSpecEqualReadsEachField proves that no field of GroupSpec escapes Equal, also a
// field that is added later.
func TestGroupSpecEqualReadsEachField(t *testing.T) {
	full := func() GroupSpec {
		return GroupSpec{
			IfType: "ethernet", Interface: "lan", Unit: "0", Family: familyIPv4, Name: "gateway",
			VLANID: 100, ParentDevice: "enp3s0.100", VRID: 10,
			VIPs:     []netip.Addr{netip.MustParseAddr("192.0.2.1")},
			Priority: 200, Preempt: true, PreemptDelaySeconds: 60, AdvertIntervalMs: 1000,
			Version: versionV3, AcceptMode: true, Checksum: packet.ChecksumRFC9568, IsOwner: true,
			TrackedInterfaces: []TrackedInterface{{Name: "uplink", PriorityDecrement: 50}},
			realAddresses:     []netip.Addr{netip.MustParseAddr("192.0.2.251")},
			realPrefixes:      []netip.Prefix{netip.MustParsePrefix("192.0.2.251/24")},
		}
	}
	if !full().Equal(full()) {
		t.Fatal("two specs with the same values are not equal")
	}
	typ := reflect.TypeFor[GroupSpec]()
	for i := range typ.NumField() {
		t.Run(typ.Field(i).Name, func(t *testing.T) {
			changed := full()
			field := reflect.ValueOf(&changed).Elem().Field(i)
			if field.IsZero() {
				t.Fatal("this test has no value for the field: add one to full, and compare the field in GroupSpec.Equal")
			}
			// The address is the way to a field that is not exported.
			reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().SetZero()
			if full().Equal(changed) {
				t.Error("Equal does not read the field")
			}
			if changed.Equal(full()) {
				t.Error("Equal does not read the field of its argument")
			}
		})
	}
}

// guestsState answers the state of the running group guests as the FSM has it.
func (r *keeperRig) guestsState() fsm.Snapshot {
	r.t.Helper()
	for _, in := range r.eng.runningInstances() {
		in.mu.Lock()
		found, state := in.spec.Name == "guests", in.machine.Snapshot()
		in.mu.Unlock()
		if found {
			return state
		}
	}
	r.t.Fatal("the group guests does not run")
	return fsm.Snapshot{}
}

// withSettings is group g with more leaves.
func withSettings(g keeperGroup, settings map[string]string) keeperGroup {
	g.settings = settings
	return g
}

// TestVRRPRetryLeavesABackupAlone proves that a Backup takes over from a dead Active router
// in time while Ze tries another group again and again.
//
// Method: no advertisement arrives. The group advertises every 10 seconds with priority
// 100, so its Active_Down_Interval is 36.1 seconds. The clock goes from timer to timer, and
// stops at 37 seconds.
func TestVRRPRetryLeavesABackupAlone(t *testing.T) {
	guests := withSettings(guestsGroup, map[string]string{"advertise-interval-milliseconds": "10000"})
	r := newKeeperRig(t, 30*time.Millisecond, func(d *deviceRegistry) { d.withhold(true) },
		guests, printersGroup)
	r.await("the Backup state", func() bool { return r.guestsState().State == fsm.StateBackup })

	isActive := func() bool { return r.guestsState().State == fsm.StateMaster }
	limit := r.clk.Now().Add(37 * time.Second)
	for !isActive() {
		// The timer of the worker and the one of the group.
		if !r.clk.AwaitTimers(2, keeperDeadline) {
			t.Fatal("the worker or the Backup group armed no timer")
		}
		at, ok := r.clk.NextTimer()
		if !ok {
			t.Fatal("no timer is armed")
		}
		if at.After(limit) {
			break
		}
		attempts := r.devices.attemptsFor("30")
		r.clk.Add(at.Sub(r.clk.Now()))
		r.await("the retry or the takeover", func() bool {
			return isActive() || r.devices.attemptsFor("30") > attempts
		})
	}
	if !isActive() {
		t.Fatalf("state = %s after 37 seconds without an advertisement, want Active", r.guestsState().State)
	}
	// The start, and the retries after 1, 3, 7, 15 and 31 seconds.
	if got := r.devices.attemptsFor("30"); got != 6 {
		t.Errorf("attempts for the group that fails = %d, want 6", got)
	}
}

// TestVRRPRetryLeavesThePreemptDelayAlone proves that a preempt delay of 60 seconds ends
// after 60 seconds while Ze tries another group again and again.
//
// Method: a peer with a lower priority advertises each second, so the delay starts with its
// first advertisement.
func TestVRRPRetryLeavesThePreemptDelayAlone(t *testing.T) {
	guests := withSettings(guestsGroup, map[string]string{"priority": "200", "preempt-delay-seconds": "60"})
	r := newKeeperRig(t, 30*time.Millisecond, func(d *deviceRegistry) { d.withhold(true) },
		guests, printersGroup)
	r.await("the Backup state", func() bool { return r.guestsState().State == fsm.StateBackup })

	adv := packet.Advertisement{
		Version: packet.VersionV3, Family: packet.V4, VRID: 20, Priority: 100,
		AdverIntervalMS: 1000, VIPs: []netip.Addr{netip.MustParseAddr("192.0.2.2")},
	}
	var buf [packet.MaxLenV3v4]byte
	n := adv.WriteTo(buf[:], 0)
	src := netip.MustParseAddr("192.0.2.9")
	packet.FillChecksum(buf[:], 0, n, src, packet.MulticastV4, packet.ChecksumRFC9568)
	advertise := func() {
		r.eng.dispatchRx(transport.RxItem{
			Key:     transport.InstanceKey{Interface: "lan", VRID: 20, Family: packet.V4},
			Meta:    packet.RxMeta{TTL: 255, Family: packet.V4, Src: src, Dst: packet.MulticastV4},
			Payload: buf[:n],
		})
		r.await("the advertisement at the state machine", func() bool {
			return r.guestsState().LastAdvertAt.Equal(r.clk.Now())
		})
	}
	advertise()

	// The delay between two attempts doubles from 1 second up to 30.
	retries := []int{1, 3, 7, 15, 31}
	for second := 1; second < 60; second++ {
		// The timer of the worker, the Active_Down_Timer and the preempt delay.
		if !r.clk.AwaitTimers(3, keeperDeadline) {
			t.Fatalf("second %d: a timer is missing", second)
		}
		attempts := r.devices.attemptsFor("30")
		r.clk.Add(time.Second)
		if slices.Contains(retries, second) {
			r.await("the retry", func() bool { return r.devices.attemptsFor("30") > attempts })
		}
		advertise()
		if got := r.guestsState().State; got != fsm.StateBackup {
			t.Fatalf("second %d: state = %s, want Backup during the preempt delay", second, got)
		}
	}
	r.clk.Add(time.Second)
	r.await("the takeover at the end of the preempt delay", func() bool {
		return r.guestsState().State == fsm.StateMaster
	})
}

// TestVRRPCommitEndsAWaitForADevice proves what a commit does when it applies while the
// worker waits for the device of a group of the commit before it.
//
// Method: the wait for a device has an hour, so only the commit can end it.
func TestVRRPCommitEndsAWaitForADevice(t *testing.T) {
	r := newKeeperRig(t, time.Hour, func(d *deviceRegistry) { d.withhold(true) }, gatewayGroup)
	r.apply(gatewayGroup, printersGroup)
	r.applied("tx-a")
	r.receipt("tx-a", true)
	r.await("the wait for the device", func() bool { return slices.Contains(r.devices.vrids(), "30") })

	r.apply(gatewayGroup, printersGroup, guestsGroup)
	r.await("the registration of printers goes back", func() bool {
		return slices.Equal(r.devices.vrids(), []string{"10"})
	})
	r.devices.withhold(false)
	r.applied("tx-b")
	r.holdsStill("before the receipt", "gateway")

	r.receipt("tx-b", true)
	r.awaitRunning("gateway", "printers", "guests")
	if r.resigned() {
		t.Error("gateway resigned, and no commit changed it")
	}
}

// newKernelKeeper is a keeper over a fake kernel, with no plugin and no worker.
func newKernelKeeper(t *testing.T) (*groupKeeper, *fakePlatform) {
	t.Helper()
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	k := newGroupKeeper(newBackendHost(eng, BackendDeps{Logger: logger}, false), eng.clk)
	eng.interrupted = k.interrupted
	return k, p
}

// TestVRRPDoctorNamesEachWaitingGroup proves that the finding names the group and the last
// answer, for each way a group can fail to run as the configuration says.
func TestVRRPDoctorNamesEachWaitingGroup(t *testing.T) {
	const gateway = "VRRP group gateway (VRID 10) on lan unit 0"
	const guests = "VRRP group guests (VRID 20) on lan unit 0"
	kernel := groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "gateway", 10)}}
	before := groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "guests", 20)}}
	answer, kept := errors.New("the last answer"), errors.New("the dataplane keeps the group")
	// answered is a pass over kernel, after one over before, that a driver answers with err.
	answered := func(err error) func(*groupKeeper, *fakePlatform) {
		return func(k *groupKeeper, _ *fakePlatform) {
			k.startGroups(before)
			k.accepted = kernel
			k.keepReport(kernel, driverReport(kernel.specs, err), k.passesAsked)
		}
	}
	cases := []struct {
		name string
		// run brings the keeper to the state under test.
		run  func(k *groupKeeper, p *fakePlatform)
		want groupOutcome
		// findings holds the words of each finding, in their order.
		findings [][]string
	}{
		{"no card", func(k *groupKeeper, p *fakePlatform) {
			p.ifindexErr = answer
			k.startGroups(kernel)
		}, groupHasNoCard, [][]string{{gateway, "does not run as the configuration says", "the last answer"}}},
		{"no card any more", func(k *groupKeeper, p *fakePlatform) {
			k.startGroups(kernel)
			p.ifindexErr = answer
			k.pass()
		}, groupHasNoCard, [][]string{{gateway, "the last answer"}}},
		{"not created", func(k *groupKeeper, p *fakePlatform) {
			p.macvlanErr = answer
			k.startGroups(kernel)
		}, groupNotCreated, [][]string{{gateway, "the last answer"}}},
		{"not rebuilt", func(k *groupKeeper, p *fakePlatform) {
			k.startGroups(kernel)
			p.replaceNetdev("enp3s0")
			p.macvlanErr = answer
			k.pass()
		}, groupNotRebuilt, [][]string{{gateway, "the last answer"}}},
		{"not moved", func(k *groupKeeper, p *fakePlatform) {
			k.startGroups(kernel)
			p.resolveParent = func(string) (string, error) { return "enp5s0", nil }
			p.macvlanErr = answer
			k.pass()
		}, groupNotMoved, [][]string{{gateway, "the last answer"}}},
		{"refused", func(k *groupKeeper, _ *fakePlatform) {
			k.startGroups(groupConfig{backend: "no-such-dataplane", specs: kernel.specs})
		}, groupRefused, [][]string{{gateway, "no registered backend"}}},
		{"runs", func(k *groupKeeper, _ *fakePlatform) {
			k.startGroups(kernel)
		}, groupRuns, nil},
		// The configuration has gateway in the place of guests from here on.
		{"waits, and the other is not removed", answered(&ApplyError{
			NotApplied: []GroupFailure{{Spec: kernel.specs[0], Err: answer}},
			NotRemoved: []GroupFailure{{Spec: before.specs[0], Err: kept}},
		}), groupRefused, [][]string{
			{gateway, "the last answer"},
			{guests, "the configuration no longer has", "the dataplane keeps the group"},
		}},
		{"runs, and the other is not removed", answered(&ApplyError{
			NotRemoved: []GroupFailure{{Spec: before.specs[0], Err: kept}},
		}), groupRuns, [][]string{{guests, "the configuration no longer has", "the dataplane keeps the group"}}},
		{"runs, beside a virtual router that nobody knows", answered(&ApplyError{
			Stray: kept,
		}), groupRuns, [][]string{{"the configuration does not have", "the dataplane keeps the group"}}},
		{"waits, beside a virtual router that nobody knows", answered(&ApplyError{
			NotApplied: []GroupFailure{{Spec: kernel.specs[0], Err: answer}},
			Stray:      kept,
		}), groupRefused, [][]string{
			{gateway, "the last answer"},
			{"the configuration does not have", "the dataplane keeps the group"},
		}},
		{"the dataplane answers for no group", answered(answer), groupRefused, [][]string{
			{gateway, "the last answer"},
			{guests, "the configuration no longer has", "the last answer"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			k, p := newKernelKeeper(t)
			tc.run(k, p)
			if got := k.results[kernel.specs[0].Key()].outcome; got != tc.want {
				t.Errorf("outcome = %d, want %d", got, tc.want)
			}
			if got, want := k.owesRetry(), len(tc.findings) > 0; got != want {
				t.Errorf("owes a retry = %t, want %t", got, want)
			}
			findings := groupWaitingFindings(k.status())
			if len(findings) != len(tc.findings) {
				t.Fatalf("findings = %+v, want %d", findings, len(tc.findings))
			}
			for i, words := range tc.findings {
				if findings[i].Code != codeVRRPGroupWaiting {
					t.Errorf("code = %q, want %q", findings[i].Code, codeVRRPGroupWaiting)
				}
				if findings[i].Fix == "" {
					t.Error("the finding has no fix")
				}
				for _, word := range words {
					if !strings.Contains(findings[i].Message, word) {
						t.Errorf("message = %q, want %q in it", findings[i].Message, word)
					}
				}
			}
		})
	}
}

// TestVRRPDoctorForgetsARemovedGroup proves that the finding for a group that could not be
// removed ends with the pass that removes it.
func TestVRRPDoctorForgetsARemovedGroup(t *testing.T) {
	k, _ := newKernelKeeper(t)
	k.startGroups(groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "guests", 20)}})
	k.accepted = groupConfig{backend: BackendKernel}
	k.keepReport(k.accepted, driverReport(nil, errors.New("the dataplane does not answer")), k.passesAsked)
	if got := len(groupWaitingFindings(k.status())); got != 1 {
		t.Fatalf("findings = %d, want 1", got)
	}
	k.pass()
	if findings := groupWaitingFindings(k.status()); len(findings) != 0 {
		t.Errorf("findings = %+v after the group is gone, want none", findings)
	}
}

// TestVRRPDoctorLeavesOutARemovedGroupThatNeverRan proves which removed group the finding
// names while the dataplane does not answer: one that ran, and not one that never did.
func TestVRRPDoctorLeavesOutARemovedGroupThatNeverRan(t *testing.T) {
	silent := errors.New("the dataplane does not answer")
	guests := groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "guests", 20)}}
	none := groupConfig{backend: BackendKernel}
	for _, tc := range []struct {
		name string
		// answers holds the answer to each pass over guests.
		answers []error
		want    int
	}{
		{"it never ran", []error{silent, silent}, 0},
		{"it ran", []error{nil}, 1},
		{"it ran, and the last pass had no answer", []error{nil, silent}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, _ := newKernelKeeper(t)
			for _, answer := range tc.answers {
				k.keepReport(guests, driverReport(guests.specs, answer), k.passesAsked)
			}
			for range 2 {
				k.keepReport(none, driverReport(nil, silent), k.passesAsked)
				if got := len(k.status().removed); got != tc.want {
					t.Errorf("removed groups that can still serve = %d, want %d", got, tc.want)
				}
				if findings := groupWaitingFindings(k.status()); len(findings) != tc.want {
					t.Errorf("findings = %+v, want %d", findings, tc.want)
				}
			}
			if !k.owesRetry() {
				t.Error("owes no retry while the dataplane does not answer")
			}
		})
	}
}

// TestVRRPRetryAsksForAPass proves that a driver that lost a group gets another apply at
// once, and that the apply waits while a commit is open.
func TestVRRPRetryAsksForAPass(t *testing.T) {
	driver := &refusingDriver{refused: map[string]bool{}, running: map[string]GroupSpec{}}
	guests := lanGroup("guests", 20)
	groups, _ := newDriverRig(t, driver, guests)
	if got := driver.applies(); got != 1 {
		t.Fatalf("applies at the start = %d, want 1", got)
	}
	groups.retry()
	awaitDriver(t, "the apply that retry asks for", func() bool { return driver.applies() == 2 })
	awaitDriver(t, "the end of the pass", groups.settled)

	groups.applyCommit()
	groups.commitApplied("tx-1")
	groups.retry()
	groups.pass()
	if got := driver.applies(); got != 2 {
		t.Errorf("applies while a commit is open = %d, want 2", got)
	}
	groups.endCommit("tx-1", false)
	awaitDriver(t, "the apply after the commit", groups.settled)
	if got := driver.applies(); got < 3 {
		t.Errorf("applies after the commit = %d, want at least 3", got)
	}
}

// TestVRRPDoctorNamesBothReasonsOfAnOpenCommit proves that the text for a commit that does
// not end is true for a refused commit and for an accepted one whose end never came.
func TestVRRPDoctorNamesBothReasonsOfAnOpenCommit(t *testing.T) {
	text := commitWaitOpen.waitText()
	for _, want := range []string{"did not learn that it was accepted", "refused it and could not undo it", "commit again"} {
		if !strings.Contains(text, want) {
			t.Errorf("text = %q, want %q in it", text, want)
		}
	}
}
