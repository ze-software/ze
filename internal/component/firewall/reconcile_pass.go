// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- one call that changes an owner's tables and applies them
// Related: registry.go -- applyPass, which runs a reconcilePass
// Related: restore.go -- TableRestore, the restore a candidate can wait for

package firewall

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// candidateRule says which candidates stay registered after a pass that failed. An
// accepted candidate always does.
type candidateRule uint8

const (
	// keepAccepted keeps none. The firewall engine refuses the commit then, so its
	// tables are not the running config.
	keepAccepted candidateRule = iota
	// keepUnlessRefused keeps those that neither the verifier nor the dataplane refused.
	// They got no verdict, so they are unanswered until a later pass brings one.
	keepUnlessRefused
	// keepAlways registers them before the apply: a withdrawal, or a config to go back to.
	keepAlways
)

// reconcilePass is what one applyPass does beside applying the registered tables.
type reconcilePass struct {
	flush         bool   // Take the tables of every owner away first (FlushAllTables).
	only          string // Do nothing unless this backend is the active one. Empty means any backend.
	reapply       bool   // True for ReapplyBackend so failures without waiting links still raise doctor-firewall-reapply.
	isConfigApply bool   // True for the firewall engine's startup or commit apply passes.

	// candidate holds the desired set of each owner it names, in place of the
	// registered one. Its table names MUST have passed verifyTableOwner.
	candidate map[string][]Table
	keep      candidateRule

	// again names owners whose registered tables become the candidate. readAgain takes
	// them when the pass is applied or queued, so a set applied since is not undone.
	again []string

	// applyMerged records what it merged: the set of each owner, and the registry
	// revision they are from.
	desired  map[string][]Table
	revision uint64

	// fallback holds, in the second try of a refused pass, the accepted set of each
	// owner whose registered one got no verdict. Nil in the first try.
	fallback map[string][]Table

	// wentBack says that the pass took an unanswered set of a candidate's owner out of
	// the registry. The dataplane can hold that set.
	wentBack bool

	// doubts is what the binding of the tables that the dataplane took could not tell. Nil
	// when it took none.
	doubts *deviceDoubts

	// Link-hold and not-ready tracking captured by applyMerged and consumed by applyOnce.
	backendName               string
	configAcceptedBefore      bool
	configRefusedWithoutPrior bool
	notReady                  bool
	linkHold                  LinkHoldBackend
	raiseErr                  error
	releasedLinks             []string
	waitingAfter              []string
}

// readAgain makes the registered tables of the again owners the candidate. The caller
// MUST hold tableRegistry.mu.
func (p *reconcilePass) readAgain() {
	if len(p.again) == 0 {
		return
	}
	p.candidate = make(map[string][]Table, len(p.again))
	for _, owner := range p.again {
		p.candidate[owner] = tableRegistry.owners[owner]
	}
}

// keeps reports whether the candidate stays registered after the pass answered.
// reachedApply says that the answer came from Backend.Apply.
func (p *reconcilePass) keeps(result ReconcileResult, err error, reachedApply bool) bool {
	if result == ReconcileApplied {
		return true
	}
	if err == nil {
		return false
	}
	if p.keep != keepUnlessRefused {
		return false
	}
	if errors.Is(err, errTableRestoreOwnsBackend) {
		return false // The restore decides these tables (queueCandidate).
	}
	return !refusedTables(err, reachedApply)
}

// refusedTables reports whether err is a verdict against the tables of a pass: the
// verifier or the dataplane refused them, or the dataplane lost them.
func refusedTables(err error, reachedApply bool) bool {
	if err == nil {
		return false
	}
	if !reachedApply {
		_, refused := errors.AsType[*backendVerifierError](err)
		return refused
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return true
	}
	if errors.Is(err, ErrKernelTimeout) {
		return false
	}
	return !errors.Is(err, ErrApplyUnconfirmed)
}

// applyOnce runs pass, and stores in the registry what its answer says. When the pass is
// refused and another owner has an unanswered set, it tries once more with the accepted
// set of that owner. So a set that nobody accepted fails no pass but its own. The caller
// MUST hold reconcileMu.
func applyOnce(pass *reconcilePass, seen *passReport) (ReconcileResult, error) {
	first := seen.next()
	result, err := applyMerged(pass, first)
	reached := first.result != ""
	fellBack := false
	if refusedTables(err, reached) && pass.fallBack() {
		second := seen.next()
		refusal := err
		result, err = applyMerged(pass, second)
		reached = second.result != ""
		if err == nil && result == ReconcileApplied {
			seen.refusal = refusal
			fellBack = true
		} else if errors.Is(refusal, sdk.ErrRunningConfigLost) {
			err, reached = refusal, true // A plain refusal now does not bring the lost tables back.
		}
	}
	if pass.doubts != nil {
		seen.doubts = pass.doubts
	}
	seen.dropped = append(seen.dropped, pass.settle(result, err, reached)...)
	if fellBack {
		seen.releasedLinks = pass.releasedLinks
		seen.waitingLinks = pass.waitingAfter
		seen.configRefusedWithoutPrior = pass.configRefusedWithoutPrior
	}
	reportLinkHoldOutcome(pass, result, err, reached, seen.refusal, fellBack)
	recordPassReports(pass, seen, result, err, reached)
	if log := loggerPtr.Load(); log.Enabled(context.Background(), slog.LevelDebug) {
		log.Debug("firewall: apply pass completed",
			"owners", passCandidateOwners(pass),
			"result", result,
			"is-config-apply", pass.isConfigApply,
			"err", err,
		)
	}
	return result, err
}

func passCandidateOwners(pass *reconcilePass) string {
	if pass.flush {
		return "flush"
	}
	if len(pass.candidate) == 0 {
		if pass.reapply {
			return "reapply"
		}
		return "all"
	}
	owners := slices.Sorted(maps.Keys(pass.candidate))
	var tb textbuf.Buffer
	return tb.Join(owners, ",").String()
}

func reportLinkHoldOutcome(
	pass *reconcilePass,
	result ReconcileResult,
	err error,
	reached bool,
	refusal error,
	fellBack bool,
) {
	if pass.linkHold == nil {
		return
	}
	if pass.flush {
		return
	}
	outcome := LinkHoldPassOutcome{
		Result:                    result,
		Err:                       err,
		RaiseErr:                  pass.raiseErr,
		ReachedApply:              reached,
		IsConfigApply:             pass.isConfigApply,
		HasPriorAcceptedConfig:    pass.configAcceptedBefore,
		FellBack:                  fellBack,
		ConfigRefusedWithoutPrior: pass.configRefusedWithoutPrior,
	}
	if pass.configRefusedWithoutPrior && outcome.Err == nil {
		outcome.Err = refusal
	}
	pass.linkHold.OnLinkHoldApplyOutcome(outcome)
}

func recordPassReports(pass *reconcilePass, seen *passReport, result ReconcileResult, err error, reached bool) {
	if pass.notReady {
		seen.clearPending = false
		seen.pendingFailure = &pendingFirewallReport{
			backend:      pass.backendName,
			waitingLinks: pass.waitingAfter,
		}
		return
	}
	if result == ReconcileApplied && err == nil && reached && !pass.flush {
		seen.clearPending = true
		if pass.isConfigApply && !pass.configRefusedWithoutPrior {
			seen.clearConfigLateRefusal = true
		}
		if pass.raiseErr == nil {
			if !pass.configRefusedWithoutPrior {
				seen.clearReapply = true
				seen.reapplyFailure = nil
			}
			return
		}
	}
	if result == ReconcileQueued && err == nil {
		return
	}
	if err == nil && !reached {
		return
	}
	if pass.flush {
		return
	}
	cause := err
	if cause == nil {
		cause = pass.raiseErr
	}
	if cause == nil {
		return
	}
	var waiting []string
	var disconnected bool
	if pass.linkHold != nil {
		waiting = pass.linkHold.WaitingLinkNames()
		disconnected = pass.linkHold.IsLinkHoldDisconnected(cause)
	}
	if err != nil && reached && !disconnected {
		seen.clearPending = true
	}
	if len(waiting) > 0 {
		if disconnected {
			return
		}
		if !reached {
			if !pass.isConfigApply {
				if !pass.configAcceptedBefore {
					return
				}
			}
		}
		seen.clearReapply = false
		seen.reapplyFailure = &reapplyFailureReport{
			backend:       pass.backendName,
			waitingLinks:  waiting,
			cause:         cause,
			missingAnswer: IsMissingAnswer(cause),
		}
		return
	}
	if !pass.reapply {
		return
	}
	backend := pass.only
	if backend == "" {
		backend = pass.backendName
	}
	seen.clearReapply = false
	seen.reapplyFailure = &reapplyFailureReport{
		backend:       backend,
		cause:         cause,
		missingAnswer: IsMissingAnswer(cause),
	}
}

// fallBack prepares the second try of a refused pass, and reports whether there is one:
// another owner has a set that got no verdict.
func (p *reconcilePass) fallBack() bool {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	fallback := make(map[string][]Table)
	for owner, stored := range tableRegistry.unanswered {
		if stored > p.revision {
			continue // Newer than what this pass applied.
		}
		if _, judged := p.candidate[owner]; judged {
			continue
		}
		if _, applied := p.desired[owner]; applied {
			fallback[owner] = tableRegistry.accepted[owner]
		}
	}
	if len(fallback) == 0 {
		return false
	}
	p.fallback = fallback
	return true
}

// settle stores in the registry what the answer of the pass says, and answers the sets
// it took out of it for another owner.
//
// A restore can have reserved a candidate's owner meanwhile. It has merged nothing yet,
// because it needs reconcileMu, and the set stored here is the one it goes back to.
func (p *reconcilePass) settle(result ReconcileResult, err error, reachedApply bool) []droppedSet {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	if result == ReconcileQueued {
		if !p.flush && p.keep != keepAlways {
			for owner, tables := range p.candidate {
				storeTables(owner, tables)
				markUnanswered(owner)
			}
		}
		if !p.flush && p.isConfigApply {
			tableRegistry.configRegistered = true
		}
		return nil
	}
	switch {
	case p.keeps(result, err, reachedApply):
		for owner, tables := range p.candidate {
			storeTables(owner, tables)
			if err != nil {
				markUnanswered(owner)
			}
		}
		if p.isConfigApply {
			tableRegistry.configRegistered = true
		}
	case p.keep == keepUnlessRefused && refusedTables(err, reachedApply):
		for owner := range p.candidate {
			if _, registered := tableRegistry.owners[owner]; !registered {
				continue // It has none, or a flush keeps them until the engine starts again.
			}
			accepted, known := tableRegistry.accepted[owner]
			_, marked := tableRegistry.unanswered[owner]
			if marked {
				p.wentBack = true
			} else if !known {
				continue // RegisterTables stored a set that no pass applied, and it stays.
			}
			storeTables(owner, accepted)
		}
	}
	if result == ReconcileApplied && err == nil && reachedApply {
		return p.settleAccepted()
	}
	return nil // No dataplane accepted these tables.
}

// settleAccepted moves the fallback owners back to their accepted sets, records what the
// dataplane accepted, and answers the sets it took out. The caller MUST hold
// tableRegistry.mu.
func (p *reconcilePass) settleAccepted() []droppedSet {
	var dropped []droppedSet
	for owner, accepted := range p.fallback {
		stored, marked := tableRegistry.unanswered[owner]
		if !marked {
			continue // The owner changed its set during this pass.
		}
		if stored > p.revision {
			continue // It did, and the new set got no verdict either.
		}
		dropped = append(dropped, droppedSet{owner: owner, tables: tableRegistry.owners[owner]})
		storeTables(owner, accepted)
	}
	confirmTables(p.desired, p.revision)
	return dropped
}

// confirmTables records that the dataplane accepted desired, which the registry held at
// revision. The caller MUST hold tableRegistry.mu.
func confirmTables(desired map[string][]Table, revision uint64) {
	for owner, tables := range desired {
		if _, registered := tableRegistry.owners[owner]; !registered {
			continue // Withdrawn, now or meanwhile.
		}
		tableRegistry.accepted[owner] = tables
		if tableRegistry.unanswered[owner] <= revision {
			delete(tableRegistry.unanswered, owner)
		}
	}
}

// putBackTables applies the registered tables of owners again after a change of them that
// failed. Unlike Reconcile, it answers an error when these very tables are refused, also
// when they got no verdict before. The registry keeps them.
func putBackTables(owners ...string) (ReconcileResult, error) {
	result, err := applyPass(reconcilePass{again: owners, keep: keepAccepted})
	if errors.Is(err, errTableRestoreOwnsBackend) {
		setLastQueuedReason(QueuedRestore)
		return ReconcileQueued, nil
	}
	return result, err
}

// markUnanswered notes that the set just stored for owner got no verdict. A withdrawal
// needs none. The caller MUST hold tableRegistry.mu.
func markUnanswered(owner string) {
	if _, registered := tableRegistry.owners[owner]; registered {
		tableRegistry.unanswered[owner] = tableRegistry.revision
	}
}

// storeTables is RegisterTables for table names that are verified. The caller MUST
// hold tableRegistry.mu.
func storeTables(owner string, tables []Table) {
	tableRegistry.revision++
	// The owner's newest word replaces what a flush kept for it, a withdrawal
	// included: a later engine start MUST NOT bring back tables it gave up.
	delete(tableRegistry.flushed, owner)
	delete(tableRegistry.unanswered, owner)
	if tables == nil {
		delete(tableRegistry.owners, owner)
		delete(tableRegistry.accepted, owner)
		return
	}
	tableRegistry.owners[owner] = tables
}

func storeCandidate(candidate map[string][]Table) {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	for owner, tables := range candidate {
		storeTables(owner, tables)
	}
}

// queueCandidate registers the candidate of a pass that a filter restore keeps from the
// kernel. It got no verdict, but a set to go back to stays whatever a later pass says.
// When the restore replaces the tables of one of its owners, it registers none and
// answers errTableRestoreOwnsBackend: the restore decides those tables.
func queueCandidate(pass *reconcilePass) error {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	pass.readAgain()
	if restore := tableRegistry.restore; restore != nil {
		for owner := range pass.candidate {
			if restore.owners[owner] {
				return errTableRestoreOwnsBackend
			}
		}
	}
	for owner, tables := range pass.candidate {
		storeTables(owner, tables)
		if pass.keep != keepAlways {
			markUnanswered(owner)
		}
	}
	if pass.isConfigApply {
		tableRegistry.configRegistered = true
	}
	return nil
}

// queueBehindRestore is queueCandidate while the restore cannot settle. It answers
// false when the restore has settled: the reconcile that follows a restore can have
// run by then, and no other one would apply a candidate queued now.
func queueBehindRestore(pass *reconcilePass) (bool, error) {
	restoreWriters.Lock()
	defer restoreWriters.Unlock()
	if restoreWriters.restore == nil {
		return false, nil
	}
	return true, queueCandidate(pass)
}

// applyObservation is what observeApply reports about one apply. result stays empty
// until Apply is entered, which keeps a pass that ended before it (no backend, an
// autoload failure, a verifier refusal) out of the histogram: no reconcile was
// attempted, so there is nothing to record.
type applyObservation struct {
	start  time.Time
	result string
	err    error
}

func (o *applyObservation) report() {
	if o.result != "" {
		observeApply(time.Since(o.start), o.result, o.err)
	}
}

// droppedSet is an unanswered set that a later pass refused.
type droppedSet struct {
	owner  string
	tables []Table
}

// passReport collects what one applyPass reports after it released reconcileMu.
type passReport struct {
	applies                   []*applyObservation
	dropped                   []droppedSet
	refusal                   error // Why dropped was refused or went unanswered.
	releasedLinks             []string
	waitingLinks              []string
	configRefusedWithoutPrior bool
	clearPending              bool
	pendingFailure            *pendingFirewallReport
	clearConfigLateRefusal    bool
	clearReapply              bool
	reapplyFailure            *reapplyFailureReport
	doubts                    *deviceDoubts // Of the last tables that the dataplane took.
}

func (r *passReport) next() *applyObservation {
	seen := &applyObservation{}
	r.applies = append(r.applies, seen)
	return seen
}

func (r *passReport) report() {
	for _, seen := range r.applies {
		seen.report()
	}
	if r.clearPending {
		clearPendingFirewall()
	} else if r.pendingFailure != nil {
		raisePendingFirewall(r.pendingFailure)
	}
	if r.clearConfigLateRefusal {
		clearConfigLateRefusal()
	}
	if r.clearReapply {
		clearReapplyFailure()
	} else if r.reapplyFailure != nil {
		raiseReapplyFailure(r.reapplyFailure)
	}
	r.doubts.report()
	for _, set := range r.dropped {
		reportLateRefusal(set, r.refusal, r.releasedLinks, r.waitingLinks, r.configRefusedWithoutPrior)
	}
}

const configLateRefusalGenericFix = "correct the configuration and commit before Ze restarts. The saved configuration still holds the refused rules, and Ze does not start with them"

// reportLateRefusal tells the operator that Ze gave up tables of an owner that was told
// they were only not confirmed. That owner is not the caller, so no answer says it.
func reportLateRefusal(set droppedSet, refusal error, releasedLinks, waitingLinks []string, configRefusedWithoutPrior bool) {
	if set.owner == ConfigRoot {
		reportConfigLateRefusal(set.tables, refusal, releasedLinks, waitingLinks, configRefusedWithoutPrior)
		return
	}
	const fix = "correct what the error names in the configuration of that owner, then commit; ze show firewall ruleset lists what is active"
	names := make([]string, 0, len(set.tables))
	for i := range set.tables {
		names = append(names, set.tables[i].Name)
	}
	slices.Sort(names)
	tables := strings.Join(names, ", ")
	causeText := CauseOf(refusal).Error()
	if IsMissingAnswer(refusal) {
		loggerPtr.Load().Error("firewall: the dataplane gave no answer while applying unconfirmed tables, so Ze took them out and the owner has its last accepted tables",
			"owner", set.owner, "tables", tables, "error", refusal,
			"code", codeDoctorFirewallLateRefusal, "fix", fix)
		report.RaiseErrorFix(reportSourceFirewall, codeDoctorFirewallLateRefusal, set.owner,
			report.FitMessage("the dataplane gave no answer while applying the unconfirmed tables "+tables+" of "+set.owner+
				", so Ze took them out and the previous tables are active: "+causeText), fix)
		return
	}
	loggerPtr.Load().Error("firewall: tables that the firewall had not confirmed were refused, so Ze took them out and the owner has its last accepted tables",
		"owner", set.owner, "tables", tables, "error", refusal,
		"code", codeDoctorFirewallLateRefusal, "fix", fix)
	report.RaiseErrorFix(reportSourceFirewall, codeDoctorFirewallLateRefusal, set.owner,
		report.FitMessage("the firewall refused the tables "+tables+" of "+set.owner+
			", which it had not confirmed before, and Ze took them out: "+causeText), fix)
}

func reportConfigLateRefusal(tables []Table, refusal error, releasedLinks, waitingLinks []string, withoutPrior bool) {
	names := make([]string, 0, len(tables))
	for i := range tables {
		names = append(names, strings.TrimPrefix(tables[i].Name, tableNamePrefix))
	}
	slices.Sort(names)
	tableList := strings.Join(names, ", ")

	fix := configLateRefusalGenericFix
	if tableList != "" {
		candidateFix := "correct table " + tableList + " in the configuration and commit before Ze restarts. The saved configuration still holds the refused rules, and Ze does not start with them"
		if len(candidateFix) <= report.FixMax {
			fix = candidateFix
		}
	}

	var lead string
	if IsMissingAnswer(refusal) {
		lead = "VPP gave no answer while applying the firewall that was committed while it was not connected"
	} else {
		lead = "VPP refused the firewall that was committed while it was not connected"
	}
	causeText := CauseOf(refusal).Error()
	if tableList == "" {
		lead += ": " + causeText
	} else {
		lead += ": table " + tableList + ": " + causeText
	}

	var tail string
	if withoutPrior {
		if len(waitingLinks) > 0 {
			tail = ". No previous firewall was accepted, so these links stay down: " + strings.Join(waitingLinks, ", ") + "."
		} else {
			tail = ". No previous firewall was accepted."
		}
	} else {
		if len(releasedLinks) > 0 {
			tail = ". The previous firewall is in VPP, and these links are up with it: " + strings.Join(releasedLinks, ", ") + "."
		} else {
			tail = ". The previous firewall is in VPP."
		}
	}

	msg := lead + tail
	loggerPtr.Load().Error(msg,
		"owner", ConfigRoot, "tables", tableList, "error", refusal,
		"code", codeDoctorFirewallLateRefusal, "fix", fix)
	report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallLateRefusal, ConfigRoot,
		report.FitMessage(msg), fix)
}
