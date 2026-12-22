// Design: docs/architecture/bfd.md -- panic containment in the express loop.
// Related: panic_guard.go -- endServedSession
// Related: engine.go -- makeNotify
// Related: panic_guard_test.go -- upPanicHook
// RFC: standards/rfc/short/rfc5882.md -- Section 4.2.1
package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// downPanicHook is a MetricsHook whose OnStateChange panics on a move to Down.
type downPanicHook struct{ upPanicHook }

func (*downPanicHook) OnStateChange(_, to packet.State, _ packet.Diag, _, _ string) {
	if to == packet.StateDown {
		panic("boom")
	}
}

// requireOnePathFailure takes what is queued on sub and requires one path failure
// and nothing else.
func requireOnePathFailure(t *testing.T, sub <-chan api.StateChange) {
	t.Helper()
	got := queued(sub)
	if len(got) != 1 || got[0].State != packet.StateDown || !got[0].PathFailed() {
		t.Fatalf("changes = %+v, want one Down that is a path failure", got)
	}
}

// TestDefectWhileGoingDownStillTellsTheClients stops the engine with a panic while
// a session goes from Up to Down, and runs the guard's cleanup.
//
// RFC 5882 Section 4.2.1: "Therefore, when a BFD session transitions from Up to
// Down, action SHOULD be taken in the control protocol to signal the lack of
// connectivity for the path over which BFD is running."
//
// VALIDATES: the client gets the path failure once, whether the panic came after
// the change was published (the metrics hook) or before it.
// PREVENTS: a machine that is Down with clients that still believe Up: DefectDown
// does nothing in Down, so nothing else would ever tell them.
// MUTATION: call the metrics hook before publishLocked, or drop the lastState
// comparison of endServedSession.
func TestDefectWhileGoingDownStillTellsTheClients(t *testing.T) {
	t.Run("after-publication", func(t *testing.T) {
		l, key, m, sub := upSessionWithSubscriber(t)
		queued(sub)
		l.SetMetricsHook(&downPanicHook{})
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("the metrics hook did not panic, so the case proves nothing")
				}
			}()
			l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), packet.StateDown))
		}()
		l.endServedSession()
		requireOnePathFailure(t, sub)
	})

	t.Run("before-publication", func(t *testing.T) {
		l, key, m, sub := upSessionWithSubscriber(t)
		l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), packet.StateDown))
		queued(sub)
		// What a panic between the machine's move to Down and publishLocked
		// leaves: the clients were last told Up.
		l.mu.Lock()
		l.serving = l.sessions[key]
		l.serving.lastState = packet.StateUp
		l.mu.Unlock()
		l.endServedSession()
		requireOnePathFailure(t, sub)
	})
}

// TestDefectInAnAnnouncedDownPublishesNothing runs the same cleanup on a session
// whose clients already know that it is Down.
//
// VALIDATES: nothing is published.
// PREVENTS: a second path failure for one Down.
// MUTATION: publish in endServedSession without comparing with lastState.
func TestDefectInAnAnnouncedDownPublishesNothing(t *testing.T) {
	l, key, m, sub := upSessionWithSubscriber(t)
	l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), packet.StateDown))
	queued(sub)
	l.mu.Lock()
	l.serving = l.sessions[key]
	l.mu.Unlock()
	l.endServedSession()
	if got := queued(sub); len(got) != 0 {
		t.Fatalf("changes = %+v, want none", got)
	}
}
