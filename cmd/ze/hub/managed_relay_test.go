// Design: docs/architecture/fleet-config.md -- what the daemon lends its hub client to run a command of the hub
// Related: managed_relay.go -- wireManagedRelay, liveRelayGrant and relayLocalAuthorizer
// Related: managed_owner.go -- the relay slots every client of the daemon shares

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// acceptRelayConfiguration makes the configuration of a device whose hub client
// block holds grant the accepted one, as a reload does.
func acceptRelayConfiguration(t *testing.T, grant string) {
	t.Helper()
	tree, err := zeconfig.ParseTreeForValidation(`bus { hub {
	client edge-01 { address 192.0.2.1; port 1791; secret "edge-device-secret-of-at-least-32-characters"; ` + grant + ` }
} }
`)
	require.NoError(t, err)
	storeAcceptedConfigTree(tree)
}

// VALIDATES: spec-fleet-9 AC-3 and AC-14 in the daemon: the grant is the one of
// the configuration the daemon runs at that moment, `show fleet | status` reads
// the same one, and a grant that a reload removed is gone with that reload.
// PREVENTS: a hub that keeps the rights of the configuration before the last.
//
// MUTATION: keep the first grant in liveRelayGrant whatever the tree is.
func TestLiveRelayGrantFollowsTheConfiguration(t *testing.T) {
	previous := acceptedConfigTree.Swap(nil)
	t.Cleanup(func() { acceptedConfigTree.Store(previous) })
	owner := newManagedClientOwner(nil, nil)
	profile := func() string {
		name, _ := liveRelayGrant().Profile()
		reported, _ := owner.target().ClientState().RelayGrant.Profile()
		assert.Equal(t, name, reported)
		return name
	}

	assert.Empty(t, profile(), "a daemon with no configuration yet grants nothing")
	acceptRelayConfiguration(t, "relay-profile read-only;")
	assert.Equal(t, "read-only", profile())
	acceptRelayConfiguration(t, "relay-profile admin;")
	assert.Equal(t, "admin", profile())
	acceptRelayConfiguration(t, "relay-profile nosuch;")
	assert.Empty(t, profile())
	acceptRelayConfiguration(t, "")
	assert.Empty(t, profile())
}

// VALIDATES: a daemon lends its hub client every part a command of the hub needs,
// and no authorizer until it accepted its own users and profiles.
// PREVENTS: a command of the hub judged with the profiles of no configuration.
//
// MUTATION: answer liveLocalAuthorizer{} always from relayLocalAuthorizer.
func TestWireManagedRelay(t *testing.T) {
	resetAAABundleForTest(t)
	var client managed.ClientConfig
	wireManagedRelay(&client, &pluginserver.Server{})

	require.NotNil(t, client.RelayGrant)
	assert.Nil(t, client.Relay.Dispatcher(), "this server has no dispatcher yet")
	_, err := client.Relay.Dispatch(t.Context(), plugin.CallerIdentity{}, "show version")
	require.ErrorIs(t, err, errServerNotReady)

	assert.Nil(t, client.Relay.LocalAuthorizer())
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, nil, ""))
	assert.Equal(t, liveLocalAuthorizer{}, client.Relay.LocalAuthorizer())
}

// VALIDATES: spec-fleet-9 AC-10: a daemon that starts no hub client starts no
// relay worker, and every client a daemon starts shares the same slots.
// PREVENTS: workers that wait on a standalone router, and a hub that gets new
// slots each time the device leaves and joins again.
//
// MUTATION: make the pool in newManagedClientOwner, or at each start.
func TestOwnerSharesRelaySlots(t *testing.T) {
	started := make(chan managed.ClientConfig, 1)
	var buildErr error
	owner := newStandInOwner(t, func() (*managed.ClientConfig, error) {
		if buildErr != nil {
			return nil, buildErr
		}
		return &managed.ClientConfig{Server: ownerHubAddress}, nil
	}, runUntilCanceled(started))

	buildErr = managed.ErrNoHubClient
	owner.startAtBoot()
	assert.Nil(t, owner.relayPool, "a daemon with no hub has relay workers")

	buildErr = nil
	_, err := owner.startWith(noFlagWrite)
	require.NoError(t, err)
	first := awaitOwnerRun(t, started).RelayPool
	require.NotNil(t, first)
	_, err = owner.stopWith(noFlagWrite)
	require.NoError(t, err)
	_, err = owner.startWith(noFlagWrite)
	require.NoError(t, err)
	assert.Same(t, first, awaitOwnerRun(t, started).RelayPool)
}
