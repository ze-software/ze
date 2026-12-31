// Design: docs/architecture/update-building.md -- a refresh the reactor answers, asked for before the End-of-RIB.
// RFC: standards/rfc/short/rfc7313.md -- Section 4, no BoRR before the End-of-RIB
// Related: selected_refresh.go -- sendEngineRefreshMarker, which keeps a refused refresh
// Related: selected_refresh_eor.go -- completeEOR, which wakes the worker that answers it
// Related: reactor_readvertise.go -- readvertiseWorker, the worker
package reactor

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// postponeEngineRefreshHeld keeps the refresh of fam that the reactor owes this
// connection until its End-of-RIB is written, and answers the refusal of the
// BoRR. A family is kept once however often it is asked for. The End-of-RIB is
// recorded under the same lock, so none can pass between the refusal and this.
// Caller MUST hold s.writeMu.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
func (s *Session) postponeEngineRefreshHeld(peer *Peer, fam family.Family) error {
	w := s.wireWriter
	if w == nil {
		return ErrNotConnected // The connection ended, and what it was owed with it.
	}
	if w.postponedRefresh[fam] {
		return rpc.ErrEndOfRIBNotSent
	}
	if w.postponedRefresh == nil {
		w.postponedRefresh = make(map[family.Family]bool)
	}
	w.postponedRefresh[fam] = true
	reason, answeredWhen := ribevents.RefreshPostponedForEndOfRIB.Texts()
	sessionLogger().Info("route refresh postponed", "peer", peer.addrString, "family", fam,
		"reason", reason, "answered-when", answeredWhen)
	return rpc.ErrEndOfRIBNotSent
}

// wakePostponedRefresh asks the peer's worker to answer the refresh kept for fam,
// if one is. It never blocks. Caller MUST hold Session.writeMu, which the worker
// takes to read what is due, so it reads the End-of-RIB this call follows.
func (w *observedBGPWriter) wakePostponedRefresh(fam family.Family) {
	if !w.postponedRefresh[fam] {
		return
	}
	peer := w.session.drainPeer()
	if peer == nil {
		return
	}
	select {
	case peer.postponedRefreshWake <- struct{}{}:
	default:
	}
}

// duePostponedRefreshes answers the kept families whose End-of-RIB is written.
// Each stays kept until its BoRR is accepted (sendEngineRefreshMarker).
func (s *Session) duePostponedRefreshes(ctx context.Context) ([]family.Family, error) {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer s.writeMu.Unlock()
	w := s.wireWriter
	if w == nil {
		return nil, ErrNotConnected
	}
	var due []family.Family
	for fam := range w.postponedRefresh {
		if w.sentEOR[fam] {
			due = append(due, fam)
		}
	}
	slices.SortFunc(due, func(a, b family.Family) int {
		return cmp.Or(cmp.Compare(a.AFI, b.AFI), cmp.Compare(a.SAFI, b.SAFI))
	})
	return due, nil
}

// answerPostponedRefreshes sends the whole answer to each refresh of the current
// session that waited for an End-of-RIB now written. It runs on the peer's
// readvertise worker: the goroutine that wrote the End-of-RIB still holds the
// session's writer when it wakes this.
func (p *Peer) answerPostponedRefreshes(ctx context.Context) {
	if p.reactor == nil {
		return
	}
	session := p.currentSession()
	if session == nil {
		return
	}
	due, err := session.duePostponedRefreshes(ctx)
	if err != nil {
		return // The worker is stopping, or the connection ended and is owed nothing.
	}
	for _, fam := range due {
		_, _, err := p.reactor.ResendDirectAndConfiguredForPeer(ctx, p, session, fam)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errAdjOutSession) {
			return // The session ended, and what it was owed with it.
		}
		sessionLogger().Warn("postponed route-refresh answer for rib-from-disable peer failed",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam, "error", refreshAnswerError(p, fam, err))
	}
}
