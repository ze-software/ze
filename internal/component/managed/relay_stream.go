// Design: docs/architecture/fleet-config.md -- device-side monitor relay events
// Related: relay_operation.go -- relayOperation lifecycle and end claim
// Related: relay.go -- relaySession and RelayDaemon

package managed

import (
	"bytes"
	"context"
	"errors"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (op *relayOperation) isMonitor() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.monitor
}

func (op *relayOperation) isMonitorOpened() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.monitorOpened
}

func (op *relayOperation) markMonitor() {
	op.mu.Lock()
	op.monitor = true
	op.mu.Unlock()
}

func (op *relayOperation) nextOrdinal() uint64 {
	op.mu.Lock()
	op.eventOrdinal++
	ordinal := op.eventOrdinal
	op.mu.Unlock()
	return ordinal
}

func (op *relayOperation) addMonitorBytes(n int) bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.over {
		return false
	}
	if op.eventBytes+int64(n) > fleet.RelayOutputBytesMax {
		return false
	}
	op.eventBytes += int64(n)
	return true
}

func relayEndForStopCause(cause error) fleet.RelayEnd {
	if errors.Is(cause, errRelayCanceled) {
		return fleet.RelayEndCanceled
	}
	if errors.Is(cause, errRelayGrantWithdrawn) {
		return fleet.RelayEndCanceled
	}
	return fleet.RelayEndTruncated
}

func (op *relayOperation) writeMonitorOrEnd(sent relaySent, reason *opererr.Error, endKind fleet.RelayEnd) {
	op.wire.Lock()
	opened := op.isMonitorOpened()
	if !opened {
		op.writeEndLocked(sent, reason)
		op.wire.Unlock()
		return
	}
	op.wire.Unlock()
	if op.session.ctx.Err() == nil {
		op.sendTerminalEvent(endKind, reason.Error())
	}
}

func (op *relayOperation) runMonitor() {
	op.markMonitor()
	if op.ctx.Err() != nil {
		op.endStopped()
		return
	}
	grant := op.session.grant()
	profile, _ := grant.Profile()
	op.setProfile(profile)
	if refusal := grant.refusal(); refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "no relay grant")
		op.answer(plugin.OperatorErrorResponse(refusal))
		return
	}
	stream := op.session.daemon.streamDispatcher()
	disp := op.session.daemon.monitorDispatcher()
	if stream == nil {
		op.setAuditResult(audit.OutcomeDenied, "relay not ready")
		op.answer(plugin.OperatorErrorResponse(relayNotReady()))
		return
	}
	if disp == nil {
		op.setAuditResult(audit.OutcomeDenied, "relay not ready")
		op.answer(plugin.OperatorErrorResponse(relayNotReady()))
		return
	}
	admitted, refusal := AdmitRelayCommand(&RelayRequest{
		Line: op.request.Command, Class: relayClassOf(op.request.Class), Client: op.session.client, HubAddress: op.session.hub,
	}, grant, op.session.daemon.localAuthorizer(), disp)
	if refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "command refused before dispatch")
		op.answer(plugin.OperatorErrorResponse(refusal))
		return
	}
	if !plugindispatch.IsStreamingCommand(op.request.Command) {
		op.setAuditResult(audit.OutcomeDenied, "command is not a streaming monitor")
		op.answer(plugin.OperatorErrorResponse(relayNotMonitorRefusal(op.session.client, op.request.Command)))
		return
	}
	op.setCommandName(admitted.registeredName())

	if err := op.openMonitor(); err != nil {
		if errors.Is(err, errRelayNotSent) {
			op.session.reportUnsent(err)
			op.finishAudit(audit.OutcomeError, "connection lost before answer completed")
			return
		}
		if errors.Is(err, errRelayOperationOver) {
			return
		}
		if op.ended() {
			return
		}
		op.endStopped()
		return
	}

	ew := &relayEventWriter{op: op}
	streamCtx := plugindispatch.WithInvocationWatch(op.ctx, &op.slot.watch)
	handled, err := stream(streamCtx, admitted.Caller(), op.request.Command, ew)
	if err == nil {
		_ = ew.flush()
	}
	if op.stillRunning() {
		op.session.pool.hold(op)
	}
	endKind, detail, auditOutcome, auditReason := op.classifyMonitorOutcome(admitted, ew, handled, err)
	op.finishMonitor(endKind, detail, auditOutcome, auditReason)
}

func (op *relayOperation) openMonitor() error {
	op.wire.Lock()
	defer op.wire.Unlock()
	op.mu.Lock()
	if op.over {
		op.mu.Unlock()
		return errRelayOperationOver
	}
	if op.ctx.Err() != nil {
		op.mu.Unlock()
		return op.ctx.Err()
	}
	op.writing = true
	op.mu.Unlock()

	err := plugin.WriteAnswer(relayLines{op.session}, op.requestID, &plugin.Response{Status: plugin.StatusOK})

	op.mu.Lock()
	op.writing = false
	if err == nil {
		op.monitorOpened = true
	}
	op.mu.Unlock()
	return err
}

func (op *relayOperation) classifyMonitorOutcome(
	admitted *RelayCommand,
	ew *relayEventWriter,
	handled bool,
	err error,
) (endKind fleet.RelayEnd, detail, auditOutcome, auditReason string) {
	if ew.truncated {
		return fleet.RelayEndTruncated, relayOutputTooLarge().Error(), audit.OutcomeError, "output exceeded 4 MiB"
	}
	if errors.Is(err, errRelayOutputOver) {
		return fleet.RelayEndTruncated, relayOutputTooLarge().Error(), audit.OutcomeError, "output exceeded 4 MiB"
	}
	if !handled && err == nil {
		return fleet.RelayEndFailed, relayNotMonitorRefusal(op.session.client, op.request.Command).Error(),
			audit.OutcomeDenied, "command is not a streaming monitor"
	}
	cause := context.Cause(op.ctx)
	stop, stopped := errors.AsType[*relayStop](cause)
	if err == nil {
		if stopped {
			return relayEndForStopCause(cause), stop.refusal(op.stillRunning()).Error(), audit.OutcomeError, stop.auditReason()
		}
		return fleet.RelayEndCompleted, "", audit.OutcomeSuccess, ""
	}
	if refusal := admitted.limitRefusal(err); refusal != nil {
		return fleet.RelayEndFailed, refusal.Error(), audit.OutcomeDenied, "class limit refused"
	}
	if isUnauthorized(err) {
		return fleet.RelayEndFailed, err.Error(), audit.OutcomeDenied, "profile denied"
	}
	if stopped && op.isCanceledMonitorErr(err) {
		return relayEndForStopCause(cause), stop.refusal(op.stillRunning()).Error(), audit.OutcomeError, stop.auditReason()
	}
	return fleet.RelayEndFailed, err.Error(), audit.OutcomeError, "monitor failed"
}

func (op *relayOperation) isCanceledMonitorErr(err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	if canceledResponseText(err.Error()) {
		return true
	}
	return op.ctx.Err() != nil
}

func (op *relayOperation) finishMonitor(end fleet.RelayEnd, detail, auditOutcome, auditReason string) {
	_, claimed := op.claim()
	if !claimed {
		return
	}
	op.recordAudit(auditOutcome, auditReason)
	if op.session.ctx.Err() == nil {
		op.sendTerminalEvent(end, detail)
	}
}

func (op *relayOperation) sendDataEvent(ev fleet.RelayEvent) error {
	if op.ended() {
		return errRelayOperationOver
	}
	op.setWriting(true)
	_, err := op.session.mc.CallRPC(op.ctx, fleet.VerbRelayEvent, ev)
	ended := op.written()
	if err != nil {
		if ended {
			return errRelayOperationOver
		}
		if op.ended() {
			return errRelayOperationOver
		}
		return err
	}
	return nil
}

func (op *relayOperation) sendTerminalEvent(end fleet.RelayEnd, detail string) {
	ev := fleet.RelayEvent{
		ID:      op.request.ID,
		Ordinal: op.nextOrdinal(),
		End:     end,
		Detail:  truncateUTF8Bytes(detail, fleet.RelayEventDetailMax),
	}
	ctx, cancel := context.WithTimeout(op.session.ctx, op.session.pool.stopGrace)
	defer cancel()
	_, err := op.session.mc.CallRPC(ctx, fleet.VerbRelayEvent, ev)
	if err == nil {
		return
	}
	// The hub got the event and refused it, so the connection works. It does that
	// for each monitor it ended itself, such as one its operator stopped.
	if _, refused := errors.AsType[*rpc.RPCCallError](err); refused {
		return
	}
	op.session.reportUnsent(err)
}

type relayEventWriter struct {
	op         *relayOperation
	pending    [utf8.UTFMax]byte
	pendingLen int
	truncated  bool
}

func (w *relayEventWriter) Write(p []byte) (int, error) {
	if w.op.ended() {
		return 0, errRelayOperationOver
	}
	if len(p) == 0 {
		return 0, nil
	}
	var data []byte
	if w.pendingLen > 0 {
		data = make([]byte, w.pendingLen+len(p))
		copy(data, w.pending[:w.pendingLen])
		copy(data[w.pendingLen:], p)
		w.pendingLen = 0
	} else {
		data = p
	}

	complete, tail := splitTrailingPartialRune(data)
	if len(tail) > 0 {
		copy(w.pending[:], tail)
		w.pendingLen = len(tail)
	}
	if err := w.emitBytes(complete); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *relayEventWriter) flush() error {
	if w.pendingLen == 0 {
		return nil
	}
	tail := bytes.ToValidUTF8(w.pending[:w.pendingLen], []byte("\uFFFD"))
	w.pendingLen = 0
	return w.emitBytes(tail)
}

func (w *relayEventWriter) emitBytes(complete []byte) error {
	if len(complete) == 0 {
		return nil
	}
	if !utf8.Valid(complete) {
		complete = bytes.ToValidUTF8(complete, []byte("\uFFFD"))
	}
	for len(complete) > 0 {
		chunkLen := min(len(complete), fleet.RelayEventTextMax)
		if chunkLen < len(complete) {
			for chunkLen > 0 && !utf8.RuneStart(complete[chunkLen]) {
				chunkLen--
			}
			if chunkLen == 0 {
				_, size := utf8.DecodeRune(complete)
				chunkLen = max(size, 1)
			}
		}
		chunk := string(complete[:chunkLen])
		complete = complete[chunkLen:]
		if !w.op.addMonitorBytes(len(chunk)) {
			w.truncated = true
			w.op.finishMonitor(fleet.RelayEndTruncated, relayOutputTooLarge().Error(), audit.OutcomeError, "output exceeded 4 MiB")
			w.op.cancel(errRelayOutputOver)
			return errRelayOperationOver
		}
		ev := fleet.RelayEvent{
			ID:      w.op.request.ID,
			Ordinal: w.op.nextOrdinal(),
			Text:    chunk,
		}
		if err := w.op.sendDataEvent(ev); err != nil {
			return err
		}
	}
	return nil
}

func splitTrailingPartialRune(b []byte) (complete, tail []byte) {
	n := len(b)
	if n == 0 {
		return nil, nil
	}
	start := n - 1
	for start > 0 && n-start < utf8.UTFMax && (b[start]&0xC0) == 0x80 {
		start--
	}
	if utf8.FullRune(b[start:]) {
		return b, nil
	}
	return b[:start], b[start:]
}

func relayNotMonitorRefusal(client, rawLine string) *opererr.Error {
	shown, hidden := shownLine(rawLine)
	var problem textbuf.Buffer
	problem.Str("this device did not stream ").Quoted(shown).
		Str(": it is not a streaming monitor on this device")
	return opererr.New(
		problem.String(),
		"monitor fleet command streams only monitor commands, not single-answer or unknown commands",
		hidden+relayLine(client, relayWordRead, shown))
}
