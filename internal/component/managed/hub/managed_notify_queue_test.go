// VALIDATES: spec-fleet-ui-9 AC-30 (the queue order) -- FIFO ordering by
// first unsent write, deduplication, disconnect removal, 3 workers preferring
// devices heard from within 90 seconds, 4th worker taking the oldest name,
// and registry tracking of lastHeardAt / lastWriteAt / connectedAtWrite / lastNoticeSentAt.
// PREVENTS: silent dead sessions starving healthy devices or starving oldest silent devices.

package hub

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func newNoticeQueueTestServer(t *testing.T, clk *sim.FakeClock, names []string) *ManagedServer {
	t.Helper()
	clients := make(map[string]string, len(names))
	for _, n := range names {
		clients[n] = testClientSecret
	}
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:  newTestCA(t),
		Clock:      clk,
		Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: clients}},
		ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
	})
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(func() { srv.cancel() })
	return srv
}

func drainTestConn(conn net.Conn) {
	_, _ = io.Copy(io.Discard, conn)
}

func newPipedMuxConn(t *testing.T) *rpc.MuxConn {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	t.Cleanup(func() {
		_ = serverConn.Close()
		_ = clientConn.Close()
	})
	go drainTestConn(clientConn)
	mc := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))
	t.Cleanup(func() { _ = mc.Close() })
	return mc
}

// VALIDATES: spec-fleet-ui-9 AC-30 -- every row of "The queue of notices" and
// the four in-memory registry facts kept on managedDevice.
func TestNoticeQueueOrder(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv := newNoticeQueueTestServer(t, clk, []string{"s1", "s2", "h1", "h2", "off"})

	mcS1 := &rpc.MuxConn{}
	mcS2 := &rpc.MuxConn{}
	mcH1 := newPipedMuxConn(t)
	mcH2 := &rpc.MuxConn{}
	require.NoError(t, srv.admitDevice("s1", netip.MustParseAddr("192.0.2.1"), mcS1))
	require.NoError(t, srv.admitDevice("s2", netip.MustParseAddr("192.0.2.2"), mcS2))
	require.NoError(t, srv.admitDevice("h1", netip.MustParseAddr("192.0.2.3"), mcH1))
	require.NoError(t, srv.admitDevice("h2", netip.MustParseAddr("192.0.2.4"), mcH2))

	// Disconnected device write sets connectedAtWrite=false and enqueues nothing.
	srv.MarkManagedConfigChanged("off")
	srv.NotifyConfigChanged("off")
	srv.mu.Lock()
	offDev := srv.devices["off"]
	require.False(t, offDev.connectedAtWrite)
	require.Equal(t, t0, offDev.lastWriteAt)
	require.Empty(t, srv.pendingOrder)
	srv.mu.Unlock()

	// h1 was heard at t0; s2 was heard at t0 too, then clock advances 91s so s2 is past 90s.
	srv.recordSessionHeard("h1", mcH1)
	srv.recordSessionHeard("s2", mcS2)
	clk.Add(60 * time.Second)
	// h2 heard via inbound handleRequest path (t0+60s); h1 refreshed via ping (t0+60s).
	rawPing, err := json.Marshal(fleet.PingRequest{})
	require.NoError(t, err)
	srv.handleRequest("h1", mcH1, &rpc.Request{Method: fleet.VerbPing, Params: rawPing}, &managedSession{})
	srv.recordSessionHeard("h2", mcH2)

	// Advance another 31s: now = t0+91s.
	// - s1: never heard (zero) -> silent
	// - s2: heard at t0 (91s ago > 90s) -> silent
	// - h1, h2: heard at t0+60s (31s ago <= 90s) -> healthy
	clk.Add(31 * time.Second)

	// Writes in order: s1, s2, h1, h2, plus duplicate write to s1 (must stay first and appear once).
	for _, n := range []string{"s1", "s2", "h1", "h2", "s1"} {
		srv.MarkManagedConfigChanged(n)
		srv.NotifyConfigChanged(n)
	}
	srv.mu.Lock()
	require.Equal(t, []string{"s1", "s2", "h1", "h2"}, srv.pendingOrder)
	require.True(t, srv.devices["s1"].connectedAtWrite)
	require.Equal(t, t0.Add(91*time.Second), srv.devices["s1"].lastWriteAt)
	srv.mu.Unlock()

	// Workers 0, 1, 2 prefer healthy devices (h1, h2) in FIFO order ahead of s1, s2.
	got, ok := srv.takePendingForWorker(0)
	require.True(t, ok)
	require.Equal(t, "h1", got)

	got, ok = srv.takePendingForWorker(1)
	require.True(t, ok)
	require.Equal(t, "h2", got)

	// Remaining queue is [s1, s2] (both silent). Worker 2 falls back to oldest silent (s1).
	got, ok = srv.takePendingForWorker(2)
	require.True(t, ok)
	require.Equal(t, "s1", got)

	// Verify lastNoticeSentAt was recorded for taken pushes.
	srv.mu.Lock()
	require.Equal(t, t0.Add(91*time.Second), srv.devices["h1"].lastNoticeSentAt)
	require.Equal(t, t0.Add(91*time.Second), srv.devices["s1"].lastNoticeSentAt)
	srv.mu.Unlock()

	// Drain s2 and finish all in-flight pushes.
	got, ok = srv.takePendingForWorker(3)
	require.True(t, ok)
	require.Equal(t, "s2", got)
	for _, n := range []string{"h1", "h2", "s1", "s2"} {
		srv.pushDone(n)
	}

	// Fourth worker (workerID 3) ALWAYS takes the oldest queued name, even when h1 is healthy behind s1.
	srv.NotifyConfigChanged("s1")
	srv.NotifyConfigChanged("h1")
	got, ok = srv.takePendingForWorker(3)
	require.True(t, ok)
	require.Equal(t, "s1", got)
	srv.pushDone("s1")
	got, ok = srv.takePendingForWorker(0)
	require.True(t, ok)
	require.Equal(t, "h1", got)
	srv.pushDone("h1")

	// While s1 is pushing and a second write arrives, it queues once for after pushDone;
	// if s1 disconnects while queued, it leaves pendingOrder and clears lastHeardAt.
	srv.NotifyConfigChanged("s1")
	got, ok = srv.takePendingForWorker(0)
	require.True(t, ok)
	require.Equal(t, "s1", got)
	srv.NotifyConfigChanged("s1") // Queued for after in-flight push ends.
	srv.NotifyConfigChanged("s1") // Deduplicated.
	srv.mu.Lock()
	require.Equal(t, []string{"s1"}, srv.pendingOrder)
	srv.mu.Unlock()
	srv.pushDone("s1")

	srv.disconnectDevice("s1", mcS1)
	srv.mu.Lock()
	require.Empty(t, srv.pendingOrder)
	require.True(t, srv.devices["s1"].lastHeardAt.IsZero())
	srv.mu.Unlock()
}
