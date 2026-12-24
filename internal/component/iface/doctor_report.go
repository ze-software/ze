// Design: docs/architecture/doctor-and-health-checks.md -- the interface failures that reach ze show doctor
// Related: doctor_codes.go -- the codes raised here
// Related: register.go -- handleRouterDiscovered
// Related: config_sysctl.go -- applySysctlProfiles
// Related: instance_undo.go -- configUndo.run
// Related: operation.go, instance_operation.go -- the rules that reportRuleRefused reports

package iface

import (
	"log/slog"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// reportRuleRefused reports a rule of the commit order that the transaction package refused
// when the binary started. Only a defect in Ze causes it.
func reportRuleRefused(kind, id string, err error) {
	slog.Error("iface: a rule for the order of a commit was refused, so a commit can change interfaces in the wrong order; this is a defect of Ze, so report it",
		"kind", kind, "rule", id, "error", err, "code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors)
	report.RaiseErrorFix(reportSourceIface, diagnostic.CodeDoctorInternalDefect, kind+" rule "+id,
		report.FitMessage("The "+kind+" rule "+id+" was refused, so a commit can change interfaces in the wrong order: "+err.Error()),
		exampleShowErrors)
}

// reportDefaultRouteFailed reports a router whose IPv6 default route could not be written. The
// link worker tries again later. The fix makes it happen sooner: the kernel says that the deleted
// entry failed, and when the router is heard again the monitor announces it and Ze writes the route.
func reportDefaultRouteFailed(log *slog.Logger, key routerKey, metric int, err error) {
	fix := "ip -6 neigh del " + key.routerIP + " dev " + key.ifaceName
	log.Warn("interface: IPv6 default route install failed, so the interface has no default route through this router",
		"iface", key.ifaceName, "router", key.routerIP, "metric", metric, "err", err,
		"fix", fix, "code", codeDoctorIfaceDefaultRoute)
	report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceDefaultRoute, key.ifaceName+" router "+key.routerIP,
		report.FitMessage("The IPv6 default route of "+key.ifaceName+" through router "+key.routerIP+" could not be installed: "+err.Error()),
		fix)
}

// reportUndoStepFailed reports a step of an undo that failed before the apply of the previous
// config did the same work.
func reportUndoStepFailed(err error) {
	loggerPtr.Load().Warn("iface config: a step of the undo failed, and the apply of the previous config did its work",
		"err", err, "code", codeDoctorIfaceUndoStep, "fix", exampleShowInterface)
	report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceUndoStep, "commit undo",
		report.FitMessage("A step of the undo of a commit failed, and the apply of the previous interface config did its work: "+err.Error()),
		exampleShowInterface)
}

// reportUnknownProfiles reports the sysctl profiles that the units on osName name and that do
// not exist. With none, it withdraws the warning of an earlier config.
func reportUnknownProfiles(log *slog.Logger, osName string, unknown []string) {
	if len(unknown) == 0 {
		report.ClearWarning(reportSourceIface, codeDoctorIfaceSysctlProfile, osName)
		return
	}
	const fix = "ze show sysctl profiles"
	names := strings.Join(unknown, ", ")
	log.Warn("iface: unknown sysctl profile, so none of its settings are applied; correct the name or define the profile, and commit",
		"profile", names, "iface", osName, "fix", fix, "code", codeDoctorIfaceSysctlProfile)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceSysctlProfile, osName,
		report.FitMessage("Interface "+osName+" names a sysctl profile that does not exist, so its settings are not applied: "+names+
			". Correct the name or define the profile, and commit."),
		fix)
}
