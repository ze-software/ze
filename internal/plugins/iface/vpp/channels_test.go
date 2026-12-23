// Design: docs/research/vpp-deployment-reference.md -- one GoVPP channel per request in flight

package ifacevpp

import (
	"errors"
	"sync"
	"testing"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
)

// oneAtATime is a channel that refuses a request while another is in flight, as
// the GoVPP contract does for its channels.
type oneAtATime struct {
	progChannel
	mu     sync.Mutex
	busy   bool
	mixed  bool
	closed bool
	fail   error
}

func (c *oneAtATime) begin() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy || c.closed {
		c.mixed = true
	}
	c.busy = true
}

func (c *oneAtATime) SendRequest(api.Message) api.RequestCtx {
	c.begin()
	return &oneReply{ch: c}
}

func (c *oneAtATime) SendMultiRequest(api.Message) api.MultiRequestCtx {
	c.begin()
	return &twoReplies{ch: c}
}

func (c *oneAtATime) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

func (c *oneAtATime) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy = false
}

type oneReply struct{ ch *oneAtATime }

func (r *oneReply) ReceiveReply(api.Message) error {
	r.ch.end()
	return r.ch.fail
}

type twoReplies struct {
	ch   *oneAtATime
	seen int
}

func (r *twoReplies) ReceiveReply(api.Message) (bool, error) {
	r.seen++
	if r.seen < 2 {
		return false, nil
	}
	r.ch.end()
	return true, nil
}

// openedChannels records the channels a set opens.
type openedChannels struct {
	mu   sync.Mutex
	all  []*oneAtATime
	fail error
}

func (o *openedChannels) open() (api.Channel, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	ch := &oneAtATime{fail: o.fail}
	o.all = append(o.all, ch)
	return ch, nil
}

// TestRequestsInFlightNeverShareAChannel covers a commit that reads the
// interfaces while another goroutine reads them too.
//
// VALIDATES: a dump, the requests inside its loop, and the dumps of other
// goroutines each have a channel of their own, and a channel is used again.
// PREVENTS: a reply given to the wrong request, which fails the commit or
// leaves it waiting forever.
func TestRequestsInFlightNeverShareAChannel(t *testing.T) {
	opened := &openedChannels{}
	set := newChannelSet(&oneAtATime{}, opened.open)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 50 {
				dump := set.SendMultiRequest(&interfaces.SwInterfaceDump{})
				for {
					last, err := dump.ReceiveReply(&interfaces.SwInterfaceDetails{})
					if err != nil {
						t.Errorf("dump: %v", err)
						return
					}
					if last {
						break
					}
					if err := set.SendRequest(&interfaces.CreateLoopback{}).ReceiveReply(&interfaces.CreateLoopbackReply{}); err != nil {
						t.Errorf("request inside the dump: %v", err)
					}
				}
			}
		})
	}
	group.Wait()
	if len(opened.all) > 16 {
		t.Errorf("the set opened %d channels for at most 16 requests in flight", len(opened.all))
	}
	set.Close()
	for i, ch := range opened.all {
		if ch.mixed {
			t.Errorf("channel %d carried two requests at once", i)
		}
		if !ch.closed {
			t.Errorf("channel %d is open after Close", i)
		}
	}
}

// TestChannelOfAFailedRequestIsNotUsedAgain covers a reply that comes too late.
//
// VALIDATES: the channel is closed, and a closed set answers its own error.
func TestChannelOfAFailedRequestIsNotUsedAgain(t *testing.T) {
	broken := errors.New("reply timeout")
	opened := &openedChannels{fail: broken}
	set := newChannelSet(&oneAtATime{}, opened.open)
	for range 2 {
		if err := set.SendRequest(&interfaces.CreateLoopback{}).ReceiveReply(&interfaces.CreateLoopbackReply{}); !errors.Is(err, broken) {
			t.Fatalf("request = %v, want the reply timeout", err)
		}
	}
	if len(opened.all) != 2 || !opened.all[0].closed {
		t.Errorf("the set opened %d channels, want 2 with the first one closed", len(opened.all))
	}
	set.Close()
	if _, err := set.SendMultiRequest(&interfaces.SwInterfaceDump{}).ReceiveReply(&interfaces.SwInterfaceDetails{}); !errors.Is(err, errBackendClosed) {
		t.Errorf("dump on a closed set = %v, want errBackendClosed", err)
	}
}
