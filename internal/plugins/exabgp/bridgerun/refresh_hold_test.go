// Design: docs/architecture/exabgp-bridge.md -- a refresh is answered before the routes it asked for
// Related: script.go -- script.Hold, script.Release, script.writeLoop

package bridgerun

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/exabgp/bridge"
)

const (
	refreshLine     = "announce route-refresh ipv4 unicast"
	refreshCommand  = "request peer * refresh ipv4/unicast"
	flushEveryPeer  = "request peer * flush"
	refreshTestWait = 5 * time.Second
)

// dispatchFunc is a Dispatcher that runs one function for each command.
type dispatchFunc func(command string) error

func (f dispatchFunc) DispatchCommand(_ context.Context, command string) (string, json.RawMessage, error) {
	return "ok", nil, f(command)
}

// startWriter gives s an in-memory stdin and runs its writer. The returned stop
// closes the script and waits for the writer to end.
func startWriter(s *script) (gw *gatedWriter, stop func()) {
	gw = &gatedWriter{firstStarted: make(chan struct{}), release: make(chan struct{})}
	s.stdin = gw
	drained := make(chan struct{})
	go s.writeLoop(drained)
	return gw, func() {
		s.closeQueue()
		<-drained
	}
}

// writerTookEvents waits until the writer has taken every queued event.
func writerTookEvents(t *testing.T, s *script) {
	t.Helper()
	require.Eventually(t, func() bool { return len(s.queue) == 0 },
		refreshTestWait, time.Millisecond, "the writer must keep taking events while a refresh is unanswered")
}

// TestScriptReadsRefreshAnswerBeforeItsEvents delivers the peer's UPDATEs while
// the refresh is still being dispatched, and lets ze answer only after the
// writer took them. A writer that does not hold them has then written them
// ahead of `done`, whatever the scheduler does.
//
// VALIDATES: the script reads `done` and then the events, in arrival order, for
// two refreshes in a row.
// PREVENTS: a script reading an UPDATE where it expects its answer (api-rr).
func TestScriptReadsRefreshAnswerBeforeItsEvents(t *testing.T) {
	s := newTestScript()
	gw, stop := startWriter(s)
	close(gw.release)

	round := 0
	d := dispatchFunc(func(command string) error {
		assert.Equal(t, refreshCommand, command)
		round++
		prefix := strings.Repeat("r", round)
		s.send([]byte(prefix + "-event-1\n"))
		s.send([]byte(prefix + "-event-2\n"))
		writerTookEvents(t, s)
		return nil
	})
	s.batch(context.Background(), d, []string{refreshLine})
	s.batch(context.Background(), d, []string{refreshLine})
	stop()

	assert.Equal(t, "done\nr-event-1\nr-event-2\ndone\nrr-event-1\nrr-event-2\n", gw.output())
}

// TestScriptEventsPassWhileARouteFlushes sends a route and a refresh in one
// write and ends the flush only once an event reached the script.
//
// VALIDATES: a flush runs outside the hold, the refresh is answered before the
// event it caused, and the route line written after it is answered in its turn.
// PREVENTS: a slow route flush keeping events from the script.
func TestScriptEventsPassWhileARouteFlushes(t *testing.T) {
	s := newTestScript()
	gw, stop := startWriter(s)
	close(gw.release)

	d := dispatchFunc(func(command string) error {
		switch command {
		case flushEveryPeer:
			s.send([]byte("during-flush\n"))
			require.Eventually(t, func() bool { return gw.output() == "during-flush\n" },
				refreshTestWait, time.Millisecond, "an event must pass while a route flushes")
		case refreshCommand:
			s.send([]byte("refreshed\n"))
			writerTookEvents(t, s)
		}
		return nil
	})
	s.batch(context.Background(), d, []string{refreshLine, "announce route 192.0.2.0/24 next-hop 192.0.2.1"})
	stop()

	assert.Equal(t, "during-flush\ndone\nrefreshed\ndone\n", gw.output())
}

// TestScriptRefreshDoesNotWaitForAScriptThatNeverReads blocks the writer inside
// a write, as a full stdin pipe does, and runs a refresh.
//
// VALIDATES: the batch ends while the script reads nothing, and the order holds
// once it reads.
// PREVENTS: the hold stalling the command side on the script's stdin.
func TestScriptRefreshDoesNotWaitForAScriptThatNeverReads(t *testing.T) {
	s := newTestScript()
	gw, stop := startWriter(s)
	s.send([]byte("before\n"))
	<-gw.firstStarted

	s.batch(context.Background(), dispatchFunc(func(string) error {
		s.send([]byte("refreshed\n"))
		return nil
	}), []string{refreshLine})

	close(gw.release)
	stop()
	assert.Equal(t, "before\ndone\nrefreshed\n", gw.output())
}

// TestScriptHeldEventsAreNeverLost covers the two ways a hold ends without its
// answer.
//
// VALIDATES: at HeldEventsMax the held events are written, and a script that
// closes during a hold is written its held events.
// PREVENTS: a hold losing events, or growing without a bound.
func TestScriptHeldEventsAreNeverLost(t *testing.T) {
	t.Run("the limit", func(t *testing.T) {
		s := newTestScript()
		gw := &gatedWriter{firstStarted: make(chan struct{}), release: make(chan struct{})}
		close(gw.release)
		s.stdin = gw
		s.Hold()
		for range bridge.HeldEventsMax - 1 {
			s.writeEvent([]byte("e\n"))
		}
		require.Empty(t, gw.output())
		s.writeEvent([]byte("e\n"))
		assert.Equal(t, strings.Repeat("e\n", bridge.HeldEventsMax), gw.output())
	})

	t.Run("the script closes", func(t *testing.T) {
		s := newTestScript()
		gw, stop := startWriter(s)
		close(gw.release)
		s.Hold()
		s.send([]byte("event-1\n"))
		writerTookEvents(t, s)
		s.send([]byte("event-2\n"))
		stop()
		assert.Equal(t, "event-1\nevent-2\n", gw.output())
	})
}
