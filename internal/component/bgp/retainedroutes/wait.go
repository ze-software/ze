// Design: docs/architecture/hub-architecture.md -- BGP's work before the first plugin phase
// Overview: start.go -- the start that puts the stale candidates back
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, stale routes removed after route selection

package retainedroutes

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

// maxDelaySecondsMax is the end of the range of `bgp update-delay max-delay`.
const maxDelaySecondsMax = 3600

// wait is the time from the start of Ze until BGP has selected its routes again,
// for every network instance. While it runs, fib-kernel is told not to sweep the
// routes of the last run, and the stale candidates of an instance compete. It
// ends for one instance when bgp-rib says that the instance selected its routes,
// and for all of them at the timer, at a longest bound of zero, and at the stop.
//
// A nil wait is a start that defers nowhere: it holds nothing and ends nothing.
//
// Safe for concurrent use. mu is never held while a route is removed: that
// dispatches to the subscribers of the Loc-RIB.
type wait struct {
	env    environment
	tables map[string]uint32 // every network instance, by name, "" for the default one
	bounds map[string]time.Duration

	mu          sync.Mutex
	waiting     map[string]struct{}         // the instances whose wait runs
	ended       map[instanceFamily]struct{} // the families whose wait ended before that of their instance
	swept       map[instanceFamily]struct{} // the forwarding tables that lost a stale route when one of these ended
	decided     bool                        // boundsDecided was called
	timer       clock.Timer
	round       int // the timer that counts: one that was replaced can still fire
	unsubscribe []func()
}

// deferralBounds answers how long each network instance may defer its route
// selection at this start: its own max-delay, or unwritten where the leaf is
// absent and the start is a restarting one. An instance with no bgp block
// follows the default instance.
func deferralBounds(tree map[string]any, named []networkinstance.Instance, restarting bool, unwritten time.Duration) map[string]time.Duration {
	if !restarting {
		unwritten = 0
	}
	defaultBGP, _ := tree["bgp"].(map[string]any)
	bounds := make(map[string]time.Duration, len(named)+1)
	bounds[""] = maxDelay(defaultBGP, unwritten)
	network, _ := tree[networkinstance.ConfigRoot].(map[string]any)
	instances, _ := network[networkinstance.InstanceListKey].(map[string]any)
	for i := range named {
		name := named[i].Name
		entry, _ := instances[name].(map[string]any)
		if bgp, written := entry["bgp"].(map[string]any); written {
			bounds[name] = maxDelay(bgp, unwritten)
		} else {
			bounds[name] = bounds[""]
		}
	}
	return bounds
}

// maxDelay reads `update-delay max-delay` of one bgp block. The schema checked
// the leaf when the configuration was accepted, so a value that does not read is
// a defect in ze. It then answers zero, which defers nothing.
func maxDelay(bgp map[string]any, unwritten time.Duration) time.Duration {
	block, _ := bgp["update-delay"].(map[string]any)
	raw, written := block["max-delay"]
	if !written {
		return unwritten
	}
	seconds, err := strconv.ParseUint(fmt.Sprint(raw), 10, 16)
	if err == nil && seconds > maxDelaySecondsMax {
		err = strconv.ErrRange
	}
	if err != nil {
		reportNotKept("BGP cannot read bgp update-delay max-delay, so it keeps no route of the last run", err)
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// startWait tells fib-kernel to hold its sweep, subscribes to the events that
// end the wait and starts the timer. The timer runs past the longest bound, at
// which bgp-rib releases. It answers nil when no instance can defer.
//
// Every instance is held, whatever its own bound: an instance that imports
// routes of another one waits for that one.
func startWait(env environment, bus ze.EventBus, named []networkinstance.Instance, bounds map[string]time.Duration) *wait {
	var longest time.Duration
	for _, bound := range bounds {
		longest = max(longest, bound)
	}
	if longest <= 0 {
		return nil
	}
	w := &wait{
		env:     env,
		tables:  map[string]uint32{"": networkinstance.DefaultTableID},
		bounds:  bounds,
		waiting: make(map[string]struct{}, len(named)+1),
		ended:   make(map[instanceFamily]struct{}),
		swept:   make(map[instanceFamily]struct{}),
	}
	for i := range named {
		w.tables[named[i].Name] = named[i].TableID
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for instance := range w.tables {
		w.waiting[instance] = struct{}{}
		ribevents.NoteSelectionDeferredInInstance(instance, longest+ribevents.SelectionReleaseMargin)
	}
	if bus != nil {
		w.unsubscribe = []func(){
			ribevents.FamilySelectionComplete.Subscribe(bus, w.familyComplete),
			ribevents.SelectionComplete.Subscribe(bus, w.instanceComplete),
		}
	}
	w.startTimerLocked(longest)
	return w
}

// startTimerLocked replaces the timer. The caller MUST hold mu.
func (w *wait) startTimerLocked(longest time.Duration) {
	if w.timer != nil {
		w.timer.Stop()
	}
	w.round++
	round := w.round
	w.timer = w.env.clock.AfterFunc(longest+ribevents.SelectionReleaseMargin, func() { w.expired(round) })
}

// holds reports whether a stale candidate of instance may be put back: its own
// configuration defers, and its wait has not ended.
func (w *wait) holds(instance string) bool {
	if w == nil {
		return false
	}
	if w.bounds[instance] <= 0 {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, waiting := w.waiting[instance]
	return waiting
}

// staleState answers Start.StaleState: the stale routes of fam are kept while the wait
// of the instance runs, bgp-rib did not release the family, and the release of
// another family removed none from the forwarding table of fam. It reads no Loc-RIB,
// because a subscriber of one can ask while a route is removed.
func (w *wait) staleState(instance string, fam family.Family) StaleState {
	if w == nil {
		return StaleNeverWaited
	}
	if w.bounds[instance] <= 0 {
		return StaleNeverWaited
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, waiting := w.waiting[instance]; !waiting {
		return StaleSelectionOver
	}
	if _, ended := w.ended[instanceFamily{instance: instance, family: fam}]; ended {
		return StaleSelectionOver
	}
	table, _ := ribevents.LocRIBTarget(fam)
	if _, swept := w.swept[instanceFamily{instance: instance, family: table}]; swept {
		return StaleTableSwept
	}
	return StaleKept
}

// runs reports whether the wait of any instance runs.
func (w *wait) runs() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.waiting) > 0
}

func (w *wait) boundsDecided(longest time.Duration) {
	if w == nil {
		return
	}
	w.mu.Lock()
	first := !w.decided
	w.decided = true
	if first && longest > 0 && len(w.waiting) > 0 {
		w.startTimerLocked(longest)
	}
	w.mu.Unlock()
	if first && longest <= 0 {
		w.endAll("no network instance defers route selection")
	}
}

func (w *wait) expired(round int) {
	w.mu.Lock()
	current := round == w.round
	w.mu.Unlock()
	if current {
		w.endAll("bgp-rib did not say in time that it selected its routes")
	}
}

// eventInstance answers the name an event's network instance has in w.tables.
func eventInstance(name string) string {
	if name == networkinstance.DefaultName {
		return ""
	}
	return name
}

// familyComplete removes what BGP did not select again in one family of one
// instance. The family counts as ended first, so nothing claims that its routes
// are kept while they go. The same holds for another family that uses this
// forwarding table and still waits: when the table holds a route to remove, it
// counts as swept first. The number that RemoveStaleFamily answers comes too late
// for that.
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed."
func (w *wait) familyComplete(event *ribevents.FamilySelectionCompleteEvent) {
	if event == nil {
		return
	}
	instance := eventInstance(event.NetworkInstance)
	table, pathInstances := ribevents.LocRIBReleaseTargets(event.Family)
	rib, used := w.env.tables.Lookup(w.tables[instance])
	sweeps := false
	if used { // else no route ever needed this table, so it holds no stale one
		sweeps = holdsStale(rib, table, pathInstances)
	}
	w.mu.Lock()
	_, waiting := w.waiting[instance]
	if waiting {
		w.ended[instanceFamily{instance: instance, family: event.Family}] = struct{}{}
		if sweeps {
			w.swept[instanceFamily{instance: instance, family: table}] = struct{}{}
		}
	}
	w.mu.Unlock()
	if !waiting {
		return
	}
	if !sweeps {
		return // a route put back since holdsStale looked goes with its instance
	}
	for _, pathInstance := range pathInstances {
		rib.RemoveStaleFamily(table, Source, pathInstance)
	}
}

// holdsStale reports whether RemoveStaleFamily has a path of BGP to remove from table
// under one of pathInstances. As there, a path that lost its prefix to a better one
// counts too.
func holdsStale(rib *locrib.RIB, table family.Family, pathInstances []uint32) bool {
	found := false
	rib.Iterate(table, func(_ netip.Prefix, group locrib.PathGroup) bool {
		for i := range group.Paths {
			path := &group.Paths[i]
			if path.Stale && path.Source == Source && slices.Contains(pathInstances, path.Instance) {
				found = true
			}
		}
		return !found
	})
	return found
}

// instanceComplete ends the wait of one instance, and the whole wait with the
// last one.
func (w *wait) instanceComplete(event *ribevents.SelectionCompleteEvent) {
	if event == nil {
		return
	}
	instance := eventInstance(event.NetworkInstance)
	w.mu.Lock()
	_, waiting := w.waiting[instance]
	delete(w.waiting, instance)
	last := waiting && len(w.waiting) == 0
	w.mu.Unlock()
	if !waiting {
		return
	}
	w.release(instance)
	if last {
		w.close()
	}
}

// release clears the note for fib-kernel and removes every stale candidate of
// one instance whose wait ended, and answers how many it removed.
func (w *wait) release(instance string) int {
	ribevents.ClearSelectionDeferredInInstance(instance)
	rib, used := w.env.tables.Lookup(w.tables[instance])
	// refuse-by-default: guards endAll -- a table no route ever needed has no store, so it holds no stale candidate
	if !used {
		return 0
	}
	return rib.RemoveStale(Source)
}

// close stops the timer and both subscriptions. Calling it again does nothing.
func (w *wait) close() {
	w.mu.Lock()
	unsubscribe := w.unsubscribe
	w.unsubscribe = nil
	if w.timer != nil {
		w.timer.Stop()
	}
	w.mu.Unlock()
	for _, end := range unsubscribe {
		end()
	}
}

// endAll ends the wait of every instance that still runs one.
func (w *wait) endAll(why string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	waiting := w.waiting
	w.waiting = nil
	w.mu.Unlock()
	w.close()
	if len(waiting) == 0 {
		return
	}
	removed := 0
	for instance := range waiting {
		removed += w.release(instance)
	}
	slogutil.Logger("bgp.gr").Info("BGP keeps the routes of the last run no longer", "reason", why, "removed", removed)
}
