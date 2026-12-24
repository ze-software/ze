// Design: docs/research/vpp-deployment-reference.md -- the time limit on each VPP answer

package vpp

import (
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/env"
)

// limitedChannel records each limit set on it, and whether a request came
// before the first one.
type limitedChannel struct {
	api.Channel
	limits    []time.Duration
	unlimited bool
}

func (c *limitedChannel) SendRequest(api.Message) api.RequestCtx {
	c.unlimited = c.unlimited || len(c.limits) == 0
	return nil
}

func (c *limitedChannel) SetReplyTimeout(limit time.Duration) { c.limits = append(c.limits, limit) }
func (c *limitedChannel) Close()                              {}

// TestReplyDeadlineClamps covers the values an operator can write.
//
// VALIDATES: AC-6 -- the limit is 10s when unset, and always from 1s to 60s.
// PREVENTS: a 0 that switches the limit off, which GoVPP reads as "wait forever".
func TestReplyDeadlineClamps(t *testing.T) {
	for set, want := range map[string]time.Duration{
		"":       10 * time.Second,
		"1s":     time.Second,
		"25s":    25 * time.Second,
		"60s":    60 * time.Second,
		"61s":    60 * time.Second,
		"999ms":  time.Second,
		"0s":     time.Second,
		"-5s":    time.Second,
		"banana": 10 * time.Second,
	} {
		t.Run(set, func(t *testing.T) {
			t.Setenv(replyTimeoutKey, set)
			env.ResetCache()
			t.Cleanup(env.ResetCache)
			if got := ReplyTimeout(); got != want {
				t.Errorf("ReplyTimeout() with %q = %s, want %s", set, got, want)
			}
		})
	}
}

// TestNewChannelInstallsReplyDeadline covers every user of a VPP channel at the
// one place that makes them.
//
// VALIDATES: AC-1, AC-11 -- the channel has its limit before anyone can use it.
// PREVENTS: a VPP that never answers holding a commit or route delivery forever.
func TestNewChannelInstallsReplyDeadline(t *testing.T) {
	native := &limitedChannel{}
	c := NewConnector("/does/not/matter")
	c.connected, c.conn = true, &recordingConnection{channel: native}
	ch, err := c.NewChannel()
	if err != nil {
		t.Fatalf("NewChannel: %v", err)
	}
	ch.SendRequest(nil)
	if native.unlimited || !slices.Equal(native.limits, []time.Duration{10 * time.Second}) {
		t.Errorf("limits = %v, request before the limit = %t; want one of 10s, set first", native.limits, native.unlimited)
	}
}

// TestRecycledChannelKeepsItsDeadline covers a channel GoVPP hands out again.
//
// VALIDATES: AC-8 -- the limit of the previous user is replaced.
func TestRecycledChannelKeepsItsDeadline(t *testing.T) {
	native := &limitedChannel{}
	c := NewConnector("/does/not/matter")
	c.connected, c.conn = true, &recordingConnection{channel: native}
	for _, left := range []time.Duration{0, 45 * time.Second} {
		ch, err := c.NewChannel()
		if err != nil {
			t.Fatalf("NewChannel: %v", err)
		}
		if got := native.limits[len(native.limits)-1]; got != 10*time.Second {
			t.Errorf("limit = %s, want 10s", got)
		}
		ch.SetReplyTimeout(left)
		ch.Close()
	}
}
