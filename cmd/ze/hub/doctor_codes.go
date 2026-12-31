// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by cmd/ze/hub.

package hub

import (
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorLocalAdminCredentials = "doctor-local-admin-credentials"
	codeDoctorWebNetworkCleanup     = "doctor-web-network-cleanup"
	codeDoctorWebCleanupOverdue     = "doctor-web-cleanup-overdue"
	codeDoctorConfigEvolved         = "doctor-config-evolved"
	// codeDoctorServiceNotStarted reports services and definitions that the
	// daemon left out at startup (service_not_started.go).
	codeDoctorServiceNotStarted = "doctor-service-not-started"
	// codeDoctorStartRefused is on the log line of a start that ended before Ze
	// served anything (logStartupFailure). The plugin server owns it with the
	// last-stop record that carries it to the next ze doctor.
	codeDoctorStartRefused = pluginserver.CodeDoctorStartRefused
	// codeDoctorMonitorSessionFailed: an interactive monitor session failed
	// in a way it could not show its operator (ssh_monitor_session.go).
	codeDoctorMonitorSessionFailed = "doctor-monitor-session-failed"
	// codeDoctorConfigRescue reports that Ze refused the startup configuration
	// text and runs an earlier configuration instead (rescue_report.go).
	codeDoctorConfigRescue = "doctor-config-rescue"
	// codeDoctorConfigDowngraded reports that a newer Ze wrote the startup
	// configuration, and that Ze replaced it with a saved one
	// (earlier_config_health.go).
	codeDoctorConfigDowngraded = "doctor-config-downgraded"
	// CodeDoctorConfigPushNotApplied reports that Ze did not keep a pushed
	// configuration file. cmd/ze, which owns the file, reports it.
	CodeDoctorConfigPushNotApplied = "doctor-config-push-not-applied"
	// CodeDoctorConfigPushNotCleared reports that Ze could not remove or
	// rename a pushed file it took. cmd/ze reports it.
	CodeDoctorConfigPushNotCleared = "doctor-config-push-not-cleared"
	// codeDoctorLogSyslogPending reports remote syslog collectors awaiting DNS
	// resolution or connection while entries buffer in LogRing (log_syslog_pending.go).
	codeDoctorLogSyslogPending = "doctor-log-syslog-pending"
	// codeDoctorLogSyslogRestart reports that system log outputs changed after
	// startup or were overridden by environment/CLI settings and require a
	// restart to move running syslog handlers and forked plugins (log_restart_report.go).
	codeDoctorLogSyslogRestart = "doctor-log-syslog-restart"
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
		Examples:    []string{"ze show log recent | limit level warn | limit component daemon.startup", "ze config migrate --dry-run <file>"},
	},
	{
		Code:  codeDoctorServiceNotStarted,
		Title: "Ze left out a service or a named definition at startup",
		Description: "Ze could not use a definition or start a service. A listener can fail to start if its address is invalid. " +
			"A service can also name a definition that Ze left out. In that case, both findings give the same fix. " +
			"Ze can also keep a block that it cannot use as written. The finding then says what the block does. " +
			"A reload with the same error is refused, except when L2TP could not start: ze then accepts the reload and L2TP waits for a restart. " +
			"Apply the fix, and commit it if it changes the configuration. Then restart ze, unless the finding says that a commit or a reload starts the service.",
		Examples: []string{zeDoctorCommand, showDoctorCommand, "ze show diagnostic doctor-service-not-started"},
	},
	{
		Code:  codeDoctorMonitorSessionFailed,
		Title: "An interactive monitor session failed where its operator could not see it",
		Description: "A monitor started from an interactive SSH or ze cli session failed after the operator could no longer see it: " +
			"the files its | save named could not be written once the operator stopped the monitor, " +
			"its handler's error arrived after the operator stopped it, or the temporary .ze-save- files of a failed monitor could not be removed. " +
			"The ssh log line names the user and the error. Read it, remove any .ze-save- file left beside the save destination, and run the monitor again.",
		Examples: []string{monitorSessionFailedFix, "ze show diagnostic doctor-monitor-session-failed"},
	},
	{
		Code:  codeDoctorConfigRescue,
		Title: "Ze runs an earlier configuration after refusing the startup text",
		Description: "Ze refused the configuration text at startup and started the last configuration that ran on this router instead. " +
			"The refused text stays untouched, no change made after that earlier version is in force, and configuration commits are refused until a corrected configuration is accepted. " +
			"For an explicit file, correct the file and run ze signal reload. For a stored configuration, inspect it with ze config cat file/active/<name>, correct a copy, and run ze config import --name <name> <file>, or roll back when the earlier version runs whole.",
		Examples: []string{zeDoctorCommand, showDoctorCommand, "ze show diagnostic doctor-config-rescue"},
	},
	{
		Code:  codeDoctorConfigDowngraded,
		Title: "Ze replaced a configuration that a newer release wrote",
		Description: "A newer Ze release wrote the startup configuration, and this release could not load it. Ze started the newest saved configuration that it can load, and made it the active one. " +
			"The replaced text stays in the configuration history. A service that only that text configures does not run. " +
			"The finding ends when a reload is accepted, or when Ze starts again.",
		Examples: []string{showDoctorCommand, "ze config history <file>"},
	},
	{
		Code:  CodeDoctorConfigPushNotApplied,
		Title: "Ze did not keep a pushed configuration file",
		Description: "Ze gives a file in the boot inbox, /perm/ze/config-pushed.conf, one try. It refused this file, could not use it, or ended before it stored the configuration. " +
			"Ze runs the configuration that it already had. When Ze took the file, it kept it as /perm/ze/config-pushed.conf.refused. " +
			"Validate and correct the file, move it to the inbox again, and restart Ze.",
		Examples: []string{"ze config validate /perm/ze/config-pushed.conf.refused", "ze show log recent | limit level err | limit component config"},
	},
	{
		Code:  CodeDoctorConfigPushNotCleared,
		Title: "Ze could not clear a pushed configuration file that it took",
		Description: "Ze renames a file of the boot inbox to /perm/ze/config-pushed.conf.taken before it uses it, and removes or renames that file afterwards. That failed. " +
			"The file never runs again, but Ze takes no new file from the inbox while it is there. Read the error for the cause, then remove the file.",
		Examples:     []string{"ls -l /perm/ze", "rm /perm/ze/config-pushed.conf.taken"},
		RelatedCodes: []string{CodeDoctorConfigPushNotApplied},
	},
	{
		Code:  codeDoctorLogSyslogPending,
		Title: "Remote syslog collector is awaiting DNS resolution or connection",
		Description: "A configured remote syslog host cannot yet be resolved through Ze's DNS client or reached over UDP. " +
			"Log entries accumulate in the bounded memory buffer configured under system log buffer and flush in chronological order once the collector comes online; " +
			"when no DNS server is configured or learned, add a system name-server entry. " +
			"This finding clears automatically once the collector connects and flushes its backlog.",
		Examples: []string{
			showDoctorCommand,
			"ze show log recent | limit state pending",
			"ze show diagnostic doctor-log-syslog-pending",
		},
	},
	{
		Code:  codeDoctorLogSyslogRestart,
		Title: "System log syslog configuration changed and needs a restart",
		Description: "The running daemon keeps its launch-time syslog connections and forked-plugin log destinations until Ze restarts. " +
			"Run request restart to move logging to the configured system log syslog outputs, or revert the configuration to match the running outputs. " +
			"If the environment or CLI that starts Ze sets ze.system.log.syslog.host (or another ze.system.log.* / ze.log.destination / ze.log.source-address override), it wins over the configuration unless overridden on the CLI.",
		Examples: []string{
			showDoctorCommand,
			"ze request restart",
			"ze show diagnostic doctor-log-syslog-restart",
		},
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
const monitorSessionFailedFix = "ze show log recent | limit level warn | limit component ssh"

// zeDoctorCommand is the offline CLI command named as a fix or example.
const zeDoctorCommand = "ze doctor"

// showDoctorCommand is the command that lists every doctor finding, named as
// the fix or the example of a finding.
const showDoctorCommand = "ze show doctor"

// doctorCheckStorage names the storage doctor check: the component the checks
// that read the store report under, and the dependency each of them declares.
const doctorCheckStorage = "storage"

// depServiceConfiguration names the service-configuration doctor check that
// runtime hub checks depend on.
const depServiceConfiguration = "service-configuration"
