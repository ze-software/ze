// Design: docs/architecture/fleet-config.md -- hub-side command relay execution, admission bounds, capped answer drain, and audit
// Related: managed_serve.go -- ManagedServer, active device sessions, and disconnect lifecycle
// Related: managed_relay_state.go -- ManagedRelayState capability and grant tracking
// Related: fleet_visibility.go -- AuthorizeFleetDevice and AuthorizeFleetRelayClass

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Hub-side command relay bounds and wait budgets.
const (
	HubRelayMaxPerDevice        = 4
	HubRelayMaxTotal            = 64
	HubRelayWaitGrace           = 5 * time.Second
	HubRelayCancelTimeout       = 500 * time.Millisecond
	HubRelayMonitorStallTimeout = 10 * time.Second
	HubRelayCompletionTimeout   = 2 * time.Second

	// hubRelayHeldBytesMax bounds the memory the records of one relayed answer
	// take on the hub. hubRelayRecordOverhead is what each record costs beside
	// its bytes: the rpc.Record (two slice headers, 48 bytes), the growth of the
	// slice that keeps it, and the framing and rounding of its own buffer.
	//
	// Four times the output limit leaves room for that cost: a device that stays
	// inside its own 4 MiB of encoded output reaches this bound only when its
	// rows average less than about 20 bytes, over more than 140,000 rows.
	hubRelayHeldBytesMax   = 4 * fleet.RelayOutputBytesMax
	hubRelayRecordOverhead = 96

	hubRelayDeviceErrorSummary = "device returned error"
	hubRelayDevicesFix         = "show fleet devices"
	hubRelayCanceledByCaller   = "canceled by caller"
)

type relayEndCause uint32

const (
	relayEndNone relayEndCause = iota
	relayEndCallerCanceled
	relayEndSessionLost
	relayEndHubStopped
)

type managedHubRelay struct {
	mu                  sync.Mutex
	total               int
	perDevice           map[string]int
	monitors            map[hubRelayMonitorKey]*hubRelayMonitor
	sessions            map[*rpc.MuxConn]func(hubRelayEventReply) bool
	nextID              atomic.Uint64
	maxPerDevice        int
	maxTotal            int
	outputCap           int64
	waitGrace           time.Duration
	completionTimeout   time.Duration
	monitorStallTimeout time.Duration
}

func newManagedHubRelay() *managedHubRelay {
	return &managedHubRelay{
		perDevice:           make(map[string]int),
		monitors:            make(map[hubRelayMonitorKey]*hubRelayMonitor),
		sessions:            make(map[*rpc.MuxConn]func(hubRelayEventReply) bool),
		maxPerDevice:        HubRelayMaxPerDevice,
		maxTotal:            HubRelayMaxTotal,
		outputCap:           fleet.RelayOutputBytesMax,
		waitGrace:           HubRelayWaitGrace,
		completionTimeout:   HubRelayCompletionTimeout,
		monitorStallTimeout: HubRelayMonitorStallTimeout,
	}
}

func (r *managedHubRelay) acquire(device string) (hitPerDevice, hitHubTotal, acquired bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.perDevice[device] >= r.maxPerDevice {
		return true, false, false
	}
	if r.total >= r.maxTotal {
		return false, true, false
	}
	r.perDevice[device]++
	r.total++
	return false, false, true
}

func (r *managedHubRelay) release(device string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if count := r.perDevice[device]; count > 1 {
		r.perDevice[device] = count - 1
	} else {
		delete(r.perDevice, device)
	}
	if r.total > 0 {
		r.total--
	}
}

// RelayExecuteRequest describes a single-device finite command relay ask on a
// managed hub server. Command is forwarded verbatim to the device.
type RelayExecuteRequest struct {
	Scope       FleetDeviceScope
	Actor       string
	Surface     string
	CommandPath string
	Device      string
	Label       string
	Tool        string
	Class       FleetRelayClass
	Command     string
	Deadline    time.Duration
}

// ManagedRelayExecute runs req on the currently serving ManagedServer. Safe for
// concurrent use.
func ManagedRelayExecute(ctx context.Context, req *RelayExecuteRequest) (*plugin.Response, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	// refuse-by-default: guards ManagedRelayExecute -- no running hub server leaves no session to relay over
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.RelayExecute(ctx, req)
}

// RelayExecute validates caller admission, resolves the active session, enforces
// per-device and hub-wide concurrency bounds, forwards req to the device,
// enforces the 4 MiB hub output cap with early detach and cancellation, and
// records a command.relay hub audit entry for the attempt.
func (s *ManagedServer) RelayExecute(ctx context.Context, req *RelayExecuteRequest) (*plugin.Response, error) {
	return s.executeRelayRequest(ctx, req, relayDispatchOptions{
		kind:                 fleet.RelayKindRun,
		recordPreSendRefusal: true,
	})
}

// RelayHelp runs a help query on req.Device under FleetRelayClassRead, allowing
// an empty inner command line to list top-level commands.
func (s *ManagedServer) RelayHelp(ctx context.Context, req *RelayExecuteRequest) (*plugin.Response, error) {
	return s.executeRelayRequest(ctx, req, relayDispatchOptions{
		kind:                 fleet.RelayKindHelp,
		allowEmptyCommand:    true,
		recordPreSendRefusal: true,
	})
}

// RelayComplete sends a completion ask to req.Device with a bounded two-second
// wait. Refusals detected on the hub before sending write zero audit entries;
// requests sent to the device write one command.relay entry.
func (s *ManagedServer) RelayComplete(ctx context.Context, req *RelayExecuteRequest, monitor bool) (*plugin.Response, error) {
	timeout := HubRelayCompletionTimeout
	if s.relay != nil {
		if s.relay.completionTimeout > 0 {
			timeout = s.relay.completionTimeout
		}
	}
	return s.executeRelayRequest(ctx, req, relayDispatchOptions{
		kind:                 fleet.RelayKindComplete,
		monitorComplete:      monitor,
		allowEmptyCommand:    true,
		recordPreSendRefusal: false,
		completionTimeout:    timeout,
	})
}

// ManagedRelayHelp runs req as a help ask on the currently serving ManagedServer.
func ManagedRelayHelp(ctx context.Context, req *RelayExecuteRequest) (*plugin.Response, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	// refuse-by-default: guards ManagedRelayHelp -- no running hub server leaves no session to relay over
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.RelayHelp(ctx, req)
}

// ManagedRelayComplete runs req as a completion ask on the currently serving ManagedServer.
func ManagedRelayComplete(ctx context.Context, req *RelayExecuteRequest, monitor bool) (*plugin.Response, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	// refuse-by-default: guards ManagedRelayComplete -- no running hub server leaves no session to relay over
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.RelayComplete(ctx, req, monitor)
}

type relayDispatchOptions struct {
	kind                 fleet.RelayKind
	monitorComplete      bool
	allowEmptyCommand    bool
	recordPreSendRefusal bool
	completionTimeout    time.Duration
}

func (s *ManagedServer) executeRelayRequest(ctx context.Context, req *RelayExecuteRequest, opts relayDispatchOptions) (*plugin.Response, error) {
	if req == nil {
		return plugin.OperatorErrorResponse(relayMissingRequestRefusal()), nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.relay == nil {
		return nil, ErrManagedNotServing
	}

	opID := s.relay.nextID.Add(1)
	if refusal := s.admitHubRelayCaller(opID, req, opts.recordPreSendRefusal); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	wireClass, refusal := wireRelayClass(req.Class)
	if refusal != nil {
		if opts.recordPreSendRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "unknown relay class")
		}
		return plugin.OperatorErrorResponse(refusal), nil
	}
	if refusal := validateRelayCommandText(req, opts.allowEmptyCommand); refusal != nil {
		if opts.recordPreSendRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "invalid command line")
		}
		return plugin.OperatorErrorResponse(refusal), nil
	}

	mc, sessionDone, refusal := s.resolveRelaySession(opID, req, opts.recordPreSendRefusal)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	hitDevice, hitTotal, acquired := s.relay.acquire(req.Device)
	if !acquired {
		reason := "hub relay slots busy"
		if hitDevice {
			reason = "per-device relay slots busy"
		}
		if opts.recordPreSendRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, reason)
		}
		return plugin.OperatorErrorResponse(hubRelayBusyRefusal(req.Device, hitDevice, hitTotal, s.relay.maxPerDevice, s.relay.maxTotal)), nil
	}
	defer s.relay.release(req.Device)

	requestedDeadline := req.Deadline
	if opts.completionTimeout > 0 {
		if requestedDeadline == 0 || requestedDeadline > opts.completionTimeout {
			requestedDeadline = opts.completionTimeout
		}
	}
	budget, refusal := relayExecutionBudget(ctx, requestedDeadline)
	if refusal != nil {
		if opts.recordPreSendRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "deadline already elapsed")
		}
		return plugin.OperatorErrorResponse(refusal), nil
	}

	wireReq := fleet.RelayCommandRequest{
		ID:                    opID,
		Kind:                  opts.kind,
		Class:                 wireClass,
		Actor:                 req.Actor,
		Command:               req.Command,
		Monitor:               opts.monitorComplete,
		RemainingMilliseconds: max(uint64(1), uint64(budget/time.Millisecond)),
	}

	if opts.completionTimeout > 0 {
		return s.dispatchRelayCompletionSession(ctx, mc, sessionDone, req, wireReq, budget), nil
	}
	return s.dispatchRelaySession(ctx, mc, sessionDone, req, wireReq, budget), nil
}

func (s *ManagedServer) admitHubRelayCaller(opID uint64, req *RelayExecuteRequest, recordRefusal bool) *opererr.Error {
	if !validRelayActor(req.Actor) {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "caller identity missing or invalid")
		}
		return opererr.New(
			"relay command refused: authenticated hub caller identity is required",
			"every relayed command must carry the hub operator account for authorization and audit",
			"authenticate to the hub before running a fleet command")
	}
	if req.Surface == RelaySurface {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "nested command relay forbidden")
		}
		return nestedRelayRefusal()
	}
	if req.Actor == aaa.ReservedInternalPrefix+RelaySurface {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "nested command relay forbidden")
		}
		return nestedRelayRefusal()
	}
	if !req.Scope.AllowsDevice(req.Device) {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "device unknown or outside caller visibility")
		}
		return hubUnknownDeviceRefusal(req.Device)
	}
	if !req.Scope.AllowsRelayClass(req.Device, req.Class) {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "relay class denied by hub policy")
		}
		return hubClassDeniedRefusal(req.Device, req.Class)
	}
	return nil
}

func (s *ManagedServer) resolveRelaySession(opID uint64, req *RelayExecuteRequest, recordRefusal bool) (mc *rpc.MuxConn, sessionDone <-chan struct{}, refusal *opererr.Error) {
	s.mu.Lock()
	dev := s.visibleDeviceLocked(req.Device)
	declared := dev != nil && dev.declared
	var relayState ManagedRelayState
	if declared {
		mc = dev.conn
		sessionDone = dev.sessionDone
		relayState = dev.Relay
	}
	s.mu.Unlock()

	if !declared {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeDenied, "device not declared on hub")
		}
		return nil, nil, hubUnknownDeviceRefusal(req.Device)
	}
	if mc == nil {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "device offline")
		}
		return nil, nil, opererr.New(
			"device "+configtext.QuoteCommandWord(req.Device)+" is not connected to this hub",
			"command relay requires an active managed connection to the device",
			hubRelayDevicesFix)
	}
	if relayState.Grant == ManagedRelayUnsupported {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "device software does not support relay")
		}
		return nil, nil, hubRelayUnsupportedRefusal(req.Device)
	}
	if relayState.Grant == ManagedRelayUnknown {
		if recordRefusal {
			s.RecordRelayRefusal(opID, req, FleetAuditOutcomeError, "device relay capability unknown")
		}
		return nil, nil, opererr.New(
			"device "+configtext.QuoteCommandWord(req.Device)+" has not reported command relay capability yet",
			"the hub has not yet received the device's config-fetch or ping capability advertisement on this session",
			hubRelayDevicesFix)
	}
	return mc, sessionDone, nil
}

type relayCancelWatch struct {
	callerCtx   context.Context //nolint:containedctx // links caller cancellation to an in-flight relay request
	parentCtx   context.Context //nolint:containedctx // links hub server stop to an in-flight relay request
	opCancel    context.CancelFunc
	mc          *rpc.MuxConn
	sessionDone <-chan struct{}
	opID        uint64
	endCause    *atomic.Uint32
	cancelSent  *atomic.Bool
	done        <-chan struct{}
	watchDone   chan struct{}
}

// watchRelayCancel propagates caller cancellation, session disconnect, and server
// shutdown into opCtx and delivers one best-effort relay-cancel when the caller
// leaves early. The owner closes w.done and joins w.watchDone before returning.
func (s *ManagedServer) watchRelayCancel(w relayCancelWatch) {
	defer close(w.watchDone)
	select {
	case <-w.callerCtx.Done():
		w.endCause.CompareAndSwap(0, uint32(relayEndCallerCanceled))
		w.opCancel()
		if w.cancelSent.CompareAndSwap(false, true) {
			s.sendRelayCancel(w.mc, w.sessionDone, w.opID)
		}
	case <-w.sessionDone:
		w.endCause.CompareAndSwap(0, uint32(relayEndSessionLost))
		w.opCancel()
	case <-w.parentCtx.Done():
		w.endCause.CompareAndSwap(0, uint32(relayEndHubStopped))
		w.opCancel()
	case <-w.done:
	}
}

func (s *ManagedServer) dispatchRelaySession(
	ctx context.Context,
	mc *rpc.MuxConn,
	sessionDone <-chan struct{},
	req *RelayExecuteRequest,
	wireReq fleet.RelayCommandRequest,
	budget time.Duration,
) *plugin.Response {
	parentCtx := s.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	opCtx, opCancel := context.WithTimeout(parentCtx, budget+s.relay.waitGrace)
	defer opCancel()

	var endCause atomic.Uint32
	var cancelSent atomic.Bool
	done := make(chan struct{})
	watchDone := make(chan struct{})
	go s.watchRelayCancel(relayCancelWatch{
		callerCtx:   ctx,
		parentCtx:   parentCtx,
		opCancel:    opCancel,
		mc:          mc,
		sessionDone: sessionDone,
		opID:        wireReq.ID,
		endCause:    &endCause,
		cancelSent:  &cancelSent,
		done:        done,
		watchDone:   watchDone,
	})
	stopWatch := func() {
		close(done)
		<-watchDone
	}

	answer, err := mc.CallAnswer(opCtx, fleet.VerbRelayCommand, wireReq)
	if err != nil {
		stopWatch()
		return s.handleCallAnswerError(req, wireReq.ID, err, relayEndCause(endCause.Load()), opCtx.Err() != nil, budget)
	}

	records, hubCut := drainRelayRecords(answer, s.relay.outputCap)
	if hubCut && cancelSent.CompareAndSwap(false, true) {
		s.sendRelayCancel(mc, sessionDone, wireReq.ID)
	}
	stopWatch()

	return s.buildRelayResponse(req, wireReq.ID, answer, records, hubCut, relayEndCause(endCause.Load()), opCtx.Err() != nil, budget, mc, sessionDone, &cancelSent)
}

type relayCompletionOutcome struct {
	answer  *rpc.Answer
	records []rpc.Record
	hubCut  bool
	err     error
}

func callCompletionAndDrain(
	opCtx context.Context,
	mc *rpc.MuxConn,
	wireReq fleet.RelayCommandRequest,
	outputCap int64,
	resultCh chan<- relayCompletionOutcome,
) {
	answer, err := mc.CallAnswer(opCtx, fleet.VerbRelayCommand, wireReq)
	if err != nil {
		resultCh <- relayCompletionOutcome{err: err}
		return
	}
	records, hubCut := drainRelayRecords(answer, outputCap)
	resultCh <- relayCompletionOutcome{answer: answer, records: records, hubCut: hubCut}
}

func (s *ManagedServer) dispatchRelayCompletionSession(
	ctx context.Context,
	mc *rpc.MuxConn,
	sessionDone <-chan struct{},
	req *RelayExecuteRequest,
	wireReq fleet.RelayCommandRequest,
	budget time.Duration,
) *plugin.Response {
	parentCtx := s.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	opCtx, opCancel := context.WithTimeout(parentCtx, budget)
	defer opCancel()

	var endCause atomic.Uint32
	var cancelSent atomic.Bool
	done := make(chan struct{})
	watchDone := make(chan struct{})
	go s.watchRelayCancel(relayCancelWatch{
		callerCtx:   ctx,
		parentCtx:   parentCtx,
		opCancel:    opCancel,
		mc:          mc,
		sessionDone: sessionDone,
		opID:        wireReq.ID,
		endCause:    &endCause,
		cancelSent:  &cancelSent,
		done:        done,
		watchDone:   watchDone,
	})
	stopWatch := func() {
		close(done)
		<-watchDone
	}

	resultCh := make(chan relayCompletionOutcome, 1)
	go callCompletionAndDrain(opCtx, mc, wireReq, s.relay.outputCap, resultCh)

	select {
	case <-opCtx.Done():
		stopWatch()
		if cancelSent.CompareAndSwap(false, true) {
			go s.sendRelayCancel(mc, sessionDone, wireReq.ID) //nolint:gosec // G118: best-effort cancel must outlive expired completion opCtx
		}
		cause := relayEndCause(endCause.Load())
		if cause != relayEndNone {
			refusal, auditReason := relayInterruptionRefusal(req.Device, cause, false, budget, opCtx.Err())
			s.recordRelayAudit(wireReq.ID, req, FleetAuditOutcomeError, auditReason)
			return plugin.OperatorErrorResponse(refusal)
		}
		s.recordRelayAudit(wireReq.ID, req, FleetAuditOutcomeError, "completion timed out")
		return plugin.OperatorErrorResponse(hubCompletionTimeoutRefusal(req.Device, budget))
	case res := <-resultCh:
		stopWatch()
		if res.err != nil {
			cause := relayEndCause(endCause.Load())
			if cause == relayEndNone {
				if opCtx.Err() != nil {
					s.recordRelayAudit(wireReq.ID, req, FleetAuditOutcomeError, "completion timed out")
					return plugin.OperatorErrorResponse(hubCompletionTimeoutRefusal(req.Device, budget))
				}
			}
			return s.handleCallAnswerError(req, wireReq.ID, res.err, cause, opCtx.Err() != nil, budget)
		}
		if res.hubCut {
			if cancelSent.CompareAndSwap(false, true) {
				go s.sendRelayCancel(mc, sessionDone, wireReq.ID) //nolint:gosec // G118: best-effort cancel must outlive cut completion stream
			}
		}
		return s.buildRelayResponse(req, wireReq.ID, res.answer, res.records, res.hubCut, relayEndCause(endCause.Load()), opCtx.Err() != nil, budget, mc, sessionDone, &cancelSent)
	}
}

func (s *ManagedServer) sendRelayCancel(mc *rpc.MuxConn, sessionDone <-chan struct{}, opID uint64) {
	if mc == nil {
		return
	}
	select {
	case <-sessionDone:
		return
	case <-mc.Done():
		return
	default:
	}
	cancelCtx, cancel := context.WithTimeout(context.Background(), HubRelayCancelTimeout)
	defer cancel()
	_, _ = mc.CallRPC(cancelCtx, fleet.VerbRelayCancel, fleet.RelayCancelRequest{ID: opID})
}

// drainRelayRecords keeps the records of answer until their bytes pass outputCap
// or the memory they take passes hubRelayHeldBytesMax, and answers hubCut when
// one of them did. Every finite relay answer is read through it.
func drainRelayRecords(answer *rpc.Answer, outputCap int64) (kept []rpc.Record, hubCut bool) {
	var totalBytes, heldBytes int64
	for rec := range answer.Records {
		recBytes := int64(len(rec.Item) + len(rec.Fault))
		if totalBytes+recBytes > outputCap {
			return kept, true
		}
		heldBytes += recBytes + hubRelayRecordOverhead
		if heldBytes > hubRelayHeldBytesMax {
			return kept, true
		}
		totalBytes += recBytes
		kept = append(kept, rec)
	}
	return kept, false
}

func (s *ManagedServer) handleCallAnswerError(
	req *RelayExecuteRequest,
	opID uint64,
	err error,
	cause relayEndCause,
	opTimedOut bool,
	budget time.Duration,
) *plugin.Response {
	if rpcErr, isRPC := errors.AsType[*rpc.RPCCallError](err); isRPC {
		if strings.Contains(strings.ToLower(rpcErr.Message), "unknown method") {
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "device software does not support relay")
			return plugin.OperatorErrorResponse(hubRelayUnsupportedRefusal(req.Device))
		}
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "device refused request")
		return &plugin.Response{Status: plugin.StatusError, Error: relayDeviceText(rpcErr.Message)}
	}
	refusal, auditReason := relayInterruptionRefusal(req.Device, cause, opTimedOut, budget, err)
	s.recordRelayAudit(opID, req, FleetAuditOutcomeError, auditReason)
	return relayRefusalResponse(refusal)
}

// relayRefusalResponse answers a refusal whose cause can quote what the device sent.
func relayRefusalResponse(refusal *opererr.Error) *plugin.Response {
	resp := plugin.OperatorErrorResponse(refusal)
	resp.Error = monitorTerminalText(resp.Error)
	return resp
}

// relayAnswerMetadata answers the end of answer with the text of the device made
// safe to print, and nil for an answer that has no end.
func relayAnswerMetadata(answer *rpc.Answer) *rpc.ExecuteCommandRecordAnswer {
	meta, err := answer.RecordAnswerMetadata()
	// refuse-by-default: guards buildDocumentResponse -- nil says that the answer has no end, which its verdict already reports
	if err != nil {
		return nil
	}
	meta.Message = relayDeviceText(meta.Message)
	meta.Warnings = relayDeviceTexts(meta.Warnings)
	return meta
}

func (s *ManagedServer) buildRelayResponse(
	req *RelayExecuteRequest,
	opID uint64,
	answer *rpc.Answer,
	records []rpc.Record,
	hubCut bool,
	cause relayEndCause,
	opTimedOut bool,
	budget time.Duration,
	mc *rpc.MuxConn,
	sessionDone <-chan struct{},
	cancelSent *atomic.Bool,
) *plugin.Response {
	if hubCut {
		cutRefusal := hubOutputCapRefusal(req.Device)
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "hub output cap exceeded")
		return partialOrRefusalResponse(answer, records, cutRefusal.Error())
	}

	if readErr := answer.Err(); readErr != nil {
		if cause == relayEndCallerCanceled && cancelSent.CompareAndSwap(false, true) {
			s.sendRelayCancel(mc, sessionDone, opID)
		}
		refusal, auditReason := relayInterruptionRefusal(req.Device, cause, opTimedOut, budget, readErr)
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, auditReason)
		return partialOrRefusalResponse(answer, records, refusal.Error())
	}

	if answer.Type == rpc.AnswerTypeDocument {
		return s.buildDocumentResponse(req, opID, answer, records)
	}
	return s.buildStreamedResponse(req, opID, answer, records)
}

// relayVerdictFault answers why an answer with verdict is not a complete one, in
// the words of the audit, and "" for a complete answer.
func relayVerdictFault(verdict string) string {
	switch verdict {
	case rpc.VerdictDone, rpc.VerdictWarning:
		return ""
	case rpc.VerdictPartial, rpc.VerdictError:
		return hubRelayDeviceErrorSummary
	case rpc.VerdictAborted:
		return "device stopped the answer before its end"
	case rpc.VerdictTruncated:
		return "answer ended before it was complete"
	default: // a verdict this build does not know is never a success
		return "answer ended with an unknown outcome"
	}
}

// recordRelayVerdict audits an answer that arrived: a success only when it is
// complete.
func (s *ManagedServer) recordRelayVerdict(opID uint64, req *RelayExecuteRequest, verdict string) {
	if fault := relayVerdictFault(verdict); fault != "" {
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, fault)
		return
	}
	s.recordRelayAudit(opID, req, FleetAuditOutcomeSuccess, "")
}

func (s *ManagedServer) buildDocumentResponse(req *RelayExecuteRequest, opID uint64, answer *rpc.Answer, records []rpc.Record) *plugin.Response {
	verdict := answer.Verdict()
	msg := relayDeviceText(answer.Message())
	warnings := relayDeviceTexts(answer.Warnings())
	meta := relayAnswerMetadata(answer)

	if len(records) == 0 {
		if verdict == rpc.VerdictError {
			return s.emptyDocumentError(opID, req, msg, warnings, verdict)
		}
		if verdict == rpc.VerdictTruncated {
			return s.emptyDocumentError(opID, req, msg, warnings, verdict)
		}
		if verdict == rpc.VerdictAborted {
			return s.emptyDocumentError(opID, req, msg, warnings, verdict)
		}
		s.recordRelayVerdict(opID, req, verdict)
		resp := &plugin.Response{Status: verdict, Warnings: warnings}
		if meta != nil && meta.Count == 0 && meta.Faults == 0 {
			meta.DocumentAbsent = true
			_ = resp.CompleteRecordAnswer(meta)
		}
		return resp
	}

	if len(records) == 1 && len(records[0].Item) > 0 && len(records[0].Fault) == 0 {
		if !json.Valid(records[0].Item) {
			s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "device returned invalid json")
			return plugin.OperatorErrorResponse(opererr.New(
				"the answer from device "+configtext.QuoteCommandWord(req.Device)+" is not valid JSON",
				"the hub discarded an unreadable payload from the device",
				hubRelayDevicesFix))
		}
		resp := &plugin.Response{Status: verdict, Data: plugin.RawJSON(records[0].Item), Error: msg, Warnings: warnings}
		s.recordRelayVerdict(opID, req, verdict)
		if meta != nil {
			meta.DocumentAbsent = false
			if err := resp.CompleteRecordAnswer(meta); err != nil && verdict == rpc.VerdictError && resp.Error == "" {
				resp.Error = rpc.AnswerFailureUnstated
			}
		}
		return resp
	}

	collapsed, err := rpc.CollapseRecords("", nil, slices.Values(records))
	if err != nil {
		s.recordRelayAudit(opID, req, FleetAuditOutcomeError, "device returned unreadable records")
		return relayRefusalResponse(opererr.Wrap(err,
			"cannot decode the answer from device "+configtext.QuoteCommandWord(req.Device),
			"the device returned record fragments the hub could not assemble",
			hubRelayDevicesFix))
	}
	s.recordRelayVerdict(opID, req, verdict)
	resp := &plugin.Response{Status: verdict, Data: plugin.RawJSON(collapsed), Error: msg, Warnings: warnings}
	if meta != nil {
		meta.DocumentAbsent = len(collapsed) == 0
		_ = resp.CompleteRecordAnswer(meta)
	}
	return resp
}

func (s *ManagedServer) buildStreamedResponse(req *RelayExecuteRequest, opID uint64, answer *rpc.Answer, records []rpc.Record) *plugin.Response {
	verdict := answer.Verdict()
	s.recordRelayVerdict(opID, req, verdict)
	meta := relayAnswerMetadata(answer)
	scalars := answer.EnvelopeScalars()
	hasWarning := verdict == rpc.VerdictWarning
	if meta != nil {
		hasWarning = meta.Warning
	}
	resp := &plugin.Response{Status: plugin.StatusDone}
	resp.Data = plugin.Records{
		Key:     answer.Key,
		Fields:  answer.Fields,
		Scalars: func() []rpc.EnvelopeScalar { return scalars },
		Stopped: func() bool { return answer.Message() != "" },
		Rows: func(yield func(rpc.RowRecord) bool) {
			var row rpc.RawRow
			var count, faults uint64
			for i := range records {
				if len(records[i].Fault) > 0 {
					faults++
					row = rpc.RawRow(records[i].Fault)
					if !yield(rpc.RowRecord{Fault: &row}) {
						return
					}
					continue
				}
				if len(records[i].Item) > 0 {
					count++
					row = rpc.RawRow(records[i].Item)
					if !yield(rpc.RowRecord{Item: &row}) {
						return
					}
				}
			}
			finalMeta := meta
			if finalMeta == nil {
				finalMeta = &rpc.ExecuteCommandRecordAnswer{Count: count, Faults: faults, Message: relayDeviceText(answer.Message()), Warning: hasWarning, Warnings: relayDeviceTexts(answer.Warnings())}
			}
			_ = resp.CompleteRecordAnswer(finalMeta)
		},
	}
	return resp
}

type relayFaultPayload struct {
	Error string `json:"error"`
}

func (s *ManagedServer) emptyDocumentError(opID uint64, req *RelayExecuteRequest, msg string, warnings []string, verdict string) *plugin.Response {
	if msg == "" {
		msg = rpc.AnswerFailureUnstated
	}
	s.recordRelayVerdict(opID, req, verdict)
	return &plugin.Response{Status: plugin.StatusError, Error: msg, Warnings: warnings}
}

func documentOrPlainRefusal(records []rpc.Record, message string) *plugin.Response {
	if len(records) == 1 && len(records[0].Item) > 0 && json.Valid(records[0].Item) {
		faultJSON, _ := json.Marshal(relayFaultPayload{Error: message})
		rows := []rpc.Record{{Item: records[0].Item}, {Fault: faultJSON}}
		progress, err := rpc.CollapseRecords("", nil, slices.Values(rows))
		if err == nil {
			resp := &plugin.Response{Status: plugin.StatusError, Data: plugin.RawJSON(progress), Error: message}
			_ = resp.CompleteRecordAnswer(&rpc.ExecuteCommandRecordAnswer{Count: 1, Faults: 1, Message: message})
			return resp
		}
	}
	return &plugin.Response{Status: plugin.StatusError, Error: message}
}

func partialOrRefusalResponse(answer *rpc.Answer, records []rpc.Record, message string) *plugin.Response {
	message = monitorTerminalText(message) // The cause of a broken read can quote the device.
	if len(records) == 0 {
		return &plugin.Response{Status: plugin.StatusError, Error: message}
	}
	if answer == nil {
		return documentOrPlainRefusal(records, message)
	}
	if answer.Type == rpc.AnswerTypeDocument {
		return documentOrPlainRefusal(records, message)
	}

	faultJSON, _ := json.Marshal(relayFaultPayload{Error: message})
	withFault := append(slices.Clone(records), rpc.Record{Fault: faultJSON})
	scalars := answer.EnvelopeScalars()
	resp := &plugin.Response{Status: plugin.StatusDone}
	resp.Data = plugin.Records{
		Key:     answer.Key,
		Fields:  answer.Fields,
		Scalars: func() []rpc.EnvelopeScalar { return scalars },
		Stopped: func() bool { return true },
		Rows: func(yield func(rpc.RowRecord) bool) {
			var row rpc.RawRow
			var count, faults uint64
			for i := range withFault {
				if len(withFault[i].Fault) > 0 {
					faults++
					row = rpc.RawRow(withFault[i].Fault)
					if !yield(rpc.RowRecord{Fault: &row}) {
						return
					}
					continue
				}
				if len(withFault[i].Item) > 0 {
					count++
					row = rpc.RawRow(withFault[i].Item)
					if !yield(rpc.RowRecord{Item: &row}) {
						return
					}
				}
			}
			_ = resp.CompleteRecordAnswer(&rpc.ExecuteCommandRecordAnswer{Count: count, Faults: faults, Message: message})
		},
	}
	return resp
}

func (s *ManagedServer) recordRelayAudit(opID uint64, req *RelayExecuteRequest, outcome, reason string) {
	if s == nil {
		return
	}
	s.recordAudit(buildRelayAuditEntry(opID, req, outcome, reason))
}

func buildRelayAuditEntry(opID uint64, req *RelayExecuteRequest, outcome, reason string) FleetAuditEntry {
	device := ""
	if fleet.ValidDeviceKeyName(req.Device) {
		device = req.Device
	}
	actor := boundedAuditLabel(req.Actor)
	if actor == "" {
		actor = hubRelayUnknownLabel
	}
	surface := boundedAuditLabel(req.Surface)
	if surface == "" {
		surface = "cli"
	}
	var idBuf textbuf.Buffer
	idBuf.Uint(opID)
	meta := map[string]string{
		"op-id": idBuf.String(),
	}
	if req.CommandPath != "" {
		meta["command"] = boundedAuditLabel(req.CommandPath)
	}
	if req.Class != "" {
		meta["class"] = boundedAuditLabel(string(req.Class))
	}
	if req.Label != "" {
		meta["label"] = boundedAuditLabel(req.Label)
	}
	if req.Tool != "" {
		meta["tool"] = boundedAuditLabel(req.Tool)
	}
	return FleetAuditEntry{
		Type:     FleetAuditCommandRelay,
		Device:   device,
		Actor:    actor,
		Surface:  surface,
		Outcome:  outcome,
		Summary:  boundedRelaySummary(reason),
		Metadata: meta,
	}
}

const hubRelayAuditLabelMax = 128

func boundedAuditLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		if r == 0x7f {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return boundUTF8(strings.TrimSpace(s), hubRelayAuditLabelMax)
}

func boundedRelaySummary(s string) string {
	return boundUTF8(strings.TrimSpace(strings.ToValidUTF8(s, "")), FleetAuditSummaryMax)
}

func boundUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

func validRelayActor(actor string) bool {
	if actor == "" {
		return false
	}
	if len(actor) > fleet.RelayActorMax {
		return false
	}
	if !utf8.ValidString(actor) {
		return false
	}
	for _, r := range actor {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func nestedRelayRefusal() *opererr.Error {
	return opererr.New(
		"this device cannot relay a command that arrived from another hub relay",
		"a command goes from a hub to its own devices and no further, so each device grants only its own hub",
		"run the command directly on the target hub")
}

func wireRelayClass(class FleetRelayClass) (fleet.RelayClass, *opererr.Error) {
	switch class {
	case FleetRelayClassRead:
		return fleet.RelayClassRead, nil
	case FleetRelayClassOperate:
		return fleet.RelayClassOperate, nil
	case FleetRelayClassConsole:
	default:
	}
	return fleet.RelayClassUnspecified, opererr.New(
		"unknown relay execution class "+configtext.QuoteCommandWord(string(class)),
		"a relayed command must run under either the read or operate class",
		"use request fleet command device <name> run \"...\" or operate \"...\"")
}

func validateRelayCommandText(req *RelayExecuteRequest, allowEmpty bool) *opererr.Error {
	if !allowEmpty {
		if strings.TrimSpace(req.Command) == "" {
			return opererr.New(
				"relayed command is empty",
				"specify a command line inside the quotes to run on the device",
				"request fleet command device "+configtext.QuoteCommandWord(req.Device)+" run \"show fleet\"")
		}
	}
	if len(req.Command) > fleet.RelayCommandBytesMax {
		var problem textbuf.Buffer
		problem.Str("relayed command exceeds ").Int(fleet.RelayCommandBytesMax).Str(" bytes")
		return opererr.New(
			problem.String(),
			"the relay bounds each command line so every request stays within one managed frame",
			"shorten the command line and run it again")
	}
	if !utf8.ValidString(req.Command) {
		return opererr.New(
			"relayed command is not valid UTF-8",
			"every relayed command line must be valid UTF-8 text",
			"remove invalid bytes from the command and run it again")
	}
	return nil
}

func relayExecutionBudget(ctx context.Context, requested time.Duration) (time.Duration, *opererr.Error) {
	budget := fleet.RelayDurationMax
	if requested > 0 && requested < budget {
		budget = requested
	}
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		rem := time.Until(deadline)
		if rem <= 0 {
			return 0, opererr.New(
				"the relayed command deadline has already passed",
				"no time remained before the command could be sent to the device",
				"run the command again")
		}
		if rem < budget {
			budget = rem
		}
	}
	return budget, nil
}

func hubUnknownDeviceRefusal(device string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("request fleet command device ").Str(configtext.QuoteCommandWord(device)).Str(": unknown device")
	return opererr.New(
		problem.String(),
		"the hub has no declaration for this device, or your account is not permitted to see it",
		hubRelayDevicesFix)
}

func hubClassDeniedRefusal(device string, class FleetRelayClass) *opererr.Error {
	action := "run"
	switch class {
	case FleetRelayClassOperate:
		action = "operate"
	case FleetRelayClassConsole:
		action = "console"
	case FleetRelayClassRead:
	}
	quoted := configtext.QuoteCommandWord(device)
	return opererr.New(
		"permission denied: "+string(class)+" relay class is not permitted on "+quoted,
		"this account's hub authorization policy does not allow the state-changing projection for that relay class",
		"allow \"request fleet command device "+quoted+" "+action+"\" in the edit section of the hub profile")
}

func hubRelayUnsupportedRefusal(device string) *opererr.Error {
	quoted := configtext.QuoteCommandWord(device)
	return opererr.New(
		"device "+quoted+" does not support command relay",
		"this device runs Ze software without command relay capability, so configuration delivery works but relayed commands cannot run",
		"upgrade Ze on device "+quoted)
}

func hubRelayBusyRefusal(device string, hitDevice, hitHub bool, maxDevice, maxHub int) *opererr.Error {
	if hitDevice {
		var problem textbuf.Buffer
		problem.Str("hub relay busy: device ").Str(configtext.QuoteCommandWord(device)).
			Str(" already has ").Int(int64(maxDevice)).Str(" relayed commands in flight")
		return opererr.New(
			problem.String(),
			"the hub limits concurrent relayed commands per device to bound memory and session load",
			"wait for an in-flight command on that device to finish, then try again")
	}
	if hitHub {
		var problem textbuf.Buffer
		problem.Str("hub relay busy: ").Int(int64(maxHub)).Str(" relayed commands are already running on this hub")
		return opererr.New(
			problem.String(),
			"the hub limits total concurrent relayed commands across the fleet to bound buffer memory",
			"wait for an in-flight fleet command to finish, then try again")
	}
	return opererr.New("hub relay busy", "no relay slot is available", "try again shortly")
}

func hubOutputCapRefusal(device string) *opererr.Error {
	return opererr.New(
		"this hub stopped the answer from "+configtext.QuoteCommandWord(device)+": it exceeded 4 MiB, or it has too many rows",
		"the hub takes at most 4 MiB of output for each relayed command, and 16 MiB of memory for its rows, whatever the device sends. Earlier output was kept and cut",
		"narrow the command with a pipe such as | first or | limit, then send it again")
}

func relayInterruptionRefusal(device string, cause relayEndCause, opTimedOut bool, budget time.Duration, err error) (*opererr.Error, string) {
	quoted := configtext.QuoteCommandWord(device)
	switch cause {
	case relayEndCallerCanceled:
		return opererr.New(
			"the relayed command on "+quoted+" was canceled",
			"the caller ended its wait, so the hub asked the device to stop the command",
			"run the command again if you still need its answer"), hubRelayCanceledByCaller
	case relayEndSessionLost:
		return opererr.New(
			"device "+quoted+" disconnected before the command answer completed",
			"the managed session ended while the relayed command was running",
			hubRelayDevicesFix), "connection lost during command"
	case relayEndHubStopped:
		return opererr.New(
			"this hub stopped before the command on "+quoted+" completed",
			"the managed hub server shut down while the command was running",
			"try again once the hub has started"), "hub stopped during command"
	case relayEndNone:
	}
	if opTimedOut {
		return opererr.New(
			"the relayed command on "+quoted+" passed its time limit of "+budget.String(),
			"the device did not finish answering within the deadline",
			"narrow the command and run it again"), "time limit exceeded"
	}
	return opererr.Wrap(err,
		"the hub lost the answer from device "+quoted,
		"the session ended or delivered an incomplete answer before its terminator",
		hubRelayDevicesFix), "relay transport error"
}

func relayMissingRequestRefusal() *opererr.Error {
	return opererr.New(
		"relay command refused: empty request",
		"no target device or command was given to the hub relay",
		"request fleet command device <name> run \"show fleet\"")
}

func hubCompletionTimeoutRefusal(device string, budget time.Duration) *opererr.Error {
	quoted := configtext.QuoteCommandWord(device)
	return opererr.New(
		"device "+quoted+" did not answer completion within "+budget.String(),
		"the hub limits relay completion requests so interactive CLI editing does not stall on a slow or silent device",
		"request fleet command device "+quoted+" help")
}

// IsReservedRelayDeviceName reports whether name collides with a child verb
// under `request fleet command device <name>` in any letter case.
func IsReservedRelayDeviceName(name string) bool {
	switch strings.ToLower(name) {
	case "run", "operate", "help":
		return true
	default:
		return false
	}
}

func splitRelayLabel(pair string) (key, value string, valid bool) {
	key, value, _ = strings.Cut(pair, "=")
	if key == "" {
		return "", "", false
	}
	if value == "" {
		return "", "", false
	}
	return key, value, true
}

func (s *ManagedServer) authorizedReadableRelayDeviceLocked(name string, scope FleetDeviceScope) *managedDevice {
	// refuse-by-default: guards CompleteRelayDevices -- undeclared or hidden device is excluded
	dev := s.visibleDeviceLocked(name)
	// refuse-by-default: guards CompleteRelayDevices -- nil device leaves nothing to inspect
	if dev == nil {
		return nil
	}
	// refuse-by-default: guards CompleteRelayDevices -- undeclared device cannot be a target
	if !dev.declared {
		return nil
	}
	// refuse-by-default: guards CompleteRelayDevices -- caller visibility excludes device
	if !scope.AllowsDevice(name) {
		return nil
	}
	return dev
}

// CompleteRelayDevices returns the sorted declared device names visible to scope
// and permitted for class, excluding reserved action words. It queries no devices.
func (s *ManagedServer) CompleteRelayDevices(scope FleetDeviceScope, class FleetRelayClass) ([]string, error) {
	if s == nil {
		return nil, ErrManagedNotServing
	}
	s.mu.Lock()
	names := make([]string, 0, len(s.devices))
	for name := range s.devices {
		if IsReservedRelayDeviceName(name) {
			continue
		}
		if s.authorizedReadableRelayDeviceLocked(name, scope) == nil {
			continue
		}
		if !scope.AllowsRelayClass(name, class) {
			continue
		}
		names = append(names, name)
	}
	s.mu.Unlock()
	slices.Sort(names)
	return names, nil
}

// ManagedCompleteRelayDevices completes device names against the currently serving hub.
func ManagedCompleteRelayDevices(scope FleetDeviceScope, class FleetRelayClass) ([]string, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.CompleteRelayDevices(scope, class)
}

// CompleteRelayLabels returns the sorted distinct key=value labels present on
// declared visible devices permitted for the read relay class. It queries no devices.
func (s *ManagedServer) CompleteRelayLabels(scope FleetDeviceScope) ([]string, error) {
	if s == nil {
		return nil, ErrManagedNotServing
	}
	seen := make(map[string]struct{})
	s.mu.Lock()
	for name := range s.devices {
		dev := s.authorizedReadableRelayDeviceLocked(name, scope)
		if dev == nil {
			continue
		}
		if !scope.AllowsRelayClass(name, FleetRelayClassRead) {
			continue
		}
		for k, v := range dev.labels {
			if k == "" {
				continue
			}
			if v == "" {
				continue
			}
			seen[k+"="+v] = struct{}{}
		}
	}
	s.mu.Unlock()
	out := make([]string, 0, len(seen))
	for pair := range seen {
		out = append(out, pair)
	}
	slices.Sort(out)
	return out, nil
}

// ManagedCompleteRelayLabels completes label selectors against the currently serving hub.
func ManagedCompleteRelayLabels(scope FleetDeviceScope) ([]string, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.CompleteRelayLabels(scope)
}

func (s *ManagedServer) matchingLabelDevicesLocked(scope FleetDeviceScope, key, val string, connectedGrantOnly bool) []string {
	var targets []string
	for name := range s.devices {
		dev := s.authorizedReadableRelayDeviceLocked(name, scope)
		if dev == nil {
			continue
		}
		if dev.labels[key] != val {
			continue
		}
		if !scope.AllowsRelayClass(name, FleetRelayClassRead) {
			continue
		}
		if connectedGrantOnly {
			if dev.conn == nil {
				continue
			}
			if dev.Relay.Grant != ManagedRelayGranted {
				continue
			}
		}
		targets = append(targets, name)
	}
	slices.Sort(targets)
	return targets
}

// SelectRelayDeviceForLabel picks the first connected relay-granting device in
// name order matching label among devices the caller may read.
func (s *ManagedServer) SelectRelayDeviceForLabel(scope FleetDeviceScope, label string) (string, *opererr.Error) {
	if s == nil {
		return "", opererr.New(
			"this daemon runs no managed hub server",
			"no hub server block declares a client on this daemon, or the managed server has not started",
			"ze doctor")
	}
	key, val, valid := splitRelayLabel(label)
	if !valid {
		return "", opererr.New(
			"invalid fleet label "+configtext.QuoteCommandWord(label),
			"each managed device label has a key and a value separated by '='",
			"request fleet command label site=lon run \"show fleet\"")
	}
	s.mu.Lock()
	candidates := s.matchingLabelDevicesLocked(scope, key, val, true)
	s.mu.Unlock()
	if len(candidates) == 0 {
		return "", opererr.New(
			"no connected relay-capable device matches label "+configtext.QuoteCommandWord(label),
			"completing a label command needs a visible declared device carrying that label that is connected, grants command relay, and permits the read class",
			"show fleet devices | limit label "+configtext.QuoteCommandWord(label))
	}
	return candidates[0], nil
}

// ManagedSelectRelayDeviceForLabel picks the label completion device on the currently serving hub.
func ManagedSelectRelayDeviceForLabel(scope FleetDeviceScope, label string) (string, *opererr.Error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return "", opererr.New(
			"this daemon runs no managed hub server",
			"no hub server block declares a client on this daemon, or the managed server has not started",
			"ze doctor")
	}
	return s.SelectRelayDeviceForLabel(scope, label)
}

// ResolveRelayLabelDevices returns sorted visible declared devices carrying
// label that scope allows for the read relay class.
func (s *ManagedServer) ResolveRelayLabelDevices(scope FleetDeviceScope, label string) ([]string, *opererr.Error) {
	if s == nil {
		return nil, opererr.New(
			"this daemon runs no managed hub server",
			"no hub server block declares a client on this daemon, or the managed server has not started",
			"ze doctor")
	}
	key, val, valid := splitRelayLabel(label)
	if !valid {
		return nil, opererr.New(
			"invalid fleet label "+configtext.QuoteCommandWord(label),
			"each managed device label has a key and a value separated by '='",
			"request fleet command label site=lon run \"show fleet\"")
	}
	s.mu.Lock()
	targets := s.matchingLabelDevicesLocked(scope, key, val, false)
	s.mu.Unlock()
	if len(targets) == 0 {
		return nil, opererr.New(
			"no authorized device matches label "+configtext.QuoteCommandWord(label),
			"the hub has no visible declared device carrying that label that your account may run read commands on",
			"show fleet devices | limit label "+configtext.QuoteCommandWord(label))
	}
	return targets, nil
}

// ManagedResolveRelayLabelDevices resolves group-read targets on the currently serving hub.
func ManagedResolveRelayLabelDevices(scope FleetDeviceScope, label string) ([]string, *opererr.Error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return nil, opererr.New(
			"this daemon runs no managed hub server",
			"no hub server block declares a client on this daemon, or the managed server has not started",
			"ze doctor")
	}
	return s.ResolveRelayLabelDevices(scope, label)
}
