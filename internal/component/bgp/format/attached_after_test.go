// Design: docs/architecture/api/json-format.md -- where a feed attached by a reload starts.
package format

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the JSON state event carries attached-after as a decimal string,
// above the width of a JavaScript number, and omits it when it is zero.
// PREVENTS: a forked receive store that never learns where its feed starts.
func TestStateCarriesAttachedAfter(t *testing.T) {
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.48"), AttachedAfter: 1<<53 + 1}
	var event struct {
		BGP map[string]any `json:"bgp"`
	}
	require.NoError(t, json.Unmarshal(AppendStateChange(nil, &peer, rpc.SessionStateUp, rpc.ReasonAttached, nil, plugin.EncodingJSON), &event))
	require.Equal(t, "9007199254740993", event.BGP["attached-after"])

	peer.AttachedAfter = 0
	require.NotContains(t, string(AppendStateChange(nil, &peer, rpc.SessionStateUp, "", nil, plugin.EncodingJSON)), "attached-after")
}

// VALIDATES: the JSON down of a session that never came up says so with a boolean,
// and the down of any other session has no such member.
// PREVENTS: a forked bgp-gr that retains for a connection whose session never came up.
func TestStateCarriesNegotiatedOnly(t *testing.T) {
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.48"), NegotiatedOnly: true}
	var event struct {
		BGP map[string]any `json:"bgp"`
	}
	require.NoError(t, json.Unmarshal(AppendStateChange(nil, &peer, rpc.SessionStateDown, rpc.ReasonTCPFailure, nil, plugin.EncodingJSON), &event))
	require.Equal(t, true, event.BGP["negotiated-only"])

	peer.NegotiatedOnly = false
	require.NotContains(t, string(AppendStateChange(nil, &peer, rpc.SessionStateDown, rpc.ReasonTCPFailure, nil, plugin.EncodingJSON)), "negotiated-only")
}
