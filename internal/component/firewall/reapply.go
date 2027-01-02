// Design: docs/architecture/firewall/README.md -- a backend asks for its tables again
// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- missing-answer predicate and reapply finding
// Related: registry.go -- applyPass, the one path every apply takes
// Related: device_worker.go -- deviceWorker, which loads the tables again for a new device

package firewall

import (
	"errors"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/report"
)

// codeDoctorFirewallReapply names a dataplane that lost its firewall and did not
// get it back, a failed pass/link raise while VPP links wait admin down, or rules that
// were not loaded again for the new device of an interface (deviceWorker.reload).
const codeDoctorFirewallReapply = "doctor-firewall-reapply"

const (
	reapplySubject = "dataplane"
	reapplyFix     = "correct what the error names, then commit"

	pendingSubject = "dataplane"
	pendingFix     = "ze show diagnostic " + CodeDoctorFirewallPending
)

// IsMissingAnswer reports whether err carries a missing answer from the
// dataplane (a reply timeout or an unconfirmed apply), wherever it appears in
// the error chain, including inside sdk.ErrRunningConfigLost.
//
// It is deliberately separate from refusedTables: refusedTables still treats
// sdk.ErrRunningConfigLost as a refusal so fallback runs when queued tables
// wait for a verdict, while IsMissingAnswer tells the retry worker and
// diagnostics that the dataplane gave no answer rather than refusing the rules.
func IsMissingAnswer(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrKernelTimeout) {
		return true
	}
	return errors.Is(err, ErrApplyUnconfirmed)
}

// ReapplyFinding identifies an active warning raised on the report bus by a
// custom ReapplyCause so clearReapplyFailure can withdraw it on the next
// successful applyPass (including an operator commit).
type ReapplyFinding struct {
	Source  string
	Code    string
	Subject string
}

// ReapplyCause describes a caller-owned reason for reapplying the firewall
// tables of every owner. When the reapply fails, ReportFailure logs and raises
// the caller's doctor finding and returns its ReapplyFinding so
// clearReapplyFailure clears it once any subsequent apply succeeds.
type ReapplyCause struct {
	ReportFailure func(err error) ReapplyFinding
}

type reapplyFindingKey struct {
	source string
	code   string
}

type reapplyFailureReport struct {
	backend       string
	waitingLinks  []string
	cause         error
	missingAnswer bool
}

type pendingFirewallReport struct {
	backend      string
	waitingLinks []string
}

func raisePendingFirewall(p *pendingFirewallReport) {
	if p == nil {
		return
	}
	msg := "the committed firewall is not in VPP, because VPP is not connected. Ze applies it when VPP connects."
	if len(p.waitingLinks) > 0 {
		msg += " These links stay down until then: " + strings.Join(p.waitingLinks, ", ") + "."
	}
	msg += " If VPP still runs, it filters with the previous rules."
	loggerPtr.Load().Warn(msg,
		"backend", p.backend, "links", strings.Join(p.waitingLinks, ", "),
		"code", CodeDoctorFirewallPending, "fix", pendingFix)
	report.RaiseWarningFix(reportSourceFirewall, CodeDoctorFirewallPending, pendingSubject,
		report.FitMessage(msg), pendingFix)
}

func clearPendingFirewall() {
	report.ClearWarning(reportSourceFirewall, CodeDoctorFirewallPending, pendingSubject)
}

func clearConfigLateRefusal() {
	report.ClearWarning(reportSourceFirewall, codeDoctorFirewallLateRefusal, ConfigRoot)
}

var (
	reapplyFindingsMu sync.Mutex
	reapplyFindings   = make(map[reapplyFindingKey]string)
)

// ReapplyBackend applies the tables of every owner again, for a backend whose
// dataplane lost them while Ze kept running. backend is the name it registered
// under. When another backend is active, nothing is applied: the asking one is
// no longer the firewall. It takes its turn with every other reconcile, so a
// commit in progress ends first. Safe for concurrent use.
//
// A failure is logged and raised under codeDoctorFirewallReapply from
// applyPass after reconcileMu is released, and the next reconcile that
// succeeds with no link-raise error clears it. The error is returned for the
// caller's own use.
func ReapplyBackend(backend string) error {
	_, err := applyPass(reconcilePass{only: backend, reapply: true})
	return err
}

func raiseReapplyFailure(f *reapplyFailureReport) {
	if f == nil {
		return
	}
	if f.cause == nil {
		return
	}
	backend := f.backend
	if backend == "" {
		backend = reportSourceFirewall
	}
	causeText := CauseOf(f.cause).Error()
	if len(f.waitingLinks) > 0 {
		links := strings.Join(f.waitingLinks, ", ")
		if f.missingAnswer {
			loggerPtr.Load().Error("firewall: the dataplane gave no answer while applying the firewall; waiting links stay down and Ze tries again every 30 seconds",
				"backend", backend, "links", links, "error", f.cause,
				"code", codeDoctorFirewallReapply, "fix", reapplyFix)
			report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject,
				report.FitMessage("the "+backend+" dataplane gave no answer while applying the firewall; these links stay down and Ze tries again every 30 seconds: "+links+" ("+causeText+")"),
				reapplyFix)
			return
		}
		loggerPtr.Load().Error("firewall: the dataplane refused the firewall; waiting links stay down",
			"backend", backend, "links", links, "error", f.cause,
			"code", codeDoctorFirewallReapply, "fix", reapplyFix)
		report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject,
			report.FitMessage("the "+backend+" dataplane refused the firewall; these links stay down: "+links+" ("+causeText+")"),
			reapplyFix)
		return
	}
	if f.missingAnswer {
		loggerPtr.Load().Error("firewall: the dataplane gave no answer while reapplying its firewall tables, so its traffic is not filtered",
			"backend", backend, "error", f.cause,
			"code", codeDoctorFirewallReapply, "fix", reapplyFix)
		report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject,
			report.FitMessage("the "+backend+" dataplane gave no answer while reapplying its firewall tables, so its traffic is not filtered: "+causeText),
			reapplyFix)
		return
	}
	loggerPtr.Load().Error("firewall: the restarted dataplane did not take the firewall back, so its traffic is not filtered",
		"backend", backend, "error", f.cause,
		"code", codeDoctorFirewallReapply, "fix", reapplyFix)
	report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject,
		report.FitMessage("the "+backend+" dataplane restarted and did not take its firewall tables back, so its traffic is not filtered: "+causeText),
		reapplyFix)
}

// ReapplyBackendWithCause applies the tables of every owner again for backend
// and delegates failure reporting to cause.ReportFailure. Any finding returned
// by ReportFailure is tracked so clearReapplyFailure withdraws it on the next
// successful applyPass, including an operator commit. Safe for concurrent use.
func ReapplyBackendWithCause(backend string, cause ReapplyCause) error {
	_, err := applyPass(reconcilePass{only: backend})
	if err == nil {
		return nil
	}
	if cause.ReportFailure == nil {
		return err
	}
	finding := cause.ReportFailure(err)
	recordReapplyFinding(finding)
	return err
}

func recordReapplyFinding(finding ReapplyFinding) {
	if finding.Source == "" {
		return
	}
	if finding.Code == "" {
		return
	}
	if finding.Subject == "" {
		return
	}
	key := reapplyFindingKey{source: finding.Source, code: finding.Code}
	reapplyFindingsMu.Lock()
	prev, hadPrev := reapplyFindings[key]
	reapplyFindings[key] = finding.Subject
	reapplyFindingsMu.Unlock()
	if hadPrev && prev != finding.Subject {
		report.ClearWarning(finding.Source, finding.Code, prev)
	}
}

// withdrawReapplyFinding takes one finding of ReapplyBackendWithCause back when what it
// reports ended without a pass. A successful pass takes all of them back.
func withdrawReapplyFinding(finding ReapplyFinding) {
	key := reapplyFindingKey{source: finding.Source, code: finding.Code}
	reapplyFindingsMu.Lock()
	if reapplyFindings[key] == finding.Subject {
		delete(reapplyFindings, key)
	}
	reapplyFindingsMu.Unlock()
	report.ClearWarning(finding.Source, finding.Code, finding.Subject)
}

// clearReapplyFailure withdraws the findings of ReapplyBackend and
// ReapplyBackendWithCause once the dataplane holds what the registry holds.
func clearReapplyFailure() {
	report.ClearWarning(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject)
	reapplyFindingsMu.Lock()
	if len(reapplyFindings) == 0 {
		reapplyFindingsMu.Unlock()
		return
	}
	active := reapplyFindings
	reapplyFindings = make(map[reapplyFindingKey]string)
	reapplyFindingsMu.Unlock()
	for key, subject := range active {
		report.ClearWarning(key.source, key.code, subject)
	}
}
