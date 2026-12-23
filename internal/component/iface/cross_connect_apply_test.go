package iface

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

const (
	// ruleCross has the pair pa and pb, each with an address, and a VLAN over pa.
	rulePortA = `"pa":{"unit":{"default":{"ipv4":{"address":"10.30.0.1/24"}},"100":{"vlan-id":"100","ipv4":{"address":"10.31.0.1/24"}}}}`
	rulePortB = `"pb":{"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}}}}`
	ruleCross = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"cross-connect":{"x":{"port":{` + rulePortA + `,` + rulePortB + `}}}}}`
	// ruleCrossC has the pair pa and pc in its place: pa is unchanged.
	ruleCrossC = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"cross-connect":{"x":{"port":{` + rulePortA + `,"pc":{}}}}}}`
	// ruleTwo and ruleSwapped have the same four ports, in other pairs.
	ruleTwo = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"cross-connect":{` +
		`"x":{"port":{` + rulePortA + `,` + rulePortB + `}},"y":{"port":{"pc":{},"pd":{}}}}}}`
	ruleSwapped = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"cross-connect":{` +
		`"x":{"port":{` + rulePortA + `,"pc":{}}},"y":{"port":{` + rulePortB + `,"pd":{}}}}}}`
	// rulePortGone gives the name of a port to a dummy.
	rulePortGone = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"pb":{}}}}`
)

// ruleCrossIn puts pa and its VLAN in the instance first, and pb in second. An empty name
// is the default instance.
func ruleCrossIn(first, second string) string {
	tables := map[string]string{"red": "1001", "blue": "1005"}
	instances := map[string]string{}
	if first != "" {
		instances[first] = `"pa","pa.100"`
	}
	if second != "" {
		if instances[second] != "" {
			instances[second] += ","
		}
		instances[second] += `"pb"`
	}
	text := ""
	for _, name := range []string{"red", "blue"} {
		if instances[name] == "" {
			continue
		}
		if text != "" {
			text += ","
		}
		text += fmt.Sprintf(`%q:{"table":%q,"interface":[%s]}`, name, tables[name], instances[name])
	}
	return `{"network":{"instance":{` + text + `}}}`
}

// crossConnectChanges are commits after which a port is another device than before. The
// first apply after a start cannot make them, because nobody says then whose the old pair
// is (TestStartRefusesHalfAPair), so they are not in ruleChanges.
func crossConnectChanges() map[string]instanceChange {
	one := ruleInstance("red", "1001", "pa", "pa.100")
	return map[string]instanceChange{
		"another port at the other end": {active: ruleCross, candidate: ruleCrossC, from: ruleCrossIn("red", "blue"), to: one},
		"one that moves too":            {active: ruleCross, candidate: ruleCrossC, from: ruleCrossIn("red", "blue"), to: ruleInstance("blue", "1005", "pa", "pa.100")},
		"its instance goes":             {active: ruleCross, candidate: ruleCrossC, from: ruleCrossIn("red", "blue"), to: networkNone},
		"four ports in other pairs":     {active: ruleTwo, candidate: ruleSwapped, from: ruleCrossIn("red", "blue"), to: ruleCrossIn("red", "blue")},
		"a dummy takes the name":        {active: ruleCross, candidate: rulePortGone, from: ruleCrossIn("red", "blue"), to: ruleInstance("blue", "1005", "pb")},
	}
}

// requirePair asserts that the two devices are the ends of one veth, each in its instance.
func requirePair(t *testing.T, k *ruleKernel, first, second, firstIn, secondIn string) {
	t.Helper()
	a, b := k.ifaces[first], k.ifaces[second]
	require.NotZero(t, a.index, "%s is not there: %v", first, k.log)
	assert.Equal(t, b.index, a.peerIndex, "%s and %s are one pair", first, second)
	assert.Equal(t, firstIn, k.nameOf(a.masterIndex), first)
	assert.Equal(t, secondIn, k.nameOf(b.masterIndex), second)
	assert.Equal(t, LinkStateUp, a.state, first)
	assert.Equal(t, LinkStateUp, b.state, second)
}

// VALIDATES: spec-vrf-3-linux-instances AC-15: the two ports are one pair, with one in each
// of two instances, one in the default instance, or both in one. The ports keep their
// addresses there, and an apply of the same config again changes nothing.
// PREVENTS: a port that is made in the default instance, and two devices that are no pair.
//
// MUTATION: drop applyCrossConnects from applyConfigPass, and pa is not there. Give it b in
// place of creator, and a port is made in the default instance. Drop the first test of
// isPair from the loop over cfg.CrossConnect, and the second apply fails.
func TestCrossConnectJoinsInstances(t *testing.T) {
	for name, in := range map[string][2]string{
		"two instances":        {"red", "blue"},
		"one and the default":  {"red", ""},
		"the default and one":  {"", "blue"},
		"both in one instance": {"red", "red"},
	} {
		t.Run(name, func(t *testing.T) {
			change := instanceChange{active: ruleNoCard, candidate: ruleCross, from: networkNone, to: ruleCrossIn(in[0], in[1])}
			r := startRule(t, &change)
			ops := change.plan(t)
			for i := range ops {
				require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
			}
			requirePair(t, r.k, "pa", "pb", in[0], in[1])
			assert.Equal(t, []string{"10.30.0.1/24"}, r.k.addrs["pa"])
			assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"])
			assert.Equal(t, []string{"10.31.0.1/24"}, r.k.addrs["pa.100"])

			before := r.k.state()
			require.Empty(t, applyAndPublish(r.candidate, r.candidate, r.k))
			assert.Equal(t, before, r.k.state())
		})
	}
}

// VALIDATES: a commit that gives a port another other end makes a new pair, and no port of
// either config is up outside its instance or holds an address of another one at any
// moment. When the commit fails at any write, or a later operation does, each port is back
// as it was.
// PREVENTS: a port that keeps its old other end, so that the cable leads to the wrong
// instance, and a refused commit that leaves half a pair.
//
// MUTATION, each with the commit that shows it:
//   - drop the loop over stale from applyCrossConnects: "another port at the other end", pa
//     is there already;
//   - drop the undo of that deletion: the same, pa and pb are not back when a create fails;
//   - drop the loop over remadeDevices from placeInterfaces: "its instance goes", the pair is
//     not back in its instance when a later write fails;
//   - drop freeNames from applyConfigPass: "a dummy takes the name", the dummy is still there when a
//     later operation fails.
func TestCrossConnectPortsAreMadeAgain(t *testing.T) {
	for name, change := range crossConnectChanges() {
		t.Run(name, func(t *testing.T) {
			r := startRule(t, &change)
			before := r.k.state()
			ops := change.plan(t)
			for i := range ops {
				require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
			}
			writes := len(r.k.log)
			for i := range r.candidate.CrossConnect {
				pair := r.candidate.CrossConnect[i].pair()
				requirePair(t, r.k, pair[0], pair[1],
					r.candidate.instanceOf(pair[0]).Instance, r.candidate.instanceOf(pair[1]).Instance)
			}
			for n := 1; n <= writes+1; n++ { // The last one stands for a later operation.
				t.Run(fmt.Sprintf("write %d fails", n), func(t *testing.T) {
					r := startRule(t, &change)
					r.k.fail = func(at int, _ string) bool { return at == n }
					assert.Empty(t, r.commit(ops))
					assert.Equal(t, sortedState(before), sortedState(r.k.state()), "%v", r.k.log)
				})
			}
		})
	}
}

// VALIDATES: the plan of such a commit names each address of a port that is made again as
// one that leaves the host and comes back, though no address changed, so a BGP peer bound to
// it stops and starts.
// PREVENTS: a peer that keeps a socket on an address the kernel deleted with the old port.
//
// MUTATION: drop remade from decomposeIfaceOperations, and no address is disturbed.
func TestCrossConnectPlanMovesTheAddressesOfAPortMadeAgain(t *testing.T) {
	change := instanceChange{active: ruleCross, candidate: ruleCrossC, from: networkNone, to: networkNone}
	r := startRule(t, &change)
	require.NotNil(t, r.running)
	ops, err := decomposeIfaceOperations(t.Context(), change.request())
	require.NoError(t, err)
	removed := map[string]bool{}
	var produced []string
	for i := range ops {
		if ops[i].Type == operationRemoveAddress {
			removed[ops[i].Params.CIDR] = true
		}
		if ops[i].Type != operationConfigureIfaces {
			continue
		}
		for _, ref := range ops[i].Produces {
			if ref.Kind == tx.ResourceAddress {
				produced = append(produced, ref.Address)
			}
		}
	}
	assert.Equal(t, map[string]bool{"10.30.0.1/24": true, "10.30.0.2/24": true, "10.31.0.1/24": true}, removed)
	assert.ElementsMatch(t, []string{"10.30.0.1/24", "10.31.0.1/24"}, produced)
}

// VALIDATES: deleting the entry deletes both ports, also when the kernel deletes the second
// one with the first, and it deletes no other veth.
// PREVENTS: a commit that fails because the second port is gone already.
//
// MUTATION: drop the loop over stale from applyCrossConnects, and the prune fails when it
// deletes pb after pa.
func TestCrossConnectGoesWithItsEntry(t *testing.T) {
	change := instanceChange{active: ruleCross, candidate: ruleNoCard, from: networkNone, to: networkNone}
	r := startRule(t, &change)
	require.NoError(t, r.k.makePair("other", "", "other-end", ""))
	require.Contains(t, r.k.ifaces, "pa")
	ops := change.plan(t)
	for i := range ops {
		require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
	}
	for _, gone := range []string{"pa", "pb", "pa.100"} {
		assert.NotContains(t, r.k.ifaces, gone)
	}
	assert.Contains(t, r.k.ifaces, "other")
	assert.Contains(t, r.k.ifaces, "other-end")
}

// VALIDATES: a commit takes over a pair that the kernel has already, and leaves the pair
// when it is refused later.
// PREVENTS: a refused commit that deletes a cable of the operator.
//
// MUTATION: drop the test of previous.undone from applyCrossConnects, and the undo deletes
// pa and pb.
func TestRefusedCommitLeavesTheHeldPair(t *testing.T) {
	k := newRuleKernel(t)
	r, ops := verifiedCommit(t, k, ruleNoCard, ruleCross, func() {
		require.NoError(t, k.makePair("pa", "", "pb", ""))
	})
	index := k.ifaces["pa"].index
	assert.Empty(t, r.commit(ops))
	requirePair(t, k, "pa", "pb", "", "")
	assert.Equal(t, index, k.ifaces["pa"].index, "pa is the device the operator made")
	assert.Empty(t, k.addrs["pa"])
}

// VALIDATES: the verify refuses a port whose name some other device has, half a pair
// included, and a pair that a component of Ze owns. Each refusal has the config path of the
// port and the command that frees the name.
// PREVENTS: a commit that fails in the middle of its apply for what its verify could see,
// and a cable that leads to an end nobody configured.
//
// MUTATION: drop refuseHeldPorts from refuseHeldNames, and every case is accepted.
func TestVerifyRefusesHalfACrossConnect(t *testing.T) {
	for name, tc := range map[string]struct {
		active          string
		links           []fakeIface
		pair            [2]string
		problem, repair string
	}{
		"one device": {active: ruleNoCard, links: []fakeIface{{name: "pb", linkType: TypeDummy, index: 9, state: LinkStateUp}},
			problem: "interface cross-connect x port pb: a device pb is there already", repair: "ip link delete pb"},
		"another end": {active: ruleNoCard, pair: [2]string{"pa", "far"},
			problem: "interface cross-connect x port pa: a device pa is there already, and its other end is not pb", repair: "ip link delete pa"},
		"an interface of the config": {active: rulePortGone,
			problem: "interface cross-connect x port pb: a device pb is there already", repair: "delete interface dummy pb"},
		"a device of Ze": {active: ruleNoCard, links: []fakeIface{{name: "pb", linkType: TypeVeth, index: 9, alias: ownedDeviceAliasPrefix + "vrrp", state: LinkStateUp}},
			problem: "interface cross-connect x port pb: the device is there already, and the vrrp component of Ze owns it",
			repair:  "delete interface cross-connect x"},
	} {
		t.Run(name, func(t *testing.T) {
			k := newRuleKernel(t)
			useAsRunning(t, k, nil)
			running, candidate := parsedConfig(t, tc.active, networkNone), parsedConfig(t, ruleCross, networkNone)
			require.Empty(t, applyAndPublish(running, nil, k))
			// They come after the apply, which deletes a device with the mark of a component
			// that has not registered it.
			for _, link := range tc.links {
				k.ifaces[link.name] = link
			}
			if tc.pair[0] != "" {
				require.NoError(t, k.makePair(tc.pair[0], "", tc.pair[1], ""))
			}
			assertBondOperErr(t, candidate.readHeld(running), tc.problem, tc.repair)
		})
	}
}

// VALIDATES: the first apply after a start refuses a pair that the config does not describe
// and leaves it as it is, because nobody says whose it is.
// PREVENTS: a start that deletes a device of the operator, or that uses a cable to the wrong
// end.
//
// MUTATION: drop the loop with refuseHeldPort from applyCrossConnects, and the create fails
// with no word on the other end.
func TestStartRefusesHalfAPair(t *testing.T) {
	k := newRuleKernel(t)
	useAsRunning(t, k, nil)
	require.NoError(t, k.makePair("pa", "", "far", ""))
	errs := applyAndPublish(parsedConfig(t, ruleCross, networkNone), nil, k)
	require.Len(t, errs, 1)
	require.ErrorContains(t, errs[0], "interface cross-connect x port pa: a device pa is there already, and its other end is not pb")
	requirePair(t, k, "far", "pa", "", "")
}

// VALIDATES: a member list, a bridge and every other reference to a configured interface can
// name a port and a VLAN over it, and none can name the entry.
// PREVENTS: a port that exists and that no setting accepts.
//
// MUTATION: read each entry in configuredInterfaceNames with no ifacekind.Devices.
func TestCrossConnectPortsAreReferences(t *testing.T) {
	root := map[string]any{"interface": map[string]any{zeTypeCrossConnect: map[string]any{"x": map[string]any{"port": map[string]any{
		"pa": map[string]any{"unit": map[string]any{"100": map[string]any{"vlan-id": "100"}}},
		"pb": map[string]any{},
	}}}}}
	assert.Equal(t, []string{"pa", "pa.100", "pb"}, configuredInterfaceReference(root, nil).Names)
}

// VALIDATES: a commit deletes an instance and the cross-connect with a port in it, and fails at any
// write or later. The pair is back whole: the port in the default instance has its MTU and its VLAN.
// PREVENTS: a port that comes back bare, with the default MTU and without the VLAN of the default
// instance over it.
//
// MUTATION: call remakeInterface in place of whole.remake in remakeDeleted, and when a later
// operation fails xb has the MTU of a new device and xb.5 is gone.
func TestAPairThatGoesWithItsInstanceComesBackWhole(t *testing.T) {
	change := instanceChange{
		active: `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"cross-connect":{"x":{"port":{"xa":{"unit":{"default":{"ipv4":{"address":"10.30.0.1/24"}}}},` +
			`"xb":{"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}},"5":{"vlan-id":"5","ipv4":{"address":"10.35.0.1/24"}}}}}}}}}`,
		candidate: ruleNoCard, from: ruleInstance("red", "1001", "xa"), to: networkNone,
	}
	start := func(t *testing.T) *commitRun {
		t.Helper()
		r := startRule(t, &change)
		port, vlan := r.k.ifaces["xb"], r.k.ifaces["xb.5"]
		port.mtu, vlan.mtu = 9000, 8000
		r.k.ifaces["xb"], r.k.ifaces["xb.5"] = port, vlan
		return r
	}
	r := start(t)
	before := r.k.state()
	require.Contains(t, before, "xb.5")
	ops := change.plan(t)
	for i := range ops {
		require.NoError(t, r.apply(&ops[i]), "%s after %v", ops[i].ID, r.k.log)
	}
	require.NotContains(t, r.k.ifaces, "xb")
	writes := len(r.k.log)
	for n := 1; n <= writes+1; n++ { // The last one stands for a later operation.
		t.Run(fmt.Sprintf("write %d fails", n), func(t *testing.T) {
			r := start(t)
			r.k.fail = func(at int, _ string) bool { return at == n }
			assert.Empty(t, r.commit(ops))
			assert.Equal(t, sortedState(before), sortedState(r.k.state()), "%v", r.k.log)
			assert.Equal(t, 9000, r.k.ifaces["xb"].mtu)
			assert.Equal(t, 8000, r.k.ifaces["xb.5"].mtu)
		})
	}
}
