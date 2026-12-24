// Design: docs/architecture/api/process-protocol.md — interactive command session RPC messages
// Design: docs/architecture/api/commands.md — a command that holds a session
// Related: types.go — MethodInteractive* constants and CommandDecl
// Related: bridge.go — DirectBridge interactive slots

package rpc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Bounds and one-shot form constant shared by both sides of an interactive
// command session.
const (
	InteractiveChunkMinBytes = 1
	InteractiveChunkMaxBytes = 16384

	InteractiveColsMin = 1
	InteractiveColsMax = 1000
	InteractiveRowsMin = 1
	InteractiveRowsMax = 1000

	InteractiveIdleMinSeconds     = 30
	InteractiveIdleMaxSeconds     = 86400
	InteractiveAbsoluteMinSeconds = 60
	InteractiveAbsoluteMaxSeconds = 86400

	InteractiveOneShotBounded = "bounded"
)

// InteractiveOpenInput is the input for MethodInteractiveOpen.
type InteractiveOpenInput struct {
	SessionID     string                   `json:"session-id"`
	Command       string                   `json:"command"`
	Args          []string                 `json:"args,omitempty"`
	Instance      string                   `json:"instance,omitempty"` // Network instance the operator named. Always absent today: Stage 1 refuses CommandDecl.Instance on an interactive command.
	Caller        string                   `json:"caller"`
	Surface       string                   `json:"surface"`
	RemoteAddress string                   `json:"remote-address,omitempty"`
	Terminal      *InteractiveTerminalDecl `json:"terminal,omitempty"`
}

// InteractiveTerminalDecl describes the terminal requested for an interactive
// session.
type InteractiveTerminalDecl struct {
	Term string `json:"term,omitempty"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// InteractiveOpenOutput is the output for MethodInteractiveOpen.
type InteractiveOpenOutput struct {
	IdleTimeoutSeconds     int `json:"idle-timeout-seconds"`
	AbsoluteTimeoutSeconds int `json:"absolute-timeout-seconds"`
}

// InteractiveInputInput is the input for MethodInteractiveInput.
type InteractiveInputInput struct {
	SessionID string `json:"session-id"`
	Data      string `json:"data,omitempty"`
	EOF       bool   `json:"eof,omitempty"`
}

// InteractiveResizeInput is the input for MethodInteractiveResize.
type InteractiveResizeInput struct {
	SessionID string `json:"session-id"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
}

// InteractiveSignalInput is the input for MethodInteractiveSignal.
type InteractiveSignalInput struct {
	SessionID string `json:"session-id"`
	Signal    string `json:"signal"`
}

// InteractiveCloseInput is the input for MethodInteractiveClose.
type InteractiveCloseInput struct {
	SessionID string `json:"session-id"`
	Reason    string `json:"reason"`
}

// InteractiveOutputInput is the input for MethodInteractiveOutput.
type InteractiveOutputInput struct {
	SessionID string `json:"session-id"`
	Stream    string `json:"stream"`
	Data      string `json:"data"`
}

// InteractiveExitInput is the input for MethodInteractiveExit.
type InteractiveExitInput struct {
	SessionID  string `json:"session-id"`
	ExitStatus *int   `json:"exit-status,omitempty"`
	Signal     string `json:"signal,omitempty"`
	Reason     string `json:"reason"`
}

// DirectBridge typed handlers for interactive session RPCs.
type (
	InteractiveOpenHandler   func(ctx context.Context, input InteractiveOpenInput) (*InteractiveOpenOutput, error)
	InteractiveInputHandler  func(ctx context.Context, input InteractiveInputInput) error
	InteractiveResizeHandler func(ctx context.Context, input InteractiveResizeInput) error
	InteractiveSignalHandler func(ctx context.Context, input InteractiveSignalInput) error
	InteractiveCloseHandler  func(ctx context.Context, input InteractiveCloseInput) error
	InteractiveOutputHandler func(ctx context.Context, input InteractiveOutputInput) error
	InteractiveExitHandler   func(ctx context.Context, input InteractiveExitInput) error
)

// ValidateInteractiveStream checks that stream belongs to the closed set.
func ValidateInteractiveStream(stream string) error {
	switch stream {
	case "pty", "stdout", "stderr":
		return nil
	default:
		// Open wire input: refuse unknown streams without panicking.
		return fmt.Errorf("unknown interactive stream %q (want pty, stdout, or stderr)", stream)
	}
}

// ValidateInteractiveSignal checks that signal belongs to the closed set.
func ValidateInteractiveSignal(signal string) error {
	switch signal {
	case "HUP", "INT", "QUIT", "TERM", "KILL", "USR1", "USR2", "WINCH", "STOP", "CONT":
		return nil
	default:
		// Open wire input: refuse unknown signals without panicking.
		return fmt.Errorf("unknown interactive signal %q", signal)
	}
}

// ValidateInteractiveEndReason checks that reason belongs to the closed set.
func ValidateInteractiveEndReason(reason string) error {
	switch reason {
	case "exited", "signaled", "client-closed", "idle-timeout", "absolute-timeout",
		"daemon-stopping", "plugin-stopped", "operator-closed", "container-stopped", "error":
		return nil
	default:
		// Open wire input: refuse unknown end reasons without panicking.
		return fmt.Errorf("unknown interactive end reason %q", reason)
	}
}

// ValidateInteractiveOneShot checks that oneShot names a supported one-shot form.
func ValidateInteractiveOneShot(oneShot string) error {
	switch oneShot {
	case InteractiveOneShotBounded:
		return nil
	case "":
		return fmt.Errorf("one-shot form is required (declare %q)", InteractiveOneShotBounded)
	default:
		// Open declaration input: refuse unknown forms without panicking.
		return fmt.Errorf("unknown one-shot form %q (want %q)", oneShot, InteractiveOneShotBounded)
	}
}

// ValidateInteractiveDimensions checks terminal cols and rows bounds.
func ValidateInteractiveDimensions(cols, rows int) error {
	if cols < InteractiveColsMin {
		return fmt.Errorf("terminal cols %d is below minimum %d", cols, InteractiveColsMin)
	}
	if cols > InteractiveColsMax {
		return fmt.Errorf("terminal cols %d exceeds maximum %d", cols, InteractiveColsMax)
	}
	if rows < InteractiveRowsMin {
		return fmt.Errorf("terminal rows %d is below minimum %d", rows, InteractiveRowsMin)
	}
	if rows > InteractiveRowsMax {
		return fmt.Errorf("terminal rows %d exceeds maximum %d", rows, InteractiveRowsMax)
	}
	return nil
}

// EncodeInteractiveChunk validates raw length (1..16384 bytes) and returns
// standard base64 text.
func EncodeInteractiveChunk(raw []byte) (string, error) {
	if len(raw) < InteractiveChunkMinBytes {
		return "", fmt.Errorf("interactive chunk length %d is below minimum %d", len(raw), InteractiveChunkMinBytes)
	}
	if len(raw) > InteractiveChunkMaxBytes {
		return "", fmt.Errorf("interactive chunk length %d exceeds maximum %d", len(raw), InteractiveChunkMaxBytes)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// DecodeInteractiveChunk decodes standard base64 chunk data and checks its raw
// byte length against 1..16384. Empty data is permitted only when allowEmpty is
// true (interactive-input with eof true).
func DecodeInteractiveChunk(encoded string, allowEmpty bool) ([]byte, error) {
	if encoded == "" {
		if allowEmpty {
			return nil, nil
		}
		return nil, fmt.Errorf("interactive chunk length 0 is below minimum %d", InteractiveChunkMinBytes)
	}
	// Reject oversized payloads before allocating for base64 decode.
	maxEncoded := base64.StdEncoding.EncodedLen(InteractiveChunkMaxBytes)
	if len(encoded) > maxEncoded {
		return nil, fmt.Errorf("interactive chunk base64 length %d exceeds maximum %d", len(encoded), maxEncoded)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode interactive chunk: %w", err)
	}
	if len(raw) < InteractiveChunkMinBytes {
		return nil, fmt.Errorf("interactive chunk length %d is below minimum %d", len(raw), InteractiveChunkMinBytes)
	}
	if len(raw) > InteractiveChunkMaxBytes {
		return nil, fmt.Errorf("interactive chunk length %d exceeds maximum %d", len(raw), InteractiveChunkMaxBytes)
	}
	return raw, nil
}

// Validate checks terminal dimensions.
func (t InteractiveTerminalDecl) Validate() error {
	return ValidateInteractiveDimensions(t.Cols, t.Rows)
}

// Validate checks required fields and optional terminal bounds.
func (m InteractiveOpenInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-open: session-id is required")
	}
	if m.Command == "" {
		return errors.New("interactive-open: command is required")
	}
	if m.Caller == "" {
		return errors.New("interactive-open: caller is required")
	}
	if m.Surface == "" {
		return errors.New("interactive-open: surface is required")
	}
	if len(m.RemoteAddress) > 128 {
		return fmt.Errorf("interactive-open: remote-address length %d exceeds maximum 128", len(m.RemoteAddress))
	}
	if m.Terminal != nil {
		if err := m.Terminal.Validate(); err != nil {
			return fmt.Errorf("interactive-open: %w", err)
		}
	}
	return nil
}

// Validate checks idle and absolute timeout bounds.
func (m InteractiveOpenOutput) Validate() error {
	if m.IdleTimeoutSeconds < InteractiveIdleMinSeconds {
		return fmt.Errorf("interactive-open output: idle-timeout-seconds %d is below minimum %d",
			m.IdleTimeoutSeconds, InteractiveIdleMinSeconds)
	}
	if m.IdleTimeoutSeconds > InteractiveIdleMaxSeconds {
		return fmt.Errorf("interactive-open output: idle-timeout-seconds %d exceeds maximum %d",
			m.IdleTimeoutSeconds, InteractiveIdleMaxSeconds)
	}
	if m.AbsoluteTimeoutSeconds < InteractiveAbsoluteMinSeconds {
		return fmt.Errorf("interactive-open output: absolute-timeout-seconds %d is below minimum %d",
			m.AbsoluteTimeoutSeconds, InteractiveAbsoluteMinSeconds)
	}
	if m.AbsoluteTimeoutSeconds > InteractiveAbsoluteMaxSeconds {
		return fmt.Errorf("interactive-open output: absolute-timeout-seconds %d exceeds maximum %d",
			m.AbsoluteTimeoutSeconds, InteractiveAbsoluteMaxSeconds)
	}
	return nil
}

// Validate checks session-id and base64 chunk bounds. Empty data is valid only
// when EOF is true.
func (m InteractiveInputInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-input: session-id is required")
	}
	if _, err := DecodeInteractiveChunk(m.Data, m.EOF); err != nil {
		return fmt.Errorf("interactive-input: %w", err)
	}
	return nil
}

// Validate checks session-id and terminal dimensions.
func (m InteractiveResizeInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-resize: session-id is required")
	}
	if err := ValidateInteractiveDimensions(m.Cols, m.Rows); err != nil {
		return fmt.Errorf("interactive-resize: %w", err)
	}
	return nil
}

// Validate checks session-id and closed signal set.
func (m InteractiveSignalInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-signal: session-id is required")
	}
	if err := ValidateInteractiveSignal(m.Signal); err != nil {
		return fmt.Errorf("interactive-signal: %w", err)
	}
	return nil
}

// Validate checks session-id and closed end-reason set.
func (m InteractiveCloseInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-close: session-id is required")
	}
	if err := ValidateInteractiveEndReason(m.Reason); err != nil {
		return fmt.Errorf("interactive-close: %w", err)
	}
	return nil
}

// Validate checks session-id, closed stream set, and non-empty base64 chunk
// bounds.
func (m InteractiveOutputInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-output: session-id is required")
	}
	if err := ValidateInteractiveStream(m.Stream); err != nil {
		return fmt.Errorf("interactive-output: %w", err)
	}
	if _, err := DecodeInteractiveChunk(m.Data, false); err != nil {
		return fmt.Errorf("interactive-output: %w", err)
	}
	return nil
}

// Validate checks session-id, closed end-reason set, optional closed signal
// set, and that exit-status and signal are not both present.
func (m InteractiveExitInput) Validate() error {
	if m.SessionID == "" {
		return errors.New("interactive-exit: session-id is required")
	}
	if err := ValidateInteractiveEndReason(m.Reason); err != nil {
		return fmt.Errorf("interactive-exit: %w", err)
	}
	if m.Signal != "" {
		if err := ValidateInteractiveSignal(m.Signal); err != nil {
			return fmt.Errorf("interactive-exit: %w", err)
		}
	}
	if m.ExitStatus != nil {
		if m.Signal != "" {
			return errors.New("interactive-exit: exit-status and signal cannot both be set")
		}
	}
	return nil
}

type validatableInteractive interface {
	Validate() error
}

// EncodeInteractiveMessage validates v (when it implements Validate) and
// encodes it as a single compact JSON line with no embedded CR or LF bytes.
func EncodeInteractiveMessage(v any) ([]byte, error) {
	if valid, ok := v.(validatableInteractive); ok {
		if err := valid.Validate(); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal interactive message: %w", err)
	}
	if bytes.IndexByte(data, '\n') >= 0 {
		return nil, errors.New("interactive message contains embedded newline")
	}
	if bytes.IndexByte(data, '\r') >= 0 {
		return nil, errors.New("interactive message contains embedded carriage return")
	}
	return data, nil
}

// DecodeInteractiveMessage decodes a single compact JSON line strictly (no
// embedded CR/LF, no unknown fields, no trailing tokens) and validates the
// decoded message when it implements Validate.
func DecodeInteractiveMessage[T any](line []byte) (T, error) {
	var zero T
	if len(line) == 0 {
		return zero, errors.New("interactive message is empty")
	}
	if bytes.IndexByte(line, '\n') >= 0 {
		return zero, errors.New("interactive message contains embedded newline")
	}
	if bytes.IndexByte(line, '\r') >= 0 {
		return zero, errors.New("interactive message contains embedded carriage return")
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var out T
	if err := dec.Decode(&out); err != nil {
		return zero, fmt.Errorf("decode interactive message: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return zero, errors.New("interactive message has trailing data")
	}
	if valid, ok := any(&out).(validatableInteractive); ok {
		if err := valid.Validate(); err != nil {
			return zero, err
		}
	}
	return out, nil
}
