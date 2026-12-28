// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: cmd_fleet.go -- handleFleetDisable, which refuses a command of the hub
// Related: relay_command.go -- isRelayedCall

package managed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-19 on the device: `request fleet disable` sent by the hub is
// refused by the command's own handler under an admin grant, with the reason and
// the command to run on the device, the flag and the hub client are left as they
// were, and the same command typed on the device still leaves the fleet.
// PREVENTS: a hub that cuts the connection its answer needs, and a device it can
// then not reach.
//
// MUTATION: answer false from isRelayedCall: the relayed form stops the client.
// Answer true from it: the local form is refused.
func TestRelayedFleetDisableRefused(t *testing.T) {
	store := fleetOpenStore(t,
		map[string]string{zefs.KeyInstanceManaged.Pattern: "true\n"},
		map[string]string{fleetStatusConfigName: fleetStatusConfig})
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(nil) })

	stops := 0
	prev := fleetTarget.Swap(&FleetTarget{
		StartClient: neverStarts(t),
		StopClient: func(storeFlag func() error) (ClientState, error) {
			stops++
			return ClientState{Running: true, Connected: true}, storeFlag()
		},
		ClientState: func() ClientState { return ClientState{Running: true, Connected: true} },
	})
	t.Cleanup(func() { fleetTarget.Store(prev) })

	dispatcher := plugindispatch.NewDispatcher()
	require.NoError(t, dispatcher.RegisterWithOptions(pathFleetDisable, handleFleetDisable, "leave the fleet", plugindispatch.RegisterOptions{}))
	admitted, refusal := AdmitRelayCommand(relayRequest(RelayClassOperate, pathFleetDisable), grantOf(t, "admin", "admin"), relayAdmin, dispatcher)
	require.Nil(t, refusal)
	caller := admitted.Caller()

	resp, err := dispatcher.Dispatch(&plugindispatch.CommandContext{
		Username: caller.Username, RemoteAddr: caller.RemoteAddr, Surface: caller.Surface, Authorizer: caller.Authorizer,
	}, pathFleetDisable)

	err = admitted.Refusal(err)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "it would end the connection between this device and its hub")
	assert.Contains(t, err.Error(), "fix: log in to the device, then run: ze request fleet disable")
	require.NotNil(t, resp)
	assert.Equal(t, err.Error(), resp.Error)
	assert.Zero(t, stops, "the hub ended its own connection")
	assert.Equal(t, "true\n", storedManagedFlag(t, store))

	// Each of the two facts is enough alone.
	for _, relayed := range []*plugindispatch.CommandContext{{Surface: managedhub.RelaySurface}, {Username: relayIdentity}} {
		_, err = handleFleetDisable(relayed, command.ValidatedArgs{})
		assert.Error(t, err)
	}
	assert.Zero(t, stops)

	_, err = handleFleetDisable(&plugindispatch.CommandContext{Username: "alice", Surface: "ssh"}, command.ValidatedArgs{})
	require.NoError(t, err)
	assert.Equal(t, 1, stops)
	assert.Equal(t, "false\n", storedManagedFlag(t, store))
}
