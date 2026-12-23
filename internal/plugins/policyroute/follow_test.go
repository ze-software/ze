// Design: docs/architecture/policyroute/policy-routing.md -- when a policy follows its interface, and when it waits
// Related: device.go -- rebind and refusedRebind
// Related: installer.go -- settle
// Related: repair.go -- lookSoon
// Related: device_test.go -- selected

package policyroute

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: at a boot the policy goes in before the interface component has said which device
// the interface has. The end of the startup wakes the worker, and that look finds the device.
// PREVENTS: a policy that matches nothing for a whole period after each boot.
// MUTATION: lookSoon that sends nothing turns this red.
func TestPolicyFindsItsDeviceAtTheEndOfTheStartup(t *testing.T) {
	k := newFakeKernel()
	s := newFakeState(k)
	devices := selected{}
	s.resolve = devices.resolve
	s.lookSoon() // With no worker yet it does nothing.
	s.worker.Do(func() { s.wake = make(chan struct{}, 1) })
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))
	wantPath(t, k, "eth3", ordinary)

	devices["wan"] = "eth3"
	s.lookSoon()
	s.lookSoon() // One that waits already is enough.
	select {
	case <-s.wake:
	default:
		t.Fatal("the end of the startup does not wake the worker")
	}
	wakeOnce(s)
	wantPath(t, k, "eth3", "table 100")
}

// VALIDATES: after a reload that ended with neither an undo nor a completion, the first tick once
// it is older than a reload can be follows a swapped card. It also looks at a held interface: the
// finding names where the interface is and the command that brings it back, and the hold ends
// with no commit.
// PREVENTS: a policy that stays on the old card until the next commit, with no word.
// MUTATION: settle without its end of an old reload turns both cases red.
func TestPolicyFollowsAfterAReloadThatDidNotEnd(t *testing.T) {
	t.Run("another card", func(t *testing.T) {
		k := newFakeKernel()
		s := newFakeState(k)
		devices := selected{"wan": "eth3"}
		s.resolve = devices.resolve
		s.beginReload()
		mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))
		devices["wan"] = "eth4"
		tickOnce(s)
		wantPath(t, k, "eth3", "table 100") // An undo can still come.

		s.reloadingSince = time.Now().Add(-longestReload)
		tickOnce(s)
		wantPath(t, k, "eth4", "table 100")
		wantPath(t, k, "eth3", ordinary)
	})
	t.Run("a held interface", func(t *testing.T) {
		f, s := moving(t, directions[0])
		mustDo(t, s.hold(moves("eth5")))
		f.k.put("eth5", redPlace)
		s.reloadingSince = time.Now().Add(-longestReload)
		tickOnce(s)
		wantPath(t, f.k, "eth5", dropped)
		wantHeld(t, s, "network instance red", "ip link set dev eth5 nomaster")
		f.k.put("eth5", place{})
		tickOnce(s)
		wantPath(t, f.k, "eth5", "table 100")
	})
}

// VALIDATES: a rebind that the firewall refuses is tried again at the next tick, and after a
// second refusal only a minute later or when the device changes again.
// PREVENTS: two writes of the firewall every 5 seconds for as long as it refuses.
// MUTATION: rebind without its test of waits turns the count of writes red. waits without
// DeepEqual turns "another device" red. waits without refusedRebindWait turns "a minute" red.
func TestRefusedRebindWaits(t *testing.T) {
	for _, test := range []struct {
		name, device string
		wait         bool
	}{{"another device", "eth5", false}, {"a minute", "eth4", true}} {
		t.Run(test.name, func(t *testing.T) {
			f := &scriptedFirewall{restoringFirewall: restoringFirewall{k: newFakeKernel()}}
			s := f.state()
			devices := selected{"wan": "eth3"}
			s.resolve = devices.resolve
			mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))

			devices["wan"] = "eth4"
			for range 2 {
				f.next = []string{"refuse"}
				tickOnce(s)
			}
			f.k.writes = nil
			for range 3 {
				tickOnce(s)
			}
			if len(f.k.writes) != 0 {
				t.Errorf("the kernel got %v while nothing changed", f.k.writes)
			}
			if found := s.checkLeftPolicy(); len(found) != 1 {
				t.Errorf("got findings %v, want the refusal", found)
			}

			devices["wan"] = test.device
			if test.wait {
				s.refused.last = time.Now().Add(-refusedRebindWait)
			}
			tickOnce(s)
			wantPath(t, f.k, test.device, "table 100")
		})
	}
}

// VALIDATES: the log says that the policies match the new device only when the kernel has the
// table, and not while a filter restore keeps it waiting.
// PREVENTS: a log that says a policy works on a card while the kernel still has the old table.
// MUTATION: rebind without its test of queued turns the first look at the log red.
func TestQueuedRebindClaimsNothing(t *testing.T) {
	const claim = "policy routes match the devices"
	var out bytes.Buffer
	before := logger()
	setLogger(slogutil.LoggerWithOutput("policy.routes", "info", &out))
	t.Cleanup(func() { setLogger(before) })
	f := &restoringFirewall{k: newFakeKernel()}
	s := f.state()
	devices := selected{"wan": "eth3"}
	s.resolve = devices.resolve
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))

	f.owned = true
	devices["wan"] = "eth4"
	tickOnce(s)
	wantPath(t, f.k, "eth3", "table 100")
	if strings.Contains(out.String(), claim) {
		t.Errorf("the table waits, and the log says %q", out.String())
	}
	f.owned = false
	tickOnce(s)
	wantPath(t, f.k, "eth4", "table 100")
	devices["wan"] = "eth5"
	tickOnce(s)
	if !strings.Contains(out.String(), claim) {
		t.Errorf("the kernel has the table, and the log says only %q", out.String())
	}
}

// VALIDATES: a tick that finds another device of a held member, in its network instance, ends
// the hold and writes the next-hop route that the kernel deleted with the old device.
// PREVENTS: a policy with no route to its next hop until the next event of an interface.
// MUTATION: rebind without writeLostRoutes turns the last path red.
func TestTickThatEndsAHoldWritesTheRoute(t *testing.T) {
	k := movingKernel(redPlace)
	s := newFakeState(k)
	devices := selected{"wan": "eth5"}
	s.resolve = devices.resolve
	policy := on(steering("p", "10.5.0.9"), "wan@red")
	policy.Rules[0].Action.Member = "wan"
	mustDo(t, s.apply(policyConfig{instances: tables(), policies: []PolicyRoute{policy}}))
	wantPath(t, k, "eth5", "via 10.5.0.9")

	devices["wan"] = "eth7" // It is in the default instance.
	k.routes = nil
	tickOnce(s)
	wantPath(t, k, "eth7", dropped)
	if len(k.routes) != 0 {
		t.Fatalf("a route over a held member: %v", k.routes)
	}
	devices["wan"] = "eth5"
	tickOnce(s)
	wantPath(t, k, "eth5", "via 10.5.0.9")
}

// VALIDATES: release fails while the device that moved is away, also when the policy names
// another interface that has the device now.
// PREVENTS: a rollback that is complete while the packets stay dropped.
// MUTATION: release that compares h.Name alone turns this red.
func TestReleaseLooksAtTheDeviceToo(t *testing.T) {
	k := movingKernel(place{})
	s := newFakeState(k)
	s.resolve = selected{"lan": "eth5"}.resolve
	mustDo(t, s.apply(policyConfig{instances: tables(), policies: []PolicyRoute{on(steering("p", 100), "lan")}}))
	mustDo(t, s.hold(movingInterfaces{{Name: "wan", Devices: []string{"eth5"}}}))
	wantPath(t, k, "eth5", dropped)
	if !slices.Contains(s.moved, "eth5") {
		t.Fatalf("the hold noted %v", s.moved)
	}

	k.put("eth5", redPlace)
	requireRefusal(t, s.release(), "interface lan", "not back")
	wantPath(t, k, "eth5", dropped)
	k.put("eth5", place{})
	tickOnce(s)
	wantPath(t, k, "eth5", "table 100")
}
