// Design: docs/architecture/doctor-and-health-checks.md -- the problems the sysctl plugin reports
// Related: sysctl.go -- the store, which reports a value it cannot put back and a default conflict
// Related: register.go -- the event handlers, which report a payload they cannot read
// Related: register_doctor_codes.go -- the codes

package sysctl

import (
	"log/slog"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// warnWriteFailed logs and raises that Ze could not put key at the value it must have. problem
// names the key. The raise only enters a queue, so a caller can hold s.mu.
func (s *store) warnWriteFailed(key, problem string, cause error) {
	const fix = showSysctlCommand
	reportErr := s.issues.RaiseError(codeDoctorSysctlWriteFailed, fitUTF8Bound(key, rpc.ReportSubjectMax),
		fitUTF8Bound(problem+": "+cause.Error(), rpc.ReportMessageMax), fix, func(err error) {
			s.log.Warn("sysctl: the daemon did not take the report of a kernel tunable that Ze could not put back",
				"key", key, "err", err, "fix", fix, "code", codeDoctorSysctlWriteFailed)
		})
	s.log.Warn("sysctl: "+problem, "key", key, "err", cause, "fix", fix,
		"code", codeDoctorSysctlWriteFailed, issuequeue.Outcome(reportErr))
}

// warnDefaultConflict logs and raises that nowSource takes over key, for which beforeSource asked
// another value. The raise only enters a queue, so a caller can hold s.mu.
func (s *store) warnDefaultConflict(key, before, beforeSource, now, nowSource string) {
	fix := "set sysctl setting " + configtext.QuoteCommandWord(key) + " value " + configtext.QuoteCommandWord(now)
	problem := nowSource + " sets " + key + " to " + now + ", but " + beforeSource + " asked for " + before +
		"; Ze uses the last one, and a configured value wins over both"
	reportErr := s.issues.RaiseError(codeDoctorSysctlDefaultConflict, fitUTF8Bound(key, rpc.ReportSubjectMax),
		fitUTF8Bound(problem, rpc.ReportMessageMax), fix, func(err error) {
			s.log.Warn("sysctl: the daemon did not take the report of two values for one kernel tunable",
				"key", key, "err", err, "fix", fix, "code", codeDoctorSysctlDefaultConflict)
		})
	s.log.Warn("sysctl: default overwritten", "key", key,
		"old-value", before, "old-source", beforeSource, "new-value", now, "new-source", nowSource,
		"fix", fix, "code", codeDoctorSysctlDefaultConflict, issuequeue.Outcome(reportErr))
}

// warnUndecodedEvent logs and raises that the payload of an event is not the JSON of its type.
// Plugins build these payloads, never the operator, so that is a defect.
func warnUndecodedEvent(log *slog.Logger, issues *issuequeue.Queue, eventType string, cause error) {
	const fix = showErrorsCommand
	message := "the sysctl plugin cannot read a " + eventType + " event, so it changed no kernel tunable for it: " + cause.Error()
	reportErr := issues.RaiseError(diagnostic.CodeDoctorInternalDefect, "sysctl "+eventType,
		fitUTF8Bound(message, rpc.ReportMessageMax), fix, func(err error) {
			log.Warn("sysctl: the daemon did not take the report of an event that cannot be read",
				"event", eventType, "err", err, "fix", fix, "code", diagnostic.CodeDoctorInternalDefect)
		})
	log.Warn("sysctl: cannot read an event, so no kernel tunable changed for it",
		"event", eventType, "err", cause, "fix", fix,
		"code", diagnostic.CodeDoctorInternalDefect, issuequeue.Outcome(reportErr))
}
