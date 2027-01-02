// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: limit.go -- the connections one listener holds open at once

package sourceaccess

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// loginGrace is how long a connection keeps its login slot against a new one
	// when no source holds more slots than the others.
	loginGrace = 2 * time.Second
	// loginWaitersMax is how many connections may wait for a login slot.
	loginWaitersMax = 256
	// loginWaitersPerSourceMax is how many waiting connections one source may hold.
	loginWaitersPerSourceMax = 32
	// loginWait is how long one waits.
	loginWait = 10 * time.Second
)

// LoginSlots bounds the connections of one listener that have not logged in yet.
// When every slot is held, a new connection takes one from the source that holds
// the most, or from the connection that has held one for longest, so a host that
// connects and stays silent keeps nobody else out. Safe for concurrent use.
type LoginSlots struct {
	max int
	now func() time.Time

	mu              sync.Mutex
	held            []*loginSlot // oldest first
	waiting         int
	waitingBySource map[netip.Addr]int
	freed           chan struct{} // closed when a slot frees, then replaced
}

type loginSlot struct {
	source netip.Addr
	conn   net.Conn
	since  time.Time
}

// NewLoginSlots answers limit slots.
func NewLoginSlots(limit int) *LoginSlots {
	return &LoginSlots{max: limit, now: time.Now, freed: make(chan struct{})}
}

// Enter takes a slot for conn, and waits for one when it has to. full, when not nil,
// is called once if every slot was held. The caller MUST call leave when the login
// of conn ends, and it may call it more than once. Without a slot, ok is false and
// the caller MUST close conn.
//
// Enter closes the connection whose slot it takes. The login that runs on it then
// fails, and its leave does nothing.
func (s *LoginSlots) Enter(ctx context.Context, conn net.Conn, full func()) (leave func(), ok bool) {
	slot := &loginSlot{source: remoteAddr(conn), conn: conn}
	if s.take(slot) {
		return func() { s.leave(slot) }, true
	}
	if full != nil {
		full()
	}
	if s.evictFor(slot) {
		return func() { s.leave(slot) }, true
	}
	if !s.startWaiting(slot.source) {
		return nil, false
	}
	defer s.stopWaiting(slot.source)
	ctx, cancel := context.WithTimeout(ctx, loginWait)
	defer cancel()
	for {
		freed, retry := s.next()
		if s.evictFor(slot) {
			return func() { s.leave(slot) }, true
		}
		timer := time.NewTimer(retry)
		select {
		case <-freed:
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, false
		}
		timer.Stop()
	}
}

// Held answers how many slots are held.
func (s *LoginSlots) Held() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.held)
}

// Sources answers the addresses that hold a slot, each once, in order.
func (s *LoginSlots) Sources() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	sources := make([]string, 0, len(s.held))
	for _, slot := range s.held {
		sources = append(sources, slot.source.String())
	}
	slices.Sort(sources)
	return slices.Compact(sources)
}

func (s *LoginSlots) take(slot *loginSlot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.takeLocked(slot)
}

func (s *LoginSlots) takeLocked(slot *loginSlot) bool {
	if len(s.held) >= s.max {
		return false
	}
	slot.since = s.now()
	s.held = append(s.held, slot)
	return true
}

func (s *LoginSlots) startWaiting(source netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting >= loginWaitersMax {
		return false
	}
	if s.waitingBySource != nil && s.waitingBySource[source] >= loginWaitersPerSourceMax {
		return false
	}
	if s.waitingBySource == nil {
		s.waitingBySource = make(map[netip.Addr]int)
	}
	s.waiting++
	s.waitingBySource[source]++
	return true
}

func (s *LoginSlots) stopWaiting(source netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting--
	if n := s.waitingBySource[source] - 1; n <= 0 {
		delete(s.waitingBySource, source)
	} else {
		s.waitingBySource[source] = n
	}
}

// next answers the signal of the next free slot, and when the oldest slot passes
// loginGrace.
func (s *LoginSlots) next() (freed <-chan struct{}, retry time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	retry = loginGrace
	if len(s.held) != 0 {
		retry -= s.now().Sub(s.held[0].since)
	}
	return s.freed, max(retry, time.Millisecond)
}

// evictFor takes a slot for slot, from another connection when none is free.
func (s *LoginSlots) evictFor(slot *loginSlot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.takeLocked(slot) {
		return true
	}
	victim := s.victimLocked(slot.source)
	if victim < 0 {
		return false
	}
	s.held[victim].conn.Close() //nolint:errcheck,gosec // its login fails on the closed connection
	s.held = slices.Delete(s.held, victim, victim+1)
	return s.takeLocked(slot)
}

// victimLocked answers the index of the slot that a connection from source may take,
// or -1. A source that would still hold more slots than source after it loses one
// gives its oldest.
func (s *LoginSlots) victimLocked(source netip.Addr) int {
	counts := make(map[netip.Addr]int, len(s.held))
	for _, slot := range s.held {
		counts[slot.source]++
	}
	victim := -1
	most := counts[source] + 1
	for i, slot := range s.held {
		if counts[slot.source] > most {
			most = counts[slot.source]
			victim = i
		}
	}
	if victim >= 0 {
		return victim
	}
	if s.now().Sub(s.held[0].since) >= loginGrace {
		return 0
	}
	return -1
}

func (s *LoginSlots) leave(slot *loginSlot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.Index(s.held, slot)
	if at < 0 {
		return
	}
	s.held = slices.Delete(s.held, at, at+1)
	close(s.freed)
	s.freed = make(chan struct{})
}

// remoteAddr answers the address of conn's peer, or the zero address, which counts
// as one source, when it has none to read.
func remoteAddr(conn net.Conn) netip.Addr {
	peer, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}
	}
	return peer.Addr().Unmap()
}
