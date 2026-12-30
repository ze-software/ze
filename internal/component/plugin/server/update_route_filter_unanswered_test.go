// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 3 and filter-timed-out
// Related: dispatch_registry.go -- classifyBoundUpdateRouteFailure
// Related: dispatch.go -- extractUpdateRouteOutput
// Related: dispatch_update_route_native_test.go -- the two transports

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// updateRoutePlugin starts one plugin whose update-route requests reach handler:
// as a goroutine of the daemon, or over a socket as a forked plugin does.
func updateRoutePlugin(t *testing.T, forked bool, handler dispatch.Handler) *sdk.Plugin {
	t.Helper()
	d := dispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions("send bgp", handler, "send bgp",
		dispatch.RegisterOptions{AcceptsDestinationSession: true, ArgDefs: freeTextArgs()}))
	s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)
	proc := nativeOwnerProcess(t, s)
	client, engine := net.Pipe()
	var p *sdk.Plugin
	if forked {
		p = sdk.NewWithConn(proc.Name(), client)
		conn := plugipc.NewPluginConn(engine, engine)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				request, err := conn.ReadRequest(s.ctx)
				if err != nil {
					return
				}
				s.dispatchPluginRPC(proc, conn, request)
			}
		}()
		t.Cleanup(func() { <-done })
	} else {
		bridge := proc.Bridge()
		bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			t.Error("the internal plugin fell back to JSON")
			return nil, errors.New("unexpected JSON fallback")
		})
		bridge.SetReady()
		p = sdk.NewWithConn(proc.Name(), rpc.NewBridgedConn(client, bridge))
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

// TestUnansweredExportFilterCrossesRPC answers the offers of a refresh as the
// engine does when an export filter gave no answer.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa), for an internal
// and a forked plugin: the failure keeps its cause and the filter's name, and
// drops a replay-result. The two values cross, also beside a route that was sent
// and beside one with a replay transaction. A rejection stays `denied`, and an
// ended session keeps its own cause.
// PREVENTS: a bgp-rib that sends EoRR for a route that no filter judged, or that
// waits again for a filter that hangs.
// Break: drop the ErrExportFilterUnanswered branch of
// classifyBoundUpdateRouteFailure, or FilterTimedOut in extractUpdateRouteOutput.
func TestUnansweredExportFilterCrossesRPC(t *testing.T) {
	const (
		// The engine reads it as bgptypes.SkipPluginFiltersMeta, of a package that
		// the plugin server does not import.
		skipPluginFilters = "skip-plugin-filters"
		destination       = "192.0.2.7"
		session           = 71
	)
	unanswered := fmt.Errorf(`export filter "edge:out" did not answer: %w`, rpc.ErrExportFilterUnanswered)
	prepared := func() *rpc.ReplayResult {
		return &rpc.ReplayResult{Phase: rpc.ReplayPhasePrepared, TxID: 1, Destination: destination,
			DestinationSession: session, Cut: 3, Digest: "deadbeef", Candidate: []byte{0, 0, 0, 0}}
	}
	denied := func() *rpc.ReplayResult {
		return &rpc.ReplayResult{Phase: rpc.ReplayPhaseCommitted, TxID: 1, Destination: destination,
			DestinationSession: session, Cut: 3, Digest: "deadbeef", DenialReceipt: "v1:proof", Denied: true}
	}
	cases := []struct {
		name     string
		result   *plugin.RouteResult
		err      error
		cause    rpc.UpdateRouteFailureCause
		named    error
		timedOut bool
		replay   bool
	}{
		{name: "unanswered", result: &plugin.RouteResult{}, err: unanswered,
			cause: rpc.UpdateRouteFailureFilterUnanswered, named: rpc.ErrExportFilterUnanswered},
		{name: "unanswered at the time limit", result: &plugin.RouteResult{FilterTimedOut: true, ReplayResult: prepared()}, err: unanswered,
			cause: rpc.UpdateRouteFailureFilterUnanswered, named: rpc.ErrExportFilterUnanswered, timedOut: true},
		{name: "sent after a time limit", result: &plugin.RouteResult{Announced: 1, FilterTimedOut: true}, timedOut: true},
		{name: "prepared after a time limit", result: &plugin.RouteResult{FilterTimedOut: true, ReplayResult: prepared()},
			timedOut: true, replay: true},
		{name: "rejected", result: &plugin.RouteResult{ReplayResult: denied()}, replay: true},
		{name: "the session ended", result: &plugin.RouteResult{}, err: errors.Join(unanswered, rpc.ErrTargetSessionRetired),
			cause: rpc.UpdateRouteFailureTargetRetired, named: rpc.ErrTargetSessionRetired},
	}
	for transport, forked := range map[string]bool{"internal": false, "forked": true} {
		for _, tc := range cases {
			t.Run(transport+"/"+tc.name, func(t *testing.T) {
				var meta map[string]any
				p := updateRoutePlugin(t, forked, func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
					meta = ctx.Meta
					if tc.err != nil {
						return &plugin.Response{Status: plugin.StatusError, Error: tc.err.Error(), Data: tc.result}, tc.err
					}
					return &plugin.Response{Status: plugin.StatusDone, Data: tc.result}, nil
				})
				output, err := p.UpdateRouteRequestResult(t.Context(), rpc.UpdateRouteInput{
					PeerSelector: destination, Command: "update text nlri add prefix 10.0.0.0/24",
					Meta:             map[string]any{"replay": true, skipPluginFilters: true},
					DestinationOwner: 17, DestinationSession: session})
				require.Equal(t, true, meta[skipPluginFilters], "the engine reads the bool true")
				require.NotNil(t, output)
				require.Equal(t, tc.cause, output.FailureCause)
				require.Equal(t, tc.timedOut, output.FilterTimedOut)
				require.Equal(t, tc.replay, output.ReplayResult != nil)
				if tc.named == nil {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, tc.named)
				require.Contains(t, err.Error(), `"edge:out"`, "the text names the filter")
			})
		}
	}
}
