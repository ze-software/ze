// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- the deadline of the caller, held on the channel
// Related: timeout_linux.go -- newGovppOps, which installs the bound of one round trip
// Related: backend_linux.go -- applyOnChannel, the one caller

//go:build linux

package trafficvpp

import (
	"context"
	"time"

	"go.fd.io/govpp/api"
)

// deadlineChannel ends the requests of one Apply at the deadline of its caller.
// ReceiveReply takes no context, so each request gets the time that is left as
// its reply timeout when that is less than the bound of one round trip. Past the
// deadline it sends nothing: VPP did not get that request.
type deadlineChannel struct {
	api.Channel
	deadline  time.Time
	roundTrip time.Duration
}

// boundByDeadline answers ch, held to the deadline of ctx when ctx has one.
func boundByDeadline(ctx context.Context, ch api.Channel) api.Channel {
	deadline, ok := ctx.Deadline()
	if !ok {
		return ch
	}
	return &deadlineChannel{Channel: ch, deadline: deadline}
}

// SetReplyTimeout sets the bound of one round trip.
func (c *deadlineChannel) SetReplyTimeout(timeout time.Duration) {
	c.roundTrip = timeout
	c.Channel.SetReplyTimeout(timeout)
}

// SendRequest sends msg, or answers context.DeadlineExceeded past the deadline.
func (c *deadlineChannel) SendRequest(msg api.Message) api.RequestCtx {
	if !c.allowRequest() {
		return unsentRequest{}
	}
	return c.Channel.SendRequest(msg)
}

// SendMultiRequest is SendRequest for a request with several replies.
func (c *deadlineChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if !c.allowRequest() {
		return unsentMultiRequest{}
	}
	return c.Channel.SendMultiRequest(msg)
}

// allowRequest installs the reply timeout of the next request, and reports false
// when no time is left for one. A zero timeout is GoVPP's spelling of "wait
// forever", so it is never installed.
func (c *deadlineChannel) allowRequest() bool {
	left := time.Until(c.deadline)
	if left <= 0 {
		return false
	}
	c.Channel.SetReplyTimeout(min(left, c.roundTrip))
	return true
}

// unsentRequest is the reply of a request that was not sent.
type unsentRequest struct{}

func (unsentRequest) ReceiveReply(api.Message) error { return context.DeadlineExceeded }

// unsentMultiRequest is unsentRequest for a request with several replies.
type unsentMultiRequest struct{}

func (unsentMultiRequest) ReceiveReply(api.Message) (bool, error) {
	return false, context.DeadlineExceeded
}
