// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the outbound forward entry and its optional template
// Related: forward_template_linux.go -- forwardEntryTemplates and asksForSA, the code under test
// Related: ../engine/forward_entry_integration_linux_test.go -- the packets that the template lets pass

//go:build linux

package dataplane

import (
	"net"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: the kernel policy of the forward entry has one optional ESP template in tunnel
// mode with no address, no SPI and no reqid, in both families. It is read back as a bypass
// with no mode, endpoint or reqid. A gate, an operator decision, a delivery entry, a hold and a
// final entry get no template. A tunnel entry and an OSPFv3 entry keep the one that a packet has
// to meet, and are read back as entries that protect.
// Method: xfrmPolicyFromParams for each entry, and policyInfoFromKernel over its answer, with
// the unspecified addresses that the kernel lists for a template without any.
// PREVENTS: a forward entry that drops what another tunnel brought, a pass that widens to any
// other entry, and a listing that calls the forward entry `protect`.
// MUTATION: Optional 0 in forwardEntryTemplates fails the forward entry. Dropping its test of
// the action gives the discard of a Child SA a template, that of the role the catch-all in FWD,
// and that of the direction the delivery entry. len(p.Tmpls) for asksForSA in policyInfoFromKernel reads it as protect.
func TestForwardEntryAcceptsATunnelOrNone(t *testing.T) {
	tunnel := SPParams{
		Src: mustCIDR(t, "10.0.0.0/8"), Dst: mustCIDR(t, "10.2.0.0/16"), Dir: SADirOut, Priority: 1000,
		Proto: 50, Mode: ModeTunnel, ReqID: 7, Role: PolicyRoleChildSA, Owner: "spoke-b",
		TunnelSrc: net.ParseIP("192.0.2.1"), TunnelDst: net.ParseIP("192.0.2.3"),
	}
	plain := func(action SPAction, role PolicyRole, dir SADir) SPParams {
		return SPParams{Src: tunnel.Src, Dst: tunnel.Dst, Dir: dir, Priority: 1001, Action: action, Role: role, Owner: tunnel.Owner}
	}
	forward := plain(SPActionBypass, PolicyRoleChildSA, SADirFwd)
	forward6 := forward
	forward6.Src, forward6.Dst = mustCIDR(t, "2001:db8:1::/48"), mustCIDR(t, "2001:db8:2::/48")
	everything := func(action SPAction, role PolicyRole, dir SADir) SPParams {
		return SPParams{Src: mustCIDR(t, "0.0.0.0/0"), Dst: mustCIDR(t, "0.0.0.0/0"), Dir: dir, Priority: PriorityUnmatched, Action: action, Role: role}
	}
	ospf := SPParams{
		Src: mustCIDR(t, "::/0"), Dst: mustCIDR(t, "::/0"), Dir: SADirIn, UpperProto: 89,
		Proto: 50, Mode: ModeTransport, ReqID: 9, Role: PolicyRoleOSPF,
	}
	ospfDrop := ospf
	ospfDrop.Proto, ospfDrop.Mode, ospfDrop.ReqID = 0, 0, 0
	ospfDrop.Action, ospfDrop.Role = SPActionDiscard, PolicyRoleOSPFCatchAll
	tests := []struct {
		name      string
		params    SPParams
		templates int
		action    SPAction
	}{
		{"the forward entry", forward, 1, SPActionBypass},
		{"the forward entry for IPv6", forward6, 1, SPActionBypass},
		{"the delivery entry", plain(SPActionBypass, PolicyRoleChildSA, SADirOut), 0, SPActionBypass},
		{"a gate or a decision of a bypass", plain(SPActionBypass, PolicyRoleOperator, SADirFwd), 0, SPActionBypass},
		{"a decision of a discard", plain(SPActionDiscard, PolicyRoleOperator, SADirFwd), 0, SPActionDiscard},
		{"an interface exemption", plain(SPActionBypass, PolicyRoleInterfaceExemption, SADirFwd), 0, SPActionBypass},
		{"a hold", plain(SPActionDiscard, PolicyRoleTunnelHold, SADirOut), 0, SPActionDiscard},
		{"a discard with the role and the direction of the forward entry", plain(SPActionDiscard, PolicyRoleChildSA, SADirFwd), 0, SPActionDiscard},
		{"a catch-all that passes", everything(SPActionBypass, PolicyRoleCatchAll, SADirOut), 0, SPActionBypass},
		{"a catch-all that passes, in FWD", everything(SPActionBypass, PolicyRoleCatchAll, SADirFwd), 0, SPActionBypass},
		{"a catch-all that drops", everything(SPActionDiscard, PolicyRoleCatchAll, SADirOut), 0, SPActionDiscard},
		{"an OSPFv3 entry", ospf, 1, SPActionProtect},
		{"the final drop of OSPFv3", ospfDrop, 0, SPActionDiscard},
		{"a tunnel entry", tunnel, 1, SPActionProtect},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			policy, err := xfrmPolicyFromParams(tc.params)
			if err != nil {
				t.Fatalf("build the kernel policy: %v", err)
			}
			if len(policy.Tmpls) != tc.templates {
				t.Fatalf("the policy has %d templates, want %d: %+v", len(policy.Tmpls), tc.templates, policy.Tmpls)
			}
			protects := tc.action == SPActionProtect
			if tc.templates == 1 && !protects {
				got := policy.Tmpls[0]
				if got.Proto != netlink.XFRM_PROTO_ESP || got.Mode != netlink.XFRM_MODE_TUNNEL || got.Optional != 1 {
					t.Errorf("the template is %s, optional %d, want ESP in tunnel mode, optional 1", got, got.Optional)
				}
				if got.Src != nil || got.Dst != nil || got.Reqid != 0 || got.Spi != 0 {
					t.Errorf("the template is %s, want no address, no reqid and no SPI", got)
				}
				policy.Tmpls[0].Src, policy.Tmpls[0].Dst = net.ParseIP("0.0.0.0"), net.ParseIP("0.0.0.0")
			}
			info := (&xfrmBackend{}).policyInfoFromKernel(policy)
			if info.Action != tc.action {
				t.Errorf("it is read back with action %d, want %d", info.Action, tc.action)
			}
			if protects {
				if policy.Tmpls[0].Optional != 0 {
					t.Errorf("the template is %s, optional %d, want one that each packet has to meet", policy.Tmpls[0], policy.Tmpls[0].Optional)
				}
				if info.Mode != tc.params.Mode || info.ReqID != tc.params.ReqID {
					t.Errorf("it is read back as %+v, want its mode and reqid", info)
				}
				if tc.params.Mode == ModeTunnel && !info.TunnelDst.Equal(tc.params.TunnelDst) {
					t.Errorf("the tunnel entry is read back as %+v, want its endpoints", info)
				}
				return
			}
			if info.Mode != 0 || info.ReqID != 0 || info.TunnelSrc != nil || info.TunnelDst != nil {
				t.Errorf("it is read back with mode %d, reqid %d and endpoints %v and %v, want none",
					info.Mode, info.ReqID, info.TunnelSrc, info.TunnelDst)
			}
		})
	}
}

// VALIDATES: the removal of old rules with a tunnel up takes the forward entry out with what
// passes, before the SA and the tunnel entry, and the final drop last.
// Method: RemoveKernelRules over a stand-in for the kernel that records each delete. The
// namespace keeps the sign apart from that of the host.
// PREVENTS: a forward entry that stays in force after the SAs and the tunnel entries are gone.
// MUTATION: len(p.Tmpls) == 0 for !asksForSA(p) in findKernelRules deletes the SA first.
func TestOldForwardEntryGoesWithWhatPasses(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	shortenRulesWatch(t)
	list, del, states, stateDel, read := xfrmPolicyList, xfrmPolicyDel, xfrmStateList, xfrmStateDel, xfrmDefaultsRead
	t.Cleanup(func() {
		xfrmPolicyList, xfrmPolicyDel, xfrmStateList, xfrmStateDel, xfrmDefaultsRead = list, del, states, stateDel, read
	})
	here, there := net.ParseIP("192.0.2.1"), net.ParseIP("192.0.2.3")
	hub, spoke := mustCIDR(t, "10.0.0.0/8"), mustCIDR(t, "10.2.0.0/16")
	const tunnel, forward, drop = "the tunnel entry", "the forward entry", "the drop"
	names := map[int]string{}
	entry := func(name string, step int, p netlink.XfrmPolicy) netlink.XfrmPolicy {
		p.Src, p.Dst, p.Index = hub, spoke, int(PolicyIndexFirst)+step*int(policyIndexStep)
		names[p.Index] = name
		return p
	}
	policies := []netlink.XfrmPolicy{
		entry(tunnel, 0, netlink.XfrmPolicy{Dir: netlink.XFRM_DIR_OUT, Action: netlink.XFRM_POLICY_ALLOW, Tmpls: []netlink.XfrmPolicyTmpl{{
			Src: here, Dst: there, Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Reqid: 7,
		}}}),
		entry(forward, 1, netlink.XfrmPolicy{Dir: netlink.XFRM_DIR_FWD, Action: netlink.XFRM_POLICY_ALLOW, Tmpls: []netlink.XfrmPolicyTmpl{{
			Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Optional: 1,
		}}}),
		entry(drop, 2, netlink.XfrmPolicy{Dir: netlink.XFRM_DIR_OUT, Action: netlink.XFRM_POLICY_BLOCK}),
	}
	var gone []string
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) { return policies, nil }
	xfrmPolicyDel = func(p *netlink.XfrmPolicy) error { gone = append(gone, names[p.Index]); return nil }
	xfrmStateList = func(int) ([]netlink.XfrmState, error) {
		return []netlink.XfrmState{{Src: here, Dst: there, Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Spi: 0x77, Reqid: 7}}, nil
	}
	xfrmStateDel = func(*netlink.XfrmState) error { gone = append(gone, "the SA"); return nil }
	xfrmDefaultsRead = func() (xfrmPolicyDefaults, error) { return xfrmPolicyDefaults{fwd: xfrmDefaultAccept}, nil }
	if _, err := RemoveKernelRules(func() {}); err != nil {
		t.Fatalf("remove the rules: %v", err)
	}
	if want := []string{forward, "the SA", tunnel, drop}; !slices.Equal(gone, want) {
		t.Errorf("the rules went in the order %q, want %q", gone, want)
	}
}
