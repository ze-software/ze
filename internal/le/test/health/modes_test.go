// Design: docs/architecture/testing/test-health.md -- the collectors run on a fixed set of workers
// Related: modes.go -- runCollectors, which these pin
package testhealth

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
)

// VALIDATES: runCollectors calls every collector once, with more collectors
// than workers.
// PREVENTS: a metric published as its zero value because nothing collected it.
func TestRunCollectorsCallsEachCollectorOnce(t *testing.T) {
	calls := make([]atomic.Int64, 4*runtime.GOMAXPROCS(0))
	collectors := make([]func() error, 0, len(calls))
	for index := range calls {
		collectors = append(collectors, func() error {
			calls[index].Add(1)
			return nil
		})
	}
	if err := runCollectors(collectors); err != nil {
		t.Fatalf("runCollectors refused: %v", err)
	}
	for index := range calls {
		if got := calls[index].Load(); got != 1 {
			t.Errorf("collector %d was called %d times, want once", index, got)
		}
	}
}

// VALIDATES: the refusal answered is the one of the first collector in page
// order that refused, whichever worker ran first.
func TestRunCollectorsAnswersTheFirstRefusalInPageOrder(t *testing.T) {
	first, second := errors.New("the first refusal"), errors.New("the second refusal")
	for range 50 {
		err := runCollectors([]func() error{
			func() error { runtime.Gosched(); return nil },
			func() error { runtime.Gosched(); return first },
			func() error { return second },
		})
		if !errors.Is(err, first) {
			t.Fatalf("runCollectors answered %v, want %v", err, first)
		}
	}
}

// VALIDATES: a collector that ends its goroutine is a refusal.
// PREVENTS: its zero metric published as an answer.
func TestRunCollectorsRefusesACollectorThatDidNotAnswer(t *testing.T) {
	err := runCollectors([]func() error{
		func() error { return nil },
		func() error { runtime.Goexit(); return nil },
	})
	if !errors.Is(err, errCollectorUnfinished) {
		t.Fatalf("runCollectors answered %v, want %v", err, errCollectorUnfinished)
	}
}
