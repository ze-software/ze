// Design: docs/research/vpp-deployment-reference.md -- VPP bridge domain with BVI loopback
// Overview: ifacevpp.go -- vppBackendImpl
// Related: query.go -- ListInterfaces, GetInterface, GetLink populate TypeBridge and MasterIndex
// Related: kept.go -- adoptKept, forgetDeleted maintain bridge domain lifecycle state
// Related: vrf.go -- vppTableCreator.CreateBridge binds the bridge BVI into its target VRF

package ifacevpp

import (
	"errors"
	"fmt"
	"slices"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/l2"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// HoldsUnlisted reports whether name is a bridge domain tracked by this backend.
func (b *vppBackendImpl) HoldsUnlisted(name string) bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	_, held := b.bridgeDomains[name]
	return held
}

func (b *vppBackendImpl) hasBridgeDomains() bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	return len(b.bridgeDomains) > 0
}

func (b *vppBackendImpl) isBridgeBVI(idx interface_types.InterfaceIndex) bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	_, ok := b.bridgeBVIs[idx]
	return ok
}

func (b *vppBackendImpl) lookupBridgeDomain(name string) (uint32, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	bdID, ok := b.bridgeDomains[name]
	return bdID, ok
}

func (b *vppBackendImpl) recordBridgeDomain(name string, bdID uint32, bviIdx interface_types.InterfaceIndex) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	if b.bridgeDomains == nil {
		b.bridgeDomains = make(map[string]uint32)
	}
	if b.bridgeBVIs == nil {
		b.bridgeBVIs = make(map[interface_types.InterfaceIndex]string)
	}
	b.bridgeDomains[name] = bdID
	b.bridgeBVIs[bviIdx] = name
}

func (b *vppBackendImpl) forgetBridgeDomain(name string, bviIdx interface_types.InterfaceIndex) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	delete(b.bridgeDomains, name)
	if bviIdx != 0 {
		delete(b.bridgeBVIs, bviIdx)
	}
	for idx, owner := range b.bridgeBVIs {
		if owner == name {
			delete(b.bridgeBVIs, idx)
		}
	}
}

func (b *vppBackendImpl) allocBridgeDomainIDLocked() uint32 {
	b.delMu.Lock()
	used := make(map[uint32]bool, len(b.bridgeDomains))
	for _, id := range b.bridgeDomains {
		used[id] = true
	}
	b.delMu.Unlock()

	for {
		bdID := nextBridgeDomainID.Add(1) - 1
		if bdID != 0 && !used[bdID] {
			return bdID
		}
	}
}

func advanceBridgeDomainID(bdID uint32) {
	if bdID == 0 {
		return
	}
	want := bdID + 1
	for {
		cur := nextBridgeDomainID.Load()
		if cur >= want {
			return
		}
		if nextBridgeDomainID.CompareAndSwap(cur, want) {
			return
		}
	}
}

func (b *vppBackendImpl) resolveBridgeDomain(name string) (uint32, error) {
	if err := b.ensureChannel(); err != nil {
		return 0, err
	}
	bdID, ok := b.lookupBridgeDomain(name)
	if !ok {
		return 0, fmt.Errorf("ifacevpp: unknown bridge domain %q", name)
	}
	return bdID, nil
}

func (b *vppBackendImpl) recordBridgeDeleter(name string, bdID uint32) {
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		return on.deleteBridgeLocked(name, bdID, verified)
	})
}

// CreateBridge creates a VPP bridge domain with learning enabled together with
// a deterministic BVI loopback interface tagged "ze:<name>" so Ze can address,
// inspect, bind to a VRF, and cleanly tear down the bridge across restarts.
func (b *vppBackendImpl) CreateBridge(name string) error {
	if name == "" {
		return errors.New("ifacevpp: CreateBridge requires non-empty name")
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	if _, exists := b.lookupBridgeDomain(name); exists {
		return fmt.Errorf("ifacevpp: bridge %q: %w", name, iface.ErrInterfaceExists)
	}
	if _, exists := b.names.lookupIndex(name); exists {
		return fmt.Errorf("ifacevpp: bridge %q: %w", name, iface.ErrInterfaceExists)
	}

	bdID := b.allocBridgeDomainIDLocked()
	if err := b.setBridgeDomainLocked(name, bdID, true); err != nil {
		return fmt.Errorf("ifacevpp: BridgeDomainAddDelV2: %w", err)
	}

	mac := deriveLoopbackMAC(b.resolveMachineIDLocked(), name)
	lbReply := &interfaces.CreateLoopbackReply{}
	if err := b.ch.SendRequest(&interfaces.CreateLoopback{MacAddress: mac}).ReceiveReply(lbReply); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: bridge %q CreateLoopback: %w", name, err), b.setBridgeDomainLocked(name, bdID, false))
	}
	if err := api.RetvalToVPPApiError(lbReply.Retval); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: bridge %q CreateLoopback: %w", name, err), b.setBridgeDomainLocked(name, bdID, false))
	}
	bviIdx := lbReply.SwIfIndex

	if err := b.setBridgePortLocked(bdID, bviIdx, l2.L2_API_PORT_TYPE_BVI, true); err != nil {
		return errors.Join(
			fmt.Errorf("ifacevpp: bridge %q attach BVI: %w", name, err),
			b.deleteLoopback(bviIdx),
			b.setBridgeDomainLocked(name, bdID, false),
		)
	}

	b.names.Add(name, uint32(bviIdx), name)
	b.recordBridgeDomain(name, bdID, bviIdx)
	b.recordBridgeDeleter(name, bdID)
	return b.finishCreateLocked(name, iface.TypeBridge, bviIdx)
}

func (b *vppBackendImpl) setBridgeDomainLocked(name string, bdID uint32, isAdd bool) error {
	var bdTag string
	if isAdd {
		bdTag = vppcomp.InterfaceTag(name)
	}
	return b.createBridgeDomainWithTagLocked(bdID, bdTag, isAdd)
}

func (b *vppBackendImpl) createBridgeDomainWithTagLocked(bdID uint32, bdTag string, isAdd bool) error {
	req := &l2.BridgeDomainAddDelV2{
		BdID:    bdID,
		IsAdd:   isAdd,
		Flood:   isAdd,
		UuFlood: isAdd,
		Forward: isAdd,
		Learn:   isAdd,
		BdTag:   bdTag,
	}
	reply := &l2.BridgeDomainAddDelV2Reply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return err
	}
	return api.RetvalToVPPApiError(reply.Retval)
}

func (b *vppBackendImpl) setBridgePortLocked(bdID uint32, portIdx interface_types.InterfaceIndex, portType l2.L2PortType, enable bool) error {
	req := &l2.SwInterfaceSetL2Bridge{
		RxSwIfIndex: portIdx,
		BdID:        bdID,
		PortType:    portType,
		Enable:      enable,
	}
	reply := &l2.SwInterfaceSetL2BridgeReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return err
	}
	return api.RetvalToVPPApiError(reply.Retval)
}

func (b *vppBackendImpl) dumpBridgeDomains(bdID uint32) ([]l2.BridgeDomainDetails, error) {
	ctx := b.ch.SendMultiRequest(&l2.BridgeDomainDump{
		BdID:      bdID,
		SwIfIndex: allSwIfIndex,
	})
	var out []l2.BridgeDomainDetails
	for {
		d := &l2.BridgeDomainDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("BridgeDomainDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *d)
	}
	return out, nil
}

func (b *vppBackendImpl) deleteBridgeLocked(name string, bdID uint32, bviIdx interface_types.InterfaceIndex) error {
	bds, err := b.dumpBridgeDomains(bdID)
	if err != nil {
		return fmt.Errorf("ifacevpp: delete bridge %q (bd %d): %w", name, bdID, err)
	}
	for i := range bds {
		if bds[i].BdID != bdID {
			continue
		}
		for _, member := range bds[i].SwIfDetails {
			if member.SwIfIndex == bviIdx {
				continue
			}
			if err := b.detachBridgePortForDeleteLocked(bdID, member.SwIfIndex, l2.L2_API_PORT_TYPE_NORMAL); err != nil {
				return fmt.Errorf("ifacevpp: delete bridge %q detach port %d: %w", name, member.SwIfIndex, err)
			}
		}
	}
	if err := b.detachBridgePortForDeleteLocked(bdID, bviIdx, l2.L2_API_PORT_TYPE_BVI); err != nil {
		return fmt.Errorf("ifacevpp: delete bridge %q detach BVI: %w", name, err)
	}
	if err := b.setBridgeDomainLocked(name, bdID, false); err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) {
		return fmt.Errorf("ifacevpp: delete bridge %q (bd %d): %w", name, bdID, err)
	}
	if err := b.deleteLoopback(bviIdx); err != nil && !errors.Is(err, api.INVALID_SW_IF_INDEX) {
		return fmt.Errorf("ifacevpp: delete bridge %q loopback: %w", name, err)
	}
	b.forgetBridgeDomain(name, bviIdx)
	return nil
}

func (b *vppBackendImpl) detachBridgePortForDeleteLocked(bdID uint32, portIdx interface_types.InterfaceIndex, portType l2.L2PortType) error {
	err := b.setBridgePortLocked(bdID, portIdx, portType, false)
	if errors.Is(err, api.NO_SUCH_ENTRY) {
		return nil
	}
	if errors.Is(err, api.INVALID_SW_IF_INDEX) {
		return nil
	}
	return err
}

// BridgeAddPort enslaves portName into bridgeName as a normal L2 bridge member.
func (b *vppBackendImpl) BridgeAddPort(bridgeName, portName string) error {
	if err := b.refuseIfBondMember(portName, "bridge member"); err != nil {
		return err
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.demotePipeEndBVILocked(portName); err != nil {
		return fmt.Errorf("BridgeAddPort(%q, %q): %w", bridgeName, portName, err)
	}
	bdID, err := b.resolveBridgeDomain(bridgeName)
	if err != nil {
		return err
	}
	portIdx, _, err := b.resolveVerifiedLocked(portName)
	if err != nil {
		return err
	}
	if err := b.setBridgePortLocked(bdID, portIdx, l2.L2_API_PORT_TYPE_NORMAL, true); err != nil {
		return fmt.Errorf("ifacevpp: BridgeAddPort: %w", err)
	}
	if err := b.promotePipePartnerLocked(portIdx); err != nil {
		return errors.Join(
			fmt.Errorf("BridgeAddPort(%q, %q): %w", bridgeName, portName, err),
			b.setBridgePortLocked(bdID, portIdx, l2.L2_API_PORT_TYPE_NORMAL, false),
		)
	}
	return nil
}

// BridgeDelPort detaches portName from whichever bridge domain holds it.
func (b *vppBackendImpl) BridgeDelPort(portName string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	portIdx, _, err := b.resolveVerifiedLocked(portName)
	if err != nil {
		return err
	}
	bdID, err := b.findPortBridgeDomainLocked(portIdx)
	if err != nil {
		return fmt.Errorf("ifacevpp: BridgeDelPort: %w", err)
	}
	if err := b.setBridgePortLocked(bdID, portIdx, l2.L2_API_PORT_TYPE_NORMAL, false); err != nil {
		return fmt.Errorf("ifacevpp: BridgeDelPort: %w", err)
	}
	return nil
}

func (b *vppBackendImpl) findPortBridgeDomainLocked(portIdx interface_types.InterfaceIndex) (uint32, error) {
	if !b.hasBridgeDomains() {
		return 0, nil
	}
	bds, err := b.dumpBridgeDomains(uint32(allSwIfIndex))
	if err != nil {
		return 0, err
	}
	for i := range bds {
		for _, member := range bds[i].SwIfDetails {
			if member.SwIfIndex == portIdx {
				return bds[i].BdID, nil
			}
		}
	}
	return 0, nil
}

// BridgeSetSTP rejects spanning-tree configuration on the VPP backend.
func (b *vppBackendImpl) BridgeSetSTP(_ string, _ bool) error {
	return errNotSupported("BridgeSetSTP (VPP STP support varies by version)")
}

func hasAnyZeLoopback(details []interfaces.SwInterfaceDetails) bool {
	for i := range details {
		if trimCString(details[i].InterfaceDevType) != vppDevClassLoopback {
			continue
		}
		if _, ours := madeName(details[i].Tag); ours {
			return true
		}
	}
	return false
}

func (b *vppBackendImpl) reconstructBridgeDomains(details []interfaces.SwInterfaceDetails) error {
	if !hasAnyZeLoopback(details) {
		return nil
	}
	bds, err := b.dumpBridgeDomains(uint32(allSwIfIndex))
	if err != nil {
		return fmt.Errorf("ifacevpp: reconstruct bridge domains: %w", err)
	}
	validIndices := make(map[interface_types.InterfaceIndex]bool, len(details))
	for i := range details {
		validIndices[details[i].SwIfIndex] = true
	}
	for i := range bds {
		advanceBridgeDomainID(bds[i].BdID)
		rawTag := trimCString(bds[i].BdTag)
		if pipePort, isPipeBVI := pipeBVINameFromBDTag(rawTag); isPipeBVI {
			bviIdx := bds[i].BviSwIfIndex
			if bviIdx == 0 {
				continue
			}
			if bviIdx == allSwIfIndex {
				continue
			}
			if !validIndices[bviIdx] {
				continue
			}
			var pipeEndIdx interface_types.InterfaceIndex
			for _, m := range bds[i].SwIfDetails {
				if m.SwIfIndex != bviIdx && validIndices[m.SwIfIndex] {
					pipeEndIdx = m.SwIfIndex
					break
				}
			}
			if pipeEndIdx == 0 {
				continue
			}
			b.recordPipeBVI(pipeBVI{
				name:    pipePort,
				pipeEnd: pipeEndIdx,
				bviIdx:  bviIdx,
				bdID:    bds[i].BdID,
			})
			continue
		}
		name, ours := madeName(rawTag)
		if !ours {
			continue
		}
		bviIdx := bds[i].BviSwIfIndex
		if bviIdx == 0 || bviIdx == allSwIfIndex || !validIndices[bviIdx] {
			idx, known := b.names.lookupIndex(name)
			if !known {
				continue
			}
			bviIdx = interface_types.InterfaceIndex(idx)
			if !validIndices[bviIdx] {
				continue
			}
		}
		b.recordBridgeDomain(name, bds[i].BdID, bviIdx)
		b.recordBridgeDeleter(name, bds[i].BdID)
	}
	return nil
}

func (b *vppBackendImpl) bridgeMemberMasters() (map[interface_types.InterfaceIndex]int, error) {
	if !b.hasBridgeDomains() {
		return make(map[interface_types.InterfaceIndex]int), nil
	}
	bds, err := b.dumpBridgeDomains(uint32(allSwIfIndex))
	if err != nil {
		return nil, err
	}
	masters := make(map[interface_types.InterfaceIndex]int)
	for i := range bds {
		if _, isPipeBVI := pipeBVINameFromBDTag(bds[i].BdTag); isPipeBVI {
			continue
		}
		bviIdx := bds[i].BviSwIfIndex
		if bviIdx == 0 {
			continue
		}
		if bviIdx == allSwIfIndex {
			continue
		}
		for _, member := range bds[i].SwIfDetails {
			if member.SwIfIndex != bviIdx {
				masters[member.SwIfIndex] = int(bviIdx)
			}
		}
	}
	return masters, nil
}

func (b *vppBackendImpl) fillBridgeInfos(infos []iface.InterfaceInfo) error {
	masters, err := b.bridgeMemberMasters()
	if err != nil {
		return err
	}
	if len(masters) == 0 {
		return nil
	}
	for i := range infos {
		if infos[i].MasterIndex != 0 {
			continue
		}
		lookupIdx := interface_types.InterfaceIndex(infos[i].Index)
		if meta, isBVI := b.pipeBVIByLoopIndex(lookupIdx); isBVI {
			lookupIdx = meta.pipeEnd
		}
		if master, ok := masters[lookupIdx]; ok {
			infos[i].MasterIndex = master
		}
	}
	return nil
}

func (b *vppBackendImpl) fillBridgeMaster(info *iface.InterfaceInfo) error {
	if info.MasterIndex != 0 {
		return nil
	}
	masters, err := b.bridgeMemberMasters()
	if err != nil {
		return err
	}
	if len(masters) == 0 {
		return nil
	}
	lookupIdx := interface_types.InterfaceIndex(info.Index)
	if meta, isBVI := b.pipeBVIByLoopIndex(lookupIdx); isBVI {
		lookupIdx = meta.pipeEnd
	}
	if master, ok := masters[lookupIdx]; ok {
		info.MasterIndex = master
	}
	return nil
}

// Keep slices import used when backward checks run.
var _ = slices.Contains[[]string, string]
