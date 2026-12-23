// Design: docs/research/vpp-deployment-reference.md -- one GoVPP channel per request in flight
// Overview: ifacevpp.go -- ensureChannel, which opens the set
//
// A GoVPP channel carries one request at a time: a second goroutine that uses it
// takes the reply of the first, and the first then fails or waits forever. A
// commit, a VPP reconnect, `show interface` and the monitor all call this
// backend from their own goroutines, so each request gets its own channel.

package ifacevpp

import (
	"sync"
	"time"

	"go.fd.io/govpp/api"
)

// channelSet is an api.Channel that any number of goroutines can use together.
// The embedded channel carries the subscriptions and the compatibility checks,
// which wait for no reply, and never a request.
type channelSet struct {
	api.Channel
	open func() (api.Channel, error)

	mu      sync.Mutex
	idle    []api.Channel // each one has no reply outstanding
	timeout *time.Duration
	closed  bool
}

var _ api.Channel = (*channelSet)(nil)

// newChannelSet answers a set over base, which it owns from now on. open makes
// the channels the requests use. The caller MUST Close the set.
func newChannelSet(base api.Channel, open func() (api.Channel, error)) *channelSet {
	return &channelSet{Channel: base, open: open}
}

// take answers a channel with no reply outstanding. The caller MUST give it to
// release or Close it.
func (s *channelSet) take() (api.Channel, error) {
	s.mu.Lock()
	timeout := s.timeout
	if s.closed {
		s.mu.Unlock()
		return nil, errBackendClosed
	}
	if last := len(s.idle) - 1; last >= 0 {
		ch := s.idle[last]
		s.idle = s.idle[:last]
		s.mu.Unlock()
		return ch, nil
	}
	s.mu.Unlock()
	ch, err := s.open()
	if err != nil {
		return nil, err
	}
	if timeout != nil {
		ch.SetReplyTimeout(*timeout)
	}
	return ch, nil
}

// release takes ch back after its last reply. A channel whose request failed is
// closed, because its reply can still arrive and answer the next request.
func (s *channelSet) release(ch api.Channel, failure error) {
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

func (s *channelSet) SendRequest(msg api.Message) api.RequestCtx {
	ch, err := s.take()
	if err != nil {
		return unsentRequest{err: err}
	}
	return &setRequest{set: s, ch: ch, reply: ch.SendRequest(msg)}
}

func (s *channelSet) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	ch, err := s.take()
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
	ch    api.Channel
	reply api.RequestCtx
}

func (r *setRequest) ReceiveReply(msg api.Message) error {
	err := r.reply.ReceiveReply(msg)
	r.set.release(r.ch, err)
	return err
}

// setDump is one dump in flight. The caller MUST call ReceiveReply until it
// answers true or an error, which ends the dump.
type setDump struct {
	set     *channelSet
	ch      api.Channel
	replies api.MultiRequestCtx
}

func (d *setDump) ReceiveReply(msg api.Message) (bool, error) {
	last, err := d.replies.ReceiveReply(msg)
	if last || err != nil {
		d.set.release(d.ch, err)
	}
	return last, err
}

// unsentRequest answers the error that kept a request from being sent.
type unsentRequest struct{ err error }

func (r unsentRequest) ReceiveReply(api.Message) error { return r.err }

// unsentDump answers the error that kept a dump from being sent.
type unsentDump struct{ err error }

func (d unsentDump) ReceiveReply(api.Message) (bool, error) { return false, d.err }
