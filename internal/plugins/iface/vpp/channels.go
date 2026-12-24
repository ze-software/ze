// Design: docs/research/vpp-deployment-reference.md -- one GoVPP channel per request in flight
// Overview: ifacevpp.go -- acquireChannel, which opens the set
// Related: apply_view.go -- the view of a commit, which sends its requests here
//
// A GoVPP channel carries one request at a time: a second goroutine that uses it
// takes the reply of the first, and the first then fails or waits forever. A
// commit, a VPP reconnect, `show interface` and the monitor all call this
// backend from their own goroutines, so each request gets its own channel.

package ifacevpp

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
)

// channelSet is an api.Channel that any number of goroutines can use together.
// The embedded channel carries the subscriptions and the compatibility checks,
// which wait for no reply, and never a request.
type channelSet struct {
	api.Channel
	open func() (api.Channel, error)
	// generation names the connection to VPP, and fails when there is none. Nil
	// means one connection that never ends, which is what a test channel has.
	generation func() (uint64, error)

	mu      sync.Mutex
	idle    []openChannel // each one has no reply outstanding
	timeout *time.Duration
	closed  bool
}

var _ api.Channel = (*channelSet)(nil)

// openChannel is a channel and the connection it was opened on.
type openChannel struct {
	api.Channel
	generation uint64
}

// newChannelSet answers a set over base, which it owns from now on. open makes
// the channels the requests use. The caller MUST Close the set.
func newChannelSet(base api.Channel, open func() (api.Channel, error)) *channelSet {
	return &channelSet{Channel: base, open: open}
}

// connection names the connection to VPP that a request made now would use, or
// answers iface.ErrBackendNotConnected.
func (s *channelSet) connection() (uint64, error) {
	if s.generation == nil {
		return 0, nil
	}
	generation, err := s.generation()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", iface.ErrBackendNotConnected, err)
	}
	return generation, nil
}

// lost answers nil while the connection called generation is the one in use, and
// iface.ErrBackendNotConnected once it is gone.
func (s *channelSet) lost(generation uint64) error {
	now, err := s.connection()
	if err != nil {
		return err
	}
	if now != generation {
		return fmt.Errorf("ifacevpp: the connection of this request ended, and Ze has a new one: %w", iface.ErrBackendNotConnected)
	}
	return nil
}

// take answers a channel with no reply outstanding, on the connection in use.
// allow, when it is not nil, can refuse that connection. The caller MUST give
// the channel to release or Close it.
func (s *channelSet) take(allow func(generation uint64) error) (openChannel, error) {
	generation, err := s.connection()
	if err != nil {
		return openChannel{}, err
	}
	if allow != nil {
		if err := allow(generation); err != nil {
			return openChannel{}, err
		}
	}
	idle, found, timeout, err := s.takeIdle(generation)
	if err != nil {
		return openChannel{}, err
	}
	if found {
		return idle, nil
	}
	ch, err := s.open()
	if err != nil {
		if gone := s.lost(generation); gone != nil {
			return openChannel{}, fmt.Errorf("%w: %w", gone, err)
		}
		return openChannel{}, err
	}
	// The channel is on this connection only if the connection is still in use.
	if err := s.lost(generation); err != nil {
		ch.Close()
		return openChannel{}, err
	}
	if timeout != nil {
		ch.SetReplyTimeout(*timeout)
	}
	return openChannel{Channel: ch, generation: generation}, nil
}

// takeIdle answers an idle channel of the connection called generation, if there
// is one, and the reply limit for a new one. It closes the idle channels of an
// earlier connection, which carry nothing any more.
func (s *channelSet) takeIdle(generation uint64) (openChannel, bool, *time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return openChannel{}, false, nil, errBackendClosed
	}
	for len(s.idle) > 0 {
		last := len(s.idle) - 1
		ch := s.idle[last]
		s.idle = s.idle[:last]
		if ch.generation == generation {
			return ch, true, s.timeout, nil
		}
		ch.Close()
	}
	return openChannel{}, false, s.timeout, nil
}

// release takes ch back after its last reply. A channel whose request failed is
// closed, because its reply can still arrive and answer the next request.
func (s *channelSet) release(ch openChannel, failure error) {
	if failure != nil {
		ch.Close()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		ch.Close()
		return
	}
	s.idle = append(s.idle, ch)
}

// explain says which failure of a request sent on generation means that VPP did
// not answer, and which one that the connection is gone. It counts the first. A
// refusal is an answer, and stays as it is.
func (s *channelSet) explain(generation uint64, failure error) error {
	if failure == nil {
		return nil
	}
	if unanswered(failure) {
		return failure // The first cause: a connection lost after it is another event.
	}
	if _, refused := errors.AsType[api.VPPApiError](failure); refused {
		return failure
	}
	if errors.Is(failure, core.ErrReplyTimeout) {
		iface.CountBackendTimeout()
		return fmt.Errorf("%w: %w", iface.ErrBackendTimeout, failure)
	}
	if errors.Is(failure, core.ErrNotConnected) {
		return fmt.Errorf("%w: %w", iface.ErrBackendNotConnected, failure)
	}
	if gone := s.lost(generation); gone != nil {
		return fmt.Errorf("%w: %w", gone, failure)
	}
	return failure
}

func (s *channelSet) SendRequest(msg api.Message) api.RequestCtx {
	return s.sendRequest(msg, nil)
}

// sendRequest sends msg on the connection in use, unless allow refuses it.
func (s *channelSet) sendRequest(msg api.Message, allow func(uint64) error) api.RequestCtx {
	ch, err := s.take(allow)
	if err != nil {
		return unsentRequest{err: err}
	}
	return &setRequest{set: s, ch: ch, reply: ch.SendRequest(msg)}
}

func (s *channelSet) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	return s.sendDump(msg, nil)
}

// sendDump sends the dump msg on the connection in use, unless allow refuses it.
func (s *channelSet) sendDump(msg api.Message, allow func(uint64) error) api.MultiRequestCtx {
	ch, err := s.take(allow)
	if err != nil {
		return unsentDump{err: err}
	}
	return &setDump{set: s, ch: ch, replies: ch.SendMultiRequest(msg)}
}

// SetReplyTimeout applies to the channels opened after it.
func (s *channelSet) SetReplyTimeout(timeout time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timeout = &timeout
	for _, ch := range s.idle {
		ch.SetReplyTimeout(timeout)
	}
}

// Close closes every channel that waits for no reply. One that waits is closed
// when its request ends.
func (s *channelSet) Close() {
	s.mu.Lock()
	idle := s.idle
	s.idle = nil
	s.closed = true
	s.mu.Unlock()
	for _, ch := range idle {
		ch.Close()
	}
	s.Channel.Close()
}

// setRequest is one request in flight. ReceiveReply ends it.
type setRequest struct {
	set   *channelSet
	ch    openChannel
	reply api.RequestCtx
}

func (r *setRequest) ReceiveReply(msg api.Message) error {
	err := r.reply.ReceiveReply(msg)
	r.set.release(r.ch, err)
	return r.set.explain(r.ch.generation, err)
}

// setDump is one dump in flight. The caller MUST call ReceiveReply until it
// answers true or an error, which ends the dump.
type setDump struct {
	set     *channelSet
	ch      openChannel
	replies api.MultiRequestCtx
}

func (d *setDump) ReceiveReply(msg api.Message) (bool, error) {
	last, err := d.replies.ReceiveReply(msg)
	if last || err != nil {
		d.set.release(d.ch, err)
	}
	return last, d.set.explain(d.ch.generation, err)
}

// unsentRequest answers the error that kept a request from being sent.
type unsentRequest struct{ err error }

func (r unsentRequest) ReceiveReply(api.Message) error { return r.err }

// unsentDump answers the error that kept a dump from being sent.
type unsentDump struct{ err error }

func (d unsentDump) ReceiveReply(api.Message) (bool, error) { return false, d.err }
