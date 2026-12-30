// Design: docs/architecture/plugin/rib-storage-design.md -- when a deferred family and a network instance are complete
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, stale routes removed after route selection
// Related: selection_deferral.go -- the hold of one instance, which reports its releases here
// Related: rib_vrf_runtime.go -- ribPlugin.installConfig, which plans the wait of every instance

package rib

import (
	"maps"
	"slices"
	"sync"
	"time"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// selectionCompletion decides when bgp-rib announces that a family, and then a
// whole network instance, finished its deferred route selection.
//
// An instance is fed by another when its import rules or its import route
// targets take routes from it. A family is complete in an instance once that
// instance and each one that feeds it released the family, and the instance is
// complete once none of them defers any family. An instance that defers nothing
// counts as having released every family. Without the wait for the feeders, the
// daemon would remove the retained routes an instance imported, and the feeder
// would bring them back later.
//
// The rule reads the release of a feeder and never its announcement, so two
// instances that feed each other do not wait for ever.
//
// Safe for concurrent use. mu is never held while an event is sent. Events are
// sent one at a time, in the order they were decided: a call that finds another
// one sending leaves its events to it and returns.
type selectionCompletion struct {
	mu        sync.Mutex
	instances map[string]*instanceSelection
	feeds     map[string][]selectionFeed // of the configuration in force; replaced, never written
	unsettled map[string]struct{}        // instances whose new RIB has no hold, until settle
	outbox    []func()
	sending   bool
}

// instanceSelection is the state of one network instance.
type instanceSelection struct {
	bound     time.Duration              // how long its own hold can last, zero when it has none
	deferring bool                       // its own hold still runs
	released  map[family.Family]struct{} // what its own hold released and reselected
	feeds     []selectionFeed
	announced map[family.Family]struct{}
	planned   bool // plan read its feeders, so it can be judged
	complete  bool
}

// selectionFeed says that routes of sourceFamily in the instance source are
// imported into family of the instance that holds the feed.
type selectionFeed struct {
	source       string
	sourceFamily family.Family
	family       family.Family
}

func newSelectionCompletion() *selectionCompletion {
	return &selectionCompletion{
		instances: make(map[string]*instanceSelection),
		unsettled: make(map[string]struct{}),
	}
}

func newInstanceSelection() *instanceSelection {
	return &instanceSelection{
		released:  make(map[family.Family]struct{}),
		announced: make(map[family.Family]struct{}),
	}
}

// begin starts the wait of one start of BGP. bounds holds one key for every
// network instance of the configuration, with zero for one that defers nothing.
// It forgets the wait of an earlier start, except a hold that still runs. When
// every bound is zero nothing is announced. An instance that has a bound and no RIB
// here has zero in bounds, and the caller MUST pass it to defersNothing next.
//
// The caller MUST arm the hold of each instance with a bound above zero next: its
// end is what completes the instance.
func (c *selectionCompletion) begin(bounds map[string]time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.instances, func(_ string, entry *instanceSelection) bool { return !entry.deferring })
	clear(c.unsettled)
	feeds := maps.Clone(c.feeds)
	if feeds == nil {
		feeds = make(map[string][]selectionFeed, len(bounds))
	}
	for instance, bound := range bounds {
		if _, known := feeds[instance]; !known {
			feeds[instance] = nil
		}
		if bound <= 0 {
			continue
		}
		if c.instances[instance] != nil {
			continue
		}
		entry := newInstanceSelection()
		entry.bound = bound
		entry.deferring = true
		c.instances[instance] = entry
	}
	c.feeds = feeds
	c.planLocked()
}

// resume starts the wait of one network instance again, because its RIB is back
// before its hold ended. bound is what is left of the hold. The other instances
// keep their state. Nothing is announced before the next plan.
//
// The caller MUST run the hold of the instance next: its end is what completes the
// instance.
func (c *selectionCompletion) resume(instance string, bound time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := newInstanceSelection()
	entry.bound = bound
	entry.deferring = true
	c.instances[instance] = entry
	delete(c.unsettled, instance)
}

// defersNothing completes an instance that this start of BGP gave a bound and that
// has no RIB here, so no hold will report its end. An instance that feeds it can
// still hold it back. It does nothing for an instance that has a state already.
func (c *selectionCompletion) defersNothing(instance string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.instances[instance] != nil {
		return
	}
	c.instances[instance] = newInstanceSelection()
	c.planLocked()
}

// returned records that an instance with a bound at this start of BGP has a new
// RIB, and that this RIB has no hold. The instance completes anew, because the
// daemon can have a new wait for it too. That waits for settle: the transaction
// that brought the RIB back can still be undone, and the hold then goes on.
//
// The caller MUST call settle once the transaction is accepted or undone.
func (c *selectionCompletion) returned(instance string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.instances, instance)
	c.unsettled[instance] = struct{}{}
}

// settle completes each instance of returned, now that the configuration in force
// is final.
func (c *selectionCompletion) settle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.unsettled) == 0 {
		return
	}
	for instance := range c.unsettled {
		if c.instances[instance] == nil {
			c.instances[instance] = newInstanceSelection()
		}
	}
	clear(c.unsettled)
	c.planLocked()
}

// plan gives every network instance the ones that feed it. feeds holds one key
// for each instance of the configuration, fed or not. It runs at each accepted
// configuration, and begins no wait.
func (c *selectionCompletion) plan(feeds map[string][]selectionFeed) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.feeds = feeds
	c.planLocked()
}

// planLocked reads c.feeds into the state of each instance. When a hold runs, an
// instance that has none joins the wait too: it says how long it can wait when
// something that defers feeds it, and is complete at once otherwise. When no
// hold runs, no instance joins: one that had a bound at this start has its state
// from begin, defersNothing or settle already. An instance that waits for settle
// never joins here. Caller MUST hold c.mu.
func (c *selectionCompletion) planLocked() {
	feeds := c.feeds
	var longest time.Duration
	for _, entry := range c.instances {
		if entry.deferring {
			longest = max(longest, entry.bound)
		}
	}
	for _, instance := range slices.Sorted(maps.Keys(feeds)) {
		entry := c.instances[instance]
		if entry == nil {
			if longest == 0 {
				continue
			}
			if _, waits := c.unsettled[instance]; waits {
				continue
			}
			entry = newInstanceSelection()
			c.instances[instance] = entry
		}
		entry.feeds = feeds[instance]
		if entry.planned {
			continue
		}
		entry.planned = true
		if c.waitsLocked(entry) {
			// A fed instance can wait as long as its feeder, so every
			// instance carries the longest bound.
			c.outbox = append(c.outbox, func() { emitSelectionDeferred(instance, longest) })
		}
	}
	c.announceLocked()
}

// familyReleased records that instance released fam, reselected it and
// published the result, imports into other instances included.
func (c *selectionCompletion) familyReleased(instance string, fam family.Family) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.instances[instance]
	if entry == nil {
		return
	}
	entry.released[fam] = struct{}{}
	c.announceLocked()
}

// holdEnded records that instance defers no family any more.
func (c *selectionCompletion) holdEnded(instance string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.instances[instance]
	if entry == nil {
		return
	}
	entry.deferring = false
	c.announceLocked()
}

// remove forgets an instance whose RIB is gone. It feeds nothing any more.
func (c *selectionCompletion) remove(instance string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.instances, instance)
	delete(c.unsettled, instance)
	c.announceLocked()
}

// stop ends every wait without announcing anything, and clears the note of each
// instance that still waited.
func (c *selectionCompletion) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for instance, entry := range c.instances {
		if !entry.complete {
			ribevents.ClearSelectionDeferredInInstance(instance)
		}
	}
	clear(c.instances)
	clear(c.unsettled)
	c.outbox = nil
}

// selected reports whether the instance released fam. An instance that is not
// known here, or that has no hold, defers nothing.
func (s *instanceSelection) selected(fam family.Family) bool {
	if s == nil {
		return true
	}
	if !s.deferring {
		return true
	}
	_, released := s.released[fam]
	return released
}

// waitsLocked reports whether entry, or an instance that feeds it, still defers
// a family. Caller MUST hold c.mu.
func (c *selectionCompletion) waitsLocked(entry *instanceSelection) bool {
	if entry.deferring {
		return true
	}
	for _, feed := range entry.feeds {
		source := c.instances[feed.source]
		if source == nil {
			continue
		}
		if source.deferring {
			return true
		}
	}
	return false
}

// familySelectedLocked reports whether entry and each instance that feeds fam
// into it released the family. Caller MUST hold c.mu.
func (c *selectionCompletion) familySelectedLocked(entry *instanceSelection, fam family.Family) bool {
	if !entry.selected(fam) {
		return false
	}
	for _, feed := range entry.feeds {
		if feed.family != fam {
			continue
		}
		if !c.instances[feed.source].selected(feed.sourceFamily) {
			return false
		}
	}
	return true
}

// announceLocked decides what became complete and sends it. A family that no
// hold ever saw is not announced by itself: the completion of the instance
// covers it. Caller MUST hold c.mu.
func (c *selectionCompletion) announceLocked() {
	for _, instance := range slices.Sorted(maps.Keys(c.instances)) {
		entry := c.instances[instance]
		if !entry.planned {
			continue
		}
		if entry.complete {
			continue
		}
		for fam := range entry.released {
			c.announceFamilyLocked(instance, entry, fam)
		}
		for _, feed := range entry.feeds {
			source := c.instances[feed.source]
			if source == nil {
				continue
			}
			if _, released := source.released[feed.sourceFamily]; released {
				c.announceFamilyLocked(instance, entry, feed.family)
			}
		}
		if !c.waitsLocked(entry) {
			entry.complete = true
			c.outbox = append(c.outbox, func() { emitSelectionComplete(instance) })
		}
	}
	c.sendLocked()
}

func (c *selectionCompletion) announceFamilyLocked(instance string, entry *instanceSelection, fam family.Family) {
	if _, announced := entry.announced[fam]; announced {
		return
	}
	if !c.familySelectedLocked(entry, fam) {
		return
	}
	entry.announced[fam] = struct{}{}
	c.outbox = append(c.outbox, func() { emitFamilySelectionComplete(instance, fam) })
}

// sendLocked sends the outbox in order, releasing c.mu around each event: a
// subscriber runs inside the call, and a forked bgp-rib waits for the daemon.
// Caller MUST hold c.mu.
func (c *selectionCompletion) sendLocked() {
	if c.sending {
		return
	}
	c.sending = true
	for len(c.outbox) > 0 {
		send := c.outbox[0]
		c.outbox = c.outbox[1:]
		c.mu.Unlock()
		send()
		c.mu.Lock()
	}
	c.sending = false
}

// selectionFeeds reads which instances feed which, with one key for every
// network instance of cfg. The default instance is "".
//
// An import rule passes on what route targets brought into its source, so it is
// fed by the feeders of those too. No other import is passed on to a third
// instance (captureLeakSnapshot, captureL3VPNSnapshotLocked).
func selectionFeeds(cfg *ribPluginConfig) map[string][]selectionFeed {
	feeds := map[string][]selectionFeed{"": nil}
	for name := range cfg.instances {
		feeds[normalizeInstanceName(name)] = nil
	}
	for name := range cfg.l3vpn {
		feeds[normalizeInstanceName(name)] = nil
	}
	for _, entry := range configvalue.ListEntries(cfg.rawNetwork[ni.InstanceListKey]) {
		feeds[normalizeInstanceName(entry.Key)] = nil
	}
	targetFeeds := routeTargetFeeds(cfg.l3vpn)
	for instance, taken := range targetFeeds {
		feeds[instance] = append(feeds[instance], taken...)
	}
	for i := range cfg.imports {
		addImportRuleFeeds(feeds, targetFeeds, &cfg.imports[i])
	}
	return feeds
}

// addImportRuleFeeds adds what `import from <instance>` takes: the routes the
// source instance selected from its peers, and those it took by route target.
func addImportRuleFeeds(feeds, targetFeeds map[string][]selectionFeed, rule *configredist.InstanceImportRule) {
	target := normalizeInstanceName(rule.TargetInstance)
	source := normalizeInstanceName(rule.SourceInstance)
	add := func(fam family.Family) {
		feeds[target] = append(feeds[target], selectionFeed{source: source, sourceFamily: fam, family: fam})
		for _, passed := range targetFeeds[source] {
			if passed.family == fam {
				feeds[target] = append(feeds[target], passed)
			}
		}
	}
	if rule.IPv4.Enabled {
		add(family.IPv4Unicast)
	}
	if rule.IPv6.Enabled {
		add(family.IPv6Unicast)
	}
}

// routeTargetFeeds reads what import route targets take: the VPN routes of the
// peers of the default instance, and the unicast routes of an instance of this
// router that exports one of the targets.
func routeTargetFeeds(vrfs map[string]l3vpnVRFConfig) map[string][]selectionFeed {
	feeds := make(map[string][]selectionFeed, len(vrfs))
	for name := range vrfs {
		importTargets := vrfs[name].routeTargets.ImportWire
		if len(importTargets) == 0 {
			continue
		}
		target := normalizeInstanceName(name)
		for _, unicast := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
			feeds[target] = append(feeds[target], selectionFeed{
				sourceFamily: family.Family{AFI: unicast.AFI, SAFI: family.SAFIVPN}, family: unicast,
			})
			for other := range vrfs {
				if other == name {
					continue
				}
				if routeTargetIntersects(vrfs[other].routeTargets.ExportWire, importTargets) {
					feeds[target] = append(feeds[target], selectionFeed{
						source: normalizeInstanceName(other), sourceFamily: unicast, family: unicast,
					})
				}
			}
		}
	}
	return feeds
}

// emitSelectionDeferred notifies downstream FIB writers that BGP armed RFC 4724
// Section 4.1 selection deferral so they do not sweep preserved forwarding state
// before Selection_Deferral_Timer or End-of-RIB completes. longest is the longest
// bound of every instance. The release at that bound comes first, so the event
// carries the margin the daemon's own wait has too.
func emitSelectionDeferred(instance string, longest time.Duration) {
	maxDelay := longest + ribevents.SelectionReleaseMargin
	// A FIB writer that starts after the event reads the note instead.
	ribevents.NoteSelectionDeferredInInstance(instance, maxDelay)
	eb := getEventBus()
	if eb == nil {
		return
	}
	if _, err := ribevents.SelectionDeferred.Emit(eb, &ribevents.SelectionDeferredEvent{NetworkInstance: instance, MaxDelay: maxDelay}); err != nil {
		logger().Warn("bgp-rib: selection-deferred emit failed", "code", codeDoctorBGPSelectedOutput, "error", err)
	}
}

// emitFamilySelectionComplete tells the daemon that BGP selected the routes of
// one family again and published them, so a route of the last run that is still
// marked stale in that family is not coming back.
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed."
func emitFamilySelectionComplete(instance string, fam family.Family) {
	eb := getEventBus()
	if eb == nil {
		return
	}
	if _, err := ribevents.FamilySelectionComplete.Emit(eb, &ribevents.FamilySelectionCompleteEvent{NetworkInstance: instance, Family: fam}); err != nil {
		logger().Warn("bgp-rib: family-selection-complete emit failed", "code", codeDoctorBGPSelectedOutput, "error", err)
	}
}

// emitSelectionComplete notifies downstream FIB writers that BGP finished
// deferred route selection across all families and published its selected
// routes (RFC 4724 Section 4.1), so remaining stale forwarding entries can now
// be swept.
func emitSelectionComplete(instance string) {
	ribevents.ClearSelectionDeferredInInstance(instance)
	eb := getEventBus()
	if eb == nil {
		return
	}
	if _, err := ribevents.SelectionComplete.Emit(eb, &ribevents.SelectionCompleteEvent{NetworkInstance: instance}); err != nil {
		logger().Warn("bgp-rib: selection-complete emit failed", "code", codeDoctorBGPSelectedOutput, "error", err)
	}
}
