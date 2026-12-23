package plugin

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/capture"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBGPTransactionRejectionUndoesBeforeReceipt proves the BGP plugin's
// rejection receipt undoes every operation of the transaction the executor's
// rollback did not reach before it delivers the source-policy receipt, last
// operation first, and leaks no journal. Method: two journals of tx-a hold
// recorded undos and a third belongs to tx-b; the receipt for tx-a is
// rejected, and a trace records the undos and the source-policy receipt.
// VALIDATES: undo of the later operation, then the earlier, then the receipt;
// only tx-b's journal remains. On acceptance the receipt runs and no undo.
// PREVENTS: an invalidation not yet undone being aborted without its settings
// restore while the candidate's default-reject policy stays published, so
// the owners restore routes the published policy rejects (RFC 8212
// Section 3), and the journal kept for ever.
func TestBGPTransactionRejectionUndoesBeforeReceipt(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		var trace []string
		journals := map[string]*bgpOperationJournal{}
		record := func(txID, opID string) {
			j := newBGPOperationJournal(txID, 0)
			require.NoError(t, j.Record(func() error { return nil }, func() error {
				trace = append(trace, "undo "+txID+"/"+opID)
				return nil
			}))
			journals[operationJournalKey(txID, opID)] = j
		}
		record("tx-a", "modify-edge")
		record("tx-a", "reconcile")
		record("tx-b", "modify-other")
		complete := func(_ context.Context, txID string, ok bool) error {
			require.Equal(t, accepted, ok)
			trace = append(trace, "receipt "+txID)
			return nil
		}
		require.NoError(t, completeBGPTransaction(t.Context(), "tx-a", accepted, journals, complete))
		want := []string{"undo tx-a/reconcile", "undo tx-a/modify-edge", "receipt tx-a"}
		if accepted {
			want = []string{"receipt tx-a"}
		}
		require.Equal(t, want, trace, "accepted=%t", accepted)
		require.Len(t, journals, 1, "tx-a journals leaked")
		require.Contains(t, journals, operationJournalKey("tx-b", "modify-other"))
	}
}

// VALIDATES: AC-47. A rejection which must undo an operation itself publishes
// the actual rollback failure to the running BGP owner and returns its cause.
func TestBGPIncompleteOperationRollbackIsReported(t *testing.T) {
	owner := &rollbackRecordingReactor{}
	j := newBGPOperationJournal("incomplete", 0)
	j.rollbackOwner = owner
	cause := errors.New("undo did not restore the previous peer")
	require.NoError(t, j.Record(func() error { return nil }, func() error { return cause }))
	journals := map[string]*bgpOperationJournal{operationJournalKey("incomplete", "restore-peer"): j}
	require.ErrorIs(t, completeBGPTransaction(t.Context(), "incomplete", false, journals, nil), cause)
	require.Equal(t, 1, owner.failures)
}

// VALIDATES: AC-2, AC-5. Section-level commit/rollback completion forwards to
// the reactor's CompleteExportReconcileTx("", accepted) when supported and is a
// safe no-op for stub handles that do not implement it.
// PREVENTS: section-level OnConfigApply export policy changes from leaking
// pending peers on rollback or failing to reconcile on OnConfigCommitted.
func TestBGPExportReconcileSectionCompletion(t *testing.T) {
	owner := &rollbackRecordingReactor{}
	completeBGPExportReconcileSection(owner, false)
	completeBGPExportReconcileSection(owner, true)
	require.Equal(t, []exportReconcileCall{
		{txID: "", accepted: false},
		{txID: "", accepted: true},
	}, owner.reconcileCalls)

	// Nil handle and handles without the optional method must not panic.
	completeBGPExportReconcileSection(nil, true)
}

// TestBGPOperationCommitReachesTheReactor hands the operation commit of one
// transaction to a recording reactor, through commitBGPOperations and through
// the handler the plugin's SDK callback calls.
//
// VALIDATES: the reactor gets the commit once, under its transaction ID, its
// refusal comes back, and the handler records the commit in the open captures.
// PREVENTS: a commit the reactor never receives, which leaves the kernel without
// the GTSM routes and rules of the peers it added, and a refusal read as an
// accepted commit.
func TestBGPOperationCommitReachesTheReactor(t *testing.T) {
	refusal := errors.New("admission budget exhausted before commit")
	entries := map[string]struct {
		commit   func(string, registry.BGPReactorHandle) error
		captured []string
	}{
		"commit":  {commit: commitBGPOperations},
		"handler": {commit: handleBGPOperationCommit, captured: []string{capture.OpCommit + " tx-a"}},
	}
	for name, entry := range entries {
		for _, want := range []error{nil, refusal} {
			reactor := &commitRecordingReactor{refusal: want}
			require.ErrorIs(t, entry.commit("tx-a", reactor), want, name)
			require.Equal(t, []string{"tx-a"}, reactor.committed, name)
			require.Equal(t, entry.captured, reactor.captured, name)
		}
	}
	require.NoError(t, handleBGPOperationCommit("tx-a", nil), "a plugin with no reactor has nothing to commit")
}

// commitRecordingReactor is a reactor handle that records each operation commit
// and each captured config event. It answers refusal to the commit, and fails
// every other operation callback, which a commit never makes.
type commitRecordingReactor struct {
	registry.BGPReactorHandle
	refusal   error
	committed []string
	captured  []string
}

var errNotACommit = errors.New("the operation commit made another operation callback")

func (r *commitRecordingReactor) VerifyConfigOperation(string, *rpc.ConfigOperation) error {
	return errNotACommit
}

func (r *commitRecordingReactor) ApplyConfigOperation(*rpc.ConfigOperation, registry.ConfigJournal) (*rpc.ConfigOperationApplyOutput, error) {
	return nil, errNotACommit
}

func (r *commitRecordingReactor) CommitConfigOperations(txID string) error {
	r.committed = append(r.committed, txID)
	return r.refusal
}

func (r *commitRecordingReactor) CompleteSourcePolicyTx(context.Context, string, bool) error {
	return errNotACommit
}

func (r *commitRecordingReactor) CapturesOpen() bool { return true }

func (r *commitRecordingReactor) CaptureConfigEvent(op, txID string, _ []byte) {
	r.captured = append(r.captured, op+" "+txID)
}

type exportReconcileCall struct {
	txID     string
	accepted bool
}

type rollbackRecordingReactor struct {
	registry.BGPReactorHandle
	failures       int
	reconcileCalls []exportReconcileCall
}

func (r *rollbackRecordingReactor) RecordRollbackFailure() { r.failures++ }

func (r *rollbackRecordingReactor) CompleteExportReconcileTx(txID string, accepted bool) {
	r.reconcileCalls = append(r.reconcileCalls, exportReconcileCall{txID: txID, accepted: accepted})
}
