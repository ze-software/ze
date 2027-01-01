// Design: docs/architecture/api/ipc_protocol.md -- ze-cli transport-agnostic ServerSession.
// Related: session.go -- Backend, EditorController, and StreamOpener interfaces.
// Related: codec.go -- bounded frame decoding and gzip-wrapped encoding.
// Related: delta.go -- config tree delta and dashboard snapshot diffing.
// Related: stream.go -- bounded coalescing and ring-buffered stream workers.

package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	devReleaseLabel    = "dev"
	unknownCommitLabel = "unknown"
)

type candidateSnapshotter interface {
	CandidateLines() []string
}

type serverStream struct {
	sid       uint64
	kind      string
	ctx       context.Context
	cancel    context.CancelFunc
	queue     *streamQueue
	handle    StreamHandle
	ready     chan struct{}
	done      chan struct{}
	dashMu    sync.Mutex
	hasDash   bool
	prevDash  DashboardSnapshot
	closeOnce sync.Once
}

func (ss *serverStream) markReady() {
	ss.closeOnce.Do(func() {
		close(ss.ready)
	})
}

// ServerSession owns one daemon-side ze-cli protocol loop over a bidirectional
// stream.
//
// Safe for concurrent stream push workers; Run MUST be called by one owner.
type ServerSession struct {
	rw                io.ReadWriteCloser
	backend           Backend
	reader            *FrameReader
	writeMu           sync.Mutex
	gzipEnabled       atomic.Bool
	streamsMu         sync.Mutex
	streams           map[uint64]*serverStream
	nextSID           uint64
	wg                sync.WaitGroup
	hasConfigSnapshot bool
	lastConfigLines   []string
	lastConfigGen     uint64
}

// NewServerSession constructs a daemon-side ze-cli session over rw backed by
// backend.
func NewServerSession(rw io.ReadWriteCloser, backend Backend) (*ServerSession, error) {
	if rw == nil {
		return nil, opererr.New(
			"ze-cli session stream is missing",
			"a bidirectional stream is required to serve the ze-cli protocol",
			defaultFixCommand,
		)
	}
	if backend == nil {
		return nil, opererr.New(
			"ze-cli backend is missing",
			"a daemon backend is required to serve ze-cli requests",
			defaultFixCommand,
		)
	}
	return &ServerSession{
		rw:      rw,
		backend: backend,
		reader:  NewFrameReader(rw, MaxControlBytes),
		streams: make(map[uint64]*serverStream),
	}, nil
}

// Run drives the server session until ctx ends, the peer disconnects, or an
// unrecoverable framing error occurs. All active stream workers are drained
// before Run returns.
func (s *ServerSession) Run(ctx context.Context) error {
	if s == nil {
		return errors.New("ze-cli server session is nil")
	}
	if s.rw == nil {
		return errors.New("ze-cli server session stream is missing")
	}
	if s.backend == nil {
		return errors.New("ze-cli server session backend is missing")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	stopCancel := context.AfterFunc(ctx, func() {
		_ = s.rw.Close() //nolint:errcheck // Unblock ReadFrame when session context ends.
	})
	defer func() {
		stopCancel()
		s.stopAllStreams("session-closed")
		s.wg.Wait()
	}()

	for {
		frame, err := s.reader.ReadFrame()
		if err != nil {
			if isPeerDisconnectErr(err) {
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			s.reportFramingError(err)
			if isFatalFramingError(err) {
				return err
			}
			continue
		}
		if err := s.dispatchFrame(ctx, frame); err != nil {
			if isPeerDisconnectErr(err) {
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func isPeerDisconnectErr(err error) bool {
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	return errors.Is(err, net.ErrClosed)
}

func (s *ServerSession) reportFramingError(err error) {
	var fe *FramingError
	if !errors.As(err, &fe) {
		return
	}
	if fe.ID == 0 {
		return
	}
	payload := OperErrToPayload(
		err,
		"the incoming ze-cli control frame violated protocol bounds or syntax",
		defaultFixCommand,
	)
	_ = s.writeError(fe.ID, payload) //nolint:errcheck // Best-effort error notice before closing broken framing.
}

func isFatalFramingError(err error) bool {
	if errors.Is(err, ErrControlTooLarge) {
		return true
	}
	if errors.Is(err, ErrFrameTooLarge) {
		return true
	}
	var fe *FramingError
	if !errors.As(err, &fe) {
		return true
	}
	if fe.ID == 0 {
		return true
	}
	return stringsContainsTruncated(err)
}

func stringsContainsTruncated(err error) bool {
	if err == nil {
		return false
	}
	return bytes.Contains([]byte(err.Error()), []byte("truncated frame"))
}

func (s *ServerSession) dispatchFrame(ctx context.Context, frame Frame) error {
	if frame.Kind != FrameKindRequest {
		if frame.ID > 0 {
			return s.writeOperErr(
				frame.ID,
				"unexpected frame kind on control channel",
				"clients may only send #<id> <method> requests to the ze-cli server",
				defaultFixCommand,
			)
		}
		return ErrMalformedFrame
	}

	switch frame.Verb {
	case MethodHello:
		return s.handleHello(ctx, frame)
	case MethodSchemaGet:
		return s.handleSchemaGet(ctx, frame)
	case MethodCmdExec:
		return s.handleCmdExec(ctx, frame)
	case MethodCmdComplete:
		return s.handleCmdComplete(ctx, frame)
	case MethodCmdHistory:
		return s.handleCmdHistory(ctx, frame)
	case MethodConfigEnter:
		return s.handleConfigEnter(ctx, frame)
	case MethodConfigExec:
		return s.handleConfigExec(ctx, frame)
	case MethodConfigTree:
		return s.handleConfigTree(ctx, frame)
	case MethodConfigExit:
		return s.handleConfigExit(ctx, frame)
	case MethodStreamOpen:
		return s.handleStreamOpen(ctx, frame)
	case MethodStreamClose:
		return s.handleStreamClose(ctx, frame)
	case MethodPing:
		return s.handlePing(frame)
	default:
		var tb textbuf.Buffer
		return s.writeOperErr(
			frame.ID,
			tb.Str(`unknown ze-cli method "`).Str(frame.Verb).Byte('"').String(),
			"the daemon does not implement this ze-cli protocol method",
			defaultFixCommand,
		)
	}
}

func decodeRequest[T any](frame Frame, target *T) error {
	if len(frame.Payload) == 0 {
		return nil
	}
	if err := json.Unmarshal(frame.Payload, target); err != nil {
		return fmt.Errorf("decode %s payload: %w", frame.Verb, err)
	}
	return nil
}

func formatServerVersion() string {
	rel := version.Release()
	if rel == "" {
		rel = devReleaseLabel
	}
	if rel != devReleaseLabel {
		return rel
	}
	commit := version.Commit()
	if commit == "" {
		return rel
	}
	if commit == unknownCommitLabel {
		return rel
	}
	var tb textbuf.Buffer
	return tb.Str(devReleaseLabel).Str(" (").Str(commit).Byte(')').String()
}

func (s *ServerSession) handleHello(ctx context.Context, frame Frame) error {
	var req HelloRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid hello request payload", defaultFixCommand))
	}
	if req.ProtocolVersion != ProtocolVersion {
		srvVer := formatServerVersion()
		var tb textbuf.Buffer
		problem := tb.Str("unsupported ze-cli protocol version: client requested v").
			Int(int64(req.ProtocolVersion)).
			Str(", router supports v").
			Int(int64(ProtocolVersion)).
			Str(" (router runs ze ").
			Str(srvVer).
			Byte(')').
			String()
		tb.Reset()
		if req.ClientVersion == "" {
			tb.Str("client requested ze-cli protocol v")
		} else {
			tb.Str("this client (ze ").Str(req.ClientVersion).Str(") speaks ze-cli protocol v")
		}
		why := tb.Int(int64(req.ProtocolVersion)).
			Str(" while the router runs ze ").
			Str(srvVer).
			Str(" (ze-cli protocol v").
			Int(int64(ProtocolVersion)).
			Byte(')').
			String()
		tb.Reset()
		var fix string
		if rel := version.Release(); rel != "" {
			if rel != devReleaseLabel {
				fix = tb.Str("install ze ").Str(rel).Str(" to use ze cli with this router, or run: ze ssh").String()
			}
		}
		if fix == "" {
			fix = tb.Str("use a ze binary matching ").Str(srvVer).Str(" for ze cli, or run: ze ssh").String()
		}
		oe := opererr.Wrap(ErrUnsupportedProtocolVersion, problem, why, fix)
		return s.writeError(frame.ID, OperErrToPayload(oe, "", ""))
	}
	resp, err := s.backend.Hello(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "ze-cli handshake failed", defaultFixCommand))
	}
	resp.ProtocolVersion = ProtocolVersion
	if resp.ServerVersion == "" {
		resp.ServerVersion = version.Release()
	}
	s.gzipEnabled.Store(req.Gzip)
	return s.writeOK(frame.ID, resp, false)
}

func (s *ServerSession) handleSchemaGet(ctx context.Context, frame Frame) error {
	var req SchemaGetRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid schema.get request payload", defaultFixCommand))
	}
	resp, err := s.backend.SchemaGet(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "failed to load CLI schema bundle", defaultFixCommand))
	}
	allowGzip := s.gzipEnabled.Load() || req.Gzip
	return s.writeOK(frame.ID, resp, allowGzip)
}

func (s *ServerSession) handleCmdExec(ctx context.Context, frame Frame) error {
	var req CmdExecRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid cmd.exec request payload", defaultFixCommand))
	}
	resp, err := s.backend.ExecCommand(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "command execution failed", defaultFixCommand))
	}
	return s.writeOK(frame.ID, resp, s.gzipEnabled.Load())
}

func (s *ServerSession) handleCmdComplete(ctx context.Context, frame Frame) error {
	var req CmdCompleteRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid cmd.complete request payload", defaultFixCommand))
	}
	resp, err := s.backend.Complete(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "command completion failed", defaultFixCommand))
	}
	return s.writeOK(frame.ID, resp, s.gzipEnabled.Load())
}

func (s *ServerSession) handleCmdHistory(ctx context.Context, frame Frame) error {
	var req CmdHistoryRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid cmd.history request payload", defaultFixCommand))
	}
	resp, err := s.backend.History(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "command history query failed", defaultFixCommand))
	}
	return s.writeOK(frame.ID, resp, s.gzipEnabled.Load())
}

func (s *ServerSession) writeEditorUnavailable(id uint64) error {
	return s.writeOperErr(
		id,
		"configuration editor is unavailable",
		"the backend does not expose a configuration editor controller",
		defaultFixCommand,
	)
}

func (s *ServerSession) handleConfigEnter(ctx context.Context, frame Frame) error {
	editor := s.backend.Editor()
	if editor == nil {
		return s.writeEditorUnavailable(frame.ID)
	}
	var req ConfigEnterRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid config.enter request payload", defaultFixCommand))
	}
	resp, err := editor.Enter(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "failed to enter configuration mode", defaultFixCommand))
	}
	if resp.BaselineHash == "" {
		resp.BaselineHash = HashLines(resp.Lines)
	}
	s.lastConfigLines = slices.Clone(resp.Lines)
	s.lastConfigGen = resp.Generation
	s.hasConfigSnapshot = true
	return s.writeOK(frame.ID, resp, s.gzipEnabled.Load())
}

func (s *ServerSession) handleConfigExec(ctx context.Context, frame Frame) error {
	editor := s.backend.Editor()
	if editor == nil {
		return s.writeEditorUnavailable(frame.ID)
	}
	var req ConfigExecRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid config.exec request payload", defaultFixCommand))
	}
	resp, err := editor.Exec(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "configuration command failed", defaultFixCommand))
	}
	s.attachOrSyncConfigDelta(editor, req, &resp)
	if resp.Exited {
		s.lastConfigLines = nil
		s.lastConfigGen = 0
		s.hasConfigSnapshot = false
	}
	return s.writeOK(frame.ID, resp, s.gzipEnabled.Load())
}

func (s *ServerSession) attachOrSyncConfigDelta(editor EditorController, req ConfigExecRequest, resp *ConfigExecResponse) {
	if resp.Error != nil {
		return
	}
	if !s.hasConfigSnapshot {
		return
	}
	if resp.TreeDelta == nil {
		snap, ok := editor.(candidateSnapshotter)
		if !ok {
			return
		}
		newLines := snap.CandidateLines()
		delta := ComputeTreeDelta(req.Generation, resp.Generation, s.lastConfigLines, newLines)
		resp.TreeDelta = &delta
		s.lastConfigLines = slices.Clone(newLines)
		s.lastConfigGen = resp.Generation
		return
	}
	if resp.TreeDelta.FullResync {
		s.lastConfigGen = resp.Generation
		return
	}
	nextLines, nextGen, applyErr := ApplyTreeDelta(s.lastConfigLines, s.lastConfigGen, *resp.TreeDelta)
	if applyErr != nil {
		s.lastConfigGen = resp.Generation
		return
	}
	s.lastConfigLines = nextLines
	s.lastConfigGen = nextGen
}

func (s *ServerSession) handleConfigTree(ctx context.Context, frame Frame) error {
	editor := s.backend.Editor()
	if editor == nil {
		return s.writeEditorUnavailable(frame.ID)
	}
	var req ConfigTreeRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid config.tree request payload", defaultFixCommand))
	}
	resp, err := editor.Tree(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "failed to load candidate configuration tree", defaultFixCommand))
	}
	if resp.BaselineHash == "" {
		resp.BaselineHash = HashLines(resp.Lines)
	}
	s.lastConfigLines = slices.Clone(resp.Lines)
	s.lastConfigGen = resp.Generation
	s.hasConfigSnapshot = true
	allowGzip := s.gzipEnabled.Load() || req.Gzip
	return s.writeOK(frame.ID, resp, allowGzip)
}

func (s *ServerSession) handleConfigExit(ctx context.Context, frame Frame) error {
	editor := s.backend.Editor()
	if editor == nil {
		return s.writeEditorUnavailable(frame.ID)
	}
	var req ConfigExitRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid config.exit request payload", defaultFixCommand))
	}
	resp, err := editor.Exit(ctx, req)
	if err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "failed to exit configuration mode", defaultFixCommand))
	}
	s.lastConfigLines = nil
	s.lastConfigGen = 0
	s.hasConfigSnapshot = false
	return s.writeOK(frame.ID, resp, false)
}

func (s *ServerSession) handleStreamOpen(ctx context.Context, frame Frame) error {
	opener := s.backend.Streams()
	if opener == nil {
		return s.writeOperErr(
			frame.ID,
			"stream service is unavailable",
			"the backend does not support multiplexed server push streams",
			defaultFixCommand,
		)
	}
	var req StreamOpenRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid stream.open request payload", defaultFixCommand))
	}
	mode, ok := streamModeForKind(req.Kind)
	if !ok {
		var tb textbuf.Buffer
		return s.writeOperErr(
			frame.ID,
			tb.Str(`unknown stream kind "`).Str(req.Kind).Byte('"').String(),
			"ze-cli supports dashboard, ping, traceroute, monitor, confirm, ai, and editor streams",
			defaultFixCommand,
		)
	}

	s.streamsMu.Lock()
	if len(s.streams) >= MaxActiveStreams {
		s.streamsMu.Unlock()
		var tb textbuf.Buffer
		return s.writeOperErr(
			frame.ID,
			tb.Str("active stream limit reached (").Int(MaxActiveStreams).Byte(')').String(),
			"a ze-cli session allows at most 8 concurrent streams to bound server memory",
			"close an open stream before opening another",
		)
	}
	s.nextSID++
	sid := s.nextSID
	streamCtx, cancel := context.WithCancel(ctx)
	ss := &serverStream{
		sid:    sid,
		kind:   req.Kind,
		ctx:    streamCtx,
		cancel: cancel,
		queue:  newStreamQueue(sid, mode),
		ready:  make(chan struct{}),
		done:   make(chan struct{}),
	}
	s.streams[sid] = ss
	s.streamsMu.Unlock()

	emit := s.buildStreamEmitter(ss)
	end := func(pe PushEnd) {
		ss.queue.finish(pe)
	}

	handle, snapshot, err := opener.OpenStream(streamCtx, sid, req, emit, end)
	if err != nil {
		cancel()
		_, _ = s.removeStream(sid)
		return s.writeError(frame.ID, OperErrToPayload(err, "failed to open stream", defaultFixCommand))
	}

	ss.handle = handle
	if req.Kind == StreamKindDashboard && len(snapshot) > 0 {
		var initial DashboardSnapshot
		if json.Unmarshal(snapshot, &initial) == nil {
			ss.dashMu.Lock()
			ss.hasDash = true
			ss.prevDash = initial
			ss.dashMu.Unlock()
		}
	}

	s.wg.Add(1)
	go s.runStreamWorker(ss)

	resp := StreamOpenResponse{
		StreamID: sid,
		Kind:     req.Kind,
		Snapshot: json.RawMessage(snapshot),
	}
	if err := s.writeOK(frame.ID, resp, s.gzipEnabled.Load()); err != nil {
		_, _ = s.removeStream(sid)
		cancel()
		if handle != nil {
			_ = handle.Close() //nolint:errcheck // Cleanup stream handle after response write failure.
		}
		ss.queue.closeNow("write-error")
		ss.markReady()
		return err
	}
	ss.markReady()
	return nil
}

func (s *ServerSession) buildStreamEmitter(ss *serverStream) func(PushData) {
	if ss.kind != StreamKindDashboard {
		return func(pd PushData) {
			ss.queue.enqueue(pd)
		}
	}
	return func(pd PushData) {
		normalized, send, err := s.prepareDashboardPush(ss, pd)
		if err != nil {
			ss.queue.enqueue(pd)
			return
		}
		if !send {
			return
		}
		ss.queue.enqueue(normalized)
	}
}

func (s *ServerSession) prepareDashboardPush(ss *serverStream, pd PushData) (PushData, bool, error) {
	if len(pd.Payload) == 0 {
		return pd, true, nil
	}
	if bytes.Contains(pd.Payload, []byte(`"changed-peers"`)) {
		return pd, true, nil
	}
	if bytes.Contains(pd.Payload, []byte(`"removed-peers"`)) {
		return pd, true, nil
	}
	if bytes.Contains(pd.Payload, []byte(`"full-resync"`)) {
		return pd, true, nil
	}
	if !bytes.Contains(pd.Payload, []byte(`"peers"`)) {
		return pd, true, nil
	}

	var nextSnap DashboardSnapshot
	if err := json.Unmarshal(pd.Payload, &nextSnap); err != nil {
		return PushData{}, false, err
	}

	ss.dashMu.Lock()
	defer ss.dashMu.Unlock()

	if !ss.hasDash {
		ss.hasDash = true
		ss.prevDash = nextSnap
		fullDelta := DashboardDelta{
			FullResync:       true,
			RouterID:         nextSnap.RouterID,
			LocalAS:          nextSnap.LocalAS,
			Uptime:           nextSnap.Uptime,
			PeersConfigured:  nextSnap.PeersConfigured,
			PeersEstablished: nextSnap.PeersEstablished,
			ChangedPeers:     nextSnap.Peers,
		}
		encoded, err := json.Marshal(fullDelta)
		if err != nil {
			return PushData{}, false, err
		}
		pd.Payload = encoded
		return pd, true, nil
	}

	delta, changed := ComputeDashboardDelta(ss.prevDash, nextSnap)
	if !changed {
		return PushData{}, false, nil
	}
	ss.prevDash = nextSnap
	encoded, err := json.Marshal(delta)
	if err != nil {
		return PushData{}, false, err
	}
	pd.Payload = encoded
	return pd, true, nil
}

func (s *ServerSession) handleStreamClose(ctx context.Context, frame Frame) error {
	var req StreamCloseRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid stream.close request payload", defaultFixCommand))
	}
	if req.StreamID == 0 {
		return s.writeOperErr(
			frame.ID,
			"stream ID is missing",
			"stream.close requires a non-zero sid identifying an active stream",
			"pass the sid returned by stream.open",
		)
	}

	ss, ok := s.removeStream(req.StreamID)
	if !ok {
		var tb textbuf.Buffer
		return s.writeOperErr(
			frame.ID,
			tb.Str("stream ").Uint(req.StreamID).Str(" is not active").String(),
			"the requested stream ID does not match any open stream on this session",
			"verify active stream IDs before calling stream.close",
		)
	}

	ss.cancel()
	if ss.handle != nil {
		_ = ss.handle.Close() //nolint:errcheck // Close producer handle before draining worker.
	}
	ss.queue.closeNow("closed")
	ss.markReady()

	select {
	case <-ss.done:
	case <-ctx.Done():
	}

	return s.writeOK(frame.ID, StreamCloseResponse{
		StreamID: req.StreamID,
		Closed:   true,
	}, false)
}

func (s *ServerSession) handlePing(frame Frame) error {
	var req PingRequest
	if err := decodeRequest(frame, &req); err != nil {
		return s.writeError(frame.ID, OperErrToPayload(err, "invalid ping request payload", defaultFixCommand))
	}
	return s.writeOK(frame.ID, PingResponse{
		TimestampMs:  req.TimestampMs,
		ServerTimeMs: time.Now().UnixMilli(),
	}, false)
}

func (s *ServerSession) runStreamWorker(ss *serverStream) {
	defer s.wg.Done()
	defer close(ss.done)

	<-ss.ready

	for {
		data, end, _ := ss.queue.pop()
		if data != nil {
			payload, err := json.Marshal(data)
			if err != nil {
				continue
			}
			if writeErr := s.writePush(ss.sid, PushEventData, payload); writeErr != nil {
				ss.queue.closeNow("write-error")
				_, _ = s.removeStream(ss.sid)
				ss.cancel()
				return
			}
			continue
		}
		if end != nil {
			payload, err := json.Marshal(end)
			if err == nil {
				_ = s.writePush(ss.sid, PushEventEnd, payload) //nolint:errcheck // Stream is already ending.
			}
			_, _ = s.removeStream(ss.sid)
			ss.cancel()
			return
		}

		select {
		case <-ss.ctx.Done():
			ss.queue.closeNow("closed")
		case <-ss.queue.notify:
		}
	}
}

func (s *ServerSession) removeStream(sid uint64) (*serverStream, bool) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	ss, ok := s.streams[sid]
	if !ok {
		return nil, false
	}
	delete(s.streams, sid)
	return ss, true
}

func (s *ServerSession) stopAllStreams(reason string) {
	s.streamsMu.Lock()
	list := make([]*serverStream, 0, len(s.streams))
	for sid, ss := range s.streams {
		list = append(list, ss)
		delete(s.streams, sid)
	}
	s.streamsMu.Unlock()

	for _, ss := range list {
		ss.cancel()
		if ss.handle != nil {
			_ = ss.handle.Close() //nolint:errcheck // Best-effort stream handle close during shutdown.
		}
		ss.queue.closeNow(reason)
		ss.markReady()
	}
}

func (s *ServerSession) writeOK(id uint64, val any, allowGzip bool) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return s.writeError(id, OperErrToPayload(err, "failed to encode response payload", defaultFixCommand))
	}
	line, err := EncodeFrame(Frame{
		Kind:    FrameKindOK,
		ID:      id,
		Payload: raw,
	}, allowGzip, MaxFrameBytes)
	if err != nil {
		return s.writeError(id, OperErrToPayload(err, "response exceeds ze-cli frame limit", defaultFixCommand))
	}
	return s.writeLine(line)
}

func (s *ServerSession) writeOperErr(id uint64, problem, why, fix string) error {
	oe := opererr.New(problem, why, fix)
	return s.writeError(id, OperErrPayload{
		Problem: oe.Problem(),
		Why:     oe.Why(),
		Fix:     oe.Fix(),
	})
}

func (s *ServerSession) writeError(id uint64, errPayload OperErrPayload) error {
	raw, err := json.Marshal(errPayload)
	if err != nil {
		return err
	}
	line, err := EncodeFrame(Frame{
		Kind:    FrameKindError,
		ID:      id,
		Payload: raw,
	}, false, MaxFrameBytes)
	if err != nil {
		return err
	}
	return s.writeLine(line)
}

func (s *ServerSession) writePush(sid uint64, event string, payload json.RawMessage) error {
	line, err := EncodeFrame(Frame{
		Kind:    FrameKindPush,
		ID:      sid,
		Verb:    event,
		Payload: payload,
	}, s.gzipEnabled.Load(), MaxFrameBytes)
	if err != nil {
		return err
	}
	return s.writeLine(line)
}

func (s *ServerSession) writeLine(line []byte) error {
	buf := make([]byte, len(line)+1)
	copy(buf, line)
	buf[len(line)] = '\n'

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.rw.Write(buf)
	return err
}
