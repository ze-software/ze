// Design: docs/architecture/plugin/rib-storage-design.md -- non-blocking live reflection during peer-UP replay.
// Related: reflect.go -- live ingress dispatches here while the first replay of any destination runs.
package rr

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type rrForwardTask struct {
	source  peerIdentity
	msgID   uint64
	targets []peerTarget
	label   string
	// entered is the caller's place in the forward gate, which the worker leaves.
	entered forwardEntry
}

type rrForwardLane struct {
	queue   []rrForwardTask
	running bool
}

// rrForwardDispatcher runs live ForwardCached calls off Process.deliveryLoop while the
// first replay of a destination runs or the source already has queued async forwards,
// preserving strict FIFO order per source peer without blocking event delivery or cold
// replay's publication cut.
//
// The engine queues most changes for a client behind its replay fence and answers at
// once. The announcement of a source whose session has just ended is the exception: that
// call waits for the fence, up to rpc.CancellableRequestTimeout. Its lane waits with it,
// and the events of the other sources go on.
//
// A lane has no limit of its own, and its caller never waits for it. The caller is the
// event goroutine of the plugin, and it cannot tell a slow lane from one that waits for
// the fence: the DOWN of the source is still behind the UPDATE in its hand. What fills a
// lane bounds it. A source that ended adds no more than what was received before its end,
// and the fence that keeps those calls falls by its own limit. For a source that is up, a
// call waits only for a client that reads slowly. Each entry then keeps its read buffer,
// and the shared budget of those buffers pauses the sources. A lane that emptied is gone,
// and the callers forward by themselves again.
//
// Each task is a call of its own, with a deadline of its own. One call for several tasks
// would share one deadline: when the fence outlives it, the engine refuses every
// announcement that is left in the call, also for the clients that have no fence.
type rrForwardDispatcher struct {
	mu      sync.Mutex
	stopped bool
	lanes   map[peerIdentity]*rrForwardLane
	wg      sync.WaitGroup
	run     func(rrForwardTask)
}

func newRRForwardDispatcher(run func(rrForwardTask)) *rrForwardDispatcher {
	return &rrForwardDispatcher{
		lanes: make(map[peerIdentity]*rrForwardLane),
		run:   run,
	}
}

// enqueueIf queues task onto source's FIFO lane when held is true or source
// already has an active lane. It never waits. It returns true when ownership of the
// caller's forwards.enter() token transferred to the worker.
func (d *rrForwardDispatcher) enqueueIf(task rrForwardTask, held bool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false
	}
	lane := d.lanes[task.source]
	if lane == nil {
		if !held {
			return false
		}
		lane = &rrForwardLane{}
		d.lanes[task.source] = lane
	}
	lane.queue = append(lane.queue, task)
	if !lane.running {
		lane.running = true
		d.wg.Add(1)
		go d.drain(task.source, lane)
	}
	return true
}

func (d *rrForwardDispatcher) drain(source peerIdentity, lane *rrForwardLane) {
	defer d.wg.Done()
	for {
		d.mu.Lock()
		if len(lane.queue) == 0 {
			lane.running = false
			delete(d.lanes, source)
			d.mu.Unlock()
			return
		}
		task := lane.queue[0]
		lane.queue[0] = rrForwardTask{}
		lane.queue = lane.queue[1:]
		if len(lane.queue) == 0 {
			lane.queue = lane.queue[:0]
		}
		d.mu.Unlock()
		d.run(task)
	}
}

// stop prevents new async enqueues and waits for all active source lanes to
// finish. Callers MUST cancel downCtx first so blocked RPCs return promptly.
func (d *rrForwardDispatcher) stop() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.stopped = true
	d.mu.Unlock()
	d.wg.Wait()
}

func (rr *routeReflector) runForwardTask(task rrForwardTask) {
	defer rr.startOwedReplays()
	defer rr.forwards.leave(task.entered)
	ctx, cancel := context.WithTimeout(rr.replayParent(), updateRouteTimeout)
	defer cancel()
	err := rr.forwardCaptured(ctx, task.source, task.msgID, task.targets)
	rr.noteForwardFailure(task.label, err, task.source)
}

func (rr *routeReflector) enqueueForwardIfNeeded(source peerIdentity, msgID uint64, targets []peerTarget, held bool, label string, entered forwardEntry) bool {
	d := rr.forwardDispatch
	if d == nil {
		return false
	}
	return d.enqueueIf(rrForwardTask{
		source:  source,
		msgID:   msgID,
		targets: targets,
		label:   label,
		entered: entered,
	}, held)
}

// isJoinedDepartedSourceRelayError reports whether err is a joined
// RelayStoredRoute failure caused by a source peer disconnecting (without GR
// retention) while a replay page was in flight.
func isJoinedDepartedSourceRelayError(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[*rpc.CachedWriteJoinedError](err); !ok {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "original cold relay source ended without retained membership") ||
		strings.Contains(msg, "received UPDATE delivery stopped before publication") ||
		strings.Contains(msg, "source peer is not an established peer")
}
