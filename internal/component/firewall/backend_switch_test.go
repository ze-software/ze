// Design: docs/architecture/firewall/README.md -- a backend is closed only when no apply uses it
// Related: backend.go -- LoadBackend, CloseBackend
// Related: engine_refused_commit_test.go -- scriptedBackend

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// closeWitness records, for each Close, whether an apply was excluded meanwhile.
type closeWitness struct {
	scriptedBackend
	excluded []bool
}

func (b *closeWitness) Close() error {
	free := reconcileMu.TryLock()
	if free {
		reconcileMu.Unlock()
	}
	b.excluded = append(b.excluded, !free)
	return nil
}

// VALIDATES: LoadBackend and CloseBackend close a backend only while they hold the lock
// that every apply holds, and closeUnusedBackend, which holds it already, does not wait
// for itself.
// PREVENTS: a backend closed under the apply of another owner, and a snapshot of applied
// tables stored after the backend that held them is gone.
// MUTATION: LoadBackend or CloseBackend without lockOrdinaryTableWriter turns its case red.
func TestBackendIsClosedOnlyWithTheWriter(t *testing.T) {
	const old, next = "switch-old", "switch-next"
	for name, closeOld := range map[string]func(t *testing.T){
		"another backend loaded": func(t *testing.T) { require.NoError(t, LoadBackend(next)) },
		"closed":                 func(t *testing.T) { require.NoError(t, CloseBackend()) },
		"closed when unused":     func(t *testing.T) { require.True(t, closeUnusedBackend(Logger())) },
	} {
		t.Run(name, func(t *testing.T) {
			StoreLastApplied(nil)
			backend := &closeWitness{}
			installBackend(t, old, backend)
			require.NoError(t, RegisterBackend(next, func() (Backend, error) { return &scriptedBackend{}, nil }))

			closeOld(t)
			require.Equal(t, []bool{true}, backend.excluded)

			// The writer is free again.
			require.True(t, reconcileMu.TryLock())
			reconcileMu.Unlock()
		})
	}
}
