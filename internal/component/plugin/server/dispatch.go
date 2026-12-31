// Design: docs/architecture/api/process-protocol.md — plugin RPC dispatch
// Overview: server.go — Server struct and lifecycle
// Related: engine_event.go — engine-side stream pub/sub fans out from deliverEvent

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// handleSingleProcessCommandsRPC handles runtime commands for an RPC-mode plugin.
// Reads plugin-initiated RPCs (update-route, subscribe, etc.) and dispatches them
// concurrently. Each request is dispatched in its own goroutine so that slow handlers
// (e.g., update-route) don't block the read loop and starve other requests.
//
// For bridge-mode plugins (internal plugins that negotiated Transport="bridge"
// during Stage 5), the SDK closes its end of the mux after the bridge switch,
// and all plugin->engine RPCs flow via DirectBridge (wired by wireBridgeDispatch).
// The mux read loop is skipped in that case -- reading it would immediately
// return ErrMuxConnClosed and incorrectly trigger cleanupProcess, causing
// Server.Wait to unblock and the daemon to shut down during startup.
func (s *Server) handleSingleProcessCommandsRPC(proc *process.Process) {
	// Cleanup MUST follow both dispatch drains: an admitted report-issue can
	// raise after the process manager removes the plugin and clears its source.
	defer s.cleanupProcess(proc)

	// The drain runs on EVERY exit path, so it is a defer rather than a step of
	// the bridge branch below. cleanupProcess is what releases
	// WaitRuntimeCleanup, and rollbackStartupProcess frees the plugin's command
	// names as soon as that returns. A path that reaches cleanupProcess without
	// draining therefore lets rollback unregister a command while a
	// plugin-to-engine call is still inside its handler.
	//
	// The nil branch below is such a path, and it is reachable rather than
	// theoretical: Stop() nils the connection (process.closeConns), so a
	// rollback that runs before this goroutine reads proc.Conn() makes conn nil
	// here. Deferring costs one call on the mux path, where StopDispatch is a
	// flag write and WaitDispatch is an uncontended WaitGroup.
	if bridge := proc.Bridge(); bridge != nil {
		defer func() {
			bridge.StopDispatch()
			bridge.WaitDispatch()
		}()
	}

	conn := proc.Conn()
	if conn == nil {
		logger().Debug("rpc runtime: no connection (startup failed?)", "plugin", proc.Name())
		return
	}

	// Bridge-mode plugins: no mux to read. Hold the WaitGroup entry until the
	// server is shutting down so Server.Wait() blocks until actual termination.
	// Plugin->engine RPCs still flow via DirectBridge independently of this.
	//
	// EngineDone is the third way out, and it is the one an in-process plugin
	// takes when it ENDS on its own. Neither of the other two fires then: the
	// server is still running, and nothing cancels the process context. Without
	// it a dead in-process plugin kept its commands, its subscriptions and its
	// installed routes registered for the life of the daemon, because
	// cleanupProcess runs on the way out of this function.
	if conn.HasBridge() {
		select {
		case <-s.ctx.Done():
		case <-proc.Done():
		case <-proc.EngineDone():
		}
		return
	}

	s.serveRuntimeRequests(proc, conn)
}

// dispatchPluginRPC handles a single plugin->engine RPC request over the socket
// (JSON) transport. It resolves the method through the unified engine-op registry
// (built-in ops), then the codec-RPC registry (decode-nlri, ...), and otherwise
// returns an explicit "unknown method" error per ze's fail-on-unknown rule. The
// serve wrapper (serveEngineOpJSON) owns the shared unmarshal/dispatch/SendResult
// plumbing so every built-in op is exactly one registry entry.
//
// Each request runs on its own goroutine, so a panic in an engine op reached
// from plugin input would end the daemon. The boundary below contains it to
// that request: the request is answered with an error and is not applied,
// while the plugin connection and its other requests carry on.
func (s *Server) dispatchPluginRPC(proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request) {
	s.dispatchPluginRPCContext(s.Context(), proc, conn, req)
}

func (s *Server) dispatchPluginRPCContext(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request) {
	defer engineOpPanics().request.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "request from plugin " + proc.Name(), MessageType: req.Method}
		},
		func(p *taskguard.Panic) {
			releaseRequestResource(ctx)
			if err := conn.SendError(s.replyContext(), req.ID, engineOpPanicMessage(req.Method, p)); err != nil {
				s.noteReplyDeliveryFailure(proc, req.Method, replyKindError, err)
			}
		},
	)

	if op := lookupEngineOp(req.Method); op != nil {
		s.serveEngineOpJSONRequest(ctx, proc, conn, req, op)
		return
	}

	// Try registered RPC handlers (codec RPCs, etc.)
	if codec, ok := s.codecFor(proc, req.Method); ok {
		s.handleCodecRPC(proc, conn, req, codec)
		return
	}

	var tb textbuf.Buffer
	if err := conn.SendError(s.replyContext(), req.ID, tb.Str("unknown method: ").Str(req.Method).String()); err != nil {
		s.noteReplyDeliveryFailure(proc, req.Method, replyKindError, err)
	}
}

const (
	replyKindError    = "error"
	replyKindResult   = "result"
	unknownPluginName = "unknown-plugin"
)

// isClosedConnErr reports whether err indicates the peer connection or pipe is
// already closed.
func isClosedConnErr(err error) bool {
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	return errors.Is(err, rpc.ErrMuxConnClosed)
}

// replySessionEnded reports whether the server is stopping, the plugin process
// has already ended, or err indicates the peer connection is closed.
func (s *Server) replySessionEnded(proc *process.Process, err error) bool {
	if ctx := s.Context(); ctx != nil {
		if ctx.Err() != nil {
			return true
		}
	}
	if proc != nil {
		if proc.PluginEnded() {
			return true
		}
	}
	return isClosedConnErr(err)
}

// pluginRestartFix builds the executable YANG restart command for pluginName,
// falling back to fixShowErrors when no plugin name is available.
func pluginRestartFix(pluginName string) string {
	if pluginName == "" {
		return fixShowErrors
	}
	var tb textbuf.Buffer
	return tb.Str("ze request plugin restart ").Str(pluginName).String()
}

// noteReplyDeliveryFailure records a failed RPC reply write to proc. When the
// server is stopping, the plugin has ended, or the connection is already closed,
// it logs only at Debug because process supervision handles teardown; when the
// plugin is still live, it warns under CodeDoctorPluginAnswerUndelivered and
// raises a rate-limited report-bus event.
func (s *Server) noteReplyDeliveryFailure(proc *process.Process, method, operation string, err error) {
	pluginName := ""
	if proc != nil {
		pluginName = proc.Name()
	}
	displayName := pluginName
	if displayName == "" {
		displayName = unknownPluginName
	}
	if s.replySessionEnded(proc, err) {
		// refuse-by-default: guards handleSingleProcessCommandsRPC -- connection closed or plugin/server stopping; process supervision reports plugin exit
		logger().Debug("rpc runtime: reply not sent to closed or stopping plugin",
			"plugin", displayName, "method", method, "operation", operation, "error", err)
		return
	}
	fix := pluginRestartFix(pluginName)
	var msg textbuf.Buffer
	msg.Str("daemon could not deliver its ").Str(operation).Str(" reply for ").Str(method).
		Str(" to live plugin ").Str(displayName).Str(": ").Err(err).
		Str("; the plugin may wait until its request times out or continue without the answer; ze raises one such event per plugin in ").
		Str(rpc.ReportRaiseWindow.String())
	logger().Warn("daemon could not deliver reply to live plugin; the plugin may wait until its request times out",
		"code", dispatch.CodeDoctorPluginAnswerUndelivered,
		"plugin", displayName,
		"method", method,
		"operation", operation,
		"error", err,
		"fix", fix)
	report.RaiseErrorFixOnce(serverEventSource, dispatch.CodeDoctorPluginAnswerUndelivered,
		fitSubject(displayName), report.FitMessage(msg.String()),
		busFix(fix, fixShowErrors), rpc.ReportRaiseWindow)
}

// responseToDispatchOutput converts a dispatcher Response to DispatchCommandOutput.
func responseToDispatchOutput(resp *plugin.Response) *rpc.DispatchCommandOutput {
	output := &rpc.DispatchCommandOutput{}
	if resp == nil {
		output.Status = plugin.StatusDone
		return output
	}
	output.OnTransportComplete(resp.TakeTransportComplete())
	if resp.Error != "" {
		// Ordinary failed built values keep their no-render behavior. A
		// completed record answer already owns its data and final outcome.
		if _, completed := resp.RecordAnswerMetadata(); !completed {
			output.Status = resp.Status
			output.Error = resp.Error
			output.Warnings = slices.Clone(resp.Warnings)
			return output
		}
	}
	if resp.Data != nil {
		encoded, err := json.Marshal(resp.Data)
		if err != nil {
			output.Status = plugin.StatusError
			var tb textbuf.Buffer
			output.Error = tb.Str("marshal response data: ").Err(err).String()
			output.Warnings = slices.Clone(resp.Warnings)
			return output
		}
		output.Data = encoded
	}
	// Marshaling consumes a streamed answer once and publishes its outcome.
	// Read the final fields only after that walk, including outranked warnings.
	output.Status = resp.Status
	output.Error = resp.Error
	output.Warnings = slices.Clone(resp.Warnings)
	output.RecordAnswer, _ = resp.RecordAnswerMetadata()
	return output
}

// parseEventString splits an event string like "update direction sent" into
// (eventType, direction). If no "direction" keyword is present, returns DirBoth.
// This mirrors the text protocol's ParseSubscription logic for RPC event strings.
func parseEventString(event string) (events.EventTypeID, events.Direction) {
	parts := strings.Fields(event)
	if len(parts) >= 3 && parts[1] == "direction" {
		return events.LookupEventTypeID(parts[0]), events.ParseDirection(parts[2])
	}
	return events.LookupEventTypeID(event), events.DirBoth
}

// registerSubscriptions registers event subscriptions for a process.
// Parses event strings (e.g. "update direction sent") into EventType + Direction.
func (s *Server) registerSubscriptions(proc *process.Process, input *rpc.SubscribeEventsInput) {
	// Resolve the namespace FIRST so a rejected block (unknown namespace) has
	// no side effects. Format/Encoding/Envelope are per-process state (last
	// writer wins); a skipped subscribe block must not silently reconfigure
	// delivery for subscriptions already registered on this process.
	nsID, namespace, ok := s.resolveSubscriptionNamespace(proc, input.Namespace)
	if !ok {
		return
	}

	if input.Format != "" {
		proc.SetFormat(input.Format)
	}
	if input.Encoding != "" {
		proc.SetEncoding(input.Encoding)
	}
	if input.Envelope {
		proc.SetEnvelope(true)
	}

	// Each selector is an independent subscription alternative. Matching
	// already returns each process once, even when its selectors overlap.
	// One nil filter preserves the empty-list default of all peers.
	for peerIndex := range max(1, len(input.Peers)) {
		var peerFilter *PeerFilter
		if len(input.Peers) > 0 {
			peerFilter = &PeerFilter{Selector: input.Peers[peerIndex]}
		}

		for _, event := range input.Events {
			// Expand "*" at registration, not on the per-event match path.
			// Bound wildcard expansion to the events admitted by the
			// participant's compiled receive filter (S5, AC-35).
			if event == "*" {
				f, _ := resolveParticipantFilter(s, proc)
				for _, et := range events.AllEventTypes()[namespace] {
					if f != nil {
						if f.ReceiveAllowNone {
							continue
						}
						var msgBuf textbuf.Buffer
						msg := msgBuf.Str(namespace).Byte(':').Str(et).String()
						rule := f.ReceiveRules[msg]
						if rule == nil {
							continue
						}
						if !rule.Allowed {
							continue
						}
					}
					s.subscriptions.Add(proc, &Subscription{
						Namespace:  nsID,
						EventType:  events.LookupEventTypeID(et),
						Direction:  events.DirBoth,
						PeerFilter: peerFilter,
					})
				}
				continue
			}
			eventType, direction := parseEventString(event)
			s.subscriptions.Add(proc, &Subscription{
				Namespace:  nsID,
				EventType:  eventType,
				Direction:  direction,
				PeerFilter: peerFilter,
			})
		}
	}

	// Both halves of every edge this process sits on are now known, which is
	// the one moment they can be compared (delivery_reconcile.go). Config load
	// precedes a plugin's declaration, so this is the later of the two
	// moments for a process that starts after the index is published, and the
	// earlier one for a process that declares before it.
	s.reconcileDelivery(proc)
}

// resolveSubscriptionNamespace validates an explicit subscription namespace
// against the unified event registry. Every subscription must carry an explicit
// namespace; an empty or unknown namespace is logged, recorded as a drop on
// proc, and skipped (ok=false) so no dead NamespaceUnknown subscription is
// registered.
func (s *Server) resolveSubscriptionNamespace(proc *process.Process, requested string) (events.NamespaceID, string, bool) {
	if requested == "" {
		logger().Warn("rpc event subscription: missing explicit namespace, skipping subscriptions",
			"plugin", proc.Name(), "code", CodeDoctorPluginSubscriptionDropped)
		proc.RecordSubscriptionDrop(process.SubscriptionDrop{Cause: process.SubscriptionDropNoDefaultNamespace})
		return events.NamespaceUnknown, "", false
	}
	if !events.IsValidNamespace(requested) {
		valid := events.ValidNamespaceNames()
		logger().Warn("rpc event subscription: unknown namespace, skipping subscriptions",
			"plugin", proc.Name(), "namespace", requested, "valid", valid,
			"code", CodeDoctorPluginSubscriptionDropped)
		proc.RecordSubscriptionDrop(process.SubscriptionDrop{
			Cause: process.SubscriptionDropUnknownNamespace, Namespace: requested,
			Detail: "valid namespaces: " + valid,
		})
		return events.NamespaceUnknown, "", false
	}
	return events.LookupNamespaceID(requested), requested, true
}

// emitEvent is the JSON wrapper for emit-event (RPC and Direct).
// Unmarshals params, delegates to deliverEvent, wraps result. The RPC
// payload arrives as a JSON string; deliverEvent handles the string->typed
// conversion for engine-side typed subscribers when the event has a
// registered payload type.
func (s *Server) emitEvent(emitter *process.Process, params json.RawMessage) (*rpc.EmitEventOutput, error) {
	var input rpc.EmitEventInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid emit-event params: ").Err(err).String()}
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(emitter, params, input.NetworkInstance)
	if err != nil {
		return nil, err
	}
	input.NetworkInstance = resolved
	return s.emitEventInput(emitter, input)
}

// emitEventInput shares the decoded queue-only producer with applied admission.
// It keeps the event body from being decoded and allocated twice.
func (s *Server) emitEventInput(emitter *process.Process, input rpc.EmitEventInput) (*rpc.EmitEventOutput, error) {
	delivered, err := s.deliverEventInInstance(emitter, input.NetworkInstance, input.Namespace, input.EventType, input.Direction, input.PeerAddress, input.Event)
	if err != nil {
		return nil, err
	}
	return &rpc.EmitEventOutput{Delivered: delivered}, nil
}

// deliverEvent is the core emit-event logic shared by JSON and typed paths
// for the default network instance.
func (s *Server) deliverEvent(emitter *process.Process, namespace, eventType, direction, peerAddress string, payload any) (int, error) {
	return s.deliverEventWithContextInInstance(context.Background(), emitter, "", namespace, eventType, direction, peerAddress, payload)
}

// deliverEventInInstance is deliverEvent scoped to networkInstance.
func (s *Server) deliverEventInInstance(emitter *process.Process, networkInstance, namespace, eventType, direction, peerAddress string, payload any) (int, error) {
	return s.deliverEventWithContextInInstance(context.Background(), emitter, networkInstance, namespace, eventType, direction, peerAddress, payload)
}

func (s *Server) deliverEventWithContext(ctx context.Context, emitter *process.Process, namespace, eventType, direction, peerAddress string, payload any) (int, error) {
	return s.deliverEventWithContextInInstance(ctx, emitter, "", namespace, eventType, direction, peerAddress, payload)
}

func (s *Server) deliverEventWithContextInInstance(ctx context.Context, emitter *process.Process, networkInstance, namespace, eventType, direction, peerAddress string, payload any) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.deliverEventCapturedInInstance(ctx, emitter, networkInstance, namespace, eventType, direction, peerAddress, payload, nil)
}

// filterProcsForInstance keeps the processes that may receive an event of
// normInstance. An event that is not confined to one instance is for the
// processes with no pin alone. It filters procs in place.
func filterProcsForInstance(procs []*process.Process, normInstance string, confined bool) []*process.Process {
	if len(procs) == 0 {
		return procs
	}
	kept := procs[:0]
	for _, proc := range procs {
		if !confined {
			if _, pinned := endpointPin(proc); pinned {
				continue
			}
		}
		if procPermittedForInstance(proc, normInstance) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// deliverEventCapturedInInstance is the same delivery producer scoped to
// networkInstance. Applied emission captures its exact process/connection and
// one buffered application result per receiver; ordinary emission keeps the
// original queue-only behavior. An event of the engine (nil emitter) that names
// no instance takes the one its payload states (events.InstancePayload).
func (s *Server) deliverEventCapturedInInstance(ctx context.Context, emitter *process.Process, networkInstance, namespace, eventType, direction, peerAddress string, payload any, capture *eventEmissionCapture) (int, error) {
	if namespace == "" || eventType == "" {
		return 0, &rpc.RPCCallError{Message: "emit-event requires namespace and event-type"}
	}
	normInstance := normalizePeerInstance(networkInstance)

	var msgBuf textbuf.Buffer
	busMsg := msgBuf.Str(namespace).Byte(':').Str(eventType).String()
	var stampedSender string
	if emitter != nil {
		if err := checkEngineOpBusSend(s, emitter, busMsg); err != nil {
			return 0, err
		}
		stampedSender = plugin.EndpointPath(emitter.Name())
		if compiled := s.DeliveryGraph().Compiled(); compiled != nil {
			if claimed, claimErr := extractClaimedSenderFromJSON(payload); claimErr == nil {
				if res, err := compiled.ResolveAuthenticatedSender(emitter.Name(), claimed); err == nil {
					if res.StampedPath != "" {
						stampedSender = res.StampedPath
					}
				}
			}
		}
	}

	// Validate event type exists in the namespace (uses canonical registry).
	if !events.IsValidEvent(namespace, eventType) {
		var tb textbuf.Buffer
		return 0, &rpc.RPCCallError{Message: tb.Str("unknown event: ").Str(namespace).Byte('/').Str(eventType).String()}
	}

	// Convert strings to typed IDs once; all internal matching uses integers.
	nsID := events.LookupNamespaceID(namespace)
	etID := events.LookupEventTypeID(eventType)
	dirID := events.ParseDirection(direction)

	// A string payload on an event with a registered payload type is
	// unmarshaled once, whoever subscribes, so typed engine subscribers
	// receive a native Go value and every emit is judged the same way.
	//
	// A typed payload that does not decode refuses the whole emit, and
	// nobody receives it: a typed subscriber drops anything but its
	// registered type, and a string-taking subscriber cannot sit on a typed
	// event, because every decoded emit hands it a value that is not a
	// string. A forked subscriber would get JSON it cannot decode either: the
	// SDK hands it the string as sent, its own handler's decode fails, and
	// nothing on the daemon's bus names the emitter that caused it. Only an
	// event with no registered type reaches the engine as the raw string.
	//
	// The decode is not gated on an engine subscriber listening. Gated, the
	// refusal depended on where the consumer ran, and a subscriber that
	// registered between the gate and the deferred dispatchEngineEvent below
	// received the undecoded string. The cost is one unmarshal per string
	// emit of a typed event, paid even when only forked subscribers listen
	// and nothing in the engine reads the decoded value. Over the connection
	// it is a second parse of a payload the RPC layer already parsed as part
	// of the request; over DirectBridge (SetEmitEvent hands the Go string
	// over, with no RPC parse) it is the only one.
	enginePayload := payload
	if raw, ok := payload.(string); ok {
		decoded, typed, err := decodeTypedPayload(namespace, eventType, raw)
		if err != nil {
			return 0, refuseUndecodedPayload(emitter, namespace, eventType, err)
		}
		if typed {
			enginePayload = decoded
		} else if stampedSender != "" {
			enginePayload = stampSenderInJSON(raw, stampedSender)
		}
	}

	// An emission scoped to a named instance is judged by that name alone.
	confined := true
	if normInstance == "" {
		var stated string
		stated, confined = events.PayloadNetworkInstance(enginePayload)
		if emitter == nil {
			normInstance = normalizePeerInstance(stated)
		}
	}

	if s.eventRing != nil {
		source := stampedSender
		if source == "" {
			if emitter != nil {
				source = emitter.Name()
			}
		}
		if source == "" {
			source = "engine"
		}
		s.eventRing.appendWithOp(namespace, eventType, source, peerAddress, direction, opid.From(ctx))
	}

	// Engine-side subscribers fire regardless of whether the plugin
	// SubscriptionManager is initialized. They are a parallel registry.
	// Deferred so engine handlers run AFTER plugin process delivery, and so
	// they fire even if a plugin subscriber panics.
	if capture == nil {
		defer s.dispatchEngineEvent(nsID, etID, enginePayload)
	}

	if s.subscriptions == nil {
		if capture != nil {
			s.dispatchEngineEvent(nsID, etID, enginePayload)
		}
		return 0, nil
	}

	// A peer-scoped event goes through the delivery graph, exactly as the seven
	// reactor entry points do (bgp/server/events.go). An emitted event is
	// peer-scoped when it carries a peer ADDRESS, which is the key the graph is
	// built on; the peer NAME is empty on this path and is not needed, because
	// PeerScopedProcs matches on the address.
	//
	// This path used to call getMatching directly, so a peer's `bus` delivery
	// rules decided nothing for the two bgp events that travel it,
	// bgp/update-rpki from bgp-rpki-decorator and bgp/rpki from bgp-rpki. It was left unfiltered because the peer name is empty, which is
	// a true statement about a field the lookup does not read.
	//
	// An event with NO peer address is not peer-scoped, no attach block can
	// describe it, and it keeps flowing to everything subscribed. That branch is
	// written out rather than reached by accident, because a graph miss and "this
	// event has no peer" must never be the same answer (ai/rules/evidence.md).
	var procs []*process.Process
	if peerAddress == "" {
		procs = filterProcsForInstance(s.subscriptions.getMatching(nsID, etID, dirID, "", ""), normInstance, confined)
		if capture != nil && slices.Contains(procs, emitter) {
			return 0, eventAppliedSelfRefusal()
		}
		if stampedSender == "" {
			compiled := s.DeliveryGraph().Compiled()
			procs = busgraph.FilterReceiversByEngineReceive(compiled, busMsg, procs)
			procs = busgraph.FilterReceiversByInboundTags(compiled, nsID, etID, payload, procs)
		} else {
			procs = busgraph.FilterReceiversByCompiledSender(s.DeliveryGraph().Compiled(), stampedSender, nsID, etID, dirID, payload, procs)
		}
	} else if g := s.DeliveryGraph(); stampedSender != "" && g.Compiled() != nil && g.Compiled().Filter(stampedSender) != nil && !g.PeerDeclaresSendInInstance(normInstance, peerAddress, nsID, etID) {
		// Endpoint-emitted peer-scoped events (such as bgp:rpki from bgp-rpki
		// and bgp:update-rpki from bgp-rpki-decorator) are sent by the endpoint,
		// not by the peer participant. Route them through the endpoint's compiled
		// bus edges while keeping each subscriber's peer filter intact.
		procs = filterProcsForInstance(s.subscriptions.getMatching(nsID, etID, dirID, peerAddress, ""), normInstance, confined)
		if capture != nil && slices.Contains(procs, emitter) {
			return 0, eventAppliedSelfRefusal()
		}
		procs = busgraph.FilterReceiversByCompiledSender(g.Compiled(), stampedSender, nsID, etID, dirID, payload, procs)
	} else {
		procs = s.PeerScopedProcsInInstance(normInstance, nsID, etID, dirID, peerAddress, "")
		if stampedSender == "" {
			procs = busgraph.FilterReceiversByInboundTags(s.DeliveryGraph().Compiled(), nsID, etID, payload, procs)
		} else {
			procs = busgraph.FilterReceiversByCompiledSender(s.DeliveryGraph().Compiled(), stampedSender, nsID, etID, dirID, payload, procs)
		}
	}
	if capture != nil {
		// A self subscriber is required work, not a subscriber silently omitted to
		// avoid a deadlock. Refuse the whole applied operation before publication.
		if slices.Contains(procs, emitter) {
			return 0, eventAppliedSelfRefusal()
		}
		defer s.dispatchEngineEvent(nsID, etID, enginePayload)
	}
	if len(procs) == 0 {
		return 0, nil
	}

	// Lazy JSON: marshal once only when at least one external subscriber
	// exists. Producers that already have JSON (plugin RPC path, or
	// json.RawMessage) skip re-marshal.
	eventJSON, err := payloadToJSON(namespace, eventType, payload)
	if err != nil {
		var tb textbuf.Buffer
		return 0, &rpc.RPCCallError{Message: tb.Str("marshal event payload: ").Err(err).String()}
	}
	if stampedSender != "" {
		eventJSON = stampSenderInJSON(eventJSON, stampedSender)
	}

	// Gap B: subscribers that opted into enveloped delivery receive the bare
	// payload wrapped with its (namespace, event) identity. Render the envelope
	// AT MOST ONCE, and only if some matching proc actually opted in, so the
	// default (no opt-in) path keeps marshaling exactly once -- byte-identical
	// to before. Subscribers that did not opt in still get eventJSON verbatim.
	var envelopeJSON string
	var envelopeBuilt bool

	delivered := 0
	for _, p := range procs {
		// Skip self-delivery to prevent loops.
		if p == emitter {
			continue
		}
		output := eventJSON
		if p.Envelope() {
			if !envelopeBuilt {
				envelopeJSON, err = buildEventEnvelope(namespace, eventType, eventJSON)
				if err != nil {
					var tb textbuf.Buffer
					return 0, &rpc.RPCCallError{Message: tb.Str("marshal event envelope: ").Err(err).String()}
				}
				envelopeBuilt = true
			}
			output = envelopeJSON
		}
		if capture != nil {
			receiver, err := capture.receiver(p)
			if err != nil {
				return delivered, err
			}
			if !p.DeliverContext(ctx, process.EventDelivery{Output: output, Result: receiver.result}) {
				return delivered, eventAppliedRefusal(p.Name(), "the captured subscriber refused queue admission", ctx.Err())
			}
			capture.receivers = append(capture.receivers, receiver)
			delivered++
			continue
		}
		if p.Deliver(process.EventDelivery{Output: output}) {
			delivered++
		}
	}

	return delivered, nil
}

// buildEventEnvelope wraps a bare event payload JSON string in an EventEnvelope
// carrying the (namespace, event) identity, marshaled to the JSON string that
// rides inside the delivered event (transparent to the deliver-event and
// deliver-batch string paths). bareJSON is a valid JSON document ("null", a
// string-passthrough, or a marshaled value), so embedding it as json.RawMessage
// re-marshals without a second decode.
func buildEventEnvelope(namespace, eventType, bareJSON string) (string, error) {
	b, err := json.Marshal(rpc.EventEnvelope{
		Namespace: namespace,
		Event:     eventType,
		Payload:   json.RawMessage(bareJSON),
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// payloadToJSON converts a bus payload into the JSON string delivered to
// plugin-process subscribers. Nil maps to "null" (signal events); an
// already-marshaled string or json.RawMessage passes through without a
// re-marshal; any other value is marshaled once.
//
// When payload is nil but the event has a registered non-signal payload
// type, this is a publisher bug (engine code emitted nil for a typed
// event); log a warn and raise doctor-internal-defect so external plugin
// processes do not silently receive "null" JSON the consumer cannot make
// sense of.
func payloadToJSON(namespace, eventType string, payload any) (string, error) {
	if payload == nil {
		if typ, isSignal := events.PayloadInfo(namespace, eventType); typ != nil && !isSignal {
			logger().Warn("eventbus: typed event emitted with nil payload, external subs will receive \"null\"",
				"namespace", namespace, "event-type", eventType, "want", typ.String(),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, namespace+" "+eventType,
				"eventbus: typed event emitted with nil payload, want "+typ.String())
		}
		return "null", nil
	}
	if s, ok := payload.(string); ok {
		return s, nil
	}
	if raw, ok := payload.(json.RawMessage); ok {
		return string(raw), nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// decodeTypedPayload inspects the event registry and unmarshals raw JSON
// into the registered Go type when one exists. typed is false, with no
// error, for an event with no registered payload type or a signal event: the
// caller hands the raw string on. For a typed event it answers the decoded
// value, or an error saying why raw is not that type (empty, or JSON that
// does not unmarshal into it). It logs and raises nothing: who sent raw
// decides whether the failure is a plugin's refused request or a defect in
// ze (refuseUndecodedPayload).
func decodeTypedPayload(namespace, eventType, raw string) (decoded any, typed bool, err error) {
	typ, isSignal := events.PayloadInfo(namespace, eventType)
	if typ == nil {
		return nil, false, nil
	}
	if isSignal {
		return nil, false, nil
	}
	if raw == "" {
		return nil, true, errors.New("the payload is empty, and the event carries a " + typ.String())
	}
	// reflect.New(T) yields *T. For payloads declared as *S, typ is *S, so
	// reflect.New(typ) gives **S and Unmarshal populates a fresh *S inside.
	// Calling Elem() once returns the *S (or S for value-typed payloads)
	// that engine subscribers expect.
	ptr := reflect.New(typ)
	if unmarshalErr := json.Unmarshal([]byte(raw), ptr.Interface()); unmarshalErr != nil {
		return nil, true, errors.New("the payload does not decode as " + typ.String() + ": " + unmarshalErr.Error())
	}
	return ptr.Elem().Interface(), true, nil
}

// engineDecodeDefects holds each event an engine emitter sent an undecodable
// typed payload for, so that defect is raised once per event, as the typed
// handles bound theirs (events.Event.Subscribe). It is bounded by the
// registered events.
var engineDecodeDefects sync.Map // "<namespace>/<event-type>" -> struct{}

// refuseUndecodedPayload answers the refusal of an emit whose typed payload
// did not decode (cause), after recording it. A plugin's payload is that
// plugin's refused request, logged at each one and raised under
// doctor-plugin-request-refused naming the plugin, at most once per window
// (refusePluginRequest), because a plugin looping on a bad emit would
// otherwise overwrite the whole error ring. Only engine code emits with no
// process, so a nil emitter's payload is a defect in ze, raised under
// doctor-internal-defect once per event.
func refuseUndecodedPayload(emitter *process.Process, namespace, eventType string, cause error) error {
	event := namespace + "/" + eventType
	if emitter == nil {
		logger().Warn("eventbus: engine emitted a typed event whose payload does not decode, dropping it",
			"namespace", namespace, "event-type", eventType, "error", cause,
			"code", diagnostic.CodeDoctorInternalDefect)
		if _, seen := engineDecodeDefects.LoadOrStore(event, struct{}{}); !seen {
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, namespace+" "+eventType,
				"eventbus: the engine emitted "+event+" and "+cause.Error()+"; nobody received it")
		}
		return &rpc.RPCCallError{Message: "emit " + event + " dropped: " + cause.Error()}
	}
	name := emitter.Name()
	logger().Warn("emit-event refused: the typed payload does not decode",
		"plugin", name, "namespace", namespace, "event-type", eventType, "error", cause,
		"code", diagnostic.CodeDoctorPluginRequestRefused)
	refusePluginRequest(name, "plugin "+name+" emitted "+event+" and "+cause.Error()+"; nobody received it")
	return &rpc.RPCCallError{Message: "emit-event " + event + " refused: " + cause.Error() +
		"; nobody received it. Send the event as the JSON of its registered type"}
}

// handleCodecRPC is a shared helper for plugin->engine codec RPCs (decode-nlri, encode-nlri).
// The codec callback unmarshals params and calls the registry; it returns the result to send
// or an error to relay back to the plugin.
func (s *Server) handleCodecRPC(proc *process.Process, conn *plugipc.PluginConn, req *rpc.Request,
	codec func(json.RawMessage) (any, error),
) {
	result, err := codec(req.Params)
	reply := s.replyContext()
	if err != nil {
		if sendErr := conn.SendError(reply, req.ID, err.Error()); sendErr != nil {
			s.noteReplyDeliveryFailure(proc, req.Method, replyKindError, sendErr)
		}
		return
	}

	if sendErr := conn.SendResult(reply, req.ID, result); sendErr != nil {
		s.noteReplyDeliveryFailure(proc, req.Method, replyKindResult, sendErr)
	}
}

// dispatchPluginRPCDirect handles a plugin→engine RPC without socket I/O.
// Used by DirectBridge for internal plugins. Returns the marshaled result JSON
// directly (not wrapped in a {"result":...} envelope). Errors are returned as
// *rpc.RPCCallError, matching the SDK's CallRPC protocol.
func (s *Server) dispatchPluginRPCDirect(ctx context.Context, proc *process.Process, method string, params json.RawMessage) (json.RawMessage, error) {
	if op := lookupEngineOp(method); op != nil {
		return s.serveEngineOpDirect(ctx, proc, op, params)
	}

	// Try registered RPC handlers (codec RPCs, etc.)
	if codec, ok := s.codecFor(proc, method); ok {
		return handleCodecRPCDirect(codec, params)
	}

	// Unknown methods get an explicit error per ze's fail-on-unknown rule
	var tb textbuf.Buffer
	return nil, &rpc.RPCCallError{Message: tb.Str("unknown method: ").Str(method).String()}
}

// handleUpdateRouteSelResultDirect handles the complete typed-selector answer
// for the default network instance.
func (s *Server) handleUpdateRouteSelResultDirect(ctx context.Context, proc *process.Process, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (*rpc.UpdateRouteOutput, error) {
	return s.handleUpdateRouteSelResultDirectInInstance(ctx, proc, "", sel, command, meta, sourcePolicyEpoch)
}

// handleUpdateRouteSelResultDirectInInstance handles the complete
// typed-selector answer scoped to networkInstance (enforcing endpoint pinning).
func (s *Server) handleUpdateRouteSelResultDirectInInstance(ctx context.Context, proc *process.Process, networkInstance string, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (*rpc.UpdateRouteOutput, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	resolvedInstance, err := enforceEndpointNetworkInstance(proc, networkInstance)
	if err != nil {
		return nil, err
	}
	if err := validateUpdateRouteSubcommand(command); err != nil {
		return nil, err
	}
	if err := checkEngineOpBusSend(s, proc, busMsgBGPUpdate); err != nil {
		return nil, err
	}
	peer := sel.String()
	cmdCtx := &dispatch.CommandContext{
		Server:            runtimeOf(s),
		Process:           proc,
		RequestContext:    ctx,
		Peer:              peer,
		Meta:              meta,
		SourcePolicyEpoch: sourcePolicyEpoch,
		NetworkInstance:   resolvedInstance,
		// Sender names proc so BGP's target filter enforces send > to and
		// receive > from.
		Sender: plugin.SenderOf(proc.Name()),
	}
	// The bgp:update bus send gate above has judged the plugin, so its update
	// runs under the internal identity: a send allow-list holding only bgp:update
	// works without also requiring "cli:send bgp" (Q-T4(b), S36). The update of a
	// person who drives the session is judged as theirs.
	s.identifyCommand(cmdCtx, proc, internalRPCIdentity)

	var tb textbuf.Buffer
	dispatchCmd := tb.Str("send bgp ").Str(peer).Byte(' ').Str(command).String()

	resp, err := s.dispatcher.Dispatch(cmdCtx, dispatchCmd)
	if err := ctx.Err(); err != nil {
		return extractUpdateRouteOutput(resp, err), err
	}
	output := extractUpdateRouteOutput(resp, err)
	if err := output.Validate(); err != nil {
		return nil, err
	}
	return output, nil
}

// extractUpdateRouteOutput preserves the command result even on partial failure.
// A warning carries its reason, never an inferred successful admission.
func extractUpdateRouteOutput(resp *plugin.Response, dispatchErr error) *rpc.UpdateRouteOutput {
	output := &rpc.UpdateRouteOutput{}
	if resp != nil {
		if result, ok := resp.Data.(*plugin.RouteResult); ok {
			if result != nil {
				output.Announced, output.Withdrawn = result.Announced, result.Withdrawn
				output.Warnings, output.Admissions = result.Warnings, result.Admissions
				output.Failure = result.Failure
				output.ReplayResult = result.ReplayResult
				output.FilterTimedOut = result.FilterTimedOut
			}
		}
		if marker, ok := resp.Data.(plugin.Map); ok {
			if last, named := marker[plugin.MarkerLastUpdateKey].(uint64); named {
				output.LastUpdateID = last
			}
		}
		output.Warnings = append(output.Warnings, resp.Warnings...)
		if resp.Status == plugin.StatusWarning {
			if data, ok := resp.Data.(plugin.Map); ok {
				if reason, ok := data["message"].(string); ok {
					if reason != "" {
						output.Warnings = append(output.Warnings, reason)
					}
				}
			}
		}
		if resp.Error != "" {
			output.Failure = resp.Error
		}
		if resp.Status == plugin.StatusError {
			if output.Failure == "" {
				output.Failure = "update-route command failed without a reason"
			}
		}
	}
	if dispatchErr != nil {
		if !errors.Is(dispatchErr, ErrSilent) {
			output.Failure = dispatchErr.Error()
		}
	}
	return output
}

// internalRPCIdentity is the reserved username wrapHandler injects for a trusted
// in-process RPC call that carries no plugin identity (spec-fixit-authz-admin-
// fallthrough O-4). It is un-typeable, so no authenticated user can present it;
// authz.Store.Authorize grants it as a trusted internal caller because it names
// no bus participant.
const internalRPCIdentity = aaa.ReservedInternalRPCIdentity

// internalPluginIdentity builds the reserved username the engine injects when a
// plugin that Ze manages dispatches a CLI command. authz.Store.authorize evaluates
// this identity against the endpoint's compiled bus command profile
// (aaa.PluginCommandProfile), failing closed when no profile admits the command.
// The endpoint name is kept after the reserved prefix for the profile lookup, the
// audit log and the refusal messages. Nothing under this identity goes to a
// TACACS+ server, neither a request nor an accounting record
// (aaa.IsInternalCaller), so a command that a person gives MUST NOT run under it
// (identifyCommand).
func internalPluginIdentity(pluginName string) string {
	var tb textbuf.Buffer
	return tb.Str(aaa.ReservedInternalPluginPrefix).Str(pluginName).String()
}

// dispatchCommandArgs is the core dispatch-command-args logic shared by JSON and typed paths.
// It routes an exact registered plugin command with pre-tokenized args, avoiding
// command-string tokenization for runtime data while preserving dispatch-command output.
func (s *Server) dispatchCommandArgs(ctx context.Context, proc *process.Process, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
	return s.dispatchCommandArgsInInstance(ctx, proc, "", command, args, peer)
}

// dispatchCommandArgsInInstance is dispatchCommandArgs scoped to networkInstance.
func (s *Server) dispatchCommandArgsInInstance(ctx context.Context, proc *process.Process, networkInstance, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
	resp, err := s.dispatchCommandArgsResponseInInstance(ctx, proc, networkInstance, command, args, peer)
	if err != nil && resp == nil {
		return nil, err
	}
	return responseToDispatchOutput(resp), err
}

func (s *Server) dispatchCommandArgsResponseInInstance(ctx context.Context, proc *process.Process, networkInstance, command string, args []string, peer string) (*plugin.Response, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	resolvedInstance, err := enforceEndpointNetworkInstance(proc, networkInstance)
	if err != nil {
		return nil, err
	}
	// The bare command is what the bus permission of the plugin names, what the
	// authorizer judges first and what runs. full is what is accounted.
	named := command
	command, instance := dispatch.SplitInstanceName(command)
	matchMsg, reportMsg := cliMessagesForCommandArgs(command, args)
	if peer == "" {
		peer = "*"
	}
	cmdCtx := &dispatch.CommandContext{
		Server:              runtimeOf(s),
		Process:             proc,
		RequestContext:      ctx,
		Peer:                peer,
		Sender:              plugin.SenderOf(proc.Name()),
		BusCLIMessage:       matchMsg,
		BusCLIReportMessage: reportMsg,
		Instance:            instance,
		NetworkInstance:     resolvedInstance,
	}
	s.identifyCommand(cmdCtx, proc, internalPluginIdentity(proc.Name()))
	// This form passes no Dispatch, so it tells the command of a refusal itself,
	// with the words of the command and never an argument.
	handedOn, refusedAs := false, dispatch.RefusalAuthorization
	defer func() {
		if !handedOn {
			s.dispatcher.ReportRefusedLine(cmdCtx, named, refusedAs)
		}
	}()
	if err := checkEngineOpBusSendCLI(s, proc, matchMsg, reportMsg); err != nil {
		return nil, err
	}
	// ForwardToPlugin finds the command without regard to case, so accounting
	// and authorization read it as it is registered, as on a line Dispatch read.
	if s.dispatcher != nil {
		command = s.dispatcher.CommandSpelling(command)
	}
	full := dispatch.InstanceCommandName(command, instance)
	// The typed path bypasses Dispatch. Only the accounting copy is rendered;
	// policy and forwarding continue to receive the original argument slice.
	if s.dispatcher != nil {
		defer s.dispatcher.BeginAccountingArgs(cmdCtx, full, args, peer)()
	}

	if s.dispatcher != nil && !s.dispatcher.IsAuthorizedCommandArgs(cmdCtx, full, args, peer, false) {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  dispatch.UnauthorizedError(aaa.CanonicalCommand(full, args, peer)),
		}, dispatch.ErrUnauthorized
	}
	if refusal := s.dispatcher.InstanceRefusal(cmdCtx, instance, command, aaa.CanonicalCommand(command, args, "")); refusal != nil {
		refusedAs = dispatch.RefusalLine
		refused := config.DisplayCommand(aaa.CanonicalCommand(full, args, peer))
		logger().Error("dispatch-command-args refused", "plugin", proc.Name(), "command", refused, "error", refusal,
			"code", diagnostic.CodeDoctorPluginRequestRefused)
		refusePluginRequest(proc.Name(),
			"dispatch-command-args failed for plugin "+proc.Name()+", which ran "+strconv.Quote(refused)+": "+refusal.Error())
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	// ForwardToPlugin runs a plugin's command alone. One that names a builtin is
	// refused there, because this place cannot run it.
	refusedAs = dispatch.RefusalEndpoint
	handedOn = s.dispatcher.Registry().Lookup(command) != nil

	resp, dispatchErr := s.dispatcher.ForwardToPlugin(cmdCtx, command, args, peer)
	if dispatchErr != nil {
		if errors.Is(dispatchErr, ErrSilent) {
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
		authInput := config.DisplayCommand(aaa.CanonicalCommand(full, args, peer))
		if s.ctx.Err() != nil {
			logger().Debug("dispatch-command-args failed (shutting down)", "plugin", proc.Name(), "command", authInput, "error", dispatchErr)
		} else {
			logger().Error("dispatch-command-args failed", "plugin", proc.Name(), "command", authInput, "error", dispatchErr,
				"code", diagnostic.CodeDoctorPluginRequestRefused)
			refusePluginRequest(proc.Name(),
				"dispatch-command-args failed for plugin "+proc.Name()+", which ran "+strconv.Quote(authInput)+": "+dispatchErr.Error())
		}
		return nil, dispatchErr
	}

	return resp, nil
}

// dispatchCommand is the shared dispatch-command producer for socket and
// DirectBridge transports. The returned output retains any accepted lifecycle
// action until the consuming transport completes delivery.
func (s *Server) dispatchCommand(ctx context.Context, proc *process.Process, command string) (*rpc.DispatchCommandOutput, error) {
	return s.dispatchCommandInInstance(ctx, proc, "", command)
}

// dispatchCommandInInstance is dispatchCommand scoped to networkInstance.
func (s *Server) dispatchCommandInInstance(ctx context.Context, proc *process.Process, networkInstance, command string) (*rpc.DispatchCommandOutput, error) {
	resp, err := s.dispatchCommandResponseInInstance(ctx, proc, networkInstance, command)
	if err != nil && resp == nil {
		return nil, err
	}
	return responseToDispatchOutput(resp), err
}

// dispatchCommandAnswer is the answer-returning dispatch-command producer for
// the DirectBridge transport. It hands back the answer itself -- the head, the
// records the walk produced and the terminator -- so an in-process plugin reads
// the rows one at a time exactly as a plugin on the socket does (AC-7 of
// spec-record-answers-1-sdk-path).
//
// The accepted lifecycle action the response carries is completed once the
// answer is built. AnswerFor has walked the generator by then, so the rows are
// already the caller's and nothing the action tears down can change them. That
// is the same boundary the socket keeps, where the action runs after the whole
// sequence is written (serveEngineOpJSON, dispatch_registry.go).
func (s *Server) dispatchCommandAnswer(ctx context.Context, proc *process.Process, command string) (*rpc.Answer, error) {
	resp, err := s.dispatchCommandResponseInInstance(ctx, proc, "", command)
	if err != nil {
		return nil, err
	}
	answer, answerErr := plugin.AnswerFor(resp)
	if answerErr != nil {
		return nil, answerErr
	}
	resp.TransportComplete()
	return answer, nil
}

func (s *Server) dispatchCommandResponseInInstance(ctx context.Context, proc *process.Process, networkInstance, command string) (*plugin.Response, error) {
	return s.dispatchCommandPeerResponseInInstance(ctx, proc, networkInstance, command, 0, 0, 0, 0)
}

func (s *Server) dispatchCommandPeerResponseInInstance(ctx context.Context, proc *process.Process, networkInstance, command string, owner, connection, destinationOwner, destinationSession uint64) (*plugin.Response, error) {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return nil, err
	}
	resolvedInstance, err := enforceEndpointNetworkInstance(proc, networkInstance)
	if err != nil {
		return nil, err
	}
	bound := owner != 0 || connection != 0 || destinationOwner != 0 || destinationSession != 0
	if err := refuseOperatorBoundCommand(proc, bound); err != nil {
		s.accountRefusedCommand(proc, command)
		return nil, err
	}
	// A bus permission names the bare command of an instance form.
	bare, _ := dispatch.SplitInstanceLine(command)
	cliMsg := busCLIPrefix + normalizeBusCommandPath(bare)
	sender := plugin.SenderOf(proc.Name())
	if err := checkEngineOpBusSend(s, proc, cliMsg); err != nil {
		// The line never reaches Dispatch, which reports every later refusal.
		refusedCtx := &dispatch.CommandContext{
			Process:        proc,
			RequestContext: ctx,
			Sender:         sender,
		}
		s.identifyCommand(refusedCtx, proc, internalPluginIdentity(proc.Name()))
		s.accountRefusedCommand(proc, command)
		s.dispatcher.ReportRefusedLine(refusedCtx, command, dispatch.RefusalAuthorization)
		return nil, err
	}
	if destinationOwner != 0 {
		var err error
		sender, err = sender.WithDestination(destinationOwner, destinationSession)
		if err != nil {
			s.accountRefusedCommand(proc, command)
			return nil, err
		}
	}
	cmdCtx := &dispatch.CommandContext{
		Server:              runtimeOf(s),
		Process:             proc,
		RequestContext:      ctx,
		PeerOwner:           owner,
		ConnectionID:        connection,
		Sender:              sender,
		BusCLIMessage:       cliMsg,
		BusCLIReportMessage: cliMsg,
		NetworkInstance:     resolvedInstance,
	}
	s.identifyCommand(cmdCtx, proc, internalPluginIdentity(proc.Name()))

	resp, dispatchErr := s.dispatcher.Dispatch(cmdCtx, command)
	if dispatchErr != nil {
		if errors.Is(dispatchErr, ErrSilent) {
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
		command = config.DisplayCommand(command)
		if s.ctx.Err() != nil {
			logger().Debug("dispatch-command failed (shutting down)", "plugin", proc.Name(), "command", command, "error", dispatchErr)
		} else {
			logger().Error("dispatch-command failed", "plugin", proc.Name(), "command", command, "error", dispatchErr,
				"code", diagnostic.CodeDoctorPluginRequestRefused)
			refusePluginRequest(proc.Name(),
				"dispatch-command failed for plugin "+proc.Name()+", which ran "+strconv.Quote(command)+": "+dispatchErr.Error())
		}
		return nil, dispatchErr
	}

	return resp, nil
}

// handleCodecRPCDirect handles codec RPCs without socket I/O.
// Returns marshaled result JSON on success, or *rpc.RPCCallError on failure.
func handleCodecRPCDirect(codec func(json.RawMessage) (any, error), params json.RawMessage) (json.RawMessage, error) {
	result, err := codec(params)
	if err != nil {
		return nil, &rpc.RPCCallError{Message: err.Error()}
	}
	return directResultResponse(result)
}

// directResultResponse marshals data to JSON and then completes any lifecycle
// action carried by the result. It returns nil for nil data.
func directResultResponse(data any) (json.RawMessage, error) {
	if completed, ok := data.(transportCompleteResponse); ok {
		defer completed.TransportComplete()
	}
	if data == nil {
		return nil, nil
	}
	result, err := json.Marshal(data)
	if err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("marshal result: ").Err(err).String()}
	}
	return result, nil
}

// wireBridgeDispatch sets up the DirectBridge for an internal plugin's process
// after the 5-stage startup completes. The generic DispatchRPC handler covers
// every registered op via dispatchPluginRPCDirect (JSON-shaped fallback); the
// typed fast-path slots that skip JSON entirely are installed by iterating the
// engine-op registry and invoking each entry's typedWire descriptor, so the
// slot set derives from the same table as the JSON and Direct paths -- no
// hand-written Set* list to drift (AC-3).
func (s *Server) wireBridgeDispatch(proc *process.Process) {
	b := proc.Bridge()
	if b == nil {
		return
	}
	conn := proc.Conn()
	b.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		return s.dispatchPluginRPCDirect(withStateReadConnection(ctx, method, conn), proc, method, params)
	})
	b.SetDispatchNative(func(ctx context.Context, method string, input any) (any, bool, error) {
		return s.dispatchPluginRPCNative(ctx, proc, method, input)
	})

	// Typed fast paths: skip JSON marshal/unmarshal, delegate to shared core
	// methods. Only ops that declare a typedWire descriptor get a native slot;
	// the rest (subscribe/unsubscribe, route-install/route-remove) intentionally
	// have none and fall through to the generic DispatchRPC handler above.
	for _, op := range allEngineOps() {
		if op.typedWire != nil {
			op.typedWire(s, proc, b)
		}
	}
}

// cleanupProcess handles cleanup when a process exits. The caller MUST stop
// dispatch admission and join admitted calls first. A replacement MUST wait
// for this generation's runtime cleanup before it registers name-owned state.
func (s *Server) cleanupProcess(proc *process.Process) {
	proc.RunRuntimeCleanupOnce(func() {
		// Unregister all commands and cancel pending requests from this process.
		if s.dispatcher != nil {
			s.dispatcher.Registry().UnregisterAll(proc)
			s.dispatcher.Pending().CancelAll(proc)
		}
		if sessions := s.Sessions(); sessions != nil {
			sessions.UnregisterDynamicPluginInteractive(proc.Name())
			sessions.EndPluginSessions(proc.Name())
		}

		// Clear all subscriptions for this process.
		if s.subscriptions != nil {
			s.subscriptions.clearProcess(proc)
		}

		// Remove cache consumer tracking for this plugin.
		// UnregisterConsumer decrements pending counts for unacked entries
		// so they can be evicted instead of leaking.
		if proc.IsCacheConsumer() && s.reactor != nil {
			s.reactor.UnregisterCacheConsumer(proc.Name())
		}

		// Withdraw any routes this plugin installed into the engine Loc-RIB via the
		// route-install RPC (AC-8): a forked OSPF/IS-IS that dies without withdrawing
		// must not leave stale routes in the kernel.
		s.withdrawPluginRoutes(proc.Name())

		// The manager can clear the source before an admitted report-issue
		// finishes. Clear its warnings after the drain, then forget its rate
		// window. Historical error events remain on the report bus.
		report.ClearSource(proc.Name())
		s.forgetPluginReports(proc.Name())

		s.emitParticipantExit(proc)

		s.runProcessGenerationCleanups(proc)
		dispatch.RunPluginCleanupHooks(proc.Name())
	})
	// RunRuntimeCleanupOnce closes proc's cleanup-done channel before returning.
	// Probing lateCleanups here clears CleanupOwed on any stop record for this
	// plugin and refreshes doctor-plugin-stopped on the bus immediately, with no
	// extra goroutine.
	s.cleanupOwed(proc.Name())
}

// emitParticipantExit tells bus subscribers that proc's endpoint exited, so
// each releases what it holds for that endpoint (bgp-watchdog withdraws the
// routes the endpoint gave it). Two ends are not an exit and send nothing: an
// endpoint whose effective exit disposition keeps its originated state across
// exit (operator on-exit keep, or a runtime set-exit-disposition keep when no
// on-exit leaf was written), and the whole-daemon teardown, where the daemon
// closes every plugin and the routing protocols end their own sessions. A
// subscriber told then would withdraw routes from peers that are about to
// receive the session's own end.
func (s *Server) emitParticipantExit(proc *process.Process) {
	if proc.KeepsOnExit() {
		return
	}
	if s.TearingDown() {
		return
	}
	name := proc.Name()
	if name == "" {
		return
	}
	if _, err := s.EmitEngineEvent(events.NamespaceBus, events.EventParticipantExit, events.ParticipantExitEvent{
		Type:        events.MessageParticipantExit,
		Endpoint:    name,
		Participant: plugin.EndpointPath(name),
	}); err != nil {
		logger().Warn("participant-exit lifecycle event failed", "endpoint", name, "error", err, "code", CodeDoctorPluginDeliveryDisagreement)
	}
}

// HasEventSubscribers reports whether any plugin subscription or in-process
// engine handler currently listens for (namespace, eventType).
// Safe for concurrent use.
func (s *Server) HasEventSubscribers(namespace, eventType string) bool {
	if s == nil {
		return false
	}
	nsID := events.LookupNamespaceID(namespace)
	if nsID == events.NamespaceUnknown {
		return false
	}
	etID := events.LookupEventTypeID(eventType)
	if etID == events.EventTypeUnknown {
		return false
	}
	if s.engineSubscribers != nil {
		s.engineSubscribers.mu.RLock()
		hasEngine := len(s.engineSubscribers.handlers[engineSubKey{Namespace: nsID, EventType: etID}]) > 0
		s.engineSubscribers.mu.RUnlock()
		if hasEngine {
			return true
		}
	}
	if s.subscriptions != nil {
		s.subscriptions.mu.RLock()
		for _, subs := range s.subscriptions.subscriptions {
			for _, sub := range subs {
				if sub.Namespace != nsID {
					continue
				}
				if sub.EventType != etID {
					continue
				}
				s.subscriptions.mu.RUnlock()
				return true
			}
		}
		s.subscriptions.mu.RUnlock()
	}
	return false
}
