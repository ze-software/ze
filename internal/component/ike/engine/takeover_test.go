// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-4, AC-11, AC-16 and A-4, the part of the
// engine: the holds come before the operator entries, the old rules end before the peers
// start, a whole Child SA alone ends the holds of its peer, and the commit check covers each
// hold.
// PREVENTS: a peer that starts beside the keys of a ze that is gone, a tunnel opened by half a
// Child SA, and a refused commit that leaves its holds behind.

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// takeoverDP models VPP beside the rules of an earlier ze. calls names what the engine asked
// for, in order, one word for each run of the same.
type takeoverDP struct {
	bindFinalsDP
	waits   error
	outcome dataplane.OldRules
	calls   []string
	held    [][]dataplane.HeldPeer
	// operator is what the last HoldTunnels was told about `vpn ipsec policy`.
	operator []dataplane.SPParams
	// holding and stuck are what Holds answers.
	holding []dataplane.TunnelHold
	stuck   []dataplane.LeftRule
	// inForce is each tunnel that the engine reported, with the entries that were in by then.
	inForce []tunnelReport
	// judged are the interfaces where the rules are in force, in the order of their binds, and
	// releaseErr refuses to take them off one. watched must be one of them at each call, and
	// unjudged are the calls that did not find it there.
	judged     []string
	releaseErr error
	watched    string
	unjudged   []string
	// mu guards judged for the one test where the engine runs on its own goroutines.
	mu sync.Mutex
}

// judgedNow answers the interfaces where the rules are in force, while an engine runs.
func (d *takeoverDP) judgedNow() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.judged)
}

// operatorEntries counts the operator entries that are in force.
func (d *takeoverDP) operatorEntries() int {
	count := 0
	for key := range d.live {
		if d.live[key].Role == dataplane.PolicyRoleOperator {
			count++
		}
	}
	return count
}

type tunnelReport struct {
	peer               string
	policies, standing int
}

var _ dataplane.TunnelTakeover = (*takeoverDP)(nil)

func (d *takeoverDP) noteLocked(call string) {
	if d.watched != "" && !slices.Contains(d.judged, d.watched) {
		d.unjudged = append(d.unjudged, call)
	}
	if len(d.calls) == 0 || d.calls[len(d.calls)-1] != call {
		d.calls = append(d.calls, call)
	}
}

func (d *takeoverDP) note(call string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.noteLocked(call)
}

func (d *takeoverDP) BindPolicyInterface(name string, finals []dataplane.SPParams, bestEffort bool) (bindErr, finalsErr error) {
	d.note("bind")
	bindErr, finalsErr = d.bindFinalsDP.BindPolicyInterface(name, finals, bestEffort)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bound == name && !slices.Contains(d.judged, name) {
		d.judged = append(d.judged, name)
	}
	return bindErr, finalsErr
}

func (d *takeoverDP) SetPolicyInterface(name string) error {
	if name == "" {
		d.mu.Lock()
		d.noteLocked("clear")
		d.judged = nil
		d.mu.Unlock()
	}
	return d.bindFinalsDP.SetPolicyInterface(name)
}

func (d *takeoverDP) ReleaseOldInterfaces() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.judged) < 2 {
		return nil
	}
	d.noteLocked("release")
	if d.releaseErr != nil {
		return d.releaseErr
	}
	d.judged = []string{d.bound}
	return nil
}

func (d *takeoverDP) InstallPolicy(p dataplane.SPParams) error {
	if p.Role == dataplane.PolicyRoleOperator {
		if d.waits != nil {
			return d.waits
		}
		d.note("operator")
	}
	return d.bindFinalsDP.InstallPolicy(p)
}

func (d *takeoverDP) HoldTunnels(peers []dataplane.HeldPeer, operator []dataplane.SPParams) (bool, error) {
	d.note("hold")
	d.operator = operator
	if d.waits != nil {
		return false, d.waits
	}
	d.held = append(d.held, peers)
	return len(d.held) == 1, nil
}

func (d *takeoverDP) Holds() (waiting []dataplane.TunnelHold, left []dataplane.LeftRule) {
	return d.holding, d.stuck
}

func (d *takeoverDP) RemoveOldPasses() error { return nil }

func (d *takeoverDP) SettleOldRules() dataplane.OldRules {
	d.note("settle")
	return d.outcome
}

func (d *takeoverDP) TunnelInForce(peer string, policies []dataplane.SPParams) error {
	d.inForce = append(d.inForce, tunnelReport{peer: peer, policies: len(policies), standing: len(d.installed)})
	return nil
}

func takeoverConfig(t *testing.T, priority uint32, entry string) *ipsec.IPsecConfig {
	t.Helper()
	cfg := finalEntryConfig(t, dataplane.SPActionBypass, failClosedBypassEntry(t, entry, "192.0.2.0/24"))
	cfg.Peers = map[string]ipsec.SiteToSitePeer{
		"branch": {Name: "branch", RemoteAddress: "198.51.100.1", PolicyPriority: priority},
	}
	return cfg
}

// METHOD: VPP refuses the hold at the start. Once every plugin is ready no peer starts, and
// none can be started by hand. Then VPP accepts it, and the timer does the takeover in the
// order of a start. An old rule that VPP does not remove holds no peer back.
func TestOldRulesAreSettledBeforeThePeers(t *testing.T) {
	dp := &takeoverDP{waits: fmt.Errorf("%w: the hold is refused", dataplane.ErrTakeoverWaits)}
	dp.requireIface = true
	w := startFinalEntryWorker(t, dp)
	w.start(t, takeoverConfig(t, 2000, "let-in"))
	w.waitArmed(t)
	w.settle(t)
	w.locked(func() {
		w.state.allPluginsReady()
		if w.state.startupCfg == nil {
			t.Error("the peers started before the takeover")
		}
		if w.state.reCtx.Load() != nil {
			t.Error("an operator `clear` could start the peers before the takeover")
		}
		if slices.Contains(dp.calls, "settle") || slices.Contains(dp.calls, "operator") {
			t.Errorf("while the takeover waits the engine did %v", dp.calls)
		}
		dp.waits, dp.calls = nil, nil
		dp.outcome.Refused = []dataplane.LeftRule{{Problem: "one old entry", Fix: "remove it"}}
	})

	w.fireTimer(t)
	w.waitArmed(t) // The rule that is left keeps the timer going.
	w.locked(func() {
		if want := []string{"bind", "hold", "operator", "settle"}; !slices.Equal(dp.calls, want) {
			t.Errorf("the takeover did %v, want %v", dp.calls, want)
		}
		if w.state.startupCfg != nil {
			t.Error("the peers did not start after the takeover")
		}
		if w.state.reCtx.Load() == nil {
			t.Error("an operator `clear` cannot start the peers after the takeover")
		}
		if len(w.state.spdRefused) != 0 {
			t.Errorf("the operator entries %v are still out", w.state.spdRefused)
		}
	})
	logged := w.logged.String()
	wantErrorLines(t, logged, "cannot bind IPsec SPD to interface wan0", 1)
	for _, line := range []string{"took over the IPsec rules", "ike peers started", "one old entry"} {
		if strings.Count(logged, line) != 1 {
			t.Errorf("%q is logged %d times, want once", line, strings.Count(logged, line))
		}
	}
}

// METHOD: an ordinary start, where the settlement comes before the callback that starts the
// peers.
func TestStartSettlesBeforeThePeers(t *testing.T) {
	dp := &takeoverDP{}
	dp.requireIface = true
	w := startFinalEntryWorker(t, dp)
	w.start(t, takeoverConfig(t, 2000, "let-in"))
	w.locked(func() {
		if len(dp.calls) < 4 || !slices.Equal(dp.calls[:4], []string{"bind", "hold", "operator", "settle"}) {
			t.Errorf("the start did %v", dp.calls)
		}
		w.state.allPluginsReady()
		if w.state.startupCfg != nil {
			t.Error("the peers did not start")
		}
	})
}

// METHOD: a Child SA goes in whole, and one that the dataplane refuses at its outbound entry.
func TestHoldEndsWithItsTunnelOrPeer(t *testing.T) {
	t.Run("whole", func(t *testing.T) {
		dp := &takeoverDP{}
		if _, err := createFirstChildSA(testSA(), testESPGroup(), "10.0.0.1", "10.0.0.2", 0, dp, slogutil.DiscardLogger()); err != nil {
			t.Fatal(err)
		}
		if len(dp.inForce) != 1 {
			t.Fatalf("the engine reported %+v, want one tunnel", dp.inForce)
		}
		if got := dp.inForce[0]; got.peer != "test-peer" || got.policies == 0 || got.standing != got.policies {
			t.Errorf("the tunnel was reported as %+v, want every entry in before it", got)
		}
	})
	t.Run("refused half way", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &takeoverDP{}
		dp.policyIfaceDP.installErr = func(p dataplane.SPParams) error {
			if p.Dir == dataplane.SADirOut {
				return errors.New("refused by the test")
			}
			return nil
		}
		if _, err := createFirstChildSA(testSA(), testESPGroup(), "10.0.0.1", "10.0.0.2", 0, dp, slogutil.DiscardLogger()); err == nil {
			t.Fatal("half a Child SA counts as one")
		}
		if len(dp.inForce) != 0 {
			t.Errorf("half a Child SA ended the holds: %+v", dp.inForce)
		}
	})

	t.Run("commits", func(t *testing.T) {
		resetSPDLeft(t)
		previous := resolveInterfaceAddrFn
		resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
		t.Cleanup(func() { resolveInterfaceAddrFn = previous })
		dp := &takeoverDP{}
		dp.requireIface = true
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		if err := state.applyConfig(takeoverConfig(t, 2000, "let-in"), applyStartup); err != nil {
			t.Fatal(err)
		}
		ranks := func() []int {
			var ranks []int
			for _, peers := range dp.held {
				if len(peers) == 0 {
					ranks = append(ranks, 0)
					continue
				}
				ranks = append(ranks, peers[0].Policies[0].Priority)
			}
			return ranks
		}

		dp.held, dp.calls = nil, nil
		dp.policyIfaceDP.installErr = func(p dataplane.SPParams) error {
			if p.Role == dataplane.PolicyRoleOperator {
				return errors.New("refused by the test")
			}
			return nil
		}
		if err := state.applyConfig(takeoverConfig(t, 700, "another"), applyReload); err == nil {
			t.Fatal("the commit with a refused entry was accepted")
		}
		if want := []int{700, 2000}; !slices.Equal(ranks(), want) || dp.calls[len(dp.calls)-1] != "settle" {
			t.Errorf("the refused commit made holds at %v and ended with %v, want those of %v", ranks(), dp.calls, want)
		}

		dp.held, dp.calls = nil, nil
		dp.policyIfaceDP.installErr = nil
		if err := state.applyConfig(takeoverConfig(t, 700, "another"), applyReload); err != nil {
			t.Fatal(err)
		}
		if want := []int{700}; !slices.Equal(ranks(), want) || dp.calls[len(dp.calls)-1] != "settle" {
			t.Errorf("the accepted commit made holds at %v and ended with %v", ranks(), dp.calls)
		}
		if at := slices.Index(dp.calls, "operator"); at < slices.Index(dp.calls, "hold") {
			t.Errorf("the commit did %v, want the hold before the operator entries", dp.calls)
		}

		dp.held = nil
		without := takeoverConfig(t, 700, "another")
		without.Peers = nil
		if err := state.applyConfig(without, applyReload); err != nil {
			t.Fatal(err)
		}
		if want := []int{0}; !slices.Equal(ranks(), want) {
			t.Errorf("the commit that deletes the peer made holds at %v", ranks())
		}
	})
}

// METHOD: for each form of a peer, an operator entry takes the place of each of its holds, and
// of a part of it. The commit check of today refuses them all.
func TestCommitCheckCoversEveryHold(t *testing.T) {
	prefix := func(cidr string) *net.IPNet {
		_, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	https := ipsec.PortSelector{Form: ipsec.PortSingle, Port: 443}
	for name, peer := range map[string]ipsec.SiteToSitePeer{
		"no selector": {},
		"networks":    {TrafficSelectors: []ipsec.TrafficSelectorPolicy{{LocalPrefix: prefix("10.1.0.0/16"), LocalPort: ipsec.AnyPort(), RemotePrefix: prefix("10.2.0.0/16"), RemotePort: ipsec.AnyPort()}}},
		"IPv6":        {TrafficSelectors: []ipsec.TrafficSelectorPolicy{{LocalPrefix: prefix("2001:db8:1::/48"), LocalPort: ipsec.AnyPort(), RemotePrefix: prefix("2001:db8:2::/48"), RemotePort: ipsec.AnyPort()}}},
		"one side":    {TrafficSelectors: []ipsec.TrafficSelectorPolicy{{RemotePrefix: prefix("10.2.0.0/16"), LocalPort: ipsec.AnyPort(), RemotePort: ipsec.AnyPort()}}},
		"a port":      {TrafficSelectors: []ipsec.TrafficSelectorPolicy{{LocalPrefix: prefix("10.1.0.0/16"), LocalPort: ipsec.AnyPort(), RemotePrefix: prefix("10.2.0.0/16"), RemotePort: https, Protocol: 6}}},
		"transport":   {Mode: dataplane.ModeTransport, TrafficSelectors: []ipsec.TrafficSelectorPolicy{{LocalPrefix: prefix("10.1.0.1/32"), LocalPort: ipsec.AnyPort(), RemotePrefix: prefix("10.2.0.1/32"), RemotePort: ipsec.AnyPort()}}},
	} {
		t.Run(name, func(t *testing.T) {
			peer.PolicyPriority = 2000
			cfg := &ipsec.IPsecConfig{Peers: map[string]ipsec.SiteToSitePeer{"branch": peer}}
			held := heldPeersOf(cfg)
			if len(held) != 1 || len(held[0].Policies) < 2 {
				t.Fatalf("the holds are made from %+v, want each selector in and out", held)
			}
			for _, hold := range held[0].Policies {
				entry := ipsec.SPDPolicy{Name: "tie", Action: dataplane.SPActionBypass, Order: 2000, Direction: ipsec.SPDDirOut,
					LocalPrefix: hold.Src, RemotePrefix: hold.Dst, LocalPort: ipsec.AnyPort(), RemotePort: ipsec.AnyPort(), Protocol: hold.UpperProto}
				if hold.Dir == dataplane.SADirIn {
					entry.Direction, entry.LocalPrefix, entry.RemotePrefix = ipsec.SPDDirIn, hold.Dst, hold.Src
				}
				cfg.Policies = map[string]ipsec.SPDPolicy{"tie": entry}
				if err := verifySPDOrder(cfg); err == nil {
					t.Errorf("an operator entry beside the hold %v -> %v (direction %d) is accepted", hold.Src, hold.Dst, hold.Dir)
				}
			}
		})
	}
}

// METHOD: the WAN interface is made again while ze runs, which the dataplane answers with "not
// bound". The address event binds it again, and when that is refused, the timer does.
func TestRemadeWANInterfaceIsBoundAgain(t *testing.T) {
	dp := &takeoverDP{}
	dp.requireIface = true
	w := startFinalEntryWorker(t, dp)
	w.start(t, takeoverConfig(t, 2000, "let-in"))
	w.settle(t)

	w.locked(func() { dp.bound = "" })
	w.settle(t)
	w.locked(func() {
		if dp.bound != "wan0" {
			t.Error("the address event did not bind the interface again")
		}
		dp.bound = ""
		dp.setErr = func(string) error { return errors.New("no answer") }
	})
	w.addressEvent(t)
	w.waitArmed(t)
	w.settle(t)
	w.locked(func() {
		if w.state.policyInterfaceRefused == nil {
			t.Error("the refused bind is not recorded")
		}
		dp.setErr = nil
	})
	w.fireTimer(t)
	w.settle(t)
	w.locked(func() {
		if dp.bound != "wan0" || w.state.policyInterfaceRefused != nil {
			t.Errorf("after the timer the interface is %q, and the refusal is %v", dp.bound, w.state.policyInterfaceRefused)
		}
	})
}

// VALIDATES: a refused commit leaves the rules on the interface of the running configuration
// all the time, and takes them off the one of the commit. When the dataplane does not answer
// for the running one, both keep them and the timer goes on.
// PREVENTS: a WAN interface without any rule during or after a commit that failed.
// METHOD: a commit moves the interface, and is refused at the hold, and at an operator entry.
// Then the dataplane refuses the interface of before too.
func TestRefusedMoveKeepsTheOldInterface(t *testing.T) {
	errRefused := errors.New("refused by the test")
	atTheHold := func(dp *takeoverDP) { dp.waits = errRefused }
	atAnEntry := func(dp *takeoverDP) {
		dp.policyIfaceDP.installErr = func(p dataplane.SPParams) error {
			if p.Role == dataplane.PolicyRoleOperator {
				return errRefused
			}
			return nil
		}
	}
	for name, tt := range map[string]struct {
		refuse func(*takeoverDP)
		// ends are the last calls of the refused commit.
		ends    []string
		unbound bool
	}{
		"at the hold":                    {refuse: atTheHold, ends: []string{"bind", "hold", "bind", "release"}},
		"at an operator entry":           {refuse: atAnEntry, ends: []string{"operator", "bind", "hold", "settle", "release"}},
		"and the old interface is taken": {refuse: atTheHold, ends: []string{"bind", "hold", "bind"}, unbound: true},
	} {
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			previous := resolveInterfaceAddrFn
			resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
			t.Cleanup(func() { resolveInterfaceAddrFn = previous })
			dp := &takeoverDP{}
			dp.requireIface = true
			loadFailClosedBackend(t, dp)
			state := applyTestState(t)
			if err := state.applyConfig(takeoverConfig(t, 2000, "let-in"), applyStartup); err != nil {
				t.Fatal(err)
			}

			dp.calls, dp.watched = nil, "wan0"
			tt.refuse(dp)
			if tt.unbound {
				dp.setErr = func(iface string) error {
					if iface == "wan0" {
						return errRefused
					}
					return nil
				}
			}
			moved := takeoverConfig(t, 2000, "another")
			moved.Interface = "wan1"
			if err := state.applyConfig(moved, applyReload); !errors.Is(err, errRefused) {
				t.Fatalf("the commit answers %v, want the refusal", err)
			}
			if len(dp.calls) < len(tt.ends) || !slices.Equal(dp.calls[len(dp.calls)-len(tt.ends):], tt.ends) {
				t.Errorf("the refused commit did %v, want it to end with %v", dp.calls, tt.ends)
			}
			if len(dp.unjudged) != 0 {
				t.Errorf("wan0 had no rules at %v", dp.unjudged)
			}
			if !tt.unbound {
				if !slices.Equal(dp.judged, []string{"wan0"}) || state.policyInterfaceRefused != nil {
					t.Errorf("after the refused commit the rules are on %q, and the recorded refusal is %v", dp.judged, state.policyInterfaceRefused)
				}
				return
			}
			if state.policyInterfaceRefused == nil || !state.wantsFinalEntryRetry() {
				t.Error("nothing reports the refused interface, or nothing tries it again")
			}
			if len(dp.judged) != 2 {
				t.Errorf("the rules are on %q, want both until the running interface answers", dp.judged)
			}
			dp.setErr, dp.waits = nil, nil
			state.retryRefusedFinalEntries()
			if !slices.Equal(dp.judged, []string{"wan0"}) || state.policyInterfaceRefused != nil {
				t.Errorf("after the timer the rules are on %q, and the refusal is %v", dp.judged, state.policyInterfaceRefused)
			}
		})
	}
}

// startMoveState starts an engine on dp with cfg, as the only backend that it knows.
func startMoveState(t *testing.T, dp *takeoverDP, cfg *ipsec.IPsecConfig) *ikeEngineState {
	t.Helper()
	resetSPDLeft(t)
	previous := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = previous })
	dp.requireIface = true
	loadFailClosedBackend(t, dp)
	state := applyTestState(t)
	state.loadedBackend = moveBackend
	if err := state.applyConfig(cfg, applyStartup); err != nil {
		t.Fatal(err)
	}
	return state
}

// moveBackend is the name under which startMoveState knows its backend.
const moveBackend = "the backend under test"

func refusesOperatorEntries(p dataplane.SPParams) error {
	if p.Role == dataplane.PolicyRoleOperator {
		return errSPDRefusedByTest
	}
	return nil
}

// VALIDATES: a refused first interface is undone by what the running configuration is: without
// `vpn ipsec` the rules leave the interface, and with the block and no interface nothing is
// unbound, because old rules can be in force there.
// PREVENTS: a router that drops everything after a commit that failed, and old tunnels whose
// traffic leaves in the clear.
// METHOD: a commit that names wan0 is refused at an operator entry, on each running
// configuration.
func TestRefusedFirstInterfaceIsUndone(t *testing.T) {
	t.Run("no vpn ipsec", func(t *testing.T) {
		dp := &takeoverDP{}
		state := startMoveState(t, dp, ipsec.EmptyConfig())
		dp.policyIfaceDP.installErr = refusesOperatorEntries
		cfg := takeoverConfig(t, 2000, "let-in")
		cfg.Unmatched = dataplane.SPActionDiscard
		if err := state.applyReloadWithBackendSwitch(cfg, moveBackend); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answers %v, want the refusal", err)
		}
		if len(dp.judged) != 0 || len(dp.live) != 0 || state.spdApplied {
			t.Errorf("after the refused commit the rules are on %q, with %d entries", dp.judged, len(dp.live))
		}
	})
	t.Run("no interface", func(t *testing.T) {
		dp := &takeoverDP{}
		cfg := takeoverConfig(t, 2000, "let-in")
		cfg.Interface = ""
		state := startMoveState(t, dp, cfg)
		dp.bound, dp.judged, dp.watched = "wan0", []string{"wan0"}, "wan0"
		dp.policyIfaceDP.installErr = refusesOperatorEntries
		if err := state.applyReloadWithBackendSwitch(takeoverConfig(t, 2000, "another"), moveBackend); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answers %v, want the refusal", err)
		}
		if !slices.Equal(dp.judged, []string{"wan0"}) || len(dp.unjudged) != 0 {
			t.Errorf("after the refused commit the rules are on %q, and wan0 had none at %v", dp.judged, dp.unjudged)
		}
		if state.policyInterfaceRefused == nil || !strings.Contains(state.policyInterfaceRefused.Fix(), "set vpn ipsec interface") {
			t.Errorf("the recorded refusal is %v, want the interface that is not set", state.policyInterfaceRefused)
		}
	})
}

// VALIDATES: the interface that a commit leaves keeps its rules until every plugin has applied
// the commit, also when the commit deletes `vpn ipsec`. A rollback finds them there, and one
// that is refused leaves them there. The operator entries stay as long as the interface does.
// PREVENTS: a WAN interface without rules while another plugin refuses the commit, an operator
// who is cut off by a discard whose bypass went first, and a refused release that nobody tries
// again.
// METHOD: the calls of the transaction, with an address event in the middle.
func TestInterfaceIsReleasedWithTheTransaction(t *testing.T) {
	moved := func(t *testing.T) *ipsec.IPsecConfig {
		cfg := takeoverConfig(t, 2000, "let-in")
		cfg.Interface = "wan1"
		return cfg
	}
	deleted := func(*testing.T) *ipsec.IPsecConfig { return ipsec.EmptyConfig() }
	for name, tt := range map[string]struct {
		commit func(*testing.T) *ipsec.IPsecConfig
		// open and done are the interfaces with rules before and after the end.
		open, done []string
	}{
		"moved":   {commit: moved, open: []string{"wan0", "wan1"}, done: []string{"wan1"}},
		"deleted": {commit: deleted, open: []string{"wan0"}},
	} {
		start := func(t *testing.T) (*takeoverDP, *ikeEngineState) {
			dp := &takeoverDP{}
			state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
			dp.watched = "wan0"
			if err := state.applyReloadWithBackendSwitch(tt.commit(t), moveBackend); err != nil {
				t.Fatal(err)
			}
			state.followAddress()
			if !slices.Equal(dp.judged, tt.open) {
				t.Errorf("before the commit is complete the rules are on %q, want %q", dp.judged, tt.open)
			}
			if got := dp.operatorEntries(); got != 2 {
				t.Errorf("before the commit is complete %d operator entries are in, want both", got)
			}
			return dp, state
		}
		t.Run(name+" and committed", func(t *testing.T) {
			dp, state := start(t)
			state.endTransaction()
			if !slices.Equal(dp.judged, tt.done) {
				t.Errorf("after the commit the rules are on %q, want %q", dp.judged, tt.done)
			}
			if len(tt.done) == 0 && (len(dp.live) != 0 || state.spdApplied) {
				t.Errorf("after the commit %d entries are left", len(dp.live))
			}
		})
		t.Run(name+" and rolled back", func(t *testing.T) {
			dp, state := start(t)
			if err := state.applyReloadWithBackendSwitch(takeoverConfig(t, 2000, "let-in"), moveBackend); err != nil {
				t.Fatal(err)
			}
			state.endTransaction()
			if !slices.Equal(dp.judged, []string{"wan0"}) || len(dp.unjudged) != 0 {
				t.Errorf("after the rollback the rules are on %q, and wan0 had none at %v", dp.judged, dp.unjudged)
			}
			if got := dp.operatorEntries(); got != 2 {
				t.Errorf("after the rollback %d operator entries are in, want both", got)
			}
		})
	}

	t.Run("deleted, and the rollback is refused", func(t *testing.T) {
		dp := &takeoverDP{}
		state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
		dp.watched = "wan0"
		if err := state.applyReloadWithBackendSwitch(ipsec.EmptyConfig(), moveBackend); err != nil {
			t.Fatal(err)
		}
		dp.waits = errSPDRefusedByTest
		if err := state.applyReloadWithBackendSwitch(takeoverConfig(t, 2000, "let-in"), moveBackend); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the rollback answers %v, want the refusal", err)
		}
		if !slices.Equal(dp.judged, []string{"wan0"}) || len(dp.unjudged) != 0 || dp.operatorEntries() != 2 {
			t.Errorf("after the refused rollback the rules are on %q with %d operator entries, and wan0 had none at %v", dp.judged, dp.operatorEntries(), dp.unjudged)
		}
	})
	t.Run("a refused release", func(t *testing.T) {
		dp := &takeoverDP{releaseErr: errSPDRefusedByTest}
		state := startMoveState(t, dp, takeoverConfig(t, 2000, "let-in"))
		if err := state.applyReloadWithBackendSwitch(moved(t), moveBackend); err != nil {
			t.Fatal(err)
		}
		state.endTransaction()
		if state.releaseRefused == nil || !state.wantsFinalEntryRetry() {
			t.Error("the refused release is not recorded, or nothing tries it again")
		}
		dp.releaseErr = nil
		state.retryRefusedFinalEntries()
		if !slices.Equal(dp.judged, []string{"wan1"}) || state.releaseRefused != nil || state.wantsFinalEntryRetry() {
			t.Errorf("after the timer the rules are on %q, and the refusal is %v", dp.judged, state.releaseRefused)
		}
	})
}

// VALIDATES: the dataplane learns each operator entry of the configuration before the holds, in
// the form that is installed after them.
// PREVENTS: an entry of the operator that is taken for the hold of a peer.
func TestHoldKnowsTheOperatorEntries(t *testing.T) {
	dp := &takeoverDP{}
	dp.requireIface = true
	w := startFinalEntryWorker(t, dp)
	w.start(t, takeoverConfig(t, 2000, "let-in"))
	w.locked(func() {
		var installed []dataplane.SPParams
		for _, entry := range dp.installed {
			if entry.Role == dataplane.PolicyRoleOperator {
				installed = append(installed, entry)
			}
		}
		if len(installed) != 2 || !slices.EqualFunc(dp.operator, installed, func(a, b dataplane.SPParams) bool {
			return dataplane.PolicySelectorsEqual(a, b) && a.Priority == b.Priority && a.Action == b.Action && a.Role == b.Role
		}) {
			t.Errorf("the dataplane learned %+v, and the engine installed %+v", dp.operator, installed)
		}
	})
}

// VALIDATES: the plugin ends its transaction at a rollback and at a commit.
// PREVENTS: the interface of a refused commit that keeps the rules for ever, because no callback
// tells the engine that the transaction is over.
// METHOD: the running plugin gets a commit that moves the interface. Another plugin refuses it,
// so a rollback follows. Then the same commit is accepted by all.
func TestPluginEndsTheTransaction(t *testing.T) {
	previousOverride, previousResolve := ikeDataplaneFn, resolveInterfaceAddrFn
	ikeDataplaneFn = func() string { return "" }
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	t.Cleanup(func() { ikeDataplaneFn, resolveInterfaceAddrFn = previousOverride, previousResolve })

	dp := &takeoverDP{}
	dp.requireIface = true
	backend := "test-ike-transaction-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
	if err := dataplane.Register(backend, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
		t.Fatal(err)
	}
	on := func(iface string) []rpc.ConfigSection {
		return []rpc.ConfigSection{{
			Root: configRootVPN,
			Data: `{"vpn":{"ipsec":{"backend":"` + backend + `","interface":"` + iface + `","unmatched":"bypass","application-override":"allow"}}}`,
		}}
	}
	h := startIKEEngineHarness(t, on("wan0"))
	want := func(when string, judged ...string) {
		t.Helper()
		if got := dp.judgedNow(); !slices.Equal(got, judged) {
			t.Errorf("%s the rules are on %q, want %q", when, got, judged)
		}
	}
	move := func() {
		t.Helper()
		if out := h.verify(t, on("wan1")); out.Status != rpc.StatusOK {
			t.Fatalf("config-verify: %+v", out)
		}
		if out := h.apply(t); out.Status != rpc.StatusOK {
			t.Fatalf("config-apply: %+v", out)
		}
		want("after the apply", "wan0", "wan1")
	}

	want("after the start", "wan0")
	move()
	h.rollback(t, "tx-refused")
	want("after the rollback", "wan0")
	move()
	h.committed(t, "tx-accepted")
	want("after the commit", "wan1")
	h.shutdown(t)
}

// VALIDATES: startup applyConfig(applyStartup) defers ReleaseOldInterfaces until
// OnAllPluginsReady (allPluginsReady), so a startup failure before OnAllPluginsReady
// never tears down the previous engine's interface bindings early, while normal
// reloads after OnAllPluginsReady continue to call ReleaseOldInterfaces.
// PREVENTS: an earlier interface binding torn down during OnConfigure before the
// new engine is in service.
func TestStartupDefersReleaseOldInterfacesUntilPluginsReady(t *testing.T) {
	resetSPDLeft(t)
	previous := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = previous })

	dp := &takeoverDP{}
	dp.requireIface = true
	// Simulate an earlier Ze leaving wan0 bound before this engine binds wan1.
	dp.judged = []string{"wan0"}
	loadFailClosedBackend(t, dp)

	state := applyTestState(t)
	state.loadedBackend = moveBackend
	startCfg := takeoverConfig(t, 2000, "let-in")
	startCfg.Interface = "wan1"
	if err := state.applyConfig(startCfg, applyStartup); err != nil {
		t.Fatalf("applyConfig(startup): %v", err)
	}
	if !slices.Equal(dp.judgedNow(), []string{"wan0", "wan1"}) {
		t.Fatalf("after applyStartup before OnAllPluginsReady: judged = %q, want [wan0 wan1]", dp.judgedNow())
	}
	if slices.Contains(dp.calls, "release") {
		t.Errorf("applyStartup called ReleaseOldInterfaces before OnAllPluginsReady: calls = %v", dp.calls)
	}

	// An address event before OnAllPluginsReady must also keep wan0 bound.
	state.followAddress()
	if !slices.Equal(dp.judgedNow(), []string{"wan0", "wan1"}) {
		t.Fatalf("after followAddress before OnAllPluginsReady: judged = %q, want [wan0 wan1]", dp.judgedNow())
	}

	// OnAllPluginsReady brings the engine into service and releases wan0.
	state.applyMu.Lock()
	state.allPluginsReady()
	state.applyMu.Unlock()
	if !slices.Equal(dp.judgedNow(), []string{"wan1"}) {
		t.Fatalf("after allPluginsReady: judged = %q, want [wan1]", dp.judgedNow())
	}

	// A normal reload after OnAllPluginsReady still calls ReleaseOldInterfaces.
	reloadCfg := takeoverConfig(t, 2000, "let-in")
	reloadCfg.Interface = "wan2"
	if err := state.applyReloadWithBackendSwitch(reloadCfg, moveBackend); err != nil {
		t.Fatalf("applyReloadWithBackendSwitch: %v", err)
	}
	if !slices.Equal(dp.judgedNow(), []string{"wan1", "wan2"}) {
		t.Fatalf("while reload tx is open: judged = %q, want [wan1 wan2]", dp.judgedNow())
	}
	state.endTransaction()
	if !slices.Equal(dp.judgedNow(), []string{"wan2"}) {
		t.Fatalf("after reload endTransaction: judged = %q, want [wan2]", dp.judgedNow())
	}
}

// VALIDATES: a failed non-deletion OnConfigRollback still calls endTransaction so
// s.txOpen is cleared and ReleaseOldInterfaces is not blocked forever; emptying
// `vpn ipsec` while takeover waits retries cleanup via endApply/clearPolicyInterface
// until VPP is clean.
// PREVENTS: a failed rollback permanently wedging releaseOldInterfaces, and an
// empty-config cleanup while takeover waits leaving old rules behind.
func TestFailedRollbackAndEmptyWhileTakeoverWaits(t *testing.T) {
	t.Run("failed non-deletion rollback still ends transaction", func(t *testing.T) {
		previousOverride, previousResolve := ikeDataplaneFn, resolveInterfaceAddrFn
		ikeDataplaneFn = func() string { return "" }
		resolveInterfaceAddrFn = func(string) (string, error) { return "127.0.0.1", nil }
		t.Cleanup(func() { ikeDataplaneFn, resolveInterfaceAddrFn = previousOverride, previousResolve })

		var refuseWan0 atomic.Bool
		dp := &takeoverDP{}
		dp.requireIface = true
		dp.setErr = func(name string) error {
			if refuseWan0.Load() && name == "wan0" {
				return errSPDRefusedByTest
			}
			return nil
		}
		backend := "test-ike-failed-rb-" + strconv.FormatUint(selectorBackendSeq.Add(1), 10)
		if err := dataplane.Register(backend, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
			t.Fatal(err)
		}
		on := func(iface string) []rpc.ConfigSection {
			return []rpc.ConfigSection{{
				Root: configRootVPN,
				Data: `{"vpn":{"ipsec":{"backend":"` + backend + `","interface":"` + iface + `","unmatched":"bypass","application-override":"allow"}}}`,
			}}
		}
		h := startIKEEngineHarness(t, on("wan0"))
		if out := h.verify(t, on("wan1")); out.Status != rpc.StatusOK {
			t.Fatalf("config-verify: %+v", out)
		}
		if out := h.apply(t); out.Status != rpc.StatusOK {
			t.Fatalf("config-apply: %+v", out)
		}
		if got := dp.judgedNow(); !slices.Equal(got, []string{"wan0", "wan1"}) {
			t.Fatalf("after move apply: judged = %q, want [wan0 wan1]", got)
		}

		// Force rollback to wan0 to fail; wan1 remains applied, so txOpen must clear
		// and release wan0.
		refuseWan0.Store(true)

		raw, err := json.Marshal(struct {
			TransactionID string `json:"transaction-id"`
		}{TransactionID: "tx-rb-fail"})
		if err != nil {
			t.Fatalf("marshal config-rollback: %v", err)
		}
		if _, err := h.bridge.SendCallback(h.ctx, selectorCallbackRollback, raw); err == nil {
			t.Fatal("config-rollback succeeded, want error")
		}
		if got := dp.judgedNow(); !slices.Equal(got, []string{"wan1"}) {
			t.Errorf("after failed rollback: judged = %q, want [wan1] (txOpen must not stay stuck true)", got)
		}
		h.shutdown(t)
	})

	t.Run("emptying vpn ipsec while takeover waits retries until clean", func(t *testing.T) {
		dp := &takeoverDP{waits: fmt.Errorf("%w: the hold is refused", dataplane.ErrTakeoverWaits)}
		dp.requireIface = true
		w := startFinalEntryWorker(t, dp)
		w.start(t, takeoverConfig(t, 2000, "let-in"))
		w.waitArmed(t)
		w.settle(t)
		w.locked(func() {
			if w.state.takeoverRefused == nil {
				t.Fatal("setup: takeoverRefused = nil, want waiting takeover")
			}
		})

		if err := w.state.applyConfig(ipsec.EmptyConfig(), applyReload); err != nil {
			t.Fatalf("applyConfig(empty): %v", err)
		}
		w.state.endTransaction()
		w.locked(func() {
			if w.state.releaseRefused == nil {
				t.Error("releaseRefused = nil while holdOldTunnels fails on empty config")
			}
			if !w.state.finalEntryRetryDue() {
				t.Error("finalEntryRetryDue = false while empty-config cleanup still waits on takeover")
			}
			dp.waits = nil
		})

		w.fireTimer(t)
		deadline := time.Now().Add(finalEntryWait)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			done := false
			w.locked(func() {
				done = w.state.releaseRefused == nil && !w.state.finalEntryRetryDue()
			})
			if done {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for empty-config cleanup retry")
			}
			<-ticker.C
		}
		w.locked(func() {
			if w.state.releaseRefused != nil || w.state.takeoverRefused != nil {
				t.Errorf("after retry: releaseRefused=%v takeoverRefused=%v, want both nil",
					w.state.releaseRefused, w.state.takeoverRefused)
			}
			if w.state.finalEntryRetryDue() {
				t.Error("finalEntryRetryDue = true after VPP cleaned up")
			}
			if judged := dp.judgedNow(); len(judged) != 0 || len(dp.live) != 0 || w.state.spdApplied {
				t.Errorf("after cleanup: judged=%q live=%d spdApplied=%v, want clean",
					judged, len(dp.live), w.state.spdApplied)
			}
		})
	})
}
