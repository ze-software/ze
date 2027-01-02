// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- shared table ownership.

package firewall

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

var errTableRestoreOwnsBackend = errors.New("firewall: filter input restore owns the backend")

// TableRestoreOutcome identifies the complete kernel ruleset after a restore
// attempt. An asynchronous submission whose result is still unknown keeps the
// caller's writer admission, even after it returns to the caller.
type TableRestoreOutcome uint8

const (
	TableRestorePrevious TableRestoreOutcome = iota
	TableRestoreCandidate
	TableRestoreUnknown
)

// tableRestoreBackend can preflight two complete rulesets without applying
// either one. Only the registry's single admitted writer invokes the plan.
type tableRestoreBackend interface {
	PrepareTableRestore(context.Context, []Table, []Table, string) (TableRestoreBackendPlan, error)
}

type tableRestoreRecoveryBackend interface {
	RecoverPreviousTableRestore(context.Context, string) error
}

// TableRestoreBackendPlan selects either complete ruleset. After an unknown
// outcome it must settle any submitted operation before sending another one.
type TableRestoreBackendPlan interface {
	Select(ctx context.Context, candidate bool) (TableRestoreOutcome, error)
}

// TableRestore reserves affected owners during candidate preparation and then
// owns the shared firewall writer through durable selection or compensation.
// Only its coordinator may call the methods, serially.
type TableRestore struct {
	owners             map[string]bool
	backend            tableRestoreBackend
	private            Backend
	backendName        string
	verify             Verifier
	plan               TableRestoreBackendPlan
	replacements       map[string][]Table
	desired            map[string][]Table // The set of each owner in merged.
	merged             []Table
	doubts             *deviceDoubts // What the binding of merged could not tell.
	stageRevision      uint64
	revision           uint64
	outcome            TableRestoreOutcome
	writer             bool
	prepared           bool
	settled            bool
	deferred           bool
	suppressedOrdinary atomic.Bool // Atomic: applyMerged and lockOrdinaryTableWriter set it under different locks.
	acceptConfig       func()
	finishCommit       func(error)
}

var restoreWriters = struct {
	sync.Mutex
	restore *TableRestore
	changed chan struct{}
}{changed: make(chan struct{})}

func notifyTableWriters() {
	close(restoreWriters.changed)
	restoreWriters.changed = make(chan struct{})
}

func lockOrdinaryTableWriter() bool {
	for {
		restoreWriters.Lock()
		if restoreWriters.restore != nil {
			restoreWriters.restore.suppressedOrdinary.Store(true)
			restoreWriters.Unlock()
			return false
		}
		locked := reconcileMu.TryLock()
		changed := restoreWriters.changed
		restoreWriters.Unlock()
		if locked {
			return true
		}
		<-changed
	}
}

func unlockTableWriter() {
	restoreWriters.Lock()
	reconcileMu.Unlock()
	notifyTableWriters()
	restoreWriters.Unlock()
}

// lockDriftReader acquires reconcileMu for a read-only drift check, or
// returns false without marking a suppressed writer when a TableRestore owns
// the backend. Callers MUST release with unlockTableWriter when it returns true.
func lockDriftReader() bool {
	for {
		restoreWriters.Lock()
		if restoreWriters.restore != nil {
			restoreWriters.Unlock()
			return false
		}
		locked := reconcileMu.TryLock()
		changed := restoreWriters.changed
		restoreWriters.Unlock()
		if locked {
			return true
		}
		<-changed
	}
}

// StageTableRestoreForBackend verifies compatibility before any target data is
// staged. A newly required backend remains private until the candidate wins.
// Ordinary reconciliation pauses while unaffected owners continue to register.
func StageTableRestoreForBackend(ctx context.Context, owners []string, name string) (*TableRestore, error) {
	r, err := reserveTableRestore(owners, name)
	if err != nil {
		return nil, err
	}
	if err := r.acquireWriter(ctx); err != nil {
		return nil, errors.Join(err, r.Settle())
	}
	return r, nil
}

func reserveTableRestore(owners []string, name string) (*TableRestore, error) {
	restoreWriters.Lock()
	defer restoreWriters.Unlock()
	if restoreWriters.restore != nil {
		return nil, errTableRestoreOwnsBackend
	}
	backendsMu.Lock()
	activeName, instance := ActiveBackendName(), activeBackend
	verify, factory := verifiers[name], backends[name]
	backendsMu.Unlock()
	if activeName != "" && activeName != name {
		return nil, fmt.Errorf("firewall: cannot atomically restore from backend %q to %q", activeName, name)
	}
	var private Backend
	if instance == nil && factory != nil {
		var err error
		instance, err = factory()
		if err != nil {
			return nil, fmt.Errorf("firewall: open restore backend %q: %w", name, err)
		}
		private = instance
	}
	backend, capable := instance.(tableRestoreBackend)
	if !capable {
		err := fmt.Errorf("firewall: backend %q cannot select complete restored tables atomically", name)
		if private != nil {
			err = errors.Join(err, private.Close())
		}
		return nil, err
	}
	r := &TableRestore{owners: make(map[string]bool, len(owners)), backend: backend, private: private, backendName: name, verify: verify}
	for _, owner := range owners {
		r.owners[owner] = true
	}
	tableRegistry.mu.Lock()
	r.stageRevision = tableRegistry.revision
	tableRegistry.restore = r
	tableRegistry.mu.Unlock()
	restoreWriters.restore = r
	return r, nil
}

// RecoverPreviousTableRestore runs before owner startup on a store that kept
// its previous active stamp. The backend checks the exact persisted receipt
// before touching any tables, even when the selected config has no firewall.
func RecoverPreviousTableRestore(ctx context.Context, backend, receipt string) error {
	backendsMu.Lock()
	factory := backends[backend]
	backendsMu.Unlock()
	if factory == nil {
		return fmt.Errorf("firewall: restore recovery backend %q is unavailable", backend)
	}
	instance, err := factory()
	if err != nil {
		return err
	}
	recoverer, ok := instance.(tableRestoreRecoveryBackend)
	if !ok {
		return errors.Join(fmt.Errorf("firewall: backend %q cannot recover this filter restore", backend), instance.Close())
	}
	return errors.Join(recoverer.RecoverPreviousTableRestore(ctx, receipt), instance.Close())
}

func (r *TableRestore) acquireWriter(ctx context.Context) error {
	restoreWriters.Lock()
	r.writer = true
	notifyTableWriters()
	for !reconcileMu.TryLock() {
		changed := restoreWriters.changed
		restoreWriters.Unlock()
		select {
		case <-ctx.Done():
			restoreWriters.Lock()
			r.writer = false
			notifyTableWriters()
			restoreWriters.Unlock()
			return context.Cause(ctx)
		case <-changed:
		}
		restoreWriters.Lock()
	}
	restoreWriters.Unlock()
	return context.Cause(ctx)
}

// Prepare builds and verifies the one complete table merge, holding the
// firewall writer before the first mutation can reach the kernel. It binds the
// interfaces to their devices, as applyMerged does for an ordinary pass. It requires
// an explicit replacement (possibly nil) for each staged owner. Settle must
// release the reservation even if preparation refuses.
func (r *TableRestore) Prepare(ctx context.Context, replacements map[string][]Table, receipt string) error {
	if r.prepared {
		return errors.New("firewall: table restore cannot prepare twice")
	}
	if r.settled {
		return errors.New("firewall: table restore already settled")
	}
	if !r.writer {
		return errors.New("firewall: restore has no writer reservation")
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	r.prepared = true
	r.replacements = make(map[string][]Table, len(replacements))
	for owner := range r.owners {
		tables, ok := replacements[owner]
		if !ok {
			return fmt.Errorf("firewall: restore omitted table owner %q", owner)
		}
		if err := verifyTableOwner(owner, tables); err != nil {
			return err
		}
		if tables != nil {
			r.replacements[owner] = deepCopyTables(tables)
		} else {
			r.replacements[owner] = nil
		}
	}
	r.merged = r.merge()
	for i := range r.merged {
		if set, missing := unresolvedProvidedSet(&r.merged[i]); missing {
			return fmt.Errorf("firewall: restore table %q has no provider for set %q", r.merged[i].Name, set)
		}
	}
	r.doubts = bindTables(r.merged, LastApplied(), r.backendName)
	if r.verify != nil {
		if err := r.verify(r.merged); err != nil {
			return fmt.Errorf("firewall: restore table verification: %w", err)
		}
	}
	var err error
	r.plan, err = r.backend.PrepareTableRestore(ctx, LastApplied(), r.merged, receipt)
	return err
}

func (r *TableRestore) merge() []Table {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	r.revision = tableRegistry.revision
	r.desired = make(map[string][]Table, len(tableRegistry.owners)+len(r.replacements))
	for owner, tables := range tableRegistry.owners {
		if !r.owners[owner] {
			r.desired[owner] = tables
		}
	}
	maps.Copy(r.desired, r.replacements)
	all := make([]Table, 0, len(r.desired))
	for _, owner := range slices.Sorted(maps.Keys(r.desired)) {
		all = append(all, deepCopyTables(r.desired[owner])...)
	}
	return mergeSameNameTables(all)
}

// Select submits or compensates a prepared complete merge while the writer is
// reserved. Outcome is authoritative even when the transport returned an error.
func (r *TableRestore) Select(ctx context.Context, candidate bool) (TableRestoreOutcome, error) {
	if r.plan == nil {
		return r.outcome, errors.New("firewall: table restore is not prepared")
	}
	if r.settled {
		return r.outcome, errors.New("firewall: table restore already settled")
	}
	if r.finishCommit == nil {
		r.finishCommit = beginObservedTableCommit()
	}
	returned := false
	defer func() {
		if !returned {
			r.finishCommit(errBackendApplyPanicked)
			r.finishCommit = nil
		}
	}()
	var result error
	r.outcome, result = r.plan.Select(ctx, candidate)
	returned = true
	if r.outcome != TableRestoreUnknown {
		r.finishCommit(result)
		r.finishCommit = nil
	}
	return r.outcome, result
}

// Settle publishes the known ruleset to registry readers and releases the sole
// writer. The coordinator calls it only after the durable selection agrees
// with the last Select outcome, or when no firewall operation was submitted.
func (r *TableRestore) Settle() error {
	if r.settled {
		return nil
	}
	if r.outcome == TableRestoreUnknown {
		return errors.New("firewall: restore kernel outcome is still unknown")
	}
	restoreWriters.Lock()
	tableRegistry.mu.Lock()
	if r.outcome == TableRestoreCandidate {
		for owner, tables := range r.replacements {
			delete(tableRegistry.unanswered, owner)
			if tables == nil {
				delete(tableRegistry.owners, owner)
				delete(tableRegistry.accepted, owner)
			} else {
				tableRegistry.owners[owner] = tables
			}
		}
		confirmTables(r.desired, r.revision)
		if r.owners[ConfigRoot] {
			tableRegistry.configRegistered = true
			tableRegistry.configAccepted = true
		}
		StoreLastApplied(r.merged)
		if r.doubts != nil {
			r.doubts.taken()
		}
		if r.private != nil {
			backendsMu.Lock()
			activeBackend = r.private
			setActiveBackendName(r.backendName)
			backendsMu.Unlock()
		}
	}
	observed := r.stageRevision
	if r.outcome == TableRestoreCandidate {
		observed = r.revision
	}
	r.deferred = observed != tableRegistry.revision || r.suppressedOrdinary.Load()
	tableRegistry.restore = nil
	tableRegistry.mu.Unlock()
	if r.writer {
		reconcileMu.Unlock()
	}
	r.settled = true
	restoreWriters.restore = nil
	notifyTableWriters()
	restoreWriters.Unlock()
	if r.outcome == TableRestoreCandidate {
		r.doubts.report()
	}
	if r.outcome == TableRestoreCandidate && r.acceptConfig != nil {
		r.acceptConfig()
	}
	if r.outcome == TableRestorePrevious && r.private != nil {
		return r.private.Close()
	}
	return nil
}

// NeedsReconcile reports unrelated table changes queued behind the restore.
// Reconcile them on the ordinary path after releasing BGP admission.
func (r *TableRestore) NeedsReconcile() bool { return r.settled && r.deferred }

func deferRestoredFirewallConfig(accept func()) bool {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	r := tableRegistry.restore
	if r == nil {
		return false
	}
	if !r.owners[ConfigRoot] {
		return false
	}
	r.acceptConfig = accept
	return true
}

func restoredFirewallConfigPending() bool {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	r := tableRegistry.restore
	return r != nil && r.owners[ConfigRoot]
}
