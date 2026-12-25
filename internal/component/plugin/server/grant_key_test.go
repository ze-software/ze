// Design: docs/architecture/api/architecture.md -- a bus grant belongs to one copy of a plugin
// Related: grant_key.go -- MayProcessSend and BusGrantPath

package server

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a grant of the bus serves the plugin of that name in the default
// network instance, for a message and for a command that targets a peer.
// PREVENTS: a copy in another instance using the grant of the one the operator
// configured, and a copy with no grant reading as one with no restriction.
//
// MUTATION: answer true from grantName; ignore the second result of
// BusGrantPath in SenderCLIToAll or in findSenderPeerRefusal.
func TestTwoInstancesDoNotShareABusGrant(t *testing.T) {
	const message = "cli:delete bgp peer"
	addr := netip.MustParseAddr("192.0.2.1")
	srv := &Server{}
	require.NoError(t, srv.UpdateDeliveryGraphWithEndpoints(
		disseminationTestNamespace,
		[]DeliveryPeer{{Addr: addr.String(), Name: "edge", Path: "/bgp/peer/edge", SecondaryPaths: []string{"/bgp/ip/" + addr.String()}}},
		[]BusParticipantInput{{
			Path:         plugin.EndpointPath("script"),
			EndpointName: "script",
			Sends:        []rpc.MessageSendDecl{{Message: disseminationMsg("update")}, {Message: message}},
			Receives:     disseminationTestReceives(),
			OwnBlock: plugin.BusBlock{Send: plugin.BusDirectionBlock{
				AllowPresent:   true,
				Allow:          []string{disseminationMsg("update"), message},
				TargetsPresent: true,
				Targets:        []string{"/bgp/peer/edge"},
			}},
			OwnOrigin:             BusOriginWritten,
			OwnSource:             "bus > endpoint script",
			DisseminationExplicit: true,
		}},
	))
	inDefault, inRed := keytest.Default("script"), keytest.Named("red", "script")

	graph := srv.DeliveryGraph()
	assert.True(t, graph.MayProcessSend(addr.String(), inDefault, "update"))
	assert.False(t, graph.MayProcessSend(addr.String(), inRed, "update"))
	assert.False(t, graph.MayProcessSend(addr.String(), instancekey.Key{}, "update"))

	path, held := BusGrantPath(inDefault)
	assert.True(t, held)
	assert.Equal(t, plugin.EndpointPath("script"), path)
	_, held = BusGrantPath(inRed)
	assert.False(t, held)

	command := func(key instancekey.Key) *CommandContext {
		return &CommandContext{Server: srv, Sender: plugin.SenderOf(key), BusCLIMessage: message}
	}
	_, err := PermitSenderPeer(command(inDefault), addr)
	require.NoError(t, err)
	_, err = PermitSenderPeer(command(inRed), addr)
	require.Error(t, err)
	// A name the bus does not hold has no filter: the default copy is then
	// unrestricted, and a copy in another instance has no target at all.
	assert.True(t, SenderCLIToAll(command(keytest.Default("unlisted"))))
	assert.False(t, SenderCLIToAll(command(keytest.Named("red", "unlisted"))))
}

// VALIDATES: a pending removal holds the copy that the reload removed.
// PREVENTS: the removal of one copy blocking the restart or the exit handling
// of the other.
//
// MUTATION: compare key.Name() in removalPendingOf.
func TestPendingRemovalBelongsToOneInstance(t *testing.T) {
	proc := process.NewProcess(plugin.PluginConfig{Name: "script"})
	srv := &Server{removals: map[*process.Process]*pluginRemoval{
		proc: {done: make(chan struct{}), recovering: true},
	}}
	assert.True(t, srv.removalPendingOf(keytest.Default("script")))
	assert.False(t, srv.removalPendingOf(keytest.Named("red", "script")))
}
