package fsm

import (
	"testing"
)

// eventRecovering fires ev and returns what a panic out of Event carried, or
// nil when Event returned normally.
func eventRecovering(f *FSM, ev Event) (recovered any) {
	defer func() { recovered = recover() }()
	if err := f.Event(ev); err != nil {
		return err
	}
	return nil
}

// TestCallbackPanicLeavesFSMUsable proves a panicking state-change callback
// unwinds as an ordinary, recoverable panic and leaves the FSM working.
//
// Method: the callback panics on Idle->Connect. Before the fix the drain loop
// had released f.mu around the callback, so Event's deferred Unlock met an
// unlocked mutex: "fatal error: sync: unlock of unlocked mutex", which no
// recover catches and which kills the whole test binary. After it, the test
// recovers the panic, reads the state (f.mu must be unlocked), and fires the
// next event, whose callback must run (draining must have been cleared, or the
// transition would queue behind a drainer that no longer exists).
func TestCallbackPanicLeavesFSMUsable(t *testing.T) {
	f := New()
	var seen []State
	f.SetCallback(func(_, to State, _ Event) {
		seen = append(seen, to)
		if to == StateConnect {
			panic("callback failure")
		}
	})

	got := eventRecovering(f, EventManualStart)
	if got != "callback failure" {
		t.Fatalf("Event(ManualStart) recovered %v, want the callback's panic", got)
	}
	if state := f.State(); state != StateConnect {
		t.Fatalf("state after panicking callback = %v, want Connect", state)
	}

	if got := eventRecovering(f, EventManualStop); got != nil {
		t.Fatalf("Event(ManualStop) after a panicking callback = %v, want nil", got)
	}
	if state := f.State(); state != StateIdle {
		t.Fatalf("state after ManualStop = %v, want Idle", state)
	}
	if len(seen) != 2 {
		t.Fatalf("callbacks seen = %v, want [Connect Idle]: the drain after a panic did not run", seen)
	}
	if seen[1] != StateIdle {
		t.Fatalf("second callback saw %v, want Idle", seen[1])
	}
}

// TestCallbackPanicStillRunsTheQueuedTransition proves a transition queued while a
// callback runs has its own callback run, although the first one panics.
//
// Method: the callback of Idle->Connect stops the FSM, which queues Connect->Idle
// behind it, and then panics. The test reads the callbacks before any later event,
// as at the end of a session, where none comes.
//
// VALIDATES: every transition reaches the callback, with no later event to drain it.
// PREVENTS: the reactor waiting for good for the leave arm of a session whose
// Established arm panicked while a teardown queued the leave.
func TestCallbackPanicStillRunsTheQueuedTransition(t *testing.T) {
	f := New()
	var seen []State
	f.SetCallback(func(_, to State, _ Event) {
		seen = append(seen, to)
		if to != StateConnect {
			return
		}
		if err := f.Event(EventManualStop); err != nil {
			t.Errorf("Event(ManualStop) inside the callback: %v", err)
		}
		panic("callback failure")
	})

	if got := eventRecovering(f, EventManualStart); got != "callback failure" {
		t.Fatalf("Event(ManualStart) recovered %v, want the callback's panic", got)
	}
	if len(seen) != 2 {
		t.Fatalf("callbacks seen = %v, want [Connect Idle]", seen)
	}
	if seen[1] != StateIdle {
		t.Fatalf("second callback saw %v, want Idle", seen[1])
	}
	if got := eventRecovering(f, EventManualStart); got != "callback failure" {
		t.Fatalf("the next start recovered %v, want its callback to run and panic", got)
	}
}
