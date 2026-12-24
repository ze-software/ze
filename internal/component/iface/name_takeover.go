// Design: docs/architecture/config/apply-ordering.md -- a name that a commit gives to another kind of device
// Related: freed_names.go -- freedNames, and freeNames, which deletes what these functions name
// Related: cross_connect_apply.go -- remadeDevices, which hands the names to the plan
// Related: device_owner.go -- the macvlans of the other components of Ze
// Related: pppoe_instance.go -- stopMovedPPPoEClients, which ends the session that has such a name

package iface

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// takenNames answers the names that cfg gives to another device than previous did, and that cfg
// can have because Ze made the device that goes. now is what the kernel has, or nil when nobody
// read it.
//
// A commit of the operator takes the names of the interfaces of previous only. The verify
// refuses it a port of a cross-connect, and a name that a PPPoE client or a component has.
func (cfg *ifaceConfig) takenNames(previous *ifaceConfig, now heldInterfaces, devices, previousDevices map[string]string) map[string]freedName {
	if previous == nil {
		return nil
	}
	if previous.undone {
		taken := cfg.freedNames(previous, previous.held, now, devices, previousDevices)
		maps.Copy(taken, cfg.namesOfOthers(previous, previous.held, now, devices))
		return taken
	}
	if previous.Backend != cfg.Backend {
		return nil // The devices of one backend say nothing of those of another.
	}
	taken := cfg.freedNames(previous, nil, now, devices, previousDevices)
	maps.DeleteFunc(taken, func(name string, _ freedName) bool { return cfg.ifaceType(name) == zeTypeCrossConnect })
	return taken
}

// namesOfOthers answers the names of cfg, a config that comes back, that a device has which no
// apply of the interface section made: that of a PPPoE client of previous, and a macvlan of
// another component that this component did not have before the commits. was is what the kernel
// had then: the name was free, or a device of cfg had it.
func (cfg *ifaceConfig) namesOfOthers(previous *ifaceConfig, was, now heldInterfaces, devices map[string]string) map[string]freedName {
	taken := make(map[string]freedName)
	wanted := cfg.madeKinds(devices)
	for name := range wanted {
		if previous.runsPPPoEClient(name) {
			taken[name] = freedName{has: madeDevice{maker: name, kind: zeTypePPPoEClient}, wants: wanted[name]}
			continue
		}
		if now.isOwnedMacvlan(name) && !was.isOwnedMacvlan(name) {
			taken[name] = freedName{has: madeDevice{maker: name, kind: zeTypeMacvlan}, wants: wanted[name]}
		}
	}
	return taken
}

func (cfg *ifaceConfig) runsPPPoEClient(name string) bool {
	return cfg != nil && slices.ContainsFunc(cfg.PPPoEClient, func(c pppoeClientEntry) bool { return c.Name == name && !c.Disable })
}

// isOwnedMacvlan reports whether device is a macvlan that another component of Ze registered. A
// macvlan has no kind of its own here, and reads as a network card. The other owned devices are
// bridges, veths and VRF devices.
func (h heldInterfaces) isOwnedMacvlan(device string) bool {
	held := h[device]
	if held.owner == "" {
		return false
	}
	return held.kind == "" || held.kind == zeTypeEthernet
}

// overOwned answers the interfaces of previous, a config that is undone, that have the name of a
// macvlan which another component had before. That component gets its device back, so they go
// before the pass that makes it.
func (cfg *ifaceConfig) overOwned(previous *ifaceConfig, now heldInterfaces, devices, previousDevices map[string]string) []string {
	if !previous.undone {
		return nil
	}
	var over []string
	wanted := cfg.madeKinds(devices)
	for name, made := range previous.madeKinds(previousDevices) {
		if _, stays := wanted[name]; stays {
			continue
		}
		if previous.held.isOwnedMacvlan(name) && now.isMade(name, made) {
			over = append(over, name)
		}
	}
	slices.Sort(over)
	return over
}

// takeOwnedMacvlan deletes a macvlan of another component, and keeps the device pass from making
// it again until the config of that component is back too.
func takeOwnedMacvlan(name string, b Backend, journal *sdk.Journal) error {
	yieldOwnedMacvlan(name)
	removed := false
	err := applyBackendStep(b, journal,
		func() error {
			var applyErr error
			removed, applyErr = deleteDevice(b, name)
			return applyErr
		},
		func() error {
			resumeOwnedMacvlan(name)
			if !removed {
				return nil // Its owner deleted it after the listing.
			}
			return remakeOwnedMacvlan(name, b)
		},
	)
	if err != nil {
		resumeOwnedMacvlan(name)
		return fmt.Errorf("delete %s: %w", name, err)
	}
	loggerPtr.Load().Info("iface config: the earlier config takes the name of a device that another component of Ze made after it", "iface", name)
	return nil
}

// refuseKindChange refuses at the verify the changes of a name that no apply can make. comesBack
// says that cfg is a config that comes back: what the commits after it did then never refuses it.
// cfg.held MUST be read.
func (cfg *ifaceConfig) refuseKindChange(running *ifaceConfig, comesBack bool, r *nameRefusal) error {
	wanted, had := cfg.madeKinds(r.devices), running.madeKinds(r.previousDevices)
	for _, name := range slices.Sorted(maps.Keys(wanted)) {
		want := wanted[name]
		if want.kind == linkTypeVRF {
			if comesBack {
				continue // freeNames, or the end of the session, frees the name.
			}
			if err := cfg.refuseInstanceName(name, running, had); err != nil {
				return err
			}
			continue // The placement judges a device that Ze did not make.
		}
		if cfg.ifaceType(name) == zeTypeCrossConnect {
			continue // refuseHeldPorts judges it.
		}
		if running.runsPPPoEClient(name) {
			if comesBack {
				continue
			}
			return refuseKind(name, zeTypePPPoEClient, want.kind,
				"the session of the client makes and deletes that device, so the client has to go first, in a commit of its own",
				zeTypePPPoEClient+" "+name)
		}
		has, made := had[name]
		if !made {
			if want.kind != linkTypeVLAN && running.runsCard(name) && cfg.held.isCard(name) {
				return refuseKind(name, zeTypeEthernet, want.kind,
					"the device is a network card, and Ze neither makes nor deletes one", cfg.ifaceType(want.maker)+" "+want.maker)
			}
			continue
		}
		if want.kind == has.kind && want.peer == has.peer {
			continue
		}
		if has.kind == linkTypeVRF {
			continue // refuseOwnedDevices judges it.
		}
		if running.ifaceType(name) == zeTypeCrossConnect {
			continue // applyCrossConnects deletes the pair first.
		}
		old := running.ifaceType(has.maker) + " " + has.maker
		if has.kind == linkTypeVLAN {
			old = cfg.ifaceType(want.maker) + " " + want.maker // The unit is in an entry of another name.
		}
		if !cfg.held.has(name) {
			if cfg.Backend != vppBackendName {
				continue // The device is gone, so its name is free.
			}
			if comesBack {
				continue
			}
			return refuseKind(name, has.kind, want.kind,
				"the vpp backend does not list the old interface, so Ze cannot tell that it is gone: delete it first, in a commit of its own", old)
		}
		if cfg.held.isMade(name, has) {
			continue // freeNames deletes it.
		}
		if cfg.held.isMade(name, want) {
			continue // Somebody made the change by hand.
		}
		return opererr.New(kindChange(name, has.kind, want.kind),
			"the device of that name is neither of the two, so Ze did not make it: rename it or delete it by hand",
			"ip link delete "+name)
	}
	if comesBack {
		return nil // Its network card is not there, and the entry waits for it.
	}
	for i := range cfg.Ethernet {
		name := cfg.Ethernet[i].Name
		if _, made := had[name]; made && cfg.waitsBehind(&cfg.Ethernet[i], running, cfg.held, wanted, had) {
			return refuseKind(name, had[name].kind, zeTypeEthernet,
				"an ethernet entry selects a network card, and Ze cannot make one", zeTypeEthernet+" "+name)
		}
	}
	return nil
}

func refuseKind(name, has, wants, why, entry string) error {
	return opererr.New(kindChange(name, has, wants), why, "delete "+configRootInterface+" "+entry)
}

func kindChange(name, has, wants string) string {
	return "interface " + name + ": this commit changes it from " + has + " to " + wants
}

// kindOfInstance is what a refusal calls the device of a network instance.
const kindOfInstance = "network instance"

// refuseInstanceName refuses to a commit of the operator a network instance with the name of an
// interface of running that is there. had are the devices that running makes.
func (cfg *ifaceConfig) refuseInstanceName(name string, running *ifaceConfig, had map[string]madeDevice) error {
	const first = "the name has to be free before the commit that adds the instance, so the interface goes in a commit of its own"
	if running.runsPPPoEClient(name) {
		return refuseKind(name, zeTypePPPoEClient, kindOfInstance, first, zeTypePPPoEClient+" "+name)
	}
	has, made := had[name]
	// refuse-by-default: guards freeNames -- nothing of running has the name, and the placement refuses a device of somebody else
	if !made {
		if running.runsCard(name) && cfg.held.isCard(name) {
			return opererr.New(kindChange(name, zeTypeEthernet, kindOfInstance),
				"the device is a network card, and Ze neither makes nor deletes one", "delete network instance "+name)
		}
		return nil
	}
	if has.kind == linkTypeVRF {
		return nil
	}
	if !cfg.held.has(name) {
		return nil // The device is gone, so its name is free.
	}
	if cfg.held.isMade(name, madeDevice{kind: linkTypeVRF}) {
		return nil // Somebody made the change by hand.
	}
	for i := range running.CrossConnect {
		if pair := running.CrossConnect[i].pair(); slices.Contains(pair[:], name) {
			return refuseKind(name, zeTypeCrossConnect, kindOfInstance, first, zeTypeCrossConnect+" "+running.CrossConnect[i].Name)
		}
	}
	if has.kind == linkTypeVLAN {
		return opererr.New(kindChange(name, has.kind, kindOfInstance), first, "delete network instance "+name)
	}
	return refuseKind(name, has.kind, kindOfInstance, first, running.ifaceType(has.maker)+" "+has.maker)
}

// runsCard reports whether cfg has an ethernet entry with the name of its device.
func (cfg *ifaceConfig) runsCard(name string) bool {
	return cfg != nil && slices.ContainsFunc(cfg.Ethernet, func(e ifaceEntry) bool {
		return e.Name == name && !e.Disable && e.selectsItsName()
	})
}

func (e *ifaceEntry) selectsItsName() bool {
	return e.MatchMAC == "" && (e.OSName == "" || e.OSName == e.Name)
}

func (h heldInterfaces) isCard(device string) bool {
	return h[device].kind == zeTypeEthernet && h[device].owner == "" && !h[device].vlan
}

// waitsBehind reports whether the device that the ethernet entry of cfg finds by its name is one
// that running made, and that goes with running. wanted and had are the made devices of the two.
func (cfg *ifaceConfig) waitsBehind(entry *ifaceEntry, running *ifaceConfig, now heldInterfaces, wanted, had map[string]madeDevice) bool {
	if entry.Disable {
		return false
	}
	if !entry.selectsItsName() {
		return false
	}
	if _, stays := wanted[entry.Name]; stays {
		return false
	}
	has, made := had[entry.Name]
	if !made {
		return false
	}
	if has.kind == linkTypeVLAN {
		return false
	}
	if has.kind == linkTypeVRF {
		return false
	}
	if running.ifaceType(entry.Name) == zeTypeCrossConnect {
		return false // applyCrossConnects deletes the pair before anything is bound.
	}
	return running.Backend == cfg.Backend && now.isMade(entry.Name, has)
}

// unbindWaiting takes from devices, the bindings of cfg, each network card that is not there:
// the device of that name goes with previous, and the plan MUST NOT put an address on it.
func (cfg *ifaceConfig) unbindWaiting(previous *ifaceConfig, now heldInterfaces, devices, previousDevices map[string]string) {
	wanted, had := cfg.madeKinds(devices), previous.madeKinds(previousDevices)
	for i := range cfg.Ethernet {
		if cfg.waitsBehind(&cfg.Ethernet[i], previous, now, wanted, had) {
			devices[cfg.Ethernet[i].Name] = ""
		}
	}
}
