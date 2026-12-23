// Design: docs/guide/command-catalogue.md -- NTP diagnostics state

package ntp

import (
	"sync/atomic"
	"time"
)

// serverState holds per-server NTP query results.
type serverState struct {
	Address        string        `json:"address"`
	Offset         time.Duration `json:"offset"`
	RTT            time.Duration `json:"rtt"`
	Stratum        uint8         `json:"stratum"`
	RootDelay      time.Duration `json:"root-delay"`
	RootDispersion time.Duration `json:"root-dispersion"`
	Reach          uint8         `json:"reach"`
	LastQuery      time.Time     `json:"last-query"`
	LastSuccess    time.Time     `json:"last-success"`
	LastError      string        `json:"last-error"`

	// refused is true from a reply Ze could not use until one it can use. Such a
	// server is reachable, or asked Ze to slow down, so a burst skips it. A lost
	// reply does not clear it.
	refused bool

	// reading is what the worker's clock read at the moment Offset is for: when
	// the reply arrived, and later the end of the round (readAt).
	reading time.Time
}

// readAt turns Offset into the correction the clock needs at now, a later reading
// of the same clock. The right time at now is the old reading, plus the old
// offset, plus the monotonic time since. A step of the system clock in between
// therefore becomes a part of Offset. The caller MUST have set reading.
//
// On Linux the monotonic time stands still while the machine is suspended, so a
// suspend in between looks like a step, and the result is too early by that long.
func (s *serverState) readAt(now time.Time) {
	right := s.reading.Add(s.Offset + now.Sub(s.reading))
	// Round(0) drops the monotonic parts, so Sub compares what the two times say.
	s.Offset = right.Round(0).Sub(now.Round(0))
	s.reading = now
}

// syncState is a snapshot of the NTP subsystem state, published atomically
// by the sync worker and read by show handlers without locking.
type syncState struct {
	Enabled      bool          `json:"enabled"`
	Synced       bool          `json:"synced"`
	Source       string        `json:"source"`
	Offset       time.Duration `json:"offset"`
	Stratum      uint8         `json:"stratum"`
	PollInterval int           `json:"poll-interval"`
	LastSync     time.Time     `json:"last-sync"`
	Servers      []serverState `json:"servers"`
}

// globalState is the package-level sync state, written by the sync worker
// and read by show RPC handlers. The pointer swap is atomic; readers get
// a consistent snapshot without blocking the writer.
var globalState atomic.Pointer[syncState]

// loadState returns the current sync state snapshot (nil if NTP has not started).
func loadState() *syncState {
	return globalState.Load()
}

// storeState publishes a new sync state snapshot.
func storeState(s *syncState) {
	globalState.Store(s)
}

// reachShift updates the reach register: shift left, set bit 0 if success.
//
// RFC 5905 Section 9.2: "The register is shifted left by one bit when a packet
// is sent and the rightmost bit is set to zero.  As valid packets arrive, the
// rightmost bit is set to one."
func reachShift(reach uint8, success bool) uint8 {
	reach <<= 1
	if success {
		reach |= 1
	}
	return reach
}

// selectBestServer picks the best server from the state: one that answered its
// last query, lowest stratum, smallest absolute offset as tiebreaker. Returns
// nil if none did.
//
// The rightmost bit of the reach register is the last query. A server whose
// older bits are set is reachable in RFC terms, but its offset was measured
// before the clock was last adjusted, so it is not a candidate.
func selectBestServer(servers []serverState) *serverState {
	var best *serverState
	for i := range servers {
		s := &servers[i]
		if s.Reach&1 == 0 {
			continue
		}
		if best == nil {
			best = s
			continue
		}
		if s.Stratum < best.Stratum {
			best = s
			continue
		}
		if s.Stratum == best.Stratum && absDuration(s.Offset) < absDuration(best.Offset) {
			best = s
		}
	}
	return best
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
