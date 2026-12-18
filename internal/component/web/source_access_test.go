package web

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func mustBuildWebPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment web", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func httpsClientFrom(localIP string) *http.Client {
	d := &net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	return &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: d.DialContext,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, //nolint:gosec // test client against self-signed cert
			},
		},
	}
}

func webGetStatus(t *testing.T, client *http.Client, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

// TestWebServer_SourceAccessBeforeTLSAndLiveSwap verifies that refused sources
// are closed at TCP accept before the TLS handshake begins, refusals increment
// ze_web_source_refused_total, and SetSourceAccess swaps the policy live
// without rebinding the listener or closing established connections.
//
// VALIDATES: AC-11 (refused web source closed before TLS), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: TLS handshake running for a refused source or reload rebinding the web listener.
func TestWebServer_SourceAccessBeforeTLSAndLiveSwap(t *testing.T) {
	prevMetrics := webMetricsPtr.Load()
	t.Cleanup(func() { webMetricsPtr.Store(prevMetrics) })
	reg := metrics.NewPrometheusRegistry()
	bindWebMetrics(reg)

	certPEM, keyPEM, err := selfcert.GenerateWebCertWithAddr("")
	require.NoError(t, err)

	srv, err := NewWebServer(WebConfig{
		ListenAddrs:  []string{"127.0.0.1:0"},
		CertPEM:      certPEM,
		KeyPEM:       keyPEM,
		SourceAccess: mustBuildWebPolicy(t, []string{"127.0.0.1"}, nil),
	})
	require.NoError(t, err)
	srv.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe(t.Context()) }()
	require.NoError(t, srv.WaitReady(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if serveErr := <-errCh; serveErr != nil {
			t.Errorf("web server ended with an error: %v", serveErr)
		}
	})

	addr := srv.Address()

	// Admitted source completes TLS and HTTP; keep-alive client stays open.
	client1 := httpsClientFrom("127.0.0.1")
	t.Cleanup(client1.CloseIdleConnections)
	require.Equal(t, http.StatusOK, webGetStatus(t, client1, "https://"+addr+"/ping"))

	// Refused source fails before TLS completes: no server certificate is sent.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	raw, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	tlsConn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test client
	require.NoError(t, tlsConn.SetDeadline(time.Now().Add(2*time.Second)))
	hsErr := tlsConn.HandshakeContext(t.Context())
	require.Error(t, hsErr, "refused source must not complete TLS handshake")
	require.Empty(t, tlsConn.ConnectionState().PeerCertificates, "server must not present a certificate to a refused source")
	_ = tlsConn.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildWebPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// Established keep-alive connection from 127.0.0.1 still serves.
	require.Equal(t, http.StatusOK, webGetStatus(t, client1, "https://"+addr+"/ping"))

	// New connection from 127.0.0.1 is now denied before TLS.
	d1 := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}, Timeout: 2 * time.Second}
	raw1, err := d1.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	tlsConn1 := tls.Client(raw1, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test client
	require.NoError(t, tlsConn1.SetDeadline(time.Now().Add(2*time.Second)))
	require.Error(t, tlsConn1.HandshakeContext(t.Context()))
	require.Empty(t, tlsConn1.ConnectionState().PeerCertificates)
	_ = tlsConn1.Close()
	require.Equal(t, uint64(1), srv.accessCounts.Denied())

	// New connection from 127.0.0.2 is now admitted.
	client2 := httpsClientFrom("127.0.0.2")
	t.Cleanup(client2.CloseIdleConnections)
	require.Equal(t, http.StatusOK, webGetStatus(t, client2, "https://"+addr+"/ping"))
}
