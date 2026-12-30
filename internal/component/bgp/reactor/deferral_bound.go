// Design: docs/architecture/behavior/peer-lifecycle.md -- the startup convergence hold, one for each network instance
// Related: update_delay.go -- the hold of one instance
// Related: restart_start.go -- RestartingStart, and the wait of the retained routes
// Related: ../config/register.go -- recordRunningRoutes, which asks SelectsAfterRestart
// Related: reactor.go -- preparePeerStartupByKey, the one caller
// Related: register_doctor_selection.go -- the warning of a hold whose selection nobody reported
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the upper bound of a deferred route selection

package reactor

import (
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/grmarker"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// deferralBound is the typed handle of bgp:deferral-bound. bgp-rib arms its own
// deferral of route selection on it, internal or forked.
var deferralBound = events.Register[bgpevents.DeferralBound](
	bgpevents.Namespace, bgpevents.EventDeferralBound)

// DeferralBound answers how long an instance with this setting defers at most,
// and whether that is the default. restarting says that BGP ran before this
// start, and gracefulRestart that a peer of the instance declares graceful
// restart. An operator who wrote a value gets that value at every start, and a
// written zero defers nothing.
//
// RFC 4724 Section 4.1: "However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers (excluding the ones with the "Restart State" bit set in the received capability and excluding the ones that do not advertise the graceful restart capability) or (b) the Selection_Deferral_Timer referred to below has expired."
func (u UpdateDelay) DeferralBound(restarting, gracefulRestart bool) (bound time.Duration, byDefault bool) {
	if u.Enabled() {
		return u.MaxDelay, false
	}
	if u.Off {
		return 0, false
	}
	if !restarting {
		return 0, false
	}
	if !gracefulRestart {
		return 0, false
	}
	return retainedroutes.DefaultMaxDelay, true
}

// instanceDeferral is what one start of BGP decided for one network instance.
type instanceDeferral struct {
	instance      string        // "" for the default one
	bound         time.Duration // zero: the instance defers nothing
	byDefault     bool
	establishWait time.Duration // zero: only bound and convergence end the hold
	awaited       []*Peer
}

// deferAtStart decides once for each start of BGP how long every network
// instance defers, and tells the three that act on it: the hold of each instance,
// the wait of the retained routes, and bgp-rib over the bus. Every plugin MUST
// have declared its capabilities, and no peer may have started. A later call does
// nothing, so a reload that adds or changes max-delay arms nothing.
//
// Each hold is armed before the event is sent, so a selection that is reported at
// once finds its hold. When a process got the event, the holds also wait for that
// report, for the longest bound of all instances and a margin: an instance that
// imports the routes of another one is selected after it.
//
// configured is every peer about to start. The caller MUST NOT hold r.mu.
func (r *Reactor) deferAtStart(configured map[peerKey]*Peer) {
	now := r.clock.Now()
	if !r.deferralStart.CompareAndSwap(nil, &now) {
		return
	}

	deferrals := r.instanceDeferrals(configured)
	holds := make(map[string]*updateDelayHold)
	event := bgpevents.DeferralBound{Instances: make([]bgpevents.InstanceDeferralBound, 0, len(deferrals))}
	var longest time.Duration
	for i := range deferrals {
		deferral := &deferrals[i]
		longest = max(longest, deferral.bound)
		event.Instances = append(event.Instances, bgpevents.InstanceDeferralBound{
			NetworkInstance: deferral.instance,
			Seconds:         uint16(deferral.bound / time.Second), //nolint:gosec // the schema bounds max-delay at 3600 seconds
			Default:         deferral.byDefault,
		})
		if deferral.bound == 0 {
			continue
		}
		hold := &r.updateDelay
		if deferral.instance != "" {
			hold = &updateDelayHold{}
			holds[deferral.instance] = hold
		}
		hold.armInstance(r.ctx, r.clock, deferral)
	}
	r.instanceHolds.Store(&holds)

	if r.restartStart != nil {
		r.restartStart.BoundsDecided(longest)
	}
	if r.publishDeferralBound(event) == 0 {
		return // Nobody was told of the bound, so nobody reports a selection.
	}
	limit := longest + ribevents.SelectionReleaseMargin
	r.updateDelay.awaitSelection(r.clock, limit)
	for _, hold := range holds {
		hold.awaitSelection(r.clock, limit)
	}
}

// subscribeSelectionComplete tells the hold of a network instance that the routes
// of the instance are selected. The event reaches the bus the same way from a
// plugin inside the daemon and from a forked one. MUST run after SetEventBus and
// before the peers start (deferAtStart).
func (r *Reactor) subscribeSelectionComplete() {
	if r.eventBus == nil {
		return
	}
	unsubscribe := ribevents.SelectionComplete.Subscribe(r.eventBus, r.onSelectionComplete)
	r.eventBusUnsubs = append(r.eventBusUnsubs, unsubscribe)
}

// onSelectionComplete runs on the goroutine of the process that reports, inside its
// emit. So it takes the lock of that one hold and never r.mu, and the initial syncs
// it releases run on goroutines of their own.
func (r *Reactor) onSelectionComplete(event *ribevents.SelectionCompleteEvent) {
	if event == nil {
		return
	}
	r.updateDelayOf(event.NetworkInstance).selectionComplete()
}

// publishDeferralBound sends the bounds to bgp-rib, and answers how many processes
// got them. The events of the peers that start next follow it in the queue of the
// same process.
func (r *Reactor) publishDeferralBound(event bgpevents.DeferralBound) int {
	if r.eventBus == nil {
		return 0
	}
	receivers, err := deferralBound.Emit(r.eventBus, event)
	if err != nil {
		reactorLogger().Warn("bgp-rib was not told how long to defer route selection, so it selects routes at once",
			"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
			"why", "ze still holds back every advertisement until its own deferral ends",
			"fix", bgpserver.PluginEventsUndeliveredFix, "error", err)
	}
	return receivers
}

// instanceDeferrals decides the bound of every network instance of the
// configuration, the default one first. An instance with no bgp block is in the
// answer too, with the bound zero.
func (r *Reactor) instanceDeferrals(configured map[peerKey]*Peer) []instanceDeferral {
	names := r.activeInstances()
	declared, err := networkinstance.ParseMap(r.RunningTree())
	if err != nil {
		// The configuration was validated before a start, so this is a defect.
		reactorLogger().Warn("bgp cannot read the network instances, so one with no bgp block keeps its old routes until a timer ends their wait",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", "ze config validate", "error", err)
	} else {
		for _, instance := range declared.Named() {
			if !slices.Contains(names, instance.Name) {
				names = append(names, instance.Name)
			}
		}
	}

	restarting := r.RestartingStart()
	out := make([]instanceDeferral, 0, len(names))
	for _, name := range names {
		settings, groups := r.deferralInputs(name)
		awaited, keptDown := awaitedPeers(configured, name)
		deferral := instanceDeferral{instance: name, establishWait: settings.EstablishWait, awaited: awaited}
		// A neighbor that `shutdown` keeps down can send nothing. When the
		// instance has no other one, there is nobody to wait for.
		if keptDown == 0 || len(awaited)+len(groups) > 0 {
			gracefulRestart := restarting && r.declaresGracefulRestart(awaited, groups)
			deferral.bound, deferral.byDefault = settings.DeferralBound(restarting, gracefulRestart)
			if gracefulRestart {
				// RFC 4724 Section 4.1 ends the wait of a Restarting Speaker at
				// (a) every End-of-RIB or (b) the timer (DeferralBound).
				// establish-wait is neither, so it ends no such wait.
				deferral.establishWait = 0
			}
		}
		out = append(out, deferral)
	}
	return out
}

// awaitedPeers answers the neighbors of one network instance that its hold waits
// for, and how many it leaves out because `shutdown` keeps them down.
func awaitedPeers(configured map[peerKey]*Peer, instance string) (awaited []*Peer, keptDown int) {
	for key, peer := range configured {
		if key.instance != instance {
			continue
		}
		static, down := peer.startupHoldFacts()
		switch {
		case !static:
		case down:
			keptDown++
		default:
			awaited = append(awaited, peer)
		}
	}
	return awaited, keptDown
}

// startupHoldFacts answers whether the configuration names this neighbor itself,
// and whether its `shutdown` container, or the one of its group, keeps it down. A
// startup hold waits for a neighbor that is static and not down. A member of a
// dynamic group is not static: it can be here because it connected before the
// peers started. The answer is that of the configuration alone, which bgp-rib
// reads too, so `request peer <selector> enable` does not change it.
func (p *Peer) startupHoldFacts() (static, down bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return !p.settings.IsDynamic, p.settings.AdminShutdown.Held
}

// deferralInputs answers what the operator wrote for one instance, and those of
// its dynamic groups that can have a member. An instance with no bgp block has
// neither.
func (r *Reactor) deferralInputs(instance string) (UpdateDelay, []*DynamicGroupConfig) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	groups := slices.DeleteFunc(slices.Clone(r.dynamicGroupsLocked(instance)), func(group *DynamicGroupConfig) bool {
		return group.Settings != nil && group.Settings.AdminShutdown.Held
	})
	if instance == "" {
		return r.config.UpdateDelay, groups
	}
	if configured := r.instances[instance]; configured != nil {
		return configured.UpdateDelay, groups
	}
	return UpdateDelay{}, groups
}

// declaresGracefulRestart reports whether Ze offers graceful restart to one of
// peers, or to the members of one of groups. A member can come back after the
// restart like any other peer, and its group is all that is known of it now.
func (r *Reactor) declaresGracefulRestart(peers []*Peer, groups []*DynamicGroupConfig) bool {
	declares := func(declared []plugin.InjectedCapability) bool {
		_, declaration := grmarker.RestartWindow(declared)
		return declaration != nil
	}
	for _, peer := range peers {
		if declares(peer.pluginCapabilityDeclarations()) {
			return true
		}
	}
	for _, group := range groups {
		if group.Settings != nil && declares(r.capabilityDeclarationsFor(group.Settings)) {
			return true
		}
	}
	return false
}

// updateDelayOf answers the hold of one network instance. An instance that
// defers nothing, and one that this start did not know, gets a hold that was
// never armed, so its peers advertise at once. One that a reload removed and
// added again gets the hold of the start, with what is left of its bound.
//
// It takes no lock: the end of a session reads it, and a caller of that can hold
// r.mu. Safe for concurrent use.
func (r *Reactor) updateDelayOf(instance string) *updateDelayHold {
	name := canonicalInstance(instance)
	if name == "" {
		return &r.updateDelay
	}
	if holds := r.instanceHolds.Load(); holds != nil {
		if hold := (*holds)[name]; hold != nil {
			return hold
		}
	}
	return &updateDelayHold{}
}

// SelectsAfterRestart reports whether the route selection of a restarting start is
// not over in some network instance. Until then the selected routes are not all the
// routes that a peer can still hold from the run before.
//
// The wait of the retained routes knows it for the first reactor of the daemon. A
// later one has no such wait, so its own holds answer too. Before deferAtStart BGP
// selected nothing. Where nothing defers, as with max-delay 0, there is no
// selection to wait for. Like updateDelayOf, it takes no lock of the reactor. Safe
// for concurrent use.
func (r *Reactor) SelectsAfterRestart() bool {
	if !r.RestartingStart() {
		return false
	}
	if r.restartStart.Selecting() {
		return true
	}
	if r.deferralStart.Load() == nil {
		return true
	}
	if r.updateDelay.running() {
		return true
	}
	if holds := r.instanceHolds.Load(); holds != nil {
		for _, hold := range *holds {
			if hold.running() {
				return true
			}
		}
	}
	return false
}

// settleStartupHolds tells each running hold which neighbors an accepted reload
// left (updateDelayHold.settleExpected). An instance that the reload removed is
// left alone: a later reload can add it again, and its hold then goes on. The
// caller MUST NOT hold r.mu.
func (r *Reactor) settleStartupHolds() {
	r.settleStartupHold("", &r.updateDelay)
	if holds := r.instanceHolds.Load(); holds != nil {
		for instance, hold := range *holds {
			r.settleStartupHold(instance, hold)
		}
	}
}

func (r *Reactor) settleStartupHold(instance string, hold *updateDelayHold) {
	if !hold.running() {
		return
	}
	r.mu.RLock()
	peers := r.peerMapLocked(instance)
	present := peers != nil
	configured := make(map[netip.AddrPort]*Peer, len(peers))
	for key, peer := range peers {
		if static, down := peer.startupHoldFacts(); static && !down {
			configured[key] = peer
		}
	}
	r.mu.RUnlock()
	if present {
		hold.settleExpected(configured)
	}
}
