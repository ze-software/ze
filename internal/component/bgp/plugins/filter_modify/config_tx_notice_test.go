// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package filter_modify

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// requireModifyNotices fails unless the accepted notices are exactly want.
func requireModifyNotices(t *testing.T, notifier *filterapitest.Notifier, want ...[]string) {
	t.Helper()
	got := notifier.Notices()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("notices %q, want %q", got, want)
	}
}

// applyModify verifies and applies sections, failing the test on a refusal.
func applyModify(t *testing.T, tx *filterapi.DefinitionTx[map[string]*modifyDef], sections []sdk.ConfigSection) {
	t.Helper()
	require.NoError(t, tx.Verify(sections))
	require.NoError(t, tx.Apply())
}

// TestModifyConfigTxTellsChangedDefinitions proves AC-8 for
// bgp-filter-modify: the boot install tells nothing; an apply that changes a
// definition or adds one tells the reactor that definition and no other; a
// rollback tells it again; an edit outside the definitions and a verify that
// is never applied tell nothing.
// VALIDATES: AC-8 sender half (spec-bgp-refresh-reapplies-export-policy).
// PREVENTS: a modify edit the export watermark never sees, so a peer keeps
// routes the old modifier rewrote.
// Not parallel: defsByName is package state.
func TestModifyConfigTxTellsChangedDefinitions(t *testing.T) {
	previous := defsByName.Load()
	t.Cleanup(func() { defsByName.Store(previous) })
	const incLP, moreLP = "bgp-filter-modify:INC-LP", "bgp-filter-modify:MORE-LP"
	notifier := &filterapitest.Notifier{}
	tx := newModifyConfigTx(notifier)
	require.NoError(t, tx.Configure(bgpSections(t, incrementTree("100", 50, nil))))
	requireModifyNotices(t, notifier)

	applyModify(t, tx, bgpSections(t, incrementTree("100", 30, nil)))
	requireModifyNotices(t, notifier, []string{incLP})
	require.NoError(t, tx.Rollback())
	requireModifyNotices(t, notifier, []string{incLP}, []string{incLP})

	extra := map[string]any{"MORE-LP": map[string]any{"increment": map[string]any{localPreferenceAttr: float64(10)}}}
	applyModify(t, tx, bgpSections(t, incrementTree("100", 50, extra)))
	told := [][]string{{incLP}, {incLP}, {moreLP}}
	requireModifyNotices(t, notifier, told...)

	applyModify(t, tx, withOtherPeer(t, bgpSections(t, incrementTree("100", 50, extra)), "unrelated"))
	requireModifyNotices(t, notifier, told...)

	require.NoError(t, tx.Verify(bgpSections(t, incrementTree("100", 20, extra))))
	requireModifyNotices(t, notifier, told...)
}

// TestModifyConfigTxRestoresOnLostNotice proves a notice the reactor did not
// take puts the replaced definitions back, so a route reads the modifier the
// reactor was last told about, and the apply is refused.
// VALIDATES: AC-8 compensation for bgp-filter-modify.
// PREVENTS: an apply that keeps a modifier the reactor never heard of.
// Not parallel: defsByName is package state.
func TestModifyConfigTxRestoresOnLostNotice(t *testing.T) {
	previous := defsByName.Load()
	t.Cleanup(func() { defsByName.Store(previous) })
	notifier := &filterapitest.Notifier{}
	tx := newModifyConfigTx(notifier)
	require.NoError(t, tx.Configure(bgpSections(t, incrementTree("100", 50, nil))))

	notifier.FailNext(1)
	require.NoError(t, tx.Verify(bgpSections(t, incrementTree("100", 30, nil))))
	err := tx.Apply()
	if !errors.Is(err, filterapitest.ErrNoticeRefused) {
		t.Fatalf("apply with a refused notice: %v, want the refusal", err)
	}
	require.Equal(t, []string{"local-preference increment 50"}, incLPAnswer(t), "a refused notice left the new modifier installed")
	requireModifyNotices(t, notifier, []string{"bgp-filter-modify:INC-LP"})
}

// VALIDATES: spec-bgp-export-policy-reload-readvertise AC-1 and AC-5 for
// bgp-filter-modify: boot Configure plus Committed emits nothing; Apply emits
// phase "apply" synchronously; Committed emits phase "commit" once; Rollback
// emits phase "rollback" and discards pending commit state; unchanged reloads
// emit nothing.
// PREVENTS: a rolled-back modify reload leaking a commit-phase reconciliation
// or a committed edit failing to emit phase "commit".
// Not parallel: defsByName is package state.
func TestModifyConfigTxCommitAndRollback(t *testing.T) {
	previous := defsByName.Load()
	t.Cleanup(func() { defsByName.Store(previous) })
	ctx := context.Background()
	const incLP = "bgp-filter-modify:INC-LP"

	notifier := &filterapitest.Notifier{}
	tx := newModifyConfigTx(notifier)
	require.NoError(t, tx.Configure(bgpSections(t, incrementTree("100", 50, nil))))
	require.NoError(t, tx.Committed(ctx))
	assert.Empty(t, notifier.Events())

	// Apply emits phase "apply"; Committed emits phase "commit" once.
	applyModify(t, tx, bgpSections(t, incrementTree("100", 30, nil)))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{incLP}, Phase: bgpevents.FilterDefinitionPhaseApply},
	}, notifier.Events())
	require.NoError(t, tx.Committed(ctx))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{incLP}, Phase: bgpevents.FilterDefinitionPhaseApply},
		{Refs: []string{incLP}, Phase: bgpevents.FilterDefinitionPhaseCommit},
	}, notifier.Events())
	require.NoError(t, tx.Committed(ctx))
	assert.Len(t, notifier.Events(), 2)

	// Rolled-back edit emits apply then rollback and clears pending commit.
	applyModify(t, tx, bgpSections(t, incrementTree("100", 20, nil)))
	require.NoError(t, tx.Rollback())
	require.NoError(t, tx.Committed(ctx))
	events := notifier.Events()
	require.Len(t, events, 4)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{incLP},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, events[2])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{incLP},
		Phase: bgpevents.FilterDefinitionPhaseRollback,
	}, events[3])

	// Unchanged reload emits nothing on Apply or Committed.
	applyModify(t, tx, withOtherPeer(t, bgpSections(t, incrementTree("100", 30, nil)), "unrelated"))
	require.NoError(t, tx.Committed(ctx))
	assert.Len(t, notifier.Events(), 4)
}
