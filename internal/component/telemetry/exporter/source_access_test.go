//go:build ze_telemetry

package exporter

import (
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

func mustBuildTelemetryPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("telemetry prometheus", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func telemetryClientFrom(localIP string) *http.Client {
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

func telemetryGet(t *testing.T, client *http.Client, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode, string(body)
}

// TestServer_SourceAccessEnforcedAndSwappedLive proves that the Prometheus
// HTTP exporter closes refused sources at TCP accept before writing any HTTP
// bytes, increments ze_prometheus_source_refused_total, and swaps policies
// live via SetSourceAccess without rebinding or dropping keep-alive sockets.
//
// VALIDATES: AC-11 (refused Prometheus scraper closed before HTTP), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: Metrics scraping by a refused source or policy reload rebinding the exporter listener.
func TestServer_SourceAccessEnforcedAndSwappedLive(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	var srv server
	err := srv.start(reg, telemetryConfig{
		Enabled:      true,
		Endpoints:    []endpoint{{Host: "127.0.0.1", Port: 0}},
		Path:         "/metrics",
		SourceAccess: mustBuildTelemetryPolicy(t, []string{"127.0.0.1"}, nil),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = srv.close() })

	require.Len(t, srv.listeners, 1)
	addr := srv.listeners[0].Addr().String()

	// Admitted source scrapes metrics and keeps an idle HTTP/1.1 connection.
	client1 := telemetryClientFrom("127.0.0.1")
	t.Cleanup(client1.CloseIdleConnections)
	status, _ := telemetryGet(t, client1, "http://"+addr+"/metrics")
	require.Equal(t, http.StatusOK, status)

	// Refused source receives zero HTTP bytes before close.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	conn, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
	_, _ = io.WriteString(conn, "GET /metrics HTTP/1.1\r\nHost: localhost\r\n\r\n") //nolint:errcheck // peer may close before write completes
	buf := make([]byte, 32)
	n, readErr := conn.Read(buf)
	require.Zero(t, n, "refused scraper must receive zero HTTP bytes")
	require.Error(t, readErr)
	_ = conn.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	closer := &exporterCloser{srv: &srv}
	closer.SetSourceAccess(mustBuildTelemetryPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.listeners[0].Addr().String(), "SetSourceAccess must not rebind the listener")

	// Established keep-alive connection from 127.0.0.1 still scrapes metrics.
	status, body := telemetryGet(t, client1, "http://"+addr+"/metrics")
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, body, `ze_prometheus_source_refused_total{reason="not-allowed"} 1`)

	// New connection from 127.0.0.1 is now denied before HTTP.
	d1 := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}, Timeout: 2 * time.Second}
	conn1, err := d1.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, conn1.SetDeadline(time.Now().Add(2*time.Second)))
	_, _ = io.WriteString(conn1, "GET /metrics HTTP/1.1\r\nHost: localhost\r\n\r\n") //nolint:errcheck // peer may close before write completes
	n, readErr = conn1.Read(buf)
	require.Zero(t, n)
	require.Error(t, readErr)
	_ = conn1.Close()
	require.Equal(t, uint64(1), srv.accessCounts.Denied())

	// New connection from 127.0.0.2 is now admitted and sees both counters.
	client2 := telemetryClientFrom("127.0.0.2")
	t.Cleanup(client2.CloseIdleConnections)
	status, body = telemetryGet(t, client2, "http://"+addr+"/metrics")
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, body, `ze_prometheus_source_refused_total{reason="denied"} 1`)
}
