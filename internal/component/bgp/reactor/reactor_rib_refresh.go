// Design: docs/architecture/update-building.md -- reactor-answered refresh for peers with rib from disable (C-14).
// RFC: standards/rfc/short/rfc2918.md -- Section 4 re-advertisement of Adj-RIB-Out on ROUTE-REFRESH.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR/EoRR bracketing for peer-requested and local refreshes.
// Related: selected_refresh.go -- sendEngineRefreshMarker and engineRefreshHolder.
// Related: origin_direct.go -- directOriginTable snapshot and grouped direct writer.
// Related: peer_static_wire.go -- refreshStaticRoutesForFamily.
// Related: peer_initial_sync.go -- refreshDefaultOriginateRoutesForFamily.
// Related: refused_give_back.go -- refreshGivenBack.
package reactor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ResendDirectAndConfiguredForPeer re-advertises a single negotiated family's
// Adj-RIB-Out for a peer whose compiled bus filter sets `rib from disable`
// (C-14): BoRR (when Enhanced Route Refresh was negotiated), then configured
// static and default-originate routes (skipping any prefix held by a standing
// direct route), then standing direct routes from directOriginTable, then the
// configured routes that stand in for direct ones Ze could not send or that export
// policy denied, then EoRR. When the export filter of a route that the peer holds
// did not answer, that route was not sent again, so the EoRR is withheld and the
// answer is errRefreshUnanswered (RFC 7313 Section 4).
//
// Each route carries its current Adj-RIB-Out slot's stored sent receipt with
// ReplayRefresh so duplicate suppression does not withhold it, export policy
// is re-evaluated (denying a held route withdraws it), and permitted routes
// keep their owner and revision. Empty slots (previously denied by export
// policy) are announced fresh.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy."
// RFC 7313 Section 4: BoRR before re-advertisement, EoRR after completion.
//
// rpc.ErrEndOfRIBNotSent means that nothing was sent and the refresh is kept: the
// peer's worker answers it once the End-of-RIB of fam is written.
// Safe for concurrent use: one answer of a session is sent whole before the next.
func (r *Reactor) ResendDirectAndConfiguredForPeer(ctx context.Context, peer *Peer, session *Session, fam family.Family) (resent, refused int, err error) {
	if r == nil {
		return 0, 0, nil
	}
	if peer == nil {
		return 0, 0, nil
	}
	if session == nil {
		return 0, 0, nil
	}
	if !r.DeliveryGraph().PeerRIBFromDisabledAddrInInstance(peer.networkInstance(), peer.addrString) {
		return 0, 0, nil
	}
	if peer.currentSession() != session {
		return 0, 0, errAdjOutSession
	}
	if peer.State() != PeerStateEstablished {
		return 0, 0, ErrInvalidState
	}
	nc := peer.negotiated.Load()
	if nc == nil && session.negotiated != nil {
		nc = NewNegotiatedCapabilities(session.negotiated)
	}
	if nc == nil {
		return 0, 0, errAdjOutSession
	}
	if !nc.Has(fam) {
		return 0, 0, ErrFamilyNotNegotiated
	}
	if err := session.engineRefreshMu.LockContext(ctx); err != nil {
		return 0, 0, err
	}
	defer session.engineRefreshMu.Unlock()

	borrWritten, borrErr := session.sendEngineRefreshMarker(ctx, peer, fam, rpc.SelectedRefreshBegin)
	if borrErr != nil {
		return 0, 0, borrErr
	}

	// Snapshot standing direct routes before writing configured routes so a
	// prefix present in both sets is sent once, as the direct route, and the
	// configured route never overwrites it while the direct route stands.
	directEntries := r.directOrigins.snapshotPeer(peer, fam)

	var errs []error
	staticSent, staticRefused, staticErr := peer.refreshStaticRoutesForFamily(ctx, session, fam, directEntries)
	resent += staticSent
	refused += staticRefused
	if staticErr != nil {
		errs = append(errs, staticErr)
	}

	defSent, defRefused, defErr := peer.refreshDefaultOriginateRoutesForFamily(ctx, session, nc, fam, directEntries)
	resent += defSent
	refused += defRefused
	if defErr != nil {
		errs = append(errs, defErr)
	}

	newest := currentMsgID()
	directSent, directRefused, directErr := peer.sendDirectOriginEntries(ctx, session, nc, directEntries, true, bgptypes.ReplayRefresh)
	resent += directSent
	refused += directRefused
	if directErr != nil {
		errs = append(errs, directErr)
	}
	// A participant's route that was refused, or that export policy denied, leaves the
	// prefix to the configured one, and only the slot tells (refreshGivenBack).
	if len(directEntries) > 0 {
		givenSent, givenRefused, givenErr := peer.refreshGivenBack(ctx, session, nc, fam, directEntries, newest)
		resent += givenSent
		refused += givenRefused
		if givenErr != nil {
			errs = append(errs, givenErr)
		}
	}

	// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the
	// entire Adj-RIB-Out to the peer, it MUST send an EoRR message." The peer drops
	// at the EoRR each route it was not sent again. A route it holds whose export
	// filter did not answer is one of those, and nothing denied it. So the
	// re-advertisement is not complete, and the next refresh of the family closes it.
	if borrWritten && !errors.Is(errors.Join(errs...), errRefreshUnanswered) {
		if _, eorrErr := session.sendEngineRefreshMarker(ctx, peer, fam, rpc.SelectedRefreshEnd); eorrErr != nil {
			errs = append(errs, eorrErr)
		}
	}

	return resent, refused, errors.Join(errs...)
}

// refreshAnswerError is err, the failure of ResendDirectAndConfiguredForPeer for peer
// and fam, as an operator reads it. One that holds errRefreshUnanswered also gets the
// command that repeats the refresh of that peer in its own network instance.
func refreshAnswerError(peer *Peer, fam family.Family, err error) error {
	if !errors.Is(err, errRefreshUnanswered) {
		return err
	}
	return fmt.Errorf("%w: find the filter with 'ze show errors', then run '%s'", err,
		bgp.ResendCommand(peer.networkInstance(), peer.addrString, fam.String()))
}

// ResendRIBFromDisabledPeers is ResendRIBFromDisabledPeersInInstance for every
// negotiated family of the default instance. Safe for concurrent use.
func (r *Reactor) ResendRIBFromDisabledPeers(ctx context.Context, rawSel string) (resent, refused, peers int, err error) {
	return r.ResendRIBFromDisabledPeersInInstance(ctx, "", rawSel, family.Family{})
}

// ResendRIBFromDisabledPeersInInstance re-advertises filterFam (or every negotiated
// family when filterFam is zero) for every established peer of instance ("" or
// "default" = default instance) that rawSel names by address, name or AS, and
// whose compiled bus filter sets `rib from disable` (`clear bgp rib out`, C-14).
// The caller MUST have judged whether the sender of the command can reach those
// peers. When a family waits for its End-of-RIB, the error is a
// *ribevents.PostponedRefreshError that names it, and the counts are those of the
// other families. Safe for concurrent use.
func (r *Reactor) ResendRIBFromDisabledPeersInInstance(ctx context.Context, instance, rawSel string, filterFam family.Family) (resent, refused, peers int, err error) {
	if r == nil {
		return 0, 0, 0, nil
	}
	var sel *selector.Selector
	if rawSel == "" {
		sel = selector.All()
	} else {
		var parseErr error
		sel, parseErr = selector.Parse(rawSel)
		if parseErr != nil {
			return 0, 0, 0, parseErr
		}
	}
	graph := r.DeliveryGraph()
	if graph == nil {
		return 0, 0, 0, nil
	}

	r.mu.RLock()
	named, err := (&reactorAPIAdapter{r: r}).getMatchingPeersSelInInstance(instance, sel, announceOrigin(plugin.OperatorSender()))
	if err != nil {
		r.mu.RUnlock()
		return 0, 0, 0, err
	}
	matched := make([]*Peer, 0, len(named))
	for _, peer := range named {
		if peer.State() != PeerStateEstablished {
			continue
		}
		if !graph.PeerRIBFromDisabledAddrInInstance(peer.networkInstance(), peer.addrString) {
			continue
		}
		matched = append(matched, peer)
	}
	r.mu.RUnlock()

	slices.SortFunc(matched, func(a, b *Peer) int {
		return cmp.Compare(a.addrString, b.addrString)
	})

	var errs []error
	var postponed []ribevents.PostponedRefresh
	for _, peer := range matched {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = append(errs, ctxErr)
			break
		}
		session := peer.currentSession()
		if session == nil {
			continue
		}
		nc := peer.negotiated.Load()
		if nc == nil && session.negotiated != nil {
			nc = NewNegotiatedCapabilities(session.negotiated)
		}
		if nc == nil {
			continue
		}
		var families []family.Family
		if filterFam == (family.Family{}) {
			families = nc.Families()
		} else {
			if !nc.Has(filterFam) {
				continue
			}
			families = []family.Family{filterFam}
		}
		if len(families) == 0 {
			continue
		}
		peers++
		for _, fam := range families {
			if ctxErr := ctx.Err(); ctxErr != nil {
				errs = append(errs, ctxErr)
				break
			}
			fSent, fRefused, fErr := r.ResendDirectAndConfiguredForPeer(ctx, peer, session, fam)
			resent += fSent
			refused += fRefused
			// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
			if errors.Is(fErr, errBoRRBeforeEOR) {
				postponed = append(postponed, ribevents.NewPostponedRefresh(peer.Settings().Address, fam,
					ribevents.RefreshPostponedForEndOfRIB))
				continue
			}
			if fErr != nil {
				errs = append(errs, refreshAnswerError(peer, fam, fErr))
			}
		}
	}
	if len(postponed) > 0 {
		return resent, refused, peers, &ribevents.PostponedRefreshError{Postponed: postponed, Failure: errors.Join(errs...)}
	}
	return resent, refused, peers, errors.Join(errs...)
}

// ResendRIBFromDisabledPeers delegates the resends of `clear bgp rib out` in the
// network instance named instance ("" = default) for `rib from disable` peers from
// the plugin command front to the reactor.
func (a *reactorAPIAdapter) ResendRIBFromDisabledPeers(ctx context.Context, instance, rawSel string) (resent, refused, peers int, err error) {
	return a.ResendRIBFromDisabledPeersFamily(ctx, instance, rawSel, family.Family{})
}

// ResendRIBFromDisabledPeersFamily is ResendRIBFromDisabledPeers for one family, or
// for every negotiated one when filterFam is zero.
func (a *reactorAPIAdapter) ResendRIBFromDisabledPeersFamily(ctx context.Context, instance, rawSel string, filterFam family.Family) (resent, refused, peers int, err error) {
	if a == nil {
		return 0, 0, 0, nil
	}
	if a.r == nil {
		return 0, 0, 0, nil
	}
	return a.r.ResendRIBFromDisabledPeersInInstance(ctx, instance, rawSel, filterFam)
}
