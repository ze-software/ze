package peer

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBgpHealthRowNamesKnownASOnly proves that a `show bgp | status` row carries
// the peer's AS under `remote-as` as a number when it is known, and no `remote-as`
// at all for a dynamic peer whose OPEN has not arrived (and that
// `show bgp peer health` gets the ordinary refusal of a peer no one holds). Method: encode the rows as JSON, the bytes an operator
// reads, so a RemoteAS written into the row as a struct (which encodes as `{}`)
// cannot pass.
func TestBgpHealthRowNamesKnownASOnly(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
			{Address: netip.MustParseAddr("192.0.2.2"), State: plugin.PeerStatePassive},
		},
	}

	resp, err := handleBgpOverview(newTestContext(reactor), peerViewArgs(pipeOpStatus))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, rows, 2)

	known, err := json.Marshal(rows[0][fieldRemoteAS])
	require.NoError(t, err)
	assert.Equal(t, "65001", string(known), "a known AS is written as its number under remote-as")

	_, named := rows[1][fieldRemoteAS]
	assert.False(t, named, "a peer whose AS is not yet known carries no remote-as, never AS 0 or {}")
	assert.NotContains(t, rows[0], "as", "retired key 'as' must not reappear")

	// In `show bgp peer health` the word `health` is the default name key's
	// value, which no peer holds, so it gets the refusal of `| limit name health`.
	ctx := newDispatchContext(reactor)
	formerResp, formerErr := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer health")
	require.Error(t, formerErr)
	assertUnmatchedPeer(t, formerErr, "health", "show bgp peer | limit name 192.0.2.1")
	require.NotNil(t, formerResp)
	assert.Contains(t, formerResp.Error, "fix: show bgp peer | limit name 192.0.2.1")
}
