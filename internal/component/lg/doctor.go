// Design: docs/architecture/pki/tls-listeners.md -- doctor check for environment.looking-glass.certificate
// Related: server.go -- the listener whose TLS material this check validates

package lg

import (
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// checkLGTLSCertificate validates that environment.looking-glass.certificate
// names a PKI store entry that can actually serve TLS, reading the pki block of
// the SAME tree so the answer is available before the config is committed.
func checkLGTLSCertificate(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*zeconfig.Tree)
	if !ok {
		return nil
	}
	return lgTLSDiagnostic(tree, time.Now())
}

// resolveCandidateLGCertificate checks whether certName resolves to a usable
// TLS certificate+key pair in the candidate tree's `pki` section, without
// reading or mutating the live installed PKI store. Registered with
// zeconfig.RegisterLGCandidateCertResolver from register.go.
func resolveCandidateLGCertificate(tree *zeconfig.Tree, certName string) error {
	if certName == "" {
		return nil
	}
	pkiCfg, err := pki.ParseConfig(tree)
	if err != nil {
		return err
	}
	_, _, err = pki.ServerTLSMaterialFrom(pkiCfg, certName)
	return err
}

// validateLGAuthConfig is the scoped original-tree validator for
// environment/looking-glass. It runs only when the block exists in tree,
// refusing strict LoadConfig (reload/validate/commit) on missing or invalid
// active auth-mode or companion secret mismatches while letting
// LoadConfigForStart isolate only environment/looking-glass.
func validateLGAuthConfig(tree *zeconfig.Tree) error {
	if tree == nil {
		return nil
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return nil
	}
	if envBlock.GetContainer("looking-glass") == nil {
		return nil
	}
	eff, err := zeconfig.ResolveEffectiveLG(tree)
	if err != nil {
		return &zeconfig.CodedError{
			Code: zeconfig.CodeDoctorLGListenUnreadable,
			Err:  err,
		}
	}
	if !eff.Active {
		return nil
	}
	refusals := eff.ModeRefusals()
	if len(refusals) == 0 {
		return nil
	}
	return &zeconfig.CodedError{
		Code: diagnostic.CodeConfigLGInvalid,
		Err:  refusals[0],
	}
}

// lgTLSDiagnostic is the pure decision function. No reference configured means
// the self-signed certificate serves, which is not a problem to report.
//
// Reads the effective certificate name (env ze.looking-glass.certificate over
// config, cleared when all active server entries say tls false).
func lgTLSDiagnostic(tree *zeconfig.Tree, now time.Time) []diagnostic.Diagnostic {
	if tree == nil {
		return nil
	}
	certName := ""
	if eff, err := zeconfig.ResolveEffectiveLG(tree); err == nil {
		certName = eff.Certificate
	} else if cfg, ok := zeconfig.ExtractLGSettings(tree); ok {
		certName = cfg.Certificate
	}
	if certName == "" {
		return nil
	}

	// A pki block that does not parse is reported by the pki component's own
	// startup path. Leaving pkiCfg nil here makes CheckCertReference say the
	// name resolves to nothing, which is the operator-visible consequence.
	pkiCfg, _ := pki.ParseConfig(tree)

	problems := pki.CheckCertReference(pkiCfg, certName, now)
	out := make([]diagnostic.Diagnostic, 0, len(problems))
	var tb textbuf.Buffer
	for _, p := range problems {
		tb.Reset()
		tb.Str("environment.looking-glass.certificate: ").Str(p.Message)
		// An expired or soon-expiring certificate still serves: renewing it and
		// committing installs it without a restart.
		fix := "replace the material with `edit pki certificate " + certName + "`, then commit: the looking glass presents it at the next handshake"
		// A reference that cannot serve does not stop ze: the daemon starts
		// and leaves down each looking-glass server that asks for TLS, so that
		// the operator can still reach it and correct the name
		// (docs/architecture/core-design.md, "Design decisions"). The finding
		// says so, with the fix.
		if p.Code == diagnostic.CodeDoctorTLSReference {
			tb.Str(". ").Str(lgReferenceEffect)
			fix = lgReferenceFix(certName)
		}
		// The pki component names the repair when it knows it, such as which CA
		// certificate to reissue.
		if p.Fix != "" {
			fix = p.Fix
		}
		diag := diagnostic.Diagnostic{Code: p.Code, Severity: diagnostic.Severity(p.Severity), Message: tb.String(), Fix: fix}
		out = append(out, diag)
	}
	return out
}

// lgReferenceEffect is what ze does with a looking-glass certificate reference
// that cannot serve TLS.
const lgReferenceEffect = "ze starts and leaves down each looking-glass server that asks for TLS, the servers that say `tls false` serve, and a reload that names this certificate is refused"

// lgReferenceFix is the fix of a looking-glass certificate reference that
// cannot serve TLS, naming the certificate the operator configured.
func lgReferenceFix(name string) string {
	var tb textbuf.Buffer
	return tb.Str("Define it with `edit pki certificate ").Str(name).
		Str("`, or delete `environment looking-glass certificate`, then restart ze.").String()
}
