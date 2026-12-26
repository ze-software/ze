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
}

func (c *policyBindChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.sent = append(c.sent, msg)
	if add, ok := msg.(*ipsec.IpsecSpdAddDel); ok && add.IsAdd {
		c.spds = append(c.spds, add.SpdID)
	}
	if c.retvalFor != nil {
		if rv := c.retvalFor(msg); rv != 0 {
			return capturedRequest{retval: rv}
		}
	}
	return capturedRequest{retval: c.refuse[msg.GetMessageName()]}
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
		if !ok || !spdAdd.IsAdd || spdAdd.SpdID != 1 {
			t.Fatalf("msg[0] = %#v, want IpsecSpdAddDel{IsAdd:true, SpdID:1}", ch.sent[0])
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
		if !ok || !bind.IsAdd || bind.SpdID != 1 || bind.SwIfIndex != 3 {
			t.Fatalf("msg[5] = %#v, want IpsecInterfaceAddDelSpd{IsAdd:true, SpdID:1, SwIfIndex:3}", ch.sent[5])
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
				if m.IsAdd && m.SwIfIndex == 7 && m.SpdID == 1 {
					bindPos = i
				}
				if !m.IsAdd && m.SwIfIndex == 3 && m.SpdID == 1 {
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
