// VALIDATES: spec-fleet-ui-9 AC-35, WP 3c -- show fleet task command registration,
// caller-scoped device filtering, derived task counts/state/queued/actor/partial/node,
// equal unknown-task vs hidden-task refusal, 128-row cursor pagination, list results
// omission, generic pipe composition (| get results | where device == ...), and
// AnswerVisibility gating (Unspecified, DeviceReader, RelayRead, and config-push).
// PREVENTS: leaking hidden device targets/counts/node/answers to restricted operators,
// exposing answers of unspecified or relay-restricted kinds, or breaking surface pipes.

package managed

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
)

func buildTaskScopeTestStore() *authz.Store {
	store := authz.NewStore()
	// edge-reader: may read show fleet task and edge-* device scope, WITHOUT relay read class.
	store.AddProfile(authz.Profile{
		Name: "edge-task-reader",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("edge-reader", []string{"edge-task-reader"})

	// edge-relay-reader: may read edge-* and holds RelayRead class on edge-01 only.
	store.AddProfile(authz.Profile{
		Name: "edge-task-relay",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01 run", Regex: false},
			},
		},
	})
	store.AssignProfiles("edge-relay", []string{"edge-task-relay"})
	return store
}

func startTaskCommandsDispatcher(t *testing.T, clk clock.Clock) (*managedhub.ManagedServer, *pluginserver.Server) {
	t.Helper()
	srv, _ := startAuditCommandsServer(t, clk, "edge-01", "edge-02", "core-01")
	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildTaskScopeTestStore()})
	return srv, server
}

func dispatchTaskCommand(
	t *testing.T,
	server *pluginserver.Server,
	username string,
	line string,
) *plugin.Response {
	t.Helper()
	ctx := &plugindispatch.CommandContext{
		Server:   server,
		Surface:  command.SurfaceCLI.String(),
		Username: username,
	}
	resp, err := dispatchWithContext(t, server, ctx, line)
	require.NoError(t, err, line)
	return resp
}

// VALIDATES: spec-fleet-ui-9 AC-35, WP 3c -- show fleet task command registration,
// ShapeTab, column sets, limit keys, default selector, and Tab completion.
func TestFleetTaskCommandRegistrationAndCompletion(t *testing.T) {
	shape, ok := command.ShapeForCommand(fleetTaskPath)
	require.True(t, ok)
	assert.Equal(t, command.ShapeTab, shape)

	cols := command.ColumnsForCommand(fleetTaskPath)
	require.Len(t, cols, 4)

	filters := command.PipeFiltersForCommand(fleetTaskPath)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, []string{
		pipeOpActor, pipeOpCursor, pipeOpDevice, pipeOpTaskID, pipeOpKind, pipeOpTaskState,
	}, filters[0].Keys)

	sel, selOK := command.DefaultSelectorForCommand(fleetTaskPath)
	require.True(t, selOK)
	require.NotNil(t, sel)

	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	completer := command.NewTreeCompleter(configyang.BuildCommandTree(schema))
	completeTexts := func(line string) []string {
		var got []string
		for _, s := range completer.Complete(line) {
			got = append(got, s.Text)
		}
		return got
	}
	assert.Equal(t, []string{"limit"}, completeTexts(fleetTaskPath+" | lim"))
	assert.Equal(t, []string{"actor", "cursor", "device", "id", "kind", "state"}, completeTexts(fleetTaskPath+" | limit "))
	assert.Contains(t, completeTexts(fleetTaskPath+" | limit state "), string(managedhub.TaskStateWaiting))
	assert.Contains(t, completeTexts(fleetTaskPath+" | limit kind "), managedhub.TaskKindConfigPush)
}

// VALIDATES: spec-fleet-ui-9 -- show fleet task refuses cleanly when no hub is serving,
// never answering an empty task list.
func TestShowFleetTaskNotServingRefusal(t *testing.T) {
	server := registryDispatcher(t)

	resp := dispatchTaskCommand(t, server, "", fleetTaskPath)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unable to read fleet tasks")
}

// VALIDATES: spec-fleet-ui-9 AC-35, WP 3c -- targets, counts, derived state, queued,
// writer actor, partial flag, hidden node, identical unknown-task refusal, cursor
// pagination, list results omission, generic pipe composition, and AnswerVisibility
// across DeviceReader (and real config-push), RelayRead, and Unspecified kinds.
func TestTaskAnswersCoverReadableDevicesOnly(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, server := startTaskCommandsDispatcher(t, clk)
	store := srv.Tasks()
	require.NotNil(t, store)

	// 1. Register test kinds for Unspecified and DeviceReader visibility checks.
	store.RegisterKind(managedhub.FleetTaskKindSpec{
		Kind:             "test-unspecified",
		Label:            "Test unspecified",
		AnswerVisibility: managedhub.TaskAnswerVisibilityUnspecified,
	})
	store.RegisterKind(managedhub.FleetTaskKindSpec{
		Kind:             "test-devreader",
		Label:            "Test device reader",
		AnswerVisibility: managedhub.TaskAnswerVisibilityDeviceReader,
	})

	// 2. Create a mixed-device task (edge-01 Succeeded, core-01 Failed) under a node name.
	// Restricted edge-reader MUST see Succeeded (1/1), partial=true, empty node!
	tMixed, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:  "test-devreader",
		Actor: "alice",
		Node:  "edge-and-core-group",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "core-01", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(tMixed.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "edge-01 ok answer",
	}))
	require.NoError(t, store.UpdateTarget(tMixed.ID, "core-01", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetFailed,
		HasAnswer: true,
		Answer:    "core-01 secret failure",
		Reason:    "core failed",
	}))
	require.NoError(t, store.Flush(t.Context()))

	// 3. Core-only task must be invisible to edge-reader and give exact same refusal as unknown task.
	tCoreOnly, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:  "test-devreader",
		Actor: "alice",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "core-01", State: managedhub.TaskTargetSucceeded},
		},
	})
	require.NoError(t, err)

	respUnknown := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" | limit id task-99999")
	respHidden := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" | limit id "+tCoreOnly.ID)
	require.Equal(t, plugin.StatusError, respUnknown.Status)
	require.Equal(t, plugin.StatusError, respHidden.Status)
	assert.Contains(t, respUnknown.Error, "unknown fleet task task-99999")
	assert.Contains(t, respHidden.Error, "unknown fleet task "+tCoreOnly.ID)

	// 4. Test unspecified kind hides answers even from unrestricted / device readers.
	tUnspec, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:  "test-unspecified",
		Actor: "alice",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(tUnspec.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "should not be visible",
	}))
	require.NoError(t, store.Flush(t.Context()))

	// 5. Real config-push across edge-01 (alice) + core-01 (bob) in one task:
	// First hold 3 open active push tasks on core-* so the 4th open push task
	// holds both edge-01 and core-01 (newestOpen). edge-reader sees actor="alice"
	// (only readable writer), partial=true, and answer visible without RelayRead class.
	for _, holder := range []string{"core-h1", "core-h2", "core-h3"} {
		require.NoError(t, store.ApplyPushWrite(managedhub.PushWriteEvent{
			Device: holder, Version: "v1", VersionKnown: true, Writer: "bob", Connected: true, WriteAt: clk.Now(),
		}, managedhub.PushDeviceFact{ConnectedAtWrite: true}, nil))
	}
	require.NoError(t, store.ApplyPushWrite(managedhub.PushWriteEvent{
		Device: "edge-01", Version: "v1", VersionKnown: true, Writer: "alice", Connected: true, WriteAt: clk.Now(),
	}, managedhub.PushDeviceFact{ConnectedAtWrite: true}, nil))
	require.NoError(t, store.ApplyPushWrite(managedhub.PushWriteEvent{
		Device: "core-01", Version: "v1", VersionKnown: true, Writer: "bob", Connected: true, WriteAt: clk.Now(),
	}, managedhub.PushDeviceFact{ConnectedAtWrite: true}, nil))
	require.NoError(t, store.ApplyPushAnswer(managedhub.PushAnswerEvent{
		Device: "edge-01", Version: "v1", OK: true, At: clk.Now(),
	}, nil))
	require.NoError(t, store.Flush(t.Context()))

	// 6. Relayed command task across edge-01 + edge-02 (edge-relay has RelayRead on edge-01 only).
	tRelay, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:      managedhub.TaskKindRelayedCommand,
		Actor:     "ops",
		LabelLine: "show version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "edge-02", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(tRelay.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "Ze 1.0 on edge-01",
	}))
	require.NoError(t, store.UpdateTarget(tRelay.ID, "edge-02", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "Ze 1.0 on edge-02",
	}))
	require.NoError(t, store.Flush(t.Context()))

	// Verify list mode omits `results` key, drops core-only task, shows partial+derived state for tMixed.
	listResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath)
	require.Equal(t, plugin.StatusDone, listResp.Status)
	listRaw, err := json.Marshal(listResp.Data)
	require.NoError(t, err)
	assert.NotContains(t, string(listRaw), `"results"`, "list mode must omit results field")
	assert.NotContains(t, string(listRaw), tCoreOnly.ID)
	assert.NotContains(t, string(listRaw), "edge-and-core-group", "partial task must hide group node")

	var listDoc fleetTaskListDoc
	require.NoError(t, json.Unmarshal(listRaw, &listDoc))
	byID := make(map[string]fleetTaskRow, len(listDoc.Tasks))
	for _, row := range listDoc.Tasks {
		byID[row.ID] = row
	}
	mixedRow := byID[tMixed.ID]
	assert.Equal(t, string(managedhub.TaskStateSucceeded), mixedRow.State)
	assert.True(t, mixedRow.Partial)
	assert.Equal(t, "", mixedRow.Node)
	assert.Equal(t, 1, mixedRow.Counts.Total)
	assert.Equal(t, 1, mixedRow.Counts.Succeeded)
	assert.Equal(t, 0, mixedRow.Counts.Failed)

	// Verify detail on tMixed for unrestricted (nil auth -> AllowAll) shows node + both targets.
	fullServer := registryDispatcher(t)
	fullResp := dispatchTaskCommand(t, fullServer, "", fleetTaskPath+" "+tMixed.ID)
	require.Equal(t, plugin.StatusDone, fullResp.Status)
	fullRaw, err := json.Marshal(fullResp.Data)
	require.NoError(t, err)
	var fullDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(fullRaw, &fullDetail))
	assert.False(t, fullDetail.Partial)
	assert.Equal(t, "edge-and-core-group", fullDetail.Node)
	assert.Equal(t, string(managedhub.TaskStatePartlyFailed), fullDetail.State)
	require.Len(t, fullDetail.Results, 2)

	// Verify config-push answers are readable to edge-reader (no RelayRead class) and writer attribution is readable-only ("alice").
	pushListResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" | limit kind "+managedhub.TaskKindConfigPush)
	require.Equal(t, plugin.StatusDone, pushListResp.Status)
	pushRaw, err := json.Marshal(pushListResp.Data)
	require.NoError(t, err)
	var pushList fleetTaskListDoc
	require.NoError(t, json.Unmarshal(pushRaw, &pushList))
	require.Len(t, pushList.Tasks, 1)
	assert.Equal(t, "alice", pushList.Tasks[0].Actor)
	assert.True(t, pushList.Tasks[0].Partial)

	pushDetailResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" "+pushList.Tasks[0].ID)
	require.Equal(t, plugin.StatusDone, pushDetailResp.Status)
	pushDetailRaw, err := json.Marshal(pushDetailResp.Data)
	require.NoError(t, err)
	var pushDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(pushDetailRaw, &pushDetail))
	require.Len(t, pushDetail.Results, 1)
	assert.Equal(t, "edge-01", pushDetail.Results[0].Device)
	assert.Equal(t, "alice", pushDetail.Results[0].Writer)
	assert.Equal(t, "", pushDetail.Results[0].AnswerNote)

	// Verify real divergence-resolution answers are readable without RelayRead class.
	tDiv, err := store.StartDivergenceDecisionTask(managedhub.DivergenceDecisionSpec{
		Device:        "edge-01",
		Actor:         "alice",
		Action:        managedhub.DivergenceActionAdopt,
		DeviceVersion: "1111111111111111",
		HubVersion:    "1111111111111111",
		WantedVersion: "1111111111111111",
		Connected:     true,
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(tDiv.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State:     managedhub.TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "adopted 1111111111111111",
	}))
	require.NoError(t, store.Flush(t.Context()))
	divDetailResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" "+tDiv.ID)
	require.Equal(t, plugin.StatusDone, divDetailResp.Status)
	divRaw, err := json.Marshal(divDetailResp.Data)
	require.NoError(t, err)
	var divDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(divRaw, &divDetail))
	require.Len(t, divDetail.Results, 1)
	assert.Equal(t, "adopted 1111111111111111", divDetail.Results[0].Answer)
	assert.Equal(t, "", divDetail.Results[0].AnswerNote)

	// Verify Unspecified kind hides answers from everyone.
	unspecResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" "+tUnspec.ID)
	require.Equal(t, plugin.StatusDone, unspecResp.Status)
	unspecRaw, err := json.Marshal(unspecResp.Data)
	require.NoError(t, err)
	assert.NotContains(t, string(unspecRaw), "should not be visible")
	assert.Contains(t, string(unspecRaw), taskUnspecifiedAnswerNote)

	// Verify RelayRead kind: edge-relay sees edge-01 answer & command line, but edge-02 has hidden note.
	relayResp := dispatchTaskCommand(t, server, "edge-relay", fleetTaskPath+" "+tRelay.ID)
	require.Equal(t, plugin.StatusDone, relayResp.Status)
	relayRaw, err := json.Marshal(relayResp.Data)
	require.NoError(t, err)
	var relayDoc fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(relayRaw, &relayDoc))
	assert.Equal(t, "show version", relayDoc.Command)
	require.Len(t, relayDoc.Results, 2)
	assert.Equal(t, "Ze 1.0 on edge-01", relayDoc.Results[0].Answer)
	assert.Equal(t, "", relayDoc.Results[1].Answer)
	assert.Equal(t, taskRelayAnswerHiddenNote, relayDoc.Results[1].AnswerNote)

	// Verify edge-reader (no RelayRead on any device) sees neither relay answers nor command line.
	relayNoClassResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" "+tRelay.ID)
	require.Equal(t, plugin.StatusDone, relayNoClassResp.Status)
	relayNoClassRaw, err := json.Marshal(relayNoClassResp.Data)
	require.NoError(t, err)
	assert.NotContains(t, string(relayNoClassRaw), "show version")
	assert.NotContains(t, string(relayNoClassRaw), "Ze 1.0 on edge-01")
	assert.Contains(t, string(relayNoClassRaw), taskRelayCommandHiddenNote)
	assert.Contains(t, string(relayNoClassRaw), taskRelayAnswerHiddenNote)

	// Verify generic pipe | get results | where device == edge-01 on detail mode!
	filtered := decodePipeData[[]fleetTaskTargetRow](t, fullServer, &plugindispatch.CommandContext{
		Server: fullServer, Surface: command.SurfaceCLI.String(),
	}, fleetTaskPath+" "+tRelay.ID+" | get results | where device == edge-01")
	require.Len(t, filtered, 1)
	assert.Equal(t, "edge-01", filtered[0].Device)

	// Verify cursor without id is refused, and >128 results paginate across 2 pages!
	badCursorResp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" | limit cursor abc")
	require.Equal(t, plugin.StatusError, badCursorResp.Status)
	assert.Contains(t, badCursorResp.Error, "limit cursor requires limit id")

	manyTargets := make([]managedhub.FleetTaskTargetInput, 0, fleetTaskPageMax+10)
	for i := range fleetTaskPageMax + 10 {
		manyTargets = append(manyTargets, managedhub.FleetTaskTargetInput{
			Device: "edge-many-" + strconv.Itoa(i),
			State:  managedhub.TaskTargetSucceeded,
		})
	}
	tMany, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    "test-devreader",
		Actor:   "alice",
		Targets: manyTargets,
	})
	require.NoError(t, err)

	p1Resp := dispatchTaskCommand(t, server, "edge-reader", fleetTaskPath+" "+tMany.ID)
	require.Equal(t, plugin.StatusDone, p1Resp.Status)
	p1Raw, err := json.Marshal(p1Resp.Data)
	require.NoError(t, err)
	var p1Doc fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(p1Raw, &p1Doc))
	assert.True(t, p1Doc.HasMore)
	assert.NotEmpty(t, p1Doc.Cursor)
	assert.Equal(t, fleetTaskPageMax+10, p1Doc.ResultsTotal)
	assert.Len(t, p1Doc.Results, fleetTaskPageMax)

	p2Resp := dispatchTaskCommand(t, server, "edge-reader",
		fleetTaskPath+" | limit id "+tMany.ID+" | limit cursor "+p1Doc.Cursor)
	require.Equal(t, plugin.StatusDone, p2Resp.Status)
	p2Raw, err := json.Marshal(p2Resp.Data)
	require.NoError(t, err)
	var p2Doc fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal(p2Raw, &p2Doc))
	assert.False(t, p2Doc.HasMore)
	assert.Empty(t, p2Doc.Cursor)
	assert.Len(t, p2Doc.Results, 10)
}

// VALIDATES: spec-fleet-ui-9 AC-2, AC-25, WP 4b -- retry rights and preconditions
// per kind (config-push edit right without rewriting file, revert-only vs adopt-only
// caller, rights revoked after first task, changed held copy refused naming show fleet
// divergence, gone held copy with unchanged hub re-notifies, partial retry naming
// left-out devices, cancel scoped to readable targets).
func TestRetryRights(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	mem := storage.CreateMemory()
	held := divergenceHeldRecord(t, divergenceClientConfig("10.0.0.2", divergenceHeldSecret))
	served := divergenceClientConfig("10.0.0.1", divergenceServedSecret)
	heldVer := fleet.VersionHash([]byte(divergenceClientConfig("10.0.0.2", divergenceHeldSecret)))
	servedVer := fleet.VersionHash([]byte(served))

	for _, dev := range []string{"edge-01", "edge-02", "core-01"} {
		require.NoError(t, mem.WriteFile(managedhub.ClientConfigKey(dev), []byte(served), 0o600))
		require.NoError(t, mem.WriteKey(divergenceHeldKey(dev), []byte(held)))
	}

	srv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: testRoot(t),
		Clock:     clk,
		Store:     mem,
		Listeners: []managedhub.ManagedListener{{
			Addr: "127.0.0.1:0",
			Clients: map[string]string{
				"edge-01": testHubToken,
				"edge-02": testHubToken,
				"core-01": testHubToken,
			},
		}},
		ReadConfig: func(name string) ([]byte, error) {
			return mem.ReadFile(managedhub.ClientConfigKey(name))
		},
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)

	var notified []string
	InstallDivergenceTarget(&DivergenceTarget{
		Store:               mem,
		ServesClient:        srv.Serves,
		NotifyConfigChanged: func(name string) { notified = append(notified, name); srv.NotifyConfigChanged(name) },
		RecordAudit:         srv.RecordAudit,
		RunAdopt:            srv.RunDivergenceAdopt,
		RecordRevertTask:    srv.RecordDivergenceRevertTask,
	})
	t.Cleanup(func() { InstallDivergenceTarget(nil) })

	authStore := authz.NewStore()
	authStore.AddProfile(authz.Profile{
		Name: "revert-and-push-edge01",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^request fleet task id .* (cancel|retry)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "config set client-edge-01.conf", Regex: false},
				{Number: 30, Action: authz.Allow, Match: "^request fleet divergence name edge-01 revert", Regex: true},
			},
		},
	})
	authStore.AssignProfiles("revert-op", []string{"revert-and-push-edge01"})

	authStore.AddProfile(authz.Profile{
		Name: "no-config-edit",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^request fleet task id .* retry$", Regex: true},
			},
		},
	})
	authStore.AssignProfiles("read-retry", []string{"no-config-edit"})

	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: authStore})

	store := srv.Tasks()

	// 1. config-push retry: edge-01 + edge-02 failed, core-01 failed (hidden from revert-op).
	// revert-op holds config set right on edge-01 only -> partial retry for edge-01, leaves out edge-02,
	// omits core-01 from left-out, writes no config, sets Waiting because disconnected.
	pushTask, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "alice",
		RetryOf: "task-0",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: servedVer},
			{Device: "edge-02", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: servedVer},
			{Device: "core-01", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: servedVer},
		},
	})
	require.NoError(t, err)
	resp := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+pushTask.ID+" retry")
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	rawRetry, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var retryDoc fleetTaskRetryDoc
	require.NoError(t, json.Unmarshal(rawRetry, &retryDoc))
	assert.Equal(t, []string{"edge-01"}, retryDoc.Devices)
	assert.Equal(t, string(managedhub.TaskStateWaiting), retryDoc.State)
	require.Len(t, retryDoc.LeftOut, 1)
	assert.Equal(t, "edge-02", retryDoc.LeftOut[0].Device)
	assert.NotContains(t, string(rawRetry), "core-01")

	// Rights removed/lacking: read-retry cannot retry config-push on edge-01.
	deniedPush := dispatchTaskCommand(t, server, "read-retry", "request fleet task id "+pushTask.ID+" retry")
	require.Equal(t, plugin.StatusError, deniedPush.Status)
	assert.Contains(t, deniedPush.Error, "lacks permission")

	// 2. Divergence revert retry succeeds when revert-op may revert & held/hub hashes still match,
	//    but fails for an adopt task (revert-op may revert, not adopt).
	revTask, err := store.StartDivergenceDecisionTask(managedhub.DivergenceDecisionSpec{
		Device:        "edge-01",
		Actor:         "alice",
		Action:        managedhub.DivergenceActionRevert,
		DeviceVersion: heldVer,
		HubVersion:    servedVer,
		WantedVersion: servedVer,
		Connected:     true,
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(revTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetFailed, Reason: "timeout",
	}))
	require.NoError(t, store.Flush(t.Context()))

	notified = nil
	revRetryResp := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+revTask.ID+" retry")
	require.Equal(t, plugin.StatusDone, revRetryResp.Status, revRetryResp.Error)
	assert.Equal(t, []string{"edge-01"}, notified)

	// Adopt task cannot be retried by revert-op (may revert, not adopt).
	adoptTask, err := store.StartDivergenceDecisionTask(managedhub.DivergenceDecisionSpec{
		Device:        "edge-01",
		Actor:         "alice",
		Action:        managedhub.DivergenceActionAdopt,
		DeviceVersion: heldVer,
		HubVersion:    heldVer,
		WantedVersion: heldVer,
		Connected:     true,
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(adoptTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetFailed, Reason: "timeout",
	}))
	require.NoError(t, store.Flush(t.Context()))
	adoptDenied := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+adoptTask.ID+" retry")
	require.Equal(t, plugin.StatusError, adoptDenied.Status)

	// 3. Divergence changed since first task: held copy changed -> refused naming show fleet divergence!
	revChangedTask, err := store.StartDivergenceDecisionTask(managedhub.DivergenceDecisionSpec{
		Device:        "edge-01",
		Actor:         "alice",
		Action:        managedhub.DivergenceActionRevert,
		DeviceVersion: heldVer,
		HubVersion:    servedVer,
		WantedVersion: servedVer,
		Connected:     true,
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(revChangedTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetFailed, Reason: "timeout",
	}))
	require.NoError(t, store.Flush(t.Context()))

	newHeld := divergenceHeldRecord(t, divergenceClientConfig("10.0.0.99", divergenceHeldSecret))
	require.NoError(t, mem.WriteKey(divergenceHeldKey("edge-01"), []byte(newHeld)))
	changedResp := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+revChangedTask.ID+" retry")
	require.Equal(t, plugin.StatusError, changedResp.Status)
	assert.Contains(t, changedResp.Error, divergenceShowCommand("edge-01"))

	// 4. Held copy gone while hub still serves servedVer -> re-notifies device!
	require.NoError(t, mem.RemoveKey(divergenceHeldKey("edge-01")))
	notified = nil
	goneNotifyResp := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+revChangedTask.ID+" retry")
	require.Equal(t, plugin.StatusDone, goneNotifyResp.Status, goneNotifyResp.Error)
	assert.Equal(t, []string{"edge-01"}, notified)

	// 5. Cancel scoped to readable targets only: leaves hidden core-01 Running.
	tCancel, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:  managedhub.TaskKindRelayedCommand,
		Actor: "alice",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "core-01", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	cancelResp := dispatchTaskCommand(t, server, "revert-op", "request fleet task id "+tCancel.ID+" cancel")
	require.Equal(t, plugin.StatusDone, cancelResp.Status, cancelResp.Error)
	gotCancel, err := store.GetTask(tCancel.ID)
	require.NoError(t, err)
	assert.Equal(t, managedhub.TaskTargetCanceled, gotCancel.Targets[0].State)
	assert.Equal(t, managedhub.TaskTargetRunning, gotCancel.Targets[1].State)

	// Confirm per-device task.cancel and task.retry audit entries recorded!
	require.NoError(t, srv.Audit().Flush(t.Context()))
	var cancelAuditFound, retryAuditFound bool
	fullServer := registryDispatcher(t)
	fullScope := managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{Server: fullServer})
	auditEntries, err := managedhub.ManagedAuditQuery(fullScope, managedhub.FleetAuditQuery{Device: "edge-01"})
	require.NoError(t, err)
	for i := range auditEntries {
		e := &auditEntries[i]
		if e.Type == managedhub.FleetAuditTaskCancel && e.Metadata["task"] == tCancel.ID {
			cancelAuditFound = true
		}
		if e.Type == managedhub.FleetAuditTaskRetry && e.Metadata["retry-of"] == pushTask.ID {
			retryAuditFound = true
		}
	}
	assert.True(t, cancelAuditFound, "cancel must record per-device task.cancel audit entry")
	assert.True(t, retryAuditFound, "retry must record per-device task.retry audit entry")
	_ = strings.Contains
}

// VALIDATES: spec-fleet-ui-9 (Controls an account may not use) -- show fleet task
// sets can-retry from unknown targets, tool existence, and local profile rights on
// at least one retryable visible device without contacting remote authorizers.
func TestTaskShowCanRetryChecksUnknownAndPerDeviceLocalRights(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, _ := startAuditCommandsServer(t, clk, "edge-01", "edge-02")
	store := srv.Tasks()

	authStore := authz.NewStore()
	authStore.AddProfile(authz.Profile{
		Name: "push-edge01",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "config set client-edge-01.conf", Regex: false},
			},
		},
	})
	authStore.AddProfile(authz.Profile{
		Name: "reader-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	authStore.AddProfile(authz.Profile{
		Name: "diag-edge01",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01 run", Regex: false},
				{Number: 20, Action: authz.Allow, Match: "^request fleet command device edge-01 run show version$", Regex: true},
			},
		},
	})
	authStore.AssignProfiles("push-01", []string{"push-edge01"})
	authStore.AssignProfiles("reader", []string{"reader-only"})
	authStore.AssignProfiles("diag-01", []string{"diag-edge01"})

	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: authStore})

	unknownPush, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "alice",
		RetryOf: "task-0",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", Writer: "alice", State: managedhub.TaskTargetUnknown, WantedVersion: "abc"},
		},
	})
	require.NoError(t, err)

	readTaskDetail := func(user, id string) fleetTaskDetailDoc {
		t.Helper()
		resp := dispatchTaskCommand(t, server, user, "show fleet task | limit id "+id)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		raw, mErr := json.Marshal(resp.Data)
		require.NoError(t, mErr)
		var doc fleetTaskDetailDoc
		require.NoError(t, json.Unmarshal(raw, &doc))
		return doc
	}

	assert.True(t, readTaskDetail("push-01", unknownPush.ID).CanRetry, "unknown target must be retryable when caller holds kind right")
	assert.False(t, readTaskDetail("reader", unknownPush.ID).CanRetry, "caller lacking config set right must see can-retry=false")

	diagMissingTool, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:   managedhub.TaskKindDiagnosticRun,
		Actor:  "alice",
		ToolID: "removed-diagnostic-tool",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetFailed, Reason: "timeout"},
		},
	})
	require.NoError(t, err)
	assert.False(t, readTaskDetail("diag-01", diagMissingTool.ID).CanRetry, "deleted tool must yield can-retry=false")

	diagOnEdge02, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:   managedhub.TaskKindDiagnosticRun,
		Actor:  "alice",
		ToolID: "system-version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-02", State: managedhub.TaskTargetFailed, Reason: "timeout"},
		},
	})
	require.NoError(t, err)
	assert.False(t, readTaskDetail("diag-01", diagOnEdge02.ID).CanRetry, "caller lacking relay class on edge-02 must see can-retry=false")

	diagOnEdge01, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:   managedhub.TaskKindDiagnosticRun,
		Actor:  "alice",
		ToolID: "system-version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetFailed, Reason: "timeout"},
		},
	})
	require.NoError(t, err)
	assert.True(t, readTaskDetail("diag-01", diagOnEdge01.ID).CanRetry, "caller with relay read and run right on edge-01 must see can-retry=true")
}

// VALIDATES: handleFleetTaskRetry never returns a blocking retry task ID
// covering an unauthorized device (CoveredBy filtered to caller's readable
// device scope in both partial retry answers and retry refusals).
// PREVENTS: leaking task IDs covering hidden devices across RBAC boundaries.
func TestRetryHidesUnauthorizedCoveredBy(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	srv, _ := startAuditCommandsServer(t, clk, "edge-01", "core-01")
	store := srv.Tasks()

	authStore := authz.NewStore()
	authStore.AddProfile(authz.Profile{
		Name: "edge-retry",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet task($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^request fleet task id .* retry$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "config set client-edge-01.conf", Regex: false},
			},
		},
	})
	authStore.AssignProfiles("edge-op", []string{"edge-retry"})

	server := registryDispatcher(t)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: authStore})

	// Case 1: partial retry (edge-01 retryable, core-01 already covered by active coreBlocker).
	tMixed, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "alice",
		RetryOf: "task-0",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: "v1"},
			{Device: "core-01", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: "v1"},
		},
	})
	require.NoError(t, err)
	coreBlocker, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "bob",
		RetryOf: tMixed.ID,
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "core-01", Writer: "bob", State: managedhub.TaskTargetRunning, WantedVersion: "v1"},
		},
	})
	require.NoError(t, err)

	resp := dispatchTaskCommand(t, server, "edge-op", "request fleet task id "+tMixed.ID+" retry")
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	rawRetry, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var retryDoc fleetTaskRetryDoc
	require.NoError(t, json.Unmarshal(rawRetry, &retryDoc))
	assert.Equal(t, []string{"edge-01"}, retryDoc.Devices)
	assert.Empty(t, retryDoc.CoveredBy, "CoveredBy must not leak blocking retry ID %s for unauthorized core-01", coreBlocker.ID)

	// Case 2: edge-01 already succeeded, core-01 failed and blocked by coreBlocker2 -> refusal must not name coreBlocker2.ID.
	tMixed2, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "alice",
		RetryOf: "task-0",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", Writer: "alice", State: managedhub.TaskTargetSucceeded, WantedVersion: "v2"},
			{Device: "core-01", Writer: "alice", State: managedhub.TaskTargetFailed, WantedVersion: "v2"},
		},
	})
	require.NoError(t, err)
	coreBlocker2, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindConfigPush,
		Actor:   "bob",
		RetryOf: tMixed2.ID,
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "core-01", Writer: "bob", State: managedhub.TaskTargetRunning, WantedVersion: "v2"},
		},
	})
	require.NoError(t, err)

	refused := dispatchTaskCommand(t, server, "edge-op", "request fleet task id "+tMixed2.ID+" retry")
	require.Equal(t, plugin.StatusError, refused.Status)
	assert.NotContains(t, refused.Error, coreBlocker2.ID, "retry refusal must not expose hidden device blocker task ID")
}
