// VALIDATES: acceptReply refuses each reply Ze must not take a time from, and
// names the reason. Each case starts from a good reply and changes one thing.
// PREVENTS: a kiss-o'-death packet judged by its timestamp, which RFC 5905
// Section 7.4 says must not be relied upon, and a reply the client refuses
// being trusted by the doctor.

package ntp

import (
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAcceptReply(t *testing.T) {
	yearZero := func(r *ntp.Response) { r.Time = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC) }
	// exchange sets the four times of a query Ze sent at testNow and got its reply
	// for two seconds later. The server received it and replied at these times.
	exchange := func(received, sent time.Time) func(*ntp.Response) {
		return func(r *ntp.Response) {
			r.Timestamps = ntp.ProtocolTimestamps{
				ClientXmit: testNow, ServerRecv: received, ServerXmit: sent, ClientRecv: testNow.Add(2 * time.Second),
			}
		}
	}
	// The client reads an empty timestamp as the start of NTP era 1.
	emptyTimestamp := time.Date(2036, time.February, 7, 6, 28, 16, 0, time.UTC)
	serverClock := testNow.Add(3 * time.Hour)
	disagree := errServerTimesDisagree.Error()
	cases := []struct {
		name   string
		change func(*ntp.Response)
		want   string // empty when the reply is accepted
	}{
		{"good", func(*ntp.Response) {}, ""},
		{"a server that held the query", exchange(serverClock, serverClock.Add(2*time.Second)), ""},
		// The query refuses this one before acceptReply sees it.
		{"a reply sent just before the query arrived", exchange(serverClock, serverClock.Add(-time.Millisecond)), ""},
		{"empty receive time", exchange(emptyTimestamp, serverClock), disagree},
		{"a reply sent long after the wait", exchange(serverClock, serverClock.Add(time.Hour)), disagree},
		{"a reply sent before the query arrived", exchange(serverClock, serverClock.Add(-2*time.Second)), disagree},
		{"leap alarm", func(r *ntp.Response) { r.Leap = ntp.LeapNotInSync }, lastErrorUnsynchronized},
		{"kiss code", func(r *ntp.Response) { r.Stratum, r.KissCode = 0, "RATE" }, ntp.ErrKissOfDeath.Error()},
		{"kiss code with an absurd time", func(r *ntp.Response) {
			r.Stratum, r.KissCode = 0, "RATE"
			yearZero(r)
		}, ntp.ErrKissOfDeath.Error()},
		{"stratum 16", func(r *ntp.Response) { r.Stratum = 16 }, ntp.ErrInvalidStratum.Error()},
		{"year 1900", yearZero, "absurd timestamp year 1900"},
		{"year 2019", func(r *ntp.Response) { r.Time = time.Date(2019, 6, 1, 0, 0, 0, 0, time.UTC) }, "absurd timestamp year 2019"},
		{"year 2101", func(r *ntp.Response) { r.Time = time.Date(2101, 6, 1, 0, 0, 0, 0, time.UTC) }, "absurd timestamp year 2101"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := validNTPResponse(time.Millisecond)
			tc.change(resp)
			err := acceptReply(resp)
			if tc.want == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tc.want, err.Error())
		})
	}
}
