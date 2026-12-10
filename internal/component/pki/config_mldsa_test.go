package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

func mintMLDSACACert(t *testing.T) (caPEM []byte, caCert *x509.Certificate, caPriv *mldsa.PrivateKey) {
	t.Helper()

	caPriv, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatalf("mldsa.GenerateKey(CA): %v", err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Ze ML-DSA Test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, caPriv.PublicKey(), caPriv)
	if err != nil {
		t.Fatalf("x509.CreateCertificate(CA): %v", err)
	}
	caCert, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("x509.ParseCertificate(CA): %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: der}), caCert, caPriv
}

func mintMLDSALeafCert(t *testing.T, params mldsa.Parameters, serial int64, cn string, caCert *x509.Certificate, caPriv *mldsa.PrivateKey) (certPEM, keyPEM []byte, cert *x509.Certificate, priv *mldsa.PrivateKey) {
	t.Helper()

	priv, err := mldsa.GenerateKey(params)
	if err != nil {
		t.Fatalf("mldsa.GenerateKey(%s): %v", params, err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, priv.PublicKey(), caPriv)
	if err != nil {
		t.Fatalf("x509.CreateCertificate(%s): %v", params, err)
	}
	cert, err = x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatalf("x509.ParseCertificate(%s): %v", params, err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("x509.MarshalPKCS8PrivateKey(%s): %v", params, err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: certDER})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER})
	return certPEM, keyPEM, cert, priv
}

// TestPKIAcceptsMLDSACertificatesAndShowOutput proves that the PKI store loads
// ML-DSA-44, ML-DSA-65, and ML-DSA-87 certificates and private keys, verifies
// matching keys, refuses mismatched keys (same parameter set, different
// parameter set, and ECDSA), serves TLS material via ServerTLSMaterialFrom,
// and reports exact ML-DSA parameter names and key sizes in show pki output.
//
// VALIDATES: ML-DSA-44/65/87 support in PKI config parsing, key matching,
// TLS serving material, and show pki reporting.
// PREVENTS: errPKIKeyUnsupported on ML-DSA keys, missing mismatch rejection,
// or unknown/zero key-algorithm/key-size in show pki.
func TestPKIAcceptsMLDSACertificatesAndShowOutput(t *testing.T) {
	cases := []struct {
		name     string
		params   mldsa.Parameters
		wantAlgo string
		wantBits int
	}{
		{name: "mldsa44", params: mldsa.MLDSA44(), wantAlgo: "ML-DSA-44", wantBits: mldsa.MLDSA44().PublicKeySize() * 8},
		{name: "mldsa65", params: mldsa.MLDSA65(), wantAlgo: "ML-DSA-65", wantBits: mldsa.MLDSA65().PublicKeySize() * 8},
		{name: "mldsa87", params: mldsa.MLDSA87(), wantAlgo: "ML-DSA-87", wantBits: mldsa.MLDSA87().PublicKeySize() * 8},
	}

	ecKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherMLDSA87, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}

	caPEM, caCert, caPriv := mintMLDSACACert(t)

	tree := config.NewTree()
	pkiContainer := tree.GetOrCreateContainer("pki")
	caEntry := config.NewTree()
	caEntry.Set("certificate", string(caPEM))
	pkiContainer.AddListEntry("ca", "mldsa-ca", caEntry)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			certPEM, keyPEM, cert, priv := mintMLDSALeafCert(t, tc.params, int64(i+2), tc.name+".ze.test", caCert, caPriv)

			if err := verifyKeyMatchesCert(priv, cert); err != nil {
				t.Fatalf("verifyKeyMatchesCert(matching %s): %v", tc.wantAlgo, err)
			}

			// Mismatched same-parameter-set key must fail.
			otherSame, err := mldsa.GenerateKey(tc.params)
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyKeyMatchesCert(otherSame, cert); !errors.Is(err, errPKIKeyMismatch) {
				t.Fatalf("same-param mismatch err = %v, want %v", err, errPKIKeyMismatch)
			}

			// Mismatched different-parameter-set ML-DSA key must fail.
			if err := verifyKeyMatchesCert(otherMLDSA87, cert); !errors.Is(err, errPKIKeyMismatch) {
				t.Fatalf("cross-param mismatch err = %v, want %v", err, errPKIKeyMismatch)
			}

			// Mismatched classical ECDSA key must fail.
			if err := verifyKeyMatchesCert(ecKey, cert); !errors.Is(err, errPKIKeyMismatch) {
				t.Fatalf("ecdsa mismatch err = %v, want %v", err, errPKIKeyMismatch)
			}

			if got := keyAlgorithmName(cert); got != tc.wantAlgo {
				t.Errorf("keyAlgorithmName = %q, want %q", got, tc.wantAlgo)
			}
			if got := keySize(cert); got != tc.wantBits {
				t.Errorf("keySize = %d, want %d", got, tc.wantBits)
			}

			// Wire into a config tree and parse through ParseConfig.
			entryTree := config.NewTree()
			entryTree.Set("certificate", string(certPEM))
			entryTree.GetOrCreateContainer("private").Set("key", string(keyPEM))
			pkiContainer.AddListEntry("certificate", tc.name, entryTree)

			// Config with mismatched key must be refused by ParseConfig.
			badTree := config.NewTree()
			badEntry := config.NewTree()
			badEntry.Set("certificate", string(certPEM))
			otherDER, err := x509.MarshalPKCS8PrivateKey(otherSame)
			if err != nil {
				t.Fatal(err)
			}
			badEntry.GetOrCreateContainer("private").Set("key", string(pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: otherDER})))
			badTree.GetOrCreateContainer("pki").AddListEntry("certificate", tc.name, badEntry)
			if _, err := ParseConfig(badTree); !errors.Is(err, errPKIKeyMismatch) {
				t.Fatalf("ParseConfig(mismatched %s key) err = %v, want %v", tc.wantAlgo, err, errPKIKeyMismatch)
			}
		})
	}

	parsed, err := ParseConfig(tree)
	if err != nil {
		t.Fatalf("ParseConfig(all ML-DSA certs): %v", err)
	}

	for _, tc := range cases {
		if _, _, err := ServerTLSMaterialFrom(parsed, tc.name); err != nil {
			t.Fatalf("ServerTLSMaterialFrom(%s): %v", tc.name, err)
		}
	}

	// Install into live store and verify `show pki certificates` and `show pki certificate | limit name <n>`.
	prev := current.Load()
	t.Cleanup(func() { current.Store(prev) })
	if err := Load(parsed); err != nil {
		t.Fatalf("Load(ML-DSA config): %v", err)
	}

	listResp, err := handleShowPKICertificates(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleShowPKICertificates: %v", err)
	}
	if listResp.Status != plugin.StatusDone {
		t.Fatalf("show pki certificates status = %v, error = %q", listResp.Status, listResp.Error)
	}
	listData, ok := listResp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("show pki certificates payload = %T, want plugin.Map", listResp.Data)
	}
	summaries, ok := listData["certificates"].([]certSummary)
	if !ok {
		t.Fatalf("certificates field = %T, want []certSummary", listData["certificates"])
	}
	byName := make(map[string]certSummary, len(summaries))
	for _, s := range summaries {
		byName[s.Name] = s
	}

	for _, tc := range cases {
		summary, found := byName[tc.name]
		if !found {
			t.Fatalf("show pki certificates missing %q", tc.name)
		}
		if summary.KeyAlgo != tc.wantAlgo {
			t.Errorf("summary[%s].KeyAlgo = %q, want %q", tc.name, summary.KeyAlgo, tc.wantAlgo)
		}

		detailResp, err := handleShowPKICertificate(nil, limitCertNameArgs(tc.name))
		if err != nil {
			t.Fatalf("handleShowPKICertificate(%s): %v", tc.name, err)
		}
		if detailResp.Status != plugin.StatusDone {
			t.Fatalf("show pki certificate %s status = %v, error = %q", tc.name, detailResp.Status, detailResp.Error)
		}
		detail, ok := detailResp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("detail payload = %T, want plugin.Map", detailResp.Data)
		}
		if got := detail["key-algorithm"]; got != tc.wantAlgo {
			t.Errorf("detail[%s] key-algorithm = %v, want %q", tc.name, got, tc.wantAlgo)
		}
		if got := detail["key-size"]; got != tc.wantBits {
			t.Errorf("detail[%s] key-size = %v, want %d", tc.name, got, tc.wantBits)
		}
	}
}
