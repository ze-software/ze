// VALIDATES: the whole polling schedule, and what the status says in each part
// of it: a burst, then the shortest poll interval, then a back-off that ends at
// the configured interval. Method: the worker runs inline with a clock whose
// timers fire at once, and each test reads the waits it asked for.
// PREVENTS: a client that waits a whole interval after one lost packet, one that
// asks a dead server every 16 seconds for ever, and one that sends a burst to a
// server that asked it to slow down.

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

// waitClock always answers now, and fires each timer after what delay returns.
type waitClock struct {
	clock.RealClock

	now   time.Time
	delay func(time.Duration) time.Duration
}

func (c waitClock) Now() time.Time { return c.now }

func (c waitClock) NewTimer(d time.Duration) clock.Timer {
	return c.RealClock.NewTimer(c.delay(d))
}

// kissReply is a kiss-o'-death reply that asks the client to slow down.
func kissReply() *ntp.Response {
	resp := validNTPResponse(5 * time.Millisecond)
	resp.Stratum = 0
	resp.KissCode = "RATE"
	return resp
}

// VALIDATES: one lost reply is asked for again after two seconds, and the status
// stays synchronized with its last synchronization time.
// PREVENTS: one lost packet leaving the router "not synchronized", with no query,
// for a whole interval.
func TestLostReplyIsAskedForAgainAtOnce(t *testing.T) {
	w, calls := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600})
	queries := 0
	ntpQueryFn = func(string) (*ntp.Response, error) {
		queries++
		if queries == 2 {
			return nil, errTestUnreachable
		}
		return validNTPResponse(5 * time.Second), nil
	}

	var states []syncState
	got := runWaits(w, 3, func(int) { states = append(states, *loadState()) })

	assert.Equal(t, []time.Duration{time.Hour, 2 * time.Second, time.Hour}, got)
	assert.Equal(t, 2, calls.steps, "the lost reply must not move the clock")
	require.Len(t, states, 3)
	for i, st := range states {
		assert.True(t, st.Synced, "round %d", i+1)
		assert.Equal(t, "srv", st.Source, "round %d", i+1)
	}
	assert.Equal(t, states[0].LastSync, states[1].LastSync, "a lost reply is not a synchronization")
}

// VALIDATES: RFC 5905 Section 13.2 after a server goes silent: the burst, 24
// polls 16 seconds apart, then a doubling wait up to the interval. The status
// stops being synchronized at the end of the burst, when the reach register is
// empty.
// PREVENTS: a 16 second poll of a dead server that never ends.
func TestLongSilenceBacksOffToTheInterval(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600})
	queries := 0
	ntpQueryFn = func(string) (*ntp.Response, error) {
		queries++
		if queries == 1 {
			return validNTPResponse(5 * time.Millisecond), nil
		}
		return nil, errTestUnreachable
	}

	want := []time.Duration{time.Hour}
	want = append(want, repeatWait(2*time.Second, 7)...)
	want = append(want, repeatWait(16*time.Second, 24)...)
	for wait := 32 * time.Second; wait < time.Hour; wait *= 2 {
		want = append(want, wait)
	}
	want = append(want, time.Hour, time.Hour)

	var synced []bool
	got := runWaits(w, len(want), func(int) { synced = append(synced, loadState().Synced) })

	assert.Equal(t, want, got)
	require.Len(t, synced, len(want))
	for i := range synced {
		assert.Equal(t, i < 8, synced[i], "after %d silent rounds", i)
	}
}

// VALIDATES: before the first synchronization the back-off ends at 256 seconds,
// or at the interval when that is shorter.
// PREVENTS: a router that came up before its uplink keeping a wrong clock for an
// hour after the uplink works.
func TestBackOffIsShortBeforeTheFirstSynchronization(t *testing.T) {
	for _, tc := range []struct {
		interval int
		tail     []time.Duration
	}{
		{3600, []time.Duration{32 * time.Second, 64 * time.Second, 128 * time.Second, 256 * time.Second, 256 * time.Second, 256 * time.Second}},
		{60, []time.Duration{32 * time.Second, 60 * time.Second, 60 * time.Second}},
	} {
		w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: tc.interval})
		answerFrom(nil)
		want := append(repeatWait(2*time.Second, 7), repeatWait(16*time.Second, 24)...)
		want = append(want, tc.tail...)
		assert.Equal(t, want, runWaits(w, len(want), nil), "interval %d", tc.interval)
	}
}

// VALIDATES: servers DHCP brings after the burst was used are asked at once and
// get a burst of their own.
// PREVENTS: a router that waited long for its lease asking its first real
// servers only every 16 seconds, or after a back-off.
func TestNewServersGetTheirOwnBurst(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{IntervalSec: 3600})
	answerFrom(nil)
	learn(w, "old")

	const before = 9
	want := append(repeatWait(2*time.Second, 7), repeatWait(16*time.Second, before-7)...)
	want = append(want, repeatWait(2*time.Second, 7)...)
	want = append(want, 16*time.Second)

	got := runWaits(w, len(want), func(count int) {
		if count == before {
			learn(w, "new")
			hold(t, w) // only the signal can end this wait
		}
	})
	assert.Equal(t, want, got)
}

// VALIDATES: before the first synchronization a new lease makes Ze ask its
// configured servers again, 16 seconds after the last query and with a new
// burst.
// PREVENTS: a router with configured servers sitting out its back-off after the
// uplink came up.
func TestNewLeaseAsksConfiguredServersAgain(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600})
	answerFrom(nil)

	const before = 9
	want := append(repeatWait(2*time.Second, 7), repeatWait(16*time.Second, before-7)...)
	want = append(want, 16*time.Second)
	want = append(want, repeatWait(2*time.Second, 7)...)
	want = append(want, 16*time.Second)

	got := runWaits(w, len(want), func(count int) {
		if count == before {
			w.session.learned.record(leaseUnit{name: "eth0", unit: "0"}, nil, true)
			hold(t, w)
		}
	})
	assert.Equal(t, want, got)
}

// VALIDATES: a burst for a silent server skips a server that sent a kiss code,
// and asks it again once the burst has ended.
// PREVENTS: Ze querying a server that said RATE every two seconds because
// another server is down.
func TestBurstSkipsAServerThatRefused(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"silent", "rate"}, IntervalSec: 3600})
	asked := map[string]int{}
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		asked[addr]++
		if addr == "rate" {
			return kissReply(), nil
		}
		return nil, errTestUnreachable
	}

	want := append(repeatWait(2*time.Second, 7), 16*time.Second)
	var askedInBurst map[string]int
	got := runWaits(w, len(want), func(count int) {
		if count == len(want) {
			askedInBurst = map[string]int{"silent": asked["silent"], "rate": asked["rate"]}
		}
	})
	assert.Equal(t, want, got)
	assert.Equal(t, map[string]int{"silent": 8, "rate": 1}, askedInBurst)

	// The worker has stopped, so the next round runs on one with the same state.
	w.stop = make(chan struct{})
	require.False(t, w.doSync(loggerPtr.Load()))
	assert.Equal(t, 2, asked["rate"], "the refusing server must be asked again after the burst")
}

// VALIDATES: RFC 5905 Section 7.4 with a silent server beside the one that says
// RATE: each RATE doubles the wait of that server, whatever the round schedule
// does, up to 36 hours.
// PREVENTS: a silent server holding the rounds at 16 seconds and Ze asking the
// server that said RATE in each of them.
func TestRateLengthensTheWaitOfThatServerAlone(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"silent", "rate"}, IntervalSec: 3600})
	var rateAt []time.Time
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		if addr == "rate" {
			rateAt = append(rateAt, w.clock.Now())
			return kissReply(), nil
		}
		return nil, errTestUnreachable
	}
	runWaits(w, 2000, nil) // about six days at one round each 256 seconds

	require.Greater(t, len(rateAt), 14)
	hold := 16 * time.Second
	for i := 1; i < len(rateAt); i++ {
		assert.GreaterOrEqual(t, rateAt[i].Sub(rateAt[i-1]), hold, "query %d", i+1)
		assert.Less(t, rateAt[i].Sub(rateAt[i-1]), hold+5*time.Minute, "query %d", i+1)
		hold = min(2*hold, 36*time.Hour+24*time.Minute+32*time.Second)
	}
}

// VALIDATES: RFC 5905 Section 7.4 with a good server beside one that says RATE to
// every query: the wait of that server doubles at once, from the interval the good
// server keeps.
// PREVENTS: a server that has given no time being asked every hour through eight
// RATEs, because its own wait starts at 16 seconds.
func TestRateSlowsAServerBesideAGoodOne(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"good", "rate"}, IntervalSec: 3600})
	var rateAt []time.Time
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		if addr == "rate" {
			rateAt = append(rateAt, w.clock.Now())
			return kissReply(), nil
		}
		return validNTPResponse(5 * time.Millisecond), nil
	}
	assert.Equal(t, repeatWait(time.Hour, 8), runWaits(w, 8, nil), "the good server keeps its interval")

	var gaps []time.Duration
	for i := 1; i < len(rateAt); i++ {
		gaps = append(gaps, rateAt[i].Sub(rateAt[i-1]))
	}
	assert.Equal(t, []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour}, gaps)
}

// VALIDATES: the status rests on the server the clock was set from. While that
// server is only silent, another server that refuses changes nothing. When that
// server refuses, the status stops being synchronized at once.
// PREVENTS: a kiss code from one server hiding a good one, and a "synced" that
// rests on a server whose replies Ze does not use.
func TestStatusRestsOnTheServerTheClockWasSetFrom(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"good", "rate"}, IntervalSec: 3600})
	answerFrom(map[string]*ntp.Response{"good": validNTPResponse(5 * time.Millisecond), "rate": kissReply()})
	require.True(t, w.doSync(loggerPtr.Load()))

	answerFrom(map[string]*ntp.Response{"rate": kissReply()})
	require.False(t, w.doSync(loggerPtr.Load()))
	assert.True(t, loadState().Synced)
	assert.Equal(t, "good", loadState().Source)

	answerFrom(map[string]*ntp.Response{"good": kissReply(), "rate": kissReply()})
	require.False(t, w.doSync(loggerPtr.Load()))
	assert.False(t, loadState().Synced)
	assert.Empty(t, loadState().Source)
}

// VALIDATES: a server that replies and does not help gets no burst. The wait
// starts at 16 seconds and doubles, and after a synchronization it does not get
// shorter than the interval. Only a kiss code makes it longer than the interval.
// PREVENTS: Ze asking a server more often because that server said RATE.
func TestReplyThatDoesNotHelpGetsNoBurst(t *testing.T) {
	doubling := []time.Duration{16 * time.Second, 32 * time.Second, 64 * time.Second, 128 * time.Second}
	for _, tc := range []struct {
		name   string
		reply  *ntp.Response
		synced []time.Duration // the waits after a synchronization, its own first
	}{
		{"kiss code", kissReply(), []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour}},
		{"offset above max-step", validNTPResponse(2 * time.Hour), repeatWait(time.Hour, 3)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, calls := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600, MaxStepSec: 3600})
			answerFrom(map[string]*ntp.Response{"srv": tc.reply})
			assert.Equal(t, doubling, runWaits(w, len(doubling), nil))
			assert.Equal(t, clockCalls{}, *calls)
		})
		t.Run(tc.name+" after a synchronization", func(t *testing.T) {
			w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600, MaxStepSec: 3600})
			answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(5 * time.Second)})
			got := runWaits(w, 3, func(int) {
				answerFrom(map[string]*ntp.Response{"srv": tc.reply})
			})
			assert.Equal(t, tc.synced, got)
			assert.False(t, loadState().Synced)
		})
	}
}

// VALIDATES: a slew the kernel refuses becomes one step, and the round is a
// synchronization.
// PREVENTS: a kernel that refuses adjtimex leaving the clock uncorrected.
func TestRefusedSlewBecomesAStep(t *testing.T) {
	w, calls := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}, IntervalSec: 3600, SlewThresholdMs: 128})
	slewClockFn = func(time.Duration) error { return errors.New("test: adjtimex refused") }
	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(5 * time.Millisecond)})

	require.True(t, w.doSync(loggerPtr.Load()))
	assert.Equal(t, 1, calls.steps)
	assert.True(t, loadState().Synced)
	assert.Equal(t, time.Hour, w.poll.wait)
}
