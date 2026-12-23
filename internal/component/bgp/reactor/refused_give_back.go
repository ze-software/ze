// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: origin_refused.go -- the withdrawals that note a slot here
// Related: queued_refused.go -- the same hand-back, where no write lock is held
// Related: reactor_readvertise.go -- readvertiseWorker, which runs giveBackDisplaced
// Related: session_ownership_walk.go -- recordNLRI, which empties the slot

package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// refusedGiveBack is one route that a refusal withdrew under the write lock. A
// route of another origin that it had displaced can still be owed to the peer.
type refusedGiveBack struct {
	family family.Family
	item   nlri.NLRI
	key    adjOutKey
	// kind is the origin whose version was withdrawn.
	kind originSlotKind
	// displaced is the RIB's route that the withdrawn one held back, and
	// hasDisplaced says there was one.
	displaced    fwdPathKey
	hasDisplaced bool
	// participantsAsked says that no participant is left to offer a route
	// (fwdItem.participantsAsked).
	participantsAsked bool
	// passed is the seq of the participant's version that was withdrawn, which
	// noteGiveBack marked. Zero says that none was found, and then each recorded one
	// is offered.
	passed uint64
}

// noteGiveBack notes the slot of key, whose route the withdrawal being written
// takes back, for giveBackDisplaced. The write lock is held here, and the RIB can
// be waiting for the very write that was refused, so nobody can be asked for the
// displaced route yet. A route of another speaker and one the RIB selected
// displaced nothing. A configured route and a named commit keep no record of the
// RIB's route they displaced. raw is the withdrawn NLRI in the peer's wire form. Caller
// MUST hold writeMu and the table's mutex, before the slot is emptied.
//
// A participant's version that leaves here is marked at once
// (directOriginContribution.withheld), whoever gives its slot back: the next change of
// export policy can run before the worker does.
func (w *adjOutWrite) noteGiveBack(fam family.Family, raw []byte, key adjOutKey) {
	entry := w.table.routes[key]
	if entry == nil {
		return
	}
	if entry.owner.source != nil {
		return
	}
	if entry.hasSelection() {
		return
	}
	item := giveBackNLRI(fam, raw, key.addPath)
	if item == nil {
		return
	}
	note := refusedGiveBack{family: fam, item: item, key: key, kind: entry.originSlot()}
	if item := w.session.sentForward; item != nil {
		note.participantsAsked = item.participantsAsked
		if note.kind == originSlotParticipant && !note.participantsAsked {
			note.passed = item.peer.markGivenBack(&note)
		}
	}
	if d, held := w.table.displacedEntry(key); held {
		note.displaced, note.hasDisplaced = d.key, true
	}
	w.table.giveBacks = append(w.table.giveBacks, note)
	select {
	case w.table.giveBackWake <- struct{}{}:
	default: // One wake is pending; the worker takes the whole list when it runs.
	}
}

// markGivenBack marks the participant's version that note withdraws, and returns its
// seq, zero for none. It takes only the lock of the record, which is a leaf.
func (p *Peer) markGivenBack(note *refusedGiveBack) uint64 {
	if p == nil {
		return 0
	}
	if p.reactor == nil {
		return 0
	}
	identity := p.giveBackIdentity(note)
	if identity == nil {
		return 0
	}
	return p.reactor.directOrigins.markHeld(p, identity)
}

// giveBackIdentity returns the identity under which participants record note's route,
// nil for a route that is never recorded.
func (p *Peer) giveBackIdentity(note *refusedGiveBack) *originIdentity {
	identity, err := newOriginIdentity(note.family, originNativeBytes(note.item), note.item.PathID(), nlri.HasPathID(note.item))
	// refuse-by-default: guards giveBackParticipant -- a route with no identity was never recorded, so no participant stands behind it
	if err != nil {
		return nil
	}
	if note.key.addPath && !identity.hasPathID && !p.reactor.directOrigins.records(p, identity) {
		// The announcement can have named Path Identifier 0 itself.
		identity.hasPathID = true
	}
	return identity
}

// giveBackNLRI returns an owned copy of raw, a withdrawn NLRI of fam in the
// peer's wire form, as a command or the configuration names the route: unicast by
// its prefix, and a labeled route with a label field that reads as a whole stack.
// Path Identifier 0 is left off, because a route that was given none is sent
// under it. The answer is nil when raw is too short to name a route.
func giveBackNLRI(fam family.Family, raw []byte, addPath bool) nlri.NLRI {
	const pathIDOctets = 4 // RFC 7911 Section 3.
	named := false
	if addPath {
		if len(raw) < pathIDOctets {
			return nil
		}
		named = binary.BigEndian.Uint32(raw) != 0
		if !named {
			raw = raw[pathIDOctets:]
		}
	}
	switch fam {
	case family.IPv4Unicast, family.IPv6Unicast:
		item, _, err := nlri.ParseINET(fam.AFI, fam.SAFI, raw, named)
		// refuse-by-default: guards noteGiveBack -- bytes that name no route have no other owner to ask
		if err != nil {
			return nil
		}
		return item
	}
	owned := slices.Clone(raw)
	native := owned
	if named {
		native = owned[pathIDOctets:]
	}
	if nlrisplit.CarriesCompatibility(fam) {
		if len(native) < 4 { // The Length octet and the Compatibility field.
			return nil
		}
		oweAnnouncementFraming(fam, native)
	}
	item, err := nlri.NewWireNLRI(fam, owned, named)
	// refuse-by-default: guards noteGiveBack -- bytes that name no route have no other owner to ask
	if err != nil {
		return nil
	}
	return item
}

// refreshGivenBack sends the configured routes of fam that stand in the slots of
// entries, recorded routes of participants, again during a refresh. A refresh
// skips a configured route whose prefix a participant announces, because that
// participant's route is sent. Where it was refused, or export policy denied it, the
// peer holds the configured one, and drops what a refresh does not send again (RFC 7313 Section 4). newest
// is the last message ID allocated before entries were sent: the slot of a
// configured route that their refusal already gave back names a later one, and is
// left alone. MUST be called without p.staticMu held.
func (p *Peer) refreshGivenBack(ctx context.Context, session *Session, nc *NegotiatedCapabilities, fam family.Family, entries []directOriginSnapshotEntry, newest uint64) (sent, refused int, err error) {
	if len(entries) == 0 {
		return 0, 0, nil
	}
	offered := make(map[int]struct{})
	var index directEntryIndex // Built at the first configured route of fam.
	covering := func(route *StaticRoute) int {
		if index == nil {
			index = indexDirectEntries(entries)
		}
		if at, found := index[staticRouteName(route)]; found {
			return at
		}
		return -1
	}
	staticSent, staticRefused, staticErr := p.refreshStaticRoutesWhere(ctx, session, fam, func(route *StaticRoute) bool {
		at := covering(route)
		if at < 0 {
			return false
		}
		kind, revision := p.heldSlot(session, fam, entries[at].nlriItem)
		if kind != originSlotStatic {
			return false
		}
		if revision > newest {
			return false
		}
		offered[at] = struct{}{}
		return true
	})
	defaultSent, defaultRefused, defaultErr := p.refreshDefaultOriginateRoutesWhere(ctx, session, nc, fam, func(route *StaticRoute) bool {
		at := covering(route)
		if at < 0 {
			return false
		}
		kind, revision := p.heldSlot(session, fam, entries[at].nlriItem)
		if revision == 0 {
			_, static := offered[at] // The static default route was refused just now.
			return static
		}
		return kind == originSlotDefault && revision <= newest
	})
	return staticSent + defaultSent, staticRefused + defaultRefused, errors.Join(staticErr, defaultErr)
}

// takeGiveBacks empties the list of noted slots and returns it with the session
// it belongs to.
func (a *adjRIBOut) takeGiveBacks() (*Session, []refusedGiveBack) {
	a.mu.Lock()
	defer a.mu.Unlock()
	notes := a.giveBacks
	a.giveBacks = nil
	return a.session, notes
}

// slotEmpty reports whether session is current and holds no route under key.
func (a *adjRIBOut) slotEmpty(session *Session, key adjOutKey) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.session == session && a.routes[key] == nil
}

// giveBackDisplaced sends the routes that the refused ones of adjRIBOut.giveBacks
// had displaced: the RIB's, then that of another participant, then the configured
// one, as withdrawRefusedBatch does for a refused command. The peer has already
// been sent the withdrawal. A slot that holds a route again is left alone.
//
// It ends: only the withdrawal of a route that a slot holds notes one, and what is
// sent here goes to a slot that is empty. Another owner can fill the slot while the
// route is built, so the writer looks again under its lock, and then writes nothing
// (slotLimit). The RIB's selected route needs no such look: the
// writer holds it back from a slot that a direct route holds. It runs on the readvertise worker. MUST
// be called without p.mu, p.staticMu, writeMu or the adjOut lock held.
func (p *Peer) giveBackDisplaced(ctx context.Context) {
	session, notes := p.adjOut.takeGiveBacks()
	if len(notes) == 0 {
		return
	}
	if session == nil {
		return
	}
	if p.currentSession() != session {
		return
	}
	notes = p.giveBackSelected(ctx, session, notes)
	left := notes[:0]
	for i := range notes {
		if ctx.Err() != nil {
			return
		}
		if !p.adjOut.slotEmpty(session, notes[i].key) {
			continue
		}
		if p.giveBackParticipant(ctx, &notes[i]) {
			continue // Sent, or on its way, and then a configured route would stop it.
		}
		left = append(left, notes[i])
	}
	notes = left
	owed := make([]nlri.NLRI, 0, len(notes))
	for i := range notes {
		// The configuration pass that lost its route sends the other configured one
		// itself (giveDefaultBackFor), and would only meet the refusal again here.
		if notes[i].kind.configured() {
			continue
		}
		if p.adjOut.slotEmpty(session, notes[i].key) {
			owed = append(owed, notes[i].item)
		}
	}
	if ctx.Err() != nil {
		return
	}
	// The slots are empty, so what is left over needs no withdrawal.
	p.restoreConfiguredWhere(owed, slotLimit{bounded: true})
}

// giveBackSelected asks the RIB for the routes of notes that had been held back,
// one family at a time, and returns the notes it did not settle.
func (p *Peer) giveBackSelected(ctx context.Context, session *Session, notes []refusedGiveBack) []refusedGiveBack {
	left := make([]refusedGiveBack, 0, len(notes))
	for start := 0; start < len(notes); {
		fam := notes[start].family
		end := start + 1
		for end < len(notes) && notes[end].family == fam {
			end++
		}
		run := notes[start:end]
		start = end

		var handBacks []directWithdrawHandBack
		for i := range run {
			if !run[i].hasDisplaced {
				continue
			}
			if !p.adjOut.slotEmpty(session, run[i].key) {
				continue
			}
			handBacks = append(handBacks, directWithdrawHandBack{
				item: run[i].item, key: run[i].key, displacedKey: run[i].displaced,
				prefixArg: refreshSelectedPrefixArg(fam, run[i].item),
			})
		}
		if len(handBacks) == 0 {
			left = append(left, run...)
			continue
		}
		unreplaced := p.handBackWithheld(ctx, session, fam, handBacks)
		// handBacks has the order of run, and unreplaced that of handBacks, so one
		// walk of the three finds the routes that are still owed.
		asked, unsent := 0, 0
		for i := range run {
			if asked < len(handBacks) && handBacks[asked].item == run[i].item {
				asked++
				if unsent == len(unreplaced) {
					continue // The RIB sent its route.
				}
				if unreplaced[unsent] != run[i].item {
					continue // The RIB sent its route.
				}
				unsent++
			}
			left = append(left, run[i])
		}
	}
	return left
}

// giveBackParticipant offers the routes that participants still announce for note's
// slot, the newest first, until one fills it (offerBehind), and reports whether the
// slot is settled. When note's own route was a participant's, the walk starts behind
// that version. A route that is withheld here stays recorded and is marked.
func (p *Peer) giveBackParticipant(ctx context.Context, note *refusedGiveBack) bool {
	if p.reactor == nil {
		return false
	}
	if note.participantsAsked {
		return false
	}
	identity := p.giveBackIdentity(note)
	if identity == nil {
		return false
	}
	below := uint64(math.MaxUint64)
	if note.passed != 0 {
		below = note.passed
	}
	adapter := &reactorAPIAdapter{r: p.reactor}
	settled, err := adapter.offerBehind(ctx, p, identity, below, slotLimit{bounded: true})
	if err != nil {
		routesLogger().Warn("the route of another participant was not sent again after a route was refused",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", note.family.String(), "nlri", note.item.String(), "error", err)
	}
	return settled
}
