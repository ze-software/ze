// Design: docs/architecture/cli/command-namespacing.md -- show network instance reads named instances from the kernel
// Related: cmd_show.go -- instanceView.rows, which asks here
// Related: kernel_linux.go -- readKernelLinks on Linux
// Related: kernel_other.go -- readKernelLinks on other systems

package networkinstance

import (
	"bytes"
	"maps"
	"net"
	"slices"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// kernelLink is what `show network instance` reads of one kernel link.
type kernelLink struct {
	name  string
	index int
	// master is the index of the link this one is a member of, and 0 for none.
	master int
	// table is the route table of a VRF device Ze made, and 0 for any other link.
	table uint32
	// hardwareMAC is the permanent address, or the current one of a link that
	// reports no permanent address.
	hardwareMAC net.HardwareAddr
	// stacked marks a link whose address is the one of its parent device.
	stacked bool
}

// kernelReader answers every link of the kernel. instance is the named instance
// a refusal names.
type kernelReader func(instance string) ([]kernelLink, error)

// kernelInstances says what the kernel holds of the named instances.
type kernelInstances struct {
	links []kernelLink
	// configured maps a device to the interface the config calls it.
	configured map[string]string
}

func newKernelInstances(links []kernelLink, devices map[string]ni.InterfaceDevice) kernelInstances {
	configured := make(map[string]string, len(devices))
	for _, name := range slices.Sorted(maps.Keys(devices)) {
		device := devices[name].Name
		if mac := devices[name].HardwareMAC; mac != "" {
			device = deviceWithMAC(links, mac)
			if device == "" {
				continue
			}
			if vlanID := devices[name].VLANID; vlanID != "" {
				device += "." + vlanID
			}
		}
		if _, held := configured[device]; !held {
			configured[device] = name
		}
	}
	return kernelInstances{links: links, configured: configured}
}

// interfaces answers the members the kernel has for instance, sorted, by the
// name the config gives each one and by its device name for a link the config
// does not know. It answers false when the kernel lacks the device of the
// instance, or has it with another table.
func (k *kernelInstances) interfaces(instance *ni.Instance) ([]string, bool) {
	device := slices.IndexFunc(k.links, func(link kernelLink) bool {
		return link.name == instance.Name && link.table == instance.TableID
	})
	if device < 0 {
		return nil, false
	}
	var members []string
	for i := range k.links {
		if k.links[i].master != k.links[device].index {
			continue
		}
		name := k.links[i].name
		if configured, ok := k.configured[name]; ok {
			name = configured
		}
		members = append(members, name)
	}
	slices.Sort(members)
	return members, true
}

// deviceWithMAC answers the one device whose own hardware address is mac, and ""
// for none or several. It leaves out the links that take their address from
// another one, a VLAN from its parent and a bridge or bond from its port, as
// internal/component/iface does where it resolves a `mac match`
// (devicesWithMAC).
func deviceWithMAC(links []kernelLink, mac string) string {
	want, err := net.ParseMAC(mac)
	// refuse-by-default: guards newKernelInstances -- a `mac match` that is no address selects no device, and the leaf's own type refuses it.
	if err != nil {
		return ""
	}
	masters := make(map[int]struct{})
	for i := range links {
		masters[links[i].master] = struct{}{}
	}
	found := ""
	for i := range links {
		if links[i].stacked {
			continue
		}
		if _, isMaster := masters[links[i].index]; isMaster {
			continue
		}
		if !bytes.Equal(links[i].hardwareMAC, want) {
			continue
		}
		if found != "" {
			return ""
		}
		found = links[i].name
	}
	return found
}
