// Design: docs/architecture/api/process-protocol.md -- VRF-scoped origin intake and selected destination routing.
// Related: origin_intake.go, reactor_api_selected.go, selected_refresh.go.
package reactor

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestVRFSelectedOriginIntakeValueStampsNetworkInstance(t *testing.T) {
	source, err := newOriginSource(originSourceInput{kind: originSourceLocalBGP})
	require.NoError(t, err)
	build, err := newOriginBuildValue(originBuildInput{
		family:  family.IPv4Unicast,
		native:  []byte{24, 198, 51, 102},
		nextHop: bgptypes.RouteNextHop{Policy: bgptypes.NextHopSelf},
	})
	require.NoError(t, err)
	producer := operatorOriginProducer()

	redPeer := NewPeer(&PeerSettings{
		Address:         netip.MustParseAddr("198.51.100.2"),
		NetworkInstance: "red",
		LocalAS:         65000,
		PeerAS:          65010,
	})
	redPeer.sourceOwner = 41
	redInput := originIntakeValue(producer, source, build, redPeer, 99, rpc.OriginIntakeAnnounce)
	require.Equal(t, "red", redInput.NetworkInstance)

	defaultPeer := NewPeer(&PeerSettings{
		Address: netip.MustParseAddr("192.0.2.2"),
		LocalAS: 65000,
		PeerAS:  65001,
	})
	defaultPeer.sourceOwner = 42
	defaultInput := originIntakeValue(producer, source, build, defaultPeer, 100, rpc.OriginIntakeAnnounce)
	require.Empty(t, defaultInput.NetworkInstance)
}

func TestVRFSelectedDestinationRoutesByNetworkInstance(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	f.peer.settings.NetworkInstance = "red"
	f.api.r.api.UpdateDeliveryGraph("bgp", []busgraph.DeliveryPeer{
		deliveryPeerFromSettings(f.peer.settings),
	})
	key := f.peer.Settings().PeerKey()
	delete(f.api.r.peers, key)
	f.api.r.instances = map[string]*instanceBGPConfig{
		"red": {
			Name:  "red",
			peers: map[netip.AddrPort]*Peer{key: f.peer},
		},
	}

	peer, sess, err := f.api.selectedDestination("red", key.Addr(), f.peer.session.initialReplay.Load(), f.owner)
	require.NoError(t, err)
	require.Same(t, f.peer, peer)
	require.Same(t, f.peer.session, sess)

	_, _, err = f.api.selectedDestination("", key.Addr(), f.peer.session.initialReplay.Load(), f.owner)
	require.ErrorIs(t, err, rpc.ErrSelectedSessionEnded)

	_, _, err = f.api.selectedDestination("blue", key.Addr(), f.peer.session.initialReplay.Load(), f.owner)
	require.ErrorIs(t, err, rpc.ErrSelectedSessionEnded)
}

func TestVRFSelectedCurrentStampsNetworkInstance(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	f.peer.settings.NetworkInstance = "red"

	var captured rpc.CurrentSelectionInput
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	base, err := plugin.NewSelectedOwner(plugin.SenderOf(selectedWriterProcess), done, nil)
	require.NoError(t, err)
	owner, err := base.WithCurrentSelection(func(_ context.Context, input rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
		captured = input
		return &rpc.CurrentSelectionOutput{
			NetworkInstance:    input.NetworkInstance,
			Destination:        input.Destination,
			DestinationSession: input.DestinationSession,
			Cut:                5,
			Results: []rpc.CurrentSelectionResult{{
				Family:          input.Keys[0].Family,
				KeyNLRI:         input.Keys[0].KeyNLRI,
				Revision:        input.Keys[0].Revision,
				Presence:        rpc.CurrentSelectionPresent,
				CurrentRevision: input.Keys[0].Revision,
			}},
		}, nil
	})
	require.NoError(t, err)

	work := selectedWrite{
		output:             selectedOutput{owner: owner},
		session:            f.peer.session,
		destinationSession: f.peer.session.initialReplay.Load(),
		snapshot:           &disseminationSnapshot{peer: f.peer},
		route: rpc.SelectedRoute{
			Family:   "ipv4/unicast",
			KeyNLRI:  []byte{24, 198, 51, 102},
			Revision: 1,
		},
	}
	require.NoError(t, f.api.selectedCurrent(t.Context(), &work))
	require.Equal(t, "red", captured.NetworkInstance)
}
