// Design: docs/architecture/pki/pki-store.md -- PKI store tests

package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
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

func TestCAPool(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	pool := CAPool()
	if pool == nil {
		t.Fatal("CAPool returned nil")
	}

	cert := GetCertificate("dev-1")
	_, err := cert.Certificate.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		t.Errorf("chain validation failed with CA pool: %v", err)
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

func TestExportPEM(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	certPath, keyPath, caPath, err := ExportPEM("dev-1")
	if err != nil {
		t.Fatalf("ExportPEM: %v", err)
	}
	t.Cleanup(func() {
		if cErr := CleanupPEM("dev-1"); cErr != nil {
			t.Logf("CleanupPEM: %v", cErr)
		}
	})

	if _, sErr := os.Stat(certPath); sErr != nil {
		t.Errorf("cert file not created: %v", sErr)
	}
	if _, sErr := os.Stat(keyPath); sErr != nil {
		t.Errorf("key file not created: %v", sErr)
	}

	keyInfo, sErr := os.Stat(keyPath)
	if sErr == nil && keyInfo.Mode().Perm() != 0o600 {
		t.Errorf("key file permissions: want 0600, got %o", keyInfo.Mode().Perm())
	}

	if caPath != "" {
		if _, sErr := os.Stat(caPath); sErr != nil {
			t.Errorf("ca file not created: %v", sErr)
		}
	}

	certData, rErr := os.ReadFile(certPath)
	if rErr != nil {
		t.Fatalf("read cert: %v", rErr)
	}
	if !strings.Contains(string(certData), "BEGIN CERTIFICATE") {
		t.Error("cert file missing PEM header")
	}
}

func TestExportPEMNotFound(t *testing.T) {
	if err := Load(nil); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := ExportPEM("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent cert")
	}
}

func TestExportPEMCleanup(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	certPath, _, _, err := ExportPEM("dev-1")
	if err != nil {
		t.Fatalf("ExportPEM: %v", err)
	}

	if cErr := CleanupPEM("dev-1"); cErr != nil {
		t.Fatalf("CleanupPEM: %v", cErr)
	}

	if _, sErr := os.Stat(certPath); sErr == nil {
		t.Error("cert file should be removed after cleanup")
	}

	caFiles, _ := filepath.Glob(filepath.Join(exportDir, "ca-*.pem"))
	if len(caFiles) > 0 {
		t.Errorf("CA files should be removed after cleanup, found: %v", caFiles)
	}
}

func TestIntermediatePool(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}
	pool := IntermediatePool()
	if pool == nil {
		t.Fatal("IntermediatePool returned nil")
	}
}

func TestExportPEMWithIntermediate(t *testing.T) {
	caKey, caDER := testCACertDER(t)
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(10),
		Subject:               pkix.Name{CommonName: "Intermediate CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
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
		SerialNumber: big.NewInt(20),
		Subject:      pkix.Name{CommonName: "Device With Intermediate"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	devDER, err := x509.CreateCertificate(rand.Reader, devTmpl, interCert, &devKey.PublicKey, interKey)
	if err != nil {
		t.Fatal(err)
	}
	devCert, err := x509.ParseCertificate(devDER)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &PKIConfig{
		CACerts: map[string]*CACertEntry{
			"test-ca": {Name: "test-ca", Certificate: caCert, Raw: caDER},
		},
		Certificates: map[string]*CertificateEntry{
			"dev-inter": {
				Name:             "dev-inter",
				Certificate:      devCert,
				Raw:              devDER,
				PrivateKey:       devKey,
				Intermediates:    []*x509.Certificate{interCert},
				RawIntermediates: [][]byte{interDER},
			},
		},
	}

	if lErr := Load(cfg); lErr != nil {
		t.Fatalf("Load: %v", lErr)
	}

	certPath, _, _, eErr := ExportPEM("dev-inter")
	if eErr != nil {
		t.Fatalf("ExportPEM: %v", eErr)
	}
	t.Cleanup(func() {
		if cErr := CleanupPEM("dev-inter"); cErr != nil {
			t.Logf("CleanupPEM: %v", cErr)
		}
	})

	certData, rErr := os.ReadFile(certPath)
	if rErr != nil {
		t.Fatalf("read cert: %v", rErr)
	}
	count := strings.Count(string(certData), "BEGIN CERTIFICATE")
	if count != 2 {
		t.Errorf("expected 2 PEM blocks (cert + intermediate), got %d", count)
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

	resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("dev-1", "sha512"))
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

func TestShowPKICertFingerprintBadAlgo(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("dev-1", "md5"))
	if err != nil {
		t.Fatalf("show pki certificate fingerprint md5 | limit name dev-1: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error for md5, got %q", resp.Status)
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

// VALIDATES: the fingerprint form takes one algorithm word and refuses a second
// token. The model states a choice group there, which the dispatcher passes
// through unchecked, so the handler is the only guard on it.
func TestShowPKICertFingerprintRejectsExtraArgument(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificateFingerprint(nil, limitCertNameArgs("dev-1", "sha512", "extra"))
	if err != nil {
		t.Fatalf("show pki certificate fingerprint sha512 extra | limit name dev-1: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error for a second algorithm token, got %q", resp.Status)
	}
	if !strings.Contains(resp.Error, `"extra"`) {
		t.Errorf("expected the refused token in the answer, got %q", resp.Error)
	}
}

func TestShowPKICertRejectsUnexpectedArgument(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	resp, err := handleShowPKICertificate(nil, limitCertNameArgs("dev-1", "garbage"))
	if err != nil {
		t.Fatalf("show pki certificate garbage | limit name dev-1: %v", err)
	}
	if resp.Status != "error" {
		t.Errorf("expected error for an unexpected argument, got %q", resp.Status)
	}
	if !strings.Contains(resp.Error, `"garbage"`) {
		t.Errorf("expected the refused token in the answer, got %q", resp.Error)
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
