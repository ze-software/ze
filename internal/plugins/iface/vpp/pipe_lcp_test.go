// Design: docs/research/vpp-deployment-reference.md -- VPP cross-connect pipe BVI + LCP TAP unit tests

package ifacevpp

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

type pipeLCPFakeChannel struct {
	*bridgeFakeChannel
	nextPipeInst uint32
	defaultNetns string
	pairs        map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails
	devices      map[string]int
	lcpRequests  []*lcp.LcpItfPairAddDel
}

func newPipeLCPFakeChannel(t *testing.T) (*pipeLCPFakeChannel, *vppBackendImpl) {
	t.Helper()
	withLCPSettings(t, vppcomp.LCPSettings{Enabled: true, AutoSubint: true})

	ch := &pipeLCPFakeChannel{
		bridgeFakeChannel: newBridgeFakeChannel(),
		nextPipeInst:      1,
		pairs:             make(map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails),
		devices:           make(map[string]int),
	}
	ch.links[0] = &interfaces.SwInterfaceDetails{SwIfIndex: 0, SupSwIfIndex: 0, InterfaceName: "local0"}

	stream, look, open, write, sync, method := newLCPQueryStream, lookHostDevice, openHostNetns, writeHostSetting, syncLCPPairs, getActiveVPPStartMethod
	t.Cleanup(func() {
		newLCPQueryStream, lookHostDevice, openHostNetns, writeHostSetting = stream, look, open, write
		syncLCPPairs, getActiveVPPStartMethod = sync, method
	})
	newLCPQueryStream = func(ctx context.Context) (api.Stream, error) {
		return &pipeLCPStream{lcpQueryStream: &lcpQueryStream{ctx: ctx}, ch: ch}, nil
	}
	lookHostDevice = func(_, name string) (int, bool, error) {
		idx, ok := ch.devices[name]
		return idx, ok, nil
	}
	openHostNetns = func(string) error { return nil }
	writeHostSetting = func(_, _, _, _ string) error { return nil }
	syncLCPPairs = func(context.Context) error { return nil }
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }

	return ch, newPipeLCPBackend(ch)
}

func newPipeLCPBackend(ch *pipeLCPFakeChannel) *vppBackendImpl {
	b := &vppBackendImpl{
		ch:           ch,
		backendState: &backendState{names: newNameMap()},
	}
	b.populate.Do(func() {})
	return b
}

func (c *pipeLCPFakeChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.sent = append(c.sent, msg)
	switch req := msg.(type) {
	case *pipe.PipeCreate:
		inst := c.nextPipeInst
		if req.IsSpecified {
			inst = req.UserInstance
		} else {
			c.nextPipeInst++
		}
		if inst >= c.nextPipeInst {
			c.nextPipeInst = inst + 1
		}
		parentIdx := c.nextIdx
		end0Idx := c.nextIdx + 1
		end1Idx := c.nextIdx + 2
		c.nextIdx += 3
		parentName := "pipe" + strconv.FormatUint(uint64(inst), 10)
		c.links[parentIdx] = &interfaces.SwInterfaceDetails{
			SwIfIndex:        parentIdx,
			SupSwIfIndex:     uint32(parentIdx),
			Type:             interface_types.IF_API_TYPE_HARDWARE,
			InterfaceName:    parentName,
			InterfaceDevType: vppDevClassPipe,
		}
		c.links[end0Idx] = &interfaces.SwInterfaceDetails{
			SwIfIndex:        end0Idx,
			SupSwIfIndex:     uint32(parentIdx),
			SubID:            0,
			Type:             interface_types.IF_API_TYPE_SUB,
			InterfaceName:    parentName + ".0",
			InterfaceDevType: vppDevClassPipe,
			L2Address:        ethernet_types.MacAddress{0x02, 0xfe, 0x00, 0x00, 0x00, byte(inst)},
		}
		c.links[end1Idx] = &interfaces.SwInterfaceDetails{
			SwIfIndex:        end1Idx,
			SupSwIfIndex:     uint32(parentIdx),
			SubID:            1,
			Type:             interface_types.IF_API_TYPE_SUB,
			InterfaceName:    parentName + ".1",
			InterfaceDevType: vppDevClassPipe,
			L2Address:        ethernet_types.MacAddress{0x02, 0xfe, 0x00, 0x00, 0x00, byte(inst)},
		}
		c.pipes[parentIdx] = bridgeFakePipe{parent: parentIdx, ends: [2]interface_types.InterfaceIndex{end0Idx, end1Idx}}
		return &pipeReqCtx{reply: &pipe.PipeCreateReply{
			SwIfIndex:     parentIdx,
			PipeSwIfIndex: [2]interface_types.InterfaceIndex{end0Idx, end1Idx},
		}}
	case *interfaces.HwInterfaceSetMtu:
		return &pipeReqCtx{reply: &interfaces.HwInterfaceSetMtuReply{}}
	case *interfaces.SwInterfaceSetMtu:
		if d, ok := c.links[req.SwIfIndex]; ok {
			d.Mtu = slices.Clone(req.Mtu)
		}
		return &pipeReqCtx{reply: &interfaces.SwInterfaceSetMtuReply{}}
	case *interfaces.SwInterfaceSetMacAddress:
		if d, ok := c.links[req.SwIfIndex]; ok {
			d.L2Address = req.MacAddress
		}
		return &pipeReqCtx{reply: &interfaces.SwInterfaceSetMacAddressReply{}}
	case *lcp.LcpDefaultNsGet:
		return &lcpDefaultNsReqCtx{netns: c.defaultNetns}
	case *lcp.LcpItfPairAddDel:
		cp := *req
		c.lcpRequests = append(c.lcpRequests, &cp)
		if req.IsAdd {
			details, ok := c.links[req.SwIfIndex]
			if !ok {
				return &pipeReqCtx{reply: &lcp.LcpItfPairAddDelReply{Retval: int32(api.INVALID_SW_IF_INDEX)}}
			}
			// Real VPP v26.06 crashes if LCP pairs a pipe IF_API_TYPE_SUB directly.
			if details.InterfaceDevType == vppDevClassPipe {
				return &pipeReqCtx{reply: &lcp.LcpItfPairAddDelReply{Retval: int32(api.INVALID_ARGUMENT)}}
			}
			linuxIdx := 200 + int(req.SwIfIndex)
			c.pairs[req.SwIfIndex] = lcp.LcpItfPairDetails{
				PhySwIfIndex:  req.SwIfIndex,
				HostSwIfIndex: req.SwIfIndex + 100,
				VifIndex:      uint32(linuxIdx),
				HostIfName:    req.HostIfName,
				HostIfType:    req.HostIfType,
				Netns:         req.Netns,
			}
			c.devices[req.HostIfName] = linuxIdx
		} else {
			if pair, ok := c.pairs[req.SwIfIndex]; ok {
				delete(c.pairs, req.SwIfIndex)
				delete(c.devices, pair.HostIfName)
			}
		}
		return &pipeReqCtx{reply: &lcp.LcpItfPairAddDelReply{}}
	}
	return c.bridgeFakeChannel.SendRequest(msg)
}

func (c *pipeLCPFakeChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if req, isLCP := msg.(*lcp.LcpItfPairGetV2); isLCP {
		c.sent = append(c.sent, msg)
		var rows []api.Message
		if req.SwIfIndex == allSwIfIndex {
			for _, idx := range slices.Sorted(maps.Keys(c.pairs)) {
				cp := c.pairs[idx]
				rows = append(rows, &cp)
			}
		} else if pair, ok := c.pairs[req.SwIfIndex]; ok {
			cp := pair
			rows = append(rows, &cp)
		}
		return &bridgeFakeMultiCtx{rows: rows}
	}
	return c.bridgeFakeChannel.SendMultiRequest(msg)
}

type lcpDefaultNsReqCtx struct{ netns string }

func (r *lcpDefaultNsReqCtx) ReceiveReply(msg api.Message) error {
	dst, ok := msg.(*lcp.LcpDefaultNsGetReply)
	if !ok {
		return errors.New("unexpected lcp default ns reply type")
	}
	dst.Netns = r.netns
	return nil
}

type pipeLCPStream struct {
	*lcpQueryStream
	ch *pipeLCPFakeChannel
}

func (s *pipeLCPStream) SendMsg(msg api.Message) error {
	req, ok := msg.(*lcp.LcpItfPairGetV2)
	if !ok {
		return errors.New("unexpected stream message type")
	}
	s.messages, s.received = nil, 0
	if req.SwIfIndex == allSwIfIndex {
		for _, index := range slices.Sorted(maps.Keys(s.ch.pairs)) {
			details := s.ch.pairs[index]
			s.messages = append(s.messages, &details)
		}
		s.messages = append(s.messages, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
		return nil
	}
	details, paired := s.ch.pairs[req.SwIfIndex]
	if !paired {
		s.messages = []api.Message{&lcp.LcpItfPairGetV2Reply{Retval: int32(api.INVALID_SW_IF_INDEX), Cursor: ^uint32(0)}}
		return nil
	}
	s.messages = []api.Message{&details, validLCPReply()}
	return nil
}

// VALIDATES: spec-vrf-vpp-advanced Phase 5 (AC-4): EnsureHostSide promotes
// cross-connect pipe ports and per-VLAN cross-connect pipe ends to BVI
// loopbacks before requesting LCP TAPs, keeps CreateVLAN/dormant-partner
// promotion working when the base or partner end is BVI-promoted, adopts BVI
// pipe pairs across reconnect (kept.go), and refuses direct LCP pairing on a
// raw bridged pipe end without calling lcp_itf_pair_add_del on IF_API_TYPE_SUB.
// PREVENTS: calling lcp_itf_pair_add_del on raw pipe sub-interfaces (which
// crashes VPP v26.06), duplicate VLAN pipes when a partner is LCP-paired, or
// failing reload/teardown of BVI-promoted cross-connect ports and VLANs.
func TestVPPPipeCrossConnectLCPBVIPromotionAndLifecycle(t *testing.T) {
	ch, b := newPipeLCPFakeChannel(t)

	require.NoError(t, b.CreateVeth("xc-a", "xc-b"))

	resA, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-a", Configured: "xc-a", HostName: "xc-a", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err)
	assert.Equal(t, iface.HostSideOwnNamespace, resA.Place)
	assert.Equal(t, "xc-a", resA.HostName)

	resB, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-b", Configured: "xc-b", HostName: "xc-b", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err)
	assert.Equal(t, iface.HostSideOwnNamespace, resB.Place)
	assert.Equal(t, "xc-b", resB.HostName)

	metaA, okA := b.pipeBVIByName("xc-a")
	metaB, okB := b.pipeBVIByName("xc-b")
	require.True(t, okA)
	require.True(t, okB)
	assert.Equal(t, metaA.bviIdx, ch.pairs[metaA.bviIdx].PhySwIfIndex)
	assert.Equal(t, metaB.bviIdx, ch.pairs[metaB.bviIdx].PhySwIfIndex)
	for _, req := range ch.lcpRequests {
		assert.NotEqual(t, vppDevClassPipe, ch.links[req.SwIfIndex].InterfaceDevType,
			"lcp_itf_pair_add_del must target BVI loopback, never raw pipe end")
	}

	// Reload adding per-VLAN cross-connect pipes on BVI-promoted base ports.
	require.NoError(t, b.CreateVLAN(iface.VLANSpec{Parent: "xc-a", VLANID: 10}))
	resA10, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-a.10", Configured: "xc-a.10", HostName: "xc-a.10", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err)
	assert.Equal(t, "xc-a.10", resA10.HostName)
	_, okA10 := b.pipeBVIByName("xc-a.10")
	require.True(t, okA10)

	// Adding partner VLAN end while xc-a.10 is BVI-promoted promotes the dormant end cleanly.
	pipeCountBeforePartner := len(ch.pipes)
	require.NoError(t, b.CreateVLAN(iface.VLANSpec{Parent: "xc-b", VLANID: 10}))
	assert.Equal(t, pipeCountBeforePartner, len(ch.pipes), "partner VLAN must promote dormant end, not allocate new pipe")
	resB10, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-b.10", Configured: "xc-b.10", HostName: "xc-b.10", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err)
	assert.Equal(t, "xc-b.10", resB10.HostName)
	_, okB10 := b.pipeBVIByName("xc-b.10")
	require.True(t, okB10)

	// Reconnect adoption reconstructs BVIs and partner links, and deleting one VLAN end leaves partner active.
	b2 := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	require.NoError(t, b2.populateNameMap())
	_, adoptedA := b2.pipeBVIByName("xc-a")
	_, adoptedB := b2.pipeBVIByName("xc-b")
	metaA10, adoptedA10 := b2.pipeBVIByName("xc-a.10")
	_, adoptedB10 := b2.pipeBVIByName("xc-b.10")
	assert.True(t, adoptedA && adoptedB && adoptedA10 && adoptedB10)

	require.NoError(t, b2.DeleteInterface("xc-a.10"))
	assert.Equal(t, pipeCountBeforePartner, len(ch.pipes), "deleting first VLAN end must demote only that end while partner stays active")
	assert.Equal(t, dormantXCPeerTag("xc-a.10"), ch.links[metaA10.pipeEnd].Tag, "demoting a BVI-wrapped VLAN end must replace pipeBVIPipeTag with dormant tag")
	_, keptA10 := b2.xcVLANInfo(metaA10.pipeEnd)
	assert.True(t, keptA10, "demoted BVI-wrapped VLAN end must keep xcVLAN metadata")
	b2.delMu.Lock()
	_, hasMadeA10 := b2.made["xc-a.10"]
	_, hasDeleterA10 := b2.deleters["xc-a.10"]
	b2.delMu.Unlock()
	assert.False(t, hasMadeA10, "evictDemotedXCVLANLocked must remove demoted BVI-wrapped VLAN end from made map")
	assert.False(t, hasDeleterA10, "evictDemotedXCVLANLocked must remove demoted BVI-wrapped VLAN end from deleters map")
	_, stillActiveB10 := b2.names.lookupIndex("xc-b.10")
	assert.True(t, stillActiveB10)

	// Re-adding xc-a.10 promotes the dormant end without allocating a second pipe.
	require.NoError(t, b2.CreateVLAN(iface.VLANSpec{Parent: "xc-a", VLANID: 10}))
	assert.Equal(t, pipeCountBeforePartner, len(ch.pipes), "re-adding demoted BVI-wrapped VLAN end must promote dormant pipe")
	require.NoError(t, b2.DeleteInterface("xc-a.10"))
	assert.Equal(t, pipeCountBeforePartner, len(ch.pipes), "second single-end delete still keeps partner pipe alive")

	require.NoError(t, b2.DeleteInterface("xc-b.10"))
	assert.Equal(t, 1, len(ch.pipes), "deleting second VLAN end deletes VLAN pipe")

	require.NoError(t, b2.DeleteInterface("xc-a"))
	assert.Empty(t, ch.pipes)
	assert.Empty(t, ch.pairs)
}

func TestVPPPipeEnsureHostSideRefusesRawBridgedPipe(t *testing.T) {
	ch, b := newPipeLCPFakeChannel(t)

	require.NoError(t, b.CreateVeth("xc-a", "xc-b"))
	require.NoError(t, b.CreateBridge("br0"))
	require.NoError(t, b.BridgeAddPort("br0", "xc-a"))

	ch.lcpRequests = nil
	res, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-a", Configured: "xc-a", HostName: "xc-a", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err) // HostSideTunnel records a host-side fault instead of failing apply
	assert.Equal(t, iface.HostSideNone, res.Place)
	assert.Empty(t, ch.lcpRequests, "must never call lcp_itf_pair_add_del on raw bridged pipe end")
}

// VALIDATES: spec-vrf-vpp-advanced Phase 5 (AC-4): when vpp.lcp.netns is empty
// and VPP reports an unreachable default LCP namespace (via lcp_default_ns_get),
// makePair uses currentPairPlace rather than falling through to processPlace(),
// emits zero lcp_itf_pair_add_del calls for HostSideTunnel, and records a fault.
func TestMakePairDefaultNetnsUnreachableDoesNotFallThroughToProcessPlace(t *testing.T) {
	ch, b := newPipeLCPFakeChannel(t)
	withLCPSettings(t, vppcomp.LCPSettings{Enabled: true, Netns: "", AutoSubint: true})
	ch.defaultNetns = "dataplane"
	openHostNetns = func(string) error { return errors.New("no such file or directory") }

	require.NoError(t, b.PrepareHostSides())
	require.NoError(t, b.CreateVeth("xc-a", "xc-b"))
	ch.lcpRequests = nil

	res, err := b.EnsureHostSide(iface.HostSideRequest{
		Interface: "xc-a", Configured: "xc-a", HostName: "xc-a", Kind: iface.HostSideTunnel,
	})
	require.NoError(t, err)
	assert.Equal(t, iface.HostSideNone, res.Place)
	assert.Empty(t, ch.lcpRequests, "unreachable default LCP namespace must not issue lcp_itf_pair_add_del for HostSideTunnel")
	_, okBVI := b.pipeBVIByName("xc-a")
	assert.True(t, okBVI, "pipe end is promoted to BVI even when default LCP namespace is unreachable")
	faults := b.hostSides.sortedFaults()
	require.Len(t, faults, 1)
	assert.Contains(t, faults[0].cause.Error(), "dataplane")
}
