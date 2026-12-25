// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: config.go -- parseInterface, which reads the entries this file names

package isis

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the interfaces IS-IS names. Each circuit runs on an interface
// of its own network instance, so a config that names an interface outside that
// instance is refused. Values answers the top-level default-instance circuits,
// and InInstance answers the circuits of each named instance. SendsPackets is
// set so a top-level circuit naming a VRF master device is refused too.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature: "IS-IS",
		SchemaPaths: []string{
			configRoot + "/interfaces/interface/name",
			instanceBlock + "/interfaces/interface/name",
		},
		Kind:         ni.InterfaceUseName,
		Values:       interfaceUseValues,
		InInstance:   instanceInterfaceUseValues,
		SendsPackets: true,
	}); err != nil {
		panic("BUG: isis: interface use: " + err.Error())
	}
}

// interfaceUseValues answers the entries of the default-instance IS-IS
// interface list. One with `enabled false` counts too: it would be refused on
// the day it is enabled.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	return isisInterfaceUseValues(configvalue.Section(Namespace, root), Namespace)
}

// instanceInterfaceUseValues answers the entries of the IS-IS interface list
// inside each named network instance.
func instanceInterfaceUseValues(root map[string]any) []ni.InstanceInterfaceValue {
	var values []ni.InstanceInterfaceValue
	for _, block := range instanceISISBlocks(root) {
		for _, value := range isisInterfaceUseValues(block.fields, block.path) {
			values = append(values, ni.InstanceInterfaceValue{
				Instance:          block.instance,
				InterfaceUseValue: value,
			})
		}
	}
	return values
}

// isisInterfaceUseValues answers the entries of the IS-IS interface list inside
// block, whose config path is path.
func isisInterfaceUseValues(block map[string]any, path string) []ni.InterfaceUseValue {
	interfaces := configvalue.Section("interfaces", block)
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(interfaces[labelInterface]) {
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
