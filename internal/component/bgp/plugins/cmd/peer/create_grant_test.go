// Design: docs/architecture/api/commands.md -- runtime peer creation grants and inherited RIB persistence (C-4, C-8, C-9).
// Related: create.go -- handleBgpPeerCreate, isDeclaredBusEndpoint, addEndpoints.
// Related: save.go -- handleBgpPeerSave, writeCreatedPeerInheritedRIB.
package peer

import (
	"net/netip"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestCreatedPeerIsInCreatorSendScope validates C-4, C-8, AC-6, and AC-21:
// `create bgp peer` extracts the creating participant's authenticated endpoint
// name from ctx.Sender and passes it with every validated `endpoint` grant to
// Reactor.AddDynamicPeerWithGrant without leaking `endpoint` into the BGP peer
// config tree.
//
// VALIDATES: creator identity (`ctx.Sender.Process()`), comma-separated and
// repeated `endpoint` grants, deduplication, and empty creator for operator
// commands.
// PREVENTS: dropping creator or `endpoint` grants before AddDynamicPeerWithGrant
// or injecting an unknown `endpoint` key into the BGP peer config tree.
func TestCreatedPeerIsInCreatorSendScope(t *testing.T) {
	t.Run("process sender passes creator and comma-separated endpoints", func(t *testing.T) {
		reactor := &mockReactor{}
		ctx := newTestContext(reactor)
		srv, ok := ctx.Server.(*pluginserver.Server)
		require.True(t, ok)
		srv.SetBusConfig(plugin.BusConfig{
			Endpoints: map[string]plugin.BusBlock{
				"script-a": {},
				"script-b": {},
			},
		})
		ctx.Sender = plugin.SenderOf("script-a")
		ctx.Peer = "192.0.2.9"

		resp, err := handleBgpPeerCreate(ctx, commandtest.Args(
			"192.0.2.9", "asn", "65002", "local-address", "auto", "endpoint", "script-a,script-b,script-a",
		))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		require.Len(t, reactor.createdGrants, 1)
		got := reactor.createdGrants[0]
		assert.Equal(t, netip.MustParseAddr("192.0.2.9"), got.addr)
		assert.Equal(t, "script-a", got.createdBy)
		assert.Equal(t, []string{"script-a", "script-b"}, got.grantedEndpoints)
		assert.NotContains(t, got.tree, "endpoint", "endpoint is a bus grant, not a BGP peer leaf")
	})

	t.Run("repeated endpoint keywords accumulate in order", func(t *testing.T) {
		reactor := &mockReactor{}
		ctx := newTestContext(reactor)
		srv, ok := ctx.Server.(*pluginserver.Server)
		require.True(t, ok)
		srv.SetBusConfig(plugin.BusConfig{
			Endpoints: map[string]plugin.BusBlock{
				"ep-one": {},
				"ep-two": {},
			},
		})
		ctx.Sender = plugin.SenderOf("ep-one")
		ctx.Peer = "192.0.2.10"

		resp, err := handleBgpPeerCreate(ctx, commandtest.Args(
			"192.0.2.10", "asn", "65002", "local-address", "auto", "endpoint", "ep-one", "endpoint", "ep-two",
		))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		require.Len(t, reactor.createdGrants, 1)
		assert.Equal(t, "ep-one", reactor.createdGrants[0].createdBy)
		assert.Equal(t, []string{"ep-one", "ep-two"}, reactor.createdGrants[0].grantedEndpoints)
	})

	t.Run("operator command passes empty creator", func(t *testing.T) {
		reactor := &mockReactor{}
		ctx := newTestContext(reactor)
		srv, ok := ctx.Server.(*pluginserver.Server)
		require.True(t, ok)
		srv.SetBusConfig(plugin.BusConfig{
			Endpoints: map[string]plugin.BusBlock{"script-b": {}},
		})
		ctx.Sender = plugin.OperatorSender()
		ctx.Peer = "192.0.2.11"

		resp, err := handleBgpPeerCreate(ctx, commandtest.Args(
			"192.0.2.11", "asn", "65002", "local-address", "auto", "endpoint", "script-b",
		))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		require.Len(t, reactor.createdGrants, 1)
		assert.Empty(t, reactor.createdGrants[0].createdBy)
		assert.Equal(t, []string{"script-b"}, reactor.createdGrants[0].grantedEndpoints)
	})
}

// TestPeerCreateEndpointGrantAndValidation verifies C-4 / AC-21: naming ANY
// endpoint not declared in the running configuration refuses the entire
// `create bgp peer` command with an opererr.Error naming that endpoint and
// creates no peer.
//
// VALIDATES: unknown or empty `endpoint` values fail closed before calling
// AddDynamicPeerWithGrant, naming the offending endpoint.
// PREVENTS: creating a peer with a misspelled or undeclared endpoint grant.
func TestPeerCreateEndpointGrantAndValidation(t *testing.T) {
	t.Run("unknown endpoint refuses command and creates no peer", func(t *testing.T) {
		reactor := &mockReactor{}
		ctx := newTestContext(reactor)
		srv, ok := ctx.Server.(*pluginserver.Server)
		require.True(t, ok)
		srv.SetBusConfig(plugin.BusConfig{
			Endpoints: map[string]plugin.BusBlock{"script-a": {}},
		})
		ctx.Sender = plugin.SenderOf("script-a")
		ctx.Peer = "192.0.2.12"

		resp, err := handleBgpPeerCreate(ctx, commandtest.Args(
			"192.0.2.12", "asn", "65002", "local-address", "auto", "endpoint", "script-a,ghost-script",
		))
		require.Error(t, err)
		var oe *opererr.Error
		require.ErrorAs(t, err, &oe)
		assert.Contains(t, err.Error(), "ghost-script")
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Empty(t, reactor.appliedConfigs, "refused creation must create no peer")
		assert.Empty(t, reactor.createdGrants)
	})

	t.Run("empty endpoint segment refused and creates no peer", func(t *testing.T) {
		reactor := &mockReactor{}
		ctx := newTestContext(reactor)
		srv, ok := ctx.Server.(*pluginserver.Server)
		require.True(t, ok)
		srv.SetBusConfig(plugin.BusConfig{
			Endpoints: map[string]plugin.BusBlock{"script-a": {}},
		})
		ctx.Peer = "192.0.2.13"

		resp, err := handleBgpPeerCreate(ctx, commandtest.Args(
			"192.0.2.13", "asn", "65002", "local-address", "auto", "endpoint", "script-a,",
		))
		require.Error(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Empty(t, reactor.appliedConfigs)
	})
}

// TestPeerSaveWritesCreatedPeerInheritedRIB validates C-9: when `update bgp
// config` persists a runtime-created peer that carries inherited `rib` lines,
// it writes the peer's central `bus { participant <path> { rib { ... } } }`
// entry so reloading the saved file yields the same RIB exchange policy.
//
// VALIDATES: handleBgpPeerSave queries CreatedPeerInheritedRIB and
// CreatedPeerBusPath and persists both `to` and `from` lines under
// `bus > participant <path> > rib`.
// PREVENTS: saving a script-created peer without its inherited `rib to disable`
// line, which would silently turn it into a RIB source on the next boot.
func TestPeerSaveWritesCreatedPeerInheritedRIB(t *testing.T) {
	ctx, path := newSaveContext(t, map[string]any{
		"peer1":          configuredPeerTree(),
		"peer-192.0.2.7": runtimePeerTree(),
	})

	mr, ok := ctx.Reactor().(*mockReactor)
	require.True(t, ok)
	createdAddr := netip.MustParseAddr("192.0.2.7")
	mr.inheritedRIB = map[netip.Addr]plugin.BusRIBConfig{
		createdAddr: {
			To:   plugin.BusRIBDisable,
			From: plugin.BusRIBEnable,
		},
	}
	mr.createdBusPath = map[netip.Addr]string{
		createdAddr: "/bgp/peer/peer-192.0.2.7",
	}

	resp, err := handleBgpPeerSave(ctx, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	raw, err := os.ReadFile(path)
	require.NoError(t, err)

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	parsedTree, err := config.NewParser(schema).Parse(string(raw))
	require.NoError(t, err, "saved config with inherited bus participant rib entry must parse cleanly")

	busCfg, err := plugin.ExtractBusConfigFromMap(parsedTree.ToMap())
	require.NoError(t, err)
	part, exists := busCfg.Participants["/bgp/peer/peer-192.0.2.7"]
	require.True(t, exists, "saved config must carry central bus participant entry for created peer")
	assert.Equal(t, plugin.BusRIBDisable, part.Block.RIB.To)
	assert.Equal(t, plugin.BusRIBEnable, part.Block.RIB.From)
}
