// Design: docs/architecture/api/ipc_protocol.md -- ze-cli dashboard delta and bounded stream tests.
// Related: delta.go -- ComputeDashboardDelta, ApplyDashboardDelta.
// Related: stream.go -- streamQueue coalescing and 64-slot ring overflow.
// Related: server.go -- MaxActiveStreams and stream.close handling.

package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/version"
)

func mustTestASN(t *testing.T, text string) asn.Number {
	t.Helper()
	n, err := asn.Parse(text)
	if err != nil {
		t.Fatalf("asn.Parse(%q): %v", text, err)
	}
	return asn.Of(n)
}

func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return raw
}

type testStreamHandle struct {
	closed chan struct{}
	once   sync.Once
}

func newTestStreamHandle() *testStreamHandle {
	return &testStreamHandle{closed: make(chan struct{})}
}

func (h *testStreamHandle) Close() error {
	h.once.Do(func() {
		close(h.closed)
	})
	return nil
}

type stubStreamOpener struct {
	openFn func(ctx context.Context, sid uint64, req StreamOpenRequest, emit func(PushData), end func(PushEnd)) (StreamHandle, jsonSnapshot, error)
}

func (o *stubStreamOpener) OpenStream(ctx context.Context, sid uint64, req StreamOpenRequest, emit func(PushData), end func(PushEnd)) (StreamHandle, jsonSnapshot, error) {
	if o.openFn != nil {
		return o.openFn(ctx, sid, req, emit, end)
	}
	return newTestStreamHandle(), nil, nil
}

type gatedConn struct {
	io.ReadWriteCloser
	mu          sync.Mutex
	writeGate   chan struct{}
	writeSignal chan struct{}
}

func newGatedConn(rw io.ReadWriteCloser) *gatedConn {
	return &gatedConn{
		ReadWriteCloser: rw,
		writeGate:       make(chan struct{}),
		writeSignal:     make(chan struct{}, 1),
	}
}

func (g *gatedConn) Write(p []byte) (int, error) {
	g.mu.Lock()
	gate := g.writeGate
	sig := g.writeSignal
	g.mu.Unlock()
	if gate != nil {
		select {
		case sig <- struct{}{}:
		default:
		}
		<-gate
	}
	return g.ReadWriteCloser.Write(p)
}

func (g *gatedConn) releaseWrites() {
	g.mu.Lock()
	gate := g.writeGate
	g.writeGate = nil
	g.mu.Unlock()
	if gate != nil {
		close(gate)
	}
}

// VALIDATES: AC-5 -- dashboard changed-peer-only deltas, depth-1 coalescing for
// state streams under backpressure, 64-event ring dropping oldest with dropped
// counter for event streams, MaxActiveStreams (8 valid, 9 refused), and
// stream.close missing-sid refusal plus !<sid> end emission.
// PREVENTS: slow readers stalling daemon producers, duplicate unchanged peer
// pushes, or unbounded stream counts exhausting memory.
func TestDashboardDeltaAndCoalescingStreams(t *testing.T) {
	t.Run("dashboard_changed_peers_only_and_apply", func(t *testing.T) {
		as1 := mustTestASN(t, "65001")
		as2 := mustTestASN(t, "65002")
		as3 := mustTestASN(t, "65003")

		prev := DashboardSnapshot{
			RouterID:         "192.0.2.1",
			LocalAS:          as1,
			Uptime:           "10s",
			PeersConfigured:  2,
			PeersEstablished: 2,
			Peers: []DashboardPeer{
				{Name: "p1", Address: "192.0.2.2", RemoteAS: as2, State: "established", UpdatesReceived: 10},
				{Name: "p2", Address: "192.0.2.3", RemoteAS: as3, State: "established", UpdatesReceived: 5},
			},
		}

		if _, changed := ComputeDashboardDelta(prev, prev); changed {
			t.Fatal("identical dashboard snapshot reported changed=true")
		}

		next := DashboardSnapshot{
			RouterID:         "192.0.2.1",
			LocalAS:          as1,
			Uptime:           "11s",
			PeersConfigured:  2,
			PeersEstablished: 1,
			Peers: []DashboardPeer{
				{Name: "p1", Address: "192.0.2.2", RemoteAS: as2, State: "established", UpdatesReceived: 10},
				{Name: "p2", Address: "192.0.2.3", RemoteAS: as3, State: "idle", StateReason: "hold-timer", UpdatesReceived: 5},
			},
		}

		delta, changed := ComputeDashboardDelta(prev, next)
		if !changed {
			t.Fatal("expected changed=true when peer p2 transitioned to idle")
		}
		if len(delta.ChangedPeers) != 1 || delta.ChangedPeers[0].Name != "p2" {
			t.Fatalf("ChangedPeers = %+v, want only p2", delta.ChangedPeers)
		}

		applied := ApplyDashboardDelta(prev, delta)
		if len(applied.Peers) != 2 || applied.Peers[1].State != "idle" || applied.Peers[0].UpdatesReceived != 10 {
			t.Fatalf("ApplyDashboardDelta result = %+v", applied)
		}
	})

	t.Run("state_stream_coalesces_to_latest_and_never_blocks_producer", func(t *testing.T) {
		var emitFn func(PushData)
		emitReady := make(chan struct{})
		opener := &stubStreamOpener{
			openFn: func(_ context.Context, _ uint64, req StreamOpenRequest, emit func(PushData), _ func(PushEnd)) (StreamHandle, jsonSnapshot, error) {
				emitFn = emit
				close(emitReady)
				return newTestStreamHandle(), jsonSnapshot(`{"router-id":"192.0.2.1","peers":[]}`), nil
			},
		}

		serverConn, clientConn := net.Pipe()
		gated := newGatedConn(serverConn)
		srv, err := NewServerSession(gated, &stubBackend{streams: opener})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			gated.releaseWrites()
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		// Release writes during StreamOpen RPC, then stall before flooding emit.
		gated.releaseWrites()
		stream, _, err := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindConfirm})
		if err != nil {
			t.Fatalf("StreamOpen confirm: %v", err)
		}
		<-emitReady

		// Install a fresh write gate on gatedConn before flooding.
		gated.mu.Lock()
		gated.writeGate = make(chan struct{})
		gated.writeSignal = make(chan struct{}, 1)
		gated.mu.Unlock()

		emitFn(PushData{Payload: json.RawMessage(`{"seq":1}`)})
		<-gated.writeSignal // Worker is now blocked on first write inside net.Pipe/gate.

		for i := 2; i <= 50; i++ {
			emitFn(PushData{Payload: json.RawMessage(`{"seq":` + strconv.Itoa(i) + `}`)})
		}

		gated.releaseWrites()

		first, ok, err := stream.Recv(t.Context())
		if err != nil || !ok {
			t.Fatalf("Recv first = (%+v, %v, %v)", first, ok, err)
		}
		second, ok, err := stream.Recv(t.Context())
		if err != nil || !ok {
			t.Fatalf("Recv coalesced = (%+v, %v, %v)", second, ok, err)
		}
		var body struct {
			Seq int `json:"seq"`
		}
		if err := json.Unmarshal(second.Payload, &body); err != nil {
			t.Fatalf("unmarshal coalesced payload: %v", err)
		}
		if body.Seq != 50 {
			t.Fatalf("coalesced state seq = %d, want 50 (latest)", body.Seq)
		}
	})

	t.Run("event_stream_ring_64_drops_oldest_and_reports_dropped", func(t *testing.T) {
		var emitFn func(PushData)
		var endFn func(PushEnd)
		emitReady := make(chan struct{})
		opener := &stubStreamOpener{
			openFn: func(_ context.Context, _ uint64, _ StreamOpenRequest, emit func(PushData), end func(PushEnd)) (StreamHandle, jsonSnapshot, error) {
				emitFn = emit
				endFn = end
				close(emitReady)
				return newTestStreamHandle(), nil, nil
			},
		}

		serverConn, clientConn := net.Pipe()
		gated := newGatedConn(serverConn)
		gated.releaseWrites()
		srv, err := NewServerSession(gated, &stubBackend{streams: opener})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			gated.releaseWrites()
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		stream, _, err := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindPing})
		if err != nil {
			t.Fatalf("StreamOpen ping: %v", err)
		}
		<-emitReady

		gated.mu.Lock()
		gated.writeGate = make(chan struct{})
		gated.writeSignal = make(chan struct{}, 1)
		gated.mu.Unlock()

		emitFn(PushData{Payload: json.RawMessage(`{"n":1}`)})
		<-gated.writeSignal // Block worker on frame #1.

		const extraEvents = 100
		for i := 2; i <= extraEvents+1; i++ {
			emitFn(PushData{Payload: json.RawMessage(`{"n":` + strconv.Itoa(i) + `}`)})
		}
		endFn(PushEnd{Reason: "complete"})
		gated.releaseWrites()

		var received []PushData
		for {
			item, ok, recvErr := stream.Recv(t.Context())
			if recvErr != nil {
				t.Fatalf("Recv: %v", recvErr)
			}
			if !ok {
				break
			}
			received = append(received, item)
		}

		wantTotal := 1 + EventStreamRingSize
		if len(received) != wantTotal {
			t.Fatalf("received %d events, want %d (1 in-flight + %d ring)", len(received), wantTotal, EventStreamRingSize)
		}
		wantDropped := uint64(extraEvents - EventStreamRingSize)
		if received[1].Dropped != wantDropped {
			t.Fatalf("first queued event Dropped = %d, want %d", received[1].Dropped, wantDropped)
		}
		endInfo, ended := stream.EndInfo()
		if !ended || endInfo.Reason != "complete" {
			t.Fatalf("EndInfo = (%+v, %v), want reason=complete", endInfo, ended)
		}
	})

	t.Run("max_active_streams_8_and_stream_close_validation", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{streams: &stubStreamOpener{}})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		var openStreams []*ClientStream
		for i := range MaxActiveStreams {
			cs, resp, openErr := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindMonitor})
			if openErr != nil {
				t.Fatalf("StreamOpen #%d failed: %v", i+1, openErr)
			}
			if resp.StreamID == 0 {
				t.Fatalf("StreamOpen #%d returned zero sid", i+1)
			}
			openStreams = append(openStreams, cs)
		}

		if _, _, openErr := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindMonitor}); openErr == nil {
			t.Fatal("9th StreamOpen succeeded, want MaxActiveStreams error")
		} else if _, ok := errors.AsType[*opererr.Error](openErr); !ok {
			t.Fatalf("9th StreamOpen err = %T (%v), want *opererr.Error", openErr, openErr)
		}

		if _, closeErr := cli.StreamClose(t.Context(), 0); closeErr == nil {
			t.Fatal("StreamClose(0) succeeded, want missing sid error")
		}

		closeResp, closeErr := cli.StreamClose(t.Context(), openStreams[0].StreamID())
		if closeErr != nil || !closeResp.Closed {
			t.Fatalf("StreamClose(1) = (%+v, %v)", closeResp, closeErr)
		}
		recvCtx, recvCancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer recvCancel()
		if _, ok, recvErr := openStreams[0].Recv(recvCtx); recvErr != nil || ok {
			t.Fatalf("closed stream Recv = (ok=%v, err=%v), want clean end", ok, recvErr)
		}
		endInfo, ended := openStreams[0].EndInfo()
		if !ended || endInfo.Reason != "closed" {
			t.Fatalf("closed stream EndInfo = (%+v, %v), want reason=closed", endInfo, ended)
		}

		if _, _, openErr := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindMonitor}); openErr != nil {
			t.Fatalf("StreamOpen after close failed: %v", openErr)
		}
	})

	t.Run("stream_open_before_hello_gzip_toggle_is_race_free", func(t *testing.T) {
		var emitFn func(PushData)
		emitReady := make(chan struct{})
		opener := &stubStreamOpener{
			openFn: func(_ context.Context, _ uint64, _ StreamOpenRequest, emit func(PushData), _ func(PushEnd)) (StreamHandle, jsonSnapshot, error) {
				emitFn = emit
				close(emitReady)
				return newTestStreamHandle(), nil, nil
			},
		}

		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{streams: opener})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		stream, _, err := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindMonitor})
		if err != nil {
			t.Fatalf("StreamOpen before Hello: %v", err)
		}
		<-emitReady

		// Emit large push payloads concurrently with Hello toggling gzip=true.
		bigPayload := json.RawMessage(`{"line":"` + strings.Repeat("a", CompressThreshold) + `"}`)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 10 {
				emitFn(PushData{Payload: bigPayload})
			}
		}()
		go func() {
			defer wg.Done()
			if _, helloErr := cli.Hello(t.Context(), HelloRequest{ProtocolVersion: ProtocolVersion, Gzip: true}); helloErr != nil {
				t.Errorf("concurrent Hello: %v", helloErr)
			}
		}()
		wg.Wait()

		if _, closeErr := cli.StreamClose(t.Context(), stream.StreamID()); closeErr != nil {
			t.Fatalf("StreamClose: %v", closeErr)
		}
	})

	t.Run("stream_open_cancel_race_with_deliver_ok_no_leak", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{streams: &stubStreamOpener{}})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		for range 20 {
			openCtx, openCancel := context.WithCancel(t.Context())
			go openCancel()
			cs, resp, openErr := cli.StreamOpen(openCtx, StreamOpenRequest{Kind: StreamKindMonitor})
			if openErr == nil {
				if cs == nil || resp.StreamID == 0 {
					t.Fatalf("StreamOpen succeeded with nil stream or zero sid: cs=%v resp=%+v", cs, resp)
				}
				if _, closeErr := cli.StreamClose(t.Context(), cs.StreamID()); closeErr != nil {
					t.Fatalf("StreamClose(%d): %v", cs.StreamID(), closeErr)
				}
			}
		}

		cli.streamsMu.Lock()
		leaked := len(cli.streams)
		cli.streamsMu.Unlock()
		if leaked != 0 {
			t.Fatalf("ClientSession leaked %d streams after cancellation race", leaked)
		}
	})
}

// VALIDATES: AC-3, AC-5 -- full RPC dispatch for hello, gzipped schema.get,
// cmd.exec, cmd.complete, cmd.history, ping, and live dashboard snapshot-to-delta
// streaming reconstructed via ClientStream.ApplyDashboard.
// PREVENTS: broken request correlation or unimplemented dispatch verbs on ServerSession.
func TestSessionDispatchAndDashboardStreamDeltas(t *testing.T) {
	as1 := mustTestASN(t, "65001")
	as2 := mustTestASN(t, "65002")

	var emitDash func(PushData)
	dashReady := make(chan struct{})
	initialSnap := mustMarshalJSON(t, DashboardSnapshot{
		RouterID:         "192.0.2.1",
		LocalAS:          as1,
		PeersConfigured:  1,
		PeersEstablished: 0,
		Peers: []DashboardPeer{
			{Name: "edge1", Address: "192.0.2.2", RemoteAS: as2, State: "active"},
		},
	})

	backend := &stubBackend{
		schemaFn: func(_ context.Context, _ SchemaGetRequest) (SchemaGetResponse, error) {
			cmds := make([]CommandDescriptor, 0, 20)
			for i := range 20 {
				cmds = append(cmds, CommandDescriptor{
					Path:      "show bgp peer " + strconv.Itoa(i),
					ShortHelp: "Display peer state and statistics",
				})
			}
			return SchemaGetResponse{SchemaHash: "hash-v1", Commands: cmds}, nil
		},
		execFn: func(_ context.Context, req CmdExecRequest) (CmdExecResponse, error) {
			return CmdExecResponse{Status: "done", Text: "executed: " + req.Line}, nil
		},
		completeFn: func(_ context.Context, req CmdCompleteRequest) (CmdCompleteResponse, error) {
			return CmdCompleteResponse{
				Candidates: []CompletionItem{{Text: "edge1", Group: "peer"}},
			}, nil
		},
		historyFn: func(_ context.Context, _ CmdHistoryRequest) (CmdHistoryResponse, error) {
			return CmdHistoryResponse{Entries: []string{"show bgp"}}, nil
		},
		streams: &stubStreamOpener{
			openFn: func(_ context.Context, _ uint64, _ StreamOpenRequest, emit func(PushData), _ func(PushEnd)) (StreamHandle, jsonSnapshot, error) {
				emitDash = emit
				close(dashReady)
				return newTestStreamHandle(), initialSnap, nil
			},
		},
	}

	serverConn, clientConn := net.Pipe()
	srv, err := NewServerSession(serverConn, backend)
	if err != nil {
		t.Fatalf("NewServerSession: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Run(ctx)
	}()

	cli, err := NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("NewClientSession: %v", err)
	}
	defer func() {
		if closeErr := cli.Close(); closeErr != nil {
			t.Errorf("cli.Close: %v", closeErr)
		}
		if srvErr := <-srvDone; srvErr != nil {
			t.Errorf("ServerSession.Run: %v", srvErr)
		}
	}()

	helloResp, err := cli.Hello(t.Context(), HelloRequest{ProtocolVersion: ProtocolVersion, Gzip: true})
	if err != nil || helloResp.User != "operator" {
		t.Fatalf("Hello = (%+v, %v)", helloResp, err)
	}
	if helloResp.ServerVersion != version.Release() {
		t.Fatalf("Hello.ServerVersion = %q, want %q", helloResp.ServerVersion, version.Release())
	}

	schemaResp, err := cli.SchemaGet(t.Context(), SchemaGetRequest{Gzip: true})
	if err != nil || schemaResp.SchemaHash != "hash-v1" || len(schemaResp.Commands) != 20 {
		t.Fatalf("SchemaGet = (%+v, %v)", schemaResp, err)
	}

	execResp, err := cli.CmdExec(t.Context(), CmdExecRequest{Line: "show bgp"})
	if err != nil || execResp.Text != "executed: show bgp" {
		t.Fatalf("CmdExec = (%+v, %v)", execResp, err)
	}

	compResp, err := cli.CmdComplete(t.Context(), CmdCompleteRequest{Line: "show bgp peer "})
	if err != nil || len(compResp.Candidates) != 1 || compResp.Candidates[0].Text != "edge1" {
		t.Fatalf("CmdComplete = (%+v, %v)", compResp, err)
	}

	histResp, err := cli.CmdHistory(t.Context(), CmdHistoryRequest{Limit: 10})
	if err != nil || len(histResp.Entries) != 1 || histResp.Entries[0] != "show bgp" {
		t.Fatalf("CmdHistory = (%+v, %v)", histResp, err)
	}

	pingResp, err := cli.Ping(t.Context(), PingRequest{TimestampMs: 12345})
	if err != nil || pingResp.TimestampMs != 12345 || pingResp.ServerTimeMs == 0 {
		t.Fatalf("Ping = (%+v, %v)", pingResp, err)
	}

	dashStream, _, err := cli.StreamOpen(t.Context(), StreamOpenRequest{Kind: StreamKindDashboard})
	if err != nil {
		t.Fatalf("StreamOpen dashboard: %v", err)
	}
	<-dashReady

	// Emit identical snapshot first (must be suppressed), then transition peer to established.
	emitDash(PushData{Payload: initialSnap})
	updatedSnap := mustMarshalJSON(t, DashboardSnapshot{
		RouterID:         "192.0.2.1",
		LocalAS:          as1,
		PeersConfigured:  1,
		PeersEstablished: 1,
		Peers: []DashboardPeer{
			{Name: "edge1", Address: "192.0.2.2", RemoteAS: as2, State: "established"},
		},
	})
	emitDash(PushData{Payload: updatedSnap})

	pushData, ok, err := dashStream.Recv(t.Context())
	if err != nil || !ok {
		t.Fatalf("Recv dashboard delta = (%+v, %v, %v)", pushData, ok, err)
	}
	snap, err := dashStream.ApplyDashboard(pushData)
	if err != nil {
		t.Fatalf("ApplyDashboard: %v", err)
	}
	if snap.PeersEstablished != 1 || len(snap.Peers) != 1 || snap.Peers[0].State != "established" {
		t.Fatalf("applied dashboard snapshot = %+v", snap)
	}
}
