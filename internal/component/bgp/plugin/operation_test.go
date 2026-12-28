package plugin

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBGPOperationDecomposerPeerLocalAddressChange verifies that BGP owns
// decomposition of peer changes that depend on interface addresses.
//
// VALIDATES: a peer local-address change decomposes to REMOVE_PEER(old) then ADD_PEER(new).
// PREVENTS: generic transaction code parsing BGP peer semantics or dropping peer changes.
func TestBGPOperationDecomposerPeerLocalAddressChange(t *testing.T) {
	active := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65001"}}}}}}`
	candidate := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.2"}},"session":{"asn":{"remote":"65001"}}}}}}`

	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-bgp-op",
		Root:          configRootBGP,
		ActiveRoot:    active,
		CandidateRoot: candidate,
		Diff: tx.DiffSection{
			Root:    configRootBGP,
			Changed: `{"bgp/peer/edge/connection/local/ip":{"old":"192.0.2.1","new":"192.0.2.2"}}`,
		},
	})
	require.NoError(t, err)
	require.Len(t, ops, 2)

	assert.Equal(t, configop.RemovePeer, ops[0].Type)
	assert.Equal(t, tx.VerbDestroy, ops[0].Verb, "the engine orders by the verb, so every emitted operation carries one")
	assert.Equal(t, "bgp", ops[0].Owner)
	assert.Equal(t, tx.ResourcePeer, ops[0].Target.Kind)
	assert.Equal(t, "edge", ops[0].Params.Peer)
	assert.Equal(t, "192.0.2.1", ops[0].Params.Address)
	assert.NotEmpty(t, ops[0].Params.OldConfig)

	assert.Equal(t, configop.AddPeer, ops[1].Type)
	assert.Equal(t, tx.VerbCreate, ops[1].Verb)
	assert.Equal(t, "edge", ops[1].Params.Peer)
	assert.Equal(t, "192.0.2.2", ops[1].Params.Address)
	assert.NotEmpty(t, ops[1].Params.Config)
}

// TestBGPOperationDecomposerPeerModifySameAddress verifies that a peer config
// change without local-address change decomposes to MODIFY_PEER instead of
// REMOVE_PEER + ADD_PEER.
//
// VALIDATES: same-address peer change uses MODIFY_PEER.
// PREVENTS: unnecessary address settlement when only non-address peer fields change.
func TestBGPOperationDecomposerPeerModifySameAddress(t *testing.T) {
	active := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65001"}}}}}}`
	candidate := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65002"}}}}}}`

	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-bgp-modify",
		Root:          configRootBGP,
		ActiveRoot:    active,
		CandidateRoot: candidate,
		Diff: tx.DiffSection{
			Root:    configRootBGP,
			Changed: `{"bgp/peer/edge/session/asn/remote":{"old":"65001","new":"65002"}}`,
		},
	})
	require.NoError(t, err)
	require.Len(t, ops, 1)

	assert.Equal(t, configop.ModifyPeer, ops[0].Type)
	assert.Equal(t, tx.VerbModify, ops[0].Verb)
	assert.Equal(t, "edge", ops[0].Params.Peer)
	assert.Equal(t, "192.0.2.1", ops[0].Params.Address)
	assert.NotEmpty(t, ops[0].Params.Config)
	assert.NotEmpty(t, ops[0].Params.OldConfig)
}

// TestBGPOperationDecomposerRouterIDRotationSplitsPeers verifies that a
// cross-peer router-id rotation removes every affected peer before adding any
// replacement peer.
//
// VALIDATES: router-id rotations decompose to REMOVE_PEER batch then ADD_PEER batch.
// PREVENTS: adding a replacement while another old session still owns that router-id.
func TestBGPOperationDecomposerRouterIDRotationSplitsPeers(t *testing.T) {
	active := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"peer1":{"connection":{"remote":{"ip":"127.0.0.1"},"local":{"ip":"127.0.0.1"}},"session":{"asn":{"remote":"65000"},"router-id":"1.2.3.4"}},"peer2":{"connection":{"remote":{"ip":"127.0.0.2"},"local":{"ip":"127.0.0.2"}},"session":{"asn":{"remote":"65000"},"router-id":"5.6.7.8"}}}}}`
	candidate := `{"bgp":{"session":{"asn":{"local":"65000"}},"peer":{"peer1":{"connection":{"remote":{"ip":"127.0.0.1"},"local":{"ip":"127.0.0.1"}},"session":{"asn":{"remote":"65000"},"router-id":"5.6.7.8"}},"peer2":{"connection":{"remote":{"ip":"127.0.0.2"},"local":{"ip":"127.0.0.2"}},"session":{"asn":{"remote":"65000"},"router-id":"1.2.3.4"}}}}}`

	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-bgp-router-id-rotation",
		Root:          configRootBGP,
		ActiveRoot:    active,
		CandidateRoot: candidate,
		Diff: tx.DiffSection{
			Root:    configRootBGP,
			Changed: `{"bgp/peer/peer1/session/router-id":{"old":"1.2.3.4","new":"5.6.7.8"},"bgp/peer/peer2/session/router-id":{"old":"5.6.7.8","new":"1.2.3.4"}}`,
		},
	})
	require.NoError(t, err)
	require.Len(t, ops, 4)

	assert.Equal(t, configop.RemovePeer, ops[0].Type)
	assert.Equal(t, "peer1", ops[0].Params.Peer)
	assert.Equal(t, configop.RemovePeer, ops[1].Type)
	assert.Equal(t, "peer2", ops[1].Params.Peer)
	assert.Equal(t, configop.AddPeer, ops[2].Type)
	assert.Equal(t, "peer1", ops[2].Params.Peer)
	assert.Equal(t, configop.AddPeer, ops[3].Type)
	assert.Equal(t, "peer2", ops[3].Params.Peer)
}

// A commit can move two sessions' endpoints or identifiers and edit an
// independent peer's description. Only the first two need new connections.
func TestBGPOperationRotationPreservesOtherSessions(t *testing.T) {
	const root = `{"bgp":{"peer":{"a":{"connection":{"remote":{"ip":"%s"}},"session":{"router-id":"%s"}},"b":{"connection":{"remote":{"ip":"%s"}},"session":{"router-id":"%s"}},"monitor":{"description":"%s"}}}}`
	active := fmt.Sprintf(root, "192.0.2.1", "1.1.1.1", "192.0.2.2", "2.2.2.2", "before")
	for _, tt := range []struct{ name, candidate string }{
		{"router-id", fmt.Sprintf(root, "192.0.2.1", "2.2.2.2", "192.0.2.2", "1.1.1.1", "after")},
		{"remote-ip", fmt.Sprintf(root, "192.0.2.2", "1.1.1.1", "192.0.2.1", "2.2.2.2", "after")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ops := decomposeImportLayer(t, active, tt.candidate, `{"bgp/peer":{}}`)
			graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
			require.NoError(t, err)
			ordered, err := tx.TopologicalSort(graph)
			require.NoError(t, err)
			var removed, added, modified []string
			for _, op := range ordered {
				switch op.Type {
				case configop.RemovePeer:
					require.Empty(t, added, "the former owner still holds a destination being reassigned")
					removed = append(removed, op.Params.Peer)
				case configop.AddPeer:
					added = append(added, op.Params.Peer)
				case configop.ModifyPeer:
					modified = append(modified, op.Params.Peer)
				case configop.ReconcilePeers, rpc.OperationSectionRetire:
					t.Fatalf("unexpected operation %s", op.Type)
				default:
					t.Fatalf("unexpected operation %s", op.Type)
				}
			}
			require.ElementsMatch(t, []string{"a", "b"}, removed)
			require.ElementsMatch(t, []string{"a", "b"}, added)
			require.Equal(t, []string{"monitor"}, modified)
		})
	}
}

// TestBGPOperationMovesALinkLocalNeighbor moves the neighbor fe80::1 on eth1 from peer b,
// which takes the interface from its local address, to peer a.
//
// VALIDATES: b stops before a starts, whether b leaves the configuration or gets another
// neighbor, and whether the local address of a changes too. The same holds when a takes
// the text fe80::1 on another interface, which is the key b has in the reactor.
// PREVENTS: a valid commit refused because the former owner still runs.
//
// MUTATION: look up peer.remote alone in oldOwners: the "interface" rows go red.
// MUTATION: look up peer.neighbor alone there: the "text" row goes red.
// MUTATION: append the add to ops for each peer in replace: the "local" and "text" rows
// go red.
func TestBGPOperationMovesALinkLocalNeighbor(t *testing.T) {
	const peer = `"%s":{"connection":{"remote":{"ip":"%s"},"local":{"ip":"%s"}}}`
	at := func(name, remote, local string) string { return fmt.Sprintf(peer, name, remote, local) }
	root := func(peers ...string) string { return `{"bgp":{"peer":{` + strings.Join(peers, ",") + `}}}` }
	b := at("b", "fe80::1", "fe80::2%eth1")
	for _, tc := range []struct{ name, active, candidate string }{
		{"interface, b leaves", root(at("a", "fe80::9%eth1", "fe80::2%eth1"), b), root(at("a", "fe80::1%eth1", "fe80::2%eth1"))},
		{"interface, b moves", root(at("a", "fe80::9%eth1", "fe80::2%eth1"), b), root(at("a", "fe80::1%eth1", "fe80::2%eth1"), at("b", "fe80::8", "fe80::2%eth1"))},
		{"interface and local, b leaves", root(at("a", "fe80::9%eth2", "fe80::2%eth2"), b), root(at("a", "fe80::1%eth1", "fe80::2%eth1"))},
		{"text, b leaves", root(at("a", "fe80::9%eth3", "fe80::2%eth3"), b), root(at("a", "fe80::1", "fe80::2%eth2"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph, err := tx.BuildOperationGraph(decomposeImportLayer(t, tc.active, tc.candidate, `{"bgp/peer":{}}`), tx.ConstraintRules())
			require.NoError(t, err)
			ordered, err := tx.TopologicalSort(graph)
			require.NoError(t, err)
			stopped, started := -1, -1
			for i, op := range ordered {
				require.NotEqual(t, configop.ModifyPeer, op.Type, "peer %s takes or leaves a neighbor while it runs", op.Params.Peer)
				if op.Type == configop.RemovePeer && op.Params.Peer == "b" {
					stopped = i
				}
				if op.Type == configop.AddPeer && op.Params.Peer == "a" {
					started = i
				}
			}
			require.NotEqual(t, -1, stopped, "b is not stopped")
			require.Greater(t, started, stopped, "a starts while b still has the neighbor")
		})
	}
}

// An unstated dial port denotes the daemon's default, including when its
// value differs from 179. The two peers exchange their existing endpoints.
func TestBGPOperationRotationWithInheritedPort(t *testing.T) {
	for _, tc := range []struct{ name, rootPort, beforeA, beforeB, afterA, afterB string }{
		{"implicit", "", "", `,"port":"1179"`, `,"port":"1179"`, ""},
		{"new-owner-writes-default", "", "", `,"port":"1179"`, `,"port":"1179"`, `,"port":"179"`},
		{"partial-transfer-to-default", "", `,"port":"1179"`, `,"port":"179"`, "", `,"port":"2179"`},
		{"two-explicit", "", `,"port":"2179"`, `,"port":"1179"`, `,"port":"1179"`, `,"port":"2179"`},
		{"configured-default", `"connection":{"remote":{"port":"2179"}},`, "", `,"port":"1179"`, `,"port":"1179"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const root = `{"bgp":{%s"peer":{"a":{"connection":{"remote":{"ip":"192.0.2.1"%s}}},"b":{"connection":{"remote":{"ip":"192.0.2.1"%s}}}}}}`
			ops := decomposeImportLayer(t, fmt.Sprintf(root, tc.rootPort, tc.beforeA, tc.beforeB),
				fmt.Sprintf(root, tc.rootPort, tc.afterA, tc.afterB), `{"bgp/peer":{}}`)
			graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
			require.NoError(t, err)
			ordered, err := tx.TopologicalSort(graph)
			require.NoError(t, err)
			require.Len(t, ordered, 4)
			require.Equal(t, configop.RemovePeer, ordered[0].Type)
			require.Equal(t, configop.RemovePeer, ordered[1].Type)
			require.Equal(t, configop.AddPeer, ordered[2].Type)
			require.Equal(t, configop.AddPeer, ordered[3].Type)
		})
	}
}

// A configured port and an omitted one both dial the harness port when the
// daemon has a port override. A written edit should still be a modify-peer
// so the resolved settings can preserve that connection.
func TestBGPOperationHonorsDaemonPortOverride(t *testing.T) {
	const key = "ze.test.bgp.port"
	old := env.Get(key)
	require.NoError(t, env.Set(key, "4179"))
	t.Cleanup(func() { require.NoError(t, env.Set(key, old)) })
	root, err := parseBGPSection(`{"bgp":{"group":{"edges":{"connection":{"remote":{"ip":"192.0.2.1","port":"2179"}},"peer":{"edge":{}}}}}}`)
	require.NoError(t, err)
	peers, err := collectBGPImportLayers(root)
	require.NoError(t, err)
	require.Equal(t, "192.0.2.1:4179", peers["edge"].remote.String())
}

// Both halves of a cross-group endpoint transfer must release their old
// holder before the new owner can bind. One peer inherits the endpoint.
func TestBGPOperationRotationIncludesInheritedEndpoint(t *testing.T) {
	const root = `{"bgp":{"peer":{"first":{"connection":{"remote":{"ip":"%s"}}}},"group":{"edges":{"connection":{"remote":{"ip":"%s"}},"peer":{"second":{}}}}}}`
	ops := decomposeImportLayer(t, fmt.Sprintf(root, "2001:db8::1", "2001:db8::2"),
		fmt.Sprintf(root, "2001:0db8:0:0::2", "2001:db8::1"), `{"bgp/peer/first/connection/remote/ip":{},"bgp/group/edges/connection/remote/ip":{}}`)
	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	require.NoError(t, err)
	ordered, err := tx.TopologicalSort(graph)
	require.NoError(t, err)
	require.Len(t, ordered, 5)
	require.Equal(t, configop.RemovePeer, ordered[0].Type)
	require.Equal(t, configop.RemovePeer, ordered[1].Type)
	require.ElementsMatch(t, []string{"first", "second"}, []string{ordered[0].Params.Peer, ordered[1].Params.Peer})
	require.Equal(t, configop.AddPeer, ordered[2].Type)
	require.Equal(t, configop.AddPeer, ordered[3].Type)
	require.ElementsMatch(t, []string{"first", "second"}, []string{ordered[2].Params.Peer, ordered[3].Params.Peer})
	require.Equal(t, configop.ReconcilePeers, ordered[4].Type)
}

// TestBGPOperationDecomposerNoPeerChangesFallsBack verifies that non-peer BGP
// changes do not enter the operation path until they have exact operation support.
//
// VALIDATES: BGP router-id-only changes return no operations for legacy fallback.
// PREVENTS: partial BGP operation decomposition silently approximating unsupported changes.
func TestBGPOperationDecomposerNoPeerChangesFallsBack(t *testing.T) {
	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		Root:          configRootBGP,
		ActiveRoot:    `{"bgp":{"router-id":"1.2.3.4"}}`,
		CandidateRoot: `{"bgp":{"router-id":"5.6.7.8"}}`,
		Diff: tx.DiffSection{
			Root:    configRootBGP,
			Changed: `{"bgp/router-id":{"old":"1.2.3.4","new":"5.6.7.8"}}`,
		},
	})
	require.NoError(t, err)
	assert.Empty(t, ops)
}

// The `interface` root's address operations, as this test needs them to stand
// beside the peer operations in one graph. The labels are the interface root's
// own and this package no longer names them: the four rules that had to spell
// another root's vocabulary are deleted, and the ordering comes from the
// address these operations produce and the peer operations consume.
func testAddressOperation(id string, verb tx.OperationVerb, ifaceName, cidr string) tx.ConfigOperation {
	label := tx.ConfigOperationType("add-address")
	if verb == tx.VerbDestroy {
		label = "remove-address"
	}
	return tx.ConfigOperation{
		ID: id, Root: "interface", Owner: "interface", Type: label, Verb: verb,
		Target:   tx.ResourceRef{Kind: tx.ResourceAddress, Interface: ifaceName, Address: cidr},
		Produces: []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: cidr}},
		Consumes: []tx.ResourceRef{{Kind: tx.ResourceInterface, Name: ifaceName}},
	}
}

// TestBGPOperationsDeclareConsumeAddress verifies that a peer operation
// declares the local address it binds, and that the declaration is what orders
// it against the address operations of the `interface` root.
//
// This replaces TestBGPConstraintRulesOrderPeerAgainstAddress, which asserted
// the same two edges over the two constraint rules this spec deleted. The
// edges are unchanged. What produces them is the pair of declarations, so this
// root registers no rule at all.
//
// VALIDATES: add-address -> add-peer and remove-peer -> remove-address, derived from Consumes.
// PREVENTS: a peer started before its local address exists, or an address removed under a live session.
func TestBGPOperationsDeclareConsumeAddress(t *testing.T) {
	addPeer := bgpPeerOperation(configop.AddPeer, "edge", "192.0.2.2", nil, nil, nil)
	removePeer := bgpPeerOperation(configop.RemovePeer, "edge-old", "192.0.2.1", nil, nil, nil)
	modifyPeer := bgpModifyPeerOperation("edge-same", "192.0.2.3", nil, nil, nil)

	for _, op := range []tx.ConfigOperation{addPeer, removePeer, modifyPeer} {
		assert.Equal(t, []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: op.Params.Address}}, op.Consumes,
			"%s binds a local address, so it declares it", op.ID)
		assert.Equal(t, []tx.ResourceRef{{Kind: tx.ResourcePeer, Peer: op.Params.Peer}}, op.Produces,
			"%s owns the session it names", op.ID)
	}

	assert.Nil(t, bgpPeerOperation(configop.AddPeer, "auto", "", nil, nil, nil).Consumes,
		"a peer that lets the kernel pick its source address waits for no address, and declares no entry rather than a blank one")

	ops := []tx.ConfigOperation{
		testAddressOperation("addr-add", tx.VerbCreate, "dum0", "192.0.2.2/32"),
		addPeer,
		removePeer,
		testAddressOperation("addr-remove", tx.VerbDestroy, "dum0", "192.0.2.1/32"),
	}

	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	require.NoError(t, err)
	assert.True(t, graph.HasEdge("addr-add", addPeer.ID), "new local address must exist before adding peer")
	assert.True(t, graph.HasEdge(removePeer.ID, "addr-remove"), "peer must be removed before deleting its local address")
}

// TestBGPOperationsOrderAgainstAnAddressOnAnyInterface verifies that a peer is
// ordered against its address wherever that address sits, because an address is
// identified by its IP and never by the device carrying it.
//
// VALIDATES: the derived edge holds when the address moves to another interface.
// PREVENTS: an identity that includes the interface, which no peer knows.
func TestBGPOperationsOrderAgainstAnAddressOnAnyInterface(t *testing.T) {
	addPeer := bgpPeerOperation(configop.AddPeer, "edge", "192.0.2.2", nil, nil, nil)

	ops := []tx.ConfigOperation{
		testAddressOperation("addr-add-elsewhere", tx.VerbCreate, "dum7", "192.0.2.2/24"),
		addPeer,
	}

	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	require.NoError(t, err)
	assert.True(t, graph.HasEdge("addr-add-elsewhere", addPeer.ID),
		"the peer binds 192.0.2.2 without knowing which device holds it, and the prefix length is no part of its name")
}

// Peers inherit a source address from their group. The commit taking that
// address off an interface must order its release even if the BGP root is
// unchanged and the interface used a different spelling of the same address.
func TestBGPOperationReleasesInheritedAddressBeforeMove(t *testing.T) {
	const root = `{"bgp":{"group":{"edges":{"connection":{"local":{"ip":"2001:db8::1"}},"peer":{"edge":{"connection":{"remote":{"ip":"2001:db8::2"}}}}}}}}`
	old := testAddressOperation("old-address", tx.VerbDestroy, "old", "2001:0db8:0:0::1/64")
	next := testAddressOperation("new-address", tx.VerbCreate, "new", "2001:0db8:0:0::1/64")
	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		Root: configRootBGP, ActiveRoot: root, CandidateRoot: root,
		DisturbedAddresses: tx.DisturbedAddresses([]tx.ConfigOperation{old, next}),
	})
	require.NoError(t, err)
	require.Len(t, ops, 2)
	require.Equal(t, configop.RemovePeer, ops[0].Type)
	require.Equal(t, configop.AddPeer, ops[1].Type)
	require.Equal(t, "2001:db8::1", ops[0].Params.Address)
	graph, err := tx.BuildOperationGraph(append(ops, old, next), tx.ConstraintRules())
	require.NoError(t, err)
	require.True(t, graph.HasEdge(ops[0].ID, old.ID))
	require.True(t, graph.HasEdge(next.ID, ops[1].ID))
}

// TestBGPSettlementRulesWaitForListenerReady verifies BGP registers the
// readiness event needed after adding a local-address peer.
//
// VALIDATES: ADD_PEER operations wait for bgp/listener-ready settlement.
// PREVENTS: Removing old addresses before the replacement BGP listener is observable.
func TestBGPSettlementRulesWaitForListenerReady(t *testing.T) {
	op := tx.ConfigOperation{
		ID:     "peer-add",
		Type:   configop.AddPeer,
		Target: tx.ResourceRef{Kind: tx.ResourcePeer, Peer: "edge"},
		Params: tx.ConfigOperationParams{Address: "192.0.2.2"},
	}

	rules := tx.SettlementRulesFor(&op)
	require.NotEmpty(t, rules)
	assert.Contains(t, rules, tx.SettlementRule{
		ID:           "bgp-add-peer-settles-listener-ready",
		Operation:    tx.OperationSelector{Type: configop.AddPeer, ResourceKind: tx.ResourcePeer},
		Readiness:    tx.ConfigOperationReadiness{Namespace: "bgp", EventType: "listener-ready"},
		ResourceFrom: tx.SettlementResourceAddress,
		Timeout:      10 * time.Second,
	})
}

// TestBGPOperationDecomposerRefusesADiffItCannotParse verifies that a diff
// section which will not unmarshal aborts the decomposition instead of reading
// as a diff that touches no peer.
//
// "No peer key" is what makes this root emit nothing, so a parse failure read
// that way leaves every peer change of the commit unapplied while the
// transaction reports success. No first-party producer can emit one, so the
// shape is what this test fences (ai/rules/principles.md).
//
// VALIDATES: a parse failure is answered as a failure.
// PREVENTS: a malformed diff spelled exactly like a commit with no peer change.
func TestBGPOperationDecomposerRefusesADiffItCannotParse(t *testing.T) {
	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-bgp-bad-diff",
		Root:          configRootBGP,
		ActiveRoot:    `{"bgp":{"peer":{"edge":{"connection":{"local":{"ip":"192.0.2.1"}}}}}}`,
		CandidateRoot: `{"bgp":{"peer":{}}}`,
		Diff:          tx.DiffSection{Root: configRootBGP, Changed: `{"bgp/peer/edge"`},
	})
	require.Error(t, err, "a diff section that will not parse must not be answered as no peer change")
	assert.Contains(t, err.Error(), "decompose diff")
	assert.Nil(t, ops)
}

// TestBGPOperationDecomposerIgnoresChildPluginSubRoots verifies that editing
// nested child-plugin config roots (such as bgp/epe and bgp/ls-export) beside
// a peer edit neither marks untouched peers residual nor emits a spurious
// bgp-reconcile-peers operation.
//
// VALIDATES: bgpPeerlessSkeleton and collectBGPEffectivePeers exclude every
// registered "bgp/<child>" ConfigRoot derived from the plugin registry.
// PREVENTS: a bgp/epe or bgp/ls-export change leaking into bgp's residual peer
// and skeleton checks when a peer changes in the same transaction.
func TestBGPOperationDecomposerIgnoresChildPluginSubRoots(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	for _, child := range []struct{ name, root string }{
		{"test-bgp-epe-child", "bgp/epe"},
		{"test-bgp-ls-export-child", "bgp/ls-export"},
	} {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        child.name,
			Description: "test child plugin under bgp",
			ConfigRoots: []string{child.root},
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
		}))
	}

	active := `{"bgp":{"router-id":"1.1.1.1","session":{"asn":{"local":"65000"}},"epe":{"node-sid":"100"},"ls-export":{"domain":{"d1":{"source":"isis"}}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65001"}}},"untouched":{"connection":{"remote":{"ip":"203.0.113.2"},"local":{"ip":"192.0.2.2"}},"session":{"asn":{"remote":"65002"}}}}}}`
	candidate := `{"bgp":{"router-id":"1.1.1.1","session":{"asn":{"local":"65000"}},"epe":{"node-sid":"200"},"ls-export":{"domain":{"d1":{"source":"ospf"}}},"peer":{"edge":{"connection":{"remote":{"ip":"203.0.113.1"},"local":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65003"}}},"untouched":{"connection":{"remote":{"ip":"203.0.113.2"},"local":{"ip":"192.0.2.2"}},"session":{"asn":{"remote":"65002"}}}}}}`

	ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
		TransactionID: "tx-bgp-child-roots",
		Root:          configRootBGP,
		ActiveRoot:    active,
		CandidateRoot: candidate,
		Diff: tx.DiffSection{
			Root:    configRootBGP,
			Changed: `{"bgp/peer/edge/session/asn/remote":{"old":"65001","new":"65003"},"bgp/epe/node-sid":{"old":"100","new":"200"},"bgp/ls-export/domain/d1/source":{"old":"isis","new":"ospf"}}`,
		},
	})
	require.NoError(t, err)
	require.Len(t, ops, 1, "only the modified peer should emit an operation; child-plugin edits must not trigger bgp-reconcile-peers")
	assert.Equal(t, configop.ModifyPeer, ops[0].Type)
	assert.Equal(t, "edge", ops[0].Params.Peer)
}
