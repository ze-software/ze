// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: groups.go -- extractGroupSpecs, which reads the same groups

package vrrp

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// groupInterfaceKinds are the interface lists whose units take a VRRP group.
// ze-vrrp-conf.yang augments each, and a test compares the two.
var groupInterfaceKinds = []string{"bond", "bridge", "dummy", "ethernet", "veth"}

// init declares the interface each VRRP group runs on. VRRP works in the
// default network instance only, so a group on an interface of another one is
// refused.
func init() {
	var paths []string
	for _, kind := range groupInterfaceKinds {
		for _, family := range []string{familyIPv4, familyIPv6} {
			paths = append(paths, configRoot+"/"+kind+"/unit/"+family+"/vrrp/group/name")
		}
	}
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "VRRP",
		SchemaPaths: paths,
		Kind:        ni.InterfaceUseName,
		Values:      interfaceUseValues,
	}); err != nil {
		panic("BUG: vrrp: interface use: " + err.Error())
	}
}

// interfaceUseValues answers, for each VRRP group, the interface of the unit it
// is written under. A unit with a vlan-id is the interface <name>.<vlan-id>. It
// reads every interface list, as extractGroupSpecs does. A group of a disabled
// unit counts too: it would be refused on the day the unit is enabled.
//
// `track interface` is not a use: a group reads the state of that interface,
// which it can do for an interface of any instance.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	section := configvalue.Section(configRoot, root)
	var values []ni.InterfaceUseValue
	for _, kind := range slices.Sorted(maps.Keys(section)) {
		for _, entry := range configvalue.ListEntries(section[kind]) {
			path := configRoot + " " + kind + " " + configtext.QuoteCommandWord(entry.Key)
			for _, unit := range configvalue.ListEntries(entry.Fields["unit"]) {
				values = append(values, unitGroupValues(entry.Key, path, unit)...)
			}
		}
	}
	return values
}

// unitGroupValues answers the VRRP groups of one unit of the interface name,
// whose config path is path.
func unitGroupValues(name, path string, unit configvalue.ListEntry) []ni.InterfaceUseValue {
	vlanID, err := unitVLANID(name, unit.Fields)
	// refuse-by-default: guards extractGroupSpecs -- a unit whose vlan-id is no number is no interface, and that reader refuses the config for it.
	if err != nil {
		return nil
	}
	var values []ni.InterfaceUseValue
	for _, family := range []string{familyIPv4, familyIPv6} {
		groups := configvalue.Section(family+"/vrrp", unit.Fields)["group"]
		for _, group := range configvalue.ListEntries(groups) {
			values = append(values, ni.InterfaceUseValue{
				Value: unitDeviceName(name, vlanID),
				Path: path + " unit " + configtext.QuoteCommandWord(unit.Key) + " " + family +
					" vrrp group " + configtext.QuoteCommandWord(group.Key),
			})
		}
	}
	return values
}
