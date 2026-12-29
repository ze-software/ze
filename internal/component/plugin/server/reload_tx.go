// Design: docs/architecture/config/transaction-protocol.md -- reload to TxCoordinator wiring
// Related: reload.go -- hub flow (lock, diff, auto-load/stop, commit)
// Related: reload_further_roots.go -- the further roots a decomposer plans from
// Related: config_tx_bridge.go -- engine-side RPC bridge for per-plugin verify/apply events
// Related: engine_event_gateway.go -- gateway the orchestrator publishes on

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type reloadAcceptanceKey struct{}

// A completion targets the process AND connection that applied the transaction.
type reloadParticipant struct {
	proc *process.Process
	conn *ipc.PluginConn
}

func (p reloadParticipant) current(s *Server) bool {
	pm := s.procManager.Load()
	return p.proc != nil && p.conn != nil && pm != nil &&
		pm.Get(p.proc.Name()) == p.proc && p.proc.Conn() == p.conn
}

type reloadOperationBatch struct {
	txID       string
	operations []transaction.ConfigOperation
	// inputs holds the IDs of the operations the caller of the transaction passed in. A
	// decomposer answered every other one.
	inputs       map[string]bool
	participants map[string]reloadParticipant
	completed    bool
	err          error
	undoDone     bool
	undoErr      error
}

const reloadCompletionBudget = 90 * time.Second

// reloadAcceptance belongs to one whole reload, including its compensation.
// Ownership is per participant: a transaction changing another root must still
// accept the unchanged participants' pending configuration.
type reloadAcceptance struct {
	started        time.Time // when the scope opened (coverRefusedReloads)
	schema         *yang.Resolved
	schemaErr      error
	mu             sync.Mutex
	completionGate chan struct{}
	server         *Server
	lifetime       context.Context
	transactions   map[string]string
	finished       bool
	done           chan struct{}
	compensation   *reloadCompensation
	previous       *reloadAcceptance
	claimed        bool
	// entered records that a transaction of this scope held the lock
	// (txLock.setCancel). A scope that never entered owns no compensation,
	// no removal and no place in the owner chain, so its abort has nothing
	// to wait for.
	entered         bool
	accepted        bool
	settled         bool
	completeOnce    sync.Once
	batches         []*reloadOperationBatch
	finishDone      chan struct{}
	finishErr       error
	prepared        []configPrepared
	filterRestore   *serverFilterRestore
	managementUndo  func(context.Context) error
	preTeardownUndo func(context.Context) error
	// retired holds the processes that the restoration of this scope stopped.
	retired map[*process.Process]bool
	// told holds those that heard of the rejection before they stopped.
	told map[*process.Process]bool
}

func (a *reloadAcceptance) setManagementUndo(fn func(context.Context) error) {
	if a == nil {
		return
	}
	if fn == nil {
		return
	}
	a.mu.Lock()
	a.managementUndo = fn
	a.mu.Unlock()
}

func (a *reloadAcceptance) runManagementUndo(ctx context.Context) error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	fn := a.managementUndo
	a.managementUndo = nil
	a.mu.Unlock()
	// refuse-by-default: guards compensateReload -- an unset management undo slot means no management hook ran or its undo already ran
	if fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = a.lifetime
	}
	if ctx == nil {
		ctx = context.Background()
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), reloadCompletionBudget)
	defer cancel()
	return fn(bounded)
}

func (a *reloadAcceptance) setPreTeardownUndo(fn func(context.Context) error) {
	if a == nil {
		return
	}
	if fn == nil {
		return
	}
	a.mu.Lock()
	a.preTeardownUndo = fn
	a.mu.Unlock()
}

func (a *reloadAcceptance) runPreTeardownUndo(ctx context.Context) error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	fn := a.preTeardownUndo
	a.preTeardownUndo = nil
	a.mu.Unlock()
	// refuse-by-default: guards compensateReload -- an unset pre-teardown undo slot means no pre-teardown hook ran or its undo already ran
	if fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = a.lifetime
	}
	if ctx == nil {
		ctx = context.Background()
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), reloadCompletionBudget)
	defer cancel()
	return fn(bounded)
}

// RunPendingPreTeardownUndo executes and clears any recorded pre-teardown
// undo closure attached to ctx's reload acceptance scope. Safe to call multiple
// times; runs at most once.
func (s *Server) RunPendingPreTeardownUndo(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return nil
	}
	if pending.server != s {
		return nil
	}
	return pending.runPreTeardownUndo(ctx)
}

// RunPendingManagementUndo executes and clears any recorded management-plane
// undo closure attached to ctx's reload acceptance scope. Safe to call multiple
// times; runs at most once.
func (s *Server) RunPendingManagementUndo(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return nil
	}
	if pending.server != s {
		return nil
	}
	return pending.runManagementUndo(ctx)
}

// DeferReloadAcceptance keeps irreversible plugin cleanup pending across the
// hub's subsystem, listener and candidate-publication steps. The caller MUST
// invoke the returned function with true only after every fallible step succeeds,
// and MUST defer a false invocation to discard an abandoned reload. Nested calls
// share the outer scope and cannot accept it.
func (s *Server) DeferReloadAcceptance(ctx context.Context) (context.Context, func(bool) error) {
	if pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance); pending != nil && pending.server == s {
		return ctx, func(bool) error { return nil }
	}
	schema, err := yang.DefaultLoader()
	return s.newReloadAcceptance(ctx, schema, err)
}

// schemaForReload returns the generation held for the whole transaction.
// A standalone configure has no reload scope and captures its own generation.
func schemaForReload(ctx context.Context) (*yang.Resolved, error) {
	if pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance); pending != nil {
		return pending.schema, pending.schemaErr
	}
	return yang.DefaultLoader()
}

func (s *Server) newReloadAcceptance(ctx context.Context, schema *yang.Resolved, schemaErr error) (context.Context, func(bool) error) {
	lifetime := s.Context()
	if lifetime == nil {
		// A server used without Start has no processes; its caller owns lifetime.
		lifetime = context.WithoutCancel(ctx)
	}
	pending := &reloadAcceptance{
		started: time.Now(),
		schema:  schema, schemaErr: schemaErr,
		server: s, lifetime: lifetime, done: make(chan struct{}),
		completionGate: make(chan struct{}, 1),
	}
	return context.WithValue(ctx, reloadAcceptanceKey{}, pending), pending.finish
}

func (a *reloadAcceptance) complete(accepted bool) {
	a.completeOnce.Do(func() {
		a.server.finishRemovalScope(a, accepted)
		close(a.done)
	})
}

func (a *reloadAcceptance) finish(accepted bool) error {
	return a.finishWithLock(accepted, true)
}

// Restoration already owns transaction exclusion.
func (a *reloadAcceptance) finishWithLock(accepted, acquire bool) (result error) {
	ctx, cancel := context.WithTimeout(a.lifetime, reloadCompletionBudget)
	defer cancel()
	a.mu.Lock()
	if a.finished {
		done := a.finishDone
		published := a.accepted
		a.mu.Unlock()
		select {
		case <-done:
			return a.finishErr
		default:
		}
		select {
		case <-done:
			return a.finishErr
		case <-ctx.Done():
			if published {
				return fmt.Errorf("candidate is active; waiting for config finalization receipt: %w", ctx.Err())
			}
			return fmt.Errorf("waiting for reload abort receipt: %w", ctx.Err())
		}
	}
	a.finished = true
	a.finishDone = make(chan struct{})
	a.accepted = accepted
	if accepted {
		a.managementUndo = nil
		a.preTeardownUndo = nil
	}
	transactions := a.transactions
	claimed, previous, entered := a.claimed, a.previous, a.entered
	a.mu.Unlock()
	defer func() {
		// Native selection follows publication even when plugin finalization
		// fails. Rejection releases preparation even when compensation failed.
		if !accepted && result != nil {
			ctx = context.WithValue(ctx, configRestorationIncompleteKey{}, true)
		}
		result = errors.Join(result, a.completeConfigPreparations(ctx, accepted))
		if accepted && result != nil {
			result = fmt.Errorf("candidate is active but config finalization failed: %w; inspect ze show errors and restart the daemon after repairing the named owner", result)
		}
		a.mu.Lock()
		if a.filterRestore != nil {
			a.filterRestore.transactionActive.Store(false)
		}
		a.finishErr = result
		close(a.finishDone)
		a.mu.Unlock()
	}()
	if !accepted && !entered {
		// The scope never entered the lock itself: a reload refused before it
		// took the lock (ErrReloadInProgress) or failed before it ran, or a
		// restoring scope running under its parent's lock. It owns no claim
		// and no removal. Waiting for the lock here would block the caller
		// behind another transaction it never joined, so a queued SIGHUP
		// could not see shutdown begin until that holder ended.
		a.complete(false)
		return nil
	}
	ctx = context.WithValue(ctx, reloadAcceptanceKey{}, a)
	if acquire && !accepted {
		if err := a.server.reload.acquire(ctx); err != nil {
			return err
		}
		defer a.server.reload.release()
	}
	if !accepted {
		if claimed {
			result = a.server.compensateReload(ctx)
		} else {
			result = errors.Join(a.runManagementUndo(ctx), a.runPreTeardownUndo(ctx))
		}
		if result == nil && !a.server.reloadScopePendingBehind(a) {
			a.complete(false)
		}
		return result
	}
	// Publication is irreversible. Even a failed receipt cannot select abort.
	// A restoring scope (acquire is false) puts the earlier configuration back. That is
	// the end of a refused commit, not a commit that works.
	if acquire {
		coverRefusedReloads(a.started)
	}
	result = a.completeBatches(ctx, true)
	for prior := previous; prior != nil; {
		prior.mu.Lock()
		next := prior.previous
		rejected := prior.finished && !prior.accepted
		prior.mu.Unlock()
		result = errors.Join(result, prior.completeBatches(ctx, true))
		// This accepted tree was built on prior's, so what prior started
		// while the running state held it down is kept, whether prior was
		// rejected before this acceptance or is rejected after it: its
		// held-down record ends here as accepted. It only drops the record
		// under removalMu, which is why this branch needs no txLock.
		a.server.restoreHeldDown(prior, true)
		if rejected {
			prior.complete(false)
		}
		prior = next
	}
	// Preserve the accepted notification for existing accounting consumers.
	// It is not the receipt: declared completion owners answered above.
	published := make(map[string]bool, len(transactions))
	for _, txID := range transactions {
		if published[txID] {
			continue
		}
		published[txID] = true
		payload, err := json.Marshal(transaction.CommittedEvent{TransactionID: txID})
		if err == nil {
			_, err = a.server.EmitEngineEventContext(ctx, txevents.Namespace, txevents.EventAccepted, string(payload))
		}
		result = errors.Join(result, err)
	}
	a.mu.Lock()
	a.previous, a.compensation, a.transactions = nil, nil, nil
	a.batches = nil
	a.mu.Unlock()
	a.complete(true)
	a.mu.Lock()
	a.settled = true
	a.mu.Unlock()
	a.server.reload.advanceAppliedGen()
	return result
}

// completeBatches serializes receipts for this scope, not the transaction lock:
// accepting an older scope MUST remain possible during a newer tentative apply.
func (a *reloadAcceptance) completeBatches(ctx context.Context, accepted bool) error {
	if err := a.acquireCompletion(ctx); err != nil {
		return err
	}
	defer func() { <-a.completionGate }()
	var result error
	for _, batch := range a.operationBatches() {
		if !batch.completed {
			batch.err = errors.Join(batch.err, a.server.sendTransactionReceipt(ctx, batch, accepted, a.removedParticipant))
			batch.completed = true
		}
		result = errors.Join(result, batch.err)
	}
	return result
}

// sendTransactionReceipt sends batch's transaction receipt, config-complete
// with accepted, to every participant registered for completion, and waits for
// each acknowledgement under ctx. removed, when not nil, names a participant
// whose planned removal already released its resources.
func (s *Server) sendTransactionReceipt(ctx context.Context, batch *reloadOperationBatch, accepted bool, removed func(reloadParticipant) bool) error {
	var result error
	deadline, _ := ctx.Deadline()
	for _, name := range slices.Sorted(maps.Keys(batch.participants)) {
		participant := batch.participants[name]
		reg := participant.proc.Registration()
		if reg == nil {
			continue
		}
		if !reg.ConfigCompletion {
			continue
		}
		if removed != nil && removed(participant) {
			continue // Normal removal already released this lifetime's resources.
		}
		err := fmt.Errorf("captured process lifetime ended")
		if participant.current(s) {
			err = participant.conn.SendConfigComplete(ctx, &rpc.ConfigCompleteInput{
				TransactionID: batch.txID, Accepted: accepted, DeadlineMS: deadline.UnixMilli(),
			})
			if err == nil && !participant.current(s) {
				err = fmt.Errorf("captured process lifetime ended")
			}
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("owner %s transaction %s: %w", name, batch.txID, err))
		}
	}
	return result
}

// completeRolledBack sends a transaction the orchestrator rolled back its
// rejection receipt. Execute returns only after the whole rollback, the
// operation undo and then the section-owned restore (afterRollback), so a
// participant that holds state across the transaction, such as a paused BGP
// session, resumes only once every participant runs its previous config again.
func (s *Server) completeRolledBack(ctx context.Context, batch *reloadOperationBatch) error {
	var removed func(reloadParticipant) bool
	if pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance); pending != nil {
		removed = pending.removedParticipant
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), reloadCompletionBudget)
	defer cancel()
	return s.sendTransactionReceipt(bounded, batch, false, removed)
}

func (a *reloadAcceptance) operationBatches() []*reloadOperationBatch {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.batches
}

func (a *reloadAcceptance) acquireCompletion(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case a.completionGate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A planned, acknowledged removal uses normal process teardown and restoration,
// not a journal callback into a successor. Unexpected owner loss is still fatal.
func (a *reloadAcceptance) removedParticipant(participant reloadParticipant) bool {
	a.mu.Lock()
	retired := a.retired[participant.proc]
	a.mu.Unlock()
	if retired {
		return true
	}
	return a.server.removals.isRemovedForScope(participant.proc, a)
}

// rejectBeforeStop sends the rejection of the transactions of this scope to the plugins in names,
// which the restoration is about to stop. Some state goes back only at that receipt, such as a
// route that went with an address, and a stopped plugin cannot hear it. The other participants
// wait for the end of the whole restoration (completeRolledBack).
//
// A plugin that does not answer is a warning. It stops anyway, and the earlier config MUST come
// back.
func (a *reloadAcceptance) rejectBeforeStop(names map[string]bool) {
	ctx, cancel := context.WithTimeout(a.lifetime, reloadCompletionBudget)
	defer cancel()
	stays := func(participant reloadParticipant) bool {
		if !names[participant.proc.Name()] {
			return true
		}
		if !participant.current(a.server) {
			return true // It stopped before.
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.told[participant.proc]
	}
	told := make(map[*process.Process]bool)
	var result error
	for _, batch := range a.operationBatches() {
		if batch.completed {
			continue
		}
		for _, participant := range batch.participants {
			if !stays(participant) {
				told[participant.proc] = true
			}
		}
		result = errors.Join(result, a.server.sendTransactionReceipt(ctx, batch, false, stays))
	}
	if result != nil {
		logger().Warn("a plugin that the refused commit started did not answer that the commit is refused, so it can leave a part of its state behind",
			"error", result, "fix", "compare the running state with the config, for example with ze show interface",
			"code", CodeDoctorConfigReloadRefused)
		report.RaiseErrorFix(serverEventSource, CodeDoctorConfigReloadRefused, reloadLeftoverSubject,
			report.FitMessage("a plugin that the refused commit started did not answer that the commit is refused, so it can leave a part of its state behind: "+result.Error()),
			reloadRefusalFix(result))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.told == nil {
		a.told = make(map[*process.Process]bool)
	}
	maps.Copy(a.told, told)
}

// retire records the processes that a restoration stopped, because the config it returns to
// has nothing for them. Such a stop is final and leaves no entry in Server.removals, and the
// process owes no receipt for a transaction it took part in.
func (a *reloadAcceptance) retire(stopped []*process.Process) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.retired == nil {
		a.retired = make(map[*process.Process]bool, len(stopped))
	}
	for _, proc := range stopped {
		a.retired[proc] = true
	}
}

// AbortReload restores the original transaction while the outer caller still
// owns the scope. The caller MUST restore external prerequisites (such as PKI)
// first. It MUST NOT reconstruct the old tree as a new operation transaction.
func (s *Server) AbortReload(ctx context.Context) error {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return fmt.Errorf("reload abort requires its original acceptance scope")
	}
	if pending.server != s {
		return fmt.Errorf("reload abort belongs to another server")
	}
	rollbackCtx, cancel := context.WithTimeout(pending.lifetime, reloadCompletionBudget)
	defer cancel()
	rollbackCtx = context.WithValue(rollbackCtx, reloadAcceptanceKey{}, pending)
	if err := s.reload.acquire(rollbackCtx); err != nil {
		return err
	}
	defer s.reload.release()
	return s.compensateReload(rollbackCtx)
}

// The transaction lock MUST be held while seeding a scope. Clone the ownership
// map so overlapping outer completions retain their own configuration snapshot.
func (s *Server) seedReloadTransactions(ctx context.Context) {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return
	}
	transactions := s.reload.configTransactionsClone()
	pm := s.procManager.Load()
	for name := range transactions {
		if pm == nil || pm.Get(name) == nil {
			delete(transactions, name)
		}
	}
	pending.mu.Lock()
	if !pending.finished {
		pending.transactions = transactions
	}
	pending.mu.Unlock()
}

func recordReloadTransaction(ctx context.Context, txID string, affected []affectedPlugin, inputOperations []transaction.ConfigOperation) {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if pending.finished {
		return
	}
	if pending.transactions == nil {
		pending.transactions = make(map[string]string, len(affected))
	}
	for _, participant := range affected {
		// Decomposers also join to inspect changes to other roots. Their
		// unchanged config sections keep the preceding acceptance owner.
		if len(participant.sections) > 0 {
			pending.transactions[participant.proc.Name()] = txID
		}
	}
	for i := range inputOperations {
		pending.transactions[inputOperations[i].Owner] = txID
	}
}

func reloadTransactionIDs(ctx context.Context) map[string]string {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return nil
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()
	// The next inner reload clones before changing ownership. The returned
	// map remains immutable for this reactor-tree snapshot.
	return pending.transactions
}

// completeShutdown sends a transaction Stop stood down its rejection receipt.
// The orchestrator skips the rollback for shutdown, so an operation that
// applied stays applied; the receipt still ends every state a completion
// owner holds across the transaction, such as a paused BGP session, which
// would otherwise wait for its hold or the session's end. The send is bounded
// by txShutdownGrace, the wait Stop gives the transaction to unwind, so
// shutdown is never held longer by it.
func (s *Server) completeShutdown(ctx context.Context, batch *reloadOperationBatch) error {
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), txShutdownGrace)
	defer cancel()
	return s.sendTransactionReceipt(bounded, batch, false, nil)
}

// runTxCoordinator runs the transaction orchestrator for a reload once the
// caller has computed the affected plugins and the raw diff. It builds
// participants from the affected plugin registrations, converts the diff
// into per-root DiffSection slices Participant.FilterDiffs walks,
// starts an RPC bridge so the stream-based orchestrator can reach the
// plugin SDK callbacks that still speak RPC, and blocks on
// TxCoordinator.Execute.
//
// Returns nil on commit. Returns a non-nil error on abort (verify failed),
// rollback (apply failed), or gateway misconfiguration. A rolled-back
// transaction also sends its completion owners config-complete(false), after
// the whole rollback (completeRolledBack), and one Stop stood down sends
// them config-complete(false) too, bounded (completeShutdown). Callers use the
// returned error verbatim as the reload error so operators see the same
// message they did on the legacy RPC loop.
func (s *Server) runTxCoordinator(ctx context.Context, affected []affectedPlugin, diff *config.ConfigDiff, runningTree, candidateTree map[string]any, inputOperations ...transaction.ConfigOperation) error {
	return s.runTxCoordinatorWithDeferred(ctx, affected, nil, diff, runningTree, candidateTree, inputOperations...)
}

func (s *Server) runTxCoordinatorWithDeferred(ctx context.Context, affected []affectedPlugin, deferredRoutingNames []string, diff *config.ConfigDiff, runningTree, candidateTree map[string]any, inputOperations ...transaction.ConfigOperation) error {
	restore := restoreReloadFrom(ctx)
	var deferredProcs []*process.Process
	if len(deferredRoutingNames) > 0 {
		if pm := s.procManager.Load(); pm != nil {
			seen := make(map[string]bool, len(affected)+len(deferredRoutingNames))
			for _, ap := range affected {
				seen[ap.proc.Name()] = true
			}
			for _, name := range deferredRoutingNames {
				// A plugin that applies sections or operations gets no
				// activation hook, and the caller reads a commit as proof that
				// every deferred name was activated, so an overlap is refused.
				if seen[name] {
					return fmt.Errorf("plugin %q waits for routing activation and also applies this change, so it would never be activated", name)
				}
				proc := pm.Get(name)
				if proc == nil {
					continue
				}
				reg := proc.Registration()
				if reg == nil {
					continue
				}
				if !reg.DeferRoutingActivate {
					continue
				}
				seen[name] = true
				deferredProcs = append(deferredProcs, proc)
			}
		}
	}
	if len(affected) == 0 && len(deferredProcs) == 0 {
		if len(inputOperations) > 0 {
			return fmt.Errorf("configuration input operation %s has no running owner %q", inputOperations[0].ID, inputOperations[0].Owner)
		}
		return nil
	}

	participants, diffs, verifySections, err := buildTxInputsWithDeferred(affected, deferredProcs, diff, runningTree, candidateTree)
	if err != nil {
		return fmt.Errorf("build transaction inputs: %w", err)
	}
	if restore != nil {
		for i := range participants {
			participant := &participants[i]
			root := restore.plan.OwnerRoots[participant.Name]
			if root == "" {
				continue
			}
			// The owner verifies the staged root through its named operation.
			// Other roots and read recipients keep the ordinary verify path.
			maps.DeleteFunc(participant.Projected, func(key rpc.SectionKey, _ transaction.DiffSection) bool { return root == key.Root })
			participant.ConfigRoots = slices.DeleteFunc(participant.ConfigRoots, func(candidate string) bool { return root == candidate })
			participant.WantsConfig = slices.DeleteFunc(participant.WantsConfig, func(candidate string) bool { return root == candidate })
			verifySections[participant.Name] = slices.DeleteFunc(verifySections[participant.Name], func(section rpc.ConfigSection) bool { return root == section.Root })
		}
	}

	gateway := newConfigEventGatewayWithContext(s, ctx)
	bridgeNames := make([]string, 0, len(affected))
	for _, ap := range affected {
		bridgeNames = append(bridgeNames, ap.proc.Name())
	}
	bridge := newConfigTxBridge(s, gateway, bridgeNames, verifySections)
	// The bridge's final capability check waits for exactly the verifiers
	// runVerify sends to, not operation-only or deferred-activate participants.
	deferredHookSet := make(map[string]bool, len(deferredProcs))
	for _, proc := range deferredProcs {
		deferredHookSet[proc.Name()] = true
	}
	bridge.capabilities.verifiers = make(map[string]bool, len(affected))
	for _, participant := range participants {
		if deferredHookSet[participant.Name] {
			continue
		}
		if len(participant.FilterDiffs(diffs)) > 0 {
			bridge.capabilities.verifiers[participant.Name] = false
		}
	}
	for _, participant := range affected {
		bridge.participants[participant.proc.Name()] = reloadParticipant{
			proc: participant.proc, conn: participant.proc.Conn(),
		}
	}
	if err := bridge.Subscribe(ctx); err != nil {
		return fmt.Errorf("config tx bridge subscribe: %w", err)
	}
	defer bridge.Close()

	coordinator, err := transaction.NewTxCoordinator(gateway, participants, s.restartPluginFn())
	if err != nil {
		return fmt.Errorf("create transaction coordinator: %w", err)
	}
	coordinator.SetClock(s.clock())
	coordinator.SetRoutingStagger(s.RoutingStagger())
	if origin := verifyOriginFrom(ctx); origin != nil {
		coordinator.SetVerifyOrigin(origin)
	}
	if preHook := preTeardownHookFrom(ctx); preHook != nil {
		coordinator.SetPreTeardownHook(preHook)
	}
	if mgmtHook := managementApplyHookFrom(ctx); mgmtHook != nil {
		coordinator.SetManagementApplyHook(mgmtHook)
	}
	if len(deferredProcs) > 0 {
		hooks := make(map[string]transaction.RoutingActivateInstanceHook, len(deferredProcs))
		for _, proc := range deferredProcs {
			hooks[proc.Name()] = s.routingActivateInstanceHook(proc)
		}
		coordinator.SetRoutingActivateInstanceHooks(hooks)
	}
	coordinator.SetOperationPlanner(operationPlannerFromTrees(gateway, runningTree, candidateTree, participants, inputOperations...))
	if restore != nil {
		release, err := s.openFilterRestoreView(ctx, coordinator.TransactionID(), bridge.participants, restore.plan.Lookup, restore.plan.KeysPage)
		if err != nil {
			return err
		}
		defer release()
		coordinator.SetOperationCutover(func(ctx context.Context) (context.Context, error) {
			return s.restoreCutover(restore, ctx)
		})
	}

	// A fileless reactor needs the whole candidate to resolve a named
	// operation. The owner borrows it for this execution, including verify.
	if owner, ok := s.Reactor().(interface {
		BindConfigTransaction(string, map[string]any) func()
	}); ok {
		if release := owner.BindConfigTransaction(coordinator.TransactionID(), candidateTree); release != nil {
			defer release()
		}
	}
	result := coordinator.Execute(ctx, diffs)
	if trace := reloadTraceFrom(ctx); trace != nil {
		steps := make([]ReloadPluginStep, len(result.PluginSteps))
		for i, step := range result.PluginSteps {
			steps[i] = ReloadPluginStep{
				Plugin:     step.Plugin,
				VerifyMS:   step.VerifyMS,
				ApplyMS:    step.ApplyMS,
				RollbackMS: step.RollbackMS,
				Status:     step.Status,
				Error:      step.Error,
			}
		}
		trace.recordTx(result.State, steps)
	}
	var restoreErr error
	if result.State != transaction.StateCommitted {
		// A rolled-back or aborted transaction leaves no capability
		// declaration its verify answers carried: an OPEN built from here on
		// carries what the running configuration declares. Restore failure
		// must not skip completion receipts: owners that paused state across
		// the transaction still owe config-complete(false).
		if err := bridge.restoreCapabilities(); err != nil {
			s.capabilityRestore.failed(err)
			restoreErr = &transaction.IncompleteRollbackError{Cause: err}
		}
	}
	if result.State == transaction.StateRolledBack {
		batch := &reloadOperationBatch{txID: coordinator.TransactionID(), participants: bridge.participants}
		receiptErr := s.completeRolledBack(ctx, batch)
		if receiptErr != nil {
			receiptErr = &transaction.IncompleteRollbackError{Cause: receiptErr}
		}
		return opererr.Join(txResultToError(result), restoreErr, receiptErr)
	}
	if result.State == transaction.StateAborted {
		if errors.Is(result.Err, transaction.ErrShutdown) {
			batch := &reloadOperationBatch{txID: coordinator.TransactionID(), participants: bridge.participants}
			return opererr.Join(txResultToError(result), restoreErr, s.completeShutdown(ctx, batch))
		}
		if restore != nil {
			batch := &reloadOperationBatch{txID: coordinator.TransactionID(), participants: bridge.participants}
			return opererr.Join(txResultToError(result), restoreErr, s.completeRolledBack(ctx, batch))
		}
	}
	if result.State == transaction.StateCommitted {
		// The committed configuration's declarations are now the ones in
		// force, so an earlier failed restore no longer stands.
		s.capabilityRestore.clear()
		recordReloadTransaction(ctx, coordinator.TransactionID(), affected, inputOperations)
		if pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance); pending != nil {
			pending.mu.Lock()
			pending.batches = append(pending.batches, &reloadOperationBatch{
				txID: coordinator.TransactionID(), operations: result.Operations, inputs: operationIDs(inputOperations),
				participants: bridge.participants,
			})
			if result.ManagementUndo != nil {
				pending.managementUndo = result.ManagementUndo
			}
			if result.PreTeardownUndo != nil {
				pending.preTeardownUndo = result.PreTeardownUndo
			}
			pending.mu.Unlock()
		}
	}
	return opererr.Join(txResultToError(result), restoreErr)
}

func operationIDs(operations []transaction.ConfigOperation) map[string]bool {
	ids := make(map[string]bool, len(operations))
	for i := range operations {
		ids[operations[i].ID] = true
	}
	return ids
}

// operationPlannerFromTrees installs the planner the orchestrator calls once
// per transaction. It decomposes the roots that have a diff, computes the
// addresses that plan takes off the host, and decomposes again with that set
// where there is one, so every binder answers for the addresses it holds.
//
// The first pass also asks a decomposer whose own root has no diff when a
// further root it named at registration changed. The sides of the further roots
// are read once, before either pass, so both passes plan from the same input
// and the disturbed set of the second equals that of the first.
//
// The second pass is what phase 2 of the requirement needs
// (docs/architecture/config/apply-ordering.md). A binder's stop is decided by
// what ANOTHER root does: an address that moves between interfaces changes the
// `interface` root and leaves the binder's own config identical. The core
// cannot know which addresses move until the roots that own them have
// decomposed, and the binders cannot answer until it does, so the two happen
// in that order.
//
// There is no second pass where no address moves, which is every commit that
// edits an MTU, a description or a service. A decomposer whose root has no
// diff, no disturbed address and no changed further root has nothing to answer
// for: its active and candidate subtrees are the same bytes.
func operationPlannerFromTrees(gateway transaction.EventGateway, runningTree, candidateTree map[string]any, participants []transaction.Participant, inputOperations ...transaction.ConfigOperation) transaction.OperationPlanner {
	return func(ctx context.Context, req transaction.OperationPlanRequest) ([]transaction.ConfigOperation, error) {
		diffSections := 0
		for _, sections := range req.Diffs {
			diffSections += len(sections)
		}
		decomposingDecls := 0
		for _, p := range participants {
			for _, decl := range p.ConfigOperations {
				if decl.Decompose {
					decomposingDecls++
				}
			}
		}
		// Size for two passes (changed roots + disturbed-address binders); sends
		// below are also non-blocking and done-gated so extra or late acks can
		// never stall the synchronous event emitter goroutine.
		bufSize := max(diffSections, len(participants), decomposingDecls, 1) * 2
		decomposeOKCh := make(chan transaction.ConfigOperationDecomposeAck, bufSize)
		decomposeFailedCh := make(chan transaction.ConfigOperationDecomposeAck, bufSize)
		done := make(chan struct{})
		var unsubs []func()
		if gateway != nil {
			unsubs = append(unsubs,
				gateway.SubscribeConfigEvent(transaction.EventOperationDecomposeOK, func(payload []byte) {
					var ack transaction.ConfigOperationDecomposeAck
					if err := json.Unmarshal(payload, &ack); err != nil {
						return
					}
					if ack.TransactionID != req.TransactionID {
						return
					}
					trySendDecomposeAck(done, decomposeOKCh, ack, req.TransactionID, transaction.EventOperationDecomposeOK)
				}),
				gateway.SubscribeConfigEvent(transaction.EventOperationDecomposeFailed, func(payload []byte) {
					var ack transaction.ConfigOperationDecomposeAck
					if err := json.Unmarshal(payload, &ack); err != nil {
						return
					}
					if ack.TransactionID != req.TransactionID {
						return
					}
					trySendDecomposeAck(done, decomposeFailedCh, ack, req.TransactionID, transaction.EventOperationDecomposeFailed)
				}),
			)
			defer closeUnsubs(unsubs)
		}
		defer close(done)

		schema, err := schemaForReload(ctx)
		if err != nil {
			return nil, err
		}
		further, err := readFurtherRoots(runningTree, candidateTree)
		if err != nil {
			return nil, err
		}
		plan := &operationPlan{
			further:       further,
			schema:        schema,
			gateway:       gateway,
			txID:          req.TransactionID,
			runningTree:   runningTree,
			candidateTree: candidateTree,
			participants:  participants,
			diffs:         req.Diffs,
			okCh:          decomposeOKCh,
			failedCh:      decomposeFailedCh,
			budget:        decomposeBudget,
		}

		askedRoots := append(sortedDiffRoots(req.Diffs, participants), readersOfChangedRoots(further)...)
		slices.Sort(askedRoots)
		askedRoots = slices.Compact(askedRoots)
		operations, err := plan.decomposeRoots(ctx, askedRoots, nil)
		if err != nil {
			return nil, err
		}
		disturbedByInstance := transaction.DisturbedAddressesByInstance(operations)
		if len(disturbedByInstance) > 0 {
			operations, err = plan.decomposeRoots(ctx, bindingRoots(askedRoots, participants), disturbedByInstance)
			if err != nil {
				return nil, err
			}
			if err := checkDisturbanceSettled(disturbedByInstance, operations); err != nil {
				return nil, err
			}
		}
		operations, activations := plan.splitActivateOnly(operations)
		operations = append(operations, inputOperations...)
		if err := validateOperationDeclarations(participants, operations); err != nil {
			return nil, err
		}
		removedInstances, err := networkinstance.RemovedOrTableChangedInstances(
			config.PluginConfigMap(runningTree),
			config.PluginConfigMap(candidateTree),
		)
		if err != nil {
			return nil, fmt.Errorf("detect removed network instances: %w", err)
		}
		retireOps, err := buildPreTeardownRetireOps(participants, removedInstances)
		if err != nil {
			return nil, err
		}
		var earlyRetireOps, lateRetireOps []transaction.ConfigOperation
		for i := range retireOps {
			// Retire redistribute consumers before BGP removes VRF peers in phaseStopBinder
			// so downstream route withdrawals do not fire against disappearing VRF peers.
			if retireOps[i].Owner == "redistribute-orchestrator" {
				earlyRetireOps = append(earlyRetireOps, retireOps[i])
			} else {
				lateRetireOps = append(lateRetireOps, retireOps[i])
			}
		}
		if len(earlyRetireOps) > 0 {
			operations = append(earlyRetireOps, operations...)
		}
		operations = append(operations, activations...)
		return append(operations, lateRetireOps...), nil
	}
}

func buildPreTeardownRetireOps(participants []transaction.Participant, removed []networkinstance.Instance) ([]transaction.ConfigOperation, error) {
	if len(removed) == 0 {
		return nil, nil
	}
	var ops []transaction.ConfigOperation
	for _, p := range participants {
		if p.ActivateOnly {
			continue
		}
		var retireRoots []string
		seenRoot := make(map[string]struct{})
		for _, decl := range p.ConfigOperations {
			if decl.Decompose {
				continue
			}
			if !slices.Contains(decl.Operations, transaction.OperationSectionRetire) {
				continue
			}
			if _, ok := seenRoot[decl.Root]; ok {
				continue
			}
			seenRoot[decl.Root] = struct{}{}
			retireRoots = append(retireRoots, decl.Root)
		}
		if len(retireRoots) == 0 {
			continue
		}
		sections := make([]rpc.ConfigDiffSection, 0, len(removed)*len(retireRoots))
		for _, root := range retireRoots {
			for _, inst := range removed {
				sections = append(sections, rpc.ConfigDiffSection{
					Root:            root,
					NetworkInstance: inst.Name,
					Table:           inst.TableID,
					Interfaces:      slices.Clone(inst.Interfaces),
					Removed:         "{}",
				})
			}
		}
		op, err := transaction.SectionRetireNode(p.Name, retireRoots[0], sections)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

// decomposeBudget bounds one answer of a plugin that plans its own operations. It
// is what a verify gets when no plugin declares a budget: planning reads two
// configs and changes nothing.
const decomposeBudget = 30 * time.Second

// operationPlan holds what every decompose call in one transaction shares, so
// the call itself carries only what changes between roots.
type operationPlan struct {
	further       map[string]furtherRoots
	schema        *yang.Resolved
	gateway       transaction.EventGateway
	txID          string
	runningTree   map[string]any
	candidateTree map[string]any
	participants  []transaction.Participant
	diffs         map[string][]transaction.DiffSection
	okCh          <-chan transaction.ConfigOperationDecomposeAck
	failedCh      <-chan transaction.ConfigOperationDecomposeAck
	// budget bounds each answer of a plugin. The transaction lock is held meanwhile.
	budget time.Duration
}

// operationPlace is one place of a declared root: the root itself, or the block
// of one network instance when the root crosses the list of instances. active
// and candidate hold that place in each configuration, with "{}" as the data of
// a configuration that does not have it.
type operationPlace struct {
	entry             *config.RootEntry
	active, candidate rpc.ConfigSection
}

// places lists the places of root in the running and the candidate
// configuration, by instance name. Each configuration is read alone, because
// the key that a tree stores an instance under can differ between them.
func (p *operationPlan) places(root string) ([]*operationPlace, error) {
	byInstance := make(map[string]*operationPlace)
	read := func(tree map[string]any, side func(*operationPlace) *rpc.ConfigSection) error {
		entries, err := config.DeclaredRootEntries(nil, tree, []string{root})
		if err != nil {
			return err
		}
		for i := range entries {
			entry := &entries[i]
			place := byInstance[entry.NetworkInstance]
			if place == nil {
				absent := rpc.ConfigSection{Root: root, NetworkInstance: entry.NetworkInstance, Data: "{}"}
				place = &operationPlace{active: absent, candidate: absent}
				byInstance[entry.NetworkInstance] = place
			}
			place.entry = entry
			section := side(place)
			section.Table = entry.Table
			section.Interfaces = entry.Interfaces
			if section.Data, err = marshalOperationRoot(tree, entry.Path); err != nil {
				return err
			}
		}
		return nil
	}
	// The candidate is last, so entry has its table and interfaces when both
	// configurations have the place.
	if err := read(p.runningTree, func(place *operationPlace) *rpc.ConfigSection { return &place.active }); err != nil {
		return nil, err
	}
	if err := read(p.candidateTree, func(place *operationPlace) *rpc.ConfigSection { return &place.candidate }); err != nil {
		return nil, err
	}
	places := make([]*operationPlace, 0, len(byInstance))
	for _, name := range slices.Sorted(maps.Keys(byInstance)) {
		places = append(places, byInstance[name])
	}
	return places, nil
}

// diffs returns the sections of this place, or one empty section for a place
// with no change of its own that is asked all the same: a binder answers for a
// disturbed address, and a decomposer for a further root that changed.
func (l *operationPlace) diffs(sections []transaction.DiffSection, asked bool) []transaction.DiffSection {
	var own []transaction.DiffSection
	for i := range sections {
		if sections[i].NetworkInstance == l.entry.NetworkInstance {
			own = append(own, sections[i])
		}
	}
	if len(own) == 0 && asked {
		own = append(own, transaction.DiffSection{
			Root: l.entry.Root, NetworkInstance: l.entry.NetworkInstance,
			Table: l.entry.Table, Interfaces: l.entry.Interfaces,
		})
	}
	return own
}

// sign puts the network instance of this place on the operations that answer
// for it, so the coverage check and an undo find the section they apply. It
// refuses an answer that names another instance, which was not asked.
func (l *operationPlace) sign(ops []transaction.ConfigOperation) ([]transaction.ConfigOperation, error) {
	signed := slices.Clone(ops)
	for i := range signed {
		op := &signed[i]
		if op.Root != l.entry.Root {
			continue
		}
		if op.NetworkInstance == "" {
			op.NetworkInstance = l.entry.NetworkInstance
		}
		if op.NetworkInstance != l.entry.NetworkInstance {
			return nil, fmt.Errorf("plugin %s answered operation %s for network instance %q, and ze asked it about %s",
				op.Owner, op.ID, op.NetworkInstance, placeName(l.entry.Key()))
		}
	}
	return signed, nil
}

// placeName names a section for the operator.
func placeName(key rpc.SectionKey) string {
	if key.NetworkInstance == "" {
		return key.Root
	}
	return key.Root + " in network instance " + key.NetworkInstance
}

// decomposeRoots orders the requests by root, and by network instance for a
// root that crosses the list of instances. A projected change belongs to
// one endpoint, even if other endpoints also decompose the same root.
//
// Only a registered in-process decomposer can name further roots, so it alone
// gets their sides and is asked for a change of one. The decompose message to a
// plugin that declares its own decomposition carries its own root.
func (p *operationPlan) decomposeRoots(ctx context.Context, roots []string, disturbedByInstance map[string][]string) ([]transaction.ConfigOperation, error) {
	retained, _ := ctx.Value(retainedOperationRootsKey{}).(map[rpc.SectionKey]bool)
	var operations []transaction.ConfigOperation
	for _, root := range roots {
		places, err := p.places(root)
		if err != nil {
			return nil, err
		}
		for _, place := range places {
			if retained[place.entry.Key()] {
				continue
			}
			ops, err := p.decomposePlace(ctx, place, disturbedByInstance)
			if err != nil {
				return nil, err
			}
			operations = append(operations, ops...)
		}
	}
	return operations, nil
}

// canonicalDisturbedInstance normalizes the default instance spelling ("" or
// "default") to "" so per-instance disturbed-address lookups match
// transaction.DisturbedAddressesByInstance.
func canonicalDisturbedInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// decomposePlace asks each decomposer of the root for the operations of one
// place, passing only the disturbed addresses belonging to that place's
// network instance.
func (p *operationPlan) decomposePlace(ctx context.Context, place *operationPlace, disturbedByInstance map[string][]string) ([]transaction.ConfigOperation, error) {
	root := place.entry.Root
	disturbed := disturbedByInstance[canonicalDisturbedInstance(place.entry.NetworkInstance)]
	req := transaction.DecomposeRequest{
		TransactionID:      p.txID,
		Root:               root,
		NetworkInstance:    place.entry.NetworkInstance,
		ActiveRoot:         place.active.Data,
		CandidateRoot:      place.candidate.Data,
		DisturbedAddresses: disturbed,
		Origin:             transaction.ReloadOriginFrom(ctx),
	}
	var operations []transaction.ConfigOperation
	answer := func(ops []transaction.ConfigOperation, err error) error {
		if err != nil {
			return err
		}
		signed, err := place.sign(ops)
		if err != nil {
			return err
		}
		operations = append(operations, signed...)
		return nil
	}
	decomposer, registered := transaction.OperationDecomposerFor(root)
	if registered {
		further := p.further[root]
		req.Further = further.sides
		asked := len(disturbed) > 0 || further.changed
		for _, diff := range place.diffs(p.diffs[root], asked) {
			req.Diff = diff
			if err := answer(decomposer(ctx, req)); err != nil {
				return nil, err
			}
		}
	}
	for _, participant := range p.participants {
		if !decomposesRoot(participant, root) {
			continue
		}
		plan := p.schema.Projection(participant.Name)
		if registered && plan == nil {
			continue
		}
		sections := participant.OwnedDiffs(root, p.diffs)
		for _, diff := range place.diffs(sections, len(disturbed) > 0) {
			req.Diff = diff
			if err := answer(p.decomposeRoot(ctx, participant.Name, plan, place, req)); err != nil {
				return nil, err
			}
		}
	}
	return operations, nil
}

// splitActivateOnly drops the operations owned by a routing protocol this
// reload started. An in-process decomposer is registered for a root and answers
// from the two trees alone, so it cannot know that its owner already took the
// candidate at Stage 2 and is owed only its activation.
//
// The activation brings into existence what the dropped operations would have
// made, so it answers one coarse node for each such protocol (or one
// SectionApplyBucketNode per distinct (owner, distance) bucket when the owner
// spans multiple routing distances across network instances), declaring those
// resources. An operation of another owner that consumes one, a BGP peer for
// example, then waits for the activation instead of running ahead of it.
func (p *operationPlan) splitActivateOnly(ops []transaction.ConfigOperation) (kept, activations []transaction.ConfigOperation) {
	started := make(map[string]transaction.Participant)
	for i := range p.participants {
		if p.participants[i].ActivateOnly {
			started[p.participants[i].Name] = p.participants[i]
		}
	}
	if len(started) == 0 {
		return ops, nil
	}
	kept = make([]transaction.ConfigOperation, 0, len(ops))
	produced := make(map[string][]transaction.ResourceRef)
	for i := range ops {
		if _, isStarted := started[ops[i].Owner]; !isStarted {
			kept = append(kept, ops[i])
			continue
		}
		if ops[i].Verb == transaction.VerbDestroy {
			continue
		}
		produced[ops[i].Owner] = append(produced[ops[i].Owner], ops[i].Produces...)
	}
	for _, owner := range slices.Sorted(maps.Keys(produced)) {
		participant := started[owner]
		buckets := splitActivationBuckets(participant, produced[owner])
		activations = append(activations, buckets...)
	}
	return kept, activations
}

// splitActivationBuckets emits one SectionApplyNode for single-bucket/default
// owners or one SectionApplyBucketNode per distinct (owner, distance) bucket
// when participant carries multiple per-instance routing distances.
func splitActivationBuckets(participant transaction.Participant, refs []transaction.ResourceRef) []transaction.ConfigOperation {
	if len(participant.InstanceRoutingPriorities) == 0 {
		return []transaction.ConfigOperation{transaction.SectionApplyNode(participant.Name, refs)}
	}
	byDist := make(map[int][]string, len(participant.InstanceRoutingPriorities))
	for inst, dist := range participant.InstanceRoutingPriorities {
		byDist[dist] = append(byDist[dist], inst)
	}
	if len(byDist) <= 1 {
		return []transaction.ConfigOperation{transaction.SectionApplyNode(participant.Name, refs)}
	}
	distances := slices.Sorted(maps.Keys(byDist))
	refsByDist := make(map[int][]transaction.ResourceRef, len(distances))
	for i := range refs {
		inst := canonicalDisturbedInstance(refs[i].NetworkInstance)
		dist, ok := participant.InstanceRoutingPriorities[inst]
		if !ok {
			dist = participant.RoutingPriority
		}
		refsByDist[dist] = append(refsByDist[dist], refs[i])
	}
	nodes := make([]transaction.ConfigOperation, 0, len(distances))
	for _, dist := range distances {
		nodes = append(nodes, transaction.SectionApplyBucketNode(participant.Name, dist, byDist[dist], refsByDist[dist]))
	}
	return nodes
}

func decomposesRoot(participant transaction.Participant, root string) bool {
	if !slices.Contains(participant.ConfigRoots, root) {
		return false
	}
	return slices.ContainsFunc(participant.ConfigOperations, func(decl transaction.ConfigOperationDecl) bool {
		return decl.Decompose && decl.Root == root
	})
}

// decomposeRoot pairs each section with answers from its own snapshot. A
// plugin can retain the active answers for undo until the transaction settles.
func (p *operationPlan) decomposeRoot(ctx context.Context, owner string, plan *yang.ProjectionPlan, place *operationPlace, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
	if p.gateway == nil {
		return nil, fmt.Errorf("plugin %s declares operation decomposition for root %s but no event gateway is available", owner, req.Root)
	}
	event := transaction.ConfigOperationDecomposeEvent{
		TransactionID:      p.txID,
		Root:               req.Root,
		NetworkInstance:    place.entry.NetworkInstance,
		ActivePlacement:    transaction.OperationPlacement{Table: place.active.Table, Interfaces: place.active.Interfaces},
		CandidatePlacement: transaction.OperationPlacement{Table: place.candidate.Table, Interfaces: place.candidate.Interfaces},
		ActiveRoot:         req.ActiveRoot,
		CandidateRoot:      req.CandidateRoot,
		Diff:               req.Diff,
		DisturbedAddresses: req.DisturbedAddresses,
	}
	if plan != nil {
		active, err := place.entry.Resolve(plan, config.PluginConfigMap(p.runningTree))
		if err != nil {
			return nil, err
		}
		candidate, err := place.entry.Resolve(plan, config.PluginConfigMap(p.candidateTree))
		if err != nil {
			return nil, err
		}
		event.ActiveResolved = active
		event.CandidateResolved = candidate
	}
	answerCtx, cancel := context.WithTimeout(ctx, p.budget)
	defer cancel()
	if deadline, bounded := answerCtx.Deadline(); bounded {
		event.DeadlineMS = deadline.UnixMilli()
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshal operation decompose %s: %w", req.Root, err)
	}
	if _, err := p.gateway.EmitConfigEvent(transaction.EventOperationDecomposeFor(owner), payload); err != nil {
		return nil, fmt.Errorf("emit operation decompose %s: %w", req.Root, err)
	}
	operations, err := waitDecomposeAck(answerCtx, owner, place.entry.Key(), p.okCh, p.failedCh)
	if err == nil {
		return operations, nil
	}
	if ctx.Err() == nil && answerCtx.Err() != nil {
		return nil, fmt.Errorf("plugin %s did not plan the change of %s within %s: %w", owner, placeName(place.entry.Key()), p.budget, err)
	}
	return nil, err
}

// bindingRoots returns the roots the second pass asks: the roots the first pass
// asked, plus every other root that decomposes.
//
// A root that decomposes is asked whether it binds a disturbed address,
// whether or not its own config changed. That is what makes phase 2 reach a
// binder at all: the commit that moves an address touches the `interface` root
// alone, and the peer bound to that address is declared in a root with no diff.
//
// The answer comes from what each component REGISTERED, in process or through
// its plugin declaration, so the core names no root and no binder
// (ai/rules/principles.md).
func bindingRoots(askedRoots []string, participants []transaction.Participant) []string {
	seen := make(map[string]struct{}, len(askedRoots))
	roots := make([]string, 0, len(askedRoots))
	add := func(root string) {
		if root == "" {
			return
		}
		if _, exists := seen[root]; exists {
			return
		}
		seen[root] = struct{}{}
		roots = append(roots, root)
	}
	for _, root := range askedRoots {
		add(root)
	}
	for _, root := range transaction.OperationDecomposerRoots() {
		add(root)
	}
	for _, participant := range participants {
		for _, decl := range participant.ConfigOperations {
			if decl.Decompose {
				add(decl.Root)
			}
		}
	}
	slices.Sort(roots)
	return roots
}

// ErrDisturbanceUnsettled reports a second decomposition pass that takes a
// different set of addresses off the host from the set every binder was told
// about.
//
// It fails the transaction closed. The binders answered for the first set, so
// a plan that removes an address outside it leaves a binder holding a binding
// the core said nothing about, which is the failure phase 2 exists to prevent
// (ai/rules/principles.md). No first-party root reaches it: only `interface`
// produces addresses, and its decomposition reads the diff, its own two sides
// and those of its further roots, which are the same in both passes, and never
// the disturbed set.
var ErrDisturbanceUnsettled = errors.New("config operation planning disturbs a different address set on the second pass")

// checkDisturbanceSettled reports whether the second pass took the same
// per-instance addresses off the host as the first.
func checkDisturbanceSettled(disturbed map[string][]string, operations []transaction.ConfigOperation) error {
	settled := transaction.DisturbedAddressesByInstance(operations)
	if disturbedMapsEqual(settled, disturbed) {
		return nil
	}
	return fmt.Errorf("%w: first pass %v, second pass %v", ErrDisturbanceUnsettled, disturbed, settled)
}

func disturbedMapsEqual(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if !slices.Equal(va, vb) {
			return false
		}
	}
	return true
}

// routingActivateInstanceHook answers the per-bucket activation hook a config
// transaction runs for proc, a routing protocol newly auto-loaded by this
// reload. OperationExecutor supplies the bucket's network-instances (nil for
// default/single-bucket routers so routing-activate stays exact "{}") and owns
// the Phase 5b stagger between buckets, so this hook activates the single
// target immediately through Server.activateRoutingTargets.
func (s *Server) routingActivateInstanceHook(proc *process.Process) transaction.RoutingActivateInstanceHook {
	return func(ctx context.Context, networkInstances []string) error {
		if proc.RoutingActivationHeld() {
			return fmt.Errorf("routing activate %s: plugin has not finished its runtime restoration", proc.Name())
		}
		if err := rpc.ValidateRoutingActivateInstances(networkInstances); err != nil {
			return err
		}
		return s.activateRoutingTargets(ctx, []routingActivateTarget{{
			proc:             proc,
			networkInstances: networkInstances,
		}}, 0, false)
	}
}

// sortedDiffRoots returns the config roots this transaction has a diff on, in
// a fixed order so two runs plan the same operations in the same sequence.
func sortedDiffRoots(diffs map[string][]transaction.DiffSection, participants []transaction.Participant) []string {
	roots := slices.Collect(maps.Keys(diffs))
	for _, participant := range participants {
		for key := range participant.Projected {
			roots = append(roots, key.Root)
		}
	}
	slices.Sort(roots)
	return slices.Compact(roots)
}

func trySendDecomposeAck(done <-chan struct{}, ch chan<- transaction.ConfigOperationDecomposeAck, ack transaction.ConfigOperationDecomposeAck, txID, eventType string) {
	select {
	case <-done:
		return
	default:
	}
	select {
	case <-done:
	case ch <- ack:
	default:
		logger().Warn("operation decompose ack channel full, dropping ack",
			"tx", txID, "plugin", ack.Plugin, "root", ack.Root, "event-type", eventType,
			"code", CodeDoctorPluginSubscriptionDropped)
	}
}

func waitDecomposeAck(ctx context.Context, pluginName string, key rpc.SectionKey, okCh, failedCh <-chan transaction.ConfigOperationDecomposeAck) ([]transaction.ConfigOperation, error) {
	for {
		select {
		case ack := <-okCh:
			if ack.Plugin != pluginName {
				continue
			}
			if key != (rpc.SectionKey{Root: ack.Root, NetworkInstance: ack.NetworkInstance}) {
				continue
			}
			if ack.Status != transaction.CodeOK {
				return nil, fmt.Errorf("operation decompose for %s/%s failed: %s", pluginName, placeName(key), ack.Error)
			}
			return ack.Operations, nil
		case ack := <-failedCh:
			if ack.Plugin != pluginName {
				continue
			}
			if key != (rpc.SectionKey{Root: ack.Root, NetworkInstance: ack.NetworkInstance}) {
				continue
			}
			return nil, fmt.Errorf("operation decompose for %s/%s failed: %s", pluginName, placeName(key), ack.Error)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// validateOperationDeclarations refuses a planned operation the emitting
// plugin did not declare, one that declares no verb, and one carrying the
// section-apply label.
//
// A missing verb and a resource entry naming nothing are both refused here, at
// the planner, so a plugin process that sends either is named in the error and
// nothing it emitted reaches the graph. The orchestrator refuses the same
// operation again when the plan comes back, because it accepts a plan from any
// installed planner and a value that cannot be ordered must not be reachable
// through either door (ai/rules/principles.md).
//
// The section-apply label belongs to the coarse node the orchestrator
// synthesizes for a participant with no operations, and the executor routes it
// to the section apply instead of the per-operation callback. A plugin that
// declared and emitted it would have its whole section applied under an
// operation's name, in the position the graph gave that operation.
func validateOperationDeclarations(participants []transaction.Participant, operations []transaction.ConfigOperation) error {
	if err := transaction.ValidateOperations(operations); err != nil {
		return err
	}
	for i := range operations {
		op := &operations[i]
		if op.Type == transaction.OperationSectionApply {
			return fmt.Errorf("plugin %s returned operation %s for root %s with the reserved type %s", op.Owner, op.ID, op.Root, op.Type)
		}
		if op.Type == transaction.OperationSectionRetire {
			return fmt.Errorf("plugin %s returned operation %s for root %s with the reserved type %s", op.Owner, op.ID, op.Root, op.Type)
		}
		if !declaresOperation(participants, op) {
			return fmt.Errorf("plugin %s does not declare config operation %s for root %s", op.Owner, op.Type, op.Root)
		}
	}
	return nil
}

func declaresOperation(participants []transaction.Participant, op *transaction.ConfigOperation) bool {
	if op == nil || op.Owner == "" || op.Root == "" || op.Type == "" {
		return false
	}
	for _, participant := range participants {
		if participant.Name != op.Owner {
			continue
		}
		for _, decl := range participant.ConfigOperations {
			if decl.Root == op.Root && slices.Contains(decl.Operations, op.Type) {
				return true
			}
		}
	}
	return false
}

func closeUnsubs(unsubs []func()) {
	for _, unsub := range unsubs {
		unsub()
	}
}

func marshalOperationRoot(tree map[string]any, root string) (string, error) {
	subtree := ExtractConfigSubtree(tree, root)
	if subtree == nil {
		return "{}", nil
	}
	data, err := json.Marshal(subtree)
	if err != nil {
		return "", fmt.Errorf("marshal operation root %s: %w", root, err)
	}
	return string(data), nil
}

// buildTxInputs turns the affected plugin list into the typed participant
// slice, the diff map the orchestrator expects, and the per-plugin verify
// sections the RPC bridge hands back to SendConfigVerify.
//
// The shared diff map holds only ordinary changes. FilterDiffs overlays
// each participant's answers there on a private copy. Verify receives the
// full sections built from the same snapshot via the bridge.
//
// Wildcard config roots (["*"]) are expanded to the concrete (sorted)
// list of roots present in the diff, because Participant.FilterDiffs does exact
// match lookups and has no wildcard awareness.
//
// A root that crosses the list of network instances has one section for each
// instance, filed under the root as the plugin declared it. An instance whose
// table or interfaces alone changed has a section with no change in it, so its
// block is verified and applied again.
func buildTxInputs(affected []affectedPlugin, diff *config.ConfigDiff, runningTree, candidateTree map[string]any) ([]transaction.Participant, map[string][]transaction.DiffSection, map[string][]rpc.ConfigSection, error) {
	return buildTxInputsWithDeferred(affected, nil, diff, runningTree, candidateTree)
}

func buildTxInputsWithDeferred(affected []affectedPlugin, deferredProcs []*process.Process, diff *config.ConfigDiff, runningTree, candidateTree map[string]any) ([]transaction.Participant, map[string][]transaction.DiffSection, map[string][]rpc.ConfigSection, error) {
	// Group the diff by the roots the participants actually declared, so the
	// exact-match Participant.FilterDiffs can find a nested root's section
	// (see buildDiffSections). Collected before grouping because the grouping
	// decides the section roots, which allRoots (and therefore wildcard
	// expansion) is derived from below.
	declaredRoots := make([]string, 0, len(affected))
	procs := make([]*process.Process, 0, len(affected)+len(deferredProcs))
	for _, ap := range affected {
		procs = append(procs, ap.proc)
		if reg := ap.proc.Registration(); reg != nil {
			declaredRoots = append(declaredRoots, reg.WantsConfigRoots...)
			// The blocks in the instances are filed below under the text that
			// another plugin declared. A plugin that asks for every root gets
			// them in the change of the whole section instead.
			if slices.Contains(reg.WantsConfigRoots, wildcardConfigRoot) {
				declaredRoots = append(declaredRoots, networkinstance.ConfigRoot)
			}
		}
	}
	procs = append(procs, deferredProcs...)
	routingPriorities, err := resolveRoutingDistancesForProcesses(procs, candidateTree, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	instanceRoutingPriorities, err := resolveInstanceRoutingDistancesForProcesses(procs, candidateTree, nil, routingPriorities)
	if err != nil {
		return nil, nil, nil, err
	}

	diffMap, err := declaredDiffSections(diff, runningTree, candidateTree, declaredRoots)
	if err != nil {
		return nil, nil, nil, err
	}
	allRoots := make([]string, 0, len(diffMap))
	for root, sections := range diffMap {
		if slices.ContainsFunc(sections, func(section transaction.DiffSection) bool { return section.NetworkInstance != "" }) {
			continue
		}
		allRoots = append(allRoots, root)
	}
	slices.Sort(allRoots)

	participants := make([]transaction.Participant, 0, len(affected)+len(deferredProcs))
	verifySections := make(map[string][]rpc.ConfigSection, len(affected))
	for _, ap := range affected {
		reg := ap.proc.Registration()
		if reg == nil {
			return nil, nil, nil, fmt.Errorf("plugin %q has no registration", ap.proc.Name())
		}
		if err := transaction.ValidatePluginName(ap.proc.Name()); err != nil {
			return nil, nil, nil, fmt.Errorf("plugin %q: %w", ap.proc.Name(), err)
		}
		// A read root (reg.ConfigReads) is delivered to the reader and is not
		// the reader's: it goes to WantsConfig, which FilterDiffs delivers and
		// checkOperationRootCoverage does not count. Listed under ConfigRoots,
		// a commit that edits a peer and a bfd profile together aborted,
		// because bgp decomposes root bgp and owns no operation for root bfd.
		owned := slices.DeleteFunc(slices.Clone(reg.WantsConfigRoots), func(root string) bool {
			return slices.Contains(reg.ConfigReads, root)
		})
		routingPriority, isRouting := routingPriorities[ap.proc.Name()]
		participants = append(participants, transaction.Participant{
			Name:                      ap.proc.Name(),
			Projected:                 maps.Clone(ap.projected),
			ConfigRoots:               expandWildcardRoots(owned, allRoots),
			WantsConfig:               slices.Clone(reg.ConfigReads),
			ConfigOperations:          reg.ConfigOperations,
			VerifyBudget:              reg.VerifyBudget,
			ApplyBudget:               reg.ApplyBudget,
			RoutingPriority:           routingPriority,
			IsRouting:                 isRouting,
			InstanceRoutingPriorities: maps.Clone(instanceRoutingPriorities[ap.proc.Name()]),
		})
		copied := make([]rpc.ConfigSection, len(ap.sections))
		copy(copied, ap.sections)
		verifySections[ap.proc.Name()] = copied
	}
	for _, proc := range deferredProcs {
		if err := transaction.ValidatePluginName(proc.Name()); err != nil {
			return nil, nil, nil, fmt.Errorf("plugin %q: %w", proc.Name(), err)
		}
		routingPriority, isRouting := routingPriorities[proc.Name()]
		reg := proc.Registration()
		applyBudget := 0
		if reg != nil {
			applyBudget = reg.ApplyBudget
		}
		participants = append(participants, transaction.Participant{
			Name:                      proc.Name(),
			ApplyBudget:               applyBudget,
			RoutingPriority:           routingPriority,
			IsRouting:                 isRouting,
			InstanceRoutingPriorities: maps.Clone(instanceRoutingPriorities[proc.Name()]),
			ActivateOnly:              true,
		})
	}

	// The participants come back in the order buildTxInputs read them, and
	// nothing here moves one. Which participant applies last is decided by
	// the operation graph: the solver places a coarse section-apply node
	// before the decomposed starts that bind what it configures
	// (placeZone3Nodes in internal/component/config/transaction/solver.go).
	// A sort that moved the participant called "bgp" to the tail used to
	// stand in for that, and it was a central enumeration of one component's
	// name in a core file (ai/rules/principles.md).
	return participants, diffMap, verifySections, nil
}

// instanceWildcardPrefix is the declared-root prefix for a block inside each
// named network instance (`network/instance/*/<block>`).
const instanceWildcardPrefix = networkinstance.ConfigRoot + "/" + networkinstance.InstanceListKey + "/" + registry.AnyEntry + "/"

// resolveInstanceRoutingDistancesForProcesses resolves per-instance RIB
// administrative distances for any multi-VRF routing plugin in procs whose
// compiled registration declares a dynamic RoutingDistance.ResolveKey and owns
// a `network/instance/*/<block>` root. When an owner has active instances in
// candidateTree, routingPriorities[name] is also updated to the minimum active
// instance distance so VRF-only eBGP routers do not inherit an empty-default
// iBGP fallback priority.
func resolveInstanceRoutingDistancesForProcesses(procs []*process.Process, candidateTree map[string]any, schema *config.Schema, routingPriorities map[string]int) (map[string]map[string]int, error) {
	if candidateTree == nil {
		return map[string]map[string]int{}, nil
	}
	visible := config.PluginConfigMap(candidateTree)
	var (
		distances       map[string]uint8
		distancesLoaded bool
		out             map[string]map[string]int
	)
	for _, proc := range procs {
		if proc == nil {
			continue
		}
		cfg := proc.Config()
		if !cfg.IsCompiled() {
			continue
		}
		compiled := registry.LookupWithoutYANG(cfg.CompiledIdentity())
		if compiled == nil {
			continue
		}
		if compiled.RoutingDistance.ResolveKey == nil {
			continue
		}
		ownedRoots, baseByWildcard := multiVRFDistanceRoots(compiled)
		if len(baseByWildcard) == 0 {
			continue
		}
		entries, err := config.DeclaredRootEntries(nil, candidateTree, ownedRoots)
		if err != nil {
			return nil, err
		}
		if !distancesLoaded {
			distances, err = config.ResolveRIBDistances(candidateTree, schema)
			if err != nil {
				return nil, opererr.Wrap(err,
					"could not resolve rib distance configuration",
					"routing apply ordering requires valid rib/distance values",
					"ze config validate")
			}
			distancesLoaded = true
		}
		perInst, err := resolveProcessInstanceDistances(proc.Name(), compiled.RoutingDistance.ResolveKey, visible, entries, baseByWildcard, distances, len(routingPriorities))
		if err != nil {
			return nil, err
		}
		if len(perInst) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string]map[string]int)
		}
		out[proc.Name()] = perInst
		minDist := minInstanceDistance(perInst)
		routingPriorities[proc.Name()] = minDist
	}
	return out, nil
}

func multiVRFDistanceRoots(compiled *registry.Registration) (ownedRoots []string, baseByWildcard map[string]string) {
	baseByWildcard = make(map[string]string)
	for _, root := range compiled.ConfigRoots {
		if slices.Contains(compiled.ConfigReads, root) {
			continue
		}
		ownedRoots = append(ownedRoots, root)
		if base, ok := strings.CutPrefix(root, instanceWildcardPrefix); ok && base != "" && !strings.Contains(base, "/") {
			baseByWildcard[root] = base
		}
	}
	return ownedRoots, baseByWildcard
}

func resolveProcessInstanceDistances(
	pluginName string,
	resolveKey registry.RoutingDistanceKeyResolver,
	visible map[string]any,
	entries []config.RootEntry,
	baseByWildcard map[string]string,
	distances map[string]uint8,
	routingOwnerCount int,
) (map[string]int, error) {
	var perInst map[string]int
	for i := range entries {
		entry := &entries[i]
		if !entry.InCandidate {
			continue
		}
		var targetTree map[string]any
		if entry.NetworkInstance == "" {
			targetTree = visible
		} else {
			baseRoot, ok := baseByWildcard[entry.Root]
			if !ok {
				continue
			}
			scoped, found := scopeTreeForInstanceRoot(visible, entry.NetworkInstance, baseRoot)
			if !found {
				continue
			}
			targetTree = scoped
		}
		key, err := resolveKey(targetTree)
		if err != nil {
			return nil, opererr.Wrap(err,
				"plugin \""+pluginName+"\" could not resolve its routing distance key",
				"administrative-distance ordering requires a valid rib/distance key from the configuration",
				"ze config validate")
		}
		if !registry.ValidRoutingDistanceKey(key) {
			return nil, opererr.New(
				"plugin \""+pluginName+"\" resolved invalid routing distance key \""+key+"\"",
				"routing distance key must match [a-z][a-z0-9-]* (1..64 bytes)",
				"ze config validate")
		}
		dist, err := lookupRoutingDistance(pluginName, key, distances, routingOwnerCount)
		if err != nil {
			return nil, err
		}
		if perInst == nil {
			perInst = make(map[string]int)
		}
		perInst[canonicalDisturbedInstance(entry.NetworkInstance)] = dist
	}
	return perInst, nil
}

func lookupRoutingDistance(pluginName, key string, distances map[string]uint8, routingOwnerCount int) (int, error) {
	if len(distances) == 0 {
		if routingOwnerCount > 1 {
			return 0, opererr.New(
				"cannot order multiple routing protocols without rib/distance schema",
				"rib/distance is absent from the linked YANG schema while multiple routing protocols are configured",
				"include ze-rib-conf (ze_rib) in the build or configure at most one routing protocol")
		}
		return 0, nil
	}
	dist, ok := distances[key]
	if !ok {
		return 0, opererr.New(
			"plugin \""+pluginName+"\" references unknown rib/distance key \""+key+"\"",
			"key \""+key+"\" is not present in rib/distance",
			"configure a valid rib/distance leaf or fix the plugin's routing-distance-key declaration")
	}
	return int(dist), nil
}

func scopeTreeForInstanceRoot(visible map[string]any, instanceName, baseRoot string) (map[string]any, bool) {
	networkMap, ok := visible[networkinstance.ConfigRoot].(map[string]any)
	if !ok {
		return nil, false
	}
	for _, entry := range configvalue.ListEntries(networkMap[networkinstance.InstanceListKey]) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			continue
		}
		if name != instanceName {
			continue
		}
		block, present := entry.Fields[baseRoot]
		if !present {
			return nil, false
		}
		if block == nil {
			return nil, false
		}
		scoped := make(map[string]any, len(visible))
		for k, v := range visible {
			if k == networkinstance.ConfigRoot {
				continue
			}
			if k == baseRoot {
				continue
			}
			scoped[k] = v
		}
		scoped[baseRoot] = block
		return scoped, true
	}
	return nil, false
}

func minInstanceDistance(perInst map[string]int) int {
	first := true
	minDist := 0
	for _, d := range perInst {
		if first || d < minDist {
			minDist = d
			first = false
		}
	}
	return minDist
}

// declaredDiffSections files the changes of a transaction under the roots the
// plugins declared. buildDiffSections compares paths of the tree, so it gets
// the path of each entry, and its answer goes back under the declared root with
// the identity of the instance.
func declaredDiffSections(diff *config.ConfigDiff, runningTree, candidateTree map[string]any, declaredRoots []string) (map[string][]transaction.DiffSection, error) {
	declared := slices.Compact(slices.Sorted(slices.Values(declaredRoots)))
	entries, err := config.DeclaredRootEntries(runningTree, candidateTree, declared)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	byPath := make(map[string][]*config.RootEntry, len(entries))
	for i := range entries {
		entry := &entries[i]
		paths = append(paths, entry.Path)
		byPath[entry.Path] = append(byPath[entry.Path], entry)
	}
	diffs := make(map[string][]transaction.DiffSection)
	filed := make(map[rpc.SectionKey]bool, len(entries))
	file := func(entry *config.RootEntry, change rpc.ConfigDiffSection) {
		filed[entry.Key()] = true
		diffs[entry.Root] = append(diffs[entry.Root], transaction.DiffSection{
			Root: entry.Root, Added: change.Added, Removed: change.Removed, Changed: change.Changed,
			NetworkInstance: entry.NetworkInstance, Table: entry.Table, Interfaces: entry.Interfaces,
		})
	}
	for _, section := range buildDiffSections(diff, paths) {
		owners := byPath[section.Root]
		// A change below no declared root is filed under its top-level root.
		if len(owners) == 0 {
			owners = []*config.RootEntry{{Root: section.Root, Path: section.Root}}
		}
		for _, entry := range owners {
			file(entry, section)
		}
	}
	for i := range entries {
		entry := &entries[i]
		if entry.PlacementChanged && !filed[entry.Key()] {
			file(entry, rpc.ConfigDiffSection{})
		}
	}
	for _, sections := range diffs {
		slices.SortStableFunc(sections, func(a, b transaction.DiffSection) int {
			return strings.Compare(a.NetworkInstance, b.NetworkInstance)
		})
	}
	return diffs, nil
}

// expandWildcardRoots replaces a "*" entry in the plugin's declared roots
// with the concrete list of roots that actually changed this transaction.
// Plugins with explicit roots are copied verbatim so the orchestrator sees
// exactly the roots the plugin registered interest in. The wildcard list
// is sorted by the caller, so the resulting slice is deterministic. It has no
// root that crosses the list of network instances, which is another plugin's
// declaration: "network" is in it when a block in an instance changed.
func expandWildcardRoots(declared, allRoots []string) []string {
	if slices.Contains(declared, wildcardConfigRoot) {
		out := make([]string, len(allRoots))
		copy(out, allRoots)
		return out
	}
	out := make([]string, len(declared))
	copy(out, declared)
	return out
}

// txResultToError converts a TxResult into the error shape reload.go's
// callers expect. StateCommitted maps to nil; StateAborted and
// StateRolledBack wrap the coordinator's error with the legacy prefixes
// so test assertions on error substrings ("config verify failed",
// "config apply") keep working.
func txResultToError(result *transaction.TxResult) error {
	if result == nil {
		return errors.New("transaction coordinator returned nil result")
	}
	if result.State == transaction.StateCommitted {
		return nil
	}
	if result.State == transaction.StateAborted {
		return fmt.Errorf("config verify failed: %w", result.Err)
	}
	if result.State == transaction.StateRolledBack {
		return fmt.Errorf("config apply partial failure: %w", result.Err)
	}
	if result.Err != nil {
		return fmt.Errorf("config transaction %s: %w", result.State, result.Err)
	}
	return fmt.Errorf("config transaction ended in unexpected state %q", result.State)
}

// restartPluginFn returns a RestartFunc that delegates plugin restart to the
// Server's spawner, or nil if no spawner is wired (tests). Nil is acceptable
// to NewTxCoordinator; the orchestrator skips the restart step when the
// function is nil.
func (s *Server) restartPluginFn() transaction.RestartFunc {
	if s.spawner == nil {
		return nil
	}
	return func(pluginName string) error {
		_, err := s.restartPluginReplacementMode(pluginName, false)
		return err
	}
}

// restartPluginReplacementMode restarts the plugin named name, running or not,
// for a caller that holds the config transaction lock: the orchestrator when a
// rollback ack reports CodeBroken (restartPluginFn), and the operator's
// `request plugin restart` (handlePluginRestart). With reenable, once every
// pre-spawn refusal passes, RestartReenabled lifts any respawn-limit disable
// and resets respawn counters atomically under ProcessManager.mu.
//
// The failure policy of a plugin that exited asking for a restart calls
// restartPluginAfterExit, which acquires the transaction lock before its restart
// controller and runs the same bounded handshake. Because the lock is held, every
// restart MUST answer within a bound, and every wait below has one:
//
//   - Restart's join of the process it stops: that process's StopJoinBound
//     (2s for a forked plugin on Linux, 1s for one in the daemon).
//   - The wait for that process's runtime cleanup: restartCleanupGrace (3s).
//   - The replacement's handshake: restartHandshakeBound, one stage timeout
//     per stage (25s by default).
//   - The rollback's wait for a replacement it stops: the replacement's
//     StopJoinBound (rollbackReplacement).
//
// The spawner owns the respawn policy (limits, the disabled set); the server
// owns everything the engine must do around it.
func (s *Server) restartPluginReplacementMode(name string, reenable bool) (*process.Process, error) {
	controller, err := s.restartControllers.acquire(name)
	if err != nil {
		return nil, fmt.Errorf("restart %s: %w: %w", name, transaction.ErrRestartRefused, err)
	}
	defer controller.release()

	return s.restartReplacementOf(name, s.boundedRestartHandshake, reenable)
}

// restartPluginAfterExit restarts a plugin for its failure policy. It acquires
// the config transaction lock FIRST, then the per-name restart controller
// (global lock order txLock -> restartControllers), rechecking stopping state,
// pending removal, and exact outgoing generation before replacing anything,
// and bounds the replacement's handshake with boundedRestartHandshake. The
// inner defer releases the restart controller BEFORE txLock.release runs so
// any deferred peer-declaration admission or refusal inside txLock.release can
// acquire the per-name restart controller without inverting locks.
func (s *Server) restartPluginAfterExit(outgoing *process.Process) error {
	return s.restartPluginAfterExitWithStatus(outgoing, process.ProcessExit{})
}

// restartPluginAfterExitWithStatus is restartPluginAfterExit carrying the
// ended generation's exit status so a pre-spawn refusal (for example respawn
// limit or disabled) can retire outgoing under txLock and the restart
// controller and preserve or record its stop with that exit status.
//
// Once daemon shutdown has been signaled (stopUnderWay, covering the config
// fence as well as the stop drain and teardown), it refuses immediately with
// transaction.ErrRestartRefused wrapping process.ErrDaemonStopping without
// blocking on a fenced commit holding txLock or writing a stop record.
func (s *Server) restartPluginAfterExitWithStatus(outgoing *process.Process, exitStatus process.ProcessExit) error {
	name := outgoing.Name()
	if s.stopUnderWay() {
		return fmt.Errorf("respawn %s: %w: %w", name, transaction.ErrRestartRefused, process.ErrDaemonStopping)
	}
	ctx := s.Context()
	if err := s.reload.acquireFor(ctx, txHolder{work: txWorkExitRestart, plugin: name}); err != nil {
		if s.stopUnderWay() && errors.Is(err, transaction.ErrShutdown) {
			return fmt.Errorf("respawn %s: %w: %w", name, transaction.ErrRestartRefused, process.ErrDaemonStopping)
		}
		return err
	}
	defer s.reload.release()

	// refuse-by-default: guards applyFailurePolicy -- daemon teardown ends every plugin, so no failure-policy restart runs during stop
	if s.stopping.Load() {
		return nil
	}
	// refuse-by-default: guards applyFailurePolicy -- an ended server context leaves no live daemon to restart a plugin into
	if ctx.Err() != nil {
		return nil
	}
	// refuse-by-default: guards applyFailurePolicy -- a pending reload removal owns this plugin until its recovery or acceptance settles
	if s.removalPendingOf(name) {
		return nil
	}
	pm := s.procManager.Load()
	if pm == nil {
		return fmt.Errorf("no process manager available to restart %s", name)
	}
	// refuse-by-default: guards applyFailurePolicy -- a superseded generation no longer owns a restart of this name
	if pm.Get(name) != outgoing {
		return nil
	}

	controller, err := s.restartControllers.waitFor(ctx, name)
	if err != nil {
		return err
	}
	defer controller.release()

	// refuse-by-default: guards applyFailurePolicy -- a pending reload removal may have claimed this plugin before the controller settled
	if s.removalPendingOf(name) {
		return nil
	}
	// refuse-by-default: guards applyFailurePolicy -- a superseded generation no longer owns a restart of this name
	if pm.Get(name) != outgoing {
		return nil
	}
	_, err = s.restartReplacementOf(name, s.boundedRestartHandshake, false)
	if err != nil {
		s.retireRefusedExit(outgoing, pm, err, exitStatus)
	}
	return err
}

// restartReplacementOf is the restart every entry point runs, with the
// handshake bounded by handshake. It retains the exact Process even when its
// later restoration fails.
// Pre-spawn refusals (transaction.ErrRestartRefused) preserve whatever stop
// record already exists (such as StopRespawnLimit) instead of overwriting it
// with StopRestartFailed.
//
// The respawn is only half of a restart. It replaces the PROCESS and runs no
// startup handshake, so the replacement holds no registration, no delivered
// config, no subscriptions, no commands and no exclusive-role claim set. The
// three steps below are ordered and none is optional:
//
//  1. Restart, which stops the old process and spawns its replacement.
//  2. Wait, at most restartCleanupGrace, for the old process's runtime
//     cleanup, then release its registrations, so Stage 1 of the replacement's
//     handshake is not refused its own plugin's name. A wait that expires fails
//     the restart: the replacement is stopped the way a failed handshake stops
//     it, because the late cleanup would remove what it registered under the
//     same name.
//  3. Run the handshake on the replacement and start its runtime handler.
//
// Step 2 runs AFTER step 1 on purpose: a respawn that is refused (limit
// exceeded, plugin disabled, no such plugin, a stopped process of the plugin
// still owing its cleanup) must leave the running plugin exactly as it found
// it, and a teardown before the refusal would unregister a plugin that is
// still serving. Such a refusal wraps transaction.ErrRestartRefused, so the
// reload answer distinguishes a refused restart from a failed replacement
// without claiming the old process runs.
func (s *Server) restartReplacementOf(name string, handshake handshakeScope, reenable bool) (*process.Process, error) {
	replacement, err := s.restartPluginProcess(name, handshake, reenable)
	if err == nil {
		return replacement, nil
	}
	// A pre-spawn refusal did not stop a live process or spawn a replacement,
	// so preserve any existing stop record (for example StopRespawnLimit).
	// When the refusal is because a stopped predecessor still owes cleanup,
	// mark CleanupOwed on the preserved stop record so the bus warning and
	// doctor row both report it.
	if errors.Is(err, transaction.ErrRestartRefused) {
		if errors.Is(err, errReplacedCleanupLate) {
			if pm := s.procManager.Load(); pm != nil {
				if s.cleanupOwed(name) {
					logRefusedChange("record the cleanup that the plugin owes", name, pm.SetCleanupOwed(name))
					if !s.cleanupOwed(name) {
						logRefusedChange("clear the cleanup that the plugin owes", name, pm.ClearCleanupOwed(name))
					}
				}
			}
		}
		return replacement, err
	}
	// A failed restart leaves the plugin down whatever asked for it (its
	// failure policy, a reload rollback, `request plugin restart`), so it is
	// recorded, and doctor-plugin-stopped names it with the error.
	if pm := s.procManager.Load(); pm != nil {
		cleanupOwed := s.cleanupOwed(name)
		recordStop(pm, name, process.PluginStop{
			Cause:       process.StopRestartFailed,
			Detail:      err.Error(),
			CleanupOwed: cleanupOwed,
		})
		if cleanupOwed {
			if !s.cleanupOwed(name) {
				logRefusedChange("clear the cleanup that the plugin owes", name, pm.ClearCleanupOwed(name))
			}
		}
	}
	return replacement, err
}

// restartPluginProcess is the restart itself. Once stopUnderWay is true
// (from SignalShutdownRequested through the config fence, stop drain, and
// teardown), it refuses before calling ProcessManager.Restart or
// RestartReenabled with transaction.ErrRestartRefused wrapping
// process.ErrDaemonStopping (which restartReplacementOf handles without
// writing a stop record). A call whose Restart had already returned before
// SignalShutdownRequested completes its handshake cleanly. Once Restart
// succeeds, every answer retains that exact lifetime, including an error after
// its disposal.
func (s *Server) restartPluginProcess(pluginName string, handshake handshakeScope, reenable bool) (*process.Process, error) {
	if s.spawner == nil {
		return nil, fmt.Errorf("no plugin spawner available to restart %s", pluginName)
	}
	pm := s.procManager.Load()
	if pm == nil {
		return nil, fmt.Errorf("no process manager available to restart %s", pluginName)
	}

	// Refuse any respawn once daemon stop began (config fence, drain, or
	// teardown), before checking late cleanup or calling ProcessManager.Restart.
	if s.stopUnderWay() {
		return nil, fmt.Errorf("respawn %s: %w: %w", pluginName, transaction.ErrRestartRefused, process.ErrDaemonStopping)
	}

	// A process an earlier restart stopped and could not wait for still owes
	// its cleanup, which removes what is keyed by the plugin's name. A new
	// generation started now would lose its routes and hook state to it.
	if s.cleanupOwed(pluginName) {
		return nil, fmt.Errorf("restart %s: %w: %w", pluginName, transaction.ErrRestartRefused, errReplacedCleanupLate)
	}

	old := pm.Get(pluginName)
	startupBudget := previousStartupBudget(old)
	declarationsBefore := declaredPeerMetadata(old)
	var (
		newProc *process.Process
		err     error
	)
	if reenable {
		newProc, err = pm.RestartReenabled(pluginName)
	} else {
		newProc, err = pm.Restart(pluginName)
	}
	if respawnRefused(err) {
		return nil, fmt.Errorf("respawn %s: %w: %w", pluginName, transaction.ErrRestartRefused, err)
	}
	if err != nil {
		return nil, fmt.Errorf("respawn %s: %w", pluginName, err)
	}

	if old != nil {
		if err := s.awaitReplacedCleanup(old); err != nil {
			// The replacement has run no handshake, so it leaves the way a
			// replacement whose handshake failed does (restartHandshake).
			s.rollbackReplacement(newProc)
			return newProc, fmt.Errorf("restart %s: %w", pluginName, err)
		}
		s.releasePluginRegistrations(old)
	}
	// Hold before Stage 5 exposes DirectBridge: supervision is not the only
	// output rail, and OnStarted may already call into the engine.
	newProc.HoldPeerDeclarations()
	newProc.HoldRuntimeRestoration()
	newProc.HoldOpenPolicy()
	ctx, cancel := handshake(newProc, startupBudget)
	defer cancel()
	if err := s.restartHandshake(ctx, newProc, startupBudget); err != nil {
		return newProc, fmt.Errorf("restart handshake %s: %w", pluginName, err)
	}
	if err := s.announcePeerDeclarationChange(declarationsBefore, declaredPeerMetadata(newProc), newProc); err != nil {
		s.rollbackReplacement(newProc)
		return newProc, fmt.Errorf("restart %s: %w", pluginName, err)
	}
	if err := s.admitPeerDeclarationReplacement(ctx, newProc); err != nil {
		return newProc, fmt.Errorf("restart %s: %w", pluginName, err)
	}
	return newProc, nil
}

// respawnRefused reports whether err is one of the refusals
// ProcessManager.Restart returns BEFORE it stops the process it replaces.
// The old process may already have exited. Any other Respawn error comes from
// starting the replacement, after the old process was stopped.
func respawnRefused(err error) bool {
	if errors.Is(err, process.ErrRespawnLimitExceeded) {
		return true
	}
	if errors.Is(err, process.ErrProcessDisabled) {
		return true
	}
	if errors.Is(err, process.ErrDaemonStopping) {
		return true
	}
	if errors.Is(err, process.ErrManagerNotStarted) {
		return true
	}
	return errors.Is(err, process.ErrProcessNotFound)
}
