// Design: docs/architecture/api/process-protocol.md -- a person who drives a plugin session keeps their own rights
// Design: docs/architecture/aaa-tacacs.md -- which commands are an operator's
// Overview: adhoc.go -- HandleAdHocPluginSession, the one producer of such a session
// Related: dispatch.go -- the dispatch-command roads, which name the caller with identifyCommand
// Related: dispatch_registry.go -- update-route, which names the caller with identifyCommand
// Related: bus_op_gate.go -- gateEngineOp, the one place every operation passes
// Related: startup.go -- engineStartupSink, which refuses the declarations a session may not make

package server

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// adHocSessionCommand is the line a user must be allowed to open a session with.
const adHocSessionCommand = plugin.AdHocSessionCommand

// operatorUse is what a person who drives a plugin session may do with one
// engine operation. Each entry of the operation table carries it, so the list of
// what the session may do is the table itself.
type operatorUse uint8

const (
	// operatorUseUnspecified refuses. An operation that its author did not judge
	// for a person, such as one added later, is closed to them. So is each one that
	// carries a command in pieces (dispatch-command-args) or carries none
	// (forward-cached, inject-wire-route). The person's authorizer and the
	// accounting record read one line, and would not see a piece beside it.
	operatorUseUnspecified operatorUse = iota
	// operatorUseOwnSession is an operation that touches the session alone.
	operatorUseOwnSession
	// operatorUseRunsCommand is an operation that runs one command line. The
	// dispatcher judges and accounts that line as the person's (identifyCommand).
	operatorUseRunsCommand
)

// operatorDeclarations holds the Stage 1 keys that a person's session may set.
// Every other key is refused, one added to the declaration later included. A
// family is refused because the session gets nothing for it (EncodeNLRI and
// DecodeNLRI ask managed plugins alone), and its claim would refuse the plugin
// that serves the family. A receive is refused because no event reaches the
// session (RefuseOperatorSubscription).
var operatorDeclarations = []string{"protocol-version", "sends", "started-handler"}

// operatorEventsCommand is how a person watches the events of the router.
const operatorEventsCommand = `ze cli -c "monitor event"`

// operatorCodecs holds the codec methods that a person's session may call. The
// codec registry maps a method to a function and carries no property of it.
var operatorCodecs = []string{"ze-plugin-engine:decode-nlri", "ze-plugin-engine:encode-nlri"}

// adHocCallerContext names caller as the one who asks to open a session.
func (s *Server) adHocCallerContext(ctx context.Context, caller *plugin.CallerIdentity) *dispatch.CommandContext {
	return &dispatch.CommandContext{
		Server:         runtimeOf(s),
		RequestContext: ctx,
		Username:       caller.Username,
		RemoteAddr:     caller.RemoteAddr,
		Surface:        caller.Surface,
		Authorizer:     caller.Authorizer,
		Sender:         plugin.OperatorSender(),
	}
}

// accountAdHocSession accounts the request of caller to open a session, a
// refused one included, as RFC 8907 Section 8.3 asks. The caller MUST defer the
// function it returns, which sends the STOP, so that the STOP follows the end of
// the session as it follows the end of every other stream.
func (s *Server) accountAdHocSession(ctx context.Context, caller *plugin.CallerIdentity) func() {
	if s.dispatcher == nil {
		return func() {}
	}
	return s.dispatcher.BeginAccounting(s.adHocCallerContext(ctx, caller), adHocSessionCommand)
}

// admitAdHocSession judges the request of caller to open an ad-hoc plugin
// session with the authorizer bound to the login. Anything but a yes refuses: a
// caller with no name, a login with no authorizer, and a name reserved for Ze
// itself, whose commands the bus alone would judge.
func (s *Server) admitAdHocSession(ctx context.Context, caller *plugin.CallerIdentity) error {
	if s.dispatcher == nil {
		return opererr.New("the plugin debug session is not available",
			"the daemon is still starting and cannot judge who may open the session",
			"ze show health")
	}
	cmdCtx := s.adHocCallerContext(ctx, caller)
	if s.mayOpenAdHocSession(cmdCtx) {
		return nil
	}
	s.dispatcher.ReportRefusedLine(cmdCtx, adHocSessionCommand, dispatch.RefusalAuthorization)
	var problem textbuf.Buffer
	problem.Str("user ").Quoted(caller.Username).Str(" may not open a plugin debug session")
	return opererr.Wrap(dispatch.ErrUnauthorized, problem.String(),
		"the session can run commands and send routes, so the user needs the right to run \""+adHocSessionCommand+
			"\", which Ze judges as a command that changes state",
		"ze bgp plugin cli --user <a user whose profile or TACACS+ server allows \""+adHocSessionCommand+"\">")
}

func (s *Server) mayOpenAdHocSession(cmdCtx *dispatch.CommandContext) bool {
	if cmdCtx.Username == "" {
		return false
	}
	if aaa.IsReservedName(cmdCtx.Username) {
		return false
	}
	// The dispatcher reads a missing authorizer as its own, or as a yes when it
	// has none. Here it means that nobody can say what the login may do.
	if cmdCtx.Authorizer == nil {
		return false
	}
	return s.dispatcher.IsAuthorized(cmdCtx, adHocSessionCommand, false)
}

// identifyCommand states in cmdCtx whose command proc sent. The command of a
// process Ze manages runs under internal, a reserved identity. The command of a
// session that a person drives runs under that person's name, address and
// authorizer, so the policy that judges their other commands judges this one,
// and the accounting record names them. Its Sender is the operator for the same
// reason: a handler that filters by the bus rules of a plugin has none to read for
// the session, and would answer that the router has no neighbors.
//
// A command under a plugin identity is limited by the cli: messages of the bus
// too, also for a person whose session declared sends (operatorBusAuthorizer). A
// session that declared none has the person's rights as its one limit
// (operatorDeclaredNoSend). A route update is not limited by cli: messages: its
// caller MUST have passed the bgp:update gate already, or bgp:refresh for a marker.
func (s *Server) identifyCommand(cmdCtx *dispatch.CommandContext, proc *process.Process, internal string) {
	operator, driven := proc.Operator()
	if !driven {
		cmdCtx.Username = internal
		return
	}
	cmdCtx.Username = operator.Caller.Username
	cmdCtx.RemoteAddr = operator.Caller.RemoteAddr
	cmdCtx.Surface = operator.Caller.Surface
	cmdCtx.Authorizer = operator.Caller.Authorizer
	cmdCtx.Sender = plugin.OperatorSender()
	if operator.CommitOrigin != nil {
		cmdCtx.RequestContext = sourceaccess.WithCommitOrigin(cmdCtx.Context(), *operator.CommitOrigin)
	}
	if internal == internalRPCIdentity {
		return
	}
	if operatorDeclaredNoSend(proc) {
		return
	}
	cmdCtx.Authorizer = operatorBusAuthorizer{
		person:   operator.Caller.Authorizer,
		bus:      s.dispatcher.EffectiveAuthorizer(nil),
		identity: internal,
	}
}

// operatorDeclaredNoSend answers whether proc is a person's session whose
// accepted Stage 1 declared no send, as the shell of "ze bgp plugin cli" does.
// The declared sends only narrow what the person may do, so such a session runs
// each command that the person's own authorizer allows. One declared send, of any
// kind, brings the bus limit back. An operation that carries a bgp: message still
// needs that message declared, and a process Ze manages always needs its sends.
func operatorDeclaredNoSend(proc *process.Process) bool {
	if _, driven := proc.Operator(); !driven {
		return false
	}
	accepted := proc.Registration()
	if accepted == nil {
		return false
	}
	if !accepted.Done {
		return false
	}
	return len(accepted.Sends) == 0
}

// refuseOperatorDeclaration refuses a Stage 1 declaration of a person's session
// that asks for more than the session may do. A configuration root would hand
// out keys and password hashes, and the other keys put the session into the work
// of the router or of another plugin.
func refuseOperatorDeclaration(proc *process.Process, input *rpc.DeclareRegistrationInput) error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards engineStartupSink -- the Stage 1 checks judge a process Ze manages, and no person stands behind it.
	if !driven {
		return nil
	}
	for field, value := range reflect.ValueOf(input).Elem().Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if slices.Contains(operatorDeclarations, key) {
			continue
		}
		if value.IsZero() {
			continue
		}
		if value.Kind() == reflect.Slice {
			if value.Len() == 0 {
				continue
			}
		}
		if value.Kind() == reflect.Map {
			if value.Len() == 0 {
				continue
			}
		}
		return refuseOperatorUse(operator.Caller.Username, "declare "+key)
	}
	for i := range input.Sends {
		if !operatorMaySend(input.Sends[i].Message) {
			var use textbuf.Buffer
			use.Str("declare the send ").Quoted(input.Sends[i].Message)
			return refuseOperatorUse(operator.Caller.Username, use.String())
		}
	}
	return nil
}

// operatorMaySend answers whether message is one that a person's session can
// send: a command, or the bus message of an operation that the table opens to
// such a session. The message of an operation must be known already. An unknown
// one would be registered (registerDeclaredBusSends) and stay registered after
// the session, and the numbers of the namespaces run out at 255.
func operatorMaySend(message string) bool {
	namespace, _, valid := events.SplitMessageName(message)
	if !valid {
		return false
	}
	if namespace == events.NamespaceCLI {
		return true
	}
	if _, known := events.LookupMessage(message); !known {
		return false
	}
	return slices.ContainsFunc(allEngineOps(), func(op *engineOp) bool {
		if op.operatorUse == operatorUseUnspecified {
			return false
		}
		if op.BusMessage == busMsgDynamicUpdateRoute {
			// The other message of updateRouteBusMessage is the one of a peer marker,
			// which refuseOperatorRouteFields refuses.
			return message == busMsgBGPUpdate
		}
		return op.BusMessage == message
	})
}

// RefuseOperatorSubscription refuses an event subscription for a person's
// session, and answers nil for a process Ze manages. Each road that adds a
// subscription for the process of a command MUST ask it. Such a session has no
// event queue, so no event would reach it, and every emitter that waits for its
// receivers would count it as one that failed.
func RefuseOperatorSubscription(proc *process.Process) *opererr.Error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards SubscriptionManager -- a process Ze manages may subscribe within its receives, and no person stands behind it.
	if !driven {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("user ").Quoted(operator.Caller.Username).Str(" may not subscribe to events in a plugin debug session")
	return opererr.Wrap(dispatch.ErrUnauthorized, problem.String(),
		"Ze delivers no event to such a session, so the subscription would show nothing and fail the parts of Ze that wait for it",
		operatorEventsCommand)
}

// refuseOperatorCapabilities refuses a Stage 3 declaration of a person's session
// that puts a capability into the OPEN messages of the router.
func refuseOperatorCapabilities(proc *process.Process, input *rpc.DeclareCapabilitiesInput) error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards engineStartupSink -- a process Ze manages declares capabilities for its own feature.
	if !driven {
		return nil
	}
	if len(input.Capabilities) == 0 {
		return nil
	}
	return refuseOperatorUse(operator.Caller.Username, "declare capabilities")
}

// refuseOperatorOperation refuses and accounts an engine operation that is not
// one a person's session may use. A process Ze manages is limited by the bus.
func (s *Server) refuseOperatorOperation(proc *process.Process, op *engineOp) error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards Server.gateEngineOp -- the bus gate judges a process Ze manages, and no person stands behind it.
	if !driven {
		return nil
	}
	if op.operatorUse != operatorUseUnspecified {
		return nil
	}
	s.accountRefusedRequest(proc, op, nil)
	return refuseOperatorUse(operator.Caller.Username, "use "+operationName(op.method))
}

// refuseOperatorRouteFields refuses a route update of a person's session that
// carries a field no line of the CLI can say. A plugin tells the reactor with them
// that it repeats a route which export filters judged before, or binds the update
// to one BGP session. The command of a person has the operator as its Sender, so
// the reactor would believe the first and ignore the second.
func refuseOperatorRouteFields(proc *process.Process, input *rpc.UpdateRouteInput) error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards Server.handleUpdateRoute -- the bus rules and the reactor judge a process Ze manages, and no person stands behind it.
	if !driven {
		return nil
	}
	var field string
	switch {
	case len(input.Meta) != 0:
		field = "meta"
	case input.SourcePolicyEpoch != 0:
		field = "source-policy-epoch"
	case input.OriginAdmissionID != 0:
		field = "origin-admission-id"
	case input.DestinationOwner != 0:
		field = "destination-owner"
	case input.DestinationSession != 0:
		field = "destination-session"
	case input.PeerMarker != "":
		field = "peer-marker"
	// refuse-by-default: guards Server.handleUpdateRoute -- the update carries none of the fields above, so nothing in it goes past the command line, which the dispatcher judges.
	default:
		return nil
	}
	return refuseOperatorUse(operator.Caller.Username, "set "+field+" on a route update")
}

// refuseOperatorBoundCommand refuses a command of a person's session that is bound
// to one BGP session. The command would run unbound, because its Sender is the
// operator, and the answer would still say that it was bound.
func refuseOperatorBoundCommand(proc *process.Process, bound bool) error {
	operator, driven := proc.Operator()
	// refuse-by-default: guards Server.dispatchCommandPeerResponseInInstance -- a process Ze manages may bind its command, and no person stands behind it.
	if !driven {
		return nil
	}
	if !bound {
		return nil
	}
	return refuseOperatorUse(operator.Caller.Username, "bind a command to one BGP session")
}

// refuseOperatorInstance refuses a request of a person's session that names a
// network instance in a field of its own. An authorization entry that denies one
// instance reads the words of the command (Dispatcher.deniesInstance), and so does
// the accounting record, so neither would see the field.
func refuseOperatorInstance(proc *process.Process, instance string) error {
	if instance == "" {
		return nil
	}
	operator, driven := proc.Operator()
	// refuse-by-default: guards unpinnedNetworkInstance -- the bus rules judge the instance of a process Ze manages, and no person stands behind it.
	if !driven {
		return nil
	}
	var problem, fix textbuf.Buffer
	problem.Str("user ").Quoted(operator.Caller.Username).
		Str(" may not set network-instance on a request in a plugin debug session")
	fix.Str("put the instance in the command: show network instance ").Str(instance).Str(" rib")
	return opererr.Wrap(dispatch.ErrUnauthorized, problem.String(),
		"the rights of the user and the accounting record read the instance from the words of the command", fix.String())
}

// refuseOperatorUse is the refusal of what no plugin debug session may do.
func refuseOperatorUse(username, use string) error {
	var problem textbuf.Buffer
	problem.Str("user ").Quoted(username).Str(" may not ").Str(use).Str(" in a plugin debug session")
	return opererr.Wrap(dispatch.ErrUnauthorized, problem.String(),
		"the session can run commands, send route updates, and decode or encode NLRI, within the rights of the user; "+
			"it receives no events, which "+operatorEventsCommand+" shows; "+
			"everything else is for a plugin that the configuration starts",
		"set bus endpoint <name> external run \"<program>\"")
}

// codecFor answers the codec handler that serves method for proc, and false when
// no codec has that name. For a person's session a codec that is not one of
// operatorCodecs answers its refusal.
func (s *Server) codecFor(proc *process.Process, method string) (func(json.RawMessage) (any, error), bool) {
	codec, known := s.getRPCHandlers()[method]
	if !known {
		return nil, false
	}
	operator, driven := proc.Operator()
	// refuse-by-default: guards Server.dispatchPluginRPCContext -- a process Ze manages may call every codec, and no person stands behind it.
	if !driven {
		return codec, true
	}
	if slices.Contains(operatorCodecs, method) {
		return codec, true
	}
	return func(json.RawMessage) (any, error) {
		s.accountRefusedCommand(proc, operationLine(method))
		return nil, refuseOperatorUse(operator.Caller.Username, "use "+operationName(method))
	}, true
}

// operationName is method as a plugin author knows it, without its namespace.
func operationName(method string) string {
	return method[strings.LastIndexByte(method, ':')+1:]
}

// operationLine is the accounting line of an operation that stands for no
// command: the line that opened the session, and the operation.
func operationLine(method string) string {
	return adHocSessionCommand + " " + operationName(method)
}

// accountRefusedRequest records a request of a person that Ze refused before the
// dispatcher accounted it. The record names the command the request carries, when
// params hold one, and the operation otherwise.
func (s *Server) accountRefusedRequest(proc *process.Process, op *engineOp, params json.RawMessage) {
	if op == nil {
		return
	}
	line := operationLine(op.method)
	if op.operatorUse == operatorUseRunsCommand {
		if entered := enteredLine(op.method, params); entered != "" {
			line = entered
		}
	}
	s.accountRefusedCommand(proc, line)
}

// enteredLine reads the command of a request that Ze could not take as a whole,
// for the accounting record alone. It answers "" when params hold none.
func enteredLine(method string, params json.RawMessage) string {
	var entered struct {
		Command      string `json:"command"`
		PeerSelector string `json:"peer-selector"`
	}
	// refuse-by-default: guards Server.accountRefusedRequest -- the request is refused already, and "" makes its record name the operation.
	if err := json.Unmarshal(params, &entered); err != nil {
		return ""
	}
	if entered.Command == "" {
		return ""
	}
	if method == rpc.MethodUpdateRoute {
		return updateRouteEnteredLine(&rpc.UpdateRouteInput{Command: entered.Command, PeerSelector: entered.PeerSelector})
	}
	return entered.Command
}

// updateRouteEnteredLine is the line of an update-route request that Ze refused
// before it made a command of it (updateRouteDispatchCommand).
func updateRouteEnteredLine(input *rpc.UpdateRouteInput) string {
	var line textbuf.Buffer
	line.Str("send bgp ")
	if input.PeerSelector == "" {
		line.Byte('*')
	} else {
		line.Str(input.PeerSelector)
	}
	for _, word := range []string{input.Command, input.PeerMarker, input.MarkerFamily} {
		if word != "" {
			line.Byte(' ').Str(word)
		}
	}
	return line.String()
}

// accountRefusedCommand records the command of a person that Ze refused before
// the dispatcher read it, which is where every other command is accounted. A
// process Ze manages entered nothing, so it leaves no record here.
func (s *Server) accountRefusedCommand(proc *process.Process, command string) {
	operator, driven := proc.Operator()
	if !driven {
		return
	}
	if s.dispatcher == nil {
		return
	}
	cmdCtx := &dispatch.CommandContext{Username: operator.Caller.Username, RemoteAddr: operator.Caller.RemoteAddr}
	s.dispatcher.BeginAccounting(cmdCtx, command)()
}

// operatorBusAuthorizer judges a command that a person gives through a plugin
// session. Both must allow it: the bus rules of the session, which the daemon's
// own authorizer reads under the session's plugin identity, and the person's
// authorizer. The bus is asked first, because its answer never leaves Ze.
//
// person is never nil (admitAdHocSession). bus is nil on a daemon with no
// authorizer, where the gate before the dispatch is the whole bus judgment, as
// it is for a managed plugin there.
type operatorBusAuthorizer struct {
	person   plugin.Authorizer
	bus      aaa.Authorizer
	identity string
}

// Authorize implements plugin.Authorizer.
func (a operatorBusAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	if a.bus != nil {
		if !a.bus.Authorize(a.identity, remoteAddr, command, isReadOnly) {
			return false
		}
	}
	return a.person.Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeCommandArgs implements aaa.CommandArgsAuthorizer.
func (a operatorBusAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	if a.bus != nil {
		if !authorizeCommandArgs(a.bus, a.identity, remoteAddr, command, args, peer, isReadOnly) {
			return false
		}
	}
	return authorizeCommandArgs(a.person, username, remoteAddr, command, args, peer, isReadOnly)
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer. A side that cannot judge
// an explicit grant refuses it.
func (a operatorBusAuthorizer) AuthorizeExplicit(username, remoteAddr, canonicalPath string, tokens []string, isReadOnly bool) bool {
	if allowed, _ := aaa.AuthorizeExplicit(a.bus, a.identity, remoteAddr, canonicalPath, tokens, isReadOnly); !allowed {
		return false
	}
	allowed, _ := aaa.AuthorizeExplicit(a.person, username, remoteAddr, canonicalPath, tokens, isReadOnly)
	return allowed
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer. A side that cannot
// judge locally refuses.
func (a operatorBusAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	if allowed, _ := aaa.AuthorizeLocalScope(a.bus, a.identity, command, args, isReadOnly); !allowed {
		return false
	}
	allowed, _ := aaa.AuthorizeLocalScope(a.person, username, command, args, isReadOnly)
	return allowed
}

// DeniesFullLine implements aaa.FullLineDenier. The bus judges the bare command
// of an instance form and has no entry for the full line, so the person's
// profiles alone are read.
func (a operatorBusAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	return aaa.DeniesFullLine(a.person, username, bare, full, isReadOnly)
}

func authorizeCommandArgs(authorizer aaa.Authorizer, username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	if typed, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
		return typed.AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
	}
	return authorizer.Authorize(username, remoteAddr, aaa.CanonicalCommand(command, args, peer), isReadOnly)
}
