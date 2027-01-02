// Design: docs/architecture/pool-architecture.md -- How a table works: 16 sections, each with its own lock
// Related: table_test.go -- the same rules with one goroutine

package attrtable

import (
	"bytes"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestConcurrentStoresShareOneValue has eight sessions store, read and release the
// same values at the same time, beside the worker.
//
// VALIDATES: each value has one reference for all of them and reads as it was stored,
// and the figures of the table count the values, the stores and the repeats of every
// section, with none lost.
// PREVENTS: two sessions that each make an entry for one value, a count that loses a
// reference to a race, and a figure that leaves a section out.
func TestConcurrentStoresShareOneValue(t *testing.T) {
	const sessions, values = 8, 400
	tt := newTestTables()
	w := startWorker(t, tt.group)
	value := func(n int) []byte { return fmt.Appendf(nil, "value %d", n) }

	var refs [sessions][values]ValueRef[nextHopTable]
	together := func(f func(session, n int) error) {
		var running sync.WaitGroup
		start := make(chan struct{})
		for session := range sessions {
			running.Go(func() {
				<-start
				for n := range values {
					if err := f(session, n); err != nil {
						t.Errorf("session %d, value %d: %v", session, n, err)
						return
					}
				}
			})
		}
		close(start)
		running.Wait()
	}

	together(func(session, n int) (err error) {
		refs[session][n], err = tt.nextHops.Store(value(n))
		return err
	})
	sections := map[uint32]bool{}
	for n := range values {
		for session := range sessions {
			require.Equal(t, refs[0][n], refs[session][n], "value %d has two entries", n)
		}
		section, _ := refs[0][n].split()
		sections[section] = true
	}
	require.Len(t, sections, sectionCount, "the values do not reach every section")
	figures := tt.nextHops.Figures()
	require.Equal(t, values, figures.Live)
	require.Zero(t, figures.Waiting)
	require.Equal(t, uint64(sessions*values), figures.Stored)
	require.Equal(t, uint64((sessions-1)*values), figures.Hits)

	// All but the first session let go, while every one of them still reads.
	together(func(session, n int) error {
		got, err := tt.nextHops.Value(refs[session][n])
		if err != nil {
			return err
		}
		if !bytes.Equal(got, value(n)) {
			return fmt.Errorf("reads %q", got)
		}
		if session == 0 {
			return nil
		}
		return tt.nextHops.Release(refs[session][n])
	})
	require.Equal(t, values, tt.nextHops.Figures().Live, "a value went before its last reference")
	for n := range values {
		got, err := tt.nextHops.Value(refs[0][n])
		require.NoError(t, err)
		require.Equal(t, value(n), got)
		require.NoError(t, tt.nextHops.Release(refs[0][n]))
	}
	w.Stop()
	requireNothingLeft(t, tt.group)
}
