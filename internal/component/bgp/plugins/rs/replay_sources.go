// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: server_handlers.go -- handleStateUp captures the sources, replayForPeer waits for them.
// Related: server_forward.go -- replayCarries relies on this wait to call an UPDATE delivered.
package rs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// noteSourceUpdate records that this plugin took delivery of UPDATE msgID of
// source key, and reports whether that source is known not to be a route-server
// client, whose UPDATEs go no further. It MUST be called on the event goroutine
// before the UPDATE reaches a worker: handleStateUp runs on the same goroutine,
// so a client that comes up next waits for this UPDATE. A source with no actor
// is not recorded, because dispatchSourceUpdate refuses its UPDATE.
func (rs *routeServer) noteSourceUpdate(key workerKey, msgID uint64) (nonClient bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	actor := rs.peers[key]
	if actor.nonRSClient() {
		return true
	}
	if actor != nil {
		actor.seenMsgID = max(actor.seenMsgID, msgID)
	}
	return false
}

// replaySourcesLocked names every source that can have a route for the client
// that comes up as destination, with the last UPDATE each has sent. A source that
// ended is named only while its worker still has UPDATEs to apply
// (owedReplaySources). The caller MUST hold rs.mu in
// the critical section that takes the client's cut.
func (rs *routeServer) replaySourcesLocked(destination workerKey) []ribevents.ReplaySource {
	var sources []ribevents.ReplaySource
	for key, actor := range rs.peers {
		if key.owner == destination.owner {
			continue
		}
		if actor.nonRSClient() {
			continue
		}
		if actor.seenMsgID == 0 {
			continue
		}
		if actor.ended() {
			if actor.pendingUpdates == 0 {
				continue
			}
		}
		sources = append(sources, ribevents.ReplaySource{
			Address: key.address, PeerOwner: key.owner, ConnectionID: key.connectionID, MessageID: actor.seenMsgID,
		})
	}
	return sources
}

// owedReplaySources returns the captured sources of key's replay the receive
// store answers for: those that have not ended. applying holds the ended ones
// whose worker has not applied what they sent. A stored route leaves on the word
// of this plugin's inventory (currentStoredRouteLocked), so the inventory has to
// hold that source's last withdrawal before a page is read. The reflector has no
// such state: it applies an UPDATE before it handles the next event.
//
// current is false once the replay of generation gen has no session to serve.
func (rs *routeServer) owedReplaySources(key workerKey, gen uint64) (sources []ribevents.ReplaySource, applying []netip.Addr, current bool) {
	// withdrawalMu guards processedMsgID and comes before mu, as in stored admission.
	rs.withdrawalMu.Lock()
	defer rs.withdrawalMu.Unlock()
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	client := rs.peers[key]
	if client == nil {
		return nil, nil, false
	}
	if client.ReplayGen != gen {
		return nil, nil, false
	}
	if !client.Up {
		return nil, nil, false
	}
	for _, source := range client.replaySources {
		actor := rs.peers[workerKey{owner: source.PeerOwner, connectionID: source.ConnectionID, address: source.Address}]
		if actor == nil {
			continue // released: no route of this source is left to send
		}
		if actor.nonRSClient() {
			continue
		}
		if !actor.ended() {
			sources = append(sources, source)
			continue
		}
		if actor.pendingUpdates == 0 {
			continue
		}
		if actor.processedMsgID < source.MessageID {
			applying = append(applying, source.Address)
		}
	}
	return sources, applying, true
}

// waitReplaySources returns once the receive store has taken in every UPDATE
// the captured sources of key's replay had sent when the client came up, so a
// page read afterwards holds no route one of them had withdrawn by then. It MUST
// run before the first page: a replay sends routes and never a withdrawal, so
// nothing would retract such a route.
//
// The loop is ribevents.ReplaySourceWait, shared with the route reflector.
// current is false when the client's session ended or was replaced meanwhile,
// and the replay then sends nothing. The wait is bounded by the budget of run,
// which it shares with the first page, and the caller MUST report the error it
// ends with (endFailedReplay).
func (rs *routeServer) waitReplaySources(ctx context.Context, run *replayRun, key workerKey, gen uint64) (current bool, err error) {
	ask := rs.storeDispatch(run)
	wait := ribevents.ReplaySourceWait{
		Dispatch: func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
			status, data, err := ask(ctx, command, args...)
			if err == nil {
				rs.noteReplayStore(false)
			}
			return status, data, err
		},
		Destination: key.address.String(),
		Owed: func() ([]ribevents.ReplaySource, []netip.Addr, bool) {
			return rs.owedReplaySources(key, gen)
		},
	}
	bounded, cancel := run.timer.Bound(ctx)
	defer cancel()
	current, err = wait.Run(bounded)
	if err != nil {
		return current, fmt.Errorf("bgp-rs replay source progress: %w", err)
	}
	return current, nil
}
