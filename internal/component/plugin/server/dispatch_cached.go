// Design: docs/architecture/api/process-protocol.md — plugin RPC dispatch (rs-fastpath-3)
// Related: dispatch.go — the plugin->engine RPC switch these handlers hang off
//
// Cache-consumer fast path (rs-fastpath-3): a plugin that consumes cached UPDATEs
// forwards or releases them by id via forward-cached / release-cached, bypassing the
// update-route tokenise path. Extracted from dispatch.go to keep that file within
// the file-modularity budget.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// opForwardCached is the shared handler for forward-cached (JSON + Direct),
// registered as the engineOp for rpc.MethodForwardCached. rs-fastpath-3.
func (s *Server) opForwardCached(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.ForwardCachedInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid forward-cached params: ").Err(err).String()}
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance)
	if err != nil {
		return nil, err
	}
	input.NetworkInstance = resolved
	return s.forwardCachedRequest(ctx, proc, input)
}

func (s *Server) opReleaseCached(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.ReleaseCachedInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid release-cached params: ").Err(err).String()}
	}
	if _, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance); err != nil {
		return nil, err
	}
	if err := s.releaseCached(proc, input.IDs); err != nil {
		return nil, err
	}
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}

// opRelayStoredRoute is the shared handler for relay-stored-route (JSON +
// Direct), registered as the engineOp for rpc.MethodRelayStoredRoute.
// spec-fixit-bgp-egress-rail-divergence.
//
// proc is what names the SENDER. It used to be discarded, so the relay reached
// the reactor with no authority and any connected process could replay routes it
// supplied into any peer it named.
func (s *Server) opRelayStoredRoute(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.RelayStoredRouteInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid relay-stored-route params: ").Err(err).String()}
	}
	if err := enforceRelayStoredRoutesNetworkInstance(proc, params, &input); err != nil {
		return nil, err
	}
	return s.relayStoredRouteRequest(ctx, proc, input)
}

func (s *Server) relayStoredRouteForProcess(proc *process.Process, networkInstance, destination string, routes []rpc.StoredRoute) error {
	if proc != nil {
		if err := proc.RequirePeerDeclarations(); err != nil {
			return err
		}
	}
	return s.relayStoredRoute(procSender(proc), networkInstance, destination, routes)
}

// procSender names the process an engine op arrived from.
//
// A nil process is the zero Sender, not the operator: these ops arrive on a
// plugin's own RPC connection, so a nil one means the caller could not say who
// it was, and the send guard refuses that rather than reading it as operator
// authority (plugin.Sender, bgp/reactor/send_permission.go).
func procSender(proc *process.Process) plugin.Sender {
	if proc == nil {
		return plugin.Sender{}
	}
	return plugin.SenderOf(proc.Name())
}

// relayStoredRoute is the shared implementation of the relay-stored-route RPC.
// It parses the destination once at this boundary (as forwardCached does) and
// delegates to the reactor's forward rail, in the network instance the caller
// named: the same address can be a peer of two instances.
//
// A malformed or empty destination is an ERROR, not a dropped entry: unlike
// forward-cached (many destinations, drop the bad ones and proceed) this call
// targets exactly ONE peer, so a destination that does not parse means the whole
// replay has nowhere to go and must fail closed rather than silently relay
// nothing (ai/rules/evidence.md).
func (s *Server) relayStoredRoute(sender plugin.Sender, networkInstance, destination string, routes []rpc.StoredRoute) error {
	if len(routes) == 0 {
		return nil
	}
	rc, ok := s.reactor.(plugin.ReactorRelayCoordinator)
	if !ok {
		return errors.New("relay-stored-route: no reactor available")
	}
	addr, err := netip.ParseAddr(destination)
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("relay-stored-route: invalid destination ").Quoted(destination).Str(": ").Err(err).String())
	}
	if networkInstance == "" {
		return rc.RelayStoredRoute(addr, routes, sender)
	}
	scoped, ok := s.reactor.(plugin.ReactorInstanceRelayCoordinator)
	if !ok {
		return unscopedReactorError(rpc.MethodRelayStoredRoute, networkInstance)
	}
	return scoped.RelayStoredRouteInInstance(networkInstance, addr, routes, sender)
}

// forwardCached is the shared implementation of the forward-cached RPC. It
// parses destination strings into netip.AddrPort values and delegates to the
// reactor's ForwardUpdatesDirect cache-consumer fast path. Malformed
// destinations are logged and dropped; the remaining destinations proceed, all
// of them in networkInstance.
// rs-fastpath-3.
func (s *Server) forwardCached(proc *process.Process, networkInstance string, ids []uint64, destinations []string) error {
	if err := proc.RequirePeerDeclarations(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	rc, ok := s.reactor.(plugin.ReactorCacheCoordinator)
	if !ok {
		return errors.New("forward-cached: no reactor available")
	}
	addrPorts := parseForwardDestinations(proc.Name(), destinations)
	// proc.Name() twice, for two different questions: the cache consumer whose
	// acks are tracked, and the authority each destination's `send [ update ]`
	// grant is written against. They agree here and must not be conflated -- the
	// consumer name is empty for a non-consumer on the ForwardUpdate rail, while
	// the authority is never optional.
	if networkInstance == "" {
		return rc.ForwardUpdatesDirect(ids, addrPorts, proc.Name(), procSender(proc))
	}
	scoped, ok := s.reactor.(plugin.ReactorInstanceCacheCoordinator)
	if !ok {
		return unscopedReactorError(rpc.MethodForwardCached, networkInstance)
	}
	return scoped.ForwardUpdatesDirectInInstance(networkInstance, ids, addrPorts, proc.Name(), procSender(proc))
}

// unscopedReactorError refuses a call for a network instance the reactor cannot
// serve. Running it in the default instance would reach another peer's routes.
func unscopedReactorError(method, networkInstance string) error {
	var tb textbuf.Buffer
	return errors.New(tb.Str(method).Str(": the BGP reactor of this build does not serve network instance ").Quoted(networkInstance).
		Str("; rebuild the BGP reactor").String())
}

// releaseCached is the shared implementation of the release-cached RPC.
// rs-fastpath-3.
func (s *Server) releaseCached(proc *process.Process, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	rc, ok := s.reactor.(plugin.ReactorCacheCoordinator)
	if !ok {
		return errors.New("release-cached: no reactor available")
	}
	return rc.ReleaseUpdates(ids, proc.Name())
}

// parseForwardDestinations converts "addr" or "addr:port" strings to
// netip.AddrPort values. Malformed destinations are logged at WARN and
// dropped -- they cannot correspond to a real peer, so silently forwarding
// to "nothing" would mask caller bugs. Bare IPs produce port 0, which the
// reactor expands to every peer with that address.
//
// If the input is non-empty but EVERY entry is malformed, a summary WARN
// fires so the operator sees "all destinations dropped" as a distinct
// signal from the per-entry drops. The caller propagates the reactor's
// ErrNoDestinations back to the plugin.
//
// The plugin's request drives the bus events, so they go through the
// refusal bound (refusePluginRequest): at most one per plugin in a window,
// however many destinations or requests are malformed. The log keeps a line
// for each.
func parseForwardDestinations(plugin string, dst []string) []netip.AddrPort {
	if len(dst) == 0 {
		return nil
	}
	out := make([]netip.AddrPort, 0, len(dst))
	for _, s := range dst {
		if s == "" {
			continue
		}
		if ap, err := netip.ParseAddrPort(s); err == nil {
			out = append(out, ap)
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.AddrPortFrom(addr, 0))
			continue
		}
		logger().Warn("forward-cached: dropping malformed destination",
			"plugin", plugin, "destination", s,
			"code", diagnostic.CodeDoctorPluginRequestRefused)
		refusePluginRequest(plugin,
			"plugin "+plugin+" sent forward-cached a malformed destination "+strconv.Quote(s)+", which was dropped: a destination is an address or address:port")
	}
	if len(out) == 0 {
		logger().Warn("forward-cached: every destination was malformed, refusing to broadcast",
			"plugin", plugin, "count", len(dst),
			"code", diagnostic.CodeDoctorPluginRequestRefused)
		refusePluginRequest(plugin,
			"plugin "+plugin+" sent forward-cached only malformed destinations, so nothing was forwarded rather than broadcast")
	}
	return out
}
