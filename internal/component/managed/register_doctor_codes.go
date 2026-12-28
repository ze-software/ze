// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/managed.

package managed

import (
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorHubClientMissing = "doctor-hub-client-missing"
	// CodeDoctorManagedClientDiverged reports a client that runs a configuration
	// other than the one its hub serves it.
	CodeDoctorManagedClientDiverged = "doctor-managed-client-diverged"
	// CodeDoctorManagedDiverged is the doctor diagnostic code "doctor-managed-diverged".
	CodeDoctorManagedDiverged = "doctor-managed-diverged"
	// CodeDoctorHubCertificateUnverified reports a managed client that refused its hub's certificate or has an undefined anchor.
	CodeDoctorHubCertificateUnverified = "doctor-hub-certificate-unverified"
	// CodeDoctorHubHandshakeFailed reports a managed client TLS handshake that failed without a certificate verification error.
	CodeDoctorHubHandshakeFailed = "doctor-hub-handshake-failed"
	// CodeDoctorHubAuthRejected reports a managed client whose hub refused its authentication.
	CodeDoctorHubAuthRejected = "doctor-hub-auth-rejected"
	// CodeDoctorManagedReportFailed reports a managed client that failed to
	// collect or push a periodic fleet inventory or health report to its hub.
	CodeDoctorManagedReportFailed = "doctor-managed-report-failed"
	// codeDoctorManagedConfigRefused reports a managed client whose hub sent a
	// configuration that fails validation on this device.
	codeDoctorManagedConfigRefused = "doctor-managed-config-refused"
	// codeDoctorManagedConfigWaiting reports a managed client whose hub has no
	// configuration for it now.
	codeDoctorManagedConfigWaiting = "doctor-managed-config-waiting"
	// CodeDoctorManagedAuditReceiptGap reports overflow loss or unreadable state
	// in a device's offline fleet mode-change audit receipt outbox.
	CodeDoctorManagedAuditReceiptGap = "doctor-managed-audit-receipt-gap"
	// codeDoctorManagedRelayProfileInvalid reports a relay-profile leaf that
	// names no authorization profile, so the hub may run no command here.
	codeDoctorManagedRelayProfileInvalid = "doctor-managed-relay-profile-invalid"
	exampleShowDoctor                    = "ze show doctor"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:         CodeDoctorHubUnreachable,
		Title:        "Management hub unreachable",
		Description:  "This node is configured as a managed client (bus/hub/client), and a TCP probe of the first hub block did not answer. The node still boots and runs its committed config; it will not receive hub-pushed config updates until that hub becomes reachable.",
		Examples:     []string{"ze doctor '|' json", "ze show diagnostic doctor-hub-unreachable"},
		RelatedCodes: []string{CodeDoctorHubCertificateUnverified, CodeDoctorHubHandshakeFailed, CodeDoctorHubAuthRejected},
	},
	{
		Code:  CodeDoctorHubCertificateUnverified,
		Title: "Hub certificate refused by managed client",
		Description: "The running hub client refused the certificate its hub presented (unknown issuer, wrong host name, outside its validity dates, a certificate on the hub's chain that breaks a rule of RFC 5280, or another verification failure) or its configuration names a pki ca entry that pki does not define. " +
			"The device holds no hub session, receives no configuration change and keeps retrying while it keeps running the configuration it has.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic doctor-hub-certificate-unverified"},
		RelatedCodes: []string{CodeDoctorHubHandshakeFailed, CodeDoctorHubAuthRejected, CodeDoctorHubUnreachable},
	},
	{
		Code:  CodeDoctorHubHandshakeFailed,
		Title: "Hub TLS handshake failed",
		Description: "The running hub client reached the hub's TCP port, and the TLS handshake failed without a certificate verification error (the hub closed the connection, the endpoint does not speak TLS, or the handshake timed out). " +
			"The device holds no hub session, receives no configuration change and keeps retrying while it keeps running the configuration it has.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic doctor-hub-handshake-failed"},
		RelatedCodes: []string{CodeDoctorHubCertificateUnverified, CodeDoctorHubAuthRejected, CodeDoctorHubUnreachable},
	},
	{
		Code:  CodeDoctorHubAuthRejected,
		Title: "Hub refused managed client authentication",
		Description: "The running hub client completed TLS with its hub, and the hub refused its authentication (unknown client name, wrong secret, or name already connected). " +
			"The device holds no hub session, receives no configuration change and keeps retrying while it keeps running the configuration it has.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic doctor-hub-auth-rejected"},
		RelatedCodes: []string{CodeDoctorHubCertificateUnverified, CodeDoctorHubHandshakeFailed, managedhub.CodeDoctorManagedClientRejected},
	},
	{
		Code:  codeDoctorHubClientMissing,
		Title: "Managed client follows no hub",
		Description: "This node is a managed client (meta/instance/managed is true) and its configuration has no bus hub client block, so it connects to no hub and receives no configuration change. " +
			"A hub can no longer correct this node: the configuration it serves for this node lost the block, and the node applied it.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-hub-client-missing"},
	},
	{
		Code:  CodeDoctorManagedClientDiverged,
		Title: "Hub holds the configuration a managed client kept",
		Description: "This hub holds a copy of the configuration a managed client runs in place of the one the hub serves it, " +
			"under meta/config/client-<name>.conf/held: the client holds and applies nothing the hub sends until an operator resolves it. " +
			"`show fleet divergence | limit name <client>` shows what differs, `update fleet divergence name <client> adopt version <hash>` makes the client's configuration the hub's, " +
			"and `request fleet divergence name <client> revert version <hash> hub-version <hash>` makes the client take the hub's, both hashes as the show answers them. " +
			"A copy for a client no hub server block declares is orphaned: the client cannot connect, so declare it again or remove the copy with the hub stopped.",
		Examples:     []string{exampleShowDoctor, "ze show fleet divergence list", "ze show diagnostic doctor-managed-client-diverged"},
		RelatedCodes: []string{CodeDoctorManagedDiverged, managedhub.CodeDoctorManagedClientRejected},
	},
	{
		Code:  CodeDoctorManagedDiverged,
		Title: "Managed client configuration differs from the hub's last one",
		Description: "This node is a managed client (meta/instance/managed is true) and the configuration it runs differs from the last one its hub gave it: " +
			"the hash of the active configuration is not the baseline in meta/managed/base-version. " +
			"The difference can come from a local change or from a recovery that replaced the configuration. " +
			"`show fleet` shows both hashes.",
		Examples:     []string{exampleShowDoctor, chainDriftFix, "ze show diagnostic doctor-managed-diverged"},
		RelatedCodes: []string{codeDoctorHubClientMissing},
	},
	{
		Code:  CodeDoctorManagedReportFailed,
		Title: "Managed client fleet report failed",
		Description: "This managed client failed to collect or send a periodic inventory or health report to its hub " +
			"(collection failure, oversized payload, hub refusal, or reply timeout). " +
			"Configuration synchronization and heartbeats continue; the warning clears on the next accepted report of that kind.",
		Examples:     []string{exampleShowDoctor, "ze show warnings", "ze show diagnostic doctor-managed-report-failed"},
		RelatedCodes: []string{CodeDoctorHubUnreachable, CodeDoctorManagedDiverged},
	},
	{
		Code:  codeDoctorManagedConfigRefused,
		Title: "Managed client refused its hub's configuration",
		Description: "The configuration the hub sent this managed client fails validation on this device, so the device applied nothing and keeps its active configuration. " +
			"The warning names the refused version and never the cause, because the cause can quote the configuration and its secrets: the cause is in this device's log, under component daemon.managed. " +
			"Correct this device's configuration on the hub and commit it there. " +
			"The warning clears when a configuration from the hub next passes validation, or when the hub answers that this device already runs the configuration it holds or that it has none for this device.",
		Examples:     []string{exampleShowDoctor, configRefusedFix, "ze show diagnostic doctor-managed-config-refused"},
		RelatedCodes: []string{managedhub.CodeDoctorManagedChainDrift, managedhub.CodeDoctorManagedClientRejected, codeDoctorManagedConfigWaiting},
	},
	{
		Code:  codeDoctorManagedConfigWaiting,
		Title: "Hub has no configuration for this managed client",
		Description: "The hub answered this managed client that it has no configuration for it now, so the device keeps the configuration it runs and waits. " +
			"The warning gives the reason the hub sent, and the name of the label that is not set when that is the cause. " +
			"The device stays connected and keeps sending its reports, and it fetches again when the hub announces a configuration. " +
			"Correct the cause on the hub: nothing is wrong on this device. " +
			"The warning clears when the hub gives any other answer, and when the hub session ends.",
		Examples:     []string{exampleShowDoctor, "ze show warnings", "ze show diagnostic doctor-managed-config-waiting"},
		RelatedCodes: []string{codeDoctorManagedConfigRefused, CodeDoctorManagedDiverged},
	},
	{
		Code:  CodeDoctorManagedAuditReceiptGap,
		Title: "Managed client offline audit receipt outbox lost entries or cannot be read",
		Description: "This device's bounded offline fleet mode-change audit receipt outbox (`meta/managed/audit-receipts`) exceeded 1,024 unacknowledged entries and evicted oldest receipts, or the outbox key could not be read or decoded. " +
			"The device retains the sequence gap and lost count and reports the gap to its hub on the next authenticated reconnect.",
		Examples:     []string{exampleShowDoctor, chainDriftFix, "ze show diagnostic doctor-managed-audit-receipt-gap"},
		RelatedCodes: []string{CodeDoctorHubUnreachable, "doctor-managed-audit-dropped"},
	},
	{
		Code:  codeDoctorManagedRelayProfileInvalid,
		Title: "Hub command profile does not exist",
		Description: "The `relay-profile` of a `bus hub client` block is empty, is a name Ze reserves, or names an authorization profile that is neither built in nor defined under system authorization. " +
			"The hub may run no command on this device until it is corrected, and still delivers this device's configuration. " +
			"A commit, a reload and `ze config validate` refuse the value; a start keeps it and reports it.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-managed-relay-profile-invalid"},
	},
}

// managedEventCodes are the codes this package raises on the report bus as
// transient warnings, which the recent-events doctor check reports (see
// docs/architecture/doctor-and-health-checks.md, "Event codes").
var managedEventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorManagedReportFailed},
	{Code: codeDoctorManagedConfigRefused},
	{Code: codeDoctorManagedConfigWaiting},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: managed: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range managedEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: managed: doctor event code registration refused: " + err.Error())
		}
	}
}
