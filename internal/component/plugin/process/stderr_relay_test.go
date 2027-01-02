package process

import (
	"bufio"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestStderrRelayKeepsTheLineWrittenJustBeforeExit drives the same three
// primitives startExternal and monitorCmd use -- attachStderrRelay, a relay
// goroutine reading to EOF, and drainStderrRelay after Cmd.Wait -- against a
// child that writes one line and exits at once. That is the shape of every
// plugin verdict: internal/test/cli/cmd_engine_steps.go logs "all steps passed"
// or "ZE-OBSERVER-FAIL" and then asks the daemon to shut down, which kills it.
//
// VALIDATES: a line written immediately before the child exits still reaches the
// relay, on every one of the runs below.
// PREVENTS: the regression that made test/ipsec/ipsec-clear-sa.ci and
// ipsec-sa-show.ci red on linux CI (run 31225029268) while passing on an idle
// machine. Cmd.StderrPipe hands Cmd.Wait the read end, and Wait closes it as
// soon as the child exits ("it is thus incorrect to call Wait before all reads
// from the pipe have completed", os/exec), so whatever the reader had not yet
// consumed was discarded. The verdict line vanished and the .ci reported only
// that its stderr did not contain the text.
//
// DISCRIMINATES: swap attachStderrRelay for cmd.StderrPipe() and this test
// fails, because that is the wiring the bug lived in.
func TestStderrRelayKeepsTheLineWrittenJustBeforeExit(t *testing.T) {
	const (
		runs    = 60
		verdict = "plugin verdict written just before exit"
	)
	for run := range runs {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "printf '"+verdict+"\\n' >&2") //nolint:gosec // fixed argv, no user input
		read, write, err := attachStderrRelay(cmd)
		if err != nil {
			t.Fatalf("run %d: attachStderrRelay: %v", run, err)
		}
		if startErr := cmd.Start(); startErr != nil {
			write.Close() //nolint:errcheck,gosec // test cleanup
			read.Close()  //nolint:errcheck,gosec // test cleanup
			t.Fatalf("run %d: start: %v", run, startErr)
		}
		// The child holds its own descriptor. Closing the parent's copy is what
		// turns the child's exit into EOF for the reader.
		if closeErr := write.Close(); closeErr != nil {
			t.Fatalf("run %d: close write end: %v", run, closeErr)
		}

		relayed := make(chan string, 4)
		relayDone := make(chan struct{})
		relayRead := newStderrRelayReader(read, stderrDrainGrace)
		go func() {
			defer close(relayDone)
			scanner := bufio.NewScanner(relayRead)
			for scanner.Scan() {
				select {
				case relayed <- scanner.Text():
				default:
				}
			}
		}()

		_ = cmd.Wait() //nolint:errcheck // the child's exit status is not what this test asserts
		drainStderrRelay(relayDone, relayRead)
		close(relayed)

		var seen bool
		for line := range relayed {
			if strings.Contains(line, verdict) {
				seen = true
			}
		}
		if !seen {
			t.Fatalf("run %d: the child's last stderr line never reached the relay; it was discarded when the child exited", run)
		}
	}
}

// startStderrChild starts /bin/sh -c script with its stderr on a relay pipe
// and returns the reader the relay would read.
func startStderrChild(t *testing.T, script string, grace time.Duration) (*exec.Cmd, *stderrRelayReader) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script) //nolint:gosec // fixed argv, no user input
	read, write, err := attachStderrRelay(cmd)
	if err != nil {
		t.Fatalf("attachStderrRelay: %v", err)
	}
	if startErr := cmd.Start(); startErr != nil {
		write.Close() //nolint:errcheck,gosec // test cleanup
		read.Close()  //nolint:errcheck,gosec // test cleanup
		t.Fatalf("start: %v", startErr)
	}
	if closeErr := write.Close(); closeErr != nil {
		t.Fatalf("close write end: %v", closeErr)
	}
	return cmd, newStderrRelayReader(read, grace)
}

// TestStderrRelaySlowerThanTheGraceKeepsEveryLine checks that the drain after a
// plugin exits is bounded by silence and never by backlog. The method: a child
// writes three lines and exits, the relay only starts reading three graces after
// the child was reaped, and the test asserts all three lines arrive.
//
// VALIDATES: a relay slowed by a loaded machine or a slow engine log still reads
// every byte the plugin wrote before it exited.
// PREVENTS: the fixed drain timer that closed the read end stderrDrainGrace after
// the reap whether or not the relay had read the pipe, which lost a plugin's
// last lines under functional-suite load (as112-external-refuses.ci).
//
// DISCRIMINATES: close the read end on a timer in drainStderrRelay and the relay
// reads nothing.
func TestStderrRelaySlowerThanTheGraceKeepsEveryLine(t *testing.T) {
	const grace = 100 * time.Millisecond
	cmd, relayRead := startStderrChild(t, "printf 'one\\ntwo\\nthree\\n' >&2", grace)
	_ = cmd.Wait() //nolint:errcheck // the exit status is not what this test asserts

	var lines []string
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		time.Sleep(3 * grace) // The relay is behind: the child is long reaped.
		scanner := bufio.NewScanner(relayRead)
		for scanner.Scan() {
			lines = append(lines, scanner.Text())
		}
	}()
	drainStderrRelay(relayDone, relayRead)

	if strings.Join(lines, ",") != "one,two,three" {
		t.Fatalf("relayed %q, want every line the child wrote", lines)
	}
}

// TestStderrRelayEndsWhenADescendantHoldsStderr checks the one case EOF never
// ends the relay. The method: a child starts a grandchild that inherits stderr
// and sleeps, then writes a line and exits, and the test asserts the drain
// returns within a few graces with the line relayed.
//
// VALIDATES: a grandchild holding the write end cannot hold the relay, or Wait,
// for as long as it lives.
// PREVENTS: an unbounded drain replacing the timer this bound replaced.
func TestStderrRelayEndsWhenADescendantHoldsStderr(t *testing.T) {
	const grace = 100 * time.Millisecond
	cmd, relayRead := startStderrChild(t, "sleep 30 & printf 'last\\n' >&2", grace)
	t.Cleanup(func() { _ = relayRead.file.Close() })

	var lines []string
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		scanner := bufio.NewScanner(relayRead)
		for scanner.Scan() {
			lines = append(lines, scanner.Text())
		}
	}()
	_ = cmd.Wait() //nolint:errcheck // the exit status is not what this test asserts

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		drainStderrRelay(relayDone, relayRead)
	}()
	select {
	case <-drained:
	case <-time.After(20 * grace):
		t.Fatal("the drain waited on a grandchild that holds stderr open")
	}
	if strings.Join(lines, ",") != "last" {
		t.Fatalf("relayed %q, want the line written before exit", lines)
	}
}

// TestClassifyStderrLineDropsBelowRelayLevel verifies the existing filter
// behavior: a low-priority slog line is dropped when relayLevel is higher.
//
// VALIDATES: debug lines below WARN are skipped.
// PREVENTS: Regression of ze.log.relay filter being bypassed by refactor.
func TestClassifyStderrLineDropsBelowRelayLevel(t *testing.T) {
	line := `time=2026-04-07T10:00:00 level=DEBUG msg="fine-grained trace" peer=10.0.0.1`
	_, _, _, _, skip := classifyStderrLine(line, false, slog.LevelWarn)
	if !skip {
		t.Fatal("expected DEBUG line below WARN relayLevel to be skipped")
	}
}

// TestClassifyStderrLinePassesAtOrAboveRelayLevel verifies a WARN line
// clears the filter when relayLevel=WARN.
//
// VALIDATES: Lines at the configured level are relayed.
// PREVENTS: Off-by-one mis-filtering in level comparison.
func TestClassifyStderrLinePassesAtOrAboveRelayLevel(t *testing.T) {
	line := `time=2026-04-07T10:00:00 level=WARN msg="slow handler" peer=10.0.0.1`
	level, msg, _, inPanic, skip := classifyStderrLine(line, false, slog.LevelWarn)
	if skip {
		t.Fatal("expected WARN line to be relayed at WARN relayLevel")
	}
	if level != slog.LevelWarn {
		t.Fatalf("level = %v, want WARN", level)
	}
	if msg != "slow handler" {
		t.Fatalf("msg = %q, want %q", msg, "slow handler")
	}
	if inPanic {
		t.Fatal("valid slog line should not set inPanic")
	}
}

// TestClassifyStderrLineRelaysPlainText verifies that non-slog plugin stderr
// is surfaced at the default WARN relay threshold.
//
// VALIDATES: plain stderr lines are treated as WARN.
// PREVENTS: observer success/failure text disappearing behind the default filter.
func TestClassifyStderrLineRelaysPlainText(t *testing.T) {
	line := "OK: cursor commands accepted"
	level, msg, _, inPanic, skip := classifyStderrLine(line, false, slog.LevelWarn)
	if skip {
		t.Fatal("plain stderr line should be relayed at WARN relayLevel")
	}
	if level != slog.LevelWarn {
		t.Fatalf("level = %v, want WARN", level)
	}
	if msg != line {
		t.Fatalf("msg = %q, want %q", msg, line)
	}
	if inPanic {
		t.Fatal("plain stderr line should not enter panic mode")
	}
}

// TestClassifyStderrLinePanicForcedToError is the core regression guard for
// the bug documented in known-failures entry "SDK NewFromTLSEnv missing
// initCallbackDefaults": a plugin process panic (panic: ... + goroutine
// trace) parsed as LevelInfo and was silently dropped by the default WARN
// relay filter. classifyStderrLine must force panic-block lines to ERROR so
// they always reach the engine logs.
//
// VALIDATES: Panic prefix forces ERROR and skip=false at WARN relayLevel.
// PREVENTS: A plugin panic being silently swallowed by the relay filter.
func TestClassifyStderrLinePanicForcedToError(t *testing.T) {
	level, _, _, inPanic, skip := classifyStderrLine(
		"panic: runtime error: index out of range [5] with length 3",
		false,
		slog.LevelWarn,
	)
	if skip {
		t.Fatal("panic line must not be filtered out by relayLevel")
	}
	if level != slog.LevelError {
		t.Fatalf("level = %v, want ERROR", level)
	}
	if !inPanic {
		t.Fatal("panic line must set inPanic=true so follow-up lines also reach ERROR")
	}
}

// TestClassifyStderrLinePanicBlockContinuation verifies the stack-trace
// lines that follow "panic:" (goroutine header, function frames, file
// paths, exit status) inherit ERROR level even though they are plain text.
//
// VALIDATES: Continuation lines in an active panic block stay at ERROR.
// PREVENTS: Partial relay where only the "panic:" line reaches logs but
// the stack trace needed to diagnose it is dropped.
func TestClassifyStderrLinePanicBlockContinuation(t *testing.T) {
	inPanic := true
	// Realistic Go runtime panic follow-up lines. None of these contain
	// level=/msg= so they all parse as LevelInfo in isolation.
	for _, line := range []string{
		"",
		"goroutine 1 [running]:",
		"main.doStuff(...)",
		"\t/path/to/file.go:42 +0x1f",
		"exit status 2",
	} {
		var (
			level slog.Level
			skip  bool
		)
		level, _, _, inPanic, skip = classifyStderrLine(line, inPanic, slog.LevelWarn)
		if skip {
			t.Fatalf("panic-block continuation %q was filtered out", line)
		}
		if level != slog.LevelError {
			t.Fatalf("line %q level = %v, want ERROR", line, level)
		}
		if !inPanic {
			t.Fatalf("line %q cleared inPanic mid-stack", line)
		}
	}
}

// TestClassifyStderrLinePanicBlockEndsOnValidSlog verifies that if a
// plugin emits a valid slog line after a panic prefix (unlikely, but
// possible e.g. when two plugins share a stderr pipe), the classifier
// exits panic mode and resumes normal level-based filtering.
//
// VALIDATES: A well-formed slog line resets inPanic.
// PREVENTS: A spurious early "panic:" line permanently forcing every
// subsequent line to ERROR for the lifetime of the process.
func TestClassifyStderrLinePanicBlockEndsOnValidSlog(t *testing.T) {
	slogLine := `time=2026-04-07T10:00:00 level=INFO msg="resumed" peer=10.0.0.1`
	level, _, _, inPanic, skip := classifyStderrLine(slogLine, true, slog.LevelWarn)
	if !skip {
		t.Fatal("INFO line below WARN relayLevel should be skipped after panic block ends")
	}
	if level != slog.LevelInfo {
		t.Fatalf("level = %v, want INFO", level)
	}
	if inPanic {
		t.Fatal("valid slog line must clear inPanic")
	}
}

// TestClassifyStderrLineFatalErrorPrefix verifies that "fatal error:"
// (emitted by the Go runtime for unrecoverable errors like deadlock
// detection and out-of-memory) is recognized alongside "panic:".
//
// VALIDATES: fatal error: prefix also triggers ERROR forcing.
// PREVENTS: Go runtime fatal errors being filtered out while panics are not.
func TestClassifyStderrLineFatalErrorPrefix(t *testing.T) {
	line := "fatal error: all goroutines are asleep - deadlock!"
	level, _, _, inPanic, skip := classifyStderrLine(line, false, slog.LevelWarn)
	if skip {
		t.Fatal("fatal error line must not be filtered out")
	}
	if level != slog.LevelError {
		t.Fatalf("level = %v, want ERROR", level)
	}
	if !inPanic {
		t.Fatal("fatal error must set inPanic=true")
	}
}

// TestClassifyStderrLinePanicInMessageNotMatched verifies that a plugin
// log line whose msg contains the word "panic" is NOT treated as a panic
// start. Only lines that begin with "panic:" or "fatal error:" should
// trigger the forced-ERROR override.
//
// VALIDATES: Mid-message "panic" does not trigger panic-block mode.
// PREVENTS: Noisy over-escalation of plugin log messages that happen to
// discuss panics in their prose.
func TestClassifyStderrLinePanicInMessageNotMatched(t *testing.T) {
	line := `time=2026-04-07T10:00:00 level=INFO msg="recovered from panic in handler" peer=10.0.0.1`
	level, _, _, inPanic, skip := classifyStderrLine(line, false, slog.LevelWarn)
	if !skip {
		t.Fatal("INFO line below WARN relayLevel should be skipped")
	}
	if level != slog.LevelInfo {
		t.Fatalf("level = %v, want INFO (not ERROR)", level)
	}
	if inPanic {
		t.Fatal("mid-message 'panic' must not trigger panic block")
	}
}

// observerSentinelReason is a failure reason carrying both characters the slog
// text format escapes: a double quote and a backslash. The quoted token is the
// shape the plugin engine really produces -- run 31225029268 relayed
// `expected 'add' or 'del' before prefix: got "destination-ipv4"`.
const observerSentinelReason = `RPC error: got "destination-ipv4" and a back\slash`

// observerSentinelLine is the exact stderr line fixture.ReportFailure
// (internal/test/fixture/fixture.go) writes for observerSentinelReason.
//
// The literal pins the compiled producer's slog text contract at the relay
// boundary. Before this test existed, a writer that emitted an unescaped quote
// truncated every relayed reason at the quote and nothing noticed.
const observerSentinelLine = `time=runtime level=ERROR msg="ZE-OBSERVER-FAIL: RPC error: got \"destination-ipv4\" and a back\\slash" subsystem=test.observer`

// TestClassifyStderrLineDecodesObserverSentinelEscapes drives the relay's own
// classifier over the observer sentinel as the observer writes it.
//
// VALIDATES: a reason containing a double quote and a backslash reaches the
// relay intact, with the trailing subsystem attribute still an attribute.
// PREVENTS: the loss seen in run 31225029268, where msg closed at the reason's
// own quote and the remainder became the attribute key
// `original.destination-ipv4\"\" subsystem`. The ZE-OBSERVER-FAIL marker
// survived that, so the test still failed -- but the reason a reader needs to
// act on was cut off exactly where it named the cause.
//
// DISCRIMINATES: drop the escape decoding from slogutil.ParseLogLine and msg
// comes back carrying literal backslashes, which slog then escapes again on
// re-emit; revert findClosingQuote to its byte-before test and the backslash
// before the closing quote swallows the subsystem attribute.
func TestClassifyStderrLineDecodesObserverSentinelEscapes(t *testing.T) {
	level, msg, attrs, inPanic, skip := classifyStderrLine(observerSentinelLine, false, slog.LevelWarn)

	if skip {
		t.Fatal("an ERROR sentinel must never be dropped by the relay filter")
	}
	if level != slog.LevelError {
		t.Fatalf("level = %v, want ERROR", level)
	}
	if inPanic {
		t.Fatal("a valid slog line must not open a panic block")
	}

	want := "ZE-OBSERVER-FAIL: " + observerSentinelReason
	if msg != want {
		t.Fatalf("msg = %q, want %q", msg, want)
	}

	var subsystem string
	for i := 0; i+1 < len(attrs); i += 2 {
		if attrs[i] == "subsystem" {
			subsystem, _ = attrs[i+1].(string)
		}
	}
	if subsystem != "test.observer" {
		t.Fatalf("subsystem attr = %q, want %q -- the reason's escapes must not "+
			"swallow the attributes that follow it", subsystem, "test.observer")
	}
}

// failingStderr yields prefix, then fails. It models the plugin's stderr pipe
// breaking part way through a line.
type failingStderr struct {
	prefix []byte
	err    error
}

func (f *failingStderr) Read(p []byte) (int, error) {
	if len(f.prefix) == 0 {
		return 0, f.err
	}
	n := copy(p, f.prefix)
	f.prefix = f.prefix[n:]
	return n, nil
}

// captureRelay swaps the package's relay logger for one writing into buf, and
// restores it when the test ends. stderrLogger is a package var of func type,
// which is what makes the relay's own output assertable.
func captureRelay(t *testing.T, buf *strings.Builder) {
	t.Helper()
	orig := stderrLogger
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	stderrLogger = func() *slog.Logger { return logger }
	t.Cleanup(func() { stderrLogger = orig })
}

// TestRelayStderrReportsAReadFailure drives a stderr pipe that breaks part way
// through a line.
//
// VALIDATES: the relay says it stopped.
// PREVENTS: the relay ending for the life of the plugin with nothing logged, so
// that a panic printed later never reaches the engine log. That silent loss is
// the exact failure the panic-forcing rule in relayStderrFrom exists to stop,
// and an unchecked scanner reopened it one layer down.
func TestRelayStderrReportsAReadFailure(t *testing.T) {
	var out strings.Builder
	captureRelay(t, &out)

	p := &Process{config: plugin.PluginConfig{Name: "test-plugin"}}
	p.relayStderrFrom(&failingStderr{
		prefix: []byte("time=2026-01-01 level=ERROR msg=\"first line\"\npartial"),
		err:    errors.New("pipe broke"),
	})

	got := out.String()
	if !strings.Contains(got, "relay stopped") {
		t.Fatalf("the relay did not report that it stopped:\n%s", got)
	}
	if !strings.Contains(got, "pipe broke") {
		t.Fatalf("the relay did not name the read failure:\n%s", got)
	}
	if !strings.Contains(got, "test-plugin") {
		t.Fatalf("the relay did not name the plugin:\n%s", got)
	}
}

// TestRelayFollowsTheConfiguredLevel writes one debug line before the relay
// level of the configuration is in force and one after it, as a plugin that
// starts ahead of the configuration does.
//
// VALIDATES: the relay judges each line by the level in force when it arrives.
// PREVENTS: `system log relay debug` reaching a plugin only when it starts again.
func TestRelayFollowsTheConfiguredLevel(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv("ze.log.relay", "")
	env.ResetCache()
	var out strings.Builder
	captureRelay(t, &out)

	read, write := io.Pipe()
	done := make(chan struct{})
	p := &Process{config: plugin.PluginConfig{Name: "test-plugin"}}
	go func() {
		defer close(done)
		p.relayStderrFrom(read)
	}()
	// A pipe hands a write over whole, and the scanner asks for more only after
	// it has relayed the line, so the empty line marks the first one as judged.
	line := func(text string) {
		_, err := io.WriteString(write, text+"\n")
		require.NoError(t, err)
	}
	line(`time=2026-01-01 level=DEBUG msg="before the level"`)
	line("")
	require.NoError(t, env.SetFromConfig("ze.log.relay", "debug"))
	line(`time=2026-01-01 level=DEBUG msg="after the level"`)
	require.NoError(t, write.Close())
	<-done

	require.NotContains(t, out.String(), "before the level")
	require.Contains(t, out.String(), "after the level")
}

// TestRelayStderrReportsAnOverLongLine covers the failure mode with no
// underlying I/O error: one plugin log line above bufio.MaxScanTokenSize.
func TestRelayStderrReportsAnOverLongLine(t *testing.T) {
	var out strings.Builder
	captureRelay(t, &out)

	p := &Process{config: plugin.PluginConfig{Name: "test-plugin"}}
	p.relayStderrFrom(strings.NewReader(strings.Repeat("x", bufio.MaxScanTokenSize+1)))

	if !strings.Contains(out.String(), "relay stopped") {
		t.Fatalf("an over-long line ended the relay with nothing logged:\n%s", out.String())
	}
}

// TestRelayStderrIsQuietOnAWholeStream pins the other side: a stream that ends
// at EOF reports no stoppage.
func TestRelayStderrIsQuietOnAWholeStream(t *testing.T) {
	var out strings.Builder
	captureRelay(t, &out)

	p := &Process{config: plugin.PluginConfig{Name: "test-plugin"}}
	p.relayStderrFrom(strings.NewReader("time=2026-01-01 level=ERROR msg=\"a whole line\"\n"))

	got := out.String()
	if strings.Contains(got, "relay stopped") {
		t.Fatalf("a clean EOF was reported as a stopped relay:\n%s", got)
	}
	if !strings.Contains(got, "a whole line") {
		t.Fatalf("the relayed line is missing:\n%s", got)
	}
}

type failingCloser struct {
	err error
}

func (f failingCloser) Close() error {
	return f.err
}

func stderrDrainUnboundedEvents() []report.Issue {
	var events []report.Issue
	issues := report.Errors(0)
	for i := range issues {
		issue := &issues[i]
		if issue.Code == CodeDoctorPluginStderrDrainUnbounded {
			events = append(events, *issue)
		}
	}
	return events
}

// TestStderrDrainUnboundedLogsWarnAndRaisesDoctorCode exercises both stderr
// drain bound failures: a non-closed SetReadDeadline failure in
// stderrRelayReader.extendDeadline (bounded to one WARN per reader across
// repeated reads, with os.ErrClosed staying silent) and a parent stderr
// write-end close failure in closeParentStderrWrite.
//
// VALIDATES: AC-2 and AC-3 for CodeDoctorPluginStderrDrainUnbounded and the
// once-per-reader WARN boundary on repeated reads of a non-deadline fd.
// PREVENTS: an unarmed post-reap stderr drain bound or leaked parent write fd
// dropping below WARN, or repeated reads flooding logs and the error ring.
func TestStderrDrainUnboundedLogsWarnAndRaisesDoctorCode(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	logs := captureProcessWarnLogs(t)

	t.Run("extendDeadline non-closed error warns once per reader", func(t *testing.T) {
		const pluginName = "test-stderr-deadline"
		report.ResetForTest()
		logs.Reset()

		// A regular file does not support read deadlines (os.ErrNoDeadline),
		// so SetReadDeadline fails with a non-closed error on every call.
		file, err := os.CreateTemp(t.TempDir(), "stderr-nodeadline-*")
		require.NoError(t, err)
		t.Cleanup(func() { _ = file.Close() })
		_, err = file.WriteString("line1\nline2\nline3\n")
		require.NoError(t, err)
		_, err = file.Seek(0, io.SeekStart)
		require.NoError(t, err)

		reader := newStderrRelayReader(file, time.Second)
		reader.plugin = pluginName
		reader.markReaped()

		chunk := make([]byte, 4)
		for {
			_, readErr := reader.Read(chunk)
			if errors.Is(readErr, io.EOF) {
				break
			}
			require.NoError(t, readErr)
		}

		gotLog := logs.String()
		require.Equal(t, 1, strings.Count(gotLog, "level=WARN"),
			"extendDeadline must emit exactly one WARN per reader across repeated reads:\n%s", gotLog)
		require.Contains(t, gotLog, "code="+CodeDoctorPluginStderrDrainUnbounded)
		require.Contains(t, gotLog, pluginName)

		events := stderrDrainUnboundedEvents()
		require.Len(t, events, 1, "extendDeadline must raise one report-bus event per reader")
		require.Equal(t, pluginName, events[0].Subject)
		require.Contains(t, events[0].Message, pluginName)
		require.NotEmpty(t, events[0].Fix)
	})

	t.Run("extendDeadline os.ErrClosed stays silent", func(t *testing.T) {
		report.ResetForTest()
		logs.Reset()

		readEnd, writeEnd, err := os.Pipe()
		require.NoError(t, err)
		require.NoError(t, writeEnd.Close())
		require.NoError(t, readEnd.Close())

		reader := newStderrRelayReader(readEnd, time.Second)
		reader.plugin = "test-stderr-closed"
		reader.markReaped()

		require.Empty(t, logs.String(), "os.ErrClosed during teardown must not emit a WARN log")
		require.Empty(t, stderrDrainUnboundedEvents(), "os.ErrClosed during teardown must not raise a report event")
	})

	t.Run("closeParentStderrWrite error warns and raises doctor code", func(t *testing.T) {
		const pluginName = "test-stderr-write-close"
		const closeCause = "bad file descriptor"
		report.ResetForTest()
		logs.Reset()

		closeParentStderrWrite(pluginName, failingCloser{err: errors.New(closeCause)})

		gotLog := logs.String()
		require.Contains(t, gotLog, "level=WARN", "closeParentStderrWrite failure must log at WARN")
		require.Contains(t, gotLog, "code="+CodeDoctorPluginStderrDrainUnbounded)
		require.Contains(t, gotLog, pluginName)
		require.Contains(t, gotLog, closeCause)

		events := stderrDrainUnboundedEvents()
		require.Len(t, events, 1, "closeParentStderrWrite failure must raise one report-bus event")
		require.Equal(t, pluginName, events[0].Subject)
		require.Contains(t, events[0].Message, pluginName)
		require.Contains(t, events[0].Message, closeCause)
		require.NotEmpty(t, events[0].Fix)
	})
}

// TestRelayStderrPreservesRepeatedPanicStackLines verifies that identical stack
// frames inside a relayed Go panic block bypass repeated-message backoff.
//
// VALIDATES: relayStderrFrom passes slogutil.WithoutBackoff for panic-block lines.
// PREVENTS: backoffHandler dropping repeated recursive stack frames during a plugin crash.
func TestRelayStderrPreservesRepeatedPanicStackLines(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv("ze.log.plugin.relay.panic", "warn")
	t.Setenv("ze.log.relay", "warn")
	env.ResetCache()

	orig := stderrLogger
	relayLog := slogutil.Logger("plugin.relay.panic")
	stderrLogger = func() *slog.Logger { return relayLog }
	t.Cleanup(func() { stderrLogger = orig })

	const frame = "\t/pkg/worker.go:42 +0x123"
	countFrames := func() int {
		snap, err := slogutil.GlobalLogRing().Snapshot(0, "error", "plugin.relay.panic")
		require.NoError(t, err)
		n := 0
		for _, entry := range snap {
			if entry.Message == frame {
				n++
			}
		}
		return n
	}
	before := countFrames()

	panicDump := strings.Join([]string{
		"panic: stack overflow",
		"goroutine 1 [running]:",
		frame,
		frame,
		frame,
	}, "\n") + "\n"

	p := &Process{config: plugin.PluginConfig{Name: "panic-plugin"}}
	p.relayStderrFrom(strings.NewReader(panicDump))

	require.Equal(t, 3, countFrames()-before, "all 3 identical panic stack frames must survive backoffHandler")
}
