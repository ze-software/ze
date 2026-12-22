package transaction

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// TestTransaction_AnnouncePerSelector keeps lines for different peers apart.
//
// VALIDATES: the same route held for two selectors is two routes, an
// announcement to one peer keeps the withdrawal owed to the others, and a
// withdrawal from every peer cancels the route for each selector.
// PREVENTS: a route for one peer erasing another peer's route or withdrawal.
func TestTransaction_AnnouncePerSelector(t *testing.T) {
	tx := NewTransaction("batch1", allPeers)
	hop := netip.MustParseAddr("192.0.2.1")
	n := testNLRI("10.0.0.0/24")

	mustWithdraw(t, tx, n)
	mustAnnounce(t, tx, testAnnouncement("10.0.0.1", hop, n))
	mustAnnounce(t, tx, testAnnouncement("10.0.0.2", hop, n))
	if tx.Count() != 2 || tx.WithdrawalCount() != 1 {
		t.Fatalf("got %d routes and %d withdrawals, want 2 and 1", tx.Count(), tx.WithdrawalCount())
	}

	mustWithdraw(t, tx, n)
	if tx.Count() != 0 || tx.WithdrawalCount() != 1 {
		t.Fatalf("got %d routes and %d withdrawals, want 0 and 1", tx.Count(), tx.WithdrawalCount())
	}
	if lines := tx.Announcements(); len(lines) != 0 {
		t.Fatalf("a line with no route left is still held: %+v", lines)
	}
}

// TestTransaction_LineLosesReplacedRoutes keeps the rest of a line whose route
// was replaced or withdrawn.
//
// VALIDATES: each operation takes only the routes it names from an earlier line.
// PREVENTS: a replaced route being sent twice, or its neighbors being lost.
func TestTransaction_LineLosesReplacedRoutes(t *testing.T) {
	tx := NewTransaction("batch1", allPeers)
	hop := netip.MustParseAddr("192.0.2.1")
	newHop := netip.MustParseAddr("192.0.2.2")
	a, b, c := testNLRI("10.0.0.0/24"), testNLRI("10.0.1.0/24"), testNLRI("10.0.2.0/24")

	mustAnnounce(t, tx, testAnnouncement(allPeers, hop, a, b, c))
	mustAnnounce(t, tx, testAnnouncement(allPeers, newHop, b))
	mustWithdraw(t, tx, c)

	routes := heldRoutes(tx)
	if len(routes) != 2 || tx.Count() != 2 {
		t.Fatalf("got %d routes, count %d, want 2", len(routes), tx.Count())
	}
	if routes[0].nlri.String() != a.String() || routes[0].nextHop != hop {
		t.Errorf("first route = %v via %v", routes[0].nlri, routes[0].nextHop)
	}
	if routes[1].nlri.String() != b.String() || routes[1].nextHop != newHop {
		t.Errorf("second route = %v via %v", routes[1].nlri, routes[1].nextHop)
	}
}

// TestTransaction_RefusesALineWithNoRoute refuses a line that announces nothing.
//
// VALIDATES: ErrNoAnnouncement, and that nothing is held.
// PREVENTS: a line with no route staying in the commit until it ends.
func TestTransaction_RefusesALineWithNoRoute(t *testing.T) {
	tx := NewTransaction("batch1", allPeers)
	if err := tx.QueueAnnounce(Announcement{Selector: allPeers, Text: "text"}); !errors.Is(err, ErrNoAnnouncement) {
		t.Fatalf("QueueAnnounce: %v, want ErrNoAnnouncement", err)
	}
	if lines := tx.Announcements(); len(lines) != 0 {
		t.Fatalf("the refused line is held: %+v", lines)
	}
}

// TestTransaction_HoldsNoMoreThanItsBound refuses an operation past the bound.
//
// VALIDATES: heldRoutesMax counts announcements and withdrawals together, a
// replacement at the bound still fits, and heldTextOctetsMax bounds the text
// and is given back when a line is dropped.
// PREVENTS: a commit nobody ends growing the daemon without limit.
func TestTransaction_HoldsNoMoreThanItsBound(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	routes := make([]nlri.NLRI, 0, heldRoutesMax-1)
	for i := range heldRoutesMax - 1 {
		addr := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})
		routes = append(routes, nlri.NewINET(family.IPv4Unicast, netip.PrefixFrom(addr, 32), 0, false))
	}
	tx := NewTransaction("full", allPeers)
	mustAnnounce(t, tx, testAnnouncement(allPeers, hop, routes...))
	mustWithdraw(t, tx, testNLRI("192.0.2.0/24"))

	if err := tx.QueueAnnounce(testRoute("198.51.100.0/24")); !errors.Is(err, ErrCommitFull) {
		t.Errorf("announce past the bound: %v, want ErrCommitFull", err)
	}
	if err := tx.QueueWithdraw(testNLRI("198.51.100.0/24")); !errors.Is(err, ErrCommitFull) {
		t.Errorf("withdraw past the bound: %v, want ErrCommitFull", err)
	}
	mustAnnounce(t, tx, testAnnouncement(allPeers, hop, routes[0]))
	if tx.TotalCount() != heldRoutesMax {
		t.Errorf("holds %d operations, want %d", tx.TotalCount(), heldRoutesMax)
	}

	text := NewTransaction("text", allPeers)
	long := testRoute("10.0.0.0/24")
	long.Text = strings.Repeat("x", heldTextOctetsMax-len(long.Selector))
	mustAnnounce(t, text, long)
	if err := text.QueueAnnounce(testRoute("10.0.1.0/24")); !errors.Is(err, ErrCommitFull) {
		t.Errorf("text past the bound: %v, want ErrCommitFull", err)
	}
	mustWithdraw(t, text, testNLRI("10.0.0.0/24"))
	mustAnnounce(t, text, testRoute("10.0.1.0/24"))
}

// TestCommitManager_EndAt refuses a commit that changed after it was read.
//
// VALIDATES: EndAt keeps a changed commit open, ends an unchanged one, and a
// commit that ended or was rolled back takes no further route.
// PREVENTS: a route nobody judged being sent, and a route answered as held by a
// commit that will never send it.
func TestCommitManager_EndAt(t *testing.T) {
	cm := NewCommitManager()
	open := func(name string) *Transaction {
		t.Helper()
		if err := cm.Start(name, allPeers); err != nil {
			t.Fatalf("Start: %v", err)
		}
		tx, err := cm.Get(name)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		return tx
	}

	tx := open("batch1")
	mustAnnounce(t, tx, testRoute("10.0.0.0/24"))
	_, _, revision := tx.Held()
	mustAnnounce(t, tx, testRoute("10.0.1.0/24"))
	if err := cm.EndAt(tx, revision); !errors.Is(err, ErrCommitChanged) {
		t.Fatalf("EndAt over a changed commit: %v, want ErrCommitChanged", err)
	}
	if _, err := cm.Get("batch1"); err != nil {
		t.Fatalf("the refused commit is gone: %v", err)
	}

	_, _, revision = tx.Held()
	if err := cm.EndAt(tx, revision); err != nil {
		t.Fatalf("EndAt: %v", err)
	}
	if err := cm.EndAt(tx, revision); !errors.Is(err, ErrCommitNotFound) {
		t.Errorf("second EndAt: %v, want ErrCommitNotFound", err)
	}

	rolledBack := open("batch2")
	if _, err := cm.Rollback("batch2"); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	for _, closed := range []*Transaction{tx, rolledBack} {
		if err := closed.QueueAnnounce(testRoute("10.0.2.0/24")); !errors.Is(err, ErrCommitClosed) {
			t.Errorf("announce to closed commit %s: %v, want ErrCommitClosed", closed.Name(), err)
		}
		if err := closed.QueueWithdraw(testNLRI("10.0.2.0/24")); !errors.Is(err, ErrCommitClosed) {
			t.Errorf("withdraw to closed commit %s: %v, want ErrCommitClosed", closed.Name(), err)
		}
	}
}
