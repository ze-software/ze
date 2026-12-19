// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: reflect.go -- native and text ingress publish applied UPDATE IDs.
package rr

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// captureReplaySources runs on the ordered state callback before replay I/O.
// Its bounds are the physical sources RR can reflect to the new destination.
// Holding withdrawalMu before mu is the order used by stored admission.
func (rr *routeReflector) captureReplaySources(target peerTarget) {
	rr.withdrawalMu.Lock()
	defer rr.withdrawalMu.Unlock()
	rr.mu.Lock()
	defer rr.mu.Unlock()
	destination := rr.peers[target.identity]
	if destination == nil {
		return
	}
	for source, state := range rr.peers {
		if source.owner == target.identity.owner {
			continue
		}
		if !state.Up {
			continue
		}
		if state.processedMsgID == 0 {
			continue
		}
		if state.Internal && !state.RRClient && !destination.RRClient {
			continue
		}
		destination.replaySources = append(destination.replaySources, ribevents.ReplaySource{
			Address: source.address, PeerOwner: source.owner, ConnectionID: source.connection, MessageID: state.processedMsgID,
		})
	}
}

// waitReplaySources runs before the first output. A retry can rerun this
// projection without repeating any partially completed write from this wait.
// A source that ended no longer owes live progress. Its historical stored
// paths still require ordinary exact retained membership to be replayed.
// The loop is ribevents.ReplaySourceWait, shared with the route server.
func (rr *routeReflector) waitReplaySources(ctx context.Context, target peerTarget, sources []ribevents.ReplaySource) error {
	wait := ribevents.ReplaySourceWait{
		Dispatch:    rr.dispatchCommand,
		Destination: target.identity.address.String(),
		Owed: func() ([]ribevents.ReplaySource, []netip.Addr, bool) {
			if !rr.targetCurrent(target) {
				return nil, nil, false
			}
			return rr.liveReplaySources(sources), nil, true
		},
	}
	// The caller checks the target again before it sends anything.
	if _, err := wait.Run(ctx); err != nil {
		return fmt.Errorf("bgp-rr replay source progress: %w", err)
	}
	return nil
}

// liveReplaySources returns the captured sources whose session is still up.
func (rr *routeReflector) liveReplaySources(sources []ribevents.ReplaySource) []ribevents.ReplaySource {
	var live []ribevents.ReplaySource
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	for _, source := range sources {
		state := rr.peers[peerIdentity{owner: source.PeerOwner, connection: source.ConnectionID, address: source.Address}]
		if state == nil {
			continue
		}
		if state.Up {
			live = append(live, source)
		}
	}
	return live
}
