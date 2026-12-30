// Design: docs/research/l2tpv2-ze-integration.md -- unit-bound subscriber shaping

package l2tpshaper

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

type unitTargetMockBackend struct {
	t           *testing.T
	mu          sync.Mutex
	byUnit      map[uint32]traffic.InterfaceQoS
	applied     []traffic.UnitTarget
	restored    []traffic.UnitTarget
	failRestore map[uint32]error
	failByName  atomic.Bool
}

func (m *unitTargetMockBackend) Apply(_ context.Context, desired map[string]traffic.InterfaceQoS) error {
	if m.failByName.Load() {
		m.t.Errorf("unexpected name-based Apply call with %v", desired)
	}
	return errors.New("unexpected name-based Apply")
}

func (m *unitTargetMockBackend) RestoreOriginal(_ context.Context, ifaceName string) error {
	if m.failByName.Load() {
		m.t.Errorf("unexpected name-based RestoreOriginal(%q) call", ifaceName)
	}
	return errors.New("unexpected name-based RestoreOriginal")
}

func (m *unitTargetMockBackend) ApplyToUnit(_ context.Context, target traffic.UnitTarget, qos traffic.InterfaceQoS) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applied = append(m.applied, target)
	m.byUnit[target.IfIndex] = qos
	return nil
}

func (m *unitTargetMockBackend) RestoreOriginalUnit(_ context.Context, target traffic.UnitTarget) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.restored = append(m.restored, target)
	if err := m.failRestore[target.IfIndex]; err != nil {
		return err
	}
	delete(m.byUnit, target.IfIndex)
	return nil
}

func (m *unitTargetMockBackend) ListQdiscs(ifaceName string) (traffic.InterfaceQoS, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, q := range m.byUnit {
		if q.Interface == ifaceName {
			return q, nil
		}
	}
	return traffic.InterfaceQoS{}, nil
}

func (m *unitTargetMockBackend) Close() error { return nil }

func (m *unitTargetMockBackend) unitQoS(ifIndex uint32) (traffic.InterfaceQoS, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.byUnit[ifIndex]
	return q, ok
}

func (m *unitTargetMockBackend) appliedTargets() []traffic.UnitTarget {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.applied)
}

func (m *unitTargetMockBackend) restoredTargets() []traffic.UnitTarget {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.restored)
}

var (
	unitMockOnce    sync.Once
	unitMockCurrent atomic.Pointer[unitTargetMockBackend]
)

func setupUnitTargetMockBackend(t *testing.T, failByName bool) *unitTargetMockBackend {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	m := &unitTargetMockBackend{
		t:           t,
		byUnit:      make(map[uint32]traffic.InterfaceQoS),
		failRestore: make(map[uint32]error),
	}
	m.failByName.Store(failByName)
	unitMockCurrent.Store(m)
	unitMockOnce.Do(func() {
		if err := traffic.RegisterBackend("test-shaper-unit-target", func() (traffic.Backend, error) {
			return unitMockCurrent.Load(), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := traffic.LoadBackend("test-shaper-unit-target"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = traffic.CloseBackend() })
	return m
}

func pppoeUnitSession(sid uint16, ifIndex uint32) subscriber.Session {
	return subscriber.Session{
		ID:              subscriber.SessionID(subscriber.AccessPPPoE, 3, sid),
		AccessType:      subscriber.AccessPPPoE,
		State:           subscriber.StateActive,
		PPPoESID:        sid,
		AccessIfIndex:   3,
		AccessInterface: "eth3",
		PppInterface:    "ppp0",
		PppIfIndex:      ifIndex,
	}
}

// VALIDATES: journal row 19 (identifier-reused-after-its-owner-is-gone.md) --
// a delayed session-down for an ended session whose pppN name another session
// has already reused restores only the departed unit (ifindex 42), leaves the
// replacement unit (ifindex 43) shaped, preserves its confirmed/show state and
// pending CoA transaction, and keeps an unresolved restore warning isolated by
// original unit rather than clearing it when the reused name is shaped.
func TestShaperReusedPPPNameDoesNotCorruptNewSession(t *testing.T) {
	backend := setupUnitTargetMockBackend(t, false)
	s := &shaperPlugin{}
	s.cfgPtr.Store(&shaperConfig{
		Policies: map[string]coreshaper.Policy{
			"p1": {Mode: coreshaper.ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
		},
		PPPoERef: "p1",
	})

	sessA := pppoeUnitSession(1, 42)
	sessB := pppoeUnitSession(2, 43)

	// Session A fails its eventual restore so we can verify its warning does not
	// collide with Session B's unit.
	backend.failRestore[42] = errors.New("unit 42 restore temporarily blocked")

	s.onSessionUp(&subevents.SessionUpPayload{Session: sessA})
	s.onSessionUp(&subevents.SessionUpPayload{Session: sessB})

	// Session B starts a CoA prepare/apply before Session A's delayed SessionDown arrives.
	tokB, err := shaperRateCommand(t, s, rateRequest{
		Operation:    "prepare",
		SubscriberID: sessB.ID,
		Interface:    "ppp0",
		DownloadRate: 25_000_000,
	})
	if err != nil {
		t.Fatalf("prepare Session B: %v", err)
	}
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "apply", Token: tokB}); err != nil {
		t.Fatalf("apply Session B: %v", err)
	}

	// Delayed SessionDown arrives for Session A after ppp0 was already reused by B.
	s.onSessionDown(&subevents.SessionDownPayload{Session: sessA, Reason: "padt"})

	if _, ok := backend.unitQoS(43); !ok {
		t.Fatal("Session A session-down removed shaping from replacement unit 43")
	}
	restored := backend.restoredTargets()
	if len(restored) != 1 || restored[0].IfIndex != 42 {
		t.Fatalf("restored targets = %+v, want only unit 42", restored)
	}

	// Session B must still hold confirmed QoS and be listed by show l2tp shaper.
	rows, raw := showShaperRows(t, s)
	if len(rows) != 1 || rows[0].SubscriberID != sessB.ID || rows[0].DownloadRate != 25_000_000 {
		t.Fatalf("show l2tp shaper after A's down = %s, want Session B at 25M", raw)
	}

	// Session B's CoA commit must still succeed (must not be wiped by invalidateRateInterface("ppp0")).
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "commit", Token: tokB}); err != nil {
		t.Fatalf("commit Session B after Session A down failed: %v", err)
	}

	// Session A's failed restore warning must be isolated by original unit (not cleared by B).
	if _, found := shaperWarning(codeShaperNotRestored, "ppp0#42"); !found {
		t.Fatalf("missing unit-qualified %s warning for unit 42; warnings=%+v", codeShaperNotRestored, report.Warnings())
	}
	s.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID:    sessB.ID,
		DownloadRate: 30_000_000,
	})
	if _, found := shaperWarning(codeShaperNotRestored, "ppp0#42"); !found {
		t.Fatal("shaping Session B (unit 43) cleared departed Session A's unit 42 not-restored warning")
	}
}

// VALIDATES: when a traffic backend implements traffic.UnitTargetBackend,
// every shaper lifecycle operation (session-up, rate-change, rate transaction
// apply/rollback/commit, applyOwnedRates, and session-down) uses ApplyToUnit /
// RestoreOriginalUnit with {IfIndex, Name} and never invokes name-based Apply or
// RestoreOriginal.
func TestShaperAppliesAndRestoresByUnitNotName(t *testing.T) {
	backend := setupUnitTargetMockBackend(t, true)
	s := &shaperPlugin{}
	s.cfgPtr.Store(&shaperConfig{
		Policies: map[string]coreshaper.Policy{
			"p1": {Mode: coreshaper.ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
		},
		PPPoERef: "p1",
	})

	sess := pppoeUnitSession(7, 42)
	s.onSessionUp(&subevents.SessionUpPayload{Session: sess})
	s.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID:    sess.ID,
		DownloadRate: 20_000_000,
		UploadRate:   4_000_000,
	})

	tok, err := shaperRateCommand(t, s, rateRequest{
		Operation:    "prepare",
		SubscriberID: sess.ID,
		Interface:    "ppp0",
		DownloadRate: 35_000_000,
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "apply", Token: tok}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "rollback", Token: tok}); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	tok2, err := shaperRateCommand(t, s, rateRequest{
		Operation:    "prepare",
		SubscriberID: sess.ID,
		Interface:    "ppp0",
		DownloadRate: 40_000_000,
	})
	if err != nil {
		t.Fatalf("prepare 2: %v", err)
	}
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "apply", Token: tok2}); err != nil {
		t.Fatalf("apply 2: %v", err)
	}
	if _, err := shaperRateCommand(t, s, rateRequest{Operation: "commit", Token: tok2}); err != nil {
		t.Fatalf("commit 2: %v", err)
	}

	s.applyOwnedRates()
	s.onSessionDown(&subevents.SessionDownPayload{Session: sess, Reason: "padt"})

	applied := backend.appliedTargets()
	if len(applied) < 5 {
		t.Fatalf("expected >= 5 ApplyToUnit calls across lifecycle, got %d (%+v)", len(applied), applied)
	}
	for _, tgt := range applied {
		if tgt != (traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}) {
			t.Fatalf("unexpected ApplyToUnit target %+v", tgt)
		}
	}
	restored := backend.restoredTargets()
	if len(restored) != 1 || restored[0] != (traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}) {
		t.Fatalf("restored targets = %+v, want [{42 ppp0}]", restored)
	}
}

// VALIDATES: when a UnitTargetBackend is loaded and session-up carries PppIfIndex==0,
// the shaper refuses shaping, raises doctor-internal-defect, and never falls back to
// name-based Apply.
func TestShaperRefusesMissingIfIndexOnUnitBackend(t *testing.T) {
	backend := setupUnitTargetMockBackend(t, true)
	s := &shaperPlugin{}
	s.cfgPtr.Store(&shaperConfig{
		Policies: map[string]coreshaper.Policy{
			"p1": {Mode: coreshaper.ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
		},
		PPPoERef: "p1",
	})

	sess := pppoeUnitSession(12, 0)
	s.onSessionUp(&subevents.SessionUpPayload{Session: sess})

	if _, stored := s.sessions.Load(sess.ID); stored {
		t.Fatal("session without PppIfIndex was stored on a UnitTargetBackend")
	}
	if len(backend.appliedTargets()) != 0 {
		t.Fatalf("unexpected ApplyToUnit calls: %+v", backend.appliedTargets())
	}
	var found bool
	for _, ev := range report.Errors(0) {
		if ev.Source == Name && ev.Code == report.CodeInternalDefect && ev.Subject == sess.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s error event for %s, got %+v", report.CodeInternalDefect, sess.ID, report.Errors(0))
	}
}
