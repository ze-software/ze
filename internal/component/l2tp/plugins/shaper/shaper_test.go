package l2tpshaper

import (
	"context"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

func testShaperConfig(mode coreshaper.Mode, down, up uint64) *shaperConfig {
	return &shaperConfig{
		Policies: map[string]coreshaper.Policy{
			"default": {Mode: mode, DownloadRate: down, UploadRate: up},
		},
		L2TPRef:  "default",
		PPPoERef: "default",
	}
}

type mockBackend struct {
	mu      sync.Mutex
	applied map[string]traffic.InterfaceQoS
}

func (m *mockBackend) Apply(_ context.Context, desired map[string]traffic.InterfaceQoS) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.Copy(m.applied, desired)
	return nil
}

func (m *mockBackend) ListQdiscs(ifaceName string) (traffic.InterfaceQoS, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied[ifaceName], nil
}

func (m *mockBackend) Close() error { return nil }

func (m *mockBackend) getApplied(iface string) (traffic.InterfaceQoS, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.applied[iface]
	return v, ok
}

var (
	testBackendOnce    sync.Once
	testBackendInstPtr atomic.Pointer[mockBackend]
)

func setupMockBackend(t *testing.T) *mockBackend {
	t.Helper()

	mb := &mockBackend{applied: map[string]traffic.InterfaceQoS{}}
	testBackendInstPtr.Store(mb)
	testBackendOnce.Do(func() {
		if err := traffic.RegisterBackend("test-shaper", func() (traffic.Backend, error) {
			return testBackendInstPtr.Load(), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := traffic.LoadBackend("test-shaper"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = traffic.CloseBackend()
	})
	return mb
}

// VALIDATES: AC-1 -- session-up with shaper config applies TC.
func TestShaperSessionUpAppliesTC(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: "l2tp-1-100",
		TunnelID:     1,
		SessionID:    100,
		Interface:    "ppp0",
	}))

	qos, ok := mb.getApplied("ppp0")
	if !ok {
		t.Fatal("expected TC applied on ppp0")
	}
	if qos.Qdisc.Type != traffic.QdiscTBF {
		t.Errorf("qdisc type: got %v, want TBF", qos.Qdisc.Type)
	}
	if len(qos.Qdisc.Classes) != 0 {
		t.Errorf("TBF classes: got %v, want none", qos.Qdisc.Classes)
	}
	if qos.Qdisc.DefaultClass != "" {
		t.Errorf("TBF default class: got %q, want none", qos.Qdisc.DefaultClass)
	}
	if qos.Qdisc.RateBps != 10_000_000 {
		t.Errorf("rate: got %d, want 10000000", qos.Qdisc.RateBps)
	}

	// Check session stored.
	key := "l2tp-1-100"
	val, ok := s.sessions.Load(key)
	if !ok {
		t.Fatal("session not stored in map")
	}
	st, ok := val.(sessionState)
	if !ok {
		t.Fatal("stored value is not sessionState")
	}
	if st.iface != "ppp0" {
		t.Errorf("interface: got %q, want %q", st.iface, "ppp0")
	}
}

// VALIDATES: AC-2 -- session-down removes from state.
func TestShaperSessionDownCleansUp(t *testing.T) {
	s := &shaperPlugin{}
	key := "l2tp-1-100"
	s.sessions.Store(key, sessionState{iface: "ppp0", downloadRate: 10_000_000})

	s.onSessionDown(l2tpSessionDown(l2tpevents.SessionDownPayload{
		TunnelID:  1,
		SessionID: 100,
	}))

	if _, ok := s.sessions.Load(key); ok {
		t.Fatal("session should have been removed on session-down")
	}
}

// VALIDATES: AC-3 -- rate-change updates TC.
func TestShaperRateChange(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))

	key := "l2tp-1-100"
	s.sessions.Store(key, sessionState{
		iface:        "ppp0",
		mode:         coreshaper.ModeTBF,
		downloadRate: 10_000_000,
		appliedAt:    time.Now(),
	})

	s.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID:    "l2tp-1-100",
		DownloadRate: 50_000_000,
		UploadRate:   25_000_000,
	})

	qos, ok := mb.getApplied("ppp0")
	if !ok {
		t.Fatal("expected TC applied on ppp0")
	}
	if len(qos.Qdisc.Classes) != 0 {
		t.Errorf("TBF classes: got %v, want none", qos.Qdisc.Classes)
	}
	if qos.Qdisc.DefaultClass != "" {
		t.Errorf("TBF default class: got %q, want none", qos.Qdisc.DefaultClass)
	}
	if qos.Qdisc.RateBps != 50_000_000 {
		t.Errorf("rate after change: got %d, want 50000000", qos.Qdisc.RateBps)
	}

	// Check updated state.
	val, ok := s.sessions.Load(key)
	if !ok {
		t.Fatal("session should still be in map")
	}
	st, ok := val.(sessionState)
	if !ok {
		t.Fatal("stored value is not sessionState")
	}
	if st.downloadRate != 50_000_000 {
		t.Errorf("download rate: got %d, want 50000000", st.downloadRate)
	}
}

// VALIDATES: AC-10 -- no config means no TC applied.
func TestShaperNoConfig(t *testing.T) {
	s := &shaperPlugin{} // no config stored

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: "l2tp-1-100",
		TunnelID:     1,
		SessionID:    100,
		Interface:    "ppp0",
	}))

	key := "l2tp-1-100"
	if _, ok := s.sessions.Load(key); ok {
		t.Fatal("no config means session should not be stored")
	}
}

// VALIDATES: AC-8 -- TBF produces correct InterfaceQoS.
func TestBuildQoSForTBF(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 5_000_000, 0))

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: "l2tp-2-200",
		TunnelID:     2,
		SessionID:    200,
		Interface:    "ppp1",
	}))

	qos, ok := mb.getApplied("ppp1")
	if !ok {
		t.Fatal("expected TC on ppp1")
	}
	if qos.Qdisc.Type != traffic.QdiscTBF {
		t.Errorf("qdisc: got %v, want TBF", qos.Qdisc.Type)
	}
}

// VALIDATES: AC-9 -- HTB produces correct InterfaceQoS with class.
func TestBuildQoSForHTB(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeHTB, 100_000_000, 0))

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: "l2tp-3-300",
		TunnelID:     3,
		SessionID:    300,
		Interface:    "ppp2",
	}))

	qos, ok := mb.getApplied("ppp2")
	if !ok {
		t.Fatal("expected TC on ppp2")
	}
	if qos.Qdisc.Type != traffic.QdiscHTB {
		t.Errorf("qdisc: got %v, want HTB", qos.Qdisc.Type)
	}
	if qos.Qdisc.DefaultClass != "default" {
		t.Errorf("default class: got %q, want %q", qos.Qdisc.DefaultClass, "default")
	}
	if len(qos.Qdisc.Classes) != 1 {
		t.Fatalf("class count: got %d, want 1", len(qos.Qdisc.Classes))
	}
	if qos.Qdisc.Classes[0].Ceil != 100_000_000 {
		t.Errorf("ceil: got %d, want 100000000", qos.Qdisc.Classes[0].Ceil)
	}
}

// TestSessionUpEnforcesUploadRate checks that the configured upload-rate
// reaches an interface. Before this the leaf was stored and reported while no
// queueing discipline or policer carried it.
func TestSessionUpEnforcesUploadRate(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 2_000_000))

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{SubscriberID: "l2tp-4-400", TunnelID: 4, SessionID: 400, Interface: "ppp4"}))

	qos, ok := mb.getApplied("ppp4")
	if !ok {
		t.Fatal("expected TC applied on ppp4")
	}
	if !qos.Ingress.Set() {
		t.Fatal("no ingress policer: the upload rate reaches no interface")
	}
	if qos.Ingress.RateBps != 2_000_000 {
		t.Fatalf("ingress rate = %d, want 2000000", qos.Ingress.RateBps)
	}
	if qos.Ingress.BurstBytes != traffic.PolicerBurstBytes(2_000_000) {
		t.Fatalf("ingress burst = %d, want %d", qos.Ingress.BurstBytes, traffic.PolicerBurstBytes(2_000_000))
	}
}

// TestSessionUpFallsBackToDefaultRateForUpload checks the leaf's documented
// default: an absent upload-rate means the download rate is used in both
// directions, so a session is never left with one direction unenforced.
func TestSessionUpFallsBackToDefaultRateForUpload(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 7_000_000, 0))

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{SubscriberID: "l2tp-5-500", TunnelID: 5, SessionID: 500, Interface: "ppp5"}))

	qos, ok := mb.getApplied("ppp5")
	if !ok {
		t.Fatal("expected TC applied on ppp5")
	}
	if qos.Ingress.RateBps != 7_000_000 {
		t.Fatalf("ingress rate = %d, want the default-rate 7000000", qos.Ingress.RateBps)
	}
}

// TestSessionUpEnforcesRadiusUploadHalf checks the RADIUS answer end to end. A
// Filter-Id of the form rate:<down>/<up> carries two rates, and the upload half
// must reach the interface rather than only the log and the show command.
func TestSessionUpEnforcesRadiusUploadHalf(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeHTB, 10_000_000, 0))

	l2tp.StoreSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(6), 600), &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit"})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(6), 600)) })

	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{SubscriberID: subscriber.SessionID(subscriber.AccessL2TP, uint64(6), 600), TunnelID: 6, SessionID: 600, Interface: "ppp6"}))

	qos, ok := mb.getApplied("ppp6")
	if !ok {
		t.Fatal("expected TC applied on ppp6")
	}
	if qos.Qdisc.Classes[0].Rate != 20_000_000 {
		t.Fatalf("download rate = %d, want 20000000", qos.Qdisc.Classes[0].Rate)
	}
	if qos.Ingress.RateBps != 5_000_000 {
		t.Fatalf("upload rate = %d, want the RADIUS Filter-Id upload half 5000000", qos.Ingress.RateBps)
	}
}

// TestRateChangeUpdatesUploadRate checks the mid-session path. A CoA that
// changes the rate must reprogram both directions: an install-once policer
// leaves the operator's authorization change accepted and unapplied.
func TestRateChangeUpdatesUploadRate(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))

	key := "l2tp-7-700"
	s.sessions.Store(key, sessionState{
		iface:        "ppp7",
		mode:         coreshaper.ModeTBF,
		downloadRate: 10_000_000,
		uploadRate:   1_000_000,
		appliedAt:    time.Now(),
	})

	s.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID:    "l2tp-7-700",
		DownloadRate: 50_000_000,
		UploadRate:   25_000_000,
	})

	qos, ok := mb.getApplied("ppp7")
	if !ok {
		t.Fatal("expected TC applied on ppp7")
	}
	if qos.Ingress.RateBps != 25_000_000 {
		t.Fatalf("ingress rate after change = %d, want 25000000", qos.Ingress.RateBps)
	}
	val, _ := s.sessions.Load(key)
	st, _ := val.(sessionState)
	if st.uploadRate != 25_000_000 {
		t.Fatalf("stored upload rate = %d, want 25000000", st.uploadRate)
	}
}

// TestRateChangeKeepsUploadRateWhenPayloadOmitsIt checks the download-only CoA.
// A payload carrying no upload rate must not silently drop the subscriber's
// existing upload limit to zero, which would leave that direction unenforced.
func TestRateChangeKeepsUploadRateWhenPayloadOmitsIt(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))

	key := "l2tp-8-800"
	s.sessions.Store(key, sessionState{
		iface:        "ppp8",
		mode:         coreshaper.ModeTBF,
		downloadRate: 10_000_000,
		uploadRate:   3_000_000,
		appliedAt:    time.Now(),
	})

	s.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID:    "l2tp-8-800",
		DownloadRate: 20_000_000,
	})

	qos, _ := mb.getApplied("ppp8")
	if qos.Ingress.RateBps != 3_000_000 {
		t.Fatalf("ingress rate = %d, want the session's existing 3000000", qos.Ingress.RateBps)
	}
}

// TestSubscriberSessionUpEnforcesUploadRate checks the PPPoE entry point. Both
// access types terminate on a pppN, so one mechanism covers both, and the
// Filter-Id upload half must reach the policer.
func TestSubscriberSessionUpEnforcesUploadRate(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 4_000_000))

	pppoeSessionUpWithFilterID(t, s, 9, "ppp9", "rate:30mbit/6mbit")

	qos, ok := mb.getApplied("ppp9")
	if !ok {
		t.Fatal("expected TC applied on ppp9")
	}
	if len(qos.Qdisc.Classes) != 0 {
		t.Errorf("TBF classes: got %v, want none", qos.Qdisc.Classes)
	}
	if qos.Qdisc.DefaultClass != "" {
		t.Errorf("TBF default class: got %q, want none", qos.Qdisc.DefaultClass)
	}
	if qos.Qdisc.RateBps != 30_000_000 {
		t.Fatalf("download rate = %d, want 30000000", qos.Qdisc.RateBps)
	}
	if qos.Ingress.RateBps != 6_000_000 {
		t.Fatalf("upload rate = %d, want the argument 6000000", qos.Ingress.RateBps)
	}
}

// TestSubscriberSessionUpFallsBackToConfiguredUploadRate checks the PPPoE
// default. A session whose Access-Accept named no rate gets the
// configured leaves.
func TestSubscriberSessionUpFallsBackToConfiguredUploadRate(t *testing.T) {
	mb := setupMockBackend(t)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 4_000_000))

	pppoeSessionUpWithFilterID(t, s, 10, "ppp10", "")

	qos, _ := mb.getApplied("ppp10")
	if len(qos.Qdisc.Classes) != 0 {
		t.Errorf("TBF classes: got %v, want none", qos.Qdisc.Classes)
	}
	if qos.Qdisc.DefaultClass != "" {
		t.Errorf("TBF default class: got %q, want none", qos.Qdisc.DefaultClass)
	}
	if qos.Qdisc.RateBps != 10_000_000 {
		t.Fatalf("download rate = %d, want the configured default 10000000", qos.Qdisc.RateBps)
	}
	if qos.Ingress.RateBps != 4_000_000 {
		t.Fatalf("upload rate = %d, want the configured upload-rate 4000000", qos.Ingress.RateBps)
	}
}

func TestShaperRefusesMissingDirectionRate(t *testing.T) {
	mb := setupMockBackend(t)
	s := &shaperPlugin{}
	if err := s.applyTC("sub-invalid", traffic.UnitTarget{Name: "ppp-invalid"}, coreshaper.ModeTBF, 0, 0); err == nil {
		t.Fatal("accepted both rates absent")
	}
	if _, ok := mb.getApplied("ppp-invalid"); ok {
		t.Fatal("invalid rates reached the traffic backend")
	}
	if err := s.applyTC("sub-down-only", traffic.UnitTarget{Name: "ppp-down-only"}, coreshaper.ModeTBF, 10_000_000, 0); err != nil {
		t.Fatalf("download-only apply failed: %v", err)
	}
	downQoS, ok := mb.getApplied("ppp-down-only")
	if !ok || downQoS.Qdisc.RateBps != 10_000_000 || downQoS.Ingress.Set() {
		t.Fatalf("unexpected download-only QoS: %+v", downQoS)
	}
	if err := s.applyTC("sub-up-only", traffic.UnitTarget{Name: "ppp-up-only"}, coreshaper.ModeTBF, 0, 2_000_000); err != nil {
		t.Fatalf("upload-only apply failed: %v", err)
	}
	upQoS, ok := mb.getApplied("ppp-up-only")
	if !ok || upQoS.Qdisc.Type != 0 || upQoS.Ingress.RateBps != 2_000_000 {
		t.Fatalf("unexpected upload-only QoS: %+v", upQoS)
	}
}

// TestShaperSkipsSessionWithDedicatedRateOwner proves the shaper ignores
// subscriber sessions that declare their own rate-owner command (such as VPP
// PPPoE policers) while still shaping sessions owned by request l2tp shaper rate.
func TestShaperSkipsSessionWithDedicatedRateOwner(t *testing.T) {
	mb := setupMockBackend(t)
	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 4_000_000))

	vppID := subscriber.SessionID(subscriber.AccessPPPoE, uint64(31), 501)
	s.onSessionUp(&subevents.SessionUpPayload{
		Session: subscriber.Session{
			ID:            vppID,
			AccessType:    subscriber.AccessPPPoE,
			PPPoESID:      501,
			AccessIfIndex: 31,
			PppInterface:  "pppoe_session9",
			RateOwner:     "request pppoe rate",
		},
	})
	if _, ok := mb.getApplied("pppoe_session9"); ok {
		t.Fatal("shaper applied kernel TC to session owned by request pppoe rate")
	}
	if _, stored := s.sessions.Load(vppID); stored {
		t.Fatal("shaper stored session state for dedicated rate-owner session")
	}

	kernelID := subscriber.SessionID(subscriber.AccessPPPoE, uint64(31), 502)
	t.Cleanup(func() { s.sessions.Delete(kernelID) })
	s.onSessionUp(&subevents.SessionUpPayload{
		Session: subscriber.Session{
			ID:            kernelID,
			AccessType:    subscriber.AccessPPPoE,
			PPPoESID:      502,
			AccessIfIndex: 31,
			PppInterface:  "ppp31",
			RateOwner:     rateCommand,
		},
	})
	if _, ok := mb.getApplied("ppp31"); !ok {
		t.Fatal("shaper skipped kernel PPPoE session owned by request l2tp shaper rate")
	}
}

func TestShaperModePolicerSessionUpAndCoA(t *testing.T) {
	mb := setupMockBackend(t)
	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModePolicer, 20_000_000, 5_000_000))

	subID := subscriber.SessionID(subscriber.AccessL2TP, 41, 401)
	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: subID, TunnelID: 41, SessionID: 401, Interface: "ppp41",
	}))
	t.Cleanup(func() { s.sessions.Delete(subID) })

	qos, ok := mb.getApplied("ppp41")
	if !ok {
		t.Fatal("expected TC applied on ppp41")
	}
	if qos.Qdisc.Type != 0 {
		t.Fatalf("mode policer must not set root qdisc, got %v", qos.Qdisc.Type)
	}
	if !qos.Egress.Set() || qos.Egress.RateBps != 20_000_000 {
		t.Fatalf("egress policer = %+v, want 20000000", qos.Egress)
	}
	if !qos.Ingress.Set() || qos.Ingress.RateBps != 5_000_000 {
		t.Fatalf("ingress policer = %+v, want 5000000", qos.Ingress)
	}

	// Switch live session back to tbf via rate transaction.
	tok, err := shaperRateCommand(t, s, rateRequest{
		Operation:    "prepare",
		SubscriberID: subID,
		Interface:    "ppp41",
		Mode:         "tbf",
		DownloadRate: 30_000_000,
	})
	if err != nil {
		t.Fatalf("prepare mode switch: %v", err)
	}
	for _, op := range []string{"apply", "commit"} {
		if _, err := shaperRateCommand(t, s, rateRequest{Operation: op, Token: tok}); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	qos, _ = mb.getApplied("ppp41")
	if qos.Qdisc.Type != traffic.QdiscTBF || qos.Qdisc.RateBps != 30_000_000 || qos.Egress.Set() {
		t.Fatalf("after tbf mode switch QoS = %+v, want TBF 30M without egress policer", qos)
	}
	if qos.Ingress.RateBps != 5_000_000 {
		t.Fatalf("omitted upload on CoA = %d, want preserved 5000000", qos.Ingress.RateBps)
	}
}

func TestShaperPPPoEOverrideAndNoneOptOut(t *testing.T) {
	mb := setupMockBackend(t)
	s := &shaperPlugin{}
	s.cfgPtr.Store(&shaperConfig{
		Policies: map[string]coreshaper.Policy{
			"p1": {Mode: coreshaper.ModeTBF, DownloadRate: 10_000_000, UploadRate: 2_000_000},
			"p2": {Mode: coreshaper.ModePolicer, DownloadRate: 50_000_000, UploadRate: 10_000_000},
		},
		PPPoERef: "p1",
		PPPoEIfaceRefs: map[string]string{
			"eth1": "p2",
			"eth2": coreshaper.NoneRef,
		},
	})

	for idx, tc := range []struct {
		ifName   string
		pppIface string
		wantDown uint64
		wantPol  bool
		wantNone bool
	}{
		{"eth0", "ppp-eth0", 10_000_000, false, false},
		{"eth1", "ppp-eth1", 50_000_000, true, false},
		{"eth2", "ppp-eth2", 0, false, true},
	} {
		sid := uint16(500 + idx)
		id := subscriber.SessionID(subscriber.AccessPPPoE, uint64(idx+10), sid)
		t.Cleanup(func() { s.sessions.Delete(id) })
		s.onSessionUp(&subevents.SessionUpPayload{
			Session: subscriber.Session{
				ID: id, AccessType: subscriber.AccessPPPoE, PPPoESID: sid,
				AccessIfIndex: idx + 10, AccessInterface: tc.ifName, PppInterface: tc.pppIface,
			},
		})
		qos, ok := mb.getApplied(tc.pppIface)
		if tc.wantNone {
			if ok {
				t.Fatalf("%s opted out with none, but got QoS %+v", tc.ifName, qos)
			}
			continue
		}
		if !ok {
			t.Fatalf("%s expected QoS applied", tc.ifName)
		}
		if tc.wantPol {
			if !qos.Egress.Set() || qos.Egress.RateBps != tc.wantDown {
				t.Fatalf("%s egress = %+v, want %d", tc.ifName, qos.Egress, tc.wantDown)
			}
		} else if qos.Qdisc.RateBps != tc.wantDown {
			t.Fatalf("%s TBF download = %d, want %d", tc.ifName, qos.Qdisc.RateBps, tc.wantDown)
		}
	}
}

func TestShaperRADIUSShaperPolicyAndOneSidedWISPr(t *testing.T) {
	mb := setupMockBackend(t)
	coreshaper.Replace(map[string]coreshaper.Policy{
		"gold": {Mode: coreshaper.ModePolicer, DownloadRate: 80_000_000, UploadRate: 20_000_000},
	})
	t.Cleanup(func() { coreshaper.Replace(nil) })

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 3_000_000))

	// Named policy from RADIUS overrides configured policy and uses its own mode.
	id1 := subscriber.SessionID(subscriber.AccessL2TP, 42, 1)
	l2tp.StoreSessionMetadata(id1, &l2tp.AuthMetadata{ShaperPolicy: "gold"})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id1); s.sessions.Delete(id1) })
	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: id1, TunnelID: 42, SessionID: 1, Interface: "ppp-wispr-1",
	}))
	if qos, ok := mb.getApplied("ppp-wispr-1"); !ok || !qos.Egress.Set() || qos.Egress.RateBps != 80_000_000 || qos.Ingress.RateBps != 20_000_000 {
		t.Fatalf("RADIUS shaper:gold QoS = %+v, want 80M/20M policer", qos)
	}

	// One-sided WISPr with configured default policy keeps omitted upload from configured policy.
	id2 := subscriber.SessionID(subscriber.AccessL2TP, 42, 2)
	l2tp.StoreSessionMetadata(id2, &l2tp.AuthMetadata{DownloadRate: 25_000_000})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id2); s.sessions.Delete(id2) })
	s.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: id2, TunnelID: 42, SessionID: 2, Interface: "ppp-wispr-2",
	}))
	if qos, ok := mb.getApplied("ppp-wispr-2"); !ok || qos.Qdisc.RateBps != 25_000_000 || qos.Ingress.RateBps != 3_000_000 {
		t.Fatalf("one-sided WISPr with default QoS = %+v, want 25M/3M", qos)
	}

	// One-sided WISPr with NO configured default policy leaves omitted direction unlimited (0).
	sNoCfg := &shaperPlugin{}
	id3 := subscriber.SessionID(subscriber.AccessL2TP, 42, 3)
	l2tp.StoreSessionMetadata(id3, &l2tp.AuthMetadata{DownloadRate: 12_000_000})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(id3); sNoCfg.sessions.Delete(id3) })
	sNoCfg.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: id3, TunnelID: 42, SessionID: 3, Interface: "ppp-wispr-3",
	}))
	if qos, ok := mb.getApplied("ppp-wispr-3"); !ok || qos.Qdisc.RateBps != 12_000_000 || qos.Ingress.Set() {
		t.Fatalf("one-sided WISPr without default QoS = %+v, want 12M/unlimited", qos)
	}
}
