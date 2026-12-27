// Design: docs/architecture/bgp/README.md -- single multi-VRF BGP Reactor API adapter
// Overview: reactor_api.go -- reactorAPIAdapter core
// Related: instance.go -- per-instance BGP configuration and composite keys
// Related: reactor_api_forward.go -- per-instance forwarding, EOR, and route refresh
// Related: reactor_api_forward_batch.go -- per-instance cached batch forwarding
// Related: reactor_api_relay.go -- per-instance stored-route relay
// Related: relay_bound.go -- per-instance bound forward and relay coordinators

package reactor

import (
	"context"
	"fmt"
	"net/netip"
	"reflect"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	_ plugin.ReactorInstanceIntrospector            = (*reactorAPIAdapter)(nil)
	_ plugin.ReactorInstancePeerController          = (*reactorAPIAdapter)(nil)
	_ plugin.ReactorInstanceStartupCoordinator      = (*reactorAPIAdapter)(nil)
	_ plugin.ReactorInstanceCacheCoordinator        = (*reactorAPIAdapter)(nil)
	_ plugin.ReactorInstanceRelayCoordinator        = (*reactorAPIAdapter)(nil)
	_ plugin.ReactorInstanceBoundForwardCoordinator = (*reactorAPIAdapter)(nil)
)

// PeersInInstance returns peer information scoped strictly to networkInstance
// ("" or "default" = default instance), in ascending peer-key order.
func (a *reactorAPIAdapter) PeersInInstance(networkInstance string) []plugin.PeerInfo {
	result, peerKeys := a.peerSnapshotsInInstance(networkInstance)
	if pool := a.r.fwdPool; pool != nil {
		for i, key := range peerKeys {
			info := &result[i]
			info.OutgoingQueueWorkItems, info.OutgoingBufferBytes, info.OutgoingQueueMeasured = pool.outboundSnapshotForKey(key)
			info.OutgoingBufferMeasured = true
		}
	}
	return result
}

// StatsInInstance returns reactor statistics scoped strictly to networkInstance.
func (a *reactorAPIAdapter) StatsInInstance(networkInstance string) plugin.ReactorStats {
	stats := a.r.StatsInInstance(networkInstance)
	return plugin.ReactorStats{
		StartTime:           stats.StartTime,
		Uptime:              stats.Uptime,
		PeerCount:           stats.PeerCount,
		RouterID:            stats.RouterID,
		LocalAS:             stats.LocalAS,
		PeerRecordSizeBytes: uint64(reflect.TypeFor[Peer]().Size()),
	}
}

// UpdateDelayStatusInInstance reports the startup convergence hold scoped
// strictly to networkInstance.
func (a *reactorAPIAdapter) UpdateDelayStatusInInstance(networkInstance string) plugin.UpdateDelayStatus {
	return a.r.UpdateDelayStatusInInstance(networkInstance)
}

// TeardownPeerInInstance closes a peer session strictly within networkInstance
// with the NOTIFICATION code, subcode, and data field an operator named.
func (a *reactorAPIAdapter) TeardownPeerInInstance(networkInstance string, addr netip.Addr, code, subcode uint8, data []byte) error {
	a.r.mu.RLock()
	peer, exists := a.r.findPeerByAddrInInstance(networkInstance, addr)
	a.r.mu.RUnlock()

	if !exists {
		return ErrPeerNotFound
	}

	// RFC 4271 Section 4.5.
	return peer.TeardownNotification(code, subcode, data)
}

// DisablePeerInInstance holds a peer strictly within networkInstance
// administratively down.
func (a *reactorAPIAdapter) DisablePeerInInstance(networkInstance string, addr netip.Addr, shutdownMsg string) error {
	a.r.mu.RLock()
	peer, exists := a.r.findPeerByAddrInInstance(networkInstance, addr)
	a.r.mu.RUnlock()
	if !exists {
		return ErrPeerNotFound
	}
	return peer.Disable(shutdownMsg)
}

// EnablePeerInInstance releases a peer's administrative hold strictly within
// networkInstance.
func (a *reactorAPIAdapter) EnablePeerInInstance(networkInstance string, addr netip.Addr) error {
	a.r.mu.RLock()
	peer, exists := a.r.findPeerByAddrInInstance(networkInstance, addr)
	a.r.mu.RUnlock()
	if !exists {
		return ErrPeerNotFound
	}
	peer.Enable()
	return nil
}

// PausePeerInInstance pauses reading from a specific peer's session strictly
// within networkInstance.
func (a *reactorAPIAdapter) PausePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error {
	return a.r.PausePeerInInstance(ctx, networkInstance, addr, owner, connection)
}

// ResumePeerInInstance resumes reading from a specific peer's session strictly
// within networkInstance.
func (a *reactorAPIAdapter) ResumePeerInInstance(ctx context.Context, networkInstance string, addr netip.Addr, owner, connection uint64) error {
	return a.r.ResumePeerInInstance(ctx, networkInstance, addr, owner, connection)
}

// AddDynamicPeerInInstance adds a peer to networkInstance from a YANG-parsed
// config tree.
func (a *reactorAPIAdapter) AddDynamicPeerInInstance(networkInstance string, addr netip.Addr, tree map[string]any) error {
	return a.r.AddDynamicPeerInInstance(networkInstance, addr, tree)
}

// AddDynamicPeerWithGrantInInstance adds a peer to networkInstance from a
// YANG-parsed config tree while recording its runtime creator, granted
// endpoints, and inherited RIB policy.
func (a *reactorAPIAdapter) AddDynamicPeerWithGrantInInstance(networkInstance string, addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error {
	return a.r.AddDynamicPeerWithGrantInInstance(networkInstance, addr, tree, createdBy, grantedEndpoints)
}

// RemovePeerInInstance removes a peer by address strictly within
// networkInstance and removes its entry from the running configuration.
func (a *reactorAPIAdapter) RemovePeerInInstance(networkInstance string, addr netip.Addr) error {
	inst := canonicalInstance(networkInstance)
	name, held := a.peerConfigNameInInstance(inst, addr)
	configured, err := a.r.removePeerInInstanceAt(inst, addr)
	if err != nil {
		return err
	}
	a.r.mu.Lock()
	delete(a.r.createdPeersLocked(inst), configured)
	delete(a.r.createdPeerMetaLocked(inst), configured)
	a.r.mu.Unlock()
	if held {
		a.dropPeerConfigInInstance(inst, name)
	}
	return nil
}

// FlushForwardPoolPeerInInstance blocks until the forward pool worker for
// (networkInstance, addr) has drained its queued items.
func (a *reactorAPIAdapter) FlushForwardPoolPeerInInstance(ctx context.Context, networkInstance, addr string) error {
	ap := parsePeerAddrToKey(addr)
	if !ap.IsValid() {
		return fmt.Errorf("invalid peer address %q", addr)
	}
	if a.r.fwdPool == nil {
		return nil
	}
	return a.r.fwdPool.barrierPeerForKey(ctx, fwdKey{
		instance: canonicalInstance(networkInstance),
		peerAddr: ap,
	})
}

// SignalPeerAPIReadyInInstance signals peer-specific API readiness strictly
// within networkInstance.
func (a *reactorAPIAdapter) SignalPeerAPIReadyInInstance(ctx context.Context, networkInstance, peerAddr string, sender plugin.Sender, initialReplay uint64) error {
	return a.r.SignalPeerAPIReadyInInstance(ctx, networkInstance, peerAddr, sender, initialReplay)
}

// SetPeerUpBarrierInInstance declares the peer-up barrier count strictly within
// networkInstance.
func (a *reactorAPIAdapter) SetPeerUpBarrierInInstance(networkInstance, peerAddr string, expected int) {
	a.r.SetPeerUpBarrierInInstance(networkInstance, peerAddr, expected)
}

// SignalPeerUpBarrierInInstance records one barrier acknowledgement strictly
// within networkInstance.
func (a *reactorAPIAdapter) SignalPeerUpBarrierInInstance(networkInstance, peerAddr string) {
	a.r.SignalPeerUpBarrierInInstance(networkInstance, peerAddr)
}

// ForwardUpdatesDirectInInstance forwards cached UPDATEs to an explicit
// destination list strictly within networkInstance.
func (a *reactorAPIAdapter) ForwardUpdatesDirectInInstance(networkInstance string, updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender plugin.Sender) error {
	return a.forwardUpdatesInInstance(networkInstance, updateIDs, destinations, pluginName, sender, nil)
}

// RelayStoredRouteInInstance relays stored routes to one destination peer
// strictly within networkInstance.
func (a *reactorAPIAdapter) RelayStoredRouteInInstance(networkInstance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender) error {
	return a.relayStoredRoutesInInstance(context.Background(), networkInstance, destination, routes, sender, nil)
}

// SendRawMessageInInstance sends raw bytes to a peer strictly within
// networkInstance.
func (a *reactorAPIAdapter) SendRawMessageInInstance(networkInstance string, peerAddr netip.Addr, msgType uint8, payload []byte, sender plugin.Sender) error {
	origin := rawOrigin(sender)
	if !origin.sender.IsSet() {
		sendNoSenderDenied(peerTarget(peerAddr), origin)
		return fmt.Errorf("%w: peer %s, send type %s", errSendNoSender, peerAddr, origin.sendType)
	}

	a.r.mu.RLock()
	peer, exists := a.r.findPeerByAddrInInstance(networkInstance, peerAddr)
	permitted := false
	if exists {
		var kept []*Peer
		kept, _ = filterPermittedPeers([]*Peer{peer}, origin)
		permitted = len(kept) == 1
	}
	a.r.mu.RUnlock()

	if !exists {
		return ErrPeerNotFound
	}
	if !permitted {
		return sendNotPermitted("peer "+peerAddr.String(), origin)
	}

	return peer.SendRawMessage(msgType, payload)
}

// SendRefreshInInstance sends a normal ROUTE-REFRESH message strictly within
// networkInstance.
func (a *reactorAPIAdapter) SendRefreshInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefreshInInstance(networkInstance, sel, afi, safi, message.RouteRefreshNormal, sender)
}

// SendBoRRInInstance sends a Beginning of Route Refresh marker strictly within
// networkInstance.
func (a *reactorAPIAdapter) SendBoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefreshInInstance(networkInstance, sel, afi, safi, message.RouteRefreshBoRR, sender)
}

// SendEoRRInInstance sends an End of Route Refresh marker strictly within
// networkInstance.
func (a *reactorAPIAdapter) SendEoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefreshInInstance(networkInstance, sel, afi, safi, message.RouteRefreshEoRR, sender)
}

// AnnounceEORInInstance sends an End-of-RIB marker strictly within
// networkInstance.
func (a *reactorAPIAdapter) AnnounceEORInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.announceEORInInstance(networkInstance, sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, false, nil)
}

// AnnounceEORReportInInstance is AnnounceEORInInstance with per-peer outcome
// reporting.
func (a *reactorAPIAdapter) AnnounceEORReportInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender, report *bgptypes.PeerReport) error {
	return a.announceEORInInstance(networkInstance, sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, false, report)
}

// AnnounceReplayEORInInstance sends the automatic replay End-of-RIB strictly
// within networkInstance.
func (a *reactorAPIAdapter) AnnounceReplayEORInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.announceEORInInstance(networkInstance, sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, true, nil)
}
