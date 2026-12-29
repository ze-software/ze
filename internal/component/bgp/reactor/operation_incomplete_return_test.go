// Design: docs/architecture/config/transaction-protocol.md -- an earlier configuration comes back
// Related: operation.go -- runningPeerSettings
// Related: ../plugin/operation_incomplete_return_test.go -- the plan of a return

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeerLeftDownIsKnownInItsInstance asks for the running settings of a peer edge that
// the start left down in network instance red.
//
// VALIDATES: the operation of the commit that completes it finds a configured peer with no
// session. A peer edge of the default instance, which nothing configures, is no such peer.
// PREVENTS: a commit that completes a peer of an instance refused with "is not running",
// and a peer of one instance taken for the peer of another with its name.
func TestPeerLeftDownIsKnownInItsInstance(t *testing.T) {
	t.Cleanup(func() { infra.SetBGPPeerSummarizer(nil) })
	infra.SetBGPPeerSummarizer(func(*config.Tree) (infra.BGPPeerSummaries, error) {
		return infra.BGPPeerSummaries{Incomplete: []infra.BGPIncompletePeer{{Instance: "red", Name: "edge"}}}, nil
	})
	adapter := &reactorAPIAdapter{r: New(&Config{})}
	modify := &rpc.ConfigOperation{
		Type: configop.ModifyPeer, NetworkInstance: "red",
		Target: rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "edge", NetworkInstance: "red"},
	}
	settings, err := adapter.runningPeerSettings(modify)
	require.NoError(t, err)
	require.Nil(t, settings)

	modify.NetworkInstance, modify.Target.NetworkInstance = "", ""
	_, err = adapter.runningPeerSettings(modify)
	require.ErrorContains(t, err, "is not running")
}
