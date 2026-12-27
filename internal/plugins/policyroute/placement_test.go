// Design: docs/architecture/policyroute/policy-routing.md -- the network instance of a policy, and the member that leads to its next hop
// Related: placement.go -- placePolicies

package policyroute

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// eth1, eth2 and eth3 are in red, eth4 in blue, eth0 in the default instance.
	testInstances = `{"network":{"instance":{"red":{"table":"1001","interface":["eth1","eth2","eth3"]},` +
		`"blue":{"table":"1002","interface":["eth4"]}}}}`
	testAddresses = `{"interface":{"ethernet":{` +
		`"eth0":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24","10.0.0.4/24"]}}}},` +
		`"eth1":{"unit":{"0":{"ipv4":{"address":["10.0.0.1/16"]}}}},` +
		`"eth2":{"unit":{"0":{"ipv4":{"address":["10.0.0.2/24","172.16.0.2/24"]}}}},` +
		`"eth3":{"unit":{"0":{"ipv4":{"address":["10.0.0.3/24"]}}}},` +
		`"eth4":{"unit":{"0":{"ipv4":{"address":["10.0.0.5/24"]}}}}}}}`
)

// delivery answers the sections of a configuration with one policy named cust. interfaces
// and then are JSON.
func delivery(instances, addresses, interfaces, then string) []sdk.ConfigSection {
	policy := `{"policy":{"route":{"cust":{"interface":` + interfaces +
		`,"rule":{"web":{"when":{"protocol":"tcp"},"then":{` + then + `}}}}}}}`
	return []sdk.ConfigSection{
		{Root: configRoot, Data: policy},
		{Root: "network", Data: instances},
		{Root: "interface", Data: addresses},
	}
}

// VALIDATES: the next hop of an instance is reached by the member with the longest prefix
// that holds it, and the first name of equal ones; one next hop in red, in blue and in the
// default instance has three tables and counts as three; another member is a change.
// PREVENTS: a packet of red that leaves by the same prefix of another instance.
func TestPolicyNextHopMember(t *testing.T) {
	place := func(interfaces, hop, addresses string) []PolicyRoute {
		t.Helper()
		policies, err := verifyPolicySections(delivery(testInstances, addresses, interfaces, `"next-hop":"`+hop+`","accept":""`))
		if err != nil {
			t.Fatal(err)
		}
		return policies
	}
	for hop, want := range map[string]string{
		"10.0.0.9":   "eth2", // eth1 has a shorter prefix, and eth3 a later name.
		"10.0.9.9":   "eth1",
		"172.16.0.9": "eth2",
	} {
		if got := place(`"eth1"`, hop, testAddresses)[0].Rules[0].Action.Member; got != want {
			t.Errorf("the member to %s is %q, want %q", hop, got, want)
		}
	}

	red := place(`"eth1"`, "10.0.0.9", testAddresses)
	blue := place(`"eth4"`, "10.0.0.9", testAddresses)
	outside := place(`"eth0"`, "10.0.0.9", testAddresses)
	if got := outside[0].Rules[0].Action.Member; got != "" {
		t.Errorf("the default instance names the interface %q, want none", got)
	}
	result, err := newAllocator().translate(slices.Concat(red, blue, outside))
	if err != nil {
		t.Fatal(err)
	}
	tables := make(map[uint32]bool)
	var members []string
	for _, route := range result.AutoRoutes {
		tables[route.Table] = true
		members = append(members, route.Member)
	}
	if len(tables) != 3 || !slices.Equal(members, []string{"eth2", "eth4", ""}) {
		t.Errorf("routes = %+v, want one table each for eth2, eth4 and the default instance", result.AutoRoutes)
	}

	moved := place(`"eth1"`, "10.0.0.9", strings.Replace(testAddresses, `"10.0.0.2/24",`, "", 1))
	if got := moved[0].Rules[0].Action.Member; got != "eth3" {
		t.Fatalf("without the prefix of eth2 the member is %q, want eth3", got)
	}
	if policiesUnchanged(result, red, moved) {
		t.Error("a policy whose next hop has another member counts as unchanged")
	}

	inRed, inBlue := on(manyHops(1, 251), "eth1@red"), on(manyHops(1, 250), "eth4@blue")
	for i := range inRed.Rules {
		inRed.Rules[i].Action.Member = "eth1"
	}
	for i := range inBlue.Rules {
		inBlue.Rules[i].Action.Member = "eth4"
	}
	_, err = newAllocator().translate([]PolicyRoute{inRed, inBlue})
	requireRefusal(t, err, "policy routing needs 501 different next hops, and the limit is 500")
	inRed.Rules = inRed.Rules[:250]
	if _, err := newAllocator().translate([]PolicyRoute{inRed, inBlue}); err != nil {
		t.Errorf("250 next hops in each of two instances: %v", err)
	}
}

// VALIDATES: each policy that would send packets out of their instance is refused with the
// policy, the rule, what is wrong and the fix; the case beside it is accepted, and so is
// each of them on a router with no member.
// PREVENTS: a commit that is accepted and steers a packet into another instance.
func TestPolicyNextHopRefused(t *testing.T) {
	const none = `{"network":{}}`
	hop := func(address string) string { return `"next-hop":"` + address + `","accept":""` }
	const table = `"table":"100","accept":""`
	for _, test := range []struct {
		name, interfaces, then string
		refusal                []string // Empty when the policy is accepted.
	}{
		{"no prefix of a member", `"eth1"`, hop("203.0.113.1"), []string{"203.0.113.1", "no IPv4 prefix", "red"}},
		{"only a prefix of another instance", `"eth4"`, hop("172.16.0.9"), []string{"172.16.0.9", "blue"}},
		{"the address of a member", `"eth1"`, hop("10.0.0.2"), []string{"10.0.0.2", "address of interface eth2"}},
		{"two instances", `["eth1","eth4"]`, hop("10.0.0.9"), []string{"eth1", "eth4", "delete policy route cust interface eth4"}},
		{"a member and the default instance", `["eth0","eth1"]`, hop("10.0.0.9"), []string{"eth0", "eth1", "default network instance"}},
		{"no interface, a next hop", `[]`, hop("192.0.2.9"), []string{"names no interface", "set policy route cust interface"}},
		{"no interface, a table", `[]`, table, []string{"names no interface", "set policy route cust interface"}},
		{"a pattern of a member", `"eth*"`, table, []string{"eth*", "eth1", "red"}},
		{"a pattern of an instance device", `"bl*"`, table, []string{"bl*", "device of network instance blue"}},
		{"the default instance by a member", `"eth0"`, hop("172.16.0.9"), []string{"172.16.0.9", "eth2", "red"}},

		{"two members of one instance", `["eth1","eth2"]`, hop("10.0.0.9"), nil},
		{"two instances and a table", `["eth0","eth1","eth4"]`, table, nil},
		{"no interface and a drop", `[]`, `"drop":""`, nil},
		{"a pattern and an MSS", `"eth*"`, `"tcp-mss":"1400","continue":""`, nil},
		{"a pattern of no member", `"ppp*"`, table, nil},
		{"the default instance", `"eth0"`, hop("192.0.2.9"), nil},
		{"the default instance and no prefix", `"eth0"`, hop("203.0.113.1"), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			sections := delivery(testInstances, testAddresses, test.interfaces, test.then)
			err := verifyPolicyConfig(sections)
			if test.refusal == nil {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			requireRefusal(t, err, append(test.refusal, "policy route cust rule web", "fix: ")...)
			if _, err := parsePolicySections(sections); err == nil {
				t.Error("a start accepts it")
			}
			if err := verifyPolicyConfig(delivery(none, testAddresses, test.interfaces, test.then)); err != nil {
				t.Errorf("refused on a router with no member: %v", err)
			}
		})
	}
}

// VALIDATES: the fix of a refused pattern, of a missing interface and of a policy on the
// device of an instance, applied to the policy as it is written, gives a policy that is
// accepted. A policy that names the device is refused like a pattern that matches it.
// PREVENTS: a fix that leaves the refused pattern in the policy, one with a word to fill in,
// and a policy on the device that takes the packets of every member.
func TestPolicyInterfaceFixIsAccepted(t *testing.T) {
	const table, hop = `"table":"100","accept":""`, `"next-hop":"10.0.0.9","accept":""`
	for _, test := range []struct {
		name       string
		interfaces []string
		then, fix  string
	}{
		{"a pattern", []string{"eth*"}, table, "delete policy route cust interface eth*, then set policy route cust interface eth1"},
		{"a pattern and a next hop", []string{"eth*"}, `"next-hop":"172.16.0.9","accept":""`, "delete policy route cust interface eth*, then set policy route cust interface eth2"},
		{"a pattern of a device", []string{"bl*"}, hop, "delete policy route cust interface bl*, then set policy route cust interface eth4"},
		{"no interface", nil, `"next-hop":"192.0.2.9","accept":""`, "set policy route cust interface eth0"},
		{"a device", []string{"eth1", "red"}, table, "delete policy route cust interface red"},
	} {
		t.Run(test.name, func(t *testing.T) {
			verify := func(interfaces []string) error {
				quoted := make([]string, len(interfaces))
				for i, name := range interfaces {
					quoted[i] = `"` + name + `"`
				}
				return verifyPolicyConfig(delivery(testInstances, testAddresses, "["+strings.Join(quoted, ",")+"]", test.then))
			}
			err := verify(test.interfaces)
			requireRefusal(t, err, "policy route cust rule web")
			_, fix, _ := strings.Cut(err.Error(), "fix: ")
			fix = strings.TrimSpace(fix)
			if fix != test.fix {
				t.Fatalf("fix = %q, want %q", fix, test.fix)
			}
			interfaces := slices.Clone(test.interfaces)
			for command := range strings.SplitSeq(fix, ", then ") {
				verb, name, found := strings.Cut(command, " policy route cust interface ")
				if !found {
					t.Fatalf("%q is no command on the interfaces of the policy", command)
				}
				switch verb {
				case "delete":
					if !slices.Contains(interfaces, name) {
						t.Fatalf("%q deletes an interface the policy does not have", command)
					}
					interfaces = slices.DeleteFunc(interfaces, func(held string) bool { return held == name })
				case "set":
					interfaces = append(interfaces, name)
				default:
					t.Fatalf("unknown command %q", command)
				}
			}
			if err := verify(interfaces); err != nil {
				t.Errorf("after the fix the interfaces %v are refused: %v", interfaces, err)
			}
		})
	}
}

// VALIDATES: a member that is down, or not in its instance, makes its next hop owed; an
// address of the default instance or of another member does not count; its event writes the
// route with the name of the member.
// PREVENTS: a commit that fails because the same prefix is up in another instance.
func TestPolicyMemberNextHopIsOwed(t *testing.T) {
	sections := delivery(testInstances, testAddresses, `"eth1"`, `"next-hop":"10.0.0.9","accept":""`)
	policies, err := parsePolicySections(sections)
	if err != nil {
		t.Fatal(err)
	}
	configured, err := configuredAddresses(sections)
	if err != nil {
		t.Fatal(err)
	}
	k := newFakeKernel()
	s := newFakeState(k)
	if err := s.install(policies, configured); err != nil {
		t.Fatalf("a next hop behind a member that is down: %v", err)
	}
	found := s.checkNextHopRoutes()
	if len(found) != 1 || !strings.Contains(found[0].Message, "eth2") {
		t.Fatalf("findings = %+v, want one that names eth2", found)
	}
	k.reachable[netip.MustParseAddr("10.0.0.9")] = true
	s.repair()
	if len(k.routes) != 1 || k.routes[0].Member != "eth2" {
		t.Errorf("routes = %+v, want one over eth2", k.routes)
	}
	if got := autoRouteText(k.routes[0]); got != "default via 10.0.0.9 dev eth2 table 2000" {
		t.Errorf("route text = %q", got)
	}

	k = newFakeKernel()
	k.up[netip.MustParseAddr("10.0.0.2")] = true // eth2 is up with its address.
	err = newFakeState(k).install(policies, configured)
	requireRefusal(t, err, "10.0.0.9", "cannot be reached")
}
