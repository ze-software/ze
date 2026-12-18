// Design: docs/architecture/testing/runner-architecture.md -- repository config corpus.
// Related: fmt_corpus_test.go -- formats every body through it
// Related: validate_corpus_judge_test.go -- validates every body through it

package cli

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

// eachIndex calls work once for each index below count, on as many workers as
// Go runs goroutines at once, and returns when every call has returned. It is
// for a test that asks one question of every file the repository carries.
//
// work MUST be safe for concurrent use and MUST keep what it finds under its
// own index, so the test reads the same answer in the same order whatever the
// workers did first. work MUST NOT call t.Fatal, t.FailNow or t.Skip, which end
// the worker and leave the indexes after it unread.
func eachIndex(count int, work func(index int)) {
	indexes := make(chan int)
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), count) {
		workers.Go(func() {
			for index := range indexes {
				work(index)
			}
		})
	}
	for index := range count {
		indexes <- index
	}
	close(indexes)
	workers.Wait()
}

// TestEachIndexCallsEveryIndexOnce counts the calls each index gets.
//
// VALIDATES: every index below count is worked exactly once, with fewer indexes
// than workers, more indexes than workers, and none.
// PREVENTS: a corpus test that skips files in silence.
func TestEachIndexCallsEveryIndexOnce(t *testing.T) {
	for _, count := range []int{0, 1, 1000} {
		calls := make([]atomic.Int32, count)
		eachIndex(count, func(index int) { calls[index].Add(1) })
		for index := range calls {
			if got := calls[index].Load(); got != 1 {
				t.Errorf("count %d: index %d was worked %d times, want once", count, index, got)
			}
		}
	}
}
