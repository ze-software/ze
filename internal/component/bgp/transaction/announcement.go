// Design: docs/architecture/api/commands.md -- the announcements a named commit holds
// Overview: commit_manager.go -- the transaction that holds them

package transaction

import (
	"cmp"
	"encoding/binary"
	"errors"
	"maps"
	"slices"
	"sync"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
)

const (
	// heldRoutesMax bounds the routes the open commits of one manager hold
	// together, announcements and withdrawals. A route its line names twice is
	// parsed twice, and counts twice. Commits nobody ends would otherwise grow
	// the daemon without limit.
	heldRoutesMax = 1 << 16

	// heldTextOctetsMax bounds what the open commits hold together beside the
	// routes: the update text, the selector and the attribute blocks of each
	// line (Announcement.octets).
	heldTextOctetsMax = 16 << 20

	// openCommitsMax bounds the commits open at one time, which cost memory
	// also when they hold no route.
	openCommitsMax = 1 << 10
)

// Refusals of a queue operation.
var (
	// ErrCommitFull refuses a route past heldRoutesMax or heldTextOctetsMax.
	ErrCommitFull = errors.New("the open commits hold the most they can together")
	// ErrTooManyCommits refuses a commit past openCommitsMax.
	ErrTooManyCommits = errors.New("the most commits that can be open are open")
	// ErrWithdrawOverlap refuses a withdrawal from some peers of a route the
	// commit announces through another selector. The commit sends its
	// withdrawals first, so a peer both selectors name would keep the route.
	ErrWithdrawOverlap = errors.New("the commit announces the route through another selector")
	// ErrWithdrawPath refuses the withdrawal of a prefix, named with no path
	// identifier, that the commit announces with one. The withdrawal names
	// another path than the announcement, which would be sent after it.
	ErrWithdrawPath = errors.New("the commit announces the route with a path identifier, and the withdrawal names none")
	// ErrCommitClosed refuses a route offered to a commit that ended or was
	// rolled back after the caller looked it up. Nothing would ever send it.
	ErrCommitClosed = errors.New("the commit has already ended")
	// ErrNoAnnouncement refuses an announcement that names no route.
	ErrNoAnnouncement = errors.New("the update text announces no route")
)

// WithdrawPathError is the ErrWithdrawPath of one withdrawal, with a held path of
// the prefix it names.
type WithdrawPathError struct {
	Route    nlri.NLRI // The withdrawal that was refused.
	Selector string    // The peers the path is announced to, as typed.
	PathID   uint32
}

// Error answers the text of ErrWithdrawPath.
func (e WithdrawPathError) Error() string { return ErrWithdrawPath.Error() }

// Unwrap answers ErrWithdrawPath.
func (e WithdrawPathError) Unwrap() error { return ErrWithdrawPath }

// holding is an amount of held routes, and of the octets their lines hold.
type holding struct {
	routes     int
	textOctets int
}

// holdBudget counts what the commits that share it hold, so the bounds are
// theirs together. Its lock is taken inside Transaction.mu and takes no other.
type holdBudget struct {
	mu   sync.Mutex
	held holding
}

// exchange replaces the amount a commit held with the amount it will hold. A
// commit that would then pass a bound is refused with ErrCommitFull, and
// nothing changes.
func (b *holdBudget) exchange(before, after holding) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := holding{
		routes:     b.held.routes - before.routes + after.routes,
		textOctets: b.held.textOctets - before.textOctets + after.textOctets,
	}
	if next.routes > heldRoutesMax {
		return ErrCommitFull
	}
	if next.textOctets > heldTextOctetsMax {
		return ErrCommitFull
	}
	b.held = next
	return nil
}

func (b *holdBudget) give(amount holding) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held.routes -= amount.routes
	b.held.textOctets -= amount.textOctets
}

// chargeLocked charges the commit for what it holds once an operation adds
// added and frees freed, or refuses the operation with ErrCommitFull. What an
// operation replaces counts before what it adds, so a replacement that fits is
// never refused. The caller MUST hold t.mu for writing, and MUST then queue
// exactly that operation.
func (t *Transaction) chargeLocked(added, freed holding) error {
	after := holding{
		routes:     t.taken.routes + added.routes - freed.routes,
		textOctets: t.taken.textOctets + added.textOctets - freed.textOctets,
	}
	if err := t.budget.exchange(t.taken, after); err != nil {
		return err
	}
	t.taken = after
	return nil
}

// Announcement is one line of update text a commit holds until it ends.
type Announcement struct {
	Selector string               // The peers the line is for, as typed.
	Text     string               // The update text, as typed.
	Groups   []bgptypes.NLRIGroup // What Text parsed to, less what later operations took. Read-only once queued.
	Taken    int                  // Routes of Text that later operations took. A caller of QueueAnnounce leaves it zero.
}

// octets is what the line holds beside its routes: the text, the selector, and
// each attribute block once, however many groups share it.
func (a *Announcement) octets() int {
	total := len(a.Selector) + len(a.Text)
	counted := make(map[*attribute.AttributesWire]struct{})
	for i := range a.Groups {
		wire := a.Groups[i].Wire
		if wire == nil {
			continue
		}
		if _, seen := counted[wire]; seen {
			continue
		}
		counted[wire] = struct{}{}
		total += len(wire.Packed())
	}
	return total
}

// heldAnnouncement is a queued line. A later line for the same peers, or a
// withdrawal, takes routes from it (lineTrim), and it is dropped with its last.
type heldAnnouncement struct {
	Announcement
	order uint64 // Position among the lines queued, which is the send order.
	held  int    // What octets answered when the line was queued.
}

// lineTrim is what one operation takes from one held line. It is planned before
// the operation is charged and applied after, so a refusal changes nothing.
type lineTrim struct {
	line   *heldAnnouncement
	keys   map[string]struct{}  // The nlri indexes taken.
	groups []bgptypes.NLRIGroup // What the line holds afterwards. Empty drops the line.
	freed  holding
}

// planTrim plans to take the routes keys name from line. The groups it keeps
// are new slices, so what is freed is no longer reachable and an answer of
// Held stays as it was read. An attribute block stays charged until its line is
// dropped. The caller MUST hold Transaction.mu until applyTrimLocked.
func planTrim(line *heldAnnouncement, keys map[string]struct{}) lineTrim {
	trim := lineTrim{line: line, keys: keys}
	for i := range line.Groups {
		group := line.Groups[i]
		var kept []nlri.NLRI
		for _, n := range group.Announce {
			if _, taken := keys[nlriIndex(n)]; taken {
				trim.freed.routes++
				continue
			}
			kept = append(kept, n)
		}
		if len(kept) > 0 {
			group.Announce = kept
			trim.groups = append(trim.groups, group)
		}
	}
	if len(trim.groups) == 0 {
		trim.freed.textOctets = line.held
	}
	return trim
}

// applyTrimLocked takes the planned routes from the line. The caller MUST hold
// t.mu for writing and MUST have charged the operation.
func (t *Transaction) applyTrimLocked(trim lineTrim) {
	line := trim.line
	for key := range trim.keys {
		delete(t.announces[key], line.Selector)
		if len(t.announces[key]) == 0 {
			delete(t.announces, key)
		}
		if hasPath(key) {
			route := routeOf(key)
			t.paths[route]--
			if t.paths[route] == 0 {
				delete(t.paths, route)
			}
		}
	}
	t.count -= len(trim.keys)
	line.Taken += len(trim.keys)
	line.Groups = trim.groups
	if len(trim.groups) == 0 {
		t.textOctets -= line.held
		delete(t.lines, line)
	}
}

// QueueAnnounce holds every route a announces until the commit ends.
//
// A route already held for the same selector is replaced. A pending withdrawal
// of the route is canceled when a goes to the peers the withdrawal goes to;
// for any other selector both are kept, because the withdrawal still owes the
// remaining peers. The caller MUST NOT modify a.Groups afterwards.
func (t *Transaction) QueueAnnounce(a Announcement) error {
	keys := make(map[string]struct{})
	added := holding{textOctets: a.octets()}
	for i := range a.Groups {
		added.routes += len(a.Groups[i].Announce)
		for _, n := range a.Groups[i].Announce {
			keys[nlriIndex(n)] = struct{}{}
		}
	}
	if len(keys) == 0 {
		return ErrNoAnnouncement
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrCommitClosed
	}
	replaced := make(map[*heldAnnouncement]map[string]struct{})
	var freed holding
	for key := range keys {
		if line := t.announces[key][a.Selector]; line != nil {
			if replaced[line] == nil {
				replaced[line] = make(map[string]struct{})
			}
			replaced[line][key] = struct{}{}
		}
		if a.Selector != t.peerSelector {
			continue
		}
		if _, held := t.withdrawals[key]; held {
			freed.routes++
		}
	}
	trims := make([]lineTrim, 0, len(replaced))
	for line, taken := range replaced {
		trim := planTrim(line, taken)
		freed.routes += trim.freed.routes
		freed.textOctets += trim.freed.textOctets
		trims = append(trims, trim)
	}
	if err := t.chargeLocked(added, freed); err != nil {
		return err
	}

	t.revision++
	for _, trim := range trims {
		t.applyTrimLocked(trim)
	}
	line := &heldAnnouncement{Announcement: a, order: t.revision, held: added.textOctets}
	t.lines[line] = struct{}{}
	t.textOctets += line.held
	for key := range keys {
		if t.announces[key] == nil {
			t.announces[key] = make(map[string]*heldAnnouncement, 1)
		}
		t.announces[key][a.Selector] = line
		t.count++
		if hasPath(key) {
			t.paths[routeOf(key)]++
		}
		if a.Selector == t.peerSelector {
			delete(t.withdrawals, key)
		}
	}
	return nil
}

// QueueWithdraw holds the withdrawal of n until the commit ends. It cancels the
// announcements of n held for the selector of the commit, and for every selector
// when the commit is for all peers. Any other held announcement of n refuses the
// withdrawal with ErrWithdrawOverlap: whether the two selectors share a peer is
// known only when the commit is sent.
//
// An n that carries no path identifier is refused with ErrWithdrawPath while an
// announcement of its prefix is held with one. An n that carries one names that
// path alone.
func (t *Transaction) QueueWithdraw(n nlri.NLRI) error {
	key := nlriIndex(n)

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrCommitClosed
	}
	if !nlri.HasPathID(n) {
		if t.paths[routeOf(key)] > 0 {
			return t.heldPathLocked(n, routeOf(key))
		}
	}
	for selector := range t.announces[key] {
		if t.peerSelector != allPeers && selector != t.peerSelector {
			return ErrWithdrawOverlap
		}
	}
	trims := make([]lineTrim, 0, len(t.announces[key]))
	var freed holding
	for _, line := range t.announces[key] {
		trim := planTrim(line, map[string]struct{}{key: {}})
		freed.routes += trim.freed.routes
		freed.textOctets += trim.freed.textOctets
		trims = append(trims, trim)
	}
	var added holding
	if _, held := t.withdrawals[key]; !held {
		added.routes = 1
	}
	if err := t.chargeLocked(added, freed); err != nil {
		return err
	}

	t.revision++
	for _, trim := range trims {
		t.applyTrimLocked(trim)
	}
	t.withdrawals[key] = n
	return nil
}

// heldPathLocked refuses n, the plain withdrawal of route, which is held with a
// path identifier. It names the lowest one, for the first selector in string
// order. The caller MUST hold t.mu and MUST have found route in t.paths.
func (t *Transaction) heldPathLocked(n nlri.NLRI, route string) WithdrawPathError {
	lowest := ""
	for key := range t.announces {
		if !hasPath(key) {
			continue
		}
		if routeOf(key) != route {
			continue
		}
		if lowest == "" || key < lowest {
			lowest = key
		}
	}
	return WithdrawPathError{
		Route:    n,
		Selector: slices.Min(slices.Collect(maps.Keys(t.announces[lowest]))),
		PathID:   binary.BigEndian.Uint32([]byte(lowest[indexFamilyLen:indexRouteOff])),
	}
}

// Held answers what the commit holds and the revision it was read at, which
// CommitManager.EndAt takes to refuse a commit that changed since.
func (t *Transaction) Held() (announcements []Announcement, withdrawals []nlri.NLRI, revision uint64) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.announcementsLocked(), t.withdrawalsLocked(), t.revision
}

// Announcements returns the held lines in the order they were queued, each
// with the routes no later operation took from it. The order is what decides
// between two lines whose selectors share a peer: the later one is sent last.
func (t *Transaction) Announcements() []Announcement {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.announcementsLocked()
}

func (t *Transaction) announcementsLocked() []Announcement {
	lines := make([]*heldAnnouncement, 0, len(t.lines))
	for line := range t.lines {
		lines = append(lines, line)
	}
	slices.SortFunc(lines, func(a, b *heldAnnouncement) int { return cmp.Compare(a.order, b.order) })

	out := make([]Announcement, 0, len(lines))
	for _, line := range lines {
		out = append(out, line.Announcement)
	}
	return out
}
