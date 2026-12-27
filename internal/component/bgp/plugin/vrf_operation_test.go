// Design: docs/architecture/config/apply-ordering.md -- VRF-scoped BGP operation decomposition and mixed-instance coverage
// Related: operation.go -- decomposeBGPOperations, bgpResidualOperation

package plugin

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/internal/core/networkinstance"

	_ "github.com/ze-software/ze/internal/component/iface"
)

const (
	testIfaceVRFMoveActive = `{"interface":{"backend":"kernel","dummy":{` +
		`"dum0":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}},` +
		`"dum1":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}},` +
		`"dum2":{"unit":{"0":{"ipv4":{"address":["198.51.100.1/24"]}}}},` +
		`"dum3":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}}}}}`
	testIfaceVRFMoveCandidate = `{"interface":{"backend":"kernel","dummy":{` +
		`"dum0":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}},` +
		`"dum1":{"unit":{"0":{"ipv4":{"address":["198.51.100.1/24"]}}}},` +
		`"dum2":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}},` +
		`"dum3":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}}}}}`
	testIfaceVRFMoveDiff = `{"interface/dummy/dum1/unit/0/ipv4/address/0":{"old":"192.0.2.1/24","new":"198.51.100.1/24"},` +
		`"interface/dummy/dum2/unit/0/ipv4/address/0":{"old":"198.51.100.1/24","new":"192.0.2.1/24"}}`
	testNetworkRedAndBlue = `{"network":{"instance":{` +
		`"red":{"table":"1001","interface":["dum1","dum2"]},` +
		`"blue":{"table":"1002","interface":["dum3"]}}}}`
	testNetworkRedRebuiltAndBlue = `{"network":{"instance":{` +
		`"red":{"table":"1003","interface":["dum1","dum2"]},` +
		`"blue":{"table":"1002","interface":["dum3"]}}}}`
	testBGPPeer192021Default = `{"bgp":{"router-id":"192.0.2.1","session":{"asn":{"local":"65000"}},"peer":{"edge":` +
		`{"connection":{"remote":{"ip":"192.0.2.2"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65010"}}}}}}`
	testBGPPeer192021Red = `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.1","session":{"asn":{"local":"65000"}},"peer":{"edge":` +
		`{"connection":{"remote":{"ip":"192.0.2.2"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65010"}}}}}}}}}`
	testBGPPeer192021Blue = `{"network":{"instance":{"blue":{"bgp":{"router-id":"192.0.2.1","session":{"asn":{"local":"65100"}},"peer":{"edge":` +
		`{"connection":{"remote":{"ip":"192.0.2.2"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65020"}}}}}}}}}`
)

// TestBGPDisturbedAddressStaysInItsInstance runs the real iface and BGP
// decomposers together when 192.0.2.1/24 moves from dum1 to dum2 inside red
// while default (dum0) and blue (dum3) each hold the exact same 192.0.2.1/24
// and bind a BGP peer named "edge" to 192.0.2.1.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-32 -- moving an address in red
// stops and restarts ONLY red's peer (with instance-prefixed op IDs and
// NetworkInstance: "red"), leaves default and blue untouched, and orders
// red:bgp-remove-peer-edge -> remove-instance-address -> add-instance-address
// -> red:bgp-add-peer-edge.
// PREVENTS: address moves inside one VRF bouncing peers in default or another VRF.
func TestBGPDisturbedAddressStaysInItsInstance(t *testing.T) {
	ifaceDecompose, ok := tx.OperationDecomposerFor("interface")
	require.True(t, ok)
	bgpInstDecompose, ok := tx.OperationDecomposerFor(instanceRootBGP)
	require.True(t, ok, "bgp must register operation decomposer for network/instance/*/bgp")

	ifaceOps, err := ifaceDecompose(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-vrf-move",
		Root:          "interface",
		ActiveRoot:    testIfaceVRFMoveActive,
		CandidateRoot: testIfaceVRFMoveCandidate,
		Diff:          tx.DiffSection{Root: "interface", Changed: testIfaceVRFMoveDiff},
		Further:       map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: testNetworkRedAndBlue, Candidate: testNetworkRedRebuiltAndBlue}},
	})
	require.NoError(t, err)

	assert.Empty(t, tx.DisturbedAddresses(ifaceOps))
	assert.Empty(t, tx.DisturbedAddressesInInstance(ifaceOps, "blue"))
	assert.Equal(t, []string{"192.0.2.1", "198.51.100.1"}, tx.DisturbedAddressesInInstance(ifaceOps, "red"))

	// Default and blue receive empty disturbed lists -> zero peer ops.
	defaultOps, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID:      "tx-vrf-move",
		Root:               configRootBGP,
		ActiveRoot:         testBGPPeer192021Default,
		CandidateRoot:      testBGPPeer192021Default,
		DisturbedAddresses: tx.DisturbedAddresses(ifaceOps),
	})
	require.NoError(t, err)
	assert.Empty(t, defaultOps)

	blueOps, err := bgpInstDecompose(context.Background(), tx.DecomposeRequest{
		TransactionID:      "tx-vrf-move",
		Root:               instanceRootBGP,
		NetworkInstance:    "blue",
		ActiveRoot:         testBGPPeer192021Blue,
		CandidateRoot:      testBGPPeer192021Blue,
		DisturbedAddresses: tx.DisturbedAddressesInInstance(ifaceOps, "blue"),
	})
	require.NoError(t, err)
	assert.Empty(t, blueOps)

	// Red receives red's disturbed addresses -> red's peer stops and starts with instance-prefixed IDs.
	redOps, err := bgpInstDecompose(context.Background(), tx.DecomposeRequest{
		TransactionID:      "tx-vrf-move",
		Root:               instanceRootBGP,
		NetworkInstance:    "red",
		ActiveRoot:         testBGPPeer192021Red,
		CandidateRoot:      testBGPPeer192021Red,
		DisturbedAddresses: tx.DisturbedAddressesInInstance(ifaceOps, "red"),
	})
	require.NoError(t, err)
	require.Len(t, redOps, 2)
	assert.Equal(t, "red:bgp-remove-peer-edge", redOps[0].ID)
	assert.Equal(t, "red", redOps[0].NetworkInstance)
	assert.Equal(t, instanceRootBGP, redOps[0].Root)
	assert.Equal(t, []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: "192.0.2.1", NetworkInstance: "red"}}, redOps[0].Consumes)
	assert.Equal(t, "red:bgp-add-peer-edge", redOps[1].ID)
	assert.Equal(t, "red", redOps[1].NetworkInstance)
	assert.Equal(t, []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: "192.0.2.1", NetworkInstance: "red"}}, redOps[1].Consumes)

	order := sortOperations(t, append(slices.Clone(ifaceOps), redOps...))
	stopAt := slices.Index(order, "red:bgp-remove-peer-edge")
	rmAddrAt := slices.Index(order, "interface-remove-address-dum1-192.0.2.1_24")
	addAddrAt := slices.Index(order, "interface-add-address-dum2-192.0.2.1_24")
	startAt := slices.Index(order, "red:bgp-add-peer-edge")
	require.GreaterOrEqual(t, stopAt, 0)
	require.GreaterOrEqual(t, rmAddrAt, 0)
	require.GreaterOrEqual(t, addAddrAt, 0)
	require.GreaterOrEqual(t, startAt, 0)
	assert.Less(t, stopAt, rmAddrAt)
	assert.Less(t, rmAddrAt, addAddrAt)
	assert.Less(t, addAddrAt, startAt)
}

// TestBGPMixedInstanceOperationCoverage verifies that a mixed-instance commit
// editing a peer in default, adding a peerless bgp block in red, and removing
// a bgp block in blue decomposes every changed (root, network-instance) section
// cleanly so TxCoordinator's coverage guard accepts and sorts the full plan.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-53 -- every changed BGP instance
// section emits covering operations with exact Root and NetworkInstance stamps.
// PREVENTS: ErrParticipantRootUncovered on mixed-instance BGP commits.
func TestBGPMixedInstanceOperationCoverage(t *testing.T) {
	defaultAfter := `{"bgp":{"router-id":"192.0.2.1","session":{"asn":{"local":"65000"}},"peer":{"edge":` +
		`{"connection":{"remote":{"ip":"192.0.2.2"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65011"}}}}}}`
	redAdded := `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.99","session":{"asn":{"local":"65200"}}}}}}}`

	opsDefault, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-mixed",
		Root:          configRootBGP,
		ActiveRoot:    testBGPPeer192021Default,
		CandidateRoot: defaultAfter,
		Diff:          tx.DiffSection{Root: configRootBGP, Changed: `{"bgp/peer/edge/session/asn/remote":{"old":"65010","new":"65011"}}`},
	})
	require.NoError(t, err)
	require.Len(t, opsDefault, 1)
	assert.Equal(t, "bgp-modify-peer-edge", opsDefault[0].ID)
	assert.Equal(t, "", opsDefault[0].NetworkInstance)
	assert.Equal(t, configRootBGP, opsDefault[0].Root)

	opsRed, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID:   "tx-mixed",
		Root:            instanceRootBGP,
		NetworkInstance: "red",
		ActiveRoot:      `{}`,
		CandidateRoot:   redAdded,
		Diff:            tx.DiffSection{Root: instanceRootBGP, NetworkInstance: "red", Added: `{"network/instance/red/bgp":{}}`},
	})
	require.NoError(t, err)
	require.Len(t, opsRed, 1, "peerless added VRF bgp block must emit a covering reconcile-peers op")
	assert.Equal(t, "red:bgp-reconcile-peers", opsRed[0].ID)
	assert.Equal(t, configop.ReconcilePeers, opsRed[0].Type)
	assert.Equal(t, "red", opsRed[0].NetworkInstance)
	assert.Equal(t, instanceRootBGP, opsRed[0].Root)

	opsBlue, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID:   "tx-mixed",
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		ActiveRoot:      testBGPPeer192021Blue,
		CandidateRoot:   `{}`,
		Diff:            tx.DiffSection{Root: instanceRootBGP, NetworkInstance: "blue", Removed: `{"network/instance/blue/bgp":{}}`},
	})
	require.NoError(t, err)
	require.Len(t, opsBlue, 2, "removed VRF bgp block with one peer emits remove-peer plus reconcile-peers")
	assert.Equal(t, "blue:bgp-remove-peer-edge", opsBlue[0].ID)
	assert.Equal(t, "blue", opsBlue[0].NetworkInstance)
	assert.Equal(t, "blue:bgp-reconcile-peers", opsBlue[1].ID)
	assert.Equal(t, "blue", opsBlue[1].NetworkInstance)

	allOps := append(append(slices.Clone(opsDefault), opsRed...), opsBlue...)
	require.NoError(t, tx.ValidateOperations(allOps))

	// Run through a full TxCoordinator with checkOperationRootCoverage + solver + verify/apply/commit!
	gw := newBGPTestGateway()
	participants := []tx.Participant{{
		Name:        pluginNameBGP,
		ConfigRoots: []string{configRootBGP, instanceRootBGP},
		IsRouting:   true,
	}}
	diffs := map[string][]tx.DiffSection{
		configRootBGP: {{Root: configRootBGP, Changed: `{"bgp/peer/edge/session/asn/remote":{}}`}},
		instanceRootBGP: {
			{Root: instanceRootBGP, NetworkInstance: "blue", Removed: `{"network/instance/blue/bgp":{}}`},
			{Root: instanceRootBGP, NetworkInstance: "red", Added: `{"network/instance/red/bgp":{}}`},
		},
	}

	var appliedIDs []string
	gw.SubscribeConfigEvent(tx.EventVerifyFor(pluginNameBGP), func(payload []byte) {
		var ev tx.VerifyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		ack, _ := json.Marshal(tx.VerifyAck{TransactionID: ev.TransactionID, Plugin: pluginNameBGP, Status: tx.CodeOK})
		gw.emit(tx.EventVerifyOK, ack)
	})
	gw.SubscribeConfigEvent(tx.EventOperationVerifyFor(pluginNameBGP), func(payload []byte) {
		var ev tx.ConfigOperationVerifyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		ack, _ := json.Marshal(tx.ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: pluginNameBGP, OperationID: ev.Operation.ID, Status: tx.CodeOK})
		gw.emit(tx.EventOperationVerifyOK, ack)
	})
	gw.SubscribeConfigEvent(tx.EventOperationApplyFor(pluginNameBGP), func(payload []byte) {
		var ev tx.ConfigOperationApplyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		appliedIDs = append(appliedIDs, ev.Operation.ID)
		ack, _ := json.Marshal(tx.ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: pluginNameBGP, OperationID: ev.Operation.ID, Status: tx.CodeOK})
		gw.emit(tx.EventOperationApplyOK, ack)
	})
	gw.SubscribeConfigEvent(tx.EventOperationCommitFor(pluginNameBGP), func(payload []byte) {
		var ev tx.ConfigOperationCommitEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		ack, _ := json.Marshal(tx.ConfigOperationCommitAck{TransactionID: ev.TransactionID, Plugin: pluginNameBGP, Status: tx.CodeOK})
		gw.emit(tx.EventOperationCommitOK, ack)
	})

	coord, err := tx.NewTxCoordinator(gw, participants, nil)
	require.NoError(t, err)
	coord.SetOperationPlanner(func(context.Context, tx.OperationPlanRequest) ([]tx.ConfigOperation, error) {
		return allOps, nil
	})
	res := coord.Execute(context.Background(), diffs)
	require.Equal(t, tx.StateCommitted, res.State, "err: %v", res.Err)
	assert.Len(t, appliedIDs, 4)
	assert.Less(t, slices.Index(appliedIDs, "blue:bgp-remove-peer-edge"), slices.Index(appliedIDs, "blue:bgp-reconcile-peers"))
}

// bgpTestGateway is a minimal in-process transaction.EventGateway for
// TestBGPMixedInstanceOperationCoverage.
type bgpTestGateway struct {
	subs map[string][]func([]byte)
}

func newBGPTestGateway() *bgpTestGateway {
	return &bgpTestGateway{subs: make(map[string][]func([]byte))}
}

func (g *bgpTestGateway) emit(eventType string, payload []byte) {
	for _, fn := range g.subs[eventType] {
		fn(payload)
	}
}

func (g *bgpTestGateway) EmitConfigEvent(eventType string, payload []byte) (int, error) {
	g.emit(eventType, payload)
	return len(g.subs[eventType]), nil
}

func (g *bgpTestGateway) SubscribeConfigEvent(eventType string, handler func(payload []byte)) func() {
	if handler == nil {
		return func() {}
	}
	g.subs[eventType] = append(g.subs[eventType], handler)
	return func() {}
}

func (g *bgpTestGateway) SubscribeEvent(string, string, func(payload any)) func() {
	return func() {}
}
