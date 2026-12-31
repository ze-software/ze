// Design: docs/architecture/api/ipc_protocol.md -- remote delta views, dropped badges, AI deltas, and local confirm ticks
// Design: docs/architecture/ai-assistant.md -- remote AI prompt and chat event stream mapping

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
)

type testStreamRecord struct {
	req    protocol.StreamOpenRequest
	emit   func(protocol.PushData)
	end    func(protocol.PushEnd)
	closed chan struct{}
	once   sync.Once
}

func (r *testStreamRecord) Close() error {
	r.once.Do(func() {
		close(r.closed)
	})
	return nil
}

type remoteViewsMockBackend struct {
	mu               sync.Mutex
	lines            []string
	baseline         []string
	gen              uint64
	confirmPending   bool
	confirmRemainSec int
	confirmDeadline  int64
	confirmActioned  string

	helloCalls  atomic.Int32
	execCalls   atomic.Int32
	enterCalls  atomic.Int32
	streamOpens map[string]int
	openCh      chan *testStreamRecord
	initialDash protocol.DashboardSnapshot
	initialConf []byte
	rejectOpen  map[string]error
}

func newRemoteViewsMockBackend() *remoteViewsMockBackend {
	return &remoteViewsMockBackend{
		lines:       []string{"system {", "  host-name edge-01;", "}"},
		baseline:    []string{"system {", "  host-name edge-01;", "}"},
		gen:         1,
		streamOpens: make(map[string]int),
		openCh:      make(chan *testStreamRecord, 16),
		rejectOpen:  make(map[string]error),
	}
}

func (b *remoteViewsMockBackend) Hello(context.Context, protocol.HelloRequest) (protocol.HelloResponse, error) {
	b.helloCalls.Add(1)
	b.mu.Lock()
	pending := b.confirmPending
	remain := b.confirmRemainSec
	b.mu.Unlock()

	bundle := protocol.SchemaGetResponse{}
	hash, _ := ComputeSchemaBundleHash(bundle)
	return protocol.HelloResponse{
		ProtocolVersion:     protocol.ProtocolVersion,
		User:                "operator",
		SchemaHash:          hash,
		SchemaMatch:         true,
		LoginMode:           "operational",
		CanConfig:           true,
		CanConfigEdit:       true,
		ConfirmPending:      pending,
		ConfirmRemainingSec: remain,
		AIAvailable:         true,
		SessionID:           "operator@ssh#views",
	}, nil
}

func (b *remoteViewsMockBackend) SchemaGet(context.Context, protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	bundle := protocol.SchemaGetResponse{}
	hash, _ := ComputeSchemaBundleHash(bundle)
	bundle.SchemaHash = hash
	return bundle, nil
}

func (b *remoteViewsMockBackend) ExecCommand(_ context.Context, req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	b.execCalls.Add(1)
	if req.Line == "configure" || req.Line == cmdEdit {
		return protocol.CmdExecResponse{ChangedMode: cmdConfigure}, nil
	}
	return protocol.CmdExecResponse{Status: "ok", Text: "ok"}, nil
}

func (b *remoteViewsMockBackend) Complete(context.Context, protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	return protocol.CmdCompleteResponse{}, nil
}

func (b *remoteViewsMockBackend) History(context.Context, protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	return protocol.CmdHistoryResponse{}, nil
}

func (b *remoteViewsMockBackend) Editor() protocol.EditorController { return b }
func (b *remoteViewsMockBackend) Streams() protocol.StreamOpener    { return b }

func (b *remoteViewsMockBackend) Enter(context.Context, protocol.ConfigEnterRequest) (protocol.ConfigEnterResponse, error) {
	b.enterCalls.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	return protocol.ConfigEnterResponse{
		SessionID:           "operator@ssh#views",
		Generation:          b.gen,
		BaselineHash:        protocol.HashLines(b.lines),
		Lines:               slices.Clone(b.lines),
		ConfirmPending:      b.confirmPending,
		ConfirmDeadlineUnix: b.confirmDeadline,
	}, nil
}

func (b *remoteViewsMockBackend) Exec(_ context.Context, req protocol.ConfigExecRequest) (protocol.ConfigExecResponse, error) {
	b.execCalls.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.confirmActioned = req.Line
	if req.Line == "commit confirmed 45" {
		b.confirmPending = true
		b.confirmRemainSec = 45
		b.confirmDeadline = time.Now().Add(45 * time.Second).Unix()
	}
	return protocol.ConfigExecResponse{
		Generation: b.gen,
		Feedback:   "ok",
	}, nil
}

func (b *remoteViewsMockBackend) Tree(context.Context, protocol.ConfigTreeRequest) (protocol.ConfigTreeResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return protocol.ConfigTreeResponse{
		Generation:   b.gen,
		BaselineHash: protocol.HashLines(b.lines),
		Lines:        slices.Clone(b.lines),
	}, nil
}

func (b *remoteViewsMockBackend) Exit(context.Context, protocol.ConfigExitRequest) (protocol.ConfigExitResponse, error) {
	return protocol.ConfigExitResponse{Exited: true}, nil
}

func (b *remoteViewsMockBackend) OpenStream(
	_ context.Context,
	_ uint64,
	req protocol.StreamOpenRequest,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	b.mu.Lock()
	if rej := b.rejectOpen[req.Kind]; rej != nil {
		b.mu.Unlock()
		return nil, nil, rej
	}
	b.streamOpens[req.Kind]++
	var snap []byte
	switch req.Kind {
	case protocol.StreamKindDashboard:
		raw, _ := json.Marshal(b.initialDash)
		snap = raw
	case protocol.StreamKindConfirm:
		snap = slices.Clone(b.initialConf)
	}
	b.mu.Unlock()

	rec := &testStreamRecord{
		req:    req,
		emit:   emit,
		end:    end,
		closed: make(chan struct{}),
	}
	b.openCh <- rec
	return rec, snap, nil
}

func (b *remoteViewsMockBackend) awaitOpen(t *testing.T, kind string) *testStreamRecord {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case rec := <-b.openCh:
			if rec.req.Kind == kind {
				return rec
			}
		case <-timeout:
			t.Fatalf("timed out waiting for stream.open kind=%s", kind)
			return nil
		}
	}
}

func (b *remoteViewsMockBackend) openCount(kind string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.streamOpens[kind]
}

// VALIDATES: Phase 4a remote delta views & confirm tracker:
//  1. Dashboard receives initial snapshot + incremental DashboardDelta updates over
//     one StreamKindDashboard with 0 extra RPCs, ticks locally, and calls StreamClose on exit.
//  2. Ping, traceroute, and monitor streams decode {"line":...}, surface dropped > 0
//     notices/badges, and call StreamClose on Esc/q exit.
//  3. AI prompt and chat streams map text-delta/tool-start/tool-result/error/done
//     events and PushEnd errors cleanly and call StreamClose on cancel.
//  4. remoteConfirmTracker opens StreamKindConfirm, ticks confirmSecondsLeft locally
//     every 1s from deadline with 0 polling RPCs, updates on !<sid> data, closes on
//     pending=false, and surfaces revert-failed errors.
//
// PREVENTS: Per-poll RPC regressions on dashboard/confirm, dropped-event silence on
// ping/traceroute/monitor, AI streaming event loss, or leaked !<sid> streams on exit.
func TestRemoteViewsApplyDeltasAndConfirmTicks(t *testing.T) {
	t.Run("dashboard_delta_zero_extra_rpcs_and_stream_close", func(t *testing.T) {
		backend := newRemoteViewsMockBackend()
		backend.initialDash = protocol.DashboardSnapshot{
			RouterID:         "192.0.2.1",
			LocalAS:          asn.Of(65001),
			Uptime:           "1h",
			PeersConfigured:  1,
			PeersEstablished: 1,
			Peers: []protocol.DashboardPeer{
				{
					Name:            "edge1",
					Address:         "192.0.2.10",
					RemoteAS:        asn.Of(65100),
					State:           "Established",
					RoutesReceived:  10,
					RoutesAccepted:  10,
					UpdatesReceived: 5,
				},
			},
		}

		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "operational",
			TermCols:       100,
			TermRows:       30,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()
		m.textInput.SetValue("monitor bgp")
		nextM, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
		m = mustModel(t, nextM)
		require.NotNil(t, m.activeDashboard())
		require.NotNil(t, cmd)

		stream := backend.awaitOpen(t, protocol.StreamKindDashboard)
		require.Equal(t, 1, backend.openCount(protocol.StreamKindDashboard))

		nextM, _ = m.Update(cmd())
		m = mustModel(t, nextM)
		require.NotNil(t, m.activeDashboard().snapshot)
		require.Len(t, m.activeDashboard().snapshot.Peers, 1)
		assert.Equal(t, uint32(5), m.activeDashboard().snapshot.Peers[0].UpdatesReceived)

		execBefore := backend.execCalls.Load()
		opensBefore := backend.openCount(protocol.StreamKindDashboard)

		deltaBytes, err := json.Marshal(protocol.DashboardDelta{
			RouterID:         "192.0.2.1",
			LocalAS:          asn.Of(65001),
			Uptime:           "1h2s",
			PeersConfigured:  2,
			PeersEstablished: 2,
			ChangedPeers: []protocol.DashboardPeer{
				{
					Name:            "edge1",
					Address:         "192.0.2.10",
					RemoteAS:        asn.Of(65100),
					State:           "Established",
					RoutesReceived:  42,
					RoutesAccepted:  40,
					UpdatesReceived: 25,
				},
				{
					Name:            "edge2",
					Address:         "192.0.2.11",
					RemoteAS:        asn.Of(65200),
					State:           "Established",
					RoutesReceived:  7,
					RoutesAccepted:  7,
					UpdatesReceived: 3,
				},
			},
		})
		require.NoError(t, err)
		stream.emit(protocol.PushData{Payload: deltaBytes})

		require.Eventually(t, func() bool {
			_, tickCmd := m.Update(dashboardTickMsg{})
			if tickCmd == nil {
				return false
			}
			nextM, _ = m.Update(tickCmd())
			m = mustModel(t, nextM)
			ds := m.activeDashboard()
			return ds != nil && ds.snapshot != nil && len(ds.snapshot.Peers) == 2 && ds.snapshot.Peers[0].UpdatesReceived == 25
		}, 2*time.Second, 15*time.Millisecond)

		assert.Equal(t, execBefore, backend.execCalls.Load(), "dashboard ticks must issue 0 exec RPCs")
		assert.Equal(t, opensBefore, backend.openCount(protocol.StreamKindDashboard), "dashboard ticks must not re-open streams")

		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'q', Text: "q"}))
		m = mustModel(t, nextM)
		assert.Nil(t, m.activeView)

		select {
		case <-stream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("leaving dashboard view did not call stream.close")
		}
	})

	t.Run("ping_traceroute_monitor_dropped_badges_and_stream_close", func(t *testing.T) {
		registerFixtureMonitors(t, "monitor bgp")

		backend := newRemoteViewsMockBackend()
		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "operational",
			TermCols:       100,
			TermRows:       30,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()

		// 1. Ping stream with dropped events.
		m.textInput.SetValue("monitor ping 192.0.2.1")
		nextM, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
		m = mustModel(t, nextM)
		require.NotNil(t, m.activePing())
		pingStream := backend.awaitOpen(t, protocol.StreamKindPing)

		pingStream.emit(protocol.PushData{
			Dropped: 3,
			Payload: json.RawMessage(`{"line":"  seq=1  rtt=1.500ms"}`),
		})
		require.Eventually(t, func() bool {
			nextM, _ = m.Update(pingPollMsg{})
			m = mustModel(t, nextM)
			ps := m.activePing()
			return ps != nil && ps.stats.sent >= 1 && ps.stats.dropped == 3
		}, 2*time.Second, 15*time.Millisecond)
		assert.Contains(t, m.renderPingMonitor(), "[dropped 3 events]")

		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'q', Text: "q"}))
		m = mustModel(t, nextM)
		assert.Nil(t, m.activeView)
		select {
		case <-pingStream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("leaving ping view did not call stream.close")
		}

		// 2. Traceroute stream with dropped events.
		m.textInput.SetValue("monitor traceroute 192.0.2.1")
		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
		m = mustModel(t, nextM)
		require.NotNil(t, m.activeTraceroute())
		trStream := backend.awaitOpen(t, protocol.StreamKindTraceroute)

		trStream.emit(protocol.PushData{
			Dropped: 2,
			Payload: json.RawMessage(`{"line":"  1  192.0.2.1  0.800 ms"}`),
		})
		require.Eventually(t, func() bool {
			nextM, _ = m.Update(traceroutePollMsg{})
			m = mustModel(t, nextM)
			ts := m.activeTraceroute()
			return ts != nil && ts.dropped == 2 && len(ts.hops) >= 1
		}, 2*time.Second, 15*time.Millisecond)
		assert.Contains(t, m.renderTraceroute(), "[dropped 2 events]")

		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'q', Text: "q"}))
		m = mustModel(t, nextM)
		assert.Nil(t, m.activeView)
		select {
		case <-trStream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("leaving traceroute view did not call stream.close")
		}

		// 3. Monitor stream with dropped events notice.
		m.textInput.SetValue("monitor bgp peer 192.0.2.1")
		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
		m = mustModel(t, nextM)
		require.True(t, m.IsMonitoring())
		monStream := backend.awaitOpen(t, protocol.StreamKindMonitor)

		monStream.emit(protocol.PushData{
			Dropped: 5,
			Payload: json.RawMessage(`{"line":"peer 192.0.2.1 Established"}`),
		})
		require.Eventually(t, func() bool {
			nextM, _ = m.Update(monitorPollMsg{})
			m = mustModel(t, nextM)
			content := m.ViewportContent()
			return content != "" &&
				containsAll(content, "[dropped 5 events]", "peer 192.0.2.1 Established")
		}, 2*time.Second, 15*time.Millisecond)

		nextM, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
		m = mustModel(t, nextM)
		assert.False(t, m.IsMonitoring())
		select {
		case <-monStream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("stopping monitor did not call stream.close")
		}
	})

	t.Run("ai_prompt_chat_deltas_and_cancel_stream_close", func(t *testing.T) {
		backend := newRemoteViewsMockBackend()
		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "operational",
			TermCols:       100,
			TermRows:       30,
			AIEnabled:      true,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		m := sess.Model()
		rawAI, hasAI := m.ViewFactory(ViewKeyAI)
		require.True(t, hasAI)
		aiFactory, ok := rawAI.(AIFactory)
		require.True(t, ok)

		rawChat, hasChat := m.ViewFactory(ViewKeyAIChat)
		require.True(t, hasChat)
		chatFactory, ok := rawChat.(AIChatFactory)
		require.True(t, ok)

		// Stream normal AI delta events to completion.
		var gotEvents []AIEvent
		errCh := make(chan error, 1)
		aiRunner := newAITestCall(aiFactory, t.Context(), "check bgp peers", func(ev AIEvent) {
			gotEvents = append(gotEvents, ev)
		}, errCh)
		go aiRunner.run()

		aiStream := backend.awaitOpen(t, protocol.StreamKindAI)
		assert.Equal(t, "request ai prompt check bgp peers", aiStream.req.Command)
		aiStream.emit(protocol.PushData{Payload: json.RawMessage(`{"kind":"tool-start","tool":"show_bgp","text":"running"}`)})
		aiStream.emit(protocol.PushData{Payload: json.RawMessage(`{"kind":"tool-result","tool":"show_bgp","text":"ok"}`)})
		aiStream.emit(protocol.PushData{Payload: json.RawMessage(`{"kind":"text-delta","text":"All peers healthy."}`)})
		aiStream.emit(protocol.PushData{Payload: json.RawMessage(`{"kind":"done","text":""}`)})
		aiStream.end(protocol.PushEnd{Reason: "eof"})

		require.NoError(t, <-errCh)
		require.Len(t, gotEvents, 4)
		assert.Equal(t, AIEventToolStart, gotEvents[0].Kind)
		assert.Equal(t, "show_bgp", gotEvents[0].ToolName)
		assert.Equal(t, AIEventToolResult, gotEvents[1].Kind)
		assert.Equal(t, AIEventTextDelta, gotEvents[2].Kind)
		assert.Equal(t, "All peers healthy.", gotEvents[2].Text)
		assert.Equal(t, AIEventDone, gotEvents[3].Kind)

		// AI chat stream propagates PushEnd.Error and sends stream.close on cancel.
		chatCtx, cancelChat := context.WithCancel(t.Context())
		chatErrCh := make(chan error, 1)
		var chatMu sync.Mutex
		var chatEvents []AIEvent
		chatRunner := newAIChatTestCall(chatFactory, chatCtx, []AIMessage{{Role: "user", Content: "hi"}}, "status?", func(ev AIEvent) {
			chatMu.Lock()
			chatEvents = append(chatEvents, ev)
			chatMu.Unlock()
		}, chatErrCh)
		go chatRunner.run()

		chatStream := backend.awaitOpen(t, protocol.StreamKindAI)
		assert.Contains(t, chatStream.req.Command, "request ai chat ")
		assert.Contains(t, chatStream.req.Command, "status?")
		chatStream.emit(protocol.PushData{Payload: json.RawMessage(`{"kind":"text-delta","text":"partial"}`)})
		require.Eventually(t, func() bool {
			chatMu.Lock()
			n := len(chatEvents)
			chatMu.Unlock()
			return n == 1
		}, 2*time.Second, 10*time.Millisecond)
		cancelChat()

		chatErr := <-chatErrCh
		require.Error(t, chatErr)
		select {
		case <-chatStream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("canceled AI chat stream did not call stream.close")
		}

		// PushEnd with OperErrPayload propagates error cleanly.
		errCh2 := make(chan error, 1)
		aiRunner2 := newAITestCall(aiFactory, t.Context(), "fail", nil, errCh2)
		go aiRunner2.run()
		errStream := backend.awaitOpen(t, protocol.StreamKindAI)
		errStream.end(protocol.PushEnd{
			Reason: "error",
			Error: &protocol.OperErrPayload{
				Problem: "AI backend unavailable",
				Why:     "model key not configured",
				Fix:     "configure ai key",
			},
		})
		endErr := <-errCh2
		var opErr *opererr.Error
		require.ErrorAs(t, endErr, &opErr)
		assert.Contains(t, opErr.Error(), "AI backend unavailable")
	})

	t.Run("confirm_countdown_local_ticks_and_push_updates", func(t *testing.T) {
		baseNow := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		backend := newRemoteViewsMockBackend()
		backend.confirmPending = true
		backend.confirmRemainSec = 45
		initialDeadline := baseNow.Add(45 * time.Second).Unix()
		snapRaw, _ := json.Marshal(remoteConfirmStreamPayload{
			Pending:      true,
			RemainingSec: 45,
			DeadlineUnix: initialDeadline,
			User:         "operator",
		})
		backend.initialConf = snapRaw

		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "operational",
			TermCols:       100,
			TermRows:       30,
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })

		confStream := backend.awaitOpen(t, protocol.StreamKindConfirm)

		var fakeNowMu sync.Mutex
		fakeNow := baseNow
		sess.confirm.mu.Lock()
		sess.confirm.nowFn = func() time.Time {
			fakeNowMu.Lock()
			defer fakeNowMu.Unlock()
			return fakeNow
		}
		sess.confirm.mu.Unlock()

		m := sess.Model()
		require.True(t, m.confirmTimerActive)

		execBefore := backend.execCalls.Load()
		enterBefore := backend.enterCalls.Load()
		helloBefore := backend.helloCalls.Load()

		// Advance clock 3 seconds and tick locally: 0 RPCs.
		fakeNowMu.Lock()
		fakeNow = baseNow.Add(3 * time.Second)
		fakeNowMu.Unlock()
		nextM, tickCmd := m.Update(confirmCountdownMsg{})
		m = mustModel(t, nextM)
		require.NotNil(t, tickCmd)
		assert.Equal(t, 42, m.confirmSecondsLeft)
		assert.Equal(t, contract.ConfirmWithin(42), m.statusMessage)
		assert.Equal(t, execBefore, backend.execCalls.Load())
		assert.Equal(t, enterBefore, backend.enterCalls.Load())
		assert.Equal(t, helloBefore, backend.helloCalls.Load())
		assert.Equal(t, 1, backend.openCount(protocol.StreamKindConfirm))

		// !<sid> data extends deadline to 90s from fakeNow.
		extendedDeadline := fakeNow.Add(90 * time.Second).Unix()
		extPayload, _ := json.Marshal(remoteConfirmStreamPayload{
			Pending:      true,
			DeadlineUnix: extendedDeadline,
			User:         "operator",
		})
		confStream.emit(protocol.PushData{Payload: extPayload})
		require.Eventually(t, func() bool {
			return sess.confirm.secondsLeft() == 90
		}, 2*time.Second, 10*time.Millisecond)

		nextM, _ = m.Update(confirmCountdownMsg{})
		m = mustModel(t, nextM)
		assert.Equal(t, 90, m.confirmSecondsLeft)
		assert.Equal(t, contract.ConfirmWithin(90), m.statusMessage)

		// !<sid> data closes window when another session accepts/aborts.
		closedPayload, _ := json.Marshal(remoteConfirmStreamPayload{
			Pending: false,
		})
		confStream.emit(protocol.PushData{Payload: closedPayload})
		require.Eventually(t, func() bool {
			return !sess.confirm.Snapshot().pending
		}, 2*time.Second, 10*time.Millisecond)

		nextM, _ = m.Update(confirmCountdownMsg{})
		m = mustModel(t, nextM)
		assert.False(t, m.confirmTimerActive)
		assert.Equal(t, 0, m.confirmSecondsLeft)
		assert.Equal(t, contract.CommitClosedElsewhere, m.statusMessage)
		select {
		case <-confStream.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("confirm window close did not call stream.close")
		}

		// Re-open confirm via commit confirmed and verify revert-failed push frame.
		err = sess.confirm.Open(t.Context(), 30, fakeNow.Add(30*time.Second).Unix())
		require.NoError(t, err)
		confStream2 := backend.awaitOpen(t, protocol.StreamKindConfirm)
		m.confirmTimerActive = true
		m.confirmSecondsLeft = 30

		revertPayload, _ := json.Marshal(remoteConfirmStreamPayload{
			Pending:      false,
			RevertFailed: true,
		})
		confStream2.emit(protocol.PushData{Payload: revertPayload})
		require.Eventually(t, func() bool {
			return sess.confirm.Snapshot().revertFailed
		}, 2*time.Second, 10*time.Millisecond)

		nextM, _ = m.Update(confirmCountdownMsg{})
		m = mustModel(t, nextM)
		assert.False(t, m.confirmTimerActive)
		require.Error(t, m.err)
		require.Error(t, m.windowWatch.revertFailed)
		assert.True(t, errors.Is(m.err, m.windowWatch.revertFailed))
	})
}

type aiTestCall struct {
	factory AIFactory
	ctx     context.Context
	prompt  string
	emit    func(AIEvent)
	errCh   chan<- error
}

func newAITestCall(f AIFactory, ctx context.Context, prompt string, emit func(AIEvent), errCh chan<- error) *aiTestCall {
	return &aiTestCall{factory: f, ctx: ctx, prompt: prompt, emit: emit, errCh: errCh}
}

func (c *aiTestCall) run() {
	c.errCh <- c.factory(c.ctx, c.prompt, AICandidateOps{}, c.emit)
}

type aiChatTestCall struct {
	factory AIChatFactory
	ctx     context.Context
	history []AIMessage
	prompt  string
	emit    func(AIEvent)
	errCh   chan<- error
}

func newAIChatTestCall(f AIChatFactory, ctx context.Context, history []AIMessage, prompt string, emit func(AIEvent), errCh chan<- error) *aiChatTestCall {
	return &aiChatTestCall{factory: f, ctx: ctx, history: history, prompt: prompt, emit: emit, errCh: errCh}
}

func (c *aiChatTestCall) run() {
	c.errCh <- c.factory(c.ctx, c.history, c.prompt, AICandidateOps{}, c.emit)
}

func containsAll(s string, needles ...string) bool {
	for _, needle := range needles {
		if !strings.Contains(s, needle) {
			return false
		}
	}
	return true
}
