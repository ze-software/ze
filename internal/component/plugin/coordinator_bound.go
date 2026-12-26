// Design: docs/architecture/api/process-protocol.md -- captured legacy replay.
package plugin

import (
	"context"
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (c *Coordinator) boundForwardReactor() (ReactorBoundForwardCoordinator, error) {
	reactor := c.getReactor()
	if reactor == nil {
		return nil, ErrNoReactor
	}
	bound, ok := reactor.(ReactorBoundForwardCoordinator)
	if !ok {
		return nil, errors.New("reactor has no bound forwarding contract; rebuild the BGP reactor")
	}
	return bound, nil
}

// ForwardUpdatesBound forwards cached UPDATEs to bound destinations in the
// default network instance.
func (c *Coordinator) ForwardUpdatesBound(ctx context.Context, ids []uint64, destinations []rpc.ForwardTarget, name string, sender Sender, owner SelectedOwner) error {
	return c.ForwardUpdatesBoundInInstance(ctx, "", ids, destinations, name, sender, owner)
}

// ForwardUpdatesBoundInInstance forwards cached UPDATEs to bound destinations
// within networkInstance.
func (c *Coordinator) ForwardUpdatesBoundInInstance(ctx context.Context, networkInstance string, ids []uint64, destinations []rpc.ForwardTarget, name string, sender Sender, owner SelectedOwner) error {
	reactor, err := c.boundForwardReactor()
	if err != nil {
		return err
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := reactor.(ReactorInstanceBoundForwardCoordinator); ok {
		return ir.ForwardUpdatesBoundInInstance(ctx, inst, ids, destinations, name, sender, owner)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("forward updates bound", inst)
	}
	return reactor.ForwardUpdatesBound(ctx, ids, destinations, name, sender, owner)
}

// RelayStoredRouteBound relays stored routes to a destination peer in the
// default network instance.
func (c *Coordinator) RelayStoredRouteBound(ctx context.Context, destination netip.Addr, routes []rpc.StoredRoute, sender Sender, owner SelectedOwner) error {
	return c.RelayStoredRouteBoundInInstance(ctx, "", destination, routes, sender, owner)
}

// RelayStoredRouteBoundInInstance relays stored routes to a destination peer
// within networkInstance.
func (c *Coordinator) RelayStoredRouteBoundInInstance(ctx context.Context, networkInstance string, destination netip.Addr, routes []rpc.StoredRoute, sender Sender, owner SelectedOwner) error {
	reactor, err := c.boundForwardReactor()
	if err != nil {
		return err
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := reactor.(ReactorInstanceBoundForwardCoordinator); ok {
		return ir.RelayStoredRouteBoundInInstance(ctx, inst, destination, routes, sender, owner)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("relay stored route bound", inst)
	}
	return reactor.RelayStoredRouteBound(ctx, destination, routes, sender, owner)
}

// SendRefreshBound sends a bound ROUTE-REFRESH request in the default network
// instance.
func (c *Coordinator) SendRefreshBound(ctx context.Context, sel *selector.Selector, afi uint16, safi uint8, sender Sender) error {
	return c.SendRefreshBoundInInstance(ctx, "", sel, afi, safi, sender)
}

// SendRefreshBoundInInstance sends a bound ROUTE-REFRESH request within
// networkInstance.
func (c *Coordinator) SendRefreshBoundInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender Sender) error {
	reactor, err := c.boundForwardReactor()
	if err != nil {
		return err
	}
	inst := normalizeCapabilityInstance(networkInstance)
	if ir, ok := reactor.(ReactorInstanceBoundForwardCoordinator); ok {
		return ir.SendRefreshBoundInInstance(ctx, inst, sel, afi, safi, sender)
	}
	if inst != "" {
		return unsupportedNetworkInstanceError("send refresh bound", inst)
	}
	return reactor.SendRefreshBound(ctx, sel, afi, safi, sender)
}
