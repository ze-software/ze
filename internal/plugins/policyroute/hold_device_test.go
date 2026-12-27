// Design: docs/architecture/policyroute/policy-routing.md -- a move whose device has another name, and a reload that ends badly
// Related: operation.go -- changingInterface and deviceOf
// Related: hold_state.go -- hold, retryHold and release
// Related: operation_test.go -- request, runMove and movePlan
// Related: hold_test.go -- moving, which checks every write of the kernel

package policyroute

import (
	"reflect"
	"slices"
	"testing"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/iface"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- a commit that moves an interface whose
// device has another name is planned when a policy of either side takes that device, by its
// name or by a pattern, and the hold names the devices of both sides. A device that
// `mac match` selects can be any, so such a move is planned when a policy steers at all. The
// plan is the same whatever device the running selectors give the name.
// PREVENTS: a policy on eth0 that steers by the routes of the default instance while eth0
// joins red under the name wan, and two passes of the planner with two plans.
// MUTATION: deviceOf that answers name turns every case with os-name red. Without the end of
// the VLAN it turns "a VLAN" red. steered without AnyDevice turns "by mac match" red. steered
// that asks iface.ResolveDevice as well turns "no policy takes it" red.
func TestPolicyOperationsKnowTheDevice(t *testing.T) {
	const (
		noPolicy = `{}`
		table    = `"table":"100","accept":""`
	)
	red := func(member string) string {
		return `{"network":{"instance":{"red":{"table":"1001","interface":["` + member + `"]}}}}`
	}
	wan := func(selector string) string {
		return `{"interface":{"backend":"test","ethernet":{"wan":{` + selector + `}}}}`
	}
	for _, test := range []struct {
		name          string
		before, after configSide
		member        string // Empty when the commit has no operation.
		devices       []string
	}{
		{
			"by its name", configSide{noInstance, `{}`, routePolicy(`["eth0"]`, table)},
			configSide{red("wan"), wan(`"os-name":"eth0"`), routePolicy(`["wan"]`, table)}, "wan", []string{"wan", "eth0"},
		},
		{
			"by a pattern", configSide{noInstance, `{}`, routePolicy(`["eth*"]`, table)},
			configSide{red("wan"), wan(`"os-name":"eth0"`), noPolicy}, "wan", []string{"wan", "eth0"},
		},
		{
			"another device as it leaves", configSide{red("wan"), wan(`"os-name":"eth0"`), noPolicy},
			configSide{noInstance, wan(`"os-name":"eth1"`), routePolicy(`["eth1"]`, table)}, "wan", []string{"eth0", "eth1"},
		},
		{
			"a VLAN", configSide{noInstance, `{}`, routePolicy(`["eth0.100"]`, table)},
			configSide{red("wan.100"), wan(`"os-name":"eth0"`), noPolicy}, "wan.100", []string{"wan.100", "eth0.100"},
		},
		{
			"by mac match", configSide{noInstance, `{}`, routePolicy(`["eth*"]`, table)},
			configSide{red("wan"), wan(`"mac":{"match":"02:00:00:00:00:01"}`), noPolicy}, "wan", []string{"wan"},
		},
		{
			"no policy takes it", configSide{noInstance, `{}`, routePolicy(`["eth7"]`, table)},
			configSide{red("wan"), wan(`"os-name":"eth0"`), routePolicy(`["eth7"]`, table)}, "", nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ops := policyOperationsOf(t, test.before, test.after)
			t.Cleanup(iface.SetResolverMappingForConsumerTest(map[string]string{"wan": "eth7"}))
			if again := policyOperationsOf(t, test.before, test.after); !reflect.DeepEqual(ops, again) {
				t.Errorf("with another running device the plan is %v, and was %v", again, ops)
			}
			if test.member == "" {
				if len(ops) != 0 {
					t.Fatalf("got operations %v, want none", ops)
				}
				return
			}
			if len(ops) != 2 {
				t.Fatalf("got %d operations, want the hold and the install", len(ops))
			}
			held, err := interfacesToHold(&ops[0])
			mustDo(t, err)
			if want := (movingInterfaces{{Name: test.member, Devices: test.devices}}); !reflect.DeepEqual(held, want) {
				t.Errorf("the hold is for %v, want %v", held, want)
			}
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- a hold for an interface drops the packets of
// each device it was given, for a policy on the name of the device and for one on a pattern,
// and of no other device. release fails while the device is away, and a later look gives the
// packets back.
// PREVENTS: a hold that looks for the name of the configuration alone, and a rollback that is
// complete while the interface is not back.
// MUTATION: candidateHolds without m.Devices turns both cases red, and so does hold without
// h.Device in begun.
func TestHoldDropsOnTheDeviceOfAnotherName(t *testing.T) {
	for name, spec := range map[string]InterfaceSpec{
		"by its name":  {Name: "eth5"},
		"by a pattern": {Name: "eth", Wildcard: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := movingKernel(place{})
			s := newFakeState(k)
			policy := steering("p", 100)
			policy.Interfaces = []InterfaceSpec{spec}
			mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{policy}}))
			other := k.path("eth6")

			mustDo(t, s.hold(movingInterfaces{{Name: "wan", Devices: []string{"wan", "eth5"}}}))
			wantPath(t, k, "eth5", dropped)
			wantPath(t, k, "eth6", other)

			k.put("eth5", redPlace)
			requireRefusal(t, s.release(), "eth5", "not back")
			wantPath(t, k, "eth5", dropped)
			k.put("eth5", place{})
			tickOnce(s)
			wantPath(t, k, "eth5", "table 100")
		})
	}
}

// VALIDATES: a policy of the default instance that takes the device of a member, by a pattern
// or by its name, is refused at the verify, and the fix names the member.
// PREVENTS: a commit that is accepted and then drops the packets of that interface for good.
// MUTATION: placePolicies without memberDevices turns every refusal red.
func TestPolicyOnTheDeviceOfAMemberRefused(t *testing.T) {
	const (
		instances = `{"network":{"instance":{"red":{"table":"1001","interface":["wan","wan.100"]}}}}`
		addresses = `{"interface":{"ethernet":{"wan":{"os-name":"eth0","unit":{"0":{"ipv4":{"address":["10.0.0.1/24"]}}}}}}}`
		table     = `"table":"100","accept":""`
	)
	for _, test := range []struct{ name, interfaces, then, problem, fix string }{
		{
			"a pattern", `"eth*"`, table, "the interface pattern eth* matches eth0, the device of interface wan of network instance red",
			"delete policy route cust interface eth*, then set policy route cust interface wan",
		},
		{
			"a pattern and a next hop", `"eth*"`, `"next-hop":"10.0.0.9","accept":""`, "eth0, the device of interface wan",
			"delete policy route cust interface eth*, then set policy route cust interface wan",
		},
		{
			"the device", `"eth0"`, table, "interface eth0 is the device of interface wan of network instance red",
			"delete policy route cust interface eth0, then set policy route cust interface wan",
		},
		{
			"the device of a VLAN", `"eth0.100"`, table, "interface eth0.100 is the device of interface wan.100",
			"delete policy route cust interface eth0.100, then set policy route cust interface wan.100",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := verifyPolicyConfig(delivery(instances, addresses, test.interfaces, test.then))
			requireRefusal(t, err, "policy route cust rule web", test.problem, test.fix)
		})
	}
	for _, interfaces := range []string{`"wan"`, `"eth9"`, `"ppp*"`} {
		if err := verifyPolicyConfig(delivery(instances, addresses, interfaces, table)); err != nil {
			t.Errorf("%s is refused: %v", interfaces, err)
		}
	}
}

// VALIDATES: a commit that starts while an undo is owed goes back, when it is refused in its
// turn, to the running configuration and not to the one the earlier commit was refused with.
// PREVENTS: a rollback that installs a policy which no accepted commit has.
// MUTATION: snapshot answering current turns this red: eth5 stays dropped.
func TestSnapshotWhileAnUndoIsOwed(t *testing.T) {
	f, s := moving(t, directions[0])
	mustDo(t, s.hold(moves("eth5")))
	running := s.snapshot()
	f.k.put("eth5", redPlace)
	mustDo(t, s.apply(moveConfig(redPlace, 200)))
	f.k.heldErr = errRefusedByTest
	if err := s.undo(running); err == nil {
		t.Fatal("the undo found a kernel that answers")
	}
	f.k.put("eth5", place{})

	s.beginReload()
	old := s.snapshot()
	f.k.heldErr = nil
	mustDo(t, s.apply(moveConfig(place{}, 100)))
	mustDo(t, s.undo(old))
	mustDo(t, s.release()) // old has the hold of the first reload.
	wantPath(t, f.k, "eth5", "table 100")
}

// VALIDATES: when the run of the plugin ends after the install and the firewall refuses the
// hold, a finding names the interface, the policy and the reason at once, and each tick tries
// again, also after a refusal that left the table uncertain. The hold ends the finding.
// PREVENTS: a policy that steers by the wrong routes until the next commit, with no word.
// MUTATION: settle without retryHold turns the drop red. retryHold without finish leaves the
// table unsettled. checkHeld without checkNotHeld turns both findings red.
func TestRefusedHoldAtTheEndOfARunIsTriedAgain(t *testing.T) {
	f, s := moving(t, directions[0])
	mustDo(t, s.hold(moves("eth5")))
	f.k.put("eth5", redPlace)
	mustDo(t, s.apply(moveConfig(redPlace, 200)))

	f.next = []string{"refuse"}
	s.runEnded()
	wantPath(t, f.k, "eth5", "table 200")
	wantHeld(t, s, errRefusedByTest.Error(), "delete policy route p")

	f.next = []string{"refuse", "refuse"} // The old table is not put back either.
	tickOnce(s)
	wantHeld(t, s, errRefusedByTest.Error(), "delete policy route p")

	tickOnce(s)
	wantPath(t, f.k, "eth5", dropped)
	if s.unsettled != nil {
		t.Errorf("still unsettled: %v", s.unsettled)
	}
	if found := s.checkHeld(); found != nil {
		t.Errorf("the finding stays: %v", found)
	}
}

// VALIDATES: the interfaces of a reload that ended with neither release nor a completion are
// not those of the next one, whether that one applies a section or starts with a hold.
// PREVENTS: a drop for an interface that the running commit does not move, and a rollback that
// is reported as incomplete because of an interface of an earlier commit.
// MUTATION: beginReload without forgetMoves turns "a section" red, and hold without it turns
// "a hold" red.
func TestNextReloadForgetsTheMovesOfALostOne(t *testing.T) {
	t.Run("a section", func(t *testing.T) {
		f, s := moving(t, directions[0])
		mustDo(t, s.hold(moves("eth5")))

		s.beginReload()
		mustDo(t, s.apply(moveConfig(place{}, 100)))
		s.runEnded()
		wantPath(t, f.k, "eth5", "table 100")
	})
	t.Run("a hold", func(t *testing.T) {
		f, s := moving(t, directions[0])
		mustDo(t, s.hold(moves("eth5")))
		f.k.put("eth5", redPlace)

		f.k.check = nil // It wants eth6 to keep its policy, and this reload moves eth6.
		mustDo(t, s.hold(moves("eth6")))
		wantPath(t, f.k, "eth6", dropped)
		mustDo(t, s.release())
		wantPath(t, f.k, "eth6", "table 300")
		wantPath(t, f.k, "eth5", dropped) // It is still away.
	})
}

// VALIDATES: spec-vrf-3-linux-instances AC-35 -- a commit whose every operation succeeded is
// rejected later in the reload. The undo of each operation, in the reverse order, gives the old
// policy back with the interface, and the completion finds nothing to end.
// PREVENTS: an undo that is dropped once the operations of a commit are applied.
// MUTATION: apply of policyOperations that keeps no journal turns the first undo red. rollback
// that forgets the other operations of the transaction turns the second red.
func TestCommitRejectedAfterItsSuccess(t *testing.T) {
	f, s := moving(t, directions[0])
	operations, _, err := runMove(t, f, s, "", nil, nil)
	mustDo(t, err)
	wantPath(t, f.k, "eth5", "table 200")

	plan := movePlan(t)
	undo := func(label sdk.ConfigOperationType) {
		t.Helper()
		at := slices.IndexFunc(plan, func(op tx.ConfigOperation) bool { return op.Type == label })
		if at < 0 {
			t.Fatalf("the plan has no %s", label)
		}
		mustDo(t, operations.rollback("tx", plan[at:at+1]))
	}
	undo(operationInstallPolicy)
	wantPath(t, f.k, "eth5", dropped)
	f.k.put("eth5", place{})
	undo(operationHoldPolicy)
	wantPath(t, f.k, "eth5", "table 100")

	operations.complete("tx")
	s.endReload()
	wantPath(t, f.k, "eth5", "table 100")
	if found := s.checkHeld(); found != nil || len(s.current.holds) != 0 {
		t.Errorf("after the rejection: held %v, findings %v", s.current.holds, found)
	}
}
