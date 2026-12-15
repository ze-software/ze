// Design: docs/architecture/cli/command-verbs.md -- explicit targets for actions.
package peer

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type resetTestReactor struct {
	mockReactor
	plugin.ReactorBoundForwardCoordinator
	hard [][2]uint64
	in   [][2]uint64
}

func (r *resetTestReactor) ResetBGPSession(_ netip.Addr, sender plugin.Sender) (plugin.BGPSessionResetResult, error) {
	owner, session := sender.Destination()
	r.hard = append(r.hard, [2]uint64{owner, session})
	return plugin.BGPSessionResetQueued, nil
}

func (r *resetTestReactor) SendRefreshBound(_ context.Context, _ *selector.Selector, _ uint16, _ uint8, sender plugin.Sender) error {
	owner, session := sender.Destination()
	r.in = append(r.in, [2]uint64{owner, session})
	return nil
}

// TestResetScopeRequiresLiteralSelection proves the bare prefix cannot reset peers.
// VALIDATES: The registered YANG subtree has no default destructive command.
// PREVENTS: A missing selector falling through to every BGP peer.
func TestResetScopeRequiresLiteralSelection(t *testing.T) {
	reactor := &resetTestReactor{}
	ctx := newDispatchContext(reactor)
	ctx.Sender = plugin.OperatorSender()
	for _, line := range []string{resetPath, resetPath + " external", resetPath + " peer-group", resetPath + " all extra"} {
		_, err := ctx.Dispatcher().Dispatch(ctx, line)
		require.Error(t, err, line)
	}
	assert.Empty(t, reactor.hard)
}

// TestResetExternalUsesConfiguredFamily exercises a down external peer and an up eBGP peer.
// VALIDATES: Selection uses configured families and distinguishes a queue receipt from a skip.
// PREVENTS: eBGP reset touching iBGP peers or omitting a down matching peer.
func TestResetExternalUsesConfiguredFamily(t *testing.T) {
	address := netip.MustParseAddr("192.0.2.1")
	ipv4, ok := family.LookupFamily("ipv4/unicast")
	require.True(t, ok)
	reactor := &resetTestReactor{peers: []plugin.PeerInfo{
		{Name: "up", Address: address, PeerOwner: 3, DestinationSession: 8, PeerAS: rpc.RemoteASOf(65001),
			State: plugin.PeerStateEstablished, ConfiguredFamilies: []family.Family{ipv4}},
		{Name: "idle", Address: address.Next(), PeerAS: rpc.RemoteASOf(65002), ConfiguredFamilies: []family.Family{ipv4}},
		{Name: "internal", Address: address.Next().Next(), IsIBGP: true, PeerAS: rpc.RemoteASOf(65003), ConfiguredFamilies: []family.Family{ipv4}},
		{Name: "other-family", Address: address.Next().Next().Next(), PeerAS: rpc.RemoteASOf(65004)},
	}}
	ctx := newDispatchContext(reactor)
	ctx.Sender = plugin.OperatorSender()
	response, err := ctx.Dispatcher().Dispatch(ctx, resetPath+" external ipv4 unicast")
	require.NoError(t, err)
	assert.Equal(t, [][2]uint64{{3, 8}}, reactor.hard)
	data, ok := response.Data.(plugin.Map)
	require.True(t, ok, "the answer is not a peers envelope: %#v", response.Data)
	assert.Equal(t, 2, data["peers-selected"])
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok, "the envelope holds no peer rows: %#v", data[fieldPeers])
	require.Len(t, rows, 2)
	assert.Equal(t, resetResultQueued, rows[0][resetFieldResult])
	assert.Equal(t, resetResultSkipped, rows[1][resetFieldResult])
}

// TestResetPeerGroupSoftInBindsOriginalSession uses two configured groups.
// VALIDATES: A named group refreshes only its eligible matching session.
// PREVENTS: A group refresh from following a peer address to a replacement.
func TestResetPeerGroupSoftInBindsOriginalSession(t *testing.T) {
	address := netip.MustParseAddr("192.0.2.1")
	ipv4, ok := family.LookupFamily("ipv4/unicast")
	require.True(t, ok)
	configured := []family.Family{ipv4}
	reactor := &resetTestReactor{peers: []plugin.PeerInfo{
		{Name: "first", GroupName: "transit", Address: address, PeerOwner: 7, DestinationSession: 10, State: plugin.PeerStateEstablished,
			ConfiguredFamilies: configured, NegotiatedFamilies: configured, NegotiatedRouteRefresh: true},
		{Name: "sibling", GroupName: "other", Address: address, PeerOwner: 9, DestinationSession: 11, State: plugin.PeerStateEstablished,
			ConfiguredFamilies: configured, NegotiatedFamilies: configured, NegotiatedRouteRefresh: true},
	}}
	ctx := newDispatchContext(reactor)
	ctx.Sender = plugin.OperatorSender()
	response, err := ctx.Dispatcher().Dispatch(ctx, resetPath+" peer-group soft in transit ipv4 unicast")
	require.NoError(t, err)
	assert.Equal(t, [][2]uint64{{7, 10}}, reactor.in)
	// A reset answers its peer rows under "peers" beside the selection
	// figures, unlike `show bgp peer`, whose answer is the rows themselves.
	data, ok := response.Data.(plugin.Map)
	require.True(t, ok, "the answer is not a peers envelope: %#v", response.Data)
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok, "the envelope holds no peer rows: %#v", data[fieldPeers])
	require.NotEmpty(t, rows, "the envelope carries no row")
	assert.Equal(t, resetResultAsked, rows[0][resetFieldResult])
}
