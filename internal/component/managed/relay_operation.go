// Design: docs/architecture/fleet-config.md -- how one command of the hub ends
// Related: relay.go -- relaySession, which admits, cancels and abandons operations
// Related: relay_pool.go -- RelayPool, whose worker runs an operation

package managed

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errRelayOperationOver stops the worker of an operation whose end another one
// wrote, or whose rows were cut.
var errRelayOperationOver = errors.New("the command was ended, so its answer takes no more lines")

// relayStop is why Ze ended an operation before its command did. It is the cause
// of the operation's context. A context that ended with its session has no
// relayStop, and nobody is left to tell.
type relayStop struct{ problem string }

func (s *relayStop) Error() string { return s.problem }

// errRelayCanceled is the stop of a command whose hub sent relay-cancel.
var errRelayCanceled = &relayStop{problem: "the hub canceled this command"}

// errRelayGrantWithdrawn is the stop of a command whose authorization grant was
// changed or removed by a configuration reload on this device.
var errRelayGrantWithdrawn = &relayStop{problem: "the configuration of this device changed what its hub may run"}

// errRelayOutputOver stops an operation whose answer exceeded a wire cap.
var errRelayOutputOver = errors.New("the command answer exceeded the relay output limit")

// deadlineStop is the stop of a command whose hub-supplied duration expired.
func deadlineStop(budget time.Duration) *relayStop {
	return &relayStop{problem: "the command reached its time limit of " + budget.String()}
}

func (s *relayStop) auditReason() string {
	switch s {
	case errRelayCanceled:
		return "canceled by hub"
	case errRelayGrantWithdrawn:
		return "grant changed or withdrawn"
	default:
		return "time limit exceeded"
	}
}

// refusal is what the hub gets for a command that was stopped. running says that
// the command did not react and still runs.
func (s *relayStop) refusal(running bool) *opererr.Error {
	if running {
		return opererr.New(s.problem+", but it has not stopped",
			"it does not react to the cancellation, and Ze cannot force it. It keeps one of the places for commands of the hub until it ends, "+
				"and it may still change the device. "+relayRestartEnds,
			relayOnDevice(relayShowBlocked))
	}
	return opererr.New(s.problem,
		"it ended before its answer was complete. What it had already changed stays changed",
		"send the command again if you still need its answer")
}

// relayOperation is one command of the hub, from its admission to its end.
//
// Two workers can end it: the worker of the pool that runs it, and the control
// worker of its session once the command did not stop in time. The first of them
// to claim the end writes the last line, and the other one writes nothing more.
// The end of the session claims it too, and writes nothing.
//
// The slot is apart from that: it stays taken until the command returned.
type relayOperation struct {
	requestID uint64 // the number of the request on the connection
	request   fleet.RelayCommandRequest
	session   *relaySession
	slot      relaySlot
	// ctx ends with the session, or with a relayStop as its cause.
	ctx    context.Context //nolint:containedctx // the reader ends the operation while a worker of the pool runs it
	cancel context.CancelCauseFunc

	// cut says that the operation was stopped while its rows were read. Only the
	// worker of the pool uses it.
	cut bool

	// wire keeps the lines of the answer in order when the control worker writes
	// the last one. It is taken before mu, and before relaySession.line.
	wire sync.Mutex

	mu            sync.Mutex
	over          bool // guard: once set, the worker of the pool writes no line
	writing       bool // the worker of the pool waits for the connection
	left          bool // leave() has run for this operation
	monitor       bool
	monitorOpened bool
	eventOrdinal  uint64
	eventBytes    int64
	sent          relaySent
	named         string
	profile       string
	auditOutcome  string
	auditReason   string

	deadlineMu      sync.Mutex
	deadlineStopped bool
	deadlineTimer   *time.Timer
	auditOnce       sync.Once
}

// relaySent is what the hub got of an answer so far.
type relaySent struct {
	opened          bool
	records, faults uint64
	bytes           int64
}

// relayUnnamed stands for a command that no builtin name resolves, such as one of
// a plugin, and for one that was not judged yet.
const relayUnnamed = "a command with no builtin name"

// commandName is the registered name of the command, with no argument, because an
// argument can be a secret.
func (op *relayOperation) commandName() string {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.named == "" {
		return relayUnnamed
	}
	return op.named
}

func (op *relayOperation) setCommandName(name string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.named = name
}

func (op *relayOperation) setProfile(profile string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.profile = profile
}

func (op *relayOperation) setAuditResult(outcome, reason string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.auditOutcome = outcome
	op.auditReason = reason
}

func (op *relayOperation) startDeadline(budget time.Duration) {
	if budget <= 0 {
		return
	}
	op.deadlineMu.Lock()
	defer op.deadlineMu.Unlock()
	if op.deadlineStopped {
		return
	}
	op.deadlineTimer = time.AfterFunc(budget, func() {
		cause := deadlineStop(budget)
		op.cancel(cause)
		if errors.Is(context.Cause(op.ctx), cause) {
			op.session.watchStopped(op)
		}
	})
}

func (op *relayOperation) stopDeadline() {
	op.deadlineMu.Lock()
	op.deadlineStopped = true
	timer := op.deadlineTimer
	op.deadlineTimer = nil
	op.deadlineMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (op *relayOperation) recordAudit(outcome, reason string) {
	op.auditOnce.Do(func() {
		op.mu.Lock()
		cmdName := op.named
		profile := op.profile
		op.mu.Unlock()
		recordDeviceRelayAudit(op.session.daemon.auditRecorder(), op.session.hub,
			op.request.ID, op.request.Actor, op.request.Class, profile, cmdName, outcome, reason)
	})
}

func (op *relayOperation) finishAudit(defaultOutcome, defaultReason string) {
	op.mu.Lock()
	outcome := op.auditOutcome
	reason := op.auditReason
	op.mu.Unlock()
	if outcome == "" {
		outcome = defaultOutcome
		reason = defaultReason
	}
	op.recordAudit(outcome, reason)
}

// describe names the operation for a crash record.
func (op *relayOperation) describe() taskguard.Context {
	var unit textbuf.Buffer
	return taskguard.Context{Unit: unit.Str(op.commandName()).Str(" (hub command ").Uint(op.request.ID).Byte(')').String()}
}

// run judges the command, runs it and writes its answer, on a worker of the pool.
func (op *relayOperation) run() {
	if op.request.Kind == fleet.RelayKindMonitor {
		op.runMonitor()
		return
	}
	if op.ctx.Err() != nil { // it ended while it waited for its worker
		op.endStopped()
		return
	}
	resp := op.session.execute(op)
	if op.stillRunning() {
		op.session.pool.hold(op) // before the answer, so that the next refusal counts it
	}
	op.answer(op.stopRows(resp))
}

// stillRunning says that a handler or forwarded plugin command of the dispatch
// is still running after the dispatch returned.
func (op *relayOperation) stillRunning() bool {
	return op.slot.watch.Running() > 0
}

// panicked ends an operation whose command, or whose answer, panicked.
func (op *relayOperation) panicked(p *taskguard.Panic) {
	op.endError(relayPanicked(p), "internal error")
}

// leave is the last call of the worker for an operation.
func (op *relayOperation) leave() {
	op.stopDeadline()
	op.claim()
	op.mu.Lock()
	op.left = true
	op.mu.Unlock()
	op.finishAudit(audit.OutcomeError, "session closed")
	op.cancel(nil)
	op.session.leave(op)
}

func (op *relayOperation) hasLeft() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.left
}

// answer writes the answer, then starts what the command does once its caller was
// answered, such as a restart. That starts also when the write failed: the
// command was accepted, and the hub may be gone because of it.
func (op *relayOperation) answer(resp *plugin.Response) {
	defer resp.TransportComplete()
	err := plugin.WriteAnswer(op, op.requestID, resp)
	if err == nil {
		return
	}
	if errors.Is(err, errRelayNotSent) {
		op.session.reportUnsent(err)
		op.finishAudit(audit.OutcomeError, "connection lost before answer completed")
		return
	}
	if op.ended() {
		return
	}
	if op.cut {
		op.endStopped()
		return
	}
	if errors.Is(err, errRelayOperationOver) {
		return
	}
	logger().Error("this device could not build the answer of a command its hub sent",
		"code", report.CodeInternalDefect, "command", op.commandName(), "error", err, "fix", "ze show errors")
	op.endError(relayAnswerNotBuilt(err), "answer could not be built") // nothing, when WriteAnswer already said so
}

// Write puts one line of the answer on the connection. It refuses each line after
// the end of the operation, and ends the operation with an operator refusal if a
// line exceeds fleet.RelayFrameBytesMax or the cumulative output exceeds
// fleet.RelayOutputBytesMax so the hub does not drop the session.
func (op *relayOperation) Write(line []byte) (int, error) {
	op.wire.Lock()
	if len(line) > fleet.RelayFrameBytesMax {
		sent, claimed := op.claim()
		op.wire.Unlock()
		if claimed {
			op.recordAudit(audit.OutcomeError, "frame exceeded 1 MiB")
			if op.session.ctx.Err() == nil {
				op.writeEnd(sent, relayLineTooLarge(len(line)))
			}
			op.cancel(errRelayOutputOver)
		}
		return 0, errRelayOperationOver
	}
	if op.exceedsOutputCap(line) {
		sent, claimed := op.claim()
		op.wire.Unlock()
		if claimed {
			op.recordAudit(audit.OutcomeError, "output exceeded 4 MiB")
			if op.session.ctx.Err() == nil {
				op.writeEnd(sent, relayOutputTooLarge())
			}
			op.cancel(errRelayOutputOver)
		}
		return 0, errRelayOperationOver
	}
	accepted, isTerminal := op.takes(line)
	if !accepted {
		op.wire.Unlock()
		return 0, errRelayOperationOver
	}
	if isTerminal {
		op.wire.Unlock()
		op.finishAudit(audit.OutcomeSuccess, "")
		op.wire.Lock()
	}
	op.setWriting(true)
	n, err := op.session.writeLine(line)
	op.written()
	op.wire.Unlock()
	return n, err
}

func (op *relayOperation) exceedsOutputCap(line []byte) bool {
	if isRelayTerminatorKind(relayLineKind(line)) {
		return false
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.over {
		return false
	}
	if op.cut {
		return false
	}
	return op.sent.bytes+int64(len(line)) > fleet.RelayOutputBytesMax
}

func isRelayTerminatorKind(kind string) bool {
	switch kind {
	case rpc.AnswerKindTerminator, rpc.AnswerKindWarning, rpc.AnswerKindSummary:
		return true
	default:
		return false
	}
}

// takes records one line of the answer, and answers false when the answer may
// have no more lines from its worker.
func (op *relayOperation) takes(line []byte) (accepted, isTerminal bool) {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.over {
		return false, false
	}
	if op.cut {
		return false, false // the rows are not complete, so no buffered doc or end may go out
	}
	switch relayLineKind(line) {
	case rpc.AnswerKindHead:
		op.sent.opened = true
	case rpc.AnswerKindRecord:
		op.sent.records++
	case rpc.AnswerKindFault:
		op.sent.faults++
	case rpc.AnswerKindTerminator, rpc.AnswerKindWarning, rpc.AnswerKindSummary:
		op.over = true
		isTerminal = true
	}
	op.sent.bytes += int64(len(line))
	return true, isTerminal
}

func (op *relayOperation) setWriting(v bool) {
	op.mu.Lock()
	op.writing = v
	op.mu.Unlock()
}

func (op *relayOperation) written() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.writing = false
	return op.over
}

// relayLineKind is the kind of an answer line: the word after its number.
func relayLineKind(line []byte) string {
	_, rest, _ := bytes.Cut(line, []byte{' '})
	return string(rest[:min(len(rest), len(rpc.AnswerKindHead))])
}

// claim takes the end of the operation. It answers what the hub got so far, and
// false when the operation already ended.
func (op *relayOperation) claim() (relaySent, bool) {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.over {
		return op.sent, false
	}
	op.over = true
	return op.sent, true
}

func (op *relayOperation) ended() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.over
}

// endError writes reason as the last line and records an error audit entry,
// unless the operation already ended.
func (op *relayOperation) endError(reason *opererr.Error, auditReason string) {
	sent, claimed := op.claim()
	if !claimed {
		return
	}
	op.recordAudit(audit.OutcomeError, auditReason)
	if op.session.ctx.Err() != nil {
		return
	}
	if op.isMonitor() {
		op.writeMonitorOrEnd(sent, reason, fleet.RelayEndFailed)
		return
	}
	op.writeEnd(sent, reason)
}

// writeEnd writes reason as the whole answer, or behind the rows the hub already
// has. The caller MUST have claimed the end.
func (op *relayOperation) writeEnd(sent relaySent, reason *opererr.Error) {
	op.wire.Lock()
	defer op.wire.Unlock()
	op.writeEndLocked(sent, reason)
}

func (op *relayOperation) writeEndLocked(sent relaySent, reason *opererr.Error) {
	if !sent.opened {
		op.session.answerRefusal(op.requestID, reason)
		return
	}
	line := rpc.AppendAnswerTerminator(nil, op.requestID, sent.records, sent.faults, reason.Error())
	if _, err := op.session.writeLine(append(line, '\n')); err != nil {
		op.session.reportUnsent(err)
	}
}

// stopRefusal is the text for an operation that Ze ended, and nil for one that
// nobody ended or that ended with its session.
func (op *relayOperation) stopRefusal(running bool) (*opererr.Error, string) {
	stop, stopped := errors.AsType[*relayStop](context.Cause(op.ctx))
	// refuse-by-default: guards relayOperation -- no stop ended it, so there is no refusal to write and its own answer stands
	if !stopped {
		return nil, ""
	}
	return stop.refusal(running), stop.auditReason()
}

// endStopped ends an operation that was stopped or passed an execution limit,
// in the name of its worker.
func (op *relayOperation) endStopped() {
	if limit, limited := op.slot.watch.ExpiredLimit(); limited {
		op.endError(relayLimitRefusal(limit, op.stillRunning()), "execution limit exceeded")
		return
	}
	reason, auditReason := op.stopRefusal(op.stillRunning())
	if reason == nil {
		op.recordAudit(audit.OutcomeError, "session closed")
		return // the session ended, and the hub ends its commands with it
	}
	op.endError(reason, auditReason)
}

// abandon ends an operation whose command did not stop in time. Its session calls
// it: the control worker after the stop grace of a cancel, and the end of the
// session, after which no answer can reach the hub.
func (op *relayOperation) abandon() {
	sent, claimed := op.claim()
	if !claimed {
		return
	}
	wasWriting := op.waitsForHub()
	if !wasWriting {
		op.session.pool.hold(op)
		op.session.pool.reportHeld(op)
	}
	auditReason := "session closed"
	var endReason *opererr.Error
	endKind := fleet.RelayEndFailed
	if limit, limited := op.slot.watch.ExpiredLimit(); limited {
		endReason = relayLimitRefusal(limit, true)
		endKind = fleet.RelayEndTruncated
		auditReason = "execution limit exceeded"
	} else if reason, stopWhy := op.stopRefusal(true); reason != nil {
		endReason = reason
		endKind = relayEndForStopCause(context.Cause(op.ctx))
		auditReason = stopWhy
	}
	if op.session.ctx.Err() != nil {
		auditReason = "session closed"
	}
	op.recordAudit(audit.OutcomeError, auditReason)
	if op.session.ctx.Err() == nil && endReason != nil {
		if op.isMonitor() {
			op.writeMonitorOrEnd(sent, endReason, endKind)
		} else {
			op.writeEnd(sent, endReason)
		}
	}
	if wasWriting && !op.hasLeft() {
		op.session.pool.hold(op)
		op.session.pool.reportHeld(op)
	}
}

// waitsForHub says that the worker writes a line, or waits for other lines to be
// written. The bound of each line or the close of the connection ends that, so the
// command does not hang.
func (op *relayOperation) waitsForHub() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.writing
}

// stoppedAnswer is resp, or the text of the stop when the stop is why the command
// failed. A command that ended on its own before it noticed the stop keeps its
// answer. err is the error of the dispatch.
func (op *relayOperation) stoppedAnswer(resp *plugin.Response, err error) *plugin.Response {
	running := op.stillRunning()
	if limit, limited := op.slot.watch.ExpiredLimit(); limited && relayFailed(resp) {
		op.setAuditResult(audit.OutcomeError, "execution limit exceeded")
		stopped := plugin.OperatorErrorResponse(relayLimitRefusal(limit, running))
		stopped.OnTransportComplete(resp.TakeTransportComplete())
		return stopped
	}
	reason, auditReason := op.stopRefusal(running)
	if reason == nil {
		return resp
	}
	if !relayFailed(resp) {
		return resp
	}
	if !running {
		if !errors.Is(err, context.Canceled) && !canceledResponseText(resp.Error) {
			return resp
		}
	}
	op.setAuditResult(audit.OutcomeError, auditReason)
	stopped := plugin.OperatorErrorResponse(reason)
	stopped.OnTransportComplete(resp.TakeTransportComplete())
	return stopped
}

func canceledResponseText(text string) bool {
	return strings.Contains(text, context.Canceled.Error()) ||
		strings.Contains(text, "the command reached its deadline or its caller left")
}

func relayFailed(resp *plugin.Response) bool {
	if resp == nil {
		return false
	}
	return resp.Error != "" || resp.Status == plugin.StatusError
}

// stopRows ends the rows of resp at the first one after the operation was
// stopped, and records it: a short list must never read as the whole one.
func (op *relayOperation) stopRows(resp *plugin.Response) *plugin.Response {
	records, generated := plugin.RecordRows(resp)
	if !generated {
		return resp
	}
	if records.Rows == nil {
		return resp
	}
	walk := records.Rows
	records.Rows = func(yield func(rpc.RowRecord) bool) {
		walk(func(row rpc.RowRecord) bool {
			if op.ctx.Err() != nil {
				return false
			}
			return yield(row)
		})
		_, limited := op.slot.watch.ExpiredLimit()
		op.cut = op.ctx.Err() != nil || limited
	}
	resp.Data = records
	return resp
}

func relayOutputTooLarge() *opererr.Error {
	return opererr.New(
		"this device stopped the answer of a command its hub sent: it reached 4 MiB",
		"the hub limits the output of one command to 4 MiB so one answer cannot exhaust it. Earlier output was kept and cut, and what the command changed stays changed",
		"narrow the command with a pipe such as | first or | limit, then send it again")
}

func relayLimitRefusal(limit plugindispatch.InvocationLimit, running bool) *opererr.Error {
	var problem textbuf.Buffer
	if limit.Plugin == "" {
		problem.Str("the command passed this device's handler limit (").Str(limit.Limit.String()).Byte(')')
	} else {
		problem.Str("the command passed the execution limit of plugin ").Str(limit.Plugin).Str(" (").Str(limit.Limit.String()).Byte(')')
	}
	if running {
		return opererr.New(
			problem.String()+", and it has not stopped",
			"it did not answer before that limit, and Ze cannot force it to return. It keeps one of the places for commands of the hub until it ends, and it may still change the device. "+relayRestartEnds,
			relayOnDevice(relayShowBlocked))
	}
	return opererr.New(
		problem.String(),
		"it ran past the execution limit declared for it. Earlier rows, if any, were kept and cut",
		"narrow the command or run it again")
}

const (
	relayAuditDetailMax = 256
	relayAuditNone      = "none"
)

func recordDeviceRelayAudit(
	rec audit.Recorder, hub string, id uint64, actor string,
	class fleet.RelayClass, profile, cmdName, outcome, reason string,
) {
	if rec == nil {
		return
	}
	classWord := "unknown"
	switch class {
	case fleet.RelayClassRead:
		classWord = "read"
	case fleet.RelayClassOperate:
		classWord = "operate"
	case fleet.RelayClassUnspecified:
	}
	if profile == "" {
		profile = relayAuditNone
	}
	if cmdName == "" {
		cmdName = "unresolved"
	}
	if outcome == "" {
		outcome = audit.OutcomeError
	}
	var opID textbuf.Buffer
	opID.Uint(id)
	var detail textbuf.Buffer
	detail.Str("class=").Str(classWord).Str(" profile=").Str(sanitizeAuditToken(profile, 64)).
		Str(" command=").Str(sanitizeAuditToken(cmdName, 96))
	if reason != "" {
		detail.Str(" reason=").Str(sanitizeAuditText(reason, 96))
	}
	_ = rec.Record(audit.Entry{
		OpID:       opID.String(),
		Actor:      sanitizeAuditText(actor, fleet.RelayActorMax),
		RemoteAddr: sanitizeAuditText(hub, fleet.RelayActorMax),
		Surface:    managedhub.RelaySurface,
		Action:     audit.ActionCommandRelay,
		Outcome:    outcome,
		Detail:     truncateUTF8Bytes(detail.String(), relayAuditDetailMax),
	})
}

func sanitizeAuditToken(s string, maxBytes int) string {
	clean := sanitizeAuditText(s, maxBytes)
	clean = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '_'
		}
		return r
	}, clean)
	if clean == "" {
		return relayAuditNone
	}
	return clean
}

func sanitizeAuditText(s string, maxBytes int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		if r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return truncateUTF8Bytes(strings.TrimSpace(s), maxBytes)
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

func relayLineTooLarge(octets int) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("this device could not send the answer of a command its hub sent: one line has ").
		Int(int64(octets)).Str(" bytes, and the hub takes at most ").Int(fleet.RelayFrameBytesMax)
	return opererr.New(
		problem.String(),
		"the hub limits each frame from a device so one answer cannot exhaust it. What the command changed stays changed",
		"narrow the command with a pipe such as | first or | limit, then send it again")
}

func relayAnswerNotBuilt(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"the command ran, but this device could not build its answer",
		"this is a defect in Ze, and what the command changed stays changed",
		relayOnDevice("show errors"))
}

// relayPanicked holds nothing of the panic's own text, which can hold data of the
// command. The crash record holds that.
func relayPanicked(p *taskguard.Panic) *opererr.Error {
	look := "show log recent | limit level err"
	if p.Report != "" {
		look = "show crashes | limit name " + p.Report
	}
	return opererr.New("the command failed inside Ze on this device",
		"a defect in Ze ended it. What it had already changed stays changed, and it may have left a lock held. "+
			"On the device, ze "+relayShowBlocked+" shows what waits for a lock, and a restart of ze clears it",
		relayOnDevice(look))
}
