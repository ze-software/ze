// Design: docs/architecture/config/transaction-protocol.md -- the operations of a commit, for each network instance
// Related: reload_tx.go -- operationPlan.places and decomposePlace, the producers these tests drive
// Related: config_tx_bridge.go -- the decompose call that names the instance

package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const instanceOperationOwner = "static-like"

var instanceOperationDecls = []rpc.ConfigOperationDecl{{
	Root: instanceStaticRoot, Decompose: true, Operations: []rpc.ConfigOperationType{testOpSetProperty},
}}

func instanceOperation(id string) transaction.ConfigOperation {
	return transaction.ConfigOperation{
		ID: id, Root: instanceStaticRoot, Owner: instanceOperationOwner, Type: testOpSetProperty, Verb: transaction.VerbModify,
		Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: id},
	}
}

// VALIDATES: a plugin that plans its own operations for network/instance/*/static
// receives the block of the instance on both sides, with the name of the instance
// and the table and interfaces it has on each side, and its operation comes back
// to it with that name.
// PREVENTS: a plan made from "{}" on both sides, with no name and no error.
// MUTATION: pass root in place of entry.Path to marshalOperationRoot in
// operationPlan.places and both sides are "{}". Remove NetworkInstance from the
// sections in subscribeOperationDecompose and the names are gone. Return ops from
// sign and the commit is refused, because no operation covers red.
func TestInstanceDecomposeCarriesItsBlock(t *testing.T) {
	withoutOperations(t)
	for _, tc := range []struct {
		name              string
		change            func(map[string]any)
		active, candidate rpc.ConfigSection
	}{
		{
			name: "leaf", change: setRed("static", map[string]any{"route": "c"}),
			active: staticSection("red", 1001, "a", "eth1"), candidate: staticSection("red", 1001, "c", "eth1"),
		},
		{
			name: "table", change: setRed("table", "1004"),
			active: staticSection("red", 1001, "a", "eth1"), candidate: staticSection("red", 1004, "a", "eth1"),
		},
		{
			name: "block removed", change: setRed("static", nil),
			active: staticSection("red", 1001, "a", "eth1"), candidate: staticSection("red", 0, ""),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plugins := []pluginDef{{name: instanceOperationOwner, roots: []string{instanceStaticRoot}, configOps: instanceOperationDecls}}
			s := newTestReloadServer(t, &mockReloadReactor{tree: twoInstances(nil)}, plugins)
			responder := plugins[0].responder
			responder.mu.Lock()
			responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{
				Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{instanceOperation("edit-red")},
			}
			responder.mu.Unlock()
			require.NoError(t, s.ReloadConfig(t.Context(), twoInstances(tc.change)))

			responder.mu.Lock()
			defer responder.mu.Unlock()
			require.Equal(t, 1, responder.opDecomposeCalls)
			require.Equal(t, tc.active, responder.opDecomposeInput.Active)
			require.Equal(t, tc.candidate, responder.opDecomposeInput.Candidate)
			require.Equal(t, "red", responder.opDecomposeInput.Diff.NetworkInstance)
			require.Equal(t, 1, responder.opApplyCalls)
			require.Equal(t, "red", responder.opApplyInput.Operation.NetworkInstance)
		})
	}
}

// VALIDATES: a decomposer in Ze is asked once for each instance that changed, its
// operations get the name of the instance, an instance whose operations a
// restoration undoes from the journal is not planned again, and an answer for
// another instance is refused.
// PREVENTS: a restoration that skips the undo of blue because it undoes red.
// MUTATION: look up retained by rpc.SectionKey{Root: root} in decomposeRoots and
// red is planned again. Remove the last guard of sign and "another instance"
// is accepted.
func TestInstanceOperationsArePlannedApart(t *testing.T) {
	withoutOperations(t)
	answerFor := ""
	require.NoError(t, transaction.RegisterOperationDecomposer(instanceStaticRoot,
		func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
			op := instanceOperation("edit-" + req.Diff.NetworkInstance)
			op.NetworkInstance = answerFor
			return []transaction.ConfigOperation{op}, nil
		}))
	running := twoInstances(nil)
	candidate := twoInstances(func(instances map[string]any) {
		setRed("static", map[string]any{"route": "c"})(instances)
		instances["blue"] = map[string]any{"table": "1002", "interface": "eth2", "static": map[string]any{"route": "d"}}
	})
	diffs, err := declaredDiffSections(config.DiffMaps(running, candidate), running, candidate, []string{instanceStaticRoot})
	require.NoError(t, err)
	participants := []transaction.Participant{{
		Name: instanceOperationOwner, Scope: instancekey.Default(), ConfigRoots: []string{instanceStaticRoot}, ConfigOperations: instanceOperationDecls,
	}}
	planner := operationPlannerFromTrees(nil, running, candidate, participants)
	plan := func(ctx context.Context) (map[string]string, error) {
		ops, err := planner(ctx, transaction.OperationPlanRequest{TransactionID: "tx", Diffs: diffs})
		instances := make(map[string]string, len(ops))
		for i := range ops {
			instances[ops[i].ID] = ops[i].NetworkInstance
		}
		return instances, err
	}

	got, err := plan(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]string{"edit-blue": "blue", "edit-red": "red"}, got)

	retained := map[rpc.SectionKey]bool{{Root: instanceStaticRoot, NetworkInstance: "red"}: true}
	got, err = plan(context.WithValue(t.Context(), retainedOperationRootsKey{}, retained))
	require.NoError(t, err)
	require.Equal(t, map[string]string{"edit-blue": "blue"}, got)

	answerFor = "red"
	_, err = plan(t.Context())
	require.ErrorContains(t, err, "network instance blue")
}

// VALIDATES: a plugin that asks for every root gets one change of "network" for a
// block that changed in an instance, beside the owner of the block, which gets it
// under the root that it declared.
// PREVENTS: a plugin that receives a root which another plugin declared, once for
// each instance.
// MUTATION: remove the NetworkInstance test from the allRoots loop of
// buildTxInputsWithDeferred and the root of the owner is in the list too. Remove
// networkinstance.ConfigRoot there and no apply arrives.
func TestWildcardPluginReceivesInstanceChange(t *testing.T) {
	withoutOperations(t)
	plugins := []pluginDef{
		{name: instanceOperationOwner, roots: []string{instanceStaticRoot}},
		{name: "monitor", roots: []string{"*"}},
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: twoInstances(nil)}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), twoInstances(setRed("static", map[string]any{"route": "c"}))))
	verify, apply, _, _ := lastDelivery(plugins[1].responder)
	require.Len(t, verify, 1)
	require.Equal(t, "*", verify[0].Root)
	require.Len(t, apply, 1)
	require.Equal(t, rpc.SectionKey{Root: "network"}, apply[0].Key())
	require.Contains(t, apply[0].Changed, "network/instance/red/static")
	_, apply, _, _ = lastDelivery(plugins[0].responder)
	require.Len(t, apply, 1)
	require.Equal(t, rpc.SectionKey{Root: instanceStaticRoot, NetworkInstance: "red"}, apply[0].Key())
}
