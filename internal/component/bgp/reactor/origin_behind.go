// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: origin_direct.go -- the record of each participant's version, and its replay
// Related: origin_refused.go -- the command rail, which offers what stands behind a refused version
// Related: queued_refused.go -- the queue drain, which does the same
// Related: refused_give_back.go -- the readvertise worker, which does the same for an empty slot

package reactor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// offerOutcome is what one offer of a recorded version did (offerVersion). A nil one
// is that of a command's own announcement, whose rail settles its routes itself.
type offerOutcome struct {
	// cause says why the peer was not sent the version, withheldNot when it was sent
	// it, or held it already.
	cause withheldCause
	// queued says that the version waits, in the peer's queue, whose drain settles it,
	// or for the next session, which replays the record.
	queued bool
}

// note keeps the first cause that is named.
func (o *offerOutcome) note(cause withheldCause) {
	if o == nil {
		return
	}
	if o.cause == withheldNot {
		o.cause = cause
	}
}

func (o *offerOutcome) wait() {
	if o != nil {
		o.queued = true
	}
}

// behind returns the newest version recorded for identity on peer that is older than
// seq, nil for none. math.MaxUint64 stands for a version that was never recorded.
//
// owned says that nothing is owed after the version of seq was withheld: a newer one
// is recorded that is not marked (directOriginContribution.withheld), so that one
// holds the slot, or reaches the peer by itself.
func (t *directOriginTable) behind(peer *Peer, identity *originIdentity, seq uint64) (next *directOriginContribution, owned bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.entries[directKeyFor(peer, identity)] {
		if c.seq > seq && !c.withheld {
			return nil, true
		}
		if c.seq < seq && (next == nil || c.seq > next.seq) {
			next = c
		}
	}
	return next, false
}

// passOver ends the turn of the recorded version that item names, which the peer was
// not sent: with keep it is marked, and otherwise it leaves the record. It returns the
// seq of that version, and false where its participant has replaced or withdrawn it
// since. item is the NLRI value of the record, which names one announcement.
func (t *directOriginTable) passOver(peer *Peer, identity *originIdentity, item nlri.NLRI, keep bool) (seq uint64, found bool) {
	key := directKeyFor(peer, identity)
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.entries[key]
	at := slices.IndexFunc(list, func(c *directOriginContribution) bool { return namesVersion(c, item) })
	if at < 0 {
		return 0, false
	}
	version := list[at]
	if keep {
		version.withheld = true
	} else {
		t.dropLocked(key, at)
	}
	return version.seq, true
}

// namesVersion reports whether item is the NLRI value of the record of version. Only a
// pointer names one announcement, and is always comparable.
func namesVersion(version *directOriginContribution, item nlri.NLRI) bool {
	return reflect.TypeOf(version.nlriItem).Kind() == reflect.Pointer && version.nlriItem == item
}

// markHeld marks the version that held the slot of identity on peer, which the peer is
// losing: the newest one that is not marked. It returns the seq of that version, zero
// for none.
func (t *directOriginTable) markHeld(peer *Peer, identity *originIdentity) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	var held *directOriginContribution
	for _, c := range t.entries[directKeyFor(peer, identity)] {
		if c.withheld {
			continue
		}
		if held == nil || c.seq > held.seq {
			held = c
		}
	}
	// refuse-by-default: guards noteGiveBack -- no version is recorded that the peer could have held, and zero makes the worker offer each one
	if held == nil {
		return 0
	}
	held.withheld = true
	return held.seq
}

// records reports whether a version is recorded for identity on peer.
func (t *directOriginTable) records(peer *Peer, identity *originIdentity) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries[directKeyFor(peer, identity)]) > 0
}

// noteWithheld says whether the peer was not sent the recorded version c when it was
// last offered.
func (t *directOriginTable) noteWithheld(c *directOriginContribution, withheld bool) {
	if c == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c.withheld = withheld
}

// noteTaken settles version, which was not written to the slot of item because the slot
// had been filled since the limit of the offer was read. The version is marked where
// another kind of origin holds the slot, or where a newer version without a mark is
// recorded.
//
// Otherwise a participant's route holds the slot, and version is the newest that the
// peer may have. That route can be an older one, which a pass that overlapped this one
// sent, so version is offered again under a limit read now. It can also be this very
// version, and the writer then writes nothing. Each further turn needs one more route
// sent to the slot in between, so this ends. MUST be called without p.mu, writeMu or the
// adjOut lock held.
func (p *Peer) noteTaken(session *Session, fam family.Family, item nlri.NLRI, version *directOriginContribution) {
	if version == nil {
		return
	}
	newest := currentMsgID()
	replaced := true
	if held, _ := p.heldSlot(session, fam, item); held == originSlotParticipant {
		_, replaced = p.reactor.directOrigins.behind(p, version.build.originIdentity, version.seq)
	}
	if replaced {
		p.reactor.directOrigins.noteWithheld(version, true)
		return
	}
	ctx, cancel := settleContext(context.Background())
	defer cancel()
	adapter := &reactorAPIAdapter{r: p.reactor}
	if _, err := adapter.offerVersion(ctx, p, version, slotLimit{bounded: true, newest: newest}); err != nil {
		routesLogger().Warn("a participant's route was not sent in place of an older participant's",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "nlri", item.String(), "error", err)
	}
}

// clearWithheld clears the marks of entries, which are about to be sent. It takes no
// lock for entries that had none when they were read.
func (t *directOriginTable) clearWithheld(entries []directOriginSnapshotEntry) {
	for i := range entries {
		if entries[i].withheld {
			t.noteWithheld(entries[i].record, false)
		}
	}
}

// offerBehind offers peer the versions that participants keep recorded for identity
// and that are older than the one of seq below, the newest first, until one settles
// the slot. Every rail that could not send a version asks it: a command, a queue
// drain, the withdrawal and the end of a participant, and the readvertise worker. A
// refresh walks the same order in groups (settleWithheldEntries).
//
// The record cannot tell which version the peer holds, because a newer one can itself
// have been withheld. The writer writes nothing for a version the peer already holds,
// so the walk need not know. It ends, because each version is older than the one
// before.
//
// settled says that nothing more is owed: the peer was sent a version or holds it, a
// version waits, a newer one owns the slot (directOriginTable.behind), or slots kept
// the route of another owner that was sent since. Otherwise the caller gives back what
// stands behind the participants, or withdraws the version the peer holds. err joins
// the reasons of the versions that could not be sent, also when a later one was.
//
// A filter that does not answer for a version decides nothing about it, but the peer
// can hold the version that was withheld first, so such a version counts as not sent.
// MUST be called without p.mu, writeMu or the adjOut lock held.
func (a *reactorAPIAdapter) offerBehind(ctx context.Context, peer *Peer, identity *originIdentity, below uint64, slots slotLimit) (settled bool, err error) {
	var failures []error
	for {
		version, owned := a.r.directOrigins.behind(peer, identity, below)
		if owned {
			return true, errors.Join(failures...)
		}
		if version == nil {
			return false, errors.Join(failures...)
		}
		below = version.seq
		outcome, offerErr := a.offerVersion(ctx, peer, version, slots)
		if outcome.queued {
			return true, errors.Join(failures...)
		}
		if offerErr != nil {
			failures = append(failures, offerErr)
		}
		switch outcome.cause {
		case withheldNot: // With an error, the session or the context ended.
			return offerErr == nil, errors.Join(failures...)
		case withheldTaken:
			return true, errors.Join(failures...)
		case withheldNextHop, withheldDenied, withheldRefused, withheldUnanswered:
		}
	}
}

// offerVersion sends peer one recorded version, to a slot that slots allows, and
// settles nothing. It clears the mark of the version before the send, so that a
// withdrawal of it that follows at once can set the mark again, and sets it when the
// peer was not sent the version.
func (a *reactorAPIAdapter) offerVersion(ctx context.Context, peer *Peer, version *directOriginContribution, slots slotLimit) (offerOutcome, error) {
	a.r.directOrigins.noteWithheld(version, false)
	var outcome offerOutcome
	err := a.sendVersion(ctx, peer, version, directResend{outcome: &outcome, slots: slots})
	if outcome.queued {
		return outcome, nil
	}
	if err == nil && outcome.cause == withheldTaken {
		peer.noteTaken(peer.currentSession(), version.build.family, version.nlriItem, version)
		return outcome, nil
	}
	if err != nil || outcome.cause != withheldNot {
		a.r.directOrigins.noteWithheld(version, true)
	}
	return outcome, err
}

// sendVersion announces version to peer on the direct rail, as resend says. It keeps
// no new record.
func (a *reactorAPIAdapter) sendVersion(ctx context.Context, peer *Peer, version *directOriginContribution, resend directResend) error {
	batch := version.announceBatch()
	batch.DestinationOwner = peer.sourceOwner
	var attrs []attribute.Attribute
	var userASPath *attribute.ASPath
	if batch.Wire != nil {
		var err error
		attrs, err = batch.Wire.All()
		if err != nil {
			resend.outcome.note(withheldRefused)
			return fmt.Errorf("direct origin survivor attributes: %w", err)
		}
		if asPathAttr, err := batch.Wire.Get(attribute.AttrASPath); err == nil {
			if asp, ok := asPathAttr.(*attribute.ASPath); ok && len(asp.Segments) > 0 {
				userASPath = asp
			}
		}
	} else {
		attrs = append(attrs, attribute.OriginIGP)
	}
	var output rpc.UpdateRouteOutput
	err := a.writeDirectAnnounceNLRIBatchWithFallback(ctx, []*Peer{peer}, &batch, plugin.OperatorSender(), attrs, userASPath, nil, 0, PeerState(0), &output, version.owner, nil, nil, resend)
	if errors.Is(err, route.ErrNoPeersAcceptedFamily) {
		return nil
	}
	return err
}

// replaceDirectOrigin sends peer, in place of the route of a participant that withdrew
// it or ended, the newest version of another participant that it may have. survivor is
// one of those. Where it may have none, the route is withdrawn, and withdrawn says
// that the slot is empty after it.
//
// The caller can hold p.staticMu, so the readvertise worker gives back what stood
// behind the participants (fwdItem.givesBack). The withdrawal spares the route of
// another kind of origin, and one that slots protects. MUST be called without p.mu,
// writeMu or the adjOut lock held.
//
// The record of the route that ends is gone already, so the end of ctx does not stop
// this (settleContext).
//
// ended is the participant whose route goes. Where the peer's queue is too full to take
// the other route, replacePastQueue settles the slot.
func (a *reactorAPIAdapter) replaceDirectOrigin(ctx context.Context, peer *Peer, ended plugin.SelectedOwner, survivor *directOriginContribution, slots slotLimit) (withdrawn bool, err error) {
	bounded, cancel := settleContext(ctx)
	defer cancel()
	session := peer.currentSession()
	identity, item := survivor.build.originIdentity, survivor.nlriItem
	settled, err := a.offerBehind(bounded, peer, identity, math.MaxUint64, slots)
	if settled {
		return false, err
	}
	if errors.Is(err, ErrOpQueueFull) {
		return a.replacePastQueue(ctx, peer, ended, identity, item, slots)
	}
	withdrawn, sendErr := peer.withdrawReplaced(ctx, session, identity.family, item, slots)
	return withdrawn, errors.Join(err, sendErr)
}

// withdrawReplaced withdraws the route of item that a participant sent and took back,
// where no other participant's could replace it. withdrawn says that the slot was
// emptied. It has a settleContext of its own, because the offers before it can have used
// up theirs. MUST be called without p.mu, writeMu or the adjOut lock held.
func (p *Peer) withdrawReplaced(ctx context.Context, session *Session, fam family.Family, item nlri.NLRI, slots slotLimit) (withdrawn bool, err error) {
	newest := slots.newest
	if slots.othersOnly {
		newest = currentMsgID() // The route that ends can have been written since.
	}
	if _, revision := p.heldSlot(session, fam, item); revision == 0 {
		return false, nil
	}
	owner := fwdItem{
		peer: p, session: session, originated: true, directOrigin: true, endsParticipant: true,
		givesBack: true, participantsAsked: true,
	}
	last, done := settleContext(ctx)
	defer done()
	if err := p.sendRefusedRoutes(last, session, fam, []nlri.NLRI{item}, &owner, newest); err != nil {
		return false, err
	}
	_, revision := p.heldSlot(session, fam, item)
	return revision == 0, nil
}

// replacePastQueue settles the slot of identity on peer after the participant ended took
// its route back, when the peer's queue is closed and took nothing more. No withdrawal
// can wait behind the announcements of ended that are still queued, so those are retired.
// Where the peer holds a route already, the newest version of another participant is
// written at once, past the queue, or the route is withdrawn.
//
// An empty slot needs neither. Another participant's version that the peer may have waits
// in the queue itself, or for the replay of the record at session up. An announcement of
// ended that a drain is writing meanwhile is settled by that drain (replaceRetired). MUST
// be called without p.mu, writeMu or the adjOut lock held.
func (a *reactorAPIAdapter) replacePastQueue(ctx context.Context, peer *Peer, ended plugin.SelectedOwner, identity *originIdentity, item nlri.NLRI, slots slotLimit) (withdrawn bool, err error) {
	peer.retireQueuedVersions(ended, identity)
	session := peer.currentSession()
	if _, revision := peer.heldSlot(session, identity.family, item); revision == 0 {
		return false, nil
	}
	bounded, cancel := settleContext(withPastQueue(ctx))
	defer cancel()
	settled, err := a.offerBehind(bounded, peer, identity, math.MaxUint64, slots)
	if settled {
		return false, err
	}
	withdrawn, sendErr := peer.withdrawReplaced(ctx, session, identity.family, item, slots)
	return withdrawn, errors.Join(err, sendErr)
}

// pastQueueKey is the context key of withPastQueue.
type pastQueueKey struct{}

// withPastQueue marks the announcements made under ctx as ones that the direct rail
// writes to the session although the peer's queue is closed (replacePastQueue).
func withPastQueue(ctx context.Context) context.Context {
	return context.WithValue(ctx, pastQueueKey{}, true)
}

// pastQueueFrom reports whether withPastQueue marked ctx.
func pastQueueFrom(ctx context.Context) bool {
	marked, ok := ctx.Value(pastQueueKey{}).(bool)
	return ok && marked
}

// markPeer marks every version recorded for peer, which is losing all of them: its
// export policy has no accept left. A later policy then offers them again
// (Peer.offerWithheldOrigins).
func (t *directOriginTable) markPeer(peer *Peer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key := range t.byPeer[peer] {
		for _, c := range t.entries[key] {
			c.withheld = true
		}
	}
}

// settleBudget bounds the settlement of routes that a peer cannot be sent.
const settleBudget = 5 * readvertiseBarrierBudget

// settleContext returns the context that settles a route which a peer cannot be sent, or
// lost. It keeps the values of ctx and not its end: the peer can hold an older version,
// which no later write takes back, so a command that runs out of time still settles it.
// The caller MUST call the function it returns.
func settleContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleBudget)
}

// policyWithdrawalKey is the context key of withPolicyWithdrawal.
type policyWithdrawalKey struct{}

// withPolicyWithdrawal marks the withdrawals made under ctx as those of a change of
// export policy. Nobody took the routes back, so their records stay, also the kept ones
// that an operator's withdrawal ends (directOriginTable.clearRetainedForWithdraw).
func withPolicyWithdrawal(ctx context.Context) context.Context {
	return context.WithValue(ctx, policyWithdrawalKey{}, true)
}

// policyWithdrawalFrom reports whether withPolicyWithdrawal marked ctx.
func policyWithdrawalFrom(ctx context.Context) bool {
	marked, ok := ctx.Value(policyWithdrawalKey{}).(bool)
	return ok && marked
}
