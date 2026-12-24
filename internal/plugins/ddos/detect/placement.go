// Design: docs/architecture/ddos/cp-survival-5-detect-5-characterization.md -- the network instance an attack comes in on
// Overview: detector.go -- classifyDirection, which asks here

package detect

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// instanceOfDevice answers the network instance that receives every packet the counter of
// device holds. placed is false when that is not certain:
//   - the device cannot be read, or the kernel and the running config disagree about it;
//   - it is a port of a bridge or a bond;
//   - a VLAN over it is in another instance, because its packets count on both devices;
//   - it is in the default instance, and a named one has a tunnel or a PPPoE client, whose
//     packets a device of the default instance carries.
//
// The caller MUST NOT hold d.mu.
func (d *detector) instanceOfDevice(device string, registry *networkinstance.Registry) (instance networkinstance.Ref, placed bool) {
	if device == "" {
		return networkinstance.Ref{}, false
	}
	link, err := iface.GetLink(device)
	if err != nil {
		return networkinstance.Ref{}, false
	}
	// The counter of a VRF device holds what its members receive, and nothing else.
	if link.Type == vrfnet.LinkKindVRF {
		return namedOrUnplaced(registry, device)
	}
	holders, encapsulated, err := readMembers(registry)
	if err != nil {
		return networkinstance.Ref{}, false
	}
	holder, member := holders[device]
	if enslaved := link.MasterIndex != 0; enslaved != member {
		return networkinstance.Ref{}, false
	}
	if !member && encapsulated {
		return networkinstance.Ref{}, false
	}
	for _, vlan := range d.vlansOver(device) {
		if holders[vlan] != holder {
			return networkinstance.Ref{}, false
		}
	}
	return namedOrUnplaced(registry, holder)
}

// namedOrUnplaced answers the instance called name, or the default one for "". An unknown
// name is a VRF device that somebody else made, so no instance is certain.
func namedOrUnplaced(registry *networkinstance.Registry, name string) (instance networkinstance.Ref, placed bool) {
	instance, err := registry.Ref(name)
	if err != nil {
		return networkinstance.Ref{}, false
	}
	return instance, true
}

// readMembers answers the named instance of each device that is in one, and whether one of
// the members gets its packets inside those of another device. A member whose selector
// finds no device is left out.
func readMembers(registry *networkinstance.Registry) (holders map[string]string, encapsulated bool, err error) {
	holders = make(map[string]string)
	for _, instance := range registry.Named() {
		for _, name := range instance.Interfaces {
			if iface.IsEncapsulated(name) {
				encapsulated = true
			}
			device, err := iface.ResolveDevice(name)
			if errors.Is(err, iface.ErrInterfaceNotFound) {
				continue
			}
			if err != nil {
				return nil, false, err
			}
			holders[device] = instance.Name
		}
	}
	return holders, encapsulated, nil
}

// vlansOver answers the VLAN devices over device, which have its name, a dot and the VLAN
// id, from the newest sample of the rate feed.
func (d *detector) vlansOver(device string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var vlans []string
	for i := range d.lastRates {
		if name := d.lastRates[i].Name; strings.HasPrefix(name, device+".") {
			vlans = append(vlans, name)
		}
	}
	return vlans
}
