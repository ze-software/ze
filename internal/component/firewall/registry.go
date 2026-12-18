// Design: docs/architecture/firewall/README.md -- firewall table registry
// Related: metrics.go -- observeApply, the reconcile latency and timeout report

package firewall

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var errFirewallBackendNotLoaded = errors.New("firewall backend not loaded")

type backendVerifierError struct {
	backend string
	err     error
}

func (e *backendVerifierError) Error() string {
	var b textbuf.Buffer
	b.Str("firewall: backend ").Str(strconv.Quote(e.backend)).Str(" refused registered tables: ").Err(e.err)
	return b.String()
}

func (e *backendVerifierError) Unwrap() error { return e.err }

// flushOnShutdown gates whether an orderly ze process stop (SIGTERM) removes
// ze-owned firewall tables from the kernel. Default true: stopping the daemon
// leaves no rules behind. Set false via `firewall { flush-on-shutdown false; }`
// to use ze as a one-shot provisioner -- program the rules, exit, and leave them
// running (like nft -f). This keys off how the process exits and is unrelated to
// BGP graceful restart. A crash never runs the shutdown path (no cleanup
// executes), so tables always persist across a crash regardless of this setting.
var flushOnShutdown atomic.Bool

//nolint:gochecknoinits // package default: flush-on-shutdown is on unless config disables it
func init() { flushOnShutdown.Store(true) }

// setFlushOnShutdown records the parsed firewall `flush-on-shutdown` option.
// Called from the firewall engine when it processes a firewall config section;
// a copp-only config (no firewall block) leaves the default (true) in place.
func setFlushOnShutdown(v bool) { flushOnShutdown.Store(v) }

// FlushOnShutdownEnabled reports whether an orderly daemon stop removes what Ze
// programmed. A table producer that also owns kernel state outside the tables,
// such as policy routing and its ip rules, MUST ask it before it withdraws that
// state at a daemon stop. The option is process-local, like the table registry.
// Safe for concurrent use.
func FlushOnShutdownEnabled() bool { return flushOnShutdown.Load() }

// FlushAllTables removes every ze-owned table the active backend applied, by
// clearing the registry and reconciling an empty desired state. The firewall
// engine calls this on a CLEAN shutdown (when flush-on-shutdown is enabled)
// before CloseBackend, so removal is a single ordered actor holding a live
// backend -- no race with the per-plugin withdraw paths. A no-op when no
// backend is loaded.
//
// The engine cannot tell a daemon stop from a restart of its own plugin, and
// after a restart the other owners still run and still want their tables. The
// flush therefore keeps what it took from each owner, and the next engine start
// in this process MUST give it back (readmitFlushedTables). After a daemon stop
// nothing starts, so nothing comes back.
func FlushAllTables() error {
	return applyAll(true)
}

// defaultBackendForAutoload is the backend ApplyAll loads on demand when a
// plugin (copp, policy-routes, ddos-local) registers tables but the operator
// wrote no firewall {} block, so no firewall config section ever loaded a
// backend. It mirrors defaultBackendName ("kernel" on Linux, "" elsewhere) but is
// a var so host tests can inject a fake backend name where the OS default is
// empty (darwin).
var defaultBackendForAutoload = defaultBackendName

var tableRegistry = struct {
	mu       sync.Mutex
	owners   map[string][]Table
	flushed  map[string][]Table // What FlushAllTables took from each owner, until readmitFlushedTables.
	restore  *TableRestore
	revision uint64
}{
	owners: make(map[string][]Table),
}

// reconcileMu serializes the ENTIRE ApplyAll body -- snapshot AND apply -- so
// that at most one owner is ever inside Backend.Apply at a time. It is the
// OUTERMOST firewall lock; the lock order is:
//
//	reconcileMu -> tableRegistry.mu -> backendsMu -> backend-internal
//
// No ApplyAll call site holds tableRegistry.mu or backendsMu on entry (every
// caller releases both first; FlushAllTables unlocks tableRegistry.mu before
// calling ApplyAll), so acquiring reconcileMu first never inverts an existing
// order and cannot self-deadlock.
//
// It must span the whole body, not just b.Apply: the desired-state snapshot is
// taken under tableRegistry.mu and released before b.Apply runs. Locking only
// around b.Apply would let two callers apply STALE snapshots out of order and
// converge the kernel to a superseded state (owner A's older snapshot landing
// after owner B's newer one). Serializing snapshot+apply together makes each
// reconcile observe every registration that completed before it and forbids
// concurrent Backend.Apply, which no backend is required to tolerate (see the
// single-writer contract on Backend.Apply in backend.go).
var reconcileMu sync.Mutex

// RegisterTables stores a component's desired nftables tables under an
// owner key. Call ApplyAll to reconcile the merged set against the kernel.
// Passing nil withdraws the owner and always succeeds.
//
// Every table name MUST carry tableNamePrefix, and a name without it is
// refused rather than stored. A backend decides which kernel tables ze owns by
// that prefix, so an unprefixed table is never swept: it outlives the config or
// the route that asked for it, and the next reconcile appends to it instead of
// replacing it. Refusing here keeps such a table out of the kernel, and tells
// the owner rather than dropping its rules quietly.
//
// A name another owner reserved (MustReserveTableNames) is refused too, before
// the registry changes, so the reserving owner's tables stay as they were. An
// unreserved name stays shareable: firewall-irr registers sets into an operator
// table's name, and ApplyAll merges them.
func RegisterTables(owner string, tables []Table) error {
	if err := verifyTableOwner(owner, tables); err != nil {
		return err
	}
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	if restore := tableRegistry.restore; restore != nil && restore.owners[owner] {
		return nil
	}
	tableRegistry.revision++
	// The owner's newest word replaces what a flush kept for it, a withdrawal
	// included: a later engine start MUST NOT bring back tables it gave up.
	delete(tableRegistry.flushed, owner)
	if tables == nil {
		delete(tableRegistry.owners, owner)
		return nil
	}
	tableRegistry.owners[owner] = tables
	return nil
}

// readmitFlushedTables gives back the tables a flush took from every owner but
// the firewall engine itself, which registers its own from its config, and
// reports whether there were any. The caller MUST reconcile afterward. An owner
// that registered or withdrew since the flush keeps what it said last.
func readmitFlushedTables() bool {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	flushed := tableRegistry.flushed
	tableRegistry.flushed = nil
	delete(flushed, ConfigRoot)
	delete(flushed, conntrackHelperOwner)
	if len(flushed) == 0 {
		return false
	}
	maps.Copy(tableRegistry.owners, flushed)
	tableRegistry.revision++
	return true
}

func verifyTableOwner(owner string, tables []Table) error {
	for i := range tables {
		if !strings.HasPrefix(tables[i].Name, tableNamePrefix) {
			return fmt.Errorf("firewall: owner %q registered table %q without the %q ownership prefix",
				owner, tables[i].Name, tableNamePrefix)
		}
	}
	return refuseForeignReservations(owner, tables)
}

// ApplyAll merges tables from all registered owners, runs the selected backend's
// verifier, and calls backend.Apply with the full set. Tables with the same Name
// and Family from different owners are merged: their Chains, Sets, and Flowtables
// are concatenated so that e.g. a plugin can register sets for a table
// whose chains are owned by the firewall engine.
//
// Every registered CommitObserver runs just before Backend.Apply and hears its
// outcome after, inside reconcileMu; an early return before Apply (no backend,
// an autoload failure, a verifier refusal) runs none of them.
func ApplyAll() error {
	return applyAll(false)
}

func applyAll(flush bool) error {
	// Report the reconcile AFTER reconcileMu is released. Registered before the
	// unlock defer, so LIFO runs it last: observeApply writes a log line on a
	// timeout, and a syscall under the process-wide reconcile lock would extend
	// exactly the hold this spec exists to keep short.
	//
	// applyResult stays empty until Apply is entered, which is what keeps the
	// early returns below (no backend, autoload failure) out of the histogram:
	// no reconcile was attempted, so there is nothing to record.
	var (
		applyStart  time.Time
		applyResult string
		err         error
	)
	defer func() {
		if applyResult == "" {
			return
		}
		observeApply(time.Since(applyStart), applyResult, err)
	}()

	// Serialize the whole snapshot-plus-apply so at most one owner is inside
	// Backend.Apply at a time and no stale snapshot lands out of order. See the
	// reconcileMu doc for the lock order and rationale.
	if !lockOrdinaryTableWriter() {
		if flush {
			return errTableRestoreOwnsBackend
		}
		return nil
	}
	defer unlockTableWriter()

	tableRegistry.mu.Lock()
	if flush {
		if tableRegistry.restore != nil {
			tableRegistry.mu.Unlock()
			return errTableRestoreOwnsBackend
		}
		tableRegistry.flushed = tableRegistry.owners
		tableRegistry.owners = make(map[string][]Table)
		tableRegistry.revision++
	}
	totalCap := 0
	for _, t := range tableRegistry.owners {
		totalCap += len(t)
	}
	all := make([]Table, 0, totalCap)
	owners := make([]string, 0, len(tableRegistry.owners))
	for owner := range tableRegistry.owners {
		owners = append(owners, owner)
	}
	slices.Sort(owners)
	for _, owner := range owners {
		all = append(all, tableRegistry.owners[owner]...)
	}
	privateRestore := tableRegistry.restore != nil && tableRegistry.restore.private != nil
	tableRegistry.mu.Unlock()
	all = mergeSameNameTables(all)

	all = dropTablesMissingAProvidedSet(all)

	backendsMu.Lock()
	// A plugin (copp, policy-routes, ddos-local) can register tables without
	// the operator writing a firewall {} block, so no firewall config section
	// ever loaded a backend. Load the OS default on demand so plugin-owned
	// tables still reach the kernel. Guarded on len(all) > 0 so a withdraw
	// (register nil + reconcile) with nothing loaded stays a no-op instead of
	// spinning up a backend just to apply an empty set.
	//
	// LegacySweepPending is the one exemption to that guard, and it is a
	// one-shot: an empty set must reach a backend once, because the tables an
	// older ze build wrote without the ownership prefix are deleted inside
	// Backend.Apply and nothing else can reach them. Without it a box holding
	// such a table, with no firewall {} section and no owner registering
	// anything, keeps enforcing that build's rules forever (legacy_tables.go).
	//
	// Backend.Apply reads the same flag to decide whether to look for such a
	// table at all, and legacySweepReached below clears it once this reconcile
	// succeeds. So the removal happens on the first reconcile of the process
	// and on no later one: it is a migration with an end, not a standing rule
	// that deletes a matching table in every release from here on.
	if activeBackend == nil && privateRestore {
		backendsMu.Unlock()
		return nil
	}
	if activeBackend == nil && (len(all) > 0 || LegacySweepPending()) && defaultBackendForAutoload != "" {
		if err := loadBackendLocked(defaultBackendForAutoload); err != nil {
			backendsMu.Unlock()
			return err
		}
	}
	b := activeBackend
	backendName := ActiveBackendName()
	verify, hasVerifier := verifiers[backendName]
	backendsMu.Unlock()

	if b == nil {
		// No backend and nothing to apply: nothing to reconcile, so a
		// plugin withdraw before any backend loaded succeeds as a no-op.
		// No backend but tables pending (non-Linux, no OS default): surface
		// the not-loaded error as before.
		//
		// The snapshot is left as it is on the no-op return, because no Apply
		// ran. The snapshot states what the kernel holds, and this path wrote
		// nothing to the kernel, so clearing it would report a withdraw that
		// never happened. CloseBackend clears the snapshot when the backend
		// that owned the state goes away, which is the only event that makes
		// "nothing is applied" a fact rather than an empty merged set.
		if len(all) == 0 {
			return nil
		}
		return errFirewallBackendNotLoaded
	}
	// Plugin-owned tables bypass OnConfigVerify. Verify the same merged state
	// Apply will receive, using the verifier captured with that backend under
	// backendsMu. The callback runs outside that mutex, but inside reconcileMu.
	// Refusal leaves both kernel state and LastApplied untouched; the owner can
	// correct or withdraw its desired tables through the normal registry path.
	if hasVerifier {
		if verifyErr := verify(all); verifyErr != nil {
			return &backendVerifierError{backend: backendName, err: verifyErr}
		}
	}
	// Time every reconcile, and report a wedged dataplane at the one place that
	// calls Backend.Apply. An owner sees only its own failed apply; this layer is
	// where "the dataplane is behind the registry, for every owner" becomes
	// observable (metrics.go). The observation itself runs after the unlock, in
	// the defer registered at the top of this function.
	//
	// applyResult is set to panic BEFORE the call and overwritten only once Apply
	// has returned, so a backend that unwinds is recorded as a panic rather than
	// lost or filed as healthy.
	applyStart = time.Now()
	applyResult = applyResultPanic

	// The commit observers (commit_observer.go) run just before Apply and are told
	// its outcome once it returns, still inside reconcileMu, so an observer sees
	// every commit Ze makes and never two at once. FlushAllTables reaches here
	// through this function too.
	err = applyObserved(b, all)
	applyResult = applyResultOf(err)
	if err == nil {
		// The reconcile reached a backend, which is where the one-time removal
		// of an older build's tables happens. Record it so the empty-set
		// exemption above lasts one reconcile rather than the whole process.
		legacySweepReached()

		// Record the merged set here, at the one call site of Backend.Apply,
		// because this is the only place that knows what the kernel now holds:
		// every owner's tables, not one owner's config. The readback
		// (LastApplied, consumed by `show firewall ruleset` and the web pages)
		// would otherwise be blind to a table a plugin owns -- firewall-irr,
		// copp, policy-routes, ddos-local.
		//
		// A merged set that is empty and that a live backend accepted is a
		// genuine "every owner withdrew", so it is recorded as an empty
		// snapshot rather than left stale. Only a failed Apply keeps the
		// previous snapshot, so a red reconcile never publishes state the
		// kernel does not hold.
		StoreLastApplied(all)
	}
	return err
}

type tableKey struct {
	name   string
	family TableFamily
}

func mergeSameNameTables(tables []Table) []Table {
	if len(tables) <= 1 {
		return tables
	}
	groups := make(map[tableKey]int, len(tables))
	merged := make([]Table, 0, len(tables))
	for _, t := range tables {
		k := tableKey{t.Name, t.Family}
		if idx, ok := groups[k]; ok {
			merged[idx].Chains = append(merged[idx].Chains, t.Chains...)
			merged[idx].Sets = append(merged[idx].Sets, t.Sets...)
			merged[idx].Flowtables = append(merged[idx].Flowtables, t.Flowtables...)
			merged[idx].CtHelpers = append(merged[idx].CtHelpers, t.CtHelpers...)
		} else {
			groups[k] = len(merged)
			merged = append(merged, t)
		}
	}
	return merged
}

// dropTablesMissingAProvidedSet returns the tables the backend can program,
// leaving out each one whose terms name a set no owner registered, and reports
// every omission at WARN.
//
// A term can name a set that a DIFFERENT owner registers (the IRR leaves are
// the case that exists today). The two owners meet here and nowhere earlier,
// and they do not register in a fixed order: at startup the firewall engine
// configures before the plugin that supplies the set, and in a reload
// transaction the participants apply in whatever order the orchestrator emits.
// Handing the backend a rule whose set is not there fails the whole reconcile,
// so the table that names it waits for its supplier: that owner calls ApplyAll
// when it registers, and the table is programmed then.
//
// The unit is one TABLE, and it is the smallest unit that can wait. An
// nftables set is table-local, so a set another table declares can never
// resolve this table's term, and dropping this table can never unresolve
// another one. Holding back the WHOLE reconcile instead was the first answer,
// and it made one absent supplier the whole firewall's problem: a cold IRR
// cache registers no set at all, so the operator's tables, copp, the DDoS
// tables and the policy routes all stayed out of the kernel behind one WARN,
// with no supplier on the way.
//
// A table that is left out is not programmed, so the traffic it filters is not
// filtered. That is the same choice buildIfaceTables makes for a binding with
// no prefixes (internal/component/firewall/plugins/irr/sets.go): a rule set
// with no data behind it is not a filter, and an unfiltered port beats a
// blackholed one.
func dropTablesMissingAProvidedSet(tables []Table) []Table {
	kept := make([]Table, 0, len(tables))
	for i := range tables {
		setName, missing := unresolvedProvidedSet(&tables[i])
		if missing {
			if log := loggerPtr.Load(); log != nil {
				log.Warn("firewall: table held back, a rule names a set no owner has registered yet",
					"table", tables[i].Name, "set", setName,
					"effect", "this table is not programmed until the owner of that set registers it; every other table is")
			}
			continue
		}
		kept = append(kept, tables[i])
	}
	return kept
}

// unresolvedProvidedSet reports the first match in tbl that names a set another
// owner supplies (MatchInSet.ProvidedType is set) and that tbl does not
// declare. It returns the set name for the log line. A match with no
// ProvidedType is not examined here: ValidateTables already refused it at
// verify, where the operator sees the error.
func unresolvedProvidedSet(tbl *Table) (setName string, found bool) {
	declared := collectSetNames(tbl)
	for j := range tbl.Chains {
		for k := range tbl.Chains[j].Terms {
			for _, m := range tbl.Chains[j].Terms[k].Matches {
				in, ok := m.(MatchInSet)
				if !ok {
					continue
				}
				if in.ProvidedType == 0 {
					continue
				}
				if _, ok := declared[in.SetName]; !ok {
					return in.SetName, true
				}
			}
		}
	}
	return "", false
}
