package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestSolverPreTeardownBeforeZone2(t *testing.T) {
	t.Parallel()

	// VALIDATES: Synthesized SectionRetireNode operations and decomposed
	// VerbDestroy binder stops sort in phaseStopBinder before Zone 2
	// place-interfaces/addressing ops, while coarse SectionApplyNodes for
	// surviving/added config remain placed in Zone 3 (Phase 5a/5b).
	// PREVENTS: Zone 2 deleting VRF devices before routing/FIB/BFD plugins
	// withdraw routes or placing coarse adds ahead of Zone 2.
	retireStatic, err := SectionRetireNode("static", "static", []rpc.ConfigDiffSection{
		{Root: "static", NetworkInstance: "blue", Table: 1001, Removed: "{}"},
	})
	require.NoError(t, err)
	retireOSPF, err := SectionRetireNode("ospf", "ospf", []rpc.ConfigDiffSection{
		{Root: "ospf", NetworkInstance: "blue", Table: 1001, Removed: "{}"},
	})
	require.NoError(t, err)

	ops := []ConfigOperation{
		SectionApplyNode("static", nil),
		SectionApplyNode("ospf", nil),
		{
			ID: "iface-place", Owner: "iface", Root: "interface",
			Type: "place-interfaces", Verb: VerbModify,
			Target: ResourceRef{Kind: ResourceInterface, Name: "eth1"},
		},
		{
			ID: "iface-add-addr", Owner: "iface", Root: "interface",
			Type: testOpAddAddress, Verb: VerbCreate,
			Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1"},
			Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1"}},
		},
		{
			ID: "bgp-remove-inst", Owner: "bgp", Root: "bgp",
			Type: "remove-bgp-instance", Verb: VerbDestroy,
			Target: ResourceRef{Kind: ResourceNetworkInstance, Name: "blue"},
		},
		retireStatic,
		retireOSPF,
		{
			ID: "bgp-add-peer", Owner: "bgp", Root: "bgp",
			Type: testOpAddPeer, Verb: VerbCreate,
			Target:   ResourceRef{Kind: ResourcePeer, Peer: "203.0.113.1"},
			Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1"}},
		},
	}

	require.NoError(t, ValidateOperations(ops))

	graph, err := BuildOperationGraph(ops, nil)
	require.NoError(t, err)

	sorted, err := TopologicalSortWithPriorities(graph, RoutingPriorities{
		"static": 1,
		"ospf":   110,
		"bgp":    20,
	})
	require.NoError(t, err)

	ids := operationIDs(sorted)
	idx := func(id string) int {
		for i, got := range ids {
			if got == id {
				return i
			}
		}
		return -1
	}

	// All Phase 2 pre-teardown operations precede Zone 2 iface ops.
	for _, preID := range []string{"bgp-remove-inst", "section-retire-static", "section-retire-ospf"} {
		assert.GreaterOrEqual(t, idx(preID), 0, "missing %s in %v", preID, ids)
		assert.Less(t, idx(preID), idx("iface-place"), "%s must run before iface-place (%v)", preID, ids)
		assert.Less(t, idx(preID), idx("iface-add-addr"), "%s must run before iface-add-addr (%v)", preID, ids)
	}

	// Zone 2 addressing precedes Zone 3 coarse adds and routing starts.
	boundary := ManagementBoundaryIndex(sorted)
	assert.Less(t, idx("iface-place"), boundary, "iface-place must precede ManagementBoundaryIndex (%v)", ids)
	assert.Less(t, idx("iface-add-addr"), boundary, "iface-add-addr must precede ManagementBoundaryIndex (%v)", ids)
	for _, z3ID := range []string{"section-apply-static", "bgp-add-peer", "section-apply-ospf"} {
		assert.GreaterOrEqual(t, idx(z3ID), boundary, "%s must stay in Zone 3 (%v)", z3ID, ids)
	}
	// Phase 5b ascending distance: static (1) -> bgp (20) -> ospf (110).
	assert.Less(t, idx("section-apply-static"), idx("bgp-add-peer"), "%v", ids)
	assert.Less(t, idx("bgp-add-peer"), idx("section-apply-ospf"), "%v", ids)
}

func TestCoordinatorPreTeardownHookAndRollback(t *testing.T) {
	t.Run("Zone1VerifyRefusalNeverRunsPreTeardown", func(t *testing.T) {
		// VALIDATES: Zone 1 verify failure aborts before PreTeardownHook executes.
		// PREVENTS: Draining instance plugins or closing instance listeners on an
		// invalid candidate configuration.
		gw := newTestGateway()
		participants := []Participant{{Name: "ospf", ConfigRoots: []string{"ospf"}}}
		coord, err := NewTxCoordinator(gw, participants, nil)
		require.NoError(t, err)

		var hookCalled bool
		coord.SetPreTeardownHook(func(context.Context) (func(context.Context) error, error) {
			hookCalled = true
			return func(context.Context) error { return nil }, nil
		})

		gw.SubscribeConfigEvent(EventVerifyFor("ospf"), func(payload []byte) {
			var ev VerifyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: "ospf", Status: CodeError, Error: "bad candidate"})
			require.NoError(t, mErr)
			gw.mustEmit(EventVerifyFailed, ack)
		})

		diffs := map[string][]DiffSection{
			"ospf": {{Root: "ospf", Changed: "{}"}},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		res := coord.Execute(ctx, diffs)
		assert.Equal(t, StateAborted, res.State)
		assert.False(t, hookCalled)
	})

	t.Run("PreTeardownBeforeRetireAndZone2AndRollbackRestoresInOrder", func(t *testing.T) {
		// VALIDATES: PreTeardownHook runs after Zone 1 verify and strictly before
		// Phase 2 section-retire and Zone 2 addressing; when Zone 3 fails,
		// Zone 2 and section-retire undo complete before PreTeardownUndo runs.
		// PREVENTS: Restoring VRF-bound listeners before Zone 2 recreates VRFs.
		gw := newTestGateway()
		participants := []Participant{
			{Name: "iface", ConfigRoots: []string{"interface"}},
			{
				Name:        "ospf",
				ConfigRoots: []string{"ospf"},
				ConfigOperations: []ConfigOperationDecl{
					{Root: "ospf", Operations: []ConfigOperationType{OperationSectionRetire}},
				},
			},
		}
		coord, err := NewTxCoordinator(gw, participants, nil)
		require.NoError(t, err)

		var order []string
		coord.SetPreTeardownHook(func(context.Context) (func(context.Context) error, error) {
			order = append(order, "pre-teardown-hook")
			return func(context.Context) error {
				order = append(order, "pre-teardown-undo")
				return nil
			}, nil
		})
		coord.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
			retireOSPF, rErr := SectionRetireNode("ospf", "ospf", []rpc.ConfigDiffSection{
				{Root: "ospf", NetworkInstance: "blue", Table: 1001, Removed: "{}"},
			})
			if rErr != nil {
				return nil, rErr
			}
			return []ConfigOperation{
				{
					ID: "iface-place", Owner: "iface", Root: "interface",
					Type: "place-interfaces", Verb: VerbModify,
					Target: ResourceRef{Kind: ResourceInterface, Name: "eth1"},
				},
				retireOSPF,
			}, nil
		})

		for _, name := range []string{"iface", "ospf"} {
			pluginName := name
			gw.SubscribeConfigEvent(EventVerifyFor(pluginName), func(payload []byte) {
				var ev VerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				order = append(order, "verify-"+pluginName)
				ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: pluginName, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventVerifyOK, ack)
			})
		}
		gw.SubscribeConfigEvent(EventOperationVerifyFor("iface"), func(payload []byte) {
			var ev ConfigOperationVerifyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			order = append(order, "op-verify-"+ev.Operation.ID)
			ack, mErr := json.Marshal(ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: "iface", OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationVerifyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationApplyFor("iface"), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			order = append(order, "apply-"+ev.Operation.ID)
			ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: "iface", OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationRollbackFor("iface"), func(payload []byte) {
			var ev ConfigOperationRollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			for _, op := range ev.Operations {
				order = append(order, "rollback-"+op.ID)
			}
			ack, mErr := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: "iface", OperationID: ev.Operations[0].ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationRollbackOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationApplyFor("ospf"), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			order = append(order, "apply-"+ev.Operation.ID)
			ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: "ospf", OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationRollbackFor("ospf"), func(payload []byte) {
			var ev ConfigOperationRollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			for _, op := range ev.Operations {
				order = append(order, "rollback-"+op.ID)
			}
			ack, mErr := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: "ospf", OperationID: ev.Operations[0].ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationRollbackOK, ack)
		})
		gw.SubscribeConfigEvent(EventApplyFor("ospf"), func(payload []byte) {
			var ev ApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			order = append(order, "section-apply-ospf")
			ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: "ospf", Status: CodeError, Error: "ospf apply boom"})
			require.NoError(t, mErr)
			gw.mustEmit(EventApplyFailed, ack)
		})
		gw.SubscribeConfigEvent(EventRollback, func(payload []byte) {
			var ev RollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			order = append(order, "section-rollback")
			ack, mErr := json.Marshal(RollbackAck{TransactionID: ev.TransactionID, Plugin: "ospf", Code: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventRollbackOK, ack)
		})

		diffs := map[string][]DiffSection{
			"interface": {{Root: "interface", Changed: "{}"}},
			"ospf":      {{Root: "ospf", Changed: "{}"}},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		res := coord.Execute(ctx, diffs)
		require.Error(t, res.Err)
		assert.Equal(t, StateRolledBack, res.State)

		expected := []string{
			"verify-iface",
			"verify-ospf",
			"op-verify-iface-place",
			"pre-teardown-hook",
			"apply-section-retire-ospf",
			"apply-iface-place",
			"section-apply-ospf",
			"rollback-iface-place",
			"rollback-section-retire-ospf",
			"section-rollback",
			"pre-teardown-undo",
		}
		assert.Equal(t, expected, order)
		assert.False(t, errors.Is(res.Err, ErrShutdown))
	})
}
