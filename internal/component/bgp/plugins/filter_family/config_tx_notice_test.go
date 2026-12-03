// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package filter_family

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	"github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// acceptingNotifier is the notifier of a transaction test that does not read
// the notices: it accepts every one.
func acceptingNotifier() *filterapitest.Notifier { return &filterapitest.Notifier{} }

// familyInstanceSection defines instance A removing family, so two calls with
// different families change A's definition and nothing else.
func familyInstanceSection(family string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: policy.RootName,
		Data: `{"policy":{"family-filter":{"A":{"family":"` + family + `","action":"remove"}}}}`}}
}

// applyFamily verifies and applies sections, failing the test on a refusal.
func applyFamily(t *testing.T, tx *filterapi.DefinitionTx[familyConfigState], sections []sdk.ConfigSection) {
	t.Helper()
	if err := tx.Verify(sections); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

// installedMapIdentity answers which instance map every filter-update reads.
// publishFamilyFilters stores a fresh pointer to the map it is given, also when
// it puts the previous map back, so the map itself, not the pointer that holds
// it, says whether the previous instances are installed again.
func installedMapIdentity(t *testing.T) unsafe.Pointer {
	t.Helper()
	instances := instancesByName.Load()
	if instances == nil {
		t.Fatal("no instances installed")
	}
	return reflect.ValueOf(*instances).UnsafePointer()
}

// requireNotices fails unless the accepted notices are exactly want.
func requireNotices(t *testing.T, notifier *filterapitest.Notifier, want ...[]string) {
	t.Helper()
	got := notifier.Notices()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("notices %q, want %q", got, want)
	}
}

// TestFamilyConfigTxTellsChangedDefinitions proves AC-8 for
// bgp-filter-family: the boot install tells nothing, an apply that adds,
// changes or removes an instance tells the reactor that instance and no
// other, its rollback tells it again, and an apply that changes no instance
// tells nothing.
// VALIDATES: AC-8 sender half (spec-bgp-refresh-reapplies-export-policy).
// PREVENTS: a family-filter edit that the export watermark never sees, so a
// peer keeps routes judged by the old instance.
// Not parallel: instancesByName is package state.
func TestFamilyConfigTxTellsChangedDefinitions(t *testing.T) {
	t.Cleanup(func() { instancesByName.Store(nil) })
	notifier := &filterapitest.Notifier{}
	tx := newFamilyConfigTx(notifier)
	if err := tx.Configure(familyFilterSection("A")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	requireNotices(t, notifier)

	applyFamily(t, tx, familyFilterSection("A", "B"))
	requireNotices(t, notifier, []string{"bgp-filter-family:B"})
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	requireNotices(t, notifier, []string{"bgp-filter-family:B"}, []string{"bgp-filter-family:B"})

	applyFamily(t, tx, familyInstanceSection("ipv6/flow"))
	requireNotices(t, notifier, []string{"bgp-filter-family:B"}, []string{"bgp-filter-family:B"},
		[]string{"bgp-filter-family:A"})

	applyFamily(t, tx, withOtherPeer(t, familyInstanceSection("ipv6/flow"), "unrelated"))
	requireNotices(t, notifier, []string{"bgp-filter-family:B"}, []string{"bgp-filter-family:B"},
		[]string{"bgp-filter-family:A"})
}

// TestFamilyConfigTxRestoresOnLostNotice proves the compensation of a notice
// the reactor did not take: the previous instances are put back and told
// again, and the apply is refused; when the restoring notice fails too, the
// apply answers sdk.ErrRunningConfigLost and the rollback that repairs it
// tells the instance once more.
// VALIDATES: AC-8 compensation (a refused notice leaves no peer judging by an
// instance the reactor was not told about).
// PREVENTS: an apply that keeps a definition the reactor never heard of, or
// a repair that reinstalls the old instances silently.
// Not parallel: instancesByName is package state.
func TestFamilyConfigTxRestoresOnLostNotice(t *testing.T) {
	t.Cleanup(func() { instancesByName.Store(nil) })
	notifier := &filterapitest.Notifier{}
	tx := newFamilyConfigTx(notifier)
	if err := tx.Configure(familyFilterSection("A")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	booted := installedMapIdentity(t)

	notifier.FailNext(1)
	if err := tx.Verify(familyFilterSection("A", "B")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err := tx.Apply()
	if !errors.Is(err, filterapitest.ErrNoticeRefused) {
		t.Fatalf("apply with a refused notice: %v, want the refusal", err)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("apply with a restored definition reported the running config lost: %v", err)
	}
	if installedMapIdentity(t) != booted {
		t.Fatal("a refused notice left the new instances installed")
	}
	requireNotices(t, notifier, []string{"bgp-filter-family:B"})

	notifier.FailNext(2)
	if err := tx.Verify(familyFilterSection("A", "B")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err = tx.Apply()
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("apply with both notices refused: %v, want sdk.ErrRunningConfigLost", err)
	}
	if !errors.Is(err, filterapi.ErrDefinitionNoticeLost) {
		t.Fatalf("apply with both notices refused: %v, want filterapi.ErrDefinitionNoticeLost", err)
	}
	if n := installedInstances(t); n != 1 {
		t.Fatalf("after the lost notice: %d instances, want the 1 running", n)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("repair rollback: %v", err)
	}
	requireNotices(t, notifier, []string{"bgp-filter-family:B"}, []string{"bgp-filter-family:B"})
	if notifier.Refused() != 3 {
		t.Fatalf("refused %d notices, want 3", notifier.Refused())
	}
}

// VALIDATES: spec-bgp-export-policy-reload-readvertise AC-1 and AC-5 for
// bgp-filter-family: boot Configure plus Committed emits nothing; Apply emits
// phase "apply" synchronously; Committed emits phase "commit" once; Rollback
// emits phase "rollback" and discards pending commit state; unchanged reloads
// emit nothing.
// PREVENTS: a rolled-back family-filter reload leaking a commit-phase
// reconciliation or a committed edit failing to emit phase "commit".
// Not parallel: instancesByName is package state.
func TestFamilyConfigTxCommitAndRollback(t *testing.T) {
	t.Cleanup(func() { instancesByName.Store(nil) })
	ctx := context.Background()
	const refA, refB = "bgp-filter-family:A", "bgp-filter-family:B"

	notifier := &filterapitest.Notifier{}
	tx := newFamilyConfigTx(notifier)
	require.NoError(t, tx.Configure(familyFilterSection("A")))
	require.NoError(t, tx.Committed(ctx))
	assert.Empty(t, notifier.Events())

	// Apply emits phase "apply"; Committed emits phase "commit" once.
	applyFamily(t, tx, familyFilterSection("A", "B"))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{refB}, Phase: bgpevents.FilterDefinitionPhaseApply},
	}, notifier.Events())
	require.NoError(t, tx.Committed(ctx))
	assert.Equal(t, []bgpevents.FilterDefinitionChanged{
		{Refs: []string{refB}, Phase: bgpevents.FilterDefinitionPhaseApply},
		{Refs: []string{refB}, Phase: bgpevents.FilterDefinitionPhaseCommit},
	}, notifier.Events())
	require.NoError(t, tx.Committed(ctx))
	assert.Len(t, notifier.Events(), 2)

	// Rolled-back edit emits apply then rollback and clears pending commit.
	applyFamily(t, tx, familyInstanceSection("ipv6/flow"))
	require.NoError(t, tx.Rollback())
	require.NoError(t, tx.Committed(ctx))
	events := notifier.Events()
	require.Len(t, events, 4)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{refA, refB},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, events[2])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{refA, refB},
		Phase: bgpevents.FilterDefinitionPhaseRollback,
	}, events[3])

	// Unchanged reload emits nothing on Apply or Committed.
	applyFamily(t, tx, withOtherPeer(t, familyFilterSection("A", "B"), "unrelated"))
	require.NoError(t, tx.Committed(ctx))
	assert.Len(t, notifier.Events(), 4)
}
