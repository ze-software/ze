// Design: docs/architecture/api/process-protocol.md — plugin RPC dispatch
// Related: dispatch.go — dispatchPluginRPC / dispatchPluginRPCDirect / wireBridgeDispatch
//          dispatch_cached.go, dispatch_route.go — op handlers for cached/route ops
//
// unify-rpc-dispatch: a single method registry for plugin->engine RPCs. Before
// this, every operation lived in up to three hand-maintained tables keyed by
// magic strings -- the JSON socket switch, the in-process Direct switch, and the
// wireBridgeDispatch Set* list -- plus a fourth branch table in the SDK. Nothing
// forced them to agree and coverage drifted (subscribe/unsubscribe had no typed
// slot; route-install/remove had no Direct arm; inject-wire-route/batch-validate
// had no JSON path). Here each operation is exactly ONE engineOp entry from which
// the JSON path, the Direct path, and the typed DirectBridge slot all derive, so
// adding an operation touches one place and the paths cannot drift.

package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// engineOp is one plugin->engine RPC operation. A single entry drives its
// transport adapters:
//   - the JSON socket path (dispatchPluginRPC -> serveEngineOpJSON),
//   - the in-process Direct path (dispatchPluginRPCDirect -> serveEngineOpDirect),
//   - and, when typedWire is non-nil, the typed DirectBridge fast-path slot
//     (wireBridgeDispatch iterates entries that declare one).
//   - an owner's optional native Go-value adapter, through DispatchNative.
type engineOp struct {
	// method is the ze-plugin-engine:* wire method string (rpc.Method* constant).
	method string

	// BusMessage names the bus message this operation carries (static message
	// name or busMsgDynamic* sentinel). Mutually exclusive with BusExemptReason.
	BusMessage string

	// BusExemptReason states why this operation carries no bus message.
	// Mutually exclusive with BusMessage.
	BusExemptReason string

	// operatorUse says what a person who drives a plugin session may do with
	// this operation. The zero value refuses it, so an entry added without one is
	// closed to such a session (refuseOperatorOperation). A process Ze manages is
	// not judged by it.
	operatorUse operatorUse

	// cancellationScope opts a socket request into authenticated cancellation.
	// The single reader validates its owned resource and deadline before dispatch.
	// Nil preserves ordinary operations' existing request-context contract.
	cancellationScope func(*Server, *process.Process, json.RawMessage) (requestScope, error)

	// handle unmarshals params, runs the shared CORE handler, and returns the
	// value to marshal (or nil). proc is PASSED, never captured, so the entry is
	// a single package-level value with zero per-request closure allocation (R-3).
	// On failure it returns an error: an *rpc.RPCCallError carries the exact
	// detail to relay, a plain error is relayed verbatim. Both serve wrappers
	// derive the sent message from the same error, so the JSON and Direct paths
	// cannot diverge (AC-2).
	handle func(s *Server, ctx context.Context, proc *process.Process, params json.RawMessage) (any, error)

	// typedWire, when non-nil, installs this op's typed DirectBridge slot on the
	// process bridge -- the hot-path escape hatch that skips JSON marshal and
	// passes native Go values. nil means "no typed slot" (subscribe/unsubscribe,
	// route-install/route-remove), exactly matching the pre-unification coverage.
	typedWire func(s *Server, proc *process.Process, b *rpc.DirectBridge)

	// native is an owner's optional Go-value adapter. The same entry retains
	// the required raw handler and process identity for the public RPC path.
	native func(*Server, context.Context, *process.Process, any) (any, error)

	// startup is explicit for owner operations. Builtins retain the zero policy,
	// which is never admitted while configure waits for its response.
	startup EngineOperationStartup
}

// engineOps is the single source of truth for plugin->engine runtime RPCs. The
// JSON dispatch, Direct dispatch, and typed bridge wiring derive from this table.
var engineOps = []engineOp{
	{method: rpc.MethodStateGet, BusExemptReason: busExemptStateGrants, handle: (*Server).opStateGet},
	{method: rpc.MethodStatePut, BusExemptReason: busExemptStateGrants, handle: (*Server).opStatePut},
	{method: rpc.MethodStateRemove, BusExemptReason: busExemptStateGrants, handle: (*Server).opStateRemove},
	{method: rpc.MethodStateList, BusExemptReason: busExemptStateGrants, handle: (*Server).opStateList},
	{method: rpc.MethodStateIncrement, BusExemptReason: busExemptStateGrants, handle: (*Server).opStateIncrement},
	{method: rpc.MethodMetricsPublish, BusExemptReason: "acts on caller's own metric records", handle: (*Server).opMetricsPublish},
	{method: rpc.MethodReportIssue, BusExemptReason: "acts on caller's own report-bus records", handle: (*Server).opReportIssue},
	{
		method:          rpc.MethodSetExitDisposition,
		BusExemptReason: "states the caller's own exit disposition and addresses no participant",
		handle:          (*Server).opSetExitDisposition,
	},
	{
		method:            rpc.MethodUpdateRoute,
		BusMessage:        busMsgDynamicUpdateRoute,
		operatorUse:       operatorUseRunsCommand,
		handle:            (*Server).opUpdateRoute,
		native:            (*Server).nativeUpdateRoute,
		cancellationScope: updateRouteCancellationScope,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetUpdateRouteSelInstance(func(ctx context.Context, networkInstance string, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (*rpc.UpdateRouteOutput, error) {
				return s.handleUpdateRouteSelResultDirectInInstance(ctx, proc, networkInstance, sel, command, meta, sourcePolicyEpoch)
			})
		},
	},
	{
		method:            rpc.MethodDispatchCommand,
		BusMessage:        busMsgDynamicCLI,
		operatorUse:       operatorUseRunsCommand,
		handle:            (*Server).opDispatchCommand,
		cancellationScope: dispatchPeerCancellationScope,
		native:            (*Server).nativeDispatchPeerCommand,
		// Two typed slots ride this one entry, because dispatch-command has one
		// wire method and two readings of its answer: the built value a caller
		// holds whole, and the records a caller walks. The registry is keyed by
		// method, so a second entry would be a duplicate method rather than a
		// second operation.
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetDispatchCommandInstance(func(ctx context.Context, networkInstance, command string) (*rpc.DispatchCommandOutput, error) {
				return s.dispatchCommandInInstance(ctx, proc, networkInstance, command)
			})
			b.SetDispatchCommandAnswer(func(ctx context.Context, command string) (*rpc.Answer, error) {
				return s.dispatchCommandAnswer(ctx, proc, command)
			})
		},
	},
	{
		method:     rpc.MethodDispatchCommandArgs,
		BusMessage: busMsgDynamicCLI,
		handle:     (*Server).opDispatchCommandArgs,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetDispatchCommandArgsInstance(func(ctx context.Context, networkInstance, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
				return s.dispatchCommandArgsInInstance(ctx, proc, networkInstance, command, args, peer)
			})
		},
	},
	{
		// Closed to a person's session, which receives no event
		// (RefuseOperatorSubscription).
		method:     rpc.MethodSubscribeEvents,
		BusMessage: busMsgDynamicReceive,
		handle:     (*Server).opSubscribeEvents,
		// No typed slot: low-frequency, string-only. Same as before unification.
	},
	{
		method:     rpc.MethodUnsubscribeEvents,
		BusMessage: busMsgDynamicReceive,
		handle:     (*Server).opUnsubscribeEvents,
	},
	{
		method:            rpc.MethodEmitEvent,
		BusMessage:        busMsgDynamicEmit,
		handle:            (*Server).opEmitEvent,
		cancellationScope: emitEventCancellationScope,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetEmitEventInstance(func(networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error) {
				resolved, err := enforceEndpointNetworkInstance(proc, networkInstance)
				if err != nil {
					return 0, err
				}
				return s.deliverEventInInstance(proc, resolved, namespace, eventType, direction, peerAddress, event)
			})
		},
	},
	{
		method:            rpc.MethodForwardCached,
		BusMessage:        busMsgBGPUpdate,
		handle:            (*Server).opForwardCached,
		cancellationScope: forwardCachedCancellationScope,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetForwardCached(func(ctx context.Context, input rpc.ForwardCachedInput) (*rpc.CachedWriteOutput, error) {
				if err := proc.RequirePeerDeclarations(); err != nil {
					return nil, err
				}
				if err := checkEngineOpBusSend(s, proc, busMsgBGPUpdate); err != nil {
					return nil, err
				}
				return s.forwardCachedRequest(ctx, proc, input)
			})
		},
	},
	{
		method:          rpc.MethodReleaseCached,
		BusExemptReason: "releases caller's own cache holds",
		handle:          (*Server).opReleaseCached,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetReleaseCachedInstance(func(_ context.Context, networkInstance string, ids []uint64) error {
				if _, err := enforceEndpointNetworkInstance(proc, networkInstance); err != nil {
					return err
				}
				return s.releaseCached(proc, ids)
			})
		},
	},
	{
		method:            rpc.MethodRelayStoredRoute,
		BusMessage:        busMsgBGPUpdate,
		handle:            (*Server).opRelayStoredRoute,
		cancellationScope: relayStoredRouteCancellationScope,
		// proc names the sender here for the same reason opRelayStoredRoute does:
		// the Direct bridge is the in-process rail of the same RPC, so leaving it
		// unnamed would gate the forked plugin and let an in-process one through.
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetRelayStoredRoute(func(ctx context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
				if err := proc.RequirePeerDeclarations(); err != nil {
					return nil, err
				}
				if err := checkEngineOpBusSend(s, proc, busMsgBGPUpdate); err != nil {
					return nil, err
				}
				return s.relayStoredRouteRequest(ctx, proc, input)
			})
		},
	},
	{
		method:            rpc.MethodSelectRoutes,
		BusMessage:        busMsgBGPUpdate,
		handle:            (*Server).opSelectRoutes,
		cancellationScope: selectedCancellationScope,
		typedWire: func(s *Server, proc *process.Process, bridge *rpc.DirectBridge) {
			bridge.SetSelectRoutes(func(ctx context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				if err := proc.RequirePeerDeclarations(); err != nil {
					return nil, err
				}
				if err := checkEngineOpBusSend(s, proc, busMsgBGPUpdate); err != nil {
					return nil, err
				}
				return s.selectRoutes(ctx, proc, input)
			})
		},
	},
	{
		method:          rpc.MethodCancelRequest,
		BusExemptReason: "cancels caller's own pending request",
		operatorUse:     operatorUseOwnSession,
		handle:          (*Server).opCancelRequest,
	},
	{
		method:            rpc.MethodSelectRefresh,
		BusMessage:        busMsgBGPUpdate,
		handle:            (*Server).opSelectRefresh,
		native:            (*Server).selectRefreshNative,
		cancellationScope: selectedRefreshCancellationScope,
	},
	{
		method:     rpc.MethodRouteInstall,
		BusMessage: busMsgSystemRIBInstall,
		handle:     (*Server).opRouteInstall,
		// No typed slot: forked-plugin batch path, socket/Direct only.
	},
	{
		method:     rpc.MethodRouteRemove,
		BusMessage: busMsgSystemRIBInstall,
		handle:     (*Server).opRouteRemove,
	},
	{
		method:     rpc.MethodRouteMetrics,
		BusMessage: busMsgSystemRIBMetrics,
		handle:     (*Server).opRouteMetrics,
	},
	{
		method:     rpc.MethodMPLSFIBApply,
		BusMessage: busMsgMPLSFIBEntry,
		handle:     (*Server).opMPLSFIBApply,
	},
	{
		method:     rpc.MethodInjectWireRoute,
		BusMessage: busMsgBGPRaw,
		handle:     (*Server).opInjectWireRoute,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetInjectWireRouteInstance(func(networkInstance string, tableID uint32, protocol, peerKey string, updateBody []byte) error {
				if err := proc.RequirePeerDeclarations(); err != nil {
					return err
				}
				if _, err := enforceEndpointNetworkInstance(proc, networkInstance); err != nil {
					return err
				}
				if err := rpc.ValidateRouteTableID(tableID); err != nil {
					return err
				}
				if err := enforcePinnedEndpointTableID(s, proc, tableID); err != nil {
					return err
				}
				if err := checkEngineOpBusSend(s, proc, busMsgBGPRaw); err != nil {
					return err
				}
				ctx := s.Context()
				if ctx == nil {
					ctx = context.Background()
				}
				return s.injectWireRoute(ctx, tableID, protocol, peerKey, updateBody)
			})
		},
	},
	{
		method:     rpc.MethodResolveDNS,
		BusMessage: busMsgResolveDNS,
		handle:     (*Server).opResolveDNS,
		// No typed slot: a TTL-scheduled control-plane lookup, not a per-packet
		// call. Same reasoning as route-install.
	},
	{
		method:     rpc.MethodBatchValidate,
		BusMessage: busMsgBatchValidate,
		handle:     (*Server).opBatchValidate,
		// No typed manager slot: the receive-store owner may be forked. Both
		// SDK rails use this context-aware operation and the registered command.
	},
	{
		method:          rpc.MethodInteractiveOutput,
		BusExemptReason: "delivers output bytes for caller's own active interactive session",
		handle:          (*Server).opInteractiveOutput,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetInteractiveOutput(func(ctx context.Context, input rpc.InteractiveOutputInput) error {
				return s.handleInteractiveOutput(ctx, proc, input)
			})
		},
	},
	{
		method:          rpc.MethodInteractiveExit,
		BusExemptReason: "reports exit for caller's own active interactive session",
		handle:          (*Server).opInteractiveExit,
		typedWire: func(s *Server, proc *process.Process, b *rpc.DirectBridge) {
			b.SetInteractiveExit(func(ctx context.Context, input rpc.InteractiveExitInput) error {
				return s.handleInteractiveExit(ctx, proc, input)
			})
		},
	},
}

// engineOpTable indexes builtins and owner operations by method for O(1)
// lookup. Owner registration is guarded by engineOperationMu and registry.Seal.
var engineOpTable map[string]*engineOp

// Build the derived index after builtin operation values exist. A handler may
// itself query that index (cancel-request validates its target's opt-in), so a
// variable initializer would form a Go initialization cycle through handlers.
func init() { engineOpTable = buildEngineOpTable() }

func buildEngineOpTable() map[string]*engineOp {
	m := make(map[string]*engineOp, len(engineOps))
	for i := range engineOps {
		m[engineOps[i].method] = &engineOps[i]
	}
	return m
}

// lookupEngineOp returns the registered op for method, or nil if none. A nil
// result is the fail-closed signal the dispatch paths turn into "unknown method".
func lookupEngineOp(method string) *engineOp {
	engineOperationMu.RLock()
	defer engineOperationMu.RUnlock()
	return engineOpTable[method]
}

// transportCompleteResponse is implemented by response envelopes that carry an
// accepted action to the boundary responsible for delivering them.
type transportCompleteResponse interface {
	TransportComplete()
}

// recordAnswer is the op result of a command answer: the response itself,
// unprojected, so the transport writes it as a head, its records and a
// terminator instead of marshaling it into one JSON result.
//
// Every peer reads this shape. The two readings of one answer are exclusive --
// a generator payload is walked once, so the {status, data, error} projection
// and the record sequence cannot both run over the same response (Records,
// internal/component/plugin/types.go) -- so the wire carries one of them and
// this is it.
type recordAnswer struct {
	resp *plugin.Response
}

// write puts the answer sequence for id on w, one framed line at a time.
func (a *recordAnswer) write(w io.Writer, id uint64) error {
	return plugin.WriteAnswer(w, id, a.resp)
}

// TransportComplete runs the accepted lifecycle action the response carries,
// after the transport has delivered the answer. Repeated calls are harmless.
func (a *recordAnswer) TransportComplete() {
	a.resp.TransportComplete()
}

// serveEngineOpJSON runs a runtime op for the JSON socket path, writes its
// result, then completes any accepted lifecycle action. A failure that is the
// end of the plugin's engine session gets no answer (engineSessionEnded); every
// other failure is answered. Error detail is the raw message
// (rpcErrMessage), matching what serveEngineOpDirect returns so external and
// in-process callers see identical error text (AC-2).
func (s *Server) serveEngineOpJSON(proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request, op *engineOp) {
	s.serveEngineOpJSONRequest(s.Context(), proc, conn, req, op)
}

// serveEngineOpJSONRequest preserves the admitted socket request's context.
// Ordinary calls supply the same server context they used before cancellation
// opt-in; selected calls supply their authenticated connection-scoped context.
func (s *Server) serveEngineOpJSONRequest(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request, op *engineOp) {
	if err := s.gateEngineOp(proc, op); err != nil {
		releaseRequestResource(ctx)
		_ = answerEngineOpJSON(s.replyContext(), proc, conn, req, nil, err) //nolint:errcheck // Runtime reply failures are already logged by the shared wrapper.
		return
	}
	result, err := op.handle(s, withStateReadConnection(ctx, op.method, conn), proc, req.Params)
	releaseRequestResource(ctx)
	// A runtime request that the end of the plugin's engine session canceled
	// is left unanswered: the connection close that ends the session answers
	// it, as it answers every other call still pending then. An error line here
	// would hand the plugin a well-formed refusal for an ordinary stop, and a
	// plugin cannot tell that from a live engine's refusal.
	if s.engineSessionEnded(proc, err) {
		return
	}
	_ = answerEngineOpJSON(s.replyContext(), proc, conn, req, result, err) //nolint:errcheck // Runtime reply failures are already logged by the shared wrapper.
}

// engineSessionEnded reports whether err is the cancellation that the end of
// proc's engine session caused: the server is stopping, or this process
// generation is. Each is followed by the close of proc's connection
// (Server.Stop then ProcessManager.Stop, Process.Stop, Process.monitorCmd),
// with no condition in between; in process, Process.Stop also fences the
// bridge, and directCallError answers rpc.ErrBridgeClosed. Any other failure
// is answered, a refusal
// during the stop and a cancellation under a live server and process included.
func (s *Server) engineSessionEnded(proc *process.Process, err error) bool {
	if !errors.Is(err, context.Canceled) {
		return false
	}
	var serverDone <-chan struct{}
	if s.ctx != nil {
		serverDone = s.ctx.Done()
	}
	select {
	case <-serverDone:
		return true
	case <-proc.Done():
		return true
	default:
		return false
	}
}

// serveEngineOpJSONContext serves a startup request under its bounded request
// and reply context. Startup answers every failure, a cancellation included:
// the session-end rule of serveEngineOpJSON is the runtime path's. Only
// response transport or encoding failures are returned; a sent handler
// refusal succeeds.
func (s *Server) serveEngineOpJSONContext(ctx, reply context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request, op *engineOp) error {
	if err := s.gateEngineOp(proc, op); err != nil {
		return answerEngineOpJSON(reply, proc, conn, req, nil, err)
	}
	result, err := op.handle(s, withStateReadConnection(ctx, op.method, conn), proc, req.Params)
	return answerEngineOpJSON(reply, proc, conn, req, result, err)
}

// answerEngineOpJSON writes a handler's outcome as the request's answer: an
// error line, a record sequence or one result line. Runtime replies use the
// uncanceled reply context, so an answer written during a stop is still sent.
func answerEngineOpJSON(reply context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request, result any, err error) error {
	if err != nil {
		if sendErr := conn.SendError(reply, req.ID, rpcErrMessage(err)); sendErr != nil {
			logger().Debug("rpc runtime: send error failed", "plugin", proc.Name(), "error", sendErr)
			return sendErr
		}
		return nil
	}
	if completed, ok := result.(transportCompleteResponse); ok {
		defer completed.TransportComplete()
	}
	if answer, records := result.(*recordAnswer); records {
		if writeErr := answer.write(conn.AnswerWriter(reply), req.ID); writeErr != nil {
			logger().Debug("rpc runtime: write answer failed", "plugin", proc.Name(), "error", writeErr)
			return writeErr
		}
		return nil
	}
	if sendErr := conn.SendResult(reply, req.ID, result); sendErr != nil {
		logger().Debug("rpc runtime: send result failed", "plugin", proc.Name(), "error", sendErr)
		return sendErr
	}
	return nil
}

// serveEngineOpDirect runs an op for the in-process Direct path and marshals its
// result before completing any accepted lifecycle action. Errors are returned
// as *rpc.RPCCallError, matching the SDK's CallRPC protocol; an
// existing RPCCallError passes through unwrapped so its detail is not
// double-prefixed. A failure that is the end of the plugin's engine session
// answers rpc.ErrBridgeClosed instead (directCallError).
func (s *Server) serveEngineOpDirect(ctx context.Context, proc *process.Process, op *engineOp, params json.RawMessage) (json.RawMessage, error) {
	if err := s.gateEngineOp(proc, op); err != nil {
		return nil, s.directCallError(proc, err)
	}
	result, err := op.handle(s, ctx, proc, params)
	if err != nil {
		return nil, s.directCallError(proc, err)
	}
	if answer, records := result.(*recordAnswer); records {
		// This is the JSON-shaped Direct path, so its result is one marshaled
		// value and it has no line to carry a record on. Project the answer
		// instead, which is the JSON the record sequence reassembles to (AC-10
		// of spec-streaming-answer-protocol). Without this the marshal below
		// would answer `{}`: recordAnswer exports no field.
		//
		// An in-process caller that wants the records themselves takes the
		// typed answer slot rather than this path
		// (DirectBridge.DispatchCommandAnswer, pkg/plugin/rpc/bridge.go).
		result = responseToDispatchOutput(answer.resp)
	}
	return directResultResponse(result)
}

// rpcErrMessage returns the raw error detail to send on the wire. For an
// *rpc.RPCCallError it returns the bare Message (RPCCallError.Error() would
// prepend "rpc error: ", which the plugin adds again on receipt); for any other
// error it returns Error() verbatim.
func rpcErrMessage(err error) string {
	if callErr, ok := carriedCallError(err); ok && callErr.Message != "" {
		return callErr.Message
	}
	return err.Error()
}

// carriedCallError answers the RPC error whose bare detail stands for err. An
// operator error answers none, also when its cause is an RPC error: that detail is
// the cause alone, and the plugin would lose the problem, the why and the fix.
func carriedCallError(err error) (*rpc.RPCCallError, bool) {
	if _, operator := errors.AsType[*opererr.Error](err); operator {
		return nil, false
	}
	return errors.AsType[*rpc.RPCCallError](err)
}

// opUpdateRoute is the JSON-decoded handler for update-route (socket and JSON
// Direct). It delegates to handleUpdateRoute, which nativeUpdateRoute shares.
func (s *Server) opUpdateRoute(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	var input rpc.UpdateRouteInput
	if err := json.Unmarshal(params, &input); err != nil {
		s.accountRefusedRequest(proc, lookupEngineOp(rpc.MethodUpdateRoute), params)
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid update-route params: ").Err(err).String()}
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance)
	if err != nil {
		s.accountRefusedCommand(proc, updateRouteEnteredLine(&input))
		return nil, err
	}
	input.NetworkInstance = resolved
	return s.handleUpdateRoute(ctx, proc, &input)
}

// nativeUpdateRoute handles in-process update-route calls through
// DirectBridge.DispatchNative without JSON marshaling, sharing the exact
// validation, bus send gate, dispatch, and failure classification of
// opUpdateRoute.
func (s *Server) nativeUpdateRoute(ctx context.Context, proc *process.Process, value any) (any, error) {
	var input rpc.UpdateRouteInput
	switch v := value.(type) {
	case rpc.UpdateRouteInput:
		input = v
	case *rpc.UpdateRouteInput:
		if v == nil {
			return nil, errors.New("update-route input is nil; send its declared request value")
		}
		input = *v
	default:
		return nil, errors.New("update-route input has the wrong type; send its declared request value")
	}
	return s.handleUpdateRoute(ctx, proc, &input)
}

// handleUpdateRoute is the core update-route evaluator shared by opUpdateRoute
// (JSON socket + JSON Direct) and nativeUpdateRoute (typed DirectBridge).
func (s *Server) handleUpdateRoute(ctx context.Context, proc *process.Process, input *rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	// The dispatcher accounts a line it reads. A refusal before that is accounted
	// here, for a person alone.
	resolvedInstance, err := enforceEndpointNetworkInstance(proc, input.NetworkInstance)
	if err != nil {
		s.accountRefusedCommand(proc, updateRouteEnteredLine(input))
		return nil, err
	}
	input.NetworkInstance = resolvedInstance
	if err := refuseOperatorRouteFields(proc, input); err != nil {
		s.accountRefusedCommand(proc, updateRouteEnteredLine(input))
		return nil, err
	}
	sender, err := plugin.SenderOf(proc.Name()).WithDestination(input.DestinationOwner, input.DestinationSession)
	if err != nil {
		s.accountRefusedCommand(proc, updateRouteEnteredLine(input))
		return nil, err
	}
	ctx = plugin.WithOriginAdmissionID(ctx, input.OriginAdmissionID)
	peer := input.PeerSelector
	if peer == "" {
		peer = "*"
	}
	// Restrict update-route to UPDATE subcommands or borr/eorr markers before
	// checking the bus send gate (Q-T4(b)).
	dispatchCmd, err := updateRouteDispatchCommand(*input, peer)
	if err != nil {
		s.accountRefusedCommand(proc, updateRouteEnteredLine(input))
		return nil, err
	}
	cmdCtx := &dispatch.CommandContext{
		Server:            runtimeOf(s),
		Process:           proc,
		RequestContext:    ctx,
		Peer:              peer,
		Meta:              input.Meta,
		SourcePolicyEpoch: input.SourcePolicyEpoch,
		NetworkInstance:   resolvedInstance,
		// Sender names proc so BGP's target filter enforces send > to and
		// receive > from. For a person, identifyCommand makes it the operator.
		Sender: sender,
	}
	// The bgp:update / bgp:refresh gate below is the whole judgment of a plugin,
	// so its update runs under the internal identity: a send allow-list holding
	// only bgp:update works without also requiring "cli:send bgp" (Q-T4(b),
	// S36). The update of a person who drives the session is judged as theirs.
	s.identifyCommand(cmdCtx, proc, internalRPCIdentity)
	if err := checkEngineOpBusSend(s, proc, updateRouteBusMessage(*input)); err != nil {
		s.accountRefusedCommand(proc, dispatchCmd)
		return nil, err
	}
	resp, err := s.dispatcher.Dispatch(cmdCtx, dispatchCmd)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Command failure is part of the value so earlier completed counts survive
	// the framed transport. The SDK exposes it as an error with that same value.
	output := extractUpdateRouteOutput(resp, err)
	classifyBoundUpdateRouteFailure(output, input.DestinationSession, err)
	if err := output.Validate(); err != nil {
		return nil, err
	}
	return output, nil
}

// classifyBoundUpdateRouteFailure marks a retired-session refusal of a request
// bound to one destination session, so the caller can count it as a definite
// non-delivery on either transport. An unbound request can reach many
// sessions, and one retired among them says nothing about the others, so its
// failure stays unclassified. The command's error is read, never its text.
//
// A BoRR the engine refused before the End-of-RIB of its family gets a cause of
// its own, so the caller keeps the refresh and asks again. So does an offer whose
// export filter gave no answer: its route was neither sent nor withdrawn, so no
// transaction was prepared. An offer that left a held route alone has two more: an
// election owes the route or a newer write overtook it, and its source can no
// longer send it.
//
// One error can answer several of them, and the first one below wins. A session
// that retired answers nothing later. A filter that gave no answer ends the
// refresh, while the last two only keep it.
func classifyBoundUpdateRouteFailure(output *rpc.UpdateRouteOutput, destinationSession uint64, dispatchErr error) {
	if destinationSession == 0 {
		return
	}
	if output.Failure == "" {
		return
	}
	var cause rpc.UpdateRouteFailureCause
	switch {
	case errors.Is(dispatchErr, rpc.ErrTargetSessionRetired):
		cause = rpc.UpdateRouteFailureTargetRetired
	case errors.Is(dispatchErr, rpc.ErrEndOfRIBNotSent):
		cause = rpc.UpdateRouteFailureEndOfRIBNotSent
	case errors.Is(dispatchErr, rpc.ErrExportFilterUnanswered):
		cause = rpc.UpdateRouteFailureFilterUnanswered
	case errors.Is(dispatchErr, rpc.ErrRouteUnsettled):
		cause = rpc.UpdateRouteFailureUnsettled
	case errors.Is(dispatchErr, rpc.ErrRouteSourceEnded):
		cause = rpc.UpdateRouteFailureSourceEnded
	default:
		return
	}
	// No phase is true beside a cause (UpdateRouteOutput.Validate). The settlement
	// register, for one, ended with a retired Session.
	output.ReplayResult = nil
	output.FailureCause = cause
}

// opDispatchCommand is the shared handler for dispatch-command (JSON + Direct).
// Its output carries the accepted lifecycle action unchanged so the selected
// transport can complete it after response delivery.
func (s *Server) opDispatchCommand(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.DispatchCommandInput
	if err := json.Unmarshal(params, &input); err != nil {
		s.accountRefusedRequest(proc, lookupEngineOp(rpc.MethodDispatchCommand), params)
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid dispatch-command params: ").Err(err).String()}
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance)
	if err != nil {
		s.accountRefusedCommand(proc, input.Command)
		return nil, err
	}
	input.NetworkInstance = resolved
	if input.PeerBound() || input.DestinationBound() {
		return s.dispatchPeerCommand(ctx, proc, input)
	}
	resp, err := s.dispatchCommandResponseInInstance(ctx, proc, input.NetworkInstance, input.Command)
	if err != nil {
		return nil, err
	}
	return &recordAnswer{resp: resp}, nil
}

// opDispatchCommandArgs is the shared handler for dispatch-command-args.
func (s *Server) opDispatchCommandArgs(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.DispatchCommandArgsInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid dispatch-command-args params: ").Err(err).String()}
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance)
	if err != nil {
		return nil, err
	}
	input.NetworkInstance = resolved
	resp, err := s.dispatchCommandArgsResponseInInstance(ctx, proc, input.NetworkInstance, input.Command, input.Args, input.Peer)
	if err != nil {
		return nil, err
	}
	return &recordAnswer{resp: resp}, nil
}

// opSubscribeEvents is the shared handler for subscribe-events.
func (s *Server) opSubscribeEvents(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.SubscribeEventsInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid subscribe params: ").Err(err).String()}
	}
	if s.subscriptions == nil {
		return nil, &rpc.RPCCallError{Message: "subscription manager not available"}
	}
	if input.Namespace != "" && events.IsValidNamespace(input.Namespace) {
		if err := checkEngineOpBusReceive(s, proc, input.Namespace, input.Events); err != nil {
			return nil, err
		}
	}
	s.registerSubscriptions(proc, &input)
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

// opUnsubscribeEvents is the shared handler for unsubscribe-events. It ignores
// params (there are none) and clears all of the process's subscriptions.
func (s *Server) opUnsubscribeEvents(ctx context.Context, proc *process.Process, _ json.RawMessage) (any, error) {
	if s.subscriptions == nil {
		return nil, &rpc.RPCCallError{Message: "subscription manager not available"}
	}
	s.subscriptions.clearProcess(proc)
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

// opEmitEvent selects queue admission or applied completion through the shared
// emit-event handler.
func (s *Server) opEmitEvent(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	return s.emitEventApplied(ctx, proc, params)
}

// opInjectWireRoute is the JSON-codec fallback for inject-wire-route (AC-5,
// AC-51): a forked/external plugin with no typed slot reaches the route
// injector over the socket with mandatory table-id validation and VRF-pinned
// endpoint table isolation.
func (s *Server) opInjectWireRoute(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	var input rpc.InjectWireRouteInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid inject-wire-route params: ").Err(err).String()}
	}
	if _, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance); err != nil {
		return nil, err
	}
	if err := rpc.ValidateRouteTableID(input.TableID); err != nil {
		return nil, err
	}
	if err := enforcePinnedEndpointTableID(s, proc, input.TableID); err != nil {
		return nil, err
	}
	if err := s.injectWireRoute(ctx, input.TableID, input.Protocol, input.PeerKey, input.UpdateBody); err != nil {
		return nil, &rpc.RPCCallError{Message: err.Error()}
	}
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

// injectWireRoute delivers a protocol wire UPDATE for tableID to bgp-rib,
// using the in-process callback when bgp-rib runs internally and forwarding
// over the hidden plugin command when bgp-rib runs in a forked process.
func (s *Server) injectWireRoute(ctx context.Context, tableID uint32, protocol, peerKey string, updateBody []byte) error {
	if fn := rpc.GetRouteInjector(); fn != nil {
		return fn(tableID, protocol, peerKey, updateBody)
	}
	if s.dispatcher != nil {
		cmdCtx := &dispatch.CommandContext{
			Server:         runtimeOf(s),
			RequestContext: ctx,
			Sender:         plugin.EngineSender(),
		}
		var tableBuf textbuf.Buffer
		tableBuf.Uint32(tableID)
		resp, err := s.dispatcher.ForwardToPlugin(
			cmdCtx,
			"request bgp rib wire-inject",
			[]string{tableBuf.String(), protocol, peerKey, base64.StdEncoding.EncodeToString(updateBody)},
			"*",
		)
		if err != nil {
			if errors.Is(err, dispatch.ErrUnknownCommand) {
				return errors.New("inject-wire-route: no route injector registered")
			}
			return err
		}
		if resp != nil && resp.Status != plugin.StatusDone {
			if resp.Error != "" {
				return errors.New(resp.Error)
			}
			return errors.New("inject-wire-route: plugin refused route injection")
		}
		return nil
	}
	return errors.New("inject-wire-route: no route injector registered")
}

// opBatchValidate applies the existing batch RPC through its registered
// receive-store command owner. Both SDK transports reach the same handler;
// a process-local manager cannot identify a store running in another process.
func (s *Server) opBatchValidate(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.BatchValidateInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid batch-validate params: ").Err(err).String()}
	}
	if err := enforceBatchValidateNetworkInstance(proc, params, &input); err != nil {
		return nil, err
	}
	return s.dispatchBatchValidation(ctx, proc, input.Decisions)
}
