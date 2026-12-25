// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: groups.go -- extractGroupSpecs, which reads the same groups

package vrrp

import (
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// groupInterfaceKinds are the interface lists whose units take a VRRP group.
// ze-vrrp-conf.yang augments each, and a test compares the two.
var groupInterfaceKinds = []string{"bond", "bridge", "dummy", "ethernet", "veth"}

// interfaceUseFeature names VRRP to the checks that read these registrations.
const interfaceUseFeature = "VRRP"

// init declares the interface each VRRP group runs on, and the virtual
// addresses it puts there. VRRP works in the default network instance only, so a
// group on an interface of another one is refused.
func init() {
	paths := make([]string, 0, 2*len(groupInterfaceKinds))
	for _, kind := range groupInterfaceKinds {
		for _, family := range []string{familyIPv4, familyIPv6} {
			paths = append(paths, configRoot+"/"+kind+"/unit/"+family+"/vrrp/group/name")
		}
	}
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     interfaceUseFeature,
		SchemaPaths: paths,
		Kind:        ni.InterfaceUseName,
		Values:      interfaceUseValues,
	}); err != nil {
		panic("BUG: vrrp: interface use: " + err.Error())
	}
	if err := ni.RegisterAddressSource(ni.AddressSource{Feature: interfaceUseFeature, Values: virtualAddressValues}); err != nil {
		panic("BUG: vrrp: address source: " + err.Error())
	}
}

// writtenGroup is one VRRP group as the config has it, before any check of its
// values.
type writtenGroup struct {
	// entry and unit name the unit the group is written under.
	entry, unit string
	// device is the interface that unit is, <entry>.<vlan-id> with a vlan-id.
	device string
	// path is the config path of the group, as an operator types it.
	path   string
	fields map[string]any
}

// writtenGroups answers the VRRP groups of root. It reads every interface list,
// as extractGroupSpecs does. A group of a disabled unit is one of them.
func writtenGroups(root map[string]any) []writtenGroup {
	section := configvalue.Section(configRoot, root)
	var groups []writtenGroup
	for _, kind := range slices.Sorted(maps.Keys(section)) {
		for _, entry := range configvalue.ListEntries(section[kind]) {
			path := configRoot + " " + kind + " " + configtext.QuoteCommandWord(entry.Key)
			for _, unit := range configvalue.ListEntries(entry.Fields["unit"]) {
				groups = append(groups, unitGroups(entry.Key, path, unit)...)
			}
		}
	}
	return groups
}

// unitGroups answers the VRRP groups of one unit of the interface name, whose
// config path is path.
func unitGroups(name, path string, unit configvalue.ListEntry) []writtenGroup {
	vlanID, err := unitVLANID(name, unit.Fields)
	// refuse-by-default: guards extractGroupSpecs -- a unit whose vlan-id is no number is no interface, and that reader refuses the config for it.
	if err != nil {
		return nil
	}
	var written []writtenGroup
	for _, family := range []string{familyIPv4, familyIPv6} {
		groups := configvalue.Section(family+"/vrrp", unit.Fields)["group"]
		for _, group := range configvalue.ListEntries(groups) {
			written = append(written, writtenGroup{
				entry:  name,
				unit:   unit.Key,
				device: unitDeviceName(name, vlanID),
				path: path + " unit " + configtext.QuoteCommandWord(unit.Key) + " " + family +
					" vrrp group " + configtext.QuoteCommandWord(group.Key),
				fields: group.Fields,
			})
		}
	}
	return written
}

// interfaceUseValues answers, for each VRRP group, the interface of the unit it
// is written under. A unit with a vlan-id is the interface <name>.<vlan-id>. A
// group of a disabled unit counts too: it would be refused on the day the unit
// is enabled.
//
// `track interface` is not a use: a group reads the state of that interface,
// which it can do for an interface of any instance.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	groups := writtenGroups(root)
	values := make([]ni.InterfaceUseValue, 0, len(groups))
	for _, group := range groups {
		values = append(values, ni.InterfaceUseValue{Value: group.device, Path: group.path})
	}
	return values
}

// virtualAddressValues answers each virtual-address of each VRRP group, with the
// unit it is on and the path of its group. The router has the address while it is
// master, and the config is what says that it can have it. Text that is no
// address is left out: the type of the leaf refuses it.
func virtualAddressValues(root map[string]any) []ni.GivenAddress {
	var given []ni.GivenAddress
	for _, group := range writtenGroups(root) {
		for _, text := range configvalue.LeafList(group.fields["virtual-address"]) {
			address, err := netip.ParseAddr(text)
			if err != nil {
				continue
			}
			given = append(given, ni.GivenAddress{
				Address: address, Interface: group.entry, Unit: group.unit, Path: group.path,
			})
		}
	}
	return given
}
