// Tests for the monitored mode of the window, with a scripted heartbeat.
//
// VALIDATES: spec-commit-monitored AC-1 to AC-4, AC-11 to AC-18, AC-22, AC-26 to
// AC-29 and AC-31 at the worker.
// PREVENTS: a change kept with no proof of connectivity, a change reverted while
// its operator is reachable, and a worker that waits for a heartbeat.
// METHOD: testing/synctest, so every interval is exact and no test waits. A
// heartbeat that arrives on time is answered after 10 ms.
package confirm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

const onTime = 10 * time.Millisecond

var (
	errInjectedClear = errors.New("injected clear failure")
	errNoSuccess     = errors.New("the client answered a failure")
	errApplyRefused  = errors.New("apply refused")
)

// reply is how the client treats one heartbeat. A silent one gets no answer.
type reply struct {
	after  time.Duration
	silent bool
	err    error
	answer HeartbeatAnswer
}

// scriptedHeartbeat answers by script, which is given when the heartbeat was sent,
// counted from the start of the test, and its apply number.
type scriptedHeartbeat struct {
	mu      sync.Mutex
	start   time.Time
	script  func(at time.Duration, apply uint64) reply
	applies []uint64
}

func (h *scriptedHeartbeat) Exchange(ctx context.Context, apply uint64) (HeartbeatAnswer, error) {
	h.mu.Lock()
	h.applies = append(h.applies, apply)
	r := h.script(time.Since(h.start), apply)
	h.mu.Unlock()
	if r.silent {
		<-ctx.Done()
		return HeartbeatAnswer{}, ctx.Err()
	}
	select {
	case <-time.After(r.after):
		return r.answer, r.err
	case <-ctx.Done():
		return HeartbeatAnswer{}, ctx.Err()
	}
}

func (h *scriptedHeartbeat) sent() []uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.applies)
}

// reachable is a client that answers on time and whose new login worked.
func reachable(_ time.Duration, apply uint64) reply {
	return reply{after: onTime, answer: HeartbeatAnswer{Apply: apply, LoggedIn: true}}
}

// noLogin is a client that answers on time and whose new login did not work.
func noLogin(apply uint64) reply {
	return reply{after: onTime, answer: HeartbeatAnswer{Apply: apply}}
}

// monitoredDaemon is a faultyDaemon whose Clear can be made to fail too.
type monitoredDaemon struct {
	*faultyDaemon
	clearMu    sync.Mutex
	clearFails int
}

func (d *monitoredDaemon) Clear() error {
	d.clearMu.Lock()
	defer d.clearMu.Unlock()
	if d.clearFails > 0 {
		d.clearFails--
		return errInjectedClear
	}
	return d.faultyDaemon.Clear()
}

func (d *monitoredDaemon) failClears(count int) {
	d.clearMu.Lock()
	defer d.clearMu.Unlock()
	d.clearFails = count
}

// monitoredFixture is a window over a daemon that runs v1.
type monitoredFixture struct {
	t         *testing.T
	daemon    *monitoredDaemon
	window    *Window
	heartbeat *scriptedHeartbeat
	limit     uint8
}

// monitoredTest runs test in a bubble of fake time, which starts with the fixture.
func monitoredTest(t *testing.T, script func(time.Duration, uint64) reply, test func(*testing.T, *monitoredFixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		d := &monitoredDaemon{faultyDaemon: &faultyDaemon{fakeDaemon: newFakeDaemon("v1")}}
		w := NewWindow(d.Revert, d)
		t.Cleanup(w.Stop)
		test(t, &monitoredFixture{
			t:         t,
			daemon:    d,
			window:    w,
			heartbeat: &scriptedHeartbeat{start: time.Now(), script: script},
			limit:     3,
		})
	})
}

func (f *monitoredFixture) monitor() Monitor {
	return Monitor{Heartbeat: f.heartbeat, Interval: time.Second, LossLimit: f.limit}
}

// commit starts a monitored commit of "v2" by alice.
func (f *monitoredFixture) commit(period time.Duration) {
	f.t.Helper()
	const next = "v2"
	require.NoError(f.t, f.window.Monitored("alice", period, false, f.monitor(), f.daemon.commit(next)))
	assert.Equal(f.t, next, f.daemon.config(), "the change applies at once")
}

// at waits until the given time of the test, and until nothing runs any more.
func (f *monitoredFixture) at(elapsed time.Duration) {
	f.t.Helper()
	// sleep(timeout-under-test): the clock of the synctest bubble moves to this time at once.
	time.Sleep(time.Until(f.heartbeat.start.Add(elapsed)))
	synctest.Wait()
}

// open requires an open window at the given time, and answers its status.
func (f *monitoredFixture) open(elapsed time.Duration) Status {
	f.t.Helper()
	f.at(elapsed)
	status, open := f.window.Status()
	require.True(f.t, open, "the window must be open after %v", elapsed)
	return status
}

// ended requires that the window is over at the given time, left config in use and
// said line.
func (f *monitoredFixture) ended(elapsed time.Duration, config, line string) {
	f.t.Helper()
	f.at(elapsed)
	_, open := f.window.Status()
	require.False(f.t, open, "the window must be over after %v", elapsed)
	assert.Equal(f.t, config, f.daemon.config())
	assert.Nil(f.t, f.daemon.saved(), "the record is gone")
	end, found := f.window.Ended()
	require.True(f.t, found)
	assert.Equal(f.t, line, end.Line)
}

const (
	lostLine  = "Connectivity lost: 3 heartbeats in a row got no answer. Configuration automatically rolled back."
	loginLine = "A new login did not work within 3s. Configuration automatically rolled back."
)

func TestMonitoredWindowKeepsAtEnd(t *testing.T) {
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		status := f.open(17600 * time.Millisecond)
		assert.True(t, status.Monitored)
		assert.True(t, status.Heartbeat.LoginWorked)
		assert.Equal(t, "Monitored commit: 42s left, heartbeat ok", status.Line("alice"))
		assert.Equal(t, "A monitored commit by alice is pending: 42s left.", status.Line("bob"))
		require.NotNil(t, f.daemon.saved(), "a crash during the period reverts")
		assert.Equal(t, "v1", string(f.daemon.saved().Rollback))
		f.open(59900 * time.Millisecond)
		f.ended(60100*time.Millisecond, "v2",
			"Connectivity held for 60s: the configuration is saved permanently.")
		timeouts, err := f.window.Timeouts()
		require.NoError(t, err)
		assert.Zero(t, timeouts)
		sent := len(f.heartbeat.sent())
		f.at(2 * time.Minute)
		assert.Len(t, f.heartbeat.sent(), sent, "the heartbeats stop with the window")
	})
}

// The break comes after the heartbeat of 10 s. That of 11 s is lost at 12, 13 and
// 14 s.
func TestMonitoredWindowRevertsAtLossLimit(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply {
		if at > 10*time.Second {
			return reply{silent: true}
		}
		return reachable(at, apply)
	}
	monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		status := f.open(13600 * time.Millisecond)
		assert.Equal(t, uint8(2), status.Heartbeat.Losses)
		assert.Equal(t, "Monitored commit: 46s left, heartbeat lost 2 of 3", status.Line("alice"))
		f.ended(14100*time.Millisecond, "v1", lostLine)
	})
}

func TestMonitoredWindowAnswerResetsLosses(t *testing.T) {
	late := map[time.Duration]time.Duration{
		5 * time.Second:  2500 * time.Millisecond,
		20 * time.Second: 1500 * time.Millisecond,
	}
	script := func(at time.Duration, apply uint64) reply {
		r := reachable(at, apply)
		if after, found := late[at]; found {
			r.after = after
		}
		return r
	}
	monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		end := f.open(0).Deadline
		assert.Equal(t, uint8(2), f.open(7200*time.Millisecond).Heartbeat.Losses)
		assert.Zero(t, f.open(7600*time.Millisecond).Heartbeat.Losses)
		status := f.open(21200 * time.Millisecond)
		assert.Equal(t, uint8(1), status.Heartbeat.Losses)
		assert.Equal(t, end, status.Deadline, "a loss does not move the end")
		f.ended(60100*time.Millisecond, "v2", contract.MonitoredKept(time.Minute))
	})
}

func TestMonitoredWindowSilentAtEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		last   reply
		over   time.Duration
		config string
		line   string
	}{
		"answered late": {
			last: reply{after: 2500 * time.Millisecond, answer: HeartbeatAnswer{Apply: 1, LoggedIn: true}},
			over: 12600 * time.Millisecond, config: "v2", line: contract.MonitoredKept(10 * time.Second),
		},
		"never answered": {last: reply{silent: true}, over: 13100 * time.Millisecond, config: "v1", line: lostLine},
	} {
		t.Run(name, func(t *testing.T) {
			script := func(at time.Duration, apply uint64) reply {
				if at >= 10*time.Second {
					return tc.last
				}
				return reachable(at, apply)
			}
			monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
				f.commit(10 * time.Second)
				f.open(12400 * time.Millisecond)
				f.ended(tc.over, tc.config, tc.line)
			})
		})
	}
}

// A heartbeat that left before the end is not the last one: a late answer to it
// gives the last one a loss time of its own.
func TestMonitoredWindowLateAnswerIsNotTheLast(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply {
		if at > 9*time.Second {
			return reply{silent: true}
		}
		r := reachable(at, apply)
		if at == 9*time.Second {
			r.after = 2500 * time.Millisecond
		}
		return r
	}
	monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
		f.commit(10 * time.Second)
		f.open(14400 * time.Millisecond)
		f.ended(14600*time.Millisecond, "v1", lostLine)
	})
}

func TestMonitoredWindowConnectionClosed(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply {
		if at == 5*time.Second {
			return reply{after: 300 * time.Millisecond, err: fmt.Errorf("session: %w", net.ErrClosed)}
		}
		return reachable(at, apply)
	}
	monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		f.open(5200 * time.Millisecond)
		f.ended(5400*time.Millisecond, "v1", contract.MonitoredClosed)
	})
}

// With an interval of a minute, the connection closes 5 s after the change, when the
// first heartbeat has its answer and the next one is 55 s away.
//
// PREVENTS: a change that stays for an interval after the client was killed.
func TestMonitoredWindowConnectionClosedBetweenHeartbeats(t *testing.T) {
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		closed := make(chan struct{})
		monitor := f.monitor()
		monitor.Interval = time.Minute
		monitor.Closed = closed
		require.NoError(t, f.window.Monitored("alice", 10*time.Minute, false, monitor, f.daemon.commit("v2")))
		f.open(5 * time.Second)
		close(closed)
		f.ended(5*time.Second+onTime, "v1", contract.MonitoredClosed)
		assert.Len(t, f.heartbeat.sent(), 1)
	})
}

// The client answers each heartbeat in time and always names another apply. Its count
// starts with the first answer after the period of 10 s.
//
// PREVENTS: a client that holds the window, and every other commit, open for ever.
func TestMonitoredWindowEndsWhenNoAnswerNamesItsApply(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply { return reachable(at, apply+1) }
	monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
		f.commit(10 * time.Second)
		f.open(12900 * time.Millisecond)
		f.ended(13100*time.Millisecond, "v1", loginLine)
	})
}

func TestMonitoredWindowSilentClient(t *testing.T) {
	for name, answer := range map[string]reply{
		"silence":   {silent: true},
		"a failure": {after: onTime, err: errNoSuccess},
	} {
		t.Run(name, func(t *testing.T) {
			monitoredTest(t, func(time.Duration, uint64) reply { return answer }, func(_ *testing.T, f *monitoredFixture) {
				f.commit(time.Minute)
				f.open(2900 * time.Millisecond)
				f.ended(3100*time.Millisecond, "v1", lostLine)
			})
		})
	}
}

func TestMonitoredWindowNesting(t *testing.T) {
	force := func(f *monitoredFixture, period time.Duration, commit Commit) error {
		return f.window.Monitored("alice", period, true, f.monitor(), commit)
	}

	t.Run("needs force", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			again := f.window.Monitored("alice", time.Minute, false, f.monitor(), f.daemon.commit("v3"))
			require.ErrorIs(t, again, ErrMonitoredPending)
			require.ErrorIs(t, f.window.Confirmed("alice", time.Minute, false, f.daemon.commit("v3")), ErrMonitoredPending)
			require.ErrorIs(t, f.window.Now("alice", f.daemon.commit("v3")), ErrMonitoredPending)
			assert.Equal(t, "v2", f.daemon.config())
		})
	})

	t.Run("monitored again", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			f.at(5500 * time.Millisecond)
			require.NoError(t, force(f, 30*time.Second, f.daemon.commit("v3")))
			synctest.Wait()
			sent := f.heartbeat.sent()
			assert.Equal(t, uint64(1), sent[0], "an apply number is never 0")
			assert.Equal(t, uint64(2), sent[len(sent)-1], "each apply has a new number")
			assert.Equal(t, "v1", string(f.daemon.saved().Rollback), "the first rollback stays")
			f.open(35400 * time.Millisecond)
			f.ended(35600*time.Millisecond, "v3", contract.MonitoredKept(30*time.Second))
		})
	})

	t.Run("then confirmed", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			f.at(5500 * time.Millisecond)
			require.NoError(t, f.window.Confirmed("alice", 20*time.Second, true, f.daemon.commit("v3")))
			sent := len(f.heartbeat.sent())
			assert.False(t, f.open(25400*time.Millisecond).Monitored)
			assert.Len(t, f.heartbeat.sent(), sent, "a confirmed commit sends no heartbeat")
			f.at(25600 * time.Millisecond)
			assert.Equal(t, "v1", f.daemon.config(), "nobody accepted it")
			timeouts, err := f.window.Timeouts()
			require.NoError(t, err)
			assert.Equal(t, uint64(1), timeouts)
		})
	})

	t.Run("confirmed, then monitored", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			require.NoError(t, f.window.Confirmed("alice", 10*time.Second, false, f.daemon.commit("v2")))
			f.at(5500 * time.Millisecond)
			require.NoError(t, force(f, 30*time.Second, f.daemon.commit("v3")))
			assert.Equal(t, "v1", string(f.daemon.saved().Rollback))
			f.open(35400 * time.Millisecond)
			f.ended(35600*time.Millisecond, "v3", contract.MonitoredKept(30*time.Second))
		})
	})

	// The heartbeat of 5 s is lost once, then the nested commit does not apply.
	t.Run("the new change does not apply", func(t *testing.T) {
		script := func(at time.Duration, apply uint64) reply {
			if at == 5*time.Second {
				return reply{silent: true}
			}
			return reachable(at, apply)
		}
		monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			before := f.open(6500 * time.Millisecond)
			assert.Equal(t, uint8(1), before.Heartbeat.Losses)
			refused := f.daemon.commit("v3")
			refused.Apply = func() error { return errApplyRefused }
			require.ErrorIs(t, force(f, time.Hour, refused), errApplyRefused)
			after := f.open(6600 * time.Millisecond)
			assert.True(t, after.Monitored)
			assert.Zero(t, after.Heartbeat.Losses)
			assert.True(t, after.Heartbeat.LoginWorked, "a proven login stays proven")
			assert.Equal(t, before.Deadline, after.Deadline)
			assert.Equal(t, before.Deadline, f.daemon.saved().Deadline)
			assert.NotContains(t, f.heartbeat.sent(), uint64(2), "the earlier apply is still the one under test")
			f.ended(60100*time.Millisecond, "v2", contract.MonitoredKept(time.Minute))
		})
	})
}

func TestMonitoredWindowAcceptAndAbort(t *testing.T) {
	t.Run("accept", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			f.open(5500 * time.Millisecond)
			require.NoError(t, f.window.Accept("alice"))
			sent := len(f.heartbeat.sent())
			f.at(2 * time.Minute)
			assert.Equal(t, "v2", f.daemon.config())
			assert.Nil(t, f.daemon.saved())
			assert.Len(t, f.heartbeat.sent(), sent)
			_, found := f.window.Ended()
			assert.False(t, found, "a person ended it")
		})
	})
	t.Run("abort", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			f.open(5500 * time.Millisecond)
			require.NoError(t, f.window.Abort("alice"))
			f.ended(5500*time.Millisecond, "v1", contract.CommitAborted)
		})
	})
	t.Run("abort that fails once", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(10 * time.Second)
			f.open(5500 * time.Millisecond)
			f.daemon.set(false, 1)
			require.ErrorIs(t, f.window.Abort("alice"), errInjectedRevert)
			assert.ErrorIs(t, f.open(6*time.Second).RevertFailed, errInjectedRevert)
			f.ended(6600*time.Millisecond, "v1", contract.CommitAborted)
		})
	})
}

func TestMonitoredWindowRefusesOthers(t *testing.T) {
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		for name, err := range map[string]error{
			"another user": f.window.Now("bob", f.daemon.commit("v3")),
			"an API":       WriteOutside(f.window, WriteChange, func() error { return nil }),
		} {
			var other *OtherUserError
			require.ErrorAs(t, err, &other, name)
			assert.Equal(t, "monitored commit", other.Kind(), name)
			assert.Contains(t, err.Error(), "a monitored commit by alice is pending with 60 seconds left", name)
			assert.NotContains(t, err.Error(), "confirmed", name)
		}
		assert.Equal(t, "v2", f.daemon.config())
	})
}

func stuckMessages() []string {
	var messages []string
	found := checkCommitStuck(diagnostic.DoctorCheckContext{})
	for i := range found {
		messages = append(messages, found[i].Message)
	}
	return messages
}

// The heartbeat of 5 s is lost for good at 8 s. The revert fails then and at 9 s,
// and works at 11 s. The client would answer all the time.
func TestMonitoredWindowRevertFailureIgnoresAnswers(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply {
		if at == 5*time.Second {
			return reply{silent: true}
		}
		return reachable(at, apply)
	}
	monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
		f.commit(10 * time.Second)
		f.daemon.set(false, 2)
		status := f.open(8500 * time.Millisecond)
		require.ErrorIs(t, status.RevertFailed, errInjectedRevert)
		assert.Contains(t, status.Line("alice"), "The revert of the monitored commit by alice failed")
		sent := len(f.heartbeat.sent())
		assert.Contains(t, stuckMessages(), "The monitored commit by alice could not be reverted: "+
			errInjectedRevert.Error()+". Every other commit is refused until it ends.")
		f.open(10900 * time.Millisecond)
		assert.Len(t, f.heartbeat.sent(), sent, "no heartbeat is sent after the decision")
		f.ended(11100*time.Millisecond, "v1", lostLine)
		assert.Empty(t, stuckMessages())
	})
}

func TestMonitoredWindowKeepFailureRetries(t *testing.T) {
	t.Run("the store accepts later", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(10 * time.Second)
			f.daemon.failClears(2)
			status := f.open(10500 * time.Millisecond)
			require.ErrorIs(t, status.KeepFailed, errInjectedClear)
			assert.Contains(t, status.Line("alice"), errInjectedClear.Error())
			assert.Len(t, stuckMessages(), 1)
			assert.Equal(t, "v2", f.daemon.config())
			sent := len(f.heartbeat.sent())
			f.open(12900 * time.Millisecond)
			assert.Len(t, f.heartbeat.sent(), sent, "connectivity was proven")
			f.ended(13100*time.Millisecond, "v2", contract.MonitoredKept(10*time.Second))
		})
	})

	t.Run("no try is left", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(10 * time.Second)
			f.daemon.failClears(1000)
			status := f.open(10 * time.Minute)
			assert.True(t, status.Retry.IsZero())
			assert.Equal(t, "v2", f.daemon.config())
			f.daemon.failClears(0)
			require.NoError(t, f.window.Accept("alice"))
			assert.Nil(t, f.daemon.saved())
		})
	})

	t.Run("abort", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(10 * time.Second)
			f.daemon.failClears(1)
			f.open(10500 * time.Millisecond)
			require.NoError(t, f.window.Abort("alice"))
			assert.Equal(t, "v1", f.daemon.config())
		})
	})

	// The store refuses the removal at 10 s and at 11 s.
	t.Run("a new change", func(t *testing.T) {
		monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
			f.commit(10 * time.Second)
			f.daemon.failClears(2)
			f.open(10500 * time.Millisecond)

			again := func(commit Commit) error {
				return f.window.Monitored("alice", 20*time.Second, true, f.monitor(), commit)
			}
			f.daemon.set(true, 0)
			require.ErrorIs(t, again(f.daemon.commit("v3")), errInjectedSave)
			f.daemon.set(false, 0)
			refused := f.daemon.commit("v3")
			refused.Apply = func() error { return errApplyRefused }
			require.ErrorIs(t, again(refused), errApplyRefused)
			require.ErrorIs(t, f.open(10600*time.Millisecond).KeepFailed, errInjectedClear)
			assert.Equal(t, "v2", f.daemon.config())

			f.at(11500 * time.Millisecond)
			require.NoError(t, again(f.daemon.commit("v3")))
			status := f.open(12 * time.Second)
			require.NoError(t, status.KeepFailed)
			assert.True(t, status.Monitored)
			assert.Equal(t, "v1", string(f.daemon.saved().Rollback))
			require.NoError(t, f.window.Abort("alice"))
			assert.Equal(t, "v1", f.daemon.config())
		})
	})
}

// defectFixture is a window in real time, because the guard writes a crash record.
// Every period is an hour, so no window of it ends at its deadline.
func defectFixture(t *testing.T, retry revertRetry) (*Window, *faultyDaemon, Monitor) {
	t.Helper()
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	d := &faultyDaemon{fakeDaemon: newFakeDaemon("v1")}
	w := newWindow(d.Revert, d, retry)
	t.Cleanup(w.Stop)
	heartbeat := &scriptedHeartbeat{start: time.Now(), script: reachable}
	return w, d, Monitor{Heartbeat: heartbeat, Interval: time.Minute, LossLimit: 3}
}

// defectUndone requires that the answer err to a monitored commit tells of the defect
// and of the rollback, and that the window is over with the first configuration in use.
func defectUndone(t *testing.T, w *Window, d *faultyDaemon, err error) {
	t.Helper()
	var answer *opererr.Error
	require.ErrorAs(t, err, &answer)
	assert.Equal(t, "an internal Ze defect stopped this monitored commit before it was complete, so Ze rolled it back", answer.Problem())
	crashes := crashlog.ListCrashes()
	require.Len(t, crashes, 1)
	assert.Equal(t, "ze show crashes | limit name "+crashes[0].Name, answer.Fix())
	_, open := w.Status()
	assert.False(t, open, "the answer comes after the rollback")
	assert.Equal(t, "v1", d.config())
	assert.Nil(t, d.saved(), "the record is gone")
	end, found := w.Ended()
	require.True(t, found)
	assert.Equal(t, contract.MonitoredDefect, end.Line)
	timeouts, err := w.Timeouts()
	require.NoError(t, err)
	assert.Zero(t, timeouts)
	require.ErrorIs(t, w.Accept("alice"), ErrNoWindow)
}

// MUTATION: without the deadlineRevert in tryMonitored, v2 stays in use.
func TestMonitoredCommitStoppedByADefectIsUndoneAtOnce(t *testing.T) {
	w, d, monitor := defectFixture(t, defaultRevertRetry)
	defectUndone(t, w, d, w.Monitored("alice", time.Hour, false, monitor, panickingCommit(d.fakeDaemon, "v2")))
	heartbeat, scripted := monitor.Heartbeat.(*scriptedHeartbeat)
	require.True(t, scripted)
	assert.Empty(t, heartbeat.sent(), "a commit that is not complete is not watched")
	require.NoError(t, w.Now("alice", d.commit("v3")), "the next commit applies")
	assert.Equal(t, "v3", d.config())
}

// The rollback goes back to before the window, and not to the commit before this one.
// MUTATION: with a new snapshot as the rollback of a forced commit in try, v2 stays.
func TestNestedMonitoredCommitStoppedByADefectIsUndoneToTheFirstConfiguration(t *testing.T) {
	for name, first := range map[string]func(*Window, *faultyDaemon, Monitor) error{
		"in a monitored window": func(w *Window, d *faultyDaemon, m Monitor) error {
			return w.Monitored("alice", time.Hour, false, m, d.commit("v2"))
		},
		"in a confirmed window": func(w *Window, d *faultyDaemon, _ Monitor) error {
			return w.Confirmed("alice", time.Hour, false, d.commit("v2"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, d, monitor := defectFixture(t, defaultRevertRetry)
			require.NoError(t, first(w, d, monitor))
			defectUndone(t, w, d, w.Monitored("alice", time.Hour, true, monitor, panickingCommit(d.fakeDaemon, "v3")))
		})
	}
}

// The first try of the revert fails, and no other comes for an hour, so the test sees
// the window in between.
// MUTATION: without the halfApplied check in Accept, the accept keeps v2. Without the
// one in try, the forced commits apply.
func TestMonitoredCommitStoppedByADefectIsNeverKept(t *testing.T) {
	w, d, monitor := defectFixture(t, revertRetry{first: time.Hour, max: time.Hour, attemptsMax: 8})
	d.set(false, 1)
	err := w.Monitored("alice", time.Hour, false, monitor, panickingCommit(d.fakeDaemon, "v2"))
	require.ErrorIs(t, err, errInjectedRevert)
	require.ErrorContains(t, err, "Ze could not roll it back yet")
	require.ErrorContains(t, err, "ze show crashes | limit name ")
	var answer *opererr.Error
	require.ErrorAs(t, err, &answer)
	assert.Equal(t, "commit abort", answer.Fix())

	status, open := w.Status()
	require.True(t, open)
	require.ErrorIs(t, status.RevertFailed, errInjectedRevert)
	assert.False(t, status.Retry.IsZero(), "Ze tries again by itself")
	owner := status.Line("alice")
	assert.Contains(t, owner, "The revert of the monitored commit by alice failed")
	assert.Contains(t, owner, "Use 'commit abort' to retry the revert. The commit is not complete, so it cannot be kept.")
	assert.Contains(t, status.Line("bob"), "Commits are refused until it reverts.")

	for name, refused := range map[string]error{
		"accept":             w.Accept("alice"),
		"a plain commit":     w.Now("alice", d.commit("v3")),
		"a forced monitored": w.Monitored("alice", time.Hour, true, monitor, d.commit("v3")),
		"a forced confirmed": w.Confirmed("alice", time.Hour, true, d.commit("v3")),
	} {
		require.ErrorIs(t, refused, ErrMonitoredHalfApplied, name)
	}
	other := w.Now("bob", d.commit("v3"))
	require.ErrorContains(t, other, "'commit abort' to retry the revert")
	assert.NotContains(t, other.Error(), "commit accept")
	report, failed := stuckReport(status)
	require.True(t, failed)
	assert.NotContains(t, report.Fix, "commit accept")
	assert.Contains(t, report.Fix, "commit abort")
	assert.Equal(t, "v2", d.config())
	require.NotNil(t, d.saved(), "a restart still reverts")
	assert.Equal(t, "v1", string(d.saved().Rollback))

	require.NoError(t, w.Abort("alice"))
	assert.Equal(t, "v1", d.config())
	_, open = w.Status()
	assert.False(t, open)
}

// The revert panics once and then fails once, and the third try works.
// MUTATION: with `w.restore` in place of `w.restoreContained` in deadlineRevert, the
// second panic replaces the answer, and no try follows.
func TestMonitoredCommitStoppedByADefectIsRevertedByARetry(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	d := &faultyDaemon{fakeDaemon: newFakeDaemon("v1")}
	tries := 0
	revert := func(rollback []byte) error {
		tries++
		if tries == 1 {
			panic("boom: revert defect")
		}
		return d.Revert(rollback)
	}
	w := newWindow(revert, d, revertRetry{first: 5 * time.Millisecond, max: 10 * time.Millisecond, attemptsMax: 8})
	t.Cleanup(w.Stop)
	d.set(false, 1)
	monitor := Monitor{Heartbeat: &scriptedHeartbeat{start: time.Now(), script: reachable}, Interval: time.Minute, LossLimit: 3}

	err := w.Monitored("alice", time.Hour, false, monitor, panickingCommit(d.fakeDaemon, "v2"))
	require.ErrorContains(t, err, "an internal Ze defect stopped the revert")
	assert.Equal(t, "v1", waitRevert(t, d.fakeDaemon))
	require.Eventually(t, func() bool {
		_, open := w.Status()
		return !open
	}, 5*time.Second, 5*time.Millisecond)
	end, found := w.Ended()
	require.True(t, found)
	assert.Equal(t, contract.MonitoredDefect, end.Line)
}

// The daemon dies before a revert worked.
func TestMonitoredCommitStoppedByADefectRevertsAtTheNextStart(t *testing.T) {
	w, d, monitor := defectFixture(t, revertRetry{first: time.Hour, max: time.Hour, attemptsMax: 8})
	d.set(false, 1)
	require.Error(t, w.Monitored("alice", time.Hour, false, monitor, panickingCommit(d.fakeDaemon, "v2")))
	w.Stop()
	reverted, err := RecoverOnStart(d.saved(), d.Revert, d)
	require.NoError(t, err)
	assert.True(t, reverted)
	assert.Equal(t, "v1", d.config())
}

func TestMonitoredWindowCountsNothingDuringApply(t *testing.T) {
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		slow := f.daemon.commit("v2")
		apply := slow.Apply
		slow.Apply = func() error {
			// sleep(timeout-under-test): an apply longer than the period, on the clock of the bubble.
			time.Sleep(20 * time.Second)
			return apply()
		}
		require.NoError(t, f.window.Monitored("alice", 10*time.Second, false, f.monitor(), slow))
		assert.Equal(t, 20*time.Second, time.Since(f.heartbeat.start))
		assert.Zero(t, f.open(20*time.Second).Heartbeat.Losses)
		f.open(29900 * time.Millisecond)
		f.ended(30100*time.Millisecond, "v2", contract.MonitoredKept(10*time.Second))
	})
}

func TestMonitoredWindowNeedsNewLogin(t *testing.T) {
	assert.Equal(t, loginLine, contract.MonitoredLoginFailed(3*time.Second))
	for name, limit := range map[string]uint8{"limit 1": 1, "limit 3": 3} {
		decided := time.Duration(limit) * time.Second
		t.Run(name+", it never works", func(t *testing.T) {
			script := func(_ time.Duration, apply uint64) reply { return noLogin(apply) }
			monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
				f.limit = limit
				f.commit(time.Minute)
				f.open(decided - 100*time.Millisecond)
				f.ended(decided+100*time.Millisecond, "v1", contract.MonitoredLoginFailed(decided))
			})
		})
		t.Run(name+", the last that counts reports it", func(t *testing.T) {
			script := func(at time.Duration, apply uint64) reply {
				if at > decided {
					return reachable(at, apply)
				}
				return noLogin(apply)
			}
			monitoredTest(t, script, func(_ *testing.T, f *monitoredFixture) {
				f.limit = limit
				f.commit(time.Minute)
				f.ended(60100*time.Millisecond, "v2", contract.MonitoredKept(time.Minute))
			})
		})
	}
}

func TestMonitoredWindowCountsEachHeartbeatOnce(t *testing.T) {
	// slowAt answers the heartbeat sent at a time late, and says that the login
	// works from the heartbeats sent after works.
	slowAt := func(sent, after, works time.Duration) func(time.Duration, uint64) reply {
		return func(at time.Duration, apply uint64) reply {
			r := noLogin(apply)
			if at > works {
				r = reachable(at, apply)
			}
			if at == sent {
				r.after = after
			}
			return r
		}
	}

	// The count starts at 2.5 s. At 5.5 s the third verdict says that it worked.
	t.Run("late first answer", func(t *testing.T) {
		monitoredTest(t, slowAt(0, 2500*time.Millisecond, 5*time.Second), func(_ *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			f.ended(60100*time.Millisecond, "v2", contract.MonitoredKept(time.Minute))
		})
	})

	// The heartbeat of 1.01 s is lost twice, then answered: the first login loss.
	// That of 4.01 s is the second, and that of 5.01 s says that it worked. Two of
	// each kind never add up to three.
	t.Run("answers mixed with losses", func(t *testing.T) {
		script := slowAt(time.Second+onTime, 2500*time.Millisecond, 5*time.Second)
		monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
			f.commit(time.Minute)
			assert.Equal(t, uint8(2), f.open(3400*time.Millisecond).Heartbeat.Losses)
			assert.Zero(t, f.open(3600*time.Millisecond).Heartbeat.Losses)
			f.ended(60100*time.Millisecond, "v2", contract.MonitoredKept(time.Minute))
		})
	})

	// The period ends at 4 s. The count starts at 2.9 s, so it is decided at 5.9 s.
	t.Run("the period ends first", func(t *testing.T) {
		monitoredTest(t, slowAt(0, 2900*time.Millisecond, 5*time.Second), func(_ *testing.T, f *monitoredFixture) {
			f.commit(4 * time.Second)
			f.open(5800 * time.Millisecond)
			f.ended(6*time.Second, "v2", contract.MonitoredKept(4*time.Second))
		})
	})
	t.Run("the period ends first, and it never works", func(t *testing.T) {
		monitoredTest(t, slowAt(0, 2900*time.Millisecond, time.Hour), func(_ *testing.T, f *monitoredFixture) {
			f.commit(4 * time.Second)
			f.open(5800 * time.Millisecond)
			f.ended(6*time.Second, "v1", loginLine)
		})
	})
}

// The client still answers about the first apply until 7 s, as it does while an
// attempt for it runs.
func TestForcedCommitNeedsItsOwnLogin(t *testing.T) {
	script := func(at time.Duration, apply uint64) reply {
		if apply == 1 {
			return reachable(at, apply)
		}
		if at < 7*time.Second {
			return reachable(at, 1)
		}
		return noLogin(apply)
	}
	monitoredTest(t, script, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		f.at(5 * time.Second)
		require.NoError(t, f.window.Monitored("alice", time.Minute, true, f.monitor(), f.daemon.commit("v3")))
		assert.False(t, f.open(6900*time.Millisecond).Heartbeat.LoginWorked, "the earlier login proves nothing")
		f.open(9900 * time.Millisecond)
		f.ended(10100*time.Millisecond, "v1", loginLine)
	})
}

func TestMonitoredWindowStopLeavesTheRecord(t *testing.T) {
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		f.commit(time.Minute)
		f.at(5500 * time.Millisecond)
		f.window.Stop()
		reverted, err := RecoverOnStart(f.daemon.saved(), f.daemon.Revert, f.daemon)
		require.NoError(t, err)
		assert.True(t, reverted)
		assert.Equal(t, "v1", f.daemon.config())
	})
}

func TestMonitoredWindowRefusesAnIncompleteMonitor(t *testing.T) {
	d := newFakeDaemon("v1")
	w := newTestWindow(t, d)
	heartbeat := &scriptedHeartbeat{script: reachable}
	for name, monitor := range map[string]Monitor{
		"no heartbeat": {Interval: time.Second, LossLimit: 3},
		"no interval":  {Heartbeat: heartbeat, LossLimit: 3},
		"no limit":     {Heartbeat: heartbeat, Interval: time.Second},
	} {
		require.ErrorIs(t, w.Monitored("alice", time.Minute, false, monitor, d.commit("v2")), errMonitorIncomplete, name)
	}
	assert.Equal(t, "v1", d.config())
}
