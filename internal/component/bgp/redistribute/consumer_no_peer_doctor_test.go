// Design: docs/guide/redistribution.md -- no-peer redistribution incidents.
package redistribute

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// An empty update-route result means this announcement reached no peer.
// Successful admission of the next route must preserve that incident.
func TestBGPConsumerNoPeerRaisesRedistribution(t *testing.T) {
	dispatcher := &consumerDiagnosticDispatcher{output: &rpc.UpdateRouteOutput{Warnings: []string{"family not negotiated"}}}
	consumer := NewBGPConsumer(dispatcher)
	entry := redistribute.RouteEntry{Protocol: bgpAcceptedFixtureProtocol(t), Prefix: "203.0.113.0/24", Peer: "192.0.2.7"}
	consumer.InjectRoute(t.Context(), family.IPv4Unicast, entry)

	require.Len(t, dispatcher.issues, 1)
	issue := dispatcher.issues[0]
	require.Equal(t, rpc.ReportError, issue.Severity)
	require.Equal(t, codeBGPRedistributionFailure, issue.Code)
	require.Equal(t, "ze show bgp peer list", issue.Fix)
	for _, fact := range []string{"announce", "ipv4/unicast", entry.Prefix, entry.Peer, "no BGP peer", "family not negotiated"} {
		require.Contains(t, issue.Message, fact)
	}

	dispatcher.output = &rpc.UpdateRouteOutput{Announced: 1}
	entry.Prefix = "198.51.100.0/24"
	consumer.InjectRoute(t.Context(), family.IPv4Unicast, entry)
	require.Len(t, dispatcher.issues, 1, "successful admission changed the earlier incident")
}
