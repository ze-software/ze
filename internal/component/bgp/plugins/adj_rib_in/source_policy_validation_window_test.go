// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy lifecycle owners
// RFC: standards/rfc/short/rfc8212.md -- Section 3 default import rejection
// RFC naming: untagged -- tests the undo of a policy change, not the Section 3 verdict itself
// Related: source_policy.go -- restampPinnedLocked, under test

package adj_rib_in

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// policyWindow is one source with one route, 10.77.0.0/24 of message 71, and an
// import policy change that a test opens and aborts around what validation does.
type policyWindow struct {
	*adjOwnerProducer
	query ribevents.ValidationRoute
	key   compactPendingKey
}

func newPolicyWindow(t *testing.T) *policyWindow {
	t.Helper()
	w := &policyWindow{adjOwnerProducer: newAdjOwnerProducer(t, false)}
	w.state(1701, 41, true)
	w.r.validationEnabled = true
	w.query = w.receive(1701, 41, 71, 0)
	w.key = pendingKey(receivedPeer{address: w.address, owner: 1701}, routeKeyFromStrings(family.IPv4Unicast, "10.77.0.0/24", 0))
	require.Contains(t, w.r.pending, w.key)
	return w
}

func (w *policyWindow) prepare() {
	w.t.Helper()
	require.NoError(w.t, w.policy(1701, rpc.SourcePolicyPrepare, "change", 0))
}

func (w *policyWindow) apply() {
	w.t.Helper()
	require.NoError(w.t, w.policy(1701, rpc.SourcePolicyApply, "change", 6))
}

func (w *policyWindow) abort() {
	w.t.Helper()
	require.NoError(w.t, w.policy(1701, rpc.SourcePolicyAbort, "change", 7))
}

// accept is the validator's verdict on the route of message 71.
func (w *policyWindow) accept() {
	w.t.Helper()
	result, err := w.r.handleBatchValidateTyped([]rpc.ValidationDecision{{
		PeerAddr: w.address.String(), PeerOwner: 1701, ConnectionID: 41,
		Family: "ipv4/unicast", Prefix: "10.77.0.0/24", MsgID: 71, Accept: true, ValState: ValidationValid,
	}})
	require.NoError(w.t, err)
	require.Zero(w.t, result.Early)
	require.NotContains(w.t, w.r.pending, w.key)
}

// revalidate makes the installed route wait for a new verdict.
func (w *policyWindow) revalidate() {
	w.t.Helper()
	w.r.mu.Lock()
	w.r.suspendForRevalidation()
	w.r.unlockValidation()
	require.Contains(w.t, w.r.pending, w.key)
}

// requireAbortEpoch requires that the route is held with the policy epoch that abort
// gives.
func (w *policyWindow) requireAbortEpoch() {
	w.t.Helper()
	w.r.mu.RLock()
	defer w.r.mu.RUnlock()
	route, held := w.r.heldRouteLocked(w.key.Peer, w.key.Route)
	require.True(w.t, held, "the aborted policy change lost the route")
	require.Equal(w.t, uint64(7), route.policyEpoch)
}

// TestSourcePolicyAbortKeepsRouteAcceptedMeanwhile opens an import policy change
// while a route waits for its origin-validation verdict, lets the verdict install
// the route, and aborts the change.
//
// VALIDATES: the route comes back with the epoch of the abort, whether its verdict
// arrived before or after the change was applied, and is denied in between.
// PREVENTS: an aborted change that removes the route until the neighbor sends it
// again.
func TestSourcePolicyAbortKeepsRouteAcceptedMeanwhile(t *testing.T) {
	t.Run("after apply", func(t *testing.T) {
		w := newPolicyWindow(t)
		w.prepare()
		w.apply()
		w.accept()
		require.False(t, w.r.routeEligible(w.query, 71), "the change denies the route while it stands")
		w.abort()
		w.requireAbortEpoch()
		require.True(t, w.r.routeEligible(w.query, 71))
	})
	t.Run("before apply", func(t *testing.T) {
		w := newPolicyWindow(t)
		w.prepare()
		w.accept()
		w.apply()
		require.False(t, w.r.routeEligible(w.query, 71), "the change denies the route while it stands")
		w.abort()
		w.requireAbortEpoch()
		require.True(t, w.r.routeEligible(w.query, 71))
	})
}

// TestSourcePolicyAbortKeepsRouteSuspendedMeanwhile opens an import policy change
// over an installed route, has a revalidation suspend the route, and aborts the
// change.
//
// VALIDATES: the route still waits for its verdict after the abort, with the epoch
// of the abort, and the verdict then makes it eligible. A verdict that arrives
// before the abort changes nothing of that.
// PREVENTS: an aborted change that removes a route because a revalidation was under
// way.
func TestSourcePolicyAbortKeepsRouteSuspendedMeanwhile(t *testing.T) {
	t.Run("verdict after the abort", func(t *testing.T) {
		w := newPolicyWindow(t)
		w.accept()
		w.prepare()
		w.apply()
		w.revalidate()
		w.abort()
		w.requireAbortEpoch()
		require.Contains(t, w.r.pending, w.key)
		require.False(t, w.r.routeEligible(w.query, 71), "the route still waits for its verdict")
		w.accept()
		require.True(t, w.r.routeEligible(w.query, 71))
	})
	t.Run("verdict before the abort", func(t *testing.T) {
		w := newPolicyWindow(t)
		w.accept()
		w.prepare()
		w.apply()
		w.revalidate()
		w.accept()
		require.False(t, w.r.routeEligible(w.query, 71), "the change denies the route while it stands")
		w.abort()
		w.requireAbortEpoch()
		require.True(t, w.r.routeEligible(w.query, 71))
	})
}

// TestSourcePolicyAbortRestoresNoReplacement replaces the pinned pending route by a
// later UPDATE that the old policy judged too, and aborts the change.
//
// VALIDATES: a pin names one received route, so the abort does not restore another
// one under the same key.
// PREVENTS: a pin that matches by the key alone and brings back a route the
// transaction never held.
func TestSourcePolicyAbortRestoresNoReplacement(t *testing.T) {
	w := newPolicyWindow(t)
	w.prepare()
	w.apply()
	w.receive(1701, 41, 72, 0)
	w.abort()
	require.False(t, w.r.routePresent(w.query))
	require.NotContains(t, w.r.pending, w.key)
}
