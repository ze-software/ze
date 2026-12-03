// Design: docs/architecture/pki/pki-store.md -- doctor inspects the selected local CA.
// Related: local_ca_source.go -- read-only inspection shared with startup.
// Related: local_ca_observation.go -- the daemon's retained startup verdict.

package pki

import (
	"crypto/x509"
	"errors"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// A root has to be replaced on every peer that trusts it, so give operators
// more time than the 30 days a configured listener certificate gets.
const caRootExpiryWarnWindow = 90 * 24 * time.Hour

var caRootNow = time.Now

var caRootDoctorCheck = diagnostic.DoctorCheck{
	Name:         "pki-ca-root",
	Phase:        diagnostic.DoctorPhaseParsedConfig,
	Order:        731,
	Component:    reportSource,
	Dependencies: []string{"config-tree", "storage"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes: []string{
		codeDoctorPKICARootMissing, codeDoctorPKICARootExpiry, codeDoctorPKICARootStatus,
		diagnostic.CodeDoctorTLSInvalid, diagnostic.CodeDoctorStorageUnavailable,
	},
	Check: checkCARoot,
}

var caRootMissingConfigDoctorCheck = diagnostic.DoctorCheck{
	Name:         "pki-ca-root-without-config",
	Phase:        diagnostic.DoctorPhaseMissingConfig,
	Order:        731,
	Component:    reportSource,
	Dependencies: []string{"storage"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorPKICARootMissing, codeDoctorPKICARootExpiry, diagnostic.CodeDoctorTLSInvalid},
	Check:        checkCARootWithoutConfig,
}

func checkCARoot(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, _ := ctx.Tree.(*config.Tree)
	source, err := ParseLocalCASource(tree)
	if err != nil {
		return []diagnostic.Diagnostic{localCAFailure("", err)}
	}
	if active := localCAObservation.Load(); active != nil {
		if !source.Equal(active.source) {
			return []diagnostic.Diagnostic{localCAUnverified(source)}
		}
		// The runtime check reports this source from the startup snapshot.
		return nil
	}
	if !source.UsesLocation() && !source.UsesInline() && ctx.Store == nil {
		help := "the default source requires the store resolved for this start"
		if ctx.TargetStore == diagnostic.TargetStoreAbsent {
			help = "an eligible storeless stdin start can create a process-local CA. Doctor checks this source read-only"
		}
		return []diagnostic.Diagnostic{{
			Code:     diagnostic.CodeDoctorStorageUnavailable,
			Severity: diagnostic.SeverityWarning,
			Message:  "local certificate authority root: refused, this doctor run resolved no storage for " + localCAInspectionAuthority(),
			Help:     help,
			Fix:      "check the storage diagnostic reported by ze doctor",
		}}
	}
	return inspectDoctorLocalCA(source, ctx.Store)
}

func checkCARootWithoutConfig(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if localCAObservation.Load() != nil {
		return nil // The daemon reports its accepted source at runtime.
	}
	if ctx.Store == nil {
		return nil // No selected default store to inspect on this route.
	}
	return inspectDoctorLocalCA(LocalCASource{kind: localCASourceDefault}, ctx.Store)
}

func localCAInspectionAuthority() string {
	var message textbuf.Buffer
	return message.Str("offline caller (effective UID ").Int(int64(os.Geteuid())).Byte(')').String()
}

func inspectDoctorLocalCA(source LocalCASource, store RootStore) []diagnostic.Diagnostic {
	observation := source.Description() + " inspected by " + localCAInspectionAuthority()
	inspection, err := source.Inspect(store)
	if err != nil {
		return []diagnostic.Diagnostic{localCAFailure(observation, err)}
	}
	root := inspection.Root()
	if root == nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPKICARootMissing,
			Severity: diagnostic.SeverityWarning,
			Message:  "no local CA pair at " + observation,
			Help:     "an eligible start generates a root. Export and distribute the new certificate to each client that trusts this node",
			Fix:      showLocalCARootCommand,
		}}
	}
	return localCARootFindings(observation, root.Certificate(), source.UsesLocation() || source.UsesInline())
}

func localCAUnverified(source LocalCASource) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     codeDoctorPKICARootStatus,
		Severity: diagnostic.SeverityInfo,
		Message:  "local CA source " + source.Description() + " passed structural checks; host readiness is unverified",
		Help:     "the request names a source other than the daemon's accepted start selection",
		Fix:      "run ze config validate <config-file> on the target host as the startup user",
	}
}

func localCAFailure(observation string, err error) diagnostic.Diagnostic {
	message := err.Error()
	help := "the selected source could not supply the configured signing pair"
	fix := "check ownership and permissions or configure pki local-ca with a verified complete pair"
	opErr, hasOperatorError := errors.AsType[*opererr.Error](err)
	if hasOperatorError {
		message = opErr.Problem()
		help = opErr.Why()
		fix = opErr.Fix()
	}
	code := diagnostic.CodeDoctorTLSInvalid
	switch {
	case errors.Is(err, ErrLegacyLocalCA):
		code = codeDoctorPKICARootLegacy
	case errors.Is(err, ErrLocalCARecovery):
		code = codeDoctorPKICARootRecovery
		if hasOperatorError {
			if cause, ok := errors.AsType[*opererr.Error](opErr.Unwrap()); ok {
				help += ": " + cause.Problem()
			}
		}
	case errors.Is(err, ErrLocalCAIssuer):
		if reason, ok := errors.AsType[*localCALeafVerifierError](err); ok {
			help += ": " + reason.Error()
		}
	default:
		if validity, ok := errors.AsType[*localCAValidityError](err); ok {
			code = codeDoctorPKICARootExpiry
			help = validity.Error()
		}
	}
	if observation != "" {
		message += " (" + observation + ")"
	}
	return diagnostic.Diagnostic{Code: code, Severity: diagnostic.SeverityError, Message: message, Help: help, Fix: fix}
}

func localCARootFindings(observation string, cert *x509.Certificate, showReady bool) []diagnostic.Diagnostic {
	notAfter := cert.NotAfter.UTC()
	now := caRootNow()
	remaining := notAfter.Sub(now)
	date := notAfter.Format(time.RFC3339)
	var message textbuf.Buffer
	message.Str("local CA at ").Str(observation)
	const replace = "configure pki local-ca with a current complete pair and update trust on every client"
	if remaining <= 0 {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPKICARootExpiry,
			Severity: diagnostic.SeverityError,
			Message:  message.Str(" expired on ").Str(date).String(),
			Help:     "clients reject the expired authority even when the daemon still holds it",
			Fix:      replace,
		}}
	}
	if remaining < caRootExpiryWarnWindow {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorPKICARootExpiry,
			Severity: diagnostic.SeverityWarning,
			Message:  message.Str(" expires in ").Int(int64(daysUntil(now, notAfter))).Str(" days on ").Str(date).String(),
			Help:     "each client trusting this node needs the replacement root before the current one expires",
			Fix:      replace,
		}}
	}
	if !showReady {
		return nil // A healthy default store needs no offline finding.
	}
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorPKICARootStatus,
		Severity: diagnostic.SeverityInfo,
		Message:  message.Str(" is valid through ").Str(date).String(),
		Fix:      showLocalCARootCommand,
	}}
}
