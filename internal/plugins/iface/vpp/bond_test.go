// Design: docs/research/vpp-deployment-reference.md -- VPP bond and LACP unit tests
// Related: bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos, ShouldDrainBonds
// Related: verify_lacp.go -- verifyLACPPluginTree, checkLACPPluginTree

package ifacevpp

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lacp"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

type bondFakeChannel struct {
	requests    []api.Message
	bondIdx     interface_types.InterfaceIndex
	swDetails   []interfaces.SwInterfaceDetails
	bondDetails []bond.SwBondInterfaceDetails
	memberRows  []bond.SwMemberInterfaceDetails
	lacpRows    []lacp.SwInterfaceLacpDetails
	// silent is the dump that gets no answer, or nil.
	silent api.Message
}

var _ api.Channel = (*bondFakeChannel)(nil)

func (c *bondFakeChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.requests = append(c.requests, msg)
	return &bondFakeReqCtx{ch: c, req: msg}
}

func (c *bondFakeChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.requests = append(c.requests, msg)
	if c.silent != nil && c.silent.GetMessageName() == msg.GetMessageName() {
		return &bondFakeMultiCtx{err: errors.New("no answer")}
	}
	switch dump := msg.(type) {
	case *interfaces.SwInterfaceDump:
		items := make([]api.Message, 0, len(c.swDetails))
		for i := range c.swDetails {
			d := c.swDetails[i]
			if dump.SwIfIndex != ^interface_types.InterfaceIndex(0) && d.SwIfIndex != dump.SwIfIndex {
				continue
			}
			items = append(items, &d)
		}
		return &bondFakeMultiCtx{items: items}
	case *bond.SwBondInterfaceDump:
		items := make([]api.Message, 0, len(c.bondDetails))
		for i := range c.bondDetails {
			d := c.bondDetails[i]
			items = append(items, &d)
		}
		return &bondFakeMultiCtx{items: items}
	case *bond.SwMemberInterfaceDump:
		items := make([]api.Message, 0, len(c.memberRows))
		for i := range c.memberRows {
			d := c.memberRows[i]
			items = append(items, &d)
		}
		return &bondFakeMultiCtx{items: items}
	case *lacp.SwInterfaceLacpDump:
		items := make([]api.Message, 0, len(c.lacpRows))
		for i := range c.lacpRows {
			d := c.lacpRows[i]
			items = append(items, &d)
		}
		return &bondFakeMultiCtx{items: items}
	default:
		return &bondFakeMultiCtx{}
	}
}

func (c *bondFakeChannel) SubscribeNotification(_ chan api.Message, _ api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("bondFakeChannel: SubscribeNotification not implemented")
}
func (c *bondFakeChannel) SetReplyTimeout(_ time.Duration) {}
func (c *bondFakeChannel) CheckCompatiblity(_ ...api.Message) error {
	return nil
}
func (c *bondFakeChannel) Close() {}

type bondFakeReqCtx struct {
	ch  *bondFakeChannel
	req api.Message
}

func (r *bondFakeReqCtx) ReceiveReply(reply api.Message) error {
	switch out := reply.(type) {
	case *bond.BondCreate2Reply:
		out.SwIfIndex = r.ch.bondIdx
	case *bond.BondDeleteReply:
		if req, ok := r.req.(*bond.BondDelete); ok {
			for i := range r.ch.swDetails {
				if r.ch.swDetails[i].SwIfIndex == req.SwIfIndex {
					r.ch.swDetails = append(r.ch.swDetails[:i], r.ch.swDetails[i+1:]...)
					break
				}
			}
		}
	case *interfaces.SwInterfaceTagAddDelReply:
		if req, ok := r.req.(*interfaces.SwInterfaceTagAddDel); ok {
			updated := false
			for i := range r.ch.swDetails {
				if r.ch.swDetails[i].SwIfIndex == req.SwIfIndex {
					if req.IsAdd {
						r.ch.swDetails[i].Tag = req.Tag
					} else {
						r.ch.swDetails[i].Tag = ""
					}
					updated = true
					break
				}
			}
			if !updated && req.IsAdd {
				r.ch.swDetails = append(r.ch.swDetails, interfaces.SwInterfaceDetails{
					SwIfIndex: req.SwIfIndex,
					Tag:       req.Tag,
				})
			}
		}
	case *bond.BondAddMemberReply, *bond.BondDetachMemberReply, *lcp.LcpItfPairAddDelReply:
	default:
		return fmt.Errorf("unexpected reply type %T", reply)
	}
	return nil
}

type bondFakeMultiCtx struct {
	items []api.Message
	idx   int
	err   error
}

func (m *bondFakeMultiCtx) ReceiveReply(reply api.Message) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if m.idx >= len(m.items) {
		return true, nil
	}
	src := m.items[m.idx]
	m.idx++
	switch dst := reply.(type) {
	case *interfaces.SwInterfaceDetails:
		s, ok := src.(*interfaces.SwInterfaceDetails)
		if !ok {
			return false, fmt.Errorf("bad sw detail %T", src)
		}
		*dst = *s
	case *bond.SwBondInterfaceDetails:
		s, ok := src.(*bond.SwBondInterfaceDetails)
		if !ok {
			return false, fmt.Errorf("bad bond detail %T", src)
		}
		*dst = *s
	case *bond.SwMemberInterfaceDetails:
		s, ok := src.(*bond.SwMemberInterfaceDetails)
		if !ok {
			return false, fmt.Errorf("bad member detail %T", src)
		}
		*dst = *s
	case *lacp.SwInterfaceLacpDetails:
		s, ok := src.(*lacp.SwInterfaceLacpDetails)
		if !ok {
			return false, fmt.Errorf("bad lacp detail %T", src)
		}
		*dst = *s
	}
	return false, nil
}

func TestVPPBondExactOrReject(t *testing.T) {
	ch := &bondFakeChannel{bondIdx: 9}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{chReady: true, names: newNameMap()}}

	cases := []struct {
		name string
		spec iface.BondSpec
		want string
	}{
		{"min-links", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, MinLinks: 2, MinLinksSet: true}, "min-links"},
		{"primary", iface.BondSpec{Name: "bond0", Mode: iface.BondModeActiveBackup, Primary: "eth0"}, "primary"},
		{"primary-reselect", iface.BondSpec{Name: "bond0", Mode: iface.BondModeActiveBackup, PrimaryReselectSet: true}, "primary-reselect"},
		{"fail-over-mac", iface.BondSpec{Name: "bond0", Mode: iface.BondModeActiveBackup, FailOverMacSet: true}, "fail-over-mac"},
		{"miimon", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, Miimon: 100, MiimonSet: true}, "miimon"},
		{"up-delay", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, UpDelaySet: true}, "up-delay"},
		{"down-delay", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, DownDelaySet: true}, "down-delay"},
		{"system-priority", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, LACPSystemPriority: 4096, LACPSystemPrioritySet: true}, "lacp system-priority"},
		{"lacp-select", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, LACPSelectSet: true}, "lacp select"},
		{"encap2+3", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, HashPolicy: iface.BondHashPolicyEncap23}, "encap2+3"},
		{"encap3+4", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, HashPolicy: iface.BondHashPolicyEncap34}, "encap3+4"},
		{"vlan+srcmac", iface.BondSpec{Name: "bond0", Mode: iface.BondMode8023AD, HashPolicy: iface.BondHashPolicyVLANSrcMAC}, "vlan+srcmac"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := b.CreateBond(tc.spec)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}

	t.Run("lacp_plugin_tree_validator_and_doctor", func(t *testing.T) {
		tree := config.NewTree()
		ifTree := tree.GetOrCreateContainer("interface")
		ifTree.Set("backend", "vpp")
		bondEntry := config.NewTree()
		bondEntry.Set("name", "bond0")
		bondEntry.Set("mode", "802.3ad")
		ifTree.AddListEntry("bond", "bond0", bondEntry)

		if err := verifyLACPPluginTree(tree); err == nil || !strings.Contains(err.Error(), fixEnableVPPLACPPlugin) {
			t.Fatalf("expected refusal naming %q, got %v", fixEnableVPPLACPPlugin, err)
		}
		diags := checkVPPLACPPlugin(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 || diags[0].Code != codeDoctorVPPLACP {
			t.Fatalf("expected 1 %s diagnostic, got %+v", codeDoctorVPPLACP, diags)
		}

		// Static mode does not require lacp_plugin.so.
		bondEntry.Set("mode", "active-backup")
		if err := verifyLACPPluginTree(tree); err != nil {
			t.Fatalf("static mode should not require lacp plugin: %v", err)
		}

		// Default (omitted) mode is 802.3ad and requires lacp_plugin.so.
		bondDefault := config.NewTree()
		bondDefault.Set("name", "bond1")
		ifTree.AddListEntry("bond", "bond1", bondDefault)
		if err := verifyLACPPluginTree(tree); err == nil || !strings.Contains(err.Error(), "bond1") {
			t.Fatalf("omitted mode should require lacp plugin for bond1, got %v", err)
		}

		// Enabling vpp.plugins.lacp satisfies validator and doctor.
		tree.GetOrCreateContainer("vpp").GetOrCreateContainer("plugins").Set("lacp", "true")
		if err := verifyLACPPluginTree(tree); err != nil {
			t.Fatalf("expected pass with vpp.plugins.lacp=true, got %v", err)
		}
		if diags := checkVPPLACPPlugin(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("expected 0 diagnostics, got %+v", diags)
		}
	})
}

func TestVPPBondCreateAddDelListAndRoleGuards(t *testing.T) {
	origLCP := getActiveLCPSettings
	origMethod := getActiveVPPStartMethod
	t.Cleanup(func() {
		getActiveLCPSettings = origLCP
		getActiveVPPStartMethod = origMethod
	})
	getActiveLCPSettings = func() (vppcomp.LCPSettings, bool) { return vppcomp.LCPSettings{Enabled: true}, true }
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }

	ch := &bondFakeChannel{
		bondIdx: 9,
		swDetails: []interfaces.SwInterfaceDetails{
			{SwIfIndex: 1, InterfaceName: "eth0"},
			{SwIfIndex: 9, InterfaceName: "BondEthernet0", InterfaceDevType: "bond"},
		},
		bondDetails: []bond.SwBondInterfaceDetails{
			{SwIfIndex: 9, ID: 0, Mode: bond.BOND_API_MODE_LACP, Lb: bond.BOND_API_LB_ALGO_L34, ActiveMembers: 1, Members: 1, InterfaceName: "BondEthernet0"},
		},
		memberRows: []bond.SwMemberInterfaceDetails{
			{SwIfIndex: 1, InterfaceName: "eth0", IsPassive: true, IsLongTimeout: false},
		},
		lacpRows: []lacp.SwInterfaceLacpDetails{
			{
				SwIfIndex:     1,
				InterfaceName: "eth0",
				ActorSystem:   ethernet_types.MacAddress{0x02, 0, 0, 0, 0, 1},
				PartnerSystem: ethernet_types.MacAddress{0x02, 0, 0, 0, 0, 2},
				ActorKey:      10,
				PartnerKey:    20,
				ActorState:    0x3f,
				PartnerState:  0x3d,
			},
		},
	}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{chReady: true, names: newNameMap()}}
	b.names.Add("eth0", 1, "eth0")

	if !b.ShouldDrainBonds() {
		t.Fatal("expected ShouldDrainBonds() == true for exec VPP")
	}
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodSystemd, true }
	if b.ShouldDrainBonds() {
		t.Fatal("expected ShouldDrainBonds() == false for systemd VPP")
	}

	spec := iface.BondSpec{
		Name:       "bond0",
		Mode:       iface.BondMode8023AD,
		HashPolicy: iface.BondHashPolicyLayer34,
		LACPRate:   iface.BondLACPRateFast,
		LACPMode:   iface.BondLACPModePassive,
	}
	if err := b.CreateBond(spec); err != nil {
		t.Fatalf("CreateBond: %v", err)
	}
	if err := b.BondAddMember("bond0", "eth0", spec); err != nil {
		t.Fatalf("BondAddMember: %v", err)
	}
	if err := b.SetupLCPPair("bond0", "bond0"); err != nil {
		t.Fatalf("SetupLCPPair on bond0 should succeed: %v", err)
	}

	// Enslaved member must refuse LCP, mirror, and bridge membership.
	if err := b.SetupLCPPair("eth0", "eth0"); err == nil {
		t.Fatal("expected SetupLCPPair on enslaved member eth0 to fail")
	}
	if err := b.SetupMirror("eth0", "bond0", true, false); err == nil {
		t.Fatal("expected SetupMirror with enslaved member source to fail")
	}
	if err := b.BridgeAddPort("br0", "eth0"); err == nil {
		t.Fatal("expected BridgeAddPort on enslaved member eth0 to fail")
	}

	// Verify ListInterfaces populates bond metadata and LACP state with no LACPDU counters.
	infos, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	var gotBond *iface.InterfaceInfo
	for i := range infos {
		if infos[i].Name == "bond0" {
			gotBond = &infos[i]
		}
	}
	if gotBond == nil || gotBond.Type != iface.TypeBond || gotBond.Bond == nil {
		t.Fatalf("expected bond0 InterfaceInfo with Bond payload, got %+v", gotBond)
	}
	if gotBond.Bond.Mode != "802.3ad" || gotBond.Bond.HashPolicy != "layer3+4" || gotBond.Bond.LACPRate != "fast" || gotBond.Bond.LACPMode != "passive" {
		t.Fatalf("unexpected BondInfo: %+v", gotBond.Bond)
	}
	if len(gotBond.Bond.Members) != 1 || gotBond.Bond.Members[0].LACPDURx != nil || gotBond.Bond.Members[0].LACPDUTx != nil {
		t.Fatalf("unexpected BondInfo.Members: %+v", gotBond.Bond.Members)
	}
	if gotBond.Bond.Members[0].State != "active" || !strings.Contains(gotBond.Bond.Members[0].ActorState, "collecting") {
		t.Fatalf("unexpected LACP member state: %+v", gotBond.Bond.Members[0])
	}

	if err := b.BondDelMember("eth0"); err != nil {
		t.Fatalf("BondDelMember: %v", err)
	}
	if err := b.DeleteInterface("bond0"); err != nil {
		t.Fatalf("DeleteInterface: %v", err)
	}
}

// TestVPPBondMembersUnread covers a VPP that answers the list of interfaces and not one of
// the questions about a bond.
//
// VALIDATES: a bond says that its members were not read when VPP gives no answer about them,
// or about the LACP state of an 802.3ad bond. A bond of another mode needs no LACP state.
// PREVENTS: a failed read that looks like a bond with no working member, or with all of them.
// MUTATION: drop the line that sets MembersUnread after dumpBondMembers, or lacpUnread.
func TestVPPBondMembersUnread(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   bond.BondMode
		silent api.Message
		want   bool
	}{
		{"everything read", bond.BOND_API_MODE_LACP, nil, false},
		{"no members", bond.BOND_API_MODE_LACP, &bond.SwMemberInterfaceDump{}, true},
		{"no LACP state", bond.BOND_API_MODE_LACP, &lacp.SwInterfaceLacpDump{}, true},
		{"no LACP state to need", bond.BOND_API_MODE_ACTIVE_BACKUP, &lacp.SwInterfaceLacpDump{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := &bondFakeChannel{
				bondDetails: []bond.SwBondInterfaceDetails{{SwIfIndex: 5, Mode: tc.mode}},
				memberRows:  []bond.SwMemberInterfaceDetails{{SwIfIndex: 1, InterfaceName: "eth0"}},
				silent:      tc.silent,
			}
			b := &vppBackendImpl{ch: ch, backendState: &backendState{chReady: true, names: newNameMap()}}
			infos := []iface.InterfaceInfo{{Name: "uplink", Index: 5, Type: iface.TypeBond}, {Name: "eth0", Index: 1}}
			b.fillBondInfos(infos)
			if infos[0].Bond == nil {
				t.Fatal("the bond has no data")
			}
			if infos[0].Bond.MembersUnread != tc.want {
				t.Fatalf("MembersUnread = %v, want %v", infos[0].Bond.MembersUnread, tc.want)
			}
		})
	}
}

// TestVPPBondCreateAsksForAHash covers the load balance of each bond mode.
//
// VALIDATES: each mode sends VPP a hash that VPP takes.
// PREVENTS: a round-robin, active-backup or broadcast bond that VPP refuses. VPP v26.06 answers
// "Invalid argument" to the values RR, BC and AB, in each mode.
// MUTATION: send BOND_API_LB_ALGO_AB for active-backup.
func TestVPPBondCreateAsksForAHash(t *testing.T) {
	for _, tc := range []struct {
		mode iface.BondMode
		want bond.BondMode
		lb   bond.BondLbAlgo
	}{
		{iface.BondModeBalanceRR, bond.BOND_API_MODE_ROUND_ROBIN, bond.BOND_API_LB_ALGO_L2},
		{iface.BondModeActiveBackup, bond.BOND_API_MODE_ACTIVE_BACKUP, bond.BOND_API_LB_ALGO_L2},
		{iface.BondModeBroadcast, bond.BOND_API_MODE_BROADCAST, bond.BOND_API_LB_ALGO_L2},
		{iface.BondModeBalanceXOR, bond.BOND_API_MODE_XOR, bond.BOND_API_LB_ALGO_L23},
		{iface.BondMode8023AD, bond.BOND_API_MODE_LACP, bond.BOND_API_LB_ALGO_L23},
	} {
		mode, lb, err := mapVPPBondModeAndLB(iface.BondSpec{Name: "bond0", Mode: tc.mode})
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if mode != tc.want || lb != tc.lb {
			t.Errorf("%s sends %s and %s, want %s and %s", tc.mode, mode, lb, tc.want, tc.lb)
		}
	}
}

// TestVPPGetLinkReportsAdoptedBondMemberMaster proves that GetLink and
// GetInterface populate MasterIndex for a port already enslaved to a kept VPP
// bond on daemon restart, and clear it once detached.
//
// VALIDATES: spec-bgp-netns (bgp-vpp-elsewhere) -- restarting Ze against a
// running external VPP adopts an existing bond and its members without calling
// BondAddMember again (which VPP refuses with Value already exists -81).
// PREVENTS: portInBond seeing MasterIndex == 0 from GetLink on VPP and crashing
// daemon startup by re-adding an already enslaved member.
// MUTATION: remove fillBondMaster from GetLink and GetInterface.
func TestVPPGetLinkReportsAdoptedBondMemberMaster(t *testing.T) {
	ch := &bondFakeChannel{
		bondIdx: 9,
		swDetails: []interfaces.SwInterfaceDetails{
			{SwIfIndex: 4, InterfaceName: "tap4", InterfaceDevType: "virtio"},
			{SwIfIndex: 9, InterfaceName: "BondEthernet0", InterfaceDevType: "bond", Tag: madeTagPrefix + "bond0"},
		},
		bondDetails: []bond.SwBondInterfaceDetails{
			{SwIfIndex: 9, ID: 0, Mode: bond.BOND_API_MODE_ACTIVE_BACKUP, Lb: bond.BOND_API_LB_ALGO_L2, ActiveMembers: 1, Members: 1, InterfaceName: "BondEthernet0"},
		},
		memberRows: []bond.SwMemberInterfaceDetails{
			{SwIfIndex: 4, InterfaceName: "tap4"},
		},
	}
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names: newNameMap(),
		},
	}
	if err := b.populateNameMap(); err != nil {
		t.Fatalf("populateNameMap: %v", err)
	}

	// Read the bond link BEFORE the member link, matching portInBridge's exact
	// call order: GetLink("bond0") must not overwrite bondMembers with the
	// native VPP name "BondEthernet0".
	bondLink, err := b.GetLink("bond0")
	if err != nil {
		t.Fatalf("GetLink(bond0): %v", err)
	}
	if bondLink.Index != 9 || bondLink.Bond == nil || bondLink.Bond.Mode != "active-backup" {
		t.Fatalf("GetLink(bond0) = %+v, want Index 9 with active-backup BondInfo", bondLink)
	}
	if owner, ok := b.bondMemberOwner("tap4"); !ok || owner != "bond0" {
		t.Fatalf("bondMemberOwner(tap4) after GetLink(bond0) = (%q, %v), want (\"bond0\", true)", owner, ok)
	}

	link, err := b.GetLink("tap4")
	if err != nil {
		t.Fatalf("GetLink(tap4): %v", err)
	}
	if link.MasterIndex != bondLink.Index {
		t.Fatalf("GetLink(tap4).MasterIndex = %d, want %d (BondEthernet0)", link.MasterIndex, bondLink.Index)
	}
	full, err := b.GetInterface("tap4")
	if err != nil {
		t.Fatalf("GetInterface(tap4): %v", err)
	}
	if full.MasterIndex != bondLink.Index {
		t.Fatalf("GetInterface(tap4).MasterIndex = %d, want %d (BondEthernet0)", full.MasterIndex, bondLink.Index)
	}

	if err := b.BondDelMember("tap4"); err != nil {
		t.Fatalf("BondDelMember(tap4): %v", err)
	}
	afterDel, err := b.GetLink("tap4")
	if err != nil {
		t.Fatalf("GetLink(tap4) after detach: %v", err)
	}
	if afterDel.MasterIndex != 0 {
		t.Fatalf("GetLink(tap4).MasterIndex after detach = %d, want 0", afterDel.MasterIndex)
	}
}

// TestShouldDrainBondsOnlyUnderExec verifies that 802.3ad LACP bond drain on
// clean Ze shutdown runs only when active under exec; under systemd (VPP
// outlives Ze) or when VPP is inactive, it returns false.
//
// VALIDATES: D-1, AC-25/C-4 -- ShouldDrainBonds() returns true only for active exec.
// PREVENTS: draining LACP bonds on Ze restart when VPP outlives Ze under systemd.
// MUTATION: red when ShouldDrainBonds returns true for StartMethodSystemd or inactive.
func TestShouldDrainBondsOnlyUnderExec(t *testing.T) {
	origMethod := getActiveVPPStartMethod
	t.Cleanup(func() {
		getActiveVPPStartMethod = origMethod
	})

	b := &vppBackendImpl{}
	for _, tc := range []struct {
		name   string
		method vppcomp.StartMethod
		active bool
		want   bool
	}{
		{name: "active exec", method: vppcomp.StartMethodExec, active: true, want: true},
		{name: "active systemd", method: vppcomp.StartMethodSystemd, active: true, want: false},
		{name: "active none", method: vppcomp.StartMethodNone, active: true, want: false},
		{name: "inactive exec", method: vppcomp.StartMethodExec, active: false, want: false},
		{name: "inactive systemd", method: vppcomp.StartMethodSystemd, active: false, want: false},
		{name: "inactive none", method: vppcomp.StartMethodNone, active: false, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return tc.method, tc.active }
			if got := b.ShouldDrainBonds(); got != tc.want {
				t.Errorf("ShouldDrainBonds() = %t, want %t (method=%q active=%t)", got, tc.want, tc.method, tc.active)
			}
		})
	}
}
