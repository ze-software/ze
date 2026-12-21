// Design: docs/architecture/pki/tls-listeners.md -- server TLS material from the PKI store
// Related: show.go -- certBundlePEM produces the same leaf+intermediate shape for display
// Related: store.go -- Validate runs verifyEntryChain at commit time
// Related: ../../core/certpath/certpath.go -- the RFC 5280 path rules verifyEntryChain adds to Verify
// RFC: standards/rfc/short/rfc5280.md -- Sections 4.2.1.3, 4.2.1.10 and 6.1

package pki

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// certExpiryWarnWindow is how far ahead of NotAfter a certificate is reported as
// a warning. Mirrors the file-based window in dnsserver/certcheck.go and
// internal/core/diagnostic/doctor_cert.go so every TLS surface warns at the
// same point.
const certExpiryWarnWindow = 30 * 24 * time.Hour

// pkiCertErrPrefix prefixes every named certificate-material error in this
// file.
const pkiCertErrPrefix = "pki: certificate "

// errServerTLSNoName is the only fixed error here; the rest name the
// certificate the operator wrote, so they are built per call.
var errServerTLSNoName = errors.New("pki: server TLS material requires a certificate name")

// ServerTLSMaterial returns the PEM material a TLS server needs to serve the
// named store certificate with its full chain: the leaf CERTIFICATE block
// followed by one block per stored intermediate, and the PKCS#8 private key.
//
// The block order is load-bearing. tls.X509KeyPair parses every CERTIFICATE
// block into tls.Certificate.Certificate and TLS requires the sender's own
// certificate at index 0, so the leaf MUST come first
// (selfcert.TestNewTLSConfigServesChain proves the stdlib behavior this relies
// on).
//
// It fails rather than substituting anything when the name does not resolve or
// the entry holds no private key. A caller that asked for a named certificate
// must never end up serving a different one: an operator who configured their
// own chain would see a working HTTPS listener and never learn that ze fell back
// to a self-signed certificate.
//
// Safe for concurrent use; reads the atomically published live store snapshot.
func ServerTLSMaterial(name string) (certPEM, keyPEM []byte, err error) {
	return serverTLSMaterial(get().certificates, name)
}

// ServerTLSMaterialFrom returns the PEM material a TLS server would serve for
// name from an explicit parsed candidate PKIConfig, using the same lookup,
// private-key, and chain-assembly checks as ServerTLSMaterial without reading
// or mutating the installed live PKI store.
//
// Validation and reload-preflight callers use this to inspect a candidate
// certificate before Load installs the candidate store, preserving the live
// serving material when the candidate is rejected. A nil cfg is treated as an
// empty certificate set and fails closed.
//
// Safe for concurrent use while the caller does not mutate cfg.
func ServerTLSMaterialFrom(cfg *PKIConfig, name string) (certPEM, keyPEM []byte, err error) {
	var certificates map[string]*CertificateEntry
	if cfg != nil {
		certificates = cfg.Certificates
	}
	return serverTLSMaterial(certificates, name)
}

func serverTLSMaterial(certificates map[string]*CertificateEntry, name string) (certPEM, keyPEM []byte, err error) {
	if name == "" {
		return nil, nil, errServerTLSNoName
	}

	entry := certificates[name]
	if entry == nil {
		var tb textbuf.Buffer
		tb.Str(pkiCertErrPrefix).Str(name).Str(" not found")
		if names := certificateNames(certificates); len(names) > 0 {
			tb.Str(" (available: ").Join(names, ", ").Byte(')')
		}
		return nil, nil, errors.New(tb.String())
	}
	if entry.PrivateKey == nil {
		var tb textbuf.Buffer
		return nil, nil, errors.New(tb.Str(pkiCertErrPrefix).Str(name).Str(" has no private key").String())
	}
	if len(entry.Raw) == 0 {
		var tb textbuf.Buffer
		return nil, nil, errors.New(tb.Str(pkiCertErrPrefix).Str(name).Str(" has no certificate material").String())
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(entry.PrivateKey)
	if err != nil {
		var tb textbuf.Buffer
		return nil, nil, errors.New(tb.Str(pkiCertErrPrefix).Str(name).Str(": marshal private key: ").Err(err).String())
	}

	certPEM = chainPEM(entry)
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER})
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		var tb textbuf.Buffer
		return nil, nil, errors.New(tb.Str(pkiCertErrPrefix).Str(name).Str(": invalid TLS key pair: ").Err(err).String())
	}

	return certPEM, keyPEM, nil
}

// chainPEM concatenates the leaf certificate and every stored intermediate into
// one PEM document, leaf first. Same shape as certBundlePEM's certificate half
// (show.go), which is what `show pki certificate bundle pem confirm | limit name <n>` prints.
func chainPEM(entry *CertificateEntry) []byte {
	out := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: entry.Raw})
	for _, inter := range entry.RawIntermediates {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: inter})...)
	}
	return out
}

// certificateNames returns the sorted device-certificate names present in
// certificates.
func certificateNames(certificates map[string]*CertificateEntry) []string {
	names := make([]string, 0, len(certificates))
	for n, entry := range certificates {
		if entry != nil {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// Severity values a CertProblem carries. They spell what dnsserver.CertProblem
// uses, so a consumer maps both sources into its diagnostics the same way.
const (
	severityError   = "error"
	severityWarning = "warning"
)

// CertProblem is a single doctor finding about a configured certificate
// reference. Code is one of the registered doctor-tls-* codes; Severity is
// severityError or severityWarning. Shaped like dnsserver.CertProblem so a consumer maps
// both sources into its diagnostics the same way.
//
// Fix is the one step that repairs the certificate, set only when this package
// knows it. A consumer MUST then give it in place of a fix of its own, which can
// say no more than to define the certificate again.
type CertProblem struct {
	Code     string
	Severity string
	Message  string
	Fix      string
}

// CheckCertReference validates that a configured certificate name can actually
// serve TLS, against a config PARSED OFFLINE rather than the live store, so
// `ze doctor` reports a broken reference before the config is committed.
//
// An empty name means no reference is configured and is never a problem. now is
// injected so callers and tests control the expiry evaluation point.
func CheckCertReference(cfg *PKIConfig, name string, now time.Time) []CertProblem {
	if name == "" {
		return nil
	}

	var entry *CertificateEntry
	if cfg != nil {
		entry = cfg.Certificates[name]
	}
	if entry == nil {
		var tb textbuf.Buffer
		tb.Str("certificate ").Str(name).Str(" is referenced but the pki block defines no certificate with that name")
		if cfg != nil {
			if names := certificateNames(cfg.Certificates); len(names) > 0 {
				tb.Str(" (defined: ").Join(names, ", ").Byte(')')
			}
		}
		return []CertProblem{{Code: diagnostic.CodeDoctorTLSReference, Severity: severityError, Message: tb.String()}}
	}

	var problems []CertProblem

	if entry.PrivateKey == nil {
		var tb textbuf.Buffer
		problems = append(problems, CertProblem{
			Code:     diagnostic.CodeDoctorTLSReference,
			Severity: severityError,
			Message: tb.Str("certificate ").Str(name).
				Str(" has no private key, so it cannot serve TLS (add private-key to the pki entry)").String(),
		})
	}

	cert := entry.Certificate
	switch {
	case now.After(cert.NotAfter) || now.Before(cert.NotBefore):
		var tb textbuf.Buffer
		problems = append(problems, CertProblem{
			Code:     diagnostic.CodeDoctorTLSExpired,
			Severity: severityError,
			Message: tb.Str("certificate ").Str(name).Str(" is outside its validity window (not-before ").
				Str(cert.NotBefore.UTC().Format(time.RFC3339)).Str(", not-after ").
				Str(cert.NotAfter.UTC().Format(time.RFC3339)).Byte(')').String(),
		})
		// An expired certificate fails chain verification too; reporting both
		// would bury the fix that matters under a derived symptom.
		return problems
	case cert.NotAfter.Sub(now) < certExpiryWarnWindow:
		daysLeft := int(cert.NotAfter.Sub(now).Hours() / 24)
		var tb textbuf.Buffer
		problems = append(problems, CertProblem{
			Code:     diagnostic.CodeDoctorTLSExpired,
			Severity: severityWarning,
			Message:  tb.Str("certificate ").Str(name).Str(" expires in ").Int(int64(daysLeft)).Str(" day(s)").String(),
		})
	}

	if err := verifyEntryChain(cfg, entry, now); err != nil {
		problems = append(problems, chainProblem(name, err))
	}

	return problems
}

// chainProblem reports what verifyEntryChain refused. A path rule judges a chain
// that was built, and its refusal is an operator error with a fix of its own. Any
// other error says that no chain was built.
func chainProblem(name string, err error) CertProblem {
	problem := CertProblem{Code: diagnostic.CodeDoctorTLSReference, Severity: severityError}
	var tb textbuf.Buffer
	tb.Str("certificate ").Str(name)
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		problem.Message = tb.Str(" cannot be used: ").Str(refusal.Problem()).Str(": ").Str(refusal.Why()).String()
		problem.Fix = refusal.Fix()
		return problem
	}
	problem.Message = tb.Str(" does not build a chain to a configured ca certificate").
		Str(" (check the intermediate matches the leaf's issuer): ").Err(err).String()
	return problem
}

// verifyEntryChain is the one judge of a stored certificate's chain. Commit
// (Validate, store.go), doctor (CheckCertReference) and show (certDetailMap,
// show.go) all call it, so they agree on what a serveable chain is. A leaf
// issued directly by a stored root and carrying no intermediate verifies
// cleanly, which is why AC-11 raises no diagnostic.
func verifyEntryChain(cfg *PKIConfig, entry *CertificateEntry, now time.Time) error {
	caPool := x509.NewCertPool()
	if cfg != nil {
		for _, ca := range cfg.CACerts {
			caPool.AddCert(ca.Certificate)
		}
	}
	intermediatePool := x509.NewCertPool()
	for _, inter := range entry.Intermediates {
		intermediatePool.AddCert(inter)
	}
	chains, err := entry.Certificate.Verify(x509.VerifyOptions{
		Roots:         caPool,
		Intermediates: intermediatePool,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		return err
	}
	// RFC 5280 Sections 4.2.1.3, 4.2.1.10 and 6.1
	_, err = certpath.Conforming(chains)
	return err
}
