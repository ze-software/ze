package iface

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	networkNone    = `{}`
	networkRed     = `{"network":{"instance":{"red":{"table":"1001","interface":["dum0"]}}}}`
	networkRed1002 = `{"network":{"instance":{"red":{"table":"1002","interface":["dum0"]}}}}`
	networkBlue    = `{"network":{"instance":{"blue":{"table":"1005","interface":["dum0"]}}}}`

	dum0Root = `{"interface":{"backend":"test","dummy":{"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}}}}}`
)

// instanceChange is one commit of the `interface` and `network` roots.
type instanceChange struct {
	active, candidate string
	from, to          string
}

func (c *instanceChange) request() tx.DecomposeRequest {
	req := tx.DecomposeRequest{
		TransactionID: "tx-instance",
		Root:          configRootInterface,
		ActiveRoot:    c.active,
		CandidateRoot: c.candidate,
		Further:       map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: c.from, Candidate: c.to}},
	}
	if c.active != c.candidate {
		req.Diff = tx.DiffSection{Root: configRootInterface, Changed: `{"interface/dummy/dum0":{}}`}
	}
	return req
}

// plan answers the operations in the order the executor applies them. It turns the answer of
// the decomposer around first, so that only a rule can put two operations in order. It also
// checks that the second planner pass answers what the first one did.
func (c *instanceChange) plan(t *testing.T, others ...tx.ConfigOperation) []tx.ConfigOperation {
	t.Helper()
	req := c.request()
	ops, err := decomposeIfaceOperations(t.Context(), req)
	require.NoError(t, err)
	req.DisturbedAddresses = tx.DisturbedAddresses(ops)
	second, err := decomposeIfaceOperations(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, ops, second, "both planner passes answer the same operations")

	ops = append(ops, others...)
	slices.Reverse(ops)
	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	require.NoError(t, err)
	sorted, err := tx.TopologicalSort(graph)
	require.NoError(t, err)
	return sorted
}

// describeOperations names each operation by its type, its interface and its address.
func describeOperations(ops []tx.ConfigOperation) []string {
	var names []string
	for i := range ops {
		op := &ops[i]
		names = append(names, strings.Join(strings.Fields(fmt.Sprintf("%s %s%s %s",
			op.Type, op.Params.Name, op.Params.Interface, op.Params.CIDR)), " "))
	}
	return names
}

// VALIDATES: an interface that changes instance loses its addresses before the move and gets
// them after it, and the commit disturbs an address of the default instance only. A commit
// that leaves the instances alone plans no move.
// PREVENTS: a program that keeps a socket on an address that left the default instance, and
// one that is stopped for an address of another instance.
//
// MUTATION: in decomposeIfaceOperations, compare the addresses only, without before.places
// and after.places, and no address operation is left. In removeAddressOperation, always
// clear Produces, and "red to default" disturbs nobody. Never clear it, and "red to blue"
// disturbs 10.0.0.1.
func TestInstanceChangeMovesAddresses(t *testing.T) {
	const cidr = " dum0 10.0.0.1/24"
	otherMTU := strings.Replace(dum0Root, `"dum0":{`, `"dum0":{"mtu":"1400",`, 1)
	k := newInstanceKernel(t)
	k.addVRF("red", 1001, instanceAlias, LinkStateUp) // An instance that stays has its device.
	installBackend(t, k)
	for _, tc := range []struct {
		name      string
		change    instanceChange
		want      []string
		disturbed []string
	}{
		{
			name:      "default to red",
			change:    instanceChange{active: dum0Root, candidate: dum0Root, from: networkNone, to: networkRed},
			want:      []string{"remove-address" + cidr, "place-interfaces", "add-instance-address" + cidr, "configure-interfaces"},
			disturbed: []string{"10.0.0.1"},
		},
		{
			name:      "red to default",
			change:    instanceChange{active: dum0Root, candidate: dum0Root, from: networkRed, to: networkNone},
			want:      []string{"remove-instance-address" + cidr, "place-interfaces", "add-address" + cidr, "configure-interfaces"},
			disturbed: []string{"10.0.0.1"},
		},
		{
			name:   "red to blue",
			change: instanceChange{active: dum0Root, candidate: dum0Root, from: networkRed, to: networkBlue},
			want:   []string{"remove-instance-address" + cidr, "place-interfaces", "add-instance-address" + cidr, "configure-interfaces"},
		},
		{
			name:   "another table",
			change: instanceChange{active: dum0Root, candidate: dum0Root, from: networkRed, to: networkRed1002},
			want:   []string{"remove-instance-address" + cidr, "place-interfaces", "add-instance-address" + cidr, "configure-interfaces"},
		},
		{
			name:   "an MTU in an instance that stays",
			change: instanceChange{active: dum0Root, candidate: otherMTU, from: networkRed, to: networkRed},
			want:   []string{"configure-interfaces"},
		},
		{
			name:   "an empty network block",
			change: instanceChange{active: dum0Root, candidate: dum0Root, from: networkNone, to: `{"network":{}}`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops := tc.change.plan(t)
			assert.Equal(t, tc.want, describeOperations(ops))
			assert.ElementsMatch(t, tc.disturbed, tx.DisturbedAddresses(ops))
		})
	}
	t.Run("named instance address operations carry NetworkInstance in Produces", func(t *testing.T) {
		k.addVRF("blue", 1005, instanceAlias, LinkStateUp)
		moveInRedActive := `{"interface":{"backend":"test","dummy":{` +
			`"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}},` +
			`"dum1":{"unit":{"default":{"ipv4":{"address":"10.0.0.2/24"}}}}}}}`
		moveInRedCandidate := `{"interface":{"backend":"test","dummy":{` +
			`"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.2/24"}}}},` +
			`"dum1":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}}}}}`
		bothInRed := `{"network":{"instance":{"red":{"table":"1001","interface":["dum0","dum1"]}}}}`
		change := instanceChange{active: moveInRedActive, candidate: moveInRedCandidate, from: bothInRed, to: bothInRed}
		ops := change.plan(t)
		assert.Empty(t, tx.DisturbedAddresses(ops), "default instance must see no disturbance")
		assert.Empty(t, tx.DisturbedAddressesInInstance(ops, "blue"), "blue must see no disturbance")
		assert.Equal(t, []string{"10.0.0.1", "10.0.0.2"}, tx.DisturbedAddressesInInstance(ops, "red"))
		for i := range ops {
			if ops[i].Type == operationAddInstanceAddress || ops[i].Type == operationRemoveInstanceAddress {
				require.Len(t, ops[i].Produces, 1)
				assert.Equal(t, "red", ops[i].Produces[0].NetworkInstance)
			}
		}
	})
}

// VALIDATES: place-interfaces comes after every removal and after the sysctl settings, and
// before every creation, whatever order the decomposers answer in.
// PREVENTS: an address that is on an interface while it moves, a new interface that is up
// before its instance is there, and socket values that are read before they are written.
//
// MUTATION: remove the order(...) line of operationAddInterface, of
// operationAddInstanceAddress or of operationConfigureIfaces with operationPlaceInterfaces
// from registerInstanceRules, and one of the pairs below is the other way round. The other
// lines need TestEachInstanceRuleAlone: in a whole plan another rule gives the same order.
func TestPlaceInterfacesRunsBeforeAddresses(t *testing.T) {
	settings := tx.ConfigOperation{
		ID: "sysctl-apply-settings", Root: "sysctl", Owner: "sysctl",
		Type: sysctlevents.OperationApplySettings, Verb: tx.VerbModify,
	}
	t.Run("addresses and interfaces", func(t *testing.T) {
		change := instanceChange{
			active: `{"interface":{"backend":"test","dummy":{
				"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}},
				"dum1":{"unit":{"default":{"ipv4":{"address":"10.0.1.1/24"}}}}}}}`,
			candidate: `{"interface":{"backend":"test","dummy":{
				"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}},
				"dum2":{"unit":{"default":{"ipv4":{"address":"10.0.2.1/24"}}}}}}}`,
			from: networkNone,
			to:   `{"network":{"instance":{"red":{"table":"1001","interface":["dum0","dum2"]}}}}`,
		}
		got := describeOperations(change.plan(t, settings))
		const place = "place-interfaces"
		for _, before := range []string{"apply-sysctl-settings", "remove-address dum0 10.0.0.1/24", "remove-address dum1 10.0.1.1/24", "remove-interface dum1"} {
			assertBefore(t, got, before, place)
		}
		for _, after := range []string{"add-interface dum2", "add-instance-address dum0 10.0.0.1/24", "add-instance-address dum2 10.0.2.1/24", "configure-interfaces"} {
			assertBefore(t, got, place, after)
		}
		assertBefore(t, got, "add-instance-address dum2 10.0.2.1/24", "configure-interfaces")
	})
	t.Run("nothing else in the plan", func(t *testing.T) {
		bare := `{"interface":{"backend":"test","dummy":{"dum0":{}}}}`
		change := instanceChange{active: bare, candidate: bare, from: networkNone, to: networkRed}
		assert.Equal(t, []string{"apply-sysctl-settings", "place-interfaces", "configure-interfaces"},
			describeOperations(change.plan(t, settings)))
	})
}

// VALIDATES: each rule of registerInstanceRules puts its two operations in order without the
// help of another rule, whichever one the decomposers answer first.
// PREVENTS: a rule that is lost unnoticed, because a second one gives the same order in every
// plan but the one that holds only its two operations.
//
// MUTATION: remove any one order(...) line from registerInstanceRules, and its pair is the
// other way round in one of the two directions.
func TestEachInstanceRuleAlone(t *testing.T) {
	address := func(opType tx.ConfigOperationType, verb tx.OperationVerb, device string) tx.ConfigOperation {
		op := ifaceAddressOperation(opType, device, "10.0.0.1/24")
		op.ID, op.Verb, op.Produces = string(opType), verb, nil
		return op
	}
	settings := tx.ConfigOperation{
		ID: "sysctl-apply-settings", Root: "sysctl", Owner: "sysctl",
		Type: sysctlevents.OperationApplySettings, Verb: tx.VerbModify,
	}
	place, configure := ifacePlaceOperation(), ifaceConfigureOperation(nil)
	removeAddress := address(operationRemoveAddress, tx.VerbDestroy, "dum0")
	leaveInstance := address(operationRemoveInstanceAddress, tx.VerbDestroy, "dum0")
	addAddress := address(operationAddAddress, tx.VerbCreate, "dum1")
	joinInstance := address(operationAddInstanceAddress, tx.VerbCreate, "dum1")
	returnAddress := address(operationReturnAddress, tx.VerbCreate, "dum0")
	for _, pair := range [][2]tx.ConfigOperation{
		{settings, place},
		{removeAddress, place},
		{leaveInstance, place},
		{ifaceInterfaceOperation(operationRemoveInterface, "dum0", TypeDummy), place},
		{place, ifaceInterfaceOperation(operationAddInterface, "dum1", TypeDummy)},
		{place, addAddress},
		{place, joinInstance},
		{place, configure},
		{removeAddress, joinInstance},
		{leaveInstance, addAddress},
		{leaveInstance, joinInstance},
		{leaveInstance, configure},
		{joinInstance, configure},
		{returnAddress, removeAddress},
		{returnAddress, leaveInstance},
		{returnAddress, configure},
	} {
		want := []string{pair[0].ID, pair[1].ID}
		for _, ops := range [][]tx.ConfigOperation{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
			require.NoError(t, err)
			sorted, err := tx.TopologicalSort(graph)
			require.NoError(t, err)
			assert.Equal(t, want, operationIDs(sorted))
		}
	}
}

func assertBefore(t *testing.T, got []string, first, second string) {
	t.Helper()
	a, b := slices.Index(got, first), slices.Index(got, second)
	if a < 0 || b < 0 {
		t.Errorf("%q or %q is not in the plan %q", first, second, got)
		return
	}
	if a > b {
		t.Errorf("%q comes after %q in %q", first, second, got)
	}
}

// VALIDATES: an address of a named instance settles on the event of that instance, and not on
// the one of the default instance.
// PREVENTS: a commit that waits five seconds for an event nobody sends.
//
// MUTATION: name ifaceevents.EventAddrAdded in the settlement rule of registerInstanceRules.
func TestInstanceAddressSettles(t *testing.T) {
	change := instanceChange{active: dum0Root, candidate: dum0Root, from: networkNone, to: networkRed}
	ops := change.plan(t)
	at := slices.IndexFunc(ops, func(op tx.ConfigOperation) bool { return op.Type == operationAddInstanceAddress })
	require.GreaterOrEqual(t, at, 0)
	rules := tx.SettlementRulesFor(&ops[at])
	require.Len(t, rules, 1)
	assert.Equal(t, ifaceevents.EventInstanceAddrAdded, rules[0].Readiness.EventType)
	assert.Equal(t, tx.SettlementResourceAddress, rules[0].ResourceFrom)
}

// VALIDATES: a port of a bridge that goes to an instance gets no address before it is there:
// the configure operation takes it out of the bridge, so that operation adds the address.
// PREVENTS: an address of a named instance that is one of the default instance for a moment.
//
// MUTATION: drop heldPorts from byConfigure in decomposeIfaceOperations, and the plan holds
// add-instance-address dum0.
func TestInstancePortGetsItsAddressLast(t *testing.T) {
	const units = `"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}`
	change := instanceChange{
		active:    `{"interface":{"backend":"test","dummy":{"dum0":{}},"bridge":{"br0":{"member":["dum0"]}}}}`,
		candidate: `{"interface":{"backend":"test","dummy":{"dum0":{` + units + `}},"bridge":{"br0":{}}}}`,
		from:      networkNone,
		to:        networkRed,
	}
	ops := change.plan(t)
	assert.Equal(t, []string{"place-interfaces", "configure-interfaces"}, describeOperations(ops))
	assert.Equal(t, []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: "10.0.0.1/24", NetworkInstance: "red"}}, ops[len(ops)-1].Produces,
		"the address is produced for red alone, so no program of the default instance waits for it")
	assert.Empty(t, tx.DisturbedAddresses(ops))
}

// VALIDATES: a change of `network` alone lists the network cards, and refuses the commit when
// it cannot.
// PREVENTS: a card that moves with its addresses, in a plan that says that nothing moves.
//
// MUTATION: drop named from the condition in decomposeIfaceListing, and the plan has no
// address operation and no error.
func TestNetworkChangeListsTheCards(t *testing.T) {
	root := `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}}}}}`
	change := instanceChange{
		active: root, candidate: root, from: networkNone,
		to: `{"network":{"instance":{"red":{"table":"1001","interface":["eth0"]}}}}`,
	}
	b := &fakeBackend{ifaces: map[string]fakeIface{"eth0": {name: "eth0", linkType: zeTypeEthernet, index: 2}}}
	installBackend(t, b)
	assert.Equal(t, []string{
		"remove-address eth0 10.0.0.1/24", "place-interfaces", "add-instance-address eth0 10.0.0.1/24", "configure-interfaces",
	}, describeOperations(change.plan(t)))

	b.listErr = errInstanceWrite
	_, err := decomposeIfaceOperations(t.Context(), change.request())
	require.ErrorIs(t, err, errInstanceWrite)
}

// VALIDATES: a commit on a router with no named instance gets the operations it always got,
// in the same order, whether or not a `network` block is there.
// PREVENTS: a network instance that costs a router which has none.
//
// MUTATION: append ifacePlaceOperation in decomposeIfaceOperations without the test on moved.
func TestNoInstancePlansAsBefore(t *testing.T) {
	const (
		empty = `{"interface":{"backend":"test"}}`
		moved = `{"interface":{"backend":"test","dummy":{"dum1":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}}}}}`
	)
	for _, tc := range []struct {
		name              string
		active, candidate string
		want              []string
	}{
		{"new interface", empty, dum0Root, []string{
			"interface-add-dum0", "interface-add-address-dum0-10.0.0.1_24", "interface-configure",
		}},
		{"deleted interface", dum0Root, empty, []string{
			"interface-remove-address-dum0-10.0.0.1_24", "interface-remove-dum0", "interface-configure",
		}},
		{"address to another interface", dum0Root, moved, []string{
			"interface-add-dum1", "interface-add-address-dum1-10.0.0.1_24",
			"interface-remove-address-dum0-10.0.0.1_24", "interface-remove-dum0", "interface-configure",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, network := range []string{"", networkNone, `{"network":{}}`} {
				change := instanceChange{active: tc.active, candidate: tc.candidate, from: network, to: network}
				ops, err := decomposeIfaceOperations(t.Context(), change.request())
				require.NoError(t, err)
				assert.Equal(t, tc.want, operationIDs(ops), "network %q", network)
			}
		})
	}
}

// parsedConfig parses both roots as a commit delivers them.
func parsedConfig(t *testing.T, interfaces, network string) *ifaceConfig {
	t.Helper()
	cfg, err := parseResolvedIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: interfaces},
		{Root: networkinstance.ConfigRoot, Data: network},
	})
	require.NoError(t, err)
	return cfg
}

// VALIDATES: place-interfaces puts the member in its instance, and its undo gives the kernel
// back what it held. When it fails itself, it leaves nothing behind.
// PREVENTS: a commit that fails and leaves an interface in the wrong instance.
//
// MUTATION: return a new journal from applyPlaceInterfaces, and the undo does nothing.
func TestPlaceOperationAppliesAndUndoes(t *testing.T) {
	cfg := instancesConfig(t, instance("red", 1001, "dum0"))
	previous := instancesConfig(t)

	k := newInstanceKernel(t, instanceLinks()...)
	before := k.snapshot()
	journal, err := applyPlaceInterfaces(tx.ReloadOrigin{}, cfg, previous, k)
	require.NoError(t, err)
	assert.Contains(t, k.log, "join dum0 red")
	require.Empty(t, journal.Rollback())
	assert.Equal(t, before, k.snapshot())

	k = newInstanceKernel(t, instanceLinks()...)
	k.fail = func(_ int, write string) bool { return write == "join dum0 red" }
	_, err = applyPlaceInterfaces(tx.ReloadOrigin{}, cfg, previous, k)
	require.ErrorIs(t, err, errInstanceWrite)
	assert.Equal(t, before, k.snapshot())

	_, err = applyPlaceInterfaces(tx.ReloadOrigin{}, nil, previous, k)
	require.ErrorIs(t, err, errPlaceWithoutConfig)
}

// VALIDATES: the undo of the configure operation undoes the placement of its own transaction,
// and the rollback of that operation then has nothing to do.
// PREVENTS: a second undo that takes the interfaces out of the instances the first one, and
// the previous config after it, brought back.
//
// MUTATION: drop the delete from undoPlacement, and the journal is still there.
func TestPlacementIsUndoneOnce(t *testing.T) {
	k := newInstanceKernel(t, instanceLinks()...)
	before := k.snapshot()
	journal, err := applyPlaceInterfaces(tx.ReloadOrigin{}, instancesConfig(t, instance("red", 1001, "dum0")), instancesConfig(t), k)
	require.NoError(t, err)
	place := ifacePlaceOperation()
	journals := map[string]*sdk.Journal{operationJournalKey("tx1", place.ID): journal}

	require.NoError(t, undoPlacement(journals, "tx2"))
	assert.Len(t, journals, 1, "another transaction keeps its journal")
	require.NoError(t, undoPlacement(journals, "tx1"))
	assert.Equal(t, before, k.snapshot())
	assert.Empty(t, journals)
	require.NoError(t, undoPlacement(journals, "tx1"))
}

// strictBackend refuses what the kernel refuses: a second address or interface with the same
// name, and the removal of one that is not there.
type strictBackend struct{ *fakeBackend }

var errStrict = errors.New("strict backend")

func (b *strictBackend) CreateDummy(name string) error {
	if _, exists := b.ifaces[name]; exists {
		return fmt.Errorf("create %s: %w", name, errStrict)
	}
	return b.fakeBackend.CreateDummy(name)
}

func (b *strictBackend) DeleteInterface(name string) error {
	if _, exists := b.ifaces[name]; !exists {
		return fmt.Errorf("delete %s: %w", name, errStrict)
	}
	return b.fakeBackend.DeleteInterface(name)
}

func (b *strictBackend) AddAddress(device, cidr string) error {
	if slices.Contains(b.addrs[device], cidr) {
		return fmt.Errorf("add %s: %w", cidr, errStrict)
	}
	return b.fakeBackend.AddAddress(device, cidr)
}

func (b *strictBackend) RemoveAddress(device, cidr string) error {
	if !slices.Contains(b.addrs[device], cidr) {
		return fmt.Errorf("remove %s: %w", cidr, errStrict)
	}
	return b.fakeBackend.RemoveAddress(device, cidr)
}

// VALIDATES: an undo whose result is there already is no failure, because the undo of the
// configure operation applied the previous config before it. An undo that is still needed and
// fails is one.
// PREVENTS: a rollback that is reported as incomplete although the previous config runs.
//
// MUTATION: answer err at once in unlessUndone, and each case has an error. Answer nil at
// once, and the last test has none.
func TestOperationUndoAfterThePreviousConfig(t *testing.T) {
	const cidr = "10.0.0.1/24"
	newBackend := func(device string, addresses ...string) *strictBackend {
		b := &strictBackend{&fakeBackend{}}
		b.ensureMaps()
		if device != "" {
			b.ifaces[device] = fakeIface{name: device, linkType: "dummy"}
			b.addrs[device] = addresses
		}
		return b
	}
	for _, tc := range []struct {
		name string
		b    *strictBackend
		op   tx.ConfigOperation
		// restore does what the previous config does.
		restore func(b *strictBackend) error
	}{
		{"add-interface", newBackend(""), ifaceInterfaceOperation(operationAddInterface, "dum0", TypeDummy),
			func(b *strictBackend) error { return b.DeleteInterface("dum0") }},
		{"remove-interface", newBackend("dum0"), ifaceInterfaceOperation(operationRemoveInterface, "dum0", TypeDummy),
			func(b *strictBackend) error { return b.CreateDummy("dum0") }},
		{"add-address", newBackend("dum0"), ifaceAddressOperation(operationAddAddress, "dum0", cidr),
			func(b *strictBackend) error { return b.RemoveAddress("dum0", cidr) }},
		{"remove-address", newBackend("dum0", cidr), ifaceAddressOperation(operationRemoveAddress, "dum0", cidr),
			func(b *strictBackend) error { return b.AddAddress("dum0", cidr) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			journal, err := applyIfaceOperation(&tc.op, tc.b, tc.b)
			require.NoError(t, err)
			require.NoError(t, tc.restore(tc.b))
			assert.Empty(t, journal.Rollback())
		})
	}

	b := newBackend("dum0", cidr)
	op := ifaceAddressOperation(operationRemoveAddress, "dum0", cidr)
	journal, err := applyIfaceOperation(&op, b, b)
	require.NoError(t, err)
	b.addAddressErr = map[string]error{addressErrKey("dum0", cidr): errInstanceWrite}
	assert.Len(t, journal.Rollback(), 1, "the address did not come back")
}

// vethRecorder records the two ends of each veth it is asked for.
type vethRecorder struct {
	*fakeBackend
	made []string
}

func (b *vethRecorder) CreateVeth(name, peer string) error {
	b.made = append(b.made, name+" "+peer)
	return b.fakeBackend.CreateVeth(name, peer)
}

// VALIDATES: a commit that makes a veth gives its other end the configured name, and the undo
// of a commit that deletes one does too. With no peer in the config the name is <name>-peer.
// PREVENTS: a veth made in a commit whose other end has a name nobody configured.
//
// MUTATION: name name+"-peer" in createInterfaceByType, or drop op.Params.Peer from
// decomposeIfaceOperations.
func TestVethOperationNamesThePeer(t *testing.T) {
	const empty = `{"interface":{"backend":"test"}}`
	for _, tc := range []struct{ veth, want string }{
		{`{"peer":"cust0"}`, "veth0 cust0"},
		{`{}`, "veth0 veth0-peer"},
	} {
		root := `{"interface":{"backend":"test","veth":{"veth0":` + tc.veth + `}}}`

		b := &vethRecorder{fakeBackend: &fakeBackend{}}
		add := instanceChange{active: empty, candidate: root}
		ops := add.plan(t)
		require.Equal(t, operationAddInterface, ops[0].Type)
		_, err := applyIfaceOperation(&ops[0], b, b)
		require.NoError(t, err)
		assert.Equal(t, []string{tc.want}, b.made)

		b = &vethRecorder{fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{"veth0": {name: "veth0", linkType: TypeVeth}}}}
		remove := instanceChange{active: root, candidate: empty}
		ops = remove.plan(t)
		require.Equal(t, operationRemoveInterface, ops[0].Type)
		journal, err := applyIfaceOperation(&ops[0], b, b)
		require.NoError(t, err)
		require.Empty(t, journal.Rollback())
		assert.Equal(t, []string{tc.want}, b.made)
	}
}

// joiningKernel is an instanceKernel whose creator puts a new interface in its instance, as
// CreatorIn promises. It logs each new interface and each address with the instance the
// interface is in at that moment.
type joiningKernel struct {
	*instanceKernel
	creators int
}

func newJoiningKernel(t *testing.T, links ...fakeIface) *joiningKernel {
	t.Helper()
	k := &joiningKernel{instanceKernel: newInstanceKernel(t, links...)}
	SetEventBus(k) // newInstanceKernel restores the bus.
	return k
}

// Emit hands the socket values to the instanceKernel. The apply sends other events too.
func (k *joiningKernel) Emit(namespace, event string, payload any) (int, error) {
	text, _ := payload.(string)
	if namespace == sysctlevents.Namespace && (strings.Contains(text, "l3mdev_accept") || strings.Contains(text, sourceInstanceSockets)) {
		return k.instanceKernel.Emit(namespace, event, payload)
	}
	return 0, nil
}

func (k *joiningKernel) CreatorIn(instanceOf func(string) string) DeviceCreator {
	k.creators++
	return &joiningCreator{DeviceCreator: k.fakeBackend, kernel: k, instanceOf: instanceOf}
}

func (k *joiningKernel) CreateDummy(name string) error {
	if _, exists := k.ifaces[name]; exists {
		return fmt.Errorf("create %s: file exists", name)
	}
	return k.fakeBackend.CreateDummy(name)
}

func (k *joiningKernel) AddAddress(device, cidr string) error {
	if err := k.write("address", device, "in", k.instanceOf(device)); err != nil {
		return err
	}
	return k.fakeBackend.AddAddress(device, cidr)
}

func (k *joiningKernel) instanceOf(device string) string {
	index := k.ifaces[device].masterIndex
	if index == 0 {
		return "default"
	}
	return k.nameOf(index)
}

type joiningCreator struct {
	DeviceCreator
	kernel     *joiningKernel
	instanceOf func(string) string
}

func (c *joiningCreator) CreateDummy(name string) error {
	k := c.kernel
	if err := k.CreateDummy(name); err != nil {
		return err
	}
	link := k.ifaces[name]
	link.index = 500 + len(k.ifaces)
	if instance := c.instanceOf(name); instance != "" {
		link.masterIndex = k.ifaces[instance].index
	}
	k.ifaces[name] = link
	return k.write("made", name, "in", k.instanceOf(name))
}

// checkSequence checks that the entries are in log in this order.
func checkSequence(t *testing.T, log []string, entries ...string) {
	t.Helper()
	rest := log
	for _, entry := range entries {
		at := slices.Index(rest, entry)
		if at < 0 {
			t.Errorf("%q is not there, or too early, in:\n  %s", entry, strings.Join(log, "\n  "))
			return
		}
		rest = rest[at+1:]
	}
}

// VALIDATES: the apply makes the VRF device first, makes a member inside it, and only then
// gives the member its address.
// PREVENTS: a new interface that is up in the default instance before it joins its own.
//
// MUTATION: call b.CreateDummy in applyConfigPass instead of creator.CreateDummy, and "made"
// is not there. Drop the placeInterfaces of phase 0, and the member is made in no instance.
func TestApplyPassMakesAMemberInItsInstance(t *testing.T) {
	k := newJoiningKernel(t)
	errs, deferred := applyConfigPass(parsedConfig(t, dum0Root, networkRed), nil, k)
	require.Empty(t, errs)
	require.False(t, deferred)
	checkSequence(t, k.log, "create red 1001 "+instanceAlias, "made dum0 in red", "address dum0 in red")
}

// VALIDATES: a port that the config takes out of its bridge joins its instance before the
// apply sets it up and gives it its address.
// PREVENTS: a former port that is up in the default instance until the end of the apply.
//
// MUTATION: drop the second placeInterfaces of applyConfigPass, and "up dum0" comes first.
func TestApplyPassMovesAPortToItsInstance(t *testing.T) {
	const bridge = `"bridge":{"br0":{}}`
	candidate := strings.Replace(dum0Root, `"dummy"`, bridge+`,"dummy"`, 1)
	active := strings.Replace(candidate, `"br0":{}`, `"br0":{"member":["dum0"]}`, 1)
	k := newJoiningKernel(t,
		fakeIface{name: "br0", linkType: "bridge", index: 50, state: LinkStateUp},
		fakeIface{name: "dum0", linkType: "dummy", index: 4, masterIndex: 50, state: LinkStateDown},
	)
	errs, _ := applyConfigPass(parsedConfig(t, candidate, networkRed), parsedConfig(t, active, networkNone), k)
	require.Empty(t, errs)
	checkSequence(t, k.log, "join dum0 red", "up dum0", "address dum0 in red")
}

// VALIDATES: a member that cannot join fails the apply, which leaves the kernel as it was. A
// member whose network card is missing does not.
// PREVENTS: a commit that succeeds with an interface in the wrong instance, and a router that
// loses its whole config for a card that was taken out.
//
// MUTATION: drop placeMembers from applyConfigPass, and the first apply succeeds.
func TestApplyPassJudgesTheMembersLeftOut(t *testing.T) {
	k := newJoiningKernel(t,
		fakeIface{name: "br9", linkType: "bridge", index: 50, state: LinkStateUp},
		fakeIface{name: "dum0", linkType: "dummy", index: 4, masterIndex: 50, state: LinkStateUp},
	)
	before := k.snapshot()
	// The config before has dum0, and no bridge. So the port is the work of somebody else.
	errs, deferred := applyConfigPass(parsedConfig(t, dum0Root, networkRed), parsedConfig(t, dum0Root, networkNone), k)
	require.False(t, deferred)
	require.ErrorContains(t, errors.Join(errs...), "is a port of a bridge or a bond")
	assert.Equal(t, before, k.snapshot())

	k = newJoiningKernel(t)
	errs, _ = applyConfigPass(parsedConfig(t, `{"interface":{"backend":"test","ethernet":{"eth9":{}}}}`,
		`{"network":{"instance":{"red":{"table":"1001","interface":["eth9"]}}}}`), nil, k)
	require.Empty(t, errs)
}

// plainBackend is a backend with no network instances: only the methods of Backend are there.
type plainBackend struct{ Backend }

// VALIDATES: with no named instance before and after a commit, the apply makes the calls that
// it makes on a backend which knows no instance.
// PREVENTS: a router with no instance that reads or writes something for them.
//
// MUTATION: drop the early return of placeInterfaces, and there are more reads.
func TestApplyPassWithNoInstance(t *testing.T) {
	previous := parsedConfig(t, `{"interface":{"backend":"test"}}`, networkNone)
	cfg := parsedConfig(t, dum0Root, networkNone)
	run := func(wrap func(*joiningKernel) Backend) *joiningKernel {
		k := newJoiningKernel(t)
		errs, _ := applyConfigPass(cfg, previous, wrap(k))
		require.Empty(t, errs)
		return k
	}
	capable := run(func(k *joiningKernel) Backend { return k })
	plain := run(func(k *joiningKernel) Backend { return plainBackend{k} })
	assert.Equal(t, plain.log, capable.log)
	assert.Equal(t, plain.reads, capable.reads)
	assert.Zero(t, capable.creators)
	assert.Contains(t, capable.log, "address dum0 in default")
}

// VALIDATES: after a failed apply the running config is the one that still runs, or none when
// no config was applied before.
// PREVENTS: a doctor that compares the kernel with a config that was never applied.
//
// MUTATION: publish again only for a running config that is not nil in applyOrRepublish, and
// the first case keeps the failed config.
func TestFailedApplyRepublishesTheRunningConfig(t *testing.T) {
	b := &fakeBackend{ifaces: map[string]fakeIface{}, createDummyErr: map[string]error{"dum0": errInstanceWrite}}
	useAsRunning(t, b, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) }) // Before useAsRunning restores runningConfig.
	failing := &ifaceConfig{Dummy: []ifaceEntry{{Name: "dum0"}}}
	for _, running := range []*ifaceConfig{nil, {}} {
		require.NotEmpty(t, applyOrRepublish(failing, running, running, b))
		assert.Same(t, running, runningConfig.Load())
	}
}

// VALIDATES: a commit with no `interface` section is for this component when it brings or
// takes away a named instance, and a commit with no `network` section keeps the instances.
// PREVENTS: an instance that a commit accepts and nobody makes, and one that a commit of
// something else takes away.
//
// MUTATION: answer false for a delivery with no interface section in concernsInterfaces.
// Drop the running.hasInstances() there, and the last instance stays. Empty the body of
// keepUndeliveredInstances.
func TestCommitWithoutAnInterfaceSection(t *testing.T) {
	section := func(data string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: networkinstance.ConfigRoot, Data: data}}
	}
	red := instancesConfig(t, instance("red", 1001, "dum0"))
	for _, tc := range []struct {
		name     string
		sections []sdk.ConfigSection
		running  *ifaceConfig
		want     bool
	}{
		{"a named instance", section(networkRed), nil, true},
		{"the last instance goes", section(networkNone), red, true},
		{"no instance", section(networkNone), instancesConfig(t), false},
		{"no instance and nothing running", section(networkNone), nil, false},
		{"another root", []sdk.ConfigSection{{Root: configRootPolicy, Data: "{}"}}, red, false},
		{"an interface section", []sdk.ConfigSection{{Root: configRootInterface, Data: dum0Root}}, nil, true},
	} {
		got, err := concernsInterfaces(tc.sections, tc.running)
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.want, got, tc.name)
	}
	_, err := concernsInterfaces(section(`{"network":{"instance":{"red":{}}}}`), nil)
	require.Error(t, err)

	cfg := instancesConfig(t)
	cfg.keepUndeliveredInstances(section(networkNone), red)
	assert.Empty(t, cfg.Instances.Named())
	cfg.keepUndeliveredInstances(nil, red)
	assert.Equal(t, red.Instances.Named(), cfg.Instances.Named())

	assert.True(t, nothingToConfigure(section(networkNone), instancesConfig(t)))
	assert.False(t, nothingToConfigure(section(networkRed), red))
	assert.False(t, nothingToConfigure(nil, instancesConfig(t)))
}

// VALIDATES: a config that opens a socket value is refused while it has a named instance, and
// accepted without one. Another setting is accepted.
// PREVENTS: a config that Ze accepts and then fails to apply at every start.
//
// MUTATION: answer nil after the parse of the instances in refuseOpenInstanceSockets.
func TestConfiguredSocketValueRefused(t *testing.T) {
	const key = "net.ipv4.tcp_l3mdev_accept"
	tree := func(setting, value string, named bool) *config.Tree {
		root, sysctl, network := config.NewTree(), config.NewTree(), config.NewTree()
		entry := config.NewTree()
		entry.Set("value", value)
		sysctl.AddListEntry("setting", setting, entry)
		root.SetContainer("sysctl", sysctl)
		if named {
			red := config.NewTree()
			red.Set("table", "1001")
			network.AddListEntry(networkinstance.InstanceListKey, "red", red)
		}
		root.SetContainer(networkinstance.ConfigRoot, network)
		return root
	}
	var refused *config.CodedError
	require.ErrorAs(t, refuseOpenInstanceSockets(tree(key, "1", true)), &refused)
	assert.Contains(t, refused.Error(), key)
	require.NoError(t, refuseOpenInstanceSockets(tree(key, "0", true)))
	require.NoError(t, refuseOpenInstanceSockets(tree(key, "1", false)))
	require.NoError(t, refuseOpenInstanceSockets(tree("net.ipv4.ip_forward", "1", true)))
	require.NoError(t, refuseOpenInstanceSockets(config.NewTree()))
}
