// Design: docs/architecture/firewall/README.md -- a backend asks for its tables again
// Related: registry.go -- applyPass, the one path every apply takes

package firewall

import (
	"sync"

	"github.com/ze-software/ze/internal/core/report"
)

// codeDoctorFirewallReapply names a dataplane that lost its firewall and did not
// get it back.
const codeDoctorFirewallReapply = "doctor-firewall-reapply"

const (
	reapplySubject = "dataplane"
	reapplyFix     = "ze request plugin restart firewall"
)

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
// A failure is logged and raised under codeDoctorFirewallReapply, and the next
// reconcile that succeeds clears it. The error is returned for the caller's own
// use.
func ReapplyBackend(backend string) error {
	_, err := applyPass(reconcilePass{only: backend})
	if err == nil {
		return nil
	}
	loggerPtr.Load().Error("firewall: the restarted dataplane did not take the firewall back, so its traffic is not filtered",
		"backend", backend, "error", err,
		"code", codeDoctorFirewallReapply, "fix", reapplyFix)
	report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject,
		report.FitMessage("the "+backend+" dataplane restarted and did not take its firewall tables back, so its traffic is not filtered: "+err.Error()),
		reapplyFix)
	return err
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
