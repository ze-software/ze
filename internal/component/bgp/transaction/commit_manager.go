// Design: docs/architecture/update-building.md — commit management
// Detail: announcement.go — the announcements a transaction holds

package transaction

import (
	"cmp"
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
	"github.com/ze-software/ze/internal/core/networkinstance"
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

// commitKey scopes a named commit to its normalized network instance
// ("" for default).
type commitKey struct {
	instance string
	name     string
}

func normalizeInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// Transaction holds routes for a single named commit.
// Routes queued in a transaction are held until EndAt or Rollback.
type Transaction struct {
	networkInstance string
	name            string
	peerSelector    string
	createdAt       time.Time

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

// NewTransaction creates a new named transaction in the default network
// instance that shares its bound with no other.
func NewTransaction(name, peerSelector string) *Transaction {
	return NewTransactionInInstance("", name, peerSelector)
}

// NewTransactionInInstance creates a new named transaction scoped to instance
// ("" or "default" normalizes to default) that shares its bound with no other.
func NewTransactionInInstance(instance, name, peerSelector string) *Transaction {
	return newTransactionAt(normalizeInstance(instance), name, peerSelector, time.Now(), &holdBudget{})
}

// newTransactionAt creates a named transaction stamped with createdAt, which
// takes what it holds from budget.
func newTransactionAt(instance, name, peerSelector string, createdAt time.Time, budget *holdBudget) *Transaction {
	return &Transaction{
		networkInstance: instance,
		name:            name,
		peerSelector:    peerSelector,
		createdAt:       createdAt,
		announces:       make(map[string]map[string]*heldAnnouncement),
		lines:           make(map[*heldAnnouncement]struct{}),
		paths:           make(map[string]int),
		withdrawals:     make(map[string]nlri.NLRI),
		budget:          budget,
	}
}

// closeLocked stops the queueing and gives back what the commit held. The
// caller MUST hold t.mu for writing.
func (t *Transaction) closeLocked() {
	t.closed = true
	t.budget.give(t.taken)
	t.taken = holding{}
}

// NetworkInstance returns the normalized network instance of the transaction
// ("" for the default network instance).
func (t *Transaction) NetworkInstance() string {
	return t.networkInstance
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
	NetworkInstance string
	Name            string
	PeerSelector    string
	CreatedAt       time.Time
	Age             time.Duration
	Queued          int
}

// CommitManager tracks multiple concurrent named commits keyed by
// (network-instance, name). Safe for concurrent use from multiple API handlers.
type CommitManager struct {
	mu      sync.RWMutex
	commits map[commitKey]*Transaction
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
		commits: make(map[commitKey]*Transaction),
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

// Start begins a new named commit in the default network instance.
// Returns error if name is empty, commit already exists, or openCommitsMax are
// open.
func (m *CommitManager) Start(name, peerSelector string) error {
	return m.StartInInstance("", name, peerSelector)
}

// StartInInstance begins a new named commit scoped to instance ("" or "default"
// normalizes to default). Returns error if name is empty, commit already exists
// in that instance, or openCommitsMax are open across all instances.
func (m *CommitManager) StartInInstance(instance, name, peerSelector string) error {
	if name == "" {
		return ErrEmptyName
	}
	inst := normalizeInstance(instance)
	key := commitKey{instance: inst, name: name}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.commits[key]; exists {
		return fmt.Errorf("%w: %q", ErrCommitExists, name)
	}

	if len(m.commits) >= openCommitsMax {
		return ErrTooManyCommits
	}
	m.commits[key] = newTransactionAt(inst, name, peerSelector, m.clockNow(), m.budget)
	return nil
}

// Get returns a commit in the default network instance by name without removing
// it. Returns error if commit doesn't exist.
func (m *CommitManager) Get(name string) (*Transaction, error) {
	return m.GetInInstance("", name)
}

// GetInInstance returns a commit scoped to instance by name without removing
// it. Returns error if commit does not exist in that instance.
func (m *CommitManager) GetInInstance(instance, name string) (*Transaction, error) {
	key := commitKey{instance: normalizeInstance(instance), name: name}

	m.mu.RLock()
	defer m.mu.RUnlock()

	tx, exists := m.commits[key]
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
	key := commitKey{instance: tx.networkInstance, name: tx.name}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.commits[key] != tx {
		return fmt.Errorf("%w: %q", ErrCommitNotFound, tx.name)
	}
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.revision != revision {
		return fmt.Errorf("%w: %q", ErrCommitChanged, tx.name)
	}
	tx.closeLocked()
	delete(m.commits, key)
	return nil
}

// Rollback removes a commit in the default network instance and returns the
// count of discarded routes.
func (m *CommitManager) Rollback(name string) (int, error) {
	return m.RollbackInInstance("", name)
}

// RollbackInInstance removes a commit scoped to instance and returns the count
// of discarded routes.
func (m *CommitManager) RollbackInInstance(instance, name string) (int, error) {
	key := commitKey{instance: normalizeInstance(instance), name: name}

	m.mu.Lock()
	defer m.mu.Unlock()

	tx, exists := m.commits[key]
	if !exists {
		return 0, fmt.Errorf("%w: %q", ErrCommitNotFound, name)
	}

	tx.mu.Lock()
	tx.closeLocked()
	discarded := tx.count + len(tx.withdrawals)
	tx.mu.Unlock()
	delete(m.commits, key)
	return discarded, nil
}

// List returns names of all active commits in the default network instance.
func (m *CommitManager) List() []string {
	return m.ListInInstance("")
}

// ListInInstance returns names of all active commits scoped to instance.
func (m *CommitManager) ListInInstance(instance string) []string {
	inst := normalizeInstance(instance)

	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.commits))
	for key := range m.commits {
		if key.instance == inst {
			names = append(names, key.name)
		}
	}
	return names
}

// OpenCommits returns a deterministic snapshot of all open named commits across
// all network instances with their instance, name, age, and queued operation
// count. Safe for concurrent use.
func (m *CommitManager) OpenCommits() []OpenCommit {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := m.clockNow()
	keys := make([]commitKey, 0, len(m.commits))
	for key := range m.commits {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b commitKey) int {
		if order := cmp.Compare(a.instance, b.instance); order != 0 {
			return order
		}
		return cmp.Compare(a.name, b.name)
	})

	out := make([]OpenCommit, 0, len(keys))
	for _, key := range keys {
		tx := m.commits[key]
		age := max(now.Sub(tx.createdAt), 0)
		out = append(out, OpenCommit{
			NetworkInstance: tx.networkInstance,
			Name:            tx.name,
			PeerSelector:    tx.peerSelector,
			CreatedAt:       tx.createdAt,
			Age:             age,
			Queued:          tx.TotalCount(),
		})
	}
	return out
}
