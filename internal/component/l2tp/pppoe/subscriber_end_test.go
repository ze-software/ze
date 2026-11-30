// Design: docs/architecture/l2tp/subscriber-session-model.md -- ends a transport starts: Disconnect-Request and RADIUS timers
// Related: subscriber_end.go -- disconnectSubscriber, armRADIUSTimers, endAdmission
// Related: ../subscriber_timeout.go -- StartSubscriberTimeouts, the timers these tests drive

package pppoe

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/report"
)

// endFixture is one PPPoE session brought up through a genuine PPP Driver, as
// TestPPPoESessionUpCarriesRadiusRates does, with its Access-Accept metadata
// stored before the session-up, the session-downs it publishes and the PADT
// frames its access server sends counted.
type endFixture struct {
	sub    *Subsystem
	server *InterfaceServer
	owner  *fixtureCurrentPPP
	sid    uint16
	id     string
	downs  chan *subevents.SessionDownPayload
	padts  atomic.Int32
}

func startEndFixture(t *testing.T, ifIndex int, sid uint16, meta *l2tp.AuthMetadata) *endFixture {
	t.Helper()
	bus := newRecordBus()
	f := &endFixture{sub: newTestSubsystem(t, bus, ifIndex), sid: sid, id: pppoeSessionID(ifIndex, sid),
		downs: make(chan *subevents.SessionDownPayload, 4)}
	f.server = f.sub.servers[ifIndex]
	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, byte(ifIndex)}
	if err := f.server.sessions.Add(&Session{SID: sid, MAC: mac, IfName: "eth0", Opened: fixtureOpened(t, "ppp-end")}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(f.id) })
	l2tp.StoreSessionMetadata(f.id, meta)
	t.Cleanup(func() { l2tp.ClearSessionMetadata(f.id) })
	f.server.sendFrameFn = func([]byte) { f.padts.Add(1) }
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { f.downs <- p })
	f.owner = fixtureCurrentStart(t, f.server, f.server.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	f.owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	f.sub.handlePPPEvent(f.owner.up(t))
	if _, registered := subscriber.DefaultRegistry.Get(f.id); !registered {
		t.Fatal("session-up did not register the session")
	}
	return f
}

// armed reports whether the session's admission holds a running RADIUS timer.
func (f *endFixture) armed() bool {
	st := f.server.sessions
	st.mu.Lock()
	defer st.mu.Unlock()
	session := st.sessions[f.sid]
	if session == nil {
		return false
	}
	return session.radiusTimers.Armed()
}

// finish hands PPP's terminal Down to the subsystem, as its event consumer
// does, and answers the one session-down the subsystem published.
func (f *endFixture) finish(t *testing.T) *subevents.SessionDownPayload {
	t.Helper()
	return f.deliver(t, f.stopped(t))
}

// stopped answers PPP's terminal Down without handing it to the subsystem. The
// test is the subsystem's only PPP event consumer, so until deliver runs the
// admission stays open: no session-down is published, no PADT is sent and the
// registry entry and the table row stay.
func (f *endFixture) stopped(t *testing.T) ppp.EventSessionDown {
	t.Helper()
	down, ok := f.owner.next(t).(ppp.EventSessionDown)
	if !ok {
		t.Fatal("ending the session did not stop PPP")
	}
	if down.Cause == l2tpevents.TerminateCauseUnspecified {
		t.Fatal("PPP's Down names no cause")
	}
	return down
}

// deliver hands down to the subsystem, as its event consumer does, and answers
// the one session-down the subsystem published.
func (f *endFixture) deliver(t *testing.T, down ppp.EventSessionDown) *subevents.SessionDownPayload {
	t.Helper()
	f.sub.handlePPPEvent(down)
	select {
	case published := <-f.downs:
		select {
		case second := <-f.downs:
			t.Fatalf("the end published a second session-down: %+v", second)
		default:
		}
		return published
	default:
		t.Fatal("the end published no subscriber session-down")
		return nil
	}
}

// VALIDATES: AC-20 (Session-Timeout half), D-11 -- a PPPoE session whose
// Access-Accept carried Session-Timeout 1 is ended about one second after its
// first activation, through the timer the L2TP reactor runs
// (l2tp.StartSubscriberTimeouts): PPP stops, the subsystem publishes one
// session-down with cause Session-Timeout (though PPP names its own stop NAS
// Request), sends the PADT and removes the registry entry.
// PREVENTS: a PPPoE session served past its RADIUS Session-Timeout (RFC 2865
// Section 5.27), and a timer Stop reporting NAS Request. Red when onSessionUp
// arms no timer (no Down within the fixture's five seconds), or when
// endAdmission stops PPP without recordEndCause (cause NAS Request).
func TestPPPoESessionTimeoutEnforced(t *testing.T) {
	f := startEndFixture(t, 23, 86, &l2tp.AuthMetadata{SessionTimeout: 1})
	if !f.armed() {
		t.Fatal("first activation armed no Session-Timeout timer")
	}
	down := f.finish(t)
	if down.Cause != l2tpevents.TerminateCauseSessionTimeout {
		t.Errorf("session-down cause %d, want Session-Timeout (%d)", down.Cause, l2tpevents.TerminateCauseSessionTimeout)
	}
	if got := f.padts.Load(); got != 1 {
		t.Errorf("PADT frames sent: got %d, want 1", got)
	}
	if _, registered := subscriber.DefaultRegistry.Get(f.id); registered {
		t.Error("the timed-out session is still registered")
	}
}

// VALIDATES: AC-20 survivor -- a PPPoE session whose Access-Accept carried no
// Session-Timeout arms no timer and starts no timer goroutine.
// PREVENTS: a timer armed from a zero Session-Timeout, which would end every
// session at once. Red when StartSubscriberTimeouts arms a timer for 0.
func TestPPPoESessionWithoutTimeoutArmsNone(t *testing.T) {
	f := startEndFixture(t, 24, 87, &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit"})
	if f.armed() {
		t.Fatal("a session with no Session-Timeout armed a timer")
	}
}

// idleCounterUnreadCode is the doctor code the l2tp idle timer raises for a
// receive counter it cannot read.
const idleCounterUnreadCode = "doctor-l2tp-idle-counter-unread"

// idleArmed reports whether the session's admission holds a running
// Idle-Timeout timer.
func (f *endFixture) idleArmed() bool {
	st := f.server.sessions
	st.mu.Lock()
	defer st.mu.Unlock()
	session := st.sessions[f.sid]
	if session == nil {
		return false
	}
	return session.radiusTimers.IdleArmed()
}

// armIdle stores an Access-Accept Idle-Timeout of one second for the fixture's
// session, which came up with none, and arms its timers as onSessionUp does,
// with read as the receive counter reader. The test's end stops the timers.
func (f *endFixture) armIdle(t *testing.T, read func(iface string) (uint64, error)) {
	t.Helper()
	l2tp.StoreSessionMetadata(f.id, &l2tp.AuthMetadata{IdleTimeout: 1})
	session := f.server.sessions.Lookup(f.sid)
	f.sub.armRADIUSTimers(f.server, session, f.id, "ppp-end", read)
	t.Cleanup(func() { f.server.sessions.stopRADIUSTimers(session) })
	if !f.idleArmed() {
		t.Fatal("an Idle-Timeout of one second armed no idle timer")
	}
}

// idleUnreadWarnings counts the warnings raised under
// doctor-l2tp-idle-counter-unread for subscriberID.
func idleUnreadWarnings(subscriberID string) int {
	raised := 0
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code != idleCounterUnreadCode {
			continue
		}
		if warnings[i].Subject == subscriberID {
			raised++
		}
	}
	return raised
}

// VALIDATES: AC-20 (Idle-Timeout half), D-11 -- a PPPoE session whose
// Access-Accept carried Idle-Timeout arms the idle timer at its first
// activation, through the timer the L2TP reactor runs.
// PREVENTS: a PPPoE session never ended for inactivity (RFC 2865 Section
// 5.28). Red when StartSubscriberTimeouts arms no idle timer, or when
// onSessionUp arms no timer at all.
func TestPPPoEIdleTimeoutArmedAtSessionUp(t *testing.T) {
	f := startEndFixture(t, 27, 91, &l2tp.AuthMetadata{IdleTimeout: 3600})
	session := f.server.sessions.Lookup(f.sid)
	t.Cleanup(func() { f.server.sessions.stopRADIUSTimers(session) })
	if !f.idleArmed() {
		t.Fatal("first activation armed no Idle-Timeout timer")
	}
}

// VALIDATES: AC-20 (Idle-Timeout half), D-11 -- a PPPoE session whose receive
// counter stops moving is ended by its Idle-Timeout timer: PPP stops, the
// subsystem publishes one session-down with cause Idle-Timeout, the cause its
// Accounting-Stop carries as Acct-Terminate-Cause (RFC 2866 Section 5.10 value
// 4), sends the PADT and removes the registry entry.
// PREVENTS: an idle PPPoE session kept up, or ended under another cause. Red
// when watchIdleTimeout ends nothing on an unmoving counter (no Down within
// the fixture's five seconds), when it passes a cause other than Idle-Timeout,
// or when the PPPoE end skips recordEndCause (cause NAS Request).
func TestPPPoEIdleTimeoutEndsIdleSession(t *testing.T) {
	f := startEndFixture(t, 28, 92, &l2tp.AuthMetadata{})
	var reads atomic.Int32
	f.armIdle(t, func(iface string) (uint64, error) {
		reads.Add(1)
		if iface != "ppp-end" {
			return 0, errors.New("the idle timer read " + iface + ", not the session's pppN")
		}
		return 4096, nil
	})
	down := f.finish(t)
	if down.Cause != l2tpevents.TerminateCauseIdleTimeout {
		t.Errorf("session-down cause %d, want Idle-Timeout (%d)", down.Cause, l2tpevents.TerminateCauseIdleTimeout)
	}
	if got := reads.Load(); got < 2 {
		t.Errorf("the idle timer ended the session after %d counter reads, want a first reading and an equal one", got)
	}
	if got := f.padts.Load(); got != 1 {
		t.Errorf("PADT frames sent: got %d, want 1", got)
	}
	if _, registered := subscriber.DefaultRegistry.Get(f.id); registered {
		t.Error("the idle session is still registered")
	}
}

// VALIDATES: AC-21 on PPPoE, D-12 -- a PPPoE session whose receive counter
// cannot be read stays up: its idle timer keeps reading past the reads that
// would have ended an idle session, raises one warning under
// doctor-l2tp-idle-counter-unread for the session, and ends nothing.
// PREVENTS: a failed counter read taken as no traffic, which ends every PPPoE
// session whose pppN counter the timer cannot read (RFC 2865 Section 5.28
// counts idle connection, and an unread counter shows none). Red when
// idleCounter.sample answers a failed read as a zero reading (with the
// Idle-Timeout of 1 read every half second, the timer ends the session at its
// third read, one second after arming, and never reads a fourth), or when it
// raises no warning, or one per read.
func TestPPPoEIdleTimeoutUnreadCounterKeepsSession(t *testing.T) {
	f := startEndFixture(t, 29, 93, &l2tp.AuthMetadata{})
	reads := make(chan struct{}, 16)
	f.armIdle(t, func(string) (uint64, error) {
		select {
		case reads <- struct{}{}:
		default:
		}
		return 0, errors.New("open /sys/class/net/ppp-end/statistics/rx_bytes: no such file or directory")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for read := 1; read <= 4; read++ {
		select {
		case <-reads:
		case <-ctx.Done():
			t.Fatalf("the idle timer stopped reading the counter after %d reads", read-1)
		}
	}
	if got := idleUnreadWarnings(f.id); got != 1 {
		t.Errorf("%s warnings for %s: got %d, want 1", idleCounterUnreadCode, f.id, got)
	}
	select {
	case event := <-f.owner.driver.EventsOut():
		t.Fatalf("an unreadable counter stopped PPP: %T", event)
	default:
	}
	st := f.server.sessions
	st.mu.Lock()
	session := st.sessions[f.sid]
	ending := session == nil || session.State == StateTeardown || session.endCause != l2tpevents.TerminateCauseUnspecified
	st.mu.Unlock()
	if ending {
		t.Error("an unreadable counter ended the session's admission")
	}
}

// disconnectAnswer is what the PPPoE DisconnectHandler answered, with the
// registry and the session table read at the moment it answered.
type disconnectAnswer struct {
	err        error
	registered bool
	admitted   bool
}

// disconnectEarlyWindow bounds how long the test holds PPP's Down while it
// checks that the handler has not answered. The admission is provably open for
// the whole window: the test is the subsystem's only PPP event consumer and has
// not delivered the Down, so a handler that waits cannot answer in it.
const disconnectEarlyWindow = 250 * time.Millisecond

// VALIDATES: AC-15 (transport half), I-4 -- the PPPoE DisconnectHandler ends
// the admission a RADIUS Disconnect-Request named: it records Admin Reset,
// stops PPP, and answers nil only once the admission is closed. While the test
// holds PPP's Down the handler has not answered; when it answers nil, the
// registry entry and the table row are already gone (read at the answer), and
// the subsystem published one session-down with cause Admin Reset and sent the
// PADT.
// PREVENTS: a Disconnect-ACK for a session that still runs, and a Stop naming
// NAS Request for an administrative end (R-15). Red when disconnectSubscriber
// returns before waitAdmission (it answers inside the window, before the Down
// is delivered), or when endAdmission omits recordEndCause (cause NAS Request).
func TestPPPoEDisconnectHandlerEndsSession(t *testing.T) {
	f := startEndFixture(t, 25, 88, &l2tp.AuthMetadata{})
	sess, _ := subscriber.DefaultRegistry.Get(f.id)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	answered := make(chan disconnectAnswer, 1)
	go func() {
		err := f.sub.disconnectSubscriber(ctx, &sess, l2tpevents.TerminateCauseAdminReset, "RADIUS Disconnect-Request")
		_, registered := subscriber.DefaultRegistry.Get(f.id)
		answered <- disconnectAnswer{err: err, registered: registered, admitted: f.server.sessions.Lookup(f.sid) != nil}
	}()
	stopped := f.stopped(t)
	window, closeWindow := context.WithTimeout(ctx, disconnectEarlyWindow)
	select {
	case early := <-answered:
		closeWindow()
		t.Fatalf("the disconnect handler answered (error %v) before PPP's Down was handled", early.err)
	case <-window.Done():
	}
	closeWindow()
	down := f.deliver(t, stopped)
	var answer disconnectAnswer
	select {
	case answer = <-answered:
	case <-ctx.Done():
		t.Fatal("the disconnect handler did not answer once the admission closed")
	}
	if answer.err != nil {
		t.Fatalf("disconnect handler: %v", answer.err)
	}
	if answer.registered {
		t.Error("the disconnect handler answered while the session was still registered")
	}
	if answer.admitted {
		t.Error("the disconnect handler answered while the session's admission was still in the table")
	}
	if down.Cause != l2tpevents.TerminateCauseAdminReset {
		t.Errorf("session-down cause %d, want Admin Reset (%d)", down.Cause, l2tpevents.TerminateCauseAdminReset)
	}
	if got := f.padts.Load(); got != 1 {
		t.Errorf("PADT frames sent: got %d, want 1", got)
	}
	if _, registered := subscriber.DefaultRegistry.Get(f.id); registered {
		t.Error("the disconnected session is still registered")
	}
	if f.server.sessions.Lookup(f.sid) != nil {
		t.Error("the disconnected session's admission is still in the table")
	}
}

// VALIDATES: AC-15 -- the PPPoE DisconnectHandler refuses a registry entry it
// does not admit (a subscriber ID the admission under that PPPoE session ID on
// the access interface does not hold) with errDisconnectSessionGone at once, so
// the CoA listener answers Disconnect-NAK 504, and stops nothing: the admission
// stays in the table, records no end cause and is not torn down.
// PREVENTS: a Disconnect-ACK for a session the transport never ended. Red when
// admittedSubscriber matches by session ID alone: the handler then stops the
// admitted session's PPP and waits for a close nobody delivers, so the bounded
// context ends it with a deadline error instead of the refusal.
func TestPPPoEDisconnectHandlerRefusesUnadmittedSession(t *testing.T) {
	f := startEndFixture(t, 26, 89, &l2tp.AuthMetadata{})
	sess, _ := subscriber.DefaultRegistry.Get(f.id)
	sess.ID = pppoeSessionID(26, 90)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := f.sub.disconnectSubscriber(ctx, &sess, l2tpevents.TerminateCauseAdminReset, "test")
	if err == nil {
		t.Fatal("a session ID the subsystem never admitted under that subscriber ID was ended")
	}
	if !errors.Is(err, errDisconnectSessionGone) {
		t.Fatalf("disconnect handler answered %v, want the refusal %v", err, errDisconnectSessionGone)
	}
	if f.server.sessions.Lookup(f.sid) == nil {
		t.Error("refusing an unadmitted session ended the admitted one")
	}
	st := f.server.sessions
	st.mu.Lock()
	session := st.sessions[f.sid]
	ending := session == nil || session.State == StateTeardown || session.endCause != l2tpevents.TerminateCauseUnspecified
	st.mu.Unlock()
	if ending {
		t.Error("refusing an unadmitted session started ending the admitted one")
	}
}
