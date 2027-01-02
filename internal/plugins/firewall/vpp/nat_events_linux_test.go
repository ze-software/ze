// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Phase 4 NAT interface events, pending finding, 30s retry, and moved address
// Related: nat_events_linux.go -- natEventFollower, setNATState, natReapplyFix
// Related: nat_fake_linux_test.go -- natVPP realistic VPP v26.06 fake

//go:build linux

package firewallvpp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
)

// fakeNATEventBus is a minimal synchronous ze.EventBus for unit tests.
type fakeNATEventBus struct {
	mu     sync.Mutex
	nextID int
	subs   map[string]map[int]func(any)
}

func newFakeNATEventBus() *fakeNATEventBus {
	return &fakeNATEventBus{subs: make(map[string]map[int]func(any))}
}

func (b *fakeNATEventBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	key := namespace + "/" + eventType
	b.mu.Lock()
	if b.subs[key] == nil {
		b.subs[key] = make(map[int]func(any))
	}
	id := b.nextID
	b.nextID++
	b.subs[key][id] = handler
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs[key], id)
		b.mu.Unlock()
	}
}

func (b *fakeNATEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := namespace + "/" + eventType
	b.mu.Lock()
	handlers := make([]func(any), 0, len(b.subs[key]))
	for _, fn := range b.subs[key] {
		handlers = append(handlers, fn)
	}
	b.mu.Unlock()
	for _, fn := range handlers {
		fn(payload)
	}
	return len(handlers), nil
}

func emitIfaceEvent(t *testing.T, bus *fakeNATEventBus, eventType, name string) {
	t.Helper()
	if _, err := bus.Emit(ifaceevents.Namespace, eventType, `{"name":"`+name+`"}`); err != nil {
		t.Fatalf("emit %s/%s for %q: %v", ifaceevents.Namespace, eventType, name, err)
	}
}

// fakeNATTimer and fakeNATClock let tests drive the 30-second retry timer
// deterministically without sleeping.
type fakeNATTimer struct {
	ch       chan time.Time
	duration time.Duration
	stopped  atomic.Bool
}

func (t *fakeNATTimer) C() <-chan time.Time { return t.ch }

func (t *fakeNATTimer) Stop() bool {
	return !t.stopped.Swap(true)
}

type fakeNATClock struct {
	mu      sync.Mutex
	timers  []*fakeNATTimer
	created chan *fakeNATTimer
}

func newFakeNATClock() *fakeNATClock {
	return &fakeNATClock{created: make(chan *fakeNATTimer, 16)}
}

func (c *fakeNATClock) newTimer(d time.Duration) natTimer {
	tm := &fakeNATTimer{
		ch:       make(chan time.Time, 1),
		duration: d,
	}
	c.mu.Lock()
	c.timers = append(c.timers, tm)
	c.mu.Unlock()
	c.created <- tm
	return tm
}

func (c *fakeNATClock) waitTimer(t *testing.T) *fakeNATTimer {
	t.Helper()
	select {
	case tm := <-c.created:
		return tm
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for retry timer to be armed")
		return nil
	}
}

func (c *fakeNATClock) fire(tm *fakeNATTimer) {
	if tm.stopped.Load() {
		return
	}
	select {
	case tm.ch <- time.Now():
	default:
	}
}

// natTestBackend adapts *backend + *natVPP as a firewall.Backend so tests
// exercise firewall.ApplyAll, firewall.ReapplyBackendWithCause, and
// firewall.ReapplyBackend end-to-end.
type natTestBackend struct {
	b           *backend
	vpp         *natVPP
	applyNotify chan error
	reapplyDone chan error
	applyCount  atomic.Int64
}

func (n *natTestBackend) Apply(desired []firewall.Table) error {
	n.b.mu.Lock()
	err := n.b.applyWithOps(n.vpp, desired)
	n.b.mu.Unlock()
	n.applyCount.Add(1)
	if n.applyNotify != nil {
		select {
		case n.applyNotify <- err:
		default:
		}
	}
	return err
}

func (n *natTestBackend) ListTables() ([]firewall.Table, error) { return n.b.ListTables() }
func (n *natTestBackend) GetCounters(tableName string) ([]firewall.ChainCounters, error) {
	return n.b.GetCounters(tableName)
}
func (n *natTestBackend) Close() error { return n.b.Close() }

func setupNATEventHarness(
	t *testing.T,
	backendName string,
	vpp *natVPP,
	clock *fakeNATClock,
) (*natTestBackend, *fakeNATEventBus) {
	t.Helper()
	bus := newFakeNATEventBus()
	b := newOpsBackend()
	nb := &natTestBackend{
		b:           b,
		vpp:         vpp,
		applyNotify: make(chan error, 16),
		reapplyDone: make(chan error, 16),
	}

	var timerFn func(time.Duration) natTimer
	if clock != nil {
		timerFn = clock.newTimer
	}
	b.natEvents = newNATEventFollower(
		bus,
		b.natEventState,
		func(cause firewall.ReapplyCause) error {
			err := firewall.ReapplyBackendWithCause(backendName, cause)
			select {
			case nb.reapplyDone <- err:
			default:
			}
			return err
		},
		natRetryInterval,
		timerFn,
		b.configuredOutside,
	)

	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
		return nb, nil
	}); err != nil {
		t.Fatalf("RegisterBackend(%q): %v", backendName, err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		_ = firewall.UnregisterBackendForTest(backendName)
		t.Fatalf("LoadBackend(%q): %v", backendName, err)
	}

	t.Cleanup(func() {
		b.natEvents.Stop()
		b.natEvents.Wait()
		_ = firewall.CloseBackend()
		_ = firewall.UnregisterBackendForTest(backendName)
		_ = firewall.RegisterTables("firewall", nil)
		clearNATTestWarnings()
	})

	return nb, bus
}

func clearNATTestWarnings() {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source == reportSourceFirewall &&
			(w.Code == codeDoctorFirewallVPPNATPending ||
				w.Code == codeDoctorFirewallVPPNATReapply ||
				w.Code == "doctor-firewall-reapply") {
			report.ClearWarning(w.Source, w.Code, w.Subject)
		}
	}
}

func findNATWarnings(code string) []report.Issue {
	var out []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == reportSourceFirewall && warnings[i].Code == code {
			out = append(out, warnings[i])
		}
	}
	return out
}

func drainApplyOutcome(t *testing.T, ch <-chan error, wantErr bool) {
	t.Helper()
	err := <-ch
	if wantErr && err == nil {
		t.Fatal("applyNotify delivered nil, want error")
	}
	if !wantErr && err != nil {
		t.Fatalf("applyNotify delivered unexpected error: %v", err)
	}
}

func waitReapplyOutcome(t *testing.T, nb *natTestBackend) error {
	t.Helper()
	err := waitApplyOutcome(t, nb.reapplyDone)
	drainApplyOutcome(t, nb.applyNotify, err != nil)
	return err
}

func waitApplyOutcome(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for firewall apply")
		return nil
	}
}

func testMasqTableOn(oif string) []firewall.Table {
	return []firewall.Table{{
		Name:   "ze_nat",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name:   "post",
			IsBase: true,
			Type:   firewall.ChainNAT,
			Hook:   firewall.HookPostrouting,
			Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "masq",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: oif}},
				Actions: []firewall.Action{firewall.Masquerade{}},
			}},
		}},
	}}
}

const noApplyWait = 80 * time.Millisecond

func assertNoApplyWithin(t *testing.T, ch <-chan error) {
	t.Helper()
	select {
	case err := <-ch:
		t.Fatalf("unexpected firewall apply ran (err=%v)", err)
	case <-time.After(noApplyWait):
	}
}

// VALIDATES: AC-17 -- absent outside interface writes no NAT state, raises
// doctor-firewall-vpp-nat-pending, and an interface/created event triggers a
// reapply that activates NAT and clears the finding.
// PREVENTS: failing commits for late-created outside interfaces, silent
// inactive NAT without a doctor finding, or stale pending findings after NAT
// activates.
func TestApplyNATPendingInterface(t *testing.T) {
	clearNATTestWarnings()
	v := newNATVPP()
	nb, bus := setupNATEventHarness(t, "vpp-nat-pending-test", v, nil)

	if err := firewall.RegisterTables("firewall", testMasqTableOn("tun0")); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("initial apply with absent tun0: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)

	if len(v.natWrites) != 0 {
		t.Fatalf("absent outside interface wrote NAT operations: %v", v.natWrites)
	}
	pending := findNATWarnings(codeDoctorFirewallVPPNATPending)
	if len(pending) != 1 {
		t.Fatalf("pending warnings = %+v, want 1", pending)
	}
	if pending[0].Subject != "tun0" || !strings.Contains(pending[0].Message, "tun0") || pending[0].Fix == "" {
		t.Errorf("unexpected pending warning: %+v", pending[0])
	}

	// Now create tun0 in VPP and emit interface/created on the EventBus.
	v.addInterface(10, "gre0", vppcomp.InterfaceTag("tun0"), "198.51.100.1")
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "tun0")

	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("reapply after interface/created failed: %v", err)
	}

	if !v.outputIfaces[10] || !v.ifaceAddrs[10] || !v.pool[netip.MustParseAddr("198.51.100.1")] {
		t.Errorf("NAT did not activate on tun0 after created event: output=%v ifaceAddrs=%v pool=%v",
			v.outputIfaces, v.ifaceAddrs, v.pool)
	}
	if left := findNATWarnings(codeDoctorFirewallVPPNATPending); len(left) != 0 {
		t.Errorf("pending warning remained after NAT activated: %+v", left)
	}
}

// VALIDATES: AC-25 -- both created and up events for the outside interface
// trigger a reapply even when nothing is pending; with the same index only the
// output feature is added; with a new index the new record, entry, and feature
// are written while the old record waits per AC-24; an up event for an
// interface that lost nothing writes nothing.
// PREVENTS: tunnel endpoint changes losing NAT44 output translation when no
// firewall line changes.
func TestApplyNATInterfaceRemade(t *testing.T) {
	clearNATTestWarnings()
	v := newNATVPP()
	v.addInterface(5, "gre0", vppcomp.InterfaceTag("gretun0"), "198.51.100.1")
	nb, bus := setupNATEventHarness(t, "vpp-nat-remade-test", v, nil)

	if err := firewall.RegisterTables("firewall", testMasqTableOn("gretun0")); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("initial apply: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)

	// 1. An up event when the interface lost nothing triggers a read-only reapply (0 writes).
	v.resetWriteLog()
	emitIfaceEvent(t, bus, ifaceevents.EventUp, "gretun0")
	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("reapply on up of healthy interface: %v", err)
	}
	if len(v.natWrites) != 0 {
		t.Errorf("up event on healthy outside interface wrote %v, want 0 writes", v.natWrites)
	}

	// 2. Delete and recreate gretun0 with the SAME index (5): VPP stripped only
	// the output feature (A-22), so the one write MUST be adding the output feature.
	v.deleteInterface(5)
	v.addInterface(5, "gre0", vppcomp.InterfaceTag("gretun0"), "198.51.100.1")
	v.resetWriteLog()
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "gretun0")
	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("reapply after same-index remake: %v", err)
	}
	if want := []string{"outIface:5:add=true"}; !slices.Equal(v.natWrites, want) {
		t.Errorf("same-index remake writes = %v, want %v", v.natWrites, want)
	}
	if !v.outputIfaces[5] || !v.ifaceAddrs[5] || !v.pool[netip.MustParseAddr("198.51.100.1")] {
		t.Errorf("NAT state broken after same-index remake: output=%v ifaceAddrs=%v pool=%v",
			v.outputIfaces, v.ifaceAddrs, v.pool)
	}

	// 3. Delete and recreate gretun0 with a NEW index (6), triggered by EventUp:
	// writes new outside record, ifaceAddr(6), and output feature(6), while
	// retaining old stale record/entry(5) per AC-24.
	v.deleteInterface(5)
	v.addInterface(6, "gre1", vppcomp.InterfaceTag("gretun0"), "198.51.100.1")
	v.resetWriteLog()
	emitIfaceEvent(t, bus, ifaceevents.EventUp, "gretun0")
	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("reapply after new-index remake: %v", err)
	}
	if !v.outputIfaces[6] || !v.ifaceAddrs[6] || !v.pool[netip.MustParseAddr("198.51.100.1")] {
		t.Errorf("new index 6 missing NAT state: output=%v ifaceAddrs=%v pool=%v",
			v.outputIfaces, v.ifaceAddrs, v.pool)
	}
	if !v.ifaceAddrs[5] {
		t.Error("old ifaceAddr(5) was unexpectedly gone while index 5 is unused")
	}
	_, hasStale := nb.b.natEventState()
	if !hasStale {
		t.Error("hasStaleInterfaceRecord = false after new-index remake, want true")
	}

	// Confirm both outside records exist (5 stale, 6 active).
	var outsideIdxs []interface_types.InterfaceIndex
	for _, m := range v.mappings {
		if m.Tag == natOutsideRecordTag {
			outsideIdxs = append(outsideIdxs, m.ExternalSwIfIndex)
		}
	}
	slices.Sort(outsideIdxs)
	if want := []interface_types.InterfaceIndex{5, 6}; !slices.Equal(outsideIdxs, want) {
		t.Errorf("outside records = %v, want %v", outsideIdxs, want)
	}
}

// VALIDATES: AC-26 -- a refusal and a lost answer after an interface event
// raise doctor-firewall-vpp-nat-reapply naming the interface, VPP's answer,
// "traffic leaving by <iface> is not translated", "30 seconds", and the error's
// own fix (never a VPP restart, unfiltered traffic, or plugin restart). Retries
// run every 30 seconds, a succeeding retry clears the finding, a succeeding
// commit ends retries, Close() ends retries, and VPP restart failure still
// raises doctor-firewall-reapply.
// PREVENTS: false VPP-restart findings or plugin-restart advice after interface
// events, and stuck retry loops after recovery or shutdown.
func TestApplyNATReapplyFails(t *testing.T) {
	clearNATTestWarnings()
	v := newNATVPP()
	clock := newFakeNATClock()
	nb, bus := setupNATEventHarness(t, "vpp-nat-reapply-fail-test", v, clock)

	if err := firewall.RegisterTables("firewall", testMasqTableOn("wan0")); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("initial pending apply: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)

	// 1. Refusal (foreign pool address with opererr Fix) after interface/created.
	v.cfg.enabled = true
	v.pool[netip.MustParseAddr("198.51.100.99")] = true
	v.addInterface(5, "tap5", vppcomp.InterfaceTag("wan0"), "203.0.113.1")
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "wan0")

	if err := waitReapplyOutcome(t, nb); err == nil {
		t.Fatal("reapply with foreign pool address unexpectedly succeeded")
	}
	tm1 := clock.waitTimer(t)
	if tm1.duration != natRetryInterval {
		t.Errorf("retry timer duration = %v, want %v", tm1.duration, natRetryInterval)
	}

	assertNoVPPRestartWords := func(label string, w report.Issue) {
		t.Helper()
		lower := strings.ToLower(w.Message + " " + w.Fix)
		for _, forbidden := range []string{"restarted", "not filtered", "plugin restart"} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("%s: finding must not mention %q; msg=%q fix=%q", label, forbidden, w.Message, w.Fix)
			}
		}
	}

	reapplyWarns := findNATWarnings(codeDoctorFirewallVPPNATReapply)
	if len(reapplyWarns) != 1 {
		t.Fatalf("nat-reapply warnings = %+v, want 1", reapplyWarns)
	}
	w := reapplyWarns[0]
	if w.Subject != "wan0" {
		t.Errorf("subject = %q, want %q", w.Subject, "wan0")
	}
	for _, wantSub := range []string{"wan0", "198.51.100.99", "traffic leaving by wan0 is not translated", "30 seconds"} {
		if !strings.Contains(w.Message, wantSub) {
			t.Errorf("refusal message %q missing %q", w.Message, wantSub)
		}
	}
	if !strings.Contains(w.Fix, "vppctl nat44 add address 198.51.100.99 del") {
		t.Errorf("refusal fix = %q, want foreign pool vppctl delete fix", w.Fix)
	}
	assertNoVPPRestartWords("refusal", w)
	if restartWarns := findNATWarnings("doctor-firewall-reapply"); len(restartWarns) != 0 {
		t.Errorf("interface-event failure raised doctor-firewall-reapply: %+v", restartWarns)
	}

	// 2. Fire the 30s retry timer with a lost answer (core.ErrReplyTimeout).
	delete(v.pool, netip.MustParseAddr("198.51.100.99"))
	v.dumpErr = core.ErrReplyTimeout
	clock.fire(tm1)

	errLost := waitReapplyOutcome(t, nb)
	if !errors.Is(errLost, firewall.ErrKernelTimeout) {
		t.Fatalf("lost-answer retry error = %v, want ErrKernelTimeout", errLost)
	}
	tm2 := clock.waitTimer(t)
	if tm2.duration != natRetryInterval {
		t.Errorf("second retry timer duration = %v, want %v", tm2.duration, natRetryInterval)
	}
	reapplyWarns = findNATWarnings(codeDoctorFirewallVPPNATReapply)
	if len(reapplyWarns) != 1 {
		t.Fatalf("lost-answer warnings = %+v, want 1", reapplyWarns)
	}
	w = reapplyWarns[0]
	for _, wantSub := range []string{"wan0", "traffic leaving by wan0 is not translated", "30 seconds"} {
		if !strings.Contains(w.Message, wantSub) {
			t.Errorf("lost-answer message %q missing %q", w.Message, wantSub)
		}
	}
	if w.Fix != natReapplyFallbackFix {
		t.Errorf("lost-answer fix = %q, want %q", w.Fix, natReapplyFallbackFix)
	}
	assertNoVPPRestartWords("lost-answer", w)

	// 3. Repair VPP and fire the 30s retry timer -> succeeds and clears finding.
	v.dumpErr = nil
	clock.fire(tm2)
	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("repaired retry failed: %v", err)
	}
	if left := findNATWarnings(codeDoctorFirewallVPPNATReapply); len(left) != 0 {
		t.Errorf("nat-reapply warning remained after successful retry: %+v", left)
	}
	if left := findNATWarnings(codeDoctorFirewallVPPNATPending); len(left) != 0 {
		t.Errorf("nat-pending warning remained after successful retry: %+v", left)
	}

	// 4. A succeeding operator commit ends retries.
	v.dumpErr = core.ErrReplyTimeout
	emitIfaceEvent(t, bus, ifaceevents.EventUp, "wan0")
	if err := waitReapplyOutcome(t, nb); err == nil {
		t.Fatal("expected failure on EventUp with dumpErr")
	}
	tm3 := clock.waitTimer(t)
	v.dumpErr = nil
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("operator commit ApplyAll: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)
	if left := findNATWarnings(codeDoctorFirewallVPPNATReapply); len(left) != 0 {
		t.Errorf("nat-reapply warning remained after operator commit: %+v", left)
	}
	// Even if the stale timer fires, no retry apply may run.
	clock.fire(tm3)
	assertNoApplyWithin(t, nb.applyNotify)

	// 5. Backend Close() ends retries.
	v.dumpErr = core.ErrReplyTimeout
	emitIfaceEvent(t, bus, ifaceevents.EventUp, "wan0")
	if err := waitReapplyOutcome(t, nb); err == nil {
		t.Fatal("expected failure before Close")
	}
	tm4 := clock.waitTimer(t)
	if err := nb.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	nb.b.natEvents.Wait()
	if !tm4.stopped.Load() {
		t.Error("Close() did not stop the active retry timer")
	}
	clock.fire(tm4)
	assertNoApplyWithin(t, nb.applyNotify)

	// 6. Failure after a VPP restart (firewall.ReapplyBackend) STILL raises doctor-firewall-reapply.
	if err := firewall.ReapplyBackend("vpp-nat-reapply-fail-test"); err == nil {
		t.Fatal("ReapplyBackend with dumpErr unexpectedly succeeded")
	}
	drainApplyOutcome(t, nb.applyNotify, true)
	restartWarns := findNATWarnings("doctor-firewall-reapply")
	if len(restartWarns) != 1 {
		t.Fatalf("VPP-restart warnings = %+v, want 1", restartWarns)
	}
	if restartWarns[0].Fix != "correct what the error names, then commit" {
		t.Errorf("VPP-restart fix = %q, want reapply fix", restartWarns[0].Fix)
	}
}

// VALIDATES: AC-20 -- a new backend starting over an existing VPP recreates
// the interface-bound pool entry (handling VPP's -6 answer) when the pool
// address is gone and the interface holds a new address; when the pool already
// followed the interface's address, the new backend writes nothing.
// PREVENTS: an empty NAT pool dropping all leaving traffic after an offline
// address change on a masquerade interface.
func TestApplyNATAddressMoved(t *testing.T) {
	v := newNATVPP()
	v.addInterface(5, "tap5", vppcomp.InterfaceTag("wan0"), "203.0.113.1")
	first := newOpsBackend()
	tables := testMasqTableOn("wan0")
	if err := applyWithOpsLocked(first, v, tables); err != nil {
		t.Fatalf("initial masquerade apply: %v", err)
	}

	// Case (a): live commit order (remove old first, add new second) -> pool follows.
	v.delInterfaceAddr(5, "203.0.113.1")
	v.addInterfaceAddr(5, "203.0.113.2")
	if !v.pool[netip.MustParseAddr("203.0.113.2")] || len(v.pool) != 1 {
		t.Fatalf("fake VPP pool did not follow old-first replacement: %v", v.pool)
	}

	v.resetWriteLog()
	second := newOpsBackend()
	if err := applyWithOpsLocked(second, v, tables); err != nil {
		t.Fatalf("new backend apply after pool followed: %v", err)
	}
	if len(v.natWrites) != 0 {
		t.Errorf("writes when pool already holds new address = %v, want 0 writes", v.natWrites)
	}

	// Case (b): boot reconcile order (add new first, remove old second) -> pool
	// becomes empty while ifaceAddr(5) remains bound (A-5). New backend repairs
	// the binding, tolerating VPP's -6 on delete (AC-21).
	v.addInterfaceAddr(5, "203.0.113.3")
	v.delInterfaceAddr(5, "203.0.113.2")
	if len(v.pool) != 0 || !v.ifaceAddrs[5] {
		t.Fatalf("fake VPP did not enter broken-entry state: pool=%v ifaceAddrs=%v", v.pool, v.ifaceAddrs)
	}

	v.resetWriteLog()
	third := newOpsBackend()
	if err := applyWithOpsLocked(third, v, tables); err != nil {
		t.Fatalf("new backend repair after new-first address move: %v", err)
	}
	wantWrites := []string{"ifaceAddr:5:add=false", "ifaceAddr:5:add=true"}
	if !slices.Equal(v.natWrites, wantWrites) {
		t.Errorf("repair writes = %v, want %v", v.natWrites, wantWrites)
	}
	if !v.pool[netip.MustParseAddr("203.0.113.3")] || len(v.pool) != 1 {
		t.Errorf("pool after repair = %v, want [203.0.113.3]", v.pool)
	}
	if !v.ifaceAddrs[5] || !v.outputIfaces[5] {
		t.Errorf("binding/feature lost after repair: ifaceAddrs=%v output=%v", v.ifaceAddrs, v.outputIfaces)
	}
}

// VALIDATES: AC-24 (event-bus half) -- while a stale ze-nat/outside record
// waits for its deleted interface index to be reused, an interface/created
// event of ANY other interface name triggers a reapply that deletes the stale
// entry and record; once no stale record remains, an event of another name
// triggers NO reapply.
// PREVENTS: a newly created unrelated interface inheriting a deleted masquerade
// interface's pool binding, or unrelated interface events causing spurious VPP
// reads when no stale record exists.
func TestApplyNATStaleRecordEventTrigger(t *testing.T) {
	clearNATTestWarnings()
	v := newNATVPP()
	v.addInterface(5, "tap5", vppcomp.InterfaceTag("wan0"), "203.0.113.1")
	nb, bus := setupNATEventHarness(t, "vpp-nat-stale-event-test", v, nil)

	if err := firewall.RegisterTables("firewall", testMasqTableOn("wan0")); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("initial masquerade apply: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)

	// While no stale record exists, an event for an unrelated interface triggers NO reapply.
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "lan9")
	assertNoApplyWithin(t, nb.applyNotify)

	// Delete wan0 and remove NAT: stale record + ifaceAddr(5) stay waiting.
	v.deleteInterface(5)
	if err := firewall.RegisterTables("firewall", nil); err != nil {
		t.Fatalf("RegisterTables(nil): %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("apply after deleting wan0 and NAT: %v", err)
	}
	drainApplyOutcome(t, nb.applyNotify, false)
	if _, hasStale := nb.b.natEventState(); !hasStale {
		t.Fatal("hasStaleInterfaceRecord = false, want true")
	}

	// New unrelated interface eth9 reuses index 5. First inject a lost answer
	// so AC-26's stale-record failure wording is verified, then let recovery run.
	v.addInterface(5, "tap9", vppcomp.InterfaceTag("eth9"), "192.0.2.50")
	v.dumpErr = core.ErrReplyTimeout
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "eth9")
	if err := waitReapplyOutcome(t, nb); err == nil {
		t.Fatal("stale-record reapply with dumpErr unexpectedly succeeded")
	}
	staleWarns := findNATWarnings(codeDoctorFirewallVPPNATReapply)
	if len(staleWarns) != 1 {
		t.Fatalf("stale-record failure warnings = %+v, want 1", staleWarns)
	}
	for _, wantSub := range []string{"eth9", "the NAT pool can hold an address of eth9", "30 seconds"} {
		if !strings.Contains(staleWarns[0].Message, wantSub) {
			t.Errorf("stale-record failure message %q missing %q", staleWarns[0].Message, wantSub)
		}
	}
	if staleWarns[0].Fix != natReapplyFallbackFix {
		t.Errorf("stale-record failure fix = %q, want %q", staleWarns[0].Fix, natReapplyFallbackFix)
	}

	// Clear the error and emit EventUp for eth9 -> reapply removes the stale
	// ifaceAddr(5), its pooled address, ze-nat/outside(5), and the warning.
	v.dumpErr = nil
	emitIfaceEvent(t, bus, ifaceevents.EventUp, "eth9")
	if err := waitReapplyOutcome(t, nb); err != nil {
		t.Fatalf("reapply after eth9 reused index 5: %v", err)
	}
	if left := findNATWarnings(codeDoctorFirewallVPPNATReapply); len(left) != 0 {
		t.Errorf("stale-record failure warning remained after cleanup: %+v", left)
	}
	if v.ifaceAddrs[5] || len(v.pool) != 0 || len(v.mappings) != 0 {
		t.Errorf("stale NAT state remained after eth9 created: ifaceAddrs=%v pool=%v mappings=%+v",
			v.ifaceAddrs, v.pool, v.mappings)
	}
	if _, hasStale := nb.b.natEventState(); hasStale {
		t.Error("hasStaleInterfaceRecord = true after stale cleanup, want false")
	}

	// Now that no stale record waits, another unrelated interface event triggers NO reapply.
	emitIfaceEvent(t, bus, ifaceevents.EventCreated, "eth10")
	assertNoApplyWithin(t, nb.applyNotify)
}
