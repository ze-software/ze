// Design: docs/architecture/update-building.md — commit management

package transaction

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/rib"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

var (
	errCommitAlreadyExists = errors.New("commit already exists")
	errCommitNotFound      = errors.New("commit not found")
	errCommitNameRequired  = errors.New("commit name required")
)

// Transaction errors for named commits.
var (
	ErrCommitExists   = errCommitAlreadyExists
	ErrCommitNotFound = errCommitNotFound
	ErrEmptyName      = errCommitNameRequired
)

// Transaction holds routes for a single named commit.
// Routes queued in a transaction are held until End or Rollback.
type Transaction struct {
	name         string
	peerSelector string
	createdAt    time.Time

	mu          sync.RWMutex
	announces   map[string]*rib.Route // key: nlri index
	withdrawals map[string]nlri.NLRI  // key: nlri index
}

// NewTransaction creates a new named transaction.
func NewTransaction(name, peerSelector string) *Transaction {
	return newTransactionAt(name, peerSelector, time.Now())
}

// newTransactionAt creates a named transaction stamped with createdAt.
func newTransactionAt(name, peerSelector string, createdAt time.Time) *Transaction {
	return &Transaction{
		name:         name,
		peerSelector: peerSelector,
		createdAt:    createdAt,
		announces:    make(map[string]*rib.Route),
		withdrawals:  make(map[string]nlri.NLRI),
	}
}

// Name returns the transaction name.
func (t *Transaction) Name() string {
	return t.name
}

// PeerSelector returns the peer selector captured at creation.
func (t *Transaction) PeerSelector() string {
	return t.peerSelector
}

// QueueAnnounce queues a route for announcement.
// If a withdrawal for this NLRI is pending, it is canceled.
// If an announcement for this NLRI exists, it is replaced.
func (t *Transaction) QueueAnnounce(route *rib.Route) {
	t.mu.Lock()
	defer t.mu.Unlock()

	idx := t.nlriIndex(route.NLRI())

	// Cancel any pending withdrawal
	delete(t.withdrawals, idx)

	// Add/replace announcement
	t.announces[idx] = route
}

// QueueWithdraw queues a route withdrawal.
// If an announcement for this NLRI is pending, it is canceled.
func (t *Transaction) QueueWithdraw(n nlri.NLRI) {
	t.mu.Lock()
	defer t.mu.Unlock()

	idx := t.nlriIndex(n)

	// Cancel any pending announcement
	delete(t.announces, idx)

	// Add withdrawal
	t.withdrawals[idx] = n
}

// nlriIndex identifies a family, prefix, and path, including path ID zero.
func (t *Transaction) nlriIndex(n nlri.NLRI) string {
	fam := n.Family()
	// Include ADD-PATH identity even before a destination session is selected.
	nlriLen := nlri.LenWithContext(n, true)

	buf := make([]byte, 3+nlriLen)
	buf[0] = byte(fam.AFI >> 8)
	buf[1] = byte(fam.AFI)
	buf[2] = byte(fam.SAFI)
	nlri.WriteNLRI(n, buf, 3, true)

	return string(buf)
}

// Count returns the number of pending announcements.
func (t *Transaction) Count() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.announces)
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
	return len(t.announces) + len(t.withdrawals)
}

// Routes returns pending announcements in family and NLRI key order.
// Stable ordering makes the first advertised paths deterministic under a peer's limit.
func (t *Transaction) Routes() []*rib.Route {
	t.mu.RLock()
	defer t.mu.RUnlock()

	routes := make([]*rib.Route, 0, len(t.announces))
	for _, idx := range slices.Sorted(maps.Keys(t.announces)) {
		routes = append(routes, t.announces[idx])
	}
	return routes
}

// Withdrawals returns pending withdrawals in family and NLRI key order.
func (t *Transaction) Withdrawals() []nlri.NLRI {
	t.mu.RLock()
	defer t.mu.RUnlock()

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
	for _, r := range t.announces {
		seen[r.NLRI().Family()] = true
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
	}
}

func (m *CommitManager) clockNow() time.Time {
	if m.now == nil {
		return time.Now()
	}
	return m.now()
}

// Start begins a new named commit.
// Returns error if name is empty or commit already exists.
func (m *CommitManager) Start(name, peerSelector string) error {
	if name == "" {
		return ErrEmptyName
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.commits[name]; exists {
		return fmt.Errorf("%w: %q", ErrCommitExists, name)
	}

	m.commits[name] = newTransactionAt(name, peerSelector, m.clockNow())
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

// End removes and returns a commit for processing.
// The caller is responsible for sending the routes.
func (m *CommitManager) End(name string) (*Transaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tx, exists := m.commits[name]
	if !exists {
		return nil, fmt.Errorf("%w: %q", ErrCommitNotFound, name)
	}

	delete(m.commits, name)
	return tx, nil
}

// Rollback removes a commit and returns the count of discarded routes.
func (m *CommitManager) Rollback(name string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tx, exists := m.commits[name]
	if !exists {
		return 0, fmt.Errorf("%w: %q", ErrCommitNotFound, name)
	}

	discarded := tx.TotalCount()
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
