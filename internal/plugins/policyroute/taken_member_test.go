// Design: docs/architecture/policyroute/policy-routing.md -- a policy that takes the device of a member
// Related: device.go -- excludeMembers
// Related: placement.go -- takenMembers
// Related: device_test.go -- selected
// Related: hold_test.go -- movingKernel and path

package policyroute

import (
	"strings"
	"testing"
)

// takingMember is each way in which a policy of the default instance takes eth3, the device of
// wan in red, with what the refusal says.
var takingMember = []struct {
	name         string
	on           InterfaceSpec
	problem, fix string
}{
	{
		"a pattern", InterfaceSpec{Name: "eth", Wildcard: true},
		"policy route q rule r0: the interface pattern eth* matches eth3, the device of interface wan of network instance red",
		"delete policy route q interface eth*, then set policy route q interface wan",
	},
	{
		"the device", InterfaceSpec{Name: "eth3"},
		"policy route q rule r0: interface eth3 is the device of interface wan of network instance red",
		"delete policy route q interface eth3, then set policy route q interface wan",
	},
}

// takingConfig has a policy q on takes in front of the policy p, which sends wan to table.
func takingConfig(takes InterfaceSpec, table int) policyConfig {
	q := steering("q", 300)
	q.Interfaces = []InterfaceSpec{takes}
	return policyConfig{
		instances: tables(), members: map[string]string{"wan": redPlace.Instance},
		policies: []PolicyRoute{q, on(steering("p", table), "wan@red")},
	}
}

// VALIDATES: a commit whose policy takes the device that `mac match` gives a member is refused
// before the kernel gets anything, with the text of the verify and a fix that names the member.
// PREVENTS: a commit that is accepted and then drops the packets of the member for good.
// MUTATION: apply without its return of takenMembers turns both cases red.
func TestPolicyThatTakesAMemberIsRefusedAtTheInstall(t *testing.T) {
	for _, test := range takingMember {
		t.Run(test.name, func(t *testing.T) {
			k := movingKernel(place{})
			k.put("eth3", redPlace)
			s := newFakeState(k)
			s.resolve = selected{"wan": "eth3"}.resolve
			s.beginReload()
			requireRefusal(t, s.apply(takingConfig(test.on, 100)), test.problem, test.fix)
			if len(k.writes) != 0 {
				t.Errorf("the refused commit wrote %v", k.writes)
			}
		})
	}
}

// VALIDATES: when the card of a member comes after the install, the policy that takes it leaves
// its packets to the policy of the member, also while nobody can say which device the member
// has. Nothing is dropped. A finding names both, with a change of the policy as its fix. A later
// commit that keeps the policy passes, and so does the way back of a rejected one. The finding
// goes with the card.
// PREVENTS: a drop that never ends, and a fix that takes the card out of its network instance.
// MUTATION: bind without excludeMembers turns the first path of both cases red. outOfPlace
// without excluded turns it red too: eth3 is dropped. memberDevicesNow without the devices of the
// running configuration turns the path after the failed read red. apply without s.known turns the
// later commit red. setReloading that notes known at each call turns the way back red.
func TestPolicyLeavesOutAMemberWhoseCardComesLater(t *testing.T) {
	for _, test := range takingMember {
		t.Run(test.name, func(t *testing.T) {
			k := movingKernel(place{})
			s := newFakeState(k)
			devices := selected{"wan": ""}
			s.resolve = devices.resolve
			mustDo(t, s.apply(takingConfig(test.on, 100)))
			if found := s.checkMembers(); len(found) != 0 {
				t.Fatalf("findings with no card: %v", found)
			}
			others := k.path("eth6")

			devices["wan"] = "eth3"
			k.put("eth3", redPlace)
			wakeOnce(s)
			wantPath(t, k, "eth3", "table 100")
			wantPath(t, k, "eth6", others)
			if found := s.checkHeld(); len(found) != 0 || len(s.current.holds) != 0 {
				t.Errorf("held %v, findings %v, want neither", s.current.holds, found)
			}
			found := s.checkMembers()
			if len(found) != 1 {
				t.Fatalf("got findings %v, want one", found)
			}
			if found[0].Code != codePolicyRouteMember || found[0].Fix != test.fix {
				t.Errorf("got %s with the fix %q, want %q", found[0].Code, found[0].Fix, test.fix)
			}
			if !strings.Contains(found[0].Message, test.problem) || strings.Contains(found[0].Message, "nomaster") {
				t.Errorf("the finding is %q, want %q in it", found[0].Message, test.problem)
			}

			devices["wan"] = unknownDevice
			tickOnce(s)
			wantPath(t, k, "eth3", "table 100")
			devices["wan"] = "eth3"

			s.beginReload()
			mustDo(t, s.apply(takingConfig(test.on, 200)))
			s.endReload()
			wantPath(t, k, "eth3", "table 200")

			fixed := takingConfig(test.on, 100)
			fixed.policies = fixed.policies[1:]
			s.beginReload()
			mustDo(t, s.apply(fixed))
			s.beginReload() // The commit was rejected, and the next one goes back.
			mustDo(t, s.apply(takingConfig(test.on, 200)))
			s.endReload()
			wantPath(t, k, "eth3", "table 200")

			devices["wan"] = ""
			delete(k.where, "eth3")
			tickOnce(s)
			if found := s.checkMembers(); len(found) != 0 {
				t.Errorf("the finding stays: %v", found)
			}
		})
	}
}

// VALIDATES: the configuration of a delivery carries the network instance of each member.
// PREVENTS: an install that knows no member, and refuses and leaves out nothing.
// MUTATION: configWith without members turns this red.
func TestConfigKnowsItsMembers(t *testing.T) {
	config, err := configWith(nil, delivery(testInstances, testAddresses, `"eth0"`, `"table":"100","accept":""`))
	mustDo(t, err)
	if config.members["eth1"] != "red" || config.members["eth4"] != "blue" || len(config.members) != 4 {
		t.Errorf("got members %v", config.members)
	}
}
