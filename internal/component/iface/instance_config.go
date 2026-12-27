// Design: docs/architecture/iface/management.md -- which kernel device a network instance takes
// Related: instance_place.go -- brings the kernel to the instances of a config
// Related: instance_backend.go -- InstanceBackend, the capability a named instance needs
// Related: config_apply.go -- bindDevices, which binds an interface to its kernel device

package iface

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseInstances reads the named network instances from the `network` section of one
// delivery, with the parser the network-instance plugin uses. delivered is false when the
// delivery has no such section, which says nothing about the running instances.
//
// The registry that networkinstance.SetRegistry holds is no source for this component:
// its owner fills it in an apply of its own, in no fixed order with this one.
func parseInstances(sections []sdk.ConfigSection) (instances *networkinstance.Registry, delivered bool, err error) {
	for i := range sections {
		if sections[i].Root != networkinstance.ConfigRoot {
			continue
		}
		instances, err = networkinstance.ParseConfig(sections[i].Data)
		return instances, true, err
	}
	return nil, false, nil
}

// instanceMember is one interface that a config puts in a named network instance.
type instanceMember struct {
	// Name is the interface as the instance lists it, such as uplink.100.
	Name string
	// Device is the kernel device of the interface. It is empty while the interface is
	// bound to no device: its network card is missing, or two cards fit its selector.
	Device string
	// Instance and Table are those of the network instance.
	Instance string
	Table    uint32
	// Created says that Ze makes the device when it is absent.
	Created bool
	// Disabled says that the config disables the interface or its unit, so Ze neither
	// makes the device nor misses it.
	Disabled bool
}

// instanceMembers answers each interface that cfg puts in a named network instance, sorted
// by device. devices is the answer of bindDevices for cfg.
func (cfg *ifaceConfig) instanceMembers(devices map[string]string) []instanceMember {
	if cfg == nil {
		return nil
	}
	named := cfg.Instances.Named()
	if len(named) == 0 {
		return nil
	}
	known := cfg.interfaceDevices(devices)
	var members []instanceMember
	for i := range named {
		for _, name := range named[i].Interfaces {
			// The config checks refuse a name that is no interface. One that passes them
			// names a device that Ze does not make.
			member, found := known[name]
			if !found {
				member = instanceMember{Device: name}
			}
			member.Name, member.Instance, member.Table = name, named[i].Name, named[i].TableID
			members = append(members, member)
		}
	}
	slices.SortFunc(members, func(a, b instanceMember) int {
		return cmp.Or(cmp.Compare(a.Device, b.Device), cmp.Compare(a.Name, b.Name))
	})
	return members
}

// interfaceDevices answers the device of each interface of cfg by the name an instance
// lists it with: an entry, a further device of its kind such as the peer end of a veth, and
// <entry>.<vlan-id> for a VLAN unit.
// It fills Device, Created and Disabled.
func (cfg *ifaceConfig) interfaceDevices(devices map[string]string) map[string]instanceMember {
	known := make(map[string]instanceMember)
	entries := allIfaceEntries(cfg)
	for i := range entries {
		e := &entries[i]
		device, bound := deviceFor(devices, e.Name)
		known[e.Name] = instanceMember{Device: device, Created: true, Disabled: e.Disable}
		for j := range e.Units {
			u := &e.Units[j]
			if u.VLANID <= 0 {
				continue
			}
			unit := instanceMember{Disabled: e.Disable || u.Disable}
			if bound {
				// A VLAN over a missing card is not made, so it is missing with the card.
				unit.Device, unit.Created = unitOSName(device, u), true
			}
			known[unitOSName(e.Name, u)] = unit
		}
	}
	// An ethernet entry selects a network card, and the session of a PPPoE client makes
	// its device. An apply makes neither.
	for i := range cfg.Ethernet {
		card := known[cfg.Ethernet[i].Name]
		card.Created = false
		known[cfg.Ethernet[i].Name] = card
	}
	for i := range cfg.PPPoEClient {
		client := &cfg.PPPoEClient[i]
		known[client.Name] = instanceMember{Device: client.Name, Disabled: client.Disable}
	}
	for _, further := range cfg.furtherDevices() {
		known[further.name] = instanceMember{Device: further.name, Created: true, Disabled: further.disabled}
	}
	return known
}

// configuredDevices answers the kernel devices that cfg keeps: those it makes, and each
// network card and PPPoE session it names. A device that Ze makes and that cfg disables is
// not one of them, because the apply deletes it.
func (cfg *ifaceConfig) configuredDevices(devices map[string]string) map[string]bool {
	kept := make(map[string]bool)
	if cfg == nil {
		return kept
	}
	for _, known := range cfg.interfaceDevices(devices) {
		if known.Created && known.Disabled {
			continue
		}
		if known.Device != "" {
			kept[known.Device] = true
		}
	}
	return kept
}

// madeDevices answers, for each device that Ze makes for cfg, the name of the interface that
// makes it. That is the device itself, and for a further device the one it comes with.
func (cfg *ifaceConfig) madeDevices(devices map[string]string) map[string]string {
	made := make(map[string]string)
	if cfg == nil {
		return made
	}
	for _, known := range cfg.interfaceDevices(devices) {
		if !known.Created {
			continue
		}
		if known.Disabled {
			continue
		}
		if known.Device != "" {
			made[known.Device] = known.Device
		}
	}
	for _, further := range cfg.furtherDevices() {
		if made[further.name] != "" {
			made[further.name] = further.maker
		}
	}
	return made
}

// instanceCreator answers what makes the devices of cfg. A device of a member joins its
// instance before it is up. With no named instance that is b itself (except on a
// TableInstanceBackend with a non-zero main table ID). The caller MUST have run
// placeInterfaces for cfg before, because the device or table of each instance has to be there.
func (cfg *ifaceConfig) instanceCreator(devices map[string]string, b Backend) (DeviceCreator, error) {
	members := cfg.instanceMembers(devices)
	if tb, ok := b.(TableInstanceBackend); ok {
		tables := make(map[string]uint32, len(members))
		for i := range members {
			if members[i].Device != "" {
				tables[members[i].Device] = members[i].Table
			}
		}
		if len(tables) == 0 && cfg.VPPMainTableID == 0 {
			return b, nil
		}
		return tb.TableCreatorIn(cfg.VPPMainTableID, func(device string) uint32 {
			if tableID, found := tables[device]; found {
				return tableID
			}
			return cfg.VPPMainTableID
		}), nil
	}
	if len(members) == 0 {
		return b, nil
	}
	kernel, capable := b.(InstanceBackend)
	if !capable {
		return nil, instancesUnsupported(members[0].Instance)
	}
	instances := make(map[string]string, len(members))
	for i := range members {
		if members[i].Device != "" {
			instances[members[i].Device] = members[i].Instance
		}
	}
	return kernel.CreatorIn(func(device string) string { return instances[device] }), nil
}

// tableForDevice answers the VPP table ID that device belongs to under cfg:
// its named network instance table when present, otherwise cfg.VPPMainTableID.
func (cfg *ifaceConfig) tableForDevice(devices map[string]string, device string) uint32 {
	for _, member := range cfg.instanceMembers(devices) {
		if member.Device == device {
			return member.Table
		}
	}
	return cfg.VPPMainTableID
}

// instancesUnsupported refuses a named instance on a backend that can hold none.
func instancesUnsupported(instance string) error {
	var problem, fix textbuf.Buffer
	problem.Str("network instance ").Str(instance).Str(": the interface backend cannot hold a named network instance")
	fix.Str("delete network instance ").Str(instance)
	return opererr.New(problem.String(),
		"a named network instance is a VRF device of the Linux kernel, and only the kernel backend on Linux makes one",
		fix.String())
}
