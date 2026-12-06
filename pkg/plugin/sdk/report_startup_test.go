// Design: docs/architecture/api/process-protocol.md -- problems a plugin reports to the daemon.
// Related: report.go -- the reports held while Run drives the startup handshake

package sdk

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// heldReports answers how many reports wait for the engine's ready.
func heldReports(p *Plugin) int {
	p.reports.mu.Lock()
	defer p.reports.mu.Unlock()
	return len(p.reports.held)
}

// waitHeld waits until want reports are held, so the test orders reports made
// on separate goroutines.
func waitHeld(t *testing.T, p *Plugin, want int) {
	t.Helper()
	require.Eventually(t, func() bool { return heldReports(p) == want }, 2*time.Second, time.Millisecond,
		"%d reports held", want)
}

// readReport reads the next engine request, requires a report-issue, and
// answers its decoded parameters.
func readReport(t *testing.T, ctx context.Context, engine *engineSide) (*rpc.Request, map[string]any) {
	t.Helper()
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, rpc.MethodReportIssue, req.Method)
	var got map[string]any
	require.NoError(t, json.Unmarshal(req.Params, &got))
	return req, got
}

// awaitReport waits for the answer a report's caller got.
func awaitReport(t *testing.T, ctx context.Context, answer <-chan error) error {
	t.Helper()
	select {
	case err := <-answer:
		return err
	case <-ctx.Done():
		t.Fatal("the report's caller got no answer")
		return nil
	}
}

// requireNoAnswer requires that a held report's caller is still waiting.
func requireNoAnswer(t *testing.T, answer <-chan error, why string) {
	t.Helper()
	select {
	case err := <-answer:
		t.Fatalf("%s, but the caller already returned %v", why, err)
	default:
	}
}

// TestReportDuringHandshakeSentAfterReady proves a raise and a clear that
// workers make during the handshake put nothing on the wire before the engine
// accepted ready, reach the engine after it in the order they were made, and
// each return the engine's own answer to its caller: a held raise the engine
// refuses returns that refusal, so the caller can count it unlisted.
//
// VALIDATES: a plugin that meets a problem during startup still starts, the
// problem reaches the daemon's report bus once the engine takes it, and the
// caller learns whether it did.
// PREVENTS: a report-issue read where the engine expects declare-capabilities
// or ready, which failed the plugin's startup (a BFD send failure at boot), and
// a held raise answered nil although the engine later refused it.
func TestReportDuringHandshakeSentAfterReady(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	held := Issue{Severity: rpc.ReportWarning, Code: "doctor-bfd-send-failed", Subject: "peer 198.51.100.9", Message: "send failed", Fix: "ze show bfd session address 198.51.100.9"}
	raised := make(chan error, 1)
	cleared := make(chan error, 1)
	p.OnConfigure(func([]ConfigSection) error {
		// Workers the configure started report, as BFD's session workers do.
		go func() { raised <- p.RaiseIssue(ctx, held) }()
		waitHeld(t, p, 1)
		go func() { cleared <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.10") }()
		waitHeld(t, p, 2)
		return nil
	})
	runDone := make(chan error, 1)
	go func() { runDone <- p.Run(ctx, &Registration{}) }()

	// Stages 1 to 4 read declare-registration and declare-capabilities as the
	// plugin's only requests: a report sent during the handshake would be read
	// in their place.
	completeStagesOneToFour(t, ctx, engine)
	requireNoAnswer(t, raised, "a held raise waits for the engine's answer")
	requireNoAnswer(t, cleared, "a held clear waits for the engine's answer")
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method, "no report reaches the engine before ready")
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	req, got := readReport(t, ctx, engine)
	assert.Equal(t, map[string]any{
		"action": "raise", "severity": "warning", "code": "doctor-bfd-send-failed",
		"subject": "peer 198.51.100.9", "message": "send failed", "fix": "ze show bfd session address 198.51.100.9",
	}, got, "the held raise is sent first, with its fields")
	requireNoAnswer(t, raised, "the raise is on the wire and the engine has not answered")
	require.NoError(t, engine.mux.SendError(ctx, req.ID, "refused for the test: past the raise budget"))
	err := awaitReport(t, ctx, raised)
	require.Error(t, err, "the engine refused the held raise after ready")
	assert.Contains(t, err.Error(), "refused for the test: past the raise budget", "the refusal reaches the raise's caller")

	req, got = readReport(t, ctx, engine)
	assert.Equal(t, map[string]any{"action": "clear", "code": "doctor-bfd-send-failed", "subject": "peer 198.51.100.10"}, got,
		"the held clear follows the raise made before it")
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, awaitReport(t, ctx, cleared), "the engine took the held clear")

	// Once the held reports are sent, a report goes at once and carries the
	// engine's answer back to its caller.
	require.Eventually(t, func() bool {
		p.reports.mu.Lock()
		defer p.reports.mu.Unlock()
		return !p.reports.holding
	}, 2*time.Second, 5*time.Millisecond, "the holding ends once nothing is held")
	live := make(chan error, 1)
	go func() { live <- p.RaiseIssue(ctx, held) }()
	req, _ = readReport(t, ctx, engine)
	require.NoError(t, engine.mux.SendError(ctx, req.ID, "refused for the test"))
	err = awaitReport(t, ctx, live)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refused for the test", "after the handshake the engine's refusal reaches the caller")
	select {
	case runErr := <-runDone:
		t.Fatalf("Run returned while the plugin was running: %v", runErr)
	default:
	}
}

// TestReportMadeWhileHeldReportsAreSentGoesNextInOrder proves a report made
// while the held reports are on their way waits behind them and is sent in
// the next round, in the order it was made, with the engine's answer.
//
// VALIDATES: the engine sees every raise and clear in the order the plugin
// made them, across the end of the handshake.
// PREVENTS: a report made during the send overtaking a held one, or lost.
func TestReportMadeWhileHeldReportsAreSentGoesNextInOrder(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	first := make(chan error, 1)
	p.OnConfigure(func([]ConfigSection) error {
		go func() { first <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.1") }()
		waitHeld(t, p, 1)
		return nil
	})
	go p.Run(ctx, &Registration{}) //nolint:errcheck // the test ends Run through its cleanup

	completeStagesOneToFour(t, ctx, engine)
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	inFlight, got := readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.1", got["subject"])
	// The held clear is on the wire, unanswered: these two wait behind it.
	second := make(chan error, 1)
	go func() { second <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.2") }()
	waitHeld(t, p, 1)
	third := make(chan error, 1)
	go func() { third <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.3") }()
	waitHeld(t, p, 2)
	require.NoError(t, engine.mux.SendOK(ctx, inFlight.ID))
	require.NoError(t, awaitReport(t, ctx, first))

	req, got = readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.2", got["subject"], "the report made first during the send goes first")
	require.NoError(t, engine.mux.SendError(ctx, req.ID, "refused for the test"))
	err := awaitReport(t, ctx, second)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refused for the test", "the next round carries the engine's answer too")

	req, got = readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.3", got["subject"])
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, awaitReport(t, ctx, third))
}

// TestReportHeldPastItsContextWithdrawn proves a held report whose caller's
// context ends before ready returns that context's error and never reaches
// the engine: the issue queue bounds each report at a second, and its caller
// raises again when the report was not taken.
//
// VALIDATES: a held report returns once its context is done (the
// issuequeue.Publisher contract), with the cause.
// PREVENTS: a caller counting a raise listed that the engine never took, and
// a withdrawn raise sent after ready beside the caller's own retry.
func TestReportHeldPastItsContextWithdrawn(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	withdrawn := make(chan error, 1)
	kept := make(chan error, 1)
	// The first caller's context ends once both reports are held, as the
	// issue queue's per-report bound ends during a long handshake.
	short, endShort := context.WithCancel(ctx)
	defer endShort()
	p.OnConfigure(func([]ConfigSection) error {
		go func() {
			withdrawn <- p.RaiseIssue(short, Issue{Severity: rpc.ReportWarning, Code: "doctor-bfd-send-failed", Subject: "peer 198.51.100.7", Message: "m"})
		}()
		waitHeld(t, p, 1)
		go func() { kept <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.8") }()
		waitHeld(t, p, 2)
		endShort()
		return nil
	})
	go p.Run(ctx, &Registration{}) //nolint:errcheck // the test ends Run through its cleanup

	completeStagesOneToFour(t, ctx, engine)
	err := awaitReport(t, ctx, withdrawn)
	require.ErrorIs(t, err, context.Canceled, "the caller's context ends the wait")
	assert.Contains(t, err.Error(), "startup handshake", "the error says why the report was not taken")
	assert.Equal(t, 1, heldReports(p), "the withdrawn report left the hold")

	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	req, got := readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.8", got["subject"], "the withdrawn raise is never sent")
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, awaitReport(t, ctx, kept))
}

// TestReportTakenThenWithdrawnNeverSent proves a held report whose caller
// gives up after the sender took it, while an earlier report is still on the
// wire, is skipped: the next report on the wire is the one made after it.
//
// VALIDATES: the sender sends a taken report only when its caller still waits.
// PREVENTS: a raise the caller counted unsent reaching the bus beside its retry.
func TestReportTakenThenWithdrawnNeverSent(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	first := make(chan error, 1)
	second := make(chan error, 1)
	third := make(chan error, 1)
	short, endShort := context.WithCancel(ctx)
	defer endShort()
	p.OnConfigure(func([]ConfigSection) error {
		go func() { first <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.11") }()
		waitHeld(t, p, 1)
		go func() { second <- p.ClearIssue(short, "doctor-bfd-send-failed", "peer 198.51.100.12") }()
		waitHeld(t, p, 2)
		go func() { third <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.13") }()
		waitHeld(t, p, 3)
		return nil
	})
	go p.Run(ctx, &Registration{}) //nolint:errcheck // the test ends Run through its cleanup

	completeStagesOneToFour(t, ctx, engine)
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// The sender took all three and the first is on the wire, unanswered.
	inFlight, got := readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.11", got["subject"])
	assert.Equal(t, 0, heldReports(p), "the sender took every held report")
	endShort()
	require.ErrorIs(t, awaitReport(t, ctx, second), context.Canceled, "the second caller gave up")
	require.NoError(t, engine.mux.SendOK(ctx, inFlight.ID))
	require.NoError(t, awaitReport(t, ctx, first))

	req, got = readReport(t, ctx, engine)
	assert.Equal(t, "peer 198.51.100.13", got["subject"], "the withdrawn report is skipped")
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, awaitReport(t, ctx, third))
}

// TestReportHeldWhenHandshakeFailsAnswered proves a handshake that fails
// answers every held report's caller with an error naming the cause, so no
// caller waits out its bound or counts the report listed.
//
// VALIDATES: dropHeldReports, which Run defers, answers each held report.
// PREVENTS: a held report's caller blocked forever after a failed startup.
func TestReportHeldWhenHandshakeFailsAnswered(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	answers := make(chan error, 2)
	p.OnConfigure(func([]ConfigSection) error {
		go func() { answers <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.5") }()
		go func() { answers <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.6") }()
		waitHeld(t, p, 2)
		return nil
	})
	runDone := make(chan error, 1)
	go func() { runDone <- p.Run(ctx, &Registration{}) }()

	completeStagesOneAndTwo(t, ctx, engine)
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendError(ctx, req.ID, "refused for the test"))
	require.Error(t, awaitReport(t, ctx, runDone), "the handshake failed at stage 3")
	for range 2 {
		require.ErrorIs(t, awaitReport(t, ctx, answers), errReportNotTaken)
	}
}

// TestReportFromOnStartedAnsweredByTheEngine proves that with nothing held
// the holding ends before OnStarted runs: a raise made there is sent at once
// and its caller gets the engine's answer, not a nil that hides a refusal.
//
// VALIDATES: after ready, RaiseIssue carries the engine's answer back.
// PREVENTS: a report from OnStarted held behind a worker that has not run.
func TestReportFromOnStartedAnsweredByTheEngine(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	started := make(chan error, 1)
	p.OnStarted(func(startedCtx context.Context) error {
		started <- p.RaiseIssue(startedCtx, Issue{Severity: rpc.ReportWarning, Code: "doctor-bfd-send-failed", Subject: "peer 198.51.100.9", Message: "m"})
		return nil
	})
	go p.Run(ctx, &Registration{}) //nolint:errcheck // the test ends Run through its cleanup

	completeStagesOneToFour(t, ctx, engine)
	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	req = readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, rpc.MethodReportIssue, req.Method)
	require.NoError(t, engine.mux.SendError(ctx, req.ID, "refused for the test"))
	select {
	case err := <-started:
		require.Error(t, err)
		assert.Contains(t, err.Error(), "refused for the test", "the engine's refusal reaches OnStarted")
	case <-ctx.Done():
		t.Fatal("OnStarted's raise never returned")
	}
}

// TestReportHeldPastTheBoundRefused proves the reports held during the
// handshake are bounded: the report past reportsHeldMax is refused at once
// with the reason, nothing reaches the wire, and every report within the
// bound was held and is answered when the hold is dropped.
func TestReportHeldPastTheBoundRefused(t *testing.T) {
	t.Parallel()

	p, _ := newTestPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p.reports.start()
	answers := make(chan error, reportsHeldMax)
	for range reportsHeldMax {
		// Each held report waits for its answer, so each is made on its own
		// goroutine, as each worker of a plugin makes its own.
		go func() { answers <- p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.9") }()
	}
	waitHeld(t, p, reportsHeldMax)
	err := p.ClearIssue(ctx, "doctor-bfd-send-failed", "peer 198.51.100.9")
	require.ErrorIs(t, err, errReportsHeldFull)
	assert.Equal(t, reportsHeldMax, heldReports(p), "every report within the bound was held, and only those")
	p.dropHeldReports()
	for range reportsHeldMax {
		require.ErrorIs(t, awaitReport(t, ctx, answers), errReportNotTaken)
	}
}
