// Design: docs/architecture/config/transaction-protocol.md -- an earlier configuration comes back
// Related: operation.go -- leaveOutPeersLeftDown

package plugin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/bgp/configop"
)

// TestPlanOfAReturnLeavesAnIncompletePeerDown plans the end of a `commit confirmed` that
// nobody confirmed, back to a configuration whose peer paris has no remote AS. The start
// left paris down.
//
// VALIDATES: the plan stops the session the commit gave paris, and starts none when the
// commit deleted it. A peer whose group gives the remote AS is complete, so its return is
// a change in place, or an add. The same peers in a commit are planned as any other.
// PREVENTS: a return refused for paris, or one that waits for a listener of a peer that
// does not start, and so keeps the configuration nobody confirmed. A healthy peer of a
// group stopped by a return.
func TestPlanOfAReturnLeavesAnIncompletePeerDown(t *testing.T) {
	const (
		level     = `{"bgp":{"session":{"asn":{"local":"65000"}},`
		paris     = `"peer":{"paris":{"connection":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"192.0.2.3"}}}}}}`
		completed = `"peer":{"paris":{"connection":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"192.0.2.3"}},"session":{"asn":{"remote":"65020"}}}}}}`
		noPeer    = `"peer":{}}}`
		grouped   = `"group":{"transit":{"session":{"asn":{"remote":"65020"}},"peer":{"paris":{"connection":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"192.0.2.3"}}}}}}}}`
		described = `"group":{"transit":{"session":{"asn":{"remote":"65020"}},"peer":{"paris":{"description":"trial","connection":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"192.0.2.3"}}}}}}}}`
		emptied   = `"group":{"transit":{"session":{"asn":{"remote":"65020"}},"peer":{}}}}}`
	)
	peerOperations := func(cause tx.ReloadCause, active, candidate string) []tx.ConfigOperationType {
		ops, err := decomposeBGPOperations(context.Background(), tx.DecomposeRequest{
			TransactionID: "tx", Root: configRootBGP, Origin: tx.ReloadOrigin{Cause: cause},
			ActiveRoot: level + active, CandidateRoot: level + candidate,
			Diff: tx.DiffSection{Root: configRootBGP, Changed: `{"bgp/peer/paris":{},"bgp/group/transit/peer/paris":{}}`},
		})
		require.NoError(t, err)
		var types []tx.ConfigOperationType
		for i := range ops {
			if ops[i].Params.Peer == "paris" {
				types = append(types, ops[i].Type)
			}
		}
		return types
	}
	for _, cause := range []tx.ReloadCause{tx.ReloadReverts, tx.ReloadRejected} {
		require.Equal(t, []tx.ConfigOperationType{configop.RemovePeer}, peerOperations(cause, completed, paris))
		require.Empty(t, peerOperations(cause, noPeer, paris))
		require.Equal(t, []tx.ConfigOperationType{configop.ModifyPeer}, peerOperations(cause, described, grouped))
		require.Equal(t, []tx.ConfigOperationType{configop.AddPeer}, peerOperations(cause, emptied, grouped))
	}
	require.Equal(t, []tx.ConfigOperationType{configop.ModifyPeer}, peerOperations(tx.ReloadApplies, paris, completed))
	require.Equal(t, []tx.ConfigOperationType{configop.AddPeer}, peerOperations(tx.ReloadApplies, noPeer, paris))
}
