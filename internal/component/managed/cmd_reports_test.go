// VALIDATES: fleet-4 AC-4, AC-5, AC-6, AC-7, AC-8, AC-14, AC-16, AC-17. The
// real dispatcher serves show fleet device inventory, show fleet device health,
// and show fleet health over a live ManagedServer, narrowing single-device
// queries via | limit name <name>, preserving snapshots across disconnect,
// distinguishing unreported devices, omitting raw SMART/drive serials, and
// refusing unknown names. Inventory and health without a name list every device.
// PREVENTS: missing RPC registration, unreported devices masquerading as
// healthy/zero hardware, null component slices, loss of last report on
// disconnect, or missing operator refusals.

package managed

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/core/ipc/yang" // Link system command complete schema for live argument completion.
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

func startReportCommandsServer(t *testing.T, clients ...string) string {
	t.Helper()
	root := testRoot(t)
	installCA(t, root)
	clientSecrets := make(map[string]string, len(clients))
	for _, name := range clients {
		clientSecrets[name] = testHubToken
	}
	srv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: clientSecrets,
		}},
		ReadConfig: func(name string) ([]byte, error) { return []byte(name), nil },
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)
	return srv.Addrs()[0].String()
}

func connectReportCommandClient(t *testing.T, addr, name string) *rpc.MuxConn {
	t.Helper()
	cfg := &ClientConfig{
		Server: addr,
		Name:   name,
		Token:  testHubToken,
		CA:     "fleet-hub",
	}
	tlsConf, err := clientTLSConfig(cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dialer := &network.RealDialer{}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	require.NoError(t, err)
	tlsConn := tls.Client(rawConn, tlsConf)
	require.NoError(t, tlsConn.HandshakeContext(ctx))
	require.NoError(t, pluginipc.SendAuth(ctx, tlsConn, cfg.Token, cfg.Name))
	line, err := readLine(tlsConn, maxAuthResponse)
	require.NoError(t, err)
	_, verb, _, parseErr := rpc.ParseLine(line)
	require.NoError(t, parseErr)
	require.Equal(t, "ok", verb)
	mc := rpc.NewMuxConn(rpc.NewConn(tlsConn, tlsConn))
	t.Cleanup(func() {
		_ = mc.Close() //nolint:errcheck // test teardown
	})
	return mc
}

func sendTestInventory(t *testing.T, mc *rpc.MuxConn, report fleet.InventoryReport) {
	t.Helper()
	payload, err := fleet.EncodeInventoryReport(report)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = mc.CallRPC(ctx, fleet.VerbInventoryReport, json.RawMessage(payload))
	require.NoError(t, err)
}

func sendTestHealth(t *testing.T, mc *rpc.MuxConn, report fleet.HealthReport) {
	t.Helper()
	payload, err := fleet.EncodeHealthReport(report)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = mc.CallRPC(ctx, fleet.VerbHealthReport, json.RawMessage(payload))
	require.NoError(t, err)
}

// fleetInventoryAnswer is the answer of a narrowed inventory line: the list
// under data, beside the pipe operations that ran.
type fleetInventoryAnswer struct {
	Data []fleetDeviceInventoryRow `json:"data"`
}

// inventoryRowFor answers the one row of the inventory line that names a device.
func inventoryRowFor(t *testing.T, server *pluginserver.Server, name string) fleetDeviceInventoryRow {
	t.Helper()
	var answer fleetInventoryAnswer
	registryAnswer(t, server, fleetDeviceInventoryPath+" | limit name "+name, &answer)
	require.Len(t, answer.Data, 1)
	return answer.Data[0]
}

// fullTestInventory is a report with every section available.
func fullTestInventory(serial string) fleet.InventoryReport {
	return fleet.InventoryReport{
		CollectedAt:     "2026-11-26T10:00:00Z",
		SoftwareVersion: "0.9.1-rc1",
		CPU:             fleet.InventoryCPU{Available: true, LogicalCPUs: 16, Model: "AMD EPYC 7313P"},
		NIC:             fleet.InventoryNIC{Available: true, Count: 2, Drivers: []string{"ice", "ixgbe"}},
		Memory: fleet.InventoryMemory{
			Available:  true,
			TotalBytes: 64 << 30,
			ECC:        &fleet.InventoryECC{CorrectableErrors: 3},
		},
		Storage: fleet.InventoryStorage{Available: true, DeviceCount: 2, TotalBytes: 1 << 40},
		DMI:     fleet.InventoryDMI{Available: true, Model: "Dell PowerEdge R650", Serial: serial},
	}
}

// fleetHealthAnswer is the answer of a narrowed health line: the list under
// data, beside the pipe operations that ran.
type fleetHealthAnswer struct {
	Data []fleetDeviceHealthRow `json:"data"`
}

// healthRowFor answers the one row of the health line that names a device.
func healthRowFor(t *testing.T, server *pluginserver.Server, name string) fleetDeviceHealthRow {
	t.Helper()
	var answer fleetHealthAnswer
	registryAnswer(t, server, fleetDeviceHealthPath+" | limit name "+name, &answer)
	require.Len(t, answer.Data, 1)
	return answer.Data[0]
}

// degradedTestHealth is a report of eight components, one of them degraded.
func degradedTestHealth() fleet.HealthReport {
	const checked = "2026-11-26T10:01:00Z"
	components := []fleet.HealthComponent{
		{Name: "bgp", Status: fleet.HealthStatusDegraded, Reason: "2 of 4 peers down", CheckedAt: checked},
	}
	for _, name := range []string{"config", "dns", "fib", "iface", "ntp", "ssh", "storage"} {
		components = append(components, fleet.HealthComponent{
			Name: name, Status: fleet.HealthStatusHealthy, CheckedAt: checked,
		})
	}
	return fleet.HealthReport{Status: fleet.HealthStatusDegraded, CheckedAt: checked, Components: components}
}

// startReportRecordsServer serves the declared devices over a store that holds
// an inventory and a health record for each reported name. A reported name that
// is not declared is a device the hub only remembers.
func startReportRecordsServer(t *testing.T, declared, reported []string) {
	t.Helper()
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	for _, name := range reported {
		record, err := json.Marshal(managedhub.ManagedDeviceRecord{
			Name: name,
			Inventory: &managedhub.ManagedInventorySnapshot{
				Report:     fullTestInventory("SN-" + name),
				ReceivedAt: time.Date(2026, 11, 26, 10, 0, 5, 0, time.UTC),
			},
			Health: &managedhub.ManagedHealthSnapshot{
				Report:     degradedTestHealth(),
				ReceivedAt: time.Date(2026, 11, 26, 10, 1, 5, 0, time.UTC),
			},
		})
		require.NoError(t, err)
		require.NoError(t, store.WriteKey(zefs.KeyFleetDeviceRecord.Key(name), record))
	}
	clients := make(map[string]string, len(declared))
	for _, name := range declared {
		clients[name] = testHubToken
	}
	srv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority:  testRoot(t),
		Store:      store,
		Listeners:  []managedhub.ManagedListener{{Addr: "127.0.0.1:0", Clients: clients}},
		ReadConfig: func(name string) ([]byte, error) { return []byte(name), nil },
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)
}

// TestFleetDeviceReportsUnnarrowed verifies that a report command with no
// `| limit` answers one row for each device the caller may read.
//
// VALIDATES: `show fleet device inventory` and `show fleet device health` list
// the devices of `show fleet devices` in the same order, mark a remembered
// device removed, omit a hidden one and refuse it by name as an absent one, and
// their rows are the rows `| limit name <name>` answers.
// PREVENTS: the bare command refused for want of a name, a remembered device
// dropped or shown as declared, a hidden device listed, or a registry that
// cannot be read answered as an empty or partial list.
func TestFleetDeviceReportsUnnarrowed(t *testing.T) {
	t.Run("inventory lists every device", func(t *testing.T) {
		startReportRecordsServer(t, []string{"edge-03", "core-01", "edge-01"}, []string{"edge-02", "edge-01"})
		server := registryDispatcher(t)

		var devices []fleetDeviceRow
		registryAnswer(t, server, fleetDevicesPath, &devices)
		var rows []map[string]any
		registryAnswer(t, server, fleetDeviceInventoryPath, &rows)
		require.Len(t, rows, 4)
		require.Len(t, devices, len(rows))
		for i, want := range []struct {
			name, status string
			removed      bool
		}{
			{"core-01", fleetReportStatusNotReported, false},
			{"edge-01", fleetReportStatusReported, false},
			{"edge-02", fleetReportStatusReported, true},
			{"edge-03", fleetReportStatusNotReported, false},
		} {
			require.Equal(t, want.name, devices[i].Name)
			require.Equal(t, want.name, rows[i]["name"])
			require.Equal(t, want.status, rows[i]["status"], want.name)
			require.Equal(t, want.removed, rows[i]["removed"], want.name)

			var narrowed struct {
				Data []map[string]any `json:"data"`
			}
			registryAnswer(t, server, fleetDeviceInventoryPath+" | limit name "+want.name, &narrowed)
			require.Equal(t, []map[string]any{rows[i]}, narrowed.Data, want.name)
		}
		require.Equal(t, "SN-edge-02", rows[2]["serial"])
	})

	t.Run("inventory omits a hidden device", func(t *testing.T) {
		startReportRecordsServer(t, []string{"core-01", "edge-01", "edge-02"}, []string{"core-01"})
		server := registryDispatcher(t)
		store := authz.NewStore()
		store.AddProfile(authz.Profile{
			Name: "edge-only",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
					{Number: 20, Action: authz.Allow, Match: "^show fleet device inventory.*$", Regex: true},
				},
			},
		})
		store.AssignProfiles("edge-op", []string{"edge-only"})
		server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})
		ctx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}

		resp, err := server.Dispatcher().Dispatch(ctx, fleetDeviceInventoryPath)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		data, err := plugin.ResponseJSON(resp, nil)
		require.NoError(t, err)
		var rows []fleetDeviceInventoryRow
		require.NoError(t, json.Unmarshal([]byte(data), &rows), data)
		require.Len(t, rows, 2)
		require.Equal(t, "edge-01", rows[0].Name)
		require.Equal(t, "edge-02", rows[1].Name)
		requireSameUnknownDeviceRefusal(t, server, ctx, fleetDeviceInventoryPath)
	})

	t.Run("inventory refuses an unreadable registry", func(t *testing.T) {
		startRegistryWithReader(t, func(name string) ([]byte, error) {
			if name == "edge-02" {
				return nil, errors.New("config store closed")
			}
			return []byte(name), nil
		})
		resp := dispatchRegistry(t, registryDispatcher(t), fleetDeviceInventoryPath)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, fleetDeviceInventoryPath+": unable to read the device registry")
	})

	t.Run("inventory answers 2000 devices", func(t *testing.T) {
		const count = 2000
		names := make([]string, 0, count)
		for i := range count {
			names = append(names, fmt.Sprintf("edge-%04d", i))
		}
		startReportRecordsServer(t, names, names)
		server := registryDispatcher(t)

		start := time.Now()
		resp := dispatchRegistry(t, server, fleetDeviceInventoryPath)
		data, err := plugin.ResponseJSON(resp, nil)
		elapsed := time.Since(start)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		t.Logf("inventory of %d devices: %d bytes in %s", count, len(data), elapsed)

		var rows []fleetDeviceInventoryRow
		require.NoError(t, json.Unmarshal([]byte(data), &rows))
		require.Len(t, rows, count)
		for i := range rows {
			require.Equal(t, names[i], rows[i].Name)
			require.True(t, rows[i].Reported, rows[i].Name)
		}
	})

	t.Run("health lists every device", func(t *testing.T) {
		startReportRecordsServer(t, []string{"edge-03", "core-01", "edge-01"}, []string{"edge-02", "edge-01"})
		server := registryDispatcher(t)

		var devices []fleetDeviceRow
		registryAnswer(t, server, fleetDevicesPath, &devices)
		var rows []map[string]any
		registryAnswer(t, server, fleetDeviceHealthPath, &rows)
		require.Len(t, rows, 4)
		require.Len(t, devices, len(rows))
		for i, want := range []struct {
			name, status string
			components   int
			removed      bool
		}{
			{"core-01", fleetReportStatusNotReported, 0, false},
			{"edge-01", "degraded", 8, false},
			{"edge-02", "degraded", 8, true},
			{"edge-03", fleetReportStatusNotReported, 0, false},
		} {
			require.Equal(t, want.name, devices[i].Name)
			require.Equal(t, want.name, rows[i]["name"])
			require.Equal(t, want.status, rows[i]["status"], want.name)
			require.Equal(t, want.components > 0, rows[i]["reported"], want.name)
			require.Equal(t, want.removed, rows[i]["removed"], want.name)
			components, isList := rows[i]["components"].([]any)
			require.True(t, isList, "components of %s is %v, want a list", want.name, rows[i]["components"])
			require.Len(t, components, want.components, want.name)

			var narrowed struct {
				Data []map[string]any `json:"data"`
			}
			registryAnswer(t, server, fleetDeviceHealthPath+" | limit name "+want.name, &narrowed)
			require.Equal(t, []map[string]any{rows[i]}, narrowed.Data, want.name)
		}
	})

	t.Run("health omits a hidden device", func(t *testing.T) {
		startReportRecordsServer(t, []string{"core-01", "edge-01", "edge-02"}, []string{"core-01"})
		server := registryDispatcher(t)
		store := authz.NewStore()
		store.AddProfile(authz.Profile{
			Name: "edge-only",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
					{Number: 20, Action: authz.Allow, Match: "^show fleet device health.*$", Regex: true},
				},
			},
		})
		store.AssignProfiles("edge-op", []string{"edge-only"})
		server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})
		ctx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}

		resp, err := server.Dispatcher().Dispatch(ctx, fleetDeviceHealthPath)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		data, err := plugin.ResponseJSON(resp, nil)
		require.NoError(t, err)
		var rows []fleetDeviceHealthRow
		require.NoError(t, json.Unmarshal([]byte(data), &rows), data)
		require.Len(t, rows, 2)
		require.Equal(t, "edge-01", rows[0].Name)
		require.Equal(t, "edge-02", rows[1].Name)
		requireSameUnknownDeviceRefusal(t, server, ctx, fleetDeviceHealthPath)
	})

	t.Run("health refuses an unreadable registry", func(t *testing.T) {
		startRegistryWithReader(t, func(name string) ([]byte, error) {
			if name == "edge-02" {
				return nil, errors.New("config store closed")
			}
			return []byte(name), nil
		})
		resp := dispatchRegistry(t, registryDispatcher(t), fleetDeviceHealthPath)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, fleetDeviceHealthPath+": unable to read the device registry")
	})

	t.Run("health answers 2000 devices", func(t *testing.T) {
		const count = 2000
		names := make([]string, 0, count)
		for i := range count {
			names = append(names, fmt.Sprintf("edge-%04d", i))
		}
		startReportRecordsServer(t, names, names)
		server := registryDispatcher(t)

		start := time.Now()
		resp := dispatchRegistry(t, server, fleetDeviceHealthPath)
		data, err := plugin.ResponseJSON(resp, nil)
		elapsed := time.Since(start)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		t.Logf("health of %d devices with 8 components each: %d bytes in %s", count, len(data), elapsed)

		var rows []fleetDeviceHealthRow
		require.NoError(t, json.Unmarshal([]byte(data), &rows))
		require.Len(t, rows, count)
		for i := range rows {
			require.Equal(t, names[i], rows[i].Name)
			require.True(t, rows[i].Reported, rows[i].Name)
			require.Len(t, rows[i].Components, 8, rows[i].Name)
		}
	})
}

// TestShowFleetHealthOmitsUndeclaredDevice asks for the estate summary of a hub
// that declares edge-01 and only remembers edge-02, both last reported degraded.
//
// VALIDATES: `show fleet health` counts and lists edge-01 alone, and its row
// carries the check time and the components of the stored report.
// PREVENTS: a device removed from the configuration still counted as degraded,
// or a degraded row that does not say when it was checked or what is wrong.
func TestShowFleetHealthOmitsUndeclaredDevice(t *testing.T) {
	startReportRecordsServer(t, []string{"edge-01"}, []string{"edge-01", "edge-02"})
	server := registryDispatcher(t)

	// The hub does remember edge-02. Without it, the summary proves nothing.
	require.True(t, healthRowFor(t, server, "edge-02").Removed)

	var summary fleetHealthSummaryDoc
	registryAnswer(t, server, fleetHealthPath, &summary)
	require.Equal(t, 1, summary.Total)
	require.Equal(t, 0, summary.Healthy)
	require.Equal(t, 1, summary.Degraded)
	require.Equal(t, 0, summary.Down)
	require.Equal(t, 0, summary.Unreported)
	require.Equal(t, []fleetHealthDeviceRow{{
		Name:       "edge-01",
		Status:     "degraded",
		Connected:  false,
		ReceivedAt: "2026-11-26T10:01:05Z",
		CheckedAt:  "2026-11-26T10:01:00Z",
		Components: degradedTestHealth().Components,
	}}, summary.Devices)
}

// TestFleetHealthRowComponentsNeverNull builds the row of a report that holds
// no component list.
//
// VALIDATES: the row answers an empty list.
// PREVENTS: "components":null, which a reader of the list cannot iterate.
func TestFleetHealthRowComponentsNeverNull(t *testing.T) {
	device := managedhub.ManagedDevice{
		Name:     "edge-01",
		Declared: true,
		Health: &managedhub.ManagedHealthSnapshot{
			Report: fleet.HealthReport{Status: fleet.HealthStatusHealthy, CheckedAt: "2026-11-26T10:01:00Z"},
		},
	}
	row := healthRowFromDevice(&device)
	require.True(t, row.Reported)
	require.NotNil(t, row.Components)
	require.Empty(t, row.Components)
}

// TestFleetRegistryFailureHidesUnreadableDevice breaks the stored
// configuration of one device and asks each list command as two callers.
//
// VALIDATES: a caller who may not read the broken device is refused without
// its name, and the hub reports the cause under its doctor code. A caller who
// may read it is told which device it is.
// PREVENTS: a storage failure telling an operator the name of a device the
// policy hides.
func TestFleetRegistryFailureHidesUnreadableDevice(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	startRegistryWithReader(t, func(name string) ([]byte, error) {
		if name == "edge-02" {
			return nil, errors.New("open /store/edge-02.conf: input/output error")
		}
		return []byte(name), nil
	})
	server := registryDispatcher(t)
	paths := []string{fleetDevicesPath, fleetDeviceInventoryPath, fleetDeviceHealthPath, fleetHealthPath}
	for _, path := range paths {
		resp := dispatchRegistry(t, server, path)
		require.Equal(t, plugin.StatusError, resp.Status, path)
		require.Contains(t, resp.Error, "read the hub configuration for edge-02", path)
	}

	entries := []authz.Entry{
		{Number: 1, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-01$", Regex: true},
	}
	number := uint32(10)
	for _, path := range paths {
		entries = append(entries, authz.Entry{Number: number, Action: authz.Allow, Match: "^" + path + "$", Regex: true})
		number++
	}
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "one-device",
		Run:  authz.Section{Default: authz.Deny, Entries: entries},
	})
	store.AssignProfiles("edge-op", []string{"one-device"})
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})
	ctx := &plugindispatch.CommandContext{Server: server, Username: "edge-op"}
	for _, path := range paths {
		resp, err := server.Dispatcher().Dispatch(ctx, path)
		require.NoError(t, err, path)
		require.Equal(t, plugin.StatusError, resp.Status, path)
		require.Contains(t, resp.Error, path+": unable to read the device registry", path)
		require.Contains(t, resp.Error, "ze show doctor", path)
		require.NotContains(t, resp.Error, "edge-02", path)
	}
	raised := 0
	for _, issue := range report.Errors(0) {
		if issue.Code == managedhub.CodeDoctorManagedDeviceConfigUnreadable && issue.Subject == "edge-02" {
			raised++
			require.Contains(t, issue.Message, "input/output error")
			require.Equal(t, "ze show data check", issue.Fix)
		}
	}
	require.Equal(t, 1, raised, "eight refused commands raise one event")
}

// TestFleetInventoryRefusesTwoDeviceNames asks for two devices on one line.
//
// VALIDATES: two different names are refused, naming both.
// PREVENTS: the second name being dropped in silence.
func TestFleetInventoryRefusesTwoDeviceNames(t *testing.T) {
	startRegistryForCommand(t)
	resp := dispatchRegistry(t, registryDispatcher(t),
		fleetDeviceInventoryPath+" | limit name edge-01 | limit name edge-02")
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "conflicting device names edge-01 and edge-02")
}

// TestFleetHealthRefusesTwoDeviceNames asks for two devices on one line.
//
// VALIDATES: two different names are refused, naming both.
// PREVENTS: the second name being dropped in silence.
func TestFleetHealthRefusesTwoDeviceNames(t *testing.T) {
	startRegistryForCommand(t)
	resp := dispatchRegistry(t, registryDispatcher(t),
		fleetDeviceHealthPath+" | limit name edge-01 | limit name edge-02")
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "conflicting device names edge-01 and edge-02")
}

func waitDeviceDisconnected(t *testing.T, name string) {
	t.Helper()
	require.Eventually(t, func() bool {
		dev, err := managedhub.ManagedDeviceByName(name)
		return err == nil && !dev.Connected
	}, 5*time.Second, 10*time.Millisecond, "device %s did not disconnect", name)
}

func TestShowFleetReportsUnreportedAndReportedAndDisconnected(t *testing.T) {
	addr := startReportCommandsServer(t, "edge-01", "edge-02", "edge-03", "edge-04")
	server := registryDispatcher(t)

	// Unreported device: explicit not-reported state with empty components array.
	var invUnreported map[string]any
	registryAnswer(t, server, fleetDeviceInventoryPath+" | limit name edge-01", &invUnreported)
	require.Equal(t, map[string]any{
		"data": []any{map[string]any{
			"name":        "edge-01",
			"connected":   false,
			"reported":    false,
			"status":      fleetReportStatusNotReported,
			"received-at": "",
			"removed":     false,
		}},
		"pipe": []any{map[string]any{"op": "limit", "arg": "name edge-01"}},
	}, invUnreported)

	var healthUnreported map[string]any
	registryAnswer(t, server, fleetDeviceHealthPath+" | limit name edge-01", &healthUnreported)
	require.Equal(t, map[string]any{
		"data": []any{map[string]any{
			"name":        "edge-01",
			"connected":   false,
			"reported":    false,
			"status":      fleetReportStatusNotReported,
			"received-at": "",
			"components":  []any{},
			"removed":     false,
		}},
		"pipe": []any{map[string]any{"op": "limit", "arg": "name edge-01"}},
	}, healthUnreported)

	var emptySummary fleetHealthSummaryDoc
	registryAnswer(t, server, fleetHealthPath, &emptySummary)
	require.Equal(t, 4, emptySummary.Total)
	require.Equal(t, 0, emptySummary.Healthy)
	require.Equal(t, 0, emptySummary.Degraded)
	require.Equal(t, 0, emptySummary.Down)
	require.Equal(t, 4, emptySummary.Unreported)
	require.NotNil(t, emptySummary.Devices)
	require.Empty(t, emptySummary.Devices)

	// Connect edge-01 (full inventory + healthy), edge-02 (partial inventory + degraded),
	// and edge-03 (down); leave edge-04 unreported.
	mc1 := connectReportCommandClient(t, addr, "edge-01")
	sendTestInventory(t, mc1, fleet.InventoryReport{
		CollectedAt:     "2026-11-26T10:00:00Z",
		SoftwareVersion: "0.9.1-rc1",
		CPU:             fleet.InventoryCPU{Available: true, LogicalCPUs: 16, Model: "AMD EPYC 7313P"},
		NIC:             fleet.InventoryNIC{Available: true, Count: 2, Drivers: []string{"ice", "ixgbe"}},
		Memory: fleet.InventoryMemory{
			Available:  true,
			TotalBytes: 64 << 30,
			ECC:        &fleet.InventoryECC{CorrectableErrors: 3, UncorrectableErrors: 0},
		},
		Storage: fleet.InventoryStorage{Available: true, DeviceCount: 2, TotalBytes: 1 << 40},
		DMI:     fleet.InventoryDMI{Available: true, Model: "Dell PowerEdge R650", Serial: "SN-EDGE-01"},
	})
	sendTestHealth(t, mc1, fleet.HealthReport{
		Status:    fleet.HealthStatusHealthy,
		CheckedAt: "2026-11-26T10:01:00Z",
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusHealthy, CheckedAt: "2026-11-26T10:01:00Z"},
		},
	})

	mc2 := connectReportCommandClient(t, addr, "edge-02")
	sendTestInventory(t, mc2, fleet.InventoryReport{
		CollectedAt:     "2026-11-26T10:02:00Z",
		SoftwareVersion: "0.9.1-rc1",
		CPU:             fleet.InventoryCPU{Available: true, LogicalCPUs: 4, Model: "Intel Xeon"},
		NIC:             fleet.InventoryNIC{Available: true, Count: 0},
		Memory:          fleet.InventoryMemory{Available: true, TotalBytes: 16 << 30},
		Storage:         fleet.InventoryStorage{Available: false},
		DMI:             fleet.InventoryDMI{Available: false},
	})
	sendTestHealth(t, mc2, fleet.HealthReport{
		Status:    fleet.HealthStatusDegraded,
		CheckedAt: "2026-11-26T10:02:30Z",
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDegraded, Reason: "2 of 4 peers down", CheckedAt: "2026-11-26T10:02:30Z"},
		},
	})

	mc3 := connectReportCommandClient(t, addr, "edge-03")
	sendTestHealth(t, mc3, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: "2026-11-26T10:03:00Z",
		Components: []fleet.HealthComponent{
			{Name: "fib", Status: fleet.HealthStatusDown, Reason: "netlink sync failed", CheckedAt: "2026-11-26T10:03:00Z"},
		},
	})

	// Check full inventory answer including ECC, DMI, software version, and absence of SMART/drive serials.
	invResp := dispatchRegistry(t, server, fleetDeviceInventoryPath+" | limit name edge-01")
	require.Equal(t, plugin.StatusDone, invResp.Status, "%s", invResp.Error)
	rawInvJSON, err := plugin.ResponseJSON(invResp, nil)
	require.NoError(t, err)
	lowerInvJSON := strings.ToLower(rawInvJSON)
	require.NotContains(t, lowerInvJSON, "smart")
	require.NotContains(t, lowerInvJSON, "drive-serial")

	var invAnswer fleetInventoryAnswer
	require.NoError(t, json.Unmarshal([]byte(rawInvJSON), &invAnswer))
	require.Len(t, invAnswer.Data, 1)
	invDoc := invAnswer.Data[0]
	require.Equal(t, "edge-01", invDoc.Name)
	require.True(t, invDoc.Connected)
	require.True(t, invDoc.Reported)
	require.Equal(t, fleetReportStatusReported, invDoc.Status)
	require.NotEmpty(t, invDoc.ReceivedAt)
	_, err = time.Parse(time.RFC3339Nano, invDoc.ReceivedAt)
	require.NoError(t, err)
	require.Equal(t, "2026-11-26T10:00:00Z", invDoc.CollectedAt)
	require.Equal(t, "0.9.1-rc1", invDoc.SoftwareVersion)
	require.Equal(t, "Dell PowerEdge R650", invDoc.Model)
	require.Equal(t, "SN-EDGE-01", invDoc.Serial)
	require.NotNil(t, invDoc.CPU)
	require.Equal(t, 16, invDoc.CPU.LogicalCPUs)
	require.NotNil(t, invDoc.NIC)
	require.Equal(t, []string{"ice", "ixgbe"}, invDoc.NIC.Drivers)
	require.NotNil(t, invDoc.Memory)
	require.NotNil(t, invDoc.Memory.ECC)
	require.Equal(t, uint64(3), invDoc.Memory.ECC.CorrectableErrors)
	require.NotNil(t, invDoc.Storage)
	require.Equal(t, 2, invDoc.Storage.DeviceCount)
	require.NotNil(t, invDoc.DMI)
	require.True(t, invDoc.DMI.Available)

	// Pipe selector resolution against the YANG command schema resolves the
	// same inventory and health JSON as text dispatch, and refuses an omitted name.
	healthResp := dispatchRegistry(t, server, fleetDeviceHealthPath+" | limit name edge-01")
	require.Equal(t, plugin.StatusDone, healthResp.Status, "%s", healthResp.Error)
	rawHealthJSON, err := plugin.ResponseJSON(healthResp, nil)
	require.NoError(t, err)
	var healthAnswer fleetHealthAnswer
	require.NoError(t, json.Unmarshal([]byte(rawHealthJSON), &healthAnswer))
	require.Len(t, healthAnswer.Data, 1)
	healthPos := healthAnswer.Data[0]
	require.Equal(t, "edge-01", healthPos.Name)
	require.Equal(t, "healthy", healthPos.Status)

	for _, cmd := range []struct {
		path    string
		handler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)
		want    string
	}{
		{fleetDeviceInventoryPath, handleFleetDeviceInventory, rawInvJSON},
		{fleetDeviceHealthPath, handleFleetDeviceHealth, rawHealthJSON},
	} {
		validated, validateErr := command.ValidateModelArgs(cmd.path, nil, nil)
		require.NoError(t, validateErr, cmd.path)
		validated = validated.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{fleetDeviceNameLeaf, "edge-01"}}})
		resp, handleErr := cmd.handler(&plugindispatch.CommandContext{}, validated)
		require.NoError(t, handleErr, cmd.path)
		require.Equal(t, plugin.StatusDone, resp.Status, "%s: %s", cmd.path, resp.Error)
		gotJSON, jsonErr := plugin.ResponseJSON(resp, nil)
		require.NoError(t, jsonErr, cmd.path)
		var wantMap map[string]any
		var got any
		require.NoError(t, json.Unmarshal([]byte(cmd.want), &wantMap), cmd.path)
		require.NoError(t, json.Unmarshal([]byte(gotJSON), &got), cmd.path)
		require.Equal(t, []any{map[string]any{"op": "limit", "arg": "name edge-01"}}, wantMap["pipe"], cmd.path)
		delete(wantMap, "pipe")
		// The dispatcher puts a list under data beside pipe.
		require.Equal(t, map[string]any{"data": got}, wantMap, cmd.path)
	}

	// Check partial inventory answer: unavailable DMI omits top-level model/serial and marks available=false.
	partialInv := inventoryRowFor(t, server, "edge-02")
	require.True(t, partialInv.Reported)
	require.Empty(t, partialInv.Model)
	require.Empty(t, partialInv.Serial)
	require.NotNil(t, partialInv.Storage)
	require.False(t, partialInv.Storage.Available)
	require.NotNil(t, partialInv.DMI)
	require.False(t, partialInv.DMI.Available)
	require.NotNil(t, partialInv.Memory)
	require.Nil(t, partialInv.Memory.ECC)

	// Check degraded health detail.
	healthDoc := healthRowFor(t, server, "edge-02")
	require.Equal(t, "edge-02", healthDoc.Name)
	require.True(t, healthDoc.Connected)
	require.True(t, healthDoc.Reported)
	require.Equal(t, "degraded", healthDoc.Status)
	require.NotEmpty(t, healthDoc.ReceivedAt)
	require.Equal(t, "2026-11-26T10:02:30Z", healthDoc.CheckedAt)
	require.Len(t, healthDoc.Components, 1)
	require.Equal(t, "bgp", healthDoc.Components[0].Name)
	require.Equal(t, "2 of 4 peers down", healthDoc.Components[0].Reason)

	// Check fleet health summary.
	var summary fleetHealthSummaryDoc
	registryAnswer(t, server, fleetHealthPath, &summary)
	require.Equal(t, 4, summary.Total)
	require.Equal(t, 1, summary.Healthy)
	require.Equal(t, 1, summary.Degraded)
	require.Equal(t, 1, summary.Down)
	require.Equal(t, 1, summary.Unreported)
	require.Len(t, summary.Devices, 2)
	require.Equal(t, "edge-02", summary.Devices[0].Name)
	require.Equal(t, "degraded", summary.Devices[0].Status)
	require.True(t, summary.Devices[0].Connected)
	require.Equal(t, healthDoc.ReceivedAt, summary.Devices[0].ReceivedAt)
	require.Equal(t, "edge-03", summary.Devices[1].Name)
	require.Equal(t, "down", summary.Devices[1].Status)
	require.True(t, summary.Devices[1].Connected)

	// Disconnect edge-01 and edge-02; snapshots and receipt timestamps must survive.
	require.NoError(t, mc1.Close())
	require.NoError(t, mc2.Close())
	waitDeviceDisconnected(t, "edge-01")
	waitDeviceDisconnected(t, "edge-02")

	invOffline := inventoryRowFor(t, server, "edge-01")
	require.False(t, invOffline.Connected)
	require.True(t, invOffline.Reported)
	require.Equal(t, fleetReportStatusReported, invOffline.Status)
	require.Equal(t, invDoc.ReceivedAt, invOffline.ReceivedAt)
	require.Equal(t, invDoc.Model, invOffline.Model)
	require.Equal(t, invDoc.Serial, invOffline.Serial)

	healthOffline := healthRowFor(t, server, "edge-02")
	require.False(t, healthOffline.Connected)
	require.True(t, healthOffline.Reported)
	require.Equal(t, "degraded", healthOffline.Status)
	require.Equal(t, healthDoc.ReceivedAt, healthOffline.ReceivedAt)
	require.Len(t, healthOffline.Components, 1)

	var summaryOffline fleetHealthSummaryDoc
	registryAnswer(t, server, fleetHealthPath, &summaryOffline)
	require.Equal(t, 4, summaryOffline.Total)
	require.Equal(t, 1, summaryOffline.Healthy)
	require.Equal(t, 1, summaryOffline.Degraded)
	require.Equal(t, 1, summaryOffline.Down)
	require.Equal(t, 1, summaryOffline.Unreported)
	require.Len(t, summaryOffline.Devices, 2)
	require.Equal(t, "edge-02", summaryOffline.Devices[0].Name)
	require.False(t, summaryOffline.Devices[0].Connected)
	require.Equal(t, healthDoc.ReceivedAt, summaryOffline.Devices[0].ReceivedAt)
}

func TestShowFleetReportsRefusalsAndCompletion(t *testing.T) {
	// Not serving: all three commands refuse with registryReadRefusal, the
	// unnarrowed inventory and health included, which never answer an empty
	// list then.
	server := registryDispatcher(t)
	for _, cmd := range []string{
		fleetDeviceInventoryPath,
		fleetDeviceInventoryPath + " | limit name edge-01",
		fleetDeviceHealthPath,
		fleetDeviceHealthPath + " | limit name edge-01",
		fleetHealthPath,
	} {
		resp := dispatchRegistry(t, server, cmd)
		require.Equal(t, plugin.StatusError, resp.Status, cmd)
		require.Contains(t, resp.Error, cmd+": unable to read the device registry", cmd)
		require.Contains(t, resp.Error, "ze show doctor", cmd)
	}

	// Neither command needs a name, so a direct handler call is refused only
	// for a limit that names no device, never answered with every device. The
	// refusal names show fleet devices.
	var limitWithoutName command.ValidatedArgs
	limitWithoutName = limitWithoutName.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit}})
	for _, tc := range []struct {
		label   string
		path    string
		handler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)
	}{
		{"inventory", fleetDeviceInventoryPath, handleFleetDeviceInventory},
		{"health", fleetDeviceHealthPath, handleFleetDeviceHealth},
	} {
		resp, err := tc.handler(&plugindispatch.CommandContext{}, limitWithoutName)
		require.NoError(t, err, tc.label)
		require.Equal(t, plugin.StatusError, resp.Status, tc.label)
		require.Contains(t, resp.Error, "a device name is required", tc.label)
		require.Contains(t, resp.Error, fleetDevicesPath, tc.label)
		require.Contains(t, resp.Error, tc.path+" | limit name <name>", tc.label)
	}

	// Start serving and check the unknown-device and old-form refusals, and the
	// bare commands.
	startReportCommandsServer(t, "edge-01", "edge-02")
	for _, cmd := range []string{
		fleetDeviceInventoryPath + " | limit name absent",
		fleetDeviceHealthPath + " | limit name absent",
	} {
		resp := dispatchRegistry(t, server, cmd)
		require.Equal(t, plugin.StatusError, resp.Status, cmd)
		require.Contains(t, resp.Error, cmd+": unknown device", cmd)
		require.Contains(t, resp.Error, fleetDevicesPath, cmd)
	}
	// The bare inventory answers the list, with both devices of this hub.
	var bareInventory []fleetDeviceInventoryRow
	registryAnswer(t, server, fleetDeviceInventoryPath, &bareInventory)
	require.Len(t, bareInventory, 2)
	require.Equal(t, "edge-01", bareInventory[0].Name)
	require.Equal(t, "edge-02", bareInventory[1].Name)
	// So does the bare health.
	var bareHealth []fleetDeviceHealthRow
	registryAnswer(t, server, fleetDeviceHealthPath, &bareHealth)
	require.Len(t, bareHealth, 2)
	require.Equal(t, "edge-01", bareHealth[0].Name)
	require.Equal(t, "edge-02", bareHealth[1].Name)
	for _, cmd := range []string{
		fleetDeviceInventoryPath + " name edge-01",
		fleetDeviceHealthPath + " name edge-01",
	} {
		refusal := dispatchRefused(t, server, &plugindispatch.CommandContext{Server: server}, cmd)
		require.Contains(t, refusal, "does not take", cmd)
	}

	// Check column and | limit pipe Tab completion for all report commands.
	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(schema)
	completer := command.NewTreeCompleter(tree)
	for _, tc := range []struct {
		line string
		want []string
	}{
		{fleetDeviceInventoryPath + " | select software-", []string{"software-version"}},
		{fleetDeviceHealthPath + " | select check", []string{"checked-at"}},
		{fleetHealthPath + " | select unrep", []string{"unreported"}},
		{fleetDeviceInventoryPath + " | lim", []string{"limit"}},
		{fleetDeviceInventoryPath + " | limit ", []string{"name"}},
		{fleetDeviceHealthPath + " | lim", []string{"limit"}},
		{fleetDeviceHealthPath + " | limit ", []string{"name"}},
		{fleetDevicePath + " | lim", []string{"limit"}},
		{fleetDevicePath + " | limit ", []string{"name"}},
	} {
		suggestions, completeErr := completer.CompleteChecked(tc.line)
		require.NoError(t, completeErr, tc.line)
		var fields []string
		for _, suggestion := range suggestions {
			fields = append(fields, suggestion.Text)
		}
		require.Equal(t, tc.want, fields, tc.line)
	}
}
