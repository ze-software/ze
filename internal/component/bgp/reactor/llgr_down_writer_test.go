// Design: docs/guide/graceful-restart.md -- retained routes cross the real peer-DOWN boundary.
// Related: llgr_lifecycle_writer_test.go -- final-writer receipts and asynchronous sent projection.
package reactor

import (
	"bytes"
	"context"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/raw" // The RIB's update-route replay dispatches to a command this registers.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/gr"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestLLGRActualDownKeepsWriterOwner closes the source TCP connection only after
// its route has reached both the real RIB and recipient socket. Actual GR, RS,
// RIB and peer-loop handlers must retain that owner, then advertise LLGR_STALE
// without any intervening withdrawal. No test command marks or retains routes.
// The route keeps its original received UPDATE and connection throughout. The
// resend keeps the writer receipt too when it writes the route itself, which it
// does while the end of the source's session is still being delivered. Later it
// leaves the route to an election (RFC 9494 Section 4.3: "Treat the route as the
// least preferred in route selection"), whose one write has a receipt of its own.
func TestLLGRActualDownKeepsWriterOwner(t *testing.T) {
	for _, restart := range []uint16{0, 3} {
		name := "immediate"
		if restart != 0 {
			name = "timed"
		}
		t.Run(name, func(t *testing.T) {
			peers, srv := llgrDownLiveRouter(t, restart)
			source, receiver := peers[0], peers[1]
			t.Cleanup(func() {
				// Stop GR timers before the SDK and sockets are released.
				for _, peer := range peers {
					peer.peer.reactor.notifyPeerClosed(peer.peer, closeWithReason(rpc.ReasonPeerRemoved))
				}
			})
			// bgp-gr's verdict on the DOWN, as bgp-rr and bgp-rs receive it.
			var verdict atomic.Pointer[retention.Verdict]
			stopVerdicts := source.peer.reactor.api.Subscribe(retention.Namespace, retention.EventType, func(payload any) {
				if v, ok := payload.(*retention.Verdict); ok && v.PeerAddress == source.peer.addrString {
					verdict.Store(v)
				}
			})
			t.Cleanup(stopVerdicts)
			retainsUnicast := func() bool {
				v := verdict.Load()
				return v != nil && slices.Contains(v.Families, family.IPv4Unicast.String())
			}
			raw := []byte{24, 10, 0, 3}
			source.send(t, message.PackTo(&message.Update{
				PathAttributes: []byte{
					0x40, 1, 1, 0, // ORIGIN: IGP.
					0x40, 2, 0, // AS_PATH: empty iBGP path.
					0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP: source.
					0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF.
				},
				NLRI: raw,
			}, nil))
			lowEventually(t, func() bool {
				rows := llgrWriterRoutes(t, srv, "received", source.peer.addrString)
				return len(rows) == 1 && rows[0].Prefix == "10.0.3.0/24" && rows[0].Attributes.StaleLevel == 0
			}, "fresh received control route")
			lowEventually(t, func() bool {
				announced, stale, withdrawn := llgrDownWire(t, receiver, raw)
				return announced == 1 && stale == 0 && withdrawn == 0
			}, "initial control route on recipient TCP")
			lowEventually(t, func() bool {
				return len(llgrWriterRoutes(t, srv, "advertised", receiver.peer.addrString)) == 1
			}, "actual sent projection before DOWN")
			writer := &ownershipRailFixture{destination: receiver.peer}
			receipt := llgrWriterReceipt(t, writer, raw, 0, source.peer)
			owner := llgrWriterOwner(t, writer, raw)
			require.NotZero(t, owner.message)
			require.NotZero(t, owner.connectionID)

			// TCP EOF drives peer_run's Established exit, apiStateObserver,
			// ordered GR/RS/RIB DOWN delivery and GR's own restart timer.
			require.NoError(t, source.remote.Close())
			lowEventually(t, func() bool {
				return source.peer.State() != PeerStateEstablished && retainsUnicast()
			}, "bgp-gr's retention verdict after actual TCP DOWN")
			lowEventually(t, func() bool {
				_, stale, withdrawn := llgrDownWire(t, receiver, raw)
				require.Zero(t, withdrawn, "a later stale announcement cannot excuse a transient withdrawal")
				return stale == 1
			}, "LLGR_STALE control announcement on recipient TCP")
			rows := llgrWriterRoutes(t, srv, "received", source.peer.addrString)
			require.Len(t, rows, 1)
			require.Equal(t, uint8(2), rows[0].Attributes.StaleLevel)
			require.True(t, retainsUnicast(), "the DOWN's retention verdict stands through LLGR entry")
			require.Equal(t, owner, llgrWriterOwner(t, writer, raw),
				"the stale copy is the same received route of the same connection")
			resent := llgrWriterReceipt(t, writer, raw, 0, source.peer)
			if restart == 0 {
				require.Equal(t, receipt, resent, "LLGR resend preserves the actual Session owner's receipt")
			} else {
				require.Greater(t, resent, receipt, "the election wrote the route")
			}
			announced, stale, withdrawn := llgrDownWire(t, receiver, raw)
			require.Equal(t, []int{2, 1, 0}, []int{announced, stale, withdrawn}, "one stale copy after the fresh one")
			require.Equal(t, PeerStateEstablished, receiver.peer.State())
		})
	}
}

// llgrWriterOwner reads who the Session-bound writer table says sent the IPv4 unicast
// route raw, without ADD-PATH.
func llgrWriterOwner(t *testing.T, f *ownershipRailFixture, raw []byte) adjOutPath {
	t.Helper()
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	var path fwdPathKey
	require.NoError(t, fwdPathKeyFor(&path, family.IPv4Unicast, 0, raw, false, scratch[:]))
	f.destination.adjOut.mu.Lock()
	defer f.destination.adjOut.mu.Unlock()
	entry := f.destination.adjOut.routes[adjOutKey{path: path}]
	require.NotNil(t, entry)
	return entry.owner
}

// llgrDownLiveRouter keeps production event delivery and real TCP on both peers.
// The source has receive-only RS/RIB bindings, just like the strict timer fixture.
// extra names further internal plugins to run, which the caller MUST have
// registered.
func llgrDownLiveRouter(t *testing.T, restart uint16, extra ...string) ([]*lowLivePeer, *pluginserver.Server) {
	t.Helper()
	return llgrDownLiveRouterWith(t, restart, func(*PeerSettings) {}, extra...)
}

// llgrDownLiveRouterWith is llgrDownLiveRouter with configure run on the
// settings of each peer before the reactor takes them.
func llgrDownLiveRouterWith(t *testing.T, restart uint16, configure func(*PeerSettings), extra ...string) ([]*lowLivePeer, *pluginserver.Server) {
	t.Helper()
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	settings := []*PeerSettings{
		lowLiveSettings("192.0.2.1", 65000, 65000),
		lowLiveSettings("192.0.2.2", 65000, 65000),
	}
	for i, s := range settings {
		s.RSClient = true
		s.RouteReflectorClient = true
		s.ClusterID = 0x0a0a0a0a
		// The local OPEN advertises 3600; the remote OPEN below advertises 60.
		caps, err := capability.Parse([]byte{64, 6, 0, 120, 0, 1, 1, 0x80, 71, 7, 0, 1, 1, 0x80, 0, 14, 16})
		require.NoError(t, err)
		s.Capabilities = append(s.Capabilities, caps...)
		for _, binding := range []struct{ name, receive string }{
			{"bgp-gr", "open state eor"},
			{"bgp-rib", "update state refresh"},
			{"bgp-rs", "update-received state open-received"},
			{"bgp-adj-rib-in", "update-received state"},
		} {
			grant := testPeerEndpointGrant{
				Name:    binding.name,
				Receive: strings.Fields(binding.receive),
			}
			if i == 1 {
				if binding.name == "bgp-rib" {
					grant.Send = []string{"update", "refresh"}
				} else {
					grant.Send = []string{"update"}
				}
			}
			addTestPeerBusGrant(s, grant)
		}
		configure(s)
		require.NoError(t, r.AddPeer(s))
	}
	// bgp-gr declares policy as a dependency (grDependencies), and the plugin
	// server refuses its Stage 1 unless policy runs too. The daemon's loader
	// adds it (config.ExpandDependencies); this hand-built list names it.
	configs := []plugin.PluginConfig{
		{Name: routepolicy.PluginName, Internal: true, Encoder: "json"},
		{Name: "bgp-gr", Internal: true, Encoder: "json"},
	}
	for _, name := range extra {
		configs = append(configs, plugin.PluginConfig{Name: name, Internal: true, Encoder: "json"})
	}
	srv := flowForwardPluginServer(t, r, configs...)
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	startBorrowedPeers(t, r, srv)
	var peers []*lowLivePeer
	for _, s := range settings {
		peer := r.peers[s.PeerKey()]
		lowEventually(t, func() bool { return peer.currentSession() != nil && peer.SessionState() == fsm.StateActive }, "LLGR peer active")
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })
		remote, err := (&net.Dialer{}).DialContext(t.Context(), "tcp4", listener.Addr().String())
		require.NoError(t, err)
		server, err := listener.Accept()
		require.NoError(t, err)
		require.NoError(t, listener.Close())
		capture := &lowLivePeer{peer: peer, remote: remote, stopped: make(chan struct{})}
		capture.startCapture(t)
		t.Cleanup(func() {
			_ = remote.Close()
			_ = server.Close()
			<-capture.stopped
		})
		require.NoError(t, peer.acceptConnection(server))
		params := []byte{
			2, 6, 65, 4, 0, 0, 0xfd, 0xe8, // ASN4: 65000.
			2, 6, 1, 4, 0, 1, 0, 1, // IPv4 unicast.
			2, 8, 64, 6, byte(restart >> 8), byte(restart), 0, 1, 1, 0x80,
			2, 9, 71, 7, 0, 1, 1, 0x80, 0, 0, 60, // LLST: 60 seconds.
		}
		capture.send(t, message.PackTo(&message.Open{
			Version: 4, MyAS: 65000, HoldTime: 90,
			BGPIdentifier: 0x0a000001 + uint32(len(peers)), OptionalParams: params,
		}, nil))
		lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "LLGR OPEN accepted")
		capture.send(t, message.PackTo(message.NewKeepalive(), nil))
		lowEventually(t, func() bool { return peer.State() == PeerStateEstablished && !peer.pendingSync() }, "LLGR initial sync")
		peers = append(peers, capture)
	}
	return peers, srv
}

// llgrDownWire decodes complete UPDATEs; the community must accompany this NLRI,
// and every withdrawal in the captured TCP history remains visible.
func llgrDownWire(t *testing.T, peer *lowLivePeer, raw []byte) (announced, stale, withdrawn int) {
	t.Helper()
	peer.mu.Lock()
	defer peer.mu.Unlock()
	for _, frame := range peer.frames {
		if frame[18] != 2 {
			continue
		}
		update, err := message.UnpackUpdate(frame[message.HeaderLen:])
		require.NoError(t, err)
		if bytes.Equal(update.WithdrawnRoutes, raw) {
			withdrawn++
		}
		if !bytes.Equal(update.NLRI, raw) {
			continue
		}
		announced++
		_, _, communities, found := attribute.AttrFind(update.PathAttributes, attribute.AttrCommunity)
		if found {
			for offset := 0; offset+4 <= len(communities); offset += 4 {
				if bytes.Equal(communities[offset:offset+4], []byte{0xff, 0xff, 0, 6}) {
					stale++
				}
			}
		}
	}
	return announced, stale, withdrawn
}
