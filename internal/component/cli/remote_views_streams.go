// Design: docs/architecture/api/ipc_protocol.md -- ze-cli v1 multiplexed !<sid> delta views and confirm stream.
// Design: docs/architecture/ai-assistant.md -- remote AI prompt and chat streaming over ze-cli.
// Overview: remote_views.go -- remote stream tracking, live-view admission, and dashboard/ping/traceroute/monitor factories.
// Related: remote_session.go -- wires AI factories and remoteConfirmTracker.
// Related: model_ai.go, model_ai_chat.go, model_load.go.

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func newTrackedAIFactory(baseCtx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) AIFactory {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return func(ctx context.Context, prompt string, _ AICandidateOps, emit func(AIEvent)) error {
		if ctx == nil {
			ctx = baseCtx
		}
		var cmdBuf textbuf.Buffer
		cmdBuf.Str(commandRequestAI).Byte(' ').Str(strings.TrimSpace(prompt))
		return runRemoteAIStream(ctx, sess, tracker, cmdBuf.String(), emit)
	}
}

func newTrackedAIChatFactory(baseCtx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) AIChatFactory {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return func(ctx context.Context, history []AIMessage, prompt string, _ AICandidateOps, emit func(AIEvent)) error {
		if ctx == nil {
			ctx = baseCtx
		}
		cmdLine := formatRemoteAIChatCommand(history, prompt)
		return runRemoteAIStream(ctx, sess, tracker, cmdLine, emit)
	}
}

func formatRemoteAIChatCommand(history []AIMessage, prompt string) string {
	var tb textbuf.Buffer
	tb.Str(commandRequestAIChat)
	trimmedPrompt := strings.TrimSpace(prompt)
	if len(history) == 0 {
		if trimmedPrompt != "" {
			tb.Byte(' ').Str(trimmedPrompt)
		}
		return tb.String()
	}
	tb.Str(" Conversation history:\n")
	for _, msg := range history {
		tb.Str(string(msg.Role)).Str(": ").Str(msg.Content).Byte('\n')
	}
	if trimmedPrompt != "" {
		tb.Str("user: ").Str(trimmedPrompt)
	}
	return tb.String()
}

func runRemoteAIStream(
	ctx context.Context,
	sess *protocol.ClientSession,
	tracker *remoteStreamTracker,
	cmdLine string,
	emit func(AIEvent),
) error {
	if sess == nil {
		return opererr.New(
			"ze-cli protocol client is missing",
			"cannot open an AI stream without an active ze-cli connection",
			"ze ssh",
		)
	}
	stream, _, err := sess.StreamOpen(ctx, protocol.StreamOpenRequest{
		Kind:    protocol.StreamKindAI,
		Command: cmdLine,
	})
	if err != nil {
		return err
	}

	streamEnded := false
	var seq uint64
	closeFn := sync.OnceFunc(func() {
		tracker.unregister(seq)
		if !streamEnded {
			closeRemoteStream(sess, stream.StreamID())
		}
	})
	seq = tracker.register(protocol.StreamKindAI, closeFn)
	defer closeFn()

	var firstErr error
	for {
		data, ok, recvErr := stream.Recv(ctx)
		if recvErr != nil {
			return recvErr
		}
		if !ok {
			streamEnded = true
			if endInfo, hasEnd := stream.EndInfo(); hasEnd && endInfo.Error != nil {
				return protocol.PayloadToOperErr(endInfo.Error)
			}
			return firstErr
		}

		ev, hasEvent := decodeRemoteAIEvent(data.Payload)
		if !hasEvent {
			continue
		}
		if ev.Kind == AIEventError && ev.Err != nil && firstErr == nil {
			firstErr = ev.Err
		}
		if emit != nil {
			emit(ev)
		}
	}
}

const aiEventKindError = "error"

func decodeRemoteAIEvent(raw json.RawMessage) (AIEvent, bool) {
	if len(raw) == 0 {
		return AIEvent{}, false
	}
	var payload struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return AIEvent{}, false
	}
	switch payload.Kind {
	case "text-delta":
		return AIEvent{Kind: AIEventTextDelta, Text: payload.Text}, true
	case "tool-start":
		return AIEvent{Kind: AIEventToolStart, ToolName: payload.Tool, Text: payload.Text}, true
	case "tool-result":
		return AIEvent{Kind: AIEventToolResult, ToolName: payload.Tool, Text: payload.Text}, true
	case aiEventKindError:
		var err error
		if payload.Text != "" {
			err = errors.New(payload.Text)
		}
		return AIEvent{Kind: AIEventError, Text: payload.Text, Err: err}, true
	case "done":
		return AIEvent{Kind: AIEventDone, Text: payload.Text}, true
	default:
		return AIEvent{}, false
	}
}

type remoteConfirmState struct {
	open         bool
	pending      bool
	deadline     time.Time
	user         string
	revertFailed bool
	keepFailed   bool // the store refused to make a monitored commit permanent
	endStatus    string
	// line is the daemon's own status line for this viewer, and own says that
	// the viewer started the window.
	line string
	own  bool
	// monitored says that the window is a monitored commit. seen says that the
	// daemon reported the window open on this stream, so its end is news.
	monitored bool
	seen      bool
	// heartbeatsElsewhere says that heartbeats were missing here when the last push
	// arrived. The push shows that the connection works, so the heartbeats go to
	// another session, or the daemon needs no more of them.
	heartbeatsElsewhere bool
}

// drawnAsMonitored says that the message area draws the window as this user's
// monitored commit (Model.monitoredView), so nothing writes it on the status line. A
// window whose end failed is not drawn so: no heartbeat decides it any more.
func (s remoteConfirmState) drawnAsMonitored() bool {
	return s.pending && s.monitored && s.own && !s.revertFailed && !s.keepFailed
}

// status is the line the feedback row shows while the window is open. Only its
// owner can answer the window, so only the owner reads the local countdown:
// every other viewer reads whose window it is, in the daemon's words. A keep that
// failed is in the daemon's words for everyone.
func (s remoteConfirmState) status(seconds int) string {
	if s.keepFailed {
		return s.line
	}
	if s.line != "" && !s.own {
		return s.line
	}
	if s.monitored {
		return contract.MonitoredOpen(int64(seconds))
	}
	return contract.ConfirmWithin(int64(seconds))
}

type remoteConfirmStreamPayload struct {
	Pending      bool   `json:"pending"`
	RemainingSec int    `json:"remaining-sec"`
	DeadlineUnix int64  `json:"deadline-unix"`
	User         string `json:"user"`
	RevertFailed bool   `json:"revert-failed"`
	Line         string `json:"line"`
	Own          bool   `json:"own"`
	Monitored    bool   `json:"monitored"`
	KeepFailed   bool   `json:"keep-failed"`
}

// remoteConfirmTracker maintains local confirmed-commit countdown state over a
// single ze-cli StreamKindConfirm push stream with zero polling RPCs.
//
// Safe for concurrent use; caller MUST call Close when the session ends.
type remoteConfirmTracker struct {
	mu      sync.Mutex
	ctx     context.Context
	sess    *protocol.ClientSession
	tracker *remoteStreamTracker
	nowFn   func() time.Time
	// heartbeat is RemoteSessionOptions.Heartbeat, set before the first Open.
	heartbeat func() HeartbeatReading

	state  remoteConfirmState
	sid    uint64
	seq    uint64
	cancel context.CancelFunc
	done   chan struct{}
	ended  bool
}

// readHeartbeat answers the heartbeats of this connection, the zero reading when
// nobody reads them.
func (c *remoteConfirmTracker) readHeartbeat() HeartbeatReading {
	if c.heartbeat == nil {
		return HeartbeatReading{}
	}
	return c.heartbeat()
}

func newRemoteConfirmTracker(ctx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) *remoteConfirmTracker {
	if ctx == nil {
		ctx = context.Background()
	}
	return &remoteConfirmTracker{
		ctx:     ctx,
		sess:    sess,
		tracker: tracker,
		nowFn:   time.Now,
	}
}

func (c *remoteConfirmTracker) now() time.Time {
	c.mu.Lock()
	fn := c.nowFn
	c.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func (c *remoteConfirmTracker) Open(ctx context.Context, remainingSec int, deadlineUnix int64) error {
	if c == nil {
		return nil
	}
	if c.sess == nil {
		return nil
	}
	if ctx == nil {
		ctx = c.ctx
	}

	c.mu.Lock()
	// A stream that is still open over a window that ended knows nothing of a new one
	// until its next push, so the new window gets a stream of its own.
	over := c.state.open && !c.state.pending && !c.state.revertFailed
	if c.state.open && !over {
		c.seedTimingLocked(remainingSec, deadlineUnix)
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	if over {
		c.Close()
	}

	stream, openResp, err := c.sess.StreamOpen(ctx, protocol.StreamOpenRequest{
		Kind: protocol.StreamKindConfirm,
	})
	if err != nil {
		return err
	}

	streamCtx, cancel := context.WithCancel(c.ctx)
	done := make(chan struct{})

	c.mu.Lock()
	if c.state.open {
		c.seedTimingLocked(remainingSec, deadlineUnix)
		c.mu.Unlock()
		cancel()
		closeRemoteStream(c.sess, stream.StreamID())
		close(done)
		return nil
	}
	c.sid = stream.StreamID()
	c.cancel = cancel
	c.done = done
	c.ended = false
	c.state = remoteConfirmState{
		open:    stream != nil,
		pending: remainingSec > 0 || deadlineUnix > 0,
	}
	c.seedTimingLocked(remainingSec, deadlineUnix)
	if len(openResp.Snapshot) > 0 {
		c.applyPayloadLocked(openResp.Snapshot)
	}
	c.mu.Unlock()

	seq := c.tracker.register(protocol.StreamKindConfirm, c.Close)
	c.mu.Lock()
	c.seq = seq
	c.mu.Unlock()

	go c.run(streamCtx, stream, done, seq)
	return nil
}

func (c *remoteConfirmTracker) seedTimingLocked(remainingSec int, deadlineUnix int64) {
	if deadlineUnix > 0 {
		c.state.deadline = time.Unix(deadlineUnix, 0)
		return
	}
	if remainingSec > 0 && c.state.deadline.IsZero() {
		now := time.Now()
		if c.nowFn != nil {
			now = c.nowFn()
		}
		c.state.deadline = now.Add(time.Duration(remainingSec) * time.Second)
	}
}

func (c *remoteConfirmTracker) applyPayloadLocked(raw json.RawMessage) {
	var payload remoteConfirmStreamPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return
	}
	prevPending := c.state.pending
	c.state.pending = payload.Pending
	c.state.revertFailed = payload.RevertFailed
	c.state.keepFailed = payload.KeepFailed
	c.state.line = payload.Line
	c.state.own = payload.Own
	c.state.monitored = payload.Monitored
	c.state.heartbeatsElsewhere = c.readHeartbeat().Losses > 0
	if payload.Pending {
		c.state.seen = true
		c.state.endStatus = ""
	}
	if payload.User != "" {
		c.state.user = payload.User
	}
	switch {
	case payload.Pending && payload.Monitored:
		// The seconds and not the deadline, because the clock of a laptop and that of
		// a router can differ by more than the whole period.
		now := time.Now()
		if c.nowFn != nil {
			now = c.nowFn()
		}
		c.state.deadline = now.Add(time.Duration(payload.RemainingSec) * time.Second)
	case payload.DeadlineUnix > 0:
		c.state.deadline = time.Unix(payload.DeadlineUnix, 0)
	case payload.RemainingSec > 0:
		now := time.Now()
		if c.nowFn != nil {
			now = c.nowFn()
		}
		c.state.deadline = now.Add(time.Duration(payload.RemainingSec) * time.Second)
	case !payload.Pending:
		c.state.deadline = time.Time{}
	}
	if prevPending && !payload.Pending && !payload.RevertFailed && c.state.endStatus == "" {
		// The daemon says how the window ended: its deadline reverted it, or
		// another session closed it.
		// With no line, a window this stream never saw open says nothing: it ended
		// while the session was cut off, and the editor stream tells how.
		c.state.endStatus = payload.Line
		if payload.Line == "" && c.state.seen {
			c.state.endStatus = contract.CommitClosedElsewhere
		}
	}
}

func (c *remoteConfirmTracker) run(ctx context.Context, stream *protocol.ClientStream, done chan struct{}, seq uint64) {
	defer close(done)
	defer c.tracker.unregister(seq)

	for {
		data, ok, err := stream.Recv(ctx)
		if err != nil {
			c.mu.Lock()
			c.ended = true
			c.state.open = false
			c.mu.Unlock()
			return
		}
		if !ok {
			c.mu.Lock()
			c.ended = true
			if c.state.open && !c.state.revertFailed && c.state.pending {
				c.state.pending = false
				if c.state.endStatus == "" {
					c.state.endStatus = contract.CommitClosedElsewhere
				}
			}
			c.state.open = false
			c.mu.Unlock()
			return
		}
		c.mu.Lock()
		c.applyPayloadLocked(data.Payload)
		c.mu.Unlock()
	}
}

func (c *remoteConfirmTracker) Snapshot() remoteConfirmState {
	if c == nil {
		return remoteConfirmState{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *remoteConfirmTracker) Status() (pending bool, deadlineUnix int64) {
	if c == nil {
		return false, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.state.pending {
		return false, 0
	}
	if c.state.deadline.IsZero() {
		return true, 0
	}
	return true, c.state.deadline.Unix()
}

func (c *remoteConfirmTracker) secondsLeft() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	pending := c.state.pending
	deadline := c.state.deadline
	fn := c.nowFn
	c.mu.Unlock()
	if !pending {
		return 0
	}
	if deadline.IsZero() {
		return 0
	}
	now := time.Now()
	if fn != nil {
		now = fn()
	}
	return max(0, int(deadline.Sub(now)/time.Second))
}

func (c *remoteConfirmTracker) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if !c.state.open && c.done == nil {
		c.state.pending = false
		c.state.deadline = time.Time{}
		c.mu.Unlock()
		return
	}
	cancel := c.cancel
	done := c.done
	sid := c.sid
	seq := c.seq
	ended := c.ended
	c.cancel = nil
	c.done = nil
	c.sid = 0
	c.seq = 0
	c.state.open = false
	c.state.pending = false
	c.state.deadline = time.Time{}
	c.mu.Unlock()

	c.tracker.unregister(seq)
	if cancel != nil {
		cancel()
	}
	if !ended && sid != 0 {
		closeRemoteStream(c.sess, sid)
	}
	if done != nil {
		<-done
	}
}

func (m *Model) handleRemoteConfirmCountdown() tea.Cmd {
	if m.remoteConfirm == nil {
		m.confirmTimerActive = false
		m.confirmSecondsLeft = 0
		return nil
	}

	snap := m.remoteConfirm.Snapshot()
	if snap.revertFailed {
		revertErr := errors.New("confirmed commit auto-revert failed on daemon")
		if snap.monitored {
			revertErr = errors.New(snap.line) // It says what failed and what to type.
		}
		m.confirmTimerActive = false
		m.confirmSecondsLeft = 0
		m.windowWatch.revertFailed = revertErr
		m.windowOutcome = "" // It told of an earlier window.
		m.setError(revertErr)
		m.remoteConfirm.Close()
		return nil
	}
	wasFailing := m.windowWatch.failing
	m.windowWatch.failing = snap.keepFailed
	if !snap.pending {
		m.confirmTimerActive = false
		m.confirmSecondsLeft = 0
		switch {
		case snap.endStatus != "":
			m.showWindowOutcome(snap.endStatus)
		case snap.seen:
			m.showWindowOutcome(contract.CommitClosedElsewhere)
		}
		if backend, ok := m.editorBackend.(*RemoteEditorBackend); ok {
			backend.watch.noteChanged()
		}
		m.remoteConfirm.Close()
		return nil
	}

	secs := 0
	if !snap.deadline.IsZero() {
		secs = max(0, int(snap.deadline.Sub(m.remoteConfirm.now())/time.Second))
	} else if m.confirmSecondsLeft > 0 {
		secs = m.confirmSecondsLeft - 1
	}
	m.confirmSecondsLeft = secs
	line := snap.status(secs)
	if snap.keepFailed {
		m.showWindowOutcome(line)
		return m.tick(time.Second, confirmCountdownMsg{})
	}
	if wasFailing {
		m.windowOutcome = "" // Another commit replaced the window whose end failed.
	}
	if snap.drawnAsMonitored() {
		m.dropWindowCountdown()
	} else {
		m.statusMessage = line
		m.windowCountdown = line
	}
	return m.tick(time.Second, confirmCountdownMsg{})
}
