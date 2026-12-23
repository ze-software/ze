// Design: docs/architecture/aaa-tacacs.md -- a server that does not answer is marked down and checked
// Related: server_monitor.go -- ServerMonitor, OrderServers
// Related: server_states.go -- ServerStates and the events

package aaa

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	monitorWait = 5 * time.Second
	firstServer = "192.0.2.1:49"
	otherServer = "192.0.2.2:49"
)

var errNoAnswer = errors.New("no answer")

func sameAddress(address string) string { return address }

// monitorFixture is a monitor of two servers on a fake clock. Each check hands
// its address to asked and waits for the test to put its result in answers.
//
// log holds the lines at Info and above. Only a test whose own goroutine makes
// every change may read it, because a check that succeeds logs from its worker.
type monitorFixture struct {
	*ServerMonitor
	clock   *sim.FakeClock
	asked   chan string
	answers chan error
	log     *bytes.Buffer
}

func newMonitorFixture(t *testing.T, protocol string) *monitorFixture {
	t.Helper()
	f := &monitorFixture{
		clock:   sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
		asked:   make(chan string),
		answers: make(chan error),
		log:     &bytes.Buffer{},
	}
	f.ServerMonitor = NewServerMonitor(ServerMonitorConfig{
		Protocol: protocol,
		Purpose:  PurposeLogin,
		Servers:  []string{firstServer, otherServer},
		Clock:    f.clock,
		Logger:   slog.New(slog.NewTextHandler(f.log, nil)),
		AllDown:  "logins use the next method",
		Check: func(ctx context.Context, address string) error {
			select {
			case f.asked <- address:
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case err := <-f.answers:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	t.Cleanup(f.Close)
	return f
}

// silent records a request that starts now and gets no answer.
func (f *monitorFixture) silent(address string) {
	f.NoteUnanswered(address, f.Now(), CauseNoAnswer)
}

// awaitCheckStart waits for a check of firstServer. It moves no clock.
func (f *monitorFixture) awaitCheckStart(t *testing.T) {
	t.Helper()
	select {
	case address := <-f.asked:
		require.Equal(t, firstServer, address)
	case <-time.After(monitorWait):
		require.FailNow(t, "the check did not run")
	}
}

// awaitInterval moves the clock to the next check.
func (f *monitorFixture) awaitInterval(t *testing.T) {
	t.Helper()
	require.True(t, f.clock.AwaitTimers(1, monitorWait), "a server that is down has a check waiting")
	f.clock.Add(ServerCheckInterval)
}

func (f *monitorFixture) order(choice ServerChoice) (order, skipped []string) {
	return OrderServers(f.ServerMonitor, []string{firstServer, otherServer}, sameAddress, choice)
}

// VALIDATES: a server that did not answer is left out for UpServers, comes last
// for AnyServer, and is in its place again after an answer.
// PREVENTS: a login that waits for a server Ze knows is down, and a caller with
// no other method that asks nobody.
func TestServerMonitorOrdersServers(t *testing.T) {
	f := newMonitorFixture(t, "order-test")
	order, skipped := f.order(UpServers)
	assert.Equal(t, []string{firstServer, otherServer}, order)
	assert.Empty(t, skipped)

	f.silent(firstServer)
	order, skipped = f.order(UpServers)
	assert.Equal(t, []string{otherServer}, order)
	assert.Equal(t, []string{firstServer}, skipped)
	order, skipped = f.order(AnyServer)
	assert.Equal(t, []string{otherServer, firstServer}, order)
	assert.Empty(t, skipped)

	f.silent(otherServer)
	order, _ = f.order(UpServers)
	assert.Empty(t, order)
	order, _ = f.order(AnyServer)
	assert.Equal(t, []string{firstServer, otherServer}, order)

	f.NoteAnswered(firstServer)
	order, _ = f.order(UpServers)
	assert.Equal(t, []string{firstServer}, order)
}

// VALIDATES: the second round of a login asks only the servers the first round
// did not ask, and what the first round spent leaves its budget.
// PREVENTS: a login that waits twice for one silent server, and one that takes
// two whole budgets.
func TestLoginRoundsShareServersAndBudget(t *testing.T) {
	f := newMonitorFixture(t, "rounds-test")
	f.silent(otherServer)
	first, second := LoginRounds()

	order, skipped := f.order(first)
	require.Equal(t, []string{firstServer}, order)
	require.Equal(t, []string{otherServer}, skipped)
	first.NoteAsked(firstServer, errNoAnswer)
	first.NoteSpent(3 * time.Second)
	f.silent(firstServer)

	order, skipped = f.order(second)
	assert.Equal(t, []string{otherServer}, order)
	assert.Empty(t, skipped)
	assert.Equal(t, 2*time.Second, second.Remaining(5*time.Second))
	assert.Equal(t, 5*time.Second, AnyServer.Remaining(5*time.Second), "a request outside a login shares nothing")
}

// VALIDATES: a request that got no answer changes nothing when the server
// answered another one after that request started. One that starts after the
// answer marks the server down.
// PREVENTS: an old request taking a server that answers out of use.
func TestServerMonitorIgnoresSilenceOlderThanAnswer(t *testing.T) {
	const protocol = "stale-test"
	f := newMonitorFixture(t, protocol)
	started := f.Now()
	f.clock.Add(time.Second)
	f.NoteAnswered(firstServer)
	f.clock.Add(time.Second)

	f.NoteUnanswered(firstServer, started, CauseNoAnswer)
	assert.False(t, f.isDown(firstServer))
	silences, known := f.SilenceCount(firstServer)
	assert.True(t, known)
	assert.Zero(t, silences)
	assert.Empty(t, serverWarnings(protocol))

	f.silent(firstServer)
	assert.True(t, f.isDown(firstServer))
}

// VALIDATES: the first check runs when the server goes down, with no step of the
// clock, and its answer returns the server to use.
// PREVENTS: one login a healthy server leaves unanswered, such as a name of a
// realm its proxy cannot reach, taking that server from everybody for 30 seconds.
func TestServerMonitorChecksAtOnce(t *testing.T) {
	f := newMonitorFixture(t, "at-once-test")
	f.silent(firstServer)
	f.awaitCheckStart(t)
	f.answers <- nil
	require.Eventually(t, func() bool { return !f.isDown(firstServer) }, monitorWait, time.Millisecond)
	_, armed := f.clock.NextTimer()
	assert.False(t, armed, "a server that is up is not checked")
}

// VALIDATES: a check with no answer leaves the server down and shows its cause,
// the next one is made after the interval, and one answer returns it to use.
// PREVENTS: a server that stays out of use after it is back, and a cause that
// stays the one of the first login.
func TestServerMonitorCheckReturnsServer(t *testing.T) {
	const protocol = "check-test"
	f := newMonitorFixture(t, protocol)
	f.silent(firstServer)
	f.awaitCheckStart(t)
	f.answers <- errNoAnswer
	require.True(t, f.clock.AwaitTimers(1, monitorWait))
	const cause = "the check of it failed (no answer)"
	assert.Equal(t, cause, statesOf(protocol)[0].Cause)
	warnings := serverWarnings(protocol)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Message, cause)

	f.awaitInterval(t)
	f.awaitCheckStart(t)
	f.answers <- nil
	require.Eventually(t, func() bool { return !f.isDown(firstServer) }, monitorWait, time.Millisecond)
	_, armed := f.clock.NextTimer()
	assert.False(t, armed, "a server that is up is not checked")
}

// VALIDATES: a panic inside a check is contained, leaves the server down and
// does not end the checks.
// PREVENTS: one defect that takes the daemon down or ends the recovery.
func TestServerMonitorCheckPanicIsContained(t *testing.T) {
	clock := sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	calls := 0
	m := NewServerMonitor(ServerMonitorConfig{
		Protocol: "panic-test", Servers: []string{firstServer}, Clock: clock,
		Check: func(context.Context, string) error {
			calls++
			if calls == 1 {
				panic("check defect")
			}
			return nil
		},
	})
	defer m.Close()
	m.NoteUnanswered(firstServer, m.Now(), CauseNoAnswer)
	require.True(t, clock.AwaitTimers(1, monitorWait), "the check that panicked arms the next one")
	require.True(t, m.isDown(firstServer))
	clock.Add(ServerCheckInterval)
	require.Eventually(t, func() bool { return !m.isDown(firstServer) }, monitorWait, time.Millisecond)
}

// VALIDATES: Close ends a check that is running, joins the workers, takes the
// servers off the list and clears the warning. A late result changes nothing.
// PREVENTS: a check that outlives a reload, and a warning nobody can clear.
func TestServerMonitorCloseStopsChecks(t *testing.T) {
	const protocol = "close-test"
	f := newMonitorFixture(t, protocol)
	f.silent(firstServer)
	f.awaitCheckStart(t)
	require.Len(t, serverWarnings(protocol), 1)

	closed := make(chan struct{})
	go func() {
		f.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(monitorWait):
		require.FailNow(t, "Close waits for a check that never ends")
	}
	f.silent(otherServer)
	assert.Empty(t, serverWarnings(protocol))
	assert.Empty(t, statesOf(protocol))
	f.Close()
}

// VALIDATES: going down raises one warning that names the server, the cause and
// what happens to requests. A second silence raises no other, another cause
// rewords it, and an answer clears it. The rows carry the state, the cause and
// the next check.
// PREVENTS: an outage the operator can see only in slow logins.
func TestServerMonitorReportsChanges(t *testing.T) {
	const protocol = "event-test"
	f := newMonitorFixture(t, protocol)
	down := f.clock.Now()
	f.silent(firstServer)
	f.silent(firstServer)
	warnings := serverWarnings(protocol)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Subject, firstServer)
	assert.Contains(t, warnings[0].Message, CauseNoAnswer)
	assert.Contains(t, warnings[0].Message, "requests go to the servers that are up")

	f.NoteUnanswered(firstServer, f.Now(), CauseRefused)
	warnings = serverWarnings(protocol)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Message, CauseRefused)

	f.silent(otherServer)
	warnings = serverWarnings(protocol)
	require.Len(t, warnings, 2)
	messages := warnings[0].Message + warnings[1].Message
	assert.Contains(t, messages, "logins use the next method")

	f.NoteAnswered(otherServer)
	assert.Len(t, serverWarnings(protocol), 1)
	assert.Equal(t, []ServerState{
		{Protocol: protocol, Purpose: PurposeLogin, Address: firstServer, Down: true, Cause: CauseRefused, Since: down, NextCheck: down.Add(ServerCheckInterval)},
		{Protocol: protocol, Purpose: PurposeLogin, Address: otherServer, Since: down},
	}, statesOf(protocol))
}

// VALIDATES: a server that goes down is logged as a warning with its code and
// cause, and one that is back as an Info line with no code.
// PREVENTS: a warning that reports nothing wrong, and a recovery nobody sees.
func TestServerMonitorLogsBothChanges(t *testing.T) {
	f := newMonitorFixture(t, "log-test")
	f.silent(firstServer)
	line := f.log.String()
	assert.Contains(t, line, "level=WARN")
	assert.Contains(t, line, "code="+CodeAAAServerDown)
	assert.Contains(t, line, CauseNoAnswer)

	f.log.Reset()
	f.NoteAnswered(firstServer)
	line = f.log.String()
	assert.Contains(t, line, "level=INFO")
	assert.Contains(t, line, "AAA server is up")
	assert.Contains(t, line, "server="+firstServer)
	assert.NotContains(t, line, "code=")
}

// VALIDATES: while two clients of one protocol live, the newest one is listed,
// and closing the old one keeps a warning the new one also holds.
// PREVENTS: a reload that lists every server twice or hides an outage.
func TestServerMonitorReloadKeepsNewestState(t *testing.T) {
	const protocol = "reload-test"
	old := newMonitorFixture(t, protocol)
	old.silent(firstServer)
	replacement := newMonitorFixture(t, protocol)
	require.Len(t, statesOf(protocol), 2)
	assert.False(t, statesOf(protocol)[0].Down)

	replacement.silent(firstServer)
	old.Close()
	assert.Len(t, serverWarnings(protocol), 1)
	replacement.Close()
	assert.Empty(t, serverWarnings(protocol))
}

func statesOf(protocol string) []ServerState {
	var states []ServerState
	for _, state := range ServerStates() {
		if state.Protocol == protocol {
			states = append(states, state)
		}
	}
	return states
}

func serverWarnings(protocol string) []report.Issue {
	var found []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source != protocol {
			continue
		}
		if warnings[i].Code == CodeAAAServerDown {
			found = append(found, warnings[i])
		}
	}
	return found
}
