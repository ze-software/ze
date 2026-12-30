// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper on the subscriber namespace
// Related: shaper.go -- the subscriber session handlers these tests drive

package l2tpshaper

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

// l2tpSessionUp builds the subscriber session-up the L2TP bridge publishes for
// one L2TP session (subscriberBridge.onSessionUp): the shaper reads the
// subscriber namespace alone, so an L2TP test session reaches it this way.
func l2tpSessionUp(p l2tpevents.SessionUpPayload) *subevents.SessionUpPayload {
	return &subevents.SessionUpPayload{Session: subscriber.Session{
		ID: l2tpTestID(p.SubscriberID, p.TunnelID, p.SessionID), L2TPBirth: p.Birth,
		AccessType: subscriber.AccessL2TP, State: subscriber.StateActive,
		TunnelID: p.TunnelID, SessionID: p.SessionID,
		PppInterface: p.Interface, AccessInterface: p.AccessInterface,
	}}
}

// l2tpSessionDown builds the subscriber session-down the L2TP bridge publishes
// (subscriberBridge.onSessionDown).
func l2tpSessionDown(p l2tpevents.SessionDownPayload) *subevents.SessionDownPayload {
	return &subevents.SessionDownPayload{
		Session: subscriber.Session{
			ID: l2tpTestID(p.SubscriberID, p.TunnelID, p.SessionID), L2TPBirth: p.Birth,
			AccessType: subscriber.AccessL2TP, State: subscriber.StateTerminating,
			TunnelID: p.TunnelID, SessionID: p.SessionID, Username: p.Username,
		},
		Reason:          "session-down",
		NetworkLifetime: p.NetworkLifetime,
	}
}

// l2tpTestID is the test session's canonical ID: the one the payload names,
// else the readable tunnel/session form these tests use for an L2TP session.
func l2tpTestID(id string, tunnelID, sessionID uint16) string {
	if id != "" {
		return id
	}
	return subscriber.SessionID(subscriber.AccessL2TP, uint64(tunnelID), sessionID)
}

// pppoeTestSession is a PPPoE session on access ifindex 3 as the PPPoE
// subsystem publishes it: canonical ID, no tunnel and no L2TP session labels.
func pppoeTestSession(sid uint16, pppInterface string) subscriber.Session {
	return subscriber.Session{
		ID:         subscriber.SessionID(subscriber.AccessPPPoE, 3, sid),
		AccessType: subscriber.AccessPPPoE, State: subscriber.StateActive,
		PPPoESID: sid, AccessIfIndex: 3, AccessInterface: "eth3",
		PppInterface: pppInterface,
	}
}

// restoringBackend records RestoreOriginal, the call that puts back the
// interface's original queueing discipline on session-down.
type restoringBackend struct {
	*mockBackend
	restoreMu sync.Mutex
	restored  []string
}

func (b *restoringBackend) RestoreOriginal(_ context.Context, ifaceName string) error {
	b.restoreMu.Lock()
	defer b.restoreMu.Unlock()
	b.restored = append(b.restored, ifaceName)
	return nil
}

func (b *restoringBackend) restoredInterfaces() []string {
	b.restoreMu.Lock()
	defer b.restoreMu.Unlock()
	return slices.Clone(b.restored)
}

var (
	restoringRegistration sync.Once
	restoringCurrent      atomic.Pointer[restoringBackend]
)

func setupRestoringBackend(t *testing.T) *restoringBackend {
	t.Helper()
	backend := &restoringBackend{mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}}}
	restoringCurrent.Store(backend)
	restoringRegistration.Do(func() {
		if err := traffic.RegisterBackend("test-shaper-restore", func() (traffic.Backend, error) {
			return restoringCurrent.Load(), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := traffic.LoadBackend("test-shaper-restore"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = traffic.CloseBackend() })
	return backend
}

// pppoeSessionUpWithFilterID publishes a PPPoE session-up whose Access-Accept
// carried filterID (empty: none) under the session's canonical ID, as the
// RADIUS handler stores it before the session comes up.
func pppoeSessionUpWithFilterID(t *testing.T, s *shaperPlugin, sid uint16, pppInterface, filterID string) subscriber.Session {
	t.Helper()
	sess := pppoeTestSession(sid, pppInterface)
	if filterID != "" {
		l2tp.StoreSessionMetadata(sess.ID, &l2tp.AuthMetadata{FilterID: filterID})
		t.Cleanup(func() { l2tp.ClearSessionMetadata(sess.ID) })
	}
	s.onSessionUp(&subevents.SessionUpPayload{Session: sess})
	return sess
}

// shaperRateCommand runs one `request l2tp shaper rate` transaction step as
// the CoA listener sends it (coa_transaction.go confirmCoA).
func shaperRateCommand(t *testing.T, s *shaperPlugin, request rateRequest) (string, error) {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := s.rateOperation([]string{"transaction", string(data)}, "192.0.2.1")
	if err != nil {
		return "", err
	}
	tokens, ok := answer.(map[string]string)
	if !ok {
		t.Fatalf("rate transaction answered %T, want a token map", answer)
	}
	return tokens[rateAnswerTokenKey], nil
}

// shaperRow is one `show l2tp shaper` row, decoded from its JSON as an
// operator's client reads it.
type shaperRow struct {
	SubscriberID string `json:"subscriber-id"`
	AccessType   string `json:"access-type"`
	TunnelID     uint16 `json:"tunnel-id"`
	SessionID    uint16 `json:"session-id"`
	Interface    string `json:"interface"`
	DownloadRate uint64 `json:"download-rate-bps"`
	UploadRate   uint64 `json:"upload-rate-bps"`
}

func showShaperRows(t *testing.T, s *shaperPlugin) (rows []shaperRow, raw string) {
	t.Helper()
	data, err := json.Marshal(s.showSessions())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	return rows, string(data)
}

// VALIDATES: AC-3, AC-5 (D-3, D-4) -- a PPPoE session reaches the shaper
// through subevents alone: its Filter-Id rate is applied on its pppN, it is
// stored under its canonical subscriber ID and listed by `show l2tp shaper`, a
// CoA rate transaction naming that ID changes the installed rate and the row,
// and subscriber session-down restores the original qdisc and forgets it.
// PREVENTS: a PPPoE session shaped with no s.sessions record, absent from the
// show output, invisible to the CoA transaction and never restored.
func TestShaperRecordsPPPoESession(t *testing.T) {
	backend := setupRestoringBackend(t)
	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))

	sess := pppoeSessionUpWithFilterID(t, s, 7, "ppp-pppoe-7", "rate:20mbit/5mbit")

	qos, ok := backend.getApplied("ppp-pppoe-7")
	if !ok {
		t.Fatal("PPPoE session-up applied no shaping on its pppN")
	}
	if qos.Qdisc.RateBps != 20_000_000 || qos.Ingress.RateBps != 5_000_000 {
		t.Fatalf("installed %d/%d, want the Filter-Id rate 20000000/5000000", qos.Qdisc.RateBps, qos.Ingress.RateBps)
	}
	rows, raw := showShaperRows(t, s)
	if len(rows) != 1 {
		t.Fatalf("show l2tp shaper lists %d rows, want the PPPoE session: %s", len(rows), raw)
	}
	want := shaperRow{SubscriberID: sess.ID, AccessType: string(subscriber.AccessPPPoE),
		Interface: "ppp-pppoe-7", DownloadRate: 20_000_000, UploadRate: 5_000_000}
	if rows[0] != want {
		t.Fatalf("show l2tp shaper row = %+v, want %+v", rows[0], want)
	}
	if strings.Contains(raw, "tunnel-id") {
		t.Errorf("a PPPoE row carries L2TP labels: %s", raw)
	}

	token, err := shaperRateCommand(t, s, rateRequest{Operation: "prepare", SubscriberID: sess.ID,
		Interface: "ppp-pppoe-7", DownloadRate: 40_000_000})
	if err != nil {
		t.Fatalf("prepare for the PPPoE subscriber: %v", err)
	}
	for _, operation := range []string{"apply", "commit"} {
		if _, err := shaperRateCommand(t, s, rateRequest{Operation: operation, Token: token}); err != nil {
			t.Fatalf("%s: %v", operation, err)
		}
	}
	qos, _ = backend.getApplied("ppp-pppoe-7")
	if qos.Qdisc.RateBps != 40_000_000 {
		t.Fatalf("CoA left the installed download rate at %d, want 40000000", qos.Qdisc.RateBps)
	}
	rows, raw = showShaperRows(t, s)
	if len(rows) != 1 || rows[0].DownloadRate != 40_000_000 || rows[0].UploadRate != 5_000_000 {
		t.Fatalf("show l2tp shaper after the CoA = %s, want 40000000 down and the kept 5000000 up", raw)
	}

	s.onSessionDown(&subevents.SessionDownPayload{Session: sess, Reason: "padt"})
	if restored := backend.restoredInterfaces(); !slices.Equal(restored, []string{"ppp-pppoe-7"}) {
		t.Fatalf("session-down restored %v, want the original qdisc of ppp-pppoe-7", restored)
	}
	if _, stored := s.sessions.Load(sess.ID); stored {
		t.Fatal("session-down left the PPPoE session in the shaper's table")
	}
	if rows, raw := showShaperRows(t, s); len(rows) != 0 {
		t.Fatalf("show l2tp shaper after session-down = %s, want no row", raw)
	}
}

// VALIDATES: AC-4 (D-3) -- a rate transaction naming a subscriber the shaper
// never shaped is refused at prepare, so the CoA listener answers CoA-NAK.
// PREVENTS: a prepare admitted on the interface's confirmed state alone, which
// changed a rate no recorded session owned.
func TestShaperRatePrepareRefusesUnshapedSubscriber(t *testing.T) {
	setupRestoringBackend(t)
	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))
	pppoeSessionUpWithFilterID(t, s, 8, "ppp-pppoe-8", "")

	other := pppoeTestSession(9, "ppp-pppoe-8")
	_, err := shaperRateCommand(t, s, rateRequest{Operation: "prepare", SubscriberID: other.ID,
		Interface: "ppp-pppoe-8", DownloadRate: 40_000_000})
	if err == nil {
		t.Fatal("prepare for a subscriber the shaper never shaped was admitted")
	}
	if !strings.Contains(err.Error(), other.ID) {
		t.Errorf("refusal %q does not name the subscriber", err)
	}
}

// TestSessionUpWithoutPPPInterfaceRaisesDefect checks that a session-up with
// no PPP interface is reported, not only logged.
//
// VALIDATES: the shaper raises an error event under doctor-internal-defect,
// named by the subscriber and carrying its fix, and shapes nothing.
// PREVENTS: an unshaped subscriber session that only a log line records, which
// `ze show errors` and `ze show doctor` never show.
func TestSessionUpWithoutPPPInterfaceRaisesDefect(t *testing.T) {
	mb := setupMockBackend(t)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	s := &shaperPlugin{}
	s.cfgPtr.Store(testShaperConfig(coreshaper.ModeTBF, 10_000_000, 0))
	sess := pppoeSessionUpWithFilterID(t, s, 11, "", "")

	if _, stored := s.sessions.Load(sess.ID); stored {
		t.Fatal("a session with no PPP interface was recorded as shaped")
	}
	mb.mu.Lock()
	applied := len(mb.applied)
	mb.mu.Unlock()
	if applied != 0 {
		t.Fatalf("TC applied on %d interface(s) for a session with no PPP interface", applied)
	}
	var found *report.Issue
	events := report.Errors(0)
	for i := range events {
		if events[i].Source == Name && events[i].Code == report.CodeInternalDefect {
			found = &events[i]
		}
	}
	if found == nil {
		t.Fatalf("no %s error event from %s; events: %+v", report.CodeInternalDefect, Name, events)
	}
	if found.Subject != sess.ID {
		t.Errorf("event subject = %q, want the subscriber %q", found.Subject, sess.ID)
	}
	if found.Fix != "ze show errors" {
		t.Errorf("event fix = %q, want %q", found.Fix, "ze show errors")
	}
}
