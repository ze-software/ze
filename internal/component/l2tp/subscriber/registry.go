// Design: docs/architecture/l2tp/subscriber-session-model.md -- session registry

package subscriber

import "sync"

// Registry stores live subscriber sessions. Transports retain negotiated
// addresses during configuration, mark completed sessions active, and remove
// them when the network lifetime ends. Show handlers and telemetry read it.
type Registry struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

func NewRegistry() *Registry {
	return &Registry{
		sessions: make(map[string]*Session),
	}
}

// Add stores a copy of s under s.ID, replacing the entry a transport rebuilt
// from Get. An entry that already holds an activation time keeps it whatever
// the copy carries: ActivatedAt is the session's first activation, and a
// repeated session-up, a renegotiation or a copy built before the session was
// active MUST NOT restart the duration `show subscriber` reports.
//
// AcctSessionID is never taken from the copy: the stored entry keeps its own,
// and a new entry holds none. SetAcctSessionID is its only writer, so a
// transport's Get, modify, Add over a copy read before the accountant recorded
// the id, or before it cleared one, can neither drop the id nor bring a
// cleared one back. Safe for concurrent use.
func (r *Registry) Add(s *Session) {
	cp := *s
	cp.AcctSessionID = ""
	r.mu.Lock()
	if stored, ok := r.sessions[s.ID]; ok {
		if !stored.ActivatedAt.IsZero() {
			cp.ActivatedAt = stored.ActivatedAt
		}
		cp.AcctSessionID = stored.AcctSessionID
	}
	r.sessions[s.ID] = &cp
	r.mu.Unlock()
}

// SetAcctSessionID records the Acct-Session-Id the RADIUS accountant issued
// for the session id names, the value a RADIUS server holds and names in a
// CoA-Request or Disconnect-Request; an empty acctSessionID clears a recorded
// one. It answers false, and records nothing, when the registry holds no
// session under id: an entry the transport already removed MUST NOT be
// recreated, so an id never outlives its session here. It is the only writer
// of AcctSessionID. Safe for concurrent use.
func (r *Registry) SetAcctSessionID(id, acctSessionID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored, ok := r.sessions[id]
	if !ok {
		return false
	}
	stored.AcctSessionID = acctSessionID
	return true
}

func (r *Registry) Remove(id string) {
	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// Get answers a copy of the session stored under id. The copy is taken under
// the lock: SetAcctSessionID writes a stored entry in place, so a copy made
// after the lock is released races with it. Safe for concurrent use.
func (r *Registry) Get(id string) (Session, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.sessions[id]
	if !ok {
		return Session{}, false
	}
	return *s, true
}

func (r *Registry) All() []Session {
	r.mu.RLock()
	out := make([]Session, 0, len(r.sessions))
	for _, s := range r.sessions {
		out = append(out, *s)
	}
	r.mu.RUnlock()
	return out
}

type SessionCounts struct {
	Total int
	PPPoE int
	L2TP  int
}

func (r *Registry) Count() SessionCounts {
	r.mu.RLock()
	var c SessionCounts
	c.Total = len(r.sessions)
	for _, s := range r.sessions {
		switch s.AccessType {
		case AccessPPPoE:
			c.PPPoE++
		case AccessL2TP:
			c.L2TP++
		default:
			// Access types are open registry inputs; unknown types count only toward Total.
		}
	}
	r.mu.RUnlock()
	return c
}

func (r *Registry) ByAccessType(t AccessType) []Session {
	r.mu.RLock()
	var out []Session
	for _, s := range r.sessions {
		if s.AccessType == t {
			out = append(out, *s)
		}
	}
	r.mu.RUnlock()
	return out
}

func (r *Registry) LookupByAcctSessionID(acctID string) (Session, bool) {
	if acctID == "" {
		return Session{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.sessions {
		if s.AcctSessionID == acctID {
			return *s, true
		}
	}
	return Session{}, false
}
