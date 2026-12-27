// Design: docs/architecture/web-interface.md -- Per-instance self-signed certificates and VRF-scoped listeners
// Design: docs/architecture/bfd.md -- Listener follows VRF device of its network instance

package web

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

type stubInstanceConn struct {
	net.Conn
	local net.Addr
}

func (c *stubInstanceConn) LocalAddr() net.Addr { return c.local }

type fakeInstanceListener struct {
	addr   net.Addr
	closed chan struct{}
	once   sync.Once
}

func newFakeInstanceListener() *fakeInstanceListener {
	return &fakeInstanceListener{
		addr:   &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 3443},
		closed: make(chan struct{}),
	}
}

func (l *fakeInstanceListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *fakeInstanceListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *fakeInstanceListener) Addr() net.Addr { return l.addr }

func parseLeafCert(t *testing.T, cert *tls.Certificate) *x509.Certificate {
	t.Helper()
	require.NotNil(t, cert)
	require.NotEmpty(t, cert.Certificate)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	return leaf
}

func certIPSet(leaf *x509.Certificate) map[netip.Addr]bool {
	out := make(map[netip.Addr]bool, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		if parsed, ok := netip.AddrFromSlice(ip); ok {
			out[parsed.Unmap()] = true
		}
	}
	return out
}

// VALIDATES: AC-21: When no named PKI certificate is configured, WebServer
// selects the accepting network instance's self-signed certificate via
// GetCertificate (vrfnet.AddrNetworkInstance), while a named certificate
// installed via UpdateTLSCertificate serves every instance, and
// UpdateInstanceTLSCertificates restores per-instance selection without
// rebinding.
// PREVENTS: A wildcard web listener in mgmt presenting the default router's
// self-signed certificate or leaking main-router addresses into mgmt.
// MUTATION: Ignore vrfnet.AddrNetworkInstance in WebServer.getCertificate and
// always return certs.primary; the mgmt handshake presents default's IPs.
func TestWebServerSelectsPerInstanceSelfSignedCertificate(t *testing.T) {
	defaultCertPEM, defaultKeyPEM, err := selfcert.GenerateWebCertWithAddr("198.51.100.10:3443")
	require.NoError(t, err)
	mgmtCertPEM, mgmtKeyPEM, err := selfcert.GenerateWebCertWithAddr("192.0.2.10:3443")
	require.NoError(t, err)
	namedCertPEM, namedKeyPEM, err := selfcert.GenerateWebCertWithAddr("203.0.113.50:3443")
	require.NoError(t, err)

	mgmtScope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)

	defaultEp, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
	require.NoError(t, err)
	mgmtEp, err := vrfnet.NewEndpoint(mgmtScope, "192.0.2.10:3443")
	require.NoError(t, err)

	srv, err := NewWebServer(WebConfig{
		Listeners: []vrfnet.Endpoint{defaultEp, mgmtEp},
		CertPEM:   defaultCertPEM,
		KeyPEM:    defaultKeyPEM,
		InstanceCerts: map[string]selfcert.PEMPair{
			"mgmt": {CertPEM: mgmtCertPEM, KeyPEM: mgmtKeyPEM},
		},
	})
	require.NoError(t, err)

	baseAddr := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 3443}
	defaultConn := vrfnet.WrapConnInstance(&stubInstanceConn{local: baseAddr}, networkinstance.DefaultScope())
	mgmtConn := vrfnet.WrapConnInstance(&stubInstanceConn{local: baseAddr}, mgmtScope)

	// Per-instance self-signed certificates isolate mgmt from default.
	gotDefault, err := srv.getCertificate(&tls.ClientHelloInfo{Conn: defaultConn})
	require.NoError(t, err)
	defaultIPs := certIPSet(parseLeafCert(t, gotDefault))
	assert.True(t, defaultIPs[netip.MustParseAddr("198.51.100.10")])
	assert.False(t, defaultIPs[netip.MustParseAddr("192.0.2.10")])

	gotMgmt, err := srv.getCertificate(&tls.ClientHelloInfo{Conn: mgmtConn})
	require.NoError(t, err)
	mgmtIPs := certIPSet(parseLeafCert(t, gotMgmt))
	assert.True(t, mgmtIPs[netip.MustParseAddr("192.0.2.10")])
	assert.False(t, mgmtIPs[netip.MustParseAddr("198.51.100.10")])

	// Installing a named PKI certificate serves that same certificate in every instance.
	require.NoError(t, srv.UpdateTLSCertificate(namedCertPEM, namedKeyPEM))
	for _, conn := range []net.Conn{defaultConn, mgmtConn} {
		got, certErr := srv.getCertificate(&tls.ClientHelloInfo{Conn: conn})
		require.NoError(t, certErr)
		ips := certIPSet(parseLeafCert(t, got))
		assert.True(t, ips[netip.MustParseAddr("203.0.113.50")])
	}

	// Dropping the named certificate restores per-instance self-signed selection.
	require.NoError(t, srv.UpdateInstanceTLSCertificates(defaultCertPEM, defaultKeyPEM, map[string]selfcert.PEMPair{
		"mgmt": {CertPEM: mgmtCertPEM, KeyPEM: mgmtKeyPEM},
	}))
	gotMgmtAgain, err := srv.getCertificate(&tls.ClientHelloInfo{Conn: mgmtConn})
	require.NoError(t, err)
	assert.True(t, certIPSet(parseLeafCert(t, gotMgmtAgain))[netip.MustParseAddr("192.0.2.10")])
}

// VALIDATES: AC-2 and AC-6: WebServer keys listeners by vrfnet.Endpoint rather
// than plain address, so the same ip:port can bind simultaneously in default
// and mgmt, and moving an endpoint between default and mgmt rebinds it into
// the target instance.
// PREVENTS: Colliding map keys dropping one listener when default and mgmt
// share the same ip:port, or treating a network-instance-only change as a no-op.
// MUTATION: Key WebServer.listeners by endpoint.Address() instead of
// vrfnet.Endpoint; binding both endpoints overwrites one and leaves len < 2.
func TestWebServerSameAddressAcrossInstancesAndReconfigure(t *testing.T) {
	certPEM, keyPEM, err := selfcert.GenerateWebCertWithAddr("127.0.0.1:3443")
	require.NoError(t, err)

	mgmtScope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)
	defaultEp, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:3443")
	require.NoError(t, err)
	mgmtEp, err := vrfnet.NewEndpoint(mgmtScope, "127.0.0.1:3443")
	require.NoError(t, err)

	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Clock:  clock.RealClock{},
		Links:  func() (map[string]int, error) { return map[string]int{"mgmt": 7}, nil },
		Looked: func(error) {},
		Unread: func(error) {},
	})
	stopFollower := follower.Start()
	t.Cleanup(stopFollower)

	var openedDevices []string
	var openMu sync.Mutex
	srv, err := NewWebServer(WebConfig{
		Listeners: []vrfnet.Endpoint{defaultEp},
		Follower:  follower,
		CertPEM:   certPEM,
		KeyPEM:    keyPEM,
	})
	require.NoError(t, err)
	srv.openSocket = func(_ context.Context, device, _, _ string) (net.Listener, error) {
		openMu.Lock()
		openedDevices = append(openedDevices, device)
		openMu.Unlock()
		return newFakeInstanceListener(), nil
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.ListenAndServe(t.Context())
	}()
	readyCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.NoError(t, srv.WaitReady(readyCtx))
	t.Cleanup(func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		assert.NoError(t, srv.Shutdown(shutCtx))
		if serveErr := <-serveDone; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			t.Errorf("ListenAndServe: %v", serveErr)
		}
	})

	// AC-2: Bind the exact same ip:port in both default and mgmt simultaneously.
	require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{defaultEp, mgmtEp}))
	assert.Equal(t, []vrfnet.Endpoint{defaultEp, mgmtEp}, srv.Addresses())

	// AC-6: Move to mgmt alone (removes default, keeps mgmt).
	require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{mgmtEp}))
	assert.Equal(t, []vrfnet.Endpoint{mgmtEp}, srv.Addresses())

	openMu.Lock()
	defer openMu.Unlock()
	assert.Contains(t, openedDevices, "")
	assert.Contains(t, openedDevices, "mgmt")
}

// webListenerDiff wraps webEndpointDiff for default-instance string slices used
// by TestListenerDiffKeepAddRemove in server_test.go.
func webListenerDiff(oldAddrs, newAddrs []string) (keep, add, remove []string) {
	toEps := func(addrs []string) []vrfnet.Endpoint {
		out := make([]vrfnet.Endpoint, 0, len(addrs))
		for _, a := range addrs {
			ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), a)
			if err != nil {
				panic(err)
			}
			out = append(out, ep)
		}
		return out
	}
	fromEps := func(eps []vrfnet.Endpoint) []string {
		if len(eps) == 0 {
			return nil
		}
		out := make([]string, 0, len(eps))
		for _, ep := range eps {
			out = append(out, ep.Address())
		}
		return out
	}
	k, a, r := webEndpointDiff(toEps(oldAddrs), toEps(newAddrs))
	return fromEps(k), fromEps(a), fromEps(r)
}
