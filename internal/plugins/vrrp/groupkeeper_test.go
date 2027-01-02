// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- the groups follow the accepted commit
// Related: groupkeeper.go -- the handlers and the worker under test
// Related: register_reload_conformance.go -- the harness that sends the callbacks of the engine
//
// VALIDATES: spec-vrrp-follows-a-commit AC-1 to AC-4, AC-8, AC-10, AC-13 and AC-18. The
// real handlers run behind the SDK, so each transaction ID arrives as the engine sends it.
// PREVENTS: a group that starts, changes or resigns for a commit that Ze did not accept.

package vrrp

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	keeperDeadline      = 5 * time.Second
	conformanceRollback = "ze-plugin-callback:config-rollback"
)

// keeperGroup is one VRRP group on `lan` unit 0.
type keeperGroup struct {
	name string
	vrid string
	vip  string
	// owner puts the virtual address on the unit too, so the group is Active at once.
	owner bool
	// settings holds the other leaves of the group.
	settings map[string]string
}

var (
	gatewayGroup  = keeperGroup{name: "gateway", vrid: "10", vip: "192.0.2.1", owner: true}
	guestsGroup   = keeperGroup{name: "guests", vrid: "20", vip: "192.0.2.2"}
	printersGroup = keeperGroup{name: "printers", vrid: "30", vip: "192.0.2.3"}
)

func keeperTree(groups []keeperGroup) map[string]any {
	addresses := []any{"192.0.2.251/24"}
	written := map[string]any{}
	for _, g := range groups {
		if g.owner {
			addresses = append(addresses, g.vip+"/24")
		}
		leaves := map[string]any{"vrid": g.vrid, "virtual-address": []any{g.vip}}
		for name, value := range g.settings {
			leaves[name] = value
		}
		written[g.name] = leaves
	}
	family := map[string]any{"address": addresses}
	if len(written) > 0 {
		family["vrrp"] = map[string]any{"group": written}
	}
	return map[string]any{configRoot: map[string]any{
		"ethernet": map[string]any{"lan": map[string]any{
			"unit": map[string]any{"0": map[string]any{FamilyIPv4: family}},
		}},
	}}
}

// deviceRegistry stands in for the registry of the interface component and the kernel
// behind it. It makes a registered device at once, unless the VRID is withheld.
type deviceRegistry struct {
	mu         sync.Mutex
	withheld   map[string]bool // VRIDs whose device does not come.
	registered map[string]bool // Registered device names.
	attempts   []string        // Every registration, by VRID.
	recipes    int             // Calls of reassertDataplane.
}

func deviceVRID(dev string) string { return dev[strings.LastIndexByte(dev, '-')+1:] }

func (r *deviceRegistry) register(_ string, spec iface.MacvlanSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registered[spec.Name] = true
	r.attempts = append(r.attempts, deviceVRID(spec.Name))
	return nil
}

func (r *deviceRegistry) unregister(_, dev string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.registered, dev)
}

func (r *deviceRegistry) present(dev string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registered[dev] && !r.withheld[deviceVRID(dev)]
}

// printersVRID is the VRID of printersGroup, whose device a test can withhold.
const printersVRID = "30"

// withhold makes the device of printersGroup absent although it is registered, or gives it.
func (r *deviceRegistry) withhold(withheld bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.withheld[printersVRID] = withheld
}

// vrids answers the VRIDs of the devices that are registered now.
func (r *deviceRegistry) vrids() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.registered))
	for dev := range r.registered {
		out = append(out, deviceVRID(dev))
	}
	slices.Sort(out)
	return out
}

func (r *deviceRegistry) attemptsFor(vrid string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, attempt := range r.attempts {
		if attempt == vrid {
			count++
		}
	}
	return count
}

func (r *deviceRegistry) recipeWrites() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recipes
}

// keeperRig runs the plugin over a fake platform, and sends it what the engine sends.
type keeperRig struct {
	t       *testing.T
	h       *conformanceHarness
	eng     *engine
	clk     *sim.FakeClock
	deps    *fakeDeps
	devices *deviceRegistry
}

// newKeeperRig starts the plugin with groups. wait bounds the wait for one device, in
// real time. prepare runs before the plugin starts.
func newKeeperRig(t *testing.T, wait time.Duration, prepare func(*deviceRegistry), groups ...keeperGroup) *keeperRig {
	t.Helper()
	r := &keeperRig{
		t:       t,
		clk:     sim.NewFakeClock(time.Unix(0, 0).UTC()),
		deps:    &fakeDeps{},
		devices: &deviceRegistry{withheld: map[string]bool{}, registered: map[string]bool{}},
	}
	if prepare != nil {
		prepare(r.devices)
	}
	plat := newConformanceVRRPPlatform()
	platform := plat.platform()
	platform.createMacvlan = macvlanCreator{
		register:    r.devices.register,
		unregister:  r.devices.unregister,
		present:     r.devices.present,
		interrupted: func() error { return r.eng.interrupted() },
		timeout:     wait,
	}.create
	platform.deleteMacvlan = r.devices.unregister
	platform.reassertDataplane = func(string, string, string) {
		r.devices.mu.Lock()
		defer r.devices.mu.Unlock()
		r.devices.recipes++
	}
	deps := r.deps.deps()
	deps.parentReady = func(string, string) bool { return true }
	r.eng = newEngine(r.clk, platform, deps)

	h, err := startConformanceHarness(r.eng, plat)
	if err != nil {
		t.Fatalf("start the plugin: %v", err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Errorf("close the plugin: %v", err)
		}
	})
	r.h = h
	r.call("start", func(ctx context.Context) error { return h.start(ctx, r.sections(groups)) })
	return r
}

func (r *keeperRig) sections(groups []keeperGroup) []rpc.ConfigSection {
	r.t.Helper()
	sections, err := config.BuildPluginConfigSections(keeperTree(groups), []string{configRoot, sysctlRoot})
	if err != nil {
		r.t.Fatalf("build the sections: %v", err)
	}
	return sections
}

func (r *keeperRig) call(what string, send func(context.Context) error) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), keeperDeadline)
	defer cancel()
	if err := send(ctx); err != nil {
		r.t.Fatalf("%s: %v", what, err)
	}
}

// apply sends the check and the apply of a commit.
func (r *keeperRig) apply(groups ...keeperGroup) {
	r.t.Helper()
	r.call("apply", func(ctx context.Context) error { return r.h.applySections(ctx, r.sections(groups)) })
}

// applied says that every plugin applied the commit.
func (r *keeperRig) applied(id string) {
	r.t.Helper()
	r.call("config-committed", func(ctx context.Context) error {
		return r.h.endApply(ctx, conformanceCallbackConfigCommit, id)
	})
}

// undone asks for the undo, as the engine does when a plugin failed its apply.
func (r *keeperRig) undone(id string) {
	r.t.Helper()
	r.call("config-rollback", func(ctx context.Context) error {
		return r.h.endApply(ctx, conformanceRollback, id)
	})
}

func (r *keeperRig) receipt(id string, accepted bool) {
	r.t.Helper()
	r.call("config-complete", func(ctx context.Context) error { return r.h.sendReceipt(ctx, id, accepted) })
}

func (r *keeperRig) running() []string {
	views := r.h.host.snapshots()
	out := make([]string, 0, len(views))
	for i := range views {
		out = append(out, views[i].Group)
	}
	slices.Sort(out)
	return out
}

func (r *keeperRig) await(what string, holds func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(keeperDeadline)
	for !holds() {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s did not happen: running %v, registered %v", what, r.running(), r.devices.vrids())
		}
		time.Sleep(time.Millisecond)
	}
}

// awaitRunning waits until the worker is done and exactly these groups run.
func (r *keeperRig) awaitRunning(names ...string) {
	r.t.Helper()
	slices.Sort(names)
	r.await("the worker ends with "+strings.Join(names, ","), func() bool {
		return r.h.groups.settled() && slices.Equal(r.running(), names)
	})
}

// holdsStill asks for a pass now and then reads the groups, so a worker that would have
// acted later cannot hide behind the scheduler.
func (r *keeperRig) holdsStill(when string, names ...string) {
	r.t.Helper()
	r.h.groups.pass()
	slices.Sort(names)
	if got := r.running(); !slices.Equal(got, names) {
		r.t.Fatalf("%s: running %v, want %v", when, got, names)
	}
}

// resigned reports whether any group sent an advertisement with priority 0.
func (r *keeperRig) resigned() bool {
	got := r.deps.snapshot()
	return slices.ContainsFunc(got.adverts, func(a sentAdvert) bool { return a.priority == 0 })
}

// awaitAdvert advances the clock by one interval and waits for an advertisement with the
// priority of an address owner.
func (r *keeperRig) awaitAdvert() {
	r.t.Helper()
	r.await("the first advertisement", func() bool { return len(r.deps.snapshot().adverts) > 0 })
	before := len(r.deps.snapshot().adverts)
	if !r.clk.AwaitTimers(1, keeperDeadline) {
		r.t.Fatal("the Active group armed no advertisement timer")
	}
	r.clk.Add(time.Second)
	r.await("the next advertisement", func() bool { return len(r.deps.snapshot().adverts) > before })
	adverts := r.deps.snapshot().adverts
	if last := adverts[len(adverts)-1].priority; last != 255 {
		r.t.Fatalf("the last advertisement has priority %d, want 255", last)
	}
}

// TestVRRPAppliesWhenTheCommitIsAccepted proves that a commit that adds three groups
// waits for no device, and that the groups start with its receipt.
//
// VALIDATES: AC-1 and AC-2.
// PREVENTS: an apply that waits for a device that comes only after the commit.
func TestVRRPAppliesWhenTheCommitIsAccepted(t *testing.T) {
	r := newKeeperRig(t, keeperDeadline, nil)
	r.apply(gatewayGroup, guestsGroup, printersGroup)
	r.holdsStill("after the apply")
	r.applied("tx-1")
	r.holdsStill("after every plugin applied")
	if got := r.devices.vrids(); len(got) != 0 {
		t.Fatalf("devices %v are registered before the receipt, want none", got)
	}

	r.receipt("tx-1", true)
	r.awaitRunning("gateway", "guests", "printers")
	if got, want := r.devices.vrids(), []string{"10", "20", "30"}; !slices.Equal(got, want) {
		t.Fatalf("registered devices %v, want %v", got, want)
	}
}

// TestVRRPFailedCommitChangesNoGroup proves that a commit that removes an Active group
// and then fails leaves that group alone.
//
// VALIDATES: AC-3 (a later plugin failed) and AC-4 (Ze refused it after every apply, and
// restored the old config with a transaction of its own).
// PREVENTS: a resignation for a commit that never was.
func TestVRRPFailedCommitChangesNoGroup(t *testing.T) {
	cases := []struct {
		name string
		fail func(r *keeperRig)
	}{
		{"a later plugin fails", func(r *keeperRig) {
			r.undone("tx-1")
			r.holdsStill("before the undo ended", "gateway")
			r.receipt("tx-1", false)
		}},
		{"refused after every apply", func(r *keeperRig) {
			r.applied("tx-1")
			r.holdsStill("before the refusal", "gateway")
			r.apply(gatewayGroup)
			r.applied("tx-restore")
			r.receipt("tx-restore", true)
			r.receipt("tx-1", false)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newKeeperRig(t, keeperDeadline, nil, gatewayGroup)
			r.awaitAdvert()
			r.apply(guestsGroup)
			r.holdsStill("after the apply", "gateway")
			tc.fail(r)
			r.awaitRunning("gateway")
			r.awaitAdvert()

			if r.resigned() {
				t.Error("the group sent an advertisement with priority 0, want none")
			}
			if got := r.devices.attemptsFor("10"); got != 1 {
				t.Errorf("the device of gateway was registered %d times, want once", got)
			}
			if got := r.devices.attemptsFor("20"); got != 0 {
				t.Errorf("the device of guests was registered %d times, want never", got)
			}
			if got, want := r.devices.vrids(), []string{"10"}; !slices.Equal(got, want) {
				t.Errorf("registered devices %v, want %v", got, want)
			}
		})
	}
}

// TestVRRPWorkerGoesOnAfterEachEndOfACommit proves that no way to end a commit leaves
// the worker waiting.
//
// Method: a group waits for its device before the commit opens. The device comes while
// the commit is open. The group starts only when the receipt arrives.
func TestVRRPWorkerGoesOnAfterEachEndOfACommit(t *testing.T) {
	cases := []struct {
		name string
		end  func(r *keeperRig)
	}{
		{"accepted", func(r *keeperRig) {
			r.applied("tx-1")
			r.holdsStill("before the receipt")
			r.receipt("tx-1", true)
		}},
		{"refused", func(r *keeperRig) {
			r.applied("tx-1")
			r.holdsStill("before the receipt")
			r.receipt("tx-1", false)
		}},
		{"undone", func(r *keeperRig) {
			r.undone("tx-1")
			r.holdsStill("before the receipt")
			r.receipt("tx-1", false)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newKeeperRig(t, 30*time.Millisecond, func(d *deviceRegistry) { d.withhold(true) }, printersGroup)
			r.apply(printersGroup)
			r.devices.withhold(false)
			tc.end(r)
			r.awaitRunning("printers")
		})
	}

	t.Run("stopped", func(t *testing.T) {
		r := newKeeperRig(t, time.Hour, func(d *deviceRegistry) { d.withhold(true) })
		r.apply(printersGroup)
		r.applied("tx-1")
		r.receipt("tx-1", true)
		r.await("the wait for the device", func() bool { return r.devices.attemptsFor("30") == 1 })
		closed := make(chan error, 1)
		go func() { closed <- r.h.Close() }()
		select {
		case err := <-closed:
			if err != nil {
				t.Fatalf("close: %v", err)
			}
		case <-time.After(keeperDeadline):
			t.Fatal("the stop waits for a device that does not come")
		}
	})
}

// TestVRRPReceiptsOfTwoCommits proves which groups run when commit B applies before the
// receipt of commit A arrives.
//
// VALIDATES: AC-13, and A-1: each receipt finds its commit by the ID that came after the
// apply.
// PREVENTS: a late receipt that brings the groups of the older commit back, and a receipt
// of A that starts the groups of B.
func TestVRRPReceiptsOfTwoCommits(t *testing.T) {
	cases := []struct {
		name string
		end  func(r *keeperRig)
		want []string
	}{
		{"A then B", func(r *keeperRig) {
			r.applied("tx-b")
			r.receipt("tx-a", true)
			r.holdsStill("B is open")
			r.receipt("tx-b", true)
		}, []string{"gateway", "guests"}},
		{"B then A", func(r *keeperRig) {
			r.applied("tx-b")
			r.receipt("tx-b", true)
			r.receipt("tx-a", true)
		}, []string{"gateway", "guests"}},
		{"B fails, then A", func(r *keeperRig) {
			r.undone("tx-b")
			r.receipt("tx-b", false)
			r.holdsStill("A is open")
			r.receipt("tx-a", true)
		}, []string{"gateway"}},
		{"A, then B fails", func(r *keeperRig) {
			r.receipt("tx-a", true)
			r.holdsStill("B is open and has no ID yet")
			r.undone("tx-b")
			r.holdsStill("B is not undone everywhere yet")
			r.receipt("tx-b", false)
		}, []string{"gateway"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newKeeperRig(t, keeperDeadline, nil)
			r.apply(gatewayGroup)
			r.applied("tx-a")
			r.apply(gatewayGroup, guestsGroup)
			r.holdsStill("A and B are open")
			tc.end(r)
			r.awaitRunning(tc.want...)
			r.holdsStill("after both ended", tc.want...)
			if !slices.Contains(tc.want, "guests") {
				if got := r.devices.attemptsFor("20"); got != 0 {
					t.Errorf("the device of guests was registered %d times, want never", got)
				}
			}
		})
	}
}

// TestVRRPWaitsWhileARefusedCommitIsNotUndone proves what runs, and what the doctor says,
// when Ze could not put a refused commit back.
//
// VALIDATES: AC-18.
func TestVRRPWaitsWhileARefusedCommitIsNotUndone(t *testing.T) {
	r := newKeeperRig(t, 30*time.Millisecond, func(d *deviceRegistry) { d.withhold(true) },
		gatewayGroup, printersGroup)
	r.awaitRunning("gateway")
	findings := groupWaitingFindings(r.h.groups.status())
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want one for printers", findings)
	}
	if findings[0].Code != codeVRRPGroupWaiting {
		t.Fatalf("code = %q, want %q", findings[0].Code, codeVRRPGroupWaiting)
	}
	if !strings.Contains(findings[0].Message, "VRRP group printers (VRID 30) on lan unit 0") {
		t.Fatalf("message = %q, want the name of the group", findings[0].Message)
	}

	// The commit is refused, and its receipt does not come.
	r.apply(guestsGroup)
	r.undone("tx-1")
	r.devices.withhold(false)
	r.clk.Add(2 * groupRetryMax)
	r.holdsStill("the refused commit is not undone", "gateway")
	findings = groupWaitingFindings(r.h.groups.status())
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want one for printers", findings)
	}
	for _, want := range []string{"printers", "A refused commit is not undone yet"} {
		if !strings.Contains(findings[0].Message, want) {
			t.Errorf("message = %q, want %q in it", findings[0].Message, want)
		}
	}
	if r.resigned() {
		t.Error("gateway resigned while its config is the accepted one")
	}

	// The next commit does the undo again, and then it applies.
	r.receipt("tx-1", false)
	r.apply(gatewayGroup, printersGroup)
	r.applied("tx-2")
	r.receipt("tx-2", true)
	r.awaitRunning("gateway", "printers")
	if findings := groupWaitingFindings(r.h.groups.status()); len(findings) != 0 {
		t.Errorf("findings = %+v after every group runs, want none", findings)
	}
}

// TestVRRPTriesAFailedGroupAgain proves the delay of the retry, and that a group that
// gave up leaves no registration behind.
//
// Method: the only timer on the fake clock is the one of the worker, because no group runs.
func TestVRRPTriesAFailedGroupAgain(t *testing.T) {
	r := newKeeperRig(t, 30*time.Millisecond, func(d *deviceRegistry) { d.withhold(true) }, printersGroup)
	if got := r.devices.attemptsFor("30"); got != 1 {
		t.Fatalf("attempts at the start = %d, want 1", got)
	}
	for i, seconds := range []int{1, 2, 4, 8, 16, 30, 30} {
		want := time.Duration(seconds) * time.Second
		if !r.clk.AwaitTimers(1, keeperDeadline) {
			t.Fatalf("attempt %d: the worker armed no timer", i)
		}
		if got := r.devices.vrids(); len(got) != 0 {
			t.Fatalf("attempt %d: %v is still registered after the group gave up", i, got)
		}
		at, ok := r.clk.NextTimer()
		if !ok {
			t.Fatalf("attempt %d: no timer", i)
		}
		if got := at.Sub(r.clk.Now()); got != want {
			t.Fatalf("delay %d = %s, want %s", i, got, want)
		}
		r.clk.Add(want)
		r.await("the next attempt", func() bool { return r.devices.attemptsFor("30") == i+2 })
	}
	if !r.clk.AwaitTimers(1, keeperDeadline) {
		t.Fatal("the worker armed no timer")
	}
	r.devices.withhold(false)
	r.clk.Add(groupRetryMax)
	r.awaitRunning("printers")
}

// TestVRRPHearsPeersWhileADeviceIsMissing proves that one group hears every
// advertisement of its peer while the worker waits for the device of another.
//
// Method: the clock moves past the Active_Down_Interval in steps of one interval, and an
// advertisement arrives in each. A group that did not hear them would declare itself
// Active.
//
// VALIDATES: AC-8.
func TestVRRPHearsPeersWhileADeviceIsMissing(t *testing.T) {
	r := newKeeperRig(t, time.Hour, func(d *deviceRegistry) { d.withhold(true) }, guestsGroup)
	isBackup := func() bool {
		views := r.h.host.snapshots()
		return len(views) == 1 && views[0].State == ViewState(fsm.StateBackup)
	}
	r.await("the Backup state", isBackup)
	if !r.clk.AwaitTimers(1, keeperDeadline) {
		t.Fatal("the Backup group armed no timer")
	}

	r.apply(guestsGroup, printersGroup)
	r.applied("tx-1")
	r.receipt("tx-1", true)
	r.await("the wait for the device", func() bool { return r.devices.attemptsFor("30") == 1 })

	adv := packet.Advertisement{
		Version: packet.VersionV3, Family: packet.V4, VRID: 20, Priority: 250,
		AdverIntervalMS: 1000, VIPs: []netip.Addr{netip.MustParseAddr("192.0.2.2")},
	}
	var buf [packet.MaxLenV3v4]byte
	n := adv.WriteTo(buf[:], 0)
	src := netip.MustParseAddr("192.0.2.9")
	packet.FillChecksum(buf[:], 0, n, src, packet.MulticastV4, packet.ChecksumRFC9568)
	for range 6 {
		r.clk.Add(time.Second)
		r.eng.dispatchRx(transport.RxItem{
			Key:     transport.InstanceKey{Interface: "lan", VRID: 20, Family: packet.V4},
			Meta:    packet.RxMeta{TTL: 255, Family: packet.V4, Src: src, Dst: packet.MulticastV4},
			Payload: buf[:n],
		})
		r.await("the new Active_Down_Interval", func() bool {
			at, ok := r.clk.NextTimer()
			return ok && at.Sub(r.clk.Now()) > 3*time.Second
		})
		if !isBackup() {
			t.Fatalf("state = %+v, want Backup while the peer advertises", r.h.host.snapshots())
		}
	}
	if status, _, err := handleCommand(r.h.host, cmdShowVRRP, nil); err != nil {
		t.Fatalf("show vrrp during the wait = (%q, %v), want an answer", status, err)
	}
	if r.h.groups.settled() {
		t.Fatal("the worker is done, so the wait was not under test")
	}
}

// TestVRRPWritesItsRecipeInAndAfterACommit proves that the settings that VRRP needs on
// the card are written in the apply of a commit, and again when it has ended.
//
// VALIDATES: AC-10.
func TestVRRPWritesItsRecipeInAndAfterACommit(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		t.Run(map[bool]string{true: "accepted", false: "failed"}[accepted], func(t *testing.T) {
			r := newKeeperRig(t, keeperDeadline, nil, gatewayGroup)
			r.awaitRunning("gateway")
			before := r.devices.recipeWrites()
			r.apply(gatewayGroup)
			inApply := r.devices.recipeWrites()
			if inApply != before+1 {
				t.Fatalf("recipe writes in the apply = %d, want 1", inApply-before)
			}
			if accepted {
				r.applied("tx-1")
			} else {
				r.undone("tx-1")
			}
			r.receipt("tx-1", accepted)
			r.awaitRunning("gateway")
			if after := r.devices.recipeWrites(); after <= inApply {
				t.Fatalf("recipe writes after the commit = %d, want at least 1", after-inApply)
			}
			if got := r.devices.attemptsFor("10"); got != 1 {
				t.Errorf("the device of gateway was registered %d times, want once", got)
			}
		})
	}
}

// waitingDriver holds its apply until release closes.
type waitingDriver struct {
	fakeVRRPDriver
	entered chan struct{}
	release chan struct{}
}

func (d *waitingDriver) Apply(specs []GroupSpec) error {
	close(d.entered)
	<-d.release
	return d.fakeVRRPDriver.Apply(specs)
}

// TestVRRPShowAnswersWhileTheDriverApplies proves that a dataplane that does not answer
// does not hold `show vrrp`.
func TestVRRPShowAnswersWhileTheDriverApplies(t *testing.T) {
	t.Cleanup(snapshotBackends())
	backendsMu.Lock()
	delete(registeredBackends, BackendVPP)
	backendsMu.Unlock()
	driver := &waitingDriver{entered: make(chan struct{}), release: make(chan struct{})}
	driver.views = []InstanceView{{Interface: "lan", Group: "gateway"}}
	if err := RegisterBackend(BackendVPP, nil, func(BackendDeps) (Driver, error) { return driver, nil }); err != nil {
		t.Fatalf("register the driver: %v", err)
	}
	eng, _ := newTestEngine(t)
	host := newBackendHost(eng, BackendDeps{Logger: logger}, false)
	reports := make(chan groupReport, 1)
	go func() { reports <- host.applyGroups(BackendVPP, []GroupSpec{testSpec()}) }()
	<-driver.entered

	shown := make(chan int, 1)
	go func() { shown <- len(host.snapshots()) }()
	select {
	case got := <-shown:
		if got != 1 {
			t.Errorf("show answered %d groups, want 1", got)
		}
	case <-time.After(keeperDeadline):
		t.Error("show waits for the apply of the driver")
	}
	close(driver.release)
	if report := <-reports; report.err != nil {
		t.Errorf("apply: %v", report.err)
	}
	host.stop()
}
