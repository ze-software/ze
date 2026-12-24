// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: config_tx.go -- roleConfigTx, changedRoleExports, committed
// Related: config_tx_notice_test.go -- AC-8 synchronous apply/rollback watermark notices

package role

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

// VALIDATES: spec-bgp-export-policy-reload-readvertise AC-1 and AC-5 for
// bgp-role: boot Configure plus Committed emits nothing; Apply emits phase
// "apply" synchronously for bgp-role:otc-egress and bgp-role:upstream-asn;
// OnConfigCommitted prunes removed peers' learned roles and emits phase
// "commit" once (retaining learned roles of kept peers); Rollback emits phase
// "rollback" and discards pending commit state so a later Committed emits
// nothing; strict-only and unchanged reloads emit nothing.
// PREVENTS: a rolled-back role edit leaking a commit-phase reconciliation, a
// committed export or transit-asns edit failing to trigger reconciliation, or
// wiring Committed breaking learned-role pruning.
// Not parallel: the tests share one run (run_fixture_test.go).
func TestRoleFilterDefinitionCommitAndRollback(t *testing.T) {
	resetRoleState(t)
	t.Cleanup(func() { testRun.upstreamASNs.Store(nil) })

	notifier := &filterapitest.Notifier{}
	tx := newRoleConfigTx(notifier)
	require.NoError(t, tx.configure(roleNoticeSections("false", `["unknown"]`, "64700")))
	require.NoError(t, tx.committed("tx-boot"))
	assert.Empty(t, notifier.Events(), "boot configure must emit nothing")

	// Record a learned role on edge so we verify kept peers keep learned roles
	// across committed export edits.
	setFilterRemoteRole("192.0.2.1", "", roleProvider)

	// 1. Committed role export edit emits apply then commit once for otc-egress.
	require.NoError(t, tx.tx.Verify(roleNoticeSections("false", `["peer"]`, "64700")))
	require.NoError(t, tx.tx.Apply())
	require.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{otcEgressRef}, Phase: bgpevents.FilterDefinitionPhaseApply},
	}, notifier.Events())

	require.NoError(t, tx.committed("tx-1"))
	require.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{otcEgressRef}, Phase: bgpevents.FilterDefinitionPhaseApply},
		{Refs: []string{otcEgressRef}, Phase: bgpevents.FilterDefinitionPhaseCommit},
	}, notifier.Events())

	// Second committed call is a no-op, and kept peer's learned role survives.
	require.NoError(t, tx.committed("tx-1-dup"))
	assert.Len(t, notifier.Events(), 2)
	_, learned := getFilterConfig("192.0.2.1", "", "")
	assert.Equal(t, roleProvider, learned, "kept peer must retain its learned role")

	// 2. Committed transit-asns edit emits apply then commit for upstream-asn.
	require.NoError(t, tx.tx.Verify(roleNoticeSections("false", `["peer"]`, "64701")))
	require.NoError(t, tx.tx.Apply())
	require.NoError(t, tx.committed("tx-2"))
	events := notifier.Events()
	require.Len(t, events, 4)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{upstreamASNRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, events[2])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{upstreamASNRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	}, events[3])

	// 3. Rolled-back edit of both export and transit-asns emits apply then
	// rollback and discards pending commit state.
	require.NoError(t, tx.tx.Verify(roleNoticeSections("false", `["unknown"]`, "64702")))
	require.NoError(t, tx.tx.Apply())
	require.NoError(t, tx.tx.Rollback())
	require.NoError(t, tx.committed("tx-3"))
	events = notifier.Events()
	require.Len(t, events, 6)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{otcEgressRef, upstreamASNRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, events[4])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{otcEgressRef, upstreamASNRef},
		Phase: bgpevents.FilterDefinitionPhaseRollback,
	}, events[5])

	// 4. Strict-only edit emits nothing on Apply or Committed.
	require.NoError(t, tx.tx.Verify(roleNoticeSections("true", `["peer"]`, "64701")))
	require.NoError(t, tx.tx.Apply())
	require.NoError(t, tx.committed("tx-4"))
	assert.Len(t, notifier.Events(), 6)

	// 5. Removing a configured peer prunes its learned role AND emits commit
	// for otc-egress on OnConfigCommitted.
	txRemove := newRoleConfigTx(notifier)
	require.NoError(t, txRemove.configure(roleTxSections("false", `["default"]`, true, false)))
	setFilterRemoteRole("192.0.2.2", "", rolePeer)

	require.NoError(t, txRemove.tx.Verify(roleTxSections("false", `["default"]`, false, false)))
	require.NoError(t, txRemove.tx.Apply())
	require.NoError(t, txRemove.committed("tx-5"))
	_, pruned := getFilterConfig("192.0.2.2", "", "")
	assert.Empty(t, pruned, "committed removal must prune the removed peer's learned role")
	events = notifier.Events()
	require.Len(t, events, 8)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{otcEgressRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, events[6])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{otcEgressRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	}, events[7])

	// Direct Committed on underlying DefinitionTx after drain is a no-op.
	require.NoError(t, txRemove.tx.Committed(context.Background()))
	assert.Len(t, notifier.Events(), 8)
}
