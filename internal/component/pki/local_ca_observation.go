// Design: docs/architecture/pki/pki-store.md -- runtime doctor uses startup evidence.
// Related: doctor.go -- parsed-config and offline check over the selected source.

package pki

import (
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrLocalCARecovery identifies automatic downgrade recovery that could not
// establish continuity with the original local CA.
var ErrLocalCARecovery = errors.New("automatic recovery would not retain the local CA")

// Keeping the boot verdict even when certificate is nil prevents requests to
// a degraded daemon from opening a new directory on behalf of a remote caller.
type localCAStartupObservation struct {
	source      LocalCASource
	certificate *x509.Certificate
	failure     error
	consumer    atomic.Pointer[diagnostic.Diagnostic]
}

var localCAObservation atomic.Pointer[localCAStartupObservation]

// PublishLocalCAObservation records the accepted source and startup result.
// The caller MUST run the returned function on teardown. Safe for concurrent use.
func PublishLocalCAObservation(source LocalCASource, root *Root, failure error) func() {
	observation := &localCAStartupObservation{source: source, failure: failure}
	if root != nil {
		observation.certificate = root.Certificate()
	}
	localCAObservation.Store(observation)
	if failure != nil {
		logLocalCAFailure(localCAFailure(source.Description(), failure))
	} else if root != nil {
		if source.UsesInline() {
			caLog().Warn("anyone who can read the configuration or its backup can recover the local CA signing key from its $9$ value",
				"code", codeDoctorPKICARootStatus,
				"fix", "restrict access to the configuration and its backups, or configure pki local-ca type location with a private directory")
		}
	}
	return func() { localCAObservation.CompareAndSwap(observation, nil) }
}

// RecordLocalCAStartupFailure preserves the fatal startup cause in the shared
// last-stop record. The caller MUST call it only where startup terminates.
func RecordLocalCAStartupFailure(err error) {
	finding := localCAFailure("", err)
	logLocalCAFailure(finding)
	detail := finding.Message
	if finding.Help != "" {
		detail += ": " + finding.Help
	}
	if err := server.RecordLastStop(server.LastStopEntry{
		Reason: server.LastStopDependencyRefused, DiagnosticCode: finding.Code,
		Detail: detail, Fix: finding.Fix,
	}); err != nil {
		caLog().Warn("could not record why the local CA blocked startup", "error", err,
			"fix", "inspect the Ze startup log", "code", diagnostic.CodeDoctorTLSInvalid)
	}
}

func logLocalCAFailure(finding diagnostic.Diagnostic) {
	logger := caLog()
	switch finding.Code {
	case codeDoctorPKICARootLegacy:
		logger.Error(finding.Message, "why", finding.Help, "fix", finding.Fix, "code", codeDoctorPKICARootLegacy)
	case codeDoctorPKICARootRecovery:
		logger.Error(finding.Message, "why", finding.Help, "fix", finding.Fix, "code", codeDoctorPKICARootRecovery)
	case codeDoctorPKICARootExpiry:
		logger.Error(finding.Message, "why", finding.Help, "fix", finding.Fix, "code", codeDoctorPKICARootExpiry)
	default:
		logger.Error(finding.Message, "why", finding.Help, "fix", finding.Fix, "code", diagnostic.CodeDoctorTLSInvalid)
	}
}

// ReportLocalCAConsumerFailure records a rejected first TLS leaf without
// changing the accepted authority. Safe for concurrent use.
func ReportLocalCAConsumerFailure(err error) {
	finding := localCAFailure("", err)
	caLog().Error(finding.Message, "why", finding.Help, "fix", finding.Fix, "code", diagnostic.CodeDoctorTLSInvalid)
	if observation := localCAObservation.Load(); observation != nil {
		observation.consumer.Store(&finding)
	}
}

var caRootRuntimeDoctorCheck = diagnostic.DoctorCheck{
	Name:         "pki-ca-root-runtime",
	Phase:        diagnostic.DoctorPhaseRuntime,
	Order:        731,
	Component:    reportSource,
	Dependencies: []string{"daemon-state"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes: []string{
		codeDoctorPKICARootStatus, codeDoctorPKICARootExpiry, codeDoctorPKICARootLegacy,
		codeDoctorPKICARootRecovery, diagnostic.CodeDoctorTLSInvalid,
	},
	Check: checkRuntimeCARoot,
}

func checkRuntimeCARoot(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	observation := localCAObservation.Load()
	if observation == nil {
		return nil // No daemon startup published a source.
	}
	var findings []diagnostic.Diagnostic
	source := observation.source.Description()
	if observation.failure != nil {
		findings = append(findings, localCAFailure(source, observation.failure))
	}
	if consumer := observation.consumer.Load(); consumer != nil {
		findings = append(findings, *consumer)
	}
	if cert := observation.certificate; cert != nil {
		fingerprint := sha256.Sum256(cert.Raw)
		var accepted textbuf.Buffer
		accepted.Str(source).Str(" (active local CA, SHA-256 ").Hex(fingerprint[:]).Byte(')')
		findings = append(findings, localCARootFindings(accepted.String(), cert, true)...)
	}
	return findings
}
