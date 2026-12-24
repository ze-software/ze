// Design: docs/research/vpp-deployment-reference.md -- the time limit on each VPP answer
// Overview: conn.go -- NewChannel, which sets the limit on every channel

package vpp

import (
	"time"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	// defaultReplyTimeout bounds the wait for one VPP answer. GoVPP's own
	// default is 0, which waits forever, and the callers wait while they hold
	// the locks of a commit or of route delivery.
	defaultReplyTimeout = 10 * time.Second
	// minReplyTimeout is above 0 because GoVPP reads 0 as "no limit".
	minReplyTimeout = 1 * time.Second
	maxReplyTimeout = 60 * time.Second
)

// replyTimeoutKey names the setting. firewall-vpp, traffic-vpp and fib-vpp each
// have a setting of their own, which they apply on top of this one.
const replyTimeoutKey = "ze.vpp.reply-timeout"

var _ = env.MustRegister(env.EnvEntry{
	Key:         replyTimeoutKey,
	Type:        "duration",
	Default:     "10s",
	Description: "Longest wait for one VPP answer, from 1s to 60s; a value outside that range becomes the nearest limit, and 0 does not switch the limit off",
})

// ReplyTimeout answers the longest wait for one VPP answer, between 1 and 60
// seconds whatever the setting says. Safe for concurrent use.
func ReplyTimeout() time.Duration {
	return min(max(env.GetDuration(replyTimeoutKey, defaultReplyTimeout), minReplyTimeout), maxReplyTimeout)
}
