// Design: website/AI.md -- pages that share no output are rendered side by side
// Related: build.go runs the native surfaces through it; docs.go, rfccompliance.go,
// equivalents.go and search.go run their pages through it.
package site

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// errStepUnfinished is the answer of an index whose run ended its goroutine
// without returning, which t.FailNow does in a test. Without it the index would
// read as one that succeeded.
var errStepUnfinished = errors.New("a step of the site build ended without an answer")

// inParallel calls run once for each index below count, on one worker for each
// CPU, and returns when every call has.
//
// Each call MUST write only its own files and its own slot of any result, and
// MUST only read what it shares with the others. The caller then holds the
// answers in index order, so the bytes it publishes do not depend on which
// worker ran first.
//
// A failure stops the indexes after it that have not started, and the answer is
// the failure of the LOWEST index: the one a plain loop would have stopped at.
func inParallel(count int, run func(index int) error) error {
	failures := make([]error, count)
	indexes := make(chan int, count)
	for index := range count {
		indexes <- index
	}
	close(indexes)

	var lowestFailed atomic.Int64
	lowestFailed.Store(math.MaxInt64)
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), count) {
		workers.Go(func() {
			for index := range indexes {
				if int64(index) > lowestFailed.Load() {
					continue
				}
				failures[index] = errStepUnfinished
				failures[index] = run(index)
				if failures[index] != nil {
					storeLower(&lowestFailed, int64(index))
				}
			}
		})
	}
	workers.Wait()

	for _, failure := range failures {
		if failure != nil {
			return failure
		}
	}
	return nil
}

// storeLower sets target to value unless it already holds a lower one. Each
// retry means another worker stored a lower value, so the loop is bounded by
// the number of workers.
func storeLower(target *atomic.Int64, value int64) {
	for {
		held := target.Load()
		if held <= value {
			return
		}
		if target.CompareAndSwap(held, value) {
			return
		}
	}
}
