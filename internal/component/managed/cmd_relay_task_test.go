// Design: docs/architecture/fleet-config.md -- relay tasks: cancel, text rights, output limit
// Related: cmd_tool.go -- relayTaskExecution
// Related: cmd_relay.go -- ExecuteRelayGroupRead

package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	relayFleetLabel   = "rack=r1"
	relayFleetCommand = "show relay work"
	relayFleetAll     = "full-op" // sees every device
	relayFleetEdge    = "edge-op" // sees edge-01 only
)

// relayFleet is a serving hub with connected devices that all carry
// relayFleetLabel.
type relayFleet struct {
	store  *managedhub.ManagedTaskStore
	server *pluginserver.Server
}

// startRelayFleet connects one device for each name. serve answers every command
// that the hub sends, and its context ends when the hub cancels the command.
func startRelayFleet(
	t *testing.T,
	names []string,
	serve func(ctx context.Context, device string) (*plugin.Response, error),
) relayFleet {
	t.Helper()
	root := testRoot(t)
	installCA(t, root)
	clients := make(map[string]string, len(names))
	labels := make(map[string]map[string]string, len(names))
	for _, name := range names {
		clients[name] = testHubToken
		labels[name] = map[string]string{"rack": "r1"}
	}
	hub, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Listeners: []managedhub.ManagedListener{{
			Addr: "127.0.0.1:0", Clients: clients, ClientLabels: labels,
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hub.Start(t.Context()))
	t.Cleanup(hub.Stop)

	deviceCommands := plugindispatch.NewDispatcher()
	for _, line := range []string{relayFleetCommand, "show version"} {
		require.NoError(t, deviceCommands.RegisterWithOptions(line,
			func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
			}, "test read", plugindispatch.RegisterOptions{ReadOnly: true}))
	}

	addr := hub.Addrs()[0].String()
	grant := grantOf(t, "admin", "admin")
	for _, name := range names {
		mc := connectReportCommandClient(t, addr, name)
		t.Cleanup(func() { _ = mc.Close() })
		stopRelay, relayErr := startRelaySession(t.Context(), mc, &ClientConfig{
			Name:       name,
			RelayPool:  newTestRelayPool(t),
			RelayGrant: func() RelayGrant { return grant },
			Relay: RelayDaemon{
				Dispatcher: func() *plugindispatch.Dispatcher { return deviceCommands },
				Dispatch: func(ctx context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
					return serve(ctx, name)
				},
				LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
			},
		}, addr)
		require.NoError(t, relayErr)
		t.Cleanup(stopRelay)
		callResyncFetch(t, mc, fleet.ConfigFetchRequest{
			Relay: &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "admin"},
		})
	}

	accounts := authz.NewStore()
	accounts.AddProfile(authz.Profile{
		Name: "relay-fleet-all",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	accounts.AssignProfiles(relayFleetAll, []string{"relay-fleet-all"})
	accounts.AddProfile(authz.Profile{
		Name: "relay-fleet-edge",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-01$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^request fleet task id .*$", Regex: true},
			},
		},
	})
	accounts.AssignProfiles(relayFleetEdge, []string{"relay-fleet-edge"})
	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: accounts})

	store, _, err := managedhub.ManagedTasks()
	require.NoError(t, err)
	return relayFleet{store: store, server: server}
}

// caller is the context of the account that may run and see everything.
func (f relayFleet) caller() *plugindispatch.CommandContext {
	return &plugindispatch.CommandContext{
		Server: f.server, Surface: command.SurfaceCLI.String(), Username: relayFleetAll,
	}
}

// targets answers the targets of a task by device name.
func (f relayFleet) targets(t *testing.T, taskID string) (managedhub.FleetTask, map[string]*managedhub.FleetTaskTarget) {
	t.Helper()
	task, err := f.store.GetTask(taskID)
	require.NoError(t, err)
	byDevice := make(map[string]*managedhub.FleetTaskTarget, len(task.Targets))
	for _, target := range task.Targets {
		byDevice[target.Device] = target
	}
	return task, byDevice
}

// runLabel runs relayFleetCommand on the whole fleet and answers its rows.
func (f relayFleet) runLabel(t *testing.T) *RelayGroupResult {
	t.Helper()
	resp, err := startRelayedLabelTask(f.caller(), relayFleetLabel, relayFleetCommand)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	result, ok := resp.Data.(*RelayGroupResult)
	require.True(t, ok)
	return result
}

// onlyTask answers the one task that the hub keeps.
func (f relayFleet) onlyTask(t *testing.T) managedhub.FleetTask {
	t.Helper()
	tasks := f.store.ListTasks().Tasks
	require.Len(t, tasks, 1)
	return tasks[0]
}

// decodeAnswer reads the data of a command that must have succeeded into doc.
func decodeAnswer(t *testing.T, resp *plugin.Response, doc any) {
	t.Helper()
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	raw, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(raw), doc))
}

func nextDevice(t *testing.T, events <-chan string, what string) string {
	t.Helper()
	select {
	case device := <-events:
		return device
	case <-time.After(holdWait):
		require.Fail(t, "no device "+what)
		return ""
	}
}

// gatedDevices answers a serve function that reports each device that entered,
// holds it until release is called, and reports each device the hub stopped.
func gatedDevices(t *testing.T) (serve func(context.Context, string) (*plugin.Response, error), entered, stopped chan string, release func()) {
	t.Helper()
	entered, stopped = make(chan string, 8), make(chan string, 8)
	gate := make(chan struct{})
	var opened atomic.Bool
	release = func() {
		if opened.CompareAndSwap(false, true) {
			close(gate)
		}
	}
	t.Cleanup(release)
	serve = func(ctx context.Context, device string) (*plugin.Response, error) {
		entered <- device
		select {
		case <-gate:
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"from": device}), nil
		case <-ctx.Done():
			stopped <- device
			return nil, ctx.Err()
		}
	}
	return serve, entered, stopped, release
}

// VALIDATES: an account that sees one of two devices of a running task cancels
// that device only: the other device answers, its result is kept, and the task
// ends.
// PREVENTS: a cancel that stops the work on devices the account may not see and
// leaves their targets running for ever, each such task holding an operator slot.
func TestCancelStopsOnlyTheDevicesTheAccountSees(t *testing.T) {
	serve, entered, stopped, release := gatedDevices(t)
	f := startRelayFleet(t, []string{"core-01", "edge-01"}, serve)
	t.Cleanup(release) // before the devices and the hub stop

	started := dispatchTaskCommand(t, f.server, relayFleetAll,
		`request fleet tool id system-version run "core-01 edge-01"`)
	var doc fleetToolRunDoc
	decodeAnswer(t, started, &doc)
	nextDevice(t, entered, "started")
	nextDevice(t, entered, "started")

	canceled := dispatchTaskCommand(t, f.server, relayFleetEdge, "request fleet task id "+doc.ID+" cancel")
	var cancelDoc fleetTaskCancelDoc
	decodeAnswer(t, canceled, &cancelDoc)
	assert.Equal(t, []string{"edge-01"}, cancelDoc.Devices)
	assert.Equal(t, "edge-01", nextDevice(t, stopped, "stopped"))

	release()
	waitActiveRelayTask(doc.ID)

	task, targets := f.targets(t, doc.ID)
	assert.Equal(t, managedhub.TaskTargetCanceled, targets["edge-01"].State)
	assert.Equal(t, managedhub.TaskTargetSucceeded, targets["core-01"].State)
	assert.Contains(t, targets["core-01"].Answer, "core-01")
	assert.False(t, task.State.IsActive(), "the task must end and give its slot back")
	assert.Equal(t, managedhub.TaskStateSucceeded, task.State, "the devices nobody canceled decide how the task ends")
	for account, want := range map[string]managedhub.FleetTaskState{
		relayFleetAll:  managedhub.TaskStateSucceeded,
		relayFleetEdge: managedhub.TaskStateCanceled, // sees the canceled device only
	} {
		var shown fleetTaskDetailDoc
		decodeAnswer(t, dispatchTaskCommand(t, f.server, account, fleetTaskPath+" "+doc.ID), &shown)
		assert.Equal(t, string(want), shown.State, account)
	}
	assert.Empty(t, stopped, "only the canceled device may stop")
}

// VALIDATES: the answer of a cancel gives the state of the devices the account may
// see, as `show fleet task` does.
// PREVENTS: an account reading there how devices it may not see ended.
func TestCancelAnswersTheStateTheAccountMaySee(t *testing.T) {
	f := startRelayFleet(t, []string{"core-01", "edge-01"}, nil)
	task, err := f.store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindDiagnosticRun, Actor: relayFleetAll, ToolID: "system-version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "core-01", State: managedhub.TaskTargetRunning},
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, f.store.UpdateTarget(task.ID, "core-01",
		managedhub.FleetTaskTargetUpdate{State: managedhub.TaskTargetSucceeded}))

	var doc fleetTaskCancelDoc
	decodeAnswer(t, dispatchTaskCommand(t, f.server, relayFleetEdge, "request fleet task id "+task.ID+" cancel"), &doc)
	assert.Equal(t, []string{"edge-01"}, doc.Devices)
	assert.Equal(t, string(managedhub.TaskStateCanceled), doc.State)
}

// VALIDATES: a target canceled after its task was stored and before the workers
// started is never asked, and the other devices are.
// PREVENTS: a cancel lost in that window, which would run the command on a device
// whose target already reads canceled.
func TestCancelBeforeTheWorkStartsIsKept(t *testing.T) {
	asked := make(chan string, 8)
	f := startRelayFleet(t, []string{"core-01", "edge-01"},
		func(_ context.Context, device string) (*plugin.Response, error) {
			asked <- device
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"from": device}), nil
		})
	devices := []string{"core-01", "edge-01"}
	task, err := f.store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindDiagnosticRun, Actor: relayFleetAll, ToolID: "system-version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: devices[0], State: managedhub.TaskTargetRunning},
			{Device: devices[1], State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	resp := dispatchTaskCommand(t, f.server, relayFleetEdge, "request fleet task id "+task.ID+" cancel")
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)

	startRelayTaskExecution(f.store, task.ID, pathFleetToolRun, "system-version", "show version",
		managedhub.ResolveFleetDeviceScope(f.caller()), relayFleetAll, command.SurfaceCLI.String(), devices)
	waitActiveRelayTask(task.ID)

	_, targets := f.targets(t, task.ID)
	assert.Equal(t, managedhub.TaskTargetCanceled, targets["edge-01"].State)
	assert.Equal(t, managedhub.TaskTargetSucceeded, targets["core-01"].State)
	require.Len(t, asked, 1)
	assert.Equal(t, "core-01", <-asked)
}

// VALIDATES: the task of a label command exists while a device still works, and
// a cancel stops that device. The caller then reads that an operator canceled it.
// PREVENTS: a task that is stored only after the last device answered, so a group
// command of five minutes is neither visible nor cancelable.
func TestLabelTaskIsCancelableWhileItRuns(t *testing.T) {
	serve, entered, stopped, release := gatedDevices(t)
	f := startRelayFleet(t, []string{"edge-01"}, serve)
	t.Cleanup(release) // before the devices and the hub stop

	type outcome struct {
		resp *plugin.Response
		err  error
	}
	answered := make(chan outcome, 1)
	go func() {
		resp, err := startRelayedLabelTask(f.caller(), relayFleetLabel, relayFleetCommand)
		answered <- outcome{resp: resp, err: err}
	}()
	nextDevice(t, entered, "started")

	running := f.onlyTask(t)
	assert.Equal(t, managedhub.TaskKindRelayedCommand, running.Kind)
	assert.Equal(t, managedhub.TaskStateRunning, running.State)
	resp := dispatchTaskCommand(t, f.server, relayFleetAll, "request fleet task id "+running.ID+" cancel")
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	assert.Equal(t, "edge-01", nextDevice(t, stopped, "stopped"))

	var got outcome
	select {
	case got = <-answered:
	case <-time.After(holdWait):
		require.Fail(t, "the canceled label command did not answer")
	}
	require.NoError(t, got.err)
	result, ok := got.resp.Data.(*RelayGroupResult)
	require.True(t, ok)
	require.Len(t, result.Devices, 1)
	assert.Equal(t, plugin.StatusError, result.Devices[0].Status)
	assert.Contains(t, result.Devices[0].Error, "an operator canceled this device")
	_, targets := f.targets(t, running.ID)
	assert.Equal(t, managedhub.TaskTargetCanceled, targets["edge-01"].State)
}

// VALIDATES: a label command that cannot have a task is refused with the limit it
// met, and asks no device.
// PREVENTS: an unrecorded group command beside the 24 active operator tasks.
func TestLabelCommandNeedsATaskSlot(t *testing.T) {
	var asked atomic.Int32
	f := startRelayFleet(t, []string{"edge-01"},
		func(context.Context, string) (*plugin.Response, error) {
			asked.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		})
	for range managedhub.FleetTaskOperatorActiveMax {
		_, err := f.store.StartOperatorTask(managedhub.FleetTaskStartSpec{
			Kind: managedhub.TaskKindDiagnosticRun, Actor: relayFleetAll, ToolID: "system-version",
			Targets: []managedhub.FleetTaskTargetInput{{Device: "edge-01", State: managedhub.TaskTargetRunning}},
		})
		require.NoError(t, err)
	}

	resp, err := startRelayedLabelTask(f.caller(), relayFleetLabel, relayFleetCommand)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "active operator tasks reached bound 24")
	assert.Zero(t, asked.Load())
}

// VALIDATES: a label command stops asking devices when the answers it can keep
// reached the total limit. The rows stay in name order, the first ones are whole,
// and the others say that they were omitted.
// PREVENTS: a hub that holds up to 4 MiB for each device of a large group until
// the last one answered.
//
// Five answers pass the limit. Before the fifth is kept, eight workers and four
// answered devices make at most twelve devices asked, and every later device is
// behind the cut.
func TestLabelCommandStopsAskingAtTheOutputLimit(t *testing.T) {
	const devices, whole, askedMax = 24, 4, 12
	names := make([]string, devices)
	for i := range names {
		names[i] = fmt.Sprintf("grp-%02d", i+1)
	}
	blob := strings.Repeat("A", 900_000)
	var asked atomic.Int32
	f := startRelayFleet(t, names, func(context.Context, string) (*plugin.Response, error) {
		asked.Add(1)
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"blob": blob}), nil
	})

	result := f.runLabel(t)
	assert.LessOrEqual(t, asked.Load(), int32(askedMax))
	assert.True(t, result.Truncated)
	require.Len(t, result.Devices, devices)
	for i := range result.Devices {
		row := &result.Devices[i]
		assert.Equal(t, names[i], row.Device)
		if i < whole {
			assert.Equal(t, plugin.StatusDone, row.Status, row.Device)
			assert.Greater(t, len(row.Data), len(blob), row.Device)
			continue
		}
		assert.True(t, row.Truncated, row.Device)
		assert.Empty(t, row.Data, row.Device)
		assert.Contains(t, row.Error, "4 MiB", row.Device)
	}
	assert.False(t, f.onlyTask(t).State.IsActive())
}

// VALIDATES: a device that stops in the middle of a streamed answer is neither
// done in the group result nor succeeded in the task, and what it sent is kept.
// PREVENTS: a status read before the rows were walked, which is always done.
func TestCutDeviceAnswerIsNotDone(t *testing.T) {
	const rows = rpc.AnswerBufferThreshold + 10 // enough to stream
	f := startRelayFleet(t, []string{"edge-01", "edge-02"},
		func(_ context.Context, device string) (*plugin.Response, error) {
			if device == "edge-02" {
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{"from": device}), nil
			}
			resp := &plugin.Response{Status: plugin.StatusDone}
			resp.Data = plugin.Records{Key: "rows", Rows: func(yield func(rpc.RowRecord) bool) {
				for range rows {
					if !yield(rpc.RowRecord{Item: rpc.RawRow(`{"n":1}`)}) {
						return
					}
				}
				_ = resp.CompleteRecordAnswer(&rpc.ExecuteCommandRecordAnswer{Count: rows, Message: "the table went away"})
			}}
			return resp, nil
		})

	result := f.runLabel(t)
	require.Len(t, result.Devices, 2)
	assert.Equal(t, rpc.VerdictAborted, result.Devices[0].Status)
	assert.Contains(t, result.Devices[0].Error, "the table went away")
	assert.Contains(t, string(result.Devices[0].Data), `"n":1`)
	assert.Equal(t, plugin.StatusDone, result.Devices[1].Status)

	_, targets := f.targets(t, f.onlyTask(t).ID)
	assert.Equal(t, managedhub.TaskTargetFailed, targets["edge-01"].State)
	assert.Contains(t, targets["edge-01"].Reason, "the table went away")
	assert.Equal(t, managedhub.TaskTargetSucceeded, targets["edge-02"].State)
}

// VALIDATES: a retry that the request authorizer refuses for one of its devices
// opens no task, also when it allowed another one first.
// PREVENTS: a canceled task in the list for a retry that never ran.
func TestRefusedRetryOpensNoTask(t *testing.T) {
	f := startRelayFleet(t, []string{"edge-01", "edge-02"},
		func(context.Context, string) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		})
	accounts := authz.NewStore()
	accounts.AddProfile(authz.Profile{
		Name: "relay-fleet-all",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	accounts.AssignProfiles(relayFleetAll, []string{"relay-fleet-all"})
	f.server.Dispatcher().SetAuthorizer(&toolSpyAuthorizer{
		inner:     authz.StoreAuthorizer{Store: accounts},
		denyExact: map[string]bool{"request fleet command device edge-02 run show version": true},
	})

	failed, err := f.store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindDiagnosticRun, Actor: relayFleetAll, ToolID: "system-version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "edge-02", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	for _, device := range []string{"edge-01", "edge-02"} {
		require.NoError(t, f.store.UpdateTarget(failed.ID, device, managedhub.FleetTaskTargetUpdate{
			State: managedhub.TaskTargetFailed, Reason: "offline",
		}))
	}

	resp := dispatchTaskCommand(t, f.server, relayFleetAll, "request fleet task id "+failed.ID+" retry")
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "retry refused for device edge-02")
	assert.Equal(t, failed.ID, f.onlyTask(t).ID)
}

// VALIDATES: the stored summary of a label task does not hold the command line.
// PREVENTS: the line in the task-ended notice, which copies the summary to every
// account that sees one of the devices.
func TestLabelTaskSummaryHoldsNoCommand(t *testing.T) {
	f := startRelayFleet(t, []string{"edge-01"},
		func(context.Context, string) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		})
	f.runLabel(t)

	task := f.onlyTask(t)
	assert.Equal(t, relayFleetCommand, task.LabelLine)
	assert.NotContains(t, task.Summary, relayFleetCommand)
	assert.Contains(t, task.Summary, relayFleetLabel)
}

// VALIDATES: an account without the relay read right reads neither the command
// line nor the text of a device, in the list or in one task, and is told so. The
// reason that the hub itself wrote for a cancel stays visible. An account with
// the right on one device reads the command and the text of that device.
// PREVENTS: the answer hidden while the same text is shown as the reason, and the
// command hidden while the summary repeats it.
func TestRelayTextNeedsTheReadClass(t *testing.T) {
	const line, deviceText = "show bgp neighbor 192.0.2.7", "peer 198.51.100.9 is down"
	clk := sim.NewFakeClock(time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC))
	_, server := startTaskCommandsDispatcher(t, clk)
	store, _, err := managedhub.ManagedTasks()
	require.NoError(t, err)

	for _, kind := range []string{managedhub.TaskKindRelayedCommand, managedhub.TaskKindDiagnosticRun} {
		t.Run(kind, func(t *testing.T) {
			spec := managedhub.FleetTaskStartSpec{
				Kind: kind, Actor: "ops", Summary: "Run Version", ToolID: "system-version",
				Targets: []managedhub.FleetTaskTargetInput{
					{Device: "edge-01", State: managedhub.TaskTargetRunning},
					{Device: "edge-02", State: managedhub.TaskTargetRunning},
				},
			}
			if kind == managedhub.TaskKindRelayedCommand {
				spec.ToolID = ""
				spec.LabelLine = line
				spec.Summary = "Run " + line + " on rack=r1"
			}
			task, startErr := store.StartOperatorTask(spec)
			require.NoError(t, startErr)
			require.NoError(t, store.UpdateTarget(task.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
				State: managedhub.TaskTargetFailed, Reason: deviceText,
			}))
			_, _, cancelErr := store.CancelTaskForDevices(task.ID, "ops", map[string]bool{"edge-02": true})
			require.NoError(t, cancelErr)

			read := func(username, query string) string {
				resp := dispatchTaskCommand(t, server, username, query)
				require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
				raw, jsonErr := plugin.ResponseJSON(resp, nil)
				require.NoError(t, jsonErr)
				return raw
			}
			one := fleetTaskPath + " | limit id " + task.ID
			for _, query := range []string{fleetTaskPath, one} {
				raw := read("edge-reader", query)
				assert.NotContains(t, raw, line)
				assert.NotContains(t, raw, deviceText)
			}

			var hidden fleetTaskDetailDoc
			require.NoError(t, json.Unmarshal([]byte(read("edge-reader", one)), &hidden))
			require.Len(t, hidden.Results, 2)
			assert.NotEmpty(t, hidden.Summary)
			assert.Equal(t, taskRelayAnswerHiddenNote, hidden.Results[0].AnswerNote)
			assert.Equal(t, "Canceled while running", hidden.Results[1].Reason)

			var shown fleetTaskDetailDoc
			require.NoError(t, json.Unmarshal([]byte(read("edge-relay", one)), &shown))
			require.Len(t, shown.Results, 2)
			assert.Equal(t, deviceText, shown.Results[0].Reason)
			if kind == managedhub.TaskKindRelayedCommand {
				assert.Contains(t, shown.Summary, line)
			}
		})
	}
}
