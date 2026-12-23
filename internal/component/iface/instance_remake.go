// Design: docs/architecture/iface/management.md -- what a device keeps when it moves, and how an undo makes one again
// Related: instance_moves.go -- planMoves, which says what moves and what is deleted
// Related: remade_device.go -- wholeDevices, which makes an interface of the previous config again

package iface

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// readAddresses fills what clearAddresses compares. devices is the answer of bindDevices for
// cfg.
func (p *instancePlacer) readAddresses(cfg *ifaceConfig, devices map[string]string) {
	p.ports = cfg.portDevices(devices)
	layout := cfg.instanceLayout(devices)
	p.places = layout.places
	p.desired, _, _ = cfg.desiredState(devices)
	for port := range bondMemberDevices(cfg, newInterfaceTargets(cfg, devices)) {
		delete(p.desired, port) // The apply gives a port of a bond no address.
	}
	leased, read := leasedAddressSet(), time.Now()
	p.leases = make(map[string]map[string]heldLease, len(p.state.infos))
	for i := range p.state.infos {
		info := &p.state.infos[i]
		p.leases[info.Name] = systemLeases(info, leased[info.Name], read)
	}
	p.sessions = map[string]bool{}
	for i := range cfg.PPPoEClient {
		p.sessions[cfg.PPPoEClient[i].Name] = true
	}
	if p.previous != nil {
		p.previousDesired, _, _ = p.previous.desiredState(p.previousDevices)
		for i := range p.previous.PPPoEClient {
			p.sessions[p.previous.PPPoEClient[i].Name] = true
		}
	}
	for name := range endedSessions() {
		if _, known := p.sessions[name]; known {
			p.sessions[name] = false
		}
	}
}

// clearAddresses takes the addresses that the config does not give a device from each one
// that moves, before the first is set down: they are those of the place it leaves. A commit
// has removed them in operations of their own. A start has not, nor has the apply for a card
// that came later.
func (p *instancePlacer) clearAddresses() error {
	for _, device := range p.moves.moving {
		stale := p.staleAddresses(device)
		if len(stale) == 0 {
			continue
		}
		if _, ended := p.sessions[device]; !ended { // Nobody takes the address of an ended session away again.
			if err := p.beforeWrite(func() error { return p.giveBack(device, stale) }); err != nil {
				return err
			}
		}
		for _, cidr := range stale {
			if err := unlessUndone(p.unlessAbsent(device, p.removeHeld(device, cidr)), func() (bool, error) {
				held, err := deviceHolds(p.backend, device, cidr)
				return !held, err
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// removeHeld takes cidr from device. The kernel finds an address that has a peer, which is what a
// PPPoE session has, only by both.
func (p *instancePlacer) removeHeld(device, cidr string) error {
	info := p.state.links[device]
	for at, held := range currentAddrLists([]InterfaceInfo{*info})[device] {
		if held != cidr {
			continue
		}
		words := strings.Fields(info.Addresses[at].Settings)
		if len(words) > 1 && words[0] == "peer" {
			return p.backend.RemoveAddressP2P(device, cidr, words[1])
		}
	}
	return p.backend.RemoveAddress(device, cidr)
}

// staleAddresses answers the addresses that device MUST NOT take with it. The kernel makes
// the IPv6 link-local address new in each place. A lease stays when only the table of the
// instance changes, and the session of a PPPoE client looks after its own addresses. One that
// ended and whose cleanup is pending does not (endedSessions), so its addresses go.
func (p *instancePlacer) staleAddresses(device string) []string {
	if p.sessions[device] {
		return nil
	}
	var leased map[string]bool
	if home := p.moves.homes[device].Name; home != "" && home == p.places[device].Instance {
		leased = leasedAddressSet()[device]
	}
	return slices.DeleteFunc(p.heldAddresses(device), func(cidr string) bool {
		return leased[cidr] || slices.Contains(p.desired[device], cidr)
	})
}

// heldAddresses answers the addresses that device had when the state was read, without the
// IPv6 link-local ones that the kernel made. The caller MUST name a device of the state.
func (p *instancePlacer) heldAddresses(device string) []string {
	read := []InterfaceInfo{*p.state.links[device]}
	return slices.DeleteFunc(currentAddrLists(read)[device], func(cidr string) bool {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return false
		}
		ofKernel := prefix.Addr().Is6() && prefix.Addr().IsLinkLocalUnicast()
		return ofKernel && !slices.Contains(p.previousDesired[device], cidr)
	})
}

// giveBack is the undo that adds addresses to device. The journal goes on after an undo that
// failed, so it looks whether device is back where they belong.
func (p *instancePlacer) giveBack(device string, addresses []string) error {
	if len(addresses) == 0 {
		return nil
	}
	back, err := p.isHome(device)
	if err != nil {
		return err
	}
	if !back {
		return refuseAddresses(device, addresses[0], p.moves.homes[device].Name)
	}
	var errs []error
	for _, cidr := range addresses {
		add := func() error { return p.backend.AddAddress(device, cidr) }
		if lease, leased := p.leases[device][cidr]; leased { // Without its end it would stay for good.
			add = func() error { return lease.giveBack(p.backend, device, cidr) }
		}
		errs = append(errs, unlessUndone(p.unlessAbsent(device, add()),
			func() (bool, error) { return deviceHolds(p.backend, device, cidr) }))
	}
	return errors.Join(errs...)
}

func refuseAddresses(device, address, home string) error {
	var problem, fix textbuf.Buffer
	problem.Str("interface ").Str(device).Str(" has lost the address ").Str(address).Str(": it is not back in ")
	fix.Str("ip link set dev ").Str(device)
	if home == "" {
		problem.Str("the default network instance")
		fix.Str(" nomaster")
	} else {
		problem.Str("network instance ").Str(home)
		fix.Str(" master ").Str(home)
	}
	fix.Str(" && ip address add ").Str(address).Str(" dev ").Str(device)
	return opererr.New(problem.String(), "the address would be one of another network instance", fix.String())
}

// remakeDeleted is the undo that makes again what the apply deleted. An interface whose
// deletion was undone already is there.
func (p *instancePlacer) remakeDeleted() error {
	gone := map[string]bool{}
	var errs []error
	for _, name := range p.moves.remade {
		there, err := interfaceExists(p.backend, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if _, was := p.state.links[name]; was && !there {
			gone[name] = true
		}
	}
	for _, name := range p.moves.remade {
		if !gone[name] {
			continue
		}
		errs = append(errs, p.remake(name, func() error {
			_, err := p.whole.remake(name) // The undo of an instance that is not back says so.
			return err
		}))
	}
	errs = append(errs, p.giveLeases(gone))
	for _, device := range p.moves.rebuilt {
		errs = append(errs, p.remake(device, func() error { return p.rebuildAsItWas(device) }))
	}
	return errors.Join(errs...)
}

// remake calls create for the interface name when it is gone. The devices that it is over are up
// meanwhile.
func (p *instancePlacer) remake(name string, create func() error) error {
	exists, err := interfaceExists(p.backend, name)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if err := p.openParents(name); err != nil {
		return errors.Join(err, p.closeParents(name))
	}
	return errors.Join(create(), p.closeParents(name))
}

// giveLeases gives each device that was in an instance, and that was made again with an
// interface of remade, the addresses that wholeDevices leaves out: a lease keeps its end.
func (p *instancePlacer) giveLeases(remade map[string]bool) error {
	var errs []error
	for device := range p.moves.homes {
		if !remade[p.made[device]] {
			continue
		}
		if _, read := p.state.links[device]; !read {
			continue
		}
		learned := slices.DeleteFunc(p.heldAddresses(device), func(cidr string) bool {
			return !p.whole.was[device].learned[cidr]
		})
		errs = append(errs, p.giveBack(device, learned))
	}
	return errors.Join(errs...)
}

// rebuildAsItWas makes a VLAN of rebuilt again, with its state and its addresses.
func (p *instancePlacer) rebuildAsItWas(device string) error {
	if err := p.rebuildVLAN(device); err != nil {
		return err
	}
	down, err := isDown(p.backend, device)
	errs := []error{err}
	if down && p.state.isUp(device) {
		errs = append(errs, p.backend.SetAdminUp(device))
	}
	if !down && !p.state.isUp(device) {
		errs = append(errs, setAdmin(p.backend, device, AdminStateDown, p.backend.SetAdminDown))
	}
	return errors.Join(append(errs, p.giveBack(device, p.heldAddresses(device)))...)
}

// openParents sets up the devices that the VLAN name is over: the kernel sets up no VLAN over
// one that is down. closeParents sets down again those that were down before.
func (p *instancePlacer) openParents(name string) error {
	for _, parent := range slices.Backward(p.state.parents(name)) {
		down, err := isDown(p.backend, parent)
		if err != nil {
			return err
		}
		if !down {
			continue
		}
		if err := p.raiseAtHome(parent); err != nil {
			return err
		}
	}
	return nil
}

func (p *instancePlacer) closeParents(name string) error {
	var errs []error
	for _, parent := range p.state.parents(name) {
		if !p.state.isUp(parent) {
			errs = append(errs, setAdmin(p.backend, parent, AdminStateDown, p.backend.SetAdminDown))
		}
	}
	return errors.Join(errs...)
}

// rebuildVLAN makes a VLAN again that no config describes, in the instance it was in.
func (p *instancePlacer) rebuildVLAN(device string) error {
	link, home := p.state.links[device], p.moves.homes[device]
	_, found, err := p.findDevice(home)
	if err != nil {
		return err
	}
	if !found {
		var problem, fix textbuf.Buffer
		problem.Str("interface ").Str(device).Str(" is gone: network instance ").Str(home.Name).Str(" is not back")
		fix.Str("ip -details link show dev ").Str(home.Name)
		return opererr.New(problem.String(), "without its instance the interface would run in the default one", fix.String())
	}
	creator := p.kernel.CreatorIn(func(string) string { return home.Name })
	if err := creator.CreateVLAN(VLANSpec{
		Parent: p.state.parents(device)[0], VLANID: link.VlanID,
		IngressQoSMap: link.IngressQoSMap, EgressQoSMap: link.EgressQoSMap,
	}); err != nil {
		return err
	}
	return restoreMTUs(p.backend, []heldMTU{{name: device, mtu: link.MTU}})
}
