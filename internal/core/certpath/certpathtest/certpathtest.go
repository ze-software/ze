// Design: docs/architecture/pki/pki-store.md -- the connections that apply the path rules
// Related: ../connection.go -- Enforce, whose use at each client these helpers prove

// Package certpathtest gives a test of a TLS client a server whose certificate
// chain crypto/x509 accepts and the certification path rules of Ze refuse.
//
// It is for tests only, and nothing in a shipped program imports it.
package certpathtest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// LoopbackHost is the host a client dials when it takes the name to verify from
// the address.
const LoopbackHost = "127.0.0.1"

// dialTimeout bounds one connection to the loopback server.
const dialTimeout = 10 * time.Second

// IntermediateKeyUsage selects the key usage of the CA that signs the leaf.
type IntermediateKeyUsage uint8

const (
	// KeyUsageUnspecified is the zero value and builds no chain.
	KeyUsageUnspecified IntermediateKeyUsage = iota
	// KeyUsageCertSign sets keyCertSign, as a CA certificate must.
	KeyUsageCertSign
	// KeyUsageNoBit has a key usage extension that sets no bit. crypto/x509
	// reads it as an absent extension and accepts the CA. RFC 5280 Section
	// 4.2.1.3 does not.
	KeyUsageNoBit
)

// Chain is a server certificate, the intermediate CA that signed it and the root.
type Chain struct {
	Host         string
	Root         *x509.Certificate
	Intermediate *x509.Certificate
	Leaf         *x509.Certificate
	leafKey      *ecdsa.PrivateKey
}

// NewChain issues a chain whose leaf is a server certificate for host, a DNS
// name or an IP address.
func NewChain(t testing.TB, host string, usage IntermediateKeyUsage) *Chain {
	t.Helper()
	intermediate := authority(2, "certpathtest intermediate")
	switch usage {
	case KeyUsageCertSign:
	case KeyUsageNoBit:
		intermediate.KeyUsage = 0
		intermediate.ExtraExtensions = []pkix.Extension{{
			Id:       asn1.ObjectIdentifier{2, 5, 29, 15},
			Critical: true,
			Value:    []byte{0x03, 0x01, 0x00}, // a BIT STRING of no bits
		}}
	case KeyUsageUnspecified:
		t.Fatal("certpathtest: NewChain needs the key usage of the intermediate CA")
	default: // a value this package does not name
		t.Fatalf("certpathtest: unknown intermediate key usage %d", usage)
	}

	leaf := template(3, host)
	leaf.KeyUsage = x509.KeyUsageDigitalSignature
	leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	if address := net.ParseIP(host); address == nil {
		leaf.DNSNames = []string{host}
	} else {
		leaf.IPAddresses = []net.IP{address}
	}

	chain := &Chain{Host: host}
	rootTemplate := authority(1, "certpathtest root")
	rootKey := newKey(t)
	chain.Root = issue(t, rootTemplate, rootTemplate, rootKey, rootKey)
	intermediateKey := newKey(t)
	chain.Intermediate = issue(t, intermediate, chain.Root, intermediateKey, rootKey)
	chain.leafKey = newKey(t)
	chain.Leaf = issue(t, leaf, chain.Intermediate, chain.leafKey, intermediateKey)
	return chain
}

// Roots is a pool that trusts the root of the chain and nothing else.
func (c *Chain) Roots() *x509.CertPool {
	roots := x509.NewCertPool()
	roots.AddCert(c.Root)
	return roots
}

// RootPEM is the root of the chain as an operator would paste it.
func (c *Chain) RootPEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Root.Raw})
}

// Server answers HTTPS on a loopback address with the certificate of a Chain.
type Server struct {
	// Address is the host and port it listens on.
	Address string
	// URL is the address as an https URL.
	URL string

	requests atomic.Int64
}

// Requests counts the requests that reached the handler. A client that refused
// the certificate sent none.
func (s *Server) Requests() int64 { return s.requests.Load() }

// Serve starts a server that presents the leaf, the intermediate and the root,
// and stops it when the test ends. version is the one TLS version it speaks, or 0
// for the choice of crypto/tls.
func (c *Chain) Serve(t testing.TB, version uint16) *Server {
	t.Helper()
	server := &Server{}
	listener := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		server.requests.Add(1)
		if _, err := io.WriteString(w, "ok"); err != nil {
			t.Errorf("certpathtest: write the answer: %v", err)
		}
	}))
	listener.TLS = &tls.Config{
		MinVersion: max(version, tls.VersionTLS12),
		MaxVersion: version,
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{c.Leaf.Raw, c.Intermediate.Raw, c.Root.Raw},
			PrivateKey:  c.leafKey,
			Leaf:        c.Leaf,
		}},
	}
	// A refused handshake is what the tests ask for, so its log line is noise.
	listener.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	listener.StartTLS()
	t.Cleanup(listener.Close)
	server.Address = listener.Listener.Addr().String()
	server.URL = listener.URL
	return server
}

// RequireConfigEnforces proves that the client configuration build answers
// applies the path rules: it completes a handshake with a server whose chain is
// sound, and refuses one whose intermediate CA may not sign certificates.
//
// build receives the chain it must trust, and makes the configuration the way
// the program does. host is the name the client verifies: the one its
// configuration sets, or LoopbackHost when it takes it from the address.
func RequireConfigEnforces(t *testing.T, host string, build func(t *testing.T, chain *Chain) *tls.Config) {
	t.Helper()
	requireEnforced(t, host, func(t *testing.T, chain *Chain, server *Server) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
		defer cancel()
		conn, err := (&tls.Dialer{Config: build(t, chain)}).DialContext(ctx, "tcp", server.Address)
		if err != nil {
			return err
		}
		return conn.Close()
	})
}

// RequireClientEnforces is RequireConfigEnforces for an HTTP client. It also
// proves that a refused server received no request.
func RequireClientEnforces(t *testing.T, build func(t *testing.T, chain *Chain) *http.Client) {
	t.Helper()
	requireEnforced(t, LoopbackHost, func(t *testing.T, chain *Chain, server *Server) error {
		t.Helper()
		client := build(t, chain)
		defer client.CloseIdleConnections()
		err := Get(t, client, server.URL)
		want := int64(1)
		if err != nil {
			want = 0
		}
		if got := server.Requests(); got != want {
			t.Errorf("the server received %d requests, want %d (client error: %v)", got, want, err)
		}
		return err
	})
}

// Get requests url and reads the whole answer, which is what lets a TLS 1.3
// client store the session ticket that follows the handshake.
func Get(t testing.TB, client *http.Client, url string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("certpathtest: request %s: %v", url, err)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Errorf("certpathtest: read the answer: %v", err)
	}
	return response.Body.Close()
}

// RequireRefusal proves that err is the refusal of a CA whose key usage sets no
// bit, and not a fault of the network or of the test.
func RequireRefusal(t testing.TB, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("the client accepted a chain whose intermediate CA may not sign certificates")
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); !ok {
		t.Fatalf("error = %v (%T), want a certificate verification failure", err, err)
	}
	if !strings.Contains(err.Error(), "keyCertSign") {
		t.Fatalf("error = %v, want the refusal to name keyCertSign", err)
	}
}

func requireEnforced(t *testing.T, host string, connect func(t *testing.T, chain *Chain, server *Server) error) {
	t.Helper()
	t.Run("sound chain", func(t *testing.T) {
		chain := NewChain(t, host, KeyUsageCertSign)
		if err := connect(t, chain, chain.Serve(t, 0)); err != nil {
			t.Fatalf("the client refused a sound chain: %v", err)
		}
	})
	t.Run("intermediate CA may not sign", func(t *testing.T) {
		chain := NewChain(t, host, KeyUsageNoBit)
		requireVerifies(t, chain)
		RequireRefusal(t, connect(t, chain, chain.Serve(t, 0)))
	})
}

// requireVerifies proves that crypto/x509 accepts the chain, so that a refusal
// can only come from the path rules.
func requireVerifies(t testing.TB, chain *Chain) {
	t.Helper()
	intermediates := x509.NewCertPool()
	intermediates.AddCert(chain.Intermediate)
	if _, err := chain.Leaf.Verify(x509.VerifyOptions{
		Roots: chain.Roots(), Intermediates: intermediates, DNSName: chain.Host,
	}); err != nil {
		t.Fatalf("crypto/x509 refuses the chain by itself, so this test would prove nothing: %v", err)
	}
}

func template(serial int64, name string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
}

func authority(serial int64, name string) *x509.Certificate {
	ca := template(serial, name)
	ca.IsCA = true
	ca.BasicConstraintsValid = true
	ca.KeyUsage = x509.KeyUsageCertSign
	return ca
}

func newKey(t testing.TB) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("certpathtest: generate a key: %v", err)
	}
	return key
}

func issue(t testing.TB, cert, parent *x509.Certificate, key, signer *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, cert, parent, &key.PublicKey, signer)
	if err != nil {
		t.Fatalf("certpathtest: issue %s: %v", cert.Subject.CommonName, err)
	}
	issued, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("certpathtest: parse %s: %v", cert.Subject.CommonName, err)
	}
	return issued
}
