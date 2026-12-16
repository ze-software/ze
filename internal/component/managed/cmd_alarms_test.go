// VALIDATES: fleet-ui-5 AC-4, AC-8, AC-9, AC-13, fleet-ui-8 AC-10, AC-11, and
// local device visibility scoping for show fleet alarm and show fleet alarm
// history.
// Exercises command registration (shapes, columns, pipe filters, RPC handlers,
// Tab completion), pipe parsing and validation refusals, hidden cause filtering,
// pagination cursors, generic pipe composition via command.ApplyPipes and
// command.ProcessPipesDefaultFormatChecked, and RBAC fail-closed device
// scoping through a real pluginserver.Dispatcher and ManagedServer.
// PREVENTS: missing command or pipe registration, parent pipe filter leakage
// onto show fleet alarm history, invalid filter/first/cursor inputs
// returning empty answers instead of operator refusals, ShapeTab envelope
// incompatibilities with generic pipes, or unauthorized devices leaking
// existence or counts.

package managed

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/fleet"
)

func startAlarmCommandsServer(
	t *testing.T,
	clk clock.Clock,
	clients ...string,
) string {
	t.Helper()
	root := testRoot(t)
	installCA(t, root)
	secrets := make(map[string]string, len(clients))
	for _, name := range clients {
		secrets[name] = testHubToken
	}
	cfg := pluginserver.ManagedServerConfig{
		Authority: root,
		Clock:     clk,
		Listeners: []pluginserver.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: secrets,
		}},
		ReadConfig: func(name string) ([]byte, error) { return []byte(name), nil },
	}
	srv, err := pluginserver.NewManagedServer(cfg)
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)
	return srv.Addrs()[0].String()
}

func buildAlarmScopeTestStore() *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "west-alarm-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet alarm($| \\|.*)$", Regex: true},
				{Number: 20, Action: authz.Allow, Match: "^show fleet alarm history \\| limit name edge-.*$", Regex: true},
				{Number: 30, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("west-op", []string{"west-alarm-only"})
	return store
}

// TestFleetAlarmCommandRegistrationAndCompletion proves that both alarm
// commands declare ShapeTab, envelope and row ColumnOrders, isolated
// command-owned PipeFilters, and Tab completion for both pipe filters and
// managed device names.
//
// VALIDATES: fleet-ui-5 AC-8 command registration and completion surface.
// PREVENTS: missing shape/column/filter registrations or show fleet alarm
// history device inheriting severity/kind/device filters from show fleet alarm.
func TestFleetAlarmCommandRegistrationAndCompletion(t *testing.T) {
	openShape, openHasShape := command.ShapeForCommand(fleetAlarmPath)
	require.True(t, openHasShape)
	assert.Equal(t, command.ShapeTab, openShape)

	histShape, histHasShape := command.ShapeForCommand(fleetAlarmHistoryPath)
	require.True(t, histHasShape)
	assert.Equal(t, command.ShapeTab, histShape)

	openCols := command.ColumnsForCommand(fleetAlarmPath)
	require.Len(t, openCols, 2)
	assert.Equal(t, command.ColumnOrder{
		"total", "counts", "has-more", "cursor", "snapshot-id",
		"degraded", "degraded-reason", "alarms",
	}, openCols[0])
	assert.Equal(t, command.ColumnOrder{
		"id", "kind", "severity", "scope", "device",
		"subject", "summary", "detail", "since", "hidden-behind",
	}, openCols[1])

	histCols := command.ColumnsForCommand(fleetAlarmHistoryPath)
	require.Len(t, histCols, 2)
	assert.Equal(t, command.ColumnOrder{
		"device", "total", "has-more", "cursor", "snapshot-id",
		"retained-since", "truncated", "degraded", "degraded-reason", "events",
	}, histCols[0])
	assert.Equal(t, command.ColumnOrder{
		"id", "kind", "severity", "scope", "device",
		"subject", "summary", "detail", "opened", "cleared", "cleared-at",
		"hidden", "hidden-behind", "hidden-unknown",
	}, histCols[1])

	openFilters := command.PipeFiltersForCommand(fleetAlarmPath)
	require.Len(t, openFilters, 2)
	openFilterArgs := make(map[string]command.PipeArgKind, len(openFilters))
	var openLimitKeys []string
	for _, f := range openFilters {
		openFilterArgs[f.Name] = f.Argument
		assert.NotEmpty(t, f.Description, f.Name)
		if f.Name == pipeOpLimit {
			openLimitKeys = f.Keys
		}
	}
	assert.Equal(t, map[string]command.PipeArgKind{
		pipeOpLimit: command.ArgText,
		pipeOpFirst: command.ArgCount,
	}, openFilterArgs)
	assert.Equal(t, []string{pipeOpCursor, pipeOpDevice, pipeOpHidden, pipeOpKind, pipeOpSeverity}, openLimitKeys)

	histFilters := command.PipeFiltersForCommand(fleetAlarmHistoryPath)
	require.Len(t, histFilters, 2)
	histFilterArgs := make(map[string]command.PipeArgKind, len(histFilters))
	var histLimitKeys []string
	for _, f := range histFilters {
		histFilterArgs[f.Name] = f.Argument
		assert.NotEmpty(t, f.Description, f.Name)
		if f.Name == pipeOpLimit {
			histLimitKeys = f.Keys
		}
	}
	assert.Equal(t, map[string]command.PipeArgKind{
		pipeOpLimit: command.ArgText,
		pipeOpFirst: command.ArgCount,
	}, histFilterArgs)
	assert.Equal(t, []string{fleetDeviceNameLeaf, pipeOpCursor}, histLimitKeys)

	// Verify Tab completion exposes each command's declared pipe filters
	// without leaking parent filters onto the history command.
	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	completer := command.NewTreeCompleter(configyang.BuildCommandTree(schema))
	for _, tc := range []struct {
		line string
		want []string
	}{
		{fleetAlarmPath + " | lim", []string{"limit"}},
		{fleetAlarmPath + " | limit ", []string{"cursor", "device", "hidden", "kind", "severity"}},
		{fleetAlarmPath + " | fir", []string{"first"}},
		{fleetAlarmPath + " | sev", nil},
		{fleetAlarmPath + " | kin", nil},
		{fleetAlarmPath + " | dev", nil},
		{fleetAlarmPath + " | cur", nil},
		{fleetAlarmPath + " | hid", []string{"hide"}},
		{fleetAlarmHistoryPath + " | lim", []string{"limit"}},
		{fleetAlarmHistoryPath + " | limit ", []string{"name", "cursor"}},
		{fleetAlarmHistoryPath + " | fir", []string{"first"}},
		{fleetAlarmHistoryPath + " | cur", nil},
		{fleetAlarmHistoryPath + " | sev", nil},
		{fleetAlarmHistoryPath + " | hid", []string{"hide"}},
	} {
		var got []string
		for _, s := range completer.Complete(tc.line) {
			got = append(got, s.Text)
		}
		assert.Equal(t, tc.want, got, tc.line)
	}
}

// TestShowFleetAlarmNotServingRefusal verifies that both alarm commands return
// operator errors naming ze show doctor when no managed server is published.
//
// VALIDATES: operator error contract when the hub is not serving.
// PREVENTS: nil-pointer panics or silent empty responses when not serving.
func TestShowFleetAlarmNotServingRefusal(t *testing.T) {
	server := registryDispatcher(t)
	ctx := &pluginserver.CommandContext{Server: server}

	for _, line := range []string{
		fleetAlarmPath,
		fleetAlarmHistoryPath + " | limit name edge-01",
	} {
		resp, err := dispatchWithContext(t, server, ctx, line)
		require.NoError(t, err, line)
		require.NotNil(t, resp, line)
		require.Equal(t, plugin.StatusError, resp.Status, line)
		assert.Contains(t, resp.Error, "unable to read fleet alarms", line)
		assert.Contains(t, resp.Error, exampleShowDoctor, line)
	}
}

// TestShowFleetAlarmPipeValidationRefusals verifies that invalid severities,
// unknown kinds, conflicting filters, out-of-range or duplicate limits,
// duplicate or malformed cursors, and unknown direct pipe operations are
// rejected with clear operator errors.
//
// VALIDATES: fleet-ui-5 AC-8 and AC-13 query validation.
// PREVENTS: invalid filters silently returning empty pages or panicking.
func TestShowFleetAlarmPipeValidationRefusals(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	startAlarmCommandsServer(t, newTestStepClock(base), "edge-01", "edge-02")
	server := registryDispatcher(t)
	ctx := &pluginserver.CommandContext{Server: server}

	refusals := []struct {
		line string
		want string
	}{
		{fleetAlarmPath + " | limit severity bogus", "unknown alarm severity bogus"},
		{fleetAlarmPath + " | limit severity critical | limit severity warning", "conflicting alarm severity filters"},
		{fleetAlarmPath + " | limit kind not-a-kind", "unknown alarm kind not-a-kind"},
		{fleetAlarmPath + " | limit kind device-offline | limit kind component-down", "conflicting alarm kind filters"},
		{fleetAlarmPath + " | limit device edge-01 | limit device edge-02", "conflicting alarm device filters"},
		{fleetAlarmPath + " | first 0", "positive number"},
		{fleetAlarmPath + " | first 1025", "invalid alarm page size 1025"},
		{fleetAlarmPath + " | first 10 | first 20", "cannot specify first more than once"},
		{fleetAlarmPath + " | limit 10", "does not accept key"},
		{fleetAlarmPath + " | severity critical", "unknown pipe"},
		{fleetAlarmPath + " | limit cursor aaa | limit cursor bbb", "cannot specify cursor more than once"},
		{fleetAlarmPath + " | limit cursor not-valid-base64!!!", "invalid alarm continuation cursor"},
	}
	for _, tc := range refusals {
		resp, err := dispatchWithContext(t, server, ctx, tc.line)
		if err != nil {
			assert.Contains(t, err.Error(), tc.want, tc.line)
			continue
		}
		require.NotNil(t, resp, tc.line)
		require.Equal(t, plugin.StatusError, resp.Status, tc.line)
		assert.Contains(t, resp.Error, tc.want, tc.line)
	}

	// Direct handler checks for invalid arguments that generic pipe partitioning
	// might reject earlier.
	directCases := []struct {
		name string
		ops  []command.PipeOperation
		want string
	}{
		{
			name: "unknown pipe op",
			ops:  []command.PipeOperation{{Name: "bogus", Args: []string{"x"}}},
			want: "unknown fleet alarm pipe operation bogus",
		},
		{
			name: "negative first",
			ops:  []command.PipeOperation{{Name: pipeOpFirst, Args: []string{"-1"}}},
			want: "invalid alarm page size -1",
		},
		{
			name: "non-numeric first",
			ops:  []command.PipeOperation{{Name: pipeOpFirst, Args: []string{"abc"}}},
			want: "invalid alarm page size abc",
		},
		{
			name: "empty cursor",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpCursor, "   "}}},
			want: "pipe filter limit requires a non-empty key and value",
		},
		{
			name: "missing cursor arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpCursor}}},
			want: "pipe filter limit requires <key> <value>",
		},
	}
	for _, tc := range directCases {
		var args command.ValidatedArgs
		args = args.WithPipeOperations(tc.ops)
		resp, err := handleFleetAlarm(ctx, args)
		require.NoError(t, err, tc.name)
		require.NotNil(t, resp, tc.name)
		require.Equal(t, plugin.StatusError, resp.Status, tc.name)
		assert.Contains(t, resp.Error, tc.want, tc.name)
	}
}

// TestShowFleetAlarmOpenFiltersPaginationAndGenericPipes proves that
// show fleet alarm returns live occurrences with totals/counts, filters by
// severity/kind/device, paginates stably across cursors, and composes cleanly
// with every generic pipe operator over its ShapeTab envelope.
//
// VALIDATES: fleet-ui-5 AC-4, AC-8, AC-9, AC-13.
// PREVENTS: broken filter wiring, broken cursor continuation, nil row slices,
// or ShapeTab envelope rejections in command.ApplyPipes.
func TestShowFleetAlarmOpenFiltersPaginationAndGenericPipes(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	clk := newTestStepClock(base)
	addr := startAlarmCommandsServer(t, clk, "edge-01", "edge-02")
	server := registryDispatcher(t)
	ctx := &pluginserver.CommandContext{Server: server}

	// Empty state first: ensure alarms slice is non-nil [] and generic pipes work on empty envelope.
	emptyPage := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath)
	assert.Equal(t, 0, emptyPage.Total)
	assert.NotNil(t, emptyPage.Alarms)
	assert.Empty(t, emptyPage.Alarms)
	emptyCount := decodePipeData[map[string]any](t, server, ctx, fleetAlarmPath+" | count")
	assert.Equal(t, float64(0), emptyCount["count"])

	mcEdge1 := connectReportCommandClient(t, addr, "edge-01")
	mcEdge2 := connectReportCommandClient(t, addr, "edge-02")

	sendTestHealth(t, mcEdge1, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: base.Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "session down", CheckedAt: base.Format(time.RFC3339)},
			{Name: "ntp", Status: fleet.HealthStatusDegraded, Reason: "drift high", CheckedAt: base.Format(time.RFC3339)},
		},
	})
	clk.Advance(time.Second)
	sendTestHealth(t, mcEdge2, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: clk.Now().Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "isis", Status: fleet.HealthStatusDown, Reason: "adjacency lost", CheckedAt: clk.Now().Format(time.RFC3339)},
		},
	})

	// Unfiltered listing: 3 open alarms (2 critical, 1 warning).
	fullPage := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath)
	require.Equal(t, 3, fullPage.Total)
	require.Len(t, fullPage.Alarms, 3)
	assert.Equal(t, 3, fullPage.Counts.Total)
	assert.Equal(t, 2, fullPage.Counts.Critical)
	assert.Equal(t, 1, fullPage.Counts.Warning)
	assert.Equal(t, 3, fullPage.Counts.Visible)
	assert.False(t, fullPage.HasMore)
	assert.NotEmpty(t, fullPage.SnapshotID)

	// Command-owned filters: severity, kind, device.
	critPage := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | limit severity critical")
	require.Equal(t, 2, critPage.Total)
	require.Len(t, critPage.Alarms, 2)
	for _, a := range critPage.Alarms {
		assert.Equal(t, pluginserver.AlarmSeverityCritical, a.Severity)
	}

	degradedPage := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | limit kind component-degraded")
	require.Equal(t, 1, degradedPage.Total)
	require.Len(t, degradedPage.Alarms, 1)
	assert.Equal(t, "ntp", degradedPage.Alarms[0].Subject)

	edge1Page := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | limit device edge-01")
	require.Equal(t, 2, edge1Page.Total)
	require.Len(t, edge1Page.Alarms, 2)
	for _, a := range edge1Page.Alarms {
		assert.Equal(t, "edge-01", a.Device)
	}

	// Cursor pagination across pages of the same snapshot using | first <N>.
	page1 := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | first 2")
	require.Equal(t, 3, page1.Total)
	require.Len(t, page1.Alarms, 2)
	require.True(t, page1.HasMore)
	require.NotEmpty(t, page1.Cursor)

	page2 := decodePipeData[pluginserver.AlarmListPage](
		t, server, ctx, fleetAlarmPath+" | first 2 | limit cursor "+page1.Cursor,
	)
	require.Equal(t, 3, page2.Total)
	require.Len(t, page2.Alarms, 1)
	assert.False(t, page2.HasMore)
	assert.Equal(t, page1.SnapshotID, page2.SnapshotID)
	assert.Equal(t, page1.Counts, page2.Counts)

	seenIDs := map[string]bool{
		page1.Alarms[0].ID: true,
		page1.Alarms[1].ID: true,
		page2.Alarms[0].ID: true,
	}
	assert.Len(t, seenIDs, 3)

	// Generic pipe composition directly through command.ApplyPipes and
	// command.ProcessPipesDefaultFormatChecked on the raw JSON answer.
	rawResp, err := dispatchWithContext(t, server, ctx, fleetAlarmPath)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, rawResp.Status)
	rawJSON, err := plugin.ResponseJSON(rawResp, nil)
	require.NoError(t, err)
	var rawPage pluginserver.AlarmListPage
	require.NoError(t, json.Unmarshal([]byte(rawJSON), &rawPage))
	cols := command.ColumnsForCommand(fleetAlarmPath)

	// | count
	_, countOps := command.ParsePipe(fleetAlarmPath + " | count")
	countOut, pipeErr := command.ApplyPipes(rawJSON, countOps, nil, cols)
	require.Empty(t, pipeErr)
	var counted map[string]any
	require.NoError(t, json.Unmarshal([]byte(countOut), &counted))
	assert.Equal(t, float64(3), counted["count"])

	// | match bgp (narrows alarms while preserving envelope metadata)
	_, matchOps := command.ParsePipe(fleetAlarmPath + " | match bgp")
	matchOut, pipeErr := command.ApplyPipes(rawJSON, matchOps, nil, cols)
	require.Empty(t, pipeErr)
	var matched pluginserver.AlarmListPage
	require.NoError(t, json.Unmarshal([]byte(matchOut), &matched))
	assert.Equal(t, 3, matched.Total)
	assert.Equal(t, rawPage.SnapshotID, matched.SnapshotID)
	require.Len(t, matched.Alarms, 1)
	assert.Equal(t, "bgp", matched.Alarms[0].Subject)

	// | first 1 and | last 1
	_, firstOps := command.ParsePipe(fleetAlarmPath + " | first 1")
	firstOut, pipeErr := command.ApplyPipes(rawJSON, firstOps, nil, cols)
	require.Empty(t, pipeErr)
	var firstPage pluginserver.AlarmListPage
	require.NoError(t, json.Unmarshal([]byte(firstOut), &firstPage))
	assert.Equal(t, 3, firstPage.Total)
	require.Len(t, firstPage.Alarms, 1)
	assert.Equal(t, fullPage.Alarms[0].ID, firstPage.Alarms[0].ID)

	_, lastOps := command.ParsePipe(fleetAlarmPath + " | last 1")
	lastOut, pipeErr := command.ApplyPipes(rawJSON, lastOps, nil, cols)
	require.Empty(t, pipeErr)
	var lastPage pluginserver.AlarmListPage
	require.NoError(t, json.Unmarshal([]byte(lastOut), &lastPage))
	require.Len(t, lastPage.Alarms, 1)
	assert.Equal(t, fullPage.Alarms[2].ID, lastPage.Alarms[0].ID)

	// | select and | fill on ShapeTab
	_, displayFormat, refusal := command.ProcessPipesDefaultFormatChecked(fleetAlarmPath+" | select id kind severity | json compact", "")
	require.Empty(t, refusal)
	displayOut := displayFormat(rawJSON)
	assert.NotContains(t, displayOut, "\"error\"")
	assert.Contains(t, displayOut, "\"kind\":\"component-down\"")

	_, fillFormat, refusal := command.ProcessPipesDefaultFormatChecked(fleetAlarmPath+" | select id kind | fill | table", "")
	require.Empty(t, refusal)
	fillOut := fillFormat(rawJSON)
	assert.Contains(t, fillOut, "component-down")

	// | json compact, | yaml, | table, | text, | ndjson, | raw
	for _, tc := range []struct {
		pipe     string
		contains string
	}{
		{"json compact", `"snapshot-id":"`},
		{"yaml", "alarms:"},
		{"table", "component-down"},
		{"text", "component-down"},
		{"ndjson", `"snapshot-id":`},
		{"raw", `"alarms":`},
	} {
		_, ops := command.ParsePipe(fleetAlarmPath + " | " + tc.pipe)
		out, errMsg := command.ApplyPipes(rawJSON, ops, nil, cols)
		require.Empty(t, errMsg, tc.pipe)
		assert.Contains(t, out, tc.contains, tc.pipe)
		if tc.pipe == "json compact" {
			assert.NotContains(t, strings.TrimSpace(out), "\n", "json compact must be single-line")
		}
	}
}

// TestShowFleetAlarmHistoryValidationScopingAndGenericPipes proves that
// show fleet alarm history device validates limits and cursors, paginates
// open and closed events, enforces fail-closed RBAC device scoping without
// leaking device existence, and works with generic pipes.
//
// VALIDATES: fleet-ui-5 AC-4, AC-8, AC-13 and RBAC device visibility.
// PREVENTS: unauthorized callers distinguishing existing vs absent devices,
// nil contexts leaking alarms, or broken history pipe compatibility.
func TestShowFleetAlarmHistoryValidationScopingAndGenericPipes(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	clk := newTestStepClock(base)
	addr := startAlarmCommandsServer(t, clk, "edge-01", "edge-02", "core-01")

	mcEdge1 := connectReportCommandClient(t, addr, "edge-01")
	mcCore1 := connectReportCommandClient(t, addr, "core-01")

	// Open and clear component-down on edge-01, then open component-degraded.
	sendTestHealth(t, mcEdge1, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: base.Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "peer down", CheckedAt: base.Format(time.RFC3339)},
		},
	})
	clk.Advance(61 * time.Second)
	sendTestHealth(t, mcEdge1, fleet.HealthReport{
		Status:    fleet.HealthStatusHealthy,
		CheckedAt: clk.Now().Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusHealthy, CheckedAt: clk.Now().Format(time.RFC3339)},
		},
	})
	clk.Advance(61 * time.Second)
	sendTestHealth(t, mcEdge1, fleet.HealthReport{
		Status:    fleet.HealthStatusDegraded,
		CheckedAt: clk.Now().Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "ntp", Status: fleet.HealthStatusDegraded, Reason: "unsynced", CheckedAt: clk.Now().Format(time.RFC3339)},
		},
	})

	// Open component-down on core-01 (unauthorized for west-op).
	sendTestHealth(t, mcCore1, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: clk.Now().Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "ospf", Status: fleet.HealthStatusDown, Reason: "down", CheckedAt: clk.Now().Format(time.RFC3339)},
		},
	})

	server := registryDispatcher(t)
	adminCtx := &pluginserver.CommandContext{Server: server}

	// 1. Unrestricted history read of edge-01 returns both open and closed events.
	hist := decodePipeData[pluginserver.AlarmHistoryPage](t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01")
	assert.Equal(t, "edge-01", hist.Device)
	require.Equal(t, 2, hist.Total)
	require.Len(t, hist.Events, 2)
	assert.False(t, hist.HasMore)
	assert.False(t, hist.RetainedSince.IsZero())
	assert.NotEmpty(t, hist.SnapshotID)
	assert.False(t, hist.Events[0].Cleared, "newest event (ntp degraded) is open")
	assert.Equal(t, "ntp", hist.Events[0].Subject)
	assert.True(t, hist.Events[1].Cleared, "older event (bgp down) is cleared")
	assert.Equal(t, "bgp", hist.Events[1].Subject)
	assert.False(t, hist.Events[1].ClearedAt.IsZero())

	// Known device with zero alarm events returns StatusDone with non-nil [].
	edge2Hist := decodePipeData[pluginserver.AlarmHistoryPage](t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-02")
	assert.Equal(t, "edge-02", edge2Hist.Device)
	assert.Equal(t, 0, edge2Hist.Total)
	assert.NotNil(t, edge2Hist.Events)
	assert.Empty(t, edge2Hist.Events)

	// 2. Cursor pagination on history using | first <N>.
	hPage1 := decodePipeData[pluginserver.AlarmHistoryPage](t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01 | first 1")
	require.Equal(t, 2, hPage1.Total)
	require.Len(t, hPage1.Events, 1)
	require.True(t, hPage1.HasMore)
	require.NotEmpty(t, hPage1.Cursor)

	hPage2 := decodePipeData[pluginserver.AlarmHistoryPage](
		t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01 | first 1 | limit cursor "+hPage1.Cursor,
	)
	require.Equal(t, 2, hPage2.Total)
	require.Len(t, hPage2.Events, 1)
	assert.False(t, hPage2.HasMore)
	assert.Equal(t, hPage1.SnapshotID, hPage2.SnapshotID)
	assert.NotEqual(t, hPage1.Events[0].ID, hPage2.Events[0].ID)

	// 3. History validation refusals.
	for _, tc := range []struct {
		line string
		want string
	}{
		{fleetAlarmHistoryPath, "a device name is required"},
		{fleetAlarmHistoryPath + " device edge-01", "does not take"},
		{fleetAlarmHistoryPath + " | limit name nonexistent", "unknown device"},
		{fleetAlarmHistoryPath + " | limit name edge-01 | first 0", "positive number"},
		{fleetAlarmHistoryPath + " | limit name edge-01 | first 513", "invalid alarm page size 513"},
		{fleetAlarmHistoryPath + " | limit name edge-01 | first 10 | first 20", "cannot specify first more than once"},
		{fleetAlarmHistoryPath + " | limit name edge-01 | limit cursor aaa | limit cursor bbb", "cannot specify cursor more than once"},
		{fleetAlarmHistoryPath + " | limit name edge-01 | limit cursor bad!!!", "invalid alarm continuation cursor"},
	} {
		resp, err := dispatchWithContext(t, server, adminCtx, tc.line)
		if err != nil {
			assert.Contains(t, err.Error(), tc.want, tc.line)
			continue
		}
		require.NotNil(t, resp, tc.line)
		require.Equal(t, plugin.StatusError, resp.Status, tc.line)
		assert.Contains(t, resp.Error, tc.want, tc.line)
	}

	// Direct handler checks for missing device name and unknown pipe op.
	missingNameResp, err := handleFleetAlarmHistory(adminCtx, command.ValidatedArgs{})
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, missingNameResp.Status)
	assert.Contains(t, missingNameResp.Error, "a device name is required")

	validatedEdge1, vErr := command.ValidateModelArgs(fleetAlarmHistoryPath, nil, nil)
	require.NoError(t, vErr)
	validatedEdge1 = validatedEdge1.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{fleetDeviceNameLeaf, "edge-01"}}})
	badOpArgs := validatedEdge1.WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fleetDeviceNameLeaf, "edge-01"}},
		{Name: "severity", Args: []string{"critical"}},
	})
	badOpResp, err := handleFleetAlarmHistory(adminCtx, badOpArgs)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, badOpResp.Status)
	assert.Contains(t, badOpResp.Error, "unknown fleet alarm history pipe operation severity")

	// 4. Generic pipe compatibility (json, count, table, match, yaml, raw).
	countResp, err := dispatchWithContext(t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01 | count")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, countResp.Status)
	hCountOut, err := plugin.ResponseJSON(countResp, nil)
	require.NoError(t, err)
	var hCounted map[string]any
	require.NoError(t, json.Unmarshal([]byte(hCountOut), &hCounted))
	assert.Equal(t, float64(2), hCounted["count"])

	matchResp, err := dispatchWithContext(t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01 | match bgp")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, matchResp.Status)
	hMatchOut, err := plugin.ResponseJSON(matchResp, nil)
	require.NoError(t, err)
	var hMatched pluginserver.AlarmHistoryPage
	require.NoError(t, json.Unmarshal([]byte(hMatchOut), &hMatched))
	assert.Equal(t, "edge-01", hMatched.Device)
	require.Len(t, hMatched.Events, 1)
	assert.Equal(t, "bgp", hMatched.Events[0].Subject)

	for _, tc := range []struct {
		pipe     string
		contains string
	}{
		{"json compact", `"device":"edge-01"`},
		{"yaml", "events:"},
		{"table", "component-down"},
		{"text", "component-down"},
		{"raw", `"events":`},
	} {
		pipeResp, pipeDispErr := dispatchWithContext(t, server, adminCtx, fleetAlarmHistoryPath+" | limit name edge-01 | "+tc.pipe)
		require.NoError(t, pipeDispErr, tc.pipe)
		require.Equal(t, plugin.StatusDone, pipeResp.Status, tc.pipe)
		out, jsonErr := plugin.ResponseJSON(pipeResp, nil)
		require.NoError(t, jsonErr, tc.pipe)
		assert.Contains(t, out, tc.contains, tc.pipe)
	}

	// 5. RBAC device scoping: west-op sees edge-* only, never core-01.
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: buildAlarmScopeTestStore()})
	westCtx := &pluginserver.CommandContext{Server: server, Username: "west-op"}

	westOpen := decodePipeData[pluginserver.AlarmListPage](t, server, westCtx, fleetAlarmPath)
	assert.Equal(t, 1, westOpen.Total, "west-op must see only edge-01 ntp alarm, not core-01")
	require.Len(t, westOpen.Alarms, 1)
	assert.Equal(t, "edge-01", westOpen.Alarms[0].Device)
	assert.Equal(t, 0, westOpen.Counts.Critical)
	assert.Equal(t, 1, westOpen.Counts.Warning)

	// A device the caller may not see and one the hub does not hold are both
	// refused as unknown, in the same words, never answered with no alarms.
	requireSameUnknownDeviceRefusal(t, server, westCtx, fleetAlarmPath+" | limit device")

	// Direct handler call verifies unauthorized device returns the exact same
	// unknown-device refusal shape as a non-existent device.
	validatedCore1, vErr := command.ValidateModelArgs(fleetAlarmHistoryPath, nil, nil)
	require.NoError(t, vErr)
	validatedCore1 = validatedCore1.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{fleetDeviceNameLeaf, "core-01"}}})
	validatedAbsent, vErr := command.ValidateModelArgs(fleetAlarmHistoryPath, nil, nil)
	require.NoError(t, vErr)
	validatedAbsent = validatedAbsent.WithPipeOperations([]command.PipeOperation{{Name: pipeOpLimit, Args: []string{fleetDeviceNameLeaf, "nonexistent"}}})

	deniedHistResp, err := handleFleetAlarmHistory(westCtx, validatedCore1)
	require.NoError(t, err)
	absentHistResp, err := handleFleetAlarmHistory(westCtx, validatedAbsent)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, deniedHistResp.Status)
	require.Equal(t, plugin.StatusError, absentHistResp.Status)
	assert.Contains(t, deniedHistResp.Error, "unknown device")
	assert.Contains(t, absentHistResp.Error, "unknown device")
	assert.Equal(
		t,
		strings.ReplaceAll(deniedHistResp.Error, "core-01", "<dev>"),
		strings.ReplaceAll(absentHistResp.Error, "nonexistent", "<dev>"),
		"unauthorized device refusal must match unknown device refusal identically",
	)

	// Authorized device history succeeds for west-op.
	westEdge1Hist := decodePipeData[pluginserver.AlarmHistoryPage](t, server, westCtx, fleetAlarmHistoryPath+" | limit name edge-01")
	assert.Equal(t, 2, westEdge1Hist.Total)

	// 6. Nil CommandContext fails closed for both alarm handlers.
	nilOpenResp, err := handleFleetAlarm(nil, command.ValidatedArgs{})
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, nilOpenResp.Status)
	nilOpenRaw, err := plugin.ResponseJSON(nilOpenResp, nil)
	require.NoError(t, err)
	var nilOpen pluginserver.AlarmListPage
	require.NoError(t, json.Unmarshal([]byte(nilOpenRaw), &nilOpen))
	assert.Equal(t, 0, nilOpen.Total)
	assert.Empty(t, nilOpen.Alarms)

	nilHistResp, err := handleFleetAlarmHistory(nil, validatedEdge1)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, nilHistResp.Status)
	assert.Contains(t, nilHistResp.Error, "unknown device")
}

// TestAlarmShowHiddenFilter proves that show fleet alarm exposes hidden-behind
// on open alarms hidden behind a same-device cause, filters cleanly with
// | hidden true and | hidden false while keeping | kind queries intact, rejects
// missing/invalid/conflicting hidden values and changed-filter cursors,
// composes with generic pipes, preserves original Since when a cause clears,
// and marks corresponding alarm history rows hidden.
//
// VALIDATES: fleet-ui-8 AC-10, AC-11.
// PREVENTS: hidden pipe misregistration, invalid hidden values silently
// returning unfiltered or empty rows, cursor reuse across changed hidden
// filters, lost Since timestamps when a cause clears, or missing history hidden
// annotations.
func TestAlarmShowHiddenFilter(t *testing.T) {
	const (
		hiddenTrueLine  = fleetAlarmPath + " | limit hidden true"
		hiddenFalseLine = fleetAlarmPath + " | limit hidden false"
	)

	base := time.Now().UTC().Truncate(time.Second)
	clk := newTestStepClock(base)
	addr := startAlarmCommandsServer(t, clk, "edge-01")
	server := registryDispatcher(t)
	ctx := &pluginserver.CommandContext{Server: server}

	alarms, err := pluginserver.ManagedAlarms()
	require.NoError(t, err)

	// 1. Connect edge-01 and open component-down (bgp) while connected.
	mcEdge1 := connectReportCommandClient(t, addr, "edge-01")
	sendTestHealth(t, mcEdge1, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: base.Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "session down", CheckedAt: base.Format(time.RFC3339)},
		},
	})

	initialPage := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath)
	require.Equal(t, 1, initialPage.Total)
	require.Len(t, initialPage.Alarms, 1)
	compDownID := initialPage.Alarms[0].ID
	compDownSince := initialPage.Alarms[0].Since
	assert.Equal(t, pluginserver.AlarmKindComponentDown, initialPage.Alarms[0].Kind)
	assert.Empty(t, initialPage.Alarms[0].HiddenBehind)

	// 2. Disconnect edge-01 and advance past offline-delay so device-offline
	// opens and hides component-down behind it.
	clk.Advance(5 * time.Second)
	require.NoError(t, mcEdge1.Close())
	waitDeviceDisconnected(t, "edge-01")

	offlineDelay := time.Duration(plugin.DefaultHubAlarmsConfig().OfflineDelaySeconds+1) * time.Second
	clk.Advance(offlineDelay)
	alarms.Tick(clk.Now())

	// Unfiltered show fleet alarm returns both device-offline (shown) and
	// component-down (hidden behind device-offline).
	unfiltered := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath)
	require.Equal(t, 2, unfiltered.Total)
	require.Len(t, unfiltered.Alarms, 2)
	assert.Equal(t, 2, unfiltered.Counts.Total)
	assert.Equal(t, 1, unfiltered.Counts.Visible)
	assert.Equal(t, 1, unfiltered.Counts.Hidden)

	var (
		offlineOcc  pluginserver.AlarmOccurrence
		compDownOcc pluginserver.AlarmOccurrence
		foundOff    bool
		foundComp   bool
	)
	for _, a := range unfiltered.Alarms {
		switch a.Kind {
		case pluginserver.AlarmKindDeviceOffline:
			offlineOcc = a
			foundOff = true
		case pluginserver.AlarmKindComponentDown:
			compDownOcc = a
			foundComp = true
		}
	}
	require.True(t, foundOff, "expected device-offline in unfiltered alarm list")
	require.True(t, foundComp, "expected component-down in unfiltered alarm list")
	assert.Empty(t, offlineOcc.HiddenBehind)
	assert.Equal(t, compDownID, compDownOcc.ID)
	assert.Equal(t, compDownSince, compDownOcc.Since)
	assert.Equal(t, offlineOcc.ID, compDownOcc.HiddenBehind)

	// 3. | hidden true returns only component-down with HiddenBehind == offline.ID.
	hiddenOnly := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, hiddenTrueLine)
	require.Equal(t, 1, hiddenOnly.Total)
	require.Len(t, hiddenOnly.Alarms, 1)
	assert.Equal(t, 1, hiddenOnly.Counts.Total)
	assert.Equal(t, 1, hiddenOnly.Counts.Hidden)
	assert.Equal(t, 0, hiddenOnly.Counts.Visible)
	assert.Equal(t, pluginserver.AlarmKindComponentDown, hiddenOnly.Alarms[0].Kind)
	assert.Equal(t, compDownID, hiddenOnly.Alarms[0].ID)
	assert.Equal(t, offlineOcc.ID, hiddenOnly.Alarms[0].HiddenBehind)

	// Repeated identical hidden filter is idempotent.
	hiddenRepeat := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, hiddenTrueLine+" | limit hidden true")
	assert.Equal(t, 1, hiddenRepeat.Total)
	require.Len(t, hiddenRepeat.Alarms, 1)
	assert.Equal(t, compDownID, hiddenRepeat.Alarms[0].ID)

	// 4. | limit hidden false returns only device-offline with empty HiddenBehind.
	shownOnly := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, hiddenFalseLine)
	require.Equal(t, 1, shownOnly.Total)
	require.Len(t, shownOnly.Alarms, 1)
	assert.Equal(t, 1, shownOnly.Counts.Total)
	assert.Equal(t, 1, shownOnly.Counts.Visible)
	assert.Equal(t, 0, shownOnly.Counts.Hidden)
	assert.Equal(t, pluginserver.AlarmKindDeviceOffline, shownOnly.Alarms[0].Kind)
	assert.Equal(t, offlineOcc.ID, shownOnly.Alarms[0].ID)
	assert.Empty(t, shownOnly.Alarms[0].HiddenBehind)

	// 5. | limit kind component-down still returns component-down with HiddenBehind == offline.ID.
	byKind := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | limit kind component-down")
	require.Equal(t, 1, byKind.Total)
	require.Len(t, byKind.Alarms, 1)
	assert.Equal(t, compDownID, byKind.Alarms[0].ID)
	assert.Equal(t, offlineOcc.ID, byKind.Alarms[0].HiddenBehind)
	assert.Equal(t, 1, byKind.Counts.Hidden)
	assert.Equal(t, 0, byKind.Counts.Visible)

	// 6. Missing, invalid, and conflicting hidden arguments return actionable refusals.
	// A key typed with no value is refused by its kind, the boolean, before
	// the handler runs: the fix types the key with the kind's example.
	missingLine := fleetAlarmPath + " | limit hidden"
	missingResp, missingErr := dispatchWithContext(t, server, ctx, missingLine)
	require.Error(t, missingErr, missingLine, "the boolean kind refuses the missing value before the handler runs")
	require.NotNil(t, missingResp, missingLine)
	require.Equal(t, plugin.StatusError, missingResp.Status, missingLine)
	assert.Contains(t, missingResp.Error, "missing boolean value in | limit hidden", missingLine)
	assert.Contains(t, missingResp.Error, alarmHiddenTrue, missingLine)
	assert.Contains(t, missingResp.Error, alarmHiddenFalse, missingLine)
	assert.Contains(t, missingResp.Error, "fix: "+hiddenTrueLine, missingLine)
	assert.NotContains(t, missingResp.Error, "<value>", missingLine)

	for _, badVal := range []string{"yes", "1", "TRUE", "invalid"} {
		line := fleetAlarmPath + " | limit hidden " + badVal
		resp, dispatchErr := dispatchWithContext(t, server, ctx, line)
		require.Error(t, dispatchErr, line, "the boolean kind refuses the value before the handler runs")
		require.NotNil(t, resp, line)
		require.Equal(t, plugin.StatusError, resp.Status, line)
		assert.Contains(t, resp.Error, "unknown boolean value "+badVal, line)
		assert.Contains(t, resp.Error, alarmHiddenTrue, line)
		assert.Contains(t, resp.Error, alarmHiddenFalse, line)
		assert.Contains(t, resp.Error, hiddenTrueLine, line)
	}

	conflictResp, conflictErr := dispatchWithContext(t, server, ctx, hiddenTrueLine+" | limit hidden false")
	require.NoError(t, conflictErr)
	require.NotNil(t, conflictResp)
	require.Equal(t, plugin.StatusError, conflictResp.Status)
	assert.Contains(t, conflictResp.Error, "conflicting alarm hidden filters true and false")

	// Direct handler checks for missing, empty, or extra hidden arguments.
	for _, tc := range []struct {
		name string
		ops  []command.PipeOperation
		want string
	}{
		{
			name: "missing hidden arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpHidden}}},
			want: "pipe filter limit requires <key> <value>",
		},
		{
			name: "empty hidden arg",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpHidden, "   "}}},
			want: "pipe filter limit requires a non-empty key and value",
		},
		{
			name: "extra hidden args",
			ops:  []command.PipeOperation{{Name: pipeOpLimit, Args: []string{pipeOpHidden, alarmHiddenTrue, alarmHiddenFalse}}},
			want: "pipe filter limit requires <key> <value>",
		},
	} {
		var args command.ValidatedArgs
		args = args.WithPipeOperations(tc.ops)
		resp, handleErr := handleFleetAlarm(ctx, args)
		require.NoError(t, handleErr, tc.name)
		require.NotNil(t, resp, tc.name)
		require.Equal(t, plugin.StatusError, resp.Status, tc.name)
		assert.Contains(t, resp.Error, tc.want, tc.name)
		assert.Contains(t, resp.Error, hiddenTrueLine, tc.name)
	}

	// 7. Cursor continuation with a changed | limit hidden filter is refused cleanly,
	// while continuing with the same (unfiltered) query succeeds.
	page1 := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | first 1")
	require.Equal(t, 2, page1.Total)
	require.Len(t, page1.Alarms, 1)
	require.True(t, page1.HasMore)
	require.NotEmpty(t, page1.Cursor)

	for _, changedLine := range []string{
		fleetAlarmPath + " | first 1 | limit hidden true | limit cursor " + page1.Cursor,
		fleetAlarmPath + " | first 1 | limit hidden false | limit cursor " + page1.Cursor,
	} {
		changedResp, changedErr := dispatchWithContext(t, server, ctx, changedLine)
		require.NoError(t, changedErr, changedLine)
		require.NotNil(t, changedResp, changedLine)
		require.Equal(t, plugin.StatusError, changedResp.Status, changedLine)
		assert.Contains(t, changedResp.Error, "alarm query filters changed between continuation pages", changedLine)
	}

	page2 := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath+" | first 1 | limit cursor "+page1.Cursor)
	require.Equal(t, 2, page2.Total)
	require.Len(t, page2.Alarms, 1)
	assert.False(t, page2.HasMore)
	assert.Equal(t, page1.SnapshotID, page2.SnapshotID)
	assert.NotEqual(t, page1.Alarms[0].ID, page2.Alarms[0].ID)

	// 8. Generic pipe composition works cleanly after | hidden.
	hiddenCount := decodePipeData[map[string]any](t, server, ctx, hiddenTrueLine+" | count")
	assert.Equal(t, float64(1), hiddenCount["count"])

	shownMatched := decodePipeData[pluginserver.AlarmListPage](
		t, server, ctx, hiddenFalseLine+" | match device-offline",
	)
	require.Len(t, shownMatched.Alarms, 1)
	assert.Equal(t, pluginserver.AlarmKindDeviceOffline, shownMatched.Alarms[0].Kind)
	assert.Empty(t, shownMatched.Alarms[0].HiddenBehind)

	tableResp, err := dispatchWithContext(t, server, ctx, hiddenTrueLine+" | table")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, tableResp.Status, tableResp.Error)
	tableRaw, err := plugin.ResponseJSON(tableResp, nil)
	require.NoError(t, err)
	var tableText string
	require.NoError(t, json.Unmarshal([]byte(tableRaw), &tableText))
	assert.Contains(t, tableText, pluginserver.AlarmKindComponentDown)
	assert.Contains(t, tableText, offlineOcc.ID)
	assert.NotContains(t, tableText, pluginserver.AlarmKindDeviceOffline)

	compactResp, err := dispatchWithContext(t, server, ctx, hiddenTrueLine+" | json compact")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, compactResp.Status, compactResp.Error)
	compactRaw, err := plugin.ResponseJSON(compactResp, nil)
	require.NoError(t, err)
	assert.NotContains(t, strings.TrimSpace(compactRaw), "\n", "json compact must be single-line")
	assert.Contains(t, compactRaw, `"hidden-behind":"`+offlineOcc.ID+`"`)
	assert.Contains(t, compactRaw, pluginserver.AlarmKindComponentDown)
	assert.NotContains(t, compactRaw, pluginserver.AlarmKindDeviceOffline)

	// 9. Reconnect edge-01 keeping bgp down: device-offline clears,
	// component-down loses HiddenBehind while keeping its original ID and Since,
	// and alarm history marks the component-down event hidden behind offline.ID.
	clk.Advance(30 * time.Second)
	mcEdge1Reconnected := connectReportCommandClient(t, addr, "edge-01")
	sendTestHealth(t, mcEdge1Reconnected, fleet.HealthReport{
		Status:    fleet.HealthStatusDown,
		CheckedAt: clk.Now().Format(time.RFC3339),
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "session down", CheckedAt: clk.Now().Format(time.RFC3339)},
		},
	})

	afterReconnect := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, fleetAlarmPath)
	require.Equal(t, 1, afterReconnect.Total)
	require.Len(t, afterReconnect.Alarms, 1)
	assert.Equal(t, 1, afterReconnect.Counts.Visible)
	assert.Equal(t, 0, afterReconnect.Counts.Hidden)
	assert.Equal(t, pluginserver.AlarmKindComponentDown, afterReconnect.Alarms[0].Kind)
	assert.Equal(t, compDownID, afterReconnect.Alarms[0].ID)
	assert.Equal(t, compDownSince, afterReconnect.Alarms[0].Since)
	assert.Empty(t, afterReconnect.Alarms[0].HiddenBehind)

	afterHiddenTrue := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, hiddenTrueLine)
	assert.Equal(t, 0, afterHiddenTrue.Total)
	assert.NotNil(t, afterHiddenTrue.Alarms)
	assert.Empty(t, afterHiddenTrue.Alarms)

	afterHiddenFalse := decodePipeData[pluginserver.AlarmListPage](t, server, ctx, hiddenFalseLine)
	require.Equal(t, 1, afterHiddenFalse.Total)
	require.Len(t, afterHiddenFalse.Alarms, 1)
	assert.Equal(t, compDownID, afterHiddenFalse.Alarms[0].ID)
	assert.Empty(t, afterHiddenFalse.Alarms[0].HiddenBehind)

	hist := decodePipeData[pluginserver.AlarmHistoryPage](t, server, ctx, fleetAlarmHistoryPath+" | limit name edge-01")
	require.Equal(t, 2, hist.Total)
	require.Len(t, hist.Events, 2)

	var (
		histOff       pluginserver.AlarmHistoryEvent
		histComp      pluginserver.AlarmHistoryEvent
		foundHistOff  bool
		foundHistComp bool
	)
	for _, ev := range hist.Events {
		switch ev.Kind {
		case pluginserver.AlarmKindDeviceOffline:
			histOff = ev
			foundHistOff = true
		case pluginserver.AlarmKindComponentDown:
			histComp = ev
			foundHistComp = true
		}
	}
	require.True(t, foundHistOff, "expected device-offline in alarm history")
	require.True(t, foundHistComp, "expected component-down in alarm history")
	assert.Equal(t, offlineOcc.ID, histOff.ID)
	assert.True(t, histOff.Cleared)
	assert.False(t, histOff.Hidden)
	assert.Empty(t, histOff.HiddenBehind)

	assert.Equal(t, compDownID, histComp.ID)
	assert.Equal(t, compDownSince, histComp.Opened)
	assert.False(t, histComp.Cleared)
	assert.True(t, histComp.Hidden)
	assert.Equal(t, offlineOcc.ID, histComp.HiddenBehind)
}
