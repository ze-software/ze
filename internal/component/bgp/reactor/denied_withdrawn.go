// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out is withdrawn
// Related: session_write.go -- writeUpdateGated and sendAnnounceStamped, the writers that ask export policy
// Related: origin_refused.go -- the withdrawal of a refused route, which a denied one shares
// Related: origin_direct.go -- the rail of recorded routes, which settles its own withheld routes

package reactor

import (
	"bytes"
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// withheldCause says why the peer was not sent a route. Its zero value says that
// the writer names no such route: the peer was sent it, or held it already.
type withheldCause uint8

const (
	withheldNot        withheldCause = iota
	withheldNextHop                  // The next hop is the peer's own address (RFC 4271 Section 5.1.3).
	withheldDenied                   // Export policy denied the route, or an RFC forbids sending its AS_PATH.
	withheldRefused                  // The route could not be sent, and the write answered the reason.
	withheldUnanswered               // A filter did not answer, so nothing was decided about the route.
	withheldTaken                    // Another owner holds the slot that the route was limited to.
)

// withheldRoutes is the set of routes of one send that the writer withheld. The
// send fills it under writeMu and the rail reads it after the send, so it has one
// user at a time. Its zero value is ready, and it allocates at the first route.
type withheldRoutes struct {
	keys map[adjOutKey]withheldCause
}

// cause returns why the route of key was withheld, withheldNot when it was not.
func (w *withheldRoutes) cause(key adjOutKey) withheldCause {
	if w == nil {
		return withheldNot
	}
	return w.keys[key]
}

// take returns the routes w holds and empties it for the next send.
func (w *withheldRoutes) take() withheldRoutes {
	if w == nil {
		return withheldRoutes{}
	}
	taken := *w
	w.keys = nil
	return taken
}

// routes returns the routes of batch that the writer withheld toward peer for cause.
func (w *withheldRoutes) routes(peer *Peer, batch *bgptypes.NLRIBatch, cause withheldCause) []nlri.NLRI {
	if len(w.keys) == 0 {
		return nil
	}
	var routes []nlri.NLRI
	for _, item := range batch.NLRIs {
		key, ok := directWithdrawKeyFor(peer, batch.Family, item)
		if ok && w.keys[key] == cause {
			routes = append(routes, item)
		}
	}
	return routes
}

// withheldByWriter reports whether the writer withheld item, or some of its routes,
// although the write answered nil: for its next hop, or because export policy
// denied it.
func (item *fwdItem) withheldByWriter() bool {
	return item.ownNextHop || item.denied
}

// noteWithheld adds the routes body announces to withheld. Caller MUST hold writeMu.
func (s *Session) noteWithheld(withheld *withheldRoutes, body []byte, cause withheldCause) {
	encoding := bgpctx.Registry.Get(s.sendCtxID)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	err := walkAnnouncedNLRI(body, encoding, func(fam family.Family, raw []byte, _ bool, _ int) bool {
		key, keyErr := adjOutKeyFor(encoding, fam, raw, false, scratch[:])
		if keyErr != nil {
			return true // The writer records no slot for such a route.
		}
		withheld.add(key, cause)
		return true
	})
	if err != nil {
		s.warnWithheldUnnamed(err)
	}
}

func (s *Session) warnWithheldUnnamed(err error) {
	sessionLogger().Warn("a withheld route could not be named, so any earlier version of it stays with the peer",
		"code", codeDoctorBGPRouteNotSent, "peer", s.settings.Address, "error", err)
}

// add names the route of key.
func (w *withheldRoutes) add(key adjOutKey, cause withheldCause) {
	if w.keys == nil {
		w.keys = make(map[adjOutKey]withheldCause)
	}
	w.keys[key] = cause
}

// anyCause returns the cause of a route that w names, withheldNot for none. It serves
// the send of one route.
func (w *withheldRoutes) anyCause() withheldCause {
	for _, cause := range w.keys {
		return cause
	}
	return withheldNot
}

// has reports whether w names a route for cause.
func (w *withheldRoutes) has(cause withheldCause) bool {
	if w == nil {
		return false
	}
	for _, named := range w.keys {
		if named == cause {
			return true
		}
	}
	return false
}

// keepRefused drops the names of the routes that the writer settled itself, and
// keeps those of the refused ones, which are always the rail's to settle.
func (w *withheldRoutes) keepRefused() {
	if w == nil {
		return
	}
	for key, cause := range w.keys {
		if cause != withheldRefused {
			delete(w.keys, key)
		}
	}
}

// refused returns the routes of batch that a send which failed for a route did not
// deliver toward peer: those that could not be sent, and those whose next hop is
// the peer's own address. A route the writer does not name was sent. A send that
// failed before the writer saw it names no refused route, and then each route that
// has no other name is one.
func (w *withheldRoutes) refused(peer *Peer, batch *bgptypes.NLRIBatch) []nlri.NLRI {
	named := w.has(withheldRefused)
	var routes []nlri.NLRI
	for _, item := range batch.NLRIs {
		cause := withheldNot
		if key, ok := directWithdrawKeyFor(peer, batch.Family, item); ok {
			cause = w.cause(key)
		}
		switch cause {
		case withheldRefused, withheldNextHop:
			routes = append(routes, item)
		case withheldNot:
			if !named {
				routes = append(routes, item)
			}
		case withheldDenied, withheldUnanswered, withheldTaken: // Settled as what they are.
		}
	}
	return routes
}

// noteRefused names the routes of update that a write of item which answered cause
// did not send, and returns cause. sent is how many messages were written of those
// that split divides update into. The division is made again here, on the failure
// path alone, to tell their routes from the rest. A route that already has a name
// keeps it. A failure of the session says nothing about a route and names none.
// Caller MUST hold writeMu.
func (s *Session) noteRefused(item *fwdItem, update *message.Update, cause error, sent int, split func(func(*message.Update) error) error) error {
	if item == nil {
		return cause
	}
	if item.withheld == nil {
		return cause
	}
	if !isRouteScopedSendError(cause) {
		return cause
	}
	encoding := bgpctx.Registry.Get(s.sendCtxID)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	var written map[adjOutKey]struct{}
	if sent > 0 {
		written = make(map[adjOutKey]struct{})
		seen := 0
		splitErr := split(func(chunk *message.Update) error {
			if seen == sent {
				return errSentCounted
			}
			err := walkAnnouncedNLRI(fwdPackUpdateBody(chunk), encoding, func(fam family.Family, raw []byte, _ bool, _ int) bool {
				if key, keyErr := adjOutKeyFor(encoding, fam, raw, false, scratch[:]); keyErr == nil {
					written[key] = struct{}{}
				}
				return true
			})
			if err == nil {
				seen++
			}
			return err
		})
		if splitErr != nil && seen < sent {
			written = nil // It cannot be told, and the withdrawal spares what was recorded since.
		}
	}
	err := walkAnnouncedNLRI(fwdPackUpdateBody(update), encoding, func(fam family.Family, raw []byte, _ bool, _ int) bool {
		key, keyErr := adjOutKeyFor(encoding, fam, raw, false, scratch[:])
		if keyErr != nil {
			return true // The writer records no slot for such a route.
		}
		if _, done := written[key]; done {
			return true
		}
		if item.withheld.cause(key) == withheldNot {
			item.withheld.add(key, withheldRefused)
		}
		return true
	})
	if err != nil {
		s.warnWithheldUnnamed(err)
	}
	return cause
}

// noteUntried names as refused the routes of update that a send which answered
// cause never handed to the writer: tried is how many messages of split it did.
// The writer has named the routes of the last of those itself. MUST be called
// without writeMu held.
func (s *Session) noteUntried(owner *fwdItem, update *message.Update, cause error, tried int, split func(func(*message.Update) error) error) {
	if owner == nil {
		return
	}
	if owner.withheld == nil {
		return
	}
	if !isRouteScopedSendError(cause) {
		return // The session failed, and waiting for its write path tells nothing.
	}
	s.holdWrites()
	defer s.releaseWrites()
	_ = s.noteRefused(owner, update, cause, tried, split) // It answers cause, which the caller has.
}

// errSentCounted ends the second division of noteRefused at the first message that
// was not written.
var errSentCounted = errors.New("every written message was counted")

// noteRefusedBody is noteRefused for body, an UPDATE body of which nothing was
// written. Caller MUST hold writeMu.
func (s *Session) noteRefusedBody(body []byte, cause error) error {
	if cause == nil {
		return nil
	}
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return cause
	}
	update := message.Update{PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
	return s.noteRefused(s.sentForward, &update, cause, 0, nil)
}

// noteUnanswered names the routes update announces as unanswered: the export
// filter of the write being made failed, which denies nothing, so the version the
// peer holds stays. Caller MUST hold writeMu and pass the item of that write.
func (s *Session) noteUnanswered(item *fwdItem, update *message.Update) error {
	item.unanswered = true
	if s.isConfiguredReconcile() {
		item.reconcileFailed = true
	}
	if item.withheld == nil {
		return nil
	}
	bodies, err := s.withheldFrom(update, nil)
	if err != nil {
		return err
	}
	for _, body := range bodies {
		s.noteWithheld(item.withheld, body, withheldUnanswered)
	}
	return nil
}

// noteForbidden names the routes body announces as denied where the final writer
// withholds them after export policy ran: the policy has no final accept left, or
// an RFC forbids their AS_PATH. It reports whether the rail of the item settles
// them, so that the writer writes no withdrawal of its own. That withdrawal would
// run under the announcement's item, which spares no other owner of the slot
// (sparesSlotOf). Caller MUST hold writeMu.
func (s *Session) noteForbidden(body []byte) bool {
	item := s.sentForward
	if item == nil {
		return false
	}
	if item.withheld == nil {
		return false
	}
	if !bodyIsReachable(body) {
		return false
	}
	s.noteWithheld(item.withheld, body, withheldDenied)
	item.denied = true
	if !item.settlesOwnNextHop {
		return false
	}
	return policyWithdrawals(body) == nil
}

// announcedSection is one run of announced routes of an UPDATE, in wire form.
type announcedSection struct {
	family family.Family
	routes []byte
}

func announcedSections(update *message.Update) ([]announcedSection, error) {
	var sections []announcedSection
	err := fwdUpdateSections(update, func(raw []byte, fam family.Family, withdraw, _ bool) error {
		if !withdraw {
			sections = append(sections, announcedSection{family: fam, routes: raw})
		}
		return nil
	})
	return sections, err
}

// withheldFrom returns the routes that update announces and that none of outputs,
// the bodies export policy answered for it, does. Each body returned announces
// routes of one family and carries nothing else (reachableBody). An output that
// does not parse is the writer's to refuse, and names nothing here. Caller MUST
// hold writeMu.
func (s *Session) withheldFrom(update *message.Update, outputs [][]byte) ([][]byte, error) {
	announced, err := announcedSections(update)
	if err != nil {
		return nil, err
	}
	var bodies [][]byte
	if len(outputs) == 0 {
		for _, section := range announced {
			bodies = append(bodies, reachableBody(section.family, section.routes))
		}
		return bodies, nil
	}
	encoding := bgpctx.Registry.Get(s.sendCtxID)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	kept := make(map[adjOutKey]struct{})
	for _, output := range outputs {
		walkErr := walkAnnouncedNLRI(output, encoding, func(fam family.Family, raw []byte, _ bool, _ int) bool {
			if key, keyErr := adjOutKeyFor(encoding, fam, raw, false, scratch[:]); keyErr == nil {
				kept[key] = struct{}{}
			}
			return true
		})
		// refuse-by-default: guards writePostPolicyUpdateBody -- the writer parses this same output next and refuses it with the error
		if walkErr != nil {
			return nil, nil //nolint:nilerr // The writer parses this output next, and its refusal names this same error.
		}
	}
	for _, section := range announced {
		split := nlrisplit.Get(section.family)
		if split == nil {
			return nil, errAdjOutProvenance
		}
		var routes []byte
		_, err := split(section.routes, encoding.AddPathFor(section.family), func(raw []byte) bool {
			key, keyErr := adjOutKeyFor(encoding, section.family, raw, false, scratch[:])
			if _, found := kept[key]; !found && keyErr == nil {
				routes = append(routes, raw...)
			}
			return true
		})
		if err != nil {
			return nil, err
		}
		if len(routes) > 0 {
			bodies = append(bodies, reachableBody(section.family, routes))
		}
	}
	return bodies, nil
}

// announcesSame reports whether body announces the routes of update byte for byte.
// That is the common answer of a policy, which rewrites attributes and withholds
// no route, and it is told without an allocation.
func announcesSame(update *message.Update, body []byte) bool {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return false
	}
	if !bytes.Equal(update.NLRI, sections.NLRI(body)) {
		return false
	}
	before, beforeOK := mpAnnounced(update.PathAttributes)
	after, afterOK := mpAnnounced(sections.Attrs(body))
	if !beforeOK {
		return false
	}
	if !afterOK {
		return false
	}
	return before.family == after.family && bytes.Equal(before.routes, after.routes)
}

// mpAnnounced returns the routes in the MP_REACH_NLRI attribute of attrs, the zero
// value for none, and false where the attribute cannot be read.
func mpAnnounced(attrs []byte) (announcedSection, bool) {
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	// refuse-by-default: guards announcesSame -- an UPDATE without the attribute announces no route in it
	if !found {
		return announcedSection{}, true
	}
	fam, offset, err := pathsLimitMP(value, true)
	if err != nil {
		return announcedSection{}, false
	}
	return announcedSection{family: fam, routes: value[offset:]}, true
}

// updateWithdraws reports whether update takes a route back itself.
func updateWithdraws(update *message.Update) bool {
	if len(update.WithdrawnRoutes) > 0 {
		return true
	}
	_, _, _, found := attribute.AttrFind(update.PathAttributes, attribute.AttrMPUnreachNLRI)
	return found
}

// updateAnnounces reports whether update announces a route.
func updateAnnounces(update *message.Update) bool {
	if len(update.NLRI) > 0 {
		return true
	}
	_, _, _, found := attribute.AttrFind(update.PathAttributes, attribute.AttrMPReachNLRI)
	return found
}

// withdrawsOnly reports whether body, an answer of export policy, announces
// nothing. The writer refuses a body that does not parse, so that is not one.
func withdrawsOnly(body []byte) bool {
	if _, err := wire.ParseUpdateSections(body); err != nil {
		return false
	}
	return !bodyIsReachable(body)
}

// denialReplaces reports whether settleDenied stands in for the "withdraw" verdicts
// that export policy gave on the routes of update, which Ze originates. The body of
// such a verdict (withdrawsOnly) would take the slot whoever sent the route in it,
// and it would do so for a write that does not name the version it repeats
// (replaysWithoutReceipt), so it is not written. An update that also withdraws, a
// selected route, a held replay and a reconciliation keep it: their own rails bound
// it. Caller MUST hold writeMu.
func (s *Session) denialReplaces(update *message.Update) bool {
	if updateWithdraws(update) {
		return false
	}
	item := s.sentForward
	// refuse-by-default: guards settleDenied -- a commit's write names no item, and its refusal rule bounds the withdrawal by the origin in the slot
	if item == nil {
		return true
	}
	if item.withheld != nil && item.settlesOwnNextHop {
		return true
	}
	return item.authority == adjOutUnspecified && !s.isConfiguredReconcile()
}

// denialGivesBack notes that what a held replay or a reconciliation withdraws, after
// export policy denied it, gives back the route it had displaced
// (fwdItem.givesBack). Each can run under p.staticMu, so the readvertise worker does
// it. An update that also withdraws keeps its own withdrawals, whose rail gives back
// itself. Caller MUST hold writeMu.
func (s *Session) denialGivesBack(update *message.Update) {
	if !s.isConfiguredReconcile() && !s.isHeldReplay() {
		return
	}
	if updateWithdraws(update) {
		return
	}
	item := s.sentForward
	if item.withheld != nil && item.settlesOwnNextHop {
		return // The rail settles the route itself.
	}
	item.givesBack = !item.registryRetirement
}

// replaysWithoutReceipt reports whether the write repeats a stored route and names
// no sent receipt. Such a write does not say which version it repeats, so a denial
// of it says nothing about the version the peer holds. Caller MUST hold writeMu.
func (s *Session) replaysWithoutReceipt() bool {
	item := s.sentForward
	return item != nil && item.authority == adjOutUnspecified && metaReplayKind(s.sentMeta).IsReplay()
}

// settleDenied settles the routes of bodies, which export policy denied, as a
// refusal is settled. A rail that settles its own withheld routes learns of them
// from the item. For every other one the version the peer holds is withdrawn here,
// when the same kind of origin sent it, and the route it had displaced is given
// back later (refusalWithdrawalOwner). A peer that holds no version is sent
// nothing. Neither is one whose write does not name the version it repeats
// (replaysWithoutReceipt). Caller MUST hold writeMu, and MUST NOT pass a filter's
// failure, which is no denial.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (s *Session) settleDenied(bodies [][]byte) error {
	if len(bodies) == 0 {
		return nil
	}
	item := s.sentForward
	if item != nil {
		item.denied = true
		if item.withheld != nil {
			for _, body := range bodies {
				s.noteWithheld(item.withheld, body, withheldDenied)
			}
			if item.settlesOwnNextHop {
				return nil
			}
		}
	}
	if s.replaysWithoutReceipt() {
		return nil
	}
	for _, body := range bodies {
		if err := s.withdrawDenied(item, body); err != nil {
			return err
		}
	}
	return nil
}

// withdrawDenied withdraws the held version of the routes body announces, under the
// authority of item. Caller MUST hold writeMu.
func (s *Session) withdrawDenied(item *fwdItem, body []byte) error {
	reconcile := s.isConfiguredReconcile()
	if !reconcile && !s.isHeldReplay() {
		return s.withdrawRefusedLocked(body, item, currentMsgID())
	}
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	update := message.Update{PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
	s.denialGivesBack(&update)
	if s.isHeldReplay() {
		return s.writeHeldReplayDenialWithdrawal(&update)
	}
	item.reconcileDenied = true
	return s.writeConfiguredReconcileDenialWithdrawal(&update)
}
