// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 4724 Section 4.1 per-family route selection deferral
// RFC: standards/rfc/short/rfc4724.md -- Restarting Speaker selection deferral and Selection_Deferral_Timer
// Related: config_tx.go -- parses the configured static peers
// Related: ../../reactor/deferral_bound.go -- decides the bound of each instance and publishes it
// Related: rib_bestchange.go -- electRoute refuses to elect in a held family
// Related: rib_validation.go -- routes negotiated and eor JSON events
// Related: selection_completion.go -- announces a released family and the end of the hold

package rib

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectionDeferral defers BGP best-path route selection per address family at a
// start of BGP, for the bound the reactor decided for the instance.
//
// RFC 4724 Section 4.1: "However, it MUST defer route selection for an address
// family until it either (a) receives the End-of-RIB marker from all its peers
// (excluding the ones with the "Restart State" bit set in the received
// capability and excluding the ones that do not advertise the graceful restart
// capability) or (b) the Selection_Deferral_Timer referred to below has
// expired."
//
// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router
// defers its route selection, an implementation MUST support a (configurable)
// timer that imposes this upper bound."
//
// A family is released before it is reselected, so that electRoute lets the
// reselection pass. It is settled after that: onSettled runs for every released
// family, one with no route included, and onComplete runs once, after the last
// reselection of the hold, whichever goroutine runs that one.
//
// The hold waits for the peers of the start, for its whole life, less those that
// the configuration does not run any more (keepExpected). It also waits for every
// other peer that is up, from its negotiated event to its End-of-RIB or its down: a
// member of a dynamic group, which the configuration cannot name, or a peer that a
// reload added. One that never comes up is not waited for. When a reload takes the
// RIB of a network instance away and brings it back, the new RIB goes on with what
// is left of the hold (remaining, resume).
//
// An event counts only for the session it belongs to. The reactor runs the sessions
// of one Peer one after the other, and announces each end before the next start. A
// Peer that a reload replaced can still deliver its last UPDATEs and a down after the
// new Peer negotiated, so the peer owner, which names the Peer, tells them apart.
//
// An event handler and a reload decide a release, and elect nothing themselves: the
// daemon waits for both within a limit, and electing a whole table can take longer. Two
// things run on a goroutine of the clock: the end of the hold at its bound (releaseAll)
// and every other release (settleOwed), one after the other in the order they were
// decided. stop waits for both.
//
// Safe for concurrent use. While no hold runs, isDeferred takes a single atomic
// load and returns false immediately: an instance whose bound is zero, one that
// this start of BGP did not know, and every one once its hold has ended.
type selectionDeferral struct {
	active          atomic.Bool
	networkInstance string
	onSettled       func(family.Family) // set before the first arm, then never changed
	callbacks       sync.WaitGroup      // timers of afterLocked that can still run or are running

	mu               sync.Mutex
	round            uint64 // counts stop and reset: a release of an earlier round reports nothing
	settling         int    // releases of this round whose reselections did not end yet
	stopped          bool   // set by stop: no hold and no timer starts after it
	armed            bool
	releasedAll      bool
	hold             interruptedHold // set by arm and resume, read while the hold runs
	clk              clock.Clock     // set with hold
	timer            clock.Timer
	owed             []selectionRelease                        // what events and reloads released, less what settleOwed took
	owedTimer        clock.Timer                               // runs settleOwed; nil when it is neither waiting nor running
	expected         map[netip.Addr]struct{}                   // the peers of hold.atStart that are still configured
	owners           map[netip.Addr]uint64                     // peer owner of the session that negotiated last, until its down, of each peer, expected or not
	peerOwed         map[netip.Addr]map[family.Family]struct{} // of each of owners that RFC 4724 does not leave out
	knownFamilies    map[family.Family]struct{}
	releasedFamilies map[family.Family]bool
	dirtyFamilies    map[family.Family]bool
	onRelease        func(family.Family)
	onComplete       func()
}

// interruptedHold is what a hold needs to go on in another RIB of the same
// network instance: when it ends, and the peers this start of BGP waits for.
type interruptedHold struct {
	ends    time.Time
	atStart []netip.Addr // never written after the hold was armed
}

// awaited answers the peers of the start that configured still names.
func (h interruptedHold) awaited(configured []netip.Addr) map[netip.Addr]struct{} {
	awaited := make(map[netip.Addr]struct{}, len(h.atStart))
	for _, peer := range h.atStart {
		if slices.Contains(configured, peer) {
			awaited[peer] = struct{}{}
		}
	}
	return awaited
}

// noneLeft reports whether the start waited for configured peers and awaited
// holds none of them. A start with dynamic groups alone names no peer, and its
// hold ends at the bound.
func (h interruptedHold) noneLeft(awaited map[netip.Addr]struct{}) bool {
	return len(h.atStart) > 0 && len(awaited) == 0
}

// activeLocked reports whether the deferral hold is armed and not yet released.
// Caller MUST hold d.mu.
func (d *selectionDeferral) activeLocked() bool {
	if !d.armed {
		return false
	}
	return !d.releasedAll
}

// arm starts the per-family selection deferral hold bounded by maxDelay
// (Selection_Deferral_Timer). Returns false when maxDelay <= 0, and when the
// hold was armed since the last reset, whether it still runs or not.
// onRelease reselects a family in which an election was refused.
func (d *selectionDeferral) arm(clk clock.Clock, maxDelay time.Duration, expectedPeers []netip.Addr, onRelease func(family.Family), onComplete func()) bool {
	if maxDelay <= 0 {
		return false
	}
	if clk == nil {
		clk = clock.RealClock{}
	}
	hold := interruptedHold{ends: clk.Now().Add(maxDelay), atStart: slices.Clone(expectedPeers)}
	hold.atStart = slices.DeleteFunc(hold.atStart, func(peer netip.Addr) bool { return !peer.IsValid() })
	return d.resume(clk, hold, maxDelay, expectedPeers, onRelease, onComplete)
}

// resume runs hold for left, which is what remains of it, over the peers of the
// start that configured names. Returns false when a hold was armed since the last
// reset, whether it still runs or not, and after stop.
func (d *selectionDeferral) resume(clk clock.Clock, hold interruptedHold, left time.Duration, configured []netip.Addr, onRelease func(family.Family), onComplete func()) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.stopped {
		return false
	}
	if d.armed {
		return false
	}
	if d.releasedAll {
		return false
	}

	d.armed = true
	d.hold = hold
	d.clk = clk
	d.onRelease = onRelease
	d.onComplete = onComplete
	d.expected = hold.awaited(configured)
	d.owners = make(map[netip.Addr]uint64, len(d.expected))
	d.peerOwed = make(map[netip.Addr]map[family.Family]struct{}, len(d.expected))
	d.knownFamilies = make(map[family.Family]struct{})
	d.releasedFamilies = make(map[family.Family]bool)
	d.dirtyFamilies = make(map[family.Family]bool)
	d.active.Store(true)

	// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router
	// defers its route selection, an implementation MUST support a (configurable)
	// timer that imposes this upper bound."
	d.timer = d.afterLocked(left, d.releaseAll)
	return true
}

// afterLocked runs f on a goroutine of the clock once delay passed, and counts it
// so that stop can wait for it. Caller MUST hold d.mu, and MUST end a timer it no
// longer wants with cancelLocked, never with Stop.
func (d *selectionDeferral) afterLocked(delay time.Duration, f func()) clock.Timer {
	d.callbacks.Add(1)
	return d.clk.AfterFunc(delay, func() {
		defer d.callbacks.Done()
		f()
	})
}

// cancelLocked ends a timer of afterLocked. One whose function started already
// counts until that function returns. Caller MUST hold d.mu, and MUST forget timer
// after the call.
func (d *selectionDeferral) cancelLocked(timer clock.Timer) {
	if timer == nil {
		return
	}
	if timer.Stop() {
		d.callbacks.Done()
	}
}

// remaining answers what a RIB that takes the place of this one needs to go on
// with the hold. The bool is false when no hold runs. It does not end the hold:
// the RIB still takes events until it stops, and would elect.
func (d *selectionDeferral) remaining() (interruptedHold, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.activeLocked() {
		return interruptedHold{}, false
	}
	return d.hold, true
}

// runs reports whether a hold runs, or still reselects what it released. Its
// onComplete comes later in both cases.
func (d *selectionDeferral) runs() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.activeLocked() {
		return true
	}
	return d.settling > 0
}

// keepExpected reads the peers of an accepted configuration into a running hold.
// It waits for each peer of the start that configured names, one that was
// replaced included. It releases what waited for the other peers of the start
// alone. What the hold knows of a peer that it did not expect stays: only its own
// events change that. A peer that an earlier reload removed can negotiate, and send
// its End-of-RIB, before the reload that brings it back is accepted. Then it counts
// as negotiated from here on.
//
// It elects nothing itself (oweLocked). The daemon waits for the callback that calls
// it, for a time that every other participant of the reload shares.
func (d *selectionDeferral) keepExpected(configured []netip.Addr) {
	if !d.active.Load() {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.activeLocked() {
		return
	}
	before := d.expected
	d.expected = d.hold.awaited(configured)
	left := func(peer netip.Addr) bool {
		if _, awaited := before[peer]; !awaited {
			return false
		}
		_, awaited := d.expected[peer]
		return !awaited
	}
	maps.DeleteFunc(d.owners, func(peer netip.Addr, _ uint64) bool { return left(peer) })
	maps.DeleteFunc(d.peerOwed, func(peer netip.Addr, _ map[family.Family]struct{}) bool { return left(peer) })

	d.oweLocked(d.evaluateReleasesLocked())
}

// oweLocked hands release to settleOwed, on another goroutine. The release is
// decided already: its families are elected from now on, and a later event or reload
// changes only what the other families wait for. Caller MUST hold d.mu.
func (d *selectionDeferral) oweLocked(release selectionRelease) {
	if len(release.families) == 0 {
		if !d.releasedAll {
			// Nothing was released, so there is nothing to settle.
			d.settling--
			return
		}
	}
	d.owed = append(d.owed, release)
	if d.owedTimer == nil {
		d.owedTimer = d.afterLocked(0, d.settleOwed)
	}
}

// settleOwed settles what events and reloads released, one release after the other
// until none is owed, so a second one never runs beside it and overtakes it. owedTimer
// stays set meanwhile, which is what oweLocked reads.
func (d *selectionDeferral) settleOwed() {
	for {
		release, owed := d.takeOwed()
		if !owed {
			return
		}
		d.settle(release)
	}
}

// takeOwed takes the oldest release that is owed. When it answers false, the next
// release starts settleOwed again.
func (d *selectionDeferral) takeOwed() (selectionRelease, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.owed) == 0 {
		d.owed = nil
		d.owedTimer = nil
		return selectionRelease{}, false
	}
	release := d.owed[0]
	d.owed[0] = selectionRelease{}
	d.owed = d.owed[1:]
	return release, true
}

// isDeferred reports whether route selection for fam is currently deferred.
// When deferred, fam is recorded as dirty so reselection runs upon release.
func (d *selectionDeferral) isDeferred(fam family.Family) bool {
	if !d.active.Load() {
		return false
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.activeLocked() {
		return false
	}
	if d.releasedFamilies[fam] {
		return false
	}
	d.knownFamilies[fam] = struct{}{}
	d.dirtyFamilies[fam] = true
	return true
}

// isHolding reports whether any family is still under selection deferral.
func (d *selectionDeferral) isHolding() bool {
	return d.active.Load()
}

// onPeerNegotiated records a peer's Graceful Restart capability and negotiated
// families, excluding peers without GR or with the Restart State (R) bit set per
// RFC 4724 Section 4.1. A peer that is not expected is waited for too while it is
// up: the section says "from all its peers", and leaves out those two kinds alone.
// owner is the peer owner of the session.
// Owners only grow, so an event of a lower one comes from a replaced Peer, and it
// changes nothing.
// It can release a family, and elects nothing itself (oweLocked).
func (d *selectionDeferral) onPeerNegotiated(owner uint64, peer netip.Addr, hasGR, restartState bool, negotiatedFamilies []family.Family) {
	if !d.active.Load() {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.activeLocked() {
		return
	}
	if owner < d.owners[peer] {
		return
	}

	d.owners[peer] = owner

	// RFC 4724 Section 4.1: "excluding the ones with the "Restart State" bit set
	// in the received capability and excluding the ones that do not advertise the
	// graceful restart capability"
	if !hasGR || restartState {
		delete(d.peerOwed, peer)
	} else {
		owed := make(map[family.Family]struct{}, len(negotiatedFamilies))
		for _, fam := range negotiatedFamilies {
			d.knownFamilies[fam] = struct{}{}
			if !d.releasedFamilies[fam] {
				owed[fam] = struct{}{}
			}
		}
		d.peerOwed[peer] = owed
	}

	d.oweLocked(d.evaluateReleasesLocked())
}

// onPeerEOR records an End-of-RIB marker for (peer, fam) and releases fam as
// soon as no peer owes End-of-RIB for fam (evaluateReleasesLocked). A
// marker of another owner than the one that negotiated last does not count. A
// marker that names no owner (zero) counts only when that negotiated event named
// none either. It elects nothing itself (oweLocked): the engine gives the handler of the
// marker a limited time, and what it does not apply in time fails for good.
func (d *selectionDeferral) onPeerEOR(owner uint64, peer netip.Addr, fam family.Family) {
	if !d.active.Load() {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.activeLocked() {
		return
	}
	if d.owners[peer] != owner {
		return
	}
	owed, exists := d.peerOwed[peer]
	if !exists {
		return
	}
	if _, isOwed := owed[fam]; !isOwed {
		// Duplicate or unnegotiated family marker does not advance convergence.
		return
	}
	delete(owed, fam)
	d.knownFamilies[fam] = struct{}{}

	d.oweLocked(d.evaluateReleasesLocked())
}

// onPeerDown forgets the session of a disconnected peer, so a peer that established
// and dropped before End-of-RIB no longer counts as converged. Nothing says that a
// peer that is not expected comes back, so its down ends the wait for it, and can
// release a family. The down of another owner than the one that negotiated last
// changes nothing.
//
// A release can elect as soon as this is called, on another goroutine (oweLocked). The
// caller MUST have removed or retained the routes of the session first, or they are
// elected and published.
func (d *selectionDeferral) onPeerDown(owner uint64, peer netip.Addr) {
	if !d.active.Load() {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.activeLocked() {
		return
	}
	if d.owners[peer] != owner {
		return
	}
	delete(d.owners, peer)
	delete(d.peerOwed, peer)
	d.oweLocked(d.evaluateReleasesLocked())
}

// selectionRelease is what one event or the timer released.
type selectionRelease struct {
	round     uint64
	families  []releasedFamily
	onRelease func(family.Family)
}

// releasedFamily is one released family. dirty says that an election was
// refused in it, so it has to be reselected.
type releasedFamily struct {
	family family.Family
	dirty  bool
}

// evaluateReleasesLocked checks whether every expected peer has negotiated
// and releases each known family for which no peer still owes End-of-RIB
// (including route-less families that had zero dirty routes). A start that named
// no peer waits for the bound: nobody knows how many members come.
// Caller MUST hold d.mu, and MUST pass the result to settle after
// releasing it, or to oweLocked before.
func (d *selectionDeferral) evaluateReleasesLocked() selectionRelease {
	if len(d.hold.atStart) == 0 {
		return d.releaseLocked(nil)
	}
	for peer := range d.expected {
		if _, negotiated := d.owners[peer]; !negotiated {
			return d.releaseLocked(nil)
		}
	}

	remainingOwed := 0
	for _, owed := range d.peerOwed {
		remainingOwed += len(owed)
	}

	var families []family.Family
	for fam := range d.knownFamilies {
		if !d.familyStillOwedLocked(fam) {
			families = append(families, fam)
		}
	}
	release := d.releaseLocked(families)
	if remainingOwed == 0 {
		d.finishLocked()
	}
	return release
}

// releaseLocked marks each of families released that was not released before.
// Caller MUST hold d.mu, and MUST pass the result to settle after
// releasing it, or to oweLocked before.
func (d *selectionDeferral) releaseLocked(families []family.Family) selectionRelease {
	release := selectionRelease{round: d.round, onRelease: d.onRelease}
	for _, fam := range families {
		if d.releasedFamilies[fam] {
			continue
		}
		d.releasedFamilies[fam] = true
		release.families = append(release.families, releasedFamily{family: fam, dirty: d.dirtyFamilies[fam]})
		delete(d.dirtyFamilies, fam)
	}
	d.settling++
	return release
}

// settle reselects what release holds, reports each family after its own
// reselection, and reports the end of the hold when no other reselection runs. A
// release of an earlier round reports nothing, but it still reselects each family:
// a hold armed since then does not know which elections the earlier one refused.
// Caller MUST NOT hold d.mu.
func (d *selectionDeferral) settle(release selectionRelease) {
	for _, released := range release.families {
		if released.dirty && release.onRelease != nil {
			release.onRelease(released.family)
		}
		if !d.currentRound(release.round) {
			continue
		}
		if d.onSettled != nil {
			d.onSettled(released.family)
		}
	}
	if complete := d.takeCompletion(release.round); complete != nil {
		complete()
	}
}

func (d *selectionDeferral) currentRound(round uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return round == d.round
}

// takeCompletion counts one release of round as settled, and answers onComplete
// when that was the last one of a hold that ended. It answers nil otherwise.
func (d *selectionDeferral) takeCompletion(round uint64) func() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if round != d.round {
		return nil
	}
	d.settling--
	if !d.releasedAll {
		return nil
	}
	if d.settling > 0 {
		return nil
	}
	complete := d.onComplete
	d.onComplete = nil
	return complete
}

// familyStillOwedLocked reports whether any peer that is up still owes End-of-RIB
// for fam. Caller MUST hold d.mu.
func (d *selectionDeferral) familyStillOwedLocked(fam family.Family) bool {
	for _, owed := range d.peerOwed {
		if _, pending := owed[fam]; pending {
			return true
		}
	}
	return false
}

// releaseAll ends deferral for every remaining family when
// Selection_Deferral_Timer expires and triggers reselection for dirty families.
func (d *selectionDeferral) releaseAll() {
	d.mu.Lock()
	if !d.activeLocked() {
		d.mu.Unlock()
		return
	}
	release := d.releaseAllLocked()
	d.mu.Unlock()

	d.settle(release)
}

// releaseAllLocked releases every remaining family and ends the hold.
// Caller MUST hold d.mu, and MUST pass the result to settle after
// releasing it, or to oweLocked before.
func (d *selectionDeferral) releaseAllLocked() selectionRelease {
	families := make([]family.Family, 0, len(d.knownFamilies))
	for fam := range d.knownFamilies {
		families = append(families, fam)
	}
	release := d.releaseLocked(families)
	d.finishLocked()
	return release
}

// finishLocked stops the timer, marks the hold complete, and releases maps.
// Caller MUST hold d.mu.
func (d *selectionDeferral) finishLocked() {
	d.releasedAll = true
	d.active.Store(false)
	d.cancelLocked(d.timer)
	d.timer = nil
	d.expected = nil
	d.owners = nil
	d.peerOwed = nil
	d.knownFamilies = nil
	d.dirtyFamilies = nil
}

// stop ends the hold without running a reselection, and waits for one that a timer
// started: that one reports nothing. No hold starts after it.
//
// Caller MUST NOT hold a lock that a reselection takes, and MUST set
// RIBManager.stopping first, so that a running reselection ends early
// (reselectDeferredFamily).
func (d *selectionDeferral) stop() {
	d.mu.Lock()
	d.stopped = true
	if d.abandonLocked() {
		ribevents.ClearSelectionDeferredInInstance(d.networkInstance)
	}
	d.cancelLocked(d.owedTimer)
	d.owedTimer = nil
	d.owed = nil
	d.mu.Unlock()

	d.callbacks.Wait()
}

// reset forgets the hold because BGP was removed from the instance, so that arm
// holds again when BGP returns. It reports whether a hold still ran.
func (d *selectionDeferral) reset() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	ran := d.abandonLocked()
	d.armed = false
	d.releasedAll = false
	d.releasedFamilies = nil
	return ran
}

// abandonLocked ends the hold without a report, and answers whether one still
// ran or was still reselecting. Caller MUST hold d.mu.
func (d *selectionDeferral) abandonLocked() bool {
	ran := d.settling > 0
	if d.activeLocked() {
		ran = true
		d.finishLocked()
	}
	d.round++
	d.settling = 0
	d.onComplete = nil
	return ran
}

// deferClock returns the clock used by selectionDeferral (RealClock in
// production, injectable fake clock in tests).
func (r *RIBManager) deferClock() clock.Clock {
	if r.deferClk != nil {
		return r.deferClk
	}
	return clock.RealClock{}
}

// armSelectionDeferral starts the hold of this instance, over the peers of the
// configuration in force. It arms nothing when maxDelay is zero, and when a hold
// was armed since the last reset. It answers whether a hold runs, that earlier one
// included: false means that no hold will report its end. A RIBManager that runs
// alone announces the hold here; selectionCompletion.begin did for every other one.
func (r *RIBManager) armSelectionDeferral(maxDelay time.Duration) bool {
	if !r.selectionDefer.arm(r.deferClock(), maxDelay, r.peersInForce(), r.reselectDeferredFamily, r.selectionReleased) {
		return r.selectionDefer.runs()
	}
	if r.completion == nil {
		emitSelectionDeferred(r.networkInstance, maxDelay)
	}
	return true
}

// peersInForce answers the configuredPeers of the configuration this RIB last
// installed.
func (r *RIBManager) peersInForce() []netip.Addr {
	peers := r.expectedPeers.Load()
	if peers == nil {
		return nil
	}
	return *peers
}

// handleDeferralBound reads one bgp:deferral-bound event, in which the reactor
// says how long each network instance defers at this start of BGP. handled is
// false for any other event.
func (rp *ribPlugin) handleDeferralBound(jsonStr string) (handled bool, err error) {
	if !strings.Contains(jsonStr, bgpevents.EventDeferralBound) {
		return false, nil
	}
	envelope, err := rpc.ParseEventEnvelope(jsonStr)
	if err != nil {
		return false, nil //nolint:nilerr // an event with no envelope is not this one, and the caller parses it
	}
	if envelope.Namespace != bgpevents.Namespace {
		return false, nil
	}
	if envelope.Event != bgpevents.EventDeferralBound {
		return false, nil
	}
	var event bgpevents.DeferralBound
	if err := json.Unmarshal(envelope.Payload, &event); err != nil {
		return true, fmt.Errorf("decode deferral-bound: %w", err)
	}
	bounds := make(map[string]time.Duration, len(event.Instances))
	for _, row := range event.Instances {
		if row.Seconds > bgpevents.DeferralBoundSecondsMax {
			return true, fmt.Errorf("deferral-bound of %d seconds exceeds %d", row.Seconds, bgpevents.DeferralBoundSecondsMax)
		}
		bounds[normalizeInstanceName(row.NetworkInstance)] = time.Duration(row.Seconds) * time.Second
	}
	rp.deferSelection(bounds)
	return true, nil
}

// deferSelection arms the hold of each network instance for one start of BGP, and
// forgets what is left of an earlier start. A reload starts no wait: it can only
// go on with the hold of a network instance that it brings back (resumeHold), and
// stop waiting for a peer that it removes (handleConfigComplete).
//
// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound."
func (rp *ribPlugin) deferSelection(bounds map[string]time.Duration) {
	armed := make(map[string]time.Duration, len(bounds))
	bounded := make(map[string]struct{}, len(bounds))
	for instance, bound := range bounds {
		armed[instance] = 0
		if bound > 0 {
			bounded[instance] = struct{}{}
		}
	}
	rp.mu.Lock()
	clear(rp.interrupted)
	rp.bounded = bounded // replaced, never written after this
	managers := rp.allRIBsLocked()
	rp.mu.Unlock()
	withoutRIB := maps.Clone(bounded)
	for _, mgr := range managers {
		// The hold of an earlier start that ended is forgotten. One that still
		// runs keeps its own timer.
		if !mgr.selectionDefer.isHolding() {
			mgr.resetSelectionDeferral()
		}
		armed[mgr.networkInstance] = bounds[mgr.networkInstance]
		delete(withoutRIB, mgr.networkInstance)
	}
	// An instance with no RIB here holds nothing, so nothing would end its wait:
	// it stays at zero, and is complete unless an instance that feeds it defers.
	rp.completion.begin(armed)
	for _, mgr := range managers {
		rp.startHold(mgr, armed[mgr.networkInstance])
	}
	for _, instance := range slices.Sorted(maps.Keys(withoutRIB)) {
		rp.completion.defersNothing(instance)
	}
}

// startHold arms the hold of mgr. The hold of an earlier start can end after
// deferSelection looked at it: then none runs, so none would end the wait that
// selectionCompletion.begin started, and this ends it.
func (rp *ribPlugin) startHold(mgr *RIBManager, bound time.Duration) {
	if !mgr.armSelectionDeferral(bound) {
		rp.completion.holdEnded(mgr.networkInstance)
	}
}

// interruptHold remembers what is left of the hold of mgr, whose RIB is about to
// stop, for a RIB of the same network instance that takes its place.
func (rp *ribPlugin) interruptHold(mgr *RIBManager) {
	hold, running := mgr.selectionDefer.remaining()
	if !running {
		return
	}
	rp.mu.Lock()
	defer rp.mu.Unlock()
	if rp.interrupted == nil {
		rp.interrupted = make(map[string]interruptedHold)
	}
	rp.interrupted[mgr.networkInstance] = hold
}

// resumeHold makes mgr, a new RIB with its configuration installed, go on with
// what is left of the hold that its network instance had. When there is none, and
// this start of BGP gave the instance a bound, the instance is complete once the
// transaction is accepted or undone (handleConfigComplete).
//
// The caller MUST call it before an event can reach mgr, which would elect, and
// MUST call selectionCompletion.plan after it, which announces the wait.
func (rp *ribPlugin) resumeHold(mgr *RIBManager) {
	if rp.continueHold(mgr) {
		return
	}
	rp.mu.RLock()
	_, bounded := rp.bounded[mgr.networkInstance]
	rp.mu.RUnlock()
	if bounded {
		rp.completion.returned(mgr.networkInstance)
	}
}

// continueHold runs the rest of an interrupted hold in mgr. It answers false, and
// runs nothing, when no hold was interrupted, when the bound passed since, and when
// none of the peers of the start is configured. In the last case it keeps the
// record, because the transaction can still be undone; settleHolds drops it once it
// is accepted.
//
// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound."
func (rp *ribPlugin) continueHold(mgr *RIBManager) bool {
	instance := mgr.networkInstance
	rp.mu.RLock()
	hold, interrupted := rp.interrupted[instance]
	rp.mu.RUnlock()
	if !interrupted {
		return false
	}
	left := hold.ends.Sub(mgr.deferClock().Now())
	if left <= 0 {
		rp.forgetInterruptedHold(instance)
		return false
	}
	configured := mgr.peersInForce()
	awaited := hold.awaited(configured)
	if hold.noneLeft(awaited) {
		return false
	}
	rp.forgetInterruptedHold(instance)
	rp.completion.resume(instance, left)
	mgr.selectionDefer.resume(mgr.deferClock(), hold, left, configured, mgr.reselectDeferredFamily, mgr.selectionReleased)
	logger().Info("bgp-rib: the network instance is back before the end of its graceful restart wait, so route selection goes on waiting for its neighbors",
		"network-instance", mgr.metricInstance(), "seconds-left", int64(left/time.Second), "neighbors", len(awaited))
	return true
}

func (rp *ribPlugin) forgetInterruptedHold(instance string) {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	delete(rp.interrupted, instance)
}

// settleHolds reads an accepted configuration into the holds. It waits for the
// acceptance because one transaction can remove a peer and add it again, or be
// undone. An instance that runs has no interrupted hold left to go on with.
func (rp *ribPlugin) settleHolds() {
	for _, mgr := range rp.allRIBs() {
		rp.forgetInterruptedHold(mgr.networkInstance)
		mgr.selectionDefer.keepExpected(mgr.peersInForce())
	}
}

// resetSelectionDeferral forgets the hold, so that the next start of BGP arms
// one again. It ends the wait of a hold that still ran, because no peer is left
// to wait for.
func (r *RIBManager) resetSelectionDeferral() {
	if r.selectionDefer.reset() {
		r.selectionReleased()
	}
}

// selectionFamilyReleased reports a family whose reselection is published.
func (r *RIBManager) selectionFamilyReleased(fam family.Family) {
	if r.stopsSelecting() {
		return
	}
	if r.completion != nil {
		r.completion.familyReleased(r.networkInstance, fam)
		return
	}
	emitFamilySelectionComplete(r.networkInstance, fam)
}

// selectionReleased reports that this instance defers no family any more.
func (r *RIBManager) selectionReleased() {
	if r.stopsSelecting() {
		return
	}
	if r.completion != nil {
		r.completion.holdEnded(r.networkInstance)
		return
	}
	emitSelectionComplete(r.networkInstance)
}

// stopsSelecting reports whether the RIB is stopping. reselectDeferredFamily
// elects nothing then, so a release must not be announced as a selection.
func (r *RIBManager) stopsSelecting() bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	return r.stopping
}

// reselectDeferredFamily runs best-path selection over every stored prefix in
// fam after selection deferral releases, and publishes every change before it
// returns, so its caller can announce the family next (selectionDeferral.settle).
// It covers the routes of the peers and the ones imported from another instance,
// by an import rule or by a route target: electRoute refused all of them while
// the family was deferred.
//
// The family is released already, so an UPDATE that arrives meanwhile elects and
// publishes at once. Each change is therefore published as soon as its election
// answers, for the reason emitPurgedWithdraws gives: held until the last election,
// the Add of a route could follow the Withdraw of that UPDATE. Nothing orders the two
// between an election and its own publish, so this makes that window one route long and
// does not remove it. A forked bgp-rib joins the changes in order (publishElected).
func (r *RIBManager) reselectDeferredFamily(fam family.Family) {
	var keys []affectedPrefix
	elected := make(map[reselectKey]struct{})
	var scratch [nlrisplit.PrefixKeyScratchSize]byte

	r.peerMu.RLock()
	if r.stopping {
		r.peerMu.RUnlock()
		return
	}
	collect := func(routes *storage.PeerRIB) {
		addPath := routes.AddPathFamilies()
		routes.Iterate(func(entryFam family.Family, nlri []byte, _ storage.RouteEntry) bool {
			if entryFam != fam {
				return true
			}
			key, ok := newReselectKey(entryFam, nlri, addPath[entryFam], scratch[:])
			if ok {
				if _, seen := elected[key]; seen {
					return true
				}
				elected[key] = struct{}{}
			}
			keys = append(keys, affectedPrefix{fam: entryFam, nlriBytes: bytes.Clone(nlri), addPath: addPath[entryFam]})
			return true
		})
	}
	for _, routes := range r.bgpPeers {
		collect(routes)
	}
	for _, routes := range r.ribInPool[bgpProtocolID] {
		collect(routes)
	}
	collectImported := func(pfx netip.Prefix) {
		key := reselectKey{fam: fam, pfx: pfx}
		if _, seen := elected[key]; seen {
			return
		}
		var buf [cidrKeyOctetsMax]byte
		nlri := store.PrefixToNLRIInto(pfx, buf[:])
		if nlri == nil {
			return
		}
		elected[key] = struct{}{}
		keys = append(keys, affectedPrefix{fam: fam, nlriBytes: bytes.Clone(nlri)})
	}
	if r.vrfLeaks != nil {
		for imported := range r.vrfLeaks.byPrefix {
			if imported.fam == fam {
				collectImported(imported.pfx)
			}
		}
	}
	for _, pfx := range r.vpnImportedPrefixesLocked(fam) {
		collectImported(pfx)
	}
	r.peerMu.RUnlock()

	if len(keys) == 0 {
		return
	}
	batch := r.beginForkedBatch()
	defer batch.end()
	pass := r.beginAggregateReselection()
	defer pass.end()
	for _, key := range keys {
		if r.stopsSelecting() {
			break // The stop waits for this pass (selectionDeferral.stop).
		}
		change, changed := r.electRoute(key.fam, key.nlriBytes, key.addPath, false, nil, pass)
		if changed {
			r.publishElected([]bestChangeEntry{change}, fam)
		}
	}
}

// configuredPeers answers every statically configured peer IP (standalone
// `bgp.peer.<name>` and grouped `bgp.group.<g>.peer.<name>`, skipping dynamic
// group templates) using the canonical configjson traversal helpers. They are the
// peers a hold waits for, so a peer that the configuration keeps down is left out:
// one with `shutdown` on itself or its group, and one that held names. The reactor
// awaits the same peers in its own hold.
func configuredPeers(bgpCfg map[string]any, held map[string]configjson.PeerHold) []netip.Addr {
	var peers []netip.Addr
	seen := make(map[netip.Addr]struct{})
	configjson.ForEachPeer(bgpCfg, func(name string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		if origin.Template {
			return
		}
		if configjson.PeerShutdown(peerMap, groupMap) {
			return
		}
		if _, down := held[name]; down {
			return
		}
		ipStr := configjson.PeerRemoteIP(peerMap, groupMap)
		if ipStr == configjson.DynamicPeerIP {
			return
		}
		if ipStr == "" {
			ipStr = name
		}
		addr, err := netip.ParseAddr(ipStr)
		if err != nil {
			return
		}
		if _, dup := seen[addr]; dup {
			return
		}
		seen[addr] = struct{}{}
		peers = append(peers, addr)
	})
	return peers
}

// handleSelectionDeferralText intercepts BGP "negotiated" and "eor" JSON events
// on the text/SDK event rail and feeds them into selectionDeferral. Returns
// (true, nil) when handled, (false, nil) for unrelated event kinds, and an
// error if a deferral event carried malformed JSON or missing required fields.
func (r *RIBManager) handleSelectionDeferralText(jsonStr string) (bool, error) {
	if !r.selectionDefer.isHolding() {
		return false, nil
	}

	var outer struct {
		rpc.EventEnvelope
		Type string          `json:"type"`
		BGP  json.RawMessage `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &outer); err != nil {
		return false, err
	}
	body := []byte(jsonStr)
	if len(outer.Payload) > 0 {
		body = outer.Payload
		outer.BGP = nil
		if err := json.Unmarshal(body, &outer); err != nil {
			return false, err
		}
	}
	if len(outer.BGP) > 0 {
		body = outer.BGP
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return false, err
	}
	msgObj, ok := payload["message"].(map[string]any)
	if !ok {
		return false, nil
	}
	kind, _ := msgObj["type"].(string)
	if kind != "negotiated" && kind != "eor" {
		return false, nil
	}

	peerAddr, ok := extractEventPeerAddr(payload)
	if !ok {
		return true, fmt.Errorf("bgp rib: %s event missing valid peer.remote.address", kind)
	}
	// Read apart from payload, whose float64 cannot hold every owner. An event
	// that names none answers zero, which never matches a session that named one.
	var session struct {
		PeerOwner uint64 `json:"peer-owner"`
	}
	if err := json.Unmarshal(body, &session); err != nil {
		return true, fmt.Errorf("bgp rib: %s event for %s: %w", kind, peerAddr, err)
	}

	if kind == "negotiated" {
		negObj, hasNeg := payload["negotiated"].(map[string]any)
		if !hasNeg {
			return true, fmt.Errorf("bgp rib: negotiated event for %s missing negotiated object", peerAddr)
		}
		hasGR := false
		restartState := false
		if grObj, foundGR := negObj["graceful-restart"].(map[string]any); foundGR {
			hasGR = true
			restartState, _ = grObj["restart-state"].(bool)
		}
		var families []family.Family
		if rawFams, foundFams := negObj["families"].([]any); foundFams {
			for _, item := range rawFams {
				famStr, _ := item.(string)
				if fam, found := family.LookupFamily(famStr); found {
					families = append(families, fam)
				}
			}
		}
		r.selectionDefer.onPeerNegotiated(session.PeerOwner, peerAddr, hasGR, restartState, families)
		// The event ends here, so dispatch does not see what else it says.
		routeRefresh, _ := negObj["route-refresh"].(string)
		r.noteRouteRefresh(session.PeerOwner, routeRefresh)
		return true, nil
	}
	eorObj, hasEOR := payload["eor"].(map[string]any)
	if !hasEOR {
		return true, fmt.Errorf("bgp rib: eor event for %s missing eor object", peerAddr)
	}
	famStr, _ := eorObj["family"].(string)
	if fam, found := family.LookupFamily(famStr); found {
		r.selectionDefer.onPeerEOR(session.PeerOwner, peerAddr, fam)
	}
	return true, nil
}

func extractEventPeerAddr(payload map[string]any) (netip.Addr, bool) {
	peerObj, ok := payload["peer"].(map[string]any)
	if !ok {
		return netip.Addr{}, false
	}
	remoteObj, ok := peerObj["remote"].(map[string]any)
	if !ok {
		return netip.Addr{}, false
	}
	addrStr, _ := remoteObj["address"].(string)
	addr, err := netip.ParseAddr(addrStr)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr, true
}
