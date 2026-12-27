// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-role.
// Related: role.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-peer-no-role check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-role.

package role

import (
	"strconv"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// roleRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-role.
	// Distinct from bgp-peer-no-role and bgp-role-config (post-config checks in register.go).
	roleRuntimeDoctorName = "bgp-role-runtime"

	fixShowDoctor        = "ze show doctor"
	fixShowErrors        = "ze show errors"
	fixConfigValidate    = "ze config validate"
	fixShowBGPPeerPrefix = "ze show bgp peer | limit ip "
)

// raiseRoleInternalDefect queues a transient error event under
// diagnostic.CodeDoctorInternalDefect (AC-80) without blocking the caller.
// Safe for concurrent use.
func (r *roleRun) raiseRoleInternalDefect(subject, detail string) error {
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	boundedMsg := fitReportText(detail, rpc.ReportMessageMax)
	return r.issues.Load().RaiseError(diagnostic.CodeDoctorInternalDefect, boundedSubject, boundedMsg, fixShowErrors, func(cbErr error) {
		r.log.Warn("bgp-role: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"fix", fixShowErrors,
			"subject", boundedSubject,
			"error", cbErr)
	})
}

func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// roleRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-role.
func roleRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  roleRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPRoleRoutesDropped,
			codeDoctorBGPRoleMismatch,
		},
	}}
}

// answerRuntimeDoctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-role.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (r *roleRun) answerRuntimeDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != roleRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-role has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-role.",
			fixShowDoctor,
		)
	}
	return r.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-role runtime health findings across
// AC-59 (per-peer Role Mismatch refusals) and AC-58 (role/OTC route drops in
// the last hour).
// Safe for concurrent use.
func (r *roleRun) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	mismatches := r.roleMismatchesSnapshot()
	drops := r.recentDropsSnapshot(r.now())
	if len(mismatches) == 0 && len(drops) == 0 {
		return nil
	}

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(mismatches)+len(drops))
	for _, rec := range mismatches {
		var tb textbuf.Buffer
		tb.Str("bgp-role: ")
		if rec.networkInstance != "" {
			tb.Str("network instance ").Str(rec.networkInstance).Byte(' ')
		}
		tb.Str("session with peer ").Str(rec.peer).
			Str(" was refused with RFC 9234 Role Mismatch (local role: ").Str(rec.localRole).
			Str(", received role: ").Str(rec.receivedRole)
		if rec.reason != "" {
			tb.Str("; ").Str(rec.reason)
		}
		tb.Str("); the session cannot establish until the configured role matches the peer.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRoleMismatch,
			Severity: string(diagnostic.SeverityError),
			Message:  tb.String(),
			Fix:      roleMismatchFix(rec),
		})
	}
	for _, d := range drops {
		var tb textbuf.Buffer
		tb.Str("bgp-role: ")
		if d.networkInstance != "" {
			tb.Str("network instance ").Str(d.networkInstance).Byte(' ')
		}
		tb.Str("dropped ").Uint(d.count).Str(" route")
		if d.count != 1 {
			tb.Byte('s')
		}
		tb.Str(" for peer ").Str(d.peer).
			Str(" in the last hour (reason: ").Str(d.reason).
			Str("); RFC 9234 role or OTC leak protection rejected or suppressed these routes.")
		var fixBuf textbuf.Buffer
		if d.networkInstance == "" {
			fixBuf.Str(fixShowBGPPeerPrefix).Str(d.peer)
		} else {
			fixBuf.Str("ze show network instance ").Str(d.networkInstance).Str(" bgp peer | limit ip ").Str(d.peer)
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRoleRoutesDropped,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixBuf.String(),
		})
	}
	return findings
}

func roleMismatchFix(rec roleMismatchRecord) string {
	if rec.group != "" {
		if rec.isDynamic {
			return roleConfigFixInInstance(rec.networkInstance, rec.group, "", fixRoleImportSuffix)
		}
		return roleConfigFixInInstance(rec.networkInstance, rec.group, rec.peer, fixRoleImportSuffix)
	}
	return roleConfigFixInInstance(rec.networkInstance, "", rec.peer, fixRoleImportSuffix)
}
