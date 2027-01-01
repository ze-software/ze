// Design: docs/architecture/fleet-config.md -- how a device runs a command of its hub
// Related: relay_pool.go -- RelayPool, the slots the commands of every session share
// Related: relay_operation.go -- relayOperation, one command from its admission to its end
// Related: relay_command.go -- AdmitRelayCommand, which judges each command before it is dispatched
// Related: client.go -- runConnection, which starts and stops the relay of each session

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayReplyQueue is how many refusals and answers to a cancel wait to be written
// in one session. A hub that sends more than that while it reads no answer loses
// its connection.
const relayReplyQueue = 16

// errRelayRepliesFull closes the connection of a hub that overran
// relayReplyQueue.
var errRelayRepliesFull = errors.New(
	"the hub sent more commands and cancels than this device can answer, and read none of the answers")

// errRelayNotSent marks an answer the connection did not take, as opposed to one
// that could not be built.
var errRelayNotSent = errors.New("the connection to the hub did not take the answer")

// RelayDaemon is what the daemon lends its hub client to run a command of the
// hub. A field that is nil, or that answers nil, makes the device refuse every
// command: nothing runs without the check that needs it. Each function MUST be
// safe for concurrent use.
type RelayDaemon struct {
	// Dispatcher answers the daemon's dispatcher, and nil until there is one. It
	// MUST be the one Dispatch runs a line on, because it says what a line is
	// before the line runs (AdmitRelayCommand).
	Dispatcher func() *plugindispatch.Dispatcher
	// Dispatch runs one line for one caller.
	Dispatch plugin.CommandDispatcher
	// Stream runs one streaming command for one caller and writes its output.
	Stream plugin.CommandStreamDispatcher
	// Complete answers live and static completion candidates for an inner line.
	Complete func(ctx context.Context, caller plugin.CallerIdentity, line string, monitorOnly bool) ([]plugindispatch.Completion, error)
	// Help answers the device's own command or prefix help for an inner line.
	Help func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error)
	// LocalAuthorizer answers the authorizer of the device's own users, which
	// asks no RADIUS or TACACS+ server. It MUST answer nil until the daemon
	// accepted its local users and profiles (AdmitRelayCommand).
	LocalAuthorizer func() aaa.Authorizer
	// Audit answers the daemon's audit recorder for command.relay entries, or
	// nil when audit recording is not wired.
	Audit func() audit.Recorder
}

func (d *RelayDaemon) auditRecorder() audit.Recorder {
	if d.Audit == nil {
		return nil
	}
	return d.Audit()
}

// dispatcher answers the dispatcher that judges a line, or nil when the daemon
// cannot run one yet.
func (d *RelayDaemon) dispatcher() *plugindispatch.Dispatcher {
	if d.Dispatch == nil {
		return nil
	}
	if d.Dispatcher == nil {
		return nil
	}
	return d.Dispatcher()
}

func (d *RelayDaemon) streamDispatcher() plugin.CommandStreamDispatcher {
	if d == nil {
		return nil
	}
	return d.Stream
}

func (d *RelayDaemon) monitorDispatcher() *plugindispatch.Dispatcher {
	if d == nil {
		return nil
	}
	if d.Stream == nil {
		return nil
	}
	if d.Dispatcher == nil {
		return nil
	}
	return d.Dispatcher()
}

// localAuthorizer answers the authorizer a grant is bound on, or nil when the
// daemon has none yet.
func (d *RelayDaemon) localAuthorizer() aaa.Authorizer {
	if d.LocalAuthorizer == nil {
		return nil
	}
	return d.LocalAuthorizer()
}

// relaySession runs the commands the hub sends on one connection.
//
// The reader of the connection admits each command (admit): it checks the
// message, takes a slot of the daemon's pool, and never waits. A worker of the
// pool then judges the command by the live grant, runs it and writes its answer
// (relayOperation.run). The reader also stops a command the hub cancels
// (admitCancel). It may not write, so the session's own worker (control) answers
// what the reader refused and each cancel, and ends a command that did not stop.
//
// startRelaySession starts it, and stop ends it.
type relaySession struct {
	mc     *rpc.MuxConn
	daemon RelayDaemon
	pool   *RelayPool
	grant  func() RelayGrant
	// client and hub are the name of this device on its hub and the address of
	// the hub. They are copies, because the notification loop writes the client
	// configuration (adoptEndpoint) while a command runs.
	client string
	hub    string

	// ctx ends every command and every write of the session.
	ctx    context.Context //nolint:containedctx // the admission handlers and io.Writer take no context
	cancel context.CancelFunc
	// lineBound is how long the hub may take to accept one line. A write holds the
	// connection for the configuration and the ping too.
	lineBound time.Duration
	// line is held for the write of one line, and lineBound starts once it is
	// taken (send). The workers of the pool and control all write, and a line that
	// waits for the others must not spend its own time on that. It is taken after
	// relayOperation.wire, and nothing that holds it takes a lock of the relay.
	line sync.Mutex
	// unregister ends the admission of each verb. Only startRelaySession and stop
	// use it.
	unregister []func()

	replies  chan relayReply
	stopping chan *relayOperation
	done     chan struct{} // closed when control returned

	mu sync.Mutex
	// running holds each command that was admitted and whose worker is not done
	// with it, by the identifier the hub gave it. The pool bounds it to
	// relaySlots.
	running map[uint64]*relayOperation
	// drained is closed once running is empty. It is nil until stop waits for that.
	drained chan struct{}
}

// relayReply is what the reader leaves to the control worker: a refusal of a
// relay-command, or the answer to a relay-cancel.
type relayReply struct {
	requestID uint64
	// refusal is the answer to a command that was not admitted, and nil for a
	// cancel.
	refusal *opererr.Error
	// unreadable is why a cancel cannot be read, and nil for one that is answered
	// ok.
	unreadable error
	// stopped is the command this cancel ended, or nil when there was none to end.
	stopped *relayOperation
	// due is when stopped is ended for the hub if it did not stop.
	due time.Time
	// audit records an admission refusal when this reply is written.
	audit *relayAdmissionAudit
}

type relayAdmissionAudit struct {
	id      uint64
	actor   string
	class   fleet.RelayClass
	outcome string
	reason  string
}

// startRelaySession serves relay-command and relay-cancel on mc for a client that
// states a grant, and answers the function that ends it. hub is the address of the
// hub.
//
// It MUST be called before the first fetch, because that fetch tells the hub
// that this device takes commands.
func startRelaySession(ctx context.Context, mc *rpc.MuxConn, cfg *ClientConfig, hub string) (stop func(), err error) {
	if cfg.RelayGrant == nil {
		return func() {}, nil
	}
	s := &relaySession{
		mc: mc, daemon: cfg.Relay, pool: cfg.RelayPool, grant: cfg.RelayGrant,
		client: cfg.Name, hub: hub,
		lineBound: cfg.pingBound(),
		replies:   make(chan relayReply, relayReplyQueue),
		stopping:  make(chan *relayOperation, 2*relaySlots),
		done:      make(chan struct{}),
		running:   make(map[uint64]*relayOperation, relaySlots),
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	for verb, admit := range map[string]rpc.IndependentRequestHandler{
		fleet.VerbRelayCommand: s.admit,
		fleet.VerbRelayCancel:  s.admitCancel,
	} {
		unregister, err := mc.RegisterIndependentRequestHandler(verb, admit)
		if err != nil {
			s.endAdmission()
			s.cancel()
			return nil, err
		}
		s.unregister = append(s.unregister, unregister)
	}
	go s.control()
	return s.stop, nil
}

func (s *relaySession) endAdmission() {
	for _, unregister := range s.unregister {
		unregister()
	}
}

// stop ends the session. It cancels the commands and waits for them, at most the
// stop grace. A command that is still there keeps its slot of the pool until it
// returned, and can write nothing more. stop closes the connection before it
// joins the control worker: a write can wait for a hub that reads nothing, and
// only the close ends it.
func (s *relaySession) stop() {
	s.endAdmission() // no admission runs after this, so nothing sends on replies
	s.cancel()
	for _, op := range s.awaitOperations() {
		op.abandon()
	}
	s.mc.Close() //nolint:errcheck // the session is over, and runConnection closes it too
	close(s.replies)
	<-s.done
}

// awaitOperations waits at most the stop grace for the workers of the pool to be
// done with this session, and answers the commands that are left.
func (s *relaySession) awaitOperations() []*relayOperation {
	s.mu.Lock()
	if len(s.running) == 0 {
		s.mu.Unlock()
		return nil
	}
	drained := make(chan struct{})
	s.drained = drained
	s.mu.Unlock()

	grace := time.NewTimer(s.pool.stopGrace)
	defer grace.Stop()
	select {
	case <-drained:
		return nil
	case <-grace.C:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	left := make([]*relayOperation, 0, len(s.running))
	for _, op := range s.running {
		left = append(left, op)
	}
	return left
}

// admit takes one relay-command from the reader of the connection, so it never
// waits. An error closes the connection. Every refusal is an answer instead, so
// that one bad command costs the hub no other.
func (s *relaySession) admit(req *rpc.Request) error {
	if len(req.Params) > fleet.RelayFrameBytesMax {
		return s.refuse(req.ID, relayMessageUnreadable(errRelayMessageTooLong), &relayAdmissionAudit{
			id:      req.ID,
			outcome: audit.OutcomeError,
			reason:  "message exceeded frame size limit",
		})
	}
	op := &relayOperation{requestID: req.ID, session: s}
	if err := json.Unmarshal(req.Params, &op.request); err != nil {
		return s.refuse(req.ID, relayMessageUnreadable(err), &relayAdmissionAudit{
			id:      req.ID,
			outcome: audit.OutcomeError,
			reason:  "message unreadable",
		})
	}
	if err := op.request.Validate(); err != nil {
		auditID := op.request.ID
		if auditID == 0 {
			auditID = req.ID
		}
		return s.refuse(req.ID, relayMessageUnreadable(err), &relayAdmissionAudit{
			id:      auditID,
			actor:   op.request.Actor,
			class:   op.request.Class,
			outcome: audit.OutcomeError,
			reason:  "request invalid",
		})
	}
	if s.pool == nil {
		return s.refuse(req.ID, relayNotReady(), &relayAdmissionAudit{
			id:      op.request.ID,
			actor:   op.request.Actor,
			class:   op.request.Class,
			outcome: audit.OutcomeDenied,
			reason:  "relay not ready",
		})
	}
	op.ctx, op.cancel = context.WithCancelCause(s.ctx)
	if !s.begin(op) {
		op.cancel(nil)
		return s.refuse(req.ID, relayIdentifierInUse(op.request.ID), &relayAdmissionAudit{
			id:      op.request.ID,
			actor:   op.request.Actor,
			class:   op.request.Class,
			outcome: audit.OutcomeError,
			reason:  "operation identifier already in use",
		})
	}
	op.startDeadline(op.request.Remaining())
	if accepted, held := s.pool.submit(op); !accepted {
		op.stopDeadline()
		op.cancel(nil)
		s.leave(op)
		return s.refuse(req.ID, relayBusy(held), &relayAdmissionAudit{
			id:      op.request.ID,
			actor:   op.request.Actor,
			class:   op.request.Class,
			outcome: audit.OutcomeDenied,
			reason:  "relay slots busy",
		})
	}
	return nil
}

// admitCancel takes one relay-cancel from the reader of the connection, so it
// never waits. It ends the context of the command at once and leaves the answer to
// the control worker. A command that already ended, or that this session never
// had, is answered ok: the hub can send a cancel before it read the end.
func (s *relaySession) admitCancel(req *rpc.Request) error {
	if len(req.Params) > fleet.RelayFrameBytesMax {
		return s.queue(&relayReply{requestID: req.ID, unreadable: errRelayMessageTooLong})
	}
	var request fleet.RelayCancelRequest
	if err := json.Unmarshal(req.Params, &request); err != nil {
		return s.queue(&relayReply{requestID: req.ID, unreadable: err})
	}
	if err := request.Validate(); err != nil {
		return s.queue(&relayReply{requestID: req.ID, unreadable: err})
	}
	reply := relayReply{requestID: req.ID, stopped: s.cancelOperation(request.ID)}
	if reply.stopped != nil {
		reply.due = time.Now().Add(s.pool.stopGrace)
	}
	return s.queue(&reply)
}

// cancelOperation ends the context of the command id. It answers that command, or
// nil when there is none to end.
func (s *relaySession) cancelOperation(id uint64) *relayOperation {
	s.mu.Lock()
	op := s.running[id]
	s.mu.Unlock()
	// refuse-by-default: guards relaySession.admitCancel -- no command has that number any more, so there is nothing to end
	if op == nil {
		return nil
	}
	if op.ctx.Err() != nil {
		return nil // an earlier cancel ended it, and the control worker has it
	}
	op.cancel(errRelayCanceled)
	return op
}

func (s *relaySession) refuse(requestID uint64, reason *opererr.Error, adm *relayAdmissionAudit) error {
	return s.queue(&relayReply{requestID: requestID, refusal: reason, audit: adm})
}

// queue hands an answer to the control worker. Its error closes the connection.
func (s *relaySession) queue(reply *relayReply) error {
	select {
	case s.replies <- *reply:
		return nil
	default:
		return errRelayRepliesFull
	}
}

// watchStopped schedules stop-grace abandonment for a command canceled by a
// configuration reload or its operation deadline without blocking or touching
// the hub reply queue.
func (s *relaySession) watchStopped(op *relayOperation) {
	if s == nil {
		return
	}
	if op == nil {
		return
	}
	select {
	case s.stopping <- op:
	default:
	}
}

// begin records a command, and answers false when a command with its identifier
// has not ended yet.
func (s *relaySession) begin(op *relayOperation) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, used := s.running[op.request.ID]; used {
		return false
	}
	s.running[op.request.ID] = op
	return true
}

func (s *relaySession) leave(op *relayOperation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, op.request.ID)
	if len(s.running) > 0 {
		return
	}
	if s.drained != nil {
		close(s.drained)
		s.drained = nil
	}
}

// control is the worker that writes what the reader may not, and ends a canceled
// command for the hub when it did not stop in time. It ends when stop closed the
// queue. A panic in it closes the connection, which ends the session.
func (s *relaySession) control() {
	defer close(s.done)
	defer relayPanics().control.Contain(
		func() taskguard.Context { return taskguard.Context{Unit: "hub " + s.hub} },
		func(*taskguard.Panic) { s.mc.Close() }, //nolint:errcheck // the reader reports how the connection ended
	)
	// Each command has the same grace, so the first one here is due first.
	var stopping []relayReply
	grace := time.NewTimer(s.lineBound)
	defer grace.Stop()
	for {
		var due <-chan time.Time
		stopping = notEnded(stopping)
		if len(stopping) > 0 {
			grace.Reset(time.Until(stopping[0].due))
			due = grace.C
		}
		select {
		case reply, open := <-s.replies:
			if !open {
				return
			}
			s.writeReply(&reply)
			if reply.stopped != nil {
				stopping = append(stopping, reply)
			}
		case op := <-s.stopping:
			if op != nil && !op.ended() {
				stopping = append(stopping, relayReply{stopped: op, due: time.Now().Add(s.pool.stopGrace)})
			}
		case <-due:
			stopping[0].stopped.abandon()
			stopping = stopping[1:]
		}
	}
}

// notEnded drops the commands that ended.
func notEnded(stopping []relayReply) []relayReply {
	kept := stopping[:0]
	for i := range stopping {
		if !stopping[i].stopped.ended() {
			kept = append(kept, stopping[i])
		}
	}
	return kept
}

// writeReply writes one answer of the control worker.
func (s *relaySession) writeReply(reply *relayReply) {
	if reply.audit != nil {
		recordDeviceRelayAudit(s.daemon.auditRecorder(), s.hub, reply.audit.id, reply.audit.actor,
			reply.audit.class, "", "", reply.audit.outcome, reply.audit.reason)
	}
	if reply.refusal != nil {
		s.answerRefusal(reply.requestID, reply.refusal)
		return
	}
	if err := s.answerCancel(reply); err != nil {
		s.reportUnsent(err)
	}
}

func (s *relaySession) answerCancel(reply *relayReply) error {
	return s.send(func(ctx context.Context) error {
		if reply.unreadable != nil {
			return s.mc.SendError(ctx, reply.requestID, relayCancelUnreadable(reply.unreadable).Error())
		}
		return s.mc.SendOK(ctx, reply.requestID)
	})
}

// relayLines is the writer of an answer that belongs to no operation, or whose end
// was already claimed.
type relayLines struct{ session *relaySession }

func (l relayLines) Write(line []byte) (int, error) { return l.session.writeLine(line) }

// answerRefusal writes reason as the whole answer to one request.
func (s *relaySession) answerRefusal(requestID uint64, reason *opererr.Error) {
	if err := plugin.WriteAnswer(relayLines{s}, requestID, plugin.OperatorErrorResponse(reason)); err != nil {
		s.reportUnsent(err)
	}
}

// writeLine writes one line of an answer.
func (s *relaySession) writeLine(line []byte) (int, error) {
	err := s.send(func(ctx context.Context) error {
		_, err := s.mc.AnswerWriter(ctx).Write(line)
		return err
	})
	if err != nil {
		return 0, err
	}
	return len(line), nil
}

// send runs write, which writes one line, once no other line of this session is
// being written. The line then has lineBound, and the time it waited does not
// count. The context is the one of the session and not of a command, so the last
// line of a canceled command goes out.
//
// Once the session ended, a line that waited gets a context that ended too, and
// the connection takes nothing under it. stop closes the connection, which ends
// the write the others wait for.
func (s *relaySession) send(write func(ctx context.Context) error) error {
	s.line.Lock()
	defer s.line.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, s.lineBound)
	defer cancel()
	if err := write(ctx); err != nil {
		return s.notSent(err) // still under line, so no relay line goes out before notSent closes for a dropped one
	}
	return nil
}

// notSent marks err as errRelayNotSent. A line that was cut or that timed out has
// closed the connection already (rpc.Conn). The Close here is only for the line that
// waited behind another write of the connection until its bound passed, and was
// never written: the hub would wait for the rest of that answer. It never closes for
// a session that ends: the client can be writing the acknowledgement of a
// configuration then, and it closes the connection after that (stop).
func (s *relaySession) notSent(err error) error {
	if s.ctx.Err() == nil {
		if errors.Is(err, context.DeadlineExceeded) {
			s.mc.Close() //nolint:errcheck // the reader reports how the connection ended
		}
	}
	return errors.Join(errRelayNotSent, err)
}

// reportUnsent logs an answer the hub did not get, unless the session ended: the
// hub then ends its commands itself.
func (s *relaySession) reportUnsent(err error) {
	if s.ctx.Err() != nil {
		return
	}
	logger().Warn("this device could not send its hub the whole answer of a command; "+
		"check the connection to the hub with: ze doctor",
		"code", CodeDoctorHubUnreachable, "name", s.client, "server", s.hub, "error", err, "fix", "ze doctor")
}

// execute judges a command by the grant of this moment, runs it, and answers what
// the hub gets. This is the only way from the hub to the dispatcher, and it
// passes AdmitRelayCommand.
func (s *relaySession) execute(op *relayOperation) *plugin.Response {
	request := &op.request
	grant := s.grant()
	profile, _ := grant.Profile()
	op.setProfile(profile)
	// Before the kind: a device that grants nothing says so whatever it is asked.
	if refusal := grant.refusal(); refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "no relay grant")
		return plugin.OperatorErrorResponse(refusal)
	}
	switch request.Kind {
	case fleet.RelayKindRun:
	case fleet.RelayKindComplete:
		return s.executeComplete(op, grant)
	case fleet.RelayKindHelp:
		return s.executeHelp(op, grant)
	case fleet.RelayKindMonitor, fleet.RelayKindUnspecified:
		op.setAuditResult(audit.OutcomeDenied, "relay kind not served")
		return plugin.OperatorErrorResponse(relayKindNotServed())
	default: // the kind arrives from the hub, so the set is open
		op.setAuditResult(audit.OutcomeDenied, "relay kind not served")
		return plugin.OperatorErrorResponse(relayKindNotServed())
	}
	admitted, refusal := AdmitRelayCommand(&RelayRequest{
		Line: request.Command, Class: relayClassOf(request.Class), Client: s.client, HubAddress: s.hub,
	}, grant, s.daemon.localAuthorizer(), s.daemon.dispatcher())
	if refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "command refused before dispatch")
		return plugin.OperatorErrorResponse(refusal)
	}
	op.setCommandName(admitted.registeredName())
	ctx := plugindispatch.WithInvocationWatch(op.ctx, &op.slot.watch)
	resp, err := s.daemon.Dispatch(ctx, admitted.Caller(), request.Command)
	answered := relayAnswer(admitted, resp, err)
	recordRelayExecuteAudit(op, admitted, answered, err)
	return op.stoppedAnswer(answered, err)
}

func (s *relaySession) executeComplete(op *relayOperation, grant RelayGrant) *plugin.Response {
	admitted, refusal := AdmitRelayInspect(&RelayRequest{
		Line: op.request.Command, Class: relayClassOf(op.request.Class), Client: s.client, HubAddress: s.hub,
	}, grant, s.daemon.localAuthorizer(), s.daemon.dispatcher(), true)
	if refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "completion refused before dispatch")
		return plugin.OperatorErrorResponse(refusal)
	}
	if s.daemon.Complete == nil {
		op.setAuditResult(audit.OutcomeError, "completion not wired")
		return plugin.OperatorErrorResponse(relayNotReady())
	}
	op.setCommandName("system command complete")
	ctx := plugindispatch.WithInvocationWatch(op.ctx, &op.slot.watch)
	candidates, err := s.daemon.Complete(ctx, admitted.Caller(), op.request.Command, op.request.Monitor)
	var resp *plugin.Response
	if err == nil {
		resp = plugin.NewResponse(plugin.StatusDone, plugin.Map{"completions": candidates})
	}
	answered := relayAnswer(admitted, resp, err)
	recordRelayExecuteAudit(op, admitted, answered, err)
	return op.stoppedAnswer(answered, err)
}

// executeHelp answers the help of a command. Help only describes, so the granted
// profile alone decides, as under operate. With the read limit, help on a command
// that changes the device was refused with the advice to run that command.
func (s *relaySession) executeHelp(op *relayOperation, grant RelayGrant) *plugin.Response {
	class := relayClassOf(op.request.Class)
	if class == RelayClassRead {
		class = RelayClassOperate
	}
	admitted, refusal := AdmitRelayInspect(&RelayRequest{
		Line: op.request.Command, Class: class, Client: s.client, HubAddress: s.hub,
	}, grant, s.daemon.localAuthorizer(), s.daemon.dispatcher(), false)
	if refusal != nil {
		op.setAuditResult(audit.OutcomeDenied, "help refused before dispatch")
		return plugin.OperatorErrorResponse(refusal)
	}
	if s.daemon.Help == nil {
		op.setAuditResult(audit.OutcomeError, "help not wired")
		return plugin.OperatorErrorResponse(relayNotReady())
	}
	op.setCommandName("system command help")
	ctx := plugindispatch.WithInvocationWatch(op.ctx, &op.slot.watch)
	resp, err := s.daemon.Help(ctx, admitted.Caller(), op.request.Command)
	answered := relayAnswer(admitted, resp, err)
	recordRelayExecuteAudit(op, admitted, answered, err)
	return op.stoppedAnswer(answered, err)
}

func recordRelayExecuteAudit(op *relayOperation, admitted *RelayCommand, answered *plugin.Response, err error) {
	if err != nil {
		switch {
		case admitted.limitRefusal(err) != nil:
			op.setAuditResult(audit.OutcomeDenied, "class limit refused")
		case isUnauthorized(err):
			op.setAuditResult(audit.OutcomeDenied, "profile denied")
		default:
			op.setAuditResult(audit.OutcomeError, "command failed")
		}
		return
	}
	if relayFailed(answered) {
		op.setAuditResult(audit.OutcomeError, "command failed")
	}
}

// relayClassOf answers the limit a class of the wire stands for. A word this
// device does not know is no class, and nothing runs under it.
func relayClassOf(class fleet.RelayClass) RelayClass {
	switch class {
	case fleet.RelayClassRead:
		return RelayClassRead
	case fleet.RelayClassOperate:
		return RelayClassOperate
	case fleet.RelayClassUnspecified:
		return RelayClassUnspecified
	default: // the class arrives from the hub, so the set is open
		return RelayClassUnspecified
	}
}

// relayAnswer is what the hub gets for the resp and err of a dispatch. A refusal
// of the class limit has its own text. Every other failure keeps the text of
// resp, which is what a local user reads, and err is the text when resp has none:
// a command that failed never reads as one that worked. The data of a failure is
// left out unless the command means it to be read (AnswersBesideError), as on the
// SSH exec channel.
func relayAnswer(admitted *RelayCommand, resp *plugin.Response, err error) *plugin.Response {
	if err == nil {
		return resp
	}
	if refusal := admitted.limitRefusal(err); refusal != nil {
		return plugin.OperatorErrorResponse(refusal)
	}
	failed := &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
	if resp == nil {
		return failed
	}
	if resp.Error != "" {
		failed.Error = resp.Error
	}
	if resp.AnswersBesideError(err) {
		resp.Error = failed.Error
		return resp
	}
	failed.Warnings = resp.Warnings
	failed.OnTransportComplete(resp.TakeTransportComplete())
	return failed
}

// errRelayMessageTooLong refuses a message before it is decoded.
var errRelayMessageTooLong = errors.New(
	"it has more than " + strconv.Itoa(fleet.RelayFrameBytesMax) + " bytes")

func relayMessageUnreadable(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"this device cannot read the command its hub sent",
		"nothing was run, because the message is not one this version of Ze takes",
		"run the same version of Ze on the hub and on this device, then send the command again")
}

func relayCancelUnreadable(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"this device cannot read which command its hub wants to cancel",
		"no command was stopped, because the message is not one this version of Ze takes",
		"run the same version of Ze on the hub and on this device, then cancel the command again")
}

func relayIdentifierInUse(id uint64) *opererr.Error {
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("this device did not run the command: its hub gave it the number ").Uint(id).
			Str(", which a command that still runs has").String(),
		"the hub gives each command of a connection a number of its own, and an answer could not say which of the two it is for",
		"send the command again")
}

// relayBusy refuses a command that finds no slot. held is how many of the slots a
// command keeps that was ended and has not stopped (RelayPool.Held): waiting may
// not free those, so the fix is to look at them.
func relayBusy(held int) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("this device did not run the command: it already runs ").Int(relaySlots).Str(" commands of its hub")
	const why = "a device runs only that many commands of its hub at once, so that the hub cannot take all of its time"
	if held == 0 {
		return opererr.New(problem.String(), why, "wait until one of them has ended, then send the command again")
	}
	return opererr.New(
		problem.Str(", and ").Int(int64(held)).Str(" of them were ended and have not stopped").String(),
		why+". A command that does not stop keeps its place until it ends. "+relayRestartEnds,
		relayOnDevice(relayShowBlocked))
}

// relayRestartEnds is what is left when relayShowBlocked shows a command that waits
// for something that never comes.
const relayRestartEnds = "If it never ends, a restart of ze on the device ends it"

func relayKindNotServed() *opererr.Error {
	return opererr.New(
		"this device did not run the command: its hub sent an unsupported relay operation",
		"this version of Ze runs finite commands, monitors, completion, and help for its hub",
		"update Ze on this device, then send the command again")
}
