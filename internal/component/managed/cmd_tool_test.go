// VALIDATES: spec-fleet-ui-9 WP 15a (AC-33, AC-34, AC-35, AC-36, AC-37) --
// DeviceWideTools discovery & conflict exclusion, request fleet tool id <tool> run
// ordered checks (1..6), Check 5 non-accounted IsAuthorized and ctx cancellation,
// partial Check 4 failure row + audit refusal, retry re-checking & missing tool refusal,
// cancel ending active relay batch context, TaskKindDiagnosticRun / TaskKindRelayedCommand
// AnswerVisibilityRelayRead gating, and LabelLine retention/masking/truncation.

package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
)

func TestDeviceWideTools(t *testing.T) {
	tools, conflicts, err := DeviceWideTools()
	require.NoError(t, err)
	assert.Empty(t, conflicts, "built schema must not declare conflicting device-wide tool IDs")

	byID := make(map[string]DeviceWideTool, len(tools))
	for _, tool := range tools {
		assert.NotContains(t, tool.Command, "${", "tool %q must not take placeholders", tool.ID)
		byID[tool.ID] = tool
	}

	assert.Equal(t, "show version", byID["system-version"].Command)
	assert.Equal(t, "show health", byID["system-health"].Command)
	for _, excluded := range []string{"peer-flush", "peer-teardown"} {
		_, present := byID[excluded]
		assert.False(t, present, "non-read tool %q must not be listed", excluded)
	}

	// Synthetic schema check: placeholder exclusion, class filtering, and conflicting ID rejection.
	synth := config.NewSchema()
	synth.Define("system", &config.ContainerNode{
		Related: []*config.RelatedTool{
			{ID: "system-version", Label: "Version", Command: "show version", Class: config.RelatedClassInspect},
			{ID: "system-health", Label: "Health", Command: "show health", Class: config.RelatedClassDiagnose},
			{ID: "peer-inspect", Label: "Peer", Command: "show bgp peer ${name}", Class: config.RelatedClassInspect},
			{ID: "danger-op", Label: "Reset", Command: "request reset", Class: config.RelatedClassDanger},
			{ID: "dup-conflict", Label: "First", Command: "show version", Class: config.RelatedClassInspect},
			{ID: "dup-same", Label: "Same", Command: "show health", Class: config.RelatedClassInspect},
		},
	})
	synth.Define("extra", &config.ContainerNode{
		Related: []*config.RelatedTool{
			{ID: "dup-conflict", Label: "Second", Command: "show clock", Class: config.RelatedClassDiagnose},
			{ID: "dup-same", Label: "Same", Command: "show health", Class: config.RelatedClassDiagnose},
		},
	})
	synthTools, synthConflicts := collectDeviceWideToolsWithConflicts(synth)
	assert.Equal(t, []string{"dup-conflict"}, synthConflicts)
	synthIDs := make([]string, len(synthTools))
	for i, tool := range synthTools {
		synthIDs[i] = tool.ID
	}
	assert.Equal(t, []string{"dup-same", "system-health", "system-version"}, synthIDs)
}

func TestRelayTaskKinds(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC))
	store, err := managedhub.NewManagedTaskStore(managedhub.ManagedTaskStoreConfig{Now: clk.Now})
	require.NoError(t, err)

	for _, kind := range []string{managedhub.TaskKindDiagnosticRun, managedhub.TaskKindRelayedCommand} {
		spec, ok := store.LookupKind(kind)
		require.True(t, ok, "kind %q must be registered", kind)
		assert.False(t, spec.IsPush, kind)
		assert.True(t, spec.CanCancel, kind)
		assert.True(t, spec.CanRetry, kind)
		if kind == managedhub.TaskKindDiagnosticRun {
			assert.Equal(t, managedhub.FleetTaskToolDevicesMax, spec.MaxDevices, kind)
		} else {
			assert.Zero(t, spec.MaxDevices, kind)
		}
		assert.Equal(t, managedhub.TaskAnswerVisibilityRelayRead, spec.AnswerVisibility, kind)
	}
}

func TestRelayAnswersNeedTheReadClass(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC))
	_, server := startTaskCommandsDispatcher(t, clk)
	store, _, err := managedhub.ManagedTasks()
	require.NoError(t, err)

	diagTask, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindDiagnosticRun,
		Actor:   "ops",
		ToolID:  "system-version",
		Summary: "Run Version",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "edge-02", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(diagTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetSucceeded, HasAnswer: true, Answer: `{"version":"1.2.3"}`,
	}))
	require.NoError(t, store.UpdateTarget(diagTask.ID, "edge-02", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetSucceeded, HasAnswer: true, Answer: `{"version":"1.2.4"}`,
	}))

	labelTask, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:      managedhub.TaskKindRelayedCommand,
		Actor:     "ops",
		LabelLine: "show bgp summary",
		Summary:   "Run show bgp summary on rack=r1",
		Targets: []managedhub.FleetTaskTargetInput{
			{Device: "edge-01", State: managedhub.TaskTargetRunning},
			{Device: "edge-02", State: managedhub.TaskTargetRunning},
		},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(labelTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetSucceeded, HasAnswer: true, Answer: `{"peers":1}`,
	}))
	require.NoError(t, store.UpdateTarget(labelTask.ID, "edge-02", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetSucceeded, HasAnswer: true, Answer: `{"peers":2}`,
	}))

	require.NoError(t, store.ApplyPushWrite(managedhub.PushWriteEvent{
		Device: "edge-02", Version: "cfg-v2", VersionKnown: true, Writer: "ops", Connected: true, WriteAt: clk.Now(),
	}, managedhub.PushDeviceFact{ConnectedAtWrite: true}, nil))
	var pushTaskID string
	for _, tk := range store.ListTasks().Tasks {
		if tk.Kind == managedhub.TaskKindConfigPush {
			pushTaskID = tk.ID
			break
		}
	}
	require.NotEmpty(t, pushTaskID)
	require.NoError(t, store.UpdateTarget(pushTaskID, "edge-02", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetSucceeded, AckVersion: "cfg-v2", HasAnswer: true, Answer: "applied cfg-v2",
	}))
	require.NoError(t, store.Flush(t.Context()))

	// edge-reader has device visibility on edge-* WITHOUT relay read class.
	for _, taskID := range []string{diagTask.ID, labelTask.ID} {
		resp := dispatchTaskCommand(t, server, "edge-reader", "show fleet task | limit id "+taskID)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		raw, rErr := plugin.ResponseJSON(resp, nil)
		require.NoError(t, rErr)
		var detail fleetTaskDetailDoc
		require.NoError(t, json.Unmarshal([]byte(raw), &detail))
		if taskID == labelTask.ID {
			assert.Empty(t, detail.Command)
			assert.Equal(t, taskRelayCommandHiddenNote, detail.CommandNote)
		}
		require.Len(t, detail.Results, 2)
		for _, r := range detail.Results {
			assert.Empty(t, r.Answer, "answer must be hidden without relay read on %s", r.Device)
			assert.Equal(t, taskRelayAnswerHiddenNote, r.AnswerNote)
		}
	}

	// Config-push answers stay visible to edge-reader.
	pushResp := dispatchTaskCommand(t, server, "edge-reader", "show fleet task | limit id "+pushTaskID)
	require.Equal(t, plugin.StatusDone, pushResp.Status, pushResp.Error)
	pushRaw, err := plugin.ResponseJSON(pushResp, nil)
	require.NoError(t, err)
	var pushDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal([]byte(pushRaw), &pushDetail))
	require.Len(t, pushDetail.Results, 1)
	assert.Equal(t, "applied cfg-v2", pushDetail.Results[0].Answer)

	// edge-relay holds relay read on edge-01 ONLY, not edge-02.
	diagRelayResp := dispatchTaskCommand(t, server, "edge-relay", "show fleet task | limit id "+diagTask.ID)
	require.Equal(t, plugin.StatusDone, diagRelayResp.Status, diagRelayResp.Error)
	diagRaw, err := plugin.ResponseJSON(diagRelayResp, nil)
	require.NoError(t, err)
	var diagDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal([]byte(diagRaw), &diagDetail))
	require.Len(t, diagDetail.Results, 2)
	assert.Equal(t, `{"version":"1.2.3"}`, diagDetail.Results[0].Answer)
	assert.Empty(t, diagDetail.Results[0].AnswerNote)
	assert.Empty(t, diagDetail.Results[1].Answer)
	assert.Equal(t, taskRelayAnswerHiddenNote, diagDetail.Results[1].AnswerNote)

	// Because edge-relay holds relay read on edge-01, label command line is visible on labelTask.
	labelRelayResp := dispatchTaskCommand(t, server, "edge-relay", "show fleet task | limit id "+labelTask.ID)
	require.Equal(t, plugin.StatusDone, labelRelayResp.Status, labelRelayResp.Error)
	labelRaw, err := plugin.ResponseJSON(labelRelayResp, nil)
	require.NoError(t, err)
	var labelDetail fleetTaskDetailDoc
	require.NoError(t, json.Unmarshal([]byte(labelRaw), &labelDetail))
	assert.Equal(t, "show bgp summary", labelDetail.Command)
}

func TestLabelTaskKeepsItsLine(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	clk := sim.NewFakeClock(time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC))

	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Clock:     clk,
		Listeners: []managedhub.ManagedListener{{
			Addr: "127.0.0.1:0",
			Clients: map[string]string{
				"edge-01": testHubToken,
			},
			ClientLabels: map[string]map[string]string{
				"edge-01": {"rack": "r1"},
			},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	deviceDisp := plugindispatch.NewDispatcher()
	secretCmd := "show relay label test secret supersecret99"
	require.NotEqual(t, secretCmd, config.DisplayCommand(secretCmd), "chosen test line must trigger masking")
	longCmd := "show relay label test " + strings.Repeat("x", managedhub.FleetTaskLabelLineJSONMax+32)

	require.NoError(t, deviceDisp.RegisterWithOptions("show relay label test",
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ok": true}), nil
		}, "test cmd", plugindispatch.RegisterOptions{ReadOnly: true}))

	addr := hubSrv.Addrs()[0].String()
	mc := connectReportCommandClient(t, addr, "edge-01")
	t.Cleanup(func() { _ = mc.Close() })
	grant := grantOf(t, "admin", "admin")
	stopRelay, err := startRelaySession(t.Context(), mc, &ClientConfig{
		Name:       "edge-01",
		RelayPool:  newTestRelayPool(t),
		RelayGrant: func() RelayGrant { return grant },
		Relay: RelayDaemon{
			Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
			Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ran": line}), nil
			},
			LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
		},
	}, addr)
	require.NoError(t, err)
	t.Cleanup(stopRelay)
	callResyncFetch(t, mc, fleet.ConfigFetchRequest{
		Relay: &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "admin"},
	})

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	ctx := &plugindispatch.CommandContext{
		Server:   server,
		Surface:  command.SurfaceCLI.String(),
		Username: "ops",
	}

	// 1. Plain command recorded whole.
	_, err = startRelayedLabelTask(ctx, "rack=r1", "show relay label test")
	require.NoError(t, err)
	// 2. Secret-bearing command masked -> LabelMasked=true.
	_, err = startRelayedLabelTask(ctx, "rack=r1", secretCmd)
	require.NoError(t, err)
	// 3. Over-1024B command truncated -> LabelTruncated=true.
	_, err = startRelayedLabelTask(ctx, "rack=r1", longCmd)
	require.NoError(t, err)

	store, _, err := managedhub.ManagedTasks()
	require.NoError(t, err)
	listed := store.ListTasks()
	require.Len(t, listed.Tasks, 3)

	var plainTask, maskedTask, truncatedTask managedhub.FleetTask
	for i := range listed.Tasks {
		tk := listed.Tasks[i]
		switch {
		case tk.LabelMasked:
			maskedTask = tk
		case tk.LabelTruncated:
			truncatedTask = tk
		default:
			plainTask = tk
		}
	}
	assert.Equal(t, "show relay label test", plainTask.LabelLine)
	assert.Equal(t, config.DisplayCommand(secretCmd), maskedTask.LabelLine)
	assert.NotContains(t, maskedTask.LabelLine, "supersecret99")
	assert.LessOrEqual(t, len(truncatedTask.LabelLine), managedhub.FleetTaskLabelLineJSONMax)

	// Mark a target failed on maskedTask & truncatedTask so retry tests the whole-line precondition.
	for _, tk := range []managedhub.FleetTask{maskedTask, truncatedTask} {
		failedTask, fErr := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
			Kind:           managedhub.TaskKindRelayedCommand,
			Actor:          "ops",
			LabelLine:      tk.LabelLine,
			LabelMasked:    tk.LabelMasked,
			LabelTruncated: tk.LabelTruncated,
			Targets:        []managedhub.FleetTaskTargetInput{{Device: "edge-01", State: managedhub.TaskTargetRunning}},
		})
		require.NoError(t, fErr)
		require.NoError(t, store.UpdateTarget(failedTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
			State: managedhub.TaskTargetFailed, Reason: "offline",
		}))
		retryResp, rErr := dispatchWithContext(t, server, ctx, "request fleet task id "+failedTask.ID+" retry")
		require.NoError(t, rErr)
		require.Equal(t, plugin.StatusError, retryResp.Status)
		assert.Contains(t, retryResp.Error, "The command is not kept whole: type it again")
	}
}

type toolSpyAccountant struct {
	mu     sync.Mutex
	starts []string
}

func (a *toolSpyAccountant) CommandStart(_, _, commandLine string) string {
	a.mu.Lock()
	a.starts = append(a.starts, commandLine)
	a.mu.Unlock()
	return "acct-1"
}

func (a *toolSpyAccountant) CommandStop(_, _, _, _ string) {}

func (a *toolSpyAccountant) CommandStartArgs(_, _ string, argv []string) string {
	a.mu.Lock()
	a.starts = append(a.starts, strings.Join(argv, " "))
	a.mu.Unlock()
	return "acct-1"
}

func (a *toolSpyAccountant) CommandStopArgs(_, _, _ string, _ []string) {}

func (a *toolSpyAccountant) startsSnapshot() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.starts)
}

type toolSpyAuthorizer struct {
	inner     authz.StoreAuthorizer
	denyExact map[string]bool

	mu     sync.Mutex
	checks []string
}

func (s *toolSpyAuthorizer) Authorize(username, remoteAddr, line string, readOnly bool) bool {
	s.mu.Lock()
	s.checks = append(s.checks, line)
	deny := s.denyExact[line]
	s.mu.Unlock()
	if deny {
		return false
	}
	return s.inner.Authorize(username, remoteAddr, line, readOnly)
}

func (s *toolSpyAuthorizer) AuthorizeLocalScope(username, commandLine string, args []string, isReadOnly bool) bool {
	return s.inner.AuthorizeLocalScope(username, commandLine, args, isReadOnly)
}

func (s *toolSpyAuthorizer) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.checks)
}

func (s *toolSpyAuthorizer) resetCalls() {
	s.mu.Lock()
	s.checks = nil
	s.mu.Unlock()
}

func TestFleetToolRun(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	clk := sim.NewFakeClock(time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC))

	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: root,
		Clock:     clk,
		Listeners: []managedhub.ManagedListener{{
			Addr: "127.0.0.1:0",
			Clients: map[string]string{
				"edge-01": testHubToken,
				"edge-02": testHubToken,
				"core-01": testHubToken,
			},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	var slowGate atomic.Pointer[chan struct{}]
	closedGate := make(chan struct{})
	close(closedGate)
	slowGate.Store(&closedGate)

	var deviceCalls atomic.Int32
	deviceDisp := plugindispatch.NewDispatcher()
	require.NoError(t, deviceDisp.RegisterWithOptions("show version",
		func(c *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			deviceCalls.Add(1)
			gate := *slowGate.Load()
			select {
			case <-gate:
			case <-c.RequestContext.Done():
				return nil, c.RequestContext.Err()
			}
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"version": "ze-test"}), nil
		}, "show version", plugindispatch.RegisterOptions{ReadOnly: true}))

	addr := hubSrv.Addrs()[0].String()
	for _, dev := range []string{"edge-01", "edge-02"} {
		devName := dev
		mc := connectReportCommandClient(t, addr, devName)
		t.Cleanup(func() { _ = mc.Close() })
		grant := grantOf(t, "admin", "admin")
		stopRelay, sErr := startRelaySession(t.Context(), mc, &ClientConfig{
			Name:       devName,
			RelayPool:  newTestRelayPool(t),
			RelayGrant: func() RelayGrant { return grant },
			Relay: RelayDaemon{
				Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
				Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
					return deviceDisp.Dispatch(&plugindispatch.CommandContext{
						RequestContext: ctx, Username: caller.Username, RemoteAddr: caller.RemoteAddr,
						Surface: caller.Surface, Authorizer: caller.Authorizer,
					}, line)
				},
				LocalAuthorizer: func() aaa.Authorizer { return relayAdmin },
			},
		}, addr)
		require.NoError(t, sErr)
		t.Cleanup(stopRelay)
		callResyncFetch(t, mc, fleet.ConfigFetchRequest{
			Relay: &fleet.RelayAdvertisement{Version: fleet.RelayVersion, Grant: fleet.RelayGrantGranted, Profile: "admin"},
		})
	}
	// core-01 stays disconnected to verify offline resilience without blocking edge-01.

	authStore := authz.NewStore()
	authStore.AddProfile(authz.Profile{
		Name: "edge-tool-op",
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
				{Number: 10, Action: authz.Allow, Match: "^request fleet tool id .*$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^request fleet task id .*$", Regex: true},
				{Number: 30, Action: authz.Allow, Match: "request fleet command device edge-01 run", Regex: false},
			},
		},
	})
	authStore.AssignProfiles("edge-op", []string{"edge-tool-op"})

	authStore.AddProfile(authz.Profile{
		Name: "all-tool-op",
		Run: authz.Section{
			Default: authz.Allow,
		},
		Edit: authz.Section{
			Default: authz.Allow,
		},
	})
	authStore.AssignProfiles("full-op", []string{"all-tool-op"})

	spyAuth := &toolSpyAuthorizer{
		inner:     authz.StoreAuthorizer{Store: authStore},
		denyExact: map[string]bool{},
	}
	spyAcct := &toolSpyAccountant{}

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	server.Dispatcher().SetAuthorizer(spyAuth)
	server.Dispatcher().SetAccountingHook(spyAcct)

	runAs := func(ctx context.Context, user, line string) *plugin.Response {
		t.Helper()
		resp, dErr := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{
			Server:         server,
			RequestContext: ctx,
			Surface:        command.SurfaceCLI.String(),
			Username:       user,
		}, line)
		require.NoError(t, dErr, line)
		return resp
	}

	// Check 1: unknown tool refused with listed tools + writes 1 whole-start audit entry.
	unknownToolResp := runAs(t.Context(), "full-op", "request fleet tool id does-not-exist run edge-01")
	require.Equal(t, plugin.StatusError, unknownToolResp.Status)
	assert.Contains(t, unknownToolResp.Error, "does-not-exist")
	assert.Contains(t, unknownToolResp.Error, "system-version")

	// Check 2: >200 unique devices refused naming count and label alternative.
	many := make([]string, 201)
	for i := range many {
		many[i] = fmt.Sprintf("dev-%03d", i)
	}
	tooManyResp := runAs(t.Context(), "full-op", `request fleet tool id system-version run "`+strings.Join(many, " ")+`"`)
	require.Equal(t, plugin.StatusError, tooManyResp.Status)
	assert.Contains(t, tooManyResp.Error, "201")
	assert.Contains(t, tooManyResp.Error, "request fleet command label")

	// Check 3: unknown vs hidden device yields identical refusal wording.
	hiddenResp := runAs(t.Context(), "edge-op", "request fleet tool id system-version run core-01")
	missingResp := runAs(t.Context(), "edge-op", "request fleet tool id system-version run ghost-99")
	require.Equal(t, plugin.StatusError, hiddenResp.Status)
	require.Equal(t, plugin.StatusError, missingResp.Status)
	assert.Equal(t,
		strings.ReplaceAll(hiddenResp.Error, "core-01", "<dev>"),
		strings.ReplaceAll(missingResp.Error, "ghost-99", "<dev>"),
	)

	// Check 4: caller lacking relay read on ALL targets is refused at start.
	noReadAll := runAs(t.Context(), "edge-op", "request fleet tool id system-version run edge-02")
	require.Equal(t, plugin.StatusError, noReadAll.Status)
	assert.Zero(t, deviceCalls.Load())

	// Check 4 partial: edge-01 allowed, edge-02 lacks relay read -> task created, edge-02 Failed without RPC, edge-01 succeeds.
	partialResp := runAs(t.Context(), "edge-op", `request fleet tool id system-version run "edge-01 edge-02 edge-01"`)
	require.Equal(t, plugin.StatusDone, partialResp.Status, partialResp.Error)
	partialRaw, err := plugin.ResponseJSON(partialResp, nil)
	require.NoError(t, err)
	var partialDoc fleetToolRunDoc
	require.NoError(t, json.Unmarshal([]byte(partialRaw), &partialDoc))
	assert.Equal(t, 2, partialDoc.Targets, "duplicate edge-01 must count once")
	assert.Equal(t, []string{"edge-02"}, partialDoc.FailedWithoutRead)
	waitActiveRelayTask(partialDoc.ID)

	store, _, err := managedhub.ManagedTasks()
	require.NoError(t, err)
	gotPartial, err := store.GetTask(partialDoc.ID)
	require.NoError(t, err)
	assert.Equal(t, "system-version", gotPartial.ToolID)
	assert.Equal(t, managedhub.TaskTargetSucceeded, gotPartial.Targets[0].State)
	assert.Contains(t, gotPartial.Targets[0].Answer, "ze-test")
	assert.Equal(t, managedhub.TaskTargetFailed, gotPartial.Targets[1].State)
	assert.Equal(t, reasonNoRelayReadClass, gotPartial.Targets[1].Reason)
	assert.Equal(t, int32(1), deviceCalls.Load(), "edge-02 must never receive an RPC")

	// Check 5: request authorizer denies edge-02 relay line -> whole start refused, 0 device RPCs, 0 extra accounting records.
	spyAuth.denyExact[`request fleet command device edge-02 run show version`] = true
	beforeAccts := len(spyAcct.startsSnapshot())
	beforeCalls := deviceCalls.Load()
	check5Resp := runAs(t.Context(), "full-op", `request fleet tool id system-version run "edge-01 edge-02"`)
	require.Equal(t, plugin.StatusError, check5Resp.Status)
	assert.Contains(t, check5Resp.Error, "edge-02")
	assert.Equal(t, beforeCalls, deviceCalls.Load(), "Check 5 refusal must send zero device RPCs")
	assert.Equal(t, beforeAccts+1, len(spyAcct.startsSnapshot()), "only the top-level dispatch writes accounting; Check 5 writes none")

	// Check 5 context cancellation before device authorization loop: stops before calling Authorize per device.
	delete(spyAuth.denyExact, `request fleet command device edge-02 run show version`)
	canceledCtx, cancelFn := context.WithCancel(t.Context())
	cancelFn()
	spyAuth.resetCalls()
	ctxEndedResp, ctxEndedErr := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{
		Server:         server,
		RequestContext: canceledCtx,
		Surface:        command.SurfaceCLI.String(),
		Username:       "full-op",
	}, `request fleet tool id system-version run "edge-01 edge-02"`)
	assert.True(t, ctxEndedErr != nil || (ctxEndedResp != nil && ctxEndedResp.Status == plugin.StatusError),
		"canceled request context must refuse before sending")
	assert.LessOrEqual(t, spyAuth.calls(), 1, "Check 5 must stop at canceled context without asking per-device authorizer")

	// Happy path including offline device (core-01) + Cancel while in-flight.
	openGate := make(chan struct{})
	slowGate.Store(&openGate)
	cancelTargetResp := runAs(t.Context(), "full-op", `request fleet tool id system-version run "edge-01 core-01"`)
	require.Equal(t, plugin.StatusDone, cancelTargetResp.Status, cancelTargetResp.Error)
	cancelRaw, err := plugin.ResponseJSON(cancelTargetResp, nil)
	require.NoError(t, err)
	var cancelDoc fleetToolRunDoc
	require.NoError(t, json.Unmarshal([]byte(cancelRaw), &cancelDoc))

	cancelCmdResp := runAs(t.Context(), "full-op", "request fleet task id "+cancelDoc.ID+" cancel")
	require.Equal(t, plugin.StatusDone, cancelCmdResp.Status, cancelCmdResp.Error)
	close(openGate)
	slowGate.Store(&closedGate)
	waitActiveRelayTask(cancelDoc.ID)

	gotCanceled, err := store.GetTask(cancelDoc.ID)
	require.NoError(t, err)
	assert.Equal(t, managedhub.TaskStateCanceled, gotCanceled.State)

	// Offline device fails without blocking healthy device; Retry re-runs checks and succeeds on edge-02/offline check.
	offResp := runAs(t.Context(), "full-op", `request fleet tool id system-version run "edge-01 core-01"`)
	require.Equal(t, plugin.StatusDone, offResp.Status, offResp.Error)
	offRaw, err := plugin.ResponseJSON(offResp, nil)
	require.NoError(t, err)
	var offDoc fleetToolRunDoc
	require.NoError(t, json.Unmarshal([]byte(offRaw), &offDoc))
	waitActiveRelayTask(offDoc.ID)

	gotOff, err := store.GetTask(offDoc.ID)
	require.NoError(t, err)
	assert.Equal(t, managedhub.TaskStatePartlyFailed, gotOff.State)
	assert.Equal(t, managedhub.TaskTargetSucceeded, gotOff.Targets[0].State)
	assert.Equal(t, managedhub.TaskTargetFailed, gotOff.Targets[1].State)

	// Retry of failed diagnostic-run target re-checks Check 5 authorizer first.
	spyAuth.denyExact[`request fleet command device core-01 run show version`] = true
	retryDenyResp := runAs(t.Context(), "full-op", "request fleet task id "+offDoc.ID+" retry")
	require.Equal(t, plugin.StatusError, retryDenyResp.Status)
	assert.Contains(t, retryDenyResp.Error, "core-01")
	delete(spyAuth.denyExact, `request fleet command device core-01 run show version`)

	// Verify 4 MiB group budget truncates overflowing answer and fails subsequent ones.
	execBudget := &relayTaskExecution{usedBytes: fleet.RelayOutputBytesMax - 5}
	partial, exBefore, hitNow := execBudget.reserveBudget(10, "abcdefghij")
	assert.False(t, exBefore)
	assert.True(t, hitNow)
	assert.Equal(t, "abcde", partial)
	_, exBefore2, hitNow2 := execBudget.reserveBudget(4, "zzzz")
	assert.True(t, exBefore2)
	assert.False(t, hitNow2)

	// Retry of removed tool ID refused with exact message.
	staleToolTask, err := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind:    managedhub.TaskKindDiagnosticRun,
		Actor:   "full-op",
		ToolID:  "no-longer-present",
		Targets: []managedhub.FleetTaskTargetInput{{Device: "edge-01", State: managedhub.TaskTargetRunning}},
	})
	require.NoError(t, err)
	require.NoError(t, store.UpdateTarget(staleToolTask.ID, "edge-01", managedhub.FleetTaskTargetUpdate{
		State: managedhub.TaskTargetFailed, Reason: "offline",
	}))
	staleRetryResp := runAs(t.Context(), "full-op", "request fleet task id "+staleToolTask.ID+" retry")
	require.Equal(t, plugin.StatusError, staleRetryResp.Status)
	assert.Contains(t, staleRetryResp.Error, "The tool no-longer-present no longer exists on this hub, so this task cannot be retried")

	// Check 6: active operator tasks bound (24) refuses start.
	for i := range managedhub.FleetTaskOperatorActiveMax {
		_, bErr := store.StartOperatorTask(managedhub.FleetTaskStartSpec{
			Kind:    managedhub.TaskKindDiagnosticRun,
			Actor:   "full-op",
			ToolID:  "system-version",
			Targets: []managedhub.FleetTaskTargetInput{{Device: "edge-01", State: managedhub.TaskTargetRunning}},
		})
		if bErr != nil {
			break
		}
		_ = i
	}
	boundResp := runAs(t.Context(), "full-op", "request fleet tool id system-version run edge-01")
	require.Equal(t, plugin.StatusError, boundResp.Status)
	assert.Contains(t, boundResp.Error, "24")

	// Verify whole-start refusals left command.relay audit entries with tool metadata and empty device.
	require.NoError(t, hubSrv.Audit().Flush(t.Context()))
	fullScope := managedhub.ResolveFleetDeviceScope(&plugindispatch.CommandContext{Server: server, Username: "full-op"})
	entries, err := managedhub.ManagedAuditQuery(fullScope, managedhub.FleetAuditQuery{Type: managedhub.FleetAuditCommandRelay})
	require.NoError(t, err)
	var wholeStartFound, deviceRefusalFound bool
	for i := range entries {
		e := &entries[i]
		if e.Device == "" && e.Metadata["tool"] == "does-not-exist" && e.Outcome == managedhub.FleetAuditOutcomeDenied {
			wholeStartFound = true
		}
		if e.Device == "edge-02" && e.Metadata["tool"] == "system-version" && e.Outcome == managedhub.FleetAuditOutcomeDenied {
			deviceRefusalFound = true
		}
	}
	assert.True(t, wholeStartFound, "whole-start refusal must record command.relay audit with tool metadata and empty device")
	assert.True(t, deviceRefusalFound, "skipped Check 4 device must record command.relay audit with device and tool metadata")
}
