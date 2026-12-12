// Design: docs/architecture/pki/pki-store.md -- PKI store tests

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

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

func testPKIConfig(t *testing.T) *PKIConfig {
	t.Helper()
	caKey, caDER := testCACertDER(t)
	devKey, devDER := testDeviceCertDER(t, caKey, caDER)

	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	return &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"test-ca": {Name: "test-ca", Certificate: caCert, Raw: caDER},
		},
		Certificates: map[string]*CertificateEntry{
			"dev-1": {Name: "dev-1", Certificate: devCert, Raw: devDER, PrivateKey: devKey},
		},
	}
}

func TestLoadAndGetCA(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	ca := GetCA("test-ca")
	if ca == nil {
		t.Fatal("GetCA returned nil for 'test-ca'")
	}
	if ca.Certificate.Subject.CommonName != "Test CA" {
		t.Errorf("expected CN 'Test CA', got %q", ca.Certificate.Subject.CommonName)
	}

	if GetCA("nonexistent") != nil {
		t.Error("expected nil for nonexistent CA")
	}
}

func TestLoadAndGetCertificate(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	cert := GetCertificate("dev-1")
	if cert == nil {
		t.Fatal("GetCertificate returned nil for 'dev-1'")
	}
	if cert.Certificate.Subject.CommonName != "Test Device" {
		t.Errorf("expected CN 'Test Device', got %q", cert.Certificate.Subject.CommonName)
	}
	if cert.PrivateKey == nil {
		t.Error("expected private key")
	}

	if GetCertificate("nonexistent") != nil {
		t.Error("expected nil for nonexistent certificate")
	}
}

func TestChainValidation(t *testing.T) {
	cfg := testPKIConfig(t)
	err := Load(cfg)
	if err != nil {
		t.Fatalf("Load should succeed for valid chain: %v", err)
	}
}

func TestChainValidationFails(t *testing.T) {
	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherCA := &x509.Certificate{
		SerialNumber:          big.NewInt(99),
		Subject:               pkix.Name{CommonName: "Other CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	otherCaDER, err := x509.CreateCertificate(rand.Reader, otherCA, otherCA, &otherKey.PublicKey, otherKey)
	if err != nil {
		t.Fatal(err)
	}
	otherCaCert, err := x509.ParseCertificate(otherCaDER)
	if err != nil {
		t.Fatal(err)
	}

	caKey, caDER := testCACertDER(t)
	_, devDER := testDeviceCertDER(t, caKey, caDER)
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"other-ca": {Name: "other-ca", Certificate: otherCaCert, Raw: otherCaDER},
		},
		Certificates: map[string]*CertificateEntry{
			"dev-1": {Name: "dev-1", Certificate: devCert, Raw: devDER},
		},
	}

	err = Load(cfg)
	if err == nil {
		t.Fatal("expected chain validation failure")
	}
	if !strings.Contains(err.Error(), "chain validation") {
		t.Errorf("expected chain validation error, got: %v", err)
	}
}

func TestExpiredCertRejected(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Expired CA"},
		NotBefore:             time.Now().Add(-48 * time.Hour),
		NotAfter:              time.Now().Add(-time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"expired-ca": {Name: "expired-ca", Certificate: cert, Raw: der},
		},
		Certificates: make(map[string]*CertificateEntry),
	}

	err = Load(cfg)
	if err == nil {
		t.Fatal("expected expired cert error")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("expected expired error, got: %v", err)
	}
}

func TestValidateDoesNotMutateStore(t *testing.T) {
	good := testPKIConfig(t)
	if err := Load(good); err != nil {
		t.Fatalf("Load good: %v", err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Expired CA"},
		NotBefore:             time.Now().Add(-48 * time.Hour),
		NotAfter:              time.Now().Add(-time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	bad := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"expired-ca": {Name: "expired-ca", Certificate: cert, Raw: der},
		},
		Certificates: make(map[string]*CertificateEntry),
	}
	if err := Validate(bad); err == nil {
		t.Fatal("expected Validate to reject expired CA")
	}

	if GetCA("test-ca") == nil {
		t.Fatal("Validate must not clear existing CA state")
	}
	if GetCertificate("dev-1") == nil {
		t.Fatal("Validate must not clear existing certificate state")
	}
	if GetCA("expired-ca") != nil {
		t.Fatal("Validate must not publish rejected config")
	}
}

func TestStoreAtomicSwap(t *testing.T) {
	cfg1 := testPKIConfig(t)
	if err := Load(cfg1); err != nil {
		t.Fatalf("Load cfg1: %v", err)
	}

	ca1 := GetCA("test-ca")
	if ca1 == nil {
		t.Fatal("expected test-ca after first load")
	}

	caKey2, caDER2 := testCACertDER(t)
	_ = caKey2
	caCert2, err := x509.ParseCertificate(caDER2)
	if err != nil {
		t.Fatal(err)
	}

	cfg2 := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"new-ca": {Name: "new-ca", Certificate: caCert2, Raw: caDER2},
		},
		Certificates: make(map[string]*CertificateEntry),
	}
	if err := Load(cfg2); err != nil {
		t.Fatalf("Load cfg2: %v", err)
	}

	if GetCA("test-ca") != nil {
		t.Error("test-ca should be gone after swap")
	}
	if GetCA("new-ca") == nil {
		t.Error("new-ca should exist after swap")
	}
}

func TestLoadNil(t *testing.T) {
	if err := Load(nil); err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if GetCA("anything") != nil {
		t.Error("expected nil after loading nil config")
	}
}

func TestListCACerts(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	cas := listCACerts()
	if len(cas) != 1 {
		t.Fatalf("expected 1 CA, got %d", len(cas))
	}
	if cas[0].Name != "test-ca" {
		t.Errorf("expected 'test-ca', got %q", cas[0].Name)
	}
}

func TestListCertificates(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	certs := listCertificates()
	if len(certs) != 1 {
		t.Fatalf("expected 1 certificate, got %d", len(certs))
	}
	if certs[0].Name != "dev-1" {
		t.Errorf("expected 'dev-1', got %q", certs[0].Name)
	}
}

func TestShowPKICertificates(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificates(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowPKICertificates: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	count, ok := data["count"].(int)
	if !ok || count != 2 {
		t.Errorf("expected count=2, got %v", data["count"])
	}
}

func TestShowPKICertificateByName(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificate(nil, limitCertNameArgs("dev-1"))
	if err != nil {
		t.Fatalf("handleShowPKICertificate: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	if data["name"] != "dev-1" {
		t.Errorf("expected name=dev-1, got %v", data["name"])
	}
	if data["has-private-key"] != true {
		t.Error("expected has-private-key=true")
	}
}

func TestShowPKICertificateNotFound(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificate(nil, limitCertNameArgs("nonexistent"))
	if err != nil {
		t.Fatalf("handleShowPKICertificate: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error status, got %q", resp.Status)
	}
}

func TestShowPKICertificateNoArgs(t *testing.T) {
	resp, err := handleShowPKICertificate(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowPKICertificate: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error status, got %q", resp.Status)
	}
}

func TestShowPKICertPEM(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificatePEM(nil, limitCertNameArgs("dev-1"))
	if err != nil {
		t.Fatalf("show pki certificate pem | limit name dev-1: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	pemStr, ok := data["pem"].(string)
	if !ok || pemStr == "" {
		t.Fatal("expected non-empty pem string")
	}
	if !strings.Contains(pemStr, "BEGIN CERTIFICATE") {
		t.Error("PEM output missing certificate header")
	}
	if strings.Contains(pemStr, "PRIVATE KEY") {
		t.Error("PEM output should not contain private key")
	}
}

func TestShowPKICertPEMCA(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificatePEM(nil, limitCertNameArgs("test-ca"))
	if err != nil {
		t.Fatalf("show pki certificate pem | limit name test-ca: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	pemStr, ok := data["pem"].(string)
	if !ok || pemStr == "" {
		t.Fatal("expected non-empty pem string")
	}
	if !strings.Contains(pemStr, "BEGIN CERTIFICATE") {
		t.Error("CA PEM output missing certificate header")
	}
}

func TestShowPKICertPEMNotFound(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificatePEM(nil, limitCertNameArgs("nonexistent"))
	if err != nil {
		t.Fatalf("show pki certificate pem | limit name nonexistent: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error status, got %q", resp.Status)
	}
}

func confirmedBundleArgs(t *testing.T, name string) command.ValidatedArgs {
	t.Helper()
	defs := []command.ArgDef{
		commandtest.Must(command.NewFlagArg("confirm", command.ArgOptions{Mandatory: true})),
	}
	validated, err := command.ValidateArgs([]string{"confirm"}, defs, nil)
	if err != nil {
		t.Fatalf("ValidateArgs(confirm): %v", err)
	}
	return validated.WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, name}},
	})
}

func TestShowPKICertBundlePEM(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	unconfirmed, err := handleShowPKICertificateBundlePEM(nil, limitCertNameArgs("dev-1"))
	if err != nil {
		t.Fatalf("unconfirmed bundle pem returned unexpected error: %v", err)
	}
	if unconfirmed.Status != plugin.StatusError {
		t.Fatalf("expected error without confirm, got %q", unconfirmed.Status)
	}
	if !strings.Contains(strings.ToLower(unconfirmed.Error), "confirm") {
		t.Errorf("unconfirmed refusal %q does not name confirm", unconfirmed.Error)
	}
	if unconfirmed.Data != nil {
		t.Errorf("unconfirmed refusal leaked data: %v", unconfirmed.Data)
	}

	resp, err := handleShowPKICertificateBundlePEM(nil, confirmedBundleArgs(t, "dev-1"))
	if err != nil {
		t.Fatalf("show pki certificate bundle pem confirm | limit name dev-1: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	pemStr, ok := data["pem"].(string)
	if !ok || pemStr == "" {
		t.Fatal("expected non-empty pem string")
	}
	if !strings.Contains(pemStr, "BEGIN CERTIFICATE") {
		t.Error("bundle missing certificate")
	}
	if !strings.Contains(pemStr, "BEGIN PRIVATE KEY") {
		t.Error("bundle missing private key")
	}
	certIdx := strings.Index(pemStr, "BEGIN CERTIFICATE")
	keyIdx := strings.Index(pemStr, "BEGIN PRIVATE KEY")
	if certIdx > keyIdx {
		t.Error("certificate should appear before private key in bundle")
	}
}

func TestShowPKICertBundlePEMRejectsCA(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateBundlePEM(nil, confirmedBundleArgs(t, "test-ca"))
	if err != nil {
		t.Fatalf("show pki certificate bundle pem confirm | limit name test-ca: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error for CA cert, got %q", resp.Status)
	}
	if !strings.Contains(resp.Error, "device certificates") {
		t.Errorf("expected CA refusal message, got %q", resp.Error)
	}
}

func TestShowPKICertBundlePEMNoKey(t *testing.T) {
	caKey, caDER := testCACertDER(t)
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	_, devDER := testDeviceCertDER(t, caKey, caDER)
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"test-ca": {Name: "test-ca", Certificate: caCert, Raw: caDER},
		},
		Certificates: map[string]*CertificateEntry{
			"no-key": {Name: "no-key", Certificate: devCert, Raw: devDER},
		},
	}
	if lErr := Load(cfg); lErr != nil {
		t.Fatalf("Load: %v", lErr)
	}

	resp, rErr := handleShowPKICertificateBundlePEM(nil, confirmedBundleArgs(t, "no-key"))
	if rErr != nil {
		t.Fatalf("show pki certificate bundle pem confirm | limit name no-key: %v", rErr)
	}
	if resp.Status != "error" {
		t.Errorf("expected error for cert without key, got %q", resp.Status)
	}
	if !strings.Contains(resp.Error, "has no private key") {
		t.Errorf("expected no-private-key refusal message, got %q", resp.Error)
	}
}

func TestShowPKICertFingerprint(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("dev-1"))
	if err != nil {
		t.Fatalf("show pki certificate fingerprint | limit name dev-1: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	if data["name"] != "dev-1" {
		t.Errorf("expected name=dev-1, got %v", data["name"])
	}
	if data["algorithm"] != "sha256" {
		t.Errorf("expected default sha256, got %v", data["algorithm"])
	}
	fp, ok := data["fingerprint"].(string)
	if !ok || fp == "" {
		t.Fatal("expected non-empty fingerprint")
	}
	if !strings.Contains(fp, ":") {
		t.Error("fingerprint should be colon-separated")
	}
}

func TestShowPKICertFingerprintSHA512(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateFingerprint(nil, fingerprintArgs(t, "dev-1", "sha512"))
	if err != nil {
		t.Fatalf("show pki certificate fingerprint sha512 | limit name dev-1: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("expected plugin.Map, got %T", resp.Data)
	}
	if data["algorithm"] != "sha512" {
		t.Errorf("expected sha512, got %v", data["algorithm"])
	}
	fp, ok := data["fingerprint"].(string)
	if !ok || fp == "" {
		t.Fatal("expected non-empty fingerprint")
	}
	// SHA-512 = 128 hex chars + 63 colons
	if len(fp) != 191 {
		t.Errorf("expected sha512 fingerprint length 191, got %d", len(fp))
	}
}

// fingerprintArgs judges words as every route judges the tail of the
// fingerprint form (command.ValidateModelArgs: the tail judgment, then the
// leaves and the modifier groups the model declares, the algorithm choice
// group among them), then adds `| limit name <name>` to the operations the
// judgment produced, so the handler receives the value a typed line gives it.
func fingerprintArgs(t *testing.T, name string, words ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(cmdPKICertificateFingerprint, words, nil)
	if err != nil {
		t.Fatalf("ValidateModelArgs(%q, %q): %v", cmdPKICertificateFingerprint, words, err)
	}
	operations := append(validated.PipeOperations(), command.PipeOperation{
		Name: pipeOpLimit, Args: []string{limitKeyName, name},
	})
	return validated.WithPipeOperations(operations)
}

// VALIDATES: AC-51 and AC-9 on the fingerprint form: the algorithm the handler
// hashes with is the value the routes bind to the model's algorithm choice
// group, lowered as the model declares it, and the handler reads no word
// itself. Each digest's length is checked, so a word bound but not used would
// show as the SHA-256 length.
// PREVENTS: the handler parsing the typed words again beside the binding, so
// that a route which judged the line and a handler which read it could
// disagree on the algorithm; and a word no route bound being hashed with.
func TestShowPKICertFingerprintReadsTheBoundAlgorithm(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	for _, tc := range []struct {
		typed, algorithm string
		digestOctets     int
	}{
		{"sha256", algoSHA256, 32},
		{"sha384", algoSHA384, 48},
		{"sha512", algoSHA512, 64},
		{"SHA384", algoSHA384, 48},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			validated := fingerprintArgs(t, "dev-1", tc.typed)
			bound, found := validated.Value(fieldAlgorithm)
			if !found || bound != tc.algorithm {
				t.Fatalf("Value(%q) = %q, %v after %q, want %q bound", fieldAlgorithm, bound, found, tc.typed, tc.algorithm)
			}
			resp, err := handleShowPKICertificateFingerprint(nil, validated)
			if err != nil {
				t.Fatalf("handler error: %v", err)
			}
			data, ok := resp.Data.(plugin.Map)
			if !ok {
				t.Fatalf("answer is %T (status %v, error %q), want plugin.Map", resp.Data, resp.Status, resp.Error)
			}
			if data[fieldAlgorithm] != tc.algorithm {
				t.Errorf("algorithm = %v, want %q", data[fieldAlgorithm], tc.algorithm)
			}
			fp, _ := data["fingerprint"].(string)
			// Each octet is two hex digits, and a colon separates two octets.
			if want := tc.digestOctets*3 - 1; len(fp) != want {
				t.Errorf("fingerprint length = %d, want %d for %s", len(fp), want, tc.algorithm)
			}
		})
	}

	t.Run("a word no route bound is not read", func(t *testing.T) {
		resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("dev-1", algoSHA512))
		if err != nil {
			t.Fatalf("handler error: %v", err)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("answer is %T (status %v, error %q), want plugin.Map", resp.Data, resp.Status, resp.Error)
		}
		if data[fieldAlgorithm] != algoSHA256 {
			t.Errorf("algorithm = %v with sha512 only among the tokens, want the default %q", data[fieldAlgorithm], algoSHA256)
		}
	})
}

// VALIDATES: AC-9 on the fingerprint form: a word the algorithm choice group
// does not declare (md5) is never bound as the algorithm. Typed alone, the
// dispatcher's judgment takes it as the certificate name, which the handler
// answers as not found; typed before a name, it is refused as a leftover word
// before any handler runs. Replaces TestShowPKICertFingerprintBadAlgo, which
// handed md5 to the handler as a raw token for the handler to refuse.
// PREVENTS: md5 answered with a digest, or hashed under the default
// algorithm as if the operator had typed none.
func TestShowPKICertFingerprintBogusAlgorithmIsNoAlgorithm(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	registerPKICertificatePaths(t)

	validated, err := command.ValidateModelArgs(cmdPKICertificateFingerprint, []string{"md5"}, nil)
	if err != nil {
		t.Fatalf("ValidateModelArgs(md5): %v", err)
	}
	if algo, bound := validated.Value(fieldAlgorithm); bound {
		t.Fatalf("md5 was bound as the algorithm %q", algo)
	}
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) != 1 || names[0] != "md5" {
		t.Fatalf("limit names = %q, want md5 taken as the certificate name", names)
	}
	resp, err := handleShowPKICertificateFingerprint(nil, validated)
	if err != nil {
		t.Fatalf("handler error: %v", err)
	}
	if resp.Status != plugin.StatusError || !strings.Contains(resp.Error, "certificate md5 not found") {
		t.Fatalf("show pki certificate fingerprint md5 = status %v, error %q, want certificate md5 not found", resp.Status, resp.Error)
	}

	_, err = command.CanonicalLine("show pki certificate fingerprint md5 dev-1")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("CanonicalLine(fingerprint md5 dev-1) = %v, want an operator refusal", err)
	}
	if !strings.Contains(refusal.Problem(), "md5") {
		t.Errorf("refusal problem = %q, want it to name md5", refusal.Problem())
	}
}

func TestShowPKICertFingerprintNotFound(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("nonexistent"))
	if err != nil {
		t.Fatalf("show pki certificate fingerprint | limit name nonexistent: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error status, got %q", resp.Status)
	}
}

// registerPKICertificatePaths records the certificate forms as the daemon
// dispatcher does when it builds, so command.CanonicalLine knows the command
// each line names. The model the keyword claims are read from (`confirm`, the
// fingerprint algorithm) is linked by fingerprint_yang_test.go.
func registerPKICertificatePaths(t *testing.T) {
	t.Helper()
	for _, path := range []string{
		cmdPKICertificate, cmdPKICertificatePEM, cmdPKICertificateBundlePEM, cmdPKICertificateFingerprint,
	} {
		if err := command.RegisterCommandPath(path); err != nil {
			t.Fatalf("RegisterCommandPath(%q): %v", path, err)
		}
	}
}

// VALIDATES: AC-9 on the four certificate forms: one word after the form,
// after the keywords the model claims (`confirm`, the hash algorithm), is the
// certificate name of the default key and is rewritten into
// `| limit name <name>`.
// PREVENTS: the name typed positionally reaching the handler, or a model
// keyword taken as the name.
func TestShowPKICertDefaultSelectorRewritesTheName(t *testing.T) {
	registerPKICertificatePaths(t)
	for _, tc := range []struct{ input, want string }{
		{"show pki certificate dev-1", "show pki certificate | limit name dev-1"},
		{"show pki certificate pem dev-1", "show pki certificate pem | limit name dev-1"},
		{"show pki certificate fingerprint dev-1", "show pki certificate fingerprint | limit name dev-1"},
		{"show pki certificate fingerprint sha512 dev-1", "show pki certificate fingerprint sha512 | limit name dev-1"},
		{"show pki certificate bundle pem confirm dev-1", "show pki certificate bundle pem confirm | limit name dev-1"},
	} {
		got, err := command.CanonicalLine(tc.input)
		if err != nil {
			t.Fatalf("CanonicalLine(%q): %v", tc.input, err)
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// VALIDATES: AC-9 and AC-10: a word left over after the name (a second word
// after the hash algorithm, or after the detail form's name) is refused by
// the dispatcher, naming the refused word in its problem, with the
// `| limit name` fix, before any handler runs. Replaces
// TestShowPKICertFingerprintRejectsExtraArgument and
// TestShowPKICertRejectsUnexpectedArgument, whose handler refusals named the
// same words.
// PREVENTS: `show pki certificate fingerprint sha512 dev-1 extra` or
// `show pki certificate dev-1 garbage` reading as the answer for dev-1, or a
// refusal that does not say which word it refused.
func TestShowPKICertRefusesALeftoverWord(t *testing.T) {
	registerPKICertificatePaths(t)
	for _, tc := range []struct{ input, refused string }{
		{"show pki certificate fingerprint sha512 dev-1 extra", "extra"},
		{"show pki certificate dev-1 garbage", "garbage"},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("CanonicalLine(%q) = %v, want an operator refusal", tc.input, err)
		}
		if !strings.Contains(refusal.Problem(), tc.refused) {
			t.Errorf("CanonicalLine(%q) problem = %q, want it to name %q", tc.input, refusal.Problem(), tc.refused)
		}
		if !strings.Contains(refusal.Fix(), "| limit name") {
			t.Errorf("CanonicalLine(%q) fix = %q, want the `| limit name` form", tc.input, refusal.Fix())
		}
	}
}

func TestFormatFingerprint(t *testing.T) {
	got := formatFingerprint("aabbccdd")
	if got != "aa:bb:cc:dd" {
		t.Errorf("expected aa:bb:cc:dd, got %q", got)
	}
}

func TestCertCN(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	cn := CertCN("dev-1")
	if cn != "Test Device" {
		t.Errorf("expected 'Test Device', got %q", cn)
	}
	if CertCN("nonexistent") != "" {
		t.Error("expected empty string for nonexistent cert")
	}
}
