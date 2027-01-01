// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns this timer
// Related: final_entry_retry.go -- retryInterfaceFinalEntries, the interface step under test
// Related: unmatched_xfrm_interface.go -- the record rules of a refused interface catch-all, under test
// Related: final_entry_retry_node_test.go -- finalEntryWorker, and the node-wide cases

package engine

import (
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

// vti1IfID is the if_id the stubbed vti1 reports.
const vti1IfID = 11

// interfaceRefusals is what a dataplane answers to each final entry of an interface SPD, by
// if_id. An if_id with no answer is accepted, and so is every other entry. With a worker
// running, the test changes it under applyMu (finalEntryWorker.locked).
type interfaceRefusals map[uint32]error

func (r interfaceRefusals) answer(p dataplane.SPParams) error {
	if p.Role != dataplane.PolicyRoleInterfaceCatchAll {
		return nil
	}
	return r[p.IfID]
}

// stubBoundInterfaces stands vti0 and vti1 in place of the iface resolver, each with one
// IPv6 address.
func stubBoundInterfaces(t *testing.T) *xfrmInterfaceStub {
	t.Helper()
	stub := stubXFRMInterfaceReads(t)
	stub.facts["vti0"] = xfrmInterfaceFacts{device: "vti0", ifIndex: 7, ifID: vti0IfID, addresses: []netip.Addr{mustAddr(t, "2001:db8::1")}}
	stub.facts["vti1"] = xfrmInterfaceFacts{device: "vti1", ifIndex: 8, ifID: vti1IfID, addresses: []netip.Addr{mustAddr(t, "2001:db8:1::1")}}
	return stub
}

// boundConfig is an `unmatched discard` configuration with one operator entry, keep, and
// one peer for each interface of binds. With no binds it has no peer.
func boundConfig(t *testing.T, binds ...string) *ipsec.IPsecConfig {
	t.Helper()
	peers := make([]ipsec.SiteToSitePeer, 0, len(binds))
	for _, bind := range binds {
		peer := applyTestPeer("127.0.0.1")
		peer.Name = "peer-" + bind
		peer.VTIBind = bind
		peers = append(peers, peer)
	}
	cfg := testIPsecConfig(peers...)
	cfg.Unmatched = dataplane.SPActionDiscard
	cfg.Policies = map[string]ipsec.SPDPolicy{"keep": failClosedBypassEntry(t, "keep", "192.0.2.0/24")}
	return cfg
}

// startWithNoWorker starts an engine on dp with cfg and no address worker, so the test runs
// each pass itself.
func startWithNoWorker(t *testing.T, dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) (*ikeEngineState, *ikeGuardLog) {
	t.Helper()
	resetSPDLeft(t)
	loadFailClosedBackend(t, dp)
	logged := &ikeGuardLog{}
	state := applyTestState(t)
	state.log = slog.New(slog.NewTextHandler(logged, nil))
	if err := state.applyConfig(cfg, applyStartup); err != nil {
		t.Fatalf("the start refused the IPsec block: %v", err)
	}
	return state, logged
}

// startBound starts the worker's engine with a `vpn ipsec interface`, whose reads tell the
// test that an address event was served.
func (w *finalEntryWorker) startBound(t *testing.T, binds ...string) {
	t.Helper()
	cfg := boundConfig(t, binds...)
	cfg.Interface = "wan0"
	w.start(t, cfg)
}

// waitInterfaceRecovered returns once the engine records no refused interface final entry.
// It fails at once when the worker arms the timer again, which it does only after a timed
// pass that left a refusal in the record.
func (w *finalEntryWorker) waitInterfaceRecovered(t *testing.T) {
	t.Helper()
	recorded := func() bool {
		left := 0
		w.locked(func() { left = len(w.state.interfaceCatchAllRefused) })
		return left > 0
	}
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	deadline := time.After(finalEntryWait)
	for recorded() {
		select {
		case <-w.armed:
			t.Fatal("the timed retry ran and left the interface's final entry refused, although the dataplane accepts it now")
		case <-deadline:
			t.Fatal("the timer fired and the interface's final entry is still recorded as refused")
		case <-look.C:
		}
	}
}

// wantInterfaceSPD fails unless the dataplane holds the whole final entry of the interface
// facts describes, and every exemption that hands traffic on to it.
func wantInterfaceSPD(t *testing.T, dp *refusingSPDDP, facts xfrmInterfaceFacts) {
	t.Helper()
	entries := slices.Concat(interfaceSPDCatchAll(facts.ifID), xfrmInterfaceExemptions(facts, true))
	for i := range entries {
		p := &entries[i]
		if _, held := dp.live[keyOf(*p)]; !held {
			t.Fatalf("the dataplane does not hold %s's %s entry from %s (if_id %d, ifindex %d)", facts.device, dirLabel(p.Dir), p.Src, p.IfID, p.IfIndex)
		}
	}
}

// wantFinalEntriesFirst fails unless ops installs an exemption, and installs none before the
// last interface final entry it installs.
func wantFinalEntriesFirst(t *testing.T, ops []spdOp) {
	t.Helper()
	lastFinal, firstExemption := -1, -1
	for i := range ops {
		if !ops[i].install {
			continue
		}
		if ops[i].policy.Role == dataplane.PolicyRoleInterfaceCatchAll {
			lastFinal = i
		}
		if ops[i].policy.Role == dataplane.PolicyRoleInterfaceExemption && firstExemption < 0 {
			firstExemption = i
		}
	}
	if lastFinal < 0 || firstExemption < 0 {
		t.Fatalf("the pass installed a final entry at %d and an exemption at %d, want both", lastFinal, firstExemption)
	}
	if firstExemption < lastFinal {
		t.Fatalf("an exemption (write %d) went in before the interface's final entry was whole (write %d)", firstExemption, lastFinal)
	}
}

// wantInterfaceRecoveryLines fails unless out holds count Info lines that say the final entry
// of the interface name is now installed.
func wantInterfaceRecoveryLines(t *testing.T, out, name string, count int) {
	t.Helper()
	if got := linesWith(out, "level=INFO", "the SPD catch-all of XFRM interface "+name+" is now installed"); got != count {
		t.Fatalf("%d Info lines say %s's catch-all is now installed, want %d:\n%s", got, name, count, out)
	}
}

// VALIDATES: AC-3. A bound XFRM interface whose final entry the start could not install gets
// it on a timed pass, with no commit and no address event: one Info line names the
// interface, its finding goes, and its guard and exemptions go in after its final entry.
// While the entry is still refused, a pass reads and writes no other interface.
// METHOD: "worker" drives the real worker with a timer the test fires. "passes" runs one
// refused pass and one accepted pass with no worker, and reads the interface reads and the
// order of the writes.
// PREVENTS: an interface SPD that stays without its final entry until a restart, an
// exemption that hands traffic to it before that entry, and a full pass every 10 seconds.
func TestInterfaceFinalEntryRetriedAfterStart(t *testing.T) {
	t.Run("worker", func(t *testing.T) {
		refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
		dp := &refusingSPDDP{refuse: refused.answer}
		stub := stubBoundInterfaces(t)
		w := startFinalEntryWorker(t, dp)
		w.startBound(t, "vti0", "vti1")
		w.waitArmed(t)
		w.refusedPass(t)
		if message := oneFinding(t, w.state); !strings.Contains(message, "XFRM interface vti0") {
			t.Fatalf("the finding is not vti0's: %q", message)
		}
		w.locked(func() { delete(refused, vti0IfID) })
		w.fireTimer(t)
		w.waitInterfaceRecovered(t)
		w.locked(func() { wantInterfaceSPD(t, dp, stub.facts["vti0"]) })
		if findings := answerSPDInstall(w.state); len(findings) != 0 {
			t.Fatalf("the doctor still reports a catch-all the timed pass installed: %+v", findings)
		}
		wantInterfaceRecoveryLines(t, w.logged.String(), "vti0", 1)
	})

	t.Run("passes", func(t *testing.T) {
		refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
		dp := &refusingSPDDP{refuse: refused.answer}
		stub := stubBoundInterfaces(t)
		var reads []string
		stubbed := readXFRMInterfaceFn
		readXFRMInterfaceFn = func(name string) (xfrmInterfaceFacts, error) {
			reads = append(reads, name)
			return stubbed(name)
		}
		t.Cleanup(func() { readXFRMInterfaceFn = stubbed })
		state, logged := startWithNoWorker(t, dp, boundConfig(t, "vti0", "vti1"))
		wantInterfaceSPD(t, dp, stub.facts["vti1"])

		reads = nil
		writes := len(dp.ops)
		state.retryRefusedFinalEntries()
		if !slices.Equal(reads, []string{"vti0"}) {
			t.Fatalf("a pass over the refused vti0 read %q, want vti0 alone", reads)
		}
		if len(dp.ops) != writes {
			t.Fatalf("a pass whose one entry is refused wrote the dataplane: %+v", dp.ops[writes:])
		}

		delete(refused, vti0IfID)
		state.retryRefusedFinalEntries()
		recovery := dp.ops[writes:]
		wantFinalEntriesFirst(t, recovery)
		wantInterfaceSPD(t, dp, stub.facts["vti0"])
		if !slices.Contains(stub.guard.ruleSources(), "2001:db8::1/128") {
			t.Fatalf("the pass placed no tunnel-source guard for vti0: %q", stub.guard.ruleSources())
		}
		for i := range recovery {
			p := &recovery[i].policy
			if p.IfID == vti1IfID || p.IfIndex == stub.facts["vti1"].ifIndex {
				t.Fatalf("the recovery of vti0 wrote an entry of vti1: %+v", *p)
			}
		}
		wantInterfaceRecoveryLines(t, logged.String(), "vti0", 1)
		wantInterfaceRecoveryLines(t, logged.String(), "vti1", 0)
	})
}

// VALIDATES: the interface step of the timed pass runs while the node-wide final entry is
// refused again, and while the pass holds the node-wide DISCARD back (AC-13). In both cases
// the interface recovers and the node-wide finding stays.
// METHOD: refuse both entries at the start. In the first case lift the interface's refusal
// alone. In the second, run a commit that unbinds the interface, removes a running bypass
// entry and is refused at the node-wide entry, then lift both refusals. Run one pass.
// PREVENTS: an interface held without its final entry for as long as another one is.
func TestInterfaceRetriedWhateverTheNodeWideEntryMeets(t *testing.T) {
	for _, held := range []bool{false, true} {
		name := "node-wide refused again"
		if held {
			name = "node-wide held back"
		}
		t.Run(name, func(t *testing.T) {
			var nodeWide finalEntryRefusal
			nodeWide.refuse(errSPDRefusedByTest)
			refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
			dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
				return errors.Join(nodeWide.answer(p), refused.answer(p))
			}}
			stub := stubBoundInterfaces(t)
			state, logged := startWithNoWorker(t, dp, boundConfig(t, "vti0"))
			if held {
				candidate := boundConfig(t)
				candidate.Unmatched = dataplane.SPActionBypass
				candidate.Policies = nil
				if err := state.applyConfig(candidate, applyReload); !errors.Is(err, errSPDRefusedByTest) {
					t.Fatalf("the commit answered %v, want the dataplane's refusal", err)
				}
				nodeWide.accept()
			}
			delete(refused, vti0IfID)
			state.retryRefusedFinalEntries()

			wantInterfaceSPD(t, dp, stub.facts["vti0"])
			wantInterfaceRecoveryLines(t, logged.String(), "vti0", 1)
			message := oneFinding(t, state)
			if strings.Contains(message, "XFRM interface") {
				t.Fatalf("the finding left is not the node-wide one: %q", message)
			}
			if got := strings.Contains(message, "`vpn ipsec policy keep`"); got != held {
				t.Fatalf("the finding names the missing entry: %v, want %v: %q", got, held, message)
			}
		})
	}
}

// VALIDATES: AC-12, the interface recovering later. After a pass installed the node-wide
// final entry and the operator entry, a later pass installs the interface's own final entry
// and writes neither of the first two again. Each recovery has one line, and the
// implicit-discard line is written once.
// METHOD: refuse the three at the start, or refuse two and fail the interface read; accept
// the first two and run a pass; then let the interface recover and run another.
// PREVENTS: a node-wide recovery that ends the interface's retry, and a second announcement
// of a discard already in force.
func TestInterfaceRecoversAfterTheNodeWideEntry(t *testing.T) {
	for _, unreadable := range []bool{false, true} {
		name := "interface refused"
		if unreadable {
			name = "interface unreadable"
		}
		t.Run(name, func(t *testing.T) {
			var nodeWide finalEntryRefusal
			nodeWide.refuse(errSPDRefusedByTest)
			refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
			dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
				if p.Role == dataplane.PolicyRoleOperator && nodeWide.cause.Load() != nil {
					return errSPDRefusedByTest
				}
				return errors.Join(nodeWide.answer(p), refused.answer(p))
			}}
			stub := stubBoundInterfaces(t)
			cfg := boundConfig(t, "vti0")
			cfg.UnmatchedByDefault = true
			state, logged := startWithNoWorker(t, dp, cfg)
			if unreadable {
				delete(refused, vti0IfID)
				stub.err["vti0"] = errors.New("test: the interface read did not answer")
			}

			nodeWide.accept()
			state.retryRefusedFinalEntries()
			wantEntryHeld(t, dp, cfg.Policies["keep"])
			if message := oneFinding(t, state); !strings.Contains(message, "XFRM interface vti0") {
				t.Fatalf("the finding left is not vti0's: %q", message)
			}

			delete(refused, vti0IfID)
			delete(stub.err, "vti0")
			writes := len(dp.ops)
			state.retryRefusedFinalEntries()
			wantInterfaceSPD(t, dp, stub.facts["vti0"])
			for i := range dp.ops[writes:] {
				role := dp.ops[writes+i].policy.Role
				if role == dataplane.PolicyRoleCatchAll || role == dataplane.PolicyRoleOperator {
					t.Fatalf("the interface's recovery wrote an entry of role %s again", role)
				}
			}
			if findings := answerSPDInstall(state); len(findings) != 0 {
				t.Fatalf("the doctor still reports a finding after both recoveries: %+v", findings)
			}
			out := logged.String()
			wantOneRecoveryLine(t, out, "`vpn ipsec unmatched discard`")
			wantInterfaceRecoveryLines(t, out, "vti0", 1)
			if got := linesWith(out, "the SPD catch-all DISCARD is in force because"); got != 1 {
				t.Fatalf("the log says %d times that the implicit discard is in force, want 1:\n%s", got, out)
			}
		})
	}
}

// VALIDATES: AC-6. The record of a refused interface final entry survives a pass that could
// not read the interface, although Ze holds a part of that entry, and a commit that unbinds
// the interface and is refused later in its apply. The retry goes on and recovers. An
// adopted configuration that no longer binds the interface removes the record.
// METHOD: refuse the inbound half of vti0's final entry at the start. Then fail its read
// over an address event and a timed pass; or commit a configuration with no peer, whose
// operator entry is refused, and then accepted.
// PREVENTS: `ze doctor` reporting nothing while the interface's SPD has no final entry, and
// a finding nobody can clear for an interface Ze no longer uses.
func TestUnreadInterfaceKeepsItsFinalEntryFinding(t *testing.T) {
	type fixture struct {
		dp             *refusingSPDDP
		stub           *xfrmInterfaceStub
		state          *ikeEngineState
		logged         *ikeGuardLog
		refuseInbound  bool
		refuseOperator bool
	}
	start := func(t *testing.T) *fixture {
		t.Helper()
		f := &fixture{refuseInbound: true}
		f.dp = &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
			if f.refuseInbound && p.Role == dataplane.PolicyRoleInterfaceCatchAll && p.Dir == dataplane.SADirIn {
				return errSPDRefusedByTest
			}
			if f.refuseOperator && p.Role == dataplane.PolicyRoleOperator {
				return errSPDRefusedByTest
			}
			return nil
		}}
		f.stub = stubBoundInterfaces(t)
		f.state, f.logged = startWithNoWorker(t, f.dp, boundConfig(t, "vti0"))
		return f
	}
	wantKept := func(t *testing.T, f *fixture, after string) {
		t.Helper()
		if message := oneFinding(t, f.state); !strings.Contains(message, "XFRM interface vti0") {
			t.Fatalf("after %s the finding is not vti0's: %q", after, message)
		}
		if !f.state.wantsFinalEntryRetry() {
			t.Fatalf("after %s the timer has nothing to serve", after)
		}
		wantInterfaceRecoveryLines(t, f.logged.String(), "vti0", 0)
	}
	recovers := func(t *testing.T, f *fixture) {
		t.Helper()
		f.refuseInbound = false
		f.state.retryRefusedFinalEntries()
		wantInterfaceSPD(t, f.dp, f.stub.facts["vti0"])
		if findings := answerSPDInstall(f.state); len(findings) != 0 {
			t.Fatalf("the doctor still reports the recovered interface: %+v", findings)
		}
	}
	unbound := func(t *testing.T) *ipsec.IPsecConfig {
		t.Helper()
		cfg := boundConfig(t)
		cfg.Policies["added"] = failClosedBypassEntry(t, "added", "203.0.113.0/24")
		return cfg
	}

	t.Run("unreadable", func(t *testing.T) {
		f := start(t)
		f.stub.err["vti0"] = errors.New("test: the interface read did not answer")
		f.state.followAddress()
		wantKept(t, f, "an address event that could not read the interface")
		f.state.retryRefusedFinalEntries()
		wantKept(t, f, "a timed pass that could not read the interface")
		delete(f.stub.err, "vti0")
		recovers(t, f)
	})

	t.Run("refused commit", func(t *testing.T) {
		f := start(t)
		f.refuseOperator = true
		if err := f.state.applyConfig(unbound(t), applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answered %v, want the dataplane's refusal", err)
		}
		wantKept(t, f, "a refused commit that unbinds the interface")
		recovers(t, f)
	})

	t.Run("adopted commit", func(t *testing.T) {
		f := start(t)
		if err := f.state.applyConfig(unbound(t), applyReload); err != nil {
			t.Fatalf("the commit was refused: %v", err)
		}
		if findings := answerSPDInstall(f.state); len(findings) != 0 {
			t.Fatalf("the doctor reports an interface no peer binds: %+v", findings)
		}
		if f.state.wantsFinalEntryRetry() {
			t.Fatal("the timer still serves an interface no peer binds")
		}
		wantInterfaceRecoveryLines(t, f.logged.String(), "vti0", 0)
	})
}

// VALIDATES: a refused commit leaves no trace of a failed read of an interface that only it
// binds, so the next commit that binds the interface warns again. The failed read of an
// interface the running configuration binds stays known, and is not warned of again.
// METHOD: run with vti0 bound. Fail the reads of vti0 and vti1, and commit twice a
// configuration that binds both and whose new operator entry is refused.
// PREVENTS: a commit that binds an unreadable interface and tells nobody, because an earlier
// refused commit already read it.
func TestRefusedCommitForgetsTheReadOfAnInterfaceItBinds(t *testing.T) {
	dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
		if p.Role == dataplane.PolicyRoleOperator && p.Priority == 1500 {
			return errSPDRefusedByTest
		}
		return nil
	}}
	stub := stubBoundInterfaces(t)
	state, logged := startWithNoWorker(t, dp, boundConfig(t, "vti0"))
	stub.err["vti0"] = errors.New("test: the link table did not answer")
	stub.err["vti1"] = errors.New("test: the interface does not exist")

	for commit := 1; commit <= 2; commit++ {
		candidate := boundConfig(t, "vti0", "vti1")
		added := failClosedBypassEntry(t, "added", "203.0.113.0/24")
		added.Order = 1500
		candidate.Policies["added"] = added
		if err := state.applyConfig(candidate, applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("commit %d answered %v, want the dataplane's refusal", commit, err)
		}
		out := logged.String()
		if got := linesWith(out, "level=WARN", "cannot read a bound XFRM interface", "interface=vti1"); got != commit {
			t.Fatalf("after %d commits that bind the unreadable vti1 the log holds %d Warn lines for it, want %d:\n%s", commit, got, commit, out)
		}
		if got := linesWith(out, "level=WARN", "cannot read a bound XFRM interface", "interface=vti0"); got != 1 {
			t.Fatalf("after %d commits the log holds %d Warn lines for vti0, which stays bound, want 1:\n%s", commit, got, out)
		}
	}
}

// VALIDATES: AC-7. An address event that meets a refused interface final entry records it:
// the doctor reports it, the timer arms, and a timed pass recovers it as in AC-3. The text
// says that Ze tries again and does not date the refusal to the daemon's start. The event's
// other work goes on. An address event that itself puts a recorded entry in ends like the
// timed pass: one Info line, and the guard and exemptions after the entry.
// METHOD: "records" starts with nothing refused, brings vti0 back under a new if_id the
// dataplane refuses while vti1 gains an address, and reports one event to the worker.
// "recovers" starts under a refusal, lifts it and serves one event.
// PREVENTS: an interface SPD that lost its final entry while Ze runs, known only to one log
// line, with no retry until the next event.
func TestAddressEventRecordsARefusedInterfaceFinalEntry(t *testing.T) {
	t.Run("records", func(t *testing.T) {
		const newIfID = 19
		refused := interfaceRefusals{}
		dp := &refusingSPDDP{refuse: refused.answer}
		stub := stubBoundInterfaces(t)
		w := startFinalEntryWorker(t, dp)
		w.startBound(t, "vti0", "vti1")
		w.settle(t)
		if got := len(w.armed); got != 0 {
			t.Fatalf("the timer was armed %d times with nothing refused, want 0", got)
		}

		w.locked(func() {
			refused[newIfID] = errSPDRefusedByTest
			vti0, vti1 := stub.facts["vti0"], stub.facts["vti1"]
			vti0.ifID, vti0.ifIndex = newIfID, 17
			vti1.addresses = append(slices.Clone(vti1.addresses), mustAddr(t, "2001:db8:1::2"))
			stub.facts["vti0"], stub.facts["vti1"] = vti0, vti1
		})
		w.addressEvent(t)
		w.waitArmed(t)
		message := oneFinding(t, w.state)
		if !strings.Contains(message, "The default discard of XFRM interface vti0 is NOT in force") || !strings.Contains(message, retryClause) {
			t.Fatalf("the finding does not name vti0 and the retry: %q", message)
		}
		if strings.Contains(message, "when the daemon started") {
			t.Fatalf("the finding dates a refusal of a running daemon to its start: %q", message)
		}
		if got := linesWith(w.logged.String(), "level=ERROR", "vti0 is NOT in force", "code="+codeDoctorIPsecSPDCatchAllMissing); got != 1 {
			t.Fatalf("the event made %d Error lines, want 1:\n%s", got, w.logged.String())
		}
		w.locked(func() { wantInterfaceSPD(t, dp, stub.facts["vti1"]) })

		w.locked(func() { delete(refused, newIfID) })
		w.fireTimer(t)
		w.waitInterfaceRecovered(t)
		w.locked(func() { wantInterfaceSPD(t, dp, stub.facts["vti0"]) })
		wantInterfaceRecoveryLines(t, w.logged.String(), "vti0", 1)
	})

	t.Run("recovers", func(t *testing.T) {
		refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
		dp := &refusingSPDDP{refuse: refused.answer}
		stub := stubBoundInterfaces(t)
		state, logged := startWithNoWorker(t, dp, boundConfig(t, "vti0"))
		delete(refused, vti0IfID)
		writes := len(dp.ops)
		state.followAddress()
		wantFinalEntriesFirst(t, dp.ops[writes:])
		wantInterfaceSPD(t, dp, stub.facts["vti0"])
		wantInterfaceRecoveryLines(t, logged.String(), "vti0", 1)
		if findings := answerSPDInstall(state); len(findings) != 0 {
			t.Fatalf("the doctor still reports a catch-all the event installed: %+v", findings)
		}
	})
}
