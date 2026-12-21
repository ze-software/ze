// Design: docs/architecture/pki/pki-store.md -- the connections that apply the path rules
// Related: connection.go -- Enforce and EnforceDefaultTransport
//
// VALIDATES: a client configuration given to Enforce, and the default HTTP transport with
// every clone of it, refuse a server whose CA may not sign certificates, on a full handshake
// and on a resumed one; a check the caller set still runs, with the chains that passed.
// PREVENTS: a chain accepted because the session was resumed, a caller's own check lost, and
// a connection accepted because it has no verified chain at all.
//
// It is an external test package because certpathtest is what the clients' own tests use.

package certpath_test

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestEnforceRefusesANonConformingServer(t *testing.T) {
	certpathtest.RequireConfigEnforces(t, "server.example.net", func(_ *testing.T, chain *certpathtest.Chain) *tls.Config {
		return certpath.Enforce(&tls.Config{
			MinVersion: tls.VersionTLS12, RootCAs: chain.Roots(), ServerName: chain.Host,
		})
	})
}

// TestEnforceRefusesAResumedSession stores a session with a configuration that
// has no path check, then resumes it with one that has. crypto/tls asks for no
// certificate on the second connection, so only the stored chain can be judged.
func TestEnforceRefusesAResumedSession(t *testing.T) {
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		t.Run(tls.VersionName(version), func(t *testing.T) {
			chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageNoBit)
			server := chain.Serve(t, version)
			unchecked := &tls.Config{
				MinVersion: version, RootCAs: chain.Roots(),
				ClientSessionCache: tls.NewLRUClientSessionCache(1),
			}
			if err := getWith(t, unchecked.Clone(), server.URL); err != nil {
				t.Fatalf("store the session: %v", err)
			}

			checked := certpath.Enforce(unchecked.Clone())
			verify := checked.VerifyConnection
			resumed := false
			checked.VerifyConnection = func(state tls.ConnectionState) error {
				resumed = state.DidResume
				return verify(state)
			}
			certpathtest.RequireRefusal(t, getWith(t, checked, server.URL))
			if !resumed {
				t.Error("the second connection did a full handshake, so the resumed session was not judged")
			}
			if got := server.Requests(); got != 1 {
				t.Errorf("the server received %d requests, want only the one that stored the session", got)
			}
		})
	}
}

// getWith requests url over a connection of its own.
func getWith(t *testing.T, config *tls.Config, url string) error {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: config}}
	defer client.CloseIdleConnections()
	return certpathtest.Get(t, client, url)
}

func TestEnforceKeepsTheCallersCheck(t *testing.T) {
	sound := certpathtest.NewChain(t, "server.example.net", certpathtest.KeyUsageCertSign)
	faulty := certpathtest.NewChain(t, "server.example.net", certpathtest.KeyUsageNoBit)
	path := func(c *certpathtest.Chain) []*x509.Certificate {
		return []*x509.Certificate{c.Leaf, c.Intermediate, c.Root}
	}

	var seen [][]*x509.Certificate
	calls := 0
	config := certpath.Enforce(&tls.Config{
		MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			calls++
			seen = state.VerifiedChains
			return nil
		},
	})

	err := config.VerifyConnection(tls.ConnectionState{
		VerifiedChains: [][]*x509.Certificate{path(faulty), path(sound)},
	})
	if err != nil {
		t.Fatalf("one sound chain is enough, got: %v", err)
	}
	if calls != 1 {
		t.Fatalf("the caller's check ran %d times, want 1", calls)
	}
	if len(seen) != 1 {
		t.Fatalf("the caller's check saw %d chains, want the sound one alone", len(seen))
	}
	if !seen[0][1].Equal(sound.Intermediate) {
		t.Error("the caller's check saw the refused chain")
	}

	err = config.VerifyConnection(tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{path(faulty)}})
	certpathtest.RequireRefusal(t, err)
	if calls != 1 {
		t.Error("the caller's check ran for a chain that was refused")
	}
}

// useDefaultTransport puts a private copy of the default transport in place for
// one test, trusting roots, so that EnforceDefaultTransport changes that copy and
// not the one the other tests of this process share.
func useDefaultTransport(t *testing.T, roots *x509.CertPool) {
	t.Helper()
	original := http.DefaultTransport
	standard, ok := original.(*http.Transport)
	if !ok {
		t.Fatalf("http.DefaultTransport is a %T", original)
	}
	private := standard.Clone()
	private.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	http.DefaultTransport = private
	t.Cleanup(func() {
		private.CloseIdleConnections()
		http.DefaultTransport = original
	})
}

// cloneOfDefault answers a clone of the default transport.
func cloneOfDefault(t *testing.T) *http.Transport {
	t.Helper()
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatalf("http.DefaultTransport is a %T", http.DefaultTransport)
	}
	return transport.Clone()
}

func TestEnforceDefaultTransport(t *testing.T) {
	t.Run("client with no transport", func(t *testing.T) {
		certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
			useDefaultTransport(t, chain.Roots())
			certpath.EnforceDefaultTransport()
			return &http.Client{}
		})
	})
	t.Run("clone", func(t *testing.T) {
		certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
			useDefaultTransport(t, chain.Roots())
			certpath.EnforceDefaultTransport()
			return &http.Client{Transport: cloneOfDefault(t)}
		})
	})
}

// TestEnforcedCloneWithoutVerification pins what Enforce tells a caller that
// turns verification off. The check cannot see that it was turned off, so a clone
// that keeps it refuses every server, and one with a configuration of its own
// does not.
func TestEnforcedCloneWithoutVerification(t *testing.T) {
	chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign)
	server := chain.Serve(t, 0)
	useDefaultTransport(t, chain.Roots())
	certpath.EnforceDefaultTransport()

	inherited := cloneOfDefault(t)
	inherited.TLSClientConfig.InsecureSkipVerify = true
	if err := certpathtest.Get(t, &http.Client{Transport: inherited}, server.URL); err == nil {
		t.Error("a connection with no verified chain passed the check")
	}

	replaced := cloneOfDefault(t)
	replaced.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the case is a client that verifies nothing
	defer replaced.CloseIdleConnections()
	if err := certpathtest.Get(t, &http.Client{Transport: replaced}, server.URL); err != nil {
		t.Errorf("a clone with a configuration of its own was refused: %v", err)
	}
}
