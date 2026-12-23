// Design: docs/architecture/cli/command-namespacing.md -- the device of an interface the config names otherwise
// Related: validate.go -- configuredInterfaces, the interface names a config declares
// Related: interface_use.go -- membership, which compares devices as well as names

package networkinstance

import (
	"github.com/ze-software/ze/internal/core/configvalue"
)

const (
	interfaceEthernet = "ethernet"
	interfaceOSName   = "os-name"
	interfaceMAC      = "mac"
	interfaceMatch    = "match"
)

// InterfaceDevice says which kernel device a configured interface is.
type InterfaceDevice struct {
	// Name is the device. It is empty when HardwareMAC selects the device,
	// because only the running system can then tell its name.
	Name string
	// HardwareMAC is the configured `mac match`. For a VLAN unit it selects the
	// parent device.
	HardwareMAC string
	// VLANID is set beside HardwareMAC for a VLAN unit, whose device is
	// <parent device>.<vlan-id>.
	VLANID string
}

// InterfaceDevices maps each interface root configures to its kernel device.
// root and kinds are what ValidateInterfaceCollisions takes. The caller owns
// the result.
//
// The name of an interface is its device, except for an ethernet entry with a
// selector and the VLAN units of that entry. `mac match` wins over `os-name`,
// as it does where internal/component/iface resolves a name.
func InterfaceDevices(root map[string]any, kinds []string) map[string]InterfaceDevice {
	devices := make(map[string]InterfaceDevice)
	for name := range configuredInterfaces(root, kinds) {
		devices[name] = InterfaceDevice{Name: name}
	}
	section, _ := root[interfaceRoot].(map[string]any) // no interface section declares no interface
	for _, entry := range configvalue.ListEntries(section[interfaceEthernet]) {
		selected := selectedDevice(entry.Fields)
		if selected == (InterfaceDevice{}) {
			continue
		}
		devices[entry.Key] = selected
		for _, unit := range configvalue.ListEntries(entry.Fields[interfaceUnit]) {
			vlanID, _ := unit.Fields[interfaceVLANID].(string) // a unit with no vlan-id is its parent's device
			if vlanID == "" {
				continue
			}
			devices[entry.Key+"."+vlanID] = selected.vlanUnit(vlanID)
		}
	}
	return devices
}

// selectedDevice answers what the selectors of an ethernet entry say, and the
// zero value for an entry with none.
func selectedDevice(entry map[string]any) InterfaceDevice {
	mac, _ := entry[interfaceMAC].(map[string]any) // an entry with no mac block has no `mac match`
	if match, _ := mac[interfaceMatch].(string); match != "" {
		return InterfaceDevice{HardwareMAC: match}
	}
	osName, _ := entry[interfaceOSName].(string) // an entry with no os-name is its own device
	return InterfaceDevice{Name: osName}
}

// vlanUnit answers the device of the unit with vlanID on d.
func (d InterfaceDevice) vlanUnit(vlanID string) InterfaceDevice {
	if d.HardwareMAC != "" {
		return InterfaceDevice{HardwareMAC: d.HardwareMAC, VLANID: vlanID}
	}
	return InterfaceDevice{Name: d.Name + "." + vlanID}
}
