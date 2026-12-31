package kernel

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// VALIDATES: a mass disconnect puts at most maxKernelCalls operations in the
// kernel, and every one of them still runs and returns its own result.
// PREVENTS: one OS thread for each subscriber that ends at the same moment.
func TestMassDisconnectBoundsKernelCalls(t *testing.T) {
	const lines = 10 * maxKernelCalls
	var running, peak, ran atomic.Int64
	release := make(chan struct{})
	refused := errors.New("refused")
	var group sync.WaitGroup
	for line := range lines {
		group.Go(func() {
			var want error
			if line%2 == 1 {
				want = refused
			}
			got := withKernelCallSlot(func() error {
				now := running.Add(1)
				for {
					seen := peak.Load()
					if now <= seen || peak.CompareAndSwap(seen, now) {
						break
					}
				}
				<-release
				running.Add(-1)
				ran.Add(1)
				return want
			})
			if !errors.Is(got, want) {
				t.Errorf("line %d answered %v, want %v", line, got, want)
			}
		})
	}
	deadline := time.Now().Add(5 * time.Second)
	for running.Load() < maxKernelCalls {
		if time.Now().After(deadline) {
			t.Fatalf("only %d operations started", running.Load())
		}
		time.Sleep(time.Millisecond)
	}
	// sleep(no-signal): give any goroutine past maxKernelCalls time to enter the critical section while all slots are held
	time.Sleep(50 * time.Millisecond)
	close(release)
	group.Wait()
	if got := peak.Load(); got != maxKernelCalls {
		t.Errorf("%d operations ran at once, want %d", got, maxKernelCalls)
	}
	if got := ran.Load(); got != lines {
		t.Errorf("%d of %d operations ran", got, lines)
	}
}

// VALIDATES: an operation that panics gives its slot back.
func TestKernelCallSlotSurvivesAPanic(t *testing.T) {
	for range 2 * maxKernelCalls {
		func() {
			defer func() { _ = recover() }()
			_ = withKernelCallSlot(func() error { panic("fault") })
		}()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = withKernelCallSlot(func() error { return nil })
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the panics kept every slot")
	}
}
