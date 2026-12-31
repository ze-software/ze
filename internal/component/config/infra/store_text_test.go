// Design: docs/architecture/appliance/device-config.md -- the check of a pushed file

package infra_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/infra"
)

// VALIDATES: AC-5. An open looking glass whose named certificate has no private key
// cannot present it, so Ze would leave it down and refuse every later commit.
// PREVENTS: that text as the active version. ValidateLGEndpoints asks for the
// certificate only of a looking glass with a login.
func TestReadConfigToStoreRefusesALookingGlassWithoutAKey(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Pushed test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	certificate := base64.StdEncoding.EncodeToString(der)
	glass := "set environment looking-glass enabled true\nset environment looking-glass auth-mode open\n" +
		"set environment looking-glass server main ip 127.0.0.1\nset environment looking-glass server main port 18092\n" +
		"set environment looking-glass server main tls true\n"
	pki := "set pki ca issuer certificate " + certificate + "\nset pki certificate glass certificate " + certificate + "\n"

	_, err = infra.ReadConfigToStore(pki+glass, "", nil)
	require.NoError(t, err, "the same text with no named certificate")
	_, err = infra.ReadConfigToStore(pki+glass+"set environment looking-glass certificate glass\n", "", nil)
	require.ErrorContains(t, err, "private key")
}
