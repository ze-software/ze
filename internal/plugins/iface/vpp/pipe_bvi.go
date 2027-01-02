// Design: docs/research/vpp-deployment-reference.md -- BVI loopback wrapper for multipoint pipe L2/L3 resolution and LCP
// Overview: ifacevpp.go -- vppBackendImpl
// Related: bridge.go -- BridgeAddPort promotes bridged pipe partners to BVI loopbacks
// Related: pipe.go -- CreateVeth, deletePipeLocked, pipeMapsForDetails
// Related: query.go -- reconstructBridgeDomains, ListInterfaces, GetInterface, GetLink
// Related: kept.go -- adoptKept, forgetDeleted

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/l2"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pipeBVIBDTagPrefix   = "ze-xc-bvi:"
	pipeBVIPipeTagPrefix = "ze-xc-bvi-pipe:"
)

// pipeBVI tracks a VPP loopback BVI and private 2-port bridge domain wrapping
// one pipe sub-interface end so VPP performs Ethernet ARP/ND glean (and can
// pair with linux-cp without touching pipe sub-interfaces directly).
type pipeBVI struct {
	name    string
	pipeEnd interface_types.InterfaceIndex
	bviIdx  interface_types.InterfaceIndex
	bdID    uint32
}

func pipeBVIBDTag(name string) string {
	var tb textbuf.Buffer
	return tb.Str(pipeBVIBDTagPrefix).Str(name).String()
}

func pipeBVIPipeTag(name string) string {
	var tb textbuf.Buffer
	return tb.Str(pipeBVIPipeTagPrefix).Str(name).String()
}

func isPipeBVIPipeTag(tag string) bool {
	return strings.HasPrefix(trimCString(tag), pipeBVIPipeTagPrefix)
}

func pipeBVINameFromBDTag(tag string) (string, bool) {
	return strings.CutPrefix(trimCString(tag), pipeBVIBDTagPrefix)
}

func (b *vppBackendImpl) recordPipeBVI(meta pipeBVI) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	if b.pipeBVIs == nil {
		b.pipeBVIs = make(map[string]pipeBVI)
	}
	if b.pipeBVIByLoop == nil {
		b.pipeBVIByLoop = make(map[interface_types.InterfaceIndex]pipeBVI)
	}
	if b.pipeBVIByEnd == nil {
		b.pipeBVIByEnd = make(map[interface_types.InterfaceIndex]pipeBVI)
	}
	b.pipeBVIs[meta.name] = meta
	b.pipeBVIByLoop[meta.bviIdx] = meta
	b.pipeBVIByEnd[meta.pipeEnd] = meta
}

func (b *vppBackendImpl) forgetPipeBVI(meta pipeBVI) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	delete(b.pipeBVIs, meta.name)
	delete(b.pipeBVIByLoop, meta.bviIdx)
	delete(b.pipeBVIByEnd, meta.pipeEnd)
}

func (b *vppBackendImpl) pipeBVIByName(name string) (pipeBVI, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	meta, ok := b.pipeBVIs[name]
	return meta, ok
}

func (b *vppBackendImpl) pipeBVIByLoopIndex(idx interface_types.InterfaceIndex) (pipeBVI, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	meta, ok := b.pipeBVIByLoop[idx]
	return meta, ok
}

func (b *vppBackendImpl) pipeBVIByEndIndex(idx interface_types.InterfaceIndex) (pipeBVI, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	meta, ok := b.pipeBVIByEnd[idx]
	return meta, ok
}

func (b *vppBackendImpl) reportedPipePeer(rawPeer interface_types.InterfaceIndex) interface_types.InterfaceIndex {
	if meta, ok := b.pipeBVIByEndIndex(rawPeer); ok {
		return meta.bviIdx
	}
	return rawPeer
}

func orderedPrefixesForRemoval(existing []netip.Prefix) []netip.Prefix {
	var globals, linkLocals []netip.Prefix
	for _, p := range existing {
		if p.Addr().IsLinkLocalUnicast() {
			linkLocals = append(linkLocals, p)
		} else {
			globals = append(globals, p)
		}
	}
	return slices.Concat(globals, linkLocals)
}

// ensurePipeEndBVILocked wraps the pipe end named name in a private 2-port
// learning bridge domain with a deterministic-MAC BVI loopback carrying the
// "ze:<name>" tag, migrating any VRF bindings, IPv4/IPv6 addresses, and admin
// state from the raw pipe sub-interface onto the BVI loopback.
//
// The caller MUST hold opMu.
func (b *vppBackendImpl) ensurePipeEndBVILocked(name string) error {
	if name == "" {
		return nil
	}
	if _, ok := b.pipeBVIByName(name); ok {
		return nil
	}
	pipeEndIdx, details, err := b.resolveVerifiedLocked(name)
	if err != nil {
		return err
	}
	_, isPipe := b.pipeByEnd(pipeEndIdx)
	_, isXCVLAN := b.xcVLANInfo(pipeEndIdx)
	if !isPipe && !isXCVLAN {
		return nil
	}
	masters, err := b.bridgeMemberMasters()
	if err != nil {
		return fmt.Errorf("ifacevpp: check bridge membership before promoting %q: %w", name, err)
	}
	if _, bridged := masters[pipeEndIdx]; bridged {
		return nil
	}

	v4Table, err := b.tableOf(pipeEndIdx, false)
	if err != nil {
		return fmt.Errorf("ifacevpp: read IPv4 table of %q before BVI promotion: %w", name, err)
	}
	v6Table, err := b.tableOf(pipeEndIdx, true)
	if err != nil {
		return fmt.Errorf("ifacevpp: read IPv6 table of %q before BVI promotion: %w", name, err)
	}
	wasAdminUp := details.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0

	b.addressMu.Lock()
	existing, addrErr := b.addressesOf(pipeEndIdx)
	if addrErr != nil {
		b.addressMu.Unlock()
		return fmt.Errorf("ifacevpp: read addresses of %q before BVI promotion: %w", name, addrErr)
	}
	removed := orderedPrefixesForRemoval(existing)
	var removedOK []netip.Prefix
	for _, p := range removed {
		if err := b.sendAddress("PipeBVI-clear", pipeEndIdx, p, false); err != nil {
			_, restoreErr := b.restoreRebindAddresses(pipeEndIdx, removedOK)
			b.addressMu.Unlock()
			return errors.Join(fmt.Errorf("clear address %s on %q: %w", p, name, err), restoreErr)
		}
		removedOK = append(removedOK, p)
	}
	if v4Table != 0 {
		if err := b.sendSetInterfaceTable(name, pipeEndIdx, false, 0); err != nil {
			_, rErr := b.restoreRebindAddresses(pipeEndIdx, removedOK)
			b.addressMu.Unlock()
			return errors.Join(err, rErr)
		}
	}
	if v6Table != 0 {
		if err := b.sendSetInterfaceTable(name, pipeEndIdx, true, 0); err != nil {
			var tErr error
			if v4Table != 0 {
				tErr = b.sendSetInterfaceTable(name, pipeEndIdx, false, v4Table)
			}
			_, rErr := b.restoreRebindAddresses(pipeEndIdx, removedOK)
			b.addressMu.Unlock()
			return errors.Join(err, tErr, rErr)
		}
	}
	b.addressMu.Unlock()

	rollbackPipeEnd := func() error {
		b.addressMu.Lock()
		defer b.addressMu.Unlock()
		var errs []error
		if v4Table != 0 {
			errs = append(errs, b.sendSetInterfaceTable(name, pipeEndIdx, false, v4Table))
		}
		if v6Table != 0 {
			errs = append(errs, b.sendSetInterfaceTable(name, pipeEndIdx, true, v6Table))
		}
		_, rErr := b.restoreRebindAddresses(pipeEndIdx, removedOK)
		errs = append(errs, rErr)
		return errors.Join(errs...)
	}

	bdTag := pipeBVIBDTag(name)
	bdID := b.allocBridgeDomainIDLocked()
	if err := b.createBridgeDomainWithTagLocked(bdID, bdTag, true); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: pipe BVI BD for %q: %w", name, err), rollbackPipeEnd())
	}
	mac := deriveLoopbackMAC(b.resolveMachineIDLocked(), name)
	lbReply := &interfaces.CreateLoopbackReply{}
	if err := b.ch.SendRequest(&interfaces.CreateLoopback{MacAddress: mac}).ReceiveReply(lbReply); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: pipe BVI CreateLoopback(%q): %w", name, err), b.createBridgeDomainWithTagLocked(bdID, bdTag, false), rollbackPipeEnd())
	}
	if err := api.RetvalToVPPApiError(lbReply.Retval); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: pipe BVI CreateLoopback(%q): %w", name, err), b.createBridgeDomainWithTagLocked(bdID, bdTag, false), rollbackPipeEnd())
	}
	bviIdx := lbReply.SwIfIndex

	rollbackAll := func() error {
		return errors.Join(
			b.detachBridgePortForDeleteLocked(bdID, pipeEndIdx, l2.L2_API_PORT_TYPE_NORMAL),
			b.detachBridgePortForDeleteLocked(bdID, bviIdx, l2.L2_API_PORT_TYPE_BVI),
			b.createBridgeDomainWithTagLocked(bdID, bdTag, false),
			b.deleteLoopback(bviIdx),
			rollbackPipeEnd(),
		)
	}

	if err := b.setBridgePortLocked(bdID, bviIdx, l2.L2_API_PORT_TYPE_BVI, true); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: attach pipe BVI %q: %w", name, err), rollbackAll())
	}
	if err := b.setBridgePortLocked(bdID, pipeEndIdx, l2.L2_API_PORT_TYPE_NORMAL, true); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: attach pipe end %q to private BD: %w", name, err), rollbackAll())
	}
	if err := b.setAdminFlagsLocked("PipeBVI-pipe", pipeEndIdx, interface_types.IF_STATUS_API_FLAG_ADMIN_UP); err != nil {
		return errors.Join(err, rollbackAll())
	}
	if v4Table != 0 {
		if err := b.sendSetInterfaceTable(name, bviIdx, false, v4Table); err != nil {
			return errors.Join(err, rollbackAll())
		}
	}
	if v6Table != 0 {
		if err := b.sendSetInterfaceTable(name, bviIdx, true, v6Table); err != nil {
			return errors.Join(err, rollbackAll())
		}
	}
	if wasAdminUp {
		if err := b.setAdminFlagsLocked(name, bviIdx, interface_types.IF_STATUS_API_FLAG_ADMIN_UP); err != nil {
			return errors.Join(err, rollbackAll())
		}
	}

	b.addressMu.Lock()
	_, restoreErr := b.restoreRebindAddresses(bviIdx, removedOK)
	b.addressMu.Unlock()
	if restoreErr != nil {
		return errors.Join(fmt.Errorf("ifacevpp: migrate addresses to pipe BVI %q: %w", name, restoreErr), rollbackAll())
	}

	if err := b.setInterfaceTagLocked(pipeEndIdx, false, vppcomp.InterfaceTag(name)); err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) {
		return errors.Join(fmt.Errorf("ifacevpp: clear old tag on %q: %w", name, err), rollbackAll())
	}
	if err := b.setInterfaceTagLocked(pipeEndIdx, true, pipeBVIPipeTag(name)); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: tag inner pipe %q: %w", name, err), rollbackAll())
	}
	if err := b.tagCreatedLocked(name, bviIdx); err != nil {
		return errors.Join(
			fmt.Errorf("ifacevpp: tag pipe BVI %q: %w", name, err),
			b.setInterfaceTagLocked(pipeEndIdx, true, vppcomp.InterfaceTag(name)),
			rollbackAll(),
		)
	}

	b.names.release(uint32(pipeEndIdx))
	b.noteMonitorIndexMutated(uint32(pipeEndIdx))
	b.names.Add(name, uint32(bviIdx), name)
	b.linkHold().OnCreated(uint32(bviIdx))
	b.noteMonitorIndexMutated(uint32(bviIdx))
	b.recordMade(name)
	b.recordInterfaceTable(pipeEndIdx, 0)
	if v4Table != 0 {
		b.recordInterfaceTable(bviIdx, v4Table)
	} else if v6Table != 0 {
		b.recordInterfaceTable(bviIdx, v6Table)
	}
	b.recordPipeBVI(pipeBVI{
		name:    name,
		pipeEnd: pipeEndIdx,
		bviIdx:  bviIdx,
		bdID:    bdID,
	})
	return nil
}

// demotePipeEndBVILocked unwraps a previously promoted pipe-BVI loopback back
// to its underlying pipe sub-interface so the port can join a user bridge
// domain directly. Caller MUST hold opMu.
func (b *vppBackendImpl) demotePipeEndBVILocked(name string) error {
	meta, ok := b.pipeBVIByName(name)
	// refuse-by-default: guards BridgeAddPort -- non-wrapped ports need no BVI teardown before joining a user bridge.
	if !ok {
		return nil
	}
	if err := b.teardownPipeBVILocked(meta); err != nil {
		return err
	}
	if err := b.setInterfaceTagLocked(meta.pipeEnd, false, pipeBVIPipeTag(name)); err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) {
		return fmt.Errorf("ifacevpp: clear pipe-bvi tag on %q: %w", name, err)
	}
	if err := b.setInterfaceTagLocked(meta.pipeEnd, true, vppcomp.InterfaceTag(name)); err != nil {
		return fmt.Errorf("ifacevpp: restore tag on %q: %w", name, err)
	}
	vppName, err := b.readPipeEndNameLocked(name, meta.pipeEnd)
	if err != nil {
		return err
	}
	b.names.Add(name, uint32(meta.pipeEnd), vppName)
	b.recordMade(name)
	return nil
}

func (b *vppBackendImpl) teardownPipeBVILocked(meta pipeBVI) error {
	if _, _, err := b.removePairLocked(meta.name, false); err != nil {
		return fmt.Errorf("remove LCP pair on pipe BVI %q: %w", meta.name, err)
	}
	if err := b.detachBridgePortForDeleteLocked(meta.bdID, meta.pipeEnd, l2.L2_API_PORT_TYPE_NORMAL); err != nil {
		return fmt.Errorf("ifacevpp: detach inner pipe %q from BVI BD: %w", meta.name, err)
	}
	if err := b.detachBridgePortForDeleteLocked(meta.bdID, meta.bviIdx, l2.L2_API_PORT_TYPE_BVI); err != nil {
		return fmt.Errorf("ifacevpp: detach BVI %q from BVI BD: %w", meta.name, err)
	}
	if err := b.createBridgeDomainWithTagLocked(meta.bdID, pipeBVIBDTag(meta.name), false); err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) {
		return fmt.Errorf("ifacevpp: delete pipe BVI BD %d (%q): %w", meta.bdID, meta.name, err)
	}
	if err := b.deleteLoopback(meta.bviIdx); err != nil && !errors.Is(err, api.INVALID_SW_IF_INDEX) {
		return fmt.Errorf("ifacevpp: delete pipe BVI loopback %q: %w", meta.name, err)
	}
	b.forgetPipeBVI(meta)
	b.recordInterfaceTable(meta.bviIdx, 0)
	b.forgetDeleted(meta.bviIdx, nil)
	b.dad.clearIndex(meta.bviIdx)
	b.clearMonitorAddresses(meta.bviIdx)
	return nil
}

func (b *vppBackendImpl) promotePipePartnerLocked(portIdx interface_types.InterfaceIndex) error {
	pair, isPipe := b.pipeByEnd(portIdx)
	// refuse-by-default: guards BridgeAddPort -- non-pipe bridge members (ethernet/bond/vlan) have no pipe partner to promote.
	if !isPipe {
		return nil
	}
	partnerIdx := pair.ends[0]
	if partnerIdx == portIdx {
		partnerIdx = pair.ends[1]
	}
	partnerName, ok := b.names.lookupName(uint32(partnerIdx))
	// refuse-by-default: guards BridgeAddPort -- unnamed or dormant pipe partners stay untouched.
	if !ok {
		return nil
	}
	if partnerName == "" {
		return nil
	}
	return b.ensurePipeEndBVILocked(partnerName)
}
