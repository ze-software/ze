// Design: docs/architecture/api/process-protocol.md -- same authenticated cached-write evaluator.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func cachedWriteOwner(ctx context.Context, proc *process.Process, owner, session uint64, deadline int64) (plugin.Sender, plugin.SelectedOwner, error) {
	if err := rpc.ValidateCachedWrite(owner, session, deadline); err != nil {
		return plugin.Sender{}, plugin.SelectedOwner{}, err
	}
	if err := ctx.Err(); err != nil {
		return plugin.Sender{}, plugin.SelectedOwner{}, err
	}
	if proc == nil {
		return plugin.Sender{}, plugin.SelectedOwner{}, errors.New("bound cached write has no authenticated process")
	}
	captured, err := proc.SelectedOwner()
	if err != nil {
		return plugin.Sender{}, plugin.SelectedOwner{}, err
	}
	sender, err := captured.Sender().WithDestination(owner, session)
	return sender, captured, err
}
func (s *Server) forwardCachedRequest(ctx context.Context, proc *process.Process, input rpc.ForwardCachedInput) (*rpc.CachedWriteOutput, error) {
	resolved, err := enforceEndpointNetworkInstance(proc, input.NetworkInstance)
	if err != nil {
		return nil, err
	}
	input.NetworkInstance = resolved
	if err := input.Validate(); err != nil {
		if proc == nil {
			return nil, err
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		// No writer was admitted, which is what the receipt says. The engine consumes
		// the IDs of a call that it refuses too (sdk.Plugin.ForwardCached).
		return rpc.CompletedCachedWrite(input.DeadlineMS, errors.Join(err, s.releaseCached(proc, input.IDs))), nil
	}
	if !input.Bound() {
		return nil, s.forwardCached(proc, input.NetworkInstance, input.IDs, input.Destinations)
	}
	if proc == nil {
		return nil, errors.New("bound forward-cached has no authenticated process; use its original connection")
	}
	owner, err := proc.SelectedOwner()
	if err != nil {
		return nil, err
	}
	bound, ok := s.reactor.(plugin.ReactorBoundForwardCoordinator)
	if !ok {
		return nil, errors.New("forward-cached reactor lacks bound completion; rebuild the BGP reactor")
	}
	limit, stop := context.WithTimeout(ctx, rpc.CancellableRequestTimeout)
	defer stop()
	work, cancel := context.WithDeadline(limit, time.UnixMilli(input.DeadlineMS))
	defer cancel()
	var result error
	if input.NetworkInstance == "" {
		result = bound.ForwardUpdatesBound(work, input.IDs, input.Targets, proc.Name(), owner.Sender(), owner)
	} else {
		scoped, ok := s.reactor.(plugin.ReactorInstanceBoundForwardCoordinator)
		if !ok {
			return nil, unscopedReactorError(rpc.MethodForwardCached, input.NetworkInstance)
		}
		result = scoped.ForwardUpdatesBoundInInstance(work, input.NetworkInstance, input.IDs, input.Targets, proc.Name(), owner.Sender(), owner)
	}
	return boundWriteReceipt(work, input.DeadlineMS, result, owner), nil
}

// boundWriteReceipt answers the receipt of a bound write that the reactor ended with
// result. The end of work is the cause of a failure and no failure of its own: the
// reactor answers without an error, also after the deadline, when every change was
// written or waits in the queue of its client, which writes it after the call.
func boundWriteReceipt(work context.Context, deadline int64, result error, owner plugin.SelectedOwner) *rpc.CachedWriteOutput {
	if result != nil {
		result = errors.Join(result, work.Err())
	}
	return rpc.CompletedCachedWrite(deadline, errors.Join(result, owner.Current()))
}

func (s *Server) relayStoredRouteRequest(ctx context.Context, proc *process.Process, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
	if err := enforceRelayStoredRoutesNetworkInstance(proc, nil, &input); err != nil {
		return nil, err
	}
	if err := input.Validate(); err != nil {
		return refusedStoredRelay(input.DeadlineMS, err)
	}
	if input.DestinationOwner == 0 {
		return nil, s.relayStoredRouteForProcess(proc, input.NetworkInstance, input.Destination, input.Routes)
	}
	sender, owner, err := cachedWriteOwner(ctx, proc, input.DestinationOwner, input.DestinationSession, input.DeadlineMS)
	if err != nil {
		return refusedStoredRelay(input.DeadlineMS, err)
	}
	bound, ok := s.reactor.(plugin.ReactorBoundForwardCoordinator)
	if !ok {
		return nil, errors.New("relay-stored-route reactor lacks bound completion; rebuild the BGP reactor")
	}
	address, err := netip.ParseAddr(input.Destination)
	if err != nil {
		return nil, err
	}
	limit, stop := context.WithTimeout(ctx, rpc.CancellableRequestTimeout)
	defer stop()
	work, cancel := context.WithDeadline(limit, time.UnixMilli(input.DeadlineMS))
	defer cancel()
	var result error
	if input.NetworkInstance == "" {
		result = bound.RelayStoredRouteBound(work, address, input.Routes, sender, owner)
	} else {
		scoped, ok := s.reactor.(plugin.ReactorInstanceBoundForwardCoordinator)
		if !ok {
			return nil, unscopedReactorError(rpc.MethodRelayStoredRoute, input.NetworkInstance)
		}
		result = scoped.RelayStoredRouteBoundInInstance(work, input.NetworkInstance, address, input.Routes, sender, owner)
	}
	return boundWriteReceipt(work, input.DeadlineMS, result, owner), nil
}

// refusedStoredRelay answers a relay that was refused before any writer was admitted. A
// request that came after its deadline gets the completion receipt, because a plain
// refusal does not tell the caller that nothing was written. Every other refusal stays
// an error.
func refusedStoredRelay(deadline int64, refusal error) (*rpc.CachedWriteOutput, error) {
	if !errors.Is(refusal, context.DeadlineExceeded) {
		return nil, refusal
	}
	return rpc.CompletedCachedWrite(deadline, refusal), nil
}

// cachedWriteScope is the cancellation scope of one bound cached write. Its handler
// answers an expired request itself.
func cachedWriteScope(proc *process.Process, deadline int64, method string) (requestScope, error) {
	if proc == nil {
		return requestScope{}, errors.New("bound cached cancellation requires its authenticated process")
	}
	if _, err := proc.SelectedOwner(); err != nil {
		return requestScope{}, err
	}
	return rpc.NewRequestCancellationScope(method, time.UnixMilli(deadline)).AnswerExpired(), nil
}

// cachedWriteCancellation validates a bound cached write by its owner and session.
func cachedWriteCancellation(proc *process.Process, owner, session uint64, deadline int64, method string) (requestScope, error) {
	if err := rpc.ValidateCachedWrite(owner, session, deadline); err != nil {
		return requestScope{}, err
	}
	if owner == 0 {
		return requestScope{}, nil
	}
	return cachedWriteScope(proc, deadline, method)
}

func forwardCachedCancellationScope(_ *Server, proc *process.Process, raw json.RawMessage) (requestScope, error) {
	var input rpc.ForwardCachedInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return requestScope{}, err
	}
	if err := input.Validate(); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return requestScope{}, err
		}
	}
	if !input.Bound() {
		return requestScope{}, nil
	}
	return cachedWriteScope(proc, input.DeadlineMS, rpc.MethodForwardCached)
}

func relayStoredRouteCancellationScope(_ *Server, proc *process.Process, raw json.RawMessage) (requestScope, error) {
	var input rpc.RelayStoredRouteInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return requestScope{}, err
	}
	if err := input.Validate(); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return requestScope{}, err
		}
	}
	return cachedWriteCancellation(proc, input.DestinationOwner, input.DestinationSession, input.DeadlineMS, rpc.MethodRelayStoredRoute)
}
