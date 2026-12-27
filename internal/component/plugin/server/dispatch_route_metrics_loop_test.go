// Design: docs/architecture/route-selection.md -- forked next-hop metric delivery
// Related: dispatch_route_metrics.go
package server

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a RIB in another process learns that a next hop resolves through
// itself, over both transports, and that a missing route is a different answer.
// PREVENTS: route-metrics dropping the reason that the engine's resolver found.
// MUTATION: omit RecursionLoop from the rpc.RouteMetric that opRouteMetrics builds.
func TestRouteMetricsTransportNamesRecursionLoop(t *testing.T) {
	const protocol = "loop-metric-rpc-test"
	redistevents.RegisterProtocol(protocol)
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			client := stateRPCClient(t, direct)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			routes := []rpc.RouteInstallEntry{
				{TableID: networkinstance.DefaultTableID, Protocol: protocol, AFI: 1, SAFI: 1, Prefix: "198.19.233.0/24", NextHop: "198.19.234.1", MetricRecursive: true},
				{TableID: networkinstance.DefaultTableID, Protocol: protocol, AFI: 1, SAFI: 1, Prefix: "198.19.234.0/24", NextHop: "198.19.233.1", MetricRecursive: true},
			}
			_, err := client.RouteInstall(ctx, routes)
			require.NoError(t, err)
			t.Cleanup(func() {
				cleanupCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
				defer done()
				_, err := client.RouteRemove(cleanupCtx, []rpc.RouteRemoveEntry{
					{TableID: networkinstance.DefaultTableID, Protocol: protocol, AFI: 1, SAFI: 1, Prefix: routes[0].Prefix},
					{TableID: networkinstance.DefaultTableID, Protocol: protocol, AFI: 1, SAFI: 1, Prefix: routes[1].Prefix},
				})
				require.NoError(t, err)
			})

			out, err := client.RouteMetrics(ctx, networkinstance.DefaultTableID, []string{"198.19.233.1", "198.19.235.1"})
			require.NoError(t, err)
			require.Equal(t, []rpc.RouteMetric{{RecursionLoop: true}, {}}, out.Distances)
		})
	}
}
