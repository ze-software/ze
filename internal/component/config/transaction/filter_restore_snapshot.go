// Design: docs/architecture/config/transaction-protocol.md -- reversible filter input operations.
// Related: filter_restore_owner.go -- the callback binding that drives snapshot publication.

package transaction

import (
	"context"
	"errors"
)

// FilterRestoreSnapshot keeps an owner's candidate and inverse while admitting
// ordinary publisher work by generation. Swapping state never calls the engine.
type FilterRestoreSnapshot[T any] struct {
	gate    FilterRestoreGate
	epoch   uint64
	private bool
	pending *filterRestoreSnapshot[T]
}

type filterRestoreSnapshot[T any] struct {
	id        string
	candidate T
	prior     T
	applying  bool
	committed bool
}

func (p *filterRestoreSnapshot[T]) matches(id string) bool {
	return p != nil && p.id == id
}

// PrivateStart suppresses background reads and writes before the actual
// transaction captures a newly launched owner.
func (s *FilterRestoreSnapshot[T]) PrivateStart() {
	s.gate.Lock()
	s.private = true
	s.gate.Unlock()
}

// Generation reports which ordinary publisher may install its result.
func (s *FilterRestoreSnapshot[T]) Generation() (uint64, bool) {
	s.gate.Lock()
	defer s.gate.Unlock()
	return s.epoch, s.available()
}

func (s *FilterRestoreSnapshot[T]) available() bool {
	return !s.private && (s.pending == nil || !s.pending.applying)
}

func (s *FilterRestoreSnapshot[T]) canPublish(epoch uint64) bool {
	return s.epoch == epoch && s.available()
}

// Publish runs fn only while an ordinary publisher's generation is current.
func (s *FilterRestoreSnapshot[T]) Publish(epoch uint64, fn func()) bool {
	s.gate.Lock()
	defer s.gate.Unlock()
	if !s.canPublish(epoch) {
		return false
	}
	fn()
	return true
}

// Prepare records detached candidate state and leaves ordinary work running.
func (s *FilterRestoreSnapshot[T]) Prepare(ctx context.Context, id string, candidate T) error {
	if err := s.gate.LockContext(ctx); err != nil {
		return err
	}
	defer s.gate.Unlock()
	if s.pending != nil {
		if s.pending.applying {
			return errors.New("a filter restore still holds publication")
		}
	}
	s.pending = &filterRestoreSnapshot[T]{id: id, candidate: candidate}
	return nil
}

// Apply closes publication and invalidates reads already in flight.
func (s *FilterRestoreSnapshot[T]) Apply(ctx context.Context, id string) error {
	if err := s.gate.LockContext(ctx); err != nil {
		return err
	}
	defer s.gate.Unlock()
	if !s.pending.matches(id) {
		return errors.New("this filter restore has no prepared snapshot")
	}
	if !s.pending.applying {
		s.pending.applying = true
		s.epoch++
	}
	return nil
}

// Commit swaps in the prepared snapshot and retains the inverse.
func (s *FilterRestoreSnapshot[T]) Commit(ctx context.Context, id string, swap func(T) T) error {
	if err := s.gate.LockContext(ctx); err != nil {
		return err
	}
	defer s.gate.Unlock()
	pending := s.pending
	if !pending.matches(id) {
		return errors.New("this filter restore has no prepared snapshot")
	}
	if !pending.applying {
		return errors.New("this filter restore has no publication hold")
	}
	if !pending.committed {
		pending.prior = swap(pending.candidate)
		pending.committed = true
	}
	return nil
}

// Rollback restores the inverse while publication stays closed.
func (s *FilterRestoreSnapshot[T]) Rollback(ctx context.Context, id string, swap func(T) T) error {
	if err := s.gate.LockContext(ctx); err != nil {
		return err
	}
	defer s.gate.Unlock()
	if pending := s.pending; pending.matches(id) {
		if pending.committed {
			swap(pending.prior)
			pending.committed = false
		}
	}
	return nil
}

// Complete settles undo and releases publication. It reports whether this
// transaction was pending so owners can wake their workers exactly once.
func (s *FilterRestoreSnapshot[T]) Complete(ctx context.Context, id string, accepted bool, swap func(T) T, settle func()) (bool, error) {
	if err := s.gate.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.gate.Unlock()
	pending := s.pending
	if !pending.matches(id) {
		return false, nil
	}
	if accepted {
		if !pending.committed {
			return false, errors.New("this filter restore has no committed snapshot")
		}
	} else if pending.committed {
		swap(pending.prior)
	}
	if settle != nil {
		settle()
	}
	s.pending = nil
	if accepted {
		s.private = false
	}
	return true, nil
}
