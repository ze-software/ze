// Design: docs/architecture/api/ipc_protocol.md -- ze-cli bounded stream queues and client stream receiver.
// Related: messages.go -- PushData, PushEnd, EventStreamRingSize, and stream kind constants.
// Related: server.go -- per-stream worker flushing streamQueue without blocking producers.
// Related: client.go -- routes !<sid> data and !<sid> end frames to ClientStream.

package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

type streamMode uint8

const (
	streamModeUnspecified streamMode = iota
	streamModeState
	streamModeEvent
)

func streamModeForKind(kind string) (streamMode, bool) {
	switch kind {
	case StreamKindDashboard, StreamKindConfirm:
		return streamModeState, true
	case StreamKindPing, StreamKindTraceroute, StreamKindMonitor, StreamKindAI, StreamKindEditor:
		return streamModeEvent, true
	default:
		return streamModeUnspecified, false
	}
}

// streamQueue is a bounded non-blocking queue used both by ServerSession stream
// workers and by ClientStream receivers. State streams coalesce to depth 1;
// event streams keep a 64-slot ring dropping oldest and accumulating dropped.
//
// Safe for concurrent use by producer(s) and a single consumer worker.
type streamQueue struct {
	sid  uint64
	mode streamMode

	mu           sync.Mutex
	seq          uint64
	stateSlot    *PushData
	ring         [EventStreamRingSize]PushData
	head         int
	count        int
	dropped      uint64
	finished     bool
	closedNow    bool
	endSent      bool
	endPayload   PushEnd
	transportErr error

	notify chan struct{}
}

func newStreamQueue(sid uint64, mode streamMode) *streamQueue {
	if mode == streamModeUnspecified {
		panic("BUG: protocol.newStreamQueue requires a valid streamMode")
	}
	return &streamQueue{
		sid:    sid,
		mode:   mode,
		notify: make(chan struct{}, 1),
	}
}

func (q *streamQueue) enqueue(data PushData) {
	q.mu.Lock()
	if q.finished {
		q.mu.Unlock()
		return
	}
	if q.closedNow {
		q.mu.Unlock()
		return
	}
	q.seq++
	if data.Sequence == 0 {
		data.Sequence = q.seq
	}
	data.StreamID = q.sid

	switch q.mode {
	case streamModeState:
		if q.stateSlot == nil {
			copied := data
			q.stateSlot = &copied
		} else {
			*q.stateSlot = data
		}
	case streamModeEvent:
		if q.count == EventStreamRingSize {
			q.head = (q.head + 1) % EventStreamRingSize
			q.count--
			q.dropped++
		}
		tail := (q.head + q.count) % EventStreamRingSize
		q.ring[tail] = data
		q.count++
	case streamModeUnspecified:
		panic("BUG: streamQueue has unspecified mode")
	}
	q.mu.Unlock()
	q.signal()
}

func (q *streamQueue) finish(end PushEnd) {
	q.mu.Lock()
	if q.finished {
		q.mu.Unlock()
		return
	}
	if q.closedNow {
		q.mu.Unlock()
		return
	}
	end.StreamID = q.sid
	q.finished = true
	q.endPayload = end
	q.mu.Unlock()
	q.signal()
}

func (q *streamQueue) closeNow(reason string) {
	q.mu.Lock()
	if q.closedNow {
		q.mu.Unlock()
		return
	}
	q.closedNow = true
	q.finished = true
	q.stateSlot = nil
	for i := range q.count {
		idx := (q.head + i) % EventStreamRingSize
		q.ring[idx] = PushData{}
	}
	q.head = 0
	q.count = 0
	if !q.endSent && q.endPayload.Reason == "" {
		q.endPayload = PushEnd{
			StreamID: q.sid,
			Reason:   reason,
		}
	}
	q.mu.Unlock()
	q.signal()
}

func (q *streamQueue) failTransport(err error) {
	q.mu.Lock()
	if q.transportErr == nil {
		q.transportErr = err
	}
	q.finished = true
	q.mu.Unlock()
	q.signal()
}

func (q *streamQueue) pop() (data *PushData, end *PushEnd, transportErr error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closedNow {
		if q.endSent {
			return nil, nil, q.transportErr
		}
		q.endSent = true
		copied := q.endPayload
		return nil, &copied, q.transportErr
	}

	switch q.mode {
	case streamModeState:
		if q.stateSlot != nil {
			item := *q.stateSlot
			q.stateSlot = nil
			return &item, nil, nil
		}
	case streamModeEvent:
		if q.count > 0 {
			item := q.ring[q.head]
			q.ring[q.head] = PushData{}
			q.head = (q.head + 1) % EventStreamRingSize
			q.count--
			if q.dropped > 0 {
				item.Dropped += q.dropped
				q.dropped = 0
			}
			return &item, nil, nil
		}
	case streamModeUnspecified:
		panic("BUG: streamQueue has unspecified mode")
	}

	if q.transportErr != nil {
		return nil, nil, q.transportErr
	}
	if q.finished && !q.endSent {
		q.endSent = true
		copied := q.endPayload
		return nil, &copied, nil
	}
	return nil, nil, nil
}

func (q *streamQueue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// ClientStream receives bounded !<sid> data and !<sid> end push frames for one
// open stream on a ClientSession.
//
// Safe for concurrent use by ClientSession's reader and one stream consumer.
type ClientStream struct {
	sid       uint64
	kind      string
	queue     *streamQueue
	dashMu    sync.Mutex
	dashState DashboardSnapshot
	endMu     sync.Mutex
	endInfo   *PushEnd
}

func newClientStream(sid uint64, kind string, initialSnapshot json.RawMessage) (*ClientStream, error) {
	mode, ok := streamModeForKind(kind)
	if !ok {
		return nil, fmt.Errorf("%w: unknown stream kind %q", ErrMalformedFrame, kind)
	}
	cs := &ClientStream{
		sid:   sid,
		kind:  kind,
		queue: newStreamQueue(sid, mode),
	}
	if kind == StreamKindDashboard && len(initialSnapshot) > 0 {
		var snap DashboardSnapshot
		if err := json.Unmarshal(initialSnapshot, &snap); err != nil {
			return nil, fmt.Errorf("decode initial dashboard snapshot: %w", err)
		}
		cs.dashState = snap
	}
	return cs, nil
}

// StreamID returns the server-assigned stream identifier.
func (cs *ClientStream) StreamID() uint64 {
	return cs.sid
}

// Kind returns the negotiated stream kind.
func (cs *ClientStream) Kind() string {
	return cs.kind
}

// Recv waits for the next !<sid> data item on the stream, returning ok=false
// when the stream has ended cleanly or an error if ctx or the transport failed.
func (cs *ClientStream) Recv(ctx context.Context) (PushData, bool, error) {
	for {
		data, end, tErr := cs.queue.pop()
		if data != nil {
			return *data, true, nil
		}
		if end != nil {
			cs.setEndInfo(*end)
			return PushData{}, false, nil
		}
		if tErr != nil {
			return PushData{}, false, tErr
		}
		if _, ok := cs.EndInfo(); ok {
			return PushData{}, false, nil
		}
		select {
		case <-ctx.Done():
			return PushData{}, false, ctx.Err()
		case <-cs.queue.notify:
		}
	}
}

func (cs *ClientStream) setEndInfo(end PushEnd) {
	cs.endMu.Lock()
	if cs.endInfo == nil {
		copied := end
		cs.endInfo = &copied
	}
	cs.endMu.Unlock()
}

// EndInfo reports the !<sid> end metadata once the stream has closed.
func (cs *ClientStream) EndInfo() (PushEnd, bool) {
	cs.endMu.Lock()
	defer cs.endMu.Unlock()
	if cs.endInfo == nil {
		return PushEnd{}, false
	}
	return *cs.endInfo, true
}

// ApplyDashboard applies a dashboard delta PushData frame onto this stream's
// local DashboardSnapshot and returns the updated snapshot.
func (cs *ClientStream) ApplyDashboard(data PushData) (DashboardSnapshot, error) {
	var delta DashboardDelta
	if err := json.Unmarshal(data.Payload, &delta); err != nil {
		return DashboardSnapshot{}, fmt.Errorf("decode dashboard delta: %w", err)
	}
	cs.dashMu.Lock()
	defer cs.dashMu.Unlock()
	cs.dashState = ApplyDashboardDelta(cs.dashState, delta)
	return cs.dashState, nil
}
