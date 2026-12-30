// Design: docs/architecture/plugin/rib-storage-design.md -- source-owned DOWN recovery.
// RFC: standards/rfc/short/rfc4271.md -- Decision and Update-Send Process (Sections 9.1.3, 9.2)
// RFC: standards/rfc/short/rfc4456.md -- reflection rules a recovery candidate is refused by
package reactor

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errRecoveryNotWritten = errors.New("source-DOWN recovery operation was not written")

// errRecoveryDestinationClosed: the destination had no Established session
// when the admission reached its worker, so nothing was written. The session
// owning the keys is closing, and its close drops the owed set.
var errRecoveryDestinationClosed = errors.New("source-DOWN recovery destination session closed before the write")

// errRecoveryBufferPartial: the read buffer pool had no buffer for a key of
// the admission. The keys staged before it were decided; the rest stay owed,
// and the worker's next round asks for them once this admission's buffers are
// back in the pool.
var errRecoveryBufferPartial = errors.New("source-DOWN recovery deferred keys: read buffer pool exhausted")

// errRecoveryBufferStalled: the read buffer pool had no buffer for the first
// key of the admission, so nothing was decided. Other writes hold the buffers,
// and the worker backs off before its next round (recoveryStallMax).
var errRecoveryBufferStalled = errors.New("source-DOWN recovery decided nothing: read buffer pool exhausted")

// errRecoverySourcePassed: the elected route's session ended, the end was
// delivered, and nothing lets this election send the route
// (electionSourcePassed). The next route of the same answer is tried.
var errRecoverySourcePassed = errors.New("elected route's source session ended and its routes cannot be sent")

// recoveryAdmission owns every route and post-policy section from one lookup
// of one destination session's owed keys. Producers MUST stage all items
// before dispatch; the destination worker MUST admit each key once under
// writeMu and complete the operation once at release. No IPC or RIB lookup
// runs under writeMu. This cold receipt is bounded by the lookup response and
// its policy output, not another persistent route inventory.
type recoveryAdmission struct {
	peer    *Peer
	session *Session
	// nlri is the advertisement of the key being staged, which an
	// egress-denied survivor withdraws.
	nlri  []byte
	items []fwdItem
	// itemKeys holds, per item, the index of the key it decides.
	itemKeys []int
	keys     []recoveryAdmitKey
	ctx      context.Context
	settled  bool
	err      error
	done     chan struct{}
	// sources is the round's source snapshot, taken by newRecoveryAdmission
	// through recoverySources and by nothing else. A survivor the round judged
	// sessionless is judged against it, so its exclusion is bounded by the
	// snapshot's issued generation: a session the source started after it is
	// newer and lifts the exclusion. The round drains these receipts before
	// its lookup, so the snapshot it judges against is the one it drained.
	sources recoverySourceSnapshot
	// pathsLimit is the peer's PATHS-LIMIT for the admission's family at an
	// ADD-PATH destination, zero when the peer set none: a nonzero bound
	// makes each key a limited election (queuePathsLimitElection).
	pathsLimit uint16
	// policyHeld marks, per item, a section admit held back because its
	// original import admission is superseded (sourcePolicyCurrent). Nil
	// until admit holds one; read by writes for a recoveryKeyPolicyStale key.
	policyHeld []bool
	// elector is the process that answers this round. Its retained leases are
	// the only right to send a route of an ended session. Nil grants none.
	elector *process.Process
	// electing is elector's identity, read once and only when an answer names
	// an ended session or the client holds a path of one (electingOwner). The zero value holds no lease.
	electing     plugin.SelectedOwner
	electingRead bool
	// tokens holds one write token for each ended session the round writes a
	// route of. admit takes them, and fwdPool.releaseRecoveryItems gives them back.
	tokens []sourceReceiptWrite
	// unanswered is what the round may still wait for export filters that do
	// not answer.
	unanswered filterAllowance
}

// newRecoveryAdmission builds the admission of one lookup of destination
// peer's session and takes the round's source snapshot (recoverySources) as
// it does, so an admission cannot exist without the snapshot it is judged
// against. keys may be nil and filled afterward. It is the only constructor:
// a recoveryAdmission literal would carry a zero snapshot, and a survivor
// judged sessionless against it would be excluded only up to generation
// zero, which every session lifts.
func (a *reactorAPIAdapter) newRecoveryAdmission(ctx context.Context, peer *Peer, session *Session, keys []recoveryAdmitKey) *recoveryAdmission {
	return &recoveryAdmission{peer: peer, session: session, ctx: ctx, done: make(chan struct{}),
		sources: a.recoverySources(), keys: keys, unanswered: newFilterAllowance(session)}
}

// electingOwner is the identity that holds the electing process's leases. The
// worker reads it before the round is dispatched, because the read takes the
// process's lock and admit runs under writeMu.
func (admission *recoveryAdmission) electingOwner() plugin.SelectedOwner {
	if admission.electingRead {
		return admission.electing
	}
	admission.electingRead = true
	if admission.elector == nil {
		return admission.electing
	}
	owner, err := admission.elector.SelectedOwner()
	if err != nil {
		// refuse-by-default: guards sourceReceiptRecord.electionLease -- the zero owner of a process that ended holds no lease, so its retained routes are passed over
		return admission.electing
	}
	admission.electing = owner
	return owner
}

// endedSource judges survivor's ended session for this round.
func (admission *recoveryAdmission) endedSource(survivor *ribevents.RecoveryRoute) electionSourceState {
	if survivor.SourceReceipt == 0 {
		// No receipt was recorded, so nothing says that its end was delivered.
		return electionSourceOpen
	}
	return sourceReceipts.electionSource(survivor.SourceReceipt, survivor.SourceOwner,
		admission.electingOwner(), survivor.SourcePolicyEpoch)
}

// takeToken takes the write token that section's ended session needs, once for
// each session of the round. False leaves the section unwritten. Only a route
// that the round judged as a retained one may take it: a route judged while its
// session was up carries none of the marks its source got since.
func (admission *recoveryAdmission) takeToken(section *fwdItem) bool {
	if !section.retainedSource {
		return false
	}
	for i := range admission.tokens {
		if admission.tokens[i].lease.record.id == section.sourceReceipt {
			return true
		}
	}
	token, err := sourceReceipts.beginElection(section.sourceReceipt, admission.electing, section.sourcePolicyEpoch)
	if err != nil {
		// refuse-by-default: guards admit -- without a token the section is not written, and the key stays owed for a round that finds the next route
		return false
	}
	admission.tokens = append(admission.tokens, token)
	return true
}

// covers reports whether a token of this round still lets the worker write
// section, whose source session ended. A purge that began since admit revoked
// the lease and waits for the token.
func (admission *recoveryAdmission) covers(section *fwdItem) bool {
	if !section.retainedSource {
		return false
	}
	for i := range admission.tokens {
		if admission.tokens[i].lease.record.id == section.sourceReceipt {
			return admission.tokens[i].current() == nil
		}
	}
	return false
}

// recoveryKeyOutcome is one owed key's outcome at its admission.
type recoveryKeyOutcome uint8

const (
	recoveryKeyUnspecified recoveryKeyOutcome = iota
	// recoveryKeyWrite: the decision is written (a survivor, or the owed
	// withdrawal), and the record is removed once the write is flushed. A
	// decision with no section (an ADD-PATH WITHDRAW naming no identifier)
	// is written by writing nothing, and its record is removed the same way.
	recoveryKeyWrite
	// recoveryKeyGone: the record left before the admission (a new owner, a
	// decision, a table reset); nothing is left owed.
	recoveryKeyGone
	// recoveryKeyLeftOwed: the epoch moved, or the chosen candidate withdrew
	// the key since the snapshot; the next round decides the record as it
	// stands.
	recoveryKeyLeftOwed
	// recoveryKeyReowed: the chosen survivor's session ended or restarted;
	// the key is owed again with that source excluded.
	recoveryKeyReowed
	// recoveryKeyHeld: decided with nothing to write, because the destination
	// holds the elected candidate's path and its source has no session to send
	// it from. The record is removed as for recoveryKeyWrite.
	recoveryKeyHeld
	// recoveryKeyPolicyStale: a staged announcement's original import
	// admission was superseded after the producer staged it
	// (sourcePolicyCurrent). Its stale sections are held back and never
	// written; the key's other sections (a PATHS-LIMIT election's
	// withdrawals) are written. settle re-owes the key, so the next round
	// elects without the stale survivor (queueRecoveryOutcome).
	recoveryKeyPolicyStale
)

// recoveryAdmitKey is one owed key of an admission, with the record and the
// epoch its round read.
type recoveryAdmitKey struct {
	key    adjOutKey
	record *adjOutOwed
	epoch  uint64
	// candidate is the survivor chosen for the key, with its received
	// message ID; a withdrawal decision has none (source nil).
	candidate adjOutPath
	outcome   recoveryKeyOutcome
	// sessionless reports a candidate that is the destination's own path,
	// because the elected source has no session to send it from. It has no
	// staged section (unsendableSurvivor).
	sessionless bool
	// held reports, from admit on, that the destination has the candidate's
	// received revision. The staged section still reaches the final writer,
	// which leaves it off the wire when the bytes are the same too
	// (adjOutWrite.holdsRecovered). If the source ends first, the path is
	// kept rather than elected away (reowe).
	held bool
	// gone is the exclusion a re-owe adds, for recoveryKeyReowed only.
	gone adjOutExclusion
	// goneClosed says that gone names a session whose receipt had closed, so
	// the exclusion waits for no close (excludeEnded).
	goneClosed bool
	// passed holds the receipts, still open when the round read them, of ended
	// sessions whose route this decision left out or left in place. settle notes
	// the key on each one.
	passed []uint64
}

// pass records that the decision passed over receipt id while its session's
// end was still being delivered.
func (key *recoveryAdmitKey) pass(id uint64) {
	if id == 0 {
		return // No receipt was recorded, so none will close.
	}
	if slices.Contains(key.passed, id) {
		return
	}
	key.passed = append(key.passed, id)
}

// mark assigns key k to every item staged since the previous mark.
func (admission *recoveryAdmission) mark(k int) {
	for len(admission.itemKeys) < len(admission.items) {
		admission.itemKeys = append(admission.itemKeys, k)
	}
}

// settleGone settles the admission with every key gone: nothing it holds is
// written.
func (admission *recoveryAdmission) settleGone() {
	admission.settled = true
	for k := range admission.keys {
		admission.keys[k].outcome = recoveryKeyGone
	}
}

// admit decides, under the destination's writeMu, which keys of the admission
// are written. Per key the owed record must still be the one the round read,
// belong to this session, and carry the round's epoch; the chosen candidate
// must not have withdrawn the key since the snapshot, and its source must
// still be the live session the round captured. A section whose original
// import admission is superseded (sourcePolicyCurrent) is held back and its
// key re-owed (recoveryKeyPolicyStale), while the key's other sections are
// still written. A candidate the destination already holds and whose source has
// no session is decided with nothing to write; any other held candidate goes to
// the final writer, which compares its bytes. An announcement of the key
// since the snapshot does not stop the decision: settle re-owes it. It reports false
// when the admission belongs to another session, whose table reset dropped
// every key, or when the session is tearing down.
func (admission *recoveryAdmission) admit(session *Session) bool {
	if admission.session != session {
		admission.settleGone()
		return false
	}
	if session.tearingDown.Load() {
		admission.settleGone()
		return false
	}
	table := &admission.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()

	for k := range admission.keys {
		key := &admission.keys[k]
		record := table.owed[key.key]
		if record != key.record {
			key.outcome = recoveryKeyGone
			continue
		}
		if record.session != session {
			// Unreachable while every reset drops the owed set; never left
			// owed, so it cannot start rounds forever.
			table.removeOwed(key.key, record)
			key.outcome = recoveryKeyGone
			continue
		}
		if record.epoch != key.epoch {
			key.outcome = recoveryKeyLeftOwed
			continue
		}
		if key.outcome == recoveryKeyReowed {
			continue
		}
		if key.candidate.source != nil && record.moved(key.candidate) {
			key.outcome = recoveryKeyLeftOwed
			continue
		}
		if !sourcePolicyCurrent(key.candidate.source, key.candidate.policyEpoch) {
			// RFC 8212 Section 3 (sourcePolicyCurrent): the producer skips a
			// stale survivor (queueRecoveryOutcome), so this policy change
			// landed after staging. The candidate is neither written nor
			// held: the section fence below holds its sections back, and
			// settle re-owes the key for a round that elects without it. A
			// policy change keeps the source's session, so it is never an
			// exclusion of that source (reowe).
			key.outcome = recoveryKeyPolicyStale
			continue
		}
		if adjOutHolds(table.routes[key.key], key.candidate) {
			// RFC 4271 Section 9.2: "All newly installed routes and all
			// newly unfeasible routes for which there is no replacement route
			// SHALL be advertised to its peers by means of an UPDATE
			// message." The elected route is not newly installed. An export
			// policy change can still have altered its bytes, so a staged
			// section goes on to the final writer, which compares them
			// (adjOutWrite.holdsRecovered).
			if key.sessionless {
				key.outcome = recoveryKeyHeld
				continue
			}
			key.held = true
		}
		key.outcome = recoveryKeyWrite
	}
	// Fence every source before writing any section: a source whose session
	// ended or restarted re-owes its own key with that source excluded, and
	// touches that key only. A live source is current whatever it accepted
	// since the cut (receiveCutState).
	for j := range admission.items {
		section := &admission.items[j]
		key := &admission.keys[admission.itemKeys[j]]
		if key.outcome != recoveryKeyWrite && key.outcome != recoveryKeyPolicyStale {
			continue
		}
		switch admission.sourceState(section) {
		case receiveCutCurrent:
		case receiveCutEnded:
			// RFC 4724 Section 4.2: a route the electing process retains is
			// sent under a token of its lease, which a purge waits for.
			if !admission.takeToken(section) {
				admission.reowe(j)
				continue
			}
		case receiveCutUnspecified:
			panic("BUG: recovery source fence returned no cut state")
		}
		// RFC 8212 Section 3 (sourcePolicyCurrent): per section, because a
		// PATHS-LIMIT election's key carries no single candidate. Only the
		// stale section is held back: the key's withdrawals are still
		// written, as RFC 4271 Section 9.2 owes them, and the key is
		// re-owed (settle). A withdrawal section has no source and is
		// always current.
		if !sourcePolicyCurrent(section.receivedPeer, section.sourcePolicyEpoch) {
			admission.holdSection(j)
			key.outcome = recoveryKeyPolicyStale
		}
	}
	return true
}

// adjOutHolds reports whether entry is candidate's route: the same owner
// identity and the same received revision. A withdrawal decision (no
// candidate) holds nothing, and neither does a candidate whose original
// import admission is superseded: settling it as held would report stale work
// decided.
// RFC 8212 Section 3 (sourcePolicyCurrent).
func adjOutHolds(entry *adjRIBOutRoute, candidate adjOutPath) bool {
	if candidate.source == nil {
		return false
	}
	if !sourcePolicyCurrent(candidate.source, candidate.policyEpoch) {
		return false
	}
	if entry == nil {
		return false
	}
	if !adjOutSameOwner(entry.owner, candidate) {
		return false
	}
	return entry.owner.message == candidate.message
}

// sourceState is the cut state of a section's source. A source whose session
// generation moved, or which the round never captured, has ended for this
// round. A withdrawal section has no source and is always current.
func (admission *recoveryAdmission) sourceState(section *fwdItem) receiveCutState {
	if !forwardSourceCurrent(section.receivedPeer, section.receivedGeneration) {
		return receiveCutEnded
	}
	if section.receivedPeer == nil {
		return receiveCutCurrent
	}
	receipt, present := admission.sources.receipts[section.receivedPeer]
	if !present {
		return receiveCutEnded
	}
	return receipt.cut.state(section.receivedPeer)
}

// holdSection marks item j held back for a superseded import admission.
func (admission *recoveryAdmission) holdSection(j int) {
	if admission.policyHeld == nil {
		admission.policyHeld = make([]bool, len(admission.items))
	}
	admission.policyHeld[j] = true
}

// writes reports whether item j is admitted for writing: its key is, or its
// key is re-owed for policy and admit did not hold this section back. A
// policy-stale key whose sections admit never marked writes none of them,
// so a stale announcement is never written or counted written.
func (admission *recoveryAdmission) writes(j int) bool {
	outcome := admission.keys[admission.itemKeys[j]].outcome
	if outcome == recoveryKeyWrite {
		return true
	}
	if outcome != recoveryKeyPolicyStale {
		return false
	}
	return j < len(admission.policyHeld) && !admission.policyHeld[j]
}

// reowe re-owes item j's key with the item's source excluded. A key whose
// candidate has no source is a withdrawal and has no source to exclude. A key
// whose revision the destination holds is decided as held and noted on the
// session's receipt, whose close decides it again. Once that receipt closed,
// settle excludes nobody and leaves the key owed instead.
func (admission *recoveryAdmission) reowe(j int) {
	key := &admission.keys[admission.itemKeys[j]]
	if admission.items[j].receivedPeer == nil {
		return
	}
	if key.held {
		key.outcome = recoveryKeyHeld
		key.pass(admission.items[j].sourceReceipt)
		return
	}
	key.outcome = recoveryKeyReowed
	key.gone = adjOutExclusion{source: admission.items[j].receivedPeer.sourceOwner,
		generation: admission.items[j].receivedGeneration, receipt: admission.items[j].sourceReceipt}
}

// notePassed notes a decided key on every receipt the decision passed over. It
// reports false when one of them closed since the round read it: the close
// found no note, so the key MUST stay owed. MUST be called with the
// destination's table mutex held, in the section that removes the record.
func (admission *recoveryAdmission) notePassed(key *recoveryAdmitKey, record *adjOutOwed) bool {
	for _, id := range key.passed {
		if !sourceReceipts.note(id, admission.peer, key.key, record) {
			return false
		}
	}
	return true
}

// excludes reports whether settle writes key.gone. The exclusion of a session
// whose end is still being delivered lasts until its receipt closes, so the
// test of the receipt, the note and the exclusion are one step. Once the
// receipt closed nobody is excluded, and the next round judges the source by
// its closed receipt. MUST be called with the destination's table mutex held.
func (admission *recoveryAdmission) excludes(key *recoveryAdmitKey, record *adjOutOwed) bool {
	if key.gone.receipt == 0 {
		return true
	}
	if key.goneClosed {
		return true
	}
	return sourceReceipts.note(key.gone.receipt, admission.peer, key.key, record)
}

// excludeEnded re-owes a limited election's key without an ended session whose
// route cannot be sent. The answer names at most as many routes as the limit,
// so the next best route can be missing from it, and the RIB is asked again.
// It reports false when the record already excluded that session: the caller
// then passes over the route and excludes nothing, so the rounds end.
func (admission *recoveryAdmission) excludeEnded(key *recoveryAdmitKey, survivor *ribevents.RecoveryRoute) bool {
	table := &admission.peer.adjOut
	table.mu.Lock()
	exclusion, excluded := key.record.exclusionOf(survivor.SourceOwner)
	table.mu.Unlock()
	if excluded && exclusion.receipt >= survivor.SourceReceipt {
		return false
	}
	generation := admission.sources.issued
	if source := sourceReceipts.recoverySource(survivor.SourceReceipt, survivor.SourceOwner); source.ok {
		generation = source.generation
	}
	key.outcome, key.goneClosed = recoveryKeyReowed, true
	key.gone = adjOutExclusion{source: survivor.SourceOwner, generation: generation, receipt: survivor.SourceReceipt}
	return true
}

// settle applies every key's outcome once the admission's writes are flushed,
// under the destination's writeMu, so the record is removed in the same
// section that wrote its decision. A record whose epoch moved after admit (a
// departure merged) stays owed for the next round. A decided record that an
// announcement reached since the snapshot is RE-OWED BY A MOVER: the
// decision stands, as the RIB's best as drained, and the record stays owed
// with its epoch moved, so the next round elects with the newer route. The
// admission's own write notes no announcement, so no round re-triggers
// itself. A decision that passed over a source whose end is still being
// delivered is noted on that source's receipt in the same section
// (notePassed, excludes), and the close of the receipt owes the key again.
func (admission *recoveryAdmission) settle() {
	admission.settled = true
	table := &admission.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()

	reowed := false
	for k := range admission.keys {
		key := &admission.keys[k]
		record := table.owed[key.key]
		if record != key.record {
			continue
		}
		switch key.outcome {
		case recoveryKeyWrite, recoveryKeyHeld:
			if record.epoch != key.epoch {
				continue
			}
			if record.announced {
				record.epoch++
				reowed = true
				continue
			}
			if !admission.notePassed(key, record) {
				record.epoch++
				reowed = true
				continue
			}
			table.removeOwed(key.key, record)
		case recoveryKeyReowed:
			if admission.excludes(key, record) {
				record.exclude(key.gone)
			}
			reowed = true
		case recoveryKeyPolicyStale:
			// RFC 4271 Section 9.2: a departed or withdrawn route is
			// still owed its replacement or withdrawal. The epoch moves so
			// no older round decides it, and the next round elects without
			// the stale survivor. No source is excluded: its session stands.
			if record.epoch != key.epoch {
				continue
			}
			record.epoch++
			reowed = true
		case recoveryKeyGone, recoveryKeyLeftOwed:
		case recoveryKeyUnspecified:
			panic("BUG: recovery key settled without an admission outcome")
		}
	}
	if reowed {
		admission.session.wakeRecovery()
	}
}

type recoverySourceReceipt struct {
	generation uint64
	cut        receivePublicationCut
}

// recoverySourceSnapshot is one recovery round's view of its sources: a
// receipt per Peer, and issued, the newest forward generation issued when the
// receipts were read. recoverySources is its only producer, and
// newRecoveryAdmission its only holder.
type recoverySourceSnapshot struct {
	receipts map[*Peer]recoverySourceReceipt
	issued   uint64
}

// recoverySources binds selected bytes to the sessions present before lookup.
// The cold map is bounded by configured peers and covers both lookup transports.
// It holds the peers of every network instance: a survivor whose Peer it lacks
// is judged to have no session, and its route is withdrawn instead of sent.
// The clock and every Peer's generation are read in one forwardGenerationCut,
// so no advance straddles the snapshot: every session the receipts name is at
// or below issued, and every session not named, started after the snapshot by
// any Peer of an address, is above it (recoveryAdmission.sources).
func (a *reactorAPIAdapter) recoverySources() recoverySourceSnapshot {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	snapshot := recoverySourceSnapshot{receipts: make(map[*Peer]recoverySourceReceipt, len(a.r.peers))}
	forwardGenerationCut.Lock()
	snapshot.issued = forwardGenerationClock.Load()
	a.r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		snapshot.receipts[peer] = recoverySourceReceipt{generation: peer.forwardGeneration.Load(),
			cut: peer.receiveCut()}
	})
	forwardGenerationCut.Unlock()
	return snapshot
}

// drainRecoverySources closes the gap between a fast-path wire decision and
// publication of its received event. Only afterward may the process-level
// applied-event barrier make a cold RIB lookup causally current. It returns
// the sources whose publication failed: the delivery worker tore each one
// down (failReceivePublication), and the RIB still holds routes it will never
// see withdrawn, so every key of the round excludes it. A failed source is
// never a reason to retire the destination.
func drainRecoverySources(ctx context.Context, sources map[*Peer]recoverySourceReceipt) ([]uint64, error) {
	var stopped []uint64
	for peer, source := range sources {
		err := source.cut.wait(ctx)
		if errors.Is(err, errReceivePublicationFailed) {
			stopped = append(stopped, peer.sourceOwner)
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	return stopped, nil
}

// departureJoinLimit bounds how long a departure command waits for the decisions
// of the destinations that can take them. It is well below
// rpc.CancellableRequestTimeout, so the plugin gets an answer and not a deadline.
const departureJoinLimit = 5 * time.Second

// departureOwed is what one departure command owes one destination.
type departureOwed struct {
	destination *Peer
	records     []*adjOutOwed
}

// decided waits until every record is decided. It answers false when ctx ends
// first, and at once when a record is open while the destination holds its live
// forwards (Peer.forwardOrderHold) or did not keep up with an earlier command
// (adjRIBOut.departureLate): the decision is written behind that hold or that
// backlog, which can last for minutes.
func (owed *departureOwed) decided(ctx context.Context) bool {
	for _, record := range owed.records {
		select {
		case <-record.done:
			continue
		default: // Still owed.
		}
		if owed.destination.forwardOrderHold(false) {
			return false
		}
		if owed.destination.adjOut.departureLate.Load() {
			return false
		}
		select {
		case <-record.done:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// departureJoinTime is departureJoinLimit, or half of the time that ctx has left
// when that is less, so the answer reaches the plugin before its deadline.
func departureJoinTime(ctx context.Context) time.Duration {
	deadline, bounded := ctx.Deadline()
	if !bounded {
		return departureJoinLimit
	}
	return min(departureJoinLimit, time.Until(deadline)/2)
}

// joinDeparture waits for the decisions of owed, for departureJoinTime in all, and
// returns the addresses of the destinations that still owe one. It returns an
// error only when ctx itself is over.
func joinDeparture(ctx context.Context, owed []departureOwed) ([]string, error) {
	join, cancel := context.WithTimeout(ctx, departureJoinTime(ctx))
	defer cancel()
	var undecided []string
	for i := range owed {
		if owed[i].decided(join) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		owed[i].destination.adjOut.departureLate.Store(true)
		undecided = append(undecided, owed[i].destination.addrString)
	}
	return undecided, nil
}

// recoverNLRIBatch owes a departed source's keys to every selected
// destination's recovery worker, then waits a short time for the decisions
// (joinDeparture).
// RFC 4271 Section 6: "The local system recalculates its best routes for the
// destinations of the routes marked as invalid." The election is the RIB's,
// run by the destination's worker; this command only owes and waits. The end of
// the wait stops only the waiter: the keys stay owed and the worker still decides
// them. So a destination that is behind its replay fence, or that reads slowly, is
// answered with route.ErrWithdrawStillOwed, which is a warning: the plugin has
// nothing to send again, and goes on with its next command and its next client.
// oweDeparture takes the table mutex, which a write that blocks in the
// destination's socket can hold for up to the session's write deadline.
func (a *reactorAPIAdapter) recoverNLRIBatch(ctx context.Context, batch *bgptypes.NLRIBatch, destinations []*Peer, _ plugin.Sender) error {
	if len(batch.NLRIs) == 0 {
		return nil
	}
	var owed []departureOwed
	var ownerless error
	for _, destination := range destinations {
		if destination.State() != PeerStateEstablished {
			continue
		}
		nc := destination.negotiated.Load()
		if nc == nil {
			continue
		}
		if !nc.Has(batch.Family) {
			continue
		}
		session := destination.currentSession()
		if session == nil {
			continue
		}
		if !session.recoveryOwed() {
			// No process can run the election, so the destination cannot be
			// told which route replaces the departed one. AutomaticStop uses
			// the existing safe NOTIFICATION/close path; obsolete output MUST
			// disappear from the remote rather than be retained as stale.
			ownerless = errors.New("source-DOWN recovery requires the BGP RIB command owner")
			_ = session.teardownAutomatic(message.NotifyCeaseOutOfResources, "")
			continue
		}
		keys, err := oweDeparture(destination, session, batch)
		if err != nil {
			return err
		}
		if len(keys) != 0 {
			owed = append(owed, departureOwed{destination: destination, records: keys})
			session.wakeRecovery()
		}
	}
	undecided, err := joinDeparture(ctx, owed)
	if err != nil {
		return err
	}
	if ownerless != nil {
		return ownerless
	}
	if len(undecided) != 0 {
		return fmt.Errorf("%w: %s, peers %s", route.ErrWithdrawStillOwed, batch.Family, textbuf.Join(undecided, ", "))
	}
	return nil
}

// oweDeparture owes, at one destination, each key of the batch whose adj-out
// entry the departed source owns through the departed session
// (batch.RecoveryGeneration) or an older one, no longer current. Where
// another source owns the key, where a newer session of the source owns it,
// live or ended, or where no entry exists, nothing is owed: an old DOWN never
// overwrites a newer route. Each owe merges into an existing record and adds
// the departed source to its excluded set. At an ADD-PATH destination the key
// is owed per prefix (identifier zero), and the admission's writer tests each
// identifier's owner.
func oweDeparture(destination *Peer, session *Session, batch *bgptypes.NLRIBatch) ([]*adjOutOwed, error) {
	addPath := destination.addPathFor(batch.Family)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	table := &destination.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()

	if table.session != session {
		return nil, nil
	}
	if batch.RecoveryGeneration == 0 || batch.RecoverySourceOwner == 0 {
		return nil, fmt.Errorf("departure of %s names no session generation", batch.RecoverySource)
	}
	departed := adjOutExclusion{source: batch.RecoverySourceOwner,
		generation: batch.RecoveryGeneration, departed: batch.RecoveryGeneration}
	var owed []*adjOutOwed
	for _, route := range batch.NLRIs {
		raw := make([]byte, nlri.LenWithContext(route, false))
		nlri.WriteNLRI(route, raw, 0, false)
		key := adjOutKey{addPath: addPath}
		if err := fwdPathKeyFor(&key.path, batch.Family, 0, raw, false, scratch[:]); err != nil {
			return nil, err
		}
		// An ADD-PATH destination's identifiers are the RIB's to name; the
		// writer refuses each one a current session owns.
		// RFC 4724 Section 4.2
		if !addPath && !departedOwner(table.routes[key], departed) {
			continue
		}
		raw, err := departureOweFraming(batch.Family, raw)
		if err != nil {
			return nil, err
		}
		record := table.owe(key, session, batch.Family, raw)
		record.exclude(departed)
		// Initialize record.done lazily under table.mu; joinDeparture waits
		// on it after table.mu is released.
		_ = record.doneCh()
		owed = append(owed, record)
	}
	return owed, nil
}

// departureOweFraming rewrites, in place, one departure NLRI into the framing
// every owed record holds: the native announcement with a one-label stack
// (oweAnnouncementFraming). A departure names its routes as the source
// announced them, and a labeled route can carry a stack of several labels.
// The withdrawal written from the record reads its label field as the one
// Compatibility field, so a deeper stack left in the record put its lower
// labels where the receiver reads the RD and prefix: the write keyed a route
// the destination never held and withdrew nothing, and the destination kept
// the departed route. raw is the caller's own copy. A family whose
// announcement and withdrawal share their framing is returned unchanged.
// RFC 8277 Section 2.4: "Upon transmission, the Compatibility field SHOULD be
// set to 0x800000."
//
//	announced: [Length:1][Label 1:3]...[Label n, S set:3][RD:8, SAFI 128 only][Prefix]
//	owed:      [Length:1][Label, S set:3][RD:8, SAFI 128 only][Prefix]
func departureOweFraming(fam family.Family, raw []byte) ([]byte, error) {
	write := nlrisplit.GetWithdrawalWriter(fam)
	if write == nil {
		return raw, nil
	}
	n, err := write(raw, raw, false, false)
	if err != nil {
		return nil, err
	}
	raw = raw[:n]
	oweAnnouncementFraming(fam, raw)
	return raw, nil
}

// departedOwner reports whether entry is owned by the departure's source
// through the departed session or an older one, where that session is no
// longer current or a targeted down revoked its binding on a session that
// stays up. A path a newer session wrote is not the departure's to owe: a
// departure queued behind a reconnect would otherwise owe the new session's
// route after that session ended too, which graceful restart retains. The
// generation and the epoch are read under the table mutex every write takes,
// so the test is exact.
// RFC 4724 Section 4.2: "it MUST retain the routes received from the peer
// for all the address families that were previously received in the
// Graceful Restart Capability and MUST mark them as stale routing
// information."
func departedOwner(entry *adjRIBOutRoute, departure adjOutExclusion) bool {
	if entry == nil {
		return false
	}
	if entry.owner.source == nil {
		return false
	}
	if entry.owner.source.sourceOwner != departure.source {
		return false
	}
	if entry.owner.generation > departure.departed {
		return false
	}
	// A departure is a session fact: a path whose import admission is
	// superseded on a live session is not departed, and excluding its source
	// would hide that source's re-admitted routes from the election.
	return !adjOutOwnerSessionCurrent(entry.owner)
}

// adjOutOwnerSessionCurrent reports whether owner's source session is the one
// that wrote it (forwardSourceCurrent) and no targeted down revoked the
// source's binding since (Peer.forwardRevocation). It ignores import policy
// (sourcePolicyCurrent), which a policy change moves while keeping the
// session: every caller classifies a session fact, a departure or
// graceful-restart retention. An originated path has no source and is always
// current.
func adjOutOwnerSessionCurrent(owner adjOutPath) bool {
	if !forwardSourceCurrent(owner.source, owner.generation) {
		return false
	}
	if owner.source == nil {
		return true
	}
	return owner.source.forwardRevocation.Load() == owner.revocation
}

// lookupRecovery asks the RIB for one outcome per requested key, in process or
// over IPC. A key with no outcome is a lookup failure, never "no survivor".
func (a *reactorAPIAdapter) lookupRecovery(ctx context.Context, request *ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
	var outcomes []ribevents.RecoveryOutcome
	var err error
	if owner := ribevents.RecoveryProvider(); owner != nil {
		// RFC 4271 Section 6: use the existing selection producer in-process.
		outcomes, err = owner.Lookup(*request)
	} else {
		if a.r.api == nil {
			return nil, errServerNotReady
		}
		// Six heads: four fields and the optional limit pair, then the keys.
		args := ribevents.AppendRecoveryArgs(make([]string, 0, 6+len(request.Keys)), request)
		// bgp-rib answers from the store of the command's instance, not of the
		// network-instance argument, so the context names it too.
		commandContext := &plugindispatch.CommandContext{Server: a.r.api, RequestContext: ctx, Instance: request.NetworkInstance}
		var response *plugin.Response
		response, err = a.r.api.Dispatcher().ForwardToPlugin(commandContext, "request bgp rib recovery", args, "*")
		if err == nil {
			switch {
			case response == nil:
				err = fmt.Errorf("source-DOWN recovery returned no RIB answer")
			case response.Error != "":
				err = errors.New(response.Error)
			default:
				data, ok := response.Data.(plugin.RawJSON)
				if ok {
					err = json.Unmarshal([]byte(data), &outcomes)
				} else {
					err = fmt.Errorf("source-DOWN recovery returned an invalid RIB document")
				}
			}
		}
	}
	if err == nil {
		// A key with no outcome is a lookup failure, never "no survivor".
		err = ribevents.CheckRecoveryAnswer(request, outcomes)
	}
	if err != nil {
		return nil, err
	}
	return outcomes, nil
}

// admitRecovery stages one outcome per owed key on the destination's forward
// worker as one admission, and waits for it. Outcomes are in key order.
// When safe is true (either pre-dispatch stall or after <-admission.done closed
// with admission.err == nil), exclusive ownership of the staging slices
// (reclaimItems, reclaimItemKeys) and admission.keys returned to the caller,
// which may clear and reuse them for the next chunk. When safe is false (early
// context cancellation, stopped pool, or fatal write error), the caller MUST
// NOT touch or reuse those slices.
// RFC 4271 Section 6: "Before the invalid routes are deleted from the system,
// it advertises, to its peers, either withdraws for the routes marked as
// invalid, or the new best routes before the invalid routes are deleted from
// the system." Selection is the RIB's; export runs on the ordinary rail.
func (a *reactorAPIAdapter) admitRecovery(admission *recoveryAdmission, outcomes []ribevents.RecoveryOutcome, fam family.Family, sender plugin.Sender) ([]fwdItem, []int, bool, error) {
	// On every pre-dispatch exit this producer MUST release staged references.
	// After dispatch, releaseItem owns them and the single completion instead.
	dispatched := false
	defer func() {
		if !dispatched {
			a.r.fwdPool.releaseRecoveryItems(admission)
		}
	}()
	partial := false
	for k := range outcomes {
		err := a.queueRecoveryOutcome(&outcomes[k], k, fam, admission, sender)
		if errors.Is(err, errRelayBufferPool) {
			// Each staged survivor holds a read buffer until its write
			// completes, so a pool shared with every session's reads can run
			// dry inside one chunk. A buffer shortage is transient: the keys
			// not staged stay owed for a later round, and only the decided
			// ones leave.
			a.releaseRecoveryTail(admission)
			admission.keys = admission.keys[:k]
			partial = true
			break
		}
		if err != nil {
			return nil, nil, false, err
		}
		admission.mark(k)
	}
	if len(admission.keys) == 0 {
		// Never dispatched: defer releases any staged items before returning,
		// and exclusive ownership stays on the recovery worker.
		return admission.items, admission.itemKeys, true, errRecoveryBufferStalled
	}
	// Save the final staging slices before dispatch because releaseRecoveryItems
	// sets admission.items = nil on the forward worker before closing done.
	stagedItems := admission.items
	stagedItemKeys := admission.itemKeys
	// One queue entry decides every key under one writeMu hold, so a key
	// with nothing to write is settled in the same section as its siblings.
	dispatched = true
	if !a.r.fwdPool.dispatchOverflow(fwdKeyForSettings(admission.peer.Settings()),
		&fwdItem{peer: admission.peer, recovery: admission}) {
		return nil, nil, false, errForwardPoolStopped
	}
	select {
	case <-admission.done:
	case <-admission.ctx.Done():
		// Forward worker may still own admission's slices; never reclaim.
		return nil, nil, false, admission.ctx.Err()
	}
	if admission.err != nil {
		return nil, nil, false, admission.err
	}
	if partial {
		return stagedItems, stagedItemKeys, true, errRecoveryBufferPartial
	}
	return stagedItems, stagedItemKeys, true, nil
}

// releaseRecoveryTail releases the items staged for a key that was not
// marked: a key whose staging failed part way, such as a PATHS-LIMIT election
// whose second survivor found no buffer, is decided by a later round.
func (a *reactorAPIAdapter) releaseRecoveryTail(admission *recoveryAdmission) {
	a.releaseRecoveryItemsFrom(admission, len(admission.itemKeys))
}

// releaseRecoveryItemsFrom releases every item staged at or after start, which
// MUST NOT be below the marked items.
func (a *reactorAPIAdapter) releaseRecoveryItemsFrom(admission *recoveryAdmission, start int) {
	for i := start; i < len(admission.items); i++ {
		if done := admission.items[i].done; done != nil {
			done()
		}
		a.r.fwdPool.releaseItem(&admission.items[i])
	}
	clear(admission.items[start:])
	admission.items = admission.items[:start]
}

// queueRecoveryOutcome stages key k's decision. WITHDRAW withdraws the
// record's advertisement, or at an ADD-PATH destination each identifier the
// RIB names; SURVIVORS writes the first candidate, in election order, whose
// original import admission is current (sourcePolicyCurrent) and that the
// destination's export policy permits, and the withdrawal when none is. A
// survivor of an ended session is sent when the electing process retains it,
// and passed over when it does not. While that session's end is still being
// delivered nobody knows which, so the survivor is written nowhere: the key is
// re-owed with that source excluded, the next round elects over the survivors
// without it, and the admission's other keys are still decided.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
func (a *reactorAPIAdapter) queueRecoveryOutcome(outcome *ribevents.RecoveryOutcome, k int, fam family.Family, admission *recoveryAdmission, sender plugin.Sender) error {
	key := &admission.keys[k]
	admission.nlri = key.record.nlri // Immutable once the record exists.
	if key.key.addPath && admission.pathsLimit != 0 {
		// draft-abraitis-idr-addpath-paths-limit Section 3
		return a.queuePathsLimitElection(outcome, key, fam, admission, sender)
	}
	if outcome.Withdraw {
		sent := [][]byte{admission.nlri}
		if key.key.addPath {
			sent = outcome.Sent
		}
		for _, raw := range sent {
			if err := queueRecoveryWithdrawal(admission.peer, raw, fam, admission, false); err != nil {
				return err
			}
		}
		return nil
	}
	// Bounded by the RIB's candidates for one key.
	for i := range outcome.Survivors {
		survivor := &outcome.Survivors[i]
		if a.recoverySurvivorPolicyStale(survivor) {
			// RFC 8212 Section 3 (sourcePolicyCurrent): a survivor admitted
			// under a superseded import policy is not eligible, as an export
			// refusal is not sendable: the next candidate in election order
			// is tried, and with none the departed route is withdrawn below.
			continue
		}
		stored := rpc.StoredRoute{SourcePeer: survivor.Source.String(), Family: fam.String(),
			NLRIHex: hex.EncodeToString(survivor.NLRI), AttrHex: hex.EncodeToString(survivor.Attributes),
			NextHopHex: hex.EncodeToString(survivor.NextHop), MsgID: survivor.MessageID,
			SourcePolicyEpoch: survivor.SourcePolicyEpoch,
			NLRIFraming:       rpc.NLRIFramingSourceWire}
		first := len(admission.items)
		err := a.queueRecovery(admission.peer, &stored, survivor, admission, admission.sources.receipts, sender)
		if errors.Is(err, errAllDestinationsSuppressed) {
			// The forward rail refused the candidate outright (AC-25), as
			// reflection refuses a non-client route to a non-client. RFC 4456
			// Section 6: "A route from a Non-Client IBGP peer: Reflect to all
			// the Clients." The next candidate in election order is tried.
			continue
		}
		if errors.Is(err, errRecoverySourcePassed) {
			continue
		}
		if errors.Is(err, errRelayNoSource) {
			admission.unsendableSurvivor(key, survivor)
			return nil
		}
		if errors.Is(err, errForwardNoSource) {
			admission.unsendableSurvivor(key, survivor)
			return nil
		}
		if err != nil {
			if !errors.Is(err, errForwardWithdrawn) {
				return err
			}
		}
		if !recoveryStagedAnnouncement(admission.items[first:]) {
			// The destination may not receive this candidate (an export
			// policy, a well-known community, a next-hop refusal, an UPDATE that
			// cannot be sent as it is, errForwardWithdrawn): the rail
			// staged only its synthesized withdrawal, which is no
			// replacement. RFC 7947 Section 2.1: "The route server SHOULD
			// forward UPDATE messages from its Loc-RIB or Loc-RIBs to its
			// clients as determined by local policy." The next candidate in
			// election order is tried (AC-5).
			a.releaseRecoveryTail(admission)
			continue
		}
		n := len(admission.items)
		// The candidate keeps the survivor's ORIGINAL import admission, which
		// admit and adjOutHolds compare (sourcePolicyCurrent).
		key.candidate = adjOutPath{source: admission.items[n-1].receivedPeer,
			received: survivor.PathID, addPath: survivor.AddPath, message: survivor.MessageID,
			policyEpoch: admission.items[n-1].sourcePolicyEpoch}
		return nil
	}
	// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
	// particular Adj-RIB-Out, the previously advertised route in that
	// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE
	// message (see 9.2)." Here no candidate may be sent.
	return queueRecoveryWithdrawal(admission.peer, admission.nlri, fam, admission, false)
}

// unsendableSurvivor decides key k when its elected survivor's session ended
// and that end is still being delivered, so nobody knows yet whether the route
// is retained (electionSourceOpen). Where the destination already holds that
// source's path, the key is held (admit, adjOutHolds) and nothing is written.
// The key is noted on the session's receipt, and the election after its close
// keeps the path or replaces it (settle). Otherwise the key is re-owed with the
// source excluded until that close, over every
// session the round's source snapshot knew, so the next round elects without
// it. The bound is the newest generation issued when that snapshot was taken
// (recoverySourceSnapshot.issued), never the clock at this decision and never
// "every session": the survivor was judged sessionless against the snapshot, and a
// session the source started after it, even during the RIB lookup, is newer,
// so its announcement lifts the exclusion (adjOutOwed.announcerLifts) even
// after that session ends under graceful restart before the next round.
// RFC 4724 Section 4.2: "The router MUST NOT differentiate between stale and
// other routing information during forwarding."
func (admission *recoveryAdmission) unsendableSurvivor(key *recoveryAdmitKey, survivor *ribevents.RecoveryRoute) {
	if held, holds := admission.heldSurvivor(key.key, survivor); holds {
		key.candidate, key.sessionless = held, true
		key.pass(survivor.SourceReceipt)
		return
	}
	key.outcome = recoveryKeyReowed
	key.gone = adjOutExclusion{source: survivor.SourceOwner, generation: admission.sources.issued,
		receipt: survivor.SourceReceipt}
}

// heldSurvivor returns the destination's path for key when it is survivor's
// path, whatever its revision: the same source and received path identity
// (adjOutSameOwner). An ADD-PATH key is owed per prefix and names no
// identifier, so it answers false there.
func (admission *recoveryAdmission) heldSurvivor(key adjOutKey, survivor *ribevents.RecoveryRoute) (adjOutPath, bool) {
	if key.addPath {
		return adjOutPath{}, false
	}
	table := &admission.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	entry := table.routes[key]
	if entry == nil {
		return adjOutPath{}, false
	}
	owner := entry.owner
	if owner.source == nil {
		return adjOutPath{}, false
	}
	if owner.source.sourceOwner != survivor.SourceOwner {
		return adjOutPath{}, false
	}
	if owner.received != survivor.PathID {
		return adjOutPath{}, false
	}
	if owner.addPath != survivor.AddPath {
		return adjOutPath{}, false
	}
	// RFC 8212 Section 3 (sourcePolicyCurrent): a path admitted under a
	// superseded import policy is not retained; holding it would leave the
	// key owed forever, since admit refuses to decide a stale candidate.
	if !sourcePolicyCurrent(owner.source, owner.policyEpoch) {
		return adjOutPath{}, false
	}
	return owner, true
}

// recoverySurvivorPolicyStale reports whether survivor was admitted under an
// import policy its source has since superseded (sourcePolicyCurrent). A
// source the reactor does not know is not judged here: queueRecovery answers
// it as having no session (errRelayNoSource).
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func (a *reactorAPIAdapter) recoverySurvivorPolicyStale(survivor *ribevents.RecoveryRoute) bool {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	stale := false // queueRecovery refuses an absent original owner.
	// An owner id names one Peer across every network instance.
	a.r.forEachPeerLocked(func(_ peerKey, source *Peer) {
		if source.sourceOwner == survivor.SourceOwner {
			stale = !sourcePolicyCurrent(source, survivor.SourcePolicyEpoch)
		}
	})
	return stale
}

// recoveryStagedAnnouncement reports whether a candidate's staged sections
// carry its announcement. The forward rail stages a policy-denied candidate as
// a synthesized withdrawal, whose provenance says so, and a permitted one as
// the candidate's own announcement; both carry adjOutRecovery authority.
func recoveryStagedAnnouncement(items []fwdItem) bool {
	for i := range items {
		if items[i].provenance == nil {
			return true
		}
		if !items[i].provenance.synthesizedWithdrawal {
			return true
		}
	}
	return false
}

// queueRecovery admits a replacement on its surviving source's ordinary rail.
// A replacement the destination's export policy denies is staged as its
// synthesized withdrawal, or not at all (errAllDestinationsSuppressed); the
// caller then tries the next candidate.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
// Queue order retains earlier forwards before this replacement or withdrawal.
// A replacement whose session ended is judged and encoded with the facts of
// that session, which its receipt keeps, never with those of the source's next
// one. errRelayNoSource says that its end is still being delivered, and
// errRecoverySourcePassed that it cannot be sent.
// RFC 4724 Section 4.2: "The router MUST NOT differentiate between stale and
// other routing information during forwarding."
func (a *reactorAPIAdapter) queueRecovery(destination *Peer, route *rpc.StoredRoute, survivor *ribevents.RecoveryRoute, admission *recoveryAdmission, sources map[*Peer]recoverySourceReceipt, sender plugin.Sender) error {
	source := sourceReceipts.recoverySource(survivor.SourceReceipt, survivor.SourceOwner)
	retained := false
	if !recoverySourceLive(&source, sources) {
		switch admission.endedSource(survivor) {
		case electionSourceOpen:
			return errRelayNoSource
		case electionSourcePassed:
			return errRecoverySourcePassed
		case electionSourceRetained:
			retained = true
		case electionSourceUnspecified:
			panic("BUG: ended recovery source was not judged")
		}
	}
	if survivor.StaleLevel != 0 {
		// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any
		// neighbor from which the Long-Lived Graceful Restart Capability has not
		// been received."
		// The rebuilt bytes hold no level bgp-rib gave the route, so the export
		// chain reads it here. The shared relayRebuiltMeta is never written.
		// It is set before the build, which publishes the update in the
		// recent-update cache: a cache reader may observe it at once.
		source.metadata = map[string]any{filterapi.MetaKeyRebuilt: true, metaStaleKey: survivor.StaleLevel}
	}
	var spans []relayAttrSpan
	update, id, _, err := a.buildRelayUpdate([]rpc.StoredRoute{*route}, &source, &spans)
	if err != nil {
		return err
	}
	defer a.r.recentUpdates.Release(id)
	source.info.sender, source.info.recovery = sender, admission
	source.info.retainedElection = retained
	first := len(admission.items)
	err = a.forwardUpdateCore(update, id, []*Peer{destination}, source.info)
	if retained {
		for i := range admission.items[first:] {
			admission.items[first+i].retainedSource = true
		}
	}
	return err
}

// recoverySourceLive reports whether source is the live session the round's
// snapshot captured, and still is.
func recoverySourceLive(source *relaySource, sources map[*Peer]recoverySourceReceipt) bool {
	if !source.ok {
		return false
	}
	receipt, present := sources[source.info.peer]
	if !present {
		return false
	}
	if receipt.generation != source.generation {
		return false
	}
	if !forwardSourceCurrent(source.info.peer, source.generation) {
		return false
	}
	switch receipt.cut.state(source.info.peer) {
	case receiveCutCurrent:
		return true
	case receiveCutEnded:
		return false
	case receiveCutUnspecified:
	}
	panic("BUG: recovery source receipt returned no cut state")
}

// queueRecoveryWithdrawal stages one destination-framed withdrawal NLRI
// (including any advertised four-octet ADD-PATH Path Identifier) directly on
// the admission without checking out a read buffer or entering recentUpdates.
// recoveryBucketMerge packs adjacent matching withdrawals into wire UPDATE
// bodies after admit. The caller MUST pass an immutable slice (such as
// adjOutOwed.nlri, outcome.Sent, or a fresh buffer). The admission's per-key
// fence captures its obsolete owner. demotion marks a PATHS-LIMIT election's
// withdrawal of a current path.
// RFC 7911 Section 3: "The combination of the address prefix and the Path
// Identifier can be used to identify a route advertised by a BGP speaker.".
func queueRecoveryWithdrawal(destination *Peer, rawNLRI []byte, fam family.Family, admission *recoveryAdmission, demotion bool) error {
	if len(rawNLRI) == 0 {
		return errRelayHex
	}
	if recoveryWithdrawBodyLen(fam, len(rawNLRI)) > maxUpdateBody {
		return errRelayTooLarge
	}
	admission.items = append(admission.items, fwdItem{
		peer:                 destination,
		session:              admission.session,
		authority:            adjOutRecovery,
		pathsLimitDemotion:   demotion,
		recoveryWithdrawFam:  fam,
		recoveryWithdrawNLRI: rawNLRI,
	})
	return nil
}
