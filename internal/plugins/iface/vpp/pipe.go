// Design: docs/research/vpp-deployment-reference.md -- VPP pipe backend for cross-connect pairs
// Overview: ifacevpp.go -- vppBackendImpl
// Related: vrf.go -- vppTableCreator.CreateVeth binds both ends before addresses
// Related: query.go -- pipeMapsForDetails maps ends to TypeVeth and PeerIndex
// Related: kept.go -- adoptKept restores pipe deleters on reconnect

package ifacevpp

import (
	"errors"
	"fmt"
	"strings"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/component/iface"
)

const vppDevClassPipe = "Pipe"

// pipePair tracks the hardware parent (pipe<N>) and two sub-interface ends
// (pipe<N>.0, pipe<N>.1) of a VPP pipe instance under backendState.delMu.
type pipePair struct {
	parent interface_types.InterfaceIndex
	ends   [2]interface_types.InterfaceIndex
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

	reply := &pipe.PipeCreateReply{}
	req := &pipe.PipeCreate{IsSpecified: false, UserInstance: 0}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: PipeCreate(%q, %q): %w", name, peerName, err)
	}
	if vppErr := api.RetvalToVPPApiError(reply.Retval); vppErr != nil {
		return fmt.Errorf("ifacevpp: PipeCreate(%q, %q): %w", name, peerName, vppErr)
	}

	parentIdx := reply.SwIfIndex
	end0 := reply.PipeSwIfIndex[0]
	end1 := reply.PipeSwIfIndex[1]
	if parentIdx == 0 {
		return fmt.Errorf("ifacevpp: PipeCreate(%q, %q): missing parent sw_if_index", name, peerName)
	}
	if end0 == 0 {
		_ = b.sendPipeDelete(parentIdx)
		return fmt.Errorf("ifacevpp: PipeCreate(%q, %q): missing end0 sw_if_index", name, peerName)
	}
	if end1 == 0 {
		_ = b.sendPipeDelete(parentIdx)
		return fmt.Errorf("ifacevpp: PipeCreate(%q, %q): missing end1 sw_if_index", name, peerName)
	}

	if err := b.setAdminFlagsLocked("PipeCreate-parent", parentIdx, interface_types.IF_STATUS_API_FLAG_ADMIN_UP); err != nil {
		return errors.Join(err, b.sendPipeDelete(parentIdx))
	}

	vppName0, err := b.readPipeEndNameLocked(name, end0)
	if err != nil {
		return errors.Join(err, b.sendPipeDelete(parentIdx))
	}
	vppName1, err := b.readPipeEndNameLocked(peerName, end1)
	if err != nil {
		return errors.Join(err, b.sendPipeDelete(parentIdx))
	}

	b.names.Add(name, uint32(end0), vppName0)
	b.names.Add(peerName, uint32(end1), vppName1)
	b.recordPipe(parentIdx, end0, end1)
	b.recordPipeDeleterForEnd(name, peerName, parentIdx, end0, end1)
	b.recordPipeDeleterForEnd(peerName, name, parentIdx, end1, end0)

	if err := b.finishCreateLocked(name, iface.TypeVeth, end0); err != nil {
		b.cleanupPartnerPipeStateLocked(peerName, parentIdx, end1)
		return err
	}
	if err := b.finishCreateLocked(peerName, iface.TypeVeth, end1); err != nil {
		b.cleanupPartnerPipeStateLocked(name, parentIdx, end0)
		return err
	}
	return nil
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
		if verified != endIdx {
			return fmt.Errorf("ifacevpp: pipe end %q moved from index %d to %d", endName, endIdx, verified)
		}
		return on.deletePipeLocked(endName, partnerName, parentIdx, partnerIdx)
	})
}

func (b *vppBackendImpl) deletePipeLocked(
	callerName, partnerName string,
	parentIdx, partnerIdx interface_types.InterfaceIndex,
) error {
	restorePartner, err := b.releaseInputFeatures(partnerIdx)
	if err != nil {
		return fmt.Errorf("delete pipe %s: release partner features: %w", callerName, err)
	}
	if err := b.sendPipeDelete(parentIdx); err != nil {
		return errors.Join(fmt.Errorf("delete pipe %s: %w", callerName, err), restorePartner())
	}
	b.cleanupPartnerPipeStateLocked(partnerName, parentIdx, partnerIdx)
	return nil
}

func (b *vppBackendImpl) cleanupPartnerPipeStateLocked(
	partnerName string,
	parentIdx, partnerIdx interface_types.InterfaceIndex,
) {
	b.forgetPipe(parentIdx)
	b.names.release(uint32(parentIdx))
	if partnerIdx != 0 {
		b.forgetDeleted(partnerIdx, nil)
		b.dad.clearIndex(partnerIdx)
		b.clearMonitorAddresses(partnerIdx)
		if partnerName != "" {
			b.delMu.Lock()
			delete(b.made, partnerName)
			delete(b.deleters, partnerName)
			b.delMu.Unlock()
		}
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
	if !isPipeEndDetails(d) {
		// refuse-by-default: guards GetInterface -- non-pipe details without cached pipe metadata carry no peer
		if _, cached := b.pipeByEnd(d.SwIfIndex); !cached {
			return nil
		}
	}
	pair, ok := b.pipeByEnd(d.SwIfIndex)
	if !ok {
		dumped, err := b.dumpPipes()
		if err != nil {
			return err
		}
		for i := range dumped {
			p := dumped[i]
			b.recordPipe(p.SwIfIndex, p.PipeSwIfIndex[0], p.PipeSwIfIndex[1])
			if p.PipeSwIfIndex[0] == d.SwIfIndex || p.PipeSwIfIndex[1] == d.SwIfIndex {
				pair = pipePair{parent: p.SwIfIndex, ends: p.PipeSwIfIndex}
				ok = true
			}
		}
	}
	if !ok {
		return fmt.Errorf("pipe end %q (index %d): VPP PipeDump holds no matching pipe", info.Name, d.SwIfIndex)
	}
	peer := pair.ends[0]
	if peer == d.SwIfIndex {
		peer = pair.ends[1]
	}
	info.Type = iface.TypeVeth
	info.PeerIndex = int(peer)
	info.ParentIndex = 0
	info.VlanID = 0
	return nil
}
