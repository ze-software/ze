// Design: docs/architecture/fleet-config.md -- what a device states of the command relay
// Related: client.go -- relayAdvertisement and handleHubRequestWithDrift
// Related: alarm_relay.go -- the alarm relay-not-granted

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRelayAuditAndCapabilities covers what a device states of the relay, and
// what it answers to a verb it does not serve.
//
// VALIDATES: spec-fleet-9 AC-9 -- each fetch and each ping of a session states
// the live grant, a client that does not relay states nothing, and an unknown
// verb gets an error at once and ends nothing. AC-13 -- the alarm reads only a
// stated absence, on a declared device.
// PREVENTS: a hub that waits out its bound on an older device, and one that
// shows the grant of the configuration before the last.
func TestRelayAuditAndCapabilities(t *testing.T) {
	// MUTATION: leave Relay out of fetchRequest or of the ping, or read the
	// grant once for the session.
	t.Run("a fetch and a ping state the live grant", func(t *testing.T) {
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.fetchTimeout = holdWait
		cfg.pingInterval = waitPingInterval
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		var grant atomic.Pointer[RelayGrant]
		grant.Store(&RelayGrant{profile: "noc"})
		cfg.RelayGrant = func() RelayGrant { return *grant.Load() }
		_, stop := backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
		hub := nextSession(t, admitted)

		first := hubRequest(t, hub)
		require.Equal(t, fleet.VerbConfigFetch, first.Method)
		var fetched fleet.ConfigFetchRequest
		require.NoError(t, json.Unmarshal(first.Params, &fetched))
		assert.Equal(t, &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "noc"}, fetched.Relay)
		require.NoError(t, hub.SendResult(t.Context(), first.ID, fleet.ConfigFetchResponse{Status: fetchStatusCurrent}))

		// The device builds its next ping only after the answer to this one, so
		// that ping reads the grant stored here.
		ping := waitedRequest(t, hub, fleet.VerbPing, "")
		grant.Store(&RelayGrant{})
		require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{}))
		ping = waitedRequest(t, hub, fleet.VerbPing, "")
		var pinged fleet.PingRequest
		require.NoError(t, json.Unmarshal(ping.Params, &pinged))
		assert.Equal(t, &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}, pinged.Relay)
		stop()
	})

	// MUTATION: state RelayGrantNone for a nil RelayGrant.
	t.Run("a client that does not relay states nothing", func(t *testing.T) {
		assert.Nil(t, (&ClientConfig{}).relayAdvertisement())
	})

	// MUTATION: drop the default case of handleHubRequestWithDrift: the call ends
	// at its deadline.
	t.Run("an unknown verb", func(t *testing.T) {
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.fetchTimeout = holdWait
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		_, stop := backoffSession(t, &cfg, newBackoff(time.Second, time.Minute, 0))
		hub := nextSession(t, admitted)
		answerFetchCurrent(t, hub)

		ctx, cancel := context.WithTimeout(t.Context(), holdWait)
		defer cancel()
		_, err := hub.CallRPC(ctx, fleet.VerbRelayCommand, fleet.RelayCancelRequest{ID: 1})
		refusal, ok := errors.AsType[*rpc.RPCCallError](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, "unknown method: relay-command", refusal.Message)

		_, err = hub.CallRPC(ctx, fleet.VerbPing, fleet.PingRequest{})
		require.NoError(t, err, "the session goes on")
		stop()
	})

	// MUTATION: drop either guard of evaluateRelayNotGrantedAlarm.
	t.Run("the alarm reads a stated absence only", func(t *testing.T) {
		observed := evaluateRelayNotGrantedAlarm(managedhub.AlarmEvalContext{Devices: []managedhub.AlarmEvalDevice{
			{Name: "unknown", Declared: true},
			{Name: "older", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayUnsupported}},
			{Name: "granted", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayGranted, Version: 1, Profile: "noc"}},
			{Name: "removed", Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayNotGranted, Version: 1}},
			{Name: "absent", Declared: true, Relay: managedhub.ManagedRelayState{Grant: managedhub.ManagedRelayNotGranted, Version: 1}},
		}})
		require.Len(t, observed, 1)
		assert.Equal(t, "absent", observed[0].Device)
		assert.Equal(t, "Device absent lets its hub run no command", observed[0].Summary)
	})
}
