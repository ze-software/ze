// VALIDATES: RFC4301-4.4.1-3 on VPP — the VPP backend accepts, installs, upserts,
// reads back, and selector-removes final DISCARD and BYPASS catch-all entries on the
// bound WAN SPD at math.MinInt32, and refuses invalid or non-template-free final
// SPD entry dispositions before touching VPP.
// PREVENTS: VPP rejecting `unmatched discard`, tying catch-all rank with operator
// order, failing selector-based removal across disposition changes, or accepting
// PROTECT/RESOLVE/unknown dispositions on a final catch-all entry.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"math"
	"net"
	"net/netip"
	"testing"

	"go.fd.io/govpp/binapi/ipsec_types"
)

// RFC requirement: RFC4301-4.4.1-3 positive -- VPP backend accepts and installs/removes final DISCARD and BYPASS catch-all entries on the bound WAN SPD at math.MinInt32.
func TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf(t *testing.T) {
	const wanIface = "wan0"
	wanIP := netip.MustParseAddr("192.0.2.1")
	ch := &readbackTestChannel{}
	b := &vppBackend{
		ch: ch,
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == wanIface {
				return 3, nil
			}
			return 0, errors.New("unknown interface")
		},
		resolveInterfaceAddrs: func(name string) ([]netip.Addr, error) {
			if name == wanIface {
				return []netip.Addr{wanIP}, nil
			}
			return nil, errors.New("unknown interface")
		},
	}

	if err := b.CatchAllSupported(); err != nil {
		t.Fatalf("vppBackend.CatchAllSupported() = %v, want nil", err)
	}
	if err := b.SetPolicyInterface(wanIface); err != nil {
		t.Fatalf("SetPolicyInterface(%q): %v", wanIface, err)
	}

	_, any4, _ := net.ParseCIDR("0.0.0.0/0")
	_, any6, _ := net.ParseCIDR("::/0")

	// Install unmatched discard for IPv4 and IPv6 in IN and OUT.
	for _, netSel := range []*net.IPNet{any4, any6} {
		for _, dir := range []SADir{SADirIn, SADirOut} {
			p := SPParams{
				Src: netSel, Dst: netSel, Dir: dir,
				Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			}
			if err := b.InstallPolicy(p); err != nil {
				t.Fatalf("InstallPolicy(discard %s dir=%v): %v", netSel, dir, err)
			}
		}
	}

	policies, err := b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies after discard install: %v", err)
	}
	catchAllCount := 0
	for i := range policies {
		if policies[i].Role != PolicyRoleCatchAll {
			continue
		}
		catchAllCount++
		if policies[i].Action != SPActionDiscard {
			t.Errorf("discard phase action = %v, want SPActionDiscard", policies[i].Action)
		}
		if policies[i].Priority != PriorityUnmatched {
			t.Errorf("discard phase priority = %d, want %d", policies[i].Priority, int(PriorityUnmatched))
		}
		if policies[i].SPDName() != wanIface {
			t.Errorf("discard phase SPD = %q, want %q", policies[i].SPDName(), wanIface)
		}
	}
	if catchAllCount != 4 {
		t.Fatalf("catch-all count after discard install = %d, want 4 (v4/v6 IN/OUT)", catchAllCount)
	}

	// Upsert unmatched bypass over the installed discards.
	for _, netSel := range []*net.IPNet{any4, any6} {
		for _, dir := range []SADir{SADirIn, SADirOut} {
			p := SPParams{
				Src: netSel, Dst: netSel, Dir: dir,
				Action: SPActionBypass, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			}
			if err := b.InstallPolicy(p); err != nil {
				t.Fatalf("InstallPolicy(bypass %s dir=%v): %v", netSel, dir, err)
			}
		}
	}

	for i := range ch.spdEntries {
		e := &ch.spdEntries[i]
		if e.Priority == math.MinInt32 && e.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
			t.Fatalf("stored VPP catch-all entry after bypass upsert has policy %v, want BYPASS", e.Policy)
		}
	}

	policies, err = b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies after bypass upsert: %v", err)
	}
	catchAllCount = 0
	for i := range policies {
		if policies[i].Role != PolicyRoleCatchAll {
			continue
		}
		catchAllCount++
		if policies[i].Action != SPActionBypass {
			t.Errorf("bypass phase action = %v, want SPActionBypass", policies[i].Action)
		}
		if policies[i].Priority != PriorityUnmatched {
			t.Errorf("bypass phase priority = %d, want %d", policies[i].Priority, int(PriorityUnmatched))
		}
	}
	if catchAllCount != 4 {
		t.Fatalf("catch-all count after bypass upsert = %d, want 4", catchAllCount)
	}

	// Selector-based removal: pass SPActionDiscard and priority 0 to remove the
	// installed SPActionBypass catch-all at PriorityUnmatched.
	for _, netSel := range []*net.IPNet{any4, any6} {
		for _, dir := range []SADir{SADirIn, SADirOut} {
			rm := SPParams{
				Src: netSel, Dst: netSel, Dir: dir,
				Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: 0,
			}
			if err := b.RemovePolicyParams(rm); err != nil {
				t.Fatalf("RemovePolicyParams(selector match %s dir=%v): %v", netSel, dir, err)
			}
		}
	}

	policies, err = b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies after removal: %v", err)
	}
	for i := range policies {
		if policies[i].Role == PolicyRoleCatchAll {
			t.Fatalf("unexpected catch-all remaining after removal: %+v", policies[i])
		}
	}

	// Non-zero kernel IfIndex continues to be refused on VPP.
	err = b.InstallPolicy(SPParams{
		Src: any6, Dst: any6, Dir: SADirIn, UpperProto: 89, IfIndex: 5,
		Action: SPActionDiscard, Role: PolicyRoleOSPFCatchAll, Priority: PriorityUnmatched,
	})
	if !errors.Is(err, ErrNotSupported) {
		t.Fatalf("InstallPolicy with non-zero IfIndex = %v, want ErrNotSupported", err)
	}
}

// RFC requirement: RFC4301-4.4.1-3 negative -- VPP backend refuses an invalid/non-template-free final SPD entry disposition before writing to VPP.
func TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition(t *testing.T) {
	const wanIface = "wan0"
	wanIP := netip.MustParseAddr("192.0.2.1")
	ch := &readbackTestChannel{}
	b := &vppBackend{
		ch: ch,
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == wanIface {
				return 3, nil
			}
			return 0, errors.New("unknown interface")
		},
		resolveInterfaceAddrs: func(name string) ([]netip.Addr, error) {
			if name == wanIface {
				return []netip.Addr{wanIP}, nil
			}
			return nil, errors.New("unknown interface")
		},
	}

	if err := b.SetPolicyInterface(wanIface); err != nil {
		t.Fatalf("SetPolicyInterface(%q): %v", wanIface, err)
	}

	// Install a live SA so a non-template-free SPActionProtect catch-all would
	// otherwise succeed in spdEntry if the final-entry guard were missing.
	sa := testSAParams()
	if err := b.InstallSA(sa); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	ch.sent = nil

	_, any4, _ := net.ParseCIDR("0.0.0.0/0")
	cases := []struct {
		name   string
		params SPParams
	}{
		{
			name: "non-template-free protect on catch-all",
			params: SPParams{
				Src: any4, Dst: any4, Dir: SADirOut, Proto: ProtoESP, Mode: ModeTunnel,
				TunnelSrc: sa.Src, TunnelDst: sa.Dst, SAID: sa.SPI,
				Action: SPActionProtect, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			},
		},
		{
			name: "resolve action on catch-all",
			params: SPParams{
				Src: any4, Dst: any4, Dir: SADirIn,
				Action: SPActionResolve, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			},
		},
		{
			name: "unknown action on catch-all",
			params: SPParams{
				Src: any4, Dst: any4, Dir: SADirIn,
				Action: SPAction(99), Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			},
		},
		{
			name: "forward direction on VPP catch-all",
			params: SPParams{
				Src: any4, Dst: any4, Dir: SADirFwd,
				Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := b.InstallPolicy(tc.params)
			if !errors.Is(err, ErrNotSupported) {
				t.Fatalf("InstallPolicy(%s) = %v, want ErrNotSupported", tc.name, err)
			}
			if len(ch.sent) != 0 {
				t.Fatalf("InstallPolicy(%s) sent %d VPP messages before refusing, want 0", tc.name, len(ch.sent))
			}
		})
	}
}
