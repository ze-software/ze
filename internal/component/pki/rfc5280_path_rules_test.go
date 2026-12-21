// Design: docs/architecture/pki/pki-store.md -- PKI store validation
// Related: config.go -- parseCACert, which reads a CA and the lists it signed
// Related: tls.go -- verifyEntryChain, the chain judge commit, doctor and show share
// Related: ../../core/certpath/certpath.go -- the path rules both reach
//
// VALIDATES: the PKI store refuses a revocation list, and a certificate, whose issuer has a
// key usage extension that does not allow its key to sign one.
// PREVENTS: a commit that accepts a CA certificate the IKE engine and EAP-TLS then refuse,
// and doctor or show disagreeing with commit about the same chain.

package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

// usageAuthority issues a self-signed CA certificate for key. usage is the value of its key
// usage extension, and nil leaves the extension out.
func usageAuthority(t *testing.T, key *ecdsa.PrivateKey, usage []byte) *x509.Certificate {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "usage-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	if usage != nil {
		template.ExtraExtensions = []pkix.Extension{{Id: keyUsageOID, Critical: true, Value: usage}}
	}
	return usageCertificate(t, template, template, &key.PublicKey, key)
}

func usageCertificate(t *testing.T, template, issuer *x509.Certificate, public *ecdsa.PublicKey, signer *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, public, signer)
	if err != nil {
		t.Fatalf("create the certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse the certificate: %v", err)
	}
	return cert
}

func usageKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate a key: %v", err)
	}
	return key
}

// Values of a key usage extension: a BIT STRING of no bits, of keyCertSign alone, and of
// keyCertSign with cRLSign.
var (
	usageNoBits      = []byte{0x03, 0x01, 0x00}
	usageCertSign    = []byte{0x03, 0x02, 0x02, 0x04}
	usageCertCRLSign = []byte{0x03, 0x02, 0x01, 0x06}
)

// TestRFC5280RevocationListNeedsAnIssuerThatMaySignIt checks which key usage lets a pki ca
// carry the revocation list its key signed.
//
// Method: one key signs one list. Four CA certificates of that name and key differ only in
// their key usage extension, and each is loaded with the same list.
func TestRFC5280RevocationListNeedsAnIssuerThatMaySignIt(t *testing.T) {
	key := usageKey(t)
	list := pemDocument(t, pemBlockCRL, testCRLDER(t, key, usageAuthority(t, key, usageCertCRLSign).Raw, 42))

	for _, tc := range []struct {
		name    string
		usage   []byte
		accepts bool
	}{
		// RFC requirement: RFC5280-4.2.1.3-3 positive -- a revocation list its CA's key signed
		// is refused at config load, with cRLSign named as the reason, when the key usage
		// extension of that CA certificate sets no bit, and when it sets keyCertSign alone.
		{"a key usage that sets no bit", usageNoBits, false},
		{"a key usage of keyCertSign alone", usageCertSign, false},
		// RFC requirement: RFC5280-4.2.1.3-3 negative -- the same list is loaded when that
		// extension sets cRLSign, and when the CA certificate carries no key usage extension.
		{"a key usage with cRLSign", usageCertCRLSign, true},
		{"no key usage", nil, true},
	} {
		cfg, err := ParseConfig(makeCATree(t, usageAuthority(t, key, tc.usage).Raw, []string{list}))
		if tc.accepts {
			if err != nil {
				t.Errorf("%s: the list was refused: %v", tc.name, err)
				continue
			}
			if len(cfg.CACerts["test-ca"].RawCRLs) != 1 {
				t.Errorf("%s: the CA holds %d lists, want 1", tc.name, len(cfg.CACerts["test-ca"].RawCRLs))
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: the list was loaded", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), "does not set cRLSign") {
			t.Errorf("%s: the refusal does not name the key usage: %v", tc.name, err)
		}
	}
}

// TestStoredChainNeedsAnIssuerThatMaySignIt checks that commit, doctor and show give one
// verdict on a certificate whose CA has a key usage that sets no bit.
func TestStoredChainNeedsAnIssuerThatMaySignIt(t *testing.T) {
	const refusal = "does not set keyCertSign"
	key, deviceKey := usageKey(t), usageKey(t)
	now := time.Now()

	for _, tc := range []struct {
		name    string
		usage   []byte
		accepts bool
	}{
		{"a key usage that sets no bit", usageNoBits, false},
		{"a key usage with keyCertSign", usageCertSign, true},
		{"no key usage", nil, true},
	} {
		ca := usageAuthority(t, key, tc.usage)
		device := usageCertificate(t, &x509.Certificate{
			SerialNumber: big.NewInt(2),
			Subject:      pkix.Name{CommonName: "usage-device"},
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(300 * 24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
		}, ca, &deviceKey.PublicKey, key)
		cfg := &PKIConfig{
			CACerts:      map[string]*CACertEntry{"usage-ca": {Name: "usage-ca", Certificate: ca, Raw: ca.Raw}},
			Certificates: map[string]*CertificateEntry{"device": {Name: "device", Certificate: device, Raw: device.Raw, PrivateKey: deviceKey}},
		}

		commit := Validate(cfg)
		problems := CheckCertReference(cfg, "device", now)
		shown := certDetailMap("device", "device", device, true, now, &storeState{caCerts: cfg.CACerts, certificates: cfg.Certificates})
		if tc.accepts {
			if commit != nil {
				t.Errorf("%s: commit refused the chain: %v", tc.name, commit)
			}
			if len(problems) != 0 {
				t.Errorf("%s: doctor reported %v", tc.name, problems)
			}
			if shown["chain-valid"] != true {
				t.Errorf("%s: show reports the chain invalid: %v", tc.name, shown["chain-error"])
			}
			continue
		}
		if !errors.Is(commit, errPKIChainValidation) || !strings.Contains(commit.Error(), refusal) {
			t.Errorf("%s: commit answered %v, want a chain refusal that says %q", tc.name, commit, refusal)
		}
		if len(problems) != 1 || !strings.Contains(problems[0].Message, refusal) {
			t.Errorf("%s: doctor reported %v, want one problem that says %q", tc.name, problems, refusal)
		}
		reason, _ := shown["chain-error"].(string)
		if shown["chain-valid"] != false || !strings.Contains(reason, refusal) {
			t.Errorf("%s: show reports valid=%v, %q, want a refusal that says %q", tc.name, shown["chain-valid"], reason, refusal)
		}
	}
}

// TestDoctorGivesThePathRulesOwnFix checks what doctor says of a chain that was built and then
// refused by a path rule: the fault that rule found, and the fix of that fault alone. A chain
// that was not built keeps the message that says so.
func TestDoctorGivesThePathRulesOwnFix(t *testing.T) {
	const notBuilt = "does not build a chain to a configured ca certificate"
	key, deviceKey := usageKey(t), usageKey(t)
	now := time.Now()
	ca := usageAuthority(t, key, usageNoBits)
	device := usageCertificate(t, &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "usage-device"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(300 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}, ca, &deviceKey.PublicKey, key)
	certificates := map[string]*CertificateEntry{"device": {Name: "device", Certificate: device, Raw: device.Raw, PrivateKey: deviceKey}}

	problems := CheckCertReference(&PKIConfig{
		CACerts:      map[string]*CACertEntry{"usage-ca": {Name: "usage-ca", Certificate: ca, Raw: ca.Raw}},
		Certificates: certificates,
	}, "device", now)
	if len(problems) != 1 {
		t.Fatalf("doctor reported %v, want one problem", problems)
	}
	refused := problems[0]
	if !strings.HasPrefix(refused.Message, "certificate device cannot be used: the key usage of CA certificate ") {
		t.Errorf("the message does not open with the fault of the path rule: %q", refused.Message)
	}
	for _, unwanted := range []string{notBuilt, "check the intermediate", "fix:", "\n"} {
		if strings.Contains(refused.Message, unwanted) {
			t.Errorf("the message holds %q: %q", unwanted, refused.Message)
		}
	}
	if want := "reissue that CA certificate with keyCertSign in its key usage"; refused.Fix != want {
		t.Errorf("the fix is %q, want %q", refused.Fix, want)
	}

	problems = CheckCertReference(&PKIConfig{Certificates: certificates}, "device", now)
	if len(problems) != 1 {
		t.Fatalf("doctor reported %v for a certificate with no ca, want one problem", problems)
	}
	if !strings.Contains(problems[0].Message, notBuilt) {
		t.Errorf("the message does not say that no chain was built: %q", problems[0].Message)
	}
	if problems[0].Fix != "" {
		t.Errorf("a chain that was not built has the fix %q, want the one of the listener", problems[0].Fix)
	}
}

// TestCAWithAnEmptyKeyUsageIsRefusedAtCommit checks that a commit refuses a pki ca that has no
// revocation list and no issued certificate when its key usage sets no bit, and takes one
// that carries no key usage extension.
func TestCAWithAnEmptyKeyUsageIsRefusedAtCommit(t *testing.T) {
	key := usageKey(t)
	for _, tc := range []struct {
		name  string
		usage []byte
	}{
		{"no key usage", nil},
		{"a key usage of keyCertSign alone", usageCertSign},
	} {
		cfg, err := ParseConfig(makeCATree(t, usageAuthority(t, key, tc.usage).Raw, nil))
		if err != nil {
			t.Errorf("%s: the CA was refused: %v", tc.name, err)
			continue
		}
		if cfg.CACerts["test-ca"] == nil {
			t.Errorf("%s: the CA was not loaded", tc.name)
		}
	}

	_, err := ParseConfig(makeCATree(t, usageAuthority(t, key, usageNoBits).Raw, nil))
	if err == nil {
		t.Fatal("a CA whose key usage sets no bit was loaded")
	}
	if problem, _, _ := strings.Cut(err.Error(), "\n"); !strings.Contains(problem, `"test-ca"`) || !strings.Contains(problem, "key usage extension that sets no bit") {
		t.Errorf("the refusal does not open with the CA and its fault: %v", err)
	}
	lines := strings.Split(err.Error(), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "fix: set pki ca test-ca certificate ") {
		t.Errorf("the refusal ends with %q, want the command that fixes it", last)
	}
}
