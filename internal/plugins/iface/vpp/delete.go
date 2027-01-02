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

// DeleteInterface deletes name from VPP, verifying its sw_if_index identity
// first and releasing the per-index state VPP would otherwise keep for the
// next interface given that index.
func (b *vppBackendImpl) DeleteInterface(name string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	return b.deleteInterfaceLocked(name)
}

// deleteInterfaceLocked verifies name's identity in VPP and deletes it under
// inputMu. The caller MUST hold opMu and MUST NOT hold inputMu.
func (b *vppBackendImpl) deleteInterfaceLocked(name string) error {
	idx, _, err := b.resolveVerifiedLocked(name)
	if err != nil {
		return err
	}
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	return b.deleteAtIndexLocked(name, idx)
}

// deleteUntaggedCreatedLocked tears down a freshly created interface whose
// initial SwInterfaceTagAddDel failed. Because VPP never stored the "ze:" tag,
// resolveVerifiedLocked cannot verify by tag; the caller MUST hold opMu and
// pass the idx returned by the just-completed create RPC.
func (b *vppBackendImpl) deleteUntaggedCreatedLocked(name string, idx interface_types.InterfaceIndex) error {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	return b.deleteAtIndexLocked(name, idx)
}

// deleteAtIndexLocked releases per-index input features, WireGuard peer
// routes, and LCP pairs for idx, deletes idx using its verified kind-specific
// deleter (or generic subif/loopback delete), forgets the index, and
// synchronously clears monitor-retained addresses for idx and its sub-interfaces.
// The caller MUST hold opMu and inputMu.
func (b *vppBackendImpl) deleteAtIndexLocked(name string, idx interface_types.InterfaceIndex) error {
	subs, err := b.subInterfacesOf(name, idx)
	if err != nil {
		return fmt.Errorf("delete %s: %w", name, err)
	}
	restoreFeatures, err := b.releaseInputFeatures(idx)
	if err != nil {
		return fmt.Errorf("delete %s: %w", name, err)
	}
	// A delete that fails gives the routes to WireGuard peers back too.
	restore := func() error {
		return errors.Join(restoreFeatures(), b.settleWireguardRoutes(name, idx))
	}
	if err := b.withdrawWireguardRoutes(name, idx, everyRoute); err != nil {
		return errors.Join(fmt.Errorf("delete %s: %w", name, err), restore())
	}
	// The LCP pair goes after the release, because linux-cp turns MPLS input
	// off on the pair's TAP only while the pair exists, and VPP keeps the
	// TAP's count by index too. It goes before the interface, whose index it
	// references. removePairsLocked does nothing when VPP holds no pair Ze made.
	pairs, err := b.removePairsLocked(name, subs)
	if err != nil {
		return errors.Join(err, restore())
	}
	checkXCVLANIdx := idx
	if bviMeta, isBVI := b.pipeBVIByName(name); isBVI && bviMeta.bviIdx == idx {
		checkXCVLANIdx = bviMeta.pipeEnd
	}
	if err := b.deleteByKindLocked(name, idx); err != nil {
		// The interface stays, so it MUST keep its source check: VPP refuses
		// the delete of a physical port, which an operator can ask for. The
		// pairs come back first, so linux-cp copies the restored MPLS input
		// to each new TAP.
		return errors.Join(err, b.restorePairsLocked(pairs), restore())
	}
	// When a per-VLAN cross-connect end was demoted to dormant instead of
	// deleting its VPP pipe, keep the live VPP index off names.released and
	// preserve b.xcVLANs so the still-active partner or a future promotion can
	// match it.
	if _, keptXCVLAN := b.xcVLANInfo(checkXCVLANIdx); keptXCVLAN {
		b.evictDemotedXCVLANLocked(name, checkXCVLANIdx)
		return nil
	}
	b.untrackWireguard(idx)
	b.forgetDeleted(idx, subs)
	for _, sub := range subs {
		b.dad.clearIndex(sub)
		b.clearMonitorAddresses(sub)
	}
	b.dad.clearIndex(idx)
	b.clearMonitorAddresses(idx)
	return nil
}

func (b *vppBackendImpl) evictDemotedXCVLANLocked(name string, idx interface_types.InterfaceIndex) {
	rawIdx := uint32(idx)
	b.names.evictNameOnly(name, rawIdx)
	b.delMu.Lock()
	b.forgetMadeLocked(name)
	delete(b.deleters, name)
	delete(b.vlanParents, rawIdx)
	b.hostSides.forget(idx)
	b.delMu.Unlock()
	b.recordInterfaceTable(idx, 0)
	b.dad.clearIndex(idx)
	b.clearMonitorAddresses(idx)
	b.forgetWaitedBeforeMonitor(rawIdx)
	b.noteMonitorIndexMutated(rawIdx)
	b.linkHold().OnDeleted(rawIdx)
}

// removedPair is a pair DeleteInterface took from the interface called name.
type removedPair struct {
	name  string
	pair  hostPair
	wasUp bool
}

// removePairsLocked removes the pairs Ze made for the interface called name
// and for its sub-interfaces at subs. It answers them in the order they went,
// for restorePairsLocked. A call that returns an error has already brought
// them back. The caller MUST hold opMu.
//
// The pair of a VLAN goes first. Linux deletes the device of a VLAN with the TAP
// of its parent, and linux-nl then deletes the VLAN in VPP.
func (b *vppBackendImpl) removePairsLocked(name string, subs []interface_types.InterfaceIndex) ([]removedPair, error) {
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
		removed, ok, err := b.removePairLocked(paired, false)
		if err != nil {
			return nil, errors.Join(err, b.restorePairsLocked(gone))
		}
		if ok {
			gone = append(gone, removed)
		}
	}
	return gone, nil
}

// restorePairsLocked makes the pairs removePairsLocked answered again, the
// last one first: the device of a VLAN is on the TAP of its parent. The caller
// MUST hold opMu.
func (b *vppBackendImpl) restorePairsLocked(gone []removedPair) error {
	errs := make([]error, 0, len(gone))
	for i := range slices.Backward(gone) {
		errs = append(errs, b.restorePairLocked(&gone[i]))
	}
	return errors.Join(errs...)
}

// deleteByKindLocked sends the delete message of name's kind for the verified
// sw_if_index idx. The caller MUST hold opMu and inputMu.
func (b *vppBackendImpl) deleteByKindLocked(name string, idx interface_types.InterfaceIndex) error {
	// Kind-specific teardown (tunnel, VXLAN, WireGuard, bond) recorded at
	// create time takes precedence: VPP has no generic delete-interface, so
	// each netdev family is torn down with its own message using the verified
	// idx from resolveVerifiedLocked.
	if fn, ok := b.takeDeleter(name); ok {
		err := fn(b, idx)
		if err != nil {
			// The interface can still be there, and no other message deletes it:
			// the undo of a commit, or the next one, needs this deleter again.
			b.recordDeleter(name, fn)
		}
		return err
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

// clearNewInputFeaturesLocked scrubs residual MPLS input enable counts and
// IPv4 receive uRPF state that VPP may still hold on a newly allocated
// sw_if_index after an out-of-band delete or prior crash.
//
// It queries live VPP state first (mpls_interface_dump and
// urpf_interface_dump) and sends disable RPCs only when VPP reports idx
// enabled, avoiding blind disables on clean count-zero indices. The caller
// MUST hold opMu and have already called ensureChannel.
func (b *vppBackendImpl) clearNewInputFeaturesLocked(idx interface_types.InterfaceIndex) error {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	labeled, err := b.mplsEnabledInterfaces()
	if err != nil {
		return err
	}
	if slices.Contains(labeled, idx) {
		if err := b.setMPLSInput(idx, false); err != nil {
			return err
		}
	}
	// A VPP without the urpf plugin holds no source check to scrub.
	if b.urpfAvailable() == nil {
		checked, err := b.urpfInstalledIPv4()
		if err != nil {
			return err
		}
		for _, row := range checked {
			if row.SwIfIndex == idx {
				if err := b.urpfUpdate(idx, urpf.URPF_API_MODE_OFF); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}
