//go:build ze_bfd

// Design: docs/architecture/bfd.md -- clients of one neighbor share one BFD session
// RFC: standards/rfc/short/rfc5882.md -- RFC5882-4.4-1, one session for all control protocols
// Related: peer_bfd.go -- Peer.startBFDClient and bfdRequestFor
// Related: config_bfd_strict_test.go -- TestStrictPeerRequestReachesTheSharedKey, the key alone

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
)

// loopBFDService gives each request to one running engine loop after Canonical,
// the one step of the BFD plugin (pluginService.EnsureSession) that it repeats.
// The plugin also resolves the interface name to a device, which is left out. A
// request with no profile keeps its zero timers, as it does in the plugin.
type loopBFDService struct {
	loop  *engine.Loop
	links []api.Link
}

func (s *loopBFDService) EnsureSession(req api.SessionRequest) (api.SessionHandle, error) {
	return s.loop.EnsureSession(req.Canonical(api.Topology{Links: s.links}))
}

func (s *loopBFDService) ReleaseSession(handle api.SessionHandle) error {
	return s.loop.ReleaseSession(handle)
}

func (s *loopBFDService) Snapshot() []api.SessionState { return s.loop.Snapshot() }

func (s *loopBFDService) SessionDetail(_ string) []api.SessionState { return nil }

func (s *loopBFDService) Profiles() []api.ProfileState { return nil }

// TestRFC5882BGPRequestSharesOneEngineSession opens the BFD client of a BGP peer
// against a running engine loop, then asks for the same neighbor as a protocol
// that names its interface does, and reads what the loop holds.
//
// RFC 5882 Section 4.4: "If multiple control protocols wish to establish BFD
// sessions with the same remote system for the same data protocol, all MUST share
// a single BFD session."
//
// VALIDATES: one session with two references, and the session outlives the BGP
// client for the client that is left.
// PREVENTS: a request of BGP that reaches the same key on paper and a second
// session in the engine. A fake service answers one handle whatever it is asked.
// Limit: Canonical is the one step of the BFD plugin that loopBFDService repeats,
// and resolving the interface name to a device is left out. Both clients are on
// one broadcast link.
//
// RFC requirement: RFC5882-4.4-1 positive -- the request Peer.startBFDClient builds for a peer
// with no BFD interface configured, and a request of another client that names the interface and
// the local address toward the same neighbor, leave one session with two references in a running
// engine loop, and one session with one reference after the BGP client closes.
func TestRFC5882BGPRequestSharesOneEngineSession(t *testing.T) {
	neighbor := netip.MustParseAddr("172.30.0.10")
	local := netip.MustParseAddr("172.30.0.2")
	near, _ := transport.Pair(api.SingleHop, local, neighbor)
	loop := engine.NewLoop(near, clock.RealClock{})
	require.NoError(t, loop.Start())
	t.Cleanup(func() { require.NoError(t, loop.Stop()) })
	svc := &loopBFDService{loop: loop, links: []api.Link{{
		Name:  "uplink",
		VRF:   api.DefaultVRF,
		Addrs: []api.LinkAddress{{Addr: local, Prefix: netip.MustParsePrefix("172.30.0.0/24")}},
	}}}
	api.SetService(svc)
	t.Cleanup(func() { api.SetService(nil) })

	settings := NewPeerSettings(neighbor, 65001, 65003, 1)
	settings.BFD = &BFDSettings{Enabled: true}
	peer := NewPeer(settings)
	t.Cleanup(peer.stopBFDClient)
	peer.startBFDClient()
	alone := loop.Snapshot()
	require.Len(t, alone, 1, "the BGP peer opened a session")
	require.Equal(t, 1, alone[0].Refcount, "BGP is its one client")

	other, err := svc.EnsureSession(api.SessionRequest{
		Peer: neighbor, Local: local, Interface: "uplink", VRF: api.DefaultVRF, Mode: api.SingleHop,
	})
	require.NoError(t, err)

	shared := loop.Snapshot()
	require.Len(t, shared, 1, "two protocols toward one neighbor share one BFD session")
	require.Equal(t, 2, shared[0].Refcount, "the session counts both clients")
	require.Equal(t, alone[0].LocalDiscr, shared[0].LocalDiscr, "it is the session BGP opened")

	peer.stopBFDClient()
	left := loop.Snapshot()
	require.Len(t, left, 1, "the session stays for the client that is left")
	require.Equal(t, 1, left[0].Refcount)
	require.NoError(t, loop.ReleaseSession(other))
}
