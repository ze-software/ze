// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- the deadline of the caller, held on the channel
// Related: deadline_linux.go -- deadlineChannel, which these tests drive
// Related: timeout_linux_test.go -- recordingChannel

//go:build linux

package trafficvpp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/env"
)

// silentChannel is a VPP that accepts every request and answers none: each reply
// ends at the reply timeout, as in GoVPP.
type silentChannel struct {
	recordingChannel
	sent int
}

func (c *silentChannel) SendRequest(api.Message) api.RequestCtx {
	c.sent++
	return silentRequest{c}
}

func (c *silentChannel) SendMultiRequest(api.Message) api.MultiRequestCtx {
	c.sent++
	return silentMultiRequest{c}
}

type silentRequest struct{ channel *silentChannel }

func (r silentRequest) ReceiveReply(api.Message) error {
	time.Sleep(r.channel.timeout)
	return core.ErrReplyTimeout
}

type silentMultiRequest struct{ channel *silentChannel }

func (r silentMultiRequest) ReceiveReply(api.Message) (bool, error) {
	time.Sleep(r.channel.timeout)
	return false, core.ErrReplyTimeout
}

// VALIDATES: an apply on a silent VPP ends at the deadline of its caller, for a
// reply timeout above and below that deadline, and says that VPP did not answer.
// PREVENTS: a commit that leaves backend vpp and fails, because VPP took the
// whole apply budget with replies that never came.
func TestApplyOnASilentVPPEndsAtTheCallersDeadline(t *testing.T) {
	for _, replyTimeout := range []string{"60s", "2s"} {
		t.Run(replyTimeout, func(t *testing.T) {
			t.Setenv("ze.traffic.vpp.reply-timeout", replyTimeout)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			synctest.Test(t, func(t *testing.T) {
				const callerWaits = 5 * time.Second
				ctx, cancel := context.WithTimeout(t.Context(), callerWaits)
				defer cancel()
				start := time.Now()
				b := newOpsBackend()
				b.mu.Lock()
				defer b.mu.Unlock()
				err := b.applyOnChannel(ctx, &silentChannel{}, map[string]traffic.InterfaceQoS{})
				if !errors.Is(err, traffic.ErrDataplaneUnreachable) {
					t.Errorf("apply = %v, want one that wraps traffic.ErrDataplaneUnreachable", err)
				}
				if took := time.Since(start); took > callerWaits {
					t.Errorf("the apply took %s, and its caller waits %s", took, callerWaits)
				}
			})
		})
	}
}

// VALIDATES: past the deadline no request is sent, and the last one before it
// waits only for the time that is left.
// PREVENTS: a request VPP carries out although the apply says it was not sent.
func TestDeadlineChannelSendsNothingPastTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		vpp := &silentChannel{}
		ch := boundByDeadline(ctx, vpp)
		ch.SetReplyTimeout(2 * time.Second)

		for _, want := range []error{core.ErrReplyTimeout, core.ErrReplyTimeout, core.ErrReplyTimeout, context.DeadlineExceeded} {
			if err := ch.SendRequest(nil).ReceiveReply(nil); !errors.Is(err, want) {
				t.Fatalf("reply = %v, want %v", err, want)
			}
		}
		if _, err := ch.SendMultiRequest(nil).ReceiveReply(nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("reply of a multi-request = %v, want %v", err, context.DeadlineExceeded)
		}
		if vpp.sent != 3 {
			t.Errorf("VPP got %d requests, want 3", vpp.sent)
		}
		if vpp.timeout != time.Second {
			t.Errorf("the last reply timeout is %s, want the 1s that was left", vpp.timeout)
		}
	})
}

// VALIDATES: a caller with no deadline keeps the bound of one round trip alone.
func TestNoDeadlineLeavesTheChannelAsItIs(t *testing.T) {
	vpp := &silentChannel{}
	if got := boundByDeadline(context.Background(), vpp); got != vpp {
		t.Errorf("boundByDeadline = %v, want the channel it was given", got)
	}
}

// VALIDATES: a caller past its deadline waited for VPP, so VPP is unreachable. A
// canceled caller is the daemon that stops, and says nothing about VPP.
// PREVENTS: a commit that cannot leave a silent VPP, and a stop of Ze that is
// reported as a dead VPP.
func TestUnreachedTellsADeadlineFromAStop(t *testing.T) {
	expired, cancelExpired := context.WithTimeout(context.Background(), 0)
	defer cancelExpired()
	<-expired.Done()
	if err := unreached(expired, core.ErrReplyTimeout); !errors.Is(err, traffic.ErrDataplaneUnreachable) {
		t.Errorf("unreached past the deadline = %v, want one that wraps traffic.ErrDataplaneUnreachable", err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := unreached(stopped, core.ErrReplyTimeout); errors.Is(err, traffic.ErrDataplaneUnreachable) {
		t.Errorf("unreached of a stop = %v, want one that says nothing about VPP", err)
	}
}
