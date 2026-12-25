// Design: docs/architecture/cli/command-namespacing.md -- the addresses that a config gives the interfaces of one instance
// Related: address_source.go -- AddressSource, the addresses a feature adds to those of the interfaces
// Related: interface_use.go -- addressHolders, which reads the same units for the members of the named instances

package networkinstance

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
)

// AddressHolder is one place of a config that gives an address to an interface.
type AddressHolder struct {
	// Interface is the name of the interface. A unit with a vlan-id is the
	// interface <entry>.<vlan-id>.
	Interface string
	// Path is the config path of the feature value that gives the address, and ""
	// when the unit itself has it.
	Path string
	// Entry is the name of the interface without a vlan-id.
	Entry string
	// Unit is the key of the unit.
	Unit string
}

// HolderFate says what a config does with the unit of an AddressHolder of an
// earlier config. Zero is invalid.
type HolderFate uint8

const (
	// HolderFateUnspecified is the invalid zero value.
	HolderFateUnspecified HolderFate = iota
	// HolderKept marks a unit that is there, enabled and in the same instance.
	HolderKept
	// HolderInterfaceDeleted marks an interface that the config does not have.
	HolderInterfaceDeleted
	// HolderInterfaceDisabled marks an interface that is disabled.
	HolderInterfaceDisabled
	// HolderUnitDeleted marks a unit that its interface does not have.
	HolderUnitDeleted
	// HolderUnitDisabled marks a unit that is disabled.
	HolderUnitDisabled
	// HolderMoved marks a unit that is in another network instance.
	HolderMoved
)

// InstanceAddresses holds the addresses that one config gives the interfaces of
// one network instance. Safe for concurrent use: nothing changes it after
// AddressesOf.
type InstanceAddresses struct {
	instance string
	// owners maps each interface of a named instance to that instance.
	owners map[string]string
	// devices maps each configured interface to its kernel device.
	devices map[string]InterfaceDevice
	// entries maps each interface, without a vlan-id, to whether it is disabled.
	entries map[string]bool
	units   map[unitKey]configuredUnit
	holders map[netip.Addr][]AddressHolder
	// elsewhere maps an address to the interfaces of other instances that have it.
	elsewhere map[netip.Addr][]InstanceInterface
}

// InstanceInterface is an interface and the network instance it belongs to.
type InstanceInterface struct {
	// Interface is the name of the interface, <entry>.<vlan-id> with a vlan-id.
	Interface string
	// Instance is DefaultName for an interface of no named instance.
	Instance string
}

// unitKey names one unit of a config.
type unitKey struct{ entry, unit string }

// configuredUnit is one unit as a config has it.
type configuredUnit struct {
	unitKey
	// name is the interface the unit is, <entry>.<vlan-id> with a vlan-id.
	name string
	// fields is the unit in Tree.ToPluginMap form.
	fields map[string]any
	// entryDisabled and disabled say whether its interface, and it, is disabled.
	entryDisabled bool
	disabled      bool
}

// AddressesOf answers the addresses that root gives the interfaces of instance:
// those of their units, and those the registered address sources put on them. r
// holds the named instances of root, root is a whole config in Tree.ToPluginMap
// form, and kinds is what ValidateInterfaceCollisions takes. The loopback
// belongs to the default instance.
//
// Ze installs no address of a disabled interface or unit, so neither has one
// here. An address that no config holds, such as a DHCP lease, is not here either.
func AddressesOf(instance string, r *Registry, root map[string]any, kinds []string) *InstanceAddresses {
	a := &InstanceAddresses{
		instance: instance,
		owners:   make(map[string]string),
		devices:  InterfaceDevices(root, kinds),
		entries:  make(map[string]bool),
		units:    make(map[unitKey]configuredUnit),
		holders:  make(map[netip.Addr][]AddressHolder),

		elsewhere: make(map[netip.Addr][]InstanceInterface),
	}
	for _, named := range r.Named() {
		for _, name := range named.Interfaces {
			a.owners[name] = named.Name
		}
	}
	for _, device := range unitDevices(root, kinds) {
		_, disabled := device.Fields[interfaceDisable]
		a.entries[device.Name] = disabled
	}
	for _, unit := range configuredUnits(root, kinds) {
		a.units[unit.unitKey] = unit
		for _, address := range unitAddresses(unit.fields) {
			a.add(address, unit.unitKey, "")
		}
	}
	for _, source := range AddressSources() {
		for _, given := range source.Values(root) {
			a.add(given.Address.Unmap(), unitKey{entry: given.Interface, unit: given.Unit}, given.Path)
		}
	}
	for address := range a.holders {
		slices.SortFunc(a.holders[address], func(x, y AddressHolder) int {
			return cmp.Or(strings.Compare(x.Interface, y.Interface), strings.Compare(x.Path, y.Path))
		})
	}
	for address := range a.elsewhere {
		slices.SortFunc(a.elsewhere[address], func(x, y InstanceInterface) int {
			return strings.Compare(x.Interface, y.Interface)
		})
	}
	return a
}

// add records that the unit at key has address, when that unit is enabled and
// belongs to the instance. An address of another instance goes to addElsewhere.
func (a *InstanceAddresses) add(address netip.Addr, key unitKey, path string) {
	holder := AddressHolder{Path: path, Entry: key.entry, Unit: key.unit}
	if fate, _ := a.Fate(holder); fate != HolderKept {
		a.addElsewhere(address, key)
		return
	}
	holder.Interface = a.units[key].name
	if !slices.Contains(a.holders[address], holder) {
		a.holders[address] = append(a.holders[address], holder)
	}
}

// Holders answers the places that have address, sorted by interface and path. An
// address with a zone, such as fe80::1%eth0, is only on the interface that has
// the zone as its name or its kernel device. The caller owns the result.
func (a *InstanceAddresses) Holders(address netip.Addr) []AddressHolder {
	zone := address.Zone()
	var holders []AddressHolder
	for _, holder := range a.holders[address.WithZone("").Unmap()] {
		if zone == "" || zone == holder.Interface || zone == a.devices[holder.Interface].Name {
			holders = append(holders, holder)
		}
	}
	return holders
}

// addElsewhere records that the unit at key has address, when that unit belongs
// to another instance.
func (a *InstanceAddresses) addElsewhere(address netip.Addr, key unitKey) {
	unit, present := a.units[key]
	if !present {
		return
	}
	owner := cmp.Or(a.owners[unit.name], DefaultName)
	if owner == a.instance {
		return
	}
	disabled := unit.entryDisabled || unit.disabled
	if disabled && owner == DefaultName {
		return
	}
	found := InstanceInterface{Interface: unit.name, Instance: owner}
	if !slices.Contains(a.elsewhere[address], found) {
		a.elsewhere[address] = append(a.elsewhere[address], found)
	}
}

// Elsewhere answers the interfaces of the other instances that have address,
// sorted by name. A caller asks it when Holders answers none, to say where the
// address is. A zone is read as Holders reads it. The caller owns the result.
//
// A disabled interface or unit of a named instance counts, as it does for
// ValidateInterfaceUses: otherwise a config would be accepted now and refused on
// the day the interface is enabled. One of the default instance does not count.
func (a *InstanceAddresses) Elsewhere(address netip.Addr) []InstanceInterface {
	zone := address.Zone()
	var found []InstanceInterface
	for _, at := range a.elsewhere[address.WithZone("").Unmap()] {
		if zone == "" || zone == at.Interface || zone == a.devices[at.Interface].Name {
			found = append(found, at)
		}
	}
	return found
}

// Fate says what this config does with the unit of holder, which can come from
// the InstanceAddresses of another config. movedTo is the instance that has the
// unit, and is set for HolderMoved alone.
func (a *InstanceAddresses) Fate(holder AddressHolder) (fate HolderFate, movedTo string) {
	entryDisabled, present := a.entries[holder.Entry]
	if !present {
		return HolderInterfaceDeleted, ""
	}
	if entryDisabled {
		return HolderInterfaceDisabled, ""
	}
	unit, present := a.units[unitKey{entry: holder.Entry, unit: holder.Unit}]
	if !present {
		return HolderUnitDeleted, ""
	}
	if unit.disabled {
		return HolderUnitDisabled, ""
	}
	owner := cmp.Or(a.owners[unit.name], DefaultName)
	if owner != a.instance {
		return HolderMoved, owner
	}
	return HolderKept, ""
}

// unitDevices answers the interfaces of root that can have units: the loopback,
// and the devices of each entry of the lists kinds.
func unitDevices(root map[string]any, kinds []string) []ifacekind.Device {
	section, _ := root[interfaceRoot].(map[string]any)         // no interface section has no interface
	loopback, _ := section[interfaceLoopback].(map[string]any) // no loopback block gives it no unit
	devices := []ifacekind.Device{{Name: LoopbackName, Fields: loopback}}
	for _, kind := range kinds {
		for _, entry := range configvalue.ListEntries(section[kind]) {
			devices = append(devices, ifacekind.Devices(kind, entry.Key, entry.Fields)...)
		}
	}
	return devices
}

// configuredUnits answers the units of the unitDevices of root. A disabled unit
// is one of them, and a reader decides what that means.
func configuredUnits(root map[string]any, kinds []string) []configuredUnit {
	var units []configuredUnit
	for _, device := range unitDevices(root, kinds) {
		_, entryDisabled := device.Fields[interfaceDisable]
		for _, unit := range configvalue.ListEntries(device.Fields[interfaceUnit]) {
			name := device.Name
			if vlanID, _ := unit.Fields[interfaceVLANID].(string); vlanID != "" { // a unit with no vlan-id is its parent's device
				name = device.Name + "." + vlanID
			}
			_, disabled := unit.Fields[interfaceDisable]
			units = append(units, configuredUnit{
				entry:         device.Name,
				unit:          unit.Key,
				name:          name,
				fields:        unit.Fields,
				entryDisabled: entryDisabled,
				disabled:      disabled,
			})
		}
	}
	return units
}
