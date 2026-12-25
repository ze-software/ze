// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: config.go -- parseInterface, which reads the entries this file names

package ospf

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// addressFamilyBlocks are the containers of `ospf address-family`. Each has an
// interface list of its own.
var addressFamilyBlocks = []string{
	afNameIPv6, afNameIPv6Unicast, afNameIPv6Multicast, afNameIPv4Unicast, afNameIPv4Multicast,
}

// init declares the interfaces OSPF names in the default instance and in each
// named network instance. A default-instance OSPF block naming an interface of
// a named instance (or a VRF device) is refused, and a named instance's OSPF
// block naming an interface outside that instance (or any VRF device) is
// refused.
func init() {
	paths := make([]string, 0, 2*(1+len(addressFamilyBlocks)))
	paths = append(paths,
		"ospf/interfaces/interface/name",
		instanceBlock+"/interfaces/interface/name",
	)
	for _, family := range addressFamilyBlocks {
		paths = append(paths,
			"ospf/address-family/"+family+"/interfaces/interface/name",
			instanceBlock+"/address-family/"+family+"/interfaces/interface/name",
		)
	}
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:      "OSPF",
		SchemaPaths:  paths,
		Kind:         ni.InterfaceUseName,
		Values:       interfaceUseValues,
		InInstance:   instanceInterfaceUseValues,
		SendsPackets: true,
	}); err != nil {
		panic("BUG: ospf: interface use: " + err.Error())
	}
}

// interfaceUseValues answers the interfaces of default-instance OSPFv2 and of
// each OSPFv3 address family. One with `enabled false` counts too: it would be
// refused on the day it is enabled.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	return interfaceBlockValues(configvalue.Section(Namespace, root), Namespace)
}

// instanceInterfaceUseValues answers the interfaces of OSPFv2 and of each
// OSPFv3 address family inside each named network instance's `ospf` block.
func instanceInterfaceUseValues(root map[string]any) []ni.InstanceInterfaceValue {
	var values []ni.InstanceInterfaceValue
	for _, block := range instanceOSPFBlocks(root) {
		for _, value := range interfaceBlockValues(block.fields, block.path) {
			values = append(values, ni.InstanceInterfaceValue{
				Instance:          block.instance,
				InterfaceUseValue: value,
			})
		}
	}
	return values
}

// interfaceBlockValues answers the interfaces of OSPFv2 and of each OSPFv3
// address family inside section, whose operator config path is basePath.
func interfaceBlockValues(section map[string]any, basePath string) []ni.InterfaceUseValue {
	values := interfaceListValues(section, basePath)
	families := configvalue.Section(keywordAddressFamily, section)
	for _, family := range addressFamilyBlocks {
		values = append(values, interfaceListValues(configvalue.Section(family, families),
			basePath+" "+keywordAddressFamily+" "+family)...)
	}
	return values
}

// interfaceListValues answers the entries of the interface list in block, whose
// config path is path.
func interfaceListValues(block map[string]any, path string) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(configvalue.Section("interfaces", block)[labelInterface]) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			continue // no config tree writes such a key record, so the entry names no interface
		}
		values = append(values, ni.InterfaceUseValue{
			Value: name,
			Path:  path + " interfaces interface " + configtext.QuoteCommandWord(entry.Key),
		})
	}
	return values
}
