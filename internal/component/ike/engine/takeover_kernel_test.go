// Related: takeover.go -- the settlement that the engine does on every backend with old rules
// Related: final_entry_retry.go -- the timed pass that goes on with a takeover that waits
// Related: tunnel_hold_test.go -- holdDP, the dataplane with a forward lookup
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-6 and AC-7, the part of the engine on a
// backend like the Linux kernel, where the holds are the engine's own: round 1 comes between the
// operator entries and the holds, and a takeover that waits starts no peer and ends by itself.
// PREVENTS: a peer that starts while an old bypass can pass its traffic, and a router that needs a
// restart because the kernel did not answer once.

package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// kernelTakeoverDP models the kernel backend beside the rules of an earlier engine. While
// unlisted is set nothing goes in. While passStays is set, the hold of the peer spoke-a, which
// has an old tunnel entry on its selector, waits. calls names what the engine did, one word for
// each run of the same.
type kernelTakeoverDP struct {
	holdDP
	unlisted, passStays error
	calls               []string
}

var _ dataplane.TunnelTakeover = (*kernelTakeoverDP)(nil)

func (d *kernelTakeoverDP) note(call string) {
	if len(d.calls) == 0 || d.calls[len(d.calls)-1] != call {
		d.calls = append(d.calls, call)
	}
}

func (d *kernelTakeoverDP) InstallPolicy(p dataplane.SPParams) error {
	if d.unlisted != nil {
		return d.unlisted
	}
	if p.Role == dataplane.PolicyRoleTunnelHold && p.Owner == "spoke-a" && d.passStays != nil {
		return d.passStays
	}
	d.note(p.Role.String())
	return d.holdDP.InstallPolicy(p)
}

func (d *kernelTakeoverDP) HoldTunnels([]dataplane.HeldPeer, []dataplane.SPParams) (bool, error) {
	d.note("list")
	return d.unlisted == nil, d.unlisted
}

func (d *kernelTakeoverDP) RemoveOldPasses() error {
	d.note("round 1")
	if d.unlisted != nil {
		return d.unlisted
	}
	return d.passStays
}

func (d *kernelTakeoverDP) SettleOldRules() dataplane.OldRules {
	d.note("settle")
	return dataplane.OldRules{}
}
func (d *kernelTakeoverDP) TunnelInForce(string, []dataplane.SPParams) error { return nil }
func (d *kernelTakeoverDP) Holds() ([]dataplane.TunnelHold, []dataplane.LeftRule) {
	return nil, nil
}

func kernelTakeoverConfig(t *testing.T) *ipsec.IPsecConfig {
	t.Helper()
	cfg := holdHub(t)
	cfg.Policies = map[string]ipsec.SPDPolicy{"let-in": failClosedBypassEntry(t, "let-in", "192.0.2.0/24")}
	return cfg
}

// METHOD: the kernel does not list its rules, or does not delete an old bypass. The daemon starts,
// every plugin is ready, and somebody commits. Then the kernel answers, and the timer fires.
func TestLinuxTakeoverWaits(t *testing.T) {
	const holdA, holdB = "spoke-a: 10.0.0.0/8 -> 10.1.0.0/16", "spoke-b: 10.0.0.0/8 -> 10.2.0.0/16"
	waits := opererr.Wrap(fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits), "the old rules stay", "the kernel refuses", "sudo dmesg")
	final, operator, hold := dataplane.PolicyRoleCatchAll.String(), dataplane.PolicyRoleOperator.String(), dataplane.PolicyRoleTunnelHold.String()
	for name, tt := range map[string]struct {
		refuse func(dp *kernelTakeoverDP, err error)
		holds  []string
		retry  []string
	}{
		"no list": {
			refuse: func(dp *kernelTakeoverDP, err error) { dp.unlisted = err },
			retry:  []string{"list", final, operator, "round 1", hold, "settle"},
		},
		"an old bypass that stays": {
			refuse: func(dp *kernelTakeoverDP, err error) { dp.passStays = err },
			holds:  []string{holdB},
			retry:  []string{"list", "round 1", hold, "settle"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			dp := &kernelTakeoverDP{}
			tt.refuse(dp, waits)
			loadFailClosedBackend(t, dp)
			state := applyTestState(t)
			logged := &ikeGuardLog{}
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			t.Cleanup(state.stopAllPeers)
			if err := state.applyConfig(kernelTakeoverConfig(t), applyStartup); err != nil {
				t.Fatalf("the start answers %v, and Ze always starts", err)
			}
			state.allPluginsReady()
			stillWaits := func(step string) {
				t.Helper()
				dp.wantHolds(t, step, tt.holds...)
				if state.startupCfg == nil || holdSessionOf(state, "spoke-a") != nil || holdSessionOf(state, "spoke-b") != nil {
					t.Errorf("%s: a peer started", step)
				}
				if state.reCtx.Load() != nil {
					t.Errorf("%s: an operator `clear` could start the peers", step)
				}
				if slices.Contains(dp.calls, "settle") {
					t.Errorf("%s: the engine did %v, and the old tunnel entry has to stay", step, dp.calls)
				}
				found := state.takeoverFindings(time.Now())
				if len(found) != 1 || found[0].Code != codeDoctorIPsecTakeoverWaits {
					t.Errorf("%s: the doctor reports %+v", step, found)
				}
				// The old rules are in force, so no entry of the configuration is reported as missing.
				if missing := answerSPDInstall(state); len(missing) != 0 {
					t.Errorf("%s: the doctor reports %+v beside the wait", step, missing)
				}
				for _, line := range []string{"NOT in force", "could not install operator SPD policy"} {
					if strings.Contains(logged.String(), line) {
						t.Errorf("%s: the log says %q, and the old rules decide", step, line)
					}
				}
			}
			stillWaits("the start")
			if !state.oldRulesFound && tt.holds == nil {
				t.Error("a list that failed does not count as old rules")
			}
			if err := state.applyConfig(kernelTakeoverConfig(t), applyReload); !errors.Is(err, dataplane.ErrTakeoverWaits) {
				t.Errorf("a commit answers %v, want that it is refused", err)
			}
			stillWaits("the refused commit")
			state.retryRefusedFinalEntries()
			stillWaits("a pass without an answer")
			if got := strings.Count(logged.String(), `msg="ike: the old rules stay"`); got != 1 {
				t.Errorf("the cause is logged %d times, want once: %s", got, logged)
			}

			dp.unlisted, dp.passStays, dp.calls = nil, nil, nil
			state.retryRefusedFinalEntries()
			if !slices.Equal(dp.calls, tt.retry) {
				t.Errorf("the pass did %v, want %v", dp.calls, tt.retry)
			}
			dp.wantHolds(t, "the pass", holdA, holdB)
			if holdSessionOf(state, "spoke-a") == nil || holdSessionOf(state, "spoke-b") == nil {
				t.Error("the peers did not start with the pass")
			}
			if state.finalEntryRetryDue() {
				t.Error("the timer goes on, and nothing waits")
			}
		})
	}
}

// METHOD: the kernel does not list its rules, and a peer binds an XFRM interface. The daemon
// starts and an address event comes. Then the kernel answers, and the timer fires.
func TestInterfaceEntriesWaitWithTheTakeover(t *testing.T) {
	facts := stubBoundInterfaces(t).facts["vti0"]
	dp := &kernelTakeoverDP{unlisted: opererr.Wrap(fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits),
		"the old rules stay", "the kernel refuses", "sudo dmesg")}
	state, logged := startWithNoWorker(t, dp, boundConfig(t, "vti0"))
	stillWaits := func(step string) {
		t.Helper()
		if missing := answerSPDInstall(state); len(missing) != 0 {
			t.Errorf("%s: the doctor reports %+v beside the wait", step, missing)
		}
		for _, line := range []string{"NOT in force", "could not install an SPD exemption"} {
			if strings.Contains(logged.String(), line) {
				t.Errorf("%s: the log says %q, and Ze only waits", step, line)
			}
		}
		if _, held := guards.heldSpec("vti0"); held {
			t.Errorf("%s: the guard is in, and its table can be that of another Ze", step)
		}
	}
	stillWaits("the start")
	state.applyMu.Lock()
	state.followXFRMInterfaces(dp)
	state.applyMu.Unlock()
	stillWaits("an address event")

	dp.unlisted, dp.calls = nil, nil
	state.retryRefusedFinalEntries()
	in := make(map[spdSelector]bool, len(dp.live))
	for key := range dp.live {
		p := dp.live[key]
		in[selectorOf(&p)] = true
	}
	wanted := slices.Concat(interfaceSPDCatchAll(facts.ifID), xfrmInterfaceExemptions(facts, true))
	for i := range wanted {
		p := &wanted[i]
		if p.Dir == dataplane.SADirFwd {
			continue // The forwarding default can stand for it.
		}
		if !in[selectorOf(p)] {
			t.Errorf("after the wait the dataplane lacks the %s entry from %s at if_id %d", dirLabel(p.Dir), p.Src, p.IfID)
		}
	}
	final := slices.Index(dp.calls, dataplane.PolicyRoleInterfaceCatchAll.String())
	exemption := slices.Index(dp.calls, dataplane.PolicyRoleInterfaceExemption.String())
	settle := slices.Index(dp.calls, "settle")
	if final < 0 || exemption < final || settle < exemption {
		t.Errorf("the pass did %v, want the final entry of the interface, its exemptions, and then the settlement", dp.calls)
	}
	if _, held := guards.heldSpec("vti0"); !held {
		t.Error("the guard is not in after the wait")
	}
	if state.finalEntryRetryDue() {
		t.Error("the timer goes on, and nothing waits")
	}
}

// noIPsec is the configuration that is left when a commit deletes `vpn ipsec`.
func noIPsec(t *testing.T) *ipsec.IPsecConfig {
	t.Helper()
	cfg := &ipsec.IPsecConfig{Unmatched: dataplane.SPActionBypass, ApplicationOverride: ipsec.ApplicationOverrideAllow}
	if !isEmptyIPsecConfig(cfg) {
		t.Fatal("the configuration still has IPsec, so the test proves nothing")
	}
	return cfg
}

// VALIDATES: an operator can delete `vpn ipsec` while the takeover waits, and a rollback of that
// commit waits on and starts the peers once the kernel answers.
// PREVENTS: a second Ze whose operator cannot take IPsec out of it again.
// METHOD: the kernel does not list its rules, or does not delete an old bypass. The daemon starts,
// and a commit deletes `vpn ipsec`. In the first case another plugin then refuses that commit.
func TestDeletionGoesThroughWhileTheTakeoverWaits(t *testing.T) {
	waits := opererr.Wrap(fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits), "the old rules stay", "the kernel refuses", "sudo dmesg")
	for name, dp := range map[string]*kernelTakeoverDP{
		"no list": {unlisted: waits}, "an old bypass that stays": {passStays: waits},
	} {
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			loadFailClosedBackend(t, dp)
			state := applyTestState(t)
			t.Cleanup(state.stopAllPeers)
			if err := state.applyConfig(kernelTakeoverConfig(t), applyStartup); err != nil {
				t.Fatal(err)
			}
			state.allPluginsReady()
			if err := state.applyConfig(noIPsec(t), applyReload); err != nil {
				t.Fatalf("the deletion answers %v, want that it goes through", err)
			}
			dp.wantHolds(t, "the deletion")
			if dp.unlisted == nil {
				return
			}
			if len(dp.live) != 0 {
				t.Errorf("the deletion put %d rules in beside those that Ze could not read", len(dp.live))
			}

			state.txOpen = true // As applyReloadWithBackendSwitch leaves it, until the end of the commit.
			if err := state.applyConfig(kernelTakeoverConfig(t), applyReload); err != nil {
				t.Fatalf("the rollback answers %v, want that it goes through", err)
			}
			state.endTransaction()
			if holdSessionOf(state, "spoke-a") != nil {
				t.Error("the rollback started a peer, and the takeover still waits")
			}
			dp.unlisted = nil
			state.retryRefusedFinalEntries()
			if holdSessionOf(state, "spoke-a") == nil || holdSessionOf(state, "spoke-b") == nil {
				t.Error("the kernel answered, and the peers did not start")
			}
		})
	}
}

// VALIDATES: AC-10: after a refused first commit the log names a command that works there, and no
// rule stays when the dataplane answered late that it had no old one.
// PREVENTS: an operator who restarts a plugin that his configuration does not have.
// METHOD: an engine with a tunnel ends before it is in service, on a dataplane like the kernel and
// on one like VPP.
func TestRefusedFirstCommitBesideOldRules(t *testing.T) {
	for backend, endsWithZe := range map[string]bool{"kernel": false, "VPP": true} {
		t.Run("old rules on "+backend, func(t *testing.T) {
			state := startWithTunnel(t, &endingDP{endsWithZe: endsWithZe, oldRules: true})
			logged := &ikeGuardLog{}
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			state.shutdown(state.log)
			got := logged.String()
			if !strings.Contains(got, codeOldRulesKept) || strings.Contains(got, startEngineAgain) {
				t.Errorf("the log does not say that rules stay, or names a plugin that is not there: %s", got)
			}
			if named := strings.Contains(got, dataplane.RemoveKernelRulesCommand); named == endsWithZe {
				t.Errorf("the log names the command for the kernel: %v: %s", named, got)
			}
		})
		t.Run("a late answer without old rules on "+backend, func(t *testing.T) {
			dp := &endingDP{endsWithZe: endsWithZe, noneOld: true, waits: fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits)}
			state := startWithTunnel(t, dp)
			if len(dp.live) == 0 {
				t.Fatal("the start put no rule in, so the end proves nothing")
			}
			state.shutdown(state.log)
			if len(dp.live) != 0 || dp.left {
				t.Errorf("%d rules of the refused commit are left", len(dp.live))
			}
		})
	}
}

// METHOD: a commit that changes the backend is refused, and the backend of before, loaded again,
// cannot take its rules over yet: another Ze got the sign meanwhile. Then that one ends.
// MUTATION: without the apply as at a start in restoreBackendLocked the timer does nothing, and the
// router has no final entry and no tunnel until somebody commits.
func TestRestoredBackendThatWaitsIsTriedAgain(t *testing.T) {
	resetSPDLeft(t)
	dp := &kernelTakeoverDP{unlisted: opererr.Wrap(dataplane.ErrTakeoverWaits, "another Ze uses the rules", "no reason", "ps")}
	name := "test-ike-restore-waits-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	if err := dataplane.Register(name, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	state := applyTestState(t)
	t.Cleanup(state.stopAllPeers)
	state.pluginsReady = true
	cfg := kernelTakeoverConfig(t)
	state.applied = cfg
	state.applyMu.Lock()
	err := state.restoreBackendLocked(name, cfg)
	state.applyMu.Unlock()
	if err != nil {
		t.Fatalf("the restore answers %v, want that it waits as a start does", err)
	}
	if state.takeoverRefused == nil || holdSessionOf(state, "spoke-a") != nil {
		t.Fatal("the restore does not wait for the other Ze, so the test proves nothing")
	}
	if !state.wantsFinalEntryRetry() {
		t.Fatal("the timer does not try again, so no final entry goes in")
	}
	dp.unlisted = nil
	state.retryRefusedFinalEntries()
	if !slices.Contains(dp.calls, dataplane.PolicyRoleCatchAll.String()) || state.takeoverRefused != nil {
		t.Errorf("after the other Ze ended the engine did %v, and waits for %v", dp.calls, state.takeoverRefused)
	}
	if holdSessionOf(state, "spoke-a") == nil {
		t.Error("the peers do not start once the rules are in")
	}
}

// METHOD: an ordinary start, and a first apply that comes as a commit.
func TestRoundOneComesBeforeTheHolds(t *testing.T) {
	for name, phase := range map[string]applyPhase{"start": applyStartup, "commit": applyReload} {
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			dp := &kernelTakeoverDP{}
			loadFailClosedBackend(t, dp)
			state := applyTestState(t)
			t.Cleanup(state.stopAllPeers)
			if err := state.applyConfig(kernelTakeoverConfig(t), phase); err != nil {
				t.Fatal(err)
			}
			want := []string{"list", dataplane.PolicyRoleCatchAll.String(), dataplane.PolicyRoleOperator.String(), "round 1",
				dataplane.PolicyRoleTunnelHold.String(), "settle"}
			if !slices.Equal(dp.calls, want) {
				t.Errorf("the apply did %v, want %v", dp.calls, want)
			}
		})
	}
}

// METHOD: the kernel refuses a hold or the final entry for a reason of its own, so that the old
// entry on that selector is the only one.
func TestSettlementWaitsForARefusedEntry(t *testing.T) {
	for name, role := range map[string]dataplane.PolicyRole{
		"a hold": dataplane.PolicyRoleTunnelHold, "the final entry": dataplane.PolicyRoleCatchAll,
	} {
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			dp := &refusingTakeoverDP{role: role, refusal: errors.New("no memory for a policy")}
			loadFailClosedBackend(t, dp)
			state := applyTestState(t)
			t.Cleanup(state.stopAllPeers)
			if err := state.applyConfig(kernelTakeoverConfig(t), applyStartup); err != nil {
				t.Fatal(err)
			}
			if slices.Contains(dp.calls, "settle") {
				t.Error("the old entry went, and its successor is not in")
			}
			state.allPluginsReady()
			if holdSessionOf(state, "spoke-a") == nil {
				t.Error("the refused entry held the peers back")
			}
			dp.refusal = nil
			state.retryRefusedFinalEntries()
			if !slices.Contains(dp.calls, "settle") {
				t.Errorf("the pass did %v, want the settlement once the entry is in", dp.calls)
			}
		})
	}
}

// refusingTakeoverDP is kernelTakeoverDP that refuses the entries of one role.
type refusingTakeoverDP struct {
	kernelTakeoverDP
	role    dataplane.PolicyRole
	refusal error
}

func (d *refusingTakeoverDP) InstallPolicy(p dataplane.SPParams) error {
	if d.refusal != nil && p.Role == d.role {
		return d.refusal
	}
	return d.kernelTakeoverDP.InstallPolicy(p)
}
