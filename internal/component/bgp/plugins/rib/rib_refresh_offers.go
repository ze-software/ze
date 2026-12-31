// Design: docs/architecture/plugin/rib-storage-design.md -- a route that a refresh cannot send, and the one pair of markers of a family.
// Related: rib_refresh_postponed.go -- the kept family, whose prefixes are offered again
// Related: rib_selected_refresh.go -- answerRefresh, the whole answer to one refresh
// Related: rib_commands.go -- resendFamiliesBracketed, the refresh a command starts
package rib

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	// errReplayAnswerLost says that the time of a request ended with no answer.
	errReplayAnswerLost = errors.New("the engine gave no answer within the time of the request")
	errReplayRouteKey   = errors.New("a sent route has no valid key, so it cannot be offered again")
	// errReplayInputUnreadable says why a row is left out of a refresh
	// (ribOutEntry.stampReplayInput).
	errReplayInputUnreadable = errors.New("the export input recorded for a sent route cannot be read, so export policy cannot judge that route again")
	// errRefreshBracketTaken says that `clear bgp rib out-excluding-owner` sent a
	// BoRR for the family, so the refresh starts again when that command ends.
	errRefreshBracketTaken = errors.New("clear bgp rib out-excluding-owner started its own refresh of this family")
	// errRefreshSuperseded says that a later refresh of the family sent a BoRR and
	// answers this request too.
	errRefreshSuperseded = errors.New("a later refresh of this family started on the session")
	// errRefreshMarkedAgain says that the BoRR of a later refresh of the family can
	// have left, and that nothing followed it. No other refresh answers this request,
	// so it starts again as a whole.
	errRefreshMarkedAgain = errors.New("the BoRR of a later refresh of this family got no answer")
	// errBoRRNotSent says that nothing of a refresh left, so the peer keeps what it
	// has. errBoRRUnanswered says that the BoRR can have left, and nothing after it.
	errBoRRNotSent    = errors.New("the BoRR did not leave, so no route followed")
	errBoRRUnanswered = errors.New("the engine did not say whether the BoRR left, so no route followed it")
	// errBoRRHeldForSentRoutes says why `clear bgp rib out-excluding-owner` asks for no
	// BoRR of a family while awaitsSentEvent holds.
	errBoRRHeldForSentRoutes = fmt.Errorf("%w: %w", errBoRRNotSent, errRefreshEventsPending)
)

// borrFailure names what the failed request for a BoRR left at the peer. ctx,
// output and err are those of the request, and err MUST NOT be nil.
func borrFailure(ctx context.Context, output *rpc.UpdateRouteOutput, err error) error {
	if isReplayAnswerLost(ctx, output, err) {
		return fmt.Errorf("%w: %w", errBoRRUnanswered, err)
	}
	return fmt.Errorf("%w: %w", errBoRRNotSent, err)
}

// refreshBracket orders the BoRR and EoRR of one family on one session. A BoRR
// makes the peer mark every route again, so an EoRR of an earlier refresh would
// remove what that refresh sent before it: only the last BoRR gets an EoRR.
// Safe for concurrent use. mu is held across the request of a marker, and is
// taken before RIBManager.peerMu.
type refreshBracket struct {
	mu sync.Mutex
	// generation counts the BoRRs that were accepted or got no answer.
	generation uint64
	// overtaken is what the last BoRR means for a refresh that sent an earlier one:
	// errRefreshBracketTaken, errRefreshSuperseded or errRefreshMarkedAgain.
	overtaken error
	// excluding counts the running owner-excluded commands that sent a BoRR.
	excluding int
}

// refreshTurn is one accepted BoRR.
type refreshTurn struct {
	bracket    *refreshBracket
	generation uint64
	// lastUpdate is rpc.UpdateRouteOutput.LastUpdateID of the BoRR. The routes MUST
	// NOT be read as the whole Adj-RIB-Out before its sent event is applied
	// (refreshReadable).
	lastUpdate uint64
}

// refreshBracketOf answers the bracket of fam on target's session. A session that
// is not the current one gets a bracket of its own that nothing keeps. Caller
// MUST NOT hold peerMu.
func (r *RIBManager) refreshBracketOf(target replayDestination, fam family.Family) *refreshBracket {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	meta := r.peerMeta[target.owner]
	if meta == nil {
		return &refreshBracket{}
	}
	if target.session == 0 {
		return &refreshBracket{}
	}
	if meta.refreshSession != target.session {
		return &refreshBracket{}
	}
	key := postponedKey(target, fam)
	bracket := r.postponed.brackets[key]
	if bracket == nil {
		bracket = &refreshBracket{}
		if r.postponed.brackets == nil {
			r.postponed.brackets = make(map[postponedRefreshKey]*refreshBracket)
		}
		r.postponed.brackets[key] = bracket
	}
	return bracket
}

// openRefresh sends the BoRR of a refresh of fam. No route and no EoRR may follow
// an error: an owner-excluded command holds the family (errRefreshBracketTaken),
// the End-of-RIB is not sent yet (rpc.ErrEndOfRIBNotSent), the session ended, or a
// refreshFailure for every other reason. A peer that is owed no marker gives no
// error. Caller MUST NOT hold peerMu.
//
// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either initiated locally, or in response to a "normal route refresh request" from the peer, the speaker MUST send a BoRR message."
func (r *RIBManager) openRefresh(target replayDestination, fam family.Family) (refreshTurn, error) {
	bracket := r.refreshBracketOf(target, fam)
	bracket.mu.Lock()
	defer bracket.mu.Unlock()
	if bracket.excluding != 0 {
		return refreshTurn{}, errRefreshBracketTaken
	}
	lastUpdate, err := r.sendRefreshMarkerAnswer(target, peerMarkerBoRR, fam)
	if errors.Is(err, rpc.ErrEndOfRIBNotSent) {
		return refreshTurn{}, err
	}
	if isReplaySessionEnded(err) {
		return refreshTurn{}, err
	}
	if err != nil {
		failure := borrFailure(context.Background(), nil, err)
		if errors.Is(failure, errBoRRUnanswered) {
			// The BoRR can have marked each route that another refresh sent before it,
			// so that refresh gets no EoRR, and starts again when it reaches its end.
			bracket.generation++
			bracket.overtaken = errRefreshMarkedAgain
		}
		return refreshTurn{}, newRefreshFailure(target.peer, fam, failure)
	}
	bracket.generation++
	bracket.overtaken = errRefreshSuperseded
	return refreshTurn{bracket: bracket, generation: bracket.generation, lastUpdate: lastUpdate}, nil
}

// openExcludedRefresh sends the BoRR of an owner-excluded command and holds the
// family for it. The caller MUST pass each bracket added to held to
// releaseExcludedRefreshes once the command ends. A refresh that is kept for the
// family starts again as a whole after that: this BoRR marked its routes again.
// The error of a BoRR that failed is the ended session, rpc.ErrEndOfRIBNotSent, or
// errBoRRNotSent or errBoRRUnanswered with the cause. It is errBoRRHeldForSentRoutes
// when the refresh would have to wait for a sent event: this command keeps nothing.
func (r *RIBManager) openExcludedRefresh(ctx context.Context, target replayDestination, fam family.Family, held *[]*refreshBracket) (refreshTurn, error) {
	if r.awaitsSentEvent(target, fam) {
		return refreshTurn{}, errBoRRHeldForSentRoutes
	}
	bracket := r.refreshBracketOf(target, fam)
	bracket.mu.Lock()
	defer bracket.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return refreshTurn{}, fmt.Errorf("%w: %w", errBoRRNotSent, err)
	}
	output, err := r.sendExcludedReplay(ctx, target, rpc.UpdateRouteInput{PeerMarker: peerMarkerBoRR, MarkerFamily: fam.String()})
	if errors.Is(err, rpc.ErrEndOfRIBNotSent) {
		return refreshTurn{}, err
	}
	if isExcludedSessionEnded(err) {
		return refreshTurn{}, err
	}
	if err != nil {
		failure := borrFailure(ctx, output, err)
		if errors.Is(failure, errBoRRUnanswered) {
			// The BoRR can have marked each route that a kept refresh sent, so that
			// refresh starts again: the peer would remove those routes at its EoRR.
			bracket.generation++
			bracket.overtaken = errRefreshBracketTaken
			r.restartPostponedRefresh(postponedKey(target, fam))
		}
		return refreshTurn{}, failure
	}
	bracket.generation++
	bracket.overtaken = errRefreshBracketTaken
	bracket.excluding++
	*held = append(*held, bracket)
	r.restartPostponedRefresh(postponedKey(target, fam))
	turn := refreshTurn{bracket: bracket, generation: bracket.generation}
	if output != nil {
		turn.lastUpdate = output.LastUpdateID
	}
	return turn, nil
}

// releaseExcludedRefreshes lets the refreshes kept meanwhile start.
func releaseExcludedRefreshes(held []*refreshBracket) {
	for _, bracket := range held {
		bracket.mu.Lock()
		bracket.excluding--
		bracket.mu.Unlock()
	}
}

// close runs send, which sends the EoRR, unless a later BoRR left or can have left.
// It answers refreshBracket.overtaken then.
func (turn refreshTurn) close(send func() error) error {
	turn.bracket.mu.Lock()
	defer turn.bracket.mu.Unlock()
	if turn.bracket.generation == turn.generation {
		return send()
	}
	return turn.bracket.overtaken
}

// refreshOffers is what one refresh of one family learned from its offers. A
// family that is kept takes it along. NOT safe for concurrent use.
type refreshOffers struct {
	turn refreshTurn
	// skipFilters says that a plugin's export filter did not answer in time, so no
	// later offer waits for one (bgptypes.SkipPluginFiltersMeta).
	skipFilters bool
	// unsettled holds the keys that are neither sent nor withdrawn, and can be
	// offered again.
	unsettled map[ribOutKey]struct{}
	// unanswered, refused and ended are the first failure of each kind: an export
	// filter gave no answer, the engine refused an offer for another reason, the
	// session ended.
	unanswered, refused, ended error
	// unrecorded says that a route sent before the BoRR can be missing from these
	// offers, because its sent event was not applied (answerOpened).
	unrecorded bool
	// stillWithdrawn counts the routes for noteStillWithdrawn, and stillWithdrawnWhy
	// is the first reason.
	stillWithdrawn    int
	stillWithdrawnWhy error
	// excludedOwner is the source owner that `clear bgp rib out-excluding-owner`
	// leaves out, empty in every other refresh.
	excludedOwner string
}

// note records what became of the offer of keys, whose answer was err.
func (o *refreshOffers) note(err error, keys ...ribOutKey) {
	if err == nil {
		return
	}
	switch {
	case isReplaySessionEnded(err):
		if o.ended == nil {
			o.ended = err
		}
	case errors.Is(err, rpc.ErrExportFilterUnanswered):
		if o.unanswered == nil {
			o.unanswered = err
		}
	case isReplayUnsettled(err):
		if o.unsettled == nil {
			o.unsettled = make(map[ribOutKey]struct{}, len(keys))
		}
		for _, key := range keys {
			o.unsettled[key] = struct{}{}
		}
	default:
		if o.refused == nil {
			o.refused = err
		}
	}
}

// noteLeftOut records routes that the refresh could not offer, because their
// recorded export input cannot be read. The peer holds them, so the family fails.
func (o *refreshOffers) noteLeftOut(routes int) {
	if routes == 0 {
		return
	}
	o.note(leftOutError(routes))
}

// leftOutError says how many routes stampReplayInput left out of a refresh.
func leftOutError(routes int) error {
	return fmt.Errorf("routes left out of the refresh: %d: %w", routes, errReplayInputUnreadable)
}

// isReplayUnsettled reports whether err says that the route can be offered again
// later: the engine held it back, a newer write overtook it, or the session kept
// changing for each try of its transaction.
func isReplayUnsettled(err error) bool {
	if isRouteHeldBack(err) {
		return true
	}
	if errors.Is(err, errReplayAdmissionChurn) {
		return true
	}
	return errors.Is(err, errReplayReceiptOvertaken)
}

// isRouteHeldBack reports whether err is the engine's answer that it left an
// offered route alone: an election owes it, a newer write overtook it, or its
// source can no longer send it, and the RIB replaces or removes the row.
func isRouteHeldBack(err error) bool {
	if errors.Is(err, rpc.ErrRouteUnsettled) {
		return true
	}
	return errors.Is(err, rpc.ErrRouteSourceEnded)
}

// stamp makes the offer that meta belongs to ask no plugin's filter, once one did
// not answer in time. A nil receiver belongs to no refresh and does nothing.
func (o *refreshOffers) stamp(meta map[string]any) {
	if o == nil {
		return
	}
	if o.skipFilters {
		meta[bgptypes.SkipPluginFiltersMeta] = true
	}
}

// learn reads from the answer to one offer whether a filter did not answer in
// time. A lost answer counts as one: the engine asks its filters inside the
// request. A nil receiver does nothing.
func (o *refreshOffers) learn(work context.Context, output *rpc.UpdateRouteOutput, err error) {
	if o == nil {
		return
	}
	if isReplayAnswerLost(work, output, err) {
		o.skipFilters = true
		return
	}
	if output != nil && output.FilterTimedOut {
		o.skipFilters = true
	}
}

// isReplayAnswerLost reports whether the request of work ended with no answer
// because its time ran out.
func isReplayAnswerLost(work context.Context, output *rpc.UpdateRouteOutput, err error) bool {
	if err == nil {
		return false
	}
	if output != nil {
		return false
	}
	if errors.Is(err, errReplayAnswerLost) {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return errors.Is(work.Err(), context.DeadlineExceeded)
}

// refreshKept says that a refresh sent every route it could, and that the EoRR
// waits for the prefixes left in offers.
type refreshKept struct{ offers *refreshOffers }

func (kept *refreshKept) Error() string {
	var tb textbuf.Buffer
	return tb.Int(int64(len(kept.offers.unsettled))).Str(" prefixes of the refresh cannot be sent yet").String()
}

// refreshFailure is a refresh of one family that ended without its EoRR, as a
// command reports it.
type refreshFailure struct {
	Address string `json:"address"`
	Family  string `json:"family"`
	Reason  string `json:"reason"`
	cause   error
}

func newRefreshFailure(peer netip.Addr, fam family.Family, cause error) *refreshFailure {
	return &refreshFailure{Address: peer.String(), Family: fam.String(), Reason: singleLineText(cause.Error()), cause: cause}
}

func (failure *refreshFailure) Error() string {
	var tb textbuf.Buffer
	return tb.Str("the refresh of ").Str(failure.Family).Str(" for ").Str(failure.Address).
		Str(" ended without an EoRR: ").Str(failure.Reason).String()
}

func (failure *refreshFailure) Unwrap() error { return failure.cause }

// repair is the command that asks for the same refresh again. instance MUST be the
// network instance of the RIB that ran the refresh: another one can have a peer at the
// same address.
func (failure *refreshFailure) repair(instance string) string {
	return bgp.ResendCommand(instance, failure.Address, failure.Family)
}

// finishRefresh ends a refresh of fam whose routes were all offered. The EoRR
// leaves only when each of them was sent, withdrawn or settled, because the peer
// then removes every route it was not sent again. Otherwise the answer is the
// ended session, a refreshFailure, a refreshKept, or what refreshTurn.close answers
// after a later BoRR. A failure outranks the kept prefixes: nothing is offered
// again then. Caller MUST NOT hold peerMu.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
func (r *RIBManager) finishRefresh(target replayDestination, fam family.Family, offers *refreshOffers) error {
	offers.logStillWithdrawn(r.networkInstance, target, fam)
	switch {
	case offers.ended != nil:
		return offers.ended
	case offers.unrecorded:
		// It outranks the others, because the family stays owed for it. They are named too.
		return newRefreshFailure(target.peer, fam, errors.Join(errSentRoutesUnrecorded, offers.unanswered, offers.refused))
	case offers.unanswered != nil:
		return newRefreshFailure(target.peer, fam, offers.unanswered)
	case offers.refused != nil:
		return newRefreshFailure(target.peer, fam, offers.refused)
	}
	return offers.turn.close(func() error {
		if len(offers.unsettled) != 0 {
			return &refreshKept{offers: offers}
		}
		err := r.sendRefreshMarker(target, peerMarkerEoRR, fam)
		if err == nil {
			return nil
		}
		if isReplaySessionEnded(err) {
			return err
		}
		return newRefreshFailure(target.peer, fam, fmt.Errorf("every route was offered, and the EoRR did not leave: %w", err))
	})
}

// replayOffer is one or more commands that offer routes sharing one sent route,
// without a replay transaction.
type replayOffer struct {
	commands []string
	// again replaces commands when an answer was lost. The lost command can have
	// moved the cursor, so again MUST NOT depend on it.
	again      []string
	route      *Route
	sentID     uint64
	staleLevel uint8
	epoch      uint64
}

// offerReplay sends offer to target. A lost answer is offered once more, now
// asking no filter: one lost answer does not fail the family, and a second one in
// a row is no filter's. A key the engine held back answers isRouteHeldBack for the
// whole offer. A failure the refresh cannot offer again is reported. Caller MUST
// NOT hold peerMu.
func (r *RIBManager) offerReplay(ctx context.Context, target replayDestination, offer *replayOffer, offers *refreshOffers) error {
	err := r.offerReplayCommands(ctx, target, offer, offer.commands, offers)
	if errors.Is(err, errReplayAnswerLost) {
		r.updateRouteContext(ctx, target.peer.String())
		err = r.offerReplayCommands(ctx, target, offer, offer.again, offers)
	}
	if err == nil {
		return nil
	}
	if errors.Is(err, errReplayDestinationEnded) {
		return err
	}
	if isReplayUnsettled(err) {
		return err
	}
	r.reportForwardRefused(forwardOpUpdateRoute, target.peer.String(), "", err)
	return err
}

// offerReplayCommands sends commands in order. One that the engine held a route
// back from does not stop the others: the engine took its attributes, so the
// cursor holds them for the next command.
func (r *RIBManager) offerReplayCommands(ctx context.Context, target replayDestination, offer *replayOffer, commands []string, offers *refreshOffers) error {
	var heldBack error
	for _, command := range commands {
		meta := replayRequestMeta(offer.route, offer.sentID, offer.staleLevel)
		offers.stamp(meta)
		output, err := r.sendReplayResult(ctx, target, rpc.UpdateRouteInput{
			Command: command, Meta: meta, SourcePolicyEpoch: offer.epoch,
		})
		offers.learn(ctx, output, err)
		if err == nil {
			continue
		}
		if !isRouteHeldBack(err) {
			return err
		}
		if heldBack == nil {
			heldBack = err
		}
	}
	return heldBack
}

// offerRoute offers one sent route without a replay transaction.
func (r *RIBManager) offerRoute(ctx context.Context, target replayDestination, route *Route, offers *refreshOffers) {
	command := []string{formatRouteCommand(route)}
	err := r.offerReplay(ctx, target, &replayOffer{commands: command, again: command, route: route,
		sentID: route.MsgID, staleLevel: route.StaleLevel, epoch: route.SourcePolicyEpoch}, offers)
	if err == nil {
		return
	}
	key, valid := ribOutKeyForFamilyRoute(route)
	if !valid && isReplayUnsettled(err) {
		offers.note(errReplayRouteKey)
		return
	}
	offers.note(err, key)
}

// replayGroupKeys answers the Adj-RIB-Out keys of group.
func replayGroupKeys(group *replayGroup) ([]ribOutKey, error) {
	keys := make([]ribOutKey, 0, len(group.Prefixes))
	route := *group.Route
	for _, prefix := range group.Prefixes {
		route.Prefix = prefix
		if group.Route.RawNLRI != "" {
			route.RawNLRI = prefix
		}
		key, valid := ribOutKeyForFamilyRoute(&route)
		if !valid {
			return nil, errReplayRouteKey
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// offerHeld offers the Adj-RIB-Out row held through a replay transaction.
func (r *RIBManager) offerHeld(ctx context.Context, target replayDestination, fam family.Family, key ribOutKey, route *Route, held *ribOutEntry, offers *refreshOffers, send replaySendFunc) {
	offers.note(r.executeReplayTransition(ctx, &replayTransitionRequest{
		target:        target,
		family:        fam,
		key:           key,
		addPath:       held.AddPath,
		configuredKey: held.ConfigStatic && held.LocalOrigin,
		staleLevel:    route.StaleLevel,
		route:         route,
		held:          held,
		offers:        offers,
	}, send), key)
}

// offerPending offers a route that policy withdrew earlier through a replay
// transaction. Only an ended session, a lost answer and the end of ctx are errors,
// and the caller MUST stop at one and give it to offers.note. After every other
// refusal, a filter without an answer included, the route is settled: the peer was
// sent its withdrawal, so no BoRR marked it and no EoRR can remove it. The entry
// stays, and the next refresh offers it again. Caller MUST NOT hold peerMu.
func (r *RIBManager) offerPending(ctx context.Context, target replayDestination, fam family.Family, pending *pendingDesiredEntry, offers *refreshOffers, send replaySendFunc) error {
	r.peerMu.RLock()
	staleLevel := r.pendingStaleLevelLocked(pending)
	r.peerMu.RUnlock()
	route := pending.toRoute(staleLevel)
	if route == nil {
		return nil // The peer does not hold it, and stampReplayInput logged why.
	}
	err := r.executeReplayTransition(ctx, &replayTransitionRequest{
		target:        target,
		family:        fam,
		key:           pending.key,
		addPath:       pending.addPath,
		configuredKey: pending.configStatic && pending.localOrigin,
		excludedOwner: offers.excludedOwner,
		staleLevel:    staleLevel,
		route:         route,
		pending:       pending,
		offers:        offers,
	}, send)
	if err == nil {
		return nil
	}
	if isReplaySessionEnded(err) {
		return err
	}
	if ctx.Err() != nil {
		return err
	}
	if isReplayAnswerLost(ctx, nil, err) {
		return err
	}
	if !isReplayUnsettled(err) {
		offers.noteStillWithdrawn(1, err)
	}
	return nil
}

// noteStillWithdrawn records routes that policy withdrew earlier and that why kept
// away from the peer. They do not fail the refresh (offerPending).
func (o *refreshOffers) noteStillWithdrawn(routes int, why error) {
	if routes == 0 {
		return
	}
	o.stillWithdrawn += routes
	if o.stillWithdrawnWhy == nil {
		o.stillWithdrawnWhy = why
	}
}

// logStillWithdrawn reports once what noteStillWithdrawn recorded since the last
// call: no answer names those routes.
func (o *refreshOffers) logStillWithdrawn(instance string, target replayDestination, fam family.Family) {
	if o.stillWithdrawn == 0 {
		return
	}
	retry := refreshFailure{Address: target.peer.String(), Family: fam.String()}
	logger().Warn("route refresh left out routes that policy withdrew earlier: the peer does not hold them, and the next refresh offers them again",
		"peer", target.peer, "session", target.session, "family", fam, "routes", o.stillWithdrawn, "first-error", o.stillWithdrawnWhy,
		"code", codeDoctorBGPSelectedOutput, "fix", retry.repair(instance))
	o.stillWithdrawn, o.stillWithdrawnWhy = 0, nil
}

// offerWithdrawnRoutes offers, for a refresh that a command started, the routes
// that policy withdrew earlier. resent counts those that the peer holds again, and
// refused those left when the session ended or an answer was lost. One that stays
// withdrawn for another reason is in neither. Caller MUST NOT hold peerMu.
func (r *RIBManager) offerWithdrawnRoutes(ctx context.Context, target replayDestination, fam family.Family, withdrawn []*pendingDesiredEntry, offers *refreshOffers) (resent, refused int) {
	if len(withdrawn) == 0 {
		return 0, 0
	}
	send := r.refreshTransactions(target)
	if send == nil {
		offers.noteStillWithdrawn(len(withdrawn), errReplayTransactionsUnsupported)
		return 0, 0
	}
	if offers.ended != nil {
		return 0, len(withdrawn)
	}
	for i, route := range withdrawn {
		if err := r.offerPending(ctx, target, fam, route, offers, send); err != nil {
			offers.note(err)
			return resent, len(withdrawn) - i
		}
		r.peerMu.RLock()
		_, sent := r.ribOut.Get(target.owner, fam, route.key)
		r.peerMu.RUnlock()
		if sent {
			resent++
		}
	}
	return resent, 0
}

// refreshTransactions answers the sender of replay transactions to target, nil
// when the engine or the uncaptured destination has none.
func (r *RIBManager) refreshTransactions(target replayDestination) replaySendFunc {
	if target.session == 0 {
		return nil
	}
	if !r.supportsReplayTransactions() {
		return nil
	}
	return r.defaultReplaySend()
}

// resumeRefresh offers the prefixes that a kept refresh of fam still owes, each
// with the row of this moment, and ends the refresh when none is left. A prefix
// with no row and no route that policy withdrew is settled: the client was sent
// its withdrawal. Caller MUST NOT hold peerMu.
func (r *RIBManager) resumeRefresh(ctx context.Context, target replayDestination, fam family.Family, offers *refreshOffers) error {
	owed := offers.unsettled
	offers.unsettled = nil
	for key := range owed {
		if err := ctx.Err(); err != nil {
			return err
		}
		r.offerKeptKey(ctx, target, fam, key, offers)
		if offers.stopped() {
			break
		}
	}
	return r.finishAnswer(ctx, target, fam, offers)
}

// stopped reports whether no later route is offered: the session ended, or the
// engine refused an offer for a reason that neither waiting nor a filter explains.
func (o *refreshOffers) stopped() bool {
	if o.ended != nil {
		return true
	}
	return o.refused != nil
}

func (r *RIBManager) offerKeptKey(ctx context.Context, target replayDestination, fam family.Family, key ribOutKey, offers *refreshOffers) {
	send := r.refreshTransactions(target)
	r.peerMu.RLock()
	route, _, held, exists, err := r.rebuildExcludedRowLocked(target.owner, fam, key)
	var withdrawn *pendingDesiredEntry
	if !exists && send != nil {
		withdrawn = r.pendingDesiredOfKeyLocked(target, fam, key)
	}
	r.peerMu.RUnlock()
	if err != nil {
		offers.note(err)
		return
	}
	if withdrawn != nil {
		defer withdrawn.release()
		offers.note(r.offerPending(ctx, target, fam, withdrawn, offers, send))
		return
	}
	if !exists {
		return
	}
	defer held.release()
	if send == nil {
		r.offerRoute(ctx, target, route, offers)
		return
	}
	r.offerHeld(ctx, target, fam, key, route, &held, offers, send)
}

// finishAnswer is finishRefresh for a refresh that has nobody to tell, so a
// failure is logged here.
func (r *RIBManager) finishAnswer(ctx context.Context, target replayDestination, fam family.Family, offers *refreshOffers) error {
	err := r.finishRefresh(target, fam, offers)
	if ctx.Err() != nil {
		return ctx.Err() // The plugin is stopping, and its refreshes with it.
	}
	if isReplaySessionEnded(err) {
		if errors.Is(err, rpc.ErrTargetSessionRetired) {
			r.settleReplaySessionRetired(target.owner, target.session, err)
		}
		logger().Warn("refresh replay stopped before EoRR: its destination session ended", "peer", target.peer,
			"session", target.session, "family", fam, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
		return err
	}
	logRefreshFailure(r.networkInstance, target, fam, err)
	return err
}

// logRefreshFailure reports err when it is a refreshFailure, for a refresh that has
// nobody to tell.
func logRefreshFailure(instance string, target replayDestination, fam family.Family, err error) {
	failure, failed := errors.AsType[*refreshFailure](err)
	if !failed {
		return
	}
	logger().Warn("route refresh failed: no EoRR was sent, so the peer keeps the routes it was not sent again",
		"peer", target.peer, "session", target.session, "family", fam, "error", failure.cause,
		"code", codeDoctorBGPSelectedOutput, "fix", failure.repair(instance))
}
