// Design: docs/guide/route-reflection.md -- the start of a peer-up replay.
// Related: replay_retry.go -- startOwedReplays, which starts a repeat the same way.
// Related: rr.go -- both state transports admit replay before launching it.
package rr

import "context"

func (rr *routeReflector) replayParent() context.Context {
	if rr.downCtx == nil {
		return context.Background()
	}
	return rr.downCtx
}

// startPeerReplay starts the replay that the peer-up of target owes.
func (rr *routeReflector) startPeerReplay(target peerTarget, initialReplay uint64) {
	rr.captureReplaySources(target)
	rr.launchReplay(target, initialReplay)
}

// launchReplay admits one replay toward target before it launches its goroutine.
// The caller MUST have set replayStarting of the client under mu: it stands for the
// replay until the goroutine pins the actor, so a client has one replay at a time.
// The lifecycle MUST finish its admission and close done after all replay phases
// and its final readiness report. A replay that failed makes no report.
func (rr *routeReflector) launchReplay(target peerTarget, initialReplay uint64) {
	done := make(chan struct{})
	ctx, admitted := rr.replays.begin(rr.downCtx, done)
	if !admitted {
		rr.mu.Lock()
		if state := rr.peers[target.identity]; state != nil {
			state.replayStarting = false
		}
		rr.mu.Unlock()
		return
	}
	go rr.replayForPeer(ctx, target, initialReplay, done)
}
