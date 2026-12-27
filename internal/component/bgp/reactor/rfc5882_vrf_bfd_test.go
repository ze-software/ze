// Design: docs/architecture/bgp/README.md -- multi-VRF BGP BFD client session sharing
// RFC: standards/rfc/short/rfc5882.md -- Section 4.4 shared BFD session per VRF
// Related: peer_bfd.go -- bfdRequestFor, Peer.startBFDClient

package reactor

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TestMultiHopClientsInAVRFShareOneSession is the reactor half of RFC 5882
// Section 4.4 for multi-VRF BGP BFD clients: bfdRequestFor and Peer.startBFDClient
// stamp the peer's network instance into api.SessionRequest.VRF so a BGP
// multi-hop peer in VRF red joins the VRF red BFD session instead of landing in
// the default VRF or another VRF.
//
// RFC requirement: RFC5882-4.4-1 positive -- "If multiple control protocols
// wish to establish BFD sessions with the same remote system for the same data
// protocol, all MUST share a single BFD session" (RFC 5882 sec 4.4). A BGP
// multi-hop peer in network instance red produces an api.SessionRequest carrying
// VRF="red" and Mode=MultiHop, whose canonical key matches a pinned VRF red
// multi-hop session and differs from VRF blue and the default instance.
//
// MUTATION: omit req.VRF = canonicalInstance(s.NetworkInstance) in
// applyBFDRequestVRF and the BGP peer's request lands in the default VRF ("")
// instead of VRF "red", breaking session sharing in VRF red and making this
// test fail.
func TestMultiHopClientsInAVRFShareOneSession(t *testing.T) {
	peerAddr := netip.MustParseAddr("203.0.113.9")

	redSettings := NewPeerSettings(peerAddr, 65010, 65110, 0x02020202)
	redSettings.NetworkInstance = "red"
	redSettings.BFD = &BFDSettings{Enabled: true, MultiHop: true, Profile: "mh"}

	blueSettings := NewPeerSettings(peerAddr, 65020, 65120, 0x03030303)
	blueSettings.NetworkInstance = "blue"
	blueSettings.BFD = &BFDSettings{Enabled: true, MultiHop: true, Profile: "mh"}

	defSettings := NewPeerSettings(peerAddr, 65000, 65100, 0x01010101)
	defSettings.NetworkInstance = networkinstance.DefaultName
	defSettings.BFD = &BFDSettings{Enabled: true, MultiHop: true, Profile: "mh"}

	redReq := bfdRequestFor(redSettings)
	blueReq := bfdRequestFor(blueSettings)
	defReq := bfdRequestFor(defSettings)

	assert.Equal(t, "red", redReq.VRF)
	assert.Equal(t, api.MultiHop, redReq.Mode)
	assert.Equal(t, peerAddr, redReq.Peer)
	assert.Equal(t, "mh", redReq.Profile)
	assert.Equal(t, "blue", blueReq.VRF)
	assert.Empty(t, defReq.VRF, "default instance must normalize to empty VRF")

	wantRedKey := api.Key{Peer: peerAddr, VRF: "red", Mode: api.MultiHop}
	assert.Equal(t, wantRedKey, redReq.Canonical(api.Topology{}).Key(),
		"BGP multi-hop peer in red must reach the shared VRF red BFD session key")
	assert.NotEqual(t, wantRedKey, blueReq.Canonical(api.Topology{}).Key(),
		"peer in blue must not collide with VRF red")
	assert.NotEqual(t, wantRedKey, defReq.Canonical(api.Topology{}).Key(),
		"default-instance peer must not collide with VRF red")

	// End-to-end through Peer.startBFDClient -> api.Service.EnsureSession.
	var mu sync.Mutex
	var gotRequests []api.SessionRequest
	svc := &fakeBFDService{
		ensureFn: func(req api.SessionRequest) (api.SessionHandle, error) {
			mu.Lock()
			gotRequests = append(gotRequests, req)
			mu.Unlock()
			h := &fakeBFDHandle{key: req.Key(), ch: make(chan api.StateChange, 4)}
			h.ch <- api.StateChange{Key: h.key, State: api.StateDown, Initial: true, When: time.Now()}
			return h, nil
		},
	}
	api.SetService(svc)
	t.Cleanup(func() { api.SetService(nil) })

	redPeer := NewPeer(redSettings)
	bluePeer := NewPeer(blueSettings)
	t.Cleanup(func() {
		redPeer.stopBFDClient()
		bluePeer.stopBFDClient()
	})

	redPeer.startBFDClient()
	bluePeer.startBFDClient()

	mu.Lock()
	require.Len(t, gotRequests, 2)
	assert.Equal(t, "red", gotRequests[0].VRF)
	assert.Equal(t, "blue", gotRequests[1].VRF)
	mu.Unlock()
}
