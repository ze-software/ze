// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/l2tp/pppoe.

package pppoe

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	codeDoctorPPPoEUnavailable = "doctor-pppoe-unavailable"
	codeDoctorPPPoEUnknown     = "doctor-pppoe-unknown"
	codeDoctorPPPoEBackendLost = "doctor-pppoe-backend-lost"
)

const (
	backendLifecycleSource  = "pppoe-lifecycle"
	backendLifecycleSubject = "backend"
	backendLifecycleFix     = "show warnings"
	doctorJSONExample       = "ze doctor '|' json"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorPPPoEUnavailable,
		Title: "PPPoE session socket unavailable",
		Description: "The configuration uses the pppoe subsystem and the kernel does not provide the PPPoE socket (CONFIG_PPPOE). " +
			"The probe opens and closes an AF_PPPOX PX_PROTO_OE socket, which loads pppoe on a modular kernel and changes nothing. This is an ERROR: the daemon refuses to start, and a Docker host that runs " +
			"Ze's labs is refused on it too. Remedy: run a kernel built with CONFIG_PPPOE, such as Ze's own runtime kernel.",
		Examples:     []string{doctorJSONExample, "ze show diagnostic doctor-pppoe-unavailable"},
		RelatedCodes: []string{codeDoctorPPPoEUnknown},
	},
	{
		Code:  codeDoctorPPPoEUnknown,
		Title: "PPPoE session socket support could not be determined",
		Description: "The configuration uses the pppoe subsystem and the probe for the PPPoE socket (CONFIG_PPPOE) gave no verdict, " +
			"usually because the process lacks a privilege the probe needs. This is a WARNING for the " +
			"daemon and a refusal for a Docker host that runs Ze's labs. The message carries the reason.",
		Examples:     []string{doctorJSONExample, "ze show diagnostic doctor-pppoe-unknown"},
		RelatedCodes: []string{codeDoctorPPPoEUnavailable},
	},
	{
		Code:  codeDoctorPPPoEBackendLost,
		Title: "PPPoE session data plane lost",
		Description: "The selected session data-plane backend disconnected or was withdrawn after losing its supervised process. " +
			"PPPoE drained active sessions without PADT, closed its access leases, and holds discovery paused until the backend reconnects.",
		Examples: []string{doctorJSONExample, "ze show diagnostic doctor-pppoe-backend-lost"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: pppoe: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "pppoe-backend-lifecycle",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        756,
		Component:    "l2tp",
		Dependencies: []string{"pppoe-backend"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorPPPoEBackendLost},
		Check:        checkBackendLost,
	}); err != nil {
		panic("BUG: pppoe: lifecycle doctor check registration refused: " + err.Error())
	}
	health.Register("pppoe-backend-lifecycle", report.HealthProbeDegraded(codeDoctorPPPoEBackendLost))
}

func reportBackendLost(backendName string) {
	msg := "PPPoE session data-plane backend lost; waiting for recovery"
	if backendName != "" {
		var buf textbuf.Buffer
		msg = buf.Reset().
			Str("PPPoE session data-plane backend ").
			Str(backendName).
			Str(" lost; waiting for recovery").
			String()
	}
	report.RaiseWarningFix(backendLifecycleSource, codeDoctorPPPoEBackendLost, backendLifecycleSubject,
		msg, backendLifecycleFix, map[string]any{"backend": backendName})
}

func clearBackendLost() {
	report.ClearWarning(backendLifecycleSource, codeDoctorPPPoEBackendLost, backendLifecycleSubject)
}

func checkBackendLost(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	var findings []diagnostic.Diagnostic
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source != backendLifecycleSource {
			continue
		}
		if issue.Code != codeDoctorPPPoEBackendLost {
			continue
		}
		findings = append(findings, diagnostic.Diagnostic{
			Code:     codeDoctorPPPoEBackendLost,
			Severity: diagnostic.SeverityWarning,
			Message:  issue.Message,
			Fix:      backendLifecycleFix,
		})
	}
	if len(findings) != 0 {
		return findings
	}
	status, reason := report.HealthProbeDegraded(codeDoctorPPPoEBackendLost)()
	if status != health.StatusHealthy {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPPPoEBackendLost,
			Severity: diagnostic.SeverityWarning,
			Message:  reason,
			Fix:      backendLifecycleFix,
		}}
	}
	return findings
}
