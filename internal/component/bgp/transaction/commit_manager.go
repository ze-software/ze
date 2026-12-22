// Design: docs/architecture/update-building.md — commit management
// Detail: announcement.go — the announcements a transaction holds

package transaction

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

var (
	errCommitAlreadyExists = errors.New("commit already exists")
	errCommitNotFound      = errors.New("commit not found")
	errCommitNameRequired  = errors.New("commit name required")
	errCommitChanged       = errors.New("commit changed while it was being ended")
)

// allPeers is the selector of a commit started for every peer.
const allPeers = "*"

// Transaction errors for named commits.
var (
	ErrCommitExists   = errCommitAlreadyExists
	ErrCommitNotFound = errCommitNotFound
	ErrEmptyName      = errCommitNameRequired
	ErrCommitChanged  = errCommitChanged
)

// Transaction holds routes for a single named commit.
// Routes queued in a transaction are held until EndAt or Rollback.
type Transaction struct {
	name         string
	peerSelector string
	createdAt    time.Time

	mu          sync.RWMutex
	announces   map[string]map[string]*heldAnnouncement // nlri index -> selector -> the line announcing it
	lines       map[*heldAnnouncement]struct{}          // every line with a route left
	paths       map[string]int                          // route key -> routes in announces with a path identifier
	withdrawals map[string]nlri.NLRI                    // key: nlri index
	count       int                                     // routes held in announces
	textOctets  int                                     // octets held in lines (Announcement.octets)
	revision    uint64                                  // advances with every queued operation
	closed      bool                                    // ended or rolled back: nothing more is queued
	taken       holding                                 // what this commit has taken from budget
	budget      *holdBudget                             // shared by the open commits of one manager
}

// NewTransaction creates a new named transaction that shares its bound with no
// other.
func NewTransaction(name, peerSelector string) *Transaction {
	return newTransactionAt(name, peerSelector, time.Now(), &holdBudget{})
}

// newTransactionAt creates a named transaction stamped with createdAt, which
// takes what it holds from budget.
func newTransactionAt(name, peerSelector string, createdAt time.Time, budget *holdBudget) *Transaction {
	return &Transaction{
		name:         name,
		peerSelector: peerSelector,
		createdAt:    createdAt,
		announces:    make(map[string]map[string]*heldAnnouncement),
		lines:        make(map[*heldAnnouncement]struct{}),
		paths:        make(map[string]int),
		withdrawals:  make(map[string]nlri.NLRI),
		budget:       budget,
	}
}

// closeLocked stops the queueing and gives back what the commit held. The
// caller MUST hold t.mu for writing.
func (t *Transaction) closeLocked() {
	t.closed = true
	t.budget.give(t.taken)
	t.taken = holding{}
}

// Name returns the transaction name.
func (t *Transaction) Name() string {
	return t.name
}

// PeerSelector returns the peer selector captured at creation.
func (t *Transaction) PeerSelector() string {
	return t.peerSelector
}

// The octets of an nlri index: the family (AFI, SAFI), the path identifier, and
// the NLRI itself.
const (
	indexFamilyLen = 3
	indexRouteOff  = indexFamilyLen + 4
)

// nlriIndex identifies a family, prefix, and path, including path ID zero. An
// NLRI that carries no identifier is indexed as path zero, because that is the
// path WriteNLRI sends it as where the session negotiated ADD-PATH.
//
// The prefix is the family's own route identity (nlrisplit.GetPrefixKey), so an
// MPLS label and a bit past the prefix length name no other route. An NLRI that
// key cannot read is identified by all of its octets.
func nlriIndex(n nlri.NLRI) string {
	fam := n.Family()
	buf := make([]byte, indexRouteOff+n.Len())
	buf[0] = byte(fam.AFI >> 8)
	buf[1] = byte(fam.AFI)
	buf[2] = byte(fam.SAFI)
	if n.SupportsAddPath() {
		// Include ADD-PATH identity even before a destination session is selected.
		binary.BigEndian.PutUint32(buf[indexFamilyLen:], n.PathID())
	}
	raw := buf[indexRouteOff : indexRouteOff+n.WriteTo(buf, indexRouteOff)]

	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	key, err := nlrisplit.GetPrefixKey(fam)(raw, scratch[:], false)
	if err != nil {
		key = raw
	}
	return string(buf[:indexRouteOff]) + string(key)
}

// hasPath reports whether an nlri index names a path other than zero.
func hasPath(index string) bool {
	return index[indexFamilyLen:indexRouteOff] != "\x00\x00\x00\x00"
}

// routeOf answers the route key of an nlri index: the index less its path.
func routeOf(index string) string {
	return index[:indexFamilyLen] + index[indexRouteOff:]
}

// RouteKey identifies the family and prefix of n, whatever its path. Two NLRIs
// with one key are the same route to a peer that did not negotiate ADD-PATH.
func RouteKey(n nlri.NLRI) string {
	return routeOf(nlriIndex(n))
}

// Count returns the number of pending announcements: one for each route and
// selector it is held for.
func (t *Transaction) Count() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.count
}

// WithdrawalCount returns the number of pending withdrawals.
func (t *Transaction) WithdrawalCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.withdrawals)
}

// TotalCount returns total pending routes (announcements + withdrawals).
func (t *Transaction) TotalCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.count + len(t.withdrawals)
}

// Withdrawals returns pending withdrawals in family and NLRI key order.
func (t *Transaction) Withdrawals() []nlri.NLRI {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.withdrawalsLocked()
}

func (t *Transaction) withdrawalsLocked() []nlri.NLRI {
	nlris := make([]nlri.NLRI, 0, len(t.withdrawals))
	for _, idx := range slices.Sorted(maps.Keys(t.withdrawals)) {
		nlris = append(nlris, t.withdrawals[idx])
	}
	return nlris
}

// Families returns unique address families with pending routes.
func (t *Transaction) Families() []family.Family {
	t.mu.RLock()
	defer t.mu.RUnlock()

	seen := make(map[family.Family]bool)
	for line := range t.lines {
		for i := range line.Groups {
			seen[line.Groups[i].Family] = true
		}
	}
	for _, n := range t.withdrawals {
		seen[n.Family()] = true
	}

	families := make([]family.Family, 0, len(seen))
	for f := range seen {
		families = append(families, f)
	}
	return families
}

// OpenCommit is a point-in-time snapshot of an open named commit transaction.
type OpenCommit struct {
	Name         string
	PeerSelector string
	CreatedAt    time.Time
	Age          time.Duration
	Queued       int
}

// CommitManager tracks multiple concurrent named commits.
// Safe for concurrent use from multiple API handlers.
type CommitManager struct {
	mu      sync.RWMutex
	commits map[string]*Transaction
	now     func() time.Time
	budget  *holdBudget // what the open commits hold together
}

// NewCommitManager creates a new commit manager using time.Now.
func NewCommitManager() *CommitManager {
	return NewCommitManagerWithClock(nil)
}

// NewCommitManagerWithClock creates a commit manager using now for transaction
// timestamps and age calculations. A nil now defaults to time.Now.
func NewCommitManagerWithClock(now func() time.Time) *CommitManager {
	if now == nil {
		now = time.Now
	}
	return &CommitManager{
		commits: make(map[string]*Transaction),
		now:     now,
		budget:  &holdBudget{},
	}
}

func (m *CommitManager) clockNow() time.Time {
	if m.now == nil {
		return time.Now()
	}
	return m.now()
}

// Start begins a new named commit.
// Returns error if name is empty, commit already exists, or openCommitsMax are
// open.
func (m *CommitManager) Start(name, peerSelector string) error {
	if name == "" {
		return ErrEmptyName
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.commits[name]; exists {
		return fmt.Errorf("%w: %q", ErrCommitExists, name)
	}

	if len(m.commits) >= openCommitsMax {
		return ErrTooManyCommits
	}
	m.commits[name] = newTransactionAt(name, peerSelector, m.clockNow(), m.budget)
	return nil
}

// Get returns a commit by name without removing it.
// Returns error if commit doesn't exist.
func (m *CommitManager) Get(name string) (*Transaction, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tx, exists := m.commits[name]
	if !exists {
		return nil, fmt.Errorf("%w: %q", ErrCommitNotFound, name)
	}
	return tx, nil
}

// EndAt ends tx when it still holds what Transaction.Held answered at revision.
// A caller that judged those routes before sending them is refused with
// ErrCommitChanged, and the commit stays open, when another caller queued one
// since: it was never judged. ErrCommitNotFound says tx ended meanwhile.
func (m *CommitManager) EndAt(tx *Transaction, revision uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.commits[tx.name] != tx {
		return fmt.Errorf("%w: %q", ErrCommitNotFound, tx.name)
	}
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.revision != revision {
		return fmt.Errorf("%w: %q", ErrCommitChanged, tx.name)
	}
	tx.closeLocked()
	delete(m.commits, tx.name)
	return nil
}

// Rollback removes a commit and returns the count of discarded routes.
func (m *CommitManager) Rollback(name string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tx, exists := m.commits[name]
	if !exists {
		return 0, fmt.Errorf("%w: %q", ErrCommitNotFound, name)
	}

	tx.mu.Lock()
	tx.closeLocked()
	discarded := tx.count + len(tx.withdrawals)
	tx.mu.Unlock()
	delete(m.commits, name)
	return discarded, nil
}

// List returns names of all active commits.
func (m *CommitManager) List() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.commits))
	for name := range m.commits {
		names = append(names, name)
	}
	return names
}

// OpenCommits returns a deterministic snapshot of all open named commits with
// their name, age, and queued operation count. Safe for concurrent use.
func (m *CommitManager) OpenCommits() []OpenCommit {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := m.clockNow()
	names := make([]string, 0, len(m.commits))
	for name := range m.commits {
		names = append(names, name)
	}
	slices.Sort(names)

	out := make([]OpenCommit, 0, len(names))
	for _, name := range names {
		tx := m.commits[name]
		age := max(now.Sub(tx.createdAt), 0)
		out = append(out, OpenCommit{
			Name:         tx.name,
			PeerSelector: tx.peerSelector,
			CreatedAt:    tx.createdAt,
			Age:          age,
			Queued:       tx.TotalCount(),
		})
	}
	return out
}
