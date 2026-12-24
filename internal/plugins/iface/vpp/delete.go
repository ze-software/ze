// Design: docs/architecture/iface/vlan-qos-map.md -- what VPP keeps for a deleted interface's index
// Overview: ifacevpp.go -- vppBackendImpl
// Related: mplsinput.go -- ReplaceMPLSInput, whose state is released here
// Related: rpf.go -- ReplaceIPv4RPF, whose state is released here

package ifacevpp

import (
	"errors"
	"fmt"
	"slices"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/urpf"
)

// DeleteInterface deletes name from VPP, with the state VPP would otherwise
// keep for its index and apply to the next interface given that index.
func (b *vppBackendImpl) DeleteInterface(name string) error {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	idx, resolveErr := b.resolveIndex(name)
	restore := func() error { return nil }
	var subs []interface_types.InterfaceIndex
	if resolveErr == nil {
		var err error
		if subs, err = b.subInterfacesOf(name, idx); err != nil {
			return fmt.Errorf("delete %s: %w", name, err)
		}
		if restore, err = b.releaseInputFeatures(idx); err != nil {
			return fmt.Errorf("delete %s: %w", name, err)
		}
		// A delete that fails gives the routes to WireGuard peers back too.
		restoreFeatures := restore
		restore = func() error {
			return errors.Join(restoreFeatures(), b.settleWireguardRoutes(name, idx))
		}
		if err := b.withdrawWireguardRoutes(name, idx, everyRoute); err != nil {
			return errors.Join(fmt.Errorf("delete %s: %w", name, err), restore())
		}
	}
	// The LCP pair goes after the release, because linux-cp turns MPLS input
	// off on the pair's TAP only while the pair exists, and VPP keeps the
	// TAP's count by index too. It goes before the interface, whose index it
	// references. removePairs does nothing when VPP holds no pair Ze made.
	pairs, err := b.removePairs(name, subs)
	if err != nil {
		return errors.Join(err, restore())
	}
	if err := b.deleteByKind(name, idx, resolveErr); err != nil {
		// The interface stays, so it MUST keep its source check: VPP refuses
		// the delete of a physical port, which an operator can ask for. The
		// pairs come back first, so linux-cp copies the restored MPLS input
		// to each new TAP.
		return errors.Join(err, b.restorePairs(pairs), restore())
	}
	if resolveErr == nil {
		b.untrackWireguard(idx)
		b.forgetDeleted(idx, subs)
	}
	return nil
}

// removedPair is a pair DeleteInterface took from the interface called name.
type removedPair struct {
	name string
	pair hostPair
}

// removePairs removes the pairs Ze made for the interface called name and for
// its sub-interfaces at subs. It answers them in the order they went, for
// restorePairs. A call that returns an error has already brought them back.
//
// The pair of a VLAN goes first. Linux deletes the device of a VLAN with the TAP
// of its parent, and linux-nl then deletes the VLAN in VPP.
func (b *vppBackendImpl) removePairs(name string, subs []interface_types.InterfaceIndex) ([]removedPair, error) {
	names := make([]string, 0, len(subs)+1)
	for _, sub := range subs {
		// Ze made no pair for a sub-interface it has no name for.
		if vlan, known := b.names.lookupName(uint32(sub)); known {
			names = append(names, vlan)
		}
	}
	names = append(names, name)

	gone := make([]removedPair, 0, len(names))
	for _, paired := range names {
		pair, removed, err := b.removePair(paired)
		if err != nil {
			return nil, errors.Join(err, b.restorePairs(gone))
		}
		if removed {
			gone = append(gone, removedPair{name: paired, pair: pair})
		}
	}
	return gone, nil
}

// restorePairs makes the pairs removePairs answered again, the last one first:
// the device of a VLAN is on the TAP of its parent.
func (b *vppBackendImpl) restorePairs(gone []removedPair) error {
	errs := make([]error, 0, len(gone))
	for i := range slices.Backward(gone) {
		errs = append(errs, b.restorePair(gone[i].name, &gone[i].pair))
	}
	return errors.Join(errs...)
}

// deleteByKind sends the delete message of name's kind. idx is its index, and
// means nothing when resolveErr says the name map does not hold the name.
func (b *vppBackendImpl) deleteByKind(name string, idx interface_types.InterfaceIndex, resolveErr error) error {
	// Kind-specific teardown (tunnel, VXLAN, WireGuard, LCP) recorded at
	// create time takes precedence: VPP has no generic delete-interface, so
	// each netdev family is torn down with its own message. It carries its own
	// index, so it runs for a name the map no longer holds too.
	if fn, ok := b.takeDeleter(name); ok {
		err := b.ensureChannel()
		if err == nil {
			err = fn(b)
		}
		if err != nil {
			// The interface can still be there, and no other message deletes it:
			// the undo of a commit, or the next one, needs this deleter again.
			b.recordDeleter(name, fn)
		}
		return err
	}
	if resolveErr != nil {
		return resolveErr
	}
	// The sub-interface delete goes first because it is the one that refuses
	// the wrong kind. delete_loopback resolves a sub-interface to its parent's
	// hardware (vnet_get_sup_hw_interface in vnet_delete_loopback_interface),
	// so sent for a VLAN on a loopback it deletes the loopback.
	err := b.deleteSubif(idx)
	if errors.Is(err, api.INVALID_SUB_SW_IF_INDEX) {
		err = b.deleteLoopback(idx)
	}
	if err != nil {
		return fmt.Errorf("ifacevpp: delete %s: %w", name, err)
	}
	return nil
}

// deleteSubif deletes the sub-interface at idx. VPP answers
// INVALID_SUB_SW_IF_INDEX for an interface that is not one.
func (b *vppBackendImpl) deleteSubif(idx interface_types.InterfaceIndex) error {
	reply := &interfaces.DeleteSubifReply{}
	if err := b.ch.SendRequest(&interfaces.DeleteSubif{SwIfIndex: idx}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("delete_subif(index %d): %w", idx, err)
	}
	if err := api.RetvalToVPPApiError(reply.Retval); err != nil {
		return fmt.Errorf("delete_subif(index %d): %w", idx, err)
	}
	return nil
}

// deleteLoopback deletes the loopback at idx. The caller MUST have established
// that idx is not a sub-interface: VPP would delete its parent.
func (b *vppBackendImpl) deleteLoopback(idx interface_types.InterfaceIndex) error {
	reply := &interfaces.DeleteLoopbackReply{}
	if err := b.ch.SendRequest(&interfaces.DeleteLoopback{SwIfIndex: idx}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("delete_loopback(index %d): %w", idx, err)
	}
	if err := api.RetvalToVPPApiError(reply.Retval); err != nil {
		return fmt.Errorf("delete_loopback(index %d): %w", idx, err)
	}
	return nil
}

// releaseInputFeatures turns MPLS input and the IPv4 source check off on the
// interface at idx and on its sub-interfaces, which VPP deletes with it.
//
// VPP keeps its MPLS enable count and its uRPF mode by index when an interface
// goes, while the features they stand for go with it. The next interface given
// the index then reads as enabled, so ReplaceMPLSInput and ReplaceIPv4RPF
// leave it alone and it drops labeled frames and passes spoofed sources.
//
// The returned function turns back on what this call turned off, for a delete
// that fails. A call that returns an error has already done so.
func (b *vppBackendImpl) releaseInputFeatures(idx interface_types.InterfaceIndex) (func() error, error) {
	var undo []func() error
	restore := func() error {
		errs := make([]error, 0, len(undo))
		for _, step := range undo {
			errs = append(errs, step())
		}
		return errors.Join(errs...)
	}

	labeled, err := b.mplsEnabledInterfaces()
	if err != nil {
		return nil, err
	}
	var checked []urpf.UrpfInterfaceDetails
	// A VPP without the urpf plugin holds no check to release.
	if b.urpfAvailable() == nil {
		if checked, err = b.urpfInstalledIPv4(); err != nil {
			return nil, err
		}
	}
	if len(labeled) == 0 && len(checked) == 0 {
		return restore, nil
	}
	leaving := []interface_types.InterfaceIndex{idx}
	details, err := b.dumpAllRaw()
	if err != nil {
		return nil, err
	}
	for i := range details {
		if details[i].SupSwIfIndex == uint32(idx) && details[i].SwIfIndex != idx {
			leaving = append(leaving, details[i].SwIfIndex)
		}
	}
	for _, on := range labeled {
		if !slices.Contains(leaving, on) {
			continue
		}
		if err := b.setMPLSInput(on, false); err != nil {
			return nil, errors.Join(err, restore())
		}
		undo = append(undo, func() error { return b.setMPLSInput(on, true) })
	}
	for _, check := range checked {
		if !slices.Contains(leaving, check.SwIfIndex) {
			continue
		}
		if err := b.urpfUpdate(check.SwIfIndex, urpf.URPF_API_MODE_OFF); err != nil {
			return nil, errors.Join(err, restore())
		}
		undo = append(undo, func() error { return b.urpfUpdate(check.SwIfIndex, check.Mode) })
	}
	return restore, nil
}
