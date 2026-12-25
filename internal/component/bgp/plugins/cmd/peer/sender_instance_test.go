// Design: docs/architecture/api/commands.md -- a bus grant belongs to one copy of a plugin
// Related: create.go -- handleBgpPeerCreate
// Related: session_facts.go -- selectPeerEntries

package peer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: a plugin of another network instance creates no peer.
// PREVENTS: the created peer granting send access to the plugin of that name in
// the default instance, which did not ask for it.
//
// MUTATION: drop the BusGrantPath check of handleBgpPeerCreate.
func TestPeerCreateRefusesAnotherInstance(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newTestContext(reactor)
	ctx.Sender = plugin.SenderOf(keytest.Named("red", "script-a"))
	ctx.Peer = "192.0.2.9"

	resp, err := handleBgpPeerCreate(ctx, commandtest.Args("192.0.2.9", "asn", "65002", "local-address", "auto"))
	require.ErrorContains(t, err, "network instance red")
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Empty(t, reactor.createdGrants)
}

// VALIDATES: a plugin of another network instance sees no peer.
// PREVENTS: it reading the peers that the bus grants to the plugin of that name
// in the default instance.
//
// MUTATION: ignore the second result of BusGrantPath in selectPeerEntries.
func TestPeerInspectionRefusesAnotherInstance(t *testing.T) {
	ctx := newTestContext(&mockReactor{})
	ctx.Sender = plugin.SenderOf(keytest.Named("red", "script-a"))
	ctx.BusCLIMessage = showBGPPeerBusMessage

	entries, resp, err := selectPeerEntries(ctx, nil, nil, showBGPPeerBusMessage)
	require.ErrorContains(t, err, "network instance red")
	require.NotNil(t, resp)
	assert.Empty(t, entries)
}
