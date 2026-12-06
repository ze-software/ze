// Design: docs/architecture/bgp/interface-event-reactions.md -- per-peer coalescing IPv6 next-hop re-advertisement
// RFC: standards/rfc/short/rfc2545.md -- Section 3 link-local next-hop inclusion condition
// RFC: standards/rfc/short/rfc4659.md -- Section 3.2.1.1 VPN-IPv6 peer-only link-local condition
// RFC: standards/rfc/short/rfc8950.md -- Section 4 Extended Next Hop IPv4-with-IPv6 eligibility
// Related: peer_forward_facts.go -- ordered link-scope publication and effectiveLinkScopeChanged
// Related: peer_static_wire.go -- readvertiseStaticRoutesForFamily
// Related: readvertise_diagnostic.go -- CodeDoctorBGPNextHopReadvertise runtime doctor warning
// Related: policy_reload.go -- beginPolicyReplay, endPolicyReplay, flushPolicyReplay, policyReplayOwners
package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	defaultReadvertiseCooldown = time.Second
	readvertiseBarrierBudget   = 2 * time.Second
	readvertisePassTimeout     = 30 * time.Second

	readvertiseReceiveStoreFix         = "bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }"
	readvertiseReceiveStoreUnavailable = "receive store unavailable for next-hop re-advertisement"
	readvertiseStatusDone              = "done"
	readvertiseArgOwner                = "owner"
	readvertiseArgSession              = "session"
	readvertiseArgFamily               = "family"
)

var (
	sampleIPv6GlobalNextHop        = netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1})
	errReadvertiseStoreChanged     = errors.New("receive store changed during next-hop re-advertisement")
	errReadvertiseStoreDisappeared = errors.New("receive store disappeared during next-hop re-advertisement")
	errReadvertiseProgressUncover  = errors.New("receive store source progress did not cover captured live cuts")
)

type readvertiseSourceSnapshot struct {
	peer    *Peer
	address netip.Addr
	owner   uint64
	connID  uint64
	cut     receivePublicationCut
}

type retiredSourceKey struct {
	owner  uint64
	connID uint64
}

type readvertiseReplayKey struct {
	sourcePeer string
	family     string
	nlriHex    string
	pathID     uint32
}

// readvertiseCooldownDuration returns this peer's per-pass cooldown interval,
// defaulting to defaultReadvertiseCooldown (1 s) when unset.
func (p *Peer) readvertiseCooldownDuration() time.Duration {
	if p == nil {
		return defaultReadvertiseCooldown
	}
	if p.readvertiseCooldown > 0 {
		return p.readvertiseCooldown
	}
	return defaultReadvertiseCooldown
}

func (p *Peer) readvertiseStopping() bool {
	if p.stopping.Load() {
		return true
	}
	if p.reactor == nil {
		return false
	}
	p.reactor.mu.RLock()
	stopping := p.reactor.stopping
	p.reactor.mu.RUnlock()
	return stopping
}

// readvertiseWorker runs this peer's long-lived coalescing re-advertisement
// goroutine (1A burst coalescing): started in Peer.StartWithContext on p.wg,
// exited on ctx cancellation or peer/reactor stop.
//
// When idle, the first effective wake runs immediately (0 ms settle delay).
// After each pass completes, a per-peer cooldown timer collapses arbitrary
// bursts of wakes into at most one trailing pass when the cooldown expires.
func (p *Peer) readvertiseWorker(ctx context.Context) {
	defer p.wg.Done()

	// Intentional infinite loop: exits when ctx is canceled or the peer stops.
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.readvertiseWake:
		}
		if p.readvertiseStopping() {
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.runReadvertisePass(ctx)

		for {
			trailing, alive := p.waitReadvertiseCooldown(ctx)
			if !alive {
				return
			}
			if !trailing {
				break
			}
			if p.readvertiseStopping() {
				return
			}
			if ctx.Err() != nil {
				return
			}
			p.runReadvertisePass(ctx)
		}
	}
}

// waitReadvertiseCooldown waits out one cooldown interval while collapsing any
// wakes arriving during the interval into trailing=true. Always stops its timer
// on return.
func (p *Peer) waitReadvertiseCooldown(ctx context.Context) (trailing, alive bool) {
	clk := p.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	timer := clk.NewTimer(p.readvertiseCooldownDuration())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return false, false
		case <-p.readvertiseWake:
			trailing = true
		case <-timer.C():
			select {
			case <-p.readvertiseWake:
				trailing = true
			default:
			}
			if ctx.Err() != nil {
				return false, false
			}
			return trailing, true
		}
	}
}

// candidateReadvertiseFamilies returns the session's negotiated address
// families that can carry an IPv6 next hop toward this peer, sorted ascending
// by (AFI, SAFI) for deterministic processing.
//
// RFC 2545 Section 3 governs IPv6 next-hop encoding; RFC 4659 Section 3.2.1.1
// governs VPN-IPv6; RFC 8950 Section 4 states: "A BGP speaker MUST only
// advertise the IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if
// the BGP speaker has first ascertained via the BGP Capability Advertisement
// that the BGP peer supports the Extended Next Hop Encoding capability for the
// relevant AFI/SAFI pair." Families with NeedsNextHop() == false and native
// IPv4 families without negotiated RFC 8950 IPv6 Extended Next Hop are
// excluded.
func (p *Peer) candidateReadvertiseFamilies(session *Session) []family.Family {
	nc := p.negotiated.Load()
	if nc == nil {
		return nil
	}
	negotiated := nc.Families()
	if len(negotiated) == 0 {
		return nil
	}
	out := make([]family.Family, 0, len(negotiated))
	for _, fam := range negotiated {
		if p.familyCanCarryIPv6NextHop(session, fam) {
			out = append(out, fam)
		}
	}
	return out
}

func (p *Peer) extendedNextHopIPv6(session *Session, fam family.Family) bool {
	if sendCtx := p.sendCtx.Load(); sendCtx != nil {
		if sendCtx.ExtendedNextHopFor(fam) == family.AFIIPv6 {
			return true
		}
	}
	if session != nil && session.negotiated != nil {
		if session.negotiated.ExtendedNextHopAFI(fam) == capability.AFIIPv6 {
			return true
		}
	}
	return false
}

func (p *Peer) familyCanCarryIPv6NextHop(session *Session, fam family.Family) bool {
	if !fam.NeedsNextHop() {
		return false
	}
	profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
	v6Octets := profile.NextHopOctets(sampleIPv6GlobalNextHop)
	if fam.AFI == family.AFIIPv4 {
		if profile.ExtendedIPv6 && !p.extendedNextHopIPv6(session, fam) {
			return false
		}
		return len(profile.Lengths) > 0 && profile.AdmitsNextHopOctets(v6Octets)
	}
	if fam.AFI == family.AFIIPv6 {
		return len(profile.Lengths) == 0 || profile.AdmitsNextHopOctets(v6Octets)
	}
	return len(profile.Lengths) > 0 && profile.AdmitsNextHopOctets(v6Octets)
}

// runReadvertisePass executes one bounded IPv6 next-hop re-advertisement pass
// for this peer on its currently captured established session.
//
// RFC 2545 Section 3: "The link-local address shall be included in the Next Hop
// field if and only if the BGP speaker shares a common subnet with the entity
// identified by the global IPv6 address carried in the Network Address of Next
// Hop field and the peer the route is being advertised to."
func (p *Peer) runReadvertisePass(ctx context.Context) {
	if hook := p.readvertisePassHook.Load(); hook != nil {
		(*hook)(ctx)
		return
	}
	p.readvertiseAllFamilies.Swap(false)

	if p.readvertiseStopping() {
		return
	}
	r := p.reactor
	if r == nil {
		return
	}
	session := p.currentSession()
	if session == nil {
		return
	}
	if p.State() != PeerStateEstablished {
		return
	}
	destOwner := p.sourceOwner
	if destOwner == 0 {
		return
	}
	destSession := session.initialReplay.Load()
	if destSession == 0 {
		return
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return
	}

	families := p.candidateReadvertiseFamilies(session)
	if len(families) == 0 {
		p.clearReadvertiseWarning()
		return
	}

	passCtx, cancel := context.WithTimeout(ctx, readvertisePassTimeout)
	defer cancel()

	ownerStr := textbuf.StringUint(destOwner)
	sessionStr := textbuf.StringUint(destSession)

	if p.ordinarySelectedExport() {
		p.runOrdinaryReadvertisePass(ctx, passCtx, session, nc, families, ownerStr, sessionStr)
		return
	}
	p.runExplicitReadvertisePass(ctx, passCtx, session, nc, families, ownerStr, sessionStr)
}

// runOrdinaryReadvertisePass orchestrates a condition-flip pass toward an
// ordinary selecting destination: per candidate family it runs the static pass,
// default-originate, direct-row refeed-local, drains applied events on the
// authenticated ordinary owner, and dispatches refresh-selected so the refresh
// bracket carries every writer of the family. Never falls back to
// OnPeerExportPolicy.
func (p *Peer) runOrdinaryReadvertisePass(ctx, passCtx context.Context, session *Session, nc *NegotiatedCapabilities, families []family.Family, ownerStr, sessionStr string) {
	proc, _, snapshot, err := p.authenticatedOrdinaryOwner(session)
	if err != nil {
		if errors.Is(err, errRecoveryDestinationClosed) {
			return
		}
		if p.currentSession() != session {
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.raiseReadvertiseWarning(err.Error(), defaultReadvertiseDiagFix)
		return
	}

	r := p.reactor
	refreshCmd := r.api.Dispatcher().Registry().Lookup(ribevents.RefreshSelectedCommand)
	if refreshCmd == nil {
		p.raiseReadvertiseWarning("ordinary selecting owner does not register "+ribevents.RefreshSelectedCommand, defaultReadvertiseDiagFix)
		return
	}
	if refreshCmd.Process != proc {
		p.raiseReadvertiseWarning(ribevents.RefreshSelectedCommand+" is not held by this destination's authenticated ordinary owner", defaultReadvertiseDiagFix)
		return
	}
	if !proc.Running() {
		p.raiseReadvertiseWarning("ordinary selecting owner process is not running", defaultReadvertiseDiagFix)
		return
	}

	for _, fam := range families {
		if p.currentSession() != session {
			return
		}
		if p.selectedOwnerSnapshot() != snapshot {
			return
		}
		if passCtx.Err() != nil {
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("next-hop re-advertisement pass timed out", defaultReadvertiseDiagFix)
			return
		}

		// Step 1a: configured static routes of this family only.
		p.readvertiseStaticRoutesForFamily(passCtx, session, fam)

		// Step 1b: default-originate for this family only.
		p.sendDefaultOriginateRoutesForFamily(passCtx, session, nc, fam)

		// Step 1c: direct local rows of this family before the refresh bracket.
		if err := p.runRefeedLocalIfAvailable(passCtx, session, ownerStr, sessionStr, fam); err != nil {
			if errors.Is(err, errRecoveryDestinationClosed) {
				return
			}
			if p.currentSession() != session {
				return
			}
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("refeed-local failed for "+fam.String()+": "+err.Error(), defaultReadvertiseDiagFix)
			return
		}

		if p.currentSession() != session {
			return
		}
		if p.selectedOwnerSnapshot() != snapshot {
			return
		}

		// Step 2: mandatory applied-event barrier before starting the refresh bracket.
		if err := p.drainProcessEventsApplied(passCtx, proc); err != nil {
			if p.currentSession() != session {
				return
			}
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("ordinary selecting owner did not apply sent events before refresh for "+fam.String()+": "+err.Error(), defaultReadvertiseDiagFix)
			return
		}

		curRefresh := r.api.Dispatcher().Registry().Lookup(ribevents.RefreshSelectedCommand)
		if curRefresh == nil {
			if p.currentSession() != session {
				return
			}
			p.raiseReadvertiseWarning(ribevents.RefreshSelectedCommand+" owner changed before refresh dispatch", defaultReadvertiseDiagFix)
			return
		}
		if curRefresh.Process != proc {
			if p.currentSession() != session {
				return
			}
			p.raiseReadvertiseWarning(ribevents.RefreshSelectedCommand+" owner changed before refresh dispatch", defaultReadvertiseDiagFix)
			return
		}
		if p.currentSession() != session {
			return
		}
		if p.selectedOwnerSnapshot() != snapshot {
			return
		}

		// Step 3: settled selected refresh for this family.
		if err := p.dispatchBoundFamilyCommand(passCtx, session, ribevents.RefreshSelectedCommand, ownerStr, sessionStr, fam); err != nil {
			if errors.Is(err, errRecoveryDestinationClosed) {
				return
			}
			if p.currentSession() != session {
				return
			}
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("refresh-selected failed for "+fam.String()+": "+err.Error(), defaultReadvertiseDiagFix)
			return
		}
	}

	if p.currentSession() == session && p.selectedOwnerSnapshot() == snapshot {
		p.clearReadvertiseWarning()
	}
}

// runExplicitReadvertisePass orchestrates a condition-flip pass toward a
// non-ordinary / explicit-role / direct-origin destination: runs local rails
// per candidate family, then raises the destination replay hold before
// capturing live source cuts, drains source publication and receive-store
// application under one 2 s budget, verifies source progress, relays family
// pages through policyReplayOwners, and flushes replay work under passCtx
// before releasing the hold.
func (p *Peer) runExplicitReadvertisePass(ctx, passCtx context.Context, session *Session, nc *NegotiatedCapabilities, families []family.Family, ownerStr, sessionStr string) {
	r := p.reactor

	// 1. Local rails per candidate family.
	for _, fam := range families {
		if p.currentSession() != session {
			return
		}
		if passCtx.Err() != nil {
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("next-hop re-advertisement pass timed out", defaultReadvertiseDiagFix)
			return
		}
		p.readvertiseStaticRoutesForFamily(passCtx, session, fam)
		p.sendDefaultOriginateRoutesForFamily(passCtx, session, nc, fam)
		if r.DeliveryGraph().PeerRIBFromDisabledAddr(p.addrString) {
			if err := p.rebuildDirectOriginsForFamily(passCtx, session, nc, fam); err != nil {
				if errors.Is(err, errRecoveryDestinationClosed) {
					return
				}
				if p.currentSession() != session {
					return
				}
				if ctx.Err() != nil {
					return
				}
				p.raiseReadvertiseWarning("direct-origin rebuild failed for "+fam.String()+": "+err.Error(), defaultReadvertiseDiagFix)
				return
			}
		} else if err := p.runRefeedLocalIfAvailable(passCtx, session, ownerStr, sessionStr, fam); err != nil {
			if errors.Is(err, errRecoveryDestinationClosed) {
				return
			}
			if p.currentSession() != session {
				return
			}
			if ctx.Err() != nil {
				return
			}
			p.raiseReadvertiseWarning("refeed-local failed for "+fam.String()+": "+err.Error(), defaultReadvertiseDiagFix)
			return
		}
	}

	if p.currentSession() != session {
		return
	}
	if r.api == nil {
		p.clearReadvertiseWarning()
		return
	}

	// 2. Learned routes via explicit-role replay owners.
	owners := p.policyReplayOwners()
	if len(owners) == 0 {
		if p.currentSession() == session {
			p.clearReadvertiseWarning()
		}
		return
	}

	receiveStore := r.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
	if receiveStore == nil {
		p.raiseReadvertiseWarning(readvertiseReceiveStoreUnavailable, readvertiseReceiveStoreFix)
		return
	}
	storeProc := receiveStore.Process
	if storeProc == nil {
		p.raiseReadvertiseWarning(readvertiseReceiveStoreUnavailable, readvertiseReceiveStoreFix)
		return
	}
	if !storeProc.Running() {
		p.raiseReadvertiseWarning(readvertiseReceiveStoreUnavailable, readvertiseReceiveStoreFix)
		return
	}

	// B1 hold-before-cut: raise the destination live-forward hold BEFORE
	// capturing per-source receive cuts or reading retained store pages.
	p.beginPolicyReplay(session)
	defer p.endPolicyReplay()

	sources := r.snapshotLiveReadvertiseSources(p)
	retired, barrierErr := p.waitReadvertiseReceiveBarrier(passCtx, session, storeProc, owners[0], sources)
	if barrierErr != nil {
		if errors.Is(barrierErr, errRecoveryDestinationClosed) {
			return
		}
		if p.currentSession() != session {
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.raiseReadvertiseWarning(barrierErr.Error(), defaultReadvertiseDiagFix)
		return
	}

	curStore := r.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
	if curStore == nil {
		if p.currentSession() == session {
			p.raiseReadvertiseWarning(errReadvertiseStoreDisappeared.Error(), readvertiseReceiveStoreFix)
		}
		return
	}
	if curStore.Process != storeProc {
		if p.currentSession() == session {
			p.raiseReadvertiseWarning(errReadvertiseStoreChanged.Error(), defaultReadvertiseDiagFix)
		}
		return
	}
	if p.currentSession() != session {
		return
	}

	adapter := &reactorAPIAdapter{r: r}
	seen := make(map[readvertiseReplayKey]struct{})
	var relayErr error
	for _, fam := range families {
		for _, owner := range owners {
			dispatchForOwner := func(dispatchCtx context.Context, command string, args ...string) (string, json.RawMessage, error) {
				cur := r.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
				if cur == nil {
					return "", nil, errReadvertiseStoreDisappeared
				}
				if cur.Process != storeProc {
					return "", nil, errReadvertiseStoreChanged
				}
				return r.dispatchReadvertiseCommand(dispatchCtx, owner, command, args...)
			}
			relayForOwner := func(_ context.Context, _ string, routes []rpc.StoredRoute) error {
				if p.currentSession() != session {
					return errRecoveryDestinationClosed
				}
				batch := make([]rpc.StoredRoute, 0, len(routes))
				for _, rt := range routes {
					if rt.SourceOwner != 0 && rt.SourceConnectionID != 0 {
						if _, skip := retired[retiredSourceKey{owner: rt.SourceOwner, connID: rt.SourceConnectionID}]; skip {
							continue
						}
					}
					if len(owners) > 1 {
						k := readvertiseReplayKey{
							sourcePeer: rt.SourcePeer,
							family:     rt.Family,
							nlriHex:    rt.NLRIHex,
							pathID:     rt.PathID,
						}
						if _, dup := seen[k]; dup {
							continue
						}
						seen[k] = struct{}{}
					}
					rt.InitialUpdate = true
					batch = append(batch, rt)
				}
				if len(batch) == 0 {
					return nil
				}
				return adapter.RelayStoredRoute(p.Settings().Address, batch, owner)
			}
			if _, err := ribevents.RelayReplayFamily(passCtx, dispatchForOwner, relayForOwner, p.addrString, fam, ""); err != nil {
				relayErr = err
				break
			}
		}
		if relayErr != nil {
			break
		}
	}

	// Flush all replayed items under passCtx (NOT the 2 s barrier budget)
	// BEFORE defer p.endPolicyReplay() releases the live-forward hold.
	flushErr := p.flushPolicyReplay(passCtx, session)
	combinedErr := errors.Join(relayErr, flushErr)
	if combinedErr != nil {
		if errors.Is(combinedErr, errRecoveryDestinationClosed) {
			return
		}
		if p.currentSession() != session {
			return
		}
		if ctx.Err() != nil {
			return
		}
		p.raiseReadvertiseWarning(combinedErr.Error(), defaultReadvertiseDiagFix)
		return
	}
	if p.currentSession() == session {
		p.clearReadvertiseWarning()
	}
}

func (r *Reactor) snapshotLiveReadvertiseSources(dest *Peer) []readvertiseSourceSnapshot {
	r.mu.RLock()
	sources := make([]readvertiseSourceSnapshot, 0, len(r.peers))
	for _, src := range r.peers {
		if src == dest {
			continue
		}
		if src.State() != PeerStateEstablished {
			continue
		}
		srcSession := src.currentSession()
		sources = append(sources, readvertiseSourceSnapshot{
			peer:    src,
			address: src.Settings().Address,
			owner:   src.sourceOwner,
			connID:  connectionIDOf(srcSession),
			cut:     src.receiveCut(),
		})
	}
	r.mu.RUnlock()
	return sources
}

// waitReadvertiseReceiveBarrier waits under one shared readvertiseBarrierBudget
// (2 s) for every live source's receive publication to reach its cut, for the
// pinned receive store to apply queued events, and for the store's
// source-progress projection to cover all surviving nonzero cuts. Sources that
// end or fail during the barrier are recorded in retired and excluded from
// replay rather than blocking the pass.
func (p *Peer) waitReadvertiseReceiveBarrier(passCtx context.Context, session *Session, storeProc *process.Process, sender plugin.Sender, sources []readvertiseSourceSnapshot) (map[retiredSourceKey]struct{}, error) {
	barrierCtx, barrierCancel := context.WithTimeout(passCtx, readvertiseBarrierBudget)
	defer barrierCancel()

	retired := make(map[retiredSourceKey]struct{})
	progressSources := make([]ribevents.ReplaySource, 0, len(sources))
	for _, src := range sources {
		waitErr := src.cut.wait(barrierCtx)
		ended := src.cut.state(src.peer) != receiveCutCurrent ||
			errors.Is(waitErr, errReceivePublicationStopped) ||
			errors.Is(waitErr, errReceivePublicationFailed)
		if ended {
			if src.owner != 0 && src.connID != 0 {
				retired[retiredSourceKey{owner: src.owner, connID: src.connID}] = struct{}{}
			}
			continue
		}
		if waitErr != nil {
			return nil, waitErr
		}
		if src.cut.messageID != 0 && src.owner != 0 && src.connID != 0 {
			progressSources = append(progressSources, ribevents.ReplaySource{
				Address:      src.address,
				PeerOwner:    src.owner,
				ConnectionID: src.connID,
				MessageID:    src.cut.messageID,
			})
		}
	}

	if err := storeProc.DrainEventsApplied(barrierCtx); err != nil {
		return nil, err
	}

	r := p.reactor
	cur := r.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
	if cur == nil {
		return nil, errReadvertiseStoreDisappeared
	}
	if cur.Process != storeProc {
		return nil, errReadvertiseStoreChanged
	}
	if p.currentSession() != session {
		return nil, errRecoveryDestinationClosed
	}

	if len(progressSources) == 0 {
		return retired, nil
	}

	storeDispatch := func(dispatchCtx context.Context, command string, args ...string) (string, json.RawMessage, error) {
		return r.dispatchReadvertiseCommand(dispatchCtx, sender, command, args...)
	}
	covered, err := ribevents.ReadReplaySourceProgress(barrierCtx, storeDispatch, p.addrString, progressSources)
	if err != nil {
		return nil, err
	}
	if covered {
		return retired, nil
	}

	// Re-check whether any source retired between cut.wait and source-progress.
	liveProgress := make([]ribevents.ReplaySource, 0, len(progressSources))
	for _, src := range sources {
		if src.cut.state(src.peer) != receiveCutCurrent {
			if src.owner != 0 && src.connID != 0 {
				retired[retiredSourceKey{owner: src.owner, connID: src.connID}] = struct{}{}
			}
			continue
		}
		if src.cut.messageID != 0 && src.owner != 0 && src.connID != 0 {
			liveProgress = append(liveProgress, ribevents.ReplaySource{
				Address:      src.address,
				PeerOwner:    src.owner,
				ConnectionID: src.connID,
				MessageID:    src.cut.messageID,
			})
		}
	}
	if len(liveProgress) == len(progressSources) {
		return nil, errReadvertiseProgressUncover
	}
	if len(liveProgress) == 0 {
		return retired, nil
	}
	covered, err = ribevents.ReadReplaySourceProgress(barrierCtx, storeDispatch, p.addrString, liveProgress)
	if err != nil {
		return nil, err
	}
	if !covered {
		return nil, errReadvertiseProgressUncover
	}
	return retired, nil
}

func (p *Peer) drainProcessEventsApplied(passCtx context.Context, proc *process.Process) error {
	drainCtx, drainCancel := context.WithTimeout(passCtx, readvertiseBarrierBudget)
	defer drainCancel()
	return proc.DrainEventsApplied(drainCtx)
}

func (p *Peer) runRefeedLocalIfAvailable(passCtx context.Context, session *Session, ownerStr, sessionStr string, fam family.Family) error {
	r := p.reactor
	// refuse-by-default: guards Peer.runReadvertisePass -- a standalone peer without a reactor or API server has no bgp-rib process holding direct local rows
	if r == nil {
		return nil
	}
	// refuse-by-default: guards Peer.runReadvertisePass -- a standalone peer without an API server has no bgp-rib process holding direct local rows
	if r.api == nil {
		return nil
	}
	refeedCmd := r.api.Dispatcher().Registry().Lookup(ribevents.RefeedLocalCommand)
	// refuse-by-default: guards Peer.runReadvertisePass -- bgp-rib refeed-local is optional when bgp-rib is not loaded, so an unregistered command has no direct local rows to rebuild
	if refeedCmd == nil {
		return nil
	}
	// refuse-by-default: guards Peer.runReadvertisePass -- an unattached or stopped bgp-rib process cannot serve direct local row rebuilds
	if refeedCmd.Process == nil {
		return nil
	}
	// refuse-by-default: guards Peer.runReadvertisePass -- a stopped bgp-rib process cannot serve direct local row rebuilds
	if !refeedCmd.Process.Running() {
		return nil
	}
	return p.dispatchBoundFamilyCommand(passCtx, session, ribevents.RefeedLocalCommand, ownerStr, sessionStr, fam)
}

// rebuildDirectOriginsForFamily rebuilds standing direct-origin rows of fam
// for a peer with `rib from disable` on a condition-flip re-advertisement pass
// (C-14). Each populated slot carries its stored sent receipt with ReplayNone
// so the slot keeps its owner and advances its revision; empty slots are
// written fresh.
func (p *Peer) rebuildDirectOriginsForFamily(passCtx context.Context, session *Session, nc *NegotiatedCapabilities, fam family.Family) error {
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	if p.reactor == nil {
		return nil
	}
	entries := p.reactor.directOrigins.snapshotPeer(p, fam)
	if len(entries) == 0 {
		return nil
	}
	_, _, err := p.sendDirectOriginEntries(passCtx, session, nc, entries, true, bgptypes.ReplayNone)
	return err
}

func (p *Peer) dispatchBoundFamilyCommand(ctx context.Context, session *Session, command, ownerStr, sessionStr string, fam family.Family, extraArgs ...string) error {
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	args := make([]string, 0, 7+len(extraArgs))
	args = append(args, p.addrString, readvertiseArgOwner, ownerStr, readvertiseArgSession, sessionStr, readvertiseArgFamily, fam.String())
	args = append(args, extraArgs...)
	status, _, err := p.reactor.dispatchReadvertiseCommand(ctx, plugin.Sender{}, command, args...)
	if err != nil {
		return err
	}
	if status != readvertiseStatusDone {
		var tb textbuf.Buffer
		tb.Str(command).Str(" for ").Str(p.addrString).Str(" answered status ").Str(status)
		return errors.New(tb.String())
	}
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	return nil
}

func (r *Reactor) dispatchReadvertiseCommand(ctx context.Context, sender plugin.Sender, command string, args ...string) (string, json.RawMessage, error) {
	request := &pluginserver.CommandContext{Server: r.api, RequestContext: ctx, Sender: sender}
	response, err := r.api.Dispatcher().ForwardToPlugin(request, command, args, "*")
	if err != nil {
		return "", nil, err
	}
	if response == nil {
		return "", nil, errors.New(command + " returned no answer")
	}
	if response.Error != "" {
		return "", nil, errors.New(response.Error)
	}
	data, err := json.Marshal(response.Data)
	if err != nil {
		return "", nil, err
	}
	return response.Status, data, nil
}
