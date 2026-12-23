// Design: docs/features/interfaces.md -- which server replies the NTP client accepts
// Related: ntp.go -- doSync, which selects among the servers whose reply passed
// Related: doctor_clock_skew.go -- the doctor check that judges its reply here too

package ntp

import (
	"errors"
	"fmt"
	"time"

	"github.com/beevik/ntp"
)

// The years a reply may carry. A time outside them is a server fault, and
// max-step 0 would let it through to the clock.
const (
	replyYearMin = 2020
	replyYearMax = 2100
)

// serverTimesSlack is how much longer than Ze waited a server may say it held the
// request, because the two clocks run at slightly different rates. Half of the
// difference goes into the offset. It also applies to a transmit time before the
// receive time, but the query has refused such a reply already.
const serverTimesSlack = time.Second

// errServerTimesDisagree is the last-error of a server whose two times cannot
// both be right.
var errServerTimesDisagree = errors.New("the receive and transmit times of the server do not agree: its clock is broken, so its time is not used")

// serverTimesAgree reports whether the server can have received the request and
// sent the reply at the times it gives: it sends after it receives, and it holds
// the request no longer than Ze waited for the reply.
//
// The offset is computed from both times, so a server that leaves the receive
// time empty would move the clock by years while its transmit time is right. The
// client reads an empty time as the year 2036, so the year of the result does
// not show it.
//
// RFC 5905 Section 8: "delta = T(ABA) = (T4-T1) - (T3-T2)." A delay well below
// zero is one that no network and no clock drift explains.
func serverTimesAgree(times *ntp.ProtocolTimestamps) bool {
	held := times.ServerXmit.Sub(times.ServerRecv)
	if held < -serverTimesSlack {
		return false
	}
	waited := times.ClientRecv.Sub(times.ClientXmit)
	return held <= waited+serverTimesSlack
}

// acceptReply is the one decision on whether Ze uses the time in a reply. The
// sync worker and the clock-skew doctor check both ask it, so the doctor never
// trusts a reply the client refuses. nil means the time can be used.
//
// The query itself (beevik/ntp) has already refused a reply that is too short, one
// that is not in server mode, one whose transmit time is empty or earlier than its
// receive time, and one whose origin timestamp is not the value Ze sent. A
// kiss-o'-death is not refused for its times (kissTimes in query.go). What is left
// is the leap indicator, the stratum, the kiss code, the year, whether the two
// times of the server agree, and the dispersion and freshness that Validate reads.
//
// The order matters: a kiss-o'-death packet is refused before anything reads
// its time.
//
// RFC 5905 Section 7.4: "The Receive Timestamp and the Transmit Timestamp (set by the server)
// are undefined when in a KoD packet and MUST NOT be relied upon to
// have valid values and MUST be discarded."
func acceptReply(resp *ntp.Response) error {
	// RFC 5905 Section 7.3: the leap indicator alarm is checked before the
	// stratum, because an unsynchronized server also sends stratum 0.
	if serverUnsynchronized(resp) {
		return errServerUnsynchronized
	}
	if resp.IsKissOfDeath() {
		return ntp.ErrKissOfDeath
	}
	year := resp.Time.Year()
	if year < replyYearMin {
		return fmt.Errorf("absurd timestamp year %d", year)
	}
	if year > replyYearMax {
		return fmt.Errorf("absurd timestamp year %d", year)
	}
	if !serverTimesAgree(&resp.Timestamps) {
		return errServerTimesDisagree
	}
	return resp.Validate()
}
