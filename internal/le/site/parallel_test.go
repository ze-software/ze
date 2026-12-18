// Design: website/AI.md -- pages that share no output are rendered side by side
package site

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"
)

// VALIDATES: inParallel runs every index exactly once.
// PREVENTS: a page that is never rendered, or rendered twice, with no error.
func TestInParallelRunsEveryIndexOnce(t *testing.T) {
	for _, count := range []int{0, 1, 2, 500} {
		runs := make([]atomic.Int64, count)
		if err := inParallel(count, func(index int) error {
			runs[index].Add(1)
			return nil
		}); err != nil {
			t.Fatalf("%d indexes: %v", count, err)
		}
		for index := range runs {
			if got := runs[index].Load(); got != 1 {
				t.Errorf("index %d of %d ran %d times, want 1", index, count, got)
			}
		}
	}
}

// VALIDATES: the failure answered is the one a plain loop would stop at,
// whatever order the workers ran in, and every index below it ran.
func TestInParallelAnswersTheLowestFailure(t *testing.T) {
	for range 50 {
		var below atomic.Int64
		err := inParallel(200, func(index int) error {
			if index < 40 {
				below.Add(1)
				runtime.Gosched()
				return nil
			}
			return fmt.Errorf("page %d", index)
		})
		if err == nil {
			t.Fatal("inParallel answered no error, want page 40")
		}
		if err.Error() != "page 40" {
			t.Fatalf("inParallel answered %v, want page 40", err)
		}
		if below.Load() != 40 {
			t.Fatalf("%d of the 40 indexes below the failure ran", below.Load())
		}
	}
}

// VALIDATES: a run that ends its goroutine is refused rather than counted as a
// page that was written.
func TestInParallelRefusesAnUnfinishedStep(t *testing.T) {
	err := inParallel(3, func(index int) error {
		if index == 1 {
			runtime.Goexit()
		}
		return nil
	})
	if !errors.Is(err, errStepUnfinished) {
		t.Fatalf("inParallel answered %v, want %v", err, errStepUnfinished)
	}
}
