// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-4, AC-5, AC-8, AC-9 and AC-10, the
// part of the engine: what the daemon said before the connection closed decides whether the
// rules stay, and an end that nobody announced leaves them.
// PREVENTS: a restart that sends the traffic of a tunnel in the clear, and a stop, a deleted
// `vpn ipsec` or a refused first commit that leaves rules behind.

package engine

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// endingDP is a dataplane whose rules can stay. endsWithZe makes it one like VPP, which Ze ends
// when it stops, and without it it is one like the Linux kernel.
type endingDP struct {
	bindFinalsDP
	endsWithZe bool
	oldRules   bool
	waits      error
	left       bool
	// noneOld says that the dataplane answers at the end that it had no old rule.
	noneOld bool
	// leftOld says that the engine left the old rules alone, and leftRules is what the settlement
	// could not remove.
	leftOld   bool
	leftRules []dataplane.LeftRule
	// takenBefore counts what was taken out before LeaveRules.
	takenBefore int
	// removedBound are the entries of no tunnel that went while the SPD was on its interface.
	removedBound []dataplane.SPParams
}

var (
	_ dataplane.RulesLeaver    = (*endingDP)(nil)
	_ dataplane.TunnelTakeover = (*endingDP)(nil)
)

func (d *endingDP) LeaveRules() {
	d.left = true
	d.takenBefore = len(d.removed) + len(d.removedSAs)
}
func (d *endingDP) LeaveOldRules() (bool, error) {
	if d.noneOld {
		return false, nil
	}
	d.LeaveRules()
	d.leftOld = true
	return true, nil
}
func (d *endingDP) StopLeavesRules() bool { return d.endsWithZe }

// METHOD: the backend that Ze ships for the Linux kernel says what a stop does, and
// TestHowTheEngineEnds stands on that answer. Another system has no such backend.
func TestKernelBackendLeavesNoRuleAtAStop(t *testing.T) {
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	leaver, ok := dataplane.Get().(dataplane.RulesLeaver)
	if !ok {
		t.Skip("this system has no kernel backend that can leave its rules")
	}
	state := applyTestState(t)
	state.pluginsReady = true
	state.end.heardDrain(&rpc.DrainInput{Kind: rpc.DrainKindStop})
	if got := state.rulesAtEnd(leaver); got != rulesGo {
		t.Errorf("a stop of ze answers %d for the rules in the kernel, want that they go", got)
	}
}

// METHOD: an engine ends with old rules that the kernel did not list, or did not delete, or that
// belong to another Ze. The release asks the backend once more.
func TestStopSaysWhichOldRulesAreLeft(t *testing.T) {
	inUse := fmt.Errorf("%w: %w", dataplane.ErrTakeoverWaits, &dataplane.RulesInUseError{Holder: dataplane.RulesHolder{PID: 812}})
	for name, tt := range map[string]struct {
		waits  error
		left   []dataplane.LeftRule
		warned bool
	}{
		"nothing is left":      {},
		"no list":              {waits: fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits), warned: true},
		"a delete was refused": {left: []dataplane.LeftRule{{Problem: "an old entry is there", Fix: "delete it"}}, warned: true},
		"another ze runs":      {waits: inUse},
	} {
		t.Run(name, func(t *testing.T) {
			dp := &endingDP{waits: tt.waits, leftRules: tt.left}
			state := startWithTunnel(t, dp)
			logged := &ikeGuardLog{}
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			state.end.heardDrain(&rpc.DrainInput{Kind: rpc.DrainKindStop})
			state.shutdown(state.log)
			if got := strings.Contains(logged.String(), dataplane.RemoveKernelRulesCommand); got != tt.warned {
				t.Errorf("the log names the command: %v, want %v: %s", got, tt.warned, logged)
			}
		})
	}
}

// METHOD: an engine in service ends after a restart was announced, after somebody asked for it,
// and after neither.
func TestUnannouncedEndIsAWarning(t *testing.T) {
	for name, tt := range map[string]struct {
		heard  func(end *engineEnd)
		warned bool
	}{
		"a restart of ze": {heard: func(end *engineEnd) { end.heardDrain(&rpc.DrainInput{Kind: rpc.DrainKindRestart}) }},
		"somebody asked":  {heard: func(end *engineEnd) { end.heardBye("shutdown") }},
		"a failure":       {heard: func(*engineEnd) {}, warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			state := startWithTunnel(t, &endingDP{})
			logged := &ikeGuardLog{}
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			state.pluginsReady = true
			tt.heard(&state.end)
			state.shutdown(state.log)
			if got := strings.Contains(logged.String(), codeOldRulesKept); got != tt.warned {
				t.Errorf("the log warns: %v, want %v: %s", got, tt.warned, logged)
			}
		})
	}
}

func (d *endingDP) RemovePolicyParams(p dataplane.SPParams) error {
	if d.left {
		return nil
	}
	// The entries of a tunnel go with its peer, while the final entry still decides.
	if d.bound != "" && p.Role != dataplane.PolicyRoleChildSA {
		d.removedBound = append(d.removedBound, p)
	}
	return d.bindFinalsDP.RemovePolicyParams(p)
}

// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-8 on VPP: an end that takes the rules
// out takes the SPD off its interface before the operator entries and the final entries go.
// PREVENTS: a bound SPD without its final entry, where VPP drops each packet that leaves the
// interface, also those that no tunnel covers.
// METHOD: an engine on a dataplane like VPP ends with rules that go, once without a refusal and
// once when VPP refuses the unbind. The second end still removes every rule.
// MUTATION: without leavePolicyInterface in releaseSPD the first case finds entries that went while
// the SPD was bound.
func TestReleaseTakesTheSPDOffItsInterfaceFirst(t *testing.T) {
	for name, refused := range map[string]bool{"unbound first": false, "the unbind is refused": true} {
		t.Run(name, func(t *testing.T) {
			dp := &endingDP{endsWithZe: true}
			state := startWithTunnel(t, dp)
			if dp.bound == "" || len(dp.live) == 0 {
				t.Fatalf("the start bound %q with %d rules, so the end proves nothing", dp.bound, len(dp.live))
			}
			logged := &ikeGuardLog{}
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			if refused {
				dp.setErr = func(string) error { return errSPDRefusedByTest }
			}
			state.pluginsReady = true
			state.end.heardBye(byeRemoved)

			state.shutdown(state.log)

			if len(dp.live) != 0 {
				t.Errorf("%d rules are left, want none", len(dp.live))
			}
			if got := len(dp.removedBound) > 0; got != refused {
				t.Errorf("%d rules went while the SPD was on %q: %+v", len(dp.removedBound), dp.bound, dp.removedBound)
			}
			if got := strings.Contains(logged.String(), errSPDRefusedByTest.Error()); got != refused {
				t.Errorf("the log names the refusal: %v, want %v: %s", got, refused, logged)
			}
		})
	}
}

func (d *endingDP) HoldTunnels([]dataplane.HeldPeer, []dataplane.SPParams) (bool, error) {
	return d.oldRules, d.waits
}
func (d *endingDP) RemoveOldPasses() error { return nil }

func (d *endingDP) SettleOldRules() dataplane.OldRules {
	return dataplane.OldRules{Refused: d.leftRules}
}
func (d *endingDP) TunnelInForce(string, []dataplane.SPParams) error      { return nil }
func (d *endingDP) Holds() ([]dataplane.TunnelHold, []dataplane.LeftRule) { return nil, nil }

// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart, "What goes wrong": an engine that ends
// before the dataplane said what it holds does not claim that rules are in force.
// MUTATION: without the branch for takeoverRefused in leaveSPD the log says that the rules stay.
func TestEndWhileTheTakeoverWaitsClaimsNoRules(t *testing.T) {
	state := startWithTunnel(t, &endingDP{})
	logged := &ikeGuardLog{}
	state.log = slog.New(slog.NewTextHandler(logged, nil))
	state.pluginsReady = true
	state.end.heardDrain(&rpc.DrainInput{Kind: rpc.DrainKindRestart})
	state.takeoverRefused = opererr.Wrap(dataplane.ErrTakeoverWaits, "the kernel does not answer", "no reason", "look at it")
	state.shutdown(state.log)
	if got := logged.String(); !strings.Contains(got, codeDoctorIPsecTakeoverWaits) || strings.Contains(got, "stay in force until the next") {
		t.Errorf("the log claims rules that nobody has seen: %s", got)
	}
}

// startWithTunnel starts an engine on dp, and gives it a peer whose tunnel is up.
func startWithTunnel(t *testing.T, dp *endingDP) *ikeEngineState {
	t.Helper()
	resetSPDLeft(t)
	previous := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = previous })
	dp.requireIface = dp.endsWithZe
	loadFailClosedBackend(t, dp)
	state := applyTestState(t)
	if err := state.applyConfig(takeoverConfig(t, 2000, "let-in"), applyStartup); err != nil {
		t.Fatal(err)
	}
	session := &PeerSession{peerName: "branch", stopCh: make(chan struct{}), done: make(chan struct{})}
	close(session.done)
	session.setChildSA(&ChildSA{Owner: "branch", InboundSPI: 0x101, OutboundSPI: 0x102,
		LocalAddr: net.IPv4(127, 0, 0, 1), RemoteAddr: net.IPv4(198, 51, 100, 1)})
	peersMu.Lock()
	state.peers["branch"] = session
	peersMu.Unlock()
	return state
}

// METHOD: each row of "How the engine ends" of the spec, on a dataplane like the kernel and on
// one like VPP. An engine with a tunnel ends, and the test looks at what is in the dataplane.
// The SAs are asked out at every end: the dataplane decides which of them stay.
func TestHowTheEngineEnds(t *testing.T) {
	waits := fmt.Errorf("%w: no answer", dataplane.ErrTakeoverWaits)
	for name, tt := range map[string]struct {
		drains  []rpc.DrainInput
		bye     string
		ready   bool
		old     bool
		waits   error
		kernel  bool
		withVPP bool
	}{
		"a restart of ze":                  {drains: []rpc.DrainInput{{Kind: rpc.DrainKindRestart}}, ready: true, kernel: true, withVPP: true},
		"a restart during the start":       {drains: []rpc.DrainInput{{Kind: rpc.DrainKindRestart}}, kernel: true, withVPP: true},
		"vpn ipsec is deleted":             {bye: "removed", ready: true},
		"deleted beside old rules":         {bye: "removed", ready: true, old: true},
		"deleted while ze restarts":        {bye: "removed", drains: []rpc.DrainInput{{Kind: rpc.DrainKindRestart}}, ready: true},
		"a stop of ze":                     {drains: []rpc.DrainInput{{Kind: rpc.DrainKindStop}}, ready: true, withVPP: true},
		"a stop after a takeover":          {drains: []rpc.DrainInput{{Kind: rpc.DrainKindStop}}, ready: true, old: true, withVPP: true},
		"never in service":                 {},
		"never in service, and old rules":  {old: true, kernel: true, withVPP: true},
		"never in service, no list of old": {waits: waits, kernel: true, withVPP: true},
		"nothing was said":                 {ready: true, kernel: true, withVPP: true},
		"a bye for another reason":         {bye: "shutdown", ready: true, kernel: true, withVPP: true},
		"a stop of some instances": {drains: []rpc.DrainInput{{Kind: rpc.DrainKindStop, NetworkInstances: []string{"red"}}},
			ready: true, kernel: true, withVPP: true},
	} {
		for backend, endsWithZe := range map[string]bool{"kernel": false, "VPP": true} {
			stays := tt.kernel
			if endsWithZe {
				stays = tt.withVPP
			}
			t.Run(name+" on "+backend, func(t *testing.T) {
				dp := &endingDP{endsWithZe: endsWithZe, oldRules: tt.old, waits: tt.waits}
				state := startWithTunnel(t, dp)
				state.pluginsReady = tt.ready
				for i := range tt.drains {
					state.end.heardDrain(&tt.drains[i])
				}
				if tt.bye != "" {
					state.end.heardBye(tt.bye)
				}
				before := len(dp.live)
				if before == 0 {
					t.Fatal("the start put no rule in, so the end proves nothing")
				}

				state.shutdown(state.log)

				if dp.left != stays {
					t.Errorf("the dataplane was told to leave its rules: %v, want %v", dp.left, stays)
				}
				// AC-10: an engine that was never in service leaves the old ones alone.
				if old := stays && !tt.ready && len(tt.drains) == 0; dp.leftOld != old {
					t.Errorf("the dataplane was told to leave the old rules alone: %v, want %v", dp.leftOld, old)
				}
				want := 0
				if stays {
					want = before
				}
				if len(dp.live) != want {
					t.Errorf("%d of %d rules are left, want %d", len(dp.live), before, want)
				}
				if dp.takenBefore != 0 {
					t.Errorf("%d rules or SAs went before the dataplane was told to leave them", dp.takenBefore)
				}
				if !slices.Contains(dp.removedSAs, 0x101) || !slices.Contains(dp.removedSAs, 0x102) {
					t.Errorf("the engine asked the SAs %#x out, want both of the tunnel", dp.removedSAs)
				}
			})
		}
	}
}

// METHOD: the running plugin hears the drain and the bye over its connection, which then closes.
func TestThePluginHearsHowItEnds(t *testing.T) {
	previousOverride, previousResolve := ikeDataplaneFn, resolveInterfaceAddrFn
	ikeDataplaneFn = func() string { return "" }
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	t.Cleanup(func() { ikeDataplaneFn, resolveInterfaceAddrFn = previousOverride, previousResolve })

	for name, tt := range map[string]struct {
		method string
		input  any
		stays  bool
	}{
		"restart": {method: rpc.MethodDrain, stays: true,
			input: &rpc.DrainInput{Kind: rpc.DrainKindRestart, RestartCause: rpc.DrainRestartInPlace, Deadline: time.Now().Add(time.Minute)}},
		"stop": {method: rpc.MethodDrain,
			input: &rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: time.Now().Add(time.Minute)}},
		"removed": {method: "ze-plugin-callback:bye", input: &rpc.ByeInput{Reason: byeRemoved}},
		"nothing": {stays: true},
	} {
		t.Run(name, func(t *testing.T) {
			dp := &endingDP{}
			backend := "test-ike-end-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
			if err := dataplane.Register(backend, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
				t.Fatal(err)
			}
			h := startIKEEngineHarness(t, selectorPolicySection(backend, selectorTestPolicyA, selectorTestPrefixA))
			if tt.method != "" {
				raw, err := json.Marshal(tt.input)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.bridge.SendCallback(h.ctx, tt.method, raw); err != nil {
					t.Fatalf("%s: %v", tt.method, err)
				}
			}
			h.shutdown(t)
			if dp.left != tt.stays {
				t.Errorf("the rules stay: %v, want %v", dp.left, tt.stays)
			}
			if (len(dp.live) != 0) != tt.stays {
				t.Errorf("%d rules are left, and they stay: %v", len(dp.live), tt.stays)
			}
		})
	}
}
