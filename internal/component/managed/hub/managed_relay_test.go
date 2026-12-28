// Design: docs/architecture/fleet-config.md -- what the hub knows of the command relay of a device
// Related: managed_relay_state.go -- the state under test
// Related: managed_alarms_wiring_test.go -- startAlarmWiringTestServer and findOpenAlarm

package hub

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayTestProfile is the profile the device of these tests grants.
const relayTestProfile = "noc"

func relayGranted() *fleet.RelayAdvertisement {
	return &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: relayTestProfile}
}

func relayNone() *fleet.RelayAdvertisement {
	return &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone}
}

// callRelayTestRPC sends one request as a device and answers the hub's error.
func callRelayTestRPC(t *testing.T, mc *rpc.MuxConn, verb string, payload any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := mc.CallRPC(ctx, verb, payload)
	return err
}

// relayStateOfDevice reads what s keeps for the first test device.
func relayStateOfDevice(t *testing.T, s *ManagedServer) ManagedRelayState {
	t.Helper()
	device, err := s.registryDevice(testClientName)
	require.NoError(t, err)
	return device.Relay
}

// relayTestSession admits the first test device over a pipe nobody reads.
func relayTestSession(t *testing.T, s *ManagedServer) *rpc.MuxConn {
	t.Helper()
	hubEnd, deviceEnd := net.Pipe()
	mc := rpc.NewMuxConn(rpc.NewConn(hubEnd, hubEnd))
	t.Cleanup(func() {
		_ = mc.Close()        //nolint:errcheck // test teardown
		_ = hubEnd.Close()    //nolint:errcheck // test teardown
		_ = deviceEnd.Close() //nolint:errcheck // test teardown
	})
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), mc))
	return mc
}

// TestRelayAuditAndCapabilities covers what the hub keeps of the relay of a
// device, and the alarm it derives from it.
//
// VALIDATES: spec-fleet-9 AC-9 -- the state is read from a fetch and from a
// ping, an absent one leaves the device without the relay and its configuration
// channel intact, and the last state survives a disconnect and a restart.
// AC-13 -- relay-not-granted opens only on a stated absence, stays open and
// shown while the device is offline and after a restart, and clears on a grant.
// PREVENTS: a hub that shows a grant an older device cannot serve, one that
// writes a record on each ping, and an alarm on every device of an older build.
func TestRelayAuditAndCapabilities(t *testing.T) {
	// MUTATION: skip recordRelayState on either verb, or record a ping that
	// carries no state.
	t.Run("a fetch and a ping state it", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		require.Equal(t, ManagedRelayState{}, relayStateOfDevice(t, srv), "a device that never connected")

		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		served := fetch(t, mc, "")
		assert.NotEmpty(t, served.Version, "a device without the relay still gets its configuration")
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))
		granted := ManagedRelayState{Grant: ManagedRelayGranted, Version: fleet.RelayVersion, Profile: relayTestProfile}
		assert.Equal(t, granted, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{}))
		assert.Equal(t, granted, relayStateOfDevice(t, srv), "a ping that states nothing changes nothing")

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Relay: relayNone()}))
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayNotGranted, Version: fleet.RelayVersion}, relayStateOfDevice(t, srv))

		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{}))
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv),
			"a fetch that states nothing is one of a device that cannot relay")
	})

	// MUTATION: answer an advertisement that Validate refuses with an error, or
	// keep the state before it.
	t.Run("a state this hub cannot read", func(t *testing.T) {
		srv, addr := startTestManagedServer(t)
		mc := dialTestClient(t, addr, testClientName, testClientSecret)
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))

		later := map[string]any{"relay": map[string]any{"version": 9, "grant": "later"}}
		require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, later), "the device keeps its session")
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayUnsupported}, relayStateOfDevice(t, srv))
	})

	// MUTATION: move the call in handleRequest below the answer of a failed read.
	t.Run("a fetch the hub cannot serve", func(t *testing.T) {
		srv, err := NewManagedServer(ManagedServerConfig{
			Authority:  newTestCA(t),
			Listeners:  []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{testClientName: testClientSecret}}},
			ReadConfig: func(string) ([]byte, error) { return nil, errors.New("disk failure") },
		})
		require.NoError(t, err)
		require.NoError(t, srv.Start(t.Context()))
		t.Cleanup(srv.Stop)
		mc := dialTestClient(t, srv.Addrs()[0].String(), testClientName, testClientSecret)

		require.Error(t, callRelayTestRPC(t, mc, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Relay: relayGranted()}))

		srv.mu.Lock()
		defer srv.mu.Unlock()
		assert.Equal(t, ManagedRelayGranted, srv.devices[testClientName].Relay.Grant)
	})

	// MUTATION: call dirtyDeviceLocked for an unchanged state, or drop the check
	// of the active session.
	t.Run("the record", func(t *testing.T) {
		store := heldTestStore(t)
		srv := registryWithHistory(t, store)
		mc := recordTestSession(t, srv)
		pending := func() int {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			return len(srv.recordIO.pending)
		}

		require.NoError(t, srv.recordRelayState(testClientName, mc, "ping", relayGranted()))
		require.Equal(t, 1, pending())
		srv.drainDeviceRecords()
		require.NoError(t, srv.recordRelayState(testClientName, mc, "ping", relayGranted()))
		require.Zero(t, pending(), "a ping that repeats the state writes no record")
		require.ErrorContains(t, srv.recordRelayState(testClientName, &rpc.MuxConn{}, "ping", relayNone()), "superseded")

		restarted := registryWithHistory(t, store)
		assert.Equal(t, ManagedRelayState{Grant: ManagedRelayGranted, Version: fleet.RelayVersion, Profile: relayTestProfile}, relayStateOfDevice(t, restarted))
	})

	// MUTATION: drop the call of validate in decodeDeviceRecord.
	t.Run("a stored state", func(t *testing.T) {
		for relay, valid := range map[string]bool{
			``:                                 true,
			`,"relay":{"grant":"unsupported"}`: true,
			`,"relay":{"grant":"not-granted","version":1}`:           true,
			`,"relay":{"grant":"granted","version":1,"profile":"a"}`: true,
			`,"relay":{"grant":"granted","version":1}`:               false,
			`,"relay":{"grant":"not-granted"}`:                       false,
			`,"relay":{"grant":"unsupported","version":1}`:           false,
			`,"relay":{"version":1}`:                                 false,
			`,"relay":{"grant":"later","version":1}`:                 false,
		} {
			_, err := decodeDeviceRecord(testClientName, []byte(`{"name":"`+testClientName+`"`+relay+`}`))
			assert.Equal(t, valid, err == nil, "%s: %v", relay, err)
		}
	})

	// MUTATION: open the kind on ManagedRelayUnsupported or ManagedRelayUnknown,
	// give it device-offline as a cause, or drop dev.relay from ReconcileStartup.
	t.Run("the alarm", func(t *testing.T) {
		const kind = "relay-not-granted"
		clk := sim.NewFakeClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
		store := storage.CreateMemory()
		clients := map[string]string{testClientName: testClientSecret}
		start := func() *ManagedServer {
			return startAlarmWiringTestServer(t, store, clk, plugin.DefaultHubHistoryConfig(), alarmWiringTestConfig(), clients)
		}
		find := func(kind string) (AlarmOccurrence, bool) {
			t.Helper()
			page, err := ManagedAlarmList(allowAllFleetScope(), AlarmListQuery{Device: testClientName})
			require.NoError(t, err)
			return findOpenAlarm(page.Alarms, kind, testClientName, "")
		}
		requireClosed := func(why string) {
			t.Helper()
			_, open := find(kind)
			require.False(t, open, why)
		}

		srv := start()
		requireClosed("before the device said anything")
		mc := relayTestSession(t, srv)
		require.NoError(t, srv.recordRelayState(testClientName, mc, "config-fetch", nil))
		requireClosed("a device that cannot relay")

		require.NoError(t, srv.recordRelayState(testClientName, mc, "config-fetch", relayNone()))
		opened, open := find(kind)
		require.True(t, open)
		assert.Equal(t, AlarmSeverityInformational, opened.Severity)
		assert.Contains(t, opened.Detail, "on the hub: ze config edit client-edge-01.conf, then set bus hub client edge-01 relay-profile read-only, then commit")

		srv.disconnectDevice(testClientName, mc)
		clk.Add(2 * time.Minute)
		srv.Alarms().Tick(clk.Now())
		_, offline := find(AlarmKindDeviceOffline)
		require.True(t, offline)
		shown, open := find(kind)
		require.True(t, open, "the alarm stays open while the device is offline")
		assert.Equal(t, opened.ID, shown.ID)
		assert.Empty(t, shown.HiddenBehind)
		srv.Stop()

		restarted := start()
		kept, open := find(kind)
		require.True(t, open, "the alarm stays open over a restart of the hub")
		assert.Equal(t, opened.ID, kept.ID)

		mc = relayTestSession(t, restarted)
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "config-fetch", relayGranted()))
		requireClosed("the device grants a profile")
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "ping", relayNone()))
		again, open := find(kind)
		require.True(t, open)
		assert.NotEqual(t, opened.ID, again.ID)
		require.NoError(t, restarted.recordRelayState(testClientName, mc, "config-fetch", nil))
		requireClosed("the device went back to software without the relay")
		restarted.disconnectDevice(testClientName, mc)
	})
}
