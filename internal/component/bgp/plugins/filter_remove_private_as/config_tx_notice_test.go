// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package filter_remove_private_as

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// replacingSection defines A replacing private ASNs with the peer AS, and B
// stripping them: A's definition differs from definitionsSection("A", "B").
func replacingSection() []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: policy.RootName,
		Data: `{"policy":{"remove-private-as":{"A":{"replace-with":"` + removeModePeerASText + `"},"B":{}}}}`}}
}

// applyRemovePrivateAS verifies and applies sections, failing the test on a
// refusal.
func applyRemovePrivateAS(t *testing.T, tx *sdk.ConfigTx[map[string]*removePrivateASDef], sections []sdk.ConfigSection) {
	t.Helper()
	if err := tx.Verify(sections); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

// requireRemovePrivateASNotices fails unless the accepted notices are exactly
// want.
func requireRemovePrivateASNotices(t *testing.T, notifier *filterapitest.Notifier, want ...[]string) {
	t.Helper()
	got := notifier.Notices()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("notices %q, want %q", got, want)
	}
}

// TestRemovePrivateASConfigTxTellsChangedDefinitions proves AC-8 for
// bgp-filter-remove-private-as: the boot install tells nothing; an apply that
// adds, re-parameterizes or removes a definition tells the reactor that
// definition and no other; a rollback tells it again; a verify that is never
// applied tells nothing.
// VALIDATES: AC-8 sender half (spec-bgp-refresh-reapplies-export-policy).
// PREVENTS: a remove-private-as edit the export watermark never sees.
// Not parallel: defsByName is package state.
func TestRemovePrivateASConfigTxTellsChangedDefinitions(t *testing.T) {
	t.Cleanup(func() { defsByName.Store(nil) })
	const a, b = "bgp-filter-remove-private-as:A", "bgp-filter-remove-private-as:B"
	notifier := &filterapitest.Notifier{}
	tx := newRemovePrivateASConfigTx(notifier)
	if err := tx.Configure(definitionsSection("A")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	requireRemovePrivateASNotices(t, notifier)

	applyRemovePrivateAS(t, tx, definitionsSection("A", "B"))
	requireRemovePrivateASNotices(t, notifier, []string{b})
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	requireRemovePrivateASNotices(t, notifier, []string{b}, []string{b})

	applyRemovePrivateAS(t, tx, definitionsSection("A", "B"))
	applyRemovePrivateAS(t, tx, replacingSection())
	told := [][]string{{b}, {b}, {b}, {a}}
	requireRemovePrivateASNotices(t, notifier, told...)

	if err := tx.Verify(definitionsSection("A")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	requireRemovePrivateASNotices(t, notifier, told...)

	applyRemovePrivateAS(t, tx, definitionsSection("B"))
	requireRemovePrivateASNotices(t, notifier, append(told, []string{a})...)
}

// TestRemovePrivateASConfigTxRestoresOnLostNotice proves a notice the reactor
// did not take puts the replaced definitions back and refuses the apply.
// VALIDATES: AC-8 compensation for bgp-filter-remove-private-as.
// PREVENTS: an apply that keeps a definition the reactor never heard of.
// Not parallel: defsByName is package state.
func TestRemovePrivateASConfigTxRestoresOnLostNotice(t *testing.T) {
	t.Cleanup(func() { defsByName.Store(nil) })
	notifier := &filterapitest.Notifier{}
	tx := newRemovePrivateASConfigTx(notifier)
	if err := tx.Configure(definitionsSection("A")); err != nil {
		t.Fatalf("configure: %v", err)
	}

	notifier.FailNext(1)
	if err := tx.Verify(definitionsSection("A", "B")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); !errors.Is(err, filterapitest.ErrNoticeRefused) {
		t.Fatalf("apply with a refused notice: %v, want the refusal", err)
	}
	if n := installedDefinitions(t); n != 1 {
		t.Fatalf("a refused notice left %d definitions installed, want the 1 running", n)
	}
	requireRemovePrivateASNotices(t, notifier, []string{"bgp-filter-remove-private-as:B"})
}
