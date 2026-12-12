// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by cmd/ze/hub.

package hub

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorLocalAdminCredentials = "doctor-local-admin-credentials"
	codeDoctorWebNetworkCleanup     = "doctor-web-network-cleanup"
	codeDoctorWebCleanupOverdue     = "doctor-web-cleanup-overdue"
	codeDoctorConfigEvolved         = "doctor-config-evolved"
	// codeDoctorServiceNotStarted: the start left one service down because its
	// configuration cannot be served, and ze runs without it
	// (service_not_started.go).
	codeDoctorServiceNotStarted = "doctor-service-not-started"
	// codeDoctorMonitorSessionFailed: an interactive monitor session failed
	// in a way it could not show its operator (ssh_monitor_session.go).
	codeDoctorMonitorSessionFailed = "doctor-monitor-session-failed"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorLocalAdminCredentials,
		Title: "Local recovery credentials cannot be loaded",
		Description: "The stored local recovery account could not be read or validated, so it cannot log in. Configured operator accounts remain available. " +
			"From the console or another working login, stop Ze, restore the affected meta/auth/local credential frame from a known backup, and restart Ze.",
		Examples:     []string{"ze doctor '|' json", showDoctorCommand, "ze data --path <database> write <credential-key> <credential-backup-file>"},
		RelatedCodes: []string{diagnostic.CodeDoctorStoreIntegrity},
	},
	{
		Code:        codeDoctorWebNetworkCleanup,
		Title:       "Web network cleanup failed",
		Description: "Web network shutdown reported a failure after joining admitted handlers. History cleanup still runs and the caller retains its strict cleanup join. One recent event per minute covers repeated shutdown callers. Inspect recent web.server errors to locate the cause.",
		Examples:    []string{"ze show log recent | limit level err | limit component web.server"},
	},
	{
		Code:        codeDoctorWebCleanupOverdue,
		Title:       "Web cleanup is still waiting",
		Description: "An admitted web request, an owned route resource or an accepted command-history publication did not finish within the cleanup allowance. The service keeps joining it and retains the borrowed configuration store. Inspect recent web.server errors to locate the blocked work. One recent event per minute covers concurrent shutdown callers without recording commands or user data.",
		Examples:    []string{"ze show log recent | limit level err | limit component web.server"},
	},
	{
		Code:        codeDoctorConfigEvolved,
		Title:       "Config rewritten at start changed behavior",
		Description: "The config was written for an older release, and a schema evolution rewrote it at start in a way that changes how the router behaves. The log line names the evolution, what it wrote and why, and whether the file was saved. Review the change; to keep the old behavior, write the setting the line names explicitly.",
		Examples:    []string{"ze show log recent | limit level warn | limit component hub.evolve", "ze config migrate --dry-run <file>"},
	},
	{
		Code:  codeDoctorServiceNotStarted,
		Title: "A service was not started because its configuration cannot be served",
		Description: "When ze started, the configuration of one service could not be served: an environment variable that names its addresses does not parse, its config block is inconsistent, or its listener could not be built. " +
			"ze started without that service and runs its other services, so that the box stays reachable. A reload that carries the same configuration is refused. " +
			"The finding names the service, what is wrong and the fix. Apply the fix, then restart ze.",
		Examples: []string{"ze doctor", showDoctorCommand, "ze show diagnostic doctor-service-not-started"},
	},
	{
		Code:  codeDoctorMonitorSessionFailed,
		Title: "An interactive monitor session failed where its operator could not see it",
		Description: "A monitor started from an interactive SSH or ze cli session failed after the operator could no longer see it: " +
			"the files its | save named could not be written once the operator stopped the monitor, " +
			"its handler's error arrived after the operator stopped it, or the temporary .ze-save- files of a failed monitor could not be removed. " +
			"The hub.ssh log line names the user and the error. Read it, remove any .ze-save- file left beside the save destination, and run the monitor again.",
		Examples: []string{monitorSessionFailedFix, "ze show diagnostic doctor-monitor-session-failed"},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: hub: doctor code registration refused: " + err.Error())
		}
	}
}

// monitorSessionFailedFix is the command that shows the log lines of
// codeDoctorMonitorSessionFailed: the raise carries neither the username nor
// the error, and the line does.
const monitorSessionFailedFix = "ze show log recent | limit level warn | limit component hub.ssh"

// showDoctorCommand is the command that lists every doctor finding, named as
// the fix or the example of a finding.
const showDoctorCommand = "ze show doctor"

// doctorCheckStorage names the storage doctor check: the component the checks
// that read the store report under, and the dependency each of them declares.
const doctorCheckStorage = "storage"
