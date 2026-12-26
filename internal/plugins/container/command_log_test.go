// Design: docs/architecture/container/runtime.md -- show container log and monitor container log tests

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func logPipe(name string) []sdk.PipeOperation {
	return []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, name}}}
}

func decodeLogRows(t *testing.T, answer any) []LogRow {
	t.Helper()
	encoded, err := json.Marshal(answer)
	if err != nil {
		t.Fatalf("marshal log answer: %v", err)
	}
	var payload struct {
		Rows []LogRow `json:"rows"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshal log answer: %v", err)
	}
	return payload.Rows
}

// TestLogAfterAnswersOnlyNewerRows proves the sequence cursor returns only rows
// strictly newer than `after`, oldest first, and caps to `lines`.
//
// VALIDATES: spec-container-4-operator-surface AC-10 and A-7 stream cursor.
// PREVENTS: repeating already-streamed rows or returning rows out of order.
func TestLogAfterAnswersOnlyNewerRows(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "web", image: "redis", log: logModeBuffer})); err != nil {
		t.Fatalf("install: %v", err)
	}
	buf := sup.outputs.of("web")
	buf.add(outputStreamStdout, "one")
	buf.add(outputStreamStderr, "two")
	buf.add(outputStreamStdout, "three")
	buf.add(outputStreamStdout, "four")

	status, answer, err := handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafAfter, "2"}, logPipe("web"))
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("show log after 2: status=%s err=%v", status, err)
	}
	rows := decodeLogRows(t, answer)
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}
	if rows[0].Sequence != 3 || rows[0].Line != "three" || rows[0].Stream != "stdout" {
		t.Errorf("row 0 = %+v, want seq=3 line=three stream=stdout", rows[0])
	}
	if rows[1].Sequence != 4 || rows[1].Line != "four" {
		t.Errorf("row 1 = %+v, want seq=4 line=four", rows[1])
	}

	// after 2 with lines 1 must return only seq 3 so cursor polling skips nothing.
	status, answer, err = handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafAfter, "2", leafLines, "1"}, logPipe("web"))
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("show log after 2 lines 1: status=%s err=%v", status, err)
	}
	capped := decodeLogRows(t, answer)
	if len(capped) != 1 || capped[0].Sequence != 3 {
		t.Fatalf("after 2 lines 1 got %+v, want only seq 3", capped)
	}
}

// TestLogLinesBounds checks the 1..10000 lines bounds and default 100 behavior.
func TestLogLinesBounds(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "web", image: "redis", log: logModeBuffer})); err != nil {
		t.Fatalf("install: %v", err)
	}
	buf := sup.outputs.of("web")
	for range 5 {
		buf.add(outputStreamStdout, "line")
	}

	for _, bad := range []string{"0", "10001", "-1", "abc"} {
		status, _, err := handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafLines, bad}, logPipe("web"))
		if status != rpc.StatusError || err == nil {
			t.Errorf("lines=%q accepted: status=%s err=%v", bad, status, err)
		}
	}
	status, answer, err := handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafLines, "2"}, logPipe("web"))
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("lines=2 failed: status=%s err=%v", status, err)
	}
	if rows := decodeLogRows(t, answer); len(rows) != 2 || rows[0].Sequence != 4 || rows[1].Sequence != 5 {
		t.Fatalf("lines=2 got %+v, want newest 2 (seq 4,5)", rows)
	}

	// Missing | limit name with one container returns that container's rows tagged with Name.
	status, answer, err = handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafLines, "2"}, nil)
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("missing limit name failed: status=%s err=%v", status, err)
	}
	if rows := decodeLogRows(t, answer); len(rows) != 2 || rows[0].Name != "web" || rows[0].Sequence != 4 || rows[1].Sequence != 5 {
		t.Fatalf("missing limit name got %+v, want newest 2 for web (seq 4,5)", rows)
	}

	// after without | limit name must be refused because sequences are per container.
	if status, _, err := handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafAfter, "1"}, nil); status != rpc.StatusError || err == nil {
		t.Fatalf("after without limit name accepted: status=%s err=%v", status, err)
	}
}

// TestLogAllContainersMergesAndSkipsNone proves omitting | limit name returns
// newest rows across all containers tagged with Name, skips log none, and
// returns an empty slice when no containers are configured.
func TestLogAllContainersMergesAndSkipsNone(t *testing.T) {
	emptySup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	status, answer, err := handleCommandWithPipe(context.Background(), emptySup, cmdShowLog, nil, nil)
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("empty show log: status=%s err=%v", status, err)
	}
	if rows := decodeLogRows(t, answer); len(rows) != 0 {
		t.Fatalf("empty show log got %+v, want []", rows)
	}

	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	err = sup.install(configOf(
		instanceConfig{name: "alpha", image: "redis", log: logModeBuffer},
		instanceConfig{name: "beta", image: "redis", log: logModeBuffer},
		instanceConfig{name: "quiet", image: "redis", log: logModeNone},
	))
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	sup.outputs.of("alpha").add(outputStreamStdout, "a1")
	time.Sleep(time.Millisecond)
	sup.outputs.of("beta").add(outputStreamStderr, "b1")
	time.Sleep(time.Millisecond)
	sup.outputs.of("alpha").add(outputStreamStdout, "a2")
	sup.outputs.of("quiet").add(outputStreamStdout, "q-hidden")

	status, answer, err = handleCommandWithPipe(context.Background(), sup, cmdShowLog, []string{leafLines, "2"}, nil)
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("merged show log: status=%s err=%v", status, err)
	}
	rows := decodeLogRows(t, answer)
	if len(rows) != 2 {
		t.Fatalf("merged show log got %d rows: %+v", len(rows), rows)
	}
	if rows[0].Name != "beta" || rows[0].Line != "b1" {
		t.Errorf("row 0 = %+v, want beta/b1", rows[0])
	}
	if rows[1].Name != "alpha" || rows[1].Line != "a2" {
		t.Errorf("row 1 = %+v, want alpha/a2", rows[1])
	}
}

// TestLogNoneRefused verifies the exact E-1 refusal for log mode none.
func TestLogNoneRefused(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "quiet", image: "redis", log: logModeNone})); err != nil {
		t.Fatalf("install: %v", err)
	}
	status, _, err := handleCommandWithPipe(context.Background(), sup, cmdShowLog, nil, logPipe("quiet"))
	if status != rpc.StatusError {
		t.Fatalf("status = %q, want %q", status, rpc.StatusError)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("err = %T (%v), want *opererr.Error", err, err)
	}
	if opErr.Problem() != "container quiet keeps no output: its log setting is none" {
		t.Errorf("problem = %q", opErr.Problem())
	}
	if opErr.Why() != "nothing was kept to show" {
		t.Errorf("why = %q", opErr.Why())
	}
	if opErr.Fix() != "set container instance quiet log buffer" {
		t.Errorf("fix = %q", opErr.Fix())
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestMonitorLogOneShotAndStream proves monitor container log registers as
// OneShotSample forwarding to show container log, returns recent rows on
// one-shot RPC, and polls with `after` to stream newly appended rows.
func TestMonitorLogOneShotAndStream(t *testing.T) {
	oneShot, registered := plugindispatch.StreamingOneShot(cmdMonitorLog)
	if !registered || oneShot != plugindispatch.OneShotSample {
		t.Fatalf("StreamingOneShot(%q) = (%v, %v), want (OneShotSample, true)", cmdMonitorLog, oneShot, registered)
	}
	pluginCmd, ok := plugindispatch.StreamingPluginCommand(cmdMonitorLog)
	if !ok || pluginCmd != cmdShowLog {
		t.Fatalf("StreamingPluginCommand(%q) = (%q, %v), want (%q, true)", cmdMonitorLog, pluginCmd, ok, cmdShowLog)
	}

	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "web", image: "redis", log: logModeBuffer})); err != nil {
		t.Fatalf("install: %v", err)
	}
	buf := sup.outputs.of("web")
	buf.add(outputStreamStdout, "boot")

	prevForward := forwardContainerLog
	forwardContainerLog = func(_ *plugindispatch.CommandContext, name string, args []string) (*plugin.Response, error) {
		status, data, err := answerContainerLog(sup, args, logPipe(name))
		if err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // plugin command refusals return StatusError with nil transport error
		}
		encoded, marshalErr := json.Marshal(data)
		if marshalErr != nil {
			return nil, marshalErr
		}
		return &plugin.Response{Status: status, Data: plugin.RawJSON(encoded)}, nil
	}
	t.Cleanup(func() { forwardContainerLog = prevForward })

	validated := command.ValidatedArgs{}.WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "web"}},
	})
	resp, err := handleMonitorContainerLog(&plugindispatch.CommandContext{}, validated)
	if err != nil {
		t.Fatalf("handleMonitorContainerLog: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("one-shot status = %q, err = %q", resp.Status, resp.Error)
	}
	if rows := decodeLogRows(t, resp.Data); len(rows) != 1 || rows[0].Line != "boot" {
		t.Fatalf("one-shot rows = %+v, want [boot]", rows)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- streamContainerLog(ctx, nil, &out, "op", validated)
	}()

	time.AfterFunc(80*time.Millisecond, func() {
		buf.add(outputStreamStderr, "ready")
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), `"ready"`) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	if streamErr := <-done; streamErr != nil {
		t.Fatalf("streamContainerLog returned %v", streamErr)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("stream wrote %d lines, want 2: %q", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"boot"`) || !strings.Contains(lines[1], `"ready"`) {
		t.Fatalf("unexpected streamed lines: %q", out.String())
	}
}

// TestMonitorLogAllContainersOneShotAndStream proves omitting | limit name
// answers an empty slice when no containers exist and streams new rows across
// multiple containers tagged with Name without duplicates.
func TestMonitorLogAllContainersOneShotAndStream(t *testing.T) {
	emptySup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	prevForward := forwardContainerLog
	forwardContainerLog = func(_ *plugindispatch.CommandContext, name string, args []string) (*plugin.Response, error) {
		var pipe []sdk.PipeOperation
		if name != "" {
			pipe = logPipe(name)
		}
		status, data, err := answerContainerLog(emptySup, args, pipe)
		if err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // plugin command refusals return StatusError with nil transport error
		}
		encoded, marshalErr := json.Marshal(data)
		if marshalErr != nil {
			return nil, marshalErr
		}
		return &plugin.Response{Status: status, Data: plugin.RawJSON(encoded)}, nil
	}
	t.Cleanup(func() { forwardContainerLog = prevForward })

	resp, err := handleMonitorContainerLog(&plugindispatch.CommandContext{}, command.ValidatedArgs{})
	if err != nil || resp.Status != plugin.StatusDone {
		t.Fatalf("empty one-shot: resp=%+v err=%v", resp, err)
	}
	if rows := decodeLogRows(t, resp.Data); len(rows) != 0 {
		t.Fatalf("empty one-shot rows = %+v, want []", rows)
	}

	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(
		instanceConfig{name: "alpha", image: "redis", log: logModeBuffer},
		instanceConfig{name: "beta", image: "redis", log: logModeBuffer},
	)); err != nil {
		t.Fatalf("install: %v", err)
	}
	emptySup = sup
	sup.outputs.of("alpha").add(outputStreamStdout, "a-boot")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- streamContainerLog(ctx, nil, &out, "op", command.ValidatedArgs{})
	}()

	time.AfterFunc(80*time.Millisecond, func() {
		sup.outputs.of("beta").add(outputStreamStderr, "b-ready")
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), `"b-ready"`) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	if streamErr := <-done; streamErr != nil {
		t.Fatalf("streamContainerLog returned %v", streamErr)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("stream wrote %d lines, want 2: %q", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"name":"alpha"`) || !strings.Contains(lines[0], `"a-boot"`) {
		t.Errorf("line 0 = %q, want alpha/a-boot", lines[0])
	}
	if !strings.Contains(lines[1], `"name":"beta"`) || !strings.Contains(lines[1], `"b-ready"`) {
		t.Errorf("line 1 = %q, want beta/b-ready", lines[1])
	}
}

// TestMonitorLogExitsOnTerminalRefusal proves streamContainerLog returns a
// terminal plugin StatusError during polling instead of looping forever.
func TestMonitorLogExitsOnTerminalRefusal(t *testing.T) {
	const wantErr = "container web keeps no output: its log setting is none"
	var calls int
	prevForward := forwardContainerLog
	forwardContainerLog = func(_ *plugindispatch.CommandContext, _ string, _ []string) (*plugin.Response, error) {
		calls++
		if calls == 1 {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{keyRows: []LogRow{{Sequence: 1, Stream: "stdout", Line: "boot"}}}}, nil
		}
		return &plugin.Response{Status: plugin.StatusError, Error: wantErr}, nil
	}
	t.Cleanup(func() { forwardContainerLog = prevForward })

	validated := command.ValidatedArgs{}.WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "web"}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out syncBuffer
	err := streamContainerLog(ctx, nil, &out, "op", validated)
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("streamContainerLog err = %v, want %q", err, wantErr)
	}
}
