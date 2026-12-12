// Design: docs/architecture/config/transaction-protocol.md -- decomposition ownership
// Related: reload_tx.go -- operationPlan.decomposeRoots

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func projectedDecomposer(t *testing.T, root string) (*Server, *mockPluginResponder) {
	t.Helper()
	plugins := []pluginDef{{
		name:  projectionOwner,
		roots: []string{startupProjectedRoot, "second"},
		configOps: []rpc.ConfigOperationDecl{{
			Root: root, Decompose: true,
			Operations: []rpc.ConfigOperationType{testOpSetProperty},
		}},
	}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(activePrefix)}, plugins)
	responder := plugins[0].responder
	responder.mu.Lock()
	defer responder.mu.Unlock()
	responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{
		Status: rpc.StatusOK,
		Operations: []rpc.ConfigOperation{{
			ID: "set-access", Root: root, Owner: projectionOwner,
			Type: testOpSetProperty, Verb: transaction.VerbModify,
			Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"},
		}},
	}
	return s, responder
}

// VALIDATES: A group edit reaches the operation owner with both snapshots.
// PREVENTS: Reusing the new answer for undo or forwarding raw group data.
func TestProjectedOperationSnapshots(t *testing.T) {
	s, responder := projectedDecomposer(t, startupProjectedRoot)
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	require.NoError(t, s.ReloadConfig(ctx, guardSnapshot(nextPrefix)))
	require.NoError(t, finish(true))
	require.Equal(t, 1, responder.getOperationDecomposeCalls())
	require.Equal(t, 1, responder.getOperationApplyCalls())
	responder.mu.Lock()
	defer responder.mu.Unlock()
	in := responder.opDecomposeInput
	require.JSONEq(t, `{"test-guard":{"allow":"@noc"}}`, in.Active.Data)
	require.Equal(t, in.Active.Data, in.Candidate.Data)
	require.Contains(t, in.Active.Resolved, activePrefix)
	require.Contains(t, in.Candidate.Resolved, nextPrefix)
	require.Equal(t, rpc.ConfigDiffSection{Root: startupProjectedRoot, Resolved: in.Candidate.Resolved}, in.Diff)
}

// VALIDATES: A participant that emits operations covers every affected root.
// PREVENTS: Committing an unrelated operation while losing a group-only change.
func TestProjectionOperationCoverage(t *testing.T) {
	s, responder := projectedDecomposer(t, "second")
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	next := guardSnapshot(nextPrefix)
	next["second"] = map[string]any{"value": "new"}
	err := s.ReloadConfig(ctx, next)
	require.ErrorContains(t, err, startupProjectedRoot)
	require.ErrorContains(t, err, transaction.ErrParticipantRootUncovered.Error())
	require.Zero(t, responder.getOperationApplyCalls())
}

// VALIDATES: Removing a projected root clears the candidate and keeps the prior answers.
// PREVENTS: Losing the raw removal or sending the candidate as the active snapshot.
func TestProjectedOperationRemoval(t *testing.T) {
	s, responder := projectedDecomposer(t, startupProjectedRoot)
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	next := guardSnapshot(nextPrefix)
	delete(next, startupProjectedRoot)
	require.NoError(t, s.ReloadConfig(ctx, next))
	require.NoError(t, finish(true))
	require.Equal(t, 1, responder.getOperationDecomposeCalls())
	responder.mu.Lock()
	defer responder.mu.Unlock()
	in := responder.opDecomposeInput
	require.Contains(t, in.Active.Resolved, activePrefix)
	require.Equal(t, "{}", in.Candidate.Data)
	require.Equal(t, "[]", in.Candidate.Resolved)
	require.Equal(t, "[]", in.Diff.Resolved)
	require.NotEmpty(t, in.Diff.Removed)
}

// VALIDATES: An operation declaration cannot turn another endpoint's change into its own.
// PREVENTS: Sending projected values to another decomposer of a shared parent.
func TestProjectedOperationIsolation(t *testing.T) {
	decl := []rpc.ConfigOperationDecl{{
		Root: startupProjectedRoot, Decompose: true,
		Operations: []rpc.ConfigOperationType{testOpSetProperty},
	}}
	plugins := []pluginDef{
		{name: "observer", roots: []string{startupProjectedRoot}, configOps: decl},
		{name: projectionOwner, roots: []string{startupProjectedRoot}, configOps: decl},
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: guardSnapshot(activePrefix)}, plugins)
	ctx, finish := s.newReloadAcceptance(t.Context(), startupProjectionSchema(t, projectionOwner), nil)
	defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
	require.NoError(t, s.ReloadConfig(ctx, guardSnapshot(nextPrefix)))
	require.NoError(t, finish(true))
	require.Zero(t, plugins[0].responder.getOperationDecomposeCalls())
	require.Equal(t, 1, plugins[1].responder.getOperationDecomposeCalls())
}
