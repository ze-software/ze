// Design: docs/architecture/pki/pki-store.md -- PKI in-memory certificate store
// RFC: standards/rfc/short/rfc9190.md -- Section 5.4, the revocation lists CRLPEM hands the consumer

package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// CAPool returns an x509.CertPool containing all loaded CA certificates.
func CAPool() *x509.CertPool {
	s := get()
	pool := x509.NewCertPool()
	for _, ca := range s.caCerts {
		pool.AddCert(ca.Certificate)
	}
	return pool
}

// IntermediatePool returns an x509.CertPool containing all intermediate
// certificates from loaded device certificates.
func IntermediatePool() *x509.CertPool {
	s := get()
	pool := x509.NewCertPool()
	for _, entry := range s.certificates {
		for _, inter := range entry.Intermediates {
			pool.AddCert(inter)
		}
	}
	return pool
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

const (
	exportDir     = "/tmp/ze-ipsec"
	pemFilePerm   = 0o600
	exportDirPerm = 0o700
)

// safeName strips directory components to prevent path traversal.
func safeName(name string) string {
	return filepath.Base(name)
}

// findIssuerCA returns the CA name whose SubjectKeyIdentifier matches
// the device cert's AuthorityKeyIdentifier. Falls back to subject CN match.
func findIssuerCA(cert *x509.Certificate, caCerts map[string]*CACertEntry) (string, *CACertEntry) {
	if len(cert.AuthorityKeyId) > 0 {
		for name, ca := range caCerts {
			if bytes.Equal(ca.Certificate.SubjectKeyId, cert.AuthorityKeyId) {
				return name, ca
			}
		}
	}
	issuerCN := cert.Issuer.CommonName
	for name, ca := range caCerts {
		if ca.Certificate.Subject.CommonName == issuerCN {
			return name, ca
		}
	}
	return "", nil
}

// ExportPEM writes PEM files for the named certificate and its CA chain
// to the export directory. Returns the paths written.
func ExportPEM(certName string) (certPath, keyPath, caPath string, err error) {
	s := get()
	entry, ok := s.certificates[certName]
	if !ok {
		return "", "", "", fmt.Errorf("pki: certificate %q not found", certName)
	}

	if mkErr := os.MkdirAll(exportDir, exportDirPerm); mkErr != nil {
		return "", "", "", fmt.Errorf("pki: mkdir %s: %w", exportDir, mkErr)
	}

	safe := safeName(certName)
	certPath = filepath.Join(exportDir, "cert-"+safe+".pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: entry.Raw})
	for _, inter := range entry.RawIntermediates {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: inter})...)
	}
	if wErr := os.WriteFile(certPath, certPEM, pemFilePerm); wErr != nil {
		return "", "", "", fmt.Errorf("pki: write cert: %w", wErr)
	}

	if entry.PrivateKey != nil {
		keyPath = filepath.Join(exportDir, "key-"+safe+".pem")
		keyDER, mErr := x509.MarshalPKCS8PrivateKey(entry.PrivateKey)
		if mErr != nil {
			removeWritten(certPath)
			return "", "", "", fmt.Errorf("pki: marshal key: %w", mErr)
		}
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER})
		if wErr := os.WriteFile(keyPath, keyPEM, pemFilePerm); wErr != nil {
			removeWritten(certPath)
			return "", "", "", fmt.Errorf("pki: write key: %w", wErr)
		}
	}

	if caName, ca := findIssuerCA(entry.Certificate, s.caCerts); ca != nil {
		caPath = filepath.Join(exportDir, "ca-"+safeName(caName)+".pem")
		caPEM := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: ca.Raw})
		if wErr := os.WriteFile(caPath, caPEM, pemFilePerm); wErr != nil {
			removeWritten(certPath, keyPath)
			return "", "", "", fmt.Errorf("pki: write ca: %w", wErr)
		}
	}

	return certPath, keyPath, caPath, nil
}

func removeWritten(paths ...string) {
	for _, p := range paths {
		if p != "" {
			os.Remove(p) //nolint:errcheck // best-effort cleanup on export failure
		}
	}
}

// CleanupPEM removes exported PEM files for the named certificate and
// the CA file that was exported for it. Safe to call after Load(nil):
// scans the export directory for any ca-*.pem if the store no longer
// holds the certificate (cannot determine issuer).
func CleanupPEM(certName string) error {
	safe := safeName(certName)
	var errs []error

	if err := os.Remove(filepath.Join(exportDir, "cert-"+safe+".pem")); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	if err := os.Remove(filepath.Join(exportDir, "key-"+safe+".pem")); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}

	s := get()
	if entry, ok := s.certificates[certName]; ok {
		if caName, _ := findIssuerCA(entry.Certificate, s.caCerts); caName != "" {
			if err := os.Remove(filepath.Join(exportDir, "ca-"+safeName(caName)+".pem")); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			return errors.Join(errs...)
		}
	}

	entries, err := os.ReadDir(exportDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.Join(errs...)
		}
		return errors.Join(append(errs, err)...)
	}
	for _, e := range entries {
		if matched, mErr := filepath.Match("ca-*.pem", e.Name()); mErr == nil && matched {
			if rErr := os.Remove(filepath.Join(exportDir, e.Name())); rErr != nil && !errors.Is(rErr, os.ErrNotExist) {
				errs = append(errs, rErr)
			}
		}
	}

	return errors.Join(errs...)
}
