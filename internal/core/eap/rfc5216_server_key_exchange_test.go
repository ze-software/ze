// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- EAP-TLS (RFC 5216)
// RFC: standards/rfc/short/rfc5216.md -- Section 2.1.1: the server's first flight
// Related: rfc5216_flight_content_test.go -- fullTLS12Flights and the flight decoder
//
// VALIDATES: an authenticator whose certificate carries a signature public key sends a
// server_key_exchange in its TLS 1.2 flight. Ze sets no cipher suite, so crypto/tls picks
// the suite and with it whether that message exists.
// PREVENTS: a Go release that falls back to RSA key transport under an RSA certificate,
// where the flight would carry no server_key_exchange and no forward secrecy.

package eap

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// tlsHSServerKeyExchange is the server_key_exchange handshake type (RFC 5246 Section 7.4).
const tlsHSServerKeyExchange byte = 12

// useRSAServerCertificate replaces the authenticator's certificate with one the same CA
// issued for an RSA key whose usage is digitalSignature alone, so it is a signature key.
func useRSAServerCertificate(t *testing.T, pki *eapTLSPKI) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate the RSA key: %v", err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(eapTLSServerSerial),
		Subject:      pkix.Name{CommonName: "eap-tls-server"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, pki.trustedCA, &key.PublicKey, pki.trustedCAKey)
	if err != nil {
		t.Fatalf("create the RSA server certificate: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("encode the RSA key: %v", err)
	}
	pki.serverCertPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	pki.serverKeyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

// TestRFC5216SignatureCertificateBringsAServerKeyExchange reads the server's first flight
// of a full TLS 1.2 handshake under an ECDSA and under an RSA signature certificate.
//
// Method: Ze's authenticator and Ze's peer complete a handshake with the configuration Ze
// builds, capped at TLS 1.2. The flight's handshake messages are listed in order.
//
// RFC requirement: RFC5216-2.1.1-7 positive -- when the server's certificate carries an
// ECDSA or an RSA signature public key, its flight carries a server_key_exchange message
// naming an elliptic curve and a public value, after the certificate message, and the
// handshake completes.
func TestRFC5216SignatureCertificateBringsAServerKeyExchange(t *testing.T) {
	ecdsaPKI, rsaPKI := newEAPTLSPKI(t), newEAPTLSPKI(t)
	useRSAServerCertificate(t, rsaPKI)

	for _, tc := range []struct {
		name  string
		pki   *eapTLSPKI
		suite string
	}{
		{"ECDSA", ecdsaPKI, "TLS_ECDHE_ECDSA_"},
		{"RSA", rsaPKI, "TLS_ECDHE_RSA_"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// fullTLS12Flights fails the test when the handshake does not complete.
			_, server, _, _ := fullTLS12Flights(t, tc.pki)

			certificate := bytes.IndexByte(server.types, tlsHSCertificate)
			exchange := bytes.IndexByte(server.types, tlsHSServerKeyExchange)
			if certificate < 0 || exchange < certificate {
				t.Fatalf("the server flight carries handshake types %v, want a server_key_exchange after its certificate", server.types)
			}
			// ServerECDHParams opens with curve_type named_curve (3), two octets of curve
			// and the length of the public value (RFC 8422 Section 5.4).
			body := server.bodies[tlsHSServerKeyExchange]
			if len(body) < 4 || body[0] != 3 {
				t.Fatalf("the server_key_exchange opens % x, want a named curve", body[:min(len(body), 4)])
			}
			if size := int(body[3]); size == 0 || len(body) <= 4+size {
				t.Errorf("the server_key_exchange holds %d octets for a public value of %d and its signature", len(body), size)
			}
			suite, _ := serverHelloSuite(t, server.bodies[tlsHSServerHello])
			if name := tls.CipherSuiteName(suite); !strings.HasPrefix(name, tc.suite) {
				t.Errorf("the handshake selected %s, want a suite opening %s", name, tc.suite)
			}
		})
	}
}
