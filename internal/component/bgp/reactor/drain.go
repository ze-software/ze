// Design: docs/architecture/update-building.md — write-time BGP graceful-shutdown drain rewrite
// Design: docs/architecture/api/architecture.md — Session.writeUpdateBody drain verdict and sent-event U
// RFC: standards/rfc/short/rfc8326.md — Graceful BGP Session Shutdown (Sections 1, 4, 4.2, 4.3, Appendix C.1)
// RFC: standards/rfc/short/rfc4271.md — BGP-4 UPDATE layout (Section 4.3) and duplicate suppression (Section 9.2)
// RFC: standards/rfc/short/rfc8654.md — Extended Message Support for BGP (Section 4)
// Related: session_write.go — Session.writeUpdateBodyWithDrain calls into this file
// Related: session_ownership.go — adjOutKeyFor and walkAnnouncedNLRI shared with adjOutWrite.allow

package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// drainReplayCommand is the hidden bgp-rib command that snapshots Adj-RIB-Out
// under peerMu and replays entries up to the message-ID cut M with
// meta["replay"] = "drain".
const drainReplayCommand = "request bgp rib drain-replay"

// drainWriteMode controls whether Session.writeUpdateBodyWithDrain may split a
// near-maximum UPDATE when f(U, scope) grows it past the session maximum.
type drainWriteMode uint8

const (
	// drainWriteNormal applies the verdict, withhold, near-maximum split, and f.
	drainWriteNormal drainWriteMode = iota
	// drainWriteNoSplit applies the verdict, withhold, and f when it fits, or
	// sends U unchanged with the no-room warning and sent-untagged count.
	drainWriteNoSplit
	// drainWriteForcedUntagged writes an already-isolated oversized NLRI or
	// section unchanged, logging the no-room warning and counting sent-untagged
	// only when the body carries an announced NLRI.
	drainWriteForcedUntagged
)

// drainSectionKind indexes the four UPDATE NLRI sections in Splitter.Split
// emission order (IPv4 withdrawn, MP_UNREACH_NLRI, MP_REACH_NLRI, IPv4 NLRI).
type drainSectionKind uint8

const (
	drainSecWithdrawn drainSectionKind = iota
	drainSecMPUnreach
	drainSecMPReach
	drainSecNLRI
	drainSecCount
)

// peerDrainCounts snapshots one peer's monotonic drain counters before or after
// RunStopDrain so the finished log line reports exact per-peer deltas.
type peerDrainCounts struct {
	readvertised uint64
	withheld     uint64
	owedRefused  uint64
	sentUntagged uint64
}

func snapshotPeerDrainCounts(p *Peer) peerDrainCounts {
	return peerDrainCounts{
		readvertised: p.drainReadvertised.Load(),
		withheld:     p.drainWithheld.Load(),
		owedRefused:  p.owedRefused.Load(),
		sentUntagged: p.drainSentUntagged.Load(),
	}
}

// loadDrainScope reads the reactor's current immutable drain scope lock-free.
func (r *Reactor) loadDrainScope() drainverdict.Scope {
	if r == nil {
		return drainverdict.Scope{}
	}
	if p := r.drainScope.Load(); p != nil {
		return *p
	}
	return drainverdict.Scope{}
}

// DrainScope returns the reactor's current immutable drain scope.
// DrainScope returns the active whole-router drain scope (read lock-free).
func (r *Reactor) DrainScope() drainverdict.Scope {
	return r.loadDrainScope()
}

// InstanceDrainScope returns the effective drain scope for networkInstance:
// the active whole-router scope when Router is draining globally, otherwise any
// active per-instance drain scope for canonicalInstance(networkInstance).
func (r *Reactor) InstanceDrainScope(networkInstance string) drainverdict.Scope {
	return r.loadSessionDrainScope(networkInstance)
}

// loadSessionDrainScope reads the whole-router drain scope first and falls back
// to any per-instance drain scope when networkInstance names a draining VRF.
func (r *Reactor) loadSessionDrainScope(networkInstance string) drainverdict.Scope {
	if scope := r.loadDrainScope(); scope.Router {
		return scope
	}
	inst := canonicalInstance(networkInstance)
	if inst == "" {
		return drainverdict.Scope{}
	}
	if ptr := r.instanceDrainScopes.Load(); ptr != nil {
		if scope, ok := (*ptr)[inst]; ok {
			return scope
		}
	}
	return drainverdict.Scope{}
}

// isInstanceDraining reports whether whole-router drain or instance-scoped
// drain is active for networkInstance.
func (r *Reactor) isInstanceDraining(networkInstance string) bool {
	return r.loadSessionDrainScope(networkInstance).Router
}

// setInstanceDrainScopes atomically stores new immutable per-instance scopes
// for the named instances. Caller MUST hold r.drainMu.
func (r *Reactor) setInstanceDrainScopesLocked(updates map[string]drainverdict.Scope) {
	next := make(map[string]drainverdict.Scope, len(updates))
	if ptr := r.instanceDrainScopes.Load(); ptr != nil {
		maps.Copy(next, *ptr)
	}
	maps.Copy(next, updates)
	r.instanceDrainScopes.Store(&next)
}

// clearInstanceDrainScope removes any active per-instance drain scope for
// networkInstance (called when VRF removal finishes or replacement starts fresh).
func (r *Reactor) clearInstanceDrainScope(networkInstance string) {
	inst := canonicalInstance(networkInstance)
	if inst == "" {
		return
	}
	r.drainMu.Lock()
	defer r.drainMu.Unlock()
	ptr := r.instanceDrainScopes.Load()
	if ptr == nil {
		return
	}
	if _, exists := (*ptr)[inst]; !exists {
		return
	}
	next := make(map[string]drainverdict.Scope, len(*ptr)-1)
	for k, v := range *ptr {
		if k != inst {
			next[k] = v
		}
	}
	r.instanceDrainScopes.Store(&next)
}

// setDrainScope atomically publishes a new immutable drain scope.
func (r *Reactor) setDrainScope(scope drainverdict.Scope) {
	copyScope := scope
	r.drainScope.Store(&copyScope)
}

// DrainOnShutdown returns the configured graceful-shutdown drain wait duration.
// Zero disables the BGP stop drain.
func (r *Reactor) DrainOnShutdown() time.Duration {
	r.mu.RLock()
	sec := r.config.DrainOnShutdownSec
	r.mu.RUnlock()
	return time.Duration(sec) * time.Second
}

// RunStopDrain executes the BGP graceful-shutdown stop-drain ordering sequence
// across every active peer in the reactor.
//
//  1. Snapshot each peer's pre-drain counters (including owedRefused).
//  2. Atomically publish the whole-router drain scope with a strictly increasing epoch.
//  3. Resolve bgp-rib from the dispatcher registry by "request bgp rib drain-replay".
//  4. Take and release Session.writeMu on every Established peer so every write
//     preceding the scope change has enqueued its sent event for bgp-rib.
//  5. Read the message-ID cut M once after the last take-and-release.
//  6. Wait for bgp-rib to apply queued sent events (DrainEventsApplied), holding no lock.
//  7. Dispatch "request bgp rib drain-replay generation <G> epoch <N> cut <M>".
//  8. Wait min(waitDuration, deadline-now) honoring ctx cancellation, then log
//     "bgp drain finished" with all four per-peer NLRI deltas.
//
// When bgp-rib is not loaded, DrainEventsApplied fails, or the drain-replay
// command fails, RunStopDrain logs the refusal/failure, keeps the drain scope
// active for live writes, proceeds through the drain wait, reports
// "Adj-RIB-Out replay not completed: <err>" on the finished line, and returns
// nil so the daemon stop proceeds to teardown (AC-26, AC-36).
func (r *Reactor) RunStopDrain(ctx context.Context, generation uint64, waitDuration time.Duration, deadline time.Time) error {
	clk := r.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	started := clk.Now()
	peers := r.snapshotPeersLockFree()
	before := snapshotPeerDrainMap(peers)

	r.drainMu.Lock()
	prev := r.loadDrainScope()
	r.drainEpochCounter++
	counter := max(r.drainEpochCounter, prev.Epoch.Counter+1)
	r.drainEpochCounter = counter
	next := drainverdict.Scope{
		Router: true,
		Epoch: drainverdict.Epoch{
			Generation: generation,
			Counter:    counter,
		},
		Replaced: prev.Fields(),
	}
	r.setDrainScope(next)
	r.drainMu.Unlock()

	return r.executeDrain(ctx, peers, before, clk, started, next.Epoch, waitDuration, deadline, nil)
}

// RunInstanceDrain executes the graceful-shutdown stop-drain sequence scoped
// to the named non-default network instances (omitting default and unconfigured
// instances cleanly). Surviving instances remain undrained during and after
// the drain, and whole-daemon cancellation preempts waitDuration cleanly.
func (r *Reactor) RunInstanceDrain(ctx context.Context, instances []string, generation uint64, waitDuration time.Duration, deadline time.Time) error {
	targets := r.resolveDrainTargetInstances(instances)
	if len(targets) == 0 {
		return nil
	}

	clk := r.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	started := clk.Now()

	targetSet := make(map[string]bool, len(targets))
	for _, inst := range targets {
		targetSet[inst] = true
	}

	allPeers := r.snapshotPeersLockFree()
	targetPeers := make([]*Peer, 0, len(allPeers))
	for _, p := range allPeers {
		if targetSet[canonicalInstance(p.settings.NetworkInstance)] {
			targetPeers = append(targetPeers, p)
		}
	}
	before := snapshotPeerDrainMap(targetPeers)

	r.drainMu.Lock()
	r.drainEpochCounter++
	counter := r.drainEpochCounter
	if ptr := r.instanceDrainScopes.Load(); ptr != nil {
		for _, inst := range targets {
			if existing, ok := (*ptr)[inst]; ok && existing.Epoch.Counter >= counter {
				counter = existing.Epoch.Counter + 1
			}
		}
	}
	r.drainEpochCounter = counter
	epoch := drainverdict.Epoch{
		Generation: generation,
		Counter:    counter,
	}
	updates := make(map[string]drainverdict.Scope, len(targets))
	existingPtr := r.instanceDrainScopes.Load()
	for _, inst := range targets {
		var prev drainverdict.Scope
		if existingPtr != nil {
			prev = (*existingPtr)[inst]
		}
		updates[inst] = drainverdict.Scope{
			Router:   true,
			Epoch:    epoch,
			Replaced: prev.Fields(),
		}
	}
	r.setInstanceDrainScopesLocked(updates)
	r.drainMu.Unlock()

	return r.executeDrain(ctx, targetPeers, before, clk, started, epoch, waitDuration, deadline, targets)
}

func (r *Reactor) resolveDrainTargetInstances(instances []string) []string {
	if len(instances) == 0 {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var targets []string
	for _, raw := range instances {
		inst := canonicalInstance(raw)
		if inst == "" {
			continue
		}
		if _, configured := r.instances[inst]; !configured {
			continue
		}
		if !slices.Contains(targets, inst) {
			targets = append(targets, inst)
		}
	}
	slices.Sort(targets)
	return targets
}

func snapshotPeerDrainMap(peers []*Peer) map[*Peer]peerDrainCounts {
	before := make(map[*Peer]peerDrainCounts, len(peers))
	for _, p := range peers {
		before[p] = snapshotPeerDrainCounts(p)
	}
	return before
}

func (r *Reactor) executeDrain(
	ctx context.Context,
	peers []*Peer,
	before map[*Peer]peerDrainCounts,
	clk clock.Clock,
	started time.Time,
	epoch drainverdict.Epoch,
	waitDuration time.Duration,
	deadline time.Time,
	targetInstances []string,
) error {
	var replayErr error
	var dispatcher *plugindispatch.Dispatcher
	if r.api != nil {
		dispatcher = r.api.Dispatcher()
	}
	var cmd *plugindispatch.RegisteredCommand
	if dispatcher != nil {
		cmd = dispatcher.Registry().Lookup(drainReplayCommand)
	}
	if cmd == nil || cmd.Process == nil || !cmd.Process.Running() {
		reactorLogger().Warn("bgp drain: no Adj-RIB-Out replay (bgp-rib is not loaded): routes already advertised keep their attributes; routes written during the drain carry GRACEFUL_SHUTDOWN",
			"code", codeDoctorBGPDrainIncomplete)
		replayErr = errors.New("bgp-rib is not loaded")
	} else {
		// Step 4: take and release Session.writeMu on every Established target peer.
		// Every write that completed before the scope change has enqueued its
		// sent event on bgp-rib's event FIFO before we read the cut M.
		for _, p := range peers {
			if sess := p.establishedSession.Load(); sess != nil {
				sess.drainWriteBarrier()
			}
		}

		// Step 5: read the message-ID cut M after the last writeMu fence.
		cut := currentMsgID()

		// Step 6: wait for bgp-rib to apply queued sent events, holding no lock.
		replayCtx := ctx
		var cancelReplay context.CancelFunc
		if !deadline.IsZero() {
			replayCtx, cancelReplay = context.WithDeadline(ctx, deadline)
		}
		if err := cmd.Process.DrainEventsApplied(replayCtx); err != nil {
			var tb textbuf.Buffer
			reactorLogger().Warn(tb.Str("bgp drain: Adj-RIB-Out replay skipped: ").Err(err).String(),
				"code", codeDoctorBGPDrainIncomplete,
				"error", err)
			replayErr = err
		} else {
			// Step 7: dispatch the hidden Adj-RIB-Out drain replay command.
			args := []string{
				"generation", textbuf.StringUint(epoch.Generation),
				"epoch", textbuf.StringUint(epoch.Counter),
				"cut", textbuf.StringUint(cut),
			}
			if len(targetInstances) > 0 {
				args = append(args, "instance")
				args = append(args, targetInstances...)
			}
			resp, err := dispatcher.ForwardToPlugin(&plugindispatch.CommandContext{RequestContext: replayCtx}, drainReplayCommand, args, "*")
			if err == nil && resp != nil && resp.Status == plugin.StatusError {
				err = errors.New(resp.Error)
			}
			if err != nil {
				var tb textbuf.Buffer
				reactorLogger().Warn(tb.Str("bgp drain: Adj-RIB-Out replay failed: ").Err(err).String(),
					"code", codeDoctorBGPDrainIncomplete,
					"error", err)
				replayErr = err
			}
		}
		if cancelReplay != nil {
			cancelReplay()
		}
	}

	// Step 8: wait min(waitDuration, deadline-now) while honoring ctx.Done().
	wait := bgpDrainWaitDuration(waitDuration, deadline, clk.Now())
	var cancelErr error
	if wait > 0 {
		timer := clk.NewTimer(wait)
		select {
		case <-timer.C():
		case <-ctx.Done():
			timer.Stop()
			cancelErr = ctx.Err()
		}
	}

	r.logDrainFinished(peers, before, clk.Now().Sub(started), replayErr, cancelErr)
	return cancelErr
}

// drainWriteBarrier acquires and releases writeMu so every write started before
// the drain scope change has completed and enqueued its sent event.
func (s *Session) drainWriteBarrier() {
	s.writeMu.Lock()
	s.writeMu.Unlock() //nolint:staticcheck,gocritic // barrier, not a critical section: wait for any in-flight writeUpdateBody to finish
}

// snapshotPeersLockFree returns the current published peer slice without taking
// r.mu. Safe for struct-literal test Reactors whose peerList is nil.
func (r *Reactor) snapshotPeersLockFree() []*Peer {
	if listPtr := r.peerList.Load(); listPtr != nil {
		return *listPtr
	}
	return nil
}

// bgpDrainWaitDuration bounds configured drain wait by the RPC deadline.
func bgpDrainWaitDuration(configured time.Duration, deadline, now time.Time) time.Duration {
	if configured <= 0 {
		return 0
	}
	if deadline.IsZero() {
		return configured
	}
	remaining := deadline.Sub(now)
	if remaining <= 0 {
		return 0
	}
	return min(configured, remaining)
}

// logDrainFinished emits the "bgp drain finished" summary line with all four
// per-peer NLRI deltas and any uncompleted Adj-RIB-Out replay notice.
func (r *Reactor) logDrainFinished(peers []*Peer, before map[*Peer]peerDrainCounts, elapsed time.Duration, replayErr, cancelErr error) {
	var msg textbuf.Buffer
	msg.Str("bgp drain finished")
	if replayErr != nil {
		msg.Str("; Adj-RIB-Out replay not completed: ").Err(replayErr)
	}
	var totalReadvertised, totalWithheld, totalOwedRefused, totalSentUntagged uint64
	var peerSummary textbuf.Buffer
	for i, p := range peers {
		after := snapshotPeerDrainCounts(p)
		prev := before[p]
		dReadv := after.readvertised - prev.readvertised
		dWithheld := after.withheld - prev.withheld
		dOwed := after.owedRefused - prev.owedRefused
		dUntagged := after.sentUntagged - prev.sentUntagged
		totalReadvertised += dReadv
		totalWithheld += dWithheld
		totalOwedRefused += dOwed
		totalSentUntagged += dUntagged
		if i > 0 {
			peerSummary.Str("; ")
		}
		peerSummary.Str(peerDisplayName(p)).
			Str(": re-advertised=").Uint(dReadv).
			Str(" withheld=").Uint(dWithheld).
			Str(" receipt replays refused at an owed key during the drain=").Uint(dOwed).
			Str(" sent untagged (no room)=").Uint(dUntagged)
	}
	if replayErr != nil {
		reactorLogger().Warn(msg.String(),
			"code", codeDoctorBGPDrainIncomplete,
			"elapsed", elapsed.String(),
			"canceled", cancelErr != nil,
			"re-advertised", totalReadvertised,
			"withheld", totalWithheld,
			"receipt_replays_refused_owed", totalOwedRefused,
			"sent_untagged_no_room", totalSentUntagged,
			"peers", peerSummary.String(),
		)
		return
	}
	reactorLogger().Info(msg.String(),
		"elapsed", elapsed.String(),
		"canceled", cancelErr != nil,
		"re-advertised", totalReadvertised,
		"withheld", totalWithheld,
		"receipt_replays_refused_owed", totalOwedRefused,
		"sent_untagged_no_room", totalSentUntagged,
		"peers", peerSummary.String(),
	)
}

// peerDisplayName returns the configured peer name when set, else its address.
func peerDisplayName(p *Peer) string {
	if p == nil {
		return ""
	}
	if p.settings.Name != "" {
		return p.settings.Name
	}
	return p.settings.Address.String()
}

// metaReplayKind decodes meta["replay"] into a ReplayKind. Any absent or
// unrecognized value returns ReplayNone.
func metaReplayKind(meta map[string]any) bgptypes.ReplayKind {
	if meta == nil {
		return bgptypes.ReplayNone
	}
	v, ok := meta[metaKeyReplay]
	if !ok {
		return bgptypes.ReplayNone
	}
	kind, ok := bgptypes.ReplayKindFromMetaValue(v)
	if !ok {
		return bgptypes.ReplayNone
	}
	return kind
}

// peerIsIBGPLockFree classifies p as iBGP without taking Peer.mu (which
// precedes Session.writeMu and adjRIBOut.mu in the lock hierarchy).
func peerIsIBGPLockFree(p *Peer) bool {
	return p.isIBGPLockFree()
}

// drainPeer returns the Peer owning this session without acquiring Peer.mu.
func (s *Session) drainPeer() *Peer {
	if s.doctorPeer != nil {
		return s.doctorPeer
	}
	if s.sentForward != nil && s.sentForward.peer != nil {
		return s.sentForward.peer
	}
	return nil
}

// drainPeerName returns the peer label used in drain operator warnings.
func (s *Session) drainPeerName() string {
	if s.settings.Name != "" {
		return s.settings.Name
	}
	return s.settings.Address.String()
}

// loadDrainScope loads the owning reactor's drain scope lock-free.
func (s *Session) loadDrainScope() drainverdict.Scope {
	if p := s.drainPeer(); p != nil && p.reactor != nil {
		return p.reactor.loadSessionDrainScope(s.settings.NetworkInstance)
	}
	return drainverdict.Scope{}
}

// drainDestClass classifies this destination session directly from PeerSettings
// and negotiated ASN (never from forwardFacts()).
func (s *Session) drainDestClass() drainverdict.DestClass {
	peerAS := uint32(0)
	if p := s.drainPeer(); p != nil {
		peerAS = p.resolvedPeerAS.Load()
	}
	if peerAS == 0 && s.negotiated != nil {
		peerAS = s.negotiated.PeerASN
	}
	if peerAS == 0 {
		if !s.settings.IsDynamic {
			peerAS = s.settings.PeerAS
		}
	}
	if s.settings.isIBGPWith(peerAS) {
		return drainverdict.DestIBGP
	}
	if s.settings.RSClient {
		return drainverdict.DestRSClient
	}
	return drainverdict.DestEBGP
}

// drainSuppressesStdCommunities reports whether this destination suppresses
// standard communities (attribute code 8), read directly from PeerSettings.
func (s *Session) drainSuppressesStdCommunities() bool {
	return sendCommunitySuppression(s.settings.SendCommunity)&scSuppressStandard != 0
}

// drainProvenance determines the drainverdict.Provenance of body inside an open
// beginAdjOut ownership section under writeMu. The AS boundary reads it too, to
// tell a route Ze originates from a received one (writesOriginatedRoute).
func (s *Session) drainProvenance(ownership *adjOutWrite, body []byte) drainverdict.Provenance {
	item := s.sentForward
	if item == nil {
		return drainverdict.ProvenanceOriginated
	}
	if !item.originated {
		source := forwardedSource(ownership, item, body)
		if source == nil {
			return drainverdict.ProvenanceNone
		}
		if peerIsIBGPLockFree(source) {
			return drainverdict.ProvenanceIBGP
		}
		return drainverdict.ProvenanceEBGP
	}

	switch item.authority {
	case adjOutExpected:
		entry := heldExpectedRoute(ownership, item, body)
		if entry == nil {
			return drainverdict.ProvenanceNone
		}
		if entry.owner.source == nil {
			return drainverdict.ProvenanceOriginated
		}
		if peerIsIBGPLockFree(entry.owner.source) {
			return drainverdict.ProvenanceIBGP
		}
		return drainverdict.ProvenanceEBGP
	case adjOutInitial:
		if item.initialLocal {
			return drainverdict.ProvenanceOriginated
		}
		if item.receivedPeer == nil {
			return drainverdict.ProvenanceNone
		}
		if peerIsIBGPLockFree(item.receivedPeer) {
			return drainverdict.ProvenanceIBGP
		}
		return drainverdict.ProvenanceEBGP
	case adjOutUnspecified, adjOutSelected, adjOutRecovery, adjOutForwarded:
		return drainverdict.ProvenanceOriginated
	default:
		panic("BUG: reactor: unhandled adjOutAuthority in drainProvenance")
	}
}

// countAnnouncedNLRI counts announced NLRIs in body using the same section walk
// as adjOutWrite.filter.
func countAnnouncedNLRI(body []byte, encoding *bgpctx.EncodingContext) uint64 {
	var count uint64
	_ = walkAnnouncedNLRI(body, encoding, func(family.Family, []byte, bool, int) bool {
		count++
		return true
	})
	return count
}

// logDrainStdCommSuppressedOnce logs once per peer that GRACEFUL_SHUTDOWN was
// not sent because standard communities are suppressed toward this eBGP peer.
func (s *Session) logDrainStdCommSuppressedOnce() {
	if p := s.drainPeer(); p != nil {
		if !p.drainStdCommSuppressedLogged.CompareAndSwap(false, true) {
			return
		}
	}
	var tb textbuf.Buffer
	sessionLogger().Warn(tb.Str("bgp drain: peer ").Str(s.drainPeerName()).Str(" does not send standard communities; GRACEFUL_SHUTDOWN not sent").String(),
		"code", codeDoctorBGPDrainIncomplete,
		"peer", s.settings.Address)
}

// logDrainNoRoom logs the A-19 warning when an UPDATE carrying announced NLRI
// cannot fit f(U, scope) in any message and is sent unchanged.
func (s *Session) logDrainNoRoom(action drainverdict.Action, refusalErr error) {
	var tb textbuf.Buffer
	tb.Str("bgp drain: UPDATE to peer ").Str(s.drainPeerName()).
		Str(" has no room for ").Str(action.String())
	if refusalErr != nil {
		tb.Str(" (").Err(refusalErr).Str(")")
	}
	tb.Str("; sent without it")
	sessionLogger().Warn(tb.String(),
		"code", codeDoctorBGPDrainIncomplete,
		"peer", s.settings.Address)
}

// nonMPAttrsLen returns the encoded length of all non-MP path attributes in
// attrs (excluding MP_REACH_NLRI and MP_UNREACH_NLRI). Returns 0 on malformed
// attribute framing.
func nonMPAttrsLen(attrs []byte) int {
	total := 0
	start := 0
	iter := attribute.NewAttrIterator(attrs)
	for code, _, _, ok := iter.Next(); ok; code, _, _, ok = iter.Next() {
		end := iter.Offset()
		if code != attribute.AttrMPReachNLRI && code != attribute.AttrMPUnreachNLRI {
			total += end - start
		}
		start = end
	}
	if iter.Remaining() != 0 {
		return 0
	}
	return total
}

// copyNonMPAttrs copies all attributes from attrs except MP_REACH_NLRI and
// MP_UNREACH_NLRI into dst and returns the number of bytes written.
func copyNonMPAttrs(dst, attrs []byte) int {
	off := 0
	start := 0
	iter := attribute.NewAttrIterator(attrs)
	for code, _, _, ok := iter.Next(); ok; code, _, _, ok = iter.Next() {
		end := iter.Offset()
		if code != attribute.AttrMPReachNLRI && code != attribute.AttrMPUnreachNLRI {
			off += copy(dst[off:], attrs[start:end])
		}
		start = end
	}
	return off
}

// splitAndWriteDrainUpdate implements A-19 near-maximum splitting and refusal
// isolation. Called under writeMu AFTER ownership.release() with uBody sitting
// in a caller-owned pooled handle (never s.writeBuf).
//
// RFC 8654 Section 4: "Applications generating information that might be
// encapsulated within BGP messages MUST limit the size of their payload to
// take the maximum message size into account."
func (s *Session) splitAndWriteDrainUpdate(uBody []byte, growth int, raw bool) error {
	sec, err := wire.ParseUpdateSections(uBody)
	if err != nil {
		return err
	}
	u := message.Update{
		WithdrawnRoutes: sec.Withdrawn(uBody),
		PathAttributes:  sec.Attrs(uBody),
		NLRI:            sec.NLRI(uBody),
	}
	maxSize := len(s.writeBuf.Buffer()) - growth
	encoding := bgpctx.Registry.Get(s.sendCtxID)

	var present [drainSecCount]bool
	present[drainSecWithdrawn] = len(u.WithdrawnRoutes) > 0
	present[drainSecNLRI] = len(u.NLRI) > 0
	mpUnreachRaw, mpUnreachVal, hasMPUnreach := findRawAttr(u.PathAttributes, attribute.AttrMPUnreachNLRI)
	mpReachRaw, mpReachVal, hasMPReach := findRawAttr(u.PathAttributes, attribute.AttrMPReachNLRI)
	present[drainSecMPUnreach] = hasMPUnreach
	present[drainSecMPReach] = hasMPReach

	// Save any per-section provenance spans so we can slice them per chunk and
	// restore on return.
	var savedSpans map[fwdOutputSection]fwdProvenanceSpan
	if s.sentForward != nil && s.sentForward.provenance != nil {
		savedSpans = make(map[fwdOutputSection]fwdProvenanceSpan, len(s.sentForward.provenance.spans))
		maps.Copy(savedSpans, s.sentForward.provenance.spans)
		defer func() {
			clear(s.sentForward.provenance.spans)
			maps.Copy(s.sentForward.provenance.spans, savedSpans)
		}()
	}

	chunkHandle := getReadBuf(len(uBody) > message.MaxMsgLen-message.HeaderLen)
	defer s.returnReadBuffer(chunkHandle)

	var emitted [drainSecCount]bool
	var chunkWriteErr error
	splitter := message.GetSplitter()
	defer message.PutSplitter(splitter)

	splitErr := splitter.Split(&u, maxSize, encoding.AddPathFor, func(chunk *message.Update) error {
		n, err := chunk.CheckedWriteTo(chunkHandle.Buf, 0, nil)
		if err != nil {
			return message.ErrAttributesTooLarge
		}
		chunkBody := chunkHandle.Buf[message.HeaderLen:n]
		markChunkSections(chunk, &emitted)
		advance := s.prepareChunkProvenance(chunkBody, encoding)
		_, writeErr := s.writeUpdateBodyWithDrain(chunkBody, raw, drainWriteNormal, nil)
		advance()
		if writeErr != nil {
			chunkWriteErr = writeErr
			return writeErr
		}
		return nil
	})
	if splitErr == nil {
		return nil
	}
	if chunkWriteErr != nil {
		if s.writePending {
			if flushErr := s.flushWrites(); flushErr != nil {
				return flushErr
			}
		}
		return chunkWriteErr
	}

	// Splitter refusal: isolate only what f cannot fit (A-19 Steps 1-3).
	refusedSec, foundRefused := firstUnemittedSection(present, emitted)
	if !foundRefused {
		return s.writeDrainUnemittedRemainder(uBody, &u, present, emitted, mpUnreachRaw, mpReachRaw, raw, drainWriteNoSplit, splitErr)
	}

	// Step 1: *message.NLRITooLargeError — pick out NLRI > tooLarge.MaxSize via
	// nlrisplit.GetWithdraw, write each alone unchanged, then re-split the rest.
	if tooLarge, ok := errors.AsType[*message.NLRITooLargeError](splitErr); ok {
		if handled, err := s.isolateDrainOversizedNLRI(uBody, &u, present, emitted, refusedSec, mpUnreachRaw, mpUnreachVal, mpReachRaw, mpReachVal, encoding, tooLarge.MaxSize, splitErr, raw); handled {
			if err != nil && s.writePending {
				if flushErr := s.flushWrites(); flushErr != nil {
					return flushErr
				}
			}
			return err
		}
		// Zero oversized NLRI picked out: fall through to Step 3 so isolation terminates.
	}

	// Step 2: ErrAttributesTooLarge or ErrMPOverheadTooLarge — write refused
	// section alone unchanged, and write every other unemitted section with split ON.
	if errors.Is(splitErr, message.ErrAttributesTooLarge) {
		return s.finishDrainRefusedSection(uBody, &u, present, emitted, refusedSec, mpUnreachRaw, mpReachRaw, encoding, splitErr, raw)
	}
	if errors.Is(splitErr, message.ErrMPOverheadTooLarge) {
		return s.finishDrainRefusedSection(uBody, &u, present, emitted, refusedSec, mpUnreachRaw, mpReachRaw, encoding, splitErr, raw)
	}

	// Step 3: any other framing refusal — write unemitted remainder with split OFF.
	err = s.writeDrainUnemittedRemainder(uBody, &u, present, emitted, mpUnreachRaw, mpReachRaw, raw, drainWriteNoSplit, splitErr)
	if err != nil && s.writePending {
		if flushErr := s.flushWrites(); flushErr != nil {
			return flushErr
		}
	}
	return err
}

func (s *Session) finishDrainRefusedSection(
	uBody []byte,
	u *message.Update,
	present, emitted [drainSecCount]bool,
	refusedSec drainSectionKind,
	mpUnreachRaw, mpReachRaw []byte,
	encoding *bgpctx.EncodingContext,
	splitErr error,
	raw bool,
) error {
	err := s.isolateDrainRefusedSection(uBody, u, present, emitted, refusedSec, mpUnreachRaw, mpReachRaw, encoding, splitErr, raw)
	if err != nil && s.writePending {
		if flushErr := s.flushWrites(); flushErr != nil {
			return flushErr
		}
	}
	return err
}

// findRawAttr locates the first attribute with targetCode in attrs, returning
// its complete TLV slice (header + value), its value slice, and found.
func findRawAttr(attrs []byte, targetCode attribute.AttributeCode) (rawTLV, value []byte, found bool) {
	start := 0
	iter := attribute.NewAttrIterator(attrs)
	for code, _, val, ok := iter.Next(); ok; code, _, val, ok = iter.Next() {
		end := iter.Offset()
		if code == targetCode {
			return attrs[start:end], val, true
		}
		start = end
	}
	return nil, nil, false
}

// markChunkSections records which of the four logical sections chunk carries.
func markChunkSections(chunk *message.Update, emitted *[drainSecCount]bool) {
	if len(chunk.WithdrawnRoutes) > 0 {
		emitted[drainSecWithdrawn] = true
	}
	if len(chunk.NLRI) > 0 {
		emitted[drainSecNLRI] = true
	}
	iter := attribute.NewAttrIterator(chunk.PathAttributes)
	for code, _, _, ok := iter.Next(); ok; code, _, _, ok = iter.Next() {
		// Only MP reachability sections affect chunk emission tracking.
		//exhaustive:ignore
		switch code {
		case attribute.AttrMPUnreachNLRI:
			emitted[drainSecMPUnreach] = true
		case attribute.AttrMPReachNLRI:
			emitted[drainSecMPReach] = true
		}
	}
}

// firstUnemittedSection returns the first section present in U with no emitted chunk.
func firstUnemittedSection(present, emitted [drainSecCount]bool) (drainSectionKind, bool) {
	for sec := range drainSecCount {
		if present[sec] && !emitted[sec] {
			return sec, true
		}
	}
	return 0, false
}

// prepareChunkProvenance narrows each fwdProvenanceSpan touched by chunkBody to
// that chunk's NLRI count before writing, and returns a callback that advances
// span.start past the chunk after the write completes.
func (s *Session) prepareChunkProvenance(chunkBody []byte, encoding *bgpctx.EncodingContext) func() {
	if s.sentForward == nil {
		return func() {}
	}
	if s.sentForward.provenance == nil {
		return func() {}
	}
	item := s.sentForward
	type spanAdvance struct {
		key   fwdOutputSection
		orig  fwdProvenanceSpan
		count int
	}
	var advances [4]spanAdvance
	nAdv := 0
	_ = fwdBodySections(chunkBody, func(data []byte, fam family.Family, withdraw, multiprotocol bool) error {
		key := fwdOutputSection{body: item.writeBody, family: fam, withdraw: withdraw, multiprotocol: multiprotocol}
		span, ok := item.provenance.spans[key]
		// refuse-by-default: guards prepareChunkProvenance -- a chunk section without an input span carries no provenance to slice
		if !ok {
			return nil
		}
		count := countSectionNLRI(data, fam, withdraw, encoding.AddPathFor(fam))
		if count <= 0 {
			return nil
		}
		if count > span.count {
			return nil
		}
		if nAdv < len(advances) {
			advances[nAdv] = spanAdvance{key: key, orig: span, count: count}
			nAdv++
			item.provenance.spans[key] = fwdProvenanceSpan{section: span.section, start: span.start, count: count}
		}
		return nil
	})
	return func() {
		for i := range nAdv {
			adv := advances[i]
			item.provenance.spans[adv.key] = fwdProvenanceSpan{
				section: adv.orig.section,
				start:   adv.orig.start + adv.count,
				count:   adv.orig.count - adv.count,
			}
		}
	}
}

func countSectionNLRI(data []byte, fam family.Family, withdraw, addPath bool) int {
	split := nlrisplit.Get(fam)
	if withdraw {
		split = nlrisplit.GetWithdraw(fam)
	}
	if split == nil {
		return 0
	}
	count := 0
	_, _ = split(data, addPath, func([]byte) bool {
		count++
		return true
	})
	return count
}

// isolateDrainOversizedNLRI implements A-19 Step 1: walks refusedSec using
// nlrisplit.GetWithdraw, writes each NLRI longer than maxNLRI alone unchanged,
// and writes the remaining fitting NLRIs plus later unemitted sections with
// splitting enabled. Returns handled=false when zero NLRIs exceed maxNLRI.
func (s *Session) isolateDrainOversizedNLRI(
	uBody []byte,
	u *message.Update,
	present, emitted [drainSecCount]bool,
	refusedSec drainSectionKind,
	mpUnreachRaw, mpUnreachVal, mpReachRaw, mpReachVal []byte,
	encoding *bgpctx.EncodingContext,
	maxNLRI int,
	refusalErr error,
	raw bool,
) (bool, error) {
	fam, nlriBytes, mpPrefix, mpWithdraw, ok := sectionNLRIView(u, refusedSec, mpUnreachVal, mpReachVal)
	if !ok {
		return false, nil
	}
	if len(nlriBytes) == 0 {
		return false, nil
	}
	walker := nlrisplit.GetWithdraw(fam)
	if walker == nil {
		return false, nil
	}
	type nlriPart struct {
		bytes []byte
		index int
	}
	var oversized []nlriPart
	var fitting []nlriPart
	idx := 0
	_, err := walker(nlriBytes, encoding.AddPathFor(fam), func(part []byte) bool {
		if len(part) > maxNLRI {
			oversized = append(oversized, nlriPart{bytes: part, index: idx})
		} else {
			fitting = append(fitting, nlriPart{bytes: part, index: idx})
		}
		idx++
		return true
	})
	if err != nil {
		return false, nil
	}
	if len(oversized) == 0 {
		return false, nil
	}

	workHandle := getReadBuf(len(uBody) > message.MaxMsgLen-message.HeaderLen)
	defer s.returnReadBuffer(workHandle)

	// Resolve provenance span for refusedSec if present.
	var secKey fwdOutputSection
	var origSpan fwdProvenanceSpan
	hasSpan := false
	if s.sentForward != nil && s.sentForward.provenance != nil {
		secKey = fwdOutputSection{
			body:          s.sentForward.writeBody,
			family:        fam,
			withdraw:      mpWithdraw,
			multiprotocol: refusedSec == drainSecMPUnreach || refusedSec == drainSecMPReach,
		}
		origSpan, hasSpan = s.sentForward.provenance.spans[secKey]
	}

	// Write each oversized NLRI alone unchanged with split disabled.
	for _, part := range oversized {
		bodyLen, buildErr := buildSectionBody(workHandle.Buf, u.PathAttributes, refusedSec, mpPrefix, part.bytes)
		if buildErr != nil {
			return true, buildErr
		}
		if hasSpan && part.index < origSpan.count {
			s.sentForward.provenance.spans[secKey] = fwdProvenanceSpan{
				section: origSpan.section,
				start:   origSpan.start + part.index,
				count:   1,
			}
		}
		if _, writeErr := s.writeUpdateBodyWithDrain(workHandle.Buf[:bodyLen], raw, drainWriteForcedUntagged, refusalErr); writeErr != nil {
			return true, writeErr
		}
	}

	// Build remaining fitting NLRIs of refusedSec + every later unemitted section.
	var fitBuf []byte
	for _, part := range fitting {
		fitBuf = append(fitBuf, part.bytes...)
	}
	var remPresent [drainSecCount]bool
	for sec := refusedSec + 1; sec < drainSecCount; sec++ {
		remPresent[sec] = present[sec] && !emitted[sec]
	}
	if len(fitBuf) > 0 {
		remPresent[refusedSec] = true
	}
	if !anySectionPresent(remPresent) {
		return true, nil
	}

	if hasSpan {
		if len(fitting) > 0 {
			fitSection := fwdProvenanceSection{
				family:        origSpan.section.family,
				withdraw:      origSpan.section.withdraw,
				multiprotocol: origSpan.section.multiprotocol,
				paths:         make([]adjOutPath, 0, len(fitting)),
			}
			for _, part := range fitting {
				if part.index < origSpan.count {
					fitSection.paths = append(fitSection.paths, origSpan.section.paths[origSpan.start+part.index])
				}
			}
			s.sentForward.provenance.spans[secKey] = fwdProvenanceSpan{
				section: &fitSection,
				start:   0,
				count:   len(fitSection.paths),
			}
		} else {
			delete(s.sentForward.provenance.spans, secKey)
		}
	}

	remLen, buildErr := buildRemainderBodyWithOverride(workHandle.Buf, u, remPresent, refusedSec, mpPrefix, fitBuf, mpUnreachRaw, mpReachRaw)
	if buildErr != nil {
		return true, buildErr
	}
	_, writeErr := s.writeUpdateBodyWithDrain(workHandle.Buf[:remLen], raw, drainWriteNormal, nil)
	return true, writeErr
}

// isolateDrainRefusedSection implements A-19 Step 2: writes refusedSec alone
// unchanged (warning & counting only if it carries announced NLRI), then writes
// every other unemitted section as a new U with split enabled.
func (s *Session) isolateDrainRefusedSection(
	uBody []byte,
	u *message.Update,
	present, emitted [drainSecCount]bool,
	refusedSec drainSectionKind,
	mpUnreachRaw, mpReachRaw []byte,
	encoding *bgpctx.EncodingContext,
	refusalErr error,
	raw bool,
) error {
	workHandle := getReadBuf(len(uBody) > message.MaxMsgLen-message.HeaderLen)
	defer s.returnReadBuffer(workHandle)

	var onlyRefused [drainSecCount]bool
	onlyRefused[refusedSec] = true
	secLen, err := buildRemainderBody(workHandle.Buf, u, onlyRefused, mpUnreachRaw, mpReachRaw)
	if err != nil {
		return err
	}
	advance := s.prepareChunkProvenance(workHandle.Buf[:secLen], encoding)
	_, writeErr := s.writeUpdateBodyWithDrain(workHandle.Buf[:secLen], raw, drainWriteForcedUntagged, refusalErr)
	advance()
	if writeErr != nil {
		return writeErr
	}

	var others [drainSecCount]bool
	for sec := range drainSecCount {
		if sec != refusedSec && present[sec] && !emitted[sec] {
			others[sec] = true
		}
	}
	if !anySectionPresent(others) {
		return nil
	}
	remLen, err := buildRemainderBody(workHandle.Buf, u, others, mpUnreachRaw, mpReachRaw)
	if err != nil {
		return err
	}
	_, writeErr = s.writeUpdateBodyWithDrain(workHandle.Buf[:remLen], raw, drainWriteNormal, nil)
	return writeErr
}

// writeDrainUnemittedRemainder builds the unemitted sections of U into a pool
// handle and writes them with mode.
func (s *Session) writeDrainUnemittedRemainder(
	uBody []byte,
	u *message.Update,
	present, emitted [drainSecCount]bool,
	mpUnreachRaw, mpReachRaw []byte,
	raw bool,
	mode drainWriteMode,
	refusalErr error,
) error {
	if !anySectionPresent(emitted) {
		_, err := s.writeUpdateBodyWithDrain(uBody, raw, mode, refusalErr)
		return err
	}
	var rem [drainSecCount]bool
	for sec := range drainSecCount {
		rem[sec] = present[sec] && !emitted[sec]
	}
	if !anySectionPresent(rem) {
		return nil
	}
	workHandle := getReadBuf(len(uBody) > message.MaxMsgLen-message.HeaderLen)
	defer s.returnReadBuffer(workHandle)
	remLen, err := buildRemainderBody(workHandle.Buf, u, rem, mpUnreachRaw, mpReachRaw)
	if err != nil {
		return err
	}
	_, err = s.writeUpdateBodyWithDrain(workHandle.Buf[:remLen], raw, mode, refusalErr)
	return err
}

func anySectionPresent(secs [drainSecCount]bool) bool {
	for _, ok := range secs {
		if ok {
			return true
		}
	}
	return false
}

// sectionNLRIView extracts the family, NLRI payload slice, MP value header
// prefix (AFI+SAFI[+NHLen+NH+Reserved]), and withdrawal flag for sec.
func sectionNLRIView(u *message.Update, sec drainSectionKind, mpUnreachVal, mpReachVal []byte) (fam family.Family, nlriBytes, mpPrefix []byte, withdraw, ok bool) {
	switch sec {
	case drainSecWithdrawn:
		return family.IPv4Unicast, u.WithdrawnRoutes, nil, true, true
	case drainSecNLRI:
		return family.IPv4Unicast, u.NLRI, nil, false, true
	case drainSecMPUnreach:
		f, off, err := pathsLimitMP(mpUnreachVal, false)
		// refuse-by-default: guards sectionNLRIView -- ok=false reports malformed MP_UNREACH header to splitOversizedDrainUpdate
		if err != nil {
			return family.Family{}, nil, nil, false, false
		}
		return f, mpUnreachVal[off:], mpUnreachVal[:off], true, true
	case drainSecMPReach:
		f, off, err := pathsLimitMP(mpReachVal, true)
		// refuse-by-default: guards sectionNLRIView -- ok=false reports malformed MP_REACH header to splitOversizedDrainUpdate
		if err != nil {
			return family.Family{}, nil, nil, false, false
		}
		return f, mpReachVal[off:], mpReachVal[:off], false, true
	case drainSecCount:
		panic("BUG: reactor: invalid drainSectionKind")
	default:
		panic("BUG: reactor: invalid drainSectionKind")
	}
}

// writeMPAttrTLV writes an MP_REACH_NLRI or MP_UNREACH_NLRI attribute header
// and value (mpPrefix + nlriData) into dst, returning bytes written.
func writeMPAttrTLV(dst []byte, code attribute.AttributeCode, mpPrefix, nlriData []byte) (int, error) {
	valLen := len(mpPrefix) + len(nlriData)
	if valLen > 0xFFFF {
		return 0, wire.ErrUpdateTruncated
	}
	flags := attribute.FlagOptional
	hdrLen := 3
	if valLen > 255 {
		flags |= attribute.FlagExtLength
		hdrLen = 4
	}
	if len(dst) < hdrLen+valLen {
		return 0, wire.ErrUpdateTruncated
	}
	n := attribute.WriteHeaderTo(dst, 0, flags, code, uint16(valLen))
	n += copy(dst[n:], mpPrefix)
	n += copy(dst[n:], nlriData)
	return n, nil
}

// buildSectionBody constructs an UPDATE body carrying a single section (with
// nlriData as its NLRI bytes and base attributes when announcing).
func buildSectionBody(dst, origAttrs []byte, sec drainSectionKind, mpPrefix, nlriData []byte) (int, error) {
	var withdrawn, nlri []byte
	// Only IPv4 withdrawn and NLRI populate the UPDATE framing fields directly; MP sections ride in path attributes below.
	//exhaustive:ignore
	switch sec {
	case drainSecWithdrawn:
		withdrawn = nlriData
	case drainSecNLRI:
		nlri = nlriData
	}
	if len(dst) < 4+len(withdrawn) {
		return 0, wire.ErrUpdateTruncated
	}
	binary.BigEndian.PutUint16(dst[0:2], uint16(len(withdrawn))) //nolint:gosec // bounded by UPDATE max size
	off := 2
	off += copy(dst[off:], withdrawn)
	attrLenPos := off
	off += 2
	attrStart := off

	switch sec {
	case drainSecWithdrawn:
		// Withdrawals carry no path attributes.
	case drainSecMPUnreach:
		n, err := writeMPAttrTLV(dst[off:], attribute.AttrMPUnreachNLRI, mpPrefix, nlriData)
		if err != nil {
			return 0, err
		}
		off += n
	case drainSecMPReach:
		// RFC 7606 Section 5.1: MP_REACH_NLRI first, followed by base attributes.
		n, err := writeMPAttrTLV(dst[off:], attribute.AttrMPReachNLRI, mpPrefix, nlriData)
		if err != nil {
			return 0, err
		}
		off += n
		baseLen := nonMPAttrsLen(origAttrs)
		if len(dst)-off < baseLen {
			return 0, wire.ErrUpdateTruncated
		}
		off += copyNonMPAttrs(dst[off:], origAttrs)
	case drainSecNLRI:
		baseLen := nonMPAttrsLen(origAttrs)
		if len(dst)-off < baseLen {
			return 0, wire.ErrUpdateTruncated
		}
		off += copyNonMPAttrs(dst[off:], origAttrs)
	case drainSecCount:
		panic("BUG: reactor: invalid drainSectionKind")
	default:
		panic("BUG: reactor: invalid drainSectionKind")
	}

	binary.BigEndian.PutUint16(dst[attrLenPos:attrLenPos+2], uint16(off-attrStart)) //nolint:gosec // bounded by UPDATE max size
	if len(dst)-off < len(nlri) {
		return 0, wire.ErrUpdateTruncated
	}
	off += copy(dst[off:], nlri)
	return off, nil
}

// buildRemainderBody constructs an UPDATE body carrying the subset of sections
// marked in include from u.
func buildRemainderBody(dst []byte, u *message.Update, include [drainSecCount]bool, mpUnreachRaw, mpReachRaw []byte) (int, error) {
	return buildRemainderBodyWithOverride(dst, u, include, drainSecCount, nil, nil, mpUnreachRaw, mpReachRaw)
}

// buildRemainderBodyWithOverride constructs an UPDATE body carrying the subset
// of sections marked in include, substituting overrideNLRI for overrideSec when
// overrideSec < drainSecCount.
func buildRemainderBodyWithOverride(
	dst []byte,
	u *message.Update,
	include [drainSecCount]bool,
	overrideSec drainSectionKind,
	overrideMPPrefix, overrideNLRI []byte,
	mpUnreachRaw, mpReachRaw []byte,
) (int, error) {
	var withdrawn []byte
	if include[drainSecWithdrawn] {
		if overrideSec == drainSecWithdrawn {
			withdrawn = overrideNLRI
		} else {
			withdrawn = u.WithdrawnRoutes
		}
	}
	var nlri []byte
	if include[drainSecNLRI] {
		if overrideSec == drainSecNLRI {
			nlri = overrideNLRI
		} else {
			nlri = u.NLRI
		}
	}
	if len(dst) < 4+len(withdrawn) {
		return 0, wire.ErrUpdateTruncated
	}
	binary.BigEndian.PutUint16(dst[0:2], uint16(len(withdrawn))) //nolint:gosec // bounded by UPDATE max size
	off := 2
	off += copy(dst[off:], withdrawn)
	attrLenPos := off
	off += 2
	attrStart := off

	// RFC 7606 Section 5.1: place MP attributes before base attributes.
	if include[drainSecMPUnreach] {
		if overrideSec == drainSecMPUnreach {
			n, err := writeMPAttrTLV(dst[off:], attribute.AttrMPUnreachNLRI, overrideMPPrefix, overrideNLRI)
			if err != nil {
				return 0, err
			}
			off += n
		} else {
			if len(dst)-off < len(mpUnreachRaw) {
				return 0, wire.ErrUpdateTruncated
			}
			off += copy(dst[off:], mpUnreachRaw)
		}
	}
	if include[drainSecMPReach] {
		if overrideSec == drainSecMPReach {
			n, err := writeMPAttrTLV(dst[off:], attribute.AttrMPReachNLRI, overrideMPPrefix, overrideNLRI)
			if err != nil {
				return 0, err
			}
			off += n
		} else {
			if len(dst)-off < len(mpReachRaw) {
				return 0, wire.ErrUpdateTruncated
			}
			off += copy(dst[off:], mpReachRaw)
		}
	}
	if include[drainSecMPReach] || include[drainSecNLRI] {
		baseLen := nonMPAttrsLen(u.PathAttributes)
		if len(dst)-off < baseLen {
			return 0, wire.ErrUpdateTruncated
		}
		off += copyNonMPAttrs(dst[off:], u.PathAttributes)
	}

	binary.BigEndian.PutUint16(dst[attrLenPos:attrLenPos+2], uint16(off-attrStart)) //nolint:gosec // bounded by UPDATE max size
	if len(dst)-off < len(nlri) {
		return 0, wire.ErrUpdateTruncated
	}
	off += copy(dst[off:], nlri)
	return off, nil
}
