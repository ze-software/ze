// Design: docs/architecture/iface/management.md -- the kernel is brought to the network instances of a config
// Related: instance_place.go -- instancePlacer, whose steps these are
// Related: instance_remake.go -- the addresses of the devices that move, and the undo that makes a device again

package iface

import (
	"cmp"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxParents ends the walk over the parents of a VLAN. The parent of a VLAN can be in
// another network namespace, and its index then names some other device here, so the walk
// could go in a circle.
const maxParents = 8

// instanceMoves says which devices change their instance, and what else has to happen for
// it. The kernel takes a running device down and up when its master changes, after the
// change, and sets up each VLAN over a device that goes up.
type instanceMoves struct {
	// between holds the devices that go from one instance to another or to a bridge or a
	// bond, and those of retired. One MUST NOT be up before it is there.
	between map[string]bool
	// retired holds the devices that leave an instance and that the config does not have. One
	// stays down: its place was that instance, and it has no other.
	retired map[string]bool
	// dropped are the VLANs that would be retired and that Ze can make again. The kernel sets
	// up a VLAN each time its parent goes up, so one cannot stay down: it is deleted here.
	// rebuilt are those of them that the previous config does not have in an instance. At a
	// start it has none. The undo makes one from what the kernel said of it.
	dropped, rebuilt []string
	// loosened are the VLANs of retired that follow their parent. Ze did not make them, so it
	// deletes none, and makes each one loose: the kernel then leaves it down.
	loosened []string
	// remade are the interfaces of the previous config that this apply deletes, here or later,
	// and that were in an instance. A VLAN comes last, because its parent can be one of them.
	remade []string
	// over holds, for each parent, the VLANs of between that are over it.
	over map[string][]string
	// homes holds the VRF device that each device was in.
	homes map[string]InstanceDevice

	// lowered are the devices to set down before the first one leaves: those of between that
	// are up, and each running parent that changes its instance with one of between over it.
	// A VLAN comes before its parent.
	lowered []string
	// waits holds the devices of lowered that raiseMembers leaves down for the config apply:
	// a port, which is in no bridge or bond yet, a parent that would set one up, and each
	// VLAN over such a parent.
	waits map[string]bool
	// moving are the devices that change their instance, those of dropped not included.
	moving []string
	// held are the devices of lowered and of between: an undo has them all down before it
	// changes the master of one. A VLAN comes before its parent.
	held []string
	// leaving are the devices that leave an instance, whichever they go to.
	leaving []string
	// quiet are the VLANs that are down, and that the kernel sets up with a parent that goes
	// down and up in this run. A parent comes before its VLANs.
	quiet []string
}

// parents answers the devices a VLAN is over, the nearest first, and none for any other
// device.
func (s *instanceState) parents(device string) []string {
	var parents []string
	for len(parents) < maxParents {
		link, found := s.links[device]
		if !found {
			break
		}
		if link.Type != linkTypeVLAN {
			break
		}
		parent, here := s.linkAt[link.ParentIndex]
		if !here {
			break
		}
		device = parent.Name
		parents = append(parents, device)
	}
	return parents
}

// planMoves compares the master of each device with the instance it belongs to. It writes
// nothing.
func (p *instancePlacer) planMoves() {
	members := make(map[string]*instanceMember, len(p.members))
	for i := range p.members {
		members[p.members[i].Device] = &p.members[i]
	}
	p.moves = instanceMoves{
		between: map[string]bool{}, retired: map[string]bool{}, over: map[string][]string{}, homes: map[string]InstanceDevice{},
		waits: map[string]bool{},
	}
	changed := map[string]bool{}
	depth := make(map[string]int, len(p.state.links))
	devices := make([]string, 0, len(p.state.links))
	for device, link := range p.state.links {
		devices = append(devices, device)
		depth[device] = len(p.state.parents(device))
		member, isMember := members[device]
		deleted := p.made[device] != "" && !p.kept[device]
		if deleted && p.placed[device] {
			p.moves.remade = append(p.moves.remade, p.made[device])
		}
		if holder, inVRF := p.state.deviceAt[link.MasterIndex]; inVRF {
			if !p.leaves(device, member, &holder) {
				continue
			}
			p.moves.homes[device] = holder
			if !isMember && !p.kept[device] && p.drops(link, &holder) {
				p.moves.dropped = append(p.moves.dropped, device)
				if !deleted || !p.placed[device] {
					p.moves.rebuilt = append(p.moves.rebuilt, device)
				}
				continue
			}
			p.moves.retired[device] = !isMember && !p.kept[device]
			if p.moves.retired[device] && link.Type == linkTypeVLAN && !link.LooseBinding {
				p.moves.loosened = append(p.moves.loosened, device)
			}
			p.moves.between[device] = isMember || p.moves.retired[device] || p.ports[device] != ""
			changed[device] = true
			continue
		}
		if !isMember {
			continue
		}
		if link.MasterIndex != 0 {
			continue // A port of a bridge or a bond.
		}
		// It joins from the default instance. When Ze had it in an instance, another program
		// took it out, or it is a new device in the place of the old one.
		p.moves.between[device] = p.placed[device]
		changed[device] = true
	}
	slices.Sort(p.moves.dropped)
	slices.Sort(p.moves.loosened)
	parentFirst := func(a, b string) int {
		return cmp.Or(cmp.Compare(depth[a], depth[b]), cmp.Compare(a, b))
	}
	slices.SortFunc(p.moves.remade, parentFirst)
	slices.SortFunc(p.moves.rebuilt, parentFirst)
	p.moves.remade = slices.Compact(p.moves.remade) // A veth with both ends in an instance.
	// A VLAN before its parent, and then from the last name to the first.
	slices.SortFunc(devices, func(a, b string) int {
		return cmp.Or(cmp.Compare(depth[b], depth[a]), cmp.Compare(b, a))
	})
	for _, device := range devices {
		if !p.moves.between[device] {
			continue
		}
		for _, parent := range p.state.parents(device) {
			p.moves.over[parent] = append(p.moves.over[parent], device)
		}
	}
	for _, device := range devices {
		if changed[device] {
			p.moves.moving = append(p.moves.moving, device)
			if _, inInstance := p.moves.homes[device]; inInstance {
				p.moves.leaving = append(p.moves.leaving, device)
			}
		}
		lower := changed[device] && p.state.isUp(device) && (p.moves.between[device] || len(p.moves.over[device]) > 0)
		if lower {
			p.moves.lowered = append(p.moves.lowered, device)
		}
		if lower || p.moves.between[device] {
			p.moves.held = append(p.moves.held, device)
		}
	}
	for _, device := range slices.Backward(devices) {
		if p.wakes(device, changed) {
			p.moves.quiet = append(p.moves.quiet, device)
		}
	}
	for _, device := range slices.Backward(p.moves.lowered) { // A parent before its VLANs.
		p.moves.waits[device] = p.ports[device] != "" ||
			slices.ContainsFunc(p.moves.over[device], func(vlan string) bool { return p.ports[vlan] != "" }) ||
			slices.ContainsFunc(p.state.parents(device), func(parent string) bool { return p.moves.waits[parent] })
	}
}

// drops reports whether a device that leaves holder, and that the config does not have, is a
// VLAN to delete. The one that somebody else made with a name of his own is none, because
// Ze could not make it again, nor is one in a VRF device that Ze takes over in this run.
func (p *instancePlacer) drops(link *InterfaceInfo, holder *InstanceDevice) bool {
	if link.Type != linkTypeVLAN {
		return false
	}
	parents := p.state.parents(link.Name)
	if len(parents) == 0 {
		return false // Its parent is in another network namespace.
	}
	if p.made[link.Name] != "" {
		return true
	}
	return isInstanceOfZe(holder) && link.Name == unitOSName(parents[0], &unitEntry{VLANID: link.VlanID})
}

// leaves reports whether a device in the VRF device holder has to leave it. member is nil
// for one that belongs in no instance.
func (p *instancePlacer) leaves(device string, member *instanceMember, holder *InstanceDevice) bool {
	if member == nil {
		if p.spared.sparesInstance(holder.Name) && p.spared.sparesPort(device, holder.Name) {
			return false // It was there before the commit that took the VRF device over.
		}
		stays := !p.fresh[holder.Name] && !slices.ContainsFunc(p.gone, func(gone InstanceDevice) bool { return gone.Name == holder.Name })
		if stays && p.spared.sparesPort(device, holder.Name) {
			return false // Somebody put it there before the commit that is undone.
		}
		// A VRF device that Ze did not make keeps its interfaces.
		return isInstanceOfZe(holder) || p.adopted[holder.Name]
	}
	return member.Instance != holder.Name || p.fresh[holder.Name]
}

// wakes reports whether device is down over a parent that is up, and the kernel sets it up
// in this run. One over a parent that is down goes down with that one.
func (p *instancePlacer) wakes(device string, changed map[string]bool) bool {
	parents := p.state.parents(device)
	if p.state.isUp(device) {
		return false
	}
	for _, parent := range parents {
		if !p.state.isUp(parent) {
			return false
		}
		if changed[parent] {
			return true
		}
	}
	return false
}

// releaseMembers takes each interface out of an instance that is not its own, or whose
// device goes. Every device that has to be down is down before the first one leaves, and
// the undo has every one back before it sets the first one up.
func (p *instancePlacer) releaseMembers() error {
	if len(p.moves.remade)+len(p.moves.rebuilt) > 0 {
		p.whole = wholeDevicesOf(p.previous, p.previousDevices, p.state.infos, p.backend)
		// The first undo that is recorded, so it runs when each instance and parent is back.
		if err := p.beforeWrite(p.remakeDeleted); err != nil {
			return err
		}
	}
	if len(p.moves.quiet) > 0 {
		// Recorded before every other undo of a member, so it runs after them.
		if err := p.beforeWrite(p.quietVLANs); err != nil {
			return err
		}
	}
	if err := p.clearAddresses(); err != nil {
		return err
	}
	for _, device := range p.moves.dropped {
		if err := p.unlessAbsent(device, p.backend.DeleteInterface(device)); err != nil {
			return err
		}
	}
	for _, device := range p.moves.loosened { // Before a parent can go up.
		if err := p.step(
			func() error { return p.unlessAbsent(device, p.kernel.SetVLANLoose(device, true)) },
			func() error { return p.tightenAtHome(device) },
		); err != nil {
			return err
		}
	}
	for _, device := range p.moves.lowered {
		if err := p.step(
			func() error { return p.unlessAbsent(device, p.backend.SetAdminDown(device)) },
			func() error { return p.raiseAtHome(device) },
		); err != nil {
			return err
		}
	}
	for _, device := range p.moves.leaving {
		if err := p.step(
			func() error { return p.unlessAbsent(device, p.kernel.LeaveInstance(device)) },
			func() error {
				if err := p.lowerBefore(device); err != nil {
					return err
				}
				return p.unlessAbsent(device, p.kernel.JoinInstance(device, p.moves.homes[device].Name))
			},
		); err != nil {
			return err
		}
		p.released[device] = true
	}
	return nil
}

// raiseMembers sets the lowered devices up again, a parent before its VLANs, and then the
// VLANs down that were down before. A retired device stays down, and one of waits does until
// the config apply sets it up.
func (p *instancePlacer) raiseMembers() error {
	if len(p.moves.held) > 0 {
		if err := p.beforeWrite(p.lowerAgain); err != nil {
			return err
		}
	}
	for _, device := range slices.Backward(p.moves.lowered) {
		if p.moves.retired[device] {
			continue
		}
		if p.moves.waits[device] {
			continue
		}
		if err := p.unlessAbsent(device, p.backend.SetAdminUp(device)); err != nil {
			return err
		}
	}
	return p.quietVLANs()
}

// lowerAgain sets each held device down that is up. A VLAN that was down before can be up
// here, because its parent went up.
func (p *instancePlacer) lowerAgain() error {
	var errs []error
	for _, device := range p.moves.held {
		link, err := p.backend.GetLink(device)
		if err == nil && link.AdminState == AdminStateDown {
			continue
		}
		errs = append(errs, p.unlessAbsent(device, p.backend.SetAdminDown(device)))
	}
	return errors.Join(errs...)
}

// lowerBefore is what an undo does before it changes the master of device. The journal goes
// on after an undo that failed, so a device can still be up here: the kernel would set up
// the VLANs over it, one between two instances included.
func (p *instancePlacer) lowerBefore(device string) error {
	if !slices.Contains(p.moves.held, device) {
		return nil
	}
	return p.lowerAgain()
}

// raiseAtHome is the undo that sets device up, once it and each VLAN over it that moved are
// back where they were. The kernel sets those VLANs up with it.
func (p *instancePlacer) raiseAtHome(device string) error {
	for _, moved := range append([]string{device}, p.moves.over[device]...) {
		back, err := p.isHome(moved)
		if err != nil {
			return err
		}
		if !back {
			return refuseRaise(device, moved, p.moves.homes[moved].Name)
		}
	}
	return p.unlessAbsent(device, p.backend.SetAdminUp(device))
}

// tightenAtHome is the undo that makes a loosened VLAN follow its parent again, once it is back
// in its instance. One that is not back stays loose and down: the kernel would set it up with
// its parent, wherever it is.
func (p *instancePlacer) tightenAtHome(vlan string) error {
	back, err := p.isHome(vlan)
	if err != nil {
		return err
	}
	if !back {
		home, raise := p.moves.homes[vlan].Name, ""
		if p.state.isUp(vlan) {
			raise = " && ip link set dev " + vlan + " up"
		}
		return opererr.New(
			"interface "+vlan+" stays down: it is not back in network instance "+home,
			"it follows its parent up, and would run with the routes of another network instance",
			"ip link set dev "+vlan+" master "+home+" && ip link set dev "+vlan+" type vlan loose_binding off"+raise)
	}
	return p.unlessAbsent(vlan, p.kernel.SetVLANLoose(vlan, false))
}

// isHome reports whether device is in the instance it was in before the run, on a device
// with the same table that is as ready as it was. The index of that device is another one
// when it was made again. A device that is gone counts as back.
func (p *instancePlacer) isHome(device string) (bool, error) {
	link, err := p.backend.GetLink(device)
	if errors.Is(err, ErrInterfaceNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	home, wasInInstance := p.moves.homes[device]
	if link.MasterIndex == 0 {
		return !wasInInstance, nil
	}
	now, found, err := p.findDevice(home)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	if now.Index != link.MasterIndex {
		return false, nil
	}
	if !p.state.isUp(home.Name) {
		return true, nil
	}
	holder, err := p.backend.GetLink(home.Name)
	if err != nil {
		return false, err
	}
	return holder.AdminState == AdminStateUp, nil
}

// findDevice looks for the VRF device with the name and the table of wanted.
func (p *instancePlacer) findDevice(wanted InstanceDevice) (InstanceDevice, bool, error) {
	devices, err := p.kernel.ListInstanceDevices()
	if err != nil {
		return InstanceDevice{}, false, err
	}
	for _, device := range devices {
		if device.Name == wanted.Name && device.Table == wanted.Table {
			return device, true, nil
		}
	}
	return InstanceDevice{}, false, nil
}

func refuseRaise(device, moved, home string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("interface ").Str(device).Str(" stays down: ").Str(moved).Str(" is not back in ")
	fix.Str("ip link set dev ").Str(moved)
	if home == "" {
		problem.Str("the default network instance")
		fix.Str(" nomaster")
	} else {
		problem.Str("network instance ").Str(home)
		fix.Str(" master ").Str(home)
	}
	fix.Str(" && ip link set dev ").Str(device).Str(" up")
	why.Str(moved).Str(" would run with the routes of another network instance")
	return opererr.New(problem.String(), why.String(), fix.String())
}

// requireEmpty is what an undo asks before it takes away a part of the device of an
// instance made in this run. It refuses while a held device is in it and can run.
func (p *instancePlacer) requireEmpty(instance string) error {
	holder, err := p.backend.GetLink(instance)
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, device := range p.moves.held {
		link, err := p.backend.GetLink(device)
		if errors.Is(err, ErrInterfaceNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if link.MasterIndex != holder.Index {
			continue
		}
		running, err := p.runningOf(device)
		if err != nil {
			return err
		}
		if running == "" {
			continue
		}
		var problem, why, fix textbuf.Buffer
		problem.Str("network instance ").Str(instance).Str(": its device stays, because interface ").Str(device).
			Str(" is still in it and ").Str(running).Str(" is up")
		why.Str("without the device ").Str(device).Str(" would run in the default network instance")
		fix.Str("ip link set dev ").Str(running).Str(" down")
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	return nil
}

// runningOf answers what makes device run: itself, or a lowered parent that is still up
// and sets it up. It answers "" when each of them is down.
func (p *instancePlacer) runningOf(device string) (string, error) {
	candidates := []string{device}
	for _, parent := range p.state.parents(device) {
		if slices.Contains(p.moves.lowered, parent) {
			candidates = append(candidates, parent)
		}
	}
	for _, candidate := range candidates {
		link, err := p.backend.GetLink(candidate)
		if errors.Is(err, ErrInterfaceNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		if link.AdminState == AdminStateUp {
			return candidate, nil
		}
	}
	return "", nil
}

// quietVLANs sets the VLANs down again that were down before the kernel set them up with
// their parent. It is its own undo.
func (p *instancePlacer) quietVLANs() error {
	errs := make([]error, 0, len(p.moves.quiet))
	for _, device := range p.moves.quiet {
		errs = append(errs, p.quietVLAN(device))
	}
	return errors.Join(errs...)
}

func (p *instancePlacer) quietVLAN(device string) error {
	link, err := p.backend.GetLink(device)
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if link.AdminState != AdminStateUp {
		if link.LooseBinding {
			return nil // The kernel leaves it down.
		}
		parent, err := p.backend.GetLink(p.state.parents(device)[0])
		if errors.Is(err, ErrInterfaceNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if parent.AdminState != AdminStateUp {
			return nil
		}
		// Since Linux 7.3 the VLAN goes up in a work item that can still wait here. Only a
		// change of the VLAN cancels it, and to set down one that is down is no change.
		if err := p.unlessAbsent(device, p.backend.SetAdminUp(device)); err != nil {
			return err
		}
	}
	return p.unlessAbsent(device, p.backend.SetAdminDown(device))
}
