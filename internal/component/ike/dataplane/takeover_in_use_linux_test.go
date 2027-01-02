// Related: takeover_linux.go -- rulesInUseLocked, and the wait beside another Ze
// Related: leave_rules_linux.go -- LeaveOldRules
// Related: takeover_linux_test.go -- takeoverLab, the kernel with the rules of an earlier engine
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-2, AC-8 and AC-10, the part of the kernel
// backend: an engine beside a running one changes none of its rules, an engine that was never in
// service gives back what it found, and a stop takes out what could not be read before.
// PREVENTS: a second Ze whose start sends the traffic of the first one in the clear, a refused
// commit that locks the operator out, and a stop after which the router forwards nothing.

//go:build linux

package dataplane

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// holdRulesAs makes holder the process with the sign, and nil nobody, for one test.
func holdRulesAs(t *testing.T, holder *RulesHolder) {
	t.Helper()
	previous := takeoverRulesHolder
	t.Cleanup(func() { takeoverRulesHolder = previous })
	takeoverRulesHolder = func() (RulesHolder, bool) {
		if holder == nil {
			return RulesHolder{}, false
		}
		return *holder, true
	}
}

// METHOD: a Ze runs with a bypass, a tunnel, its SA and a final discard. A second one does every
// step of a start and of a stop. Then the first one ends, or the holder turns out to be no Ze.
func TestTakeoverWaitsBesideARunningZe(t *testing.T) {
	running := RulesHolder{PID: 812, Process: "ze", User: "ze", Trusted: true}
	stranger := RulesHolder{PID: 977, Process: "python3", User: "mallory"}
	for name, after := range map[string]*RulesHolder{"the other one ends": nil, "the holder is no ze": &stranger} {
		t.Run(name, func(t *testing.T) {
			fixture := newForwardDefaultFixture(t)
			fixture.current.fwd = xfrmDefaultBlock
			tunnel, letIn := tunnelTo(t, "stays", netStays), operatorTo(t, SPActionBypass, netBypass, 900)
			finals := finalCatchAll(SPActionDiscard)
			lab := newTakeoverLab(t, append([]SPParams{tunnel, letIn}, finals...)...)
			lab.sas = []netlink.XfrmState{{Src: tunnel.TunnelSrc, Dst: tunnel.TunnelDst, Proto: netlink.XFRM_PROTO_ESP,
				Mode: netlink.XFRM_MODE_TUNNEL, Reqid: int(tunnel.ReqID), Spi: 0x101}}
			holdRulesAs(t, &running)

			_, err := lab.backend.HoldTunnels(nil, nil)
			if !errors.Is(err, ErrTakeoverWaits) || !strings.Contains(err.Error(), "process 812 (ze) of user ze") {
				t.Fatalf("the takeover answers %v, want that it waits and names the other Ze", err)
			}
			if _, inUse := errors.AsType[*RulesInUseError](err); !inUse {
				t.Errorf("the engine cannot tell from %v whose the rules are", err)
			}
			mine := []SPParams{finalCatchAll(SPActionBypass)[0], operatorTo(t, SPActionDiscard, netBypass, 900), holdTo(t, "stays", netStays)}
			for i := range mine {
				if err := lab.backend.InstallPolicy(mine[i]); !errors.Is(err, ErrTakeoverWaits) {
					t.Errorf("entry %d answers %v, want that it waits", i, err)
				}
			}
			if _, err := lab.backend.ApplyForwardDefault(SPActionBypass); !errors.Is(err, ErrTakeoverWaits) {
				t.Errorf("the forwarding default answers %v", err)
			}
			if err := lab.backend.RemoveOldPasses(); !errors.Is(err, ErrTakeoverWaits) {
				t.Errorf("round 1 answers %v", err)
			}
			if outcome := lab.backend.SettleOldRules(); !outcome.Waiting {
				t.Errorf("the settlement answers %+v", outcome)
			}
			// The stop asks each final entry out, which the kernel would do by the selector alone.
			for i := range finals {
				if err := lab.backend.RemovePolicyParams(finals[i]); err != nil {
					t.Errorf("the final entry %d answers %v at the stop", i, err)
				}
			}
			if err := lab.backend.ReleaseForwardDefault(); err != nil {
				t.Error(err)
			}
			lab.wantEvents(t, "beside the other one")
			if len(fixture.writes) != 0 || len(lab.sas) != 1 {
				t.Errorf("the forwarding default was written %d times, and %d SAs are left", len(fixture.writes), len(lab.sas))
			}

			holdRulesAs(t, after)
			if !lab.hold(t) {
				t.Error("the next pass did not take the rules over")
			}
			if len(lab.sas) != 0 {
				t.Error("the next pass left the old SA")
			}
		})
	}
}

// METHOD: the goroutine of the sign has the name already, so the holder is this Ze.
func TestTakeoverDoesNotWaitForItself(t *testing.T) {
	lab := newTakeoverLab(t, tunnelTo(t, "stays", netStays))
	own := RulesHolder{PID: 812, Process: "ze", Trusted: true}
	holdRulesAs(t, &own)
	listener, err := listenOnFreeName(t)
	if err != nil {
		t.Fatal(err)
	}
	lab.backend.SignRules(newRulesSign(listener))
	if !lab.hold(t) {
		t.Error("the old rules were not taken over")
	}
}

// METHOD: two processes want the sign, with the real name. The first one has it and ends, and wants
// it back at the moment when the second one lists the rules.
func TestTakeoverTakesTheSignBeforeItLists(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := newTakeoverLab(t, tunnelTo(t, "stays", netStays))
	takeoverRulesHolder = findRulesHolder // newTakeoverLab restores what was there before.
	running, err := takeRulesSign(0)
	if err != nil {
		t.Fatal(err)
	}
	mine := newRulesSign(nil) // Without its goroutine, so that only the takeover can take the name.
	lab.backend.SignRules(mine)
	if _, err := lab.backend.HoldTunnels(nil, nil); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("beside the other engine the takeover answers %v, want that it waits", err)
	}
	running.Close()

	list := xfrmPolicyList
	var back error
	xfrmPolicyList = func(family int) ([]netlink.XfrmPolicy, error) {
		var again *RulesSign
		if again, back = takeRulesSign(0); again != nil {
			again.Close()
		}
		return list(family)
	}
	if !lab.hold(t) {
		t.Error("the old rules were not taken over")
	}
	if _, inUse := errors.AsType[*RulesInUseError](back); !inUse {
		t.Errorf("the first engine came back during the list and got %v, want that the name is in use: its new rules would count as old", back)
	}
	if listener := mine.listening(); listener != nil {
		listener.Close() //nolint:errcheck // the kernel frees the name with the descriptor
	}
}

// METHOD: an earlier engine leaves two tunnels, a bypass, a discard, another bypass and a final
// bypass. A first commit lacks one of the tunnels and the first bypass, turns the other two
// operator entries round, brings two of its own and a final discard, and is refused after the
// settlement and before the engine is in service.
func TestEngineNeverInServiceGivesBackWhatItFound(t *testing.T) {
	const netTurned, netNewDrop = "10.7.0.0/16", "10.8.0.0/16"
	fixture := newForwardDefaultFixture(t)
	old := append([]SPParams{
		tunnelTo(t, "stays", netStays), tunnelTo(t, "gone", netGone), operatorTo(t, SPActionBypass, netBypass, 900),
		operatorTo(t, SPActionDiscard, netDrop, 950), operatorTo(t, SPActionBypass, netTurned, 960),
	}, finalCatchAll(SPActionBypass)...)
	lab := newTakeoverLab(t, old...)
	operator := []SPParams{
		operatorTo(t, SPActionBypass, netDrop, 800), operatorTo(t, SPActionDiscard, netTurned, 810),
		operatorTo(t, SPActionBypass, netNew, 820), operatorTo(t, SPActionDiscard, netNewDrop, 830),
	}
	lab.hold(t, operator...)
	if _, err := lab.backend.ApplyForwardDefault(SPActionDiscard); err != nil {
		t.Fatal(err)
	}
	entries := slices.Concat(finalCatchAll(SPActionDiscard), operator)
	for i := range entries {
		lab.install(t, "the refused commit", &entries[i])
	}
	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	hold := holdTo(t, "stays", netStays)
	lab.install(t, "the refused commit", &hold)
	if outcome := lab.backend.SettleOldRules(); outcome.Entries != 2 {
		t.Fatalf("the settlement answers %+v, want that the tunnel and the bypass went, or the end proves nothing", outcome)
	}
	lab.events = nil

	if stays, err := lab.backend.LeaveOldRules(); err != nil || !stays {
		t.Fatalf("the end answers %t, %v, want that the old rules stay", stays, err)
	}
	if n := len(lab.events); n < 2 || lab.events[n-2] != "delete "+netNew || lab.events[n-1] != "delete "+netNewDrop {
		t.Errorf("the end did %q, want what passes to go before what drops, and both last", lab.events)
	}
	if slices.Index(lab.events, "put "+netBypass) < slices.Index(lab.events, "put "+netGone) {
		t.Errorf("the end did %q, want the old tunnel back before the old bypass", lab.events)
	}
	for i := range old {
		rows := lab.rowsOn(t, &old[i])
		if len(rows) != 1 || rows[0].Action != old[i].Action || rows[0].Priority != old[i].Priority {
			t.Errorf("the selector of the old entry to %s has %+v, want action %v at rank %d", old[i].Dst, rows, old[i].Action, old[i].Priority)
		}
	}
	lab.wantNone(t, "the end", &operator[2])
	lab.wantNone(t, "the end", &operator[3])
	// The stand-in keeps the index that the last writer asked for.
	indexes := make(map[int]bool, len(lab.kernel.policies))
	for key := range lab.kernel.policies {
		index := lab.kernel.policies[key].Index
		if !PolicyIndexIsZes(uint32(index)) || indexes[index] {
			t.Errorf("the index %d is none of Ze's, or is there twice, so the next engine would not find the rule", index)
		}
		indexes[index] = true
	}
	if fixture.current.fwd != xfrmDefaultAccept {
		t.Error("the kernel still blocks what it forwards, and before the commit it did not")
	}
	events := len(lab.events)
	if err := lab.backend.RemovePolicyParams(hold); err != nil || len(lab.events) != events {
		t.Errorf("a removal after the end answers %v, with the requests %q", err, lab.events[events:])
	}
}

// METHOD: the kernel lists its rules at the second try, and has none. The engine then ends before
// it is in service.
func TestNothingStaysWithoutOldRules(t *testing.T) {
	lab := newTakeoverLab(t)
	list := xfrmPolicyList
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) { return nil, unix.EIO }
	if _, err := lab.backend.HoldTunnels(nil, nil); !errors.Is(err, ErrTakeoverWaits) {
		t.Fatalf("the takeover answers %v", err)
	}
	xfrmPolicyList = list
	lab.hold(t)
	letIn := operatorTo(t, SPActionBypass, netNew, 900)
	lab.install(t, "the refused commit", &letIn)
	if stays, err := lab.backend.LeaveOldRules(); err != nil || stays {
		t.Errorf("the end answers %t, %v, want that no rule stays", stays, err)
	}
	lab.remove(t, "the end", &letIn)
	lab.wantNone(t, "the end", &letIn)
}

// METHOD: the kernel lists its rules for the first time at the stop. An earlier engine blocked the
// forwarding default, and no apply of this one could claim it.
func TestStopTakesOutWhatCouldNotBeReadBefore(t *testing.T) {
	fixture := newForwardDefaultFixture(t)
	fixture.current.fwd = xfrmDefaultBlock
	lab := newTakeoverLab(t, append([]SPParams{tunnelTo(t, "gone", netGone)}, finalCatchAll(SPActionDiscard)...)...)
	list := xfrmPolicyList
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) { return nil, unix.EIO }
	if _, err := lab.backend.HoldTunnels(nil, nil); !errors.Is(err, ErrTakeoverWaits) {
		t.Fatalf("the takeover answers %v", err)
	}
	xfrmPolicyList = list

	if !lab.hold(t) {
		t.Fatal("the old rules were not found")
	}
	if outcome := lab.backend.SettleOldRules(); outcome.TryAgain() || len(lab.kernel.policies) != 0 {
		t.Errorf("the settlement answers %+v, and %d rules are left", outcome, len(lab.kernel.policies))
	}
	if err := lab.backend.ReleaseForwardDefault(); err != nil {
		t.Fatal(err)
	}
	if fixture.current.fwd != xfrmDefaultAccept {
		t.Error("after the stop the kernel still drops what it forwards")
	}
}
