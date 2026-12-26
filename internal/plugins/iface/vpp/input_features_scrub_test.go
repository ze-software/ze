// Design: docs/architecture/mpls/mpls-kernel.md -- VPP per-index MPLS input and IPv4 uRPF scrubbing on create and delete
// Related: delete.go -- clearNewInputFeaturesLocked, releaseInputFeatures, deleteInterfaceLocked
// Related: kept.go -- finishCreateLocked
// Related: ifacevpp.go -- CreateVLAN

package ifacevpp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/urpf"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
)

// scrubVPP models VPP's persistent per-sw_if_index MPLS enable count and IPv4
// uRPF mode across create/delete cycles for every interface kind.
type scrubVPP struct {
	links       map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	mplsCount   map[interface_types.InterfaceIndex]int
	urpfMode    map[interface_types.InterfaceIndex]urpf.UrpfMode
	mplsActive  map[interface_types.InterfaceIndex]bool
	urpfActive  map[interface_types.InterfaceIndex]bool
	nextIdx     interface_types.InterfaceIndex
	mplsOffs    []interface_types.InterfaceIndex
	urpfOffs    []interface_types.InterfaceIndex
	underflow   bool
	deleteCalls []string
}

var _ api.Channel = (*scrubVPP)(nil)

const scrubReusedIdx = interface_types.InterfaceIndex(20)

func newScrubVPP() *scrubVPP {
	return &scrubVPP{
		links:      map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{},
		mplsCount:  map[interface_types.InterfaceIndex]int{},
		urpfMode:   map[interface_types.InterfaceIndex]urpf.UrpfMode{},
		mplsActive: map[interface_types.InterfaceIndex]bool{},
		urpfActive: map[interface_types.InterfaceIndex]bool{},
		nextIdx:    scrubReusedIdx,
	}
}

func (v *scrubVPP) SendRequest(msg api.Message) api.RequestCtx {
	return &scrubReqCtx{v: v, req: msg}
}

func (v *scrubVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	var rows []api.Message
	switch dump := msg.(type) {
	case *interfaces.SwInterfaceDump:
		for _, idx := range slices.Sorted(maps.Keys(v.links)) {
			if dump.SwIfIndex != allSwIfIndex && dump.SwIfIndex != idx {
				continue
			}
			d := v.links[idx]
			rows = append(rows, &d)
		}
	case *mpls.MplsInterfaceDump:
		for _, idx := range slices.Sorted(maps.Keys(v.mplsCount)) {
			if v.mplsCount[idx] > 0 {
				rows = append(rows, &mpls.MplsInterfaceDetails{SwIfIndex: idx})
			}
		}
	case *urpf.UrpfInterfaceDump:
		for _, idx := range slices.Sorted(maps.Keys(v.urpfMode)) {
			if v.urpfMode[idx] != urpf.URPF_API_MODE_OFF {
				rows = append(rows, &urpf.UrpfInterfaceDetails{
					SwIfIndex: idx,
					IsInput:   true,
					Af:        ip_types.ADDRESS_IP4,
					Mode:      v.urpfMode[idx],
				})
			}
		}
	}
	return &scrubMultiCtx{rows: rows}
}

func (v *scrubVPP) SubscribeNotification(_ chan api.Message, _ api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("not implemented")
}
func (v *scrubVPP) SetReplyTimeout(time.Duration)          {}
func (v *scrubVPP) CheckCompatiblity(...api.Message) error { return nil }
func (v *scrubVPP) Close()                                 {}

type scrubReqCtx struct {
	v   *scrubVPP
	req api.Message
}

func (r *scrubReqCtx) ReceiveReply(reply api.Message) error {
	v := r.v
	switch req := r.req.(type) {
	case *interfaces.CreateLoopback:
		idx := v.nextIdx
		v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: fmt.Sprintf("loop%d", idx),
			InterfaceDevType: vppDevClassLoopback, LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0},
		}
		if out, ok := reply.(*interfaces.CreateLoopbackReply); ok {
			out.SwIfIndex = idx
		}
	case *interfaces.CreateVlanSubif:
		idx := v.nextIdx
		v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex: idx, SupSwIfIndex: uint32(req.SwIfIndex), Type: interface_types.IF_API_TYPE_SUB,
			SubOuterVlanID: uint16(req.VlanID), InterfaceName: fmt.Sprintf("xe0.%d", req.VlanID),
			LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0},
		}
		if out, ok := reply.(*interfaces.CreateVlanSubifReply); ok {
			out.SwIfIndex = idx
		}
	case *bond.BondCreate2:
		idx := v.nextIdx
		v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "BondEthernet0", InterfaceDevType: iface.TypeBond,
		}
		if out, ok := reply.(*bond.BondCreate2Reply); ok {
			out.SwIfIndex = idx
		}
	case *bond.BondDelete:
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.SwIfIndex)
		delete(v.mplsActive, req.SwIfIndex)
		delete(v.urpfActive, req.SwIfIndex)
	case *gre.GreTunnelAddDel:
		if req.IsAdd {
			idx := v.nextIdx
			v.links[idx] = interfaces.SwInterfaceDetails{
				SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "gre0", InterfaceDevType: vppDevClassGRE,
			}
			if out, ok := reply.(*gre.GreTunnelAddDelReply); ok {
				out.SwIfIndex = idx
			}
			return nil
		}
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.Tunnel.SwIfIndex)
		delete(v.mplsActive, req.Tunnel.SwIfIndex)
		delete(v.urpfActive, req.Tunnel.SwIfIndex)
	case *ipip.IpipAddTunnel:
		idx := v.nextIdx
		v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "ipip0", InterfaceDevType: vppDevClassIPIP,
		}
		if out, ok := reply.(*ipip.IpipAddTunnelReply); ok {
			out.SwIfIndex = idx
		}
	case *ipip.IpipDelTunnel:
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.SwIfIndex)
		delete(v.mplsActive, req.SwIfIndex)
		delete(v.urpfActive, req.SwIfIndex)
	case *vlib.AddNodeNext:
		if out, ok := reply.(*vlib.AddNodeNextReply); ok {
			out.NextIndex = fakeEthernetInputNext
		}
	case *vxlan.VxlanAddDelTunnelV3:
		if req.IsAdd {
			idx := v.nextIdx
			v.links[idx] = interfaces.SwInterfaceDetails{
				SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "vxlan_tunnel0", InterfaceDevType: vppDevClassVxlan,
			}
			if out, ok := reply.(*vxlan.VxlanAddDelTunnelV3Reply); ok {
				out.SwIfIndex = idx
			}
			return nil
		}
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		idx := interface_types.InterfaceIndex(req.Instance)
		delete(v.links, idx)
		delete(v.mplsActive, idx)
		delete(v.urpfActive, idx)
	case *wireguard.WireguardInterfaceCreate:
		idx := v.nextIdx
		v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex: idx, SupSwIfIndex: uint32(idx), InterfaceName: "wg0", InterfaceDevType: vppDevClassWireguard,
		}
		if out, ok := reply.(*wireguard.WireguardInterfaceCreateReply); ok {
			out.SwIfIndex = idx
		}
	case *wireguard.WireguardInterfaceDelete:
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.SwIfIndex)
		delete(v.mplsActive, req.SwIfIndex)
		delete(v.urpfActive, req.SwIfIndex)
	case *interfaces.DeleteSubif:
		d, held := v.links[req.SwIfIndex]
		if !held || d.Type != interface_types.IF_API_TYPE_SUB {
			return api.INVALID_SUB_SW_IF_INDEX
		}
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.SwIfIndex)
		delete(v.mplsActive, req.SwIfIndex)
		delete(v.urpfActive, req.SwIfIndex)
	case *interfaces.DeleteLoopback:
		d, held := v.links[req.SwIfIndex]
		if !held || d.InterfaceDevType != vppDevClassLoopback {
			return api.INVALID_SW_IF_INDEX
		}
		v.deleteCalls = append(v.deleteCalls, req.GetMessageName())
		delete(v.links, req.SwIfIndex)
		delete(v.mplsActive, req.SwIfIndex)
		delete(v.urpfActive, req.SwIfIndex)
	case *interfaces.SwInterfaceTagAddDel:
		if d, held := v.links[req.SwIfIndex]; held {
			if req.IsAdd {
				d.Tag = req.Tag
			} else {
				d.Tag = ""
			}
			v.links[req.SwIfIndex] = d
		}
	case *mpls.SwInterfaceSetMplsEnable:
		if req.Enable {
			v.mplsCount[req.SwIfIndex]++
			if v.mplsCount[req.SwIfIndex] == 1 {
				v.mplsActive[req.SwIfIndex] = true
			}
			return nil
		}
		v.mplsOffs = append(v.mplsOffs, req.SwIfIndex)
		if v.mplsCount[req.SwIfIndex] == 0 {
			v.underflow = true
			return nil
		}
		v.mplsCount[req.SwIfIndex]--
		if v.mplsCount[req.SwIfIndex] == 0 {
			v.mplsActive[req.SwIfIndex] = false
		}
	case *urpf.UrpfUpdate:
		if req.Mode == urpf.URPF_API_MODE_OFF {
			v.urpfOffs = append(v.urpfOffs, req.SwIfIndex)
		}
		if v.urpfMode[req.SwIfIndex] == req.Mode {
			return nil
		}
		v.urpfMode[req.SwIfIndex] = req.Mode
		v.urpfActive[req.SwIfIndex] = req.Mode != urpf.URPF_API_MODE_OFF
	}
	return nil
}

type scrubMultiCtx struct {
	rows []api.Message
	pos  int
}

func (m *scrubMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.rows) {
		return true, nil
	}
	row := m.rows[m.pos]
	m.pos++
	switch dst := msg.(type) {
	case *interfaces.SwInterfaceDetails:
		if src, ok := row.(*interfaces.SwInterfaceDetails); ok {
			*dst = *src
		}
	case *mpls.MplsInterfaceDetails:
		if src, ok := row.(*mpls.MplsInterfaceDetails); ok {
			*dst = *src
		}
	case *urpf.UrpfInterfaceDetails:
		if src, ok := row.(*urpf.UrpfInterfaceDetails); ok {
			*dst = *src
		}
	}
	return false, nil
}

type scrubKindCase struct {
	name   string
	ifName string
	create func(*vppBackendImpl) error
}

func scrubKindCases() []scrubKindCase {
	return []scrubKindCase{
		{
			name: "dummy", ifName: "dum0",
			create: func(b *vppBackendImpl) error { return b.CreateDummy("dum0") },
		},
		{
			name: "vlan", ifName: "xe0.100",
			create: func(b *vppBackendImpl) error { return b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100}) },
		},
		{
			name: "bond", ifName: "bond0",
			create: func(b *vppBackendImpl) error {
				return b.CreateBond(iface.BondSpec{Name: "bond0", Mode: iface.BondModeActiveBackup})
			},
		},
		{
			name: "gre", ifName: "gre0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{Name: "gre0", Kind: iface.TunnelKindGRE, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2"})
			},
		},
		{
			name: "ipip", ifName: "ipip0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{Name: "ipip0", Kind: iface.TunnelKindIPIP, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2"})
			},
		},
		{
			name: "vxlan", ifName: "vx0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{Name: "vx0", Kind: iface.TunnelKindVxlan, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2", VNI: 42, VNISet: true})
			},
		},
		{
			name: "wireguard", ifName: "wg0",
			create: func(b *vppBackendImpl) error {
				return b.ConfigureWireguardDevice(iface.WireguardSpec{Name: "wg0", PrivateKey: wgKey(0x33), SourceAddress: wgSource})
			},
		},
	}
}

func newScrubBackend(v *scrubVPP) *vppBackendImpl {
	v.links[3] = interfaces.SwInterfaceDetails{
		SwIfIndex: 3, SupSwIfIndex: 3, InterfaceName: "xe0", LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0},
	}
	b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.names.Add("xe0", 3, "xe0")
	return b
}

// TestVPPClearNewInputFeatures validates AC-12 of
// spec-dataplane-seams-2-backend-typed-index:
//   - finishCreateLocked and CreateVLAN scrub residual per-sw_if_index MPLS
//     input and IPv4 uRPF state left on a reused VPP index so subsequent
//     ReplaceMPLSInput / ReplaceIPv4RPF re-install active features.
//   - When VPP reports the newly allocated index clean, zero disable RPCs are
//     sent (never underflowing VPP's MPLS enable reference count).
//   - DeleteInterface runs releaseInputFeatures on every verified delete
//     including kind-specific deleters, and sends zero feature disables when
//     refusing a stale sw_if_index.
//
// VALIDATES: AC-12 -- create-time scrubbing and delete-time feature release.
// PREVENTS: a reused sw_if_index inheriting stale VPP MPLS/uRPF counters that
// cause ReplaceMPLSInput/ReplaceIPv4RPF to skip enabling active dataplane
// features, or underflowing VPP's MPLS enable counter on a clean index.
func TestVPPClearNewInputFeatures(t *testing.T) {
	const reusedIdx = scrubReusedIdx

	t.Run("residual_mpls_and_urpf_scrubbed_on_create", func(t *testing.T) {
		for _, tc := range scrubKindCases() {
			t.Run(tc.name, func(t *testing.T) {
				openLCPDump(t, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
				v := newScrubVPP()
				// Residual counters left behind by an external delete on index 20:
				// counters are non-zero while active dataplane features are off.
				v.mplsCount[reusedIdx] = 1
				v.urpfMode[reusedIdx] = urpf.URPF_API_MODE_STRICT
				b := newScrubBackend(v)

				if err := tc.create(b); err != nil {
					t.Fatalf("create %s: %v", tc.name, err)
				}
				if v.underflow {
					t.Fatal("MPLS disable underflowed counter")
				}
				if !slices.Equal(v.mplsOffs, []interface_types.InterfaceIndex{reusedIdx}) {
					t.Fatalf("MPLS disables = %v, want [%d]", v.mplsOffs, reusedIdx)
				}
				if !slices.Equal(v.urpfOffs, []interface_types.InterfaceIndex{reusedIdx}) {
					t.Fatalf("uRPF disables = %v, want [%d]", v.urpfOffs, reusedIdx)
				}
				if v.mplsCount[reusedIdx] != 0 || v.urpfMode[reusedIdx] != urpf.URPF_API_MODE_OFF {
					t.Fatalf("post-scrub state: mpls=%d urpf=%v, want 0/OFF", v.mplsCount[reusedIdx], v.urpfMode[reusedIdx])
				}

				// Now applying MPLS and uRPF must activate the dataplane features.
				if err := b.ReplaceMPLSInput([]string{tc.ifName}); err != nil {
					t.Fatalf("ReplaceMPLSInput: %v", err)
				}
				if err := b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: tc.ifName, Mode: iface.RPFStrict}}); err != nil {
					t.Fatalf("ReplaceIPv4RPF: %v", err)
				}
				if !v.mplsActive[reusedIdx] || !v.urpfActive[reusedIdx] {
					t.Fatalf("features not active after reapply: mpls=%t urpf=%t", v.mplsActive[reusedIdx], v.urpfActive[reusedIdx])
				}
			})
		}
	})

	t.Run("clean_index_sends_zero_disable_rpcs", func(t *testing.T) {
		for _, tc := range scrubKindCases() {
			t.Run(tc.name, func(t *testing.T) {
				v := newScrubVPP()
				b := newScrubBackend(v)

				if err := tc.create(b); err != nil {
					t.Fatalf("create %s: %v", tc.name, err)
				}
				if v.underflow {
					t.Fatal("MPLS disable underflowed on clean index")
				}
				if len(v.mplsOffs) != 0 {
					t.Fatalf("clean create sent MPLS disables: %v", v.mplsOffs)
				}
				if len(v.urpfOffs) != 0 {
					t.Fatalf("clean create sent uRPF disables: %v", v.urpfOffs)
				}
			})
		}
	})

	t.Run("delete_releases_input_features_for_every_kind", func(t *testing.T) {
		for _, tc := range scrubKindCases() {
			t.Run(tc.name, func(t *testing.T) {
				openLCPDump(t, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
				v := newScrubVPP()
				b := newScrubBackend(v)

				if err := tc.create(b); err != nil {
					t.Fatalf("create %s: %v", tc.name, err)
				}
				if err := b.ReplaceMPLSInput([]string{tc.ifName}); err != nil {
					t.Fatalf("ReplaceMPLSInput: %v", err)
				}
				if err := b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: tc.ifName, Mode: iface.RPFStrict}}); err != nil {
					t.Fatalf("ReplaceIPv4RPF: %v", err)
				}
				v.mplsOffs, v.urpfOffs = nil, nil

				if err := b.DeleteInterface(tc.ifName); err != nil {
					t.Fatalf("DeleteInterface(%s): %v", tc.ifName, err)
				}
				if v.underflow {
					t.Fatal("MPLS disable underflowed during DeleteInterface")
				}
				if v.mplsCount[reusedIdx] != 0 || v.urpfMode[reusedIdx] != urpf.URPF_API_MODE_OFF {
					t.Fatalf("DeleteInterface(%s) left mpls=%d urpf=%v, want 0/OFF", tc.ifName, v.mplsCount[reusedIdx], v.urpfMode[reusedIdx])
				}
				if len(v.deleteCalls) != 1 {
					t.Fatalf("delete calls = %v, want 1 kind-specific delete", v.deleteCalls)
				}
			})
		}
	})

	t.Run("stale_delete_preserves_current_occupant_features", func(t *testing.T) {
		openLCPDump(t, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
		v := newScrubVPP()
		b := newScrubBackend(v)

		if err := b.CreateTunnel(iface.TunnelSpec{
			Name: "tunA", Kind: iface.TunnelKindGRE, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2",
		}); err != nil {
			t.Fatalf("CreateTunnel: %v", err)
		}
		if err := b.ReplaceMPLSInput([]string{"tunA"}); err != nil {
			t.Fatalf("ReplaceMPLSInput: %v", err)
		}
		if err := b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: "tunA", Mode: iface.RPFStrict}}); err != nil {
			t.Fatalf("ReplaceIPv4RPF: %v", err)
		}
		// Swap index 20's tag to a new occupant tunB.
		link := v.links[reusedIdx]
		link.Tag = madeTagPrefix + "tunB"
		v.links[reusedIdx] = link
		v.mplsOffs, v.urpfOffs, v.deleteCalls = nil, nil, nil

		err := b.DeleteInterface("tunA")
		if !errors.Is(err, iface.ErrStaleInterfaceIndex) {
			t.Fatalf("DeleteInterface(tunA) = %v, want ErrStaleInterfaceIndex", err)
		}
		if len(v.mplsOffs) != 0 || len(v.urpfOffs) != 0 || len(v.deleteCalls) != 0 {
			t.Fatalf("stale delete touched VPP: mplsOffs=%v urpfOffs=%v deletes=%v", v.mplsOffs, v.urpfOffs, v.deleteCalls)
		}
		if !v.mplsActive[reusedIdx] || !v.urpfActive[reusedIdx] {
			t.Fatalf("stale delete disabled current occupant's features: mpls=%t urpf=%t", v.mplsActive[reusedIdx], v.urpfActive[reusedIdx])
		}
	})
}
