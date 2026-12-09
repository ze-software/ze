// Design: docs/architecture/pki/pki-store.md -- PKI in-memory certificate store
// RFC: standards/rfc/short/rfc9190.md -- Section 5.4, the revocation lists CRLPEM hands the consumer

package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"
)

// PEM block types this package writes. RFC 7468 names CERTIFICATE for a DER
// X.509 certificate, X509 CRL for a certificate revocation list, and PRIVATE KEY
// for a PKCS#8 key.
//
// OCSP RESPONSE is not one of RFC 7468's labels: an OCSP response is carried as
// raw DER by RFC 6960 and by every tool that writes one. Ze READS that label and
// never writes it, because an operator who wraps the certificate and the
// revocation list in PEM wraps the response beside them, and OpenSSL prints this
// spelling.
const (
	pemBlockCertificate  = "CERTIFICATE"
	pemBlockCRL          = "X509 CRL"
	pemBlockOCSPResponse = "OCSP RESPONSE"
	pemBlockPrivateKey   = "PRIVATE KEY"
)

var (
	errPKICertExpired     = errors.New("pki: certificate has expired")
	errPKIChainValidation = errors.New("pki: certificate chain validation failed")
)

// storeState is the immutable snapshot swapped atomically on reload.
type storeState struct {
	caCerts      map[string]*CACertEntry
	certificates map[string]*CertificateEntry
}

var (
	current atomic.Pointer[storeState]

	emptyState = &storeState{
		caCerts:      make(map[string]*CACertEntry),
		certificates: make(map[string]*CertificateEntry),
	}
)

// Validate checks chain validity and expiry without mutating the live store.
func Validate(cfg *PKIConfig) error {
	if cfg == nil {
		return nil
	}

	now := time.Now()
	for name, ca := range cfg.CACerts {
		if now.After(ca.Certificate.NotAfter) {
			return fmt.Errorf("%w: ca %q expired at %s",
				errPKICertExpired, name, ca.Certificate.NotAfter.UTC().Format(time.RFC3339))
		}
	}

	caPool := x509.NewCertPool()
	for _, ca := range cfg.CACerts {
		caPool.AddCert(ca.Certificate)
	}

	for name, entry := range cfg.Certificates {
		if now.After(entry.Certificate.NotAfter) {
			return fmt.Errorf("%w: certificate %q expired at %s",
				errPKICertExpired, name, entry.Certificate.NotAfter.UTC().Format(time.RFC3339))
		}

		intermediatePool := x509.NewCertPool()
		for _, inter := range entry.Intermediates {
			intermediatePool.AddCert(inter)
		}

		_, err := entry.Certificate.Verify(x509.VerifyOptions{
			Roots:         caPool,
			Intermediates: intermediatePool,
			CurrentTime:   now,
			KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
		})
		if err != nil {
			return fmt.Errorf("%w: certificate %q: %w", errPKIChainValidation, name, err)
		}
	}

	return nil
}

// Load validates and atomically installs a new PKIConfig into the store.
func Load(cfg *PKIConfig) error {
	if cfg == nil {
		current.Store(emptyState)
		return nil
	}

	if err := Validate(cfg); err != nil {
		return err
	}

	current.Store(&storeState{
		caCerts:      cfg.CACerts,
		certificates: cfg.Certificates,
	})
	RaiseExpiryWarnings()
	return nil
}

// Snapshot returns the configuration the store holds right now, so a caller
// about to install another one can put this one back. The reload path is that
// caller: it captures the running store before it installs the commit's, and
// restores it when a later stage refuses the commit (cmd/ze/hub/main_reload.go,
// restorePKI).
//
// The maps belong to the installed state and MUST NOT be mutated. Load shares
// them the same way, so a snapshot handed straight back to Load reinstalls
// exactly what was running rather than a re-derivation of it.
func Snapshot() *PKIConfig {
	s := get()
	return &PKIConfig{
		CACerts:      s.caCerts,
		Certificates: s.certificates,
	}
}

func get() *storeState {
	s := current.Load()
	if s == nil {
		return emptyState
	}
	return s
}

// GetCA returns the named CA certificate, or nil if not found.
func GetCA(name string) *CACertEntry {
	return get().caCerts[name]
}

// CAEntriesFor answers every configured ca entry whose certificate names the
// same subject and holds the same public key as cert, sorted by name, and nil
// when no entry does.
//
// The IKE engine asks it about each CA certificate on a peer chain it verified,
// to find the revocation lists that speak for that CA (RFC 5280 Section 6.1.3,
// engine/remote_cert_checks.go). A CRL's authority is its issuer name and the
// key that signs it, so those two are what is compared, never the subject
// alone: two CAs may share a name. Comparing the whole DER would miss a CA
// certificate the authority reissued (same name and key, new validity or
// serial) and the peer sent in place of the configured copy, and that CA's
// lists would then be silently left out. Several entries may hold one CA under
// different names, each with its own lists, so all of them are answered:
// returning one would drop the lists of the others.
func CAEntriesFor(cert *x509.Certificate) []*CACertEntry {
	caCerts := get().caCerts
	var names []string
	for name, ca := range caCerts {
		if ca.Certificate == nil {
			continue
		}
		if !bytes.Equal(ca.Certificate.RawSubject, cert.RawSubject) {
			continue
		}
		if bytes.Equal(ca.Certificate.RawSubjectPublicKeyInfo, cert.RawSubjectPublicKeyInfo) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	out := make([]*CACertEntry, 0, len(names))
	for _, name := range names {
		out = append(out, caCerts[name])
	}
	return out
}

// CRLPEM answers this CA's revocation lists concatenated as PEM documents, and
// nil when the CA holds none.
//
// The two answers are read differently by the consumer, and that is the reason
// this returns nil rather than an empty slice: no list means the CA cannot say
// whether a certificate it issued is revoked. An EAP-TLS 1.3 session refuses on
// that (eap.checkChainRevocation, RFC 9190 Section 5.4), and an IKE peer chain
// with no list on any of its CAs authenticates with a warning that its status
// is unchecked (engine/remote_cert_checks.go). A list that names no serial
// number says "not revoked" and completes either.
func (e *CACertEntry) CRLPEM() []byte {
	if len(e.RawCRLs) == 0 {
		return nil
	}
	var out []byte
	for _, der := range e.RawCRLs {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: pemBlockCRL, Bytes: der})...)
	}
	return out
}

// GetCertificate returns the named device certificate, or nil if not found.
func GetCertificate(name string) *CertificateEntry {
	return get().certificates[name]
}

// CertCN returns the subject common name of the named device certificate,
// or empty string if not found.
func CertCN(name string) string {
	entry := get().certificates[name]
	if entry == nil {
		return ""
	}
	return entry.Certificate.Subject.CommonName
}

// listCACerts returns all loaded CA certificate entries.
func listCACerts() []*CACertEntry {
	s := get()
	out := make([]*CACertEntry, 0, len(s.caCerts))
	for _, ca := range s.caCerts {
		out = append(out, ca)
	}
	return out
}

// listCertificates returns all loaded device certificate entries.
func listCertificates() []*CertificateEntry {
	s := get()
	out := make([]*CertificateEntry, 0, len(s.certificates))
	for _, entry := range s.certificates {
		out = append(out, entry)
	}
	return out
}
