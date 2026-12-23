// Design: docs/architecture/update-building.md — framing of queued withdrawals at the opQueue drains
// Related: peer_queued_announce.go — the announcement half: queueAnnounceBatch, queuedAnnounceRunLocked
// Related: peer_initial_sync.go — the two drains that call sendQueuedWithdrawalRun
// Related: reactor_api_batch.go — queueWithdrawForPeer queues a command, writeBatchWithdrawUpdate frames it
// Related: reactor_api_retired.go — splitSentNLRIOctets, which NLRIs a failed split wrote

package reactor

import (
	"context"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// queueWithdrawBatch appends one withdrawal per NLRI of w's command to the
// opQueue, in order, under ONE p.mu hold, every entry stamped with one batch
// number (peerOp.Batch) and naming its NLRI by position (peerOp.Index), and
// answers how many it queued.
//
// One hold is what lets a drain frame the command as one UPDATE, as the direct
// write frames it (withdrawBatchFromPeers). Both drains release p.mu around
// every send, so a command appended one NLRI per hold could be cut by a drain
// that took its first NLRI alone before the next was appended.
//
// The gate is read once. errQueueGateOpen queues nothing and answers 0, so the
// caller sends the whole command directly: a command is never split between
// the queue and the direct write. The cap is read once too: the queue takes the
// NLRIs that fit, in order, and ErrOpQueueFull answers how many it took. A
// dropped withdrawal is worse than a dropped announce: the peer keeps
// forwarding to a prefix this speaker has taken back.
//
// Each queued withdrawal of an accepted original retires that original's
// queued announcement (retireQueuedAcceptedLocked). errQueuedWithdrawalShape,
// queuing nothing, answers a nil w: the drain could not frame the withdrawal
// the command asked for. Called with p.mu NOT held.
func (p *Peer) queueWithdrawBatch(w *queuedWithdrawal) (int, error) {
	if w == nil {
		return 0, errQueuedWithdrawalShape
	}
	nlris := w.batch.NLRIs
	p.mu.Lock()
	if !p.queueGateClosedLocked() {
		p.mu.Unlock()
		return 0, errQueueGateOpen
	}
	queued := min(max(p.opQueueMax-len(p.opQueue), 0), len(nlris))
	// Never zero: zero marks an announcement queued on its own (QueueAnnounce).
	p.opQueueBatch++
	batch := p.opQueueBatch
	for index, n := range nlris[:queued] {
		if w.batch.OriginAdmissionID != 0 {
			p.retireQueuedAcceptedLocked(w.batch.OriginAdmissionID, n)
		}
		p.opQueue = append(p.opQueue, peerOp{Type: PeerOpWithdraw, Withdrawal: w, Index: index, Batch: batch})
	}
	if queued == len(nlris) {
		p.mu.Unlock()
		return queued, nil
	}
	size, limit := len(p.opQueue), p.opQueueMax
	p.mu.Unlock()
	routesLogger().Warn("opQueue full, dropping withdraw", "peer", p.settings.Address, "queueSize", size,
		"nlri", nlris[queued], "dropped", len(nlris)-queued, "code", codeDoctorBGPOpQueueFull)
	p.raiseOpQueueFull(size, limit, "withdrawal")
	return queued, ErrOpQueueFull
}

// withdrawnNLRI is the NLRI a PeerOpWithdraw withdraws: its own position in
// the command it came from. MUST be called on a PeerOpWithdraw that
// queueWithdrawBatch queued.
func (op *peerOp) withdrawnNLRI() nlri.NLRI {
	return op.Withdrawal.batch.NLRIs[op.Index]
}

// queuedWithdrawalRunLocked answers how many opQueue entries from start leave
// in one UPDATE: the withdrawal at start and the withdrawals of the same
// command that follow it without a gap (peerOp.Batch). It is the withdrawal
// twin of queuedAnnounceRunLocked, with the same bounds.
//
// The run ends at the first entry that is not such a withdrawal, so an
// announcement, or another command's withdrawal, queued between two of the
// command's withdrawals keeps its place in the order, and a withdrawal never
// overtakes the announcement it follows. `behavior { group-updates false }`
// frames every withdrawal alone, read where every rail reads it (nlriUnitLen).
// The run also ends before the NLRI that would take its NLRI octets past
// nlriOctetsMax, the size of the NLRI build buffer, which is the bound the
// direct write's own NLRI buffer sets on a command (writeBatchNLRI): the direct
// write refuses a command past it whole, where the drain sends the rest as the
// next run.
//
// The entries of a run are consecutive positions of one command's NLRIs, from
// the start entry's Index (queueWithdrawBatch). MUST be called with p.mu held,
// on an entry that is a PeerOpWithdraw.
func (p *Peer) queuedWithdrawalRunLocked(start int, addPath bool, nlriOctetsMax int) int {
	first := &p.opQueue[start]
	unitLen := nlriUnitLen(len(p.opQueue)-start, p.settings.GroupUpdates)
	octets := nlri.LenWithContext(first.withdrawnNLRI(), addPath)
	end := start + 1
	for end-start < unitLen {
		next := &p.opQueue[end]
		if next.Type != PeerOpWithdraw {
			break
		}
		if next.Batch != first.Batch {
			break
		}
		octets += nlri.LenWithContext(next.withdrawnNLRI(), addPath)
		if octets > nlriOctetsMax {
			break
		}
		end++
	}
	return end - start
}

// queuedWithdrawalSend is what one drain send of a run of queued withdrawals
// answers (Peer.sendQueuedWithdrawalRun).
type queuedWithdrawalSend struct {
	// entries is how many opQueue entries the send answers for: the run, or
	// the part of it a build that halved the run kept.
	entries int
	// err is the send's failure, nil when every entry reached the wire. On a
	// failure, unsent is how many of the entries the failure left unwritten,
	// and first the first of them, which the drain charges and names.
	err    error
	unsent int
	first  nlri.NLRI
}

// sendQueuedWithdrawalRun sends the run of runLen queued withdrawals that
// starts with op (queuedWithdrawalRunLocked), framed from the command it came
// from into attrBuf and nlriBuf, the pooled pair the direct write builds a
// command into (withdrawBatchFromPeers), and split by the same splitter at the
// session's maximum message size. Both drains call it, so they cannot frame a
// withdrawal differently, and the queued withdrawal and the direct one are the
// same UPDATE.
//
// It reads only op's command, which is immutable once queued, so it needs no
// p.mu: a failed send's unsent routes are told apart here, with no lock held.
// It is written on session, the drain's own, never on the session the peer
// holds by then. MUST be called without p.mu held: withdrawFactsFor reads the
// peer through its locking accessors. The caller MUST keep attrBuf and nlriBuf
// until it returns.
func (p *Peer) sendQueuedWithdrawalRun(session *Session, op *peerOp, runLen int, attrBuf, nlriBuf []byte, maxMsgSize int) queuedWithdrawalSend {
	w := op.Withdrawal
	unit := w.batch
	unit.NLRIs = w.batch.NLRIs[op.Index : op.Index+runLen]
	nc := p.negotiated.Load()
	if nc == nil {
		return queuedWithdrawalSend{entries: runLen, err: errQueuedWithdrawalNoSession, unsent: runLen, first: unit.NLRIs[0]}
	}
	facts := withdrawFactsFor(p, &unit, p.IsIBGP(), nc)
	update := w.buildRun(attrBuf, nlriBuf, &unit, facts)
	entries := len(unit.NLRIs)
	// Both opQueue drains retain the accepted-entry restriction through every
	// split and the final socket/table lock. The background drain owns no
	// caller context; the private shape retains only a restrictive fact.
	owner := fwdItem{peer: p, session: session, originated: true, registryRetirement: w.registryRetirement, endsParticipant: w.endsParticipant}
	// A refused build reaches the split as a nil update, which answers
	// errBuildRejected.
	err := session.sendUpdateOwnedWithSplit(context.Background(), update, maxMsgSize, facts.addPath, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
	if err == nil {
		return queuedWithdrawalSend{entries: entries}
	}
	sent := 0
	if octets, known := queuedSendSentOctets(update, err, maxMsgSize, facts.addPath, unit.Family, withdrawChunkNLRIBytes); known {
		sent = sentNLRICount(unit.NLRIs, octets, facts.addPath)
	}
	return queuedWithdrawalSend{entries: entries, err: err, unsent: entries - sent, first: unit.NLRIs[sent]}
}

// buildRun builds the UPDATE withdrawing unit, a run of this command's queued
// withdrawals. The withdrawals it leaves out stay queued for the drain to reach
// next, as a run of their own (buildWithdrawRun).
func (w *queuedWithdrawal) buildRun(attrBuf, nlriBuf []byte, unit *bgptypes.NLRIBatch, facts announceFacts) *message.Update {
	return w.adapter.buildWithdrawRun(attrBuf, nlriBuf, unit, facts)
}

// buildWithdrawRun builds the UPDATE withdrawing unit into attrBuf and nlriBuf,
// and narrows unit.NLRIs to the withdrawals that UPDATE answers for, always at
// least one. The caller MUST build the ones left out in a run of their own. A
// nil answer is a build the buffers refused, logged once (logWithdrawRefusal).
//
// A run whose NLRIs do not fit nlriBuf, or whose attributes do not fit attrBuf,
// is built again with its first withdrawal alone. When that fails too, no
// UPDATE can carry that withdrawal, and the whole run is refused once.
// Otherwise the run is halved until it fits.
func (a *reactorAPIAdapter) buildWithdrawRun(attrBuf, nlriBuf []byte, unit *bgptypes.NLRIBatch, facts announceFacts) *message.Update {
	update, stage := a.writeBatchWithdrawUpdate(attrBuf, nlriBuf, unit, facts)
	if update != nil {
		return update
	}
	run := unit.NLRIs
	if len(run) > 1 {
		unit.NLRIs = run[:1]
		alone, _ := a.writeBatchWithdrawUpdate(attrBuf, nlriBuf, unit, facts)
		unit.NLRIs = run
		if alone != nil {
			// Bounded by log2 of the run's length: each pass halves it, and
			// the first withdrawal alone fits.
			for update == nil && len(unit.NLRIs) > 1 {
				unit.NLRIs = unit.NLRIs[:len(unit.NLRIs)/2]
				update, stage = a.writeBatchWithdrawUpdate(attrBuf, nlriBuf, unit, facts)
			}
			if update != nil {
				return update
			}
		}
	}
	logWithdrawRefusal(unit, stage, len(attrBuf), len(nlriBuf))
	return nil
}

// withdrawChunkNLRIBytes reads the withdrawn routes of one chunk the splitter
// cut from a withdrawal the builder made, for splitSentNLRIOctets. Its
// refusal is errAnnounceQueueBoundary, which here means only that the sent
// part cannot be told, so the drain charges the whole run.
//
// RFC 4271 Section 4.3: IPv4 unicast withdrawals are the Withdrawn Routes field.
// RFC 4760 Section 4: MP_UNREACH_NLRI carries AFI(2), SAFI(1), then the
// withdrawn routes to the end of the attribute.
func withdrawChunkNLRIBytes(chunk *message.Update, fam family.Family) (int, error) {
	if len(chunk.WithdrawnRoutes) != 0 {
		if fam != family.IPv4Unicast {
			return 0, errAnnounceQueueBoundary
		}
		return len(chunk.WithdrawnRoutes), nil
	}
	iter := attribute.NewAttrIterator(chunk.PathAttributes)
	for {
		code, _, value, ok := iter.Next()
		if !ok {
			return 0, errAnnounceQueueBoundary
		}
		if code == attribute.AttrMPUnreachNLRI {
			// RFC 4760 Section 4.
			chunkFamily, offset, err := pathsLimitMP(value, false)
			if err != nil {
				return 0, errAnnounceQueueBoundary
			}
			if chunkFamily != fam {
				return 0, errAnnounceQueueBoundary
			}
			return len(value) - offset, nil
		}
	}
}

// sentNLRICount answers how many NLRIs from the start of nlris the octets a
// failed split wrote carried, or 0 when the octets do not end on an NLRI
// boundary inside nlris, which the splitter never does: then the whole run is
// charged. The completed chunks carrying every NLRI answers 0 too, because the
// chunk that failed then carried none of the run's, and there is nothing to
// tell apart.
func sentNLRICount(nlris []nlri.NLRI, octets int, addPath bool) int {
	for index, n := range nlris {
		if octets == 0 {
			return index
		}
		octets -= nlri.LenWithContext(n, addPath)
		if octets < 0 {
			return 0
		}
	}
	return 0
}
