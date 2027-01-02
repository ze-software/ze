// VALIDATES: VPP holds the final SPD entries before the WAN interface is bound, on each
// path that binds, and as long as it is bound.
// PREVENTS: inbound packets that match no entry and pass in the clear, in the time
// between the bind and the final entry.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"math"
	"net"
	"net/netip"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

// testFinals is the final entry of each family and direction that VPP judges.
func testFinals(t *testing.T, action SPAction) []SPParams {
	t.Helper()
	var finals []SPParams
	for _, cidr := range []string{"0.0.0.0/0", "::/0"} {
		_, all, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range []SADir{SADirIn, SADirOut} {
			finals = append(finals, SPParams{Src: all, Dst: all, Dir: dir, Action: action,
				Role: PolicyRoleCatchAll, Priority: PriorityUnmatched})
		}
	}
	return finals
}

func isTestFinal(entry *ipsec_types.IpsecSpdEntryV2) bool { return entry.Priority == math.MinInt32 }

// heldFinals answers how many final entries VPP holds.
func heldFinals(ch *capturingChannel) int {
	held := 0
	for i := range ch.spdEntries {
		if isTestFinal(&ch.spdEntries[i]) {
			held++
		}
	}
	return held
}

// finalsAtEachBind replays what was sent and answers, for each bind and unbind, how many
// final entries the SPD held. least is the smallest count while an interface was bound.
func finalsAtEachBind(sent []api.Message) (atBind []int, least int) {
	held, bound := 0, map[uint32]bool{}
	least = math.MaxInt
	for _, msg := range sent {
		switch m := msg.(type) {
		case *ipsec.IpsecSpdEntryAddDelV2:
			if isTestFinal(&m.Entry) {
				if m.IsAdd {
					held++
				} else {
					held--
				}
			}
		case *ipsec.IpsecInterfaceAddDelSpd:
			if m.IsAdd {
				atBind = append(atBind, held)
				bound[uint32(m.SwIfIndex)] = true
			} else {
				delete(bound, uint32(m.SwIfIndex))
			}
		}
		if len(bound) > 0 {
			least = min(least, held)
		}
	}
	return atBind, least
}

func twoWANBackend() (*vppBackend, *capturingChannel) {
	b, ch := newCapturingBackend()
	b.ch = &bindingChannel{capturingChannel: ch}
	b.resolveVPPIndex = func(name string) (uint32, error) {
		switch name {
		case "wan0":
			return 3, nil
		case "wan1":
			return 4, nil
		}
		return 0, errors.New("no interface " + name)
	}
	b.resolveInterfaceAddrs = func(string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
	}
	return b, ch
}

// METHOD: bind, move to another interface, release the first, and install a first policy with
// no explicit bind. At each bind, and while bound, the SPD holds the four final entries.
func TestVPPFinalEntryPrecedesTheBind(t *testing.T) {
	t.Run("bind and move", func(t *testing.T) {
		b, ch := twoWANBackend()
		for _, name := range []string{"wan0", "wan1"} {
			if bindErr, finalsErr := b.BindPolicyInterface(name, testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
				t.Fatalf("bind %s: %v, %v", name, bindErr, finalsErr)
			}
		}
		if !b.spdBound[3] || !b.spdBound[4] {
			t.Errorf("bound interfaces %v, want both until the release", b.spdBound)
		}
		for _, msg := range ch.sent {
			if bind, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd); ok && !bind.IsAdd {
				t.Errorf("an unbind of interface %d before the release", bind.SwIfIndex)
			}
		}
		if err := b.ReleaseOldInterfaces(); err != nil {
			t.Fatal(err)
		}
		atBind, least := finalsAtEachBind(ch.sent)
		if len(atBind) != 2 || atBind[0] != 4 || atBind[1] != 4 || least != 4 {
			t.Errorf("final entries at each bind %v, fewest while bound %d, want [4 4] and 4", atBind, least)
		}
		if b.spdBound[3] || !b.spdBound[4] {
			t.Errorf("bound interfaces %v, want the second alone", b.spdBound)
		}
	})
	t.Run("first policy binds", func(t *testing.T) {
		b, ch := installedLazyPolicyBackend(t)
		if err := b.InstallPolicy(testSPParams()); err != nil {
			t.Fatal(err)
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 1 || atBind[0] != 4 {
			t.Errorf("final entries at each bind %v, want [4]", atBind)
		}
	})
	t.Run("first policy, and a known final entry is refused", func(t *testing.T) {
		b, ch := installedLazyPolicyBackend(t)
		ch.refuseIf = func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && m.IsAdd && isTestFinal(&m.Entry) && m.Entry.IsOutbound
		}
		if err := b.InstallPolicy(testSPParams()); err == nil {
			t.Error("the policy went in although VPP refused a final entry")
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 0 {
			t.Error("the interface was bound without each final entry")
		}
		if len(ch.spdEntries) != 0 || b.spdID != 0 {
			t.Errorf("VPP keeps %d entries, and the backend SPD %d", len(ch.spdEntries), b.spdID)
		}
	})
	t.Run("no final entry known", func(t *testing.T) {
		b, ch := installedLazyPolicyBackend(t)
		b.desiredFinals = nil
		if err := b.InstallPolicy(testSPParams()); !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
			t.Errorf("a policy with no final entry is answered with %v", err)
		}
		if len(ch.sent) != 0 {
			t.Errorf("VPP got %d messages, want none", len(ch.sent))
		}
	})
}

// METHOD: VPP refuses the outbound IPv6 final entry. A commit binds nothing and leaves
// nothing. A start binds with the three others, answers the refusal, and a later retry
// adds only the one that is missing.
func TestVPPRefusedFinalEntryAtCommitAndAtStart(t *testing.T) {
	refuse := func(ch *capturingChannel) {
		ch.refuseIf = func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && m.IsAdd && isTestFinal(&m.Entry) && m.Entry.IsOutbound && m.Entry.LocalAddressStart.Af == ip_types.ADDRESS_IP6
		}
	}
	t.Run("commit", func(t *testing.T) {
		b, ch := twoWANBackend()
		refuse(ch)
		bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false)
		if bindErr != nil || finalsErr == nil {
			t.Fatalf("the commit answers %v and %v, want the refused entry", bindErr, finalsErr)
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 0 {
			t.Error("a commit with a refused final entry bound the interface")
		}
		if len(ch.spdEntries) != 0 || len(ch.spds) != 0 {
			t.Errorf("VPP keeps %d entries and %d SPDs of the refused commit", len(ch.spdEntries), len(ch.spds))
		}
	})
	t.Run("start and retry", func(t *testing.T) {
		b, ch := twoWANBackend()
		refuse(ch)
		bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
		if bindErr != nil || finalsErr == nil {
			t.Fatalf("the start answers %v and %v, want the refused entry alone", bindErr, finalsErr)
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 1 {
			t.Errorf("the start bound %d times, want once", len(atBind))
		}
		if got := heldFinals(ch); got != 3 {
			t.Errorf("VPP holds %d final entries after the start, want the 3 it accepted", got)
		}
		ch.refuseIf, ch.sent = nil, nil
		bindErr, finalsErr = b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
		if bindErr != nil || finalsErr != nil {
			t.Fatalf("the retry answers %v and %v", bindErr, finalsErr)
		}
		if held := heldFinals(ch); held != 4 {
			t.Errorf("VPP holds %d final entries after the retry, want 4 with no double", held)
		}
	})
}

// METHOD: VPP refuses an entry after the bind. The undo unbinds before it takes a final
// entry away, and when VPP refuses the unbind too, the final entries stay.
func TestVPPUndoKeepsTheFinalEntriesWhileBound(t *testing.T) {
	for name, refusesUnbind := range map[string]bool{"unbound first": false, "unbind refused": true} {
		t.Run(name, func(t *testing.T) {
			b, ch := installedLazyPolicyBackend(t)
			ch.refuseIf = func(msg api.Message) bool {
				switch m := msg.(type) {
				case *ipsec.IpsecSpdEntryAddDelV2:
					return m.IsAdd && m.Entry.Priority == vppIKEBypassPriority
				case *ipsec.IpsecInterfaceAddDelSpd:
					return refusesUnbind && !m.IsAdd
				}
				return false
			}
			if err := b.InstallPolicy(testSPParams()); err == nil {
				t.Fatal("the refused policy was installed")
			}
			held := heldFinals(ch)
			if refusesUnbind {
				if held != 4 || !b.spdBound[3] {
					t.Errorf("the interface is still bound (%v) with %d final entries, want 4", b.spdBound[3], held)
				}
				return
			}
			if _, least := finalsAtEachBind(ch.sent); least != 4 {
				t.Errorf("the SPD was bound with %d final entries, want never fewer than 4", least)
			}
			if held != 0 || b.spdID != 0 {
				t.Errorf("the undo leaves %d final entries and SPD %d", held, b.spdID)
			}
		})
	}
}

// METHOD: VPP answers a dump with its guess of the address family, which turns :: into
// 0.0.0.0. The same final entry is applied twice.
// PREVENTS: one more ::/0 entry in VPP with each commit, as the lab showed on VPP v26.06.
func TestVPPFinalEntryIsNotAddedTwice(t *testing.T) {
	for name, action := range map[string]SPAction{"discard": SPActionDiscard, "bypass": SPActionBypass} {
		t.Run(name, func(t *testing.T) {
			b, ch := twoWANBackend()
			if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, action), false); bindErr != nil || finalsErr != nil {
				t.Fatalf("bind: %v, %v", bindErr, finalsErr)
			}
			for i := range ch.spdEntries {
				ch.spdEntries[i] = vppSPDEntryAsDumped(ch.spdEntries[i])
			}
			ch.sent = nil
			for _, final := range testFinals(t, action) {
				if err := b.InstallPolicy(final); err != nil {
					t.Fatal(err)
				}
			}
			if len(ch.sent) != 0 {
				t.Errorf("VPP holds the final entries, and got %d more messages", len(ch.sent))
			}
		})
	}
}

// METHOD: VPP restarts after a bind with one policy. The replay to the new VPP sends the
// final entries before the bind. When VPP refuses one, the bind still follows, and the
// engine's sink gets the refusal while the backend can be asked again.
// PREVENTS: a window without a final entry after each restart of VPP, and a deadlock
// between the replay and an apply.
func TestVPPReplayInstallsTheFinalEntryFirst(t *testing.T) {
	for name, refused := range map[string]bool{"accepted": false, "one refused": true} {
		t.Run(name, func(t *testing.T) {
			b, _ := twoWANBackend()
			if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
				t.Fatalf("bind: %v, %v", bindErr, finalsErr)
			}
			if err := b.InstallSA(testSAParams()); err != nil {
				t.Fatal(err)
			}
			if err := b.InstallPolicy(testSPParams()); err != nil {
				t.Fatal(err)
			}
			_, next := newCapturingBackend()
			next.refuseIf = func(msg api.Message) bool {
				m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
				return refused && ok && isTestFinal(&m.Entry) && !m.Entry.IsOutbound && m.Entry.LocalAddressStart.Af == ip_types.ADDRESS_IP4
			}
			b.openChannel = func() (api.Channel, error) { return next, nil }
			var events []VPPRecoveryCatchAllEvent
			RegisterVPPRecoveryCatchAllSink(func(event VPPRecoveryCatchAllEvent) {
				if !b.mu.TryLock() {
					t.Error("the sink runs while the backend is locked")
					return
				}
				b.mu.Unlock()
				events = append(events, event)
			})
			t.Cleanup(func() { RegisterVPPRecoveryCatchAllSink(nil) })

			b.onDataplaneRestored()
			want := 4
			if refused {
				want = 3
			}
			if atBind, _ := finalsAtEachBind(next.sent); len(atBind) != 1 || (!refused && atBind[0] != want) {
				t.Errorf("final entries sent before each bind %v, want one bind after %d", atBind, want)
			}
			if _, last := next.sent[len(next.sent)-1].(*ipsec.IpsecInterfaceAddDelSpd); !last {
				t.Errorf("the replay ends with %T, want the bind", next.sent[len(next.sent)-1])
			}
			held := heldFinals(next)
			if held != want || !b.spdBound[3] {
				t.Errorf("VPP holds %d final entries and the interface is bound %v, want %d and true", held, b.spdBound[3], want)
			}
			if len(events) != 1 || (events[0].Err != nil) != refused {
				t.Errorf("the engine was told %+v", events)
			}
		})
	}
}

// METHOD: ask before a bind, after it, for another interface, after the interface came back
// under another index, and after the handles of a restarted VPP were dropped.
// PREVENTS: an engine that takes an interface without rules for a bound one.
func TestVPPPolicyInterfaceBoundFollowsVPP(t *testing.T) {
	b, _ := twoWANBackend()
	bound := func(when, name string, want bool) {
		t.Helper()
		if got := b.PolicyInterfaceBound(name); got != want {
			t.Errorf("%s: %s is bound %v, want %v", when, name, got, want)
		}
	}
	bound("before the bind", "wan0", false)
	if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
		t.Fatalf("bind: %v, %v", bindErr, finalsErr)
	}
	bound("after the bind", "wan0", true)
	bound("after the bind", "wan1", false)
	bound("after the bind", "gone", false)
	resolve := b.resolveVPPIndex
	b.resolveVPPIndex = func(string) (uint32, error) { return 9, nil }
	bound("under another index", "wan0", false)
	b.resolveVPPIndex = resolve
	b.resetVPPHandlesLocked()
	bound("after a restart of VPP", "wan0", false)
}

// VALIDATES: lazy InstallPolicy(PolicyRoleCatchAll) for IPv4 IN alone never binds
// the WAN interface with only 1/4 final entries, and binds only once all 4 catch-all
// entries (IN/OUT x IPv4/IPv6) are installed (or when desiredFinals already holds all 4).
// PREVENTS: inbound cleartext leak on IPv6 or outbound traffic when lazy catch-all
// install binds WAN after only the first of 4 catch-all entries.
func TestVPPLazyCatchAllNeverBindsWithPartialFinals(t *testing.T) {
	t.Run("lazy catch-all alone does not bind with 1 of 4", func(t *testing.T) {
		b, ch := twoWANBackend()
		b.policyIface = "wan0"
		finals := testFinals(t, SPActionDiscard)

		// Install only IPv4 IN catch-all (index 0): SPD is created unbound and WAN must NOT bind.
		if err := b.InstallPolicy(finals[0]); err != nil {
			t.Fatalf("InstallPolicy(IPv4 IN): %v", err)
		}
		if b.spdBound[3] || b.policySwIfIndex != 0 {
			t.Fatalf("WAN bound after 1/4 catch-all: spdBound=%v policySwIfIndex=%d, want unbound", b.spdBound, b.policySwIfIndex)
		}
		if atBind, _ := finalsAtEachBind(ch.sent); len(atBind) != 0 {
			t.Fatalf("bound %d times after 1/4 catch-all, want 0", len(atBind))
		}

		// A non-catch-all entry while fewer than 4 catch-all finals are known must still refuse.
		_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
		_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")
		op := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(op); !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
			t.Fatalf("InstallPolicy(operator) with 1/4 finals = %v, want ErrPolicyInterfaceUnresolvable", err)
		}
		if b.spdBound[3] {
			t.Fatal("WAN bound by operator entry with only 1/4 finals")
		}

		// Install 2/4 and 3/4: still unbound.
		for _, idx := range []int{1, 2} {
			if err := b.InstallPolicy(finals[idx]); err != nil {
				t.Fatalf("InstallPolicy(slot %d): %v", idx, err)
			}
			if b.spdBound[3] || b.policySwIfIndex != 0 {
				t.Fatalf("WAN bound prematurely after %d/4 catch-all entries", idx+1)
			}
		}

		// Install 4/4: now WAN binds with all 4 final entries in place.
		if err := b.InstallPolicy(finals[3]); err != nil {
			t.Fatalf("InstallPolicy(slot 3): %v", err)
		}
		if !b.spdBound[3] || b.policySwIfIndex != 3 {
			t.Fatalf("WAN not bound after 4/4 catch-all entries: spdBound=%v policySwIfIndex=%d", b.spdBound, b.policySwIfIndex)
		}
		if atBind, least := finalsAtEachBind(ch.sent); len(atBind) != 1 || atBind[0] != 4 || least != 4 {
			t.Errorf("finals at bind %v, least while bound %d, want [4] and 4", atBind, least)
		}
	})

	t.Run("lazy catch-all with known desiredFinals installs all 4 before bind", func(t *testing.T) {
		b, ch := installedLazyPolicyBackend(t)
		finals := testFinals(t, SPActionDiscard)
		if err := b.InstallPolicy(finals[0]); err != nil {
			t.Fatalf("InstallPolicy(IPv4 IN): %v", err)
		}
		if !b.spdBound[3] || b.policySwIfIndex != 3 {
			t.Fatalf("WAN not bound: spdBound=%v policySwIfIndex=%d", b.spdBound, b.policySwIfIndex)
		}
		if atBind, least := finalsAtEachBind(ch.sent); len(atBind) != 1 || atBind[0] != 4 || least != 4 {
			t.Errorf("finals at bind %v, least while bound %d, want [4] and 4", atBind, least)
		}
	})
}

// VALIDATES: a refused reload (!bestEffort) changing unmatched from discard to bypass
// leaves desiredFinals intact as DISCARD and does not poison policyIface.
// PREVENTS: a subsequent lazy bind or VPP recovery replaying BYPASS from a commit
// that was refused.
func TestVPPRefusedReloadPreservesDesiredFinals(t *testing.T) {
	assertAllDiscard := func(t *testing.T, finals []SPParams) {
		t.Helper()
		if len(finals) != 4 {
			t.Fatalf("len(desiredFinals) = %d, want 4", len(finals))
		}
		for i, f := range finals {
			if f.Action != SPActionDiscard {
				t.Errorf("desiredFinals[%d].Action = %v, want SPActionDiscard", i, f.Action)
			}
		}
	}

	bypassFinals := testFinals(t, SPActionBypass)

	t.Run("resolveWANBind fails on reload", func(t *testing.T) {
		b, _ := twoWANBackend()
		if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
			t.Fatalf("initial bind: %v, %v", bindErr, finalsErr)
		}
		bindErr, finalsErr := b.BindPolicyInterface("wan-missing", bypassFinals, false)
		if bindErr == nil && finalsErr == nil {
			t.Fatal("BindPolicyInterface(wan-missing) succeeded, want error")
		}
		assertAllDiscard(t, b.desiredFinals)
		if b.policyIface != "wan0" || b.policySwIfIndex != 3 {
			t.Errorf("policyIface=%q policySwIfIndex=%d, want wan0 and 3", b.policyIface, b.policySwIfIndex)
		}
	})

	t.Run("bindSPDToInterface conflict fails on reload", func(t *testing.T) {
		b, ch := twoWANBackend()
		if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
			t.Fatalf("initial bind: %v, %v", bindErr, finalsErr)
		}
		ch.refuseIf = func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd)
			return ok && m.IsAdd && m.SwIfIndex == 4
		}
		bindErr, finalsErr := b.BindPolicyInterface("wan1", bypassFinals, false)
		if bindErr == nil && finalsErr == nil {
			t.Fatal("BindPolicyInterface(wan1) succeeded despite bind conflict, want error")
		}
		assertAllDiscard(t, b.desiredFinals)
		if b.policyIface != "wan0" || b.policySwIfIndex != 3 {
			t.Errorf("policyIface=%q policySwIfIndex=%d, want wan0 and 3", b.policyIface, b.policySwIfIndex)
		}
	})

	t.Run("installPreBindFinalsLocked fails on 4th entry on reload", func(t *testing.T) {
		b, ch := twoWANBackend()
		if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), false); bindErr != nil || finalsErr != nil {
			t.Fatalf("initial bind: %v, %v", bindErr, finalsErr)
		}
		ch.refuseIf = func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && m.IsAdd && isTestFinal(&m.Entry) && m.Entry.IsOutbound && m.Entry.LocalAddressStart.Af == ip_types.ADDRESS_IP6
		}
		bindErr, finalsErr := b.BindPolicyInterface("wan1", bypassFinals, false)
		if bindErr == nil && finalsErr == nil {
			t.Fatal("BindPolicyInterface(wan1) succeeded despite final entry refusal, want error")
		}
		assertAllDiscard(t, b.desiredFinals)
		if b.policyIface != "wan0" || b.policySwIfIndex != 3 {
			t.Errorf("policyIface=%q policySwIfIndex=%d, want wan0 and 3", b.policyIface, b.policySwIfIndex)
		}
	})

	t.Run("unbound initial reload failure leaves policyIface and desiredFinals untouched", func(t *testing.T) {
		b, _ := twoWANBackend()
		bindErr, finalsErr := b.BindPolicyInterface("wan-missing", bypassFinals, false)
		if bindErr == nil && finalsErr == nil {
			t.Fatal("BindPolicyInterface(wan-missing) succeeded, want error")
		}
		if b.policyIface != "" || len(b.desiredFinals) != 0 {
			t.Errorf("policyIface=%q len(desiredFinals)=%d, want empty", b.policyIface, len(b.desiredFinals))
		}
	})
}
