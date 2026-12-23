// VALIDATES: the sync worker discards the two server timestamps of a
// kiss-o'-death packet. Method: a real UDP server on loopback sends a reply whose
// receive and transmit timestamps are both ten minutes ahead. The two cases send
// the same bytes but for the stratum, which is what makes one a kiss-o'-death.
// PREVENTS: a kiss-o'-death packet moving the clock, and a client that passes
// this test because it refuses every reply.

package ntp

import (
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// RFC 5905 Section 7.4: "The Receive Timestamp and the Transmit Timestamp (set by the server)
// are undefined when in a KoD packet and MUST NOT be relied upon to
// have valid values and MUST be discarded."
//
// RFC requirement: RFC5905-7.4-5 positive -- in one round of the sync worker, a
// stratum 0 reply with kiss code RATE whose Receive and Transmit Timestamps are
// ten minutes ahead neither steps nor slews the clock, and no offset is recorded
// for the server.
//
// RFC requirement: RFC5905-7.4-5 negative -- the same reply with stratum 2, which
// is not a kiss-o'-death, steps the clock once, to within 30 seconds of ten
// minutes ahead.
func TestKissOfDeathTimestampsDoNotMoveTheClock(t *testing.T) {
	const ahead = 10 * time.Minute
	for _, tc := range []struct {
		name    string
		stratum byte
		used    bool
	}{
		{"stratum 0 is a kiss-o'-death", 0, false},
		{"stratum 2 is a time", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := serveNTP(t, ahead, func(reply []byte) {
				reply[1] = tc.stratum
				copy(reply[12:16], "RATE")
			})
			w, calls := newRoundWorker(t, ntpConfig{
				Servers: []string{addr}, IntervalSec: 3600, MaxStepSec: 3600, SlewThresholdMs: 128,
			})
			var steps []time.Time
			setClockFn = func(to time.Time) error { steps = append(steps, to); return nil }

			assert.Equal(t, tc.used, w.doSync(loggerPtr.Load()))
			assert.Zero(t, calls.slews)
			st := loadState()
			require.NotNil(t, st)
			assert.Equal(t, tc.used, st.Synced)
			require.Len(t, st.Servers, 1)

			if !tc.used {
				assert.Empty(t, steps, "a kiss-o'-death timestamp moved the clock")
				assert.Equal(t, ntp.ErrKissOfDeath.Error(), st.Servers[0].LastError)
				assert.Zero(t, st.Servers[0].Offset)
				return
			}
			require.Len(t, steps, 1)
			assert.WithinDuration(t, testNow.Add(ahead), steps[0], 30*time.Second)
			assert.Empty(t, st.Servers[0].LastError)
		})
	}
}

// VALIDATES: a RATE whose two server times no clock could give is a RATE: the
// server is named as refusing, it gets no burst and its own wait begins. The same
// packet with stratum 2 has no usable time, and Ze treats it as a lost reply.
// PREVENTS: Ze answering a server that asked for fewer queries with eight queries
// two seconds apart, because it judged the times before the kiss code.
func TestRateWithUnusableTimesIsNotSilence(t *testing.T) {
	empty := func(reply []byte) { clear(reply[32:48]) }
	backwards := func(reply []byte) { putNTPTime(reply[32:40], time.Now().Add(time.Minute)) }
	for _, tc := range []struct {
		name    string
		stratum byte
		times   func(reply []byte)
		want    error
		wait    time.Duration
	}{
		{"RATE with empty times", 0, empty, ntp.ErrKissOfDeath, pollIntervalMin},
		{"RATE sent before it was received", 0, backwards, ntp.ErrKissOfDeath, pollIntervalMin},
		{"time with empty times", 2, empty, ntp.ErrInvalidTransmitTime, burstInterval},
		{"time sent before it was received", 2, backwards, ntp.ErrServerTickedBackwards, burstInterval},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := serveNTP(t, 0, func(reply []byte) {
				reply[1] = tc.stratum
				copy(reply[12:16], "RATE")
				tc.times(reply)
			})
			w, calls := newRoundWorker(t, ntpConfig{Servers: []string{addr}, IntervalSec: 3600})
			require.False(t, w.doSync(loggerPtr.Load()))
			assert.Equal(t, clockCalls{}, *calls)
			servers := loadState().Servers
			require.Len(t, servers, 1)
			assert.Equal(t, tc.want.Error(), servers[0].LastError)
			assert.Equal(t, tc.wait, w.poll.wait)
			assert.Equal(t, tc.stratum == 0, w.session.pace.isSlowed(addr))
		})
	}
}
