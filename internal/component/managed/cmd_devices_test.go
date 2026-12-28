// VALIDATES: fleet-1 AC-7, AC-10 to AC-13, AC-34. The real dispatcher selects
// the two registered RPCs, carries the label operation and decodes the detail name.
// PREVENTS: CLI-only filtering, leaking held details in the table, or claiming a
// device is in sync before its first fetch or while a held copy exists.

package managed

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	_ "github.com/ze-software/ze/internal/component/managed/yang" // Link the same command schema the daemon composition root registers.
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

func registryDispatcher(t *testing.T) *pluginserver.Server {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	return server
}

func startRegistryForCommand(t *testing.T) {
	t.Helper()
	startRegistryWithReader(t, func(name string) ([]byte, error) { return []byte(name), nil })
}

func startRegistryWithReader(t *testing.T, read managedhub.ConfigReader) {
	t.Helper()
	server, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: testRoot(t),
		Listeners: []managedhub.ManagedListener{{Addr: "127.0.0.1:0",
			Clients: map[string]string{"edge-01": testHubToken, "edge-02": testHubToken, "edge-03": testHubToken},
			ClientLabels: map[string]map[string]string{
				"edge-01": {"site": "lon", "role": "core"}, "edge-02": {"site": "par"}, "edge-03": {"site": "lon"},
			},
		}},
		ReadConfig: read,
	})
	require.NoError(t, err)
	require.NoError(t, server.Start(t.Context()))
	t.Cleanup(server.Stop)
}

func dispatchRegistry(t *testing.T, server *pluginserver.Server, line string) *plugin.Response {
	t.Helper()
	resp, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func registryAnswer(t *testing.T, server *pluginserver.Server, line string, answer any) {
	t.Helper()
	resp := dispatchRegistry(t, server, line)
	require.Equal(t, plugin.StatusDone, resp.Status, "%s", resp.Error)
	data, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(data), answer), "%s returned %s", line, data)
}

func TestShowFleetDevicesAnswersRows(t *testing.T) {
	startRegistryForCommand(t)
	server := registryDispatcher(t)
	var rows []map[string]any
	registryAnswer(t, server, fleetDevicesPath, &rows)
	require.Len(t, rows, 3)
	require.Equal(t, map[string]any{
		"name": "edge-01", "connected": false, "config-state": "never-fetched",
		"labels": map[string]any{"site": "lon", "role": "core"}, "hub-version": fleet.VersionHash([]byte("edge-01")),
		"device-version": "", "running-version": "", "last-fetch": "", "last-fetch-result": "", "connected-since": "", "last-seen": "",
		"source-address": "", "ever-connected": false, "diverged": false, "removed": false, "unreadable": false,
		"relay-grant": "not-known", "relay-profile": "not-known",
	}, rows[0])
}

// TestShowFleetDevicesRelayGrant reads both device commands for a device that
// grants a profile, one that grants none, one whose software does not know the
// relay and one that never connected, then again after the hub restarted.
//
// VALIDATES: spec-fleet-9 AC-27 -- relay-grant and relay-profile say what each
// device last stated, are never empty, and outlive the connection and the hub.
// PREVENTS: an operator who reads an empty field as a grant that is missing, or
// an older device as one that refuses its hub.
// MUTATION: answer the stored word for ManagedRelayUnsupported, leave either
// field empty, or drop Relay from ManagedDeviceRecord.
func TestShowFleetDevicesRelayGrant(t *testing.T) {
	store := storage.CreateMemory()
	clk := newTestStepClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
	names := []string{"edge-01", "edge-02", "edge-03", "edge-04"}
	stated := map[string]*fleet.RelayAdvertisement{
		"edge-01": {Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "noc"},
		"edge-02": {Version: fleet.RelayVersion, Grant: fleet.RelayGrantNone},
		"edge-03": nil,
	}
	want := map[string][2]string{
		"edge-01": {"granted", "noc"},
		"edge-02": {"not-granted", "none"},
		"edge-03": {"not-known", "not-known"},
		"edge-04": {"not-known", "not-known"},
	}
	for _, name := range names {
		require.NoError(t, store.WriteFile(managedhub.ClientConfigKey(name), []byte(name), 0o600))
	}
	type relayFields struct {
		Name         string `json:"name"`
		RelayGrant   string `json:"relay-grant"`
		RelayProfile string `json:"relay-profile"`
	}
	requireRelay := func(when string) {
		t.Helper()
		server := registryDispatcher(t)
		var rows []relayFields
		registryAnswer(t, server, fleetDevicesPath, &rows)
		require.Len(t, rows, len(names), when)
		for _, row := range rows {
			require.Equal(t, want[row.Name], [2]string{row.RelayGrant, row.RelayProfile}, "%s, row of %s", when, row.Name)
		}
		for _, name := range names {
			var detail relayFields
			registryAnswer(t, server, fleetDevicePath+" | limit name "+name, &detail)
			require.Equal(t, want[name], [2]string{detail.RelayGrant, detail.RelayProfile}, "%s, detail of %s", when, name)
		}
	}

	first, addr := startResyncAlarmServer(t, store, clk, names...)
	for name, relay := range stated {
		callResyncFetch(t, connectResyncAlarmClient(t, addr, name), fleet.ConfigFetchRequest{Relay: relay})
	}
	requireRelay("connected")

	first.Stop() // Ends the sessions and saves the records.
	startResyncAlarmServer(t, store, clk, names...)
	requireRelay("offline, after a hub restart")
}

// TestFleetDeviceRowTellsRunningVersionAndUnreadableRecord fills the row of a
// device that applied a configuration after its last fetch, and of one whose
// record the hub cannot read.
//
// VALIDATES: the row holds the version presented on the fetch and the version
// the device runs apart, and says that the record cannot be read.
// PREVENTS: a list that cannot tell a device the hub never saw from one it lost
// the history of.
// MUTATION: running-version filled from the version of the last fetch, or a row
// that leaves unreadable out.
func TestFleetDeviceRowTellsRunningVersionAndUnreadableRecord(t *testing.T) {
	applied := managedhub.ManagedDevice{
		Declared: true, DeviceVersion: "before", RunningVersion: "applied",
	}
	row := rowForDevice(&applied)
	require.Equal(t, "before", row.DeviceVersion)
	require.Equal(t, "applied", row.RunningVersion)
	require.False(t, row.Unreadable)

	lost := managedhub.ManagedDevice{Declared: true, Unreadable: true}
	row = rowForDevice(&lost)
	require.True(t, row.Unreadable)
	require.False(t, row.EverConnected)
	require.Empty(t, row.RunningVersion)
}

func TestShowFleetDevicesLabelFilter(t *testing.T) {
	startRegistryForCommand(t)
	server := registryDispatcher(t)
	for _, tc := range []struct {
		pipe string
		want []string
	}{
		{" | limit label site=lon", []string{"edge-01", "edge-03"}},
		{" | limit label site=lon | limit label role=core", []string{"edge-01"}},
		{" | limit label site=par", []string{"edge-02"}},
		{" | limit label site=none", []string{}},
	} {
		var answer struct {
			Data []fleetDeviceRow `json:"data"`
			Pipe []struct {
				Op  string `json:"op"`
				Arg string `json:"arg"`
			} `json:"pipe"`
		}
		registryAnswer(t, server, fleetDevicesPath+tc.pipe, &answer)
		require.NotNil(t, answer.Data, "empty results must be []")
		var pipeline string
		for _, op := range answer.Pipe {
			pipeline += " | " + op.Op + " " + op.Arg
		}
		require.Equal(t, tc.pipe, pipeline, "dispatcher reports the row-selection operations it applied")
		var names []string
		for _, row := range answer.Data {
			names = append(names, row.Name)
		}
		require.True(t, slices.Equal(tc.want, names), "%s returned %v, want %v", tc.pipe, names, tc.want)
	}
	// A malformed label never reaches the handler: the fleet-label kind of the
	// label key refuses it in the dispatcher (AC-11, AC-13), which answers an
	// operator error and an error response together, as for every refusal of
	// the line it reads.
	for _, bad := range []string{"site", "=lon", "site="} {
		line := fleetDevicesPath + " | limit label " + bad
		resp, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		refusal, operator := errors.AsType[*opererr.Error](err)
		require.True(t, operator, "%s must be refused by the fleet-label kind: %v", line, err)
		require.Equal(t, "invalid fleet label in | limit label", refusal.Problem(), line)
		require.Contains(t, refusal.Why(), "key=value", line)
		require.Equal(t, fleetDevicesPath+" | limit label region=west", refusal.Fix(), line)
		require.NotNil(t, resp, line)
		require.Equal(t, plugin.StatusError, resp.Status, line)
		require.Equal(t, refusal.Error(), resp.Error, line)
	}
	var args command.ValidatedArgs
	args = args.WithPipeOperations([]command.PipeOperation{{Name: "other", Args: []string{"site=lon"}}})
	resp, err := handleFleetDevices(&plugindispatch.CommandContext{}, args)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "unknown fleet device pipe operation other")
}

func TestShowFleetDeviceAnswersDetail(t *testing.T) {
	startRegistryForCommand(t)
	server := registryDispatcher(t)
	var detail map[string]any
	registryAnswer(t, server, fleetDevicePath+" | limit name edge-02", &detail)
	var rows []map[string]any
	registryAnswer(t, server, fleetDevicesPath, &rows)
	for key, value := range rows[1] {
		require.Equal(t, value, detail[key], key)
		delete(detail, key)
	}
	require.Equal(t, map[string]any{"first-connected": "", "last-ack": "", "ack-version": "",
		"ack-result": "", "ack-error": "", "last-fetch-error": "", "persisted": false,
		"removed-at": "",
		"pipe":       []any{map[string]any{"op": "limit", "arg": "name edge-02"}}}, detail)
}

func TestShowFleetDeviceUnknownName(t *testing.T) {
	startRegistryForCommand(t)
	server := registryDispatcher(t)
	resp := dispatchRegistry(t, server, fleetDevicePath+" | limit name absent")
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, fleetDevicePath+" | limit name absent: unknown device")
	require.Contains(t, resp.Error, fleetDevicesPath)

	bareResp := dispatchRegistry(t, server, fleetDevicePath)
	require.Equal(t, plugin.StatusError, bareResp.Status)
	require.Contains(t, bareResp.Error, "a device name is required")
	require.Contains(t, bareResp.Error, fleetDevicePath+" | limit name <name>")

	// Two words after the command: the dispatcher refuses them with the pipe fix.
	oldForm := dispatchRefused(t, server, &plugindispatch.CommandContext{Server: server}, fleetDevicePath+" name edge-01")
	require.Contains(t, oldForm, "does not take")
	require.Contains(t, oldForm, fleetDevicePath+" | limit name name1")
}

func TestShowFleetDeviceReadsOnlyRequestedConfig(t *testing.T) {
	var reads []string
	startRegistryWithReader(t, func(name string) ([]byte, error) {
		reads = append(reads, name)
		if name == "edge-02" {
			return []byte("target config"), nil
		}
		return nil, errors.New("cannot read unrelated configuration")
	})
	server := registryDispatcher(t)
	resp := dispatchRegistry(t, server, fleetDevicePath+" | limit name absent")
	require.Contains(t, resp.Error, fleetDevicePath+" | limit name absent: unknown device")
	require.Empty(t, reads)
	var detail fleetDeviceDetail
	registryAnswer(t, server, fleetDevicePath+" | limit name edge-02", &detail)
	require.Equal(t, fleet.VersionHash([]byte("target config")), detail.HubVersion)
	require.Equal(t, []string{"edge-02"}, reads)
	resp = dispatchRegistry(t, server, fleetDevicePath+" | limit name edge-01")
	require.Contains(t, resp.Error, fleetDevicePath+" | limit name edge-01: unable to read the device registry")
	require.Contains(t, resp.Error, "cannot read unrelated configuration")
}

func TestShowFleetDevicesNotServing(t *testing.T) {
	resp := dispatchRegistry(t, registryDispatcher(t), fleetDevicesPath)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "unable to read the device registry")
	require.Contains(t, resp.Error, "ze show doctor")
}

func TestShowFleetDevicesConfigState(t *testing.T) {
	device := managedhub.ManagedDevice{
		AckResult: managedhub.ManagedAckRefused, AckVersion: "v1",
		HubVersion: "v1", Diverged: true,
	}
	require.Equal(t, "diverged", deviceConfigState(&device))
	device.Diverged = false
	require.Equal(t, "never-fetched", deviceConfigState(&device))
	device.LastFetch = time.Now()
	require.Equal(t, "rejected", deviceConfigState(&device))
	device.AckResult = managedhub.ManagedAckHolding
	require.Equal(t, "pending", deviceConfigState(&device))
	device.AckResult = managedhub.ManagedAckApplied
	require.Equal(t, "in-sync", deviceConfigState(&device))
	device.HubVersion = "v2"
	require.Equal(t, "pending", deviceConfigState(&device))
	device.AckVersion, device.HubVersion = "", ""
	require.Equal(t, "pending", deviceConfigState(&device))

	device.Labels = map[string]string{"site": "lon"}
	row := rowForDevice(&device)
	require.True(t, row.Removed)
	require.Empty(t, row.Labels)
}

func TestShowFleetDevicesEverConnectedAfterForgettingHistory(t *testing.T) {
	device := managedhub.ManagedDevice{
		Persisted: true, ConnectedSince: time.Now().UTC(), LastSeen: time.Now().UTC(),
	}
	require.True(t, rowForDevice(&device).EverConnected)
	device.ConnectedSince = time.Time{}
	require.True(t, rowForDevice(&device).EverConnected)
	device.LastSeen = time.Time{}
	require.False(t, rowForDevice(&device).EverConnected)
}

func TestShowFleetDeviceCompletion(t *testing.T) {
	startRegistryForCommand(t)
	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	completer := command.NewTreeCompleter(configyang.BuildCommandTree(schema))
	for _, tc := range []struct {
		line string
		want []string
	}{
		{fleetDevicesPath + " | lim", []string{"limit"}},
		{fleetDevicesPath + " | limit ", []string{"label"}},
		{fleetDevicesPath + " | select hub-", []string{"hub-version"}},
		{fleetDevicePath + " | lim", []string{"limit"}},
		{fleetDevicePath + " | limit ", []string{"name"}},
		{fleetDevicePath + " | limit name edge-01 | select ack-v", []string{"ack-version"}},
	} {
		var fields []string
		for _, suggestion := range completer.Complete(tc.line) {
			fields = append(fields, suggestion.Text)
		}
		require.Equal(t, tc.want, fields, tc.line)
	}
}
