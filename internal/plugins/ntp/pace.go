// Design: docs/guide/configuration.md -- NTP Client: when Ze may ask one server again
// Related: poll.go -- pollSchedule, which paces the rounds; serverPace holds one server back from them
// Related: session.go -- clientSession, which keeps it for the life of the process

package ntp

import (
	"slices"
	"time"

	"github.com/beevik/ntp"
)

// pollIntervalMax is the longest wait before Ze asks again a server that said
// RATE. It is longer than the largest interval the configuration takes, so the
// first RATE always lengthens the wait.
//
// RFC 5905 Section 7.2, Figure 6: "MAXPOLL   | 17    | maximum poll exponent (36 h)"
const pollIntervalMax = (1 << 17) * time.Second

// kissCodeRate is the kiss code of a server that wants fewer queries.
//
// RFC 5905 Section 7.4, Figure 13: "Rate exceeded. The server has temporarily denied access"
const kissCodeRate = "RATE"

// serverPace says when each server may be asked again. It outlives the workers,
// so neither a reload nor a new list of servers makes Ze ask a server too soon.
//
// Its times come from the worker's clock and keep their monotonic reading, so
// they stay right when Ze steps the system clock.
//
// NOT safe for concurrent use: the running worker owns it, and a worker is
// joined before the next one starts.
type serverPace struct {
	servers map[string]*pacedServer
}

// pacedServer is the pace of one server Ze has asked.
type pacedServer struct {
	last      time.Time     // when Ze last stopped waiting for its reply
	interval  time.Duration // its polling interval; zero until it gave a time or said RATE
	slowed    bool          // it said RATE, and has given no usable time since
	notBefore time.Time     // Ze asks it nothing before this
}

func newServerPace() *serverPace {
	return &serverPace{servers: map[string]*pacedServer{}}
}

// remaining returns how long the server must still be left alone. It is zero or
// less when the server may be asked now.
func (p *serverPace) remaining(address string, now time.Time) time.Duration {
	s, ok := p.servers[address]
	// refuse-by-default: guards due -- a server Ze never asked has no wait, so it is due now
	if !ok {
		return 0
	}
	return s.notBefore.Sub(now)
}

// due reports whether the server may be asked now.
func (p *serverPace) due(address string, now time.Time) bool {
	return p.remaining(address, now) <= 0
}

// untilDue returns how long it takes until one of the servers may be asked. It
// is zero when one may be asked now, and when there is none.
func (p *serverPace) untilDue(addresses []string, now time.Time) time.Duration {
	if len(addresses) == 0 {
		return 0
	}
	first := pollIntervalMax
	for _, address := range addresses {
		first = min(first, p.remaining(address, now))
	}
	return max(first, 0)
}

// isSlowed reports whether the server said RATE and has given no usable time
// since.
func (p *serverPace) isSlowed(address string) bool {
	s, ok := p.servers[address]
	return ok && s.slowed
}

// asked returns the entry of a server Ze has just asked.
func (p *serverPace) asked(address string, now time.Time) *pacedServer {
	s, ok := p.servers[address]
	if !ok {
		s = &pacedServer{}
		p.servers[address] = s
	}
	s.last = now
	return s
}

// answered records a reply Ze can use. The server is asked every interval again.
func (p *serverPace) answered(address string, now time.Time, interval time.Duration) {
	s := p.asked(address, now)
	s.interval = interval
	s.slowed = false
}

// unanswered records a query that gave neither a usable time nor a RATE. A
// server that said RATE before keeps its longer interval: silence does not
// withdraw it.
func (p *serverPace) unanswered(address string, now time.Time) {
	s := p.asked(address, now)
	if s.slowed {
		s.notBefore = now.Add(s.interval)
	}
}

// rateExceeded records a RATE. Each one doubles the polling interval of that
// server up to pollIntervalMax, whatever the other servers do.
//
// lastWait is the wait before the round that asked the server. It is the interval
// Ze really used when it is the longer one: while another server keeps the clock
// right, the rounds are far apart, and twice a short interval of this server would
// change nothing.
//
// RFC 5905 Section 7.4: "For kiss code RATE, the client MUST immediately reduce its
// polling interval to that server and continue to reduce it each
// time it receives a RATE kiss code."
//
// Verified erratum 3007 corrects "reduce" to "increase" in this sentence.
func (p *serverPace) rateExceeded(address string, now time.Time, lastWait time.Duration) {
	s := p.asked(address, now)
	s.interval = min(max(2*max(s.interval, lastWait), pollIntervalMin), pollIntervalMax)
	s.slowed = true
	s.notBefore = now.Add(s.interval)
}

// earliest returns the first moment at which a round that is not on the schedule
// may ask the server.
func (s *pacedServer) earliest() time.Time {
	spaced := s.last.Add(pollIntervalMin)
	if spaced.After(s.notBefore) {
		return spaced
	}
	return s.notBefore
}

// spaceNextRound keeps a round that is not on the schedule, such as the first one
// after a reload, from asking a server again within pollIntervalMin.
func (p *serverPace) spaceNextRound() {
	for _, s := range p.servers {
		s.notBefore = s.earliest()
	}
}

// forget drops each server that is not in addresses, once it could be asked
// again. A server that leaves the list and comes back sooner is still left alone.
func (p *serverPace) forget(addresses []string, now time.Time) {
	for address, s := range p.servers {
		if slices.Contains(addresses, address) {
			continue
		}
		if s.earliest().After(now) {
			continue
		}
		delete(p.servers, address)
	}
}

// isRateKiss reports a kiss-o'-death that asks for fewer queries.
func isRateKiss(resp *ntp.Response) bool {
	if !resp.IsKissOfDeath() {
		return false
	}
	return resp.KissCode == kissCodeRate
}
