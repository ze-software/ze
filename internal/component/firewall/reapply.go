// Design: docs/architecture/firewall/README.md -- a backend asks for its tables again
// Related: registry.go -- applyPass, the one path every apply takes

package firewall

import (
	"github.com/ze-software/ze/internal/core/report"
)

// codeDoctorFirewallReapply names a dataplane that lost its firewall and did not
// get it back.
const codeDoctorFirewallReapply = "doctor-firewall-reapply"

const (
	reapplySubject = "dataplane"
	reapplyFix     = "ze request plugin restart firewall"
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

// clearReapplyFailure withdraws the finding of ReapplyBackend once the
// dataplane holds what the registry holds.
func clearReapplyFailure() {
	report.ClearWarning(reportSourceFirewall, codeDoctorFirewallReapply, reapplySubject)
}
