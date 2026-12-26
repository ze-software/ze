// Design: docs/architecture/config/apply-ordering.md -- a device that an undo makes again is whole
// Related: freed_names.go -- freeNames, whose undo makes the device of a taken name again
// Related: config_apply.go -- the prune step, whose undo makes a deleted interface again
// Related: instance_operation.go -- removeWhole, the undo of the remove-interface operation
// Related: cross_connect_apply.go -- applyCrossConnects, whose undo makes a deleted pair again
// Related: instance_undo.go -- remakeInterface, which makes the bare device in its instance

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// wholeDevices makes devices of cfg again after a deletion, each with what it had when infos was
// read: its ports, its bridge or bond, its VLANs, MTU, MAC address, STP, sysctl values, addresses
// and admin state. The mirrors come from cfg (mirrors).
type wholeDevices struct {
	cfg     *ifaceConfig
	devices map[string]string
	b       Backend
	was     heldInterfaces
	links   linkTable
	addrs   map[string][]string
}

// wholeDevicesOf answers what makes the devices of cfg again. infos MUST be a listing from right
// before the first deletion, and devices the answer of bindDevices for cfg.
func wholeDevicesOf(cfg *ifaceConfig, devices map[string]string, infos []InterfaceInfo, b Backend) *wholeDevices {
	return &wholeDevices{
		cfg: cfg, devices: devices, b: b,
		was: heldIn(infos), links: newLinkTable(infos), addrs: currentAddrLists(infos),
	}
}

// remake makes the interface name again, with the VLANs over it. made is false when its network
// instance is not back, so that it could only run in the default one. A device that is there
// already gets what it lacks, including its host-side LCP pair before addresses are restored.
func (w *wholeDevices) remake(name string) (made bool, err error) {
	if made, err = w.makeAgain(name); !made {
		return false, err
	}
	peer := w.was[name].peer
	var errs []error
	hostErr := remakeHostSide(w.cfg, w.devices, name, w.b)
	giveErr := w.giveBack(name)
	errs = append(errs, hostErr, giveErr)
	if peer != "" {
		peerHostErr := remakeHostSide(w.cfg, w.devices, peer, w.b)
		peerGiveErr := w.giveBack(peer)
		errs = append(errs, peerHostErr, peerGiveErr)
	}
	devices, parents := []string{name, peer}, w.cfg.vlanParents(w.devices)
	for _, vlan := range slices.Sorted(maps.Keys(parents)) {
		if parents[vlan] != name && (peer == "" || parents[vlan] != peer) {
			continue
		}
		if !w.was.has(vlan) {
			continue
		}
		devices = append(devices, vlan)
		errs = append(errs, w.raiseFor(vlan, parents[vlan]))
		there, err := w.makeAgain(vlan)
		errs = append(errs, err)
		if there {
			vlanHostErr := remakeHostSide(w.cfg, w.devices, vlan, w.b)
			vlanGiveErr := w.giveBack(vlan)
			errs = append(errs, vlanHostErr, vlanGiveErr)
		}
	}
	for _, device := range devices {
		errs = append(errs, w.lower(device))
	}
	errs = append(errs, finishRemadeHostSides(w.cfg, w.b))
	return true, errors.Join(errs...)
}

// raiseFor sets up parent, which was down, while vlan is made over it: the kernel sets up no VLAN
// over a parent that is down. lower sets it down again.
func (w *wholeDevices) raiseFor(vlan, parent string) error {
	if w.was[parent].admin != AdminStateDown {
		return nil
	}
	there, err := interfaceExists(w.b, vlan)
	if err != nil {
		return err
	}
	if there {
		return nil
	}
	home, err := w.inPlace(parent)
	if err != nil {
		return err
	}
	if !home {
		return nil
	}
	return setAdmin(w.b, parent, AdminStateUp, w.b.SetAdminUp)
}

// lower sets device down when it was down. A device that is in another instance than before stays
// as it is.
func (w *wholeDevices) lower(device string) error {
	if w.was[device].admin != AdminStateDown {
		return nil
	}
	home, err := w.inPlace(device)
	if err != nil {
		return err
	}
	if !home {
		return nil
	}
	return setAdmin(w.b, device, AdminStateDown, w.b.SetAdminDown)
}

// inPlace reports whether device is there now, in the instance where it was.
func (w *wholeDevices) inPlace(device string) (bool, error) {
	infos, err := w.b.ListInterfaces()
	if err != nil {
		return false, err
	}
	return w.was.inPlace(heldIn(infos), device), nil
}

// makeAgain makes the bare device name, unless it is there. made reports that it is there now.
func (w *wholeDevices) makeAgain(name string) (made bool, err error) {
	before, known := w.links.byName[name]
	if !known {
		return false, fmt.Errorf("interface %s is not made again: nobody read it before it was deleted", name)
	}
	now, err := w.b.GetLink(name)
	if err == nil {
		if now.Type != before.Type {
			return false, fmt.Errorf("interface %s is not made again: a %s has its name, and it was a %s", name, now.Type, before.Type)
		}
		return true, nil
	}
	if !errors.Is(err, ErrInterfaceNotFound) {
		return false, err
	}
	if err := remakeInterface(w.cfg, w.devices, name, w.b); err != nil {
		return false, err
	}
	return interfaceExists(w.b, name)
}

// giveBack gives device what it had. The MTU and the MAC address come before the ports, because a
// bond hands both to its ports. A device that is in another instance than before gets no address
// and is not set up: it would run with the routes of that instance. One that was down is set down
// by lower, after its VLANs are made.
func (w *wholeDevices) giveBack(device string) error {
	before, known := w.links.byName[device]
	// refuse-by-default: guards giveMTU -- it came after the listing, so nothing was read that it could lack
	if !known {
		return nil
	}
	was := w.was[device]
	errs := []error{w.giveMTU(before)}
	if was.mac != "" && w.was[was.master].kind != TypeBond && w.ownsMAC(before) {
		link := heldLink{b: w.b}
		errs = append(errs, link.setMAC(device, was.mac))
	}
	if was.stp != BridgeSTPUnreported {
		errs = append(errs, w.b.BridgeSetSTP(device, was.stp == BridgeSTPOn))
	}
	errs = append(errs, w.givePorts(device), w.giveHolder(device))
	if before.Type != linkTypeVLAN { // recreateManagedVLAN does it for a VLAN.
		applyDeviceSysctls(device, unitsByDevice(w.cfg, w.devices)[device], nil)
	}
	home, err := w.inPlace(device)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if !home {
		return errors.Join(errs...)
	}
	for _, cidr := range w.addrs[device] {
		if was.learned[cidr] {
			continue // A lease, a router or the kernel gives it.
		}
		errs = append(errs, unlessUndone(w.b.AddAddress(device, cidr),
			func() (bool, error) { return deviceHolds(w.b, device, cidr) }))
	}
	if was.admin == AdminStateUp {
		errs = append(errs, setAdmin(w.b, device, AdminStateUp, w.b.SetAdminUp))
	}
	return errors.Join(errs...)
}

// giveMTU sets the MTU that the device had. The record of the MTU from before Ze changed it names
// the device by its index (mtu_restore.go), so it follows to the new one.
func (w *wholeDevices) giveMTU(before *InterfaceInfo) error {
	if before.MTU <= 0 {
		return nil
	}
	now, err := w.b.GetLink(before.Name)
	if err != nil {
		return err
	}
	if now.MTU == before.MTU {
		return nil
	}
	keepOriginalMTU(before.Name, now.Index)
	return restoreMTUs(w.b, []heldMTU{{name: before.Name, mtu: before.MTU}})
}

// ownsMAC reports whether Ze can write the MAC address of the device. The kernel gives a tunnel,
// an XFRM interface and a WireGuard one theirs, and takes a write only where the config has one.
func (w *wholeDevices) ownsMAC(before *InterfaceInfo) bool {
	switch before.Type {
	case TypeDummy, TypeVeth, TypeBridge, TypeBond, linkTypeVLAN:
		return true
	default:
		return w.cfg.macDevices(w.devices)[before.Name]
	}
}

// givePorts puts the ports back in holder that it had, each up or down as it was. A port that is
// not there goes back with giveHolder, once it is made again.
func (w *wholeDevices) givePorts(holder string) error {
	ports := w.cfg.portDevices(w.devices)
	var errs []error
	for _, port := range slices.Sorted(maps.Keys(ports)) {
		if ports[port] != holder {
			continue
		}
		if w.was[port].master != holder {
			continue
		}
		there, err := interfaceExists(w.b, port)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if there {
			errs = append(errs, w.enslave(holder, port))
		}
	}
	return errors.Join(errs...)
}

// giveHolder puts device back in the bridge or the bond that it was a port of. A holder that is
// not there takes its ports back itself, once it is made again.
func (w *wholeDevices) giveHolder(device string) error {
	holder := w.cfg.portDevices(w.devices)[device]
	if holder == "" {
		return nil
	}
	if w.was[device].master != holder {
		return nil
	}
	there, err := interfaceExists(w.b, holder)
	if err != nil {
		return err
	}
	if !there {
		return nil
	}
	return w.enslave(holder, device)
}

func (w *wholeDevices) enslave(holder, port string) error {
	if !portInBridge(w.b, holder, port) {
		if err := w.cfg.enslave(holder, port, w.b); err != nil {
			return err
		}
	}
	if w.was[port].admin == AdminStateUp {
		return setAdmin(w.b, port, AdminStateUp, w.b.SetAdminUp)
	}
	return nil
}

// mirrors gives every interface of cfg its mirrors. A mirror goes with its interface, and with
// the one it copies to. It MUST run once every deleted device is back.
func (w *wholeDevices) mirrors() error {
	if len(indexMirrorSpecs(w.cfg, w.devices)) == 0 {
		return nil
	}
	return errors.Join(reconcileMirrors(w.cfg, nil, w.b, w.devices, nil, sdk.NewJournal())...)
}
