// Design: docs/guide/graceful-restart.md -- a removal that a plugin refused is asked for again.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, Procedures for the Receiving Speaker
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the removal of NO_LLGR routes
// Overview: gr.go -- dispatchSource records a refused removal, runGRPlugin runs the worker
// Related: validation_cleanup.go -- the cleanup that a plugin can refuse
// Related: retention_ended.go -- takes the owed removals over when the engine ends a retention
//
// bgp-rib removes the routes of a lost connection only after every plugin that holds
// copies of them applied the cleanup. One of them can refuse, for example because one
// client reads slowly. bgp-rib can refuse the command itself, for example because it did
// not handle its queued UPDATEs in time. The removal is then owed: it is recorded here,
// and one worker repeats the cleanup and the command until both succeeded. A cleanup
// that is asked for twice removes nothing more.
//
// Four things end an owed removal: bgp-rib did it, or holds nothing of the connection
// (removalUndone), the peer was removed, or the engine ended the retention. An owed
// removal of NO_LLGR routes also ends when the purge of its family is owed.
//
// An owed removal names the owner and the connection that was lost, and bgp-rib and
// the other plugins remove nothing else. A connection that ended never returns, so a
// late removal cannot reach a route of a newer session, whatever happened meanwhile.
// For the same reason the commands sent meanwhile, a mark-stale among them, need not
// wait for it: they name another connection or another family. The marks that follow an
// owed removal of NO_LLGR routes change neither the community nor that they are stale.
package gr

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// The pause between two rounds of the worker. It doubles while a removal is still
	// refused. A try against a slow client takes up to rpc.CancellableRequestTimeout.
	owedRemovalPauseMin = time.Second
	owedRemovalPauseMax = 30 * time.Second
)

// grCleanupScope is what one cleanup removes.
type grCleanupScope struct {
	source   grSource
	families []family.Family // nil is every family
	noLLGR   bool            // only the routes that carry NO_LLGR
}

// covers reports whether every route in the scope of other is in this one.
func (s grCleanupScope) covers(other grCleanupScope) bool {
	if s.source != other.source {
		return false
	}
	if s.noLLGR {
		if !other.noLLGR {
			return false
		}
	}
	if len(s.families) == 0 {
		return true
	}
	if len(other.families) == 0 {
		return false
	}
	return !slices.ContainsFunc(other.families, func(fam family.Family) bool {
		return !slices.Contains(s.families, fam)
	})
}

func (s grCleanupScope) equal(other grCleanupScope) bool {
	if !s.covers(other) {
		return false
	}
	return other.covers(s)
}

// grOwedRemoval is one removal that a plugin refused.
type grOwedRemoval struct {
	scope grCleanupScope
	// cleanupOnly is true when bgp-rib gets no command for it (dropRefusedRetention).
	cleanupOnly bool
}

// purges reports whether bgp-rib removes every stale route in the scope of r.
func (r grOwedRemoval) purges() bool {
	if r.cleanupOnly {
		return false
	}
	return !r.scope.noLLGR
}

// command answers the command of bgp-rib that repeats the removal, without the source.
//
// A release is repeated as the purge of every family. bgp-rib can have removed the
// routes by its own timer meanwhile, and refuses the release of a connection it no
// longer holds. A purge with if-held answers zero then. The restart cycle that the
// release would have ended ends in bgp-rib by itself: the purge of its last family
// leaves it no deadline, and at the Restart Time its deadline has just passed.
func (r grOwedRemoval) command() (string, []string) {
	var tail []string
	for _, fam := range r.scope.families {
		tail = append(tail, "family", fam.String())
	}
	if r.scope.noLLGR {
		return cmdRIBSourceDeleteWithCommunity, append(tail, "community", noLLGRCommunityHex)
	}
	return cmdRIBSourcePurgeStale, append(tail, ifHeldWord)
}

// oweRemoval records a removal that was refused and wakes the worker. The same scope is
// recorded once, so tries do not pile up: a peer owes at most one removal for each
// connection, family and kind.
//
// A purge takes the place of the owed removal of NO_LLGR routes that it covers, because
// it removes those routes too. Each round would otherwise first repeat a removal that
// bgp-rib can go on refusing.
//
// A timer callback can come here just after its peer was removed. The record then lasts
// until bgp-rib answers that it holds nothing of the connection. Safe for concurrent
// use. Callers MUST NOT hold gp.mu.
func (gp *grPlugin) oweRemoval(removal grOwedRemoval) {
	owner := removal.scope.source.owner
	gp.mu.Lock()
	st := gp.ensureStateForInstanceLocked(removal.scope.source.networkInstance)
	owed := st.owedRemovals[owner]
	if removal.purges() {
		owed = slices.DeleteFunc(owed, func(earlier grOwedRemoval) bool {
			return earlier.scope.noLLGR && removal.scope.covers(earlier.scope)
		})
	}
	known := slices.IndexFunc(owed, func(earlier grOwedRemoval) bool { return earlier.scope.equal(removal.scope) })
	if known >= 0 {
		owed[known].cleanupOnly = owed[known].cleanupOnly && removal.cleanupOnly
	} else {
		owed = append(owed, removal)
	}
	if st.owedRemovals == nil {
		st.owedRemovals = make(map[uint64][]grOwedRemoval)
	}
	st.owedRemovals[owner] = owed
	gp.mu.Unlock()
	select {
	case gp.removalOwed <- struct{}{}:
	default: // The worker is already to be woken, or a unit test has none.
	}
}

// forgetRemovals drops the owed removals that scope covers, because a command just
// removed their routes, or the engine does. Safe for concurrent use.
func (gp *grPlugin) forgetRemovals(scope grCleanupScope) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	gp.dropRemovalsLocked(scope.source.grPeer, func(owed grOwedRemoval) bool { return scope.covers(owed.scope) })
}

// forgetCleanup drops the removal of scope that owed a cleanup alone. One that owes
// bgp-rib a command by now stays. Safe for concurrent use.
func (gp *grPlugin) forgetCleanup(scope grCleanupScope) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	gp.dropRemovalsLocked(scope.source.grPeer, func(owed grOwedRemoval) bool { return owed.cleanupOnly && owed.scope.equal(scope) })
}

// dropRemovalsLocked drops the owed removals of peer that drop selects. The caller MUST
// hold gp.mu.
func (gp *grPlugin) dropRemovalsLocked(peer grPeer, drop func(grOwedRemoval) bool) {
	st := gp.stateForInstanceLocked(peer.networkInstance)
	if st == nil {
		return
	}
	left := slices.DeleteFunc(st.owedRemovals[peer.owner], drop)
	if len(left) == 0 {
		delete(st.owedRemovals, peer.owner)
		return
	}
	st.owedRemovals[peer.owner] = left
}

// stillOwed answers the owed removal of scope as it is recorded now. Safe for concurrent
// use.
func (gp *grPlugin) stillOwed(scope grCleanupScope) (grOwedRemoval, bool) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.stateForInstanceLocked(scope.source.networkInstance)
	if st == nil {
		return grOwedRemoval{}, false
	}
	owed := st.owedRemovals[scope.source.owner]
	at := slices.IndexFunc(owed, func(removal grOwedRemoval) bool { return removal.scope.equal(scope) })
	if at < 0 {
		return grOwedRemoval{}, false
	}
	return owed[at], true
}

// endOwedRemovals drops every owed removal of peer and answers the connections they
// named, each once and in the order they were recorded. The engine purges bgp-rib for
// the peer itself, and the caller owes each connection its cleanup. Safe for concurrent
// use.
func (gp *grPlugin) endOwedRemovals(peer grPeer) []grSource {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.stateForInstanceLocked(peer.networkInstance)
	if st == nil {
		return nil
	}
	var sources []grSource
	for _, owed := range st.owedRemovals[peer.owner] {
		if !slices.Contains(sources, owed.scope.source) {
			sources = append(sources, owed.scope.source)
		}
	}
	delete(st.owedRemovals, peer.owner)
	return sources
}

// owedRemovalsOf answers a copy of the owed removals of peer, the oldest first. Safe for
// concurrent use.
func (gp *grPlugin) owedRemovalsOf(peer grPeer) []grOwedRemoval {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.stateForInstanceLocked(peer.networkInstance)
	if st == nil {
		return nil
	}
	return slices.Clone(st.owedRemovals[peer.owner])
}

// owingPeers answers the peers that owe a removal, sorted by instance and owner. Safe
// for concurrent use.
func (gp *grPlugin) owingPeers() []grPeer {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	var peers []grPeer
	collect := func(st *grState) {
		if st == nil {
			return
		}
		for _, owner := range slices.Sorted(maps.Keys(st.owedRemovals)) {
			peers = append(peers, st.owedRemovals[owner][0].scope.source.grPeer)
		}
	}
	collect(&gp.grState)
	for _, instance := range slices.Sorted(maps.Keys(gp.instances)) {
		collect(gp.instances[instance])
	}
	return peers
}

// startOwedRemovals starts the one worker that repeats the owed removals of every
// peer. The caller MUST call the function it answers once, when the plugin ends: it
// cancels the try that runs and waits until the worker ended.
func (gp *grPlugin) startOwedRemovals() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go gp.runOwedRemovals(ctx, done)
	return func() {
		cancel()
		<-done
	}
}

// runOwedRemovals repeats the owed removals until ctx ends, and closes done then. It
// sleeps while nothing is owed: oweRemoval wakes it, and it waits one pause before the
// first repeat. While a round is due, a wake can only bring it forward. A wake that put
// it off would let refusals that keep coming postpone every repeat.
func (gp *grPlugin) runOwedRemovals(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	pause := owedRemovalPauseMin
	next := time.NewTimer(pause)
	defer next.Stop()
	var due time.Time // of the next round, and zero while none is
	for {             // Until ctx ends.
		select {
		case <-ctx.Done():
			return
		case <-gp.removalOwed:
			pause = owedRemovalPauseMin
			if !due.IsZero() && time.Until(due) <= pause {
				continue // That round tries the new removal too.
			}
		case <-next.C:
			due = time.Time{}
			if !gp.repeatOwedRemovals(ctx) {
				continue
			}
			pause = min(pause*2, owedRemovalPauseMax)
		}
		due = time.Now().Add(pause)
		next.Reset(pause)
	}
}

// repeatOwedRemovals tries each owed removal of every peer once, those of one peer in the
// order in which they were recorded. It goes on after one that is still refused: a
// refusal can last, and no other removal needs that one to succeed first. Two removals
// either name routes of their own, or one covers the other and ends it when it succeeds
// (forgetRemovals). It reports whether any is still owed.
func (gp *grPlugin) repeatOwedRemovals(ctx context.Context) bool {
	for _, peer := range gp.owingPeers() {
		for _, removal := range gp.owedRemovalsOf(peer) {
			if ctx.Err() != nil {
				return true
			}
			if _, owed := gp.stillOwed(removal.scope); !owed {
				continue // An earlier one of this round covered it, or the peer is gone.
			}
			gp.repeatRemoval(ctx, removal)
		}
	}
	return len(gp.owingPeers()) > 0
}

// repeatRemoval asks for the cleanup of removal again and, once it succeeded, sends the
// command to bgp-rib. The removal stays owed when either is still refused.
//
// The peer can be removed, or its retention ended, while the cleanup runs. The removal
// is then owed no more, and no command follows.
func (gp *grPlugin) repeatRemoval(ctx context.Context, removal grOwedRemoval) {
	source := removal.scope.source
	command, tail := removal.command()
	subject := sourceCommandSubject(command, tail)
	if err := gp.sendCleanup(ctx, removal.scope); err != nil {
		logRefusedRepeat(ctx, source, subject, cleanupFailure(err))
		return
	}
	current, owed := gp.stillOwed(removal.scope)
	if !owed {
		return
	}
	if current.cleanupOnly {
		gp.forgetCleanup(removal.scope)
	} else {
		if _, err := gp.sendSourceCommand(ctx, source, command, tail); removalUndone(err) {
			logRefusedRepeat(ctx, source, subject, removalFailure(err))
			return
		}
		gp.forgetRemovals(removal.scope)
	}
	logger().Info("gr: a removal that was refused is now complete",
		"network-instance", source.networkInstance, "peer", source.peer(), "command", subject)
}

// logRefusedRepeat logs a repeat that was refused. The first refusal is on the report
// bus, so a repeat adds a log line alone. The end of the plugin refuses nothing.
func logRefusedRepeat(ctx context.Context, source grSource, subject string, failure *opererr.Error) {
	if ctx.Err() != nil {
		return
	}
	logger().LogAttrs(ctx, slog.LevelWarn, failure.Problem(),
		failure.LogAttrs(slog.String("code", codeDoctorBGPGRRIBCommandFailed), slog.String("command", subject),
			slog.String("network-instance", source.networkInstance), slog.String("peer", source.peer()))...)
}
