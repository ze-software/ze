// Design: docs/architecture/api/process-protocol.md — interactive command session SDK worker
// Design: docs/architecture/api/commands.md — a command that holds a session
// Related: sdk_callbacks.go — OnInteractiveOpen registration
// Related: sdk_dispatch.go — eventLoop and bridgeEventLoop dispatch
// Related: ../rpc/interactive.go — wire message types and validation

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// interactiveSessionQueueDepth bounds pending engine-to-plugin tasks per
// session. The engine waits for each input chunk acknowledgment before sending
// the next, so 64 slots leave headroom for resize, signal, and close without
// blocking the main callback loop or growing unboundedly.
const interactiveSessionQueueDepth = 64

var (
	// ErrInteractiveSessionClosed is returned when a session has already ended
	// or is closing.
	ErrInteractiveSessionClosed = errors.New("interactive session is closed")
	errInteractiveQueueFull     = errors.New("interactive session queue is full")
	errInteractiveNoHandler     = rpc.NewCodedError(rpc.CodeNoHandler, "interactive-open handler not set")
	errInteractiveExitSent      = errors.New("interactive exit was already sent")
)

type interactiveTask struct {
	run    func() (json.RawMessage, error)
	answer func(json.RawMessage, error)
}

type interactiveCallResult struct {
	data json.RawMessage
	err  error
}

// InteractiveSession is the plugin side of one bidirectional interactive
// command session.
//
// Each session owns one long-lived worker goroutine that executes open, input,
// resize, signal, and close callbacks strictly in FIFO order, acknowledging
// each RPC only after its callback returns. Stop is triggered via beginClose
// (from interactive-close, SendExit, Close, or plugin shutdown), which cancels
// ctx and closes stopCh so the worker drains queued tasks with
// ErrInteractiveSessionClosed and exits. Plugin.stopInteractiveSessions MUST
// wait on done for all active sessions at loop exit.
//
// Safe for concurrent use.
type InteractiveSession struct {
	plugin *Plugin
	id     string

	ctx    context.Context
	cancel context.CancelFunc

	queue    chan interactiveTask
	stopOnce sync.Once
	stopCh   chan struct{}
	done     chan struct{}

	writeMu sync.Mutex // Serializes WriteOutput chunks and SendExit on the wire.

	mu       sync.Mutex
	closed   bool
	exitSent bool
	onInput  func(data []byte, eof bool) error
	onResize func(cols, rows int) error
	onSignal func(signal string) error
	onClose  func(reason string) error
}

// ID returns the engine-assigned session identifier.
func (s *InteractiveSession) ID() string {
	return s.id
}

// Context returns the session lifetime context, canceled when the session or
// plugin shuts down.
func (s *InteractiveSession) Context() context.Context {
	return s.ctx
}

// OnInput sets the handler called in FIFO order for each interactive-input
// chunk. Call from inside InteractiveOpenHandler before returning limits.
func (s *InteractiveSession) OnInput(fn func(data []byte, eof bool) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onInput = fn
}

// OnResize sets the handler called in FIFO order for interactive-resize.
// Call from inside InteractiveOpenHandler before returning limits.
func (s *InteractiveSession) OnResize(fn func(cols, rows int) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onResize = fn
}

// OnSignal sets the handler called in FIFO order for interactive-signal.
// Call from inside InteractiveOpenHandler before returning limits.
func (s *InteractiveSession) OnSignal(fn func(signal string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSignal = fn
}

// OnClose sets the handler called when the engine sends interactive-close.
// Call from inside InteractiveOpenHandler before returning limits.
func (s *InteractiveSession) OnClose(fn func(reason string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onClose = fn
}

// WriteOutput sends data on stream in chunks of at most 16384 raw bytes.
// Chunk N+1 is NOT sent until chunk N's interactive-output RPC acknowledgment
// returns. Empty data sends nothing and returns nil.
func (s *InteractiveSession) WriteOutput(stream string, data []byte) error {
	if err := rpc.ValidateInteractiveStream(stream); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	for offset := 0; offset < len(data); offset += rpc.InteractiveChunkMaxBytes {
		if err := s.ctx.Err(); err != nil {
			return fmt.Errorf("interactive session %s closed before output: %w", s.id, ErrInteractiveSessionClosed)
		}
		end := min(offset+rpc.InteractiveChunkMaxBytes, len(data))
		encoded, err := rpc.EncodeInteractiveChunk(data[offset:end])
		if err != nil {
			return err
		}
		msg := rpc.InteractiveOutputInput{
			SessionID: s.id,
			Stream:    stream,
			Data:      encoded,
		}
		if err := s.plugin.callInteractiveOutput(s.ctx, msg); err != nil {
			return err
		}
	}
	return nil
}

// SendExit sends interactive-exit once, ordered after any in-flight WriteOutput
// chunk, and tears down session state without blocking on the session worker.
func (s *InteractiveSession) SendExit(exit InteractiveExit) error {
	msg := rpc.InteractiveExitInput{
		SessionID:  s.id,
		ExitStatus: exit.ExitStatus,
		Signal:     exit.Signal,
		Reason:     exit.Reason,
	}
	if err := msg.Validate(); err != nil {
		return err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	if s.exitSent {
		s.mu.Unlock()
		return errInteractiveExitSent
	}
	s.exitSent = true
	s.mu.Unlock()

	callCtx, cancel := s.exitCallContext()
	defer cancel()
	err := s.plugin.callInteractiveExit(callCtx, msg)
	s.beginClose()
	return err
}

// Close cancels the session context, removes it from the plugin table, and
// signals the session worker to stop. Safe to call from inside a session
// callback or concurrently from any goroutine.
func (s *InteractiveSession) Close() error {
	s.beginClose()
	return nil
}

func (p *Plugin) sessionParentContext() context.Context {
	p.mu.Lock()
	parent := p.runCtx
	p.mu.Unlock()
	if parent == nil {
		return context.Background()
	}
	return parent
}

func (s *InteractiveSession) exitCallContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.plugin.sessionParentContext(), rpc.CallbackAnswerWriteMax)
}

func (s *InteractiveSession) beginClose() {
	s.mu.Lock()
	already := s.closed
	s.closed = true
	s.mu.Unlock()
	if !already {
		s.plugin.removeInteractiveSession(s.id, s)
	}
	s.cancel()
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
}

func (s *InteractiveSession) enqueue(task interactiveTask) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrInteractiveSessionClosed
	}
	select {
	case s.queue <- task:
		s.mu.Unlock()
		return nil
	default:
		s.mu.Unlock()
		return errInteractiveQueueFull
	}
}

func (s *InteractiveSession) run() {
	defer close(s.done)
	defer s.drainQueue()
	for {
		select {
		case task := <-s.queue:
			data, err := task.run()
			task.answer(data, err)
		case <-s.stopCh:
			return
		}
	}
}

func (s *InteractiveSession) drainQueue() {
	for {
		select {
		case task := <-s.queue:
			task.answer(nil, ErrInteractiveSessionClosed)
		default:
			return
		}
	}
}

func (s *InteractiveSession) runInput(raw []byte, eof bool) error {
	s.mu.Lock()
	fn := s.onInput
	s.mu.Unlock()
	// refuse-by-default: guards admitInteractiveInput -- OnInput is optional for output-only interactive sessions
	if fn == nil {
		return nil
	}
	return fn(raw, eof)
}

func (s *InteractiveSession) runResize(cols, rows int) error {
	s.mu.Lock()
	fn := s.onResize
	s.mu.Unlock()
	// refuse-by-default: guards admitInteractiveResize -- OnResize is optional for non-terminal interactive sessions
	if fn == nil {
		return nil
	}
	return fn(cols, rows)
}

func (s *InteractiveSession) runSignal(sig string) error {
	s.mu.Lock()
	fn := s.onSignal
	s.mu.Unlock()
	// refuse-by-default: guards admitInteractiveSignal -- OnSignal is optional when a session handles no signals
	if fn == nil {
		return nil
	}
	return fn(sig)
}

func (s *InteractiveSession) runClose(reason string) error {
	s.mu.Lock()
	fn := s.onClose
	s.mu.Unlock()
	var err error
	if fn != nil {
		err = fn(reason)
	}
	s.beginClose()
	return err
}

func (p *Plugin) newInteractiveSession(parentCtx context.Context, id string) (*InteractiveSession, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	sessCtx, cancel := context.WithCancel(parentCtx)
	sess := &InteractiveSession{
		plugin: p,
		id:     id,
		ctx:    sessCtx,
		cancel: cancel,
		queue:  make(chan interactiveTask, interactiveSessionQueueDepth),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}

	p.interactiveMu.Lock()
	if p.interactiveSessions == nil {
		p.interactiveSessions = make(map[string]*InteractiveSession)
	}
	if _, exists := p.interactiveSessions[id]; exists {
		p.interactiveMu.Unlock()
		cancel()
		return nil, fmt.Errorf("interactive session %q already exists", id)
	}
	p.interactiveSessions[id] = sess
	p.interactiveMu.Unlock()

	go sess.run()
	return sess, nil
}

func (p *Plugin) lookupInteractiveSession(id string) (*InteractiveSession, error) {
	p.interactiveMu.Lock()
	sess, ok := p.interactiveSessions[id]
	p.interactiveMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown interactive session %q", id)
	}
	return sess, nil
}

func (p *Plugin) removeInteractiveSession(id string, target *InteractiveSession) {
	p.interactiveMu.Lock()
	if current, ok := p.interactiveSessions[id]; ok && current == target {
		delete(p.interactiveSessions, id)
	}
	p.interactiveMu.Unlock()
}

func (p *Plugin) stopInteractiveSessions() {
	p.interactiveMu.Lock()
	sessions := make([]*InteractiveSession, 0, len(p.interactiveSessions))
	for id, sess := range p.interactiveSessions {
		sessions = append(sessions, sess)
		delete(p.interactiveSessions, id)
	}
	p.interactiveMu.Unlock()

	for _, sess := range sessions {
		sess.beginClose()
	}
	for _, sess := range sessions {
		<-sess.done
	}
}

func (p *Plugin) callInteractiveOutput(ctx context.Context, input rpc.InteractiveOutputInput) error {
	if p.bridge != nil {
		if p.bridge.HasInteractiveOutput() {
			return p.bridge.InteractiveOutput(ctx, input)
		}
	}
	return p.callEngine(ctx, rpc.MethodInteractiveOutput, &input)
}

func (p *Plugin) callInteractiveExit(ctx context.Context, input rpc.InteractiveExitInput) error {
	if p.bridge != nil {
		if p.bridge.HasInteractiveExit() {
			return p.bridge.InteractiveExit(ctx, input)
		}
	}
	return p.callEngine(ctx, rpc.MethodInteractiveExit, &input)
}

func isInteractiveCallback(method string) bool {
	switch method {
	case rpc.MethodInteractiveOpen,
		rpc.MethodInteractiveInput,
		rpc.MethodInteractiveResize,
		rpc.MethodInteractiveSignal,
		rpc.MethodInteractiveClose:
		return true
	default:
		// Open callback name space: non-interactive methods continue through
		// ordinary callback dispatch.
		return false
	}
}

func (p *Plugin) dispatchInteractiveCallback(ctx context.Context, method string, params json.RawMessage, answer func(json.RawMessage, error)) {
	switch method {
	case rpc.MethodInteractiveOpen:
		input, err := rpc.DecodeInteractiveMessage[rpc.InteractiveOpenInput](params)
		if err != nil {
			answer(nil, err)
			return
		}
		p.admitInteractiveOpen(ctx, input, answer)
	case rpc.MethodInteractiveInput:
		input, err := rpc.DecodeInteractiveMessage[rpc.InteractiveInputInput](params)
		if err != nil {
			answer(nil, err)
			return
		}
		p.admitInteractiveInput(input, answer)
	case rpc.MethodInteractiveResize:
		input, err := rpc.DecodeInteractiveMessage[rpc.InteractiveResizeInput](params)
		if err != nil {
			answer(nil, err)
			return
		}
		p.admitInteractiveResize(input, answer)
	case rpc.MethodInteractiveSignal:
		input, err := rpc.DecodeInteractiveMessage[rpc.InteractiveSignalInput](params)
		if err != nil {
			answer(nil, err)
			return
		}
		p.admitInteractiveSignal(input, answer)
	case rpc.MethodInteractiveClose:
		input, err := rpc.DecodeInteractiveMessage[rpc.InteractiveCloseInput](params)
		if err != nil {
			answer(nil, err)
			return
		}
		p.admitInteractiveClose(input, answer)
	default:
		answer(nil, rpc.NewCodedError(rpc.CodeNoHandler, unknownMethodText(method)))
	}
}

func (p *Plugin) answerInteractiveCallback(loopCtx context.Context, id uint64, receipt json.RawMessage, answerErr error) {
	answerCtx, cancel := workerAnswerContext(loopCtx, time.Time{})
	defer cancel()
	var err error
	switch {
	case answerErr != nil:
		err = p.sendCallbackError(answerCtx, id, answerErr.Error())
	case receipt != nil:
		err = p.sendCallbackResult(answerCtx, id, receipt)
	default:
		err = p.sendCallbackOK(answerCtx, id)
	}
	if err == nil {
		return
	}
	if loopCtx.Err() != nil {
		// refuse-by-default: guards Plugin.eventLoop -- event loop already canceled
		return
	}
	if isConnectionClosed(err) {
		// refuse-by-default: guards Plugin.eventLoop -- engine connection closed
		return
	}
	if errors.Is(err, rpc.ErrMuxConnClosed) {
		// refuse-by-default: guards Plugin.eventLoop -- mux connection closed
		return
	}
	slog.Warn("could not send interactive callback answer to engine",
		"plugin", p.name, "request-id", id, "error", err,
		"fix", "ze show log recent | limit component plugin.sdk")
}

func (p *Plugin) admitInteractiveOpen(parentCtx context.Context, input rpc.InteractiveOpenInput, answer func(json.RawMessage, error)) {
	p.mu.Lock()
	handler := p.onInteractiveOpen
	p.mu.Unlock()
	if handler == nil {
		answer(nil, errInteractiveNoHandler)
		return
	}
	sess, err := p.newInteractiveSession(parentCtx, input.SessionID)
	if err != nil {
		answer(nil, err)
		return
	}
	req := interactiveRequestFromRPC(input)
	err = sess.enqueue(interactiveTask{
		run: func() (json.RawMessage, error) {
			limits, openErr := handler(sess.ctx, sess, req)
			if openErr != nil {
				sess.beginClose()
				return nil, openErr
			}
			out, limitErr := limitsToRPC(limits)
			if limitErr != nil {
				sess.beginClose()
				return nil, limitErr
			}
			raw, marshalErr := json.Marshal(out)
			if marshalErr != nil {
				sess.beginClose()
				return nil, marshalErr
			}
			return raw, nil
		},
		answer: answer,
	})
	if err != nil {
		sess.beginClose()
		answer(nil, err)
	}
}

func (p *Plugin) admitInteractiveInput(input rpc.InteractiveInputInput, answer func(json.RawMessage, error)) {
	raw, err := rpc.DecodeInteractiveChunk(input.Data, input.EOF)
	if err != nil {
		answer(nil, err)
		return
	}
	sess, err := p.lookupInteractiveSession(input.SessionID)
	if err != nil {
		answer(nil, err)
		return
	}
	err = sess.enqueue(interactiveTask{
		run: func() (json.RawMessage, error) {
			return nil, sess.runInput(raw, input.EOF)
		},
		answer: answer,
	})
	if err != nil {
		answer(nil, err)
	}
}

func (p *Plugin) admitInteractiveResize(input rpc.InteractiveResizeInput, answer func(json.RawMessage, error)) {
	sess, err := p.lookupInteractiveSession(input.SessionID)
	if err != nil {
		answer(nil, err)
		return
	}
	err = sess.enqueue(interactiveTask{
		run: func() (json.RawMessage, error) {
			return nil, sess.runResize(input.Cols, input.Rows)
		},
		answer: answer,
	})
	if err != nil {
		answer(nil, err)
	}
}

func (p *Plugin) admitInteractiveSignal(input rpc.InteractiveSignalInput, answer func(json.RawMessage, error)) {
	sess, err := p.lookupInteractiveSession(input.SessionID)
	if err != nil {
		answer(nil, err)
		return
	}
	err = sess.enqueue(interactiveTask{
		run: func() (json.RawMessage, error) {
			return nil, sess.runSignal(input.Signal)
		},
		answer: answer,
	})
	if err != nil {
		answer(nil, err)
	}
}

func (p *Plugin) admitInteractiveClose(input rpc.InteractiveCloseInput, answer func(json.RawMessage, error)) {
	sess, err := p.lookupInteractiveSession(input.SessionID)
	if err != nil {
		answer(nil, err)
		return
	}
	err = sess.enqueue(interactiveTask{
		run: func() (json.RawMessage, error) {
			return nil, sess.runClose(input.Reason)
		},
		answer: answer,
	})
	if err != nil {
		answer(nil, err)
	}
}

func interactiveRequestFromRPC(input rpc.InteractiveOpenInput) InteractiveRequest {
	req := InteractiveRequest{
		SessionID:     input.SessionID,
		Command:       input.Command,
		Args:          input.Args,
		Caller:        input.Caller,
		Surface:       input.Surface,
		RemoteAddress: input.RemoteAddress,
	}
	if input.Terminal != nil {
		req.Terminal = &InteractiveTerminal{
			Term: input.Terminal.Term,
			Cols: input.Terminal.Cols,
			Rows: input.Terminal.Rows,
		}
	}
	return req
}

func limitsToRPC(limits InteractiveLimits) (rpc.InteractiveOpenOutput, error) {
	if limits.IdleTimeout%time.Second != 0 {
		return rpc.InteractiveOpenOutput{}, fmt.Errorf("interactive idle timeout %s must be a whole number of seconds", limits.IdleTimeout)
	}
	if limits.AbsoluteTimeout%time.Second != 0 {
		return rpc.InteractiveOpenOutput{}, fmt.Errorf("interactive absolute timeout %s must be a whole number of seconds", limits.AbsoluteTimeout)
	}
	out := rpc.InteractiveOpenOutput{
		IdleTimeoutSeconds:     int(limits.IdleTimeout / time.Second),
		AbsoluteTimeoutSeconds: int(limits.AbsoluteTimeout / time.Second),
	}
	if err := out.Validate(); err != nil {
		return rpc.InteractiveOpenOutput{}, err
	}
	return out, nil
}

func (p *Plugin) installInteractiveBridge() {
	p.bridge.SetInteractiveOpen(func(ctx context.Context, input rpc.InteractiveOpenInput) (*rpc.InteractiveOpenOutput, error) {
		resCh := make(chan interactiveCallResult, 1)
		p.admitInteractiveOpen(p.sessionParentContext(), input, func(data json.RawMessage, err error) {
			resCh <- interactiveCallResult{data: data, err: err}
		})
		res, err := awaitInteractiveCall(ctx, resCh)
		if err != nil {
			return nil, err
		}
		var out rpc.InteractiveOpenOutput
		if err := json.Unmarshal(res, &out); err != nil {
			return nil, fmt.Errorf("unmarshal interactive-open output: %w", err)
		}
		return &out, nil
	})
	p.bridge.SetInteractiveInput(func(ctx context.Context, input rpc.InteractiveInputInput) error {
		resCh := make(chan interactiveCallResult, 1)
		p.admitInteractiveInput(input, func(data json.RawMessage, err error) {
			resCh <- interactiveCallResult{data: data, err: err}
		})
		_, err := awaitInteractiveCall(ctx, resCh)
		return err
	})
	p.bridge.SetInteractiveResize(func(ctx context.Context, input rpc.InteractiveResizeInput) error {
		resCh := make(chan interactiveCallResult, 1)
		p.admitInteractiveResize(input, func(data json.RawMessage, err error) {
			resCh <- interactiveCallResult{data: data, err: err}
		})
		_, err := awaitInteractiveCall(ctx, resCh)
		return err
	})
	p.bridge.SetInteractiveSignal(func(ctx context.Context, input rpc.InteractiveSignalInput) error {
		resCh := make(chan interactiveCallResult, 1)
		p.admitInteractiveSignal(input, func(data json.RawMessage, err error) {
			resCh <- interactiveCallResult{data: data, err: err}
		})
		_, err := awaitInteractiveCall(ctx, resCh)
		return err
	})
	p.bridge.SetInteractiveClose(func(ctx context.Context, input rpc.InteractiveCloseInput) error {
		resCh := make(chan interactiveCallResult, 1)
		p.admitInteractiveClose(input, func(data json.RawMessage, err error) {
			resCh <- interactiveCallResult{data: data, err: err}
		})
		_, err := awaitInteractiveCall(ctx, resCh)
		return err
	})
}

func awaitInteractiveCall(ctx context.Context, resCh <-chan interactiveCallResult) (json.RawMessage, error) {
	select {
	case res := <-resCh:
		return res.data, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
