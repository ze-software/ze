// Design: docs/architecture/policyroute/policy-routing.md -- the two operations of a commit that moves an interface
// Related: operation.go -- the decomposer and the operations
// Related: hold_test.go -- moving, which checks every write of the kernel

package policyroute

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The instances of these tests. dum0 has 10.5.0.1/24 and dum1 has 10.6.0.1/24.
const (
	noInstance   = `{}`
	onlyRed      = `{"network":{"instance":{"red":{"table":"1001","interface":["dum0"]}}}}`
	onlyBlue     = `{"network":{"instance":{"blue":{"table":"1002","interface":["dum1"]}}}}`
	redAndBlue   = `{"network":{"instance":{"red":{"table":"1001","interface":["dum0"]},"blue":{"table":"1002","interface":["dum1"]}}}}`
	bothInRed    = `{"network":{"instance":{"red":{"table":"1001","interface":["dum0","dum1"]}}}}`
	bothInBlue   = `{"network":{"instance":{"blue":{"table":"1002","interface":["dum0","dum1"]}}}}`
	redNewTable  = `{"network":{"instance":{"red":{"table":"1003","interface":["dum0"]}}}}`
	dummies      = `{"interface":{"backend":"test","dummy":{"dum0":{"unit":{"default":{"ipv4":{"address":["10.5.0.1/24"]}}}},"dum1":{"unit":{"default":{"ipv4":{"address":["10.6.0.1/24"]}}}}}}}`
	otherDummies = `{"interface":{"backend":"test","dummy":{"dum0":{"unit":{"default":{"ipv4":{"address":["10.5.0.2/24"]}}}},"dum1":{"unit":{"default":{"ipv4":{"address":["10.6.0.1/24"]}}}}}}}`
)

// configSide is one side of a commit.
type configSide struct{ network, interfaces, policy string }

func routePolicy(interfaces, then string) string {
	return `{"policy":{"route":{"p":{"interface":` + interfaces + `,"rule":{"r":{"when":{"protocol":"tcp"},"then":{` + then + `}}}}}}}`
}

var (
	policyOnDum0 = routePolicy(`["dum0"]`, `"table":"100","accept":""`)
	policyOnDum1 = routePolicy(`["dum1"]`, `"table":"100","accept":""`)
)

// request is what the planner asks the decomposer of root.
func request(root string, active, candidate configSide) tx.DecomposeRequest {
	sides := map[string]tx.RootSides{
		"network":        {Active: active.network, Candidate: candidate.network},
		"interface":      {Active: active.interfaces, Candidate: candidate.interfaces},
		configRootPolicy: {Active: active.policy, Candidate: candidate.policy},
	}
	own := sides[root]
	if root == configRoot {
		own = sides[configRootPolicy]
	}
	return tx.DecomposeRequest{Root: root, ActiveRoot: own.Active, CandidateRoot: own.Candidate, Further: sides}
}

func policyOperationsOf(t *testing.T, active, candidate configSide) []tx.ConfigOperation {
	t.Helper()
	ops, err := decomposePolicyOperations(t.Context(), request(configRoot, active, candidate))
	mustDo(t, err)
	return ops
}

// sortedPlan answers the operations of the registered decomposers in the order of the engine,
// beside a BGP peer that stops and starts and the section of the firewall.
func sortedPlan(t *testing.T, active, candidate configSide) []tx.ConfigOperation {
	t.Helper()
	peer := tx.ResourceRef{Kind: tx.ResourcePeer, Peer: "10.5.0.9"}
	local := []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: "10.5.0.1"}}
	ops := []tx.ConfigOperation{
		{ID: "peer-start", Root: "bgp", Owner: "bgp", Type: "add-peer", Verb: tx.VerbCreate, Target: peer, Consumes: local},
		tx.SectionApplyNode("firewall", nil),
		{ID: "peer-stop", Root: "bgp", Owner: "bgp", Type: "remove-peer", Verb: tx.VerbDestroy, Target: peer, Consumes: local},
	}
	for _, root := range []string{"interface", configRoot} {
		decompose, registered := tx.OperationDecomposerFor(root)
		if !registered {
			t.Fatalf("no decomposer is registered for %s", root)
		}
		answer, err := decompose(t.Context(), request(root, active, candidate))
		mustDo(t, err)
		ops = append(ops, answer...)
	}
	mustDo(t, tx.ValidateOperations(ops))
	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	mustDo(t, err)
	sorted, err := tx.TopologicalSortWithPriorities(graph, tx.RoutingPriorities{"bgp": 20})
	mustDo(t, err)
	return sorted
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- in a commit where an interface with a policy
// joins the first or a later instance, moves, leaves or gets a new table, the policy is held
// before the first address goes, and installed after the last interface and address are in
// place and the firewall has its section. The policy root itself did not change.
// PREVENTS: a policy that steers packets by the routes of the place its interface left.
// MUTATION: the hold with VerbModify turns each case red; so does the install with a Target of
// the kind interface. Without `network` in operationFurtherRoots every plan is without the two
// operations. A hold without its Target and Produces stays green here, because the peer that
// stops first keeps the address operations waiting: TestReloadHoldsAPolicyAroundTheMoveOfItsInterface
// (internal/component/plugin/server) has no peer and turns red.
func TestPolicyHeldWhileInterfaceChangesInstance(t *testing.T) {
	for _, test := range []struct {
		name          string
		before, after string
		addresses     []string
	}{
		{"join", noInstance, onlyRed, []string{"remove-address", "add-instance-address"}},
		{"later join", onlyBlue, redAndBlue, []string{"remove-address", "add-instance-address"}},
		{"move", bothInRed, redAndBlueMoved, []string{"remove-instance-address", "add-instance-address"}},
		{"leave", redAndBlue, onlyBlue, []string{"remove-instance-address", "add-address"}},
		{"leave the last", onlyRed, noInstance, []string{"remove-instance-address", "add-address"}},
		{"new table", onlyRed, redNewTable, []string{"remove-instance-address", "add-instance-address"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sorted := sortedPlan(t, configSide{test.before, dummies, policyOnDum0}, configSide{test.after, dummies, policyOnDum0})
			var got []string
			for i := range sorted {
				got = append(got, string(sorted[i].Type))
			}
			want := []string{
				"remove-peer", "hold-policy", test.addresses[0], "place-interfaces", test.addresses[1],
				"configure-interfaces", "section-apply", "install-policy", "add-peer",
			}
			if !slices.Equal(got, want) {
				t.Errorf("the plan is\n%v, want\n%v", got, want)
			}
		})
	}
}

// redAndBlueMoved has dum0 in blue and dum1 in red, where bothInRed has both in red.
const redAndBlueMoved = `{"network":{"instance":{"red":{"table":"1001","interface":["dum1"]},"blue":{"table":"1002","interface":["dum0"]}}}}`

// VALIDATES: spec-vrf-3-linux-instances AC-33, AC-24 -- policy routing plans its operations
// only for an interface that moves and that a policy of the old or the new configuration
// steers or reaches a next hop over. The hold names each such interface and no other. Both
// passes of the planner get the same answer, which disturbs no address. A commit that changes
// no instance, on a router with one or without, has no operation, and so has one that moves
// only an interface no policy uses.
// PREVENTS: a hold that drops packets in a commit that moves nothing, and a policy that a
// commit adds, removes or reaches by a next hop and that nobody holds.
// MUTATION: the loop over one side alone turns "added" or "removed" red. The decomposer without
// its look at steered turns "another interface" red. changingNames without its look at the
// selectors turns "another device" red, and selectorOf without the parent "a VLAN of it".
func TestPolicyOperationsOnlyForAMove(t *testing.T) {
	const noPolicy = `{}`
	wan := func(device, member string) configSide {
		return configSide{
			`{"network":{"instance":{"red":{"table":"1001","interface":["` + member + `"]}}}}`,
			`{"interface":{"backend":"test","ethernet":{"wan":{"os-name":"` + device + `"}}}}`,
			routePolicy(`["`+member+`"]`, `"table":"100","accept":""`),
		}
	}
	for _, test := range []struct {
		name          string
		before, after configSide
		held          []string
	}{
		{"added", configSide{noInstance, dummies, noPolicy}, configSide{onlyRed, dummies, policyOnDum0}, []string{"dum0"}},
		{"removed", configSide{noInstance, dummies, policyOnDum0}, configSide{onlyRed, dummies, noPolicy}, []string{"dum0"}},
		{
			"by a pattern", configSide{onlyRed, dummies, noPolicy},
			configSide{noInstance, dummies, routePolicy(`["dum*"]`, `"table":"100","accept":""`)}, []string{"dum0"},
		},
		{
			"by every interface", configSide{onlyRed, dummies, noPolicy},
			configSide{noInstance, dummies, routePolicy(`[]`, `"table":"100","accept":""`)}, []string{"dum0"},
		},
		{
			"by a next hop", configSide{bothInRed, dummies, routePolicy(`["dum1"]`, `"next-hop":"10.5.0.9","accept":""`)},
			configSide{
				`{"network":{"instance":{"red":{"table":"1001","interface":["dum1"]}}}}`, dummies, policyOnDum1,
			}, []string{"dum0"},
		},
		{"two", configSide{bothInRed, dummies, routePolicy(`["dum0","dum1"]`, `"table":"100","accept":""`)}, configSide{bothInBlue, dummies, policyOnDum0}, []string{"dum0", "dum1"}},
		{"another device", wan("eth0", "wan"), wan("eth1", "wan"), []string{"wan"}},
		{"a VLAN of it", wan("eth0", "wan.100"), wan("eth1", "wan.100"), []string{"wan.100"}},

		{"no instance, new address", configSide{noInstance, dummies, policyOnDum0}, configSide{noInstance, otherDummies, policyOnDum0}, nil},
		{"no instance, new policy", configSide{noInstance, dummies, policyOnDum0}, configSide{noInstance, dummies, policyOnDum1}, nil},
		{"an instance, new address", configSide{onlyRed, dummies, policyOnDum0}, configSide{onlyRed, otherDummies, policyOnDum0}, nil},
		{"an instance, new policy", configSide{onlyRed, dummies, policyOnDum0}, configSide{onlyRed, dummies, policyOnDum1}, nil},
		{"another interface", configSide{onlyRed, dummies, policyOnDum0}, configSide{redAndBlue, dummies, policyOnDum0}, nil},
		{
			"a policy that steers nothing", configSide{noInstance, dummies, routePolicy(`["dum0"]`, `"drop":""`)},
			configSide{onlyRed, dummies, routePolicy(`["dum0"]`, `"drop":""`)}, nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ops := policyOperationsOf(t, test.before, test.after)
			second := request(configRoot, test.before, test.after)
			second.DisturbedAddresses = []string{"10.5.0.1"}
			again, err := decomposePolicyOperations(t.Context(), second)
			mustDo(t, err)
			if !reflect.DeepEqual(ops, again) {
				t.Errorf("the second pass answers %v, and the first %v", again, ops)
			}
			if disturbed := tx.DisturbedAddresses(ops); len(disturbed) != 0 {
				t.Errorf("policy routing disturbs %v", disturbed)
			}
			if test.held == nil {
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
			if got := movingNames(held); !slices.Equal(got, test.held) {
				t.Errorf("the hold is for %v, want %v", got, test.held)
			}
		})
	}
}

// planGateway answers the executor for each owner of a plan. serve applies or undoes one
// operation, and an undo named in lost never reaches its owner.
type planGateway struct {
	handlers map[string][]func([]byte)
	serve    func(op *tx.ConfigOperation, undo bool) error
	lost     string
	sent     []string
}

func (g *planGateway) SubscribeConfigEvent(name string, handler func([]byte)) func() {
	if g.handlers == nil {
		g.handlers = make(map[string][]func([]byte))
	}
	g.handlers[name] = append(g.handlers[name], handler)
	return func() {}
}

func (g *planGateway) SubscribeEvent(string, string, func(any)) func() { return func() {} }

func (g *planGateway) EmitConfigEvent(_ string, payload []byte) (int, error) {
	var event struct {
		Transaction string               `json:"transaction-id"`
		Operation   tx.ConfigOperation   `json:"operation"`
		Operations  []tx.ConfigOperation `json:"operations"`
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		return 0, err
	}
	op, undo := event.Operation, false
	good, bad := tx.EventOperationApplyOK, tx.EventOperationApplyFailed
	if len(event.Operations) > 0 {
		op, undo = event.Operations[0], true
		good, bad = tx.EventOperationRollbackOK, tx.EventOperationRollbackFailed
		if string(op.Type) == g.lost {
			return 0, errRefusedByTest
		}
	}
	step := string(op.Type)
	if undo {
		step = "undo " + step
	}
	g.sent = append(g.sent, step)
	answer, status, said := good, tx.CodeOK, ""
	if err := g.serve(&op, undo); err != nil {
		answer, status, said = bad, tx.CodeError, err.Error()
	}
	ack, err := json.Marshal(map[string]string{
		"transaction-id": event.Transaction, "plugin": op.Owner, "operation-id": op.ID, "status": status, "error": said,
	})
	if err != nil {
		return 0, err
	}
	for _, handler := range g.handlers[answer] {
		handler(ack)
	}
	return 1, nil
}

// movePlan is the plan of a commit that puts eth5 in red, with a last step of bgp.
func movePlan(t *testing.T) []tx.ConfigOperation {
	t.Helper()
	policy := routePolicy(`["eth5"]`, `"table":"100","accept":""`)
	ops := policyOperationsOf(t, configSide{noInstance, noInstance, policy},
		configSide{`{"network":{"instance":{"red":{"table":"1001","interface":["eth5"]}}}}`, noInstance, policy})
	ops = append(ops,
		tx.ConfigOperation{ID: "place", Root: "interface", Owner: "interface", Type: "place-interfaces", Verb: tx.VerbModify},
		tx.ConfigOperation{
			ID: "peer", Root: "bgp", Owner: "bgp", Type: "add-peer", Verb: tx.VerbCreate,
			Target: tx.ResourceRef{Kind: tx.ResourcePeer, Peer: "10.5.0.9"},
		})
	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	mustDo(t, err)
	sorted, err := tx.TopologicalSortWithPriorities(graph, tx.RoutingPriorities{"bgp": 20})
	mustDo(t, err)
	return sorted
}

// runMove runs the plan of movePlan over s with the executor of the engine. undoPlace is the
// answer of the undo of place-interfaces, and peer that of the last step.
func runMove(t *testing.T, f *scriptedFirewall, s *policyState, lost string, undoPlace, peer error) (*policyOperations, *planGateway, error) {
	t.Helper()
	operations := &policyOperations{state: s, install: func() (*sdk.Journal, error) {
		old, journal := s.snapshot(), sdk.NewJournal()
		err := journal.Record(
			func() error { return s.apply(moveConfig(redPlace, 200)) },
			func() error { return s.undo(old) })
		return journal, err
	}}
	gateway := &planGateway{lost: lost, serve: func(op *tx.ConfigOperation, undo bool) error {
		switch op.Owner {
		case pluginName:
			if undo {
				return operations.rollback("tx", []tx.ConfigOperation{*op})
			}
			return operations.apply("tx", op)
		case "interface":
			if !undo {
				f.k.put("eth5", redPlace)
				return nil
			}
			if undoPlace == nil {
				f.k.put("eth5", place{})
			}
			return undoPlace
		default:
			return peer
		}
	}}
	err := tx.NewOperationExecutor(gateway, "tx").Execute(context.Background(), movePlan(t))
	return operations, gateway, err
}

// VALIDATES: spec-vrf-3-linux-instances AC-33, AC-35 -- the executor of the engine runs the
// hold, the move and the install, and every packet of eth5 is dropped or goes to the table of
// the place eth5 is in (moving checks each write). When a later step fails, the undo runs in
// the reverse order and the old policy is back. When the interface cannot go back, or the undo
// of the hold is never sent, eth5 stays dropped, eth6 keeps its policy and the rollback is
// incomplete; the hold ends once the interface is in its place. An accepted commit leaves the
// new policy and no undo.
// PREVENTS: an operation that installs the policy without the move being held, and a rollback
// that puts the old rules on an interface of another network instance.
// MUTATION: hold of policyOperations without o.state.hold turns "undone" red at the install. The
// journal without release turns the last checks of "undone" and "not back" red. complete that
// forgets nothing turns "accepted" red.
func TestHeldPolicyStaysWhenInterfaceIsNotBack(t *testing.T) {
	whole := []string{
		"hold-policy", "place-interfaces", "install-policy", "add-peer",
		"undo install-policy", "undo place-interfaces", "undo hold-policy",
	}
	incomplete := func(t *testing.T, err error, want bool) {
		t.Helper()
		if err == nil {
			t.Fatal("the commit is accepted")
		}
		if _, got := errors.AsType[*tx.IncompleteRollbackError](err); got != want {
			t.Errorf("the rollback is incomplete: %t, want %t (%v)", got, want, err)
		}
	}
	t.Run("undone", func(t *testing.T) {
		f, s := moving(t, directions[0])
		_, gateway, err := runMove(t, f, s, "", nil, errRefusedByTest)
		incomplete(t, err, false)
		if !slices.Equal(gateway.sent, whole) {
			t.Errorf("the steps are %v, want %v", gateway.sent, whole)
		}
		wantPath(t, f.k, "eth5", "table 100")
		if found := s.checkHeld(); found != nil || s.reloading {
			t.Errorf("after the rollback: reloading %t, findings %v", s.reloading, found)
		}
	})
	t.Run("not back", func(t *testing.T) {
		f, s := moving(t, directions[0])
		_, gateway, err := runMove(t, f, s, "", errRefusedByTest, errRefusedByTest)
		incomplete(t, err, true)
		if !slices.Equal(gateway.sent, whole) {
			t.Errorf("the steps are %v, want %v", gateway.sent, whole)
		}
		wantPath(t, f.k, "eth5", dropped)
		wantPath(t, f.k, "eth6", "table 300")
		wantHeld(t, s, "network instance red", "ip link set dev eth5 nomaster")
		f.k.put("eth5", place{})
		wakeOnce(s)
		wantPath(t, f.k, "eth5", "table 100")
		if found := s.checkHeld(); found != nil {
			t.Errorf("the finding stays: %v", found)
		}
	})
	t.Run("never sent", func(t *testing.T) {
		f, s := moving(t, directions[0])
		_, _, err := runMove(t, f, s, string(operationHoldPolicy), nil, errRefusedByTest)
		incomplete(t, err, true)
		wantPath(t, f.k, "eth5", dropped)
		s.endReload()
		wantPath(t, f.k, "eth5", "table 100")
	})
	t.Run("accepted", func(t *testing.T) {
		f, s := moving(t, directions[0])
		operations, _, err := runMove(t, f, s, "", nil, nil)
		mustDo(t, err)
		wantPath(t, f.k, "eth5", "table 200")
		if len(operations.journals) != 2 {
			t.Fatalf("%d undos are kept before the completion, want 2", len(operations.journals))
		}
		operations.complete("another")
		if len(operations.journals) != 2 {
			t.Error("the completion of another transaction took an undo")
		}
		operations.complete("tx")
		s.endReload()
		ops := movePlan(t)
		if err := operations.rollback("tx", ops[:1]); !errors.Is(err, errNoOperationUndo) {
			t.Errorf("an undo after the completion answers %v", err)
		}
		wantPath(t, f.k, "eth5", "table 200")
	})
}

// VALIDATES: spec-vrf-3-linux-instances AC-37 -- while a filter restore owns the firewall the
// hold fails, names the policy and the interface, and nothing moves; the reload is then over
// for policy routing, so the worker works again.
// PREVENTS: an interface that moves before the kernel has the drop, and a worker that waits
// for a completion that does not come.
// MUTATION: hold of policyOperations that answers nil for the error turns the steps red.
// Without endReload in it the look at reloading is red.
func TestPolicyHoldRefusedDuringRestore(t *testing.T) {
	f, s := moving(t, directions[0])
	before := f.registered
	f.owned = true
	operations, gateway, err := runMove(t, f, s, "", nil, nil)
	requireRefusal(t, err, "eth5", "policy route p")
	if !slices.Equal(gateway.sent, []string{"hold-policy"}) {
		t.Errorf("the steps are %v, want the hold alone", gateway.sent)
	}
	if !reflect.DeepEqual(f.registered, before) {
		t.Error("the hold is still registered, and the end of the restore would install it")
	}
	if len(operations.journals) != 0 {
		t.Errorf("a failed hold keeps %d undos", len(operations.journals))
	}
	if s.reloading {
		t.Error("the worker still waits for the end of the reload")
	}
	wantPath(t, f.k, "eth5", "table 100")
}

// VALIDATES: an operation that policy routing does not know, or a hold with no interface, is
// refused at its verify and at its apply.
// PREVENTS: a plan step that is answered as applied and did nothing.
// MUTATION: the default of verifyPolicyOperation answering nil turns the first case red, and
// interfacesToHold without its look at the length the last.
func TestPolicyOperationRefused(t *testing.T) {
	operations := &policyOperations{}
	for name, op := range map[string]sdk.ConfigOperation{
		"unknown":      {Type: "place-interfaces"},
		"no request":   {Type: operationHoldPolicy},
		"no interface": {Type: operationHoldPolicy, Params: sdk.ConfigOperationParams{Spec: json.RawMessage(`{}`)}},
	} {
		if err := verifyPolicyOperation(&op); err == nil {
			t.Errorf("%s: the verify accepts it", name)
		}
		if err := operations.apply("tx", &op); err == nil {
			t.Errorf("%s: the apply accepts it", name)
		}
	}
}

// VALIDATES: a policy and a rule whose names have 247 bytes together are accepted, and the
// longest nftables name Ze makes of them is as long as the kernel takes. With one byte more
// they are refused at the verify, on a member and in the default instance alike, and the
// refusal names both and says what fits. Twelve interfaces leave three bytes less.
// PREVENTS: a commit that fails late, with the error of the kernel.
//
// The rule matches a group of both families, because the longest name is that of an IPv6 twin.
//
// MUTATION: verifyPolicySections without checkRuleNames accepts the longer names. Without
// markSuffix or twinSuffix in the sum the names of 248 bytes are accepted. A translation that
// adds more to a name than the sum counts turns the longest name red.
func TestPolicyRuleNameLimit(t *testing.T) {
	verify := func(rule int, interfaces, network string) ([]PolicyRoute, error) {
		return verifyPolicySections([]sdk.ConfigSection{
			{Root: configRoot, Data: `{"policy":{"route":{"` + strings.Repeat("p", 100) + `":{"interface":` + interfaces +
				`,"rule":{"` + strings.Repeat("r", rule) + `":{"when":{"source-address":["@both"]},"then":{"table":"100","accept":""}}}}}}}`},
			policyGroupsSection(`"address-group":{"both":{"cidr":["192.0.2.0/24","2001:db8::/32"]}}`),
			{Root: "network", Data: network},
		})
	}
	const member = `{"network":{"instance":{"red":{"table":"1001","interface":["eth1"]}}}}`
	twelve := `["e1","e2","e3","e4","e5","e6","e7","e8","e9","e10","e11","e12"]`

	policies, err := verify(147, `["eth1"]`, member)
	mustDo(t, err)
	longest := 0
	for _, chain := range mustTranslate(t, policies...).Tables[0].Chains {
		for i := range chain.Terms {
			longest = max(longest, len(chain.Terms[i].Name))
		}
	}
	if longest != longestTermName {
		t.Errorf("the longest name has %d bytes, want %d", longest, longestTermName)
	}

	_, err = verify(148, `["eth1"]`, member)
	requireRefusal(t, err, strings.Repeat("p", 100), strings.Repeat("r", 148), "248 bytes", "at most 247 fit")
	if text := wholeText(err); !strings.Contains(text, "at most 147 bytes for the rule") {
		t.Errorf("the refusal %q does not say what fits", text)
	}
	_, err = verify(148, `["eth1"]`, noInstance)
	requireRefusal(t, err, "at most 247 fit")

	_, err = verify(144, twelve, noInstance)
	mustDo(t, err)
	_, err = verify(145, twelve, noInstance)
	requireRefusal(t, err, "at most 244 fit")
}
