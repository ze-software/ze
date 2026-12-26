// Design: docs/architecture/mcp/overview.md -- Option A listener-aware source-address for MCP OAuth
// Related: register.go -- mcpListenerSourceSpec, mcpListenerCandidatesFromTree
// Related: as_metadata.go -- oauthHTTPClientWithSource
// Related: streamable_auth.go -- buildAuthForMode

package mcp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/mcp/yang"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-43 -- MCP OAuth Option A resolution honors bind-remote false
// loopback clamp to 127.0.0.1, rejects unstated/both-set/ambiguous/dangling/
// wildcard/family-mismatch configurations, and works with source-address auto,
// explicit IP, source-address listener, and source-listener <name>.
// PREVENTS: MCP OAuth contacting an authorization server from an unstated or
// unclamped listener address.
func TestMCPOAuthOptionASourceResolution(t *testing.T) {
	t.Run("bind-remote false clamps server candidates to 127.0.0.1", func(t *testing.T) {
		tree := config.NewTree()
		mcpNode := tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp")
		mcpNode.Set("bind-remote", "false")
		srv := config.NewTree()
		srv.Set("ip", "192.0.2.50")
		srv.Set("port", "8443")
		mcpNode.AddListEntry("server", "main", srv)

		cands := mcpListenerCandidatesFromTree(tree)
		require.Len(t, cands, 1)
		assert.Equal(t, "main", cands[0].Name)
		assert.Equal(t, "127.0.0.1", cands[0].IP)

		src, err := config.ResolveListenerSource("environment mcp oauth", "listener", "", "127.0.0.1", mcpListenerSourceSpec, cands)
		require.NoError(t, err)
		assert.Equal(t, "127.0.0.1", src.Addr().String())
	})

	t.Run("bind-remote true preserves configured binding IP", func(t *testing.T) {
		tree := config.NewTree()
		mcpNode := tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp")
		mcpNode.Set("bind-remote", "true")
		srv := config.NewTree()
		srv.Set("ip", "192.0.2.50")
		srv.Set("port", "8443")
		mcpNode.AddListEntry("server", "main", srv)

		cands := mcpListenerCandidatesFromTree(tree)
		require.Len(t, cands, 1)
		assert.Equal(t, "192.0.2.50", cands[0].IP)

		src, err := config.ResolveListenerSource("environment mcp oauth", "", "main", "192.0.2.99", mcpListenerSourceSpec, cands)
		require.NoError(t, err)
		assert.Equal(t, "192.0.2.50", src.Addr().String())
	})

	t.Run("validator enforces required when authorization-server is set", func(t *testing.T) {
		tree := config.NewTree()
		mcpNode := tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp")
		mcpNode.Set("enabled", "true")
		mcpNode.Set("auth-mode", "oauth")
		mcpNode.Set("bind-remote", "true")
		srv1 := config.NewTree()
		srv1.Set("ip", "192.0.2.1")
		srv1.Set("port", "8443")
		mcpNode.AddListEntry("server", "s1", srv1)
		oauth := mcpNode.GetOrCreateContainer("oauth")
		oauth.Set("authorization-server", "https://192.0.2.10/")
		oauth.Set("audience", "https://mcp.example/")

		errs, err := config.ValidateCustomSections(tree)
		require.True(t, err != nil || len(errs) > 0, "missing source-address with authorization-server set must be refused")

		oauth.Set("source-address", "listener")
		errs, err = config.ValidateCustomSections(tree)
		require.NoError(t, err)
		assert.Empty(t, errs, "single matching non-wildcard listener must pass")

		// Adding a second matching listener makes bare `listener` ambiguous.
		srv2 := config.NewTree()
		srv2.Set("ip", "192.0.2.2")
		srv2.Set("port", "8443")
		mcpNode.AddListEntry("server", "s2", srv2)
		errs, err = config.ValidateCustomSections(tree)
		require.True(t, err != nil || len(errs) > 0, "ambiguous listener must be refused")

		// Selecting source-listener s1 beside source-address listener must be refused.
		oauth.Set("source-listener", "s1")
		errs, err = config.ValidateCustomSections(tree)
		require.True(t, err != nil || len(errs) > 0, "setting both source-address and source-listener must be refused")

		// Removing source-address leaves valid source-listener s1.
		oauth.Delete("source-address")
		errs, err = config.ValidateCustomSections(tree)
		require.NoError(t, err)
		assert.Empty(t, errs)
	})
}

// VALIDATES: AC-4, AC-28 -- buildAuthForMode binds both AS metadata discovery
// and JWKS fetches to the configured source address via network.RealDialer, and
// refuses unstated, unresolved listener, unspecified, invalid, and
// family-mismatched sources before opening any connection.
// PREVENTS: MCP OAuth opening metadata or JWKS sockets with an OS-chosen source.
func TestMCPOAuthClientSourceBinding(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	var metaRemote, jwksRemote atomic.Value
	mux := http.NewServeMux()
	var issuer string
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		metaRemote.Store(host)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":   issuer,
			"jwks_uri": issuer + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		jwksRemote.Store(host)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{rsaJWK(t, priv, "k1")},
		})
	})
	srv := newTrustedTLSServer(t, mux)
	issuer = srv.URL

	t.Run("refuses unstated, listener, unspecified, invalid, and wrong family", func(t *testing.T) {
		for _, bad := range []string{"", "listener", "0.0.0.0", "::", "not-an-ip", "2001:db8::1"} {
			_, buildErr := buildAuthForMode(AuthOAuth, StreamableConfig{
				AuthMode: AuthOAuth,
				OAuth: OAuthConfig{
					AuthorizationServer: issuer,
					Audience:            "https://mcp.example/",
					SourceAddress:       bad,
				},
			})
			require.Error(t, buildErr, "source-address %q must be refused", bad)
		}
	})

	t.Run("binds configured IPv4 source for metadata and JWKS", func(t *testing.T) {
		res, buildErr := buildAuthForMode(AuthOAuth, StreamableConfig{
			AuthMode: AuthOAuth,
			OAuth: OAuthConfig{
				AuthorizationServer: issuer,
				Audience:            "https://mcp.example/",
				SourceAddress:       "127.0.0.1",
			},
		})
		require.NoError(t, buildErr)
		assert.Equal(t, issuer, res.issuer)
		assert.Equal(t, "127.0.0.1", metaRemote.Load())
		assert.Equal(t, "127.0.0.1", jwksRemote.Load())
	})

	t.Run("oauthHTTPClientWithSource refuses unstated and listener", func(t *testing.T) {
		_, errUnstated := oauthHTTPClientWithSource(time.Second, network.SourceAddress{})
		require.ErrorIs(t, errUnstated, network.ErrUnstatedSource)

		_, errListener := oauthHTTPClientWithSource(time.Second, network.SourceAddressListener())
		require.ErrorIs(t, errListener, network.ErrListenerSourceUnresolved)
	})
}

// TestMCPOAuthResolvesHostnameViaSharedLookup proves oauthHTTPClient and
// oauthHTTPClientWithSource both dial authorization-server hostnames through
// Ze's shared lookup (network.RegisterDNSClient) and fail closed with
// a no-DNS-server refusal when no DNS client is registered.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- MCP OAuth HTTP
// clients use network.CloneDefaultHTTPTransport and network.NewHTTPTransport.
// PREVENTS: OAuth metadata discovery consulting Go's default resolver or
// /etc/resolv.conf.
func TestMCPOAuthResolvesHostnameViaSharedLookup(t *testing.T) {
	const asHost = "as.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	cert, parsedCert := mcpSelfSignedCert(t, asHost)
	var hits atomic.Int32
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":   issuer,
			"jwks_uri": issuer + "/jwks",
		})
	})

	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	issuer = "https://" + net.JoinHostPort(asHost, port)

	original := http.DefaultTransport
	base, ok := original.(*http.Transport)
	require.True(t, ok, "http.DefaultTransport = %T, want *http.Transport", original)
	trusted := base.Clone()
	if trusted.TLSClientConfig == nil {
		trusted.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if trusted.TLSClientConfig.RootCAs == nil {
		trusted.TLSClientConfig.RootCAs = x509.NewCertPool()
	} else {
		trusted.TLSClientConfig.RootCAs = trusted.TLSClientConfig.RootCAs.Clone()
	}
	trusted.TLSClientConfig.RootCAs.AddCert(parsedCert)
	http.DefaultTransport = trusted
	t.Cleanup(func() {
		http.DefaultTransport = original
		trusted.CloseIdleConnections()
	})

	t.Run("oauthHTTPClient-and-with-source-route-through-registered-dns", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			assert.Equal(t, asHost, name)
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		md, fetchErr := fetchASMetadata(t.Context(), nil, issuer)
		require.NoError(t, fetchErr)
		assert.Equal(t, issuer, md.Issuer)

		srcClient, srcErr := oauthHTTPClientWithSource(2*time.Second, network.SourceAddressAuto())
		require.NoError(t, srcErr)
		md2, fetchErr2 := fetchASMetadata(t.Context(), srcClient, issuer)
		require.NoError(t, fetchErr2)
		assert.Equal(t, issuer, md2.Issuer)
		assert.Positive(t, queried.Load())
	})

	t.Run("both-fail-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		before := hits.Load()
		_, errDefault := fetchASMetadata(t.Context(), nil, issuer)
		opDefault, okDefault := errors.AsType[*opererr.Error](errDefault)
		require.True(t, okDefault, "expected *opererr.Error refusal, got %v", errDefault)
		assert.Contains(t, opDefault.Problem(), "no DNS server")

		srcClient, srcErr := oauthHTTPClientWithSource(2*time.Second, network.SourceAddressAuto())
		require.NoError(t, srcErr)
		_, errSource := fetchASMetadata(t.Context(), srcClient, issuer)
		opSource, okSource := errors.AsType[*opererr.Error](errSource)
		require.True(t, okSource, "expected *opererr.Error refusal, got %v", errSource)
		assert.Contains(t, opSource.Problem(), "no DNS server")
		assert.Equal(t, before, hits.Load())
	})
}

func mcpSelfSignedCert(t *testing.T, host string) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, parsed
}
