// VPP backend interface deletion: which delete message reaches which kind, and
// the per-index MPLS and uRPF state released before it.
package ifacevpp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/urpf"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// errNoURPF is GoVPP's answer for a message the VPP it talks to does not know.
var errNoURPF = errors.New("unknown message: urpf_interface_dump")

// deleteVPP models what VPP v26.06 holds per interface index, as its source
// does: vnet_delete_loopback_interface resolves an index to its parent's
// hardware and deletes that with its sub-interfaces, vnet_delete_sub_interface
// refuses every other kind, a create reuses a freed index, and the MPLS
// count and uRPF mode survive the interface while the features (labels,
// checks) do not.
type deleteVPP struct {
	links     map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	mplsCount map[interface_types.InterfaceIndex]int
	urpfMode  map[interface_types.InterfaceIndex]urpf.UrpfMode
	labels    map[interface_types.InterfaceIndex]bool
	checks    map[interface_types.InterfaceIndex]bool
	noURPF    bool
	// taps holds the host TAP of each LCP pair by the interface it shadows.
	// linux-cp copies each MPLS change of that interface to its TAP, only while
	// the pair exists (lcp_mpls_sync_state_cb).
	taps map[interface_types.InterfaceIndex]interface_types.InterfaceIndex
	// refuseDelete makes VPP refuse every loopback delete.
	refuseDelete bool
	// underflow is set when a disable is sent for a count of zero, which VPP
	// wraps to 255.
	underflow bool
	onPairDel func(interface_types.InterfaceIndex)
}

var _ api.Channel = (*deleteVPP)(nil)

func newDeleteVPP() *deleteVPP {
	return &deleteVPP{
		links:     map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{},
		mplsCount: map[interface_types.InterfaceIndex]int{},
		urpfMode:  map[interface_types.InterfaceIndex]urpf.UrpfMode{},
		labels:    map[interface_types.InterfaceIndex]bool{},
		checks:    map[interface_types.InterfaceIndex]bool{},
		taps:      map[interface_types.InterfaceIndex]interface_types.InterfaceIndex{},
	}
}

func (c *deleteVPP) SendRequest(msg api.Message) api.RequestCtx {
	return &deleteVPPReq{ch: c, req: msg}
}

func (c *deleteVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	rows := &deleteVPPRows{}
	if _, isURPF := msg.(*urpf.UrpfInterfaceDump); isURPF && c.noURPF {
		rows.err = errNoURPF
		return rows
	}
	for _, idx := range slices.Sorted(maps.Keys(c.links)) {
		switch req := msg.(type) {
		case *interfaces.SwInterfaceDump:
			if req.SwIfIndex != ^interface_types.InterfaceIndex(0) && req.SwIfIndex != idx {
				continue
			}
			details := c.links[idx]
			rows.rows = append(rows.rows, &details)
		case *mpls.MplsInterfaceDump:
			if c.mplsCount[idx] > 0 {
				rows.rows = append(rows.rows, &mpls.MplsInterfaceDetails{SwIfIndex: idx})
			}
		case *urpf.UrpfInterfaceDump:
			if c.urpfMode[idx] != urpf.URPF_API_MODE_OFF {
				rows.rows = append(rows.rows, &urpf.UrpfInterfaceDetails{
					SwIfIndex: idx, IsInput: true, Af: ip_types.ADDRESS_IP4, Mode: c.urpfMode[idx],
				})
			}
		}
	}
	return rows
}

func (c *deleteVPP) SubscribeNotification(_ chan api.Message, _ api.Message) (api.SubscriptionCtx, error) {
	return nil, fmt.Errorf("SubscribeNotification not implemented")
}

func (c *deleteVPP) SetReplyTimeout(time.Duration) {}

func (c *deleteVPP) CheckCompatiblity(...api.Message) error {
	if c.noURPF {
		return errNoURPF
	}
	return nil
}

func (c *deleteVPP) Close() {}

// add creates an interface at the lowest free index. sup is its parent's
// index, or 0 for an interface that is its own parent.
func (c *deleteVPP) add(sup interface_types.InterfaceIndex, vlan uint16) interface_types.InterfaceIndex {
	idx := interface_types.InterfaceIndex(1)
	for {
		if _, used := c.links[idx]; !used {
			break
		}
		idx++
	}
	details := interfaces.SwInterfaceDetails{SwIfIndex: idx, SupSwIfIndex: uint32(idx),
		Type: interface_types.IF_API_TYPE_HARDWARE, InterfaceDevType: "Loopback",
		InterfaceName: fmt.Sprintf("loop%d", idx), LinkMtu: 1500, Mtu: []uint32{1500, 0, 0, 0}}
	if sup != 0 {
		details.SupSwIfIndex = uint32(sup)
		details.Type = interface_types.IF_API_TYPE_SUB
		details.SubOuterVlanID = vlan
		details.InterfaceName = fmt.Sprintf("loop%d.%d", sup, vlan)
	}
	c.links[idx] = details
	return idx
}

// drop removes one interface as VPP does: its features go, its counters stay.
func (c *deleteVPP) drop(idx interface_types.InterfaceIndex) {
	delete(c.links, idx)
	delete(c.labels, idx)
	delete(c.checks, idx)
}

// setMPLS counts one enable or disable and acts on a 1<->0 transition alone.
func (c *deleteVPP) setMPLS(idx interface_types.InterfaceIndex, enable bool) {
	if enable {
		c.mplsCount[idx]++
		if c.mplsCount[idx] != 1 {
			return
		}
	} else {
		if c.mplsCount[idx] == 0 {
			c.underflow = true
			return
		}
		c.mplsCount[idx]--
		if c.mplsCount[idx] != 0 {
			return
		}
	}
	c.labels[idx] = enable
	if tap, paired := c.taps[idx]; paired {
		c.setMPLS(tap, enable)
	}
}

// setPair adds or removes the LCP pair of idx.
func (c *deleteVPP) setPair(idx interface_types.InterfaceIndex, add bool) {
	if !add {
		c.drop(c.taps[idx])
		delete(c.taps, idx)
		return
	}
	tap := c.add(0, 0)
	c.taps[idx] = tap
	if c.mplsCount[idx] > 0 {
		c.setMPLS(tap, true)
	}
}

type deleteVPPReq struct {
	ch  *deleteVPP
	req api.Message
}

func (r *deleteVPPReq) ReceiveReply(msg api.Message) error {
	c := r.ch
	switch req := r.req.(type) {
	case *interfaces.CreateLoopback:
		reply, ok := msg.(*interfaces.CreateLoopbackReply)
		if !ok {
			return fmt.Errorf("reply %T for %T", msg, req)
		}
		reply.SwIfIndex = c.add(0, 0)
	case *interfaces.CreateVlanSubif:
		reply, ok := msg.(*interfaces.CreateVlanSubifReply)
		if !ok {
			return fmt.Errorf("reply %T for %T", msg, req)
		}
		reply.SwIfIndex = c.add(req.SwIfIndex, uint16(req.VlanID))
	case *interfaces.SwInterfaceSetFlags:
		if link, held := c.links[req.SwIfIndex]; held {
			link.Flags = req.Flags
			c.links[req.SwIfIndex] = link
		}
	case *interfaces.SwInterfaceTagAddDel:
		if link, held := c.links[req.SwIfIndex]; held {
			if req.IsAdd {
				link.Tag = req.Tag
			} else {
				link.Tag = ""
			}
			c.links[req.SwIfIndex] = link
		}
	case *lcp.LcpItfPairAddDel:
		if c.onPairDel != nil && !req.IsAdd {
			c.onPairDel(req.SwIfIndex)
		}
		c.setPair(req.SwIfIndex, req.IsAdd)
	case *interfaces.DeleteLoopback:
		if c.refuseDelete {
			return api.INVALID_SW_IF_INDEX
		}
		link, held := c.links[req.SwIfIndex]
		if !held {
			return api.INVALID_SW_IF_INDEX
		}
		if link.InterfaceDevType != "Loopback" {
			return api.INVALID_SW_IF_INDEX
		}
		parent := link.SupSwIfIndex
		for _, idx := range slices.Collect(maps.Keys(c.links)) {
			if c.links[idx].SupSwIfIndex == parent {
				c.drop(idx)
			}
		}
	case *interfaces.DeleteSubif:
		link, held := c.links[req.SwIfIndex]
		if !held {
			return api.INVALID_SW_IF_INDEX
		}
		if link.Type != interface_types.IF_API_TYPE_SUB {
			return api.INVALID_SUB_SW_IF_INDEX
		}
		c.drop(req.SwIfIndex)
	case *mpls.SwInterfaceSetMplsEnable:
		c.setMPLS(req.SwIfIndex, req.Enable)
	case *urpf.UrpfUpdate:
		if c.urpfMode[req.SwIfIndex] == req.Mode {
			return nil
		}
		c.urpfMode[req.SwIfIndex] = req.Mode
		c.checks[req.SwIfIndex] = req.Mode != urpf.URPF_API_MODE_OFF
	}
	return nil
}

type deleteVPPRows struct {
	rows []api.Message
	err  error
}

func (m *deleteVPPRows) ReceiveReply(msg api.Message) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if len(m.rows) == 0 {
		return true, nil
	}
	row := m.rows[0]
	m.rows = m.rows[1:]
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

// newDeleteBackend is a backend on ch holding dummy dum0 (index 1) and its
// VLAN dum0.100 (index 2).
func newDeleteBackend(t *testing.T, ch *deleteVPP) *vppBackendImpl {
	t.Helper()
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	if err := b.CreateDummy("dum0"); err != nil {
		t.Fatalf("CreateDummy: %v", err)
	}
	if err := b.CreateVLAN(iface.VLANSpec{Parent: "dum0", VLANID: 100}); err != nil {
		t.Fatalf("CreateVLAN: %v", err)
	}
	return b
}

// TestVPPDeleteVLANKeepsItsLoopbackParent proves deleting the VLAN of a dummy
// deletes the VLAN and leaves the dummy, and that a dummy is still deletable.
// VALIDATES: delete_subif is sent before delete_loopback.
// PREVENTS: delete_loopback on the VLAN's index, which VPP resolves to the
// parent and deletes, taking the dummy and every other VLAN on it.
// Method: delete each of the two and read the interfaces the model still holds.
func TestVPPDeleteVLANKeepsItsLoopbackParent(t *testing.T) {
	ch := newDeleteVPP()
	b := newDeleteBackend(t, ch)

	if err := b.DeleteInterface("dum0.100"); err != nil {
		t.Fatalf("DeleteInterface(dum0.100): %v", err)
	}
	if _, held := ch.links[1]; !held || len(ch.links) != 1 {
		t.Fatalf("interfaces after deleting the VLAN = %v, want the dummy alone", ch.links)
	}
	if err := b.DeleteInterface("dum0"); err != nil {
		t.Fatalf("DeleteInterface(dum0): %v", err)
	}
	if len(ch.links) != 0 {
		t.Fatalf("interfaces after deleting the dummy = %v, want none", ch.links)
	}
}

// TestVPPReusedIndexGetsItsInputFeatures proves an interface VPP gives a
// deleted interface's index has the MPLS input and source check it is
// configured with.
// VALIDATES: DeleteInterface releases both for the interface and for the
// sub-interfaces VPP deletes with it.
// PREVENTS: the MPLS count and uRPF mode VPP keeps by index reading as "already
// on", so the new interface drops labeled frames and passes spoofed sources.
// Method: turn both on, delete, create again on the same indexes, send the same
// sets, and read which indexes the modeled features run on.
func TestVPPReusedIndexGetsItsInputFeatures(t *testing.T) {
	names := []string{"dum0", "dum0.100"}
	checks := []iface.RPFCheck{
		{Interface: "dum0", Mode: iface.RPFStrict},
		{Interface: "dum0.100", Mode: iface.RPFStrict},
	}
	apply := func(t *testing.T, b *vppBackendImpl) {
		t.Helper()
		if err := b.ReplaceMPLSInput(names); err != nil {
			t.Fatalf("ReplaceMPLSInput: %v", err)
		}
		if err := b.ReplaceIPv4RPF(checks); err != nil {
			t.Fatalf("ReplaceIPv4RPF: %v", err)
		}
	}
	for name, remove := range map[string][]string{
		"VLAN deleted":             {"dum0.100"},
		"parent deleted with VLAN": {"dum0"},
	} {
		t.Run(name, func(t *testing.T) {
			ch := newDeleteVPP()
			b := newDeleteBackend(t, ch)
			apply(t, b)
			for _, gone := range remove {
				if err := b.DeleteInterface(gone); err != nil {
					t.Fatalf("DeleteInterface(%s): %v", gone, err)
				}
			}
			if _, held := b.names.lookupIndex("dum0"); !held {
				if err := b.CreateDummy("dum0"); err != nil {
					t.Fatalf("CreateDummy: %v", err)
				}
			}
			if err := b.CreateVLAN(iface.VLANSpec{Parent: "dum0", VLANID: 100}); err != nil {
				t.Fatalf("CreateVLAN: %v", err)
			}
			for want, ifName := range map[uint32]string{1: "dum0", 2: "dum0.100"} {
				if idx, _ := b.names.lookupIndex(ifName); idx != want {
					t.Fatalf("%s has index %d, want the reused %d", ifName, idx, want)
				}
			}
			apply(t, b)
			for idx := interface_types.InterfaceIndex(1); idx <= 2; idx++ {
				if !ch.labels[idx] {
					t.Errorf("index %d drops labeled frames", idx)
				}
				if !ch.checks[idx] {
					t.Errorf("index %d passes spoofed sources", idx)
				}
			}
		})
	}
}

// TestVPPDeleteLeavesOtherInterfacesFeatures proves a delete turns nothing off
// on an interface that stays, and needs no urpf plugin.
// VALIDATES: only the deleted interface's state is released.
// PREVENTS: a VLAN's removal opening its parent to spoofed sources, or failing
// on a VPP without the plugin.
func TestVPPDeleteLeavesOtherInterfacesFeatures(t *testing.T) {
	ch := newDeleteVPP()
	b := newDeleteBackend(t, ch)
	if err := b.ReplaceMPLSInput([]string{"dum0", "dum0.100"}); err != nil {
		t.Fatalf("ReplaceMPLSInput: %v", err)
	}
	if err := b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: "dum0", Mode: iface.RPFStrict}}); err != nil {
		t.Fatalf("ReplaceIPv4RPF: %v", err)
	}
	if err := b.DeleteInterface("dum0.100"); err != nil {
		t.Fatalf("DeleteInterface: %v", err)
	}
	if !ch.labels[1] || !ch.checks[1] {
		t.Fatalf("the parent lost its features: labels %v, checks %v", ch.labels, ch.checks)
	}

	ch.noURPF = true
	if err := b.DeleteInterface("dum0"); err != nil {
		t.Fatalf("DeleteInterface without the urpf plugin: %v", err)
	}
}

// TestVPPRefusedDeleteKeepsItsInputFeatures proves a port VPP refuses to delete
// keeps its MPLS input and its source check.
// VALIDATES: a failed delete puts back what the release turned off.
// PREVENTS: `delete interface name xe0` on a physical port answering an error
// and leaving the port open to spoofed sources until the next commit.
func TestVPPRefusedDeleteKeepsItsInputFeatures(t *testing.T) {
	ch := newDeleteVPP()
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	port := ch.add(0, 0)
	details := ch.links[port]
	details.InterfaceDevType, details.InterfaceName = "dpdk", "xe0"
	ch.links[port] = details
	b.names.Add("xe0", uint32(port), "xe0")
	if err := b.ReplaceMPLSInput([]string{"xe0"}); err != nil {
		t.Fatalf("ReplaceMPLSInput: %v", err)
	}
	if err := b.ReplaceIPv4RPF([]iface.RPFCheck{{Interface: "xe0", Mode: iface.RPFLoose}}); err != nil {
		t.Fatalf("ReplaceIPv4RPF: %v", err)
	}

	if err := b.DeleteInterface("xe0"); !errors.Is(err, api.INVALID_SW_IF_INDEX) {
		t.Fatalf("DeleteInterface(xe0) = %v, want VPP's refusal", err)
	}
	if !ch.labels[port] || !ch.checks[port] || ch.urpfMode[port] != urpf.URPF_API_MODE_LOOSE {
		t.Fatalf("after the refusal: labels %v, checks %v, modes %v", ch.labels, ch.checks, ch.urpfMode)
	}
	if _, held := b.names.lookupIndex("xe0"); !held {
		t.Fatal("a port VPP still holds lost its name")
	}
}

// TestVPPDeleteReleasesTheTAPOfItsPair proves deleting an interface with an LCP
// pair leaves no MPLS count on the TAP's index, and that a refused delete leaves
// the interface with its pair and both with MPLS input.
// VALIDATES: the release runs while the pair exists, and the pair comes back
// before the features do.
// PREVENTS: the next interface on the TAP's index dropping labeled frames, and
// a refused delete taking the Linux device BGP is bound to.
func TestVPPDeleteReleasesTheTAPOfItsPair(t *testing.T) {
	for name, refused := range map[string]bool{"deleted": false, "refused": true} {
		t.Run(name, func(t *testing.T) {
			withLCPSettings(t, vppcomp.LCPSettings{Enabled: true})
			ch := newDeleteVPP()
			b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
			b.populate.Do(func() {})
			if err := b.CreateDummy("dum0"); err != nil {
				t.Fatalf("CreateDummy: %v", err)
			}
			if err := b.SetupLCPPair("dum0", ""); err != nil {
				t.Fatalf("SetupLCPPair: %v", err)
			}
			if err := b.ReplaceMPLSInput([]string{"dum0"}); err != nil {
				t.Fatalf("ReplaceMPLSInput: %v", err)
			}
			tap := ch.taps[1]
			if !ch.labels[tap] {
				t.Fatalf("the model did not copy MPLS input to the TAP: %v", ch.labels)
			}

			ch.refuseDelete = refused
			if err := b.DeleteInterface("dum0"); (err != nil) != refused {
				t.Fatalf("DeleteInterface: %v", err)
			}
			if ch.underflow {
				t.Error("MPLS input turned off where it was already off")
			}
			if !refused {
				if ch.mplsCount[1] != 0 || ch.mplsCount[tap] != 0 || len(ch.links) != 0 {
					t.Fatalf("left behind: counts %v, interfaces %v", ch.mplsCount, ch.links)
				}
				return
			}
			restored, paired := ch.taps[1]
			if !paired || !ch.labels[1] || !ch.labels[restored] {
				t.Fatalf("after the refusal: pairs %v, labels %v", ch.taps, ch.labels)
			}
			if _, recorded := b.lcpHost("dum0"); !recorded {
				t.Fatal("the pair is back and its record is not")
			}
		})
	}
}

// TestVPPListsWhatZeCreatesByItsKind proves a dummy and a VLAN are listed under
// the words the iface component deletes by, whatever the VLAN's parent is.
// VALIDATES: a removed dummy or VLAN is one the reconcile may delete.
// PREVENTS: a removed VLAN staying in VPP and forwarding, listed as
// IF_API_TYPE_SUB, or as a bond when its parent is one.
func TestVPPListsWhatZeCreatesByItsKind(t *testing.T) {
	ch := newDeleteVPP()
	b := newDeleteBackend(t, ch)
	onBond := ch.add(1, 200)
	details := ch.links[onBond]
	details.InterfaceDevType, details.InterfaceName = "bond", "BondEthernet0.200"
	ch.links[onBond] = details

	infos, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	got := map[string]string{}
	for i := range infos {
		got[infos[i].Name] = infos[i].Type
	}
	want := map[string]string{"dum0": "dummy", "dum0.100": "vlan", "BondEthernet0.200": "vlan"}
	if !maps.Equal(got, want) {
		t.Fatalf("types = %v, want %v", got, want)
	}
}

// TestVPPDeleteVLANQuiescesHostSideBeforePairDelete proves deleting a paired
// VLAN with lcp-auto-subint brings the Linux VLAN device down and waits for VPP
// to reflect ADMIN_DOWN before sending LcpItfPairAddDel(delete) and DeleteSubif.
// VALIDATES: quiesceVLANPairHost runs before deletePair for VLANs when
// AutoSubint is enabled, and skips non-VLANs or when AutoSubint is disabled.
// PREVENTS: VPP's linux-nl batch loop processing RTM_NEWLINK(down) after
// lcp_itf_pair_delete + DeleteSubif and resurrecting the deleted VLAN.
func TestVPPDeleteVLANQuiescesHostSideBeforePairDelete(t *testing.T) {
	origDown := downHostDevice
	origPoll, origWait := vlanQuiescePoll, vlanQuiesceWait
	t.Cleanup(func() {
		downHostDevice = origDown
		vlanQuiescePoll, vlanQuiesceWait = origPoll, origWait
	})
	vlanQuiescePoll = time.Millisecond
	vlanQuiesceWait = 50 * time.Millisecond

	t.Run("auto-subint on quiesces VLAN before pair delete", func(t *testing.T) {
		withLCPSettings(t, vppcomp.LCPSettings{Enabled: true, AutoSubint: true})
		ch := newDeleteVPP()
		b := newDeleteBackend(t, ch)
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		// Mark both parent and VLAN as paired in VPP and admin up.
		b.hostSides.record(1, &hostPair{hostName: "dum0", owner: ownerZe, kind: iface.HostSideOwned})
		b.hostSides.record(2, &hostPair{hostName: "dum0.100", owner: ownerZe, kind: iface.HostSideVLAN})
		ch.setPair(1, true)
		ch.setPair(2, true)
		if err := b.SetAdminUp("dum0"); err != nil {
			t.Fatalf("SetAdminUp(dum0): %v", err)
		}
		if err := b.SetAdminUp("dum0.100"); err != nil {
			t.Fatalf("SetAdminUp(dum0.100): %v", err)
		}

		var events []string
		downHostDevice = func(netns, name string) (bool, error) {
			events = append(events, fmt.Sprintf("down:%s:%s", netns, name))
			// Simulate linux-nl clearing ADMIN_UP on VPP when it processes RTM_NEWLINK(down).
			link := ch.links[2]
			link.Flags &^= interface_types.IF_STATUS_API_FLAG_ADMIN_UP
			ch.links[2] = link
			return true, nil
		}
		ch.onPairDel = func(idx interface_types.InterfaceIndex) {
			up := ch.links[idx].Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
			events = append(events, fmt.Sprintf("pair-del:%d:up=%t", idx, up))
		}

		if err := b.DeleteInterface("dum0.100"); err != nil {
			t.Fatalf("DeleteInterface(dum0.100): %v", err)
		}
		wantVLAN := []string{"down::dum0.100", "pair-del:2:up=false"}
		if !slices.Equal(events, wantVLAN) {
			t.Fatalf("events after VLAN delete = %v, want %v", events, wantVLAN)
		}
		// Deleting a non-VLAN parent must not call downHostDevice.
		events = nil
		if err := b.DeleteInterface("dum0"); err != nil {
			t.Fatalf("DeleteInterface(dum0): %v", err)
		}
		wantParent := []string{"pair-del:1:up=true"}
		if !slices.Equal(events, wantParent) {
			t.Fatalf("events after parent delete = %v, want %v", events, wantParent)
		}
	})

	t.Run("auto-subint off skips Linux quiesce", func(t *testing.T) {
		withLCPSettings(t, vppcomp.LCPSettings{Enabled: true, AutoSubint: false})
		ch := newDeleteVPP()
		b := newDeleteBackend(t, ch)
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		b.hostSides.record(2, &hostPair{hostName: "dum0.100", owner: ownerZe, kind: iface.HostSideVLAN})
		ch.setPair(2, true)
		downCalled := false
		downHostDevice = func(_, _ string) (bool, error) {
			downCalled = true
			return true, nil
		}
		if err := b.DeleteInterface("dum0.100"); err != nil {
			t.Fatalf("DeleteInterface(dum0.100): %v", err)
		}
		if downCalled {
			t.Fatal("downHostDevice called when AutoSubint is false")
		}
	})
}
