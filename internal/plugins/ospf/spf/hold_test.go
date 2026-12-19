// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- SPF waits until the engine starts.
// Related: computer.go -- Hold, Release and TriggerArea, the code this test drives.
package spf

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// heldComputer is a held Computer whose armed timers the test fires by hand.
type heldComputer struct {
	*Computer
	delays []time.Duration
	timers []*manualTimer
}

func newHeldComputer(t *testing.T) *heldComputer {
	t.Helper()
	h := &heldComputer{Computer: NewComputer(Config{Root: testRID(t, "1.1.1.1"), Areas: []types.AreaID{testArea()},
		SPFDelay: time.Millisecond, SPFHold: 2 * time.Millisecond, SPFMaxHold: 8 * time.Millisecond})}
	h.afterFunc = func(d time.Duration, f func()) timerHandle {
		mt := &manualTimer{fn: f}
		h.delays = append(h.delays, d)
		h.timers = append(h.timers, mt)
		return mt
	}
	h.Hold()
	return h
}

// TestHeldTriggersArmOneRunAtRelease proves a held Computer arms nothing, and that its
// release arms one run for every trigger that waited.
//
// VALIDATES: the first run comes after the initial delay, whatever the number of triggers.
// PREVENTS: a run before the engine starts, a configuration whose run is lost, and a
// release that arms a run nobody asked for or one on a stopped Computer.
// METHOD: timers the test fires by hand, so no assertion depends on elapsed time.
func TestHeldTriggersArmOneRunAtRelease(t *testing.T) {
	t.Run("triggers wait", func(t *testing.T) {
		h := newHeldComputer(t)
		h.Trigger()
		h.TriggerArea(testArea())
		if len(h.delays) != 0 {
			t.Fatalf("a held Computer armed %v, want nothing", h.delays)
		}
		h.Release()
		h.Release()
		if len(h.delays) != 1 {
			t.Fatalf("the release armed %v, want one run", h.delays)
		}
		if h.delays[0] != time.Millisecond {
			t.Fatalf("the run waits %s, want the initial delay of 1ms", h.delays[0])
		}
		h.timers[0].fire()
		if h.runs != 1 {
			t.Fatalf("%d runs completed after the release, want 1", h.runs)
		}
		h.TriggerArea(testArea())
		if len(h.delays) != 2 {
			t.Fatalf("a trigger after the release left %d timers armed in all, want 2", len(h.delays))
		}
	})
	t.Run("nothing waits", func(t *testing.T) {
		h := newHeldComputer(t)
		h.Release()
		if len(h.delays) != 0 {
			t.Fatalf("the release armed %v with no trigger, want nothing", h.delays)
		}
	})
	t.Run("stopped while held", func(t *testing.T) {
		h := newHeldComputer(t)
		h.Trigger()
		h.Stop()
		h.Release()
		if len(h.delays) != 0 {
			t.Fatalf("a stopped Computer armed %v, want nothing", h.delays)
		}
	})
}
