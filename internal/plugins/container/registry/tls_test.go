// Design: docs/architecture/container/image-store.md -- the transport and the trust anchor, proven against the test registry
// Related: client.go -- New and transportFailure under test

package registry

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// TestHTTPTransportFetchesOverPlainHTTP proves a registry the operator gave
// the HTTP transport is fetched from over plain HTTP.
func TestHTTPTransportFetchesOverPlainHTTP(t *testing.T) {
	r := startRegistry(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	putImage(t, r, "app", "1", []byte("plain layer"))
	c := newClient(t, Config{Registry: r.Host(), Transport: TransportHTTP})
	if _, err := c.Resolve(t.Context(), mustReference(t, r.Host()+"/app:1")); err != nil {
		t.Fatal(err)
	}
}

// TestHTTPSTransportRefusesPlainHTTP proves the same plain server under the
// HTTPS transport is refused, naming that it answered without TLS.
func TestHTTPSTransportRefusesPlainHTTP(t *testing.T) {
	r := startRegistry(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	putImage(t, r, "app", "1", []byte("plain layer"))
	c := newClient(t, Config{Registry: r.Host(), Transport: TransportHTTPS})
	_, err := c.Resolve(t.Context(), mustReference(t, r.Host()+"/app:1"))
	failure := requireFailure(t, err, FailureUnreachable)
	if !strings.Contains(failure.Why(), "without TLS") {
		t.Errorf("why = %q, want the missing TLS named", failure.Why())
	}
	if n := len(r.Requests()); n != 0 {
		t.Errorf("the plain server answered %d requests under the HTTPS transport", n)
	}
}

// TestTrustAnchorReplacesSystemRoots proves a registry whose certificate the
// named anchor signed is trusted, that an anchor which did not sign it is
// refused even though the certificate is otherwise valid, and that without
// an anchor the system roots decide, which do not hold the test authority.
func TestTrustAnchorReplacesSystemRoots(t *testing.T) {
	r := startRegistry(t, ociregistry.Options{Auth: ociregistry.AuthNone, TLS: true})
	putImage(t, r, "app", "1", []byte("tls layer"))
	ref := mustReference(t, r.Host()+"/app:1")

	signer := x509.NewCertPool()
	signer.AddCert(r.Certificate())
	trusted := newClient(t, Config{Registry: r.Host(), Transport: TransportHTTPS, TrustAnchor: signer})
	if _, err := trusted.Resolve(t.Context(), ref); err != nil {
		t.Fatalf("the registry signed by the anchor was refused: %v", err)
	}

	another := x509.NewCertPool()
	another.AddCert(otherAuthority(t))
	for name, anchor := range map[string]*x509.CertPool{"another anchor": another, "system roots": nil} {
		c := newClient(t, Config{Registry: r.Host(), Transport: TransportHTTPS, TrustAnchor: anchor})
		_, err := c.Resolve(t.Context(), ref)
		failure := requireFailure(t, err, FailureUnreachable)
		if !strings.Contains(failure.Why(), "trusted authority") {
			t.Errorf("%s: why = %q, want the untrusted certificate named", name, failure.Why())
		}
	}
}

// TestInvalidChainIsNotCalledUntrusted proves that a registry whose chain reaches the trust
// anchor through a CA that may not sign certificates is refused for that CA, in one line,
// and never as an untrusted certificate: the image store answers that one with the
// statement that sets a trust anchor, which would not help here.
func TestInvalidChainIsNotCalledUntrusted(t *testing.T) {
	chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageNoBit)
	server := chain.Serve(t, 0)
	c := newClient(t, Config{Registry: server.Address, Transport: TransportHTTPS, TrustAnchor: chain.Roots()})
	_, err := c.Resolve(t.Context(), mustReference(t, server.Address+"/app:1"))
	certpathtest.RequireRefusal(t, err)
	text := requireFailure(t, err, FailureUnreachable).Error()
	if strings.Contains(text, "trusted authority") {
		t.Errorf("the refusal says the certificate is not trusted: %s", text)
	}
	if strings.Contains(text, "\n") {
		t.Errorf("the refusal carries more than its problem line: %q", text)
	}
	if n := server.Requests(); n != 0 {
		t.Errorf("the refused registry received %d requests", n)
	}
}

// TestRefusedCertificateIsNotCalledUnreachable proves that a registry which answers with a
// certificate Ze refuses is reported as that, and that the one refusal a trust anchor cures,
// an unknown authority, is told from the others.
func TestRefusedCertificateIsNotCalledUnreachable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		host      string
		usage     certpathtest.IntermediateKeyUsage
		trusted   bool
		untrusted bool
		why       string
	}{
		{"a CA on the chain may not sign", certpathtest.LoopbackHost, certpathtest.KeyUsageNoBit, true, false, "is not valid"},
		{"another host", "192.0.2.1", certpathtest.KeyUsageCertSign, true, false, "is not valid"},
		{"another authority", certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign, false, true, "does not chain to a trusted authority"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := certpathtest.NewChain(t, tc.host, tc.usage)
			server := chain.Serve(t, 0)
			anchor := chain.Roots()
			if !tc.trusted {
				anchor = x509.NewCertPool()
				anchor.AddCert(otherAuthority(t))
			}
			c := newClient(t, Config{Registry: server.Address, Transport: TransportHTTPS, TrustAnchor: anchor})
			_, err := c.Resolve(t.Context(), mustReference(t, server.Address+"/app:1"))
			failure := requireFailure(t, err, FailureUnreachable)
			if want := "the certificate of " + server.Address + " was refused"; failure.Problem() != want {
				t.Errorf("problem = %q, want %q", failure.Problem(), want)
			}
			if !strings.Contains(failure.Why(), tc.why) {
				t.Errorf("why = %q, want it to say %q", failure.Why(), tc.why)
			}
			if !failure.CertificateRefused() {
				t.Error("the failure does not say that a certificate was refused")
			}
			if failure.AuthorityUntrusted() != tc.untrusted {
				t.Errorf("authority untrusted = %v, want %v", failure.AuthorityUntrusted(), tc.untrusted)
			}
		})
	}
}

// otherAuthority makes a self-signed authority that signed nothing the test
// registry serves.
func otherAuthority(t *testing.T) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "another authority"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return authority
}
