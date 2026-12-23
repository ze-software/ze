// Design: docs/architecture/update-building.md — framing of queued announcements at the opQueue drains
// Related: peer_initial_sync.go — the two drains that call buildQueuedAnnounceLocked
// Related: peer_rib_routes.go — buildQueuedRoutesUpdate, the build a run goes through
// Related: reactor_api_batch.go — queueAnnounceForPeerWithFallback queues a command through queueAnnounceBatch, nlriUnitLen frames it
// Related: reactor_api_retired.go — splitSentNLRIOctets, which NLRIs a failed split wrote
// Related: peer_queued_withdraw.go — the withdrawal half: queueWithdrawBatch, queuedWithdrawalRunLocked

package reactor

import (
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// queuedAnnounceBatch is what one command queues toward one peer: an
// announcement per NLRI, every other field shared (queueAnnounceBatch).
type queuedAnnounceBatch struct {
	nlris         []nlri.NLRI
	nextHop       netip.Addr
	attrs         []attribute.Attribute
	asPath        *attribute.ASPath
	nextHopPolicy bgptypes.NextHopPolicy
	replay        bgptypes.ReplayKind
	// admission is the accepted redistribution ID the command was admitted
	// under, so a later queued withdrawal of that original can retire it before
	// any drain writes it (peerOp.Admission); zero for every other announce.
	admission uint64
	// allowASSet carries verified ExaBGP bridge AS_SET origination,
	// legacyOriginFallback the fallback around a non-OriginIntake ordinary
	// owner, and directOrigin a route tracked in the reactor's
	// directOriginTable (peerOp).
	allowASSet           bool
	legacyOriginFallback bool
	directOrigin         bool
	// origins records the queued routes of a tracked participant.
	origins queuedOrigins
}

// queuedAnnounceUnit is one UPDATE a drain sends for queued announcements.
type queuedAnnounceUnit struct {
	// update is nil when the build was refused, already logged: the drain hands
	// it to sendUpdateOwnedWithSplit, which answers errBuildRejected.
	update *message.Update
	// entries is how many opQueue entries the unit answers for, retired ones
	// included, and routes how many of them it carries.
	entries int
	routes  int
	// refused holds the routes of a unit whose build was refused, which no UPDATE
	// names: the drain withdraws them (withdrawRefusedRoutes). Nil otherwise.
	refused []nlri.NLRI
}

// queueAnnounceBatch appends one announcement per NLRI of b to the opQueue,
// in order, under ONE p.mu hold, every entry stamped with one batch number
// (peerOp.Batch), and answers how many it queued.
//
// One hold is what lets a drain frame the command as one UPDATE. Both drains
// release p.mu around every send, so a command appended one NLRI per hold could
// be cut by a drain that took its first NLRI alone before the next was
// appended, and leave in two UPDATEs.
//
// The gate is read once. errQueueGateOpen queues nothing and answers 0, so the
// caller sends the whole command directly: a command is never split between
// the queue and the direct write. The cap is read once too: the queue takes the
// NLRIs that fit, in order, and ErrOpQueueFull answers how many it took; past
// the cap the rest never reach the peer, as QueueAnnounce says.
//
// A queued route keeps b.nextHopPolicy and is resolved against the session
// that drains it (resolveQueuedNextHop). Called with p.mu NOT held.
func (p *Peer) queueAnnounceBatch(b *queuedAnnounceBatch) (int, error) {
	p.mu.Lock()
	if !p.queueGateClosedLocked() {
		p.mu.Unlock()
		return 0, errQueueGateOpen
	}
	queued := min(max(p.opQueueMax-len(p.opQueue), 0), len(b.nlris))
	// Never zero: zero marks a route queued on its own (QueueAnnounce).
	p.opQueueBatch++
	batch := p.opQueueBatch
	for _, n := range b.nlris[:queued] {
		p.opQueue = append(p.opQueue, peerOp{
			Type: PeerOpAnnounce, Route: rib.NewRouteWithASPath(n, b.nextHop, b.attrs, b.asPath),
			NextHopPolicy: b.nextHopPolicy, Replay: b.replay, Admission: b.admission, Batch: batch,
			AllowASSet: b.allowASSet, LegacyOriginFallback: b.legacyOriginFallback, DirectOrigin: b.directOrigin,
			Slots: b.origins.slots, Participant: b.origins.owner,
		})
	}
	b.origins.record(p, b.nlris[:queued])
	if queued == len(b.nlris) {
		p.mu.Unlock()
		return queued, nil
	}
	size, limit := len(p.opQueue), p.opQueueMax
	p.mu.Unlock()
	routesLogger().Warn("opQueue full, dropping announce", "peer", p.settings.Address, "queueSize", size,
		"nlri", b.nlris[queued], "dropped", len(b.nlris)-queued, "code", codeDoctorBGPOpQueueFull)
	p.raiseOpQueueFull(size, limit, "announcement")
	return queued, ErrOpQueueFull
}

// queuedAnnounceRunLocked answers the opQueue entries after start that leave in
// the same UPDATE as the announcement at start: the announcements that follow
// it without a gap and that the same command queued (peerOp.Batch).
//
// It exists so the queued announcement and the direct one are framed alike.
// Until 2026-12-08 both drains wrote one UPDATE per queued route, while the
// direct write groups a command's NLRIs (announceBatchToPeers). One command then
// reached the wire in two shapes, chosen by whether it arrived before or after
// the initial sync ended: test/exabgp-compat api-attributes-path, whose helper
// announces two NLRIs the moment it starts, saw two single-NLRI UPDATEs on a
// loaded CI host where its recording, and ExaBGP, hold one. Both shapes
// conform, and the command, not the timing, decides which one is sent. A
// queued withdrawal command is framed the same way, by the same bounds
// (queuedWithdrawalRunLocked).
//
// The run ends at the first entry that is not such an announcement, so an
// operation another caller queued between two of the command's routes keeps its
// place in the order. A retired entry inside the run is part of it and carries
// no NLRI. `behavior { group-updates false }` frames every route alone, read
// where every rail reads it (nlriUnitLen). The run also ends before the NLRI
// that would take its NLRI octets past nlriOctetsMax, the size of the NLRI
// build buffer, which is the bound the direct write's own NLRI buffer sets on a
// command (writeBatchNLRI): the direct write refuses a command past it whole,
// where the drain sends the rest as the next run.
//
// The answer aliases p.opQueue. MUST be called with p.mu held, on an entry that
// is a PeerOpAnnounce, and the answer MUST NOT be read after p.mu is released.
func (p *Peer) queuedAnnounceRunLocked(start int, addPath bool, nlriOctetsMax int) []peerOp {
	first := &p.opQueue[start]
	unitLen := 1
	if first.Batch != 0 {
		unitLen = nlriUnitLen(len(p.opQueue)-start, p.settings.GroupUpdates)
	}
	octets := nlri.LenWithContext(first.Route.NLRI(), addPath)
	end := start + 1
	for end-start < unitLen {
		next := &p.opQueue[end]
		if next.Type != PeerOpAnnounce {
			break
		}
		if next.Batch != first.Batch {
			break
		}
		if !next.Retired {
			octets += nlri.LenWithContext(next.Route.NLRI(), addPath)
			if octets > nlriOctetsMax {
				break
			}
		}
		end++
	}
	return p.opQueue[start+1 : end]
}

// buildQueuedAnnounceLocked builds the UPDATE for the announcement at start and
// the run that leaves with it (queuedAnnounceRunLocked), the NLRIs into nlriBuf
// and the attributes into attrBuf, the pair of pooled build buffers the direct
// write builds a command into (announceBatchToPeers). Both drains call it, so
// they cannot frame a queued announcement differently. A run within the bound
// is built whole, and the drain's sendUpdateOwnedWithSplit then splits it at
// the session's maximum message size exactly as the direct write's split does.
//
// A run whose attributes do not fit attrBuf beside it is built again with its
// first route alone. When that fails too, the attributes alone overflow, and
// every route of the run carries them: the whole run is refused once, as the
// direct write refuses a whole command, with one log line and one count. When
// the first route alone fits, an MP_REACH_NLRI carrying the NLRIs was the cause,
// and the run is halved until it fits: the entries left out stay queued and the
// drain reaches them next, as a run of their own. The direct write refuses such
// a command whole. Only the build kept is logged and counted
// (logRIBRouteRefusal), so a route that leaves in a smaller run is never
// reported as not sent.
//
// MUST be called with p.mu held: it reads p.settings directly, as the drains do
// (the p.IsIBGP() accessor would deadlock, RLock while holding Lock).
func (p *Peer) buildQueuedAnnounceLocked(attrBuf, nlriBuf []byte, start int, nextHop netip.Addr, addPath bool, addr string) queuedAnnounceUnit {
	route := p.opQueue[start].Route
	more := p.queuedAnnounceRunLocked(start, addPath, len(nlriBuf))
	update, err := buildQueuedRoutesUpdate(attrBuf, nlriBuf, route, more, nextHop, p.settings.LocalAS, p.settings.IsIBGP(), p.asn4(), addPath, p.settings.FlowSpecRedirectNextHop)
	if len(more) > 0 && errors.Is(err, errRIBRouteAttributesTooLarge) {
		if _, aloneErr := buildQueuedRoutesUpdate(attrBuf, nlriBuf, route, nil, nextHop, p.settings.LocalAS, p.settings.IsIBGP(), p.asn4(), addPath, p.settings.FlowSpecRedirectNextHop); aloneErr == nil {
			// Bounded by log2 of the run's length: each pass halves it, and the
			// first route alone fits.
			for len(more) > 0 && errors.Is(err, errRIBRouteAttributesTooLarge) {
				more = more[:len(more)/2]
				update, err = buildQueuedRoutesUpdate(attrBuf, nlriBuf, route, more, nextHop, p.settings.LocalAS, p.settings.IsIBGP(), p.asn4(), addPath, p.settings.FlowSpecRedirectNextHop)
			}
		}
	}
	unit := queuedAnnounceUnit{update: update, entries: 1 + len(more), routes: 1}
	for i := range more {
		if more[i].Retired {
			logRetiredDropped(addr, &more[i])
			continue
		}
		unit.routes++
	}
	if err != nil {
		logRIBRouteRefusal(err, route.NLRI(), unit.routes, nextHop, len(attrBuf), len(nlriBuf))
		unit.refused = append(make([]nlri.NLRI, 0, unit.routes), route.NLRI())
		for i := range more {
			if !more[i].Retired {
				unit.refused = append(unit.refused, more[i].Route.NLRI())
			}
		}
	}
	return unit
}

// queuedSendSentOctets answers how many NLRI octets the chunks a failed split
// send of update completed carried, and true, where that can be told: those
// chunks carried a prefix of update's NLRIs, in order, and splitSentNLRIOctets
// counts its octets by re-running the same split over update, reading each
// chunk with chunkOctets. It answers false where nothing can be told apart, and
// the drain then charges the whole unit: a failure before any chunk was
// written, output the failing chunk's export policy committed in a transformed
// shape (partial), or a split that no longer matches.
//
// It reads only update, so the drains call it with p.mu NOT held, before the
// build buffers update borrows are returned.
func queuedSendSentOctets(update *message.Update, sendErr error, maxMsgSize int, addPath bool, fam family.Family, chunkOctets func(*message.Update, family.Family) (int, error)) (int, bool) {
	var progress *splitUpdateFailure
	if !errors.As(sendErr, &progress) {
		return 0, false
	}
	if progress.completed == 0 {
		return 0, false
	}
	if progress.partial {
		return 0, false
	}
	octets, err := splitSentNLRIOctets(update, maxMsgSize, addPath, fam, progress.completed, chunkOctets)
	if err != nil {
		return 0, false
	}
	return octets, true
}

// queuedUnitUnsentLocked answers how many routes of the unit built at start a
// failed send left unwritten, and the first of them, so the drain charges and
// names only those (recordOriginRefusal, warnRouteNotSent). sentOctets is the
// answer of queuedSendSentOctets, read before p.mu was taken, and sentKnown
// whether it could tell.
//
// Where the sent part cannot be told, the whole unit is charged and its first
// route named, which is what a unit of one route always is: queuedSendSentOctets
// answered false, or a withdrawal retired one of the unit's entries while it
// was on the wire, which shifts the queue's view of what the update carried.
//
// MUST be called with p.mu held, on the entries buildQueuedAnnounceLocked built
// unit from.
func (p *Peer) queuedUnitUnsentLocked(start int, unit queuedAnnounceUnit, sentOctets int, sentKnown, addPath bool) (int, nlri.NLRI) {
	first := p.opQueue[start].Route.NLRI()
	if !sentKnown {
		return unit.routes, first
	}
	retired := 0
	for i := start; i < start+unit.entries; i++ {
		if p.opQueue[i].Retired {
			retired++
		}
	}
	if retired != unit.entries-unit.routes {
		return unit.routes, first
	}
	consumed := sentOctets
	sent := 0
	for i := start; i < start+unit.entries; i++ {
		op := &p.opQueue[i]
		if op.Retired {
			continue
		}
		if consumed == 0 {
			return unit.routes - sent, op.Route.NLRI()
		}
		consumed -= nlri.LenWithContext(op.Route.NLRI(), addPath)
		if consumed < 0 {
			// A chunk ended inside an NLRI, which the splitter never does.
			return unit.routes, first
		}
		sent++
	}
	// The completed chunks carried every route, so the chunk that failed carried
	// none of the unit's: nothing to tell apart, so the unit is charged whole.
	return unit.routes, first
}
