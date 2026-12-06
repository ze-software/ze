// Design: docs/architecture/core-design.md -- per-peer OPEN Multiprotocol family selection (Choice 1 Option A)
// Related: peer.go -- Peer.getPluginFamilies
// Related: session_negotiate.go -- offeredMultiprotocol
package reactor

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestPeerOpenFamiliesScopedToAttachedDecodePlugins verifies AC-1 (Choice 1 Option A):
//   - A peer with no explicit `family` block and no attached decode plugin gets an
//     empty offeredMultiprotocol list so capability.Negotiate activates RFC 4271
//     implicit ipv4/unicast (offering no unrelated loaded decode plugins).
//   - A peer attaching a decode plugin receives ONLY that attached plugin's decode
//     families, never unrelated loaded decode plugins.
//   - A peer with an explicit `family` block advertises its configured families
//     unchanged regardless of loaded or attached decode plugins.
func TestPeerOpenFamiliesScopedToAttachedDecodePlugins(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	work, cancelWork := context.WithCancel(t.Context())
	defer cancelWork()

	const (
		attachedPluginName  = "test-attached-decode"
		unrelatedPluginName = "test-unrelated-decode"
	)

	registerDecodePlugin := func(name, famName string, afi uint16, safi uint8) {
		require.NoError(t, registry.Register(registry.Registration{
			Name:       name,
			Sends:      testAllBGPSendDecls(),
			Receives:   testAllBGPReceiveDecls(),
			CLIHandler: func([]string) int { return 0 },
			RunEngine: func(conn net.Conn) int {
				client := sdk.NewWithConn(name, selectedRefreshSocketConn{conn})
				defer func() { _ = client.Close() }()
				client.OnConfigure(func([]sdk.ConfigSection) error { return nil })
				_ = client.Run(work, &sdk.Registration{
					Sends:    testAllBGPSendDecls(),
					Receives: testAllBGPReceiveDecls(),
					Families: []sdk.FamilyDecl{{
						Name: famName,
						Mode: "decode",
						AFI:  afi,
						SAFI: safi,
					}},
				})
				return 0
			},
		}))
	}

	registerDecodePlugin(attachedPluginName, family.IPv6Unicast.String(), uint16(family.AFIIPv6), uint8(family.SAFIUnicast))
	registerDecodePlugin(unrelatedPluginName, family.IPv6Multicast.String(), uint16(family.AFIIPv6), uint8(family.SAFIMulticast))

	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
		Plugins: []plugin.PluginConfig{
			{Name: attachedPluginName, Run: attachedPluginName, Internal: true, Encoder: plugin.EncodingJSON},
			{Name: unrelatedPluginName, Run: unrelatedPluginName, Internal: true, Encoder: plugin.EncodingJSON},
		},
	}, &reactorAPIAdapter{r: r})
	require.NoError(t, err)
	srv.SetBusConfig(plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			attachedPluginName:  {},
			unrelatedPluginName: {},
		},
	})
	srv.SetProcessSpawner(&selectedRefreshSpawner{ctx: work})
	r.SetPluginServer(srv)

	require.NoError(t, srv.StartWithContext(work))
	t.Cleanup(func() {
		srv.Stop()
		join, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer stop()
		require.NoError(t, srv.Wait(join))
	})
	require.NoError(t, srv.WaitForStartupComplete(work))

	// Sanity check: both decode families are registered globally on the server.
	globalFams := srv.GetDecodeFamilies()
	require.Contains(t, globalFams, family.IPv6Unicast.String())
	require.Contains(t, globalFams, family.IPv6Multicast.String())

	// Peer 1: no explicit family block, no attached decode plugin (blocks all sends/receives).
	unattachedSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, 65001, 0x01020304)
	unattachedSettings.Name = "unattached"
	unattachedSettings.BusPath = "/bgp/peer/unattached"
	unattachedSettings.Bus = plugin.BusBlock{
		Send:    plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true},
		Receive: plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true},
	}
	unattachedSettings.OwnBus = unattachedSettings.Bus

	// Peer 2: no explicit family block, attaches only attachedPluginName.
	attachedSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.11"), 65000, 65002, 0x01020304)
	attachedSettings.Name = "attached"
	attachedSettings.BusPath = "/bgp/peer/attached"
	attachedSettings.Bus = plugin.BusBlock{
		Send: plugin.BusDirectionBlock{
			AllowPresent:   true,
			Allow:          []string{"bgp:update"},
			TargetsPresent: true,
			Targets:        []string{"/bus/endpoint/" + attachedPluginName},
		},
		Receive: plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true},
	}
	attachedSettings.OwnBus = attachedSettings.Bus

	// Peer 3: explicit family block (ipv4/multicast), even with attachedPluginName attached.
	explicitSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.12"), 65000, 65003, 0x01020304)
	explicitSettings.Name = "explicit"
	explicitSettings.BusPath = "/bgp/peer/explicit"
	explicitSettings.Bus = attachedSettings.Bus
	explicitSettings.OwnBus = attachedSettings.Bus
	explicitSettings.Capabilities = []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIMulticast},
	}

	require.NoError(t, r.AddPeer(unattachedSettings))
	require.NoError(t, r.AddPeer(attachedSettings))
	require.NoError(t, r.AddPeer(explicitSettings))

	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	unattachedPeer := r.peers[unattachedSettings.PeerKey()]
	attachedPeer := r.peers[attachedSettings.PeerKey()]
	explicitPeer := r.peers[explicitSettings.PeerKey()]
	r.mu.Unlock()

	t.Run("unattached_peer_gets_implicit_ipv4_unicast", func(t *testing.T) {
		assert.Empty(t, unattachedPeer.getPluginFamilies())
		s := unattachedPeer.newSession()
		open, err := s.buildOpen(unattachedSettings, unattachedSettings.Capabilities)
		require.NoError(t, err)

		caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
		require.NoError(t, err)
		for _, c := range caps {
			assert.NotEqual(t, capability.CodeMultiprotocol, c.Code(),
				"unattached peer without family block must not advertise unrelated plugin families")
		}

		nc := negotiateAgainstMirror(t, open)
		require.NotNil(t, nc)
		assert.Equal(t, []family.Family{family.IPv4Unicast}, nc.Families(),
			"empty Multiprotocol list must activate RFC 4271 implicit ipv4/unicast")
	})

	t.Run("attached_peer_gets_only_its_attached_decode_plugin_families", func(t *testing.T) {
		assert.Equal(t, []string{family.IPv6Unicast.String()}, attachedPeer.getPluginFamilies())
		s := attachedPeer.newSession()
		open, err := s.buildOpen(attachedSettings, attachedSettings.Capabilities)
		require.NoError(t, err)

		nc := negotiateAgainstMirror(t, open)
		require.NotNil(t, nc)
		assert.Equal(t, []family.Family{family.IPv6Unicast}, nc.Families(),
			"peer attaching a decode plugin must negotiate only that plugin's families")
	})

	t.Run("explicit_family_block_stays_unchanged", func(t *testing.T) {
		s := explicitPeer.newSession()
		open, err := s.buildOpen(explicitSettings, explicitSettings.Capabilities)
		require.NoError(t, err)

		nc := negotiateAgainstMirror(t, open)
		require.NotNil(t, nc)
		assert.Equal(t, []family.Family{family.IPv4Multicast}, nc.Families(),
			"explicitly configured family block must override attached plugin decode families")
	})
}
