// Design: docs/architecture/exabgp-bridge.md -- the ExaBGP bridge's `status`
// lists every peer with its RFC 4271 Section 8.2.2 state, read from
// `show bgp peer | extensive`.
//
// VALIDATES: peer detail carries the session's FSM state as state.
// PREVENTS:  a session in opensent reported only as "connecting", which is all
//            the lifecycle state says, so a reader guesses the FSM state.

package peer

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeerDetailCarriesTheFSMState proves the detail row names the FSM state
// the reactor reported, beside the lifecycle state, and that the two differ
// while the open exchange runs.
func TestPeerDetailCarriesTheFSMState(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{{
			Address:  netip.MustParseAddr("192.0.2.1"),
			PeerAS:   rpc.RemoteASOf(65001),
			LocalAS:  65000,
			State:    plugin.PeerStateConnecting,
			FSMState: fsmstate.OpenSent,
		}},
	}

	payload := marshalPeerDetail(t, reactor)
	require.True(t, contains(payload, `"state":"opensent"`), "peer detail = %s, want state opensent", payload)
	require.True(t, contains(payload, `"peer-state":"connecting"`), "peer detail = %s, want peer-state connecting", payload)
	require.True(t, contains(payload, `"state-reason":"none"`), "peer detail = %s, want state-reason none", payload)
	require.False(t, contains(payload, `"fsm-state"`), "peer detail = %s, want no duplicate FSM state", payload)
	require.False(t, contains(payload, `"reason-detail"`), "peer detail = %s, want no empty reason detail", payload)
	require.False(t, contains(payload, `"next-retry"`), "peer detail = %s, want no unused retry time", payload)
}
