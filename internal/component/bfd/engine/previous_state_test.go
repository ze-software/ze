// Design: docs/architecture/bfd.md -- what a state change tells a client.
// Related: engine.go -- makeNotify, publishLocked, discardOldest
// Related: remote_admindown_while_down_test.go -- queued
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3 and 4.2.1
package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// TestStateChangeCarriesThePreviousState takes a session through the three ways
// into Down.
//
// VALIDATES: the change names the state the session left, so Up to Down is a path
// failure, and Init to Down and AdminDown to Down are not. A Down sent again for
// the neighbor's AdminDown names Down.
// PREVENTS: a client that cannot tell a failed handshake from a failed path.
// MUTATION: leave Previous out of makeNotify, or read it after lastState moved.
func TestStateChangeCarriesThePreviousState(t *testing.T) {
	l, key, m, sub := upSessionWithSubscriber(t)
	queued(sub)
	only := func(step string) api.StateChange {
		t.Helper()
		got := queued(sub)
		if len(got) != 1 {
			t.Fatalf("%s published %d changes, want 1: %+v", step, len(got), got)
		}
		return got[0]
	}
	want := func(step string, got api.StateChange, state, previous packet.State, failed bool) {
		t.Helper()
		if got.State != state {
			t.Fatalf("%s: state = %s, want %s", step, got.State, state)
		}
		if got.Previous != api.PreviousStateOf(previous) {
			t.Fatalf("%s: previous = %+v, want %s", step, got.Previous, previous)
		}
		if got.PathFailed() != failed {
			t.Fatalf("%s: PathFailed = %v, want %v", step, got.PathFailed(), failed)
		}
	}
	receive := func(state packet.State) {
		l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), state))
	}

	receive(packet.StateDown)
	want("Up to Down", only("Up to Down"), packet.StateDown, packet.StateUp, true)

	receive(packet.StateDown)
	want("Down to Init", only("Down to Init"), packet.StateInit, packet.StateDown, false)

	l.mu.Lock()
	m.DefectDown()
	l.mu.Unlock()
	want("Init to Down", only("Init to Down"), packet.StateDown, packet.StateInit, false)

	l.mu.Lock()
	m.AdminDown(packet.DiagAdminDown)
	l.mu.Unlock()
	want("Down to AdminDown", only("Down to AdminDown"), packet.StateAdminDown, packet.StateDown, false)

	l.mu.Lock()
	m.AdminEnable()
	l.mu.Unlock()
	want("AdminDown to Down", only("AdminDown to Down"), packet.StateDown, packet.StateAdminDown, false)

	receive(packet.StateAdminDown)
	want("Down sent again", only("Down sent again"), packet.StateDown, packet.StateDown, false)
}

// TestFullSubscriberKeepsTheNewestChange flaps a session whose subscriber reads
// nothing, past the depth of its channel.
//
// VALIDATES: the queue holds the newest changes in order, the snapshot is
// discarded like any other old change, and the newest change says that a path
// failure was discarded. (The last change of each run is the one that pushes out
// a Down that left Up.)
// PREVENTS: a client that never learns of a Down, or of the Up that ended it,
// because it was slow for a moment.
// MUTATION: send without discardOldest on a full channel, or drop its answer in
// publishLocked.
func TestFullSubscriberKeepsTheNewestChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flaps int
	}{
		{"few-flaps", 5},
		{"many-flaps", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, key, m, sub := upSessionWithSubscriber(t)
			for range tc.flaps {
				// Up to Down, Down to Init, Init to Up.
				for _, state := range []packet.State{packet.StateDown, packet.StateDown, packet.StateInit} {
					l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), state))
				}
			}
			got := queued(sub)
			if len(got) != SubscribeBuffer {
				t.Fatalf("queued = %d, want %d", len(got), SubscribeBuffer)
			}
			if last := got[len(got)-1]; last.State != packet.StateUp || !last.MissedPathFailure {
				t.Fatalf("last = %+v, want the newest change, an Up that reports the missed failure", last)
			}
			for i, change := range got {
				if change.Initial {
					t.Fatalf("change %d is the snapshot, which is older than every change: %+v", i, got)
				}
				if i > 0 && change.Previous != api.PreviousStateOf(got[i-1].State) {
					t.Fatalf("change %d does not follow the one before it: %+v", i, got)
				}
			}
		})
	}
}

// TestClientBehindWarnsOncePerInterval publishes to a subscriber that reads
// nothing, long after its channel is full.
//
// VALIDATES: the discards of one session give one Warn line per sendWarnInterval,
// and every other discard goes to Debug.
// PREVENTS: a neighbor that sets the rate of the log with the transitions it
// drives.
// Method: a stepped clock and the captured engine log. Not parallel: it swaps the
// package logger.
// MUTATION: log at Warn without looking at behindWarnAt, or never move it.
func TestClientBehindWarnsOncePerInterval(t *testing.T) {
	log := captureEngineLog(t)
	l, key, _, sub := upSessionWithSubscriber(t)
	queued(sub)
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	publish := func(count int) {
		l.mu.Lock()
		defer l.mu.Unlock()
		for n := range count {
			l.publishLocked(l.sessions[key], numberedChange(n, false))
		}
	}
	want := func(step string, warns, debugs int) {
		t.Helper()
		const message = `msg="bfd client is behind`
		if got := strings.Count(log.String(), "level=WARN "+message); got != warns {
			t.Fatalf("%s: %d Warn lines, want %d", step, got, warns)
		}
		if got := strings.Count(log.String(), "level=DEBUG "+message); got != debugs {
			t.Fatalf("%s: %d Debug lines, want %d", step, got, debugs)
		}
	}
	l.mu.Lock()
	l.clk = clk
	l.mu.Unlock()

	publish(SubscribeBuffer)
	want("the channel fills", 0, 0)
	publish(10)
	want("ten discards at once", 1, 9)
	if !strings.Contains(log.String(), "code="+ClientBehindCode) {
		t.Fatalf("the Warn line carries no %s code: %s", ClientBehindCode, log.String())
	}
	clk.now = clk.now.Add(sendWarnInterval - time.Second)
	publish(1)
	want("inside the interval", 1, 10)
	clk.now = clk.now.Add(time.Second)
	publish(2)
	want("after the interval", 2, 11)
}

// numberedChange is change number n of a run. When carries the number and no
// time. A failure is an Up to Down, and any other change is harmless.
func numberedChange(n int, failure bool) api.StateChange {
	change := api.StateChange{
		State:    packet.StateInit,
		Previous: api.PreviousStateOf(packet.StateDown),
		When:     time.Unix(int64(n), 0),
	}
	if failure {
		change.State = packet.StateDown
		change.Previous = api.PreviousStateOf(packet.StateUp)
	}
	return change
}

// TestDiscardedPathFailureStaysKnown publishes one path failure and then enough
// changes to push it out of the queue, and to push out the change that took the
// fact over, several times.
//
// VALIDATES: exactly one queued change reports the failure.
// PREVENTS: the fact lost with the first change that carried it, and one failure
// reported twice.
// MUTATION: let discardOldest answer for MissedPathFailure false.
func TestDiscardedPathFailureStaysKnown(t *testing.T) {
	l, key, _, sub := upSessionWithSubscriber(t)
	queued(sub)
	l.mu.Lock()
	entry := l.sessions[key]
	for n := range 5*SubscribeBuffer + 3 {
		l.publishLocked(entry, numberedChange(n, n == 0))
	}
	l.mu.Unlock()

	failures := 0
	got := queued(sub)
	for _, change := range got {
		if change.PathFailed() {
			failures++
		}
	}
	if failures != 1 {
		t.Fatalf("changes that report the failure = %d, want 1: %+v", failures, got)
	}
}

// TestConcurrentReaderSeesChangesInOrder publishes while a subscriber empties the
// channel at the same time. Each run holds one path failure, at another place.
//
// VALIDATES: however the two interleave, the subscriber reads the changes in
// order, reads the newest one, and learns of the failure exactly once.
// PREVENTS: an engine that takes queued changes out and puts them back, so that a
// reader in between sees 3, 1, 2 and ends on a state that is over.
// MUTATION: make room by draining the channel and sending the changes back.
func TestConcurrentReaderSeesChangesInOrder(t *testing.T) {
	const (
		runs    = 500
		changes = 6 * SubscribeBuffer
	)
	l, key, _, sub := upSessionWithSubscriber(t)
	queued(sub)
	l.mu.Lock()
	entry := l.sessions[key]
	l.mu.Unlock()

	for run := range runs {
		published := make(chan struct{})
		read := make(chan []api.StateChange)
		go readUntilPublished(sub, published, read)
		for n := range changes {
			l.mu.Lock()
			l.publishLocked(entry, numberedChange(n, n == run%changes))
			l.mu.Unlock()
		}
		close(published)
		got := <-read

		failures := 0
		last := int64(-1)
		for _, change := range got {
			number := change.When.Unix()
			if number <= last {
				t.Fatalf("run %d: change %d was read after change %d", run, number, last)
			}
			last = number
			if change.PathFailed() {
				failures++
			}
		}
		if last != changes-1 {
			t.Fatalf("run %d: the last change read is %d, want the newest, %d", run, last, changes-1)
		}
		if failures != 1 {
			t.Fatalf("run %d: the failure was reported %d times, want 1", run, failures)
		}
	}
}

// readUntilPublished reads sub while the publisher runs, then takes what is left,
// and hands everything over on read.
func readUntilPublished(sub <-chan api.StateChange, published <-chan struct{}, read chan<- []api.StateChange) {
	var got []api.StateChange
	for {
		select {
		case change := <-sub:
			got = append(got, change)
		case <-published:
			read <- append(got, queued(sub)...)
			return
		}
	}
}
