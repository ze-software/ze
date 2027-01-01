// Design: docs/architecture/api/ipc_protocol.md -- ze-cli bounded line codec and gzip+base64 envelope.
// Related: messages.go -- ze-cli v1 constants and wire message payloads.
// Related: server.go -- server-side request framing and response encoding.
// Related: client.go -- client-side response/push framing and request encoding.

package protocol

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// FrameKind classifies one decoded or encoded ze-cli wire line.
type FrameKind uint8

const (
	// FrameKindUnspecified is the invalid zero FrameKind.
	FrameKindUnspecified FrameKind = iota
	// FrameKindRequest represents a client control line: #<id> <method> [<json>].
	FrameKindRequest
	// FrameKindOK represents a success response line: #<id> ok [<json>].
	FrameKindOK
	// FrameKindError represents an error response line: #<id> error [<json>].
	FrameKindError
	// FrameKindPush represents a server push line: !<sid> <event> [<json>].
	FrameKindPush
)

const (
	maxUint64Digits   = textbuf.Uint64DigitsMax
	initialScanBuf    = 4096
	defaultFixCommand = "ze ssh"
)

var (
	// ErrControlTooLarge reports an incoming or outgoing control request exceeding MaxControlBytes.
	ErrControlTooLarge = errors.New("ze-cli control line exceeds maximum size")
	// ErrFrameTooLarge reports an incoming or outgoing response/push frame exceeding MaxFrameBytes.
	ErrFrameTooLarge = errors.New("ze-cli frame exceeds maximum size")
	// ErrDecompressedTooLarge reports a gzip+base64 payload expanding past MaxDecompressedBytes.
	ErrDecompressedTooLarge = errors.New("ze-cli decompressed payload exceeds maximum size")
	// ErrMalformedFrame reports a syntactically invalid wire line or JSON object payload.
	ErrMalformedFrame = errors.New("malformed ze-cli wire frame")
	// ErrUnsupportedProtocolVersion reports an unknown negotiated protocol-version.
	ErrUnsupportedProtocolVersion = errors.New("unsupported ze-cli protocol version")
)

// Frame represents one parsed or outgoing ze-cli wire message.
type Frame struct {
	Kind    FrameKind
	ID      uint64
	Verb    string
	Payload json.RawMessage
}

// FramingError carries a framing failure along with an optional parsed #<id> so
// the server can report an #<id> error before closing an unsynchronized stream.
type FramingError struct {
	ID  uint64
	Err error
}

func (e *FramingError) Error() string {
	return e.Err.Error()
}

func (e *FramingError) Unwrap() error {
	return e.Err
}

// FrameReader reads bounded newline-delimited frames from an io.Reader.
//
// NOT safe for concurrent use; one reader goroutine owns ReadFrame.
type FrameReader struct {
	r        *bufio.Reader
	maxBytes int
	buf      []byte
}

// NewFrameReader constructs a FrameReader enforcing maxBytes per line (excluding
// the trailing '\n'). Panics with BUG only when maxBytes <= 0.
func NewFrameReader(r io.Reader, maxBytes int) *FrameReader {
	if maxBytes <= 0 {
		panic("BUG: protocol.NewFrameReader requires positive maxBytes")
	}
	return &FrameReader{
		r:        bufio.NewReaderSize(r, min(initialScanBuf, maxBytes+1)),
		maxBytes: maxBytes,
		buf:      make([]byte, 0, min(initialScanBuf, maxBytes+1)),
	}
}

// ReadFrame reads one newline-delimited frame and decodes it within maxBytes.
// Returns io.EOF when the stream ends cleanly at a line boundary.
func (fr *FrameReader) ReadFrame() (Frame, error) {
	if fr == nil {
		return Frame{}, io.EOF
	}
	if fr.r == nil {
		return Frame{}, io.EOF
	}
	line, err := fr.readBoundedLine()
	if err != nil {
		return Frame{}, err
	}
	return DecodeFrame(line, fr.maxBytes)
}

func (fr *FrameReader) readBoundedLine() ([]byte, error) {
	fr.buf = fr.buf[:0]
	for {
		frag, err := fr.r.ReadSlice('\n')
		if len(frag) > 0 {
			hasNewline := frag[len(frag)-1] == '\n'
			take := frag
			if hasNewline {
				take = frag[:len(frag)-1]
			}
			if len(fr.buf)+len(take) > fr.maxBytes {
				if len(fr.buf) < 64 {
					need := min(len(take), 64-len(fr.buf))
					fr.buf = append(fr.buf, take[:need]...)
				}
				return nil, newFramingError(
					fr.buf,
					fmt.Errorf("%w (%d bytes limit)", limitErrorFor(fr.maxBytes), fr.maxBytes),
				)
			}
			fr.buf = append(fr.buf, take...)
			if hasNewline {
				return fr.buf, nil
			}
		}
		if err == nil {
			continue
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(fr.buf) == 0 {
				return nil, io.EOF
			}
			return nil, newFramingError(
				fr.buf,
				fmt.Errorf("%w: truncated frame before newline", ErrMalformedFrame),
			)
		}
		return nil, err
	}
}

func limitErrorFor(maxBytes int) error {
	if maxBytes <= MaxControlBytes {
		return ErrControlTooLarge
	}
	return ErrFrameTooLarge
}

func newFramingError(prefix []byte, err error) *FramingError {
	fe := &FramingError{Err: err}
	if id, ok := peekFrameID(prefix); ok {
		fe.ID = id
	}
	return fe
}

func peekFrameID(prefix []byte) (uint64, bool) {
	if len(prefix) < 2 {
		return 0, false
	}
	if prefix[0] != '#' {
		return 0, false
	}
	id, _, ok := parseUint64Space(prefix[1:])
	return id, ok
}

// DecodeFrame parses one wire line (without trailing '\n') bounded by maxBytes
// and unwraps any gzip+base64 compressed payload bounded by MaxDecompressedBytes.
func DecodeFrame(line []byte, maxBytes int) (Frame, error) {
	if maxBytes <= 0 {
		return Frame{}, fmt.Errorf("%w: invalid frame bound %d", ErrMalformedFrame, maxBytes)
	}
	if len(line) == 0 {
		return Frame{}, fmt.Errorf("%w: empty frame", ErrMalformedFrame)
	}
	if len(line) > maxBytes {
		return Frame{}, newFramingError(
			line,
			fmt.Errorf("%w (%d > %d)", limitErrorFor(maxBytes), len(line), maxBytes),
		)
	}
	if line[len(line)-1] == '\r' {
		return Frame{}, fmt.Errorf("%w: carriage return before newline", ErrMalformedFrame)
	}

	prefix := line[0]
	if prefix != '#' && prefix != '!' {
		return Frame{}, fmt.Errorf("%w: invalid frame prefix %q", ErrMalformedFrame, prefix)
	}

	id, consumed, ok := parseUint64Space(line[1:])
	if !ok {
		return Frame{}, fmt.Errorf("%w: invalid correlation or stream id", ErrMalformedFrame)
	}

	rest := line[1+consumed:]
	if len(rest) == 0 {
		return Frame{}, &FramingError{
			ID:  conditionalID(prefix, id),
			Err: fmt.Errorf("%w: missing verb after id", ErrMalformedFrame),
		}
	}

	verb, payloadBytes, hasSpace := bytes.Cut(rest, []byte(" "))
	if !validToken(verb) {
		return Frame{}, &FramingError{
			ID:  conditionalID(prefix, id),
			Err: fmt.Errorf("%w: invalid verb %q", ErrMalformedFrame, verb),
		}
	}

	kind, err := classifyFrame(prefix, verb)
	if err != nil {
		return Frame{}, &FramingError{
			ID:  conditionalID(prefix, id),
			Err: err,
		}
	}

	var payload json.RawMessage
	if hasSpace {
		if len(payloadBytes) == 0 {
			return Frame{}, &FramingError{
				ID:  conditionalID(prefix, id),
				Err: fmt.Errorf("%w: trailing space with empty JSON payload", ErrMalformedFrame),
			}
		}
		var unwrapErr error
		payload, unwrapErr = unwrapPayload(payloadBytes)
		if unwrapErr != nil {
			return Frame{}, &FramingError{
				ID:  conditionalID(prefix, id),
				Err: unwrapErr,
			}
		}
	}

	return Frame{
		Kind:    kind,
		ID:      id,
		Verb:    string(verb),
		Payload: payload,
	}, nil
}

func conditionalID(prefix byte, id uint64) uint64 {
	if prefix == '#' {
		return id
	}
	return 0
}

func classifyFrame(prefix byte, verb []byte) (FrameKind, error) {
	if prefix == '!' {
		switch string(verb) {
		case PushEventData, PushEventEnd:
			return FrameKindPush, nil
		default:
			return FrameKindUnspecified, fmt.Errorf("%w: unknown push event %q", ErrMalformedFrame, verb)
		}
	}
	if string(verb) == "ok" {
		return FrameKindOK, nil
	}
	if string(verb) == "error" {
		return FrameKindError, nil
	}
	return FrameKindRequest, nil
}

func parseUint64Space(data []byte) (id uint64, consumed int, ok bool) {
	if len(data) == 0 {
		return 0, 0, false
	}
	digits := 0
	for i, b := range data {
		if b == ' ' {
			if digits == 0 {
				return 0, 0, false
			}
			return id, i + 1, true
		}
		if b < '0' {
			return 0, 0, false
		}
		if b > '9' {
			return 0, 0, false
		}
		digits++
		if digits > maxUint64Digits {
			return 0, 0, false
		}
		d := uint64(b - '0')
		if id > (1<<64-1-d)/10 {
			return 0, 0, false
		}
		id = id*10 + d
	}
	return 0, 0, false
}

func validToken(tok []byte) bool {
	if len(tok) == 0 {
		return false
	}
	for _, b := range tok {
		if b <= ' ' {
			return false
		}
		if b >= 0x7f {
			return false
		}
	}
	return true
}

func isJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 {
		return false
	}
	if trimmed[0] != '{' {
		return false
	}
	return json.Valid(trimmed)
}

func unwrapPayload(raw []byte) (json.RawMessage, error) {
	if !isJSONObject(raw) {
		return nil, fmt.Errorf("%w: payload must be a valid JSON object", ErrMalformedFrame)
	}
	if !bytes.Contains(raw, []byte(`"encoding"`)) {
		copied := make([]byte, len(raw))
		copy(copied, raw)
		return json.RawMessage(copied), nil
	}

	var env CompressedEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: decode envelope: %w", ErrMalformedFrame, err)
	}
	if env.Encoding == "" {
		copied := make([]byte, len(raw))
		copy(copied, raw)
		return json.RawMessage(copied), nil
	}
	if env.Encoding != CompressionGzipBase64 {
		return nil, fmt.Errorf("%w: unsupported compression encoding %q", ErrMalformedFrame, env.Encoding)
	}

	compressed, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64 payload: %w", ErrMalformedFrame, err)
	}

	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid gzip payload: %w", ErrMalformedFrame, err)
	}
	defer gz.Close() //nolint:errcheck // Read-only decompressor close after bounded read.

	limited := io.LimitReader(gz, MaxDecompressedBytes+1)
	decompressed, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: decompress payload: %w", ErrMalformedFrame, err)
	}
	if len(decompressed) > MaxDecompressedBytes {
		return nil, fmt.Errorf("%w (%d bytes limit)", ErrDecompressedTooLarge, MaxDecompressedBytes)
	}
	if !isJSONObject(decompressed) {
		return nil, fmt.Errorf("%w: decompressed payload must be a valid JSON object", ErrMalformedFrame)
	}
	return json.RawMessage(decompressed), nil
}

// EncodeFrame formats one wire line (without trailing '\n') enforcing maxBytes
// and optionally wrapping payloads >= CompressThreshold in gzip+base64.
func EncodeFrame(frame Frame, allowGzip bool, maxBytes int) ([]byte, error) {
	prefix, verb, err := frameHeader(frame)
	if err != nil {
		return nil, err
	}

	payload := bytes.TrimSpace(frame.Payload)
	if bytes.Equal(payload, []byte("null")) {
		payload = nil
	}
	if len(payload) > 0 {
		if !isJSONObject(payload) {
			return nil, fmt.Errorf("%w: outgoing payload must be a JSON object", ErrMalformedFrame)
		}
		if allowGzip && len(payload) >= CompressThreshold {
			wrapped, wrapErr := wrapGzipPayload(payload)
			if wrapErr != nil {
				return nil, wrapErr
			}
			payload = wrapped
		}
	}

	var buf []byte
	buf = append(buf, prefix)
	buf = strconv.AppendUint(buf, frame.ID, 10)
	buf = append(buf, ' ')
	buf = append(buf, verb...)
	if len(payload) > 0 {
		buf = append(buf, ' ')
		buf = append(buf, payload...)
	}

	if maxBytes > 0 && len(buf) > maxBytes {
		return nil, fmt.Errorf("%w (%d > %d)", limitErrorFor(maxBytes), len(buf), maxBytes)
	}
	return buf, nil
}

func frameHeader(frame Frame) (byte, string, error) {
	switch frame.Kind {
	case FrameKindRequest:
		if !validToken([]byte(frame.Verb)) {
			return 0, "", fmt.Errorf("%w: invalid request method %q", ErrMalformedFrame, frame.Verb)
		}
		return '#', frame.Verb, nil
	case FrameKindOK:
		return '#', "ok", nil
	case FrameKindError:
		return '#', "error", nil
	case FrameKindPush:
		if frame.Verb != PushEventData && frame.Verb != PushEventEnd {
			return 0, "", fmt.Errorf("%w: invalid push event %q", ErrMalformedFrame, frame.Verb)
		}
		return '!', frame.Verb, nil
	case FrameKindUnspecified:
		return 0, "", fmt.Errorf("%w: unspecified frame kind", ErrMalformedFrame)
	default:
		return 0, "", fmt.Errorf("%w: unknown frame kind %d", ErrMalformedFrame, frame.Kind)
	}
}

func wrapGzipPayload(raw []byte) ([]byte, error) {
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(raw); err != nil {
		return nil, fmt.Errorf("compress payload: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, fmt.Errorf("finalize compressed payload: %w", err)
	}
	env := CompressedEnvelope{
		Encoding: CompressionGzipBase64,
		Data:     base64.StdEncoding.EncodeToString(gzBuf.Bytes()),
	}
	return json.Marshal(env)
}

// OperErrToPayload converts any Go error into a three-part OperErrPayload for
// wire transmission without ever calling opererr.New on empty strings.
func OperErrToPayload(err error, defaultWhy, defaultFix string) OperErrPayload {
	if oe, ok := errors.AsType[*opererr.Error](err); ok {
		payload := OperErrPayload{
			Problem: oe.Problem(),
			Why:     oe.Why(),
			Fix:     oe.Fix(),
		}
		if cause := oe.Unwrap(); cause != nil {
			payload.Cause = cause.Error()
		}
		return payload
	}
	problem := "ze-cli operation failed"
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		if msg != "" {
			if first, _, found := strings.Cut(msg, "\n"); found && strings.TrimSpace(first) != "" {
				problem = first
			} else {
				problem = msg
			}
		}
	}
	why := defaultWhy
	if why == "" {
		why = "the daemon could not complete the requested ze-cli operation"
	}
	fix := defaultFix
	if fix == "" {
		fix = defaultFixCommand
	}
	return OperErrPayload{
		Problem: problem,
		Why:     why,
		Fix:     fix,
	}
}

// PayloadToOperErr converts an untrusted wire OperErrPayload back into a
// validated *opererr.Error via opererr.FromRendered, failing safely when any
// field is missing rather than panicking.
func PayloadToOperErr(p *OperErrPayload) error {
	if p == nil {
		return errors.New("ze-cli error response had no payload")
	}
	if strings.TrimSpace(p.Problem) == "" {
		return errors.New("ze-cli error response was incomplete")
	}
	if strings.TrimSpace(p.Why) == "" {
		return errors.New(p.Problem)
	}
	if strings.TrimSpace(p.Fix) == "" {
		return errors.New(p.Problem)
	}
	var tb textbuf.Buffer
	tb.Str(p.Problem).Byte('\n').Str(p.Why)
	// The place opererr.Error gives a cause, so the client reads what a local
	// editor prints.
	if strings.TrimSpace(p.Cause) != "" {
		tb.Str(": ").Str(p.Cause)
	}
	tb.Byte('\n').Str("fix: ").Str(p.Fix)
	oe, err := opererr.FromRendered(tb.String())
	if err != nil {
		return errors.New(p.Problem)
	}
	return oe
}
