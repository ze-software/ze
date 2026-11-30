// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- session/idle timeout tests

package l2tp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/report"
)

func TestCancelSessionTimeoutsNilSafe(t *testing.T) {
	sess := &L2TPSession{}
	cancelSessionTimeouts(sess)
}

func TestCancelSessionTimeoutsCancelsContext(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	sess := &L2TPSession{
		sessionTimeoutCancel: cancel1,
		idleTimeoutCancel:    cancel2,
	}
	cancelSessionTimeouts(sess)
	require.Error(t, ctx1.Err(), "session timeout context should be canceled")
	require.Error(t, ctx2.Err(), "idle timeout context should be canceled")
	require.Nil(t, sess.sessionTimeoutCancel, "cancel func should be cleared")
	require.Nil(t, sess.idleTimeoutCancel, "cancel func should be cleared")
}

func TestStartSessionTimeoutsNoMetadata(t *testing.T) {
	r := newTestReactor(t)
	tunnel := &L2TPTunnel{localTID: 1, sessions: make(map[uint16]*L2TPSession)}
	sess := &L2TPSession{localSID: 1, timeoutLifetime: &sessionTimeoutLifetime{}}
	tunnel.sessions[1] = sess
	r.tunnelsByLocalID[1] = tunnel
	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)
}

// TestStartSessionTimeoutsPreservesDeadline proves AC-8 at the timer: a
// second start for the same network lifetime, as a renegotiation or a repeated
// session-up asks for, keeps the Session-Timeout and Idle-Timeout goroutines
// the first start armed, so the deadline still counts from the first
// activation and the session holds one timer of each kind.
// VALIDATES: startSessionTimeouts arms each timer once per lifetime.
// PREVENTS: D-7, a renegotiation restarting the full Session-Timeout and
// serving the subscriber past the RFC 2865 Section 5.27 limit.
// MUTATION: canceling and re-arming on every start (the old code) cancels
// the first contexts and installs new ones.
func TestStartSessionTimeoutsPreservesDeadline(t *testing.T) {
	r := newTestReactor(t)
	tunnel := &L2TPTunnel{localTID: 1, sessions: make(map[uint16]*L2TPSession)}
	sess := newFixtureL2TPSession(t, &L2TPSession{localSID: 1, timeoutLifetime: &sessionTimeoutLifetime{}})
	tunnel.sessions[1] = sess
	r.tunnelsByLocalID[1] = tunnel
	StoreSessionMetadata(sess.SubscriberID(), &AuthMetadata{SessionTimeout: 3600, IdleTimeout: 3600})
	t.Cleanup(func() {
		r.tunnelsMu.Lock()
		cancelSessionTimeouts(sess)
		r.tunnelsMu.Unlock()
		ClearSessionMetadata(sess.SubscriberID())
	})

	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)
	r.tunnelsMu.Lock()
	sessionTimer, idleTimer := sess.sessionTimeoutContext, sess.idleTimeoutContext
	r.tunnelsMu.Unlock()
	require.NotNil(t, sessionTimer, "the first start arms the Session-Timeout timer")
	require.NotNil(t, idleTimer, "the first start arms the Idle-Timeout timer")

	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)

	r.tunnelsMu.Lock()
	require.Equal(t, sessionTimer, sess.sessionTimeoutContext, "a repeated start must keep the armed Session-Timeout timer")
	require.Equal(t, idleTimer, sess.idleTimeoutContext, "a repeated start must keep the armed Idle-Timeout timer")
	r.tunnelsMu.Unlock()
	require.NoError(t, sessionTimer.Err(), "the first Session-Timeout timer must still run toward its first deadline")
	require.NoError(t, idleTimer.Err(), "the first Idle-Timeout timer must still run")
}

func TestRunSessionTimeoutCanceled(t *testing.T) {
	r := newTestReactor(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.runSessionTimeout(&L2TPTunnel{localTID: 1}, &L2TPSession{localSID: 1}, time.Hour, ctx)
}

func TestRunIdleTimeoutCanceled(t *testing.T) {
	r := newTestReactor(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.runIdleTimeout(&L2TPTunnel{localTID: 1}, &L2TPSession{localSID: 1}, time.Hour, "ppp0", steadyRXBytes, ctx)
}

// steadyRXBytes is a receive counter that reads and never moves: every read
// of the idle timer finds the session idle.
func steadyRXBytes(string) (uint64, error) { return 0, nil }

// errIdleCounterTest is the read error the scripted reader answers.
var errIdleCounterTest = errors.New("open /sys/class/net/ppp9/statistics/rx_bytes: no such file or directory")

// errScriptedReaderStopped answers a read made after the test stopped the reader.
var errScriptedReaderStopped = errors.New("scripted receive counter stopped")

// rxReading is one answer of the scripted receive counter.
type rxReading struct {
	rx  uint64
	err error
}

// scriptedRXReader answers each read runIdleTimeout makes with the reading the
// test sends, in lock step: when the test receives a read, the timer has
// finished acting on the previous answer, so the test can assert on it while
// the timer waits. Safe for concurrent use.
type scriptedRXReader struct {
	calls    chan chan rxReading
	stop     chan struct{}
	stopOnce sync.Once
}

func newScriptedRXReader(t *testing.T) *scriptedRXReader {
	t.Helper()
	s := &scriptedRXReader{calls: make(chan chan rxReading), stop: make(chan struct{})}
	t.Cleanup(s.halt)
	return s
}

// read is the counter reader handed to runIdleTimeout.
func (s *scriptedRXReader) read(string) (uint64, error) {
	reply := make(chan rxReading, 1)
	select {
	case s.calls <- reply:
	case <-s.stop:
		return 0, errScriptedReaderStopped
	}
	select {
	case reading := <-reply:
		return reading.rx, reading.err
	case <-s.stop:
		return 0, errScriptedReaderStopped
	}
}

// next waits for the timer's next read and answers where to reply to it.
func (s *scriptedRXReader) next(t *testing.T) chan<- rxReading {
	t.Helper()
	select {
	case reply := <-s.calls:
		return reply
	case <-time.After(5 * time.Second):
		t.Fatal("the idle timer stopped reading its receive counter")
		return nil
	}
}

// answer replies to the timer's next read.
func (s *scriptedRXReader) answer(t *testing.T, reading rxReading) {
	t.Helper()
	s.next(t) <- reading
}

// halt makes every later read fail at once, so a timer that outlives the
// test cannot block on it.
func (s *scriptedRXReader) halt() { s.stopOnce.Do(func() { close(s.stop) }) }

// idleTimerFixture is one established session on tunnel 11 whose idle timer
// runs over a scripted receive counter, with its log lines and session-downs
// captured.
type idleTimerFixture struct {
	reactor *l2tpReactor
	bus     *causeBus
	tunnel  *L2TPTunnel
	session *L2TPSession
	logs    *lockedBuffer
	reader  *scriptedRXReader
	cancel  context.CancelFunc
	done    chan struct{}
}

const idleTimerFixtureInterface = "ppp9"

// startIdleTimer runs runIdleTimeout for a fresh session with a one
// millisecond Idle-Timeout, so each tick is one read, and the report bus reset.
func startIdleTimer(t *testing.T) *idleTimerFixture {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	bus := newCauseBus()
	r := newReactorForPeerTeardown(t, bus)
	logs := &lockedBuffer{}
	r.logger = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	sess := &L2TPSession{localSID: 7, state: L2TPSessionEstablished, username: "idle"}
	insertEstablishedTunnel(t, r, 11, 22, netip.MustParseAddrPort("10.0.0.9:1701"), sess)
	tunnel := r.tunnelsByLocalID[11]
	_, idleContext := armSessionTimers(t, r, sess)
	r.tunnelsMu.Lock()
	cancel := sess.idleTimeoutCancel
	r.tunnelsMu.Unlock()
	f := &idleTimerFixture{reactor: r, bus: bus, tunnel: tunnel, session: sess, logs: logs,
		reader: newScriptedRXReader(t), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		r.runIdleTimeout(tunnel, sess, time.Millisecond, idleTimerFixtureInterface, f.reader.read, idleContext)
	}()
	t.Cleanup(func() {
		f.cancel()
		f.reader.halt()
		<-f.done
	})
	return f
}

// end ends the session's timers through cancelSessionTimeouts under
// tunnelsMu, as every session teardown does, then answers the read the timer
// holds with reading and waits for the timer goroutine to return.
func (f *idleTimerFixture) end(t *testing.T, held chan<- rxReading, reading rxReading) {
	t.Helper()
	f.reactor.tunnelsMu.Lock()
	cancelSessionTimeouts(f.session)
	f.reactor.tunnelsMu.Unlock()
	held <- reading
	f.reader.halt()
	f.wait(t)
}

// wait waits for the timer goroutine to return.
func (f *idleTimerFixture) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle timer did not return")
	}
}

// lines answers the captured log lines carrying msg, or with msg empty those
// carrying the idle counter's doctor code.
func (f *idleTimerFixture) lines(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var found []map[string]any
	for raw := range strings.SplitSeq(strings.TrimSpace(f.logs.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &line), "decode log line %s", raw)
		if msg == "" {
			if line["code"] == codeL2TPIdleCounterUnread {
				found = append(found, line)
			}
			continue
		}
		if line["msg"] == msg {
			found = append(found, line)
		}
	}
	return found
}

// raised answers the idle counter warnings the report bus holds.
func raisedIdleCounterWarnings() []report.Issue {
	var found []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeL2TPIdleCounterUnread {
			found = append(found, warnings[i])
		}
	}
	return found
}

// TestIdleTimeoutReadFailureIsNotIdle proves AC-21 at the timer: a receive
// counter that cannot be read is no evidence of idleness, so the session stays
// up, and the failure is reported under its doctor code with the session, the
// interface, the read error and the command to inspect it.
// VALIDATES: a failed read keeps the session, logs one warning naming
// doctor-l2tp-idle-counter-unread and raises it on the report bus with the
// session as subject.
// PREVENTS: D-12, ReadIfaceRXBytes answering 0 on a failed read and
// runIdleTimeout reading that 0 as "no traffic", which disconnected healthy
// subscribers as Idle-Timeout.
// MUTATION: reading a failed read as a zero counter (the old ReadIfaceRXBytes
// contract) tears the session down at the first failed read; dropping the
// warning or the raise leaves no line or no warning.
func TestIdleTimeoutReadFailureIsNotIdle(t *testing.T) {
	f := startIdleTimer(t)
	f.reader.answer(t, rxReading{rx: 100})
	for range 4 {
		f.reader.answer(t, rxReading{err: errIdleCounterTest})
	}
	held := f.reader.next(t)

	require.Empty(t, f.bus.downEvents(), "a counter that cannot be read must not end the session as idle")
	f.reactor.tunnelsMu.Lock()
	require.Same(t, f.session, f.tunnel.lookupSession(7), "the session stays installed")
	f.reactor.tunnelsMu.Unlock()

	warnings := raisedIdleCounterWarnings()
	require.Len(t, warnings, 1, "the failure is raised on the report bus")
	warning := warnings[0]
	require.Equal(t, SubsystemName, warning.Source)
	require.Equal(t, f.session.SubscriberID(), warning.Subject, "the warning names the session")
	require.Equal(t, idleCounterUnreadFix, warning.Fix)
	require.Contains(t, warning.Message, idleTimerFixtureInterface, "the warning names the interface")
	require.Contains(t, warning.Message, errIdleCounterTest.Error(), "the warning carries the read error")

	lines := f.lines(t, "")
	require.Len(t, lines, 1, "one warning line for the run of failures")
	line := lines[0]
	require.Equal(t, "WARN", line["level"])
	require.InDelta(t, 11, line[reportFieldTunnelID], 0)
	require.InDelta(t, 7, line[reportFieldSessionID], 0)
	require.Equal(t, f.session.SubscriberID(), line[reportFieldSubscriberID])
	require.Equal(t, idleTimerFixtureInterface, line["interface"])
	require.Equal(t, errIdleCounterTest.Error(), line["error"])
	require.Equal(t, idleCounterUnreadFix, line["fix"])

	f.end(t, held, rxReading{err: errIdleCounterTest})
	require.Empty(t, f.bus.downEvents(), "ending the timer publishes no session-down of its own")
}

// TestIdleTimeoutReadFailureLogsOncePerRun proves AC-21's bound: a counter
// that stays unreadable writes one warning line and raises one warning, the
// first good read after the run writes one recovery line and clears it, a
// second run is a new problem reported once more, and the session's end
// clears a warning still raised.
// VALIDATES: one warning line and one raise per run of failed reads, one Info
// recovery line and a clear at the next good read, a clear at the session's end.
// PREVENTS: a counter unreadable for an hour writing 3600 warning lines, or a
// warning that outlives the run or the session that raised it.
// MUTATION: logging or raising on every failed read writes five lines;
// dropping the clear at the good read or at the timer's end leaves the
// warning raised.
func TestIdleTimeoutReadFailureLogsOncePerRun(t *testing.T) {
	f := startIdleTimer(t)
	f.reader.answer(t, rxReading{rx: 100})
	for range 5 {
		f.reader.answer(t, rxReading{err: errIdleCounterTest})
	}
	held := f.reader.next(t)
	require.Len(t, f.lines(t, ""), 1, "five failed reads in one run write one warning line")
	require.Len(t, raisedIdleCounterWarnings(), 1, "five failed reads in one run raise one warning")

	held <- rxReading{rx: 150}
	f.reader.answer(t, rxReading{rx: 200})
	held = f.reader.next(t)
	require.Len(t, f.lines(t, idleCounterRecoveredMessage), 1, "the first good read after the run logs one recovery line")
	require.Empty(t, raisedIdleCounterWarnings(), "the first good read clears the warning")
	require.Len(t, f.lines(t, ""), 1, "good reads write no warning line")

	held <- rxReading{err: errIdleCounterTest}
	for range 2 {
		f.reader.answer(t, rxReading{err: errIdleCounterTest})
	}
	held = f.reader.next(t)
	require.Len(t, f.lines(t, ""), 2, "a second run of failures is a new problem, logged once")
	require.Len(t, raisedIdleCounterWarnings(), 1, "a second run raises the warning once more")
	require.Empty(t, f.bus.downEvents(), "no failed read ends the session")

	f.end(t, held, rxReading{err: errIdleCounterTest})
	require.Empty(t, raisedIdleCounterWarnings(), "the session's end clears a warning still raised")
	require.Len(t, f.lines(t, ""), 2, "the session's end writes no warning line")
	require.Len(t, f.lines(t, idleCounterRecoveredMessage), 1, "the session's end is no recovery")
}

// TestIdleTimeoutAfterReadFailureComparesLastGoodReading proves the survivor
// AC-20 names for AC-21: a failed read ends nothing and leaves the last good
// reading in place, so the next good read compares against it, and only a good
// read ends the session as idle. A timer whose first read failed takes its
// first good read as the reading to compare with.
// VALIDATES: after failed reads, a good read equal to the last good one ends
// the session with cause Idle-Timeout and clears the warning.
// PREVENTS: a failed read resetting the last reading, which would let a
// counter that fails every other read keep an idle session up forever.
// MUTATION: storing the failed read's zero as the last reading makes the next
// good read look like traffic, and the session is never ended.
func TestIdleTimeoutAfterReadFailureComparesLastGoodReading(t *testing.T) {
	f := startIdleTimer(t)
	f.reader.answer(t, rxReading{err: errIdleCounterTest})
	f.reader.answer(t, rxReading{rx: 100})
	held := f.reader.next(t)
	require.Empty(t, f.bus.downEvents(), "the first good read is the reading to compare with, not a comparison")
	require.Empty(t, raisedIdleCounterWarnings(), "the first good read clears the warning the first read raised")

	held <- rxReading{err: errIdleCounterTest}
	f.reader.answer(t, rxReading{err: errIdleCounterTest})
	f.reader.answer(t, rxReading{rx: 100})
	f.wait(t)

	downs := f.bus.downEvents()
	require.Len(t, downs, 1, "a good read equal to the last good one ends the idle session")
	require.Equal(t, l2tpevents.TerminateCauseIdleTimeout, downs[0].Cause)
	require.Equal(t, f.session.Birth(), downs[0].Birth)
	require.Empty(t, raisedIdleCounterWarnings(), "the good read cleared the warning before the session ended")
}

func newTestReactor(t *testing.T) *l2tpReactor {
	t.Helper()
	addr := netip.MustParseAddrPort("127.0.0.1:0")
	listener := newUDPListener(addr, nil)
	t.Cleanup(func() { _ = listener.Stop() })
	return newL2TPReactor(listener, nil, reactorParams{})
}
