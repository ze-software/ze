// Design: docs/architecture/pki/tls-listeners.md -- server TLS material tests

package pki

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// chainPKIConfig builds a store config holding a root CA, an intermediate it
// signed, and a device certificate the intermediate signed. notAfter bounds the
// leaf so expiry cases can be built from the same helper.
func chainPKIConfig(t *testing.T, notAfter time.Time) *PKIConfig {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(100),
		Subject:               pkix.Name{CommonName: "chain root"},
		NotBefore:             time.Now().Add(-2 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          []byte{1, 1, 1, 1},
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(200),
		Subject:               pkix.Name{CommonName: "chain intermediate"},
		NotBefore:             time.Now().Add(-2 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          []byte{2, 2, 2, 2},
	}
	interDER, err := x509.CreateCertificate(rand.Reader, interTmpl, caCert, &interKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	interCert, err := x509.ParseCertificate(interDER)
	if err != nil {
		t.Fatal(err)
	}

	devKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	devTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(300),
		Subject:      pkix.Name{CommonName: "chain leaf"},
		NotBefore:    time.Now().Add(-2 * time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
	}
	devDER, err := x509.CreateCertificate(rand.Reader, devTmpl, interCert, &devKey.PublicKey, interKey)
	if err != nil {
		t.Fatal(err)
	}
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	// A second leaf, issued directly by the root, with no intermediate (AC-11).
	directKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	directTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(400),
		Subject:      pkix.Name{CommonName: "direct leaf"},
		NotBefore:    time.Now().Add(-2 * time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	directDER, err := x509.CreateCertificate(rand.Reader, directTmpl, caCert, &directKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	directCert, err := x509.ParseCertificate(directDER)
	if err != nil {
		t.Fatal(err)
	}

	return &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"chain-ca": {Name: "chain-ca", Certificate: caCert, Raw: caDER},
		},
		Certificates: map[string]*CertificateEntry{
			"web-cert": {
				Name:             "web-cert",
				Certificate:      devCert,
				Raw:              devDER,
				PrivateKey:       devKey,
				Intermediates:    []*x509.Certificate{interCert},
				RawIntermediates: [][]byte{interDER},
			},
			"direct-cert": {
				Name:        "direct-cert",
				Certificate: directCert,
				Raw:         directDER,
				PrivateKey:  directKey,
			},
			"keyless": {
				Name:             "keyless",
				Certificate:      devCert,
				Raw:              devDER,
				Intermediates:    []*x509.Certificate{interCert},
				RawIntermediates: [][]byte{interDER},
			},
		},
	}
}

func TestServerTLSMaterialAssemblesChain(t *testing.T) {
	// VALIDATES: AC-1/AC-4 -- the material a TLS listener serves carries the leaf
	// AND every intermediate, so a client can build the path to the trust anchor.
	// PREVENTS: serving a bare leaf, which browsers reject with
	// "unable to get local issuer certificate" whenever the intermediate is not
	// already cached.
	cfg := chainPKIConfig(t, time.Now().Add(365*24*time.Hour))
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Cleanup(func() { _ = Load(nil) })

	certPEM, keyPEM, err := ServerTLSMaterial("web-cert")
	if err != nil {
		t.Fatalf("ServerTLSMaterial: %v", err)
	}

	if got := pemBlockCount(certPEM, "CERTIFICATE"); got != 2 {
		t.Fatalf("certificate PEM holds %d CERTIFICATE blocks, want 2 (leaf + intermediate)", got)
	}

	// The material must be directly loadable by the TLS stack, leaf first.
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("tls.X509KeyPair on the produced material: %v", err)
	}
	if len(pair.Certificate) != 2 {
		t.Fatalf("served chain length = %d, want 2", len(pair.Certificate))
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if leaf.Subject.CommonName != "chain leaf" {
		t.Fatalf("first served certificate CN = %q, want the leaf", leaf.Subject.CommonName)
	}
	inter, err := x509.ParseCertificate(pair.Certificate[1])
	if err != nil {
		t.Fatal(err)
	}
	if inter.Subject.CommonName != "chain intermediate" {
		t.Fatalf("second served certificate CN = %q, want the intermediate", inter.Subject.CommonName)
	}
}

func TestServerTLSMaterialLeafOnly(t *testing.T) {
	// VALIDATES: AC-11 -- an entry with no intermediate yields a single-block
	// certificate PEM and no error. A leaf issued directly by a stored root has
	// nothing to add.
	cfg := chainPKIConfig(t, time.Now().Add(365*24*time.Hour))
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Cleanup(func() { _ = Load(nil) })

	certPEM, keyPEM, err := ServerTLSMaterial("direct-cert")
	if err != nil {
		t.Fatalf("ServerTLSMaterial: %v", err)
	}
	if got := pemBlockCount(certPEM, "CERTIFICATE"); got != 1 {
		t.Fatalf("certificate PEM holds %d CERTIFICATE blocks, want 1", got)
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("tls.X509KeyPair: %v", err)
	}
}

func TestServerTLSMaterialNotFound(t *testing.T) {
	// VALIDATES: AC-3/R-5 -- an unresolvable reference is an ERROR. The caller
	// must have nothing to serve, so it cannot quietly reach for a self-signed
	// certificate while the operator believes their chain is on the wire.
	cfg := chainPKIConfig(t, time.Now().Add(365*24*time.Hour))
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Cleanup(func() { _ = Load(nil) })

	certPEM, keyPEM, err := ServerTLSMaterial("no-such-cert")
	if err == nil {
		t.Fatal("expected an error for an unknown certificate name")
	}
	if certPEM != nil || keyPEM != nil {
		t.Fatal("no material may be returned alongside an error")
	}
	if !strings.Contains(err.Error(), "no-such-cert") {
		t.Fatalf("error %q does not name the unresolved reference", err)
	}
	// The available names help the operator spot a typo.
	if !strings.Contains(err.Error(), "web-cert") {
		t.Fatalf("error %q does not list the available certificates", err)
	}
}

func TestServerTLSMaterialNoPrivateKey(t *testing.T) {
	// VALIDATES: AC-7 -- a store entry with no `private { key }` cannot serve
	// TLS. The pki block makes the key optional (a peer's certificate needs
	// none), so this is a reachable operator mistake, not a defensive branch.
	cfg := chainPKIConfig(t, time.Now().Add(365*24*time.Hour))
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Cleanup(func() { _ = Load(nil) })

	_, _, err := ServerTLSMaterial("keyless")
	if err == nil {
		t.Fatal("expected an error for a certificate with no private key")
	}
	if !strings.Contains(err.Error(), "private key") {
		t.Fatalf("error %q does not explain the missing private key", err)
	}
}

func TestServerTLSMaterialEmptyName(t *testing.T) {
	// An empty name means "no reference configured" and must never reach this
	// loader; if it does, it is a wiring defect. Fail closed rather than return
	// empty material a caller could hand to a TLS listener.
	_, _, err := ServerTLSMaterial("")
	if err == nil {
		t.Fatal("expected an error for an empty certificate name")
	}
}

func TestCandidateLGCertificateMaterial(t *testing.T) {
	// VALIDATES: AC-21 -- ServerTLSMaterialFrom resolves a candidate-only
	// certificate chain, rejects a live-only certificate name and a candidate
	// certificate missing its private key (or holding a mismatched key pair),
	// and never mutates the installed live PKI store.
	// PREVENTS: config validation or reload preflight from either consulting
	// stale live certificates or replacing live serving material before apply.
	notAfter := time.Now().Add(365 * 24 * time.Hour)
	liveCfg := namedChainPKIConfig(t, "live", "live-only", "", notAfter)
	candCfg := namedChainPKIConfig(t, "candidate", "cand-only", "cand-keyless", notAfter)

	wrongKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	candEntry := candCfg.Certificates["cand-only"]
	candCfg.Certificates["cand-mismatched"] = &CertificateEntry{
		Name:             "cand-mismatched",
		Certificate:      candEntry.Certificate,
		Raw:              candEntry.Raw,
		PrivateKey:       wrongKey,
		Intermediates:    candEntry.Intermediates,
		RawIntermediates: candEntry.RawIntermediates,
	}

	if err := Load(liveCfg); err != nil {
		t.Fatalf("Load(liveCfg): %v", err)
	}
	t.Cleanup(func() { _ = Load(nil) })

	wantLiveCertPEM, wantLiveKeyPEM, err := ServerTLSMaterial("live-only")
	if err != nil {
		t.Fatalf("baseline ServerTLSMaterial(live-only): %v", err)
	}
	if _, err := tls.X509KeyPair(wantLiveCertPEM, wantLiveKeyPEM); err != nil {
		t.Fatalf("baseline tls.X509KeyPair: %v", err)
	}

	assertLiveIntact := func(step string) {
		t.Helper()
		gotCertPEM, gotKeyPEM, liveErr := ServerTLSMaterial("live-only")
		if liveErr != nil {
			t.Fatalf("%s: ServerTLSMaterial(live-only) failed: %v", step, liveErr)
		}
		if !bytes.Equal(gotCertPEM, wantLiveCertPEM) {
			t.Fatalf("%s: live certificate PEM changed", step)
		}
		if !bytes.Equal(gotKeyPEM, wantLiveKeyPEM) {
			t.Fatalf("%s: live private key PEM changed", step)
		}
		if strayCert, strayKey, strayErr := ServerTLSMaterial("cand-only"); strayErr == nil || strayCert != nil || strayKey != nil {
			t.Fatalf("%s: candidate-only certificate leaked into live store: err=%v", step, strayErr)
		}
	}

	// 1. Resolve a candidate-only certificate name.
	candCertPEM, candKeyPEM, err := ServerTLSMaterialFrom(candCfg, "cand-only")
	if err != nil {
		t.Fatalf("ServerTLSMaterialFrom(candCfg, cand-only): %v", err)
	}
	if got := pemBlockCount(candCertPEM, "CERTIFICATE"); got != 2 {
		t.Fatalf("candidate certificate PEM holds %d CERTIFICATE blocks, want 2", got)
	}
	if bytes.Equal(candCertPEM, wantLiveCertPEM) {
		t.Fatal("candidate certificate PEM unexpectedly matched installed live PEM")
	}
	pair, err := tls.X509KeyPair(candCertPEM, candKeyPEM)
	if err != nil {
		t.Fatalf("tls.X509KeyPair(candidate): %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if leaf.Subject.CommonName != "candidate leaf" {
		t.Fatalf("candidate leaf CN = %q, want %q", leaf.Subject.CommonName, "candidate leaf")
	}
	inter, err := x509.ParseCertificate(pair.Certificate[1])
	if err != nil {
		t.Fatal(err)
	}
	if inter.Subject.CommonName != "candidate intermediate" {
		t.Fatalf("candidate intermediate CN = %q, want %q", inter.Subject.CommonName, "candidate intermediate")
	}
	assertLiveIntact("after candidate-only resolution")

	// 2. Reject a live-only certificate name absent from the candidate.
	gotCertPEM, gotKeyPEM, err := ServerTLSMaterialFrom(candCfg, "live-only")
	if err == nil {
		t.Fatal("expected live-only name to be rejected against candidate")
	}
	if gotCertPEM != nil || gotKeyPEM != nil {
		t.Fatal("no material may be returned when candidate lookup fails")
	}
	if !strings.Contains(err.Error(), "live-only") {
		t.Fatalf("error %q does not name the missing certificate", err)
	}
	if !strings.Contains(err.Error(), "cand-only") {
		t.Fatalf("error %q does not list candidate certificate names", err)
	}
	assertLiveIntact("after live-only rejection")

	// 3. Reject a candidate certificate missing its private key.
	gotCertPEM, gotKeyPEM, err = ServerTLSMaterialFrom(candCfg, "cand-keyless")
	if err == nil {
		t.Fatal("expected keyless candidate certificate to be rejected")
	}
	if gotCertPEM != nil || gotKeyPEM != nil {
		t.Fatal("no material may be returned for a keyless candidate certificate")
	}
	if !strings.Contains(err.Error(), "cand-keyless") || !strings.Contains(err.Error(), "private key") {
		t.Fatalf("error %q does not report missing private key for cand-keyless", err)
	}
	assertLiveIntact("after keyless candidate rejection")

	// 4. Reject a candidate certificate whose private key does not match its leaf.
	gotCertPEM, gotKeyPEM, err = ServerTLSMaterialFrom(candCfg, "cand-mismatched")
	if err == nil {
		t.Fatal("expected mismatched candidate key pair to be rejected")
	}
	if gotCertPEM != nil || gotKeyPEM != nil {
		t.Fatal("no material may be returned for a mismatched candidate key pair")
	}
	if !strings.Contains(err.Error(), "cand-mismatched") {
		t.Fatalf("error %q does not name cand-mismatched", err)
	}
	assertLiveIntact("after mismatched candidate key rejection")

	// 5. Reject a nil candidate without falling back to the installed store.
	gotCertPEM, gotKeyPEM, err = ServerTLSMaterialFrom(nil, "live-only")
	if err == nil {
		t.Fatal("expected nil candidate to reject live-only name")
	}
	if gotCertPEM != nil || gotKeyPEM != nil {
		t.Fatal("no material may be returned for a nil candidate")
	}
	assertLiveIntact("after nil candidate rejection")

	// 6. Reject an empty certificate name.
	gotCertPEM, gotKeyPEM, err = ServerTLSMaterialFrom(candCfg, "")
	if !errors.Is(err, errServerTLSNoName) {
		t.Fatalf("ServerTLSMaterialFrom(candCfg, \"\") error = %v, want %v", err, errServerTLSNoName)
	}
	if gotCertPEM != nil || gotKeyPEM != nil {
		t.Fatal("no material may be returned for an empty certificate name")
	}
	assertLiveIntact("after empty name rejection")
}

// namedChainPKIConfig builds a distinct root -> intermediate -> leaf PKI set
// labeled by label so tests can verify complete isolation between installed
// and candidate certificate stores.
func namedChainPKIConfig(t *testing.T, label, certName, keylessName string, notAfter time.Time) *PKIConfig {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(101),
		Subject:               pkix.Name{CommonName: label + " root"},
		NotBefore:             time.Now().Add(-2 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          []byte(label + "-ca"),
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(201),
		Subject:               pkix.Name{CommonName: label + " intermediate"},
		NotBefore:             time.Now().Add(-2 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          []byte(label + "-inter"),
	}
	interDER, err := x509.CreateCertificate(rand.Reader, interTmpl, caCert, &interKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	interCert, err := x509.ParseCertificate(interDER)
	if err != nil {
		t.Fatal(err)
	}

	devKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	devTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(301),
		Subject:      pkix.Name{CommonName: label + " leaf"},
		NotBefore:    time.Now().Add(-2 * time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{label + ".example"},
	}
	devDER, err := x509.CreateCertificate(rand.Reader, devTmpl, interCert, &devKey.PublicKey, interKey)
	if err != nil {
		t.Fatal(err)
	}
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	certs := map[string]*CertificateEntry{
		certName: {
			Name:             certName,
			Certificate:      devCert,
			Raw:              devDER,
			PrivateKey:       devKey,
			Intermediates:    []*x509.Certificate{interCert},
			RawIntermediates: [][]byte{interDER},
		},
	}
	if keylessName != "" {
		certs[keylessName] = &CertificateEntry{
			Name:             keylessName,
			Certificate:      devCert,
			Raw:              devDER,
			Intermediates:    []*x509.Certificate{interCert},
			RawIntermediates: [][]byte{interDER},
		}
	}

	return &PKIConfig{
		CACerts: map[string]*CACertEntry{
			label + "-ca": {Name: label + "-ca", Certificate: caCert, Raw: caDER},
		},
		Certificates: certs,
	}
}

func TestCheckCertReferenceDiagnostics(t *testing.T) {
	// VALIDATES: AC-8/AC-11 -- the doctor helper classifies every way a
	// configured reference can be wrong, using distinct codes so `ze show diagnostic`
	// gives the operator the right fix.
	now := time.Now()
	healthy := chainPKIConfig(t, now.Add(365*24*time.Hour))

	t.Run("no reference configured is not a problem", func(t *testing.T) {
		if got := CheckCertReference(healthy, "", now); got != nil {
			t.Fatalf("unset reference produced %v, want no diagnostics", got)
		}
	})

	t.Run("healthy reference is clean", func(t *testing.T) {
		if got := CheckCertReference(healthy, "web-cert", now); len(got) != 0 {
			t.Fatalf("healthy reference produced %v, want none", got)
		}
	})

	t.Run("leaf-only reference issued by a stored root is clean", func(t *testing.T) {
		// AC-11: no intermediate, no incomplete-chain diagnostic.
		if got := CheckCertReference(healthy, "direct-cert", now); len(got) != 0 {
			t.Fatalf("direct-issued leaf produced %v, want none", got)
		}
	})

	t.Run("missing entry", func(t *testing.T) {
		got := CheckCertReference(healthy, "typo", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSReference, "error", "typo")
	})

	t.Run("nil config with a reference set", func(t *testing.T) {
		// An operator who wrote `certificate lan` and no pki block at all.
		got := CheckCertReference(nil, "lan", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSReference, "error", "lan")
	})

	t.Run("keyless entry", func(t *testing.T) {
		got := CheckCertReference(healthy, "keyless", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSReference, "error", "private key")
	})

	t.Run("expired certificate", func(t *testing.T) {
		expired := chainPKIConfig(t, now.Add(-time.Hour))
		got := CheckCertReference(expired, "web-cert", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSExpired, "error", "web-cert")
	})

	t.Run("certificate expiring inside the warning window", func(t *testing.T) {
		soon := chainPKIConfig(t, now.Add(10*24*time.Hour))
		got := CheckCertReference(soon, "web-cert", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSExpired, "warning", "day")
	})

	t.Run("intermediate that does not issue the leaf", func(t *testing.T) {
		// AKI/SKI mismatch: the operator pasted the wrong intermediate, so the
		// served chain does not reach the trust anchor.
		broken := chainPKIConfig(t, now.Add(365*24*time.Hour))
		other := chainPKIConfig(t, now.Add(365*24*time.Hour))
		entry := broken.Certificates["web-cert"]
		otherInter := other.Certificates["web-cert"]
		entry.Intermediates = otherInter.Intermediates
		entry.RawIntermediates = otherInter.RawIntermediates

		got := CheckCertReference(broken, "web-cert", now)
		requireProblem(t, got, diagnostic.CodeDoctorTLSReference, "error", "chain")
	})
}

func requireProblem(t *testing.T, got []CertProblem, code, severity, substr string) {
	t.Helper()
	for _, p := range got {
		if p.Code == code && p.Severity == severity && strings.Contains(p.Message, substr) {
			return
		}
	}
	t.Fatalf("no %s/%s diagnostic containing %q in %+v", code, severity, substr, got)
}

func pemBlockCount(data []byte, blockType string) int {
	count := 0
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return count
		}
		if block.Type == blockType {
			count++
		}
	}
}
