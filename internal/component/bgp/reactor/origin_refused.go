// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: peer_send.go -- sendUpdateOwnedWithSplit, the send that can refuse a route
// Related: session_ownership.go -- adjOutWrite.allow decides which held routes a withdrawal may remove
// Related: reactor_api_batch.go -- the direct rail and its hand-back of a displaced RIB route
// Related: forward_pool.go -- the forward worker's refusal of an originated item

package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"math"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedRunOctets bounds the NLRI octets one withdrawal of refused routes is
// built from. The splitter cuts it again at the session's own message size.
const refusedRunOctets = message.MaxMsgLen

// errNextHopPeerOwn refuses a command whose next hop, after export policy, is the
// address of the peer it goes to. The writer has counted and logged the refusal.
//
// RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL NOT be
// advertised to a peer using an address of that peer as NEXT_HOP."
var errNextHopPeerOwn = errors.New("the next hop is the peer's own address; announce the route with a next hop this peer can reach")

// itemOriginSlot returns the kind of origin whose route item announces, as the
// writer records it in the slot (adjRIBOutRoute.originSlot).
func itemOriginSlot(item *fwdItem) originSlotKind {
	switch {
	case item == nil:
		return originSlotOther
	case item.slotOrigin != originSlotOther:
		return item.slotOrigin
	case item.configStatic:
		return originSlotStatic
	case !isDirectOriginWrite(item):
		return originSlotOther
	case item.directOrigin:
		return originSlotParticipant
	}
	return originSlotOperator
}

// writerOrigin returns the kind of origin of the route being written. Caller
// MUST hold writeMu.
func (s *Session) writerOrigin() originSlotKind {
	if s.sentForward == nil {
		return s.heldOrigin
	}
	return itemOriginSlot(s.sentForward)
}

// recordOrigin records in entry the kind of origin that the route being written
// has, once the peer holds that route. A write under a sent receipt repeats the
// route of that receipt, whose origin the slot keeps, unless the write names its
// own: a refresh sends a configured or a participant's route under the receipt of
// the slot it finds, which can be another origin's. The RIB's replay on a new
// session names a route by the message ID it had on the one before, and the
// operator's routes are told from a named commit's by it. Caller MUST hold writeMu
// and the table's mutex.
func (w *adjOutWrite) recordOrigin(entry *adjRIBOutRoute) {
	origin := w.session.writerOrigin()
	if item := w.session.sentForward; item != nil && item.authority == adjOutInitial && item.initialLocal {
		if _, operator := w.table.operatorSent[item.expectedMessage]; operator {
			origin = originSlotOperator
		}
	}
	if item := w.session.sentForward; item != nil && item.authority == adjOutExpected && origin == originSlotOther {
		return
	}
	entry.origin = origin
}

// sparesSlotOf reports whether a withdrawal that item makes leaves a slot alone
// because an origin of another kind, held, sent the route in it.
//
// A withdrawal that stands in for an announcement takes back only what its own
// kind of origin sent, whether the announcement was refused or export policy
// denied it, and whether or not it names a sent receipt: a refresh sends a
// recorded route under the receipt of the route it finds in the slot, which can be
// another origin's. So does each withdrawal of a configured route. A static
// default route and `default-originate` share one slot, and a command, a
// participant, a named commit or a received route can have taken the slot since. A
// command to withdraw names no origin, and takes the route whoever sent it. The
// withdrawal of a participant that ended spares each origin known to be another.
func (item *fwdItem) sparesSlotOf(held originSlotKind) bool {
	if item.endsParticipant {
		return held.replacedParticipant()
	}
	named := item.refusedAfter != 0 || item.slotOrigin != originSlotOther
	if named {
		return held != item.slotOrigin
	}
	own := itemOriginSlot(item)
	return own.configured() && held != own
}

// refuseOwnNextHop settles a write of body that was withheld because its next hop
// is the peer's own address. The rail that sent the item learns of it from the
// item, and withdraws the version the peer holds itself when it says so.
// Otherwise that version is withdrawn here. Caller MUST hold writeMu.
func (s *Session) refuseOwnNextHop(body []byte) error {
	item := s.sentForward
	if item == nil {
		return s.withdrawRefusedLocked(body, nil, currentMsgID())
	}
	item.ownNextHop = true
	if item.withheld != nil {
		s.noteWithheld(item.withheld, body, withheldNextHop)
	}
	if item.settlesOwnNextHop {
		return nil
	}
	return s.withdrawRefusedLocked(body, item, currentMsgID())
}

// writeSelectedItems writes the items of one selected route. An item refused for
// the route itself ends the loop without an error and is noted in work, whose
// writer then retires the version the peer holds. Any other failure is returned.
// Caller MUST hold writeMu.
func (s *Session) writeSelectedItems(work *selectedWrite, items []fwdItem) error {
	for i := range items {
		pendingBefore := len(s.aigpPending)
		err := s.writeSelectedItem(&items[i])
		if items[i].ownNextHop {
			work.refused = errNextHopPeerOwn
		}
		if err == nil {
			continue
		}
		if !isRouteScopedSendError(err) {
			return err
		}
		discardPendingAIGPSince(s, pendingBefore)
		work.refused = err
		return nil
	}
	return nil
}

// refusedSelection counts and logs the refusal of work, whose earlier version has
// left the peer, and returns the receipt that tells the selecting process so. The
// writer has done both for a next hop that is the peer's own address.
func refusedSelection(peer *Peer, work *selectedWrite) rpc.SelectedRouteResult {
	cause := selectedRefusalCause(work.refused)
	if !errors.Is(work.refused, errNextHopPeerOwn) {
		if cause == rpc.SelectedRefusalNextHop {
			peer.recordRefusal(routeNextHopFailed, 1, refusalDetail{fix: staticNextHopFix})
		} else {
			peer.recordOriginFailure(work.refused, 1)
		}
		routesLogger().Warn("selected route not sent, and any earlier version of it withdrawn",
			"code", codeDoctorBGPRouteNotSent, "peer", peer.addrString, "family", work.route.Family, "error", work.refused)
	}
	return rpc.SelectedRouteResult{Family: work.route.Family, KeyNLRI: work.route.KeyNLRI,
		Revision: work.route.Revision, CurrentRevision: work.route.Revision, Outcome: rpc.SelectedRefused, Refusal: cause}
}

func selectedRefusalCause(err error) rpc.SelectedRefusal {
	switch {
	case errors.Is(err, errExportRewriteUnbuilt): // It wraps errBuildRejected, and size is not its cause.
		return rpc.SelectedRefusalBuild
	case errors.Is(err, errAnnounceTooLarge), errors.Is(err, errBuildRejected), errors.Is(err, message.ErrNLRITooLarge),
		errors.Is(err, message.ErrMPOverheadTooLarge), errors.Is(err, message.ErrAttributesTooLarge):
		return rpc.SelectedRefusalSize
	case errors.Is(err, ErrNextHopUnset), errors.Is(err, ErrNextHopIncompatible), errors.Is(err, ErrNextHopSelfNoLocal),
		errors.Is(err, ErrNextHopLinkLocalOnly), errors.Is(err, errNextHopPeerOwn), errors.Is(err, errAnnounceNextHopUnencodable),
		errors.Is(err, message.ErrUnicastNextHopUnusable), errors.Is(err, attribute.ErrUnencodableNextHop):
		return rpc.SelectedRefusalNextHop
	}
	return rpc.SelectedRefusalBuild
}

// refusalWithdrawalOwner returns the owner of the withdrawal that stands in for
// an announcement item could not send, and false where none is owed: an initial
// replay names a route this session was never sent, and the recovery, selected
// and forwarded rails settle their own refusals.
//
// newest is the last message ID allocated before the announcement began. The
// writer spares a route recorded later (fwdItem.refusedAfter).
//
// A write that names an exact sent receipt withdraws the route of that receipt.
// One that names none, and one of a direct or configured route, whose slot
// another owner can hold by now, withdraws only a route Ze originated: a
// received route and a RIB-selected one are spared (adjOutWrite.allow).
//
// The withdrawal for a named commit, one for a configured route, and one under a
// sent receipt give what the route had displaced back later (fwdItem.givesBack):
// a commit and a configuration pass ask nobody for it, and the RIB can be waiting
// for a write under a receipt. A command settles that itself.
func (s *Session) refusalWithdrawalOwner(item *fwdItem, newest uint64) (fwdItem, bool) {
	if item == nil {
		return fwdItem{session: s, originated: true, ownRouteWithdrawal: true, givesBack: true, refusedAfter: newest}, true
	}
	owner := fwdItem{
		peer:               item.peer,
		session:            s,
		originated:         true,
		configStatic:       item.configStatic,
		authority:          item.authority,
		expectedMessage:    item.expectedMessage,
		sourcePolicyEpoch:  item.sourcePolicyEpoch,
		destinationOwner:   item.destinationOwner,
		destinationSession: item.destinationSession,
		registryRetirement: item.registryRetirement,
		forbidWithdrawals:  item.forbidWithdrawals,
		givesBack:          item.givesBack || itemOriginSlot(item).configured(),
		participantsAsked:  item.participantsAsked,
		endsParticipant:    item.endsParticipant,
	}
	switch item.authority {
	case adjOutUnspecified:
		owner.ownRouteWithdrawal, owner.refusedAfter = true, newest
		owner.slotOrigin = itemOriginSlot(item)
	case adjOutExpected:
		// The receipt bounds the withdrawal, and a replay that was sent keeps it.
		owner.ownRouteWithdrawal = item.directOrigin || item.configStatic
		owner.slotOrigin = itemOriginSlot(item)
		owner.givesBack = !item.registryRetirement
	case adjOutForwarded, adjOutInitial, adjOutRecovery, adjOutSelected:
		return fwdItem{}, false
	}
	return owner, true
}

// refusedAnnouncement returns an UPDATE body that announces the routes of update
// past its first sentOctets NLRI octets and carries no other attribute, with
// their family. The withdrawal is made from it, so attributes that do not fit
// cannot stop the withdrawal too. It answers false when nothing is left.
func refusedAnnouncement(update *message.Update, sentOctets int) ([]byte, family.Family, bool) {
	if len(update.NLRI) != 0 {
		if sentOctets >= len(update.NLRI) {
			return nil, family.Family{}, false
		}
		return reachableBody(family.IPv4Unicast, update.NLRI[sentOctets:]), family.IPv4Unicast, true
	}
	_, _, value, found := attribute.AttrFind(update.PathAttributes, attribute.AttrMPReachNLRI)
	if !found {
		return nil, family.Family{}, false
	}
	fam, off, err := pathsLimitMP(value, true)
	// refuse-by-default: guards withdrawRefusedUpdate -- Ze built this attribute, and one that does not frame names no route to withdraw
	if err != nil {
		return nil, family.Family{}, false
	}
	if off+sentOctets >= len(value) {
		return nil, family.Family{}, false
	}
	return reachableBody(fam, value[off+sentOctets:]), fam, true
}

// reachableBody lays routes, already in their destination's wire form, out as an
// UPDATE body that announces them: the NLRI field for IPv4 unicast, and an
// MP_REACH_NLRI with no next hop for every other family. It is never sent: only
// message.SynthesizeWithdrawFamilies reads it, which drops the next hop and
// gives a labeled NLRI its withdrawal form (RFC 8277 Section 2.4).
func reachableBody(fam family.Family, routes []byte) []byte {
	if fam == family.IPv4Unicast {
		return fwdPackUpdateBody(&message.Update{NLRI: routes})
	}
	const header = 4 // Flags, type code, extended length.
	const fixed = 5  // AFI(2), SAFI(1), next-hop length(1), reserved(1): RFC 4760 Section 3.
	attrs := make([]byte, header+fixed+len(routes))
	attrs[0] = byte(attribute.FlagOptional | attribute.FlagExtLength)
	attrs[1] = byte(attribute.AttrMPReachNLRI)
	binary.BigEndian.PutUint16(attrs[2:4], uint16(fixed+len(routes))) //nolint:gosec // routes fit in one attribute already, or in refusedRunOctets
	binary.BigEndian.PutUint16(attrs[4:6], uint16(fam.AFI))
	attrs[6] = byte(fam.SAFI)
	copy(attrs[header+fixed:], routes)
	return fwdPackUpdateBody(&message.Update{PathAttributes: attrs})
}

// refusedWithdrawals returns the UPDATEs that withdraw the routes body announces.
func (s *Session) refusedWithdrawals(body []byte) ([]*message.Update, error) {
	bodies := message.SynthesizeWithdrawFamilies(body, nil, s.mpAddPathSendWire)
	updates := make([]*message.Update, 0, len(bodies))
	for _, withdrawal := range bodies {
		sec, err := wire.ParseUpdateSections(withdrawal)
		if err != nil {
			return nil, err
		}
		updates = append(updates, &message.Update{
			WithdrawnRoutes: sec.Withdrawn(withdrawal),
			PathAttributes:  sec.Attrs(withdrawal),
		})
	}
	return updates, nil
}

// refusedRouteWithdrawals returns the UPDATEs that withdraw routes, built from
// their NLRI alone. It serves a refusal that left no UPDATE to read them from.
func (s *Session) refusedRouteWithdrawals(fam family.Family, routes []nlri.NLRI, addPath bool) ([]*message.Update, error) {
	var updates []*message.Update
	for len(routes) > 0 {
		count, octets := 0, 0
		for count < len(routes) {
			need := nlri.LenWithContext(routes[count], addPath)
			if need < 0 {
				return updates, errWithdrawTooLarge
			}
			if count > 0 && octets+need > refusedRunOctets {
				break
			}
			octets += need
			count++
		}
		if octets > message.ExtMsgLen-message.HeaderLen {
			return updates, errWithdrawTooLarge
		}
		buf := make([]byte, octets)
		n := writeBatchNLRI(buf, routes[:count], addPath)
		if n < 0 {
			return updates, errWithdrawTooLarge
		}
		run, err := s.refusedWithdrawals(reachableBody(fam, buf[:n]))
		if err != nil {
			return updates, err
		}
		updates = append(updates, run...)
		routes = routes[count:]
	}
	return updates, nil
}

// writeRefusedWithdrawal writes a withdrawal Ze owes for a route it could not
// announce. No export policy judges it: the route is leaving whatever policy
// says. Caller MUST hold writeMu.
func (s *Session) writeRefusedWithdrawal(update *message.Update) error {
	return s.writeRawUpdateBody(fwdPackUpdateBody(update))
}

// sendRefusedWithdrawals sends updates, the withdrawals that stand in for an
// announcement of item. MUST be called without writeMu held.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (s *Session) sendRefusedWithdrawals(ctx context.Context, updates []*message.Update, maxSize int, addPath bool, item *fwdItem, newest uint64) error {
	owner, owed := s.refusalWithdrawalOwner(item, newest)
	// refuse-by-default: guards sendRefusedRoutes -- a forwarded, replayed or selected item owes no withdrawal here, because its own rail settles the refusal
	if !owed {
		return nil
	}
	for _, update := range updates {
		// ReplayNone: the withdrawal ends the route's record at the RIB, where a
		// replay marker would keep it.
		if err := s.sendUpdateOwnedWithSplit(ctx, update, maxSize, addPath, bgptypes.ReplayNone, &owner, (*Session).writeRefusedWithdrawal); err != nil {
			return err
		}
	}
	return nil
}

// withdrawRefusedUpdate withdraws the routes of update that the send which
// answered sendErr did not write. Where that cannot be told, every route is
// named, and the writer spares those recorded after newest.
//
// RFC 8654 Section 4: "if the NLRI was previously advertised to that peer, it
// must be withdrawn from service ([RFC4271], Section 9.1.3)."
func (s *Session) withdrawRefusedUpdate(ctx context.Context, update *message.Update, sendErr error, maxSize int, addPath bool, owner *fwdItem, newest uint64) error {
	_, fam, some := refusedAnnouncement(update, 0)
	// refuse-by-default: guards withdrawRefusedSend -- an UPDATE that announces no route leaves none to withdraw
	if !some {
		return nil
	}
	sent, known := queuedSendSentOctets(update, sendErr, maxSize, addPath, fam, announceChunkNLRIBytes)
	if !known {
		sent = 0
	}
	body, _, left := refusedAnnouncement(update, sent)
	// refuse-by-default: guards withdrawRefusedSend -- the split wrote every route before it failed, so the peer holds each one
	if !left {
		return nil
	}
	updates, err := s.refusedWithdrawals(body)
	if err != nil {
		return err
	}
	return s.sendRefusedWithdrawals(ctx, updates, maxSize, addPath, owner, newest)
}

// withdrawRefusedLocked withdraws the routes body announces in place of an
// announcement of item that was refused under the write lock. It leaves the
// state of the write it is nested in as it was. Caller MUST hold writeMu.
func (s *Session) withdrawRefusedLocked(body []byte, item *fwdItem, newest uint64) error {
	owner, owed := s.refusalWithdrawalOwner(item, newest)
	// refuse-by-default: guards withdrawRefusedBodies -- a forwarded, replayed or selected item owes no withdrawal here, because its own rail settles the refusal
	if !owed {
		return nil
	}
	if item == nil {
		owner.slotOrigin = s.heldOrigin
	}
	forward, meta := s.sentForward, s.sentMeta
	s.sentForward, s.sentMeta = &owner, nil
	restoreInput := s.installPrePolicy(prePolicyWrite{})
	defer func() {
		restoreInput()
		s.sentForward, s.sentMeta = forward, meta
	}()
	for _, withdrawal := range message.SynthesizeWithdrawFamilies(body, nil, s.mpAddPathSendWire) {
		if err := s.writeRawUpdateBody(withdrawal); err != nil {
			return err
		}
	}
	return nil
}

// withdrawRefusedRoutes withdraws routes of fam that could not be announced to
// this peer at all: no UPDATE was built, or their next hop did not resolve. It
// is written on session, and logged when it fails, because the refusal is
// already counted. MUST be called without p.mu and without writeMu held.
func (p *Peer) withdrawRefusedRoutes(ctx context.Context, session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem) {
	if len(routes) == 0 {
		return
	}
	if err := p.sendRefusedRoutes(ctx, session, fam, routes, owner, currentMsgID()); err != nil {
		routesLogger().Warn("route not withdrawn after it could not be sent",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "routes", len(routes), "error", err)
	}
}

// sendRefusedRoutes withdraws routes of fam on session. A session that never
// negotiated fam holds none of them.
func (p *Peer) sendRefusedRoutes(ctx context.Context, session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem, newest uint64) error {
	if session == nil {
		return nil
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return nil
	}
	if !nc.Has(fam) {
		return nil
	}
	addPath := p.addPathFor(fam)
	updates, err := session.refusedRouteWithdrawals(fam, routes, addPath)
	if err != nil {
		return err
	}
	maxSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	return session.sendRefusedWithdrawals(ctx, updates, maxSize, addPath, owner, newest)
}

// withdrawRefusedCommit withdraws the routes of update, one announcement of a
// named commit that cause refused, and returns cause, joined with the
// withdrawal's own failure. A route that another kind of origin sent stays.
func (p *Peer) withdrawRefusedCommit(session *Session, update *message.Update, cause error, newest uint64) error {
	return p.withdrawRefusedSend(session, update, nil, cause, newest)
}

// withdrawRefusedSend is withdrawRefusedCommit for a route of owner's origin,
// where nil is a named commit (refusalWithdrawalOwner).
func (p *Peer) withdrawRefusedSend(session *Session, update *message.Update, owner *fwdItem, cause error, newest uint64) error {
	nc := p.negotiated.Load()
	if nc == nil {
		return cause
	}
	_, fam, some := refusedAnnouncement(update, 0)
	if !some {
		return cause
	}
	maxSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	if err := session.withdrawRefusedUpdate(context.Background(), update, cause, maxSize, p.addPathFor(fam), owner, newest); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

// withdrawRefusedBodies withdraws the routes of bodies, the ones of item the
// forward worker did not write. Caller MUST hold writeMu.
func (s *Session) withdrawRefusedBodies(item *fwdItem, bodies [][]byte, newest uint64) error {
	for _, body := range bodies {
		if err := s.withdrawRefusedLocked(body, item, newest); err != nil {
			return err
		}
	}
	return nil
}

// withdrawRefusedBatch withdraws routes, the ones of batch that target could not
// be sent, and returns the failure of that withdrawal. newest is the last
// message ID allocated before the announcement began.
//
// It leaves as the announcement would have: behind the forwards already queued
// for a write that names a sent receipt (queueExpectedBatch), and directly
// otherwise. A command withdraws only what its own origin sent, and a route that
// origin had displaced is sent again, as withdrawing by command does: another
// participant's (settleRefusedOrigins), then the RIB's selected route
// (handBackDisplacedPrefixes), then the configured one (restoreConfigured).
// Where target offers a recorded version again, the offer is told that it was refused,
// and nothing is settled here: the walk that made the offer goes on (offerBehind).
// MUST be called without p.mu, writeMu or the adjOut lock held.
//
// denied says that export policy denied the routes, rather than that they could
// not be sent (settleRefusedOrigins).
func (a *reactorAPIAdapter) withdrawRefusedBatch(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, routes []nlri.NLRI, newest uint64, denied bool) error {
	if target.offer != nil {
		target.offer.note(withheldRefused) // It keeps the cause that the writer named.
		return nil
	}
	if batch.InitialReplay != 0 {
		return nil
	}
	// The peer can hold an older version, which the end of the command does not stop
	// this from taking back.
	command := ctx
	ctx, cancel := settleContext(command)
	defer cancel()
	if target.session != nil && target.queueExpectedBatch(batch.InitialReplay, batch.SentOwnerMessage) {
		return a.queueRefusedBatch(ctx, target, batch, routes)
	}
	var owner fwdItem
	if err := target.initBatchOwner(ctx, &owner, batch); err != nil {
		return err
	}
	if !owner.handsBackDirect() {
		return target.peer.sendRefusedRoutes(ctx, target.session, batch.Family, routes, &owner, newest)
	}
	owed, failure := a.settleRefusedOrigins(ctx, target, &owner, batch.Family, routes, newest, denied)
	if len(owed) == 0 {
		return failure
	}
	immediate, handBacks, _ := partitionDirectWithdrawals(target.peer, target.session, batch.Family, owed, slotLimit{bounded: true, newest: newest})
	if len(handBacks) > 0 {
		immediate = append(immediate, a.handBackDisplacedPrefixes(ctx, target.peer, target.session, batch.Family, handBacks)...)
	}
	if len(immediate) == 0 {
		return failure
	}
	rest := target.peer.restoreConfiguredWhere(immediate, slotLimit{bounded: true, newest: newest})
	if len(rest) == 0 {
		return failure
	}
	last, done := settleContext(command) // The offers and the RIB can have used up the first one.
	defer done()
	return errors.Join(failure, target.peer.sendRefusedRoutes(last, target.session, batch.Family, rest, &owner, newest))
}

// settleRefusedOrigins returns the routes of a refused command whose slot the
// command's own origin holds, which are the ones to withdraw. It leaves alone a
// slot that holds another origin's route, and one recorded after newest. The
// refused version ends the one its participant had announced. Where another
// participant still announces the route, that route is sent in its place.
//
// A denied version is recorded, because a later policy can accept it: a change of
// export policy, a refresh and a session-up replay offer it again.
//
// The slot does not say which participant's version it holds, so each recorded one is
// offered, whichever that is (offerBehind).
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (a *reactorAPIAdapter) settleRefusedOrigins(ctx context.Context, target announceTarget, owner *fwdItem, fam family.Family, routes []nlri.NLRI, newest uint64, denied bool) ([]nlri.NLRI, error) {
	kind := itemOriginSlot(owner)
	tracked := target.directOwner.Done() != nil
	owed := make([]nlri.NLRI, 0, len(routes))
	var failures []error
	at := 0
	for _, item := range routes {
		identity, err := newOriginIdentity(fam, originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
		if err != nil {
			owed = append(owed, item) // The final writer still judges the slot.
			continue
		}
		// below is the seq of the withheld version. A refusal before the write leaves no
		// version, and an operator's is never recorded (directOriginTable.behind).
		below, recorded, announced := uint64(math.MaxUint64), true, false
		if tracked {
			var i int
			if i, announced = target.versions.find(directKeyFor(target.peer, identity), at); announced {
				at = i + 1
				below, recorded = a.r.directOrigins.passOverVersion(&target.versions[i], denied)
			}
		}
		slot, revision := target.heldSlot(fam, item)
		if revision > newest {
			continue
		}
		if tracked && !announced {
			a.r.directOrigins.removeForWithdraw(target.directOwner, target.peer, identity)
		}
		if slot != kind {
			continue
		}
		if !recorded { // Its participant has replaced or withdrawn it since.
			owed = append(owed, item)
			continue
		}
		settled, err := a.offerBehind(ctx, target.peer, identity, below, slotLimit{bounded: true, newest: newest, lost: kind})
		if err != nil {
			failures = append(failures, err)
		}
		if !settled {
			owed = append(owed, item)
		}
	}
	return owed, errors.Join(failures...)
}

// markUnanswered names the tracked routes of batch for which a filter did not answer,
// so that the version is recorded as one the peer was not sent.
func (target announceTarget) markUnanswered(batch *bgptypes.NLRIBatch, withheld *withheldRoutes) {
	if target.offer != nil {
		return // offerVersion marks the version itself.
	}
	if len(target.versions) == 0 {
		return
	}
	if target.peer.reactor == nil {
		return
	}
	target.peer.reactor.directOrigins.markUnansweredVersions(target, batch, withheld.routes(target.peer, batch, withheldUnanswered))
}

// heldSlot returns the kind of origin that holds item's slot on target's
// session, and the message ID it was recorded under, zero for an empty slot.
func (target announceTarget) heldSlot(fam family.Family, item nlri.NLRI) (originSlotKind, uint64) {
	return target.peer.heldSlot(target.session, fam, item)
}

// heldSlot returns the kind of origin that holds item's slot on session, and the
// message ID it was recorded under, zero for an empty slot.
func (p *Peer) heldSlot(session *Session, fam family.Family, item nlri.NLRI) (originSlotKind, uint64) {
	table := &p.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	// refuse-by-default: guards settleRefusedOrigins -- a session that ended holds no route to withdraw
	if session == nil {
		return originSlotOther, 0
	}
	// refuse-by-default: guards settleRefusedOrigins -- the table belongs to another session of the peer
	if table.session != session {
		return originSlotOther, 0
	}
	key, ok := directWithdrawKeyFor(p, fam, item)
	// refuse-by-default: guards settleRefusedOrigins -- a route with no slot key was never recorded
	if !ok {
		return originSlotOther, 0
	}
	entry := table.routes[key]
	// refuse-by-default: guards settleRefusedOrigins -- the peer holds no version of the route
	if entry == nil {
		return originSlotOther, 0
	}
	return entry.originSlot(), entry.revision
}

// handsBackDirect reports whether withdrawing item's route may give its prefix
// back to the RIB: a write that names no sent receipt, may withdraw, and does
// not retire a registry entry.
func (item *fwdItem) handsBackDirect() bool {
	if item.authority != adjOutUnspecified {
		return false
	}
	if item.registryRetirement {
		return false
	}
	return !item.forbidWithdrawals
}

// queueRefusedBatch queues the withdrawal of routes behind the forwards already
// queued for target, under the sent receipt batch names. The worker that writes it
// gives what those routes had displaced back later (fwdItem.givesBack).
func (a *reactorAPIAdapter) queueRefusedBatch(ctx context.Context, target announceTarget, batch *bgptypes.NLRIBatch, routes []nlri.NLRI) error {
	nc := target.peer.negotiated.Load()
	if nc == nil {
		return nil
	}
	addPath := target.peer.addPathFor(batch.Family)
	updates, err := target.session.refusedRouteWithdrawals(batch.Family, routes, addPath)
	if err != nil {
		return err
	}
	target.givesBack = true
	queue := target.queueBehindForwards(batch.SentOwnerMessage, batch.SourcePolicyEpoch, bgptypes.ReplayNone, false, false, nil)
	maxSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	for _, update := range updates {
		if err := queue(ctx, update, maxSize, addPath); err != nil {
			return err
		}
	}
	return nil
}
