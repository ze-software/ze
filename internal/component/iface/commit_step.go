// Design: docs/features/interfaces.md -- a commit fails on the first answer VPP does not give
// Related: backend.go -- CommitView, the view of a backend that one step works on
// Related: config_apply.go -- applyConfigPass, the step that applies a config, and owedApply
// Related: instance_undo.go -- configUndo, which gives the earlier config back
// Related: commit_hold.go -- finishUndo, the undo of an operation that got no answer
// Related: register.go -- runEngine, which opens a step for each operation

package iface

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// commitStep is one step of a commit: the read of the verify, the planning, one
// operation, the apply, or a reconcile. Many reads of a step hide their error, so
// the step asks its view at the end whether the data plane answered everything.
//
// The caller MUST call close when the step ends. NOT safe for concurrent use.
type commitStep struct {
	// backend is what the step sends its requests to: view, or the backend
	// itself when that one has no view (the Linux kernel).
	backend Backend
	view    CommitView
	// epoch is dataplaneEpoch when the step began.
	epoch uint64
}

// dataplaneEpoch counts the data-plane processes that lost what Ze made. The
// undo of a step compares it, because a backend that was replaced after a
// reconnect cannot tell any more which process it programmed.
var dataplaneEpoch atomic.Uint64

// openCommitStep begins a step on b, which can be nil.
func openCommitStep(b Backend) *commitStep {
	step := &commitStep{backend: b, epoch: dataplaneEpoch.Load()}
	if viewed, ok := b.(CommitViewBackend); ok {
		step.view = viewed.OpenCommitView()
		step.backend = step.view
	}
	return step
}

// close ends the step. The backend stays open, and undo can open the step again.
func (s *commitStep) close() {
	if s.view == nil {
		return
	}
	if err := s.view.Close(); err != nil {
		loggerPtr.Load().Warn("iface config: a step of the commit did not end cleanly",
			"err", err, "code", report.CodeInternalDefect, "fix", exampleShowErrors)
		report.RaiseErrorFix(reportSourceIface, report.CodeInternalDefect, "commit step",
			report.FitMessage("A step of an interface commit did not end cleanly: "+err.Error()), exampleShowErrors)
	}
}

// missing answers the first request of the step that got no answer, or nil.
func (s *commitStep) missing() error {
	if s.view == nil {
		return nil
	}
	return s.view.MissingAnswer()
}

// withMissing puts the missing answer of the step in front of errs, unless the
// first of them is one already. It is the cause of what failed after it.
func (s *commitStep) withMissing(errs []error) []error {
	missing := s.missing()
	if missing == nil {
		return errs
	}
	if len(errs) > 0 && isMissingAnswer(errs[0]) {
		return errs
	}
	return slices.Concat([]error{missing}, errs)
}

// judgeRead answers err, or the operator error for a missing answer, for a step
// that only reads.
func (s *commitStep) judgeRead(prefix string, err error) error {
	if missing := s.missing(); missing != nil {
		return missingAnswerError(prefix, missing, whyUnchanged)
	}
	return err
}

// undo undoes what journal holds, and answers each failure, errUndoUnfinished
// among them when the data plane did not answer all of it. The caller MUST read
// missing before it. ran is false when another data-plane process is connected
// now: that one holds nothing of the step, so it is sent nothing.
func (s *commitStep) undo(journal *sdk.Journal) (errs []error, ran bool) {
	if s.view == nil {
		return journal.Rollback(), true
	}
	sameProcess := s.epoch == dataplaneEpoch.Load() && s.view.BeginUndo()
	if !sameProcess {
		journal.Discard()
		return nil, false
	}
	errs = journal.Rollback()
	if missing := s.view.MissingAnswer(); missing != nil {
		errs = append(errs, fmt.Errorf("%w: %w", errUndoUnfinished, missing))
	}
	return errs, true
}

// finish ends an operation that answered journal and err. A missing answer fails
// it, whatever the operation made of it, and undoes what it did. The undo of an
// operation that succeeded opens the step again.
func (s *commitStep) finish(prefix string, journal *sdk.Journal, err error) (*sdk.Journal, error) {
	defer s.close()
	missing := s.missing()
	if missing == nil {
		if err != nil {
			return nil, err
		}
		return s.undoable(journal)
	}
	if journal == nil {
		return nil, missingAnswerError(prefix, missing, whyUndone)
	}
	cause := missing
	undone, _ := s.undo(journal)
	for _, undoErr := range undone {
		if !isUndoUnfinished(undoErr) {
			// As text: the kind of the undo's error must not change what cause says of VPP.
			cause = fmt.Errorf("%w; undo: %s", cause, undoErr.Error())
		}
	}
	return nil, missingAnswerError(prefix, withUnfinished(cause, undone), whyUndone)
}

// undoable answers the journal that undoes journal on the step opened again.
func (s *commitStep) undoable(journal *sdk.Journal) (*sdk.Journal, error) {
	if s.view == nil {
		return journal, nil
	}
	outer := sdk.NewJournal()
	err := outer.Record(changeNothing, func() error {
		defer s.close()
		errs, _ := s.undo(journal)
		return errors.Join(errs...)
	})
	return outer, err
}

// changeNothing is the apply half of a journal entry whose change was made already.
// refuse-by-default: guards applyBackendStep -- it is no check, and the caller answers the error of the change itself
func changeNothing() error { return nil }

// isMissingAnswer reports whether err says that the data plane gave no answer:
// it stayed silent, or Ze has no connection to it. A refusal is an answer.
func isMissingAnswer(err error) bool {
	return errors.Is(err, ErrBackendTimeout) || errors.Is(err, ErrBackendNotConnected)
}

// madeUnanswered reports whether a create that answered err can have made the
// device all the same. The undo then deletes it, when it is there. existed says
// that the device was there before, so that it is not deleted.
func madeUnanswered(err error, existed bool) bool {
	return !existed && isMissingAnswer(err)
}

// errUndoUnfinished marks an undo that the data plane did not answer.
var errUndoUnfinished = errors.New("VPP can still hold a part of the commit until the undo is over")

func isUndoUnfinished(err error) bool { return errors.Is(err, errUndoUnfinished) }

// withUnfinished answers cause, marked when errs say that its undo is not over.
func withUnfinished(cause error, errs []error) error {
	if isUndoUnfinished(cause) {
		return cause
	}
	if !slices.ContainsFunc(errs, isUndoUnfinished) {
		return cause
	}
	return fmt.Errorf("%w; %w", cause, errUndoUnfinished)
}

// whyUndone and whyUnchanged end the reason of missingAnswerError.
const (
	whyUndone    = "the commit is undone as far as VPP answers"
	whyUnchanged = "Ze changed no interface"
)

// missingAnswerError is what the operator reads when cause, a missing answer,
// failed a step of a commit. after is whyUndone or whyUnchanged.
func missingAnswerError(prefix string, cause error, after string) error {
	if errors.Is(cause, ErrBackendTimeout) {
		why := "Ze does not know if VPP made the change, and " + after
		if after == whyUnchanged {
			why = after
		}
		return opererr.Wrap(cause, prefix+": VPP did not answer within the limit", why,
			"ze show doctor, then commit again when VPP answers")
	}
	return opererr.Wrap(cause, prefix+": Ze has no connection to VPP",
		"VPP stopped answering, or is starting again, and "+after,
		"ze show doctor, then commit again when Ze is connected to VPP")
}

// The seconds that the plugin works by itself in a commit, without the wait for
// an answer that does not come.
const (
	verifyWorkSeconds = 2
	applyWorkSeconds  = 10
)

// commitBudgets answers the seconds that the plugin declares for the verify and
// for the apply. They leave room for one missing answer, and the apply for a
// second one in its undo, so that a commit fails with the error that names VPP
// and not with a missed deadline. The plugin declares them before it knows which
// backend the config selects. A build whose backends have no limit adds nothing.
func commitBudgets() (verify, apply int) {
	limit, limited := BackendReplyLimit()
	if !limited {
		return verifyWorkSeconds, applyWorkSeconds
	}
	wait := int((limit + time.Second - 1) / time.Second)
	return verifyWorkSeconds + wait, applyWorkSeconds + 2*wait
}

// oweUndo records that before is owed to the data plane, which refused reached:
// the next connection, or the next commit, takes refused back. before is nil when
// no config ran, and then an empty one is owed.
func oweUndo(before, refused *ifaceConfig) {
	refused.setSpared(refused.held, true)
	applyMu.Lock()
	defer applyMu.Unlock()
	oweUndoLocked(before, refused)
}

// oweUndoLocked is oweUndo without the mark on refused. MUST be called with applyMu
// held.
//
// When an apply is owed already, the data plane still holds what that one is measured
// against. When that one ends an undo too, it keeps its refused config: endOwedUndo runs
// before a commit, so a commit that comes while it is owed was deferred and sent nothing.
func oweUndoLocked(before, refused *ifaceConfig) {
	if before == nil {
		before = &ifaceConfig{Backend: refused.Backend}
	}
	next := deferredApply{cfg: before, previous: before, refused: refused}
	if owedApply.cfg != nil {
		next.previous, next.restart = owedApply.previous, owedApply.restart
	}
	if owedApply.refused != nil {
		next.refused = owedApply.refused
	}
	owedApply = next
	addressesOwed.followOwedApply()
}

// endOwedUndo ends the undo that a refused commit left owed, if there is one, before
// cfg is measured against the running config. Without it, what the refused commit
// changed would count as unchanged, or as unknown to Ze. So one refused config at most
// is owed. A commit that changes the backend leaves the undo: the old backend goes.
// errs and deferred are those of payOwedApply. MUST be called with applyMu held.
func endOwedUndo(cfg *ifaceConfig, b Backend) (errs []error, deferred bool) {
	owed := owedApply
	if owed.refused == nil {
		return nil, false
	}
	if cfg.changesBackend(owed.cfg) {
		return nil, false
	}
	if errs, deferred = payOwedApply(b); len(errs) > 0 {
		return errs, false
	}
	if deferred {
		return nil, true
	}
	if owed.restart {
		notifyDataplaneRestored() // It also put back what a VPP restart lost.
	}
	return nil, false
}

// settleOwedUndo is endOwedUndo for a commit of next, before the first change of any of
// its operations. next is nil when the commit has no interface config.
func settleOwedUndo(next *ifaceConfig, b Backend) error {
	// refuse-by-default: guards endOwedUndo -- a commit with no interface config changes no interface
	if next == nil {
		return nil
	}
	// refuse-by-default: guards endOwedUndo -- with no backend the commit itself is refused after this
	if b == nil {
		return nil
	}
	applyMu.Lock()
	defer applyMu.Unlock()
	errs, _ := endOwedUndo(next, b)
	if len(errs) == 0 {
		return nil
	}
	err := joinApplyErrors("undo of the refused interface commit before this one", errs)
	if isMissingAnswer(err) {
		return err
	}
	return opererr.Wrap(err, "Ze did not start this interface commit",
		"VPP can still hold a part of an earlier commit that was refused, and it refused the undo of that one",
		"correct what the error names, or restart VPP, then commit again")
}

// afterOwedUndo answers infos, what VPP lists, as they are once the owed undo is over:
// without the interfaces and the addresses that only the refused commit made. The verify
// and the plan of the next commit read VPP before endOwedUndo runs, and what goes then
// is no device that was there before that commit.
func afterOwedUndo(infos []InterfaceInfo) []InterfaceInfo {
	applyMu.Lock()
	owed := owedApply
	applyMu.Unlock()
	if owed.refused == nil {
		return infos
	}
	refusedAddrs, refusedManaged, _ := owed.refused.desiredState(owed.refused.bindDevices(infos))
	addrs, managed, _ := owed.cfg.desiredState(owed.cfg.bindDevices(infos))
	left := make([]InterfaceInfo, 0, len(infos))
	for i := range infos {
		info := infos[i]
		was := owed.refused.held
		if refusedManaged[info.Name] && !managed[info.Name] && !was.has(info.Name) {
			continue
		}
		info.Addresses = slices.DeleteFunc(slices.Clone(info.Addresses), func(a AddrInfo) bool {
			var text textbuf.Buffer
			cidr := text.Str(a.Address).Byte('/').Int(int64(a.PrefixLength)).String()
			if slices.Contains(addrs[info.Name], cidr) {
				return false
			}
			return slices.Contains(refusedAddrs[info.Name], cidr) && !slices.Contains(was[info.Name].addrs, cidr)
		})
		left = append(left, info)
	}
	return left
}

const (
	undoOwedFix      = "commit the interface config again when vpp answers; ze also puts the earlier one back when vpp reconnects"
	firstUndoOwedFix = "commit the interface config again when vpp answers"
)

// undoOwedFixFor answers what the operator does about the undo that is owed. Without a
// running config, a reconnect ends no undo: only the next commit does.
func undoOwedFixFor(running *ifaceConfig) string {
	if running == nil {
		return firstUndoOwedFix
	}
	return undoOwedFix
}

// reportUndoOwed tells the operator that the undo of a refused commit is not
// over. The apply that ends it clears the finding (clearRestoreFailure).
func reportUndoOwed(cause error, fix string) {
	loggerPtr.Load().Error("iface config: the earlier interface config could not be put back after a refused commit, so the dataplane can still hold interfaces of that commit",
		"err", cause, "code", codeDoctorIfaceVPPRestore, "fix", fix)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceVPPRestore, restoreSubject,
		report.FitMessage("The earlier interface config could not be put back after a refused commit, so VPP can still hold interfaces of that commit: "+cause.Error()),
		fix)
}
