// VALIDATES: one sync round uses only the servers that answered in it. A server
// that went silent never moves the clock again, a server that left the list is
// forgotten, and the status says when the clock was not synchronized. Method:
// doSync is driven through its query and clock seams, one round at a time.
// PREVENTS: an offset measured before a clock step being applied again after
// it, a departed DHCP server kept for ever, and a status that stays
// "synced" after a round that did not adjust the clock.

package ntp

import (
	"errors"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
)

// testNow is where the clocks of these tests start.
var testNow = time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC)

// quickClock fires every timer at once and moves its own time by what the timer
// was asked to wait, so a test of hours takes no time. onWait sees each duration
// on the goroutine that asks for it. When onWait sets held, that one timer does
// not fire and the time stands still: only a signal can end the wait.
//
// NOT safe for concurrent use: a test runs the worker inline.
type quickClock struct {
	clock.RealClock

	now    time.Time
	held   bool
	onWait func(time.Duration)
}

func (c *quickClock) Now() time.Time { return c.now }

func (c *quickClock) NewTimer(d time.Duration) clock.Timer {
	if c.onWait != nil {
		c.onWait(d)
	}
	if c.held {
		c.held = false
		return c.RealClock.NewTimer(time.Hour)
	}
	if d >= time.Second { // the jitter before a round is random, so it takes no time here
		c.now = c.now.Add(d)
	}
	return c.RealClock.NewTimer(0)
}

// hold keeps the wait w is asking for from ending on its own. An onWait function
// calls it.
func hold(t *testing.T, w *syncWorker) {
	t.Helper()
	c, ok := w.clock.(*quickClock)
	require.True(t, ok)
	c.held = true
}

// clockCalls counts what doSync did to the clock.
type clockCalls struct {
	steps int
	slews int
}

// newRoundWorker builds a worker whose timers fire at once and whose clock
// calls are counted and change nothing.
func newRoundWorker(t *testing.T, cfg ntpConfig) (*syncWorker, *clockCalls) {
	t.Helper()
	restoreNTPSeams(t)
	origSlew, origRTC := slewClockFn, setRTCFn
	t.Cleanup(func() {
		slewClockFn, setRTCFn = origSlew, origRTC
		globalState.Store(nil)
	})

	calls := &clockCalls{}
	setClockFn = func(time.Time) error { calls.steps++; return nil }
	slewClockFn = func(time.Duration) error { calls.slews++; return nil }
	setRTCFn = func(time.Time) error { return nil }

	cfg.Enabled = true
	w := newSyncWorker(cfg, nil)
	w.clock = &quickClock{now: testNow}
	return w, calls
}

// answerFrom makes the named servers answer with their response and every other
// server fail.
func answerFrom(replies map[string]*ntp.Response) {
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		if resp, ok := replies[addr]; ok {
			return resp, nil
		}
		return nil, errTestUnreachable
	}
}

func TestSilentServerIsNotAppliedAgain(t *testing.T) {
	w, calls := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}})

	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(500 * time.Second)})
	require.True(t, w.doSync(loggerPtr.Load()))
	require.Equal(t, 1, calls.steps)
	synced := loadState()
	require.NotNil(t, synced)
	require.True(t, synced.Synced)

	answerFrom(nil)
	for round := range 8 {
		assert.False(t, w.doSync(loggerPtr.Load()), "round %d", round)
	}
	assert.Equal(t, 1, calls.steps, "a silent server moved the clock again")
	assert.Equal(t, 0, calls.slews)

	st := loadState()
	require.NotNil(t, st)
	assert.False(t, st.Synced)
	assert.Empty(t, st.Source)
	assert.Equal(t, synced.LastSync, st.LastSync, "the last synchronization must stay visible")
}

func TestSilentServerLosesToAnsweringServer(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"low", "high"}})

	low := validNTPResponse(5 * time.Millisecond)
	low.Stratum = 1
	high := validNTPResponse(7 * time.Millisecond)
	answerFrom(map[string]*ntp.Response{"low": low, "high": high})
	require.True(t, w.doSync(loggerPtr.Load()))
	require.Equal(t, "low", loadState().Source)

	answerFrom(map[string]*ntp.Response{"high": high})
	require.True(t, w.doSync(loggerPtr.Load()))
	assert.Equal(t, "high", loadState().Source)
}

func TestSelectionSkipsServerWithoutLastAnswer(t *testing.T) {
	best := selectBestServer([]serverState{
		{Address: "silent", Reach: 0b1111_1110, Stratum: 1},
		{Address: "answering", Reach: 1, Stratum: 3},
	})
	require.NotNil(t, best)
	assert.Equal(t, "answering", best.Address)
}

func TestDepartedServerIsForgotten(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{})
	learn(w, "old")
	answerFrom(map[string]*ntp.Response{"old": validNTPResponse(5 * time.Millisecond)})
	require.True(t, w.doSync(loggerPtr.Load()))
	require.Len(t, loadState().Servers, 1)

	learn(w, "new")
	require.False(t, w.doSync(loggerPtr.Load()))
	servers := loadState().Servers
	require.Len(t, servers, 1)
	assert.Equal(t, "new", servers[0].Address)

	// No lease empties the list, so a new one stands in for it.
	w.session.learned = newLearnedServers()
	require.False(t, w.doSync(loggerPtr.Load()))
	assert.Empty(t, loadState().Servers)
	assert.False(t, loadState().Synced)
}

func TestFailedClockStepIsNotSynced(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}})
	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(5 * time.Second)})
	require.True(t, w.doSync(loggerPtr.Load()))
	require.True(t, loadState().Synced)

	setClockFn = func(time.Time) error { return errors.New("test: clock refused") }
	require.False(t, w.doSync(loggerPtr.Load()))
	assert.False(t, loadState().Synced)
	assert.Equal(t, "srv", loadState().Source)
}

// runWaits runs the worker inline and returns its first limit waits, without
// the jitter before each round. onWait, when set, sees the count so far. The
// worker's clock stays the same one, so a later round goes on from its time.
func runWaits(w *syncWorker, limit int, onWait func(count int)) []time.Duration {
	var waits []time.Duration
	w.clock = &quickClock{now: w.clock.Now(), onWait: func(d time.Duration) {
		if d < time.Second {
			return
		}
		if len(waits) == limit {
			return
		}
		waits = append(waits, d)
		if onWait != nil {
			onWait(len(waits))
		}
		if len(waits) == limit {
			close(w.stop)
		}
	}}
	w.run()
	return waits
}

// repeatWait returns count waits of d.
func repeatWait(d time.Duration, count int) []time.Duration {
	out := make([]time.Duration, count)
	for i := range out {
		out[i] = d
	}
	return out
}

// VALIDATES: RFC 5905 Sections 7.2 and 13.2 before the first synchronization:
// eight queries two seconds apart, then one every 16 seconds.
// PREVENTS: a client that asks a dead server every second for ever.
func TestStartUpPollsOneBurstThenEverySixteenSeconds(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600})
	answerFrom(nil)

	want := append(repeatWait(2*time.Second, 7), repeatWait(16*time.Second, 3)...)
	assert.Equal(t, want, runWaits(w, len(want), nil))
}

// VALIDATES: a server DHCP brings after the start still gets the whole burst.
// PREVENTS: rounds that sent nothing using up the burst, so that a router whose
// lease is late waits 16 seconds between its first queries.
func TestStartUpBurstWaitsForAServer(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{IntervalSec: 3600})
	answerFrom(nil)

	const idle = 12
	want := append(repeatWait(2*time.Second, idle+7), 16*time.Second)
	got := runWaits(w, len(want), func(count int) {
		if count == idle {
			learn(w, "dhcp")
		}
	})
	assert.Equal(t, want, got)
}

// VALIDATES: the configured interval is used once the clock is synchronized.
// PREVENTS: the start-up schedule running on after the first synchronization.
func TestSynchronizedClientUsesConfiguredInterval(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 900})
	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(5 * time.Millisecond)})

	assert.Equal(t, repeatWait(900*time.Second, 3), runWaits(w, 3, nil))
}
