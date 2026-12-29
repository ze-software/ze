// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: rfc8907_command_test.go -- TestResolveSinglePeer

package server

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// instanceMockReactor has peers in several network instances, as the BGP
// reactor does: Peers answers all of them.
type instanceMockReactor struct {
	mockReactor
	byInstance map[string][]plugin.PeerInfo
}

func (r *instanceMockReactor) PeersInInstance(instance string) []plugin.PeerInfo {
	return r.byInstance[normalizePeerInstance(instance)]
}

// VALIDATES: a command for one peer looks only at the peers of the instance it
// runs in, the default one for a bare command.
// PREVENTS: `request peer <address> ...` refused because red has a peer at the
// same address, and a name of red resolved to an address on which the command
// then changes the peer of the default instance.
//
// MUTATION: in peersOfCommandInstance, answer r.Peers().
func TestResolveSinglePeerStaysInTheCommandInstance(t *testing.T) {
	t.Parallel()
	shared, only := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	inDefault := []plugin.PeerInfo{{Address: shared, Name: "ce-def"}}
	inRed := []plugin.PeerInfo{{Address: shared, Name: "ce-red"}, {Address: only, Name: "ce-only"}}
	reactor := &instanceMockReactor{byInstance: map[string][]plugin.PeerInfo{"": inDefault, testVRFRed: inRed}}
	reactor.peers = append(append([]plugin.PeerInfo{}, inDefault...), inRed...)
	srv := &Server{reactor: reactor}

	for _, tc := range []struct {
		name, instance, selector string
		want                     netip.Addr
		wantErr                  error
	}{
		{"same address, bare", "", "192.0.2.1", shared, nil},
		{"same address, default named", networkinstance.DefaultName, "192.0.2.1", shared, nil},
		{"same address, red", testVRFRed, "192.0.2.1", shared, nil},
		{"name of red, bare", "", "ce-red", netip.Addr{}, dispatch.ErrNoPeerMatchesSelector},
		{"name of red, red", testVRFRed, "ce-only", only, nil},
		{"name of default, red", testVRFRed, "ce-def", netip.Addr{}, dispatch.ErrNoPeerMatchesSelector},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := &dispatch.CommandContext{Server: srv, Peer: tc.selector, Instance: tc.instance}
			got, _, err := dispatch.ResolveSinglePeer(ctx, "teardown")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
