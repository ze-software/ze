// Design: docs/research/vpp-deployment-reference.md -- VPP pipe backend for cross-connect pairs
// Overview: ifacevpp.go -- vppBackendImpl
// Related: vrf.go -- vppTableCreator.CreateVeth binds both ends before addresses
// Related: query.go -- pipeMapsForDetails maps ends to TypeVeth and PeerIndex
// Related: kept.go -- adoptKept restores pipe deleters on reconnect

package ifacevpp

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppDevClassPipe      = "Pipe"
	dormantXCPeerPrefix  = "ze-xc-peer:"
	pipeCreateMaxRetries = 64
)

// pipePair tracks the hardware parent (pipe<N>) and two sub-interface ends
// (pipe<N>.0, pipe<N>.1) of a VPP pipe instance under backendState.delMu.
type pipePair struct {
	parent interface_types.InterfaceIndex
	ends   [2]interface_types.InterfaceIndex
}

// xcVLANMeta links one per-VLAN pipe end back to its hidden VLAN pipe parent,
// its partner VLAN end, and the base cross-connect pipe port it extends.
type xcVLANMeta struct {
	vlanParent interface_types.InterfaceIndex
	partnerEnd interface_types.InterfaceIndex
	baseParent interface_types.InterfaceIndex
	parentBase interface_types.InterfaceIndex
	vlanID     uint16
}

// CreateVeth creates a VPP pipe instance for a cross-connect, mapping name to
// pipe<N>.0 and peerName to pipe<N>.1, raises the parent pipe interface so
// its ends can be brought admin up, tags both ends in VPP, and registers an
// atomic PipeDelete teardown on either end.
func (b *vppBackendImpl) CreateVeth(name, peerName string) error {
	if name == "" {
		return errors.New("ifacevpp: CreateVeth requires non-empty interface name")
	}
	if peerName == "" {
		return errors.New("ifacevpp: CreateVeth requires non-empty peer name")
	}
	if name == peerName {
		return fmt.Errorf("ifacevpp: CreateVeth(%q, %q): port names must differ", name, peerName)
	}

	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	if err := b.readNames(); err != nil {
		return fmt.Errorf("ifacevpp: CreateVeth(%q, %q): %w", name, peerName, err)
	}

	var labelBuf textbuf.Buffer
	label := labelBuf.Str(name).Str(" <-> ").Str(peerName).String()
	pair, vppName0, vppName1, err := b.createPipePairLocked(label)
	if err != nil {
		return fmt.Errorf("CreateVeth(%q, %q): %w", name, peerName, err)
	}

	b.names.Add(name, uint32(pair.ends[0]), vppName0)
	b.names.Add(peerName, uint32(pair.ends[1]), vppName1)
	b.recordPipe(pair.parent, pair.ends[0], pair.ends[1])
	b.recordPipeDeleterForEnd(name, peerName, pair.parent, pair.ends[0], pair.ends[1])
	b.recordPipeDeleterForEnd(peerName, name, pair.parent, pair.ends[1], pair.ends[0])

	if err := b.finishCreateLocked(name, iface.TypeVeth, pair.ends[0]); err != nil {
		b.cleanupPartnerPipeStateLocked(peerName, pair.parent, pair.ends[1])
		return err
	}
	if err := b.finishCreateLocked(peerName, iface.TypeVeth, pair.ends[1]); err != nil {
		b.cleanupPartnerPipeStateLocked(name, pair.parent, pair.ends[0])
		return err
	}
	return nil
}

// createPipePairLocked allocates a VPP pipe pair with explicit non-zero
// UserInstance >= 1 (so VPP derives distinct non-zero L2 MACs instead of pipe0's
// all-zero MAC), raises the parent hardware pipe interface admin up, and reads
// both sub-interface names.
func (b *vppBackendImpl) createPipePairLocked(label string) (pipePair, string, string, error) {
	existing, err := b.dumpPipes()
	if err != nil {
		return pipePair{}, "", "", fmt.Errorf("list existing pipes (%s): %w", label, err)
	}
	used := make(map[uint32]bool, len(existing)+1)
	used[0] = true
	for i := range existing {
		used[existing[i].Instance] = true
	}

	inst := uint32(1)
	var parentIdx, end0, end1 interface_types.InterfaceIndex
	created := false
	for range pipeCreateMaxRetries {
		for used[inst] {
			inst++
		}
		reply := &pipe.PipeCreateReply{}
		req := &pipe.PipeCreate{IsSpecified: true, UserInstance: inst}
		if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
			if errors.Is(err, api.INSTANCE_IN_USE) {
				used[inst] = true
				inst++
				continue
			}
			return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s, instance %d): %w", label, inst, err)
		}
		vppErr := api.RetvalToVPPApiError(reply.Retval)
		if vppErr != nil {
			if errors.Is(vppErr, api.INSTANCE_IN_USE) {
				used[inst] = true
				inst++
				continue
			}
			return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s, instance %d): %w", label, inst, vppErr)
		}
		parentIdx = reply.SwIfIndex
		end0 = reply.PipeSwIfIndex[0]
		end1 = reply.PipeSwIfIndex[1]
		created = true
		break
	}
	if !created {
		return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s): exhausted %d instance allocation attempts", label, pipeCreateMaxRetries)
	}
	if parentIdx == 0 {
		return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s): missing parent sw_if_index", label)
	}
	if end0 == 0 {
		_ = b.sendPipeDelete(parentIdx)
		return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s): missing end0 sw_if_index", label)
	}
	if end1 == 0 {
		_ = b.sendPipeDelete(parentIdx)
		return pipePair{}, "", "", fmt.Errorf("PipeCreate(%s): missing end1 sw_if_index", label)
	}

	if err := b.setAdminFlagsLocked("PipeCreate-parent", parentIdx, interface_types.IF_STATUS_API_FLAG_ADMIN_UP); err != nil {
		return pipePair{}, "", "", errors.Join(err, b.sendPipeDelete(parentIdx))
	}

	var nameBuf0, nameBuf1 textbuf.Buffer
	vppName0, err := b.readPipeEndNameLocked(nameBuf0.Str(label).Str(":end0").String(), end0)
	if err != nil {
		return pipePair{}, "", "", errors.Join(err, b.sendPipeDelete(parentIdx))
	}
	vppName1, err := b.readPipeEndNameLocked(nameBuf1.Str(label).Str(":end1").String(), end1)
	if err != nil {
		return pipePair{}, "", "", errors.Join(err, b.sendPipeDelete(parentIdx))
	}

	return pipePair{
		parent: parentIdx,
		ends:   [2]interface_types.InterfaceIndex{end0, end1},
	}, vppName0, vppName1, nil
}

func (b *vppBackendImpl) readPipeEndNameLocked(zeName string, idx interface_types.InterfaceIndex) (string, error) {
	d, found, err := b.dumpByIndexOptional(idx)
	if err != nil {
		return "", fmt.Errorf("read pipe end %q (index %d): %w", zeName, idx, err)
	}
	if found {
		if native := trimCString(d.InterfaceName); native != "" {
			return native, nil
		}
	}
	return zeName, nil
}

func (b *vppBackendImpl) recordPipe(parent, end0, end1 interface_types.InterfaceIndex) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	if b.pipes == nil {
		b.pipes = make(map[interface_types.InterfaceIndex]pipePair)
	}
	b.pipes[parent] = pipePair{parent: parent, ends: [2]interface_types.InterfaceIndex{end0, end1}}
}

func (b *vppBackendImpl) forgetPipe(parent interface_types.InterfaceIndex) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	delete(b.pipes, parent)
}

func (b *vppBackendImpl) hasPipes() bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	return len(b.pipes) > 0
}

func (b *vppBackendImpl) pipeByEnd(idx interface_types.InterfaceIndex) (pipePair, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	for _, p := range b.pipes {
		if p.ends[0] == idx {
			return p, true
		}
		if p.ends[1] == idx {
			return p, true
		}
	}
	return pipePair{}, false
}

func (b *vppBackendImpl) recordPipeDeleterForEnd(
	endName, partnerName string,
	parentIdx, endIdx, partnerIdx interface_types.InterfaceIndex,
) {
	b.recordDeleter(endName, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		matchesEnd := verified == endIdx
		if bviMeta, ok := on.pipeBVIByName(endName); ok && verified == bviMeta.bviIdx {
			matchesEnd = true
		}
		if !matchesEnd {
			return fmt.Errorf("ifacevpp: pipe end %q moved from index %d to %d", endName, endIdx, verified)
		}
		return on.deletePipeLocked(endName, partnerName, parentIdx, endIdx, partnerIdx)
	})
}

func (b *vppBackendImpl) deletePipeLocked(
	callerName, partnerName string,
	parentIdx, endIdx, partnerIdx interface_types.InterfaceIndex,
) error {
	if err := b.deleteChildXCVLANPipesLocked(callerName, parentIdx); err != nil {
		return err
	}
	for _, side := range []interface_types.InterfaceIndex{endIdx, partnerIdx} {
		if bviMeta, hasBVI := b.pipeBVIByEndIndex(side); hasBVI {
			if err := b.teardownPipeBVILocked(bviMeta); err != nil {
				return fmt.Errorf("delete pipe %s: %w", callerName, err)
			}
		}
	}
	restorePartner, err := b.releaseInputFeatures(partnerIdx)
	if err != nil {
		return fmt.Errorf("delete pipe %s: release partner features: %w", callerName, err)
	}
	if partnerName != "" {
		if _, _, err := b.removePairLocked(partnerName, false); err != nil {
			return errors.Join(fmt.Errorf("delete pipe %s: remove partner LCP pair: %w", callerName, err), restorePartner())
		}
	}
	if err := b.sendPipeDelete(parentIdx); err != nil {
		return errors.Join(fmt.Errorf("delete pipe %s: %w", callerName, err), restorePartner())
	}
	b.cleanupPartnerPipeStateLocked(partnerName, parentIdx, partnerIdx)
	b.cleanupPipeEndPhysicalLocked(callerName, endIdx)
	return nil
}

func (b *vppBackendImpl) cleanupPipeEndPhysicalLocked(callerName string, endIdx interface_types.InterfaceIndex) {
	if endIdx == 0 {
		return
	}
	b.recordInterfaceTable(endIdx, 0)
	b.names.release(uint32(endIdx))
	b.linkHold().OnDeleted(uint32(endIdx))
	b.dad.clearIndex(endIdx)
	b.clearMonitorAddresses(endIdx)
	if callerName != "" {
		b.delMu.Lock()
		b.forgetMadeLocked(callerName)
		delete(b.deleters, callerName)
		b.delMu.Unlock()
	}
}

func (b *vppBackendImpl) cleanupPartnerPipeStateLocked(
	partnerName string,
	parentIdx, partnerIdx interface_types.InterfaceIndex,
) {
	b.forgetPipe(parentIdx)
	b.names.release(uint32(parentIdx))
	if partnerIdx != 0 {
		b.forgetDeleted(partnerIdx, nil)
		b.recordInterfaceTable(partnerIdx, 0)
		b.dad.clearIndex(partnerIdx)
		b.clearMonitorAddresses(partnerIdx)
		if partnerName != "" {
			b.delMu.Lock()
			b.forgetMadeLocked(partnerName)
			delete(b.deleters, partnerName)
			b.delMu.Unlock()
		}
	}
}

func dormantXCPeerTag(name string) string {
	var tb textbuf.Buffer
	return tb.Str(dormantXCPeerPrefix).Str(name).String()
}

func dormantXCPeerName(tag string) (string, bool) {
	clean := trimCString(tag)
	return strings.CutPrefix(clean, dormantXCPeerPrefix)
}

func isDormantXCPeerTag(tag string) bool {
	_, ok := dormantXCPeerName(tag)
	return ok
}

func splitXCVLANName(name string) (baseName string, vlanID uint16, ok bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return "", 0, false
	}
	if dot == len(name)-1 {
		return "", 0, false
	}
	vid, err := strconv.ParseUint(name[dot+1:], 10, 16)
	if err != nil {
		return "", 0, false
	}
	if vid < 1 {
		return "", 0, false
	}
	if vid > 4094 {
		return "", 0, false
	}
	return name[:dot], uint16(vid), true
}

func (b *vppBackendImpl) recordXCVLAN(endIdx interface_types.InterfaceIndex, meta xcVLANMeta) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	if b.xcVLANs == nil {
		b.xcVLANs = make(map[interface_types.InterfaceIndex]xcVLANMeta)
	}
	b.xcVLANs[endIdx] = meta
}

func (b *vppBackendImpl) forgetXCVLAN(endIdx interface_types.InterfaceIndex) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	delete(b.xcVLANs, endIdx)
}

func (b *vppBackendImpl) xcVLANInfo(endIdx interface_types.InterfaceIndex) (xcVLANMeta, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	meta, ok := b.xcVLANs[endIdx]
	return meta, ok
}

func (b *vppBackendImpl) basePipeByEnd(idx interface_types.InterfaceIndex) (pipePair, bool) {
	if bviMeta, isBVI := b.pipeBVIByLoopIndex(idx); isBVI {
		idx = bviMeta.pipeEnd
	}
	if _, isVLAN := b.xcVLANInfo(idx); isVLAN {
		return pipePair{}, false
	}
	return b.pipeByEnd(idx)
}

func (b *vppBackendImpl) recordXCVLANDeleter(endName string, endIdx interface_types.InterfaceIndex) {
	b.recordDeleter(endName, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		matchesEnd := verified == endIdx
		if bviMeta, ok := on.pipeBVIByName(endName); ok && verified == bviMeta.bviIdx {
			matchesEnd = true
		}
		if !matchesEnd {
			return fmt.Errorf("ifacevpp: cross-connect VLAN %q moved from index %d to %d", endName, endIdx, verified)
		}
		return on.deleteXCVLANEndLocked(endName, endIdx)
	})
}

func (b *vppBackendImpl) createXCVLANLocked(spec iface.VLANSpec, parentIdx interface_types.InterfaceIndex, basePair pipePair) error {
	if len(spec.IngressQoSMap) > 0 {
		return fmt.Errorf("ifacevpp: CreateVLAN(%s.%d): ingress qos map is not supported on cross-connect pipe VLAN", spec.Parent, spec.VLANID)
	}
	if len(spec.EgressQoSMap) > 0 {
		return fmt.Errorf("ifacevpp: CreateVLAN(%s.%d): egress qos map is not supported on cross-connect pipe VLAN", spec.Parent, spec.VLANID)
	}
	var vlanBuf, partnerBuf textbuf.Buffer
	vlanName := vlanBuf.Str(spec.Parent).Byte('.').Int(int64(spec.VLANID)).String()
	if _, exists := b.names.lookupIndex(vlanName); exists {
		baseErr := fmt.Errorf("ifacevpp: CreateVLAN(%s): %w", vlanName, api.VLAN_ALREADY_EXISTS)
		if adoptErr := b.adoptVLANMTULocked(parentIdx, vlanName); adoptErr != nil {
			return errors.Join(baseErr, adoptErr)
		}
		return baseErr
	}

	baseParentIdx := parentIdx
	if bviMeta, isBVI := b.pipeBVIByLoopIndex(parentIdx); isBVI {
		baseParentIdx = bviMeta.pipeEnd
	}
	partnerBaseIdx := basePair.ends[0]
	if partnerBaseIdx == baseParentIdx {
		partnerBaseIdx = basePair.ends[1]
	}
	partnerBaseName, ok := b.names.lookupName(uint32(b.reportedPipePeer(partnerBaseIdx)))
	if !ok {
		return fmt.Errorf("ifacevpp: CreateVLAN(%s): partner cross-connect port at index %d has no Ze name", vlanName, partnerBaseIdx)
	}
	if partnerBaseName == "" {
		return fmt.Errorf("ifacevpp: CreateVLAN(%s): partner cross-connect port at index %d has empty Ze name", vlanName, partnerBaseIdx)
	}
	partnerVLANName := partnerBuf.Str(partnerBaseName).Byte('.').Int(int64(spec.VLANID)).String()

	dormantDetails, pair, found, err := b.findDormantXCVLANPartner(vlanName, partnerVLANName)
	if err != nil {
		return fmt.Errorf("CreateVLAN(%s): %w", vlanName, err)
	}
	if found {
		return b.promoteDormantXCVLANLocked(spec, vlanName, parentIdx, basePair.parent, dormantDetails, pair)
	}

	pair, vppName0, _, err := b.createPipePairLocked(vlanName)
	if err != nil {
		return fmt.Errorf("CreateVLAN(%s): %w", vlanName, err)
	}
	if err := b.setInterfaceTagLocked(pair.ends[1], true, dormantXCPeerTag(partnerVLANName)); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: CreateVLAN(%s): tag dormant partner: %w", vlanName, err), b.sendPipeDelete(pair.parent))
	}

	b.recordPipe(pair.parent, pair.ends[0], pair.ends[1])
	b.recordXCVLAN(pair.ends[0], xcVLANMeta{
		vlanParent: pair.parent,
		partnerEnd: pair.ends[1],
		baseParent: basePair.parent,
		parentBase: baseParentIdx,
		vlanID:     uint16(spec.VLANID),
	})
	b.recordXCVLAN(pair.ends[1], xcVLANMeta{
		vlanParent: pair.parent,
		partnerEnd: pair.ends[0],
		baseParent: basePair.parent,
		parentBase: partnerBaseIdx,
		vlanID:     uint16(spec.VLANID),
	})
	b.recordVLANParent(uint32(pair.ends[0]), uint32(parentIdx))
	b.names.Add(vlanName, uint32(pair.ends[0]), vppName0)
	b.recordXCVLANDeleter(vlanName, pair.ends[0])

	if err := b.finishCreateLocked(vlanName, iface.TypeVLAN, pair.ends[0]); err != nil {
		return err
	}
	if err := b.inheritParentMTU(parentIdx, pair.ends[0]); err != nil {
		return errors.Join(fmt.Errorf("%s mtu: %w", vlanName, err), b.deleteInterfaceLocked(vlanName))
	}
	if err := b.setAdminUpLocked(vlanName); err != nil {
		return errors.Join(fmt.Errorf("vlan %s: %w", vlanName, err), b.deleteInterfaceLocked(vlanName))
	}
	return nil
}

func (b *vppBackendImpl) findDormantXCVLANPartner(
	vlanName, partnerVLANName string,
) (dormant *interfaces.SwInterfaceDetails, pair pipePair, found bool, err error) {
	details, err := b.dumpAllRaw()
	if err != nil {
		return nil, pipePair{}, false, err
	}
	pipes, err := b.dumpPipes()
	if err != nil {
		return nil, pipePair{}, false, err
	}
	pipeByEnd := make(map[interface_types.InterfaceIndex]pipePair, 2*len(pipes))
	for i := range pipes {
		p := pipePair{
			parent: pipes[i].SwIfIndex,
			ends:   pipes[i].PipeSwIfIndex,
		}
		pipeByEnd[p.ends[0]] = p
		pipeByEnd[p.ends[1]] = p
		b.recordPipe(p.parent, p.ends[0], p.ends[1])
	}
	tagsByIdx := make(map[interface_types.InterfaceIndex]string, len(details))
	for i := range details {
		tagsByIdx[details[i].SwIfIndex] = trimCString(details[i].Tag)
	}
	for i := range details {
		target, ok := dormantXCPeerName(details[i].Tag)
		if !ok {
			continue
		}
		if target != vlanName {
			continue
		}
		candidatePair, isPipe := pipeByEnd[details[i].SwIfIndex]
		if !isPipe {
			continue
		}
		partnerIdx := candidatePair.ends[0]
		if partnerIdx == details[i].SwIfIndex {
			partnerIdx = candidatePair.ends[1]
		}
		partnerTag, ours := xcVLANPartnerTagName(tagsByIdx[partnerIdx])
		if !ours {
			continue
		}
		if partnerTag != partnerVLANName {
			continue
		}
		copyDetails := details[i]
		return &copyDetails, candidatePair, true, nil
	}
	return nil, pipePair{}, false, nil
}

func (b *vppBackendImpl) promoteDormantXCVLANLocked(
	spec iface.VLANSpec,
	vlanName string,
	parentIdx, baseParent interface_types.InterfaceIndex,
	dormant *interfaces.SwInterfaceDetails,
	pair pipePair,
) error {
	dormantIdx := dormant.SwIfIndex
	partnerEnd := pair.ends[0]
	if partnerEnd == dormantIdx {
		partnerEnd = pair.ends[1]
	}
	if err := b.setInterfaceTagLocked(dormantIdx, false, trimCString(dormant.Tag)); err != nil {
		return fmt.Errorf("ifacevpp: CreateVLAN(%s): remove dormant tag: %w", vlanName, err)
	}
	vppName := trimCString(dormant.InterfaceName)
	if vppName == "" {
		var err error
		vppName, err = b.readPipeEndNameLocked(vlanName, dormantIdx)
		if err != nil {
			_ = b.setInterfaceTagLocked(dormantIdx, true, trimCString(dormant.Tag))
			return fmt.Errorf("CreateVLAN(%s): %w", vlanName, err)
		}
	}

	baseParentIdx := parentIdx
	if bviMeta, isBVI := b.pipeBVIByLoopIndex(parentIdx); isBVI {
		baseParentIdx = bviMeta.pipeEnd
	}
	b.recordXCVLAN(dormantIdx, xcVLANMeta{
		vlanParent: pair.parent,
		partnerEnd: partnerEnd,
		baseParent: baseParent,
		parentBase: baseParentIdx,
		vlanID:     uint16(spec.VLANID),
	})
	b.recordVLANParent(uint32(dormantIdx), uint32(baseParentIdx))
	b.names.Add(vlanName, uint32(dormantIdx), vppName)
	b.recordXCVLANDeleter(vlanName, dormantIdx)

	if err := b.finishCreateLocked(vlanName, iface.TypeVLAN, dormantIdx); err != nil {
		return err
	}
	if err := b.inheritParentMTU(parentIdx, dormantIdx); err != nil {
		return errors.Join(fmt.Errorf("%s mtu: %w", vlanName, err), b.deleteInterfaceLocked(vlanName))
	}
	if err := b.setAdminUpLocked(vlanName); err != nil {
		return errors.Join(fmt.Errorf("vlan %s: %w", vlanName, err), b.deleteInterfaceLocked(vlanName))
	}
	return nil
}

func (b *vppBackendImpl) setInterfaceTagLocked(idx interface_types.InterfaceIndex, isAdd bool, tag string) error {
	reply := &interfaces.SwInterfaceTagAddDelReply{}
	err := b.ch.SendRequest(&interfaces.SwInterfaceTagAddDel{
		IsAdd:     isAdd,
		SwIfIndex: idx,
		Tag:       tag,
	}).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	return err
}

func xcVLANPartnerTagName(tag string) (string, bool) {
	if name, ours := madeName(tag); ours {
		return name, true
	}
	return strings.CutPrefix(trimCString(tag), pipeBVIPipeTagPrefix)
}

func (b *vppBackendImpl) deleteXCVLANEndLocked(endName string, endIdx interface_types.InterfaceIndex) error {
	meta, ok := b.xcVLANInfo(endIdx)
	if !ok {
		return fmt.Errorf("ifacevpp: missing cross-connect VLAN metadata for %q (index %d)", endName, endIdx)
	}
	partnerName, partnerActive := b.names.lookupName(uint32(b.reportedPipePeer(meta.partnerEnd)))
	if partnerActive && partnerName != "" {
		hadBVI := false
		if bviMeta, hasBVI := b.pipeBVIByEndIndex(endIdx); hasBVI {
			hadBVI = true
			if err := b.teardownPipeBVILocked(bviMeta); err != nil {
				return fmt.Errorf("delete cross-connect VLAN %s: %w", endName, err)
			}
		}
		return b.demoteXCVLANEndLocked(endName, endIdx, hadBVI)
	}
	for _, side := range []interface_types.InterfaceIndex{endIdx, meta.partnerEnd} {
		if bviMeta, hasBVI := b.pipeBVIByEndIndex(side); hasBVI {
			if err := b.teardownPipeBVILocked(bviMeta); err != nil {
				return fmt.Errorf("delete cross-connect VLAN %s: %w", endName, err)
			}
		}
	}
	if err := b.sendPipeDelete(meta.vlanParent); err != nil {
		return fmt.Errorf("delete cross-connect VLAN %s: %w", endName, err)
	}
	b.cleanupXCVLANPipeStateLocked(meta.vlanParent, endIdx, meta.partnerEnd)
	return nil
}

func (b *vppBackendImpl) demoteXCVLANEndLocked(endName string, endIdx interface_types.InterfaceIndex, hadBVI bool) error {
	addrReply := &interfaces.SwInterfaceAddDelAddressReply{}
	err := b.ch.SendRequest(&interfaces.SwInterfaceAddDelAddress{
		SwIfIndex: endIdx,
		IsAdd:     false,
		DelAll:    true,
	}).ReceiveReply(addrReply)
	if err == nil {
		err = api.RetvalToVPPApiError(addrReply.Retval)
	}
	if err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) && !errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
		return fmt.Errorf("demote cross-connect VLAN %s: clear addresses: %w", endName, err)
	}

	for _, isIP6 := range [2]bool{false, true} {
		tbl, err := b.tableOf(endIdx, isIP6)
		if err != nil {
			return fmt.Errorf("demote cross-connect VLAN %s: read table: %w", endName, err)
		}
		if tbl == 0 {
			continue
		}
		if err := b.sendSetInterfaceTable(endName, endIdx, isIP6, 0); err != nil {
			return fmt.Errorf("demote cross-connect VLAN %s: reset table: %w", endName, err)
		}
	}
	b.recordInterfaceTable(endIdx, 0)

	if err := b.setAdminFlagsLocked(endName, endIdx, 0); err != nil {
		return fmt.Errorf("demote cross-connect VLAN %s: set admin down: %w", endName, err)
	}
	tag := vppcomp.InterfaceTag(endName)
	if hadBVI {
		tag = pipeBVIPipeTag(endName)
	}
	if err := b.setInterfaceTagLocked(endIdx, false, tag); err != nil && !errors.Is(err, api.NO_SUCH_ENTRY) {
		return fmt.Errorf("demote cross-connect VLAN %s: clear tag: %w", endName, err)
	}
	if err := b.setInterfaceTagLocked(endIdx, true, dormantXCPeerTag(endName)); err != nil {
		return fmt.Errorf("demote cross-connect VLAN %s: tag dormant: %w", endName, err)
	}
	return nil
}

func (b *vppBackendImpl) cleanupXCVLANPipeStateLocked(
	vlanParent, callerIdx, partnerIdx interface_types.InterfaceIndex,
) {
	b.forgetPipe(vlanParent)
	b.names.release(uint32(vlanParent))
	b.forgetXCVLAN(callerIdx)
	b.recordInterfaceTable(callerIdx, 0)
	if partnerIdx != 0 {
		b.forgetXCVLAN(partnerIdx)
		b.recordInterfaceTable(partnerIdx, 0)
		b.forgetDeleted(partnerIdx, nil)
		b.dad.clearIndex(partnerIdx)
		b.clearMonitorAddresses(partnerIdx)
	}
}

type childXCVLANPipe struct {
	vlanParent interface_types.InterfaceIndex
	ends       [2]interface_types.InterfaceIndex
}

func (b *vppBackendImpl) childXCVLANPipes(baseParent interface_types.InterfaceIndex) []childXCVLANPipe {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	seen := make(map[interface_types.InterfaceIndex]childXCVLANPipe)
	for _, meta := range b.xcVLANs {
		if meta.baseParent != baseParent {
			continue
		}
		if _, exists := seen[meta.vlanParent]; exists {
			continue
		}
		if pair, ok := b.pipes[meta.vlanParent]; ok {
			seen[meta.vlanParent] = childXCVLANPipe{vlanParent: meta.vlanParent, ends: pair.ends}
		}
	}
	out := make([]childXCVLANPipe, 0, len(seen))
	for _, item := range seen {
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, c childXCVLANPipe) int {
		if a.vlanParent < c.vlanParent {
			return -1
		}
		if a.vlanParent > c.vlanParent {
			return 1
		}
		return 0
	})
	return out
}

func (b *vppBackendImpl) deleteChildXCVLANPipesLocked(callerName string, baseParent interface_types.InterfaceIndex) error {
	children := b.childXCVLANPipes(baseParent)
	for _, child := range children {
		var undos []func() error
		restoreChild := func() error {
			errs := make([]error, 0, len(undos))
			for _, fn := range slices.Backward(undos) {
				errs = append(errs, fn())
			}
			return errors.Join(errs...)
		}
		for _, endIdx := range child.ends {
			if bviMeta, hasBVI := b.pipeBVIByEndIndex(endIdx); hasBVI {
				if err := b.teardownPipeBVILocked(bviMeta); err != nil {
					return errors.Join(fmt.Errorf("delete pipe %s: teardown child VLAN BVI %d: %w", callerName, endIdx, err), restoreChild())
				}
			}
			restoreEnd, err := b.releaseInputFeatures(endIdx)
			if err != nil {
				return errors.Join(fmt.Errorf("delete pipe %s: release child VLAN %d features: %w", callerName, endIdx, err), restoreChild())
			}
			undos = append(undos, restoreEnd)
			if endName, ok := b.names.lookupName(uint32(endIdx)); ok && endName != "" {
				removed, hasPair, err := b.removePairLocked(endName, false)
				if err != nil {
					return errors.Join(fmt.Errorf("delete pipe %s: remove child VLAN %q LCP pair: %w", callerName, endName, err), restoreChild())
				}
				if hasPair {
					removedCopy := removed
					undos = append(undos, func() error {
						return b.restorePairLocked(&removedCopy)
					})
				}
			}
		}
		if err := b.sendPipeDelete(child.vlanParent); err != nil {
			return errors.Join(fmt.Errorf("delete pipe %s: delete child VLAN pipe %d: %w", callerName, child.vlanParent, err), restoreChild())
		}
		b.forgetPipe(child.vlanParent)
		b.names.release(uint32(child.vlanParent))
		for _, endIdx := range child.ends {
			b.forgetXCVLAN(endIdx)
			b.recordInterfaceTable(endIdx, 0)
			b.forgetDeleted(endIdx, nil)
			b.dad.clearIndex(endIdx)
			b.clearMonitorAddresses(endIdx)
		}
	}
	return nil
}

// reconstructXCVLANs rebuilds per-VLAN pipe metadata on reconnect from PipeDump
// and the active/dormant Ze tags on pipe sub-interface ends.
func (b *vppBackendImpl) reconstructXCVLANs(details []interfaces.SwInterfaceDetails) {
	b.delMu.Lock()
	snapshot := make([]pipePair, 0, len(b.pipes))
	for _, p := range b.pipes {
		snapshot = append(snapshot, p)
	}
	b.delMu.Unlock()
	if len(snapshot) == 0 {
		return
	}
	tagsByIdx := make(map[interface_types.InterfaceIndex]string, len(details))
	for i := range details {
		tagsByIdx[details[i].SwIfIndex] = trimCString(details[i].Tag)
	}
	for _, p := range snapshot {
		var baseIdxs [2]interface_types.InterfaceIndex
		var vids [2]uint16
		var matchedBaseParent interface_types.InterfaceIndex
		valid := true
		for slot := range 2 {
			tag := tagsByIdx[p.ends[slot]]
			name, isActive := xcVLANPartnerTagName(tag)
			if !isActive {
				name, _ = dormantXCPeerName(tag)
			}
			baseName, vid, ok := splitXCVLANName(name)
			if !ok {
				valid = false
				break
			}
			baseIdx, baseFound := b.names.lookupIndex(baseName)
			if !baseFound {
				valid = false
				break
			}
			baseEndIdx := interface_types.InterfaceIndex(baseIdx)
			if bviMeta, isBVI := b.pipeBVIByLoopIndex(baseEndIdx); isBVI {
				baseEndIdx = bviMeta.pipeEnd
			}
			basePair, isPipe := b.pipeByEnd(baseEndIdx)
			if !isPipe {
				valid = false
				break
			}
			if basePair.parent == p.parent {
				valid = false
				break
			}
			if matchedBaseParent != 0 && matchedBaseParent != basePair.parent {
				valid = false
				break
			}
			matchedBaseParent = basePair.parent
			baseIdxs[slot] = baseEndIdx
			vids[slot] = vid
		}
		if !valid {
			continue
		}
		if vids[0] != vids[1] {
			continue
		}
		b.recordXCVLAN(p.ends[0], xcVLANMeta{
			vlanParent: p.parent,
			partnerEnd: p.ends[1],
			baseParent: matchedBaseParent,
			parentBase: baseIdxs[0],
			vlanID:     vids[0],
		})
		b.recordXCVLAN(p.ends[1], xcVLANMeta{
			vlanParent: p.parent,
			partnerEnd: p.ends[0],
			baseParent: matchedBaseParent,
			parentBase: baseIdxs[1],
			vlanID:     vids[1],
		})
	}
}

func (b *vppBackendImpl) sendPipeDelete(parentIdx interface_types.InterfaceIndex) error {
	reply := &pipe.PipeDeleteReply{}
	if err := b.ch.SendRequest(&pipe.PipeDelete{SwIfIndex: parentIdx}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: PipeDelete(index %d): %w", parentIdx, err)
	}
	if vppErr := api.RetvalToVPPApiError(reply.Retval); vppErr != nil {
		return fmt.Errorf("ifacevpp: PipeDelete(index %d): %w", parentIdx, vppErr)
	}
	return nil
}

func (b *vppBackendImpl) dumpPipes() ([]pipe.PipeDetails, error) {
	ctx := b.ch.SendMultiRequest(&pipe.PipeDump{})
	var out []pipe.PipeDetails
	for {
		details := &pipe.PipeDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: PipeDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *details)
	}
	return out, nil
}

// isPipeDetails reports whether SwInterfaceDetails looks like a VPP pipe
// parent or end interface so callers avoid sending PipeDump when no pipes
// exist.
func isPipeDetails(d *interfaces.SwInterfaceDetails) bool {
	if trimCString(d.InterfaceDevType) == vppDevClassPipe {
		return true
	}
	return strings.HasPrefix(trimCString(d.InterfaceName), "pipe")
}

// isPipeEndDetails reports whether SwInterfaceDetails represents one of a
// VPP pipe pair's sub-interface ends (pipe<N>.0 or pipe<N>.1).
func isPipeEndDetails(d *interfaces.SwInterfaceDetails) bool {
	if d.Type != interface_types.IF_API_TYPE_SUB {
		return false
	}
	return isPipeDetails(d)
}

// pipeMapsForDetails returns the internal pipe parent indices (excluded from
// InterfaceInfo and table bindings) and the end->peer mapping when any pipe
// interface is present in details or tracked by b.
func (b *vppBackendImpl) pipeMapsForDetails(
	details []interfaces.SwInterfaceDetails,
) (parents map[interface_types.InterfaceIndex]bool, peers map[interface_types.InterfaceIndex]interface_types.InterfaceIndex, err error) {
	sawPipe := b.hasPipes()
	if !sawPipe {
		for i := range details {
			if isPipeDetails(&details[i]) {
				sawPipe = true
				break
			}
		}
	}
	if !sawPipe {
		return nil, nil, nil
	}
	dumped, err := b.dumpPipes()
	if err != nil {
		return nil, nil, err
	}
	if len(dumped) == 0 {
		return nil, nil, nil
	}
	parents = make(map[interface_types.InterfaceIndex]bool, len(dumped))
	peers = make(map[interface_types.InterfaceIndex]interface_types.InterfaceIndex, 2*len(dumped))
	for i := range dumped {
		p := dumped[i]
		parents[p.SwIfIndex] = true
		peers[p.PipeSwIfIndex[0]] = p.PipeSwIfIndex[1]
		peers[p.PipeSwIfIndex[1]] = p.PipeSwIfIndex[0]
		b.recordPipe(p.SwIfIndex, p.PipeSwIfIndex[0], p.PipeSwIfIndex[1])
	}
	return parents, peers, nil
}

func (b *vppBackendImpl) fillPipePeerInfo(info *iface.InterfaceInfo, d *interfaces.SwInterfaceDetails) error {
	pipeEndIdx := d.SwIfIndex
	if bviMeta, isPipeBVI := b.pipeBVIByLoopIndex(d.SwIfIndex); isPipeBVI {
		pipeEndIdx = bviMeta.pipeEnd
	}
	if pipeEndIdx == d.SwIfIndex && !isPipeEndDetails(d) {
		// refuse-by-default: guards GetInterface -- non-pipe details without cached pipe metadata carry no peer
		if _, cached := b.pipeByEnd(d.SwIfIndex); !cached {
			return nil
		}
	}
	pair, ok := b.pipeByEnd(pipeEndIdx)
	if !ok {
		dumped, err := b.dumpPipes()
		if err != nil {
			return err
		}
		for i := range dumped {
			p := dumped[i]
			b.recordPipe(p.SwIfIndex, p.PipeSwIfIndex[0], p.PipeSwIfIndex[1])
			if p.PipeSwIfIndex[0] == pipeEndIdx || p.PipeSwIfIndex[1] == pipeEndIdx {
				pair = pipePair{parent: p.SwIfIndex, ends: p.PipeSwIfIndex}
				ok = true
			}
		}
	}
	if !ok {
		return fmt.Errorf("pipe end %q (index %d): VPP PipeDump holds no matching pipe", info.Name, pipeEndIdx)
	}
	if meta, isXCVLAN := b.xcVLANInfo(pipeEndIdx); isXCVLAN {
		info.Type = iface.TypeVLAN
		info.ParentIndex = int(meta.parentBase)
		info.VlanID = int(meta.vlanID)
		info.PeerIndex = int(b.reportedPipePeer(meta.partnerEnd))
		return nil
	}
	peer := pair.ends[0]
	if peer == pipeEndIdx {
		peer = pair.ends[1]
	}
	info.Type = iface.TypeVeth
	info.PeerIndex = int(b.reportedPipePeer(peer))
	info.ParentIndex = 0
	info.VlanID = 0
	return nil
}
