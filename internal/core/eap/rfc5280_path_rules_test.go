// Design: docs/architecture/ike/ipsec-11-interop-eap.md -- the certificate checks of both EAP-TLS roles
// Related: peer_chain.go, client_chain.go, eap_tls.go -- the places a verified chain enters EAP-TLS
// Related: ../certpath/certpath.go -- the path rules these cases reach through them
//
// VALIDATES: every place EAP-TLS takes a verified chain drops the paths RFC 5280 forbids
// and crypto/x509 answers: the peer on a full and on a resumed session, and the
// authenticator with and without configured intermediates.
// PREVENTS: one of those places reading what Verify returned directly, which would accept a
// chain the others refuse.

package eap

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

func pathKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate a key: %v", err)
	}
	return key
}

// certifyCA issues a CA certificate for key under the name given. dnsName, when not empty,
// becomes its subject alternative name.
func certifyCA(t *testing.T, name string, serial int64, key *ecdsa.PrivateKey, dnsName string, issuer *x509.Certificate, issuerKey *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	if dnsName != "" {
		template.DNSNames = []string{dnsName}
	}
	return issueFromTemplate(t, template, key, issuer, issuerKey)
}

// unsigningCA issues the CA certificate "unsigning-sub", whose key usage extension is present
// and sets no bit.
func unsigningCA(t *testing.T, issuer *x509.Certificate, issuerKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key := pathKey(t)
	cert := issueFromTemplate(t, &x509.Certificate{
		SerialNumber:          big.NewInt(900),
		Subject:               pkix.Name{CommonName: "unsigning-sub"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		ExtraExtensions: []pkix.Extension{
			{Id: asn1.ObjectIdentifier{2, 5, 29, 15}, Critical: true, Value: []byte{0x03, 0x01, 0x00}},
		},
	}, key, issuer, issuerKey)
	if cert.KeyUsage != 0 {
		t.Fatalf("the CA reads as key usage %d, want an extension that sets no bit", cert.KeyUsage)
	}
	return cert, key
}

func issueFromTemplate(t *testing.T, template *x509.Certificate, key *ecdsa.PrivateKey, issuer *x509.Certificate, issuerKey *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, &key.PublicKey, issuerKey)
	if err != nil {
		t.Fatalf("create certificate %q: %v", template.Subject, err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate %q: %v", template.Subject, err)
	}
	return cert
}

func certificateFromPEM(t *testing.T, certPEM []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("the certificate PEM did not decode")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse the certificate: %v", err)
	}
	return cert
}

// holdsTwice says whether a chain holds one certificate more than once.
func holdsTwice(chain []*x509.Certificate) bool {
	for i, cert := range chain {
		if slices.ContainsFunc(chain[:i], cert.Equal) {
			return true
		}
	}
	return false
}

// holds says whether a chain holds every certificate given.
func holds(chain []*x509.Certificate, certs ...*x509.Certificate) bool {
	for _, want := range certs {
		found := false
		for _, cert := range chain {
			if cert.Equal(want) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// TestRFC5280NoCertificateRepeatsInAPath checks the paths an EAP-TLS peer keeps when its
// authenticator presents two CAs that certify each other.
//
// Method: CA east and CA west each certify the other twice, once with a subject alternative
// name and once without, and the root certifies east. crypto/x509 answers paths that go
// round that loop with one certificate in them twice, which the case checks first. The
// chain is then handed to the callback crypto/tls calls, and the paths it kept are read. A
// refusal cannot show the rule, because the path straight to the root is always valid.
func TestRFC5280NoCertificateRepeatsInAPath(t *testing.T) {
	root, rootKey, _ := newCA(t, "loop-root", 1)
	eastKey, westKey := pathKey(t), pathKey(t)
	// Each side is certified by the other's key and name. Only those two are read from the
	// issuer, so any certificate of that CA serves as the issuer here.
	east := certifyCA(t, "loop-east", 10, eastKey, "", root, rootKey)
	west := certifyCA(t, "loop-west", 20, westKey, "", east, eastKey)
	westNamed := certifyCA(t, "loop-west", 21, westKey, "west.example.net", east, eastKey)
	eastPlain := certifyCA(t, "loop-east", 11, eastKey, "", west, westKey)
	eastNamed := certifyCA(t, "loop-east", 12, eastKey, "east.example.net", west, westKey)
	leafPEM, _ := newLeaf(t, east, eastKey, "loop-server", 30, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
	leaf := certificateFromPEM(t, leafPEM)

	// The certificate the root signed comes first, so that crypto/x509 finds the end of each
	// path before its limit on signature checks stops the search.
	sent := []*x509.Certificate{leaf, east, eastNamed, westNamed, eastPlain, west}
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(root)
	raw := make([][]byte, 0, len(sent))
	for i, cert := range sent {
		raw = append(raw, cert.Raw)
		if i > 0 {
			intermediates.AddCert(cert)
		}
	}
	verified, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates})
	if err != nil {
		t.Fatalf("crypto/x509 found no path: %v", err)
	}
	repeats := 0
	for _, chain := range verified {
		if holdsTwice(chain) {
			repeats++
		}
	}
	if repeats == 0 {
		t.Fatalf("none of the %d paths crypto/x509 answered repeats a certificate, so this case shows nothing", len(verified))
	}

	check := &serverChainCheck{roots: roots}
	if err := check.verifyPeerCertificate(raw, nil); err != nil {
		t.Fatalf("the authenticator chain was refused: %v", err)
	}
	// RFC requirement: RFC5280-6.1-2 positive -- of the paths crypto/x509 answers for an
	// authenticator's chain, the EAP-TLS peer keeps none that holds one certificate twice.
	for _, chain := range check.chains {
		if holdsTwice(chain) {
			t.Errorf("a path of %d certificates that holds one twice was kept", len(chain))
		}
	}
	// RFC requirement: RFC5280-6.1-2 negative -- a path that holds two different certificates
	// of one CA, with the same name and key, is kept, and so is every path with no repeat.
	if kept, want := len(check.chains), len(verified)-repeats; kept != want {
		t.Errorf("%d paths were kept, want the %d that repeat nothing", kept, want)
	}
	twoOfOneCA := false
	for _, chain := range check.chains {
		if holds(chain, eastNamed, east) {
			twoOfOneCA = true
		}
	}
	if !twoOfOneCA {
		t.Error("no path through two certificates of one CA was kept")
	}
}

// TestEAPTLSChainSitesApplyThePathRules checks that each place EAP-TLS verifies a chain
// refuses one whose intermediate has a key usage that sets no bit.
//
// Method: the client sends that intermediate itself. The authenticator verifies the chain
// in crypto/tls when it has no intermediate configured, and in clientChainVerifier when it
// has one, which here is another CA that does not help the chain.
func TestEAPTLSChainSitesApplyThePathRules(t *testing.T) {
	pki := newEAPTLSPKI(t)
	sub, subKey := unsigningCA(t, pki.trustedCA, pki.trustedCAKey)
	client := newPathClient(t, sub, subKey)
	_, _, otherPEM := newSubCA(t, pki.trustedCA, pki.trustedCAKey, "configured-sub", 903)
	serverPEM, _ := newLeaf(t, sub, subKey, "eap-tls-server", 902, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
	server := certificateFromPEM(t, serverPEM)
	roots := x509.NewCertPool()
	roots.AddCert(pki.trustedCA)

	t.Run("peer, full handshake", func(t *testing.T) {
		check := &serverChainCheck{roots: roots}
		refusedByKeyUsage(t, check.verifyPeerCertificate([][]byte{server.Raw, sub.Raw}, nil))
	})
	t.Run("peer, resumed session", func(t *testing.T) {
		check := &serverChainCheck{roots: roots}
		_, err := check.rebuildResumedChains(tls.ConnectionState{PeerCertificates: []*x509.Certificate{server, sub}}, time.Now())
		refusedByKeyUsage(t, err)
	})
	for _, tc := range []struct {
		name       string
		configured []byte
	}{
		{"authenticator, no intermediate configured", nil},
		{"authenticator, another intermediate configured", otherPEM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverCfg := pki.serverConfig()
			serverCfg.IntermediateCertPEM = tc.configured
			res := runEAPTLSHandshake(t, serverCfg, client.session(pki, nil))
			if res.serverEAPSuccess {
				t.Fatal("the authenticator sent EAP-Success")
			}
			refusedByKeyUsage(t, res.sess.Err())
		})
	}
}

// pathClient is an EAP-TLS client whose certificate message carries its leaf and the CA that
// issued the leaf.
type pathClient struct {
	chainPEM, keyPEM []byte
}

func newPathClient(t *testing.T, issuer *x509.Certificate, issuerKey *ecdsa.PrivateKey) pathClient {
	t.Helper()
	leafPEM, keyPEM := newLeaf(t, issuer, issuerKey, "eap-tls-client", 901, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	return pathClient{chainPEM: append(leafPEM, issuerPEM...), keyPEM: keyPEM}
}

// session opens the client's side of one exchange. A nil store never resumes.
func (c pathClient) session(pki *eapTLSPKI, store *Resumption) *PeerSession {
	return NewPeerSessionTLS("eap-tls-client", &PeerTLSConfig{
		CertPEM:        c.chainPEM,
		KeyPEM:         c.keyPEM,
		CACertPEM:      pki.trustedCAPEM,
		CRLPEM:         pki.trustedCRLPEM,
		Resumption:     store,
		ServerIdentity: "eap-tls-server",
	})
}

// refusedByKeyUsage fails the test unless err refuses a chain for the key usage of a CA on it.
func refusedByKeyUsage(t *testing.T, err error) {
	t.Helper()
	const refusal = "does not set keyCertSign"
	if err == nil {
		t.Fatal("the chain was accepted")
	}
	if !strings.Contains(err.Error(), refusal) {
		t.Fatalf("the chain was refused for %v, want a refusal that says %q", err, refusal)
	}
}

// TestEAPTLSAuthenticatorAppliesThePathRulesToAResumedSession checks that a session ticket
// does not carry a client past the path rules, with and without configured intermediates.
//
// Method: the first exchange runs with the authenticator's own chain check taken out, so it
// issues a ticket to a client whose intermediate has a key usage that sets no bit. The
// second exchange redeems that ticket against an unchanged authenticator.
func TestEAPTLSAuthenticatorAppliesThePathRulesToAResumedSession(t *testing.T) {
	pki := newEAPTLSPKI(t)
	sub, subKey := unsigningCA(t, pki.trustedCA, pki.trustedCAKey)
	client := newPathClient(t, sub, subKey)
	_, _, otherPEM := newSubCA(t, pki.trustedCA, pki.trustedCAKey, "configured-sub", 903)

	for _, tc := range []struct {
		name       string
		configured []byte
	}{
		{"no intermediate configured", nil},
		{"another intermediate configured", otherPEM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peerStore := NewResumption(time.Now, true)
			serverCfg := pki.serverConfigResuming(NewResumption(time.Now, true))
			serverCfg.IntermediateCertPEM = tc.configured

			first := driveTunedEAPTLSFlight(t, serverCfg, client.session(pki, peerStore), tls.VersionTLS13, eapTLS13Rounds,
				func(config *tls.Config) { config.VerifyConnection = nil })
			requireCompleted(t, first, "the exchange with no chain check")

			resumed := driveEAPTLSFlight(t, serverCfg, client.session(pki, peerStore), tls.VersionTLS13, eapTLS13Rounds)
			if !resumed.sess.Resumed() {
				t.Fatal("the second exchange did not resume, so this case shows nothing about a resumed session")
			}
			if resumed.successAt >= 0 {
				t.Fatal("the authenticator sent EAP-Success")
			}
			refusedByKeyUsage(t, resumed.sess.Err())
		})
	}
}

// TestConfiguredIntermediateMustBeAbleToIssue checks that an authenticator refuses its own
// configuration, before any exchange, when a configured intermediate has a key usage that
// sets no bit, and takes one that carries no key usage extension.
func TestConfiguredIntermediateMustBeAbleToIssue(t *testing.T) {
	pki := newEAPTLSPKI(t)
	sub, _ := unsigningCA(t, pki.trustedCA, pki.trustedCAKey)
	silent := issueFromTemplate(t, &x509.Certificate{
		SerialNumber:          big.NewInt(904),
		Subject:               pkix.Name{CommonName: "silent-sub"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}, pathKey(t), pki.trustedCA, pki.trustedCAKey)

	configured := func(intermediate *x509.Certificate) error {
		cfg := pki.serverConfig()
		cfg.IntermediateCertPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: intermediate.Raw})
		sess, err := NewSession(TypeTLS, cfg)
		if err == nil {
			sess.Close()
		}
		return err
	}
	err := configured(sub)
	if err == nil {
		t.Fatal("an intermediate whose key usage sets no bit was accepted")
	}
	for _, want := range []string{"unsigning-sub", "key usage extension sets no bit"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
	if err := configured(silent); err != nil {
		t.Errorf("an intermediate with no key usage extension was refused: %v", err)
	}
}

// TestRefusalsEndWithTheirFix checks that a refusal of a certificate Ze is configured with
// says how to repair it, on its last line and with nothing after it.
func TestRefusalsEndWithTheirFix(t *testing.T) {
	pki := newEAPTLSPKI(t)
	unsigning, _ := unsigningCA(t, pki.trustedCA, pki.trustedCAKey)
	leafPEM, _ := newLeaf(t, pki.trustedCA, pki.trustedCAKey, "leaf", 905, nil)
	block := func(label string, der []byte) []byte {
		return pem.EncodeToMemory(&pem.Block{Type: label, Bytes: der})
	}
	configured := func(list []byte) error {
		_, err := parseIntermediateCAs(list)
		return err
	}
	// The list is not signed, because the key usage of its issuer is judged first.
	unsignable := crlSet{lists: []*x509.RevocationList{{RawIssuer: unsigning.RawSubject}}}
	chain := []*x509.Certificate{certificateFromPEM(t, leafPEM), unsigning}

	for _, tc := range []struct {
		name         string
		err          error
		problem, fix string
	}{
		{"an intermediate that may not issue", configured(block("CERTIFICATE", unsigning.Raw)), "unsigning-sub", "fix: reissue that CA certificate with keyCertSign"},
		{"an intermediate that is no CA", configured(leafPEM), "not a CA certificate", "fix: name the pki ca entry"},
		{"a PEM block of another type", configured(block("X509 CRL", []byte{1})), "X509 CRL", "fix: set one CA certificate"},
		{"a certificate that does not parse", configured(block("CERTIFICATE", []byte{1})), "cannot be read", "fix: set one CA certificate"},
		{"no PEM block", configured([]byte("not a certificate")), "holds no PEM CERTIFICATE block", "fix: set one CA certificate"},
		{
			"a list its issuer may not sign", checkChainRevocation(unsignable, [][]*x509.Certificate{chain}, tls.VersionTLS13, time.Now()),
			"RFC 9190 Section 5.4", "fix: reissue that CA certificate with cRLSign",
		},
	} {
		if tc.err == nil {
			t.Errorf("%s was accepted", tc.name)
			continue
		}
		lines := strings.Split(tc.err.Error(), "\n")
		if !strings.Contains(lines[0], tc.problem) {
			t.Errorf("%s: the first line does not say %q: %v", tc.name, tc.problem, tc.err)
		}
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, tc.fix) {
			t.Errorf("%s: the last line is %q, want it to open with %q", tc.name, last, tc.fix)
		}
		if strings.Contains(last, "RFC") {
			t.Errorf("%s: a reference stands on the line of the fix: %q", tc.name, last)
		}
	}
}

// TestRevocationListNeedsAnIssuerThatMaySignIt checks that a list is not read when the key
// usage of its issuer sets no bit, although that key signed it.
func TestRevocationListNeedsAnIssuerThatMaySignIt(t *testing.T) {
	ca, caKey, _ := newCA(t, "list-ca", 1)
	list := newCRL(t, ca, caKey)
	leafPEM, _ := newLeaf(t, ca, caKey, "list-node", 40, nil)
	leaf := certificateFromPEM(t, leafPEM)

	twin := issueFromTemplate(t, &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               ca.Subject,
		NotBefore:             ca.NotBefore,
		NotAfter:              ca.NotAfter,
		IsCA:                  true,
		BasicConstraintsValid: true,
		ExtraExtensions: []pkix.Extension{
			{Id: asn1.ObjectIdentifier{2, 5, 29, 15}, Critical: true, Value: []byte{0x03, 0x01, 0x00}},
		},
	}, caKey, ca, caKey)

	// RFC requirement: RFC5280-4.2.1.3-3 negative -- a chain is accepted on the revocation
	// list its CA's key signed when the key usage extension of that CA certificate sets
	// cRLSign.
	if err := VerifyChainsNotRevoked(list, [][]*x509.Certificate{{leaf, ca}}, time.Now()); err != nil {
		t.Errorf("a list from a CA that may sign one was not read: %v", err)
	}
	// RFC requirement: RFC5280-4.2.1.3-3 positive -- the same list is not used under a CA
	// certificate of the same name and key whose key usage extension sets no bit, and the
	// chain is refused.
	err := VerifyChainsNotRevoked(list, [][]*x509.Certificate{{leaf, twin}}, time.Now())
	if err == nil {
		t.Fatal("a list was read under a CA certificate whose key usage does not allow signing one")
	}
	if !strings.Contains(err.Error(), "does not set cRLSign") {
		t.Errorf("the refusal does not name the key usage: %v", err)
	}
}
