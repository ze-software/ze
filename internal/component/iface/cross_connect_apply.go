// Design: docs/architecture/iface/management.md -- the ports of a cross-connect are one veth pair
// Related: register_kind_cross_connect.go -- the entries of the config
// Related: config_apply.go -- applyConfigPass, which makes the pairs before every other interface
// Related: adopted.go -- heldInterfaces, what the kernel had before a commit
// Related: freed_names.go -- the names that a config that comes back takes back
// Related: operation.go -- the plan of a commit, which moves the addresses of a pair made again

package iface

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// staleCrossConnects answers the pairs of previous that cfg does not have. A pair
// with one port of another name is another pair: the kernel cannot give a veth a
// new other end.
func (cfg *ifaceConfig) staleCrossConnects(previous *ifaceConfig) []*crossConnect {
	if previous == nil {
		return nil
	}
	wanted := make(map[[2]string]bool, len(cfg.CrossConnect))
	for i := range cfg.CrossConnect {
		wanted[cfg.CrossConnect[i].pair()] = true
	}
	var stale []*crossConnect
	for i := range previous.CrossConnect {
		if !wanted[previous.CrossConnect[i].pair()] {
			stale = append(stale, &previous.CrossConnect[i])
		}
	}
	return stale
}

// remadeDevices answers the ports of the pairs that go, and the VLANs over them,
// each by its device. One that cfg has too is another device after the apply, with
// none of its addresses, though nothing in its own entry changed. A name that cfg gives to
// another kind of device (takenNames) is one of them, with what cfg makes under it. cfg.held is
// what the kernel had at the verify or at the plan.
func (cfg *ifaceConfig) remadeDevices(previous *ifaceConfig) map[string]bool {
	remade := make(map[string]bool)
	for _, stale := range cfg.staleCrossConnects(previous) {
		for _, port := range stale.pair() {
			remade[port] = true
		}
	}
	now := cfg.held
	if previous != nil && previous.undone {
		now = nil // The config that goes says what the commits made.
		for name, taken := range cfg.namesOfOthers(previous, previous.held, cfg.held, nil) {
			remade[name], remade[taken.wants.maker] = true, true
		}
	}
	for name, taken := range cfg.takenNames(previous, now, nil, nil) {
		if taken.has.kind != linkTypeVRF { // An instance goes before any interface is made.
			remade[name], remade[taken.wants.maker] = true, true
		}
	}
	if len(remade) == 0 {
		return remade
	}
	for _, entry := range append(allIfaceEntries(previous), allIfaceEntries(cfg)...) {
		if !remade[entry.Name] {
			continue
		}
		for i := range entry.Units {
			if entry.Units[i].VLANID > 0 {
				remade[unitOSName(entry.Name, &entry.Units[i])] = true
			}
		}
	}
	return remade
}

// applyCrossConnects deletes the pairs of previous that cfg does not have, and then
// makes those of cfg that are not there. It runs before any other interface is made,
// because a port that goes can leave its name to one of them. freeNames has deleted the
// interface that a commit made with the name of a port, when cfg comes back. creator puts
// each port in its instance before the port is up.
func applyCrossConnects(cfg, previous *ifaceConfig, b Backend, creator DeviceCreator, journal *sdk.Journal) error {
	stale := cfg.staleCrossConnects(previous)
	if len(cfg.CrossConnect)+len(stale) == 0 {
		return nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return fmt.Errorf("list the interfaces: %w", err)
	}
	held := heldIn(infos)
	previousDevices := previous.bindDevices(infos)
	whole := wholeDevicesOf(previous, previousDevices, infos, b)
	for _, old := range stale {
		pair := old.pair()
		// Another program changed it. A port that cfg lacks goes with the other interfaces.
		if !held.isPair(pair) {
			continue
		}
		// The refused commit took the pair over, so it is not Ze's to delete.
		if previous.undone && previous.held.isPair(pair) {
			continue
		}
		removed := false
		if err := applyBackendStep(b, journal,
			func() error {
				var applyErr error
				removed, applyErr = deleteDevice(b, pair[0])
				return applyErr
			},
			func() error {
				if !removed {
					return nil
				}
				_, err := whole.remake(pair[0]) // One whose instance is not back comes with it (remakeDeleted).
				return err
			},
		); err != nil {
			return fmt.Errorf("delete %s and %s: %w", pair[0], pair[1], err)
		}
		delete(held, pair[0])
		delete(held, pair[1])
	}
	for i := range cfg.CrossConnect {
		pair := cfg.CrossConnect[i].pair()
		if held.isPair(pair) {
			continue
		}
		for j := range pair {
			if !held.has(pair[j]) {
				continue
			}
			return refuseHeldPort(&cfg.CrossConnect[i], j, "ip link delete "+pair[j])
		}
		if err := applyBackendStep(b, journal,
			func() error { return creator.CreateVeth(pair[0], pair[1]) },
			func() error { return deleteIfThere(b, pair[0]) },
		); err != nil {
			return fmt.Errorf("create %s and %s: %w", pair[0], pair[1], err)
		}
	}
	return nil
}

// isPair reports whether the two devices are the ends of one veth.
func (h heldInterfaces) isPair(pair [2]string) bool {
	return h.has(pair[0]) && h.has(pair[1]) && h[pair[0]].peer == pair[1]
}

// refuseHeldPorts refuses at the verify what applyCrossConnects cannot do: a port whose
// name some other device has, and a pair that a component of Ze owns. A pair that is
// there whole is taken over as it is. back are the names that cfg takes back. cfg.held
// MUST be read.
func (cfg *ifaceConfig) refuseHeldPorts(running *ifaceConfig, back map[string]freedName) error {
	freed := make(map[string]bool)
	for _, old := range cfg.staleCrossConnects(running) {
		if pair := old.pair(); cfg.held.isPair(pair) {
			freed[pair[0]], freed[pair[1]] = true, true
		}
	}
	for i := range cfg.CrossConnect {
		entry := &cfg.CrossConnect[i]
		pair := entry.pair()
		whole := cfg.held.isPair(pair)
		for j, port := range pair {
			if _, taken := back[port]; taken {
				continue
			}
			if owner := cfg.held[port].owner; owner != "" {
				return opererr.New(
					entry.Ports[j].path+": the device is there already, and the "+owner+" component of Ze owns it",
					"that component makes and deletes the device, so the interface section cannot have it too",
					"delete "+configRootInterface+" "+zeTypeCrossConnect+" "+entry.Name)
			}
			if whole {
				continue
			}
			if freed[port] {
				continue
			}
			if !cfg.held.has(port) {
				continue
			}
			fix := "ip link delete " + port
			if kind := running.ifaceType(port); kind != "" && kind != zeTypeCrossConnect {
				fix = "delete " + configRootInterface + " " + kind + " " + port
			}
			return refuseHeldPort(entry, j, fix)
		}
	}
	return nil
}

func refuseHeldPort(entry *crossConnect, port int, fix string) error {
	pair := entry.pair()
	return opererr.New(
		entry.Ports[port].path+": a device "+pair[port]+" is there already, and its other end is not "+pair[1-port],
		"Ze makes both ports as one pair, so the old device has to go first, in a commit of its own when the config has it",
		fix)
}
