package lg

import (
	"context"
	"crypto/tls"
	"io"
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

func mustBuildLGPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment looking-glass", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func lgHTTPSClientFrom(localIP string) *http.Client {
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

func lgGetStatus(t *testing.T, client *http.Client, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body) //nolint:errcheck // draining body for keep-alive reuse
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

// TestLGServer_SourceAccessBeforeTLSAndLiveSwap verifies that Looking Glass
// closes refused sources at TCP accept before TLS handshake, increments
// ze_lg_source_refused_total, and swaps policies live via SetSourceAccess
// without rebinding or dropping established HTTPS connections.
//
// VALIDATES: AC-11 (refused LG source closed before TLS), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: TLS handshake running for a refused LG source or reload rebinding the LG listener.
func TestLGServer_SourceAccessBeforeTLSAndLiveSwap(t *testing.T) {
	prevMetrics := lgMetricsPtr.Load()
	t.Cleanup(func() { lgMetricsPtr.Store(prevMetrics) })
	reg := metrics.NewPrometheusRegistry()
	bindLGMetrics(reg)

	certPEM, keyPEM, err := selfcert.GenerateWebCertWithAddr("")
	require.NoError(t, err)

	srv, err := NewLGServer(LGConfig{
		ListenAddrs:  []ListenAddr{{Addr: "127.0.0.1:0", TLS: true}},
		CertPEM:      certPEM,
		KeyPEM:       keyPEM,
		Dispatch:     mockDispatch(),
		AuthMode:     "open",
		SourceAccess: mustBuildLGPolicy(t, []string{"127.0.0.1"}, nil),
	})
	require.NoError(t, err)

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe(t.Context()) }()
	require.NoError(t, srv.WaitReady(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if serveErr := <-errCh; serveErr != nil {
			t.Errorf("looking-glass server ended with an error: %v", serveErr)
		}
	})

	addr := srv.Address()

	// Admitted source completes TLS and HTTP; keep-alive connection stays open.
	client1 := lgHTTPSClientFrom("127.0.0.1")
	t.Cleanup(client1.CloseIdleConnections)
	require.Equal(t, http.StatusOK, lgGetStatus(t, client1, "https://"+addr+"/api/looking-glass/status"))

	// Refused source fails before TLS completes: no certificate is presented.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	raw, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	tlsConn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test client
	require.NoError(t, tlsConn.SetDeadline(time.Now().Add(2*time.Second)))
	require.Error(t, tlsConn.HandshakeContext(t.Context()), "refused source must not complete TLS handshake")
	require.Empty(t, tlsConn.ConnectionState().PeerCertificates, "server must not present a certificate to a refused source")
	_ = tlsConn.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildLGPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// Established keep-alive connection from 127.0.0.1 still serves.
	require.Equal(t, http.StatusOK, lgGetStatus(t, client1, "https://"+addr+"/api/looking-glass/status"))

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
	client2 := lgHTTPSClientFrom("127.0.0.2")
	t.Cleanup(client2.CloseIdleConnections)
	require.Equal(t, http.StatusOK, lgGetStatus(t, client2, "https://"+addr+"/api/looking-glass/status"))
}
