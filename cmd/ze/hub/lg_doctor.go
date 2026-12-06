// Design: docs/architecture/pki/tls-listeners.md -- each looking-glass entry chooses HTTPS or HTTP, one rule for start, reload and doctor
//
// Always on, although the looking glass itself is tagged (ze_lg): the reload
// path (listener_migrate.go) logs under these codes in every build, and the
// untagged tests judge the report. The doctor check that declares the codes
// registers only under ze_lg (register_lg_doctor.go), so `ze doctor` never
// names a looking glass the binary does not carry.
//
// Related: lg_transport.go -- lgListenerConfigFrom and planLGEndpoints, the rule this reports
// Related: register_lg_doctor.go -- the doctor check and the code explanations

package hub

import (
	"errors"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The doctor codes of the looking-glass listeners. Shared with
// internal/component/config so start, reload, validate, and doctor emit one
// code per verdict.
const (
	codeDoctorLGListenUnreadable = zeconfig.CodeDoctorLGListenUnreadable
	codeDoctorLGTLSUnservable    = zeconfig.CodeDoctorLGTLSUnservable
	codeDoctorLGPlainHTTP        = zeconfig.CodeDoctorLGPlainHTTP
)

// lgListenerDiagnostics reports what the looking-glass listeners of tree serve
// on a target whose self-signed store availability is hasStore.
func lgListenerDiagnostics(tree *zeconfig.Tree, hasStore bool) []diagnostic.Diagnostic {
	target := zeconfig.LGTargetCapability{Store: zeconfig.LGStoreAbsent}
	if hasStore {
		target.Store = zeconfig.LGStorePresent
	}
	return lgListenerDiagnosticsWithTarget(tree, target)
}

// lgListenerDiagnosticsWithTarget reports looking-glass auth-mode errors,
// AC-21 credential plaintext exposure (config-lg-invalid), unservable TLS
// entries (doctor-lg-tls-unservable), and permitted inherited HTTP fallbacks
// (doctor-lg-plain-http) using the shared config verdict. A config that starts
// no looking glass reports nothing.
//
// Named certificates are treated as presentable here: broken PKI references
// remain owned by internal/component/lg/doctor.go (doctor-tls-reference) so no
// certificate fault is reported twice.
func lgListenerDiagnosticsWithTarget(tree *zeconfig.Tree, target zeconfig.LGTargetCapability) []diagnostic.Diagnostic {
	eff, err := zeconfig.ResolveEffectiveLG(tree)
	if err != nil {
		return []diagnostic.Diagnostic{lgListenerDiagnostic(codeDoctorLGListenUnreadable, diagnostic.SeverityError, err)}
	}
	if !eff.Active {
		return nil
	}

	var diags []diagnostic.Diagnostic
	for _, refusal := range eff.ModeRefusals() {
		diags = append(diags, lgListenerDiagnostic(diagnostic.CodeConfigLGInvalid, diagnostic.SeverityError, refusal))
	}

	plan := zeconfig.PlanLGEndpoints(zeconfig.LGEndpointPlanInput{
		AuthMode:    eff.AuthMode,
		Servers:     eff.Servers,
		CertName:    eff.Certificate,
		CertProblem: nil,
		Target:      target,
	})
	for _, down := range plan.Unservable {
		diags = append(diags, lgListenerDiagnostic(down.Code, diagnostic.SeverityError, down.Problem))
	}
	for _, addr := range plan.Downgraded {
		diags = append(diags, lgListenerDiagnostic(codeDoctorLGPlainHTTP, diagnostic.SeverityWarning, zeconfig.LGDowngradeWarning(addr)))
	}
	return diags
}

// lgListenerDiagnostic lowers one operator error of the looking-glass
// listeners to a doctor finding: the problem and why as the message, the fix
// on its own line, and the cause, when there is one, as what was found.
//
// Every error lgListenerConfigFrom answers and every problem planLGEndpoints
// records is an operator error (zeconfig.LGListenUnreadable, lgTLSNeedsCertificate,
// zeconfig.LGCertificateUnpresentable), so any other error is a Ze defect.
func lgListenerDiagnostic(code string, severity diagnostic.Severity, err error) diagnostic.Diagnostic {
	failure, isOperatorError := errors.AsType[*opererr.Error](err)
	if !isOperatorError {
		panic("BUG: hub: a looking-glass listener refusal is not an operator error: " + err.Error())
	}
	var message textbuf.Buffer
	diag := diagnostic.Diagnostic{
		Code:     code,
		Severity: severity,
		Message:  message.Str(failure.Problem()).Byte(' ').Str(failure.Why()).String(),
		Fix:      failure.Fix(),
	}
	if cause := failure.Unwrap(); cause != nil {
		diag.Actual = cause.Error()
	}
	return diag
}
