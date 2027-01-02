// Design: docs/research/vpp-deployment-reference.md -- the interfaces Ze finds when it connects
// Overview: ifacevpp.go -- vppBackendImpl
// Related: query.go -- populateNameMap, which reads the tags this file writes
// Related: tunnel.go -- the tunnel reads and deletes that a kept tunnel needs
//
// VPP names an interface after its kind and instance (loop0, gre0), never after
// Ze's configuration. Ze therefore writes its own name in the tag of each
// interface it makes. A VPP that outlives Ze, or only its connection to Ze,
// still holds those interfaces, and the tags say which one is which. Without
// them the next apply makes each interface a second time.

package ifacevpp

import (
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// madeTagPrefix marks a tag as Ze's. An operator, and VPP's own startup.conf,
// can tag an interface too.
const madeTagPrefix = vppcomp.InterfaceTagPrefix

// madeName answers the Ze name that tag records, and false for a tag that Ze
// did not write.
func madeName(tag string) (string, bool) {
	return vppcomp.InterfaceTagName(tag)
}

// tagCreatedLocked stamps the "ze:" + name tag onto idx in VPP. The caller
// MUST hold opMu.
func (b *vppBackendImpl) tagCreatedLocked(name string, idx interface_types.InterfaceIndex) error {
	reply := &interfaces.SwInterfaceTagAddDelReply{}
	err := b.ch.SendRequest(&interfaces.SwInterfaceTagAddDel{IsAdd: true, SwIfIndex: idx, Tag: vppcomp.InterfaceTag(name)}).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	return err
}

// finishCreateLocked invalidates any reused sw_if_index mark in LinkHold,
// records in VPP that the interface at idx is Ze's name, scrubs any residual
// MPLS input or IPv4 uRPF state on idx, binds the waiting-tunnel deny ACL when
// applicable, and announces the new interface. The caller MUST hold opMu, have
// added name to the name map, and have recorded its deleter when its kind
// needs one. An interface that cannot be recorded, scrubbed, or protected is
// deleted again, because a later Ze could not tell what it is or traffic could
// bypass the firewall.
func (b *vppBackendImpl) finishCreateLocked(name, kind string, idx interface_types.InterfaceIndex) error {
	b.linkHold().OnCreated(uint32(idx))
	b.noteMonitorIndexMutated(uint32(idx))
	if isTunnelNeedsDenyACL(kind) {
		b.recordDenyACLTunnel(uint32(idx))
	}
	b.recordMade(name)
	if err := b.tagCreatedLocked(name, idx); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: record the name of %q in VPP: %w", name, err), b.deleteUntaggedCreatedLocked(name, idx))
	}
	if err := b.clearNewInputFeaturesLocked(idx); err != nil {
		return errors.Join(fmt.Errorf("scrub input features on %q: %w", name, err), b.deleteInterfaceLocked(name))
	}
	if isTunnelNeedsDenyACL(kind) {
		if err := b.bindTunnelDenyACLLocked(name, idx); err != nil {
			return errors.Join(fmt.Errorf("bind deny ACL on tunnel %q: %w", name, err), b.deleteInterfaceLocked(name))
		}
	}
	b.emitCreated(name, kind, idx)
	return nil
}

// adoptKept gives back to a kept interface what this backend records when it
// makes one: the delete of its kind, and the members of a bond. The name map
// MUST already hold every interface.
func (b *vppBackendImpl) adoptKept(name string, details *interfaces.SwInterfaceDetails) error {
	idx := details.SwIfIndex
	b.recordMade(name)
	if details.Type == interface_types.IF_API_TYPE_SUB && details.SupSwIfIndex != uint32(idx) && !isPipeEndDetails(details) {
		b.recordVLANParent(uint32(idx), details.SupSwIfIndex)
	}
	if tunnelDetailsNeedsDenyACL(details) {
		b.recordDenyACLTunnel(uint32(idx))
	}
	switch vppInterfaceType(details) {
	case vppDevTypeGRE:
		b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
			return on.deleteKeptGRE(name, verified)
		})
	case vppDevTypeIPIP:
		b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
			return on.deleteIPIP(name, verified)
		})
	case vppDevTypeVxlan:
		b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
			return on.deleteKeptVxlan(name, verified)
		})
	case vppDevTypeWireguard:
		b.trackWireguard(idx) // populateNameMap settles its routes, once it knows every interface.
		b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
			return on.deleteWireguard(name, verified)
		})
	case iface.TypeBond:
		b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
			return on.deleteBond(name, verified)
		})
		members, err := b.dumpBondMembers(idx)
		if err != nil {
			return fmt.Errorf("read the members of bond %q: %w", name, err)
		}
		for i := range members {
			if port, known := b.names.lookupName(uint32(members[i].SwIfIndex)); known {
				b.recordBondMember(port, name)
			}
		}
	case iface.TypeVeth:
		if meta, isXCVLAN := b.xcVLANInfo(idx); isXCVLAN {
			b.recordVLANParent(uint32(idx), uint32(meta.parentBase))
			b.recordXCVLANDeleter(name, idx)
			return nil
		}
		if pair, ok := b.pipeByEnd(idx); ok {
			partnerIdx := pair.ends[0]
			if partnerIdx == idx {
				partnerIdx = pair.ends[1]
			}
			partnerName, _ := b.names.lookupName(uint32(b.reportedPipePeer(partnerIdx)))
			b.recordPipeDeleterForEnd(name, partnerName, pair.parent, idx, partnerIdx)
		}
	default: // A bridge BVI or promoted pipe BVI retains its custom deleter recorded in reconstructBridgeDomains; loopbacks and VLANs delete by index.
		if b.isBridgeBVI(idx) {
			if bdID, ok := b.lookupBridgeDomain(name); ok {
				b.recordBridgeDeleter(name, bdID)
			}
		} else if bviMeta, isPipeBVI := b.pipeBVIByLoopIndex(idx); isPipeBVI {
			if xcMeta, isXCVLAN := b.xcVLANInfo(bviMeta.pipeEnd); isXCVLAN {
				b.recordVLANParent(uint32(bviMeta.pipeEnd), uint32(xcMeta.parentBase))
				b.recordXCVLANDeleter(name, bviMeta.pipeEnd)
				return nil
			}
			if pair, ok := b.pipeByEnd(bviMeta.pipeEnd); ok {
				partnerIdx := pair.ends[0]
				if partnerIdx == bviMeta.pipeEnd {
					partnerIdx = pair.ends[1]
				}
				partnerName, _ := b.names.lookupName(uint32(b.reportedPipePeer(partnerIdx)))
				b.recordPipeDeleterForEnd(name, partnerName, pair.parent, bviMeta.pipeEnd, partnerIdx)
			}
		}
	}
	return nil
}

// sameAddress compares the bytes that the family of an address uses. VPP leaves
// the other 12 bytes of an IPv4 address as they were in its message buffer, so
// == can tell two equal addresses apart.
func sameAddress(a, b ip_types.Address) bool {
	left, leftErr := vppAddrToNetip(a)
	right, rightErr := vppAddrToNetip(b)
	return leftErr == nil && rightErr == nil && left == right
}

func (b *vppBackendImpl) isLiveBackend() bool {
	live := liveBackend.Load()
	return live != nil && live.backendState == b.backendState
}

// recordMade remembers that Ze made the interface called name.
func (b *vppBackendImpl) recordMade(name string) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	if b.made == nil {
		b.made = make(map[string]struct{})
	}
	b.made[name] = struct{}{}
	if b.isLiveBackend() {
		createdRecoveryTracker.mu.Lock()
		createdRecoveryTracker.names[name] = struct{}{}
		createdRecoveryTracker.mu.Unlock()
	}
}

// forgetMadeLocked drops name from b.made and createdRecoveryTracker. The
// caller MUST hold b.delMu.
func (b *vppBackendImpl) forgetMadeLocked(name string) {
	delete(b.made, name)
	if b.isLiveBackend() {
		createdRecoveryTracker.mu.Lock()
		delete(createdRecoveryTracker.names, name)
		createdRecoveryTracker.mu.Unlock()
	}
}

// madeByZe reports whether Ze, this one or an earlier one, made the interface
// called name.
func (b *vppBackendImpl) madeByZe(name string) bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	_, made := b.made[name]
	return made
}

// forgetDeleted drops what this backend records for the interface at idx, which
// VPP deleted, and for its sub-interfaces, which VPP deletes with it.
func (b *vppBackendImpl) forgetDeleted(idx interface_types.InterfaceIndex, subs []interface_types.InterfaceIndex) {
	b.delMu.Lock()
	dropOne := func(gone interface_types.InterfaceIndex) {
		raw := uint32(gone)
		b.hostSides.forget(gone) // VPP deletes the pair of an interface with it.
		if name, known := b.names.lookupName(raw); known {
			b.forgetMadeLocked(name)
			delete(b.deleters, name)
			if b.bridgeBVIs[gone] == name {
				delete(b.bridgeDomains, name)
			}
			delete(b.pipeBVIs, name)
		}
		delete(b.bridgeBVIs, gone)
		delete(b.pipeBVIByLoop, gone)
		delete(b.pipeBVIByEnd, gone)
		delete(b.denyACLTunnels, raw)
		delete(b.vlanParents, raw)
		delete(b.xcVLANs, gone)
		b.names.release(raw)
	}
	for _, sub := range subs {
		dropOne(sub)
	}
	dropOne(idx)
	b.delMu.Unlock()

	hold := b.linkHold()
	for _, sub := range subs {
		raw := uint32(sub)
		b.forgetWaitedBeforeMonitor(raw)
		b.noteMonitorIndexMutated(raw)
		hold.OnDeleted(raw)
	}
	rawIdx := uint32(idx)
	b.forgetWaitedBeforeMonitor(rawIdx)
	b.noteMonitorIndexMutated(rawIdx)
	hold.OnDeleted(rawIdx)
}

// subInterfacesOf answers the indexes of the sub-interfaces of idx. It asks VPP
// only when a name of the form name.<vlan> says that there can be one.
func (b *vppBackendImpl) subInterfacesOf(name string, idx interface_types.InterfaceIndex) ([]interface_types.InterfaceIndex, error) {
	var prefix textbuf.Buffer
	if !b.names.hasPrefix(prefix.Str(name).Str(".").String()) {
		return nil, nil
	}
	details, err := b.dumpAllRaw()
	if err != nil {
		return nil, err
	}
	var subs []interface_types.InterfaceIndex
	for i := range details {
		if details[i].SupSwIfIndex == uint32(idx) && details[i].SwIfIndex != idx {
			subs = append(subs, details[i].SwIfIndex)
		}
	}
	return subs, nil
}

// keepTunnelLocked reports whether VPP already holds the tunnel spec asks for,
// so nothing is left to create. A tunnel that Ze made with other endpoints is
// deleted first. One that Ze did not make is refused. The caller MUST hold
// opMu.
func (b *vppBackendImpl) keepTunnelLocked(spec *iface.TunnelSpec, src, dst ip_types.Address) (bool, error) {
	if _, held := b.names.lookupIndex(spec.Name); !held {
		return false, nil
	}
	idx, _, err := b.resolveVerifiedLocked(spec.Name)
	if err != nil {
		if errors.Is(err, iface.ErrInterfaceNotFound) {
			return false, nil
		}
		return false, err
	}
	same, err := b.isTunnelOf(spec, src, dst, idx)
	if err != nil {
		return false, err
	}
	if same {
		return true, nil
	}
	if !b.madeByZe(spec.Name) {
		return false, fmt.Errorf("ifacevpp: tunnel %q: VPP already has an interface of that name, which Ze did not make; delete it in VPP, or give the tunnel another name", spec.Name)
	}
	return false, b.deleteInterfaceLocked(spec.Name)
}

// isTunnelOf reports whether the interface at idx is a tunnel of the kind,
// endpoints, VNI and port of spec. A VXLAN tunnel must also hand its packets to
// the node Ze asks for: one that an earlier Ze made without it receives nothing.
func (b *vppBackendImpl) isTunnelOf(spec *iface.TunnelSpec, src, dst ip_types.Address, idx interface_types.InterfaceIndex) (bool, error) {
	switch spec.Kind {
	case iface.TunnelKindGRE, iface.TunnelKindGRETap:
		tun, found, err := b.greTunnelAt(spec.Name, idx)
		if err != nil {
			return false, err
		}
		if !found {
			return false, nil
		}
		kind, err := vppGRETunnelKind(tun.Type)
		if err != nil {
			return false, fmt.Errorf("ifacevpp: tunnel %q: %w", spec.Name, err)
		}
		return kind == spec.Kind && tun.OuterTableID == b.MainTableID() && sameAddress(tun.Src, src) && sameAddress(tun.Dst, dst), nil
	case iface.TunnelKindIPIP:
		tun, found, err := b.ipipTunnelAt(spec.Name, idx)
		if err != nil {
			return false, err
		}
		return found && tun.TableID == b.MainTableID() && sameAddress(tun.Src, src) && sameAddress(tun.Dst, dst), nil
	case iface.TunnelKindVxlan:
		tun, found, err := b.vxlanTunnelAt(spec.Name, idx)
		if err != nil {
			return false, err
		}
		if !found {
			return false, nil
		}
		decap, err := b.vxlanDecapNext(spec.Name, dst)
		if err != nil {
			return false, err
		}
		return tun.EncapVrfID == b.MainTableID() && sameAddress(tun.SrcAddress, src) && sameAddress(tun.DstAddress, dst) && tun.Vni == spec.VNI && tun.DstPort == vxlanPort(spec) && tun.DecapNextIndex == decap, nil
	case iface.TunnelKindUnknown, iface.TunnelKindIP6GRE, iface.TunnelKindIP6GRETap,
		iface.TunnelKindSIT, iface.TunnelKindIP6Tnl, iface.TunnelKindIPIP6:
		return false, fmt.Errorf("ifacevpp: tunnel %q: VPP makes no %s tunnel", spec.Name, spec.Kind)
	default: // The kinds are a closed set, and CreateTunnel refuses any other value.
		return false, fmt.Errorf("ifacevpp: tunnel %q: unknown tunnel kind %d", spec.Name, spec.Kind)
	}
}
