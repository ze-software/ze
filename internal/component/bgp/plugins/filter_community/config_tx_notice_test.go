// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package filter_community

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// communityNotice is a bgp delivery defining community "t" as value (and "u",
// which nothing changes), tagging peer p's egress with egressTag and its
// ingress with "t" when ingress, and carrying p's blackhole agreement to the
// BLACKHOLE community when blackhole. Each argument moves one input of one
// member, so two calls differing in one argument change exactly what that
// member reads.
func communityNotice(value, egressTag string, ingress, blackhole bool) []sdk.ConfigSection {
	filter := `"egress":{"community":{"tag":["` + egressTag + `"]}}`
	if ingress {
		filter += `,"ingress":{"community":{"tag":["t"]}}`
	}
	peer := `"connection":{"remote":{"ip":"192.0.2.1"}},"filter":{` + filter + `}`
	if blackhole {
		peer += `,"blackhole":{"communities":["blackhole"]}`
	}
	return []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"filter":{` +
		`"import":{"filters":["bgp-filter-community:ingress"]},` +
		`"export":{"filters":["bgp-filter-community:egress"]}},` +
		`"community":{"standard":{"t":{"value":["` + value + `"]},"u":{"value":["65001:9"]}}},` +
		`"peer":{"p":{` + peer + `}}}}`}}
}

// applyCommunity verifies and applies sections, failing the test on a refusal.
func applyCommunity(t *testing.T, tx *filterapi.DefinitionTx[communityConfig], sections []sdk.ConfigSection) {
	t.Helper()
	if err := tx.Verify(sections); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

// requireCommunityNotices fails unless the accepted notices are exactly want.
func requireCommunityNotices(t *testing.T, notifier *filterapitest.Notifier, want ...[]string) {
	t.Helper()
	got := notifier.Notices()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("notices %q, want %q", got, want)
	}
}

// TestCommunityConfigTxTellsChangedExports proves AC-8 for
// bgp-filter-community: the boot install tells nothing; an edit of an egress
// tag list or of a community definition tells egress alone; an edit of a
// blackhole agreement tells blackhole-agreement and egress, which reads the
// agreements too; a rollback tells the same members again; an edit of only
// the ingress side, and a verify that is never applied, tell nothing.
// VALIDATES: AC-8 sender half (spec-bgp-refresh-reapplies-export-policy).
// PREVENTS: an egress or agreement edit the export watermark never sees, and
// an ingress-only edit re-judging every export route.
// Not parallel: the installed config is package state.
func TestCommunityConfigTxTellsChangedExports(t *testing.T) {
	withCleanConfig(t)
	const egress, blackhole = "bgp-filter-community:egress", "bgp-filter-community:blackhole-agreement"
	notifier := &filterapitest.Notifier{}
	tx := newCommunityConfigTx(notifier)
	if err := tx.Configure(communityNotice("65001:1", "t", false, false)); err != nil {
		t.Fatalf("configure: %v", err)
	}
	requireCommunityNotices(t, notifier)

	applyCommunity(t, tx, communityNotice("65001:1", "u", false, false))
	requireCommunityNotices(t, notifier, []string{egress})
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	requireCommunityNotices(t, notifier, []string{egress}, []string{egress})

	applyCommunity(t, tx, communityNotice("65001:2", "t", false, false))
	requireCommunityNotices(t, notifier, []string{egress}, []string{egress}, []string{egress})

	applyCommunity(t, tx, communityNotice("65001:2", "t", false, true))
	told := [][]string{{egress}, {egress}, {egress}, {blackhole, egress}}
	requireCommunityNotices(t, notifier, told...)

	applyCommunity(t, tx, communityNotice("65001:2", "t", true, true))
	requireCommunityNotices(t, notifier, told...)

	if err := tx.Verify(communityNotice("65001:3", "t", true, true)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	requireCommunityNotices(t, notifier, told...)
}

// TestCommunityConfigTxRestoresOnLostNotice proves a notice the reactor did
// not take puts the replaced config back, so the egress member reads the
// definition the reactor was last told about, and the apply is refused.
// VALIDATES: AC-8 compensation for bgp-filter-community.
// PREVENTS: an apply that keeps a community definition the reactor never
// heard of.
// Not parallel: the installed config is package state.
func TestCommunityConfigTxRestoresOnLostNotice(t *testing.T) {
	withCleanConfig(t)
	notifier := &filterapitest.Notifier{}
	tx := newCommunityConfigTx(notifier)
	if err := tx.Configure(communityNotice("65001:1", "t", false, false)); err != nil {
		t.Fatalf("configure: %v", err)
	}
	boot, err := parseStandardWire("65001:1")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	notifier.FailNext(1)
	if err := tx.Verify(communityNotice("65001:2", "t", false, false)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); !errors.Is(err, filterapitest.ErrNoticeRefused) {
		t.Fatalf("apply with a refused notice: %v, want the refusal", err)
	}
	if wire, _ := installedTagWire(t); !slices.Equal(wire, boot) {
		t.Fatalf("a refused notice left community t at %x, want the running %x", wire, boot)
	}
	requireCommunityNotices(t, notifier, []string{"bgp-filter-community:egress"})
}
