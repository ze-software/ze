// Design: docs/architecture/api/process-protocol.md -- problems a plugin reports to the daemon.
// Related: ../rpc/report.go -- the report-issue wire type and its bounds

package sdk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Issue is one problem a plugin raises on the daemon's report bus
// (RaiseIssue). Code MUST be an event code the daemon registered
// (`ze show diagnostic <code>` describes it), so doctor renders the problem
// under that code; Fix is the command that fixes Subject, or empty when the
// plugin knows none.
type Issue struct {
	NetworkInstance string
	Severity        rpc.ReportSeverity
	Code            string
	Subject         string
	Message         string
	Fix             string
}

// reportsHeldMax bounds the raises and clears a plugin makes while Run drives
// its startup handshake. A plugin raises once per change of a condition, so
// a startup that makes more is looping; the report past the bound is refused.
const reportsHeldMax = 256

// errReportsHeldFull answers a report past reportsHeldMax made before the
// handshake ended.
var errReportsHeldFull = errors.New("the plugin made more than " + strconv.Itoa(reportsHeldMax) +
	" problem reports before its startup handshake ended, and the daemon takes none until it does: raise a problem once when it starts and clear it when it ends")

// errReportNotTaken answers a held report the plugin stopped before sending:
// its handshake failed, or Run returned while the report waited.
var errReportNotTaken = errors.New("the plugin stopped before the daemon took this problem report, which it made during its startup handshake")

// heldReport is one report waiting for the engine's ready, and the answer its
// caller waits for. withdrawn and sending are guarded by reportHold.mu: the
// caller withdraws an entry not yet sending, and the sender skips a withdrawn
// one, so a report whose caller gave up is never sent.
type heldReport struct {
	in rpc.ReportIssueInput
	// answer carries the one answer the entry ever gets: the engine's, or why
	// it was not sent. Capacity 1, so the answering side never waits for a
	// caller that already returned.
	answer    chan error
	withdrawn bool
	sending   bool
}

// reportHold keeps the reports a plugin makes while Run drives its startup
// handshake. The engine accepts report-issue only once it has accepted the
// plugin's ready, and a plugin meets problems earlier, on workers its
// configure started: those reports wait here, in order, and Run sends them
// once ready is accepted. Each caller waits for its own report's answer. The
// zero value holds nothing, so a plugin that does not run the handshake sends
// at once. Safe for concurrent use.
type reportHold struct {
	mu      sync.Mutex
	holding bool
	held    []*heldReport
}

// start makes later reports wait. Run calls it before Stage 1.
func (h *reportHold) start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.holding = true
}

// keep holds in when the handshake has not ended, answering its entry and
// kept true. It answers kept false when the report is to be sent now.
func (h *reportHold) keep(in *rpc.ReportIssueInput) (entry *heldReport, kept bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.holding {
		return nil, false, nil
	}
	if len(h.held) >= reportsHeldMax {
		return nil, false, errReportsHeldFull
	}
	entry = &heldReport{in: *in, answer: make(chan error, 1)}
	h.held = append(h.held, entry)
	return entry, true, nil
}

// take hands over the reports held so far. When there are none it stops
// holding in the same step, so a report made after that is sent directly and
// never overtakes one still held.
func (h *reportHold) take() []*heldReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	held := h.held
	h.held = nil
	if len(held) == 0 {
		h.holding = false
	}
	return held
}

// begin marks entry as sending, unless its caller withdrew it first: the
// sender sends it only when begin answers true.
func (h *reportHold) begin(entry *heldReport) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if entry.withdrawn {
		return false
	}
	entry.sending = true
	return true
}

// withdraw takes entry back for a caller that stopped waiting, unless it is
// already sending: a withdrawn entry leaves the hold and is never sent.
func (h *reportHold) withdraw(entry *heldReport) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if entry.sending {
		return
	}
	entry.withdrawn = true
	h.held = slices.DeleteFunc(h.held, func(other *heldReport) bool { return other == entry })
}

// await waits for entry's answer, bounded by ctx. When ctx ends first, the
// entry is withdrawn and the caller gets ctx's error: the engine did not take
// the report, or the caller can no longer learn that it did.
func (h *reportHold) await(ctx context.Context, entry *heldReport) error {
	select {
	case err := <-entry.answer:
		return err
	case <-ctx.Done():
	}
	h.withdraw(entry)
	select {
	case err := <-entry.answer:
		return err
	default:
	}
	return fmt.Errorf("the daemon had not taken this problem report when the wait for it ended, because the plugin's startup handshake was still running: %w", ctx.Err())
}

// drop stops holding and hands over what is held, for the caller to answer.
func (h *reportHold) drop() []*heldReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	held := h.held
	h.held = nil
	h.holding = false
	return held
}

// RaiseIssue raises issue on the daemon's report bus under this plugin's
// name, where show warnings, show errors and show doctor read it. A warning
// stays active until ClearIssue clears it, and a second raise of one code and
// subject refreshes it; an error is an event and cannot be cleared.
//
// It works the same internal and forked: a forked plugin's own report bus is
// a copy nothing reads, so a problem raised there reaches no operator. The
// engine takes report-issue only after the startup handshake: a raise or a
// clear made while Run drives the handshake (from a worker OnConfigure
// started) is checked against the wire bounds, held in order, sent once the
// engine has accepted ready, and the call returns the engine's answer then.
// The wait is bounded by ctx: when ctx ends first, the report is withdrawn,
// never sent, and the call returns ctx's error. A report from code the
// handshake waits on (OnConfigure itself) cannot be answered before ctx ends,
// so a plugin MUST raise from a worker during the handshake. When the
// handshake fails, every held report returns an error. The engine refuses a
// code it does not describe, a field past its bound, a raise past
// rpc.ReportRaisesPerWindow, and a new warning past the plugin's share of
// active warnings (rpc.ReportActiveWarningsShare), with an error naming the
// cause.
func (p *Plugin) RaiseIssue(ctx context.Context, issue Issue) error {
	in := rpc.ReportIssueInput{
		NetworkInstance: issue.NetworkInstance,
		Action:          rpc.ReportRaise,
		Severity:        issue.Severity,
		Code:            issue.Code,
		Subject:         issue.Subject,
		Message:         issue.Message,
		Fix:             issue.Fix,
	}
	return p.reportCall(ctx, &in)
}

// ClearIssue removes the active warning of code and subject this plugin
// raised. Clearing a warning that is not active succeeds and changes nothing.
// A clear made during the startup handshake is held as RaiseIssue describes.
func (p *Plugin) ClearIssue(ctx context.Context, code, subject string) error {
	return p.ClearIssueInInstance(ctx, "", code, subject)
}

// ClearIssueInInstance removes the active warning of code and subject this
// plugin raised in networkInstance ("" for default).
func (p *Plugin) ClearIssueInInstance(ctx context.Context, networkInstance, code, subject string) error {
	in := rpc.ReportIssueInput{
		NetworkInstance: networkInstance,
		Action:          rpc.ReportClear,
		Code:            code,
		Subject:         subject,
	}
	return p.reportCall(ctx, &in)
}

// reportCall checks in against the wire bounds before it is sent, the same
// check the engine makes on receipt, so a call the bounds refuse costs no
// round trip, and holds it while the handshake runs.
func (p *Plugin) reportCall(ctx context.Context, in *rpc.ReportIssueInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := rpc.ValidateReportIssue(in); err != nil {
		return err
	}
	entry, kept, err := p.reports.keep(in)
	if err != nil {
		return err
	}
	if kept {
		return p.reports.await(ctx, entry)
	}
	return p.callEngine(ctx, rpc.MethodReportIssue, in)
}

// startHeldReports ends the holding Run started, once the engine accepted
// ready. With nothing held it ends at once, before Run calls OnStarted, so a
// report made from then on is sent directly and its caller gets the engine's
// answer. Otherwise it sends the held reports, in order, on one worker, a
// one-time lifecycle step: a forked plugin's request may wait until the
// daemon's runtime reader starts, and Run must not wait for it. The worker
// ends when nothing is left held, which ends the holding, or when stop is
// called. Run MUST call stop before it returns; stop cancels the sends and
// returns once the worker has exited.
func (p *Plugin) startHeldReports(ctx context.Context) (stop func()) {
	held := p.reports.take()
	if len(held) == 0 {
		return func() {}
	}
	sendCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go p.sendHeldReports(sendCtx, held, done)
	return func() {
		cancel()
		<-done
	}
}

// sendHeldReports is the worker of startHeldReports, starting with held. A
// report made while it sends is held behind the others and sent in the next
// round, so the engine sees every raise and clear in the order the plugin made
// them. Each entry gets one answer: the engine's, or errReportNotTaken for the
// entries left when stop ends the worker. A withdrawn entry is skipped.
func (p *Plugin) sendHeldReports(ctx context.Context, held []*heldReport, done chan<- struct{}) {
	defer close(done)
	for ; len(held) > 0; held = p.reports.take() {
		for index, entry := range held {
			if ctx.Err() != nil {
				answerHeldReports(held[index:], errReportNotTaken)
				return
			}
			if !p.reports.begin(entry) {
				continue
			}
			entry.answer <- p.callEngine(ctx, rpc.MethodReportIssue, &entry.in)
		}
	}
}

// dropHeldReports ends the holding when Run returns, and answers each report
// a handshake that never ended, or a stop during their sending, left unsent:
// its caller learns the daemon never took it.
func (p *Plugin) dropHeldReports() {
	answerHeldReports(p.reports.drop(), errReportNotTaken)
}

// answerHeldReports gives each entry in held, none of which has had an answer,
// err as its answer. A withdrawn entry's caller has returned, and the answer
// stays in its buffer.
func answerHeldReports(held []*heldReport, err error) {
	for _, entry := range held {
		entry.answer <- err
	}
}
