// Design: docs/research/l2tpv2-ze-integration.md -- frames that arrive beside the PPP channel
// Related: session_run.go -- readFrames fills the same queue from the channel
// Related: start_session.go -- StartSession.HandedFrames

package ppp

import "sync"

// frameQueueDepth is how many received frames wait for the session goroutine.
const frameQueueDepth = 4

// protocolOctets is the length of an uncompressed PPP Protocol field.
const protocolOctets = 2

// FrameQueue carries received control frames to one PPP session. The session's
// channel reader fills it, and the transport hands it the frames that reached
// the transport instead of the channel, such as the first LCP
// Configure-Request of a peer that did not wait for the channel to exist.
//
// Safe for concurrent use. The session that takes the queue closes it; a queue
// that no session took needs no close.
type FrameQueue struct {
	frames chan []byte

	// mu orders Hand against close: a send on a closed channel panics.
	mu     sync.Mutex
	closed bool
}

// NewFrameQueue answers an empty queue for one session.
func NewFrameQueue() *FrameQueue {
	return &FrameQueue{frames: make(chan []byte, frameQueueDepth)}
}

// Hand queues a copy of one PPP frame as it was on the wire, with or without
// the Address and Control fields and with a compressed or full Protocol field.
// It never blocks. It reports false when it dropped the frame, because the
// queue is full or closed or the length is not one a PPP frame can have; the
// peer's restart timer then repeats the request (RFC 1661 Section 4.6).
func (q *FrameQueue) Hand(frame []byte) bool {
	// RFC 1662 Section 3.1: the All-Stations Address 0xFF and the Unnumbered
	// Information Control field 0x03.
	if len(frame) >= 2 {
		if frame[0] == 0xFF && frame[1] == 0x03 {
			frame = frame[2:]
		}
	}
	if len(frame) == 0 {
		return false
	}
	// RFC 1661 Section 6.5: a Protocol field compressed to one octet is odd,
	// and the first octet of a full one is even.
	lead := 0
	if frame[0]&1 == 1 {
		lead = 1
	}
	size := lead + len(frame)
	if size < protocolOctets {
		return false
	}
	if size > MaxFrameBufLen {
		return false
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	buf := getFrameBuf()
	buf[0] = 0
	copy(buf[lead:], frame)
	select {
	case q.frames <- buf[:size]:
		return true
	default:
		putFrameBuf(buf)
		return false
	}
}

// Len reports how many frames wait for the session.
func (q *FrameQueue) Len() int { return len(q.frames) }

// close ends the queue. Frames already queued stay readable.
func (q *FrameQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.closed = true
	close(q.frames)
}
