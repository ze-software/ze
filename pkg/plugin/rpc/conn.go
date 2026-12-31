// Design: docs/architecture/api/ipc_protocol.md — plugin RPC connection
// Related: message.go — Request type, line parsing/formatting
// Related: framing.go — newline-delimited FrameReader/FrameWriter
// Related: mux.go — MuxConn multiplexer (consumes readFrame)
// Related: write_cancel.go — admission, bound and end of one write
// Related: bridge.go — DirectBridge for internal plugins
//
// Package rpc defines the canonical wire-format types and shared connection
// logic for the ze plugin RPC protocol.
//
// Wire format: #<id> <verb> [<json>]\n
// Requests:    #<id> <method> [<json-params>]\n
// Success:     #<id> ok [<json-result>]\n
// Error:       #<id> error [<json-error>]\n
//
// Both the engine (internal/plugin) and the SDK (pkg/plugin/sdk) import this
// package to ensure a single source of truth for RPC message structures and
// connection handling.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/taskguard"
)

// writeDeadliner is an optional interface for writers that support deadlines.
// net.Conn implements this; os.Stdout and SSH channels do not.
// When the writer does not support deadlines, writes may block longer
// but context cancellation on reads still prevents hangs.
type writeDeadliner interface {
	SetWriteDeadline(time.Time) error
}

// WriteTimeMax is the longest one write may hold a connection, whatever time its
// caller has left, and the time of a write whose context has no deadline. Then the
// write fails and the connection is closed. Whoever waits for the connection can rely
// on it: the write ahead of it has ended by then.
//
// It is generous enough to never trigger while the peer reads: a line of
// MaxMessageSize needs a peer that takes 560 KB in a second.
const WriteTimeMax = 30 * time.Second

// codeConnectionClosed is the doctor code of a connection that this side closed after
// a failed write. A plugin that loses its connection ends, which the daemon reports
// under the same code. internal/core/diagnostic describes it, and imports this package.
const codeConnectionClosed = "doctor-plugin-crashed"

// Conn provides newline-framed RPC communication over a network connection.
//
// Wire format: #<id> <verb> [<json>]\n
//
// A persistent reader goroutine (started lazily on first read operation) owns
// the FrameReader exclusively. Callers receive frames via a channel, avoiding
// per-call goroutine spawning. Writes use SetWriteDeadline for a time limit
// instead of a goroutine bridge.
//
// One connection carries the messages of many callers, so the end of one
// caller's context never costs the others the connection while the peer reads.
// A caller whose context ended before its write began writes nothing, and a
// write that has begun keeps at least writeInterruptGrace. No write holds the
// connection for longer than WriteTimeMax. A write that then
// times out, or that stops part-way through a line, closes the connection.
// NotSentError tells the first caller that the connection is good, and CloseCause
// keeps the timeout that closed one.
// CallRPCCancellable and CallCachedWrite opt out of the grace: their context
// interrupts the write at once.
//
// Conn supports two wiring modes:
//   - Single-socket: NewConn(conn, conn) -- read and write on the same socket.
//   - Cross-socket: NewConn(readConn, writeConn) -- read from one connection,
//     write to another. Used in tests with separate read/write endpoints.
//   - Stdio: NewConn(os.Stdin, os.Stdout) -- read from stdin, write to stdout.
//     Deadline-based write timeouts are skipped when the writer does not implement
//     SetWriteDeadline (e.g., os.File, SSH channels).
//
// Callers must call Close() to release resources. Close() unblocks the
// persistent reader by closing the read connection.
type Conn struct {
	reader      *FrameReader
	writer      *FrameWriter
	readCloser  io.ReadCloser
	writeCloser io.WriteCloser

	mu     sync.Mutex // Protects writes
	callMu sync.Mutex // Serializes CallRPC (write + read must be atomic)
	idSeq  atomic.Uint64

	// Persistent reader state (lazy-initialized via readerOnce).
	readerOnce sync.Once
	frameCh    chan []byte           // Successful frames from reader goroutine.
	readerDone chan struct{}         // Closed when reader goroutine exits.
	readerErr  atomic.Pointer[error] // Terminal error stored by reader on exit.

	// closeCause is the write timeout after which this side closed the connection
	// (keepCloseCause). It is stored before the close, and never cleared.
	closeCause atomic.Pointer[error]

	// Write watchdog for transports that do NOT implement SetWriteDeadline
	// (stdio via NewWithIO, SSH channels via adhoc.go). Deadline-capable
	// transports (net.Conn, net.Pipe) never arm the watchdog -- their write
	// path uses SetWriteDeadline instead, so this is zero-overhead for them.
	//
	// The timer is reused across writes (armed with Reset, disarmed with Stop
	// under c.mu) so the hot path allocates nothing after the first arm. When
	// a write blocks past watchdogWindow, fireWatchdog logs a warning, calls
	// the package write-watchdog hook (Prometheus counter), and closes the
	// connection to fail-fast (A-7). All watchdog fields are guarded by c.mu.
	watchdog       *time.Timer
	watchdogWindow time.Duration // 0 disables the watchdog.
	label          string        // Plugin/connection identity for logs+metrics.
}

// NewConn creates a Conn that reads from reader and writes to writer.
// For single-socket use, pass the same conn for both arguments.
// The arguments accept any io.ReadCloser/io.WriteCloser; net.Conn satisfies both.
// When the writer supports SetWriteDeadline (e.g., net.Conn), writes use
// deadline-based timeouts. Otherwise (e.g., os.Stdout), deadlines are skipped.
func NewConn(reader io.ReadCloser, writer io.WriteCloser) *Conn {
	return NewConnWithMaxRead(reader, writer, MaxMessageSize)
}

// NewConnWithMaxRead creates a Conn whose inbound FrameReader enforces maxRead
// bytes per line instead of MaxMessageSize. Writes keep MaxMessageSize.
func NewConnWithMaxRead(reader io.ReadCloser, writer io.WriteCloser, maxRead int) *Conn {
	return &Conn{
		reader:         NewFrameReaderMax(reader, maxRead),
		writer:         NewFrameWriter(writer),
		readCloser:     reader,
		writeCloser:    writer,
		watchdogWindow: WriteTimeMax,
	}
}

// SetLabel records a human-readable identity (typically the plugin name) used
// in write-watchdog warnings and metrics. Call once right after construction,
// before any concurrent writes.
func (c *Conn) SetLabel(label string) {
	c.mu.Lock()
	c.label = label
	c.mu.Unlock()
}

// SetWatchdogWindow overrides the write-watchdog window for transports that do
// not support SetWriteDeadline. A value <= 0 disables the watchdog. Call once
// right after construction, before any concurrent writes. Deadline-capable
// transports ignore this (they use SetWriteDeadline instead).
func (c *Conn) SetWatchdogWindow(d time.Duration) {
	c.mu.Lock()
	c.watchdogWindow = d
	c.mu.Unlock()
}

// writeWatchdogHook, when set, is invoked from fireWatchdog with the transport
// kind and connection label whenever a write stalls past the watchdog window.
// The engine wires this to a Prometheus counter at startup; it stays nil in
// standalone plugin processes (which have no engine metrics registry), where
// the warning log and fail-fast close still apply.
var writeWatchdogHook atomic.Pointer[func(transport, label string)]

// SetWriteWatchdogHook installs (or, with nil, clears) the process-wide write
// watchdog observer. Safe to call concurrently. Idempotent by last-writer.
func SetWriteWatchdogHook(fn func(transport, label string)) {
	if fn == nil {
		writeWatchdogHook.Store(nil)
		return
	}
	writeWatchdogHook.Store(&fn)
}

// transportKind returns a low-cardinality label describing the write transport,
// suitable for a Prometheus label. Only non-writeDeadliner writers reach the
// watchdog (net.Conn and *os.File pipes take the deadline path instead), so in
// practice this returns "pipe" (io.PipeWriter) or "stream" (SSH channels and
// other opaque io.WriteCloser transports).
func transportKind(w io.WriteCloser) string {
	switch w.(type) {
	case *os.File:
		return "file"
	case *io.PipeWriter:
		return "pipe"
	default:
		return "stream"
	}
}

// armWatchdogLocked starts (or restarts) the reusable watchdog timer. Caller
// MUST hold c.mu. No-op when the watchdog is disabled (window <= 0). The first
// arm allocates the timer via AfterFunc; subsequent arms reuse it via Reset,
// so the steady-state write path allocates nothing.
func (c *Conn) armWatchdogLocked() {
	if c.watchdogWindow <= 0 {
		return
	}
	if c.watchdog == nil {
		c.watchdog = time.AfterFunc(c.watchdogWindow, c.fireWatchdog)
		return
	}
	c.watchdog.Reset(c.watchdogWindow)
}

// disarmWatchdogLocked stops the watchdog after a write completes, and reports
// whether it had already fired. Caller MUST hold c.mu. armWatchdogLocked left
// the timer running for this write whenever the window is positive, so a Stop
// that reports false means the timer fired: the connection is already being
// torn down by fireWatchdog and the in-flight write returns an error, which is
// the intended fail-fast outcome. writeFailure reads that as the write's timeout
// only under a context deadline. With none, the write answers the error it got
// once fireWatchdog closed the writer, and nothing in it marks a timeout.
func (c *Conn) disarmWatchdogLocked() (fired bool) {
	if c.watchdog != nil {
		fired = !c.watchdog.Stop() && c.watchdogWindow > 0
	}
	return fired
}

// fireWatchdog runs (in the timer goroutine) when a write blocks past the
// watchdog window. It logs, notifies the metric hook, and closes both ends to
// unblock the stalled write. It must NOT take c.mu: the stalled writer holds it.
func (c *Conn) fireWatchdog() {
	kind := transportKind(c.writeCloser)
	slog.Warn("plugin rpc write stalled past watchdog window; closing connection (fail-fast)",
		"transport", kind, "label", c.label, "window", c.watchdogWindow)
	if p := writeWatchdogHook.Load(); p != nil {
		(*p)(kind, c.label)
	}
	c.keepCloseCause(os.ErrDeadlineExceeded)
	_ = c.readCloser.Close()
	_ = c.writeCloser.Close()
}

// WriteConn returns the underlying write connection as a net.Conn, or nil
// if the writer is not a net.Conn. Used for out-of-band operations
// (SCM_RIGHTS fd passing) that need the raw net.Conn.
func (c *Conn) WriteConn() net.Conn {
	if nc, ok := c.writeCloser.(net.Conn); ok {
		return nc
	}
	return nil
}

// Close closes the read connection, unblocking the persistent reader goroutine.
// Safe to call multiple times. Does not close the write connection separately
// (in single-socket mode they are the same connection).
func (c *Conn) Close() error {
	return c.readCloser.Close()
}

// Err reports the terminal error already observed by the connection reader.
// Safe for concurrent use. Nil does not probe the remote endpoint.
func (c *Conn) Err() error {
	if err := c.readerErr.Load(); err != nil {
		return *err
	}
	return nil
}

// startReader lazily starts the persistent reader goroutine. Safe to call
// multiple times -- sync.Once ensures the goroutine starts exactly once.
//
// MuxConn's readLoop calls readFrame (which calls startReader), so both
// Conn and MuxConn share the same persistent reader goroutine.
func (c *Conn) startReader() {
	c.readerOnce.Do(func() {
		c.frameCh = make(chan []byte, 1)
		c.readerDone = make(chan struct{})
		go c.readLoop(readerPanics().read)
	})
}

// readLoop is the persistent reader goroutine. It reads frames from the
// connection and pushes successful frames to frameCh. On error (EOF, broken
// pipe, close), it stores the error atomically, releases the FrameReader
// scanner buffer, and exits. The deferred close(readerDone) fires after
// readerErr is stored and releaseReader has dropped c.reader.
//
// boundary, the task's panic boundary, is deferred last so it runs first: a
// contained panic stores itself as readerErr and closes the connection before
// releaseReader drops the scanner buffer and readerDone closes.
func (c *Conn) readLoop(boundary taskguard.Task) {
	defer close(c.readerDone)
	defer c.releaseReader()
	defer boundary.Contain(c.describeConn, c.endAfterPanic)
	for {
		data, err := c.reader.Read()
		if err != nil {
			c.readerErr.Store(&err)
			return
		}
		c.frameCh <- data
	}
}

// releaseReader drops the FrameReader and its bufio.Scanner backing buffer once
// readLoop has stopped reading from it. MUST only be called from readLoop's
// exit path before readerDone is closed, so every goroutine synchronizing on
// readerDone or MuxConn.Done sees the released state without a data race.
func (c *Conn) releaseReader() {
	if c.reader != nil {
		c.reader.release()
		c.reader = nil
	}
}

// readFrame waits for the next frame from the persistent reader, respecting
// context cancellation. Returns the raw frame bytes or an error.
//
// A frame the reader already delivered outranks the reader's terminal error: a
// peer that writes its last line and closes the connection stores that error
// while the line is still queued, and the line is data the peer did send.
func (c *Conn) readFrame(ctx context.Context) ([]byte, error) {
	c.startReader()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case data := <-c.frameCh:
		return data, nil
	case <-c.readerDone:
		return c.queuedFrame()
	}
}

// queuedFrame returns a frame the reader delivered before it stopped, and the
// reason it stopped once none is left. The error was stored before readerDone
// was closed, so it is readable here.
func (c *Conn) queuedFrame() ([]byte, error) {
	select {
	case data := <-c.frameCh:
		return data, nil
	default:
		if errPtr := c.readerErr.Load(); errPtr != nil {
			return nil, *errPtr
		}
		return nil, fmt.Errorf("connection closed")
	}
}

// NextID generates a unique request ID.
func (c *Conn) NextID() uint64 {
	return c.idSeq.Add(1)
}

// writeAppended formats a line into a pooled buffer via the appender,
// appends the newline terminator, and writes the single buffer to the
// underlying writer under c.mu. Callers provide an Append* helper from
// message.go as the appender; the helper writes into the pool buffer
// with no intermediate allocation.
//
// It avoids both the Format*-side []byte allocation and FrameWriter.Write's
// per-call copy. writeLineWithContext also writes through it, for a line
// another function already formatted.
func (c *Conn) writeAppended(ctx context.Context, appender func([]byte) []byte) error {
	bp := getFrameBuf()
	defer putFrameBuf(bp)

	buf := appender(*bp)
	buf = append(buf, '\n')
	*bp = buf

	return c.writeFrame(ctx, buf)
}

// writeFrame writes one already-framed message, its newline terminator
// included, to the underlying writer under c.mu. The lock spans
// armWriteCancellation, the write, and finishWrite, so two goroutines writing at
// once never interleave a partial frame, and a write that failed part-way closes
// the connection before the next one begins.
//
// A call whose context ended, or whose deadline passed, before its write began
// writes nothing and gets a *NotSentError: ctx is checked before the lock, so an
// ended call does not wait for it, and again once the lock is held. A write that
// has begun can finish up to writeInterruptGrace after the context's deadline, and
// it then answers nil.
//
// It is the shared write core: writeAppended formats into a pooled buffer and
// calls it, and answerWriter hands it a line another package framed.
//
// A failed write is answered by writeFailure, with the write error wrapped as
// "write frame: %w". A net.Pipe whose remote end is closed never reaches the
// write: its SetWriteDeadline already fails, and that is returned as "set write
// deadline: %w".
func (c *Conn) writeFrame(ctx context.Context, buf []byte) error {
	if err := ctx.Err(); err != nil {
		return &NotSentError{cause: err}
	}

	if len(buf) > MaxMessageSize+1 {
		return fmt.Errorf("message exceeds maximum size %d", MaxMessageSize)
	}

	c.mu.Lock()
	guard, err := c.armWriteCancellation(ctx)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	n, writeErr := c.writer.RawWriter().Write(buf)
	if writeErr == nil && n != len(buf) {
		writeErr = io.ErrShortWrite
	}
	end := c.finishWrite(guard, writeErr, n > 0 && n < len(buf))
	c.mu.Unlock()

	if writeErr == nil {
		return nil
	}
	return c.writeFailure(ctx, end, fmt.Errorf("write frame: %w", writeErr))
}

// writeFailure answers for a write that failed. It is the one decision every
// write path takes (writeFrame, which writeAppended, answerWriter and
// writeLineWithContext reach, and writeBatchWithDeadline), so one dead plugin
// reads the same cause on every call. writeErr is the failure as its path
// wrapped it, and end is what finishWrite learned about the write. It MUST be
// called without c.mu: it logs.
//
// The answer, in order:
//   - ctx.Err(), once the context has ended.
//   - context.DeadlineExceeded, under a context deadline, when the write itself
//     timed out: the transport ended it at its write deadline
//     (os.ErrDeadlineExceeded), which armWriteCancellation sets, or the watchdog
//     fired on a transport with no write deadline.
//   - writeErr for any other failure, above all a socket whose peer closed
//     (EPIPE, ECONNRESET), so the caller learns the connection is gone rather
//     than that it was slow.
//
// With no context deadline, a write that the transport ended answers writeErr too,
// which then wraps os.ErrDeadlineExceeded: WriteTimeMax has passed.
//
// With no context deadline, a write the watchdog ended answers writeErr: the
// error the write returned once fireWatchdog closed the writer (io.ErrClosedPipe
// for an io.Pipe), with nothing in it marking a timeout. The watchdog's WARN line
// and its metric hook are then the only record that the write stalled.
//
// On TLS, a timeout is not confined to the write that timed out. A forked plugin
// reaches the engine over TLS (sdk dialAndAuth), and crypto/tls documents:
// "After a [Conn.Write] has timed out, the TLS state is corrupt and all future
// writes will return the same error." finishWrite therefore closed the connection
// (end.streamClosed), and every later call answers that it is closed instead of
// repeating a timeout it did not have. The caller learns only that it was late,
// so the WARN line here, one for each connection, and CloseCause are the record of
// why the connection ended. The two cancellable calls write no such line: the
// CancellationUnsettledError of their caller names the write.
func (c *Conn) writeFailure(ctx context.Context, end writeEnd, writeErr error) error {
	if end.streamClosed {
		slog.Warn("message connection closed: the other side did not take a whole message, "+
			"and no later message can follow one that was cut; check why the side that the label names stopped reading",
			"label", c.label, "error", writeErr, "code", codeConnectionClosed, "fix", "ze show doctor")
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	_, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return writeErr
	}
	// ctx.Err() can still be nil here for two reasons. The kernel or net.Pipe can end
	// the write before Go's context timer has updated it, and a caller with more than
	// WriteTimeMax left has time after the write has none. Both are a timeout.
	if errors.Is(writeErr, os.ErrDeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if end.watchdogFired {
		return context.DeadlineExceeded
	}
	return writeErr
}

// AnswerWriter returns the writer one answer sequence is written to. Each Write
// takes ONE framed line, its newline included, and puts it on the wire under
// the connection's write lock, so no other writer interleaves a line into the
// middle of an answer. The producer is WriteRecordAnswer or WriteDocumentAnswer
// (answer_write.go), which frame every line they write.
//
// The returned writer is for the one answer it is created for, and it MUST NOT
// outlive the call that created it. Safe for concurrent use in the sense that
// each Write is one atomic frame; the lines of one answer are written in order
// by the one goroutine producing them.
func (c *Conn) AnswerWriter(ctx context.Context) io.Writer {
	return answerWriter{conn: c, ctx: ctx}
}

// answerWriter is the one-answer writer AnswerWriter returns.
type answerWriter struct {
	conn *Conn
	// ctx is held rather than passed because io.Writer states no context
	// parameter, and every line of an answer must carry the deadline of the
	// call that produced it. AnswerWriter's doc states the lifetime that makes
	// this safe.
	ctx context.Context //nolint:containedctx // io.Writer has no ctx parameter; see AnswerWriter
}

// Write puts one framed answer line on the wire. line MUST already end with the
// newline that terminates a message, and MUST be one whole line: this writer
// frames nothing and buffers nothing.
func (w answerWriter) Write(line []byte) (int, error) {
	if err := w.conn.writeFrame(w.ctx, line); err != nil {
		return 0, err
	}
	return len(line), nil
}

// writeLineWithContext writes one line that carries no newline terminator. It
// copies the line into a pooled buffer through writeAppended, which adds the
// terminator, so the line takes writeFrame's lock, write deadline, watchdog,
// size limit and failure answer (writeFailure), and no second copy of them.
//
// Only tests call it, with a line FormatRequest built. Production callers
// format straight into the pooled buffer through writeAppended.
func (c *Conn) writeLineWithContext(ctx context.Context, line []byte) error {
	return c.writeAppended(ctx, func(buf []byte) []byte {
		return append(buf, line...)
	})
}

// ReadRequest reads the next incoming RPC request from the read connection.
// Parses #<id> <method> [<json>] format.
// Uses the persistent reader -- no goroutine is spawned per call.
func (c *Conn) ReadRequest(ctx context.Context) (*Request, error) {
	data, err := c.readFrame(ctx)
	if err != nil {
		return nil, err
	}
	id, verb, payload, err := ParseLine(data)
	if err != nil {
		return nil, fmt.Errorf("parse request: %w", err)
	}
	return &Request{
		ID:     id,
		Method: verb,
		Params: json.RawMessage(payload),
	}, nil
}

// SendResult sends a successful RPC response.
func (c *Conn) SendResult(ctx context.Context, id uint64, data any) error {
	var result json.RawMessage
	if data != nil {
		var err error
		result, err = json.Marshal(data)
		if err != nil {
			return fmt.Errorf("marshal result data: %w", err)
		}
	}
	return c.writeAppended(ctx, func(buf []byte) []byte {
		return AppendResult(buf, id, result)
	})
}

// SendOK sends an empty successful RPC response.
func (c *Conn) SendOK(ctx context.Context, id uint64) error {
	return c.writeAppended(ctx, func(buf []byte) []byte {
		return AppendOK(buf, id)
	})
}

// SendError sends an error RPC response.
func (c *Conn) SendError(ctx context.Context, id uint64, message string) error {
	payload := NewErrorPayload("error", message)
	return c.writeAppended(ctx, func(buf []byte) []byte {
		return AppendError(buf, id, payload)
	})
}

// SendCodedError sends an error RPC response with a specific error code.
func (c *Conn) SendCodedError(ctx context.Context, id uint64, code, message string) error {
	payload := NewErrorPayload(code, message)
	return c.writeAppended(ctx, func(buf []byte) []byte {
		return AppendError(buf, id, payload)
	})
}

// CallRPC sends an RPC request and waits for the response.
// Returns the result JSON payload on success, or an *RPCCallError on RPC error.
// Serialized via callMu: concurrent callers block until the previous call completes.
func (c *Conn) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.callMu.Lock()
	defer c.callMu.Unlock()

	id := c.NextID()

	// Marshal params.
	var paramsRaw json.RawMessage
	if params != nil {
		var err error
		paramsRaw, err = json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal params: %w", err)
		}
	}

	writeErr := c.writeAppended(ctx, func(buf []byte) []byte {
		return AppendRequest(buf, id, method, paramsRaw)
	})
	if writeErr != nil {
		return nil, fmt.Errorf("send request: %w", writeErr)
	}

	// Read response frame via persistent reader.
	data, err := c.readFrame(ctx)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	return parseResponse(data, id)
}

// batchFrameOverhead is the maximum size of the non-event portion of a batch
// frame: #<id> ze-plugin-callback:deliver-batch {"events":[]}\n
// Conservative upper bound covering a 20-digit ID.
const batchFrameOverhead = 128

// CallBatchRPC writes deliver-batch frame(s) and reads response(s). If the
// events would produce a frame exceeding MaxMessageSize, the batch is split
// into sub-batches that each fit within the limit. Serialized via callMu.
//
// A batch whose context ended before a later sub-batch was written returns a
// *BatchCutError, and the caller can go on. That is the only cut it reports: a
// sub-batch that was answered late or refused ends the batch with that error, unlike
// in MuxConn. Nothing here matches an answer to its call, so a late answer would be
// read as the answer to the next call, and the connection cannot be used further.
//
// An event that fits in no frame is refused as in MuxConn (EventsTooLargeError): the
// peer would end the connection over it.
func (c *Conn) CallBatchRPC(ctx context.Context, events [][]byte) (json.RawMessage, error) {
	if err := refuseOversized(events); err != nil {
		return nil, err
	}

	c.callMu.Lock()
	defer c.callMu.Unlock()

	// Estimate total frame size.
	frameSize := batchFrameOverhead
	for i, e := range events {
		if i > 0 {
			frameSize++ // comma separator
		}
		frameSize += len(e)
	}

	// Fast path: single frame (common case).
	if frameSize <= MaxMessageSize {
		return c.callBatchOnce(ctx, events)
	}

	// Slow path: split into sub-batches that each fit within MaxMessageSize.
	maxPayload := MaxMessageSize - batchFrameOverhead
	var lastResp json.RawMessage
	start := 0

	for start < len(events) {
		end := start
		size := 0

		for end < len(events) {
			eventSize := len(events[end])
			if end > start {
				eventSize++ // comma separator
			}
			if size+eventSize > maxPayload && end > start {
				break
			}
			size += eventSize
			end++
		}

		resp, err := c.callBatchOnce(ctx, events[start:end])
		if err != nil {
			return nil, splitBatchError(err, start)
		}
		lastResp = resp
		start = end
	}

	return lastResp, nil
}

// callBatchOnce writes a single deliver-batch frame and reads its response.
// MUST be called with callMu held.
func (c *Conn) callBatchOnce(ctx context.Context, events [][]byte) (json.RawMessage, error) {
	id := c.idSeq.Add(1)

	if err := c.writeBatchWithDeadline(ctx, id, events); err != nil {
		return nil, fmt.Errorf("send batch: %w", err)
	}

	data, err := c.readFrame(ctx)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	return parseResponse(data, id)
}

// writeBatchWithDeadline writes a batch frame under the rules writeFrame states:
// the same admission, write deadline (armWriteCancellation) and end
// (finishWrite), all under c.mu. When the writer does not support
// SetWriteDeadline, the watchdog guards the write instead. A failed write is
// answered by writeFailure, with the error writeBatchFrame wrapped as "write
// batch frame: %w", so a closed peer reads the same on event delivery as on
// CallRPC.
func (c *Conn) writeBatchWithDeadline(ctx context.Context, id uint64, events [][]byte) error {
	if err := ctx.Err(); err != nil {
		return &NotSentError{cause: err}
	}

	c.mu.Lock()
	guard, err := c.armWriteCancellation(ctx)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	partial, writeErr := writeBatchFrame(c.writer.RawWriter(), id, events)
	end := c.finishWrite(guard, writeErr, partial)
	c.mu.Unlock()

	if writeErr == nil {
		return nil
	}
	return c.writeFailure(ctx, end, writeErr)
}

// WriteRawFrame writes one message that is already framed, its newline terminator
// included. It has no context, so writeFrame bounds it by WriteTimeMax and
// closes the connection after a cut write, as for every other message.
func (c *Conn) WriteRawFrame(data []byte) error {
	return c.writeFrame(context.Background(), data)
}

// parseResponse interprets a response line and returns the result payload
// or an RPCCallError. Verifies the response ID matches the expected ID.
func parseResponse(data []byte, expectedID uint64) (json.RawMessage, error) {
	id, verb, payload, err := ParseLine(data)
	if err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if id != expectedID {
		return nil, fmt.Errorf("response id mismatch: sent %d, got %d", expectedID, id)
	}

	if verb == StatusOK {
		if len(payload) == 0 {
			return nil, nil
		}
		return json.RawMessage(payload), nil
	}
	if verb == StatusError {
		return nil, parseRPCError(payload)
	}
	return nil, fmt.Errorf("unexpected response verb %q", verb)
}
