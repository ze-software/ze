package transaction

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// openCommit starts a commit of cm and answers it.
func openCommit(t *testing.T, cm *CommitManager, name, peerSelector string) *Transaction {
	t.Helper()
	if err := cm.Start(name, peerSelector); err != nil {
		t.Fatalf("Start %s: %v", name, err)
	}
	tx, err := cm.Get(name)
	if err != nil {
		t.Fatalf("Get %s: %v", name, err)
	}
	return tx
}

// TestCommitManager_BoundsTheOpenCommitsTogether fills the bound with one commit
// and offers a route to another.
//
// VALIDATES: the routes and the text of every open commit count against one
// bound, and a withdrawal that cancels a line, a rollback and an end each give
// back exactly what they free.
// PREVENTS: memory without limit held through many commits, and a bound that
// shrinks with each commit that ends.
func TestCommitManager_BoundsTheOpenCommitsTogether(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	routes := make([]nlri.NLRI, 0, heldRoutesMax)
	for i := range heldRoutesMax {
		addr := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})
		routes = append(routes, nlri.NewINET(family.IPv4Unicast, netip.PrefixFrom(addr, 32), 0, false))
	}
	long := testRoute("10.0.0.0/24")
	long.Text = strings.Repeat("x", heldTextOctetsMax-len(long.Selector))
	fills := map[string]Announcement{
		"routes": testAnnouncement(allPeers, hop, routes...),
		"text":   long,
	}
	releases := map[string]func(*testing.T, *CommitManager, *Transaction){
		"rollback": func(t *testing.T, cm *CommitManager, tx *Transaction) {
			t.Helper()
			if _, err := cm.Rollback(tx.Name()); err != nil {
				t.Fatalf("Rollback: %v", err)
			}
		},
		"end": func(t *testing.T, cm *CommitManager, tx *Transaction) {
			t.Helper()
			_, _, revision := tx.Held()
			if err := cm.EndAt(tx, revision); err != nil {
				t.Fatalf("EndAt: %v", err)
			}
		},
	}
	for what, fill := range fills {
		for how, release := range releases {
			t.Run(what+" "+how, func(t *testing.T) {
				cm := NewCommitManager()
				other := openCommit(t, cm, "other", allPeers)
				for round := range 2 {
					full := openCommit(t, cm, "full-"+strconv.Itoa(round), allPeers)
					mustAnnounce(t, full, fill)
					if err := other.QueueAnnounce(testRoute("198.51.100.0/24")); !errors.Is(err, ErrCommitFull) {
						t.Fatalf("round %d: announce past the shared bound: %v, want ErrCommitFull", round, err)
					}
					release(t, cm, full)
					mustAnnounce(t, other, testRoute("198.51.100.0/24"))
					// The withdrawal takes the route back and is one route
					// itself, so the commit is rolled back for the next round.
					mustWithdraw(t, other, testNLRI("198.51.100.0/24"))
					if _, err := cm.Rollback("other"); err != nil {
						t.Fatalf("Rollback: %v", err)
					}
					if cm.budget.held != (holding{}) {
						t.Fatalf("round %d: no commit is open and the budget holds %+v", round, cm.budget.held)
					}
					other = openCommit(t, cm, "other", allPeers)
				}
			})
		}
	}
}

// TestCommitManager_BudgetFollowsTheOperations compares the budget with what
// the commit holds after each kind of operation.
//
// VALIDATES: a replacement, a cancellation and a repeated withdrawal leave the
// budget equal to the held routes and text.
// PREVENTS: a bound reached by routes no commit holds any more.
func TestCommitManager_BudgetFollowsTheOperations(t *testing.T) {
	cm := NewCommitManager()
	tx := openCommit(t, cm, "batch1", allPeers)
	hop := netip.MustParseAddr("192.0.2.1")
	n := testNLRI("10.0.0.0/24")
	for step, queue := range []func(){
		func() { mustAnnounce(t, tx, testAnnouncement(allPeers, hop, n, testNLRI("10.0.1.0/24"))) },
		func() { mustAnnounce(t, tx, testAnnouncement(allPeers, hop, n)) },
		func() { mustWithdraw(t, tx, n) },
		func() { mustAnnounce(t, tx, testAnnouncement("10.0.0.1", hop, n)) },
		func() { mustWithdraw(t, tx, n) },
		func() { mustAnnounce(t, tx, testAnnouncement(allPeers, hop, n)) },
	} {
		queue()
		want := holding{routes: tx.TotalCount(), textOctets: tx.textOctets}
		if cm.budget.held != want {
			t.Fatalf("step %d: the budget holds %+v and the commit %+v", step, cm.budget.held, want)
		}
	}
	if lines := tx.Announcements(); len(lines) != 2 || lines[0].Taken != 1 || lines[1].Taken != 0 {
		t.Errorf("lines = %+v, want the first to say it lost one route", lines)
	}
}

// TestCommitManager_AReplacementThatFitsIsTaken replaces a line, and cancels
// one, while the budget is full.
//
// VALIDATES: at the text bound and at the route bound, a line of the same size
// replaces the held one and a withdrawal cancels it. A line that leaves the old
// one a route is refused, because the old text stays held.
// PREVENTS: a correction refused for room the line it replaces is using.
func TestCommitManager_AReplacementThatFitsIsTaken(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	n := testNLRI("10.0.0.0/24")
	other := testNLRI("10.0.1.0/24")
	full := func(routes ...nlri.NLRI) Announcement {
		line := testAnnouncement(allPeers, hop, routes...)
		line.Text = strings.Repeat("x", heldTextOctetsMax-len(line.Selector))
		return line
	}

	t.Run("text", func(t *testing.T) {
		cm := NewCommitManager()
		tx := openCommit(t, cm, "batch1", allPeers)
		mustAnnounce(t, tx, full(n))
		mustAnnounce(t, tx, full(n))
		mustAnnounce(t, tx, full(n, other))
		want := holding{routes: 2, textOctets: heldTextOctetsMax}
		if cm.budget.held != want {
			t.Fatalf("the budget holds %+v, want %+v", cm.budget.held, want)
		}
		if err := tx.QueueAnnounce(testAnnouncement(allPeers, hop, n)); !errors.Is(err, ErrCommitFull) {
			t.Fatalf("a line beside a full one: %v, want ErrCommitFull", err)
		}
		if cm.budget.held != want {
			t.Fatalf("the refusal left the budget at %+v, want %+v", cm.budget.held, want)
		}
		if lines := tx.Announcements(); len(lines) != 1 || lines[0].Taken != 0 {
			t.Errorf("the refusal changed the held lines: %d lines", len(lines))
		}
	})

	t.Run("routes", func(t *testing.T) {
		cm := NewCommitManager()
		tx := openCommit(t, cm, "batch1", allPeers)
		routes := make([]nlri.NLRI, 0, heldRoutesMax)
		for i := range heldRoutesMax {
			addr := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})
			routes = append(routes, nlri.NewINET(family.IPv4Unicast, netip.PrefixFrom(addr, 32), 0, false))
		}
		mustAnnounce(t, tx, testAnnouncement(allPeers, hop, routes...))
		mustAnnounce(t, tx, testAnnouncement(allPeers, hop, routes...))
		mustWithdraw(t, tx, routes[0])
		mustAnnounce(t, tx, testAnnouncement(allPeers, hop, routes[0]))
		if got := cm.budget.held.routes; got != heldRoutesMax {
			t.Fatalf("the budget holds %d routes, want %d", got, heldRoutesMax)
		}
		if err := tx.QueueWithdraw(testNLRI("198.51.100.0/24")); !errors.Is(err, ErrCommitFull) {
			t.Fatalf("one more route: %v, want ErrCommitFull", err)
		}
	})
}

// testWire creates an attribute block of octets octets. Only its size matters
// here: the budget never reads the attributes.
func testWire(octets int) *attribute.AttributesWire {
	return attribute.NewAttributesWire(make([]byte, octets), 0)
}

// distinctRoutes answers the routes of line, each once.
func distinctRoutes(line *Announcement) []nlri.NLRI {
	var routes []nlri.NLRI
	seen := make(map[string]bool)
	for i := range line.Groups {
		for _, n := range line.Groups[i].Announce {
			if key := RouteKey(n); !seen[key] {
				seen[key] = true
				routes = append(routes, n)
			}
		}
	}
	return routes
}

// heldSince answers what the budget of cm holds beyond before.
func heldSince(cm *CommitManager, before holding) holding {
	return holding{
		routes:     cm.budget.held.routes - before.routes,
		textOctets: cm.budget.held.textOctets - before.textOctets,
	}
}

// TestCommitManager_ChargesAndReleasesTheWholeLine holds one line beside another
// commit, then releases it in each way a commit has.
//
// VALIDATES: a line is charged for its selector, its text, each attribute block
// once however many groups share it, and every route it names, a repeated one
// each time. A replacement and a withdrawal leave only what they hold
// themselves, and an end or a rollback leaves the budget as it was before.
// PREVENTS: memory the bound does not count, and a budget that leaks with each
// line released.
func TestCommitManager_ChargesAndReleasesTheWholeLine(t *testing.T) {
	const text = "text"
	hop := netip.MustParseAddr("192.0.2.1")
	a, b, c := testNLRI("10.0.0.0/24"), testNLRI("10.0.1.0/24"), testNLRI("10.0.2.0/24")

	shared := testWire(40)
	attributes := testAnnouncement(allPeers, hop, a)
	attributes.Groups[0].Wire = shared
	attributes.Groups = append(attributes.Groups,
		bgptypes.NLRIGroup{Family: family.IPv4Unicast, Announce: []nlri.NLRI{b}, Wire: shared},
		bgptypes.NLRIGroup{Family: family.IPv4Unicast, Announce: []nlri.NLRI{c}, Wire: testWire(24)})

	lines := []struct {
		name string
		line Announcement
		want holding
	}{
		{"selector", testAnnouncement("10.0.0.1", hop, a), holding{routes: 1, textOctets: len("10.0.0.1") + len(text)}},
		{"attributes", attributes, holding{routes: 3, textOctets: len(allPeers) + len(text) + 40 + 24}},
		{"duplicates", testAnnouncement(allPeers, hop, a, b, a, a), holding{routes: 4, textOctets: len(allPeers) + len(text)}},
	}

	// Each release answers what the commit still holds after it.
	releases := map[string]func(*testing.T, *CommitManager, *Transaction, *Announcement) holding{
		"replaced": func(t *testing.T, _ *CommitManager, tx *Transaction, line *Announcement) holding {
			t.Helper()
			routes := distinctRoutes(line)
			mustAnnounce(t, tx, testAnnouncement(line.Selector, hop, routes...))
			return holding{routes: len(routes), textOctets: len(line.Selector) + len(text)}
		},
		"withdrawn": func(t *testing.T, _ *CommitManager, tx *Transaction, line *Announcement) holding {
			t.Helper()
			routes := distinctRoutes(line)
			for _, n := range routes {
				mustWithdraw(t, tx, n)
			}
			return holding{routes: len(routes)}
		},
		"ended": func(t *testing.T, cm *CommitManager, tx *Transaction, _ *Announcement) holding {
			t.Helper()
			_, _, revision := tx.Held()
			if err := cm.EndAt(tx, revision); err != nil {
				t.Fatalf("EndAt: %v", err)
			}
			return holding{}
		},
		"rolled back": func(t *testing.T, cm *CommitManager, tx *Transaction, _ *Announcement) holding {
			t.Helper()
			if _, err := cm.Rollback(tx.Name()); err != nil {
				t.Fatalf("Rollback: %v", err)
			}
			return holding{}
		},
	}

	for i := range lines {
		tt := &lines[i]
		for how, release := range releases {
			t.Run(tt.name+" "+how, func(t *testing.T) {
				cm := NewCommitManager()
				mustAnnounce(t, openCommit(t, cm, "other", allPeers), testRoute("198.51.100.0/24"))
				before := cm.budget.held

				tx := openCommit(t, cm, "batch1", allPeers)
				mustAnnounce(t, tx, tt.line)
				if got := heldSince(cm, before); got != tt.want {
					t.Fatalf("the line is charged %+v, want %+v", got, tt.want)
				}

				left := release(t, cm, tx, &tt.line)
				if got := heldSince(cm, before); got != left {
					t.Fatalf("the release left %+v, want %+v", got, left)
				}
				if left == (holding{}) {
					return
				}
				if _, err := cm.Rollback(tx.Name()); err != nil {
					t.Fatalf("Rollback: %v", err)
				}
				if got := heldSince(cm, before); got != (holding{}) {
					t.Fatalf("the commit is gone and the budget still holds %+v for it", got)
				}
			})
		}
	}
}

// TestCommitManager_ATrimmedLineStaysCharged takes a line apart one route at a
// time.
//
// VALIDATES: taking a route gives back each time the line names it. The text and
// every attribute block stay charged while the line has a route, and are given
// back once with the last.
// PREVENTS: octets given back twice, or while the line still holds them.
func TestCommitManager_ATrimmedLineStaysCharged(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	a, b := testNLRI("10.0.0.0/24"), testNLRI("10.0.1.0/24")
	line := testAnnouncement(allPeers, hop, a, a)
	line.Groups[0].Wire = testWire(40)
	line.Groups = append(line.Groups,
		bgptypes.NLRIGroup{Family: family.IPv4Unicast, Announce: []nlri.NLRI{a, b}, Wire: testWire(24)})
	plain := len(line.Selector) + len(line.Text)

	cm := NewCommitManager()
	tx := openCommit(t, cm, "batch1", allPeers)
	for _, step := range []struct {
		name  string
		queue func()
		want  holding
	}{
		{"the line", func() { mustAnnounce(t, tx, line) }, holding{routes: 4, textOctets: plain + 64}},
		// The withdrawal is one route itself, beside the one the line has left.
		{"one route withdrawn", func() { mustWithdraw(t, tx, a) }, holding{routes: 2, textOctets: plain + 64}},
		{"the last route replaced", func() { mustAnnounce(t, tx, testAnnouncement(allPeers, hop, b)) }, holding{routes: 2, textOctets: plain}},
		{"the replacement withdrawn", func() { mustWithdraw(t, tx, b) }, holding{routes: 2}},
	} {
		step.queue()
		if cm.budget.held != step.want {
			t.Fatalf("%s: the budget holds %+v, want %+v", step.name, cm.budget.held, step.want)
		}
	}
}

// TestCommitManager_TheBoundCountsTheWholeLine offers a line that fills a bound,
// and one that is one octet or one route larger.
//
// VALIDATES: the selector, the attribute blocks and a repeated route each count
// against the bound. The larger line is refused and changes nothing.
// PREVENTS: memory without limit held through what the text does not show.
func TestCommitManager_TheBoundCountsTheWholeLine(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	n := testNLRI("10.0.0.0/24")
	base := testAnnouncement(allPeers, hop, n)
	lines := map[string]func(extra int) Announcement{
		"selector": func(extra int) Announcement {
			return testAnnouncement(strings.Repeat("s", heldTextOctetsMax-len(base.Text)+extra), hop, n)
		},
		"attributes": func(extra int) Announcement {
			line := testAnnouncement(allPeers, hop, n)
			line.Groups[0].Wire = testWire(heldTextOctetsMax - len(base.Selector) - len(base.Text) + extra)
			return line
		},
		"duplicates": func(extra int) Announcement {
			return testAnnouncement(allPeers, hop, slices.Repeat([]nlri.NLRI{n}, heldRoutesMax+extra)...)
		},
	}
	for name, line := range lines {
		t.Run(name, func(t *testing.T) {
			cm := NewCommitManager()
			tx := openCommit(t, cm, "batch1", allPeers)
			if err := tx.QueueAnnounce(line(1)); !errors.Is(err, ErrCommitFull) {
				t.Fatalf("a line one past the bound: %v, want ErrCommitFull", err)
			}
			if cm.budget.held != (holding{}) || tx.Count() != 0 {
				t.Fatalf("the refused line left %d routes and a budget of %+v", tx.Count(), cm.budget.held)
			}
			mustAnnounce(t, tx, line(0))
		})
	}
}

// VALIDATES: openCommitsMax commits can be open, one more is refused, and a
// rollback makes room.
// PREVENTS: empty commits growing the daemon without limit.
func TestCommitManager_BoundsTheOpenCommits(t *testing.T) {
	cm := NewCommitManager()
	for i := range openCommitsMax {
		openCommit(t, cm, strconv.Itoa(i), allPeers)
	}
	if err := cm.Start("late", allPeers); !errors.Is(err, ErrTooManyCommits) {
		t.Fatalf("Start past the bound: %v, want ErrTooManyCommits", err)
	}
	if _, err := cm.Rollback("0"); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	openCommit(t, cm, "late", allPeers)
}

// TestTransaction_PlainWithdrawalOfAHeldPathIsRefused withdraws a prefix that is
// announced with a path identifier.
//
// VALIDATES: a withdrawal with no identifier is refused with ErrWithdrawPath
// and changes nothing, whatever selector holds the path and even beside an
// announcement of path zero. A withdrawal that names the path cancels it, and
// the plain one is then taken.
// PREVENTS: a withdrawal answered as held while the path it was typed against is
// still announced when the commit ends.
func TestTransaction_PlainWithdrawalOfAHeldPathIsRefused(t *testing.T) {
	hop := netip.MustParseAddr("192.0.2.1")
	prefix := netip.MustParsePrefix("10.0.0.0/24")
	plain := testNLRI("10.0.0.0/24")
	path := nlri.NewINET(family.IPv4Unicast, prefix, 7, true)
	for _, selector := range []string{allPeers, "10.0.0.1"} {
		t.Run(selector, func(t *testing.T) {
			tx := NewTransaction("batch1", allPeers)
			mustAnnounce(t, tx, testAnnouncement(selector, hop, path))
			mustAnnounce(t, tx, testAnnouncement(selector, hop, plain))

			_, _, before := tx.Held()
			if err := tx.QueueWithdraw(plain); !errors.Is(err, ErrWithdrawPath) {
				t.Fatalf("withdraw of a prefix held as path 7: %v, want ErrWithdrawPath", err)
			}
			_, _, after := tx.Held()
			if after != before || tx.Count() != 2 || tx.WithdrawalCount() != 0 {
				t.Fatalf("the refusal changed the commit: revision %d to %d, %d routes, %d withdrawals",
					before, after, tx.Count(), tx.WithdrawalCount())
			}
			mustWithdraw(t, tx, testNLRI("10.0.1.0/24"))

			mustWithdraw(t, tx, path)
			if tx.Count() != 1 {
				t.Fatalf("the withdrawal of path 7 left %d routes, want 1", tx.Count())
			}
			mustWithdraw(t, tx, plain)
			if tx.Count() != 0 || tx.WithdrawalCount() != 3 {
				t.Errorf("got %d routes and %d withdrawals, want 0 and 3", tx.Count(), tx.WithdrawalCount())
			}
		})
	}
}

// TestTransaction_NarrowWithdrawalNeverPassesAnAnnouncement withdraws, in a
// commit for one peer, a route announced to it through another selector.
//
// VALIDATES: ErrWithdrawOverlap and nothing changed, the same selector still
// cancels, and an announcement after the withdrawal is still taken.
// PREVENTS: a withdrawal sent before the announcement it was typed after, which
// leaves the peer a route the operator withdrew.
func TestTransaction_NarrowWithdrawalNeverPassesAnAnnouncement(t *testing.T) {
	const peer = "10.0.0.1"
	hop := netip.MustParseAddr("192.0.2.1")
	n := testNLRI("10.0.0.0/24")
	for _, selector := range []string{allPeers, "edge1"} {
		tx := NewTransaction("batch1", peer)
		mustAnnounce(t, tx, testAnnouncement(selector, hop, n))
		if err := tx.QueueWithdraw(n); !errors.Is(err, ErrWithdrawOverlap) {
			t.Fatalf("withdraw of a route announced to %s: %v, want ErrWithdrawOverlap", selector, err)
		}
		if tx.Count() != 1 || tx.WithdrawalCount() != 0 {
			t.Errorf("the refusal left %d routes and %d withdrawals, want 1 and 0", tx.Count(), tx.WithdrawalCount())
		}
	}

	tx := NewTransaction("batch2", peer)
	mustAnnounce(t, tx, testAnnouncement(peer, hop, n))
	mustWithdraw(t, tx, n)
	if tx.Count() != 0 || tx.WithdrawalCount() != 1 {
		t.Errorf("got %d routes and %d withdrawals, want 0 and 1", tx.Count(), tx.WithdrawalCount())
	}
	mustAnnounce(t, tx, testAnnouncement(allPeers, hop, n))
	if tx.Count() != 1 || tx.WithdrawalCount() != 1 {
		t.Errorf("got %d routes and %d withdrawals, want 1 and 1", tx.Count(), tx.WithdrawalCount())
	}
}
