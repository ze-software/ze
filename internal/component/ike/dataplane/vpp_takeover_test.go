// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-1 to AC-6, AC-8 to AC-13 and AC-15 to
// AC-18, the part of the VPP backend: the next ze takes the rules of a killed one over by
// their numbers, drops the traffic of each tunnel until it is back, and removes what is old.
// PREVENTS: a second SPD that VPP refuses, a protected packet in the clear on the way, and a
// listed binding that nobody judges.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

func isBindingChange(msg api.Message) bool {
	_, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd)
	return ok
}

// requireSettled fails the test unless v holds Ze's SPD alone on swIfIndex, no old SA and the
// given number of tunnel entries and holds.
func requireSettled(t *testing.T, v *standInVPP, swIfIndex uint32, tunnels, holds int) {
	t.Helper()
	if !slices.Equal(v.spds, []uint32{VPPSPDID}) {
		t.Errorf("VPP holds the SPDs %v, want Ze's alone", v.spds)
	}
	if len(v.bound) != 1 || v.bound[swIfIndex] != VPPSPDID {
		t.Errorf("the bindings are %v, want interface %d alone", v.bound, swIfIndex)
	}
	if got := v.count(isTunnelEntry); got != tunnels {
		t.Errorf("VPP holds %d tunnel entries, want %d", got, tunnels)
	}
	if got := v.count(isHoldEntry); got != holds {
		t.Errorf("VPP holds %d holds, want %d", got, holds)
	}
	if got := v.count(isVPPFinalEntry); got != 4 {
		t.Errorf("VPP holds %d final entries, want 4", got)
	}
	if tunnels == 0 && len(v.sas) != 0 {
		t.Errorf("VPP still holds %d SAs", len(v.sas))
	}
}

// METHOD: a ze leaves its rules with a tunnel up, and the next one starts beside them. Then
// the same with an SPD that is bound to nothing, and with SAs and no SPD.
func TestTakeoverUsesZesOwnSPD(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")

	for name, action := range map[string]SPAction{"discard": SPActionDiscard, "bypass": SPActionBypass} {
		t.Run("bound, unmatched "+name, func(t *testing.T) {
			v := newStandInVPP(t)
			ping := standInOperator(t, 3000, "0.0.0.0/0", "0.0.0.0/0", 1)
			leaveBehind(t, v, action, 2000, ping)
			v.neverClear(3, standInProtected)

			b := standInBackend(v)
			bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, action), true)
			if bindErr != nil || finalsErr != nil {
				t.Fatalf("bind: %v, %v", bindErr, finalsErr)
			}
			if len(v.changes) != 0 {
				t.Errorf("the bind sent %d changes, and VPP has all of it already", len(v.changes))
			}
			tookOver, err := b.HoldTunnels([]HeldPeer{branch}, []SPParams{ping})
			if err != nil || !tookOver {
				t.Fatalf("the holds: took over %v, %v", tookOver, err)
			}
			if err := b.InstallPolicy(ping); err != nil {
				t.Fatal(err)
			}
			outcome := b.SettleOldRules()
			if outcome.TryAgain() || outcome.Holds != 2 || outcome.SAs != 2 || outcome.Entries == 0 {
				t.Errorf("the settlement answers %+v", outcome)
			}
			requireSettled(t, v, 3, 0, 2)
			if slices.ContainsFunc(v.changes, isBindingChange) {
				t.Error("the takeover changed the binding of an interface that VPP judges")
			}

			tunnel := standInTunnel(t, b, "198.51.100.1", 0x500, 2000, "10.1.0.0/24", "10.2.0.0/24")
			if got := v.judge(3, standInProtected[0]); got != "protect" {
				t.Errorf("beside its hold the new tunnel does not work: %q", got)
			}
			if err := b.TunnelInForce("branch", tunnel); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 2, 0)
		})
	}

	t.Run("bound to nothing", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		clear(v.bound)
		if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch}); err != nil {
			t.Fatal(err)
		}
		requireSettled(t, v, 3, 0, 2)
	})
	t.Run("SAs without an SPD", func(t *testing.T) {
		v := newStandInVPP(t)
		v.addSA(VPPSADIDFirst + 7)
		v.addSA(VPPSADIDLast + 1)
		if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch}); err != nil {
			t.Fatal(err)
		}
		if v.sas[VPPSADIDFirst+7] != nil || v.sas[VPPSADIDLast+1] == nil {
			t.Errorf("VPP holds the SAs %v, want only the one outside Ze's range", v.sas)
		}
	})
}

// METHOD: an SPD of somebody else is on the WAN interface, or beside Ze's. Ze sends nothing,
// names that SPD, and takes over once it is gone.
func TestTakeoverRefusesBesideAnotherSPD(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	for name, beside := range map[string]bool{"on the WAN interface": false, "beside Ze's": true} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			other := uint32(3)
			if beside {
				leaveBehind(t, v, SPActionDiscard, 2000)
				other = 9
			}
			v.spds = append(v.spds, 7)
			v.bound[other] = 7

			b := standInBackend(v)
			bindErr, _ := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
			if !errors.Is(bindErr, ErrPolicyInterfaceSPDConflict) || !strings.Contains(bindErr.Error(), "vppctl ipsec spd del 7") {
				t.Errorf("the bind answers %v", bindErr)
			}
			if _, err := b.HoldTunnels([]HeldPeer{branch}, nil); errors.Is(err, ErrTakeoverWaits) != beside {
				t.Errorf("the takeover answers %v, and it waits only beside Ze's own SPD", err)
			}
			if err := b.InstallPolicy(standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1)); err == nil {
				t.Error("an operator entry went in beside the conflict")
			}
			if len(v.changes) != 0 {
				t.Errorf("VPP got %d changes, want none", len(v.changes))
			}

			v.spds = slices.DeleteFunc(v.spds, func(id uint32) bool { return id == 7 })
			delete(v.bound, other)
			if _, err := standInStart(t, b, "wan0", SPActionDiscard, []HeldPeer{branch}); err != nil {
				t.Fatalf("after the other SPD is gone: %v", err)
			}
			holds := 0
			if beside {
				holds = 2
			}
			requireSettled(t, v, 3, 0, holds)
		})
	}
}

// METHOD: the WAN interface was made again while no ze ran, so VPP lists a binding that it
// does not judge.
func TestTakeoverOfAReusedInterfaceNumber(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	v.dead[3] = true
	b := standInBackend(v)
	if _, err := standInStart(t, b, "wan0", SPActionDiscard, []HeldPeer{standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")}); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 3, 0, 2)
	if got := v.judge(3, standInProtected[0]); got != "discard" {
		t.Errorf("a protected packet meets %q after the start", got)
	}
}

// METHOD: the interface is made again with a tunnel up. Ze asks VPP, takes the dead binding
// away and binds the same SPD. When VPP gives no answer, Ze sends nothing.
func TestDeadBindingIsMadeAgain(t *testing.T) {
	start := func(t *testing.T) (*standInVPP, *vppBackend) {
		v := newStandInVPP(t)
		b := standInBackend(v)
		if _, err := standInStart(t, b, "wan0", SPActionDiscard, nil); err != nil {
			t.Fatal(err)
		}
		standInTunnel(t, b, "198.51.100.1", 0x100, 2000, "10.1.0.0/24", "10.2.0.0/24")
		v.changes = nil
		return v, b
	}
	t.Run("the features are off", func(t *testing.T) {
		v, b := start(t)
		if !b.PolicyInterfaceBound("wan0") {
			t.Fatal("the working binding does not count as one")
		}
		entries := len(v.entries)
		v.dead[3] = true
		if b.PolicyInterfaceBound("wan0") {
			t.Error("a binding that VPP does not judge counts as one")
		}
		if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true); bindErr != nil || finalsErr != nil {
			t.Fatalf("bind: %v, %v", bindErr, finalsErr)
		}
		if len(v.changes) != 2 || !isBindingChange(v.changes[0]) || !isBindingChange(v.changes[1]) {
			t.Errorf("VPP got %d changes, want the unbind and the bind", len(v.changes))
		}
		if got := v.judge(3, standInProtected[0]); got != "protect" || len(v.entries) != entries {
			t.Errorf("a tunnel packet meets %q, with %d of %d entries", got, len(v.entries), entries)
		}
	})
	t.Run("a move of the WAN interface that is gone", func(t *testing.T) {
		v, b := start(t)
		v.refuses = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd); ok && !m.IsAdd {
				return int32(api.INVALID_SW_IF_INDEX)
			}
			return 0
		}
		bindErr, _ := b.BindPolicyInterface("wan1", testFinals(t, SPActionDiscard), true)
		if bindErr != nil {
			t.Errorf("the old interface is gone, and the move is refused: %v", bindErr)
		}
		if err := b.ReleaseOldInterfaces(); err != nil || len(b.spdBound) != 1 {
			t.Errorf("the release of an interface that is gone: %v, and Ze holds the bindings %v", err, b.spdBound)
		}
	})
	for name, silent := range map[string]func(api.Message) bool{
		"no list of bindings": func(msg api.Message) bool { _, ok := msg.(*ipsec.IpsecSpdInterfaceDump); return ok },
		"no answer on a feature": func(msg api.Message) bool {
			return msg.GetMessageName() == "feature_is_enabled"
		},
	} {
		t.Run(name, func(t *testing.T) {
			v, b := start(t)
			v.silent = silent
			if b.PolicyInterfaceBound("wan0") {
				t.Error("an interface that VPP says nothing about counts as bound")
			}
			bindErr, _ := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
			if bindErr == nil {
				t.Error("the bind succeeds without an answer")
			}
			if len(v.changes) != 0 {
				t.Errorf("VPP got %d changes, and Ze cannot judge the binding", len(v.changes))
			}
		})
	}
}

// METHOD: old SAs of each kind: named by an old tunnel entry, by none, by an entry of another
// SPD, and one that VPP refuses to delete.
func TestTakeoverRemovesTheOldSAs(t *testing.T) {
	t.Run("named and not named", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		v.addSA(VPPSADIDFirst + 50)
		outcome, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, nil)
		if err != nil || outcome.SAs != 3 || len(v.sas) != 0 {
			t.Errorf("%v: %+v, and VPP holds %d SAs, want none", err, outcome, len(v.sas))
		}
	})
	t.Run("named by another SPD", func(t *testing.T) {
		v := newStandInVPP(t)
		v.addSA(VPPSADIDFirst + 1)
		v.sas[VPPSADIDFirst+1].refs = 2
		v.spds = []uint32{7}
		v.entries = []ipsec_types.IpsecSpdEntryV2{{SpdID: 7, Policy: ipsec_types.IPSEC_API_SPD_ACTION_PROTECT, SaID: VPPSADIDFirst + 1}}
		outcome, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, nil)
		if err != nil || len(outcome.Refused) != 1 || v.sas[VPPSADIDFirst+1].refs != 2 {
			t.Errorf("%v: %+v, want the SA untouched and reported", err, outcome)
		}
	})
	t.Run("refused, and tried again", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		v.refuses = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecSadEntryAddDelV3); ok && !m.IsAdd && m.Entry.SadID == VPPSADIDFirst {
				return -1
			}
			return 0
		}
		b := standInBackend(v)
		outcome, err := standInStart(t, b, "wan0", SPActionDiscard, nil)
		if err != nil || !outcome.TryAgain() || outcome.SAs != 1 {
			t.Errorf("%v: %+v, want one SA removed and one reported", err, outcome)
		}
		v.refuses = nil
		if outcome = b.SettleOldRules(); outcome.TryAgain() || len(v.sas) != 0 {
			t.Errorf("the next settlement: %+v, and VPP holds %d SAs", outcome, len(v.sas))
		}
	})
}

// METHOD: VPP refuses the hold. Every old rule stays, no operator entry goes in, and the next
// try ends the takeover. An old hold that the first try kept is not lost on the way.
func TestHoldReplacesATunnelEntry(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	t.Run("refused, then accepted", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionBypass, 2000)
		entries := len(v.entries)
		v.neverClear(3, standInProtected)
		v.refuses = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && m.IsAdd && isHoldEntry(&m.Entry) && !m.Entry.IsOutbound {
				return -1
			}
			return 0
		}
		b := standInBackend(v)
		ping := standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1)
		if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); !errors.Is(err, ErrTakeoverWaits) {
			t.Fatalf("the refused hold answers %v, want a takeover that waits", err)
		}
		if err := b.InstallPolicy(ping); !errors.Is(err, ErrTakeoverWaits) {
			t.Errorf("an operator entry before the holds answers %v", err)
		}
		if outcome := b.SettleOldRules(); !outcome.TryAgain() || len(v.entries) != entries || len(v.sas) != 2 {
			t.Errorf("%+v: VPP holds %d of %d old entries and %d SAs, want all", outcome, len(v.entries), entries, len(v.sas))
		}
		v.refuses = nil
		if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
			t.Fatal(err)
		}
		requireSettled(t, v, 3, 0, 2)
	})
	t.Run("a second crash before the tunnel is back", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionBypass, 2000)
		v.neverClear(3, standInProtected)
		for range 2 {
			if _, err := standInStart(t, standInBackend(v), "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
				t.Fatal(err)
			}
		}
		requireSettled(t, v, 3, 0, 2)
	})
	t.Run("no peer wants the traffic", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		other := standInPeer(t, "other", "198.51.100.9", 2000, "10.1.0.0/24", "10.9.0.0/24")
		if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{other}); err != nil {
			t.Fatal(err)
		}
		requireSettled(t, v, 3, 0, 0)
	})
}

// METHOD: one old entry, outbound, and the selectors of a peer. Each hold is what the two
// have in common.
func TestHoldCoversWhatTunnelAndPeerShare(t *testing.T) {
	sel := func(local, remote string, proto uint8, localPort, remotePort PortMatch) SPParams {
		return SPParams{Dir: SADirOut, Src: standInNet(t, local), Dst: standInNet(t, remote), UpperProto: proto, SrcPort: localPort, DstPort: remotePort, Priority: 700}
	}
	anyPort := AnyPortMatch()
	for _, tt := range []struct {
		name     string
		old      SPParams
		policies []SPParams
		want     []SPParams
	}{
		{"equal", sel("10.1.0.0/24", "10.2.0.0/24", 0, anyPort, anyPort), []SPParams{sel("10.1.0.0/24", "10.2.0.0/24", 0, anyPort, anyPort)}, []SPParams{sel("10.1.0.0/24", "10.2.0.0/24", 0, anyPort, anyPort)}},
		{"narrowed by the far end", sel("10.1.0.0/16", "10.2.3.0/24", 0, anyPort, anyPort), []SPParams{sel("0.0.0.0/0", "0.0.0.0/0", 0, anyPort, anyPort), sel("::/0", "::/0", 0, anyPort, anyPort)}, []SPParams{sel("10.1.0.0/16", "10.2.3.0/24", 0, anyPort, anyPort)}},
		{"wider than two selectors", sel("10.1.0.0/16", "0.0.0.0/0", 0, anyPort, anyPort), []SPParams{sel("10.1.1.0/24", "10.2.0.0/24", 6, anyPort, ExactPortMatch(443)), sel("10.1.2.0/24", "10.3.0.0/24", 0, anyPort, anyPort)}, []SPParams{sel("10.1.1.0/24", "10.2.0.0/24", 6, anyPort, ExactPortMatch(443)), sel("10.1.2.0/24", "10.3.0.0/24", 0, anyPort, anyPort)}},
		{"another port", sel("10.1.0.0/24", "10.2.0.0/24", 6, anyPort, ExactPortMatch(80)), []SPParams{sel("10.1.0.0/24", "10.2.0.0/24", 6, anyPort, ExactPortMatch(443))}, nil},
		{"an ICMP type covers the protocol", sel("10.1.0.0/24", "10.2.0.0/24", 1, anyPort, anyPort), []SPParams{sel("10.1.0.0/24", "10.2.0.0/24", 1, ExactPortMatch(8), anyPort)}, []SPParams{sel("10.1.0.0/24", "10.2.0.0/24", 1, anyPort, anyPort)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := vppHoldsOf(&vppHoldClaim{peer: "branch", covers: tt.old}, tt.policies)
			if len(got) != len(tt.want) {
				t.Fatalf("%d holds %+v, want %d", len(got), got, len(tt.want))
			}
			for i := range got {
				if !PolicySelectorsEqual(got[i], tt.want[i]) || got[i].Priority != 700 || got[i].Action != SPActionDiscard {
					t.Errorf("hold %d is %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// METHOD: one old entry and several peers, by what Ze knows about the far end. Then two peers
// that can both be the owner, and the tunnel of the second comes back. Their holds are one
// entry, or differ in the rank, with a bypass between the two ranks. A commit that changes
// nothing makes the same holds again.
func TestHoldFindsItsPeer(t *testing.T) {
	covers := SPParams{Dir: SADirOut, Src: standInNet(t, "10.1.0.0/24"), Dst: standInNet(t, "10.2.0.0/24")}
	a := standInPeer(t, "a", "198.51.100.1", 2000, "10.1.0.0/24", "0.0.0.0/0")
	b := standInPeer(t, "b", "198.51.100.2", 1000, "10.1.0.0/24", "10.2.0.0/16")
	sameAddress := standInPeer(t, "same", "198.51.100.1", 1500, "0.0.0.0/0", "0.0.0.0/0")
	named := standInPeer(t, "named", "", 1700, "10.1.0.0/24", "10.2.0.0/24")
	apart := standInPeer(t, "apart", "198.51.100.1", 2000, "10.8.0.0/24", "10.9.0.0/24")
	for _, tt := range []struct {
		name   string
		farEnd string
		want   []string
	}{
		{"the far end of one", "198.51.100.2", []string{"b", "named"}},
		{"the far end of two", "198.51.100.1", []string{"a", "same", "named"}},
		{"the far end of none", "203.0.113.9", []string{"a", "b", "same", "named"}},
		{"an old hold tells none", "", []string{"a", "b", "same", "named"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			origin := vppOldOrigin{covers: covers}
			if tt.farEnd != "" {
				origin.farEnd = netip.MustParseAddr(tt.farEnd)
			}
			if got := vppPossibleOwners(&origin, []HeldPeer{a, b, sameAddress, named, apart}); !slices.Equal(got, tt.want) {
				t.Errorf("the entry can belong to %v, want %v", got, tt.want)
			}
		})
	}

	for name, tt := range map[string]struct {
		ranks [2]int
		// left is the number of holds beside the tunnel. A tunnel behind the bypass does not
		// stand in for a hold before it.
		left int
	}{
		"one entry for two":                  {ranks: [2]int{2000, 2000}},
		"two ranks, the tunnel ranks first":  {ranks: [2]int{2000, 500}},
		"two ranks, the tunnel ranks behind": {ranks: [2]int{500, 2000}, left: 2},
	} {
		t.Run(name, func(t *testing.T) {
			ranks := tt.ranks
			v := newStandInVPP(t)
			leaveBehind(t, v, SPActionBypass, 2000)
			v.neverClear(3, standInProtected)
			// Both are named by DNS, so each can be the owner.
			peers := []HeldPeer{
				standInPeer(t, "one", "", ranks[0], "10.1.0.0/24", "10.2.0.0/24"),
				standInPeer(t, "two", "", ranks[1], "10.1.0.0/24", "10.2.0.0/16"),
			}
			be := standInBackend(v)
			entries := 2
			var operator []SPParams
			if ranks[0] != ranks[1] {
				entries = 4
				operator = append(operator, standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1))
			}
			if _, err := standInStart(t, be, "wan0", SPActionBypass, peers, operator...); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 0, entries)
			tunnel := standInTunnel(t, be, "203.0.113.7", 0x700, ranks[1], "10.1.0.0/24", "10.2.0.0/16")
			if err := be.TunnelInForce("two", tunnel); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 2, tt.left)

			if _, err := be.HoldTunnels(peers, operator); err != nil {
				t.Fatal(err)
			}
			be.SettleOldRules()
			requireSettled(t, v, 3, 2, tt.left)
		})
	}
}

// METHOD: the old tunnel entry has rank 2000 behind nothing, a new bypass has order 1000, and
// the peer is at 500 now. The stand-in judges a protected packet after each message.
func TestLoweredPolicyPriorityUnderABypass(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	v.neverClear(3, standInProtected)
	branch := standInPeer(t, "branch", "198.51.100.1", 500, "10.1.0.0/24", "10.2.0.0/24")
	if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch}, standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1)); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 3, 0, 2)
}

// METHOD: while no ze ran the operator changed the interface, `unmatched` for IPv6 too, and
// the entries. An old bypass stands behind the old tunnel entry, and a new operator entry has
// the selector of the tunnel.
func TestTakeoverAfterAChangedConfiguration(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 500, standInOperator(t, 1000, "10.1.0.0/24", "0.0.0.0/0", 0))
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	same := standInOperator(t, 3000, "10.1.0.0/24", "10.2.0.0/24", 0)

	b := standInBackend(v)
	atOldWAN := 0
	v.check = func() {
		// The new interface is bound before the old one is released.
		if len(v.bound) == 0 {
			t.Error("the rules are on no interface")
		}
		last := v.changes[len(v.changes)-1]
		if m, ok := last.(*ipsec.IpsecSpdEntryAddDelV2); ok && !m.IsAdd && isTunnelEntry(&m.Entry) {
			if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool {
				return e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS && e.Priority == vppPriority(1000)
			}); got != 0 {
				t.Error("a tunnel entry went before the old bypass behind it")
			}
		}
		if got := v.judge(4, standInProtected[0]); got != "not judged" && got != "protect" && got != "discard" {
			t.Errorf("on the new interface a protected packet meets %q", got)
		}
		if _, still := v.bound[3]; still {
			atOldWAN++
		}
	}
	if _, err := standInStart(t, b, "wan1", SPActionDiscard, []HeldPeer{branch}, same); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 4, 0, 2)
	if atOldWAN == 0 {
		t.Error("the old interface was released first")
	}
	if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool {
		return isVPPFinalEntry(e) && e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS
	}); got != 0 {
		t.Errorf("%d final entries of the old configuration are still there", got)
	}
	if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool { return e.Priority == vppPriority(3000) }); got != 1 {
		t.Errorf("the new operator entry is there %d times, want once", got)
	}

	t.Run("a bypass that VPP keeps", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionBypass, 500, standInOperator(t, 1000, "10.1.0.0/24", "0.0.0.0/0", 0))
		v.neverClear(3, standInProtected[:1])
		v.refuses = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && !m.IsAdd && m.Entry.Priority == vppPriority(1000) {
				return -1
			}
			return 0
		}
		outcome, err := standInStart(t, standInBackend(v), "wan0", SPActionBypass, []HeldPeer{branch})
		if err != nil || !outcome.TryAgain() {
			t.Errorf("%v: %+v, want the kept bypass reported", err, outcome)
		}
		if !slices.ContainsFunc(outcome.Refused, func(rule LeftRule) bool {
			return strings.Contains(rule.Fix, "vppctl ipsec policy del spd 1000000000") && strings.Contains(rule.Problem, "in the clear")
		}) {
			t.Errorf("no command to remove the bypass in %v", outcome.Refused)
		}
		// The tunnel entry stands in front of that bypass. Without it the traffic is in the clear.
		for _, rule := range outcome.Refused {
			if strings.Contains(rule.Fix, " action protect ") {
				t.Errorf("the operator is told to remove what protects the traffic: %v", rule)
			}
		}
	})
}

// METHOD: ze is killed twice, the second time while branch is still away. VPP refuses the hold
// of the other peer, so the third ze waits. The hold of branch still protects its traffic.
func TestWaitingTakeoverCallsNoHoldLeft(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	peers := []HeldPeer{
		standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24"),
		standInPeer(t, "other", "198.51.100.2", 2000, "10.3.0.0/24", "10.4.0.0/24"),
	}
	second := standInBackend(v)
	if _, err := standInStart(t, second, "wan0", SPActionBypass, peers); err != nil {
		t.Fatal(err)
	}
	standInTunnel(t, second, "198.51.100.2", 0x500, 2000, "10.3.0.0/24", "10.4.0.0/24")

	v.refuses = func(msg api.Message) int32 {
		if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && m.IsAdd && isHoldEntry(&m.Entry) {
			return -1
		}
		return 0
	}
	third := standInBackend(v)
	if _, err := standInStart(t, third, "wan0", SPActionBypass, peers); !errors.Is(err, ErrTakeoverWaits) {
		t.Fatalf("the takeover answers %v, want that it waits", err)
	}
	if _, left := third.Holds(); len(left) != 0 {
		t.Errorf("the operator is told to remove a hold that protects traffic: %v", left)
	}
}

// METHOD: three entries that Ze cannot read stand beside the rules of a killed ze.
func TestUnreadableEntryStopsNoTakeover(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	entry := func(policy ipsec_types.IpsecSpdAction, local, remote string) ipsec_types.IpsecSpdEntryV2 {
		l, r := standInNet(t, local), standInNet(t, remote)
		lStart, lStop, err := vppRange(l)
		if err != nil {
			t.Fatal(err)
		}
		rStart, rStop, err := vppRange(r)
		if err != nil {
			t.Fatal(err)
		}
		return ipsec_types.IpsecSpdEntryV2{SpdID: VPPSPDID, Policy: policy, Priority: -42, Protocol: vppAnyProtocol, IsOutbound: true,
			LocalAddressStart: lStart, LocalAddressStop: lStop, RemoteAddressStart: rStart, RemoteAddressStop: rStop, LocalPortStop: 65535, RemotePortStop: 65535}
	}
	v.entries = append(v.entries,
		entry(ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, "10.1.0.0/24", "2001:db8::/32"),
		entry(ipsec_types.IpsecSpdAction(9), "10.1.0.0/24", "10.2.0.0/24"),
		entry(ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, "0.0.0.1/32", "0.0.0.2/32"))

	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	outcome, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch})
	if err != nil || len(outcome.Unread) != 3 || outcome.TryAgain() {
		t.Errorf("%v: %+v, want the three reported and no retry", err, outcome)
	}
	if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool { return e.Priority == -42 }); got != 3 {
		t.Errorf("%d of the three are still there, want all", got)
	}
	requireSettled(t, v, 3, 0, 2)
}

// METHOD: ze is killed after each change of a takeover in turn, and starts again.
func TestKilledTakeoverIsRepeated(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 500, "10.1.0.0/24", "10.2.0.0/24")
	ping := standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1)
	takeover := func(killAfter int) (*standInVPP, int) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionBypass, 2000)
		v.neverClear(3, standInProtected)
		v.killAfter = killAfter
		_, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch}, ping)
		if killAfter == 0 && err != nil {
			t.Fatal(err)
		}
		return v, len(v.changes)
	}
	_, steps := takeover(0)
	if steps < 8 {
		t.Fatalf("a takeover has %d changes, so this test stops in none of its steps", steps)
	}
	for after := 1; after < steps; after++ {
		v, _ := takeover(after)
		v.killAfter = 0
		if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{branch}, ping); err != nil {
			t.Fatalf("killed after change %d: %v", after, err)
		}
		requireSettled(t, v, 3, 0, 2)
		if t.Failed() {
			t.Fatalf("killed after change %d", after)
		}
	}
}

// METHOD: VPP refuses the new outbound IPv6 final entry. The old one of that direction and
// family stays until the next try puts the new one in.
func TestRefusedFinalKeepsTheOldOne(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	oldFinals := func() int {
		return v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool {
			return isVPPFinalEntry(e) && e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS
		})
	}
	v.refuses = func(msg api.Message) int32 {
		if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && m.IsAdd && isVPPFinalEntry(&m.Entry) && m.Entry.IsOutbound && m.Entry.LocalAddressStart.Af == 1 {
			return -1
		}
		return 0
	}
	b := standInBackend(v)
	outcome, err := standInStart(t, b, "wan0", SPActionDiscard, nil)
	if err != nil || !outcome.Waiting || oldFinals() != 1 {
		t.Errorf("%v: %+v, and %d old final entries stay, want the one without a successor", err, outcome, oldFinals())
	}
	v.refuses = nil
	if outcome, err = standInStart(t, b, "wan0", SPActionDiscard, nil); err != nil || outcome.TryAgain() || oldFinals() != 0 {
		t.Errorf("the next try: %v, %+v, %d old final entries", err, outcome, oldFinals())
	}
	requireSettled(t, v, 3, 0, 0)
}

// METHOD: A has everything, B one network before it. Both had a tunnel. They come back in
// both orders, and the stand-in judges one packet of each.
func TestOverlappingPeersEachKeepTheirHold(t *testing.T) {
	a := standInPeer(t, "a", "198.51.100.1", 2000, "0.0.0.0/0", "0.0.0.0/0")
	b := standInPeer(t, "b", "198.51.100.2", 1000, "0.0.0.0/0", "10.5.0.0/16")
	toA := []standInPacket{{out: true, src: "10.1.0.5", dst: "10.9.0.1", proto: 1}, {src: "10.9.0.1", dst: "10.1.0.5", proto: 1}}
	toB := []standInPacket{{out: true, src: "10.1.0.5", dst: "10.5.0.1", proto: 1}, {src: "10.5.0.1", dst: "10.1.0.5", proto: 1}}
	up := map[string]func(*testing.T, *vppBackend) []SPParams{
		"a": func(t *testing.T, be *vppBackend) []SPParams {
			return standInTunnel(t, be, "198.51.100.1", 0xa00, 2000, "0.0.0.0/0", "0.0.0.0/0")
		},
		"b": func(t *testing.T, be *vppBackend) []SPParams {
			return standInTunnel(t, be, "198.51.100.2", 0xb00, 1000, "0.0.0.0/0", "10.5.0.0/16")
		},
	}
	for _, order := range [][2]string{{"b", "a"}, {"a", "b"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			v := newStandInVPP(t)
			first := standInBackend(v)
			if _, err := standInStart(t, first, "wan0", SPActionBypass, nil); err != nil {
				t.Fatal(err)
			}
			up["a"](t, first)
			up["b"](t, first)
			v.neverClear(3, slices.Concat(toA, toB))

			be := standInBackend(v)
			if _, err := standInStart(t, be, "wan0", SPActionBypass, []HeldPeer{a, b}); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 0, 4)
			if err := be.TunnelInForce(order[0], up[order[0]](t, be)); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 2, 2)
			away := toA
			if order[0] == "a" {
				away = toB
			}
			for _, p := range away {
				if got := v.judge(3, p); got != "discard" {
					t.Errorf("%+v of the peer that is away meets %q", p, got)
				}
			}
			if err := be.TunnelInForce(order[1], up[order[1]](t, be)); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 4, 0)
		})
	}
}

// METHOD: commits while the tunnel is away: one that changes the rank and the networks, one
// that is refused, and one that deletes the peer. The new hold is in before the old one goes.
func TestHoldFollowsTheCommit(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	b := standInBackend(v)
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
		t.Fatal(err)
	}
	v.neverClear(3, standInProtected)
	atRank := func(rank int) int {
		return v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool { return isHoldEntry(e) && e.Priority == vppPriority(rank) })
	}
	hold := func(peers ...HeldPeer) {
		t.Helper()
		if _, err := b.HoldTunnels(peers, nil); err != nil {
			t.Fatal(err)
		}
	}

	hold() // The commit deletes the peer and is refused, so the peer comes back.
	hold(branch)
	b.SettleOldRules()
	if atRank(2000) != 2 {
		t.Errorf("after a refused commit %d holds are left, want 2", atRank(2000))
	}

	changed := standInPeer(t, "branch", "203.0.113.5", 700, "10.0.0.0/8", "10.0.0.0/8")
	hold(changed)
	if atRank(2000) != 2 || atRank(700) != 2 {
		t.Errorf("before the commit is accepted there are %d old and %d new holds, want both", atRank(2000), atRank(700))
	}
	b.SettleOldRules()
	requireSettled(t, v, 3, 0, 2)
	if atRank(700) != 2 {
		t.Error("the hold does not have the new rank")
	}

	v.check = nil
	hold()
	b.SettleOldRules()
	requireSettled(t, v, 3, 0, 0)
}

// METHOD: the engine ends before the old rules are settled, and while an SPD of somebody else
// stops the takeover.
func TestCloseRemovesTheOldRules(t *testing.T) {
	for name, beside := range map[string]bool{"not settled": false, "a conflict": true} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			leaveBehind(t, v, SPActionDiscard, 2000)
			if beside {
				v.spds = append(v.spds, 7)
				v.bound[9] = 7
			}
			b := standInBackend(v)
			bindErr, _ := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
			if (bindErr != nil) != beside {
				t.Fatalf("bind: %v", bindErr)
			}
			if err := b.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
			if slices.Contains(v.spds, VPPSPDID) || len(v.sas) != 0 {
				t.Errorf("VPP holds the SPDs %v and %d SAs", v.spds, len(v.sas))
			}
			if beside && v.bound[9] != 7 {
				t.Error("the SPD of somebody else lost its interface")
			}
		})
	}
}

// VALIDATES: emptying vpn ipsec via SetPolicyInterface(""), HoldTunnels(nil, nil),
// SettleOldRules(), and ReleaseOldInterfaces() while takeover was blocked on a
// foreign SPD removes VPPSPDID and its old SAs without touching the foreign SPD.
// PREVENTS: VPPSPDID staying orphaned in VPP when vpn ipsec is deleted while waiting
// on a takeover conflict.
func TestClearPolicyInterfaceRemovesOrphanedVPPSPDWhenTakeoverWaits(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	v.spds = append(v.spds, 7)
	v.bound[9] = 7

	b := standInBackend(v)
	bindErr, _ := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
	if bindErr == nil {
		t.Fatal("bind succeeded despite conflict with foreign SPD 7")
	}
	if b.spdID != 0 {
		t.Fatalf("b.spdID = %d, want 0 while blocked by foreign SPD", b.spdID)
	}

	if err := b.SetPolicyInterface(""); err != nil {
		t.Fatalf("SetPolicyInterface(\"\"): %v", err)
	}
	if _, err := b.HoldTunnels(nil, nil); err != nil {
		t.Fatalf("HoldTunnels(nil, nil): %v", err)
	}
	if outcome := b.SettleOldRules(); outcome.TryAgain() {
		t.Fatalf("SettleOldRules incomplete: %+v", outcome)
	}
	if err := b.ReleaseOldInterfaces(); err != nil {
		t.Fatalf("ReleaseOldInterfaces: %v", err)
	}

	if slices.Contains(v.spds, VPPSPDID) || len(v.sas) != 0 {
		t.Errorf("VPP still holds SPDs %v and %d SAs after empty-config cleanup", v.spds, len(v.sas))
	}
	if !slices.Contains(v.spds, 7) || v.bound[9] != 7 {
		t.Errorf("foreign SPD 7 was altered: spds=%v bound=%v", v.spds, v.bound)
	}
}

// METHOD: ze loses VPP and finds the same one again without a proof of it. Its tunnel and a
// hold go back in, and the earlier copies go.
func TestReplayTakesItsOwnRulesOver(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	b := standInBackend(v)
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
		t.Fatal(err)
	}
	standInTunnel(t, b, "198.51.100.2", 0x900, 1000, "10.1.0.0/24", "10.3.0.0/24")
	v.neverClear(3, standInProtected)
	b.openChannel = func() (api.Channel, error) { return v, nil }
	b.onDataplaneRestored()

	requireSettled(t, v, 3, 2, 2)
	if len(v.sas) != 2 {
		t.Errorf("VPP holds %d SAs, want the two of the live tunnel", len(v.sas))
	}
	if b.old != nil {
		t.Error("something old is left after a complete replay")
	}
	// The traffic of that peer now follows `unmatched bypass`, as the tunnel carries none of it.
	v.check = nil
	if err := b.TunnelInForce("branch", nil); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 3, 2, 0)
}

// VALIDATES: a ze that loses VPP before its takeover is settled starts the takeover again.
// PREVENTS: the old tunnel entries removed by the replay, with no hold in their place.
// METHOD: the connection is lost after the bind, after a refused hold, and between the holds
// and the settlement. VPP comes back without a proof that it is the same process.
func TestLostConnectionStartsTheTakeoverAgain(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 500, "10.1.0.0/24", "10.2.0.0/24")
	for name, until := range map[string]func(*testing.T, *standInVPP, *vppBackend, SPParams){
		"after the bind": func(*testing.T, *standInVPP, *vppBackend, SPParams) {},
		"after a refused hold": func(t *testing.T, v *standInVPP, b *vppBackend, _ SPParams) {
			v.refuses = func(msg api.Message) int32 {
				if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && m.IsAdd && isHoldEntry(&m.Entry) {
					return -1
				}
				return 0
			}
			if _, err := b.HoldTunnels([]HeldPeer{branch}, nil); !errors.Is(err, ErrTakeoverWaits) {
				t.Fatalf("the refused hold answers %v", err)
			}
			v.refuses = nil
		},
		"after the holds": func(t *testing.T, _ *standInVPP, b *vppBackend, ping SPParams) {
			if _, err := b.HoldTunnels([]HeldPeer{branch}, nil); err != nil {
				t.Fatal(err)
			}
			if err := b.InstallPolicy(ping); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			leaveBehind(t, v, SPActionBypass, 2000)
			v.neverClear(3, standInProtected)
			ping := standInOperator(t, 1000, "0.0.0.0/0", "0.0.0.0/0", 1)
			b := standInBackend(v)
			if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionBypass), true); bindErr != nil || finalsErr != nil {
				t.Fatalf("bind: %v, %v", bindErr, finalsErr)
			}
			until(t, v, b, ping)

			b.openChannel = func() (api.Channel, error) { return v, nil }
			b.onDataplaneRestored()
			if got := v.count(isTunnelEntry); got != 2 {
				t.Errorf("after VPP came back %d old tunnel entries are left, want both until the holds are in", got)
			}

			if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}, ping); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 0, 2)
			if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool { return e.Priority == vppPriority(1000) }); got != 1 {
				t.Errorf("the operator entry is there %d times, want once", got)
			}
		})
	}
}

// VALIDATES: each hold is decided by what VPP lists, and not by what Ze remembers.
// PREVENTS: an old tunnel entry removed for a hold that VPP took out late, and a hold that
// nobody knows of.
// METHOD: VPP carries requests out and their answers are lost: the add of the second hold
// alone, and everything from it on, with the undo of the first hold and the list after it.
func TestHoldIsDecidedByWhatVPPLists(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	isSecondHold := func(msg api.Message) bool {
		m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
		return ok && m.IsAdd && isHoldEntry(&m.Entry) && !m.Entry.IsOutbound
	}
	for name, onward := range map[string]bool{"the add alone": false, "the undo and the list too": true} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			leaveBehind(t, v, SPActionBypass, 2000)
			entries := len(v.entries)
			v.neverClear(3, standInProtected)
			lost := false
			v.loses = func(msg api.Message) bool {
				if isSecondHold(msg) {
					lost = onward
					return true
				}
				return lost
			}
			v.silent = func(msg api.Message) bool {
				_, ok := msg.(*ipsec.IpsecSpdDump)
				return ok && lost
			}
			b := standInBackend(v)
			if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); !errors.Is(err, ErrTakeoverWaits) {
				t.Fatalf("the hold without an answer gives %v, want a takeover that waits", err)
			}
			if len(v.entries) != entries {
				t.Errorf("after the undo VPP holds %d entries, want the %d old ones", len(v.entries), entries)
			}

			v.loses, v.silent = nil, nil
			if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 0, 2)
		})
	}
}

// VALIDATES: an operator entry that drops, and that the configuration still has, stays what it
// is. One that the configuration has no more can have been a hold, and becomes one.
// PREVENTS: a hold for a peer that never had a tunnel, before the entry that lets a person in.
// METHOD: a peer with every network whose tunnel was never up, a bypass for TCP behind it, and
// an entry that drops the rest.
func TestConfiguredDropIsNoHold(t *testing.T) {
	hq := standInPeer(t, "hq", "198.51.100.1", 2000, "0.0.0.0/0", "0.0.0.0/0")
	admin := standInPacket{out: true, src: "192.0.2.1", dst: "203.0.113.9", proto: 6}
	for name, tt := range map[string]struct {
		kept  bool
		holds int
		admin string
	}{
		"still configured": {kept: true, admin: "bypass"},
		"deleted":          {holds: 1, admin: "discard"},
	} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			ssh, drop := standInOperator(t, 2500, "0.0.0.0/0", "0.0.0.0/0", 6), standInDrop(t)
			if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{hq}, ssh, drop); err != nil {
				t.Fatalf("the first ze: %v", err)
			}
			operator := []SPParams{ssh}
			if tt.kept {
				operator = append(operator, drop)
			}
			if _, err := standInStart(t, standInBackend(v), "wan0", SPActionDiscard, []HeldPeer{hq}, operator...); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, 3, 0, tt.holds)
			if got := v.judge(3, admin); got != tt.admin {
				t.Errorf("the packet of the person meets %q, want %q", got, tt.admin)
			}
			drops := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool { return e.Priority == vppPriority(standInDropOrder) })
			if (drops == 1) != tt.kept {
				t.Errorf("the operator entry that drops is there %d times", drops)
			}
		})
	}
}

// VALIDATES: a takeover waits again when VPP refuses a hold after a commit that was refused.
// PREVENTS: a refusal that the engine takes for a small one, and goes on to remove the old
// tunnel entries.
// METHOD: the holds of a commit with another rank go in, and that commit is then refused by
// somebody else. VPP refuses the holds of the running configuration.
func TestRefusedHoldAfterARefusedCommitWaits(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	v.neverClear(3, standInProtected)
	b := standInBackend(v)
	if bindErr, finalsErr := b.BindPolicyInterface("wan0", testFinals(t, SPActionBypass), true); bindErr != nil || finalsErr != nil {
		t.Fatalf("bind: %v, %v", bindErr, finalsErr)
	}
	if _, err := b.HoldTunnels([]HeldPeer{standInPeer(t, "branch", "198.51.100.1", 700, "10.1.0.0/24", "10.2.0.0/24")}, nil); err != nil {
		t.Fatal(err)
	}

	running := standInPeer(t, "branch", "198.51.100.1", 500, "10.1.0.0/24", "10.2.0.0/24")
	v.refuses = func(msg api.Message) int32 {
		if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && m.IsAdd && isHoldEntry(&m.Entry) {
			return -1
		}
		return 0
	}
	if _, err := b.HoldTunnels([]HeldPeer{running}, nil); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("the refused hold answers %v, want a takeover that waits", err)
	}
	ping := standInOperator(t, 600, "0.0.0.0/0", "0.0.0.0/0", 1)
	if err := b.InstallPolicy(ping); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("an operator entry without the holds answers %v", err)
	}

	v.refuses = nil
	if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{running}, ping); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 3, 0, 2)
}

// VALIDATES: an SA of this ze keeps its number, also when an old SA had the same one.
// PREVENTS: the SA of a new tunnel deleted as an old one.
// METHOD: VPP deletes the old SAs, and no answer confirms it. The next SA gets the first
// number again, and the settlement is tried once more.
func TestLiveSAIsNotDeletedAsAnOldOne(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	lost := false
	v.loses = func(msg api.Message) bool {
		if m, ok := msg.(*ipsec.IpsecSadEntryAddDelV3); ok && !m.IsAdd {
			lost = true
		}
		return lost
	}
	v.silent = func(api.Message) bool { return lost }
	b := standInBackend(v)
	outcome, err := standInStart(t, b, "wan0", SPActionDiscard, nil)
	if err != nil || len(outcome.Refused) != 2 || len(v.sas) != 0 {
		t.Fatalf("%v: %+v, and VPP holds %d SAs, want two unconfirmed deletes", err, outcome, len(v.sas))
	}

	v.loses, v.silent = nil, nil
	if err := b.InstallSA(testSA(0x500, "198.51.100.1", "192.0.2.1", SADirIn)); err != nil {
		t.Fatal(err)
	}
	if v.sas[VPPSADIDFirst] == nil {
		t.Fatalf("VPP holds the SAs %v, so the new one did not get the number of an old one", v.sas)
	}
	if outcome = b.SettleOldRules(); outcome.TryAgain() {
		t.Errorf("the next settlement answers %+v", outcome)
	}
	if v.sas[VPPSADIDFirst] == nil {
		t.Error("the settlement deleted the SA of this ze")
	}
}

// VALIDATES: a refusal names the interface and says only what Ze knows.
// PREVENTS: a message about an earlier ze where there was none, and one without an interface.
// METHOD: VPP does not answer at the first start of all, and after a connection that this ze
// lost.
func TestWaitingTakeoverSaysWhatZeKnows(t *testing.T) {
	v := newStandInVPP(t)
	noAnswer := func(msg api.Message) bool { _, ok := msg.(*ipsec.IpsecSpdsDump); return ok }
	b := standInBackend(v)
	requireText := func(when string, err error) {
		t.Helper()
		if !errors.Is(err, ErrTakeoverWaits) {
			t.Fatalf("%s: %v, want a takeover that waits", when, err)
		}
		if text := err.Error(); !strings.Contains(text, `"wan0"`) || strings.Contains(text, "earlier ze") {
			t.Errorf("%s the error is %q", when, text)
		}
	}
	v.silent = noAnswer
	bindErr, _ := b.BindPolicyInterface("wan0", testFinals(t, SPActionDiscard), true)
	requireText("at the first start", bindErr)

	v.silent = nil
	if _, err := standInStart(t, b, "wan0", SPActionDiscard, nil); err != nil {
		t.Fatal(err)
	}
	v.silent = noAnswer
	b.openChannel = func() (api.Channel, error) { return v, nil }
	_, err := b.onDataplaneRestoredLocked()
	requireText("after the lost connection", err)
}

// standInMove is a ze whose rules are on "wan0", with the hold of one peer, and that is told to
// move to "wan1". Each interface has its own address.
func standInMove(t *testing.T, peer HeldPeer) (*standInVPP, *vppBackend) {
	t.Helper()
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionBypass, 2000)
	b := standInBackend(v)
	b.resolveInterfaceAddrs = func(name string) ([]netip.Addr, error) {
		if name == "wan1" {
			return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
	}
	if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{peer}); err != nil {
		t.Fatal(err)
	}
	return v, b
}

// VALIDATES: a commit that moves the interface and is refused changes nothing on the interface
// of before, at no message.
// PREVENTS: a WAN interface without rules between the move and its undo.
// METHOD: VPP refuses the commit at the bind, at a hold and at an operator entry. The undo is
// that of the engine. The stand-in judges a protected packet on the old interface after each
// change.
func TestRefusedMoveKeepsTheOldInterfaceJudged(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	changed := standInPeer(t, "branch", "198.51.100.1", 700, "10.1.0.0/24", "10.2.0.0/24")
	ping := standInOperator(t, 3000, "0.0.0.0/0", "0.0.0.0/0", 1)
	for name, refuses := range map[string]func(api.Message) bool{
		"at the bind": isSPDBind,
		"at a hold": func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && m.IsAdd && isHoldEntry(&m.Entry) && !m.Entry.IsOutbound
		},
		"at an operator entry": func(msg api.Message) bool {
			m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && m.IsAdd && m.Entry.Priority == vppPriority(3000)
		},
	} {
		t.Run(name, func(t *testing.T) {
			v, b := standInMove(t, branch)
			v.neverClear(3, standInProtected)
			v.refuses = func(msg api.Message) int32 {
				if refuses(msg) {
					return -1
				}
				return 0
			}
			commit := func() error {
				if bindErr, finalsErr := b.BindPolicyInterface("wan1", testFinals(t, SPActionBypass), false); bindErr != nil || finalsErr != nil {
					return errors.Join(bindErr, finalsErr)
				}
				if _, err := b.HoldTunnels([]HeldPeer{changed}, []SPParams{ping}); err != nil {
					return err
				}
				return b.InstallPolicy(ping)
			}
			if err := commit(); err == nil {
				t.Fatal("the commit was accepted")
			}

			v.refuses = nil
			if _, err := standInStart(t, b, "wan0", SPActionBypass, []HeldPeer{branch}); err != nil {
				t.Fatalf("the undo: %v", err)
			}
			requireSettled(t, v, 3, 0, 2)
			if got := len(b.ikeBypass[netip.MustParseAddr("203.0.113.1")]); got != 0 {
				t.Errorf("%d IKE entries of the refused interface are left", got)
			}
		})
	}
}

// VALIDATES: an accepted move releases the old interface in a step of its own, with the IKE
// entries of its address, and a refused release can be tried again.
// PREVENTS: an interface that is released while its commit can still be refused, and one that
// stays bound for ever.
// METHOD: move, follow an address event, and release three times. VPP refuses the unbind, then
// the removal of an IKE entry, and then nothing.
func TestAcceptedMoveReleasesTheOldInterface(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	oldAddress := netip.MustParseAddr("192.0.2.1")
	v, b := standInMove(t, branch)
	v.neverClear(3, standInProtected)
	if bindErr, finalsErr := b.BindPolicyInterface("wan1", testFinals(t, SPActionBypass), false); bindErr != nil || finalsErr != nil {
		t.Fatalf("the move: %v, %v", bindErr, finalsErr)
	}
	if _, err := b.HoldTunnels([]HeldPeer{branch}, nil); err != nil {
		t.Fatal(err)
	}
	b.SettleOldRules()
	if err := b.SetPolicyInterface("wan1"); err != nil {
		t.Fatal(err)
	}
	if len(v.bound) != 2 || len(b.ikeBypass[oldAddress]) == 0 {
		t.Fatalf("before the release the bindings are %v, with %d IKE entries of the old address, want both interfaces whole", v.bound, len(b.ikeBypass[oldAddress]))
	}

	v.refuses = func(msg api.Message) int32 {
		if isBindingChange(msg) {
			return -1
		}
		return 0
	}
	if err := b.ReleaseOldInterfaces(); err == nil || len(v.bound) != 2 || len(b.ikeBypass[oldAddress]) == 0 {
		t.Errorf("the refused release answers %v, with the bindings %v", err, v.bound)
	}

	v.check = nil
	v.refuses = func(msg api.Message) int32 {
		if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && !m.IsAdd && m.Entry.Priority == vppIKEBypassPriority {
			return -1
		}
		return 0
	}
	if err := b.ReleaseOldInterfaces(); err == nil || len(b.ikeBypass[oldAddress]) == 0 {
		t.Errorf("the refused removal of the IKE entries answers %v", err)
	}

	v.refuses = nil
	if err := b.ReleaseOldInterfaces(); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 4, 0, 2)
	if len(b.ikeBypass[oldAddress]) != 0 || len(b.ikeBypass[netip.MustParseAddr("203.0.113.1")]) == 0 {
		t.Errorf("after the release Ze holds the IKE entries %v", b.ikeBypass)
	}
}

// VALIDATES: a replay in the middle of a commit releases no interface.
// PREVENTS: the interface of before without rules, when the commit is refused after VPP was lost.
// METHOD: ze loses VPP and finds the same one again after the move and before the release.
func TestReplayReleasesNoInterface(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	v, b := standInMove(t, branch)
	v.neverClear(3, standInProtected)
	if bindErr, finalsErr := b.BindPolicyInterface("wan1", testFinals(t, SPActionBypass), false); bindErr != nil || finalsErr != nil {
		t.Fatalf("the move: %v, %v", bindErr, finalsErr)
	}
	b.openChannel = func() (api.Channel, error) { return v, nil }
	b.onDataplaneRestored()
	if len(v.bound) != 2 {
		t.Errorf("after the replay the bindings are %v, want both", v.bound)
	}
	v.check = nil
	if err := b.ReleaseOldInterfaces(); err != nil {
		t.Fatal(err)
	}
	requireSettled(t, v, 4, 0, 2)
}

// VALIDATES: a ze that finds two bound interfaces keeps the rules on both until it has taken
// them over, and then releases the one that the configuration does not name.
// PREVENTS: a protected packet in the clear on the other one before the holds are in.
// METHOD: ze is killed between the move and the release. The next one is configured for the
// new interface, and for the old one. The stand-in judges on the one that is left.
func TestKilledMoveLeavesTwoInterfaces(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	for name, tt := range map[string]struct{ kept, left uint32 }{"wan1": {kept: 4, left: 3}, "wan0": {kept: 3, left: 4}} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			leaveBehind(t, v, SPActionBypass, 2000)
			v.bound[4] = VPPSPDID
			v.neverClear(tt.left, standInProtected)

			b := standInBackend(v)
			if bindErr, finalsErr := b.BindPolicyInterface(name, testFinals(t, SPActionBypass), true); bindErr != nil || finalsErr != nil {
				t.Fatalf("bind: %v, %v", bindErr, finalsErr)
			}
			if _, err := b.HoldTunnels([]HeldPeer{branch}, nil); err != nil {
				t.Fatal(err)
			}
			b.SettleOldRules()
			if len(v.bound) != 2 {
				t.Errorf("before the release the bindings are %v, want both", v.bound)
			}
			v.check = nil
			if err := b.ReleaseOldInterfaces(); err != nil {
				t.Fatal(err)
			}
			requireSettled(t, v, tt.kept, 0, 2)
		})
	}
}

// VALIDATES: the backend names each hold by its peer and its networks while it waits, and one
// that VPP did not remove after the tunnel came back, with the command that removes it.
// PREVENTS: traffic that is dropped and that nobody reports.
// METHOD: a takeover with one tunnel away. The tunnel comes back while VPP refuses to remove
// the holds, and VPP accepts the next try.
func TestHoldsAreNamed(t *testing.T) {
	v := newStandInVPP(t)
	leaveBehind(t, v, SPActionDiscard, 2000)
	b := standInBackend(v)
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	if _, err := standInStart(t, b, "wan0", SPActionDiscard, []HeldPeer{branch}); err != nil {
		t.Fatal(err)
	}
	waiting, left := b.Holds()
	if len(waiting) != 2 || len(left) != 0 {
		t.Fatalf("%d holds wait and %v are left, want the two of the tunnel", len(waiting), left)
	}
	for i := range branch.Policies {
		named := false
		for j := range waiting {
			if waiting[j].Peer == "branch" && PolicySelectorsEqual(waiting[j].Policy, branch.Policies[i]) {
				named = true
			}
		}
		if !named {
			t.Errorf("no hold of branch has its selector %d", i)
		}
	}

	v.refuses = func(msg api.Message) int32 {
		if m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok && !m.IsAdd && isHoldEntry(&m.Entry) {
			return -1
		}
		return 0
	}
	tunnel := standInTunnel(t, b, "198.51.100.1", 0x500, 2000, "10.1.0.0/24", "10.2.0.0/24")
	if err := b.TunnelInForce("branch", tunnel); err == nil {
		t.Error("the refused removal answers nothing")
	}
	waiting, left = b.Holds()
	if len(waiting) != 0 || len(left) != 2 {
		t.Fatalf("after the tunnel is back %d holds wait and %v are left, want the two that VPP kept", len(waiting), left)
	}
	for _, rule := range left {
		if !strings.Contains(rule.Problem, "peer branch") || !strings.HasPrefix(rule.Fix, "vppctl ipsec policy del spd") {
			t.Errorf("the hold that is left reads %v", rule)
		}
	}

	v.refuses = nil
	b.SettleOldRules()
	if waiting, left = b.Holds(); len(waiting) != 0 || len(left) != 0 {
		t.Errorf("after the next try %d holds wait and %v are left", len(waiting), left)
	}
}
