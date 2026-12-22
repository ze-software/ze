// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the bound on each VPP reply
// Related: register.go -- openFibVPPWriterOn, which sets the bound on the writer's channel

package fibvpp

import (
	"time"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	// replyTimeoutDefault bounds the wait for one VPP binary-API reply. The
	// default of govpp is 0, which means no bound: the writer waits for each
	// reply under the lifecycle lock, so one lost reply would stop every route,
	// `show fib vpp` and the next reconnect until Ze restarts.
	replyTimeoutDefault = 10 * time.Second
	// replyTimeoutMin is the floor. Zero is not accepted, because it is how
	// govpp spells "no bound".
	replyTimeoutMin = 1 * time.Second
	// replyTimeoutMax is the ceiling the firewall and traffic VPP backends use.
	replyTimeoutMax = 60 * time.Second
)

const replyTimeoutKey = "ze.fib.vpp.reply-timeout"

var _ = env.MustRegister(env.EnvEntry{
	Key:     replyTimeoutKey,
	Type:    "duration",
	Default: "10s",
	Description: "Bound on each VPP binary-API reply fib-vpp waits for, from 1s to 60s; " +
		"a silent VPP fails the call instead of stopping route programming",
})

// vppReplyTimeout returns the bound, held between replyTimeoutMin and
// replyTimeoutMax. A value outside that range is moved to the nearest end and
// never removes the bound. Safe for concurrent use.
func vppReplyTimeout() time.Duration {
	return min(max(env.GetDuration(replyTimeoutKey, replyTimeoutDefault), replyTimeoutMin), replyTimeoutMax)
}
