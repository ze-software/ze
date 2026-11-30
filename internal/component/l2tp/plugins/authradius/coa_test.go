// Design: docs/guide/l2tp.md -- how a CoA or Disconnect-Request selects its session
// Related: rfc5176_owner_apply_test.go -- the real rate owner and the signed exchange
// Related: rfc5176_walk_test.go -- the L2TP snapshot fixture
// Related: acct_counter_lifetime_test.go -- the UDP accountant that issues the id

package l2tpauthradius

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

const (
	coaRouteL2TPInterface  = "ppp-coa-route"
	coaRoutePPPoEInterface = "ppp-coa-route-pppoe"
	coaRouteInitialRate    = 10_000_000
)

// coaRouteFixture is one live L2TP session, published in the L2TP snapshot and
// the subscriber registry the way the L2TP bridge publishes it, shaped by the
// real registered shaper at its 10M default rate, and a CoA listener whose
// owner dispatches and committed events are counted. The registry entry holds
// no Acct-Session-Id until the test records one, as the accountant does.
type coaRouteFixture struct {
	addr    string
	secret  []byte
	backend *coaApplyBackend
	owners  *coaApplyBus
	service *fakeL2TPService
	l2tpID  string
	events  *recordingBus
	logs    *coaLockedLog
	// dispatches counts every call the listener made to an authorization
	// owner; a refusal made before the first prepare leaves it at zero.
	dispatches atomic.Int32
}

func newCoARouteFixture(t *testing.T) *coaRouteFixture {
	t.Helper()
	service := oneSessionService(t)
	original := &service.snap.Tunnels[0].Sessions[0]
	original.PppInterface = coaRouteL2TPInterface
	owners, backend, bridge := startCoARateOwner(t)
	f := &coaRouteFixture{
		secret: []byte("test-coa-route"), backend: backend, owners: owners,
		service: service, l2tpID: original.SubscriberID, events: &recordingBus{},
		logs: captureCoALogs(t),
	}
	f.publish(t, &subscriber.Session{
		ID: original.SubscriberID, L2TPBirth: original.Birth, AccessType: subscriber.AccessL2TP,
		State: subscriber.StateActive, Username: "alice", TunnelID: 10, SessionID: 20,
		PppInterface: coaRouteL2TPInterface,
	})
	l2tp.PublishService(service)
	t.Cleanup(func() { l2tp.PublishService(nil) })
	cl, err := newCoAListener(coaListenerConfig{
		AllowedSources: coaLoopbackSources(), DefaultSecret: f.secret, Bus: f.events,
		Dispatch: func(ctx context.Context, command string, args []string, peer string) (string, json.RawMessage, error) {
			f.dispatches.Add(1)
			out, err := bridge.ExecuteCommand(ctx, "coa-route", command, args, peer, nil)
			if err != nil {
				return "error", nil, err
			}
			return out.Status, out.Data, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	f.addr = cl.conn.LocalAddr().String()
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	return f
}

// publish shapes the session at the default rate and adds its registry entry,
// as a transport does at its session-up. Cleanup ends both.
func (f *coaRouteFixture) publish(t *testing.T, sess *subscriber.Session) {
	t.Helper()
	if _, err := subevents.SessionUp.Emit(f.owners, &subevents.SessionUpPayload{Session: *sess}); err != nil {
		t.Fatal(err)
	}
	down := subscriber.Session{
		ID: sess.ID, L2TPBirth: sess.L2TPBirth, AccessType: sess.AccessType,
		TunnelID: sess.TunnelID, SessionID: sess.SessionID,
		AccessIfIndex: sess.AccessIfIndex, PPPoESID: sess.PPPoESID,
	}
	t.Cleanup(func() {
		if _, err := subevents.SessionDown.Emit(f.owners, &subevents.SessionDownPayload{Session: down}); err != nil {
			t.Error(err)
		}
	})
	subscriber.DefaultRegistry.Add(sess)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(sess.ID) })
}

// addPPPoE publishes a live PPPoE session beside the L2TP one: access
// interface eth1 (ifindex 3), PPPoE session ID 7, user bob.
func (f *coaRouteFixture) addPPPoE(t *testing.T) subscriber.Session {
	t.Helper()
	sess := subscriber.Session{
		ID: subscriber.SessionID(subscriber.AccessPPPoE, 3, 7), AccessType: subscriber.AccessPPPoE,
		State: subscriber.StateActive, Username: "bob", AccessInterface: "eth1",
		AccessIfIndex: 3, PPPoESID: 7, PppInterface: coaRoutePPPoEInterface,
	}
	f.publish(t, &sess)
	f.wantRate(t, coaRoutePPPoEInterface, coaRouteInitialRate)
	return sess
}

// entry answers the registry entry id names.
func (f *coaRouteFixture) entry(t *testing.T, id string) subscriber.Session {
	t.Helper()
	sess, found := subscriber.DefaultRegistry.Get(id)
	if !found {
		t.Fatalf("the registry holds no entry for %s", id)
	}
	return sess
}

func (f *coaRouteFixture) send(t *testing.T, code uint8, attrs ...radius.Attr) *radius.Packet {
	t.Helper()
	return sendAppliedCoA(t, f.addr, code, f.secret, attrs)
}

func (f *coaRouteFixture) wantRate(t *testing.T, iface string, rate uint64) {
	t.Helper()
	qos, err := f.backend.ListQdiscs(iface)
	if err != nil {
		t.Fatal(err)
	}
	if qos.Qdisc.RateBps != rate {
		t.Errorf("%s download rate: got %d, want %d", iface, qos.Qdisc.RateBps, rate)
	}
}

// wantNothingChanged fails when a refused request reached an authorization
// owner or emitted a committed event.
func (f *coaRouteFixture) wantNothingChanged(t *testing.T) {
	t.Helper()
	if got := f.dispatches.Load(); got != 0 {
		t.Errorf("refused request reached the authorization owners %d times, want none", got)
	}
	if got := len(f.events.recorded()); got != 0 {
		t.Errorf("refused request emitted %d events, want none", got)
	}
}

// issueAcctSessionID starts sess's accounting on acct, as the session's first
// address assignment does, and answers the Acct-Session-Id its Accounting-Start
// carried, after checking the registry entry holds that same id.
func (f *coaRouteFixture) issueAcctSessionID(t *testing.T, acct *radiusAcct, capture *acctCapture, sess *subscriber.Session, addr string) string {
	t.Helper()
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{Session: *sess, Address: netip.MustParseAddr(addr)})
	start := capture.waitForCounterRecord(t, sess.Username+" Start", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusStart && p.username == sess.Username
	})
	if start.sessionID == "" {
		t.Fatalf("%s Start carries no Acct-Session-Id", sess.Username)
	}
	if held := f.entry(t, sess.ID).AcctSessionID; held != start.sessionID {
		t.Fatalf("%s registry entry holds Acct-Session-Id %q, its Start carried %q", sess.Username, held, start.sessionID)
	}
	return start.sessionID
}

// coaLockedLog collects the package logger's lines. The listener logs from its
// own goroutine, so every access holds mu.
type coaLockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *coaLockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *coaLockedLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *coaLockedLog) contains(line string) bool {
	return strings.Contains(l.text(), line)
}

func captureCoALogs(t *testing.T) *coaLockedLog {
	t.Helper()
	logs := &coaLockedLog{}
	previous := loggerPtr.Load()
	loggerPtr.Store(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { loggerPtr.Store(previous) })
	return logs
}

// The warning each CoA route logs when it refuses a CoS profile for a session
// with no access interface (coa.go applySubscriberCoA, handleCoA's walk).
const (
	coaRegistryCoSRefusal = "coa: CoS change asked for a subscriber session with no access interface"
	coaWalkCoSRefusal     = "coa: CoS change asked for an L2TP-only session with no access interface"
)

// TestCoAMatchesIssuedAcctSessionID names a live PPPoE and a live L2TP session
// by the Acct-Session-Id each one's Accounting-Start carried, after the real
// accountant issued it.
//
// VALIDATES: AC-3, AC-15, RFC 5176 Section 3: the id the accountant recorded
// on the registry entry before the Start selects that session alone. A CoA
// rate change named by it is CoA-ACKed with the rate installed on that
// session's interface and not on the other's; an L2TP Disconnect-Request named
// by it tears the session down with Disconnect-ACK; a PPPoE Disconnect-Request
// named by it is located on the registry and ended through the DisconnectHandler
// registered for PPPoE, once, with cause Admin Reset, and answered Disconnect-ACK
// with the session gone from the registry and no L2TP session torn down. The
// canonical subscriber ID of either session, and an id Ze never issued, match
// nothing: NAK 503, no rate change, no teardown, no owner or disconnect handler
// reached.
// PREVENTS: CoA matching an id no RADIUS server holds (the canonical subscriber
// ID the transports once wrote on the entry), or missing the one it does hold.
// Red when recordIssuedID (acct.go) records nothing: every issued id draws 503
// and issueAcctSessionID fails first. Red when findSubscriberSession reads the
// entry by its registry key rather than by its Acct-Session-Id: the canonical
// PPPoE ID then draws CoA-ACK. Red when handleDisconnect answers a PPPoE
// registry hit without its registered DisconnectHandler (the NAK 504 it gave
// before AC-15), or sends it down the L2TP walk (503).
func TestCoAMatchesIssuedAcctSessionID(t *testing.T) {
	f := newCoARouteFixture(t)
	l2tpSess := f.entry(t, f.l2tpID)
	pppoeSess := f.addPPPoE(t)
	pppoeEnds := registerPPPoEDisconnect(t, nil)
	acct, capture := newCounterAccounting(t, time.Hour)
	l2tpIssued := f.issueAcctSessionID(t, acct, capture, &l2tpSess, "198.51.100.20")
	pppoeIssued := f.issueAcctSessionID(t, acct, capture, &pppoeSess, "198.51.100.21")

	for _, unissued := range []string{l2tpSess.ID, pppoeSess.ID, "10-20-000000000000000000000000-999"} {
		response := f.send(t, radius.CodeCoARequest,
			radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(unissued)},
			radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
		wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
		response = f.send(t, radius.CodeDisconnectRequest,
			radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(unissued)})
		wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotFound)
	}
	f.wantNothingChanged(t)
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	f.wantRate(t, coaRoutePPPoEInterface, coaRouteInitialRate)
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("an id Ze never issued tore down %d sessions", got)
	}
	if got := pppoeEnds.count(); got != 0 {
		t.Fatalf("an id Ze never issued reached the PPPoE disconnect handler %d times", got)
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(l2tpIssued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("CoA naming the L2TP session's issued id: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)
	f.wantRate(t, coaRoutePPPoEInterface, coaRouteInitialRate)

	response = f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(pppoeIssued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("30mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("CoA naming the PPPoE session's issued id: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRoutePPPoEInterface, 30_000_000)
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)

	response = f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(pppoeIssued)})
	if response.Code != radius.CodeDisconnectACK {
		t.Fatalf("Disconnect naming the PPPoE session's issued id: got code %d, want Disconnect-ACK", response.Code)
	}
	if got := pppoeEnds.count(); got != 1 {
		t.Fatalf("PPPoE disconnect handler calls after its Disconnect-ACK: got %d, want 1", got)
	}
	if ended, cause := pppoeEnds.last(); ended != pppoeSess.ID || cause != l2tpevents.TerminateCauseAdminReset {
		t.Errorf("PPPoE disconnect handler ended %q with cause %d, want %q with Admin Reset", ended, cause, pppoeSess.ID)
	}
	if _, found := subscriber.DefaultRegistry.Get(pppoeSess.ID); found {
		t.Error("the PPPoE session is still registered after its Disconnect-ACK")
	}
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("a PPPoE Disconnect-Request tore down %d L2TP sessions", got)
	}

	response = f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(l2tpIssued)})
	if response.Code != radius.CodeDisconnectACK {
		t.Fatalf("Disconnect naming the L2TP session's issued id: got code %d, want Disconnect-ACK", response.Code)
	}
	if got := f.service.teardowns.Load(); got != 1 {
		t.Errorf("L2TP teardowns after its Disconnect-ACK: got %d, want 1", got)
	}
}

// TestCoAL2TPCoSProfileRefusedOnRegistryRoute names a live L2TP session by
// the issued id its registry entry holds and asks for a rate and a CoS profile.
//
// VALIDATES: AC-31: the request takes the registry route, whose
// applySubscriberCoA refuses the CoS profile because an L2TP entry carries no
// access interface: CoA-NAK 506, no authorization owner prepared, no event
// emitted, the installed rate unchanged, and the registry route's warning
// logged rather than the walk's. The same request with the rate alone is
// CoA-ACKed with the rate installed, so the refusal is the CoS profile's.
// PREVENTS: an L2TP CoA naming its issued id falling to the walk, or a rate
// change made behind a NAK for the CoS part (RFC 5176 Section 2.3 atomicity).
// Red when findSubscriberSession misses the issued id (the walk's warning is
// logged instead), and when applySubscriberCoA's access-interface guard is
// removed (the rate owner is prepared and the NAK comes from the CoS owner, or
// an ACK reports a change Ze did not make).
func TestCoAL2TPCoSProfileRefusedOnRegistryRoute(t *testing.T) {
	f := newCoARouteFixture(t)
	const issued = "10-20-0123456789abcdef01234567-1"
	// The accountant records the id its Start carried (acct.go recordIssuedID).
	if !subscriber.DefaultRegistry.SetAcctSessionID(f.l2tpID, issued) {
		t.Fatal("fixture subscriber left the registry")
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("cos:gold")})
	wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
	f.wantNothingChanged(t)
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	if !f.logs.contains(coaRegistryCoSRefusal) {
		t.Errorf("the registry route did not refuse the CoS profile; logged: %q", f.logs.text())
	}
	if f.logs.contains(coaWalkCoSRefusal) {
		t.Error("a CoA naming the issued id was refused by the walk, not the registry route")
	}

	response = f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("rate-only CoA naming the issued id: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)
}

// TestCoAWalkRefusesL2TPCoSProfile names the live L2TP session by User-Name and
// NAS-Port with no Acct-Session-Id and asks for a rate and a CoS profile.
//
// VALIDATES: AC-31: the walk (oneSession over findSessions) refuses the CoS
// profile for an L2TP session, which has no access interface: CoA-NAK 506, no
// authorization owner prepared, no event emitted, the installed rate
// unchanged, and the walk's warning logged.
// PREVENTS: the walk applying the rate half of a request it cannot carry out
// whole (RFC 5176 Section 2.3 atomicity).
// Red when handleCoA's walk drops its cosProfile guard: the rate owner is
// prepared before the CoS owner refuses, and the walk's warning is not logged.
func TestCoAWalkRefusesL2TPCoSProfile(t *testing.T) {
	f := newCoARouteFixture(t)
	// The session's accounting runs, so its entry holds an issued id the
	// request does not name.
	if !subscriber.DefaultRegistry.SetAcctSessionID(f.l2tpID, "10-20-0123456789abcdef01234567-2") {
		t.Fatal("fixture subscriber left the registry")
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		radius.Attr{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("cos:gold")})
	wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
	f.wantNothingChanged(t)
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	if !f.logs.contains(coaWalkCoSRefusal) {
		t.Errorf("the walk did not refuse the CoS profile; logged: %q", f.logs.text())
	}
}
