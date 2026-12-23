package rest

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func mustBuildRESTPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment api-server rest", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func restClientFrom(localIP string) *http.Client {
	d := &net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	return &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: d.DialContext,
		},
	}
}

func restGetStatus(t *testing.T, client *http.Client, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body) //nolint:errcheck // draining body for keep-alive reuse
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

// TestRESTServer_SourceAccessEnforcedAndSwappedLive proves that REST closes
// refused sources at TCP accept before sending any HTTP response, counts
// refusals, and swaps policies live without rebinding or dropping keep-alive
// connections.
//
// VALIDATES: AC-11 (refused REST source closed before HTTP), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: HTTP response reaching a refused source or reload rebinding the REST listener.
func TestRESTServer_SourceAccessEnforcedAndSwappedLive(t *testing.T) {
	prevMetrics := restMetricsPtr.Load()
	t.Cleanup(func() { restMetricsPtr.Store(prevMetrics) })
	reg := metrics.NewPrometheusRegistry()
	bindRESTMetrics(reg)

	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		SourceAccess:   mustBuildRESTPolicy(t, []string{"127.0.0.1"}, nil),
		Authentication: testAuthentication(writerToken, nil, nil),
	}, testEngine(), nil, nil)
	require.NoError(t, err)
	logIn(srv)

	errCh, err := srv.Start(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if serveErr := <-errCh; serveErr != nil {
			t.Errorf("REST server ended with an error: %v", serveErr)
		}
	})

	addr := srv.Address()

	// Admitted source succeeds and keeps an idle HTTP/1.1 connection open.
	client1 := restClientFrom("127.0.0.1")
	t.Cleanup(client1.CloseIdleConnections)
	require.Equal(t, http.StatusOK, restGetStatus(t, client1, "http://"+addr+"/api/v1/commands"))

	// Refused source gets zero HTTP bytes before close.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	conn, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
	_, _ = io.WriteString(conn, "GET /api/v1/commands HTTP/1.1\r\nHost: localhost\r\n\r\n") //nolint:errcheck // peer may close before write completes
	buf := make([]byte, 32)
	n, readErr := conn.Read(buf)
	require.Zero(t, n, "refused REST source must receive zero HTTP bytes")
	require.Error(t, readErr)
	_ = conn.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildRESTPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// Established keep-alive connection from 127.0.0.1 continues working.
	require.Equal(t, http.StatusOK, restGetStatus(t, client1, "http://"+addr+"/api/v1/commands"))

	// New connection from 127.0.0.1 is now denied before HTTP.
	d1 := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}, Timeout: 2 * time.Second}
	conn1, err := d1.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, conn1.SetDeadline(time.Now().Add(2*time.Second)))
	_, _ = io.WriteString(conn1, "GET /api/v1/commands HTTP/1.1\r\nHost: localhost\r\n\r\n") //nolint:errcheck // peer may close before write completes
	n, readErr = conn1.Read(buf)
	require.Zero(t, n)
	require.Error(t, readErr)
	_ = conn1.Close()
	require.Equal(t, uint64(1), srv.accessCounts.Denied())

	// New connection from 127.0.0.2 is now admitted.
	client2 := restClientFrom("127.0.0.2")
	t.Cleanup(client2.CloseIdleConnections)
	require.Equal(t, http.StatusOK, restGetStatus(t, client2, "http://"+addr+"/api/v1/commands"))
}
