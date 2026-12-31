// Design: docs/architecture/api/ipc_protocol.md -- ze-cli v1 multiplexed !<sid> delta views and confirm stream.
// Design: docs/architecture/ai-assistant.md -- remote AI prompt and chat streaming over ze-cli.
// Detail: remote_views_streams.go -- remote AI prompt/chat stream factories and confirmed-commit tracker.
// Related: remote_session.go -- wires delta view factories, LiveViewAdmission, MonitorFactory, and remoteConfirmTracker.
// Related: model_dashboard.go, model_ping.go, model_traceroute.go, model_monitor.go.

package cli

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const remoteStreamCloseTimeout = 500 * time.Millisecond

type remoteTrackedStream struct {
	kind    string
	seq     uint64
	closeFn func()
}

// remoteStreamTracker tracks active remote !<sid> streams so LiveViewAdmission
// close hooks and RemoteModelSession.Close cancel workers and call StreamClose.
//
// Safe for concurrent use.
type remoteStreamTracker struct {
	mu             sync.Mutex
	nextSeq        uint64
	streams        map[uint64]remoteTrackedStream
	latestAdmitSeq map[string]uint64
}

func newRemoteStreamTracker() *remoteStreamTracker {
	return &remoteStreamTracker{
		streams:        make(map[uint64]remoteTrackedStream),
		latestAdmitSeq: make(map[string]uint64),
	}
}

func (t *remoteStreamTracker) register(kind string, closeFn func()) uint64 {
	if t == nil {
		return 0
	}
	if closeFn == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.nextSeq++
	seq := t.nextSeq
	t.streams[seq] = remoteTrackedStream{
		kind:    kind,
		seq:     seq,
		closeFn: sync.OnceFunc(closeFn),
	}
	return seq
}

func (t *remoteStreamTracker) unregister(seq uint64) {
	if t == nil {
		return
	}
	if seq == 0 {
		return
	}
	t.mu.Lock()
	delete(t.streams, seq)
	t.mu.Unlock()
}

// admitKind marks the sequence floor for an admitted view of kind and returns an
// idempotent closer covering only streams opened for that admission.
func (t *remoteStreamTracker) admitKind(kind string) func() {
	if t == nil {
		return func() {}
	}
	if kind == "" {
		return func() {}
	}
	t.mu.Lock()
	openedAfter := t.nextSeq
	t.latestAdmitSeq[kind] = openedAfter
	t.mu.Unlock()

	return sync.OnceFunc(func() {
		t.closeAdmittedKind(kind, openedAfter)
	})
}

func (t *remoteStreamTracker) closeAdmittedKind(kind string, openedAfter uint64) {
	t.mu.Lock()
	maxSeq := t.latestAdmitSeq[kind]
	var closers []func()
	for seq, entry := range t.streams {
		if entry.kind != kind {
			continue
		}
		if seq <= openedAfter {
			continue
		}
		if maxSeq > openedAfter && seq > maxSeq {
			continue
		}
		closers = append(closers, entry.closeFn)
		delete(t.streams, seq)
	}
	t.mu.Unlock()

	for _, closeFn := range closers {
		closeFn()
	}
}

func (t *remoteStreamTracker) closeAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	closers := make([]func(), 0, len(t.streams))
	for seq, entry := range t.streams {
		closers = append(closers, entry.closeFn)
		delete(t.streams, seq)
	}
	t.mu.Unlock()

	for _, closeFn := range closers {
		closeFn()
	}
}

func streamKindForViewKey(key string) string {
	switch key {
	case ViewKeyDashboard:
		return protocol.StreamKindDashboard
	case ViewKeyPing:
		return protocol.StreamKindPing
	case ViewKeyTraceroute:
		return protocol.StreamKindTraceroute
	case ViewKeyAI, ViewKeyAIChat:
		return protocol.StreamKindAI
	default:
		return ""
	}
}

func newRemoteLiveViewAdmission(sess *protocol.ClientSession, tracker *remoteStreamTracker) LiveViewAdmission {
	return func(_ context.Context, line string) (func(), error) {
		if sess == nil {
			return nil, opererr.New(
				"ze-cli session is disconnected",
				"cannot open a live view without an active ze-cli connection",
				"ze cli",
			)
		}
		if sess.Err() != nil {
			return nil, opererr.New(
				"ze-cli session is disconnected",
				"cannot open a live view without an active ze-cli connection",
				"ze cli",
			)
		}
		key, _, ok := ResolveViewKey(line)
		// refuse-by-default: guards openTypedView -- lines outside registered live views do not open !<sid> view streams
		if !ok {
			return func() {}, nil
		}
		kind := streamKindForViewKey(key)
		if kind == "" {
			return func() {}, nil
		}
		return tracker.admitKind(kind), nil
	}
}

func closeRemoteStream(sess *protocol.ClientSession, sid uint64) {
	if sess == nil {
		return
	}
	if sid == 0 {
		return
	}
	if sess.Err() != nil {
		return
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), remoteStreamCloseTimeout)
	defer cancel()
	_, _ = sess.StreamClose(closeCtx, sid) //nolint:errcheck // Best-effort stream teardown on cancel or close.
}

func newTrackedDashboardFactory(ctx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) DashboardFactory {
	if ctx == nil {
		ctx = context.Background()
	}
	return func() (func() (string, error), error) {
		if sess == nil {
			return nil, opererr.New(
				"ze-cli protocol client is missing",
				"cannot open the BGP dashboard stream without an active ze-cli connection",
				"ze ssh",
			)
		}
		stream, openResp, err := sess.StreamOpen(ctx, protocol.StreamOpenRequest{
			Kind:    protocol.StreamKindDashboard,
			Command: "monitor bgp",
		})
		if err != nil {
			return nil, err
		}

		var initialSnap protocol.DashboardSnapshot
		if len(openResp.Snapshot) > 0 {
			if unmarshalErr := json.Unmarshal(openResp.Snapshot, &initialSnap); unmarshalErr != nil {
				closeRemoteStream(sess, stream.StreamID())
				return nil, unmarshalErr
			}
		}

		streamCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		state := &remoteDashboardStream{
			sess:   sess,
			stream: stream,
			snap:   initialSnap,
			cancel: cancel,
			done:   done,
		}

		var seq uint64
		var stopAfter func() bool
		closeStream := sync.OnceFunc(func() {
			if stopAfter != nil {
				stopAfter()
			}
			tracker.unregister(seq)
			state.close()
		})
		seq = tracker.register(protocol.StreamKindDashboard, closeStream)
		stopAfter = context.AfterFunc(ctx, closeStream)

		go state.run(streamCtx, func() {
			tracker.unregister(seq)
		})

		return state.poll, nil
	}
}

type remoteDashboardStream struct {
	mu        sync.Mutex
	sess      *protocol.ClientSession
	stream    *protocol.ClientStream
	snap      protocol.DashboardSnapshot
	streamErr error
	ended     bool
	cancel    context.CancelFunc
	done      chan struct{}
}

func (d *remoteDashboardStream) run(ctx context.Context, onExit func()) {
	defer close(d.done)
	if onExit != nil {
		defer onExit()
	}

	for {
		data, ok, err := d.stream.Recv(ctx)
		if err != nil {
			if ctx.Err() == nil {
				d.mu.Lock()
				d.streamErr = err
				d.ended = true
				d.mu.Unlock()
			}
			return
		}
		if !ok {
			d.mu.Lock()
			d.ended = true
			if endInfo, hasEnd := d.stream.EndInfo(); hasEnd && endInfo.Error != nil {
				d.streamErr = protocol.PayloadToOperErr(endInfo.Error)
			}
			d.mu.Unlock()
			return
		}

		nextSnap, applyErr := d.stream.ApplyDashboard(data)
		d.mu.Lock()
		if applyErr != nil {
			d.streamErr = applyErr
		} else {
			d.snap = nextSnap
			d.streamErr = nil
		}
		d.mu.Unlock()
	}
}

func (d *remoteDashboardStream) poll() (string, error) {
	d.mu.Lock()
	if d.streamErr != nil {
		err := d.streamErr
		d.mu.Unlock()
		return "", err
	}
	snap := d.snap
	d.mu.Unlock()

	encoded, err := json.Marshal(snap)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (d *remoteDashboardStream) close() {
	d.cancel()
	d.mu.Lock()
	ended := d.ended
	d.mu.Unlock()
	if !ended {
		closeRemoteStream(d.sess, d.stream.StreamID())
	}
	<-d.done
}

func newTrackedPingFactory(baseCtx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) PingFactory {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return func(ctx context.Context, target string, interval, timeout time.Duration, count, size int) (<-chan map[string]any, context.CancelFunc, error) {
		if sess == nil {
			return nil, nil, opererr.New(
				"ze-cli protocol client is missing",
				"cannot open a ping stream without an active ze-cli connection",
				"ze ssh",
			)
		}
		if ctx == nil {
			ctx = baseCtx
		}
		cmdLine := formatRemotePingCommand(target, interval, timeout, count, size)
		stream, _, err := sess.StreamOpen(ctx, protocol.StreamOpenRequest{
			Kind:    protocol.StreamKindPing,
			Command: cmdLine,
		})
		if err != nil {
			return nil, nil, err
		}

		return startRemoteMapEventStream(ctx, sess, stream, protocol.StreamKindPing, tracker, decodeRemotePingPayload)
	}
}

func formatRemotePingCommand(target string, interval, timeout time.Duration, count, size int) string {
	var tb textbuf.Buffer
	tb.Str(commandMonitorPing).Byte(' ').Str(target)
	if interval > 0 {
		tb.Str(" interval ").Str(interval.String())
	}
	if timeout > 0 {
		tb.Str(" timeout ").Str(timeout.String())
	}
	if count > 0 {
		tb.Str(" count ").Int(int64(count))
	}
	if size > 0 {
		tb.Str(" size ").Int(int64(size))
	}
	return tb.String()
}

func newTrackedTracerouteFactory(baseCtx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) TracerouteFactory {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return func(ctx context.Context, target string, maxHops int, wait time.Duration) (<-chan map[string]any, context.CancelFunc, error) {
		if sess == nil {
			return nil, nil, opererr.New(
				"ze-cli protocol client is missing",
				"cannot open a traceroute stream without an active ze-cli connection",
				"ze ssh",
			)
		}
		if ctx == nil {
			ctx = baseCtx
		}
		cmdLine := formatRemoteTracerouteCommand(target, maxHops, wait)
		stream, _, err := sess.StreamOpen(ctx, protocol.StreamOpenRequest{
			Kind:    protocol.StreamKindTraceroute,
			Command: cmdLine,
		})
		if err != nil {
			return nil, nil, err
		}

		return startRemoteMapEventStream(ctx, sess, stream, protocol.StreamKindTraceroute, tracker, decodeRemoteTraceroutePayload)
	}
}

func formatRemoteTracerouteCommand(target string, maxHops int, wait time.Duration) string {
	var tb textbuf.Buffer
	tb.Str(commandMonitorTraceroute).Byte(' ').Str(target)
	if maxHops > 0 {
		tb.Str(" max-hops ").Int(int64(maxHops))
	}
	if wait > 0 {
		tb.Str(" timeout ").Str(wait.String())
	}
	return tb.String()
}

type remoteMapEventWorker struct {
	ctx     context.Context
	cancel  context.CancelFunc
	sess    *protocol.ClientSession
	stream  *protocol.ClientStream
	tracker *remoteStreamTracker
	decode  func(json.RawMessage) (map[string]any, bool)
	out     chan map[string]any
	done    chan struct{}

	mu    sync.Mutex
	ended bool
	seq   uint64
}

func startRemoteMapEventStream(
	ctx context.Context,
	sess *protocol.ClientSession,
	stream *protocol.ClientStream,
	kind string,
	tracker *remoteStreamTracker,
	decode func(json.RawMessage) (map[string]any, bool),
) (<-chan map[string]any, context.CancelFunc, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	w := &remoteMapEventWorker{
		ctx:     streamCtx,
		cancel:  cancel,
		sess:    sess,
		stream:  stream,
		tracker: tracker,
		decode:  decode,
		out:     make(chan map[string]any, protocol.EventStreamRingSize),
		done:    make(chan struct{}),
	}
	closeFn := sync.OnceFunc(w.close)
	seq := tracker.register(kind, closeFn)
	w.mu.Lock()
	w.seq = seq
	w.mu.Unlock()

	go w.run()
	return w.out, closeFn, nil
}

func (w *remoteMapEventWorker) run() {
	defer close(w.done)
	defer close(w.out)
	defer w.tracker.unregister(w.seq)

	var pendingDropped uint64
	for {
		data, ok, err := w.stream.Recv(w.ctx)
		if err != nil {
			w.mu.Lock()
			w.ended = true
			w.mu.Unlock()
			return
		}
		if !ok {
			w.mu.Lock()
			w.ended = true
			w.mu.Unlock()
			return
		}
		pendingDropped += data.Dropped
		entry, keep := w.decode(data.Payload)
		if !keep {
			continue
		}
		if pendingDropped > 0 {
			entry["dropped"] = pendingDropped
			pendingDropped = 0
		}
		select {
		case w.out <- entry:
		case <-w.ctx.Done():
			return
		}
	}
}

func (w *remoteMapEventWorker) close() {
	w.cancel()
	w.mu.Lock()
	alreadyEnded := w.ended
	seq := w.seq
	w.mu.Unlock()
	w.tracker.unregister(seq)
	if !alreadyEnded {
		closeRemoteStream(w.sess, w.stream.StreamID())
	}
	<-w.done
}

func decodeRemoteLineText(raw json.RawMessage) (line string, isLineWrapper bool, directMap map[string]any) {
	if len(raw) == 0 {
		return "", false, nil
	}
	var lineMsg struct {
		Line *string `json:"line"`
	}
	if err := json.Unmarshal(raw, &lineMsg); err == nil && lineMsg.Line != nil {
		return *lineMsg.Line, true, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil && obj != nil {
		return "", false, obj
	}
	return "", false, nil
}

func decodeRemotePingPayload(raw json.RawMessage) (map[string]any, bool) {
	line, isLine, direct := decodeRemoteLineText(raw)
	if direct != nil {
		return direct, true
	}
	if !isLine {
		return nil, false
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "PING ") {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && obj != nil {
			return obj, true
		}
	}
	if parsed, ok := parsePingLineText(trimmed); ok {
		parsed["line"] = line
		return parsed, true
	}
	return map[string]any{"line": line}, true
}

func parsePingLineText(trimmed string) (map[string]any, bool) {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return nil, false
	}
	seqText, hasSeq := strings.CutPrefix(fields[0], "seq=")
	if !hasSeq {
		return nil, false
	}
	seqVal, err := strconv.Atoi(seqText)
	if err != nil {
		return nil, false
	}
	out := map[string]any{
		"seq": seqVal,
	}
	if len(fields) == 1 {
		out["status"] = "ok"
		return out, true
	}
	if rttField, hasRTT := strings.CutPrefix(fields[1], "rtt="); hasRTT {
		rttNum := strings.TrimSuffix(rttField, "ms")
		if rtt, parseErr := strconv.ParseFloat(rttNum, 64); parseErr == nil {
			out["status"] = "ok"
			out["rtt-ms"] = rtt
			return out, true
		}
	}
	out["status"] = fields[1]
	return out, true
}

func decodeRemoteTraceroutePayload(raw json.RawMessage) (map[string]any, bool) {
	line, isLine, direct := decodeRemoteLineText(raw)
	if direct != nil {
		return direct, true
	}
	if !isLine {
		return nil, false
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "traceroute to ") {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "--- round ") {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && obj != nil {
			return obj, true
		}
	}
	if parsed, ok := parseTracerouteLineText(trimmed); ok {
		parsed["line"] = line
		return parsed, true
	}
	return map[string]any{"line": line}, true
}

func parseTracerouteLineText(trimmed string) (map[string]any, bool) {
	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		return nil, false
	}
	ttl, err := strconv.Atoi(fields[0])
	if err != nil {
		return nil, false
	}
	if ttl < 1 {
		return nil, false
	}
	out := map[string]any{
		"ttl":  ttl,
		"addr": fields[1],
	}
	if len(fields) >= 3 {
		rttStr := strings.TrimSuffix(fields[2], "ms")
		if rtt, parseErr := strconv.ParseFloat(rttStr, 64); parseErr == nil {
			out["rtt-ms"] = rtt
		}
	}
	return out, true
}

func newTrackedMonitorFactory(baseCtx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) MonitorFactory {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return func(ctx context.Context, line string) (*contract.MonitorSession, error) {
		if sess == nil {
			return nil, opererr.New(
				"ze-cli protocol client is missing",
				"cannot open a monitor stream without an active ze-cli connection",
				"ze ssh",
			)
		}
		if ctx == nil {
			ctx = baseCtx
		}
		stream, _, err := sess.StreamOpen(ctx, protocol.StreamOpenRequest{
			Kind:    protocol.StreamKindMonitor,
			Command: line,
		})
		if err != nil {
			return nil, err
		}

		streamCtx, cancel := context.WithCancel(ctx)
		w := &remoteMonitorWorker{
			ctx:     streamCtx,
			cancel:  cancel,
			sess:    sess,
			stream:  stream,
			tracker: tracker,
			eventCh: make(chan string, protocol.EventStreamRingSize),
			done:    make(chan struct{}),
		}
		cancelFn := sync.OnceFunc(w.close)
		seq := tracker.register(protocol.StreamKindMonitor, cancelFn)
		w.mu.Lock()
		w.seq = seq
		w.mu.Unlock()

		go w.run()
		return &contract.MonitorSession{
			EventChan: w.eventCh,
			Cancel:    cancelFn,
		}, nil
	}
}

type remoteMonitorWorker struct {
	ctx     context.Context
	cancel  context.CancelFunc
	sess    *protocol.ClientSession
	stream  *protocol.ClientStream
	tracker *remoteStreamTracker
	eventCh chan string
	done    chan struct{}

	mu    sync.Mutex
	ended bool
	seq   uint64
}

func (w *remoteMonitorWorker) run() {
	defer close(w.done)
	defer close(w.eventCh)
	defer w.tracker.unregister(w.seq)

	for {
		data, ok, recvErr := w.stream.Recv(w.ctx)
		if recvErr != nil {
			w.mu.Lock()
			w.ended = true
			w.mu.Unlock()
			if w.ctx.Err() == nil {
				sendMonitorEvent(w.ctx, w.eventCh, "error: "+recvErr.Error())
			}
			return
		}
		if !ok {
			w.mu.Lock()
			w.ended = true
			w.mu.Unlock()
			if endInfo, hasEnd := w.stream.EndInfo(); hasEnd && endInfo.Error != nil && w.ctx.Err() == nil {
				sendMonitorEvent(w.ctx, w.eventCh, "error: "+protocol.PayloadToOperErr(endInfo.Error).Error())
			}
			return
		}

		text := decodeRemoteMonitorLine(data.Payload)
		if data.Dropped > 0 {
			var noticeBuf textbuf.Buffer
			noticeBuf.Str("[dropped ").Uint(data.Dropped).Str(" events]")
			if text != "" {
				noticeBuf.Byte('\n').Str(text)
			}
			text = noticeBuf.String()
		}
		if text == "" {
			continue
		}
		if !sendMonitorEvent(w.ctx, w.eventCh, text) {
			return
		}
	}
}

func (w *remoteMonitorWorker) close() {
	w.cancel()
	w.mu.Lock()
	alreadyEnded := w.ended
	seq := w.seq
	w.mu.Unlock()
	w.tracker.unregister(seq)
	if !alreadyEnded {
		closeRemoteStream(w.sess, w.stream.StreamID())
	}
	<-w.done
}

func sendMonitorEvent(ctx context.Context, ch chan<- string, line string) bool {
	select {
	case ch <- line:
		return true
	case <-ctx.Done():
		return false
	}
}

func decodeRemoteMonitorLine(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var payload struct {
		Line *string `json:"line"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil && payload.Line != nil {
		return *payload.Line
	}
	return string(raw)
}
