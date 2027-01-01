// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-4, AC-10 and AC-11, what the operator reads:
// a takeover that waits, a rule that VPP did not remove, an interface that it did not release,
// and the traffic that is dropped until a tunnel is back. Each finding ends with its cause.
// PREVENTS: a router whose tunnels do not start, or whose traffic is dropped, and that reports
// nothing. A healthy restart that looks like a fault.

package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// wantTakeoverFinding fails the test unless findings is one finding with the given code,
// severity and fix, and each of texts in its message.
func wantTakeoverFinding(t *testing.T, findings []rpc.DoctorCheckDiagnostic, code, severity, fix string, texts ...string) {
	t.Helper()
	if len(findings) != 1 {
		t.Fatalf("the check answers %+v, want one finding", findings)
	}
	if findings[0].Code != code || findings[0].Severity != severity || findings[0].Fix != fix {
		t.Errorf("the finding is %+v, want %s as %s with the fix %q", findings[0], code, severity, fix)
	}
	for _, text := range texts {
		if !strings.Contains(findings[0].Message, text) {
			t.Errorf("the message %q does not say %q", findings[0].Message, text)
		}
	}
}

func wantNoTakeoverFinding(t *testing.T, state *ikeEngineState) {
	t.Helper()
	if findings := answerTakeover(state); len(findings) != 0 {
		t.Errorf("there is no cause, and the check answers %+v", findings)
	}
}

// METHOD: the dataplane refuses the takeover at the start, and accepts it at the next try.
func TestWaitingTakeoverIsReported(t *testing.T) {
	dp := &takeoverDP{waits: opererr.Wrap(fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits), "the rules wait", "no tunnel starts", "restart it")}
	state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
	wantTakeoverFinding(t, answerTakeover(state), "doctor-ipsec-takeover-waits", severityError, "restart it", "the rules wait", "no tunnel starts", "no answer")

	dp.waits = nil
	state.retryRefusedFinalEntries()
	wantNoTakeoverFinding(t, state)
}

// METHOD: a settlement leaves one rule that the dataplane did not remove, and then one that Ze
// cannot read. The next one leaves nothing. Then the backend alone names a hold that is left.
func TestOldRuleThatIsLeftIsReported(t *testing.T) {
	refused := dataplane.LeftRule{Problem: "an old entry is there", Fix: "vppctl ipsec policy del one"}
	dp := &takeoverDP{outcome: dataplane.OldRules{Refused: []dataplane.LeftRule{refused}}}
	state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
	dp.stuck = []dataplane.LeftRule{refused} // The backend names the same rule a second time.
	wantTakeoverFinding(t, answerTakeover(state), codeDoctorIPsecSPDUndoIncomplete, severityError, refused.Fix, refused.Problem)

	dp.stuck = nil
	dp.outcome = dataplane.OldRules{Unread: []dataplane.LeftRule{{Problem: "an entry that Ze cannot read", Fix: "restart it"}}}
	state.retryRefusedFinalEntries()
	wantTakeoverFinding(t, answerTakeover(state), codeDoctorIPsecSPDUndoIncomplete, severityWarning, "restart it", "an entry that Ze cannot read")

	dp.outcome = dataplane.OldRules{}
	state.followAddress()
	wantNoTakeoverFinding(t, state)

	dp.stuck = []dataplane.LeftRule{{Problem: "an entry still drops traffic", Fix: "vppctl ipsec policy del two"}}
	wantTakeoverFinding(t, answerTakeover(state), codeDoctorIPsecSPDUndoIncomplete, severityError, "vppctl ipsec policy del two", "still drops traffic")
}

// METHOD: the dataplane refuses to release the interface that a commit left, and then does it.
func TestInterfaceThatIsNotReleasedIsReported(t *testing.T) {
	dp := &takeoverDP{releaseErr: opererr.Wrap(errSPDRefusedByTest, "the rules are still on wan0", "packets meet them", "restart it")}
	state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
	moved := takeoverConfig(t, 2000, "let-in")
	moved.Interface = "wan1"
	if err := state.applyReloadWithBackendSwitch(moved, moveBackend); err != nil {
		t.Fatal(err)
	}
	wantNoTakeoverFinding(t, state)
	state.endTransaction()
	wantTakeoverFinding(t, answerTakeover(state), codeDoctorIPsecSPDUndoIncomplete, severityError, "restart it", "still on wan0", errSPDRefusedByTest.Error())

	dp.releaseErr = nil
	state.retryRefusedFinalEntries()
	wantNoTakeoverFinding(t, state)
}

// METHOD: two holds of one peer, for both directions of one pair of networks. The check is
// asked right after the takeover, long after it, and when the tunnel is back.
func TestTunnelHoldIsReported(t *testing.T) {
	dp := &takeoverDP{}
	state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
	local, remote := mustNet(t, "10.1.0.0/24"), mustNet(t, "10.2.0.0/24")
	dp.holding = []dataplane.TunnelHold{
		{Peer: "branch", Policy: dataplane.SPParams{Dir: dataplane.SADirOut, Src: local, Dst: remote}},
		{Peer: "branch", Policy: dataplane.SPParams{Dir: dataplane.SADirIn, Src: remote, Dst: local}},
	}
	networks := "the traffic between 10.1.0.0/24 and 10.2.0.0/24, because"
	wayOut := "delete vpn ipsec site-to-site peer branch"
	wantTakeoverFinding(t, answerTakeover(state), "doctor-ipsec-tunnel-hold", severityInfo, "ze show vpn ipsec", networks, wayOut, "console", "normal")

	state.applyMu.Lock()
	late := state.takeoverFindings(time.Now().Add(holdUsual + time.Second))
	state.applyMu.Unlock()
	wantTakeoverFinding(t, late, "doctor-ipsec-tunnel-hold", severityWarning, "ze show vpn ipsec", networks, wayOut, "more than 2 minutes")

	dp.holding = nil
	wantNoTakeoverFinding(t, state)
}

// METHOD: read the check from the list that the engine declares, and look each code up.
func TestTakeoverCheckIsDeclared(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()
	declared := false
	for i := range engineDoctorChecks {
		if engineDoctorChecks[i].decl.Name != "ipsec-takeover" {
			continue
		}
		declared = true
		for _, code := range engineDoctorChecks[i].decl.Codes {
			if diagnostic.Lookup(code) == nil {
				t.Errorf("`ze show diagnostic %s` explains nothing", code)
			}
		}
	}
	if !declared {
		t.Error("the engine does not declare the check, so nobody asks it")
	}
}
