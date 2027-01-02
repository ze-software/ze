// Design: docs/architecture/core-design.md -- post-commit export policy reconciliation worker
// Related: policy_reload.go -- final-only reconciliation and non-selected route replay
// Related: reactor_filter_events.go -- lock-free filter definition change subscriber
// Related: peer_static_wire.go -- peer-configured local route reconciliation
package reactor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const exportReconcileTimeout = 2 * time.Minute

// exportReconcileState owns the coalescing queue and per-transaction pending
// peer sets for post-commit export policy reconciliation.
//
// Lock ordering: mu is a pure leaf mutex. It MUST NOT be acquired while
// holding Reactor.mu, Peer.mu, or Session.writeMu, and no callback or other
// lock may be acquired while holding it. Its zero value is ready for use.
type exportReconcileState struct {
	mu        sync.Mutex
	pending   map[*Peer]struct{}
	txPending map[string]map[*Peer]struct{}
	// owed holds the peers that need a pass when the running transaction ends, whether it
	// is accepted or not (oweExportReconcile). A section reload leaves them (completeTx).
	owed map[*Peer]struct{}
	wake chan struct{}
	// reconcileHook, when non-nil (unit tests only), replaces the per-peer
	// reconciliation body inside runExportReconcileWorker so coalescing,
	// cancellation, and non-blocking enqueue can be observed directly.
	reconcileHook func(context.Context, *Peer)
}

func (s *exportReconcileState) wakeChan() chan struct{} {
	s.mu.Lock()
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	ch := s.wake
	s.mu.Unlock()
	return ch
}

func (s *exportReconcileState) signalLocked() {
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *exportReconcileState) enqueue(peers ...*Peer) {
	if len(peers) == 0 {
		return
	}
	s.mu.Lock()
	if s.pending == nil {
		s.pending = make(map[*Peer]struct{}, len(peers))
	}
	added := false
	for _, p := range peers {
		if p == nil {
			continue
		}
		s.pending[p] = struct{}{}
		added = true
	}
	if added {
		s.signalLocked()
	}
	s.mu.Unlock()
}

func (s *exportReconcileState) takeNext() *Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.pending {
		delete(s.pending, p)
		return p
	}
	return nil
}

func (s *exportReconcileState) recordTx(txID string, p *Peer) {
	if p == nil {
		return
	}
	s.mu.Lock()
	if s.txPending == nil {
		s.txPending = make(map[string]map[*Peer]struct{})
	}
	set := s.txPending[txID]
	if set == nil {
		set = make(map[*Peer]struct{})
		s.txPending[txID] = set
	}
	set[p] = struct{}{}
	s.mu.Unlock()
}

func (s *exportReconcileState) dropTx(txID string, p *Peer) {
	if p == nil {
		return
	}
	s.mu.Lock()
	if set := s.txPending[txID]; set != nil {
		delete(set, p)
		if len(set) == 0 {
			delete(s.txPending, txID)
		}
	}
	s.mu.Unlock()
}

func (s *exportReconcileState) owe(p *Peer) {
	s.mu.Lock()
	if s.owed == nil {
		s.owed = make(map[*Peer]struct{})
	}
	s.owed[p] = struct{}{}
	s.mu.Unlock()
}

func (s *exportReconcileState) completeTx(txID string, accepted bool) {
	s.mu.Lock()
	set := s.txPending[txID]
	delete(s.txPending, txID)
	if !accepted {
		set = nil
	}
	var owed map[*Peer]struct{}
	if txID != "" {
		owed, s.owed = s.owed, nil
	}
	if len(set)+len(owed) > 0 {
		if s.pending == nil {
			s.pending = make(map[*Peer]struct{}, len(set)+len(owed))
		}
		maps.Copy(s.pending, set)
		maps.Copy(s.pending, owed)
		s.signalLocked()
	}
	s.mu.Unlock()
}

func (s *exportReconcileState) pendingCount() int {
	s.mu.Lock()
	n := len(s.pending)
	s.mu.Unlock()
	return n
}

func (s *exportReconcileState) txPendingCount(txID string) int {
	s.mu.Lock()
	n := len(s.txPending[txID])
	s.mu.Unlock()
	return n
}

func (s *exportReconcileState) hook() func(context.Context, *Peer) {
	s.mu.Lock()
	h := s.reconcileHook
	s.mu.Unlock()
	return h
}

// enqueueExportReconcile marks each non-nil peer for post-commit export policy
// reconciliation and wakes the long-lived worker without blocking or acquiring
// Reactor.mu.
func (r *Reactor) enqueueExportReconcile(peers ...*Peer) {
	if r == nil {
		return
	}
	if len(peers) == 0 {
		return
	}
	r.exportReconcile.enqueue(peers...)
}

// recordPendingExportReconcile records p as needing post-commit export policy
// reconciliation once txID (or "" for a section reload) commits.
func (r *Reactor) recordPendingExportReconcile(txID string, p *Peer) {
	if r == nil {
		return
	}
	if p == nil {
		return
	}
	r.exportReconcile.recordTx(txID, p)
}

// dropPendingExportReconcile removes p from txID's pending export-reconcile
// set when a journaled swap is undone before commit.
func (r *Reactor) dropPendingExportReconcile(txID string, p *Peer) {
	if r == nil {
		return
	}
	if p == nil {
		return
	}
	r.exportReconcile.dropTx(txID, p)
}

// oweExportReconcile has p reconciled when the running transaction ends, accepted or not.
// It is for a peer whose restoration inside the transaction left out a source that the
// transaction has not decided: only an abort brings the routes of that source back. The
// caller MUST NOT hold r.mu, p.mu or a session's writeMu.
func (r *Reactor) oweExportReconcile(p *Peer) {
	r.exportReconcile.owe(p)
}

// CompleteExportReconcileTx finalizes txID's pending export-policy
// reconciliations (txID == "" for section reloads). When accepted is true,
// recorded peers are enqueued onto the coalescing worker without blocking.
// When accepted is false, the pending set is discarded without sending UPDATEs.
// The peers of oweExportReconcile are enqueued in both cases, but not by a section reload.
// It ends inside the transaction that still has to decide their sources, and only a change
// with a transaction ID leaves a source undecided (swapImportInvalidating).
//
// It is the one end that every reload reaches, so an accepted one also tells the
// startup holds which neighbors are left (settleStartupHolds), and bgp-rib the
// addresses of a network instance that it added (announceLocalAddresses). A refused
// one MUST NOT: its undo has not put the removed peers back yet. The caller MUST
// NOT hold r.mu.
func (r *Reactor) CompleteExportReconcileTx(txID string, accepted bool) {
	if r == nil {
		return
	}
	r.exportReconcile.completeTx(txID, accepted)
	if accepted {
		r.settleStartupHolds()
		r.announceLocalAddresses()
	}
}

// needsPostCommitExportReconcile reports whether a hot-swapped export policy
// change requires post-commit reconciliation across the peer's advertised
// routes. Two changes owe none, because reconcileExportFinalKinds already
// settled them synchronously at apply:
//   - a pure final-reject transition with no active export filter, whose
//     output it retired;
//   - a change of the learned final alone between policies that run the same
//     members (an IBGP peer gaining or losing its export policy), whose learned
//     routes it reoffered or retired while local output stayed as it was.
//
// A second pass over the second case would judge the whole table again and
// write nothing, because the final writer leaves a route the peer already
// holds off the wire (adjOutWrite.holdsReceived).
func needsPostCommitExportReconcile(before, after filterapi.Policy, finalChanged, acceptedAfter exportFinalKinds) bool {
	if before.SameDecisions(after) {
		return false
	}
	if finalChanged.local && !acceptedAfter.local && !hasActiveFilter(after, directionExport) {
		return false
	}
	if finalChanged.learned && !finalChanged.local && before.SameMembers(after) {
		return false
	}
	return true
}

// runExportReconcileWorker is the single long-lived reactor goroutine that
// drains coalesced per-peer export policy reconciliations. Each peer is removed
// from the pending set before its pass begins, so commits arriving during an
// active pass coalesce into at most one trailing re-pass.
func (r *Reactor) runExportReconcileWorker(ctx context.Context) {
	wake := r.exportReconcile.wakeChan()
	for {
		if ctx.Err() != nil {
			return
		}
		if p := r.exportReconcile.takeNext(); p != nil {
			r.reconcilePeerExportPolicyWithContext(ctx, p)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
	}
}

func (r *Reactor) reconcilePeerExportPolicyWithContext(ctx context.Context, p *Peer) {
	if p == nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	session := p.currentSession()
	if hook := r.exportReconcile.hook(); hook != nil {
		peerCtx, cancel := context.WithTimeout(ctx, exportReconcileTimeout)
		defer cancel()
		if session != nil && session.sessionCtx != nil {
			stop := context.AfterFunc(session.sessionCtx, cancel)
			defer stop()
		}
		hook(peerCtx, p)
		return
	}
	if p.State() != PeerStateEstablished {
		return
	}
	if session == nil {
		return
	}
	if session.tearingDown.Load() {
		return
	}
	peerCtx, cancel := context.WithTimeout(ctx, exportReconcileTimeout)
	defer cancel()
	if session.sessionCtx != nil {
		stop := context.AfterFunc(session.sessionCtx, cancel)
		defer stop()
	}
	r.reconcilePeerExportPolicy(peerCtx, p, session)
}

// reconcilePeerExportPolicy re-evaluates all four route classes for one
// established peer against its current export policy:
//  1. Peer-configured local routes (static, default-originate, plugin routes).
//  2. Ordinary selected destinations (reconcileSelectedExport), OR
//  3. Non-selected / RS / RR destinations (bgp-adj-rib-in + FlowSpec replay),
//     the retained routes of a source whose session has ended included.
//  4. Non-selected, non-config-static LocalOrigin routes held in bgp-rib ribOut.
//
// Classes 3 and 4 are read and sent in the peer's own network instance.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (r *Reactor) reconcilePeerExportPolicy(ctx context.Context, p *Peer, session *Session) {
	if p == nil {
		return
	}
	if session == nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	if p.currentSession() != session {
		return
	}
	if p.State() != PeerStateEstablished {
		return
	}

	// (a) Peer-configured local routes (static, default-originate, plugin routes).
	p.reconcileConfiguredRoutes(ctx, session)
	if ctx.Err() != nil {
		return
	}
	if p.currentSession() != session {
		return
	}

	// (b) Ordinary selected destinations vs (c) explicit RS / RR / non-selected destinations.
	if p.ordinarySelectedExport() {
		if err := p.reconcileSelectedExport(ctx, session, true); err != nil &&
			ctx.Err() == nil && !errors.Is(err, errRecoveryDestinationClosed) {
			reactorLogger().Warn("export policy reload: selected route reconciliation did not complete",
				"code", codeDoctorBGPConfigNotInEffect,
				"peer", p.addrString,
				"why", err.Error(),
				"fix", "ze show doctor")
		}
	} else {
		if err := p.replayNonSelectedRoutes(ctx, session, false); err != nil &&
			ctx.Err() == nil && !errors.Is(err, errRecoveryDestinationClosed) {
			reactorLogger().Warn("export policy reload: non-selected route reconciliation did not complete",
				"code", codeDoctorBGPConfigNotInEffect,
				"peer", p.addrString,
				"why", err.Error(),
				"fix", "ze show doctor")
		}
	}
	if ctx.Err() != nil {
		return
	}
	if p.currentSession() != session {
		return
	}

	// The routes of participants that were denied or refused before, which no
	// Adj-RIB-Out holds, so neither (b) nor (d) offers them.
	p.offerWithheldOrigins(ctx, session)
	if ctx.Err() != nil {
		return
	}

	// (d) Non-selected, non-config-static LocalOrigin routes in bgp-rib ribOut.
	if err := r.reconcileLocalRIBOutExport(ctx, p, session); err != nil &&
		ctx.Err() == nil && !errors.Is(err, errRecoveryDestinationClosed) {
		reactorLogger().Warn("export policy reload: local Adj-RIB-Out reconciliation did not complete",
			"code", codeDoctorBGPConfigNotInEffect,
			"peer", p.addrString,
			"why", err.Error(),
			"fix", "ze show doctor")
	}
}

// reconcileLocalRIBOutExport asks bgp-rib to replay non-selected,
// non-config-static LocalOrigin ribOut entries for (p, session) through the
// peer's updated export policy, in the peer's network instance.
func (r *Reactor) reconcileLocalRIBOutExport(ctx context.Context, p *Peer, session *Session) error {
	if r == nil {
		return nil
	}
	if r.api == nil {
		return nil
	}
	cmd := r.api.Dispatcher().Registry().Lookup(ribevents.ReconcileExportLocalCommand)
	if cmd == nil {
		return nil
	}
	if cmd.Process != nil && cmd.Process.Running() {
		if err := cmd.Process.DrainEventsApplied(ctx); err != nil {
			return fmt.Errorf("reconcile local ribOut: drain events: %w", err)
		}
	}
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	args := []string{
		p.addrString,
		textbuf.StringUint(p.sourceOwner),
		textbuf.StringUint(session.initialReplay.Load()),
	}
	request := &plugindispatch.CommandContext{Server: r.api, RequestContext: ctx, Instance: p.networkInstance()}
	response, err := r.api.Dispatcher().ForwardToPlugin(request, ribevents.ReconcileExportLocalCommand, args, "*")
	if err != nil {
		return err
	}
	if response == nil {
		return errors.New("reconcile local ribOut returned no answer")
	}
	if response.Error != "" {
		return errors.New(response.Error)
	}
	return nil
}
