// Design: docs/architecture/forked-route-install.md -- the bound of a bgp-rib route request
// Related: rib_remote.go -- the metric feed, whose silence has the same bound
// Related: rib_l3vpn_nonbgp.go -- the sinks of the VRFs that run no BGP
package rib

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The failures of a route request that end the plugin. endedMessage adds the command
// that starts it again.
const (
	routeRequestProblem = "The BGP RIB sent route changes to the engine and got no answer, so it stops and the engine withdraws its routes."
	routeSendProblem    = "The BGP RIB could not send route changes to the engine, because their connection did not take them in time. It stops and the engine withdraws its routes."
	routeRefusedProblem = "The engine refused route changes of the BGP RIB, so the BGP RIB stops and the engine withdraws its routes."
)

// routeClient is the plugin connection as one routeinstall.Sink of bgp-rib uses it. The
// engine drops a request without an answer when its request queue stays full, and the
// sink waits as long as the plugin runs. routeClient ends the plugin after
// metricSilenceMax instead. It does not send an unanswered batch again: the engine serves
// each request in a goroutine of its own, so a late first copy could undo a later change
// of a route. It ends the plugin also when the batch was never sent (requestNotSent): an
// engine that took no message for that long is stuck. A batch that the engine refused has
// its answer, and the sink repeats it. When the sink gives up, it calls Close, which
// reports the refusal.
//
// NOT safe for concurrent use. Each sink MUST have its own, and Flush sends one request
// at a time.
type routeClient struct {
	ctx             context.Context // The run context of the sink.
	plugin          *sdk.Plugin
	networkInstance string                 // Of the error report. Empty names the default one.
	table           uint32                 // The route table of the sink, for the cause.
	failure         *atomic.Pointer[error] // The first cause that ended the plugin.
	ended           error                  // Set at the first deadline. No later try is sent.
	refused         error                  // Why the last request failed with no deadline. Nil after one that succeeded.
}

func (c *routeClient) RouteInstall(ctx context.Context, routes []rpc.RouteInstallEntry) (installed uint32, err error) {
	err = c.send(ctx, "install", func(ctx context.Context) (callErr error) {
		installed, callErr = c.plugin.RouteInstall(ctx, routes)
		return callErr
	})
	return installed, err
}

func (c *routeClient) RouteRemove(ctx context.Context, routes []rpc.RouteRemoveEntry) (removed uint32, err error) {
	err = c.send(ctx, "remove", func(ctx context.Context) (callErr error) {
		removed, callErr = c.plugin.RouteRemove(ctx, routes)
		return callErr
	})
	return removed, err
}

// Close ends the plugin. The sink calls it when it gives up on a request, and nothing
// else does.
func (c *routeClient) Close() error {
	if c.refusalEndsPlugin() {
		c.report(routeRefusedProblem, c.refused)
	}
	return c.plugin.Close()
}

// refusalEndsPlugin reports whether the last request failed while the plugin and its
// connection were good. A deadline leaves refused nil, because send reported it.
func (c *routeClient) refusalEndsPlugin() bool {
	if c.refused == nil {
		return false
	}
	if c.ctx.Err() != nil {
		return false
	}
	return !metricConnectionClosed(c.refused)
}

// send runs call under the bound. A deadline ends the plugin, and the cause says which
// one it was: the answer did not come within the bound, the request never got the
// connection, or its write timed out, which closes the connection. The sink handles any
// other error.
func (c *routeClient) send(ctx context.Context, op string, call func(context.Context) error) error {
	if c.ended != nil {
		return c.ended
	}
	bounded, cancel := context.WithTimeout(ctx, metricSilenceMax)
	defer cancel()
	c.refused = nil
	start := time.Now()
	err := call(bounded)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return err // The plugin stops.
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		c.refused = fmt.Errorf("route table %d: the engine did not accept a route %s: %w", c.table, op, err)
		return err
	}
	problem := routeSendProblem
	switch {
	case metricAnswerLate(err):
		problem = routeRequestProblem
		c.ended = fmt.Errorf("route table %d: the engine did not answer a route %s for %s: %w", c.table, op, elapsed, err)
	case requestNotSent(err):
		c.ended = fmt.Errorf("route table %d: a route %s was not sent, because other messages held the connection for %s: %w", c.table, op, elapsed, err)
	default: // The write timed out.
		c.ended = fmt.Errorf("route table %d: a route %s could not be sent whole, tried for %s: %w", c.table, op, elapsed, err)
	}
	c.report(problem, c.ended)
	_ = c.plugin.Close() //nolint:errcheck // the cause is kept, and the plugin ends
	return c.ended
}

// report logs the failure, keeps its cause for the exit status and raises the error
// report. The caller MUST close the connection after it, not before.
func (c *routeClient) report(problem string, cause error) {
	logger().Error(endedMessage(problem, c.plugin), "code", codeRemoteMetricFailure, "error", cause)
	c.failure.CompareAndSwap(nil, &cause)
	raiseEngineFailure(c.ctx, c.plugin, c.networkInstance, problem)
}
