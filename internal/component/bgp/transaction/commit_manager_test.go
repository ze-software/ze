package transaction

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// testRoute creates a one-route announcement to every peer.
func testRoute(prefix string) Announcement {
	return testPath(testNLRI(prefix), netip.MustParseAddr("1.2.3.4"))
}

// testPath creates an announcement of n to every peer.
func testPath(n nlri.NLRI, nextHop netip.Addr) Announcement {
	return testAnnouncement(allPeers, nextHop, n)
}

// testAnnouncement creates an announcement of routes sharing one next hop.
func testAnnouncement(selector string, nextHop netip.Addr, routes ...nlri.NLRI) Announcement {
	return Announcement{
		Selector: selector,
		Text:     "text",
		Groups: []bgptypes.NLRIGroup{{
			Family:   routes[0].Family(),
			Announce: routes,
			NextHop:  bgptypes.NewNextHopExplicit(nextHop),
		}},
	}
}

// mustAnnounce queues a, and fails the test when the transaction refuses it.
func mustAnnounce(t *testing.T, tx *Transaction, a Announcement) {
	t.Helper()
	if err := tx.QueueAnnounce(a); err != nil {
		t.Fatalf("QueueAnnounce: %v", err)
	}
}

// mustWithdraw queues the withdrawal of n, and fails the test when it is refused.
func mustWithdraw(t *testing.T, tx *Transaction, n nlri.NLRI) {
	t.Helper()
	if err := tx.QueueWithdraw(n); err != nil {
		t.Fatalf("QueueWithdraw: %v", err)
	}
}

// heldRoute is one route a transaction holds, with the next hop of its line.
type heldRoute struct {
	nlri    nlri.NLRI
	nextHop netip.Addr
}

// heldRoutes flattens the held lines in send order.
func heldRoutes(tx *Transaction) []heldRoute {
	var routes []heldRoute
	for _, line := range tx.Announcements() {
		for i := range line.Groups {
			for _, n := range line.Groups[i].Announce {
				routes = append(routes, heldRoute{nlri: n, nextHop: line.Groups[i].NextHop.Addr})
			}
		}
	}
	return routes
}

// testNLRI creates a test NLRI for a given prefix string.
func testNLRI(prefix string) nlri.NLRI {
	p := netip.MustParsePrefix(prefix)
	fam := family.IPv4Unicast
	return nlri.NewINET(fam, p, 0, false)
}

// TestTransaction_QueueAnnounce verifies route queuing in transactions.
//
// VALIDATES: Routes are queued and retrievable.
// PREVENTS: Routes being lost or duplicated.
func TestTransaction_QueueAnnounce(t *testing.T) {
	tx := NewTransaction("batch1", "*")

	route := testRoute("10.0.0.0/24")
	mustAnnounce(t, tx, route)

	if tx.Count() != 1 {
		t.Errorf("expected 1 route, got %d", tx.Count())
	}

	routes := heldRoutes(tx)
	if len(routes) != 1 {
		t.Errorf("expected 1 route held, got %d", len(routes))
	}
}

// TestTransaction_QueueWithdraw verifies withdrawal queuing.
//
// VALIDATES: Withdrawals are queued correctly.
// PREVENTS: Withdrawals being lost.
func TestTransaction_QueueWithdraw(t *testing.T) {
	tx := NewTransaction("batch1", "*")

	n := testNLRI("10.0.0.0/24")
	mustWithdraw(t, tx, n)

	if tx.WithdrawalCount() != 1 {
		t.Errorf("expected 1 withdrawal, got %d", tx.WithdrawalCount())
	}
}

// TestTransaction_AnnounceThenWithdraw verifies announce+withdraw cancellation.
//
// VALIDATES: Withdraw cancels preceding announce for same prefix.
// PREVENTS: Sending announce then immediate withdraw (wasted traffic).
func TestTransaction_AnnounceThenWithdraw(t *testing.T) {
	tx := NewTransaction("batch1", "*")

	route := testRoute("10.0.0.0/24")
	mustAnnounce(t, tx, route)
	if tx.Count() != 1 {
		t.Fatalf("expected 1 route after announce")
	}

	n := testNLRI("10.0.0.0/24")
	mustWithdraw(t, tx, n)

	// Announce should be canceled, net result is just withdrawal
	if tx.Count() != 0 {
		t.Errorf("expected 0 routes after withdraw canceled announce, got %d", tx.Count())
	}
	if tx.WithdrawalCount() != 1 {
		t.Errorf("expected 1 withdrawal, got %d", tx.WithdrawalCount())
	}
}

// TestTransaction_ReplaceAnnounce verifies duplicate announce replacement.
//
// VALIDATES: Second announce for same prefix replaces first.
// PREVENTS: Duplicate routes in transaction.
func TestTransaction_ReplaceAnnounce(t *testing.T) {
	tx := NewTransaction("batch1", "*")

	route1 := testRoute("10.0.0.0/24")
	route2 := testRoute("10.0.0.0/24") // Same prefix, different route object

	mustAnnounce(t, tx, route1)
	mustAnnounce(t, tx, route2)

	if tx.Count() != 1 {
		t.Errorf("expected 1 route after replacement, got %d", tx.Count())
	}
}

// TestTransaction_AddPathPreservation keeps distinct paths and replaces only the same path.
func TestTransaction_AddPathPreservation(t *testing.T) {
	tests := []struct {
		name   string
		family family.Family
		prefix string
	}{
		{name: "IPv4", family: family.IPv4Unicast, prefix: "10.0.0.0/24"},
		{name: "IPv6", family: family.IPv6Unicast, prefix: "2001:db8::/64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prefix := netip.MustParsePrefix(tt.prefix)
			nextHop := netip.MustParseAddr("192.0.2.1")
			replacementHop := netip.MustParseAddr("192.0.2.2")
			tx := NewTransaction("paths", "*")
			for _, pathID := range []uint32{0xffffffff, 256, 0, 7} {
				n := nlri.NewINET(tt.family, prefix, pathID, true)
				mustAnnounce(t, tx, testPath(n, nextHop))
			}
			replacement := nlri.NewINET(tt.family, prefix, 0, false)
			mustAnnounce(t, tx, testPath(replacement, replacementHop))

			routes := heldRoutes(tx)
			wantIDs := []uint32{0xffffffff, 256, 7, 0}
			if len(routes) != len(wantIDs) {
				t.Fatalf("got %d paths, want %d", len(routes), len(wantIDs))
			}
			for i, route := range routes {
				if got := route.nlri.PathID(); got != wantIDs[i] {
					t.Errorf("path %d: got ID %d, want %d", i, got, wantIDs[i])
				}
				wantHop := nextHop
				if wantIDs[i] == 0 {
					wantHop = replacementHop
				}
				if got := route.nextHop; got != wantHop {
					t.Errorf("path %d: got next hop %v, want %v", wantIDs[i], got, wantHop)
				}
			}
		})
	}
}

// TestTransaction_AddPathCancellation isolates withdrawals and reannouncements by path ID.
func TestTransaction_AddPathCancellation(t *testing.T) {
	tx := NewTransaction("paths", "*")
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	nextHop := netip.MustParseAddr("192.0.2.1")
	for _, pathID := range []uint32{0, 7, 8} {
		n := nlri.NewINET(family.IPv4Unicast, prefix, pathID, true)
		mustAnnounce(t, tx, testPath(n, nextHop))
	}
	mustWithdraw(t, tx, nlri.NewINET(family.IPv4Unicast, prefix, 7, true))
	mustWithdraw(t, tx, nlri.NewINET(family.IPv4Unicast, prefix, 9, true))
	routes := heldRoutes(tx)
	if len(routes) != 2 {
		t.Fatalf("got %d announcements after withdrawal, want 2", len(routes))
	}
	if routes[0].nlri.PathID() != 0 || routes[1].nlri.PathID() != 8 {
		t.Fatal("withdrawal canceled a different path")
	}
	withdrawals := tx.Withdrawals()
	if len(withdrawals) != 2 {
		t.Fatalf("got %d withdrawals, want 2", len(withdrawals))
	}
	if withdrawals[0].PathID() != 7 || withdrawals[1].PathID() != 9 {
		t.Fatal("withdrawals lost their path identities")
	}

	reannounced := nlri.NewINET(family.IPv4Unicast, prefix, 7, true)
	mustAnnounce(t, tx, testPath(reannounced, nextHop))
	mustWithdraw(t, tx, nlri.NewINET(family.IPv4Unicast, prefix, 9, true))
	// The commit sends its withdrawals first, and WriteNLRI writes one that
	// carries no identifier as path zero, or as the bare prefix where the session
	// has no ADD-PATH. Paths 8 and 7 would be announced after it either way, so it
	// is refused and takes nothing.
	_, _, before := tx.Held()
	if err := tx.QueueWithdraw(nlri.NewINET(family.IPv4Unicast, prefix, 0, false)); !errors.Is(err, ErrWithdrawPath) {
		t.Fatalf("withdrawal with no identifier beside paths 8 and 7: %v, want ErrWithdrawPath", err)
	}
	if _, _, after := tx.Held(); after != before {
		t.Fatalf("the refused withdrawal changed the commit: revision %d to %d", before, after)
	}
	if routes = heldRoutes(tx); len(routes) != 3 {
		t.Fatalf("the refused withdrawal left %d announcements, want 3", len(routes))
	}
	mustWithdraw(t, tx, nlri.NewINET(family.IPv4Unicast, prefix, 0, true))
	routes = heldRoutes(tx)
	if len(routes) != 2 {
		t.Fatalf("got %d announcements after reannouncement, want 2", len(routes))
	}
	if routes[0].nlri.PathID() != 8 || routes[1].nlri.PathID() != 7 {
		t.Fatal("reannouncement or path-zero withdrawal changed another path")
	}
	withdrawals = tx.Withdrawals()
	if len(withdrawals) != 2 {
		t.Fatalf("got %d withdrawals after reannouncement, want 2", len(withdrawals))
	}
	if withdrawals[0].PathID() != 0 || withdrawals[1].PathID() != 9 {
		t.Fatal("reannouncement canceled a different withdrawal")
	}

	// A withdrawal with no identifier names path zero, so it cancels an
	// announcement that says path zero explicitly.
	zero := NewTransaction("path-zero", "*")
	mustAnnounce(t, zero, testPath(nlri.NewINET(family.IPv4Unicast, prefix, 0, true), nextHop))
	mustWithdraw(t, zero, nlri.NewINET(family.IPv4Unicast, prefix, 0, false))
	if routes = heldRoutes(zero); len(routes) != 0 {
		t.Fatalf("got %d announcements after the plain withdrawal of path zero, want 0", len(routes))
	}
	withdrawals = zero.Withdrawals()
	if len(withdrawals) != 1 {
		t.Fatalf("got %d withdrawals of path zero, want 1", len(withdrawals))
	}
	if withdrawals[0].PathID() != 0 {
		t.Fatalf("withdrawal names path %d, want 0", withdrawals[0].PathID())
	}
}

// TestTransaction_RouteOrder keeps the send order the order the lines were queued.
//
// VALIDATES: the held lines come back in queue order on every read.
// PREVENTS: map iteration choosing which of two overlapping lines a peer keeps,
// since the last one sent is the one it holds.
func TestTransaction_RouteOrder(t *testing.T) {
	for _, pathIDs := range [][]uint32{{2, 0, 1}, {1, 2, 0}, {0, 1, 2}} {
		tx := NewTransaction("paths", "*")
		prefix := netip.MustParsePrefix("10.0.0.0/24")
		nextHop := netip.MustParseAddr("192.0.2.1")
		for _, pathID := range pathIDs {
			n := nlri.NewINET(family.IPv4Unicast, prefix, pathID, true)
			mustAnnounce(t, tx, testPath(n, nextHop))
		}
		for range 10 {
			routes := heldRoutes(tx)
			if len(routes) != 3 {
				t.Fatalf("got %d paths, want 3", len(routes))
			}
			for i, route := range routes {
				if got := route.nlri.PathID(); got != pathIDs[i] {
					t.Fatalf("input %v: path %d has ID %d", pathIDs, i, got)
				}
			}
		}
	}
}

// TestCommitManager_StartAndGet verifies basic commit lifecycle.
//
// VALIDATES: Can start and retrieve commits by name.
// PREVENTS: Lost commits, wrong commit returned.
func TestCommitManager_StartAndGet(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "*"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	tx, err := cm.Get("batch1")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	if tx.Name() != "batch1" {
		t.Errorf("expected name 'batch1', got %q", tx.Name())
	}

	if tx.PeerSelector() != "*" {
		t.Errorf("expected peer selector '*', got %q", tx.PeerSelector())
	}
}

// TestCommitManager_DuplicateStart verifies duplicate name rejection.
//
// VALIDATES: Cannot start commit with same name twice.
// PREVENTS: Overwriting active commits.
func TestCommitManager_DuplicateStart(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "*"); err != nil {
		t.Fatalf("first Start failed: %v", err)
	}

	err := cm.Start("batch1", "*")
	if err == nil {
		t.Error("expected error for duplicate start, got nil")
	}
}

// TestCommitManager_ConcurrentCommits verifies multiple concurrent commits.
//
// VALIDATES: Multiple commits can be active simultaneously.
// PREVENTS: Commits interfering with each other.
func TestCommitManager_ConcurrentCommits(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "*"); err != nil {
		t.Fatalf("Start batch1 failed: %v", err)
	}
	if err := cm.Start("batch2", "192.168.1.1"); err != nil {
		t.Fatalf("Start batch2 failed: %v", err)
	}

	// Verify both accessible
	tx1, err := cm.Get("batch1")
	if err != nil {
		t.Fatalf("Get batch1 failed: %v", err)
	}
	tx2, err := cm.Get("batch2")
	if err != nil {
		t.Fatalf("Get batch2 failed: %v", err)
	}

	// Verify they're different
	if tx1.Name() == tx2.Name() {
		t.Error("batch1 and batch2 should be different")
	}

	// Queue routes to each
	mustAnnounce(t, tx1, testRoute("10.0.0.0/24"))
	mustAnnounce(t, tx2, testRoute("10.1.0.0/24"))

	// Verify routes stayed separate
	if tx1.Count() != 1 || tx2.Count() != 1 {
		t.Errorf("expected 1 route each, got tx1=%d tx2=%d", tx1.Count(), tx2.Count())
	}
}

// TestCommitManager_End verifies commit removal.
//
// VALIDATES: EndAt removes the commit and leaves its routes to the caller.
// PREVENTS: Zombie commits, lost route data.
func TestCommitManager_End(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "*"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	tx, err := cm.Get("batch1")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	// Queue a route
	mustAnnounce(t, tx, testRoute("10.0.0.0/24"))

	// The ended transaction still answers its route
	_, _, revision := tx.Held()
	if err := cm.EndAt(tx, revision); err != nil {
		t.Fatalf("EndAt failed: %v", err)
	}

	if tx.Count() != 1 {
		t.Errorf("ended transaction should have 1 route, got %d", tx.Count())
	}

	// Commit should no longer exist
	if _, err := cm.Get("batch1"); err == nil {
		t.Error("expected error getting ended commit, got nil")
	}
}

// TestCommitManager_Rollback verifies discard functionality.
//
// VALIDATES: Rollback removes commit and returns discard count.
// PREVENTS: Routes being sent after rollback.
func TestCommitManager_Rollback(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "*"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	tx, _ := cm.Get("batch1")
	mustAnnounce(t, tx, testRoute("10.0.0.0/24"))

	discarded, err := cm.Rollback("batch1")
	if err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}

	if discarded != 1 {
		t.Errorf("expected 1 discarded, got %d", discarded)
	}

	// Commit should no longer exist
	if _, err := cm.Get("batch1"); err == nil {
		t.Error("expected error getting rolled back commit, got nil")
	}
}

// TestCommitManager_List verifies listing active commits.
//
// VALIDATES: List returns all active commit names.
// PREVENTS: Missing commits in list.
func TestCommitManager_List(t *testing.T) {
	cm := NewCommitManager()

	// Empty list
	if len(cm.List()) != 0 {
		t.Error("expected empty list initially")
	}

	_ = cm.Start("batch1", "*")
	_ = cm.Start("batch2", "*")

	list := cm.List()
	if len(list) != 2 {
		t.Errorf("expected 2 commits in list, got %d", len(list))
	}

	// Should contain both names (order not guaranteed)
	found := make(map[string]bool)
	for _, name := range list {
		found[name] = true
	}
	if !found["batch1"] || !found["batch2"] {
		t.Errorf("list should contain batch1 and batch2, got %v", list)
	}
}

// TestCommitManager_GetNotFound verifies error for missing commit.
//
// VALIDATES: Get returns error for non-existent commit.
// PREVENTS: Nil pointer dereference.
func TestCommitManager_GetNotFound(t *testing.T) {
	cm := NewCommitManager()

	_, err := cm.Get("nonexistent")
	if err == nil {
		t.Error("expected error for non-existent commit")
	}
}

// TestCommitManager_EmptyName verifies rejection of empty names.
//
// VALIDATES: Empty commit name is rejected.
// PREVENTS: Unnamed commits that can't be referenced.
func TestCommitManager_EmptyName(t *testing.T) {
	cm := NewCommitManager()

	err := cm.Start("", "*")
	if err == nil {
		t.Error("expected error for empty commit name")
	}
}

// TestTransaction_Families verifies family tracking.
//
// VALIDATES: Families returns unique families with routes.
// PREVENTS: Missing family in EOR.
func TestTransaction_Families(t *testing.T) {
	tx := NewTransaction("batch1", "*")

	// Add IPv4 route
	mustAnnounce(t, tx, testRoute("10.0.0.0/24"))

	families := tx.Families()
	if len(families) != 1 {
		t.Errorf("expected 1 family, got %d", len(families))
	}
}

// TestCommitManager_OpenCommits verifies OpenCommits reports sorted open
// transactions with injectable-clock age and queued operation count.
//
// VALIDATES: AC-37 CommitManager snapshot API (name, age, queued count).
// PREVENTS: nondeterministic ordering or stale queued counts in open-commit doctor checks.
func TestCommitManager_OpenCommits(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cm := NewCommitManagerWithClock(func() time.Time { return now })

	if got := cm.OpenCommits(); len(got) != 0 {
		t.Fatalf("empty manager OpenCommits = %v, want empty", got)
	}

	if err := cm.Start("zeta", "192.0.2.1"); err != nil {
		t.Fatalf("start zeta: %v", err)
	}
	txZeta, err := cm.Get("zeta")
	if err != nil {
		t.Fatalf("get zeta: %v", err)
	}
	mustAnnounce(t, txZeta, testRoute("10.0.0.0/24"))
	mustWithdraw(t, txZeta, testNLRI("10.0.1.0/24"))

	now = now.Add(90 * time.Second)
	if err := cm.Start("alpha", "*"); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	now = now.Add(30 * time.Second)

	open := cm.OpenCommits()
	if len(open) != 2 {
		t.Fatalf("len(OpenCommits) = %d, want 2", len(open))
	}
	if open[0].Name != "alpha" || open[0].Age != 30*time.Second || open[0].Queued != 0 {
		t.Errorf("open[0] = %+v, want alpha age 30s queued 0", open[0])
	}
	if open[1].Name != "zeta" || open[1].Age != 2*time.Minute || open[1].Queued != 2 || open[1].PeerSelector != "192.0.2.1" {
		t.Errorf("open[1] = %+v, want zeta age 2m queued 2 peer 192.0.2.1", open[1])
	}
}
