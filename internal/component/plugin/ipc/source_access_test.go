// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: source_access.go -- forkedPluginSources, BuildHubAcceptorSourceAccess, SetHubAccessMetrics
// Related: tls.go -- StartListeners and PluginAcceptor source-access gating

package ipc

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func scrapeHubMetrics(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	reg.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

// TestForkedPluginSources verifies that forkedPluginSources admits Ze's own
// loopback connect-back addresses and any concrete hub listen IP without
// admitting unrelated 127.0.0.0/8 addresses.
//
// VALIDATES: A-4, AC-11, AC-16 -- forked plugins remain admitted while 127.0.0.2 is still filtered.
// PREVENTS: Broad 127.0.0.0/8 exemption bypassing loopback source-access tests or unrelated local sources.
func TestForkedPluginSources(t *testing.T) {
	t.Parallel()

	assert.Equal(t,
		[]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
		forkedPluginSources(""),
	)
	assert.Equal(t,
		[]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
		forkedPluginSources("0.0.0.0"),
	)
	assert.Equal(t,
		[]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
		forkedPluginSources("::"),
	)
	assert.Equal(t,
		[]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
		forkedPluginSources("127.0.0.1"),
	)
	assert.Equal(t,
		[]netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("::1/128"),
			netip.MustParsePrefix("198.51.100.10/32"),
		},
		forkedPluginSources("198.51.100.10"),
	)
	assert.Equal(t,
		[]netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("::1/128"),
			netip.MustParsePrefix("2001:db8::10/128"),
		},
		forkedPluginSources("2001:db8::10"),
	)

	pol, err := BuildHubAcceptorSourceAccess("127.0.0.1", []string{"192.0.2.0/24"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	assert.True(t, pol.Allows(netip.MustParseAddr("127.0.0.1")))
	assert.True(t, pol.Allows(netip.MustParseAddr("::1")))
	assert.True(t, pol.Allows(netip.MustParseAddr("192.0.2.10")))
	assert.False(t, pol.Allows(netip.MustParseAddr("127.0.0.2")))
	assert.False(t, pol.Allows(netip.MustParseAddr("198.51.100.1")))
}

// TestPluginAcceptorSourceAccessAllowDenyAndReload verifies pre-TLS enforcement,
// forked-plugin admission, atomic reload without rebinding or dropping live
// plugin connections, and reason-labeled refusal metrics.
//
// VALIDATES: AC-1..AC-11, AC-16, AC-17, AC-24 -- pre-TLS refusal, forked exception, live reload, metrics.
// PREVENTS: TLS handshakes running for refused sources, forked plugins locked out, or reload dropping active plugins.
func TestPluginAcceptorSourceAccessAllowDenyAndReload(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	SetHubAccessMetrics(reg)
	t.Cleanup(func() { SetHubAccessMetrics(nil) })

	cert := testServerCert(t)
	var handshakeCalls atomic.Int64
	listeners, err := StartListeners([]string{"127.0.0.1:0"}, func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		handshakeCalls.Add(1)
		return &cert, nil
	})
	require.NoError(t, err)
	require.Len(t, listeners, 1)

	acceptor := NewPluginAcceptor(listeners[0], "hub-secret", nil)
	t.Cleanup(acceptor.Stop)

	restrictive, err := BuildHubAcceptorSourceAccess("127.0.0.1", []string{"192.0.2.0/24"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	acceptor.SetSourceAccess(restrictive)
	acceptor.Start()

	initialAddr := acceptor.Addr().String()
	clientTLS := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // test only
		MinVersion:         tls.VersionTLS13,
	}

	dialFrom := func(localIP string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		d := &tls.Dialer{
			NetDialer: &net.Dialer{
				LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
				Timeout:   2 * time.Second,
			},
			Config: clientTLS,
		}
		return d.DialContext(ctx, "tcp", initialAddr)
	}

	// 127.0.0.2 is not in allow-from and not Ze's forked-plugin source:
	// refused before any TLS handshake runs.
	refusedConn, dialErr := dialFrom("127.0.0.2")
	if refusedConn != nil {
		refusedConn.Close() //nolint:errcheck // test cleanup
	}
	require.Error(t, dialErr, "disallowed source must fail TLS dial after pre-TLS close")
	require.Eventually(t, func() bool {
		return acceptor.sourceAccessCounters().NotAllowed() >= 1
	}, 2*time.Second, 10*time.Millisecond)
	assert.Zero(t, handshakeCalls.Load(), "TLS handshake must not run for a refused source")

	promText := scrapeHubMetrics(t, reg)
	assert.Contains(t, promText, `ze_plugin_hub_source_refused_total{reason="not-allowed"} 1`)

	// 127.0.0.1 (Ze's forked plugin source) is always admitted despite allow-from [ 192.0.2.0/24 ].
	waiter1 := acceptor.ExpectPlugin(keytest.Default("forked-plugin"))
	client1, err := dialFrom("127.0.0.1")
	require.NoError(t, err)
	defer client1.Close() //nolint:errcheck // test cleanup

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, SendAuth(ctx, client1, "hub-secret", "forked-plugin"))

	serverConn1, err := waiter1.Wait(ctx)
	require.NoError(t, err)
	defer serverConn1.Close() //nolint:errcheck // test cleanup
	line, err := ReadLineRaw(client1, MaxAuthFrameSize)
	require.NoError(t, err)
	assert.Contains(t, string(line), "ok")
	handshakesAfterFirst := handshakeCalls.Load()
	assert.Equal(t, int64(1), handshakesAfterFirst)

	// Reload policy atomically: allow 127.0.0.0/8 but deny 127.0.0.2/32.
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"blocked-loopback": map[string]any{
				"cidr": []any{"127.0.0.2/32"},
			},
		},
	})
	deniedPolicy, err := BuildHubAcceptorSourceAccess("127.0.0.1", []string{"127.0.0.0/8"}, []string{"@blocked-loopback"}, groups)
	require.NoError(t, err)
	acceptor.SetSourceAccess(deniedPolicy)

	assert.Equal(t, initialAddr, acceptor.Addr().String(), "reload must not rebind listener")

	refusedConn2, dialErr2 := dialFrom("127.0.0.2")
	if refusedConn2 != nil {
		refusedConn2.Close() //nolint:errcheck // test cleanup
	}
	require.Error(t, dialErr2)
	require.Eventually(t, func() bool {
		return acceptor.sourceAccessCounters().Denied() >= 1
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, handshakesAfterFirst, handshakeCalls.Load(), "denied source must be closed before TLS handshake")

	promText = scrapeHubMetrics(t, reg)
	assert.Contains(t, promText, `ze_plugin_hub_source_refused_total{reason="denied"} 1`)

	// Reload policy atomically to admit 127.0.0.2; established connection must remain alive.
	allowAllLoopback, err := BuildHubAcceptorSourceAccess("127.0.0.1", []string{"127.0.0.0/8"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	acceptor.SetSourceAccess(allowAllLoopback)

	waiter2 := acceptor.ExpectPlugin(keytest.Default("remote-plugin"))
	client2, err := dialFrom("127.0.0.2")
	require.NoError(t, err)
	defer client2.Close() //nolint:errcheck // test cleanup

	require.NoError(t, SendAuth(ctx, client2, "hub-secret", "remote-plugin"))
	serverConn2, err := waiter2.Wait(ctx)
	require.NoError(t, err)
	defer serverConn2.Close() //nolint:errcheck // test cleanup

	// Prove the first established connection survived both policy reloads.
	_, err = serverConn1.Write([]byte("ping\n"))
	require.NoError(t, err)
	buf := make([]byte, 5)
	_, err = io.ReadFull(client1, buf)
	require.NoError(t, err)
	assert.Equal(t, "ping\n", string(buf))
}
