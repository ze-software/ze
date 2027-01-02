// Design: docs/architecture/fleet-config.md -- hub-side monitor relay consumption, backpressure, and cancellation
// Related: managed_relay.go -- ManagedServer, admission, slot bounds, and audit helpers
// Related: managed_serve.go -- ManagedServer.handleConn, which attaches per-session event receivers

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	hubRelayEventReplyQueue = 32
	hubRelayEventAckTimeout = 5 * time.Second
)

type hubRelayMonitorKey struct {
	mc *rpc.MuxConn
	id uint64
}

type hubRelayEventReply struct {
	reqID uint64
	err   string
}

type hubPendingRelayEvent struct {
	reqID uint64
	text  string
}

type monitorWriteJob struct {
	text string
	res  chan<- error
}

var errMonitorWritePanicked = errors.New("the monitor output could not be written")

// monitorWriter owns the one goroutine that writes the events of a monitor to
// its consumer, so a consumer that takes nothing delays neither the session nor
// the release of the relay slots.
//
// Lifecycle: the owner starts run once, sends one job at a time on jobs, and
// MUST call stop before it returns to the code that lent output.
type monitorWriter struct {
	output io.Writer
	jobs   chan monitorWriteJob
	done   chan struct{}
	// panicked is the panic of a write with its stack. It is read only after
	// done is closed.
	panicked string
}

func newMonitorWriter(output io.Writer) *monitorWriter {
	return &monitorWriter{
		output: output,
		jobs:   make(chan monitorWriteJob),
		done:   make(chan struct{}),
	}
}

func (w *monitorWriter) run() {
	defer close(w.done)
	for job := range w.jobs {
		job.res <- w.write(job.text)
	}
}

func (w *monitorWriter) write(text string) (err error) {
	defer func() {
		if value := recover(); value != nil {
			w.panicked = fmt.Sprint(value) + "\n" + string(debug.Stack())
			err = errMonitorWritePanicked
		}
	}()
	_, err = io.WriteString(w.output, text)
	return err
}

// stop waits for a write that still runs, because the lender of output can close
// it as soon as the monitor returns. Nothing here can interrupt that write: its
// consumer ends it, by taking the text, by the cancellation of the stream, or by
// closing its connection. A panic of a write continues in the caller, whose
// stream boundary contains it.
func (w *monitorWriter) stop() {
	close(w.jobs)
	<-w.done
	if w.panicked != "" {
		panic(w.panicked)
	}
}

// relayTextUnreadable stands for a text of which monitorTerminalText left nothing. An
// empty text would turn the refusal it carried into a success.
const relayTextUnreadable = "the device sent a message with no readable text"

// relayDeviceText is monitorTerminalText for the message of a finite relay answer.
func relayDeviceText(text string) string {
	clean := monitorTerminalText(text)
	if clean == "" && text != "" {
		return relayTextUnreadable
	}
	return clean
}

func relayDeviceTexts(texts []string) []string {
	if len(texts) == 0 {
		return nil
	}
	clean := make([]string, 0, len(texts))
	for _, text := range texts {
		clean = append(clean, relayDeviceText(text))
	}
	return clean
}

// monitorTerminalText removes the control characters of text a device sent, all
// but newline and tab: a terminal that prints the text would obey them.
func monitorTerminalText(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t':
			return r
		case unicode.IsControl(r):
			return -1
		default: // every other character prints
			return r
		}
	}, text)
}

type hubRelayMonitor struct {
	mc      *rpc.MuxConn
	opID    uint64
	enqueue func(hubRelayEventReply) bool

	mu           sync.Mutex
	lastOrdinal  uint64
	totalBytes   int64
	pending      *hubPendingRelayEvent
	terminal     *fleet.RelayEvent
	hubTruncated bool
	ended        bool
	notify       chan struct{}
}

func newHubRelayMonitor(mc *rpc.MuxConn, opID uint64, enqueue func(hubRelayEventReply) bool) *hubRelayMonitor {
	return &hubRelayMonitor{
		mc:      mc,
		opID:    opID,
		enqueue: enqueue,
		notify:  make(chan struct{}, 1),
	}
}

func (m *hubRelayMonitor) signal() {
	select {
	case m.notify <- struct{}{}:
	default:
	}
}

func (m *hubRelayMonitor) markEnded() {
	m.mu.Lock()
	m.ended = true
	m.signal()
	m.mu.Unlock()
}

func (m *hubRelayMonitor) ackPending(reqID uint64) {
	m.mu.Lock()
	if m.pending != nil && m.pending.reqID == reqID {
		m.pending = nil
	}
	m.mu.Unlock()
	if m.enqueue != nil {
		m.enqueue(hubRelayEventReply{reqID: reqID})
	}
}

func (m *hubRelayMonitor) failPending(reqID uint64, msg string) {
	m.mu.Lock()
	if m.pending != nil && m.pending.reqID == reqID {
		m.pending = nil
	}
	m.ended = true
	m.mu.Unlock()
	if m.enqueue != nil {
		m.enqueue(hubRelayEventReply{reqID: reqID, err: msg})
	}
}

func (m *hubRelayMonitor) snapshot() (pending *hubPendingRelayEvent, terminal *fleet.RelayEvent, truncated bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending, m.terminal, m.hubTruncated
}

func (m *hubRelayMonitor) deliver(reqID uint64, ev fleet.RelayEvent, outputCap int64) *hubRelayEventReply {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ended {
		return &hubRelayEventReply{reqID: reqID, err: "relay monitor operation has already ended"}
	}
	if ev.End != fleet.RelayEndUnspecified {
		if ev.Ordinal <= m.lastOrdinal {
			return &hubRelayEventReply{reqID: reqID, err: "terminal relay event ordinal must exceed previous ordinal"}
		}
		m.lastOrdinal = ev.Ordinal
		evCopy := ev
		m.terminal = &evCopy
		m.ended = true
		m.signal()
		return &hubRelayEventReply{reqID: reqID}
	}
	if ev.Ordinal != m.lastOrdinal+1 {
		return &hubRelayEventReply{reqID: reqID, err: "out-of-order or duplicate relay event ordinal"}
	}
	if m.pending != nil {
		return &hubRelayEventReply{reqID: reqID, err: "previous relay event is still unacknowledged"}
	}
	if m.totalBytes+int64(len(ev.Text)) > outputCap {
		m.hubTruncated = true
		m.ended = true
		m.signal()
		return &hubRelayEventReply{reqID: reqID, err: "hub relay output limit exceeded"}
	}
	m.lastOrdinal = ev.Ordinal
	m.totalBytes += int64(len(ev.Text))
	m.pending = &hubPendingRelayEvent{reqID: reqID, text: ev.Text}
	m.signal()
	return nil
}

// SetRelayMonitorStallTimeout overrides the consumer stall timeout on s. Used
// by unit tests to verify stalled-consumer cancellation without waiting 10s.
func (s *ManagedServer) SetRelayMonitorStallTimeout(d time.Duration) {
	if s == nil {
		return
	}
	if s.relay == nil {
		return
	}
	s.relay.mu.Lock()
	s.relay.monitorStallTimeout = d
	s.relay.mu.Unlock()
}

func (r *managedHubRelay) monitorTimeout() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.monitorStallTimeout <= 0 {
		return HubRelayMonitorStallTimeout
	}
	return r.monitorStallTimeout
}

func (r *managedHubRelay) registerMonitor(mc *rpc.MuxConn, opID uint64) *hubRelayMonitor {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.monitors == nil {
		r.monitors = make(map[hubRelayMonitorKey]*hubRelayMonitor)
	}
	mon := newHubRelayMonitor(mc, opID, r.sessions[mc])
	r.monitors[hubRelayMonitorKey{mc: mc, id: opID}] = mon
	return mon
}

func (r *managedHubRelay) unregisterMonitor(mc *rpc.MuxConn, opID uint64) {
	r.mu.Lock()
	delete(r.monitors, hubRelayMonitorKey{mc: mc, id: opID})
	r.mu.Unlock()
}

func (r *managedHubRelay) lookupMonitor(mc *rpc.MuxConn, opID uint64) *hubRelayMonitor {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.monitors[hubRelayMonitorKey{mc: mc, id: opID}]
}

func (s *ManagedServer) attachRelayEvents(mc *rpc.MuxConn) func() {
	if s == nil {
		return func() {}
	}
	if mc == nil {
		return func() {}
	}
	if s.relay == nil {
		return func() {}
	}
	replies := make(chan hubRelayEventReply, hubRelayEventReplyQueue)
	quit := make(chan struct{})
	workerDone := make(chan struct{})

	var replyMu sync.Mutex
	var replyClosed bool
	enqueue := func(r hubRelayEventReply) bool {
		replyMu.Lock()
		defer replyMu.Unlock()
		if replyClosed {
			return false
		}
		select {
		case replies <- r:
			return true
		default:
			return false
		}
	}

	s.relay.mu.Lock()
	if s.relay.sessions == nil {
		s.relay.sessions = make(map[*rpc.MuxConn]func(hubRelayEventReply) bool)
	}
	s.relay.sessions[mc] = enqueue
	s.relay.mu.Unlock()

	go s.runRelayEventReplyWorker(mc, replies, quit, workerDone)

	unregister, err := mc.RegisterIndependentRequestHandler(fleet.VerbRelayEvent, func(req *rpc.Request) error {
		return s.handleInboundRelayEvent(mc, req, enqueue)
	})
	if err != nil {
		s.relay.mu.Lock()
		delete(s.relay.sessions, mc)
		s.relay.mu.Unlock()
		replyMu.Lock()
		replyClosed = true
		close(quit)
		replyMu.Unlock()
		<-workerDone
		return func() {}
	}

	return func() {
		unregister()
		s.relay.mu.Lock()
		delete(s.relay.sessions, mc)
		s.relay.mu.Unlock()
		replyMu.Lock()
		replyClosed = true
		close(quit)
		replyMu.Unlock()
		<-workerDone
	}
}

func (s *ManagedServer) runRelayEventReplyWorker(
	mc *rpc.MuxConn,
	replies <-chan hubRelayEventReply,
	quit <-chan struct{},
	done chan<- struct{},
) {
	defer close(done)
	baseCtx := s.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	for {
		select {
		case <-quit:
			return
		case <-mc.Done():
			return
		case reply := <-replies:
			ctx, cancel := context.WithTimeout(baseCtx, hubRelayEventAckTimeout)
			if reply.err == "" {
				_ = mc.SendOK(ctx, reply.reqID)
			} else {
				_ = mc.SendError(ctx, reply.reqID, reply.err)
			}
			cancel()
		}
	}
}

var errRelayEventReplyQueueFull = errors.New("hub relay event reply queue full")

func parseInboundRelayEvent(params []byte) (fleet.RelayEvent, string) {
	if len(params) > fleet.RelayFrameBytesMax {
		return fleet.RelayEvent{}, "relay event frame exceeded limit"
	}
	var ev fleet.RelayEvent
	if err := json.Unmarshal(params, &ev); err != nil {
		return fleet.RelayEvent{}, "unreadable relay event"
	}
	if err := ev.Validate(); err != nil {
		return fleet.RelayEvent{}, err.Error()
	}
	return ev, ""
}

func (s *ManagedServer) handleInboundRelayEvent(
	mc *rpc.MuxConn,
	req *rpc.Request,
	enqueue func(hubRelayEventReply) bool,
) error {
	ev, parseErr := parseInboundRelayEvent(req.Params)
	var reply *hubRelayEventReply
	if parseErr != "" {
		reply = &hubRelayEventReply{reqID: req.ID, err: parseErr}
	} else if mon := s.relay.lookupMonitor(mc, ev.ID); mon == nil {
		reply = &hubRelayEventReply{reqID: req.ID, err: "unknown relay monitor operation"}
	} else {
		reply = mon.deliver(req.ID, ev, s.relay.outputCap)
	}
	if reply != nil && !enqueue(*reply) {
		return errRelayEventReplyQueueFull
	}
	return nil
}

// ManagedRelayMonitor streams req on the currently serving ManagedServer into
// output. Safe for concurrent use.
func ManagedRelayMonitor(ctx context.Context, req *RelayExecuteRequest, output io.Writer) error {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	// refuse-by-default: guards ManagedRelayMonitor -- no running hub server leaves no session to relay over
	if s == nil {
		return ErrManagedNotServing
	}
	return s.RelayMonitor(ctx, req, output)
}

// RelayMonitor validates caller admission, resolves the active session,
// enforces per-device and hub-wide concurrency bounds, opens a monitor on the
// device, writes each incoming event to output before acknowledging it, enforces
// ordinal ordering, output caps, and consumer stall cancellation, and records a
// command.relay hub audit entry.
//
// It never returns while a write to output runs, so the caller can close output
// after it. A monitor that ended while its consumer takes nothing has already
// told the device and freed its relay slots, and then waits for that write as
// every other streaming handler does (monitorWriter.stop).
func (s *ManagedServer) RelayMonitor(ctx context.Context, req *RelayExecuteRequest, output io.Writer) error {
	if req == nil {
		return relayMissingRequestRefusal()
	}
	if output == nil {
		return errors.New("monitor output writer is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.relay == nil {
		return ErrManagedNotServing
	}

	opID := s.relay.nextID.Add(1)
	if refusal := s.admitHubRelayCaller(opID, req, true); refusal != nil {
		return refusal
	}

	wireClass, refusal := wireRelayClass(req.Class)
	if refusal != nil {
		s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "unknown relay class")
		return refusal
	}
	if refusal := validateRelayCommandText(req, false); refusal != nil {
		s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "invalid command line")
		return refusal
	}

	mc, sessionDone, refusal := s.resolveRelaySession(opID, req, true)
	if refusal != nil {
		return refusal
	}

	hitDevice, hitTotal, acquired := s.relay.acquire(req.Device)
	if !acquired {
		reason := "hub relay slots busy"
		if hitDevice {
			reason = "per-device relay slots busy"
		}
		s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, reason)
		return hubRelayBusyRefusal(req.Device, hitDevice, hitTotal, s.relay.maxPerDevice, s.relay.maxTotal)
	}
	writer := newMonitorWriter(output)
	go writer.run()
	defer writer.stop() // runs after the release below, so a stalled consumer holds no slot
	defer s.relay.release(req.Device)

	budget, refusal := relayExecutionBudget(ctx, req.Deadline)
	if refusal != nil {
		s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "deadline already elapsed")
		return refusal
	}

	wireReq := fleet.RelayCommandRequest{
		ID:                    opID,
		Kind:                  fleet.RelayKindMonitor,
		Class:                 wireClass,
		Actor:                 req.Actor,
		Command:               req.Command,
		RemainingMilliseconds: max(uint64(1), uint64(budget/time.Millisecond)),
	}

	return s.dispatchRelayMonitor(ctx, mc, sessionDone, req, wireReq, budget, writer.jobs)
}

func (s *ManagedServer) dispatchRelayMonitor(
	ctx context.Context,
	mc *rpc.MuxConn,
	sessionDone <-chan struct{},
	req *RelayExecuteRequest,
	wireReq fleet.RelayCommandRequest,
	budget time.Duration,
	writeJobs chan<- monitorWriteJob,
) error {
	parentCtx := s.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	mon := s.relay.registerMonitor(mc, wireReq.ID)
	defer s.relay.unregisterMonitor(mc, wireReq.ID)

	openCtx, openCancel := context.WithTimeout(parentCtx, budget+s.relay.waitGrace)
	defer openCancel()

	var endCause atomic.Uint32
	var cancelSent atomic.Bool
	done := make(chan struct{})
	watchDone := make(chan struct{})
	go s.watchRelayCancel(relayCancelWatch{
		callerCtx:   ctx,
		parentCtx:   parentCtx,
		opCancel:    openCancel,
		mc:          mc,
		sessionDone: sessionDone,
		opID:        wireReq.ID,
		endCause:    &endCause,
		cancelSent:  &cancelSent,
		done:        done,
		watchDone:   watchDone,
	})
	var stopOpenOnce sync.Once
	stopOpenWatch := func() {
		stopOpenOnce.Do(func() {
			close(done)
			<-watchDone
		})
	}
	defer stopOpenWatch()

	answer, err := mc.CallAnswer(openCtx, fleet.VerbRelayCommand, wireReq)
	if err != nil {
		stopOpenWatch()
		resp := s.handleCallAnswerError(req, wireReq.ID, err, relayEndCause(endCause.Load()), openCtx.Err() != nil, budget)
		if relayEndCause(endCause.Load()) == relayEndCallerCanceled {
			return nil
		}
		return errors.New(monitorTerminalText(resp.Error))
	}

	records, hubCut := drainRelayRecords(answer, s.relay.outputCap)
	if hubCut {
		if cancelSent.CompareAndSwap(false, true) {
			s.sendRelayCancel(mc, sessionDone, wireReq.ID)
		}
		stopOpenWatch()
		resp := s.buildRelayResponse(req, wireReq.ID, answer, records, true, relayEndCause(endCause.Load()), openCtx.Err() != nil, budget, mc, sessionDone, &cancelSent)
		return errors.New(monitorTerminalText(resp.Error))
	}
	stopOpenWatch()

	if answer.Err() != nil {
		resp := s.buildRelayResponse(req, wireReq.ID, answer, records, false, relayEndCause(endCause.Load()), openCtx.Err() != nil, budget, mc, sessionDone, &cancelSent)
		if relayEndCause(endCause.Load()) == relayEndCallerCanceled {
			return nil
		}
		return errors.New(monitorTerminalText(resp.Error))
	}
	if answer.Verdict() == rpc.VerdictError {
		resp := s.buildRelayResponse(req, wireReq.ID, answer, records, false, relayEndCause(endCause.Load()), openCtx.Err() != nil, budget, mc, sessionDone, &cancelSent)
		return errors.New(monitorTerminalText(resp.Error))
	}

	return s.consumeMonitorEvents(ctx, parentCtx, sessionDone, mc, &cancelSent, req, wireReq.ID, mon, writeJobs, budget)
}

func (s *ManagedServer) consumeMonitorEvents(
	ctx context.Context,
	parentCtx context.Context,
	sessionDone <-chan struct{},
	mc *rpc.MuxConn,
	cancelSent *atomic.Bool,
	req *RelayExecuteRequest,
	opID uint64,
	mon *hubRelayMonitor,
	writeJobs chan<- monitorWriteJob,
	budget time.Duration,
) error {
	deadlineTimer := time.NewTimer(budget)
	defer deadlineTimer.Stop()
	stallTimeout := s.relay.monitorTimeout()

	for {
		pending, terminal, truncated := mon.snapshot()
		if pending != nil {
			ended, err := s.writeMonitorChunk(ctx, parentCtx, sessionDone, mc, cancelSent, req, opID, mon, pending, writeJobs, stallTimeout, budget)
			if ended {
				return err
			}
			continue
		}
		if truncated {
			if cancelSent.CompareAndSwap(false, true) {
				s.sendRelayCancel(mc, sessionDone, opID)
			}
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "hub output cap exceeded")
			return hubOutputCapRefusal(req.Device)
		}
		if terminal != nil {
			return s.finishHubMonitorTerminal(ctx, opID, req, terminal)
		}
		select {
		case <-mon.notify:
		case <-ctx.Done():
			mon.markEnded()
			if cancelSent.CompareAndSwap(false, true) {
				s.sendRelayCancel(mc, sessionDone, opID)
			}
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, hubRelayCanceledByCaller)
			return nil
		case <-sessionDone:
			mon.markEnded()
			refusal, reason := relayInterruptionRefusal(req.Device, relayEndSessionLost, false, budget, nil)
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, reason)
			return refusal
		case <-parentCtx.Done():
			mon.markEnded()
			refusal, reason := relayInterruptionRefusal(req.Device, relayEndHubStopped, false, budget, nil)
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, reason)
			return refusal
		case <-deadlineTimer.C:
			mon.markEnded()
			if cancelSent.CompareAndSwap(false, true) {
				s.sendRelayCancel(mc, sessionDone, opID)
			}
			refusal, reason := relayInterruptionRefusal(req.Device, relayEndNone, true, budget, nil)
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, reason)
			return refusal
		}
	}
}

// writeMonitorChunk gives pending to the consumer and acknowledges it. ended says
// that the monitor is over and already in the audit, also when err is nil: a caller
// that canceled gets no error.
func (s *ManagedServer) writeMonitorChunk(
	ctx context.Context,
	parentCtx context.Context,
	sessionDone <-chan struct{},
	mc *rpc.MuxConn,
	cancelSent *atomic.Bool,
	req *RelayExecuteRequest,
	opID uint64,
	mon *hubRelayMonitor,
	pending *hubPendingRelayEvent,
	writeJobs chan<- monitorWriteJob,
	stallTimeout, budget time.Duration,
) (ended bool, err error) {
	writeRes := make(chan error, 1)
	writeJobs <- monitorWriteJob{text: monitorTerminalText(pending.text), res: writeRes}

	stallTimer := time.NewTimer(stallTimeout)
	defer stallTimer.Stop()

	select {
	case err := <-writeRes:
		if err != nil {
			mon.failPending(pending.reqID, "monitor consumer write failed")
			if cancelSent.CompareAndSwap(false, true) {
				s.sendRelayCancel(mc, sessionDone, opID)
			}
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor consumer write failed")
			return true, err
		}
		mon.ackPending(pending.reqID)
		return false, nil
	case <-stallTimer.C:
		mon.failPending(pending.reqID, "monitor consumer stalled")
		if cancelSent.CompareAndSwap(false, true) {
			s.sendRelayCancel(mc, sessionDone, opID)
		}
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor consumer stalled")
		return true, opererr.New(
			"monitor output consumer stalled on device "+configtext.QuoteCommandWord(req.Device),
			"the consumer did not accept monitor output within "+stallTimeout.String()+", so the hub canceled the monitor",
			"restart the monitor command once the consumer can accept output")
	case <-ctx.Done():
		mon.failPending(pending.reqID, "monitor canceled by caller")
		if cancelSent.CompareAndSwap(false, true) {
			s.sendRelayCancel(mc, sessionDone, opID)
		}
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, hubRelayCanceledByCaller)
		return true, nil
	case <-sessionDone:
		mon.failPending(pending.reqID, "device disconnected")
		refusal, reason := relayInterruptionRefusal(req.Device, relayEndSessionLost, false, budget, nil)
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, reason)
		return true, refusal
	case <-parentCtx.Done():
		mon.failPending(pending.reqID, "hub stopped")
		refusal, reason := relayInterruptionRefusal(req.Device, relayEndHubStopped, false, budget, nil)
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, reason)
		return true, refusal
	}
}

func (s *ManagedServer) finishHubMonitorTerminal(
	ctx context.Context,
	opID uint64,
	req *RelayExecuteRequest,
	terminal *fleet.RelayEvent,
) error {
	detail := monitorTerminalText(terminal.Detail)
	switch terminal.End {
	case fleet.RelayEndCompleted:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeSuccess, "")
		return nil
	case fleet.RelayEndCanceled:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor canceled")
		if ctx.Err() != nil {
			return nil //nolint:nilerr // caller cancellation ends the monitor stream cleanly
		}
		if detail != "" {
			return errors.New(detail)
		}
		return opererr.New(
			"the relayed monitor on "+configtext.QuoteCommandWord(req.Device)+" was canceled",
			"the device stopped streaming the monitor",
			"run the monitor command again if you still want live output")
	case fleet.RelayEndTruncated:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor truncated")
		if detail != "" {
			return errors.New(detail)
		}
		return hubOutputCapRefusal(req.Device)
	case fleet.RelayEndFailed:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor failed")
		if detail != "" {
			return errors.New(detail)
		}
		return errors.New("relayed monitor failed on device " + configtext.QuoteCommandWord(req.Device))
	case fleet.RelayEndUnspecified:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor ended")
		return errors.New("relayed monitor ended unexpectedly")
	default:
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "monitor ended")
		return errors.New("relayed monitor ended unexpectedly")
	}
}
