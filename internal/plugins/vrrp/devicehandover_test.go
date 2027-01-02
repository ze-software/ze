// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- two groups that share a virtual device
// Related: engine.go -- deviceHandover, claimDevice, build
//
// VALIDATES: spec-vrrp-follows-a-commit AC-14: the registration of a virtual device stays
// while the device goes from one group to another.
// PREVENTS: a pass of the interface component that deletes the device under the sockets of
// the new group, which then hears no peer and declares itself Active.

package vrrp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/sim"
)

// cardResolver puts each interface of the tests in this file on one network card.
func cardResolver(string) (string, error) { return "enp3s0", nil }

// groupOn is the group name with vrid on interface ifname.
func groupOn(ifname, name string, vrid uint8) GroupSpec {
	spec := testSpec()
	spec.Interface = ifname
	spec.ParentDevice = ""
	spec.Name = name
	spec.VRID = vrid
	spec.VIPs = []netip.Addr{netip.AddrFrom4([4]byte{192, 0, 2, vrid})}
	return spec
}

// runningKeys answers the keys of the running groups, sorted.
func runningKeys(eng *engine) []string {
	instances := eng.runningInstances()
	keys := make([]string, 0, len(instances))
	for key := range instances {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func keysOf(specs []GroupSpec) []string {
	keys := make([]string, 0, len(specs))
	for i := range specs {
		keys = append(keys, specs[i].Key())
	}
	slices.Sort(keys)
	return keys
}

// TestVRRPHandsTheDeviceToARenamedInterface proves that the registration of a virtual
// device never goes while another group takes the device, and that the sockets of the old
// group close before the new ones open.
func TestVRRPHandsTheDeviceToARenamedInterface(t *testing.T) {
	cases := []struct {
		name          string
		before, after []GroupSpec
	}{
		{"the interface has another name",
			[]GroupSpec{groupOn("lan", "gateway", 10)},
			[]GroupSpec{groupOn("office", "gateway", 10)}},
		{"the group has another name",
			[]GroupSpec{groupOn("lan", "gateway", 10)},
			[]GroupSpec{groupOn("lan", "router", 10)}},
		{"two groups exchange their VRIDs",
			[]GroupSpec{groupOn("lan", "gateway", 10), groupOn("lan", "guests", 20)},
			[]GroupSpec{groupOn("lan", "gateway", 20), groupOn("lan", "guests", 10)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng, p := newTestEngine(t)
			p.resolveParent = cardResolver
			if report := eng.apply(tc.before); report.err != nil {
				t.Fatalf("apply the groups before: %v", report.err)
			}
			devices := len(p.devices)
			if devices != len(tc.before) {
				t.Fatalf("devices = %v, want one for each group", p.devices)
			}

			report := eng.apply(tc.after)
			if report.err != nil {
				t.Fatalf("apply: %v", report.err)
			}
			for i := range report.groups {
				if report.groups[i].outcome != groupRuns {
					t.Errorf("%s: outcome %d, %v, want that it runs",
						report.groups[i].spec.Key(), report.groups[i].outcome, report.groups[i].err)
				}
			}
			if len(p.deleted) != 0 {
				t.Errorf("registrations given back = %v, want none", p.deleted)
			}
			if len(p.devices) != devices {
				t.Errorf("registered devices = %v, want the %d from before", p.devices, devices)
			}
			if len(p.overwrote) != 0 {
				t.Errorf("sockets opened over the live key %v, want the old ones closed first", p.overwrote)
			}
			if len(p.live) != len(tc.after) {
				t.Errorf("open transports = %v, want one for each group", p.live)
			}
			if got, want := runningKeys(eng), keysOf(tc.after); !slices.Equal(got, want) {
				t.Errorf("running %v, want %v", got, want)
			}
		})
	}
}

// TestVRRPGivesTheDeviceBackWhenItsHeirDoesNotStart proves that a kept registration ends
// with the apply when the new group could not start.
func TestVRRPGivesTheDeviceBackWhenItsHeirDoesNotStart(t *testing.T) {
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	eng.apply([]GroupSpec{groupOn("lan", "gateway", 10)})

	p.macvlanErr = errors.New("the kernel refused the device")
	report := eng.apply([]GroupSpec{groupOn("office", "gateway", 10)})
	if len(report.groups) != 1 {
		t.Fatalf("results = %+v, want one", report.groups)
	}
	if report.groups[0].outcome != groupNotCreated {
		t.Errorf("outcome = %d, want groupNotCreated", report.groups[0].outcome)
	}
	if got := runningKeys(eng); len(got) != 0 {
		t.Errorf("running %v, want none", got)
	}
	if len(p.devices) != 0 {
		t.Errorf("registered devices = %v, want none without a group", p.devices)
	}
}

// TestVRRPKeepsTheOldGroupUntilItsHeirStarts proves that an apply that ends early leaves
// the group of the old name on its device.
func TestVRRPKeepsTheOldGroupUntilItsHeirStarts(t *testing.T) {
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	old := groupOn("lan", "gateway", 10)
	eng.apply([]GroupSpec{old})

	asked := 0
	eng.interrupted = func() error {
		asked++
		if asked > 1 {
			return errCommitOpen
		}
		return nil
	}
	renamed := groupOn("office", "gateway", 10)
	report := eng.apply([]GroupSpec{renamed})
	if !errors.Is(report.err, errCommitOpen) {
		t.Fatalf("report = %+v, want that a commit ended it", report)
	}
	if got, want := runningKeys(eng), []string{old.Key()}; !slices.Equal(got, want) {
		t.Errorf("running %v, want %v", got, want)
	}
	if len(p.deleted) != 0 {
		t.Errorf("registrations given back = %v, want none", p.deleted)
	}

	eng.interrupted = nil
	eng.apply([]GroupSpec{renamed})
	if got, want := runningKeys(eng), []string{renamed.Key()}; !slices.Equal(got, want) {
		t.Errorf("running %v after the commit, want %v", got, want)
	}
}

// TestVRRPRefusesOneDeviceToASecondGroup proves that two interfaces that are one card do
// not take the device from each other at each apply.
func TestVRRPRefusesOneDeviceToASecondGroup(t *testing.T) {
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	first, second := groupOn("lan", "gateway", 10), groupOn("office", "gateway", 10)
	eng.apply([]GroupSpec{first})
	for _, specs := range [][]GroupSpec{{first, second}, {second, first}} {
		report := eng.apply(specs)
		if got, want := runningKeys(eng), []string{first.Key()}; !slices.Equal(got, want) {
			t.Fatalf("running %v, want %v", got, want)
		}
		for i := range report.groups {
			result := &report.groups[i]
			if result.spec.Key() == first.Key() {
				if result.err != nil {
					t.Errorf("the group that runs has the error %v", result.err)
				}
				continue
			}
			if !errors.Is(result.err, errDeviceTaken) {
				t.Errorf("the second group has the error %v, want errDeviceTaken", result.err)
				continue
			}
			if !strings.Contains(result.err.Error(), first.Key()) {
				t.Errorf("error = %q, want the name of the group that has the device", result.err)
			}
		}
	}
	if len(p.opened) != 1 {
		t.Errorf("sockets opened %d times, want once", len(p.opened))
	}
}

// TestVRRPWritesNoRecipeForAMissingCard proves that Ze leaves the settings of a card alone
// while it cannot read that card, and writes them again when it can.
//
// PREVENTS: a warning for each setting of a missing card, at each retry.
func TestVRRPWritesNoRecipeForAMissingCard(t *testing.T) {
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	specs := []GroupSpec{groupOn("lan", "gateway", 10)}
	eng.apply(specs)

	p.ifindexErr = errors.New("no such network card")
	p.reasserted = nil
	for range 2 {
		report := eng.apply(specs)
		if report.groups[0].outcome != groupHasNoCard {
			t.Fatalf("outcome = %d, want groupHasNoCard", report.groups[0].outcome)
		}
	}
	eng.reassertRecipe()
	if len(p.reasserted) != 0 {
		t.Errorf("recipe writes for a missing card = %v, want none", p.reasserted)
	}

	p.ifindexErr = nil
	eng.apply(specs)
	if len(p.reasserted) != 1 {
		t.Errorf("recipe writes when the card is back = %v, want one", p.reasserted)
	}
}

// TestVRRPWritesNoRecipeForACardWithAnotherName proves that a group that cannot move to
// the new name of its card gets no recipe on the old name, and that one whose old card is
// still there gets it.
//
// PREVENTS: a warning for each setting of a device that is gone, at each retry.
func TestVRRPWritesNoRecipeForACardWithAnotherName(t *testing.T) {
	for _, tc := range []struct {
		name string
		gone bool
		want int
	}{
		{"the old name is gone", true, 0},
		{"the old card is still there", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newFakePlatform()
			platform := p.platform()
			read, oldGone := platform.parentIfindex, false
			platform.parentIfindex = func(parent string) (int, error) {
				if oldGone {
					if parent == "enp3s0" {
						return 0, errors.New("no such network card")
					}
				}
				return read(parent)
			}
			eng := newEngine(sim.NewFakeClock(time.Unix(0, 0).UTC()), platform, (&fakeDeps{}).deps())
			t.Cleanup(eng.stopAll)
			p.resolveParent = cardResolver
			specs := []GroupSpec{groupOn("lan", "gateway", 10)}
			eng.apply(specs)

			oldGone = tc.gone
			p.resolveParent = func(string) (string, error) { return "enp5s0", nil }
			p.macvlanErr = errors.New("the kernel refused the device")
			p.reasserted = nil
			report := eng.apply(specs)
			if report.groups[0].outcome != groupNotMoved {
				t.Fatalf("outcome = %d, want groupNotMoved", report.groups[0].outcome)
			}
			if len(p.reasserted) != tc.want {
				t.Errorf("recipe writes = %v, want %d", p.reasserted, tc.want)
			}

			p.macvlanErr, p.reasserted = nil, nil
			eng.apply(specs)
			if len(p.reasserted) != 1 {
				t.Errorf("recipe writes after the move = %v, want one", p.reasserted)
			}
		})
	}
}

// TestVRRPTakesADeviceThatIsThereWhileACommitIsOpen proves that a commit that opens during
// a hand-over does not end the create of a device that is there, and still ends the wait for
// one that is not.
//
// PREVENTS: a renamed interface whose old group left and whose new group does not start
// until the commit ends.
func TestVRRPTakesADeviceThatIsThereWhileACommitIsOpen(t *testing.T) {
	for _, tc := range []struct {
		name  string
		there bool
		want  error
	}{
		{"the device is there", true, nil},
		{"the device has to come", false, errCommitOpen},
	} {
		t.Run(tc.name, func(t *testing.T) {
			given := 0
			creator := macvlanCreator{
				register:    func(string, iface.MacvlanSpec) error { return nil },
				unregister:  func(string, string) { given++ },
				present:     func(string) bool { return tc.there },
				interrupted: func() error { return errCommitOpen },
				timeout:     time.Hour,
			}
			if err := creator.create("zv4-2-10", "enp3s0", "vrrp:zv4-2-10", [6]byte{}); !errors.Is(err, tc.want) {
				t.Fatalf("create = %v, want %v", err, tc.want)
			}
			if got := given > 0; got == tc.there {
				t.Errorf("the registration went back = %t with the device there = %t", got, tc.there)
			}
		})
	}
}

// TestVRRPSnapshotsDoNotHoldTheReceivePath proves that a show command that waits for one
// group does not hold the lock that each received advertisement needs.
func TestVRRPSnapshotsDoNotHoldTheReceivePath(t *testing.T) {
	eng, p := newTestEngine(t)
	p.resolveParent = cardResolver
	spec := groupOn("lan", "gateway", 10)
	eng.apply([]GroupSpec{spec})
	in := eng.instances[spec.Key()]

	in.mu.Lock()
	shown := make(chan int, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		shown <- len(eng.snapshots())
	}()
	<-started
	time.Sleep(50 * time.Millisecond) // The show command is at the lock of the group by now.
	free := false
	for range 100 {
		if eng.mu.TryLock() {
			eng.mu.Unlock()
			free = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	in.mu.Unlock()
	if !free {
		t.Error("the show command holds the lock of the engine while it waits for a group")
	}
	if got := <-shown; got != 1 {
		t.Errorf("show answered %d groups, want 1", got)
	}
}
