// RFC: standards/rfc/short/rfc9568.md -- VRRPv3 virtual router identity (Sections 1.2, 7.3)
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- instance manager: config diff + lifecycle
//
// The engine owns the set of running instances, keyed (interface, unit, family,
// vrid). Applying config is a diff: create what is new, reconfigure what changed
// in place, delete what is gone. Reconfiguring in place matters operationally --
// tearing an instance down to rebuild it would drop mastership and blackhole
// traffic for a full master-down interval over, say, a priority edit.
//
// Ordering within a create is load-bearing: the macvlan must exist before the
// transport opens, because the tx socket binds to that device to egress with the
// virtual MAC.
package vrrp

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"sort"
	"sync"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
)

// Device-name prefixes handed to iface.ComposeOwnedDeviceName. One per family,
// because a family's VRID namespace is its own (RFC 9568 Section 1.2) and both
// families may host the same VRID on one parent.
const (
	devPrefixV4 = "zv4"
	devPrefixV6 = "zv6"
)

// enginePlatform is the kernel-facing seam. Real wiring calls the transport and
// the iface component; tests substitute fakes so the whole manager is testable
// off-Linux.
type enginePlatform struct {
	openInstance      func(spec transport.InstanceSpec) (transport.InstanceKey, error)
	closeInstance     func(key transport.InstanceKey) error
	createMacvlan     func(dev, parent, owner string, mac [6]byte) error
	deleteMacvlan     func(owner, dev string)
	applyDataplane    func(parent, vmac, family string) error
	reassertDataplane func(parent, vmac, family string)
	revertDataplane   func(parent, vmac, family string)
	parentIfindex     func(parent string) (int, error)
	// deviceIndex answers the kernel index of a virtual device. nil leaves out each check of
	// whether the sockets of a group are still on a device that is there.
	deviceIndex func(dev string) (int, error)
	// resolveDevice answers which kernel device a logical interface name means,
	// honoring the interface's os-name / mac-match selector. Every kernel-facing
	// value in a GroupSpec is derived from its answer (apply), so there is one
	// resolution per group per apply and every consumer takes the same device.
	resolveDevice   deviceResolver
	counterSnapshot func(key transport.InstanceKey) (transport.CounterSnapshot, bool)
	resetCounters   func(key transport.InstanceKey)
}

// engine is the instance manager.
type engine struct {
	// applyMu admits one apply or stopAll at a time. It is held while a device is
	// awaited and while an instance stops, so a reader MUST NOT take it.
	applyMu sync.Mutex

	// mu guards the map, for as long as one change or one copy takes. The receive
	// path takes it for each advertisement, so nothing waits under it. Only the
	// holder of applyMu changes the map, and it reads the map without mu.
	mu        sync.Mutex
	instances map[string]*instance

	// recipeMu guards recipes, and keeps a teardown from restoring the settings of a
	// device while reassertRecipe writes them.
	recipeMu sync.Mutex
	recipes  map[string]dataplaneRecipe

	// handover moves virtual devices between groups during one apply, and is empty
	// outside it. Only the holder of applyMu touches it.
	handover deviceHandover

	// cards says where each group of the last apply belongs (cardOf), by GroupSpec.Key. A
	// group whose card could not be read is not in it. Only the holder of applyMu touches it.
	cards map[string]string

	// interrupted answers why an apply has to end early, and nil when it can go on.
	// A nil function never ends one. It MUST be set before the first apply.
	interrupted func() error

	clk      clock.Clock
	platform enginePlatform
	deps     engineDeps
}

// dataplaneRecipe names the devices whose sysctls one running instance needs.
type dataplaneRecipe struct {
	parent string
	vmac   string
	family string
	// cardUnread is set while Ze cannot read the card of the group. The settings have
	// no device then, and each write of them would fail and log.
	cardUnread bool
}

// deviceHandover says which group each virtual device belongs to when one apply is done.
//
// The name of the device holds the number of the card and the VRID, so an interface that
// got another name on the same card has its old and its new group on one device. The
// registration of that device MUST NOT go in between: a pass of the interface component
// that misses it deletes the device under the sockets that the new group opens.
type deviceHandover struct {
	heirs map[string]string // Device name to the GroupSpec.Key of its group.
	// kept holds the owner of each registration whose group stopped and whose heir has
	// to take it, by device name. endHandover gives back the ones that nobody took.
	kept map[string]string
}

func newEngine(clk clock.Clock, platform enginePlatform, deps engineDeps) *engine {
	return &engine{
		instances: make(map[string]*instance),
		recipes:   make(map[string]dataplaneRecipe),
		clk:       clk,
		platform:  platform,
		deps:      deps,
	}
}

// apply diffs the desired group set against the running instances, and answers for
// each group. The answer has no result for a group that an early end left out.
//
// Binding comes first: extraction leaves ParentDevice empty (it must stay pure
// for `ze config validate`), so this is where each group's logical interface is
// answered by its hardware selector. A group that cannot be bound to exactly
// one device is never CREATED, so no macvlan, socket or sysctl of it reaches
// any device. Falling back to the logical name there is how a virtual MAC lands
// on whatever else happens to carry that name.
//
// A binding outcome MAY create a virtual router and MAY move one. It MUST NOT
// destroy one: only the config removing a group tears its instance down. Three
// facts make the alternative worse than the defect this binding fixes.
//
//   - "Could not resolve" is not "the device is gone". ResolveDevice
//     (iface/dispatch.go) refuses on ANY Resolve failure once the name carries a
//     selector, and that includes no backend loaded and a failed ListInterfaces
//     inside matchByMAC (iface/resolve.go) -- one transient netlink read during
//     an unrelated commit.
//   - The resolver cache cannot absorb it. setMapping (iface/resolve.go) drops
//     the whole cache on every iface config apply, so an unlucky pass gets the
//     live answer, not a cached one.
//   - A teardown here costs the gateway. It resigns the FSM with a Priority-0
//     advertisement and removes the VIP, and the group is down until a later
//     attempt (groupkeeper.go) finds the device.
//
// The device genuinely disappearing is already handled, and handled better:
// parentReady and watchParent (instance.go) stop the virtual router and start
// it again when the device returns, with no commit and no macvlan churn. So an
// unresolved selector over a RUNNING instance keeps the device that instance is
// bound to, and the rest of the operator's edit still lands on it. When another
// device has the name, the event of that card starts an apply (groupkeeper.go),
// which rebuilds the group on it.
func (e *engine) apply(specs []GroupSpec) groupReport {
	e.applyMu.Lock()
	defer e.applyMu.Unlock()

	report := groupReport{groups: make([]groupResult, 0, len(specs))}
	if err := e.endsEarly(); err != nil {
		report.err, report.unjudged = err, true
		return report
	}

	desired := make([]GroupSpec, 0, len(specs))
	unread := make(map[string]error) // Groups whose device could not be read, by key.
	keep := make(map[string]struct{}, len(specs))
	for i := range specs {
		spec := specs[i]
		key := spec.Key()
		keep[key] = struct{}{}
		device, err := spec.parentDevice(e.platform.resolveDevice)
		if err == nil {
			spec.ParentDevice = device
			desired = append(desired, spec)
			continue
		}
		running := e.instances[key]
		if running == nil {
			// Nothing to protect and nothing to start.
			report.groups = append(report.groups, groupResult{spec: spec, outcome: groupHasNoCard, err: err})
			continue
		}
		// Keep the device it is bound to; readiness decides whether it advertises on
		// that device, and it re-decides on every link event.
		spec.ParentDevice = running.spec.ParentDevice
		unread[key] = err
		desired = append(desired, spec)
	}

	e.cards = make(map[string]string, len(desired))
	e.handover = deviceHandover{heirs: e.deviceHeirs(desired), kept: make(map[string]string)}
	for key := range unread {
		delete(e.cards, key) // The device it runs on is not an answer of this apply.
	}
	defer e.endHandover()

	// Delete first: a removed group must release its VRID, device, and sockets
	// before a new group could be created reusing them. One whose device goes to
	// another group runs until that group takes it (build).
	if err := e.removeGroups(keep, e.handover.heirs); err != nil {
		report.err = err
		report.groups = append(report.groups, e.notRemoved(keep, err)...)
		return report
	}

	for i := range desired {
		if err := e.endsEarly(); err != nil {
			report.err = err
			break
		}
		spec := desired[i]
		report.groups = append(report.groups, e.applyGroup(&spec, unread[spec.Key()]))
	}
	// An heir whose card could not be read did not stop the group before it.
	if report.err == nil {
		report.err = e.removeGroups(keep, nil)
	}
	if report.err != nil {
		report.groups = append(report.groups, e.notRemoved(keep, report.err)...)
	}

	// The pass can follow an iface config that re-emitted the parent's ARP sysctls
	// (config_sysctl.go). Runs for unchanged instances too, since the clobber can
	// come from an iface-only config change that leaves the VRRP group set untouched.
	e.reassertRecipe()
	return report
}

// endsEarly answers why the apply in hand has to stop.
func (e *engine) endsEarly() error {
	if e.interrupted == nil {
		return nil
	}
	return e.interrupted()
}

// removeGroups stops each running group whose key is not in keep, because the
// configuration no longer has it. It leaves the groups whose device is in spared.
func (e *engine) removeGroups(keep map[string]struct{}, spared map[string]string) error {
	for key, in := range e.runningInstances() {
		if _, wanted := keep[key]; wanted {
			continue
		}
		if _, goes := spared[in.dev]; goes {
			continue
		}
		if err := e.endsEarly(); err != nil {
			return err
		}
		e.teardown(key, in)
	}
	return nil
}

// notRemoved answers for each running group that is not in keep, when err ended the apply
// before the group stopped.
func (e *engine) notRemoved(keep map[string]struct{}, err error) []groupResult {
	var out []groupResult
	for key, in := range e.instances {
		if _, wanted := keep[key]; wanted {
			continue
		}
		out = append(out, groupResult{spec: in.spec, outcome: groupNotRemoved, err: err})
	}
	return out
}

// deviceHeirs answers which group of desired each virtual device belongs to. A group that
// runs on a device and stays there has it before any other, and then the first group that
// asks for it.
func (e *engine) deviceHeirs(desired []GroupSpec) map[string]string {
	heirs := make(map[string]string, len(desired))
	for i := range desired {
		key := desired[i].Key()
		in := e.instances[key]
		dev, err := deviceName(desired[i], e.platform.parentIfindex)
		if err == nil {
			e.cards[key] = placeOf(desired[i].ParentDevice, dev)
		}
		if in != nil {
			if err != nil {
				heirs[in.dev] = key // A card that cannot be read moves no group.
				continue
			}
			if dev == in.dev {
				heirs[dev] = key
				continue
			}
		}
		if err != nil {
			continue // applyGroup asks again, and answers for the group.
		}
		if _, taken := heirs[dev]; !taken {
			heirs[dev] = key
		}
	}
	return heirs
}

// placeOf is the card parent and the virtual device dev on it in one value. The name of dev
// holds the kernel index of the card, so another card under the same name is another place,
// and so is the same card under another name.
func placeOf(parent, dev string) string {
	var tb textbuf.Buffer
	return tb.Str(parent).Byte('/').Str(dev).String()
}

// cardOf answers where the group of spec belongs now, and the empty string when its card
// cannot be read.
func (e *engine) cardOf(spec GroupSpec) string {
	device, err := spec.parentDevice(e.platform.resolveDevice)
	if err == nil {
		spec.ParentDevice = device
		var dev string
		if dev, err = deviceName(spec, e.platform.parentIfindex); err == nil {
			return placeOf(device, dev)
		}
	}
	return ""
}

// cardsMoved reports whether a group of specs belongs on another device than at the last
// apply, or has a virtual device that was made again. It changes nothing.
//
// The macvlan of a group that fails is made and deleted, and the kernel reports its card for
// each. So the events of a card are no reason to try that group again, and this is the one.
func (e *engine) cardsMoved(specs []GroupSpec) bool {
	e.applyMu.Lock()
	defer e.applyMu.Unlock()
	for i := range specs {
		key := specs[i].Key()
		now := e.cardOf(specs[i])
		if now != e.cards[key] {
			return true
		}
		if now == "" {
			continue // Its macvlan went with the card, and the last apply said so.
		}
		in := e.instances[key]
		if in == nil {
			continue
		}
		if now != placeOf(in.spec.ParentDevice, in.dev) {
			// The group could not move to the card that it has now. Its old macvlan went with
			// the old card, and that is no news: the retry has its own delay.
			continue
		}
		if e.deviceRemade(in.dev, in.devIndex) {
			return true
		}
	}
	return false
}

// deviceRemade reports whether the virtual device dev is not the one that had index.
func (e *engine) deviceRemade(dev string, index int) bool {
	if e.platform.deviceIndex == nil {
		return false
	}
	now, err := e.platform.deviceIndex(dev)
	if err == nil {
		return now != index
	}
	// Any other failure to read says nothing about the device, and the group goes on.
	return errors.Is(err, iface.ErrInterfaceNotFound)
}

// misplaced answers instance.misplaced for a group of spec with its sockets on dev.
func (e *engine) misplaced(spec GroupSpec, dev string, index int) bool {
	if e.platform.deviceIndex == nil {
		return false
	}
	now, err := deviceName(spec, e.platform.parentIfindex)
	if err == nil {
		if now != dev {
			return true
		}
	}
	return e.deviceRemade(dev, index)
}

// claimDevice makes key the group of dev, and refuses when dev belongs to another group
// of the configuration.
func (e *engine) claimDevice(key, dev string) error {
	heir, claimed := e.handover.heirs[dev]
	if !claimed {
		e.handover.heirs[dev] = key
		return nil
	}
	if heir != key {
		return fmt.Errorf("%w %s: the device %s belongs to it, because both interfaces are one network card",
			errDeviceTaken, heir, dev)
	}
	return nil
}

// endHandover gives back each kept registration that no group took.
func (e *engine) endHandover() {
	for dev, owner := range e.handover.kept {
		if _, in := e.holderOf(dev); in == nil {
			e.platform.deleteMacvlan(owner, dev)
		}
	}
	e.handover = deviceHandover{}
}

// holderOf answers the running group that has dev, and a nil instance when there is none.
// The caller MUST hold applyMu.
func (e *engine) holderOf(dev string) (string, *instance) {
	for key, in := range e.instances {
		if in.dev == dev {
			return key, in
		}
	}
	return "", nil
}

// applyGroup brings one group of the configuration to spec. unread is the failure to
// read the device of a group that runs, and spec then names the device it runs on.
func (e *engine) applyGroup(spec *GroupSpec, unread error) groupResult {
	key := spec.Key()
	in := e.instances[key]
	dev, err := deviceName(*spec, e.platform.parentIfindex)
	if in == nil {
		if err == nil {
			err = e.claimDevice(key, dev)
		}
		if err == nil {
			err = e.create(key, *spec, dev)
		}
		if err != nil {
			outcome := groupNotCreated
			if errors.Is(err, errParentIndex) {
				outcome = groupHasNoCard
			}
			return groupResult{spec: *spec, outcome: outcome, err: err}
		}
		return groupResult{spec: *spec, outcome: groupRuns}
	}

	// Does this group still belong on the netdev it already owns? The
	// MACVLAN NAME answers it, and the ParentDevice string does not.
	// deviceName composes that name from the parent's IFINDEX
	// (ComposeOwnedDeviceName), so it identifies the netdev rather than
	// whatever the kernel currently calls it.
	//
	// Comparing the string would read a kernel RENAME as a move. A rename
	// preserves the ifindex, so the old and the new name compose the SAME
	// macvlan, and the "rebuild" would register that one device and then
	// immediately unregister it: build re-registers, teardown unregisters,
	// and the next reconcile orphan-deletes the device and its addresses
	// (UnregisterOwnedMacvlan, iface/device_owner.go) while the FSM still
	// reports master. Nothing refuses that collision -- the conflict loop
	// in RegisterOwnedMacvlan skips its OWN owner, and VRRP derives the
	// owner FROM the device name (ownerString, instance.go), so a
	// same-name registration is always a same-owner overwrite.
	if err != nil {
		// Could not ask: NOT a rename and NOT a move. The two resolutions
		// are independent and sit under different cache keys --
		// ResolveDevice answered the logical name and put a device in
		// spec.ParentDevice, then this second Resolve failed -- so
		// spec.ParentDevice may name a device this instance's macvlan is
		// not on, and reconfigure assigns the spec WHOLESALE.
		//
		// Adopting it would point parentReady at that other device on
		// every link event (evaluateReadiness, instance.go). The device is
		// absent, which is WHY this read failed, so readiness would go
		// false and the master would resign and drop the VIP -- the
		// outage the rule above forbids, reached through the branch that
		// exists to prevent it. Keep the device the macvlan IS on.
		spec.ParentDevice = in.spec.ParentDevice
		e.reconfigure(key, in, *spec)
		e.noteCard(key, false)
		if unread != nil {
			err = unread // The first failure names the selector.
		}
		return groupResult{spec: *spec, outcome: groupHasNoCard, err: err}
	}
	if dev == in.dev {
		if e.deviceRemade(in.dev, in.devIndex) {
			return e.rebuild(key, in, spec, dev)
		}
		// Same netdev, possibly under a new name: the macvlan is already
		// where it belongs. reconfigure adopts the new name, and the
		// reassertRecipe of this pass re-writes the per-device sysctls
		// under the name the device now has.
		e.reconfigure(key, in, *spec)
		e.noteCard(key, true)
		if unread != nil {
			return groupResult{spec: *spec, outcome: groupHasNoCard, err: unread}
		}
		return groupResult{spec: *spec, outcome: groupRuns}
	}
	// Asked before anything is released, because a refusal leaves this group running.
	if err := e.claimDevice(key, dev); err != nil {
		e.noteCard(key, e.stillOnItsCard(in))
		return groupResult{spec: *spec, outcome: groupNotMoved, err: err}
	}
	// A genuine move: a different netdev, from a re-tagged unit or a
	// selector that now answers different hardware. The macvlan, the
	// sockets and the per-device sysctls all hang off the OLD netdev and
	// reconfigure touches none of them, so it has to be rebuilt.
	if spec.ParentDevice == in.key.Interface {
		// RELEASE FIRST, and only where the two transports would be ONE.
		// A transport instance is keyed {parent name, vrid, family}
		// (transport.go InstanceSpec.key), and only the parent name
		// varies between these two, so this comparison IS the collision.
		// It reads the running instance's key rather than its spec,
		// because a rename adopts a new name into the spec and leaves the
		// key on the name the sockets were opened under.
		//
		// The netdev changed under a name that did not: a card
		// re-enumerates, a driver reloads, an iface apply recreates a VLAN
		// device. A replacement built first would open under the RUNNING
		// instance's key, and OpenInstance overwrites that map entry
		// without shutting the displaced sockets down, so teardown's
		// CloseInstance then closes the REPLACEMENT. The engine would hold
		// a virtual router whose sockets are shut and report it running.
		//
		// Releasing first destroys nothing that still works: the netdev
		// the running instance is bound to no longer wears this name, so
		// its macvlan and its sockets are already stranded.
		return e.rebuild(key, in, spec, dev)
	}
	// BUILD FIRST, release second. A build can fail for a reason that has
	// nothing to do with this group: reconcileOwnedDevices
	// (iface/config_apply.go) fails fast on the FIRST owned-device error
	// in a pass, so one unrelated failure times out waitDevicePresent
	// here. Releasing first would let that destroy a working virtual
	// router, which the rule above forbids.
	//
	// Nothing the two hold can collide: the macvlan names differ because
	// the ifindexes do, and the transport keys differ because the parent
	// names do, which is what the branch above separates out.
	next, err := e.build(*spec, dev)
	if err != nil {
		e.noteCard(key, e.stillOnItsCard(in))
		return groupResult{spec: *spec, outcome: groupNotMoved, err: err}
	}
	e.teardown(key, in)
	e.start(key, next)
	return groupResult{spec: *spec, outcome: groupRuns}
}

// rebuild releases in and builds its group again on dev. It is for an instance whose sockets
// are on a device that is gone, so the release takes nothing away that still works.
func (e *engine) rebuild(key string, in *instance, spec *GroupSpec, dev string) groupResult {
	e.teardown(key, in)
	if err := e.create(key, *spec, dev); err != nil {
		return groupResult{spec: *spec, outcome: groupNotRebuilt, err: err}
	}
	return groupResult{spec: *spec, outcome: groupRuns}
}

// reassertRecipe writes the dataplane recipe of every running instance again, with no
// refcount change, which keeps VRRP the effective owner of those settings while a group
// is active. It leaves out a group whose card the last apply could not read: the apply
// that reads the card writes the recipe. It waits for no device and for no instance.
// Safe for concurrent use.
func (e *engine) reassertRecipe() {
	e.recipeMu.Lock()
	defer e.recipeMu.Unlock()
	for _, recipe := range e.recipes {
		if recipe.cardUnread {
			continue
		}
		e.platform.reassertDataplane(recipe.parent, recipe.vmac, recipe.family)
	}
}

// keepRecipe notes the devices of a running instance for reassertRecipe.
func (e *engine) keepRecipe(key, parent, vmac, family string) {
	e.recipeMu.Lock()
	defer e.recipeMu.Unlock()
	e.recipes[key] = dataplaneRecipe{parent: parent, vmac: vmac, family: family}
}

// noteCard notes whether the last apply could read the card of a running instance.
func (e *engine) noteCard(key string, readable bool) {
	e.recipeMu.Lock()
	defer e.recipeMu.Unlock()
	recipe := e.recipes[key]
	recipe.cardUnread = !readable
	e.recipes[key] = recipe
}

// stillOnItsCard reports whether the device that in runs on still has its name. A card
// that came back under another name took the settings of the old name with it.
func (e *engine) stillOnItsCard(in *instance) bool {
	dev, err := deviceName(in.spec, e.platform.parentIfindex)
	// A device that cannot be read is the answer "no" here: no setting can be written to it.
	return err == nil && dev == in.dev
}

// reconfigure gives a running instance a new spec on the macvlan it has. It does nothing
// for the spec that the instance has: the state machine takes each configuration as a
// change, so a Backup would start its Active_Down_Timer and its preempt delay again at
// each retry of another group, and an Active router would send an advertisement.
func (e *engine) reconfigure(key string, in *instance, spec GroupSpec) {
	// Only the holder of applyMu changes the spec, so this read needs no in.mu.
	if in.spec.Equal(spec) {
		return
	}
	in.reconfigure(spec)
	e.keepRecipe(key, spec.ParentDevice, in.dev, spec.Family)
}

// create brings up one instance on dev and starts its worker.
func (e *engine) create(key string, spec GroupSpec, dev string) error {
	in, err := e.build(spec, dev)
	if err != nil {
		return err
	}
	e.start(key, in)
	return nil
}

// start stores a built instance under key and runs its worker.
func (e *engine) start(key string, in *instance) {
	e.mu.Lock()
	e.instances[key] = in
	e.mu.Unlock()
	e.keepRecipe(key, in.spec.ParentDevice, in.dev, in.spec.Family)
	go in.run()
}

// build brings up everything one instance owns -- the macvlan, the dataplane
// recipe, the transport -- and returns the worker WITHOUT storing or starting
// it. Every failure path unwinds what it already made, so a failed build leaves
// no kernel state and no registry entry behind.
//
// It is split from create so a MOVE can hold its running predecessor until the
// replacement actually exists (apply). Nothing else needs the split.
//
// The caller MUST have claimed dev for the group (claimDevice). Another group that still
// has dev stops here: the two share the key of their transport, so the old sockets MUST
// close before the new ones open. Its registration stays for this group.
func (e *engine) build(spec GroupSpec, dev string) (*instance, error) {
	if key, in := e.holderOf(dev); in != nil {
		e.teardown(key, in)
	}
	mac := packet.VirtualMAC(familyCode(spec.Family), spec.VRID)
	owner := ownerString(dev)

	// Everything kernel-facing hangs off the unit's DEVICE, never the logical
	// interface name: a group on a VLAN unit lives on eth0.100, and binding
	// eth0 instead would advertise into the wrong broadcast domain. Using the
	// device also keeps the transport key unique, since two units of one
	// interface are two devices (and could otherwise share an InstanceKey).
	if err := e.platform.createMacvlan(dev, spec.ParentDevice, owner, mac); err != nil {
		return nil, fmt.Errorf("create macvlan %s on %s: %w", dev, spec.ParentDevice, err)
	}

	// Read before the sockets open: a device that is made again in between has another index,
	// and the next look finds that.
	devIndex := 0
	if e.platform.deviceIndex != nil {
		index, err := e.platform.deviceIndex(dev)
		if err != nil {
			e.platform.deleteMacvlan(owner, dev)
			return nil, fmt.Errorf("read macvlan %s: %w", dev, err)
		}
		devIndex = index
	}

	// Make the virtual MAC the sole ARP/ND responder for the VIP. Ordered here,
	// after the device exists and before the worker starts, so a host resolving
	// the VIP once the instance advertises already gets the virtual MAC (the
	// parent sysctls settle well before promotion). See dataplane_linux.go.
	if err := e.platform.applyDataplane(spec.ParentDevice, dev, spec.Family); err != nil {
		e.platform.deleteMacvlan(owner, dev)
		return nil, fmt.Errorf("apply dataplane for %s: %w", dev, err)
	}

	tkey, err := e.platform.openInstance(transport.InstanceSpec{
		Family:        familyCode(spec.Family),
		VRID:          spec.VRID,
		Parent:        spec.ParentDevice,
		MacvlanDevice: dev,
		VirtualMAC:    mac,
	})
	if err != nil {
		e.platform.revertDataplane(spec.ParentDevice, dev, spec.Family)
		e.platform.deleteMacvlan(owner, dev)
		return nil, fmt.Errorf("open transport for %s: %w", dev, err)
	}

	in := newInstance(spec, tkey, dev, e.clk, e.deps)
	in.devIndex = devIndex
	in.misplaced = func(spec GroupSpec) bool { return e.misplaced(spec, dev, devIndex) }
	return in, nil
}

// teardown stops a worker and releases everything it owns. The worker's Shutdown
// runs first so a Master sends its Priority-0 advertisement (RFC 9568 Section
// 6.4.3) while its sockets are still open. The registration of the device stays when a
// group of the configuration takes the device in this apply. The instance leaves the map
// last, so `show vrrp` names it until it is gone.
func (e *engine) teardown(key string, in *instance) {
	in.shutdown()
	if err := e.platform.closeInstance(in.key); err != nil {
		logger().Warn("vrrp: close transport instance failed",
			"interface", in.spec.Interface, "group", in.spec.Name, "vrid", in.spec.VRID, "error", err)
	}
	e.recipeMu.Lock()
	e.platform.revertDataplane(in.spec.ParentDevice, in.dev, in.spec.Family)
	delete(e.recipes, key)
	e.recipeMu.Unlock()
	if _, goes := e.handover.heirs[in.dev]; goes {
		e.handover.kept[in.dev] = in.own
	} else {
		e.platform.deleteMacvlan(in.own, in.dev)
	}
	// Drop the state gauge with the instance: a deleted group that kept
	// reporting "master" would be worse than reporting nothing.
	clearMetrics(in.spec)
	e.mu.Lock()
	delete(e.instances, key)
	e.mu.Unlock()
}

// runningInstances copies the map, so the caller can change it while it reads the copy.
func (e *engine) runningInstances() map[string]*instance {
	e.mu.Lock()
	defer e.mu.Unlock()
	return maps.Clone(e.instances)
}

// stopAll tears every instance down (plugin shutdown).
func (e *engine) stopAll() {
	e.applyMu.Lock()
	defer e.applyMu.Unlock()
	for key, in := range e.runningInstances() {
		e.teardown(key, in)
	}
}

// dispatchRx routes one received datagram to the instance whose socket received
// it, which the transport stamps on the item.
//
// Routing on the key (not on the packet's VRID) is what keeps the copies honest:
// each instance has its own socket joined to the group, so one advertisement on
// the wire arrives once per instance, and each copy belongs to exactly the
// instance that received it. That instance's own Decode then rejects any VRID
// that is not its own (spec-vrrp-5 D-B: the engine owns Decode because it holds
// the group table).
func (e *engine) dispatchRx(item transport.RxItem) {
	e.mu.Lock()
	target := e.byTransportKey(item.Key)
	e.mu.Unlock()

	if target == nil {
		// The instance was torn down between the readLoop's delivery and here.
		return
	}
	target.onPacket(item)
}

// byTransportKey finds the instance owning a transport key. Callers hold e.mu.
func (e *engine) byTransportKey(key transport.InstanceKey) *instance {
	for _, in := range e.instances {
		if in.key == key {
			return in
		}
	}
	return nil
}

// snapshots returns every instance's show view, sorted for stable output.
func (e *engine) snapshots() []InstanceView {
	instances := e.runningInstances()
	out := make([]InstanceView, 0, len(instances))
	for _, in := range instances {
		out = append(out, in.snapshot())
	}
	sortViews(out)
	return out
}

// snapshotsForInterface returns the views for one parent interface.
func (e *engine) snapshotsForInterface(name string) []InstanceView {
	all := e.snapshots()
	out := make([]InstanceView, 0, len(all))
	for i := range all {
		if all[i].Interface == name {
			out = append(out, all[i])
		}
	}
	return out
}

// statistics returns every instance's counters, merging the transport's wire
// counters with the engine-owned Priority-0 counts (D-F).
func (e *engine) statistics() []StatisticsView {
	e.mu.Lock()
	instances := make([]*instance, 0, len(e.instances))
	for _, in := range e.instances {
		instances = append(instances, in)
	}
	e.mu.Unlock()

	out := make([]StatisticsView, 0, len(instances))
	for _, in := range instances {
		out = append(out, in.statistics(e.platform.counterSnapshot))
	}
	sortStats(out)
	return out
}

// clearStatistics resets every instance's counters and reports how many were
// cleared. State is untouched: clearing counters must never perturb the
// protocol.
func (e *engine) clearStatistics() int {
	e.mu.Lock()
	instances := make([]*instance, 0, len(e.instances))
	for _, in := range e.instances {
		instances = append(instances, in)
	}
	e.mu.Unlock()

	for _, in := range instances {
		in.clearCounters(e.platform.resetCounters)
	}
	return len(instances)
}

// sortStats orders statistics output like the show views.
func sortStats(stats []StatisticsView) {
	sort.Slice(stats, func(i, j int) bool {
		return statsKey(stats[i]) < statsKey(stats[j])
	})
}

func statsKey(s StatisticsView) string {
	var tb textbuf.Buffer
	return tb.Str(s.Interface).Byte('/').Str(s.Unit).Byte('/').Str(s.Family).Byte('/').Uint8(s.VRID).String()
}

// errParentIndex marks a device whose kernel index could not be read, which is what a
// missing card looks like.
var errParentIndex = errors.New("resolve parent")

// errDeviceTaken refuses a virtual device to the second of two groups that ask for it.
var errDeviceTaken = errors.New("the VRID is in use on this network card by VRRP group")

// deviceName composes this instance's macvlan name.
//
// iface.ComposeOwnedDeviceName enforces the 15-char IFNAMSIZ budget and rejects
// rather than truncates, so a name collision can never silently point two
// instances at one device.
func deviceName(spec GroupSpec, parentIfindex func(string) (int, error)) (string, error) {
	idx, err := parentIfindex(spec.ParentDevice)
	if err != nil {
		return "", fmt.Errorf("%w %s: %w", errParentIndex, spec.ParentDevice, err)
	}
	prefix := devPrefixV4
	if spec.Family == familyIPv6 {
		prefix = devPrefixV6
	}
	dev, err := iface.ComposeOwnedDeviceName(prefix, idx, int(spec.VRID))
	if err != nil {
		return "", fmt.Errorf("compose device name for %s vrid %d: %w", spec.Interface, spec.VRID, err)
	}
	return dev, nil
}

// familyCode maps the config family string to the codec's family constant.
func familyCode(family string) uint8 {
	if family == familyIPv6 {
		return packet.V6
	}
	return packet.V4
}

// sortViews orders show output by interface, unit, family, vrid.
func sortViews(views []InstanceView) {
	sort.Slice(views, func(i, j int) bool {
		return viewKey(views[i]) < viewKey(views[j])
	})
}

// checksumMismatches returns every running instance with an active IPv4 VRRPv3
// checksum mismatch, sorted deterministically by interface, unit, family, vrid.
func (e *engine) checksumMismatches() []checksumMismatchView {
	e.mu.Lock()
	instances := make([]*instance, 0, len(e.instances))
	for _, in := range e.instances {
		instances = append(instances, in)
	}
	e.mu.Unlock()

	var out []checksumMismatchView
	for _, in := range instances {
		if view, ok := in.checksumMismatchSnapshot(); ok {
			out = append(out, view)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return mismatchKey(out[i]) < mismatchKey(out[j])
	})
	return out
}

func mismatchKey(m checksumMismatchView) string {
	var tb textbuf.Buffer
	return tb.Str(m.Interface).Byte('/').Str(m.Unit).Byte('/').Str(m.Family).Byte('/').Uint8(m.VRID).String()
}

func viewKey(v InstanceView) string {
	var tb textbuf.Buffer
	return tb.Str(v.Interface).Byte('/').Str(v.Unit).Byte('/').Str(v.Family).Byte('/').Uint8(v.VRID).String()
}

// vipStrings renders an address list for logs.
func vipStrings(vips []netip.Addr) string {
	var tb textbuf.Buffer
	for i, v := range vips {
		if i > 0 {
			tb.Byte(',')
		}
		tb.Addr(v)
	}
	return tb.String()
}

// emitStateChange is the default EmitStateChange executor: log + metrics +
// eventbus. Wired by register.go.
func emitStateChange(spec GroupSpec, from, to fsm.State, reason string) {
	logger().Info("vrrp: state change",
		"interface", spec.Interface, "unit", spec.Unit, "family", spec.Family, "group", spec.Name, "vrid", spec.VRID,
		"from", ViewState(from), "to", ViewState(to), "reason", reason,
		"virtual-addresses", vipStrings(spec.VIPs))
	recordTransition(spec, to)
	publishStateChange(spec, from, to, reason)
}
