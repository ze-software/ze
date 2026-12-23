// Design: docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- a filter the firewall did not take
// Related: acceptfilter.go -- the Accept_Mode filter, one ledger
// Related: ownerfilter.go -- the address-owner filter, one ledger
// Related: backupfilter.go -- the backup discard, one ledger
// Related: filterretry.go -- the worker that publishes the waiting changes again

package vrrp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// errFilterQueued says that a filter restore owns the firewall, so the tables have
// not reached the kernel.
var errFilterQueued = errors.New("a firewall filter restore is in progress, and these rules wait for its end")

// errFilterTablesLost says that the kernel holds neither the new tables nor the
// previous ones of any owner, and that applying them again failed.
var errFilterTablesLost = errors.New("the kernel lost the firewall rules and did not take them back")

// applyFilterTables makes tables the desired set of one of this plugin's three
// firewall owners. Nil says that the kernel holds them.
func applyFilterTables(owner string, tables []firewall.Table) error {
	result, err := firewall.ApplyTables(owner, tables)
	if err == nil {
		if result != firewall.ReconcileApplied {
			return errFilterQueued
		}
		return nil
	}
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		return err
	}
	// ApplyTables requires this call: the kernel holds neither set of any owner.
	if repairErr := firewall.ApplyAll(); repairErr != nil {
		return fmt.Errorf("%w: %w, then %w", errFilterTablesLost, err, repairErr)
	}
	return err
}

// filterUnanswered reports whether err leaves open what the kernel holds, rather than
// saying that something refused the tables. The firewall keeps the new tables then,
// and another publish at once would wait out one more deadline.
func filterUnanswered(err error) bool {
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return false
	}
	if errors.Is(err, errFilterQueued) {
		return true
	}
	return errors.Is(err, firewall.ErrKernelTimeout) || errors.Is(err, firewall.ErrApplyUnconfirmed)
}

// filterWant is what one virtual router wants of a filter: an entry, or no entry.
// The zero value is the withdrawal.
type filterWant[E any] struct {
	entry E
	set   bool
}

// filterWaiting is a change that the kernel has not confirmed, with the last answer.
type filterWaiting[E any] struct {
	want filterWant[E]
	err  error
}

// filterFault is a waiting change as the operator surfaces and the retry worker read it.
type filterFault struct {
	router string // The instance's address-owner string (ownerString).
	filter string
	effect string // What this router does wrong meanwhile.
	err    error
}

// filterLedger holds the changes of one filter that wait. The entries in force live
// in the filter's own state map, which every method that changes them receives as
// held. One firewall owner carries the entries of every virtual router, so one
// router's refused entry MUST NOT enter a set that another router publishes.
type filterLedger[E any] struct {
	filter  string // The name `show vrrp` and the log give the filter.
	missing string // The effect of an entry that is wanted and not in force.
	stays   string // The effect of an entry that is withdrawn and still in force.
	same    func(a, b E) bool

	// mu guards waiting and is never held across a publish, so reading the ledger for
	// `show vrrp` and `ze doctor` does not wait for a retry in progress.
	mu      sync.Mutex
	waiting map[string]filterWaiting[E]
}

// change makes want the entry of router and publishes the set. It publishes nothing
// when want is in force already, so a group that never needs a filter never loads the
// firewall backend. After an error the change waits in the ledger, and the retry
// worker publishes it until the kernel takes it or a later change replaces it.
//
// The caller MUST hold the filter's mutex, and publish MUST publish held.
func (l *filterLedger[E]) change(held map[string]E, router string, want filterWant[E], publish func() error) error {
	if _, waits := l.wanted(router); !waits && l.inForce(held, router, want) {
		return nil
	}
	err := l.publish(held, router, want, publish)
	if err != nil {
		wakeFilterRetry()
	}
	return err
}

// retry publishes the waiting change of router again. The wanted entry is read here,
// under the filter's mutex, so a state change since the failure is what gets published.
// Nil also answers a change that another router's publish carried meanwhile.
//
// The caller MUST hold the filter's mutex, and publish MUST publish held.
func (l *filterLedger[E]) retry(held map[string]E, router string, publish func() error) error {
	if want, waits := l.wanted(router); waits {
		return l.publish(held, router, want, publish)
	}
	return nil // Settled since the worker listed it.
}

// publish applies want to held and publishes it. On return held is the set that the
// firewall keeps registered for this owner.
func (l *filterLedger[E]) publish(held map[string]E, router string, want filterWant[E], publish func() error) error {
	before := maps.Clone(held)
	// Every publish carries the waiting withdrawals: a smaller set is never refused
	// for what it leaves out, and the last router to leave MUST take them all along.
	for _, gone := range l.withdrawals() {
		delete(held, gone)
	}
	if want.set {
		held[router] = want.entry
	} else {
		delete(held, router)
	}

	err := publish()
	if err != nil {
		// The firewall keeps an empty set whatever it answers. With no backend loaded
		// it also keeps the new tables, and says so with no error that can be told
		// from a refusal. The next publish replaces the whole set, and a router with a
		// waiting change always publishes, so the difference does not last.
		if len(held) > 0 && !filterUnanswered(err) {
			clear(held)
			maps.Copy(held, before)
		}
	}
	l.record(held, router, want, err)
	return err
}

// record notes the answer to one publish. A success confirms the whole set, so it
// settles the change of every router that the set satisfies.
func (l *filterLedger[E]) record(held map[string]E, router string, want filterWant[E], err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		delete(l.waiting, router)
		maps.DeleteFunc(l.waiting, func(other string, w filterWaiting[E]) bool {
			return l.inForce(held, other, w.want)
		})
		return
	}
	l.waiting[router] = filterWaiting[E]{want: want, err: err}
	if !errors.Is(err, errFilterTablesLost) {
		return
	}
	for other, entry := range held {
		if _, waits := l.waiting[other]; !waits {
			l.waiting[other] = filterWaiting[E]{want: filterWant[E]{entry: entry, set: true}, err: err}
		}
	}
}

// inForce reports whether held gives router what it wants.
func (l *filterLedger[E]) inForce(held map[string]E, router string, want filterWant[E]) bool {
	entry, has := held[router]
	if !want.set {
		return !has
	}
	return has && l.same(entry, want.entry)
}

func (l *filterLedger[E]) wanted(router string) (filterWant[E], bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, waits := l.waiting[router]
	return w.want, waits
}

func (l *filterLedger[E]) withdrawals() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var routers []string
	for router, w := range l.waiting {
		if !w.want.set {
			routers = append(routers, router)
		}
	}
	return routers
}

// faults answers the waiting changes, sorted by router. Safe for concurrent use.
func (l *filterLedger[E]) faults() []filterFault {
	l.mu.Lock()
	defer l.mu.Unlock()
	faults := make([]filterFault, 0, len(l.waiting))
	for _, router := range slices.Sorted(maps.Keys(l.waiting)) {
		w := l.waiting[router]
		effect := l.stays
		if w.want.set {
			effect = l.missing
		}
		faults = append(faults, filterFault{router: router, filter: l.filter, effect: effect, err: w.err})
	}
	return faults
}

// filterRetryWake tells the retry worker that a change waits. Buffered by one: the
// worker reads the ledgers when it wakes, so two signals say no more than one.
var filterRetryWake = make(chan struct{}, 1)

func wakeFilterRetry() {
	select {
	case filterRetryWake <- struct{}{}:
	default: // A signal is pending already.
	}
}
