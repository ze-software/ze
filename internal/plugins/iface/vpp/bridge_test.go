package ifacevpp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/pipe"
	"go.fd.io/govpp/binapi/urpf"

	"github.com/ze-software/ze/internal/component/iface"
)

type bridgeFakeBD struct {
	details l2.BridgeDomainDetails
	members map[interface_types.InterfaceIndex]uint8
}

type bridgeFakePipe struct {
	parent interface_types.InterfaceIndex
	ends   [2]interface_types.InterfaceIndex
}

type bridgeFakeChannel struct {
	nextIdx     interface_types.InterfaceIndex
	nextLoopNum int
	links       map[interface_types.InterfaceIndex]*interfaces.SwInterfaceDetails
	pipes       map[interface_types.InterfaceIndex]bridgeFakePipe
	bds         map[uint32]*bridgeFakeBD
	vrfV4       map[interface_types.InterfaceIndex]uint32
	vrfV6       map[interface_types.InterfaceIndex]uint32
	addrs       map[interface_types.InterfaceIndex][]netip.Prefix
	sent        []api.Message
}

var _ api.Channel = (*bridgeFakeChannel)(nil)

func newBridgeFakeChannel() *bridgeFakeChannel {
	return &bridgeFakeChannel{
		nextIdx: 10,
		links:   make(map[interface_types.InterfaceIndex]*interfaces.SwInterfaceDetails),
		pipes:   make(map[interface_types.InterfaceIndex]bridgeFakePipe),
		bds:     make(map[uint32]*bridgeFakeBD),
		vrfV4:   make(map[interface_types.InterfaceIndex]uint32),
		vrfV6:   make(map[interface_types.InterfaceIndex]uint32),
		addrs:   make(map[interface_types.InterfaceIndex][]netip.Prefix),
	}
}

func (c *bridgeFakeChannel) addPipePair(
	parent, end0, end1 interface_types.InterfaceIndex,
	name0, tag0, name1, tag1 string,
	macByte byte,
) {
	c.links[parent] = &interfaces.SwInterfaceDetails{
		SwIfIndex:        parent,
		SupSwIfIndex:     uint32(parent),
		InterfaceName:    fmt.Sprintf("pipe%d", macByte),
		InterfaceDevType: vppDevClassPipe,
		Flags:            interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	}
	c.links[end0] = &interfaces.SwInterfaceDetails{
		SwIfIndex:        end0,
		SupSwIfIndex:     uint32(parent),
		Type:             interface_types.IF_API_TYPE_SUB,
		InterfaceName:    name0,
		InterfaceDevType: vppDevClassPipe,
		Tag:              tag0,
		Flags:            interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
		L2Address:        ethernet_types.MacAddress{0x02, 0xfe, 0x00, 0x00, 0x00, macByte},
	}
	c.links[end1] = &interfaces.SwInterfaceDetails{
		SwIfIndex:        end1,
		SupSwIfIndex:     uint32(parent),
		Type:             interface_types.IF_API_TYPE_SUB,
		InterfaceName:    name1,
		InterfaceDevType: vppDevClassPipe,
		Tag:              tag1,
		Flags:            interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
		L2Address:        ethernet_types.MacAddress{0x02, 0xfe, 0x00, 0x00, 0x00, macByte},
	}
	c.pipes[parent] = bridgeFakePipe{parent: parent, ends: [2]interface_types.InterfaceIndex{end0, end1}}
}

func (c *bridgeFakeChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.sent = append(c.sent, msg)
	return &bridgeFakeReqCtx{ch: c, req: msg}
}

func (c *bridgeFakeChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.sent = append(c.sent, msg)
	rows := make([]api.Message, 0)
	switch req := msg.(type) {
	case *interfaces.SwInterfaceDump:
		idxs := make([]int, 0, len(c.links))
		for idx := range c.links {
			idxs = append(idxs, int(idx))
		}
		slices.Sort(idxs)
		for _, raw := range idxs {
			idx := interface_types.InterfaceIndex(raw)
			if req.SwIfIndex != allSwIfIndex && req.SwIfIndex != idx {
				continue
			}
			cp := *c.links[idx]
			rows = append(rows, &cp)
		}
	case *pipe.PipeDump:
		idxs := make([]int, 0, len(c.pipes))
		for idx := range c.pipes {
			idxs = append(idxs, int(idx))
		}
		slices.Sort(idxs)
		for _, raw := range idxs {
			p := c.pipes[interface_types.InterfaceIndex(raw)]
			rows = append(rows, &pipe.PipeDetails{
				SwIfIndex:     p.parent,
				PipeSwIfIndex: p.ends,
				Instance:      uint32(raw),
			})
		}
	case *ip.IPAddressDump:
		for _, p := range c.addrs[req.SwIfIndex] {
			if p.Addr().Is6() != req.IsIPv6 {
				continue
			}
			a := p.Addr().As4()
			rows = append(rows, &ip.IPAddressDetails{
				SwIfIndex: req.SwIfIndex,
				Prefix: ip_types.AddressWithPrefix{
					Address: ip_types.Address{Af: ip_types.ADDRESS_IP4, Un: ip_types.AddressUnionIP4(a)},
					Len:     uint8(p.Bits()),
				},
			})
		}
	case *l2.BridgeDomainDump:
		ids := make([]uint32, 0, len(c.bds))
		for id := range c.bds {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if req.BdID != uint32(allSwIfIndex) && req.BdID != id {
				continue
			}
			bd := c.bds[id]
			cp := bd.details
			mIdxs := make([]int, 0, len(bd.members))
			for m := range bd.members {
				mIdxs = append(mIdxs, int(m))
			}
			slices.Sort(mIdxs)
			cp.SwIfDetails = make([]l2.BridgeDomainSwIf, 0, len(mIdxs))
			for _, raw := range mIdxs {
				m := interface_types.InterfaceIndex(raw)
				cp.SwIfDetails = append(cp.SwIfDetails, l2.BridgeDomainSwIf{
					SwIfIndex: m,
					Shg:       bd.members[m],
				})
			}
			cp.NSwIfs = uint32(len(cp.SwIfDetails))
			rows = append(rows, &cp)
		}
	case *mpls.MplsInterfaceDump, *urpf.UrpfInterfaceDump, *lcp.LcpItfPairGetV2:
	}
	return &bridgeFakeMultiCtx{rows: rows}
}

func (c *bridgeFakeChannel) SubscribeNotification(_ chan api.Message, _ api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("not implemented")
}
func (c *bridgeFakeChannel) SetReplyTimeout(time.Duration) {}
func (c *bridgeFakeChannel) CheckCompatiblity(...api.Message) error {
	return nil
}
func (c *bridgeFakeChannel) Close() {}

type bridgeFakeReqCtx struct {
	ch  *bridgeFakeChannel
	req api.Message
}

func (r *bridgeFakeReqCtx) ReceiveReply(reply api.Message) error {
	switch req := r.req.(type) {
	case *l2.BridgeDomainAddDelV2:
		rep, ok := reply.(*l2.BridgeDomainAddDelV2Reply)
		if !ok {
			return fmt.Errorf("unexpected reply %T for BridgeDomainAddDelV2", reply)
		}
		if req.IsAdd {
			r.ch.bds[req.BdID] = &bridgeFakeBD{
				details: l2.BridgeDomainDetails{
					BdID:         req.BdID,
					Flood:        req.Flood,
					UuFlood:      req.UuFlood,
					Forward:      req.Forward,
					Learn:        req.Learn,
					BdTag:        req.BdTag,
					BviSwIfIndex: allSwIfIndex,
				},
				members: make(map[interface_types.InterfaceIndex]uint8),
			}
		} else {
			if _, exists := r.ch.bds[req.BdID]; exists {
				delete(r.ch.bds, req.BdID)
			} else {
				rep.Retval = int32(api.NO_SUCH_ENTRY)
			}
		}
	case *interfaces.CreateLoopback:
		rep, ok := reply.(*interfaces.CreateLoopbackReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T for CreateLoopback", reply)
		}
		idx := r.ch.nextIdx
		r.ch.nextIdx++
		loopName := fmt.Sprintf("loop%d", r.ch.nextLoopNum)
		r.ch.nextLoopNum++
		r.ch.links[idx] = &interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    loopName,
			InterfaceDevType: vppDevClassLoopback,
			L2Address:        req.MacAddress,
		}
		rep.SwIfIndex = idx
	case *interfaces.DeleteLoopback:
		delete(r.ch.links, req.SwIfIndex)
	case *pipe.PipeDelete:
		if p, ok := r.ch.pipes[req.SwIfIndex]; ok {
			delete(r.ch.links, p.parent)
			delete(r.ch.links, p.ends[0])
			delete(r.ch.links, p.ends[1])
			delete(r.ch.pipes, req.SwIfIndex)
		}
	case *interfaces.SwInterfaceSetFlags:
		if d, ok := r.ch.links[req.SwIfIndex]; ok {
			d.Flags = req.Flags
		}
	case *interfaces.SwInterfaceTagAddDel:
		d, ok := r.ch.links[req.SwIfIndex]
		if !ok {
			if rep, repOK := reply.(*interfaces.SwInterfaceTagAddDelReply); repOK {
				rep.Retval = int32(api.INVALID_SW_IF_INDEX)
			}
			return nil
		}
		if req.IsAdd {
			d.Tag = req.Tag
		} else if d.Tag == req.Tag {
			d.Tag = ""
		} else if rep, repOK := reply.(*interfaces.SwInterfaceTagAddDelReply); repOK {
			rep.Retval = int32(api.NO_SUCH_ENTRY)
		}
	case *interfaces.SwInterfaceGetTable:
		rep, ok := reply.(*interfaces.SwInterfaceGetTableReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T for SwInterfaceGetTable", reply)
		}
		if req.IsIPv6 {
			rep.VrfID = r.ch.vrfV6[req.SwIfIndex]
		} else {
			rep.VrfID = r.ch.vrfV4[req.SwIfIndex]
		}
	case *interfaces.SwInterfaceSetTable:
		if req.IsIPv6 {
			r.ch.vrfV6[req.SwIfIndex] = req.VrfID
		} else {
			r.ch.vrfV4[req.SwIfIndex] = req.VrfID
		}
	case *interfaces.SwInterfaceAddDelAddress:
		var a [4]byte
		raw := req.Prefix.Address.Un.GetIP4()
		binary.BigEndian.PutUint32(a[:], binary.BigEndian.Uint32(raw[:]))
		pfx := netip.PrefixFrom(netip.AddrFrom4(a), int(req.Prefix.Len))
		if req.IsAdd {
			r.ch.addrs[req.SwIfIndex] = append(r.ch.addrs[req.SwIfIndex], pfx)
		} else {
			r.ch.addrs[req.SwIfIndex] = slices.DeleteFunc(r.ch.addrs[req.SwIfIndex], func(cur netip.Prefix) bool {
				return cur == pfx
			})
		}
	case *l2.SwInterfaceSetL2Bridge:
		rep, ok := reply.(*l2.SwInterfaceSetL2BridgeReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T for SwInterfaceSetL2Bridge", reply)
		}
		bd, ok := r.ch.bds[req.BdID]
		if !ok {
			rep.Retval = int32(api.NO_SUCH_ENTRY)
			return nil
		}
		if req.Enable {
			bd.members[req.RxSwIfIndex] = req.Shg
			if req.PortType == l2.L2_API_PORT_TYPE_BVI {
				bd.details.BviSwIfIndex = req.RxSwIfIndex
			}
		} else {
			delete(bd.members, req.RxSwIfIndex)
			if bd.details.BviSwIfIndex == req.RxSwIfIndex {
				bd.details.BviSwIfIndex = allSwIfIndex
			}
		}
	case *lcp.LcpItfPairGetV2, *interfaces.DeleteSubif:
	}
	return nil
}

type bridgeFakeMultiCtx struct {
	rows []api.Message
	pos  int
}

func (m *bridgeFakeMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.rows) {
		return true, nil
	}
	row := m.rows[m.pos]
	m.pos++
	switch dst := msg.(type) {
	case *interfaces.SwInterfaceDetails:
		src, ok := row.(*interfaces.SwInterfaceDetails)
		if !ok {
			return false, fmt.Errorf("unexpected row %T for SwInterfaceDetails", row)
		}
		*dst = *src
	case *l2.BridgeDomainDetails:
		src, ok := row.(*l2.BridgeDomainDetails)
		if !ok {
			return false, fmt.Errorf("unexpected row %T for BridgeDomainDetails", row)
		}
		*dst = *src
	case *pipe.PipeDetails:
		src, ok := row.(*pipe.PipeDetails)
		if !ok {
			return false, fmt.Errorf("unexpected row %T for PipeDetails", row)
		}
		*dst = *src
	case *ip.IPAddressDetails:
		src, ok := row.(*ip.IPAddressDetails)
		if !ok {
			return false, fmt.Errorf("unexpected row %T for IPAddressDetails", row)
		}
		*dst = *src
	}
	return false, nil
}

func newBridgeTestBackend(ch api.Channel) *vppBackendImpl {
	b := newVPPBackend()
	b.ch = ch
	b.chReady = true
	b.machineIDFn = func() string { return "bridge-test-machine-id" }
	return b
}

func TestVPPBridgeDomainLifecycleAndAdopt(t *testing.T) {
	ch := newBridgeFakeChannel()
	ch.addPipePair(1, 2, 4, "pipe1.0", "ze:xc-a", "pipe1.1", "ze:xc-a-ni", 1)
	ch.addPipePair(5, 6, 8, "pipe2.0", "ze:xc-b", "pipe2.1", "ze:xc-b-ni", 2)
	ch.vrfV4[4] = 11
	ch.vrfV6[4] = 11
	ch.addrs[4] = []netip.Prefix{netip.MustParsePrefix("10.99.0.1/24")}

	b := newBridgeTestBackend(ch)
	if err := b.readNames(); err != nil {
		t.Fatalf("readNames: %v", err)
	}

	if err := b.CreateBridge("br0"); err != nil {
		t.Fatalf("CreateBridge(br0): %v", err)
	}
	if !b.HoldsUnlisted("br0") {
		t.Fatal("HoldsUnlisted(br0) = false after CreateBridge, want true")
	}

	bdID, ok := b.lookupBridgeDomain("br0")
	if !ok {
		t.Fatal("lookupBridgeDomain(br0) = false, want true")
	}
	bd := ch.bds[bdID]
	if bd == nil {
		t.Fatalf("missing fake BD %d", bdID)
	}
	if !bd.details.Learn || !bd.details.Forward || !bd.details.Flood || !bd.details.UuFlood {
		t.Fatalf("BD flags = (learn:%v forward:%v flood:%v uu_flood:%v), want all true",
			bd.details.Learn, bd.details.Forward, bd.details.Flood, bd.details.UuFlood)
	}
	if bd.details.BdTag != "ze:br0" {
		t.Fatalf("BD tag = %q, want %q", bd.details.BdTag, "ze:br0")
	}
	bviIdx := bd.details.BviSwIfIndex
	if bviIdx == 0 || bviIdx == allSwIfIndex {
		t.Fatalf("BviSwIfIndex = %d, want valid loopback index", bviIdx)
	}
	derivedMAC := deriveLoopbackMAC("bridge-test-machine-id", "br0")
	wantMAC := net.HardwareAddr(derivedMAC[:]).String()

	if err := b.BridgeAddPort("br0", "xc-a"); err != nil {
		t.Fatalf("BridgeAddPort(br0, xc-a): %v", err)
	}
	if err := b.BridgeAddPort("br0", "xc-b"); err != nil {
		t.Fatalf("BridgeAddPort(br0, xc-b): %v", err)
	}

	// Promoting partner xc-a-ni wraps pipe1.1 in a private BD+BVI holding VRF 11 and 10.99.0.1/24.
	aniMeta, aniOK := b.pipeBVIByName("xc-a-ni")
	if !aniOK {
		t.Fatal("BridgeAddPort(br0, xc-a) did not promote partner xc-a-ni to a pipe BVI")
	}
	if ch.vrfV4[aniMeta.bviIdx] != 11 || ch.vrfV4[aniMeta.pipeEnd] != 0 {
		t.Fatalf("xc-a-ni VRF migration = (bvi:%d pipeEnd:%d), want (11, 0)", ch.vrfV4[aniMeta.bviIdx], ch.vrfV4[aniMeta.pipeEnd])
	}
	if !slices.Equal(ch.addrs[aniMeta.bviIdx], []netip.Prefix{netip.MustParsePrefix("10.99.0.1/24")}) {
		t.Fatalf("xc-a-ni BVI addrs = %v, want [10.99.0.1/24]", ch.addrs[aniMeta.bviIdx])
	}

	listed, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	byName := make(map[string]iface.InterfaceInfo, len(listed))
	for i := range listed {
		byName[listed[i].Name] = listed[i]
	}
	brInfo, hasBr := byName["br0"]
	if !hasBr || brInfo.Type != iface.TypeBridge {
		t.Fatalf("ListInterfaces br0 = %+v (found=%v), want TypeBridge", brInfo, hasBr)
	}
	if brInfo.MAC != wantMAC {
		t.Fatalf("ListInterfaces br0 MAC = %q, want %q", brInfo.MAC, wantMAC)
	}
	if byName["xc-a"].MasterIndex != int(bviIdx) {
		t.Fatalf("ListInterfaces xc-a MasterIndex = %d, want %d", byName["xc-a"].MasterIndex, bviIdx)
	}
	if byName["xc-b"].MasterIndex != int(bviIdx) {
		t.Fatalf("ListInterfaces xc-b MasterIndex = %d, want %d", byName["xc-b"].MasterIndex, bviIdx)
	}
	if byName["xc-a-ni"].Type != iface.TypeVeth || byName["xc-a-ni"].PeerIndex != 2 {
		t.Fatalf("ListInterfaces xc-a-ni = %+v, want TypeVeth PeerIndex=2", byName["xc-a-ni"])
	}
	if byName["xc-a"].PeerIndex != int(aniMeta.bviIdx) {
		t.Fatalf("ListInterfaces xc-a PeerIndex = %d, want wrapped partner %d", byName["xc-a"].PeerIndex, aniMeta.bviIdx)
	}

	gotBr, err := b.GetInterface("br0")
	if err != nil || gotBr.Type != iface.TypeBridge {
		t.Fatalf("GetInterface(br0) = %+v, err=%v; want TypeBridge", gotBr, err)
	}
	gotLinkBr, err := b.GetLink("br0")
	if err != nil || gotLinkBr.Type != iface.TypeBridge {
		t.Fatalf("GetLink(br0) = %+v, err=%v; want TypeBridge", gotLinkBr, err)
	}
	gotXCA, err := b.GetInterface("xc-a")
	if err != nil || gotXCA.MasterIndex != int(bviIdx) {
		t.Fatalf("GetInterface(xc-a) = %+v, err=%v; want MasterIndex=%d", gotXCA, err, bviIdx)
	}
	gotXCANI, err := b.GetLink("xc-a-ni")
	if err != nil || gotXCANI.Type != iface.TypeVeth || gotXCANI.PeerIndex != 2 {
		t.Fatalf("GetLink(xc-a-ni) = %+v, err=%v; want TypeVeth PeerIndex=2", gotXCANI, err)
	}

	// Reconnect adoption reconstructs both br0 and ze-xc-bvi:* wrappers without
	// creating duplicate loopbacks or bridge domains.
	ch.sent = nil
	b2 := newBridgeTestBackend(ch)
	if err := b2.readNames(); err != nil {
		t.Fatalf("b2 readNames: %v", err)
	}
	if !b2.HoldsUnlisted("br0") || !b2.isBridgeBVI(bviIdx) {
		t.Fatalf("adopted backend did not reconstruct br0 / BVI %d", bviIdx)
	}
	if _, adoptedANI := b2.pipeBVIByName("xc-a-ni"); !adoptedANI {
		t.Fatal("adopted backend did not reconstruct pipe BVI xc-a-ni")
	}
	if err := b2.CreateBridge("br0"); !errors.Is(err, iface.ErrInterfaceExists) {
		t.Fatalf("b2.CreateBridge(br0) = %v, want iface.ErrInterfaceExists", err)
	}
	for _, msg := range ch.sent {
		switch msg.(type) {
		case *l2.BridgeDomainAddDelV2, *interfaces.CreateLoopback:
			t.Fatalf("reconnect sent unexpected mutation %T", msg)
		}
	}
	adoptedBr, err := b2.GetInterface("br0")
	if err != nil || adoptedBr.Type != iface.TypeBridge {
		t.Fatalf("b2.GetInterface(br0) = %+v, err=%v; want TypeBridge", adoptedBr, err)
	}
	adoptedXCB, err := b2.GetLink("xc-b")
	if err != nil || adoptedXCB.MasterIndex != int(bviIdx) {
		t.Fatalf("b2.GetLink(xc-b) = %+v, err=%v; want MasterIndex=%d", adoptedXCB, err, bviIdx)
	}

	// VRF table creator binds bridge BVI into the instance VRF.
	creator := &vppTableCreator{
		b:           b2,
		mainTableID: 0,
		tableOf: func(name string) uint32 {
			if name == "br-blue" {
				return 12
			}
			return 0
		},
	}
	if err := creator.CreateBridge("br-blue"); err != nil {
		t.Fatalf("vppTableCreator.CreateBridge(br-blue): %v", err)
	}
	blueBDID, ok := b2.lookupBridgeDomain("br-blue")
	if !ok {
		t.Fatal("missing br-blue bridge domain")
	}
	blueBVI := ch.bds[blueBDID].details.BviSwIfIndex
	if ch.vrfV4[blueBVI] != 12 || ch.vrfV6[blueBVI] != 12 {
		t.Fatalf("br-blue VRF tables = (v4:%d v6:%d), want (12, 12)", ch.vrfV4[blueBVI], ch.vrfV6[blueBVI])
	}

	// Detach one port, delete br0, and delete pipe xca (which tears down xc-a-ni private BD+BVI too).
	if err := b2.BridgeDelPort("xc-a"); err != nil {
		t.Fatalf("BridgeDelPort(xc-a): %v", err)
	}
	if _, stillInBD := ch.bds[bdID].members[2]; stillInBD {
		t.Fatal("xc-a still attached to BD after BridgeDelPort")
	}
	if err := b2.DeleteInterface("br0"); err != nil {
		t.Fatalf("DeleteInterface(br0): %v", err)
	}
	if b2.HoldsUnlisted("br0") {
		t.Fatal("HoldsUnlisted(br0) = true after DeleteInterface, want false")
	}
	if _, exists := ch.bds[bdID]; exists {
		t.Fatalf("BD %d still present in fake VPP after DeleteInterface(br0)", bdID)
	}
	if _, exists := ch.links[bviIdx]; exists {
		t.Fatalf("BVI loopback %d still present in fake VPP after DeleteInterface(br0)", bviIdx)
	}
	if err := b2.DeleteInterface("xc-a-ni"); err != nil {
		t.Fatalf("DeleteInterface(xc-a-ni): %v", err)
	}
	if _, stillWrapped := b2.pipeBVIByName("xc-a-ni"); stillWrapped {
		t.Fatal("pipe BVI xc-a-ni still present after DeleteInterface")
	}
	if _, exists := ch.bds[aniMeta.bdID]; exists {
		t.Fatalf("private pipe-BVI BD %d still present after DeleteInterface", aniMeta.bdID)
	}
}
