// Design: docs/architecture/config/apply-ordering.md -- a config that comes back takes its device names back
// Related: adoption.go -- the record of what the commits found, which says whose a device is
// Related: remade_device.go -- wholeDevices, which gives a deleted device back
// Related: adopted.go -- readHeld, which judges the names at the verify
// Related: cross_connect_apply.go -- refuseHeldPorts and remadeDevices, which read the names
// Related: config_apply.go -- applyConfigPass, which frees the names before it makes a device
// Related: instance_operation.go -- applyPlaceInterfaces, which frees them for a network instance
// Related: name_takeover.go -- takenNames, which adds the names of a commit of the operator

package iface

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// madeDevice is one device that Ze makes for a config.
type madeDevice struct {
	// maker is the interface that the device comes with: itself, or the first end of a veth.
	maker string
	// kind is that of heldInterface, linkTypeVRF for the device of a network instance, or
	// linkTypeVLAN. peer is the other end of a veth, and parent the device a VLAN is over.
	kind, peer, parent string
}

// madeKinds answers each device that Ze makes for cfg, the network instances included.
func (cfg *ifaceConfig) madeKinds(devices map[string]string) map[string]madeDevice {
	kinds := make(map[string]madeDevice)
	if cfg == nil {
		return kinds
	}
	vlans := cfg.vlanParents(devices)
	for device, maker := range cfg.madeDevices(devices) {
		made := madeDevice{maker: maker, kind: cfg.ifaceType(device), peer: cfg.vethPeer(device)}
		if vlans[device] != "" {
			made.kind, made.parent = linkTypeVLAN, vlans[device]
		}
		kinds[device] = made
	}
	for _, further := range cfg.furtherDevices() { // Each one is the second end of a veth.
		if _, made := kinds[further.name]; !made {
			continue
		}
		kinds[further.name] = madeDevice{maker: further.maker, kind: TypeVeth, peer: further.maker}
		kinds[further.maker] = madeDevice{maker: further.maker, kind: TypeVeth, peer: further.name}
	}
	for _, instance := range cfg.Instances.Named() {
		kinds[instance.Name] = madeDevice{maker: instance.Name, kind: linkTypeVRF}
	}
	return kinds
}

// isMade reports whether device is there as made describes it.
func (h heldInterfaces) isMade(device string, made madeDevice) bool {
	held, there := h[device]
	if !there {
		return false
	}
	if made.kind == linkTypeVLAN {
		return held.vlan && held.parent == made.parent
	}
	if held.vlan { // Its kind reads as that of a network card.
		return false
	}
	if made.kind == TypeVeth && held.peer != made.peer {
		return false
	}
	return held.kind == made.kind
}

// freedName is a name that two configs give to different devices.
type freedName struct{ has, wants madeDevice }

// freedNames answers the names that cfg, a config that comes back, takes from the devices that
// the commits after it made. was is what the kernel had before those commits, and now is what
// it has, or nil when nobody read it. previous is the config that goes.
//
// A device that was there before the commits is not Ze's to delete, and neither is one that
// previous does not describe. The ports of two cross-connects are left out:
// staleCrossConnects answers those.
func (cfg *ifaceConfig) freedNames(previous *ifaceConfig, was, now heldInterfaces, devices, previousDevices map[string]string) map[string]freedName {
	freed := make(map[string]freedName)
	wanted := cfg.madeKinds(devices)
	for name, has := range previous.madeKinds(previousDevices) {
		wants, both := wanted[name]
		if !both {
			continue
		}
		if wants.kind == has.kind && wants.peer == has.peer {
			continue
		}
		if cfg.ifaceType(name) == zeTypeCrossConnect && previous.ifaceType(name) == zeTypeCrossConnect {
			continue
		}
		if now != nil && !now.isMade(name, has) {
			continue
		}
		// Before the commits the name was free, or it was the device of cfg.
		if was.has(name) && !was.isMade(name, wants) {
			continue
		}
		freed[name] = freedName{has: has, wants: wants}
	}
	return freed
}

// freeNames deletes each device whose name cfg takes for another one (takenNames), so that cfg can
// make its own. placeInterfaces deletes the device of an instance itself, applyCrossConnects the
// pair that a commit of the operator drops, and the end of a PPPoE session takes its device.
//
// It MUST run before placeInterfaces, because an instance needs its name too.
func freeNames(cfg, previous *ifaceConfig, b Backend, journal *sdk.Journal) error {
	if previous == nil {
		return nil
	}
	if !previous.undone && previous.Backend != cfg.Backend {
		return nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return fmt.Errorf("list the interfaces: %w", err)
	}
	now := heldIn(infos)
	devices, previousDevices := cfg.bindDevices(infos), previous.bindDevices(infos)
	makers := make(map[string]bool)
	var owned []string
	for name, taken := range cfg.takenNames(previous, now, devices, previousDevices) {
		if taken.has.kind == linkTypeVRF {
			continue
		}
		if taken.has.kind == zeTypePPPoEClient {
			continue
		}
		if !previous.undone && previous.ifaceType(name) == zeTypeCrossConnect {
			continue
		}
		if taken.has.kind == zeTypeMacvlan {
			owned = append(owned, name)
			continue
		}
		makers[taken.has.maker] = true
	}
	for _, name := range cfg.overOwned(previous, now, devices, previousDevices) {
		makers[previous.madeDevices(previousDevices)[name]] = true
		resumeOwnedMacvlan(name)
	}
	slices.Sort(owned)
	for _, name := range owned {
		if err := takeOwnedMacvlan(name, b, journal); err != nil {
			return err
		}
	}
	if len(makers) == 0 {
		return nil
	}
	parents, ports := previous.vlanParents(previousDevices), previous.portDevices(previousDevices)
	joining := cfg.joiningPorts(previous, devices, previousDevices)
	whole := wholeDevicesOf(previous, previousDevices, infos, b)
	// The first undo that is recorded, so it runs when each device is back.
	if err := applyBackendStep(b, journal, func() error { return nil }, whole.mirrors); err != nil {
		return err
	}
	// A holder goes before its ports, so the undo has them back before it.
	depth := func(device string) int {
		held := 0
		for holder := ports[device]; holder != "" && held < maxParents; holder = ports[holder] {
			held++
		}
		return held
	}
	order := slices.SortedFunc(maps.Keys(makers), func(a, b string) int {
		return cmp.Or(cmp.Compare(depth(a), depth(b)), cmp.Compare(a, b))
	})
	for _, maker := range order {
		if makers[parents[maker]] {
			continue // The kernel deletes a VLAN with its parent.
		}
		// A bridge frees its ports as they are, so one that leaves an instance or goes to one is
		// down first.
		for _, port := range slices.Sorted(maps.Keys(joining)) {
			if ports[port] != maker {
				continue
			}
			if now[port].master != maker {
				continue
			}
			if err := lowerPort(b, journal, maker, port); err != nil {
				return fmt.Errorf("set %s down: %w", port, err)
			}
		}
		removed := false
		if err := applyBackendStep(b, journal,
			func() error {
				var applyErr error
				removed, applyErr = deleteDevice(b, maker)
				return applyErr
			},
			func() error {
				if !removed {
					return nil // Somebody else deleted it after the listing.
				}
				made, err := whole.remake(maker)
				if err != nil {
					return err
				}
				if !made {
					return opererr.New("interface "+maker+" is gone: the undo of the commit did not make it again",
						"its network instance is not back, and it would run in the default one", "ze show interface")
				}
				return nil
			},
		); err != nil {
			return fmt.Errorf("delete %s: %w", maker, err)
		}
	}
	return nil
}

// nameRefusal is a refusal that holds for a commit of the operator only: a config that comes
// back takes the name. The verify of a section does not learn why the reload runs, so the
// verify of the operations settles it (settleNames), before the first change.
type nameRefusal struct {
	err                      error
	devices, previousDevices map[string]string
}

// refuseHeldNames refuses a name of cfg that a device has which is not cfg's to take. released
// is what a config that comes back releases, or nil for a commit of the operator.
func (r *nameRefusal) refuseHeldNames(cfg, running *ifaceConfig, released *adoption) error {
	var freed map[string]freedName
	if released != nil {
		freed = cfg.freedNames(running, released.held, cfg.held, r.devices, r.previousDevices)
		maps.Copy(freed, cfg.namesOfOthers(running, released.held, cfg.held, r.devices))
	}
	if err := cfg.refuseHeldPorts(running, freed); err != nil {
		return err
	}
	if err := cfg.refuseOwnedDevices(running, freed, r); err != nil {
		return err
	}
	return cfg.refuseKindChange(running, released != nil, r)
}

// judgeNames refuses at the verify of the section what no reload can do. What only a config
// that comes back can do waits in cfg.nameRefusal. cfg.held MUST be read.
func (cfg *ifaceConfig) judgeNames(running *ifaceConfig, infos []InterfaceInfo) error {
	cfg.nameRefusal = nil
	r := &nameRefusal{devices: cfg.bindDevices(infos), previousDevices: running.bindDevices(infos)}
	r.err = r.refuseHeldNames(cfg, running, nil)
	if r.err == nil {
		return nil
	}
	record := adoptions.Load()
	if record == nil {
		return r.err
	}
	since := record.since
	if record.inWindow() {
		since = record.found()
	}
	for _, released := range []*adoption{since, record.last} {
		if released == nil {
			continue
		}
		if r.refuseHeldNames(cfg, running, released) == nil {
			cfg.nameRefusal = r
			return nil
		}
	}
	return r.err
}

// settleNames answers the refusal that judgeNames left, now that origin is known. running is
// the config that cfg replaces.
func (cfg *ifaceConfig) settleNames(origin tx.ReloadOrigin, running *ifaceConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.nameRefusal == nil {
		return nil
	}
	released := adoptions.Load().released(origin, running, cfg)
	if released == nil {
		return cfg.nameRefusal.err
	}
	return cfg.nameRefusal.refuseHeldNames(cfg, running, released)
}

// verifyPendingOperation is the verify of one operation of the commit that brings running to
// pending. Every operation is verified before the first one is applied.
func verifyPendingOperation(op *sdk.ConfigOperation, pending, running *ifaceConfig) error {
	if err := verifyIfaceOperation(op); err != nil {
		return err
	}
	if op.Type != operationConfigureIfaces { // Each plan has one.
		return nil
	}
	origin, err := originOf(op)
	if err != nil {
		return err
	}
	if err := pending.settleBackend(origin); err != nil {
		return err
	}
	return pending.settleNames(origin, running)
}
