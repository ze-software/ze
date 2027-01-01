//go:build race || debug

// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// Related: step.go -- the steps
// Related: step_free.go -- the same type in every other build

package attrtable

import "sync/atomic"

// stops calls a test at each step. The zero value calls nobody.
type stops struct{ call atomic.Pointer[func(step)] }

func (s *stops) at(where step) {
	if call := s.call.Load(); call != nil {
		(*call)(where)
	}
}
