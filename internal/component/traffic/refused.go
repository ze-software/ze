// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- an interface that cannot be served
// Related: leave.go -- applyPresent, which leaves such an interface out, and MissingInterfaceError
// Related: backend.go -- Backend.Apply, which answers these errors

package traffic

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// codeDoctorTrafficInterfaceRefused names an interface that a start, an undo or a
// reapply left out, because Ze could not put back what somebody installed on it.
const codeDoctorTrafficInterfaceRefused = "doctor-traffic-interface-refused"

// limitLater ends the message of an interface that was left out. It names no plugin
// restart: that closes the backend, so every L2TP and PPPoE subscriber has no limit
// until the shaper applied it again (RegisterBackendObserver).
const limitLater = "Ze then limits it at the next commit that changes traffic control. With nothing else to change, delete its entry, commit, add the entry again and commit"

// RefusedInterfaceError says that an Apply left one interface as it is, because Ze
// could not put back later what somebody installed there, or because somebody else has
// a filter where Ze puts its upload limit. Interface is the config name of its entry,
// and Fix the command that makes the interface usable. Cause MUST NOT be nil. A failure
// of the dataplane itself is not such an error.
//
// It fails a commit. A start, an undo and a reapply go on without the interface
// (applyPresent).
type RefusedInterfaceError struct {
	Interface string
	Fix       string
	Cause     error
}

func (e *RefusedInterfaceError) Error() string {
	return e.Cause.Error() + "; to use traffic control on this interface, run this command, then commit again: " + e.Fix
}

func (e *RefusedInterfaceError) Unwrap() error { return e.Cause }

// reportRefused tells the operator which interface applyPresent left out and how to
// make it usable. It takes the place of a finding that the interface is missing.
func reportRefused(refused *RefusedInterfaceError) {
	loggerPtr.Load().Error("traffic-control: Ze cannot restore the queueing discipline of an interface later, so it leaves that interface out and limits the other interfaces",
		"interface", refused.Interface, "error", refused.Cause,
		"code", codeDoctorTrafficInterfaceRefused, "fix", refused.Fix)
	report.ClearWarning(trafficReportSource, codeDoctorTrafficInterfaceMissing, refused.Interface)
	report.RaiseWarningFix(trafficReportSource, codeDoctorTrafficInterfaceRefused, refused.Interface,
		report.FitMessage("Ze does not limit traffic on interface "+refused.Interface+", because Ze could not put its queueing discipline back later. Ze limits the other interfaces. A commit that changes traffic control and keeps this entry fails until you run the command of this finding. "+limitLater+": "+refused.Cause.Error()),
		refused.Fix)
}

// clearLeftOut withdraws the findings of reportMissing and reportRefused after an
// apply of wanted that gave limited its limits. A finding stays while its entry is
// wanted and has no limits, also when the apply failed for another reason.
func clearLeftOut(wanted, limited map[string]InterfaceQoS) {
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source != trafficReportSource {
			continue
		}
		_, asked := wanted[issue.Subject]
		_, runs := limited[issue.Subject]
		if asked && !runs {
			continue
		}
		report.ClearWarning(issue.Source, codeDoctorTrafficInterfaceMissing, issue.Subject)
		report.ClearWarning(issue.Source, codeDoctorTrafficInterfaceRefused, issue.Subject)
	}
}

// registerRefusedCode registers the finding that reportRefused raises. Called once,
// from this package's init.
func registerRefusedCode() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorTrafficInterfaceRefused,
		Title:       "Traffic control cannot use the queueing discipline of an interface",
		Description: "The running config has a `traffic control` entry for an interface whose root queueing discipline (qdisc) Ze could not put back later. Either Ze cannot make that kind of qdisc again, or it has classes or filters, or it has the handle `1:0` that Ze gives its own and Ze has no record of the one before. Ze found that at its start, or when it undid a commit. It changes nothing on this interface and limits the other ones. Run the command of the finding, which removes the qdisc that is there with its classes and filters. " + limitLater + ". A commit that changes `traffic control` and keeps the entry fails until you ran the command. The finding clears at the next apply that limits the interface or no longer has the entry.",
		Examples:    []string{trafficShowWarnings, "tc qdisc replace dev eth0 root handle 2: fq", "ze show diagnostic " + codeDoctorTrafficInterfaceRefused},
	}); err != nil {
		panic("BUG: traffic: register refused-interface diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorTrafficInterfaceRefused}); err != nil {
		panic("BUG: traffic: register refused-interface event code: " + err.Error())
	}
}
