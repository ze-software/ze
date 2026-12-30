// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: reflect.go -- native and text ingress publish applied UPDATE IDs.
package rr

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// noteProcessedLocked records that the inventory has applied UPDATE msgID of the
// source state. The highest of all sources outlives the source: a client that
// comes up next takes it as the floor of its cut. Caller MUST hold withdrawalMu.
func (rr *routeReflector) noteProcessedLocked(state *peerState, msgID uint64) {
	state.processedMsgID = max(state.processedMsgID, msgID)
	rr.lastProcessedMsgID = max(rr.lastProcessedMsgID, msgID)
}

// captureReplaySources runs on the ordered state callback before replay I/O.
// Its bounds are the physical sources RR can reflect to the new destination.
// Holding withdrawalMu before mu is the order used by stored admission.
//
// It also takes the floor of the cut. An UPDATE above it is processed after the
// client came up, so it reaches the client on the live path. One at or below it,
// also of a source that ended, is the replay's to send.
func (rr *routeReflector) captureReplaySources(target peerTarget) {
	rr.withdrawalMu.Lock()
	defer rr.withdrawalMu.Unlock()
	rr.mu.Lock()
	defer rr.mu.Unlock()
	destination := rr.peers[target.identity]
	if destination == nil {
		return
	}
	destination.replayFloor = rr.lastProcessedMsgID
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
// The loop is ribevents.ReplaySourceWait, shared with the route server. ctx
// bounds it: a replay passes its budget, which the wait shares with the first page.
func (rr *routeReflector) waitReplaySources(ctx context.Context, target peerTarget, sources []ribevents.ReplaySource) error {
	dispatch := rr.dispatchCommand
	run, replaying := ctx.Value(replayRunKey{}).(*replayRun)
	if replaying {
		dispatch = run.dispatch // notes that the store answered this replay
	}
	var live []ribevents.ReplaySource // of the last round
	wait := ribevents.ReplaySourceWait{
		Dispatch:    dispatch,
		Destination: target.identity.address.String(),
		Owed: func() ([]ribevents.ReplaySource, []netip.Addr, bool) {
			if !rr.targetCurrent(target) {
				return nil, nil, false
			}
			live = rr.liveReplaySources(sources)
			return live, nil, true
		},
	}
	current, err := wait.Run(ctx)
	if err != nil {
		return fmt.Errorf("bgp-rr replay source progress: %w", err)
	}
	if !current {
		return nil // The caller checks the target again before it sends anything.
	}
	if replaying {
		// The wait ended, so the store took in the last UPDATE of each of them.
		for _, source := range live {
			run.walk.confirmed = max(run.walk.confirmed, source.MessageID)
		}
	}
	return nil
}

// unknownCommandMarker is the text of the engine's ErrUnknownCommand, the cause of
// every refusal of a command that no running plugin serves. A refusal crosses the
// plugin boundary as text, so the text is read.
const unknownCommandMarker = "unknown command"

// isReplayStoreAbsent reports whether err, the error of the question about the
// sources or of a page, says that no running plugin serves the receive store's
// command. bgp-rs reads the same two forms.
func isReplayStoreAbsent(err error) bool {
	if errors.Is(err, ribevents.ErrReplayStoreAbsent) {
		return true
	}
	return strings.Contains(err.Error(), unknownCommandMarker)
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
