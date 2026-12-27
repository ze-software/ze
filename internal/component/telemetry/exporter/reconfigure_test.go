//go:build ze_telemetry

// Design: docs/architecture/decisions/001-pull-model-metrics.md -- Prometheus HTTP exporter listener reload
// Design: docs/architecture/bfd.md -- Listener follows VRF device of its network instance

package exporter

import (
	"context"
	"io"
	"maps"
	"net"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

type fakeExporterListener struct {
	addr   net.Addr
	closed chan struct{}
	once   sync.Once
}

func newFakeExporterListener(addr string) *fakeExporterListener {
	tcpAddr, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		tcpAddr = &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9273}
	}
	return &fakeExporterListener{
		addr:   tcpAddr,
		closed: make(chan struct{}),
	}
}

func (l *fakeExporterListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *fakeExporterListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *fakeExporterListener) Addr() net.Addr { return l.addr }

// VALIDATES: spec-vrf-management-listeners AC-2, AC-6, AC-22, AC-24 --
// Prometheus exporter opens multiple entries (including named network
// instances), adds/moves/closes listeners live via Reconfigure (including
// closing all listeners on an empty slice and reopening on the same alive
// server), refuses absent VRF devices on commit Reconfigure while keeping prior
// listeners, and rolls back cleanly.
// PREVENTS: reload leaving the Prometheus exporter on stale sockets or
// colliding same ip:port across default and named network instances.
// MUTATION: make Reconfigure a no-op or key listeners by address string;
// scrape assertions and cross-instance tests fail.
func TestExporterReconfigure(t *testing.T) {
	t.Run("real_http_add_move_close_reopen", func(t *testing.T) {
		reg := metrics.NewPrometheusRegistry()
		reg.Counter("reconfigure_test_total", "Test counter.").Add(9)

		ep1, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)
		ep2, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)

		var srv server
		require.NoError(t, srv.startWithContext(t.Context(), reg, telemetryConfig{
			Enabled:      true,
			VRFEndpoints: []vrfnet.Endpoint{ep1, ep2},
			Path:         "/metrics",
		}))
		t.Cleanup(func() { require.NoError(t, srv.close()) })

		initial := srv.Addresses()
		require.Len(t, initial, 2)
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
		assertScrapeOK := func(addr string) {
			t.Helper()
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/metrics", http.NoBody)
			require.NoError(t, reqErr)
			resp, getErr := client.Do(req)
			require.NoError(t, getErr)
			body, readErr := io.ReadAll(resp.Body)
			require.NoError(t, resp.Body.Close())
			require.NoError(t, readErr)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Contains(t, string(body), "reconfigure_test_total 9")
		}
		assertScrapeRefused := func(addr string) {
			t.Helper()
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/metrics", http.NoBody)
			require.NoError(t, reqErr)
			resp, getErr := client.Do(req)
			if getErr == nil {
				_ = resp.Body.Close()
				t.Fatalf("expected scrape on closed listener %s to fail", addr)
			}
		}

		assertScrapeOK(initial[0].Address())
		assertScrapeOK(initial[1].Address())

		// Remove the second listener and add a fresh third listener.
		ep3, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)
		require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{initial[0], ep3}))
		afterMove := srv.Addresses()
		require.Len(t, afterMove, 2)
		assert.Equal(t, initial[0], afterMove[0])
		assertScrapeOK(afterMove[0].Address())
		assertScrapeOK(afterMove[1].Address())
		assertScrapeRefused(initial[1].Address())

		// Empty slice closes every open listener while keeping the server alive (AC-24).
		require.NoError(t, srv.Reconfigure(t.Context(), nil))
		assert.Empty(t, srv.Addresses())
		assertScrapeRefused(afterMove[0].Address())
		assertScrapeRefused(afterMove[1].Address())

		// Reopen on the exact same server instance (re-enable / confirmed-commit rollback).
		require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{initial[0]}))
		require.Equal(t, []vrfnet.Endpoint{initial[0]}, srv.Addresses())
		assertScrapeOK(initial[0].Address())
	})

	t.Run("named_instance_same_address_and_absent_device_rollback", func(t *testing.T) {
		mgmtScope, err := networkinstance.NamedScope("mgmt")
		require.NoError(t, err)
		defaultEp, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "192.0.2.1:9273")
		require.NoError(t, err)
		mgmtEp, err := vrfnet.NewEndpoint(mgmtScope, "192.0.2.1:9273")
		require.NoError(t, err)
		mgmtEp2, err := vrfnet.NewEndpoint(mgmtScope, "192.0.2.2:9273")
		require.NoError(t, err)

		var linksMu sync.Mutex
		links := map[string]int{"mgmt": 11}
		follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
			Clock: clock.RealClock{},
			Links: func() (map[string]int, error) {
				linksMu.Lock()
				defer linksMu.Unlock()
				return maps.Clone(links), nil
			},
			Looked: func(error) {},
			Unread: func(error) {},
		})
		stopFollower := follower.Start()
		t.Cleanup(stopFollower)

		var openMu sync.Mutex
		var openedDevices []string
		srv := server{
			follower: follower,
			openSocket: func(_ context.Context, device, _, addr string) (net.Listener, error) {
				openMu.Lock()
				openedDevices = append(openedDevices, device)
				openMu.Unlock()
				return newFakeExporterListener(addr), nil
			},
		}
		reg := metrics.NewPrometheusRegistry()
		require.NoError(t, srv.startWithContext(vrffollow.WithWait(t.Context()), reg, telemetryConfig{
			Enabled:      true,
			VRFEndpoints: []vrfnet.Endpoint{defaultEp, mgmtEp},
			Path:         "/metrics",
		}))
		t.Cleanup(func() { require.NoError(t, srv.close()) })
		assert.Equal(t, []vrfnet.Endpoint{defaultEp, mgmtEp}, srv.Addresses())

		// Move from default+mgmt to mgmt alone (removes default, keeps mgmt).
		require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{mgmtEp}))
		assert.Equal(t, []vrfnet.Endpoint{mgmtEp}, srv.Addresses())

		// Delete VRF device: commit Reconfigure refuses new endpoint in mgmt and keeps prior set.
		linksMu.Lock()
		delete(links, "mgmt")
		linksMu.Unlock()
		err = srv.Reconfigure(t.Context(), []vrfnet.Endpoint{defaultEp, mgmtEp2})
		require.ErrorIs(t, err, vrffollow.ErrNoDevice)
		assert.Equal(t, []vrfnet.Endpoint{mgmtEp}, srv.Addresses(), "failed Reconfigure must keep prior listeners")

		// Waiting rollback context succeeds even while device is absent.
		require.NoError(t, srv.Reconfigure(vrffollow.WithWait(t.Context()), []vrfnet.Endpoint{defaultEp, mgmtEp2}))
		assert.Equal(t, []vrfnet.Endpoint{defaultEp, mgmtEp2}, srv.Addresses())

		openMu.Lock()
		defer openMu.Unlock()
		assert.Contains(t, openedDevices, "")
		assert.Contains(t, openedDevices, "mgmt")
	})

	t.Run("extractTelemetryConfig_reads_network_instance", func(t *testing.T) {
		cfg := extractTelemetryConfig(map[string]any{
			"telemetry": map[string]any{
				"prometheus": map[string]any{
					"enabled": "true",
					"server": map[string]any{
						"main": map[string]any{"ip": "0.0.0.0", "port": "9273"},
						"mgmt": map[string]any{"ip": "0.0.0.0", "port": "9273", "network-instance": "mgmt"},
					},
				},
			},
		})
		require.Len(t, cfg.Endpoints, 2)
		assert.Equal(t, "", cfg.Endpoints[0].Instance)
		assert.Equal(t, "mgmt", cfg.Endpoints[1].Instance)
	})
}
