// Design: docs/architecture/policyroute/policy-routing.md -- a policy matches the kernel device of its interface
// Related: device.go -- bindDevices and rebind
// Related: hold_test.go -- movingKernel, scriptedFirewall and path
// Related: installer_test.go -- fakeKernel

package policyroute

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
)

// selected answers for iface.ResolveDevice: the device of each interface with a selector, an
// empty one for a selector that no device fits, and unknownDevice for one that nobody can
// answer for. Any other name is its own device.
type selected map[string]string

const unknownDevice = "?"

func (d selected) resolve(name string) (string, error) {
	device, has := d[name]
	if !has {
		return name, nil
	}
	if device == "" {
		return "", fmt.Errorf("no device for %s: %w", name, iface.ErrInterfaceNotFound)
	}
	if device == unknownDevice {
		return "", errRefusedByTest
	}
	return device, nil
}

// cards is an interface backend that knows these devices. The resolver calls no other method.
type cards struct {
	iface.Backend
	devices []iface.InterfaceInfo
}

func (c *cards) ListInterfaces() ([]iface.InterfaceInfo, error) { return slices.Clone(c.devices), nil }

func (c *cards) GetLink(name string) (*iface.InterfaceInfo, error) {
	for _, device := range c.devices {
		if device.Name == name {
			return &device, nil
		}
	}
	return nil, iface.ErrInterfaceNotFound
}

func (c *cards) GetInterface(name string) (*iface.InterfaceInfo, error) { return c.GetLink(name) }
func (c *cards) Close() error                                           { return nil }

func (c *cards) add(name, mac string) {
	c.devices = append(c.devices, iface.InterfaceInfo{Name: name, OsName: name, Index: len(c.devices) + 1, MAC: mac})
}

var (
	cardsOnce     sync.Once
	errCards      error
	cardsOfTest   *cards
	cardsMAC      = "02:00:5e:00:53:01"
	cardsOtherMAC = "02:00:5e:00:53:02"
)

// useCards loads a backend with no device.
func useCards(t *testing.T) *cards {
	t.Helper()
	const name = "policyroute-device-test"
	cardsOnce.Do(func() {
		errCards = iface.RegisterBackend(name, func() (iface.Backend, error) { return cardsOfTest, nil })
	})
	mustDo(t, errCards)
	cardsOfTest = &cards{}
	mustDo(t, iface.LoadBackend(name))
	t.Cleanup(func() { _ = iface.CloseBackend() })
	return cardsOfTest
}

// VALIDATES: a policy on an interface with os-name, on a VLAN over one, and on one that `mac
// match` selects takes the packets of the kernel device, and none of a device that only has the
// name in the configuration. show answers the name in the configuration.
// PREVENTS: a rule for iifname "wan" in a kernel that has eth0 alone: the policy is accepted and
// matches nothing.
// MUTATION: ruleTerms with iface.Name in place of iface.device() turns every case red. apply
// without bind does too. bindDevice that writes the device to Name turns the check of show red.
func TestPolicyMatchesTheDeviceOfItsInterface(t *testing.T) {
	for _, test := range []struct {
		name, on, device string
		choose           func(t *testing.T, s *policyState)
	}{
		{"os-name", "wan", "eth0", func(t *testing.T, _ *policyState) {
			t.Helper()
			useCards(t).add("eth0", cardsMAC)
			t.Cleanup(iface.SetResolverMappingForConsumerTest(map[string]string{"wan": "eth0"}))
		}},
		{"mac match", "wan", "eth0", func(t *testing.T, _ *policyState) {
			t.Helper()
			host := useCards(t)
			host.add("wan", cardsOtherMAC)
			host.add("eth0", cardsMAC)
			t.Cleanup(iface.SetMACSelectorsForConsumerTest(map[string]string{"wan": cardsMAC}))
		}},
		{"a VLAN", "wan.100", "eth0.100", func(_ *testing.T, s *policyState) {
			s.resolve = selected{"wan": "eth0", "wan.100": "eth0.100"}.resolve
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			k := newFakeKernel()
			s := newFakeState(k)
			test.choose(t, s)
			mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), test.on)}, nil))
			wantPath(t, k, test.device, "table 100")
			wantPath(t, k, test.on, ordinary)
			if shown := fmt.Sprintf("%+v", formatPolicies(s.installedPolicies())); !strings.Contains(shown, "["+test.on+"]") {
				t.Errorf("show answers %s, want interface %s", shown, test.on)
			}
		})
	}
}

// VALIDATES: a policy on interfaces with no selector, on a pattern and on no interface gives the
// same ze_pr, rules and routes as before the device was looked up, and a pattern is never looked
// up.
// PREVENTS: an upgrade that changes the rules of a router whose names are those of the kernel.
// MUTATION: bindDevice that sets Device for every name turns the comparison of the policies red.
// Without its test of Wildcard it asks for "ppp" and turns this red.
func TestPolicyOfAPlainNameStaysAsItWas(t *testing.T) {
	pattern := steering("sessions", 200)
	pattern.Interfaces = []InterfaceSpec{{Name: "ppp", Wildcard: true}}
	everything := steering("all", 300)
	everything.Interfaces = nil
	policies := []PolicyRoute{on(steering("p", 100, "192.0.2.1"), "eth0", "eth1@red"), pattern, everything}

	bound := bindDevices(policies, nil, func(name string) (string, error) {
		if name == "ppp" {
			t.Error("a pattern was looked up")
		}
		return name, nil
	})
	if !reflect.DeepEqual(bound, policies) {
		t.Errorf("the policies became %+v, want %+v", bound, policies)
	}
	if got, want := mustTranslate(t, bound...), mustTranslate(t, policies...); !reflect.DeepEqual(got, want) {
		t.Errorf("the translation became %+v, want %+v", got, want)
	}
	first := policyTerms(t, mustTranslate(t, bound...).Tables[0])[0]
	if want := (firewall.MatchInputInterface{Name: "eth0"}); first.Matches[0] != want {
		t.Errorf("the first rule matches %+v, want %+v", first.Matches[0], want)
	}
}

// VALIDATES: a policy whose interface has no device takes no packet, not even of a device that
// has the name of the interface. The next tick, event or end of a reload after a card comes
// makes it work, in one update of ze_pr with the same routing rules. It goes when the card goes,
// and works on the next card. A look that finds no change writes nothing.
// PREVENTS: a policy that needs a commit after a card is plugged in, a rule with no interface
// match, which takes the packets of every interface, and a firewall reload every 5 seconds.
// MUTATION: ruleTerms that matches the name of an interface with no device turns "wan" red. One
// that answers a term with no interface match there turns every device red. settle, repair or endReload without rebind turns its
// own case red. rebind without the comparison turns the last count red.
func TestPolicyFollowsItsInterfaceToAnotherDevice(t *testing.T) {
	for name, look := range map[string]func(*policyState){
		"a tick":              tickOnce,
		"an event":            wakeOnce,
		"the end of a reload": func(s *policyState) { s.beginReload(); s.endReload() },
	} {
		t.Run(name, func(t *testing.T) {
			k := newFakeKernel()
			s := newFakeState(k)
			devices := selected{"wan": ""}
			s.resolve = devices.resolve
			mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))
			nobody := func(when string) {
				t.Helper()
				for _, device := range []string{"wan", "eth3", "eth4", "eth6"} {
					if got := k.path(device); got != ordinary {
						t.Fatalf("%s %s goes %s, want the ordinary routes", when, device, got)
					}
				}
			}
			nobody("with no card")
			rules := slices.Clone(k.rules)

			for _, device := range []string{"eth3", "", "eth4"} {
				devices["wan"] = device
				k.writes = nil
				look(s)
				if device == "" {
					nobody("with the card gone")
				} else {
					wantPath(t, k, device, "table 100")
					wantPath(t, k, "eth6", ordinary)
				}
				if !slices.Equal(k.writes, []string{"ze_pr"}) || !slices.Equal(k.rules, rules) {
					t.Errorf("with device %q the kernel got %v, want one update of ze_pr", device, k.writes)
				}
				k.writes = nil
				look(s)
				tickOnce(s)
				if len(k.writes) != 0 {
					t.Errorf("with device %q still the same, the kernel got %v", device, k.writes)
				}
			}
			wantPath(t, k, "eth3", ordinary)
		})
	}
}

// VALIDATES: a card that is plugged in, one that is taken out and one that comes up each wake the
// worker, which writes the new device to ze_pr once.
// PREVENTS: a rule for eth0 that stays while another card takes that name.
// MUTATION: repairEvents without EventCreated or EventDown turns this red. repair without rebind
// turns every write red.
func TestPolicyLooksAtItsDeviceWhenACardComesOrGoes(t *testing.T) {
	for _, event := range []string{"created", "down", "up"} {
		if !slices.Contains(repairEvents, event) {
			t.Errorf("no look follows the event %s", event)
		}
	}

	k := newFakeKernel()
	s := newFakeState(k)
	devices := selected{"wan": "eth1"}
	s.resolve = devices.resolve
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))
	// The test is the worker, so it knows when a look has ended.
	s.worker.Do(func() { s.wake = make(chan struct{}, 1) })
	bus := &handlerBus{handlers: make(map[string]func(any))}
	defer startRepairWorker(s, bus)()
	for event, device := range map[string]string{"created": "eth2", "down": "eth3", "up": "eth4"} {
		handler := bus.handlers[event]
		if handler == nil {
			t.Fatalf("nobody listens for %s", event)
		}
		devices["wan"] = device
		k.writes = nil
		handler(`{"name":"` + device + `","index":7}`)
		select {
		case <-s.wake:
		default:
			t.Fatalf("%s does not wake the worker", event)
		}
		wake := make(chan struct{}, 1)
		wake <- struct{}{}
		close(wake)
		s.repairOn(wake, nil)
		wantPath(t, k, device, "table 100")
		if !slices.Equal(k.writes, []string{"ze_pr"}) {
			t.Errorf("after %s the kernel got %v, want one update of ze_pr", event, k.writes)
		}
	}
}

// VALIDATES: when nobody can say which device an interface has, a running policy keeps the one it
// has, at a look and at a commit, and a new policy takes nothing.
// PREVENTS: a failed read of the interfaces that takes a working policy out.
// MUTATION: bindDevice without its search in installed turns eth3 red. Without its test for
// iface.ErrInterfaceNotFound it turns TestPolicyFollowsItsInterfaceToAnotherDevice red.
func TestPolicyKeepsItsDeviceWhileNobodyKnows(t *testing.T) {
	k := newFakeKernel()
	s := newFakeState(k)
	devices := selected{"wan": "eth3", "lan": unknownDevice}
	s.resolve = devices.resolve
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))

	devices["wan"] = unknownDevice
	tickOnce(s)
	wantPath(t, k, "eth3", "table 100")
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 200), "wan"), on(steering("q", 300), "lan")}, nil))
	wantPath(t, k, "eth3", "table 200")
	wantPath(t, k, "lan", ordinary)
}

// VALIDATES: a device that comes during a reload waits for its end, because an undo can still
// come, and one whose table the firewall refuses is reported and tried again at the next tick.
// PREVENTS: a look in the middle of a commit that installs the old policies over the new ones,
// and a policy that stays on the old device with no word.
// MUTATION: rebind without its test of reloading turns the first path red. rebind that keeps no
// deviceFailure turns the finding red.
func TestPolicyDeviceChangeWaitsAndIsTriedAgain(t *testing.T) {
	f := &scriptedFirewall{restoringFirewall: restoringFirewall{k: newFakeKernel()}}
	s := f.state()
	devices := selected{"wan": "eth3"}
	s.resolve = devices.resolve
	mustDo(t, s.install([]PolicyRoute{on(steering("p", 100), "wan")}, nil))

	s.beginReload()
	devices["wan"] = "eth4"
	tickOnce(s)
	wantPath(t, f.k, "eth3", "table 100")

	f.next = []string{"refuse"}
	s.endReload()
	wantPath(t, f.k, "eth3", "table 100")
	found := s.checkLeftPolicy()
	if len(found) != 1 || !strings.Contains(found[0].Message, errRefusedByTest.Error()) {
		t.Fatalf("got findings %v, want one with the reason", found)
	}
	tickOnce(s)
	wantPath(t, f.k, "eth4", "table 100")
	wantPath(t, f.k, "eth3", ordinary)
	if found := s.checkLeftPolicy(); len(found) != 0 {
		t.Errorf("the finding stays: %v", found)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- the hold of an interface whose device has another
// name drops the packets on the device that its policy matches, whether the commit names that
// device or `mac match` hides it, and also when the kernel does not say where the interfaces
// are. A policy on a device that has the name of the held interface keeps its packets.
// PREVENTS: a hold on the name while the policy steers the device, by the routes of the wrong
// network instance.
// MUTATION: asked without the devices of the installed policies turns "mac match" red. allHeld
// without Device turns "the kernel is silent" red. matchedBy that compares h.Name turns "another
// device has the name" red. moveToDevices without toHold turns the last case red.
func TestHoldDropsOnTheDeviceThatThePolicyMatches(t *testing.T) {
	setup := func(t *testing.T) (*fakeKernel, *policyState) {
		t.Helper()
		k := movingKernel(place{})
		k.put("lan0", place{})
		s := newFakeState(k)
		s.resolve = selected{"wan": "eth5"}.resolve
		mustDo(t, s.apply(policyConfig{instances: tables(), policies: []PolicyRoute{
			on(steering("p", 100), "wan"), on(steering("q", 300), "lan0"),
		}}))
		wantPath(t, k, "eth5", "table 100")
		return k, s
	}
	for name, devices := range map[string][]string{"os-name": {"eth5"}, "mac match": nil} {
		t.Run(name, func(t *testing.T) {
			k, s := setup(t)
			mustDo(t, s.hold(movingInterfaces{{Name: "wan", Devices: devices}}))
			wantPath(t, k, "eth5", dropped)
			wantPath(t, k, "lan0", "table 300")

			k.put("eth5", redPlace)
			requireRefusal(t, s.release(), "wan", "not back")
			wantPath(t, k, "eth5", dropped)
			k.put("eth5", place{})
			tickOnce(s)
			wantPath(t, k, "eth5", "table 100")
		})
	}
	t.Run("the kernel is silent", func(t *testing.T) {
		k, s := setup(t)
		k.whereErr = errRefusedByTest
		mustDo(t, s.apply(policyConfig{instances: tables(), policies: []PolicyRoute{on(steering("p", 200), "wan")}}))
		wantPath(t, k, "eth5", dropped)
		k.whereErr = nil
		tickOnce(s)
		wantPath(t, k, "eth5", "table 200")
	})
	t.Run("another device has the name", func(t *testing.T) {
		held := heldInterface{Name: "wan", Device: "eth5"}
		if _, takes := held.matchedBy(firewall.MatchInputInterface{Name: "wan"}); takes {
			t.Error("the hold of wan on eth5 drops the packets of a device called wan")
		}
	})
	t.Run("the card arrives in another instance", func(t *testing.T) {
		k, s := setup(t)
		s.resolve = selected{"wan": "eth7"}.resolve
		k.put("eth7", redPlace)
		tickOnce(s)
		wantPath(t, k, "eth7", dropped)
		wantPath(t, k, "eth5", ordinary)
		k.put("eth7", place{})
		tickOnce(s)
		wantPath(t, k, "eth7", "table 100")
	})
}

// VALIDATES: bindDevices leaves the policies it gets as they are.
// PREVENTS: an undo that installs the devices of the configuration it undoes.
// MUTATION: bindDevices without the clone of Interfaces turns this red.
func TestBindDevicesChangesNoPolicyInPlace(t *testing.T) {
	policies := []PolicyRoute{on(steering("p", 100), "wan")}
	bound := bindDevices(policies, nil, selected{"wan": "eth0"}.resolve)
	if spec := policies[0].Interfaces[0]; spec != (InterfaceSpec{Name: "wan"}) {
		t.Errorf("the policy became %+v", spec)
	}
	if got := bound[0].Interfaces[0].device(); got != "eth0" {
		t.Errorf("the bound policy is on %s, want eth0", got)
	}
}
