// VALIDATES: the hub records authenticated session, fetch and ack facts and rejects
// competing sessions before they can replace the source or connection time.
// PREVENTS: the device list reporting a stale connection or a previous fetch/ack.

package hub

import (
	"errors"
	"net/netip"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (s *ManagedServer) admitDevice(name string, addr netip.Addr, conn *rpc.MuxConn) error {
	return s.admitOnListener(name, addr, conn, nil, "")
}

// snapshotDevices reads just the session facts, without consulting storage.
func (s *ManagedServer) snapshotDevices() []ManagedDevice {
	s.mu.Lock()
	devices := make([]ManagedDevice, 0, len(s.devices))
	for _, entry := range s.devices {
		devices = append(devices, entry.snapshotLocked())
	}
	s.mu.Unlock()
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices
}

func registryTestServer(t *testing.T) *ManagedServer {
	t.Helper()
	s, err := NewManagedServer(ManagedServerConfig{
		ReadConfig: func(string) ([]byte, error) { return []byte(testClientConfig), nil },
		Authority:  newTestCA(t),
		Listeners: []ManagedListener{{Addr: "127.0.0.1:0", Clients: map[string]string{
			testClientName: testClientSecret, testClient2Name: testClient2Secret,
		}}},
	})
	require.NoError(t, err)
	return s
}

func TestRegistryFirstConnectRecordsConnected(t *testing.T) {
	s, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	resp := fetch(t, mc, "")
	got, err := s.registryDevice(testClientName)
	require.NoError(t, err)
	require.Equal(t, testClientName, got.Name)
	require.True(t, got.Connected)
	require.Equal(t, netip.MustParseAddr("127.0.0.1"), got.SourceAddress)
	require.False(t, got.FirstConnected.IsZero())
	require.Equal(t, got.FirstConnected, got.ConnectedSince)
	require.True(t, got.LastSeen.IsZero())
	require.Equal(t, resp.Version, got.HubVersion)
	require.Equal(t, ManagedFetchServed, got.LastFetchResult)
}

func TestRegistryReconnectKeepsFirstConnected(t *testing.T) {
	s := registryTestServer(t)
	first, second := &rpc.MuxConn{}, &rpc.MuxConn{}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start
	s.now = func() time.Time { return now }
	firstAddr := netip.MustParseAddr("192.0.2.1")
	secondAddr := netip.MustParseAddr("192.0.2.2")
	require.NoError(t, s.admitDevice(testClientName, firstAddr, first))
	now = start.Add(time.Hour)
	require.ErrorIs(t, s.admitDevice(testClientName, secondAddr, second), ErrDuplicateClient)
	require.Equal(t, firstAddr, s.snapshotDevices()[0].SourceAddress)
	s.disconnectDevice(testClientName, first)
	offline := s.snapshotDevices()[0]
	require.False(t, offline.Connected)
	require.Equal(t, now, offline.LastSeen)
	require.Equal(t, start, offline.ConnectedSince)
	now = start.Add(2 * time.Hour)
	require.NoError(t, s.admitDevice(testClientName, secondAddr, second))
	online := s.snapshotDevices()[0]
	require.True(t, online.Connected)
	require.Equal(t, secondAddr, online.SourceAddress)
	require.Equal(t, start, online.FirstConnected)
	require.Equal(t, now, online.ConnectedSince)
	require.Equal(t, offline.LastSeen, online.LastSeen)
}

func TestRegistryListsDeclaredNeverConnected(t *testing.T) {
	s := registryTestServer(t)
	devices := s.snapshotDevices()
	require.Len(t, devices, 2)
	for _, device := range devices {
		require.True(t, device.Declared)
		require.False(t, device.Connected)
		require.True(t, device.FirstConnected.IsZero())
		require.True(t, device.LastFetch.IsZero())
	}
}

func TestRegistryDisconnectRecordsLastSeen(t *testing.T) {
	s := registryTestServer(t)
	conn := &rpc.MuxConn{}
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), conn))
	end := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return end }
	s.disconnectDevice(testClientName, conn)
	got := s.snapshotDevices()[0]
	require.False(t, got.Connected)
	require.Equal(t, end, got.LastSeen)
}

func TestRegistryDuplicateRefused(t *testing.T) {
	s := registryTestServer(t)
	first, duplicate := &rpc.MuxConn{}, &rpc.MuxConn{}
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), first))
	before := s.snapshotDevices()[0]
	require.ErrorIs(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.2"), duplicate), ErrDuplicateClient)
	s.disconnectDevice(testClientName, duplicate)
	require.Equal(t, before, s.snapshotDevices()[0])
}

func TestRegistryFetchRecordsVersionAndResult(t *testing.T) {
	s, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	resp := fetch(t, mc, "")
	current := fetch(t, mc, resp.Version)
	require.Equal(t, "current", current.Status)
	got, err := s.registryDevice(testClientName)
	require.NoError(t, err)
	require.False(t, got.LastFetch.IsZero())
	require.Equal(t, ManagedFetchCurrent, got.LastFetchResult)
	require.Equal(t, resp.Version, got.DeviceVersion)
	require.Equal(t, resp.Version, got.HubVersion)

	s.mu.Lock()
	serverConn := s.devices[testClientName].conn
	s.mu.Unlock()
	require.NotNil(t, serverConn)

	failure := strings.Repeat("x", managedDetailMax+1)
	require.NoError(t, s.recordFetch(testClientName, serverConn, "other", fleet.ConfigFetchResponse{}, errors.New(failure)))
	got, err = s.registryDevice(testClientName)
	require.NoError(t, err)
	require.Equal(t, ManagedFetchError, got.LastFetchResult)
	require.Equal(t, "other", got.DeviceVersion)
	require.Equal(t, failure[:managedDetailMax], got.LastFetchError)
	require.Equal(t, resp.Version, got.HubVersion, "a fetch error does not remove the hub's configuration")
	require.NoError(t, s.recordFetch(testClientName, serverConn, "other", resp, nil))
	require.Empty(t, s.snapshotDevices()[0].LastFetchError)
}

func TestRegistryLateEventsLeaveForgottenDeviceAbsent(t *testing.T) {
	s := registryTestServer(t)
	conn := &rpc.MuxConn{}
	delete(s.devices, testClientName)
	require.Error(t, s.recordFetch(testClientName, conn, "previous", fleet.ConfigFetchResponse{}, nil))
	require.Error(t, s.recordAck(testClientName, conn, fleet.ConfigAck{Version: "previous"}, ManagedAckApplied))
	require.NotContains(t, s.devices, testClientName)
}

func TestRegistryAckRefusedBoundsError(t *testing.T) {
	s := registryTestServer(t)
	conn := &rpc.MuxConn{}
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), conn))
	message := strings.Repeat("z", managedDetailMax+2)
	_, err := s.handleConfigAck(testClientName, conn, fleet.ConfigAck{Version: "new", Error: message}, nil)
	require.NoError(t, err)
	got := s.snapshotDevices()[0]
	require.False(t, got.LastAck.IsZero())
	require.Equal(t, ManagedAckRefused, got.AckResult)
	require.Equal(t, "new", got.AckVersion)
	require.Equal(t, message[:managedDetailMax], got.AckError)
}

func TestRegistryAckAppliedRecorded(t *testing.T) {
	s := registryTestServer(t)
	conn := &rpc.MuxConn{}
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), conn))
	_, err := s.handleConfigAck(testClientName, conn, fleet.ConfigAck{Error: "prior refusal"}, nil)
	require.NoError(t, err)
	_, err = s.handleConfigAck(testClientName, conn, fleet.ConfigAck{OK: true, Version: "applied", Error: "ignored on success"}, nil)
	require.NoError(t, err)
	got := s.snapshotDevices()[0]
	require.Equal(t, ManagedAckApplied, got.AckResult)
	require.Equal(t, "applied", got.AckVersion)
	require.Empty(t, got.AckError)
}

// TestRegistryRunningVersionFollowsTheDevice records what a device tells the hub
// from its first connection on, and reads the version it runs after each step.
//
// VALIDATES: the running version is the one the device last presented or
// acknowledged as applied, whichever came last. An acknowledgement that applied
// nothing leaves it, and a restarted hub still holds it.
// PREVENTS: a page that says the device runs the version it left with the last
// push, and one that forgets an applied version because a refusal followed it.
// MUTATION: recordAck leaving the running version alone, setting it for every
// acknowledgement, or recordFetch leaving it alone.
func TestRegistryRunningVersionFollowsTheDevice(t *testing.T) {
	store := heldTestStore(t)
	s := registryWithHistory(t, store)
	require.Empty(t, s.snapshotDevices()[0].RunningVersion, "a device that never fetched told the hub no version")

	conn := &rpc.MuxConn{}
	require.NoError(t, s.admitDevice(testClientName, netip.MustParseAddr("192.0.2.1"), conn))
	fetched := func(version string) func() error {
		return func() error {
			return s.recordFetch(testClientName, conn, version, fleet.ConfigFetchResponse{}, nil)
		}
	}
	acked := func(version string, result ManagedAckResult) func() error {
		return func() error {
			return s.recordAck(testClientName, conn, fleet.ConfigAck{Version: version}, result)
		}
	}

	for _, step := range []struct {
		name             string
		told             func() error
		presented, wants string
	}{
		{"a first fetch with no configuration", fetched(""), "", ""},
		{"the first configuration applied", acked("a", ManagedAckApplied), "", "a"},
		{"a fetch before a push is applied", fetched("a"), "a", "a"},
		{"the push applied", acked("b", ManagedAckApplied), "a", "b"},
		{"a refusal that names no version", acked("", ManagedAckRefused), "a", "b"},
		{"a refusal of a later version", acked("c", ManagedAckRefused), "a", "b"},
		{"a hold of the hub's version", acked("c", ManagedAckHolding), "a", "b"},
		{"a fetch after an edit on the device", fetched("edited"), "edited", "edited"},
		{"the hub's version taken back", acked("c", ManagedAckApplied), "edited", "c"},
	} {
		require.NoError(t, step.told(), step.name)
		got := s.snapshotDevices()[0]
		require.Equal(t, step.presented, got.DeviceVersion, step.name)
		require.Equal(t, step.wants, got.RunningVersion, step.name)
	}

	s.drainDeviceRecords()
	restarted := registryWithHistory(t, store).snapshotDevices()[0]
	require.False(t, restarted.Connected)
	require.Equal(t, "edited", restarted.DeviceVersion)
	require.Equal(t, "c", restarted.RunningVersion)
}

func TestRegistryAckHoldingRecorded(t *testing.T) {
	s, mc := heldTestServer(t, heldTestStore(t))
	sendHeld(t, s, mc, heldClientText)
	hubVersion := fleet.VersionHash([]byte(heldHubText))
	_, err := s.handleConfigAck(testClientName, mc, fleet.ConfigAck{Version: hubVersion, Holding: true, Error: "holding local edits"}, &managedSession{fetched: fleet.VersionHash([]byte(heldClientText))})
	require.NoError(t, err)
	got := s.snapshotDevices()[0]
	require.Equal(t, ManagedAckHolding, got.AckResult)
	require.Equal(t, hubVersion, got.AckVersion)
	require.Equal(t, "holding local edits", got.AckError)
}
