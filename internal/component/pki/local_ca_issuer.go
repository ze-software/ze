// Design: docs/architecture/pki/pki-store.md -- configured CA issuer profile.
// Related: ca.go -- issuer key material and leaf generation.

package pki

import (
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ErrLocalCAIssuer identifies an explicit CA that cannot issue an actual TLS
// leaf for a listener. The error also carries the underlying TLS failure.
var ErrLocalCAIssuer = errors.New("the selected local CA cannot issue a usable TLS certificate")

var (
	commonNameOID = asn1.ObjectIdentifier{2, 5, 4, 3}
	keyUsageOID   = asn1.ObjectIdentifier{2, 5, 29, 15}
)

type localCAValidityError struct {
	NotBefore time.Time
	NotAfter  time.Time
}

func (e *localCAValidityError) Error() string {
	return "the CA is valid from " + e.NotBefore.UTC().Format(time.RFC3339) + " through " + e.NotAfter.UTC().Format(time.RFC3339)
}

func explicitLocalCA(root *Root) (*Root, error) {
	cert := root.cert
	if err := checkLocalCAProfile(cert, time.Now()); err != nil {
		return nil, err
	}
	result := *root
	result.explicit = true
	return &result, nil
}

func checkLocalCAProfile(cert *x509.Certificate, now time.Time) error {
	const fix = "configure pki local-ca with a current CA certificate and its matching signing key"
	if !cert.BasicConstraintsValid {
		return opererr.New("the configured local CA has invalid basic constraints",
			"the certificate needs CA basic constraints to identify it as a signer", fix)
	}
	if len(cert.Subject.Names) == 0 {
		return opererr.New("the configured local CA has no valid CA identity",
			"a signing CA needs a subject name", fix)
	}
	validNow := !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
	if !validNow {
		invalid := &localCAValidityError{NotBefore: cert.NotBefore, NotAfter: cert.NotAfter}
		return opererr.Wrap(invalid, "the configured local CA is outside its validity period",
			"Ze needs a current CA to issue TLS certificates that clients can verify", fix)
	}
	if len(cert.UnhandledCriticalExtensions) != 0 {
		return opererr.New("the configured local CA has an unsupported critical extension",
			"TLS clients must understand every critical extension in the chain", fix)
	}
	for _, extension := range cert.Extensions {
		if extension.Id.Equal(keyUsageOID) && cert.KeyUsage&x509.KeyUsageCertSign == 0 {
			return opererr.New("the configured local CA does not permit certificate signing",
				"its key usage extension lacks certificate signing usage", fix)
		}
	}
	return nil
}

// sameCAName compares a leaf subject, which holds one common name, with the
// entire parsed CA subject. RFC 5280 §§4.1.2.6 and 7.1 require distinct DNs and
// prepared string comparison. Extra attributes make these subjects distinct.
func sameCAName(cert *x509.Certificate, leafCommonName string) bool {
	if len(cert.Subject.Names) != 1 {
		return false
	}
	attribute := cert.Subject.Names[0]
	if !attribute.Type.Equal(commonNameOID) {
		return false
	}
	name, ok := attribute.Value.(string)
	return ok && prepareDNString(name) == prepareDNString(leafCommonName)
}

// verifyLocalCALeaf checks the certificate that will actually be served. The
// public CA verifies the full chain and its usage and name constraints.
func (r *Root) verifyLocalCALeaf(der []byte, hosts []string, now time.Time) error {
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return localCALeafError(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(r.cert)
	chains, err := leaf.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: now})
	if err != nil {
		return localCALeafError(err)
	}
	// RFC 5280 Sections 4.2.1.3, 4.2.1.10 and 6.1
	if _, err := certpath.Conforming(chains); err != nil {
		return localCALeafError(err)
	}
	for _, host := range hosts {
		if err := leaf.VerifyHostname(host); err != nil {
			return localCALeafError(err)
		}
	}
	return nil
}

func localCALeafError(err error) error {
	return opererr.Wrap(&localCALeafVerifierError{cause: err}, "local CA leaf verification failed",
		"the issued certificate must verify against the CA for all listener names",
		"configure pki local-ca with a CA that permits these listener names and TLS server authentication")
}

// localCALeafVerifierError carries errors derived only from public certificate
// material and listener names. Doctor can reproduce that verifier's reason.
type localCALeafVerifierError struct {
	cause error
}

func (e *localCALeafVerifierError) Error() string { return e.cause.Error() }

func (e *localCALeafVerifierError) Unwrap() error { return e.cause }

func (e *localCALeafVerifierError) Is(target error) bool { return target == ErrLocalCAIssuer }
