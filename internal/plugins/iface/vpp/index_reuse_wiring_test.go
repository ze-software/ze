// Design: docs/architecture/iface/logical-name-resolution.md -- VPP sw_if_index reuse verification and monitor safety
// Related: ifacevpp.go -- resolveVerifiedLocked, opMu, CreateVLAN
// Related: delete.go -- deleteInterfaceLocked, deleteByKindLocked
// Related: monitor.go -- handleEvent, clearMonitorAddresses
// Related: naming.go -- evictNameOnly, consumeReleased, removeReported

package ifacevpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/qos"
	"go.fd.io/govpp/binapi/span"
	"go.fd.io/govpp/binapi/urpf"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/opererr"
)

// reuseVPP is a thread-safe VPP channel fake covering every mutator, creator,
// deleter, dump, and monitor notification needed to test sw_if_index reuse.
type reuseVPP struct {
	mu           sync.Mutex
	links        map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	addrs        map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix
	nextIdx      interface_types.InterfaceIndex
	forceNextIdx interface_types.InterfaceIndex
	mutations    []api.Message
	notif        chan api.Message
	failSetFlags error
}

var _ api.Channel = (*reuseVPP)(nil)

func newReuseVPP() *reuseVPP {
	return &reuseVPP{
		links:   map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{},
		addrs:   map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix{},
		nextIdx: 10,
	}
}

func (v *reuseVPP) allocLocked() interface_types.InterfaceIndex {
	if v.forceNextIdx != 0 {
		idx := v.forceNextIdx
		v.forceNextIdx = 0
		return idx
	}
	idx := v.nextIdx
	for {
		if _, used := v.links[idx]; !used {
			v.nextIdx = idx + 1
			return idx
		}
		idx++
	}
}

func (v *reuseVPP) resetMutations() {
	v.mu.Lock()
	v.mutations = nil
	v.mu.Unlock()
}

func (v *reuseVPP) recordedMutations() []api.Message {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.mutations)
}

func (v *reuseVPP) setLink(d interfaces.SwInterfaceDetails) {
	v.mu.Lock()
	v.links[d.SwIfIndex] = d
	v.mu.Unlock()
}

func (v *reuseVPP) removeLink(idx interface_types.InterfaceIndex) {
	v.mu.Lock()
	delete(v.links, idx)
	delete(v.addrs, idx)
	v.mu.Unlock()
}

func (v *reuseVPP) push(ev *interfaces.SwInterfaceEvent) {
	v.mu.Lock()
	ch := v.notif
	v.mu.Unlock()
	if ch != nil {
		ch <- ev
	}
}

func (v *reuseVPP) SendRequest(msg api.Message) api.RequestCtx {
	return &reuseReqCtx{v: v, req: msg}
}

func (v *reuseVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch dump := msg.(type) {
	case *interfaces.SwInterfaceDump:
		var rows []api.Message
		for _, idx := range slices.Sorted(maps.Keys(v.links)) {
			if dump.SwIfIndex != allSwIfIndex && dump.SwIfIndex != idx {
				continue
			}
			d := v.links[idx]
			rows = append(rows, &d)
		}
		return &reuseMultiCtx{rows: rows}
	case *ip.IPAddressDump:
		var rows []api.Message
		for _, p := range v.addrs[dump.SwIfIndex] {
			if (p.Address.Af == ip_types.ADDRESS_IP6) == dump.IsIPv6 {
				rows = append(rows, &ip.IPAddressDetails{SwIfIndex: dump.SwIfIndex, Prefix: p})
			}
		}
		return &reuseMultiCtx{rows: rows}
	default:
		return &reuseMultiCtx{}
	}
}

func (v *reuseVPP) SubscribeNotification(notif chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	v.mu.Lock()
	if _, isDAD := event.(*ip6_dad.IP6DadEvent); !isDAD {
		v.notif = notif
	}
	v.mu.Unlock()
	return &reuseSub{v: v, notif: notif}, nil
}

func (v *reuseVPP) SetReplyTimeout(time.Duration)          {}
func (v *reuseVPP) CheckCompatiblity(...api.Message) error { return nil }
func (v *reuseVPP) Close()                                 {}

type reuseSub struct {
	v     *reuseVPP
	notif chan api.Message
	once  sync.Once
}

func (s *reuseSub) Unsubscribe() error {
	s.once.Do(func() {
		s.v.mu.Lock()
		if s.v.notif == s.notif {
			s.v.notif = nil
		}
		s.v.mu.Unlock()
		close(s.notif)
	})
	return nil
}

type reuseReqCtx struct {
	v   *reuseVPP
	req api.Message
}

func (r *reuseReqCtx) ReceiveReply(reply api.Message) error {
	r.v.mu.Lock()
	defer r.v.mu.Unlock()

	if _, isWant := r.req.(*interfaces.WantInterfaceEvents); !isWant {
		r.v.mutations = append(r.v.mutations, r.req)
	}

	switch req := r.req.(type) {
	case *interfaces.CreateLoopback:
		idx := r.v.allocLocked()
		r.v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    fmt.Sprintf("loop%d", idx),
			InterfaceDevType: vppDevClassLoopback,
			LinkMtu:          1500,
			Mtu:              []uint32{1500, 0, 0, 0},
		}
		if out, ok := reply.(*interfaces.CreateLoopbackReply); ok {
			out.SwIfIndex = idx
		}
	case *interfaces.CreateVlanSubif:
		idx := r.v.allocLocked()
		r.v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:      idx,
			SupSwIfIndex:   uint32(req.SwIfIndex),
			Type:           interface_types.IF_API_TYPE_SUB,
			SubOuterVlanID: uint16(req.VlanID),
			InterfaceName:  fmt.Sprintf("sub%d.%d", req.SwIfIndex, req.VlanID),
			LinkMtu:        1500,
			Mtu:            []uint32{1500, 0, 0, 0},
		}
		if out, ok := reply.(*interfaces.CreateVlanSubifReply); ok {
			out.SwIfIndex = idx
		}
	case *bond.BondCreate2:
		idx := r.v.allocLocked()
		r.v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    fmt.Sprintf("BondEthernet%d", idx),
			InterfaceDevType: iface.TypeBond,
		}
		if out, ok := reply.(*bond.BondCreate2Reply); ok {
			out.SwIfIndex = idx
		}
	case *bond.BondDelete:
		delete(r.v.links, req.SwIfIndex)
		delete(r.v.addrs, req.SwIfIndex)
	case *gre.GreTunnelAddDel:
		if req.IsAdd {
			idx := r.v.allocLocked()
			r.v.links[idx] = interfaces.SwInterfaceDetails{
				SwIfIndex:        idx,
				SupSwIfIndex:     uint32(idx),
				InterfaceName:    fmt.Sprintf("gre%d", idx),
				InterfaceDevType: vppDevClassGRE,
			}
			if out, ok := reply.(*gre.GreTunnelAddDelReply); ok {
				out.SwIfIndex = idx
			}
			return nil
		}
		delete(r.v.links, req.Tunnel.SwIfIndex)
		delete(r.v.addrs, req.Tunnel.SwIfIndex)
	case *ipip.IpipAddTunnel:
		idx := r.v.allocLocked()
		r.v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    fmt.Sprintf("ipip%d", idx),
			InterfaceDevType: vppDevClassIPIP,
		}
		if out, ok := reply.(*ipip.IpipAddTunnelReply); ok {
			out.SwIfIndex = idx
		}
	case *ipip.IpipDelTunnel:
		delete(r.v.links, req.SwIfIndex)
		delete(r.v.addrs, req.SwIfIndex)
	case *vlib.AddNodeNext:
		if out, ok := reply.(*vlib.AddNodeNextReply); ok {
			out.NextIndex = fakeEthernetInputNext
		}
	case *vxlan.VxlanAddDelTunnelV3:
		if req.IsAdd {
			idx := r.v.allocLocked()
			r.v.links[idx] = interfaces.SwInterfaceDetails{
				SwIfIndex:        idx,
				SupSwIfIndex:     uint32(idx),
				InterfaceName:    fmt.Sprintf("vxlan_tunnel%d", idx),
				InterfaceDevType: vppDevClassVxlan,
			}
			if out, ok := reply.(*vxlan.VxlanAddDelTunnelV3Reply); ok {
				out.SwIfIndex = idx
			}
			return nil
		}
		idx := interface_types.InterfaceIndex(req.Instance)
		delete(r.v.links, idx)
		delete(r.v.addrs, idx)
	case *wireguard.WireguardInterfaceCreate:
		idx := r.v.allocLocked()
		r.v.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    fmt.Sprintf("wg%d", idx),
			InterfaceDevType: vppDevClassWireguard,
		}
		if out, ok := reply.(*wireguard.WireguardInterfaceCreateReply); ok {
			out.SwIfIndex = idx
		}
	case *wireguard.WireguardInterfaceDelete:
		delete(r.v.links, req.SwIfIndex)
		delete(r.v.addrs, req.SwIfIndex)
	case *interfaces.SwInterfaceTagAddDel:
		if d, held := r.v.links[req.SwIfIndex]; held {
			if req.IsAdd {
				d.Tag = req.Tag
			} else {
				d.Tag = ""
			}
			r.v.links[req.SwIfIndex] = d
		}
	case *interfaces.DeleteSubif:
		d, held := r.v.links[req.SwIfIndex]
		if !held || d.Type != interface_types.IF_API_TYPE_SUB {
			return api.INVALID_SUB_SW_IF_INDEX
		}
		delete(r.v.links, req.SwIfIndex)
		delete(r.v.addrs, req.SwIfIndex)
	case *interfaces.DeleteLoopback:
		d, held := r.v.links[req.SwIfIndex]
		if !held || d.InterfaceDevType != vppDevClassLoopback {
			return api.INVALID_SW_IF_INDEX
		}
		delete(r.v.links, req.SwIfIndex)
		delete(r.v.addrs, req.SwIfIndex)
	case *interfaces.SwInterfaceSetFlags:
		if r.v.failSetFlags != nil {
			return r.v.failSetFlags
		}
		if d, held := r.v.links[req.SwIfIndex]; held {
			d.Flags = req.Flags
			r.v.links[req.SwIfIndex] = d
		}
	case *interfaces.SwInterfaceAddDelAddress:
		cur := r.v.addrs[req.SwIfIndex]
		if req.IsAdd {
			cur = append(cur, req.Prefix)
		} else {
			cur = slices.DeleteFunc(cur, func(p ip_types.AddressWithPrefix) bool { return p == req.Prefix })
		}
		r.v.addrs[req.SwIfIndex] = cur
	case *l2.BridgeDomainAddDelV2, *l2.SwInterfaceSetL2Bridge,
		*bond.BondAddMember, *bond.BondDetachMember,
		*span.SwInterfaceSpanEnableDisable,
		*interfaces.SwInterfaceSetMtu, *interfaces.HwInterfaceSetMtu,
		*interfaces.SwInterfaceSetMacAddress, *interfaces.SwInterfaceClearStats,
		*qos.QosRecordEnableDisable, *qos.QosEgressMapUpdate, *qos.QosEgressMapDelete, *qos.QosMarkEnableDisable,
		*mpls.MplsTableAddDel, *mpls.SwInterfaceSetMplsEnable,
		*urpf.UrpfUpdate, *lcp.LcpItfPairAddDel,
		*interfaces.WantInterfaceEvents:
	}
	return nil
}

type reuseMultiCtx struct {
	rows []api.Message
	pos  int
}

func (m *reuseMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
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
	case *ip.IPAddressDetails:
		if src, ok := row.(*ip.IPAddressDetails); ok {
			*dst = *src
		}
	}
	return false, nil
}

func requireStaleIndexRefusal(t *testing.T, err error, wantName, wantIdx, wantOccupant string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want ErrStaleInterfaceIndex for %q", wantName)
	}
	if !errors.Is(err, iface.ErrStaleInterfaceIndex) {
		t.Fatalf("err = %v, want errors.Is(err, iface.ErrStaleInterfaceIndex)", err)
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("err type = %T, want *opererr.Error", err)
	}
	combined := opErr.Error()
	for _, want := range []string{wantName, wantIdx, wantOccupant} {
		if !strings.Contains(combined, want) {
			t.Errorf("error %q does not mention %q", combined, want)
		}
	}
}

// TestVPPIndexReuseMonitorAndScrubWiring validates AC-7, AC-9, AC-10, and
// AC-12 of spec-dataplane-seams-2-backend-typed-index across the VPP backend:
//   - Every mutator, GetLink, and DeleteInterface (including kind-specific
//     parameterized deleters) verifies VPP identity via resolveVerifiedLocked
//     under opMu before issuing any mutating or delete RPC.
//   - Identity mismatch evicts only the stale name mapping, preserves the live
//     occupant's reverse mapping, sends zero mutating/delete RPCs, and returns
//     *opererr.Error wrapping iface.ErrStaleInterfaceIndex.
//   - Missed external delete (clean 0-row SwInterfaceDump) evicts the stale
//     mapping and returns wrapped iface.ErrInterfaceNotFound.
//   - Monitor ev.Deleted preserves a live reused occupant's addresses and emits
//     no spurious EventDown both when Ze released the index and when an
//     external delete+recreate raced ahead of ev.Deleted.
//   - Concurrent mutators, deletes, creates, LinuxControlDevice, and monitor
//     events remain deadlock-free and race-free under opMu.
//
// VALIDATES: AC-7, AC-9, AC-10, AC-12 -- fail-closed sw_if_index verification.
// PREVENTS: mutating or deleting the wrong interface after VPP reuses a freed
// sw_if_index, or wiping a reused interface's addresses on a delayed event.
func TestVPPIndexReuseMonitorAndScrubWiring(t *testing.T) {
	t.Run("mutators_refuse_stale_ze_created_index", func(t *testing.T) {
		withLCPSettings(t, vppcomp.LCPSettings{Enabled: true})
		openLCPDump(t, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})

		setupStale := func(t *testing.T) (*reuseVPP, *vppBackendImpl) {
			t.Helper()
			v := newReuseVPP()
			v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 1, SupSwIfIndex: 1, InterfaceName: "xe0"})
			v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 2, SupSwIfIndex: 2, InterfaceName: "bond0", Tag: madeTagPrefix + "bond0"})
			b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap(), bridgeDomains: map[string]uint32{}}}
			b.populate.Do(func() {})
			b.names.Add("xe0", 1, "xe0")
			b.names.Add("bond0", 2, "bond0")
			b.recordMade("bond0")
			if err := b.CreateBridge("br0"); err != nil {
				t.Fatalf("CreateBridge: %v", err)
			}
			v.forceNextIdx = 10
			if err := b.CreateDummy("dumA"); err != nil {
				t.Fatalf("CreateDummy(dumA): %v", err)
			}
			// Simulate mirror & hostSide record pointing at dumA so RemoveMirror / RemoveHostSide execute.
			b.recordMirror("dumA", "xe0", false)
			b.hostSides.setPlace(pairPlace{kind: placeOwn})
			b.hostSides.record(10, &hostPair{hostName: "dumA", owner: ownerZe, kind: iface.HostSideOwned})

			// Externally replace sw_if_index 10 with a brand-new Ze interface "dumB".
			v.setLink(interfaces.SwInterfaceDetails{
				SwIfIndex:        10,
				SupSwIfIndex:     10,
				InterfaceName:    "loop99",
				InterfaceDevType: vppDevClassLoopback,
				Tag:              madeTagPrefix + "dumB",
			})
			b.names.mu.Lock()
			b.names.toIndex["dumB"] = 10
			b.names.toName[10] = "dumB"
			b.names.mu.Unlock()
			b.recordMade("dumB")
			v.resetMutations()
			return v, b
		}

		cases := []struct {
			name string
			call func(*vppBackendImpl) error
		}{
			{"AddAddress", func(b *vppBackendImpl) error { return b.AddAddress("dumA", "192.0.2.1/24") }},
			{"RemoveAddress", func(b *vppBackendImpl) error { return b.RemoveAddress("dumA", "192.0.2.1/24") }},
			{"SetAdminUp", func(b *vppBackendImpl) error { return b.SetAdminUp("dumA") }},
			{"SetAdminDown", func(b *vppBackendImpl) error { return b.SetAdminDown("dumA") }},
			{"SetMTU", func(b *vppBackendImpl) error { return b.SetMTU("dumA", 1400) }},
			{"SetMACAddress", func(b *vppBackendImpl) error { return b.SetMACAddress("dumA", "02:00:00:00:00:10") }},
			{"UpdateVLANQoSMap", func(b *vppBackendImpl) error { return b.UpdateVLANQoSMap("dumA", nil, map[uint32]uint32{1: 1}) }},
			{"ReplaceMPLSInput", func(b *vppBackendImpl) error { return b.ReplaceMPLSInput([]string{"dumA"}) }},
			{"ReplaceIPv4RPF", func(b *vppBackendImpl) error {
				return b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: "dumA", Mode: iface.RPFStrict}})
			}},
			{"SetupMirror", func(b *vppBackendImpl) error { return b.SetupMirror("dumA", "xe0", true, false) }},
			{"RemoveMirror", func(b *vppBackendImpl) error { return b.RemoveMirror("dumA") }},
			{"BondAddMember", func(b *vppBackendImpl) error { return b.BondAddMember("bond0", "dumA", iface.BondSpec{}) }},
			{"BondDelMember", func(b *vppBackendImpl) error { return b.BondDelMember("dumA") }},
			{"EnsureHostSide", func(b *vppBackendImpl) error {
				_, err := b.EnsureHostSide(iface.HostSideRequest{Interface: "dumA", Configured: "dumA", HostName: "dumA", Kind: iface.HostSideOwned})
				return err
			}},
			{"RemoveHostSide", func(b *vppBackendImpl) error {
				_, err := b.RemoveHostSide("dumA")
				return err
			}},
			{"ConfigureWireguardDevice", func(b *vppBackendImpl) error {
				return b.ConfigureWireguardDevice(iface.WireguardSpec{Name: "dumA", PrivateKey: wgKey(0x11), SourceAddress: wgSource})
			}},
			{"BridgeAddPort", func(b *vppBackendImpl) error { return b.BridgeAddPort("br0", "dumA") }},
			{"BridgeDelPort", func(b *vppBackendImpl) error { return b.BridgeDelPort("dumA") }},
			{"ResetCounters", func(b *vppBackendImpl) error { return b.ResetCounters("dumA") }},
			{"GetLink", func(b *vppBackendImpl) error { _, err := b.GetLink("dumA"); return err }},
			{"DeleteInterface", func(b *vppBackendImpl) error { return b.DeleteInterface("dumA") }},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				v, b := setupStale(t)
				err := tc.call(b)
				requireStaleIndexRefusal(t, err, "dumA", "10", "ze:dumB")
				if muts := v.recordedMutations(); len(muts) != 0 {
					t.Fatalf("%s sent mutations after stale-index refusal: %v", tc.name, messageNames(muts))
				}
				if _, held := b.names.lookupIndex("dumA"); held {
					t.Errorf("%s did not evict stale toIndex[dumA]", tc.name)
				}
				if liveName, ok := b.names.lookupName(10); !ok || liveName != "dumB" {
					t.Errorf("%s corrupted live toName[10]: got (%q, %v), want (\"dumB\", true)", tc.name, liveName, ok)
				}
				if liveIdx, ok := b.names.lookupIndex("dumB"); !ok || liveIdx != 10 {
					t.Errorf("%s corrupted live toIndex[dumB]: got (%d, %v), want (10, true)", tc.name, liveIdx, ok)
				}
			})
		}
	})

	t.Run("parameterized_deleters_and_vlan_r1_ordering", func(t *testing.T) {
		kinds := []struct {
			name    string
			ifName  string
			wantDel string
			create  func(*vppBackendImpl) error
		}{
			{
				name: "gre", ifName: "greA", wantDel: "gre_tunnel_add_del",
				create: func(b *vppBackendImpl) error {
					return b.CreateTunnel(iface.TunnelSpec{Name: "greA", Kind: iface.TunnelKindGRE, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2"})
				},
			},
			{
				name: "ipip", ifName: "ipipA", wantDel: "ipip_del_tunnel",
				create: func(b *vppBackendImpl) error {
					return b.CreateTunnel(iface.TunnelSpec{Name: "ipipA", Kind: iface.TunnelKindIPIP, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2"})
				},
			},
			{
				name: "vxlan", ifName: "vxA", wantDel: "vxlan_add_del_tunnel_v3",
				create: func(b *vppBackendImpl) error {
					return b.CreateTunnel(iface.TunnelSpec{Name: "vxA", Kind: iface.TunnelKindVxlan, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2", VNI: 100, VNISet: true})
				},
			},
			{
				name: "wireguard", ifName: "wgA", wantDel: "wireguard_interface_delete",
				create: func(b *vppBackendImpl) error {
					return b.ConfigureWireguardDevice(iface.WireguardSpec{Name: "wgA", PrivateKey: wgKey(0x22), SourceAddress: wgSource})
				},
			},
			{
				name: "bond", ifName: "bondA", wantDel: "bond_delete",
				create: func(b *vppBackendImpl) error {
					return b.CreateBond(iface.BondSpec{Name: "bondA", Mode: iface.BondModeActiveBackup})
				},
			},
			{
				name: "vlan", ifName: "xe0.100", wantDel: "delete_subif",
				create: func(b *vppBackendImpl) error {
					return b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100})
				},
			},
		}

		for _, tc := range kinds {
			t.Run(tc.name+"_stale_delete_refused", func(t *testing.T) {
				v := newReuseVPP()
				v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 3, SupSwIfIndex: 3, InterfaceName: "xe0", LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0}})
				b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap(), bridgeDomains: map[string]uint32{}}}
				b.populate.Do(func() {})
				b.names.Add("xe0", 3, "xe0")

				v.forceNextIdx = 25
				if err := tc.create(b); err != nil {
					t.Fatalf("create %s: %v", tc.name, err)
				}
				// Swap occupant at 25 in VPP.
				v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 25, SupSwIfIndex: 25, InterfaceName: "other", Tag: madeTagPrefix + "other"})
				v.resetMutations()

				err := b.DeleteInterface(tc.ifName)
				requireStaleIndexRefusal(t, err, tc.ifName, "25", "ze:other")
				if muts := v.recordedMutations(); len(muts) != 0 {
					t.Fatalf("DeleteInterface sent mutations on stale %s: %v", tc.name, messageNames(muts))
				}
			})

			t.Run(tc.name+"_verified_delete_succeeds", func(t *testing.T) {
				v := newReuseVPP()
				v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 3, SupSwIfIndex: 3, InterfaceName: "xe0", LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0}})
				b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap(), bridgeDomains: map[string]uint32{}}}
				b.populate.Do(func() {})
				b.names.Add("xe0", 3, "xe0")

				v.forceNextIdx = 26
				if err := tc.create(b); err != nil {
					t.Fatalf("create %s: %v", tc.name, err)
				}
				v.resetMutations()
				if err := b.DeleteInterface(tc.ifName); err != nil {
					t.Fatalf("DeleteInterface(%s): %v", tc.ifName, err)
				}
				sent := messageNames(v.recordedMutations())
				if !slices.Contains(sent, tc.wantDel) {
					t.Fatalf("DeleteInterface(%s) sent %v, want %s", tc.ifName, sent, tc.wantDel)
				}
			})
		}

		// Risk R-1: CreateVLAN must stamp "ze:xe0.100" BEFORE SetAdminUp and
		// before error-path rollback DeleteInterface so rollback passes resolveVerified.
		t.Run("vlan_r1_rollback_on_set_admin_up_failure", func(t *testing.T) {
			v := newReuseVPP()
			v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 3, SupSwIfIndex: 3, InterfaceName: "xe0", LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0}})
			v.failSetFlags = errors.New("admin up refused")
			b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap(), bridgeDomains: map[string]uint32{}}}
			b.populate.Do(func() {})
			b.names.Add("xe0", 3, "xe0")

			v.forceNextIdx = 30
			err := b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100})
			if err == nil {
				t.Fatal("CreateVLAN succeeded despite SwInterfaceSetFlags error")
			}
			sent := messageNames(v.recordedMutations())
			tagPos := slices.Index(sent, "sw_interface_tag_add_del")
			flagsPos := slices.Index(sent, "sw_interface_set_flags")
			delPos := slices.Index(sent, "delete_subif")
			if tagPos < 0 || flagsPos < 0 || delPos < 0 || tagPos > flagsPos || flagsPos > delPos {
				t.Fatalf("CreateVLAN rollback order = %v, want tag before flags before delete_subif", sent)
			}
			if _, held := b.names.lookupIndex("xe0.100"); held {
				t.Error("failed CreateVLAN left xe0.100 in nameMap")
			}
		})
	})

	t.Run("native_port_mismatch_refuses", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			occupant     interfaces.SwInterfaceDetails
			wantOccupant string
		}{
			{
				name:         "different_native_name",
				occupant:     interfaces.SwInterfaceDetails{SwIfIndex: 3, InterfaceName: "xe9"},
				wantOccupant: "xe9",
			},
			{
				name:         "ze_tagged_occupant",
				occupant:     interfaces.SwInterfaceDetails{SwIfIndex: 3, InterfaceName: "loop0", Tag: madeTagPrefix + "dum1"},
				wantOccupant: "ze:dum1",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				v := newReuseVPP()
				v.setLink(tc.occupant)
				b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap(), bridgeDomains: map[string]uint32{}}}
				b.populate.Do(func() {})
				b.names.Add("xe0", 3, "xe0")

				err := b.SetAdminUp("xe0")
				requireStaleIndexRefusal(t, err, "xe0", "3", tc.wantOccupant)
				if muts := v.recordedMutations(); len(muts) != 0 {
					t.Fatalf("SetAdminUp sent mutations on native mismatch: %v", messageNames(muts))
				}
				if _, held := b.names.lookupIndex("xe0"); held {
					t.Error("stale native xe0 was not evicted from nameMap")
				}
			})
		}
	})

	t.Run("missed_external_delete_evicts_and_returns_not_found", func(t *testing.T) {
		v := newReuseVPP()
		b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap()}}
		b.populate.Do(func() {})
		v.forceNextIdx = 14
		if err := b.CreateDummy("dumGhost"); err != nil {
			t.Fatalf("CreateDummy: %v", err)
		}
		v.removeLink(14)
		v.resetMutations()

		err := b.SetAdminUp("dumGhost")
		if !errors.Is(err, iface.ErrInterfaceNotFound) {
			t.Fatalf("SetAdminUp on externally deleted interface = %v, want ErrInterfaceNotFound", err)
		}
		if muts := v.recordedMutations(); len(muts) != 0 {
			t.Fatalf("SetAdminUp sent mutations for absent interface: %v", messageNames(muts))
		}
		if _, held := b.names.lookupIndex("dumGhost"); held {
			t.Error("externally deleted dumGhost was not evicted from nameMap")
		}
		if b.madeByZe("dumGhost") {
			t.Error("externally deleted dumGhost stayed in made map")
		}
	})

	t.Run("monitor_ev_deleted_preserves_reused_occupant", func(t *testing.T) {
		v := newReuseVPP()
		v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 11, SupSwIfIndex: 11, InterfaceName: "xe1_old"})
		v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 12, InterfaceName: "xe2"})
		b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap()}}
		bus := &replayEventBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		downEvents, stopDown := replaySubscription(bus, ifaceevents.EventDown)
		defer stopDown()

		// (a) Ze deletes dumA at index 10, creates dumB at index 10 with an
		// address, then delayed ev.Deleted for index 10 arrives.
		v.forceNextIdx = 10
		if err := b.CreateDummy("dumA"); err != nil {
			t.Fatalf("CreateDummy(dumA): %v", err)
		}
		if err := b.AddAddress("dumA", "192.0.2.1/24"); err != nil {
			t.Fatalf("AddAddress(dumA): %v", err)
		}
		if err := b.DeleteInterface("dumA"); err != nil {
			t.Fatalf("DeleteInterface(dumA): %v", err)
		}
		v.forceNextIdx = 10
		if err := b.CreateDummy("dumB"); err != nil {
			t.Fatalf("CreateDummy(dumB): %v", err)
		}
		if err := b.AddAddress("dumB", "192.0.2.2/24"); err != nil {
			t.Fatalf("AddAddress(dumB): %v", err)
		}
		// Deliver delayed SwInterfaceEvent{Deleted: true} from dumA's delete.
		v.push(&interfaces.SwInterfaceEvent{SwIfIndex: 10, Deleted: true})

		// (b) External delete + recreate at index 11 races before ev.Deleted:
		// VPP already holds live "xe1_new" at index 11, while stale "xe1_old"
		// still points at 11.
		v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 11, SupSwIfIndex: 11, InterfaceName: "xe1_new"})
		b.names.mu.Lock()
		b.names.toIndex["xe1_new"] = 11
		b.names.toName[11] = "xe1_new"
		b.names.mu.Unlock()
		if err := b.AddAddress("xe1_new", "198.51.100.1/24"); err != nil {
			t.Fatalf("AddAddress(xe1_new): %v", err)
		}
		v.push(&interfaces.SwInterfaceEvent{SwIfIndex: 11, Deleted: true})

		// (c) Genuine external delete at index 12 (VPP has 0 rows for 12).
		if err := b.AddAddress("xe2", "203.0.113.1/24"); err != nil {
			t.Fatalf("AddAddress(xe2): %v", err)
		}
		v.removeLink(12)
		v.push(&interfaces.SwInterfaceEvent{SwIfIndex: 12, Deleted: true})

		// Wait until event (c) is processed (sync barrier for (a) and (b) too).
		rawDown := awaitReplayValue(t, downEvents)
		rawStr, ok := rawDown.(string)
		if !ok {
			t.Fatalf("down payload type = %T, want string", rawDown)
		}
		var downPayload stateEventPayload
		if err := json.Unmarshal([]byte(rawStr), &downPayload); err != nil {
			t.Fatalf("unmarshal down payload: %v", err)
		}
		if downPayload.Name != "xe2" || downPayload.Index != 12 {
			t.Fatalf("unexpected EventDown = %+v, want only xe2 (12)", downPayload)
		}
		select {
		case extra := <-downEvents:
			t.Fatalf("unexpected extra EventDown: %v", extra)
		default:
		}

		// Verify dumB and xe1_new kept their mappings and addresses, while stale
		// xe1_old and deleted xe2 were evicted.
		if idx, held := b.names.lookupIndex("dumB"); !held || idx != 10 {
			t.Errorf("dumB mapping = (%d, %v), want (10, true)", idx, held)
		}
		if _, held := b.names.lookupIndex("xe1_old"); held {
			t.Error("stale xe1_old was not evicted when live xe1_new occupied index 11")
		}
		if idx, held := b.names.lookupIndex("xe1_new"); !held || idx != 11 {
			t.Errorf("xe1_new mapping = (%d, %v), want (11, true)", idx, held)
		}
		if _, held := b.names.lookupIndex("xe2"); held {
			t.Error("externally deleted xe2 stayed in nameMap")
		}

		replayed, stopAddr := replaySubscription(bus, ifaceevents.EventAddrAdded)
		defer stopAddr()
		requestAddressReplay(t, bus)
		var addrs []string
		for range 2 {
			raw, ok := awaitReplayValue(t, replayed).(string)
			if !ok {
				t.Fatalf("replay payload not string")
			}
			var p addrEventPayload
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			addrs = append(addrs, p.Name+"="+p.Address)
		}
		slices.Sort(addrs)
		wantAddrs := []string{"dumB=192.0.2.2", "xe1_new=198.51.100.1"}
		if !slices.Equal(addrs, wantAddrs) {
			t.Fatalf("replayed addresses = %v, want %v", addrs, wantAddrs)
		}
	})

	t.Run("concurrent_opMu_and_monitor_race_safety", func(t *testing.T) {
		v := newReuseVPP()
		v.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0"})
		b := &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap()}}
		bus := &replayEventBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		b.hostSides.record(5, &hostPair{hostName: "xe0", linuxIndex: 55})

		var wg sync.WaitGroup
		wg.Go(func() {
			for range 20 {
				_ = b.SetAdminUp("xe0")
				_ = b.SetAdminDown("xe0")
				_, _ = b.GetLink("xe0")
			}
		})
		wg.Go(func() {
			for i := range 15 {
				name := fmt.Sprintf("dum%d", i%3)
				_ = b.CreateDummy(name)
				_ = b.AddAddress(name, "192.0.2.9/32")
				_ = b.DeleteInterface(name)
			}
		})
		wg.Go(func() {
			for range 30 {
				_, _ = b.LinuxControlDevice(5)
				v.push(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
				v.push(&interfaces.SwInterfaceEvent{SwIfIndex: 10, Deleted: true})
			}
		})
		wg.Wait()
	})
}
