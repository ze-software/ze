// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive.go -- sibling interactive registry and SessionManager

package dispatch

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// InteractiveBoundedResult is the kebab-case record returned by every one-shot
// surface for a registered interactive command.
type InteractiveBoundedResult struct {
	plugin.DataMarker
	ExitStatus *int   `json:"exit-status,omitempty"`
	Signal     string `json:"signal,omitempty"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated"`
	TimedOut   bool   `json:"timed-out"`
	Duration   string `json:"duration"`
}

// boundedStreamBuffer accumulates bytes for one output stream up to limitBytes.
// Safe for concurrent use.
type boundedStreamBuffer struct {
	mu         sync.Mutex
	limitBytes int
	buf        []byte
	truncated  bool
}

func newBoundedStreamBuffer(limitBytes int) *boundedStreamBuffer {
	return &boundedStreamBuffer{limitBytes: limitBytes}
}

func (b *boundedStreamBuffer) append(data []byte) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limitBytes - len(b.buf)
	if remaining <= 0 {
		if len(data) > 0 {
			b.truncated = true
			return true
		}
		return false
	}
	if len(data) > remaining {
		b.buf = append(b.buf, data[:remaining]...)
		b.truncated = true
		return true
	}
	b.buf = append(b.buf, data...)
	return false
}

func (b *boundedStreamBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func (b *boundedStreamBuffer) isTruncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// ParseBoundedTimeout validates the optional timeout argument (1..600 seconds)
// and defaults to InteractiveBoundedTimeoutDefault when absent.
func ParseBoundedTimeout(args command.ValidatedArgs) (time.Duration, *opererr.Error) {
	raw, found := args.Value("timeout")
	// refuse-by-default: guards dispatchInteractiveBounded -- timeout is optional; absence selects the declared 30s default.
	if !found {
		return InteractiveBoundedTimeoutDefault, nil
	}
	if raw == "" {
		return InteractiveBoundedTimeoutDefault, nil
	}
	sec, err := strconv.Atoi(raw)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("invalid timeout ").Quoted(raw)
		return 0, opererr.New(
			tb.String(),
			"timeout must be a whole number of seconds between 1 and 600",
			"pass timeout as an integer from 1 to 600",
		)
	}
	if sec < InteractiveBoundedTimeoutMinSec {
		var tb textbuf.Buffer
		tb.Str("timeout ").Int(int64(sec)).Str(" is below minimum ").Int(InteractiveBoundedTimeoutMinSec)
		return 0, opererr.New(
			tb.String(),
			"timeout must be between 1 and 600 seconds",
			"pass timeout as an integer from 1 to 600",
		)
	}
	if sec > InteractiveBoundedTimeoutMaxSec {
		var tb textbuf.Buffer
		tb.Str("timeout ").Int(int64(sec)).Str(" exceeds maximum ").Int(InteractiveBoundedTimeoutMaxSec)
		return 0, opererr.New(
			tb.String(),
			"timeout must be between 1 and 600 seconds",
			"pass timeout as an integer from 1 to 600",
		)
	}
	return time.Duration(sec) * time.Second, nil
}

// dispatchInteractiveBounded executes the derived bounded run for an
// interactive command reached through Dispatcher.Dispatch. Accounting,
// authorization (readOnly=false), and argument validation have already run.
//
// A line that reaches the session manager counts as started in handoff: the
// manager reports what it refuses itself, so one refusal is reported once.
func (d *Dispatcher) dispatchInteractiveBounded(
	handoff *lineHandoff,
	ctx *CommandContext,
	prefix, input string,
	args command.ValidatedArgs,
) (*plugin.Response, error) {
	timeout, err := ParseBoundedTimeout(args)
	if err != nil {
		return plugin.OperatorErrorResponse(err), err
	}
	var srv Runtime
	if ctx != nil {
		srv = ctx.Server
	}
	handoff.started = true
	return d.sessions.RunBounded(ctx, srv, d, prefix, input, args, timeout, InteractiveBoundedStreamLimitBytes)
}

func (m *SessionManager) RunBounded(
	ctx *CommandContext,
	srv Runtime,
	d *Dispatcher,
	prefix, input string,
	args command.ValidatedArgs,
	timeout time.Duration,
	streamLimitBytes int,
) (*plugin.Response, error) {
	stdoutBuf := newBoundedStreamBuffer(streamLimitBytes)
	stderrBuf := newBoundedStreamBuffer(streamLimitBytes)
	truncCh := make(chan struct{}, 1)
	signalTrunc := func() {
		select {
		case truncCh <- struct{}{}:
		default:
		}
	}

	output := func(stream InteractiveStream, data []byte) error {
		var hitLimit bool
		switch stream {
		case InteractiveStreamStdout, InteractiveStreamPTY:
			hitLimit = stdoutBuf.append(data)
		case InteractiveStreamStderr:
			hitLimit = stderrBuf.append(data)
		case InteractiveStreamUnspecified:
			return ErrSessionClosed
		}
		if hitLimit {
			signalTrunc()
			return ErrSessionClosed
		}
		return nil
	}

	commandLine := input
	if _, pipeAt, scanErr := command.ScanExecution(input); scanErr == nil && pipeAt >= 0 {
		commandLine = strings.TrimSpace(input[:pipeAt])
	}
	started := m.clk.Now().UTC()
	sess, err := m.openWithDispatcher(ctx, srv, d, InteractiveOpenOptions{
		CommandLine:       commandLine,
		Terminal:          nil,
		Output:            output,
		alreadyAuthorized: true,
		alreadyAccounted:  true,
		validatedArgs:     &args,
		matchedPrefix:     prefix,
	})
	if err != nil {
		if operErr, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(operErr), operErr
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	if inputText, hasInput := args.Value("input"); hasInput && inputText != "" {
		if writeErr := sess.WriteInput([]byte(inputText)); writeErr != nil {
			logger().Warn("bounded session input write failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", writeErr)
		}
	}
	if closeErr := sess.CloseInput(); closeErr != nil && !errors.Is(closeErr, ErrSessionClosed) {
		logger().Warn("bounded session input close failed",
			"code", "doctor-internal-defect",
			"command", prefix,
			"error", closeErr)
	}

	parentCtx := context.Background()
	if ctx != nil {
		parentCtx = ctx.Context()
	}

	timer := m.clk.NewTimer(timeout)
	defer timer.Stop()

	timedOut := false
	truncated := false

	select {
	case <-sess.exited:
	case <-timer.C():
		timedOut = true
		if closeErr := sess.Close(InteractiveEndAbsoluteTimeout); closeErr != nil {
			logger().Warn("bounded session timeout close failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", closeErr)
		}
	case <-truncCh:
		truncated = true
		if closeErr := sess.Close(InteractiveEndOperatorClosed); closeErr != nil {
			logger().Warn("bounded session truncation close failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", closeErr)
		}
	case <-parentCtx.Done():
		if closeErr := sess.Close(InteractiveEndClientClosed); closeErr != nil {
			logger().Warn("bounded session cancel close failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", closeErr)
		}
	}

	exit := sess.Wait()
	if exit.Reason == InteractiveEndPluginStopped {
		var tb textbuf.Buffer
		tb.Str("plugin stopped during interactive command ").Quoted(prefix)
		opErr := opererr.New(
			tb.String(),
			"the plugin holding this interactive session exited before the command completed",
			"check the plugin status with show plugin status and retry the command",
		)
		return plugin.OperatorErrorResponse(opErr), opErr
	}
	if stdoutBuf.isTruncated() {
		truncated = true
	}
	if stderrBuf.isTruncated() {
		truncated = true
	}

	result := InteractiveBoundedResult{
		Stdout:    stdoutBuf.String(),
		Stderr:    stderrBuf.String(),
		Truncated: truncated,
		TimedOut:  timedOut,
		Duration:  m.clk.Now().UTC().Sub(started).String(),
	}
	if exit.Signal != InteractiveSignalUnspecified {
		result.Signal = exit.Signal.String()
	} else if exit.Reason == InteractiveEndExited {
		status := exit.ExitStatus
		result.ExitStatus = &status
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: result}, nil
}
