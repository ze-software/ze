// Design: docs/guide/graceful-restart.md -- LLGR entry inside the session-down handler.
// Related: real_rib_test.go -- the registered RIB engine these commands reach.
// Related: rfc9494_llgr_entry_test.go -- the same entry with a receive-only source.
package gr

import (
	"context"
	"encoding/json"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a source that is also an ordinary destination of the RIB enters
// LLGR inside its own session-down handler, with Restart Time 0 and a nonzero
// Long-Lived Stale Time, although the RIB has not seen the DOWN and the engine
// already refuses every write to the ended session. The eligible route is kept
// at stale level 2 with LLGR_STALE, and the NO_LLGR route is gone.
// PREVENTS: the wait in which the GR plugin's handler holds the RIB command
// loop until the thirty-second command budget ends, because the cleanup joined
// the output of a destination that only the RIB's own, later DOWN retires.
func TestLLGREntryCompletesWhileItsSourceIsAnEndedDestination(t *testing.T) {
	for _, path := range rfc9494Paths {
		t.Run(path.name, func(t *testing.T) {
			// RFC 4271 Section 9.1.2 excludes a route whose next hop does not
			// resolve, so the received next hop needs a covering route before
			// the RIB selects the paths and offers them to its destinations.
			connected := netip.MustParsePrefix("192.0.2.0/24")
			igp := redistevents.RegisterProtocol("gr-ended-destination-igp")
			locrib.Default().Insert(family.IPv4Unicast, connected, locrib.Path{Source: igp, Metric: 10})
			t.Cleanup(func() { locrib.Default().Remove(family.IPv4Unicast, connected, igp, 0) })

			gp, rib := newGRWithRealRIB(t)
			var ended atomic.Bool
			var refused atomic.Uint32
			written := make(chan struct{}, 16)
			rib.engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
				switch method {
				case rpc.MethodDispatchCommand:
					return &rpc.DispatchCommandOutput{Status: rpc.StatusDone}, nil
				case rpc.MethodSelectRoutes:
				default:
					return nil, pluginengine.ErrUnhandledRPC
				}
				var input rpc.SelectRoutesInput
				if err := json.Unmarshal(params, &input); err != nil {
					return nil, err
				}
				if ended.Load() {
					refused.Add(1)
					return &rpc.SelectRoutesOutput{Results: []rpc.SelectedRouteResult{},
						FailureCause: rpc.SelectedFailureSessionEnded}, nil
				}
				output := &rpc.SelectRoutesOutput{Results: make([]rpc.SelectedRouteResult, len(input.Routes))}
				for i, route := range input.Routes {
					outcome := rpc.SelectedWritten
					if route.Kind == rpc.SelectedRouteAbsent {
						outcome = rpc.SelectedAbsent
					}
					output.Results[i] = rpc.SelectedRouteResult{Family: route.Family, KeyNLRI: route.KeyNLRI,
						Revision: route.Revision, CurrentRevision: route.Revision, Outcome: outcome}
					written <- struct{}{}
				}
				return output, nil
			})
			// The engine's UP names this peer as an ordinary destination of the
			// RIB, which the fixture's receive-only attachment does not.
			rib.event(map[string]any{
				"type": "state", "state": "up", "reason": rpc.ReasonAttached, "selected-destination": true,
				"peer-owner": rib.source.owner, "connection-id": strconv.FormatUint(rib.source.connectionID, 10),
				"destination-session": strconv.FormatUint(rib.session, 10),
				"peer":                map[string]any{"remote": map[string]any{"address": rib.source.peer(), "as": 65001}, "local": map[string]any{"as": 65000}},
			})
			gp.peerCaps[rib.source.owner] = testCap(0, famIPv4)
			gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
				{Family: family.IPv4Unicast, ForwardState: true, LLST: 3600},
			}}
			declareLocalLLGR(gp, rib.source, family.IPv4Unicast)
			rib.received("18c63364", grReceivedAttrs)
			rib.received("18c63365", grReceivedAttrs+"c00804ffff0007")
			for range 2 {
				select {
				case <-written:
				case <-rib.ctx.Done():
					t.Fatal("the source never became a destination holding both routes")
				}
			}

			// The engine ends the session before any plugin sees the DOWN. The
			// fixture's command context ends before the RIB's own thirty-second
			// budget, so a cleanup that waits for this session fails the test.
			ended.Store(true)
			rfc9494Down(t, gp, path.structured)
			require.Equal(t, uint32(1), refused.Load(), "the RIB sends an ended session nothing after its definite refusal")
			rib.requireStale("198.51.100.0/24", 2)
			require.Contains(t, rib.communities("198.51.100.0/24"), uint32(0xffff0006))
			require.Empty(t, rib.routes("198.51.101.0/24"))

			rib.down()
			rib.requireStale("198.51.100.0/24", 2)
		})
	}
}
