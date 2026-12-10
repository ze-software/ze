// Design: docs/architecture/pki/pki-store.md -- PKI certificate store types
// RFC: standards/rfc/short/rfc9190.md -- Section 5.4, why a CA with no revocation list is its own state

package pki

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rsa"
	"crypto/x509"
	"time"

	"github.com/ze-software/ze/internal/core/ed448"
)

// Keys in the plugin.Map payload the show handlers return, and in the report
// bus detail maps. They spell the certSummary json tags below, because both
// render the same certificate fields to one operator.
const (
	fieldName         = "name"
	fieldNotAfter     = "not-after"
	fieldPEM          = "pem"
	fieldType         = "type"
	fieldSubject      = "subject"
	fieldKeyAlgorithm = "key-algorithm"
)

// CACertEntry holds a parsed CA certificate and the revocation lists it issued.
//
// RawCRLs holds each list as the DER the CA signed, and NOT as a parsed
// structure: the consumer hands the list on as PEM, and re-encoding a parsed
// structure would not reproduce the signed bytes. Every list is parsed once at
// config load, to check this CA signed it, and the parsed form is discarded
// there (parseCACert, config.go).
//
// A CA with no list is a DIFFERENT state from one whose list revokes nothing.
// The first cannot answer the question RFC 9190 Section 5.4 makes mandatory on
// TLS 1.3, and the second answers "not revoked" (eap.checkChainRevocation). The
// IKE engine reads the same lists for an IKE peer chain that passes through
// this CA (RFC 5280 Section 6.1.3, engine/remote_cert_checks.go).
type CACertEntry struct {
	Name        string
	Certificate *x509.Certificate
	Raw         []byte
	RawCRLs     [][]byte
}

// CertificateEntry holds a parsed device certificate with its private key
// and any intermediate certificates on the path toward a trust anchor.
//
// The intermediates are a SLICE because RFC 7296 Section 3.6 requires an implementation
// be "capable of being configured to send and accept up to four X.509 certificates in
// support of authentication". buildCertPayloads sends the leaf plus every intermediate
// this entry holds. A single intermediate field therefore capped the send side at two.
// No operator setting was able to raise that cap.
//
// Intermediates and RawIntermediates are index-aligned: RawIntermediates[i] is the DER
// that parsed into Intermediates[i].
//
// RawOCSPResponse holds the operator's stapled OCSP response as the DER the
// responder signed, and nil when the entry carries none. RFC 9190 Section 5.4
// requires an EAP-TLS server on TLS 1.3 to implement Certificate Status
// Requests, and this is what it answers one with. It is stored as DER because
// that is what crypto/tls puts on the wire (tls.Certificate.OCSPStaple), so
// re-encoding a parsed structure would not reproduce the signed bytes.
type CertificateEntry struct {
	Name             string
	Certificate      *x509.Certificate
	Raw              []byte
	PrivateKey       crypto.PrivateKey
	Intermediates    []*x509.Certificate
	RawIntermediates [][]byte
	RawOCSPResponse  []byte
}

// certSummary is the JSON-serializable summary for show pki certificates.
type certSummary struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	SubjectCN string `json:"subject-cn"`
	IssuerCN  string `json:"issuer-cn"`
	NotAfter  string `json:"not-after"`
	KeyAlgo   string `json:"key-algorithm"`
	Valid     bool   `json:"valid"`
}

// PKIConfig holds all parsed certificates from a config tree.
type PKIConfig struct {
	CACerts      map[string]*CACertEntry
	Certificates map[string]*CertificateEntry
}

func newCertSummary(name, typ string, cert *x509.Certificate, valid bool) certSummary {
	return certSummary{
		Name:      name,
		Type:      typ,
		SubjectCN: cert.Subject.CommonName,
		IssuerCN:  cert.Issuer.CommonName,
		NotAfter:  cert.NotAfter.UTC().Format(time.RFC3339),
		KeyAlgo:   keyAlgorithmName(cert),
		Valid:     valid,
	}
}

func keyUsageStrings(ku x509.KeyUsage) []string {
	var out []string
	pairs := []struct {
		bit  x509.KeyUsage
		name string
	}{
		{x509.KeyUsageDigitalSignature, "DigitalSignature"},
		{x509.KeyUsageContentCommitment, "ContentCommitment"},
		{x509.KeyUsageKeyEncipherment, "KeyEncipherment"},
		{x509.KeyUsageDataEncipherment, "DataEncipherment"},
		{x509.KeyUsageKeyAgreement, "KeyAgreement"},
		{x509.KeyUsageCertSign, "CertSign"},
		{x509.KeyUsageCRLSign, "CRLSign"},
	}
	for _, p := range pairs {
		if ku&p.bit != 0 {
			out = append(out, p.name)
		}
	}
	return out
}

func keySize(cert *x509.Certificate) int {
	public, err := certificatePublicKey(cert)
	if err != nil {
		// refuse-by-default: guards certDetailMap -- key-size 0 is its "no size known" value, as the default arm below answers
		return 0
	}
	switch pub := public.(type) {
	case *rsa.PublicKey:
		return pub.Size() * 8
	case *ecdsa.PublicKey:
		return pub.Curve.Params().BitSize
	case ed25519.PublicKey:
		return len(pub) * 8
	case ed448.PublicKey:
		return len(pub.Bytes()) * 8
	case *mldsa.PublicKey:
		return pub.Parameters().PublicKeySize() * 8
	default:
		return 0
	}
}
