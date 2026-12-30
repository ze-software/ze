// Design: docs/architecture/update-building.md -- owed keys and the recovery worker
// Related: session_ownership.go -- the writer that owes a key instead of withdrawing it
// Related: relay_recovery.go -- the lookup transports and the admission item
// Related: adj_rib_out.go -- the owed set beside the destination's routes
package reactor

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
)

// recoveryLookupKeysMax bounds one RIB lookup, so a burst of owed keys costs
// several bounded lookups rather than one unbounded document.
const recoveryLookupKeysMax = 500

// recoveryCommandName is the RIB's recovery command. Its registration is the
// one answer to "is a recovery owner registered".
const recoveryCommandName = "request bgp rib recovery"

var errRecoveryOwnerGone = errors.New("source-DOWN recovery owner left while keys were owed")

// recoveryStallMax bounds the consecutive rounds that decide nothing because
// the read buffer pool is exhausted. The wait between them doubles from
// recoveryStallWaitMin to recoveryStallWaitMax, so the worker gives the pool
// about 25 seconds, plus the rounds' own time, before it retires the
// destination: a key left owed longer would leave the client holding a route
// its source withdrew.
const (
	recoveryStallMax     = 32
	recoveryStallWaitMin = 10 * time.Millisecond
	recoveryStallWaitMax = time.Second
)

// recoveryWorker decides the keys one destination session owes: one
// long-lived goroutine per destination session, never one per event.
//
// Lifecycle: Session.startRecovery creates it and starts run, before the
// session publishes Established. stop is idempotent, never waits, and is safe
// from any goroutine, the worker's own included. join MUST be called after
// stop, from a goroutine that holds neither writeMu nor the forward worker,
// and waits for run to return. Safe for concurrent use.
type recoveryWorker struct {
	adapter *reactorAPIAdapter
	peer    *Peer
	session *Session
	ctx     context.Context
	cancel  context.CancelFunc
	// wake has one slot: the owed set is the queue, so a skipped send loses
	// nothing.
	wake          chan struct{}
	done          chan struct{}
	ownerLog      sync.Once
	unattachedLog sync.Once

	// Reusable per-chunk buffers owned exclusively by run() while draining a
	// burst of owed keys, released by releaseIdleBuffers() before parking on
	// wake. Slices passed into recoveryAdmission (admitKeysBuf, itemsBuf,
	// itemKeysBuf) are detached from the worker before dispatch and reclaimed
	// only after admitRecovery confirms exclusive ownership returned.
	snapshotBuf  []recoveryOwedKey
	reqKeysBuf   []ribevents.RecoveryKey
	admitKeysBuf []recoveryAdmitKey
	itemsBuf     []fwdItem
	itemKeysBuf  []int
}

// recoveryOwedKey is one key of a round's snapshot: the record it read, and
// the record's epoch and excluded sources as they stood.
type recoveryOwedKey struct {
	key      adjOutKey
	record   *adjOutOwed
	epoch    uint64
	excluded []uint64
}

// startRecovery MUST be called once per session, before the session publishes
// Established, so a key owed by the first write already has its worker. A
// session sealed before the worker existed stops it at once.
func (s *Session) startRecovery(peer *Peer) {
	if peer.reactor == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	worker := &recoveryWorker{adapter: &reactorAPIAdapter{r: peer.reactor}, peer: peer, session: s,
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{})}
	s.recovery.Store(worker)
	go worker.run()
	if s.tearingDown.Load() {
		worker.stop()
	}
}

// stopRecovery is the stop half of the worker's lifecycle. It never waits,
// so every teardown path may call it, under writeMu included.
func (s *Session) stopRecovery() {
	if worker := s.recovery.Load(); worker != nil {
		worker.stop()
	}
}

// joinRecovery stops the worker, then waits for it. It MUST NOT be called
// under writeMu or from the destination's forward worker, which an admission
// in flight waits on.
func (s *Session) joinRecovery() {
	worker := s.recovery.Load()
	if worker == nil {
		return
	}
	worker.stop()
	<-worker.done
}

// wakeRecovery wakes the worker without blocking.
func (s *Session) wakeRecovery() {
	worker := s.recovery.Load()
	if worker == nil {
		return
	}
	select {
	case worker.wake <- struct{}{}:
	default: // A wake is already pending; it covers this owe.
	}
}

// recoveryOwed reports whether an owner withdrawal at this session is left to
// recovery: the session has a worker and a recovery owner is registered.
func (s *Session) recoveryOwed() bool {
	worker := s.recovery.Load()
	if worker == nil {
		return false
	}
	return worker.owner() != nil
}

// recoveryOwedFor reports whether an owner withdrawal of a route source sent
// is left to recovery: recoveryOwed holds, and the recovery owner receives
// source's received UPDATEs. An owner the operator never attached to source
// holds none of its routes and is not fed its withdrawals, so its election
// for the key is not the forwarder's and its answer only delays the
// withdrawal behind every later UPDATE: the writer sends it as it stands.
// A departure keeps recoveryOwed alone: its keys come from the RIB's own
// command, so an owner is already engaged. So does a late withdrawal of a source
// that was removed (withdrawAfterSourceEnd): the delivery graph no longer names
// that source, which says nothing about the routes that the owner holds.
// The writer MUST ask through adjOutWrite.recoveryOwedFor, which calls this
// once per source per write; a call per key would let one UPDATE's keys see
// two answers and read the delivery graph once per NLRI. The offer of a resend
// names one key and asks here (resendElectionFor).
func (s *Session) recoveryOwedFor(source *Peer) bool {
	worker := s.recovery.Load()
	if worker == nil {
		return false
	}
	command := worker.owner()
	owed := command != nil && (source.stopping.Load() || worker.ownerReceives(command, source))
	if owed == source.recoveryProviderMiss.Load() {
		source.recoveryProviderMiss.Store(!owed)
	}
	return owed
}

// adjOutRecoveryAnswer is the recovery answer one write took for one owning
// source.
type adjOutRecoveryAnswer struct {
	source *Peer
	owed   bool
}

// recoveryOwedFor answers Session.recoveryOwedFor for source once per write:
// the first key source owns reads the recovery worker, its owner and the
// delivery graph, and every later key of the write, in either filter pass,
// reuses that answer. One answer per write is never less consistent than one
// per key: the worker pointer is an atomic load and the graph an immutable
// snapshot, so per-key reads could only split one UPDATE between owed and
// written when the owner changes mid-write. MUST be called between
// beginAdjOut and release, under writeMu; the next write asks afresh.
// The linear scan is bounded by the distinct sources one write's keys name,
// one for a forwarded UPDATE.
func (w *adjOutWrite) recoveryOwedFor(source *Peer) bool {
	for i := range w.recoveryAnswers {
		if w.recoveryAnswers[i].source == source {
			return w.recoveryAnswers[i].owed
		}
	}
	owed := w.session.recoveryOwedFor(source)
	w.recoveryAnswers = append(w.recoveryAnswers, adjOutRecoveryAnswer{source: source, owed: owed})
	return owed
}

// ownerReceives reports whether the delivery graph grants command's process
// source's received UPDATE events, in source's own network instance. The graph
// is the operator's attach blocks and an immutable snapshot, and the lookup
// allocates nothing. It runs under the destination's writeMu, so it reads the
// instance without source.mu, as fwdKeyForSettings documents.
func (w *recoveryWorker) ownerReceives(command *plugindispatch.RegisteredCommand, source *Peer) bool {
	granted := w.adapter.r.api.DeliveryGraph().ReceiversInInstance(source.settings.NetworkInstance, events.LookupNamespaceID(bgpevents.Namespace),
		events.LookupEventTypeID(bgpevents.EventUpdate), events.DirReceived, source.addrString)
	if slices.Contains(granted, command.Process.Name()) {
		return true
	}
	w.unattachedLog.Do(func() {
		fwdLogger().Warn("owner withdrawal sent without election: the RIB recovery owner does not receive the source's UPDATEs", "code", codeDoctorBGPRecoveryOwnerMissing,
			"peer", w.peer.Settings().Address, "source", source.addrString, "owner", command.Process.Name(),
			"fix", exampleShowDoctor)
	})
	return false
}

func (w *recoveryWorker) stop() {
	w.cancel()
}

// owner is the registered recovery command, or nil when none is: then no
// process retains a route to elect, and RFC 4271 Section 9.2 owes the bare
// withdrawal. After Freeze the lookup reads an immutable snapshot.
func (w *recoveryWorker) owner() *plugindispatch.RegisteredCommand {
	api := w.adapter.r.api
	if api == nil {
		return nil
	}
	command := api.Dispatcher().Registry().Lookup(recoveryCommandName)
	if command == nil {
		w.logOwnerless()
		return nil
	}
	if command.Process == nil {
		w.logOwnerless()
		return nil
	}
	return command
}

func (w *recoveryWorker) logOwnerless() {
	w.ownerLog.Do(func() {
		fwdLogger().Warn("owner withdrawal sent without election: no RIB recovery owner is registered", "code", codeDoctorBGPRecoveryOwnerMissing,
			"peer", w.peer.Settings().Address,
			"fix", exampleShowDoctor)
	})
}

// run is the worker's loop. It runs for the session's lifetime and ends when
// stop cancels its context. The first round runs without a wake, so a key owed
// before the worker existed is never stranded.
func (w *recoveryWorker) run() {
	defer close(w.done)
	defer w.releaseIdleBuffers()
	stalls := 0
	prevDecided := false
	for {
		again, err := w.round()
		if w.ctx.Err() != nil {
			return
		}
		if errors.Is(err, errRecoveryBufferStalled) {
			if prevDecided {
				// An earlier chunk of this burst was decided, so the burst is
				// partial, not a stall: reset the stall count and retry at
				// once now that the decided chunk's buffers are back.
				prevDecided = false
				stalls = 0
				continue
			}
			stalls++
			if stalls < recoveryStallMax {
				if !w.stallWait(stalls) {
					return
				}
				continue
			}
		}
		if !errors.Is(err, errRecoveryBufferStalled) {
			stalls = 0 // Only consecutive rounds that decided nothing count.
		}
		if errors.Is(err, errRecoveryBufferPartial) {
			prevDecided = true
			continue // The decided keys returned their buffers.
		}
		if errors.Is(err, errRecoveryDestinationClosed) {
			// The session already left Established: its close drops the owed
			// set and stops this worker, so a reset here would only report a
			// failure that did not happen.
			fwdLogger().Debug("recovery stopped: destination session closed",
				"peer", w.peer.Settings().Address)
			return
		}
		if err != nil {
			w.retire(err)
			return
		}
		if again {
			prevDecided = true
			continue
		}
		prevDecided = false
		w.releaseIdleBuffers()
		select {
		case <-w.ctx.Done():
			return
		case <-w.wake:
		}
	}
}

// stallWait waits before the round after the stalls-th consecutive round that
// decided nothing. It reports false when the worker was stopped meanwhile.
func (w *recoveryWorker) stallWait(stalls int) bool {
	wait := recoveryStallWaitMax
	if stalls < 8 {
		wait = min(recoveryStallWaitMin<<(stalls-1), recoveryStallWaitMax)
	}
	timer := w.session.clock.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-w.ctx.Done():
		return false
	case <-timer.C():
		return true
	}
}

// retire ends a destination session whose owed keys cannot be decided. A key
// left owed would leave the client with a route its source withdrew.
func (w *recoveryWorker) retire(err error) {
	reportRecoveryReset(w.peer.Settings().Address.String(), err)
	fwdLogger().Warn("recovery could not decide owed routes; resetting the session", "code", codeDoctorBGPRecoveryReset, "fix", peerShowFix(w.peer.Settings().Address.String()),
		"peer", w.peer.Settings().Address, "err", err)
	// The session is retired whatever the NOTIFICATION's fate.
	_ = w.session.teardownAutomatic(message.NotifyCeaseOutOfResources, "")
}

// round decides one bounded chunk of one family from the session's owed set.
// It reports again when more owed keys remain in the table or a key of the
// chunk is still owed after its admission: left owed on a moved epoch, or on
// a candidate that withdrew the key, re-owed with a source excluded, or re-owed
// because an announcement reached the key since the snapshot. Each such retry
// needs a merge, an exclusion, the end of a source session or of its lease, a new
// write of that key by a source, or a long-lived resend that owed the key
// (oweResend) since the snapshot, so rounds are paced by those events and cannot
// hot-loop on their own. The resends have a bound: bgp-rib does not repeat one that
// was left to the election, makes eight tries at most when an answer is lost, and sends
// each path of the source once to a client with a PATHS-LIMIT.
func (w *recoveryWorker) round() (bool, error) {
	fam, chunk, more := w.snapshotChunk(w.snapshotBuf, recoveryChunkKeys())
	if len(chunk) == 0 {
		w.snapshotBuf = chunk[:0]
		return false, nil
	}
	defer func() {
		clear(chunk)
		w.snapshotBuf = chunk[:0]
	}()
	if err := w.decide(fam, chunk); err != nil {
		return false, err
	}
	if more {
		return true, nil
	}
	return w.stillOwedChunk(chunk), nil
}

// recoveryChunkKeys sizes the next lookup chunk: at most recoveryLookupKeysMax
// keys, and no more than the 4K read pool can lend now, because each staged
// replacement holds one of its buffers until its write completes. A chunk the
// pool cannot cover goes partial, and its unstaged keys wait for the next
// round. At least one key is asked, so an empty pool still reaches the
// admission's own stall handling.
func recoveryChunkKeys() int {
	return max(1, min(recoveryLookupKeysMax, bufMuxStd.lendable()))
}

// snapshotChunk extracts up to limit owed keys of the first family encountered
// for this session under the table mutex into dst, clearing movers and
// announced ONLY for the extracted records. Unextracted records keep their
// marks until their own chunk runs. more reports whether at least one other
// owed record for this session remained unextracted. It runs immediately
// before decide captures source cuts, so a withdrawal landing between the two
// is either drained or recorded.
func (w *recoveryWorker) snapshotChunk(dst []recoveryOwedKey, limit int) (family.Family, []recoveryOwedKey, bool) {
	if limit <= 0 {
		return family.Family{}, dst[:0], false
	}
	if w.session.tearingDown.Load() {
		return family.Family{}, dst[:0], false
	}
	table := &w.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()

	if table.session != w.session {
		return family.Family{}, dst[:0], false
	}
	if len(table.owed) == 0 {
		return family.Family{}, dst[:0], false
	}
	want := min(limit, len(table.owed))
	if cap(dst) < want {
		dst = make([]recoveryOwedKey, 0, want)
	} else {
		dst = dst[:0]
	}
	var fam family.Family
	hasFam := false
	more := false
	for key, record := range table.owed {
		if record.session != w.session {
			continue
		}
		if !hasFam {
			fam = record.family
			hasFam = true
		}
		if record.family != fam {
			more = true
			if len(dst) >= limit {
				break
			}
			continue
		}
		if len(dst) >= limit {
			more = true
			break
		}
		record.movers = record.movers[:0]
		record.announced = false
		dst = append(dst, recoveryOwedKey{
			key:      key,
			record:   record,
			epoch:    record.epoch,
			excluded: record.electableExcluded(),
		})
	}
	return fam, dst, more
}

// stillOwedChunk reports whether any key of chunk is still owed for this
// session after its admission.
func (w *recoveryWorker) stillOwedChunk(chunk []recoveryOwedKey) bool {
	if w.session.tearingDown.Load() {
		return false
	}
	table := &w.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()

	if table.session != w.session {
		return false
	}
	for i := range chunk {
		if table.owed[chunk[i].key] != nil {
			return true
		}
	}
	return false
}

// takeAdmitKeys transfers ownership of a length-n recoveryAdmitKey slice from
// the worker's reusable buffer and clears the worker's reference so early
// context cancellation never races with an in-flight admission.
func (w *recoveryWorker) takeAdmitKeys(n int) []recoveryAdmitKey {
	buf := w.admitKeysBuf
	w.admitKeysBuf = nil
	if cap(buf) < n {
		return make([]recoveryAdmitKey, n)
	}
	return buf[:n]
}

// takeItems transfers ownership of a zero-length, capacity-at-least-n fwdItem
// slice from the worker's reusable buffer and clears the worker's reference.
func (w *recoveryWorker) takeItems(n int) []fwdItem {
	buf := w.itemsBuf
	w.itemsBuf = nil
	if cap(buf) < n {
		return make([]fwdItem, 0, n)
	}
	return buf[:0]
}

// takeItemKeys transfers ownership of a zero-length, capacity-at-least-n int
// slice from the worker's reusable buffer and clears the worker's reference.
func (w *recoveryWorker) takeItemKeys(n int) []int {
	buf := w.itemKeysBuf
	w.itemKeysBuf = nil
	if cap(buf) < n {
		return make([]int, 0, n)
	}
	return buf[:0]
}

// releaseIdleBuffers drops reusable per-chunk buffers once the owed set has
// drained so idle peers retain no peak burst capacity. reqKeysBuf's backing
// array is not cleared in place because lookup observers may still inspect the
// last buffered RecoveryRequest after the worker parks.
func (w *recoveryWorker) releaseIdleBuffers() {
	w.snapshotBuf = nil
	w.reqKeysBuf = nil
	w.admitKeysBuf = nil
	w.itemsBuf = nil
	w.itemKeysBuf = nil
}

// decide runs one lookup and one admission for a chunk of owed keys of one
// family. The order is a constraint: the source cuts are captured after the
// snapshot, so an owe that lands after the snapshot is either drained here or
// decided by the next round. A chunk holds keys of one framing: a destination
// sends a family with ADD-PATH or without it.
func (w *recoveryWorker) decide(fam family.Family, chunk []recoveryOwedKey) error {
	if w.session.tearingDown.Load() {
		return nil // The table resets with the session; nothing stays owed.
	}
	admitKeys := w.takeAdmitKeys(len(chunk))
	admission := w.adapter.newRecoveryAdmission(w.ctx, w.peer, w.session, admitKeys)
	stopped, err := drainRecoverySources(w.ctx, admission.sources.receipts)
	if err != nil {
		return err
	}
	command := w.owner()
	if command == nil {
		return errRecoveryOwnerGone
	}
	if err := command.Process.DrainEventsApplied(w.ctx); err != nil {
		return err
	}
	if cap(w.reqKeysBuf) < len(chunk) {
		w.reqKeysBuf = make([]ribevents.RecoveryKey, len(chunk))
	} else {
		prev := w.reqKeysBuf
		w.reqKeysBuf = w.reqKeysBuf[:len(chunk)]
		if len(chunk) < len(prev) {
			clear(prev[len(chunk):])
		}
	}
	// The instance names the store that holds the destination's candidates: an
	// empty one asks the default instance's.
	request := ribevents.RecoveryRequest{NetworkInstance: w.peer.networkInstance(),
		Destination: w.peer.Settings().Address, DestinationOwner: w.peer.sourceOwner, Family: fam,
		Keys: w.reqKeysBuf}
	for i := range chunk {
		// The snapshot's excluded set is a copy, so appending to it is safe.
		request.Keys[i] = ribevents.RecoveryKey{NLRI: chunk[i].record.nlri,
			Excluded: append(chunk[i].excluded, stopped...)}
		admission.keys[i] = recoveryAdmitKey{key: chunk[i].key, record: chunk[i].record, epoch: chunk[i].epoch}
	}
	if chunk[0].key.addPath {
		// A departure key at an ADD-PATH destination: the RIB names each of
		// the departed source's sent identifiers and runs no election. The
		// writer withdraws only an identifier no current session owns, which
		// is the reconnect guard: the RIB holds no session generation.
		request.SentAddPath = true
		// A peer PATHS-LIMIT turns each key into a limited election: the
		// RIB ranks at most that many survivors and the admission sends
		// them in place of the arrival-order paths (D-1, D-2).
		// draft-abraitis-idr-addpath-paths-limit Section 3
		if bound, limited := w.session.pathsLimitBound(fam); limited {
			request.Limit = bound
			admission.pathsLimit = bound
		}
	}
	outcomes, err := w.adapter.lookupRecovery(w.ctx, &request)
	if err != nil {
		if request.Limit == 0 {
			return err
		}
		// The election could not answer: the peer limit still holds in
		// arrival order, and the keys' departures are decided as they were
		// before the limit (D-8).
		w.session.pathsLimitElectionFailed(fam, err)
		request.Limit, admission.pathsLimit = 0, 0
		outcomes, err = w.adapter.lookupRecovery(w.ctx, &request)
	}
	if err != nil {
		return err
	}
	admission.elector = command.Process
	admission.items = w.takeItems(len(outcomes))
	admission.itemKeys = w.takeItemKeys(len(outcomes))
	sender := plugin.SenderOf(command.Process.Name())
	reclaimItems, reclaimItemKeys, safe, err := w.adapter.admitRecovery(admission, outcomes, fam, sender)
	if safe {
		clear(reclaimItems)
		w.itemsBuf = reclaimItems[:0]
		w.itemKeysBuf = reclaimItemKeys[:0]
		clear(admitKeys)
		w.admitKeysBuf = admitKeys[:0]
	}
	return err
}
