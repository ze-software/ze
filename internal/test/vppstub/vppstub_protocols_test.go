package vppstub

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/ethernet_types"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/lacp"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"
	"go.fd.io/govpp/binapi/qos"
	"go.fd.io/govpp/binapi/span"
	"go.fd.io/govpp/binapi/urpf"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vrrp"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"
	"go.fd.io/govpp/codec"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
)

// VALIDATES: spec-finish-vpp-stub AC-1, AC-6, AC-7 -- every domain handler
// (GRE, VXLAN, WireGuard, SPAN, LCP, vlib, ACL counters, policer, classify,
// feature, NAT44-ED, Bond/LACP, L2, QoS, uRPF, IPsec, PPPoE, VRRP) round-trips
// statefully, redacts WireGuard/IPsec keys from JSONL logs, and safely rejects
// truncated bodies without panicking.
func TestVPPStubTunnelsWireguardTrafficNAT44Protocols(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "domains.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup

	loopA := vppStubNativeCreate(t, state)
	loopB := vppStubNativeCreate(t, state)

	var v4Src, v4Dst, wgAllowed ip_types.Address
	v4Src.Af = ip_types.ADDRESS_IP4
	v4Src.Un.SetIP4(ip_types.IP4Address{192, 0, 2, 1})
	v4Dst.Af = ip_types.ADDRESS_IP4
	v4Dst.Un.SetIP4(ip_types.IP4Address{192, 0, 2, 2})
	wgAllowed.Af = ip_types.ADDRESS_IP4
	wgAllowed.Un.SetIP4(ip_types.IP4Address{10, 99, 0, 0})

	wgPrivKey := bytes.Repeat([]byte{0x42}, 32)
	wgPubKey := bytes.Repeat([]byte{0x24}, 32)
	ipsecCryptoKey := bytes.Repeat([]byte{0x7a}, 32)
	ipsecIntegKey := bytes.Repeat([]byte{0x5c}, 32)
	paddedCrypto := make([]byte, 128)
	copy(paddedCrypto, ipsecCryptoKey)
	paddedInteg := make([]byte, 128)
	copy(paddedInteg, ipsecIntegKey)

	// 1. ACL stats counters enable + Tunnels + vlib + WireGuard + SPAN + LCP.
	frames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &govppacl.ACLStatsIntfCountersEnable{Enable: true}, context: 1},
		vppStubNativeRequest{
			message: &gre.GreTunnelAddDel{IsAdd: true, Tunnel: gre.GreTunnel{Instance: ^uint32(0), Src: v4Src, Dst: v4Dst}},
			context: 2,
		},
		vppStubNativeRequest{message: &gre.GreTunnelDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 3},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 4},
		vppStubNativeRequest{
			message: &vxlan.VxlanAddDelTunnelV3{IsAdd: true, Instance: ^uint32(0), SrcAddress: v4Src, DstAddress: v4Dst, Vni: 100},
			context: 5,
		},
		vppStubNativeRequest{message: &vxlan.VxlanTunnelV2Dump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 6},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 7},
		vppStubNativeRequest{message: &vlib.AddNodeNext{NodeName: "ip4-input", NextName: "custom-node"}, context: 8},
		vppStubNativeRequest{
			message: &wireguard.WireguardInterfaceCreate{
				Interface: wireguard.WireguardInterface{
					UserInstance: ^uint32(0),
					PrivateKey:   wgPrivKey,
					PublicKey:    wgPubKey,
					Port:         51820,
					SrcIP:        v4Src,
				},
			},
			context: 9,
		},
		vppStubNativeRequest{message: &wireguard.WireguardInterfaceDump{ShowPrivateKey: false, SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 10},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 11},
		vppStubNativeRequest{
			message: &span.SwInterfaceSpanEnableDisable{SwIfIndexFrom: loopA, SwIfIndexTo: loopB, State: span.SPAN_STATE_API_RX_TX},
			context: 12,
		},
		vppStubNativeRequest{message: &span.SwInterfaceSpanDump{}, context: 13},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 14},
		vppStubNativeRequest{
			message: &lcp.LcpItfPairAddDel{IsAdd: true, SwIfIndex: loopA, HostIfName: "eth0", HostIfType: lcp.LCP_API_ITF_HOST_TAP, Netns: "dataplane"},
			context: 15,
		},
		vppStubNativeRequest{message: &lcp.LcpDefaultNsGet{}, context: 16},
		vppStubNativeRequest{message: &lcp.LcpOsiProtoEnable{OsiProto: 0x83}, context: 17},
	)
	if err != nil {
		t.Fatalf("tunnels/LCP batch: %v", err)
	}
	if !state.acls.statsCountersEnabled {
		t.Fatal("acl_stats_intf_counters_enable did not update state")
	}
	if frames[2].name != "gre_tunnel_details" || frames[5].name != "vxlan_tunnel_v2_details" || frames[12].name != "sw_interface_span_details" {
		t.Fatalf("unexpected tunnel/span details frames: %+v", frames)
	}

	var wgCreateReply wireguard.WireguardInterfaceCreateReply
	if err := wgCreateReply.Unmarshal(frames[8].body); err != nil {
		t.Fatal(err)
	}
	if wgCreateReply.Retval != 0 {
		t.Fatalf("wireguard_interface_create retval = %d, want 0", wgCreateReply.Retval)
	}
	var wgDetails wireguard.WireguardInterfaceDetails
	if err := wgDetails.Unmarshal(frames[9].body); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(wgDetails.Interface.PrivateKey, wgPrivKey) {
		t.Fatal("wireguard_interface_dump leaked private key with ShowPrivateKey=false")
	}

	var nsReply lcp.LcpDefaultNsGetReply
	if err := nsReply.Unmarshal(frames[15].body); err != nil {
		t.Fatal(err)
	}
	if strings.TrimRight(nsReply.Netns, "\x00") != "dataplane" {
		t.Fatalf("lcp_default_ns_get netns = %q, want dataplane", nsReply.Netns)
	}

	if frames[16].name != "lcp_osi_proto_enable_reply" {
		t.Fatalf("LCP OSI request answered %s, want lcp_osi_proto_enable_reply", frames[16].name)
	}
	var osiReply lcp.LcpOsiProtoEnableReply
	if err := osiReply.Unmarshal(frames[16].body); err != nil {
		t.Fatal(err)
	}
	if osiReply.Retval != 0 {
		t.Fatalf("lcp_osi_proto_enable retval = %d, want 0", osiReply.Retval)
	}

	// Targeted LCP get: found returns details + reply; absent returns INVALID_SW_IF_INDEX reply only.
	lcpFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &lcp.LcpItfPairGetV2{SwIfIndex: loopA}, context: 20},
		vppStubNativeRequest{message: &lcp.LcpItfPairGetV2{SwIfIndex: 9999}, context: 21},
		vppStubNativeRequest{
			message: &wireguard.WireguardPeerAdd{
				Peer: wireguard.WireguardPeer{
					PublicKey:   wgPubKey,
					SwIfIndex:   wgCreateReply.SwIfIndex,
					Endpoint:    v4Dst,
					NAllowedIps: 1,
					AllowedIps:  []ip_types.Prefix{{Address: wgAllowed, Len: 24}},
				},
			},
			context: 22,
		},
		vppStubNativeRequest{message: &wireguard.WireguardPeersDump{PeerIndex: ^uint32(0)}, context: 23},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 24},
		vppStubNativeRequest{message: &wireguard.WireguardPeerRemove{PeerIndex: 0}, context: 25},
		vppStubNativeRequest{message: &wireguard.WireguardInterfaceDelete{SwIfIndex: wgCreateReply.SwIfIndex}, context: 26},
	)
	if err != nil {
		t.Fatalf("lcp/wg peer batch: %v", err)
	}
	if lcpFrames[0].name != "lcp_itf_pair_details" || lcpFrames[1].name != "lcp_itf_pair_get_v2_reply" {
		t.Fatalf("targeted LCP hit frames = %+v", lcpFrames[:2])
	}
	if lcpFrames[2].name != "lcp_itf_pair_get_v2_reply" {
		t.Fatalf("targeted LCP miss frame = %s, want lcp_itf_pair_get_v2_reply", lcpFrames[2].name)
	}
	var lcpMissReply lcp.LcpItfPairGetV2Reply
	if err := lcpMissReply.Unmarshal(lcpFrames[2].body); err != nil {
		t.Fatal(err)
	}
	if lcpMissReply.Retval != int32(api.INVALID_SW_IF_INDEX) {
		t.Fatalf("LCP miss retval = %d, want %d", lcpMissReply.Retval, api.INVALID_SW_IF_INDEX)
	}

	// 2. Traffic (Policer, Classify, Feature) + NAT44-ED.
	trafFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &policer.PolicerAdd{Name: "p1", Infos: policer_types.PolicerConfig{Cir: 1000}}, context: 30},
		vppStubNativeRequest{message: &policer.PolicerUpdate{PolicerIndex: 0, Infos: policer_types.PolicerConfig{Cir: 2000}}, context: 31},
		vppStubNativeRequest{message: &policer.PolicerDump{}, context: 32},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 33},
		vppStubNativeRequest{message: &policer.PolicerOutput{Name: "p1", SwIfIndex: loopA, Apply: true}, context: 34},
		vppStubNativeRequest{message: &feature.FeatureIsEnabled{ArcName: "ip4-output", FeatureName: "policer-output", SwIfIndex: loopA}, context: 35},
		vppStubNativeRequest{message: &feature.FeatureEnableDisable{ArcName: "ip4-output", FeatureName: "policer-output", SwIfIndex: loopA, Enable: false}, context: 36},
		vppStubNativeRequest{message: &feature.FeatureIsEnabled{ArcName: "ip4-output", FeatureName: "policer-output", SwIfIndex: loopA}, context: 37},
		vppStubNativeRequest{message: &policer.PolicerOutput{Name: "missing-policer", SwIfIndex: loopA, Apply: false}, context: 38},
		vppStubNativeRequest{message: &classify.ClassifyAddDelTable{IsAdd: true, TableIndex: ^uint32(0), MaskLen: 16, Mask: make([]byte, 16)}, context: 39},
		vppStubNativeRequest{message: &classify.ClassifyTableInfo{TableID: 0}, context: 40},
		vppStubNativeRequest{message: &classify.ClassifyAddDelSession{IsAdd: true, TableIndex: 0, MatchLen: 16, Match: make([]byte, 16)}, context: 41},
		vppStubNativeRequest{message: &classify.ClassifySessionDump{TableID: 0}, context: 42},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 43},
		vppStubNativeRequest{message: &classify.PolicerClassifySetInterface{SwIfIndex: loopA, IP4TableIndex: 0, IP6TableIndex: ^uint32(0), L2TableIndex: ^uint32(0), IsAdd: true}, context: 44},
		vppStubNativeRequest{message: &classify.PolicerClassifySetInterface{SwIfIndex: loopA, IP4TableIndex: 99, IP6TableIndex: ^uint32(0), L2TableIndex: ^uint32(0), IsAdd: false}, context: 45},
	)
	if err != nil {
		t.Fatalf("traffic batch: %v", err)
	}
	var featOn, featOff feature.FeatureIsEnabledReply
	if err := featOn.Unmarshal(trafFrames[5].body); err != nil {
		t.Fatal(err)
	}
	if err := featOff.Unmarshal(trafFrames[7].body); err != nil {
		t.Fatal(err)
	}
	if !featOn.IsEnabled || featOff.IsEnabled {
		t.Fatalf("feature transition = (%v -> %v), want (true -> false)", featOn.IsEnabled, featOff.IsEnabled)
	}
	encodedFeat, err := featOn.Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	rawFeat, err := state.reply("feature_is_enabled_reply", 35, encodedFeat)
	if err != nil {
		t.Fatal(err)
	}
	gotCtx, err := codec.DefaultCodec.DecodeMsgContext(rawFeat, featOn.GetMessageType())
	if err != nil {
		t.Fatalf("decode feature_is_enabled_reply context: %v", err)
	}
	if gotCtx != 35 {
		t.Fatalf("feature_is_enabled_reply decoded context = %d, want 35", gotCtx)
	}
	var decodedFeat feature.FeatureIsEnabledReply
	if err := codec.DefaultCodec.DecodeMsg(rawFeat, &decodedFeat); err != nil {
		t.Fatalf("decode feature_is_enabled_reply via govpp codec: %v", err)
	}
	if !decodedFeat.IsEnabled {
		t.Fatalf("decoded feature_is_enabled_reply.IsEnabled = false, want true")
	}
	var staleOut policer.PolicerOutputReply
	if err := staleOut.Unmarshal(trafFrames[8].body); err != nil {
		t.Fatal(err)
	}
	if staleOut.Retval != int32(api.NO_SUCH_ENTRY) {
		t.Fatalf("PolicerOutput(missing, Apply=false) retval = %d, want NO_SUCH_ENTRY", staleOut.Retval)
	}
	var wrongCls classify.PolicerClassifySetInterfaceReply
	if err := wrongCls.Unmarshal(trafFrames[15].body); err != nil {
		t.Fatal(err)
	}
	if wrongCls.Retval != int32(api.NO_SUCH_TABLE) {
		t.Fatalf("PolicerClassifySetInterface(wrong table) retval = %d, want NO_SUCH_TABLE", wrongCls.Retval)
	}

	natFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &nat44_ed.Nat44EdPluginEnableDisable{Enable: true, InsideVrf: 0, OutsideVrf: 0}, context: 50},
		vppStubNativeRequest{message: &nat44_ed.Nat44ForwardingEnableDisable{Enable: true}, context: 51},
		vppStubNativeRequest{message: &nat44_ed.Nat44AddDelAddressRange{IsAdd: true, FirstIPAddress: ip_types.IP4Address{203, 0, 113, 1}, LastIPAddress: ip_types.IP4Address{203, 0, 113, 2}}, context: 52},
		vppStubNativeRequest{message: &nat44_ed.Nat44AddressDump{}, context: 53},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 54},
		vppStubNativeRequest{message: &nat44_ed.Nat44AddDelInterfaceAddr{IsAdd: true, SwIfIndex: loopB}, context: 55},
		vppStubNativeRequest{message: &nat44_ed.Nat44InterfaceAddrDump{}, context: 56},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 57},
		vppStubNativeRequest{message: &nat44_ed.Nat44InterfaceAddDelFeature{IsAdd: true, SwIfIndex: loopA, Flags: nat_types.NAT_IS_INSIDE}, context: 58},
		vppStubNativeRequest{message: &nat44_ed.Nat44InterfaceDump{}, context: 59},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 60},
		vppStubNativeRequest{message: &nat44_ed.Nat44EdAddDelOutputInterface{IsAdd: true, SwIfIndex: loopB}, context: 61},
		vppStubNativeRequest{message: &nat44_ed.Nat44EdOutputInterfaceGet{}, context: 62},
		vppStubNativeRequest{message: &nat44_ed.Nat44AddDelStaticMappingV2{IsAdd: true, LocalIPAddress: ip_types.IP4Address{10, 0, 0, 2}, ExternalIPAddress: ip_types.IP4Address{203, 0, 113, 10}}, context: 63},
		vppStubNativeRequest{message: &nat44_ed.Nat44StaticMappingDump{}, context: 64},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 65},
		vppStubNativeRequest{message: &nat44_ed.Nat44ShowRunningConfig{}, context: 66},
		vppStubNativeRequest{message: &nat44_ed.Nat44EdAddDelVrfTable{TableVrfID: 1001, IsAdd: true}, context: 67},
		vppStubNativeRequest{message: &nat44_ed.Nat44EdAddDelVrfRoute{TableVrfID: 1001, VrfID: 1001, IsAdd: true}, context: 68},
		vppStubNativeRequest{message: &nat44_ed.Nat44EdVrfTablesV2Dump{}, context: 69},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 70},
	)
	if err != nil {
		t.Fatalf("nat44 batch: %v", err)
	}
	if natFrames[3].name != "nat44_address_details" || natFrames[13].name != "nat44_ed_output_interface_details" || natFrames[14].name != "nat44_ed_output_interface_get_reply" {
		t.Fatalf("unexpected NAT44 frames: %+v", natFrames)
	}
	if natFrames[len(natFrames)-2].name != "nat44_ed_vrf_tables_v2_details" {
		t.Fatalf("unexpected NAT44 VRF table frame: %+v", natFrames[len(natFrames)-2])
	}
	var runningCfg nat44_ed.Nat44ShowRunningConfigReply
	foundRunningCfg := false
	for _, frame := range natFrames {
		if frame.name != "nat44_show_running_config_reply" {
			continue
		}
		if err := runningCfg.Unmarshal(frame.body); err != nil {
			t.Fatalf("unmarshal Nat44ShowRunningConfigReply: %v", err)
		}
		foundRunningCfg = true
		break
	}
	if !foundRunningCfg || runningCfg.Sessions == 0 {
		t.Fatalf("Nat44ShowRunningConfigReply found=%v sessions=%d, want enabled sessions > 0", foundRunningCfg, runningCfg.Sessions)
	}

	// 3. Protocols: Bond, LACP, L2, QoS, uRPF, IPsec, PPPoE, VRRP.
	protoFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &bond.BondCreate2{ID: ^uint32(0), Mode: bond.BOND_API_MODE_LACP}, context: 70},
		vppStubNativeRequest{message: &bond.BondAddMember{SwIfIndex: loopA, BondSwIfIndex: loopB + 3}, context: 71},
		vppStubNativeRequest{message: &bond.SwBondInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 72},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 73},
		vppStubNativeRequest{message: &bond.SwMemberInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 74},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 75},
		vppStubNativeRequest{message: &lacp.SwInterfaceLacpDump{}, context: 76},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 77},
		vppStubNativeRequest{message: &l2.BridgeDomainAddDelV2{IsAdd: true, BdID: 10, Flood: true, Forward: true, Learn: true}, context: 78},
		vppStubNativeRequest{message: &l2.SwInterfaceSetL2Bridge{RxSwIfIndex: loopA, BdID: 10, Enable: true}, context: 79},
		vppStubNativeRequest{message: &l2.BridgeDomainDump{BdID: 10, SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 80},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 81},
		vppStubNativeRequest{message: &l2.L2XconnectDump{}, context: 82},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 83},
		vppStubNativeRequest{message: &qos.QosEgressMapUpdate{Map: qos.QosEgressMap{ID: 1}}, context: 84},
		vppStubNativeRequest{message: &qos.QosMarkEnableDisable{Enable: true, Mark: qos.QosMark{SwIfIndex: uint32(loopA), MapID: 1}}, context: 85},
		vppStubNativeRequest{message: &qos.QosRecordEnableDisable{Enable: true, Record: qos.QosRecord{SwIfIndex: loopA}}, context: 86},
		vppStubNativeRequest{message: &qos.QosRecordDump{}, context: 87},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 88},
		vppStubNativeRequest{message: &urpf.UrpfUpdate{IsInput: true, Mode: urpf.URPF_API_MODE_STRICT, Af: ip_types.ADDRESS_IP4, SwIfIndex: loopA}, context: 89},
		vppStubNativeRequest{message: &urpf.UrpfInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 90},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 91},
		vppStubNativeRequest{
			message: &ipsec.IpsecSadEntryAddDelV3{
				IsAdd: true,
				Entry: ipsec_types.IpsecSadEntryV3{
					SadID:        1,
					Spi:          1001,
					CryptoKey:    ipsec_types.Key{Length: 32, Data: paddedCrypto},
					IntegrityKey: ipsec_types.Key{Length: 32, Data: paddedInteg},
				},
			},
			context: 92,
		},
		vppStubNativeRequest{message: &ipsec.IpsecSaV5Dump{SaID: ^uint32(0)}, context: 93},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 94},
		vppStubNativeRequest{message: &ipsec.IpsecSpdAddDel{IsAdd: true, SpdID: 1}, context: 95},
		vppStubNativeRequest{message: &ipsec.IpsecSpdEntryAddDelV2{IsAdd: true, Entry: ipsec_types.IpsecSpdEntryV2{SpdID: 1, SaID: 1}}, context: 96},
		vppStubNativeRequest{message: &ipsec.IpsecSpdDump{SpdID: 1, SaID: ^uint32(0)}, context: 97},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 98},
		vppStubNativeRequest{message: &ipsec.IpsecSpdsDump{}, context: 99},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 100},
		vppStubNativeRequest{message: &ipsec.IpsecInterfaceAddDelSpd{IsAdd: true, SwIfIndex: loopA, SpdID: 1}, context: 101},
		vppStubNativeRequest{
			message: &pppoe.PppoeAddDelSession{IsAdd: true, SessionID: 7, ClientIP: v4Dst, ClientMac: ethernet_types.MacAddress{1, 2, 3, 4, 5, 6}},
			context: 102,
		},
		vppStubNativeRequest{message: &pppoe.PppoeSessionDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 103},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 104},
		vppStubNativeRequest{message: &pppoe.PppoeAddDelCp{IsAdd: 1, DpSwIfIndex: loopA, CpSwIfIndex: loopB}, context: 105},
		vppStubNativeRequest{message: &pppoe.PppoeCpBindingDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 106},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 107},
		vppStubNativeRequest{message: &vrrp.VrrpVrAddDel{IsAdd: 1, SwIfIndex: loopA, VrID: 10, Priority: 100, Interval: 100, NAddrs: 1, Addrs: []ip_types.Address{v4Src}}, context: 108},
		vppStubNativeRequest{message: &vrrp.VrrpVrStartStop{SwIfIndex: loopA, VrID: 10, IsStart: 1}, context: 109},
		vppStubNativeRequest{message: &vrrp.VrrpVrTrackIfAddDel{SwIfIndex: loopA, VrID: 10, IsAdd: 1, NIfs: 1, Ifs: []vrrp.VrrpVrTrackIf{{SwIfIndex: loopB, Priority: 10}}}, context: 110},
		vppStubNativeRequest{message: &vrrp.VrrpVrDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 111},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 112},
	)
	if err != nil {
		t.Fatalf("protocols batch: %v", err)
	}
	if protoFrames[2].name != "sw_bond_interface_details" || protoFrames[10].name != "bridge_domain_details" || protoFrames[22].name != "ipsec_sa_v5_details" {
		t.Fatalf("unexpected protocol dump frames: %+v", protoFrames[:24])
	}
	qosDeleteFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &qos.QosEgressMapDelete{ID: 999}, context: 114},
	)
	if err != nil {
		t.Fatalf("absent qos_egress_map_delete: %v", err)
	}
	var qosDelReply qos.QosEgressMapDeleteReply
	if err := qosDelReply.Unmarshal(qosDeleteFrames[0].body); err != nil {
		t.Fatal(err)
	}
	if qosDelReply.Retval != 0 {
		t.Fatalf("QosEgressMapDelete(absent) retval = %d, want 0", qosDelReply.Retval)
	}

	// Verify want_vrrp_vr_events over a connection.
	client, server := net.Pipe()
	go func() {
		_ = serveVPPClient(state, server)
		_ = server.Close()
	}()
	vrrpMeta := state.messages["want_vrrp_vr_events"]
	vrrpBody, err := (&vrrp.WantVrrpVrEvents{EnableDisable: true, PID: 123}).Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	reqFrame := make([]byte, 10+len(vrrpBody))
	binary.BigEndian.PutUint16(reqFrame, vrrpMeta.id)
	binary.BigEndian.PutUint32(reqFrame[6:10], 113)
	copy(reqFrame[10:], vrrpBody)
	if err := writeVPPFrame(client, reqFrame); err != nil {
		t.Fatal(err)
	}
	if _, err := readVPPFrame(bufio.NewReader(client)); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()

	// Verify WireGuard and IPsec secret keys are redacted from JSONL log.
	rawLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(rawLog)
	forbiddenSecrets := []string{
		base64.StdEncoding.EncodeToString(wgPrivKey),
		hex.EncodeToString(wgPrivKey),
		base64.StdEncoding.EncodeToString(ipsecCryptoKey),
		hex.EncodeToString(ipsecCryptoKey),
		base64.StdEncoding.EncodeToString(ipsecIntegKey),
		hex.EncodeToString(ipsecIntegKey),
	}
	for _, secret := range forbiddenSecrets {
		if strings.Contains(logText, secret) {
			t.Fatalf("stub JSONL log leaked key material %q", secret)
		}
	}

	// Short-frame negative checks across representative handlers return decode errors cleanly.
	shortCases := []string{
		"gre_tunnel_add_del",
		"wireguard_peer_add",
		"classify_add_del_session",
		"nat44_add_del_address_range",
		"ipsec_sad_entry_add_del_v3",
		"vrrp_vr_add_del",
	}
	for _, name := range shortCases {
		if _, _, _, shortErr := state.handle(name, 999, []byte{1, 2}); shortErr == nil {
			t.Errorf("%s accepted 2-byte truncated body, want error", name)
		}
	}
}
