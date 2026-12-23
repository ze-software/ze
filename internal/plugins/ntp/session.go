// Design: docs/guide/configuration.md -- NTP Client: what a configuration reload keeps
// Related: learned.go -- the servers DHCP named
// Related: pace.go -- when each server may be asked again
// Related: register.go -- runNTPPlugin, which holds the session

package ntp

import (
	"sync/atomic"
	"time"
)

// clientSession is what the NTP client knows for the life of the plugin. Each
// reload that touches the environment block replaces the worker, and the session
// goes to the next one.
type clientSession struct {
	learned *learnedServers

	// pace belongs to the running worker.
	pace *serverPace

	// synchronized is true once a server corrected the clock.
	synchronized atomic.Bool

	// lastSync is when the clock was last adjusted from a server, zero before the
	// first time. It belongs to the running worker.
	lastSync time.Time

	// trusted is the newest time Ze has reason to trust, or nil. The worker writes
	// it, and a stop reads it while the worker can still run.
	trusted atomic.Pointer[trustedTime]

	// restoreDue asks the worker to restore the saved time. The plugin sets it
	// for the worker of its first configuration, before that worker starts, and
	// the worker clears it.
	restoreDue bool

	// resumed is true once the session took lastEnded, and so owes it back.
	resumed bool
}

func newClientSession() *clientSession {
	return &clientSession{learned: newLearnedServers(), pace: newServerPace()}
}

// trustedTime is a time that came from the store or from a server. The system
// clock is no source for one: without a hardware clock it can start at any time,
// and somebody can set it wrong after a synchronization.
type trustedTime struct {
	value   time.Time
	reading time.Time // what the worker's clock read at that moment
}

// trust records value as the right time at the moment the worker's clock read
// reading. The caller MUST pass reading as the clock gave it: a conversion such as
// UTC drops its monotonic part.
func (s *clientSession) trust(value, reading time.Time) {
	s.trusted.Store(&trustedTime{value: value, reading: reading})
}

// trustedNow carries the trusted time forward to now, a reading of the worker's
// clock. It returns false when Ze has no time it can trust.
//
// Both readings hold a monotonic part, so a change of the system clock in between
// does not count. On Linux that part is CLOCK_MONOTONIC, which stands still while
// the machine is suspended: the result is too early after a suspend. Otherwise it
// is off by at most the last slew and the drift of the local clock. The slew
// counts because value has the whole offset at once, and the kernel then runs
// CLOCK_MONOTONIC faster or slower until it has corrected the clock.
func (s *clientSession) trustedNow(now time.Time) (time.Time, bool) {
	trusted := s.trusted.Load()
	if trusted == nil {
		return time.Time{}, false
	}
	return trusted.value.Add(now.Sub(trusted.reading)), true
}

// clientStarted is true once an NTP worker of this process has reached the point
// where it can restore the saved time. A commit can remove the ntp block, and a
// later one can add it again, which runs a new plugin in the same daemon: the
// clock has kept running in between, so that plugin restores nothing.
var clientStarted atomic.Bool

// takeRestore reports whether this worker must restore the saved time. Only the
// first worker of the process gets true, and only when the plugin asked for it.
func (s *clientSession) takeRestore() bool {
	first := !clientStarted.Swap(true)
	due := s.restoreDue
	s.restoreDue = false
	return first && due
}

// endedClient is what an NTP plugin that ended leaves to the next one in the same
// process. It holds one small entry for each server the ended plugin asked.
type endedClient struct {
	pace    *serverPace
	trusted *trustedTime
}

// lastEnded holds it between the two. A plugin takes it when it handles its first
// configuration, and leaves its own when it ends. A plugin that ends before that,
// such as one whose registration Ze refused, does not touch it. A plugin that runs
// in a process of its own leaves nothing.
var lastEnded atomic.Pointer[endedClient]

// resume takes what the plugin that ended before this one left. A server that said
// RATE is still left alone when a commit removed the ntp block and a later one
// added it again. The learned servers are not kept, because nobody read the DHCP
// events in between.
//
// The caller MUST NOT call it before Ze accepted the plugin's registration (Stage
// 1), because it empties lastEnded, and MUST call it before the first worker starts.
// Only the first call does anything. NOT safe for concurrent use.
func (s *clientSession) resume() {
	if s.resumed {
		return
	}
	s.resumed = true
	ended := lastEnded.Swap(nil)
	if ended == nil {
		return
	}
	s.pace = ended.pace
	s.trusted.Store(ended.trusted)
}

// end leaves the session to the next plugin. A session that never resumed has
// nothing to leave, and what an earlier plugin left stays in lastEnded. The caller
// MUST have joined every worker that used it. NOT safe for concurrent use.
func (s *clientSession) end() {
	if !s.resumed {
		return
	}
	lastEnded.Store(&endedClient{pace: s.pace, trusted: s.trusted.Load()})
}
