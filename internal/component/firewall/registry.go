// Design: docs/architecture/firewall/README.md -- firewall table registry
// Related: reconcile_pass.go -- reconcilePass, what one pass does with an owner's new tables
// Related: metrics.go -- observeApply, the reconcile latency and timeout report
// Related: reapply.go -- ReapplyBackend, a backend asking for its tables again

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
	"github.com/ze-software/ze/pkg/plugin/sdk"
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
	_, err := applyPass(reconcilePass{flush: true})
	return err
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
	// accepted holds the set each owner had in the last pass that the dataplane
	// accepted. A withdrawal forgets it.
	accepted map[string][]Table
	// unanswered names each owner whose registered set got no verdict yet, with the
	// revision that stored it. When that set is refused later, the owner goes back to
	// its accepted one: tables that nobody accepted MUST NOT block the other owners.
	unanswered map[string]uint64
	// configRegistered is true once this start of the firewall engine registered
	// its configuration (even with zero operator tables). FlushAllTables resets
	// it so tables readmitted for other owners cannot release waiting links
	// before the restarted engine registers its configuration again.
	configRegistered bool
	// configAccepted is true once a pass carrying the firewall engine's
	// configuration succeeded in the dataplane since the last flush.
	configAccepted bool
}{
	owners:     make(map[string][]Table),
	accepted:   make(map[string][]Table),
	unanswered: make(map[string]uint64),
}

// reconcileMu serializes the ENTIRE body of applyPass -- snapshot, apply, and the
// registration of the candidate -- so that at most one owner is ever inside
// Backend.Apply at a time. The lock order is:
//
//	reconcileMu -> tableRegistry.mu -> backendsMu -> backend-internal
//
// restoreWriters (restore.go) is outside that order: its holder takes reconcileMu
// with TryLock only, so a holder of reconcileMu may wait for restoreWriters.
//
// LoadBackend and CloseBackend hold reconcileMu too, so the backend of an apply
// stays loaded until the apply ends.
//
// No caller of applyPass holds tableRegistry.mu or backendsMu on entry, so
// acquiring reconcileMu first never inverts an existing order and cannot
// self-deadlock.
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
// An owner that calls both SHOULD call ApplyTables. The tables stored here stay
// when the reconcile refuses them, and then every later reconcile of any owner
// fails on them.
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
	storeTables(owner, tables)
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
	delete(flushed, vrfConntrackOwner)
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

// ReconcileResult says what a reconcile did with the registered tables.
type ReconcileResult uint8

const (
	// ReconcileUnspecified comes with an error, and the error says what happened.
	ReconcileUnspecified ReconcileResult = iota
	// ReconcileApplied means that the kernel holds what the registry holds, but for a
	// table left out because a set it reads is missing, which the log says. It is
	// also the answer when no backend is loaded and no owner has a table.
	ReconcileApplied
	// ReconcileQueued means that the registry holds the tables, and nothing reached
	// the dataplane yet: either a filter restore owns the firewall writer, or the
	// backend answered ErrBackendNotReady because the dataplane is not connected.
	// LastQueuedReason says which reason holds. A later reconcile applies what the
	// registry holds then. For an owner whose tables a filter restore itself
	// replaces, that is what the restore settled on: RegisterTables and ApplyTables
	// store nothing for it meanwhile.
	ReconcileQueued
)

// QueuedReason reports why a firewall reconcile returned ReconcileQueued.
type QueuedReason uint8

const (
	QueuedNone QueuedReason = iota
	QueuedRestore
	QueuedNotConnected
)

var lastQueuedReason atomic.Uint32

func setLastQueuedReason(reason QueuedReason) {
	lastQueuedReason.Store(uint32(reason))
}

// LastQueuedReason reports the reason tables were queued: QueuedRestore while a
// filter restore owns the writer, QueuedNotConnected when the backend answered
// ErrBackendNotReady, or QueuedNone otherwise. It ends with the next pass that gets an
// answer, a refusal included. Safe for concurrent use.
func LastQueuedReason() QueuedReason {
	restoreWriters.Lock()
	restoring := restoreWriters.restore != nil
	restoreWriters.Unlock()
	if restoring {
		return QueuedRestore
	}
	tableRegistry.mu.Lock()
	restoring = tableRegistry.restore != nil
	tableRegistry.mu.Unlock()
	if restoring {
		return QueuedRestore
	}
	return QueuedReason(lastQueuedReason.Load())
}

// ApplyTables makes tables the desired set of owner and applies the merged set of
// every owner, in one hold of reconcileMu. Another owner that reconciles meanwhile
// therefore never applies a set that the dataplane refused, as it can between a
// RegisterTables and an ApplyAll. nil withdraws the owner. A table name that
// RegisterTables refuses is refused here too, before anything changes. Safe for
// concurrent use, but one owner MUST NOT have two calls in progress.
//
// After an error the registry holds, for owner:
//
//   - its previous tables, when the verifier or the dataplane refused the new ones,
//     and when the dataplane holds neither set (sdk.ErrRunningConfigLost): after
//     that one the caller MUST call ApplyAll. When the previous tables got no
//     verdict themselves, these are the last ones the dataplane accepted;
//   - the new ones, when nothing refused them: no backend is loaded, or the
//     dataplane did not confirm them (ErrKernelTimeout, ErrApplyUnconfirmed). The
//     next reconcile applies them;
//   - none, when it withdrew.
//
// ReconcileQueued means what it means for Reconcile. Tables that got no verdict, queued
// ones included, do not block another owner: when its reconcile is refused with them and
// accepted without them, this owner is back on its last accepted tables, and the
// operator reads why under doctor-firewall-late-refusal.
func ApplyTables(owner string, tables []Table) (ReconcileResult, error) {
	if tables == nil {
		return applyOwnerTables(owner, nil, keepAlways)
	}
	return applyOwnerTables(owner, tables, keepUnlessRefused)
}

// ReplaceTables is ApplyTables for a change that the caller refuses after any error, as a
// plugin refuses a commit: the registry then holds for owner what it held before the call,
// also when the dataplane did not answer or tables is nil. The dataplane can hold the new
// tables after ErrApplyUnconfirmed, and neither set after sdk.ErrRunningConfigLost. The
// caller MUST reconcile after both. Safe for concurrent use under the rule of ApplyTables.
func ReplaceTables(owner string, tables []Table) (ReconcileResult, error) {
	return applyOwnerTables(owner, tables, keepAccepted)
}

// applyOwnerTables is ApplyTables with the rule for an error left to the caller.
func applyOwnerTables(owner string, tables []Table, keep candidateRule) (ReconcileResult, error) {
	if err := verifyTableOwner(owner, tables); err != nil {
		return ReconcileUnspecified, err
	}
	result, err := applyPass(reconcilePass{candidate: map[string][]Table{owner: tables}, keep: keep})
	if errors.Is(err, errTableRestoreOwnsBackend) {
		setLastQueuedReason(QueuedRestore)
		return ReconcileQueued, nil
	}
	return result, err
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
//
// Nil does not say that the kernel holds the tables: a filter restore can have
// queued them. An owner that changes other kernel state after its tables MUST call
// Reconcile, and wait while the answer is ReconcileQueued.
func ApplyAll() error {
	_, err := Reconcile()
	return err
}

// Reconcile does what ApplyAll does, and says whether the tables reached the
// kernel. With an error the result is ReconcileUnspecified. Safe for concurrent use.
func Reconcile() (ReconcileResult, error) {
	return applyPass(reconcilePass{})
}

// applyPass is the one path every apply takes.
func applyPass(pass reconcilePass) (ReconcileResult, error) {
	// Report the reconcile AFTER reconcileMu is released. Registered before the
	// unlock defer, so LIFO runs it last: observeApply writes a log line on a
	// timeout, and a syscall under the process-wide reconcile lock would extend
	// exactly the hold this spec exists to keep short.
	var seen passReport
	defer seen.report()

	// Serialize the whole snapshot-plus-apply so at most one owner is inside
	// Backend.Apply at a time and no stale snapshot lands out of order. See the
	// reconcileMu doc for the lock order and rationale.
	for !lockOrdinaryTableWriter() {
		if pass.flush {
			return ReconcileUnspecified, errTableRestoreOwnsBackend
		}
		queued, err := queueBehindRestore(&pass)
		if err != nil {
			return ReconcileUnspecified, err
		}
		if queued {
			setLastQueuedReason(QueuedRestore)
			return ReconcileQueued, nil
		}
	}
	defer unlockTableWriter()

	result, err := applyOnce(&pass, &seen)
	if !pass.wentBack {
		return result, err
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return result, err // The caller applies the registered tables.
	}
	// The dataplane can hold the set this owner just gave up: its answer was lost.
	var back reconcilePass
	if _, backErr := applyOnce(&back, &seen); backErr != nil {
		return ReconcileUnspecified, sdk.RunningConfigLost(JoinPutBackFailure(err, backErr),
			"the firewall refused the new tables, and could not take the previous ones back",
			"correct what the error above names")
	}
	return result, err
}

// applyMerged applies the merged set of every owner, with the candidate in place of
// the registered set of each owner it names. The caller MUST hold reconcileMu.
func applyMerged(pass *reconcilePass, seen *applyObservation) (ReconcileResult, error) {
	pass.raiseErr = nil
	pass.configRefusedWithoutPrior = false
	pass.notReady = false
	pass.linkHold = nil
	pass.doubts = nil
	pass.releasedLinks = nil
	pass.waitingAfter = nil

	if pass.keep == keepAlways {
		storeCandidate(pass.candidate)
	}
	tableRegistry.mu.Lock()
	if pass.flush {
		if tableRegistry.restore != nil {
			tableRegistry.mu.Unlock()
			return ReconcileUnspecified, errTableRestoreOwnsBackend
		}
		tableRegistry.flushed = tableRegistry.owners
		tableRegistry.owners = make(map[string][]Table)
		tableRegistry.configRegistered = false
		tableRegistry.configAccepted = false
		tableRegistry.revision++
	}
	hadConfigRegistered := tableRegistry.configRegistered
	hadConfigAccepted := tableRegistry.configAccepted
	configFellBack := false
	if pass.fallback != nil {
		_, configFellBack = pass.fallback[ConfigRoot]
	}
	pass.configAcceptedBefore = hadConfigAccepted
	pass.configRefusedWithoutPrior = configFellBack && !hadConfigAccepted
	pass.readAgain()
	desired := maps.Clone(tableRegistry.owners)
	maps.Copy(desired, pass.fallback)
	maps.Copy(desired, pass.candidate)
	pass.desired = desired
	if pass.fallback == nil {
		pass.revision = tableRegistry.revision // The second try judges what the first one refused.
	}
	totalCap := 0
	for _, t := range desired {
		totalCap += len(t)
	}
	all := make([]Table, 0, totalCap)
	for _, owner := range slices.Sorted(maps.Keys(desired)) {
		all = append(all, desired[owner]...)
	}
	privateRestore := tableRegistry.restore != nil && tableRegistry.restore.private != nil
	if privateRestore {
		// Set under the lock Settle takes, so that Settle cannot miss it.
		tableRegistry.restore.suppressedOrdinary.Store(true)
	}
	tableRegistry.mu.Unlock()
	all = mergeSameNameTables(all)

	all = dropTablesMissingAProvidedSet(all)

	backendsMu.Lock()
	if pass.only != "" && ActiveBackendName() != pass.only {
		backendsMu.Unlock()
		return ReconcileApplied, nil
	}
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
		if err := queueCandidate(pass); err != nil {
			return ReconcileUnspecified, err
		}
		setLastQueuedReason(QueuedRestore)
		return ReconcileQueued, nil
	}
	if activeBackend == nil && (len(all) > 0 || LegacySweepPending()) && defaultBackendForAutoload != "" {
		if err := loadBackendLocked(defaultBackendForAutoload); err != nil {
			backendsMu.Unlock()
			return ReconcileUnspecified, err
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
			return ReconcileApplied, nil
		}
		return ReconcileUnspecified, errFirewallBackendNotLoaded
	}
	lh, _ := b.(LinkHoldBackend)
	pass.linkHold = lh
	pass.backendName = backendName
	// all is the copy of this pass, so the registry keeps the tables unbound and the
	// next pass asks again. LastApplied holds what the last accepted pass found, and
	// deviceWorker asks for the devices of its tables between two passes.
	doubts := bindTables(all, LastApplied(), backendName)
	// Plugin-owned tables bypass OnConfigVerify. Verify the same merged state
	// Apply will receive, using the verifier captured with that backend under
	// backendsMu. The callback runs outside that mutex, but inside reconcileMu.
	// Refusal leaves both kernel state and LastApplied untouched; the owner can
	// correct or withdraw its desired tables through the normal registry path.
	if hasVerifier {
		if verifyErr := verify(all); verifyErr != nil {
			setLastQueuedReason(QueuedNone) // Tables that waited got this answer.
			return ReconcileUnspecified, &backendVerifierError{backend: backendName, err: verifyErr}
		}
	}
	// Time every reconcile, and report a wedged dataplane at the one place that
	// calls Backend.Apply. An owner sees only its own failed apply; this layer is
	// where "the dataplane is behind the registry, for every owner" becomes
	// observable (metrics.go). The observation itself runs after the unlock, in
	// applyPass.
	//
	// The result is set to panic BEFORE the call and overwritten only once Apply
	// has returned, so a backend that unwinds is recorded as a panic rather than
	// lost or filed as healthy.
	seen.start = time.Now()
	seen.result = applyResultPanic

	var linkHoldTicket any
	if lh != nil {
		if pass.flush {
			lh.OnLinkHoldFlush()
		} else {
			linkHoldTicket = lh.PrepareLinkHoldApply()
		}
	}

	// The commit observers (commit_observer.go) run just before Apply and are told
	// its outcome once it returns, still inside reconcileMu, so an observer sees
	// every commit Ze makes and never two at once. FlushAllTables reaches here
	// through this function too.
	err := applyObserved(b, all)
	seen.result, seen.err = applyResultOf(err), err
	if errors.Is(err, ErrBackendNotReady) {
		if pass.flush {
			return ReconcileQueued, nil
		}
		pass.notReady = true
		if lh != nil {
			pass.waitingAfter = lh.WaitingLinkNames()
		}
		setLastQueuedReason(QueuedNotConnected)
		return ReconcileQueued, nil
	}
	// The dataplane answered, so nothing waits for it any more, also when it refused.
	setLastQueuedReason(QueuedNone)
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
		pass.doubts = doubts.taken()

		mayMark := settleConfigRegistrationOnApply(pass, hadConfigRegistered)
		if lh != nil && !pass.flush {
			waitingBefore := lh.WaitingLinkNames()
			if raiseErr := lh.CompleteLinkHoldApply(linkHoldTicket, mayMark, pass.isConfigApply); raiseErr != nil {
				loggerPtr.Load().Warn("firewall: link release after apply reported an error",
					"code", codeDoctorFirewallReapply, "fix", reapplyFix, "error", raiseErr)
				pass.raiseErr = raiseErr
			}
			pass.waitingAfter = lh.WaitingLinkNames()
			if mayMark {
				pass.releasedLinks = diffLinkNames(waitingBefore, pass.waitingAfter)
			}
		}
		return ReconcileApplied, nil
	}
	return ReconcileUnspecified, err
}

func diffLinkNames(before, after []string) []string {
	if len(before) == 0 {
		return nil
	}
	stillWaiting := make(map[string]struct{}, len(after))
	for _, name := range after {
		stillWaiting[name] = struct{}{}
	}
	var released []string
	for _, name := range before {
		if _, waiting := stillWaiting[name]; !waiting {
			released = append(released, name)
		}
	}
	return released
}

// settleConfigRegistrationOnApply updates configRegistered and configAccepted
// after Backend.Apply succeeds and reports whether this pass may mark VPP
// interfaces as filtered.
func settleConfigRegistrationOnApply(pass *reconcilePass, hadConfigRegistered bool) bool {
	if pass.flush {
		return false
	}
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	if pass.isConfigApply {
		tableRegistry.configRegistered = true
		tableRegistry.configAccepted = true
		return true
	}
	if pass.configRefusedWithoutPrior {
		tableRegistry.configRegistered = false
		return false
	}
	if hadConfigRegistered {
		tableRegistry.configAccepted = true
		return true
	}
	return false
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
			if merged[idx].Topology == nil && t.Topology != nil {
				merged[idx].Topology = cloneNetworkTopology(t.Topology)
			}
			merged[idx].ConfiguredNames = merged[idx].ConfiguredNames || t.ConfiguredNames
			if t.Binding != nil {
				binding := maps.Clone(t.Binding)
				maps.Copy(binding, merged[idx].Binding)
				merged[idx].Binding = binding
			}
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
