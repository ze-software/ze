// RFC: standards/rfc/short/rfc9568.md -- VRRPv3 engine behavior (Sections 6.4, 7.1)
// RFC: standards/rfc/short/rfc3768.md -- VRRPv2 engine behavior (Sections 6.4, 7.1)
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- per-instance worker: FSM executor + rx decode
//
// One worker goroutine owns one virtual router. It is the ONLY executor of the
// FSM's action values (spec-vrrp-2 is a pure function of events -> actions) and
// the only owner of the three clock.Timers, so the FSM itself never touches a
// clock, a socket, or the kernel.
//
// Timer staleness is handled by generation echo: every Start*Timer action
// carries a Gen; the worker echoes that Gen back in the matching *Expired event
// and the FSM drops an expiry whose Gen it no longer recognizes. That turns the
// classic "timer already fired while we were resetting it" race into a
// deterministic, testable rule (spec-vrrp-2 Timer Generations).
package vrrp

import (
	"errors"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
)

// eventQueueDepth bounds the per-instance event queue. A VRRP instance handles
// roughly one advert per interval plus timer expiries, so this is orders of
// magnitude above steady state; it exists to absorb an advert flood without
// blocking the shared transport reader.
const eventQueueDepth = 64

// ownerPrefix namespaces this plugin's address-owner strings.
const ownerPrefix = "vrrp:"

// instance is one running virtual router: the FSM, its timers, its transport
// handle, and the kernel-side effects the FSM asks for.
type instance struct {
	// mu serializes every touch of spec and machine.
	//
	// fsm.Instance is documented single-threaded and holds no locks of its own,
	// but three goroutines reach an instance: its worker (timer expiries, rx
	// events), the config-apply caller (reconfigure), and a show handler
	// (snapshot). Serializing here preserves the FSM's one-caller-at-a-time
	// contract without pushing lock discipline into the pure state machine.
	// Held across action execution: an action is a socket write or a registry
	// call, never a callback into this instance, so it cannot deadlock.
	mu sync.Mutex

	spec GroupSpec
	key  transport.InstanceKey
	dev  string // macvlan device name (also the address-owner interface)
	own  string // address-owner string: "vrrp:<device>" (per-instance, see D-1)

	// devIndex is the kernel index that dev had when its sockets opened. The name alone does
	// not say whether they still work: a macvlan can be made again under the same name. It is
	// 0 on a platform without deviceIndex.
	devIndex int

	// misplaced reports whether the sockets are on a device that is gone, because the card of
	// spec is another one or the macvlan was made again. Such an instance MUST NOT run: it
	// hears no peer and would declare itself Active. Only the engine can build it again. nil
	// never says so.
	misplaced func(spec GroupSpec) bool

	machine *fsm.Instance
	clk     clock.Clock
	deps    engineDeps

	events chan fsm.Event
	stop   chan struct{}
	done   chan struct{}
	// rewatch asks the worker to re-subscribe its link watch, because the set
	// of devices it must watch changed. Buffered by one and non-blocking to
	// send: the worker re-derives the wanted set when it wakes, so two signals
	// reach the same subscription as one.
	rewatch chan struct{}

	// Timers are owned solely by this worker; nil when unarmed.
	masterDown clock.Timer
	advert     clock.Timer
	preempt    clock.Timer

	// started is true between a readiness-driven Startup and its Shutdown. It
	// gates the FSM so link churn cannot restart a running router, and so a
	// router never advertises from a parent it cannot actually serve.
	started bool

	// trackDown names the tracked interfaces that are down right now, in
	// spec.TrackedInterfaces order (sorted by name). It is the state
	// evaluateTracking recomputes on every link event, and the decrement the
	// FSM runs with is derived from it rather than stored beside it.
	trackDown []string

	// prio0Sent/prio0Received count Priority-0 advertisements. The transport
	// never parses payloads, so these are engine-owned (D-F).
	prio0Sent     uint64
	prio0Received uint64

	// ownerConflictLogNext is the earliest time noteOwnerConflict logs again.
	ownerConflictLogNext time.Time

	// checksumMismatch records IPv4 VRRPv3 packets discarded with ErrChecksum
	// whose checksum verifies under the opposite mode (RFC 9568 message-only vs
	// RFC 5798 pseudo-header). Surfaced by the vrrp-checksum-mismatch runtime
	// doctor check and cleared when that peer sends a valid advertisement or
	// the group's version/checksum mode changes.
	checksumMismatchCount    uint64
	checksumMismatchPeer     netip.Addr
	checksumMismatchPeerMode packet.ChecksumMode
	checksumMismatchLogNext  time.Time

	// source is the address this router's advertisements leave from, as the
	// transport last resolved it, and the FSM's tie-break operand. The zero
	// Addr is the named state "no source known": the transport then builds no
	// advertisement, and the FSM yields every equal-priority tie-break
	// (senderWinsTieBreak, fsm/fsm.go). syncSourceLocked is its only writer.
	source netip.Addr
}

// engineDeps are the seams the worker drives. Real implementations wrap the
// transport and the iface component; tests substitute fakes, which is what lets
// the whole action-execution contract be unit-tested off-Linux.
type engineDeps struct {
	sendAdvert     func(key transport.InstanceKey, priority uint8, intervalMs int) error
	updateAdvert   func(key transport.InstanceKey, params transport.AdvertParams) error
	announceMaster func(key transport.InstanceKey, vips []netip.Addr)
	installVIPs    func(dev, owner string, cidrs []string) error
	removeVIPs     func(owner string)
	recordRxError  func(key transport.InstanceKey, reason string)
	emitState      func(spec GroupSpec, from, to fsm.State, reason string)

	// setAcceptFilter publishes one instance's RFC 9568 Section 6.4.3
	// acceptance decision to the dataplane: accept false suppresses local
	// delivery for the virtual addresses, accept true withdraws the
	// suppression. The caller MUST call clearAcceptFilter when the instance
	// stops holding those addresses (acceptfilter.go).
	setAcceptFilter func(instanceOwner string, vips []netip.Addr, accept bool) error
	// clearAcceptFilter withdraws the instance's suppression entry. It MUST be
	// called after setAcceptFilter once the instance gives its addresses up, or
	// a drop rule outlives the state that asked for it.
	clearAcceptFilter func(instanceOwner string) error

	// setOwnerFilter stops the parent answering ARP and Neighbor Solicitations
	// for the virtual addresses it also holds as real addresses, which it would
	// answer with its physical MAC (ownerfilter.go). An empty vips withdraws
	// the entry. The caller MUST call clearOwnerFilter when the instance stops
	// holding those addresses on the virtual-MAC device.
	setOwnerFilter func(instanceOwner, parent string, vips []netip.Addr) error
	// clearOwnerFilter withdraws the instance's owner-filter entry. It MUST be
	// called after setOwnerFilter once the virtual-MAC device gives the
	// addresses up, or the parent stays silent for an address it again holds
	// alone.
	clearOwnerFilter func(instanceOwner string) error

	// setBackupFilter drops unicast addressed to the virtual-MAC device while
	// the instance is not Active (backupfilter.go). The caller MUST call
	// clearBackupFilter when the instance becomes Active and when it stops.
	setBackupFilter func(instanceOwner, device string) error
	// clearBackupFilter withdraws the instance's backup-filter entry. It MUST
	// be called after setBackupFilter once the instance is Active or stopped,
	// or the Virtual Router MAC stays a black hole.
	clearBackupFilter func(instanceOwner string) error

	// joinSolicitedNode makes the virtual-MAC device receive the
	// Solicited-Node groups of the IPv6 virtual addresses before they are
	// registered, because the iface reconcile installs them later and the
	// kernel joins a group only with its address (solicitednode_linux.go). The
	// caller MUST call leaveSolicitedNode when the instance stops being Active.
	joinSolicitedNode func(instanceOwner, device string, vips []netip.Addr) error
	// leaveSolicitedNode drops the memberships joinSolicitedNode took. It MUST
	// be called after joinSolicitedNode once the instance gives its addresses
	// up, or a Backup keeps receiving solicitations for them.
	leaveSolicitedNode func(instanceOwner string) error

	// parentReady reports whether the unit's device can host a virtual router:
	// operationally up, with an address of this family to source advertisements
	// from. Keyed on the PARENT, never on the macvlan: the kernel leaves a
	// macvlan's oper-state UP when its parent dies (measured, spec-vrrp-3 A-4
	// broken), so watching the macvlan would never notice a dead link.
	parentReady func(device, family string) bool
	// linkUp reports whether a tracked device is operationally up.
	//
	// The resolver error is returned rather than folded into false, because the
	// two are different facts: a device that is down, and a name that answers
	// no device at all. The caller counts both as DOWN and logs the second, so
	// a typo in a tracked name is visible in the log rather than inferred from
	// a priority (ai/rules/principles.md).
	linkUp func(device string) (bool, error)
	// watchLinks delivers a notification on every link change for ANY of the
	// devices: the parent this instance advertises from, plus every tracked
	// interface. The instance re-evaluates readiness and tracking from scratch
	// on each one, so a coarse "something changed" signal is enough and cannot
	// go stale. The returned cancel MUST be called when the device set changes
	// or the worker stops, or the subscriptions outlive the instance.
	watchLinks func(devices []string) (<-chan struct{}, func())
	// refreshAddresses tells the transport to re-resolve the parent's source
	// address (RFC 9568 Section 7.2: adverts are sourced from the sending
	// interface's primary address, which the transport caches).
	refreshAddresses func(key transport.InstanceKey)
	// advertSource reports the source address the transport writes on this
	// instance's advertisements, or false while it knows none. It is the local
	// operand of the equal-priority tie-break, so it MUST answer with the
	// address on the wire and never with a configured stand-in.
	advertSource func(key transport.InstanceKey) (netip.Addr, bool)
}

// newInstance builds a worker. The caller starts it with run().
func newInstance(spec GroupSpec, key transport.InstanceKey, dev string, clk clock.Clock, deps engineDeps) *instance {
	return &instance{
		spec:    spec,
		key:     key,
		dev:     dev,
		own:     ownerString(dev),
		machine: fsm.New(clk),
		clk:     clk,
		deps:    deps,
		events:  make(chan fsm.Event, eventQueueDepth),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		rewatch: make(chan struct{}, 1),
	}
}

// ownerString is the address-owner identity for one instance.
//
// Per-instance (not a shared "vrrp" owner) because UnregisterOwnedAddresses
// removes an owner from EVERY interface it holds
// (internal/component/iface/address_owner.go:122-137) and is the sole populator
// of staleIfaces (:126-129), which is what guarantees the kernel prune pass. A
// single shared owner therefore could not drop one instance's VIPs without
// dropping all of them (spec-vrrp-5 D-1).
func ownerString(dev string) string {
	var tb textbuf.Buffer
	return tb.Str(ownerPrefix).Str(dev).String()
}

// send queues an event. A full queue drops the event and says so: VRRP is
// soft-state, so a dropped advert is indistinguishable from one the network
// lost and the next interval re-establishes the truth -- but a queue this deep
// filling up means the worker is wedged, which an operator must see.
func (in *instance) send(ev fsm.Event) {
	select {
	case in.events <- ev:
	case <-in.stop:
	default:
		logger().Warn("vrrp: instance event queue full, dropping event",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family,
			"event", eventName(ev), "depth", eventQueueDepth)
	}
}

// eventName labels an event for logs without reflection on the hot path.
func eventName(ev fsm.Event) string {
	switch ev.(type) {
	case fsm.Startup:
		return "startup"
	case fsm.Shutdown:
		return "shutdown"
	case fsm.AdvertReceived:
		return "advert-received"
	case fsm.MasterDownExpired:
		return "master-down-expired"
	case fsm.AdvertTimerExpired:
		return "advert-timer-expired"
	case fsm.PreemptDelayExpired:
		return "preempt-delay-expired"
	case fsm.ConfigUpdated:
		return "config-updated"
	default:
		return "unknown"
	}
}

// run is the worker loop: one goroutine per instance, per
// ai/rules/goroutine-lifecycle.md (goroutine per lifecycle, not per event).
func (in *instance) run() {
	defer close(in.done)

	// Every state before the first promotion is not Active, and the macvlan
	// already exists, so its traffic is dropped from the start. The exit
	// withdraws the entry once stopInstance has run the Shutdown actions.
	in.setBackupDiscard()
	defer in.clearBackupDiscard()

	// Watch the parent and every tracked interface for link changes before the
	// first evaluation, so a change racing startup is not missed.
	var (
		changes <-chan struct{}
		cancel  func()
	)
	watch := func() {
		if in.deps.watchLinks == nil {
			return
		}
		if cancel != nil {
			cancel()
		}
		changes, cancel = in.deps.watchLinks(in.watchedDevices())
	}
	watch()
	defer func() {
		if cancel != nil {
			cancel()
		}
	}()

	// Tracking first: the decrement belongs in the config the Startup that
	// evaluateReadiness dispatches carries, or the first advertisement would go
	// out at the undecremented priority and be corrected a moment later.
	in.evaluateTracking()
	in.evaluateReadiness()
	for {
		select {
		case <-in.stop:
			in.stopInstance()
			return
		case <-in.rewatch:
			watch()
			in.evaluateTracking()
			in.evaluateReadiness()
		case <-changes:
			in.evaluateTracking()
			in.evaluateReadiness()
		case ev := <-in.events:
			in.dispatch(ev)
		}
	}
}

// watchedDevices is the set of kernel devices this instance needs link events
// for: the parent it advertises from, plus every tracked interface. Sorted and
// deduplicated, so a tracked interface that IS the parent is subscribed once
// and two configurations naming the same devices compare equal.
func (in *instance) watchedDevices() []string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return watchDevices(in.spec)
}

// watchDevices derives the watched device set from a spec. Free function
// because reconfigure compares the set BEFORE and AFTER the assignment, and
// only one of those two specs is the instance's own.
func watchDevices(spec GroupSpec) []string {
	devices := make([]string, 0, len(spec.TrackedInterfaces)+1)
	if spec.ParentDevice != "" {
		devices = append(devices, spec.ParentDevice)
	}
	for _, t := range spec.TrackedInterfaces {
		devices = append(devices, t.Name)
	}
	slices.Sort(devices)
	return slices.Compact(devices)
}

// evaluateTracking re-reads every tracked interface and rebuilds the set that
// is down, dispatching ConfigUpdated only when that set CHANGED.
//
// The change test is what keeps link churn off the wire: the watch fires for
// every event on every watched device, and masterConfigUpdated (fsm/fsm.go)
// sends an advertisement at once, so dispatching unconditionally would make an
// Active router advertise on every event the segment produces.
//
// It is idempotent, and it re-decides from current state rather than following
// the events, so a coalesced burst reaches the same answer as replaying each
// event would.
func (in *instance) evaluateTracking() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.evaluateTrackingLocked()
}

// evaluateTrackingLocked is evaluateTracking's body for callers holding mu.
func (in *instance) evaluateTrackingLocked() {
	down := in.trackedDownLocked()
	if slices.Equal(down, in.trackDown) {
		return
	}
	in.trackDown = down
	logger().Info("vrrp: tracked interface state changed, advertising a new priority",
		"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family,
		"tracked-down", down, "priority", in.spec.EffectivePriority(in.trackDecrementLocked()))
	// A router that has not started carries the new decrement into the Startup
	// that readiness dispatches next, so there is nothing to tell the FSM yet.
	if !in.started {
		return
	}
	in.dispatchLocked(fsm.ConfigUpdated{Config: in.fsmConfig()})
}

// trackedDownLocked reads the operational state of every tracked interface and
// returns the names that are down, in spec order (sorted by name).
//
// A name the resolver cannot answer counts as DOWN. An uplink Ze cannot find is
// not carrying traffic, so reading the failure as "up" would be a zero value
// that looks like an answer (ai/rules/principles.md). The error is logged at
// Warn, because a typo in a tracked name lowers this router's priority for good
// and the cause belongs in the log rather than in an operator's inference.
func (in *instance) trackedDownLocked() []string {
	if len(in.spec.TrackedInterfaces) == 0 {
		return nil
	}
	down := make([]string, 0, len(in.spec.TrackedInterfaces))
	for _, t := range in.spec.TrackedInterfaces {
		up, err := in.deps.linkUp(t.Name)
		if err != nil {
			logger().Warn("vrrp: tracked interface cannot be resolved, counting it as down",
				"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
				"tracked", t.Name, "priority-decrement", t.PriorityDecrement, "error", err)
			down = append(down, t.Name)
			continue
		}
		if !up {
			down = append(down, t.Name)
		}
	}
	return down
}

// trackDecrementLocked sums the decrements of the tracked interfaces that are
// down. uint16 because 16 entries of 254 do not fit a uint8.
//
// A name in trackDown that the current spec no longer tracks contributes
// nothing, which is what makes the value safe to read between a reconfigure and
// the re-evaluation its rewatch triggers.
func (in *instance) trackDecrementLocked() uint16 {
	var decrement uint16
	for _, t := range in.spec.TrackedInterfaces {
		if slices.Contains(in.trackDown, t.Name) {
			decrement += uint16(t.PriorityDecrement)
		}
	}
	return decrement
}

// evaluateReadiness starts or stops the virtual router to match the parent's
// usability. It is idempotent: the iface monitor fires on every link change, and
// re-deciding from scratch each time is what keeps link churn from restarting a
// healthy router.
func (in *instance) evaluateReadiness() {
	in.mu.Lock()
	defer in.mu.Unlock()

	// A link change can also mean the parent's addresses moved, and the
	// transport caches the advertisement source (RFC 9568 Section 7.2).
	if in.deps.refreshAddresses != nil {
		in.deps.refreshAddresses(in.key)
	}
	in.syncSourceLocked()

	ready := true
	if in.deps.parentReady != nil {
		ready = in.deps.parentReady(in.spec.ParentDevice, in.spec.Family)
	}
	if ready {
		if in.misplaced != nil {
			ready = !in.misplaced(in.spec)
		}
	}
	switch {
	case ready && !in.started:
		logger().Info("vrrp: parent usable, starting virtual router",
			"interface", in.spec.Interface, "device", in.spec.ParentDevice,
			"group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family)
		in.startupLocked()
	case !ready && in.started:
		// The parent is gone: stop claiming a link we cannot serve. A Master
		// still owes its peers the Priority-0 resignation, which Shutdown emits
		// (RFC 9568 Section 6.4.3) -- it may not reach them if the link is
		// truly dead, but it costs nothing and saves a full master-down
		// interval when the cause was administrative.
		logger().Warn("vrrp: parent unusable, stopping virtual router",
			"interface", in.spec.Interface, "device", in.spec.ParentDevice,
			"group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family)
		in.shutdownLocked()
	}
}

// startup dispatches Startup under mu. Kept for callers that force a start
// (tests); readiness drives it in production.
func (in *instance) startup() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.startupLocked()
}

// startupLocked starts the FSM. Building the config inside the lock matters:
// reading spec to construct the event and then locking would let a concurrent
// reconfigure change spec in between.
func (in *instance) startupLocked() {
	if in.started {
		return
	}
	in.started = true
	in.dispatchLocked(fsm.Startup{Config: in.fsmConfig()})
}

// shutdownLocked stops the FSM and cancels its timers.
func (in *instance) shutdownLocked() {
	if !in.started {
		return
	}
	in.started = false
	in.dispatchLocked(fsm.Shutdown{})
	in.cancelTimers()
}

// stopInstance is the worker's exit path.
func (in *instance) stopInstance() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.shutdownLocked()
	in.cancelTimers()
}

// shutdown stops the worker and waits for its Shutdown actions (including the
// Priority-0 advertisement a Master owes its peers) to be executed.
func (in *instance) shutdown() {
	close(in.stop)
	<-in.done
}

// dispatch runs one event through the FSM and executes the resulting actions in
// order. Ordering matters: the FSM emits, for example, InstallVIPs before
// AnnounceFailover, so the dataplane filters and the Solicited-Node memberships
// are in place and the addresses are registered before the failover is
// announced. Registering an address does not install it: the iface reconcile
// does that later, on its own worker, so the announcement can leave before the
// kernel holds the address.
func (in *instance) dispatch(ev fsm.Event) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.dispatchLocked(ev)
}

// dispatchLocked is dispatch's body for callers that already hold mu.
func (in *instance) dispatchLocked(ev fsm.Event) {
	for _, act := range in.machine.Handle(ev) {
		in.execute(act)
	}
}

// execute performs one action's side effect.
func (in *instance) execute(act fsm.Action) {
	switch a := act.(type) {
	case fsm.SendAdvert:
		in.doSendAdvert(a.Priority, a.AdvertIntervalMs)
	case fsm.SendAdvertZeroPriority:
		// RFC 9568 Section 6.4.3: on Shutdown the Active router sends an
		// ADVERTISEMENT with Priority 0 so Backups promote immediately instead
		// of waiting out the master-down interval.
		in.doSendAdvert(0, int(in.spec.AdvertIntervalMs))
		in.prio0Sent++
	case fsm.InstallVIPs:
		in.doInstallVIPs(a.VIPs)
	case fsm.RemoveVIPs:
		in.doRemoveVIPs()
	case fsm.AnnounceFailover:
		in.deps.announceMaster(in.key, in.spec.VIPs)
	case fsm.StartMasterDownTimer:
		in.masterDown = in.armTimer(in.masterDown, a.Duration, func() {
			in.send(fsm.MasterDownExpired{Gen: a.Gen})
		})
	case fsm.StartAdvertTimer:
		in.advert = in.armTimer(in.advert, a.Interval, func() {
			in.send(fsm.AdvertTimerExpired{Gen: a.Gen})
		})
	case fsm.StartPreemptDelayTimer:
		in.preempt = in.armTimer(in.preempt, a.Duration, func() {
			in.send(fsm.PreemptDelayExpired{Gen: a.Gen})
		})
	case fsm.StopPreemptDelayTimer:
		stopTimer(in.preempt)
		in.preempt = nil
	case fsm.StopTimers:
		in.cancelTimers()
	case fsm.EmitStateChange:
		in.deps.emitState(in.spec, a.From, a.To, a.Reason)
	default:
		// The action set is closed (fsm.Action is a sealed interface), so this
		// is unreachable unless spec-vrrp-2 grows an action without teaching the
		// executor about it. Say so rather than dropping it silently.
		logger().Error("vrrp: unhandled FSM action, feature will not work",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID)
	}
}

// doSendAdvert re-encodes from the action's fields and sends. The advert is
// never cached across sends: a priority or interval change must reach the wire
// on the very next advertisement (holo bug 8, spec R-5).
func (in *instance) doSendAdvert(priority uint8, intervalMs int) {
	params := transport.AdvertParams{
		Version:         in.spec.Version,
		Checksum:        in.spec.Checksum,
		Priority:        priority,
		AdverIntervalMS: uint32(intervalMs),
		VIPs:            in.spec.VIPs,
	}
	if err := in.deps.updateAdvert(in.key, params); err != nil {
		logger().Warn("vrrp: prepare advertisement failed",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family, "error", err)
		return
	}
	if err := in.deps.sendAdvert(in.key, priority, intervalMs); err != nil {
		logger().Warn("vrrp: send advertisement failed",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "family", in.spec.Family, "error", err)
	}
}

// doInstallVIPs registers the virtual addresses on the macvlan through the
// iface address-owner registry, which reconciles them onto the kernel device,
// and publishes the acceptance decision RFC 9568 Section 6.4.3 attaches to them:
// this router accepts packets addressed to a virtual address only if it is the
// address owner or Accept_Mode is True, and MUST NOT accept them otherwise.
// EffectiveAcceptMode (groups.go) is exactly that condition, with the Section
// 6.1 ownership exemption already folded in.
//
// The filter goes in FIRST, so the kernel never holds the address ahead of the
// rule that governs what it accepts.
//
// The Solicited-Node memberships go in before the addresses are registered.
// RFC 9568 Section 6.4.3 requires the Active router to be a member of each
// IPv6 address's Solicited-Node group, and the kernel joins one only when the
// iface reconcile adds the address, after this returns; a host's first
// solicitation would otherwise meet a filter that drops it.
//
// The owner filter goes in before the addresses too. For a virtual address the
// parent also holds as a real address, the parent answers ARP and Neighbor
// Solicitations with its physical MAC, which RFC 9568 Sections 8.1.2 and 8.2.2
// forbid; the filter drops those answers so only the virtual-MAC device's
// answers leave. Installed first, the worst case is a short window where no
// answer leaves, never one where the physical MAC does.
//
// A filter that fails to apply is an operator-visible error and does NOT stop
// the addresses being installed. The same section requires this router to answer
// ARP and Neighbor Solicitations for those addresses, and on Linux both follow
// from the address being present, so withholding it would answer one MUST NOT by
// breaking two MUSTs and take the gateway down with it. The filter's ledger keeps
// the change, and the retry worker publishes it again (filterretry.go). The ledger
// learns of each change from the ordered calls here and in doRemoveVIPs, so a retry
// never withdraws a rule ahead of the address it governs.
func (in *instance) doInstallVIPs(vips []netip.Addr) {
	accept := in.spec.EffectiveAcceptMode()
	if err := in.deps.setAcceptFilter(in.own, vips, accept); err != nil {
		logger().Error("vrrp: set accept-mode dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "accept", accept, "error", err)
	}
	// RFC 9568 Section 8.1.2, Section 8.2.2
	if err := in.deps.setOwnerFilter(in.own, in.spec.ParentDevice, in.spec.ownedVIPs(vips)); err != nil {
		logger().Error("vrrp: set address-owner dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "parent", in.spec.ParentDevice, "error", err)
	}
	// RFC 9568 Section 6.4.2, Section 6.4.3
	if err := in.deps.joinSolicitedNode(in.own, in.dev, vips); err != nil {
		logger().Error("vrrp: join the Solicited-Node groups of the virtual addresses failed; hosts' first Neighbor Solicitations for them may be dropped until the kernel installs the addresses and joins the groups itself. Check the device stack with `ip -d link show <device>` and the groups each device holds with `cat /proc/net/dev_mcast`",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "device", in.dev, "error", err)
	}
	if err := in.deps.installVIPs(in.dev, in.own, in.spec.vipCIDRs(vips)); err != nil {
		logger().Error("vrrp: install virtual addresses failed",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "device", in.dev, "error", err)
	}
	// RFC 9568 Section 6.4.3: the Active router forwards packets sent to the
	// Virtual Router MAC, so the Backup discard ends here.
	in.clearBackupDiscard()
}

// setBackupDiscard drops what the virtual-MAC device receives. A filter that
// fails to apply is an operator-visible error; the state change goes on, and the
// retry worker publishes the drop again.
func (in *instance) setBackupDiscard() {
	// RFC 9568 Section 6.4.2
	if err := in.deps.setBackupFilter(in.own, in.dev); err != nil {
		logger().Error("vrrp: set backup discard dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "error", err)
	}
}

// clearBackupDiscard withdraws the drop setBackupDiscard installed.
func (in *instance) clearBackupDiscard() {
	if err := in.deps.clearBackupFilter(in.own); err != nil {
		logger().Error("vrrp: withdraw backup discard dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "error", err)
	}
}

// doRemoveVIPs deregisters this instance's owner.
//
// Unregister (not an empty re-registration) because it is the only call that
// marks the interface stale and so guarantees the kernel address is pruned
// (address_owner.go:126-129); an empty registration would leave the VIP live on
// a Backup, which is the split-brain the whole protocol exists to prevent.
//
// The acceptance filter is withdrawn after the addresses, the reverse of
// doInstallVIPs, so the rule is never given up ahead of the address it governs.
// It is withdrawn at all because a drop rule that outlives this instance would
// silence an address the next Active router is allowed to answer on.
//
// The Solicited-Node memberships are dropped after the addresses are
// deregistered, the reverse of doInstallVIPs.
//
// The owner filter is withdrawn after the addresses for the same reason: once
// the virtual-MAC device no longer holds an owned address, the parent is its
// only holder and has to answer for it again.
//
// The backup discard goes in FIRST: the macvlan forwards what it receives with
// or without an address, so the drop, not the address removal, is what stops
// a router that is no longer Active from forwarding for the Virtual Router MAC.
func (in *instance) doRemoveVIPs() {
	in.setBackupDiscard()
	in.deps.removeVIPs(in.own)
	if err := in.deps.leaveSolicitedNode(in.own); err != nil {
		logger().Error("vrrp: leave the Solicited-Node groups of the virtual addresses failed",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "device", in.dev, "error", err)
	}
	if err := in.deps.clearAcceptFilter(in.own); err != nil {
		logger().Error("vrrp: withdraw accept-mode dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "error", err)
	}
	if err := in.deps.clearOwnerFilter(in.own); err != nil {
		logger().Error("vrrp: withdraw address-owner dataplane filter failed, and Ze tries again",
			"code", codeVRRPFilterWaiting,
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"device", in.dev, "error", err)
	}
}

// armTimer replaces any existing timer with a fresh one. The old timer is
// stopped first; a late callback from it is harmless because the FSM rejects an
// expiry whose Gen no longer matches.
func (in *instance) armTimer(existing clock.Timer, d time.Duration, fire func()) clock.Timer {
	stopTimer(existing)
	return in.clk.AfterFunc(d, fire)
}

// stopTimer cancels a timer if one is armed. Callers assign nil to the field
// themselves, which keeps "armed" representable as a non-nil field.
func stopTimer(t clock.Timer) {
	if t != nil {
		t.Stop()
	}
}

func (in *instance) cancelTimers() {
	stopTimer(in.masterDown)
	stopTimer(in.advert)
	stopTimer(in.preempt)
	in.masterDown, in.advert, in.preempt = nil, nil, nil
}

// fsmConfig projects the config spec onto the FSM's view.
func (in *instance) fsmConfig() fsm.Config {
	return fsm.Config{
		Version:          in.spec.Version,
		IsOwner:          in.spec.IsOwner,
		Priority:         in.spec.EffectivePriority(in.trackDecrementLocked()),
		Preempt:          in.spec.Preempt,
		PreemptDelayMs:   int(in.spec.PreemptDelaySeconds) * 1000,
		AdvertIntervalMs: int(in.spec.AdvertIntervalMs),
		LocalPrimaryIP:   in.source,
		VIPs:             in.spec.VIPs,
		AcceptMode:       in.spec.EffectiveAcceptMode(),
	}
}

// syncSourceLocked brings the tie-break operand to the source address the
// transport last resolved for this instance's advertisements, and tells the FSM
// when it moved. in.mu must be held.
//
// RFC 3768 Section 6.4.3: "If the Priority in the ADVERTISEMENT is equal to
// the local Priority and the primary IP Address of the sender is greater than
// the local primary IP Address, then: ... Transition to the {Backup} state".
// A peer compares its own address with the source it reads on our
// advertisement, so the local operand has to be that same source. For IPv4 it
// is the parent's primary address, never a virtual address: a first virtual
// address in its place lets two routers at equal priority each believe they
// win, and both stay Master.
//
// The transport re-resolves the source on every advertisement it prepares and
// on every link event, so reading it here, on each received advertisement and
// on each readiness pass, follows an address change within one advertisement
// interval, which is the delay the peers see it with too.
func (in *instance) syncSourceLocked() {
	source, known := in.deps.advertSource(in.key)
	if !known {
		source = netip.Addr{}
	}
	if source == in.source {
		return
	}
	in.source = source
	if known {
		logger().Info("vrrp: advertisement source address",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"family", in.spec.Family, "address", source)
	} else {
		logger().Warn("vrrp: no advertisement source address, this router yields every equal-priority election",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
			"family", in.spec.Family, "device", in.spec.ParentDevice)
	}
	in.dispatchLocked(fsm.SourceAddressChanged{Address: source})
}

// reconfigure re-applies config to a running instance without restarting it.
//
// Applied synchronously under mu rather than queued as an event: the FSM must
// see the new config and the instance's spec change together, or an advert sent
// in between would carry a priority from one config and VIPs from the other.
//
// The tracked set is re-read here rather than left to the next link event,
// because a commit that starts tracking an interface that is ALREADY down owes
// its decrement now: the interface has no state change left to deliver.
func (in *instance) reconfigure(spec GroupSpec) {
	in.mu.Lock()
	before := watchDevices(in.spec)
	if spec.Checksum != in.spec.Checksum || spec.Version != in.spec.Version {
		in.clearChecksumMismatchLocked()
	}
	in.spec = spec
	after := watchDevices(spec)
	in.trackDown = in.trackedDownLocked()
	in.dispatchLocked(fsm.ConfigUpdated{Config: in.fsmConfig()})
	in.mu.Unlock()

	if slices.Equal(before, after) {
		return
	}
	// The watch was subscribed to the OLD device set, so an interface this
	// commit started tracking would never deliver a link event. A signal
	// rather than a re-subscription here keeps the subscription owned by the one
	// goroutine that reads from it (ai/rules/goroutine-lifecycle.md).
	select {
	case in.rewatch <- struct{}{}:
	default: // a re-subscription is already pending; it re-derives the set itself
	}
}

// onPacket decodes one raw datagram addressed to this instance's family and
// feeds the FSM.
//
// The ENGINE owns Decode (not the transport) because Decode needs the group
// table for its VRID lookup, which only the engine has (spec-vrrp-5 D-B).
func (in *instance) onPacket(item transport.RxItem) {
	in.mu.Lock()
	defer in.mu.Unlock()

	adv, err := packet.Decode(item.Payload, item.Meta, in.lookup)
	if err != nil {
		in.deps.recordRxError(in.key, packet.Reason(err))
		if errors.Is(err, packet.ErrChecksum) && in.spec.Version == versionV3 && in.spec.Family == familyIPv4 {
			if peerMode, ok := packet.VerifyAlternateChecksum(item.Payload, item.Meta, in.spec.Checksum); ok {
				in.noteChecksumMismatchLocked(item.Meta.Src, peerMode)
			}
		}
		return
	}
	if in.checksumMismatchCount > 0 && item.Meta.Src == in.checksumMismatchPeer {
		in.clearChecksumMismatchLocked()
	}
	// RFC 3768 Section 7.1: "MUST verify that the VRID is configured on the
	// receiving interface and the local router is not the IP Address owner
	// (Priority equals 255 (decimal))." ... "If any one of the above checks
	// fails, the receiver MUST discard the packet".
	// Decode enforces the VRID half; the owner half lives here because only the
	// engine knows this router owns the address. Here it is v2-only: VRRPv3
	// follows RFC 9568 erratum 8298, which lowers the owner half to a SHOULD
	// that logs, unless the group is `checksum rfc5798-compatible` (below).
	// Without the discard, an equal-priority advertisement from a greater
	// sender address would demote the owner through the Master tie-break.
	if in.spec.Version == versionV2 {
		if in.spec.IsOwner {
			in.deps.recordRxError(in.key, packet.ReasonOwner)
			return
		}
	}
	// RFC 9568 Section 7.1, erratum 8298: "It SHOULD verify that the local
	// router is not the IPvX address owner (Priority = 255 (decimal)) and log
	// the event (subject to rate-limiting) and MAY indicate via network
	// management that a misconfiguration was detected."
	// The v2 owner has returned above, so this is the VRRPv3 owner. The
	// erratum moved the check out of the discard list, so the advertisement is
	// still processed below, except in a group configured
	// `checksum rfc5798-compatible`, which keeps RFC 5798 as published.
	if in.spec.IsOwner {
		// RFC 5798 Section 7.1: "MUST verify that the VRID is configured on
		// the receiving interface and the local router is not the IPvX address
		// owner (Priority = 255 (decimal))." ... "If any one of the above checks
		// fails, the receiver MUST discard the packet".
		// The operator chose the RFC 5798 deployed base for this group, so its
		// owner discards as RFC 5798 orders rather than as erratum 8298 lowers.
		if in.spec.Checksum == packet.ChecksumRFC5798Compatible {
			in.deps.recordRxError(in.key, packet.ReasonOwner)
			return
		}
		in.noteOwnerConflict(item.Meta.Src, adv.Priority)
	}
	// RFC 3768 Section 7.1: "MAY verify that "Count IP Addrs" and the list of
	// IP Address matches the IP_Addresses configured for the VRID. If the above
	// check fails, the receiver SHOULD log the event" ... "If the packet was not
	// generated by the address owner (Priority does not equal 255 (decimal)),
	// the receiver MUST drop the packet, otherwise continue processing."
	// VRRPv3 dropped the drop, so this is v2-only. It lives here because only
	// the engine holds both the configured VIPs and the decoded ones. The
	// mismatch is counted either way, so an owner's differing list stays
	// visible to the operator while its advertisement is processed.
	if in.spec.Version == versionV2 && !in.addressListMatches(adv) {
		in.deps.recordRxError(in.key, packet.ReasonAddressList)
		if adv.Priority != ownerPriority {
			return
		}
	}
	if adv.Priority == 0 {
		in.prio0Received++
	}
	// The FSM compares the sender with our own source when priorities tie, so
	// it has to hold the source the transport is sending from now.
	in.syncSourceLocked()
	in.send(fsm.AdvertReceived{
		Priority:   adv.Priority,
		SrcIP:      item.Meta.Src,
		IntervalMs: int(adv.AdverIntervalMS),
		VIPCount:   adv.VIPCount(),
	})
}

// ownerConflictLogInterval bounds the owner-conflict log line to one per
// instance per minute. The misconfigured peer advertises every
// Advertisement_Interval, down to 10 ms, so an unbounded line would flood the
// log; the counter still counts every advertisement.
const ownerConflictLogInterval = time.Minute

// noteOwnerConflict records a VRRPv3 advertisement the address owner received:
// a counter for every one, and a log line at most once per
// ownerConflictLogInterval. The caller MUST hold in.mu and MUST go on
// processing the advertisement, because the erratum does not discard it.
func (in *instance) noteOwnerConflict(source netip.Addr, priority uint8) {
	// RFC 9568 Section 7.1, erratum 8298: "MAY indicate via network management
	// that a misconfiguration was detected."
	in.deps.recordRxError(in.key, packet.ReasonOwnerConflict)

	now := in.clk.Now()
	// A zero ownerConflictLogNext opens no window: the first conflict logs.
	if now.Before(in.ownerConflictLogNext) {
		return
	}
	in.ownerConflictLogNext = now.Add(ownerConflictLogInterval)
	// RFC 9568 Section 7.1, erratum 8298: "log the event (subject to
	// rate-limiting)".
	logger().Warn("vrrp: advertisement received by the address owner, another router may claim the same addresses",
		"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID,
		"source", source, "priority", priority)
}

// checksumMismatchLogInterval bounds the checksum-mismatch warning to one line
// per instance per minute while the peer keeps advertising under the opposite
// checksum form.
const checksumMismatchLogInterval = time.Minute

// noteChecksumMismatchLocked records a discarded IPv4 VRRPv3 advertisement
// whose checksum verified under peerMode rather than the configured mode.
// Caller must hold in.mu.
func (in *instance) noteChecksumMismatchLocked(source netip.Addr, peerMode packet.ChecksumMode) {
	in.checksumMismatchCount++
	in.checksumMismatchPeer = source
	in.checksumMismatchPeerMode = peerMode

	now := in.clk.Now()
	if now.Before(in.checksumMismatchLogNext) {
		return
	}
	in.checksumMismatchLogNext = now.Add(checksumMismatchLogInterval)
	logger().Warn("vrrp: discarded IPv4 VRRPv3 advertisement verifies under the opposite checksum mode; align both routers to avoid split-brain",
		"code", codeVRRPChecksumMismatch,
		"interface", in.spec.Interface, "unit", in.spec.Unit, "group", in.spec.Name, "vrid", in.spec.VRID,
		"peer", source, "configured-checksum", in.spec.Checksum.String(), "peer-checksum", peerMode.String())
}

// clearChecksumMismatchLocked resets recorded checksum-mismatch state. Caller
// must hold in.mu.
func (in *instance) clearChecksumMismatchLocked() {
	in.checksumMismatchCount = 0
	in.checksumMismatchPeer = netip.Addr{}
	in.checksumMismatchPeerMode = packet.ChecksumUnspecified
	in.checksumMismatchLogNext = time.Time{}
}

// checksumMismatchSnapshot returns the active mismatch diagnostic state for
// this instance, or false when no checksum mismatch is currently active.
func (in *instance) checksumMismatchSnapshot() (checksumMismatchView, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.checksumMismatchCount == 0 {
		return checksumMismatchView{}, false
	}
	return checksumMismatchView{
		IfType:    in.spec.IfType,
		Interface: in.spec.Interface,
		Unit:      in.spec.Unit,
		Family:    in.spec.Family,
		Group:     in.spec.Name,
		VRID:      in.spec.VRID,
		Peer:      in.checksumMismatchPeer,
		LocalMode: in.spec.Checksum,
		PeerMode:  in.checksumMismatchPeerMode,
		Count:     in.checksumMismatchCount,
	}, true
}

// addressListMatches compares an advertisement's address list with the
// configured one (RFC 3768 Section 7.1, v2 only).
func (in *instance) addressListMatches(adv packet.Advertisement) bool {
	if adv.VIPCount() != len(in.spec.VIPs) {
		return false
	}
	for i := range in.spec.VIPs {
		if adv.VIPAt(i) != in.spec.VIPs[i] {
			return false
		}
	}
	return true
}

// lookup answers packet.Decode's VRID probe for this instance.
func (in *instance) lookup(vrid uint8) (packet.Local, bool) {
	if vrid != in.spec.VRID {
		return packet.Local{}, false
	}
	return packet.Local{
		Version:         in.spec.Version,
		AdverIntervalMS: in.spec.AdvertIntervalMs,
		Checksum:        in.spec.Checksum,
	}, true
}

// snapshot is the show-command view of this instance. Called from the show
// handler's goroutine, so it takes mu like every other reader of spec/machine.
func (in *instance) snapshot() InstanceView {
	in.mu.Lock()
	defer in.mu.Unlock()

	s := in.machine.Snapshot()
	return InstanceView{
		Interface:            in.spec.Interface,
		Unit:                 in.spec.Unit,
		Family:               in.spec.Family,
		Group:                in.spec.Name,
		VRID:                 in.spec.VRID,
		Device:               in.dev,
		State:                ViewState(s.State),
		Version:              s.Version,
		Priority:             in.spec.Priority,
		EffectivePriority:    s.Priority,
		IsOwner:              s.IsOwner,
		Preempt:              s.Preempt,
		AcceptMode:           s.AcceptMode,
		ConfiguredIntervalMs: s.ConfiguredIntervalMs,
		ActiveIntervalMs:     s.ActiveIntervalMs,
		VIPs:                 addrStrings(in.spec.VIPs),
		TrackedDown:          slices.Clone(in.trackDown),
		FiltersWaiting:       waitingFilters(in.own),
		LastAdvertSource:     addrString(s.LastAdvertSrc),
		Since:                s.Since,
	}
}

// statistics is the counters view: the transport's wire counters merged with
// the Priority-0 counts this engine owns (the transport never parses payloads,
// so it cannot see a Priority-0 advert) and the FSM's derived timers.
func (in *instance) statistics(snapshot func(transport.InstanceKey) (transport.CounterSnapshot, bool)) StatisticsView {
	in.mu.Lock()
	defer in.mu.Unlock()

	s := in.machine.Snapshot()
	v := StatisticsView{
		Interface:            in.spec.Interface,
		Unit:                 in.spec.Unit,
		Family:               in.spec.Family,
		Group:                in.spec.Name,
		VRID:                 in.spec.VRID,
		State:                ViewState(s.State),
		PriorityZeroSent:     in.prio0Sent,
		PriorityZeroReceived: in.prio0Received,
		// Microseconds, not milliseconds: a valid v3 skew is sub-millisecond
		// (78.125us at priority 254 / 10ms), so ms would render it as 0 (D-G).
		SkewTimeMicroseconds:   s.SkewTime.Microseconds(),
		MasterDownMicroseconds: s.MasterDownInterval.Microseconds(),
	}
	if snapshot != nil {
		if c, ok := snapshot(in.key); ok {
			v.AdvertsSent = c.AdvertsSent
			v.AdvertsReceived = c.AdvertsReceived
			v.AnnouncementsGARP = c.AnnouncementsGARP
			v.AnnouncementsNA = c.AnnouncementsNA
			v.PacketErrors = c.PacketErrors
		}
	}
	return v
}

// clearCounters resets this instance's counters. State is deliberately
// untouched: `clear ... statistics` must never perturb the protocol.
func (in *instance) clearCounters(reset func(transport.InstanceKey)) {
	in.mu.Lock()
	defer in.mu.Unlock()

	in.prio0Sent, in.prio0Received = 0, 0
	if reset != nil {
		reset(in.key)
	}
}

func addrStrings(addrs []netip.Addr) []string {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = a.String()
	}
	return out
}

func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}
