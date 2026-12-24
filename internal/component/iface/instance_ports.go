// Design: docs/architecture/iface/management.md -- a port of a bridge or a bond that goes to a network instance, or comes from one
// Related: instance_moves.go -- the members that become a port stay down there
// Related: instance_operation.go -- removeBridge, whose undo gives a bridge its ports back
// Related: config_bond_apply.go -- the release of the ports, which calls lowerPort
// Related: config_apply.go -- applyConfigPass, which runs the steps of portMoves

package iface

import (
	"errors"
	"maps"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// portDevices answers the devices that an enabled bridge or bond of cfg holds, each with the
// name of its holder. devices is the answer of bindDevices for cfg.
func (cfg *ifaceConfig) portDevices(devices map[string]string) map[string]string {
	ports := map[string]string{}
	if cfg == nil {
		return ports
	}
	targets := newInterfaceTargets(cfg, devices)
	hold := func(holder string, members []string) {
		for _, member := range members {
			if device, bound := targets.device(member); bound {
				ports[device] = holder
			}
		}
	}
	for i := range cfg.Bridge {
		if !cfg.Bridge[i].Disable {
			hold(cfg.Bridge[i].Name, cfg.Bridge[i].Members)
		}
	}
	for i := range cfg.Bond {
		if !cfg.Bond[i].Disable {
			hold(cfg.Bond[i].Name, cfg.Bond[i].Members)
		}
	}
	return ports
}

// joiningPorts answers the ports of previous that MUST be down when their bridge or bond frees
// them: each one that cfg puts in a named network instance, and each one that leaves a holder in
// an instance. It leaves when the holder goes, and when cfg gives it another holder or none. The
// kernel frees a port into the default instance, and an up port of the second kind would carry
// the frames of the instance there until it is in its new place.
func (cfg *ifaceConfig) joiningPorts(previous *ifaceConfig, devices, previousDevices map[string]string) map[string]bool {
	joining := map[string]bool{}
	if !cfg.hasInstances() && !previous.hasInstances() {
		return joining
	}
	ports := previous.portDevices(previousDevices)
	if previous.hasInstances() {
		before := previous.instanceLayout(previousDevices)
		had, wanted := previous.madeKinds(previousDevices), cfg.madeKinds(devices)
		after := cfg.portDevices(devices)
		for port, holder := range ports {
			if before.inDefault(holder) {
				continue
			}
			if after[port] != holder || had[holder].kind != wanted[holder].kind {
				joining[port] = true
			}
		}
	}
	for _, member := range cfg.instanceMembers(devices) {
		if ports[member.Device] != "" {
			joining[member.Device] = true
		}
	}
	return joining
}

// portMoves are the devices that an apply takes from a network instance to a bridge or a
// bond, or the other way. Between the two such a device is in the default instance, so it
// MUST be down there. The zero value has none.
type portMoves struct {
	// joining holds the ports that joiningPorts names, and at a start those that releaseLeft
	// freed.
	joining map[string]bool
	// waiting holds the ports of the new config that are down and in no bridge or bond yet.
	// placeInterfaces leaves one that comes from an instance like that.
	waiting map[string]bool
}

// newPortMoves reads the moves from infos, the interfaces before the first port changes.
func newPortMoves(cfg, previous *ifaceConfig, infos []InterfaceInfo, devices, previousDevices map[string]string) portMoves {
	moves := portMoves{joining: cfg.joiningPorts(previous, devices, previousDevices), waiting: map[string]bool{}}
	ports := cfg.portDevices(devices)
	for i := range infos {
		if ports[infos[i].Name] == "" {
			continue
		}
		if infos[i].MasterIndex != 0 {
			continue
		}
		if infos[i].AdminState == AdminStateDown {
			moves.waiting[infos[i].Name] = true
		}
	}
	return moves
}

// releaseLeft takes each member out of the bridge or the bond that an earlier run left it in,
// unless cfg has it as a port there. It is for a start, which has no config before that says
// which ports go. infos are the interfaces before the first port changes. The caller MUST run
// placeInterfaces again after it.
func (m *portMoves) releaseLeft(cfg *ifaceConfig, infos []InterfaceInfo, devices map[string]string, b Backend, journal *sdk.Journal) error {
	links, ports := newLinkTable(infos), cfg.portDevices(devices)
	for _, member := range cfg.instanceMembers(devices) {
		port := member.Device
		link, present := links.byName[port]
		if !present {
			continue
		}
		if member.Disabled {
			continue
		}
		if ports[port] != "" {
			continue
		}
		holder, held := links.byIndex[link.MasterIndex]
		if !held {
			continue
		}
		var release, enslave func() error
		switch holder.Type {
		case TypeBridge:
			release = func() error { return b.BridgeDelPort(port) }
			enslave = func() error { return b.BridgeAddPort(holder.Name, port) }
		case TypeBond:
			release = func() error { return b.BondDelMember(port) }
			enslave = func() error {
				if err := b.BondAddMember(holder.Name, port, BondSpec{Name: holder.Name}); err != nil {
					return err
				}
				if link.AdminState != AdminStateDown {
					return nil
				}
				return setAdmin(b, port, AdminStateDown, b.SetAdminDown) // The bond set it up.
			}
		default: // A VRF device, or a master of a kind that Ze does not use.
			continue
		}
		if err := lowerPort(b, journal, holder.Name, port); err != nil {
			return err
		}
		if err := applyBackendStep(b, journal, release, enslave); err != nil {
			return err
		}
		m.joining[port] = true
	}
	return nil
}

// raise sets up the devices that the moves left down, once each is where it belongs. A bond
// has set up its ports by then. previous is nil at a start: a VLAN of an instance can then be
// down because an earlier run ended between two steps.
//
// A VLAN over a parent that is down stays down. The kernel sets it up with that parent.
func (m *portMoves) raise(cfg, previous *ifaceConfig, devices map[string]string, b Backend, journal *sdk.Journal) error {
	if len(m.waiting)+len(m.joining) == 0 && !cfg.hasInstances() {
		return nil
	}
	parents := cfg.vlanParents(devices)
	raised := map[string]bool{}
	for _, known := range cfg.interfaceDevices(devices) {
		if (m.waiting[known.Device] || m.joining[known.Device]) && !known.Disabled {
			raised[known.Device] = true
		}
	}
	for _, member := range cfg.instanceMembers(devices) {
		_, isVLAN := parents[member.Device]
		if !member.Disabled && (m.joining[member.Device] || (previous == nil && isVLAN)) {
			raised[member.Device] = true
		}
	}
	for _, device := range slices.Sorted(maps.Keys(raised)) {
		down, err := isDown(b, device)
		if err != nil {
			return err
		}
		if !down {
			continue
		}
		if parent := parents[device]; parent != "" {
			parentDown, err := isDown(b, parent)
			if err != nil {
				return err
			}
			if parentDown {
				continue
			}
		}
		if err := ensureDeviceAdminUp(journal, b, device); err != nil {
			return err
		}
	}
	return nil
}

// raiseMemberVLANs sets up each VLAN of an instance that is down over a parent that is up. It
// is for an undo of which a step failed: that step can have left one down.
func raiseMemberVLANs(cfg *ifaceConfig, b Backend) error {
	if !cfg.hasInstances() {
		return nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return err
	}
	var none portMoves
	return none.raise(cfg, nil, cfg.bindDevices(infos), b, sdk.NewJournal())
}

// isDown reports whether device is there and set down.
func isDown(b Backend, device string) (bool, error) {
	link, err := b.GetLink(device)
	if errors.Is(err, ErrInterfaceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return link.AdminState == AdminStateDown, nil
}

// lowerPort sets port down before holder, its bridge or bond, frees it (joiningPorts): a
// bridge frees it as it is. The undo sets it up again only when holder has it back. When it
// has not, the undo that failed before this one says so.
func lowerPort(b Backend, journal *sdk.Journal, holder, port string) error {
	link, err := b.GetLink(port)
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if link.AdminState == AdminStateDown {
		return nil
	}
	return applyBackendStep(b, journal, func() error { return b.SetAdminDown(port) }, func() error {
		if !portInBridge(b, holder, port) {
			return nil
		}
		return setAdmin(b, port, AdminStateUp, b.SetAdminUp)
	})
}

// enslave puts port in holder, a bridge or a bond of cfg.
func (cfg *ifaceConfig) enslave(holder, port string, b Backend) error {
	for i := range cfg.Bond {
		if cfg.Bond[i].Name == holder {
			return b.BondAddMember(holder, port, cfg.Bond[i].Spec)
		}
	}
	return b.BridgeAddPort(holder, port)
}

// restorePorts gives holder, a bridge or a bond of previous that was made again, the ports it
// had there. It sets up each one that wasUp names. A port that is not there joins holder when it
// is made again itself (wholeDevices.giveHolder). It does nothing for any other interface.
func restorePorts(previous *ifaceConfig, devices map[string]string, holder string, b Backend, wasUp func(port string) bool) error {
	ports := previous.portDevices(devices)
	maps.DeleteFunc(ports, func(_, of string) bool { return of != holder })
	if len(ports) == 0 {
		return nil
	}
	var errs []error
	for _, port := range slices.Sorted(maps.Keys(ports)) {
		there, err := interfaceExists(b, port)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !there {
			continue
		}
		if !portInBridge(b, holder, port) {
			if err := previous.enslave(holder, port, b); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if wasUp(port) {
			errs = append(errs, setAdmin(b, port, AdminStateUp, b.SetAdminUp))
		}
	}
	return errors.Join(errs...)
}
