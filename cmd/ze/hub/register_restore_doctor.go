// Design: docs/architecture/storage-backends.md -- retained filter restore recovery.
// Related: main.go -- recovery occurs before loading the configuration and its filters.

package hub

import (
	"errors"
	"io/fs"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	codeDoctorFilterRestorePending          = "doctor-filter-restore-pending"
	codeDoctorFilterRestoreDeferredFirewall = "doctor-filter-restore-deferred-firewall"
	filterRestoreEventSource                = "filter-restore"
	filterRestoreEventWindow                = time.Minute
	filterRestoreRecoveryFix                = "ze signal stop"
	filterRestoreDeferredFirewallFix        = "ze show firewall ruleset <table>"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorFilterRestorePending,
		Title:       "A selected configuration restore requires recovery",
		Description: "Ze retained recovery data because its selected configuration or filter inputs could not be confirmed as a complete policy. On the next start it resolves the saved publication against the installed active version before starting the filters.",
		Examples:    []string{zeDoctorCommand, showDoctorCommand, "ze start"},
	}); err != nil {
		panic("BUG: filter restore doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorFilterRestoreDeferredFirewall,
		Title:       "Firewall changes queued during a filter restore could not be applied",
		Description: "Ze resolved the filter restore, then tried to apply ordinary firewall changes that waited behind it. The reported error comes from that separate firewall update. Inspect the applied rules, correct the reported failure, and retry the affected update through its owner.",
		Examples:    []string{showDoctorCommand, filterRestoreDeferredFirewallFix, "ze show errors"},
	}); err != nil {
		panic("BUG: deferred firewall doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFilterRestorePending}); err != nil {
		panic("BUG: filter restore event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFilterRestoreDeferredFirewall}); err != nil {
		panic("BUG: deferred firewall event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "storage-filter-restore", Phase: diagnostic.DoctorPhasePreConfig,
		Component: doctorCheckStorage, Dependencies: []string{doctorCheckStorage}, Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{codeDoctorFilterRestorePending}, Check: checkFilterRestoreOnDisk,
	}); err != nil {
		panic("BUG: filter restore doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "storage-filter-restore-runtime", Phase: diagnostic.DoctorPhaseRuntime,
		Component: doctorCheckStorage, Dependencies: []string{doctorCheckStorage}, Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{codeDoctorFilterRestorePending}, Check: checkFilterRestoreRuntime,
	}); err != nil {
		panic("BUG: filter restore runtime doctor registration failed: " + err.Error())
	}
}

func reportFilterRestoreSettlementFailure(subject, message string, err error) {
	const why = "If recovery stays pending, stop Ze and then start it again the way it was started so it can reconcile the selected policy."
	report.RaiseErrorFixOnce(filterRestoreEventSource, codeDoctorFilterRestorePending, subject,
		report.FitMessage(message+" "+why+" The error was "+err.Error()), filterRestoreRecoveryFix, filterRestoreEventWindow)
	slogutil.Logger("daemon.reload").Error(message, "code", codeDoctorFilterRestorePending, "why", why,
		"fix", filterRestoreRecoveryFix, "error", err)
}

func reportFilterRestoreDeferredFirewallFailure(err error) {
	const message = "Ze could not apply firewall changes queued during the filter restore."
	const why = "Ze released the restore's firewall writer. Inspect the applied rules, correct the reported failure, and retry the affected update through its owner."
	report.RaiseErrorFixOnce(filterRestoreEventSource, codeDoctorFilterRestoreDeferredFirewall, "queued firewall changes",
		report.FitMessage(message+" "+why+" The error was "+err.Error()), filterRestoreDeferredFirewallFix, filterRestoreEventWindow)
	slogutil.Logger("daemon.reload").Error(message, "code", codeDoctorFilterRestoreDeferredFirewall, "why", why,
		"fix", filterRestoreDeferredFirewallFix, "error", err)
}

func checkFilterRestoreOnDisk(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Store == nil {
		return nil
	}
	_, err := ctx.Store.ReadKey(zefs.KeyConfigRestoreIntent.Key())
	return filterRestoreFinding(!errors.Is(err, fs.ErrNotExist), err, ctx.ConfigDir)
}

func checkFilterRestoreRuntime(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	_, found, err := statestore.Read(zefs.KeyConfigRestoreIntent.Key())
	if errors.Is(err, statestore.ErrUnavailable) {
		return nil
	}
	return filterRestoreFinding(found || err != nil, err, "")
}

func filterRestoreFinding(pending bool, err error, path string) []diagnostic.Diagnostic {
	if !pending {
		return nil
	}
	row := diagnostic.Diagnostic{
		Code: codeDoctorFilterRestorePending, Severity: diagnostic.SeverityError, Path: path,
		Message: "A filter restore could not be confirmed. Ze must recover the selected configuration and its filter inputs before it can use them.",
		Fix:     "ze start",
	}
	if err != nil {
		row.Actual = err.Error()
	}
	return []diagnostic.Diagnostic{row}
}
