// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: a refused commit, and what a commit says
// Related: apply.go -- applyConfigLocked, whose undo is under test
// Related: tunnel_hold_test.go -- holdDP, holdHub and the other fixtures
// Related: tunnel_hold_commit.go -- the texts under test
// Related: tunnel_hold_session.go -- sessionTaker, whose ports are under test

package engine

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// holdFinalDP is holdDP that refuses the final entry of the node while refuseFinal is set.
// An apply asks for that entry after the holds, so the commit is refused with the holds in.
type holdFinalDP struct {
	holdDP
	refuseFinal error
}

func (d *holdFinalDP) InstallPolicy(p dataplane.SPParams) error {
	if d.refuseFinal != nil && p.Role == dataplane.PolicyRoleCatchAll {
		return d.refuseFinal
	}
	return d.holdDP.InstallPolicy(p)
}

// VALIDATES: a commit that is refused after its holds went in leaves the holds of the running
// configuration in, one that the start could not install included; it forgets no refused hold
// that the running configuration still waits for; and the hold of a peer that left earlier,
// which the kernel kept, is tried again and wakes the worker that tries it.
// Method: applyConfig over a dataplane that refuses the final entry of a commit, after which
// the holds in the dataplane, the doctor and the worker's trigger are read.
// PREVENTS: a running tunnel with no hold, for good, after a commit that changed nothing.
// MUTATION: in the undo of applyConfigLocked, pruneHolds with nil takes the running holds
// away; dropping the assignment of holdRefused forgets the refused one; dropping the kick
// leaves the trigger empty.
func TestRefusedCommitKeepsTheRunningHolds(t *testing.T) {
	const holdA, holdB = "spoke-a: 10.0.0.0/8 -> 10.1.0.0/16", "spoke-b: 10.0.0.0/8 -> 10.2.0.0/16"
	refusal := errors.New("the kernel has no memory for a policy")
	onlyB := func(t *testing.T) *ipsec.IPsecConfig { return testIPsecConfig(holdHub(t).Peers["spoke-b"]) }
	refusedCommit := func(t *testing.T, state *ikeEngineState, dp *holdFinalDP, cfg *ipsec.IPsecConfig) {
		t.Helper()
		dp.refuseFinal = refusal
		if err := state.applyConfig(cfg, applyReload); !errors.Is(err, refusal) {
			t.Fatalf("the commit answered %v, want the refusal of the final entry", err)
		}
		dp.refuseFinal = nil
	}
	startWithoutHolds := func(t *testing.T) (*ikeEngineState, *holdFinalDP) {
		t.Helper()
		dp := &holdFinalDP{}
		dp.refuse = refusal
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		t.Cleanup(state.stopAllPeers)
		if err := state.applyConfig(holdHub(t), applyStartup); err != nil {
			t.Fatalf("the start: %v", err)
		}
		dp.wantHolds(t, "the start")
		dp.refuse = nil
		return state, dp
	}

	t.Run("a hold that the refused commit installed for the running configuration", func(t *testing.T) {
		state, dp := startWithoutHolds(t)
		changed := holdHub(t)
		changed.Peers["spoke-c"] = holdPeer(t, "spoke-c", "127.0.0.11", "10.0.0.0/8", "10.3.0.0/16", 2000)
		refusedCommit(t, state, dp, changed)
		dp.wantHolds(t, "the refused commit", holdA, holdB)
	})

	t.Run("a refused hold that the refused commit does not name", func(t *testing.T) {
		state, dp := startWithoutHolds(t)
		refusedCommit(t, state, dp, onlyB(t))
		dp.wantHolds(t, "the refused commit", holdB)
		reported := false
		for _, finding := range answerSPDInstall(state) {
			reported = reported || finding.Code == codeDoctorIPsecSPDInstallRefused && strings.Contains(finding.Message, "spoke-a")
		}
		if !reported {
			t.Fatal("the doctor no longer reports the missing hold of spoke-a")
		}
		state.retryRefusedFinalEntries()
		dp.wantHolds(t, "the timed pass", holdA, holdB)
	})

	t.Run("a hold that the kernel kept, of a peer the refused commit brings back", func(t *testing.T) {
		dp := &holdFinalDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		t.Cleanup(state.stopAllPeers)
		if err := state.applyConfig(holdHub(t), applyReload); err != nil {
			t.Fatalf("the first apply: %v", err)
		}
		dp.keep = refusal
		if err := state.applyConfig(onlyB(t), applyReload); err != nil {
			t.Fatalf("removing spoke-a: %v", err)
		}
		// A worker that is not running: the test reads its trigger.
		state.worker = &addressWorker{trigger: make(chan struct{}, 1)}
		t.Cleanup(func() { state.worker = nil })
		refusedCommit(t, state, dp, holdHub(t))
		if len(state.worker.trigger) != 1 {
			t.Error("the refused commit left a hold to remove and did not wake the worker")
		}
		dp.keep = nil
		state.retryRefusedFinalEntries()
		dp.wantHolds(t, "the timed pass", holdB)
	})
}

// gateOnlyDP releases a transit gate and keeps every other policy.
type gateOnlyDP struct {
	catchAllDP
	keep error
}

func (d *gateOnlyDP) RemovePolicyParams(p dataplane.SPParams) error {
	if p.Priority == dataplane.PriorityTransitGate {
		return nil
	}
	return d.keep
}

// VALIDATES: an operator entry that the kernel did not release stays in the exit ledger when
// the gate of its mirror, another record on its selector, leaves.
// Method: removeZePolicy of the entry, which fails, and then of the gate, which succeeds.
// PREVENTS: an exit that takes the final entry from under an entry still in the kernel.
// MUTATION: dropping the gate field from what selectorOf answers forgets the entry.
func TestExitLedgerTellsAGateFromAnEntry(t *testing.T) {
	resetSPDLeft(t)
	dp := &gateOnlyDP{keep: errors.New("device or resource busy")}
	entry := spdPolicyParams(holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirOut, "10.1.0.0/24", "10.2.0.0/24", 1000))[0]
	gate := entry
	gate.Priority = dataplane.PriorityTransitGate
	if err := removeZePolicy(dp, entry); !errors.Is(err, dp.keep) {
		t.Fatalf("the removal of the entry answered %v, want the kernel's refusal", err)
	}
	if err := removeZePolicy(dp, gate); err != nil {
		t.Fatalf("the removal of the gate: %v", err)
	}
	if left := spdLeft.describe(dp); len(left) != 1 {
		t.Errorf("the exit ledger names %q, want the entry that is still in the kernel", left)
	}
}

// VALIDATES: the warning about a head office prints no prefix that Ze computed as the one to
// bypass, names an unnamed head office too, and is one warning for any number of spokes.
// Method: tunnelWarnings over one configuration for each.
// PREVENTS: an operator who pastes the advice and sends the traffic of every tunnel in the
// clear; a spoke that is cut off from the hub's network without a word; and a commit that
// prints a thousand lines.
// MUTATION: `ipNetText(first.network.Dst)` as the remote prefix in coveredLocalWarning; an
// early `continue` for an unnamed selector of the head in coveredLocal; one warning for each
// spoke in coveredLocalWarnings.
func TestHeadOfficeWarningTellsWhatIsSafe(t *testing.T) {
	headWarning := func(t *testing.T, cfg *ipsec.IPsecConfig) (message, fix string) {
		t.Helper()
		found := 0
		for _, warning := range tunnelWarnings(cfg) {
			if warning.Code == warnCodePeerCoversLocal {
				found++
				message, fix = warning.Message, warning.Fix
			}
		}
		if found != 1 {
			t.Fatalf("the commit gives %d warnings about the head office, want 1", found)
		}
		return message, fix
	}
	spoke := holdPeer(t, "spoke-b", "127.0.0.10", "10.0.0.0/8", "10.2.0.0/16", 1000)

	t.Run("no prefix to paste", func(t *testing.T) {
		_, fix := headWarning(t, testIPsecConfig(holdPeer(t, "head-office", "127.0.0.9", "0.0.0.0/0", "10.0.0.0/8", 2000), spoke))
		if strings.Contains(fix, "remote prefix 10.0.0.0/8") {
			t.Errorf("the fix %q passes what spoke-b sends to every other tunnel", fix)
		}
		for _, want := range []string{"remote prefix <the network behind this router>", "must not cover the network of another tunnel"} {
			if !strings.Contains(fix, want) {
				t.Errorf("the fix %q does not say %q", fix, want)
			}
		}
	})
	t.Run("an unnamed head office", func(t *testing.T) {
		message, _ := headWarning(t, testIPsecConfig(holdPeer(t, "head-office", "127.0.0.9", "0.0.0.0/0", "0.0.0.0/0", 2000), spoke))
		if !strings.Contains(message, "while it is up") {
			t.Errorf("the message %q does not say that it holds while the tunnel is up", message)
		}
	})
	t.Run("many spokes", func(t *testing.T) {
		cfg := testIPsecConfig(holdPeer(t, "head-office", "127.0.0.9", "0.0.0.0/0", "10.0.0.0/8", 2000))
		for i := range 20 {
			name := "spoke-" + strconv.Itoa(10+i)
			cfg.Peers[name] = holdPeer(t, name, "127.0.0.10", "10.0.0.0/24", "10."+strconv.Itoa(10+i)+".0.0/16", 1000)
		}
		message, _ := headWarning(t, cfg)
		if !strings.Contains(message, "spoke-10, spoke-11, spoke-12 and 17 more") {
			t.Errorf("the message %q does not name a few spokes and the count", message)
		}
	})
}

// VALIDATES: a way out that names an order never ties with a peer of policy-priority 1, and
// the one of a late discard says what it stops too.
// Method: the refusal for a peer at 1.
// PREVENTS: advice that the next commit refuses, or that stops the tunnel unannounced.
// MUTATION: `strconv.Itoa(max(int(priority)-1, 1)), nil` as the whole body of orderBefore.
func TestWaysOutRankBeforeTheFirstPeer(t *testing.T) {
	cfg := testIPsecConfig(holdPeer(t, "spoke-b", "127.0.0.10", "10.0.0.0/8", "10.2.0.0/16", 1))
	cfg.Policies = map[string]ipsec.SPDPolicy{"drop": holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirBoth, "10.0.0.0/8", "10.0.0.0/8", 4000)}
	refusal, ok := errors.AsType[*opererr.Error](verifySPDOrder(cfg))
	if !ok {
		t.Fatal("the late discard is accepted")
	}
	for _, want := range []string{"set vpn ipsec site-to-site peer spoke-b policy-priority 3", "set vpn ipsec policy drop order 2", "send into that tunnel"} {
		if !strings.Contains(refusal.Fix(), want) {
			t.Errorf("the fix %q does not say %q", refusal.Fix(), want)
		}
	}
}

// VALIDATES: the session check reads the ports. A tunnel for another port does not take the
// session, and a bypass with a local port passes it only when that is the port of the
// session.
// Method: sessionTaker over a session from 10.1.0.9, port 50000, to 10.2.0.1, port 22.
// PREVENTS: an operator who is refused an SSH commit for a tunnel that carries BGP alone, and
// one whose session ends although a bypass for another service was taken for his.
// MUTATION: `return true` in portNames refuses for the BGP tunnels; dropping the port test of
// sessionPassedBefore accepts the bypass for 443.
func TestSessionCheckReadsThePorts(t *testing.T) {
	port := func(n uint16) ipsec.PortSelector { return ipsec.PortSelector{Form: ipsec.PortSingle, Port: n} }
	session := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "10.1.0.9:50000", false, true).WithLocalAddr("10.2.0.1:22")
	portless := session
	portless.LocalPort, portless.RemotePort = 0, 0
	for _, tc := range []struct {
		name          string
		origin        sourceaccess.CommitOrigin
		local, remote ipsec.PortSelector
		bypass        ipsec.PortSelector
		taken         bool
	}{
		{"every port", session, ipsec.AnyPort(), ipsec.AnyPort(), ipsec.AnyPort(), true},
		{"BGP of this router", session, port(179), ipsec.AnyPort(), ipsec.AnyPort(), false},
		{"BGP of the far end", session, ipsec.AnyPort(), port(179), ipsec.AnyPort(), false},
		{"the port of the session", session, port(22), ipsec.AnyPort(), ipsec.AnyPort(), true},
		{"a port, and nobody knows that of the session", portless, port(179), ipsec.AnyPort(), ipsec.AnyPort(), true},
		{"a bypass for the session's port", session, ipsec.AnyPort(), ipsec.AnyPort(), port(22), false},
		{"a bypass for another port", session, ipsec.AnyPort(), ipsec.AnyPort(), port(443), true},
		{"a bypass with a port, and nobody knows that of the session", portless, ipsec.AnyPort(), ipsec.AnyPort(), port(22), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := holdPeer(t, "branch", "127.0.0.9", "10.2.0.0/24", "10.1.0.0/24", 2000)
			ts := &peer.TrafficSelectors[0]
			ts.Protocol, ts.LocalPort, ts.RemotePort = protoTCP, tc.local, tc.remote
			cfg := testIPsecConfig(peer)
			// A row with no port for the bypass has no bypass.
			if !tc.bypass.IsAny() {
				entry := holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirBoth, "10.2.0.1/32", "10.1.0.9/32", 500)
				entry.Protocol, entry.LocalPort = protoTCP, tc.bypass
				cfg.Policies = map[string]ipsec.SPDPolicy{"mine": entry}
			}
			taker := sessionTaker(cfg, tc.origin)
			if (taker != nil) != tc.taken {
				t.Fatalf("the tunnel takes the session: %v, want %v", taker != nil, tc.taken)
			}
			if taker != nil && !strings.Contains(taker.refusal(tc.origin).Fix(), "local port") {
				t.Errorf("the fix %q does not say which local port counts", taker.refusal(tc.origin).Fix())
			}
		})
	}
	if want := netip.MustParseAddr("10.2.0.1"); session.LocalAddr != want || session.LocalPort != 22 || session.RemotePort != 50000 {
		t.Errorf("the origin of the session is %+v", session)
	}
}

// VALIDATES: the doctor reports, under the code of their two log lines, a policy that the
// kernel did not release when a tunnel failed, and a running tunnel that did not get a policy
// back. A new Child SA that takes the policy over ends the first finding.
// Method: childPolicyFindings after removeZePolicy failed for a policy of a Child SA, after
// installChildDataplane of the same peer, and with the mark of a failed restore.
// PREVENTS: a log line whose code no doctor check answers for.
// MUTATION: answering nil from spdLeft.childPolicies; dropping spdLeft.record from
// installChildDataplane; dropping the policyRestoreFailed loop of childPolicyFindings.
func TestDoctorReportsAChildPolicyLeftWrong(t *testing.T) {
	resetSPDLeft(t)
	ps := &PeerSession{peerName: testPolicyOwner}
	peers := map[string]*PeerSession{testPolicyOwner: ps}
	install := func() *ChildSA {
		return mustInnerChild(t, innerPeerSA(t, newInnerSelectorRegistry(), testPolicyOwner, "198.18.0.7"), newSPDDP(),
			[]string{"10.1.2.3/32"}, []string{"10.2.0.0/24"})
	}
	child := install()
	stuck := childPolicies(child, dataplane.SADirOut)[0]
	if err := removeZePolicy(&gateOnlyDP{keep: errors.New("device or resource busy")}, stuck); err == nil {
		t.Fatal("the fixture's dataplane released the policy")
	}
	findings := childPolicyFindings(peers)
	if len(findings) != 1 || findings[0].Code != codeDoctorIPsecSPDUndoIncomplete || findings[0].Fix != fixClearPeerSA(testPolicyOwner) {
		t.Fatalf("the doctor answers %+v, want the policy that stayed, with the command that sets the tunnel up again", findings)
	}

	child = install()
	if findings := childPolicyFindings(peers); len(findings) != 0 {
		t.Fatalf("the doctor answers %+v for a policy that a new Child SA has", findings)
	}

	ps.setChildSA(child)
	atomic.StoreUint32(&child.policyRestoreFailed, 1)
	if findings := childPolicyFindings(peers); len(findings) != 1 || !strings.Contains(findings[0].Message, "lost a policy") {
		t.Fatalf("the doctor answers %+v, want the running tunnel that lost a policy", findings)
	}
}

// holdLedgerDP is holdDP with the one rule of the kernel's ledger that the undo of a commit
// meets: an operator entry and a hold cannot have one selector (dataplane
// PoliciesMayShareSelector). It refuses the hold of the peer refuseOwner.
type holdLedgerDP struct {
	holdDP
	refuseOwner string
	refusal     error
}

func (d *holdLedgerDP) InstallPolicy(p dataplane.SPParams) error {
	if p.Role == dataplane.PolicyRoleTunnelHold && p.Owner == d.refuseOwner {
		return d.refusal
	}
	if held, ok := d.live[keyOf(p)]; ok && held.Role != p.Role && !dataplane.PoliciesMayShareSelector(&held, &p) {
		return &dataplane.PolicyOwnedError{HeldBy: held.Owner, WantedRole: p.Role}
	}
	return d.holdDP.InstallPolicy(p)
}

// VALIDATES: a commit that replaces an operator entry by a peer with its selector, and that the
// dataplane refuses at another hold, puts the running entry back.
// Method: applyConfig with the peers spoke-a, whose hold takes the selector of the entry, and
// spoke-b, whose hold is refused.
// PREVENTS: a refused commit that loses a running discard or bypass, because the hold it put in
// is still on the selector when the entry comes back.
// MUTATION: drop the undoHolds call before the entries are put back in applyConfigLocked.
func TestRefusedHoldGivesTheSelectorBack(t *testing.T) {
	dp := &holdLedgerDP{refuseOwner: "spoke-b", refusal: errors.New("the kernel has no memory for a policy")}
	loadFailClosedBackend(t, dp)
	state := applyTestState(t)
	t.Cleanup(state.stopAllPeers)
	running := testIPsecConfig()
	entry := holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirOut, "10.0.0.0/8", "10.1.0.0/16", 900)
	running.Policies = map[string]ipsec.SPDPolicy{"drop": entry}
	if err := state.applyConfig(running, applyReload); err != nil {
		t.Fatalf("the first apply: %v", err)
	}

	if err := state.applyConfig(holdHub(t), applyReload); !errors.Is(err, dp.refusal) {
		t.Fatalf("the commit answered %v, want the refusal of spoke-b's hold", err)
	}
	want := spdPolicyParams(entry)[0]
	if held, ok := dp.live[keyOf(want)]; !ok || held.Role != dataplane.PolicyRoleOperator || held.Priority != want.Priority {
		t.Errorf("after the refused commit the selector of the running entry holds %+v, want the entry", held)
	}
	if _, ok := state.installedSPD["drop"]; !ok {
		t.Error("the engine no longer records the running entry as installed")
	}
	dp.wantHolds(t, "the refused commit")
}

// VALIDATES: a tunnel for one port that runs already does not count as one that has the
// session when nobody knows the port of the session, so a new tunnel for all traffic is
// refused; and a running bypass for one port can be what passes the session, so the commit
// that drops it is refused.
// Method: findSessionTaker as refuseTunnelOverSession asks it of the running configuration,
// with a session whose ports are unknown, and with one on port 22.
// PREVENTS: a commit that ends the session because a BGP tunnel was taken for the one that
// had it.
// MUTATION: pass true for the running configuration in refuseTunnelOverSession.
func TestRunningTunnelForOnePortHasNoSession(t *testing.T) {
	roots := func(ports string, bypass bool) map[string]any {
		local, remote := "", ""
		if bypass {
			local, remote = "10.2.0.1/32", "10.1.0.9/32"
		}
		root := holdSessionRoots(t, "10.1.0.0/24", "both", local, remote, "500")
		if ports == "" {
			return root
		}
		path := []string{"vpn", "ipsec", "site-to-site", "peer", "cpe", "traffic-selector", "1"}
		if bypass {
			path = []string{"vpn", "ipsec", "policy", "hole"}
		}
		holdNode(t, root, path...)["protocol"] = "6"
		holdNode(t, root, append(path, "local")...)["port"] = ports
		return root
	}
	session := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "10.1.0.9:50000", false, true).WithLocalAddr("10.2.0.1:22")
	portless := session
	portless.LocalPort, portless.RemotePort = 0, 0
	for _, tc := range []struct {
		name     string
		origin   sourceaccess.CommitOrigin
		previous map[string]any
		refused  bool
	}{
		{"BGP alone, port unknown", portless, roots("179", false), true},
		{"BGP alone, port 22", session, roots("179", false), true},
		{"the tunnel of the session", session, roots("22", false), false},
		{"every port, port unknown", portless, roots("", false), false},
		{"a bypass for one port, port unknown", portless, roots("22", true), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := holdSessionRoots(t, "10.1.0.0/16", "both", "", "", "500")
			err := refuseTunnelOverSession(tc.origin, tc.previous, candidate)
			if (err != nil) != tc.refused {
				t.Errorf("the commit that gives the tunnel all traffic answered %v, want refused: %v", err, tc.refused)
			}
		})
	}
}

// holdNode answers the block of root at path.
func holdNode(t *testing.T, root map[string]any, path ...string) map[string]any {
	t.Helper()
	node := root
	for _, name := range path {
		next, ok := node[name].(map[string]any)
		if !ok {
			t.Fatalf("the fixture has no block %q on the way to %q", name, path)
		}
		node = next
	}
	return node
}
