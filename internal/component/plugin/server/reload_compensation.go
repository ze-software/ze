// Design: docs/architecture/config/transaction-protocol.md -- rejected reload compensation
package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Only reconstruction carries this set. Retained owners replay their original
// journals; the roots they decompose, and the roots a registered decomposer
// answered their operations for, MUST NOT be decomposed into new inverse work.
type retainedOperationRootsKey struct{}

// Keep the first tree and last applied tree of a whole reload. The hub may
// already have reversed its candidate before it rejects the outer scope.
type reloadCompensation struct {
	before             map[string]any
	beforeTransactions map[string]string
	beforeSelection    []plugin.PluginConfig
	hasBeforeSelection bool
	beforeBusConfig    plugin.BusConfig
	beforeBusTree      map[string]any
	// created is the reactor's created peers when before was recorded. A
	// reload whose tree declares one takes it over, and restoring before does
	// not mark it again, nor rebuild one it renamed (RestoreCreatedPeers,
	// plugin.ReactorConfigurator).
	created         map[netip.Addr]string
	after           map[string]any
	affected        map[string]affectedPlugin
	attempted       bool
	err             error
	restored        *reloadAcceptance
	reactorRestored bool
	// inverses records every retained original inverse dispatched, keyed by
	// transaction, captured lifetime and position. It outlives a failed
	// attempt, so a retry never sends a consumed journal again.
	inverses map[inverseKey]inverseOutcome
}

// claimReloadOwnership runs under transaction exclusion. A no-diff reload also
// claims its tree: accepting it supersedes an older pending publication.
func (s *Server) claimReloadOwnership(pending *reloadAcceptance) {
	s.txLock.mu.Lock()
	prevOwner := s.txLock.configOwner
	s.txLock.mu.Unlock()
	pending.mu.Lock()
	if !pending.claimed {
		pending.previous = prevOwner
		pending.claimed = true
	}
	pending.mu.Unlock()
	s.txLock.mu.Lock()
	s.txLock.configOwner = pending
	s.txLock.mu.Unlock()
}

// recordReloadCompensation names before and after as what a rejection of this
// scope restores. The caller MUST record only once something moved: a record
// makes rejection replay before into the reactor. created is the reactor's
// marks as the reload found them, read before pending.mu because the reactor's
// lock is never taken under it. Only the first record keeps them.
func recordReloadCompensation(ctx context.Context, before, after map[string]any, affected []affectedPlugin, created map[netip.Addr]string) {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return
	}
	recordReloadCompensationWithBus(ctx, before, after, affected, created, pending.server.BusConfig(), pending.server.currentBusConfigTree())
}

func recordReloadCompensationWithBus(
	ctx context.Context,
	before, after map[string]any,
	affected []affectedPlugin,
	created map[netip.Addr]string,
	beforeBusConfig plugin.BusConfig,
	beforeBusTree map[string]any,
) {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil {
		return
	}
	pending.server.claimReloadOwnership(pending)
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if pending.compensation == nil {
		beforeSelection, hasBeforeSelection := pending.server.currentRunningSelection()
		pending.compensation = &reloadCompensation{
			before:             before,
			beforeTransactions: maps.Clone(pending.server.txLock.configTransactions),
			beforeSelection:    beforeSelection,
			hasBeforeSelection: hasBeforeSelection,
			beforeBusConfig:    beforeBusConfig,
			beforeBusTree:      beforeBusTree,
			created:            created,
			affected:           make(map[string]affectedPlugin),
			inverses:           make(map[inverseKey]inverseOutcome),
		}
	}
	undo := pending.compensation
	undo.after = after
	undo.attempted = false
	undo.err = nil
	undo.restored = nil
	undo.reactorRestored = false
	for _, participant := range affected {
		undo.affected[participant.proc.Name()] = participant
	}
}

// compensateReload holds transaction exclusion throughout restoration. A child
// rejection returns ownership to its predecessor, including a predecessor whose
// outer caller already rejected it while the child was still pending.
func (s *Server) compensateReload(ctx context.Context) error {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if pending == nil || s.txLock.configOwner != pending {
		return nil
	}
	for pending != nil {
		pending.mu.Lock()
		undo, previous := pending.compensation, pending.previous
		finished := pending.finished
		accepted := finished && pending.accepted
		pending.mu.Unlock()
		if accepted {
			return errors.New("candidate is active; accepted reload cannot be aborted")
		}
		if undo != nil {
			if !undo.attempted {
				undo.attempted = true
				undo.err = s.restoreReload(pending, undo)
			}
			// Always revert candidate management state (SSH credentials, access
			// lists, listeners) even when restoreReload returned early on error,
			// so rejected management credentials never remain live.
			if mgmtErr := pending.runManagementUndo(ctx); mgmtErr != nil {
				undo.err = errors.Join(undo.err, fmt.Errorf("restore management plane: %w", mgmtErr))
			}
			if undo.err != nil {
				s.txLock.mu.Lock()
				s.txLock.pendingCompensation = pending
				s.txLock.mu.Unlock()
				return &transaction.IncompleteRollbackError{Cause: fmt.Errorf("restore committed configuration: %w", undo.err)}
			}
		} else if err := pending.runManagementUndo(ctx); err != nil {
			return &transaction.IncompleteRollbackError{Cause: fmt.Errorf("restore management plane: %w", err)}
		}
		s.txLock.mu.Lock()
		if s.txLock.pendingCompensation == pending {
			s.txLock.pendingCompensation = nil
		}
		s.txLock.configOwner = previous
		s.txLock.mu.Unlock()
		s.appliedGen.Add(1)
		if finished {
			pending.complete(false)
		}
		if previous == nil {
			return nil
		}
		previous.mu.Lock()
		rejected := previous.finished && !previous.accepted
		previous.mu.Unlock()
		if !rejected {
			return nil
		}
		pending = previous
	}
	return nil
}

func (s *Server) retryReloadCompensation() error {
	pending := s.txLock.pendingCompensation
	// refuse-by-default: guards reloadConfig -- no failed reload compensation is pending when pendingCompensation is nil
	if pending == nil {
		return nil
	}
	pending.mu.Lock()
	pending.compensation.attempted = false
	pending.mu.Unlock()
	return s.compensateReload(context.WithValue(s.Context(), reloadAcceptanceKey{}, pending))
}

// A rejected ancestor waits for the newer pending scope to settle. Acceptance
// of that newer tree resolves the ancestor; rejection restores its ownership.
func (s *Server) reloadScopePendingBehind(scope *reloadAcceptance) bool {
	for current := s.txLock.configOwner; current != nil && current != scope; {
		current.mu.Lock()
		previous := current.previous
		current.mu.Unlock()
		if previous == scope {
			return true
		}
		current = previous
	}
	return false
}

func (s *Server) restoreReload(pending *reloadAcceptance, undo *reloadCompensation) error {
	defer s.beginConfigReturn()()
	diff, pluginDiff := config.DiffConfigViews(undo.after, undo.before)
	if len(diff.Added) == 0 && len(diff.Removed) == 0 && len(diff.Changed) == 0 {
		if err := s.reactor.RestoreCreatedPeers(undo.before, undo.created); err != nil {
			return err
		}
		s.setRunningSelection(undo.beforeSelection, undo.hasBeforeSelection)
		s.SetBusConfig(undo.beforeBusConfig)
		s.SetBusConfigTree(undo.beforeBusTree)
		s.RefreshDeliveryGraph()
		s.txLock.configTransactions = maps.Clone(undo.beforeTransactions)
		return errors.Join(pending.runManagementUndo(pending.lifetime), s.restoreOriginalJournals(pending, undo, undo.before, nil), pending.completeBatchesBounded(false))
	}
	if undo.restored == nil {
		restoreCtx, _ := s.newReloadAcceptance(pending.lifetime, pending.schema, pending.schemaErr)
		restoring, _ := restoreCtx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
		s.seedReloadTransactions(restoreCtx)
		for name := range pending.operationOwners() {
			delete(restoring.transactions, name)
			if txID, ok := undo.beforeTransactions[name]; ok {
				if restoring.transactions == nil {
					restoring.transactions = make(map[string]string)
				}
				restoring.transactions[name] = txID
			}
		}
		// One schedule restarts the owners the reload removed and replays the
		// retained owners' original journals under one rollback deadline: a
		// removed owner starts after the retained undo it depends on and before
		// the retained undo that depends on it (reload_recovery_schedule.go).
		// Ordinary coarse services still restore below, after every original
		// inverse. Source eligibility MUST remain held until old filters
		// acknowledge.
		if err := s.restoreOriginalJournals(pending, undo, undo.before, slices.Sorted(maps.Keys(diff.Added))); err != nil {
			return errors.Join(err, restoring.finishWithLock(false, false))
		}
		var affected []affectedPlugin
		pm := s.procManager.Load()
		operationOwners := pending.operationOwners()
		retainedRoots := pending.registeredOperationRoots()
		for _, participant := range undo.affected {
			if operationOwners[participant.proc.Name()] {
				for _, decl := range participant.proc.Registration().ConfigOperations {
					if !decl.Decompose {
						continue
					}
					entries, err := config.DeclaredRootEntries(undo.after, undo.before, []string{decl.Root})
					if err != nil {
						return errors.Join(err, restoring.finishWithLock(false, false))
					}
					for i := range entries {
						retainedRoots[entries[i].Key()] = true
					}
				}
				continue
			}
			current := participant.proc
			if pm != nil {
				if replacement := pm.GetProcess(current.Name()); replacement != nil {
					current = replacement
				}
			}
			if s.pluginRemovalPending(current) {
				continue
			}
			participant.proc = current
			sections, projected, err := reloadConfigSections(pending.schema.Projection(current.Name()), undo.after, undo.before, pluginDiff, current.Registration())
			if err != nil {
				return errors.Join(err, restoring.finishWithLock(false, false))
			}
			participant.sections = sections
			participant.projected = projected
			affected = append(affected, participant)
		}
		// Restore the pre-reload bus config and tree before running reverse
		// transactions and reactor reconciliation so peer dissemination owners
		// and RIB policies are evaluated against the restored bus rules.
		s.SetBusConfig(undo.beforeBusConfig)
		s.SetBusConfigTree(undo.beforeBusTree)
		restoreCtx = context.WithValue(restoreCtx, retainedOperationRootsKey{}, retainedRoots)
		restoreCtx = transaction.WithReloadOrigin(restoreCtx, transaction.ReloadOrigin{Cause: transaction.ReloadRejected})
		if err := s.runTxCoordinator(restoreCtx, affected, pluginDiff, undo.after, undo.before); err != nil {
			return errors.Join(err, restoring.finishWithLock(false, false))
		}
		undo.restored, _ = restoreCtx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	}
	if !undo.reactorRestored {
		// Before the reconcile, which removes a running peer the file lacks
		// unless it is marked created.
		if err := s.reactor.RestoreCreatedPeers(undo.before, undo.created); err != nil {
			return err
		}
		if err := s.reactor.ApplyConfigDiff(undo.before); err != nil {
			return err
		}
		undo.reactorRestored = true
	}
	removed := s.collectReloadStopProcesses(undo.after, undo.before, slices.Sorted(maps.Keys(diff.Added)), slices.Sorted(maps.Keys(diff.Removed)), undo.beforeSelection, undo.hasBeforeSelection)
	if len(removed) != 0 {
		pending.rejectBeforeStop(removed)
		stopped, err := s.stopForRestoration(removed)
		pending.retire(stopped)
		undo.restored.retire(stopped)
		if err != nil {
			return err
		}
	}
	// The restored config can hold a section again whose owner ran on as a
	// dependency while the rejected reload had it removed.
	s.reattributeAutoLoadReasons(undo.before)
	s.reactor.SetConfigTree(undo.before)
	s.setRunningSelection(undo.beforeSelection, undo.hasBeforeSelection)
	s.SetBusConfig(undo.beforeBusConfig)
	s.SetBusConfigTree(undo.beforeBusTree)
	s.RefreshDeliveryGraph()
	// And after SetConfigTree, which drops every created peer the tree declares.
	// A created peer the reconcile freed the address of, because the reload
	// had declared that address under another name, is rebuilt here.
	if err := s.reactor.RestoreCreatedPeers(undo.before, undo.created); err != nil {
		return err
	}
	undo.restored.mu.Lock()
	s.txLock.configTransactions = undo.restored.transactions
	undo.restored.mu.Unlock()
	pending.mu.Lock()
	undo.after = undo.before
	pending.transactions = s.txLock.configTransactions
	pending.mu.Unlock()
	return errors.Join(pending.runManagementUndo(pending.lifetime), undo.restored.finishWithLock(true, false), pending.completeBatchesBounded(false))
}

// beginConfigReturn tells the reactor that the config now applied is an earlier
// one coming back, and answers the function that ends it. A reactor with no
// state that can stand in the way of an earlier config takes no part. The
// caller MUST hold the transaction lock, and MUST call the answer exactly once.
func (s *Server) beginConfigReturn() (end func()) {
	owner, ok := s.Reactor().(interface{ BeginConfigReturn() func() })
	if !ok {
		return func() {}
	}
	return owner.BeginConfigReturn()
}

// stopForRestoration stops the plugins in names, and answers the processes that are gone. When
// one refuses, those that stopped before it are in the answer too: a retry of the restoration
// finds them stopped, and cannot tell them from a plugin that crashed.
func (s *Server) stopForRestoration(names map[string]bool) ([]*process.Process, error) {
	pm := s.procManager.Load()
	if pm == nil {
		return nil, nil
	}
	var stopping []*process.Process
	for name := range names {
		if proc := pm.GetProcess(name); proc != nil {
			stopping = append(stopping, proc)
		}
	}
	err := s.stopCollectedProcesses(names)
	stopped := slices.DeleteFunc(stopping, func(proc *process.Process) bool {
		return pm.GetProcess(proc.Name()) == proc
	})
	return stopped, err
}

func (a *reloadAcceptance) operationOwners() map[string]bool {
	owners := make(map[string]bool)
	for _, batch := range a.operationBatches() {
		for i := range batch.operations {
			op := &batch.operations[i]
			participant := batch.participants[op.Owner]
			if a.ownsInverse(participant, op) {
				owners[op.Owner] = true
			}
		}
	}
	return owners
}

// registeredOperationRoots answers the roots, each with its network instance, whose committed operations a decomposer compiled
// into Ze answered, for the operations that a retained owner undoes from its original journal.
// Such an owner declares its operations without Decompose, because the registered decomposer
// answers for the root. An operation the caller passed in, such as a filter restore, says
// nothing about who decomposes its root.
func (a *reloadAcceptance) registeredOperationRoots() map[rpc.SectionKey]bool {
	roots := make(map[rpc.SectionKey]bool)
	for _, batch := range a.operationBatches() {
		for i := range batch.operations {
			op := &batch.operations[i]
			if batch.inputs[op.ID] {
				continue
			}
			if !a.ownsInverse(batch.participants[op.Owner], op) {
				continue
			}
			if _, registered := transaction.OperationDecomposerFor(op.Root); registered {
				roots[rpc.SectionKey{Root: op.Root, NetworkInstance: op.NetworkInstance}] = true
			}
		}
	}
	return roots
}

func (a *reloadAcceptance) completeBatchesBounded(accepted bool) error {
	ctx, cancel := context.WithTimeout(a.lifetime, reloadCompletionBudget)
	defer cancel()
	return a.completeBatches(ctx, accepted)
}

// reloadConfigSections answers the sections a reload delivers to one plugin.
// A plugin receives the roots of its registration that changed, and an empty
// section for a changed root the tree no longer holds, which is its deletion.
//
// A plugin that reads another root (reg.ConfigReads) receives every root of its
// registration whole as soon as one of them changed. Its verifier checks a
// relation across roots, as static and BGP check a named bfd-profile against
// the bfd section: a bgp edit must carry the bfd section to check against, and
// a bfd edit must reach BGP, with the bgp section, to be checked at all. A root
// absent from the tree that did not change is not delivered, so a reader is
// never told its own root was deleted.
//
// A root that crosses the list of network instances changes for each instance
// alone: when the block of one instance changed, or the table or interfaces of
// that instance, a plugin that reads no other root receives that instance only.
//
// The caller MUST pass the same endpoint plan for the forward and reverse
// transition. Inferred reads only invalidate the answer on a requested root.
func reloadConfigSections(plan *yang.ProjectionPlan, previous, tree map[string]any, diff *config.ConfigDiff, reg *plugin.PluginRegistration) ([]rpc.ConfigSection, map[rpc.SectionKey]transaction.DiffSection, error) {
	entries, err := config.DeclaredRootEntries(previous, tree, reg.WantsConfigRoots)
	if err != nil {
		return nil, nil, err
	}
	changed := make(map[rpc.SectionKey]bool)
	changedRoots := make(map[string]bool)
	for i := range entries {
		entry := &entries[i]
		if !entry.PlacementChanged && !rootHasChanges(diff, entry.Path) {
			continue
		}
		changed[entry.Key()] = true
		changedRoots[entry.Root] = true
	}
	var invalidated []string
	hasChanges := func(root string) bool { return rootHasChanges(diff, root) }
	for _, root := range reg.WantsConfigRoots {
		if plan == nil {
			continue
		}
		if changedRoots[root] {
			invalidated = append(invalidated, root)
			continue
		}
		if slices.ContainsFunc(plan.Reads(root), hasChanges) {
			invalidated = append(invalidated, root)
		}
	}
	if len(invalidated) > 0 {
		answers, err := config.BuildEndpointDiffs(plan, previous, tree, invalidated, nil)
		if err != nil {
			return nil, nil, err
		}
		for _, answer := range answers {
			changed[answer.Key()] = true
			changedRoots[answer.Root] = true
		}
	}
	if len(changed) == 0 {
		return nil, nil, nil
	}
	roots := reg.WantsConfigRoots
	if len(reg.ConfigReads) == 0 {
		roots = slices.DeleteFunc(slices.Clone(roots), func(root string) bool { return !changedRoots[root] })
	}
	sections, err := config.BuildReloadSections(plan, previous, tree, roots, changed)
	if err != nil {
		return nil, nil, err
	}
	if len(reg.ConfigReads) == 0 {
		sections = slices.DeleteFunc(sections, func(section rpc.ConfigSection) bool { return !changed[section.Key()] })
	}
	// ConfigReads can add unchanged sections to verify. Only changed roots
	// may contribute an effective diff to apply.
	var projected map[rpc.SectionKey]transaction.DiffSection
	for _, section := range sections {
		if section.Resolved == "" {
			continue
		}
		if !changed[section.Key()] {
			continue
		}
		if projected == nil {
			projected = make(map[rpc.SectionKey]transaction.DiffSection)
		}
		projected[section.Key()] = transaction.DiffSection{
			Root: section.Root, Resolved: section.Resolved,
			NetworkInstance: section.NetworkInstance, Table: section.Table, Interfaces: section.Interfaces,
		}
	}
	return sections, projected, nil
}
