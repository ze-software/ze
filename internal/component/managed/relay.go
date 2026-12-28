// Design: docs/architecture/fleet-config.md -- how a device runs a command of its hub
// Related: relay_pool.go -- RelayPool, the slots the commands of every session share
// Related: relay_command.go -- AdmitRelayCommand, which judges each command before it is dispatched
// Related: client.go -- runConnection, which starts and stops the relay of each session

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayRefusalQueue is how many refusals of one session wait to be written. A
// hub that sends more commands than that while it reads no answer loses its
// connection.
const relayRefusalQueue = 16

// errRelayRefusalsFull closes the connection of a hub that overran
// relayRefusalQueue.
var errRelayRefusalsFull = errors.New(
	"the hub sent more commands than this device can refuse, and read none of the answers")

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
	// LocalAuthorizer answers the authorizer of the device's own users, which
	// asks no RADIUS or TACACS+ server. It MUST answer nil until the daemon
	// accepted its local users and profiles (AdmitRelayCommand).
	LocalAuthorizer func() aaa.Authorizer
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
// (run). A command the reader refuses is answered by the session's own worker
// (writeRefusals), because the reader may not write.
//
// startRelaySession starts it, and the function that one answers ends it.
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

	refusals chan relayRefusal
	done     chan struct{} // closed when writeRefusals returned

	mu sync.Mutex
	// running holds the identifier of each command that was admitted and has not
	// been answered. The pool bounds it to relaySlots.
	running map[uint64]struct{}
}

// relayRefusal is the answer to a request the reader did not admit.
type relayRefusal struct {
	requestID uint64
	reason    *opererr.Error
}

// startRelaySession serves relay-command on mc for a client that states a grant,
// and answers the function that ends it. hub is the address of the hub.
//
// It MUST be called before the first fetch, because that fetch tells the hub
// that this device takes commands. stop closes mc: the write of a refusal can
// wait for a hub that reads nothing, and only the close ends it. stop does not
// wait for a command that still runs. Its context ended, so it can write
// nothing, and it keeps its slot until it returned.
func startRelaySession(ctx context.Context, mc *rpc.MuxConn, cfg *ClientConfig, hub string) (stop func(), err error) {
	if cfg.RelayGrant == nil {
		return func() {}, nil
	}
	s := &relaySession{
		mc: mc, daemon: cfg.Relay, pool: cfg.RelayPool, grant: cfg.RelayGrant,
		client: cfg.Name, hub: hub,
		refusals: make(chan relayRefusal, relayRefusalQueue),
		done:     make(chan struct{}),
		running:  make(map[uint64]struct{}, relaySlots),
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	unregister, err := mc.RegisterIndependentRequestHandler(fleet.VerbRelayCommand, func(req *rpc.Request) error {
		return s.admit(sessionCtx, req)
	})
	if err != nil {
		cancel()
		return nil, err
	}
	go s.writeRefusals(sessionCtx)
	return func() {
		unregister() // no admission runs after this, so nothing sends on refusals
		cancel()
		mc.Close() //nolint:errcheck // the session is over, and runConnection closes it too
		close(s.refusals)
		<-s.done
	}, nil
}

// admit takes one relay-command from the reader of the connection, so it never
// waits. An error closes the connection. Every refusal is an answer instead, so
// that one bad command costs the hub no other.
func (s *relaySession) admit(ctx context.Context, req *rpc.Request) error {
	if len(req.Params) > fleet.RelayFrameBytesMax {
		return s.refuse(req.ID, relayMessageUnreadable(errRelayMessageTooLong))
	}
	var request fleet.RelayCommandRequest
	if err := json.Unmarshal(req.Params, &request); err != nil {
		return s.refuse(req.ID, relayMessageUnreadable(err))
	}
	if err := request.Validate(); err != nil {
		return s.refuse(req.ID, relayMessageUnreadable(err))
	}
	if s.pool == nil {
		return s.refuse(req.ID, relayNotReady())
	}
	if !s.begin(request.ID) {
		return s.refuse(req.ID, relayIdentifierInUse(request.ID))
	}
	accepted := s.pool.submit(func(watch *plugindispatch.InvocationWatch) {
		s.run(plugindispatch.WithInvocationWatch(ctx, watch), req.ID, &request)
	})
	if !accepted {
		s.end(request.ID)
		return s.refuse(req.ID, relayBusy())
	}
	return nil
}

// refuse hands a refusal to writeRefusals. Its error closes the connection.
func (s *relaySession) refuse(requestID uint64, reason *opererr.Error) error {
	select {
	case s.refusals <- relayRefusal{requestID: requestID, reason: reason}:
		return nil
	default:
		return errRelayRefusalsFull
	}
}

// begin records the identifier of a command, and answers false when a command
// with that identifier has not been answered yet.
func (s *relaySession) begin(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, used := s.running[id]; used {
		return false
	}
	s.running[id] = struct{}{}
	return true
}

func (s *relaySession) end(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id)
}

// writeRefusals is the worker that answers what the reader refused. It ends when
// stop closed the queue.
func (s *relaySession) writeRefusals(ctx context.Context) {
	defer close(s.done)
	for refused := range s.refusals {
		s.answer(ctx, refused.requestID, plugin.OperatorErrorResponse(refused.reason))
	}
}

// run is one admitted command, on a worker of the pool. It starts nothing for a
// session that ended while the command waited for its worker.
func (s *relaySession) run(ctx context.Context, requestID uint64, request *fleet.RelayCommandRequest) {
	defer s.end(request.ID)
	if ctx.Err() != nil {
		return
	}
	s.answer(ctx, requestID, s.execute(ctx, request))
}

// execute judges a command by the grant of this moment, runs it, and answers what
// the hub gets. This is the only way from the hub to the dispatcher, and it
// passes AdmitRelayCommand.
func (s *relaySession) execute(ctx context.Context, request *fleet.RelayCommandRequest) *plugin.Response {
	grant := s.grant()
	// Before the kind: a device that grants nothing says so whatever it is asked.
	if refusal := grant.refusal(); refusal != nil {
		return plugin.OperatorErrorResponse(refusal)
	}
	switch request.Kind {
	case fleet.RelayKindRun:
	case fleet.RelayKindMonitor, fleet.RelayKindComplete, fleet.RelayKindHelp, fleet.RelayKindUnspecified:
		return plugin.OperatorErrorResponse(relayKindNotServed())
	default: // the kind arrives from the hub, so the set is open
		return plugin.OperatorErrorResponse(relayKindNotServed())
	}
	admitted, refusal := AdmitRelayCommand(&RelayRequest{
		Line: request.Command, Class: relayClassOf(request.Class), Client: s.client, HubAddress: s.hub,
	}, grant, s.daemon.localAuthorizer(), s.daemon.dispatcher())
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal)
	}
	resp, err := s.daemon.Dispatch(ctx, admitted.Caller(), request.Command)
	return relayAnswer(admitted, resp, err)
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

// answer writes the answer to one request, then starts what the command does once
// its caller was answered, such as a restart. That starts also when the write
// failed: the command was accepted, and the hub may be gone because of it.
func (s *relaySession) answer(ctx context.Context, requestID uint64, resp *plugin.Response) {
	defer resp.TransportComplete()
	err := plugin.WriteAnswer(s.mc.AnswerWriter(ctx), requestID, resp)
	if err == nil {
		return
	}
	if ctx.Err() != nil {
		return // the session ended, and the hub ends its commands with it
	}
	logger().Warn("this device could not send its hub the whole answer of a command; "+
		"check the connection to the hub with: ze doctor",
		"code", CodeDoctorHubUnreachable, "name", s.client, "server", s.hub, "error", err, "fix", "ze doctor")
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

func relayIdentifierInUse(id uint64) *opererr.Error {
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("this device did not run the command: its hub gave it the number ").Uint(id).
			Str(", which a command that still runs has").String(),
		"the hub gives each command of a connection a number of its own, and an answer could not say which of the two it is for",
		"send the command again")
}

func relayBusy() *opererr.Error {
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("this device did not run the command: it already runs ").Int(relaySlots).
			Str(" commands of its hub").String(),
		"a device runs only that many commands of its hub at once, so that the hub cannot take all of its time",
		"wait until one of them has ended, then send the command again")
}

func relayKindNotServed() *opererr.Error {
	return opererr.New(
		"this device did not run the command: its hub did not ask for a single answer",
		"this version of Ze runs a command that answers once for its hub, and no monitor, completion or help",
		"update Ze on this device, then send the command again")
}
