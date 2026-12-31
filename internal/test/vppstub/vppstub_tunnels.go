// Design: docs/functional-tests.md -- VPP stub GRE, VXLAN, WireGuard, SPAN, LCP, and vlib state.
// Related: cmd_vpp_stub.go -- dispatches tunnel, WireGuard, SPAN, and LCP RPCs.
// Related: cmd_vpp_stub_interfaces.go -- registers synthetic sw_if_index entries.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/plugins/gre/gre.api,
// src/vnet/vxlan/vxlan.api, src/plugins/wireguard/wireguard.api,
// src/vnet/span/span.api, src/plugins/linux-cp/lcp.api, and src/vlib/vlib.api.

package vppstub

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/span"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppStubTunnelsMax            = 4096
	vppStubWireguardPeerHeader   = 67
	vppStubWireguardPrefixSize   = 18
	vppStubDefaultLCPNetns       = "dataplane"
	vppStubWireguardDefaultVif   = 100
	vppStubDefaultNodeNextOffset = 10
)

type vppStubSpanKey struct {
	from interface_types.InterfaceIndex
	to   interface_types.InterfaceIndex
	isL2 bool
}

type vppStubVXLANRecord struct {
	swIfIndex interface_types.InterfaceIndex
	instance  uint32
	vni       uint32
	details   vxlan.VxlanTunnelV2Details
}

// vppStubTunnelTable retains GRE, VXLAN, WireGuard, SPAN, LCP, and vlib next-node
// state for the VPP stub. Its zero value is ready for use. Safe for concurrent use.
type vppStubTunnelTable struct {
	mu           sync.Mutex
	gres         map[interface_types.InterfaceIndex]gre.GreTunnel
	vxlans       map[interface_types.InterfaceIndex]vppStubVXLANRecord
	wgIfaces     map[interface_types.InterfaceIndex]wireguard.WireguardInterface
	wgPeers      map[uint32]wireguard.WireguardPeer
	nextPeerIdx  uint32
	spans        map[vppStubSpanKey]span.SpanState
	lcpPairs     map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails
	defaultNetns string
	nodeNexts    map[string]uint32
	nextNodeIdx  uint32
}

func (table *vppStubTunnelTable) clearInterface(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	delete(table.gres, swIfIndex)
	delete(table.vxlans, swIfIndex)
	delete(table.wgIfaces, swIfIndex)
	for peerIdx, peer := range table.wgPeers {
		if peer.SwIfIndex == swIfIndex {
			delete(table.wgPeers, peerIdx)
		}
	}
	for key := range table.spans {
		if key.from == swIfIndex || key.to == swIfIndex {
			delete(table.spans, key)
		}
	}
	delete(table.lcpPairs, swIfIndex)
}

func (table *vppStubTunnelTable) mutate(
	name string,
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	switch name {
	case "gre_tunnel_add_del":
		return table.mutateGRE(body, ifaces)
	case "vxlan_add_del_tunnel_v3":
		return table.mutateVXLAN(body, ifaces)
	case "add_node_next":
		return table.mutateAddNodeNext(body)
	case "wireguard_interface_create":
		return table.createWireguardInterface(body, ifaces)
	case "wireguard_interface_delete":
		return table.deleteWireguardInterface(body, ifaces)
	case "wireguard_peer_add":
		return table.addWireguardPeer(body)
	case "wireguard_peer_remove":
		return table.removeWireguardPeer(body)
	case "sw_interface_span_enable_disable":
		return table.mutateSpan(body, ifaces)
	case "lcp_itf_pair_add_del":
		return table.mutateLCPPair(body, ifaces)
	case "lcp_default_ns_get":
		return table.getLCPDefaultNetns(body)
	case "lcp_osi_proto_enable":
		return enableLCPOSIProto(body)
	default:
		return nil, nil, 0, fmt.Errorf("unsupported stub tunnel mutation %q", name)
	}
}

func (table *vppStubTunnelTable) mutateGRE(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request gre.GreTunnelAddDel
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short gre_tunnel_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := gre.GreTunnelAddDelReply{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	var deleted interface_types.InterfaceIndex

	if !request.IsAdd {
		table.mu.Lock()
		var target interface_types.InterfaceIndex
		var found bool
		for idx, tun := range table.gres {
			if tun.Src != request.Tunnel.Src {
				continue
			}
			if tun.Dst != request.Tunnel.Dst {
				continue
			}
			if tun.OuterTableID != request.Tunnel.OuterTableID {
				continue
			}
			if request.Tunnel.Instance != ^uint32(0) && tun.Instance != request.Tunnel.Instance {
				continue
			}
			target = idx
			found = true
			break
		}
		if found {
			delete(table.gres, target)
			deleted = target
			reply.SwIfIndex = target
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
		table.mu.Unlock()
		if found {
			ifaces.unregisterSynthetic(target)
		}
		fields := map[string]any{vppStubFieldIsAdd: false, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, err
	}

	table.mu.Lock()
	if len(table.gres) >= vppStubTunnelsMax {
		table.mu.Unlock()
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}
	instance := request.Tunnel.Instance
	if instance == ^uint32(0) {
		instance = uint32(len(table.gres))
	}
	table.mu.Unlock()

	var tb textbuf.Buffer
	ifName := tb.Str("gre").Uint(uint64(instance)).String()
	swIdx, ok := ifaces.registerSynthetic(ifName, "GRE tunnel device")
	if !ok {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	tun := request.Tunnel
	tun.Instance = instance
	tun.SwIfIndex = swIdx

	table.mu.Lock()
	if table.gres == nil {
		table.gres = make(map[interface_types.InterfaceIndex]gre.GreTunnel)
	}
	table.gres[swIdx] = tun
	table.mu.Unlock()

	reply.SwIfIndex = swIdx
	fields := map[string]any{vppStubFieldIsAdd: true, "instance": instance, vppStubFieldSwIfIndex: swIdx, "outer_table_id": tun.OuterTableID}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) mutateVXLAN(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request vxlan.VxlanAddDelTunnelV3
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short vxlan_add_del_tunnel_v3 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := vxlan.VxlanAddDelTunnelV3Reply{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	var deleted interface_types.InterfaceIndex

	if !request.IsAdd {
		table.mu.Lock()
		var target interface_types.InterfaceIndex
		var found bool
		for idx, rec := range table.vxlans {
			if rec.details.SrcAddress == request.SrcAddress &&
				rec.details.DstAddress == request.DstAddress &&
				rec.vni == request.Vni {
				target = idx
				found = true
				break
			}
		}
		if found {
			delete(table.vxlans, target)
			deleted = target
			reply.SwIfIndex = target
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
		table.mu.Unlock()
		if found {
			ifaces.unregisterSynthetic(target)
		}
		fields := map[string]any{vppStubFieldIsAdd: false, vppStubFieldVNI: request.Vni, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, err
	}

	table.mu.Lock()
	if len(table.vxlans) >= vppStubTunnelsMax {
		table.mu.Unlock()
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldVNI: request.Vni, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}
	instance := request.Instance
	if instance == ^uint32(0) {
		instance = uint32(len(table.vxlans))
	}
	table.mu.Unlock()

	var tb textbuf.Buffer
	ifName := tb.Str("vxlan_tunnel").Uint(uint64(instance)).String()
	swIdx, ok := ifaces.registerSynthetic(ifName, "VXLAN")
	if !ok {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldVNI: request.Vni, vppStubFieldSwIfIndex: reply.SwIfIndex}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	rec := vppStubVXLANRecord{
		swIfIndex: swIdx,
		instance:  instance,
		vni:       request.Vni,
		details: vxlan.VxlanTunnelV2Details{
			SwIfIndex:      swIdx,
			Instance:       instance,
			SrcAddress:     request.SrcAddress,
			DstAddress:     request.DstAddress,
			SrcPort:        request.SrcPort,
			DstPort:        request.DstPort,
			McastSwIfIndex: request.McastSwIfIndex,
			EncapVrfID:     request.EncapVrfID,
			DecapNextIndex: request.DecapNextIndex,
			Vni:            request.Vni,
		},
	}

	table.mu.Lock()
	if table.vxlans == nil {
		table.vxlans = make(map[interface_types.InterfaceIndex]vppStubVXLANRecord)
	}
	table.vxlans[swIdx] = rec
	table.mu.Unlock()

	reply.SwIfIndex = swIdx
	fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldVNI: request.Vni, "instance": instance, vppStubFieldSwIfIndex: swIdx, "encap_vrf_id": request.EncapVrfID}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) mutateAddNodeNext(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request vlib.AddNodeNext
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short add_node_next body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	nodeName := strings.TrimRight(request.NodeName, "\x00")
	nextName := strings.TrimRight(request.NextName, "\x00")
	key := nodeName + "->" + nextName

	table.mu.Lock()
	if table.nodeNexts == nil {
		table.nodeNexts = make(map[string]uint32)
	}
	reply := vlib.AddNodeNextReply{}
	if existing, ok := table.nodeNexts[key]; ok {
		reply.NextIndex = existing
	} else if len(table.nodeNexts) >= vppStubTunnelsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		if table.nextNodeIdx == 0 {
			table.nextNodeIdx = vppStubDefaultNodeNextOffset
		}
		reply.NextIndex = table.nextNodeIdx
		table.nodeNexts[key] = reply.NextIndex
		table.nextNodeIdx++
	}
	table.mu.Unlock()

	fields := map[string]any{
		"node_name":  nodeName,
		"next_name":  nextName,
		"next_index": reply.NextIndex,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) createWireguardInterface(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request wireguard.WireguardInterfaceCreate
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short wireguard_interface_create body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := wireguard.WireguardInterfaceCreateReply{SwIfIndex: ^interface_types.InterfaceIndex(0)}

	table.mu.Lock()
	if len(table.wgIfaces) >= vppStubTunnelsMax {
		table.mu.Unlock()
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{
			vppStubFieldSwIfIndex:     reply.SwIfIndex,
			vppStubFieldHasPrivateKey: hasNonZeroBytes(request.Interface.PrivateKey),
			vppStubFieldGenerateKey:   request.GenerateKey,
		}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}
	instance := request.Interface.UserInstance
	if instance == ^uint32(0) {
		instance = uint32(len(table.wgIfaces))
	}
	table.mu.Unlock()

	var tb textbuf.Buffer
	ifName := tb.Str("wg").Uint(uint64(instance)).String()
	swIdx, ok := ifaces.registerSynthetic(ifName, "Wireguard Tunnel")
	if !ok {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{
			vppStubFieldSwIfIndex:     reply.SwIfIndex,
			vppStubFieldHasPrivateKey: hasNonZeroBytes(request.Interface.PrivateKey),
			vppStubFieldGenerateKey:   request.GenerateKey,
		}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	wg := request.Interface
	wg.UserInstance = instance
	wg.SwIfIndex = swIdx
	wg.PrivateKey = slices.Clone(request.Interface.PrivateKey)
	wg.PublicKey = slices.Clone(request.Interface.PublicKey)

	table.mu.Lock()
	if table.wgIfaces == nil {
		table.wgIfaces = make(map[interface_types.InterfaceIndex]wireguard.WireguardInterface)
	}
	table.wgIfaces[swIdx] = wg
	table.mu.Unlock()

	reply.SwIfIndex = swIdx
	// Omit raw WireGuard key bytes from JSONL logs; log presence booleans only.
	fields := map[string]any{
		vppStubFieldSwIfIndex:     swIdx,
		"port":                    request.Interface.Port,
		vppStubFieldGenerateKey:   request.GenerateKey,
		vppStubFieldHasPrivateKey: hasNonZeroBytes(request.Interface.PrivateKey),
		vppStubFieldHasPublicKey:  hasNonZeroBytes(request.Interface.PublicKey),
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) deleteWireguardInterface(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request wireguard.WireguardInterfaceDelete
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short wireguard_interface_delete body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := wireguard.WireguardInterfaceDeleteReply{}
	var deleted interface_types.InterfaceIndex

	table.mu.Lock()
	if _, exists := table.wgIfaces[request.SwIfIndex]; exists {
		delete(table.wgIfaces, request.SwIfIndex)
		for peerIdx, peer := range table.wgPeers {
			if peer.SwIfIndex == request.SwIfIndex {
				delete(table.wgPeers, peerIdx)
			}
		}
		deleted = request.SwIfIndex
	} else {
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	}
	table.mu.Unlock()

	if deleted != 0 {
		ifaces.unregisterSynthetic(deleted)
	}
	fields := map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, deleted, err
}

func (table *vppStubTunnelTable) addWireguardPeer(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	if len(body) < vppStubWireguardPeerHeader {
		return nil, nil, 0, fmt.Errorf("short wireguard_peer_add body: %d", len(body))
	}
	nAllowed := int(body[66])
	if len(body)-vppStubWireguardPeerHeader < nAllowed*vppStubWireguardPrefixSize {
		return nil, nil, 0, fmt.Errorf("short wireguard_peer_add allowed_ips: need %d bytes, have %d", nAllowed*vppStubWireguardPrefixSize, len(body)-vppStubWireguardPeerHeader)
	}
	var request wireguard.WireguardPeerAdd
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := wireguard.WireguardPeerAddReply{}

	table.mu.Lock()
	if _, exists := table.wgIfaces[request.Peer.SwIfIndex]; !exists {
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	} else if len(table.wgPeers) >= vppStubTunnelsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		if table.wgPeers == nil {
			table.wgPeers = make(map[uint32]wireguard.WireguardPeer)
		}
		peerIdx := table.nextPeerIdx
		table.nextPeerIdx++
		stored := request.Peer
		stored.PeerIndex = peerIdx
		stored.PublicKey = slices.Clone(request.Peer.PublicKey)
		stored.AllowedIps = slices.Clone(request.Peer.AllowedIps)
		table.wgPeers[peerIdx] = stored
		reply.PeerIndex = peerIdx
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldSwIfIndex:    request.Peer.SwIfIndex,
		vppStubFieldPeerIndex:    reply.PeerIndex,
		"n_allowed_ips":          nAllowed,
		vppStubFieldHasPublicKey: hasNonZeroBytes(request.Peer.PublicKey),
		vppStubFieldTableID:      request.Peer.TableID,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) removeWireguardPeer(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request wireguard.WireguardPeerRemove
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short wireguard_peer_remove body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := wireguard.WireguardPeerRemoveReply{}

	table.mu.Lock()
	if _, exists := table.wgPeers[request.PeerIndex]; exists {
		delete(table.wgPeers, request.PeerIndex)
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldPeerIndex: request.PeerIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) mutateSpan(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request span.SwInterfaceSpanEnableDisable
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short sw_interface_span_enable_disable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := span.SwInterfaceSpanEnableDisableReply{}
	if !ifaces.exists(request.SwIfIndexFrom) || !ifaces.exists(request.SwIfIndexTo) {
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	} else {
		key := vppStubSpanKey{from: request.SwIfIndexFrom, to: request.SwIfIndexTo, isL2: request.IsL2}
		table.mu.Lock()
		if request.State == span.SPAN_STATE_API_DISABLED {
			delete(table.spans, key)
		} else {
			if table.spans == nil {
				table.spans = make(map[vppStubSpanKey]span.SpanState)
			}
			if _, exists := table.spans[key]; !exists && len(table.spans) >= vppStubTunnelsMax {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
			} else {
				table.spans[key] = request.State
			}
		}
		table.mu.Unlock()
	}

	fields := map[string]any{
		"sw_if_index_from": request.SwIfIndexFrom,
		"sw_if_index_to":   request.SwIfIndexTo,
		"state":            request.State,
		"is_l2":            request.IsL2,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) mutateLCPPair(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request lcp.LcpItfPairAddDel
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short lcp_itf_pair_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	hostName := strings.TrimRight(request.HostIfName, "\x00")
	netns := strings.TrimRight(request.Netns, "\x00")
	if netns == "" {
		netns = vppStubDefaultLCPNetns
	}
	reply := lcp.LcpItfPairAddDelReply{}

	if !request.IsAdd {
		table.mu.Lock()
		pair, exists := table.lcpPairs[request.SwIfIndex]
		if exists {
			delete(table.lcpPairs, request.SwIfIndex)
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
		table.mu.Unlock()
		if exists {
			ifaces.unregisterSynthetic(pair.HostSwIfIndex)
		}
		fields := map[string]any{vppStubFieldIsAdd: false, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldHostIfName: hostName}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	if !ifaces.exists(request.SwIfIndex) {
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldHostIfName: hostName}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	table.mu.Lock()
	_, alreadyPaired := table.lcpPairs[request.SwIfIndex]
	pairCount := len(table.lcpPairs)
	table.mu.Unlock()

	if !alreadyPaired && pairCount >= vppStubTunnelsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldHostIfName: hostName}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	}

	var hostIdx interface_types.InterfaceIndex
	if !alreadyPaired {
		allocated, ok := ifaces.registerSynthetic("tap-"+hostName, "tap")
		if !ok {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
			fields := map[string]any{vppStubFieldIsAdd: true, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldHostIfName: hostName}
			encoded, err := reply.Marshal(nil)
			return fields, encoded, 0, err
		}
		hostIdx = allocated
	}

	table.mu.Lock()
	if table.lcpPairs == nil {
		table.lcpPairs = make(map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails)
	}
	if prev, ok := table.lcpPairs[request.SwIfIndex]; ok {
		hostIdx = prev.HostSwIfIndex
	}
	table.lcpPairs[request.SwIfIndex] = lcp.LcpItfPairDetails{
		PhySwIfIndex:  request.SwIfIndex,
		HostSwIfIndex: hostIdx,
		VifIndex:      uint32(hostIdx) + vppStubWireguardDefaultVif,
		HostIfName:    hostName,
		HostIfType:    request.HostIfType,
		Netns:         netns,
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldIsAdd:      true,
		vppStubFieldSwIfIndex:  request.SwIfIndex,
		vppStubFieldHostIfName: hostName,
		"netns":                netns,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, 0, err
}

func (table *vppStubTunnelTable) getLCPDefaultNetns(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request lcp.LcpDefaultNsGet
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short lcp_default_ns_get body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	table.mu.Lock()
	netns := table.defaultNetns
	table.mu.Unlock()
	if netns == "" {
		netns = vppStubDefaultLCPNetns
	}
	reply := lcp.LcpDefaultNsGetReply{Netns: netns}
	encoded, err := reply.Marshal(nil)
	return map[string]any{"netns": netns}, encoded, 0, err
}

func (state *vppStubState) serveTunnelDump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "gre_tunnel_dump":
		var request gre.GreTunnelDump
		if len(body) < request.Size() {
			return fmt.Errorf("short gre_tunnel_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.tunnels.mu.Lock()
		var rows []gre.GreTunnel
		for idx, tun := range state.tunnels.gres {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			rows = append(rows, tun)
		}
		state.tunnels.mu.Unlock()
		slices.SortFunc(rows, func(a, b gre.GreTunnel) int { return int(a.SwIfIndex) - int(b.SwIfIndex) })
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := gre.GreTunnelDetails{Tunnel: rows[i]}
			if err := state.writeDumpReply(writer, "gre_tunnel_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "vxlan_tunnel_v2_dump":
		var request vxlan.VxlanTunnelV2Dump
		if len(body) < request.Size() {
			return fmt.Errorf("short vxlan_tunnel_v2_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.tunnels.mu.Lock()
		var rows []vxlan.VxlanTunnelV2Details
		for idx, rec := range state.tunnels.vxlans {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			rows = append(rows, rec.details)
		}
		state.tunnels.mu.Unlock()
		slices.SortFunc(rows, func(a, b vxlan.VxlanTunnelV2Details) int { return int(a.SwIfIndex) - int(b.SwIfIndex) })
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "vxlan_tunnel_v2_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "wireguard_interface_dump":
		var request wireguard.WireguardInterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short wireguard_interface_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.tunnels.mu.Lock()
		var rows []wireguard.WireguardInterface
		for idx, wg := range state.tunnels.wgIfaces {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			cp := wg
			cp.PublicKey = slices.Clone(wg.PublicKey)
			if request.ShowPrivateKey {
				cp.PrivateKey = slices.Clone(wg.PrivateKey)
			} else {
				cp.PrivateKey = make([]byte, 32)
			}
			rows = append(rows, cp)
		}
		state.tunnels.mu.Unlock()
		slices.SortFunc(rows, func(a, b wireguard.WireguardInterface) int { return int(a.SwIfIndex) - int(b.SwIfIndex) })
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := wireguard.WireguardInterfaceDetails{Interface: rows[i]}
			if err := state.writeDumpReply(writer, "wireguard_interface_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "wireguard_peers_dump":
		var request wireguard.WireguardPeersDump
		if len(body) < request.Size() {
			return fmt.Errorf("short wireguard_peers_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.tunnels.mu.Lock()
		var rows []wireguard.WireguardPeer
		for idx, peer := range state.tunnels.wgPeers {
			if request.PeerIndex != ^uint32(0) && request.PeerIndex != idx {
				continue
			}
			cp := peer
			cp.PublicKey = slices.Clone(peer.PublicKey)
			cp.AllowedIps = slices.Clone(peer.AllowedIps)
			rows = append(rows, cp)
		}
		state.tunnels.mu.Unlock()
		slices.SortFunc(rows, func(a, b wireguard.WireguardPeer) int {
			if a.PeerIndex < b.PeerIndex {
				return -1
			}
			if a.PeerIndex > b.PeerIndex {
				return 1
			}
			return 0
		})
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldPeerIndex: request.PeerIndex, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := wireguard.WireguardPeersDetails{Peer: rows[i]}
			if err := state.writeDumpReply(writer, "wireguard_peers_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "sw_interface_span_dump":
		var request span.SwInterfaceSpanDump
		if len(body) < request.Size() {
			return fmt.Errorf("short sw_interface_span_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.tunnels.mu.Lock()
		var rows []span.SwInterfaceSpanDetails
		for key, spanState := range state.tunnels.spans {
			if key.isL2 != request.IsL2 {
				continue
			}
			rows = append(rows, span.SwInterfaceSpanDetails{
				SwIfIndexFrom: key.from,
				SwIfIndexTo:   key.to,
				State:         spanState,
				IsL2:          key.isL2,
			})
		}
		state.tunnels.mu.Unlock()
		slices.SortFunc(rows, func(a, b span.SwInterfaceSpanDetails) int {
			if a.SwIfIndexFrom != b.SwIfIndexFrom {
				return int(a.SwIfIndexFrom) - int(b.SwIfIndexFrom)
			}
			return int(a.SwIfIndexTo) - int(b.SwIfIndexTo)
		})
		if err := state.writeLog(name, contextID, map[string]any{"is_l2": request.IsL2, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "sw_interface_span_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "lcp_itf_pair_get_v2":
		return state.serveLCPPairGetV2(writer, contextID, body)
	default:
		return fmt.Errorf("unsupported stub tunnel dump %q", name)
	}
}

func (state *vppStubState) serveLCPPairGetV2(writer io.Writer, contextID uint32, body []byte) error {
	var request lcp.LcpItfPairGetV2
	if len(body) < request.Size() {
		return fmt.Errorf("short lcp_itf_pair_get_v2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return err
	}
	if err := state.writeLog("lcp_itf_pair_get_v2", contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "cursor": request.Cursor}); err != nil {
		return err
	}

	const lcpGetV2ReplyName = "lcp_itf_pair_get_v2" + vppStubFieldReplySuffix
	reply := lcp.LcpItfPairGetV2Reply{Cursor: ^uint32(0)}
	if request.SwIfIndex != ^interface_types.InterfaceIndex(0) {
		state.tunnels.mu.Lock()
		details, exists := state.tunnels.lcpPairs[request.SwIfIndex]
		state.tunnels.mu.Unlock()
		if !exists {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
			return state.writeDumpReply(writer, lcpGetV2ReplyName, contextID, &reply)
		}
		if err := state.writeDumpReply(writer, "lcp_itf_pair_details", contextID, &details); err != nil {
			return err
		}
		return state.writeDumpReply(writer, lcpGetV2ReplyName, contextID, &reply)
	}

	state.tunnels.mu.Lock()
	rows := make([]lcp.LcpItfPairDetails, 0, len(state.tunnels.lcpPairs))
	for _, details := range state.tunnels.lcpPairs {
		rows = append(rows, details)
	}
	state.tunnels.mu.Unlock()
	slices.SortFunc(rows, func(a, b lcp.LcpItfPairDetails) int {
		return int(a.PhySwIfIndex) - int(b.PhySwIfIndex)
	})
	for i := range rows {
		if err := state.writeDumpReply(writer, "lcp_itf_pair_details", contextID, &rows[i]); err != nil {
			return err
		}
	}
	return state.writeDumpReply(writer, lcpGetV2ReplyName, contextID, &reply)
}

func hasNonZeroBytes(raw []byte) bool {
	for _, b := range raw {
		if b != 0 {
			return true
		}
	}
	return false
}

// enableLCPOSIProto accepts the request and records its protocol. The stub
// forwards no packet, so it has nothing to switch on.
func enableLCPOSIProto(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request lcp.LcpOsiProtoEnable
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short lcp_osi_proto_enable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	encoded, err := (&lcp.LcpOsiProtoEnableReply{}).Marshal(nil)
	return map[string]any{"osi_proto": request.OsiProto}, encoded, 0, err
}
