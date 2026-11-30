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
// millisecond Idle-Timeout, and the report bus reset. The timer reads every
// half millisecond on the system clock, whose read instants are whole
// intervals apart, so from the second read after a good one the limit has
// passed: the readings the test answers decide whether a read ends the
// session.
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

// idleScriptArmedAt is the instant a scripted idle timer is armed at.
var idleScriptArmedAt = time.Unix(1_800_000_000, 0)

// idleScriptWait bounds every hand-off between the test and a scripted idle
// timer: a timer that stops reading or stops taking read instants fails the
// test instead of hanging it.
const idleScriptWait = 5 * time.Second

// scriptedIdleClock is an idleClock the test drives: armed at
// idleScriptArmedAt, it hands the interval the timer asked for to asked, and
// delivers each read instant the test sends on instants. Safe for concurrent
// use.
type scriptedIdleClock struct {
	asked    chan time.Duration
	instants chan time.Time
}

func (c *scriptedIdleClock) now() time.Time { return idleScriptArmedAt }

func (c *scriptedIdleClock) ticks(interval time.Duration) (<-chan time.Time, func()) {
	c.asked <- interval
	return c.instants, func() {}
}

// idleScriptOutcome is what a scripted idle timer did: the read interval it
// asked its clock for, the read that ended the session (0 when none did), and
// the cause it ended it with.
type idleScriptOutcome struct {
	interval time.Duration
	endedAt  int
	cause    l2tpevents.TerminateCause
}

// runIdleScript runs watchIdleTimeout for an Idle-Timeout of idleTimeout over
// a scripted clock and receive counter, in lock step: the counter reads rx(0)
// when the timer is armed and rx(i) at read i, made at the armed instant plus
// i of the intervals the timer asked for, for reads reads. The timer has acted
// on one read before the test can deliver the next instant, so the read that
// ended the session is exact and no wall-clock time is involved.
func runIdleScript(t *testing.T, idleTimeout time.Duration, reads int, rx func(read int) uint64) idleScriptOutcome {
	t.Helper()
	clock := &scriptedIdleClock{asked: make(chan time.Duration, 1), instants: make(chan time.Time)}
	readings := make(chan uint64)
	stop := make(chan struct{})
	read := func(string) (uint64, error) {
		select {
		case reading := <-readings:
			return reading, nil
		case <-stop:
			return 0, errScriptedReaderStopped
		}
	}
	timer, cancel := context.WithCancel(context.Background())
	counter := &idleCounter{lock: &sync.Mutex{}, timer: timer, logger: slog.New(slog.DiscardHandler),
		subject: "idle-script", iface: idleTimerFixtureInterface, read: read}
	ended := make(chan l2tpevents.TerminateCause, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchIdleTimeout(counter, idleTimeout, clock, func(_ context.Context, cause l2tpevents.TerminateCause) bool {
			ended <- cause
			return true
		})
	}()
	t.Cleanup(func() {
		cancel()
		close(stop)
		<-done
	})

	answer := func(read int) {
		select {
		case readings <- rx(read):
		case <-time.After(idleScriptWait):
			t.Fatalf("the idle timer did not make read %d", read)
		}
	}
	answer(0)
	var outcome idleScriptOutcome
	select {
	case outcome.interval = <-clock.asked:
	case <-time.After(idleScriptWait):
		t.Fatal("the idle timer asked its clock for no read interval")
	}
	// One instant past the last read tells whether that read ended the session.
	for next := 1; next <= reads+1; next++ {
		select {
		case clock.instants <- idleScriptArmedAt.Add(time.Duration(next) * outcome.interval):
		case <-done:
			outcome.endedAt = next - 1
			outcome.cause = <-ended
			return outcome
		case <-time.After(idleScriptWait):
			t.Fatalf("the idle timer took no read instant after read %d", next-1)
		}
		if next <= reads {
			answer(next)
		}
	}
	return outcome
}

// countingMoves is a receive counter that moves at each read listed in moves
// and holds still at every other read.
func countingMoves(moves []int) func(read int) uint64 {
	return func(read int) uint64 {
		var rx uint64
		for _, moved := range moves {
			if moved <= read {
				rx++
			}
		}
		return rx
	}
}

func newTestReactor(t *testing.T) *l2tpReactor {
	t.Helper()
	addr := netip.MustParseAddrPort("127.0.0.1:0")
	listener := newUDPListener(addr, nil)
	t.Cleanup(func() { _ = listener.Stop() })
	return newL2TPReactor(listener, nil, reactorParams{})
}
