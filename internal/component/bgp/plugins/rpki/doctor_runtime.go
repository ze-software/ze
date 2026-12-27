// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-rpki.
// Related: rpki.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-rpki-cache-servers host-probe check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rpki.

package rpki

import (
	"net"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// rpkiRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rpki.
	// Distinct from bgp-rpki-cache-servers (doctor.go) and bgp-rpki-config (register.go).
	rpkiRuntimeDoctorName = "bgp-rpki-runtime"

	fixShowDoctor   = "ze show doctor"
	fixShowErrors   = "ze show errors"
	fixShowRPKI     = "ze show bgp rpki"
	fixShowRPKIASPA = "ze show bgp rpki | aspas"

	// firstAttemptMax is how long the first attempt may run before the group is
	// reported. It is above the 30 second bound of the dial and TLS handshake.
	// Past it, the cache connected but sent no complete set, and the read
	// deadline that ends such an attempt is the two-hour Expire Interval, which
	// every received PDU renews.
	firstAttemptMax = time.Minute
)

// raiseRPKIInternalDefect queues a transient error event under
// diagnostic.CodeDoctorInternalDefect (AC-80 / AC-82) without blocking.
// Safe for concurrent use (including when q is nil).
func raiseRPKIInternalDefect(q *issuequeue.Queue, subject, detail string) error {
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	boundedMsg := fitReportText(detail, rpc.ReportMessageMax)
	return q.RaiseError(diagnostic.CodeDoctorInternalDefect, boundedSubject, boundedMsg, fixShowErrors, func(cbErr error) {
		logger().Warn("rpki: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"fix", fixShowErrors,
			"subject", boundedSubject,
			"error", cbErr)
	})
}

// raiseVerdictUndelivered queues a transient error event under
// codeDoctorRPKIVerdictUndelivered (AC-67) without blocking.
// Safe for concurrent use.
func (rp *rPKIPlugin) raiseVerdictUndelivered(subject, detail string) error {
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	boundedMsg := fitReportText(detail, rpc.ReportMessageMax)
	return rp.issues.RaiseError(codeDoctorRPKIVerdictUndelivered, boundedSubject, boundedMsg, fixShowDoctor, func(cbErr error) {
		logger().Warn("rpki: failed to report undelivered verdict to daemon",
			"code", codeDoctorRPKIVerdictUndelivered,
			"fix", fixShowDoctor,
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

// rpkiRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-rpki.
func rpkiRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  rpkiRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorRPKITableFull,
			codeDoctorRPKICacheDown,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rpki.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rp *rPKIPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != rpkiRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-rpki has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rpki.",
			fixShowDoctor,
		)
	}
	return rp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-rpki runtime health findings across
// AC-61 (VRP, ASPA, ASPA tracker, and origin tracker capacity overflow) and
// AC-64 (RTR session group with no cache in sync).
// Safe for concurrent use.
func (rp *rPKIPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic

	if rp.cache != nil {
		if full, size, limit := rp.cache.overflowStatus(); full {
			findings = append(findings, tableFullDiagnostic("VRP cache", size, limit,
				"additional VRPs were dropped, so origin validation may miss covering ROAs", fixShowRPKI))
		}
	}
	if rp.aspaCache != nil {
		if full, size, limit := rp.aspaCache.overflowStatus(); full {
			findings = append(findings, tableFullDiagnostic("ASPA cache", size, limit,
				"additional ASPA records were dropped, so ASPA path verification may miss provider authorizations", fixShowRPKIASPA))
		}
	}
	for _, entry := range rp.allInstances() {
		instLabel := ""
		fix := fixShowRPKI
		if entry.name != "" {
			instLabel = " (network instance " + entry.name + ")"
			fix = "ze show network instance " + entry.name + " bgp rpki"
		}
		if entry.state.aspaTracker != nil {
			if full, size, limit := entry.state.aspaTracker.overflowStatus(); full {
				findings = append(findings, tableFullDiagnostic("ASPA route tracker"+instLabel, size, limit,
					"additional routes are not tracked for ASPA re-validation when the cache changes", fix))
			}
		}
		if entry.state.originTracker != nil {
			if full, size, limit := entry.state.originTracker.overflowStatus(); full {
				findings = append(findings, tableFullDiagnostic("origin route tracker"+instLabel, size, limit,
					"additional routes are not tracked for RFC 6811 origin re-validation when the VRP set changes", fix))
			}
		}
	}

	if rp.active.Load() {
		snaps := rp.snapshots()
		if firstAttemptSettled(snaps, time.Now()) && !anyCacheInSync(snaps) {
			findings = append(findings, cacheGroupDownDiagnostic(snaps))
		}
	}

	return findings
}

func tableFullDiagnostic(tableName string, size, limit int, impact, fix string) rpc.DoctorCheckDiagnostic {
	var tb textbuf.Buffer
	tb.Str("bgp-rpki: ").Str(tableName).
		Str(" reached its capacity limit (size: ").Int(int64(size)).
		Str(", limit: ").Int(int64(limit)).
		Str("); ").Str(impact).Byte('.')
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorRPKITableFull,
		Severity: string(diagnostic.SeverityError),
		Message:  tb.String(),
		Fix:      fix,
	}
}

// firstAttemptSettled reports whether a cache of the group answered, failed, or
// ran past firstAttemptMax since the group started. Until then no cache is known
// to be down.
func firstAttemptSettled(snaps []SessionSnapshot, now time.Time) bool {
	for _, snap := range snaps {
		if !snap.LastSync.IsZero() {
			return true
		}
		// A failed attempt always sets the time of the next one.
		if !snap.NextRetry.IsZero() {
			return true
		}
		if snap.FirstAttempt.IsZero() {
			continue
		}
		if now.Sub(snap.FirstAttempt) > firstAttemptMax {
			return true
		}
	}
	return false
}

func anyCacheInSync(snaps []SessionSnapshot) bool {
	for _, snap := range snaps {
		if snap.Synced && !snap.Stale {
			return true
		}
	}
	return false
}

func cacheGroupDownDiagnostic(snaps []SessionSnapshot) rpc.DoctorCheckDiagnostic {
	var tb textbuf.Buffer
	tb.Str("bgp-rpki: no RTR cache server in the session group is in sync, so origin and ASPA validation may rely on empty or stale data: ")
	for i, snap := range snaps {
		if i > 0 {
			tb.Str("; ")
		}
		tb.Str(net.JoinHostPort(snap.Address, strconv.Itoa(int(snap.Port)))).
			Str(" (last-sync: ")
		if snap.LastSync.IsZero() {
			tb.Str("never")
		} else {
			tb.Str(snap.LastSync.UTC().Format(time.RFC3339))
		}
		tb.Str(", next-retry: ")
		if snap.NextRetry.IsZero() {
			tb.Str("pending")
		} else {
			tb.Str(snap.NextRetry.UTC().Format(time.RFC3339))
		}
		tb.Byte(')')
	}
	tb.Byte('.')
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorRPKICacheDown,
		Severity: string(diagnostic.SeverityError),
		Message:  tb.String(),
		Fix:      fixShowRPKI,
	}
}
