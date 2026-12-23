// Design: docs/guide/configuration.md -- NTP Client: how often Ze asks its servers
// Related: ntp.go -- syncWorker, which reports each round and waits what this says
// Related: pace.go -- serverPace, which can hold one server back for longer

package ntp

import "time"

// pollIntervalMin is the shortest wait between two rounds outside a burst.
//
// RFC 5905 Section 7.2, Figure 6: "MINPOLL   | 4     | minimum poll exponent (16 s)"
const pollIntervalMin = 16 * time.Second

// unsyncedWaitMax is the longest back-off before the first synchronization, when
// it is shorter than the interval. Until then the clock can be wrong by any
// amount, so a router that came up before its uplink must not wait an hour for
// its next query.
//
// RFC 5905 Section 5: "In NTPv4, tau ranges from 4 (16 s) to 17 (36 h)."
//
// The RFC sets no other value for this case, so any power of two in that range
// is allowed. This one is Ze's choice: 256 s is the fourth doubling of 16 s. A
// router that finds its uplink again asks within about four minutes, and a
// server that is gone for good gets one packet in that time.
const unsyncedWaitMax = 256 * time.Second

// The burst Ze sends when a server does not reply. At startup it lets a router
// without a battery-backed clock synchronize within seconds. Later it finds out
// quickly whether a server is gone or one packet was lost.
//
// When to send it is Ze's own choice. The two flags of RFC 5905 Section 13.2 send
// a burst in other cases: IBURST to a server that has been unreachable, and BURST
// to a reachable one at each poll. Ze starts one at the first lost reply, while
// the reach register of the server can still hold older replies.
//
// The count and the spacing are those of the RFC, so the rate is one it allows
// towards a reachable server and, by Appendix A.5.7.1, towards an unreachable
// one.
//
// RFC 5905 Section 13.2: "If the BURST flag is lit and the server is reachable and a valid
// source of synchronization is available, the client sends a burst of
// BCOUNT (8) packets at each poll interval.  The interval between
// packets in the burst is two seconds."
const (
	burstRounds   = 8
	burstInterval = 2 * time.Second
)

// unreachPolls is how many rounds Ze spaces by pollIntervalMin before it backs
// off. It is UNREACH of RFC 5905 Section 13, Figure 29. The example code of
// Appendix A.5.7 uses 12.
const unreachPolls = 24

// pollSchedule decides how long the sync worker waits before its next round. One
// schedule serves every server, because one round asks all of them.
//
// Use newPollSchedule. Each round that asked a server reports one outcome:
// synced, silent or refused. A round with no server reports noServer. NOT safe
// for concurrent use: the worker goroutine owns it.
type pollSchedule struct {
	interval time.Duration // the configured interval
	wait     time.Duration // the wait before the next round; zero before the first
	burst    int           // rounds of the burst already sent; 0 before it, burstRounds after it
	unreach  int           // silent rounds since the burst, up to unreachPolls
	settled  bool          // the clock was synchronized once, by this worker or an earlier one
}

func newPollSchedule(interval time.Duration) pollSchedule {
	return pollSchedule{interval: interval}
}

// inBurst reports whether the next round belongs to a burst that has begun.
func (p *pollSchedule) inBurst() bool {
	return p.burst > 0 && p.burst < burstRounds
}

// restart forgets the past rounds, so that the next silent round starts a burst.
func (p *pollSchedule) restart() {
	*p = pollSchedule{interval: p.interval, settled: p.settled}
}

// synced records a round that corrected the clock.
func (p *pollSchedule) synced() {
	p.settled = true
	p.restart()
	p.wait = p.interval
}

// noServer records a round that had no server to ask. It sent nothing, so it
// uses none of the burst.
func (p *pollSchedule) noServer() {
	p.wait = burstInterval
}

// silent records a round that no server helped and in which at least one server
// did not reply: first the burst, then the shortest poll interval, then the
// back-off.
//
// RFC 5905 Section 13.2: "unreach is
// incremented by one for each poll to the maximum UNREACH.  Thereafter
// for each poll hpoll is increased by one, which doubles the poll
// interval up to the maximum MAXPOLL determined by the poll_update()
// routine."
func (p *pollSchedule) silent() {
	if p.burst < burstRounds {
		p.burst++
	}
	if p.burst < burstRounds {
		p.wait = burstInterval
		return
	}
	if p.unreach < unreachPolls {
		p.unreach++
		p.wait = pollIntervalMin
		return
	}
	p.wait = p.longer()
}

// refused records a round in which servers replied and the clock was not
// corrected. The servers are reachable, so there is no burst, and the wait gets
// shorter neither than pollIntervalMin nor than the last one.
func (p *pollSchedule) refused() {
	p.burst = burstRounds
	p.wait = p.longer()
}

// longer returns twice the last wait, from pollIntervalMin to the longest wait:
// the interval, or unsyncedWaitMax before the first synchronization when that is
// shorter.
func (p *pollSchedule) longer() time.Duration {
	longest := p.interval
	if !p.settled {
		longest = min(longest, unsyncedWaitMax)
	}
	return max(pollIntervalMin, min(2*p.wait, longest))
}
