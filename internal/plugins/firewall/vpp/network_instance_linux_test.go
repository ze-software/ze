// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Selective per-instance SwIfIndex binding and live reload

//go:build linux

package firewallvpp

import (
	"slices"
	"testing"

	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: spec-vrf-7-firewall-and-conntrack AC-1 and AC-5 on VPP:
// per-instance ACLs bind solely to member SwIfIndex interfaces of that network
// instance (resolving ze:<name> tags and native names) while preserving foreign
// ACLs and ze-hold/deny, live reload updates/unbinds/deletes departed VRF ACLs
// without disturbing default rules, and readACLBindings counts the 255-ACL cap
// per interface scope rather than globally.
// PREVENTS: VPP ACLs leaking across VRFs, orphaned per-instance ACLs surviving
// reload, or one interface's foreign ACL count blocking an unrelated VRF.
func TestVPPNetworkInstanceSelectiveBindingAndReload(t *testing.T) {
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{
		"eth0":               1,
		"GigabitEthernet0/1": 2,
		"eth2":               3,
		"eth3":               4,
	})
	ops.ifaceTags[2] = "ze:wan1"
	ops.ifaceTags[3] = "ze:eth2"

	// Seed waiting-tunnel deny ACL and foreign ACLs on eth1 (index 2).
	const (
		denyIdx       uint32 = 99
		foreignInIdx  uint32 = 1000
		foreignOutIdx uint32 = 1001
	)
	ops.existingACL = []aclDumpEntry{
		{Index: denyIdx, Tag: denyACLTag},
		{Index: foreignInIdx, Tag: "other/in"},
		{Index: foreignOutIdx, Tag: "other/out"},
	}
	ops.ifaceLists[2] = ifaceACLList{
		nInput: 2,
		acls:   []uint32{denyIdx, foreignInIdx, foreignOutIdx},
	}

	topo1 := &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "blue", TableID: 1002, Members: []string{"eth2"}},
			{Name: "red", TableID: 1001, Members: []string{"wan1"}},
		},
		DefaultInterfaces: []string{"eth0", "eth3"},
	}

	desired1 := []firewall.Table{
		{
			Name:     "ze_def",
			Family:   firewall.FamilyInet,
			Topology: topo1,
			Chains: []firewall.Chain{
				filterChain("in", firewall.HookInput, acceptTerm("bgp", firewall.MatchInputNetworkInstance{Name: "default"}, firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(179))),
			},
		},
		{
			Name:     "ze_red",
			Family:   firewall.FamilyInet,
			Topology: topo1,
			Chains: []firewall.Chain{
				filterChain("in", firewall.HookInput, acceptTerm("ssh", firewall.MatchInputNetworkInstance{Name: "red"}, firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(22))),
				filterChain("out", firewall.HookOutput, acceptTerm("dns", firewall.MatchOutputNetworkInstance{Name: "red"}, firewall.MatchProtocol{Protocol: "udp"}, destinationPort(53))),
			},
		},
		{
			Name:     "ze_blue",
			Family:   firewall.FamilyInet,
			Topology: topo1,
			Chains: []firewall.Chain{
				filterChain("in", firewall.HookForward, acceptTerm("https", firewall.MatchInputNetworkInstance{Name: "blue"}, firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(443))),
			},
		},
	}

	b := newOpsBackend()
	if err := applyWithOpsLocked(b, ops, desired1); err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	aclIndexByTag := make(map[string]uint32, len(ops.existingACL))
	for _, entry := range ops.existingACL {
		aclIndexByTag[entry.Tag] = entry.Index
		for _, r := range entry.Rules {
			if r.IsPermit == acl_types.ACL_ACTION_API_PERMIT_REFLECT {
				t.Fatalf("ACL %q emitted stateful PERMIT_REFLECT", entry.Tag)
			}
		}
	}

	defInIdx, ok := aclIndexByTag["ze/ze_def/in/default"]
	if !ok {
		t.Fatalf("missing ze/ze_def/in/default in %v", aclIndexByTag)
	}
	redInIdx, ok := aclIndexByTag["ze/ze_red/in/red"]
	if !ok {
		t.Fatalf("missing ze/ze_red/in/red in %v", aclIndexByTag)
	}
	redOutIdx, ok := aclIndexByTag["ze/ze_red/out/red"]
	if !ok {
		t.Fatalf("missing ze/ze_red/out/red in %v", aclIndexByTag)
	}
	blueInIdx, ok := aclIndexByTag["ze/ze_blue/in/blue"]
	if !ok {
		t.Fatalf("missing ze/ze_blue/in/blue in %v", aclIndexByTag)
	}

	// Default interfaces (1, 4) get only default ACL.
	for _, sw := range []interface_types.InterfaceIndex{1, 4} {
		got := ops.ifaceLists[sw]
		if got.nInput != 1 || !slices.Equal(got.acls, []uint32{defInIdx}) {
			t.Errorf("default swIfIndex %d list = (nIn=%d, %v), want (1, [%d])", sw, got.nInput, got.acls, defInIdx)
		}
	}
	// Red interface (2) preserves deny+foreign ACLs and binds red input+output ACLs only.
	if got := ops.ifaceLists[2]; got.nInput != 3 || !slices.Equal(got.acls, []uint32{denyIdx, foreignInIdx, redInIdx, foreignOutIdx, redOutIdx}) {
		t.Errorf("red swIfIndex 2 list = (nIn=%d, %v)", got.nInput, got.acls)
	}
	// Blue interface (3) gets blue ACL only.
	if got := ops.ifaceLists[3]; got.nInput != 1 || !slices.Equal(got.acls, []uint32{blueInIdx}) {
		t.Errorf("blue swIfIndex 3 list = (nIn=%d, %v), want (1, [%d])", got.nInput, got.acls, blueInIdx)
	}

	// Step 2: Live reload moves eth2 from blue -> red, deletes ze_blue, updates ze_red, preserves ze_def.
	topo2 := &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "red", TableID: 1001, Members: []string{"eth2", "wan1"}},
		},
		DefaultInterfaces: []string{"eth0", "eth3"},
	}
	desired2 := []firewall.Table{
		{
			Name:     "ze_def",
			Family:   firewall.FamilyInet,
			Topology: topo2,
			Chains:   desired1[0].Chains,
		},
		{
			Name:     "ze_red",
			Family:   firewall.FamilyInet,
			Topology: topo2,
			Chains: []firewall.Chain{
				filterChain("in", firewall.HookInput, acceptTerm("ssh-alt", firewall.MatchInputNetworkInstance{Name: "red"}, firewall.MatchProtocol{Protocol: "tcp"}, destinationPort(2222))),
				filterChain("out", firewall.HookOutput, acceptTerm("dns", firewall.MatchOutputNetworkInstance{Name: "red"}, firewall.MatchProtocol{Protocol: "udp"}, destinationPort(53))),
			},
		},
	}

	if err := applyWithOpsLocked(b, ops, desired2); err != nil {
		t.Fatalf("reload apply: %v", err)
	}

	// Default interfaces keep exact same default ACL index.
	for _, sw := range []interface_types.InterfaceIndex{1, 4} {
		got := ops.ifaceLists[sw]
		if got.nInput != 1 || !slices.Equal(got.acls, []uint32{defInIdx}) {
			t.Errorf("after reload, default swIfIndex %d list = (nIn=%d, %v), want (1, [%d])", sw, got.nInput, got.acls, defInIdx)
		}
	}
	// eth2 (index 3) is now unbound from blue and bound to red's input+output ACLs.
	if got := ops.ifaceLists[3]; got.nInput != 1 || !slices.Equal(got.acls, []uint32{redInIdx, redOutIdx}) {
		t.Errorf("after reload, moved swIfIndex 3 list = (nIn=%d, %v), want (1, [%d %d])", got.nInput, got.acls, redInIdx, redOutIdx)
	}
	// Detached blue ACL was deleted from VPP.
	for _, entry := range ops.existingACL {
		if entry.Tag == "ze/ze_blue/in/blue" || entry.Index == blueInIdx {
			t.Errorf("detached blue ACL still present after reload: %+v", entry)
		}
	}

	// Step 3: Per-interface ACL count check: 255 foreign ACLs on default eth0 (index 1)
	// does NOT block applying an ACL scoped solely to red (index 2).
	highForeign := make([]uint32, 255)
	for i := range highForeign {
		highForeign[i] = uint32(2000 + i)
	}
	ops.ifaceLists[1] = ifaceACLList{nInput: 255, acls: highForeign}
	redOnly := []firewall.Table{desired2[1]}
	if err := applyWithOpsLocked(b, ops, redOnly); err != nil {
		t.Fatalf("red-only apply should not fail on default eth0's 255 foreign ACLs: %v", err)
	}
	// Unbinding defInIdx from eth0 leaves its 255 foreign ACLs intact.
	if got := ops.ifaceLists[1]; got.nInput != 255 || len(got.acls) != 255 {
		t.Errorf("eth0 foreign ACLs = (nIn=%d, len=%d), want (255, 255)", got.nInput, len(got.acls))
	}
	// Adding a default ACL back now exceeds 255 on eth0 and refuses before any bind.
	bindBefore := ops.countPrefix("bind:")
	if err := applyWithOpsLocked(b, ops, desired2); err == nil {
		t.Fatal("expected 256-ACL refusal on eth0 when adding default ACL")
	}
	if ops.countPrefix("bind:") != bindBefore {
		t.Errorf("bind was called despite 256-ACL refusal on eth0")
	}
}
