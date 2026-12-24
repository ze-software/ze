// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: config.go -- the parser of the same two session lists

package bfd

import (
	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// instanceUseFeature starts the reason of a refusal of a session of the default
// instance.
const instanceUseFeature = "a BFD session with no network-instance, or with network-instance default,"

// A session of the default instance cannot use an interface of a named one, nor
// an address only such an interface holds, and a session with
// `network-instance <name>` cannot use an interface outside that instance. The
// commit refuses all three.
func init() {
	for _, use := range []ni.InterfaceUse{{
		Feature:     instanceUseFeature,
		SchemaPaths: []string{"bfd/single-hop-session/interface"},
		Kind:        ni.InterfaceUseName,
		Values: func(root map[string]any) []ni.InterfaceUseValue {
			return defaultSessionValues(root, "single-hop-session", "interface", "")
		},
		InInstance: instanceSessionInterfaces,
	}, {
		Feature:     instanceUseFeature,
		SchemaPaths: []string{"bfd/single-hop-session/local", "bfd/multi-hop-session/local"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values: func(root map[string]any) []ni.InterfaceUseValue {
			return append(
				defaultSessionValues(root, "single-hop-session", "local", " local"),
				defaultSessionValues(root, "multi-hop-session", "local", "")...)
		},
	}} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: bfd: interface use: " + err.Error())
		}
	}
}

// defaultSessionValues answers what leaf holds in each session of list that
// runs in the default instance. suffix completes the path of the leaf. It is
// empty for a key leaf, because the address of the entry already holds that one
// (`192.0.2.7 interface eth0`).
func defaultSessionValues(root map[string]any, list, leaf, suffix string) []ni.InterfaceUseValue {
	section, _ := root[configRoot].(map[string]any) // no bfd block names no interface
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(section[list]) {
		if defaultVRF(stringField(entry.Fields, keyNetworkInstance)) != api.DefaultVRF {
			continue
		}
		value := stringField(entry.Fields, leaf)
		if value == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: value,
			Path:  configRoot + " " + list + " " + entry.Key + suffix,
		})
	}
	return values
}

// instanceSessionInterfaces answers the interface of each single-hop session that
// runs in a named instance.
func instanceSessionInterfaces(root map[string]any) []ni.InstanceInterfaceValue {
	const list = "single-hop-session"
	section, _ := root[configRoot].(map[string]any) // no bfd block names no interface
	var values []ni.InstanceInterfaceValue
	for _, entry := range configvalue.ListEntries(section[list]) {
		vrf := defaultVRF(stringField(entry.Fields, keyNetworkInstance))
		if vrf == api.DefaultVRF {
			continue
		}
		device := stringField(entry.Fields, "interface")
		if device == "" {
			continue
		}
		values = append(values, ni.InstanceInterfaceValue{Instance: vrf, InterfaceUseValue: ni.InterfaceUseValue{
			Value: device,
			Path:  configRoot + " " + list + " " + entry.Key,
		}})
	}
	return values
}
