// VALIDATES: VPP backend WAN SPD binding via SetPolicyInterface (spec-ipsec-vpp-policy-interface AC-1, AC-3, AC-6, AC-7):
//   - binding Ze's one VPP SPD to the sw_if_index resolved from `vpn ipsec interface`
//   - installing IKE UDP 500/4500 BYPASS entries before binding the interface, even with no PROTECT entry
//   - rebinding from <a> to <b> (binds <b> before unbinding <a>, moves WAN IKE bypass entries)
//   - refusing a pre-bound interface (VNET_API_ERROR_SYSCALL_ERROR_2) while keeping <a> intact
//   - refusing absent interfaces, wrong iface backend (kernel), numeric names, and sw_if_index 0
//   - accepting the max valid uint32 sw_if_index boundary and refreshing WAN IKE bypass on address move
// PREVENTS: silent misbinding to sw_if_index 0, parsing interface names as integers, dropping peer IKE
// on a bound WAN SPD with no PROTECT entry, or tearing down <a> when rebind to <b> is refused.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
)

// policyBindChannel wraps capturingChannel so tests can inject an exact VPP
// api.VPPApiError retval (such as SYSCALL_ERROR_2 = -12) per request.
type policyBindChannel struct {
	capturingChannel
	retvalFor func(api.Message) int32
	bindings  bindingAnswers
}

func (c *policyBindChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if answer, asked := c.bindings.dump(msg); asked {
		return answer
	}
	return c.capturingChannel.SendMultiRequest(msg)
}

func (c *policyBindChannel) SendRequest(msg api.Message) api.RequestCtx {
	if answer, asked := c.bindings.feature(msg); asked {
		return answer
	}
	c.sent = append(c.sent, msg)
	retval := c.refuse[msg.GetMessageName()]
	if c.retvalFor != nil {
		if rv := c.retvalFor(msg); rv != 0 {
			retval = rv
		}
	}
	if retval == 0 {
		c.applyRequest(msg)
		c.bindings.apply(msg)
	}
	return capturedRequest{retval: retval}
}

func newPolicyBindBackend(
	resolveIdx func(string) (uint32, error),
	resolveAddrs func(string) ([]netip.Addr, error),
) (*vppBackend, *policyBindChannel) {
	ch := &policyBindChannel{}
	b := &vppBackend{
		ch:                    ch,
		resolveVPPIndex:       resolveIdx,
		resolveInterfaceAddrs: resolveAddrs,
	}
	return b, ch
}

func TestVPPSPDBindsToTheIPsecWANInterface(t *testing.T) {
	t.Run("bind installs IKE UDP 500 and 4500 bypass before binding SPD", func(t *testing.T) {
		wanIP := netip.MustParseAddr("192.0.2.1")
		b, ch := newPolicyBindBackend(
			func(name string) (uint32, error) {
				if name == "wan0" {
					return 3, nil
				}
				return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
			func(name string) ([]netip.Addr, error) {
				if name == "wan0" {
					return []netip.Addr{wanIP}, nil
				}
				return nil, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
		)
		if !b.RequiresPolicyInterface() {
			t.Fatal("vppBackend.RequiresPolicyInterface() = false, want true")
		}

		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface(wan0): %v", err)
		}

		// Expect: 1 SPD add + 4 IKE bypass adds (UDP 500/4500 in/out) + 1 interface bind = 6 messages.
		if len(ch.sent) != 6 {
			t.Fatalf("sent %d messages, want 6 (spd add, 4 IKE bypass adds, interface bind)", len(ch.sent))
		}
		spdAdd, ok := ch.sent[0].(*ipsec.IpsecSpdAddDel)
		if !ok || !spdAdd.IsAdd || spdAdd.SpdID != VPPSPDID {
			t.Fatalf("msg[0] = %#v, want IpsecSpdAddDel{IsAdd:true, SpdID:%d}", ch.sent[0], VPPSPDID)
		}
		var sawPorts [4]bool
		for i := 1; i <= 4; i++ {
			entryReq, ok := ch.sent[i].(*ipsec.IpsecSpdEntryAddDelV2)
			if !ok || !entryReq.IsAdd {
				t.Fatalf("msg[%d] = %#v, want IKE bypass entry add before bind", i, ch.sent[i])
			}
			e := entryReq.Entry
			if e.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
				t.Errorf("msg[%d] policy = %v, want BYPASS", i, e.Policy)
			}
			if e.Priority != vppIKEBypassPriority {
				t.Errorf("msg[%d] priority = %d, want %d", i, e.Priority, vppIKEBypassPriority)
			}
			if e.LocalPortStart == 500 && e.IsOutbound {
				sawPorts[0] = true
			}
			if e.LocalPortStart == 500 && !e.IsOutbound {
				sawPorts[1] = true
			}
			if e.LocalPortStart == 4500 && e.IsOutbound {
				sawPorts[2] = true
			}
			if e.LocalPortStart == 4500 && !e.IsOutbound {
				sawPorts[3] = true
			}
		}
		for i, saw := range sawPorts {
			if !saw {
				t.Errorf("missing IKE bypass entry slot %d", i)
			}
		}
		bind, ok := ch.sent[5].(*ipsec.IpsecInterfaceAddDelSpd)
		if !ok || !bind.IsAdd || bind.SpdID != VPPSPDID || bind.SwIfIndex != 3 {
			t.Fatalf("msg[5] = %#v, want IpsecInterfaceAddDelSpd{IsAdd:true, SpdID:%d, SwIfIndex:3}", ch.sent[5], VPPSPDID)
		}
		if b.policySwIfIndex != 3 || !b.spdBound[3] {
			t.Fatalf("backend state policySwIfIndex=%d spdBound=%v, want 3 bound", b.policySwIfIndex, b.spdBound)
		}

		// Close removes bind, IKE bypass entries, and SPD cleanly.
		ch.sent = nil
		if err := b.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if b.policySwIfIndex != 0 || len(b.spdBound) != 0 || len(b.ikeBypass) != 0 || b.spdID != 0 {
			t.Fatalf("Close left state: policySwIfIndex=%d spdBound=%v ikeBypass=%d spdID=%d",
				b.policySwIfIndex, b.spdBound, len(b.ikeBypass), b.spdID)
		}
	})

	t.Run("rebind moves SPD from a to b and moves WAN IKE bypass entries", func(t *testing.T) {
		addrA := netip.MustParseAddr("192.0.2.1")
		addrB := netip.MustParseAddr("198.51.100.1")
		indices := map[string]uint32{"wan-a": 3, "wan-b": 7}
		addrs := map[string][]netip.Addr{"wan-a": {addrA}, "wan-b": {addrB}}
		b, ch := newPolicyBindBackend(
			func(name string) (uint32, error) {
				idx, ok := indices[name]
				if !ok {
					return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
				}
				return idx, nil
			},
			func(name string) ([]netip.Addr, error) {
				return addrs[name], nil
			},
		)

		if err := b.SetPolicyInterface("wan-a"); err != nil {
			t.Fatalf("initial bind wan-a: %v", err)
		}
		ch.sent = nil

		if err := b.SetPolicyInterface("wan-b"); err != nil {
			t.Fatalf("rebind wan-a -> wan-b: %v", err)
		}

		// Expect: 4 IKE bypass adds for addrB, bind sw_if_index 7, unbind sw_if_index 3, 4 IKE bypass deletes for addrA.
		bindPos, unbindPos := -1, -1
		bypassAdds, bypassDels := 0, 0
		for i, msg := range ch.sent {
			switch m := msg.(type) {
			case *ipsec.IpsecInterfaceAddDelSpd:
				if m.IsAdd && m.SwIfIndex == 7 && m.SpdID == VPPSPDID {
					bindPos = i
				}
				if !m.IsAdd && m.SwIfIndex == 3 && m.SpdID == VPPSPDID {
					unbindPos = i
				}
			case *ipsec.IpsecSpdEntryAddDelV2:
				if m.Entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
					if m.IsAdd {
						bypassAdds++
					} else {
						bypassDels++
					}
				}
			}
		}
		if bindPos < 0 {
			t.Fatalf("missing bind for wan-b (sw_if_index 7) in %v", ch.sent)
		}
		if unbindPos < 0 {
			t.Fatalf("missing unbind for wan-a (sw_if_index 3) in %v", ch.sent)
		}
		if bindPos >= unbindPos {
			t.Errorf("bindPos=%d >= unbindPos=%d: want wan-b bound before wan-a unbound", bindPos, unbindPos)
		}
		if bypassAdds != 4 || bypassDels != 4 {
			t.Errorf("IKE bypass adds=%d dels=%d, want 4 and 4", bypassAdds, bypassDels)
		}
		if b.policySwIfIndex != 7 || !b.spdBound[7] || b.spdBound[3] {
			t.Errorf("after rebind: policySwIfIndex=%d spdBound=%v, want only 7 bound", b.policySwIfIndex, b.spdBound)
		}
		if len(b.ikeBypass[addrB]) != 4 || len(b.ikeBypass[addrA]) != 0 {
			t.Errorf("after rebind: ikeBypass[B]=%d ikeBypass[A]=%d, want 4 and 0", len(b.ikeBypass[addrB]), len(b.ikeBypass[addrA]))
		}
	})

	t.Run("pre-bound interface refusal names interface and preserves previous binding", func(t *testing.T) {
		addrA := netip.MustParseAddr("192.0.2.1")
		addrBusy := netip.MustParseAddr("203.0.113.1")
		indices := map[string]uint32{"wan-a": 3, "wan-busy": 9}
		addrs := map[string][]netip.Addr{"wan-a": {addrA}, "wan-busy": {addrBusy}}
		b, ch := newPolicyBindBackend(
			func(name string) (uint32, error) { return indices[name], nil },
			func(name string) ([]netip.Addr, error) { return addrs[name], nil },
		)

		if err := b.SetPolicyInterface("wan-a"); err != nil {
			t.Fatalf("initial bind wan-a: %v", err)
		}
		ch.sent = nil
		ch.retvalFor = func(msg api.Message) int32 {
			if bind, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd); ok && bind.IsAdd && bind.SwIfIndex == 9 {
				return int32(api.SYSCALL_ERROR_2)
			}
			return 0
		}

		err := b.SetPolicyInterface("wan-busy")
		if err == nil {
			t.Fatal("SetPolicyInterface(wan-busy) = nil, want conflict error")
		}
		if !errors.Is(err, ErrPolicyInterfaceSPDConflict) {
			t.Errorf("error = %v, want ErrPolicyInterfaceSPDConflict", err)
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error %T is not *opererr.Error: %v", err, err)
		}
		if !strings.Contains(opErr.Error(), "wan-busy") {
			t.Errorf("error %q does not name wan-busy", opErr.Error())
		}
		if !strings.Contains(opErr.Error(), "already holds another VPP SPD") {
			t.Errorf("error %q does not state pre-bound SPD cause", opErr.Error())
		}
		if !strings.Contains(opErr.Fix(), "vppctl show ipsec spd") {
			t.Errorf("fix = %q, want vppctl show ipsec spd", opErr.Fix())
		}
		// wan-a stays bound and wan-busy's temporary bypass entries were rolled back.
		if b.policySwIfIndex != 3 || !b.spdBound[3] || b.spdBound[9] {
			t.Errorf("after failed rebind: policySwIfIndex=%d spdBound=%v, want only 3 bound", b.policySwIfIndex, b.spdBound)
		}
		if len(b.ikeBypass[addrBusy]) != 0 {
			t.Errorf("failed rebind left %d IKE bypass entries for wan-busy", len(b.ikeBypass[addrBusy]))
		}
		if len(b.ikeBypass[addrA]) != 4 {
			t.Errorf("failed rebind lost wan-a IKE bypass entries: got %d, want 4", len(b.ikeBypass[addrA]))
		}
	})

	t.Run("unresolvable wrong-backend numeric-name and sw_if_index boundaries", func(t *testing.T) {
		t.Run("absent interface names interface SPD and show interface", func(t *testing.T) {
			b, ch := newPolicyBindBackend(
				func(name string) (uint32, error) {
					return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
				},
				func(string) ([]netip.Addr, error) { return nil, nil },
			)
			err := b.SetPolicyInterface("wan-missing")
			if !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
				t.Fatalf("error = %v, want ErrPolicyInterfaceUnresolvable", err)
			}
			if !errors.Is(err, iface.ErrInterfaceNotFound) {
				t.Errorf("error = %v, want underlying iface.ErrInterfaceNotFound", err)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("error %T is not *opererr.Error", err)
			}
			msg := opErr.Error()
			for _, want := range []string{"wan-missing", "VPP SPD", "show interface"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
			if len(ch.sent) != 0 {
				t.Errorf("sent %d VPP messages on unresolvable interface, want 0", len(ch.sent))
			}
		})

		t.Run("mismatched kernel iface backend names active backend", func(t *testing.T) {
			b, ch := newPolicyBindBackend(
				func(name string) (uint32, error) {
					return 0, fmt.Errorf(`interface %q needs the vpp iface backend: iface: active backend "kernel" does not match required backend "vpp" (backend mismatch)`, name)
				},
				func(string) ([]netip.Addr, error) { return nil, nil },
			)
			err := b.SetPolicyInterface("eth0")
			if !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
				t.Fatalf("error = %v, want ErrPolicyInterfaceUnresolvable", err)
			}
			msg := err.Error()
			for _, want := range []string{"eth0", "kernel", "VPP SPD", "show interface"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
			if len(ch.sent) != 0 {
				t.Errorf("sent %d VPP messages on mismatched backend, want 0", len(ch.sent))
			}
		})

		t.Run("numeric leaf name is never parsed as sw_if_index", func(t *testing.T) {
			b, ch := newPolicyBindBackend(
				func(name string) (uint32, error) {
					return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
				},
				func(string) ([]netip.Addr, error) { return nil, nil },
			)
			if err := b.SetPolicyInterface("3"); !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
				t.Fatalf("SetPolicyInterface(\"3\") = %v, want ErrPolicyInterfaceUnresolvable", err)
			}
			if len(ch.sent) != 0 {
				t.Errorf("sent %d VPP messages for numeric interface name, want 0", len(ch.sent))
			}
		})

		t.Run("boundary sw_if_index 0 refused and MaxUint32 accepted", func(t *testing.T) {
			bZero, chZero := newPolicyBindBackend(
				func(string) (uint32, error) { return 0, nil },
				func(string) ([]netip.Addr, error) { return nil, nil },
			)
			if err := bZero.SetPolicyInterface("local0"); !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
				t.Fatalf("sw_if_index 0 error = %v, want ErrPolicyInterfaceUnresolvable", err)
			}
			if len(chZero.sent) != 0 {
				t.Errorf("sent %d messages for sw_if_index 0, want 0", len(chZero.sent))
			}

			bMax, chMax := newPolicyBindBackend(
				func(string) (uint32, error) { return math.MaxUint32, nil },
				func(string) ([]netip.Addr, error) { return nil, nil },
			)
			if err := bMax.SetPolicyInterface("wan-max"); err != nil {
				t.Fatalf("sw_if_index MaxUint32 error = %v, want nil", err)
			}
			bind, ok := chMax.sent[len(chMax.sent)-1].(*ipsec.IpsecInterfaceAddDelSpd)
			if !ok || bind.SwIfIndex != interface_types.InterfaceIndex(math.MaxUint32) {
				t.Fatalf("last msg = %#v, want bind to SwIfIndex=%d", chMax.sent[len(chMax.sent)-1], uint32(math.MaxUint32))
			}
		})
	})

	t.Run("address refresh on same WAN updates IKE bypass without rebinding", func(t *testing.T) {
		curAddr := netip.MustParseAddr("192.0.2.1")
		b, ch := newPolicyBindBackend(
			func(string) (uint32, error) { return 4, nil },
			func(string) ([]netip.Addr, error) { return []netip.Addr{curAddr}, nil },
		)
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("initial bind: %v", err)
		}
		ch.sent = nil

		// Repeat call with unchanged address sends nothing.
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("repeat bind: %v", err)
		}
		if len(ch.sent) != 0 {
			t.Fatalf("unchanged refresh sent %d messages, want 0", len(ch.sent))
		}

		// Address moves on the same WAN interface: bypass entries rotate, no bind/unbind.
		nextAddr := netip.MustParseAddr("198.51.100.9")
		curAddr = nextAddr
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("refresh after address move: %v", err)
		}
		if len(ch.sent) != 8 {
			t.Fatalf("address move sent %d messages, want 8 (4 adds + 4 deletes)", len(ch.sent))
		}
		for i, msg := range ch.sent {
			if _, isBind := msg.(*ipsec.IpsecInterfaceAddDelSpd); isBind {
				t.Errorf("msg[%d] unexpectedly rebound SPD on address-only move", i)
			}
		}
		if len(b.ikeBypass[nextAddr]) != 4 || len(b.ikeBypass[netip.MustParseAddr("192.0.2.1")]) != 0 {
			t.Errorf("ikeBypass after move = %v, want only %s", b.ikeBypass, nextAddr)
		}
	})
}

// VALIDATES: spec-ipsec-vpp-policy-interface AC-1, AC-3, AC-6:
//   - operator BYPASS and DISCARD entries (IfIndex: 0) land in the bound WAN SPD at
//     their negated priorities with WAN IKE UDP 500/4500 bypass already in place even
//     before any PROTECT entry exists, and PolicyDeleteCommand + RemovePolicyParams
//     agree on IfIndex: 0
//   - a late WAN interface whose initial SetPolicyInterface failed resolves and binds
//     lazily on the next InstallPolicy once the interface appears
//   - constrained non-TCP/UDP/SCTP operator selectors (ICMP type/code, UDP-Lite ports,
//     MH type) fail with *opererr.Error wrapping ErrSAOptionRefused (not ErrNotSupported)
//   - Child SA outbound and inbound PROTECT entries (IfIndex: 0) land in the bound WAN SPD
//
// PREVENTS: operator SPD entries silently dropped on VPP, ICMP/UDP-Lite/MH selectors
// installed wider than written, or kernel interface indexes accepted on VPP.
func TestVPPOperatorEntryLandsInTheWANSPD(t *testing.T) {
	_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
	_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")
	_, dropNet, _ := net.ParseCIDR("203.0.113.0/24")

	t.Run("operator BYPASS and DISCARD land in bound WAN SPD before any PROTECT entry", func(t *testing.T) {
		wanIP := netip.MustParseAddr("192.0.2.1")
		b, ch := newPolicyBindBackend(
			func(name string) (uint32, error) {
				if name == "wan0" {
					return 3, nil
				}
				return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
			func(name string) ([]netip.Addr, error) {
				if name == "wan0" {
					return []netip.Addr{wanIP}, nil
				}
				return nil, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
		)

		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface(wan0): %v", err)
		}
		if len(b.ikeBypass[wanIP]) != 4 {
			t.Fatalf("WAN IKE bypass entries = %d, want 4 before any operator or PROTECT entry", len(b.ikeBypass[wanIP]))
		}
		ch.sent = nil

		bypass := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 100, UpperProto: 17,
			SrcPort: AnyPortMatch(), DstPort: ExactPortMatch(53),
		}
		discard := SPParams{
			Src: dropNet, Dst: localNet, Dir: SADirIn, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 200,
		}
		if err := b.InstallPolicy(bypass); err != nil {
			t.Fatalf("InstallPolicy(bypass): %v", err)
		}
		if err := b.InstallPolicy(discard); err != nil {
			t.Fatalf("InstallPolicy(discard): %v", err)
		}

		if len(ch.sent) != 2 {
			t.Fatalf("sent %d messages for two operator entries, want 2", len(ch.sent))
		}
		reqBypass, ok := ch.sent[0].(*ipsec.IpsecSpdEntryAddDelV2)
		if !ok || !reqBypass.IsAdd || reqBypass.Entry.SpdID != b.spdID ||
			reqBypass.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS ||
			reqBypass.Entry.Priority != -100 || !reqBypass.Entry.IsOutbound {
			t.Fatalf("bypass msg = %#v, want add BYPASS in SPD %d priority -100 outbound", ch.sent[0], b.spdID)
		}
		reqDiscard, ok := ch.sent[1].(*ipsec.IpsecSpdEntryAddDelV2)
		if !ok || !reqDiscard.IsAdd || reqDiscard.Entry.SpdID != b.spdID ||
			reqDiscard.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_DISCARD ||
			reqDiscard.Entry.Priority != -200 || reqDiscard.Entry.IsOutbound {
			t.Fatalf("discard msg = %#v, want add DISCARD in SPD %d priority -200 inbound", ch.sent[1], b.spdID)
		}

		// PolicyDeleteCommand and RemovePolicyParams agree on IfIndex == 0.
		cmd, err := b.PolicyDeleteCommand(discard)
		if err != nil {
			t.Fatalf("PolicyDeleteCommand(discard): %v", err)
		}
		if !strings.Contains(cmd, "action discard") || !strings.Contains(cmd, "priority -200") {
			t.Errorf("PolicyDeleteCommand(discard) = %q, want action discard priority -200", cmd)
		}
		ch.sent = nil
		if err := b.RemovePolicyParams(discard); err != nil {
			t.Fatalf("RemovePolicyParams(discard): %v", err)
		}
		if len(ch.sent) != 1 {
			t.Fatalf("RemovePolicyParams sent %d messages, want 1", len(ch.sent))
		}
		if del, ok := ch.sent[0].(*ipsec.IpsecSpdEntryAddDelV2); !ok || del.IsAdd || del.Entry != reqDiscard.Entry {
			t.Fatalf("delete msg = %#v, want exact delete of %+v", ch.sent[0], reqDiscard.Entry)
		}
		// WAN IKE bypass remains intact while SPD is bound.
		if len(b.ikeBypass[wanIP]) != 4 {
			t.Errorf("WAN IKE bypass after operator remove = %d, want 4", len(b.ikeBypass[wanIP]))
		}
	})

	t.Run("lazy WAN bind succeeds once late interface appears and refuses while absent", func(t *testing.T) {
		present := false
		wanIP := netip.MustParseAddr("192.0.2.5")
		b, ch := newPolicyBindBackend(
			func(name string) (uint32, error) {
				if name == "wan-late" && present {
					return 5, nil
				}
				return 0, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
			func(name string) ([]netip.Addr, error) {
				if name == "wan-late" && present {
					return []netip.Addr{wanIP}, nil
				}
				return nil, fmt.Errorf("interface %q: %w", name, iface.ErrInterfaceNotFound)
			},
		)

		if bindErr, finalsErr := b.BindPolicyInterface("wan-late", testFinals(t, SPActionDiscard), true); !errors.Is(bindErr, ErrPolicyInterfaceUnresolvable) || finalsErr != nil {
			t.Fatalf("initial BindPolicyInterface(wan-late) = %v and %v, want ErrPolicyInterfaceUnresolvable alone", bindErr, finalsErr)
		}

		entry := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 150,
		}
		err := b.InstallPolicy(entry)
		if !errors.Is(err, ErrPolicyInterfaceUnresolvable) || errors.Is(err, ErrNotSupported) {
			t.Fatalf("InstallPolicy while wan-late absent = %v, want ErrPolicyInterfaceUnresolvable and not ErrNotSupported", err)
		}
		if !strings.Contains(err.Error(), "wan-late") || !strings.Contains(err.Error(), "show interface") {
			t.Errorf("refusal %q must name wan-late and show interface", err.Error())
		}
		if len(ch.sent) != 0 {
			t.Fatalf("sent %d messages while wan-late absent, want 0", len(ch.sent))
		}

		// Interface appears: InstallPolicy binds lazily (SPD add + 4 WAN IKE bypasses + 4 final entries + bind + entry add).
		present = true
		if err := b.InstallPolicy(entry); err != nil {
			t.Fatalf("InstallPolicy after wan-late appeared: %v", err)
		}
		if b.policySwIfIndex != 5 || !b.spdBound[5] {
			t.Fatalf("policySwIfIndex=%d spdBound=%v, want 5 bound", b.policySwIfIndex, b.spdBound)
		}
		if len(b.ikeBypass[wanIP]) != 4 {
			t.Errorf("WAN IKE bypass entries after lazy bind = %d, want 4", len(b.ikeBypass[wanIP]))
		}
		if len(ch.sent) != 11 {
			t.Fatalf("lazy bind sent %d messages, want 11 (spd add, 4 WAN IKE bypasses, 4 final entries, bind, discard entry)", len(ch.sent))
		}
		bind, ok := ch.sent[9].(*ipsec.IpsecInterfaceAddDelSpd)
		if !ok || !bind.IsAdd || bind.SwIfIndex != 5 {
			t.Fatalf("msg[9] = %#v, want bind to SwIfIndex 5 after IKE bypasses and final entries", ch.sent[9])
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 1 || atBind[0] != 4 {
			t.Errorf("final entries at each bind %v, want [4]", atBind)
		}
	})

	t.Run("constrained ICMP UDP-Lite and MH operator selectors refuse with ErrSAOptionRefused", func(t *testing.T) {
		wanIP := netip.MustParseAddr("192.0.2.1")
		b, ch := newPolicyBindBackend(
			func(string) (uint32, error) { return 3, nil },
			func(string) ([]netip.Addr, error) { return []netip.Addr{wanIP}, nil },
		)
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface: %v", err)
		}
		ch.sent = nil

		cases := []struct {
			name    string
			proto   uint8
			srcPort PortMatch
			dstPort PortMatch
			wantFix string
		}{
			{"ICMP type", UpperProtoICMP, ExactPortMatch(8), AnyPortMatch(), "icmp-type any"},
			{"ICMPv6 code", UpperProtoICMPv6, ExactPortMatch(1), ExactPortMatch(0), "icmp-type any"},
			{"UDP-Lite port", 136, ExactPortMatch(5000), AnyPortMatch(), "local port any"},
			{"MH type", 135, ExactPortMatch(5), AnyPortMatch(), "local port any"},
		}
		for _, tc := range cases {
			p := SPParams{
				Src: localNet, Dst: remoteNet, Dir: SADirIn, Action: SPActionDiscard,
				Role: PolicyRoleOperator, Priority: 100, UpperProto: tc.proto,
				SrcPort: tc.srcPort, DstPort: tc.dstPort,
			}
			err := b.InstallPolicy(p)
			if !errors.Is(err, ErrSAOptionRefused) || errors.Is(err, ErrNotSupported) {
				t.Errorf("%s: err = %v, want ErrSAOptionRefused and not ErrNotSupported", tc.name, err)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Errorf("%s: err %T is not *opererr.Error", tc.name, err)
			} else if !strings.Contains(opErr.Fix(), tc.wantFix) {
				t.Errorf("%s: fix = %q, want substring %q", tc.name, opErr.Fix(), tc.wantFix)
			}
		}
		if len(ch.sent) != 0 {
			t.Errorf("constrained selector refusals sent %d VPP messages, want 0", len(ch.sent))
		}
	})

	t.Run("Child SA outbound and inbound PROTECT entries with IfIndex 0 land in bound WAN SPD", func(t *testing.T) {
		wanIP := netip.MustParseAddr("192.0.2.1")
		b, ch := newPolicyBindBackend(
			func(string) (uint32, error) { return 3, nil },
			func(string) ([]netip.Addr, error) { return []netip.Addr{wanIP}, nil },
		)
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface: %v", err)
		}

		outSA := testSAParams()
		inSA := testSAParams()
		inSA.Dir = SADirIn
		inSA.SPI = 0x55667788
		inSA.Src, inSA.Dst = inSA.Dst, inSA.Src
		if err := b.InstallSA(outSA); err != nil {
			t.Fatalf("InstallSA(out): %v", err)
		}
		if err := b.InstallSA(inSA); err != nil {
			t.Fatalf("InstallSA(in): %v", err)
		}
		ch.sent = nil

		outPol := testSPParams()
		inPol := testSPParams()
		inPol.Dir = SADirIn
		inPol.SAID = inSA.SPI
		inPol.Src, inPol.Dst = inPol.Dst, inPol.Src
		inPol.TunnelSrc, inPol.TunnelDst = inPol.TunnelDst, inPol.TunnelSrc
		if err := b.InstallPolicy(outPol); err != nil {
			t.Fatalf("InstallPolicy(out): %v", err)
		}
		if err := b.InstallPolicy(inPol); err != nil {
			t.Fatalf("InstallPolicy(in): %v", err)
		}

		// WAN IKE bypass for 192.0.2.1 was already installed at SetPolicyInterface;
		// outbound PROTECT emits its outbound ESP encap bypass before the PROTECT
		// entry, and inbound PROTECT emits only its PROTECT entry (never an inbound
		// ESP bypass).
		if len(ch.sent) != 3 {
			t.Fatalf("sent %d messages for out+in PROTECT entries, want 3 (out encap bypass, out PROTECT, in PROTECT)", len(ch.sent))
		}
		encapReq, ok := ch.sent[0].(*ipsec.IpsecSpdEntryAddDelV2)
		if !ok || !encapReq.IsAdd || encapReq.Entry.SpdID != b.spdID ||
			encapReq.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS ||
			!encapReq.Entry.IsOutbound || encapReq.Entry.Protocol != ProtoESP {
			t.Fatalf("msg[0] = %#v, want outbound ESP BYPASS SpdID=%d", ch.sent[0], b.spdID)
		}
		for i, wantOut := range []bool{true, false} {
			req, ok := ch.sent[i+1].(*ipsec.IpsecSpdEntryAddDelV2)
			if !ok || !req.IsAdd || req.Entry.SpdID != b.spdID ||
				req.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT ||
				req.Entry.IsOutbound != wantOut {
				t.Fatalf("msg[%d] = %#v, want PROTECT SpdID=%d IsOutbound=%v", i+1, ch.sent[i+1], b.spdID, wantOut)
			}
		}
	})
}

// VALIDATES: spec-ipsec-spd-final-discard-vpp-ospf AC-1 -- vppPriority maps
// PriorityUnmatched (1<<32 - 1) to math.MinInt32 (-2147483648), ranking strictly
// below the highest operator order (2147483647 -> -2147483647), and
// policyInfoFromVPP reads math.MinInt32 back as PriorityUnmatched.
// PREVENTS: PriorityUnmatched clamping to -math.MaxInt32 and tying with operator
// `order 2147483647` where VPP patch 0109 breaks ties in favor of DISCARD.
func TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder(t *testing.T) {
	maxOperatorVPP := vppPriority(math.MaxInt32)
	if maxOperatorVPP != -math.MaxInt32 {
		t.Fatalf("vppPriority(math.MaxInt32) = %d, want %d", maxOperatorVPP, -math.MaxInt32)
	}
	catchAllVPP := vppPriority(PriorityUnmatched)
	if catchAllVPP != math.MinInt32 {
		t.Fatalf("vppPriority(PriorityUnmatched) = %d, want %d (math.MinInt32)", catchAllVPP, math.MinInt32)
	}
	if catchAllVPP >= maxOperatorVPP {
		t.Fatalf("catch-all VPP priority %d must be strictly less than max operator order %d", catchAllVPP, maxOperatorVPP)
	}

	_, anyNet, _ := net.ParseCIDR("0.0.0.0/0")
	ch := &readbackTestChannel{}
	b := &vppBackend{
		ch:                    ch,
		resolveVPPIndex:       func(string) (uint32, error) { return 3, nil },
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil },
	}
	if err := b.SetPolicyInterface("wan0"); err != nil {
		t.Fatalf("SetPolicyInterface: %v", err)
	}
	if err := b.InstallPolicy(SPParams{
		Src: anyNet, Dst: anyNet, Dir: SADirIn, Action: SPActionDiscard,
		Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
	}); err != nil {
		t.Fatalf("InstallPolicy(catch-all): %v", err)
	}
	var storedCatchAll *ipsec_types.IpsecSpdEntryV2
	for i := range ch.spdEntries {
		if ch.spdEntries[i].Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
			storedCatchAll = &ch.spdEntries[i]
		}
	}
	if storedCatchAll == nil || storedCatchAll.Priority != math.MinInt32 {
		t.Fatalf("stored VPP catch-all entry = %+v, want Priority %d", storedCatchAll, math.MinInt32)
	}

	policies, err := b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	var gotCatchAll *PolicyInfo
	for i := range policies {
		if policies[i].Role == PolicyRoleCatchAll {
			gotCatchAll = &policies[i]
		}
	}
	if gotCatchAll == nil {
		t.Fatalf("ListPolicies missing PolicyRoleCatchAll row in %+v", policies)
	}
	if gotCatchAll.Priority != PriorityUnmatched {
		t.Errorf("readback Priority = %d, want %d (PriorityUnmatched)", gotCatchAll.Priority, int(PriorityUnmatched))
	}
	if gotCatchAll.Action != SPActionDiscard {
		t.Errorf("readback Action = %v, want SPActionDiscard", gotCatchAll.Action)
	}
}

// VALIDATES: Option 1C (spec-ipsec-refused-commit-restores-the-spd, required by
// spec-ipsec-vpp-final-entry-before-bind) -- VPP keeps PolicyRoleCatchAll final
// entries (-2147483648), overlapping PolicyRoleOperator wildcard entries, and
// overlapping wildcard PolicyRoleChildSA PROTECT entries separate by role/priority
// so installs, re-assertions, and absent-operator RemovePolicyParams probes never
// delete each other.
// PREVENTS: operator wildcard rules or wildcard Child SA PROTECT tunnels deleting
// PolicyRoleCatchAll, or re-asserting PolicyRoleCatchAll (e.g. timed retry) deleting
// active operator wildcards or wildcard peer PROTECT tunnels.
func TestVPPWildcardOperatorAndProtectCoexistWithFinal(t *testing.T) {
	_, any4, _ := net.ParseCIDR("0.0.0.0/0")
	wanIP := netip.MustParseAddr("192.0.2.1")

	countRole := func(policies []PolicyInfo, role PolicyRole, dir SADir) int {
		n := 0
		for i := range policies {
			if policies[i].Role == role && policies[i].Dir == dir {
				n++
			}
		}
		return n
	}

	t.Run("operator wildcard bypass and catch-all coexist across installs, toggles, and absent remove", func(t *testing.T) {
		ch := &readbackTestChannel{}
		b := &vppBackend{
			ch:                    ch,
			resolveVPPIndex:       func(string) (uint32, error) { return 3, nil },
			resolveInterfaceAddrs: func(string) ([]netip.Addr, error) { return []netip.Addr{wanIP}, nil },
		}
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface: %v", err)
		}

		catchDiscardIn := SPParams{
			Src: any4, Dst: any4, Dir: SADirIn, Action: SPActionDiscard,
			Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
		}
		opWildcardBypassIn := SPParams{
			Src: any4, Dst: any4, Dir: SADirIn, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 1000,
		}
		if err := b.InstallPolicy(catchDiscardIn); err != nil {
			t.Fatalf("InstallPolicy(catchDiscardIn): %v", err)
		}
		if err := b.InstallPolicy(opWildcardBypassIn); err != nil {
			t.Fatalf("InstallPolicy(opWildcardBypassIn): %v", err)
		}

		policies, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after catch-all + op: %v", err)
		}
		if got := countRole(policies, PolicyRoleCatchAll, SADirIn); got != 1 {
			t.Fatalf("catch-all IN count = %d, want 1; policies=%+v", got, policies)
		}
		if got := countRole(policies, PolicyRoleOperator, SADirIn); got != 1 {
			t.Fatalf("operator IN count = %d, want 1; policies=%+v", got, policies)
		}

		// Re-asserting catch-all (or toggling DISCARD -> BYPASS) preserves operator wildcard.
		catchBypassIn := catchDiscardIn
		catchBypassIn.Action = SPActionBypass
		if err := b.InstallPolicy(catchBypassIn); err != nil {
			t.Fatalf("InstallPolicy(catchBypassIn): %v", err)
		}
		policies, err = b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after catch-all toggle: %v", err)
		}
		if got := countRole(policies, PolicyRoleCatchAll, SADirIn); got != 1 {
			t.Fatalf("catch-all IN count after toggle = %d, want 1", got)
		}
		if got := countRole(policies, PolicyRoleOperator, SADirIn); got != 1 {
			t.Fatalf("operator IN count after catch-all toggle = %d, want 1", got)
		}

		// Removing operator wildcard removes only operator entry, then repeating
		// RemovePolicyParams returns ErrNotSupported without touching PolicyRoleCatchAll.
		if err := b.RemovePolicyParams(opWildcardBypassIn); err != nil {
			t.Fatalf("RemovePolicyParams(opWildcardBypassIn): %v", err)
		}
		if err := b.RemovePolicyParams(opWildcardBypassIn); !errors.Is(err, ErrNotSupported) {
			t.Fatalf("second RemovePolicyParams(opWildcardBypassIn) = %v, want ErrNotSupported", err)
		}
		policies, err = b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after operator remove: %v", err)
		}
		if got := countRole(policies, PolicyRoleCatchAll, SADirIn); got != 1 {
			t.Fatalf("catch-all IN count after operator remove = %d, want 1", got)
		}
		if got := countRole(policies, PolicyRoleOperator, SADirIn); got != 0 {
			t.Fatalf("operator IN count after remove = %d, want 0", got)
		}
	})

	t.Run("wildcard peer PROTECT and catch-all coexist through tunnel install, retry, and teardown", func(t *testing.T) {
		ch := &readbackTestChannel{}
		b := &vppBackend{
			ch:                    ch,
			resolveVPPIndex:       func(string) (uint32, error) { return 3, nil },
			resolveInterfaceAddrs: func(string) ([]netip.Addr, error) { return []netip.Addr{wanIP}, nil },
		}
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface: %v", err)
		}

		outSA := testSAParams()
		outSA.SPI = 0x10101010
		inSA := testSAParams()
		inSA.Dir = SADirIn
		inSA.SPI = 0x20202020
		inSA.Src, inSA.Dst = inSA.Dst, inSA.Src
		if err := b.InstallSA(outSA); err != nil {
			t.Fatalf("InstallSA(outSA): %v", err)
		}
		if err := b.InstallSA(inSA); err != nil {
			t.Fatalf("InstallSA(inSA): %v", err)
		}

		for _, dir := range []SADir{SADirIn, SADirOut} {
			if err := b.InstallPolicy(SPParams{
				Src: any4, Dst: any4, Dir: dir, Action: SPActionDiscard,
				Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			}); err != nil {
				t.Fatalf("InstallPolicy(catch-all dir=%v): %v", dir, err)
			}
		}

		protectOut := SPParams{
			Src: any4, Dst: any4, Dir: SADirOut, Proto: ProtoESP, Mode: ModeTunnel,
			Action: SPActionProtect, Owner: "peer-wildcard", Role: PolicyRoleChildSA,
			Priority: PriorityChildSA, TunnelSrc: net.ParseIP("192.0.2.1"),
			TunnelDst: net.ParseIP("198.51.100.1"), SAID: outSA.SPI,
		}
		protectIn := SPParams{
			Src: any4, Dst: any4, Dir: SADirIn, Proto: ProtoESP, Mode: ModeTunnel,
			Action: SPActionProtect, Owner: "peer-wildcard", Role: PolicyRoleChildSA,
			Priority: PriorityChildSA, TunnelSrc: net.ParseIP("198.51.100.1"),
			TunnelDst: net.ParseIP("192.0.2.1"), SAID: inSA.SPI,
		}
		if err := b.InstallPolicy(protectOut); err != nil {
			t.Fatalf("InstallPolicy(protectOut): %v", err)
		}
		if err := b.InstallPolicy(protectIn); err != nil {
			t.Fatalf("InstallPolicy(protectIn): %v", err)
		}

		policies, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies with wildcard PROTECT + catch-all: %v", err)
		}
		for _, dir := range []SADir{SADirIn, SADirOut} {
			if got := countRole(policies, PolicyRoleCatchAll, dir); got != 1 {
				t.Fatalf("catch-all dir=%v count = %d, want 1", dir, got)
			}
			if got := countRole(policies, PolicyRoleChildSA, dir); got != 1 {
				t.Fatalf("child SA dir=%v count = %d, want 1", dir, got)
			}
		}

		// Re-asserting catch-all (simulating retry) keeps wildcard peer PROTECT alive.
		for _, dir := range []SADir{SADirIn, SADirOut} {
			if err := b.InstallPolicy(SPParams{
				Src: any4, Dst: any4, Dir: dir, Action: SPActionDiscard,
				Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
			}); err != nil {
				t.Fatalf("re-assert InstallPolicy(catch-all dir=%v): %v", dir, err)
			}
		}
		policies, err = b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after catch-all retry: %v", err)
		}
		for _, dir := range []SADir{SADirIn, SADirOut} {
			if got := countRole(policies, PolicyRoleCatchAll, dir); got != 1 {
				t.Fatalf("catch-all dir=%v after retry = %d, want 1", dir, got)
			}
			if got := countRole(policies, PolicyRoleChildSA, dir); got != 1 {
				t.Fatalf("child SA dir=%v after retry = %d, want 1", dir, got)
			}
		}

		// Tearing down the wildcard peer leaves both catch-all entries intact.
		if err := b.RemovePolicyParams(protectOut); err != nil {
			t.Fatalf("RemovePolicyParams(protectOut): %v", err)
		}
		if err := b.RemoveSA(outSA.SPI, outSA.Dst, outSA.Proto); err != nil {
			t.Fatalf("RemoveSA(outSA): %v", err)
		}
		if err := b.RemoveSA(inSA.SPI, inSA.Dst, inSA.Proto); err != nil {
			t.Fatalf("RemoveSA(inSA): %v", err)
		}
		policies, err = b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies after wildcard peer teardown: %v", err)
		}
		for _, dir := range []SADir{SADirIn, SADirOut} {
			if got := countRole(policies, PolicyRoleCatchAll, dir); got != 1 {
				t.Fatalf("catch-all dir=%v after peer teardown = %d, want 1", dir, got)
			}
			if got := countRole(policies, PolicyRoleChildSA, dir); got != 0 {
				t.Fatalf("child SA dir=%v after peer teardown = %d, want 0", dir, got)
			}
		}
	})
}
