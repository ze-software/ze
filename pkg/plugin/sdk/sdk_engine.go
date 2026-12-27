// Design: docs/architecture/api/process-protocol.md — plugin-to-engine RPC methods
// Overview: sdk.go — plugin SDK core
// Related: union.go — event stream correlation using EmitEvent

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// UpdateRoute injects a route update and preserves the legacy count/error answer.
func (p *Plugin) UpdateRoute(ctx context.Context, peerSelector, command string) (uint32, uint32, error) {
	return updateRouteCounts(p.UpdateRouteResult(ctx, peerSelector, command))
}

// UpdateRouteResult returns the complete command and admission result.
func (p *Plugin) UpdateRouteResult(ctx context.Context, peerSelector, command string) (*rpc.UpdateRouteOutput, error) {
	return p.UpdateRouteWithMetaResult(ctx, peerSelector, command, nil)
}

// UpdateRouteSel is the typed-selector count/error form of UpdateRouteResult.
func (p *Plugin) UpdateRouteSel(ctx context.Context, sel *selector.Selector, command string) (uint32, uint32, error) {
	return updateRouteCounts(p.UpdateRouteSelResult(ctx, sel, command))
}

// UpdateRouteSelResult returns the full answer over the typed slot or the same
// update-route RPC when the plugin runs in another process.
func (p *Plugin) UpdateRouteSelResult(ctx context.Context, sel *selector.Selector, command string) (*rpc.UpdateRouteOutput, error) {
	return p.UpdateRouteSelWithMetaResult(ctx, sel, command, nil)
}

// UpdateRouteSelWithMeta preserves the typed-selector count/error answer.
func (p *Plugin) UpdateRouteSelWithMeta(ctx context.Context, sel *selector.Selector, command string, meta map[string]any) (uint32, uint32, error) {
	return updateRouteCounts(p.UpdateRouteSelWithMetaResult(ctx, sel, command, meta))
}

// UpdateRouteSelWithMetaResult preserves the actual typed or framed result.
func (p *Plugin) UpdateRouteSelWithMetaResult(ctx context.Context, sel *selector.Selector, command string, meta map[string]any) (*rpc.UpdateRouteOutput, error) {
	return p.UpdateRouteSelWithMetaResultInInstance(ctx, "", sel, command, meta)
}

// UpdateRouteSelWithMetaResultInInstance routes a typed-selector update to
// networkInstance ("" for default) over DirectBridge or framed JSON RPC.
func (p *Plugin) UpdateRouteSelWithMetaResultInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, command string, meta map[string]any) (*rpc.UpdateRouteOutput, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	if p.bridge != nil {
		if p.bridge.HasUpdateRouteSelResult() {
			return p.bridge.UpdateRouteSelResultInInstance(ctx, networkInstance, sel, command, meta, 0)
		}
	}
	return p.UpdateRouteRequestResult(ctx, rpc.UpdateRouteInput{
		NetworkInstance: networkInstance,
		PeerSelector:    sel.String(),
		Command:         command,
		Meta:            meta,
	})
}

// UpdateRouteWithMeta keeps the count/error contract; metadata is not authority.
func (p *Plugin) UpdateRouteWithMeta(ctx context.Context, peerSelector, command string, meta map[string]any) (uint32, uint32, error) {
	return updateRouteCounts(p.UpdateRouteWithMetaResult(ctx, peerSelector, command, meta))
}

// UpdateRouteWithMetaResult returns warnings and explicit admission facts too.
func (p *Plugin) UpdateRouteWithMetaResult(ctx context.Context, peerSelector, command string, meta map[string]any) (*rpc.UpdateRouteOutput, error) {
	return p.UpdateRouteRequestResult(ctx, rpc.UpdateRouteInput{PeerSelector: peerSelector, Command: command, Meta: meta})
}

// UpdateRouteRequest preserves received provenance and the legacy count answer.
// A retained received route MUST carry its original SourcePolicyEpoch.
func (p *Plugin) UpdateRouteRequest(ctx context.Context, input rpc.UpdateRouteInput) (uint32, uint32, error) {
	return updateRouteCounts(p.UpdateRouteRequestResult(ctx, input))
}

// UpdateRouteRequestResult returns the full result without inventing admission
// from zero counts. A partial command failure returns its result and an error;
// a transport failure returns no fabricated result. Nil/null output is missing.
func (p *Plugin) UpdateRouteRequestResult(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if err := rpc.ValidateNetworkInstance(input.NetworkInstance); err != nil {
		return nil, err
	}
	work, cancel := context.WithTimeout(ctx, rpc.CancellableRequestTimeout)
	defer cancel()
	if input.DeadlineMS > 0 {
		if deadline, _ := work.Deadline(); time.UnixMilli(input.DeadlineMS).Before(deadline) {
			cancel()
			work, cancel = context.WithDeadline(ctx, time.UnixMilli(input.DeadlineMS))
			defer cancel()
		}
	}
	deadline, _ := work.Deadline()
	input.DeadlineMS = deadline.UnixMilli()
	var output *rpc.UpdateRouteOutput
	value, handled, err := p.TryEngineNative(work, rpc.MethodUpdateRoute, input)
	if err != nil {
		return nil, updateRouteRequestError(work, err)
	}
	if handled {
		typed, valid := value.(*rpc.UpdateRouteOutput)
		if !valid {
			return nil, fmt.Errorf("%s answer has the wrong type; restart the plugin", rpc.MethodUpdateRoute)
		}
		output = typed
	} else {
		var result json.RawMessage
		if p.engineBridgeActive() {
			result, err = p.callEngineWithResult(work, rpc.MethodUpdateRoute, &input)
		} else {
			result, err = p.engineMux.CallRPCCancellable(work, rpc.MethodUpdateRoute, &input)
		}
		if err != nil {
			return nil, updateRouteRequestError(work, err)
		}
		if err := json.Unmarshal(result, &output); err != nil {
			return nil, fmt.Errorf("unmarshal update-route result: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return output, err
	}
	resultErr := output.Err()
	return output, resultErr
}

func updateRouteRequestError(work context.Context, err error) error {
	if work.Err() == nil {
		return err
	}
	if _, ok := errors.AsType[*rpc.CancellationUnsettledError](err); ok {
		return err
	}
	return work.Err()
}

func updateRouteCounts(output *rpc.UpdateRouteOutput, err error) (uint32, uint32, error) {
	if output == nil {
		return 0, 0, err
	}
	return output.Announced, output.Withdrawn, err
}

// ForwardCached forwards cached UPDATEs identified by updateIDs to the listed
// destination peers. Bypasses the update-route tokenise path (rs-fastpath-3).
//
// destinations are peer IP address strings; the engine parses them once at the
// reactor boundary and maps them to resolved peers. updateIDs must have been
// delivered to this plugin via its event subscription while CacheConsumer is
// true -- the engine acks each id for this plugin after forwarding (FIFO on
// FIFO consumers, per-entry on CacheConsumerUnordered consumers).
//
// Returns an error when the reactor cannot look up any of the updateIDs or
// the request cannot be dispatched. Individual per-destination failures are
// logged and do not fail the call.
//
// AN ERROR STILL CONSUMES THE IDS. The engine acks every id it was given
// whether it forwarded them or not: the ack is what closes the cache-consumer
// obligation, and holding an entry open because the forward was refused pins a
// pooled read buffer for minutes. So do NOT retry a failed call with the same
// ids, and do not call ReleaseCached for them afterwards -- both act on entries
// that are already gone.
func (p *Plugin) ForwardCached(ctx context.Context, input rpc.ForwardCachedInput) error {
	bound := input.Bound()
	work, cancel := ctx, context.CancelFunc(func() {})
	var err error
	if bound {
		work, cancel, err = rpc.BoundCachedWriteContext(ctx, &input.DeadlineMS)
	}
	if err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	defer cancel()
	if err := work.Err(); err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	if err := input.Validate(); err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	if p.bridge != nil {
		if p.bridge.HasForwardCached() {
			return p.bridge.ForwardCached(work, input)
		}
	}
	return p.cachedWriteCall(work, rpc.MethodForwardCached, input, bound, input.DeadlineMS)
}

func (p *Plugin) ReleaseCached(ctx context.Context, updateIDs []uint64) error {
	return p.ReleaseCachedInInstance(ctx, "", updateIDs)
}

// ReleaseCachedInInstance acks cached UPDATE IDs in networkInstance ("" for
// default) over DirectBridge or framed JSON RPC.
func (p *Plugin) ReleaseCachedInInstance(ctx context.Context, networkInstance string, updateIDs []uint64) error {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return err
	}
	if p.bridge != nil && p.bridge.HasReleaseCached() {
		return p.bridge.ReleaseCachedInInstance(ctx, networkInstance, updateIDs)
	}
	input := &rpc.ReleaseCachedInput{NetworkInstance: networkInstance, IDs: updateIDs}
	_, err := p.callEngineWithResult(ctx, rpc.MethodReleaseCached, input)
	return err
}

// RelayStoredRoute asks the engine to relay routes the plugin holds as raw wire
// bytes to one newly-established peer, through the SAME egress pipeline a live
// forward uses. spec-fixit-bgp-egress-rail-divergence.
//
// This exists because the older replay path -- emitting "update hex ... add"
// text commands -- reached the peer by a different rail than a live forward:
// it prepended the local AS BEFORE the write gate and ran only the session's
// export filters, skipping the in-process role/OTC steps. Same route, two
// transforms, so a peer establishing while an UPDATE was in flight could see
// a rewritten AS_PATH, a duplicate announce, or an unsuppressed OTC route.
// Relaying through this call gives a replayed route one egress transform.
//
// Each route carries the peer it was learned from, so the engine can apply the
// source-dependent egress decisions (prepend, role/OTC, export policy) it would
// have applied had the route been forwarded live.
//
// Returns an error when the destination cannot be resolved to an established
// peer or the request cannot be dispatched. Per-route failures are logged and
// do not fail the call.
func (p *Plugin) RelayStoredRoute(ctx context.Context, input rpc.RelayStoredRouteInput) error {
	work, cancel, err := rpc.CachedWriteContext(ctx, input.DestinationOwner, input.DestinationSession, &input.DeadlineMS)
	if err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	defer cancel()
	if err := input.Validate(); err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	if err := work.Err(); err != nil {
		return rpc.CachedWriteNotDispatched(err)
	}
	if p.bridge != nil {
		if p.bridge.HasRelayStoredRoute() {
			return p.bridge.RelayStoredRoute(work, input)
		}
	}
	return p.cachedWriteCall(work, rpc.MethodRelayStoredRoute, input, input.Bound(), input.DeadlineMS)
}

func (p *Plugin) RouteInstall(ctx context.Context, routes []rpc.RouteInstallEntry) (installed uint32, err error) {
	input := &rpc.RouteInstallInput{Routes: routes}
	result, err := p.callEngineWithResult(ctx, rpc.MethodRouteInstall, input)
	if err != nil {
		return 0, err
	}
	var out rpc.RouteInstallOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return 0, fmt.Errorf("unmarshal route-install result: %w", err)
	}
	return out.Installed, nil
}

// RouteRemove withdraws a batch of routes from the engine's Loc-RIB by their
// (protocol, family, prefix, instance, table) identity. Symmetric with RouteInstall
// for the forked route-installing path. Returns the number of routes withdrawn.
func (p *Plugin) RouteRemove(ctx context.Context, routes []rpc.RouteRemoveEntry) (removed uint32, err error) {
	input := &rpc.RouteRemoveInput{Routes: routes}
	result, err := p.callEngineWithResult(ctx, rpc.MethodRouteRemove, input)
	if err != nil {
		return 0, err
	}
	var out rpc.RouteRemoveOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return 0, fmt.Errorf("unmarshal route-remove result: %w", err)
	}
	return out.Removed, nil
}

// RouteMetrics uses the registered engine RPC on both socket and Direct rails
// to resolve next-hop distances in tableID (254 for main, 1000..1999 for VRF).
func (p *Plugin) RouteMetrics(ctx context.Context, tableID uint32, addresses []string) (*rpc.RouteMetricsOutput, error) {
	return p.RouteMetricsInInstance(ctx, "", tableID, addresses)
}

// RouteMetricsInInstance resolves next-hop distances in networkInstance ("" for
// default) and tableID over the registered engine RPC.
func (p *Plugin) RouteMetricsInInstance(ctx context.Context, networkInstance string, tableID uint32, addresses []string) (*rpc.RouteMetricsOutput, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	return p.routeMetrics(ctx, &rpc.RouteMetricsInput{NetworkInstance: networkInstance, TableID: tableID, Addresses: addresses})
}

// RouteMetricsProspective resolves each address in tableID after its matching
// proposed contribution, without installing any route. Proposals are independent.
func (p *Plugin) RouteMetricsProspective(ctx context.Context, tableID uint32, addresses []string, routes []rpc.RouteInstallEntry) (*rpc.RouteMetricsOutput, error) {
	return p.RouteMetricsProspectiveInInstance(ctx, "", tableID, addresses, routes)
}

// RouteMetricsProspectiveInInstance resolves each address in networkInstance
// ("" for default) and tableID after its matching proposed contribution.
func (p *Plugin) RouteMetricsProspectiveInInstance(ctx context.Context, networkInstance string, tableID uint32, addresses []string, routes []rpc.RouteInstallEntry) (*rpc.RouteMetricsOutput, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	if len(routes) != len(addresses) {
		return nil, fmt.Errorf("route-metrics: got %d prospective routes for %d addresses", len(routes), len(addresses))
	}
	return p.routeMetrics(ctx, &rpc.RouteMetricsInput{NetworkInstance: networkInstance, TableID: tableID, Addresses: addresses, ProspectiveRoutes: routes})
}

func (p *Plugin) routeMetrics(ctx context.Context, input *rpc.RouteMetricsInput) (*rpc.RouteMetricsOutput, error) {
	result, err := p.callEngineWithResult(ctx, rpc.MethodRouteMetrics, input)
	if err != nil {
		return nil, err
	}
	var out *rpc.RouteMetricsOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal route-metrics result: %w", err)
	}
	if out == nil {
		return nil, errors.New("route-metrics: engine returned no result")
	}
	if len(out.Distances) != len(input.Addresses) {
		return nil, fmt.Errorf("route-metrics: got %d distances for %d addresses", len(out.Distances), len(input.Addresses))
	}
	return out, nil
}

// InjectWireRoute sends raw BGP UPDATE body bytes to the RIB for tableID under
// a named protocol. Zero-copy via DirectBridge typed handler (no hex encoding)
// for in-process plugins; a forked/external plugin with no typed slot falls
// back to the JSON codec over the socket (rpc.MethodInjectWireRoute). The
// method has no ctx parameter, so the fallback uses a background context.
func (p *Plugin) InjectWireRoute(tableID uint32, protocol, peerKey string, updateBody []byte) error {
	return p.InjectWireRouteInInstance("", tableID, protocol, peerKey, updateBody)
}

// InjectWireRouteInInstance sends raw BGP UPDATE body bytes to the RIB under
// networkInstance ("" for default) and tableID over DirectBridge or framed JSON
// RPC.
func (p *Plugin) InjectWireRouteInInstance(networkInstance string, tableID uint32, protocol, peerKey string, updateBody []byte) error {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return err
	}
	if p.bridge != nil && p.bridge.HasInjectWireRoute() {
		return p.bridge.InjectWireRouteInInstance(networkInstance, tableID, protocol, peerKey, updateBody)
	}
	input := &rpc.InjectWireRouteInput{
		NetworkInstance: networkInstance,
		TableID:         tableID,
		Protocol:        protocol,
		PeerKey:         peerKey,
		UpdateBody:      updateBody,
	}
	_, err := p.callEngineWithResult(context.Background(), rpc.MethodInjectWireRoute, input)
	return err
}

// BatchValidate sends a batch of RPKI validation decisions through the
// registered engine operation (rpc.MethodBatchValidate) on both in-daemon and
// forked transports so bus send authorization applies uniformly. Only an
// isolated test DirectBridge with no DispatchRPC wired uses the legacy typed
// slot.
//
// Validators answering a received UPDATE event MUST pass the event's non-zero
// message ID (with paired PeerOwner and ConnectionID for an owned peer) so an
// early verdict can wait for route ingestion. A decision with MsgID zero
// applies only to a route already pending or installed and is otherwise dropped
// and counted in BatchValidateResult.Dropped.
func (p *Plugin) BatchValidate(ctx context.Context, decisions []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
	for i := range decisions {
		if err := rpc.ValidateNetworkInstance(decisions[i].NetworkInstance); err != nil {
			return nil, err
		}
	}
	if p.bridge != nil && p.bridge.HasBatchValidate() {
		return p.bridge.BatchValidate(decisions)
	}
	input := &rpc.BatchValidateInput{Decisions: decisions}
	result, err := p.callEngineWithResult(ctx, rpc.MethodBatchValidate, input)
	if err != nil {
		return nil, err
	}
	var out *rpc.BatchValidateResult
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("batch-validate: unmarshal result: %w", err)
	}
	if out == nil {
		return nil, errors.New("batch-validate: engine returned no result")
	}
	return out, nil
}

// ResolveDNS asks the engine to resolve name for the given DNS RR type and
// returns the records, the TTL in seconds, and the answer's response code
// spelling (NOERROR, NXDOMAIN, SERVFAIL, REFUSED).
//
// A plugin uses this instead of its own resolver so the daemon keeps ONE DNS
// cache: a second resolver would double the query load against the upstream
// server and give the two copies different views of the same TTL. There is no
// typed bridge fast path, matching route-install: this is a control-plane call
// on a TTL schedule, not a per-packet one.
//
// The status is what separates a name that does not exist from a server that
// could not answer. Both come back with no records, so a caller that programs
// state from the answer MUST branch on the status rather than on len(records).
func (p *Plugin) ResolveDNS(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error) {
	input := &rpc.ResolveDNSInput{Name: name, Type: qtype}
	result, err := p.callEngineWithResult(ctx, rpc.MethodResolveDNS, input)
	if err != nil {
		return nil, 0, "", err
	}
	var out rpc.ResolveDNSOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, 0, "", fmt.Errorf("unmarshal resolve-dns result: %w", err)
	}
	return out.Records, out.TTL, out.Status, nil
}

// DispatchCommand dispatches a command through the engine's command dispatcher
// and returns the whole answer as one value: the status the answer opens with
// and the document its records carry. This enables inter-plugin communication:
// the engine routes the command to the target plugin via longest-match registry
// lookup and returns the full structured response. Error text from the handler
// is returned as a Go error (not in data).
//
// It is the buffered sibling of DispatchCommandAnswer, which yields the same
// answer one row at a time. Both read one wire shape; this one holds the
// answer, so a caller that must bound its memory takes the other.
//
// A command that completed with a warning answers status "warning"; the
// warning text itself is what DispatchCommandResult adds.
func (p *Plugin) DispatchCommand(ctx context.Context, command string) (status string, data json.RawMessage, err error) {
	result, err := p.DispatchCommandResult(ctx, command)
	return result.Status, result.Data, err
}

// DispatchResult is the whole value a dispatched command answered with: the
// status, the document its records carry, and the lines it stated about that
// answer. Warning lines remain beside partial or failed record outcomes.
// RecordAnswer carries the original completed terminator when available;
// an interrupted answer has no completed metadata. Counts never come from JSON.
type DispatchResult struct {
	Status       string                          `json:"status"`
	Data         json.RawMessage                 `json:"data,omitempty"`
	Warnings     []string                        `json:"warnings,omitempty"`
	RecordAnswer *rpc.ExecuteCommandRecordAnswer `json:"record-answer,omitempty"`
}

// DispatchCommandResult is DispatchCommand with the warning text: it
// dispatches command through the engine's command dispatcher and returns the
// whole answer, its warning lines included. The command's own failure is the
// Go error, as for DispatchCommand.
func (p *Plugin) DispatchCommandResult(ctx context.Context, command string) (DispatchResult, error) {
	return p.DispatchCommandResultInInstance(ctx, "", command)
}

// DispatchCommandInInstance dispatches command in networkInstance ("" for
// default) through the engine's command dispatcher.
func (p *Plugin) DispatchCommandInInstance(ctx context.Context, networkInstance, command string) (status string, data json.RawMessage, err error) {
	result, err := p.DispatchCommandResultInInstance(ctx, networkInstance, command)
	return result.Status, result.Data, err
}

// DispatchCommandResultInInstance dispatches command in networkInstance ("" for
// default) over DirectBridge or framed JSON RPC and returns the whole answer.
func (p *Plugin) DispatchCommandResultInInstance(ctx context.Context, networkInstance, command string) (DispatchResult, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return DispatchResult{}, err
	}
	if p.bridge != nil && p.bridge.HasDispatchCommand() {
		out, dispatchErr := p.bridge.DispatchCommandInInstance(ctx, networkInstance, command)
		return dispatchDirectCommandResult(out, dispatchErr)
	}
	input := &rpc.DispatchCommandInput{NetworkInstance: networkInstance, Command: command}
	return p.dispatchCommandValue(ctx, rpc.MethodDispatchCommand, input, "dispatch-command")
}

// DispatchCommandArgs dispatches an exact registered command with pre-tokenized
// arguments through the engine's command dispatcher. It preserves the external
// dispatch-command API while avoiding command-string tokenization for internal data.
func (p *Plugin) DispatchCommandArgs(ctx context.Context, command string, args []string, peer string) (status string, data json.RawMessage, err error) {
	result, err := p.DispatchCommandArgsResultInInstance(ctx, "", command, args, peer)
	return result.Status, result.Data, err
}

// DispatchCommandArgsInInstance dispatches an exact registered command with
// pre-tokenized arguments in networkInstance ("" for default).
func (p *Plugin) DispatchCommandArgsInInstance(ctx context.Context, networkInstance, command string, args []string, peer string) (status string, data json.RawMessage, err error) {
	result, err := p.DispatchCommandArgsResultInInstance(ctx, networkInstance, command, args, peer)
	return result.Status, result.Data, err
}

// DispatchCommandArgsResult is DispatchCommandArgs with the warning text, as
// DispatchCommandResult is to DispatchCommand.
func (p *Plugin) DispatchCommandArgsResult(ctx context.Context, command string, args []string, peer string) (DispatchResult, error) {
	return p.DispatchCommandArgsResultInInstance(ctx, "", command, args, peer)
}

// DispatchCommandArgsResultInInstance dispatches an exact registered command
// with pre-tokenized arguments in networkInstance ("" for default) over
// DirectBridge or framed JSON RPC.
func (p *Plugin) DispatchCommandArgsResultInInstance(ctx context.Context, networkInstance, command string, args []string, peer string) (DispatchResult, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return DispatchResult{}, err
	}
	if p.bridge != nil && p.bridge.HasDispatchCommandArgs() {
		out, dispatchErr := p.bridge.DispatchCommandArgsInInstance(ctx, networkInstance, command, args, peer)
		return dispatchDirectCommandResult(out, dispatchErr)
	}
	input := &rpc.DispatchCommandArgsInput{NetworkInstance: networkInstance, Command: command, Args: args, Peer: peer}
	return p.dispatchCommandValue(ctx, rpc.MethodDispatchCommandArgs, input, "dispatch-command-args")
}

// DispatchCommandAnswer dispatches a command through the engine's command
// dispatcher and returns the answer as the engine writes it: a head stating how
// each record is read, the records the walk produced, and a terminator carrying
// the counts. The plugin sees each row as it arrives and never holds the
// collection, which is what bounds the memory of a walk over a large table.
//
// The caller MUST range over Answer.Records to its end, or stop that range
// deliberately, and MUST read Answer.Verdict, Answer.Err and Answer.Message
// after the range has returned (Answer, pkg/plugin/rpc/types.go).
//
// It replaces the single-line dispatch RESULT rather than joining it: the
// engine writes one shape for every peer, and DispatchCommand reads that same
// shape and holds it (dispatchCommandValue). The two are one answer with one
// wire and two readings, not two answers (ai/rules/no-layering.md).
func (p *Plugin) DispatchCommandAnswer(ctx context.Context, command string) (*rpc.Answer, error) {
	// The bridge replaced the pipe at Stage 5, so once it is ready it is the
	// only transport this plugin has. Ask it even when its answer slot is
	// empty: its own refusal names the missing slot, where the closed mux would
	// answer with a read error that says nothing about why.
	if p.bridge != nil && p.bridge.Ready() {
		return p.bridge.DispatchCommandAnswer(ctx, command)
	}
	return p.engineMux.CallAnswer(ctx, rpc.MethodDispatchCommand, &rpc.DispatchCommandInput{Command: command})
}

// dispatchCommandValue sends one dispatch RPC and returns the value the command
// answered with. label names the RPC in an error.
//
// On the socket the engine writes the record sequence for every peer, so this
// reads the answer and collapses it. A ready DirectBridge is an in-process call
// with no line to carry a record on, and serveEngineOpDirect hands back the
// built {status, data, error} projection instead
// (internal/component/plugin/server/dispatch_registry.go), so that transport
// keeps its own reading.
func (p *Plugin) dispatchCommandValue(ctx context.Context, method string, input any, label string) (DispatchResult, error) {
	if !p.bridgeReady() {
		answer, err := p.engineMux.CallAnswer(ctx, method, input)
		if err != nil {
			return DispatchResult{}, err
		}
		return answerValue(answer, label)
	}

	result, err := p.callEngineWithResult(ctx, method, input)
	if err != nil {
		return DispatchResult{}, err
	}
	out := new(rpc.DispatchCommandOutput)
	if unmarshalErr := json.Unmarshal(result, out); unmarshalErr != nil {
		return DispatchResult{}, fmt.Errorf("unmarshal %s result: %w", label, unmarshalErr)
	}
	return dispatchCommandResult(out, nil)
}

// bridgeReady reports whether the in-process bridge has replaced the pipe, so
// the next engine call is a function call rather than a line on the wire.
func (p *Plugin) bridgeReady() bool {
	return p.bridge != nil && p.bridge.Ready()
}

// answerValue walks answer to its end and rebuilds the value its command
// produced: the actual verdict its terminator derives, the original warning
// lines, the document its records carry, and the command's own failure as
// a Go error. label names the RPC in that error.
//
// It is the buffered reading of an answer, so it holds what the walk produced.
// A caller that must bound its memory reads Answer.Records itself.
func answerValue(answer *rpc.Answer, label string) (DispatchResult, error) {
	document, collapseErr := rpc.CollapseAnswer(answer)

	// Read after the range, never before: the range is what fills them.
	if err := answer.Err(); err != nil {
		return DispatchResult{Status: answer.Verdict(), Data: document, Warnings: answer.Warnings()}, fmt.Errorf("%s answer: %w", label, err)
	}
	if collapseErr != nil {
		return DispatchResult{}, fmt.Errorf("%s answer: %w", label, collapseErr)
	}
	// The completed record data survives failure. The terminator's actual
	// verdict, including rejected rows, decides success on both transports.
	result := DispatchResult{Status: answer.Verdict(), Data: document, Warnings: answer.Warnings()}
	metadata, metadataErr := answer.RecordAnswerMetadata()
	if metadataErr != nil {
		return result, metadataErr
	}
	metadata.DocumentAbsent = len(document) == 0
	result.RecordAnswer = metadata
	return result, answer.Failure()
}

// dispatchDirectCommandResult projects an in-process result before it completes
// the accepted action. The socket transport completes the action after writing
// its response, but DirectBridge has no transport writer to own that boundary.
func dispatchDirectCommandResult(out *rpc.DispatchCommandOutput, err error) (DispatchResult, error) {
	if out != nil {
		defer out.TransportComplete()
	}
	return dispatchCommandResult(out, err)
}

// dispatchCommandResult reads the {status, data, error, warnings} projection
// into the value a caller receives, the command's failure as its Go error.
func dispatchCommandResult(out *rpc.DispatchCommandOutput, err error) (DispatchResult, error) {
	var result DispatchResult
	if out != nil {
		if metadata := out.RecordAnswer; metadata != nil {
			if validationErr := metadata.Validate(out.Status); validationErr != nil {
				return DispatchResult{}, fmt.Errorf("dispatch-command record metadata: %w", validationErr)
			}
			if metadata.DocumentAbsent {
				if len(out.Data) != 0 {
					return DispatchResult{}, errors.New("dispatch-command record metadata declares absent data beside a document")
				}
			} else {
				if !json.Valid(out.Data) {
					return DispatchResult{}, errors.New("dispatch-command record metadata has no valid document")
				}
			}
			if out.Error != metadata.Message {
				return DispatchResult{}, errors.New("dispatch-command record metadata contradicts its error message")
			}
			if !slices.Equal(out.Warnings, metadata.Warnings) {
				return DispatchResult{}, errors.New("dispatch-command record metadata contradicts its warning lines")
			}
		}
		result = DispatchResult{Status: out.Status, Data: out.Data, Warnings: out.Warnings, RecordAnswer: out.RecordAnswer}
	}
	if err != nil {
		return result, err
	}
	if out == nil {
		return result, errors.New("dispatch-command output is absent")
	}
	if out.RecordAnswer != nil {
		return result, out.RecordAnswer.Failure()
	}
	if out.Error != "" {
		return result, errors.New(out.Error)
	}
	if out.Status == rpc.StatusError {
		return result, errors.New(rpc.AnswerFailureUnstated)
	}
	return result, nil
}

// EmitEvent pushes an event into the engine's delivery pipeline.
// The engine finds subscribers matching the namespace, event type, direction, and peer,
// then delivers the event string to each. Returns the number of subscribers reached.
func (p *Plugin) EmitEvent(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error) {
	return p.EmitEventInInstance(ctx, "", namespace, eventType, direction, peerAddress, event)
}

// EmitEventInInstance pushes an event scoped to networkInstance ("" for
// default) into the engine's delivery pipeline over DirectBridge or JSON RPC.
func (p *Plugin) EmitEventInInstance(ctx context.Context, networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error) {
	if err := rpc.ValidateNetworkInstance(networkInstance); err != nil {
		return 0, err
	}
	// Fast path: typed DirectBridge emit (no JSON serialization).
	if p.bridge != nil && p.bridge.HasEmitEvent() {
		return p.bridge.EmitEventInInstance(networkInstance, namespace, eventType, direction, peerAddress, event)
	}

	// Slow path: JSON-based RPC (external plugins or pre-startup).
	input := &rpc.EmitEventInput{
		NetworkInstance: networkInstance,
		Namespace:       namespace,
		EventType:       eventType,
		Direction:       direction,
		PeerAddress:     peerAddress,
		Event:           event,
	}
	result, err := p.callEngineWithResult(ctx, rpc.MethodEmitEvent, input)
	if err != nil {
		return 0, err
	}
	var out rpc.EmitEventOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return 0, fmt.Errorf("unmarshal emit-event result: %w", err)
	}
	return out.Delivered, nil
}

// UnsubscribeEvents stops event delivery from the engine.
func (p *Plugin) UnsubscribeEvents(ctx context.Context) error {
	return p.callEngine(ctx, rpc.MethodUnsubscribeEvents, nil)
}

// UpdateEventFormat changes this process's wire event format on the engine at
// runtime (for example, upgrading from "parsed" to "base64" when a live reload
// widens the participant's receive filter). It also updates readyFormat so
// callers before Stage 5 observe the same preference.
func (p *Plugin) UpdateEventFormat(ctx context.Context, namespace, format string) error {
	p.SetEventFormat(format)
	return p.callEngine(ctx, rpc.MethodSubscribeEvents, &rpc.SubscribeEventsInput{
		Namespace: namespace,
		Format:    format,
	})
}

// DecodeNLRI requests NLRI decoding from the engine via the plugin registry.
// The engine routes the request to the in-process decoder for the given family.
// Returns the JSON representation of the decoded NLRI.
// addPath states whether each NLRI in hex carries a 4-octet Path Identifier
// ahead of it (RFC 7911 Section 3).
// withdraw selects MP_UNREACH withdrawal semantics; callers MUST pass the
// enclosing message's action rather than infer it from hex.
func (p *Plugin) DecodeNLRI(ctx context.Context, family, hex string, addPath, withdraw bool) (json.RawMessage, error) {
	input := &rpc.DecodeNLRIInput{Family: family, Hex: hex, AddPath: addPath, Withdraw: withdraw}
	result, err := p.callEngineWithResult(ctx, "ze-plugin-engine:decode-nlri", input)
	if err != nil {
		return nil, err
	}
	var out rpc.DecodeNLRIOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal decode-nlri result: %w", err)
	}
	return out.JSON, nil
}

// EncodeNLRI requests NLRI encoding from the engine via the plugin registry.
// The engine routes the request to the in-process encoder for the given family.
// Returns hex-encoded NLRI bytes.
func (p *Plugin) EncodeNLRI(ctx context.Context, family string, args []string) (string, error) {
	input := &rpc.EncodeNLRIInput{Family: family, Args: args}
	result, err := p.callEngineWithResult(ctx, "ze-plugin-engine:encode-nlri", input)
	if err != nil {
		return "", err
	}
	var out rpc.EncodeNLRIOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return "", fmt.Errorf("unmarshal encode-nlri result: %w", err)
	}
	return out.Hex, nil
}

// DecodeMPReach requests MP_REACH_NLRI decoding from the engine.
// The engine parses the attribute value (AFI+SAFI+NH+NLRI) and returns the family,
// next-hop, and decoded NLRI. RFC 4760 Section 3.
func (p *Plugin) DecodeMPReach(ctx context.Context, hex string, addPath bool) (*rpc.DecodeMPReachOutput, error) {
	input := &rpc.DecodeMPReachInput{Hex: hex, AddPath: addPath}
	result, err := p.callEngineWithResult(ctx, "ze-plugin-engine:decode-mp-reach", input)
	if err != nil {
		return nil, err
	}
	var out rpc.DecodeMPReachOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal decode-mp-reach result: %w", err)
	}
	return &out, nil
}

// DecodeMPUnreach requests MP_UNREACH_NLRI decoding from the engine.
// The engine parses the attribute value (AFI+SAFI+Withdrawn) and returns the family
// and decoded withdrawn NLRI. RFC 4760 Section 4.
func (p *Plugin) DecodeMPUnreach(ctx context.Context, hex string, addPath bool) (*rpc.DecodeMPUnreachOutput, error) {
	input := &rpc.DecodeMPUnreachInput{Hex: hex, AddPath: addPath}
	result, err := p.callEngineWithResult(ctx, "ze-plugin-engine:decode-mp-unreach", input)
	if err != nil {
		return nil, err
	}
	var out rpc.DecodeMPUnreachOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal decode-mp-unreach result: %w", err)
	}
	return &out, nil
}

// DecodeUpdate requests full UPDATE message decoding from the engine.
// The engine parses the UPDATE body (after 19-byte BGP header) and returns
// the ze-bgp JSON representation. RFC 4271 Section 4.3.
func (p *Plugin) DecodeUpdate(ctx context.Context, hex string, addPath bool) (string, error) {
	input := &rpc.DecodeUpdateInput{Hex: hex, AddPath: addPath}
	result, err := p.callEngineWithResult(ctx, "ze-plugin-engine:decode-update", input)
	if err != nil {
		return "", err
	}
	var out rpc.DecodeUpdateOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return "", fmt.Errorf("unmarshal decode-update result: %w", err)
	}
	return out.JSON, nil
}
