// Design: docs/architecture/bgp/interface-event-reactions.md -- per-peer coalescing IPv6 next-hop re-advertisement
// RFC: standards/rfc/short/rfc2545.md -- Section 3 link-local next-hop inclusion condition
// RFC: standards/rfc/short/rfc4659.md -- Section 3.2.1.1 VPN-IPv6 peer-only link-local condition
// RFC: standards/rfc/short/rfc8950.md -- Section 4 Extended Next Hop IPv4-with-IPv6 eligibility
// Related: peer_forward_facts.go -- ordered link-scope publication and effectiveLinkScopeChanged
// Related: peer_static_wire.go -- readvertiseStaticRoutesForFamily
// Related: readvertise_diagnostic.go -- CodeDoctorBGPNextHopReadvertise runtime doctor warning
// Related: policy_reload.go -- beginPolicyReplay, endPolicyReplay, flushPolicyReplay, policyReplayOwners
// Related: policy_reload_relay.go -- policyReloadWalk, the relay of a page by the state of each route's source
package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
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
	nlri       string // the NLRI octets
	pathID     uint32
}

func readvertiseKeyOf(route *rpc.StoredRoute) readvertiseReplayKey {
	return readvertiseReplayKey{sourcePeer: route.SourcePeer, family: route.Family,
		nlri: string(route.NLRI), pathID: route.PathID}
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
//
// The same goroutine repeats the lookup of the route to the peer (senderRecheck),
// on a cooldown of its own, so neither kind of work waits for the other's cooldown.
// Each does wait for the other's run: a pass takes at most readvertisePassTimeout,
// and a recheck takes one route lookup and the ROUTE-REFRESH writes it owes.
//
// It also sends what a refused route had displaced (giveBackDisplaced), at once
// and during the cooldown too: the peer already has the withdrawal. The RIB
// answers each run of one family within readvertiseBarrierBudget.
//
// It also answers a refresh of a `rib from disable` peer that waited for the
// End-of-RIB (answerPostponedRefreshes), at once and during the cooldown too.
func (p *Peer) readvertiseWorker(ctx context.Context) {
	defer p.wg.Done()
	recheck := senderRecheck{peer: p, wake: p.refreshWake}
	defer recheck.stop()

	// Intentional infinite loop: exits when ctx is canceled or the peer stops.
	for {
		select {
		case <-ctx.Done():
			return
		case <-recheck.wake:
			recheck.run()
			continue
		case <-recheck.cooled():
			recheck.rearm()
			continue
		case <-p.adjOut.giveBackWake:
			p.giveBackDisplaced(ctx)
			continue
		case <-p.postponedRefreshWake:
			p.answerPostponedRefreshes(ctx)
			continue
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
			trailing, alive := p.waitReadvertiseCooldown(ctx, &recheck)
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
// on return. The route recheck keeps running meanwhile.
func (p *Peer) waitReadvertiseCooldown(ctx context.Context, recheck *senderRecheck) (trailing, alive bool) {
	timer := p.newReadvertiseTimer()
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return false, false
		case <-recheck.wake:
			recheck.run()
		case <-recheck.cooled():
			recheck.rearm()
		case <-p.adjOut.giveBackWake:
			p.giveBackDisplaced(ctx)
		case <-p.postponedRefreshWake:
			p.answerPostponedRefreshes(ctx)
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

// newReadvertiseTimer arms one cooldown interval on the peer's clock. The caller
// MUST stop it.
func (p *Peer) newReadvertiseTimer() clock.Timer {
	clk := p.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	return clk.NewTimer(p.readvertiseCooldownDuration())
}

// senderRecheck runs recheckSender on the readvertise worker, at most once per
// cooldown: a peer that keeps sending routes Ze refuses wakes it for each UPDATE.
// The first wake runs at once. One that arrives during the cooldown stays in the
// channel, whose capacity is one, and runs when the cooldown ends. Only the
// worker uses it.
type senderRecheck struct {
	peer *Peer
	// wake is Peer.refreshWake, or nil while the cooldown runs. A nil channel
	// never delivers, so the pending wake waits where it is.
	wake <-chan struct{}
	// timer is the running cooldown, nil when there is none.
	timer clock.Timer
}

// cooled answers the channel that delivers when the cooldown ends. With no
// cooldown running it is nil, which never delivers.
func (c *senderRecheck) cooled() <-chan time.Time {
	if c.timer == nil {
		return nil
	}
	return c.timer.C()
}

// run rechecks the peer and starts the cooldown. A recheck that could not read the
// route leaves a wake for the next one.
func (c *senderRecheck) run() {
	c.wake = nil
	if again := c.peer.recheckSender(); again {
		c.peer.wakeSenderRecheck()
	}
	c.timer = c.peer.newReadvertiseTimer()
}

// rearm takes wakes again. It MUST be called when cooled delivered.
func (c *senderRecheck) rearm() {
	c.timer = nil
	c.wake = c.peer.refreshWake
}

func (c *senderRecheck) stop() {
	if c.timer != nil {
		c.timer.Stop()
	}
}

// wakeSenderRecheck asks this peer's readvertise worker to look up the route to
// the peer again and to send the ROUTE-REFRESH requests its session then owes. It
// never blocks, so the address watch and the UPDATE path may call it. Safe for
// concurrent use.
func (p *Peer) wakeSenderRecheck() {
	select {
	case p.refreshWake <- struct{}{}:
	default: // One wake is pending; it reads the session when it runs.
	}
}

// recheckSender reads the route to the peer again, then asks the peer for the
// routes whose judgement that can change. It answers true when the route could not
// be read and the caller MUST run it again. It runs on the readvertise worker: the
// lookup asks the kernel, and the write can block on the socket.
func (p *Peer) recheckSender() (again bool) {
	if p.readvertiseStopping() {
		return false
	}
	session := p.currentSession()
	if session == nil {
		return false
	}
	unjudged := session.readSenderDistance()
	p.sendOwedRouteRefresh(session, unjudged)
	return session.routeLookupOwed.Load()
}

// sendOwedRouteRefresh asks the peer, on session, for two kinds of routes. Those
// Ze refused and would keep now (refuseOffLinkRoutes): Ze holds no copy of a
// refused route, so only the peer can supply it. And those Ze kept under a route to
// the peer that refuses more now, to judge them as the peer sends them again: the
// families in which Ze kept a route with a Link-Local next hop alone
// (Session.keepLinkLocalRoute). A peer whose routes all have a Global is asked for
// nothing. When unjudged is true Ze looked at no next hop before, so it asks for
// every family that can carry an IPv6 next hop.
//
// RFC 4271 Section 9.1.2: "If the NEXT_HOP attribute of a BGP route depicts an
// address that is not resolvable, or if it would become unresolvable if the route
// was installed in the routing table, the BGP route MUST be excluded from the
// Phase 2 decision function."
func (p *Peer) sendOwedRouteRefresh(session *Session, unjudged bool) {
	var rejudge []family.Family
	// Before the session is Established it has accepted no route.
	if unjudged && p.State() == PeerStateEstablished {
		rejudge = p.candidateReadvertiseFamilies(session)
	}
	families := session.takeOffLinkRefresh(rejudge)
	if len(families) == 0 {
		return
	}
	neg, err := p.sessionNegotiated(session)
	if err == nil {
		err = p.requestRouteRefresh(neg, families, session.sendRouteRefresh)
	}
	if err == nil {
		return
	}
	// The peer announces its whole table again on its next session, so a session
	// that ended leaves nothing to ask for and nothing for the operator to do. A
	// request that could not be written ended its session too: every failed write
	// seals it and records the cause (Session.retireWrite).
	if session.tearingDown.Load() {
		return
	}
	if p.currentSession() != session {
		return
	}
	if session.Conn() == nil {
		return
	}
	// The session left Established, and can hold the neighbor's next connection.
	if errors.Is(err, ErrNotConnected) {
		return
	}
	reactorLogger().Warn("what Ze knows about the link to this peer changed, but Ze could not ask the peer to send its routes again",
		"code", codeDoctorBGPReceivedRouteRefused, "peer", p.addrString, "families", families, "error", err,
		"effect", "routes of these families whose only next hop is link-local stay accepted or refused as they were",
		"fix", "ze request peer "+p.addrString+" teardown 4")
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
			// The strict drain before the refresh would refuse for the same lost event.
			if lost, ran := errors.AsType[*refeedEventLostError](err); ran {
				p.settleReadvertiseWarning(lost)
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
// before releasing the hold. Each page is relayed by the state of each route's
// source (policyReloadWalk): a route of an ended source goes under the owner's
// retained lease, and without one it is left out and the pass goes on. passCtx
// MUST have a deadline.
func (p *Peer) runExplicitReadvertisePass(ctx, passCtx context.Context, session *Session, nc *NegotiatedCapabilities, families []family.Family, ownerStr, sessionStr string) {
	r := p.reactor

	// refeedLost is the warning a pass that reaches its end still owes the operator.
	var refeedLost *refeedEventLostError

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
		if r.DeliveryGraph().PeerRIBFromDisabledAddrInInstance(p.networkInstance(), p.addrString) {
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
			// The refeed ran, and the learned routes do not depend on the lost event.
			if lost, ran := errors.AsType[*refeedEventLostError](err); ran {
				refeedLost = lost
				continue
			}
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
	instance := p.networkInstance()
	owners := p.policyReplayOwnersInInstance(instance)
	if len(owners) == 0 {
		if p.currentSession() == session {
			p.settleReadvertiseWarning(refeedLost)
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
				return r.dispatchReadvertiseCommand(dispatchCtx, instance, owner, command, args...)
			}
			walk := policyReloadWalk{peer: p, session: session, adapter: adapter, instance: instance,
				destination: p.Settings().Address, sender: owner, replay: relayReplay{readvertise: true}}
			// Only a relayed route is seen: one this owner leaves out is still
			// offered to the next, which may retain its source.
			var relayed func([]rpc.StoredRoute)
			if len(owners) > 1 {
				relayed = func(run []rpc.StoredRoute) {
					for i := range run {
						seen[readvertiseKeyOf(&run[i])] = struct{}{}
					}
				}
			}
			relayForOwner := func(relayCtx context.Context, _ string, routes []rpc.StoredRoute) error {
				if p.currentSession() != session {
					return errRecoveryDestinationClosed
				}
				batch := make([]rpc.StoredRoute, 0, len(routes))
				for i := range routes {
					rt := &routes[i]
					if rt.SourceOwner != 0 && rt.SourceConnectionID != 0 {
						if _, skip := retired[retiredSourceKey{owner: rt.SourceOwner, connID: rt.SourceConnectionID}]; skip {
							continue
						}
					}
					if len(owners) > 1 {
						if _, dup := seen[readvertiseKeyOf(rt)]; dup {
							continue
						}
					}
					rt.InitialUpdate = true
					batch = append(batch, *rt)
				}
				return walk.relay(relayCtx, batch, relayed)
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
		p.settleReadvertiseWarning(refeedLost)
	}
}

// settleReadvertiseWarning ends a pass that sent everything it could. It clears the
// warning, or raises lost when that is not nil.
func (p *Peer) settleReadvertiseWarning(lost *refeedEventLostError) {
	if lost == nil {
		p.clearReadvertiseWarning()
		return
	}
	p.raiseReadvertiseWarning(lost.Error(), "ze request plugin restart "+lost.process)
}

// snapshotLiveReadvertiseSources names the Established peers whose routes dest
// can hold: those of its own network instance.
func (r *Reactor) snapshotLiveReadvertiseSources(dest *Peer) []readvertiseSourceSnapshot {
	instance := dest.networkInstance()
	r.mu.RLock()
	peers := r.peerMapLocked(instance)
	sources := make([]readvertiseSourceSnapshot, 0, len(peers))
	for _, src := range peers {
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
		return r.dispatchReadvertiseCommand(dispatchCtx, p.networkInstance(), sender, command, args...)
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

// refeedEventLostError says that refeed-local ran, and that its process failed to
// apply an event at some time since it started. When that was the sent event of a
// direct route, the rebuild can have passed the route over, with its old next hop.
type refeedEventLostError struct {
	process string
	cause   error
}

func (e *refeedEventLostError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("plugin ").Str(e.process).
		Str(" missed an earlier event, so a direct route may keep its previous next hop until the plugin restarts: ").
		Err(e.cause).String()
}

func (e *refeedEventLostError) Unwrap() error { return e.cause }

// runRefeedLocalIfAvailable rebuilds the direct rows of fam in the process that holds
// them, and does nothing without one. A refeedEventLostError says that the rebuild
// ran: the process had handled every earlier event, and keeps its first failure until
// it restarts. After any other error the rebuild did not finish.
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
	// bgp-rib passes over a row that a newer write overtook. A write from before the
	// next hop changed carries the old one, so bgp-rib MUST know every such write
	// before it reads its rows. The writer queues its sent event under writeMu. A write
	// that comes after this barrier with an older scope starts another pass
	// (Session.noteLinkScopeWrite).
	session.drainWriteBarrier()
	drainErr := p.drainProcessEventsApplied(passCtx, refeedCmd.Process)
	if drainErr != nil {
		if !errors.Is(drainErr, process.ErrEventApplicationFailed) {
			return drainErr
		}
	}
	if err := p.dispatchBoundFamilyCommand(passCtx, session, ribevents.RefeedLocalCommand, ownerStr, sessionStr, fam); err != nil {
		return err
	}
	if drainErr != nil {
		return &refeedEventLostError{process: refeedCmd.Process.Name(), cause: drainErr}
	}
	return nil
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
	status, _, err := p.reactor.dispatchReadvertiseCommand(ctx, p.networkInstance(), plugin.Sender{}, command, args...)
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

// dispatchReadvertiseCommand runs command in the network instance of the
// destination it serves. A peer address names a peer inside one instance, so a
// request that names none is answered from the default instance's store.
func (r *Reactor) dispatchReadvertiseCommand(ctx context.Context, instance string, sender plugin.Sender, command string, args ...string) (string, json.RawMessage, error) {
	request := &plugindispatch.CommandContext{Server: r.api, RequestContext: ctx, Sender: sender, Instance: instance}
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
