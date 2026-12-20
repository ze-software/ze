// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive_bounded.go -- derived bounded one-shot run

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// TestBoundedRunTimeBound proves the bounded run stops a non-exiting session at
// the timeout bound, returns timed-out=true with partial output and no
// exit-status, and validates timeout boundaries 0, 1, 600, 601.
//
// VALIDATES: spec-container-5-shell AC-5 and timeout boundary checks.
// PREVENTS: a one-shot call hanging forever when the session never exits.
func TestBoundedRunTimeBound(t *testing.T) {
	const prefix = "request test bounded timeout"
	var handle *fakeInteractiveHandle
	err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, func(_ context.Context, _ *Server, req InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		if req.Terminal != nil {
			t.Errorf("bounded run requested a terminal: %+v", req.Terminal)
		}
		h := newFakeInteractiveHandle(DefaultInteractiveLimits(), ioSink)
		handle = h
		h.exit = InteractiveExit{Reason: InteractiveEndAbsoluteTimeout}
		h.onClose = func(InteractiveEndReason) {}
		wrote := make(chan struct{})
		go func() {
			defer close(wrote)
			if werr := ioSink.WriteOutput(InteractiveStreamStdout, []byte("partial")); werr != nil {
				t.Errorf("WriteOutput partial: %v", werr)
			}
		}()
		h.waitHook = func() {
			<-wrote
			<-h.closed
		}
		return h, nil
	})
	if err != nil {
		t.Fatalf("RegisterInteractiveHandler: %v", err)
	}
	t.Cleanup(func() { UnregisterInteractiveHandler(prefix) })

	srv, err := NewServer(&ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(srv.Stop)

	ctx := &CommandContext{Server: srv, Sender: plugin.OperatorSender()}
	resp, err := srv.Sessions().runBounded(ctx, srv, srv.Dispatcher(), prefix, prefix, command.ValidatedArgs{}, 40*time.Millisecond, InteractiveBoundedStreamLimitBytes)
	if err != nil {
		t.Fatalf("runBounded: %v", err)
	}
	res, ok := resp.Data.(InteractiveBoundedResult)
	if !ok {
		t.Fatalf("response data type = %T, want InteractiveBoundedResult", resp.Data)
	}
	if !res.TimedOut {
		t.Error("TimedOut = false, want true")
	}
	if res.Truncated {
		t.Error("Truncated = true, want false")
	}
	if res.Stdout != "partial" {
		t.Errorf("Stdout = %q, want %q", res.Stdout, "partial")
	}
	if res.ExitStatus != nil {
		t.Errorf("ExitStatus = %v, want nil on timeout", *res.ExitStatus)
	}
	if res.Duration == "" {
		t.Error("Duration is empty")
	}
	if reason, count := handle.closedWith(); count != 1 || reason != InteractiveEndAbsoluteTimeout {
		t.Errorf("handle closed with (%s, %d), want (%s, 1)", reason, count, InteractiveEndAbsoluteTimeout)
	}

	// Verify timeout boundary parsing: 0 (invalid), 1 (valid), 600 (valid), 601 (invalid).
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("timeout", nil, nil, command.ArgOptions{})),
	}
	cases := []struct {
		raw     string
		wantOK  bool
		wantDur time.Duration
	}{
		{"0", false, 0},
		{"1", true, time.Second},
		{"600", true, 600 * time.Second},
		{"601", false, 0},
		{"abc", false, 0},
	}
	for _, tc := range cases {
		args, valErr := command.ValidateArgs([]string{"timeout", tc.raw}, defs, nil)
		if valErr != nil {
			t.Fatalf("ValidateArgs(%q): %v", tc.raw, valErr)
		}
		got, err := parseBoundedTimeout(args)
		if tc.wantOK && err != nil {
			t.Errorf("timeout %q: unexpected error %v", tc.raw, err)
		}
		if !tc.wantOK && err == nil {
			t.Errorf("timeout %q: expected error, got %s", tc.raw, got)
		}
		if tc.wantOK && got != tc.wantDur {
			t.Errorf("timeout %q: got %s, want %s", tc.raw, got, tc.wantDur)
		}
	}
}

// TestBoundedRunSizeBound proves each output stream is capped at 1 MiB,
// truncation ends the session, input is delivered and closed, and the returned
// JSON record carries the exact kebab-case fields.
//
// VALIDATES: spec-container-5-shell AC-4 and AC-6.
// PREVENTS: a bounded run buffering unbounded output or emitting wrong field names.
func TestBoundedRunSizeBound(t *testing.T) {
	const prefix = "request test bounded size"
	const inputPayload = "hello-stdin"
	fourMiB := bytes.Repeat([]byte("A"), 4*InteractiveBoundedStreamLimitBytes)

	var handle *fakeInteractiveHandle
	var emitErr error
	doneWriting := make(chan struct{})
	err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, func(_ context.Context, _ *Server, _ InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		h := newFakeInteractiveHandle(DefaultInteractiveLimits(), ioSink)
		handle = h
		go func() {
			defer close(doneWriting)
			emitErr = ioSink.WriteOutput(InteractiveStreamStdout, fourMiB)
		}()
		h.waitHook = func() {
			<-h.closed
			<-doneWriting
		}
		h.exit = InteractiveExit{Signal: InteractiveSignalKILL, Reason: InteractiveEndOperatorClosed}
		return h, nil
	})
	if err != nil {
		t.Fatalf("RegisterInteractiveHandler: %v", err)
	}
	t.Cleanup(func() { UnregisterInteractiveHandler(prefix) })

	srv, err := NewServer(&ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(srv.Stop)

	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("input", nil, nil, command.ArgOptions{})),
		commandtest.Must(command.NewStringArg("timeout", nil, nil, command.ArgOptions{})),
	}
	if err := srv.Dispatcher().RegisterWithOptions(prefix, func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return nil, errors.New("builtin handler must not run for interactive bounded command")
	}, "test bounded size", RegisterOptions{ArgDefs: defs}); err != nil {
		t.Fatalf("RegisterWithOptions: %v", err)
	}

	ctx := &CommandContext{Server: srv, Sender: plugin.OperatorSender()}
	resp, err := srv.Dispatcher().Dispatch(ctx, prefix+" input "+inputPayload+" timeout 5")
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	res, ok := resp.Data.(InteractiveBoundedResult)
	if !ok {
		t.Fatalf("response data type = %T, want InteractiveBoundedResult", resp.Data)
	}
	if !res.Truncated {
		t.Error("Truncated = false, want true")
	}
	if res.TimedOut {
		t.Error("TimedOut = true, want false")
	}
	if len(res.Stdout) != InteractiveBoundedStreamLimitBytes {
		t.Errorf("len(Stdout) = %d, want %d", len(res.Stdout), InteractiveBoundedStreamLimitBytes)
	}
	if res.Signal != "KILL" {
		t.Errorf("Signal = %q, want %q", res.Signal, "KILL")
	}
	if res.ExitStatus != nil {
		t.Errorf("ExitStatus = %v, want nil when signaled", *res.ExitStatus)
	}
	if handle.allInput() != inputPayload {
		t.Errorf("input delivered = %q, want %q", handle.allInput(), inputPayload)
	}
	if !handle.inputWasClosed() {
		t.Error("CloseInput was not called after delivering input")
	}
	if emitErr == nil {
		t.Error("WriteOutput past size bound returned nil error, want termination error")
	}

	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if _, has := fields["exit-status"]; has {
		t.Error("JSON record contains exit-status when ended by signal")
	}
	for _, wantKey := range []string{"signal", "stdout", "stderr", "truncated", "timed-out", "duration"} {
		if _, has := fields[wantKey]; !has {
			t.Errorf("JSON record missing key %q", wantKey)
		}
	}
}
