package iface

import (
	"log/slog"
	"strings"
	"testing"
)

const resyncQueuedLine = `ze_daemon_events_total{about="link-resync",result="queued-while-blocked"}`

// VALIDATES: an event pushed while the worker is waiting for the config-commit
// lock is counted, and one pushed while the worker is free is not. Its line is there
// from the first event of the device, at 0.
//
// PREVENTS: the test/plugin/iface-link-flap-during-commit ambiguity returning.
// That test needs to know its burst met a held lock, and it read the count of
// the waits (result="worker-waited") for it. That counter cannot answer it: the
// worker takes the lock once per drained entry, so at most one block exists per
// contiguous hold, and the 1 Hz carrier resync usually takes it while a burst
// coalesces behind it and finds the lock free. Reading it over a wide window
// made a guard true in every round that took the lock at all; over a narrow one
// it read zero through a genuine hold. This counter has no window: an event
// counted here arrived during the wait.
//
// MUTATION: drop the test of workerBlocked from linkEventQueue.push, and the first
// event is counted.
func TestEventsQueuedWhileTheWorkerIsBlockedAreCounted(t *testing.T) {
	isolateMetricObjects(t)
	startDaemonMetrics()
	queue := newLinkEventQueue(slog.New(slog.DiscardHandler))
	queued := linkEventsLine("eth0", linkQueuedWhileBlocked)

	// Free worker: nothing is counted.
	queue.pushCarrier("eth0", true)
	if got := scrapeSubjects(t).number(t, queued); got != 0 {
		t.Errorf("an event queued while the worker was free counted %v, want 0", got)
	}

	// Blocked worker: the same push is counted, against the interface.
	queue.setWorkerBlocked(true)
	queue.pushCarrier("eth0", false)
	if got := scrapeSubjects(t).number(t, queued); got != 1 {
		t.Errorf("an event queued while the worker was blocked counted %v, want 1", got)
	}

	// A resync arriving in the same window counts too, for Ze itself: the
	// question is what ARRIVED during the hold, not what survived it.
	queue.pushResync([]InterfaceInfo{{Name: "eth0", State: LinkStateUp}})
	lines := scrapeSubjects(t)
	if got := lines.number(t, resyncQueuedLine); got != 1 {
		t.Errorf("a resync queued while blocked counted %v for Ze itself, want 1", got)
	}
	for line := range lines {
		if strings.Contains(line, "(resync)") {
			t.Errorf("the resync has the line of an interface: %s", line)
		}
	}

	// Window closed: back to not counting.
	queue.setWorkerBlocked(false)
	queue.pushCarrier("eth0", true)
	if got := scrapeSubjects(t).number(t, queued); got != 1 {
		t.Errorf("an event queued after the window closed counted %v, want the earlier 1", got)
	}
}

// VALIDATES: a coalesced event still counts. A burst folds into one pending
// entry, and the count must report what ARRIVED, not what the worker later
// drained, or a burst of 101 transitions during a hold would count once.
//
// MUTATION: count in push only when the event did not coalesce, and it is 1.
func TestACoalescedEventStillCountsAsQueuedWhileBlocked(t *testing.T) {
	isolateMetricObjects(t)
	queue := newLinkEventQueue(slog.New(slog.DiscardHandler))

	queue.setWorkerBlocked(true)
	for range 5 {
		// Same key every time, so every push after the first coalesces.
		queue.pushCarrier("eth0", true)
	}
	if got := scrapeSubjects(t).number(t, linkEventsLine("eth0", linkQueuedWhileBlocked)); got != 5 {
		t.Errorf("five coalescing pushes during a hold counted %v, want 5: the count must report arrivals, not survivors", got)
	}
}
