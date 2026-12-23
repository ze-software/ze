// Design: docs/architecture/plugin/rib-storage-design.md -- an aggregate is recomputed once for each purge or reselection
// Related: aggregate.go -- recomputeAggregateRule asks for a mark, and serves it
// Related: rib_bestchange.go -- electRoute hands a reselection the prefixes it elects

package rib

import (
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
)

// aggregateMarks records the aggregates whose recomputation waits, and the
// purges it waits for. A purge takes the routes of a source away and then elects
// the affected prefixes one at a time, so until it ends the set of contributors
// is incomplete: an aggregate computed from it can be withdrawn although a
// contributor is about to be elected from another peer.
//
// While a purge runs, every goroutine marks an aggregate where it would have
// recomputed it. The last purge to end recomputes each marked one once.
//
// mu is a leaf lock: no other lock is taken under it, so a purge can begin with
// peerMu held. Safe for concurrent use.
type aggregateMarks struct {
	mu     sync.Mutex
	purges int
	// begun counts the purges that ever began. A recomputation compares it
	// before and after it reads the contributors.
	begun  uint64
	marked map[netip.Prefix]struct{}
}

// purgeBegan notes that a purge is about to take routes away.
func (m *aggregateMarks) purgeBegan() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.purges++
	m.begun++
}

func (m *aggregateMarks) purgeEnded() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.purges--
}

// markIfPurging marks prefix and answers true while a purge runs. Otherwise it
// marks nothing and answers how many purges have begun.
func (m *aggregateMarks) markIfPurging(prefix netip.Prefix) (begun uint64, purging bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.purges == 0 {
		return m.begun, false
	}
	m.markLocked(prefix)
	return m.begun, true
}

// mark records prefix whether or not a purge runs.
func (m *aggregateMarks) mark(prefix netip.Prefix) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.markLocked(prefix)
}

func (m *aggregateMarks) markLocked(prefix netip.Prefix) {
	if m.marked == nil {
		m.marked = make(map[netip.Prefix]struct{})
	}
	m.marked[prefix] = struct{}{}
}

// purgeBeganSince reports whether a purge began after markIfPurging answered begun.
func (m *aggregateMarks) purgeBeganSince(begun uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.begun != begun
}

// take removes the lowest marked prefix and returns it. It answers false when
// nothing is marked, and while a purge runs: that purge serves the marks.
func (m *aggregateMarks) take() (netip.Prefix, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.purges > 0 {
		return netip.Prefix{}, false
	}
	var lowest netip.Prefix
	for prefix := range m.marked {
		if !lowest.IsValid() || prefix.Compare(lowest) < 0 {
			lowest = prefix
		}
	}
	delete(m.marked, lowest)
	return lowest, lowest.IsValid()
}

// aggregatePurge is one running purge. One goroutine at a time owns it.
type aggregatePurge struct {
	manager *RIBManager
	ended   bool
}

// beginAggregatePurge makes every aggregate wait for the purge the caller is
// about to run. It MUST be called before the first route leaves its Adj-RIB-In,
// and MAY be called with peerMu held. The caller MUST call end on every path
// after it.
func (r *RIBManager) beginAggregatePurge() *aggregatePurge {
	r.aggregateMarks.purgeBegan()
	return &aggregatePurge{manager: r}
}

// end recomputes the marked aggregates, unless another purge still runs, which
// then does it. It MUST be called after the last affected prefix is elected.
// A second call does nothing, so a caller defers it and MAY also call it early.
// A nil purge, for an event that took no route away, has nothing to end.
// Caller MUST NOT hold peerMu, aggregateMu, aggregatePublishMu or a shard lock.
func (p *aggregatePurge) end() {
	if p == nil {
		return
	}
	if p.ended {
		return
	}
	p.ended = true
	p.manager.aggregateMarks.purgeEnded()
	p.manager.recomputeMarkedAggregates()
}

// aggregateReselection collects the aggregates that one pass of elections
// reaches. Other goroutines go on recomputing at once while it runs. One
// goroutine owns it.
//
// A received UPDATE is a pass and not a purge, although its withdrawals leave
// storage together. The UPDATEs of many peers overlap all the time, so as purges
// they could postpone every aggregate for as long as routes arrive. The cost is
// that an election of another peer can recompute between those withdrawals and
// their elections. The end of the pass then puts the aggregate right.
type aggregateReselection struct {
	manager *RIBManager
	reached map[netip.Prefix]struct{}
}

// beginAggregateReselection returns nil when no aggregate is configured, and
// end accepts nil. The caller MUST call end on every path after it.
func (r *RIBManager) beginAggregateReselection() *aggregateReselection {
	if r.aggregateCfg.Load() == nil {
		return nil
	}
	return &aggregateReselection{manager: r, reached: make(map[netip.Prefix]struct{})}
}

// reach notes every aggregate that covers an elected prefix.
func (s *aggregateReselection) reach(fam family.Family, elected netip.Prefix) {
	cfg := s.manager.aggregateCfg.Load()
	if cfg == nil {
		return
	}
	for i := range cfg.Rules {
		if cfg.Rules[i].covers(fam, elected) {
			s.reached[cfg.Rules[i].Prefix] = struct{}{}
		}
	}
}

// end recomputes each aggregate the pass reached, once. A second call finds
// nothing to do. Caller MUST NOT hold the locks aggregatePurge.end names.
func (s *aggregateReselection) end() {
	if s == nil {
		return
	}
	for prefix := range s.reached {
		s.manager.aggregateMarks.mark(prefix)
	}
	clear(s.reached)
	s.manager.recomputeMarkedAggregates()
}

// recomputeMarkedAggregates recomputes every marked aggregate. It takes one mark
// at a time, so what it has not reached stays marked for the next caller.
func (r *RIBManager) recomputeMarkedAggregates() {
	for {
		prefix, found := r.aggregateMarks.take()
		if !found {
			return
		}
		r.recomputeAggregateRule(prefix)
	}
}
