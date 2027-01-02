// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-5 and AC-9, the part of the VPP backend:
// after LeaveRules VPP keeps the SPD on its interface, each entry and each SA, and the next ze
// takes them over.
// PREVENTS: an interface that VPP does not judge between two engines, and a tunnel entry whose
// SA goes, which VPP takes out with it.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"maps"
	"net"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

// METHOD: an engine with a tunnel ends: each tunnel entry, its SAs, an operator entry and a final
// entry are asked out, and the backend closes. VPP must get no change at all. Then the next
// backend starts beside what is left.
func TestVPPRulesStayAfterLeaveRules(t *testing.T) {
	v := newStandInVPP(t)
	b := standInBackend(v)
	operator := standInOperator(t, 3000, "0.0.0.0/0", "0.0.0.0/0", 1)
	if _, err := standInStart(t, b, "wan0", SPActionBypass, nil, operator); err != nil {
		t.Fatal(err)
	}
	tunnel := standInTunnel(t, b, "198.51.100.1", 0x100, 2000, "10.1.0.0/24", "10.2.0.0/24")
	entries, sas, bound := slices.Clone(v.entries), len(v.sas), maps.Clone(v.bound)
	if len(entries) == 0 || sas != 2 {
		t.Fatalf("VPP holds %d entries and %d SAs, so the end proves nothing", len(entries), sas)
	}
	v.changes = nil

	b.LeaveRules()
	asked := append(slices.Clone(tunnel), operator)
	asked = append(asked, testFinals(t, SPActionBypass)...)
	for i := range asked {
		if err := b.RemovePolicyParams(asked[i]); err != nil {
			t.Errorf("entry %d: %v", i, err)
		}
	}
	for far, spi := range map[string]uint32{"192.0.2.1": 0x100, "198.51.100.1": 0x101} {
		if err := b.RemoveSA(spi, net.ParseIP(far), ProtoESP); err != nil {
			t.Errorf("the SA to %s: %v", far, err)
		}
	}
	if err := b.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if len(v.changes) != 0 {
		t.Errorf("VPP got %d changes, want none: %T", len(v.changes), v.changes[0])
	}
	if !slices.Equal(v.entries, entries) || len(v.sas) != sas || !maps.Equal(v.bound, bound) {
		t.Errorf("VPP holds %d entries, %d SAs and the bindings %v, want %d, %d and %v",
			len(v.entries), len(v.sas), v.bound, len(entries), sas, bound)
	}
	if got := v.judge(3, standInProtected[0]); got != "protect" {
		t.Errorf("without an engine the traffic of the tunnel meets %q", got)
	}

	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	v.neverClear(3, standInProtected)
	next := standInBackend(v)
	if _, err := standInStart(t, next, "wan0", SPActionBypass, []HeldPeer{branch}, operator); err != nil {
		t.Fatalf("the next ze: %v", err)
	}
	requireSettled(t, v, 3, 0, 2)
}

// VALIDATES: AC-10 beside old rules: an engine that was never in service gives back each rule that
// it found and takes its own new ones out, and the old tunnel is still dropped.
// PREVENTS: a refused first commit whose final discard locks the operator out, or after which the
// traffic of a tunnel that the commit lacked leaves in the clear.
// METHOD: a killed ze leaves a tunnel, an operator bypass and a final bypass. The next one brings a
// final discard, an operator entry of its own and a discard on the selector of the old bypass,
// once with the peer of the tunnel and once without, and ends before it was in service.
func TestVPPNeverInServiceGivesBackWhatItFound(t *testing.T) {
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	for name, peers := range map[string][]HeldPeer{"with the old tunnel": {branch}, "without it": nil} {
		t.Run(name, func(t *testing.T) {
			v := newStandInVPP(t)
			oldLetIn := standInOperator(t, 800, "192.0.2.0/24", "203.0.113.0/24", 17)
			leaveBehind(t, v, SPActionBypass, 2000, oldLetIn)
			b := standInBackend(v)
			letIn := standInOperator(t, 900, "192.0.2.0/24", "203.0.113.0/24", 6)
			shut := oldLetIn
			shut.Action, shut.Priority = SPActionDiscard, standInDropOrder
			if _, err := standInStart(t, b, "wan0", SPActionDiscard, peers, letIn, shut); err != nil {
				t.Fatal(err)
			}
			at := func(order int) int {
				return v.count(func(entry *ipsec_types.IpsecSpdEntryV2) bool { return entry.Priority == vppPriority(order) })
			}
			if at(letIn.Priority) != 1 || at(oldLetIn.Priority) != 0 || v.count(isTunnelEntry) != 0 {
				t.Fatal("the start did not replace the old rules, so the end proves nothing")
			}

			v.neverClear(3, standInProtected)
			if stays, err := b.LeaveOldRules(); err != nil || !stays {
				t.Fatalf("the end answers %t, %v, want that the old rules stay", stays, err)
			}
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			if got := at(letIn.Priority) + at(shut.Priority); got != 0 {
				t.Errorf("%d operator entries of the refused commit are left", got)
			}
			if got := at(oldLetIn.Priority); got != 1 {
				t.Errorf("VPP holds %d times the bypass of before, want it back once", got)
			}
			discards := v.count(func(entry *ipsec_types.IpsecSpdEntryV2) bool {
				return isVPPFinalEntry(entry) && entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD
			})
			if finals := v.count(isVPPFinalEntry); finals != 4 || discards != 0 {
				t.Errorf("VPP holds %d final entries, %d of them discard, want the 4 with bypass of before", finals, discards)
			}
			if got := v.count(isHoldEntry); got != 2 || v.bound[3] != VPPSPDID {
				t.Errorf("VPP drops in %d entries with the bindings %v, want one for each direction of the old tunnel, on wan0", got, v.bound)
			}
		})
	}
}

// METHOD: VPP gives no answer at the start, and a later try finds no SPD of an earlier ze. The
// engine puts its rules in, and ends before it was in service.
func TestVPPNothingStaysWithoutAnOldSPD(t *testing.T) {
	v := newStandInVPP(t)
	b := standInBackend(v)
	v.silent = func(msg api.Message) bool { _, ok := msg.(*ipsec.IpsecSpdsDump); return ok }
	if _, err := standInStart(t, b, "wan0", SPActionDiscard, nil); !errors.Is(err, ErrTakeoverWaits) {
		t.Fatalf("the start answers %v, want that the takeover waits", err)
	}
	v.silent = nil
	if _, err := standInStart(t, b, "wan0", SPActionDiscard, nil); err != nil {
		t.Fatal(err)
	}
	if v.count(isVPPFinalEntry) == 0 {
		t.Fatal("no rule is in, so the end proves nothing")
	}
	if stays, err := b.LeaveOldRules(); err != nil || stays {
		t.Errorf("the end answers %t, %v, want that no rule stays", stays, err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if len(v.entries) != 0 || len(v.bound) != 0 {
		t.Errorf("VPP holds %d entries of the refused commit, with the bindings %v", len(v.entries), v.bound)
	}
}

// METHOD: Ze ends its VPP when it stops, so no rule has to go before.
func TestVPPRulesStayAtAStop(t *testing.T) {
	if !(&vppBackend{}).StopLeavesRules() {
		t.Error("a stop takes the rules out of a VPP that runs for another moment")
	}
}

// VALIDATES: LeaveOldRules restores missing old entries first, re-binds b.found.bound
// BEFORE unbinding any newly bound interface, and removes new entries last, so
// VPPSPDID is never bound to 0 interfaces even when the new engine moved to another
// interface and unbound the old one.
// PREVENTS: a cleartext window or 0-interface bound SPD after a failed startup that
// moved to a new WAN interface.
func TestVPPLeaveOldRulesRebindsFoundInterfacesWithoutZeroBoundWindow(t *testing.T) {
	v := newStandInVPP(t)
	oldLetIn := standInOperator(t, 800, "192.0.2.0/24", "203.0.113.0/24", 17)
	leaveBehind(t, v, SPActionBypass, 2000, oldLetIn)

	b := standInBackend(v)
	branch := standInPeer(t, "branch", "198.51.100.1", 2000, "10.1.0.0/24", "10.2.0.0/24")
	if _, err := standInStart(t, b, "wan1", SPActionDiscard, []HeldPeer{branch}); err != nil {
		t.Fatalf("standInStart(wan1): %v", err)
	}
	if len(v.bound) != 1 || v.bound[4] != VPPSPDID {
		t.Fatalf("before LeaveOldRules bindings = %v, want {4: %d}", v.bound, VPPSPDID)
	}

	v.changes = nil
	v.check = func() {
		if len(v.bound) == 0 {
			t.Errorf("VPPSPDID left bound to 0 interfaces after change %d (%T)", len(v.changes), v.changes[len(v.changes)-1])
		}
	}

	stays, err := b.LeaveOldRules()
	if err != nil || !stays {
		t.Fatalf("LeaveOldRules() = (%v, %v), want (true, nil)", stays, err)
	}
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(v.bound) != 1 || v.bound[3] != VPPSPDID {
		t.Errorf("after LeaveOldRules bindings = %v, want {3: %d}", v.bound, VPPSPDID)
	}
	rebindPos, unbindPos, firstBypassRestore, firstNewRemove := -1, -1, -1, -1
	for i, msg := range v.changes {
		switch m := msg.(type) {
		case *ipsec.IpsecInterfaceAddDelSpd:
			if m.IsAdd && m.SwIfIndex == 3 {
				rebindPos = i
			}
			if !m.IsAdd && m.SwIfIndex == 4 {
				unbindPos = i
			}
		case *ipsec.IpsecSpdEntryAddDelV2:
			if m.IsAdd && firstBypassRestore < 0 {
				firstBypassRestore = i
			}
			if !m.IsAdd && firstNewRemove < 0 {
				firstNewRemove = i
			}
		}
	}
	if rebindPos < 0 || unbindPos < 0 || rebindPos >= unbindPos {
		t.Errorf("rebindPos=%d unbindPos=%d, want rebind(3) before unbind(4)", rebindPos, unbindPos)
	}
	if firstBypassRestore >= 0 && firstBypassRestore >= rebindPos {
		t.Errorf("firstBypassRestore=%d >= rebindPos=%d, want old entries restored before rebind", firstBypassRestore, rebindPos)
	}
	if firstNewRemove >= 0 && firstNewRemove <= unbindPos {
		t.Errorf("firstNewRemove=%d <= unbindPos=%d, want new entries removed after unbind", firstNewRemove, unbindPos)
	}
	if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool {
		return isVPPFinalEntry(e) && e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS
	}); got != 4 {
		t.Errorf("restored old BYPASS final entries = %d, want 4", got)
	}
	if got := v.count(func(e *ipsec_types.IpsecSpdEntryV2) bool {
		return isVPPFinalEntry(e) && e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD
	}); got != 0 {
		t.Errorf("surviving new DISCARD final entries = %d, want 0", got)
	}
	if got := v.count(isHoldEntry); got != 2 {
		t.Errorf("surviving tunnel holds = %d, want 2", got)
	}
}
