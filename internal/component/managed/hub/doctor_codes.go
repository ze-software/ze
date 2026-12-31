// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/managed/hub.
// Related: register.go -- init calls registerManagedDoctorCodes and registers managedEventCodes.

package hub

import (
	"errors"
	"io"
	"net"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// CodeDoctorManagedClientNotifyDropped is the doctor diagnostic code "doctor-managed-client-notify-dropped".
	CodeDoctorManagedClientNotifyDropped = "doctor-managed-client-notify-dropped"
	// CodeDoctorManagedConfigFetchUndelivered is the doctor diagnostic code "doctor-managed-config-fetch-undelivered".
	CodeDoctorManagedConfigFetchUndelivered = "doctor-managed-config-fetch-undelivered"
	// CodeDoctorHubManagedCollision is the doctor diagnostic code "doctor-hub-managed-collision".
	CodeDoctorHubManagedCollision = "doctor-hub-managed-collision"
	// CodeDoctorManagedServerUnavailable reports managed server startup failure.
	CodeDoctorManagedServerUnavailable = "doctor-managed-server-unavailable"
	// CodeDoctorManagedListenerUnbound is the doctor diagnostic code "doctor-managed-listener-unbound".
	CodeDoctorManagedListenerUnbound = "doctor-managed-listener-unbound"
	// CodeDoctorManagedDeviceRecordUnwritable reports device history that could not be saved.
	CodeDoctorManagedDeviceRecordUnwritable = "doctor-managed-device-record-unwritable"
	// CodeDoctorManagedDeviceRecordUnreadable reports a stored record this hub cannot read.
	CodeDoctorManagedDeviceRecordUnreadable = "doctor-managed-device-record-unreadable"
	// CodeDoctorManagedDeviceConfigUnreadable reports a device configuration this hub stores and cannot read.
	CodeDoctorManagedDeviceConfigUnreadable = "doctor-managed-device-config-unreadable"
	// CodeDoctorManagedClientRejected is the doctor diagnostic code "doctor-managed-client-rejected".
	CodeDoctorManagedClientRejected = "doctor-managed-client-rejected"
	// CodeDoctorManagedCertificateRefused reports remote addresses that refused the hub's managed TLS certificate.
	CodeDoctorManagedCertificateRefused = "doctor-managed-certificate-refused"
	// CodeDoctorManagedHandshakeSaturated reports that the hub's unauthenticated managed handshake cap was reached.
	CodeDoctorManagedHandshakeSaturated = "doctor-managed-handshake-saturated"
	// CodeDoctorManagedHistoryCheckpointFailed reports that a hub metric history checkpoint or deletion flush failed.
	CodeDoctorManagedHistoryCheckpointFailed = "doctor-managed-history-checkpoint-failed"
	// CodeDoctorManagedHistoryCapacityPressure reports that hub metric history shortened retention under its byte cap.
	CodeDoctorManagedHistoryCapacityPressure = "doctor-managed-history-capacity-pressure"
	// CodeDoctorManagedHistoryCorrupt reports a stored fleet metric history record or shard that could not be decoded.
	CodeDoctorManagedHistoryCorrupt = "doctor-managed-history-corrupt"
	// CodeDoctorManagedChainDrift reports a managed configuration SHA-1 hash chain mismatch whose resync did not converge.
	CodeDoctorManagedChainDrift = "doctor-managed-chain-drift"
	// CodeDoctorManagedChainUnreadable reports a persisted managed configuration hash chain key that could not be read or decoded.
	CodeDoctorManagedChainUnreadable = "doctor-managed-chain-unreadable"
	// CodeDoctorManagedAuditWriteFailed reports that persisting hub fleet audit pages or manifest failed.
	CodeDoctorManagedAuditWriteFailed = "doctor-managed-audit-write-failed"
	// CodeDoctorManagedAuditDropped reports that hub fleet audit events were dropped on queue saturation or a device reported a receipt outbox overflow gap.
	CodeDoctorManagedAuditDropped = "doctor-managed-audit-dropped"
	// CodeDoctorManagedAuditCorrupt reports unreadable hub fleet audit manifest or page keys skipped on startup load.
	CodeDoctorManagedAuditCorrupt = "doctor-managed-audit-corrupt"
	// CodeDoctorManagedTaskWriteFailed reports that persisting hub fleet task records failed.
	CodeDoctorManagedTaskWriteFailed = "doctor-managed-task-write-failed"
	// CodeDoctorManagedTaskCorrupt reports unreadable hub fleet task records skipped on startup load or missing/corrupt high-water mark.
	CodeDoctorManagedTaskCorrupt = "doctor-managed-task-corrupt"

	exampleShowDoctor             = "ze show doctor"
	exampleShowErrors             = "ze show errors"
	exampleDoctorJSON             = "ze doctor '|' json"
	exampleShowFleetSampleStorage = "ze show fleet sample storage"
	fixShowErrors                 = "ze show errors"
	fixShowWarnings               = "ze show warnings"
	subjectCutMark                = "..."
)

// managedDoctorDiagnosticCodes is the explanation metadata for the managed hub
// doctor codes this package owns.
var managedDoctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorManagedClientNotifyDropped,
		Title: "Managed client not told of a config change",
		Description: "The daemon could not tell a connected managed client that its configuration changed, because the notice could not be built or the client did not accept it, " +
			"so the client keeps the configuration it had until it fetches again. A client that did not accept the notice is disconnected, and it fetches when it reconnects. " +
			"The event names the client and the cause.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show diagnostic doctor-managed-client-notify-dropped"},
	},
	{
		Code:  CodeDoctorManagedConfigFetchUndelivered,
		Title: "Managed client config-fetch answer not delivered",
		Description: "The hub built a configuration response for a connected managed client's config-fetch request, but sending that response over the live connection failed, " +
			"so the client does not receive the updated configuration until it retries or reconnects. " +
			"The event names the client and the transport error without exposing any client secret.",
		Examples:     []string{exampleShowDoctor, exampleShowErrors, managedConfigFetchFix, "ze show diagnostic doctor-managed-config-fetch-undelivered"},
		RelatedCodes: []string{CodeDoctorManagedClientNotifyDropped, CodeDoctorManagedClientRejected},
	},
	{
		Code:  CodeDoctorHubManagedCollision,
		Title: "Managed client listener cannot bind",
		Description: "A plugin/hub/server block declares managed clients on the address the plugin acceptor binds. " +
			"The acceptor takes the FIRST server block and the managed listener takes every block that declares client entries, so a shared address is asked of the kernel twice. " +
			"The acceptor binds it, the managed listener is skipped, and every managed client that dials that address is dropped by an acceptor which routes only to a plugin waiter. " +
			"Move the client entries to a server block with its own port.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-hub-managed-collision"},
	},
	{
		Code:        CodeDoctorManagedServerUnavailable,
		Title:       "Managed device registry failed to start",
		Description: "The hub could not start its managed server. Its fleet registry and listeners are unavailable until startup succeeds.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic doctor-managed-server-unavailable"},
	},
	{
		Code:  CodeDoctorManagedListenerUnbound,
		Title: "Managed client listener did not bind",
		Description: "A hub server block declares managed clients, and its address could not be bound for a reason other than the plugin acceptor holding it, " +
			"so managed clients that dial that address are not served. The row names the address and the socket or certificate error.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic doctor-managed-listener-unbound"},
		RelatedCodes: []string{CodeDoctorHubManagedCollision},
	},
	{
		Code:        CodeDoctorManagedDeviceRecordUnwritable,
		Title:       "Managed device history could not be saved",
		Description: "The running hub retains this device's facts in memory. An error writing its record leaves its durable history behind. The next device event retries it.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic doctor-managed-device-record-unwritable"},
	},
	{
		Code:        CodeDoctorManagedDeviceRecordUnreadable,
		Title:       "Stored managed device history cannot be read",
		Description: "The hub retains the unreadable record. A new device event replaces it, or the operator can delete the key to forget its history.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic doctor-managed-device-record-unreadable"},
	},
	{
		Code:  CodeDoctorManagedDeviceConfigUnreadable,
		Title: "Stored configuration of a managed device cannot be read",
		Description: "The hub could not read the configuration it stores for a device while it answered a fleet command, so `show fleet devices`, `show fleet device inventory`, `show fleet device health` and `show fleet health` are refused until the read succeeds, and so is any of the `show fleet device` commands that names that device. " +
			"The event names the device and the cause. A caller who may not read that device is refused without them.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-device-config-unreadable"},
		RelatedCodes: []string{CodeDoctorManagedDeviceRecordUnreadable},
	},
	{
		Code:  CodeDoctorManagedClientRejected,
		Title: "Managed client refused or rejected its config",
		Description: "A managed client was refused because a client of the same name is already connected, the client rejected the configuration the daemon sent it, " +
			"an unknown name or bad token failed authentication, or a connection ended before naming a client without a certificate-rejection TLS alert. " +
			"The row names the client or remote address and its last failure.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-managed-client-rejected"},
	},
	{
		Code:  CodeDoctorManagedCertificateRefused,
		Title: "Remote device refused the hub's managed certificate",
		Description: "A connection to the managed listener ended during the TLS handshake with a certificate-rejection TLS alert (bad_certificate, unsupported_certificate, certificate_revoked, certificate_expired, certificate_unknown, or unknown_ca). " +
			"The row names the remote address, how many times and when it refused, the alert, the certificate the listener presents now, and any devices whose last session came from that address.",
		Examples:     []string{exampleShowDoctor, "ze show fleet devices", "ze show diagnostic doctor-managed-certificate-refused"},
		RelatedCodes: []string{CodeDoctorManagedClientRejected, "doctor-hub-certificate-unverified"},
	},
	{
		Code:  CodeDoctorManagedHandshakeSaturated,
		Title: "Managed listener handshake cap reached",
		Description: "All 32 unauthenticated handshake slots of the managed listener were occupied at the same time, so new connections waited until an in-flight handshake completed or timed out. " +
			"The row names when the cap was last reached, how many times it was reached, and the remote addresses holding slots.",
		Examples:     []string{exampleShowDoctor, "ze show fleet devices", "ze show diagnostic doctor-managed-handshake-saturated"},
		RelatedCodes: []string{CodeDoctorManagedClientRejected, "doctor-hub-handshake-failed"},
	},
	{
		Code:  CodeDoctorManagedHistoryCheckpointFailed,
		Title: "Managed metric history checkpoint failed",
		Description: "The hub could not write one or more fleet metric history shards, latest observations, or deletion intents to its state store. " +
			"Dirty history stays in memory for retry on the next checkpoint, healthy committed shards remain readable, and the row reports the error and the age since the last successful checkpoint.",
		Examples: []string{exampleShowDoctor, exampleShowFleetSampleStorage, "ze show diagnostic doctor-managed-history-checkpoint-failed"},
	},
	{
		Code:  CodeDoctorManagedHistoryCapacityPressure,
		Title: "Managed metric history reached its storage cap",
		Description: "Hub-side fleet metric history reached either its per-device or hub-wide byte budget and shortened effective retention oldest-first while preserving recent samples and each device's latest observation. " +
			"Raise bus hub history device-budget-bytes or hub-budget-bytes, or lower retention-days to clear the pressure.",
		Examples: []string{exampleShowDoctor, exampleShowFleetSampleStorage, "ze show diagnostic doctor-managed-history-capacity-pressure"},
	},
	{
		Code:  CodeDoctorManagedHistoryCorrupt,
		Title: "Stored managed metric history shard could not be decoded",
		Description: "A persisted fleet metric history latest record or compressed shard failed size, version, or integrity validation on startup load and was skipped while healthy shards remained readable. " +
			"The next valid sample report replaces the damaged key.",
		Examples: []string{exampleShowDoctor, exampleShowFleetSampleStorage, "ze show diagnostic doctor-managed-history-corrupt"},
	},
	{
		Code:  CodeDoctorManagedChainDrift,
		Title: "Managed configuration hash chain did not converge",
		Description: "A managed client and its hub disagreed on their configuration SHA-1 hash chain, and both diff-based resync and full configuration replay failed to make them agree. " +
			"The client keeps running its last committed configuration instead of the hub's latest configuration until the cause is fixed and a later resync or reconnect succeeds. " +
			"Run `ze show fleet` and `ze show doctor` to inspect the reported chain hashes, sync state, and failure cause.",
		Examples:     []string{exampleShowDoctor, "ze show fleet", "ze show diagnostic doctor-managed-chain-drift"},
		RelatedCodes: []string{CodeDoctorManagedChainUnreadable, CodeDoctorManagedClientRejected},
	},
	{
		Code:  CodeDoctorManagedChainUnreadable,
		Title: "Stored managed configuration hash chain cannot be read",
		Description: "A persisted managed configuration hash chain key (`meta/managed/chain-state` on a client or `meta/managed/client/<name>/chain` on a hub) failed storage read, write, or JSON decoding. " +
			"Because the stored chain head is unreadable, Ze does not treat it as absent and waits for the next successful full configuration replay to overwrite and heal it. " +
			"Run `ze show data check` to inspect the state store for damaged keys.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-chain-unreadable"},
		RelatedCodes: []string{CodeDoctorManagedChainDrift, CodeDoctorManagedDeviceRecordUnreadable},
	},
	{
		Code:  CodeDoctorManagedAuditWriteFailed,
		Title: "Managed fleet audit log write failed",
		Description: "The hub could not persist a batch of fleet audit pages or its manifest to the live state store. " +
			"Configuration delivery continues without blocking and previously published audit history remains readable until a later write succeeds.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-audit-write-failed"},
		RelatedCodes: []string{CodeDoctorManagedAuditDropped, CodeDoctorManagedAuditCorrupt},
	},
	{
		Code:  CodeDoctorManagedAuditDropped,
		Title: "Managed fleet audit events dropped or receipt gap reported",
		Description: "The hub's bounded fleet audit admission queue dropped one or more events under overload, or a managed device reported an overflow gap in its offline fleet mode-change receipt outbox. " +
			"Configuration delivery continues without blocking while evidence of the loss stays visible.",
		Examples:     []string{exampleShowDoctor, fixShowWarnings, "ze show diagnostic doctor-managed-audit-dropped"},
		RelatedCodes: []string{CodeDoctorManagedAuditWriteFailed, "doctor-managed-audit-receipt-gap"},
	},
	{
		Code:  CodeDoctorManagedAuditCorrupt,
		Title: "Stored managed fleet audit history cannot be read",
		Description: "One or more persisted fleet audit manifest or page keys failed read, size, or strict JSON validation on startup load and were skipped while healthy audit pages remained readable. " +
			"New fleet audit entries continue with strictly higher sequence numbers.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-audit-corrupt"},
		RelatedCodes: []string{CodeDoctorManagedAuditWriteFailed, CodeDoctorManagedDeviceRecordUnreadable},
	},
	{
		Code:  CodeDoctorManagedTaskWriteFailed,
		Title: "Managed fleet task store write failed",
		Description: "The hub could not persist fleet task headers, target pages, answers, or number mark keys to its live state store. " +
			"Push tasks and in-flight results continue in memory marked not saved while storage errors remain visible.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-task-write-failed"},
		RelatedCodes: []string{CodeDoctorManagedTaskCorrupt, CodeDoctorManagedAuditWriteFailed},
	},
	{
		Code:  CodeDoctorManagedTaskCorrupt,
		Title: "Stored managed fleet task history cannot be read",
		Description: "One or more persisted fleet task headers, target pages, answers, or the task number mark key failed read, size, or strict JSON validation on startup load and were skipped while healthy tasks remained readable. " +
			"When the number mark is missing with existing tasks or cannot be read, sequential numbering pauses and tasks use random identifiers.",
		Examples:     []string{exampleShowDoctor, managedChainCheckFix, "ze show diagnostic doctor-managed-task-corrupt"},
		RelatedCodes: []string{CodeDoctorManagedTaskWriteFailed, CodeDoctorManagedAuditCorrupt},
	},
}

// registerManagedDoctorCodes registers this package's managed hub doctor diagnostic codes.
func registerManagedDoctorCodes() {
	for _, meta := range managedDoctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: managed/hub: doctor code registration refused: " + err.Error())
		}
	}
}

// fitSubject returns subject cut to the longest subject the report bus accepts,
// at a UTF-8 rune boundary and ending in subjectCutMark when it was cut.
func fitSubject(subject string) string {
	if len(subject) <= report.SubjectMax {
		return subject
	}
	cut := report.SubjectMax - len(subjectCutMark)
	for cut > 0 && !utf8.RuneStart(subject[cut]) {
		cut--
	}
	return subject[:cut] + subjectCutMark
}

// busFix returns fix when the report bus can carry it, and fallback when it cannot.
func busFix(fix, fallback string) string {
	if len(fix) <= report.FixMax {
		return fix
	}
	return fallback
}

// isClosedConnErr reports whether err indicates the peer connection or pipe is
// already closed.
func isClosedConnErr(err error) bool {
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	return errors.Is(err, rpc.ErrMuxConnClosed)
}
