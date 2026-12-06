// Design: docs/architecture/api/ipc_protocol.md — newline-delimited frame I/O
// Detail: batch.go — batched event delivery frame construction
// Related: conn.go — Conn uses FrameReader/FrameWriter for RPC framing
// Related: message.go — RPC wire message types and line parsing

package rpc

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
)

// frameBufInitial is the initial capacity of a pooled frame buffer. Most
// RPC lines (<1KB: #id method json-payload) fit without growth. Larger
// events (e.g. UPDATE structured events) grow the underlying slice via
// append; buffers are returned to the pool only if their capacity stays
// below frameBufMax to avoid a single large batch permanently inflating
// the pool.
const (
	frameBufInitial = 4 * 1024
	frameBufMax     = 64 * 1024
)

// framePool provides reusable buffers for every per-request, per-
// response, and per-event RPC line. One buffer is acquired, the
// caller's Append* helper writes into it, the newline is appended, the
// single buf is written to the wire, then the buffer is returned.
//
// sync.Pool is the right shape: plugin-rpc Conns are shared across
// goroutines (SendResult/SendOK/SendError from dispatch goroutines,
// CallRPC from the caller goroutine, event emitters) and sync.Pool's
// per-P local cache removes Get/Put contention.
var framePool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, frameBufInitial)
		return &buf
	},
}

// getFrameBuf returns a pooled frame buffer re-sliced to zero length.
func getFrameBuf() *[]byte {
	bp, ok := framePool.Get().(*[]byte)
	if !ok {
		b := make([]byte, 0, frameBufInitial)
		bp = &b
	}
	*bp = (*bp)[:0]
	return bp
}

// putFrameBuf returns a frame buffer to the pool. Buffers that grew
// beyond frameBufMax are dropped so a single large frame cannot
// permanently inflate pooled memory.
func putFrameBuf(bp *[]byte) {
	if cap(*bp) > frameBufMax {
		return
	}
	*bp = (*bp)[:0]
	framePool.Put(bp)
}

// answerLineInitial is the initial capacity of a pooled answer line buffer. A
// head, a terminator and most record lines fit it. A wider record grows the
// slice once, and every later line of that answer reuses the grown one, as does
// every answer that takes the buffer after it.
const answerLineInitial = 512

// answerLinePool holds the line buffers answers write through. It is framePool's
// policy exactly, and a population of its own: a sync.Pool of *[]byte, grown by
// append and dropped above frameBufMax, so one wide line cannot inflate what
// every later one holds.
//
// The populations are apart because the two hold a buffer for different lengths
// of time and at different widths. A request, response or event line takes one
// and gives it back inside a single call, and an event line carries a whole
// batch. An ANSWER holds one for its whole walk, which is one line for each row
// and can be a million rows, and each of those lines carries one record.
//
// Shared, a walk that runs for a second would hold a buffer out of the
// population every request line draws on. Each population would also be seeded
// for the other's width.
var answerLinePool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, answerLineInitial)
		return &buf
	},
}

// AnswerLineBuffer returns the buffer one answer writes every one of its lines
// through: the head, each record and the terminator. It arrives empty, and each
// line is written from the START of it. A line is therefore exactly as long as
// it was written, and carries none of the bytes the line before it left there.
//
// The caller MUST return it with ReleaseAnswerLineBuffer on every path out of
// the answer, the paths that end in an error included. A path that does not
// costs the pool one buffer for each answer it writes.
//
// The buffer MUST NOT outlive the answer, and no line written into it may be
// kept after the io.Writer call that took it. A writer that retains one reads
// another answer's bytes once the buffer is reused.
//
// Both ends of the plugin connection take their answer line from here, and so
// does the SSH exec channel's frame (answerFrame,
// internal/component/ssh/answer.go). One answer holds one buffer whichever
// channel carries it.
func AnswerLineBuffer() *[]byte {
	line, ok := answerLinePool.Get().(*[]byte)
	if !ok {
		buf := make([]byte, 0, answerLineInitial)
		line = &buf
	}
	*line = (*line)[:0]
	return line
}

// ReleaseAnswerLineBuffer returns an answer's line buffer to the pool. It MUST
// be called exactly once for each AnswerLineBuffer, and the buffer MUST NOT be
// written after it.
//
// A buffer that grew past frameBufMax is dropped rather than pooled, so one
// wide answer cannot inflate what every later answer holds.
func ReleaseAnswerLineBuffer(line *[]byte) {
	if cap(*line) > frameBufMax {
		return
	}
	*line = (*line)[:0]
	answerLinePool.Put(line)
}

// MaxMessageSize is the maximum allowed message size (16 MB).
const MaxMessageSize = 16 * 1024 * 1024

// ErrMessageTooLong is returned by FrameReader.Read when a wire line exceeds
// the reader's configured maximum size.
var ErrMessageTooLong = errors.New("message exceeds maximum size")

// initialBufSize is the initial read buffer size (4 KB), matching
// frameBufInitial. bufio.Scanner grows this buffer automatically up to
// maxSize+1 (default MaxMessageSize = 16 MiB) when a larger wire line arrives.
const initialBufSize = 4 * 1024

// FrameReader reads one wire line at a time from an io.Reader.
//
// A line ends with exactly one `\n` and never with `\r\n`. An answer line
// states its own width, so it is taken by that count and a value inside it may
// hold a raw `\n` or `\r`; every other line ends at its newline
// (ScanAnswerLines).
type FrameReader struct {
	scanner *bufio.Scanner
	maxSize int
}

// NewFrameReader creates a FrameReader that reads one wire line at a time,
// bounded by MaxMessageSize (16 MiB).
func NewFrameReader(r io.Reader) *FrameReader {
	return NewFrameReaderMax(r, MaxMessageSize)
}

// NewFrameReaderMax creates a FrameReader that accepts wire lines of at most
// maxSize bytes (excluding the trailing newline) and rejects longer lines with
// an error wrapping ErrMessageTooLong.
func NewFrameReaderMax(r io.Reader, maxSize int) *FrameReader {
	if maxSize <= 0 {
		panic("BUG: rpc.NewFrameReaderMax: maxSize must be positive")
	}
	scanner := bufio.NewScanner(r)
	initSize := min(initialBufSize, maxSize+1)
	// maxSize+1 because bufio.Scanner's max is exclusive (token must be
	// < max), and a line of exactly maxSize needs its newline held too.
	scanner.Buffer(make([]byte, initSize), maxSize+1)
	scanner.Split(scanAnswerLinesMax(maxSize))
	return &FrameReader{scanner: scanner, maxSize: maxSize}
}

// ScanAnswerLines is the bufio.SplitFunc every reader of this protocol frames
// with. It replaces bufio.ScanLines, which is wrong here twice over.
//
// An answer line states its own width: a number field is the digits a space
// closes and a text field states its byte count, so this takes exactly that many
// bytes and REQUIRES the byte after
// them to be the newline that ends the line. No payload is searched for one, so
// a raw `\n` inside a value is DATA rather than a frame boundary and no writer
// has to rewrite it before it reaches the wire.
//
// And a line ends with exactly one `\n`, never with `\r\n`. bufio.ScanLines
// strips a trailing `\r`, which is right for a text file and wrong here: it
// would leave a stated count disagreeing with the bytes that arrived, and it
// would take a `\r` a producer put INSIDE a counted value. Nothing is stripped
// here, and a `\r` where the newline belongs is refused by name.
//
// A line that does not open as an answer line -- a request, a response -- is
// framed by its newline, which is the one place this genuinely scans and it
// uses bytes.IndexByte to do it.
//
// It is for a stream that CARRIES answer lines, and MUST NOT be put on one that
// carries an operator's plain text. Text is framed by the bytes it holds, so a
// line that happens to open with a kind word and fields that parse is taken by
// the width those fields state, and a byte that is not the newline where the
// arithmetic ends is refused: the scan then stops and delivers nothing, the
// lines already read included. A plain-text stream takes ScanLinesKeepingReturns
// instead, which is the same refusal to strip a `\r` with none of the width
// arithmetic.
func ScanAnswerLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	return splitAnswerLines(data, atEOF, MaxMessageSize)
}

func scanAnswerLinesMax(maxSize int) bufio.SplitFunc {
	return func(data []byte, atEOF bool) (int, []byte, error) {
		return splitAnswerLines(data, atEOF, maxSize)
	}
}

func splitAnswerLines(data []byte, atEOF bool, maxSize int) (advance int, token []byte, err error) {
	switch width, state := answerLineWidth(data); state {
	case answerLineStated:
		return scanStatedLineMax(data, atEOF, width, maxSize)
	case answerLinePartial:
		if atEOF {
			return 0, nil, fmt.Errorf("answer line states a field wider than the %d bytes that arrived before the stream ended", len(data))
		}
		return 0, nil, nil
	case answerLineOther:
		// Framed by its newline, below.
	default:
		panic("BUG: answer line classifier returned an unknown state")
	}

	advance, token, err = ScanLinesKeepingReturns(data, atEOF)
	if err == nil && len(token) > maxSize {
		return 0, nil, fmt.Errorf("%w %d", ErrMessageTooLong, maxSize)
	}
	return advance, token, err
}

// ScanLinesKeepingReturns is the bufio.SplitFunc for a stream that carries no
// answer line: the daemon's rendering of a command, which is whatever text the
// command produced.
//
// It splits on `\n` and strips NOTHING. That is the one thing bufio.ScanLines
// gets wrong here: a `\r` an operator's data holds is data, and stripping it
// hands the caller bytes the daemon did not send.
//
// It states no width and reads no field, which is what separates it from
// ScanAnswerLines. Text is not a frame: a rendering line that happens to open
// with a kind word carries no count, and measuring it by one would refuse the
// whole stream over a coincidence.
func ScanLinesKeepingReturns(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if end := bytes.IndexByte(data, '\n'); end >= 0 {
		return end + 1, data[:end], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// scanStatedLineMax frames one answer line by the width it states. The count is
// bounded BEFORE anything is sliced, so a count an attacker chose cannot become
// a buffer this reader grows to hold.
func scanStatedLineMax(data []byte, atEOF bool, width uint64, maxSize int) (int, []byte, error) {
	if width > uint64(maxSize) {
		return 0, nil, fmt.Errorf("%w: answer line states %d bytes, past the %d-byte maximum", ErrMessageTooLong, width, maxSize)
	}
	end := int(width)
	if len(data) <= end {
		if atEOF {
			return 0, nil, fmt.Errorf("answer line states %d bytes and %d arrived before the stream ended", end, len(data))
		}
		return 0, nil, nil
	}
	if data[end] != '\n' {
		return 0, nil, fmt.Errorf("answer line of %d bytes is terminated by %q, want exactly one newline", end, string(rune(data[end])))
	}
	return end + 1, data[:end], nil
}

// Read returns the next newline-delimited message.
// Returns io.EOF when no more messages are available.
func (fr *FrameReader) Read() ([]byte, error) {
	if fr.scanner.Scan() {
		msg := fr.scanner.Bytes()
		// Return a copy to avoid scanner buffer reuse issues
		result := make([]byte, len(msg))
		copy(result, msg)
		return result, nil
	}
	if err := fr.scanner.Err(); err != nil {
		// Check if this is a token-too-long error (oversized message)
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, fmt.Errorf("%w %d", ErrMessageTooLong, fr.maxSize)
		}
		return nil, err
	}
	return nil, io.EOF
}

// release drops the underlying bufio.Scanner and its backing read buffer once
// the reader will never be read again. The caller MUST own exclusive access to
// the FrameReader with no concurrent or subsequent Read calls.
func (fr *FrameReader) release() {
	fr.scanner = nil
}

// FrameWriter writes newline-terminated messages to an io.Writer.
type FrameWriter struct {
	w io.Writer
}

// NewFrameWriter creates a FrameWriter that writes newline-terminated messages.
func NewFrameWriter(w io.Writer) *FrameWriter {
	return &FrameWriter{w: w}
}

// RawWriter returns the underlying io.Writer for direct access.
// Used by batch delivery to write pooled frames without FrameWriter allocation.
func (fw *FrameWriter) RawWriter() io.Writer {
	return fw.w
}

// Write sends a message followed by a newline terminator.
func (fw *FrameWriter) Write(msg []byte) error {
	if len(msg) > MaxMessageSize {
		return fmt.Errorf("message exceeds maximum size %d", MaxMessageSize)
	}
	buf := make([]byte, len(msg)+1)
	copy(buf, msg)
	buf[len(msg)] = '\n'
	_, err := fw.w.Write(buf)
	if err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

// WriteRaw writes pre-framed data directly. The caller must include the newline
// terminator. Used by batch delivery to bypass the per-frame allocation.
func (fw *FrameWriter) WriteRaw(data []byte) error {
	_, err := fw.w.Write(data)
	if err != nil {
		return fmt.Errorf("write raw frame: %w", err)
	}
	return nil
}
