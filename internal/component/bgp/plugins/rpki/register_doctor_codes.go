// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/rpki.

package rpki

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorRPKITableFull fires when VRP or ASPA caches hit their 1,000,000
	// entry cap or route revalidation trackers cannot track additional routes.
	codeDoctorRPKITableFull = "doctor-rpki-table-full"
	// codeDoctorRPKIPeerConfigUnapplied fires when an RPKI peer override cannot
	// be applied (missing static remote IP, or blackhole-exempt without a
	// blackhole community).
	codeDoctorRPKIPeerConfigUnapplied = "doctor-rpki-peer-config-unapplied"
	// codeDoctorRPKIASPAAsTrans fires when a peer configures remote AS 23456
	// with asn4 disabled and ASPA enabled, making every route ASPA Invalid.
	codeDoctorRPKIASPAAsTrans = "doctor-rpki-aspa-as-trans"
	// codeDoctorRPKICacheDown fires when an RTR session group has no cache in
	// sync (no VRPs loaded or serial stale).
	codeDoctorRPKICacheDown = "doctor-rpki-cache-down"
	// codeDoctorRPKICacheErrorReport fires when an RTR cache sends a non-fatal
	// Error Report PDU.
	codeDoctorRPKICacheErrorReport = "doctor-rpki-cache-error-report"
	// codeDoctorRPKIVerdictUndelivered fires when a batch validation command or
	// an RPKI / decorated event emit fails.
	codeDoctorRPKIVerdictUndelivered = "doctor-rpki-verdict-undelivered"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeRPKIUnreachable,
		Title:       "RPKI cache servers unreachable",
		Description: "None of the configured RPKI cache servers accepted a TCP connection within the probe timeout.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeRPKIUnreachable},
	},
	{
		Code:  codeDoctorRPKITableFull,
		Title: "RPKI cache or route revalidation table reached capacity",
		Description: "The VRP or ASPA cache reached its 1,000,000-entry limit and dropped records, or the origin/ASPA " +
			"revalidation tracker reached capacity and stopped tracking additional routes for revalidation. Remedy: inspect " +
			"RPKI cache counts with `ze show bgp rpki` and investigate unexpected cache growth.",
		Examples: []string{exampleDoctorJSON, "ze show bgp rpki", exampleShowDiagPrefix + codeDoctorRPKITableFull},
	},
	{
		Code:  codeDoctorRPKIPeerConfigUnapplied,
		Title: "RPKI peer policy setting cannot be applied",
		Description: "An RPKI action override is configured on a peer without a static remote IP address, or " +
			"`blackhole-exempt` is enabled without a blackhole community configured, so the setting has no effect. Remedy: " +
			"fix the peer's RPKI configuration leaves and run `ze config validate`.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorRPKIPeerConfigUnapplied},
	},
	{
		Code:  codeDoctorRPKIASPAAsTrans,
		Title: "ASPA enabled on a peer using AS_TRANS (23456) without 4-octet ASN support",
		Description: "A peer configures `remote as 23456` with `asn4` disabled while ASPA verification is enabled, so every " +
			"route received from that peer evaluates as ASPA Invalid. Remedy: enable `asn4` capability on the peer or disable " +
			"ASPA for that session.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorRPKIASPAAsTrans},
	},
	{
		Code:  codeDoctorRPKICacheDown,
		Title: "RPKI RTR cache group has no cache in sync",
		Description: "No configured RPKI-to-Router cache server in the session group is currently in sync (no VRPs loaded " +
			"or the cached serial is stale), so origin and ASPA validation may rely on empty or expiring data. Remedy: inspect " +
			"cache sessions with `ze show bgp rpki` and verify RTR connectivity to each cache server.",
		Examples: []string{exampleDoctorJSON, "ze show bgp rpki", exampleShowDiagPrefix + codeDoctorRPKICacheDown},
	},
	{
		Code:  codeDoctorRPKICacheErrorReport,
		Title: "RPKI RTR cache sent a non-fatal Error Report PDU",
		Description: "An RPKI-to-Router cache server replied with a non-fatal Error Report PDU (such as No Data Available), " +
			"so the session could not complete its sync against that cache and will retry or fail over to another cache. " +
			"Remedy: inspect `ze show errors` and `ze show bgp rpki` for the cache address and RTR error code.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorRPKICacheErrorReport},
	},
	{
		Code:  codeDoctorRPKIVerdictUndelivered,
		Title: "RPKI validation verdict or decorated event could not be delivered",
		Description: "Sending a batch validation command to the BGP engine or emitting an RPKI or decorated route event " +
			"failed, so the engine or downstream subscribers may miss updated validation state. Remedy: inspect recent errors " +
			"with `ze show errors` and check `bgp-rpki` and `bgp-rpki-decorator` health with `ze show doctor`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorRPKIVerdictUndelivered},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorRPKICacheErrorReport},
	{Code: codeDoctorRPKIVerdictUndelivered},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: rpki: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: rpki: doctor event code registration refused: " + err.Error())
		}
	}
}
