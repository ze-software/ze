package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
)

// TestLearnedOnlyFinalChangeOwesNoPostCommitPass asks whether an IBGP ordinary
// destination that gains or loses its export policy, with the chain members
// unchanged, is staged for the post-commit reconciliation pass.
//
// VALIDATES: needsPostCommitExportReconcile answers false when only the
// learned final changed and both policies run the same members, in both
// directions, because reconcileExportFinalKinds already reoffered or retired
// the learned routes at apply. The first case is the shape config loading
// builds: both policies carry the implied next-hop:auto member in a library
// chain, compiled unconfigured on one side and under final accept on the other.
// PREVENTS: the post-commit pass reoffering every selected route a second
// time, which put a duplicate announcement of each learned route on the wire
// (test/plugin/bgp-best-route-needs-export-policy.ci); and the opposite
// regression, skipping the pass when a member or the local final changed too,
// which the synchronous pass does not fully cover.
func TestLearnedOnlyFinalChangeOwesNoPostCommitPass(t *testing.T) {
	const (
		ibgp     = false
		ebgp     = true
		ordinary = true
	)
	for _, tc := range []struct {
		name    string
		absent  filterapi.Policy
		accept  filterapi.Policy
		library bool
	}{
		{
			name:    "implied next-hop member in both library chains",
			absent:  setExportNextHopAuto(filterapi.Policy{}),
			accept:  setExportNextHopAuto(mustPolicy(t, nil, routepolicy.FinalAccept)),
			library: true,
		},
		{
			name:   "no member",
			absent: filterapi.Policy{},
			accept: mustPolicy(t, nil, routepolicy.FinalAccept),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.library {
				require.NotNil(t, tc.absent.Library())
				require.NotNil(t, tc.accept.Library())
				require.False(t, tc.absent.Library().SameDecisions(tc.accept.Library()),
					"the two library chains are compiled under different finals, as a reload builds them")
			}
			before := exportFinalDisposition(tc.absent, ibgp, ordinary)
			after := exportFinalDisposition(tc.accept, ibgp, ordinary)
			// An IBGP peer with no export policy sends local routes and holds
			// learned ones, so only the learned final moves.
			require.Equal(t, exportFinalKinds{local: true, learned: false}, before)
			require.Equal(t, exportFinalKinds{local: true, learned: true}, after)
			require.False(t, tc.absent.SameDecisions(tc.accept), "the two policies must differ, or the first guard answers")

			assert.False(t, needsPostCommitExportReconcile(tc.absent, tc.accept, before.changed(after), after),
				"gaining the policy: the synchronous pass already reoffered the learned routes")
			assert.False(t, needsPostCommitExportReconcile(tc.accept, tc.absent, after.changed(before), before),
				"losing the policy: the synchronous pass already retired the learned routes")
		})
	}

	t.Run("member change keeps the pass", func(t *testing.T) {
		absent := setExportNextHopAuto(filterapi.Policy{})
		rewritten := setExportNextHopSelf(mustPolicy(t, nil, routepolicy.FinalAccept))
		before := exportFinalDisposition(absent, ibgp, ordinary)
		after := exportFinalDisposition(rewritten, ibgp, ordinary)
		require.Equal(t, exportFinalKinds{learned: true}, before.changed(after))
		assert.True(t, needsPostCommitExportReconcile(absent, rewritten, before.changed(after), after),
			"local output now runs a member it did not run before, which only the post-commit pass re-evaluates")
	})

	t.Run("local final change keeps the pass", func(t *testing.T) {
		absent := setExportNextHopAuto(filterapi.Policy{})
		accept := setExportNextHopAuto(mustPolicy(t, nil, routepolicy.FinalAccept))
		// RFC 8212 Section 3: an EBGP destination with no export policy sends nothing.
		before := exportFinalDisposition(absent, ebgp, ordinary)
		after := exportFinalDisposition(accept, ebgp, ordinary)
		require.Equal(t, exportFinalKinds{local: true, learned: true}, before.changed(after))
		assert.True(t, needsPostCommitExportReconcile(absent, accept, before.changed(after), after),
			"the synchronous restoration does not reconcile bgp-rib's non-selected local rows")
	})
}
